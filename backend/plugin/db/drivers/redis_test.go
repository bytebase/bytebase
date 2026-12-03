package drivers

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	odriver "github.com/bytebase/omni/driver"
	redisdriver "github.com/bytebase/omni/redis/driver"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common/testcontainer"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
)

func TestRedisOptions(t *testing.T) {
	config := testConnection()
	config.DataSource.MasterName = "m"
	require.Equal(t, redisdriver.Options{}, redisOptions(config))
	config.DataSource.RedisType = storepb.DataSource_CLUSTER
	require.Equal(t, redisdriver.Options{Type: redisdriver.Cluster}, redisOptions(config))
	// The data source's login is the sentinels'.
	config.DataSource.RedisType = storepb.DataSource_SENTINEL
	require.Equal(t, redisdriver.Options{Type: redisdriver.Sentinel, MasterName: "m", SentinelUser: "dba", SentinelPassword: "secret"}, redisOptions(config))
}

// TestRedisTunnelIgnoresDeadlines holds a tunneled connection to taking the
// deadlines go-redis sets on it, which an ssh channel refuses.
func TestRedisTunnelIgnoresDeadlines(t *testing.T) {
	sshServer := testcontainer.NewSSHServer(t)
	config := testConnection()
	ds := config.DataSource
	ds.SshHost, ds.SshPort, ds.SshUser, ds.SshPrivateKey = sshServer.GetHost(), sshServer.GetPort(), sshServer.GetUser(), sshServer.GetPrivateKey()
	cfg, err := mapConfig(t, storepb.Engine_REDIS, config)
	require.NoError(t, err)
	conn, err := cfg.Dial(context.Background(), "tcp", net.JoinHostPort(testcontainer.NewTCPServer(t, func(conn net.Conn) { _, _ = io.Copy(conn, conn) })))
	require.NoError(t, err)
	defer conn.Close()
	require.NoError(t, conn.SetDeadline(time.Now().Add(-time.Second)))
	_, err = conn.Write([]byte("ping"))
	require.NoError(t, err)
	_, err = io.ReadFull(conn, make([]byte, 4))
	require.NoError(t, err)
}

type clusterSession struct {
	fakeSession
	allNodes bool
}

func (s *clusterSession) QueryAllNodes(ctx context.Context, script string, opts odriver.QueryOptions) ([]*odriver.Result, error) {
	s.allNodes = true
	return s.Query(ctx, script, opts)
}

type clusterDriver struct {
	fakeDriver
	session odriver.Session
}

func (d *clusterDriver) Session(context.Context) (odriver.Session, error) { return d.session, nil }

func TestRedisRunCommandsOn(t *testing.T) {
	query := func(session odriver.Session, runOn v1pb.QueryOption_RedisRunCommandsOn) error {
		_, err := fakeOmni(redisSpec, &clusterDriver{session: session}).QueryConn(context.Background(), "DBSIZE", db.QueryContext{
			Option: &v1pb.QueryOption{RedisRunCommandsOn: runOn},
		})
		return err
	}
	for runOn, allNodes := range map[v1pb.QueryOption_RedisRunCommandsOn]bool{
		v1pb.QueryOption_REDIS_RUN_COMMANDS_ON_UNSPECIFIED: false,
		v1pb.QueryOption_SINGLE_NODE:                       false,
		v1pb.QueryOption_ALL_NODES:                         true,
	} {
		session := &clusterSession{}
		require.NoError(t, query(session, runOn))
		require.Equal(t, allNodes, session.allNodes)
		require.True(t, session.closed)
	}

	require.ErrorContains(t, query(&clusterSession{}, 99), "unknown RedisRunCommandOn enum")
	standalone := &fakeSession{}
	require.ErrorContains(t, query(standalone, v1pb.QueryOption_ALL_NODES), "expect *redis.ClusterClient")
	require.True(t, standalone.closed)
}
