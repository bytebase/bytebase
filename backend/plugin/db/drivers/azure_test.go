package drivers

import (
	"context"
	"testing"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/stretchr/testify/require"
)

// recordingMSSQLCredential records what the token provider asks it for.
type recordingMSSQLCredential struct {
	scopes []string
	token  string
}

func (c *recordingMSSQLCredential) GetToken(_ context.Context, opts policy.TokenRequestOptions) (azcore.AccessToken, error) {
	c.scopes = opts.Scopes
	return azcore.AccessToken{Token: c.token}, nil
}

// TestMSSQLAzureTokenProviderAsksForAzureSQL pins the audience: Azure SQL accepts a
// token only for its own scope.
func TestMSSQLAzureTokenProviderAsksForAzureSQL(t *testing.T) {
	credential := &recordingMSSQLCredential{token: "token"}
	provider := azureTokenProvider(credential)
	token, err := provider(context.Background())
	require.NoError(t, err)
	require.Equal(t, "token", token)
	require.Equal(t, []string{"https://database.windows.net/.default"}, credential.scopes)
}

func TestIsLocalhostEndpoint(t *testing.T) {
	for _, endpoint := range []string{"https://localhost:8081", "https://127.0.0.1:8081", "https://host.docker.internal:8081"} {
		require.True(t, isLocalhostEndpoint(endpoint))
	}
	require.False(t, isLocalhostEndpoint("https://account.documents.azure.com:443/"))
	require.False(t, isLocalhostEndpoint("://bad-url"))
}
