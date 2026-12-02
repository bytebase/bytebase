package drivers

import (
	"context"
	"crypto/tls"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
)

func TestOracleOpenAppliesTLSSettings(t *testing.T) {
	pki := newTestPKI(t, "localhost")
	serverConfig := &tls.Config{Certificates: []tls.Certificate{pki.server["localhost"]}}
	mutualConfig := &tls.Config{
		Certificates: []tls.Certificate{pki.server["localhost"]},
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    pki.pool,
	}
	verified := func(port string) *storepb.DataSource {
		dataSource := oracleTLSTestDataSource(port)
		dataSource.UseSsl = true
		dataSource.VerifyTlsCertificate = true
		dataSource.SslCa = pki.ca
		return dataSource
	}

	t.Run("TLS mode Disabled connects without TLS", func(t *testing.T) {
		port, handshakes := startOracleTCPSListener(t, serverConfig)
		pingOracle(t, oracleTLSTestDataSource(port))
		require.ErrorContains(t, nextOracleHandshake(t, handshakes).err, "first record does not look like a TLS handshake")
	})

	t.Run("TLS mode TLS without verification", func(t *testing.T) {
		port, handshakes := startOracleTCPSListener(t, serverConfig)
		dataSource := oracleTLSTestDataSource(port)
		dataSource.UseSsl = true
		pingOracle(t, dataSource)
		require.NoError(t, nextOracleHandshake(t, handshakes).err)
	})

	t.Run("Verify accepts the signing CA through a name in the certificate", func(t *testing.T) {
		port, handshakes := startOracleTCPSListener(t, serverConfig)
		pingOracle(t, verified(port))
		require.NoError(t, nextOracleHandshake(t, handshakes).err)
	})

	t.Run("Verify rejects a name the certificate doesn't list", func(t *testing.T) {
		port, handshakes := startOracleTCPSListener(t, serverConfig)
		dataSource := verified(port)
		dataSource.Host = "127.0.0.1"
		require.Contains(t, pingOracle(t, dataSource), "x509: cannot validate certificate for 127.0.0.1")
		require.Error(t, nextOracleHandshake(t, handshakes).err)
	})

	t.Run("Verify rejects an unrelated CA", func(t *testing.T) {
		port, handshakes := startOracleTCPSListener(t, serverConfig)
		dataSource := verified(port)
		dataSource.SslCa = newTestPKI(t, "localhost").ca
		require.Contains(t, pingOracle(t, dataSource), "x509: certificate signed by unknown authority")
		require.Error(t, nextOracleHandshake(t, handshakes).err)
	})

	t.Run("Verify with system trust rejects a private CA", func(t *testing.T) {
		port, handshakes := startOracleTCPSListener(t, serverConfig)
		dataSource := verified(port)
		dataSource.SslCa = ""
		// The message comes from the platform's verifier, so it differs between macOS and Linux.
		require.Contains(t, pingOracle(t, dataSource), "x509:")
		require.Error(t, nextOracleHandshake(t, handshakes).err)
	})

	t.Run("Verify checks a SERVER address against its own name", func(t *testing.T) {
		port, handshakes := startOracleTCPSListener(t, serverConfig)
		// Hostname refuses connections, and the certificate doesn't name it.
		dataSource := verified(closedOraclePort(t))
		dataSource.Host = "127.0.0.1"
		dataSource.ExtraConnectionParameters = map[string]string{"SERVER": "localhost:" + port}
		pingOracle(t, dataSource)
		require.NoError(t, nextOracleHandshake(t, handshakes).err)
	})

	t.Run("Mutual TLS presents the client certificate", func(t *testing.T) {
		port, handshakes := startOracleTCPSListener(t, mutualConfig)
		dataSource := verified(port)
		dataSource.SslCert = pki.clientCert
		dataSource.SslKey = pki.clientKey
		pingOracle(t, dataSource)
		result := nextOracleHandshake(t, handshakes)
		require.NoError(t, result.err)
		require.Equal(t, "bytebase", result.peer)
	})

	t.Run("TLS mode TLS presents no client certificate", func(t *testing.T) {
		port, handshakes := startOracleTCPSListener(t, mutualConfig)
		pingOracle(t, verified(port))
		require.ErrorContains(t, nextOracleHandshake(t, handshakes).err, "client didn't provide a certificate")
	})

	t.Run("an SSL extra parameter can't turn TLS off", func(t *testing.T) {
		port, handshakes := startOracleTCPSListener(t, serverConfig)
		dataSource := oracleTLSTestDataSource(port)
		dataSource.UseSsl = true
		dataSource.ExtraConnectionParameters = map[string]string{"ssl": "FALSE"}
		pingOracle(t, dataSource)
		require.NoError(t, nextOracleHandshake(t, handshakes).err)
	})

	t.Run("an SSL VERIFY extra parameter can't turn verification off", func(t *testing.T) {
		port, handshakes := startOracleTCPSListener(t, serverConfig)
		dataSource := verified(port)
		dataSource.Host = "127.0.0.1"
		dataSource.ExtraConnectionParameters = map[string]string{"SSL VERIFY": "FALSE"}
		require.Contains(t, pingOracle(t, dataSource), "x509: cannot validate certificate for 127.0.0.1")
		require.Error(t, nextOracleHandshake(t, handshakes).err)
	})
}

func closedOraclePort(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	_, port, err := net.SplitHostPort(listener.Addr().String())
	require.NoError(t, err)
	require.NoError(t, listener.Close())
	return port
}

type oracleHandshake struct {
	err error
	// peer is the common name of the client certificate, if one was presented.
	peer string
}

// startOracleTCPSListener stands in for an Oracle TCPS port. It reports each TLS handshake and then
// closes the connection, so the driver fails right after the handshake instead of signing in.
func startOracleTCPSListener(t *testing.T, config *tls.Config) (string, <-chan oracleHandshake) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	handshakes := make(chan oracleHandshake, 32)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				tlsConn := tls.Server(conn, config)
				defer tlsConn.Close()
				_ = tlsConn.SetDeadline(time.Now().Add(10 * time.Second))
				result := oracleHandshake{err: tlsConn.Handshake()}
				if certificates := tlsConn.ConnectionState().PeerCertificates; len(certificates) > 0 {
					result.peer = certificates[0].Subject.CommonName
				}
				select {
				case handshakes <- result:
				default:
				}
			}()
		}
	}()
	_, port, err := net.SplitHostPort(listener.Addr().String())
	require.NoError(t, err)
	return port, handshakes
}

func nextOracleHandshake(t *testing.T, handshakes <-chan oracleHandshake) oracleHandshake {
	t.Helper()
	select {
	case result := <-handshakes:
		return result
	case <-time.After(20 * time.Second):
		require.FailNow(t, "no connection reached the listener")
		return oracleHandshake{}
	}
}

func oracleTLSTestDataSource(port string) *storepb.DataSource {
	return &storepb.DataSource{
		Host:        "localhost",
		Port:        port,
		Username:    "bytebase",
		ServiceName: "ORCLPDB1",
	}
}

// pingOracle opens the driver and returns the message of the ping error that startOracleTCPSListener always
// causes.
func pingOracle(t *testing.T, dataSource *storepb.DataSource) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	driver, err := newDriver(oracleSpec).Open(ctx, storepb.Engine_ORACLE, db.ConnectionConfig{DataSource: dataSource, Password: "secret"})
	require.NoError(t, err)
	defer driver.Close(ctx)
	err = driver.Ping(ctx)
	require.Error(t, err)
	return err.Error()
}
