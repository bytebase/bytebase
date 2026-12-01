package drivers

import (
	"context"

	odriver "github.com/bytebase/omni/driver"
	snowflakedriver "github.com/bytebase/omni/snowflake/driver"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/util"
)

var snowflakeSpec = spec{
	explainFormats: snowflakedriver.ExplainFormats(),
	open: func(ctx context.Context, _ *Driver, config db.ConnectionConfig) (odriver.Driver, error) {
		return snowflakedriver.Open(ctx, snowflakeConfig(config))
	},
	adapter: util.AdapterOptions{WithInstanceMetadata: true, NotFoundResource: "database"},
	execute: util.ExecuteConfig{
		ParseTransactionDirective: true,
		PassCreateDatabase:        true,
		PassMaxRetries:            true,
	},
	query: func(ctx context.Context, d *Driver, statement string, queryContext db.QueryContext) ([]*v1pb.QueryResult, error) {
		queryOpts := util.OmniQueryOptions(
			queryContext,
			true,
			util.OmniExplainFormat(queryContext.Option.GetExplainFormat(), "", v1pb.QueryOption_TEXT, v1pb.QueryOption_JSON),
		)
		// The product reads a zero cap as "no rows", and the contract reads it as
		// "no cap".
		queryOpts.MaxResultBytes = util.PositiveMaxResultBytes(queryContext.MaximumSQLResultSize)
		return d.QueryHeldConn(
			ctx,
			statement,
			queryOpts,
			util.SessionQueryOptions{KeepOnError: snowflakedriver.IsRecoverableQueryError},
			util.QueryResultOptions{
				ClearExplainPlan:          queryContext.Explain,
				ClearExplainPlanOnError:   true,
				TypedExplainPlan:          true,
				IncludePlanContent:        true,
				FillZeroAffectedRows:      true,
				FormatOutOfRangeTimestamp: util.FormatDefaultTimestamp,
			},
		)
	},
}

func snowflakeConfig(config db.ConnectionConfig) odriver.Config {
	ds := config.DataSource
	cfg := odriver.Config{
		Host:     ds.GetHost(),
		Port:     ds.GetPort(),
		Database: config.ConnectionContext.DatabaseName,
		User:     ds.GetUsername(),
		Password: config.Password,
	}
	if key := ds.GetAuthenticationPrivateKey(); key != "" {
		cfg.Params = map[string]string{
			snowflakedriver.ParamPrivateKey: key,
		}
		if passphrase := ds.GetAuthenticationPrivateKeyPassphrase(); passphrase != "" {
			cfg.Params[snowflakedriver.ParamPrivateKeyPassphrase] = passphrase
		}
	}
	return cfg
}
