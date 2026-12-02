package drivers

import (
	"context"

	odriver "github.com/bytebase/omni/driver"
	pgdriver "github.com/bytebase/omni/pg/driver"
	redshiftdriver "github.com/bytebase/omni/redshift/driver"

	"github.com/bytebase/bytebase/backend/plugin/db"
)

var redshiftSpec = spec{
	explainFormats: redshiftdriver.ExplainFormats(),
	config:         redshiftConfig,
	open:           opener(redshiftdriver.Open),
	// Redshift prints timestamps as PostgreSQL does.
	formatTimestamp: pgdriver.FormatTimestamp,
}

func redshiftConfig(_ context.Context, d *Driver, config db.ConnectionConfig) (odriver.Config, error) {
	ds := config.DataSource
	cfg, err := pgFamilyConfig(config)
	if err != nil {
		return cfg, err
	}
	if config.ConnectionContext.DataShare {
		cfg.Params = map[string]string{redshiftdriver.ParamDatashare: "true"}
	}
	if ds.GetSslCert() != "" {
		if cfg.TLS, err = staticTLS(ds); err != nil {
			return cfg, err
		}
	}
	err = d.tunnel(ds, &cfg, true)
	return cfg, err
}
