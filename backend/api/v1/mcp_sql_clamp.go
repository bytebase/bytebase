package v1

import (
	"context"
	"fmt"

	"connectrpc.com/connect/v2"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser"
	"github.com/bytebase/bytebase/backend/store"
)

// SQLService/Query is classified READ, but on the engines.QueryNewACL
// engines it authorizes DML and DDL per statement against the caller's own
// RBAC — so its class depends on its argument, and a read-only session held by
// someone who may write would write. The clamp is the point that reads the
// argument.
//
// Ceiling: classifier-enforced, not proven. A structurally-reading statement
// can still have an effect, and a classifier can be wrong about a grammar it
// does not fully model; closing that is the conformance lane's work.

// mcpReadOnlyClampApplies reports whether this request must be held to
// read-only statements.
//
// Keyed on the grant's presence, never a field value: a legacy or
// scope-omitting session leaves every field empty, so no value marks MCP
// origin. An MCP request with no stamped ceiling means the gate never ran, and
// an unresolved ceiling is not one that allows writes.
func mcpReadOnlyClampApplies(ctx context.Context) (bool, error) {
	authCtx, ok := common.GetAuthContextFromContext(ctx)
	if !ok || authCtx.DelegatedGrant == nil {
		return false, nil
	}
	settings, ok := mcpSettingsFromContext(ctx)
	if !ok {
		return false, errMCPSettingsMissing()
	}
	return !auth.MCPRowAllowed(settings, mcpGrantScope(ctx), mcpRowRunStatements), nil
}

// refuseNonReadOnlyStatement refuses a request nonReadReason does not show to be
// a read. The ceiling serves only engines with a read-only validator: span
// classification decides access grants and MCP confirmations, but does not
// carry the read-only ceiling.
func refuseNonReadOnlyStatement(ctx context.Context, engine storepb.Engine, statement string) error {
	if !parser.HasQueryValidator(engine) {
		return refuseClampedStatement(ctx, fmt.Sprintf("Bytebase has no read-only classifier for %v, so no statement on this engine can be shown to be a read", engine))
	}
	if reason := nonReadReason(ctx, engine, statement); reason != "" {
		return refuseClampedStatement(ctx, reason)
	}
	return nil
}

// nonReadReason says why the request is not shown to be a read, or returns ""
// when every statement the driver would run is a read that returns data.
//
// A statement that returns no data fails as well as one that is not a
// read. Every unit of a request runs on one connection, and Postgres applies a
// changed default_transaction_read_only to the next transaction, so
// "SET default_transaction_read_only = off" followed by a classifier-admitted
// read disarms the depth layer and writes (verified, PG 17). The same bool
// carries the other rebinding statements — Trino USE and SET ROLE — which
// repoint the connection so a later read resolves somewhere the caller never
// named. Redis SELECT rebinds the same way but its classifier refuses it as
// not a read, so it never reaches this tier.
//
// Not closed: a structurally-reading statement can still call a function that
// rewrites the same setting (set_config, BOT-88).
func nonReadReason(ctx context.Context, engine storepb.Engine, statement string) string {
	units := mcpClampUnits(engine, statement)
	for i, unit := range units {
		verdict, returnsData, err := classifyRead(ctx, engine, unit)
		if err != nil {
			return fmt.Sprintf("%s could not be parsed, so it cannot be shown to be a read: %v", describeClampUnit(i, len(units)), err)
		}
		switch verdict {
		case verdictRead:
		case verdictWrite:
			return fmt.Sprintf("%s is not a read", describeClampUnit(i, len(units)))
		default:
			return fmt.Sprintf("Bytebase cannot classify %s, so it cannot be shown to be a read", describeClampUnit(i, len(units)))
		}
		if !returnsData {
			return fmt.Sprintf(
				"%s returns no data, so it either rewrites the session it runs on, which can switch off the read-only session the rest of the request depends on, or runs the query to measure it. A read-only ceiling serves statements that only read",
				describeClampUnit(i, len(units)))
		}
	}
	return ""
}

// mcpClampUnits splits a request the way query.Env.Run does, including
// its whole-request fallback for an engine with no splitter (Redis) or a failed
// split, so the clamp classifies the text that would execute.
//
// A splitter can also succeed and still return the request whole: ClickHouse
// and Hive break on newlines rather than terminators (BOT-86). Their validator
// refuses a unit carrying a terminator it did not end with, which is what keeps
// that from being read on its leading statement.
//
// MSSQL differs in the safe direction: split for analysis, sent to the driver
// whole to keep variable scope, so the clamp is stricter than the executor.
func mcpClampUnits(engine storepb.Engine, statement string) []string {
	var units []string
	for _, s := range splitStatements(engine, statement) {
		units = append(units, s.Text)
	}
	if len(units) == 0 {
		return []string{statement}
	}
	return units
}

// describeClampUnit names the offending statement the way a denial should read
// for a request holding one statement and for a batch alike.
func describeClampUnit(index, total int) string {
	if total <= 1 {
		return "the statement"
	}
	return fmt.Sprintf("statement %d of %d", index+1, total)
}

// refuseClampedStatement wraps a reason in the denial the gate set the shape
// for: what refused, why, and the two ways out. It names the connection's Read
// only grant only when the workspace itself would have allowed the write.
func refuseClampedStatement(ctx context.Context, reason string) error {
	settings, _ := mcpSettingsFromContext(ctx)
	if auth.MCPRowAllowed(settings, "", mcpRowRunStatements) {
		return connect.Errorf(connect.CodePermissionDenied,
			"this MCP connection was approved as Read only, so it may only run statements Bytebase can show are reads: %s. "+
				"%s, or run this statement signed in to the Bytebase console instead", reason, auth.MCPGrantReadOnlyWayOut)
	}
	if store.MCPMode(settings) == storepb.MCPSetting_CUSTOMIZED {
		return connect.Errorf(connect.CodePermissionDenied,
			"this workspace's MCP access policy does not allow %q, so an MCP session may only run statements Bytebase can show are reads: %s. "+
				"Ask a workspace admin to turn it on under %s, "+
				"or run this statement signed in to the Bytebase console instead", auth.MCPRowLabel(mcpRowRunStatements), reason, auth.MCPCeilingLocation)
	}
	return connect.Errorf(connect.CodePermissionDenied,
		"this workspace's MCP capability ceiling is READ_ONLY, so an MCP session may only run statements Bytebase can show are reads: %s. "+
			"Ask a workspace admin to raise the MCP ceiling under %s, "+
			"or run this statement signed in to the Bytebase console instead", reason, auth.MCPCeilingLocation)
}
