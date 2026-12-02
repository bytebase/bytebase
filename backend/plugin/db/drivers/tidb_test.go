package drivers

import (
	"context"
	"testing"

	omnidriver "github.com/bytebase/omni/driver"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"

	// The review check parses with Bytebase's TiDB parser and runs the engine's
	// registered advisors, neither of which this package otherwise imports.
	_ "github.com/bytebase/bytebase/backend/plugin/advisor/tidb"
	_ "github.com/bytebase/bytebase/backend/plugin/parser/tidb"
)

func TestTiDBConfigMapsTheDataSource(t *testing.T) {
	config, err := tidbConfig(newDriver(tidbSpec), db.ConnectionConfig{
		DataSource: &storepb.DataSource{
			Host:                      "127.0.0.1",
			Port:                      "4000",
			Username:                  "root",
			ExtraConnectionParameters: map[string]string{"readTimeout": "30s"},
		},
		Password: "secret",
		ConnectionContext: db.ConnectionContext{
			DatabaseName:  "test",
			EngineVersion: "8.0.11-TiDB-v8.5.5",
		},
	})
	require.NoError(t, err)
	require.Equal(t, map[string]string{"readTimeout": "30s"}, config.Params)
	require.Equal(t, "test", config.Database)
	require.Equal(t, "secret", config.Password)
	require.Equal(t, "8.0.11-TiDB-v8.5.5", config.EngineVersion)
	require.Equal(t, "bytebase", config.ApplicationName)
}

// TestTiDBExecute pins that the transaction mode and MaximumRetries reach the
// driver while the isolation level does not.
func TestTiDBExecute(t *testing.T) {
	fake := &fakeDriver{}
	_, err := fakeOmni(tidbSpec, fake).Execute(context.Background(), "-- txn-mode = off\n-- txn-isolation = SERIALIZABLE\nINSERT INTO t VALUES (1);", db.ExecuteOptions{
		MaximumRetries: 3,
		CreateDatabase: true,
	})
	require.NoError(t, err)
	require.Equal(t, "INSERT INTO t VALUES (1);", fake.execScript)
	require.Equal(t, omnidriver.AutoCommit, fake.execOpts.Transaction)
	require.Equal(t, 3, fake.execOpts.MaxRetries)
	require.Empty(t, fake.execOpts.Isolation)
	require.False(t, fake.execOpts.CreateDatabase)
}

// TestTiDBQueryConnRefusesAZeroResultCap states the adapter's guard: the product
// reads MaximumSQLResultSize 0 as "no rows" and the contract reads it as "no
// cap", so the adapter refuses rather than read an unbounded result.
func TestTiDBQueryConnRefusesAZeroResultCap(t *testing.T) {
	_, err := newDriver(tidbSpec).QueryConn(context.Background(), "SELECT 1", db.QueryContext{})
	require.EqualError(t, err, "maximum SQL result size must be positive")
}

func TestTiDBQueryConn(t *testing.T) {
	sess := &fakeSession{results: []*omnidriver.Result{{Statement: "SELECT 1", Plan: &omnidriver.Plan{Format: "JSON"}}}}
	d := fakeOmni(tidbSpec, &fakeDriver{sessions: []*fakeSession{sess}})
	results, err := d.QueryConn(context.Background(), "SELECT 1", db.QueryContext{
		Schema:               "app",
		Explain:              true,
		MaximumSQLResultSize: 1 << 20,
		Option:               &v1pb.QueryOption{ExplainFormat: v1pb.QueryOption_JSON},
	})
	require.NoError(t, err)
	require.Equal(t, omnidriver.QueryOptions{Schema: "app", Explain: true, ExplainFormat: "JSON", MaxResultBytes: 1 << 20}, sess.opts)
	require.Equal(t, v1pb.QueryOption_JSON, results[0].GetQueryPlan().GetFormat())
}
