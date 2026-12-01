package plancheck

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"slices"
	"testing"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	parserbase "github.com/bytebase/bytebase/backend/plugin/parser/base"
	_ "github.com/bytebase/bytebase/backend/plugin/parser/oceanbase"
	"github.com/bytebase/bytebase/backend/store/model"
)

func TestCalculateAffectedRows(t *testing.T) {
	type estimate struct {
		statement string
		rows      int64
		err       error
	}
	repeat := func(count int, format string, rows int64) []estimate {
		var estimates []estimate
		for i := range count {
			estimates = append(estimates, estimate{fmt.Sprintf(format, i+1), rows, nil})
		}
		return estimates
	}
	for _, tc := range []struct {
		name         string
		statements   []estimate
		dmlCount     int
		insertCount  int
		wantRows     int64
		wantWarning  string
		wantExplains int
	}{
		{
			name:         "every_dml_estimated_sums_exactly",
			statements:   []estimate{{"u1", 10, nil}, {"u2", 17, nil}, {"u3", 34, nil}},
			dmlCount:     3,
			wantRows:     61,
			wantExplains: 3,
		},
		{
			name:         "dml_without_text_counts_as_the_average_estimate",
			statements:   []estimate{{"u1", 10, nil}, {"u2", 30, nil}},
			dmlCount:     5,
			wantRows:     100,
			wantWarning:  "Affected rows could not be estimated for 3 of 5 DML statements.",
			wantExplains: 2,
		},
		{
			// The ten one-row updates share a shape, so the delete after them is still estimated.
			name: "samples_cover_every_shape",
			statements: append(repeat(10, "UPDATE t SET v = 'y' WHERE id = %d;", 1),
				estimate{"DELETE FROM big WHERE s_id <= 50;", 5000, nil}),
			dmlCount:     11,
			wantRows:     5010,
			wantExplains: 10,
		},
		{
			// Five statements of each shape are estimated: 2 * 15 + 100 * 5.
			name: "shape_average_counts_for_its_unsampled_statements",
			statements: append(repeat(15, "UPDATE t SET c = c + 1 WHERE id = %d;", 2),
				repeat(5, "DELETE FROM big WHERE s_id = %d;", 100)...),
			dmlCount:     20,
			wantRows:     530,
			wantExplains: 10,
		},
		{
			// The first ten shapes are estimated at 10 rows each; the other two count as that average.
			name:         "shapes_beyond_the_samples_count_as_the_average_estimate",
			statements:   append(repeat(10, "UPDATE t%d SET c = 1;", 10), estimate{"DELETE FROM a;", 1000, nil}, estimate{"DELETE FROM b;", 1000, nil}),
			dmlCount:     12,
			wantRows:     120,
			wantWarning:  "Affected rows could not be estimated for 2 of 12 DML statements.",
			wantExplains: 10,
		},
		{
			name:         "failed_sample_warns",
			statements:   []estimate{{"u1", 3, nil}, {"d1", 0, errors.New("table t_new does not exist")}},
			dmlCount:     2,
			insertCount:  4,
			wantRows:     10,
			wantWarning:  "Affected rows could not be estimated for 1 of 2 DML statements: table t_new does not exist",
			wantExplains: 2,
		},
		{
			// The shape's other statement is estimated, so the failed one counts as that estimate.
			name:         "failed_sample_of_an_estimated_shape_warns",
			statements:   []estimate{{"UPDATE t SET c = 1;", 0, errors.New("deadlock detected")}, {"UPDATE t SET c = 2;", 5, nil}},
			dmlCount:     2,
			wantRows:     10,
			wantWarning:  "Affected rows could not be estimated for 1 of 2 DML statements: deadlock detected",
			wantExplains: 2,
		},
		{
			// One sampled shape fails and two shapes are never sampled; all three count as the average of the other nine.
			name:         "failures_and_unsampled_shapes_warn_together",
			statements:   append(append([]estimate{{"DELETE FROM missing;", 0, errors.New("table missing does not exist")}}, repeat(9, "UPDATE t%d SET c = 1;", 10)...), estimate{"DELETE FROM a;", 1000, nil}, estimate{"DELETE FROM b;", 1000, nil}),
			dmlCount:     12,
			wantRows:     120,
			wantWarning:  "Affected rows could not be estimated for 3 of 12 DML statements: table missing does not exist",
			wantExplains: 10,
		},
		{
			name:         "every_sample_failed",
			statements:   []estimate{{"d1", 0, errors.New("syntax error")}},
			dmlCount:     1,
			insertCount:  4,
			wantRows:     4,
			wantWarning:  "Affected rows could not be estimated for 1 of 1 DML statements: syntax error",
			wantExplains: 1,
		},
		{
			name:        "dml_without_text",
			dmlCount:    2,
			wantWarning: "Affected rows could not be estimated for 2 of 2 DML statements.",
		},
		{
			name:         "saturates_instead_of_overflowing",
			statements:   []estimate{{"u1", math.MaxInt64/2 + 1, nil}, {"u2", math.MaxInt64/2 + 1, nil}},
			dmlCount:     3,
			wantRows:     math.MaxInt64,
			wantWarning:  "Affected rows could not be estimated for 1 of 3 DML statements.",
			wantExplains: 2,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changeSummary := &parserbase.ChangeSummary{
				ChangedResources: model.NewChangedResources(nil /* dbMetadata */),
				DMLCount:         tc.dmlCount,
				InsertCount:      tc.insertCount,
			}
			estimates := map[string]estimate{}
			for _, e := range tc.statements {
				changeSummary.DMLStatements = append(changeSummary.DMLStatements, e.statement)
				changeSummary.DMLShapes = append(changeSummary.DMLShapes, literalShape.ReplaceAllString(e.statement, "?"))
				estimates[e.statement] = e
			}
			explains := 0
			explain := func(_ context.Context, statement string) (int64, error) {
				explains++
				e := estimates[statement]
				return e.rows, e.err
			}

			rows, warning := calculateAffectedRows(context.Background(), changeSummary, explain)
			require.Equal(t, tc.wantRows, rows)
			require.Equal(t, tc.wantWarning, warning)
			require.Equal(t, tc.wantExplains, explains)
		})
	}
}

// reportEngines derives the list from common.EngineSupportStatementReport so a
// newly admitted engine is covered without editing this test.
func reportEngines() []storepb.Engine {
	values := make([]int32, 0, len(storepb.Engine_name))
	for v := range storepb.Engine_name {
		values = append(values, v)
	}
	slices.Sort(values)

	var engines []storepb.Engine
	for _, v := range values {
		if engine := storepb.Engine(v); common.EngineSupportStatementReport(engine) {
			engines = append(engines, engine)
		}
	}
	return engines
}

func dedupeStatementTypes(types []storepb.StatementType) []storepb.StatementType {
	seen := make(map[storepb.StatementType]bool, len(types))
	var out []storepb.StatementType
	for _, t := range types {
		if seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out
}

// The approval evaluator reads statement.sql_type from the report, so every
// report engine must classify the sheet (BYT-10136).
func TestSummaryStatementTypesCoverEveryReportEngine(t *testing.T) {
	const sheet = "CREATE TABLE t (id INT);\nUPDATE t SET id = 1 WHERE id = 2;\nDROP TABLE t;"
	want := []storepb.StatementType{
		storepb.StatementType_CREATE_TABLE,
		storepb.StatementType_UPDATE,
		storepb.StatementType_DROP_TABLE,
	}

	engines := reportEngines()
	require.Contains(t, engines, storepb.Engine_OCEANBASE, "OceanBase must be a report engine for this test to guard it")

	for _, engine := range engines {
		t.Run(engine.String(), func(t *testing.T) {
			stmts, err := parserbase.ParseStatements(engine, sheet)
			require.NoError(t, err)

			got, err := SummaryStatementTypes(engine, parserbase.ExtractASTs(stmts))
			require.NoError(t, err)
			require.ElementsMatch(t, want, dedupeStatementTypes(got))
		})
	}
}

// The MySQL-family classifier keeps STATEMENT_TYPE_UNSPECIFIED, so a DDL rule
// written as the negation of a DML list fails closed on an unclassified
// OceanBase statement.
func TestSummaryStatementTypesOceanBase(t *testing.T) {
	tests := []struct {
		name      string
		statement string
		want      []storepb.StatementType
	}{
		{"insert", "INSERT INTO t1 VALUES (1, 'a');", []storepb.StatementType{storepb.StatementType_INSERT}},
		{"insert with parallel hint", "INSERT /*+ PARALLEL(4) */ INTO t1 SELECT * FROM t2;", []storepb.StatementType{storepb.StatementType_INSERT}},
		{"update", "UPDATE t1 SET c1 = 'x' WHERE id = 1;", []storepb.StatementType{storepb.StatementType_UPDATE}},
		{"delete", "DELETE FROM t1 WHERE id = 1;", []storepb.StatementType{storepb.StatementType_DELETE}},
		{
			"create subpartitioned table",
			"CREATE TABLE t4 (id INT PRIMARY KEY, c1 INT) PARTITION BY RANGE(id) SUBPARTITION BY HASH(c1) SUBPARTITIONS 4 (PARTITION p0 VALUES LESS THAN (100), PARTITION p1 VALUES LESS THAN MAXVALUE);",
			[]storepb.StatementType{storepb.StatementType_CREATE_TABLE},
		},
		{
			"create range columns partitioned table",
			"CREATE TABLE t6 (id INT, dt DATE) PARTITION BY RANGE COLUMNS(dt) (PARTITION p0 VALUES LESS THAN ('2020-01-01'));",
			[]storepb.StatementType{storepb.StatementType_CREATE_TABLE},
		},
		{"alter table add column", "ALTER TABLE t1 ADD COLUMN c2 INT;", []storepb.StatementType{storepb.StatementType_ALTER_TABLE}},
		{"alter table modify column", "ALTER TABLE t1 MODIFY COLUMN c1 VARCHAR(20);", []storepb.StatementType{storepb.StatementType_ALTER_TABLE}},
		{"alter table add partition", "ALTER TABLE t1 ADD PARTITION (PARTITION p2 VALUES LESS THAN (200));", []storepb.StatementType{storepb.StatementType_ALTER_TABLE}},
		{"create index", "CREATE INDEX idx ON t1 (c1);", []storepb.StatementType{storepb.StatementType_CREATE_INDEX}},
		{"drop index", "DROP INDEX idx ON t1;", []storepb.StatementType{storepb.StatementType_DROP_INDEX}},
		{"truncate", "TRUNCATE TABLE t1;", []storepb.StatementType{storepb.StatementType_TRUNCATE}},
		{"drop table", "DROP TABLE t1;", []storepb.StatementType{storepb.StatementType_DROP_TABLE}},
		{
			"session variable is unclassified, not dropped",
			"SET SESSION ob_query_timeout = 10000000;",
			[]storepb.StatementType{storepb.StatementType_STATEMENT_TYPE_UNSPECIFIED},
		},
		{
			"mixed sheet keeps every type",
			"UPDATE t1 SET c1 = 'x' WHERE id = 1;\nALTER TABLE t1 ADD COLUMN c2 INT;",
			[]storepb.StatementType{storepb.StatementType_UPDATE, storepb.StatementType_ALTER_TABLE},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stmts, err := parserbase.ParseStatements(storepb.Engine_OCEANBASE, tt.statement)
			require.NoError(t, err)

			got, err := SummaryStatementTypes(storepb.Engine_OCEANBASE, parserbase.ExtractASTs(stmts))
			require.NoError(t, err)
			require.ElementsMatch(t, tt.want, dedupeStatementTypes(got))
		})
	}
}

// An engine without a registered classifier must error rather than yield an
// empty list, which would silently drop every statement.sql_type rule.
func TestSummaryStatementTypesRejectsEngineWithoutClassifier(t *testing.T) {
	_, err := SummaryStatementTypes(storepb.Engine_SNOWFLAKE, nil)
	require.Error(t, err)
}

// TestBuildSQLSummaryReportReportsMariaDBOnlyStatements pins the report a sheet
// of MariaDB-only syntax gets. A statement the extractor cannot read counts as
// skipped, and one skipped statement withholds the whole report: no changed
// resources and no affected-rows estimate for the sheet.
func TestBuildSQLSummaryReportReportsMariaDBOnlyStatements(t *testing.T) {
	for _, tc := range []struct {
		name      string
		statement string
		wantRows  int64
	}{
		{name: "mysql_parsable_sheet", statement: "UPDATE t SET a = 1 WHERE id = 1;", wantRows: 7},
		{name: "mariadb_only_dml", statement: "UPDATE t SET a = 1 WHERE id = 1;\nDELETE FROM t WHERE id = 2 RETURNING id;", wantRows: 14},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stmts, err := parserbase.ParseStatements(storepb.Engine_MARIADB, tc.statement)
			require.NoError(t, err)
			changeSummary, err := parserbase.ExtractChangedResources(storepb.Engine_MARIADB, "db", "", nil /* dbMetadata */, parserbase.ExtractASTs(stmts), tc.statement)
			require.NoError(t, err)
			explain := func(context.Context, string) (int64, error) { return 7, nil }

			report, warning := buildSQLSummaryReport(context.Background(), nil /* sqlTypes */, changeSummary, explain)

			require.NotNil(t, report)
			require.Equal(t, tc.wantRows, report.AffectedRows)
			require.NotNil(t, report.ChangedResources)
			require.Empty(t, warning)
		})
	}
}

// TestBuildSQLSummaryReportOmitsReportWithSkippedStatements covers the refusal on
// its own. No engine sets SkippedStatements, so the summary is built here rather
// than extracted from a statement.
func TestBuildSQLSummaryReportOmitsReportWithSkippedStatements(t *testing.T) {
	explains := 0
	explain := func(context.Context, string) (int64, error) {
		explains++
		return 7, nil
	}

	report, warning := buildSQLSummaryReport(context.Background(), nil /* sqlTypes */, &parserbase.ChangeSummary{
		ChangedResources:  model.NewChangedResources(nil /* dbMetadata */),
		DMLStatements:     []string{"UPDATE t SET a = 1 WHERE id = 1;"},
		DMLCount:          1,
		SkippedStatements: 1,
	}, explain)

	require.Nil(t, report)
	require.Equal(t, "Affected rows and changed resources are not reported because 1 of the statements could not be read.", warning)
	require.Zero(t, explains)
}

// literalShape stands in for an engine's statement shape: statements share a
// shape when they differ only in literals.
var literalShape = regexp.MustCompile(`'[^']*'|\b\d+\b`)
