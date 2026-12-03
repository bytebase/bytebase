package drivers

import (
	"cmp"
	"context"

	databricksdriver "github.com/bytebase/omni/databricks/driver"
	odriver "github.com/bytebase/omni/driver"

	"github.com/bytebase/bytebase/backend/plugin/db"
)

var databricksSpec = spec{
	explainFormats: databricksdriver.ExplainFormats(),
	config:         databricksConfig,
	open:           opener(databricksdriver.Open),
}

func databricksConfig(_ context.Context, _ *Driver, config db.ConnectionConfig) (odriver.Config, error) {
	ds := config.DataSource
	cfg := baseConfig(config)
	// The product stores the personal access token in the authentication
	// private key; a token the caller resolved stands in when there is none.
	cfg.Password = cmp.Or(ds.GetAuthenticationPrivateKey(), config.Password)
	cfg.Params = map[string]string{databricksdriver.ParamWarehouseID: ds.GetWarehouseId()}
	return cfg, nil
}
