package directorysync

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/config"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestUpdateUserActiveState(t *testing.T) {
	ctx := t.Context()
	_, stores, _ := testcontainer.NewMetadataDB(t)
	stale, err := stores.CreateUser(ctx, &store.UserMessage{
		Name: "Member", Email: "member@example.com", PasswordHash: "unused", Profile: &storepb.UserProfile{},
	})
	require.NoError(t, err)
	s := NewService(stores, nil, nil, &config.Profile{})

	for _, tt := range []struct {
		name        string
		active      *bool
		wantDeleted bool
	}{
		{"deactivated", new(false), true},
		// The caller still holds the user as active; an omitted state must not undo
		// the deactivation.
		{"renamed only", nil, true},
		{"reactivated", new(true), false},
	} {
		_, err := s.updateUser(ctx, stale, stale.Email, &store.UpdateUserMessage{Name: &tt.name}, tt.active)
		require.NoError(t, err)
		got, err := stores.GetUserByEmail(ctx, stale.Email)
		require.NoError(t, err)
		require.Equal(t, tt.name, got.Name)
		require.Equal(t, tt.wantDeleted, got.MemberDeleted, tt.name)
	}
}
