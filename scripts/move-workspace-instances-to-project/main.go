// Command move-workspace-instances-to-project moves workspace-scoped instances
// into projects. See docs/operations/move-workspace-instances-to-project.md.
package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/store/dbauth"
	"github.com/bytebase/bytebase/scripts/move-workspace-instances-to-project/instancemove"
)

const (
	defaultRunTimeout     = 30 * time.Minute
	defaultConnectTimeout = 15 * time.Second
)

type moveFlags []instancemove.Move

func (m *moveFlags) String() string {
	pairs := make([]string, 0, len(*m))
	for _, move := range *m {
		pairs = append(pairs, move.InstanceID+"="+move.ProjectID)
	}
	return strings.Join(pairs, ",")
}

func (m *moveFlags) Set(value string) error {
	instance, project, ok := strings.Cut(value, "=")
	if !ok {
		return errors.New("expected <instance>=<project>")
	}
	*m = append(*m, instancemove.Move{InstanceID: instance, ProjectID: project})
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	return runArgs(ctx, os.Args[0], os.Args[1:], os.Getenv, os.Stdout, os.Stderr)
}

func runArgs(ctx context.Context, progName string, args []string, getenv func(string) string, stdout, stderr io.Writer) error {
	var moves moveFlags
	flags := flag.NewFlagSet(progName, flag.ContinueOnError)
	// Suppress stdlib flag's automatic output so mistyped flags or values that
	// accidentally contain a DSN are never echoed into logs.
	flags.SetOutput(io.Discard)
	flags.Usage = func() {}

	pgFlag := flags.String("pg", "", "connection URL or secret file path of the Bytebase metadata database (default $PG_URL)")
	apply := flags.Bool("apply", false, "commit the move; without it, every check and rewrite runs and is rolled back")
	timeout := flags.Duration("timeout", defaultRunTimeout, "overall timeout for the run (0 disables the timeout)")
	flags.Var(&moves, "move", "`instance=project` to move, as bare resource IDs; repeat for more instances")

	printUsage := func(w io.Writer) {
		fmt.Fprintf(w, "Usage of %s:\n", progName)
		flags.SetOutput(w)
		flags.PrintDefaults()
		flags.SetOutput(io.Discard)
	}

	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printUsage(stderr)
			return nil
		}
		printUsage(stderr)
		return errors.New("invalid flag or flag value; see usage above")
	}
	if flags.NArg() > 0 {
		printUsage(stderr)
		return errors.New("unexpected positional argument; pass flags only (--move <instance>=<project>)")
	}
	if *timeout < 0 {
		return errors.New("--timeout must not be negative")
	}

	pgSpec := *pgFlag
	if pgSpec == "" {
		pgSpec = getenv("PG_URL")
	}
	if pgSpec == "" {
		return errors.New("pass --pg or set PG_URL")
	}
	if len(moves) == 0 {
		return errors.New("pass at least one --move instance=project")
	}

	if *timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, *timeout)
		defer cancel()
	}

	rawURL, err := resolvePGURL(pgSpec)
	if err != nil {
		return redactConnectionError(err, pgSpec)
	}
	db, secrets, cleanup, err := openMetadataDB(ctx, rawURL)
	if err != nil {
		return redactConnectionError(err, secrets...)
	}
	defer cleanup()

	result, err := instancemove.Run(ctx, db, instancemove.Options{Moves: moves, Apply: *apply})
	if err != nil {
		return redactConnectionError(unwrapRaiseException(err), secrets...)
	}

	out := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(out, "MODE\tINSTANCE\tOLD NAME\tNEW NAME\tTARGET PROJECT\tDATABASES IN PROJECT\tDATABASES FROM DEFAULT")
	for _, s := range result.Instances {
		fmt.Fprintf(out, "%s\t%s\t%s\t%s\t%s\t%d\t%d\n", s.Mode, s.InstanceID, s.OldName, s.NewName, s.TargetProject, s.DatabasesInProject, s.DatabasesFromDefault)
	}
	fmt.Fprintln(out)
	fmt.Fprintln(out, "STEP\tMODE\tTARGET\tROWS CHANGED")
	for _, s := range result.Tables {
		fmt.Fprintf(out, "%d\t%s\t%s\t%d\n", s.Step, s.Mode, s.Target, s.RowsChanged)
	}
	if err := out.Flush(); err != nil {
		return err
	}
	for _, warning := range result.Warnings {
		fmt.Fprintln(stderr, "warning:", warning)
	}
	if *apply {
		fmt.Fprintf(stderr, "Moved %d instance(s) into project scope (schema %s).\n", len(result.Instances), result.SchemaVersion)
	} else {
		fmt.Fprintf(stderr, "Dry run complete for %d instance(s) on schema %s: all changes rolled back (apply = FALSE).\n", len(result.Instances), result.SchemaVersion)
	}
	return nil
}

func openMetadataDB(ctx context.Context, rawURL string) (*sql.DB, []string, func(), error) {
	config, err := pgx.ParseConfig(rawURL)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			return nil, nil, nil, errors.New("invalid connection URL (check URL syntax and percent-encoding of credentials)")
		}
		return nil, nil, nil, redactConnectionError(err, rawURL)
	}
	secrets := []string{rawURL}
	if config.Password != "" {
		secrets = append(secrets, config.Password)
	}
	if config.ConnectTimeout == 0 {
		config.ConnectTimeout = defaultConnectTimeout
	}
	openOptions, authCleanup, err := dbauth.Configure(ctx, config)
	if err != nil {
		return nil, nil, nil, redactConnectionError(err, secrets...)
	}
	db := stdlib.OpenDB(*config, openOptions...)
	cleanup := func() {
		_ = db.Close()
		if authCleanup != nil {
			_ = authCleanup()
		}
	}
	return db, secrets, cleanup, nil
}

// resolvePGURL accepts a PostgreSQL URI, a keyword-value DSN, or a path to a
// file holding one (matching backend/store/db_connection.go).
func resolvePGURL(pgSpec string) (string, error) {
	if strings.HasPrefix(pgSpec, "postgresql://") || strings.HasPrefix(pgSpec, "postgres://") || isKeywordValuePGURL(pgSpec) {
		return pgSpec, nil
	}
	if strings.Contains(pgSpec, "://") {
		return "", errors.New("invalid connection URL: scheme must be postgres:// or postgresql://")
	}
	content, err := os.ReadFile(pgSpec)
	if err != nil {
		return "", errors.New("failed to read database URL file; verify the file path or pass a postgres:// URL")
	}
	trimmed := strings.TrimSpace(string(content))
	if trimmed == "" {
		return "", errors.New("database URL file is empty")
	}
	if strings.HasPrefix(trimmed, "postgresql://") || strings.HasPrefix(trimmed, "postgres://") || isKeywordValuePGURL(trimmed) {
		return trimmed, nil
	}
	if strings.Contains(trimmed, "://") {
		return "", errors.New("invalid connection URL in database URL file: scheme must be postgres:// or postgresql://")
	}
	return "", errors.New("invalid connection URL in database URL file: expected a postgres:// URL or keyword=value DSN")
}

func isKeywordValuePGURL(s string) bool {
	for _, field := range strings.Fields(s) {
		key, _, ok := strings.Cut(field, "=")
		if !ok {
			continue
		}
		switch key {
		case "host",
			"hostaddr",
			"port",
			"dbname",
			"database",
			"user",
			"password",
			"passfile",
			"connect_timeout",
			"sslmode",
			"sslrootcert",
			"sslcert",
			"sslkey",
			"service",
			"servicefile",
			"target_session_attrs",
			"application_name":
			return true
		default:
			if dbauth.IsKeywordValueRuntimeParam(key) {
				return true
			}
		}
	}
	return false
}

// unwrapRaiseException strips pgconn's "ERROR: ... (SQLSTATE P0001)" framing
// from PL/pgSQL RAISE EXCEPTION failures so SQL and Go preflight errors share
// one CLI format.
func unwrapRaiseException(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "P0001" && pgErr.Message != "" {
		return errors.New(pgErr.Message)
	}
	return err
}

// redactConnectionError strips raw DSNs and decoded passwords from connection
// and IAM authentication errors while keeping network/auth failure causes intact.
func redactConnectionError(err error, secrets ...string) error {
	if err == nil {
		return nil
	}
	ordered := append([]string(nil), secrets...)
	slices.SortFunc(ordered, func(a, b string) int {
		return len(b) - len(a)
	})
	msg := err.Error()
	redacted := msg
	for _, secret := range ordered {
		if secret != "" {
			redacted = strings.ReplaceAll(redacted, secret, "[REDACTED]")
		}
	}
	if redacted != msg {
		return errors.New(redacted)
	}
	return err
}
