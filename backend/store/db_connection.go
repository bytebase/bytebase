package store

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pkg/errors"
	"go.uber.org/multierr"

	"github.com/bytebase/bytebase/backend/store/dbauth"
	"github.com/bytebase/bytebase/backend/store/qb"
)

// DBConnectionManager manages database connections with support for dynamic updates.
type DBConnectionManager struct {
	mu                      sync.Mutex
	db                      *sql.DB
	customPlanQueryExecMode pgx.QueryExecMode
	closed                  bool
	cleanup                 func() error
	pgURLOrFile             string // Either a PostgreSQL URL or a file path
	watcher                 *fsnotify.Watcher
	stopWatcher             chan struct{}
}

// NewDBConnectionManager creates a new database connection manager.
func NewDBConnectionManager(pgURLOrFile string) *DBConnectionManager {
	return &DBConnectionManager{
		pgURLOrFile: pgURLOrFile,
		stopWatcher: make(chan struct{}),
	}
}

// Initialize sets up the database connection.
// If pgURLOrFile is a file path, it reads the database URL from that file and watches for changes.
func (m *DBConnectionManager) Initialize(ctx context.Context) error {
	if m.pgURLOrFile == "" {
		return errors.New("database URL is not provided")
	}

	var pgURL string
	var err error

	// Check if it's a file path or direct URL
	if isFilePath(m.pgURLOrFile) {
		pgURL, err = readURLFromFile(m.pgURLOrFile)
		if err != nil {
			return err
		}

		// Start watching the file for changes
		if err := m.startFileWatcher(ctx, m.pgURLOrFile); err != nil {
			return errors.Wrap(err, "failed to start file watcher")
		}
	} else {
		pgURL = m.pgURLOrFile
	}

	// Create initial connection
	conn, err := createConnectionWithTracer(ctx, pgURL)
	if err != nil {
		return err
	}

	m.mu.Lock()
	m.db = conn.db
	m.customPlanQueryExecMode = conn.customPlanQueryExecMode
	m.cleanup = conn.cleanup
	m.mu.Unlock()
	return nil
}

// GetDB returns the current database connection. After Close it returns the
// same handle, closed, so a runner that outlives shutdown gets an error rather
// than a nil pointer.
func (m *DBConnectionManager) GetDB() *sql.DB {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.db
}

// Keep the execution mode paired with its pool across metadata URL reloads.
func (m *DBConnectionManager) getDBForCustomPlans() (*sql.DB, pgx.QueryExecMode) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.db, m.customPlanQueryExecMode
}

// Close stops the file watcher and closes the database connection.
func (m *DBConnectionManager) Close() error {
	if m.watcher != nil {
		close(m.stopWatcher)
		m.watcher.Close()
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.db == nil || m.closed {
		return nil
	}

	err := closeMetadataDBConnection(&metadataDBConnection{db: m.db, cleanup: m.cleanup})
	m.closed = true
	m.cleanup = nil
	return err
}

// startFileWatcher starts watching the PG_URL file for changes.
func (m *DBConnectionManager) startFileWatcher(ctx context.Context, filePath string) error {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return errors.Wrap(err, "failed to create file watcher")
	}
	m.watcher = watcher

	if err := watcher.Add(filePath); err != nil {
		watcher.Close()
		return errors.Wrapf(err, "failed to watch file: %s", filePath)
	}

	go m.watchFile(ctx, filePath)
	return nil
}

// watchFile monitors the file for changes and updates the connection when needed.
func (m *DBConnectionManager) watchFile(ctx context.Context, filePath string) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-m.stopWatcher:
			return
		case event, ok := <-m.watcher.Events:
			if !ok {
				return
			}
			if event.Op&(fsnotify.Write|fsnotify.Create) != 0 {
				m.reloadConnection(ctx, filePath)
			}
		case err, ok := <-m.watcher.Errors:
			if ok && err != nil {
				slog.Error("File watcher error", "error", err)
			}
		}
	}
}

// reloadConnection reads the updated file and swaps the database connection.
func (m *DBConnectionManager) reloadConnection(ctx context.Context, filePath string) {
	// Small delay to ensure file write is complete
	time.Sleep(100 * time.Millisecond)

	newURL, err := readURLFromFile(filePath)
	if err != nil {
		slog.Error("Failed to read updated PG URL file", "error", err, "file", filePath)
		return
	}

	slog.Info("PG URL file content updated, reconnecting database")

	// Create new connection first (zero downtime)
	newConn, err := createConnectionWithTracer(ctx, newURL)
	if err != nil {
		slog.Error("Failed to create new database connection", "error", err)
		return
	}

	// Swap connections atomically
	m.mu.Lock()
	oldDB := m.db
	oldCleanup := m.cleanup
	m.db = newConn.db
	m.customPlanQueryExecMode = newConn.customPlanQueryExecMode
	m.cleanup = newConn.cleanup
	m.closed = false
	m.mu.Unlock()

	// Gracefully drain old connections and force close after 1 hour
	if oldDB != nil {
		// Set max idle connections to 0 to gradually close connections
		// This allows active connections to complete naturally
		oldDB.SetMaxIdleConns(0)
		oldDB.SetConnMaxLifetime(1 * time.Minute)

		// Force close after 1 hour as a safety measure
		go func() {
			time.Sleep(1 * time.Hour)
			if err := closeMetadataDBConnection(&metadataDBConnection{db: oldDB, cleanup: oldCleanup}); err != nil {
				slog.Warn("Failed to force close old database connection", "error", err)
			}
		}()
	}

	slog.Info("Database connection updated successfully", "file", filePath)
}

// Helper functions

func isFilePath(s string) bool {
	if strings.HasPrefix(s, "postgresql://") || strings.HasPrefix(s, "postgres://") {
		return false
	}

	if isKeywordValuePGURL(s) {
		return false
	}

	return true
}

func isKeywordValuePGURL(s string) bool {
	for _, field := range strings.Fields(s) {
		eqIdx := strings.IndexRune(field, '=')
		if eqIdx < 0 {
			continue
		}

		switch field[:eqIdx] {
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
			if dbauth.IsKeywordValueRuntimeParam(field[:eqIdx]) {
				return true
			}
		}
	}
	return false
}

func readURLFromFile(path string) (string, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return "", errors.Wrapf(err, "failed to read database URL from file: %s", path)
	}
	return strings.TrimSpace(string(content)), nil
}

type metadataDBConnection struct {
	db                      *sql.DB
	customPlanQueryExecMode pgx.QueryExecMode
	cleanup                 func() error
}

func queryExecModeForCustomPlans(config *pgx.ConnConfig) pgx.QueryExecMode {
	mode := config.DefaultQueryExecMode
	if mode != pgx.QueryExecModeCacheStatement && mode != pgx.QueryExecModeCacheDescribe {
		return mode
	}
	if config.DescriptionCacheCapacity > 0 {
		return pgx.QueryExecModeCacheDescribe
	}
	return pgx.QueryExecModeDescribeExec
}

func closeMetadataDBConnection(conn *metadataDBConnection) error {
	if conn == nil {
		return nil
	}

	var err error
	if conn.db != nil {
		err = conn.db.Close()
	}
	if conn.cleanup != nil {
		err = multierr.Append(err, conn.cleanup())
	}
	return err
}

func createConnectionWithTracer(ctx context.Context, pgURL string) (*metadataDBConnection, error) {
	pgxConfig, err := pgx.ParseConfig(pgURL)
	if err != nil {
		return nil, errors.Wrap(err, "failed to parse database URL")
	}

	openOptions, cleanup, err := dbauth.Configure(ctx, pgxConfig)
	if err != nil {
		return nil, err
	}

	pgxConfig.Tracer = &metadataDBTracer{}
	db := stdlib.OpenDB(*pgxConfig, openOptions...)

	// Validate connection
	if err := db.PingContext(ctx); err != nil {
		_ = closeMetadataDBConnection(&metadataDBConnection{db: db, cleanup: cleanup})
		return nil, errors.Wrap(err, "failed to ping database")
	}

	// Configure connection pool
	var maxConns, reservedConns int
	q := qb.Q().Space("SHOW max_connections")
	sql, args, err := q.ToSQL()
	if err != nil {
		_ = closeMetadataDBConnection(&metadataDBConnection{db: db, cleanup: cleanup})
		return nil, errors.Wrap(err, "failed to build sql")
	}
	if err := db.QueryRowContext(ctx, sql, args...).Scan(&maxConns); err != nil {
		_ = closeMetadataDBConnection(&metadataDBConnection{db: db, cleanup: cleanup})
		return nil, errors.Wrap(err, "failed to get max_connections")
	}

	q = qb.Q().Space("SHOW superuser_reserved_connections")
	sql, args, err = q.ToSQL()
	if err != nil {
		_ = closeMetadataDBConnection(&metadataDBConnection{db: db, cleanup: cleanup})
		return nil, errors.Wrap(err, "failed to build sql")
	}
	if err := db.QueryRowContext(ctx, sql, args...).Scan(&reservedConns); err != nil {
		_ = closeMetadataDBConnection(&metadataDBConnection{db: db, cleanup: cleanup})
		return nil, errors.Wrap(err, "failed to get superuser_reserved_connections")
	}

	maxOpenConns := maxConns - reservedConns
	if maxOpenConns > 50 {
		maxOpenConns = 50
	}
	db.SetMaxOpenConns(maxOpenConns)
	// The default of two idle connections makes concurrent requests reconnect
	// constantly. The idle time hands a burst's connections back soon, because
	// replicas can share one PostgreSQL connection limit.
	db.SetMaxIdleConns(maxOpenConns)
	db.SetConnMaxIdleTime(1 * time.Minute)

	return &metadataDBConnection{
		db:                      db,
		customPlanQueryExecMode: queryExecModeForCustomPlans(pgxConfig),
		cleanup:                 cleanup,
	}, nil
}
