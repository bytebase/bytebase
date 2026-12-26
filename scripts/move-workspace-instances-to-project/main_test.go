package main

import (
	"bytes"
	"context"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
)

func TestRunArgsRedactsCredentials(t *testing.T) {
	t.Parallel()
	const secret = "s3cr3tPassw0rd"
	envWithSecret := func(key string) string {
		if key == "PG_URL" {
			return "postgres://admin:" + secret + "@db.example.com:5432/bytebase"
		}
		return ""
	}

	t.Run("help does not print PG_URL", func(t *testing.T) {
		t.Parallel()
		var stdout, stderr bytes.Buffer
		err := runArgs(context.Background(), "move-tool", []string{"--help"}, envWithSecret, &stdout, &stderr)
		require.NoError(t, err)
		require.Contains(t, stderr.String(), "Usage of move-tool:")
		require.NotContains(t, stdout.String(), secret)
		require.NotContains(t, stderr.String(), secret)
	})

	for _, tc := range []struct {
		name string
		args []string
		env  func(string) string
	}{
		{
			name: "unknown flag does not echo PG_URL default",
			args: []string{"--moves", "prod=payments"},
			env:  envWithSecret,
		},
		{
			name: "mistyped flag carrying DSN does not echo value",
			args: []string{"--pgg=postgres://admin:" + secret + "@db.example.com:5432/bb", "--move", "prod=payments"},
			env:  func(string) string { return "" },
		},
		{
			name: "positional argument carrying DSN is redacted",
			args: []string{"postgres://admin:" + secret + "@db.example.com:5432/bb", "--move", "prod=payments"},
			env:  envWithSecret,
		},
		{
			name: "malformed URL with raw percent in password is redacted",
			args: []string{"--pg", "postgres://admin:" + secret + "%zz@db.example.com:5432/bb", "--move", "prod=payments"},
			env:  func(string) string { return "" },
		},
		{
			name: "unsupported URL scheme is redacted",
			args: []string{"--pg", "mysql://admin:" + secret + "@db.example.com:3306/bb", "--move", "prod=payments"},
			env:  func(string) string { return "" },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			err := runArgs(context.Background(), "move-tool", tc.args, tc.env, &stdout, &stderr)
			require.Error(t, err)
			require.NotContains(t, err.Error(), secret)
			require.NotContains(t, stdout.String(), secret)
			require.NotContains(t, stderr.String(), secret)
		})
	}
}

func TestResolvePGURL(t *testing.T) {
	t.Parallel()

	dsn, err := resolvePGURL("postgres://bb@localhost:5432/bb")
	require.NoError(t, err)
	require.Equal(t, "postgres://bb@localhost:5432/bb", dsn)

	kw, err := resolvePGURL("host=/tmp port=8082 user=bb dbname=bb")
	require.NoError(t, err)
	require.Equal(t, "host=/tmp port=8082 user=bb dbname=bb", kw)

	iamKW, err := resolvePGURL("user=bb dbname=bb bytebase_gcp_cloud_sql_iam=true bytebase_gcp_cloud_sql_instance_connection_name=p:r:i")
	require.NoError(t, err)
	require.Contains(t, iamKW, "bytebase_gcp_cloud_sql_iam=true")

	secretFile := filepath.Join(t.TempDir(), "pg_url")
	require.NoError(t, os.WriteFile(secretFile, []byte("  postgresql://bb:pw@db.example.com:5432/bb\n"), 0o600))
	fromFile, err := resolvePGURL(secretFile)
	require.NoError(t, err)
	require.Equal(t, "postgresql://bb:pw@db.example.com:5432/bb", fromFile)

	badSchemeFile := filepath.Join(t.TempDir(), "bad_scheme")
	require.NoError(t, os.WriteFile(badSchemeFile, []byte("mysql://admin:s3cr3t@db.example.com:3306/bb\n"), 0o600))
	_, err = resolvePGURL(badSchemeFile)
	require.ErrorContains(t, err, "scheme must be postgres:// or postgresql://")
	require.NotContains(t, err.Error(), "s3cr3t")

	rawSecretFile := filepath.Join(t.TempDir(), "raw_secret")
	require.NoError(t, os.WriteFile(rawSecretFile, []byte("s3cr3t-not-a-dsn\n"), 0o600))
	_, err = resolvePGURL(rawSecretFile)
	require.ErrorContains(t, err, "expected a postgres:// URL or keyword=value DSN")
	require.NotContains(t, err.Error(), "s3cr3t")
}

func TestRedactConnectionErrorPreservesDiagnosticsAndScrubsDecodedPassword(t *testing.T) {
	t.Parallel()
	rawURL := "postgres://admin:s3cr3t%21Pass@127.0.0.1:5432/bb"
	_, secrets, cleanup, err := openMetadataDB(context.Background(), rawURL)
	require.NoError(t, err)
	defer cleanup()

	// Decoded password ("s3cr3t!Pass") and raw URL are scrubbed in place without
	// discarding surrounding failure context.
	connErr := redactConnectionError(
		errors.New("auth failed for s3cr3t!Pass via "+rawURL),
		secrets...,
	)
	require.EqualError(t, connErr, "auth failed for [REDACTED] via [REDACTED]")

	// Cloud IAM HTTP errors wrap network/auth failures in *url.Error; they must
	// keep their underlying error message rather than blaming URL syntax.
	iamHTTPTimeout := &url.Error{
		Op:  "Post",
		URL: "https://sqladmin.googleapis.com/sql/v1beta4/projects/p/instances/i:generateEphemeralCert",
		Err: errors.New("context deadline exceeded"),
	}
	require.ErrorContains(t, redactConnectionError(iamHTTPTimeout, secrets...), "context deadline exceeded")
	require.NotContains(t, redactConnectionError(iamHTTPTimeout, secrets...).Error(), "percent-encoding")

	// SQL preflight errors mentioning short words like "db" or "prod" (which may
	// match a secret file's path) remain intact because pgSpec is not in secrets.
	preflightErr := redactConnectionError(
		errors.New("unrolled-out plan(s) in target project(s) target db_group on prod"),
		secrets...,
	)
	require.EqualError(t, preflightErr, "unrolled-out plan(s) in target project(s) target db_group on prod")

	raiseErr := unwrapRaiseException(&pgconn.PgError{
		Severity: "ERROR",
		Code:     "P0001",
		Message:  "moved instance(s) contain database(s) assigned to other non-default project(s): instance=prod",
	})
	require.EqualError(t, raiseErr, "moved instance(s) contain database(s) assigned to other non-default project(s): instance=prod")

	sqlSyntaxErr := &pgconn.PgError{Severity: "ERROR", Code: "42P01", Message: `relation "instance" does not exist`}
	require.Same(t, sqlSyntaxErr, unwrapRaiseException(sqlSyntaxErr))
}
