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
	deleted, err = s.UpdateUser(ctx, deleted, &store.UpdateUserMessage{Delete: new(true)})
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
	s.SetCapacityResolver(true, func(context.Context, *sql.Tx, string, store.CapacityResource) (store.CapacityLimits, error) {
		return store.CapacityLimits{Seats: 1}, nil
	})

	deactivation, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer deactivation.Rollback()
	_, err = deactivation.ExecContext(ctx, `UPDATE principal SET deleted = TRUE WHERE id = $1`, user.ID)
	require.NoError(t, err)
	result := make(chan error, 1)
	go func() {
		_, err := s.UpdateUser(ctx, user, &store.UpdateUserMessage{Name: new("Updated"), Delete: new(false)})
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
	_, err := db.ExecContext(ctx, `INSERT INTO workspace(resource_id) VALUES ('one'), ('two'), ('three')`)
	require.NoError(t, err)
	user, err := s.CreateUser(ctx, &store.UserMessage{Email: "user@example.com"})
	require.NoError(t, err)
	user, err = s.UpdateUser(ctx, user, &store.UpdateUserMessage{Delete: new(true)})
	require.NoError(t, err)
	s.SetCapacityResolver(true, func(context.Context, *sql.Tx, string, store.CapacityResource) (store.CapacityLimits, error) {
		return store.CapacityLimits{Seats: 1}, nil
	})
	require.NoError(t, setSeatMembers(ctx, s, "one", "users/user@example.com"))
	require.NoError(t, setSeatMembers(ctx, s, "two", "groups/team", "users/invite@example.com"))
	_, err = s.CreateGroup(ctx, &store.GroupMessage{Workspace: "two", ID: "team", Payload: seatGroup("users/user@example.com")})
	require.NoError(t, err)
	_, err = s.RestoreUserWithMembership(ctx, user, "three")
	var quota *store.CapacityError
	require.ErrorAs(t, err, &quota)
	grant, err := s.GetWorkspaceIamPolicy(ctx, "three")
	require.NoError(t, err)
	require.Empty(t, grant.Policy.Bindings)
	count, err := s.CountSeatOccupyingUsers(ctx, "one")
	require.NoError(t, err)
	require.Zero(t, count)
	require.NoError(t, setSeatMembers(ctx, s, "two", "groups/team"))
	_, err = s.UpdateUser(ctx, user, &store.UpdateUserMessage{Delete: new(false)})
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
				user, err = s.UpdateUser(ctx, user, &store.UpdateUserMessage{Delete: new(true)})
				require.NoError(t, err)
				writers = []func() error{
					func() error {
						_, err := s.CreateUser(ctx, &store.UserMessage{Email: "new@example.com"})
						return err
					},
					func() error {
						_, err := s.UpdateUser(ctx, user, &store.UpdateUserMessage{Delete: new(false)})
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
			waitForSeatWriters(t, db, len(writers), 0)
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
	user, err = s.UpdateUser(ctx, user, &store.UpdateUserMessage{Delete: new(true)})
	require.NoError(t, err)
	require.NoError(t, setSeatMembers(ctx, s, "ws", "users/admin@example.com", "groups/team"))
	_, err = s.CreateGroup(ctx, &store.GroupMessage{Workspace: "ws", ID: "team"})
	require.NoError(t, err)
	s.SetCapacityResolver(true, func(context.Context, *sql.Tx, string, store.CapacityResource) (store.CapacityLimits, error) {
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
	waitForSeatWriters(t, db, 1, 0)
	restore := make(chan error, 1)
	go func() {
		_, err := s.UpdateUser(ctx, user, &store.UpdateUserMessage{Delete: new(false)})
		restore <- err
	}()
	waitForSeatWriters(t, db, 1, 1)
	require.NoError(t, blocker.Commit())
	require.NoError(t, <-grant)
	var quota *store.CapacityError
	require.ErrorAs(t, <-restore, &quota)
	count, err := s.CountSeatOccupyingUsers(ctx, "ws")
	require.NoError(t, err)
	require.Equal(t, 1, count)
}

func waitForSeatWriters(t *testing.T, db *sql.DB, wantSeats, wantPrincipals int) {
	t.Helper()
	require.Eventually(t, func() bool {
		var seats, principals int
		err := db.QueryRowContext(t.Context(), `SELECT
				count(*) FILTER (WHERE classid = $1 AND objid = hashtext('ws')::oid),
				count(*) FILTER (WHERE classid = 0 AND objid = $2)
			FROM pg_locks WHERE locktype = 'advisory' AND NOT granted
			AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`,
			int64(store.AdvisoryLockKeySeatQuota), int64(store.AdvisoryLockKeyPrincipalMembership)).Scan(&seats, &principals)
		return err == nil && seats == wantSeats && principals == wantPrincipals
	}, 10*time.Second, 10*time.Millisecond)
}
