package v1

import (
	"context"
	"strconv"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/google/uuid"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/types/known/timestamppb"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/bytebase/omni/v1review/code"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/dbfactory"
	"github.com/bytebase/bytebase/backend/enterprise/licensetest"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/ai"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/store"
)

func TestCloudVCSProviderUserLimit(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	const workspace = "cloud"
	_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{
		ResourceID: workspace,
		Payload:    &storepb.WorkspacePayload{PricingVersion: storepb.WorkspacePayload_CLOUD},
	}, "admin@example.com")
	require.NoError(t, err)
	licensetest.NewCloudService(t, stores)
	service := NewReleaseService(stores, nil, nil)
	touch := func(id int) error {
		return service.touchVCSProviderUser(ctx, workspace, &v1pb.VCSUser{VcsType: v1pb.VCSType_GITHUB, UserId: strconv.Itoa(id)})
	}
	for i := range 10 {
		require.NoError(t, touch(i))
	}
	require.NoError(t, touch(0))
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(touch(10)))
	_, err = db.ExecContext(ctx, `
		UPDATE vcs_provider_user SET last_seen_at = now() - interval '91 days'
		WHERE workspace = $1 AND vcs_type = $2 AND user_id = '1'
	`, workspace, v1pb.VCSType_GITHUB.String())
	require.NoError(t, err)
	require.NoError(t, touch(10))
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(touch(1)))
	billing, err := stores.GetSubscriptionByWorkspace(ctx, workspace)
	require.NoError(t, err)
	require.Nil(t, billing)

	ok, err := stores.CompareAndSwapCloudSubscription(ctx, workspace, nil, &storepb.SubscriptionPayload{
		Plan: storepb.SubscriptionPayload_CLOUD, Status: storepb.SubscriptionPayload_ACTIVE,
		Seat: 11, StripeSubscriptionId: "sub_test", ExpiresAt: timestamppb.New(time.Now().Add(time.Hour)),
	})
	require.NoError(t, err)
	require.True(t, ok)
	paid, err := stores.GetSubscriptionByWorkspace(ctx, workspace)
	require.NoError(t, err)
	require.NoError(t, touch(1))
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(touch(11)))
	occupied, err := stores.CountSeatOccupyingUsers(ctx, workspace)
	require.NoError(t, err)
	require.Equal(t, 1, occupied)
	billing, err = stores.GetSubscriptionByWorkspace(ctx, workspace)
	require.NoError(t, err)
	require.Equal(t, paid.Etag, billing.Etag)

	_, err = db.ExecContext(ctx, `UPDATE subscription SET payload = '{"plan":"CLOUD","seat":"invalid"}' WHERE workspace = $1`, workspace)
	require.NoError(t, err)
	require.NoError(t, touch(1), "active authors do not need a billing read")
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(touch(11)))
}

// A target that names another project is malformed. Anything else that is not the
// project's own live database under its canonical name is not found, so the answer
// never says what lives in a project the caller cannot see.
func TestCheckReleaseTargets(t *testing.T) {
	t.Parallel()
	ctx, stores := newDatabaseBatchFixture(t)
	// The revisions differ from the checked file, so each target reports one
	// result without running the review.
	_, err := stores.GetDB().ExecContext(ctx, `
		INSERT INTO db_schema (instance, db_name) SELECT instance, name FROM db;
		INSERT INTO revision (instance, db_name, version, payload)
			SELECT instance, name, '1', '{"type": "VERSIONED", "sheetSha256": "applied"}' FROM db;
	`)
	require.NoError(t, err)
	_, err = stores.CreateDatabaseGroup(ctx, &store.DatabaseGroupMessage{
		ProjectID:  "project-a",
		ResourceID: "apps",
		Title:      "apps",
		Expression: &expr.Expr{Expression: `resource.database_name == "app"`},
	})
	require.NoError(t, err)
	const group = "projects/project-a/databaseGroups/apps"
	service := NewReleaseService(stores, nil, nil)

	notFound := func(name string) string { return "not_found: database " + name + " not found" }
	for _, tc := range []struct {
		name         string
		project      string
		samplingSize int
		targets      []string
		want         []string
		wantErr      string
	}{
		{name: "in target order with duplicates", targets: []string{stagingApp, teamApp, prodApp, stagingApp}, want: []string{stagingApp, teamApp, prodApp, stagingApp}},
		{name: "group between databases", targets: []string{prodOrders, group, stagingApp}, want: []string{prodOrders, prodApp, stagingApp, teamApp, stagingApp}},
		{name: "missing before unsupported", targets: []string{prodApp, prodMissing, "malformed"}, wantErr: notFound(prodMissing)},
		{name: "unsupported before missing", targets: []string{prodApp, "malformed", prodMissing}, wantErr: `invalid_argument: unsupported target "malformed"`},
		{name: "missing before a missing group", targets: []string{prodMissing, group + "-missing"}, wantErr: notFound(prodMissing)},
		{name: "missing group before missing", targets: []string{group + "-missing", prodMissing}, wantErr: `not_found: database group "apps-missing" not found`},
		{name: "name exists on another instance only", targets: []string{prodOrders, stagingOrders}, wantErr: notFound(stagingOrders)},
		{name: "another project", targets: []string{prodHidden}, wantErr: notFound(prodHidden)},
		{name: "another workspace", targets: []string{foreignApp}, wantErr: notFound(foreignApp)},
		{name: "deleted database", targets: []string{prodDropped}, wantErr: notFound(prodDropped)},
		{name: "archived instance", targets: []string{archivedApp}, wantErr: notFound(archivedApp)},
		{name: "project instance without its project", targets: []string{teamAppBare}, wantErr: notFound(teamAppBare)},
		{name: "project instance through another project", project: "project-b", targets: []string{teamAppWrong}, wantErr: notFound(teamAppWrong)},
		{name: "target naming another project before missing", targets: []string{teamAppWrong, prodMissing}, wantErr: `invalid_argument: database target "` + teamAppWrong + `" does not belong to project "project-a"`},
		{name: "sampled databases", samplingSize: 2, targets: []string{stagingApp, teamApp, prodApp, prodOrders}, want: []string{stagingApp, teamApp}},
		{name: "sampled group", samplingSize: 2, targets: []string{group}, want: []string{prodApp, stagingApp}},
		{name: "sample across a database and a group", samplingSize: 2, targets: []string{prodOrders, group}, want: []string{prodOrders, prodApp}},
		{name: "sample larger than the targets", samplingSize: 9, targets: []string{group}, want: []string{prodApp, stagingApp, teamApp}},
		{name: "missing outside the sample", samplingSize: 1, targets: []string{prodApp, prodMissing}, wantErr: notFound(prodMissing)},
	} {
		project := tc.project
		if project == "" {
			project = "project-a"
		}
		_, err := stores.GetDB().ExecContext(ctx, `UPDATE project SET setting = jsonb_build_object('ciSamplingSize', $1::int) WHERE resource_id = $2`, tc.samplingSize, project)
		require.NoError(t, err, tc.name)
		resp, err := service.CheckRelease(ctx, &v1pb.CheckReleaseRequest{
			Parent:  common.FormatProject(project),
			Targets: tc.targets,
			Release: &v1pb.Release{
				Type:  v1pb.Release_VERSIONED,
				Files: []*v1pb.Release_File{{Path: "1.sql", Version: "1", Statement: []byte("SELECT 1")}},
			},
		})
		if tc.wantErr != "" {
			require.EqualError(t, err, tc.wantErr, tc.name)
			continue
		}
		require.NoError(t, err, tc.name)
		var got []string
		for _, result := range resp.Results {
			got = append(got, result.Target)
		}
		require.Equal(t, tc.want, got, tc.name)
	}
}

type releaseCheckDriver struct {
	db.Driver
	onClose func()
}

func (d *releaseCheckDriver) Close(context.Context) error {
	d.onClose()
	return nil
}

func (*releaseCheckDriver) CountAffectedRows(context.Context, string) (int64, error) {
	return 1, nil
}

// The files of a database share one driver, which is closed before the next
// database's opens. A failed open is the result of each file.
func TestCheckReleaseSharesDatabaseDriver(t *testing.T) {
	t.Parallel()
	ctx, stores := newDatabaseBatchFixture(t)
	_, err := stores.GetDB().ExecContext(ctx, `
		UPDATE instance SET metadata = '{"engine": "POSTGRES", "dataSources": [{"id": "admin", "type": "ADMIN"}]}' WHERE resource_id = 'prod';
		INSERT INTO db_schema (instance, db_name) SELECT instance, name FROM db;
	`)
	require.NoError(t, err)

	var events []string
	dbFactory := dbfactory.New(stores, nil)
	dbFactory.OpenDriver = func(_ context.Context, _ storepb.Engine, config db.ConnectionConfig) (db.Driver, error) {
		name := config.ConnectionContext.DatabaseName
		if len(events) == 0 {
			events = append(events, "refuse "+name)
			return nil, errors.New("connection refused")
		}
		events = append(events, "open "+name)
		return &releaseCheckDriver{onClose: func() { events = append(events, "close "+name) }}, nil
	}

	var files []*v1pb.Release_File
	for _, version := range []string{"1", "2", "3"} {
		files = append(files, &v1pb.Release_File{Path: version + ".sql", Version: version, Statement: []byte("DELETE FROM t WHERE id = " + version)})
	}
	resp, err := NewReleaseService(stores, dbFactory, nil).CheckRelease(ctx, &v1pb.CheckReleaseRequest{
		Parent:  common.FormatProject("project-a"),
		Targets: []string{prodApp, prodOrders},
		Release: &v1pb.Release{Type: v1pb.Release_VERSIONED, Files: files},
	})
	require.NoError(t, err)
	require.Equal(t, []string{"refuse app", "open orders", "close orders"}, events)

	require.Len(t, resp.Results, 6)
	for _, result := range resp.Results[:3] {
		require.Len(t, result.Advices, 1)
		require.Equal(t, "Failed to check", result.Advices[0].Title)
		require.Equal(t, "failed to get SQL summary report: connection refused", result.Advices[0].Content)
	}
	for _, result := range resp.Results[3:] {
		require.Equal(t, int64(1), result.AffectedRows, "%s on %s", result.File, result.Target)
	}
}

// An engine with neither a statement report nor SQL review is checked without
// connecting, so a broken connection does not fail its files.
func TestCheckReleaseWithoutDriver(t *testing.T) {
	t.Parallel()
	ctx, stores := newDatabaseBatchFixture(t)
	_, err := stores.GetDB().ExecContext(ctx, `INSERT INTO db_schema (instance, db_name) SELECT instance, name FROM db`)
	require.NoError(t, err)
	dbFactory := dbfactory.New(stores, nil)
	dbFactory.OpenDriver = func(context.Context, storepb.Engine, db.ConnectionConfig) (db.Driver, error) {
		return nil, errors.New("connection refused")
	}
	for engine, want := range map[storepb.Engine]int{
		storepb.Engine_CLICKHOUSE: 0,
		storepb.Engine_MONGODB:    0,
		storepb.Engine_POSTGRES:   1,
	} {
		_, err := stores.GetDB().ExecContext(ctx, `UPDATE instance SET metadata = jsonb_build_object('engine', $1::text, 'dataSources', '[{"id": "admin", "type": "ADMIN"}]'::jsonb) WHERE resource_id = 'prod'`, engine.String())
		require.NoError(t, err, engine)
		resp, err := NewReleaseService(stores, dbFactory, nil).CheckRelease(ctx, &v1pb.CheckReleaseRequest{
			Parent:  common.FormatProject("project-a"),
			Targets: []string{prodApp},
			Release: &v1pb.Release{
				Type:  v1pb.Release_VERSIONED,
				Files: []*v1pb.Release_File{{Path: "1.sql", Version: "1", Statement: []byte("SELECT 1")}},
			},
		})
		require.NoError(t, err, engine)
		require.Len(t, resp.Results, 1, engine)
		failures := 0
		for _, advice := range resp.Results[0].Advices {
			if advice.Status != v1pb.Advice_SUCCESS {
				failures++
			}
		}
		require.Equal(t, want, failures, engine)
	}
}

func TestCheckReleaseRecordsOneSessionForAllItsDatabases(t *testing.T) {
	t.Parallel()
	ctx, stores := newDatabaseBatchFixture(t)
	_, err := stores.GetDB().ExecContext(ctx, `
		UPDATE instance SET metadata = '{"engine": "CLICKHOUSE"}' WHERE resource_id = 'prod';
		INSERT INTO db_schema (instance, db_name) SELECT instance, name FROM db;
	`)
	require.NoError(t, err)
	setFakeAIProvider(ctx, t, stores)
	log := &usageLog{}
	service := NewReleaseService(stores, dbfactory.New(stores, nil), log)

	sessions := make(map[string]bool)
	for _, tc := range []struct {
		name        string
		releaseType v1pb.Release_Type
		caller      *store.UserMessage
		actor       string
	}{
		{name: "a person", releaseType: v1pb.Release_VERSIONED, caller: &store.UserMessage{Email: "ann@example.com", Type: storepb.PrincipalType_END_USER}, actor: "users/ann@example.com"},
		{name: "a person's declarative release", releaseType: v1pb.Release_DECLARATIVE, caller: &store.UserMessage{Email: "ann@example.com", Type: storepb.PrincipalType_END_USER}, actor: "users/ann@example.com"},
		{name: "a service account", releaseType: v1pb.Release_VERSIONED, caller: &store.UserMessage{Email: "ci@service.example.com", Type: storepb.PrincipalType_SERVICE_ACCOUNT}},
		{name: "a workload identity", releaseType: v1pb.Release_VERSIONED, caller: &store.UserMessage{Email: "ci@workload.example.com", Type: storepb.PrincipalType_WORKLOAD_IDENTITY}},
	} {
		*log = nil
		_, err := service.CheckRelease(context.WithValue(ctx, common.UserContextKey, tc.caller), &v1pb.CheckReleaseRequest{
			Parent:  common.FormatProject("project-a"),
			Targets: []string{prodApp, prodOrders},
			Release: &v1pb.Release{
				Type:  tc.releaseType,
				Files: []*v1pb.Release_File{{Path: "1.sql", Version: "1", Statement: []byte("SELECT 1")}},
			},
			CustomRules: "Every table has a primary key.",
		})
		require.NoError(t, err, tc.name)

		require.Len(t, *log, 2, tc.name)
		session := (*log)[0].Session
		require.NoError(t, uuid.Validate(session), tc.name)
		require.False(t, sessions[session], "%s: the session of another check", tc.name)
		sessions[session] = true
		want := ai.Usage{
			Recorder:  log,
			Workspace: "default",
			Actor:     tc.actor,
			ProjectID: "project-a",
			Feature:   storepb.AIUsage_RELEASE_CHECK,
			Session:   session,
		}
		require.Equal(t, usageLog{want, want}, *log, tc.name)
	}
}

// The first database reports an error for every file, so the check stops once
// the second has reported the maximum number of warnings about applied files.
func TestCheckReleaseStopsAtMaximumAdvices(t *testing.T) {
	t.Parallel()
	ctx, stores := newDatabaseBatchFixture(t)
	const fileCount = common.MaximumAdvicePerStatus + 10
	_, err := stores.GetDB().ExecContext(ctx, `
		UPDATE instance SET metadata = '{"engine": "POSTGRES", "dataSources": [{"id": "admin", "type": "ADMIN"}]}' WHERE resource_id = 'prod';
		INSERT INTO db_schema (instance, db_name) SELECT instance, name FROM db;
		INSERT INTO revision (instance, db_name, version, payload) VALUES ('prod', 'orders', '1000', '{"type": "DECLARATIVE"}');
		INSERT INTO revision (instance, db_name, version, payload)
			SELECT 'prod', 'orders', version, '{"type": "VERSIONED", "sheetSha256": "applied"}' FROM generate_series(1, 100) version;
	`)
	require.NoError(t, err)
	dbFactory := dbfactory.New(stores, nil)
	dbFactory.OpenDriver = func(context.Context, storepb.Engine, db.ConnectionConfig) (db.Driver, error) {
		return nil, errors.New("connection refused")
	}

	for _, releaseType := range []v1pb.Release_Type{v1pb.Release_VERSIONED, v1pb.Release_DECLARATIVE} {
		var files []*v1pb.Release_File
		for i := range fileCount {
			version := strconv.Itoa(i + 1)
			files = append(files, &v1pb.Release_File{Path: version + ".sql", Version: version, Statement: []byte("SELEC")})
		}
		resp, err := NewReleaseService(stores, dbFactory, nil).CheckRelease(ctx, &v1pb.CheckReleaseRequest{
			Parent:  common.FormatProject("project-a"),
			Targets: []string{prodApp, prodOrders},
			Release: &v1pb.Release{Type: releaseType, Files: files},
		})
		require.NoError(t, err, releaseType)
		require.Len(t, resp.Results, fileCount+common.MaximumAdvicePerStatus, releaseType)
		require.Equal(t, "Applied file has been modified", resp.Results[fileCount].Advices[0].Title, releaseType)
	}
}

func TestReleaseSDLDropAdvices(t *testing.T) {
	meta := store.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{Name: "app", Schemas: []*metadatapb.SchemaMetadata{{
		Name:   "public",
		Tables: []*metadatapb.TableMetadata{{Name: "t", Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "integer"}}}},
	}}}, nil, nil, storepb.Engine_POSTGRES, false)

	t.Run("a dropped table", func(t *testing.T) {
		advices := releaseSDLDropAdvices(storepb.Engine_POSTGRES, "", nil, meta, "")
		require.Len(t, advices, 1)
		require.Equal(t, int32(code.SDLDropOperation), advices[0].Code)
	})

	t.Run("a database never synced", func(t *testing.T) {
		advices := releaseSDLDropAdvices(storepb.Engine_POSTGRES, "", nil, nil, "")
		require.Len(t, advices, 1)
		require.Equal(t, storepb.Advice_WARNING, advices[0].Status)
		require.Equal(t, "DROP check skipped", advices[0].Title)
	})

	t.Run("a schema change that cannot be computed", func(t *testing.T) {
		advices := releaseSDLDropAdvices(storepb.Engine_POSTGRES, "CREATE TABL t (id integer);", nil, meta, "")
		require.Len(t, advices, 1)
		require.Equal(t, storepb.Advice_ERROR, advices[0].Status)
		require.Equal(t, "Schema change cannot be computed", advices[0].Title)
	})

	t.Run("a release with a syntax error", func(t *testing.T) {
		files := []*v1pb.Release_File{
			{Path: "a.sql", Statement: []byte("CREATE TABLE public.u (id integer);")},
			{Path: "b.sql", Statement: []byte("CREATE TABL public.v (id integer);")},
		}
		syntaxAdvices := releaseSyntaxAdvices(storepb.Engine_POSTGRES, files)
		require.Empty(t, syntaxAdvices[0])
		require.NotEmpty(t, syntaxAdvices[1])
		require.Empty(t, releaseSDLDropAdvices(storepb.Engine_POSTGRES, "", syntaxAdvices, meta, ""))
	})
}

func TestCheckReleaseResultFacts(t *testing.T) {
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	metaDB, stores, _ := testcontainer.NewMetadataDB(t)
	pgContainer := testcontainer.SharedPgContainer(t)
	dbName, _ := testcontainer.NewPgDatabase(t)
	_, err := metaDB.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('default');
		INSERT INTO project (resource_id, workspace, name) VALUES ('project-a', 'default', 'Project A');`)
	require.NoError(t, err)
	dbFactory := dbfactory.New(stores, newEnterpriseLicenseService(ctx, t, stores))
	service := NewReleaseService(stores, dbFactory, nil)

	check := func(instanceID string, engine storepb.Engine, statement string) *v1pb.CheckReleaseResponse_CheckResult {
		_, err := stores.CreateInstance(ctx, &store.InstanceMessage{
			ResourceID: instanceID,
			Workspace:  "default",
			Metadata: &storepb.Instance{
				Engine: engine,
				DataSources: []*storepb.DataSource{{
					Id:       "admin",
					Type:     storepb.DataSourceType_ADMIN,
					Host:     pgContainer.GetHost(),
					Port:     pgContainer.GetPort(),
					Username: "postgres",
					Password: "root-password",
				}},
			},
		})
		require.NoError(t, err)
		_, err = stores.UpsertDatabase(ctx, &store.DatabaseMessage{
			InstanceID:   instanceID,
			DatabaseName: dbName,
			ProjectID:    "project-a",
			Metadata:     &storepb.DatabaseMetadata{},
		})
		require.NoError(t, err)
		_, err = stores.UpsertDBSchema(ctx, instanceID, dbName, &metadatapb.DatabaseSchemaMetadata{
			Name:    dbName,
			Schemas: []*metadatapb.SchemaMetadata{{Name: "public"}},
		}, nil, time.Now())
		require.NoError(t, err)
		resp, err := service.CheckRelease(ctx, &v1pb.CheckReleaseRequest{
			Parent:  common.FormatProject("project-a"),
			Targets: []string{common.FormatDatabase(instanceID, dbName)},
			Release: &v1pb.Release{
				Type:  v1pb.Release_VERSIONED,
				Files: []*v1pb.Release_File{{Path: "1.sql", Version: "1", Statement: []byte(statement)}},
			},
		})
		require.NoError(t, err)
		require.Len(t, resp.Results, 1)
		return resp.Results[0]
	}

	reviewed := check("reviewed", storepb.Engine_POSTGRES, "CREATE TABLE t (id integer);")
	require.Empty(t, reviewed.Advices)

	// CockroachDB has no rule-based reviewer: its one advice says so, at a
	// level the action's pull request output skips.
	notReviewed := check("not-reviewed", storepb.Engine_COCKROACHDB, "CREATE TABLE t (id integer);")
	require.Len(t, notReviewed.Advices, 1)
	require.Equal(t, v1pb.Advice_SUCCESS, notReviewed.Advices[0].Status)
	require.Equal(t, int32(code.Unsupported), notReviewed.Advices[0].Code)

	syntaxError := check("syntax-error", storepb.Engine_POSTGRES, "CREATE TABL t (id integer);")
	require.NotEmpty(t, syntaxError.Advices)
	for _, advice := range syntaxError.Advices {
		require.NotEqual(t, int32(code.Unsupported), advice.Code)
	}
}
