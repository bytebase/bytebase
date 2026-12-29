package v1

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"
	"github.com/pkg/errors"

	omnianalysis "github.com/bytebase/omni/analysis"
	pganalysis "github.com/bytebase/omni/pg/analysis"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/component/query"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

// refuseStatementOutsideMCPProjects holds a Query or Export statement from an
// MCP session to the projects it may reach (R5). The interceptor has
// already held the request database to them; this checks every other database
// the statement's analysis places it in. Where the analysis cannot place a
// statement, the statement is refused on an instance that holds a database of
// a project not allowed.
func (s *SQLService) refuseStatementOutsideMCPProjects(ctx context.Context, instance *store.InstanceMessage, database *store.DatabaseMessage, accesses []query.StatementAccess) error {
	authCtx, ok := common.GetAuthContextFromContext(ctx)
	if !ok || authCtx.DelegatedGrant == nil {
		return nil
	}
	limit, err := mcpProjectLimitFromContext(ctx)
	if err != nil || limit == nil {
		return err
	}

	// An engine whose statements are not analyzed returns no accesses.
	unplaced := len(accesses) == 0
	tracked := map[string]*store.DatabaseMessage{}
	if database != nil {
		tracked[database.DatabaseName] = database
	}
	place := func(name string) error {
		database, seen := tracked[name]
		if !seen {
			// An object the analysis names no database for is not placed.
			if name != "" {
				if database, err = s.findDatabaseAsTyped(ctx, instance, name); err != nil {
					return err
				}
			}
			tracked[name] = database
		}
		if database == nil {
			unplaced = true
			return nil
		}
		if !limit.allows(database.ProjectID) {
			return permissionDeniedError(ctx, errors.Errorf(
				"This statement reads a database in a project %s. %s", limit.cause.KeptOut(), limit.cause.WayOut()))
		}
		return nil
	}
	engine := instance.Metadata.GetEngine()
	// Objects that may be views whose reads the analysis does not fully report.
	var maybeViews []omnianalysis.ColumnResource
	for _, access := range accesses {
		switch {
		case hidesReads(access):
			unplaced = true
		case access.Type == omnianalysis.SelectInfoSchema:
			if !catalogReadPlaceable(engine, access.Tables) {
				unplaced = true
			}
		case (access.Type == omnianalysis.Select || access.Type == omnianalysis.Explain) && len(access.Tables) == 0:
			// The analysis drops relations it cannot resolve, so reporting no
			// table does not show the statement reads none.
			unplaced = true
		case access.Type == omnianalysis.Explain && explainHidesReads(engine),
			access.Type != omnianalysis.Select && access.Type != omnianalysis.Explain:
			// The analysis does not report everything these read.
			unplaced = true
		default:
		}
		// Empty unless a USE ran.
		if access.Database != "" {
			if err := place(access.Database); err != nil {
				return err
			}
		}
		for table := range query.LinkReads(access.StatementAccess) {
			if table.Instance != "" || table.Server != "" {
				return permissionDeniedError(ctx, errors.Errorf(
					"This statement reads through a database link or linked server, which reaches another server, and %s. %s",
					limit.cause.Limits(), limit.cause.WayOutOfAnyLimit()))
			}
			if objectUnplaceable(engine, table) {
				unplaced = true
			}
			if viewsHideReads(engine) && !systemObject(engine, table) {
				maybeViews = append(maybeViews, table)
			}
			if err := place(table.Database); err != nil {
				return err
			}
		}
	}
	if !unplaced && len(maybeViews) == 0 {
		return nil
	}
	shared, err := s.store.InstancesHoldingDatabaseOutside(ctx, limit.workspace, []string{instance.ResourceID}, limit.projects)
	if err != nil {
		return connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	if !shared[instance.ResourceID] {
		return nil
	}
	if !unplaced {
		if unplaced, err = s.readsAView(ctx, limit.workspace, instance, tracked, maybeViews); err != nil {
			return err
		}
	}
	if unplaced {
		console := ""
		if _, ok := mcpStepName(ctx, auth.MCPStepSyncDatabase); !ok {
			console = " in the Bytebase console"
		}
		newTable := ""
		if database != nil && slices.ContainsFunc(accesses, reportsNoTable) {
			newTable = fmt.Sprintf(" If it reads a new table, sync database %q%s and try again.", database.DatabaseName, console)
		}
		// A sync would let these reads be placed.
		if database != nil && readsTables(accesses) {
			schema, err := s.store.GetDBSchemaSnapshot(ctx, limit.workspace, instance.ResourceID, database.DatabaseName)
			if err != nil {
				return connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
			}
			if schema == nil {
				return permissionDeniedError(ctx, query.UnsyncedDatabaseError(database, console))
			}
			if missesSyncedObject(accesses, database.DatabaseName, schema) {
				return permissionDeniedError(ctx, errors.Errorf(
					"This statement reads a table or column that is not in Bytebase's synced schema of database %q. If it exists, sync the database%s and try again",
					database.DatabaseName, console))
			}
		}
		readSchema := ""
		if tool, ok := mcpStepName(ctx, auth.MCPStepGetSchema); ok {
			readSchema = ", or use " + tool + " to read a schema"
		}
		return permissionDeniedError(ctx, errors.Errorf(
			"Bytebase cannot tell which databases this statement reaches, and this instance also holds databases of a project %s. Read a table with a plain SELECT%s.%s %s",
			limit.cause.KeptOut(), readSchema, newTable, limit.cause.WayOut()))
	}
	return nil
}

// refuseScriptOutsideMCPProjects holds a script to the allowed projects before
// the user is asked to run it. The run checks each statement again, and reports
// why a script cannot be analyzed.
func (s *SQLService) refuseScriptOutsideMCPProjects(ctx context.Context, instance *store.InstanceMessage, database *store.DatabaseMessage, script, schema string) error {
	limit, err := mcpProjectLimitFromContext(ctx)
	if err != nil || limit == nil {
		return err
	}
	accesses, err := s.queryEnv().ScriptAccesses(ctx, instance, database, script, schema)
	if err != nil {
		slog.Debug("failed to analyze a script before asking the user to run it", log.BBError(err))
		return nil
	}
	return s.refuseStatementOutsideMCPProjects(ctx, instance, database, accesses)
}

// hidesReads reports a statement that may read more than its access names: an
// object whose own reads are unknown or, where a span states the access, one
// the span did not resolve.
func hidesReads(access query.StatementAccess) bool {
	if len(access.Unexpanded) > 0 {
		return true
	}
	span := access.Span
	return span != nil && (span.Document != nil ||
		span.LookupFailure() != nil ||
		span.UnresolvedColumnsError != nil ||
		span.FunctionNotSupportedError != nil)
}

// readsTables reports whether every statement is a SELECT that reads a table,
// found or not.
func readsTables(accesses []query.StatementAccess) bool {
	return len(accesses) > 0 && !slices.ContainsFunc(accesses, func(access query.StatementAccess) bool {
		return access.Type != omnianalysis.Select || reportsNoTable(access)
	})
}

// reportsNoTable reports a SELECT the analysis found no table in. It may read
// one: PostgreSQL's analysis drops a table that is not in the synced schema.
func reportsNoTable(access query.StatementAccess) bool {
	return access.Type == omnianalysis.Select && len(access.Tables) == 0 && (access.Span == nil || access.Span.LookupFailure() == nil)
}

// missesSyncedObject reports whether the analysis did not find an object of
// the database in schema, its synced one.
func missesSyncedObject(accesses []query.StatementAccess, database string, schema *store.DatabaseMetadata) bool {
	return slices.ContainsFunc(accesses, func(access query.StatementAccess) bool {
		if access.Span != nil {
			missing := access.Span.NotFoundError
			return missing != nil && missing.Server == nil && missing.DatabaseLink == nil &&
				(missing.Database == nil || *missing.Database == "" || *missing.Database == database)
		}
		for object := range access.Unexpanded {
			if object.Server != "" || object.Database != database {
				continue
			}
			// A view the schema has is unexpanded for its definition.
			if objects := schema.Schema(object.Schema); objects.View(object.Table) == nil && objects.Function(object.Table) == nil {
				return true
			}
		}
		return false
	})
}

// catalogReadPlaceable reports whether a catalog read can be placed like a
// table read (D4): only a PostgreSQL or SQL Server connection reads just its
// own database's catalog, and a read of no object (SHOW, a DBCC report) is not
// placed.
func catalogReadPlaceable(engine storepb.Engine, objects omnianalysis.ColumnSet) bool {
	if len(objects) == 0 {
		return false
	}
	for object := range objects {
		if !catalogObjectPlaceable(engine, object) {
			return false
		}
	}
	return true
}

// objectUnplaceable reports an object of any span that cannot be placed: a
// system object outside the catalog, or a server-wide view an extension
// installs in an ordinary schema.
func objectUnplaceable(engine storepb.Engine, object omnianalysis.ColumnResource) bool {
	if engine == storepb.Engine_POSTGRES && pgServerWideStatistics(object) {
		return true
	}
	return systemObject(engine, object) && !catalogObjectPlaceable(engine, object)
}

// readsAView reports whether an object is a view or materialized view in its
// database's synced schema, or is in a database never synced.
func (s *SQLService) readsAView(ctx context.Context, workspace string, instance *store.InstanceMessage, tracked map[string]*store.DatabaseMessage, objects []omnianalysis.ColumnResource) (bool, error) {
	for _, object := range objects {
		database := tracked[object.Database]
		if database == nil {
			// An object outside a tracked database was already judged unplaced.
			continue
		}
		schema, err := s.store.GetDBSchemaSnapshot(ctx, workspace, instance.ResourceID, database.DatabaseName)
		if err != nil {
			return false, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
		}
		if schema == nil {
			return true, nil
		}
		schemas := []string{object.Schema}
		if object.Schema == "" {
			schemas = schemas[:0]
			for _, candidate := range schema.GetProto().GetSchemas() {
				schemas = append(schemas, candidate.GetName())
			}
		}
		for _, name := range schemas {
			lookup := schema.Schema(name)
			if lookup != nil && (lookup.View(object.Table) != nil || lookup.MaterializedView(object.Table) != nil) {
				return true, nil
			}
		}
	}
	return false, nil
}

// viewsHideReads reports an engine whose analysis does not report everything a
// view reads. SQL Server's and Oracle's report the user tables and silently
// drop system objects, which on Oracle include the schemas HR and SCOTT, and
// Oracle's reports nothing behind a materialized view.
func viewsHideReads(engine storepb.Engine) bool {
	switch engine {
	case storepb.Engine_MYSQL, storepb.Engine_MARIADB, storepb.Engine_OCEANBASE, storepb.Engine_TIDB,
		storepb.Engine_BIGQUERY, storepb.Engine_SPANNER, storepb.Engine_CASSANDRA:
		return false
	default:
		return true
	}
}

// explainHidesReads reports an engine whose analysis of a plain EXPLAIN does
// not report everything the plan reads: the tables behind its views or, on
// TiDB, the system tables.
func explainHidesReads(engine storepb.Engine) bool {
	switch engine {
	case storepb.Engine_MYSQL, storepb.Engine_MARIADB, storepb.Engine_OCEANBASE, storepb.Engine_TIDB, storepb.Engine_ORACLE:
		return true
	default:
		return false
	}
}

// systemObject mirrors the analysis's own test for a system object.
func systemObject(engine storepb.Engine, object omnianalysis.ColumnResource) bool {
	switch engine {
	case storepb.Engine_POSTGRES:
		return pganalysis.IsSystemSchema(object.Schema) ||
			object.Schema == "" && (pganalysis.IsSystemTable(object.Table) || pganalysis.IsSystemView(object.Table))
	case storepb.Engine_MSSQL:
		return mssqlSystemDatabases[strings.ToLower(object.Database)] || mssqlSystemSchemas[strings.ToLower(object.Schema)]
	case storepb.Engine_BIGQUERY, storepb.Engine_SPANNER:
		schema := strings.ToLower(object.Schema)
		return schema == "information_schema" || schema == "spanner_sys"
	default:
		return false
	}
}

// catalogObjectPlaceable reports whether a system object is a catalog object
// that describes only its own database. The analysis also counts extension
// schemas and SQL Server's role schemas as system; those hold ordinary tables
// and views, so they are not placed.
func catalogObjectPlaceable(engine storepb.Engine, object omnianalysis.ColumnResource) bool {
	schema := strings.ToLower(object.Schema)
	switch engine {
	case storepb.Engine_POSTGRES:
		if schema == "information_schema" && pgInformationSchemaRoleViews[strings.ToLower(object.Table)] {
			return false
		}
		return (schema == "" || schema == "pg_catalog" || schema == "information_schema") && !pgServerWideObject(object)
	case storepb.Engine_MSSQL:
		return !mssqlSystemDatabases[strings.ToLower(object.Database)] &&
			(schema == "" || schema == "sys" || schema == "information_schema") && !mssqlServerWideObject(object)
	default:
		return false
	}
}

var (
	// pgServerWideCatalogs are the shared catalogs, the views over them, and the
	// views of the whole server's locks, transactions, replication and files.
	pgServerWideCatalogs = map[string]bool{
		"pg_authid": true, "pg_auth_members": true, "pg_database": true, "pg_db_role_setting": true,
		"pg_tablespace": true, "pg_shdepend": true, "pg_shdescription": true, "pg_shseclabel": true,
		"pg_seclabels": true, "pg_replication_origin": true, "pg_replication_origin_status": true,
		"pg_subscription": true, "pg_parameter_acl": true, "pg_roles": true, "pg_user": true,
		"pg_shadow": true, "pg_group": true, "pg_locks": true, "pg_prepared_xacts": true,
		"pg_replication_slots": true, "pg_hba_file_rules": true, "pg_ident_file_mappings": true,
		"pg_file_settings": true,
	}
	// pgPerDatabaseStatistics are the statistics views of one database's tables,
	// indexes, sequences and functions; every other pg_stat view is server-wide.
	pgPerDatabaseStatistics = regexp.MustCompile(`^pg_stat(io)?_(xact_)?(all|user|sys)_(tables|indexes|sequences|functions)$`)

	mssqlSystemDatabases = map[string]bool{
		"master": true, "msdb": true, "model": true, "tempdb": true, "mssqlsystemresource": true, "distribution": true,
	}
	pgInformationSchemaRoleViews = map[string]bool{
		"enabled_roles": true, "applicable_roles": true, "administrable_role_authorizations": true,
	}
	mssqlSystemSchemas = map[string]bool{
		"sys": true, "information_schema": true, "db_owner": true, "db_accessadmin": true, "db_securityadmin": true,
		"db_ddladmin": true, "db_backupoperator": true, "db_datareader": true, "db_datawriter": true,
		"db_denydatareader": true, "db_denydatawriter": true,
	}
	// mssqlServerWideViews are the sys views that list every database, or the
	// server's logins, endpoints and traces, outside the prefixes below.
	mssqlServerWideViews = map[string]bool{
		"databases": true, "master_files": true, "database_mirroring": true, "database_mirroring_witnesses": true,
		"database_recovery_status": true, "change_tracking_databases": true, "servers": true, "linked_logins": true,
		"remote_logins": true, "configurations": true, "sql_logins": true, "credentials": true, "endpoints": true,
		"tcp_endpoints": true, "traces": true, "trace_events": true, "backup_devices": true, "login_token": true,
		"database_connection_stats": true, "event_log": true, "resource_stats": true,
	}
	mssqlServerWidePrefixes = []string{"dm_", "server_", "sys", "availability_", "fn_"}
)

func pgServerWideObject(object omnianalysis.ColumnResource) bool {
	return pgServerWideCatalogs[strings.ToLower(object.Table)] || pgServerWideStatistics(object)
}

// pgServerWideStatistics reports a view of the whole server's statistics. An
// extension installs these in any schema (public.pg_stat_statements).
func pgServerWideStatistics(object omnianalysis.ColumnResource) bool {
	name := strings.ToLower(object.Table)
	if name == "pg_buffercache" {
		return true
	}
	if strings.HasPrefix(name, "pg_stat_") || strings.HasPrefix(name, "pg_statio_") {
		return !pgPerDatabaseStatistics.MatchString(name)
	}
	return false
}

func mssqlServerWideObject(object omnianalysis.ColumnResource) bool {
	if strings.ToLower(object.Schema) == "information_schema" {
		return false
	}
	name := strings.ToLower(object.Table)
	if mssqlServerWideViews[name] {
		return true
	}
	for _, prefix := range mssqlServerWidePrefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}
