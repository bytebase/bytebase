package tests

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

func TestDatabaseGroupMatchedDatabases(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctl, ctx := startProject(context.Background(), t)

	var want []string
	for _, databases := range [][]string{{"employee_01", "employee_02"}, {"employee_02", "employee_03", "customer_01"}} {
		instance := createPgInstance(ctx, t, ctl, "instance")
		for _, name := range databases {
			// The databases share one Postgres, so the physical name carries a
			// suffix. The group expression matches on a prefix, which survives it.
			database := createPgDatabaseOn(ctx, t, ctl, ctl.project, instance, uniqueDB(name))
			if name != "customer_01" {
				want = append(want, database.Name)
			}
		}
	}

	group, err := ctl.databaseGroupServiceClient.CreateDatabaseGroup(ctx, connect.NewRequest(&v1pb.CreateDatabaseGroupRequest{
		Parent:          ctl.project.Name,
		DatabaseGroupId: "employees",
		DatabaseGroup: &v1pb.DatabaseGroup{
			Title: "employees",
			DatabaseExpr: &expr.Expr{
				Expression: `(resource.environment_id == "prod" && (resource.database_name.startsWith("employee_")))`,
			},
		},
	}))
	a.NoError(err)
	group, err = ctl.databaseGroupServiceClient.GetDatabaseGroup(ctx, connect.NewRequest(&v1pb.GetDatabaseGroupRequest{
		Name: group.Msg.Name,
		View: v1pb.DatabaseGroupView_DATABASE_GROUP_VIEW_FULL,
	}))
	a.NoError(err)
	var got []string
	for _, matched := range group.Msg.MatchedDatabases {
		got = append(got, matched.Name)
	}
	a.ElementsMatch(want, got)
}
