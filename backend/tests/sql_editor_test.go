package tests

import (
	"context"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/testing/protocmp"
	"google.golang.org/protobuf/types/known/durationpb"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

func TestAdminQueryAffectedRows(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctl, ctx := startProject(context.Background(), t)
	database := ctl.createTestDatabase(ctx, t)
	ctl.changeDatabase(ctx, t, ctl.project, database, "CREATE TABLE public.tbl(id INT PRIMARY KEY);")

	affected := func(statement string, rows int64) *v1pb.QueryResult {
		return &v1pb.QueryResult{
			ColumnNames:     []string{"Affected Rows"},
			ColumnTypeNames: []string{"INT"},
			Rows:            []*v1pb.QueryRow{{Values: []*v1pb.RowValue{{Kind: &v1pb.RowValue_Int64Value{Int64Value: rows}}}}},
			Statement:       statement,
			RowsCount:       1,
		}
	}
	for _, tt := range []struct {
		query string
		want  []*v1pb.QueryResult
	}{
		{
			query: "INSERT INTO tbl VALUES(1),(2);",
			want:  []*v1pb.QueryResult{affected("INSERT INTO tbl VALUES(1),(2);", 2)},
		},
		{
			// A successful multi-statement AdminExecute streams one affected-row
			// result per statement, each carrying its own statement text.
			query: "INSERT INTO tbl VALUES(3); DELETE FROM tbl WHERE id = 3;",
			want: []*v1pb.QueryResult{
				affected("INSERT INTO tbl VALUES(3);", 1),
				affected(" DELETE FROM tbl WHERE id = 3;", 1),
			},
		},
		{
			query: "ALTER TABLE tbl ADD COLUMN name VARCHAR(255);",
			want:  []*v1pb.QueryResult{affected("ALTER TABLE tbl ADD COLUMN name VARCHAR(255);", 0)},
		},
	} {
		results, err := ctl.adminQuery(ctx, database, tt.query)
		a.NoError(err)
		a.Empty(cmp.Diff(tt.want, results, protocmp.Transform(), protocmp.IgnoreMessages(&durationpb.Duration{})), tt.query)
	}
}
