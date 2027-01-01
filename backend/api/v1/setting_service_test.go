package v1

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/stretchr/testify/require"
	colorpb "google.golang.org/genproto/googleapis/type/color"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/iam"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

func TestValidateDomains(t *testing.T) {
	t.Parallel()
	a := require.New(t)

	testCases := []struct {
		domain  string
		wantErr bool
	}{
		{
			domain:  "",
			wantErr: true,
		},
		{
			domain:  "hello@world.com",
			wantErr: true,
		},
		{
			domain:  "BYTEBASE.COM",
			wantErr: true,
		},
		{
			domain:  "bytebase.com",
			wantErr: false,
		},
		{
			domain:  "x.y",
			wantErr: true,
		},
		{
			domain:  "abc.xyz",
			wantErr: false,
		},
		{
			domain:  "gmail.com",
			wantErr: true,
		},
	}

	for _, tc := range testCases {
		err := validateDomains([]string{tc.domain})
		if tc.wantErr {
			a.Error(err, tc.domain)
		} else {
			a.NoError(err, tc.domain)
		}
	}
}

func TestValidateApprovalTemplate(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		template *v1pb.ApprovalTemplate
		wantErr  bool
	}{
		{
			name:    "nil template rejected",
			wantErr: true,
		},
		{
			name:     "nil flow rejected",
			template: &v1pb.ApprovalTemplate{},
			wantErr:  true,
		},
		{
			name: "empty roles allowed for skipped approval",
			template: &v1pb.ApprovalTemplate{
				Flow: &v1pb.ApprovalFlow{},
			},
		},
		{
			name: "valid role accepted",
			template: &v1pb.ApprovalTemplate{
				Flow: &v1pb.ApprovalFlow{Roles: []string{"roles/projectOwner"}},
			},
		},
		{
			name: "empty role rejected",
			template: &v1pb.ApprovalTemplate{
				Flow: &v1pb.ApprovalFlow{Roles: []string{""}},
			},
			wantErr: true,
		},
		{
			name: "blank role rejected",
			template: &v1pb.ApprovalTemplate{
				Flow: &v1pb.ApprovalFlow{Roles: []string{" "}},
			},
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := validateApprovalTemplate(tc.template)
			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestValidateSQLEditorCustomTheme(t *testing.T) {
	// The server validates shape, not the frontend token vocabulary: a non-empty
	// map whose values are google.type.Color messages. A representative subset is enough.
	tokens := func() map[string]*colorpb.Color {
		return map[string]*colorpb.Color{
			"--color-background": colorValue(0.01, 0.02, 0.03),
			"--color-accent":     colorValue(0.6, 0.7, 0.8),
		}
	}
	with := func(m map[string]*colorpb.Color) *storepb.SQLEditorThemeSetting {
		return &storepb.SQLEditorThemeSetting{Id: "u1", Name: "Brand", MonacoBase: "vs-dark", Tokens: m}
	}
	bad := func(k string, v *colorpb.Color) *storepb.SQLEditorThemeSetting {
		m := tokens()
		m[k] = v
		return with(m)
	}
	cases := []struct {
		name    string
		theme   *storepb.SQLEditorThemeSetting
		wantErr bool
	}{
		{"nil ok", nil, false},
		{"valid", with(tokens()), false},
		// Backend is vocabulary-agnostic: any key with a valid Color is fine.
		{"arbitrary keys ok", with(map[string]*colorpb.Color{"--anything": colorValue(0.7, 0.8, 0.9)}), false},
		{"empty tokens", with(map[string]*colorpb.Color{}), true},
		{"nil color rejected", bad("--color-accent", nil), true},
		{"red below range rejected", bad("--color-accent", colorValue(-0.1, 0, 0)), true},
		{"green above range rejected", bad("--color-accent", colorValue(0, 1.1, 0)), true},
		{"alpha below one rejected", bad("--color-accent", colorWithAlpha(0, 0, 0, 0.5)), true},
		{"empty id", &storepb.SQLEditorThemeSetting{Id: "", Name: "Brand", MonacoBase: "vs-dark", Tokens: tokens()}, true},
		{"empty name", &storepb.SQLEditorThemeSetting{Id: "u1", Name: "", MonacoBase: "vs-dark", Tokens: tokens()}, true},
		{"empty base", &storepb.SQLEditorThemeSetting{Id: "u1", Name: "Brand", MonacoBase: "", Tokens: tokens()}, true},
		// monaco_base is a frontend-owned theme id; any non-empty value is fine.
		{"non-builtin base ok", &storepb.SQLEditorThemeSetting{Id: "u1", Name: "Brand", MonacoBase: "Dark Modern", Tokens: tokens()}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateSQLEditorCustomTheme(tc.theme)
			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func colorValue(red, green, blue float32) *colorpb.Color {
	return &colorpb.Color{Red: red, Green: green, Blue: blue}
}

func colorWithAlpha(red, green, blue, alpha float32) *colorpb.Color {
	return &colorpb.Color{Red: red, Green: green, Blue: blue, Alpha: wrapperspb.Float(alpha)}
}

func TestValidateAnnouncementTheme(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		theme   *storepb.WorkspaceProfileSetting_Announcement_AnnouncementTheme
		wantErr bool
	}{
		{"nil ok", nil, false},
		{"valid", &storepb.WorkspaceProfileSetting_Announcement_AnnouncementTheme{Background: colorValue(0.2, 0.3, 0.4), Text: colorValue(1, 1, 1)}, false},
		{"nil background", &storepb.WorkspaceProfileSetting_Announcement_AnnouncementTheme{Background: nil, Text: colorValue(1, 1, 1)}, true},
		{"nil text", &storepb.WorkspaceProfileSetting_Announcement_AnnouncementTheme{Background: colorValue(0.2, 0.3, 0.4), Text: nil}, true},
		{"background out of range", &storepb.WorkspaceProfileSetting_Announcement_AnnouncementTheme{Background: colorValue(1.1, 0.3, 0.4), Text: colorValue(1, 1, 1)}, true},
		{"alpha below one", &storepb.WorkspaceProfileSetting_Announcement_AnnouncementTheme{Background: colorWithAlpha(0.2, 0.3, 0.4, 0.5), Text: colorValue(1, 1, 1)}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := validateAnnouncementTheme(tc.theme)
			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestMergeMCPSetting(t *testing.T) {
	t.Parallel()
	const (
		capabilityPath = "value.mcp.capability"
		scopePath      = "value.mcp.project_scope"
		listPath       = "value.mcp.allowed_projects"
	)
	readWrite := &storepb.MCPSetting{Capability: storepb.MCPSetting_READ_WRITE}
	limited := store.NewMCPSetting(storepb.MCPSetting_READ_ONLY, []string{"a", "gone"}, true)
	active := map[string]bool{"a": true, "b": true}
	cases := []struct {
		name    string
		current *storepb.MCPSetting
		payload *v1pb.MCPSetting
		paths   []string
		want    *storepb.MCPSetting
		wantErr string
	}{
		{
			name:    "mode alone keeps all projects",
			current: readWrite,
			payload: &v1pb.MCPSetting{Capability: v1pb.MCPSetting_READ_ONLY},
			paths:   []string{capabilityPath},
			want:    &storepb.MCPSetting{Capability: storepb.MCPSetting_READ_ONLY},
		},
		{
			name:    "mode alone keeps a list whose project is gone",
			current: limited,
			payload: &v1pb.MCPSetting{Capability: v1pb.MCPSetting_DISABLED},
			paths:   []string{capabilityPath},
			want:    store.NewMCPSetting(storepb.MCPSetting_DISABLED, []string{"a", "gone"}, true),
		},
		{
			name:    "selected projects with duplicates",
			current: readWrite,
			payload: &v1pb.MCPSetting{ProjectScope: v1pb.MCPSetting_SELECTED_PROJECTS, AllowedProjects: []string{"projects/a", "projects/b", "projects/a"}},
			paths:   []string{scopePath, listPath},
			want:    store.NewMCPSetting(storepb.MCPSetting_READ_WRITE, []string{"a", "b"}, true),
		},
		{
			name:    "a listed project already stored may be gone",
			current: limited,
			payload: &v1pb.MCPSetting{ProjectScope: v1pb.MCPSetting_SELECTED_PROJECTS, AllowedProjects: []string{"projects/gone", "projects/b"}},
			paths:   []string{scopePath, listPath},
			want:    store.NewMCPSetting(storepb.MCPSetting_READ_ONLY, []string{"gone", "b"}, true),
		},
		{
			name:    "back to all projects drops the list",
			current: limited,
			payload: &v1pb.MCPSetting{ProjectScope: v1pb.MCPSetting_ALL_PROJECTS},
			paths:   []string{scopePath},
			want:    &storepb.MCPSetting{Capability: storepb.MCPSetting_READ_ONLY},
		},
		{
			name:    "an added project must be active",
			current: readWrite,
			payload: &v1pb.MCPSetting{ProjectScope: v1pb.MCPSetting_SELECTED_PROJECTS, AllowedProjects: []string{"projects/archived"}},
			paths:   []string{scopePath, listPath},
			wantErr: "not an active project",
		},
		{
			name:    "selected needs a project",
			current: readWrite,
			payload: &v1pb.MCPSetting{ProjectScope: v1pb.MCPSetting_SELECTED_PROJECTS},
			paths:   []string{scopePath, listPath},
			wantErr: "at least one project",
		},
		{
			name:    "a list is refused under all projects",
			current: readWrite,
			payload: &v1pb.MCPSetting{ProjectScope: v1pb.MCPSetting_ALL_PROJECTS, AllowedProjects: []string{"projects/a"}},
			paths:   []string{scopePath, listPath},
			wantErr: "must be empty",
		},
		{
			name:    "an unspecified scope is refused",
			current: readWrite,
			payload: &v1pb.MCPSetting{},
			paths:   []string{scopePath},
			wantErr: "project_scope",
		},
		{
			name:    "an unspecified mode is refused",
			current: readWrite,
			payload: &v1pb.MCPSetting{},
			paths:   []string{capabilityPath},
			wantErr: "capability",
		},
		{
			name:    "a number no mode has is refused",
			current: readWrite,
			payload: &v1pb.MCPSetting{Capability: v1pb.MCPSetting_Capability(5)},
			paths:   []string{capabilityPath},
			wantErr: "capability",
		},
		{
			name:    "a stored mode this build cannot serve needs a mode in the save",
			current: &storepb.MCPSetting{Capability: storepb.MCPSetting_PROJECT_LIMITED},
			payload: &v1pb.MCPSetting{ProjectScope: v1pb.MCPSetting_ALL_PROJECTS},
			paths:   []string{scopePath},
			wantErr: "capability",
		},
		{
			name:    "an unknown path is refused",
			current: readWrite,
			payload: &v1pb.MCPSetting{},
			paths:   []string{"value.mcp.other"},
			wantErr: "update mask",
		},
		{
			name:    "a path inside customized is refused with the path to use",
			current: readWrite,
			payload: &v1pb.MCPSetting{Capability: v1pb.MCPSetting_CUSTOMIZED},
			paths:   []string{capabilityPath, "value.mcp.customized.allowed_rows"},
			wantErr: "value.mcp.capability, value.mcp.customized, value.mcp.project_scope and value.mcp.allowed_projects",
		},
		{
			name:    "customized without a list in the mask names the path that is missing",
			current: readWrite,
			payload: &v1pb.MCPSetting{Capability: v1pb.MCPSetting_CUSTOMIZED},
			paths:   []string{capabilityPath},
			wantErr: "value.mcp.customized in the update mask",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := func() (*storepb.MCPSetting, error) {
				change, err := parseMCPSettingChange(tc.payload, tc.paths)
				if err != nil {
					return nil, err
				}
				return mergeMCPSetting(tc.current, change, active)
			}()
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
				return
			}
			require.NoError(t, err)
			require.True(t, proto.Equal(tc.want, got), "got %v", got)
		})
	}
}

func TestValidateEnvironmentsColor(t *testing.T) {
	service := &SettingService{}
	env := func(color *colorpb.Color) *v1pb.EnvironmentSetting_Environment {
		return &v1pb.EnvironmentSetting_Environment{
			Id:    "test",
			Title: "Test",
			Color: color,
		}
	}
	cases := []struct {
		name    string
		color   *colorpb.Color
		wantErr bool
	}{
		{"nil ok", nil, false},
		{"valid", colorValue(0.31, 0.27, 0.9), false},
		{"red below range rejected", colorValue(-0.1, 0.27, 0.9), true},
		{"green above range rejected", colorValue(0.31, 1.1, 0.9), true},
		{"alpha below one rejected", colorWithAlpha(0.31, 0.27, 0.9, 0.5), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := service.validateEnvironments(context.Background(), "workspaces/default", []*v1pb.EnvironmentSetting_Environment{env(tc.color)})
			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

// TestPreflightWorkspaceProfileSaaSRestrictedPaths pins the update-mask paths
// that are rejected in SaaS mode and accepted when self-hosted.
func TestPreflightWorkspaceProfileSaaSRestrictedPaths(t *testing.T) {
	t.Parallel()
	newRequest := func(path string) *v1pb.UpdateSettingRequest {
		return &v1pb.UpdateSettingRequest{
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{path}},
		}
	}
	saas := &SettingService{profile: &config.Profile{SaaS: true}}
	selfHosted := &SettingService{profile: &config.Profile{}}

	for _, path := range []string{
		"value.workspace_profile.enable_debug",
		"value.workspace_profile.enable_audit_log_stdout",
		"value.workspace_profile.task_run_log_retention_days",
		"value.workspace_profile.sql_result_size",
		"value.workspace_profile.enable_metric_collection",
	} {
		err := saas.preflightWorkspaceProfilePaths(context.Background(), "ws", newRequest(path), &storepb.WorkspaceProfileSetting{})
		require.Error(t, err, path)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), path)

		// Self-hosted keeps accepting them (payload zero-values skip license checks).
		err = selfHosted.preflightWorkspaceProfilePaths(context.Background(), "ws", newRequest(path), &storepb.WorkspaceProfileSetting{})
		require.NoError(t, err, path)
	}
}

func TestPasswordRestrictionRejectedInSaaS(t *testing.T) {
	t.Parallel()
	saas := &SettingService{profile: &config.Profile{SaaS: true}}
	err := saas.preflightWorkspaceProfilePaths(t.Context(), "ws", &v1pb.UpdateSettingRequest{
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"value.workspace_profile.password_restriction"}},
	}, &storepb.WorkspaceProfileSetting{})
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

func TestWorkspaceProfileRejectsNegativeLimits(t *testing.T) {
	t.Parallel()
	negative := durationpb.New(-time.Second)
	service := &SettingService{profile: &config.Profile{}}
	for path, payload := range map[string]*storepb.WorkspaceProfileSetting{
		"refresh_token_duration":     {RefreshTokenDuration: negative},
		"inactive_session_timeout":   {InactiveSessionTimeout: negative},
		"maximum_request_expiration": {MaximumRequestExpiration: negative},
		"maximum_role_expiration":    {MaximumRoleExpiration: negative},
		"query_timeout":              {QueryTimeout: negative},
		"sql_result_size":            {SqlResultSize: -1},
	} {
		request := &v1pb.UpdateSettingRequest{
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"value.workspace_profile." + path}},
		}
		err := service.preflightWorkspaceProfilePaths(t.Context(), "ws", request, payload)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), path)
	}
}

// The service has no license service, so checking the plan would panic.
func TestInactiveTimeoutLimits(t *testing.T) {
	t.Parallel()
	request := &v1pb.UpdateSettingRequest{
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"value.workspace_profile.inactive_session_timeout"}},
	}
	service := &SettingService{profile: &config.Profile{}}
	off := &storepb.WorkspaceProfileSetting{InactiveSessionTimeout: durationpb.New(0)}
	require.NoError(t, service.preflightWorkspaceProfilePaths(t.Context(), "ws", request, off))

	tooShort := &storepb.WorkspaceProfileSetting{InactiveSessionTimeout: durationpb.New(14 * time.Minute)}
	err := service.preflightWorkspaceProfilePaths(t.Context(), "ws", request, tooShort)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

func TestMaximumExpirationZeroMeansNoLimit(t *testing.T) {
	t.Parallel()
	request := &v1pb.UpdateSettingRequest{
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{
			"value.workspace_profile.maximum_request_expiration",
			"value.workspace_profile.maximum_role_expiration",
		}},
	}
	service := &SettingService{profile: &config.Profile{}}
	stored := &storepb.WorkspaceProfileSetting{}
	for _, tc := range []struct {
		limit, want *durationpb.Duration
	}{
		{limit: durationpb.New(24 * time.Hour), want: durationpb.New(24 * time.Hour)},
		{limit: durationpb.New(0)},
	} {
		payload := &storepb.WorkspaceProfileSetting{MaximumRequestExpiration: tc.limit, MaximumRoleExpiration: tc.limit}
		require.NoError(t, service.preflightWorkspaceProfilePaths(t.Context(), "ws", request, payload))
		require.NoError(t, mergeWorkspaceProfilePaths(request, payload, stored))
		require.Equal(t, tc.want, stored.MaximumRequestExpiration)
		require.Equal(t, tc.want, stored.MaximumRoleExpiration)
	}
}

func TestTaskRunLogRetentionDays(t *testing.T) {
	t.Parallel()
	request := &v1pb.UpdateSettingRequest{
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"value.workspace_profile.task_run_log_retention_days"}},
	}
	service := &SettingService{profile: &config.Profile{}}

	err := service.preflightWorkspaceProfilePaths(t.Context(), "ws", request, &storepb.WorkspaceProfileSetting{TaskRunLogRetentionDays: -1})
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	stored := &storepb.WorkspaceProfileSetting{EnableDebug: true}
	for _, days := range []int32{90, 0} {
		payload := convertWorkspaceProfileSetting(&v1pb.WorkspaceProfileSetting{TaskRunLogRetentionDays: days})
		require.NoError(t, service.preflightWorkspaceProfilePaths(t.Context(), "ws", request, payload))
		require.NoError(t, mergeWorkspaceProfilePaths(request, payload, stored))
		require.Equal(t, days, convertToWorkspaceProfileSetting(stored).TaskRunLogRetentionDays)
		require.True(t, stored.EnableDebug)
	}
}

// TestMergeAppIMSetting covers the second T15 site: saving one provider used to
// assign the request wholesale over the stored setting, erasing every provider
// it left out.
func TestMergeAppIMSetting(t *testing.T) {
	stored := func() *storepb.AppIMSetting {
		return &storepb.AppIMSetting{Settings: []*storepb.AppIMSetting_IMSetting{
			{
				Type:    storepb.WebhookType_SLACK,
				Payload: &storepb.AppIMSetting_IMSetting_Slack{Slack: &storepb.AppIMSetting_Slack{Token: "slack-token"}},
			},
			{
				Type:    storepb.WebhookType_FEISHU,
				Payload: &storepb.AppIMSetting_IMSetting_Feishu{Feishu: &storepb.AppIMSetting_Feishu{AppSecret: "feishu-secret"}},
			},
		}}
	}
	feishuSecret := func(s *storepb.AppIMSetting) string {
		return findIMSetting(s.GetSettings(), storepb.WebhookType_FEISHU).GetFeishu().GetAppSecret()
	}

	t.Run("saving one provider leaves the others alone", func(t *testing.T) {
		payload := &storepb.AppIMSetting{Settings: []*storepb.AppIMSetting_IMSetting{{
			Type:    storepb.WebhookType_SLACK,
			Payload: &storepb.AppIMSetting_IMSetting_Slack{Slack: &storepb.AppIMSetting_Slack{Token: "new-token"}},
		}}}
		merged, err := mergeAppIMSetting(stored(), payload, []string{"value.app_im.slack"})
		require.NoError(t, err)
		require.Equal(t, "new-token", findIMSetting(merged.GetSettings(), storepb.WebhookType_SLACK).GetSlack().GetToken())
		require.Equal(t, "feishu-secret", feishuSecret(merged))
	})

	t.Run("a masked provider the payload omits is removed", func(t *testing.T) {
		merged, err := mergeAppIMSetting(stored(), &storepb.AppIMSetting{}, []string{"value.app_im.slack"})
		require.NoError(t, err)
		require.Nil(t, findIMSetting(merged.GetSettings(), storepb.WebhookType_SLACK))
		require.Equal(t, "feishu-secret", feishuSecret(merged))
	})

	t.Run("adding a provider that is not configured yet", func(t *testing.T) {
		payload := &storepb.AppIMSetting{Settings: []*storepb.AppIMSetting_IMSetting{{
			Type:    storepb.WebhookType_TEAMS,
			Payload: &storepb.AppIMSetting_IMSetting_Teams{Teams: &storepb.AppIMSetting_Teams{TenantId: "tenant"}},
		}}}
		merged, err := mergeAppIMSetting(stored(), payload, []string{"value.app_im_setting_value.teams"})
		require.NoError(t, err)
		require.Equal(t, "tenant", findIMSetting(merged.GetSettings(), storepb.WebhookType_TEAMS).GetTeams().GetTenantId())
		require.Len(t, merged.GetSettings(), 3)
	})

	t.Run("unknown path, and the stored value is never mutated", func(t *testing.T) {
		before := stored()
		_, err := mergeAppIMSetting(before, &storepb.AppIMSetting{}, []string{"value.app_im.mattermost"})
		require.Error(t, err)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		require.Equal(t, "feishu-secret", feishuSecret(before))
	})
}

func TestMergeAISetting(t *testing.T) {
	stored := func() *storepb.AISetting {
		return &storepb.AISetting{
			Enabled:  true,
			Provider: storepb.AISetting_OPEN_AI,
			Endpoint: "https://api.openai.com/v1",
			ApiKey:   "stored-key",
			Model:    "gpt-4o",
		}
	}

	t.Run("a masked field changes and the rest stay", func(t *testing.T) {
		before := stored()
		merged, err := mergeAISetting(before, &storepb.AISetting{SqlReviewEnabled: true}, []string{"value.ai.sql_review_enabled"})
		require.NoError(t, err)
		want := stored()
		want.SqlReviewEnabled = true
		require.Equal(t, want.String(), merged.String())
		require.False(t, before.SqlReviewEnabled)
	})

	t.Run("an enabled setting needs its endpoint, model and key", func(t *testing.T) {
		_, err := mergeAISetting(stored(), &storepb.AISetting{}, []string{"value.ai.api_key"})
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		_, err = mergeAISetting(&storepb.AISetting{}, &storepb.AISetting{Enabled: true}, []string{"value.ai.enabled"})
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	})

	t.Run("an unknown path is refused", func(t *testing.T) {
		_, err := mergeAISetting(stored(), &storepb.AISetting{}, []string{"value.ai.version"})
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	})

	t.Run("a missing payload clears the masked fields", func(t *testing.T) {
		merged, err := mergeAISetting(stored(), nil, []string{"value.ai.enabled", "value.ai.sql_review_enabled"})
		require.NoError(t, err)
		require.False(t, merged.Enabled)
		require.Equal(t, "stored-key", merged.ApiKey)
	})
}

func TestMergeExportSetting(t *testing.T) {
	t.Parallel()
	stored := func() *storepb.ExportSetting {
		return &storepb.ExportSetting{Sharepoint: &storepb.SharePointSetting{TenantId: "tenant", ClientId: "client", ClientSecret: "stored-secret"}}
	}
	sharePoint := func(tenantID, clientID, clientSecret string) *storepb.ExportSetting {
		return &storepb.ExportSetting{Sharepoint: &storepb.SharePointSetting{TenantId: tenantID, ClientId: clientID, ClientSecret: clientSecret}}
	}
	allPaths := []string{"value.export.sharepoint.tenant_id", "value.export.sharepoint.client_id", "value.export.sharepoint.client_secret"}

	t.Run("an empty secret keeps the stored one", func(t *testing.T) {
		t.Parallel()
		before := stored()
		merged, err := mergeExportSetting(before, sharePoint("new-tenant", "client", ""), allPaths)
		require.NoError(t, err)
		require.Equal(t, "new-tenant", merged.Sharepoint.TenantId)
		require.Equal(t, "stored-secret", merged.Sharepoint.ClientSecret)
		require.Equal(t, "tenant", before.Sharepoint.TenantId)
	})

	t.Run("a new secret replaces the stored one", func(t *testing.T) {
		t.Parallel()
		merged, err := mergeExportSetting(stored(), sharePoint("", "", "rotated"), []string{"value.export.sharepoint.client_secret"})
		require.NoError(t, err)
		require.Equal(t, "rotated", merged.Sharepoint.ClientSecret)
		require.Equal(t, "client", merged.Sharepoint.ClientId)
	})

	t.Run("a first save needs every field", func(t *testing.T) {
		t.Parallel()
		_, err := mergeExportSetting(&storepb.ExportSetting{}, sharePoint("tenant", "client", ""), allPaths)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		merged, err := mergeExportSetting(&storepb.ExportSetting{}, sharePoint(" tenant ", "client", "secret"), allPaths)
		require.NoError(t, err)
		require.Equal(t, "tenant", merged.Sharepoint.TenantId)
	})

	t.Run("clearing one ID is refused", func(t *testing.T) {
		t.Parallel()
		_, err := mergeExportSetting(stored(), &storepb.ExportSetting{}, []string{"value.export.sharepoint.client_id"})
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	})

	t.Run("clearing both IDs removes SharePoint, secret included", func(t *testing.T) {
		t.Parallel()
		merged, err := mergeExportSetting(stored(), &storepb.ExportSetting{}, allPaths)
		require.NoError(t, err)
		require.Nil(t, merged.Sharepoint)
	})

	t.Run("unknown and pre-EXPORT paths are refused", func(t *testing.T) {
		t.Parallel()
		for _, path := range []string{"value.export.sharepoint.client_secret_set", "value.sharepoint.tenant_id", "value.export.sharepoint"} {
			_, err := mergeExportSetting(stored(), &storepb.ExportSetting{}, []string{path})
			require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), path)
		}
	})
}

func TestUpdateExportSettingRejectedInSaaS(t *testing.T) {
	t.Parallel()
	saas := &SettingService{profile: &config.Profile{SaaS: true}}
	_, err := saas.updateExportSetting(context.Background(), &v1pb.UpdateSettingRequest{
		Setting:    &v1pb.Setting{Value: &v1pb.SettingValue{Value: &v1pb.SettingValue_Export{Export: &v1pb.ExportSetting{Sharepoint: &v1pb.SharePointSetting{}}}}},
		UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"value.export.sharepoint.tenant_id"}},
	}, "ws")
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

func TestTestEmailSettingRejectedInSaaS(t *testing.T) {
	t.Parallel()
	saas := &SettingService{profile: &config.Profile{SaaS: true}}
	_, err := saas.TestEmailSetting(t.Context(), &v1pb.TestEmailSettingRequest{
		EmailSetting: &v1pb.EmailSetting{},
		To:           "admin@example.com",
	})
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	require.ErrorContains(t, err, "SaaS mode")
}

func TestStoredSMTPPasswordStaysWithItsServer(t *testing.T) {
	ctx := context.WithValue(t.Context(), common.WorkspaceIDContextKey, "ws")
	ctx = context.WithValue(ctx, common.UserContextKey, &store.UserMessage{Email: "admin@example.com", Type: storepb.PrincipalType_END_USER})
	_, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := stores.CreateWorkspace(ctx, &store.WorkspaceMessage{
		ResourceID: "ws",
		AdditionalSettings: []store.AdditionalSetting{{
			Name: storepb.SettingName_EMAIL,
			Payload: &storepb.EmailSetting{
				From: "bytebase@example.com",
				Type: storepb.EmailSetting_SMTP,
				Config: &storepb.EmailSetting_Smtp{Smtp: &storepb.EmailSetting_SMTPConfig{
					Host: "smtp.example.com", Port: 587, Username: "bytebase", Password: "stored-password",
				}},
			},
		}},
	}, "admin@example.com")
	require.NoError(t, err)
	service := &SettingService{store: stores, profile: &config.Profile{}, iamManager: iam.NewManager(stores, false)}

	emailSetting := func(host string, port int32) *v1pb.EmailSetting {
		return &v1pb.EmailSetting{
			From:   "bytebase@example.com",
			Type:   v1pb.EmailSetting_SMTP,
			Config: &v1pb.EmailSetting_Smtp{Smtp: &v1pb.EmailSetting_SMTPConfig{Host: host, Port: port, Username: "bytebase"}},
		}
	}
	save := func(setting *v1pb.EmailSetting) error {
		_, err := service.UpdateSetting(ctx, &v1pb.UpdateSettingRequest{
			Setting: &v1pb.Setting{
				Name:  "settings/" + v1pb.Setting_EMAIL.String(),
				Value: &v1pb.SettingValue{Value: &v1pb.SettingValue_Email{Email: setting}},
			},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"value.email.smtp"}},
		})
		return err
	}
	requireStored := func() {
		t.Helper()
		setting, err := stores.GetSetting(ctx, "ws", storepb.SettingName_EMAIL)
		require.NoError(t, err)
		smtp := setting.Value.(*storepb.EmailSetting).GetSmtp()
		require.Equal(t, "smtp.example.com", smtp.Host)
		require.Equal(t, "stored-password", smtp.Password)
	}

	_, err = service.TestEmailSetting(ctx, &v1pb.TestEmailSettingRequest{EmailSetting: emailSetting("127.0.0.1", 1), To: "admin@example.com"})
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(save(emailSetting("127.0.0.1", 1))))
	requireStored()

	require.NoError(t, save(emailSetting("smtp.example.com", 587)))
	requireStored()
}

func TestFillStoredSMTPPassword(t *testing.T) {
	t.Parallel()
	stored := &storepb.EmailSetting_SMTPConfig{
		Host:           "smtp.example.com",
		Port:           587,
		Username:       "bytebase",
		Password:       "stored-password",
		Encryption:     storepb.EmailSetting_SMTPConfig_STARTTLS,
		Authentication: storepb.EmailSetting_SMTPConfig_PLAIN,
	}
	for _, tc := range []struct {
		name    string
		change  func(*storepb.EmailSetting_SMTPConfig)
		stored  *storepb.EmailSetting_SMTPConfig
		want    string
		wantErr bool
	}{
		{name: "same server", change: func(*storepb.EmailSetting_SMTPConfig) {}, stored: stored, want: "stored-password"},
		{name: "new password", change: func(c *storepb.EmailSetting_SMTPConfig) { c.Host, c.Password = "other.example.com", "typed" }, stored: stored, want: "typed"},
		{name: "nothing stored", change: func(*storepb.EmailSetting_SMTPConfig) {}},
		{name: "no authentication", change: func(c *storepb.EmailSetting_SMTPConfig) {
			c.Host, c.Authentication = "other.example.com", storepb.EmailSetting_SMTPConfig_AUTHENTICATION_NONE
		}, stored: stored},
		{name: "other host", change: func(c *storepb.EmailSetting_SMTPConfig) { c.Host = "other.example.com" }, stored: stored, wantErr: true},
		{name: "other port", change: func(c *storepb.EmailSetting_SMTPConfig) { c.Port = 2525 }, stored: stored, wantErr: true},
		{name: "other username", change: func(c *storepb.EmailSetting_SMTPConfig) { c.Username = "other" }, stored: stored, wantErr: true},
		{name: "weaker encryption", change: func(c *storepb.EmailSetting_SMTPConfig) {
			c.Encryption = storepb.EmailSetting_SMTPConfig_ENCRYPTION_NONE
		}, stored: stored, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			requested := proto.CloneOf(stored)
			requested.Password = ""
			tc.change(requested)
			err := fillStoredSMTPPassword(requested, tc.stored)
			require.Equal(t, tc.wantErr, err != nil)
			require.Equal(t, tc.want, requested.Password)
		})
	}
}

func TestCanUpdateAISettingInSaaS(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name  string
		paths []string
		want  bool
	}{
		{
			name:  "allows the AI SQL review switch",
			paths: []string{"value.ai.sql_review_enabled"},
			want:  true,
		},
		{
			name:  "rejects enabling the AI assistant",
			paths: []string{"value.ai.enabled"},
		},
		{
			name:  "rejects provider credentials",
			paths: []string{"value.ai.api_key"},
		},
		{
			name:  "rejects a mixed update",
			paths: []string{"value.ai.sql_review_enabled", "value.ai.model"},
		},
		{
			name: "rejects an empty update",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, canUpdateAISettingInSaaS(tc.paths))
		})
	}
}
