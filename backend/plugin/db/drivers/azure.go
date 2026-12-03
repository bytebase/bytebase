package drivers

import (
	"context"
	"net/url"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	cosmosdbdriver "github.com/bytebase/omni/cosmosdb/driver"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// azureToken logs in to Azure SQL with an Entra ID token in place of the data
// source's login: the app registration's, else azidentity's default chain.
func azureToken(o *opening) error {
	if o.ds.GetAuthenticationType() != storepb.DataSource_AZURE_IAM {
		return nil
	}
	credential, err := azureCredential(o.ds)
	if err != nil {
		return err
	}
	o.cfg.TokenProvider = azureTokenProvider(credential)
	o.cfg.User, o.cfg.Password = "", ""
	return nil
}

func azureCredential(ds *storepb.DataSource) (azcore.TokenCredential, error) {
	if azureCredential := ds.GetAzureCredential(); azureCredential != nil {
		credential, err := azidentity.NewClientSecretCredential(azureCredential.TenantId, azureCredential.ClientId, azureCredential.ClientSecret, nil)
		if err != nil {
			return nil, errors.Wrapf(err, "failed to create client secret credential")
		}
		return credential, nil
	}
	credential, err := azidentity.NewDefaultAzureCredential(nil)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to found default Azure credential")
	}
	return credential, nil
}

// azureAudience is the scope Azure SQL asks an Entra ID token for.
const azureAudience = "https://database.windows.net/.default"

// azureTokenProvider asks credential for an Azure SQL access token. It is
// called for each new connection.
func azureTokenProvider(credential azcore.TokenCredential) func(context.Context) (string, error) {
	return func(ctx context.Context) (string, error) {
		token, err := credential.GetToken(ctx, policy.TokenRequestOptions{Scopes: []string{azureAudience}})
		return token.Token, err
	}
}

// cosmosdbCredential picks the emulator path in a development build, an app
// registration as a client secret, or azidentity's default chain.
func cosmosdbCredential(o *opening) error {
	o.cfg.User, o.cfg.Password = "", ""
	switch credential := o.ds.GetAzureCredential(); {
	case common.IsDev() && isLocalhostEndpoint(o.ds.GetHost()):
		// The emulator path wins over an app registration; the driver supplies
		// the emulator's well-known key and certificate check.
		o.setParam(cosmosdbdriver.ParamEmulator, "true")
	case credential != nil:
		o.setParam(cosmosdbdriver.ParamAuth, cosmosdbdriver.AuthClientSecret)
		o.setParam(cosmosdbdriver.ParamTenantID, credential.TenantId)
		o.cfg.User, o.cfg.Password = credential.ClientId, credential.ClientSecret
	default:
		o.setParam(cosmosdbdriver.ParamAuth, cosmosdbdriver.AuthDefault)
	}
	return nil
}

func isLocalhostEndpoint(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil {
		return false
	}
	host := u.Hostname()
	return host == "localhost" || host == "127.0.0.1" || host == "host.docker.internal"
}
