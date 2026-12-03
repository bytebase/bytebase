package drivers

import (
	"context"
	"testing"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// TestMSSQLOpenRequiresTLS pins that the data source's TLS mode reaches the
// driver, whose own tests hold what it requires.
func TestMSSQLOpenRequiresTLS(t *testing.T) {
	config := testConnection()
	// A pinned certificate cannot stand beside an authority, which only a
	// required encryption has.
	config.DataSource.ExtraConnectionParameters = map[string]string{"serverCertificate": "/nonexistent.pem", "encrypt": "disable"}
	config.DataSource.SslCa = "ca"
	for useSSL, wantErr := range map[bool]bool{false: false, true: true} {
		config.DataSource.UseSsl = useSSL
		d, err := newDriver(mssqlSpec).Open(context.Background(), storepb.Engine_MSSQL, config)
		require.Equal(t, wantErr, err != nil)
		if err == nil {
			require.NoError(t, d.Close(context.Background()))
		}
	}
}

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
