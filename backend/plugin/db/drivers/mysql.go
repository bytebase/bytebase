package drivers

import (
	"context"
	"crypto/tls"

	dorisdriver "github.com/bytebase/omni/doris/driver"
	odriver "github.com/bytebase/omni/driver"
	mariadbdriver "github.com/bytebase/omni/mariadb/driver"
	mysqldriver "github.com/bytebase/omni/mysql/driver"
	oceanbasedriver "github.com/bytebase/omni/oceanbase/driver"
	starrocksdriver "github.com/bytebase/omni/starrocks/driver"
	tidbdriver "github.com/bytebase/omni/tidb/driver"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/util"
)

var (
	mysqlSpec = spec{
		explainFormats: mysqldriver.ExplainFormats(),
		config:         mysqlConfig,
		open:           opener(mysqldriver.Open),
		passIsolation:  true,
		noRetries:      true,
	}
	mariadbSpec = spec{
		explainFormats: mariadbdriver.ExplainFormats(),
		config:         mysqlConfig,
		open:           opener(mariadbdriver.Open),
		passIsolation:  true,
	}
	oceanbaseSpec = spec{
		explainFormats: oceanbasedriver.ExplainFormats(),
		config:         mysqlConfig,
		open:           opener(oceanbasedriver.Open),
		passIsolation:  true,
	}
	tidbSpec = spec{
		explainFormats: tidbdriver.ExplainFormats(),
		config:         tidbConfig,
		open:           opener(tidbdriver.Open),
	}
	dorisSpec = spec{
		explainFormats: dorisdriver.ExplainFormats(),
		config:         mysqlProtocolConfig,
		open:           opener(dorisdriver.Open),
	}
	starrocksSpec = spec{
		explainFormats: starrocksdriver.ExplainFormats(),
		config:         mysqlProtocolConfig,
		open:           opener(starrocksdriver.Open),
	}
)

// mysqlConfig adds the cloud IAM logins to tidbConfig.
func mysqlConfig(ctx context.Context, d *Driver, config db.ConnectionConfig) (odriver.Config, error) {
	cfg := baseConfig(config)
	cfg.ApplicationName = "bytebase"
	cfg.Params = extraParams(config)
	switch config.DataSource.GetAuthenticationType() {
	case storepb.DataSource_GOOGLE_CLOUD_SQL_IAM:
		err := d.cloudSQLDial(ctx, config, &cfg)
		return cfg, err
	case storepb.DataSource_AWS_RDS_IAM:
		token, err := util.RDSAuthToken(ctx, config)
		if err != nil {
			return cfg, err
		}
		tlsConfig, err := util.RDSTLSConfig(ctx, config.DataSource)
		if err != nil {
			return cfg, err
		}
		cfg.Password = token
		cfg.TLS = func(string) (*tls.Config, error) { return tlsConfig, nil }
		cfg.Params["allowCleartextPasswords"] = "true"
		return cfg, nil
	default:
		return tidbConfig(ctx, d, config)
	}
}

// tidbConfig is mysqlProtocolConfig with the data source's extra parameters.
func tidbConfig(ctx context.Context, d *Driver, config db.ConnectionConfig) (odriver.Config, error) {
	cfg, err := mysqlProtocolConfig(ctx, d, config)
	cfg.Params = extraParams(config)
	return cfg, err
}

func mysqlProtocolConfig(_ context.Context, d *Driver, config db.ConnectionConfig) (odriver.Config, error) {
	cfg := baseConfig(config)
	cfg.ApplicationName = "bytebase"
	if err := d.tunnel(config.DataSource, &cfg, false); err != nil {
		return cfg, err
	}
	var err error
	cfg.TLS, err = staticTLS(config.DataSource)
	return cfg, err
}
