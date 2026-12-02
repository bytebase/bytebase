package drivers

import (
	"context"
	"testing"

	omnidriver "github.com/bytebase/omni/driver"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/util"
)

func TestRedisQueryConnRejectsUnknownOption(t *testing.T) {
	_, err := newDriver(redisSpec).QueryConn(context.Background(), "GET key", db.QueryContext{
		Option: &v1pb.QueryOption{RedisRunCommandsOn: v1pb.QueryOption_RedisRunCommandsOn(99)},
	})
	require.ErrorContains(t, err, "unknown RedisRunCommandOn enum")
}

// TestRedisToRowValue holds the contract value shapes Redis reports: an answer is
// text, an array position is an int, and a missing key is NULL.
func TestRedisToRowValue(t *testing.T) {
	require.Equal(t, util.NullRowValue, redisQueryResultOptions.ConvertValue(omnidriver.Value{Kind: omnidriver.Null}))
	require.Equal(t, int32(2), redisQueryResultOptions.ConvertValue(omnidriver.Value{Kind: omnidriver.Int32, Int64: 2}).GetInt32Value())
	require.Equal(t, "value", redisQueryResultOptions.ConvertValue(omnidriver.Value{Kind: omnidriver.String, String: "value"}).GetStringValue())
}

func TestRedisAddresses(t *testing.T) {
	require.Equal(t, "127.0.0.1:6379", joinHostPort("127.0.0.1", "6379"))
	require.Equal(t, "redis.example.com:6379", joinHostPort("redis.example.com", "6379"))
	require.Equal(t, "[2001:db8::1]:6379", joinHostPort("2001:db8::1", "6379"))
	require.Equal(t, "[2001:db8::1]:6379", joinHostPort("[2001:db8::1]", "6379"))

	ds := &storepb.DataSource{
		Host: "2001:db8::1",
		Port: "6379",
		AdditionalAddresses: []*storepb.DataSource_Address{
			{Host: "[2001:db8::2]", Port: "6380"},
			{Host: "node3.example.com", Port: "6381"},
		},
	}
	require.Equal(t, "[2001:db8::1]:6379,[2001:db8::2]:6380,node3.example.com:6381", redisAddresses(ds))
}

func TestRedisOpenConfigValidation(t *testing.T) {
	ctx := context.Background()

	t.Run("unsupported redis type is rejected", func(t *testing.T) {
		_, err := newDriver(redisSpec).Open(ctx, storepb.Engine_REDIS, db.ConnectionConfig{
			DataSource: &storepb.DataSource{
				Host:      "127.0.0.1",
				Port:      "6379",
				RedisType: storepb.DataSource_RedisType(99),
			},
		})
		require.ErrorContains(t, err, "unsupported redis type")
	})

	t.Run("invalid TLS material fails at Open", func(t *testing.T) {
		_, err := newDriver(redisSpec).Open(ctx, storepb.Engine_REDIS, db.ConnectionConfig{
			DataSource: &storepb.DataSource{
				Host:   "127.0.0.1",
				Port:   "6379",
				UseSsl: true,
				SslKey: "orphan-key",
			},
		})
		require.ErrorContains(t, err, "redis: failed to get tls config")
	})

	t.Run("standalone, sentinel, and cluster topologies open lazily without dialing", func(t *testing.T) {
		for _, ds := range []*storepb.DataSource{
			{Host: "127.0.0.1", Port: "6379", RedisType: storepb.DataSource_STANDALONE},
			{Host: "127.0.0.1", Port: "26379", RedisType: storepb.DataSource_SENTINEL, MasterName: "mymaster"},
			{Host: "127.0.0.1", Port: "7000", RedisType: storepb.DataSource_CLUSTER},
		} {
			d, err := newDriver(redisSpec).Open(ctx, storepb.Engine_REDIS, db.ConnectionConfig{
				DataSource:        ds,
				ConnectionContext: db.ConnectionContext{DatabaseName: "0"},
			})
			require.NoError(t, err)
			require.NoError(t, d.Close(ctx))
		}
	})
}

type fakeRedisClusterSession struct {
	fakeSession
	allNodesCalled bool
}

func (s *fakeRedisClusterSession) QueryAllNodes(ctx context.Context, script string, opts omnidriver.QueryOptions) ([]*omnidriver.Result, error) {
	s.allNodesCalled = true
	return s.Query(ctx, script, opts)
}

// redisSessionDriver hands out one session of any type.
type redisSessionDriver struct {
	fakeDriver
	session omnidriver.Session
}

func (f *redisSessionDriver) Session(context.Context) (omnidriver.Session, error) {
	return f.session, nil
}

func TestRedisAdapterSeam(t *testing.T) {
	ctx := context.Background()

	t.Run("QueryConn dispatches ALL_NODES and rejects it on a non-cluster session", func(t *testing.T) {
		clusterSess := &fakeRedisClusterSession{fakeSession: fakeSession{results: []*omnidriver.Result{{
			Statement: "DBSIZE",
			Columns:   []omnidriver.Column{{Name: "#", TypeName: "INT"}, {Name: "Value", TypeName: "TEXT"}},
			Rows:      [][]omnidriver.Value{{{Kind: omnidriver.Int32, Int64: 1}, {Kind: omnidriver.String, String: "2"}}},
		}}}}
		d := &Driver{spec: redisSpec, OmniAdapter: util.OmniAdapter{Driver: &redisSessionDriver{session: clusterSess}}}
		got, err := d.QueryConn(ctx, "DBSIZE", db.QueryContext{
			Explain:              true,
			MaximumSQLResultSize: 1024,
			Option:               &v1pb.QueryOption{RedisRunCommandsOn: v1pb.QueryOption_ALL_NODES},
		})
		require.NoError(t, err)
		require.True(t, clusterSess.allNodesCalled)
		require.True(t, clusterSess.closed)
		require.Equal(t, omnidriver.QueryOptions{Explain: true, MaxResultBytes: 1024}, clusterSess.opts)
		require.Equal(t, "2", got[0].Rows[0].Values[1].GetStringValue())

		standaloneSess := &fakeSession{}
		_, err = fakeOmni(redisSpec, &fakeDriver{sessions: []*fakeSession{standaloneSess}}).QueryConn(ctx, "DBSIZE", db.QueryContext{
			Option: &v1pb.QueryOption{RedisRunCommandsOn: v1pb.QueryOption_ALL_NODES},
		})
		require.ErrorContains(t, err, "expect *redis.ClusterClient")
		require.True(t, standaloneSess.closed)
	})

	t.Run("Execute forwards CreateDatabase", func(t *testing.T) {
		fake := &fakeDriver{}
		_, err := fakeOmni(redisSpec, fake).Execute(ctx, "SET a 1\nGET a", db.ExecuteOptions{CreateDatabase: true})
		require.NoError(t, err)
		require.True(t, fake.execOpts.CreateDatabase)
	})
}
