package drivers

import (
	"context"
	"maps"

	odriver "github.com/bytebase/omni/driver"
	hivedriver "github.com/bytebase/omni/hive/driver"
	"github.com/pkg/errors"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/util"
)

// hiveSpec opens and pings HiveServer2. With Kerberos, util.Lock is held from
// the environment bootstrap until the ping answers.
var hiveSpec = spec{
	explainFormats: hivedriver.ExplainFormats(),
	config:         hiveConfig,
	open: func(ctx context.Context, cfg odriver.Config, config db.ConnectionConfig) (odriver.Driver, error) {
		if krb, ok := config.DataSource.GetSaslConfig().GetMechanism().(*storepb.SASLConfig_KrbConfig); ok {
			util.Lock.Lock()
			defer util.Lock.Unlock()
			if err := util.BootKerberosEnv(krb); err != nil {
				return nil, errors.Wrapf(err, "failed to init SASL environment")
			}
		}
		impl, err := hivedriver.Open(ctx, cfg)
		if err != nil {
			return nil, err
		}
		if err := impl.Ping(ctx); err != nil {
			_ = impl.Close()
			return nil, errors.Wrap(err, "failed to ping hive server")
		}
		return impl, nil
	},
	ephemeral: true,
}

func hiveConfig(_ context.Context, _ *Driver, config db.ConnectionConfig) (odriver.Config, error) {
	ds := config.DataSource
	cfg := baseConfig(config)
	if ds.GetSshHost() != "" {
		port := ds.GetPort()
		if port == "" {
			port = "10000"
		}
		return cfg, errors.Errorf("an SSH data source is not supported for Hive: forward a local port to %s:%s and use the forwarded host and port instead", ds.GetHost(), port)
	}
	cfg.Params = map[string]string{}
	if krb := ds.GetSaslConfig().GetKrbConfig(); krb != nil {
		cfg.Params["auth"] = "KERBEROS"
		cfg.Params["service"] = "hive"
		if krb.Primary != "" {
			cfg.Params["service"] = krb.Primary
		}
	}
	maps.Copy(cfg.Params, ds.GetExtraConnectionParameters())
	var err error
	cfg.TLS, err = staticTLS(ds)
	return cfg, err
}
