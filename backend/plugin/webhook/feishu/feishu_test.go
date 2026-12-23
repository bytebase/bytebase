package feishu

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

func TestEachPlatformUsesItsOwnHostAndApp(t *testing.T) {
	setting := &storepb.AppIMSetting{Settings: []*storepb.AppIMSetting_IMSetting{
		{Type: storepb.WebhookType_FEISHU, Payload: &storepb.AppIMSetting_IMSetting_Feishu{Feishu: &storepb.AppIMSetting_Feishu{AppId: "feishu-app", AppSecret: "feishu-secret"}}},
		{Type: storepb.WebhookType_LARK, Payload: &storepb.AppIMSetting_IMSetting_Lark{Lark: &storepb.AppIMSetting_Lark{AppId: "lark-app", AppSecret: "lark-secret"}}},
	}}
	for _, tc := range []struct {
		platform         *Platform
		host, id, secret string
	}{
		{Feishu, "https://open.feishu.cn", "feishu-app", "feishu-secret"},
		{Lark, "https://open.larksuite.com", "lark-app", "lark-secret"},
	} {
		require.Equal(t, tc.host, tc.platform.host)
		id, secret, ok := tc.platform.appCredentials(setting)
		require.True(t, ok)
		require.Equal(t, tc.id, id)
		require.Equal(t, tc.secret, secret)
		_, _, ok = tc.platform.appCredentials(nil)
		require.False(t, ok)
	}
	require.NotSame(t, Feishu.tokenCache, Lark.tokenCache)
	require.NotSame(t, Feishu.userIDCache, Lark.userIDCache)
}
