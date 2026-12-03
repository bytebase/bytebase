package drivers

import (
	"cmp"
	"context"
	"crypto/tls"
	"maps"

	odriver "github.com/bytebase/omni/driver"
	spannerdriver "github.com/bytebase/omni/spanner/driver"

	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/util"
)

var spannerSpec = spec{
	explainFormats: spannerdriver.ExplainFormats(),
	config:         spannerConfig,
	open:           opener(spannerdriver.Open),
}

func spannerConfig(_ context.Context, _ *Driver, config db.ConnectionConfig) (odriver.Config, error) {
	ds := config.DataSource
	cfg := baseConfig(config)
	cfg.Database = resolveDatabaseName(config)
	cfg.Password = cmp.Or(config.Password, ds.GetGcpCredential().GetContent())
	cfg.Params = map[string]string{
		spannerdriver.ParamProject:  ds.GetProjectId(),
		spannerdriver.ParamInstance: ds.GetInstanceId(),
	}
	maps.Copy(cfg.Params, ds.GetExtraConnectionParameters())
	tlsConfig, err := util.GetTLSConfig(ds)
	if err != nil || tlsConfig == nil {
		return cfg, err
	}
	// The certificate is verified against the data source's host whichever
	// endpoint is named in SNI.
	cfg.TLS = func(host string) (*tls.Config, error) {
		byHost := tlsConfig.Clone()
		byHost.ServerName = host
		return byHost, nil
	}
	return cfg, nil
}
