package directorysync

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestRejectedSCIMReactivationPreservesCache(t *testing.T) {
	ctx := t.Context()
	db, stores, _ := testcontainer.NewMetadataDBWithCache(t, true)
	_, err := db.ExecContext(ctx, `INSERT INTO workspace(resource_id) VALUES ('ws')`)
	require.NoError(t, err)
	user, err := stores.CreateUser(ctx, &store.UserMessage{Email: "sync@example.com"})
	require.NoError(t, err)
	_, err = stores.UpdateUser(ctx, user, &store.UpdateUserMessage{Delete: new(true)})
	require.NoError(t, err)
	_, _, err = stores.SetIamPolicy(ctx, &store.SetIamPolicyMessage{
		Workspace: "ws", ResourceType: storepb.Policy_WORKSPACE, Resource: common.FormatWorkspace("ws"),
		Policy: &storepb.IamPolicy{Bindings: []*storepb.Binding{{
			Role: common.FormatRole(store.WorkspaceMemberRole), Members: []string{"users/owner@example.com", common.FormatUserEmail(user.Email)},
		}}},
	})
	require.NoError(t, err)
	e := echo.New()
	NewService(stores, nil, nil).registerRoutes(e.Group(""))
	for _, tc := range []struct {
		err    error
		status int
	}{
		{nil, http.StatusConflict},
		{enterprise.ErrPolicyUnavailable, http.StatusServiceUnavailable},
	} {
		stores.SetCapacityResolver(false, func(context.Context, *sql.Tx, string, store.CapacityResource) (store.CapacityLimits, error) {
			return store.CapacityLimits{Seats: 1}, tc.err
		})
		body := `{"userName":"sync@example.com","active":true}`
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/workspaces/ws/Users", strings.NewReader(body))
		res := httptest.NewRecorder()
		e.ServeHTTP(res, req)
		require.Equal(t, tc.status, res.Code, "%s", res.Body.String())
		cached, err := stores.GetUserByEmail(ctx, user.Email)
		require.NoError(t, err)
		require.True(t, cached.MemberDeleted)
		require.Empty(t, cached.Profile.Source)
	}
	users, err := stores.ListUsers(ctx, &store.FindUserMessage{Email: &user.Email, ShowDeleted: true})
	require.NoError(t, err)
	require.Len(t, users, 1)
	require.True(t, users[0].MemberDeleted)
	require.Empty(t, users[0].Profile.Source)
}

func TestSCIMProfileUpdateDoesNotLockMembership(t *testing.T) {
	ctx := t.Context()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	user, err := stores.CreateUser(ctx, &store.UserMessage{Email: "sync@example.com"})
	require.NoError(t, err)
	stores.SetCapacityResolver(true, func(context.Context, *sql.Tx, string, store.CapacityResource) (store.CapacityLimits, error) {
		return store.CapacityLimits{Seats: 1}, nil
	})
	blocker, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer blocker.Rollback()
	require.NoError(t, store.AcquireAdvisoryXactLock(ctx, blocker, store.AdvisoryLockKeyPrincipalMembership))

	e := echo.New()
	NewService(stores, nil, nil).registerRoutes(e.Group(""))
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	body := `{"userName":"sync@example.com","active":true,"displayName":"Updated"}`
	req := httptest.NewRequestWithContext(ctx, http.MethodPut, fmt.Sprintf("/workspaces/ws/Users/%d", user.ID), strings.NewReader(body))
	res := httptest.NewRecorder()
	e.ServeHTTP(res, req)
	require.Equal(t, http.StatusOK, res.Code, "%s", res.Body.String())
	updated, err := stores.GetUserByID(ctx, user.ID)
	require.NoError(t, err)
	require.Equal(t, "Updated", updated.Name)
}
