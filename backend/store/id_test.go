package store_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

const rolloutReviewLockSeed = `
	INSERT INTO instance (resource_id, workspace) VALUES ('instance-a', 'default');
	INSERT INTO plan (id, creator, project, name, description)
	VALUES (201, 'admin@example.com', 'default', 'Plan', '');
	INSERT INTO issue (id, creator, project, plan_id, name, status, type)
	VALUES (301, 'admin@example.com', 'default', 201, 'Issue', 'OPEN', 'DATABASE_CHANGE');
	INSERT INTO review_run (project, issue_id, attempt, status, replica_id)
	VALUES ('default', 301, 0, 'RUNNING', 'replica-1');
`

// TestCreateTasksWhileReviewCompletionWaitsOnIssue holds the issue lock that
// rollout creation takes before allocating task ids. A review completion's
// comment insert takes the project's foreign-key lock and then waits on the
// issue, so the allocation's project lock must not wait on that key lock.
func TestCreateTasksWhileReviewCompletionWaitsOnIssue(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, rolloutReviewLockSeed)

	tx, err := fixture.db.BeginTx(fixture.ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()
	var rolloutPID int
	require.NoError(t, tx.QueryRowContext(fixture.ctx, `
		SELECT pg_backend_pid() FROM issue WHERE project = 'default' AND id = 301 FOR UPDATE
	`).Scan(&rolloutPID))

	completed := make(chan error, 1)
	go func() {
		claimed := &store.ClaimedReviewRun{ProjectID: "default", IssueUID: reviewResultIssue, Attempt: 0}
		_, err := fixture.store.CompleteReviewRun(fixture.ctx, claimed, "replica-1", storepb.ReviewRun_DONE, nil,
			[]*store.IssueCommentMessage{reviewResult("default", "new", storepb.ReviewRuleType_REQUIRE_WHERE)})
		completed <- err
	}()
	waitForBackendBlockedByPID(fixture.ctx, t, fixture.db, rolloutPID)

	tasks, err := fixture.store.CreateMissingTasksTx(fixture.ctx, tx, "default", 201, []*store.TaskMessage{{
		InstanceID:  "instance-a",
		Environment: "test",
		Type:        storepb.Task_DATABASE_MIGRATE,
	}})
	require.NoError(t, err)
	require.Len(t, tasks, 1)
	require.Equal(t, int64(101), tasks[0].ID)
	require.NoError(t, tx.Commit())
	requireMaintenanceResult(t, completed)

	var comments int
	require.NoError(t, fixture.db.QueryRowContext(fixture.ctx, `
		SELECT count(*) FROM issue_comment WHERE project = 'default' AND issue_id = 301
	`).Scan(&comments))
	require.Positive(t, comments)
}
