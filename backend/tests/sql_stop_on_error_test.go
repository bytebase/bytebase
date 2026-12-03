package tests

import (
	"context"
	"slices"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

func TestSQLQueryStopOnError(t *testing.T) {
	tests := []struct {
		name            string
		query           string
		wantResults     int // Number of successful results before error
		wantError       bool
		wantSyntaxError bool // Whether to expect syntax_error in detailed_error
	}{
		{
			name:        "All statements succeed",
			query:       "INSERT INTO tbl4 VALUES(1, 'Alice'); INSERT INTO tbl4 VALUES(2, 'Bob'); SELECT * FROM tbl4;",
			wantResults: 3, // 2 inserts + 1 select
			wantError:   false,
		},
		{
			name:        "Second statement fails",
			query:       "INSERT INTO tbl5 VALUES(1, 'Alice'); INSERT INTO nonexistent VALUES(2, 'Bob'); INSERT INTO tbl5 VALUES(3, 'Charlie');",
			wantResults: 2, // First insert succeeds + error result
			wantError:   true,
		},
		{
			// Ported from the MySQL arm when it was dropped: the Postgres arm had no
			// first-statement-fails case, and stopping before the second statement is
			// the behavior under test.
			name:        "First statement fails",
			query:       "INSERT INTO nonexistent VALUES(1, 'Alice'); INSERT INTO tbl3 VALUES(2, 'Bob');",
			wantResults: 1, // Error result only
			wantError:   true,
		},
		{
			name:            "Syntax error",
			query:           "SELCT * FROM tbl5;",
			wantResults:     1, // Error result
			wantError:       true,
			wantSyntaxError: true,
		},
	}

	t.Parallel()
	a := require.New(t)
	ctl, ctx := startProject(context.Background(), t)
	database := ctl.createTestDatabase(ctx, t)
	ctl.changeDatabase(ctx, t, ctl.project, database, `
		CREATE TABLE tbl3(id INT PRIMARY KEY, name VARCHAR(64));
		CREATE TABLE tbl4(id INT PRIMARY KEY, name VARCHAR(64));
		CREATE TABLE tbl5(id INT PRIMARY KEY, name VARCHAR(64));`)

	for _, tt := range tests {
		// Execute the query using the Query API (not AdminExecute)
		queryResp, err := ctl.sqlServiceClient.Query(ctx, connect.NewRequest(&v1pb.QueryRequest{
			Name:      database.Name,
			Statement: tt.query,
		}))
		// Service returns SUCCESS but one or more results contain errors
		a.NoError(err, tt.name)
		a.Len(queryResp.Msg.Results, tt.wantResults, tt.name)

		var errorResult *v1pb.QueryResult
		for _, result := range queryResp.Msg.Results {
			if result.Error != "" {
				errorResult = result
				break
			}
			a.Nil(result.DetailedError, tt.name)
		}
		a.Equal(tt.wantError, errorResult != nil, tt.name)
		if tt.wantSyntaxError {
			a.NotNil(errorResult.GetSyntaxError().GetStartPosition(), tt.name)
		}
	}
}

// AdminExecute doesn't use queryRetryStopOnError; it returns the errors in the
// result objects too.
func TestSQLAdminExecuteError(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctl, ctx := startProject(context.Background(), t)
	database := ctl.createTestDatabase(ctx, t)
	ctl.changeDatabase(ctx, t, ctl.project, database, "CREATE TABLE admin_tbl2(id INT PRIMARY KEY, name VARCHAR(64));")

	results, err := ctl.adminQuery(ctx, database, "INSERT INTO admin_tbl2 VALUES(1, 'Alice'); INSERT INTO nonexistent VALUES(2, 'Bob'); INSERT INTO admin_tbl2 VALUES(3, 'Charlie');")
	a.NoError(err)
	a.True(slices.ContainsFunc(results, func(result *v1pb.QueryResult) bool { return result.Error != "" }))
}
