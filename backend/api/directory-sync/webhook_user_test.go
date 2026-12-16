package directorysync

import (
	"context"
	"database/sql"
	"encoding/json"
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
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestInactiveSCIMUserAtCapacity(t *testing.T) {
	ctx := t.Context()
	db, stores, _ := testcontainer.NewMetadataDBWithCache(t, true)
	_, err := db.ExecContext(ctx, `INSERT INTO workspace(resource_id) VALUES ('ws')`)
	require.NoError(t, err)
	owner, err := stores.CreateUser(ctx, &store.UserMessage{Email: "owner@example.com"})
	require.NoError(t, err)
	_, _, err = stores.SetIamPolicy(ctx, &store.SetIamPolicyMessage{
		Workspace: "ws", ResourceType: storepb.Policy_WORKSPACE, Resource: common.FormatWorkspace("ws"),
		Policy: &storepb.IamPolicy{Bindings: []*storepb.Binding{{
			Role: common.FormatRole(store.WorkspaceMemberRole), Members: []string{common.AllUsers},
		}}},
	})
	require.NoError(t, err)
	stores.SetCapacityResolver(false, func(context.Context, *sql.Tx, string, store.CapacityResource) (store.CapacityLimits, error) {
		return store.CapacityLimits{Seats: 1}, nil
	})

	e := echo.New()
	NewService(stores, nil, nil).registerUserRoutes(e.Group(""))
	provision := func(active bool, status int) SCIMUser {
		t.Helper()
		body := fmt.Sprintf(`{"userName":"sync@example.com","active":%t}`, active)
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/workspaces/ws/Users", strings.NewReader(body))
		res := httptest.NewRecorder()
		e.ServeHTTP(res, req)
		require.Equal(t, status, res.Code, "%s", res.Body.String())
		var user SCIMUser
		if status == http.StatusCreated {
			require.NoError(t, json.Unmarshal(res.Body.Bytes(), &user))
			require.Equal(t, active, user.Active)
		}
		return user
	}
	created := provision(false, http.StatusCreated)
	require.NotEmpty(t, created.ID)
	cached, err := stores.GetUserByEmail(ctx, created.UserName)
	require.NoError(t, err)
	require.True(t, cached.MemberDeleted)
	provision(true, http.StatusConflict)
	users, err := stores.ListUsers(ctx, &store.FindUserMessage{Email: &created.UserName, ShowDeleted: true})
	require.NoError(t, err)
	require.Len(t, users, 1)
	require.True(t, users[0].MemberDeleted)
	_, err = stores.UpdateUser(ctx, owner, &store.UpdateUserMessage{Delete: new(true)})
	require.NoError(t, err)
	restored := provision(true, http.StatusCreated)
	require.Equal(t, created.ID, restored.ID)
}

func TestSCIMProvisionWithoutActive(t *testing.T) {
	ctx := t.Context()
	_, stores, _ := testcontainer.NewMetadataDB(t)
	e := echo.New()
	NewService(stores, nil, nil).registerUserRoutes(e.Group(""))
	provision := func() SCIMUser {
		t.Helper()
		body := `{"userName":"member@example.com","displayName":"Updated"}`
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/workspaces/ws/Users", strings.NewReader(body))
		res := httptest.NewRecorder()
		e.ServeHTTP(res, req)
		require.Equal(t, http.StatusCreated, res.Code, "%s", res.Body.String())
		var user SCIMUser
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &user))
		return user
	}
	created := provision()
	require.True(t, created.Active)
	user, err := stores.GetUserByEmail(ctx, created.UserName)
	require.NoError(t, err)
	_, err = stores.UpdateUser(ctx, user, &store.UpdateUserMessage{Delete: new(true)})
	require.NoError(t, err)
	require.False(t, provision().Active)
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
	NewService(stores, nil, nil).registerUserRoutes(e.Group(""))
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
