package drivers

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/netip"
	"strings"
	"time"

	"github.com/pkg/errors"
	"golang.org/x/crypto/ssh"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db/util"
)

// staticTLS answers every host with the data source's TLS settings, nil when
// SSL is off. Bad TLS material fails here.
func staticTLS(o *opening) error {
	tlsConfig, err := util.GetTLSConfig(o.ds)
	if err != nil || tlsConfig == nil {
		return err
	}
	o.cfg.TLS = func(string) (*tls.Config, error) { return tlsConfig, nil }
	return nil
}

// clientCertTLS is staticTLS for a data source with a client certificate, and
// the engine's own negotiation otherwise.
func clientCertTLS(o *opening) error {
	if o.ds.GetSslCert() == "" {
		return nil
	}
	return staticTLS(o)
}

// hostTLS binds SNI and certificate hostname verification to each dialed host,
// nil when SSL is off.
func hostTLS(o *opening) error {
	ds := o.ds
	if !ds.GetUseSsl() {
		return nil
	}
	o.cfg.TLS = func(host string) (*tls.Config, error) {
		return util.GetTLSConfigForHost(ds, host)
	}
	return nil
}

// certKeyPair refuses half a client certificate whether or not TLS is asked
// for, rather than leave it to a connection that never presents it.
func certKeyPair(o *opening) error {
	return util.ValidateTLSCertKeyPair(o.ds)
}

// oracleTLS leaves the name check to crypto/tls instead of util.GetTLSConfig's
// verifier, which checks the data source's Host: go-ora sets ServerName to each
// server it dials, so a SERVER address or a listener redirect is checked against
// its own name.
func oracleTLS(o *opening) error {
	ds := o.ds
	if !ds.GetUseSsl() {
		return nil
	}
	o.cfg.TLS = func(string) (*tls.Config, error) {
		config, err := util.GetTLSConfig(ds)
		if err != nil || config == nil {
			return config, err
		}
		config.InsecureSkipVerify = !ds.GetVerifyTlsCertificate()
		config.VerifyPeerCertificate = nil
		return config, nil
	}
	return nil
}

// spannerTLS verifies the certificate against the data source's host whichever
// endpoint is named in SNI.
func spannerTLS(o *opening) error {
	tlsConfig, err := util.GetTLSConfig(o.ds)
	if err != nil || tlsConfig == nil {
		return err
	}
	o.cfg.TLS = func(host string) (*tls.Config, error) {
		byHost := tlsConfig.Clone()
		byHost.ServerName = host
		return byHost, nil
	}
	return nil
}

func elasticsearchTLS(o *opening) error {
	if ds := o.ds; elasticsearchSecure(ds) {
		o.cfg.TLS = func(host string) (*tls.Config, error) {
			return elasticsearchTLSConfig(ds, host)
		}
	}
	return nil
}

// elasticsearchSecure reports whether the endpoint is reached over https:
// use_ssl asks for it, a managed OpenSearch domain requires it, and so does a
// host that names https in its own scheme.
func elasticsearchSecure(ds *storepb.DataSource) bool {
	return ds.GetUseSsl() || isOpenSearchIAM(ds) || strings.HasPrefix(strings.ToLower(strings.TrimSpace(ds.GetHost())), "https://")
}

// elasticsearchTLSConfig returns the TLS settings host is verified with. A data
// source with no TLS settings encrypts without verifying, and a CA certificate
// joins the endpoint's roots whether or not verification is on.
func elasticsearchTLSConfig(ds *storepb.DataSource, host string) (*tls.Config, error) {
	tlsConfig, err := util.GetTLSConfigForHost(ds, host)
	if err != nil {
		return nil, err
	}
	if tlsConfig == nil {
		tlsConfig = &tls.Config{InsecureSkipVerify: true}
	}
	if ca := ds.GetSslCa(); ca != "" {
		if tlsConfig.RootCAs == nil {
			tlsConfig.RootCAs = x509.NewCertPool()
		}
		if ok := tlsConfig.RootCAs.AppendCertsFromPEM([]byte(ca)); !ok {
			return nil, errors.New("failed to add CA certificate from PEM-encoded certificate")
		}
	}
	return tlsConfig, nil
}

// tunnel dials through the data source's SSH server when it names one, with
// connections that honor deadlines, which a client needs that interrupts a
// blocked read by setting one, as pgx does.
func tunnel(o *opening) error {
	client, err := sshClient(o)
	if client == nil || err != nil {
		return err
	}
	o.cfg.Dial = func(ctx context.Context, network, address string) (net.Conn, error) {
		return util.DialSSHTunnel(ctx, client, network, address)
	}
	return nil
}

// plainTunnel dials through the data source's SSH server with the ssh
// channel's own connections.
func plainTunnel(o *opening) error {
	client, err := sshClient(o)
	if client == nil || err != nil {
		return err
	}
	o.cfg.Dial = func(_ context.Context, network, address string) (net.Conn, error) {
		return client.Dial(network, address)
	}
	return nil
}

// noDeadlineTunnel is plainTunnel whose connections ignore deadlines, which an
// ssh channel refuses, for a client that fails a connection that refuses one.
func noDeadlineTunnel(o *opening) error {
	if err := plainTunnel(o); err != nil || o.cfg.Dial == nil {
		return err
	}
	dial := o.cfg.Dial
	o.cfg.Dial = func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := dial(ctx, network, address)
		if err != nil {
			return nil, err
		}
		return &noDeadlineConn{Conn: conn}, nil
	}
	return nil
}

type noDeadlineConn struct{ net.Conn }

func (*noDeadlineConn) SetDeadline(time.Time) error      { return nil }
func (*noDeadlineConn) SetReadDeadline(time.Time) error  { return nil }
func (*noDeadlineConn) SetWriteDeadline(time.Time) error { return nil }

// sshClient connects to the data source's SSH server, nil when it names none.
func sshClient(o *opening) (*ssh.Client, error) {
	if o.ds.GetSshHost() == "" {
		return nil, nil
	}
	client, err := util.GetSSHClient(o.ds)
	if err != nil {
		return nil, err
	}
	o.d.closers = append(o.d.closers, client.Close)
	return client, nil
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
