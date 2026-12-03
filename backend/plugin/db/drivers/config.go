package drivers

import (
	"cmp"
	"context"
	"crypto/tls"
	"maps"
	"net"
	"net/netip"
	"strings"

	odriver "github.com/bytebase/omni/driver"
	"github.com/pkg/errors"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/util"
)

// baseConfig is the data source's endpoint and login, the connection's database
// and what the server last reported, as the contract's Config.
func baseConfig(config db.ConnectionConfig) odriver.Config {
	ds := config.DataSource
	return odriver.Config{
		Host:          ds.GetHost(),
		Port:          ds.GetPort(),
		Database:      config.ConnectionContext.DatabaseName,
		User:          ds.GetUsername(),
		Password:      config.Password,
		ReadOnly:      config.ConnectionContext.ReadOnly,
		EngineVersion: config.ConnectionContext.EngineVersion,
	}
}

// extraParams is a copy of the data source's extra connection parameters.
func extraParams(config db.ConnectionConfig) map[string]string {
	return maps.Collect(maps.All(config.DataSource.GetExtraConnectionParameters()))
}

// resolveDatabaseName returns the connection's database, falling back to the
// data source's.
func resolveDatabaseName(config db.ConnectionConfig) string {
	return cmp.Or(config.ConnectionContext.DatabaseName, config.DataSource.GetDatabase())
}

// staticTLS is a Config.TLS that answers every host with the data source's TLS
// settings, nil when SSL is off. Bad TLS material fails here.
func staticTLS(ds *storepb.DataSource) (func(string) (*tls.Config, error), error) {
	tlsConfig, err := util.GetTLSConfig(ds)
	if err != nil || tlsConfig == nil {
		return nil, err
	}
	return func(string) (*tls.Config, error) { return tlsConfig, nil }, nil
}

// hostTLS is a Config.TLS that binds SNI and certificate hostname verification
// to each dialed host, nil when SSL is off.
func hostTLS(ds *storepb.DataSource) func(string) (*tls.Config, error) {
	if !ds.GetUseSsl() {
		return nil
	}
	return func(host string) (*tls.Config, error) {
		return util.GetTLSConfigForHost(ds, host)
	}
}

// hostList is the data source's host, then every additional address, each with
// its own port.
func hostList(ds *storepb.DataSource) string {
	hosts := []string{hostPort(ds.GetHost(), ds.GetPort())}
	for _, address := range ds.GetAdditionalAddresses() {
		hosts = append(hosts, hostPort(address.GetHost(), address.GetPort()))
	}
	return strings.Join(hosts, ",")
}

// hostPort joins host and port, which may be empty, bracketing an IPv6 host that
// is not already.
func hostPort(host, port string) string {
	bare := strings.TrimPrefix(strings.TrimSuffix(host, "]"), "[")
	if port != "" {
		return net.JoinHostPort(bare, port)
	}
	if ip, err := netip.ParseAddr(bare); err == nil && ip.Is6() {
		return "[" + bare + "]"
	}
	return host
}

// tunnel dials through the data source's SSH server when it names one. A
// deadline-aware tunnel honors deadlines, which a client needs that interrupts a
// blocked read by setting one, as pgx does.
func (d *Driver) tunnel(ds *storepb.DataSource, cfg *odriver.Config, deadlineAware bool) error {
	if ds.GetSshHost() == "" {
		return nil
	}
	client, err := util.GetSSHClient(ds)
	if err != nil {
		return err
	}
	d.closers = append(d.closers, client.Close)
	cfg.Dial = func(_ context.Context, network, address string) (net.Conn, error) {
		return client.Dial(network, address)
	}
	if deadlineAware {
		cfg.Dial = func(ctx context.Context, network, address string) (net.Conn, error) {
			return util.DialSSHTunnel(ctx, client, network, address)
		}
	}
	return nil
}

// cloudSQLDial dials the data source's Cloud SQL instance with IAM
// authentication.
func (d *Driver) cloudSQLDial(ctx context.Context, config db.ConnectionConfig, cfg *odriver.Config) error {
	dialer, err := util.GetGCPConnectionConfig(ctx, config)
	if err != nil {
		return errors.Wrap(err, "load gcp config failed")
	}
	d.closers = append(d.closers, dialer.Close)
	cfg.Dial = func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dialer.Dial(ctx, config.DataSource.GetHost())
	}
	return nil
}
