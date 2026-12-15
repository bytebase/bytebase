package v1

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"testing"

	"connectrpc.com/connect"
	"github.com/golang-jwt/jwt/v5"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/store"
)

func TestGetActuatorInfoAfterLicenseUploadOnAnotherReplica(t *testing.T) {
	const workspace = "test-workspace"
	const email = "admin@example.com"
	ctx := context.WithValue(t.Context(), common.WorkspaceIDContextKey, workspace)
	ctx = context.WithValue(ctx, common.UserContextKey, &store.UserMessage{Email: email})
	_, writer, dsn := testcontainer.NewMetadataDB(t)
	reader, err := store.New(ctx, dsn, false)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, reader.Close()) })
	_, err = writer.CreateWorkspace(ctx, &store.WorkspaceMessage{ResourceID: workspace}, email)
	require.NoError(t, err)
	_, err = writer.CreateInstance(ctx, &store.InstanceMessage{
		Workspace: workspace, ResourceID: "test-instance",
		Metadata: &storepb.Instance{
			Engine:      storepb.Engine_POSTGRES,
			DataSources: []*storepb.DataSource{{Type: storepb.DataSourceType_ADMIN}},
		},
	})
	require.NoError(t, err)

	profile := &config.Profile{HA: true, Mode: common.ReleaseModeProd}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	licenseConfig, err := enterprise.NewConfig(profile.Mode)
	require.NoError(t, err)
	newReplica := func(stores *store.Store) *enterprise.LicenseService {
		t.Helper()
		licenses, err := enterprise.NewLicenseService(profile.Mode, stores, false, "")
		require.NoError(t, err)
		setLicenseServicePublicKey(t, licenses, &key.PublicKey)
		return licenses
	}
	uploader := NewSubscriptionService(profile, writer, newReplica(writer))
	actuator := NewActuatorService(reader, profile, newReplica(reader), nil)
	upload := func(active int) {
		t.Helper()
		claims := &enterprise.Claims{
			WorkspaceID: workspace, Plan: v1pb.PlanType_ENTERPRISE.String(), HA: true,
			Instances: 2, ActiveInstances: active,
			RegisteredClaims: jwt.RegisteredClaims{Issuer: licenseConfig.Issuer, Audience: jwt.ClaimStrings{licenseConfig.Audience}},
		}
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
		token.Header["kid"] = licenseConfig.Version
		license, err := token.SignedString(key)
		require.NoError(t, err)
		response, err := uploader.UploadLicense(ctx, connect.NewRequest(&v1pb.UploadLicenseRequest{License: license}))
		require.NoError(t, err)
		require.Equal(t, int32(active), response.Msg.GetEntitlements().GetMaximumActiveInstanceCount())
	}
	count := func() int32 {
		t.Helper()
		response, err := actuator.GetActuatorInfo(ctx, connect.NewRequest(&v1pb.GetActuatorInfoRequest{}))
		require.NoError(t, err)
		require.Equal(t, int32(1), response.Msg.TotalInstanceCount)
		return response.Msg.ActivatedInstanceCount
	}

	upload(2)
	require.Equal(t, int32(1), count())
	upload(1)
	require.True(t, actuator.licenseService.IsUnifiedInstanceLicense(ctx, workspace))
	require.Equal(t, int32(0), count())
	require.False(t, actuator.licenseService.IsUnifiedInstanceLicense(ctx, workspace))
	upload(2)
	require.Equal(t, int32(1), count())
	require.NoError(t, writer.UpdateLicense(ctx, workspace, "invalid"))
	require.Equal(t, int32(0), count())
}

// mcpSettingRead is one answer from the MCP settings reader.
type mcpSettingRead struct {
	setting *storepb.MCPSetting
	err     error
}

func (r mcpSettingRead) GetMCPSettingsUncached(context.Context, string) (*storepb.MCPSetting, error) {
	return r.setting, r.err
}

// TestActuatorMCPSetting pins the two decisions in what actuator info
// discloses about the MCP policy: an unreadable row leaves the setting absent
// instead of failing the shared bootstrap response, and the resolution the gate
// already made for this request wins over a second read.
func TestActuatorMCPSetting(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		read mcpSettingRead
		ctx  context.Context
		want *v1pb.MCPSetting
	}{
		{
			name: "the stored ceiling reaches the response",
			read: mcpSettingRead{setting: &storepb.MCPSetting{Capability: storepb.MCPSetting_READ_ONLY}},
			ctx:  ctx,
			want: &v1pb.MCPSetting{Capability: v1pb.MCPSetting_READ_ONLY},
		},
		{
			// Actuator info is a shared bootstrap response, so it remains
			// available and leaves the optional setting absent; the policy page
			// then withholds editing rather than showing a guessed ceiling.
			name: "a row that does not unmarshal leaves the setting absent",
			read: mcpSettingRead{err: errors.New("failed to unmarshal setting MCP")},
			ctx:  ctx,
			want: nil,
		},
		{
			// The stored ceiling says DISABLED; the gate admitted this request
			// under READ_ONLY. Answering from the store would report a ceiling
			// the request was not admitted under.
			name: "the gate's resolution wins over a second read",
			read: mcpSettingRead{setting: &storepb.MCPSetting{Capability: storepb.MCPSetting_DISABLED}},
			ctx:  withMCPSettings(ctx, &storepb.MCPSetting{Capability: storepb.MCPSetting_READ_ONLY}),
			want: &v1pb.MCPSetting{Capability: v1pb.MCPSetting_READ_ONLY},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := actuatorMCPSetting(tc.ctx, tc.read, "ws-test")
			if tc.want == nil {
				require.Nil(t, got)
				return
			}
			require.Equal(t, tc.want.Capability, got.GetCapability())
		})
	}
}

func TestActuatorAIEnabled(t *testing.T) {
	for _, tc := range []struct {
		name    string
		setting *storepb.AISetting
		err     error
		want    bool
	}{
		{name: "absent setting"},
		{name: "disabled setting", setting: &storepb.AISetting{}},
		{name: "enabled setting", setting: &storepb.AISetting{Enabled: true}, want: true},
		{name: "unreadable setting", setting: &storepb.AISetting{Enabled: true}, err: errors.New("read failed")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, actuatorAIEnabled(tc.setting, tc.err))
		})
	}
}

func TestActuatorAISQLReviewEnabled(t *testing.T) {
	for _, tc := range []struct {
		name    string
		setting *storepb.AISetting
		err     error
		want    bool
	}{
		{name: "absent setting"},
		{name: "AI on without the review", setting: &storepb.AISetting{Enabled: true}},
		{name: "the review switched on", setting: &storepb.AISetting{Enabled: true, SqlReviewEnabled: true}, want: true},
		{name: "unreadable setting", setting: &storepb.AISetting{SqlReviewEnabled: true}, err: errors.New("read failed")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, actuatorAISQLReviewEnabled(tc.setting, tc.err))
		})
	}
}
