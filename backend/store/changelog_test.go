package store_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/store"
)

// Both projects have a plan 101 and a task 101, and c2 and c3 share a
// created_at. The changelogs outside instance-a/app are newer than all of its
// own, so a page that ignored the instance or the database would start with them.
const changelogFixtureSQL = `
	INSERT INTO project (resource_id, workspace, name) VALUES ('project-b', 'default', 'Project B');
	INSERT INTO instance (resource_id, workspace) VALUES ('instance-a', 'default'), ('instance-b', 'default');
	INSERT INTO db (instance, name, project) VALUES
		('instance-a', 'app', 'default'),
		('instance-a', 'other', 'default'),
		('instance-a', 'quiet', 'default'),
		('instance-b', 'app', 'default'),
		('instance-b', 'quiet', 'default');
	INSERT INTO plan (project, id, creator, name, description) VALUES
		('default', 101, 'users/a@example.com', 'Default plan 101', ''),
		('default', 102, 'users/a@example.com', 'Default plan 102', ''),
		('project-b', 101, 'users/a@example.com', 'Project B plan 101', '');
	INSERT INTO task (project, id, plan_id, instance, type) VALUES
		('default', 101, 101, 'instance-a', 'DATABASE_MIGRATE'),
		('default', 102, 102, 'instance-a', 'DATABASE_MIGRATE'),
		('project-b', 101, 101, 'instance-a', 'DATABASE_MIGRATE');
	INSERT INTO sync_history (resource_id, instance, db_name, raw_dump) VALUES
		('sh1', 'instance-a', 'app', 'dump 1'),
		('sh3', 'instance-a', 'app', 'dump 3'),
		('sh5', 'instance-a', 'app', 'dump 5');
	INSERT INTO changelog (resource_id, instance, db_name, created_at, status, sync_history, payload) VALUES
		('c1', 'instance-a', 'app', '2026-01-01T10:00:00Z', 'DONE', 'sh1', '{"taskRun":"projects/default/plans/101/rollout/stages/prod/tasks/101/taskRuns/1"}'),
		('c2', 'instance-a', 'app', '2026-01-01T10:01:00Z', 'FAILED', NULL, '{"taskRun":"projects/project-b/plans/101/rollout/stages/prod/tasks/101/taskRuns/1"}'),
		('c3', 'instance-a', 'app', '2026-01-01T10:01:00Z', 'DONE', 'sh3', '{"taskRun":"projects/default/plans/102/rollout/stages/prod/tasks/102/taskRuns/2"}'),
		('c4', 'instance-a', 'app', '2026-01-01T10:02:00Z', 'PENDING', NULL, '{}'),
		('c5', 'instance-a', 'app', '2026-01-01T10:03:00Z', 'DONE', 'sh5', '{"taskRun":"projects/default/plans/999/rollout/stages/prod/tasks/999/taskRuns/3"}'),
		('other', 'instance-a', 'other', '2026-01-01T11:00:00Z', 'DONE', NULL, '{}'),
		('b-app', 'instance-b', 'app', '2026-01-01T11:00:00Z', 'DONE', NULL, '{}'),
		('b-quiet', 'instance-b', 'quiet', '2026-01-01T11:00:00Z', 'DONE', NULL, '{}');
`

func TestListChangelogs(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, changelogFixtureSQL)
	at := func(minute int) *time.Time {
		return new(time.Date(2026, 1, 1, 10, minute, 0, 0, time.UTC))
	}

	for _, tc := range []struct {
		name string
		find store.FindChangelogMessage
		want []string
	}{
		{"no limit", store.FindChangelogMessage{}, []string{"c5", "c4", "c3", "c2", "c1"}},
		{"first page", store.FindChangelogMessage{Limit: new(3)}, []string{"c5", "c4", "c3"}},
		{"second page splits the tie", store.FindChangelogMessage{Limit: new(3), Offset: new(3)}, []string{"c2", "c1"}},
		{"past the end", store.FindChangelogMessage{Limit: new(3), Offset: new(6)}, nil},
		{"status", store.FindChangelogMessage{Status: new(store.ChangelogStatusDone), Limit: new(2), Offset: new(1)}, []string{"c3", "c1"}},
		{"sync history before a time", store.FindChangelogMessage{HasSyncHistory: true, CreatedAtStrictlyBefore: at(3), Limit: new(1)}, []string{"c3"}},
		{"time range", store.FindChangelogMessage{CreatedAtAfter: at(1), CreatedAtBefore: at(2), Limit: new(2)}, []string{"c4", "c3"}},
		{"resource ID", store.FindChangelogMessage{ResourceID: new("c2"), Limit: new(1)}, []string{"c2"}},
		{"resource ID of another database", store.FindChangelogMessage{ResourceID: new("other")}, nil},
		{"resource ID of another instance", store.FindChangelogMessage{ResourceID: new("b-app")}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tc.find.InstanceID = "instance-a"
			tc.find.DatabaseName = new("app")
			changelogs, err := fixture.store.ListChangelogs(fixture.ctx, &tc.find)
			require.NoError(t, err)
			var got []string
			for _, c := range changelogs {
				got = append(got, c.ResourceID)
			}
			require.Equal(t, tc.want, got)
		})
	}
}

func TestListChangelogsJoinedColumns(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, changelogFixtureSQL)

	for _, tc := range []struct {
		showFull    bool
		wantSchemas []string
	}{
		{false, []string{"", "", "", "", ""}},
		{true, []string{"dump 5", "", "dump 3", "", "dump 1"}},
	} {
		changelogs, err := fixture.store.ListChangelogs(fixture.ctx, &store.FindChangelogMessage{
			InstanceID:   "instance-a",
			DatabaseName: new("app"),
			ShowFull:     tc.showFull,
			Limit:        new(5),
		})
		require.NoError(t, err)
		var titles, schemas []string
		for _, c := range changelogs {
			titles = append(titles, c.PlanTitle)
			schemas = append(schemas, c.Schema)
		}
		require.Equal(t, []string{"", "", "Default plan 102", "Project B plan 101", "Default plan 101"}, titles)
		require.Equal(t, tc.wantSchemas, schemas)
	}
}

func TestHasChangelog(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, changelogFixtureSQL)

	for _, tc := range []struct {
		instanceID, databaseName string
		want                     bool
	}{
		{"instance-a", "app", true},
		{"instance-a", "quiet", false},
		{"instance-b", "quiet", true},
	} {
		got, err := fixture.store.HasChangelog(fixture.ctx, tc.instanceID, tc.databaseName)
		require.NoError(t, err)
		require.Equal(t, tc.want, got, "%s/%s", tc.instanceID, tc.databaseName)
	}
}
