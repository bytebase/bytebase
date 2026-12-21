// Package schemasync is a runner that synchronize database schemas.
package schemasync

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	omnianalysis "github.com/bytebase/omni/analysis"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/pkg/errors"
	"github.com/sourcegraph/conc/pool"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bytebase/bytebase/backend/common/engines"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/component/dbfactory"
	"github.com/bytebase/bytebase/backend/component/productmetrics"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
	"github.com/bytebase/bytebase/backend/plugin/parser"
	"github.com/bytebase/bytebase/backend/store"
)

const (
	instanceSyncInterval        = 15 * time.Minute
	databaseSyncCheckerInterval = 10 * time.Second
	syncTimeout                 = 15 * time.Minute
	// defaultSyncInterval means never sync.
	defaultSyncInterval = 0 * time.Second
	MaximumOutstanding  = 100
)

// NewSyncer creates a schema syncer.
func NewSyncer(stores *store.Store, dbFactory *dbfactory.DBFactory, licenseService *enterprise.LicenseService, productMetrics *productmetrics.ProductMetrics) *Syncer {
	return &Syncer{
		store:          stores,
		dbFactory:      dbFactory,
		licenseService: licenseService,
		productMetrics: productMetrics,
	}
}

// Syncer is the schema syncer.
type Syncer struct {
	store           *store.Store
	dbFactory       *dbfactory.DBFactory
	licenseService  *enterprise.LicenseService
	productMetrics  *productmetrics.ProductMetrics
	databaseSyncMap sync.Map // map[string]*store.DatabaseMessage, requested syncs only
}

// Run will run the schema syncer once.
func (s *Syncer) Run(ctx context.Context, wg *sync.WaitGroup) {
	defer wg.Done()

	sp := pool.New()
	sp.Go(func() {
		slog.Debug(fmt.Sprintf("Schema syncer started and will run every %v", instanceSyncInterval))
		ticker := time.NewTicker(instanceSyncInterval)
		defer ticker.Stop()

		for {
			select {
			case <-ticker.C:
				if err := s.licenseService.CheckReplicaLimit(ctx); err != nil {
					slog.Warn("Schema syncer skipped due to HA license restriction", log.BBError(err))
					continue
				}
				s.trySyncAll(ctx)
			case <-ctx.Done(): // if cancel() execute
				return
			}
		}
	})

	sp.Go(func() {
		ticker := time.NewTicker(databaseSyncCheckerInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if err := s.licenseService.CheckReplicaLimit(ctx); err != nil {
					slog.Warn("Database sync checker skipped due to HA license restriction", log.BBError(err))
					continue
				}
				if err := s.syncQueuedDatabases(ctx); err != nil {
					slog.Error("Failed to run database sync cycle", log.BBError(err))
					continue
				}
			case <-ctx.Done(): // if cancel() execute
				return
			}
		}
	})
	sp.Wait()
}

// trySyncAll syncs the instances and databases that are due. It holds the advisory
// lock until every sync has finished, so that no other replica finds them still due.
func (s *Syncer) trySyncAll(ctx context.Context) {
	startedAt := time.Now()
	result := productmetrics.ResultFailure
	defer func() {
		if r := recover(); r != nil {
			err, ok := r.(error)
			if !ok {
				err = errors.Errorf("%v", r)
			}
			slog.Error("Instance syncer PANIC RECOVER", log.BBError(err), log.BBStack("panic-stack"))
		}
		if !errors.Is(ctx.Err(), context.Canceled) && s.productMetrics != nil {
			s.productMetrics.RecordRunnerRun(productmetrics.RunnerInstanceSync, result, time.Since(startedAt))
		}
	}()

	tx, err := s.store.GetDB().BeginTx(ctx, nil)
	if err != nil {
		slog.Error("Failed to begin schema syncer transaction", log.BBError(err))
		return
	}
	defer func() {
		if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			result = productmetrics.ResultFailure
			slog.Error("Failed to rollback schema syncer transaction", log.BBError(err))
		}
	}()

	if _, err := tx.ExecContext(ctx, "SET LOCAL idle_in_transaction_session_timeout = 0"); err != nil {
		slog.Error("Failed to configure schema syncer transaction", log.BBError(err))
		return
	}

	acquired, err := store.TryAdvisoryXactLock(ctx, tx, store.AdvisoryLockKeySchemaSyncer)
	if err != nil {
		slog.Error("Failed to acquire schema syncer advisory lock", log.BBError(err))
		return
	}
	if !acquired {
		slog.Debug("Schema syncer advisory lock held by another replica, skipping")
		result = productmetrics.ResultSkipped
		return
	}

	wp := pool.New().WithMaxGoroutines(MaximumOutstanding)
	var syncFailed atomic.Bool
	instances, err := s.store.ListAllInstances(ctx, false)
	if err != nil {
		slog.Error("Failed to retrieve instances", log.BBError(err))
		return
	}
	now := time.Now()
	intervals := map[string]time.Duration{}
	for _, instance := range instances {
		instance := instance
		interval := s.getOrDefaultSyncInterval(ctx, instance)
		intervals[instance.ResourceID] = interval
		if interval == defaultSyncInterval {
			continue
		}
		lastSyncTime := getOrDefaultLastSyncTime(instance.Metadata.LastSyncTime)
		// lastSyncTime + syncInterval > now
		// Next round not started yet.
		nextSyncTime := lastSyncTime.Add(interval)
		if now.Before(nextSyncTime) {
			continue
		}
		// This loop waits for free workers, so read the project again for each instance.
		canSchedule, err := s.canScheduleInstanceSync(ctx, instance, map[string]bool{})
		if err != nil {
			syncFailed.Store(true)
			slog.Error("Failed to determine whether instance sync can be scheduled",
				slog.String("instance", instance.ResourceID),
				log.BBError(err))
			continue
		}
		if !canSchedule {
			continue
		}

		wp.Go(func() {
			slog.Debug("Sync instance schema", slog.String("instance", instance.ResourceID))
			if _, _, _, err := s.SyncInstance(ctx, instance); err != nil {
				syncFailed.Store(true)
				slog.Debug("Failed to sync instance",
					slog.String("instance", instance.ResourceID),
					slog.String("error", err.Error()))
			}
		})
	}
	wp.Wait()

	instancesMap := map[string]*store.InstanceMessage{}
	for _, instance := range instances {
		instancesMap[instance.ResourceID] = instance
	}

	databases, err := s.store.ListDatabases(ctx, &store.FindDatabaseMessage{})
	if err != nil {
		slog.Error("Failed to retrieve databases", log.BBError(err))
		return
	}
	activeProjects := map[string]bool{}
	dbwp := pool.New().WithMaxGoroutines(MaximumOutstanding)
	for _, database := range databases {
		database := database
		if database.Deleted {
			continue
		}
		instance, ok := instancesMap[database.InstanceID]
		if !ok {
			continue
		}
		// The database inherits the sync interval from the instance.
		interval := intervals[database.InstanceID]
		if interval == defaultSyncInterval {
			continue
		}
		lastSyncTime := getOrDefaultLastSyncTime(database.Metadata.LastSyncTime)
		// lastSyncTime + syncInterval > now
		// Next round not started yet.
		nextSyncTime := lastSyncTime.Add(interval)
		if now.Before(nextSyncTime) {
			continue
		}
		canSchedule, err := s.canScheduleDatabaseSync(ctx, instance, database, activeProjects)
		if err != nil {
			syncFailed.Store(true)
			slog.Error("Failed to determine whether database sync can be scheduled",
				slog.String("instance", database.InstanceID),
				slog.String("database", database.DatabaseName),
				log.BBError(err))
			continue
		}
		if !canSchedule {
			continue
		}

		dbwp.Go(func() {
			if err := s.syncDatabase(ctx, database); err != nil {
				syncFailed.Store(true)
			}
		})
	}
	dbwp.Wait()

	if !syncFailed.Load() {
		result = productmetrics.ResultSuccess
	}
}

func (s *Syncer) syncQueuedDatabases(ctx context.Context) (retErr error) {
	startedAt := time.Now()
	result := productmetrics.ResultFailure
	defer func() {
		if !errors.Is(ctx.Err(), context.Canceled) && s.productMetrics != nil {
			s.productMetrics.RecordRunnerRun(productmetrics.RunnerDatabaseSync, result, time.Since(startedAt))
		}
	}()
	defer func() {
		if r := recover(); r != nil {
			panicErr, ok := r.(error)
			if !ok {
				panicErr = errors.Errorf("%v", r)
			}
			retErr = errors.Wrap(panicErr, "database sync checker panic")
			slog.Error("Database sync checker PANIC RECOVER", log.BBError(retErr), log.BBStack("panic-stack"))
		}
	}()

	// Drain a snapshot and drop entries with CompareAndDelete, so that a request made
	// during the drain is not dropped because of a project read before it.
	queued := maps.Collect(s.databaseSyncMap.Range)
	if len(queued) == 0 {
		result = productmetrics.ResultSuccess
		return nil
	}

	instances, err := s.store.ListAllInstances(ctx, false)
	if err != nil {
		return errors.Wrap(err, "failed to list instances")
	}
	instanceMap := make(map[string]*store.InstanceMessage)
	for _, instance := range instances {
		instanceMap[instance.ResourceID] = instance
	}
	// A project can be archived after its databases were queued, so read it again.
	activeProjects := map[string]bool{}
	dbwp := pool.New().WithMaxGoroutines(MaximumOutstanding)
	var syncFailed atomic.Bool
	for key, value := range queued {
		database, ok := value.(*store.DatabaseMessage)
		if !ok {
			continue
		}

		instance, ok := instanceMap[database.InstanceID]
		if !ok {
			s.databaseSyncMap.CompareAndDelete(key, value)
			continue
		}
		canSchedule, err := s.canScheduleDatabaseSync(ctx, instance, database, activeProjects)
		if err != nil {
			syncFailed.Store(true)
			slog.Error("Failed to determine whether queued database sync can be scheduled",
				slog.String("instance", database.InstanceID),
				slog.String("database", database.DatabaseName),
				log.BBError(err))
			continue
		}
		if !canSchedule {
			s.databaseSyncMap.CompareAndDelete(key, value)
			continue
		}
		s.databaseSyncMap.Delete(key)
		dbwp.Go(func() {
			if err := s.syncDatabase(ctx, database); err != nil {
				syncFailed.Store(true)
			}
		})
	}
	dbwp.Wait()

	if syncFailed.Load() {
		return errors.New("one or more queued database synchronizations failed")
	}
	result = productmetrics.ResultSuccess
	return nil
}

// syncDatabase syncs a database schema and records a failure in the database metadata.
func (s *Syncer) syncDatabase(ctx context.Context, database *store.DatabaseMessage) error {
	slog.Debug("Sync database schema", slog.String("instance", database.InstanceID), slog.String("database", database.DatabaseName))
	err := s.SyncDatabaseSchema(ctx, database)
	if err == nil {
		return nil
	}
	slog.Debug("Failed to sync database schema",
		slog.String("instance", database.InstanceID),
		slog.String("databaseName", database.DatabaseName),
		log.BBError(err))
	if _, updateErr := s.store.UpdateDatabase(ctx, &store.UpdateDatabaseMessage{
		InstanceID:   database.InstanceID,
		DatabaseName: database.DatabaseName,
		MetadataUpdates: []func(*storepb.DatabaseMetadata){
			func(md *storepb.DatabaseMetadata) {
				md.SyncStatus = storepb.SyncStatus_SYNC_STATUS_FAILED
				md.SyncError = err.Error()
				md.LastSyncTime = timestamppb.Now()
			},
		},
	}); updateErr != nil {
		slog.Error("Failed to update database sync error",
			slog.String("instance", database.InstanceID),
			slog.String("database", database.DatabaseName),
			log.BBError(updateErr))
	}
	return err
}

func (s *Syncer) canScheduleInstanceSync(ctx context.Context, instance *store.InstanceMessage, activeProjects map[string]bool) (bool, error) {
	if instance.ProjectID == nil {
		return true, nil
	}
	return s.isProjectActive(ctx, *instance.ProjectID, activeProjects)
}

func (s *Syncer) canScheduleDatabaseSync(ctx context.Context, instance *store.InstanceMessage, database *store.DatabaseMessage, activeProjects map[string]bool) (bool, error) {
	if database.Deleted {
		return false, nil
	}
	canSchedule, err := s.canScheduleInstanceSync(ctx, instance, activeProjects)
	if err != nil || !canSchedule {
		return canSchedule, err
	}
	return s.isProjectActive(ctx, database.ProjectID, activeProjects)
}

// isProjectActive reads each project once per activeProjects map, which must not
// outlive a cycle. A failed read is not kept.
func (s *Syncer) isProjectActive(ctx context.Context, projectID string, activeProjects map[string]bool) (bool, error) {
	if active, ok := activeProjects[projectID]; ok {
		return active, nil
	}
	project, err := s.store.GetProjectByResourceID(ctx, projectID)
	if err != nil {
		return false, errors.Wrapf(err, "failed to get project %q for schema sync", projectID)
	}
	if project == nil {
		slog.Warn("project not found for schema sync", slog.String("project", projectID))
	}
	active := project != nil && !project.Deleted
	activeProjects[projectID] = active
	return active, nil
}

// SyncAllDatabases queues the databases. syncQueuedDatabases drops those whose
// project is archived.
func (s *Syncer) SyncAllDatabases(ctx context.Context, instance *store.InstanceMessage) {
	find := &store.FindDatabaseMessage{}
	if instance != nil {
		canSchedule, err := s.canScheduleInstanceSync(ctx, instance, map[string]bool{})
		if err != nil {
			slog.Error("Failed to determine whether instance sync can be scheduled",
				slog.String("instance", instance.ResourceID),
				log.BBError(err))
			return
		}
		if !canSchedule {
			return
		}
		find.InstanceID = &instance.ResourceID
	}
	databases, err := s.store.ListDatabases(ctx, find)
	if err != nil {
		slog.Debug("Failed to find databases to sync",
			slog.String("error", err.Error()))
		return
	}

	s.SyncDatabasesAsync(databases)
}

func (s *Syncer) SyncDatabaseAsync(database *store.DatabaseMessage) {
	if database == nil || database.Deleted {
		return
	}
	s.databaseSyncMap.Store(database.String(), database)
}

func (s *Syncer) SyncDatabasesAsync(databases []*store.DatabaseMessage) {
	for _, database := range databases {
		s.SyncDatabaseAsync(database)
	}
}

// GetInstanceMeta gets the instance metadata.
func (s *Syncer) GetInstanceMeta(ctx context.Context, instance *store.InstanceMessage) (*db.InstanceMetadata, error) {
	deadlineCtx, cancelFunc := context.WithDeadline(ctx, time.Now().Add(syncTimeout))
	defer cancelFunc()
	driver, err := s.dbFactory.GetAdminDatabaseDriver(deadlineCtx, instance, nil /* database */, db.ConnectionContext{})
	if err != nil {
		return nil, err
	}
	defer driver.Close(ctx)

	instanceMeta, err := driver.SyncInstance(deadlineCtx)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to sync instance: %s", instance.ResourceID)
	}

	if instanceMeta.Metadata == nil {
		instanceMeta.Metadata = &storepb.Instance{}
	}

	instanceMeta.Metadata.LastSyncTime = timestamppb.Now()

	return instanceMeta, nil
}

// SyncInstance syncs the schema for all databases in an instance.
func (s *Syncer) SyncInstance(ctx context.Context, instance *store.InstanceMessage) (updatedInstance *store.InstanceMessage, allDatabases []*metadatapb.DatabaseSchemaMetadata, newDatabases []*store.DatabaseMessage, retErr error) {
	startedAt := time.Now()
	defer func() {
		panicValue := recover()
		if panicValue != nil {
			retErr = errorFromPanic(panicValue, "instance sync panic")
		}
		if !errors.Is(ctx.Err(), context.Canceled) && s.productMetrics != nil {
			s.productMetrics.RecordInstanceSync(instance, time.Since(startedAt), retErr)
		}
		if panicValue != nil {
			panic(panicValue)
		}
	}()
	instanceMeta, err := s.GetInstanceMeta(ctx, instance)
	if err != nil {
		return nil, nil, nil, err
	}
	metadata := proto.CloneOf(instanceMeta.Metadata)
	metadata.Version = instanceMeta.Version
	updateInstance := &store.UpdateInstanceMessage{
		ResourceID:   &instance.ResourceID,
		Workspace:    instance.Workspace,
		SyncMetadata: metadata,
	}
	updatedInstance, err = s.store.UpdateInstance(ctx, updateInstance)
	if err != nil {
		return nil, nil, nil, err
	}
	databases, err := s.store.ListDatabases(ctx, &store.FindDatabaseMessage{InstanceID: &instance.ResourceID})
	if err != nil {
		return nil, nil, nil, errors.Wrapf(err, "failed to sync database for instance: %s. Failed to find database list", instance.ResourceID)
	}
	var filteredDatabaseMetadatas []*metadatapb.DatabaseSchemaMetadata
	var databaseProjectID string
	if instance.ProjectID != nil {
		databaseProjectID = *instance.ProjectID
	} else {
		databaseProjectID, err = s.store.GetDefaultProjectID(ctx, instance.Workspace)
		if err != nil {
			return nil, nil, nil, errors.Wrapf(err, "failed to get default project ID for instance %q", instance.ResourceID)
		}
	}

	for _, databaseMetadata := range instanceMeta.Databases {
		if instance.Metadata.SyncDatabases != nil && !slices.Contains(instance.Metadata.SyncDatabases.Databases, databaseMetadata.Name) {
			continue
		}
		filteredDatabaseMetadatas = append(filteredDatabaseMetadatas, databaseMetadata)
		idx := slices.IndexFunc(databases, func(db *store.DatabaseMessage) bool { return db.DatabaseName == databaseMetadata.Name })

		if idx < 0 {
			newDatabase, err := s.store.CreateDatabaseDefault(ctx, &store.DatabaseMessage{
				InstanceID:   instance.ResourceID,
				DatabaseName: databaseMetadata.Name,
				ProjectID:    databaseProjectID,
			})
			if err != nil {
				return nil, nil, nil, errors.Wrapf(err, "failed to create instance %q database %q in sync runner", instance.ResourceID, databaseMetadata.Name)
			}
			if newDatabase != nil {
				newDatabases = append(newDatabases, newDatabase)
			}
		}
	}

	for _, database := range databases {
		idx := slices.IndexFunc(filteredDatabaseMetadatas, func(db *metadatapb.DatabaseSchemaMetadata) bool { return db.Name == database.DatabaseName })
		if idx < 0 {
			if _, err := s.store.UpdateDatabase(ctx, &store.UpdateDatabaseMessage{
				InstanceID:   instance.ResourceID,
				DatabaseName: database.DatabaseName,
				Deleted:      new(true),
			}); err != nil {
				return nil, nil, nil, errors.Errorf("failed to update database %q for instance %q", database.DatabaseName, instance.ResourceID)
			}
		}
	}

	return updatedInstance, instanceMeta.Databases, newDatabases, nil
}

// doSyncDatabaseSchema is the core implementation that syncs the schema for a database and optionally creates a sync history record.
func (s *Syncer) doSyncDatabaseSchema(ctx context.Context, database *store.DatabaseMessage, createSyncHistory bool) (syncHistoryResourceID string, retErr error) {
	if database == nil {
		return "", errors.New("cannot sync nil database")
	}
	defer func() {
		panicValue := recover()
		if panicValue != nil {
			retErr = errorFromPanic(panicValue, "database schema sync panic")
		}
		if !errors.Is(ctx.Err(), context.Canceled) && s.productMetrics != nil {
			s.productMetrics.RecordDatabaseSync(database, retErr)
		}
		if panicValue != nil {
			panic(panicValue)
		}
	}()
	instance, err := s.store.GetInstanceByResourceID(ctx, database.InstanceID)
	if err != nil {
		return "", errors.Wrapf(err, "failed to get instance %q", database.InstanceID)
	}
	if instance == nil {
		return "", errors.Errorf("instance %q not found", database.InstanceID)
	}
	deadlineCtx, cancelFunc := context.WithDeadline(ctx, time.Now().Add(syncTimeout))
	defer cancelFunc()
	driver, err := s.dbFactory.GetAdminDatabaseDriver(deadlineCtx, instance, database, db.ConnectionContext{})
	if err != nil {
		return "", err
	}
	defer driver.Close(ctx)
	// Everything below describes the database as of this instant, so it is what
	// orders this sync against the other syncs writing the same projection.
	readAt := time.Now()
	syncedDatabaseMetadata, err := driver.SyncDBSchema(deadlineCtx)
	if err != nil {
		return "", errors.Wrapf(err, "failed to sync database schema for database %q", database.DatabaseName)
	}
	var schemaBuf bytes.Buffer
	if err := driver.Dump(deadlineCtx, &schemaBuf, withoutPriorBackupSchema(instance.Metadata.GetEngine(), syncedDatabaseMetadata)); err != nil {
		return "", errors.Wrapf(err, "failed to dump database schema for database %q", database.DatabaseName)
	}
	rawDump := schemaBuf.Bytes()

	// Resolve store reads before UpdateDatabase opens its write transaction.
	// Acquiring another pool connection inside the callback can deadlock sync bursts.
	backupAvailable := s.databaseBackupAvailable(ctx, instance, syncedDatabaseMetadata)

	stored, err := s.store.UpsertDBSchema(ctx,
		database.InstanceID, database.DatabaseName,
		syncedDatabaseMetadata, rawDump, readAt,
	)
	if err != nil {
		if strings.Contains(err.Error(), "escape sequence") || strings.Contains(err.Error(), "invalid byte sequence") {
			if metadataBytes, err := protojson.Marshal(syncedDatabaseMetadata); err == nil {
				slog.Error("unsupported Unicode escape sequence", slog.String("metadata", string(metadataBytes)), slog.String("raw_dump", string(rawDump)))
			}
		}
		return "", errors.Wrapf(err, "failed to upsert database schema for database %q", database.DatabaseName)
	}

	// These values come from the same read, so leave them to the newer sync that won
	// rather than reporting this read as the database's current state. LastSyncTime
	// stays a completion time, because the sync interval is measured from it; the
	// dump's own freshness is db_schema.synced_at.
	if stored {
		if _, err := s.store.UpdateDatabase(ctx, &store.UpdateDatabaseMessage{
			InstanceID:   database.InstanceID,
			DatabaseName: database.DatabaseName,
			Deleted:      new(false),
			MetadataUpdates: []func(*storepb.DatabaseMetadata){
				func(md *storepb.DatabaseMetadata) {
					md.LastSyncTime = timestamppb.Now()
					md.BackupAvailable = backupAvailable
					md.Datashare = syncedDatabaseMetadata.Datashare
					md.SyncStatus = storepb.SyncStatus_SYNC_STATUS_OK
					md.SyncError = ""
				},
			},
		}); err != nil {
			return "", errors.Wrapf(err, "failed to update database %q for instance %q", database.DatabaseName, database.InstanceID)
		}
	} else {
		slog.Debug("Skipped stale database schema sync",
			slog.String("instance", database.InstanceID),
			slog.String("database", database.DatabaseName),
			slog.Time("readAt", readAt))
	}

	// Create sync history if requested
	if createSyncHistory {
		resourceID, err := s.store.CreateSyncHistory(ctx, database.InstanceID, database.DatabaseName, syncedDatabaseMetadata, string(rawDump))
		if err != nil {
			if strings.Contains(err.Error(), "escape sequence") {
				if metadataBytes, err := protojson.Marshal(syncedDatabaseMetadata); err == nil {
					slog.Error("unsupported Unicode escape sequence", slog.String("metadata", string(metadataBytes)), slog.String("raw_dump", string(rawDump)))
				}
			}
			return "", errors.Wrapf(err, "failed to insert sync history for database %q", database.DatabaseName)
		}
		return resourceID, nil
	}

	return "", nil
}

func errorFromPanic(value any, message string) error {
	err, ok := value.(error)
	if !ok {
		err = errors.Errorf("%v", value)
	}
	return errors.Wrap(err, message)
}

// SyncDatabaseSchemaToHistory will sync the schema for a database and create a sync history record.
func (s *Syncer) SyncDatabaseSchemaToHistory(ctx context.Context, database *store.DatabaseMessage) (string, error) {
	return s.doSyncDatabaseSchema(ctx, database, true)
}

// SyncDatabaseSchema will sync the schema for a database.
func (s *Syncer) SyncDatabaseSchema(ctx context.Context, database *store.DatabaseMessage) error {
	_, err := s.doSyncDatabaseSchema(ctx, database, false)
	return err
}

func (s *Syncer) databaseBackupAvailable(ctx context.Context, instance *store.InstanceMessage, dbMetadata *metadatapb.DatabaseSchemaMetadata) bool {
	engine := instance.Metadata.GetEngine()
	if _, ok := parser.Capability[omnianalysis.BackupGenerator](engine); !ok {
		return false
	}
	dbName := engines.BackupDatabaseName(engine)
	if location, _ := engines.PriorBackup(engine); location == engines.BackupInSchema {
		for _, schema := range dbMetadata.GetSchemas() {
			if schema.GetName() == dbName {
				return true
			}
		}
		return false
	}
	backupDB, err := s.store.GetDatabase(ctx, &store.FindDatabaseMessage{
		InstanceID:   &instance.ResourceID,
		DatabaseName: &dbName,
	})
	if err != nil {
		slog.Debug("Failed to get backup database", "err", err)
		return false
	}
	return backupDB != nil
}

func (s *Syncer) getOrDefaultSyncInterval(ctx context.Context, instance *store.InstanceMessage) time.Duration {
	if !instance.Metadata.GetSyncInterval().IsValid() {
		return defaultSyncInterval
	}
	if instance.Metadata.GetSyncInterval().GetSeconds() == 0 && instance.Metadata.GetSyncInterval().GetNanos() == 0 {
		return defaultSyncInterval
	}
	activated := instance.Metadata.GetActivation()
	if s.licenseService != nil {
		activated = s.licenseService.IsInstanceEffectivelyActivated(ctx, instance.Workspace, instance)
	}
	if !activated {
		return defaultSyncInterval
	}
	return instance.Metadata.GetSyncInterval().AsDuration()
}

func getOrDefaultLastSyncTime(t *timestamppb.Timestamp) time.Time {
	if t.IsValid() {
		return t.AsTime()
	}
	return time.Unix(0, 0)
}

// withoutPriorBackupSchema leaves out the schema an engine keeps prior backups
// in, since a dump restores the user's database. It returns a copy and leaves
// metadata unchanged.
func withoutPriorBackupSchema(engine storepb.Engine, metadata *metadatapb.DatabaseSchemaMetadata) *metadatapb.DatabaseSchemaMetadata {
	location, backupSchema := engines.PriorBackup(engine)
	if location != engines.BackupInSchema || metadata == nil {
		return metadata
	}
	filtered := proto.CloneOf(metadata)
	filtered.Schemas = slices.DeleteFunc(filtered.Schemas, func(schema *metadatapb.SchemaMetadata) bool {
		return schema.Name == backupSchema
	})
	return filtered
}
