// Package db provides the interfaces and libraries for database driver plugins.
package db

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"log/slog"
	"time"

	odriver "github.com/bytebase/omni/driver"
	metadatapb "github.com/bytebase/omni/metadata"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/bytebase/bytebase/backend/common/log"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// InstanceMetadata is the metadata for an instance.
type InstanceMetadata struct {
	Version string
	// Simplified database metadata.
	Databases []*metadatapb.DatabaseSchemaMetadata
	Metadata  *storepb.Instance
}

// ConnectionConfig is the configuration for connections.
type ConnectionConfig struct {
	DataSource        *storepb.DataSource
	ConnectionContext ConnectionContext
	Password          string
}

// ConnectionContext is the context for connection.
// It's not used for establishing the db connection, but is useful for logging.
type ConnectionContext struct {
	InstanceID    string
	EngineVersion string
	Vendor        storepb.Vendor
	// TenantMode indicates whether to use database owner role for PostgreSQL tenant mode.
	TenantMode   bool
	DatabaseName string
	// It's only set for Redshift datashare database.
	DataShare bool
	// ReadOnly asks the driver to open a read-only database session. Three
	// honor it, all by setting default_transaction_read_only on the connection
	// they open: postgres, cockroachdb, and redshift outside a datashare
	// database. Every other driver ignores it.
	ReadOnly bool
	// TaskRun is the task run the connection executes, or nil. It names the session.
	TaskRun *TaskRun
}

// QueryContext is the context to query.
type QueryContext struct {
	// Schema is the specific schema for the query.
	// Mainly used for the search path of PostgreSQL.
	Schema string
	// Container is the container the query reads, on an engine whose queries
	// name one. A driver takes it as the query's schema.
	Container string
	// Limit is the maximum row count returned. No limit enforced if limit <= 0
	Limit   int
	Explain bool
	Option  *v1pb.QueryOption
	// SkipMasking skips data masking when the query is authorized by an access grant with unmask=true.
	SkipMasking bool
	// MaskingEnabled means the results will be masked. Masking finds the columns to mask
	// from the statement, so a driver must withhold rows the statement does not trace
	// to columns, such as those a procedure call returns.
	MaskingEnabled bool
	// DataSourceType records which data source runs the query; the Oracle private-link guard
	// exempts the admin one, whose ALL_DB_LINKS the sync recorded.
	DataSourceType storepb.DataSourceType
	// The maximum number of bytes for sql results in response body.
	MaximumSQLResultSize int64
	Timeout              *durationpb.Duration
}

// Driver is the interface for database driver.
type Driver interface {
	// Remember to call Close to avoid connection leak
	Close(ctx context.Context) error
	Ping(ctx context.Context) error
	// Execute will execute the statement.
	Execute(ctx context.Context, statement string, opts ExecuteOptions) (int64, error)
	// Used for execute readonly SELECT statement
	QueryConn(ctx context.Context, statement string, queryContext QueryContext) ([]*v1pb.QueryResult, error)
	// QueryStream streams read-only query results in batches without materializing all rows.
	QueryStream(ctx context.Context, statement string, queryContext QueryContext, stream odriver.ResultStream) error

	// Sync schema
	// SyncInstance syncs the instance metadata.
	SyncInstance(ctx context.Context) (*InstanceMetadata, error)
	// SyncDBSchema syncs a single database schema.
	SyncDBSchema(ctx context.Context) (*metadatapb.DatabaseSchemaMetadata, error)

	// Dump dumps the schema of database.
	Dump(ctx context.Context, out io.Writer, dbMetadata *metadatapb.DatabaseSchemaMetadata) error
}

// TaskRun identifies a task run. Its UID is unique only in its project.
type TaskRun struct {
	ProjectID string
	UID       int64
}

// ApplicationName is the application name the task run's session carries, which
// its activity is looked up by. It holds a hash of the project, since PostgreSQL
// keeps only 63 bytes.
func (r TaskRun) ApplicationName() string {
	project := sha256.Sum256([]byte(r.ProjectID))
	return fmt.Sprintf("bytebase-taskrun-%d-%x", r.UID, project[:8])
}

// ExecuteOptions is the options for execute.
type ExecuteOptions struct {
	CreateDatabase   bool
	CreateTaskRunLog func(time.Time, *storepb.TaskRunLog) error
	// If true, log the statement of the command.
	// else only log the command index.
	LogCommandStatement bool

	// The maximum number of retries for lock timeout statements.
	MaximumRetries int
}

func (o *ExecuteOptions) log(action string, entry *storepb.TaskRunLog) {
	o.logAt(time.Now(), action, entry)
}

func (o *ExecuteOptions) logAt(t time.Time, action string, entry *storepb.TaskRunLog) {
	if o == nil || o.CreateTaskRunLog == nil {
		return
	}
	if err := o.CreateTaskRunLog(t, entry); err != nil {
		slog.Warn("failed to log "+action, log.BBError(err))
	}
}

func (o *ExecuteOptions) LogComputeDiffStart() {
	o.log("compute diff start", &storepb.TaskRunLog{
		Type:             storepb.TaskRunLog_COMPUTE_DIFF_START,
		ComputeDiffStart: &storepb.TaskRunLog_ComputeDiffStart{},
	})
}

func (o *ExecuteOptions) LogComputeDiffEnd(e string) {
	o.log("compute diff end", &storepb.TaskRunLog{
		Type:           storepb.TaskRunLog_COMPUTE_DIFF_END,
		ComputeDiffEnd: &storepb.TaskRunLog_ComputeDiffEnd{Error: e},
	})
}

func (o *ExecuteOptions) LogDatabaseSyncStart() {
	o.log("database sync start", &storepb.TaskRunLog{
		Type:              storepb.TaskRunLog_DATABASE_SYNC_START,
		DatabaseSyncStart: &storepb.TaskRunLog_DatabaseSyncStart{},
	})
}

func (o *ExecuteOptions) LogDatabaseSyncEnd(e string) {
	o.log("database sync end", &storepb.TaskRunLog{
		Type:            storepb.TaskRunLog_DATABASE_SYNC_END,
		DatabaseSyncEnd: &storepb.TaskRunLog_DatabaseSyncEnd{Error: e},
	})
}

// LogCommandExecute logs the execution of a command that started at t.
// groupedStatements is how many statements it stands for, or 0 when it is not a group.
func (o *ExecuteOptions) LogCommandExecute(t time.Time, commandRange *storepb.Range, commandText string, groupedStatements int32) {
	ce := &storepb.TaskRunLog_CommandExecute{GroupedStatements: groupedStatements}
	if o != nil && o.LogCommandStatement {
		ce.Statement = commandText
	} else {
		ce.Range = commandRange
	}
	o.logAt(t, "command execute", &storepb.TaskRunLog{
		Type:           storepb.TaskRunLog_COMMAND_EXECUTE,
		CommandExecute: ce,
	})
}

// LogCommandResponse logs the response to a command that ended at t.
func (o *ExecuteOptions) LogCommandResponse(t time.Time, affectedRows int64, allAffectedRows []int64, rerr string) {
	o.logAt(t, "command response", &storepb.TaskRunLog{
		Type: storepb.TaskRunLog_COMMAND_RESPONSE,
		CommandResponse: &storepb.TaskRunLog_CommandResponse{
			AffectedRows:    affectedRows,
			AllAffectedRows: allAffectedRows,
			Error:           rerr,
		},
	})
}

func (o *ExecuteOptions) LogGhostMigrationStart() {
	o.log("gh-ost migration start", &storepb.TaskRunLog{
		Type:                storepb.TaskRunLog_GHOST_MIGRATION_START,
		GhostMigrationStart: &storepb.TaskRunLog_GhostMigrationStart{},
	})
}

func (o *ExecuteOptions) LogGhostMigrationEnd(rerr string) {
	o.log("gh-ost migration end", &storepb.TaskRunLog{
		Type:              storepb.TaskRunLog_GHOST_MIGRATION_END,
		GhostMigrationEnd: &storepb.TaskRunLog_GhostMigrationEnd{Error: rerr},
	})
}

func (o *ExecuteOptions) LogRetryInfo(t time.Time, err error, retryCount int) {
	if o == nil || o.CreateTaskRunLog == nil {
		return
	}
	o.logAt(t, "retry info", &storepb.TaskRunLog{
		Type: storepb.TaskRunLog_RETRY_INFO,
		RetryInfo: &storepb.TaskRunLog_RetryInfo{
			Error:          err.Error(),
			RetryCount:     int32(retryCount),
			MaximumRetries: int32(o.MaximumRetries),
		},
	})
}

func (o *ExecuteOptions) LogTransactionControl(t time.Time, control storepb.TaskRunLog_TransactionControl_Type, rerr string) {
	o.logAt(t, "command transaction control", &storepb.TaskRunLog{
		Type: storepb.TaskRunLog_TRANSACTION_CONTROL,
		TransactionControl: &storepb.TaskRunLog_TransactionControl{
			Type:  control,
			Error: rerr,
		},
	})
}
