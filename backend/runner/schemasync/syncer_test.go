package schemasync

import (
	"context"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/pkg/errors"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/engines"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/dbfactory"
	"github.com/bytebase/bytebase/backend/component/productmetrics"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/db"
	_ "github.com/bytebase/bytebase/backend/plugin/db/drivers"
	"github.com/bytebase/bytebase/backend/store"
)

func TestSyncCyclesRecordEmptySuccess(t *testing.T) {
	ctx := context.Background()
	stores := setupSyncerStore(ctx, t)
	metrics := productmetrics.New(nil, nil)
	syncer := NewSyncer(stores, nil, nil, metrics)

	syncer.trySyncAll(ctx)
	require.NoError(t, syncer.syncQueuedDatabases(ctx))
	panicSyncer := &Syncer{productMetrics: metrics}
	panicSyncer.trySyncAll(ctx)
	panicSyncer.SyncDatabaseAsync(&store.DatabaseMessage{InstanceID: "instance-a", DatabaseName: "app"})
	require.Error(t, panicSyncer.syncQueuedDatabases(ctx))
	require.Equal(t, uint64(1), runnerRunCount(t, metrics, productmetrics.RunnerInstanceSync, productmetrics.ResultSuccess))
	require.Equal(t, uint64(1), runnerRunCount(t, metrics, productmetrics.RunnerDatabaseSync, productmetrics.ResultSuccess))
	require.Equal(t, uint64(1), runnerRunCount(t, metrics, productmetrics.RunnerInstanceSync, productmetrics.ResultFailure))
	require.Equal(t, uint64(1), runnerRunCount(t, metrics, productmetrics.RunnerDatabaseSync, productmetrics.ResultFailure))
}

func TestTrySyncAllSkipsWhenAdvisoryLockHeld(t *testing.T) {
	ctx := context.Background()
	stores := setupSyncerStore(ctx, t)
	metrics := productmetrics.New(nil, nil)
	syncer := NewSyncer(stores, nil, nil, metrics)

	lockTx, err := stores.GetDB().BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() {
		require.NoError(t, lockTx.Rollback())
	}()
	acquired, err := store.TryAdvisoryXactLock(ctx, lockTx, store.AdvisoryLockKeySchemaSyncer)
	require.NoError(t, err)
	require.True(t, acquired)

	syncer.trySyncAll(ctx)
	require.Equal(t, uint64(1), runnerRunCount(t, metrics, productmetrics.RunnerInstanceSync, productmetrics.ResultSkipped))
	require.Zero(t, runnerRunCount(t, metrics, productmetrics.RunnerInstanceSync, productmetrics.ResultSuccess))
}

func TestTrySyncAllReleasesAdvisoryLockAfterRollback(t *testing.T) {
	ctx := context.Background()
	stores := setupSyncerStore(ctx, t)
	metrics := productmetrics.New(nil, nil)
	syncer := NewSyncer(stores, nil, nil, metrics)

	syncer.trySyncAll(ctx)
	require.Equal(t, uint64(1), runnerRunCount(t, metrics, productmetrics.RunnerInstanceSync, productmetrics.ResultSuccess))

	tx, err := stores.GetDB().BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() {
		require.NoError(t, tx.Rollback())
	}()
	acquired, err := store.TryAdvisoryXactLock(ctx, tx, store.AdvisoryLockKeySchemaSyncer)
	require.NoError(t, err)
	require.True(t, acquired)
}

func TestSyncInstancePanicRecordsFailure(t *testing.T) {
	metrics := productmetrics.New(nil, nil)
	instance := &store.InstanceMessage{
		ResourceID: "instance-a",
		Metadata: &storepb.Instance{
			DataSources: []*storepb.DataSource{{Type: storepb.DataSourceType_ADMIN}},
		},
	}
	syncer := &Syncer{productMetrics: metrics}

	require.Panics(t, func() {
		_, _, _, _ = syncer.SyncInstance(context.Background(), instance)
	})
	require.Equal(t, uint64(1), syncMetricCount(t, metrics, map[string]string{
		"result":               string(productmetrics.ResultFailure),
		"bytebase_instance_id": instance.ResourceID,
	}))
}

func TestSyncDatabaseSchemaPanicRecordsFailure(t *testing.T) {
	metrics := productmetrics.New(nil, nil)
	database := &store.DatabaseMessage{InstanceID: "instance-a", DatabaseName: "db-a"}
	syncer := &Syncer{productMetrics: metrics}

	require.Panics(t, func() {
		_ = syncer.SyncDatabaseSchema(context.Background(), database)
	})
	require.Equal(t, uint64(1), syncMetricCount(t, metrics, map[string]string{
		"result":               string(productmetrics.ResultFailure),
		"bytebase_instance_id": database.InstanceID,
		"database":             database.DatabaseName,
	}))
}

func runnerRunCount(t *testing.T, metrics *productmetrics.ProductMetrics, runner productmetrics.Runner, result productmetrics.RunnerResult) uint64 {
	t.Helper()
	ch := make(chan prometheus.Metric, 16)
	go func() {
		metrics.Collect(ch)
		close(ch)
	}()

	var count uint64
	for metric := range ch {
		var dtoMetric dto.Metric
		if metric.Write(&dtoMetric) != nil {
			continue
		}
		labels := map[string]string{}
		for _, label := range dtoMetric.GetLabel() {
			labels[label.GetName()] = label.GetValue()
		}
		if labels["runner"] == string(runner) && labels["result"] == string(result) {
			count += dtoMetric.GetHistogram().GetSampleCount()
		}
	}
	return count
}

func syncMetricCount(t *testing.T, metrics *productmetrics.ProductMetrics, expectedLabels map[string]string) uint64 {
	t.Helper()
	ch := make(chan prometheus.Metric, 16)
	go func() {
		metrics.Collect(ch)
		close(ch)
	}()

	for metric := range ch {
		var dtoMetric dto.Metric
		if metric.Write(&dtoMetric) != nil {
			continue
		}
		labels := map[string]string{}
		for _, label := range dtoMetric.GetLabel() {
			labels[label.GetName()] = label.GetValue()
		}
		if len(labels) != len(expectedLabels) {
			continue
		}
		matches := true
		for name, value := range expectedLabels {
			if labels[name] != value {
				matches = false
				break
			}
		}
		if !matches {
			continue
		}
		if dtoMetric.GetHistogram() != nil {
			return dtoMetric.GetHistogram().GetSampleCount()
		}
		if dtoMetric.GetCounter() != nil {
			return uint64(dtoMetric.GetCounter().GetValue())
		}
	}
	return 0
}

// TestSyncDatabaseSchemaNilDatabase pins the guard that prevents a nil
// *store.DatabaseMessage from panicking the syncer. Callers may receive
// (nil, nil) from store.GetDatabase when the referenced database is not
// tracked by Bytebase; the syncer must return a descriptive error instead
// of dereferencing the nil pointer. Regression test for BYT-9309.
func TestSyncDatabaseSchemaNilDatabase(t *testing.T) {
	s := &Syncer{}

	_, err := s.doSyncDatabaseSchema(context.Background(), nil, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "nil database")

	err = s.SyncDatabaseSchema(context.Background(), nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "nil database")

	_, err = s.SyncDatabaseSchemaToHistory(context.Background(), nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "nil database")
}

func TestGetOrDefaultSyncIntervalFollowsThePlan(t *testing.T) {
	customInterval := 10 * time.Minute
	instance := &store.InstanceMessage{
		Workspace: "paid",
		Metadata:  &storepb.Instance{SyncInterval: durationpb.New(customInterval)},
	}
	syncsOnSchedule := func(workspace string) bool { return workspace == "paid" }

	require.Equal(t, customInterval, getOrDefaultSyncInterval(instance, syncsOnSchedule))

	instance.Workspace = "free"
	require.Equal(t, defaultSyncInterval, getOrDefaultSyncInterval(instance, syncsOnSchedule))
}

func TestTrySyncAllSkipsDatabasesInArchivedProjects(t *testing.T) {
	ctx := context.Background()
	s := setupSyncerStore(ctx, t)
	archived := true
	require.NoError(t, s.UpdateProjects(ctx, &store.UpdateProjectMessage{
		ResourceID: "project-a",
		Workspace:  "default",
		Delete:     &archived,
	}))

	lastSyncTime := timestamppb.New(time.Now())
	_, err := s.CreateInstance(ctx, &store.InstanceMessage{
		ResourceID: "instance-a",
		Workspace:  "default",
		Metadata: &storepb.Instance{
			SyncInterval: durationpb.New(time.Minute),
			LastSyncTime: lastSyncTime,
			Engine:       storepb.Engine_POSTGRES,
			DataSources:  []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}},
		},
	})
	require.NoError(t, err)
	_, err = s.UpsertDatabase(ctx, &store.DatabaseMessage{
		ProjectID:    "project-a",
		InstanceID:   "instance-a",
		DatabaseName: "app",
		Metadata:     &storepb.DatabaseMetadata{Labels: map[string]string{}},
	})
	require.NoError(t, err)

	var opened atomic.Int32
	syncer := newSyncerWithDriver(t, s, func() (db.Driver, error) {
		opened.Add(1)
		return &poolTestDriver{}, nil
	})
	syncer.trySyncAll(ctx)
	require.Zero(t, opened.Load())

	archived = false
	require.NoError(t, s.UpdateProjects(ctx, &store.UpdateProjectMessage{
		ResourceID: "project-a",
		Workspace:  "default",
		Delete:     &archived,
	}))
	syncer.trySyncAll(ctx)
	require.Equal(t, int32(1), opened.Load())
}

func TestCanScheduleInstanceSyncRequiresActiveProject(t *testing.T) {
	ctx := context.Background()
	s := setupSyncerStore(ctx, t)
	projectID := "project-a"
	syncer := NewSyncer(s, nil, nil, nil)
	instance := &store.InstanceMessage{ProjectID: &projectID}

	archived := true
	require.NoError(t, s.UpdateProjects(ctx, &store.UpdateProjectMessage{
		ResourceID: projectID,
		Workspace:  "default",
		Delete:     &archived,
	}))
	canSchedule, err := syncer.canScheduleInstanceSync(ctx, instance, map[string]bool{})
	require.NoError(t, err)
	require.False(t, canSchedule)

	archived = false
	require.NoError(t, s.UpdateProjects(ctx, &store.UpdateProjectMessage{
		ResourceID: projectID,
		Workspace:  "default",
		Delete:     &archived,
	}))
	canSchedule, err = syncer.canScheduleInstanceSync(ctx, instance, map[string]bool{})
	require.NoError(t, err)
	require.True(t, canSchedule)
}

func TestTrySyncAllProjectLookupFailureRecordsFailure(t *testing.T) {
	ctx := context.Background()
	stores := setupSyncerStore(ctx, t)
	licenses := newEnterpriseLicenses(ctx, t, stores)
	projectID := "project-a"
	_, err := stores.CreateInstance(ctx, &store.InstanceMessage{
		ResourceID: "instance-a",
		Workspace:  "default",
		ProjectID:  &projectID,
		Metadata: &storepb.Instance{
			SyncInterval: durationpb.New(time.Minute),
			Engine:       storepb.Engine_POSTGRES,
			DataSources:  []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}},
		},
	})
	require.NoError(t, err)
	_, err = stores.GetDB().ExecContext(ctx, "ALTER TABLE project RENAME TO unavailable_project")
	require.NoError(t, err)

	metrics := productmetrics.New(nil, nil)
	syncer := NewSyncer(stores, nil, licenses, metrics)
	syncer.trySyncAll(ctx)

	require.Equal(t, uint64(1), runnerRunCount(t, metrics, productmetrics.RunnerInstanceSync, productmetrics.ResultFailure))
	require.Zero(t, runnerRunCount(t, metrics, productmetrics.RunnerInstanceSync, productmetrics.ResultSuccess))
}

func TestSyncQueuedDatabasesProjectLookupFailureRecordsFailure(t *testing.T) {
	ctx := context.Background()
	stores := setupSyncerStore(ctx, t)
	_, err := stores.CreateInstance(ctx, &store.InstanceMessage{
		ResourceID: "instance-a",
		Workspace:  "default",
		Metadata: &storepb.Instance{
			Engine:      storepb.Engine_POSTGRES,
			DataSources: []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}},
		},
	})
	require.NoError(t, err)
	_, err = stores.GetDB().ExecContext(ctx, `
		UPDATE project SET setting = '[]' WHERE resource_id = 'project-a';
		INSERT INTO project (resource_id, workspace, name, deleted) VALUES ('project-b', 'default', 'Project B', TRUE);
	`)
	require.NoError(t, err)

	metrics := productmetrics.New(nil, nil)
	syncer := NewSyncer(stores, nil, nil, metrics)
	syncer.SyncDatabasesAsync([]*store.DatabaseMessage{
		{ProjectID: "project-a", InstanceID: "instance-a", DatabaseName: "unreadable1"},
		{ProjectID: "project-a", InstanceID: "instance-a", DatabaseName: "unreadable2"},
		{ProjectID: "project-b", InstanceID: "instance-a", DatabaseName: "archived"},
	})

	require.Error(t, syncer.syncQueuedDatabases(ctx))
	require.Equal(t, uint64(1), runnerRunCount(t, metrics, productmetrics.RunnerDatabaseSync, productmetrics.ResultFailure))
	require.Zero(t, runnerRunCount(t, metrics, productmetrics.RunnerDatabaseSync, productmetrics.ResultSuccess))
	var queued []string
	syncer.databaseSyncMap.Range(func(_, value any) bool {
		queued = append(queued, value.(*store.DatabaseMessage).DatabaseName)
		return true
	})
	require.ElementsMatch(t, []string{"unreadable1", "unreadable2"}, queued)
}

func TestSyncCyclesReadEachProjectOnce(t *testing.T) {
	ctx := context.Background()
	stores := setupSyncerStore(ctx, t)
	licenses := newEnterpriseLicenses(ctx, t, stores)
	projectID := "project-a"
	for _, id := range []string{"instance-a", "instance-b"} {
		_, err := stores.CreateInstance(ctx, &store.InstanceMessage{
			ResourceID: id,
			Workspace:  "default",
			ProjectID:  &projectID,
			Metadata: &storepb.Instance{
				SyncInterval: durationpb.New(time.Hour),
				LastSyncTime: timestamppb.Now(),
				Engine:       storepb.Engine_POSTGRES,
				DataSources:  []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}},
			},
		})
		require.NoError(t, err)
	}
	const databaseCount = 20
	for i := range databaseCount {
		_, err := stores.UpsertDatabase(ctx, &store.DatabaseMessage{
			ProjectID:    projectID,
			InstanceID:   "instance-a",
			DatabaseName: fmt.Sprintf("app%d", i),
			Metadata:     &storepb.DatabaseMetadata{},
		})
		require.NoError(t, err)
	}
	databases, err := stores.ListDatabases(ctx, &store.FindDatabaseMessage{})
	require.NoError(t, err)
	archived := true
	require.NoError(t, stores.UpdateProjects(ctx, &store.UpdateProjectMessage{
		ResourceID: projectID,
		Workspace:  "default",
		Delete:     &archived,
	}))
	metrics := productmetrics.New(nil, nil)
	syncer := NewSyncer(stores, nil, licenses, metrics)

	before := metadataSelectCount(t)
	syncer.trySyncAll(ctx)
	// The advisory lock, instances, the workspace's license, databases, and the project.
	require.Equal(t, uint64(5), metadataSelectCount(t)-before)

	syncer.SyncDatabasesAsync(databases)
	before = metadataSelectCount(t)
	require.NoError(t, syncer.syncQueuedDatabases(ctx))
	require.Zero(t, queuedDatabaseCount(syncer))
	// Instances and the project.
	require.Equal(t, uint64(2), metadataSelectCount(t)-before)

	before = metadataSelectCount(t)
	require.NoError(t, syncer.syncQueuedDatabases(ctx))
	require.Zero(t, metadataSelectCount(t)-before)
	require.Equal(t, uint64(2), runnerRunCount(t, metrics, productmetrics.RunnerDatabaseSync, productmetrics.ResultSuccess))
}

func TestSyncQueuedDatabasesKeepsRequestsMadeDuringDrain(t *testing.T) {
	ctx := context.Background()
	stores := setupSyncerStore(ctx, t)
	const activeCount, archivedCount = MaximumOutstanding + 50, 20
	_, err := stores.GetDB().ExecContext(ctx, `
		INSERT INTO project (resource_id, workspace, name, deleted) VALUES ('project-b', 'default', 'Project B', TRUE);
		INSERT INTO instance (resource_id, workspace, metadata) VALUES ('instance-a', 'default', '{"dataSources":[{"id":"admin","type":"ADMIN"}]}');
	`)
	require.NoError(t, err)
	_, err = stores.GetDB().ExecContext(ctx, `
		INSERT INTO db (instance, name, project)
		SELECT 'instance-a', 'active' || i, 'project-a' FROM generate_series(1, $1::int) i
		UNION ALL
		SELECT 'instance-a', 'archived' || i, 'project-b' FROM generate_series(1, $2::int) i
	`, activeCount, archivedCount)
	require.NoError(t, err)

	opened := make(chan struct{}, activeCount+archivedCount)
	release := make(chan struct{})
	syncer := newSyncerWithDriver(t, stores, func() (db.Driver, error) {
		opened <- struct{}{}
		<-release
		return &poolTestDriver{}, nil
	})
	databases, err := stores.ListDatabases(ctx, &store.FindDatabaseMessage{})
	require.NoError(t, err)
	syncer.SyncDatabasesAsync(databases)

	drained := make(chan error, 1)
	go func() { drained <- syncer.syncQueuedDatabases(ctx) }()
	// Every worker is busy, so the drain is waiting partway through the queue.
	for range MaximumOutstanding {
		<-opened
	}
	_, err = stores.GetDB().ExecContext(ctx, "UPDATE project SET deleted = FALSE WHERE resource_id = 'project-b'")
	require.NoError(t, err)
	projectID := "project-b"
	restored, err := stores.ListDatabases(ctx, &store.FindDatabaseMessage{ProjectID: &projectID})
	require.NoError(t, err)
	require.Len(t, restored, archivedCount)
	syncer.SyncDatabasesAsync(restored)
	close(release)

	require.NoError(t, <-drained)
	require.Equal(t, archivedCount, queuedDatabaseCount(syncer))
	require.NoError(t, syncer.syncQueuedDatabases(ctx))
	require.Zero(t, queuedDatabaseCount(syncer))
	require.Len(t, opened, activeCount+archivedCount-MaximumOutstanding)
}

func TestTrySyncAllSyncsEachDatabaseOnceAcrossReplicas(t *testing.T) {
	ctx := context.Background()
	stores := setupSyncerStore(ctx, t)
	const databaseCount = 3
	_, err := stores.CreateInstance(ctx, &store.InstanceMessage{
		ResourceID: "instance-a",
		Workspace:  "default",
		Metadata: &storepb.Instance{
			SyncInterval: durationpb.New(time.Hour),
			LastSyncTime: timestamppb.Now(),
			DataSources:  []*storepb.DataSource{{Id: "admin", Type: storepb.DataSourceType_ADMIN}},
		},
	})
	require.NoError(t, err)
	_, err = stores.GetDB().ExecContext(ctx, `
		INSERT INTO db (instance, name, project)
		SELECT 'instance-a', 'app' || i, 'project-a' FROM generate_series(1, $1::int) i
	`, databaseCount)
	require.NoError(t, err)

	opened := make(chan struct{}, databaseCount)
	release := make(chan struct{})
	replicaA := newSyncerWithDriver(t, stores, func() (db.Driver, error) {
		opened <- struct{}{}
		<-release
		return &poolTestDriver{}, nil
	})
	var openedByB atomic.Int32
	replicaB := newSyncerWithDriver(t, stores, func() (db.Driver, error) {
		openedByB.Add(1)
		return &poolTestDriver{}, nil
	})

	done := make(chan struct{})
	go func() {
		defer close(done)
		replicaA.trySyncAll(ctx)
	}()
	for range databaseCount {
		<-opened
	}
	replicaB.trySyncAll(ctx)
	require.Zero(t, openedByB.Load(), "replica A is still syncing")
	close(release)
	<-done
	replicaB.trySyncAll(ctx)
	require.Zero(t, openedByB.Load(), "replica A has synced every database")

	_, err = stores.GetDB().ExecContext(ctx, "UPDATE db SET metadata = metadata - 'lastSyncTime' WHERE name = 'app1'")
	require.NoError(t, err)
	replicaB.trySyncAll(ctx)
	require.Equal(t, int32(1), openedByB.Load())
}

func TestTrySyncAllStopsInstancesOfProjectArchivedMidRound(t *testing.T) {
	ctx := context.Background()
	stores := setupSyncerStore(ctx, t)
	const instanceCount = MaximumOutstanding + 50
	_, err := stores.GetDB().ExecContext(ctx, `
		INSERT INTO instance (resource_id, workspace, project, metadata)
		SELECT 'instance-' || i, 'default', 'project-a', '{"activation":true,"syncInterval":"60s","dataSources":[{"id":"admin","type":"ADMIN"}]}'
		FROM generate_series(1, $1::int) i
	`, instanceCount)
	require.NoError(t, err)

	opened := make(chan struct{}, instanceCount)
	release := make(chan struct{})
	syncer := newSyncerWithDriver(t, stores, func() (db.Driver, error) {
		opened <- struct{}{}
		<-release
		return nil, errors.New("unreachable")
	})

	done := make(chan struct{})
	go func() {
		defer close(done)
		syncer.trySyncAll(ctx)
	}()
	for range MaximumOutstanding {
		<-opened
	}
	_, err = stores.GetDB().ExecContext(ctx, "UPDATE project SET deleted = TRUE WHERE resource_id = 'project-a'")
	require.NoError(t, err)
	close(release)
	<-done
	// One more instance may already have been checked and be waiting for a worker.
	require.LessOrEqual(t, len(opened), 1)
}

func newSyncerWithDriver(t *testing.T, stores *store.Store, open func() (db.Driver, error)) *Syncer {
	t.Helper()
	licenseService := newEnterpriseLicenses(t.Context(), t, stores)
	factory := dbfactory.New(stores, licenseService)
	factory.OpenDriver = func(context.Context, storepb.Engine, db.ConnectionConfig) (db.Driver, error) {
		return open()
	}
	return NewSyncer(stores, factory, licenseService, nil)
}

// devEnterpriseLicense is the pre-signed dev-mode Enterprise license, under
// which instances sync on a schedule.
const devEnterpriseLicense = "eyJhbGciOiJSUzI1NiIsImtpZCI6InYxIiwidHlwIjoiSldUIn0.eyJpbnN0YW5jZUNvdW50Ijo5OTksInRyaWFsaW5nIjpmYWxzZSwicGxhbiI6IkVOVEVSUFJJU0UiLCJvcmdOYW1lIjoiYmIiLCJhdWQiOiJiYi5saWNlbnNlIiwiZXhwIjo3OTc0OTc5MjAwLCJpYXQiOjE2NjM2Njc1NjEsImlzcyI6ImJ5dGViYXNlIiwic3ViIjoiMDAwMDEwMDAuIn0.JjYCMeAAMB9FlVeDFLdN3jvFcqtPsbEzaIm1YEDhUrfekthCbIOeX_DB2Bg2OUji3HSX5uDvG9AkK4Gtrc4gLMPI3D5mk3L-6wUKZ0L4REztS47LT4oxVhpqPQayYa9lKJB1YoHaqeMV4Z5FXeOXwuACoELznlwpT6pXo9xXm_I6QwQiO7-zD83XOTO4PRjByc-q3GKQu_64zJMIKiCW0I8a3GvrdSnO7jUuYU1KPmCuk0ZRq3I91m29LTo478BMST59HqCLj1GGuCKtR3SL_376XsZfUUM0iSAur5scg99zNGWRj-sUo05wbAadYx6V6TKaWrBUi_8_0RnJyP5gbA"

func newEnterpriseLicenses(ctx context.Context, t *testing.T, stores *store.Store) *enterprise.LicenseService {
	t.Helper()
	licenses, err := enterprise.NewLicenseService(common.ReleaseModeDev, stores, false, "")
	require.NoError(t, err)
	_, err = stores.UpsertSetting(ctx, &store.SettingMessage{Name: storepb.SettingName_SYSTEM, Workspace: "default", Value: &storepb.SystemSetting{}})
	require.NoError(t, err)
	require.NoError(t, licenses.StoreLicense(ctx, "default", devEnterpriseLicense))
	return licenses
}

func queuedDatabaseCount(syncer *Syncer) int {
	count := 0
	syncer.databaseSyncMap.Range(func(_, _ any) bool {
		count++
		return true
	})
	return count
}

// metadataSelectCount returns how many SELECTs this process has sent to the metadata database.
func metadataSelectCount(t *testing.T) uint64 {
	t.Helper()
	families, err := prometheus.DefaultGatherer.Gather()
	require.NoError(t, err)
	var count uint64
	for _, family := range families {
		if family.GetName() != "bytebase_metadata_db_query_duration_seconds" {
			continue
		}
		for _, metric := range family.GetMetric() {
			for _, label := range metric.GetLabel() {
				if label.GetName() == "operation" && label.GetValue() == "select" {
					count += metric.GetHistogram().GetSampleCount()
				}
			}
		}
	}
	return count
}

func setupSyncerStore(ctx context.Context, t *testing.T) *store.Store {
	t.Helper()

	db, s, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('default');
		INSERT INTO project (resource_id, workspace, name) VALUES ('project-a', 'default', 'Project A');
	`)
	require.NoError(t, err)

	return s
}

func TestSyncInstanceSkipsNeonPostgresDatabase(t *testing.T) {
	ctx := context.Background()
	stores := setupSyncerStore(ctx, t)
	pgContainer := testcontainer.SharedPgContainer(t)
	dbName, _ := testcontainer.NewPgDatabase(t)

	licenseService, err := enterprise.NewLicenseService(common.ReleaseModeDev, stores, false, "")
	require.NoError(t, err)
	syncer := NewSyncer(stores, dbfactory.New(stores, licenseService), licenseService, nil)

	adminDataSource := func() *storepb.DataSource {
		return &storepb.DataSource{
			Id:       "admin",
			Type:     storepb.DataSourceType_ADMIN,
			Host:     pgContainer.GetHost(),
			Port:     pgContainer.GetPort(),
			Username: "postgres",
			Password: "root-password",
		}
	}
	metaNames := func(dbs []*metadatapb.DatabaseSchemaMetadata) []string {
		names := make([]string, 0, len(dbs))
		for _, d := range dbs {
			names = append(names, d.Name)
		}
		return names
	}

	projectID := "project-a"
	neonInstance, err := stores.CreateInstance(ctx, &store.InstanceMessage{
		ResourceID: "instance-neon",
		Workspace:  "default",
		ProjectID:  &projectID,
		Metadata: &storepb.Instance{
			Engine:      storepb.Engine_POSTGRES,
			Vendor:      storepb.Vendor_NEON,
			DataSources: []*storepb.DataSource{adminDataSource()},
		},
	})
	require.NoError(t, err)

	neonMeta, err := syncer.GetInstanceMeta(ctx, neonInstance)
	require.NoError(t, err)
	require.Contains(t, metaNames(neonMeta.Databases), dbName)
	require.NotContains(t, metaNames(neonMeta.Databases), "postgres")

	_, allNeonDBs, newNeonDBs, err := syncer.SyncInstance(ctx, neonInstance)
	require.NoError(t, err)
	require.Contains(t, metaNames(allNeonDBs), dbName)
	require.NotContains(t, metaNames(allNeonDBs), "postgres")
	require.True(t, slices.ContainsFunc(newNeonDBs, func(d *store.DatabaseMessage) bool { return d.DatabaseName == dbName }))
	require.False(t, slices.ContainsFunc(newNeonDBs, func(d *store.DatabaseMessage) bool { return d.DatabaseName == "postgres" }))

	storedNeonDBs, err := stores.ListDatabases(ctx, &store.FindDatabaseMessage{
		InstanceID:  &neonInstance.ResourceID,
		ShowDeleted: true,
	})
	require.NoError(t, err)
	require.True(t, slices.ContainsFunc(storedNeonDBs, func(d *store.DatabaseMessage) bool { return d.DatabaseName == dbName && !d.Deleted }))
	require.False(t, slices.ContainsFunc(storedNeonDBs, func(d *store.DatabaseMessage) bool { return d.DatabaseName == "postgres" }))

	allowlistMeta := proto.CloneOf(neonInstance.Metadata)
	allowlistMeta.SyncDatabases = &storepb.SyncDatabases{Databases: []string{"postgres", dbName}}
	neonInstance, err = stores.UpdateInstance(ctx, &store.UpdateInstanceMessage{
		ResourceID: &neonInstance.ResourceID,
		Workspace:  neonInstance.Workspace,
		Metadata:   allowlistMeta,
	})
	require.NoError(t, err)

	_, _, _, err = syncer.SyncInstance(ctx, neonInstance)
	require.NoError(t, err)
	storedNeonAllowlistDBs, err := stores.ListDatabases(ctx, &store.FindDatabaseMessage{
		InstanceID:  &neonInstance.ResourceID,
		ShowDeleted: true,
	})
	require.NoError(t, err)
	require.False(t, slices.ContainsFunc(storedNeonAllowlistDBs, func(d *store.DatabaseMessage) bool { return d.DatabaseName == "postgres" }))

	pgInstance, err := stores.CreateInstance(ctx, &store.InstanceMessage{
		ResourceID: "instance-pg",
		Workspace:  "default",
		ProjectID:  &projectID,
		Metadata: &storepb.Instance{
			Engine:      storepb.Engine_POSTGRES,
			Vendor:      storepb.Vendor_VENDOR_UNSPECIFIED,
			DataSources: []*storepb.DataSource{adminDataSource()},
		},
	})
	require.NoError(t, err)

	pgInstance, _, _, err = syncer.SyncInstance(ctx, pgInstance)
	require.NoError(t, err)

	storedPgDBs, err := stores.ListDatabases(ctx, &store.FindDatabaseMessage{
		InstanceID:  &pgInstance.ResourceID,
		ShowDeleted: true,
	})
	require.NoError(t, err)
	require.True(t, slices.ContainsFunc(storedPgDBs, func(d *store.DatabaseMessage) bool { return d.DatabaseName == "postgres" && !d.Deleted }))
	require.True(t, slices.ContainsFunc(storedPgDBs, func(d *store.DatabaseMessage) bool { return d.DatabaseName == dbName && !d.Deleted }))

	updatedMeta := proto.CloneOf(pgInstance.Metadata)
	updatedMeta.Vendor = storepb.Vendor_NEON
	pgInstance, err = stores.UpdateInstance(ctx, &store.UpdateInstanceMessage{
		ResourceID: &pgInstance.ResourceID,
		Workspace:  pgInstance.Workspace,
		Metadata:   updatedMeta,
	})
	require.NoError(t, err)

	pgInstance, _, _, err = syncer.SyncInstance(ctx, pgInstance)
	require.NoError(t, err)

	storedAfterNeon, err := stores.ListDatabases(ctx, &store.FindDatabaseMessage{
		InstanceID:  &pgInstance.ResourceID,
		ShowDeleted: true,
	})
	require.NoError(t, err)
	require.True(t, slices.ContainsFunc(storedAfterNeon, func(d *store.DatabaseMessage) bool { return d.DatabaseName == "postgres" && d.Deleted }))
	require.True(t, slices.ContainsFunc(storedAfterNeon, func(d *store.DatabaseMessage) bool { return d.DatabaseName == dbName && !d.Deleted }))

	restoredMeta := proto.CloneOf(pgInstance.Metadata)
	restoredMeta.Vendor = storepb.Vendor_VENDOR_UNSPECIFIED
	pgInstance, err = stores.UpdateInstance(ctx, &store.UpdateInstanceMessage{
		ResourceID: &pgInstance.ResourceID,
		Workspace:  pgInstance.Workspace,
		Metadata:   restoredMeta,
	})
	require.NoError(t, err)

	_, _, _, err = syncer.SyncInstance(ctx, pgInstance)
	require.NoError(t, err)

	storedAfterRestore, err := stores.ListDatabases(ctx, &store.FindDatabaseMessage{
		InstanceID:  &pgInstance.ResourceID,
		ShowDeleted: true,
	})
	require.NoError(t, err)
	require.True(t, slices.ContainsFunc(storedAfterRestore, func(d *store.DatabaseMessage) bool { return d.DatabaseName == "postgres" && !d.Deleted }))
	require.True(t, slices.ContainsFunc(storedAfterRestore, func(d *store.DatabaseMessage) bool { return d.DatabaseName == dbName && !d.Deleted }))
}

func TestWithoutPriorBackupSchema(t *testing.T) {
	backupSchema := engines.BackupDatabaseName(storepb.Engine_POSTGRES)
	input := &metadatapb.DatabaseSchemaMetadata{
		Name:    "appdb",
		Schemas: []*metadatapb.SchemaMetadata{{Name: "public"}, {Name: backupSchema}},
	}
	got := withoutPriorBackupSchema(storepb.Engine_POSTGRES, input)
	require.Len(t, got.Schemas, 1)
	require.Equal(t, "public", got.Schemas[0].Name)
	require.Len(t, input.Schemas, 2, "the synced metadata keeps the backup schema")

	require.Same(t, input, withoutPriorBackupSchema(storepb.Engine_MYSQL, input))
	require.Nil(t, withoutPriorBackupSchema(storepb.Engine_POSTGRES, nil))
}
