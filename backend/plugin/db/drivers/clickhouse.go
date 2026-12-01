package drivers

import (
	"context"
	"log/slog"

	omnich "github.com/bytebase/omni/clickhouse/driver"
	odriver "github.com/bytebase/omni/driver"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/util"
)

var clickhouseSpec = spec{
	explainFormats: omnich.ExplainFormats(),
	open: func(ctx context.Context, d *Driver, config db.ConnectionConfig) (odriver.Driver, error) {
		dataSource := config.DataSource
		cfg, err := clickhouseConfig(dataSource, config.Password, config.ConnectionContext.DatabaseName)
		if err != nil {
			return nil, err
		}
		if err := util.SetupSSHDial(dataSource, &cfg, &d.OmniAdapter, true); err != nil {
			return nil, err
		}
		slog.Debug("Opening ClickHouse driver",
			slog.String("addr", dataSource.GetHost()+":"+dataSource.GetPort()),
			slog.String("environment", config.ConnectionContext.EnvironmentID),
			slog.String("database", config.ConnectionContext.InstanceID),
		)
		return omnich.Open(ctx, cfg)
	},
	adapter: util.AdapterOptions{WithInstanceMetadata: true},
	// ClickHouse cannot roll back, so a script still logs the BEGIN and ROLLBACK
	// its transaction wrapper issues.
	execute: util.ExecuteConfig{ParseTransactionDirective: true},
	query: func(ctx context.Context, d *Driver, statement string, queryContext db.QueryContext) ([]*v1pb.QueryResult, error) {
		return d.QueryHeldConn(ctx, statement, odriver.QueryOptions{
			Limit:          queryContext.Limit,
			Explain:        queryContext.Explain,
			ExplainFormat:  util.OmniExplainFormat(queryContext.Option.GetExplainFormat()),
			MaxResultBytes: queryContext.MaximumSQLResultSize,
		}, util.SessionQueryOptions{
			ShouldDiscardResults: func(ctx context.Context, session odriver.Session, results []*odriver.Result) bool {
				return !omnich.SessionSurvived(ctx, session, results)
			},
		}, util.QueryResultOptions{
			ClearExplainPlan: queryContext.Explain,
			TypedExplainPlan: true,
			TruncatedWins:    true,
			ConvertValue: func(value odriver.Value) *v1pb.RowValue {
				if value.Kind == odriver.Structured {
					return stringValue(value.String)
				}
				return util.OmniRowValue(value)
			},
		})
	},
}

func clickhouseConfig(dataSource *storepb.DataSource, password, database string) (odriver.Config, error) {
	tlsFn, err := util.SQLStaticTLSFunc(dataSource)
	if err != nil {
		return odriver.Config{}, err
	}
	return odriver.Config{
		Host:     dataSource.GetHost(),
		Port:     dataSource.GetPort(),
		Database: database,
		User:     dataSource.GetUsername(),
		Password: password,
		// A data source's extra parameters are ClickHouse settings.
		Params: dataSource.GetExtraConnectionParameters(),
		TLS:    tlsFn,
	}, nil
}
