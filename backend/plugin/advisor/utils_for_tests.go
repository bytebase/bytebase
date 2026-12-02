package advisor

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	odriver "github.com/bytebase/omni/driver"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"gopkg.in/yaml.v3"

	"github.com/bytebase/bytebase/backend/common/yamltest"
	"github.com/bytebase/bytebase/backend/component/sheet"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store/model"
)

var (
	// MockMySQLDatabase is the mock MySQL database for test.
	MockMySQLDatabase = &metadatapb.DatabaseSchemaMetadata{
		Name: "test",
		Schemas: []*metadatapb.SchemaMetadata{
			{
				Tables: []*metadatapb.TableMetadata{
					{
						Name: "tech_book",
						Columns: []*metadatapb.ColumnMetadata{
							{
								Name: "id",
								Type: "int",
							},
							{
								Name: "name",
								Type: "varchar(255)",
							},
							{
								Name: "creator",
								Type: "varchar(255)",
							},
						},
						Indexes: []*metadatapb.IndexMetadata{
							{
								Name:        "PRIMARY",
								Expressions: []string{"id", "name"},
								Unique:      true,
								Primary:     true,
							},
							{
								Name:        "old_uk",
								Expressions: []string{"id", "name"},
								Unique:      true,
							},
							{
								Name:        "old_index",
								Expressions: []string{"id", "name"},
							},
						},
					},
					{
						Name: "orders",
						Columns: []*metadatapb.ColumnMetadata{
							{Name: "order_id", Type: "int"},
							{Name: "customer_name", Type: "varchar(255)"},
							{Name: "amount", Type: "decimal(10,2)"},
							{Name: "note", Type: "varchar(255)"},
							// name also exists here (non-indexed) so tests can verify
							// qualified lookups distinguish tech_book.name (indexed) from orders.name.
							{Name: "name", Type: "varchar(255)"},
						},
						Indexes: []*metadatapb.IndexMetadata{
							{
								Name:        "PRIMARY",
								Expressions: []string{"order_id"},
								Unique:      true,
								Primary:     true,
							},
							{
								Name:        "idx_customer",
								Expressions: []string{"customer_name"},
							},
							{
								Name:        "idx_amount",
								Expressions: []string{"amount"},
							},
						},
					},
				},
			},
		},
	}
	// MockPostgreSQLDatabase is the mock PostgreSQL database for test.
	MockPostgreSQLDatabase = &metadatapb.DatabaseSchemaMetadata{
		Name: "test",
		Schemas: []*metadatapb.SchemaMetadata{
			{
				Name: "public",
				Tables: []*metadatapb.TableMetadata{
					{
						Name: "tech_book",
						Columns: []*metadatapb.ColumnMetadata{
							{Name: "id", Type: "integer", Position: 1},
							{Name: "name", Type: "text", Position: 2},
							{Name: "creator", Type: "text", Position: 3},
						},
						Indexes: []*metadatapb.IndexMetadata{
							{Name: "old_pk", Expressions: []string{"id", "name"}, Unique: true, Primary: true},
							{Name: "old_uk", Expressions: []string{"id", "name"}, Unique: true},
							{Name: "old_index", Expressions: []string{"id", "name"}},
						},
					},
				},
			},
			{Name: "bbdataarchive"},
		},
	}
	// MockMSSQLDatabase is the mock MSSQL database for test.
	MockMSSQLDatabase = &metadatapb.DatabaseSchemaMetadata{
		Name: "master",
		Schemas: []*metadatapb.SchemaMetadata{
			{
				Name: "dbo",
				Tables: []*metadatapb.TableMetadata{
					{
						Name: "pokes",
						Columns: []*metadatapb.ColumnMetadata{
							{Name: "c1", Type: "int"},
							{Name: "c2", Type: "int"},
							{Name: "c3", Type: "int"},
						},
						Indexes: []*metadatapb.IndexMetadata{
							{Name: "idx_0", Expressions: []string{"c1", "c2", "c3"}},
						},
					},
				},
			},
		},
	}
	// MockOracleDatabase is the mock Oracle database for test. Oracle's sync
	// stores every object under one anonymous schema.
	MockOracleDatabase = &metadatapb.DatabaseSchemaMetadata{
		Name: "TEST_DB",
		Schemas: []*metadatapb.SchemaMetadata{
			{
				Tables: []*metadatapb.TableMetadata{
					{
						Name: "TECH_BOOK",
						Columns: []*metadatapb.ColumnMetadata{
							{Name: "ID", Type: "NUMBER"},
							{Name: "NAME", Type: "VARCHAR2(255)"},
							{Name: "CREATOR", Type: "VARCHAR2(255)"},
						},
						Indexes: []*metadatapb.IndexMetadata{
							{Name: "TECH_BOOK_PK", Expressions: []string{"ID", "NAME"}, Unique: true, Primary: true},
							{Name: "IDX_TECH_BOOK_NAME", Expressions: []string{"ID", "NAME"}},
						},
					},
				},
			},
		},
	}
)

// testCase is one case of an advisor YAML corpus.
type testCase struct {
	Statement string            `yaml:"statement"`
	Want      []*storepb.Advice `yaml:"want,omitempty"`
}

// RunSQLReviewRuleTest runs rule, a complete rule with its Type, Level and
// Payload set, over test/<lower-case rule type>.yaml through SQLReviewCheck
// against the engine's mock database, or rewrites the corpus when record is set.
func RunSQLReviewRuleTest(t *testing.T, rule *storepb.SQLReviewRule, dbType storepb.Engine, record bool) {
	path := filepath.Join("test", strings.ToLower(rule.Type.String())+".yaml")
	byteValue, err := os.ReadFile(path)
	require.NoError(t, err)
	var tests []testCase
	require.NoError(t, yaml.Unmarshal(byteValue, &tests), rule.Type)

	schemaMetadata, curDB, isCaseSensitive := MockMySQLDatabase, "TEST_DB", false
	switch dbType {
	case storepb.Engine_POSTGRES:
		schemaMetadata, isCaseSensitive = MockPostgreSQLDatabase, true
	case storepb.Engine_MSSQL:
		schemaMetadata, curDB = MockMSSQLDatabase, "master"
	case storepb.Engine_ORACLE:
		// Oracle compares object names as written, and its sync stores them upper-case.
		schemaMetadata, isCaseSensitive = MockOracleDatabase, true
	default:
	}
	testRule, ok := proto.Clone(rule).(*storepb.SQLReviewRule)
	require.True(t, ok)
	if testRule.Engine == storepb.Engine_ENGINE_UNSPECIFIED {
		testRule.Engine = dbType
	}

	sm := sheet.NewManager()
	for i, tc := range tests {
		snapshot := func() *model.DatabaseMetadata {
			metadata, ok := proto.Clone(schemaMetadata).(*metadatapb.DatabaseSchemaMetadata)
			require.True(t, ok)
			return model.NewDatabaseMetadata(metadata, nil, nil, dbType, isCaseSensitive)
		}
		adviceList, err := SQLReviewCheck(t.Context(), sm, tc.Statement, []*storepb.SQLReviewRule{testRule}, Context{
			DBType:                dbType,
			OriginalMetadata:      snapshot(),
			FinalMetadata:         snapshot(),
			CurrentDatabase:       curDB,
			DBSchema:              schemaMetadata,
			IsObjectCaseSensitive: isCaseSensitive,
			EnablePriorBackup:     true,
			NoAppendBuiltin:       true,
			TenantMode:            true,
		})
		require.NoError(t, err)
		// Advice without a position sorts first, the rest by line and content.
		slices.SortFunc(adviceList, func(x, y *storepb.Advice) int {
			xp, yp := x.GetStartPosition(), y.GetStartPosition()
			if xp == nil || yp == nil {
				return cmp.Compare(btoi(xp != nil), btoi(yp != nil))
			}
			return cmp.Or(cmp.Compare(xp.Line, yp.Line), cmp.Compare(x.Content, y.Content))
		})
		if record {
			tests[i].Want = adviceList
		} else {
			require.Equalf(t, tc.Want, adviceList, "rule: %s, statements: %s", rule.Type, tc.Statement)
		}
	}
	if record {
		yamltest.Record(t, path, tests)
	}
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// ProbeCall records how a rule asked the connection to probe.
type ProbeCall struct {
	PreExecutions []string
	Autocommit    bool
	Statement     string
}

// ColumnLookupCall records one catalogue lookup a rule asked for.
type ColumnLookupCall struct {
	Database string
	Table    string
	Column   string
}

// ProbeRecorder is a db.Prober for tests. It records the probes, estimates and
// catalogue lookups a rule asks for, so a rule's statements can be asserted
// without a server, and answers from the fields a test sets.
type ProbeRecorder struct {
	Probes    []ProbeCall
	Estimates []string
	Lookups   []ColumnLookupCall

	// ProbeFunc, when set, answers each probe instead of ProbeErr and Result.
	ProbeFunc func(opts odriver.ProbeOptions, statement string) (*odriver.Result, error)
	// ProbeErr makes every probe fail, as a refused statement does.
	ProbeErr error
	// Result is what a probe answers. Nil means no rows.
	Result *odriver.Result
	// Rows is the row count an estimate answers.
	Rows int64
	// EstimateErr makes every estimate fail.
	EstimateErr error
	// Extras is what a catalogue lookup answers, by "database.table.column".
	Extras map[string]string
	// LookupErr makes every catalogue lookup fail.
	LookupErr error
}

// Probe runs the probe and records it.
func (r *ProbeRecorder) Probe(_ context.Context, statement string, opts odriver.ProbeOptions) (*odriver.Result, error) {
	r.Probes = append(r.Probes, ProbeCall{PreExecutions: opts.PreExecutions, Autocommit: opts.Autocommit, Statement: statement})
	if r.ProbeFunc != nil {
		return r.ProbeFunc(opts, statement)
	}
	if r.ProbeErr != nil {
		return nil, r.ProbeErr
	}
	if r.Result == nil {
		return &odriver.Result{}, nil
	}
	return r.Result, nil
}

// CountAffectedRows records the statement and answers Rows.
func (r *ProbeRecorder) CountAffectedRows(_ context.Context, statement string) (int64, error) {
	r.Estimates = append(r.Estimates, statement)
	if r.EstimateErr != nil {
		return 0, r.EstimateErr
	}
	return r.Rows, nil
}

// ColumnExtra records the lookup and answers Extras.
func (r *ProbeRecorder) ColumnExtra(_ context.Context, database, table, column string) (string, error) {
	r.Lookups = append(r.Lookups, ColumnLookupCall{Database: database, Table: table, Column: column})
	if r.LookupErr != nil {
		return "", r.LookupErr
	}
	return r.Extras[database+"."+table+"."+column], nil
}

// TextRows is a probe's answer of one text cell per row, as a plan or a scalar
// comes back.
func TextRows(cells ...string) *odriver.Result {
	result := &odriver.Result{}
	for _, cell := range cells {
		result.Rows = append(result.Rows, []odriver.Value{{Kind: odriver.String, String: cell}})
	}
	return result
}

// ProbeOnly is the seam with neither capability: a connection that can run a
// statement but cannot answer what a driver must answer itself.
type ProbeOnly struct {
	Recorder *ProbeRecorder
}

// Probe runs the probe and records it.
func (p ProbeOnly) Probe(ctx context.Context, statement string, opts odriver.ProbeOptions) (*odriver.Result, error) {
	return p.Recorder.Probe(ctx, statement, opts)
}
