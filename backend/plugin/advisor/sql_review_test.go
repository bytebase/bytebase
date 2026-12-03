package advisor

import (
	"context"
	"strings"
	"testing"

	"github.com/bytebase/omni/v1review/code"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/sheet"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// A statement over the maximum size is reported without being parsed, at the size and level of
// the rule for its engine, or else of the builtin one.
func TestSQLReviewCheckMaximumSQLSize(t *testing.T) {
	large := strings.Repeat("not sql\n", common.MaxSheetCheckSize/len("not sql\n")+1)
	size := func(engine storepb.Engine, level storepb.SQLReviewRule_Level, number int) *storepb.SQLReviewRule {
		return &storepb.SQLReviewRule{
			Type: storepb.SQLReviewRule_BUILTIN_STATEMENT_MAXIMUM_SQL_SIZE, Level: level, Engine: engine,
			Payload: &storepb.SQLReviewRule_NumberPayload{NumberPayload: &storepb.SQLReviewRule_NumberRulePayload{Number: int32(number)}},
		}
	}
	for _, tc := range []struct {
		name      string
		engine    storepb.Engine
		statement string
		rules     []*storepb.SQLReviewRule
		noBuiltin bool
		want      storepb.Advice_Status
	}{
		{name: "configured", engine: storepb.Engine_ORACLE, statement: "not sql, 10 bytes", rules: []*storepb.SQLReviewRule{size(storepb.Engine_ORACLE, storepb.SQLReviewRule_ERROR, 10)}, noBuiltin: true, want: storepb.Advice_ERROR},
		{name: "builtin", engine: storepb.Engine_ORACLE, statement: large, want: storepb.Advice_WARNING},
		{name: "another engine's size", engine: storepb.Engine_POSTGRES, statement: large, rules: []*storepb.SQLReviewRule{size(storepb.Engine_MYSQL, storepb.SQLReviewRule_ERROR, len(large)+1)}, want: storepb.Advice_WARNING},
		{name: "another engine's rules", engine: storepb.Engine_POSTGRES, statement: large, rules: []*storepb.SQLReviewRule{{Type: storepb.SQLReviewRule_STATEMENT_DISALLOW_LIMIT, Level: storepb.SQLReviewRule_ERROR, Engine: storepb.Engine_MYSQL}}, want: storepb.Advice_WARNING},
		{name: "no engine's size", engine: storepb.Engine_POSTGRES, statement: large, rules: []*storepb.SQLReviewRule{size(storepb.Engine_ENGINE_UNSPECIFIED, storepb.SQLReviewRule_WARNING, len(large)+1), size(storepb.Engine_POSTGRES, storepb.SQLReviewRule_ERROR, 10)}, noBuiltin: true, want: storepb.Advice_ERROR},
		{name: "under the configured size", engine: storepb.Engine_ORACLE, statement: large, rules: []*storepb.SQLReviewRule{size(storepb.Engine_ORACLE, storepb.SQLReviewRule_ERROR, len(large)+1)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			advices, err := SQLReviewCheck(context.Background(), sheet.NewManager(), tc.statement, tc.rules, Context{DBType: tc.engine, NoAppendBuiltin: tc.noBuiltin})
			require.NoError(t, err)
			require.NotEmpty(t, advices)
			require.Equal(t, tc.want != storepb.Advice_STATUS_UNSPECIFIED, advices[0].Code == int32(code.StatementExceedMaximumSQLSize))
			if tc.want != storepb.Advice_STATUS_UNSPECIFIED {
				require.Len(t, advices, 1)
				require.Equal(t, tc.want, advices[0].Status)
				require.Equal(t, "BUILTIN_STATEMENT_MAXIMUM_SQL_SIZE", advices[0].Title)
				require.Contains(t, advices[0].Content, "exceeds the maximum SQL size")
			}
		})
	}
}

func TestSQLReviewCheckSkipsEngineUnspecifiedRule(t *testing.T) {
	adviceList, err := SQLReviewCheck(context.Background(), sheet.NewManager(), "COMMIT;", []*storepb.SQLReviewRule{
		{Type: storepb.SQLReviewRule_STATEMENT_DISALLOW_COMMIT, Level: storepb.SQLReviewRule_ERROR, Engine: storepb.Engine_ENGINE_UNSPECIFIED},
	}, Context{DBType: storepb.Engine_POSTGRES, NoAppendBuiltin: true})
	require.NoError(t, err)
	require.Empty(t, adviceList)
}

func TestBuiltinRules(t *testing.T) {
	backup := storepb.SQLReviewRule_BUILTIN_PRIOR_BACKUP_CHECK
	walk := storepb.SQLReviewRule_BUILTIN_WALK_THROUGH_CHECK
	offered := map[storepb.Engine][]storepb.SQLReviewRule_Type{
		storepb.Engine_MYSQL: {backup, walk}, storepb.Engine_MARIADB: {backup, walk}, storepb.Engine_TIDB: {backup, walk}, storepb.Engine_POSTGRES: {backup, walk},
		storepb.Engine_OCEANBASE: {walk}, storepb.Engine_MSSQL: {backup}, storepb.Engine_ORACLE: {backup},
	}
	for value := range storepb.Engine_name {
		engine := storepb.Engine(value)
		rules := GetBuiltinRules(engine)
		require.Equal(t, storepb.SQLReviewRule_BUILTIN_STATEMENT_MAXIMUM_SQL_SIZE, rules[0].Type)
		require.Equal(t, int32(common.MaxSheetCheckSize), rules[0].GetNumberPayload().Number)
		var got []storepb.SQLReviewRule_Type
		for _, rule := range rules {
			require.Equal(t, storepb.SQLReviewRule_WARNING, rule.Level)
			require.Equal(t, engine, rule.Engine)
			got = append(got, rule.Type)
		}
		require.ElementsMatch(t, offered[engine], got[1:], engine)

		// Review is offered for exactly the engines with rules, and a plan check skips it without the second list.
		require.Equal(t, len(advisors[engine]) > 0, common.EngineSupportSQLReview(engine), engine)
		require.True(t, len(advisors[engine]) == 0 || common.EngineSupportStatementAdvise(engine), engine)
	}
}
