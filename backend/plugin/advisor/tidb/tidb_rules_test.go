package tidb

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/component/sheet"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/advisor"
)

// TestTiDBRules pins Bytebase's wiring of the omni TiDB V1 rules: each payload
// kind, the synced and walked-through schema, status from level (NAMING_TABLE
// runs at ERROR), an omni title, and the live rules Bytebase runs itself. Every
// rule's own corpus is omni's tidb/v1review/testdata.
func TestTiDBRules(t *testing.T) {
	rules := []*storepb.SQLReviewRule{
		{Type: storepb.SQLReviewRule_NAMING_TABLE, Level: storepb.SQLReviewRule_ERROR, Payload: &storepb.SQLReviewRule_NamingPayload{NamingPayload: &storepb.SQLReviewRule_NamingRulePayload{Format: "^[a-z]+(_[a-z]+)*$", MaxLength: 64}}},
		{Type: storepb.SQLReviewRule_NAMING_INDEX_UK, Level: storepb.SQLReviewRule_WARNING, Payload: &storepb.SQLReviewRule_NamingPayload{NamingPayload: &storepb.SQLReviewRule_NamingRulePayload{Format: "^$|^uk_{{table}}_{{column_list}}$", MaxLength: 64}}},
		{Type: storepb.SQLReviewRule_STATEMENT_DML_DRY_RUN, Level: storepb.SQLReviewRule_WARNING},
		{Type: storepb.SQLReviewRule_TABLE_COMMENT, Level: storepb.SQLReviewRule_WARNING, Payload: &storepb.SQLReviewRule_CommentConventionPayload{CommentConventionPayload: &storepb.SQLReviewRule_CommentConventionRulePayload{Required: true, MaxLength: 10}}},
		{Type: storepb.SQLReviewRule_COLUMN_DISALLOW_DROP_IN_INDEX, Level: storepb.SQLReviewRule_WARNING},
		{Type: storepb.SQLReviewRule_COLUMN_TYPE_DISALLOW_LIST, Level: storepb.SQLReviewRule_WARNING, Payload: &storepb.SQLReviewRule_StringArrayPayload{StringArrayPayload: &storepb.SQLReviewRule_StringArrayRulePayload{List: []string{"JSON", "BINARY_FLOAT"}}}},
		{Type: storepb.SQLReviewRule_INDEX_KEY_NUMBER_LIMIT, Level: storepb.SQLReviewRule_WARNING, Payload: &storepb.SQLReviewRule_NumberPayload{NumberPayload: &storepb.SQLReviewRule_NumberRulePayload{Number: 5}}},
		{Type: storepb.SQLReviewRule_INDEX_TOTAL_NUMBER_LIMIT, Level: storepb.SQLReviewRule_WARNING, Payload: &storepb.SQLReviewRule_NumberPayload{NumberPayload: &storepb.SQLReviewRule_NumberRulePayload{Number: 5}}},
	}

	for _, rule := range rules {
		advisor.RunSQLReviewRuleTest(t, rule, storepb.Engine_TIDB, false /* record */)
	}
}

// TestTiDBPriorBackupCheckAdvisor exercises Bytebase's BUILTIN_PRIOR_BACKUP_CHECK
// adapter wiring and advice rendering across all finding classes. Exhaustive
// AST and catalog resolution rules live in omni/tidb/v1review.
func TestTiDBPriorBackupCheckAdvisor(t *testing.T) {
	sm := sheet.NewManager()
	largeStatement := "UPDATE tech_book SET id = 1 WHERE id = 2; -- " + strings.Repeat("x", 2*1024*1024+100)
	cases := []struct {
		name              string
		statement         string
		backupDBPresent   bool
		wantContentSubstr []string
		wantEmpty         bool
	}{
		{
			name:              "mixed DDL and DML",
			statement:         "CREATE TABLE t(id INT);\nUPDATE tech_book SET id = 1 WHERE id = 2;",
			backupDBPresent:   true,
			wantContentSubstr: []string{"mixed DDL and DML"},
		},
		{
			name:              "backup database missing",
			statement:         "UPDATE tech_book SET id = 1 WHERE id = 2;",
			backupDBPresent:   false,
			wantContentSubstr: []string{"does not exist"},
		},
		{
			name:            "single UPDATE passes",
			statement:       "UPDATE tech_book SET id = 1 WHERE id = 2;",
			backupDBPresent: true,
			wantEmpty:       true,
		},
		{
			name:              "mixed DML on same table",
			statement:         "UPDATE tech_book SET id = 1 WHERE id = 2;\nDELETE FROM tech_book WHERE id = 3;",
			backupDBPresent:   true,
			wantContentSubstr: []string{"mixed DML statements on the same table", "tech_book"},
		},
		{
			name: "count cap across multiple tables",
			statement: "UPDATE tech_book SET id = 1 WHERE id = 1;\n" +
				"UPDATE tech_book SET id = 2 WHERE id = 2;\n" +
				"UPDATE tech_book SET id = 3 WHERE id = 3;\n" +
				"UPDATE orders SET order_id = 4 WHERE order_id = 4;\n" +
				"UPDATE orders SET order_id = 5 WHERE order_id = 5;\n" +
				"UPDATE orders SET order_id = 6 WHERE order_id = 6;",
			backupDBPresent:   true,
			wantContentSubstr: []string{"more than 5 DML statements across different tables"},
		},
		{
			name:              "size cap exceeded",
			statement:         largeStatement,
			backupDBPresent:   true,
			wantContentSubstr: []string{"The size of the SQL statements exceeds the maximum limit of"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := advisor.Context{
				DBType:            storepb.Engine_TIDB,
				DBSchema:          advisor.MockMySQLDatabase,
				EnablePriorBackup: true,
				NoAppendBuiltin:   true,
				InstanceID:        "instance",
				ListDatabaseNamesFunc: func(context.Context, string) ([]string, error) {
					if tc.backupDBPresent {
						return []string{"bbdataarchive"}, nil
					}
					return nil, nil
				},
			}
			rule := &storepb.SQLReviewRule{
				Type:   storepb.SQLReviewRule_BUILTIN_PRIOR_BACKUP_CHECK,
				Level:  storepb.SQLReviewRule_WARNING,
				Engine: storepb.Engine_TIDB,
			}
			adviceList, err := advisor.SQLReviewCheck(context.Background(), sm, tc.statement, []*storepb.SQLReviewRule{rule}, ctx)
			require.NoError(t, err)
			if tc.wantEmpty {
				require.Empty(t, adviceList)
				return
			}
			require.NotEmpty(t, adviceList)
			require.Equal(t, storepb.SQLReviewRule_BUILTIN_PRIOR_BACKUP_CHECK.String(), adviceList[0].Title)
			joined := ""
			for _, a := range adviceList {
				joined += a.Content + "\n"
			}
			for _, want := range tc.wantContentSubstr {
				require.Contains(t, joined, want)
			}
		})
	}
}
