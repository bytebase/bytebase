package plancheck

import (
	"context"
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/bytebase/omni/v1review/code"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser"
	"github.com/bytebase/bytebase/backend/store"
)

func TestReviewContext(t *testing.T) {
	t.Parallel()
	columns := func(names ...string) []*metadatapb.ColumnMetadata {
		var result []*metadatapb.ColumnMetadata
		for _, name := range names {
			result = append(result, &metadatapb.ColumnMetadata{Name: name, Type: "int"})
		}
		return result
	}
	comment := &storepb.SQLReviewRule{Payload: &storepb.SQLReviewRule_CommentConventionPayload{CommentConventionPayload: &storepb.SQLReviewRule_CommentConventionRulePayload{Required: true, MaxLength: 64}}}
	for _, tc := range []struct {
		name      string
		engine    storepb.Engine
		rule      storepb.SQLReviewRule_Type
		payload   *storepb.SQLReviewRule
		schema    *metadatapb.DatabaseSchemaMetadata
		version   string
		statement string
		want      []string
	}{
		{
			name:   "mssql query qualified by its own database",
			engine: storepb.Engine_MSSQL, rule: storepb.SQLReviewRule_STATEMENT_DISALLOW_CROSS_DB_QUERIES,
			schema:    &metadatapb.DatabaseSchemaMetadata{Name: "app", Schemas: []*metadatapb.SchemaMetadata{{Name: "dbo", Tables: []*metadatapb.TableMetadata{{Name: "t", Columns: columns("id")}}}}},
			statement: "SELECT * FROM app.dbo.t;\nSELECT * FROM other.dbo.t;",
			want:      []string{"Cross database queries (target databse: 'other', current database: 'app') are prohibited"},
		},
		{
			name:   "oracle comment on a table qualified by its own schema",
			engine: storepb.Engine_ORACLE, rule: storepb.SQLReviewRule_TABLE_COMMENT, payload: comment,
			schema:    &metadatapb.DatabaseSchemaMetadata{Name: "APP", Schemas: []*metadatapb.SchemaMetadata{{}}},
			statement: "CREATE TABLE U (ID NUMBER);\nCOMMENT ON TABLE APP.U IS 'u';",
		},
		{
			name:   "postgres table in the session user's schema",
			engine: storepb.Engine_POSTGRES, rule: storepb.SQLReviewRule_BUILTIN_WALK_THROUGH_CHECK,
			schema: &metadatapb.DatabaseSchemaMetadata{Name: "app", SearchPath: `"$user", public`, Schemas: []*metadatapb.SchemaMetadata{
				{Name: "public"},
				{Name: "admin", Tables: []*metadatapb.TableMetadata{{Name: "t", Columns: columns("id")}}},
			}},
			statement: "ALTER TABLE t ADD COLUMN c int;",
		},
		{
			name:   "postgres 18 syntax on a 17 server",
			engine: storepb.Engine_POSTGRES, rule: storepb.SQLReviewRule_BUILTIN_WALK_THROUGH_CHECK,
			schema:    &metadatapb.DatabaseSchemaMetadata{Name: "app", SearchPath: "public", Schemas: []*metadatapb.SchemaMetadata{{Name: "public"}}},
			version:   "17.0.12",
			statement: "CREATE TABLE vg (x int, y int GENERATED ALWAYS AS (x + 1) VIRTUAL);",
			want:      []string{"ERROR: syntax error: PostgreSQL 17 requires STORED after a generation expression; a VIRTUAL generated column, written so or with the kind left out, is PostgreSQL 18 (SQLSTATE 42601)"},
		},
		{
			name:   "postgres 18 syntax on an 18 server",
			engine: storepb.Engine_POSTGRES, rule: storepb.SQLReviewRule_BUILTIN_WALK_THROUGH_CHECK,
			schema:    &metadatapb.DatabaseSchemaMetadata{Name: "app", SearchPath: "public", Schemas: []*metadatapb.SchemaMetadata{{Name: "public"}}},
			version:   "18.0.7",
			statement: "CREATE TABLE vg (x int, y int GENERATED ALWAYS AS (x + 1) VIRTUAL);",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			instance := &store.InstanceMessage{ResourceID: "prod", Metadata: &storepb.Instance{
				Engine:      tc.engine,
				Version:     tc.version,
				DataSources: []*storepb.DataSource{{Type: storepb.DataSourceType_ADMIN, Username: "admin"}},
			}}
			snapshot := func() *store.DatabaseMetadata {
				return store.NewDatabaseMetadata(proto.CloneOf(tc.schema), nil, nil, tc.engine, true)
			}
			checkContext := ReviewContext(nil, &store.ProjectMessage{Setting: &storepb.Project{}}, instance, &store.DatabaseMessage{DatabaseName: tc.schema.GetName()}, snapshot(), snapshot(), nil)
			checkContext.NoAppendBuiltin = true
			rule := &storepb.SQLReviewRule{Type: tc.rule, Level: storepb.SQLReviewRule_WARNING, Engine: tc.engine, Payload: tc.payload.GetPayload()}
			advices, err := parser.SQLReviewCheck(context.Background(), tc.statement, []*storepb.SQLReviewRule{rule}, checkContext)
			require.NoError(t, err)
			var got []string
			for _, advice := range advices {
				got = append(got, advice.Content)
			}
			require.Equal(t, tc.want, got)
		})
	}
}

func TestSessionUser(t *testing.T) {
	t.Parallel()
	pg := &store.InstanceMessage{Metadata: &storepb.Instance{
		Engine:      storepb.Engine_POSTGRES,
		DataSources: []*storepb.DataSource{{Type: storepb.DataSourceType_READ_ONLY, Username: "ro"}, {Type: storepb.DataSourceType_ADMIN, Username: "admin"}},
	}}
	mysql := &store.InstanceMessage{Metadata: &storepb.Instance{Engine: storepb.Engine_MYSQL, DataSources: pg.Metadata.DataSources}}
	plain := &store.ProjectMessage{Setting: &storepb.Project{}}
	tenant := &store.ProjectMessage{Setting: &storepb.Project{PostgresDatabaseTenantMode: true}}

	require.Equal(t, "admin", SessionUser(plain, pg, "owner"))
	require.Equal(t, "owner", SessionUser(tenant, pg, "owner"), "tenant mode runs the change as the database owner")
	require.Empty(t, SessionUser(plain, mysql, "owner"), "only PostgreSQL has ownership checks")
}

func TestAdviseResults(t *testing.T) {
	warning := &storepb.Advice{Status: storepb.Advice_WARNING, Code: 401, Title: "w"}
	for _, tc := range []struct {
		name    string
		engine  storepb.Engine
		advices []*storepb.Advice
		status  storepb.Advice_Status
		code    int32
	}{
		{"a clean review", storepb.Engine_POSTGRES, nil, storepb.Advice_SUCCESS, 0},
		{"only passing advices", storepb.Engine_MYSQL, []*storepb.Advice{{Status: storepb.Advice_SUCCESS}}, storepb.Advice_SUCCESS, 0},
		// CockroachDB runs the advise check but has no rule-based reviewer.
		{"an engine without a reviewer", storepb.Engine_COCKROACHDB, nil, storepb.Advice_SUCCESS, int32(code.Unsupported)},
		{"an engine without the advise check", storepb.Engine_CLICKHOUSE, nil, storepb.Advice_SUCCESS, int32(code.Unsupported)},
		{"a finding without a reviewer", storepb.Engine_COCKROACHDB, []*storepb.Advice{warning}, storepb.Advice_WARNING, 401},
	} {
		t.Run(tc.name, func(t *testing.T) {
			results := adviseResults(tc.engine, tc.advices)
			require.Len(t, results, 1)
			require.Equal(t, tc.status, results[0].Status)
			require.Equal(t, tc.code, results[0].Code)
		})
	}
}
