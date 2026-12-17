package store_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common/testcontainer"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestPatchGroupMembershipsConcurrentClaims(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, s, _ := testcontainer.NewMetadataDBWithCache(t, true)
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
	waitForSeatWriters(t, db, len(members), 0)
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
