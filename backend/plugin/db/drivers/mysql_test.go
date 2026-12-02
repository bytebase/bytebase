package drivers

import (
	"context"
	"testing"

	odriver "github.com/bytebase/omni/driver"
	mariadbd "github.com/bytebase/omni/mariadb/driver"
	mysqld "github.com/bytebase/omni/mysql/driver"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
)

func TestMySQLFamilyOpenRoutesToTheEngineDriver(t *testing.T) {
	ctx := context.Background()
	config := db.ConnectionConfig{
		DataSource:        &storepb.DataSource{Host: "127.0.0.1", Port: "3306", Username: "root"},
		Password:          "secret",
		ConnectionContext: db.ConnectionContext{DatabaseName: "appdb"},
	}
	for _, tc := range []struct {
		spec spec
		want odriver.Driver
	}{
		{mysqlSpec, (*mysqld.Driver)(nil)},
		{mariadbSpec, (*mariadbd.Driver)(nil)},
	} {
		opened, err := newDriver(tc.spec).Open(ctx, storepb.Engine_MYSQL, config)
		require.NoError(t, err)
		require.IsType(t, tc.want, opened.(*Driver).Driver)
		require.True(t, opened.(*Driver).WithInstanceMetadata)
		require.NoError(t, opened.Close(ctx))
	}

	_, err := newDriver(mysqlSpec).Open(ctx, storepb.Engine_MYSQL, db.ConnectionConfig{})
	require.ErrorContains(t, err, "a data source is required")
}

func TestMySQLFamilyQueryConn(t *testing.T) {
	ctx := context.Background()
	sess := &fakeSession{results: []*odriver.Result{{
		Statement: "SELECT id FROM t",
		Columns:   []odriver.Column{{Name: "id", TypeName: "INT"}},
		Rows:      [][]odriver.Value{{{Kind: odriver.Int64, Int64: 1}}},
	}}}
	fake := &fakeDriver{sessions: []*fakeSession{sess}}
	d := fakeOmni(mysqlSpec, fake)

	results, err := d.QueryConn(ctx, "SELECT id FROM t", db.QueryContext{
		Limit:                10,
		MaximumSQLResultSize: 1 << 20,
		Option:               &v1pb.QueryOption{ExplainFormat: v1pb.QueryOption_JSON},
	})
	require.NoError(t, err)
	require.Equal(t, odriver.QueryOptions{Limit: 10, ExplainFormat: "JSON", MaxResultBytes: 1 << 20}, sess.opts)
	require.Equal(t, int64(1), results[0].Rows[0].Values[0].GetInt64Value())

	// A zero cap means "no rows" to the product and "no cap" to the contract,
	// so the driver is handed one byte. The held session is reused.
	_, err = d.QueryConn(ctx, "CALL p()", db.QueryContext{MaskingEnabled: true})
	require.NoError(t, err)
	require.Equal(t, odriver.QueryOptions{MaxResultBytes: 1, MaskingEnabled: true}, sess.opts)
	require.Equal(t, 1, fake.opened)
}

// TestMySQLFamilyExecute pins that the transaction mode and isolation reach the
// driver while CreateDatabase and MaximumRetries do not.
func TestMySQLFamilyExecute(t *testing.T) {
	fake := &fakeDriver{}
	_, err := fakeOmni(mysqlSpec, fake).Execute(context.Background(), "-- txn-mode = on\n-- txn-isolation = READ COMMITTED\nINSERT INTO t VALUES (1);", db.ExecuteOptions{
		CreateDatabase: true,
		MaximumRetries: 3,
	})
	require.NoError(t, err)
	require.Equal(t, "INSERT INTO t VALUES (1);", fake.execScript)
	require.Equal(t, odriver.Transactional, fake.execOpts.Transaction)
	require.Equal(t, odriver.ReadCommitted, fake.execOpts.Isolation)
	require.False(t, fake.execOpts.CreateDatabase)
	require.Zero(t, fake.execOpts.MaxRetries)
}

func TestMySQLFamilyProbe(t *testing.T) {
	ctx := context.Background()
	sess := &fakeSession{queryFn: func(_ context.Context, statement string) ([]*odriver.Result, error) {
		if statement != "EXPLAIN SELECT @probe_marker" {
			return []*odriver.Result{{Statement: statement}}, nil
		}
		return []*odriver.Result{{Statement: "ignored"}, {
			Statement: statement,
			Columns:   []odriver.Column{{Name: "id", TypeName: "INT"}},
			Rows:      [][]odriver.Value{{{Kind: odriver.Int64, Int64: 1}}},
		}}, nil
	}}
	d := fakeOmni(mysqlSpec, &fakeDriver{sessions: []*fakeSession{sess}})
	res, err := db.ProberOf(d).Probe(ctx, db.ProbeContext{PreExecutions: []string{"", "SET @probe_marker = 1"}}, "EXPLAIN SELECT @probe_marker")
	require.NoError(t, err)
	require.Equal(t, []string{"START TRANSACTION", "SET @probe_marker = 1", "EXPLAIN SELECT @probe_marker", "ROLLBACK"}, sess.statements)
	require.True(t, sess.closed)
	require.Equal(t, [][]any{{int64(1)}}, res.Rows, "the last result is the probe's")

	// Autocommit takes pre-executions and runs no transaction control.
	sess = &fakeSession{}
	d = fakeOmni(mysqlSpec, &fakeDriver{sessions: []*fakeSession{sess}})
	_, err = db.ProberOf(d).Probe(ctx, db.ProbeContext{Autocommit: true, PreExecutions: []string{"SET @a = 1"}}, "EXPLAIN SELECT @a")
	require.NoError(t, err)
	require.Equal(t, []string{"SET @a = 1", "EXPLAIN SELECT @a"}, sess.statements)
}
