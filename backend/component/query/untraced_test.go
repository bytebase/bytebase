package query

import (
	"context"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/testing/protocmp"

	omnianalysis "github.com/bytebase/omni/analysis"
	odriver "github.com/bytebase/omni/driver"
	metadatapb "github.com/bytebase/omni/metadata"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/parser"
	"github.com/bytebase/bytebase/backend/store"
)

func TestCanMask(t *testing.T) {
	t.Parallel()
	prod := "prod"
	database := &store.DatabaseMessage{EffectiveEnvironmentID: &prod, ProjectID: "proj-1", InstanceID: "inst-1", DatabaseName: "app"}
	full := &storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{}}}
	keepsAll := &storepb.Algorithm{Mask: &storepb.Algorithm_InnerOuterMask_{InnerOuterMask: &storepb.Algorithm_InnerOuterMask{Type: storepb.Algorithm_InnerOuterMask_OUTER, Substitution: "*"}}}
	for _, tc := range []struct {
		name         string
		condition    string
		algorithm    *storepb.Algorithm
		semanticType string
		tags         store.CatalogTags
		want         bool
	}{
		{name: "every column", condition: "", algorithm: full, want: true},
		{name: "a column of the database", condition: `resource.database_name == "app" && resource.column_name == "ssn"`, algorithm: full, want: true},
		{name: "a column of any database", condition: `resource.column_name == "ssn"`, algorithm: full, want: true},
		{name: "another database", condition: `resource.database_name == "other" && resource.column_name == "ssn"`, algorithm: full},
		{name: "another environment", condition: `resource.environment_id == "dev"`, algorithm: full},
		{name: "tagged columns, none tagged", condition: `resource.semantic_type != ""`, algorithm: full},
		{name: "untagged columns", condition: `resource.semantic_type == ""`, algorithm: full, want: true},
		{name: "classified columns, none classified", condition: `resource.classification_level >= 3`, algorithm: full},
		{name: "classified columns", condition: `resource.classification_level >= 3`, algorithm: full, tags: store.CatalogTags{Classification: true}, want: true},
		{name: "classified columns of another environment", condition: `resource.environment_id == "dev" && resource.classification_level >= 3`, algorithm: full, tags: store.CatalogTags{Classification: true}},
		{name: "a semantic type masks without a rule", condition: `false`, algorithm: full, tags: store.CatalogTags{SemanticType: true}, want: true},
		{name: "an algorithm that keeps the value", condition: "", algorithm: keepsAll},
		{name: "a legacy semantic type rule", condition: "", semanticType: "bb.default", want: true},
		{name: "a legacy rule of an unknown semantic type", condition: "", semanticType: "gone"},
		{name: "a rule that cannot be read", condition: `resource.`, algorithm: full, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			policy := &storepb.MaskingRulePolicy{Rules: []*storepb.MaskingRulePolicy_MaskingRule{{
				Id: "r", Condition: &expr.Expr{Expression: tc.condition}, Algorithm: tc.algorithm, SemanticType: tc.semanticType, //nolint:staticcheck // backward compatibility for legacy semantic_type rules
			}}}
			require.Equal(t, tc.want, newTestQueryMasker("prod", policy, nil, nil).eval.canMask(database, tc.tags))
		})
	}
}

func TestCanMaskTable(t *testing.T) {
	t.Parallel()
	prod := "prod"
	target := maskTarget{
		db:     &store.DatabaseMessage{EffectiveEnvironmentID: &prod, ProjectID: "proj-1", InstanceID: "inst-1", DatabaseName: "app"},
		schema: "dbo", table: "products", classificationID: "c",
	}
	classification := &storepb.DataClassificationSetting{Configs: []*storepb.DataClassificationSetting_DataClassificationConfig{{
		Id: "c", Classification: map[string]*storepb.DataClassificationSetting_DataClassificationConfig_DataClassification{
			"low": {Id: "low", Level: new(int32(1))}, "high": {Id: "high", Level: new(int32(3))},
		},
	}}}
	for _, tc := range []struct {
		name, condition string
		tagged          *storepb.ColumnCatalog
		want            bool
	}{
		{name: "another table", condition: `resource.table_name == "users" && resource.column_name == "ssn"`},
		{name: "another schema", condition: `resource.schema_name == "hr"`},
		{name: "another environment", condition: `resource.environment_id == "dev" && resource.column_name == "ssn"`},
		{name: "the table", condition: `resource.table_name == "products"`, want: true},
		{name: "a column of the table", condition: `resource.table_name == "products" && resource.column_name == "ssn"`, want: true},
		// The table may have a column of the name that the sync has not seen.
		{name: "a column of any table", condition: `resource.column_name == "ssn"`, want: true},
		{name: "an unclassified table", condition: `resource.classification_level >= 2`},
		{name: "a lower classification", condition: `resource.classification_level >= 2`, tagged: &storepb.ColumnCatalog{Name: "title", Classification: "low"}},
		{name: "a classified column", condition: `resource.classification_level >= 2`, tagged: &storepb.ColumnCatalog{Name: "title", Classification: "high"}, want: true},
		{name: "a classified column and a rule for another", condition: `resource.classification_level >= 2 && resource.column_name == "ssn"`, tagged: &storepb.ColumnCatalog{Name: "title", Classification: "high"}},
		{name: "no semantic type", condition: `resource.semantic_type == "email"`},
		{name: "another semantic type", condition: `resource.semantic_type == "email"`, tagged: &storepb.ColumnCatalog{Name: "title", SemanticType: "phone"}},
		{name: "the semantic type", condition: `resource.semantic_type == "email"`, tagged: &storepb.ColumnCatalog{Name: "title", SemanticType: "email"}, want: true},
		{name: "a semantic type that masks without a rule", condition: `false`, tagged: &storepb.ColumnCatalog{Name: "title", SemanticType: "bb.default"}, want: true},
		{name: "untagged columns beside a tagged one", condition: `resource.semantic_type == ""`, tagged: &storepb.ColumnCatalog{Name: "title", SemanticType: "email"}, want: true},
		{name: "a rule that cannot be read", condition: `resource.`, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			policy := &storepb.MaskingRulePolicy{Rules: []*storepb.MaskingRulePolicy_MaskingRule{{
				Id: "r", Condition: &expr.Expr{Expression: tc.condition}, Algorithm: &storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{}}},
			}}}
			var tagged []*storepb.ColumnCatalog
			if tc.tagged != nil {
				tagged = append(tagged, tc.tagged)
			}
			require.Equal(t, tc.want, newTestQueryMasker("prod", policy, classification, nil).eval.canMaskTable(target, tagged))
		})
	}
}

// fakeRunDriver returns its results whatever it is asked to run.
type fakeRunDriver struct {
	db.Driver
	results    []*v1pb.QueryResult
	err        error
	called     bool
	gotContext db.QueryContext
}

func (d *fakeRunDriver) QueryConn(_ context.Context, _ string, queryContext db.QueryContext) ([]*v1pb.QueryResult, error) {
	d.called, d.gotContext = true, queryContext
	return d.results, d.err
}

func resultOf(columns []string, values ...string) *v1pb.QueryResult {
	row := &v1pb.QueryRow{}
	for _, value := range values {
		row.Values = append(row.Values, &v1pb.RowValue{Kind: &v1pb.RowValue_StringValue{StringValue: value}})
	}
	return &v1pb.QueryResult{ColumnNames: columns, Rows: []*v1pb.QueryRow{row}}
}

func valuesOf(result *v1pb.QueryResult) []string {
	var values []string
	for _, row := range result.Rows {
		for _, value := range row.Values {
			values = append(values, value.GetStringValue())
		}
	}
	return values
}

// untracedFixture runs statements of an engine that resolves access apart from
// lineage, on an instance whose column app.dbo.users.ssn is masked.
type untracedFixture struct {
	accesses []StatementAccess
	spans    []*omnianalysis.ResolvedSpan
	spanErr  error
	// spanCalls counts the times the spans were asked for.
	spanCalls int
	unmasked  bool
	unlicensed,
	jit bool
	// exempt exempts the user from masking in every database.
	exempt bool
	driver fakeRunDriver
	qm     *queryMasker
}

func (f *untracedFixture) masker() *queryMasker {
	if f.qm == nil {
		policy := &storepb.MaskingRulePolicy{Rules: []*storepb.MaskingRulePolicy_MaskingRule{{
			Id: "r-ssn", Condition: &expr.Expr{Expression: `resource.column_name == "ssn"`},
			Algorithm: &storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{Substitution: "BY-RULE"}}},
		}}}
		f.qm = newTestQueryMaskerIn(storepb.Engine_MSSQL, "app", "dbo", "users", "prod", policy, nil, []*storepb.ColumnCatalog{{Name: "id"}, {Name: "ssn"}})
		f.qm.masksInstance = new(!f.unmasked)
		if f.exempt {
			f.qm.projects["proj-1"].exemptions = []*storepb.MaskingExemptionPolicy_Exemption{{}}
		}
	}
	return f.qm
}

func (f *untracedFixture) execution() execution {
	return execution{
		accesses: func(context.Context, bool) ([]StatementAccess, error) { return f.accesses, nil },
		spans: func(context.Context, bool) ([]*omnianalysis.ResolvedSpan, error) {
			f.spanCalls++
			return f.spans, f.spanErr
		},
	}
}

func (f *untracedFixture) request(driver db.Driver) *request {
	r := (Env{}).newRequest(nil, instanceOn(storepb.Engine_MSSQL), &store.DatabaseMessage{InstanceID: "inst-1", DatabaseName: "app"}, driver, db.QueryContext{SkipMasking: f.jit}, nil)
	r.syncDBs = func(context.Context, map[string]bool) error { return nil }
	r.maskerLoaded = true
	if !f.unlicensed {
		r.masker = f.masker()
	}
	return r
}

func (f *untracedFixture) run(ctx context.Context) ([]*v1pb.QueryResult, error) {
	results, _, err := f.request(&f.driver).execute(ctx, f.execution(), "script")
	return results, err
}

func (f *untracedFixture) export(ctx context.Context, results ...*v1pb.QueryResult) (*capturingSink, error) {
	driver := &streamQueryDriver{streamFn: func(_ context.Context, statement string, _ db.QueryContext, stream odriver.ResultStream) error {
		for i, result := range results {
			header := odriver.ResultHeader{StatementIndex: i, Statement: statement}
			if i >= len(f.accesses) {
				header.StatementIndex = odriver.ExtraResultStatement
			}
			for _, name := range result.ColumnNames {
				header.Columns = append(header.Columns, odriver.Column{Name: name})
			}
			if err := stream.OnResultStart(header); err != nil {
				return err
			}
			end := odriver.ResultEnd{}
			if result.Error != "" {
				end.Err = errors.New(result.Error)
			}
			for _, row := range result.Rows {
				var values []odriver.Value
				for _, value := range row.Values {
					values = append(values, odriver.Value{Kind: odriver.String, String: value.GetStringValue()})
				}
				if err := stream.OnRows([][]odriver.Value{values}); err != nil {
					return err
				}
			}
			if err := stream.OnResultEnd(end); err != nil {
				return err
			}
		}
		return f.driver.err
	}}
	sink := &capturingSink{}
	_, err := f.request(driver).stream(ctx, f.execution(), "script", sink)
	return sink, err
}

func exportedValues(statement *capturedStatement) []string {
	var values []string
	for _, row := range statement.rows {
		for _, value := range row {
			values = append(values, value.GetStringValue())
		}
	}
	return values
}

var (
	opaqueView   = omnianalysis.ColumnResource{Database: "app", Schema: "dbo", Table: "opaque"}
	opaqueAccess = StatementAccess{StatementAccess: omnianalysis.StatementAccess{
		Type: omnianalysis.Select, Tables: omnianalysis.ColumnSet{opaqueView: true}, Unexpanded: omnianalysis.ColumnSet{opaqueView: true},
	}}
	filteredOpaqueAccess = StatementAccess{StatementAccess: omnianalysis.StatementAccess{
		Type: omnianalysis.Select, Tables: omnianalysis.ColumnSet{opaqueView: true}, Unexpanded: omnianalysis.ColumnSet{opaqueView: true}, HasConditions: true,
	}}
	usersAccess = StatementAccess{StatementAccess: omnianalysis.StatementAccess{
		Type: omnianalysis.Select, Tables: omnianalysis.ColumnSet{{Database: "app", Schema: "dbo", Table: "users"}: true}, HasConditions: true,
	}}
	errOpaque = errors.New("cannot read the definition of dbo.opaque")
)

func usersSpan() *omnianalysis.ResolvedSpan {
	column := func(name string) omnianalysis.ColumnSet {
		return omnianalysis.ColumnSet{{Database: "app", Schema: "dbo", Table: "users", Column: name}: true}
	}
	return &omnianalysis.ResolvedSpan{
		Type: omnianalysis.Select, SourceColumns: usersAccess.Tables, PredicateColumns: column("id"),
		Results: []omnianalysis.QuerySpanResult{
			{Name: "id", IsPlainField: true, SourceColumns: column("id")},
			{Name: "ssn", IsPlainField: true, SourceColumns: column("ssn")},
		},
	}
}

// missingSpan is the span of a statement that names an object the synced
// schema does not have, in a database no sync can be asked of.
func missingSpan() *omnianalysis.ResolvedSpan {
	return &omnianalysis.ResolvedSpan{Type: omnianalysis.Select, NotFoundError: &omnianalysis.ResourceNotFoundError{Table: new("opaque")}}
}

const masked = "******"

func TestUntracedStatementIsMaskedInFull(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		fixture untracedFixture
	}{
		{"no span", untracedFixture{accesses: []StatementAccess{opaqueAccess}, spanErr: errOpaque}},
		{"an object the sync did not find", untracedFixture{accesses: []StatementAccess{opaqueAccess}, spans: []*omnianalysis.ResolvedSpan{missingSpan()}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			f := tc.fixture
			f.driver.results = []*v1pb.QueryResult{resultOf([]string{"id", "ssn"}, "1", "111-11-1111")}
			results, err := f.run(ctx)
			require.NoError(t, err)
			require.True(t, f.driver.gotContext.MaskingEnabled)
			require.Len(t, results, 1)
			require.Equal(t, []string{masked, masked}, valuesOf(results[0]))
			require.Len(t, results[0].Masked, 2)
			require.Equal(t, "Full mask", results[0].Masked[0].Algorithm)

			f = tc.fixture
			sink, err := f.export(ctx, resultOf([]string{"id", "ssn"}, "1", "111-11-1111"))
			require.NoError(t, err)
			require.Equal(t, []string{masked, masked}, exportedValues(sink.statements[0]))
		})
	}
}

func TestUntracedStatementHidesItsErrorAndMessages(t *testing.T) {
	t.Parallel()
	const want = "Query execution failed. Error details are hidden because Bytebase cannot trace the columns of app.dbo.opaque, which may be masked."
	f := untracedFixture{accesses: []StatementAccess{opaqueAccess}, spans: []*omnianalysis.ResolvedSpan{missingSpan()}}
	f.driver.results = []*v1pb.QueryResult{{
		Error: `cannot convert "111-11-1111"`, Messages: []*v1pb.QueryResult_Message{{Content: "111-11-1111"}},
		DetailedError: &v1pb.QueryResult_SyntaxError_{SyntaxError: &v1pb.QueryResult_SyntaxError{}},
	}}
	results, err := f.run(context.Background())
	require.NoError(t, err)
	require.Equal(t, want, results[0].Error)
	require.Nil(t, results[0].DetailedError)
	require.Empty(t, results[0].Messages)

	f = untracedFixture{accesses: []StatementAccess{opaqueAccess}, spanErr: errOpaque}
	_, err = f.export(context.Background(), &v1pb.QueryResult{Error: `cannot convert "111-11-1111"`})
	require.EqualError(t, err, "failed to exec the SQL with error: "+want)
}

// SQL Server fails a batch of several statements as a whole, and its error may
// quote a value any of them read.
func TestFailedBatchHidesItsError(t *testing.T) {
	t.Parallel()
	const quoted = `Conversion failed when converting the varchar value '111-11-1111' to data type int.`
	one := StatementAccess{StatementAccess: omnianalysis.StatementAccess{Type: omnianalysis.Select, Tables: omnianalysis.ColumnSet{}}}
	oneSpan := &omnianalysis.ResolvedSpan{Type: omnianalysis.Select, Results: []omnianalysis.QuerySpanResult{{Name: "one"}}}
	untraced := newTestQueryMasker("prod", nil, nil, nil).untracedErrorMessage([]StatementAccess{opaqueAccess})
	for _, tc := range []struct {
		name    string
		fixture untracedFixture
		err     error
		want    string
	}{
		{"untraced", untracedFixture{accesses: []StatementAccess{one, opaqueAccess}, spans: []*omnianalysis.ResolvedSpan{oneSpan}, spanErr: errOpaque}, nil, untraced},
		{"an object the sync did not find", untracedFixture{accesses: []StatementAccess{one, opaqueAccess}, spans: []*omnianalysis.ResolvedSpan{oneSpan, missingSpan()}}, nil, untraced},
		{"a masked column", untracedFixture{accesses: []StatementAccess{one, usersAccess}, spans: []*omnianalysis.ResolvedSpan{oneSpan, usersSpan()}}, nil, maskedQueryErrorMessage},
		{"no masked column", untracedFixture{accesses: []StatementAccess{one, one}, spans: []*omnianalysis.ResolvedSpan{oneSpan, oneSpan}}, nil, quoted},
		{"nothing masked on the instance", untracedFixture{accesses: []StatementAccess{one, opaqueAccess}, spans: []*omnianalysis.ResolvedSpan{oneSpan}, spanErr: errOpaque, unmasked: true}, nil, quoted},
		{"unmasked access", untracedFixture{accesses: []StatementAccess{one, opaqueAccess}, spanErr: errOpaque, jit: true}, nil, quoted},
		{"an exemption", untracedFixture{accesses: []StatementAccess{one, opaqueAccess}, spans: []*omnianalysis.ResolvedSpan{oneSpan}, spanErr: errOpaque, exempt: true}, nil, quoted},
		{"a timeout", untracedFixture{accesses: []StatementAccess{one, opaqueAccess}, spans: []*omnianalysis.ResolvedSpan{oneSpan}, spanErr: errOpaque}, &queryTimeoutError{}, (&queryTimeoutError{}).Error()},
		// One statement reports its failure in its result, so this one kept the
		// script from running.
		{"a single statement", untracedFixture{accesses: []StatementAccess{opaqueAccess}, spanErr: errOpaque}, errors.New("login failed"), "login failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := tc.fixture
			f.driver.err = tc.err
			if f.driver.err == nil {
				f.driver.err = errors.New(quoted)
			}
			_, err := f.run(context.Background())
			require.EqualError(t, err, tc.want)
			_, err = f.export(context.Background())
			require.EqualError(t, err, tc.want)
		})
	}
}

// Under SET STATISTICS XML a statement's result is its rows, and the plan is an
// extra result.
func TestUntracedRowsBesideAPlanAreMasked(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	statistics := opaqueAccess
	statistics.ExplainAnalyze = true
	results := func() []*v1pb.QueryResult {
		return []*v1pb.QueryResult{resultOf([]string{"id", "ssn"}, "1", "111-11-1111"), resultOf([]string{"Showplan"}, "<ShowPlanXML/>")}
	}
	f := untracedFixture{accesses: []StatementAccess{statistics}, spanErr: errOpaque}
	f.driver.results = results()
	got, err := f.run(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{masked, masked}, valuesOf(got[0]))
	require.Equal(t, []string{masked}, valuesOf(got[1]))
	f.qm = nil
	sink, err := f.export(ctx, results()...)
	require.NoError(t, err)
	require.Equal(t, []string{masked, masked}, exportedValues(sink.statements[0]))
	require.Equal(t, []string{masked}, exportedValues(sink.statements[1]))
}

func TestUntracedStatementWithConditionsIsRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const want = "Bytebase cannot trace the columns of app.dbo.opaque, so it cannot check whether the conditions use masked data. "

	f := untracedFixture{accesses: []StatementAccess{filteredOpaqueAccess}, spanErr: errOpaque}
	results, err := f.run(ctx)
	require.NoError(t, err)
	require.Contains(t, results[0].Error, want)
	detail := &v1pb.QueryResult_MaskingRefusal{
		Reason: v1pb.QueryResult_MaskingRefusal_UNTRACED_COLUMNS, Objects: []string{"app.dbo.opaque"}, Databases: []string{"instances/inst-1/databases/app"},
	}
	require.Empty(t, cmp.Diff(detail, results[0].GetMaskingRefusal(), protocmp.Transform()))
	require.False(t, f.driver.called, "it is refused before it runs")
	_, err = f.export(ctx)
	require.ErrorContains(t, err, want)

	// Only a sync after the run settles that an object is missing.
	f = untracedFixture{accesses: []StatementAccess{filteredOpaqueAccess}, spans: []*omnianalysis.ResolvedSpan{missingSpan()}}
	f.driver.results = []*v1pb.QueryResult{resultOf([]string{"ssn"}, "111-11-1111")}
	results, err = f.run(ctx)
	require.NoError(t, err)
	require.Contains(t, results[0].Error, want)
	require.Empty(t, cmp.Diff(detail, results[0].GetMaskingRefusal(), protocmp.Transform()))
	require.Empty(t, results[0].Rows)
	sink, err := f.export(ctx, resultOf([]string{"ssn"}, "111-11-1111"))
	require.ErrorContains(t, err, want)
	require.Empty(t, sink.statements)
}

func TestUntracedStatementIsReturnedWhereNothingIsMasked(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, spans := range map[string][]*omnianalysis.ResolvedSpan{"no span": nil, "missing object": {missingSpan()}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := untracedFixture{accesses: []StatementAccess{filteredOpaqueAccess}, spans: spans, unmasked: true}
			if spans == nil {
				f.spanErr = errOpaque
			}
			f.driver.results = []*v1pb.QueryResult{resultOf([]string{"ssn"}, "111-11-1111")}
			results, err := f.run(ctx)
			require.NoError(t, err)
			require.Equal(t, []string{"111-11-1111"}, valuesOf(results[0]))
			require.Empty(t, results[0].Masked)
			sink, err := f.export(ctx, resultOf([]string{"ssn"}, "111-11-1111"))
			require.NoError(t, err)
			require.Equal(t, []string{"111-11-1111"}, exportedValues(sink.statements[0]))
		})
	}

	// What another server masks is not known here.
	remote := StatementAccess{StatementAccess: omnianalysis.StatementAccess{
		Type: omnianalysis.Select, Tables: omnianalysis.ColumnSet{opaqueView: true},
		TablesBehindViews: omnianalysis.ColumnSet{{Server: "srv", Database: "db", Schema: "dbo", Table: "t"}: true},
	}}
	f := untracedFixture{accesses: []StatementAccess{remote}, spanErr: errOpaque, unmasked: true}
	f.driver.results = []*v1pb.QueryResult{resultOf([]string{"ssn"}, "111-11-1111")}
	results, err := f.run(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{masked}, valuesOf(results[0]))
}

// An exemption that covers the whole of each database a statement reads holds
// whichever of their columns its result comes from.
func TestUntracedStatementUnderAnExemption(t *testing.T) {
	t.Parallel()
	const app = `resource.instance_id == "inst-1" && resource.database_name == "app"`
	reading := func(objects ...omnianalysis.ColumnResource) StatementAccess {
		access := filteredOpaqueAccess
		access.TablesBehindViews = make(omnianalysis.ColumnSet)
		for _, object := range objects {
			access.TablesBehindViews[object] = true
		}
		return access
	}
	table := func(database string) omnianalysis.ColumnResource {
		return omnianalysis.ColumnResource{Database: database, Schema: "dbo", Table: "t"}
	}
	inCRM := StatementAccess{StatementAccess: omnianalysis.StatementAccess{
		Type: omnianalysis.Select, Tables: omnianalysis.ColumnSet{table("crm"): true}, Unexpanded: omnianalysis.ColumnSet{table("crm"): true},
	}}
	call := StatementAccess{StatementAccess: omnianalysis.StatementAccess{Type: omnianalysis.QueryTypeUnknown}}
	callInCRM := call
	callInCRM.Database = "crm"
	for _, tc := range []struct {
		name       string
		exemptions []string
		accesses   []StatementAccess
		ran        []StatementAccess
		exempt     bool
	}{
		{"no exemption", nil, []StatementAccess{filteredOpaqueAccess}, nil, false},
		{"every database", []string{""}, []StatementAccess{filteredOpaqueAccess}, nil, true},
		{"the instance", []string{`resource.instance_id == "inst-1"`}, []StatementAccess{filteredOpaqueAccess}, nil, true},
		{"the database", []string{app}, []StatementAccess{filteredOpaqueAccess}, nil, true},
		{"another database", []string{`resource.database_name == "crm"`}, []StatementAccess{filteredOpaqueAccess}, nil, false},
		{"one table", []string{app + ` && resource.table_name == "opaque"`}, []StatementAccess{filteredOpaqueAccess}, nil, false},
		{"one kind of data", []string{`resource.semantic_type == "bb.email"`}, []StatementAccess{filteredOpaqueAccess}, nil, false},
		{"one that ended", []string{app + ` && request.time < timestamp("2020-01-01T00:00:00Z")`}, []StatementAccess{filteredOpaqueAccess}, nil, false},
		{"one that cannot be read", []string{"resource."}, []StatementAccess{filteredOpaqueAccess}, nil, false},
		{"two databases, one exempt", []string{app}, []StatementAccess{reading(table("app"), table("crm"))}, nil, false},
		{"two databases, both exempt", []string{app, `resource.database_name == "crm"`}, []StatementAccess{reading(table("app"), table("crm"))}, nil, true},
		{"another database than the session's", []string{`resource.database_name == "crm"`}, []StatementAccess{inCRM}, nil, true},
		{"another database than the session's, and a variable", []string{`resource.database_name == "crm"`}, []StatementAccess{inCRM, call}, nil, false},
		{"a database Bytebase does not manage", []string{""}, []StatementAccess{reading(table("elsewhere"))}, nil, false},
		{"another server", []string{""}, []StatementAccess{reading(omnianalysis.ColumnResource{Server: "srv", Database: "app"})}, nil, false},
		{"another instance", []string{""}, []StatementAccess{reading(omnianalysis.ColumnResource{Instance: "inst-2", Database: "app"})}, nil, false},
		{"a statement that names nothing", []string{app}, []StatementAccess{call}, nil, true},
		{"a statement that names nothing, after USE", []string{app}, []StatementAccess{callInCRM}, nil, false},
		{"another statement of the batch", []string{app}, []StatementAccess{reading(table("crm")), filteredOpaqueAccess}, nil, false},
		{"an earlier statement of the script", []string{app}, []StatementAccess{filteredOpaqueAccess}, []StatementAccess{reading(table("crm"))}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			fixture := func() *untracedFixture {
				f := &untracedFixture{accesses: tc.accesses, spanErr: errOpaque}
				qm := f.masker()
				qm.ran = tc.ran
				qm.dbs["crm"] = &dbMaskScope{db: &store.DatabaseMessage{ProjectID: "proj-1", InstanceID: "inst-1", DatabaseName: "crm"}}
				qm.dbs["elsewhere"] = &dbMaskScope{}
				for _, expression := range tc.exemptions {
					qm.projects["proj-1"].exemptions = append(qm.projects["proj-1"].exemptions, &storepb.MaskingExemptionPolicy_Exemption{Condition: &expr.Expr{Expression: expression}})
				}
				return f
			}
			result := func() *v1pb.QueryResult { return resultOf([]string{"ssn"}, "111-11-1111") }

			f := fixture()
			for range tc.accesses {
				f.driver.results = append(f.driver.results, result())
			}
			results, err := f.run(ctx)
			require.NoError(t, err)
			sink, exportErr := fixture().export(ctx, result())
			if tc.exempt {
				require.Equal(t, []string{"111-11-1111"}, valuesOf(results[0]))
				require.Empty(t, results[0].Masked)
				require.True(t, f.driver.gotContext.MaskingEnabled, "the driver withholds what a procedure returns")
				require.NoError(t, exportErr)
				require.Equal(t, []string{"111-11-1111"}, exportedValues(sink.statements[0]))
				return
			}
			if tc.accesses[0].HasConditions {
				require.Contains(t, results[0].Error, "Bytebase cannot trace the columns")
				require.ErrorContains(t, exportErr, "Bytebase cannot trace the columns")
				return
			}
			require.Equal(t, []string{masked}, valuesOf(results[0]))
			require.NoError(t, exportErr)
			require.Equal(t, []string{masked}, exportedValues(sink.statements[0]))
		})
	}
}

// A statement that reads only tables without masked columns is returned as it
// is, though its columns are not traced and the instance has masked ones.
func TestUntracedStatementOverTablesWithoutMaskedColumns(t *testing.T) {
	t.Parallel()
	table := func(name string) omnianalysis.ColumnResource {
		return omnianalysis.ColumnResource{Database: "app", Schema: "dbo", Table: name}
	}
	reading := func(behind ...omnianalysis.ColumnResource) StatementAccess {
		access := StatementAccess{StatementAccess: omnianalysis.StatementAccess{
			Type: omnianalysis.Select, Tables: omnianalysis.ColumnSet{opaqueView: true}, TablesBehindViews: omnianalysis.ColumnSet{}, HasConditions: true, ReadsKnown: true,
		}}
		for _, object := range behind {
			access.TablesBehindViews[object] = true
		}
		return access
	}
	products := reading(table("products"))
	changed := func(change func(access *StatementAccess)) StatementAccess {
		access := reading(table("products"))
		change(&access)
		return access
	}
	for _, tc := range []struct {
		name     string
		accesses []StatementAccess
		ran      []StatementAccess
		untraced bool
		exempt   string
		want     bool
	}{
		{name: "its table has none", accesses: []StatementAccess{products}, want: true},
		{name: "its table has one", accesses: []StatementAccess{reading(table("users"))}},
		{name: "one of its tables has one", accesses: []StatementAccess{reading(table("products"), table("users"))}},
		{name: "one of its tables has one, which an exemption covers", accesses: []StatementAccess{reading(table("products"), omnianalysis.ColumnResource{Database: "crm", Schema: "dbo", Table: "users"})}, exempt: `resource.database_name == "crm"`, want: true},
		{name: "one of its tables is in a database Bytebase does not manage", accesses: []StatementAccess{reading(table("products"), omnianalysis.ColumnResource{Database: "elsewhere", Schema: "dbo", Table: "t"})}},
		{name: "one of its tables is not synced", accesses: []StatementAccess{reading(table("created"))}},
		{name: "its table has none, in another case", accesses: []StatementAccess{reading(omnianalysis.ColumnResource{Database: "app", Schema: "DBO", Table: "PRODUCTS"})}, want: true},
		{name: "its table has one, in another case", accesses: []StatementAccess{reading(omnianalysis.ColumnResource{Database: "app", Schema: "DBO", Table: "USERS"})}},
		{name: "one of its tables is a backup", accesses: []StatementAccess{reading(omnianalysis.ColumnResource{Database: "bbdataarchive", Schema: "dbo", Table: "products"})}},
		{name: "one of its tables is on another server", accesses: []StatementAccess{reading(omnianalysis.ColumnResource{Server: "srv", Database: "app", Schema: "dbo", Table: "products"})}},
		{name: "one of its tables is on another instance", accesses: []StatementAccess{reading(omnianalysis.ColumnResource{Instance: "inst-2", Database: "app", Schema: "dbo", Table: "products"})}},
		{name: "it may read more than its tables, as through a function", accesses: []StatementAccess{changed(func(access *StatementAccess) { access.ReadsKnown = false })}},
		{name: "it names no table", accesses: []StatementAccess{changed(func(access *StatementAccess) { access.Tables, access.TablesBehindViews = nil, nil })}},
		{name: "beside a statement of the batch that reads a masked column", accesses: []StatementAccess{products, changed(func(access *StatementAccess) { access.Tables = usersAccess.Tables })}},
		{name: "beside a statement of the batch that names nothing", accesses: []StatementAccess{products, {StatementAccess: omnianalysis.StatementAccess{Type: omnianalysis.QueryTypeUnknown}}}},
		{name: "after a statement like it", accesses: []StatementAccess{products}, ran: []StatementAccess{products}, want: true},
		{name: "after one that read a masked column", accesses: []StatementAccess{products}, ran: []StatementAccess{usersAccess}},
		{name: "after one that is untraced", accesses: []StatementAccess{products}, untraced: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			fixture := func() *untracedFixture {
				f := &untracedFixture{accesses: tc.accesses, spanErr: errOpaque}
				full := &storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{}}}
				f.qm = newTestQueryMaskerIn(storepb.Engine_MSSQL, "app", "dbo", "users", "prod", &storepb.MaskingRulePolicy{Rules: []*storepb.MaskingRulePolicy_MaskingRule{{
					Id: "r", Condition: &expr.Expr{Expression: `resource.table_name == "users" && resource.column_name == "ssn"`}, Algorithm: full,
				}}}, nil, nil)
				schemaOf := func(database string) *dbMaskScope {
					return &dbMaskScope{
						db: &store.DatabaseMessage{ProjectID: "proj-1", InstanceID: "inst-1", DatabaseName: database},
						schema: store.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{Name: database, Schemas: []*metadatapb.SchemaMetadata{{
							Name:   "dbo",
							Tables: []*metadatapb.TableMetadata{{Name: "users"}, {Name: "products"}},
							Views:  []*metadatapb.ViewMetadata{{Name: "opaque"}},
						}}}, nil, nil, storepb.Engine_MSSQL, false),
					}
				}
				f.qm.masksInstance = new(true)
				f.qm.dbs = map[string]*dbMaskScope{"app": schemaOf("app"), "crm": schemaOf("crm"), "bbdataarchive": schemaOf("bbdataarchive"), "elsewhere": {}}
				f.qm.ran, f.qm.untraced = tc.ran, tc.untraced
				if tc.exempt != "" {
					f.qm.projects["proj-1"].exemptions = []*storepb.MaskingExemptionPolicy_Exemption{{Condition: &expr.Expr{Expression: tc.exempt}}}
				}
				return f
			}
			result := func() *v1pb.QueryResult { return resultOf([]string{"title"}, "lamp") }

			f := fixture()
			for range tc.accesses {
				f.driver.results = append(f.driver.results, result())
			}
			results, err := f.run(ctx)
			require.NoError(t, err)
			sink, exportErr := fixture().export(ctx, result())
			if !tc.want {
				require.Contains(t, results[0].Error, "Bytebase cannot trace the columns")
				require.False(t, f.driver.called)
				require.ErrorContains(t, exportErr, "Bytebase cannot trace the columns")
				return
			}
			require.Equal(t, []string{"lamp"}, valuesOf(results[0]))
			require.Empty(t, results[0].Masked)
			require.True(t, f.driver.gotContext.MaskingEnabled, "the driver withholds what a procedure returns")
			require.NoError(t, exportErr)
			require.Equal(t, []string{"lamp"}, exportedValues(sink.statements[0]))
		})
	}
}

// TestReadsMaskableOnEngines judges what the engines' own analysis says of
// queries whose columns it does not trace.
func TestReadsMaskableOnEngines(t *testing.T) {
	t.Parallel()
	upper := strings.ToUpper
	same := func(name string) string { return name }
	for _, tc := range []struct {
		engine    storepb.Engine
		schema    string
		name      func(string) string
		statement string
		want      bool
	}{
		{storepb.Engine_MSSQL, "dbo", same, "SELECT * FROM v_products WHERE id = 7", false},
		{storepb.Engine_MSSQL, "dbo", same, "SELECT * FROM V_PRODUCTS WHERE id = 7", false},
		{storepb.Engine_MSSQL, "dbo", same, "SELECT * FROM v_users", true},
		{storepb.Engine_MSSQL, "dbo", same, "SELECT dbo.f(id) FROM v_products", true},
		{storepb.Engine_SNOWFLAKE, "PUBLIC", upper, "SELECT * FROM v_products WHERE id = 7", false},
		{storepb.Engine_SNOWFLAKE, "PUBLIC", upper, "SELECT * FROM products PIVOT (MAX(id) FOR title IN ('a')) AS p", false},
		{storepb.Engine_SNOWFLAKE, "PUBLIC", upper, "SELECT * FROM v_users", true},
		{storepb.Engine_SNOWFLAKE, "PUBLIC", upper, "SELECT f(id) FROM v_products", true},
		{storepb.Engine_REDSHIFT, "public", same, "SELECT NVL(title, 'a') FROM products WHERE id = 7", false},
		{storepb.Engine_REDSHIFT, "public", same, "SELECT NVL(title, 'a') FROM v_products", false},
		{storepb.Engine_REDSHIFT, "public", same, "SELECT NVL(ssn, 'a') FROM users", true},
		{storepb.Engine_REDSHIFT, "public", same, "SELECT NVL(f(id), 'a') FROM products", true},
	} {
		t.Run(tc.engine.String()+"/"+tc.statement, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			app, users, products := tc.name("app"), tc.name("users"), tc.name("products")
			columns := func(names ...string) []*metadatapb.ColumnMetadata {
				var columns []*metadatapb.ColumnMetadata
				for _, name := range names {
					columns = append(columns, &metadatapb.ColumnMetadata{Name: tc.name(name), Type: "varchar(20)"})
				}
				return columns
			}
			view := func(name, reads string) *metadatapb.ViewMetadata {
				if tc.engine == storepb.Engine_MSSQL {
					return &metadatapb.ViewMetadata{Name: name, DependencyColumns: []*metadatapb.DependencyColumn{{Schema: tc.schema, Table: reads}}}
				}
				return &metadatapb.ViewMetadata{Name: tc.name(name), Definition: "CREATE VIEW " + name + " AS SELECT * FROM " + reads}
			}
			qm := newTestQueryMaskerIn(tc.engine, app, tc.schema, users, "prod", &storepb.MaskingRulePolicy{Rules: []*storepb.MaskingRulePolicy_MaskingRule{{
				Id: "r", Condition: &expr.Expr{Expression: `resource.table_name == "` + users + `"`}, Algorithm: &storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{}}},
			}}}, nil, nil)
			metadata := store.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{Name: app, Schemas: []*metadatapb.SchemaMetadata{{
				Name:   tc.schema,
				Tables: []*metadatapb.TableMetadata{{Name: users, Columns: columns("id", "ssn")}, {Name: products, Columns: columns("id", "title")}},
				Views:  []*metadatapb.ViewMetadata{view("v_users", "users"), view("v_products", "products")},
			}}}, nil, nil, tc.engine, tc.engine != storepb.Engine_MSSQL)
			qm.dbs[app].schema = metadata

			request := omnianalysis.QuerySpanRequest{DefaultDatabase: app, DefaultSchema: tc.schema, IgnoreCaseSensitive: !metadata.GetIsObjectCaseSensitive(), Catalog: omnianalysis.Catalog{
				ListDatabaseNames: func(context.Context) ([]string, error) { return []string{app}, nil },
				GetDatabase: func(_ context.Context, name string) (*omnianalysis.Database, error) {
					if name != app {
						return nil, nil
					}
					return metadata.Omni(), nil
				},
			}}
			statements := []omnianalysis.QuerySpanStatement{{Text: tc.statement, Start: omnianalysis.Position{Line: 1, Column: 1}}}
			spans, err := parser.GetQuerySpan(ctx, tc.engine, request, statements)
			require.True(t, err != nil || unresolved(tc.engine, spans[0]), "the columns are traced")
			accesses, err := parser.GetStatementAccesses(ctx, tc.engine, request, statements)
			require.NoError(t, err)
			require.Equal(t, tc.want, qm.readsMaskable(ctx, &lineage{accesses: []StatementAccess{{StatementAccess: *accesses[0]}}}))
		})
	}
}

// What an untraced statement leaves in its session is masked for those after
// it, whatever they read themselves.
func TestExemptionAfterAnUntracedStatement(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	exempted := func(f *untracedFixture) *untracedFixture {
		f.masker().projects["proj-1"].exemptions = []*storepb.MaskingExemptionPolicy_Exemption{{Condition: &expr.Expr{Expression: `resource.database_name == "app"`}}}
		f.masker().dbs["crm"] = &dbMaskScope{db: &store.DatabaseMessage{ProjectID: "proj-1", InstanceID: "inst-1", DatabaseName: "crm"}}
		f.driver.results = []*v1pb.QueryResult{resultOf([]string{"ssn"}, "111-11-1111")}
		return f
	}
	opaqueCRM := StatementAccess{StatementAccess: omnianalysis.StatementAccess{
		Type: omnianalysis.Select, Tables: omnianalysis.ColumnSet{{Database: "crm", Schema: "dbo", Table: "opaque"}: true},
	}}
	for _, tc := range []struct {
		name  string
		first StatementAccess
		want  string
	}{
		{"of an exempt database", opaqueAccess, "111-11-1111"},
		{"of another database", opaqueCRM, masked},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			first := exempted(&untracedFixture{accesses: []StatementAccess{tc.first}, spanErr: errOpaque})
			results, err := first.run(ctx)
			require.NoError(t, err)
			require.Equal(t, []string{tc.want}, valuesOf(results[0]))
			later := exempted(&untracedFixture{accesses: []StatementAccess{opaqueAccess}, spanErr: errOpaque, qm: first.qm})
			results, err = later.run(ctx)
			require.NoError(t, err)
			require.Equal(t, []string{tc.want}, valuesOf(results[0]))
		})
	}
}

func TestLineageIsNotResolvedWithoutMasking(t *testing.T) {
	t.Parallel()
	for name, f := range map[string]*untracedFixture{"no license": {unlicensed: true}, "unmasked access": {jit: true}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f.accesses, f.spanErr = []StatementAccess{filteredOpaqueAccess}, errOpaque
			f.driver.results = []*v1pb.QueryResult{resultOf([]string{"ssn"}, "111-11-1111")}
			results, err := f.run(context.Background())
			require.NoError(t, err)
			require.Equal(t, []string{"111-11-1111"}, valuesOf(results[0]))
			require.Zero(t, f.spanCalls)
			require.False(t, f.driver.gotContext.MaskingEnabled)
		})
	}
}

// Statements before the first untraced one keep the masking of their columns,
// and those after it, which share its session, do not.
func TestUntracedStatementInAScript(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	plan := StatementAccess{StatementAccess: omnianalysis.StatementAccess{Type: omnianalysis.Explain, Tables: usersAccess.Tables}}
	results := func() []*v1pb.QueryResult {
		return []*v1pb.QueryResult{
			resultOf([]string{"id", "ssn"}, "1", "111-11-1111"),
			resultOf([]string{"ssn"}, "111-11-1111"),
			resultOf([]string{"plan"}, "Table Scan"),
			resultOf([]string{"extra"}, "111-11-1111"),
		}
	}
	want := [][]string{{"1", "BY-RULE"}, {masked}, {"Table Scan"}, {masked}}

	// A resolver returns the spans before the statement it fails on.
	f := untracedFixture{accesses: []StatementAccess{usersAccess, opaqueAccess, plan}, spans: []*omnianalysis.ResolvedSpan{usersSpan()}, spanErr: errOpaque}
	f.driver.results = results()
	got, err := f.run(ctx)
	require.NoError(t, err)
	for i := range want {
		require.Equal(t, want[i], valuesOf(got[i]))
	}
	f.qm = nil
	sink, err := f.export(ctx, results()...)
	require.NoError(t, err)
	for i := range want {
		require.Equal(t, want[i], exportedValues(sink.statements[i]))
	}

	// The statements of a script that run one by one share the masker.
	first := untracedFixture{accesses: []StatementAccess{opaqueAccess}, spanErr: errOpaque}
	first.driver.results = []*v1pb.QueryResult{resultOf([]string{"ssn"}, "111-11-1111")}
	_, err = first.run(ctx)
	require.NoError(t, err)
	variable := StatementAccess{StatementAccess: omnianalysis.StatementAccess{Type: omnianalysis.Select, Tables: omnianalysis.ColumnSet{}}}
	later := untracedFixture{accesses: []StatementAccess{variable}, qm: first.qm, spans: []*omnianalysis.ResolvedSpan{{Type: omnianalysis.Select, Results: []omnianalysis.QuerySpanResult{{Name: "@v"}}}}}
	later.driver.results = []*v1pb.QueryResult{resultOf([]string{"@v"}, "111-11-1111")}
	got, err = later.run(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{masked}, valuesOf(got[0]))
	filtered := untracedFixture{accesses: []StatementAccess{usersAccess}, qm: first.qm, spans: []*omnianalysis.ResolvedSpan{usersSpan()}}
	got, err = filtered.run(ctx)
	require.NoError(t, err)
	require.Contains(t, got[0].Error, "an earlier statement of this script reads")
	require.Equal(t, v1pb.QueryResult_MaskingRefusal_UNTRACED_COLUMNS, got[0].GetMaskingRefusal().GetReason())
	require.Empty(t, got[0].GetMaskingRefusal().GetObjects(), "this statement's own tables may be traced")
	require.Contains(t, got[0].Error, "or request access to the unmasked data.")

	got, err = filtered.run(WithConsoleOnly(ctx, ConsoleOnly{RequestAccess: true}))
	require.NoError(t, err)
	require.Contains(t, got[0].Error, "or request access to the unmasked data in the Bytebase console.")
}

func TestFailuresThatAreNotTheStatements(t *testing.T) {
	t.Parallel()
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	for name, tc := range map[string]struct {
		ctx context.Context
		err error
	}{
		"canceled":       {canceled, errors.New("canceled")},
		"schema store":   {context.Background(), errors.Wrap(&catalogError{err: errors.New("connection lost")}, "failed to get database")},
		"first sync due": {context.Background(), UnsyncedDatabaseError(context.Background(), &store.DatabaseMessage{DatabaseName: "app"})},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := untracedFixture{accesses: []StatementAccess{opaqueAccess}, spanErr: tc.err}
			_, err := f.run(tc.ctx)
			require.ErrorIs(t, err, tc.err)
			require.False(t, f.driver.called)
		})
	}
}

// Cassandra's analysis resolves a statement without the catalog it failed to
// read, and reports no error.
func TestFailureToReadASchemaIsNotTheStatements(t *testing.T) {
	t.Parallel()
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	failing := errors.New("connection lost")
	getSchema := func(context.Context, *store.FindDBSchemaMessage) (*store.DatabaseMetadata, error) {
		return nil, failing
	}
	for _, engine := range []storepb.Engine{storepb.Engine_CASSANDRA, storepb.Engine_COCKROACHDB, storepb.Engine_ORACLE, storepb.Engine_POSTGRES} {
		instance := &store.InstanceMessage{ResourceID: "i", Metadata: &storepb.Instance{Engine: engine}}
		_, err := BuildAccesses(ctx, nil, getSchema, instance, &store.DatabaseMessage{InstanceID: "i", DatabaseName: "app"}, []omnianalysis.QuerySpanStatement{{Text: "SELECT id FROM t"}}, "")
		var catalog *catalogError
		require.ErrorAs(t, err, &catalog, engine)
		require.ErrorIs(t, err, failing, engine)
	}
}

func TestWatchCatalog(t *testing.T) {
	t.Parallel()
	ctx, failing := context.Background(), errors.New("connection lost")
	catalog := omnianalysis.Catalog{
		ListDatabaseNames: func(context.Context) ([]string, error) { return nil, failing },
		GetDatabase:       func(context.Context, string) (*omnianalysis.Database, error) { return nil, failing },
		GetInstanceDatabase: func(context.Context, string, string) (*omnianalysis.Database, error) {
			return nil, failing
		},
		GetLinkedDatabase: func(context.Context, string, string, string) (*omnianalysis.Database, error) {
			return nil, failing
		},
	}
	for name, lookup := range map[string]func(omnianalysis.Catalog) error{
		"list":     func(c omnianalysis.Catalog) error { _, err := c.ListDatabaseNames(ctx); return err },
		"database": func(c omnianalysis.Catalog) error { _, err := c.GetDatabase(ctx, "db"); return err },
		"instance": func(c omnianalysis.Catalog) error { _, err := c.GetInstanceDatabase(ctx, "i", "db"); return err },
		"link":     func(c omnianalysis.Catalog) error { _, err := c.GetLinkedDatabase(ctx, "i", "link", ""); return err },
	} {
		watched := catalog
		failure := watchCatalog(&watched)
		require.NoError(t, failure(), name)
		require.ErrorIs(t, lookup(watched), failing, name)
		var got *catalogError
		require.ErrorAs(t, failure(), &got, name)
	}

	var withoutLinks omnianalysis.Catalog
	watchCatalog(&withoutLinks)
	require.Nil(t, withoutLinks.GetInstanceDatabase)
	require.Nil(t, withoutLinks.GetLinkedDatabase)
}

func TestUntracedSourceNamesWhatTheStatementNames(t *testing.T) {
	t.Parallel()
	named := func(name string) omnianalysis.ColumnResource {
		return omnianalysis.ColumnResource{Database: "app", Schema: "dbo", Table: name}
	}
	qm := newTestQueryMaskerIn(storepb.Engine_MSSQL, "app", "dbo", "users", "prod", nil, nil, nil)
	qm.dbs["app"].schema = store.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{Name: "app", Schemas: []*metadatapb.SchemaMetadata{{
		Name: "dbo", Tables: []*metadatapb.TableMetadata{{Name: "users"}},
		Views: []*metadatapb.ViewMetadata{{Name: "plain"}, {Name: "encrypted", DependencyColumns: []*metadatapb.DependencyColumn{{Schema: "dbo", Table: "users"}}}},
	}}}, nil, nil, storepb.Engine_MSSQL, false)
	for _, tc := range []struct {
		name                       string
		tables, behind, unexpanded omnianalysis.ColumnSet
		want                       string
	}{
		{name: "a view that is not expanded", tables: omnianalysis.ColumnSet{opaqueView: true, named("users"): true}, unexpanded: omnianalysis.ColumnSet{opaqueView: true}, want: "of app.dbo.opaque"},
		{name: "one behind a view", tables: omnianalysis.ColumnSet{named("plain"): true}, behind: omnianalysis.ColumnSet{opaqueView: true}, unexpanded: omnianalysis.ColumnSet{opaqueView: true}, want: "this query reads"},
		{name: "an encrypted view whose tables the sync names", tables: omnianalysis.ColumnSet{named("encrypted"): true, named("plain"): true, named("users"): true}, behind: omnianalysis.ColumnSet{named("users"): true}, want: "of app.dbo.encrypted"},
		{name: "a database that is not loaded", tables: omnianalysis.ColumnSet{{Database: "crm", Schema: "dbo", Table: "encrypted"}: true}, want: "this query reads"},
	} {
		access := StatementAccess{StatementAccess: omnianalysis.StatementAccess{Tables: tc.tables, TablesBehindViews: tc.behind, Unexpanded: tc.unexpanded}}
		require.Equal(t, tc.want, qm.untracedSource([]StatementAccess{access, access}), tc.name)
	}
}

func TestRefusalNamesTheDatabasesAGrantCanTarget(t *testing.T) {
	t.Parallel()
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	metadataDB, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := metadataDB.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('default');
		INSERT INTO project (resource_id, workspace, name) VALUES ('proj-1', 'default', 'One'), ('proj-2', 'default', 'Two');
		INSERT INTO instance (resource_id, workspace) VALUES ('inst-1', 'default'), ('inst-2', 'default');
		INSERT INTO db (instance, name, project, deleted) VALUES
			('inst-1', 'app', 'proj-1', FALSE), ('inst-1', 'crm', 'proj-1', FALSE), ('inst-1', 'billing', 'proj-1', FALSE),
			('inst-1', 'unread', 'proj-1', FALSE), ('inst-1', 'dropped', 'proj-1', TRUE), ('inst-1', 'foreign', 'proj-2', FALSE),
			('inst-2', 'elsewhere', 'proj-1', FALSE);
	`)
	require.NoError(t, err)
	reads := func(tables ...omnianalysis.ColumnResource) StatementAccess {
		access := StatementAccess{StatementAccess: omnianalysis.StatementAccess{Type: omnianalysis.Select, Tables: omnianalysis.ColumnSet{}}}
		for _, table := range tables {
			access.Tables[table] = true
		}
		return access
	}
	script := []StatementAccess{
		reads(omnianalysis.ColumnResource{Database: "crm", Schema: "dbo", Table: "a"}, omnianalysis.ColumnResource{Database: "crm", Schema: "dbo", Table: "b"}, opaqueView),
		reads(omnianalysis.ColumnResource{Database: "billing", Table: "t"}, omnianalysis.ColumnResource{Database: "foreign", Table: "t"}, omnianalysis.ColumnResource{Database: "missing", Table: "t"},
			omnianalysis.ColumnResource{Database: "dropped", Table: "t"}, omnianalysis.ColumnResource{Database: "elsewhere", Table: "t"}, omnianalysis.ColumnResource{Server: "srv", Database: "unread", Table: "t"}),
	}
	database := &store.DatabaseMessage{ProjectID: "proj-1", InstanceID: "inst-1", DatabaseName: "app"}
	for _, tc := range []struct {
		name     string
		instance *store.InstanceMessage
		accesses []StatementAccess
		want     []string
	}{
		{"its own database", &store.InstanceMessage{ResourceID: "inst-1"}, script[:0], []string{"instances/inst-1/databases/app"}},
		{"others of the project", &store.InstanceMessage{ResourceID: "inst-1"}, script, []string{"instances/inst-1/databases/app", "instances/inst-1/databases/billing", "instances/inst-1/databases/crm"}},
		{"an instance of the project", &store.InstanceMessage{ResourceID: "inst-1", ProjectID: new("proj-1")}, script[:1], []string{"projects/proj-1/instances/inst-1/databases/app", "projects/proj-1/instances/inst-1/databases/crm"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := Env{Store: stores}.newRequest(nil, tc.instance, database, nil, db.QueryContext{}, nil)
			results, err := r.refusedResults(ctx, tc.accesses, &maskingRefusal{message: "refused"}, "SELECT 1")
			require.NoError(t, err)
			require.Len(t, results, 1)
			require.Equal(t, "refused", results[0].Error)
			require.Equal(t, "SELECT 1", results[0].Statement)
			require.Equal(t, tc.want, results[0].GetMaskingRefusal().GetDatabases())
		})
	}
}
