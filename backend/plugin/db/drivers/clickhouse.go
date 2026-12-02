package drivers

import (
	"context"

	clickhousedriver "github.com/bytebase/omni/clickhouse/driver"
	odriver "github.com/bytebase/omni/driver"

	"github.com/bytebase/bytebase/backend/plugin/db"
)

var clickhouseSpec = spec{
	explainFormats: clickhousedriver.ExplainFormats(),
	config:         clickhouseConfig,
	open:           opener(clickhousedriver.Open),
}

func clickhouseConfig(_ context.Context, d *Driver, config db.ConnectionConfig) (odriver.Config, error) {
	cfg := baseConfig(config)
	// A data source's extra parameters are ClickHouse settings.
	cfg.Params = extraParams(config)
	var err error
	if cfg.TLS, err = staticTLS(config.DataSource); err != nil {
		return cfg, err
	}
	err = d.tunnel(config.DataSource, &cfg, true)
	return cfg, err
}
