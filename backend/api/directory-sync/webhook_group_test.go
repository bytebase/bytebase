package directorysync

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/common/testcontainer"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestRejectedPathlessGroupReplacePreservesCache(t *testing.T) {
	ctx := t.Context()
	_, stores, _ := testcontainer.NewMetadataDBWithCache(t, true)
	e := newSCIMServer(t, stores, "ws", false)
	user, err := stores.CreateUser(ctx, &store.UserMessage{Email: "new@example.com"})
	require.NoError(t, err)
	group, err := stores.CreateGroup(ctx, &store.GroupMessage{
		Workspace: "ws", ID: "team", Email: "team@example.com", Payload: &storepb.GroupPayload{Source: entraIDSource},
	})
	require.NoError(t, err)
	_, _, err = stores.SetIamPolicy(ctx, &store.SetIamPolicyMessage{
		Workspace: "ws", ResourceType: storepb.Policy_WORKSPACE, Resource: "workspaces/ws",
		Policy: &storepb.IamPolicy{Bindings: []*storepb.Binding{{
			Role: "roles/workspaceMember", Members: []string{"users/owner@example.com", "groups/team@example.com"},
		}}},
	})
	require.NoError(t, err)
	stores.SetCapacityResolver(false, func(context.Context, *sql.Tx, string, store.CapacityResource) (store.CapacityLimits, error) {
		return store.CapacityLimits{Seats: 1}, nil
	})

	before := proto.CloneOf(group.Payload)
	body := fmt.Sprintf(`{"Operations":[{"op":"replace","value":{"members":[{"value":"%d"}]}}]}`, user.ID)
	req := httptest.NewRequest(http.MethodPatch, "/workspaces/ws/Groups/team@example.com", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+scimTestToken)
	req.Header.Set("User-Agent", "Okta SCIM Client")
	res := httptest.NewRecorder()
	e.ServeHTTP(res, req)
	require.Equal(t, http.StatusConflict, res.Code, "%s", res.Body.String())

	cached, err := stores.GetGroup(ctx, &store.FindGroupMessage{Workspace: "ws", Email: &group.Email})
	require.NoError(t, err)
	require.True(t, proto.Equal(before, cached.Payload), "cached group changed: %v", cached.Payload)
	stored, err := stores.GetGroup(ctx, &store.FindGroupMessage{Workspace: "ws", ID: &group.ID})
	require.NoError(t, err)
	require.True(t, proto.Equal(before, stored.Payload), "stored group changed: %v", stored.Payload)
}
