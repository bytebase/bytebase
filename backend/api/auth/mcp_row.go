package auth

import (
	"fmt"
	"slices"
	"strings"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

// MCPRow is one capability row of the MCP access policy. What the admin turns
// on, what the pages show and what the server checks are the same rows.
type MCPRow = storepb.MCPSetting_Customized_Row

// mcpRows holds every row in the order the pages list them. A read row is one
// that Read-only allows, and the label starts the row's title on the pages.
var mcpRows = []struct {
	row   MCPRow
	read  bool
	label string
}{
	{storepb.MCPSetting_Customized_READ_SCHEMAS, true, "Read database schemas"},
	{storepb.MCPSetting_Customized_RUN_READ_ONLY_QUERIES, true, "Run read-only queries"},
	{storepb.MCPSetting_Customized_READ_CHANGES, true, "Read plans, rollouts, issues and access grants"},
	{storepb.MCPSetting_Customized_READ_WORKSPACE, true, "Read workspace basics"},
	{storepb.MCPSetting_Customized_READ_AUDIT_LOG, true, "Read the audit log"},
	{storepb.MCPSetting_Customized_READ_POLICIES, true, "Read users, accounts, roles, policies and settings"},
	{storepb.MCPSetting_Customized_RUN_DML_DDL, false, "Run DML and DDL statements"},
	{storepb.MCPSetting_Customized_EXPORT_QUERY_RESULTS, false, "Export query results"},
	{storepb.MCPSetting_Customized_MANAGE_SAVED_QUERIES, false, "Manage saved queries"},
	{storepb.MCPSetting_Customized_PROPOSE_CHANGES, false, "Propose database changes"},
	{storepb.MCPSetting_Customized_ROLL_OUT_CHANGES, false, "Roll out database changes"},
	{storepb.MCPSetting_Customized_DECIDE_ISSUES, false, "Approve or reject issues"},
	{storepb.MCPSetting_Customized_REQUEST_ACCESS, false, "Request access grants and project roles"},
	{storepb.MCPSetting_Customized_MANAGE_DATA_ACCESS, false, "Manage data access"},
	{storepb.MCPSetting_Customized_MANAGE_INSTANCES, false, "Manage instances"},
	{storepb.MCPSetting_Customized_MANAGE_DATABASES, false, "Manage databases and database groups"},
	{storepb.MCPSetting_Customized_MANAGE_PROJECTS, false, "Manage projects"},
	{storepb.MCPSetting_Customized_MANAGE_SERVICE_ACCOUNTS, false, "Manage service accounts and workload identities"},
	{storepb.MCPSetting_Customized_MANAGE_WORKSPACE_SETTINGS, false, "Manage workspace settings"},
	{storepb.MCPSetting_Customized_MANAGE_CONNECTED_SERVICES, false, "Manage connected services"},
	{storepb.MCPSetting_Customized_MANAGE_USERS, false, "Manage users, groups and role assignments"},
	{storepb.MCPSetting_Customized_MANAGE_CUSTOM_ROLES, false, "Create, edit and delete custom roles"},
	{storepb.MCPSetting_Customized_MANAGE_SIGN_IN, false, "Manage sign-in"},
	{storepb.MCPSetting_Customized_MANAGE_CHANGE_POLICIES, false, "Manage policies for database changes"},
	{storepb.MCPSetting_Customized_MANAGE_DATA_POLICIES, false, "Manage policies for data access"},
}

// MCPRowLabel is the row's name as an admin reads it.
func MCPRowLabel(row MCPRow) string {
	for _, entry := range mcpRows {
		if entry.row == row {
			return entry.label
		}
	}
	return row.String()
}

// MCPAllowedRows returns the rows one MCP connection may use: those the
// workspace's mode allows, narrowed to the read rows when the connection was
// approved as Read only.
func MCPAllowedRows(settings *storepb.MCPSetting, grantScope string) []MCPRow {
	mode, picked, readOnly := store.MCPMode(settings), store.MCPCustomizedRows(settings), MCPGrantIsReadOnly(grantScope)
	var rows []MCPRow
	for _, entry := range mcpRows {
		allowed := false
		switch mode {
		case storepb.MCPSetting_READ_ONLY:
			allowed = entry.read
		case storepb.MCPSetting_READ_WRITE:
			allowed = true
		case storepb.MCPSetting_CUSTOMIZED:
			allowed = slices.Contains(picked, entry.row)
		default:
		}
		if allowed && (entry.read || !readOnly) {
			rows = append(rows, entry.row)
		}
	}
	return rows
}

// MCPRowAllowed reports whether a connection may use row.
func MCPRowAllowed(settings *storepb.MCPSetting, grantScope string, row MCPRow) bool {
	return slices.Contains(MCPAllowedRows(settings, grantScope), row)
}

// RefuseMCPRows returns why a request that uses every one of rows is refused,
// naming the first one that is off, or nil when all are allowed. It blames the
// connection only for a row the workspace allows.
func RefuseMCPRows(settings *storepb.MCPSetting, grantScope, procedure string, rows ...MCPRow) *MCPCeilingRefusal {
	for _, row := range rows {
		if !MCPRowAllowed(settings, "", row) {
			return refuseMCPRowsOff(procedure, row)
		}
	}
	for _, row := range rows {
		if !MCPRowAllowed(settings, grantScope, row) {
			return refuseMCPRowsByGrant(procedure, row)
		}
	}
	return nil
}

// RefuseMCPRowChoice is RefuseMCPRows for a request that any one of rows allows,
// or that uses one the caller cannot tell yet. It is refused only when none is
// allowed.
func RefuseMCPRowChoice(settings *storepb.MCPSetting, grantScope, procedure string, rows ...MCPRow) *MCPCeilingRefusal {
	allowed := func(scope string) []MCPRow {
		return slices.DeleteFunc(slices.Clone(rows), func(row MCPRow) bool { return !MCPRowAllowed(settings, scope, row) })
	}
	if len(allowed(grantScope)) > 0 {
		return nil
	}
	if on := allowed(""); len(on) > 0 {
		return refuseMCPRowsByGrant(procedure, on...)
	}
	return refuseMCPRowsOff(procedure, rows...)
}

func refuseMCPRowsOff(procedure string, rows ...MCPRow) *MCPCeilingRefusal {
	reason := fmt.Sprintf(
		"%s uses %s, which this workspace's MCP access policy does not allow. "+
			"Ask a workspace admin to turn it on under %s, or perform this action signed in to the Bytebase console instead",
		procedure, quoteMCPRows(rows), MCPCeilingLocation)
	// Direct writes may still be on, and an agent would fall back to one.
	if len(rows) == 1 && rows[0] == storepb.MCPSetting_Customized_PROPOSE_CHANGES {
		reason += ". If this was to send a change for review, tell the user that it cannot be sent from here, and do not make the change another way unless the user chooses to"
	}
	return &MCPCeilingRefusal{Reason: reason}
}

func refuseMCPRowsByGrant(procedure string, rows ...MCPRow) *MCPCeilingRefusal {
	return &MCPCeilingRefusal{ByGrant: true, Reason: fmt.Sprintf(
		"%s uses %s and this MCP connection was approved as Read only. "+
			"%s, or perform this action signed in to the Bytebase console instead",
		procedure, quoteMCPRows(rows), MCPGrantReadOnlyWayOut)}
}

func quoteMCPRows(rows []MCPRow) string {
	labels := make([]string, 0, len(rows))
	for _, row := range rows {
		labels = append(labels, fmt.Sprintf("%q", MCPRowLabel(row)))
	}
	return strings.Join(labels, " or ")
}
