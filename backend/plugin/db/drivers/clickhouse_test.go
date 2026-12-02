package drivers

import (
	"context"
	"errors"
	"testing"

	omnidriver "github.com/bytebase/omni/driver"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
)

func TestClickHouseConfig(t *testing.T) {
	dataSource := &storepb.DataSource{
		Host:                      "db.example.com",
		Port:                      "9000",
		Username:                  "default",
		ExtraConnectionParameters: map[string]string{"max_threads": "3"},
	}
	cfg, err := clickhouseConfig(dataSource, "secret", "sales")
	require.NoError(t, err)
	require.Equal(t, "db.example.com", cfg.Host)
	require.Equal(t, "9000", cfg.Port)
	require.Equal(t, "sales", cfg.Database)
	require.Equal(t, "default", cfg.User)
	require.Equal(t, "secret", cfg.Password)
	require.Equal(t, map[string]string{"max_threads": "3"}, cfg.Params)
	require.Nil(t, cfg.TLS, "a data source without SSL leaves the client's own negotiation")

	dataSource.UseSsl = true
	cfg, err = clickhouseConfig(dataSource, "secret", "sales")
	require.NoError(t, err)
	require.NotNil(t, cfg.TLS)
	tlsConfig, err := cfg.TLS("db.example.com")
	require.NoError(t, err)
	require.NotNil(t, tlsConfig)

	// A host and port the driver cannot dial are refused at Open.
	_, err = newDriver(clickhouseSpec).Open(context.Background(), storepb.Engine_CLICKHOUSE, db.ConnectionConfig{DataSource: &storepb.DataSource{}})
	require.ErrorContains(t, err, "host must be set")
}

// TestClickHouseQueryConn pins the options and result shapes: a structured cell
// is its text, a caller's own EXPLAIN carries a typed plan, and truncation wins
// over the rows.
func TestClickHouseQueryConn(t *testing.T) {
	sess := &fakeSession{results: []*omnidriver.Result{
		{
			Statement: "SELECT m",
			Columns:   []omnidriver.Column{{Name: "m", TypeName: "Map(String, UInt8)"}},
			Rows:      [][]omnidriver.Value{{{Kind: omnidriver.Structured, String: "{'a':1}", Structured: map[string]any{"a": 1}}}},
		},
		{Statement: "EXPLAIN SELECT 1", Plan: &omnidriver.Plan{Format: "TEXT", Executed: true}},
		{Statement: "SELECT 2", Columns: []omnidriver.Column{{Name: "2", TypeName: "UInt8"}}, Truncated: true},
	}}
	d := fakeOmni(clickhouseSpec, &fakeDriver{sessions: []*fakeSession{sess}})
	results, err := d.QueryConn(context.Background(), "the script", db.QueryContext{
		Limit:                10,
		Explain:              true,
		Option:               &v1pb.QueryOption{ExplainFormat: v1pb.QueryOption_JSON},
		MaximumSQLResultSize: 1024,
	})
	require.NoError(t, err)
	require.Equal(t, omnidriver.QueryOptions{Limit: 10, Explain: true, ExplainFormat: "JSON", MaxResultBytes: 1024}, sess.opts)
	require.Equal(t, "{'a':1}", results[0].Rows[0].Values[0].GetStringValue())
	require.Equal(t, &v1pb.QueryResult_QueryPlan{Format: v1pb.QueryOption_TEXT, Executed: true}, results[1].QueryPlan)
	require.Contains(t, results[2].Error, "exceeds max allowed output size")
}

// TestClickHouseKeepsASessionThatSurvived pins the held session's fate after a
// failed statement: kept while the server still answers it, discarded once it
// does not, so the next call opens a new one.
func TestClickHouseKeepsASessionThatSurvived(t *testing.T) {
	ctx := context.Background()
	failing := func(survives bool) *fakeSession {
		return &fakeSession{queryFn: func(_ context.Context, statement string) ([]*omnidriver.Result, error) {
			if statement != "SELECT 1" {
				return []*omnidriver.Result{{Statement: statement, Err: errors.New("failed")}}, nil
			}
			if !survives {
				return nil, errors.New("driver: bad connection")
			}
			return []*omnidriver.Result{{Statement: statement}}, nil
		}}
	}
	healthy, poisoned := failing(true), failing(false)
	d := fakeOmni(clickhouseSpec, &fakeDriver{sessions: []*fakeSession{healthy, poisoned}})

	_, err := d.QueryConn(ctx, "SELECT nope", db.QueryContext{})
	require.NoError(t, err)
	require.Same(t, healthy, d.Session())

	d.SetSession(poisoned)
	_, err = d.QueryConn(ctx, "SELECT * FROM agg", db.QueryContext{})
	require.NoError(t, err)
	require.True(t, poisoned.closed)
	require.Nil(t, d.Session())
}

func TestClickHouseExecuteParsesTheTransactionDirective(t *testing.T) {
	fake := &fakeDriver{}
	_, err := fakeOmni(clickhouseSpec, fake).Execute(context.Background(), "-- txn-mode = off\nINSERT INTO t VALUES (1)", db.ExecuteOptions{CreateDatabase: true, MaximumRetries: 2})
	require.NoError(t, err)
	require.Equal(t, "INSERT INTO t VALUES (1)", fake.execScript)
	require.Equal(t, omnidriver.AutoCommit, fake.execOpts.Transaction)
	require.False(t, fake.execOpts.CreateDatabase)
	require.Zero(t, fake.execOpts.MaxRetries)
}
