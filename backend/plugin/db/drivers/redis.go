package drivers

import (
	"context"
	"net"
	"strings"
	"time"

	odriver "github.com/bytebase/omni/driver"
	redisdriver "github.com/bytebase/omni/redis/driver"
	"github.com/pkg/errors"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
)

var redisSpec = spec{
	explainFormats: redisdriver.ExplainFormats(),
	config:         redisConfig,
	open: func(ctx context.Context, cfg odriver.Config, config db.ConnectionConfig) (odriver.Driver, error) {
		return redisdriver.Open(ctx, cfg, redisOptions(config))
	},
	ephemeral: true,
	query:     redisQuery,
}

func redisConfig(_ context.Context, d *Driver, config db.ConnectionConfig) (odriver.Config, error) {
	ds := config.DataSource
	cfg := baseConfig(config)
	var err error
	if cfg.TLS, err = staticTLS(ds); err != nil {
		return cfg, errors.Wrap(err, "redis: failed to get tls config")
	}
	addresses := []string{joinHostPort(ds.GetHost(), ds.GetPort())}
	switch ds.GetRedisType() {
	case storepb.DataSource_REDIS_TYPE_UNSPECIFIED, storepb.DataSource_STANDALONE:
	case storepb.DataSource_SENTINEL, storepb.DataSource_CLUSTER:
		for _, addr := range ds.GetAdditionalAddresses() {
			addresses = append(addresses, joinHostPort(addr.Host, addr.Port))
		}
	default:
		return cfg, errors.Errorf("unsupported redis type %s", ds.GetRedisType().String())
	}
	cfg.Host = strings.Join(addresses, ",")
	if ds.GetRedisType() == storepb.DataSource_SENTINEL {
		// The data source's login is the sentinels'.
		cfg.User, cfg.Password = ds.GetMasterUsername(), ds.GetMasterPassword()
	}
	if err := d.tunnel(ds, &cfg, false); err != nil {
		return cfg, err
	}
	if dial := cfg.Dial; dial != nil {
		cfg.Dial = func(ctx context.Context, network, address string) (net.Conn, error) {
			conn, err := dial(ctx, network, address)
			if err != nil {
				return nil, err
			}
			return &noDeadlineConn{Conn: conn}, nil
		}
	}
	return cfg, nil
}

func redisOptions(config db.ConnectionConfig) redisdriver.Options {
	ds := config.DataSource
	switch ds.GetRedisType() {
	case storepb.DataSource_SENTINEL:
		return redisdriver.Options{
			Type:             redisdriver.Sentinel,
			MasterName:       ds.GetMasterName(),
			SentinelUser:     ds.GetUsername(),
			SentinelPassword: config.Password,
		}
	case storepb.DataSource_CLUSTER:
		return redisdriver.Options{Type: redisdriver.Cluster}
	default:
		return redisdriver.Options{}
	}
}

// noDeadlineConn ignores deadlines, which an ssh channel refuses.
type noDeadlineConn struct{ net.Conn }

func (*noDeadlineConn) SetDeadline(time.Time) error      { return nil }
func (*noDeadlineConn) SetReadDeadline(time.Time) error  { return nil }
func (*noDeadlineConn) SetWriteDeadline(time.Time) error { return nil }

// redisQuery runs a script on every node of a cluster when the request asks for
// it.
func redisQuery(ctx context.Context, d *Driver, statement string, queryContext db.QueryContext) ([]*v1pb.QueryResult, error) {
	var results []*odriver.Result
	var err error
	switch runOn := queryContext.Option.GetRedisRunCommandsOn(); runOn {
	case v1pb.QueryOption_REDIS_RUN_COMMANDS_ON_UNSPECIFIED, v1pb.QueryOption_SINGLE_NODE:
		results, err = d.querySession(ctx, statement, queryOptions(queryContext))
	case v1pb.QueryOption_ALL_NODES:
		session, openErr := d.openSession(ctx)
		if openErr != nil {
			return nil, openErr
		}
		defer func() { _ = session.Close() }()
		querier, ok := session.(odriver.AllNodesQuerier)
		if !ok {
			return nil, errors.Errorf("expect *redis.ClusterClient, but get %T", d.Driver)
		}
		results, err = querier.QueryAllNodes(ctx, statement, queryOptions(queryContext))
	default:
		return nil, errors.Errorf("unknown RedisRunCommandOn enum %v", runOn)
	}
	if err != nil {
		return nil, err
	}
	return d.spec.queryResults(results, queryContext.MaximumSQLResultSize), nil
}
