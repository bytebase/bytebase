// Package store is the implementation for managing Bytebase's own metadata in a PostgreSQL database.
package store

import (
	"sync"
	"sync/atomic"

	"context"
	"database/sql"
	"fmt"
	"time"

	lru "github.com/hashicorp/golang-lru/v2"
	"github.com/hashicorp/golang-lru/v2/expirable"
)

// Store provides database access to all raw objects.
//
// Replicas share one database, so a value cached here goes stale when another
// replica writes it. Only cache what no write can change, such as content keyed by
// its hash, or check with the database before serving it.
type Store struct {
	dbConnManager *DBConnectionManager

	capacityResolver  CapacityResolver
	capacitySaaS      bool
	cloudLicenses     CloudLicenseProvider
	reconciledBilling atomic.Pointer[map[string]time.Time]

	authSecret atomic.Pointer[string]

	// settingPublishMu serializes the postCommit callbacks of setting writes.
	// Each publisher re-reads the row under the mutex, so whichever publishes
	// last publishes current truth. It must be acquired with no transaction, row
	// lock, or pooled connection held — writers commit first, then publish — so
	// the mutex/pool wait graph stays acyclic against the bounded metadata pool.
	settingPublishMu sync.Mutex
	// settingPublishHookForTest, when set, runs between commit and publish so
	// tests can deterministically expose the ordering window.
	settingPublishHookForTest func()

	// dbSchemaCache saves parsing a large schema again. GetDBSchemaSnapshot checks
	// an entry's version before serving it. The expiry only frees memory.
	dbSchemaCache *expirable.LRU[string, *DatabaseMetadata]
	// sheetFullCache is keyed by content hash.
	sheetFullCache *lru.Cache[string, *SheetMessage]
}

// New creates a new instance of Store.
// pgURL can be either a direct PostgreSQL URL or a file path containing the URL.
func New(ctx context.Context, pgURL string) (*Store, error) {
	sheetFullCache, err := lru.New[string, *SheetMessage](10)
	if err != nil {
		return nil, err
	}

	// Initialize database connection (handles both direct URL and file-based)
	dbConnManager := NewDBConnectionManager(pgURL)
	if err := dbConnManager.Initialize(ctx); err != nil {
		return nil, err
	}

	return &Store{
		dbConnManager:  dbConnManager,
		dbSchemaCache:  expirable.NewLRU[string, *DatabaseMetadata](128, nil, 5*time.Minute),
		sheetFullCache: sheetFullCache,
	}, nil
}

// Close closes underlying db.
func (s *Store) Close() error {
	return s.dbConnManager.Close()
}

func (s *Store) GetDB() *sql.DB {
	return s.dbConnManager.GetDB()
}

// formatGroupName returns "groups/{email}" if email is set, otherwise "groups/{id}".
// This mirrors utils.FormatGroupName but avoids a circular import.
func formatGroupName(group *GroupMessage) string {
	if group.Email != "" {
		return "groups/" + group.Email
	}
	return "groups/" + group.ID
}

func getDBSchemaCacheKey(instanceID, databaseName string) string {
	return fmt.Sprintf("%s/%s", instanceID, databaseName)
}
