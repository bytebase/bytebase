package drivers

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect"
	omnicosmosdb "github.com/bytebase/omni/cosmosdb/driver"
	omnidriver "github.com/bytebase/omni/driver"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"

	// Registers the CosmosDB query validator that QueryConn calls.
	_ "github.com/bytebase/bytebase/backend/plugin/parser/cosmosdb"
)

func TestCosmosDBConnectionConfigMapsTheCredential(t *testing.T) {
	secret, err := cosmosdbConfig(&storepb.DataSource{
		Host: "https://account.documents.azure.com:443/",
		IamExtension: &storepb.DataSource_AzureCredential_{
			AzureCredential: &storepb.DataSource_AzureCredential{
				TenantId:     "tenant",
				ClientId:     "client",
				ClientSecret: "secret",
			},
		},
	}, "sales")
	require.NoError(t, err)
	require.Equal(t, "sales", secret.Database)
	require.Equal(t, omnicosmosdb.AuthClientSecret, secret.Params[omnicosmosdb.ParamAuth])
	require.Equal(t, "tenant", secret.Params[omnicosmosdb.ParamTenantID])
	require.Equal(t, "client", secret.User)
	require.Equal(t, "secret", secret.Password)

	fallback, err := cosmosdbConfig(&storepb.DataSource{Host: "https://account.documents.azure.com:443/"}, "")
	require.NoError(t, err)
	require.Equal(t, omnicosmosdb.AuthDefault, fallback.Params[omnicosmosdb.ParamAuth])
	require.Empty(t, fallback.Password)

	_, err = cosmosdbConfig(nil, "")
	require.ErrorContains(t, err, "a data source is required")
}

func TestCosmosDBConnectionConfigEmulatorInDev(t *testing.T) {
	require.True(t, common.IsDev(), "test builds run in dev mode")

	for _, endpoint := range []string{
		"https://localhost:8081",
		"https://127.0.0.1:8081",
		"https://host.docker.internal:8081",
	} {
		cfg, err := cosmosdbConfig(&storepb.DataSource{Host: endpoint}, "testdb")
		require.NoError(t, err, endpoint)
		require.Equal(t, map[string]string{omnicosmosdb.ParamEmulator: "true"}, cfg.Params)
		require.Empty(t, cfg.Password)
	}

	require.False(t, isLocalhostEndpoint("https://account.documents.azure.com:443/"))
	require.False(t, isLocalhostEndpoint("://bad-url"))
}

// TestCosmosDBAdapterBoundaryWithoutAnAccount covers what the adapter answers
// before it reaches an account — no pool, no Executor — and the query argument
// check the API depends on.
func TestCosmosDBAdapterBoundaryWithoutAnAccount(t *testing.T) {
	driver := newDriver(cosmosdbSpec)

	_, err := driver.Execute(context.Background(), "SELECT * FROM c", db.ExecuteOptions{})
	require.Equal(t, connect.CodeUnimplemented, connect.CodeOf(err))

	_, err = driver.QueryConn(context.Background(), "SELECT * FROM c", db.QueryContext{})
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "a container is required")
}

func TestCosmosDBQueryConn(t *testing.T) {
	ctx := context.Background()
	sess := &fakeSession{results: []*omnidriver.Result{{
		Statement: "SELECT c.name FROM c",
		Columns:   []omnidriver.Column{{Name: "result", TypeName: "TEXT"}},
		Rows:      [][]omnidriver.Value{{{Kind: omnidriver.String, String: `{"name":"city-1"}`}}},
		Plan:      &omnidriver.Plan{Format: "JSON"},
	}}}
	results, err := fakeOmni(cosmosdbSpec, &fakeDriver{sessions: []*fakeSession{sess}}).QueryConn(ctx, "SELECT c.name FROM c", db.QueryContext{
		Container:            "cities",
		Limit:                7,
		Explain:              true,
		MaximumSQLResultSize: 4096,
	})
	require.NoError(t, err)
	require.True(t, sess.closed)
	require.Equal(t, omnidriver.QueryOptions{Schema: "cities", Limit: 7, Explain: true, MaxResultBytes: 4096}, sess.opts)
	require.Equal(t, `{"name":"city-1"}`, results[0].Rows[0].Values[0].GetStringValue())
	require.Equal(t, v1pb.QueryOption_JSON, results[0].GetQueryPlan().GetFormat())

	_, err = newDriver(cosmosdbSpec).QueryConn(ctx, "SELECT FROM WHERE", db.QueryContext{Container: "cities"})
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "invalid SQL is refused before a session opens")

	sess = &fakeSession{results: []*omnidriver.Result{{Statement: "SELECT * FROM c", Err: errors.New("container not found")}}}
	results, err = fakeOmni(cosmosdbSpec, &fakeDriver{sessions: []*fakeSession{sess}}).QueryConn(ctx, "SELECT * FROM c", db.QueryContext{Container: "missing"})
	require.Nil(t, results)
	require.Equal(t, connect.CodeInternal, connect.CodeOf(err))
	require.ErrorContains(t, err, "container not found")
}
