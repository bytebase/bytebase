package directorysync

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestSCIMEmailChange(t *testing.T) {
	const (
		workspaceID = "ws-test"
		token       = "7a1b9f30-1111-4000-8000-abcdefabcdef"
		oldEmail    = "old@example.com"
		newEmail    = "new@example.com"
		takenEmail  = "taken@example.com"
	)
	patchOp := func(path, value string) string {
		return fmt.Sprintf(`{"op":"replace","path":%q,"value":%s}`, path, value)
	}
	patch := func(ops ...string) string {
		return fmt.Sprintf(`{"Operations":[%s]}`, strings.Join(ops, ","))
	}
	put := func(email string, active bool) string {
		return fmt.Sprintf(`{"userName":%q,"displayName":"Renamed","active":%t}`, email, active)
	}

	for _, tt := range []struct {
		name       string
		method     string
		body       string
		wantStatus int
		// wantEmail is where the user is found afterwards.
		wantEmail   string
		wantName    string
		wantDeleted bool
	}{
		{"PUT", http.MethodPut, put("New@example.com", true), http.StatusOK, newEmail, "Renamed", false},
		{"PUT same email", http.MethodPut, put(oldEmail, true), http.StatusOK, oldEmail, "Renamed", false},
		{"PATCH path", http.MethodPatch, patch(patchOp("userName", `"new@example.com"`)), http.StatusOK, newEmail, "Member", false},
		{"PATCH resource", http.MethodPatch, patch(`{"op":"replace","value":{"userName":"new@example.com","displayName":"Renamed"}}`), http.StatusOK, newEmail, "Renamed", false},
		{"PUT taken", http.MethodPut, put(takenEmail, true), http.StatusConflict, oldEmail, "Renamed", false},
		{"PATCH taken", http.MethodPatch, patch(patchOp("userName", `"taken@example.com"`)), http.StatusConflict, oldEmail, "Member", false},
		{"deactivate and rename", http.MethodPut, put(newEmail, false), http.StatusOK, newEmail, "Renamed", true},
		{"deactivate with taken email", http.MethodPatch, patch(patchOp("userName", `"taken@example.com"`), patchOp("active", "false")), http.StatusConflict, oldEmail, "Member", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			_, stores, _ := testcontainer.NewMetadataDB(t)
			createUser := func(email string) *store.UserMessage {
				user, err := stores.CreateUser(ctx, &store.UserMessage{
					Name: "Member", Email: email, PasswordHash: "unused", Profile: &storepb.UserProfile{},
				})
				require.NoError(t, err)
				return user
			}
			user, other := createUser(oldEmail), createUser(takenEmail)
			_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{
				ResourceID: workspaceID, Payload: &storepb.WorkspacePayload{},
			}, user.Email)
			require.NoError(t, err)
			_, err = stores.UpsertSetting(ctx, &store.SettingMessage{
				Name: storepb.SettingName_WORKSPACE_PROFILE, Workspace: workspaceID,
				Value: &storepb.WorkspaceProfileSetting{DirectorySyncTokenHash: common.HashDirectorySyncToken(token)},
			})
			require.NoError(t, err)
			licenses, err := enterprise.NewLicenseService(common.ReleaseModeDev, stores, false, "")
			require.NoError(t, err)
			require.NoError(t, licenses.StoreLicense(ctx, workspaceID, devEnterpriseLicense))

			e := echo.New()
			NewService(stores, licenses, nil, &config.Profile{}).RegisterDirectorySyncRoutes(e.Group(""))
			req := httptest.NewRequest(tt.method, fmt.Sprintf("/workspaces/%s/Users/%d", workspaceID, user.ID), strings.NewReader(tt.body))
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			require.Equal(t, tt.wantStatus, rec.Code, rec.Body.String())
			var response struct {
				UserName string `json:"userName"`
				SCIMType string `json:"scimType"`
			}
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &response))
			if tt.wantStatus == http.StatusConflict {
				require.Equal(t, "uniqueness", response.SCIMType)
			} else {
				require.Equal(t, tt.wantEmail, response.UserName)
			}

			got, err := stores.GetUserByEmail(ctx, tt.wantEmail)
			require.NoError(t, err)
			require.NotNil(t, got)
			require.Equal(t, user.ID, got.ID)
			require.Equal(t, tt.wantName, got.Name)
			require.Equal(t, tt.wantDeleted, got.MemberDeleted)
			taken, err := stores.GetUserByEmail(ctx, takenEmail)
			require.NoError(t, err)
			require.Equal(t, other.ID, taken.ID)

			// The user's workspace role follows the email.
			policy, err := stores.GetWorkspaceIamPolicy(ctx, workspaceID)
			require.NoError(t, err)
			var members []string
			for _, binding := range policy.Policy.Bindings {
				members = append(members, binding.Members...)
			}
			require.Contains(t, members, common.FormatUserEmail(tt.wantEmail))
		})
	}
}
