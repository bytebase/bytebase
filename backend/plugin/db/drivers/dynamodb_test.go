package drivers

import (
	"testing"

	dynamodbdriver "github.com/bytebase/omni/dynamodb/driver"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

func TestDynamoDBEndpointTLS(t *testing.T) {
	testCases := []struct {
		name       string
		dataSource *storepb.DataSource
		wantTLS    bool
	}{
		{
			// No host: the AWS SDK resolves the region's own https endpoint.
			name:       "no_host_uses_the_sdk_transport",
			dataSource: &storepb.DataSource{Region: "ap-northeast-1", UseSsl: true},
		},
		{
			// DynamoDB Local: host + port, no TLS -> http endpoint.
			name:       "local_http",
			dataSource: &storepb.DataSource{Host: "localhost", Port: "18000"},
		},
		{
			name:       "bare_host_with_use_ssl_makes_https",
			dataSource: &storepb.DataSource{Host: "dynamo.internal", Port: "8000", UseSsl: true},
			wantTLS:    true,
		},
		{
			// An explicit scheme wins.
			name:       "scheme_prefixed_host_keeps_its_scheme",
			dataSource: &storepb.DataSource{Host: "http://localhost", Port: "18000", UseSsl: true},
		},
		{
			name:       "scheme_prefixed_full_url",
			dataSource: &storepb.DataSource{Host: "https://dynamodb.example.com:443", UseSsl: true},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := dynamodbEndpointTLS(tc.dataSource)
			require.Equal(t, tc.wantTLS, got != nil)
			if got == nil {
				return
			}
			config, err := got("")
			require.NoError(t, err)
			require.False(t, config.InsecureSkipVerify, "endpoint TLS must verify against system roots")
		})
	}
}

func TestDynamoDBConfigCredentials(t *testing.T) {
	setHermeticAWSEnv(t)
	credential := &storepb.DataSource_AWSCredential{}
	config := testConnection()
	config.DataSource.Region = "us-east-1"
	config.DataSource.ExtraConnectionParameters = map[string]string{"accountId": "999999999999", "other": "x"}
	config.DataSource.IamExtension = &storepb.DataSource_AwsCredential{AwsCredential: credential}

	// The omni driver reads the default chain.
	got, err := mapConfig(t, storepb.Engine_DYNAMODB, config)
	require.NoError(t, err)
	require.Empty(t, got.User+got.Password)
	require.Equal(t, map[string]string{dynamodbdriver.ParamRegion: "us-east-1", dynamodbdriver.ParamAccountID: "999999999999"}, got.Params)

	credential.AccessKeyId, credential.SecretAccessKey, credential.SessionToken = "AKIDEXAMPLE", "secret", "token"
	got, err = mapConfig(t, storepb.Engine_DYNAMODB, config)
	require.NoError(t, err)
	require.Equal(t, "AKIDEXAMPLE", got.User)
	require.Equal(t, "secret", got.Password)
	require.Equal(t, "token", got.Params[dynamodbdriver.ParamSessionToken])

	credential.RoleArn = "arn:aws:iam::123456789012:role/bytebase-test-role"
	_, err = mapConfig(t, storepb.Engine_DYNAMODB, config)
	require.ErrorContains(t, err, "failed to assume role")
}
