package drivers

import (
	"context"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	odriver "github.com/bytebase/omni/driver"
	mssqldriver "github.com/bytebase/omni/mssql/driver"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/util"
)

var mssqlSpec = spec{
	explainFormats: mssqldriver.ExplainFormats(),
	config:         mssqlConfig,
	open: func(ctx context.Context, cfg odriver.Config, config db.ConnectionConfig) (odriver.Driver, error) {
		ds := config.DataSource
		return mssqldriver.Open(ctx, cfg, mssqldriver.Options{
			Encrypt:                 ds.GetUseSsl(),
			VerifyServerCertificate: ds.GetVerifyTlsCertificate(),
			CA:                      ds.GetSslCa(),
		})
	},
}

func mssqlConfig(_ context.Context, _ *Driver, config db.ConnectionConfig) (odriver.Config, error) {
	cfg := baseConfig(config)
	cfg.Database = resolveDatabaseName(config)
	cfg.Params = extraParams(config)
	if config.DataSource.GetAuthenticationType() == storepb.DataSource_AZURE_IAM {
		credential, err := util.GetAzureConnectionConfig(config)
		if err != nil {
			return cfg, err
		}
		cfg.TokenProvider = azureTokenProvider(credential)
		cfg.User, cfg.Password = "", ""
	}
	return cfg, nil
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
