package v1

import (
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

func TestGlobalSSOExistingUserWorkspaceResolution(t *testing.T) {
	t.Setenv("EMAIL_CONFIG", "")
	t.Setenv("GEMINI_API_KEY", "")
	const email = "member@example.com"
	for _, tc := range []struct {
		name          string
		saas          bool
		brokenBinding bool
		preferred     string
	}{
		{name: "Cloud lookup failure", saas: true, brokenBinding: true},
		{name: "self-hosted lookup failure", brokenBinding: true},
		{name: "Cloud prefers requested workspace", saas: true, brokenBinding: true, preferred: "healthy"},
		{name: "self-hosted prefers requested workspace", brokenBinding: true, preferred: "healthy"},
		{name: "Cloud without membership", saas: true},
		{name: "self-hosted without membership"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			subscriptions, _ := newTestSubscriptionService(t, tc.saas)
			stores, licenses := subscriptions.store, subscriptions.licenseService
			manager, err := iam.NewManager(stores, licenses, tc.saas)
			require.NoError(t, err)
			service := NewAuthService(stores, "test-secret", licenses, &config.Profile{SaaS: tc.saas, ExternalURL: "https://example.com"}, manager)
			_, err = stores.CreateUser(ctx, &store.UserMessage{Email: email, Type: storepb.PrincipalType_END_USER})
			require.NoError(t, err)
			if tc.brokenBinding {
				_, err = stores.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: "existing"}, email)
				require.NoError(t, err)
				// Keep the matching member but make its binding unreadable. Workspace creation still works.
				_, err = stores.GetDB().ExecContext(ctx, `
					UPDATE policy SET payload = jsonb_set(payload, '{bindings,0,role}', '42')
					WHERE workspace = 'existing' AND resource_type = 'WORKSPACE'
					  AND resource = 'workspaces/existing' AND type = 'IAM'`)
				require.NoError(t, err)
			}

			req := globalSSOSignupRequest(t, stores, email)
			wantCount := 1
			if tc.preferred != "" {
				_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: tc.preferred}, email)
				require.NoError(t, err)
				req.Workspace = new(common.FormatWorkspace(tc.preferred))
				wantCount = 2
			}
			resp, err := service.Login(ctx, connect.NewRequest(req))
			switch {
			case tc.preferred != "":
				require.NoError(t, err)
				require.Equal(t, req.GetWorkspace(), resp.Msg.GetUser().GetWorkspace())
			case tc.brokenBinding:
				require.ErrorContains(t, err, "failed to resolve workspace")
				require.Equal(t, connect.CodeInternal, connect.CodeOf(err))
				require.Nil(t, resp)
			default:
				require.NoError(t, err)
				require.NotEmpty(t, resp.Msg.GetUser().GetWorkspace())
			}
			var count int
			require.NoError(t, stores.GetDB().QueryRowContext(ctx, "SELECT count(*) FROM workspace").Scan(&count))
			require.Equal(t, wantCount, count)
		})
	}
}

func TestSSOPreservesConcurrentInvitation(t *testing.T) {
	t.Setenv("EMAIL_CONFIG", "")
	const workspace = "sso"
	const email = "member@example.com"
	for _, tc := range []struct {
		name        string
		saas        bool
		existing    bool
		reactivated bool
		group       bool
	}{
		{name: "first login self-hosted"},
		{name: "first login SaaS", saas: true},
		{name: "existing principal", saas: true, existing: true},
		{name: "reactivated principal via group", existing: true, reactivated: true, group: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			subscriptions, _ := newTestSubscriptionService(t, tc.saas)
			stores, licenses := subscriptions.store, subscriptions.licenseService
			_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: workspace}, "admin@example.com")
			require.NoError(t, err)
			license, err := licenses.CreateLicense(&enterprise.LicenseParams{
				Plan: v1pb.PlanType_ENTERPRISE.String(), WorkspaceID: workspace, Seats: 2,
			})
			require.NoError(t, err)
			require.NoError(t, licenses.StoreLicense(ctx, workspace, license))
			if tc.existing {
				user, err := stores.CreateUser(ctx, &store.UserMessage{Email: email})
				require.NoError(t, err)
				if tc.reactivated {
					user, err = stores.DeactivateUser(ctx, user, &store.UpdateUserMessage{}, tc.saas)
					require.NoError(t, err)
					_, err = stores.ReactivateUser(ctx, user, &store.UpdateUserMessage{})
					require.NoError(t, err)
				}
			}
			member := common.FormatUserEmail(email)
			if tc.group {
				_, err := stores.CreateGroup(ctx, &store.GroupMessage{
					Workspace: workspace, ID: "team",
					Payload: &storepb.GroupPayload{Members: []*storepb.GroupMember{{Member: member, Role: storepb.GroupMember_MEMBER}}},
				})
				require.NoError(t, err)
				member = "groups/team"
			}
			service := NewAuthService(stores, "test-secret", licenses, &config.Profile{SaaS: tc.saas, ExternalURL: "https://example.com"}, nil)
			req := ssoLoginRequest(t, stores, workspace, email)
			login := make(chan error, 1)
			invitation := &storepb.IamPolicy{Bindings: []*storepb.Binding{{
				Role: common.FormatRole(store.WorkspaceAdminRole), Members: []string{"users/admin@example.com", member},
			}}}
			_, _, err = stores.SetIamPolicy(ctx, &store.SetIamPolicyMessage{
				Workspace: workspace, ResourceType: storepb.Policy_WORKSPACE, Resource: common.FormatWorkspace(workspace),
				Policy: invitation,
				ValidateReplaced: func(*storepb.IamPolicy) error {
					// Commit the invitation only after login is waiting for the policy lock.
					go func() {
						_, err := service.getOrCreateUserWithIDP(ctx, req)
						login <- err
					}()
					require.Eventually(t, func() bool {
						var waiting bool
						err := stores.GetDB().QueryRowContext(ctx, `SELECT EXISTS (
							SELECT 1 FROM pg_locks WHERE locktype = 'advisory' AND NOT granted AND classid = $1
							AND database = (SELECT oid FROM pg_database WHERE datname = current_database()))`,
							int64(store.AdvisoryLockKeyIamPolicy)).Scan(&waiting)
						return err == nil && waiting
					}, 10*time.Second, 10*time.Millisecond)
					return nil
				},
			})
			require.NoError(t, err)
			require.NoError(t, <-login)
			policy, err := stores.GetWorkspaceIamPolicy(ctx, workspace)
			require.NoError(t, err)
			require.True(t, proto.Equal(invitation, policy.Policy), "unexpected policy: %v", policy.Policy)
			count, err := stores.CountSeatOccupyingUsers(ctx, workspace)
			require.NoError(t, err)
			require.Equal(t, 2, count)
		})
	}
}
