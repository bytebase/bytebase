package drivers

import (
	"context"
	"errors"
	"testing"
	"time"

	odriver "github.com/bytebase/omni/driver"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/util"
)

// TestOceanBaseConfig maps a data source onto the driver contract: the login, the
// database, the application name the /*app=*/ comment carries, and the extra
// parameters the MySQL family passes through.
func TestOceanBaseConfig(t *testing.T) {
	cfg, err := oceanbaseConfig(context.Background(), newDriver(oceanbaseSpec), db.ConnectionConfig{
		DataSource: &storepb.DataSource{
			Username:                  "root@test",
			Host:                      "127.0.0.1",
			Port:                      "2881",
			ExtraConnectionParameters: map[string]string{"charset": "utf8mb4", "loc": "UTC"},
		},
		Password: "secret",
		ConnectionContext: db.ConnectionContext{
			DatabaseName:  "app",
			EngineVersion: "4.3.5",
		},
	})
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", cfg.Host)
	require.Equal(t, "2881", cfg.Port)
	require.Equal(t, "app", cfg.Database)
	require.Equal(t, "root@test", cfg.User)
	require.Equal(t, "secret", cfg.Password)
	require.Equal(t, "bytebase", cfg.ApplicationName)
	require.Equal(t, "4.3.5", cfg.EngineVersion)
	require.Equal(t, map[string]string{"charset": "utf8mb4", "loc": "UTC"}, cfg.Params)
	require.Nil(t, cfg.Dial)
	require.Nil(t, cfg.TLS)
}

// TestOceanBaseConfigTLS maps the data source's TLS material onto Config.TLS,
// which the driver requires once it is set.
func TestOceanBaseConfigTLS(t *testing.T) {
	cfg, err := oceanbaseConfig(context.Background(), newDriver(oceanbaseSpec), db.ConnectionConfig{
		DataSource: &storepb.DataSource{
			Username: "root@test",
			Host:     "127.0.0.1",
			Port:     "2881",
			UseSsl:   true,
		},
		ConnectionContext: db.ConnectionContext{DatabaseName: "app"},
	})
	require.NoError(t, err)
	require.NotNil(t, cfg.TLS)
	tlsConfig, err := cfg.TLS(cfg.Host)
	require.NoError(t, err)
	require.True(t, tlsConfig.InsecureSkipVerify, "verification is off unless the data source asks for it")

	// Without use_ssl the driver negotiates the server's default instead.
	cfg, err = oceanbaseConfig(context.Background(), newDriver(oceanbaseSpec), db.ConnectionConfig{
		DataSource: &storepb.DataSource{
			Username: "root@test",
			Host:     "127.0.0.1",
			Port:     "2881",
		},
		ConnectionContext: db.ConnectionContext{DatabaseName: "app"},
	})
	require.NoError(t, err)
	require.Nil(t, cfg.TLS)
}

// TestOceanBaseRDSTLSConfig builds the TLS config an RDS IAM connection always needs:
// an operator-supplied CA wins over the downloaded AWS bundle, and verification
// is the chain-and-hostname callback.
func TestOceanBaseRDSTLSConfig(t *testing.T) {
	dataSource := &storepb.DataSource{
		Username:             "root@test",
		Host:                 "rds.example.com",
		Port:                 "3306",
		VerifyTlsCertificate: true,
		SslCa:                testOceanBaseCACertPEM,
	}
	tlsConfig, err := util.RDSTLSConfig(context.Background(), dataSource)
	require.NoError(t, err)
	require.NotNil(t, tlsConfig.RootCAs)
	require.NotNil(t, tlsConfig.VerifyPeerCertificate)

	// Verification off still encrypts, and consults no root pool.
	dataSource.VerifyTlsCertificate = false
	tlsConfig, err = util.RDSTLSConfig(context.Background(), dataSource)
	require.NoError(t, err)
	require.True(t, tlsConfig.InsecureSkipVerify)
	require.Nil(t, tlsConfig.RootCAs)
	require.Nil(t, tlsConfig.VerifyPeerCertificate)

	// A CA the operator supplied but the server cannot parse is an error rather
	// than a silent fallback to the downloaded bundle.
	dataSource.VerifyTlsCertificate = true
	dataSource.SslCa = "not a certificate"
	_, err = util.RDSRootCAs(context.Background(), dataSource)
	require.ErrorContains(t, err, "failed to parse ssl_ca certificates")
}

// A self-signed certificate's PEM is enough to prove the CA is preferred over
// the downloaded bundle: nothing here verifies a server against it.
const testOceanBaseCACertPEM = `-----BEGIN CERTIFICATE-----
MIIBhTCCASugAwIBAgIQIRi6zePL6mKjOipn+dNuaTAKBggqhkjOPQQDAjASMRAw
DgYDVQQKEwdBY21lIENvMB4XDTE3MTAyMDE5NDMwNloXDTE4MTAyMDE5NDMwNlow
EjEQMA4GA1UEChMHQWNtZSBDbzBZMBMGByqGSM49AgEGCCqGSM49AwEHA0IABD0d
7VNhbWvZLWPuj/RtHFjvtJBEwOkhbN/BnnE8rnZR8+sbwnc/KhCk3FhnpHZnQz7B
5aETbbIgmuvewdjvSBSjYzBhMA4GA1UdDwEB/wQEAwICpDATBgNVHSUEDDAKBggr
BgEFBQcDATAPBgNVHRMBAf8EBTADAQH/MCkGA1UdEQQiMCCCDmxvY2FsaG9zdDo1
NDUzgg4xMjcuMC4wLjE6NTQ1MzAKBggqhkjOPQQDAgNIADBFAiEA2zpJEPQyz6/l
Wf86aX6PepsntZv2GYlA5UpabfT2EZICICpJ5h/iI+i341gBmLiAFQOyTDT+/wQc
6MF9+Yw1Yy0t
-----END CERTIFICATE-----`

func TestOceanBaseQueryConnAndExecute(t *testing.T) {
	ctx := context.Background()
	sess := &fakeSession{}
	fake := &fakeDriver{sessions: []*fakeSession{sess}}
	d := fakeOmni(oceanbaseSpec, fake)

	_, err := d.QueryConn(ctx, "SELECT 1", db.QueryContext{
		Schema:               "app",
		Limit:                10,
		Explain:              true,
		Option:               &v1pb.QueryOption{ExplainFormat: v1pb.QueryOption_JSON},
		MaximumSQLResultSize: 1024,
		MaskingEnabled:       true,
	})
	require.NoError(t, err)
	require.Equal(t, odriver.QueryOptions{
		Limit:          10,
		Explain:        true,
		ExplainFormat:  "JSON",
		MaxResultBytes: 1024,
		MaskingEnabled: true,
	}, sess.opts)

	_, err = d.Execute(ctx, "-- txn-mode=on\n-- txn-isolation=read committed\nINSERT INTO t VALUES (1);", db.ExecuteOptions{CreateDatabase: true, MaximumRetries: 2})
	require.NoError(t, err)
	require.Equal(t, "INSERT INTO t VALUES (1);", fake.execScript)
	require.Equal(t, odriver.Transactional, fake.execOpts.Transaction)
	require.Equal(t, odriver.ReadCommitted, fake.execOpts.Isolation)
	require.False(t, fake.execOpts.CreateDatabase)
	require.Zero(t, fake.execOpts.MaxRetries)
}

func TestOceanBaseProbe(t *testing.T) {
	ctx := context.Background()
	boom := errors.New("table doesn't exist")
	answer := func(_ context.Context, statement string) ([]*odriver.Result, error) {
		switch statement {
		case "START TRANSACTION", "ROLLBACK", "SET @probe_value = 7":
			return []*odriver.Result{{}}, nil
		case "EXPLAIN UPDATE missing SET a = 1":
			return []*odriver.Result{{Err: boom}}, nil
		default:
			return []*odriver.Result{{
				Columns: []odriver.Column{{Name: "Query Plan", TypeName: "VARCHAR"}},
				Rows:    [][]odriver.Value{{{Kind: odriver.String, String: `{"EST.ROWS":2}`}}},
			}}, nil
		}
	}
	planned, failed, autocommit := &fakeSession{queryFn: answer}, &fakeSession{queryFn: answer}, &fakeSession{queryFn: answer}
	prober := db.ProberOf(fakeOmni(oceanbaseSpec, &fakeDriver{sessions: []*fakeSession{planned, failed, autocommit}}))

	res, err := prober.Probe(ctx, db.ProbeContext{PreExecutions: []string{"", "SET @probe_value = 7"}}, "EXPLAIN format=json UPDATE t SET name = 'x'")
	require.NoError(t, err)
	require.Equal(t, []string{"START TRANSACTION", "SET @probe_value = 7", "EXPLAIN format=json UPDATE t SET name = 'x'", "ROLLBACK"}, planned.statements)
	plan, err := res.Plan()
	require.NoError(t, err)
	require.Equal(t, `{"EST.ROWS":2}`, plan)

	_, err = prober.Probe(ctx, db.ProbeContext{}, "EXPLAIN UPDATE missing SET a = 1")
	require.ErrorIs(t, err, boom)
	require.Equal(t, []string{"START TRANSACTION", "EXPLAIN UPDATE missing SET a = 1", "ROLLBACK"}, failed.statements, "a failed probe still rolls back")

	_, err = prober.Probe(ctx, db.ProbeContext{Autocommit: true}, "EXPLAIN SELECT 1")
	require.NoError(t, err)
	require.Equal(t, []string{"EXPLAIN SELECT 1"}, autocommit.statements)

	// Autocommit exists for a statement the engine refuses inside a
	// transaction, so pre-executions, which need one, are refused.
	_, err = prober.Probe(ctx, db.ProbeContext{Autocommit: true, PreExecutions: []string{"SET NAMES utf8mb4"}}, "SELECT 1")
	require.ErrorContains(t, err, "cannot run outside a transaction")
}

func TestOceanBaseProbeCell(t *testing.T) {
	ts := time.Date(2026, 3, 4, 5, 6, 7, 123000000, time.UTC)
	require.Equal(t, "raw", oceanbaseProbeCell(odriver.Value{Kind: odriver.Bytes, Bytes: []byte("raw")}))
	require.Equal(t, int32(7), oceanbaseProbeCell(odriver.Value{Kind: odriver.Int32, Int64: 7}))
	require.Equal(t, uint32(9), oceanbaseProbeCell(odriver.Value{Kind: odriver.Uint32, Uint64: 9}))
	require.Nil(t, oceanbaseProbeCell(odriver.Value{Kind: odriver.Structured, Structured: map[string]any{"a": 1}}))
	require.Equal(t, ts.Format(time.RFC3339Nano), oceanbaseProbeCell(odriver.Value{Kind: odriver.Timestamp, Time: ts}))
	require.Equal(t, int64(42), oceanbaseProbeCell(odriver.Value{Kind: odriver.Int64, Int64: 42}))
}
