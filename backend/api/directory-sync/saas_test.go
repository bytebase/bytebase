package directorysync

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

// devEnterpriseLicense is the pre-signed dev-mode Enterprise license used by the
// test suite (see backend/tests/subscription.go).
const devEnterpriseLicense = "eyJhbGciOiJSUzI1NiIsImtpZCI6InYxIiwidHlwIjoiSldUIn0.eyJpbnN0YW5jZUNvdW50Ijo5OTksInRyaWFsaW5nIjpmYWxzZSwicGxhbiI6IkVOVEVSUFJJU0UiLCJvcmdOYW1lIjoiYmIiLCJhdWQiOiJiYi5saWNlbnNlIiwiZXhwIjo3OTc0OTc5MjAwLCJpYXQiOjE2NjM2Njc1NjEsImlzcyI6ImJ5dGViYXNlIiwic3ViIjoiMDAwMDEwMDAuIn0.JjYCMeAAMB9FlVeDFLdN3jvFcqtPsbEzaIm1YEDhUrfekthCbIOeX_DB2Bg2OUji3HSX5uDvG9AkK4Gtrc4gLMPI3D5mk3L-6wUKZ0L4REztS47LT4oxVhpqPQayYa9lKJB1YoHaqeMV4Z5FXeOXwuACoELznlwpT6pXo9xXm_I6QwQiO7-zD83XOTO4PRjByc-q3GKQu_64zJMIKiCW0I8a3GvrdSnO7jUuYU1KPmCuk0ZRq3I91m29LTo478BMST59HqCLj1GGuCKtR3SL_376XsZfUUM0iSAur5scg99zNGWRj-sUo05wbAadYx6V6TKaWrBUi_8_0RnJyP5gbA"

func TestMain(m *testing.M) { testcontainer.Main(m) }

const scimTestToken = "7a1b9f30-1111-4000-8000-abcdefabcdef"

func newSCIMServer(t *testing.T, stores *store.Store, workspaceID string, saas bool) *echo.Echo {
	t.Helper()
	ctx := t.Context()
	_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: workspaceID}, "admin@example.com")
	require.NoError(t, err)
	_, err = stores.UpsertSetting(ctx, &store.SettingMessage{
		Name: storepb.SettingName_WORKSPACE_PROFILE, Workspace: workspaceID,
		Value: &storepb.WorkspaceProfileSetting{DirectorySyncTokenHash: common.HashDirectorySyncToken(scimTestToken)},
	})
	require.NoError(t, err)
	licenses, err := enterprise.NewLicenseService(common.ReleaseModeDev, stores, saas, "")
	require.NoError(t, err)
	require.NoError(t, licenses.StoreLicense(ctx, workspaceID, devEnterpriseLicense))

	iamManager, err := iam.NewManager(stores, licenses, saas)
	require.NoError(t, err)
	e := echo.New()
	NewService(stores, licenses, iamManager, &config.Profile{SaaS: saas}).RegisterDirectorySyncRoutes(e.Group(""))
	return e
}

// A licensed workspace with a valid token can deactivate a user when
// self-hosted, and cannot in SaaS mode.
func TestSCIMRejectedInSaaS(t *testing.T) {
	const workspaceID = "ws-test"
	for _, tt := range []struct {
		name        string
		saas        bool
		wantStatus  int
		wantDeleted bool
	}{
		{name: "self-hosted", saas: false, wantStatus: http.StatusNoContent, wantDeleted: true},
		{name: "SaaS", saas: true, wantStatus: http.StatusForbidden, wantDeleted: false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			_, stores, _ := testcontainer.NewMetadataDB(t)
			e := newSCIMServer(t, stores, workspaceID, tt.saas)
			user, err := stores.CreateUser(ctx, &store.UserMessage{
				Name: "Member", Email: "member@example.com", Type: storepb.PrincipalType_END_USER,
				PasswordHash: "unused", Profile: &storepb.UserProfile{},
			})
			require.NoError(t, err)

			req := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/workspaces/%s/Users/%d", workspaceID, user.ID), nil)
			req.Header.Set("Authorization", "Bearer "+scimTestToken)
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			require.Equal(t, tt.wantStatus, rec.Code, rec.Body.String())

			got, err := stores.GetUserByEmail(ctx, user.Email)
			require.NoError(t, err)
			require.Equal(t, tt.wantDeleted, got.MemberDeleted)
		})
	}
}
