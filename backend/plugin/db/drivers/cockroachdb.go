package drivers

import (
	"context"

	cockroachdbdriver "github.com/bytebase/omni/cockroachdb/driver"
	odriver "github.com/bytebase/omni/driver"
	pgdriver "github.com/bytebase/omni/pg/driver"

	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/util"
)

var cockroachdbSpec = spec{
	explainFormats:       cockroachdbdriver.ExplainFormats(),
	config:               cockroachdbConfig,
	open:                 opener(cockroachdbdriver.Open),
	noRetries:            true,
	fillZeroAffectedRows: true,
	// CockroachDB prints timestamps as PostgreSQL does.
	formatTimestamp: pgdriver.FormatTimestamp,
}

func cockroachdbConfig(_ context.Context, d *Driver, config db.ConnectionConfig) (odriver.Config, error) {
	ds := config.DataSource
	cfg := baseConfig(config)
	// Half a client certificate is refused whether or not TLS is asked for,
	// rather than left to a connection that never presents it.
	if err := util.ValidateTLSCertKeyPair(ds); err != nil {
		return cfg, err
	}
	cfg.Database = resolveDatabaseName(config)
	cfg.ApplicationName = applicationName(config.ConnectionContext)
	cfg.TLS = hostTLS(ds)
	err := d.tunnel(ds, &cfg, true)
	return cfg, err
}
