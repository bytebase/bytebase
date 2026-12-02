package drivers

import (
	"context"
	"strings"
	"time"

	"connectrpc.com/connect"
	cassandradriver "github.com/bytebase/omni/cassandra/driver"
	odriver "github.com/bytebase/omni/driver"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/types/known/durationpb"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

var cassandraSpec = spec{
	explainFormats: cassandradriver.ExplainFormats(),
	config:         cassandraConfig,
	open:           opener(cassandradriver.Open),
	query:          cassandraQuery,
}

func cassandraConfig(_ context.Context, d *Driver, config db.ConnectionConfig) (odriver.Config, error) {
	ds := config.DataSource
	cfg := baseConfig(config)
	addresses := []string{cassandraAddress(ds.GetHost(), ds.GetPort())}
	for _, addr := range ds.GetAdditionalAddresses() {
		addresses = append(addresses, cassandraAddress(addr.Host, addr.Port))
	}
	cfg.Host = strings.Join(addresses, ",")
	cfg.TLS = hostTLS(ds)
	err := d.tunnel(ds, &cfg, true)
	return cfg, err
}

// cassandraQuery runs a read-only script, one result per statement, and stops
// at the first statement the editor refuses or the server fails.
func cassandraQuery(ctx context.Context, d *Driver, rawStatement string, queryContext db.QueryContext) ([]*v1pb.QueryResult, error) {
	stmts, err := base.SplitMultiSQL(storepb.Engine_CASSANDRA, rawStatement)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to split sql")
	}
	var results []*v1pb.QueryResult
	for _, stmt := range stmts {
		if stmt.Empty {
			continue
		}
		startTime := time.Now()
		var stmtResults []*odriver.Result
		_, _, err := base.ValidateSQLForEditor(storepb.Engine_CASSANDRA, stmt.Text)
		if err != nil {
			err = connect.NewError(connect.CodeInvalidArgument, errors.Errorf("support Cassandra SELECT statement only, err: %s", err.Error()))
		} else {
			stmtResults, err = d.querySession(ctx, stmt.Text, queryOptions(queryContext))
		}
		if err != nil {
			results = append(results, &v1pb.QueryResult{
				Statement: stmt.Text,
				Latency:   durationpb.New(time.Since(startTime)),
				Error:     err.Error(),
			})
			break
		}
		for _, result := range d.spec.queryResults(stmtResults, queryContext.MaximumSQLResultSize) {
			results = append(results, result)
			if result.Error != "" {
				return results, nil
			}
		}
	}
	return results, nil
}

func cassandraAddress(host, port string) string {
	if port == "" {
		return host
	}
	return joinHostPort(host, port)
}
