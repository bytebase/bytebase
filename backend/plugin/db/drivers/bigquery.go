package drivers

import (
	"cmp"
	"context"

	bigquerydriver "github.com/bytebase/omni/bigquery/driver"
	odriver "github.com/bytebase/omni/driver"

	"github.com/bytebase/bytebase/backend/plugin/db"
)

var bigquerySpec = spec{
	explainFormats: bigquerydriver.ExplainFormats(),
	config:         bigqueryConfig,
	open:           opener(bigquerydriver.Open),
}

func bigqueryConfig(_ context.Context, _ *Driver, config db.ConnectionConfig) (odriver.Config, error) {
	ds := config.DataSource
	cfg := baseConfig(config)
	// A caller that resolved no credential leaves the data source's, which
	// holds the service account's JSON.
	cfg.Password = cmp.Or(config.Password, ds.GetGcpCredential().GetContent())
	cfg.Params = map[string]string{bigquerydriver.ParamProject: ds.GetProjectId()}
	return cfg, nil
}
