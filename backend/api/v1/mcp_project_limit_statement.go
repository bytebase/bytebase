package v1

import (
	"context"
	"regexp"
	"strings"

	"connectrpc.com/connect"
	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

// refuseStatementOutsideMCPProjects holds a Query or Export statement from an
// MCP session to the projects the workspace allows (R5). The interceptor has
// already held the request database to them; this checks every other database
// the statement's analysis places it in. Where the analysis cannot place a
// statement, the statement is refused on an instance that holds a database of
// a project not allowed.
func (s *SQLService) refuseStatementOutsideMCPProjects(ctx context.Context, instance *store.InstanceMessage, spans []*omnianalysis.ResolvedSpan) error {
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
	place := func(name string) error {
		if name == "" {
			return nil
		}
		database, seen := tracked[name]
		if !seen {
			if database, err = s.findDatabaseAsTyped(ctx, instance, name); err != nil {
				return err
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
			if !catalogReadDescribesItsDatabases(instance.Metadata.GetEngine(), span.SourceColumns) {
				unplaced = true
			}
		case span.Type != omnianalysis.Select && span.Type != omnianalysis.Explain:
			// A write's reads through a view are not reported.
			unplaced = true
		default:
		}
		if err := place(span.Database); err != nil {
			return err
		}
		for _, tables := range []omnianalysis.ColumnSet{span.SourceColumns, span.TablesBehindViews} {
			for table := range tables {
				if table.Instance != "" || table.Server != "" {
					return permissionDeniedError(ctx, errors.Errorf(
						"This statement reads through a database link or linked server, which reaches another server, and this workspace limits MCP to selected projects. A workspace admin chooses the projects MCP may reach under %s",
						auth.MCPCeilingLocation))
				}
				if err := place(table.Database); err != nil {
					return err
				}
			}
		}
	}
	if !unplaced {
		return nil
	}
	shared, err := s.store.InstanceHoldsDatabaseOutside(ctx, limit.workspace, instance.ResourceID, limit.projects)
	if err != nil {
		return connect.NewError(connect.CodeInternal, err)
	}
	if shared {
		return permissionDeniedError(ctx, errors.Errorf(
			"Bytebase cannot tell which databases this statement reaches, and this instance also holds databases of a project this workspace keeps out of MCP. Read a table with a plain SELECT, or use get_schema to read a schema. A workspace admin chooses the projects MCP may reach under %s",
			auth.MCPCeilingLocation))
	}
	return nil
}

// catalogReadDescribesItsDatabases reports whether every catalog object a read
// reads describes only the database it is in, so the read can be placed like a
// table read (D4). Only a PostgreSQL or SQL Server connection reads just its
// own database's catalog; a read of no object (SHOW, a DBCC report) is not
// placed.
func catalogReadDescribesItsDatabases(engine storepb.Engine, objects omnianalysis.ColumnSet) bool {
	if len(objects) == 0 {
		return false
	}
	for object := range objects {
		switch engine {
		case storepb.Engine_POSTGRES:
			if pgServerWideObject(object) {
				return false
			}
		case storepb.Engine_MSSQL:
			if mssqlServerWideObject(object) {
				return false
			}
		default:
			return false
		}
	}
	return true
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
	if schema := strings.ToLower(object.Schema); schema != "" && schema != "pg_catalog" {
		return false
	}
	name := strings.ToLower(object.Table)
	if pgServerWideCatalogs[name] {
		return true
	}
	if strings.HasPrefix(name, "pg_stat_") || strings.HasPrefix(name, "pg_statio_") {
		return !pgPerDatabaseStatistics.MatchString(name)
	}
	return false
}

func mssqlServerWideObject(object omnianalysis.ColumnResource) bool {
	if mssqlSystemDatabases[strings.ToLower(object.Database)] {
		return true
	}
	if schema := strings.ToLower(object.Schema); schema != "" && schema != "sys" {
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
