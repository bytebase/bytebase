package drivers

import (
	"context"
	"crypto/tls"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	omnidriver "github.com/bytebase/omni/driver"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
	dbutil "github.com/bytebase/bytebase/backend/plugin/db/util"
)

func TestESOpenWithAWSAuth(t *testing.T) {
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

func TestESSecure(t *testing.T) {
	require.True(t, elasticsearchSecure(&storepb.DataSource{UseSsl: true}))
	require.True(t, elasticsearchSecure(&storepb.DataSource{Host: "https://search.example.com"}))
	require.True(t, elasticsearchSecure(&storepb.DataSource{AuthenticationType: storepb.DataSource_AWS_RDS_IAM}))
	require.False(t, elasticsearchSecure(&storepb.DataSource{Host: "search.example.com", Port: "9200"}))
}

func TestESOpenWithAnSSHHost(t *testing.T) {
	_, err := newDriver(elasticsearchSpec).Open(context.Background(), storepb.Engine_ELASTICSEARCH, db.ConnectionConfig{
		DataSource: &storepb.DataSource{
			Host:     "127.0.0.1",
			Port:     "9200",
			Username: "elastic",
			SshHost:  "127.0.0.1",
			SshPort:  "1",
		},
		Password: "password123",
	})
	require.ErrorContains(t, err, "127.0.0.1:1")
}

func TestESTLSConfig(t *testing.T) {
	t.Run("use_ssl with no material encrypts without verifying", func(t *testing.T) {
		tlsConfig, err := elasticsearchTLSConfig(&storepb.DataSource{UseSsl: true})
		require.NoError(t, err)
		require.True(t, tlsConfig.InsecureSkipVerify)
		require.Equal(t, uint16(tls.VersionTLS12), tlsConfig.MinVersion)
	})

	t.Run("a CA certificate becomes the endpoint's roots", func(t *testing.T) {
		certificate := esServerCertificatePEM(t)
		tlsConfig, err := elasticsearchTLSConfig(&storepb.DataSource{UseSsl: true, SslCa: certificate})
		require.NoError(t, err)
		require.NotNil(t, tlsConfig.RootCAs)
		require.Equal(t, uint16(tls.VersionTLS12), tlsConfig.MinVersion)
	})

	t.Run("a host with its own scheme is verified by the name inside it", func(t *testing.T) {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()
		ca := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}))
		for _, host := range []string{"127.0.0.1", "https://127.0.0.1", "https://127.0.0.1:9200"} {
			tlsConfig, err := elasticsearchTLSConfig(&storepb.DataSource{Host: host, UseSsl: true, VerifyTlsCertificate: true, SslCa: ca})
			require.NoError(t, err, host)
			client := &http.Client{Transport: &http.Transport{TLSClientConfig: tlsConfig}}
			resp, err := client.Get(server.URL)
			require.NoError(t, err, host)
			require.NoError(t, resp.Body.Close())
		}
	})

	t.Run("a CA that is not a certificate is an error", func(t *testing.T) {
		_, err := elasticsearchTLSConfig(&storepb.DataSource{UseSsl: true, SslCa: "not a certificate"})
		require.ErrorContains(t, err, "failed to add CA certificate")
	})
}

func esServerCertificatePEM(t *testing.T) string {
	t.Helper()
	server := httptest.NewTLSServer(http.NotFoundHandler())
	defer server.Close()
	certificate := server.Certificate()
	require.NotNil(t, certificate)
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate.Raw}))
}

func TestESQueryConnAdapterSeam(t *testing.T) {
	t.Run("statement error fails the call", func(t *testing.T) {
		sess := &fakeSession{
			results: []*omnidriver.Result{
				{Statement: "GET /alpha/_doc/1\n"},
				{Statement: "GET /nope/_search\n", Err: errors.New("request failed with status code 500: index_not_found_exception")},
			},
		}
		driver := fakeOmni(elasticsearchSpec, &fakeDriver{sessions: []*fakeSession{sess}})

		results, err := driver.QueryConn(context.Background(), "GET /alpha/_doc/1\nGET /nope/_search", db.QueryContext{})
		require.Nil(t, results)
		require.True(t, sess.closed)
		require.ErrorContains(t, err, "index_not_found_exception")
	})

	t.Run("forwards explain and formats truncation message", func(t *testing.T) {
		const capBytes = int64(1)
		sess := &fakeSession{
			results: []*omnidriver.Result{{
				Statement: "POST /alpha/_search\n{\"profile\":true}\n",
				Columns:   []omnidriver.Column{{Name: "profile", TypeName: "ignored"}},
				Rows:      [][]omnidriver.Value{{{Kind: omnidriver.String, String: `{"profile":{}}`}}},
				Plan:      &omnidriver.Plan{Format: "JSON", Executed: true},
				Truncated: true,
			}},
		}
		driver := fakeOmni(elasticsearchSpec, &fakeDriver{sessions: []*fakeSession{sess}})

		results, err := driver.QueryConn(context.Background(), "POST /alpha/_search\n{}", db.QueryContext{
			Explain:              true,
			MaximumSQLResultSize: capBytes,
		})
		require.NoError(t, err)
		require.Equal(t, omnidriver.QueryOptions{Explain: true, MaxResultBytes: capBytes}, sess.opts)
		require.Len(t, results, 1)
		require.Empty(t, results[0].ColumnTypeNames)
		require.Equal(t, dbutil.FormatMaximumSQLResultSizeMessage(capBytes), results[0].Error)
		require.Equal(t, &v1pb.QueryResult_QueryPlan{Format: v1pb.QueryOption_JSON, Executed: true}, results[0].GetQueryPlan())
	})
}

// A managed OpenSearch domain's refusal names the role that could not be
// assumed, which is what a support case reads.
func TestESPingKeepsTheAWSHints(t *testing.T) {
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
			d := &Driver{
				spec:        elasticsearchSpec,
				OmniAdapter: dbutil.OmniAdapter{Driver: &fakeDriver{pingErr: errors.New(tc.inner)}},
				config:      db.ConnectionConfig{DataSource: tc.dataSource},
			}
			require.EqualError(t, d.Ping(context.Background()), tc.want)
		})
	}
}

func TestESToRowValue(t *testing.T) {
	sess := &fakeSession{
		results: []*omnidriver.Result{{
			Statement: "GET /alpha/_doc/1\n",
			Columns:   []omnidriver.Column{{Name: "a"}, {Name: "b"}},
			Rows:      [][]omnidriver.Value{{{Kind: omnidriver.String, String: "alpha"}, {Kind: omnidriver.Null}}},
		}},
	}
	results, err := fakeOmni(elasticsearchSpec, &fakeDriver{sessions: []*fakeSession{sess}}).QueryConn(context.Background(), "GET /alpha/_doc/1", db.QueryContext{})
	require.NoError(t, err)
	require.Len(t, results, 1)
	require.Equal(t, []*v1pb.RowValue{
		{Kind: &v1pb.RowValue_StringValue{StringValue: "alpha"}},
		dbutil.NullRowValue,
	}, results[0].Rows[0].Values)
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
	_, isCache := sigV4.Credentials.(*aws.CredentialsCache)
	require.True(t, isCache)
}
