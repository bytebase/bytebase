package mcp

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/masker"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
)

// SearchInput is the input for the search_api tool.
type SearchInput struct {
	// OperationID gets detailed schema for a specific endpoint.
	// Use this after finding the endpoint you need.
	OperationID string `json:"operationId,omitempty"`
	// Schema gets the definition of a message type.
	// Examples: "bytebase.v1.Instance", "Instance", "Engine"
	Schema string `json:"schema,omitempty"`
	// Service filters results to a specific service.
	// Examples: "SQLService", "DatabaseService", "ProjectService"
	Service string `json:"service,omitempty"`
}

// searchAPIDescription is the description for the search_api tool.
const searchAPIDescription = `Discover Bytebase API endpoints. **Always call before call_api - never guess schemas.**

| Mode | Parameters | Result |
|------|------------|--------|
| List | (none) | All services |
| Browse | service="SQLService" | All endpoints in service |
| Details | operationId="SQLService/Query" | Request/response schema |
| Schema | schema="Instance" | Message type definition |

**Workflow:** search_api() → search_api(service="...") → search_api(operationId="...") → call_api(...)

The results also name what no MCP session can do, whatever the workspace's MCP mode and the user's permissions, why, and what to do instead.`

func (s *Server) registerSearchTool() {
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "search_api",
		Description: searchAPIDescription,
	}, s.handleSearchAPI)
}

func (s *Server) handleSearchAPI(_ context.Context, _ *mcp.CallToolRequest, input SearchInput) (*mcp.CallToolResult, any, error) {
	var text string

	switch {
	case input.OperationID != "":
		// Detail mode: get full schema for a specific endpoint
		text = s.formatEndpointDetail(input.OperationID)

	case input.Schema != "":
		// Schema lookup mode: get properties of a message type
		text = s.formatSchemaDetail(input.Schema)

	case input.Service == "":
		// List all services
		text = s.formatServiceList()

	default:
		text = s.formatService(input.Service)
	}

	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: text}},
	}, nil, nil
}

func (s *Server) formatServiceList() string {
	services := s.openAPIIndex.Services()
	var sb strings.Builder

	sb.WriteString("## Available Services\n\n")
	sb.WriteString("Use `search_api(service=\"ServiceName\")` to list endpoints in a service. " + allowedRowsNote + "\n\n")

	for _, svc := range services {
		endpoints := s.openAPIIndex.GetServiceEndpoints(svc)
		fmt.Fprintf(&sb, "- **%s** (%d endpoints)\n", svc, len(endpoints))
	}

	fmt.Fprintf(&sb, "\nTotal: %d services\n", len(services))

	unavailable := s.openAPIIndex.UnavailableServices()
	if len(unavailable) == 0 {
		return sb.String()
	}
	sb.WriteString("\n## Not available over MCP\n\n")
	sb.WriteString("These services exist in Bytebase, but no MCP session can call them, whatever the user's permissions. " +
		mcpUnavailableWayOut + " `search_api(service=\"...\")` lists each operation and why.\n\n")
	for _, svc := range unavailable {
		fmt.Fprintf(&sb, "- **%s**", svc)
		if description := s.describeService(svc); description != "" {
			fmt.Fprintf(&sb, ": %s", description)
		}
		sb.WriteString("\n")
		for _, reason := range refusalReasons(s.openAPIIndex.GetUnavailableEndpoints(svc)) {
			fmt.Fprintf(&sb, "  - Refused because %s.\n", reason)
		}
	}
	return sb.String()
}

// mcpUnavailableWayOut is where the user does what MCP refuses.
const mcpUnavailableWayOut = "Do this work signed in to the Bytebase console."

// formatService lists a service's endpoints and the ones MCP cannot call, and
// tells a service MCP cannot call at all apart from a name the index does not
// list.
func (s *Server) formatService(service string) string {
	endpoints := s.openAPIIndex.GetServiceEndpoints(service)
	unavailable := s.openAPIIndex.GetUnavailableEndpoints(service)
	switch {
	case len(endpoints) > 0 && len(unavailable) > 0:
		return s.formatEndpoints(endpoints) + "## Not available over MCP\n\n" +
			"These exist in Bytebase, but no MCP session can call them, whatever the user's permissions.\n\n" +
			formatRefusals(unavailable)
	case len(endpoints) > 0:
		return s.formatEndpoints(endpoints)
	case len(unavailable) > 0:
		var sb strings.Builder
		fmt.Fprintf(&sb, "%s is not available over MCP: no MCP session can call its operations, whatever the user's permissions.\n\n", service)
		if description := s.describeService(service); description != "" {
			fmt.Fprintf(&sb, "%s: %s\n\n", service, description)
		}
		sb.WriteString(formatRefusals(unavailable))
		return sb.String()
	default:
		return fmt.Sprintf("Unknown service: %s\n\n%s", service, s.formatServiceList())
	}
}

// describeService is the service's spec description without its leading name:
// "WorkloadIdentityService manages workload identities" becomes "manages
// workload identities".
func (s *Server) describeService(service string) string {
	description := strings.TrimSpace(s.openAPIIndex.ServiceDescription(service))
	return strings.TrimPrefix(description, service+" ")
}

// refusalReasons returns the distinct reasons MCP refuses these endpoints, in
// the order they first appear.
func refusalReasons(endpoints []*EndpointInfo) []string {
	var reasons []string
	for _, ep := range endpoints {
		if !slices.Contains(reasons, ep.Refusal) {
			reasons = append(reasons, ep.Refusal)
		}
	}
	return reasons
}

// formatRefusals lists endpoints MCP cannot call, grouped by the reason.
func formatRefusals(endpoints []*EndpointInfo) string {
	var sb strings.Builder
	for _, reason := range refusalReasons(endpoints) {
		var operations []string
		var wayOut string
		for _, ep := range endpoints {
			if ep.Refusal == reason {
				operations = append(operations, ep.Service+"/"+ep.Method)
				wayOut = ep.RefusalWayOut
			}
		}
		slices.Sort(operations)
		fmt.Fprintf(&sb, "- %s: refused because %s. %s\n", strings.Join(operations, ", "), reason, wayOut)
	}
	return sb.String()
}

const (
	allowedRowsNote = "To see which capabilities this MCP session may use, in every access policy mode, call ActuatorService/GetActuatorInfo " +
		"and read mcpSetting.customized.allowedRows. READ_WORKSPACE covers projects, instances and databases, not changes, users or the audit log. " +
		"A connection approved as Read only gets the read capabilities alone, even where the workspace allows more. "

	asksFirst = "Send it through the administer_workspace tool, which asks the user to confirm first; call_api is refused. "

	approvalRulesNote = "The approval rules (settings/WORKSPACE_APPROVAL) are replaced whole: read them first with SettingService/GetSetting where the MCP access policy allows it, " +
		"make the user's change, and send every other rule as stored, in its order, in setting.value.workspaceApproval.rules. " +
		"Send a rule's source, condition.expression, template.title, template.description and template.flow.roles, with any other field of its " +
		"condition as stored, since leaving one out changes the rule, and name each approver " +
		"by its role name, such as roles/workspaceDBA. A check tries the rules of the request's own source in order (CHANGE_DATABASE, " +
		"CREATE_DATABASE, REQUEST_ROLE, REQUEST_ACCESS), and the first whose condition matches decides who approves. When none matches, " +
		"the rules with no source, such as the Fallback Rule, decide, and a request that no rule matches needs no approval. "

	maskingRulesNote = "The masking rules are the policy \"workspaces/{workspace}/policies/masking_rule\" with type MASKING_RULE, replaced whole in " +
		"policy.maskingRulePolicy.rules: read them first with OrgPolicyService/GetPolicy where the MCP access policy allows it, " +
		"and semantic types with SettingService/GetSetting on settings/SEMANTIC_TYPES where the MCP access policy allows it. Set allowMissing when none are stored yet. Send each rule's id, condition.expression, condition.title and " +
		"algorithm (fullMask, rangeMask, innerOuterMask or sha256Mask) rather than deprecated semanticType or md5Mask; untouched stored legacy rules are " +
		"preserved verbatim. Keep each stored rule's id, and give each new rule a new UUID. The first match decides a column's mask. Conditions can match " +
		"resource.semantic_type and resource.schema_name, and upper bounds on resource.classification_level (< or <=) must guard " +
		"resource.classification_level > 0. "
)

// endpointNote is what an agent must know about an endpoint beyond its schema.
func endpointNote(ep *EndpointInfo) string {
	switch ep.Path {
	case v1connect.SettingServiceUpdateSettingProcedure:
		return asksFirst + "It changes every setting but the MCP access policy (settings/MCP). " + approvalRulesNote +
			"The environments, the semantic types and the data classification are replaced whole too: an entry left out is deleted, " +
			"and deleting an environment clears it from its databases and instances. Other settings change the fields in updateMask, " +
			"written as \"value.workspace_profile.announcement\"."
	case v1connect.OrgPolicyServiceUpdatePolicyProcedure:
		return asksFirst + "For masking exemptions, use grant_masking_exemption and revoke_masking_exemption where the MCP access policy allows managing data access. " + maskingRulesNote
	case v1connect.InstanceServiceCreateInstanceProcedure:
		return asksFirst + "Send parent \"projects/{project}\" for an instance that belongs to one project, for good, or leave parent out for one whose " +
			"databases are assigned to projects later; the default project cannot own one. Send instanceId, and instance with title, engine, environment " +
			"(\"environments/{id}\", or left out for none), and dataSources with one entry of type ADMIN. " +
			"Bytebase tests the connection first and adds the instance only if it connects."
	case v1connect.WorkloadIdentityServiceCreateWorkloadIdentityProcedure:
		return asksFirst + "For GitHub Actions or GitLab CI of one repository, the tool also grants the identity the GitOps Service Agent role in the project. " +
			"Send parent \"projects/{project}\", workloadIdentityId (the name of its email, such as \"hr-ci\"), and workloadIdentity with title and " +
			"workloadIdentityConfig: providerType GITHUB or GITLAB, and subjectPattern \"repo:{owner}/{repo}:*\" or \"project_path:{group}/{project}:*\". " +
			"The tool sets the issuer and the audience \"bytebase\". Write the owner and repository as GitHub shows them, and put the owner's ID in the pattern " +
			"when you know it, as \"repo:{owner}@{id}/{repo}:*\" (gh api users/{owner} --jq .id): without it or the repository's ID, whoever registers " +
			"the owner's name after it is freed can sign in. The role's rollouts carry no issue, so no approval rule holds them. " +
			"The pattern admits every job in the repository, which the GitOps workflows need: their checks run on pull requests and their deploys in " +
			"environments, and the workflow's triggers decide which branch deploys; say so when the user asked for one branch. " +
			"A workflow signs in with the identity's email. An identity for another pattern or provider is created without a role; " +
			"grant it one with ProjectService/SetIamPolicy where the MCP access policy allows managing users and role assignments, otherwise in the Bytebase console."
	case v1connect.ProjectServiceSetIamPolicyProcedure, v1connect.WorkspaceServiceSetIamPolicyProcedure:
		return asksFirst + "It replaces the whole policy, so read it first with GetIamPolicy where the MCP access policy allows it, and send every binding back, with its condition, " +
			"after the user's change. Send the etag you read."
	case v1connect.DatabaseCatalogServiceUpdateDatabaseCatalogProcedure:
		return asksFirst + "Name only the columns the user wants changed: the tool keeps everything the request leaves out. " +
			"To remove a semantic type or a classification, send it as an empty string. The semantic types are the custom ones in settings/SEMANTIC_TYPES, by id, " +
			"and the built-in ones, which that setting leaves out: " + builtinSemanticTypes() + "."
	case v1connect.InstanceServiceUpdateInstanceProcedure, v1connect.InstanceServiceBatchUpdateInstancesProcedure:
		return "Changing only the title, external link, sync interval or labels runs at once. For anything else, use the administer_workspace tool, " +
			"which asks the user to confirm first. Change data sources with AddDataSource, UpdateDataSource and RemoveDataSource."
	case v1connect.IssueServiceCreateIssueProcedure:
		return "To request a project role, send type ROLE_GRANT and roleGrant with role (\"roles/{role}\"), user (\"users/{email}\") and, for a role that ends, " +
			"expiration in seconds, such as \"604800s\". Do not add roles to a project's IAM policy to answer a request for access. Send a role request " +
			"through the administer_workspace tool, not call_api: when no one has to approve it, the role is given at once, and the tool asks the user to confirm first."
	case v1connect.IssueServiceApproveIssueProcedure, v1connect.IssueServiceRejectIssueProcedure:
		return "Use the decide_issue tool where the MCP access policy allows it; it asks the user to confirm first. call_api is refused."
	case v1connect.SettingServiceGetSettingProcedure:
	default:
		return ""
	}
	// Masking adds the built-in types to the saved ones
	// (SemanticTypesSetting, backend/component/query/result_masker.go).
	return "MCP sessions read every setting but the MCP access policy (settings/MCP), where READ_POLICIES is allowed, with keys, passwords and tokens left blank. " + allowedRowsNote +
		"The user's own Bytebase permissions still apply. " +
		"A setting the workspace has never saved returns \"setting <NAME> not found\". " +
		"SEMANTIC_TYPES lists the saved types only, without the MD5 masking salt. " +
		"The built-in entity types (bb.email, bb.phone, bb.person_name, bb.address, bb.birth_date, bb.national_id, bb.credit_card, bb.bank_account, bb.ip_address, bb.secret, bb.sensitive) " +
		"and legacy types bb.default (full mask) and bb.default-partial (partial mask) always exist as well, " +
		"so \"not found\" for SEMANTIC_TYPES means only that no custom types are saved."
}

func (*Server) formatEndpoints(endpoints []*EndpointInfo) string {
	var sb strings.Builder

	fmt.Fprintf(&sb, "Found %d endpoints:\n\n", len(endpoints))

	for i, ep := range endpoints {
		fmt.Fprintf(&sb, "### %d. %s/%s\n", i+1, ep.Service, ep.Method)
		fmt.Fprintf(&sb, "%s\n", ep.Summary)

		if len(ep.Permissions) > 0 {
			fmt.Fprintf(&sb, "Permissions: `%s`\n", strings.Join(ep.Permissions, "`, `"))
		}
		if note := endpointNote(ep); note != "" {
			fmt.Fprintf(&sb, "%s\n", note)
		}
		sb.WriteString("\n")
	}

	return sb.String()
}

func (s *Server) formatEndpointDetail(operationID string) string {
	ep, ok := s.openAPIIndex.GetEndpoint(operationID)
	if !ok {
		return fmt.Sprintf("Unknown operationId: %s\n\nUse search_api(service=\"...\") to browse endpoints.", operationID)
	}

	var sb strings.Builder

	fmt.Fprintf(&sb, "## %s/%s\n\n", ep.Service, ep.Method)
	fmt.Fprintf(&sb, "%s\n\n", ep.Summary)

	if ep.Refusal != "" {
		fmt.Fprintf(&sb, "Not available over MCP: no MCP session can call this operation, whatever the user's permissions, because %s. %s\n",
			ep.Refusal, ep.RefusalWayOut)
		return sb.String()
	}

	if len(ep.Permissions) > 0 {
		fmt.Fprintf(&sb, "**Permissions:** `%s`\n\n", strings.Join(ep.Permissions, "`, `"))
	}
	if note := endpointNote(ep); note != "" {
		fmt.Fprintf(&sb, "%s\n\n", note)
	}

	// Request schema
	if ep.RequestSchemaRef != "" {
		props := s.openAPIIndex.GetRequestSchema(ep.RequestSchemaRef)
		if len(props) > 0 {
			sb.WriteString("### Request Body\n```json\n{\n")
			for _, prop := range props {
				s.formatProperty(&sb, prop)
			}
			sb.WriteString("}\n```\n\n")
		}
	}

	// Response schema
	if ep.ResponseSchemaRef != "" {
		props := s.openAPIIndex.GetRequestSchema(ep.ResponseSchemaRef) // same method works for response
		if len(props) > 0 {
			sb.WriteString("### Response Body\n```json\n{\n")
			for _, prop := range props {
				s.formatProperty(&sb, prop)
			}
			sb.WriteString("}\n```\n")
		}
	}

	return sb.String()
}

func (s *Server) formatSchemaDetail(schemaName string) string {
	props, ok := s.openAPIIndex.GetSchema(schemaName)
	if !ok {
		return fmt.Sprintf("Unknown schema: %s\n\nUse search_api(operationId=\"...\") to see schemas in request/response bodies.", schemaName)
	}

	var sb strings.Builder

	// Normalize name for display
	displayName := schemaName
	if !strings.HasPrefix(schemaName, "bytebase.v1.") {
		displayName = "bytebase.v1." + schemaName
	}

	fmt.Fprintf(&sb, "## %s\n\n", displayName)

	// Check if it's an enum
	if len(props) == 1 && props[0].Name == "enum" {
		sb.WriteString("**Enum values:** ")
		sb.WriteString(props[0].Description)
		sb.WriteString("\n")
		return sb.String()
	}

	for _, prop := range props {
		s.formatProperty(&sb, prop)
	}

	return sb.String()
}

func (*Server) formatProperty(sb *strings.Builder, prop PropertyInfo) {
	required := ""
	if prop.Required {
		required = " (required)"
	}
	if prop.OneOf {
		required += " (oneof)"
	}

	var notes []string
	if shortDesc, ok := GetTypeDescription(prop.Type); ok {
		notes = append(notes, shortDesc)
	}
	if prop.Description != "" {
		// Remove newlines and truncate long descriptions
		cleanDesc := strings.ReplaceAll(prop.Description, "\n", " ")
		cleanDesc = strings.ReplaceAll(cleanDesc, "\r", "")
		// Truncate at 100 chars
		if truncated, ok := common.TruncateString(cleanDesc, 97); ok {
			cleanDesc = truncated + "..."
		}
		notes = append(notes, cleanDesc)
	}
	desc := ""
	if len(notes) > 0 {
		desc = " // " + strings.Join(notes, ". ")
	}

	sb.WriteString("  \"")
	sb.WriteString(prop.Name)
	sb.WriteString("\": ")
	sb.WriteString(prop.Type)
	sb.WriteString(required)
	sb.WriteString(desc)
	sb.WriteString("\n")
}

// builtinSemanticTypes lists each built-in semantic type's ID and title.
func builtinSemanticTypes() string {
	var types []string
	for _, semanticType := range masker.WithBuiltinSemanticTypes(nil) {
		types = append(types, fmt.Sprintf("%q (%s)", semanticType.GetId(), semanticType.GetTitle()))
	}
	return strings.Join(types, ", ")
}
