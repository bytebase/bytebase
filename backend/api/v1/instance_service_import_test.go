package v1

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	statuspb "google.golang.org/genproto/googleapis/rpc/status"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

func neonImportEntry(id, branch string) *v1pb.InstanceImport {
	return &v1pb.InstanceImport{
		InstanceId:         id,
		Instance:           &v1pb.Instance{Title: id},
		Username:           "owner",
		ConnectionDatabase: "app",
		Source:             &v1pb.InstanceImport_NeonBranch{NeonBranch: &v1pb.NeonBranchSource{ProjectId: "project", BranchId: branch}},
	}
}

func neonImportRequest(entries ...*v1pb.InstanceImport) *v1pb.ImportInstancesRequest {
	return &v1pb.ImportInstancesRequest{
		Credential: &v1pb.ImportInstancesRequest_NeonCredential{NeonCredential: &v1pb.NeonCredential{ApiKey: "key"}},
		Imports:    entries,
	}
}

func statusErrorInfo(t *testing.T, status *statuspb.Status) *errdetails.ErrorInfo {
	t.Helper()
	for _, detail := range status.GetDetails() {
		info := &errdetails.ErrorInfo{}
		if detail.UnmarshalTo(info) == nil {
			return info
		}
	}
	return &errdetails.ErrorInfo{}
}

func violatedFields(t *testing.T, err error) []string {
	t.Helper()
	var connectErr *connect.Error
	require.ErrorAs(t, err, &connectErr)
	require.Equal(t, connect.CodeInvalidArgument, connectErr.Code())
	status := importStatus(connectErr)
	require.Empty(t, statusErrorInfo(t, status).Reason)
	var fields []string
	for _, detail := range status.Details {
		badRequest := &errdetails.BadRequest{}
		if detail.UnmarshalTo(badRequest) != nil {
			continue
		}
		for _, violation := range badRequest.FieldViolations {
			fields = append(fields, violation.Field)
		}
	}
	return fields
}

func TestImportAdmission(t *testing.T) {
	require.NoError(t, validateImportRequest(neonImportRequest(neonImportEntry("one", "one"), neonImportEntry("two", "two"))))
	require.EqualError(t,
		validateImportRequest(neonImportRequest(neonImportEntry("same", "one"), neonImportEntry("same", "two"))),
		"invalid_argument: imports[1].instance_id: duplicates imports[0].instance_id")

	edited := func(edit func(*v1pb.InstanceImport)) []*v1pb.InstanceImport {
		entry := neonImportEntry("one", "one")
		edit(entry)
		return []*v1pb.InstanceImport{neonImportEntry("zero", "zero"), entry}
	}
	for _, tc := range []struct {
		name    string
		request *v1pb.ImportInstancesRequest
		field   string
	}{
		{name: "no credential", request: &v1pb.ImportInstancesRequest{Imports: []*v1pb.InstanceImport{neonImportEntry("one", "one")}}, field: "credential"},
		{name: "source without its credential", request: &v1pb.ImportInstancesRequest{Imports: []*v1pb.InstanceImport{neonImportEntry("one", "one")}}, field: "imports[0].neon_branch"},
		{name: "empty API key", request: &v1pb.ImportInstancesRequest{Credential: &v1pb.ImportInstancesRequest_NeonCredential{NeonCredential: &v1pb.NeonCredential{}}, Imports: []*v1pb.InstanceImport{neonImportEntry("one", "one")}}, field: "neon_credential.api_key"},
		{name: "no entries", request: neonImportRequest(), field: "imports"},
		{name: "too many entries", request: neonImportRequest(make([]*v1pb.InstanceImport, importEntryLimit+1)...), field: "imports"},
		{name: "nil entry", request: neonImportRequest(neonImportEntry("zero", "zero"), nil), field: "imports[1]"},
		{name: "invalid instance ID", request: neonImportRequest(edited(func(e *v1pb.InstanceImport) { e.InstanceId = "Not Valid" })...), field: "imports[1].instance_id"},
		{name: "duplicate instance ID", request: neonImportRequest(neonImportEntry("same", "one"), neonImportEntry("same", "two")), field: "imports[1].instance_id"},
		{name: "duplicate source", request: neonImportRequest(neonImportEntry("one", "same"), neonImportEntry("two", "same")), field: "imports[1].source"},
		{name: "no instance", request: neonImportRequest(edited(func(e *v1pb.InstanceImport) { e.Instance = nil })...), field: "imports[1].instance"},
		{name: "blank title", request: neonImportRequest(edited(func(e *v1pb.InstanceImport) { e.Instance.Title = " " })...), field: "imports[1].instance.title"},
		{name: "negative sync interval", request: neonImportRequest(edited(func(e *v1pb.InstanceImport) { e.Instance.SyncInterval = durationpb.New(-1) })...), field: "imports[1].instance.sync_interval"},
		{name: "engine stated", request: neonImportRequest(edited(func(e *v1pb.InstanceImport) { e.Instance.Engine = v1pb.Engine_MYSQL })...), field: "imports[1].instance.engine"},
		{name: "vendor stated", request: neonImportRequest(edited(func(e *v1pb.InstanceImport) { e.Instance.Vendor = v1pb.Vendor_NEON })...), field: "imports[1].instance.vendor"},
		{name: "data source stated", request: neonImportRequest(edited(func(e *v1pb.InstanceImport) { e.Instance.DataSources = []*v1pb.DataSource{{Host: "db.example.com"}} })...), field: "imports[1].instance.data_sources"},
		{name: "no username", request: neonImportRequest(edited(func(e *v1pb.InstanceImport) { e.Username = "" })...), field: "imports[1].username"},
		{name: "no connection database", request: neonImportRequest(edited(func(e *v1pb.InstanceImport) { e.ConnectionDatabase = "" })...), field: "imports[1].connection_database"},
		{name: "empty supplied password", request: neonImportRequest(edited(func(e *v1pb.InstanceImport) { e.Password = new("") })...), field: "imports[1].password"},
		{name: "no source", request: neonImportRequest(edited(func(e *v1pb.InstanceImport) { e.Source = nil })...), field: "imports[1].source"},
		{name: "malformed Neon project ID", request: neonImportRequest(edited(func(e *v1pb.InstanceImport) { e.GetNeonBranch().ProjectId = "../secrets" })...), field: "imports[1].neon_branch.project_id"},
		{name: "malformed Neon branch ID", request: neonImportRequest(edited(func(e *v1pb.InstanceImport) { e.GetNeonBranch().BranchId = "" })...), field: "imports[1].neon_branch.branch_id"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Contains(t, violatedFields(t, validateImportRequest(tc.request)), tc.field)
		})
	}
}

func TestImportParallelOrderingAndOutcomes(t *testing.T) {
	var entries []*v1pb.InstanceImport
	for _, id := range []string{"one", "two", "three", "four", "five"} {
		entries = append(entries, neonImportEntry(id, id))
	}
	entered := make(chan struct{}, importWorkerCount)
	release := make(chan struct{})
	var active, maxActive atomic.Int32
	operations := importOperations{
		resolve: func(_ context.Context, entry *v1pb.InstanceImport) (*importTarget, error) {
			n := active.Add(1)
			for old := maxActive.Load(); n > old; old = maxActive.Load() {
				if maxActive.CompareAndSwap(old, n) {
					break
				}
			}
			entered <- struct{}{}
			<-release
			active.Add(-1)
			if entry.InstanceId == "two" {
				return nil, newVendorError(connect.CodeFailedPrecondition, reasonVendorPasswordRequired, "Enter the database role password", v1pb.Vendor_NEON)
			}
			return &importTarget{engine: v1pb.Engine_POSTGRES, vendor: v1pb.Vendor_NEON, dataSource: &v1pb.DataSource{Host: "ep.neon.tech"}}, nil
		},
		create: func(_ context.Context, req *connect.Request[v1pb.CreateInstanceRequest]) (*connect.Response[v1pb.Instance], error) {
			if !req.Msg.ValidateOnly && req.Msg.InstanceId == "three" {
				return nil, instanceWriteError(&store.InstanceCommitError{Err: errors.New("commit response lost")})
			}
			return connect.NewResponse(&v1pb.Instance{Name: "instances/" + req.Msg.InstanceId}), nil
		},
	}
	done := make(chan []*v1pb.InstanceImportResult, 1)
	go func() {
		done <- runImport(context.Background(), neonImportRequest(entries...), true, operations)
	}()
	for range importWorkerCount {
		<-entered
	}
	require.Equal(t, int32(importWorkerCount), active.Load())
	close(release)
	results := <-done
	require.LessOrEqual(t, maxActive.Load(), int32(importWorkerCount))
	require.Len(t, results, 5)
	require.Equal(t, "instances/one", results[0].GetImported().Name)
	require.Equal(t, v1pb.InstanceImportFailure_NOT_CREATED, results[1].GetFailure().CreationOutcome)
	require.Equal(t, reasonVendorPasswordRequired, statusErrorInfo(t, results[1].GetFailure().Status).Reason)
	require.Equal(t, v1pb.InstanceImportFailure_UNKNOWN, results[2].GetFailure().CreationOutcome)
	require.Equal(t, reasonInstanceCreationFailed, statusErrorInfo(t, results[2].GetFailure().Status).Reason)
	require.Equal(t, "instances/five", results[4].GetImported().Name)
}

func TestImportCanceledRequestDoesNotCreate(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	results := runImport(ctx, neonImportRequest(neonImportEntry("one", "one")), true, importOperations{})
	failure := results[0].GetFailure()
	require.Equal(t, v1pb.InstanceImportFailure_NOT_CREATED, failure.CreationOutcome)
	require.Equal(t, int32(connect.CodeCanceled), failure.Status.Code)
	require.Equal(t, reasonRequestCanceled, statusErrorInfo(t, failure.Status).Reason)
}

func TestImportActivationFollowsLicense(t *testing.T) {
	for _, tc := range []struct {
		name           string
		unified        bool
		activatedLimit int
		want           bool
	}{
		{name: "unified license", unified: true, activatedLimit: 10, want: true},
		{name: "split license with activated instances", activatedLimit: 5, want: true},
		{name: "unlimited activated instances", activatedLimit: math.MaxInt, want: true},
		{name: "no activated instances", activatedLimit: 0, want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, importActivation(tc.unified, tc.activatedLimit))
		})
	}
}

func TestImportBuildsInstanceFromResolvedSource(t *testing.T) {
	entry := neonImportEntry("one", "one")
	entry.Instance.Environment = new("environments/prod")
	entry.Instance.ExternalLink = "https://console.example.com"
	entry.Instance.SyncInterval = durationpb.New(6 * time.Hour)
	entry.Instance.Activation = true
	for _, activation := range []bool{true, false} {
		var created atomic.Int32
		operations := importOperations{
			resolve: func(context.Context, *v1pb.InstanceImport) (*importTarget, error) {
				return &importTarget{engine: v1pb.Engine_POSTGRES, vendor: v1pb.Vendor_NEON, dataSource: &v1pb.DataSource{Id: "admin", Host: "ep.example.com", Username: "owner"}}, nil
			},
			create: func(_ context.Context, req *connect.Request[v1pb.CreateInstanceRequest]) (*connect.Response[v1pb.Instance], error) {
				instance := req.Msg.Instance
				require.Equal(t, v1pb.Engine_POSTGRES, instance.Engine)
				require.Equal(t, v1pb.Vendor_NEON, instance.Vendor)
				require.Equal(t, activation, instance.Activation)
				if req.Msg.InstanceId == "one" {
					require.Equal(t, "environments/prod", instance.GetEnvironment())
					require.Equal(t, "https://console.example.com", instance.ExternalLink)
					require.Equal(t, 6*time.Hour, instance.SyncInterval.AsDuration())
				} else {
					require.Nil(t, instance.SyncInterval)
				}
				require.Equal(t, "ep.example.com", instance.DataSources[0].Host)
				if !req.Msg.ValidateOnly {
					created.Add(1)
				}
				return connect.NewResponse(&v1pb.Instance{Name: "instances/" + req.Msg.InstanceId, Activation: instance.Activation}), nil
			},
		}
		results := runImport(context.Background(), neonImportRequest(entry, neonImportEntry("two", "two")), activation, operations)
		require.Equal(t, int32(2), created.Load())
		for _, result := range results {
			require.Equal(t, activation, result.GetImported().Activation)
		}
		require.Equal(t, v1pb.Engine_ENGINE_UNSPECIFIED, entry.Instance.Engine, "the request entry is left as sent")
	}
}

// An Instance field reaches CreateInstance through an import entry unless it
// is classified here as decided by the source or the license. A new field
// fails this test until it is given a role.
func TestImportInstanceFieldRoles(t *testing.T) {
	const (
		fromEntry   = "taken from the entry"
		fromSource  = "decided by the source; rejected when set"
		fromLicense = "decided by the license; overwritten"
		serverOwned = "ignored by CreateInstance"
	)
	roles := map[string]string{
		"title":          fromEntry,
		"external_link":  fromEntry,
		"environment":    fromEntry,
		"sync_interval":  fromEntry,
		"sync_databases": fromEntry,
		"labels":         fromEntry,
		"engine":         fromSource,
		"vendor":         fromSource,
		"data_sources":   fromSource,
		"activation":     fromLicense,
		"name":           serverOwned,
		"state":          serverOwned,
		"engine_version": serverOwned,
		"roles":          serverOwned,
		"last_sync_time": serverOwned,
	}
	fields := (&v1pb.Instance{}).ProtoReflect().Descriptor().Fields()
	require.Equal(t, len(roles), fields.Len())
	for i := range fields.Len() {
		require.Contains(t, roles, string(fields.Get(i).Name()))
	}
}

func TestImportEntryErrorModel(t *testing.T) {
	connectionFailure := connect.NewError(connect.CodeInvalidArgument, errors.New("failed to connect to database: password authentication failed for user \"owner\""))
	connectionFailure.Meta().Set(connectionCategoryHeader, connectionCategoryAuthFailed)
	for _, tc := range []struct {
		name string
		// The validation pass fails when validate is set; otherwise the create pass does.
		validate bool
		err      error
		code     connect.Code
		reason   string
		outcome  v1pb.InstanceImportFailure_CreationOutcome
		metadata map[string]string
	}{
		{name: "connection test", validate: true, err: connectionFailure, code: connect.CodeFailedPrecondition, reason: reasonInstanceConnectionFailed, outcome: v1pb.InstanceImportFailure_NOT_CREATED, metadata: map[string]string{"category": connectionCategoryAuthFailed}},
		{name: "settings rejected", validate: true, err: connect.NewError(connect.CodeInvalidArgument, errors.New("invalid label")), code: connect.CodeInvalidArgument, reason: reasonInstanceSettingsInvalid, outcome: v1pb.InstanceImportFailure_NOT_CREATED},
		{name: "environment missing", validate: true, err: connect.NewError(connect.CodeNotFound, &environmentNotFoundError{id: "nope"}), code: connect.CodeInvalidArgument, reason: reasonInstanceSettingsInvalid, outcome: v1pb.InstanceImportFailure_NOT_CREATED},
		{name: "destination deleted", validate: true, err: connect.NewError(connect.CodeNotFound, errors.New("project not found")), code: connect.CodeNotFound, reason: reasonDestinationNotFound, outcome: v1pb.InstanceImportFailure_NOT_CREATED},
		{name: "validation hit a server error", validate: true, err: connect.NewError(connect.CodeInternal, errors.New("metadata read failed")), code: connect.CodeInternal, reason: reasonInstanceValidationFailed, outcome: v1pb.InstanceImportFailure_NOT_CREATED},
		{name: "canceled during validation", validate: true, err: connect.NewError(connect.CodeCanceled, context.Canceled), code: connect.CodeCanceled, reason: reasonRequestCanceled, outcome: v1pb.InstanceImportFailure_NOT_CREATED},
		{
			name: "instance limit",
			err:  instanceWriteError(&store.CapacityError{Resource: store.CapacityInstances, Count: 10, Limit: 10, Increase: 1}),
			code: connect.CodeResourceExhausted, reason: reasonInstanceLimitExceeded, outcome: v1pb.InstanceImportFailure_NOT_CREATED,
			metadata: map[string]string{"resource": "instances", "count": "10", "limit": "10", "increase": "1"},
		},
		{name: "instance ID taken", err: connect.NewError(connect.CodeAlreadyExists, errors.New("exists")), code: connect.CodeAlreadyExists, reason: reasonInstanceIDExists, outcome: v1pb.InstanceImportFailure_NOT_CREATED},
		{name: "activation limit", err: instanceWriteError(&store.CapacityError{Resource: store.CapacityActivatedInstances, Count: 3, Limit: 3, Increase: 1}), code: connect.CodeResourceExhausted, reason: reasonInstanceLimitExceeded, outcome: v1pb.InstanceImportFailure_NOT_CREATED, metadata: map[string]string{"resource": "activatedInstances", "count": "3", "limit": "3", "increase": "1"}},
		{name: "policy unavailable before commit", err: instanceWriteError(enterprise.ErrPolicyUnavailable), code: connect.CodeUnavailable, reason: reasonInstanceValidationFailed, outcome: v1pb.InstanceImportFailure_NOT_CREATED},
		{name: "insert failed", err: instanceWriteError(errors.New("owner")), code: connect.CodeInternal, reason: reasonInstanceValidationFailed, outcome: v1pb.InstanceImportFailure_NOT_CREATED},
		{name: "canceled before commit", err: connect.NewError(connect.CodeCanceled, context.Canceled), code: connect.CodeCanceled, reason: reasonRequestCanceled, outcome: v1pb.InstanceImportFailure_NOT_CREATED},
		{name: "commit response lost", err: instanceWriteError(&store.InstanceCommitError{Err: errors.New("connection reset")}), code: connect.CodeInternal, reason: reasonInstanceCreationFailed, outcome: v1pb.InstanceImportFailure_UNKNOWN},
		{name: "deadline during commit", err: connect.NewError(connect.CodeDeadlineExceeded, &store.InstanceCommitError{Err: context.DeadlineExceeded}), code: connect.CodeDeadlineExceeded, reason: reasonInstanceCreationFailed, outcome: v1pb.InstanceImportFailure_UNKNOWN},
	} {
		t.Run(tc.name, func(t *testing.T) {
			operations := importOperations{
				resolve: func(context.Context, *v1pb.InstanceImport) (*importTarget, error) {
					return &importTarget{dataSource: &v1pb.DataSource{}}, nil
				},
				create: func(_ context.Context, req *connect.Request[v1pb.CreateInstanceRequest]) (*connect.Response[v1pb.Instance], error) {
					if req.Msg.ValidateOnly == tc.validate {
						return nil, tc.err
					}
					return connect.NewResponse(&v1pb.Instance{}), nil
				},
			}
			failure := runImport(context.Background(), neonImportRequest(neonImportEntry("one", "one")), true, operations)[0].GetFailure()
			require.Equal(t, tc.outcome, failure.CreationOutcome)
			require.Equal(t, int32(tc.code), failure.Status.Code)
			info := statusErrorInfo(t, failure.Status)
			require.Equal(t, tc.reason, info.Reason)
			require.Equal(t, importErrorDomain, info.Domain)
			require.Equal(t, tc.outcome == v1pb.InstanceImportFailure_UNKNOWN, info.Reason == reasonInstanceCreationFailed, "INSTANCE_CREATION_FAILED and UNKNOWN appear only together")
			for key, value := range tc.metadata {
				require.Equal(t, value, info.Metadata[key])
			}
			require.NotContains(t, failure.Status.Message, "owner")
		})
	}
}

func TestImportDestinationError(t *testing.T) {
	missing := importDestinationError(connect.NewError(connect.CodeNotFound, errors.New("project \"projects/gone\" not found")))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(missing))
	require.Equal(t, reasonDestinationNotFound, statusErrorInfo(t, importStatus(missing)).Reason)

	malformed := importDestinationError(connect.NewError(connect.CodeInvalidArgument, errors.New("invalid instance parent")))
	require.Equal(t, []string{"parent"}, violatedFields(t, malformed))

	internal := connect.NewError(connect.CodeInternal, errors.New("store failure"))
	require.Same(t, internal, importDestinationError(internal))
}

func TestImportResourceAuthorization(t *testing.T) {
	for _, parent := range []string{"", "projects/payments"} {
		for _, entry := range []struct {
			request any
			method  string
		}{
			{&v1pb.DiscoverNeonBranchesRequest{Parent: new(parent)}, "/bytebase.v1.InstanceService/DiscoverNeonBranches"},
			{&v1pb.ImportInstancesRequest{Parent: new(parent), Imports: []*v1pb.InstanceImport{neonImportEntry("one", "foreign")}}, "/bytebase.v1.InstanceService/ImportInstances"},
		} {
			resources, err := getResourceFromRequest(context.Background(), entry.request, entry.method)
			require.NoError(t, err)
			require.Equal(t, []string{parent}, resources)
		}
	}
}

// Every other create caller shares this path, so the check is asserted where
// it is enforced and not only through the import.
func TestCreateInstanceRejectsMissingEnvironment(t *testing.T) {
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `INSERT INTO workspace(resource_id) VALUES ('default')`)
	require.NoError(t, err)
	_, err = stores.UpsertSetting(ctx, &store.SettingMessage{Workspace: "default", Name: storepb.SettingName_ENVIRONMENT, Value: &storepb.EnvironmentSetting{Environments: []*storepb.EnvironmentSetting_Environment{{Id: "prod", Title: "Prod"}}}})
	require.NoError(t, err)
	service := &InstanceService{store: stores, profile: &config.Profile{}, licenseService: newInstanceServiceTestLicenseService(t, stores)}
	request := func(id, environment string) *connect.Request[v1pb.CreateInstanceRequest] {
		return connect.NewRequest(&v1pb.CreateInstanceRequest{InstanceId: id, Instance: &v1pb.Instance{
			Title:       id,
			Engine:      v1pb.Engine_POSTGRES,
			Environment: new(environment),
			DataSources: []*v1pb.DataSource{{Id: "admin", Type: v1pb.DataSourceType_ADMIN, Host: "db.example.com"}},
		}})
	}

	_, err = service.createInstanceWithSync(ctx, request("missing-env", "environments/nope"), false)
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	var missing *environmentNotFoundError
	require.ErrorAs(t, err, &missing)
	instance, err := stores.GetInstance(ctx, &store.FindInstanceMessage{ResourceID: new("missing-env"), Workspace: "default"})
	require.NoError(t, err)
	require.Nil(t, instance)

	created, err := service.createInstanceWithSync(ctx, request("known-env", "environments/prod"), false)
	require.NoError(t, err)
	require.Equal(t, "environments/prod", created.Msg.GetEnvironment())

	unset, err := service.createInstanceWithSync(ctx, request("no-env", ""), false)
	require.NoError(t, err)
	require.Empty(t, unset.Msg.GetEnvironment())
}

func TestSampleQuotaFailureStatus(t *testing.T) {
	err := sampleProjectInstanceConnectError(errors.Join(errors.New("sample preparation failed"), &store.CapacityError{Resource: store.CapacityInstances, Count: 1, Limit: 1, Increase: 1}))
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))
	err = sampleProjectInstanceConnectError(errors.Join(errors.New("sample preparation failed"), enterprise.ErrPolicyUnavailable))
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
}

func instanceCapacityRequest(id string) *v1pb.CreateInstanceRequest {
	return &v1pb.CreateInstanceRequest{InstanceId: id, Instance: &v1pb.Instance{
		Title:       id,
		Engine:      v1pb.Engine_POSTGRES,
		DataSources: []*v1pb.DataSource{{Id: "admin", Type: v1pb.DataSourceType_ADMIN, Host: "db.example.com"}},
	}}
}

func TestSignedInstanceCapacityBypassesStalePolicy(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		saas bool
		plan v1pb.PlanType
	}{
		{name: "self-hosted", plan: v1pb.PlanType_ENTERPRISE},
		{name: "legacy-cloud", saas: true, plan: v1pb.PlanType_TEAM},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			subscriptions, createWorkspace := newTestSubscriptionService(t, tc.saas)
			ctx := createWorkspace(t, tc.name)
			service := &InstanceService{store: subscriptions.store, profile: &config.Profile{SaaS: tc.saas}, licenseService: subscriptions.licenseService}
			setLimit := func(limit int) {
				t.Helper()
				token, err := service.licenseService.CreateLicense(&enterprise.LicenseParams{Plan: tc.plan.String(), WorkspaceID: tc.name, Seats: 10, Instances: limit})
				require.NoError(t, err)
				require.NoError(t, service.store.UpdateLicense(ctx, tc.name, token))
			}
			setLimit(2)
			policy, err := service.licenseService.FeaturePolicy(ctx, tc.name)
			require.NoError(t, err)
			require.Equal(t, 2, policy.InstanceLimit)
			_, err = service.createInstanceWithSync(ctx, connect.NewRequest(instanceCapacityRequest("first")), false)
			require.NoError(t, err)

			setLimit(1)
			_, err = service.createInstanceWithSync(ctx, connect.NewRequest(instanceCapacityRequest("second")), false)
			require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))
			service.licenseService.InvalidateCache(tc.name)
			policy, err = service.licenseService.FeaturePolicy(ctx, tc.name)
			require.NoError(t, err)
			require.Equal(t, 1, policy.InstanceLimit)
			setLimit(2)
			_, err = service.createInstanceWithSync(ctx, connect.NewRequest(instanceCapacityRequest("second")), false)
			require.NoError(t, err)
			setLimit(1)
			_, err = service.UpdateInstance(ctx, connect.NewRequest(&v1pb.UpdateInstanceRequest{
				Instance:   &v1pb.Instance{Name: "instances/second", Title: "Renamed"},
				UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}},
			}))
			require.NoError(t, err)
			_, err = service.store.UpdateInstance(ctx, &store.UpdateInstanceMessage{Workspace: tc.name, ResourceID: new("second"), Deleted: new(true)})
			require.NoError(t, err)
		})
	}
}

func TestCloudInstanceCapacity(t *testing.T) {
	t.Parallel()
	ctx := context.WithValue(t.Context(), common.WorkspaceIDContextKey, "cloud")
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{
		ResourceID: "cloud",
		Payload:    &storepb.WorkspacePayload{PricingVersion: storepb.WorkspacePayload_CLOUD},
	}, "admin@example.com")
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO project (resource_id, workspace, name) VALUES ('project-a', 'cloud', 'Project A')`)
	require.NoError(t, err)
	licenses, err := enterprise.NewLicenseService(common.ReleaseModeDev, stores, true, "")
	require.NoError(t, err)
	service := &InstanceService{store: stores, profile: &config.Profile{SaaS: true}, licenseService: licenses}
	for i := range 10 {
		req := instanceCapacityRequest(fmt.Sprintf("instance-%d", i))
		if i%2 == 0 {
			req.Parent = new("projects/project-a")
		}
		_, err := service.createInstanceWithSync(ctx, connect.NewRequest(req), false)
		require.NoError(t, err)
	}
	_, err = db.ExecContext(ctx, `UPDATE project SET deleted = TRUE WHERE resource_id = 'project-a' AND workspace = 'cloud'`)
	require.NoError(t, err)
	_, err = service.createInstanceWithSync(ctx, connect.NewRequest(instanceCapacityRequest("excess")), false)
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))
	info := statusErrorInfo(t, importStatus(err))
	require.Equal(t, "CAPACITY_EXCEEDED", info.Reason)
	require.Equal(t, map[string]string{"resource": "instances", "count": "10", "limit": "10", "increase": "1"}, info.Metadata)
	projects := &ProjectService{store: stores}
	_, err = projects.UndeleteProject(ctx, connect.NewRequest(&v1pb.UndeleteProjectRequest{Name: "projects/project-a"}))
	require.NoError(t, err)

	missing := instanceCapacityRequest("missing").Instance
	missing.Name = "instances/missing"
	_, err = service.UpdateInstance(ctx, connect.NewRequest(&v1pb.UpdateInstanceRequest{
		Instance: missing, AllowMissing: true, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}},
	}))
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))
	_, err = stores.UpdateInstance(ctx, &store.UpdateInstanceMessage{Workspace: "cloud", ResourceID: new("instance-1"), Deleted: new(true)})
	require.NoError(t, err)
	results := runImport(ctx, neonImportRequest(neonImportEntry("one", "one"), neonImportEntry("two", "two")), true, importOperations{
		resolve: func(context.Context, *v1pb.InstanceImport) (*importTarget, error) {
			return &importTarget{engine: v1pb.Engine_POSTGRES, vendor: v1pb.Vendor_NEON, dataSource: &v1pb.DataSource{
				Id: "admin", Type: v1pb.DataSourceType_ADMIN, Host: "ep.neon.tech", UseSsl: true, VerifyTlsCertificate: true,
			}}, nil
		},
		create: func(ctx context.Context, req *connect.Request[v1pb.CreateInstanceRequest]) (*connect.Response[v1pb.Instance], error) {
			if req.Msg.ValidateOnly {
				// Bypass only the remote connection test; register against real metadata.
				return connect.NewResponse(req.Msg.Instance), nil
			}
			return service.createInstanceWithSync(ctx, req, false)
		},
	})
	require.Len(t, results, 2)
	imported := 0
	for _, result := range results {
		if result.GetImported() != nil {
			imported++
			continue
		}
		failure := result.GetFailure()
		require.NotNil(t, failure)
		require.Equal(t, v1pb.InstanceImportFailure_NOT_CREATED, failure.CreationOutcome)
		detail := statusErrorInfo(t, failure.Status)
		require.Equal(t, reasonInstanceLimitExceeded, detail.Reason)
		require.Equal(t, info.Metadata, detail.Metadata)
	}
	require.Equal(t, 1, imported)
	_, err = service.UndeleteInstance(ctx, connect.NewRequest(&v1pb.UndeleteInstanceRequest{Name: "instances/instance-1"}))
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))
	count, err := stores.CountActiveInstances(ctx, "cloud")
	require.NoError(t, err)
	require.Equal(t, 10, count)
}

func TestInstanceGrowthPolicyUnavailable(t *testing.T) {
	ctx := context.WithValue(t.Context(), common.WorkspaceIDContextKey, "unknown")
	_, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{
		ResourceID: "unknown",
		Payload:    &storepb.WorkspacePayload{PricingVersion: 99},
	}, "admin@example.com")
	require.NoError(t, err)
	request := instanceCapacityRequest("test")
	instance, err := convertToStoreInstance(request.InstanceId, request.Instance)
	require.NoError(t, err)
	instance.Workspace = "unknown"
	instance.Metadata.Activation = true
	_, err = stores.CreateInstance(ctx, instance)
	require.NoError(t, err)
	licenses, err := enterprise.NewLicenseService(common.ReleaseModeDev, stores, true, "")
	require.NoError(t, err)
	service := &InstanceService{store: stores, profile: &config.Profile{SaaS: true}, licenseService: licenses}
	_, err = service.ImportInstances(ctx, connect.NewRequest(neonImportRequest(neonImportEntry("one", "branch"))))
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
	request.InstanceId = "another"
	_, err = service.CreateInstance(ctx, connect.NewRequest(request))
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
	patch := &v1pb.UpdateInstanceRequest{
		Instance:   &v1pb.Instance{Name: "instances/test", Title: "Updated"},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}},
	}
	_, err = service.UpdateInstance(ctx, connect.NewRequest(patch))
	require.NoError(t, err)
	patch.UpdateMask.Paths = []string{"activation"}
	_, err = service.UpdateInstance(ctx, connect.NewRequest(patch))
	require.NoError(t, err)
	patch.Instance.Activation = true
	_, err = service.UpdateInstance(ctx, connect.NewRequest(patch))
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
	_, err = stores.UpdateInstance(ctx, &store.UpdateInstanceMessage{Workspace: "unknown", ResourceID: new("test"), Deleted: new(true)})
	require.NoError(t, err)
	_, err = service.UndeleteInstance(ctx, connect.NewRequest(&v1pb.UndeleteInstanceRequest{Name: "instances/test"}))
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
}
