package auth

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
)

const (
	testSecret   = "test-secret"
	testResource = "https://bb.example.com/mcp"
)

// TestGenerateOAuth2AccessTokenClaims pins the P1a PR 3 token shape: the
// audience is the canonical MCP resource URI the grant was consented for (passed
// in by the token endpoint from the stored grant, never recomputed from live
// config), and token_use marks the token as an MCP credential so the general
// API interceptor can recognize it without knowing every deployment's resource
// URI.
func TestGenerateOAuth2AccessTokenClaims(t *testing.T) {
	tokenStr, err := GenerateOAuth2AccessToken("demo@example.com", "client-A", "ws-test", testResource, "", nil, testSecret, time.Hour)
	require.NoError(t, err)

	claims := jwt.MapClaims{}
	_, err = jwt.ParseWithClaims(tokenStr, claims, func(_ *jwt.Token) (any, error) {
		return []byte(testSecret), nil
	})
	require.NoError(t, err)

	require.Equal(t, []any{testResource}, claims["aud"],
		"audience must be the stored canonical resource URI, not the fixed bb.oauth2.access string")
	require.Equal(t, TokenUseMCP, claims["token_use"])
	require.Equal(t, "demo@example.com", claims["sub"])
	require.Equal(t, "client-A", claims["client_id"])
	require.Equal(t, "ws-test", claims["workspace_id"])
}

// TestWebTokensCarryNoTokenUse pins that only OAuth2 MCP tokens get the
// token_use claim; a web session token must not be mistakable for one.
func TestWebTokensCarryNoTokenUse(t *testing.T) {
	tokenStr, err := GenerateAccessToken("demo@example.com", "ws-test", "", testSecret, time.Hour)
	require.NoError(t, err)

	claims := jwt.MapClaims{}
	_, err = jwt.ParseWithClaims(tokenStr, claims, func(_ *jwt.Token) (any, error) {
		return []byte(testSecret), nil
	})
	require.NoError(t, err)

	require.Equal(t, []any{AccessTokenAudience}, claims["aud"])
	require.NotContains(t, claims, "token_use")
}

// TestExtractClaimsFromExpiredTokenTokenUse verifies the expired-token
// extraction used by SwitchWorkspace surfaces token_use, because that guard can
// no longer key on the fixed bb.oauth2.access audience once tokens carry a
// per-deployment resource URI instead.
func TestExtractClaimsFromExpiredTokenTokenUse(t *testing.T) {
	tokenStr, err := GenerateOAuth2AccessToken("demo@example.com", "client-A", "ws-test", testResource, "", nil, testSecret, -time.Minute)
	require.NoError(t, err)

	claims, err := ExtractClaimsFromExpiredToken(tokenStr, testSecret)
	require.NoError(t, err)
	require.Equal(t, TokenUseMCP, claims.TokenUse)
	require.Equal(t, []string{testResource}, []string(claims.Audience))

	webToken, err := GenerateAccessToken("demo@example.com", "ws-test", "", testSecret, time.Hour)
	require.NoError(t, err)
	webClaims, err := ExtractClaimsFromExpiredToken(webToken, testSecret)
	require.NoError(t, err)
	require.Empty(t, webClaims.TokenUse)
}

func TestWorkloadIdentityTokenCarriesActorClaim(t *testing.T) {
	parse := func(t *testing.T, tokenStr string) jwt.MapClaims {
		t.Helper()
		claims := jwt.MapClaims{}
		_, err := jwt.ParseWithClaims(tokenStr, claims, func(_ *jwt.Token) (any, error) {
			return []byte(testSecret), nil
		})
		require.NoError(t, err)
		return claims
	}

	federated := common.FederatedIdentity{
		Issuer:  "https://token.actions.githubusercontent.com",
		Subject: "repo:my-org/app:ref:refs/heads/main",
	}
	tokenStr, err := GenerateWorkloadIdentityToken("ci@workload.bytebase.com", "ws-test", federated, testSecret)
	require.NoError(t, err)
	claims := parse(t, tokenStr)
	require.Equal(t, map[string]any{"iss": federated.Issuer, "sub": federated.Subject}, claims["act"])
	require.Equal(t, "ci@workload.bytebase.com", claims["sub"])
	require.Equal(t, "ws-test", claims["workspace_id"])
	require.Equal(t, []any{AccessTokenAudience}, claims["aud"])

	parsed := &claimsMessage{}
	_, err = jwt.ParseWithClaims(tokenStr, parsed, func(_ *jwt.Token) (any, error) {
		return []byte(testSecret), nil
	})
	require.NoError(t, err)
	require.Equal(t, &federated, parsed.federatedIdentity())

	tokenStr, err = GenerateAccessToken("ci@service.bytebase.com", "ws-test", "", testSecret, time.Hour)
	require.NoError(t, err)
	require.NotContains(t, parse(t, tokenStr), "act")
}

func TestAccessTokenExpiry(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	at := func(d time.Duration) *jwt.NumericDate { return jwt.NewNumericDate(now.Add(d)) }
	for _, tc := range []struct {
		name              string
		issuedAt, expires *jwt.NumericDate
		want              time.Time
	}{
		{name: "current token keeps its expiry", issuedAt: at(0), expires: at(AccessTokenDuration), want: now.Add(AccessTokenDuration)},
		{name: "shorter token keeps its expiry", issuedAt: at(0), expires: at(time.Minute), want: now.Add(time.Minute)},
		{name: "long-lived token is cut to the limit", issuedAt: at(-30 * time.Minute), expires: at(7 * 24 * time.Hour), want: now.Add(30 * time.Minute)},
		{name: "long-lived token past the limit is refused", issuedAt: at(-2 * time.Hour), expires: at(7 * 24 * time.Hour)},
		{name: "token without an expiry is cut to the limit", issuedAt: at(0), want: now.Add(AccessTokenDuration)},
		{name: "token without an issue time is refused", expires: at(time.Minute)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := AccessTokenExpiry(jwt.RegisteredClaims{IssuedAt: tc.issuedAt, ExpiresAt: tc.expires})
			if tc.want.IsZero() {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.True(t, tc.want.Equal(got), "want %v, got %v", tc.want, got)
		})
	}
}
