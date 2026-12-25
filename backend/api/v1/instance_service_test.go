package v1

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/dbfactory"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/component/sample"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/runner/schemasync"
	"github.com/bytebase/bytebase/backend/store"
)

func TestSampleInstanceLifecycleHooksWrapMetadataUpdate(t *testing.T) {
	t.Parallel()
	ctx, stores, projectID, instanceID, _ := setupProjectInstanceLifecycleAPITest(t)
	_, err := stores.UpdateInstance(ctx, &store.UpdateInstanceMessage{
		ResourceID: &instanceID,
		Workspace:  "default",
		Metadata: &storepb.Instance{
			DataSources: []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}},
		},
	})
	require.NoError(t, err)
	manager := &sampleManagerStub{}
	manager.validate = func(ctx context.Context, workspaceID, gotInstanceID string) error {
		require.Equal(t, "default", workspaceID)
		require.Equal(t, instanceID, gotInstanceID)
		instance, err := stores.GetInstance(ctx, &store.FindInstanceMessage{Workspace: workspaceID, ResourceID: &gotInstanceID, ShowDeleted: true})
		require.NoError(t, err)
		require.True(t, instance.Deleted)
		return nil
	}
	manager.lifecycle = func(ctx context.Context, workspaceID, gotInstanceID string, deleted bool) error {
		instance, err := stores.GetInstance(ctx, &store.FindInstanceMessage{Workspace: workspaceID, ResourceID: &gotInstanceID, ShowDeleted: true})
		require.NoError(t, err)
		require.Equal(t, deleted, instance.Deleted)
		return nil
	}
	service := &InstanceService{
		store:          stores,
		licenseService: newInstanceServiceTestLicenseService(t, stores),
		sampleManager:  manager,
	}
	instanceName := common.FormatProjectInstance(projectID, instanceID)

	_, err = service.DeleteInstance(ctx, &v1pb.DeleteInstanceRequest{Name: instanceName})
	require.NoError(t, err)
	require.Equal(t, []bool{true}, manager.lifecycleCalls)

	expired := &sampleManagerStub{validate: func(context.Context, string, string) error { return errors.New("expired sample instance") }}
	forms := newMCPForms(stores, service.licenseService, iam.NewManager(stores, false), &config.Profile{}, expired)
	mcpCtx := context.WithValue(ctx, common.AuthContextKey, &common.AuthContext{DelegatedGrant: &common.DelegatedGrant{}})
	_, _, err = forms.describe(mcpCtx, v1connect.InstanceServiceUndeleteInstanceProcedure, &v1pb.UndeleteInstanceRequest{Name: instanceName})
	require.ErrorContains(t, err, "expired sample instance", "refused before the user is asked")
	require.Empty(t, expired.lifecycleCalls)

	_, err = service.UndeleteInstance(ctx, &v1pb.UndeleteInstanceRequest{Name: instanceName})
	require.NoError(t, err)
	require.Equal(t, 1, manager.validateCalls)
	require.Equal(t, []bool{true, false}, manager.lifecycleCalls)
}

func TestArchiveInstanceRejectsActiveTaskRuns(t *testing.T) {
	t.Parallel()
	ctx, stores, projectID, instanceID, _ := setupProjectInstanceLifecycleAPITest(t)
	service := &InstanceService{store: stores, licenseService: newInstanceServiceTestLicenseService(t, stores)}
	name := common.FormatProjectInstance(projectID, instanceID)
	// The restore needs an instance that takes no license seat.
	_, err := stores.UpdateInstance(ctx, &store.UpdateInstanceMessage{
		ResourceID: &instanceID,
		Workspace:  "default",
		Metadata: &storepb.Instance{
			DataSources: []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}},
		},
	})
	require.NoError(t, err)
	setStatus := createInstanceTaskRun(ctx, t, stores, projectID, instanceID)
	requireRejected := func(err error) {
		t.Helper()
		require.Error(t, err)
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	}
	requireState := func(state v1pb.State) {
		t.Helper()
		got, err := service.GetInstance(ctx, &v1pb.GetInstanceRequest{Name: name})
		require.NoError(t, err)
		require.Equal(t, state, got.State)
	}

	for _, status := range []string{"PENDING", "AVAILABLE", "RUNNING"} {
		setStatus(status)
		_, err := service.DeleteInstance(ctx, &v1pb.DeleteInstanceRequest{Name: name})
		requireRejected(err)
		requireState(v1pb.State_ACTIVE)
	}

	setStatus("CANCELED")
	_, err = service.DeleteInstance(ctx, &v1pb.DeleteInstanceRequest{Name: name})
	require.NoError(t, err)
	requireState(v1pb.State_DELETED)

	// Legacy data may contain an active task run on an already archived
	// instance. Restoration must not make that work runnable without an
	// explicit cancel-and-retry decision from the user.
	setStatus("PENDING")
	_, err = service.DeleteInstance(ctx, &v1pb.DeleteInstanceRequest{Name: name})
	requireRejected(err)
	_, err = service.UndeleteInstance(ctx, &v1pb.UndeleteInstanceRequest{Name: name})
	requireRejected(err)
	requireState(v1pb.State_DELETED)

	setStatus("CANCELED")
	restored, err := service.UndeleteInstance(ctx, &v1pb.UndeleteInstanceRequest{Name: name})
	require.NoError(t, err)
	require.Equal(t, v1pb.State_ACTIVE, restored.State)
}

func TestForceArchiveInstanceRejectsActiveTaskRunsWithoutTransferringDatabases(t *testing.T) {
	t.Parallel()
	ctx, stores, projectID, _, _ := setupProjectInstanceLifecycleAPITest(t)
	service := &InstanceService{store: stores, licenseService: newInstanceServiceTestLicenseService(t, stores)}
	instanceID, databaseName := "workspace-instance", "db-a"
	defaultProjectID := common.DefaultProjectID("default")
	_, err := stores.GetDB().ExecContext(ctx, `
		INSERT INTO project (resource_id, workspace, name) VALUES ($1, 'default', 'Default')
	`, defaultProjectID)
	require.NoError(t, err)
	_, err = stores.CreateInstance(ctx, &store.InstanceMessage{
		ResourceID: instanceID,
		Workspace:  "default",
		Metadata: &storepb.Instance{
			DataSources: []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}},
		},
	})
	require.NoError(t, err)
	_, err = stores.UpsertDatabase(ctx, &store.DatabaseMessage{
		InstanceID:   instanceID,
		DatabaseName: databaseName,
		ProjectID:    projectID,
		Metadata:     &storepb.DatabaseMetadata{},
	})
	require.NoError(t, err)
	setStatus := createInstanceTaskRun(ctx, t, stores, projectID, instanceID)
	requireDatabaseProject := func(want string) {
		t.Helper()
		var got string
		require.NoError(t, stores.GetDB().QueryRowContext(ctx, `
			SELECT project FROM db WHERE instance = $1 AND name = $2
		`, instanceID, databaseName).Scan(&got))
		require.Equal(t, want, got)
	}
	request := &v1pb.DeleteInstanceRequest{Name: common.FormatInstance(instanceID), Force: true}

	setStatus("RUNNING")
	_, err = service.DeleteInstance(ctx, request)
	require.Error(t, err)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	requireDatabaseProject(projectID)

	setStatus("CANCELED")
	_, err = service.DeleteInstance(ctx, request)
	require.NoError(t, err)
	requireDatabaseProject(defaultProjectID)
}

// createInstanceTaskRun creates a pending task run on the instance and returns a
// function that sets its status.
func createInstanceTaskRun(ctx context.Context, t *testing.T, stores *store.Store, projectID, instanceID string) func(status string) {
	t.Helper()
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := stores.GetDB().ExecContext(ctx, query, args...)
		require.NoError(t, err)
	}
	exec(`INSERT INTO plan (id, creator, project, name, description) VALUES (101, 'creator@example.com', $1, 'Plan', '')`, projectID)
	exec(`INSERT INTO task (id, project, plan_id, instance, type) VALUES (101, $1, 101, $2, 'DATABASE_CREATE')`, projectID, instanceID)
	exec(`INSERT INTO task_run (id, project, task_id, attempt, status) VALUES (101, $1, 101, 0, 'PENDING')`, projectID)
	return func(status string) {
		t.Helper()
		exec(`UPDATE task_run SET status = $1 WHERE project = $2 AND id = 101`, status, projectID)
	}
}

func TestSampleProjectInstanceConnectErrorMapsUnknownFailure(t *testing.T) {
	t.Parallel()
	err := sampleProjectInstanceConnectError(errors.New("unexpected manager failure"))
	require.Equal(t, connect.CodeInternal, connect.CodeOf(err))
}

type sampleManagerStub struct {
	instance            *store.InstanceMessage
	prepareErr          error
	prepareRequests     []sample.PrepareRequest
	checkAvailableErr   error
	checkAvailableCalls int
	listInstancesErr    error
	projectPurge        func(context.Context, string, string) error
	projectPurgeCalls   []string
	validate            func(context.Context, string, string) error
	lifecycle           func(context.Context, string, string, bool) error
	validateCalls       int
	lifecycleCalls      []bool
}

func (s *sampleManagerStub) CheckAvailable(context.Context) error {
	s.checkAvailableCalls++
	return s.checkAvailableErr
}

func (s *sampleManagerStub) ListInstances(context.Context, string) ([]*sample.Instance, error) {
	return nil, s.listInstancesErr
}

func (s *sampleManagerStub) HandleProjectPurge(ctx context.Context, workspaceID, projectID string) error {
	s.projectPurgeCalls = append(s.projectPurgeCalls, projectID)
	if s.projectPurge != nil {
		return s.projectPurge(ctx, workspaceID, projectID)
	}
	return nil
}

func (*sampleManagerStub) Start(context.Context, string) error { return nil }

func (*sampleManagerStub) Cleanup(context.Context) error { return nil }

func (*sampleManagerStub) Stop() {}

func (s *sampleManagerStub) PrepareSampleProjectInstance(_ context.Context, request sample.PrepareRequest) (*store.InstanceMessage, error) {
	s.prepareRequests = append(s.prepareRequests, request)
	return s.instance, s.prepareErr
}

func (s *sampleManagerStub) ValidateInstanceRestore(ctx context.Context, workspaceID, instanceID string) error {
	s.validateCalls++
	if s.validate != nil {
		return s.validate(ctx, workspaceID, instanceID)
	}
	return nil
}

func (s *sampleManagerStub) HandleInstanceLifecycle(ctx context.Context, workspaceID, instanceID string, deleted bool) error {
	s.lifecycleCalls = append(s.lifecycleCalls, deleted)
	if s.lifecycle != nil {
		return s.lifecycle(ctx, workspaceID, instanceID, deleted)
	}
	return nil
}

func TestValidateIAMCredentialForSaaS(t *testing.T) {
	saas := &InstanceService{profile: &config.Profile{SaaS: true}}
	selfHosted := &InstanceService{profile: &config.Profile{SaaS: false}}

	awsDS := func(credential *storepb.DataSource_AWSCredential) *storepb.DataSource {
		ds := &storepb.DataSource{AuthenticationType: storepb.DataSource_AWS_RDS_IAM}
		if credential != nil {
			ds.IamExtension = &storepb.DataSource_AwsCredential{AwsCredential: credential}
		}
		return ds
	}

	testCases := []struct {
		name    string
		service *InstanceService
		ds      *storepb.DataSource
		wantErr bool
	}{
		{
			name:    "saas rejects nil iam extension",
			service: saas,
			ds:      awsDS(nil),
			wantErr: true,
		},
		{
			// An all-empty credential behaves exactly like the default chain
			// at connect time: the host's own AWS identity.
			name:    "saas rejects empty aws credential",
			service: saas,
			ds:      awsDS(&storepb.DataSource_AWSCredential{}),
			wantErr: true,
		},
		{
			name:    "saas accepts aws access key",
			service: saas,
			ds:      awsDS(&storepb.DataSource_AWSCredential{AccessKeyId: "AKIAIOSFODNN7EXAMPLE", SecretAccessKey: "secret"}),
			wantErr: false,
		},
		{
			// Role-only is the legitimate SaaS cross-account pattern: the
			// tenant's role trusts the host identity as the base principal.
			name:    "saas accepts aws role arn without keys",
			service: saas,
			ds:      awsDS(&storepb.DataSource_AWSCredential{RoleArn: "arn:aws:iam::123456789012:role/tenant"}),
			wantErr: false,
		},
		{
			name:    "saas rejects empty gcp credential",
			service: saas,
			ds: &storepb.DataSource{
				AuthenticationType: storepb.DataSource_GOOGLE_CLOUD_SQL_IAM,
				IamExtension:       &storepb.DataSource_GcpCredential{GcpCredential: &storepb.DataSource_GCPCredential{}},
			},
			wantErr: true,
		},
		{
			name:    "saas accepts gcp credential content",
			service: saas,
			ds: &storepb.DataSource{
				AuthenticationType: storepb.DataSource_GOOGLE_CLOUD_SQL_IAM,
				IamExtension:       &storepb.DataSource_GcpCredential{GcpCredential: &storepb.DataSource_GCPCredential{Content: `{"type":"service_account"}`}},
			},
			wantErr: false,
		},
		{
			name:    "saas rejects incomplete azure credential",
			service: saas,
			ds: &storepb.DataSource{
				AuthenticationType: storepb.DataSource_AZURE_IAM,
				IamExtension:       &storepb.DataSource_AzureCredential_{AzureCredential: &storepb.DataSource_AzureCredential{TenantId: "tenant"}},
			},
			wantErr: true,
		},
		{
			name:    "saas accepts complete azure credential",
			service: saas,
			ds: &storepb.DataSource{
				AuthenticationType: storepb.DataSource_AZURE_IAM,
				IamExtension:       &storepb.DataSource_AzureCredential_{AzureCredential: &storepb.DataSource_AzureCredential{TenantId: "tenant", ClientId: "client", ClientSecret: "secret"}},
			},
			wantErr: false,
		},
		{
			name:    "saas ignores password authentication",
			service: saas,
			ds:      &storepb.DataSource{AuthenticationType: storepb.DataSource_PASSWORD},
			wantErr: false,
		},
		{
			// Self-hosted deployments may use the default credential chain.
			name:    "self-hosted accepts empty aws credential",
			service: selfHosted,
			ds:      awsDS(&storepb.DataSource_AWSCredential{}),
			wantErr: false,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.service.validateIAMCredentialForSaaS(tc.ds)
			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestValidateExtraConnectionParametersRejectsTiDBAllowAllFiles(t *testing.T) {
	t.Parallel()
	err := validateExtraConnectionParameters(storepb.Engine_TIDB, map[string]string{
		"allowAllFiles": "true",
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "allowAllFiles")
}

func TestValidateProjectInstanceListFilter(t *testing.T) {
	t.Parallel()
	projectID := "project-a"
	tests := []struct {
		name    string
		parent  *string
		filter  string
		wantErr bool
	}{
		{name: "project parent accepts omitted filter", parent: &projectID},
		{name: "project parent accepts matching project filter", parent: &projectID, filter: `project == "projects/project-a"`},
		{name: "project parent accepts matching project filter in conjunction", parent: &projectID, filter: `project == "projects/project-a" && engine == "POSTGRES"`},
		{name: "project parent rejects another project filter", parent: &projectID, filter: `project == "projects/project-b"`, wantErr: true},
		{name: "project parent rejects reversed another project filter", parent: &projectID, filter: `"projects/project-b" == project`, wantErr: true},
		{name: "project parent rejects another project in disjunction", parent: &projectID, filter: `project == "projects/project-a" || project == "projects/project-b"`, wantErr: true},
		{name: "project parent rejects another project under negation", parent: &projectID, filter: `!(project == "projects/project-b")`, wantErr: true},
		{name: "workspace parent retains project filter behavior", filter: `project == "projects/project-b"`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			err := validateProjectInstanceListFilter(test.parent, test.filter)
			if test.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestClassifyConnectionFailure(t *testing.T) {
	t.Parallel()
	connectErr := connect.NewError(connect.CodeInvalidArgument, "generic connect error").
		WithCause(&connectionFailure{category: connectionCategoryAuthFailed, err: errors.New("refused")})
	var typedNilConnectErr *connect.Error

	testCases := []struct {
		err  error
		want string
	}{
		{err: nil, want: connectionCategorySuccess},
		{err: typedNilConnectErr, want: connectionCategorySuccess},
		{err: connectErr, want: connectionCategoryAuthFailed},
		{err: errors.New("dial tcp 10.0.0.5:5432: i/o timeout"), want: connectionCategoryTimeout},
		{err: errors.New("password authentication failed for user bytebase"), want: connectionCategoryAuthFailed},
		{err: errors.New("permission denied for schema public"), want: connectionCategoryPermissionDenied},
		{err: errors.New("tls: failed to verify certificate: x509: certificate signed by unknown authority"), want: connectionCategorySSLTLSFailed},
		{err: errors.New("dial tcp 10.0.0.5:5432: connection refused"), want: connectionCategoryNetworkUnreachable},
		{err: errors.New("unsupported engine"), want: connectionCategoryUnsupportedEngine},
		{err: errors.New("driver returned an unexpected error"), want: connectionCategoryUnknown},
	}

	for _, tc := range testCases {
		require.Equal(t, tc.want, classifyConnectionFailure(tc.err))
	}
}

func TestBuildInstanceConnectionLogAttrs(t *testing.T) {
	t.Parallel()
	instance := &store.InstanceMessage{
		Metadata: &storepb.Instance{
			Engine: storepb.Engine_POSTGRES,
		},
	}
	dataSource := &storepb.DataSource{
		Type:                  storepb.DataSourceType_ADMIN,
		Host:                  "sensitive.example.com",
		Port:                  "5432",
		Username:              "bytebase",
		Password:              "secret",
		Database:              "prod",
		UseSsl:                true,
		SshHost:               "bastion.example.com",
		ObfuscatedSshPassword: "obfuscated",
		ExternalSecret:        &storepb.DataSourceExternalSecret{},
		AdditionalAddresses:   []*storepb.DataSource_Address{{Host: "replica.example.com", Port: "5432"}},
	}

	attrs := buildInstanceConnectionLogAttrs(v1connect.InstanceServiceCreateInstanceProcedure, connectionCategoryAuthFailed, instance, dataSource, 1500*time.Millisecond)
	got := make(map[string]any)
	for _, item := range attrs {
		attr, ok := item.(slog.Attr)
		require.True(t, ok)
		got[attr.Key] = attr.Value.Any()
	}

	require.Equal(t, map[string]any{
		"method":              v1connect.InstanceServiceCreateInstanceProcedure,
		"engine":              storepb.Engine_POSTGRES.String(),
		"data_source_type":    storepb.DataSourceType_ADMIN.String(),
		"category":            connectionCategoryAuthFailed,
		"elapsed_ms":          int64(1500),
		"has_ssl":             true,
		"has_ssh":             true,
		"has_external_secret": true,
	}, got)
	for _, key := range []string{"host", "port", "username", "database", "password", "dsn", "sql"} {
		require.NotContains(t, got, key)
	}
}

func TestValidateExternalSecretForSaaS(t *testing.T) {
	tokenSecret := func(tokenType storepb.DataSourceExternalSecret_TokenType) *storepb.DataSource {
		return &storepb.DataSource{
			ExternalSecret: &storepb.DataSourceExternalSecret{
				AuthType:   storepb.DataSourceExternalSecret_TOKEN,
				TokenType:  tokenType,
				AuthOption: &storepb.DataSourceExternalSecret_Token{Token: "x"},
			},
		}
	}
	appRoleSecret := func(secretType storepb.DataSourceExternalSecret_AppRoleAuthOption_SecretType) *storepb.DataSource {
		return &storepb.DataSource{
			ExternalSecret: &storepb.DataSourceExternalSecret{
				AuthType: storepb.DataSourceExternalSecret_VAULT_APP_ROLE,
				AuthOption: &storepb.DataSourceExternalSecret_AppRole{
					AppRole: &storepb.DataSourceExternalSecret_AppRoleAuthOption{
						RoleId:   "r",
						SecretId: "s",
						Type:     secretType,
					},
				},
			},
		}
	}

	testCases := []struct {
		name       string
		saas       bool
		dataSource *storepb.DataSource
		wantErr    bool
	}{
		{name: "non-saas allows file", saas: false, dataSource: tokenSecret(storepb.DataSourceExternalSecret_FILE), wantErr: false},
		{name: "non-saas allows env", saas: false, dataSource: tokenSecret(storepb.DataSourceExternalSecret_ENVIRONMENT), wantErr: false},
		{name: "saas allows plain", saas: true, dataSource: tokenSecret(storepb.DataSourceExternalSecret_PLAIN), wantErr: false},
		{name: "saas allows unspecified", saas: true, dataSource: tokenSecret(storepb.DataSourceExternalSecret_TOKEN_TYPE_UNSPECIFIED), wantErr: false},
		{name: "saas blocks file", saas: true, dataSource: tokenSecret(storepb.DataSourceExternalSecret_FILE), wantErr: true},
		{name: "saas blocks env", saas: true, dataSource: tokenSecret(storepb.DataSourceExternalSecret_ENVIRONMENT), wantErr: true},
		{name: "non-saas allows approle env", saas: false, dataSource: appRoleSecret(storepb.DataSourceExternalSecret_AppRoleAuthOption_ENVIRONMENT), wantErr: false},
		{name: "saas allows approle plain", saas: true, dataSource: appRoleSecret(storepb.DataSourceExternalSecret_AppRoleAuthOption_PLAIN), wantErr: false},
		{name: "saas blocks approle env", saas: true, dataSource: appRoleSecret(storepb.DataSourceExternalSecret_AppRoleAuthOption_ENVIRONMENT), wantErr: true},
		{name: "saas ignores no external secret", saas: true, dataSource: &storepb.DataSource{}, wantErr: false},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			s := &InstanceService{profile: &config.Profile{SaaS: tc.saas}}
			err := s.validateExternalSecretForSaaS(tc.dataSource)
			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestHostFilesStayOffSaaS(t *testing.T) {
	ctx := context.WithValue(t.Context(), common.WorkspaceIDContextKey, "default")
	metadataDB, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := metadataDB.ExecContext(ctx, `INSERT INTO workspace(resource_id) VALUES ('default')`)
	require.NoError(t, err)

	caPath := filepath.Join(t.TempDir(), "ca.pem")
	require.NoError(t, os.WriteFile(caPath, []byte(validCAPEM), 0o600))

	var opened []*storepb.DataSource
	newService := func(saas bool) *InstanceService {
		licenses, err := enterprise.NewLicenseService(common.ReleaseModeDev, stores, saas, "")
		require.NoError(t, err)
		factory := dbfactory.New(stores, licenses)
		factory.OpenDriver = func(_ context.Context, _ storepb.Engine, config db.ConnectionConfig) (db.Driver, error) {
			opened = append(opened, config.DataSource)
			return nil, errors.New("no server in this test")
		}
		return &InstanceService{
			store:          stores,
			profile:        &config.Profile{SaaS: saas},
			licenseService: licenses,
			dbFactory:      factory,
			schemaSyncer:   schemasync.NewSyncer(stores, factory, licenses, nil),
		}
	}
	dataSource := func(id string, dsType v1pb.DataSourceType, set func(*v1pb.DataSource)) *v1pb.DataSource {
		ds := &v1pb.DataSource{Id: id, Type: dsType, Host: "db.example.com", UseSsl: true}
		if set != nil {
			set(ds)
		}
		return ds
	}
	instance := func(set func(*v1pb.DataSource)) *v1pb.Instance {
		return &v1pb.Instance{Title: "db", Engine: v1pb.Engine_POSTGRES, DataSources: []*v1pb.DataSource{dataSource("admin", v1pb.DataSourceType_ADMIN, set)}}
	}

	cloud := newService(true)
	_, err = cloud.createInstanceWithSync(ctx, &v1pb.CreateInstanceRequest{InstanceId: "stored", Instance: instance(nil)}, false)
	require.NoError(t, err)

	calls := map[string]func(s *InstanceService, set func(*v1pb.DataSource), paths []string) error{
		"create": func(s *InstanceService, set func(*v1pb.DataSource), _ []string) error {
			_, err := s.CreateInstance(ctx, &v1pb.CreateInstanceRequest{InstanceId: "new", Instance: instance(set), ValidateOnly: true})
			return err
		},
		"update instance": func(s *InstanceService, set func(*v1pb.DataSource), _ []string) error {
			updated := instance(set)
			updated.Name = "instances/stored"
			_, err := s.UpdateInstance(ctx, &v1pb.UpdateInstanceRequest{Instance: updated, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"data_sources"}}})
			return err
		},
		"add data source": func(s *InstanceService, set func(*v1pb.DataSource), _ []string) error {
			_, err := s.AddDataSource(ctx, &v1pb.AddDataSourceRequest{Name: "instances/stored", DataSource: dataSource("ro", v1pb.DataSourceType_READ_ONLY, set), ValidateOnly: true})
			return err
		},
		"update data source": func(s *InstanceService, set func(*v1pb.DataSource), paths []string) error {
			_, err := s.UpdateDataSource(ctx, &v1pb.UpdateDataSourceRequest{Name: "instances/stored", DataSource: dataSource("admin", v1pb.DataSourceType_ADMIN, set), UpdateMask: &fieldmaskpb.FieldMask{Paths: paths}, ValidateOnly: true})
			return err
		},
		"list databases": func(s *InstanceService, set func(*v1pb.DataSource), _ []string) error {
			_, err := s.ListInstanceDatabase(ctx, &v1pb.ListInstanceDatabaseRequest{Name: "instances/new", Instance: instance(set)})
			return err
		},
	}
	material := []struct {
		name  string
		paths []string
		set   func(*v1pb.DataSource)
	}{
		{"ca", []string{"ssl_ca_path"}, func(ds *v1pb.DataSource) { ds.SslCaPath = caPath }},
		{"cert with inline key", []string{"ssl_cert_path", "ssl_key"}, func(ds *v1pb.DataSource) { ds.SslCertPath, ds.SslKey = caPath, validKeyPEM }},
		{"key with inline cert", []string{"ssl_cert", "ssl_key_path"}, func(ds *v1pb.DataSource) { ds.SslCert, ds.SslKeyPath = validCAPEM, caPath }},
		{"extra parameter", []string{"extra_connection_parameters"}, func(ds *v1pb.DataSource) {
			ds.ExtraConnectionParameters = map[string]string{"sslrootcert": caPath}
		}},
	}
	for name, call := range calls {
		for _, m := range material {
			t.Run(name+"/"+m.name, func(t *testing.T) {
				opened = nil
				err := call(cloud, m.set, m.paths)
				require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
				require.ErrorContains(t, err, "not allowed in SaaS mode")
				require.Empty(t, opened)
			})
		}
	}

	t.Run("list databases checks the other host credentials too", func(t *testing.T) {
		opened = nil
		err := calls["list databases"](cloud, func(ds *v1pb.DataSource) {
			ds.AuthenticationType = v1pb.DataSource_AWS_RDS_IAM
		}, nil)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		require.ErrorContains(t, err, "default credentials are not allowed in SaaS mode")
		require.Empty(t, opened)
	})

	t.Run("inline material still connects on SaaS", func(t *testing.T) {
		opened = nil
		err := calls["list databases"](cloud, func(ds *v1pb.DataSource) { ds.SslCa = validCAPEM }, nil)
		require.ErrorContains(t, err, "no server in this test")
		require.Len(t, opened, 1)
	})

	t.Run("self-hosted reads the path", func(t *testing.T) {
		for _, name := range []string{"create", "update data source", "list databases"} {
			opened = nil
			err := calls[name](newService(false), material[0].set, material[0].paths)
			require.ErrorContains(t, err, "no server in this test", name)
			require.Len(t, opened, 1, name)
			require.Equal(t, validCAPEM, opened[0].GetSslCa(), name)
		}
	})

	t.Run("self-hosted passes the extra parameter", func(t *testing.T) {
		m := material[len(material)-1]
		for _, name := range []string{"create", "update data source", "list databases"} {
			opened = nil
			err := calls[name](newService(false), m.set, m.paths)
			require.ErrorContains(t, err, "no server in this test", name)
			require.Len(t, opened, 1, name)
			require.Equal(t, caPath, opened[0].GetExtraConnectionParameters()["sslrootcert"], name)
		}
	})

	t.Run("a parameter the driver refuses fails without the external secret feature", func(t *testing.T) {
		for _, saas := range []bool{true, false} {
			s := newService(saas)
			mysql := &store.InstanceMessage{Workspace: "default", ResourceID: "new", Metadata: &storepb.Instance{Engine: storepb.Engine_MYSQL}}
			require.Error(t, s.licenseService.IsFeatureEnabledForInstance(ctx, "default", v1pb.PlanFeature_FEATURE_EXTERNAL_SECRET_MANAGER, mysql))
			err := s.checkDataSource(ctx, mysql, &storepb.DataSource{Id: "admin", ExtraConnectionParameters: map[string]string{"allowAllFiles": "true"}})
			require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
			require.ErrorContains(t, err, "allowAllFiles")
		}
	})
}

// TestApplyDataSourceUpdateMaskCredentials covers the T15 headline: the mask
// path decides which IAM credential is written. The branch used to dispatch on
// the request's authentication_type, which an AIP-134 client leaves unset when
// it masks only the credential — so rotating a leaked key wrote nothing and
// returned 200.
func TestApplyDataSourceUpdateMaskCredentials(t *testing.T) {
	gcpStored := func() *storepb.DataSource {
		return &storepb.DataSource{
			Id:                 "admin",
			AuthenticationType: storepb.DataSource_GOOGLE_CLOUD_SQL_IAM,
			IamExtension: &storepb.DataSource_GcpCredential{
				GcpCredential: &storepb.DataSource_GCPCredential{Content: "leaked"},
			},
		}
	}

	t.Run("rotation without authentication_type in the body", func(t *testing.T) {
		dataSource := gcpStored()
		err := applyDataSourceUpdateMask(dataSource, &v1pb.DataSource{
			IamExtension: &v1pb.DataSource_GcpCredential{
				GcpCredential: &v1pb.DataSource_GCPCredential{Content: "rotated"},
			},
		}, []string{"gcp_credential"})
		require.NoError(t, err)
		require.Equal(t, "rotated", dataSource.GetGcpCredential().GetContent())
	})

	t.Run("credential path disagreeing with the stored type", func(t *testing.T) {
		dataSource := gcpStored()
		err := applyDataSourceUpdateMask(dataSource, &v1pb.DataSource{
			AuthenticationType: v1pb.DataSource_AWS_RDS_IAM,
			IamExtension: &v1pb.DataSource_AwsCredential{
				AwsCredential: &v1pb.DataSource_AWSCredential{AccessKeyId: "AKIA"},
			},
		}, []string{"aws_credential"})
		require.Error(t, err)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		require.Equal(t, "leaked", dataSource.GetGcpCredential().GetContent())
		require.Equal(t, storepb.DataSource_GOOGLE_CLOUD_SQL_IAM, dataSource.GetAuthenticationType())
	})

	t.Run("switching type and credential together, either path order", func(t *testing.T) {
		for _, paths := range [][]string{
			{"authentication_type", "aws_credential"},
			{"aws_credential", "authentication_type"},
		} {
			dataSource := gcpStored()
			err := applyDataSourceUpdateMask(dataSource, &v1pb.DataSource{
				AuthenticationType: v1pb.DataSource_AWS_RDS_IAM,
				IamExtension: &v1pb.DataSource_AwsCredential{
					AwsCredential: &v1pb.DataSource_AWSCredential{AccessKeyId: "AKIA"},
				},
			}, paths)
			require.NoError(t, err, paths)
			require.Equal(t, "AKIA", dataSource.GetAwsCredential().GetAccessKeyId())
		}
	})

	t.Run("a masked credential the body omits is cleared", func(t *testing.T) {
		dataSource := gcpStored()
		require.NoError(t, applyDataSourceUpdateMask(dataSource, &v1pb.DataSource{}, []string{"gcp_credential"}))
		require.Nil(t, dataSource.GetIamExtension())
	})

	t.Run("unknown path", func(t *testing.T) {
		err := applyDataSourceUpdateMask(gcpStored(), &v1pb.DataSource{}, []string{"nope"})
		require.Error(t, err)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	})
}

func newInstanceServiceTestLicenseService(t *testing.T, stores *store.Store) *enterprise.LicenseService {
	t.Helper()
	licenseService, err := enterprise.NewLicenseService(common.ReleaseModeDev, stores, false, "")
	require.NoError(t, err)
	return licenseService
}

func setupProjectInstanceLifecycleAPITest(t *testing.T) (context.Context, *store.Store, string, string, string) {
	t.Helper()
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('default');
		INSERT INTO project (resource_id, workspace, name) VALUES
			('project-a', 'default', 'Project A'),
			('project-b', 'default', 'Project B');
	`)
	require.NoError(t, err)

	projectID := "project-a"
	instanceID := "project-instance"
	_, err = stores.CreateInstance(ctx, &store.InstanceMessage{
		ResourceID: instanceID,
		Workspace:  "default",
		ProjectID:  &projectID,
		Metadata: &storepb.Instance{
			Activation: true,
			DataSources: []*storepb.DataSource{{
				Id:   "admin",
				Type: storepb.DataSourceType_ADMIN,
			}},
		},
	})
	require.NoError(t, err)

	databaseName := "app"
	_, err = stores.UpsertDatabase(ctx, &store.DatabaseMessage{
		InstanceID:   instanceID,
		DatabaseName: databaseName,
		ProjectID:    projectID,
		Metadata:     &storepb.DatabaseMetadata{},
	})
	require.NoError(t, err)
	return ctx, stores, projectID, instanceID, databaseName
}

type batchSyncTestDriver struct {
	db.Driver
	err error
}

func (*batchSyncTestDriver) Close(context.Context) error { return nil }

func (d *batchSyncTestDriver) SyncInstance(context.Context) (*db.InstanceMetadata, error) {
	return &db.InstanceMetadata{}, d.err
}

func TestBatchSyncInstancesContinuesAfterFailure(t *testing.T) {
	t.Parallel()
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	metadataDB, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := metadataDB.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('default');
		INSERT INTO project (resource_id, workspace, name) VALUES ('project-a', 'default', 'Project A');
	`)
	require.NoError(t, err)

	instanceIDs := []string{"first", "bad", "last"}
	request := &v1pb.BatchSyncInstancesRequest{Parent: new("projects/project-a")}
	for _, instanceID := range instanceIDs {
		_, err := stores.CreateInstance(ctx, &store.InstanceMessage{
			ResourceID: instanceID,
			Workspace:  "default",
			ProjectID:  new("project-a"),
			Metadata:   &storepb.Instance{DataSources: []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}}},
		})
		require.NoError(t, err)
		request.Requests = append(request.Requests, &v1pb.SyncInstanceRequest{Name: "projects/project-a/instances/" + instanceID})
	}

	licenseService := newInstanceServiceTestLicenseService(t, stores)
	factory := dbfactory.New(stores, licenseService)
	factory.OpenDriver = func(_ context.Context, _ storepb.Engine, config db.ConnectionConfig) (db.Driver, error) {
		if config.ConnectionContext.InstanceID == "bad" {
			return &batchSyncTestDriver{err: errors.New("connection refused")}, nil
		}
		return &batchSyncTestDriver{}, nil
	}
	service := &InstanceService{
		store:          stores,
		licenseService: licenseService,
		dbFactory:      factory,
		schemaSyncer:   schemasync.NewSyncer(stores, factory, licenseService, nil),
	}

	_, err = service.BatchSyncInstances(ctx, request)

	synced := map[string]bool{}
	for _, instanceID := range instanceIDs {
		instance, err := stores.GetInstanceByResourceID(ctx, instanceID)
		require.NoError(t, err)
		synced[instanceID] = instance.Metadata.LastSyncTime != nil
	}
	require.Equal(t, map[string]bool{"first": true, "bad": false, "last": true}, synced)

	require.Equal(t, connect.CodeInternal, connect.CodeOf(err))
	require.ErrorContains(t, err, "failed to sync projects/project-a/instances/bad: ")
	require.ErrorContains(t, err, "connection refused")
	require.NotContains(t, err.Error(), "instances/first")
	require.NotContains(t, err.Error(), "instances/last")
}
