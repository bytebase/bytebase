package drivers

import (
	"context"
	"crypto/tls"
	"strings"

	odriver "github.com/bytebase/omni/driver"
	dynamodbdriver "github.com/bytebase/omni/dynamodb/driver"
	"github.com/pkg/errors"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/util"
)

// dynamodbSpec opens without reaching the endpoint, though it reaches STS when
// the data source assumes a role, because util.LoadAWSConfig resolves the
// role's keys.
var dynamodbSpec = spec{
	explainFormats: dynamodbdriver.ExplainFormats(),
	config:         dynamodbConfig,
	open:           opener(dynamodbdriver.Open),
}

func dynamodbConfig(ctx context.Context, _ *Driver, config db.ConnectionConfig) (odriver.Config, error) {
	ds := config.DataSource
	cfg := baseConfig(config)
	awsConfig, err := util.LoadAWSConfig(ctx, config)
	if err != nil {
		return cfg, err
	}
	cfg.Params = map[string]string{dynamodbdriver.ParamRegion: awsConfig.Region}
	if accountID := ds.GetExtraConnectionParameters()["accountId"]; accountID != "" {
		cfg.Params[dynamodbdriver.ParamAccountID] = accountID
	}
	cfg.TLS = dynamodbEndpointTLS(ds)
	// Both stay empty without a credential, so the omni driver reads the default
	// chain.
	cfg.User, cfg.Password = "", ""
	switch awsCredential := ds.GetAwsCredential(); {
	case awsCredential.GetRoleArn() != "":
		// The contract takes a key pair, so the assumed role's cached keys are
		// read once; a refreshing cache has no place on the other side.
		value, err := awsConfig.Credentials.Retrieve(ctx)
		if err != nil {
			return cfg, errors.Wrap(err, "failed to retrieve AWS credentials")
		}
		cfg.User, cfg.Password = value.AccessKeyID, value.SecretAccessKey
		cfg.Params[dynamodbdriver.ParamSessionToken] = value.SessionToken
	case awsCredential.GetAccessKeyId() != "":
		cfg.User, cfg.Password = awsCredential.GetAccessKeyId(), awsCredential.GetSecretAccessKey()
		cfg.Params[dynamodbdriver.ParamSessionToken] = awsCredential.GetSessionToken()
	default:
	}
	return cfg, nil
}

// dynamodbEndpointTLS makes the driver reach a bare host over https, or is nil
// to leave the endpoint's scheme and transport alone. The empty config verifies
// against the system roots and the host name, as the AWS SDK's transport does.
func dynamodbEndpointTLS(dataSource *storepb.DataSource) func(string) (*tls.Config, error) {
	host := dataSource.GetHost()
	if !dataSource.GetUseSsl() || host == "" || strings.Contains(host, "://") {
		return nil
	}
	return func(string) (*tls.Config, error) {
		return &tls.Config{}, nil
	}
}
