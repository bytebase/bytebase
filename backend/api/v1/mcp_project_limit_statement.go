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
// MCP session to the projects the workspace allows (R5). The interceptor has
// already held the request database to them; this checks every other database
// the statement's analysis places it in. Where the analysis cannot place a
// statement, the statement is refused on an instance that holds a database of
// a project not allowed.
func (s *SQLService) refuseStatementOutsideMCPProjects(ctx context.Context, instance *store.InstanceMessage, database *store.DatabaseMessage, spans []*omnianalysis.ResolvedSpan) error {
	authCtx, ok := common.GetAuthContextFromContext(ctx)
	if !ok || authCtx.DelegatedGrant == nil {
		return nil
	}
	limit, err := mcpProjectLimitFromContext(ctx)
	if err != nil || limit == nil {
		return err
	}

	// An engine with no span analysis returns no spans.
	unplaced := len(spans) == 0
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
				"This statement reads a database in a project this workspace keeps out of MCP. A workspace admin chooses the projects MCP may reach under %s",
				auth.MCPCeilingLocation))
		}
		return nil
	}
	engine := instance.Metadata.GetEngine()
	// Objects that may be views whose reads the analysis does not fully report.
	var maybeViews []omnianalysis.ColumnResource
	for _, span := range spans {
		if span == nil {
			unplaced = true
			continue
		}
		switch {
		case span.Document != nil,
			span.LookupFailure() != nil,
			span.UnresolvedColumnsError != nil,
			span.FunctionNotSupportedError != nil:
			unplaced = true
		case span.Type == omnianalysis.SelectInfoSchema:
			if !catalogReadPlaceable(engine, span.SourceColumns) {
				unplaced = true
			}
		case (span.Type == omnianalysis.Select || span.Type == omnianalysis.Explain) && len(span.SourceColumns) == 0:
			// The analysis drops relations it cannot resolve, so reporting no
			// table does not show the statement reads none.
			unplaced = true
		case span.Type == omnianalysis.Explain && explainHidesReads(engine),
			span.Type != omnianalysis.Select && span.Type != omnianalysis.Explain:
			// The analysis does not report everything these read.
			unplaced = true
		default:
		}
		// Empty unless a USE ran.
		if span.Database != "" {
			if err := place(span.Database); err != nil {
				return err
			}
		}
		for _, tables := range []omnianalysis.ColumnSet{span.SourceColumns, span.TablesBehindViews} {
			for table := range tables {
				if table.Instance != "" || table.Server != "" {
					return permissionDeniedError(ctx, errors.Errorf(
						"This statement reads through a database link or linked server, which reaches another server, and this workspace limits MCP to selected projects. A workspace admin chooses the projects MCP may reach under %s",
						auth.MCPCeilingLocation))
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
		newTable := ""
		if database != nil && slices.ContainsFunc(spans, reportsNoTable) {
			newTable = fmt.Sprintf(" If it reads a new table, sync database %q and try again.", database.DatabaseName)
		}
		// A sync would let these reads be placed.
		if database != nil && readsTables(spans) {
			schema, err := s.store.GetDBSchemaSnapshot(ctx, limit.workspace, instance.ResourceID, database.DatabaseName)
			if err != nil {
				return connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
			}
			if schema == nil {
				return permissionDeniedError(ctx, query.UnsyncedDatabaseError(database))
			}
			if missesSyncedObject(spans, database.DatabaseName) {
				return permissionDeniedError(ctx, errors.Errorf(
					"This statement reads a table or column that is not in Bytebase's synced schema of database %q. If it exists, sync the database and try again",
					database.DatabaseName))
			}
		}
		return permissionDeniedError(ctx, errors.Errorf(
			"Bytebase cannot tell which databases this statement reaches, and this instance also holds databases of a project this workspace keeps out of MCP. Read a table with a plain SELECT, or use get_schema to read a schema.%s A workspace admin chooses the projects MCP may reach under %s",
			newTable, auth.MCPCeilingLocation))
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
	spans, err := s.queryEnv().ScriptSpans(ctx, instance, database, script, schema)
	if err != nil {
		slog.Debug("failed to analyze a script before asking the user to run it", log.BBError(err))
		return nil
	}
	return s.refuseStatementOutsideMCPProjects(ctx, instance, database, spans)
}

// readsTables reports whether every span is a SELECT that reads a table, found
// or not.
func readsTables(spans []*omnianalysis.ResolvedSpan) bool {
	return len(spans) > 0 && !slices.ContainsFunc(spans, func(span *omnianalysis.ResolvedSpan) bool {
		return span == nil || span.Type != omnianalysis.Select || reportsNoTable(span)
	})
}

// reportsNoTable reports a SELECT the analysis found no table in. It may read
// one: PostgreSQL's analysis drops a table that is not in the synced schema.
func reportsNoTable(span *omnianalysis.ResolvedSpan) bool {
	return span != nil && span.Type == omnianalysis.Select && len(span.SourceColumns) == 0 && span.LookupFailure() == nil
}

// missesSyncedObject reports whether a span did not find an object of the
// database in its synced schema.
func missesSyncedObject(spans []*omnianalysis.ResolvedSpan, database string) bool {
	return slices.ContainsFunc(spans, func(span *omnianalysis.ResolvedSpan) bool {
		missing := span.NotFoundError
		return missing != nil && missing.Server == nil && missing.DatabaseLink == nil &&
			(missing.Database == nil || *missing.Database == "" || *missing.Database == database)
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
