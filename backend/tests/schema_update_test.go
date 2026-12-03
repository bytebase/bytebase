package tests

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

func TestSchemaAndDataUpdate(t *testing.T) {
	t.Parallel()
	a := require.New(t)
	ctl, ctx := startProject(context.Background(), t)
	database := ctl.createTestDatabase(ctx, t)
	emptySchema, err := ctl.databaseServiceClient.GetDatabaseSchema(ctx, connect.NewRequest(&v1pb.GetDatabaseSchemaRequest{Name: database.Name + "/schema"}))
	a.NoError(err)

	// Create an issue that updates database schema.
	ctl.changeDatabase(ctx, t, ctl.project, database, migrationStatement1)

	// Query schema.
	schema, err := ctl.databaseServiceClient.GetDatabaseSchema(ctx, connect.NewRequest(&v1pb.GetDatabaseSchemaRequest{Name: database.Name + "/schema"}))
	a.NoError(err)
	a.Equal(wantBookSchema, schema.Msg.Schema)
	diff, err := ctl.databaseServiceClient.DiffSchema(ctx, connect.NewRequest(&v1pb.DiffSchemaRequest{
		Name:   database.Name,
		Target: &v1pb.DiffSchemaRequest_Schema{Schema: emptySchema.Msg.Schema},
	}))
	a.NoError(err)
	a.Contains(diff.Msg.Diff, "DROP")
	a.Contains(diff.Msg.Diff, "book")

	// Create an issue that updates database data.
	ctl.changeDatabase(ctx, t, ctl.project, database, dataUpdateStatement)

	resp, err := ctl.changelogServiceClient.ListChangelogs(ctx, connect.NewRequest(&v1pb.ListChangelogsRequest{
		Parent: database.Name,
		View:   v1pb.ChangelogView_CHANGELOG_VIEW_FULL,
	}))
	a.NoError(err)
	changelogs := resp.Msg.Changelogs
	// Expect 3 changelogs: 2 migrations + baseline (auto-created on first migration)
	a.Equal(3, len(changelogs))
	// First changelog should be the data update migration (most recent).
	// DML-only migrations skip the schema dump, so it carries no schema.
	a.Equal(v1pb.Changelog_DONE, changelogs[0].Status)
	a.Empty(changelogs[0].Schema)
	// Second changelog should be the schema migration
	a.Equal(v1pb.Changelog_DONE, changelogs[1].Status)
	a.Equal(wantBookSchema, changelogs[1].Schema)
	// Third changelog should be the baseline
	a.Equal(v1pb.Changelog_DONE, changelogs[2].Status)

	getResp, err := ctl.changelogServiceClient.GetChangelog(ctx, connect.NewRequest(&v1pb.GetChangelogRequest{
		Name: changelogs[0].Name,
		View: v1pb.ChangelogView_CHANGELOG_VIEW_FULL,
	}))
	a.NoError(err)
	a.Equal(changelogs[0].Name, getResp.Msg.Name)
	a.Equal(v1pb.Changelog_DONE, getResp.Msg.Status)
}
