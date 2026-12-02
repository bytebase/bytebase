package drivers

import (
	"context"
	"errors"
	"testing"

	odriver "github.com/bytebase/omni/driver"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
)

func TestElasticsearchOpen(t *testing.T) {
	for _, tc := range []struct {
		name    string
		config  db.ConnectionConfig
		wantErr string
	}{
		{
			name: "missing region",
			config: db.ConnectionConfig{
				DataSource: &storepb.DataSource{
					Host:               "search-test.us-east-1.es.amazonaws.com",
					Port:               "443",
					AuthenticationType: storepb.DataSource_AWS_RDS_IAM,
				},
			},
			wantErr: "region is required for AWS IAM authentication",
		},
		{
			name: "basic auth",
			config: db.ConnectionConfig{
				DataSource: &storepb.DataSource{
					Host:               "localhost",
					Port:               "9200",
					Username:           "elastic",
					AuthenticationType: storepb.DataSource_PASSWORD,
				},
				Password: "password123",
			},
		},
		{
			name: "a host that names https",
			config: db.ConnectionConfig{
				DataSource: &storepb.DataSource{
					Host:     "https://localhost",
					Port:     "9200",
					Username: "elastic",
				},
				Password: "password123",
			},
		},
		{
			name: "a host that contradicts use_ssl",
			config: db.ConnectionConfig{
				DataSource: &storepb.DataSource{
					Host:     "http://localhost",
					Port:     "9200",
					Username: "elastic",
					UseSsl:   true,
				},
				Password: "password123",
			},
			wantErr: "but TLS is required",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := newDriver(elasticsearchSpec).Open(context.Background(), storepb.Engine_ELASTICSEARCH, tc.config)
			if tc.wantErr != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestElasticsearchSecure(t *testing.T) {
	require.True(t, elasticsearchSecure(&storepb.DataSource{UseSsl: true}))
	require.True(t, elasticsearchSecure(&storepb.DataSource{Host: "https://search.example.com"}))
	require.True(t, elasticsearchSecure(&storepb.DataSource{AuthenticationType: storepb.DataSource_AWS_RDS_IAM}))
	require.False(t, elasticsearchSecure(&storepb.DataSource{Host: "search.example.com", Port: "9200"}))
}

func TestElasticsearchTLSConfig(t *testing.T) {
	// A managed domain with no TLS settings encrypts without verifying.
	tlsConfig, err := elasticsearchTLSConfig(&storepb.DataSource{AuthenticationType: storepb.DataSource_AWS_RDS_IAM}, "search.example.com")
	require.NoError(t, err)
	require.True(t, tlsConfig.InsecureSkipVerify)
	require.Nil(t, tlsConfig.VerifyPeerCertificate)

	// A CA that is not a certificate is an error, verified against or not.
	_, err = elasticsearchTLSConfig(&storepb.DataSource{UseSsl: true, SslCa: "not a certificate"}, "search.example.com")
	require.ErrorContains(t, err, "failed to add CA certificate")
}

// TestElasticsearchQueryFailsTheCall pins that a failed request answers none of
// the results before it.
func TestElasticsearchQueryFailsTheCall(t *testing.T) {
	session := &fakeSession{results: []*odriver.Result{{}, {Err: errors.New("index_not_found_exception")}}}
	results, err := fakeOmni(elasticsearchSpec, &fakeDriver{sessions: []*fakeSession{session}}).QueryConn(context.Background(), "GET /nope/_search", db.QueryContext{})
	require.Nil(t, results)
	require.EqualError(t, err, "index_not_found_exception")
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
			d := fakeOmni(elasticsearchSpec, &fakeDriver{pingErr: errors.New(tc.inner)})
			d.config = db.ConnectionConfig{DataSource: tc.dataSource}
			require.EqualError(t, d.Ping(context.Background()), tc.want)
		})
	}
}

func TestOpenSearchSigV4(t *testing.T) {
	_, err := openSearchSigV4(context.Background(), db.ConnectionConfig{DataSource: &storepb.DataSource{
		Host:               "search.us-east-1.es.amazonaws.com",
		AuthenticationType: storepb.DataSource_AWS_RDS_IAM,
	}})
	require.ErrorContains(t, err, "region is required for AWS IAM authentication")

	sigV4, err := openSearchSigV4(context.Background(), db.ConnectionConfig{DataSource: &storepb.DataSource{
		Host:               "search.us-east-1.es.amazonaws.com",
		Region:             "us-east-1",
		AuthenticationType: storepb.DataSource_AWS_RDS_IAM,
		IamExtension: &storepb.DataSource_AwsCredential{
			AwsCredential: &storepb.DataSource_AWSCredential{
				AccessKeyId:     "AKIAEXAMPLE",
				SecretAccessKey: "secret-key",
			},
		},
	}})
	require.NoError(t, err)
	require.Equal(t, "us-east-1", sigV4.Region)
	credentials, err := sigV4.Credentials.Retrieve(context.Background())
	require.NoError(t, err)
	require.Equal(t, "AKIAEXAMPLE", credentials.AccessKeyID)
}
