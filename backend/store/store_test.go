package store_test

import (
	"context"
	"slices"
	"testing"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

const (
	replicaWorkspace = "replica"
	replicaEmail     = "replica@example.com"
)

var replicaMember = common.FormatUserEmail(replicaEmail)

// replicaChanges write the rows that access checks read. seen reports whether a
// read through the given store returns the change.
var replicaChanges = []struct {
	name  string
	apply func(ctx context.Context, t *testing.T, writer *store.Store)
	seen  func(ctx context.Context, reader *store.Store) (bool, error)
}{
	{
		name: "user password",
		apply: func(ctx context.Context, t *testing.T, writer *store.Store) {
			user, err := writer.GetUserByEmail(ctx, replicaEmail)
			require.NoError(t, err)
			_, err = writer.UpdateUser(ctx, user, &store.UpdateUserMessage{PasswordHash: new("new-hash")})
			require.NoError(t, err)
		},
		seen: func(ctx context.Context, reader *store.Store) (bool, error) {
			user, err := reader.GetUserByEmail(ctx, replicaEmail)
			if err != nil {
				return false, err
			}
			return user != nil && user.PasswordHash == "new-hash", nil
		},
	},
	{
		name: "password sign-in setting",
		apply: func(ctx context.Context, t *testing.T, writer *store.Store) {
			setDisallowPasswordSignin(ctx, t, writer, false)
		},
		seen: func(ctx context.Context, reader *store.Store) (bool, error) {
			profile, err := reader.GetWorkspaceProfileSetting(ctx, replicaWorkspace)
			if err != nil {
				return false, err
			}
			return !profile.DisallowPasswordSignin, nil
		},
	},
	{
		name: "workspace role",
		apply: func(ctx context.Context, t *testing.T, writer *store.Store) {
			_, err := writer.PatchWorkspaceIamPolicy(ctx, &store.PatchIamPolicyMessage{
				Workspace: replicaWorkspace,
				Member:    replicaMember,
				Roles:     []string{"roles/workspaceMember"},
			})
			require.NoError(t, err)
		},
		seen: func(ctx context.Context, reader *store.Store) (bool, error) {
			policy, err := reader.GetWorkspaceIamPolicy(ctx, replicaWorkspace)
			if err != nil {
				return false, err
			}
			return hasMember(policy.Policy, replicaMember), nil
		},
	},
}

// Replicas share one database, so a replica that already read a row must see
// another replica's change to it on its next read.
func TestReplicaSeesAnotherReplicasWritesAtOnce(t *testing.T) {
	t.Parallel()
	fixture := newStorePostgresFixture(t, "")
	ctx, writer := fixture.ctx, fixture.store
	reader, err := store.New(ctx, fixture.pgURL)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, reader.Close()) })

	_, err = writer.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: replicaWorkspace}, "admin@example.com")
	require.NoError(t, err)
	setDisallowPasswordSignin(ctx, t, writer, true)
	_, err = writer.CreateUser(ctx, &store.UserMessage{
		Email:        replicaEmail,
		Name:         replicaEmail,
		PasswordHash: "old-hash",
	})
	require.NoError(t, err)

	for _, change := range replicaChanges {
		seen, err := change.seen(ctx, reader)
		require.NoError(t, err)
		require.False(t, seen, change.name)
		change.apply(ctx, t, writer)
		seen, err = change.seen(ctx, reader)
		require.NoError(t, err)
		require.True(t, seen, change.name)
	}
}

func hasMember(policy *storepb.IamPolicy, member string) bool {
	for _, binding := range policy.Bindings {
		if slices.Contains(binding.Members, member) {
			return true
		}
	}
	return false
}

func setDisallowPasswordSignin(ctx context.Context, t *testing.T, s *store.Store, disallow bool) {
	t.Helper()
	_, err := s.UpdateSettingAtomic(ctx, replicaWorkspace, storepb.SettingName_WORKSPACE_PROFILE,
		func(current proto.Message) (proto.Message, error) {
			profile, ok := current.(*storepb.WorkspaceProfileSetting)
			if !ok {
				return nil, errors.Errorf("unexpected type %T", current)
			}
			profile.DisallowPasswordSignin = disallow
			return profile, nil
		}, nil)
	require.NoError(t, err)
}
