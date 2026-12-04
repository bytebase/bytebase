package ghost

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"

	mysqlparser "github.com/bytebase/omni/mysql/parser"
	ghostbase "github.com/github/gh-ost/go/base"
	ghostsql "github.com/github/gh-ost/go/sql"
	gomysql "github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common/engines"
	secretcomp "github.com/bytebase/bytebase/backend/component/secret"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/db/util"
	"github.com/bytebase/bytebase/backend/store"
)

type sshDialer interface {
	DialContext(context.Context, string, string) (net.Conn, error)
	Close() error
}

var getSSHDialer = func(dataSource *storepb.DataSource) (sshDialer, error) {
	return util.GetSSHClient(dataSource)
}

// defaultFlags are the flag values used unless the directive sets its own.
var defaultFlags = map[string]string{
	"attempt-instant-ddl":              "true",
	"allow-on-master":                  "true",
	"skip-metadata-lock-check":         "false",
	"heartbeat-interval-millis":        "100",
	"nice-ratio":                       "0",
	"chunk-size":                       "1000",
	"dml-batch-size":                   "10",
	"max-lag-millis":                   "1500",
	"default-retries":                  "60",
	"cut-over-lock-timeout-seconds":    "10",
	"exponential-backoff-max-interval": "64",
}

// flag is a gh-ost option the directive can set. parse checks a value and
// returns how to apply it.
type flag struct {
	name  string
	parse func(value string) (apply, error)
}

type apply func(*ghostbase.MigrationContext) error

func parsedFlag[T any](name, kind string, parse func(string) (T, error), set func(*ghostbase.MigrationContext, T) error) flag {
	return flag{name, func(value string) (apply, error) {
		v, err := parse(value)
		if err != nil {
			return nil, errors.Wrapf(err, "failed to convert %s %q to %s", name, value, kind)
		}
		return func(m *ghostbase.MigrationContext) error { return set(m, v) }, nil
	}}
}

func parseInt(value string) (int64, error)     { return strconv.ParseInt(value, 10, 64) }
func parseFloat(value string) (float64, error) { return strconv.ParseFloat(value, 64) }

func intFlag(name string, set func(*ghostbase.MigrationContext, int64)) flag {
	return parsedFlag(name, "int", parseInt, func(m *ghostbase.MigrationContext, v int64) error {
		set(m, v)
		return nil
	})
}

func boolFlag(name string, set func(*ghostbase.MigrationContext, bool)) flag {
	return parsedFlag(name, "bool", strconv.ParseBool, func(m *ghostbase.MigrationContext, v bool) error {
		set(m, v)
		return nil
	})
}

// supportedFlags are checked and applied in this order.
var supportedFlags = []flag{
	{"max-load", func(value string) (apply, error) {
		if _, err := ghostbase.ParseLoadMap(value); err != nil {
			return nil, errors.Wrapf(err, "failed to parse max-load %q", value)
		}
		return func(m *ghostbase.MigrationContext) error { return m.ReadMaxLoad(value) }, nil
	}},
	intFlag("chunk-size", (*ghostbase.MigrationContext).SetChunkSize),
	intFlag("dml-batch-size", (*ghostbase.MigrationContext).SetDMLBatchSize),
	intFlag("default-retries", (*ghostbase.MigrationContext).SetDefaultNumRetries),
	parsedFlag("cut-over-lock-timeout-seconds", "int", parseInt, func(m *ghostbase.MigrationContext, v int64) error {
		return errors.Wrapf(m.SetCutOverLockTimeoutSeconds(v), "failed to set cutover lock timeout %d", v)
	}),
	parsedFlag("exponential-backoff-max-interval", "int", parseInt, func(m *ghostbase.MigrationContext, v int64) error {
		return errors.Wrapf(m.SetExponentialBackoffMaxInterval(v), "failed to set exponential backoff max interval %d", v)
	}),
	intFlag("max-lag-millis", (*ghostbase.MigrationContext).SetMaxLagMillisecondsThrottleThreshold),
	boolFlag("allow-on-master", func(m *ghostbase.MigrationContext, v bool) { m.AllowedRunningOnMaster = v }),
	boolFlag("switch-to-rbr", func(m *ghostbase.MigrationContext, v bool) { m.SwitchToRowBinlogFormat = v }),
	boolFlag("assume-rbr", func(m *ghostbase.MigrationContext, v bool) { m.AssumeRBR = v }),
	intFlag("heartbeat-interval-millis", (*ghostbase.MigrationContext).SetHeartbeatIntervalMilliseconds),
	parsedFlag("nice-ratio", "float", parseFloat, func(m *ghostbase.MigrationContext, v float64) error {
		m.SetNiceRatio(v)
		return nil
	}),
	{"throttle-control-replicas", func(value string) (apply, error) {
		return func(m *ghostbase.MigrationContext) error {
			return errors.Wrapf(m.ReadThrottleControlReplicaKeys(value), "failed to set throttleControlReplicas")
		}, nil
	}},
	boolFlag("attempt-instant-ddl", func(m *ghostbase.MigrationContext, v bool) { m.AttemptInstantDDL = v }),
	// NewMigrationContext applies it, with the data source's host.
	boolFlag(assumeMasterHostFlag, func(*ghostbase.MigrationContext, bool) {}),
	boolFlag("skip-metadata-lock-check", func(m *ghostbase.MigrationContext, v bool) { m.SkipMetadataLockCheck = v }),
}

const assumeMasterHostFlag = "assume-master-host"

// ValidateFlags returns why gh-ost cannot run with the flags of a directive, or nil.
func ValidateFlags(flags map[string]string) error {
	_, err := parseFlags(flags)
	return err
}

func parseFlags(flags map[string]string) ([]apply, error) {
	for name := range flags {
		if !slices.ContainsFunc(supportedFlags, func(f flag) bool { return f.name == name }) {
			return nil, errors.Errorf("unsupported flag: %s", name)
		}
	}
	var applies []apply
	for _, f := range supportedFlags {
		value, ok := flags[f.name]
		if !ok {
			continue
		}
		apply, err := f.parse(value)
		if err != nil {
			return nil, err
		}
		applies = append(applies, apply)
	}
	return applies, nil
}

// NewMigrationContext is the context for gh-ost migration.
func NewMigrationContext(ctx context.Context, taskID int64, database *store.DatabaseMessage, dataSource *storepb.DataSource, tableName string, tmpTableNameSuffix string, statement string, noop bool, flags map[string]string, serverIDOffset uint) (*ghostbase.MigrationContext, func(), error) { // NOSONAR(go:S107) This existing internal API wires gh-ost configuration fields explicitly.
	resolvedDataSource, err := util.ResolveTLSMaterial(dataSource)
	if err != nil {
		return nil, nil, err
	}
	if resolvedDataSource != nil {
		dataSource = resolvedDataSource
	}

	password, err := secretcomp.ReplaceExternalSecret(ctx, dataSource.GetPassword(), dataSource.GetExternalSecret())
	if err != nil {
		return nil, nil, err
	}

	migrationContext := ghostbase.NewMigrationContext()
	migrationContext.Log = newGhostLogger(ctx)
	migrationContext.InspectorConnectionConfig.Key.Hostname = dataSource.GetHost()
	port := 3306
	if dataSource.GetPort() != "" {
		dsPort, err := strconv.Atoi(dataSource.GetPort())
		if err != nil {
			return nil, nil, errors.Wrap(err, "failed to convert port from string to int")
		}
		port = dsPort
	}
	if dataSource.GetUseSsl() {
		migrationContext.UseTLS = true
		migrationContext.TLSAllowInsecure = !dataSource.GetVerifyTlsCertificate()

		tlsCleanup, err := writeTLSMaterialTempFiles(dataSource, migrationContext)
		if err != nil {
			return nil, nil, err
		}
		defer tlsCleanup()

		if err := migrationContext.SetupTLS(); err != nil {
			return nil, nil, errors.Wrapf(err, "failed to set up tls")
		}
	}
	migrationContext.InspectorConnectionConfig.Key.Port = port
	migrationContext.CliUser = dataSource.GetUsername()
	migrationContext.CliPassword = password
	// GhostDatabaseName is our homemade parameter to allow creating temporary tables under another database.
	// Use MySQL/TiDB backup database name for gh-ost
	migrationContext.GhostDatabaseName = engines.BackupDatabaseName(storepb.Engine_MYSQL)
	migrationContext.DatabaseName = database.DatabaseName
	migrationContext.OriginalTableName = tableName
	alterStatement, err := singleLineStatement(statement)
	if err != nil {
		return nil, nil, err
	}
	migrationContext.AlterStatement = strings.TrimRight(alterStatement, "; ")
	migrationContext.Noop = noop
	// On the source and each replica, you must set the server_id system variable to establish a unique replication ID. For each server, you should pick a unique positive integer in the range from 1 to 2^32 − 1, and each ID must be different from every other ID in use by any other source or replica in the replication topology. Example: server-id=3.
	// https://dev.mysql.com/doc/refman/5.7/en/replication-options-source.html
	// Here we use serverID = offset + task.ID to avoid potential conflicts.
	migrationContext.ReplicaServerId = serverIDOffset + uint(taskID)
	// set defaults
	if err := migrationContext.SetConnectionConfig(""); err != nil {
		return nil, nil, err
	}
	migrationContext.ConcurrentCountTableRows = true
	migrationContext.HooksStatusIntervalSec = 60
	migrationContext.CutOverType = ghostbase.CutOverAtomic
	migrationContext.ThrottleHTTPIntervalMillis = 100
	migrationContext.ThrottleHTTPTimeoutMillis = 1000

	if migrationContext.AlterStatement == "" {
		return nil, nil, errors.Errorf("alterStatement must be provided and must not be empty")
	}
	parser := ghostsql.NewParserFromAlterStatement(migrationContext.AlterStatement)
	migrationContext.AlterStatementOptions = parser.GetAlterStatementOptions()

	// Check for environment variable to limit auth retries
	if maxAuthRetries := os.Getenv("GHOST_MAX_AUTH_RETRIES"); maxAuthRetries != "" {
		if retries, err := strconv.Atoi(maxAuthRetries); err == nil && retries > 0 {
			migrationContext.MaxAuthFailures = retries
			slog.InfoContext(ctx, "gh-ost auth retry limit set",
				slog.Int("max_failures", migrationContext.MaxAuthFailures),
				slog.String("source", "environment"))
		}
	} else {
		// Default to 10 retries to prevent retry storms
		migrationContext.MaxAuthFailures = 10
		slog.InfoContext(ctx, "gh-ost auth retry limit set",
			slog.Int("max_failures", migrationContext.MaxAuthFailures),
			slog.String("source", "default"))
	}
	migrationContext.ApplyCredentials()

	defaults, err := parseFlags(defaultFlags)
	if err != nil {
		return nil, nil, err
	}
	userFlags, err := parseFlags(flags)
	if err != nil {
		return nil, nil, errors.Wrapf(err, "failed to get user flags")
	}
	for _, apply := range slices.Concat(defaults, userFlags) {
		if err := apply(migrationContext); err != nil {
			return nil, nil, err
		}
	}
	if assume, _ := strconv.ParseBool(flags[assumeMasterHostFlag]); assume {
		migrationContext.AssumeMasterHostname = dataSource.GetHost()
		if dataSource.GetPort() != "" {
			migrationContext.AssumeMasterHostname += ":" + dataSource.GetPort()
		}
	}
	// Uses specified port. GCP, Aliyun, Azure are equivalent here.
	migrationContext.GoogleCloudPlatform = true

	migrationContext.ForceTmpTableName = tableName + tmpTableNameSuffix

	if migrationContext.SwitchToRowBinlogFormat && migrationContext.AssumeRBR {
		return nil, nil, errors.Errorf("switchToRBR and assumeRBR are mutually exclusive")
	}
	cleanup, err := setupSSHNetwork(dataSource, migrationContext)
	if err != nil {
		return nil, nil, err
	}
	return migrationContext, cleanup, nil
}

func setupSSHNetwork(dataSource *storepb.DataSource, migrationContext *ghostbase.MigrationContext) (func(), error) {
	if dataSource.GetSshHost() == "" {
		return noopCleanup, nil
	}

	sshClient, err := getSSHDialer(dataSource)
	if err != nil {
		return nil, err
	}

	network := "mysql-tcp-" + uuid.NewString()[:8]
	gomysql.RegisterDialContext(network, func(ctx context.Context, addr string) (net.Conn, error) {
		if sshClient == nil {
			return nil, errors.New("ssh client is not initialized")
		}
		return sshClient.DialContext(ctx, "tcp", addr)
	})
	migrationContext.InspectorConnectionConfig.Network = network
	migrationContext.InspectorConnectionConfig.Dialer = func(ctx context.Context, network, address string) (net.Conn, error) {
		if sshClient == nil {
			return nil, errors.New("ssh client is not initialized")
		}
		return sshClient.DialContext(ctx, network, address)
	}

	return func() {
		gomysql.DeregisterDialContext(network)
		if sshClient != nil {
			_ = sshClient.Close()
		}
	}, nil
}

func noopCleanup() {
	// No resource is allocated when SSH tunneling is disabled.
}

func writeTLSMaterialTempFiles(dataSource *storepb.DataSource, migrationContext *ghostbase.MigrationContext) (func(), error) {
	if (dataSource.GetSslCert() == "") != (dataSource.GetSslKey() == "") {
		return nil, errors.Errorf("ssl-cert and ssl-key must be both set or unset")
	}
	var fileNames []string
	cleanup := func() {
		for _, fileName := range fileNames {
			_ = os.Remove(fileName)
		}
	}
	for _, material := range []struct {
		pem, pattern, name string
		path               *string
	}{
		{dataSource.GetSslCa(), "gh-ost-tls-ca-*", "CA", &migrationContext.TLSCACertificate},
		{dataSource.GetSslCert(), "gh-ost-tls-cert-*", "client certificate", &migrationContext.TLSCertificate},
		{dataSource.GetSslKey(), "gh-ost-tls-key-*", "client key", &migrationContext.TLSKey},
	} {
		if material.pem == "" {
			continue
		}
		file, err := os.CreateTemp(os.TempDir(), material.pattern)
		if err != nil {
			cleanup()
			return nil, errors.Wrapf(err, "failed to create temporary %s file", material.name)
		}
		fileNames = append(fileNames, file.Name())
		if _, err := file.WriteString(material.pem); err != nil {
			_ = file.Close()
			cleanup()
			return nil, errors.Wrapf(err, "failed to write temporary %s file", material.name)
		}
		if err := file.Close(); err != nil {
			cleanup()
			return nil, errors.Wrapf(err, "failed to close temporary %s file", material.name)
		}
		*material.path = file.Name()
	}
	return cleanup, nil
}

// DropTempTables drops the tables gh-ost leaves in the ghost database.
func DropTempTables(ctx context.Context, driver db.Driver, migrationContext *ghostbase.MigrationContext) error {
	_, err := driver.Execute(ctx, fmt.Sprintf("DROP TABLE IF EXISTS %s.%s; DROP TABLE IF EXISTS %s.%s;",
		backquote(migrationContext.GhostDatabaseName), backquote(migrationContext.GetGhostTableName()),
		backquote(migrationContext.GhostDatabaseName), backquote(migrationContext.GetChangelogTableName()),
	), db.ExecuteOptions{})
	return err
}

func backquote(name string) string {
	return "`" + strings.ReplaceAll(name, "`", "``") + "`"
}

// GetTableNameFromStatement gets the table name from statement for gh-ost.
func GetTableNameFromStatement(statement string) (string, error) {
	statement, err := singleLineStatement(statement)
	if err != nil {
		return "", err
	}
	parser := ghostsql.NewParserFromAlterStatement(statement)
	if !parser.HasExplicitTable() {
		return "", errors.Errorf("failed to parse table name from statement, statement: %v", statement)
	}
	return parser.GetExplicitTable(), nil
}

// singleLineStatement returns statement on one line, as gh-ost's parser reads
// the table name with single-line regular expressions: whitespace between
// tokens collapses to one space and a line comment there is dropped, while
// each token keeps its own text. A quoted value holding a line break cannot be
// put on one line, so it is refused.
func singleLineStatement(statement string) (string, error) {
	lexer := mysqlparser.NewLexer(statement)
	var b strings.Builder
	end := 0
	for token := lexer.NextToken(); token.Type != 0 && !lexer.Failed(); token = lexer.NextToken() {
		b.WriteString(betweenTokens(statement[end:token.Loc]))
		text := statement[token.Loc:token.End]
		if strings.ContainsAny(text, "\r\n") {
			return "", errors.Errorf("gh-ost cannot run a statement whose quoted value %s spans lines", text)
		}
		b.WriteString(text)
		end = token.End
	}
	if lexer.Failed() {
		return strings.Join(strings.Fields(statement), " "), nil
	}
	b.WriteString(betweenTokens(statement[end:]))
	return strings.TrimSpace(b.String()), nil
}

// betweenTokens returns the whitespace and comments between two tokens with
// each run of whitespace as one space and each line comment as one space. An
// executable comment's opener and closer stay, as the tokens of its body are
// read as code.
func betweenTokens(gap string) string {
	var b strings.Builder
	space := false
	for i := 0; i < len(gap); {
		switch {
		case gap[i] == '#' || strings.HasPrefix(gap[i:], "--"):
			i += strings.IndexByte(gap[i:]+"\n", '\n')
			space = true
		case strings.HasPrefix(gap[i:], "/*"):
			n := len(gap) - i
			if j := strings.Index(gap[i+2:], "*/"); j >= 0 {
				n = j + 4
			} else if strings.HasPrefix(gap[i:], "/*!") {
				// An executable comment's closer follows its body.
				n = len("/*!")
				for i+n < len(gap) && gap[i+n] >= '0' && gap[i+n] <= '9' {
					n++
				}
			}
			if space {
				b.WriteByte(' ')
				space = false
			}
			b.WriteString(strings.Join(strings.Fields(gap[i:i+n]), " "))
			i += n
		case strings.IndexByte(" \t\n\r\v\f", gap[i]) >= 0:
			space = true
			i++
		default:
			if space {
				b.WriteByte(' ')
				space = false
			}
			b.WriteByte(gap[i])
			i++
		}
	}
	if space {
		b.WriteByte(' ')
	}
	return b.String()
}
