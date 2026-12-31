package store_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common/testcontainer"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestPatchGroupMembershipsConcurrentClaims(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, s, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `INSERT INTO workspace(resource_id) VALUES ('ws'), ('other')`)
	require.NoError(t, err)
	for _, workspace := range []string{"ws", "other"} {
		_, err := s.CreateGroup(ctx, &store.GroupMessage{Workspace: workspace, ID: workspace, Email: "team@example.com"})
		require.NoError(t, err)
		require.NoError(t, setSeatMembers(ctx, s, workspace, "groups/team@example.com"))
	}
	s.SetCapacityResolver(true, func(context.Context, *sql.Tx, string, store.CapacityResource) (store.CapacityLimits, error) {
		return store.CapacityLimits{Seats: 2}, nil
	})
	blocker, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer blocker.Rollback()
	require.NoError(t, store.AcquireAdvisoryXactLockWithStringKey(ctx, blocker, store.AdvisoryLockKeySeatQuota, "ws"))
	members := []string{"users/alice@example.com", "users/bob@example.com"}
	results := make(chan error, len(members))
	for _, member := range members {
		go func() {
			err := s.PatchGroupMemberships(ctx, "ws", func(groups []*store.GroupMessage) []*store.UpdateGroupMessage {
				group := groups[0]
				group.Payload.Members = append(group.Payload.Members, &storepb.GroupMember{Member: member, Role: storepb.GroupMember_MEMBER})
				return []*store.UpdateGroupMessage{{Workspace: group.Workspace, ID: group.ID, Payload: group.Payload}}
			})
			results <- err
		}()
	}
	waitForSeatWriters(t, db, len(members))
	require.NoError(t, blocker.Commit())
	for range members {
		require.NoError(t, <-results)
	}
	for workspace, want := range map[string]int{"ws": 2, "other": 0} {
		count, err := s.CountSeatOccupyingUsers(ctx, workspace)
		require.NoError(t, err)
		require.Equal(t, want, count, workspace)
		group, err := s.GetGroupByName(ctx, workspace, "groups/team@example.com")
		require.NoError(t, err)
		require.NotNil(t, group)
		require.Len(t, group.Payload.Members, want)
	}
}

// Two writes at once each take away one of the last two admins, and one stays.
func TestWritesKeepAWorkspaceAdmin(t *testing.T) {
	t.Parallel()
	policy := func(members ...string) *storepb.IamPolicy {
		return &storepb.IamPolicy{Bindings: []*storepb.Binding{{Role: "roles/workspaceAdmin", Members: members}}}
	}
	setPolicy := func(ctx context.Context, s *store.Store, members ...string) error {
		_, _, err := s.SetIamPolicy(ctx, &store.SetIamPolicyMessage{Workspace: "ws", ResourceType: storepb.Policy_WORKSPACE, Resource: "workspaces/ws", Policy: policy(members...), KeepAdmin: true})
		return err
	}
	deactivate := func(ctx context.Context, s *store.Store, email string) error {
		user, err := s.GetUserByEmail(ctx, email)
		if err != nil {
			return err
		}
		_, err = s.DeactivateUser(ctx, user, &store.UpdateUserMessage{KeepAdminIn: "ws"}, false)
		return err
	}
	emptyGroup := func(ctx context.Context, s *store.Store) error {
		_, err := s.UpdateGroup(ctx, &store.UpdateGroupMessage{Workspace: "ws", ID: "a", Payload: &storepb.GroupPayload{}, KeepAdmin: true})
		return err
	}
	deleteGroup := func(ctx context.Context, s *store.Store) error { return s.DeleteGroupKeepingAdmin(ctx, "ws", "b") }
	for _, tc := range []struct {
		name          string
		first, second func(context.Context, *store.Store) error
	}{
		{"two groups", emptyGroup, deleteGroup},
		{"a group and the policy", deleteGroup, func(ctx context.Context, s *store.Store) error { return setPolicy(ctx, s, "groups/b") }},
		{"the policy and a group", func(ctx context.Context, s *store.Store) error { return setPolicy(ctx, s, "groups/b") }, deleteGroup},
		{"a group and a user", deleteGroup, func(ctx context.Context, s *store.Store) error { return deactivate(ctx, s, "alice@example.com") }},
		{"a user and a group", func(ctx context.Context, s *store.Store) error { return deactivate(ctx, s, "alice@example.com") }, deleteGroup},
		{"two users", func(ctx context.Context, s *store.Store) error { return deactivate(ctx, s, "alice@example.com") }, func(ctx context.Context, s *store.Store) error { return deactivate(ctx, s, "bob@example.com") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db, s, _ := testcontainer.NewMetadataDB(t)
			// Of the admins, one is deactivated, one has expired, one is spelled
			// in another case than IAM matches, and one is another workspace's.
			_, err := db.ExecContext(ctx, `
				INSERT INTO workspace(resource_id) VALUES ('ws'), ('other');
				INSERT INTO principal (name, email, password_hash, deleted) VALUES
					('Alice', 'alice@example.com', 'x', false), ('Bob', 'bob@example.com', 'x', false), ('Carol', 'carol@example.com', 'x', false), ('Dave', 'dave@example.com', 'x', false), ('Gone', 'gone@example.com', 'x', true);
				INSERT INTO user_group (workspace, id, email, name, payload) VALUES
					('ws', 'a', 'a@example.com', 'A', '{"members": [{"member": "users/alice@example.com", "role": "OWNER"}]}'),
					('ws', 'b', NULL, 'B', '{"members": [{"member": "users/bob@example.com", "role": "OWNER"}]}'),
					('ws', 'rest', NULL, 'Rest', '{"members": [{"member": "users/gone@example.com", "role": "OWNER"}, {"member": "users/Dave@example.com", "role": "MEMBER"}]}'),
					('other', 'far', NULL, 'Far', '{"members": [{"member": "users/carol@example.com", "role": "OWNER"}]}');
				INSERT INTO policy (workspace, resource_type, resource, type, payload) VALUES
					('ws', 'WORKSPACE', 'workspaces/ws', 'IAM', '{"bindings": [
						{"role": "roles/workspaceAdmin", "members": ["groups/a@example.com", "groups/b", "groups/rest"]},
						{"role": "roles/workspaceAdmin", "members": ["users/carol@example.com"], "condition": {"expression": "request.time < timestamp(\"2020-01-01T00:00:00Z\")"}},
						{"role": "roles/workspaceMember", "members": ["users/carol@example.com"]}]}'),
					('other', 'WORKSPACE', 'workspaces/other', 'IAM', '{"bindings": [{"role": "roles/workspaceAdmin", "members": ["groups/far"]}]}')`)
			require.NoError(t, err)
			s.SetCapacityResolver(false, func(context.Context, *sql.Tx, string, store.CapacityResource) (store.CapacityLimits, error) {
				return store.CapacityLimits{Seats: 10}, nil
			})

			blocker, err := db.BeginTx(ctx, nil)
			require.NoError(t, err)
			defer blocker.Rollback()
			require.NoError(t, store.AcquireAdvisoryXactLockWithStringKey(ctx, blocker, store.AdvisoryLockKeySeatQuota, "ws"))
			first, second := make(chan error, 1), make(chan error, 1)
			go func() { first <- tc.first(ctx, s) }()
			waitForLocked(t, db, 1)
			go func() { second <- tc.second(ctx, s) }()
			waitForLocked(t, db, 2)
			require.NoError(t, blocker.Commit())
			require.NoError(t, <-first)
			require.ErrorIs(t, <-second, store.ErrNoAdminLeft)

			_, err = s.UpdateGroup(ctx, &store.UpdateGroupMessage{Workspace: "ws", ID: "rest", Payload: &storepb.GroupPayload{}, KeepAdmin: true})
			require.NoError(t, err, "an admin is left")
			require.NoError(t, s.DeleteGroup(ctx, "other", "far"), "a caller that does not ask is not refused")
		})
	}
}

// waitForLocked waits until want queries wait for any lock.
func waitForLocked(t *testing.T, db *sql.DB, want int) {
	t.Helper()
	require.Eventually(t, func() bool {
		var waiting int
		err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting)
		return err == nil && waiting == want
	}, 10*time.Second, 10*time.Millisecond)
}
