package v1

import (
	"context"
	"testing"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// mcpSettingRead is one answer from the MCP settings reader.
type mcpSettingRead struct {
	setting *storepb.MCPSetting
	err     error
}

func (r mcpSettingRead) GetMCPSettings(context.Context, string) (*storepb.MCPSetting, error) {
	return r.setting, r.err
}

// TestActuatorMCPSetting pins the two decisions in what actuator info
// discloses about the MCP policy: an unreadable row leaves the setting absent
// instead of failing the shared bootstrap response, and the resolution the gate
// already made for this request wins over a second read.
func TestActuatorMCPSetting(t *testing.T) {
	ctx := context.Background()
	readOnlyGrant := contextWithAuth(&common.AuthContext{DelegatedGrant: &common.DelegatedGrant{Scope: auth.MCPScopeReadOnly}})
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
		{
			name: "a Read only connection is told it may only read",
			ctx: withMCPSettings(readOnlyGrant,
				&storepb.MCPSetting{Capability: storepb.MCPSetting_READ_WRITE}),
			want: &v1pb.MCPSetting{Capability: v1pb.MCPSetting_READ_ONLY},
		},
		{
			name: "a Read only connection does not hide that MCP is disabled",
			ctx: withMCPSettings(readOnlyGrant,
				&storepb.MCPSetting{Capability: storepb.MCPSetting_DISABLED}),
			want: &v1pb.MCPSetting{Capability: v1pb.MCPSetting_DISABLED},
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

// TestActuatorMCPAllowedRows is what the consent page and an AI tool read: the
// rows in force, never a list kept for a mode that is off.
func TestActuatorMCPAllowedRows(t *testing.T) {
	const (
		basics  = v1pb.MCPSetting_Customized_READ_WORKSPACE
		propose = v1pb.MCPSetting_Customized_PROPOSE_CHANGES
	)
	kept := &storepb.MCPSetting_Customized{AllowedRows: []storepb.MCPSetting_Customized_Row{storepb.MCPSetting_Customized_READ_WORKSPACE, storepb.MCPSetting_Customized_PROPOSE_CHANGES}}
	console := context.Background()
	readOnly := contextWithAuth(&common.AuthContext{DelegatedGrant: &common.DelegatedGrant{Scope: auth.MCPScopeReadOnly}})
	for _, tc := range []struct {
		name  string
		ctx   context.Context
		mode  storepb.MCPSetting_Capability
		want  v1pb.MCPSetting_Capability
		count int
		// has and lacks are rows the answer lists and does not.
		has, lacks []v1pb.MCPSetting_Customized_Row
	}{
		{"Read-write lists every row", console, storepb.MCPSetting_READ_WRITE, v1pb.MCPSetting_READ_WRITE, 25, []v1pb.MCPSetting_Customized_Row{basics, propose, v1pb.MCPSetting_Customized_MANAGE_SIGN_IN}, nil},
		{"Read-only lists the reads", console, storepb.MCPSetting_READ_ONLY, v1pb.MCPSetting_READ_ONLY, 6, []v1pb.MCPSetting_Customized_Row{basics}, []v1pb.MCPSetting_Customized_Row{propose}},
		{"Disabled lists nothing", console, storepb.MCPSetting_DISABLED, v1pb.MCPSetting_DISABLED, 0, nil, []v1pb.MCPSetting_Customized_Row{basics}},
		{"Customized lists what the admin picked", console, storepb.MCPSetting_CUSTOMIZED, v1pb.MCPSetting_CUSTOMIZED, 2, []v1pb.MCPSetting_Customized_Row{basics, propose}, nil},
		{"Customized over a Read only connection", readOnly, storepb.MCPSetting_CUSTOMIZED, v1pb.MCPSetting_CUSTOMIZED, 1, []v1pb.MCPSetting_Customized_Row{basics}, []v1pb.MCPSetting_Customized_Row{propose}},
		{"Read-write over a Read only connection", readOnly, storepb.MCPSetting_READ_WRITE, v1pb.MCPSetting_READ_ONLY, 6, []v1pb.MCPSetting_Customized_Row{basics}, []v1pb.MCPSetting_Customized_Row{propose}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := actuatorMCPSetting(tc.ctx, mcpGateStore{setting: &storepb.MCPSetting{Capability: tc.mode, Customized: kept}}, "ws-test")
			require.Equal(t, tc.want, got.GetCapability())
			require.Len(t, got.GetCustomized().GetAllowedRows(), tc.count)
			require.Subset(t, got.GetCustomized().GetAllowedRows(), tc.has)
			for _, row := range tc.lacks {
				require.NotContains(t, got.GetCustomized().GetAllowedRows(), row)
			}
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
