package drivers

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	omnidriver "github.com/bytebase/omni/driver"
	omnidynamodb "github.com/bytebase/omni/dynamodb/driver"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/util"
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

// setDynamoDBHermeticAWSEnv pins base credentials and points STS at an unroutable local
// endpoint so Open never reaches real AWS: an attempted AssumeRole fails fast
// and deterministically instead of depending on ambient credentials or network.
func setDynamoDBHermeticAWSEnv(t *testing.T) {
	t.Setenv("AWS_ACCESS_KEY_ID", "AKIAIOSFODNN7EXAMPLE")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY")
	t.Setenv("AWS_SESSION_TOKEN", "")
	t.Setenv("AWS_ENDPOINT_URL_STS", "http://127.0.0.1:1")
	t.Setenv("AWS_MAX_ATTEMPTS", "1")
	t.Setenv("AWS_PROFILE", "")
	missing := filepath.Join(t.TempDir(), "nonexistent")
	t.Setenv("AWS_CONFIG_FILE", missing)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", missing)
}

func TestDynamoDBOpenAssumesRoleWhenRoleArnSet(t *testing.T) {
	setDynamoDBHermeticAWSEnv(t)

	d := newDriver(dynamodbSpec)
	_, err := d.Open(context.Background(), storepb.Engine_DYNAMODB, db.ConnectionConfig{
		ConnectionContext: db.ConnectionContext{InstanceID: "dynamodb-test"},
		DataSource: &storepb.DataSource{
			Region: "us-east-1",
			IamExtension: &storepb.DataSource_AwsCredential{
				AwsCredential: &storepb.DataSource_AWSCredential{
					RoleArn: "arn:aws:iam::123456789012:role/bytebase-test-role",
				},
			},
		},
	})
	require.ErrorContains(t, err, "failed to assume role")
}

func TestDynamoDBOpenWithoutRoleArnSkipsAssumeRole(t *testing.T) {
	setDynamoDBHermeticAWSEnv(t)

	d := newDriver(dynamodbSpec)
	opened, err := d.Open(context.Background(), storepb.Engine_DYNAMODB, db.ConnectionConfig{
		ConnectionContext: db.ConnectionContext{InstanceID: "dynamodb-test"},
		DataSource: &storepb.DataSource{
			Region: "us-east-1",
			IamExtension: &storepb.DataSource_AwsCredential{
				AwsCredential: &storepb.DataSource_AWSCredential{
					AccessKeyId:     "AKIAIOSFODNN7EXAMPLE",
					SecretAccessKey: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
				},
			},
		},
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = opened.Close(context.Background()) })
}

// TestDynamoDBConfigCarriesTheAccount pins the data source parameter that names
// the pseudo database, so the driver need not ask STS.
func TestDynamoDBConfigCarriesTheAccount(t *testing.T) {
	setDynamoDBHermeticAWSEnv(t)
	cfg, err := dynamodbConfig(context.Background(), db.ConnectionConfig{DataSource: &storepb.DataSource{
		Region:                    "us-east-1",
		ExtraConnectionParameters: map[string]string{"accountId": "999999999999"},
		IamExtension: &storepb.DataSource_AwsCredential{AwsCredential: &storepb.DataSource_AWSCredential{
			AccessKeyId:     "AKIAIOSFODNN7EXAMPLE",
			SecretAccessKey: "secret",
			SessionToken:    "token",
		}},
	}})
	require.NoError(t, err)
	require.Equal(t, map[string]string{
		omnidynamodb.ParamRegion:       "us-east-1",
		omnidynamodb.ParamAccountID:    "999999999999",
		omnidynamodb.ParamSessionToken: "token",
	}, cfg.Params)
	require.Equal(t, "AKIAIOSFODNN7EXAMPLE", cfg.User)
	require.Equal(t, "secret", cfg.Password)
}

func dynamoDBConvertedValue(t *testing.T, value omnidriver.Value) *v1pb.RowValue {
	t.Helper()
	d := fakeOmni(dynamodbSpec, &fakeDriver{sessions: []*fakeSession{{results: []*omnidriver.Result{{
		Statement: `SELECT * FROM "t"`,
		Columns:   []omnidriver.Column{{Name: "c"}},
		Rows:      [][]omnidriver.Value{{value}},
	}}}}})
	got, err := d.QueryConn(context.Background(), `SELECT * FROM "t"`, db.QueryContext{})
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Len(t, got[0].Rows, 1)
	return got[0].Rows[0].Values[0]
}

func TestDynamoDBConvertValue(t *testing.T) {
	require.Equal(t, util.NullRowValue, dynamoDBConvertedValue(t, omnidriver.Value{Kind: omnidriver.Null}))
	require.True(t, dynamoDBConvertedValue(t, omnidriver.Value{Kind: omnidriver.Bool, Bool: true}).GetBoolValue())
	require.Equal(t, []byte{0, 1, 2}, dynamoDBConvertedValue(t, omnidriver.Value{Kind: omnidriver.Bytes, Bytes: []byte{0, 1, 2}}).GetBytesValue())
	require.Equal(t, "hello", dynamoDBConvertedValue(t, omnidriver.Value{Kind: omnidriver.String, String: "hello"}).GetStringValue())
	require.Equal(t, `{"a":1}`, dynamoDBConvertedValue(t, omnidriver.Value{
		Kind:       omnidriver.Structured,
		Structured: map[string]any{"a": float64(1)},
	}).GetStringValue())
}

func TestDynamoDBQueryConn(t *testing.T) {
	sess := &fakeSession{results: []*omnidriver.Result{
		{Statement: `SELECT * FROM "users"`, Columns: []omnidriver.Column{{Name: "pk", TypeName: "String"}}, Truncated: true},
		{Statement: `SELECT * FROM "fail"`, Err: errors.New("ValidationException: statement failed")},
	}}
	got, err := fakeOmni(dynamodbSpec, &fakeDriver{sessions: []*fakeSession{sess}}).QueryConn(context.Background(), `SELECT * FROM "users"; SELECT * FROM "fail"`, db.QueryContext{
		Limit:                5,
		Explain:              true,
		MaximumSQLResultSize: 64,
	})
	require.NoError(t, err)
	require.True(t, sess.closed)
	require.Equal(t, omnidriver.QueryOptions{Limit: 5, Explain: true, MaxResultBytes: 64}, sess.opts)
	require.Equal(t, util.FormatMaximumSQLResultSizeMessage(64), got[0].Error)
	require.Equal(t, "ValidationException: statement failed", got[1].Error)
}
