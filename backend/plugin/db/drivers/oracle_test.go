package drivers

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"maps"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"

	omnidriver "github.com/bytebase/omni/driver"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/util"
)

// TestOracleConnectionParams pins the data source fields that reach go-ora through the
// contract's Params, and that an extra parameter wins in any spelling: go-ora
// upper-cases option keys, so two spellings of one option would leave the winner
// to map iteration order.
func TestOracleConnectionParams(t *testing.T) {
	tests := []struct {
		name            string
		serviceName     string
		sid             string
		extraParameters map[string]string
		want            map[string]string
	}{
		{name: "no fields", want: map[string]string{}},
		{name: "service name field", serviceName: "ORCLPDB1", want: map[string]string{"SERVICE_NAME": "ORCLPDB1"}},
		{name: "SID field", sid: "ORCL", want: map[string]string{"SID": "ORCL"}},
		{
			name:            "extra parameters in their own spelling",
			serviceName:     "ORCLPDB1",
			extraParameters: map[string]string{"WALLET": "/opt/oracle/wallet", "prefetch_rows": "500"},
			want:            map[string]string{"SERVICE_NAME": "ORCLPDB1", "WALLET": "/opt/oracle/wallet", "prefetch_rows": "500"},
		},
		{
			name:            "an extra SID replaces the field",
			sid:             "ORCL",
			want:            map[string]string{"sid": "STANDBY"},
			extraParameters: map[string]string{"sid": "STANDBY"},
		},
		{
			name:            "an extra service name replaces the field",
			serviceName:     "ORCLPDB1",
			extraParameters: map[string]string{"service_name": "OTHER"},
			want:            map[string]string{"service_name": "OTHER"},
		},
		{
			name:            "an extra SERVICE_NAME alone names the service",
			extraParameters: map[string]string{"SERVICE_NAME": "OTHER"},
			want:            map[string]string{"SERVICE_NAME": "OTHER"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			extraParameters := maps.Clone(test.extraParameters)
			dataSource := &storepb.DataSource{
				ServiceName:               test.serviceName,
				Sid:                       test.sid,
				ExtraConnectionParameters: extraParameters,
			}
			require.Equal(t, test.want, oracleParams(dataSource))
			require.Equal(t, test.extraParameters, dataSource.GetExtraConnectionParameters(), "the data source must not be changed")
		})
	}
}

// TestOracleQueryOptionsCarriesTheRequest pins the mapping QueryConn hands the driver,
// masking included: the rows of a statement whose span cannot be traced must not
// reach the caller.
func TestOracleQueryOptionsCarriesTheRequest(t *testing.T) {
	session := &captureOracleSession{}
	d := &Driver{spec: oracleSpec, OmniAdapter: util.OmniAdapter{Driver: &fakeOracleDriver{}}}
	d.SetSession(session)
	_, err := d.QueryConn(context.Background(), "SELECT 1 FROM DUAL", db.QueryContext{
		Schema:               "APP",
		Limit:                10,
		Explain:              true,
		MaximumSQLResultSize: 1024,
		MaskingEnabled:       true,
		Option:               &v1pb.QueryOption{ExplainFormat: v1pb.QueryOption_JSON},
	})
	require.NoError(t, err)
	options := session.gotOpts
	require.Equal(t, "APP", options.Schema)
	require.Equal(t, 10, options.Limit)
	require.True(t, options.Explain)
	require.Equal(t, "JSON", options.ExplainFormat)
	require.Equal(t, int64(1024), options.MaxResultBytes)
	require.True(t, options.MaskingEnabled, "masking reaches the driver")
}

func TestOracleOpenAppliesTLSSettings(t *testing.T) {
	pki := newOracleTestPKI(t)
	serverConfig := &tls.Config{Certificates: []tls.Certificate{pki.server}}
	mutualConfig := &tls.Config{
		Certificates: []tls.Certificate{pki.server},
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    pki.caPool,
	}
	verified := func(port string) *storepb.DataSource {
		dataSource := oracleTLSTestDataSource(port)
		dataSource.UseSsl = true
		dataSource.VerifyTlsCertificate = true
		dataSource.SslCa = pki.caPEM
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
		dataSource.SslCa = newOracleTestPKI(t).caPEM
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
		dataSource.SslCert = pki.clientCertPEM
		dataSource.SslKey = pki.clientKeyPEM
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

	t.Run("the TLS callback names no server, so go-ora binds each dial", func(t *testing.T) {
		config, err := oracleTLSConfig(verified("1521"))
		require.NoError(t, err)
		// go-ora sets ServerName on the configuration it is handed, just before the
		// handshake; a name set here would check every server against one host.
		require.Empty(t, config.ServerName)
	})
}

type fakeOracleDriver struct {
	sessionOpens int
	sessions     []*captureOracleSession
	sessionErr   error

	execScript string
	execOpts   omnidriver.ExecuteOptions
	execFn     func(context.Context, string, omnidriver.ExecuteOptions) (int64, error)

	ownsLink    bool
	ownsLinkErr error
}

func (*fakeOracleDriver) Ping(context.Context) error { return nil }
func (*fakeOracleDriver) Close() error               { return nil }

func (f *fakeOracleDriver) Session(context.Context) (omnidriver.Session, error) {
	f.sessionOpens++
	if f.sessionErr != nil {
		return nil, f.sessionErr
	}
	if len(f.sessions) > 0 {
		s := f.sessions[0]
		f.sessions = f.sessions[1:]
		return s, nil
	}
	return &captureOracleSession{}, nil
}

func (f *fakeOracleDriver) Execute(ctx context.Context, script string, opts omnidriver.ExecuteOptions) (int64, error) {
	f.execScript = script
	f.execOpts = opts
	if f.execFn != nil {
		return f.execFn(ctx, script, opts)
	}
	return 1, nil
}

func (f *fakeOracleDriver) OwnsPrivateDatabaseLink(context.Context) (bool, error) {
	return f.ownsLink, f.ownsLinkErr
}

type captureOracleSession struct {
	gotStatements []string
	gotStatement  string
	gotOpts       omnidriver.QueryOptions
	queryFn       func(context.Context, string, omnidriver.QueryOptions) ([]*omnidriver.Result, error)
	closed        bool
}

func (s *captureOracleSession) Query(ctx context.Context, stmt string, opts omnidriver.QueryOptions) ([]*omnidriver.Result, error) {
	s.gotStatements = append(s.gotStatements, stmt)
	s.gotStatement = stmt
	s.gotOpts = opts
	if s.queryFn != nil {
		return s.queryFn(ctx, stmt, opts)
	}
	return []*omnidriver.Result{{Statement: stmt}}, nil
}

func (s *captureOracleSession) Close() error {
	s.closed = true
	return nil
}

func TestOracleExecuteAndQueryConnSQLPlusSeam(t *testing.T) {
	ctx := context.Background()
	fake := &fakeOracleDriver{
		execFn: func(_ context.Context, script string, opts omnidriver.ExecuteOptions) (int64, error) {
			opts.Log.CommandExecute(omnidriver.Command{Text: script, ByteStart: 0, ByteEnd: len(script)})
			opts.Log.CommandResponse(1, []int64{1}, nil)
			return 1, nil
		},
	}
	session := &captureOracleSession{}
	d := &Driver{spec: oracleSpec, OmniAdapter: util.OmniAdapter{Driver: fake}}
	d.SetSession(session)

	_, err := d.Execute(ctx, "CREATE TABLE T (ID NUMBER)", db.ExecuteOptions{CreateDatabase: true})
	require.ErrorContains(t, err, "create database is not supported")

	var logTypes []storepb.TaskRunLog_Type
	rows, err := d.Execute(ctx, "-- txn-mode = off\nSET DEFINE OFF\nINSERT INTO T VALUES (1)", db.ExecuteOptions{
		MaximumRetries: 2,
		CreateTaskRunLog: func(_ time.Time, entry *storepb.TaskRunLog) error {
			logTypes = append(logTypes, entry.Type)
			return nil
		},
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), rows)
	require.Equal(t, omnidriver.AutoCommit, fake.execOpts.Transaction)
	require.Empty(t, fake.execOpts.Isolation)
	require.Equal(t, 2, fake.execOpts.MaxRetries)
	require.NotContains(t, fake.execScript, "SET DEFINE OFF")
	require.Contains(t, fake.execScript, "INSERT INTO T VALUES (1)")
	require.Equal(t, []storepb.TaskRunLog_Type{
		storepb.TaskRunLog_COMMAND_EXECUTE,
		storepb.TaskRunLog_COMMAND_RESPONSE,
	}, logTypes)

	_, err = d.QueryConn(ctx, "SET DEFINE OFF\nSELECT 1 FROM DUAL", db.QueryContext{MaximumSQLResultSize: 1024})
	require.NoError(t, err)
	require.NotContains(t, session.gotStatement, "SET DEFINE OFF")
	require.Contains(t, session.gotStatement, "SELECT 1 FROM DUAL")
}

func TestOracleQueryConnAdapterSeam(t *testing.T) {
	ctx := context.Background()

	t.Run("reuses one session across calls and converts values", func(t *testing.T) {
		affected := int64(2)
		sess := &captureOracleSession{
			queryFn: func(_ context.Context, stmt string, _ omnidriver.QueryOptions) ([]*omnidriver.Result, error) {
				if strings.HasPrefix(stmt, "ALTER SESSION") {
					return []*omnidriver.Result{{Statement: stmt}}, nil
				}
				return []*omnidriver.Result{
					{
						Statement: stmt,
						Columns:   []omnidriver.Column{{Name: "D", TypeName: "VARCHAR2"}, {Name: "N", TypeName: "NUMBER"}},
						Rows: [][]omnidriver.Value{{
							{Kind: omnidriver.String, String: "2026/01/02"},
							{Kind: omnidriver.Null},
						}},
					},
					{
						Statement:    "UPDATE T SET A = 1",
						AffectedRows: &affected,
					},
				}, nil
			},
		}
		fake := &fakeOracleDriver{sessions: []*captureOracleSession{sess}}
		d := &Driver{spec: oracleSpec, OmniAdapter: util.OmniAdapter{Driver: fake}}
		qctx := db.QueryContext{Schema: "APP", Limit: 5, MaximumSQLResultSize: 1024}

		_, err := d.QueryConn(ctx, "ALTER SESSION SET NLS_DATE_FORMAT = 'YYYY/MM/DD'", qctx)
		require.NoError(t, err)
		results, err := d.QueryConn(ctx, "SELECT TO_CHAR(DATE '2026-01-02') AS D, NULL AS N FROM DUAL", qctx)
		require.NoError(t, err)

		require.Equal(t, 1, fake.sessionOpens)
		require.Same(t, sess, d.Session())
		require.Equal(t, "APP", sess.gotOpts.Schema)
		require.Equal(t, 5, sess.gotOpts.Limit)
		require.Len(t, results, 2)
		require.Equal(t, "2026/01/02", results[0].Rows[0].Values[0].GetStringValue())
		require.IsType(t, (*v1pb.RowValue_NullValue)(nil), results[0].Rows[0].Values[1].Kind)
		require.Equal(t, []string{"Affected Rows"}, results[1].ColumnNames)
		require.Equal(t, int64(2), results[1].Rows[0].Values[0].GetInt64Value())
	})

	t.Run("wraps session open errors", func(t *testing.T) {
		fake := &fakeOracleDriver{sessionErr: errors.New("ORA-01435")}
		d := &Driver{spec: oracleSpec, OmniAdapter: util.OmniAdapter{Driver: fake}}
		_, err := d.QueryConn(ctx, "SELECT 1 FROM DUAL", db.QueryContext{MaximumSQLResultSize: 1024})
		require.ErrorContains(t, err, "failed to open a session")
		require.ErrorContains(t, err, "ORA-01435")
	})
}

func TestOracleProbeAdapterSeam(t *testing.T) {
	ctx := context.Background()

	t.Run("runs autocommit probe on fresh session and maps cells", func(t *testing.T) {
		probeSess := &captureOracleSession{
			queryFn: func(_ context.Context, stmt string, _ omnidriver.QueryOptions) ([]*omnidriver.Result, error) {
				return []*omnidriver.Result{{
					Statement: stmt,
					Columns:   []omnidriver.Column{{Name: "OP", TypeName: "VARCHAR2"}, {Name: "META", TypeName: "JSON"}},
					Rows: [][]omnidriver.Value{{
						{Kind: omnidriver.String, String: "SELECT STATEMENT"},
						{Kind: omnidriver.Structured, String: `{"k":"v"}`},
					}},
				}}, nil
			},
		}
		fake := &fakeOracleDriver{sessions: []*captureOracleSession{probeSess}}
		d := &Driver{spec: oracleSpec, OmniAdapter: util.OmniAdapter{Driver: fake}}

		res, err := db.ProberOf(d).Probe(ctx, db.ProbeContext{Autocommit: true}, "EXPLAIN PLAN FOR SELECT 1 FROM DUAL")
		require.NoError(t, err)
		require.Equal(t, []string{"EXPLAIN PLAN FOR SELECT 1 FROM DUAL"}, probeSess.gotStatements)
		require.True(t, probeSess.closed)
		require.Equal(t, []string{"OP", "META"}, res.Columns)
		require.Equal(t, [][]any{{"SELECT STATEMENT", nil}}, res.Rows)
	})

	t.Run("propagates statement error from probe", func(t *testing.T) {
		probeSess := &captureOracleSession{
			queryFn: func(_ context.Context, stmt string, _ omnidriver.QueryOptions) ([]*omnidriver.Result, error) {
				return []*omnidriver.Result{{Statement: stmt, Err: errors.New("ORA-00942: table or view does not exist")}}, nil
			},
		}
		d := &Driver{spec: oracleSpec, OmniAdapter: util.OmniAdapter{Driver: &fakeOracleDriver{sessions: []*captureOracleSession{probeSess}}}}

		_, err := db.ProberOf(d).Probe(ctx, db.ProbeContext{Autocommit: true}, "EXPLAIN PLAN FOR SELECT * FROM NO_SUCH_TABLE")
		require.ErrorContains(t, err, "ORA-00942")
		require.True(t, probeSess.closed)
	})

	t.Run("refuses non-autocommit probes without opening a session", func(t *testing.T) {
		fake := &fakeOracleDriver{}
		d := &Driver{spec: oracleSpec, OmniAdapter: util.OmniAdapter{Driver: fake}}

		_, err := db.ProberOf(d).Probe(ctx, db.ProbeContext{PreExecutions: []string{"ALTER SESSION SET NLS_DATE_FORMAT = 'YYYY'"}}, "SELECT 1 FROM DUAL")
		require.ErrorContains(t, err, "runs alone")
		require.Zero(t, fake.sessionOpens)
	})
}

// TestOraclePrivateDatabaseLinkOwnerSeam: the link owner the omni driver answers
// is reachable from the product's driver.
func TestOraclePrivateDatabaseLinkOwnerSeam(t *testing.T) {
	ctx := context.Background()
	fake := &fakeOracleDriver{ownsLink: true}
	d := &Driver{spec: oracleSpec, OmniAdapter: util.OmniAdapter{Driver: fake}}

	linkOwner, ok := db.As[interface {
		OwnsPrivateDatabaseLink(context.Context) (bool, error)
	}](d)
	require.True(t, ok)
	owns, err := linkOwner.OwnsPrivateDatabaseLink(ctx)
	require.NoError(t, err)
	require.True(t, owns)

	fake.ownsLinkErr = errors.New("ORA-00942")
	_, err = linkOwner.OwnsPrivateDatabaseLink(ctx)
	require.ErrorContains(t, err, "ORA-00942")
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

// oracleTestPKI holds a CA, a server certificate it signs for localhost only, and a client
// certificate it signs.
type oracleTestPKI struct {
	caPEM         string
	caPool        *x509.CertPool
	server        tls.Certificate
	clientCertPEM string
	clientKeyPEM  string
}

func newOracleTestPKI(t *testing.T) *oracleTestPKI {
	t.Helper()
	ca, caKey, caPEM, _ := issueOracleCertificate(t, &x509.Certificate{
		Subject:               pkix.Name{CommonName: "Bytebase Test CA"},
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}, nil, nil)
	_, _, serverCertPEM, serverKeyPEM := issueOracleCertificate(t, &x509.Certificate{
		Subject:     pkix.Name{CommonName: "localhost"},
		DNSNames:    []string{"localhost"},
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}, ca, caKey)
	_, _, clientCertPEM, clientKeyPEM := issueOracleCertificate(t, &x509.Certificate{
		Subject:     pkix.Name{CommonName: "bytebase"},
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}, ca, caKey)
	server, err := tls.X509KeyPair([]byte(serverCertPEM), []byte(serverKeyPEM))
	require.NoError(t, err)
	caPool := x509.NewCertPool()
	caPool.AddCert(ca)
	return &oracleTestPKI{
		caPEM:         caPEM,
		caPool:        caPool,
		server:        server,
		clientCertPEM: clientCertPEM,
		clientKeyPEM:  clientKeyPEM,
	}
}

// issueOracleCertificate signs template with parentKey, or self-signs it when parent is nil. It
// returns the certificate, its key, and both in PEM.
func issueOracleCertificate(t *testing.T, template, parent *x509.Certificate, parentKey *ecdsa.PrivateKey) (*x509.Certificate, *ecdsa.PrivateKey, string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template.SerialNumber, err = rand.Int(rand.Reader, big.NewInt(1<<62))
	require.NoError(t, err)
	template.NotBefore = time.Now().Add(-time.Hour)
	template.NotAfter = time.Now().Add(time.Hour)
	if parent == nil {
		parent, parentKey = template, key
	}
	der, err := x509.CreateCertificate(rand.Reader, template, parent, &key.PublicKey, parentKey)
	require.NoError(t, err)
	certificate, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	certificatePEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	return certificate, key, string(certificatePEM), string(keyPEM)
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
