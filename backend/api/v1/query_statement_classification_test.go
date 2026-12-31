package v1

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	omnianalysis "github.com/bytebase/omni/analysis"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

// TestReadGatesAgree checks classifyRead's verdict and that every read gate
// decides from it: the query and export gate, access grants, data source
// routing and MCP's read check.
func TestReadGatesAgree(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		engine    storepb.Engine
		statement string
		verdict   readVerdict
		wantErr   bool
	}{
		{name: "Databricks read", engine: storepb.Engine_DATABRICKS, statement: "SELECT * FROM t", verdict: verdictRead},
		{name: "Databricks write", engine: storepb.Engine_DATABRICKS, statement: "DROP TABLE t", verdict: verdictWrite},
		{name: "Databricks write behind a read", engine: storepb.Engine_DATABRICKS, statement: "SELECT 1; DELETE FROM t", verdict: verdictWrite},
		{name: "Postgres read", engine: storepb.Engine_POSTGRES, statement: "SELECT * FROM t", verdict: verdictRead},
		{name: "Postgres write", engine: storepb.Engine_POSTGRES, statement: "DELETE FROM t", verdict: verdictWrite},
		{name: "Postgres syntax error", engine: storepb.Engine_POSTGRES, statement: "SELEC * FROM t", verdict: verdictUnknown, wantErr: true},
		{name: "MongoDB span read", engine: storepb.Engine_MONGODB, statement: `db.t.find({})`, verdict: verdictRead},
		{name: "MongoDB span write", engine: storepb.Engine_MONGODB, statement: `db.t.insertOne({a: 1})`, verdict: verdictWrite},
		{name: "Elasticsearch span read", engine: storepb.Engine_ELASTICSEARCH, statement: "GET /t/_search", verdict: verdictRead},
		{name: "Elasticsearch span write", engine: storepb.Engine_ELASTICSEARCH, statement: "PUT /t", verdict: verdictWrite},
		{name: "engine with neither validator nor spans", engine: storepb.Engine_ENGINE_UNSPECIFIED, statement: "SELECT 1", verdict: verdictUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			verdict, _, err := classifyRead(ctx, tc.engine, tc.statement)
			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tc.verdict, verdict)

			instance := &store.InstanceMessage{Metadata: &storepb.Instance{Engine: tc.engine}}
			if tc.verdict == verdictRead {
				require.NoError(t, validateQueryRequest(ctx, instance, tc.statement))
			} else {
				require.Error(t, validateQueryRequest(ctx, instance, tc.statement))
			}

			grantable, _ := isReadOnlyStatementForAccessGrant(ctx, tc.engine, tc.statement)
			require.Equal(t, tc.verdict == verdictRead, grantable, "access grant")
			require.Equal(t, tc.verdict == verdictWrite, requiresAdminDataSource(ctx, tc.engine, tc.statement), "admin data source")
			require.Equal(t, tc.verdict == verdictRead, mcpStatementIsRead(ctx, tc.engine, tc.statement), "MCP read")
		})
	}
}

func TestSpansReadVerdict(t *testing.T) {
	t.Parallel()
	span := func(queryType omnianalysis.QueryType) *omnianalysis.ResolvedSpan {
		return &omnianalysis.ResolvedSpan{Type: queryType}
	}
	for _, tc := range []struct {
		name  string
		spans []*omnianalysis.ResolvedSpan
		want  readVerdict
	}{
		{name: "no spans", want: verdictUnknown},
		{name: "reads", spans: []*omnianalysis.ResolvedSpan{span(omnianalysis.Select), span(omnianalysis.SelectInfoSchema), span(omnianalysis.Explain)}, want: verdictRead},
		{name: "a nil span", spans: []*omnianalysis.ResolvedSpan{span(omnianalysis.Select), nil}, want: verdictUnknown},
		{name: "an unknown span", spans: []*omnianalysis.ResolvedSpan{span(omnianalysis.QueryTypeUnknown), span(omnianalysis.Select)}, want: verdictUnknown},
		{name: "a write after an unknown span", spans: []*omnianalysis.ResolvedSpan{span(omnianalysis.QueryTypeUnknown), span(omnianalysis.DML)}, want: verdictWrite},
		{name: "DDL", spans: []*omnianalysis.ResolvedSpan{span(omnianalysis.Select), span(omnianalysis.DDL)}, want: verdictWrite},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, spansReadVerdict(tc.spans))
		})
	}
}

// TestExplainGateOnMongoDB checks that MongoDB's planned form of a read
// classifies as a read through its spans, so explain stays available.
func TestExplainGateOnMongoDB(t *testing.T) {
	t.Parallel()
	instance := &store.InstanceMessage{Metadata: &storepb.Instance{Engine: storepb.Engine_MONGODB}}
	require.NoError(t, validateExplainStatements(context.Background(), instance, `db.t.find({})`, v1pb.QueryOption_EXPLAIN_FORMAT_UNSPECIFIED))
}

// TestUngrantableRefusalNamesNoDatabase checks that a masking refusal names
// databases to request only where CreateAccessGrant takes the statement.
func TestUngrantableRefusalNamesNoDatabase(t *testing.T) {
	t.Parallel()
	databases := []string{"instances/inst-1/databases/app"}
	for _, tc := range []struct {
		engine    storepb.Engine
		statement string
		want      []string
	}{
		{storepb.Engine_MSSQL, "SELECT id FROM users WHERE ssn = 'x'", databases},
		{storepb.Engine_MSSQL, "SET NOCOUNT ON; SELECT id FROM users WHERE ssn = 'x'", databases},
		{storepb.Engine_MSSQL, "DECLARE @ssn char(11) = 'x'; SELECT id FROM users WHERE ssn = @ssn", nil},
		{storepb.Engine_MSSQL, "UPDATE users SET id = 2 WHERE id = 1; SELECT id FROM users WHERE ssn = 'x'", nil},
		{storepb.Engine_POSTGRES, "SELECT id FROM users WHERE ssn = 'x'; -- by ssn", databases},
		{storepb.Engine_POSTGRES, "INSERT INTO picked SELECT id FROM users WHERE ssn = 'x'", nil},
		{storepb.Engine_MONGODB, `db.users.find({ssn: "x"})`, databases},
		{storepb.Engine_COSMOSDB, "SELECT c.id FROM c WHERE c.ssn = 'x'", databases},
		{storepb.Engine_ELASTICSEARCH, "GET /users/_search\n{\"query\": {\"term\": {\"ssn\": \"x\"}}}", databases},
	} {
		t.Run(tc.engine.String()+" "+tc.statement, func(t *testing.T) {
			t.Parallel()
			refused := &v1pb.QueryResult{Statement: tc.statement, DetailedError: &v1pb.QueryResult_MaskingRefusal_{
				MaskingRefusal: &v1pb.QueryResult_MaskingRefusal{Databases: databases},
			}}
			clearUngrantableRefusals(context.Background(), tc.engine, []*v1pb.QueryResult{{Statement: "SELECT 1"}, refused})
			require.Equal(t, tc.want, refused.GetMaskingRefusal().GetDatabases())
		})
	}
}
