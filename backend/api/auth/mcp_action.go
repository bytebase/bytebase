package auth

import storepb "github.com/bytebase/bytebase/backend/generated-go/store"

// MCPAction is what a confirmation covers: one name for every request of a
// capability row that asks the user first. The names are part of the API and
// never change once released.
type MCPAction string

const (
	MCPActionRunDMLDDL               MCPAction = "run_dml_ddl"
	MCPActionRollOutChanges          MCPAction = "roll_out_changes"
	MCPActionDecideIssues            MCPAction = "decide_issues"
	MCPActionRequestAccess           MCPAction = "request_access"
	MCPActionManageDataAccess        MCPAction = "manage_data_access"
	MCPActionManageInstances         MCPAction = "manage_instances"
	MCPActionManageDatabases         MCPAction = "manage_databases"
	MCPActionManageProjects          MCPAction = "manage_projects"
	MCPActionManageServiceAccounts   MCPAction = "manage_service_accounts"
	MCPActionManageWorkspaceSettings MCPAction = "manage_workspace_settings"
	MCPActionManageConnectedServices MCPAction = "manage_connected_services"
	MCPActionManageUsers             MCPAction = "manage_users"
	MCPActionManageCustomRoles       MCPAction = "manage_custom_roles"
	MCPActionManageSignIn            MCPAction = "manage_sign_in"
	MCPActionManageChangePolicies    MCPAction = "manage_change_policies"
	MCPActionManageDataPolicies      MCPAction = "manage_data_policies"
)

// mcpActions are in the order an admin reads them, each with the row it belongs
// to, whose name it shares.
var mcpActions = []struct {
	action MCPAction
	row    MCPRow
}{
	{MCPActionRunDMLDDL, storepb.MCPSetting_Customized_RUN_DML_DDL},
	{MCPActionRollOutChanges, storepb.MCPSetting_Customized_ROLL_OUT_CHANGES},
	{MCPActionDecideIssues, storepb.MCPSetting_Customized_DECIDE_ISSUES},
	{MCPActionRequestAccess, storepb.MCPSetting_Customized_REQUEST_ACCESS},
	{MCPActionManageDataAccess, storepb.MCPSetting_Customized_MANAGE_DATA_ACCESS},
	{MCPActionManageInstances, storepb.MCPSetting_Customized_MANAGE_INSTANCES},
	{MCPActionManageDatabases, storepb.MCPSetting_Customized_MANAGE_DATABASES},
	{MCPActionManageProjects, storepb.MCPSetting_Customized_MANAGE_PROJECTS},
	{MCPActionManageServiceAccounts, storepb.MCPSetting_Customized_MANAGE_SERVICE_ACCOUNTS},
	{MCPActionManageWorkspaceSettings, storepb.MCPSetting_Customized_MANAGE_WORKSPACE_SETTINGS},
	{MCPActionManageConnectedServices, storepb.MCPSetting_Customized_MANAGE_CONNECTED_SERVICES},
	{MCPActionManageUsers, storepb.MCPSetting_Customized_MANAGE_USERS},
	{MCPActionManageCustomRoles, storepb.MCPSetting_Customized_MANAGE_CUSTOM_ROLES},
	{MCPActionManageSignIn, storepb.MCPSetting_Customized_MANAGE_SIGN_IN},
	{MCPActionManageChangePolicies, storepb.MCPSetting_Customized_MANAGE_CHANGE_POLICIES},
	{MCPActionManageDataPolicies, storepb.MCPSetting_Customized_MANAGE_DATA_POLICIES},
}

// MCPActions returns every action, in the order an admin reads them.
func MCPActions() []MCPAction {
	actions := make([]MCPAction, 0, len(mcpActions))
	for _, entry := range mcpActions {
		actions = append(actions, entry.action)
	}
	return actions
}

// Row is the capability row that allows the action, or ROW_UNSPECIFIED, which no
// policy allows, when it is not an action.
func (a MCPAction) Row() MCPRow {
	for _, entry := range mcpActions {
		if entry.action == a {
			return entry.row
		}
	}
	return storepb.MCPSetting_Customized_ROW_UNSPECIFIED
}

// Label is the action's name as an admin reads it, or its raw name when it is
// not an action.
func (a MCPAction) Label() string {
	if row := a.Row(); row != storepb.MCPSetting_Customized_ROW_UNSPECIFIED {
		return MCPRowLabel(row)
	}
	return string(a)
}
