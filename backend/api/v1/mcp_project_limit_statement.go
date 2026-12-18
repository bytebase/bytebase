package v1

import (
	"context"

	"connectrpc.com/connect"
	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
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
		switch {
		case span == nil,
			span.Type != omnianalysis.Select && span.Type != omnianalysis.Explain,
			span.Document != nil,
			span.LookupFailure() != nil,
			span.UnresolvedColumnsError != nil,
			span.FunctionNotSupportedError != nil:
			// A catalog read describes other databases; a write's reads through a
			// view are not reported.
			unplaced = true
			if span == nil {
				continue
			}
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
