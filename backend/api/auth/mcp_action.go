package auth

// MCPAction is what a confirmation covers: one name for every request of a
// capability row that asks the user first. The names are part of the API and
// never change once released.
type MCPAction string

const (
	MCPActionRunDMLDDL               MCPAction = "run_dml_ddl"
	MCPActionRollOutChanges          MCPAction = "roll_out_changes"
	MCPActionDecideChanges           MCPAction = "decide_changes"
	MCPActionDecideAccessRequests    MCPAction = "decide_access_requests"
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

// mcpActionLabels are in the order an admin reads them.
var mcpActionLabels = []struct {
	action MCPAction
	label  string
}{
	{MCPActionRunDMLDDL, "Run DML and DDL statements"},
	{MCPActionRollOutChanges, "Roll out database changes"},
	{MCPActionDecideChanges, "Approve or reject database changes"},
	{MCPActionDecideAccessRequests, "Approve or reject access and role requests"},
	{MCPActionRequestAccess, "Request access grants and project roles"},
	{MCPActionManageDataAccess, "Manage data access"},
	{MCPActionManageInstances, "Manage instances"},
	{MCPActionManageDatabases, "Manage databases and database groups"},
	{MCPActionManageProjects, "Manage projects"},
	{MCPActionManageServiceAccounts, "Manage service accounts and workload identities"},
	{MCPActionManageWorkspaceSettings, "Manage workspace settings"},
	{MCPActionManageConnectedServices, "Manage connected services"},
	{MCPActionManageUsers, "Manage users, groups and role assignments"},
	{MCPActionManageCustomRoles, "Create, edit and delete custom roles"},
	{MCPActionManageSignIn, "Manage sign-in"},
	{MCPActionManageChangePolicies, "Manage policies for database changes"},
	{MCPActionManageDataPolicies, "Manage policies for data access"},
}

// MCPActions returns every action, in the order an admin reads them.
func MCPActions() []MCPAction {
	actions := make([]MCPAction, 0, len(mcpActionLabels))
	for _, entry := range mcpActionLabels {
		actions = append(actions, entry.action)
	}
	return actions
}

// Label is the action's name as an admin reads it, or its raw name when it is
// not an action.
func (a MCPAction) Label() string {
	for _, entry := range mcpActionLabels {
		if entry.action == a {
			return entry.label
		}
	}
	return string(a)
}
