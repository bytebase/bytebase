package store_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func seatGroup(members ...string) *storepb.GroupPayload {
	payload := &storepb.GroupPayload{}
	for _, m := range members {
		payload.Members = append(payload.Members, &storepb.GroupMember{Member: m, Role: storepb.GroupMember_MEMBER})
	}
	return payload
}

func setSeatMembers(ctx context.Context, s *store.Store, workspace string, members ...string) error {
	_, _, err := s.SetIamPolicy(ctx, &store.SetIamPolicyMessage{
		Workspace: workspace, ResourceType: storepb.Policy_WORKSPACE, Resource: common.FormatWorkspace(workspace),
		Policy: &storepb.IamPolicy{Bindings: []*storepb.Binding{{Role: "roles/workspaceMember", Members: members}}},
	})
	return err
}

func TestSeatQuotaWorkspaceIsolation(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, s, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `INSERT INTO workspace(resource_id) VALUES ('one'), ('two')`)
	require.NoError(t, err)
	const group = "team@example.com"
	for _, ws := range []string{"one", "two"} {
		_, err := s.CreateGroup(ctx, &store.GroupMessage{
			Workspace: ws, ID: ws, Email: group, Payload: seatGroup("users/" + ws + "@example.com"),
		})
		require.NoError(t, err)
	}
	_, err = s.CreateUser(ctx, &store.UserMessage{Email: "outsider@example.com"})
	require.NoError(t, err)
	var unavailable error
	s.SetCapacityResolver(true, func(_ context.Context, _ *sql.Tx, _ string, resource store.CapacityResource) (store.CapacityLimits, error) {
		require.Equal(t, store.CapacitySeats, resource)
		return store.CapacityLimits{Seats: 1}, unavailable
	})
	require.NoError(t, setSeatMembers(ctx, s, "one", "groups/"+group, "groups/one", "users/ONE@example.com",
		"serviceAccounts/service", "workloadIdentities/automation", common.AllUsers))
	require.NoError(t, setSeatMembers(ctx, s, "two", "groups/"+group, "groups/new"))
	_, err = s.CreateGroup(ctx, &store.GroupMessage{Workspace: "two", ID: "new", Payload: seatGroup("users/extra@example.com")})
	var quota *store.CapacityError
	require.ErrorAs(t, err, &quota)
	_, _, err = s.SetIamPolicy(ctx, &store.SetIamPolicyMessage{
		Workspace: "one", ResourceType: storepb.Policy_PROJECT, Resource: "projects/dev",
		Policy: &storepb.IamPolicy{Bindings: []*storepb.Binding{{Role: "roles/projectOwner", Members: []string{"users/outsider@example.com"}}}},
	})
	require.NoError(t, err)
	_, err = s.CreateUser(ctx, &store.UserMessage{Email: "one@example.com"})
	require.NoError(t, err)
	_, err = s.UpdateGroup(ctx, &store.UpdateGroupMessage{
		Workspace: "one", ID: "one", Payload: seatGroup("users/one@example.com", "users/new@example.com"),
	})
	require.ErrorAs(t, err, &quota)
	require.Equal(t, &store.CapacityError{Resource: store.CapacitySeats, Count: 1, Limit: 1, Increase: 1}, quota)
	for _, ws := range []string{"one", "two"} {
		count, err := s.CountSeatOccupyingUsers(ctx, ws)
		require.NoError(t, err)
		require.Equal(t, 1, count)
	}
	unavailable = errors.New("policy unavailable")
	require.NoError(t, setSeatMembers(ctx, s, "one", "users/swap@example.com"))
	require.ErrorIs(t, setSeatMembers(ctx, s, "one", "users/swap@example.com", "users/new@example.com"), unavailable)
	require.NoError(t, setSeatMembers(ctx, s, "one"))
}

func TestSeatQuotaPrefersGroupEmailOverLegacySCIMID(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, s, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `INSERT INTO workspace(resource_id) VALUES ('one'), ('two')`)
	require.NoError(t, err)
	const email = "ops@example.com"
	const ref = "groups/" + email
	legacy, err := s.CreateGroup(ctx, &store.GroupMessage{
		Workspace: "one", ID: email, Email: "archive@example.com",
		Payload: seatGroup("users/old1@example.com", "users/old2@example.com"),
	})
	require.NoError(t, err)
	peer, err := s.CreateGroup(ctx, &store.GroupMessage{
		Workspace: "two", Email: email, Payload: seatGroup("users/peer@example.com"),
	})
	require.NoError(t, err)
	require.Equal(t, legacy.ID, peer.Email)
	s.SetCapacityResolver(false, func(context.Context, *sql.Tx, string, store.CapacityResource) (store.CapacityLimits, error) {
		return store.CapacityLimits{Seats: 2}, nil
	})
	require.NoError(t, setSeatMembers(ctx, s, "one", ref))
	require.NoError(t, setSeatMembers(ctx, s, "two", ref))
	checkCount := func(ws string, want int) {
		t.Helper()
		count, err := s.CountSeatOccupyingUsers(ctx, ws)
		require.NoError(t, err)
		require.Equal(t, want, count)
	}
	checkCount("one", 2)
	checkCount("two", 1)

	current, err := s.CreateGroup(ctx, &store.GroupMessage{
		Workspace: "one", Email: email, Payload: seatGroup("users/current@example.com"),
	})
	require.NoError(t, err)
	require.Equal(t, legacy.ID, current.Email)
	checkCount("one", 1)
	require.NoError(t, setSeatMembers(ctx, s, "one", ref, "users/current@example.com", "users/invite@example.com"))
	var exceeded *store.CapacityError
	require.ErrorAs(t, setSeatMembers(ctx, s, "one", ref, "users/invite@example.com", "users/extra@example.com"), &exceeded)
	checkCount("one", 2)
	checkCount("two", 1)
}

func TestSeatQuotaSelfHostedAllUsersCountsOnlyActivePrincipals(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, s, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `INSERT INTO workspace(resource_id) VALUES ('ws')`)
	require.NoError(t, err)
	for _, email := range []string{"owner@example.com", "other@example.com"} {
		_, err := s.CreateUser(ctx, &store.UserMessage{Email: email})
		require.NoError(t, err)
	}
	deleted, err := s.CreateUser(ctx, &store.UserMessage{Email: "inactive@example.com"})
	require.NoError(t, err)
	deleted, err = s.DeactivateUser(ctx, deleted, &store.UpdateUserMessage{}, false)
	require.NoError(t, err)
	require.True(t, deleted.MemberDeleted)
	_, err = s.CreateGroup(ctx, &store.GroupMessage{
		Workspace: "ws", ID: "team", Payload: seatGroup(
			"users/group@example.com", "users/DIRECT@example.com", "users/inactive@example.com"),
	})
	require.NoError(t, err)
	const limit = 4
	s.SetCapacityResolver(false, func(context.Context, *sql.Tx, string, store.CapacityResource) (store.CapacityLimits, error) {
		return store.CapacityLimits{Seats: limit}, nil
	})
	members := []string{common.AllUsers, "users/owner@example.com", "users/direct@example.com", "groups/team"}
	require.NoError(t, setSeatMembers(ctx, s, "ws", members...))
	count, err := s.CountSeatOccupyingUsers(ctx, "ws")
	require.NoError(t, err)
	require.Equal(t, 2, count)
	require.NoError(t, setSeatMembers(ctx, s, "ws", append(members, "users/extra@example.com")...))
	for _, email := range []string{"direct@example.com", "group@example.com"} {
		_, err := s.CreateUser(ctx, &store.UserMessage{Email: email})
		require.NoError(t, err)
	}
	count, err = s.CountSeatOccupyingUsers(ctx, "ws")
	require.NoError(t, err)
	require.Equal(t, limit, count)
	_, err = s.CreateUser(ctx, &store.UserMessage{Email: "extra@example.com"})
	var exceeded *store.CapacityError
	require.ErrorAs(t, err, &exceeded)
}

func TestSeatQuotaConcurrentStatusChange(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, s, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `INSERT INTO workspace(resource_id) VALUES ('ws')`)
	require.NoError(t, err)
	user, err := s.CreateUser(ctx, &store.UserMessage{Email: "user@example.com", Name: "Original"})
	require.NoError(t, err)
	require.NoError(t, setSeatMembers(ctx, s, "ws", "users/user@example.com", "users/other@example.com"))
	s.SetCapacityResolver(false, func(context.Context, *sql.Tx, string, store.CapacityResource) (store.CapacityLimits, error) {
		return store.CapacityLimits{Seats: 1}, nil
	})

	deactivation, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer deactivation.Rollback()
	_, err = deactivation.ExecContext(ctx, `UPDATE principal SET deleted = TRUE WHERE id = $1`, user.ID)
	require.NoError(t, err)
	result := make(chan error, 1)
	go func() {
		_, err := s.ReactivateUser(ctx, user, &store.UpdateUserMessage{Name: new("Updated")})
		result <- err
	}()
	waitForTransactionBlock(ctx, t, db, deactivation)
	require.NoError(t, deactivation.Commit())
	var exceeded *store.CapacityError
	require.ErrorAs(t, <-result, &exceeded)
	require.Equal(t, &store.CapacityError{Resource: store.CapacitySeats, Count: 1, Increase: 1, Limit: 1}, exceeded)
	users, err := s.ListUsers(ctx, &store.FindUserMessage{ID: &user.ID, ShowDeleted: true})
	require.NoError(t, err)
	require.Len(t, users, 1)
	require.True(t, users[0].MemberDeleted)
	require.Equal(t, "Original", users[0].Name)
}

func TestSeatQuotaRestoreAcrossWorkspaces(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, s, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `INSERT INTO workspace(resource_id) VALUES ('one'), ('two')`)
	require.NoError(t, err)
	user, err := s.CreateUser(ctx, &store.UserMessage{Email: "user@example.com"})
	require.NoError(t, err)
	user, err = s.DeactivateUser(ctx, user, &store.UpdateUserMessage{}, false)
	require.NoError(t, err)
	s.SetCapacityResolver(false, func(context.Context, *sql.Tx, string, store.CapacityResource) (store.CapacityLimits, error) {
		return store.CapacityLimits{Seats: 1}, nil
	})
	require.NoError(t, setSeatMembers(ctx, s, "one", "users/user@example.com"))
	require.NoError(t, setSeatMembers(ctx, s, "two", "groups/team", "users/invite@example.com"))
	_, err = s.CreateGroup(ctx, &store.GroupMessage{Workspace: "two", ID: "team", Payload: seatGroup("users/user@example.com")})
	require.NoError(t, err)
	_, err = s.ReactivateUser(ctx, user, &store.UpdateUserMessage{})
	var quota *store.CapacityError
	require.ErrorAs(t, err, &quota)
	count, err := s.CountSeatOccupyingUsers(ctx, "one")
	require.NoError(t, err)
	require.Zero(t, count)
	require.NoError(t, setSeatMembers(ctx, s, "two", "groups/team"))
	_, err = s.ReactivateUser(ctx, user, &store.UpdateUserMessage{})
	require.NoError(t, err)
	for _, ws := range []string{"one", "two"} {
		count, err := s.CountSeatOccupyingUsers(ctx, ws)
		require.NoError(t, err)
		require.Equal(t, 1, count)
	}
}

func TestSeatQuotaConcurrentGrowth(t *testing.T) {
	t.Parallel()
	for _, saas := range []bool{true, false} {
		name := "self-hosted allUsers creation versus restore"
		if saas {
			name = "SaaS invitation versus group membership"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db, s, _ := testcontainer.NewMetadataDB(t)
			_, err := db.ExecContext(ctx, `INSERT INTO workspace(resource_id) VALUES ('ws')`)
			require.NoError(t, err)
			var writers []func() error
			if saas {
				require.NoError(t, setSeatMembers(ctx, s, "ws", "groups/team"))
				_, err := s.CreateGroup(ctx, &store.GroupMessage{Workspace: "ws", ID: "team"})
				require.NoError(t, err)
				writers = []func() error{
					func() error {
						_, err := s.PatchWorkspaceIamPolicy(ctx, &store.PatchIamPolicyMessage{
							Workspace: "ws", Member: "users/direct@example.com", Roles: []string{"roles/workspaceMember"},
						})
						return err
					},
					func() error {
						_, err := s.UpdateGroup(ctx, &store.UpdateGroupMessage{Workspace: "ws", ID: "team", Payload: seatGroup("users/group@example.com")})
						return err
					},
				}
			} else {
				require.NoError(t, setSeatMembers(ctx, s, "ws", common.AllUsers))
				user, err := s.CreateUser(ctx, &store.UserMessage{Email: "restore@example.com"})
				require.NoError(t, err)
				user, err = s.DeactivateUser(ctx, user, &store.UpdateUserMessage{}, false)
				require.NoError(t, err)
				writers = []func() error{
					func() error {
						_, err := s.CreateUser(ctx, &store.UserMessage{Email: "new@example.com"})
						return err
					},
					func() error {
						_, err := s.ReactivateUser(ctx, user, &store.UpdateUserMessage{})
						return err
					},
				}
			}
			s.SetCapacityResolver(saas, func(context.Context, *sql.Tx, string, store.CapacityResource) (store.CapacityLimits, error) {
				return store.CapacityLimits{Seats: 1}, nil
			})
			blocker, err := db.BeginTx(ctx, nil)
			require.NoError(t, err)
			defer blocker.Rollback()
			require.NoError(t, store.AcquireAdvisoryXactLockWithStringKey(ctx, blocker, store.AdvisoryLockKeySeatQuota, "ws"))
			results := make(chan error, len(writers))
			for _, write := range writers {
				go func() { results <- write() }()
			}
			waitForSeatWriters(t, db, len(writers))
			require.NoError(t, blocker.Commit())
			var successes int
			for range writers {
				err := <-results
				if err == nil {
					successes++
					continue
				}
				var quota *store.CapacityError
				require.ErrorAs(t, err, &quota)
				require.Equal(t, store.CapacitySeats, quota.Resource)
			}
			require.Equal(t, 1, successes)
			count, err := s.CountSeatOccupyingUsers(ctx, "ws")
			require.NoError(t, err)
			require.Equal(t, 1, count)
		})
	}
}

func TestSeatQuotaConcurrentRestoreAndGrant(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, s, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `INSERT INTO workspace(resource_id) VALUES ('ws')`)
	require.NoError(t, err)
	user, err := s.CreateUser(ctx, &store.UserMessage{Email: "restore@example.com"})
	require.NoError(t, err)
	user, err = s.DeactivateUser(ctx, user, &store.UpdateUserMessage{}, false)
	require.NoError(t, err)
	require.NoError(t, setSeatMembers(ctx, s, "ws", "users/admin@example.com", "groups/team"))
	_, err = s.CreateGroup(ctx, &store.GroupMessage{Workspace: "ws", ID: "team"})
	require.NoError(t, err)
	s.SetCapacityResolver(false, func(context.Context, *sql.Tx, string, store.CapacityResource) (store.CapacityLimits, error) {
		return store.CapacityLimits{Seats: 1}, nil
	})
	blocker, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer blocker.Rollback()
	require.NoError(t, store.AcquireAdvisoryXactLockWithStringKey(ctx, blocker, store.AdvisoryLockKeySeatQuota, "ws"))
	grant := make(chan error, 1)
	go func() {
		_, err := s.UpdateGroup(ctx, &store.UpdateGroupMessage{Workspace: "ws", ID: "team", Payload: seatGroup("users/restore@example.com")})
		grant <- err
	}()
	waitForSeatWriters(t, db, 1)
	restore := make(chan error, 1)
	go func() {
		_, err := s.ReactivateUser(ctx, user, &store.UpdateUserMessage{})
		restore <- err
	}()
	waitForSeatWriters(t, db, 2)
	require.NoError(t, blocker.Commit())
	require.NoError(t, <-grant)
	var quota *store.CapacityError
	require.ErrorAs(t, <-restore, &quota)
	count, err := s.CountSeatOccupyingUsers(ctx, "ws")
	require.NoError(t, err)
	require.Equal(t, 1, count)
}

func waitForSeatWriters(t *testing.T, db *sql.DB, wantSeats int) {
	t.Helper()
	require.Eventually(t, func() bool {
		var seats int
		err := db.QueryRowContext(t.Context(), `SELECT count(*)
			FROM pg_locks WHERE locktype = 'advisory' AND NOT granted
			AND classid = $1 AND objid = hashtext('ws')::oid
			AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`,
			int64(store.AdvisoryLockKeySeatQuota)).Scan(&seats)
		return err == nil && seats == wantSeats
	}, 10*time.Second, 10*time.Millisecond)
}

// A write under WithoutCommit saves nothing, and still reports what it breaks.
func TestWithoutCommitOnlyChecks(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, s, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace(resource_id) VALUES ('one');
		INSERT INTO setting(workspace, name, value) VALUES ('one', 'SYSTEM', '{"authSecret": "secret"}');
		INSERT INTO principal(name, email, password_hash) VALUES ('A', 'a@example.com', ''), ('B', 'b@example.com', '');
		INSERT INTO instance(resource_id, workspace, metadata) VALUES ('pg', 'one', '{"title": "Old"}');`)
	require.NoError(t, err)
	seats := 10
	s.SetCapacityResolver(true, func(context.Context, *sql.Tx, string, store.CapacityResource) (store.CapacityLimits, error) {
		return store.CapacityLimits{Seats: seats, Instances: 10}, nil
	})
	require.NoError(t, setSeatMembers(ctx, s, "one", "users/a@example.com"))
	_, err = s.CreateGroup(ctx, &store.GroupMessage{Workspace: "one", ID: "team", Title: "Old", Payload: seatGroup()})
	require.NoError(t, err)
	user, err := s.GetUserByEmail(ctx, "b@example.com")
	require.NoError(t, err)

	stored := func() (all string) {
		require.NoError(t, db.QueryRowContext(ctx, `SELECT
			(SELECT jsonb_agg(to_jsonb(i) ORDER BY resource_id) FROM instance i)::text ||
			(SELECT jsonb_agg(to_jsonb(g) ORDER BY id) FROM user_group g)::text ||
			(SELECT jsonb_agg(to_jsonb(p) ORDER BY email) FROM principal p)::text ||
			(SELECT jsonb_agg(to_jsonb(p) ORDER BY resource_type, resource, type) FROM policy p)::text`).Scan(&all))
		return all
	}
	before := stored()
	checking := store.WithoutCommit(ctx)
	metadata := func(title string) *storepb.Instance {
		return &storepb.Instance{Title: title, DataSources: []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}}}
	}
	writes := map[string]func() error{
		"create an instance": func() error {
			_, err := s.CreateInstance(checking, &store.InstanceMessage{Workspace: "one", ResourceID: "new", Metadata: metadata("New")})
			return err
		},
		"update an instance": func() error {
			_, err := s.UpdateInstance(checking, &store.UpdateInstanceMessage{Workspace: "one", ResourceID: new("pg"), Metadata: metadata("New")})
			return err
		},
		"create a group": func() error {
			_, err := s.CreateGroup(checking, &store.GroupMessage{Workspace: "one", ID: "new", Payload: seatGroup()})
			return err
		},
		"update a group": func() error {
			_, err := s.UpdateGroup(checking, &store.UpdateGroupMessage{Workspace: "one", ID: "team", Title: new("New")})
			return err
		},
		"delete a group": func() error { return s.DeleteGroup(checking, "one", "team") },
		"deactivate a user": func() error {
			_, err := s.DeactivateUser(checking, user, &store.UpdateUserMessage{}, false)
			return err
		},
		"set a policy": func() error { return setSeatMembers(checking, s, "one", "users/a@example.com", "users/b@example.com") },
	}
	for name, write := range writes {
		require.ErrorIs(t, write(), store.ErrNotCommitted, name)
		require.Equal(t, before, stored(), name)
	}
	seats = 1
	var quota *store.CapacityError
	require.ErrorAs(t, writes["set a policy"](), &quota)
}
