package auth

import (
	"slices"
	"strings"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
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
	MCPStepCreateRollout = newMCPStep("administer_workspace with RolloutService/CreateRollout", storepb.MCPSetting_Customized_ROLL_OUT_CHANGES).reading(v1connect.PlanServiceGetPlanProcedure, storepb.MCPSetting_Customized_READ_CHANGES)
	MCPStepCreateIssue   = newMCPStep("IssueService/CreateIssue", storepb.MCPSetting_Customized_PROPOSE_CHANGES)

	MCPStepGrantExemption  = newMCPStep("grant_masking_exemption", storepb.MCPSetting_Customized_MANAGE_DATA_ACCESS).reading(v1connect.OrgPolicyServiceGetPolicyProcedure, storepb.MCPSetting_Customized_READ_POLICIES)
	MCPStepUpdatePolicy    = newMCPStep("OrgPolicyService/UpdatePolicy").reading(v1connect.OrgPolicyServiceGetPolicyProcedure, storepb.MCPSetting_Customized_READ_POLICIES)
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

// mcpStoredReads is the read of what a confirming write changes. Its form shows
// what is stored, so it needs the row of that read too. A resource that the
// workspace basics cover is not listed.
var mcpStoredReads = func() map[string]MCPStep {
	reads := map[string]MCPStep{}
	add := func(read string, row MCPRow, writes ...string) {
		for _, write := range writes {
			reads[write] = MCPStep{}.reading(read, row)
		}
	}
	const changes, policies = storepb.MCPSetting_Customized_READ_CHANGES, storepb.MCPSetting_Customized_READ_POLICIES
	add(v1connect.IssueServiceGetIssueProcedure, changes, v1connect.IssueServiceRetryIssueApprovalProcedure)
	add(v1connect.PlanServiceGetPlanProcedure, changes, v1connect.RolloutServiceCreateRolloutProcedure, v1connect.RolloutServiceBatchRunTasksProcedure)
	add(v1connect.AccessGrantServiceGetAccessGrantProcedure, changes, v1connect.AccessGrantServiceActivateAccessGrantProcedure)
	add(v1connect.ProjectServiceGetIamPolicyProcedure, policies, v1connect.ProjectServiceSetIamPolicyProcedure)
	add(v1connect.WorkspaceServiceGetIamPolicyProcedure, policies, v1connect.WorkspaceServiceSetIamPolicyProcedure)
	add(v1connect.UserServiceGetUserProcedure, policies, v1connect.UserServiceDeleteUserProcedure, v1connect.UserServiceUndeleteUserProcedure)
	add(v1connect.GroupServiceGetGroupProcedure, policies, v1connect.GroupServiceUpdateGroupProcedure, v1connect.GroupServiceDeleteGroupProcedure)
	add(v1connect.RoleServiceGetRoleProcedure, policies, v1connect.RoleServiceUpdateRoleProcedure, v1connect.RoleServiceDeleteRoleProcedure)
	add(v1connect.ServiceAccountServiceGetServiceAccountProcedure, policies,
		v1connect.ServiceAccountServiceUpdateServiceAccountProcedure, v1connect.ServiceAccountServiceDeleteServiceAccountProcedure, v1connect.ServiceAccountServiceUndeleteServiceAccountProcedure)
	add(v1connect.WorkloadIdentityServiceGetWorkloadIdentityProcedure, policies,
		v1connect.WorkloadIdentityServiceUpdateWorkloadIdentityProcedure, v1connect.WorkloadIdentityServiceDeleteWorkloadIdentityProcedure, v1connect.WorkloadIdentityServiceUndeleteWorkloadIdentityProcedure)
	add(v1connect.IdentityProviderServiceGetIdentityProviderProcedure, policies,
		v1connect.IdentityProviderServiceUpdateIdentityProviderProcedure, v1connect.IdentityProviderServiceDeleteIdentityProviderProcedure)
	add(v1connect.SettingServiceGetSettingProcedure, policies, v1connect.SettingServiceUpdateSettingProcedure)
	add(v1connect.ReviewConfigServiceGetReviewConfigProcedure, policies, v1connect.ReviewConfigServiceUpdateReviewConfigProcedure, v1connect.ReviewConfigServiceDeleteReviewConfigProcedure)
	add(v1connect.DatabaseCatalogServiceGetDatabaseCatalogProcedure, policies, v1connect.DatabaseCatalogServiceUpdateDatabaseCatalogProcedure)
	add(v1connect.OrgPolicyServiceGetPolicyProcedure, policies, v1connect.OrgPolicyServiceUpdatePolicyProcedure, v1connect.OrgPolicyServiceDeletePolicyProcedure)
	return reads
}()

// MCPConfirmingStep is the tool that asks about a request of procedure, and
// whether that tool asks about nothing else. The gate holds every request that
// asks to its rows, and the tools check them before they read.
func MCPConfirmingStep(procedure string, request any) (step MCPStep, own bool) {
	switch request := request.(type) {
	case *v1pb.ApproveIssueRequest, *v1pb.RejectIssueRequest:
		return MCPStepDecideIssue, true
	case *v1pb.UpdateProjectRequest:
		if slices.Equal(request.GetUpdateMask().GetPaths(), []string{"allow_just_in_time_access"}) {
			return MCPStepSetJIT, true
		}
		// The save looks the classification up in the setting.
		if slices.Contains(request.GetUpdateMask().GetPaths(), "data_classification_config_id") {
			return MCPStepAdminister.reading(v1connect.SettingServiceGetSettingProcedure, storepb.MCPSetting_Customized_READ_POLICIES), false
		}
	case *v1pb.CreateGroupRequest:
		// A member who is not a user is refused, which tells who is one.
		if len(request.GetGroup().GetMembers()) > 0 {
			return MCPStepAdminister.reading(v1connect.UserServiceGetUserProcedure, storepb.MCPSetting_Customized_READ_POLICIES), false
		}
	case *v1pb.UpdatePolicyRequest:
		if PolicyTypeInName(request.GetPolicy().GetName()) == v1pb.PolicyType_MASKING_EXEMPTION {
			return MCPStepChangeExemption, true
		}
	case *v1pb.CreateWorkloadIdentityRequest:
		if MCPTakesIdentityForm(request) {
			return MCPStepAdminister.reading(v1connect.ProjectServiceGetIamPolicyProcedure, storepb.MCPSetting_Customized_READ_POLICIES), false
		}
	case *v1pb.CreatePolicyRequest:
		// The form compares review rules with the ones in effect.
		if request.GetPolicy().GetType() == v1pb.PolicyType_REVIEW_RULE {
			return MCPStepAdminister.reading(v1connect.OrgPolicyServiceGetPolicyProcedure, storepb.MCPSetting_Customized_READ_POLICIES), false
		}
	case *v1pb.TestIdentityProviderRequest:
		if !sendsProviderSecret(request.GetIdentityProvider()) {
			return MCPStepAdminister.reading(v1connect.IdentityProviderServiceGetIdentityProviderProcedure, storepb.MCPSetting_Customized_READ_POLICIES), false
		}
	case *v1pb.TestEmailSettingRequest:
		if usesStoredMailPassword(request.GetEmailSetting()) {
			return MCPStepAdminister.reading(v1connect.SettingServiceGetSettingProcedure, storepb.MCPSetting_Customized_READ_POLICIES), false
		}
	default:
	}
	stored := mcpStoredReads[procedure]
	return MCPStepAdminister.reading(stored.read, stored.readRow), false
}

// sendsProviderSecret reports whether provider carries its own secret. A test of
// one that does not runs with the stored one.
func sendsProviderSecret(provider *v1pb.IdentityProvider) bool {
	config := provider.GetConfig()
	return config.GetOauth2Config().GetClientSecret() != "" || config.GetOidcConfig().GetClientSecret() != "" || config.GetLdapConfig().GetBindPassword() != ""
}

// usesStoredMailPassword reports whether a test of setting runs with the stored
// password, or says that setting differs from the stored one.
func usesStoredMailPassword(setting *v1pb.EmailSetting) bool {
	smtp := setting.GetSmtp()
	return smtp != nil && smtp.GetPassword() == "" && smtp.GetAuthentication() != v1pb.EmailSetting_SMTPConfig_AUTHENTICATION_NONE
}

// PolicyTypeInName returns the type that the name of a policy ends with.
func PolicyTypeInName(name string) v1pb.PolicyType {
	_, policyType, ok := strings.Cut(name, common.PolicyNamePrefix)
	if !ok {
		return v1pb.PolicyType_POLICY_TYPE_UNSPECIFIED
	}
	return v1pb.PolicyType(v1pb.PolicyType_value[strings.ToUpper(policyType)])
}
