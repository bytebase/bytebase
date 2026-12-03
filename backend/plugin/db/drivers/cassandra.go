package drivers

import (
	"context"

	cassandradriver "github.com/bytebase/omni/cassandra/driver"
	odriver "github.com/bytebase/omni/driver"

	"github.com/bytebase/bytebase/backend/plugin/db"
)

var cassandraSpec = spec{
	explainFormats: cassandradriver.ExplainFormats(),
	config:         cassandraConfig,
	open:           opener(cassandradriver.Open),
}

func cassandraConfig(_ context.Context, d *Driver, config db.ConnectionConfig) (odriver.Config, error) {
	ds := config.DataSource
	cfg := baseConfig(config)
	cfg.Host = hostList(ds)
	cfg.TLS = hostTLS(ds)
	err := d.tunnel(ds, &cfg, true)
	return cfg, err
}
