package directorysync

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	v1api "github.com/bytebase/bytebase/backend/api/v1"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

func TestSCIMGroupDeleteExposingLegacyIDExceedsSeatLimit(t *testing.T) {
	ctx := context.WithValue(t.Context(), common.WorkspaceIDContextKey, "ws")
	_, stores, _ := testcontainer.NewMetadataDB(t)
	e := newSCIMServer(t, stores, "ws", false)
	// Removing the email match would redirect the IAM binding to the larger legacy group.
	legacy, err := stores.CreateGroup(ctx, &store.GroupMessage{
		Workspace: "ws", ID: "ops@example.com", Email: "archive@example.com",
		Payload: &storepb.GroupPayload{Members: []*storepb.GroupMember{
			{Member: "users/first@example.com"}, {Member: "users/second@example.com"},
		}},
	})
	require.NoError(t, err)
	current, err := stores.CreateGroup(ctx, &store.GroupMessage{
		Workspace: "ws", Email: legacy.ID,
		Payload: &storepb.GroupPayload{Members: []*storepb.GroupMember{
			{Member: "users/owner@example.com", Role: storepb.GroupMember_OWNER},
		}},
	})
	require.NoError(t, err)
	name := common.FormatGroupEmail(current.Email)
	_, _, err = stores.SetIamPolicy(ctx, &store.SetIamPolicyMessage{
		Workspace: "ws", ResourceType: storepb.Policy_WORKSPACE, Resource: "workspaces/ws",
		Policy: &storepb.IamPolicy{Bindings: []*storepb.Binding{{
			Role: "roles/workspaceMember", Members: []string{name},
		}}},
	})
	require.NoError(t, err)
	stores.SetCapacityResolver(false, func(context.Context, *sql.Tx, string, store.CapacityResource) (store.CapacityLimits, error) {
		return store.CapacityLimits{Seats: 1}, nil
	})

	ctx = context.WithValue(ctx, common.UserContextKey, &store.UserMessage{Email: "owner@example.com"})
	_, err = v1api.NewGroupService(stores, nil, nil).DeleteGroup(ctx, connect.NewRequest(&v1pb.DeleteGroupRequest{Name: name}))
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))

	req := httptest.NewRequest(http.MethodDelete, "/workspaces/ws/Groups/"+current.Email, nil)
	req.Header.Set("Authorization", "Bearer "+scimTestToken)
	res := httptest.NewRecorder()
	e.ServeHTTP(res, req)
	require.Equal(t, http.StatusConflict, res.Code, "%s", res.Body.String())
	count, err := stores.CountSeatOccupyingUsers(ctx, "ws")
	require.NoError(t, err)
	require.Equal(t, 1, count)
}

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
