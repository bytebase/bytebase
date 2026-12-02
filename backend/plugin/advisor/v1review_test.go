package advisor

import (
	"context"
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/bytebase/omni/v1review"
	omnicode "github.com/bytebase/omni/v1review/code"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
	"github.com/bytebase/bytebase/backend/store/model"
)

type fakeAST struct{ node int }

func (fakeAST) ASTStartPosition() *storepb.Position { return nil }

func TestV1Adapter(t *testing.T) {
	var got *v1review.Input[int]
	rule := func(in *v1review.Input[int]) ([]v1review.Advice, error) {
		got = in
		return []v1review.Advice{
			{Code: omnicode.CompatibilityDropTable, Content: "a", Start: &v1review.Position{Line: 3}},
			{Code: omnicode.Internal, Title: "Internal", Content: "b", Warning: true},
		}, nil
	}
	extracts := 0
	v := &V1[int]{Engine: v1review.NewEngine(v1review.EngineOptions[int]{}), memoKey: "test", getNode: func(a base.AST) (int, bool) {
		extracts++
		return a.(fakeAST).node, true
	}}
	check := v.advisor(rule)
	checkCtx := Context{
		DBType: storepb.Engine_POSTGRES,
		ParsedStatements: []base.ParsedStatement{
			{Statement: base.Statement{Text: "DROP TABLE t;", Start: &storepb.Position{Line: 2, Column: 3}}, AST: fakeAST{node: 7}},
			{Statement: base.Statement{Text: ";"}},
		},
		Rule: &storepb.SQLReviewRule{
			Type:    storepb.SQLReviewRule_NAMING_INDEX_IDX,
			Level:   storepb.SQLReviewRule_ERROR,
			Payload: &storepb.SQLReviewRule_NamingPayload{NamingPayload: &storepb.SQLReviewRule_NamingRulePayload{Format: "^idx_{{table}}$", MaxLength: 5}},
		},
	}
	checkCtx.InitMemo()

	advices, err := check(context.Background(), checkCtx)
	require.NoError(t, err)
	require.Equal(t, []*storepb.Advice{
		{Status: storepb.Advice_ERROR, Code: 103, Title: "NAMING_INDEX_IDX", Content: "a", StartPosition: &storepb.Position{Line: 3}},
		{Status: storepb.Advice_WARNING, Code: 1, Title: "Internal", Content: "b"},
	}, advices)
	require.Equal(t, "NAMING_INDEX_IDX", got.Type)
	require.Equal(t, []int{7}, got.Nodes)
	require.Equal(t, v1review.Statement[int]{Node: 7, Text: "DROP TABLE t;", BaseLine: 1, Start: &v1review.Position{Line: 2, Column: 3}}, got.Statements[0])
	require.Equal(t, &v1review.NamingPayload{Format: "^idx_{{table}}$", MaxLength: 5}, got.Payload.Naming)
	require.Nil(t, got.PriorBackup)

	_, err = check(context.Background(), checkCtx)
	require.NoError(t, err)
	require.Equal(t, 1, extracts, "statements are extracted once per review")

	checkCtx.Rule.Payload = &storepb.SQLReviewRule_NamingPayload{NamingPayload: &storepb.SQLReviewRule_NamingRulePayload{Format: "{{referenced_table}}"}}
	_, err = check(context.Background(), checkCtx)
	require.EqualError(t, err, "invalid template {{referenced_table}} for rule NAMING_INDEX_IDX")

	checkCtx.Rule.Level = storepb.SQLReviewRule_LEVEL_UNSPECIFIED
	_, err = check(context.Background(), checkCtx)
	require.EqualError(t, err, "unexpected rule level type: LEVEL_UNSPECIFIED")

	// Prior backup is skipped before the level is read, and otherwise gets the backup facts.
	checkCtx.Rule = &storepb.SQLReviewRule{Type: storepb.SQLReviewRule_BUILTIN_PRIOR_BACKUP_CHECK}
	advices, err = check(context.Background(), checkCtx)
	require.NoError(t, err)
	require.Nil(t, advices)

	checkCtx.Rule.Level = storepb.SQLReviewRule_WARNING
	checkCtx.EnablePriorBackup = true
	checkCtx.StatementsTotalSize = 42
	checkCtx.OriginalMetadata = model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{Schemas: []*metadatapb.SchemaMetadata{{Name: "bbdataarchive"}}}, nil, nil, storepb.Engine_POSTGRES, true)
	_, err = check(context.Background(), checkCtx)
	require.NoError(t, err)
	require.Equal(t, &v1review.PriorBackupFacts{TotalSize: 42, MaxSize: 2 * 1024 * 1024, Database: "bbdataarchive", DatabaseExists: true}, got.PriorBackup)

	checkCtx.DBType = storepb.Engine_MYSQL
	checkCtx.ListDatabaseNamesFunc = func(context.Context, string) ([]string, error) { return []string{"bbdataarchive"}, nil }
	_, err = check(context.Background(), checkCtx)
	require.NoError(t, err)
	require.True(t, got.PriorBackup.DatabaseExists)
}
