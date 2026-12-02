package drivers

import (
	"context"
	"crypto/tls"

	odriver "github.com/bytebase/omni/driver"
	oracledriver "github.com/bytebase/omni/oracle/driver"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/util"
)

var oracleSpec = spec{
	explainFormats: oracledriver.ExplainFormats(),
	config:         oracleConfig,
	open: func(ctx context.Context, cfg odriver.Config, config db.ConnectionConfig) (odriver.Driver, error) {
		return oracledriver.Open(ctx, cfg, oracledriver.Options{
			ServiceName: config.DataSource.GetServiceName(),
			SID:         config.DataSource.GetSid(),
		})
	},
}

func oracleConfig(_ context.Context, d *Driver, config db.ConnectionConfig) (odriver.Config, error) {
	ds := config.DataSource
	cfg := baseConfig(config)
	cfg.Params = extraParams(config)
	if ds.GetUseSsl() {
		cfg.TLS = func(string) (*tls.Config, error) {
			return oracleTLSConfig(ds)
		}
	}
	err := d.tunnel(ds, &cfg, true)
	return cfg, err
}

// oracleTLSConfig leaves the name check to crypto/tls instead of
// util.GetTLSConfig's verifier, which checks the data source's Host: go-ora
// sets ServerName to each server it dials, so a SERVER address or a listener
// redirect is checked against its own name.
func oracleTLSConfig(dataSource *storepb.DataSource) (*tls.Config, error) {
	config, err := util.GetTLSConfig(dataSource)
	if err != nil || config == nil {
		return config, err
	}
	config.InsecureSkipVerify = !dataSource.GetVerifyTlsCertificate()
	config.VerifyPeerCertificate = nil
	return config, nil
}
