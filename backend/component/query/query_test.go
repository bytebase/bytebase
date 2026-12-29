package query

import (
	"context"
	"fmt"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/types/known/durationpb"

	omnianalysis "github.com/bytebase/omni/analysis"
	odriver "github.com/bytebase/omni/driver"
	metadatapb "github.com/bytebase/omni/metadata"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/engines"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/store"
)

func TestRemapBackupTableColumns(t *testing.T) {
	dbMeta := store.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Name: "db",
		Schemas: []*metadatapb.SchemaMetadata{{
			Name:   engines.BackupDatabaseName(storepb.Engine_POSTGRES),
			Tables: []*metadatapb.TableMetadata{{Name: "bak_t", Comment: "bytebase, source table (public, t)"}},
		}},
	}, []byte{}, &storepb.DatabaseConfig{}, storepb.Engine_POSTGRES, true /* caseSensitive */)
	backup := omnianalysis.ColumnResource{Database: "db", Schema: engines.BackupDatabaseName(storepb.Engine_POSTGRES), Table: "bak_t", Column: "secret"}
	source := omnianalysis.ColumnResource{Database: "db", Schema: "public", Table: "t", Column: "secret"}
	span := &omnianalysis.ResolvedSpan{
		SourceColumns:    omnianalysis.ColumnSet{backup: true},
		PredicateColumns: omnianalysis.ColumnSet{backup: true},
		Results:          []omnianalysis.QuerySpanResult{{Name: "secret", SourceColumns: omnianalysis.ColumnSet{backup: true}}},
	}

	remapBackupTableColumns(storepb.Engine_POSTGRES, span, getSchemaMetadata(storepb.Engine_POSTGRES, dbMeta))

	want := omnianalysis.ColumnSet{source: true}
	require.Equal(t, want, span.SourceColumns)
	require.Equal(t, want, span.PredicateColumns)
	require.Equal(t, want, span.Results[0].SourceColumns)
}

func TestRemapBackupTableColumnsMSSQLReadsOnlyDbo(t *testing.T) {
	backupDB := engines.BackupDatabaseName(storepb.Engine_MSSQL)
	dbMeta := store.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Name: backupDB,
		Schemas: []*metadatapb.SchemaMetadata{{
			Name:   "dbo",
			Tables: []*metadatapb.TableMetadata{{Name: "t", Comment: "bytebase, source table (db, dbo, src)"}},
		}},
	}, []byte{}, &storepb.DatabaseConfig{}, storepb.Engine_MSSQL, false /* caseSensitive */)
	backup := omnianalysis.ColumnResource{Database: backupDB, Schema: "dbo", Table: "t", Column: "c"}
	otherSchema := omnianalysis.ColumnResource{Database: backupDB, Schema: "other", Table: "t", Column: "c"}
	span := &omnianalysis.ResolvedSpan{SourceColumns: omnianalysis.ColumnSet{backup: true, otherSchema: true}}

	remapBackupTableColumns(storepb.Engine_MSSQL, span, getSchemaMetadata(storepb.Engine_MSSQL, dbMeta))

	source := omnianalysis.ColumnResource{Database: "db", Schema: "dbo", Table: "src", Column: "c"}
	require.Equal(t, omnianalysis.ColumnSet{source: true, otherSchema: true}, span.SourceColumns)
}

func TestIsBackupTableOracleMatchesAnySchema(t *testing.T) {
	backupDB := engines.BackupDatabaseName(storepb.Engine_ORACLE)
	require.True(t, isBackupTable(storepb.Engine_ORACLE, omnianalysis.ColumnResource{Database: backupDB, Schema: backupDB, Table: "t", Column: "c"}))
	require.False(t, isBackupTable(storepb.Engine_ORACLE, omnianalysis.ColumnResource{Database: "APP", Schema: backupDB, Table: "t", Column: "c"}))
}

func TestResultForTimeoutNamesTheStatementItCutOff(t *testing.T) {
	t.Parallel()
	results := resultForTimeout("SELECT * FROM t", &queryTimeoutError{timeout: 30 * time.Second})
	require.Len(t, results, 1)
	require.Equal(t, "SELECT * FROM t", results[0].Statement)
	require.Equal(t, "timeout reached: 30s", results[0].Error)
}

func TestResultForTimeoutLeavesAnEngineErrorAlone(t *testing.T) {
	t.Parallel()
	// Only a run the server cut off has no result of its own; an engine error
	// already reaches the editor as the driver reported it.
	require.Nil(t, resultForTimeout("SELECT * FROM t", errors.New("syntax error")))
	require.Nil(t, resultForTimeout("SELECT * FROM t", nil))
}

func TestResultForTimeoutUnwrapsAWrappedTimeout(t *testing.T) {
	t.Parallel()
	err := errors.Wrap(&queryTimeoutError{timeout: time.Second}, "failed to query")
	results := resultForTimeout("SELECT 1", err)
	require.Len(t, results, 1)
	require.Equal(t, "SELECT 1", results[0].Statement)
}

// blockingQueryDriver runs a query until its context ends.
type blockingQueryDriver struct {
	db.Driver
	// started runs once the query is running.
	started func()
}

func (d blockingQueryDriver) QueryConn(ctx context.Context, _ string, _ db.QueryContext) ([]*v1pb.QueryResult, error) {
	if d.started != nil {
		d.started()
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

func (d blockingQueryDriver) QueryStream(ctx context.Context, _ string, _ db.QueryContext, _ odriver.ResultStream) error {
	if d.started != nil {
		d.started()
	}
	<-ctx.Done()
	return ctx.Err()
}

func TestExecuteWithTimeoutTellsCancellationFromTimeout(t *testing.T) {
	t.Parallel()

	t.Run("caller cancels", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		driver := blockingQueryDriver{started: cancel}
		_, _, err := ExecuteWithTimeout(ctx, driver, "SELECT 1", db.QueryContext{Timeout: durationpb.New(time.Hour)})
		require.Equal(t, connect.CodeCanceled, connect.CodeOf(err))
		require.Equal(t, "canceled: the request was canceled before the query finished", err.Error())
		require.Nil(t, resultForTimeout("SELECT 1", err))
	})

	t.Run("query policy timeout", func(t *testing.T) {
		t.Parallel()
		_, _, err := ExecuteWithTimeout(context.Background(), blockingQueryDriver{}, "SELECT 1", db.QueryContext{Timeout: durationpb.New(time.Millisecond)})
		require.Equal(t, "timeout reached: 1ms", err.Error())
		require.Len(t, resultForTimeout("SELECT 1", err), 1)
	})

	t.Run("caller deadline", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
		defer cancel()
		_, _, err := ExecuteWithTimeout(ctx, blockingQueryDriver{}, "SELECT 1", db.QueryContext{})
		var timedOut *queryTimeoutError
		require.ErrorAs(t, err, &timedOut)
	})
}

func TestPrivateLinkRefusal(t *testing.T) {
	linked := []omnianalysis.ColumnResource{{Instance: "oracle-dblink", Server: "REMOTE", Database: "SECRET_SCHEMA", Table: "SECRET_T"}}
	marked := false
	ctx := common.WithSetPermissionDenied(context.Background(), func() { marked = true })

	require.NoError(t, privateLinkRefusal(ctx, linked, false, nil))
	require.False(t, marked, "no refusal, no mark")

	// An outage is not a verdict about the caller's permission.
	failed := privateLinkRefusal(ctx, linked, false, errors.New("ORA-00942"))
	require.Equal(t, connect.CodeInternal, connect.CodeOf(failed))
	require.Contains(t, failed.Error(), "ORA-00942")
	require.Contains(t, failed.Error(), `reached through database link "REMOTE" is not executed`)
	require.False(t, marked, "a failed check must stay unmarked")

	owns := privateLinkRefusal(ctx, linked, true, nil)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(owns))
	require.Contains(t, owns.Error(), `table SECRET_SCHEMA.SECRET_T reached through database link "REMOTE" cannot be authorized: the executing account owns private database links`)
	require.True(t, marked, "the audit interceptor stamps a refusal WARNING only when the request is marked")
}

func TestLinkedColumns(t *testing.T) {
	local := omnianalysis.ColumnResource{Database: "ALLOWED_S", Table: "ALLOWED_T"}
	linkedB := omnianalysis.ColumnResource{Instance: "oracle-dblink", Server: "REMOTE", Database: "SECRET_SCHEMA", Table: "B"}
	linkedA := omnianalysis.ColumnResource{Instance: "oracle-dblink", Server: "REMOTE", Database: "SECRET_SCHEMA", Table: "A"}
	unresolved := omnianalysis.ColumnResource{Server: "REMOTE2", Database: "SECRET_SCHEMA", Table: "SECRET_T"}
	accesses := SpanAccesses([]*omnianalysis.ResolvedSpan{
		nil,
		{SourceColumns: omnianalysis.ColumnSet{local: true, linkedB: true}},
		{SourceColumns: omnianalysis.ColumnSet{linkedA: true, unresolved: true}},
	})
	require.Equal(t, []omnianalysis.ColumnResource{linkedA, linkedB}, LinkedColumns(accesses))
	behindView := SpanAccesses([]*omnianalysis.ResolvedSpan{{
		SourceColumns:     omnianalysis.ColumnSet{local: true},
		TablesBehindViews: omnianalysis.ColumnSet{linkedA: true},
	}})
	require.Equal(t, []omnianalysis.ColumnResource{linkedA}, LinkedColumns(behindView), "a link a view reads is read")
	require.Empty(t, LinkedColumns(nil))
	require.Empty(t, LinkedColumns(SpanAccesses([]*omnianalysis.ResolvedSpan{{SourceColumns: omnianalysis.ColumnSet{local: true, unresolved: true}}})))
}

// privateLinkDriver is the shape a driver over omni's contract has: a
// private-link probe that asks with a session of its own.
type privateLinkDriver struct {
	db.Driver
	owns bool
	err  error
}

func (d *privateLinkDriver) OwnsPrivateDatabaseLink(context.Context) (bool, error) {
	return d.owns, d.err
}

// plainDriver is a driver of the same shape without the private-link probe.
type plainDriver struct {
	db.Driver
}

// TestLinkedReadReachesTheStatementAfterTheCutover is the trap this cutover had
// to disarm: the guard used to take the caller's *sql.Conn and refuse every
// linked read when there was none, which a driver over omni's contract cannot
// provide. The guard now asks the driver, so a linked read whose account owns no
// private link reaches the statement.
func TestLinkedReadReachesTheStatementAfterTheCutover(t *testing.T) {
	instance := &store.InstanceMessage{ResourceID: "oracle-dblink", Metadata: &storepb.Instance{Engine: storepb.Engine_ORACLE}}
	linked := []*omnianalysis.ResolvedSpan{{SourceColumns: omnianalysis.ColumnSet{
		{Instance: "oracle-dblink", Server: "REMOTE", Database: "SECRET_SCHEMA", Table: "SECRET_T"}: true,
	}}}
	nonAdmin := db.QueryContext{DataSourceType: storepb.DataSourceType_READ_ONLY}

	guard := func(driver db.Driver, queryContext db.QueryContext, spans []*omnianalysis.ResolvedSpan) (error, bool) {
		marked := false
		ctx := common.WithSetPermissionDenied(context.Background(), func() { marked = true })
		return refuseLinkedReadsShadowedByPrivateLinks(ctx, driver, instance, queryContext, SpanAccesses(spans)), marked
	}

	got, marked := guard(&privateLinkDriver{}, nonAdmin, linked)
	require.NoError(t, got, "the account owns no private link, so the linked read reaches the statement")
	require.False(t, marked, "an allowed read must not be marked")

	got, marked = guard(&privateLinkDriver{owns: true}, nonAdmin, linked)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(got))
	require.True(t, marked)

	got, _ = guard(&privateLinkDriver{err: errors.New("ORA-00942")}, nonAdmin, linked)
	require.Equal(t, connect.CodeInternal, connect.CodeOf(got))

	got, _ = guard(&privateLinkDriver{owns: true}, db.QueryContext{DataSourceType: storepb.DataSourceType_ADMIN}, linked)
	require.NoError(t, got, "the admin data source is the account the sync recorded")

	got, _ = guard(&privateLinkDriver{owns: true}, nonAdmin, nil)
	require.NoError(t, got, "a read that reaches no linked database is not the guard's to refuse")

	got, _ = guard(&plainDriver{}, nonAdmin, linked)
	require.Equal(t, connect.CodeInternal, connect.CodeOf(got))
	require.Contains(t, got.Error(), "cannot report the executing account's private database links")
}

func TestNotFoundSyncDatabases(t *testing.T) {
	missing := func(database string) *omnianalysis.ResourceNotFoundError {
		return &omnianalysis.ResourceNotFoundError{Database: &database}
	}
	viewSpan := &omnianalysis.ResolvedSpan{
		SourceColumns:     omnianalysis.ColumnSet{{Database: "reporting", Table: "order_view"}: true},
		TablesBehindViews: omnianalysis.ColumnSet{{Database: "source", Table: "orders"}: true},
		NotFoundError:     &omnianalysis.ResourceNotFoundError{Database: new("source"), Table: new("orders"), Column: new("reference_id")},
	}
	ok := &v1pb.QueryResult{}

	require.Equal(t, map[string]bool{"reporting": true, "source": true},
		notFoundSyncDatabases([]*omnianalysis.ResolvedSpan{viewSpan}, []*v1pb.QueryResult{ok}, nil),
		"the databases a view reads are synced with the view's")
	require.Equal(t, map[string]bool{"source": true},
		notFoundSyncDatabases([]*omnianalysis.ResolvedSpan{viewSpan}, []*v1pb.QueryResult{ok}, map[string]bool{"reporting": true}),
		"a database synced in an earlier round is not synced again")
	require.Empty(t,
		notFoundSyncDatabases([]*omnianalysis.ResolvedSpan{viewSpan}, []*v1pb.QueryResult{ok}, map[string]bool{"reporting": true, "source": true}),
		"a round that finds no new database ends the retries")

	// Before the view's own database is synced, its definition is unknown, so
	// only the missing resource names the database to sync.
	coldView := &omnianalysis.ResolvedSpan{
		SourceColumns: omnianalysis.ColumnSet{{Database: "reporting", Table: "order_view"}: true},
		NotFoundError: missing("source"),
	}
	require.Equal(t, map[string]bool{"reporting": true, "source": true},
		notFoundSyncDatabases([]*omnianalysis.ResolvedSpan{coldView}, []*v1pb.QueryResult{ok}, nil))

	// A lookup that failed otherwise syncs what the statement names.
	lookupFailed := &omnianalysis.ResolvedSpan{
		SourceColumns: omnianalysis.ColumnSet{{Database: "reporting", Table: "order_view"}: true},
		LookupError:   errors.New(`column "nope" does not exist`),
	}
	require.Equal(t, map[string]bool{"reporting": true},
		notFoundSyncDatabases([]*omnianalysis.ResolvedSpan{lookupFailed}, []*v1pb.QueryResult{ok}, nil))

	resolved := &omnianalysis.ResolvedSpan{SourceColumns: omnianalysis.ColumnSet{{Database: "other", Table: "t"}: true}}
	require.Empty(t, notFoundSyncDatabases([]*omnianalysis.ResolvedSpan{resolved}, []*v1pb.QueryResult{ok}, nil),
		"a span that found its metadata syncs nothing")
	require.Empty(t, notFoundSyncDatabases([]*omnianalysis.ResolvedSpan{viewSpan}, []*v1pb.QueryResult{{Error: "denied"}}, nil),
		"a statement that failed returns no rows to mask")
}

func TestStaleColumnSyncDatabases(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	policy := &storepb.MaskingRulePolicy{Rules: []*storepb.MaskingRulePolicy_MaskingRule{{
		Id: "r-email", Condition: &expr.Expr{Expression: `resource.column_name == "email"`},
		Algorithm: &storepb.Algorithm{Mask: &storepb.Algorithm_FullMask_{FullMask: &storepb.Algorithm_FullMask{}}},
	}}}
	qm := newTestQueryMasker("prod", policy, nil, []*storepb.ColumnCatalog{{Name: "id"}, {Name: "email"}, {Name: "bio"}})
	column := func(name string) omnianalysis.ColumnResource {
		return omnianalysis.ColumnResource{Database: "app", Schema: "public", Table: "users", Column: name}
	}
	spanOf := func(names ...string) *omnianalysis.ResolvedSpan {
		span := &omnianalysis.ResolvedSpan{Type: omnianalysis.Select, SourceColumns: omnianalysis.ColumnSet{}}
		for _, name := range names {
			span.SourceColumns[column(name)] = true
			span.Results = append(span.Results, omnianalysis.QuerySpanResult{Name: name, IsPlainField: true, SourceColumns: omnianalysis.ColumnSet{column(name): true}})
		}
		return span
	}
	resultOf := func(names ...string) *v1pb.QueryResult {
		return &v1pb.QueryResult{ColumnNames: names, Rows: []*v1pb.QueryRow{{Values: make([]*v1pb.RowValue, len(names))}}}
	}
	stale := func(span *omnianalysis.ResolvedSpan, result *v1pb.QueryResult, synced map[string]bool) map[string]bool {
		databases, err := qm.staleColumnSyncDatabases(ctx, instanceOn(storepb.Engine_POSTGRES), nil, []*omnianalysis.ResolvedSpan{span}, []*v1pb.QueryResult{result}, synced)
		require.NoError(t, err)
		return databases
	}

	require.Equal(t, map[string]bool{"app": true}, stale(spanOf("id", "email"), resultOf("id", "email", "phone"), nil),
		"a column added after the last sync shifts the masked one")
	require.Equal(t, map[string]bool{"app": true}, stale(spanOf("id", "email"), resultOf("ID", "EMAIL", "PHONE"), nil))
	require.Empty(t, stale(spanOf("id", "email"), resultOf("id", "email", "phone"), map[string]bool{"app": true}),
		"a database synced in an earlier round is not synced again")
	require.Empty(t, stale(spanOf("id", "email", "my_row_id"), resultOf("id", "email"), nil),
		"a hidden column the span expands proves nothing stale")
	require.Empty(t, stale(spanOf("id", "bio"), resultOf("id", "bio", "phone"), nil),
		"a result that reads no masked column is returned without a sync")
	failed := resultOf("id", "email", "phone")
	failed.Error = "canceling statement due to user request"
	require.Empty(t, stale(spanOf("id", "email"), failed, nil))
}

func TestScriptSpansResolveTheScriptTogether(t *testing.T) {
	statements := []omnianalysis.QuerySpanStatement{{Text: "USE b"}, {Text: "SELECT 1"}, {Text: "BAD"}, {Text: "SELECT 2"}}
	failing := errors.New("cannot resolve BAD")
	var calls [][]string
	script := &scriptResolver[*omnianalysis.ResolvedSpan]{
		resolve: func(_ context.Context, statements []omnianalysis.QuerySpanStatement) ([]*omnianalysis.ResolvedSpan, error) {
			var texts []string
			spans := make([]*omnianalysis.ResolvedSpan, 0, len(statements))
			for i, statement := range statements {
				texts = append(texts, statement.Text)
				if statement.Text == "BAD" {
					calls = append(calls, texts)
					return nil, failing
				}
				// The span of a statement reports the statements resolved with it.
				spans = append(spans, &omnianalysis.ResolvedSpan{Database: fmt.Sprint(i + 1)})
			}
			calls = append(calls, texts)
			return spans, nil
		},
		statements: statements,
	}
	ctx := context.Background()

	spans, err := script.between(1, 2)(ctx, false)
	require.NoError(t, err)
	require.Equal(t, "2", spans[0].Database, "the statement is resolved after the one before it")
	resolved := len(calls)
	spans, err = script.between(0, 1)(ctx, false)
	require.NoError(t, err)
	require.Equal(t, "1", spans[0].Database)
	require.Len(t, calls, resolved, "the script is resolved once")
	_, err = script.between(2, 3)(ctx, false)
	require.ErrorIs(t, err, failing)

	_, err = script.between(0, 1)(ctx, true)
	require.NoError(t, err)
	require.Greater(t, len(calls), resolved, "a fresh span resolves the script again")
}

func TestSingleStatementThatFailsIsResolvedOnce(t *testing.T) {
	failing := errors.New("cannot resolve BAD")
	calls := 0
	script := &scriptResolver[*omnianalysis.ResolvedSpan]{
		resolve: func(context.Context, []omnianalysis.QuerySpanStatement) ([]*omnianalysis.ResolvedSpan, error) {
			calls++
			return nil, failing
		},
		statements: []omnianalysis.QuerySpanStatement{{Text: "BAD"}},
	}
	spans, err := script.between(0, 1)(context.Background(), false)
	require.ErrorIs(t, err, failing)
	require.Empty(t, spans)
	require.Equal(t, 1, calls)
}

func TestScriptSpansWithoutAResolver(t *testing.T) {
	script := &scriptResolver[*omnianalysis.ResolvedSpan]{
		resolve: func(context.Context, []omnianalysis.QuerySpanStatement) ([]*omnianalysis.ResolvedSpan, error) {
			return nil, nil
		},
		statements: []omnianalysis.QuerySpanStatement{{Text: "a"}, {Text: "b"}},
	}
	spans, err := script.between(1, 2)(context.Background(), false)
	require.NoError(t, err)
	require.Nil(t, spans)
}

type recordingQueryDriver struct {
	db.Driver
	gotContext db.QueryContext
}

func (d *recordingQueryDriver) QueryConn(_ context.Context, _ string, queryContext db.QueryContext) ([]*v1pb.QueryResult, error) {
	d.gotContext = queryContext
	return []*v1pb.QueryResult{{ColumnNames: []string{"c"}}}, nil
}

func (d *recordingQueryDriver) QueryStream(_ context.Context, statement string, queryContext db.QueryContext, stream odriver.ResultStream) error {
	d.gotContext = queryContext
	if err := stream.OnResultStart(odriver.ResultHeader{
		StatementIndex: 0,
		Statement:      statement,
		Columns:        []odriver.Column{{Name: "c"}},
	}); err != nil {
		return err
	}
	return stream.OnResultEnd(odriver.ResultEnd{})
}

func TestExecuteStatementsSkipsMaskingOnUnsupportedEngine(t *testing.T) {
	t.Parallel()
	driver := &recordingQueryDriver{}
	var qm *queryMasker
	resolve := func(context.Context, bool) ([]*omnianalysis.ResolvedSpan, error) {
		return []*omnianalysis.ResolvedSpan{{
			Type:    omnianalysis.Select,
			Results: []omnianalysis.QuerySpanResult{{Name: "c", SourceColumns: omnianalysis.ColumnSet{{Database: "app", Table: "t", Column: "c"}: true}}},
		}}, nil
	}
	// Nil Store and License prove non-masking engines skip masking setup completely.
	results, _, err := (Env{}).executeStatements(
		context.Background(),
		nil,
		&store.InstanceMessage{ResourceID: "inst-1", Metadata: &storepb.Instance{Engine: storepb.Engine_COCKROACHDB}},
		&store.DatabaseMessage{InstanceID: "inst-1", DatabaseName: "app"},
		driver,
		[]omnianalysis.QuerySpanStatement{{Text: "SELECT c FROM t"}},
		execution{spans: resolve},
		"SELECT c FROM t",
		db.QueryContext{},
		nil,
		false,
		&qm,
	)
	require.NoError(t, err)
	require.Len(t, results, 1)
	require.Nil(t, qm)
	require.False(t, driver.gotContext.MaskingEnabled)
}

func TestRequestSchemasLoadOncePerDatabase(t *testing.T) {
	ctx := context.WithValue(context.Background(), common.WorkspaceIDContextKey, "default")
	instance := &store.InstanceMessage{ResourceID: "pg", Metadata: &storepb.Instance{Engine: storepb.Engine_POSTGRES}}
	database := &store.DatabaseMessage{InstanceID: "pg", DatabaseName: "db"}
	statements := []omnianalysis.QuerySpanStatement{{Text: "SELECT * FROM t"}}

	column, loads := "before", 0
	var loadErr error
	e := Env{schemas: newRequestSchemas(func(_ context.Context, find *store.FindDBSchemaMessage) (*store.DatabaseMetadata, error) {
		loads++
		if loadErr != nil {
			return nil, loadErr
		}
		return store.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
			Name: find.DatabaseName,
			Schemas: []*metadatapb.SchemaMetadata{{
				Name:   "public",
				Tables: []*metadatapb.TableMetadata{{Name: "t", Columns: []*metadatapb.ColumnMetadata{{Name: column, Type: "text"}}}},
			}},
		}, nil, &storepb.DatabaseConfig{}, storepb.Engine_POSTGRES, true), nil
	})}
	resolve := e.newScript(instance, database, statements, "public").execution(0, 1).spans
	resolvedColumn := func() string {
		spans, err := resolve(ctx, true)
		require.NoError(t, err)
		require.Len(t, spans, 1)
		require.Len(t, spans[0].Results, 1)
		return spans[0].Results[0].Name
	}

	loadErr = errors.New("connection lost")
	_, err := resolve(ctx, true)
	require.ErrorContains(t, err, "connection lost")

	loadErr, loads = nil, 0
	require.Equal(t, "before", resolvedColumn())
	column = "after"
	require.Equal(t, "before", resolvedColumn())
	require.Equal(t, 1, loads)

	require.NoError(t, e.syncDatabaseMetadata(ctx, instance, nil))
	require.Equal(t, "after", resolvedColumn())
	require.Equal(t, 2, loads)
}

func TestRequestSchemasSeparateInstances(t *testing.T) {
	loads := map[string]int{}
	schemas := newRequestSchemas(func(_ context.Context, find *store.FindDBSchemaMessage) (*store.DatabaseMetadata, error) {
		loads[find.InstanceID]++
		return store.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
			Name:    find.DatabaseName,
			Schemas: []*metadatapb.SchemaMetadata{{Name: "schema-of-" + find.InstanceID}},
		}, nil, &storepb.DatabaseConfig{}, storepb.Engine_ORACLE, true), nil
	})
	for range 2 {
		for _, instanceID := range []string{"ora-a", "ora-b"} {
			schema, err := schemas.get(context.Background(), &store.FindDBSchemaMessage{Workspace: "default", InstanceID: instanceID, DatabaseName: "SHARED"})
			require.NoError(t, err)
			require.Equal(t, "SHARED", schema.DatabaseName())
			require.Equal(t, "schema-of-"+instanceID, schema.GetProto().GetSchemas()[0].GetName())
		}
	}
	require.Equal(t, map[string]int{"ora-a": 1, "ora-b": 1}, loads)
}
