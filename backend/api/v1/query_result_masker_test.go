package v1

import (
	"context"
	"testing"
	"time"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	parserbase "github.com/bytebase/bytebase/backend/plugin/parser/base"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/backend/store/model"
)

func instanceOn(engine storepb.Engine) *store.InstanceMessage {
	return &store.InstanceMessage{
		ResourceID: "inst",
		Metadata:   &storepb.Instance{Engine: engine},
	}
}

func unresolvedSpan() *parserbase.QuerySpan {
	return &parserbase.QuerySpan{
		Type: parserbase.Select,
		UnresolvedColumnsError: &parserbase.UnresolvedColumnsError{
			Relations: []parserbase.ColumnResource{
				{Database: "db", Schema: "public", Table: "t"},
			},
		},
	}
}

func TestMaskingBlockedByUnresolvedColumns(t *testing.T) {
	testCases := []struct {
		name     string
		span     *parserbase.QuerySpan
		instance *store.InstanceMessage
		want     bool
	}{
		{
			name:     "unresolved columns on a masking engine blocks",
			span:     unresolvedSpan(),
			instance: instanceOn(storepb.Engine_POSTGRES),
			want:     true,
		},
		{
			// CockroachDB shares the PostgreSQL extractor but does not support masking.
			name:     "engine that never masks does not block",
			span:     unresolvedSpan(),
			instance: instanceOn(storepb.Engine_COCKROACHDB),
			want:     false,
		},
		{
			name:     "resolved span does not block",
			span:     &parserbase.QuerySpan{Type: parserbase.Select},
			instance: instanceOn(storepb.Engine_POSTGRES),
			want:     false,
		},
		{
			name:     "nil span does not block",
			span:     nil,
			instance: instanceOn(storepb.Engine_POSTGRES),
			want:     false,
		},
		{
			name:     "nil instance does not block",
			span:     unresolvedSpan(),
			instance: nil,
			want:     false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, maskingBlockedByUnresolvedColumns(tc.span, tc.instance))
		})
	}
}

// These engines must enforce the signal once their extractors produce it.
func TestMaskingEnginesAgreeWithSignalProducers(t *testing.T) {
	for _, engine := range []storepb.Engine{
		storepb.Engine_MYSQL,
		storepb.Engine_ORACLE,
		storepb.Engine_MSSQL,
		storepb.Engine_REDSHIFT,
	} {
		require.True(t, maskingBlockedByUnresolvedColumns(unresolvedSpan(), instanceOn(engine)),
			"%s masks, so it must act on the signal once its extractor sets one", engine)
	}
}

func TestColumnsMisalignedWithSpan(t *testing.T) {
	spanOf := func(n int) *parserbase.QuerySpan {
		return &parserbase.QuerySpan{Type: parserbase.Select, Results: make([]parserbase.QuerySpanResult, n)}
	}
	resultOf := func(columns, rows int) *v1pb.QueryResult {
		r := &v1pb.QueryResult{ColumnNames: make([]string, columns)}
		for range rows {
			r.Rows = append(r.Rows, &v1pb.QueryRow{Values: make([]*v1pb.RowValue, columns)})
		}
		return r
	}
	testCases := []struct {
		name   string
		span   *parserbase.QuerySpan
		result *v1pb.QueryResult
		want   bool
	}{
		{name: "same column count", span: spanOf(3), result: resultOf(3, 2), want: false},
		{name: "more columns than the span resolved", span: spanOf(4), result: resultOf(5, 2), want: true},
		{name: "fewer columns than the span resolved", span: spanOf(3), result: resultOf(2, 2), want: true},
		{name: "no rows", span: spanOf(3), result: resultOf(0, 0), want: false},
		{name: "DML affected rows", span: &parserbase.QuerySpan{Type: parserbase.DML}, result: resultOf(1, 1), want: false},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, columnsMisalignedWithSpan(tc.span, tc.result))
		})
	}
}

func TestReturnsPlan(t *testing.T) {
	testCases := []struct {
		engine    storepb.Engine
		statement string
		want      bool
	}{
		{storepb.Engine_MYSQL, "SELECT ssn FROM t", false},
		{storepb.Engine_MYSQL, "EXPLAIN SELECT ssn FROM t", true},
		{storepb.Engine_MYSQL, "# plan it\nEXPLAIN SELECT ssn FROM t", true},
		// MySQL runs the body of an executable comment, and its string holds the
		// comment's first "*/".
		{storepb.Engine_MYSQL, "/*! SELECT ssn, '*/ EXPLAIN' FROM t */", false},
		{storepb.Engine_POSTGRES, "EXPLAIN ANALYZE SELECT ssn FROM t", true},
		{storepb.Engine_POSTGRES, "/* /* */ EXPLAIN */ SELECT ssn FROM t", false},
		{storepb.Engine_TRINO, "EXPLAIN ANALYZE SELECT ssn FROM t", true},
	}
	for _, tc := range testCases {
		t.Run(tc.engine.String()+" "+tc.statement, func(t *testing.T) {
			gCtx := parserbase.GetQuerySpanContext{
				GetDatabaseMetadataFunc: func(_ context.Context, _, database string) (string, *model.DatabaseMetadata, error) {
					table := &metadatapb.TableMetadata{Name: "t", Columns: []*metadatapb.ColumnMetadata{{Name: "ssn", Type: "text"}}}
					schema := &metadatapb.SchemaMetadata{Name: "public", Tables: []*metadatapb.TableMetadata{table}}
					if tc.engine == storepb.Engine_MYSQL {
						schema.Name = ""
					}
					meta := &metadatapb.DatabaseSchemaMetadata{Name: database, Schemas: []*metadatapb.SchemaMetadata{schema}}
					return database, model.NewDatabaseMetadata(meta, nil, nil, tc.engine, true), nil
				},
				ListDatabaseNamesFunc: func(context.Context, string) ([]string, error) { return []string{"db"}, nil },
			}
			statements, err := parserbase.SplitMultiSQL(tc.engine, tc.statement)
			require.NoError(t, err)
			spans, err := parserbase.GetQuerySpan(context.Background(), gCtx, tc.engine, statements, "db", "public", false)
			require.NoError(t, err)
			require.Len(t, spans, 1)
			require.Equal(t, tc.want, returnsPlan(spans[0]))
		})
	}
}

func TestMaskingDataProviderHasColumnWithoutSchema(t *testing.T) {
	t.Parallel()
	p := newEmptyMaskingDataProvider()
	p.databases["db"] = &store.DatabaseMessage{DatabaseName: "db"}
	column := &parserbase.ColumnResource{Database: "db", Schema: "public", Table: "t", Column: "c"}
	require.False(t, p.hasColumn(column))
	p.schemas["db"] = nil
	require.False(t, p.hasColumn(column))
}

// TestSpanTouchesMaskedColumnsReadsPredicateOnlyDatabases covers a masked
// column that only a condition reads, in a database no result column comes
// from, and a database that has never synced.
func TestSpanTouchesMaskedColumnsReadsPredicateOnlyDatabases(t *testing.T) {
	t.Parallel()
	sqlDB, stores, _ := testcontainer.NewMetadataDB(t)
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	_, err := sqlDB.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('default');
		INSERT INTO project (resource_id, workspace, name) VALUES ('project-a', 'default', 'Project A');
	`)
	require.NoError(t, err)
	instance, err := stores.CreateInstance(ctx, &store.InstanceMessage{
		ResourceID: "pg", Workspace: "default",
		Metadata: &storepb.Instance{Engine: storepb.Engine_POSTGRES, Activation: true, DataSources: []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}}},
	})
	require.NoError(t, err)
	for _, name := range []string{"db_a", "db_b", "unsynced"} {
		_, err := stores.UpsertDatabase(ctx, &store.DatabaseMessage{InstanceID: "pg", DatabaseName: name, ProjectID: "project-a", Metadata: &storepb.DatabaseMetadata{}})
		require.NoError(t, err)
	}
	for _, name := range []string{"db_a", "db_b"} {
		_, err := stores.UpsertDBSchema(ctx, "pg", name, &metadatapb.DatabaseSchemaMetadata{
			Name:    name,
			Schemas: []*metadatapb.SchemaMetadata{{Name: "public", Tables: []*metadatapb.TableMetadata{{Name: "t", Columns: []*metadatapb.ColumnMetadata{{Name: "id"}, {Name: "secret"}}}}}},
		}, nil, time.Now())
		require.NoError(t, err)
	}
	payload, err := protojson.Marshal(&storepb.MaskingRulePolicy{Rules: []*storepb.MaskingRulePolicy_MaskingRule{
		maskingRule("secret", `resource.column_name == "secret"`, masker.FullMaskAlgorithm()),
	}})
	require.NoError(t, err)
	_, err = stores.CreatePolicy(ctx, &store.PolicyMessage{
		Workspace: "default", ResourceType: storepb.Policy_WORKSPACE, Resource: common.FormatWorkspace("default"),
		Type: storepb.Policy_MASKING_RULE, Payload: string(payload), Enforce: true,
	})
	require.NoError(t, err)

	s := NewQueryResultMasker(stores)
	m, err := loadMaskingEvaluator(ctx, stores)
	require.NoError(t, err)
	user := &store.UserMessage{Email: "dev@example.com"}
	span := func(predicate parserbase.ColumnResource) *parserbase.QuerySpan {
		return &parserbase.QuerySpan{
			Type:             parserbase.Select,
			Results:          []parserbase.QuerySpanResult{{SourceColumns: parserbase.SourceColumnSet{{Database: "db_a", Schema: "public", Table: "t", Column: "id"}: true}}},
			PredicateColumns: parserbase.SourceColumnSet{predicate: true},
		}
	}

	require.True(t, s.spanTouchesMaskedColumns(ctx, m, instance, user, span(parserbase.ColumnResource{Database: "db_b", Schema: "public", Table: "t", Column: "secret"})))
	require.False(t, s.spanTouchesMaskedColumns(ctx, m, instance, user, span(parserbase.ColumnResource{Database: "db_b", Schema: "public", Table: "t", Column: "id"})))
	require.False(t, s.spanTouchesMaskedColumns(ctx, m, instance, user, span(parserbase.ColumnResource{Database: "unsynced", Schema: "public", Table: "t", Column: "secret"})))
}
