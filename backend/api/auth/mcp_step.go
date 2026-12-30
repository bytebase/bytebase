package auth

import (
	"slices"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// MCPStep is a call that a result or a refusal sends an agent to next, with
// every row the call needs to finish. A text gets the call's name only from
// MCPStepName, so it cannot name one the session may not make.
type MCPStep struct {
	name string
	rows []MCPRow
}

// Rows returns every row the call needs.
func (s MCPStep) Rows() []MCPRow { return slices.Clone(s.rows) }

var (
	MCPStepQuery         = newMCPStep("query_database", storepb.MCPSetting_Customized_RUN_READ_ONLY_QUERIES)
	MCPStepWrite         = newMCPStep("query_database", storepb.MCPSetting_Customized_RUN_READ_ONLY_QUERIES, storepb.MCPSetting_Customized_RUN_DML_DDL)
	MCPStepExport        = newMCPStep(`call_api(operationId="SQLService/Export")`, storepb.MCPSetting_Customized_RUN_READ_ONLY_QUERIES, storepb.MCPSetting_Customized_EXPORT_QUERY_RESULTS)
	MCPStepGetSchema     = newMCPStep("get_schema", storepb.MCPSetting_Customized_READ_SCHEMAS)
	MCPStepRequestAccess = newMCPStep("request_access_grant", storepb.MCPSetting_Customized_REQUEST_ACCESS)
	MCPStepDecideIssue   = newMCPStep("decide_issue", storepb.MCPSetting_Customized_DECIDE_ISSUES, storepb.MCPSetting_Customized_READ_CHANGES)
	MCPStepSetJIT        = newMCPStep("set_just_in_time_access", storepb.MCPSetting_Customized_MANAGE_DATA_POLICIES)
	MCPStepListTaskRuns  = newMCPStep("RolloutService/ListTaskRuns", storepb.MCPSetting_Customized_READ_CHANGES)
	MCPStepSyncDatabase  = newMCPStep("DatabaseService/SyncDatabase", storepb.MCPSetting_Customized_MANAGE_DATABASES)
	MCPStepCreateRollout = newMCPStep("administer_workspace with RolloutService/CreateRollout", storepb.MCPSetting_Customized_ROLL_OUT_CHANGES)
	MCPStepCreateIssue   = newMCPStep("IssueService/CreateIssue", storepb.MCPSetting_Customized_PROPOSE_CHANGES)

	MCPStepGrantExemption  = newMCPStep("grant_masking_exemption", storepb.MCPSetting_Customized_MANAGE_DATA_ACCESS, storepb.MCPSetting_Customized_READ_POLICIES)
	MCPStepChangeExemption = newMCPStep("grant_masking_exemption or revoke_masking_exemption", storepb.MCPSetting_Customized_MANAGE_DATA_ACCESS, storepb.MCPSetting_Customized_READ_POLICIES)

	// administer_workspace also needs the row of the operation it is sent, which
	// the gate has checked when it names the tool.
	MCPStepAdminister = newMCPStep("administer_workspace")
	// MCPStepAdministerStored is for an operation whose form compares the request
	// with a stored policy.
	MCPStepAdministerStored = newMCPStep("administer_workspace", storepb.MCPSetting_Customized_READ_POLICIES)
)

func newMCPStep(name string, rows ...MCPRow) MCPStep { return MCPStep{name: name, rows: rows} }

// MCPStepName returns what to call, and whether a connection may use every row
// the call needs. The name is empty when it may not.
func MCPStepName(settings *storepb.MCPSetting, grantScope string, step MCPStep) (string, bool) {
	allowed := MCPAllowedRows(settings, grantScope)
	for _, row := range step.rows {
		if !slices.Contains(allowed, row) {
			return "", false
		}
	}
	return step.name, true
}
