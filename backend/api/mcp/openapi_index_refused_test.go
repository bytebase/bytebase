package mcp

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestRefusedEndpointsAreNotAdvertised pins the two halves of how the index
// treats an RPC no MCP ceiling serves: never offered (absent from the served
// listings, never shown with a schema; discovery names it
// as unavailable instead), and still resolvable by operation ID so a call that
// arrives anyway meets the gate's actionable denial rather than "unknown
// operation, use search_api".
//
// The predicate is "refused under every ceiling", not "FORBIDDEN". Both refused
// classes are covered because the gate refuses both, and an agent offered work
// that always comes back 403 burns turns on it and writes a policy-denial audit
// row each time — which dilutes the very signal those rows exist to carry.
func TestRefusedEndpointsAreNotAdvertised(t *testing.T) {
	idx, err := embeddedOpenAPIIndex()
	require.NoError(t, err)

	const forbidden = "bytebase.v1.AuthService.Login"
	const forbiddenPath = "/bytebase.v1.AuthService/Login"
	require.True(t, refused(forbiddenPath), "precondition: Login is annotated FORBIDDEN")

	const excluded = "bytebase.v1.SubscriptionService.CancelPurchase"
	const excludedPath = "/bytebase.v1.SubscriptionService/CancelPurchase"
	require.True(t, refused(excludedPath), "precondition: CancelPurchase is annotated EXCLUDED")

	t.Run("still resolvable by operation ID", func(t *testing.T) {
		for operation, path := range map[string]string{forbidden: forbiddenPath, excluded: excludedPath} {
			ep, ok := idx.GetEndpoint(operation)
			require.True(t, ok, "call_api must still resolve %s, so the denial can explain itself", operation)
			require.Equal(t, path, ep.Path)
		}
	})

	t.Run("only callable auth endpoints are listed", func(t *testing.T) {
		require.Contains(t, idx.Services(), "AuthService",
			"AuthService has a served authentication restriction endpoint")
		endpoints := idx.GetServiceEndpoints("AuthService")
		require.Len(t, endpoints, 1)
		require.Equal(t, "bytebase.v1.AuthService.GetAuthenticationInfo", endpoints[0].OperationID)
	})

	t.Run("a service whose every method is refused is not on the served list", func(t *testing.T) {
		require.NotContains(t, idx.Services(), "AIService")
		require.Empty(t, idx.GetServiceEndpoints("AIService"))
		require.Contains(t, idx.UnavailableServices(), "AIService")
	})

	t.Run("a service keeps only the methods a ceiling serves", func(t *testing.T) {
		// SubscriptionService is the mixed case: its read is served, and its
		// writes buy or change the subscription.
		var served []string
		for _, ep := range idx.GetServiceEndpoints("SubscriptionService") {
			served = append(served, ep.OperationID)
		}
		require.Equal(t, []string{"bytebase.v1.SubscriptionService.GetSubscription"}, served)
		require.Contains(t, idx.Services(), "SubscriptionService")
	})

	t.Run("served endpoints are unaffected", func(t *testing.T) {
		_, ok := idx.GetEndpoint("bytebase.v1.DatabaseService.ListDatabases")
		require.True(t, ok)
		require.Contains(t, idx.Services(), "DatabaseService")
	})
}

func refused(path string) bool {
	_, _, ok := mcpRefusal(path)
	return ok
}
