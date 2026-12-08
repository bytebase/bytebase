package drivers

import (
	"context"
	"testing"

	dynamodbdriver "github.com/bytebase/omni/dynamodb/driver"
	elasticsearchdriver "github.com/bytebase/omni/elasticsearch/driver"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
)

// setHermeticAWSEnv pins credentials and points STS at an unroutable local
// endpoint, so that no AWS file or endpoint is read and an attempted AssumeRole
// fails fast.
func setHermeticAWSEnv(t *testing.T) {
	t.Helper()
	t.Setenv("AWS_ACCESS_KEY_ID", "AKIAIOSFODNN7EXAMPLE")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "not-a-real-secret")
	t.Setenv("AWS_SESSION_TOKEN", "")
	t.Setenv("AWS_ENDPOINT_URL_STS", "http://127.0.0.1:1")
	t.Setenv("AWS_MAX_ATTEMPTS", "1")
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	// A set AWS_PROFILE makes the SDK load that profile strictly, and the files
	// below have none.
	t.Setenv("AWS_PROFILE", "")
	t.Setenv("AWS_CONFIG_FILE", t.TempDir()+"/config")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", t.TempDir()+"/credentials")
}

// TestRDSIAM pins the RDS IAM login: a token in place of the password, pgx's
// own TLS negotiation for PostgreSQL, and TLS always on for MySQL, verified
// against the operator's CA.
func TestRDSIAM(t *testing.T) {
	setHermeticAWSEnv(t)
	pki := newTestPKI(t, "db.example.com")
	config := testConnection()
	ds := config.DataSource
	ds.Region, ds.AuthenticationType, ds.SslCa = "us-east-1", storepb.DataSource_AWS_RDS_IAM, pki.ca

	cfg, err := mapConfig(t, storepb.Engine_POSTGRES, config)
	require.NoError(t, err)
	require.Contains(t, cfg.Password, "X-Amz-Signature")
	require.Nil(t, cfg.TLS)

	cfg, err = mapConfig(t, storepb.Engine_MYSQL, config)
	require.NoError(t, err)
	require.Contains(t, cfg.Password, "X-Amz-Signature")
	require.Equal(t, map[string]string{"k": "v", "allowCleartextPasswords": "true"}, cfg.Params)
	tlsConfig, err := cfg.TLS("db.example.com")
	require.NoError(t, err)
	require.True(t, tlsConfig.InsecureSkipVerify)
	require.Nil(t, tlsConfig.VerifyPeerCertificate)

	ds.VerifyTlsCertificate = true
	cfg, err = mapConfig(t, storepb.Engine_MYSQL, config)
	require.NoError(t, err)
	tlsConfig, err = cfg.TLS("db.example.com")
	require.NoError(t, err)
	require.NoError(t, tlsConfig.VerifyPeerCertificate([][]byte{pki.server["db.example.com"].Certificate[0]}, nil))

	// A CA that does not parse is an error rather than a silent fallback to the
	// downloaded bundle.
	ds.SslCa = "not a certificate"
	_, err = mapConfig(t, storepb.Engine_MYSQL, config)
	require.ErrorContains(t, err, "failed to parse ssl_ca certificates")
}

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
	require.Nil(t, got.Params)
	require.Equal(t, dynamodbdriver.Options{Region: "us-east-1", AccountID: "999999999999"}, got.Options)

	credential.AccessKeyId, credential.SecretAccessKey, credential.SessionToken = "AKIDEXAMPLE", "secret", "token"
	got, err = mapConfig(t, storepb.Engine_DYNAMODB, config)
	require.NoError(t, err)
	require.Equal(t, "AKIDEXAMPLE", got.User)
	require.Equal(t, "secret", got.Password)
	require.Equal(t, "token", got.Options.(dynamodbdriver.Options).SessionToken)

	credential.RoleArn = "arn:aws:iam::123456789012:role/bytebase-test-role"
	_, err = mapConfig(t, storepb.Engine_DYNAMODB, config)
	require.ErrorContains(t, err, "failed to assume role")
}

// A managed OpenSearch domain's refusal names the role that could not be
// assumed, which is what a support case reads.
func TestElasticsearchPingKeepsTheAWSHints(t *testing.T) {
	for _, tc := range []struct {
		name       string
		dataSource *storepb.DataSource
		inner      string
		want       string
	}{
		{
			name: "a role that could not be assumed",
			dataSource: &storepb.DataSource{
				AuthenticationType: storepb.DataSource_AWS_RDS_IAM,
				IamExtension: &storepb.DataSource_AwsCredential{
					AwsCredential: &storepb.DataSource_AWSCredential{RoleArn: "arn:aws:iam::123456789012:role/search"},
				},
			},
			inner: "ping failed: [403 Forbidden] {\"message\":\"no permissions\"}",
			want:  "authentication failed: unable to assume role arn:aws:iam::123456789012:role/search: ping failed: [403 Forbidden] {\"message\":\"no permissions\"}",
		},
		{
			name:       "no role configured",
			dataSource: &storepb.DataSource{AuthenticationType: storepb.DataSource_AWS_RDS_IAM},
			inner:      "ping failed: [401 Unauthorized] {}",
			want:       "authentication failed (consider using cross-account role if accessing different AWS account): ping failed: [401 Unauthorized] {}",
		},
		{
			name:       "an endpoint that is not there",
			dataSource: &storepb.DataSource{AuthenticationType: storepb.DataSource_AWS_RDS_IAM},
			inner:      "ping failed: [404 Not Found] {}",
			want:       "endpoint not found (check if path is correct): ping failed: [404 Not Found] {}",
		},
		{
			name:       "anything else",
			dataSource: &storepb.DataSource{AuthenticationType: storepb.DataSource_AWS_RDS_IAM},
			inner:      "ping failed: [500 Internal Server Error] {}",
			want:       "failed to connect to OpenSearch: ping failed: [500 Internal Server Error] {}",
		},
		{
			name:       "not a managed domain",
			dataSource: &storepb.DataSource{},
			inner:      "ping failed: [403 Forbidden] {}",
			want:       "ping failed: [403 Forbidden] {}",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := fakeOmni(specs[storepb.Engine_ELASTICSEARCH], &fakeDriver{pingErr: errors.New(tc.inner)})
			d.config = db.ConnectionConfig{DataSource: tc.dataSource}
			require.EqualError(t, d.Ping(context.Background()), tc.want)
		})
	}
}

func TestOpenSearchSigV4(t *testing.T) {
	_, err := newDriver(specs[storepb.Engine_ELASTICSEARCH]).Open(context.Background(), storepb.Engine_ELASTICSEARCH, db.ConnectionConfig{DataSource: &storepb.DataSource{
		Host:               "search.us-east-1.es.amazonaws.com",
		AuthenticationType: storepb.DataSource_AWS_RDS_IAM,
	}})
	require.ErrorContains(t, err, "region is required for AWS IAM authentication")

	config := db.ConnectionConfig{DataSource: &storepb.DataSource{
		Host:               "search.us-east-1.es.amazonaws.com",
		Region:             "us-east-1",
		AuthenticationType: storepb.DataSource_AWS_RDS_IAM,
		IamExtension: &storepb.DataSource_AwsCredential{
			AwsCredential: &storepb.DataSource_AWSCredential{
				AccessKeyId:     "AKIAEXAMPLE",
				SecretAccessKey: "secret-key",
			},
		},
	}}
	cfg, err := mapConfig(t, storepb.Engine_ELASTICSEARCH, config)
	require.NoError(t, err)
	require.Nil(t, cfg.Params)
	require.Equal(t, elasticsearchdriver.Options{OpenSearch: true, Region: "us-east-1"}, cfg.Options)
	key, err := cfg.AccessKeyProvider(context.Background())
	require.NoError(t, err)
	require.Equal(t, "AKIAEXAMPLE", key.ID)
}
