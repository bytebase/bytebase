package oauth2

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIsAllowedDynamicClientRedirectURI(t *testing.T) {
	testCases := []struct {
		name string
		uri  string
		want bool
	}{
		// Localhost (loopback) callbacks — covers Claude Code, Gemini CLI, etc.
		{name: "localhost http", uri: "http://localhost:8080/callback", want: true},
		{name: "127.0.0.1 http", uri: "http://127.0.0.1:53682/callback", want: true},
		{name: "localhost https", uri: "https://localhost/callback", want: true},

		// Native app custom schemes already supported.
		{name: "cursor scheme", uri: "cursor://anysphere.cursor-mcp/oauth/callback", want: true},
		{name: "vscode scheme", uri: "vscode://anysphere.cursor/callback", want: true},
		{name: "vscode-insiders scheme", uri: "vscode-insiders://foo/callback", want: true},
		{name: "jetbrains gateway", uri: "jetbrains://gateway/auth/callback", want: true},
		{name: "jetbrains no path", uri: "jetbrains://gateway", want: false},

		// Hosted MCP client callbacks — Claude (web, Desktop, mobile, Cowork).
		{name: "claude.ai exact", uri: "https://claude.ai/api/mcp/auth_callback", want: true},
		{name: "claude.ai wrong path", uri: "https://claude.ai/evil", want: false},
		{name: "claude.ai over http", uri: "http://claude.ai/api/mcp/auth_callback", want: false},
		{name: "claude.ai subdomain spoof", uri: "https://claude.ai.evil.com/api/mcp/auth_callback", want: false},
		// Host should match case-insensitively and allow only the default https port.
		{name: "claude.ai uppercase host", uri: "https://CLAUDE.AI/api/mcp/auth_callback", want: true},
		{name: "claude.ai explicit port 443", uri: "https://claude.ai:443/api/mcp/auth_callback", want: true},
		{name: "claude.ai non-default port", uri: "https://claude.ai:8443/api/mcp/auth_callback", want: false},
		{name: "chatgpt non-default port", uri: "https://chatgpt.com:444/connector/oauth/x", want: false},
		// Userinfo spoof must resolve to the real (non-allowlisted) host and be rejected.
		{name: "claude.ai userinfo spoof", uri: "https://claude.ai@evil.com/api/mcp/auth_callback", want: false},

		// ChatGPT connectors — current per-connector path + legacy fixed path.
		{name: "chatgpt connector prefix", uri: "https://chatgpt.com/connector/oauth/abc123", want: true},
		{name: "chatgpt legacy exact", uri: "https://chatgpt.com/connector_platform_oauth_redirect", want: true},
		{name: "chatgpt wrong path", uri: "https://chatgpt.com/evil", want: false},
		{name: "chatgpt dot-segment traversal", uri: "https://chatgpt.com/connector/oauth/../evil", want: false},
		{name: "chatgpt encoded traversal", uri: "https://chatgpt.com/connector/oauth/%2e%2e/evil", want: false},
		{name: "chatgpt empty connector id", uri: "https://chatgpt.com/connector/oauth/", want: false},

		// VS Code for the Web.
		{name: "vscode.dev redirect", uri: "https://vscode.dev/redirect", want: true},
		{name: "insiders.vscode.dev redirect", uri: "https://insiders.vscode.dev/redirect", want: true},
		{name: "vscode.dev wrong path", uri: "https://vscode.dev/evil", want: false},

		// Antigravity.
		{name: "antigravity callback", uri: "https://antigravity.google/oauth-callback", want: true},
		{name: "antigravity wrong path", uri: "https://antigravity.google/evil", want: false},
		{name: "antigravity remote path on app host", uri: "https://antigravity.google/oauth/callback", want: false},
		// Antigravity Remote Agents.
		{name: "antigravity remote callback", uri: "https://antigravity.google.com/oauth/callback", want: true},
		{name: "antigravity remote explicit port 443", uri: "https://antigravity.google.com:443/oauth/callback", want: true},
		{name: "antigravity remote uppercase host", uri: "https://ANTIGRAVITY.GOOGLE.COM/oauth/callback", want: true},
		{name: "antigravity remote over http", uri: "http://antigravity.google.com/oauth/callback", want: false},
		{name: "antigravity remote non-default port", uri: "https://antigravity.google.com:8443/oauth/callback", want: false},
		{name: "antigravity remote app path", uri: "https://antigravity.google.com/oauth-callback", want: false},
		{name: "antigravity remote path prefix", uri: "https://antigravity.google.com/oauth/callback/evil", want: false},
		{name: "antigravity remote trailing slash", uri: "https://antigravity.google.com/oauth/callback/", want: false},
		{name: "antigravity remote dot-segment traversal", uri: "https://antigravity.google.com/oauth/callback/../evil", want: false},
		{name: "antigravity remote encoded traversal", uri: "https://antigravity.google.com/oauth/%2e%2e/oauth/callback", want: false},
		{name: "antigravity remote encoded slash", uri: "https://antigravity.google.com/oauth%2Fcallback", want: false},
		{name: "antigravity encoded letter", uri: "https://antigravity.google/oauth%2Dcallback", want: false},
		{name: "claude encoded slash", uri: "https://claude.ai/api/mcp%2Fauth_callback", want: false},
		{name: "chatgpt encoded slash in connector id", uri: "https://chatgpt.com/connector/oauth/abc%2F..%2Fevil", want: false},
		{name: "antigravity remote subdomain spoof", uri: "https://antigravity.google.com.evil.com/oauth/callback", want: false},
		{name: "antigravity remote userinfo spoof", uri: "https://antigravity.google.com@evil.com/oauth/callback", want: false},
		{name: "antigravity remote other subdomain", uri: "https://evil.antigravity.google.com/oauth/callback", want: false},

		// Cursor IDE / cursor-agent CLI — fixed cloud MCP OAuth callback.
		{name: "cursor.com callback", uri: "https://www.cursor.com/agents/mcp/oauth/callback", want: true},
		{name: "cursor.com explicit port 443", uri: "https://www.cursor.com:443/agents/mcp/oauth/callback", want: true},
		{name: "cursor.com over http", uri: "http://www.cursor.com/agents/mcp/oauth/callback", want: false},
		{name: "cursor.com wrong path", uri: "https://www.cursor.com/something-else", want: false},
		{name: "cursor.com bare host", uri: "https://cursor.com/agents/mcp/oauth/callback", want: false},
		{name: "cursor.com subdomain spoof", uri: "https://www.cursor.com.evil.com/agents/mcp/oauth/callback", want: false},
		{name: "cursor.com userinfo spoof", uri: "https://www.cursor.com@evil.com/agents/mcp/oauth/callback", want: false},
		{name: "cursor.com dot-segment traversal", uri: "https://www.cursor.com/agents/mcp/oauth/callback/../evil", want: false},
		{name: "cursor.com non-default port", uri: "https://www.cursor.com:8443/agents/mcp/oauth/callback", want: false},

		// Arbitrary HTTPS / HTTP must stay rejected (the #20033 protection).
		{name: "arbitrary https", uri: "https://evil.com/callback", want: false},
		{name: "non-localhost http", uri: "http://evil.com/callback", want: false},
		{name: "unknown scheme", uri: "ftp://example.com/callback", want: false},
		{name: "malformed", uri: "://nonsense", want: false},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, isAllowedDynamicClientRedirectURI(tc.uri))
		})
	}
}
