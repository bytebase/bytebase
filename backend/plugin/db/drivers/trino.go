package drivers

import (
	"context"

	odriver "github.com/bytebase/omni/driver"
	trinodriver "github.com/bytebase/omni/trino/driver"

	"github.com/bytebase/bytebase/backend/plugin/db"
)

var trinoSpec = spec{
	explainFormats:       trinodriver.ExplainFormats(),
	config:               trinoConfig,
	open:                 opener(trinodriver.Open),
	fillZeroAffectedRows: true,
}

// trinoConfig's database is the catalog: the connection's, else the data
// source's, else Trino's default.
func trinoConfig(_ context.Context, _ *Driver, config db.ConnectionConfig) (odriver.Config, error) {
	cfg := baseConfig(config)
	cfg.Database = resolveDatabaseName(config)
	var err error
	cfg.TLS, err = staticTLS(config.DataSource)
	return cfg, err
}
