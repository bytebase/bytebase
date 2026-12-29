package v1

import (
	"context"
	"io"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/encoding/protojson"

	omnianalysis "github.com/bytebase/omni/analysis"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/permission"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/component/query"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/parser"
	"github.com/bytebase/bytebase/backend/store"
)

func TestSQLIAMDatabaseResourceUsesCanonicalInstanceScope(t *testing.T) {
	t.Parallel()
	projectID := "project-a"
	projectInstance := &store.InstanceMessage{ResourceID: "instance-a", ProjectID: &projectID}
	workspaceInstance := &store.InstanceMessage{ResourceID: "instance-b"}
	database := &store.DatabaseMessage{DatabaseName: "app"}
	projectDatabaseName := formatDatabaseResourceName(projectInstance, &store.DatabaseMessage{
		InstanceID:   projectInstance.ResourceID,
		DatabaseName: database.DatabaseName,
	})

	require.Equal(t,
		"projects/project-a/instances/instance-a/databases/app",
		projectDatabaseName,
	)
	require.Equal(t,
		"instances/instance-b/databases/app",
		formatDatabaseResourceName(workspaceInstance, &store.DatabaseMessage{
			InstanceID:   workspaceInstance.ResourceID,
			DatabaseName: database.DatabaseName,
		}),
	)

	attributes := map[string]any{common.CELAttributeResourceDatabase: projectDatabaseName}
	allowed, err := query.EvaluateQueryExportPolicyCondition(
		`resource.database == "projects/project-a/instances/instance-a/databases/app"`, attributes)
	require.NoError(t, err)
	require.True(t, allowed)

	allowed, err = query.EvaluateQueryExportPolicyCondition(
		`resource.database == "instances/instance-a/databases/app"`, attributes)
	require.NoError(t, err)
	require.False(t, allowed)
	require.Equal(t,
		"projects/project-a/instances/instance-a/databases/app/schemas/public/tables/users",
		formatWriteTargetResource(projectDatabaseName, "public", "users"),
	)
}

// TestExportRejectsRetiredRolloutNames pins the retired export-data routes:
// rollout/stage names must fail name parsing with InvalidArgument, not fall
// through as 500s.
func TestExportRejectsRetiredRolloutNames(t *testing.T) {
	t.Parallel()
	ctx := context.WithValue(context.Background(), common.UserContextKey, &store.UserMessage{Email: "u@example.com"})
	s := &SQLService{}
	for _, name := range []string{
		"projects/p/plans/1/rollout",
		"projects/p/plans/1/rollout/stages/dev",
	} {
		_, err := s.Export(ctx, &v1pb.ExportRequest{Name: name, Statement: "SELECT 1"})
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "name %q", name)
	}
}

func TestRequiresAdminDataSourceForSQLServer(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	require.False(t, requiresAdminDataSource(ctx, storepb.Engine_MSSQL, "SET TRANSACTION ISOLATION LEVEL READ UNCOMMITTED\nSELECT id FROM t"))
	require.True(t, requiresAdminDataSource(ctx, storepb.Engine_MSSQL, "SET TRANSACTION ISOLATION LEVEL READ UNCOMMITTED\nDELETE FROM t"))
	require.True(t, requiresAdminDataSource(ctx, storepb.Engine_MSSQL, "DECLARE @n int = 1; SELECT @n"))
}

// TestSelectBestAccessGrantPrefersUnmask covers the Unmask-only ranking:
// Export plays no role (Export callers already filtered the pool via the
// `requireExport` CEL filter, and Query never reads `Payload.Export`).
// Preferring Unmask=true is what addresses PR #20491 bot review
// (#3349086819) — a user with an active unmask grant should never be
// masked by Query when an export-only grant shares the slice.
func TestSelectBestAccessGrantPrefersUnmask(t *testing.T) {
	grantOf := func(unmask, export bool) *store.AccessGrantMessage {
		return &store.AccessGrantMessage{
			Payload: &storepb.AccessGrantPayload{Unmask: unmask, Export: export},
		}
	}

	t.Run("returns nil for empty input", func(t *testing.T) {
		require.Nil(t, selectBestAccessGrant(nil))
		require.Nil(t, selectBestAccessGrant([]*store.AccessGrantMessage{}))
	})

	t.Run("skips nil-payload grants and returns nil when none remain", func(t *testing.T) {
		got := selectBestAccessGrant([]*store.AccessGrantMessage{
			{Payload: nil},
			{Payload: nil},
		})
		require.Nil(t, got)
	})

	t.Run("returns the only valid grant when others have nil payloads", func(t *testing.T) {
		valid := grantOf(true, false)
		got := selectBestAccessGrant([]*store.AccessGrantMessage{
			{Payload: nil},
			valid,
			{Payload: nil},
		})
		require.Same(t, valid, got)
	})

	t.Run("unmask grant wins over export-only grant regardless of slice order", func(t *testing.T) {
		unmaskGrant := grantOf(true, false)
		exportOnly := grantOf(false, true)
		// Put exportOnly first to prove the win isn't due to position —
		// Unmask scoring is what selects unmaskGrant.
		got := selectBestAccessGrant([]*store.AccessGrantMessage{exportOnly, unmaskGrant})
		require.Same(t, unmaskGrant, got)
	})

	t.Run("among multiple unmask grants the first in slice order wins", func(t *testing.T) {
		first := grantOf(true, false)
		second := grantOf(true, true)
		// Both have Unmask=true → tied score (Export plays no role). First
		// in slice wins via strict ">". Equivalent for Query callers
		// since both grants yield the same SkipMasking=true.
		got := selectBestAccessGrant([]*store.AccessGrantMessage{first, second})
		require.Same(t, first, got)
	})

	t.Run("returns a no-unmask grant when none have unmask", func(t *testing.T) {
		// All-zero-score case: a no-unmask grant is still returned (it
		// confers ACL bypass for Query, even if it can't unmask).
		exportOnly := grantOf(false, true)
		got := selectBestAccessGrant([]*store.AccessGrantMessage{exportOnly})
		require.Same(t, exportOnly, got)
	})
}

// TestBuildExportQueryContextPropagatesSkipMasking pins the bug fix from PR
// #20487: when an export is authorized by a JIT grant with unmask=true,
// SkipMasking must reach db.QueryContext so the driver doesn't mask rows at
// query time. The earlier code only consulted skipMasking around the
// post-execution MaskResults pass — by then drivers like postgres with
// query-time masking rewrites had already returned masked rows.
func TestBuildExportQueryContextPropagatesSkipMasking(t *testing.T) {
	restriction := &store.EffectiveQueryDataPolicy{
		MaximumResultRows: 1000,
		MaximumResultSize: 1 << 20,
	}

	t.Run("grant with unmask=true sets SkipMasking", func(t *testing.T) {
		qc := buildQueryContext(restriction, storepb.Engine_POSTGRES, nil, "", true)
		require.True(t, qc.SkipMasking, "SkipMasking must propagate so driver-level masking is bypassed")
	})

	t.Run("grant with unmask=false keeps SkipMasking false", func(t *testing.T) {
		qc := buildQueryContext(restriction, storepb.Engine_POSTGRES, nil, "", false)
		require.False(t, qc.SkipMasking, "SkipMasking must stay false so masking still applies")
	})
}

// TestBuildExportQueryContextPropagatesOtherFields guards against accidental
// drops of the surrounding fields if buildQueryContext is edited.
func TestBuildExportQueryContextPropagatesOtherFields(t *testing.T) {
	t.Parallel()
	schema := "public"
	restriction := &store.EffectiveQueryDataPolicy{
		MaximumResultRows:        500,
		MaximumResultSize:        2 << 20,
		MaxQueryTimeoutInSeconds: 30,
	}

	qc := buildQueryContext(restriction, storepb.Engine_COSMOSDB, &schema, "customers", false)

	require.Equal(t, 500, qc.Limit)
	require.Equal(t, int64(2<<20), qc.MaximumSQLResultSize)
	require.Equal(t, "public", qc.Schema)
	require.Equal(t, "customers", qc.Container)
	require.NotNil(t, qc.Timeout)
	require.Equal(t, int64(30), qc.Timeout.Seconds)
}

func TestBuildQueryContextDropsContainerOnOtherEngines(t *testing.T) {
	t.Parallel()
	restriction := &store.EffectiveQueryDataPolicy{}
	for value := range storepb.Engine_name {
		engine := storepb.Engine(value)
		want := ""
		if engine == storepb.Engine_COSMOSDB {
			want = "customers"
		}
		require.Equal(t, want, buildQueryContext(restriction, engine, nil, "customers", false).Container, engine)
	}
}

// TestBuildExportQueryContextOmitsTimeoutWhenZero verifies that an unset
// MaxQueryTimeoutInSeconds doesn't leak a zero-Duration timeout into the
// query context (which the driver layer treats differently from "no timeout").
func TestBuildExportQueryContextOmitsTimeoutWhenZero(t *testing.T) {
	t.Parallel()
	restriction := &store.EffectiveQueryDataPolicy{
		MaximumResultRows: 100,
		MaximumResultSize: 1 << 20,
	}

	qc := buildQueryContext(restriction, storepb.Engine_POSTGRES, nil, "", false)
	require.Nil(t, qc.Timeout)
	require.Equal(t, "", qc.Schema)
}

func TestReadOnlyDataSourcePricingPolicy(t *testing.T) {
	user := &store.UserMessage{Email: "reader@example.com"}
	for _, tc := range []struct {
		workspace string
		saas      bool
		version   storepb.WorkspacePayload_PricingVersion
		want      connect.Code
	}{
		{"unknown", true, 999, connect.CodeUnavailable},
		{"self-hosted-free", false, storepb.WorkspacePayload_PRICING_VERSION_UNSPECIFIED, connect.CodePermissionDenied},
	} {
		t.Run(tc.workspace, func(t *testing.T) {
			_, stores, _ := testcontainer.NewMetadataDB(t)
			ctx := context.WithValue(t.Context(), common.WorkspaceIDContextKey, tc.workspace)
			ctx = context.WithValue(ctx, common.UserContextKey, user)
			_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{
				ResourceID: tc.workspace, Payload: &storepb.WorkspacePayload{PricingVersion: tc.version},
			}, user.Email)
			require.NoError(t, err)
			instance, err := stores.CreateInstance(ctx, &store.InstanceMessage{
				ResourceID: tc.workspace + "-instance", Workspace: tc.workspace,
				Metadata: &storepb.Instance{Engine: storepb.Engine_POSTGRES, DataSources: []*storepb.DataSource{
					{Id: "admin", Type: storepb.DataSourceType_ADMIN},
					{Id: "reader", Type: storepb.DataSourceType_READ_ONLY},
				}},
			})
			require.NoError(t, err)
			db, err := stores.UpsertDatabase(ctx, &store.DatabaseMessage{
				InstanceID: instance.ResourceID, DatabaseName: "db", ProjectID: common.DefaultProjectID(tc.workspace), Metadata: &storepb.DatabaseMetadata{},
			})
			require.NoError(t, err)
			// Seed the existing instance before the license service enforces growth limits.
			licenses, err := enterprise.NewLicenseService(common.ReleaseModeProd, stores, tc.saas, "")
			require.NoError(t, err)
			service := &SQLService{store: stores, licenseService: licenses, profile: &config.Profile{SaaS: tc.saas}}
			name := formatDatabaseResourceName(instance, db)
			_, exportErr := service.Export(ctx, &v1pb.ExportRequest{Name: name, Statement: "SELECT 1"})
			_, queryErr := service.Query(ctx, &v1pb.QueryRequest{Name: name, Statement: "SELECT 1", DataSourceId: "reader"})
			results := []error{exportErr, queryErr}
			if tc.want == connect.CodeUnavailable {
				// Admin mode must reject an unverified policy before reading the stream.
				results = append(results, service.AdminExecute(ctx, v1connect.SQLServiceAdminExecuteServerStream{}))
			}
			for _, err := range results {
				require.Equal(t, tc.want, connect.CodeOf(err), "%v", err)
				if tc.want == connect.CodeUnavailable {
					require.EqualError(t, err, connect.NewError(connect.CodeUnavailable, enterprise.ErrPolicyUnavailable.Error()).Error())
				} else {
					require.ErrorContains(t, err, v1pb.PlanFeature_FEATURE_INSTANCE_READ_ONLY_CONNECTION.String())
				}
			}
		})
	}
}

func TestAdminExecuteKeepsReceiveErrorCode(t *testing.T) {
	_, stores, _ := testcontainer.NewMetadataDB(t)
	ctx := context.WithValue(t.Context(), common.WorkspaceIDContextKey, "default")
	_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{
		ResourceID: "default", Payload: &storepb.WorkspacePayload{},
	}, "admin@example.com")
	require.NoError(t, err)
	licenses, err := enterprise.NewLicenseService(common.ReleaseModeDev, stores, false, "")
	require.NoError(t, err)
	server := connect.NewServer(ErrorInterceptor)
	v1connect.RegisterSQLServiceHandler(server, &SQLService{store: stores, licenseService: licenses})

	for _, tc := range []struct {
		name    string
		receive error
		want    error
	}{
		{"expired session", connect.NewError(connect.CodeUnauthenticated, "access token expired, please retry"), connect.NewError(connect.CodeUnauthenticated, "access token expired, please retry")},
		{"missing database", connect.NewError(connect.CodeNotFound, "database not found"), connect.NewError(connect.CodeNotFound, "database not found")},
		{"client gone", context.Canceled, connect.NewError(connect.CodeCanceled, "context canceled")},
		{"end of stream", io.EOF, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stream := &common.HookedStream{ServerStream: &fakeServerStream{}, OnReceive: func(any) error { return tc.receive }}
			err := server.Call(ctx, v1connect.SQLServiceAdminExecuteProcedure, nil, stream)
			if tc.want == nil {
				require.NoError(t, err)
				return
			}
			require.EqualError(t, err, tc.want.Error())
		})
	}
}

func TestResolveDataSourceIDUsesAdminForNonReadOnlyAutomaticQueryWhenAllowed(t *testing.T) {
	t.Parallel()
	instance := &store.InstanceMessage{
		Metadata: &storepb.Instance{
			Engine: storepb.Engine_MYSQL,
			DataSources: []*storepb.DataSource{
				{Id: "admin", Type: storepb.DataSourceType_ADMIN},
				{Id: "readonly", Type: storepb.DataSourceType_READ_ONLY},
			},
		},
	}

	got, err := resolveDataSourceID(context.Background(), instance, "", "INSERT INTO books VALUES (1, 'Bytebase');", true)
	require.NoError(t, err)
	require.Equal(t, "admin", got)
}

func TestResolveDataSourceIDKeepsReadOnlyForReadOnlyAutomaticQueryWhenAllowed(t *testing.T) {
	t.Parallel()
	instance := &store.InstanceMessage{
		Metadata: &storepb.Instance{
			Engine: storepb.Engine_MYSQL,
			DataSources: []*storepb.DataSource{
				{Id: "admin", Type: storepb.DataSourceType_ADMIN},
				{Id: "readonly", Type: storepb.DataSourceType_READ_ONLY},
			},
		},
	}

	got, err := resolveDataSourceID(context.Background(), instance, "", "SELECT * FROM books;", true)
	require.NoError(t, err)
	require.Equal(t, "readonly", got)
}

func TestResolveDataSourceIDKeepsReadOnlyForNonReadOnlyAutomaticQueryWhenAdminDisallowed(t *testing.T) {
	t.Parallel()
	instance := &store.InstanceMessage{
		Metadata: &storepb.Instance{
			Engine: storepb.Engine_MYSQL,
			DataSources: []*storepb.DataSource{
				{Id: "admin", Type: storepb.DataSourceType_ADMIN},
				{Id: "readonly", Type: storepb.DataSourceType_READ_ONLY},
			},
		},
	}

	got, err := resolveDataSourceID(context.Background(), instance, "", "INSERT INTO books VALUES (1, 'Bytebase');", false)
	require.NoError(t, err)
	require.Equal(t, "readonly", got)
}

func TestResolveDataSourceIDUsesAdminForDocumentEngineAutomaticWriteQueryWhenAllowed(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		engine    storepb.Engine
		statement string
	}{
		{
			name:      "MongoDB DML",
			engine:    storepb.Engine_MONGODB,
			statement: `db.users.insertOne({name: "Bytebase"})`,
		},
		{
			name:      "MongoDB DDL",
			engine:    storepb.Engine_MONGODB,
			statement: `db.createCollection("users")`,
		},
		{
			name:      "Elasticsearch DML",
			engine:    storepb.Engine_ELASTICSEARCH,
			statement: "POST /users/_doc\n{\"name\":\"Bytebase\"}",
		},
		{
			name:      "Elasticsearch DDL",
			engine:    storepb.Engine_ELASTICSEARCH,
			statement: "PUT /users",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			instance := &store.InstanceMessage{
				Metadata: &storepb.Instance{
					Engine: tc.engine,
					DataSources: []*storepb.DataSource{
						{Id: "admin", Type: storepb.DataSourceType_ADMIN},
						{Id: "readonly", Type: storepb.DataSourceType_READ_ONLY},
					},
				},
			}

			got, err := resolveDataSourceID(context.Background(), instance, "", tc.statement, true)
			require.NoError(t, err)
			require.Equal(t, "admin", got)
		})
	}
}

func TestResolveDataSourceIDKeepsReadOnlyForDocumentEngineAutomaticReadQueryWhenAllowed(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		engine    storepb.Engine
		statement string
	}{
		{
			name:      "MongoDB read",
			engine:    storepb.Engine_MONGODB,
			statement: `db.users.find({})`,
		},
		{
			name:      "Elasticsearch read",
			engine:    storepb.Engine_ELASTICSEARCH,
			statement: "GET /users/_search",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			instance := &store.InstanceMessage{
				Metadata: &storepb.Instance{
					Engine: tc.engine,
					DataSources: []*storepb.DataSource{
						{Id: "admin", Type: storepb.DataSourceType_ADMIN},
						{Id: "readonly", Type: storepb.DataSourceType_READ_ONLY},
					},
				},
			}

			got, err := resolveDataSourceID(context.Background(), instance, "", tc.statement, true)
			require.NoError(t, err)
			require.Equal(t, "readonly", got)
		})
	}
}

// TestValidateExplainFormat pins each engine's explain formats, as its omni
// driver states them. A format an engine cannot produce has to be refused here,
// because the drivers below map anything that reaches them onto their own
// default rather than failing.
func TestQueryPermission(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		typ     omnianalysis.QueryType
		newACL  bool
		want    permission.Permission
		wantErr bool
	}{
		{name: "select", typ: omnianalysis.Select, newACL: true, want: permission.SQLSelect},
		{name: "info schema", typ: omnianalysis.SelectInfoSchema, newACL: true, want: permission.SQLInfo},
		{name: "explain", typ: omnianalysis.Explain, newACL: true, want: permission.SQLExplain},
		{name: "ddl", typ: omnianalysis.DDL, newACL: true, want: permission.SQLDdl},
		{name: "dml", typ: omnianalysis.DML, newACL: true, want: permission.SQLDml},
		{name: "unknown", typ: omnianalysis.QueryTypeUnknown, newACL: true, wantErr: true},
		{name: "a type added later", typ: omnianalysis.DML + 1, newACL: true, wantErr: true},
		{name: "legacy select", typ: omnianalysis.Select, want: permission.SQLSelect},
		{name: "legacy info schema reads as select", typ: omnianalysis.SelectInfoSchema, want: permission.SQLSelect},
		{name: "legacy explain reads as select", typ: omnianalysis.Explain, want: permission.SQLSelect},
		{name: "legacy ddl", typ: omnianalysis.DDL, wantErr: true},
		{name: "legacy dml", typ: omnianalysis.DML, wantErr: true},
		{name: "legacy unknown", typ: omnianalysis.QueryTypeUnknown, wantErr: true},
		{name: "legacy type added later", typ: omnianalysis.DML + 1, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := queryPermission(tc.typ, tc.newACL)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestValidateExplainFormat(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		engine  storepb.Engine
		format  v1pb.QueryOption_ExplainFormat
		wantErr bool
	}{
		{name: "unspecified is always the engine default", engine: storepb.Engine_MYSQL, format: v1pb.QueryOption_EXPLAIN_FORMAT_UNSPECIFIED},
		{name: "postgres json", engine: storepb.Engine_POSTGRES, format: v1pb.QueryOption_JSON},
		{name: "postgres xml", engine: storepb.Engine_POSTGRES, format: v1pb.QueryOption_XML},
		{name: "postgres text", engine: storepb.Engine_POSTGRES, format: v1pb.QueryOption_TEXT},
		{name: "postgres yaml", engine: storepb.Engine_POSTGRES, format: v1pb.QueryOption_YAML},
		{name: "mssql yaml", engine: storepb.Engine_MSSQL, format: v1pb.QueryOption_YAML, wantErr: true},
		{name: "mssql xml", engine: storepb.Engine_MSSQL, format: v1pb.QueryOption_XML},
		{name: "mssql json", engine: storepb.Engine_MSSQL, format: v1pb.QueryOption_JSON, wantErr: true},
		{name: "spanner json", engine: storepb.Engine_SPANNER, format: v1pb.QueryOption_JSON},
		{name: "spanner has no text plan", engine: storepb.Engine_SPANNER, format: v1pb.QueryOption_TEXT, wantErr: true},
		{name: "mysql text", engine: storepb.Engine_MYSQL, format: v1pb.QueryOption_TEXT},
		{name: "mysql json", engine: storepb.Engine_MYSQL, format: v1pb.QueryOption_JSON},
		{name: "mysql has no xml plan", engine: storepb.Engine_MYSQL, format: v1pb.QueryOption_XML, wantErr: true},
		{name: "mariadb json", engine: storepb.Engine_MARIADB, format: v1pb.QueryOption_JSON},
		{name: "tidb json", engine: storepb.Engine_TIDB, format: v1pb.QueryOption_JSON},
		{name: "oceanbase json", engine: storepb.Engine_OCEANBASE, format: v1pb.QueryOption_JSON},
		{name: "oracle json", engine: storepb.Engine_ORACLE, format: v1pb.QueryOption_JSON},
		{name: "oracle xml is not implemented yet", engine: storepb.Engine_ORACLE, format: v1pb.QueryOption_XML, wantErr: true},
		{name: "clickhouse json", engine: storepb.Engine_CLICKHOUSE, format: v1pb.QueryOption_JSON},
		{name: "trino json", engine: storepb.Engine_TRINO, format: v1pb.QueryOption_JSON},
		// CockroachDB's own EXPLAIN takes no JSON — the plan the driver reads is
		// the one encoded in the diagram EXPLAIN (DISTSQL) links to.
		{name: "cockroachdb json", engine: storepb.Engine_COCKROACHDB, format: v1pb.QueryOption_JSON},
		{name: "starrocks json is a syntax error on the engine", engine: storepb.Engine_STARROCKS, format: v1pb.QueryOption_JSON, wantErr: true},
		{name: "doris text", engine: storepb.Engine_DORIS, format: v1pb.QueryOption_TEXT},
		{name: "doris json is a syntax error on the engine too", engine: storepb.Engine_DORIS, format: v1pb.QueryOption_JSON, wantErr: true},
		{name: "hive json", engine: storepb.Engine_HIVE, format: v1pb.QueryOption_JSON},
		{name: "redis explains nothing at all", engine: storepb.Engine_REDIS, format: v1pb.QueryOption_TEXT, wantErr: true},
		{name: "mongodb json", engine: storepb.Engine_MONGODB, format: v1pb.QueryOption_JSON},
		{name: "mongodb has no text plan", engine: storepb.Engine_MONGODB, format: v1pb.QueryOption_TEXT, wantErr: true},
		// A driver that ignores the explain flag runs the statement instead, and
		// the explain path skips the read-only validation, so an unspecified
		// format must be refused here too rather than reaching the driver.
		{name: "cassandra refuses even an unspecified format", engine: storepb.Engine_CASSANDRA, format: v1pb.QueryOption_EXPLAIN_FORMAT_UNSPECIFIED, wantErr: true},
		// The Cosmos DB gateway states the plan it would run a query from, as JSON.
		{name: "cosmosdb default", engine: storepb.Engine_COSMOSDB, format: v1pb.QueryOption_EXPLAIN_FORMAT_UNSPECIFIED},
		{name: "cosmosdb json", engine: storepb.Engine_COSMOSDB, format: v1pb.QueryOption_JSON},
		{name: "cosmosdb has no text plan", engine: storepb.Engine_COSMOSDB, format: v1pb.QueryOption_TEXT, wantErr: true},
		// Databricks plans a statement through Spark's own EXPLAIN, whose only
		// plan is text.
		{name: "databricks text", engine: storepb.Engine_DATABRICKS, format: v1pb.QueryOption_TEXT},
		{name: "databricks json has no reader", engine: storepb.Engine_DATABRICKS, format: v1pb.QueryOption_JSON, wantErr: true},
		// Elasticsearch states one plan, its profile, which it answers with only
		// for a search it ran; the driver refuses to profile anything else.
		{name: "elasticsearch default", engine: storepb.Engine_ELASTICSEARCH, format: v1pb.QueryOption_EXPLAIN_FORMAT_UNSPECIFIED},
		{name: "elasticsearch json", engine: storepb.Engine_ELASTICSEARCH, format: v1pb.QueryOption_JSON},
		{name: "elasticsearch has no text plan", engine: storepb.Engine_ELASTICSEARCH, format: v1pb.QueryOption_TEXT, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := validateExplainFormat(tc.engine, tc.format)
			if !tc.wantErr {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		})
	}
}

// explainPrefixEngines are the engines that plan a statement by prefixing EXPLAIN
// to it, and so run a different statement than the one the caller sent.
//
// The engine parsers are registered for the whole v1 test binary by blank imports
// elsewhere in the package, so each call below returns that engine's real verdict
// rather than a no-parser default.
var explainPrefixEngines = []storepb.Engine{
	storepb.Engine_POSTGRES, storepb.Engine_MYSQL, storepb.Engine_MARIADB,
	storepb.Engine_OCEANBASE, storepb.Engine_TIDB, storepb.Engine_REDSHIFT,
	storepb.Engine_COCKROACHDB, storepb.Engine_SNOWFLAKE, storepb.Engine_CLICKHOUSE,
	storepb.Engine_STARROCKS, storepb.Engine_DORIS, storepb.Engine_HIVE,
	storepb.Engine_TRINO, storepb.Engine_DATABRICKS,
}

// TestExplainGateOnlyPlansOnDatabricks locks Databricks' second smuggle
// defense, behind its read-only gate: every statement an explain request
// reaches the driver with begins with EXPLAIN, so Spark compiles it rather than
// running it.
func TestExplainGateOnlyPlansOnDatabricks(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		statement string
		want      string
	}{
		{name: "a write is planned", statement: "DELETE FROM t WHERE id = 1", want: "EXPLAIN FORMATTED DELETE FROM t WHERE id = 1"},
		{name: "ANALYZE DELETE is planned", statement: "ANALYZE DELETE FROM t", want: "EXPLAIN FORMATTED ANALYZE DELETE FROM t"},
		// Databricks block comments nest, so the EXPLAIN here is inside one and
		// the statement is the delete.
		{name: "a write behind a nested comment", statement: "/* outer /* inner */\nEXPLAIN\n*/\nDELETE FROM t", want: "EXPLAIN FORMATTED /* outer /* inner */\nEXPLAIN\n*/\nDELETE FROM t"},
		{name: "a plan the caller asked for", statement: "EXPLAIN SELECT 1", want: "EXPLAIN SELECT 1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			explainer, ok := parser.Capability[omnianalysis.Explainer](storepb.Engine_DATABRICKS)
			require.True(t, ok)
			planned, err := explainer.Explain(tc.statement, omnianalysis.ExplainFormatDefault)
			require.NoError(t, err)
			require.Equal(t, tc.want, planned)
		})
	}
}

// TestExplainGateRejectsSmuggledWrite locks the smuggle defense. An explain
// request carries the bare statement, so "ANALYZE DELETE FROM t" — not valid SQL
// on its own — would become EXPLAIN ANALYZE DELETE and execute the DELETE if
// anything simply prefixed it. Every prefix engine must refuse it, by parsing the
// statement it was handed or by classifying the planned form as non-read-only, so
// it never reaches the driver.
func TestExplainGateRejectsSmuggledWrite(t *testing.T) {
	t.Parallel()
	for _, engine := range explainPrefixEngines {
		t.Run(engine.String(), func(t *testing.T) {
			t.Parallel()
			instance := &store.InstanceMessage{Metadata: &storepb.Instance{Engine: engine}}
			require.Error(t, validateExplainStatements(context.Background(), instance, "ANALYZE DELETE FROM t", v1pb.QueryOption_EXPLAIN_FORMAT_UNSPECIFIED),
				"EXPLAIN ANALYZE DELETE must not pass the read-only gate")
		})
	}
}

// TestExplainGatePlansAPlanOnce locks the rebuild. A statement that already asks
// for a plan is planned once: the request's EXPLAIN replaces the caller's rather
// than wrapping it, which a second EXPLAIN would turn into a syntax error.
func TestExplainGatePlansAPlanOnce(t *testing.T) {
	t.Parallel()
	for _, engine := range explainPrefixEngines {
		t.Run(engine.String(), func(t *testing.T) {
			t.Parallel()
			instance := &store.InstanceMessage{Metadata: &storepb.Instance{Engine: engine}}
			require.NoError(t, validateExplainStatements(context.Background(), instance, "EXPLAIN SELECT 1", v1pb.QueryOption_EXPLAIN_FORMAT_UNSPECIFIED))
		})
	}
}

// TestExplainGateNeverAnalyzes locks what the rebuild is for: an EXPLAIN ANALYZE
// of a write executes the write, so no explain request may end up running one,
// whatever the caller wrote. Each engine either plans the write without the
// caller's ANALYZE or refuses the statement — a dialect with no EXPLAIN ANALYZE
// cannot parse it, and ClickHouse and Hive have no AST to rebuild it with, so
// theirs runs as written and their read-only gate refuses it.
func TestExplainGateNeverAnalyzes(t *testing.T) {
	t.Parallel()
	for _, engine := range explainPrefixEngines {
		t.Run(engine.String(), func(t *testing.T) {
			t.Parallel()
			explainer, ok := parser.Capability[omnianalysis.Explainer](engine)
			require.True(t, ok)
			planned, err := explainer.Explain("EXPLAIN ANALYZE DELETE FROM t", omnianalysis.ExplainFormatDefault)
			if err != nil {
				instance := &store.InstanceMessage{Metadata: &storepb.Instance{Engine: engine}}
				require.Error(t, validateExplainStatements(context.Background(), instance, "EXPLAIN ANALYZE DELETE FROM t", v1pb.QueryOption_EXPLAIN_FORMAT_UNSPECIFIED),
					"a statement the parser will not plan must not reach the driver")
				return
			}
			if strings.Contains(strings.ToUpper(planned), "ANALYZE") {
				// The statement runs as the caller wrote it, so the read-only gate
				// is what stands between it and the DELETE.
				require.Equal(t, "EXPLAIN ANALYZE DELETE FROM t", planned)
				instance := &store.InstanceMessage{Metadata: &storepb.Instance{Engine: engine}}
				require.Error(t, validateExplainStatements(context.Background(), instance, "EXPLAIN ANALYZE DELETE FROM t", v1pb.QueryOption_EXPLAIN_FORMAT_UNSPECIFIED))
				return
			}
			require.Equal(t, "EXPLAIN DELETE FROM t", planned)
		})
	}
}

// TestExplainGateAllowsPlans confirms the gate does not over-reject legitimate
// plans. A plain EXPLAIN plans without executing, so a read or a write is allowed;
// and because the driver splits a multi-statement request and prefixes EXPLAIN to
// each statement (pg.go and siblings), the gate does the same with the same
// per-engine splitter — a batch of plain writes is planned one at a time. A write
// smuggled into a batch as EXPLAIN ANALYZE is still refused wherever it sits;
// TestExplainGateRejectsSmuggledWrite is the single-statement sweep over every
// engine.
func TestExplainGateAllowsPlans(t *testing.T) {
	t.Parallel()
	pg := &store.InstanceMessage{Metadata: &storepb.Instance{Engine: storepb.Engine_POSTGRES}}
	// Plain single-statement plans, read or write, are allowed.
	for _, stmt := range []string{"SELECT 1", "DELETE FROM t"} {
		require.NoError(t, validateExplainStatements(context.Background(), pg, stmt, v1pb.QueryOption_EXPLAIN_FORMAT_UNSPECIFIED), stmt)
	}
	// Engines that split on ';' plan each statement in its own non-executing EXPLAIN,
	// so a batch of plain writes is allowed rather than over-rejected.
	for _, engine := range []storepb.Engine{storepb.Engine_POSTGRES, storepb.Engine_MYSQL} {
		instance := &store.InstanceMessage{Metadata: &storepb.Instance{Engine: engine}}
		require.NoErrorf(t, validateExplainStatements(context.Background(), instance, "DELETE FROM hello; DELETE FROM hello", v1pb.QueryOption_EXPLAIN_FORMAT_UNSPECIFIED), "%s: batch of plain writes", engine)
	}
	// A write smuggled into a batch is refused wherever it sits — on engines that
	// split it (pg, mysql) and on one whose splitter keeps it whole and validates
	// the unwrapped tail (clickhouse).
	for _, engine := range []storepb.Engine{storepb.Engine_POSTGRES, storepb.Engine_MYSQL, storepb.Engine_CLICKHOUSE} {
		instance := &store.InstanceMessage{Metadata: &storepb.Instance{Engine: engine}}
		require.Errorf(t, validateExplainStatements(context.Background(), instance, "SELECT 1; ANALYZE DELETE FROM t", v1pb.QueryOption_EXPLAIN_FORMAT_UNSPECIFIED), "%s: smuggle after a read", engine)
		require.Errorf(t, validateExplainStatements(context.Background(), instance, "ANALYZE DELETE FROM t; SELECT 1", v1pb.QueryOption_EXPLAIN_FORMAT_UNSPECIFIED), "%s: smuggle before a read", engine)
	}
}

// explainAccessFixture is one instance holding a database of project A and a
// database of project B, with users whose explain and select rights differ
// between the two projects.
type explainAccessFixture struct {
	service  *SQLService
	instance *store.InstanceMessage
	database *store.DatabaseMessage
}

func newExplainAccessFixture(ctx context.Context, t *testing.T, engine storepb.Engine) *explainAccessFixture {
	t.Helper()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `
    INSERT INTO workspace (resource_id) VALUES ('default');
    INSERT INTO principal (name, email, password_hash) VALUES
      ('explain-a', 'explain-a@example.com', 'unused'),
      ('explain-ab', 'explain-ab@example.com', 'unused'),
      ('select-a', 'select-a@example.com', 'unused'),
      ('both-a', 'both-a@example.com', 'unused');
    INSERT INTO project (resource_id, workspace, name) VALUES ('project-a', 'default', 'A'), ('project-b', 'default', 'B');`)
	require.NoError(t, err)
	for _, role := range []struct {
		id   string
		perm permission.Permission
	}{
		{id: "explainer", perm: permission.SQLExplain},
		{id: "selector", perm: permission.SQLSelect},
	} {
		_, err = stores.CreateRole(ctx, &store.RoleMessage{
			ResourceID: role.id, Workspace: "default", Name: role.id,
			Permissions: map[permission.Permission]bool{role.perm: true},
		})
		require.NoError(t, err)
	}
	for _, binding := range []struct {
		project string
		role    string
		members []string
	}{
		{project: "project-a", role: "explainer", members: []string{"explain-a@example.com", "explain-ab@example.com", "both-a@example.com"}},
		{project: "project-a", role: "selector", members: []string{"select-a@example.com", "both-a@example.com"}},
		{project: "project-b", role: "explainer", members: []string{"explain-ab@example.com"}},
	} {
		members := make([]string, 0, len(binding.members))
		for _, member := range binding.members {
			members = append(members, common.FormatUserEmail(member))
		}
		_, err = stores.PatchIamPolicy(ctx, "default", storepb.Policy_PROJECT, common.FormatProject(binding.project), func(policy *storepb.IamPolicy) error {
			policy.Bindings = append(policy.Bindings, &storepb.Binding{Role: "roles/" + binding.role, Members: members})
			return nil
		})
		require.NoError(t, err)
	}
	instance, err := stores.CreateInstance(ctx, &store.InstanceMessage{
		ResourceID: "test", Workspace: "default",
		// lower_case_table_names=1 makes the instance fold case, so DB_B names db_b.
		Metadata: &storepb.Instance{Engine: engine, MysqlLowerCaseTableNames: 1, DataSources: []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}}},
	})
	require.NoError(t, err)
	var connected *store.DatabaseMessage
	for name, project := range map[string]string{"db_a": "project-a", "db_b": "project-b"} {
		database, err := stores.UpsertDatabase(ctx, &store.DatabaseMessage{
			InstanceID: "test", DatabaseName: name, ProjectID: project, Metadata: &storepb.DatabaseMetadata{},
		})
		require.NoError(t, err)
		if name == "db_a" {
			connected = database
		}
	}
	iamManager := iam.NewManager(stores, false)
	return &explainAccessFixture{
		service:  &SQLService{store: stores, iamManager: iamManager},
		instance: instance,
		database: connected,
	}
}

func (f *explainAccessFixture) check(ctx context.Context, email string, isExplain bool, statement string, span *omnianalysis.ResolvedSpan) error {
	user := &store.UserMessage{Email: email}
	return f.service.accessCheckWithGrant(user, f.instance, f.database, db.QueryContext{Explain: isExplain}, nil, false)(ctx, query.SpanAccesses([]*omnianalysis.ResolvedSpan{span}), []omnianalysis.QuerySpanStatement{{Text: statement}}, false)
}

func reads(databases ...string) omnianalysis.ColumnSet {
	columns := omnianalysis.ColumnSet{}
	for _, database := range databases {
		columns[omnianalysis.ColumnResource{Database: database, Table: "t"}] = true
	}
	return columns
}

func requireExplainDenied(t *testing.T, err error, perm permission.Permission, resources ...string) {
	t.Helper()
	var denied *queryError
	require.ErrorAs(t, err, &denied)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(denied.err))
	require.Equal(t, perm, denied.permission)
	require.Equal(t, resources, denied.resources)
}

// TestExplainRequiresEachReferencedDatabase pins the plan boundary: a plan
// describes every database its statement references, a database in another
// project fails closed as it does for a write, and a typed EXPLAIN ANALYZE
// needs the statement's permission as well as explain.
func TestExplainRequiresEachReferencedDatabase(t *testing.T) {
	t.Parallel()
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	f := newExplainAccessFixture(ctx, t, storepb.Engine_MYSQL)
	const dbB = "instances/test/databases/db_b"

	t.Run("explain request", func(t *testing.T) {
		t.Parallel()
		crossRead := &omnianalysis.ResolvedSpan{Type: omnianalysis.Select, SourceColumns: reads("db_a", "db_b")}
		require.NoError(t, f.check(ctx, "explain-a@example.com", true, "SELECT 1", &omnianalysis.ResolvedSpan{Type: omnianalysis.Select, SourceColumns: reads("db_a")}))
		requireExplainDenied(t, f.check(ctx, "explain-a@example.com", true, "SELECT 1", crossRead), permission.SQLExplain, dbB)
		requireExplainDenied(t, f.check(ctx, "explain-ab@example.com", true, "SELECT 1", crossRead), permission.SQLExplain, dbB)
		requireExplainDenied(t, f.check(ctx, "select-a@example.com", true, "SELECT 1", crossRead), permission.SQLExplain, "instances/test/databases/db_a", dbB)
		require.NoError(t, f.check(ctx, "explain-a@example.com", true, "SELECT 1", &omnianalysis.ResolvedSpan{Type: omnianalysis.Select, SourceColumns: reads("db_a", "SYS")}), "an untracked database is left to the connected database's check")
	})

	t.Run("typed EXPLAIN", func(t *testing.T) {
		t.Parallel()
		crossRead := &omnianalysis.ResolvedSpan{Type: omnianalysis.Explain, SourceColumns: reads("db_a", "db_b")}
		requireExplainDenied(t, f.check(ctx, "explain-a@example.com", false, "EXPLAIN SELECT 1", crossRead), permission.SQLExplain, dbB)
		requireExplainDenied(t, f.check(ctx, "explain-a@example.com", false, "EXPLAIN SELECT 1", &omnianalysis.ResolvedSpan{Type: omnianalysis.Explain, SourceColumns: reads("DB_B")}), permission.SQLExplain, dbB)
		require.NoError(t, f.check(ctx, "explain-a@example.com", false, "EXPLAIN SELECT 1", &omnianalysis.ResolvedSpan{Type: omnianalysis.Explain, SourceColumns: reads("db_a")}))
	})

	t.Run("typed EXPLAIN ANALYZE", func(t *testing.T) {
		t.Parallel()
		analyze := &omnianalysis.ResolvedSpan{Type: omnianalysis.Select, ExplainAnalyze: true, SourceColumns: reads("db_a")}
		requireExplainDenied(t, f.check(ctx, "explain-a@example.com", false, "EXPLAIN ANALYZE SELECT 1", analyze), permission.SQLSelect, "instances/test/databases/db_a/tables/t")
		requireExplainDenied(t, f.check(ctx, "select-a@example.com", false, "EXPLAIN ANALYZE SELECT 1", analyze), permission.SQLExplain, "instances/test/databases/db_a")
		require.NoError(t, f.check(ctx, "both-a@example.com", false, "EXPLAIN ANALYZE SELECT 1", analyze))
	})
}

// TestExplainOfAWriteNamesItsTables pins explain over DML: the databases its
// tables live in are checked like a read's, and a write that names no table,
// such as a procedure call, is checked on the connected database alone.
func TestExplainOfAWriteNamesItsTables(t *testing.T) {
	t.Parallel()
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	f := newExplainAccessFixture(ctx, t, storepb.Engine_MYSQL)
	require.NoError(t, f.check(ctx, "explain-a@example.com", true, "DELETE FROM t", &omnianalysis.ResolvedSpan{Type: omnianalysis.DML, SourceColumns: reads("db_a")}))
	crossRead := &omnianalysis.ResolvedSpan{Type: omnianalysis.DML, SourceColumns: reads("db_a", "db_b")}
	requireExplainDenied(t, f.check(ctx, "explain-a@example.com", true, "INSERT INTO t SELECT * FROM db_b.t", crossRead), permission.SQLExplain, "instances/test/databases/db_b")
	call := &omnianalysis.ResolvedSpan{Type: omnianalysis.DML, SourceColumns: omnianalysis.ColumnSet{}}
	require.NoError(t, f.check(ctx, "explain-a@example.com", true, "CALL p()", call))
	requireExplainDenied(t, f.check(ctx, "select-a@example.com", true, "CALL p()", call), permission.SQLExplain, "instances/test/databases/db_a")
}

func TestSelectUsesTheOwningProjectPolicy(t *testing.T) {
	t.Parallel()
	const (
		dbA  = "instances/test/databases/db_a"
		dbB  = "instances/test/databases/db_b"
		tInA = dbA + "/tables/t"
		tInB = dbB + "/tables/t"
	)
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	f := newExplainAccessFixture(ctx, t, storepb.Engine_MYSQL)
	stores := f.service.store
	_, err := stores.CreateRole(ctx, &store.RoleMessage{
		ResourceID: "exporter", Workspace: "default", Name: "exporter",
		Permissions: map[permission.Permission]bool{permission.SQLExport: true},
	})
	require.NoError(t, err)
	for _, binding := range []struct {
		policy    storepb.Policy_Resource
		resource  string
		role      string
		email     string
		condition string
	}{
		{policy: storepb.Policy_PROJECT, resource: common.FormatProject("project-a"), role: "exporter", email: "select-a@example.com"},
		{policy: storepb.Policy_PROJECT, resource: common.FormatProject("project-a"), role: "selector", email: "select-ab@example.com", condition: `resource.database == "` + dbA + `"`},
		{policy: storepb.Policy_PROJECT, resource: common.FormatProject("project-b"), role: "selector", email: "select-ab@example.com", condition: `resource.database == "` + dbB + `" && resource.table_name in ["t"]`},
		{policy: storepb.Policy_PROJECT, resource: common.FormatProject("project-b"), role: "exporter", email: "select-ab@example.com"},
		{policy: storepb.Policy_WORKSPACE, resource: common.FormatWorkspace("default"), role: "selector", email: "select-all@example.com"},
	} {
		_, err = stores.PatchIamPolicy(ctx, "default", binding.policy, binding.resource, func(policy *storepb.IamPolicy) error {
			policy.Bindings = append(policy.Bindings, &storepb.Binding{
				Role:      "roles/" + binding.role,
				Members:   []string{common.FormatUserEmail(binding.email)},
				Condition: &expr.Expr{Expression: binding.condition},
			})
			return nil
		})
		require.NoError(t, err)
	}
	check := func(email string, export bool, grant *store.AccessGrantMessage, columns omnianalysis.ColumnSet) error {
		span := &omnianalysis.ResolvedSpan{Type: omnianalysis.Select, SourceColumns: columns}
		return f.service.accessCheckWithGrant(&store.UserMessage{Email: email}, f.instance, f.database, db.QueryContext{}, grant, export)(ctx,
			query.SpanAccesses([]*omnianalysis.ResolvedSpan{span}), []omnianalysis.QuerySpanStatement{{Text: "SELECT 1"}}, false)
	}
	grant := &store.AccessGrantMessage{ProjectID: "project-a", Payload: &storepb.AccessGrantPayload{Targets: []string{dbA, dbB}, Export: true}}
	otherTable := omnianalysis.ColumnSet{{Database: "db_b", Table: "other"}: true}

	for _, tc := range []struct {
		name    string
		email   string
		export  bool
		grant   *store.AccessGrantMessage
		columns omnianalysis.ColumnSet
		// denied are the refused resources; none means the read is allowed.
		denied []string
	}{
		{name: "own project", email: "select-a@example.com", columns: reads("db_a")},
		{name: "own project spelled in another case", email: "select-ab@example.com", columns: reads("DB_A")},
		{name: "another project", email: "select-a@example.com", columns: reads("db_b"), denied: []string{tInB}},
		{name: "another project spelled in another case", email: "select-a@example.com", columns: reads("DB_B"), denied: []string{tInB}},
		{name: "join with another project", email: "select-a@example.com", columns: reads("db_a", "db_b"), denied: []string{tInB}},
		{name: "join with a role in each project", email: "select-ab@example.com", columns: reads("db_a", "db_b")},
		{name: "table outside the other project's condition", email: "select-ab@example.com", columns: otherTable, denied: []string{dbB + "/tables/other"}},
		{name: "workspace role", email: "select-all@example.com", columns: reads("db_a", "db_b")},
		{name: "untracked database", email: "select-a@example.com", columns: reads("missing"), denied: []string{"instances/test/databases/missing/tables/t"}},
		{name: "export from own project", email: "select-a@example.com", export: true, columns: reads("db_a")},
		{name: "export from another project", email: "select-a@example.com", export: true, columns: reads("db_b"), denied: []string{tInB}},
		{name: "export with a role in the other project only", email: "select-ab@example.com", export: true, columns: reads("db_a", "db_b"), denied: []string{tInA}},
		{name: "access grant in own project", email: "grantee@example.com", grant: grant, columns: reads("db_a")},
		{name: "access grant on a database another project owns", email: "grantee@example.com", grant: grant, columns: reads("db_a", "db_b"), denied: []string{tInB}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := check(tc.email, tc.export, tc.grant, tc.columns)
			if len(tc.denied) == 0 {
				require.NoError(t, err)
				return
			}
			perm := permission.SQLSelect
			if tc.export {
				perm = permission.SQLExport
			}
			requireDenied(t, err, perm, tc.denied...)
		})
	}

	t.Run("archived project", func(t *testing.T) {
		archived := true
		require.NoError(t, stores.UpdateProjects(ctx, &store.UpdateProjectMessage{ResourceID: "project-b", Workspace: "default", Delete: &archived}))
		requireDenied(t, check("select-ab@example.com", false, nil, reads("db_b")), permission.SQLSelect, tInB)
		require.NoError(t, check("select-ab@example.com", false, nil, reads("db_a")))
	})
}

func TestCheckRequestSchema(t *testing.T) {
	t.Parallel()
	instance := func(engine storepb.Engine) *store.InstanceMessage {
		return &store.InstanceMessage{Metadata: &storepb.Instance{Engine: engine}}
	}
	schema := func(s string) *string { return &s }
	oracle := instance(storepb.Engine_ORACLE)
	require.NoError(t, checkRequestSchema(oracle, nil))
	require.NoError(t, checkRequestSchema(oracle, schema("")))
	for _, engine := range []storepb.Engine{storepb.Engine_ORACLE, storepb.Engine_HIVE, storepb.Engine_MYSQL} {
		err := checkRequestSchema(instance(engine), schema("HR"))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), engine)
		require.ErrorContains(t, err, `query database "HR" instead`)
	}
	require.NoError(t, checkRequestSchema(instance(storepb.Engine_POSTGRES), schema("hr")))
}

func TestEffectiveQueryDataPolicyFixesResultSizeInSaaS(t *testing.T) {
	t.Parallel()
	s, createWorkspace := newTestSubscriptionService(t, true)
	ctx := createWorkspace(t, "ws")
	installTestLicense(ctx, t, s.licenseService, "ws", v1pb.PlanType_TEAM)

	for _, stored := range []int64{1024, 10 * common.DefaultMaximumSQLResultSize} {
		_, err := s.store.UpsertSetting(ctx, &store.SettingMessage{
			Name:      storepb.SettingName_WORKSPACE_PROFILE,
			Workspace: "ws",
			Value:     &storepb.WorkspaceProfileSetting{SqlResultSize: stored},
		})
		require.NoError(t, err)

		policy, err := (&SQLService{store: s.store, licenseService: s.licenseService, profile: &config.Profile{SaaS: true}}).getQueryRestriction(ctx, 0, "project")
		require.NoError(t, err)
		require.Equal(t, common.DefaultMaximumSQLResultSize, policy.MaximumResultSize)

		policy, err = (&SQLService{store: s.store, licenseService: s.licenseService, profile: &config.Profile{SaaS: false}}).getQueryRestriction(ctx, 0, "project")
		require.NoError(t, err)
		require.Equal(t, stored, policy.MaximumResultSize)
	}
}

func TestQueryDataPolicyGuardsAdminDataSource(t *testing.T) {
	t.Parallel()
	s, createWorkspace := newTestSubscriptionService(t, false)
	ctx := createWorkspace(t, "ws")
	_, err := s.store.UpsertSetting(ctx, &store.SettingMessage{
		Name: storepb.SettingName_WORKSPACE_PROFILE, Workspace: "ws", Value: &storepb.WorkspaceProfileSetting{},
	})
	require.NoError(t, err)
	service := &SQLService{store: s.store, licenseService: s.licenseService, profile: &config.Profile{}}
	admin := &storepb.DataSource{Id: "admin", Type: storepb.DataSourceType_ADMIN}
	readOnly := &storepb.DataSource{Id: "ro", Type: storepb.DataSourceType_READ_ONLY}
	choose := func(dataSourceID string, dataSources ...*storepb.DataSource) error {
		instance := &store.InstanceMessage{Metadata: &storepb.Instance{DataSources: dataSources}}
		restriction, err := service.getQueryRestriction(ctx, 0, "project")
		require.NoError(t, err)
		_, err = service.getQueryableDataSource(ctx, instance, restriction, dataSourceID)
		return err
	}

	require.NoError(t, choose("admin", admin, readOnly), "a plan without the query policy refuses no admin data source")
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(choose("ro", admin, readOnly)))

	installTestLicense(ctx, t, s.licenseService, "ws", v1pb.PlanType_ENTERPRISE)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(choose("admin", admin, readOnly)))
	require.NoError(t, choose("admin", admin), "an instance with no read-only data source has only the admin one to query")
	require.NoError(t, choose("ro", admin, readOnly))

	payload, err := protojson.Marshal(&storepb.QueryDataPolicy{AllowAdminDataSource: true})
	require.NoError(t, err)
	_, err = s.store.CreatePolicy(ctx, &store.PolicyMessage{
		Workspace: "ws", ResourceType: storepb.Policy_WORKSPACE, Resource: common.FormatWorkspace("ws"),
		Type: storepb.Policy_QUERY_DATA, Payload: string(payload), Enforce: true,
	})
	require.NoError(t, err)
	require.NoError(t, choose("admin", admin, readOnly))
}
