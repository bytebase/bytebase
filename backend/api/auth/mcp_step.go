package auth

import (
	"slices"
	"strings"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/plugin/idp/wif"
)

// MCPStep is a call that a result or a refusal sends an agent to next, with
// every row the call needs to finish. A text gets the call's name only from
// MCPStepName, so it cannot name one the session may not make.
type MCPStep struct {
	name string
	rows []MCPRow
	// read is what the tool reads to ask about its write, which has a row of its
	// own. It is empty for a call that reads nothing.
	read    string
	readRow MCPRow
}

// Rows returns every row the call needs.
func (s MCPStep) Rows() []MCPRow {
	rows := slices.Clone(s.rows)
	if s.read != "" {
		rows = append(rows, s.readRow)
	}
	return rows
}

// Read returns what the tool reads to ask, and the read's row.
func (s MCPStep) Read() (procedure string, row MCPRow) { return s.read, s.readRow }

func (s MCPStep) reading(procedure string, row MCPRow) MCPStep {
	s.read, s.readRow = procedure, row
	return s
}

// RefuseMCPStep is RefuseMCPRows for a call of procedure as step. It names the
// read for the read's row, since the row of the write itself may be on.
func RefuseMCPStep(settings *storepb.MCPSetting, grantScope, procedure string, step MCPStep) *MCPCeilingRefusal {
	if refusal := RefuseMCPRows(settings, grantScope, procedure, step.rows...); refusal != nil || step.read == "" {
		return refusal
	}
	return RefuseMCPRows(settings, grantScope, step.read, step.readRow)
}

var (
	MCPStepQuery         = newMCPStep("query_database", storepb.MCPSetting_Customized_RUN_READ_ONLY_QUERIES)
	MCPStepWrite         = newMCPStep("query_database", storepb.MCPSetting_Customized_RUN_READ_ONLY_QUERIES, storepb.MCPSetting_Customized_RUN_DML_DDL)
	MCPStepExport        = newMCPStep(`call_api(operationId="SQLService/Export")`, storepb.MCPSetting_Customized_RUN_READ_ONLY_QUERIES, storepb.MCPSetting_Customized_EXPORT_QUERY_RESULTS)
	MCPStepGetSchema     = newMCPStep("get_schema", storepb.MCPSetting_Customized_READ_SCHEMAS)
	MCPStepRequestAccess = newMCPStep("request_access_grant", storepb.MCPSetting_Customized_REQUEST_ACCESS)
	MCPStepDecideIssue   = newMCPStep("decide_issue", storepb.MCPSetting_Customized_DECIDE_ISSUES).reading(v1connect.IssueServiceGetIssueProcedure, storepb.MCPSetting_Customized_READ_CHANGES)
	MCPStepSetJIT        = newMCPStep("set_just_in_time_access", storepb.MCPSetting_Customized_MANAGE_DATA_POLICIES)
	MCPStepListTaskRuns  = newMCPStep("RolloutService/ListTaskRuns", storepb.MCPSetting_Customized_READ_CHANGES)
	MCPStepSyncDatabase  = newMCPStep("DatabaseService/SyncDatabase", storepb.MCPSetting_Customized_MANAGE_DATABASES)
	MCPStepCreateRollout = newMCPStep("administer_workspace with RolloutService/CreateRollout", storepb.MCPSetting_Customized_ROLL_OUT_CHANGES)
	MCPStepCreateIssue   = newMCPStep("IssueService/CreateIssue", storepb.MCPSetting_Customized_PROPOSE_CHANGES)

	MCPStepGrantExemption  = newMCPStep("grant_masking_exemption", storepb.MCPSetting_Customized_MANAGE_DATA_ACCESS).reading(v1connect.OrgPolicyServiceGetPolicyProcedure, storepb.MCPSetting_Customized_READ_POLICIES)
	MCPStepChangeExemption = newMCPStep("grant_masking_exemption or revoke_masking_exemption", storepb.MCPSetting_Customized_MANAGE_DATA_ACCESS).reading(v1connect.OrgPolicyServiceGetPolicyProcedure, storepb.MCPSetting_Customized_READ_POLICIES)

	// administer_workspace also needs the row of the operation it is sent, which
	// the gate has checked when it names the tool.
	MCPStepAdminister = newMCPStep("administer_workspace")
)

func newMCPStep(name string, rows ...MCPRow) MCPStep { return MCPStep{name: name, rows: rows} }

// MCPStepName returns what to call, and whether a connection may use every row
// the call needs. The name is empty when it may not.
func MCPStepName(settings *storepb.MCPSetting, grantScope string, step MCPStep) (string, bool) {
	allowed := MCPAllowedRows(settings, grantScope)
	for _, row := range step.Rows() {
		if !slices.Contains(allowed, row) {
			return "", false
		}
	}
	return step.name, true
}

// MCPConfirmingStep is the tool that asks about request, and whether that tool
// asks about nothing else. The gate advises it and the tools check it, so
// neither can leave out a row that asking needs.
func MCPConfirmingStep(request any) (step MCPStep, own bool) {
	administerReading := func(procedure string) MCPStep {
		return MCPStepAdminister.reading(procedure, storepb.MCPSetting_Customized_READ_POLICIES)
	}
	switch request := request.(type) {
	case *v1pb.ApproveIssueRequest, *v1pb.RejectIssueRequest:
		return MCPStepDecideIssue, true
	case *v1pb.UpdateProjectRequest:
		if slices.Equal(request.GetUpdateMask().GetPaths(), []string{"allow_just_in_time_access"}) {
			return MCPStepSetJIT, true
		}
	case *v1pb.UpdatePolicyRequest:
		switch PolicyTypeInName(request.GetPolicy().GetName()) {
		case v1pb.PolicyType_MASKING_EXEMPTION:
			return MCPStepChangeExemption, true
		case v1pb.PolicyType_MASKING_RULE:
			return administerReading(v1connect.OrgPolicyServiceGetPolicyProcedure), false
		default:
		}
	case *v1pb.UpdateSettingRequest:
		if request.GetSetting().GetName() == common.SettingNamePrefix+v1pb.Setting_WORKSPACE_APPROVAL.String() {
			return administerReading(v1connect.SettingServiceGetSettingProcedure), false
		}
	case *v1pb.UpdateDatabaseCatalogRequest:
		return administerReading(v1connect.DatabaseCatalogServiceGetDatabaseCatalogProcedure), false
	case *v1pb.CreateWorkloadIdentityRequest:
		// The tool also grants the identity of one repository its role.
		if ofOneRepository(request.GetWorkloadIdentity().GetWorkloadIdentityConfig()) {
			return administerReading(v1connect.ProjectServiceGetIamPolicyProcedure), false
		}
	default:
	}
	return MCPStepAdminister, false
}

// PolicyTypeInName returns the type that the name of a policy ends with.
func PolicyTypeInName(name string) v1pb.PolicyType {
	_, policyType, ok := strings.Cut(name, common.PolicyNamePrefix)
	if !ok {
		return v1pb.PolicyType_POLICY_TYPE_UNSPECIFIED
	}
	return v1pb.PolicyType(v1pb.PolicyType_value[strings.ToUpper(policyType)])
}

func ofOneRepository(config *v1pb.WorkloadIdentityConfig) bool {
	var ok bool
	switch config.GetProviderType() {
	case v1pb.WorkloadIdentityConfig_GITHUB:
		_, ok = wif.ParseGitHubRepositoryPattern(config.GetSubjectPattern())
	case v1pb.WorkloadIdentityConfig_GITLAB:
		_, ok = wif.ParseGitLabProjectPattern(config.GetSubjectPattern())
	default:
	}
	return ok
}
