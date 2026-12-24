package mcp

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/api/auth"
	apiv1 "github.com/bytebase/bytebase/backend/api/v1"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/iam"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
)

// realWrites serves the licensed writes with their real handlers, as alice in
// ws-test, and everything else with reads.
type realWrites struct {
	reads  http.Handler
	writes http.Handler
}

func (h *realWrites) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx := context.WithValue(r.Context(), common.WorkspaceIDContextKey, "ws-test")
	ctx = context.WithValue(ctx, common.UserContextKey, &store.UserMessage{Email: "alice@example.com"})
	if auth.IsMCPFormPreview(ctx) {
		h.reads.ServeHTTP(w, r)
		return
	}
	switch r.URL.Path {
	case v1connect.SettingServiceUpdateSettingProcedure, v1connect.OrgPolicyServiceUpdatePolicyProcedure:
		h.writes.ServeHTTP(w, r.WithContext(ctx))
	default:
		h.reads.ServeHTTP(w, r)
	}
}

// The license is removed while the form is open, so the write reaches the real
// handler, whose refusal the next call repeats without asking.
func TestConfirmedToolsRefuseAnUnlicensedWriteAsItsHandlerDoes(t *testing.T) {
	ctx := context.Background()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `INSERT INTO workspace (resource_id) VALUES ('ws-test')`)
	require.NoError(t, err)
	_, err = stores.PatchIamPolicy(ctx, "ws-test", storepb.Policy_WORKSPACE, common.FormatWorkspace("ws-test"), func(policy *storepb.IamPolicy) error {
		policy.Bindings = append(policy.Bindings, &storepb.Binding{Role: "roles/workspaceAdmin", Members: []string{common.FormatUserEmail("alice@example.com")}})
		return nil
	})
	require.NoError(t, err)
	for name, value := range map[storepb.SettingName]proto.Message{
		storepb.SettingName_SYSTEM:             &storepb.SystemSetting{},
		storepb.SettingName_WORKSPACE_APPROVAL: &storepb.WorkspaceApprovalSetting{},
	} {
		_, err = stores.UpsertSetting(ctx, &store.SettingMessage{Name: name, Workspace: "ws-test", Value: value})
		require.NoError(t, err)
	}
	iamManager := iam.NewManager(stores, false)
	licenses, err := enterprise.NewLicenseService(common.ReleaseModeDev, stores, false, "")
	require.NoError(t, err)
	connectServer := connect.NewServer()
	v1connect.RegisterSettingServiceHandler(connectServer, apiv1.NewSettingService(stores, &config.Profile{}, licenses, iamManager))
	v1connect.RegisterOrgPolicyServiceHandler(connectServer, apiv1.NewOrgPolicyService(stores, licenses, iamManager))
	writes := http.NewServeMux()
	connecthttp.Mount(writes, connectServer)
	production, err := NewServer(stores, &config.Profile{Mode: common.ReleaseModeDev}, revalidationSecret, nil, licenses, nil)
	require.NoError(t, err)
	free, err := licenses.LoadSubscriptionFromDB(ctx, "ws-test")
	require.NoError(t, err)
	require.Nil(t, free)

	for _, tool := range licensedTools(t) {
		t.Run(tool.name, func(t *testing.T) {
			var removed atomic.Bool
			user := &asker{
				answer:     confirmAnswer(confirmChoiceApply),
				whileAsked: func() { removed.Store(true) },
			}
			api := &realWrites{reads: tool.api, writes: writes}
			s, gated, session := connectToGatedServer(t, api, newCeilingStore(storepb.MCPSetting_READ_WRITE), user)
			s.checkFeature = func(ctx context.Context, workspace string, feature v1pb.PlanFeature) error {
				if !removed.Load() {
					return nil
				}
				return production.checkFeature(ctx, workspace, feature)
			}
			refusal := licenses.IsFeatureEnabled(ctx, "ws-test", tool.feature)
			require.ErrorContains(t, refusal, tool.feature.String())
			require.EqualError(t, production.checkFeature(ctx, "ws-without-settings", tool.feature), refusal.Error())

			res := callConfirmedTool(t, session, tool.call)
			require.True(t, res.IsError)
			require.Contains(t, resultText(t, res), "HTTP 403: "+refusal.Error())
			require.Equal(t, int32(1), user.asked.Load())
			require.Equal(t, int32(1), gated.served.Load(), "the write reaches the handler")

			res = callConfirmedTool(t, session, tool.call)
			require.True(t, res.IsError)
			require.Equal(t, &toolError{Code: "LICENSE_REQUIRED", Message: tool.notDone + ": " + refusal.Error()}, resultToolError(t, res))
			require.Equal(t, int32(1), user.asked.Load(), "the second call asks nothing")
			require.Equal(t, int32(1), gated.attempted.Load(), "and attempts no write")

			s.checkFeature = func(ctx context.Context, _ string, feature v1pb.PlanFeature) error {
				ctx, cancel := context.WithCancel(ctx)
				cancel()
				return production.checkFeature(ctx, "ws-unreadable", feature)
			}
			res = callConfirmedTool(t, session, tool.call)
			require.True(t, res.IsError)
			require.Equal(t, "LICENSE_UNAVAILABLE", resultToolError(t, res).Code)
			require.Equal(t, int32(1), user.asked.Load())
			require.Equal(t, int32(1), gated.attempted.Load())
		})
	}
}
