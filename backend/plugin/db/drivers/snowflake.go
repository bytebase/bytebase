package drivers

import (
	"context"
	"time"

	odriver "github.com/bytebase/omni/driver"
	snowflakedriver "github.com/bytebase/omni/snowflake/driver"

	"github.com/bytebase/bytebase/backend/plugin/db"
)

var snowflakeSpec = spec{
	explainFormats:       snowflakedriver.ExplainFormats(),
	config:               snowflakeConfig,
	open:                 opener(snowflakedriver.Open),
	fillZeroAffectedRows: true,
	formatTimestamp: func(t time.Time, withTZ bool) string {
		if withTZ {
			return t.Format(time.RFC3339Nano)
		}
		return t.UTC().Format("2006-01-02 15:04:05.999999999")
	},
}

func snowflakeConfig(_ context.Context, _ *Driver, config db.ConnectionConfig) (odriver.Config, error) {
	ds := config.DataSource
	cfg := baseConfig(config)
	if key := ds.GetAuthenticationPrivateKey(); key != "" {
		cfg.Params = map[string]string{
			snowflakedriver.ParamPrivateKey: key,
		}
		if passphrase := ds.GetAuthenticationPrivateKeyPassphrase(); passphrase != "" {
			cfg.Params[snowflakedriver.ParamPrivateKeyPassphrase] = passphrase
		}
	}
	return cfg, nil
}
