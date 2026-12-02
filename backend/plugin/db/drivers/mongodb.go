package drivers

import (
	"context"
	"strings"

	odriver "github.com/bytebase/omni/driver"
	mongodriver "github.com/bytebase/omni/mongo/driver"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
)

var mongodbSpec = spec{
	explainFormats: mongodriver.ExplainFormats(),
	config:         mongodbConfig,
	open: func(ctx context.Context, cfg odriver.Config, config db.ConnectionConfig) (odriver.Driver, error) {
		return mongodriver.Open(ctx, cfg, mongodriver.Options{SRV: config.DataSource.GetSrv()})
	},
}

func mongodbConfig(_ context.Context, d *Driver, config db.ConnectionConfig) (odriver.Config, error) {
	ds := config.DataSource
	cfg := baseConfig(config)
	cfg.Host = mongodbHost(ds)
	cfg.Params = mongodbParams(ds)
	cfg.TLS = hostTLS(ds)
	err := d.tunnel(ds, &cfg, true)
	return cfg, err
}

// mongodbHost is the connection string's authority: the data source's host
// with its port, then every additional address with its own, because
// Config.Port is appended only to a single host that has none.
func mongodbHost(dataSource *storepb.DataSource) string {
	host := mongodbHostPort(dataSource.GetHost(), dataSource.GetPort())
	for _, address := range dataSource.GetAdditionalAddresses() {
		host += "," + mongodbHostPort(address.GetHost(), address.GetPort())
	}
	return host
}

func mongodbHostPort(host, port string) string {
	if port != "" {
		return joinHostPort(host, port)
	}
	bare := strings.TrimPrefix(strings.TrimSuffix(host, "]"), "[")
	if strings.Count(bare, ":") >= 2 {
		return "[" + bare + "]"
	}
	return host
}

// mongodbParams maps the data source's connection settings onto connection
// string options. The driver defaults authSource to admin and appName to
// "bytebase".
func mongodbParams(dataSource *storepb.DataSource) map[string]string {
	params := map[string]string{}
	if authDatabase := dataSource.GetAuthenticationDatabase(); authDatabase != "" {
		params["authSource"] = authDatabase
	}
	if replicaSet := dataSource.GetReplicaSet(); replicaSet != "" {
		params["replicaSet"] = replicaSet
	}
	if dataSource.GetDirectConnection() {
		params["directConnection"] = "true"
	}
	for key, value := range dataSource.GetExtraConnectionParameters() {
		if key != "" {
			params[key] = value
		}
	}
	if len(params) == 0 {
		return nil
	}
	return params
}
