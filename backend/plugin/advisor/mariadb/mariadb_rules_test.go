package mariadb

import (
	"context"
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/bytebase/omni/v1review/code"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/component/sheet"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/advisor"
	"github.com/bytebase/bytebase/backend/store/model"
)

// TestMariaDBRules is the seam corpus for Bytebase's V1 adapter: a case per
// payload kind, the original and walked-through schema snapshots, and a syntax
// error. Each rule's full corpus is in omni's
// mariadb/v1review/testdata.
func TestMariaDBRules(t *testing.T) {
	rules := []*storepb.SQLReviewRule{
		{Type: storepb.SQLReviewRule_NAMING_TABLE, Level: storepb.SQLReviewRule_WARNING, Payload: &storepb.SQLReviewRule_NamingPayload{NamingPayload: &storepb.SQLReviewRule_NamingRulePayload{Format: "^[a-z]+(_[a-z]+)*$", MaxLength: 64}}},
		{Type: storepb.SQLReviewRule_NAMING_INDEX_IDX, Level: storepb.SQLReviewRule_WARNING, Payload: &storepb.SQLReviewRule_NamingPayload{NamingPayload: &storepb.SQLReviewRule_NamingRulePayload{Format: "^$|^idx_{{table}}_{{column_list}}$", MaxLength: 64}}},
		{Type: storepb.SQLReviewRule_TABLE_COMMENT, Level: storepb.SQLReviewRule_WARNING, Payload: &storepb.SQLReviewRule_CommentConventionPayload{CommentConventionPayload: &storepb.SQLReviewRule_CommentConventionRulePayload{Required: true, MaxLength: 10}}},
		{Type: storepb.SQLReviewRule_COLUMN_TYPE_DISALLOW_LIST, Level: storepb.SQLReviewRule_WARNING, Payload: &storepb.SQLReviewRule_StringArrayPayload{StringArrayPayload: &storepb.SQLReviewRule_StringArrayRulePayload{List: []string{"JSON", "BINARY_FLOAT"}}}},
		{Type: storepb.SQLReviewRule_COLUMN_MAXIMUM_VARCHAR_LENGTH, Level: storepb.SQLReviewRule_WARNING, Payload: &storepb.SQLReviewRule_NumberPayload{NumberPayload: &storepb.SQLReviewRule_NumberRulePayload{Number: 2560}}},
		{Type: storepb.SQLReviewRule_INDEX_TOTAL_NUMBER_LIMIT, Level: storepb.SQLReviewRule_WARNING, Payload: &storepb.SQLReviewRule_NumberPayload{NumberPayload: &storepb.SQLReviewRule_NumberRulePayload{Number: 5}}},
	}

	for _, rule := range rules {
		advisor.RunSQLReviewRuleTest(t, rule, storepb.Engine_MARIADB, false /* record */)
	}
}

func TestMariaDBPriorBackupCheckAdvisor(t *testing.T) {
	sm := sheet.NewManager()
	for _, tc := range []struct {
		name        string
		statement   string
		wantSubstr  string
		wantEmptyOK bool
	}{
		{
			name:       "mixed DDL and DML",
			statement:  "CREATE TABLE t(id INT);\nUPDATE test SET c1 = 1 WHERE b1 = 1;",
			wantSubstr: "mixed DDL and DML",
		},
		{
			name:       "MariaDB sequence DDL mixed with DML",
			statement:  "CREATE SEQUENCE s START WITH 1;\nDELETE FROM test WHERE b1 = 1;",
			wantSubstr: "mixed DDL and DML",
		},
		{
			name:        "MariaDB-only DELETE RETURNING passes",
			statement:   "DELETE FROM test WHERE b1 = 2 RETURNING b1;",
			wantEmptyOK: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			adviceList, err := advisor.SQLReviewCheck(context.Background(), sm, tc.statement, nil, advisor.Context{
				DBType:            storepb.Engine_MARIADB,
				DBSchema:          advisor.MockMySQLDatabase,
				EnablePriorBackup: true,
				InstanceID:        "instance",
				ListDatabaseNamesFunc: func(context.Context, string) ([]string, error) {
					return []string{"bbdataarchive"}, nil
				},
			})
			require.NoError(t, err)
			if tc.wantEmptyOK {
				require.Empty(t, adviceList)
				return
			}
			require.NotEmpty(t, adviceList)
			require.Equal(t, storepb.SQLReviewRule_BUILTIN_PRIOR_BACKUP_CHECK.String(), adviceList[0].Title)
			require.Contains(t, adviceList[0].Content, tc.wantSubstr)
		})
	}
}

// TestMariaDBSQLReviewReviewsMariaDBOnlyStatements pins the other half: a rule
// fires on a statement only MariaDB accepts, rather than the review walking
// straight past it.
func TestMariaDBSQLReviewReviewsMariaDBOnlyStatements(t *testing.T) {
	sm := sheet.NewManager()
	finalMetadata := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{Name: "test"}, nil, nil, storepb.Engine_MARIADB, true)
	statement := "CREATE TABLE t (a INT);\nCREATE OR REPLACE TABLE u (a INT);"

	adviceList, err := advisor.SQLReviewCheck(context.Background(), sm, statement, []*storepb.SQLReviewRule{
		{Type: storepb.SQLReviewRule_TABLE_REQUIRE_PK, Level: storepb.SQLReviewRule_ERROR, Engine: storepb.Engine_MARIADB},
	}, advisor.Context{
		DBType:        storepb.Engine_MARIADB,
		DBSchema:      advisor.MockMySQLDatabase,
		FinalMetadata: finalMetadata,
	})

	require.NoError(t, err)
	require.Len(t, adviceList, 2)
	var flagged []string
	for _, advice := range adviceList {
		require.Equal(t, int32(code.TableNoPK), advice.Code)
		flagged = append(flagged, advice.Content)
	}
	require.ElementsMatch(t, []string{"Table `t` requires PRIMARY KEY", "Table `u` requires PRIMARY KEY"}, flagged)
}
