package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/plugin/idp/wif"
	"github.com/bytebase/bytebase/backend/store"
)

// identityIssuers are the issuers the identity entry sets: the console's
// presets for GitHub Actions and GitLab CI. Whoever chooses the issuer chooses
// the keys a token is checked with, so the request cannot.
var identityIssuers = map[v1pb.WorkloadIdentityConfig_ProviderType]string{
	v1pb.WorkloadIdentityConfig_GITHUB: "https://token.actions.githubusercontent.com",
	v1pb.WorkloadIdentityConfig_GITLAB: "https://gitlab.com",
}

// identityAudience is the console's preset and the audience the generated
// GitOps workflows request.
const identityAudience = "bytebase"

// identityConsoleOnly ends each result of a create that stored the identity:
// the gate refuses its update and its delete over MCP.
const identityConsoleOnly = "MCP cannot change or remove a workload identity: change or remove it in the console."

// identityRole is the role the entry grants: the console's default, which the
// GitOps workflows need.
var (
	identityRole      = common.FormatRole(store.GitOpsServiceAgentRole)
	identityRoleTitle = roleTitle(identityRole)
)

// identityRequestFields are the CreateWorkloadIdentityRequest fields the
// identity entry takes. A request that sets any other field is refused before
// the form, since the form could not state it.
var identityRequestFields = map[string]bool{
	"parent":                  true,
	"workload_identity_id":    true,
	"workload_identity":       true,
	"workload_identity.title": true,
	"workload_identity.workload_identity_config":                   true,
	"workload_identity.workload_identity_config.provider_type":     true,
	"workload_identity.workload_identity_config.issuer_url":        true,
	"workload_identity.workload_identity_config.allowed_audiences": true,
	"workload_identity.workload_identity_config.subject_pattern":   true,
}

// identityCreation is a request to create a workload identity for CI in a
// project, which the entry then grants its role there.
type identityCreation struct {
	request   *v1pb.CreateWorkloadIdentityRequest
	projectID string
	email     string
}

func (*identityCreation) confirmedProcedure() string {
	return v1connect.WorkloadIdentityServiceCreateWorkloadIdentityProcedure
}

// confirmedResource is the new identity's name, so an answer covers that one
// identity, not every identity in its project.
func (c *identityCreation) confirmedResource() string {
	return common.FormatWorkloadIdentityEmail(c.email)
}

// auditedResource is the create's parent, as the audit interceptor names it.
func (c *identityCreation) auditedResource() string { return common.FormatProject(c.projectID) }

func (c *identityCreation) config() *v1pb.WorkloadIdentityConfig {
	return c.request.GetWorkloadIdentity().GetWorkloadIdentityConfig()
}

// identityRepository is the one repository whose every job a subject pattern
// admits. ownerID and repoID are the GitHub IDs the pattern pins, if any.
type identityRepository struct {
	github                bool
	path, ownerID, repoID string
}

// readIdentityRepository reads a request's subject pattern with the handler's
// own grammar, through wif.
func readIdentityRepository(config *v1pb.WorkloadIdentityConfig) (identityRepository, bool) {
	switch config.GetProviderType() {
	case v1pb.WorkloadIdentityConfig_GITHUB:
		repository, ok := wif.ParseGitHubRepositoryPattern(config.GetSubjectPattern())
		return identityRepository{github: true, path: repository.Owner + "/" + repository.Name, ownerID: repository.OwnerID, repoID: repository.ID}, ok
	case v1pb.WorkloadIdentityConfig_GITLAB:
		path, ok := wif.ParseGitLabProjectPattern(config.GetSubjectPattern())
		return identityRepository{path: path}, ok
	default:
		return identityRepository{}, false
	}
}

func (s *Server) administerIdentity(ctx context.Context, req *mcp.CallToolRequest, input AdministerWorkspaceInput) (*mcp.CallToolResult, any, error) {
	change, err := parseIdentityCreation(input.Body)
	if err != nil {
		return formatToolError(err), nil, nil
	}
	project := common.FormatProject(change.projectID)
	link := s.consoleLink(ctx, project+"/workload-identities")
	if err := change.check(link); err != nil {
		return formatToolError(err), nil, nil
	}
	change.fill()
	unasked := unaskedWrite{
		tool:      "administer_workspace",
		notDone:   "no workload identity was created",
		inConsole: "create it signed in to the Bytebase console: " + link,
	}
	if refused := s.refuseWithoutForm(ctx, req, change, unasked); refused != nil {
		return refused, nil, nil
	}
	// Read on both rounds: an answer is acted on only while the grant the form
	// promises can be made.
	if err := s.checkRoleExpiryLimit(ctx, link); err != nil {
		return formatToolError(err), nil, nil
	}
	form, err := identityForm(ctx, change, link)
	if err != nil {
		return formatToolError(err), nil, nil
	}
	digest := adminFormDigest(form, change.request)
	if result := s.confirmAdminChange(ctx, req, change, digest, form, creationSubject{nothing: "no workload identity was created", verb: "Create identity"}, unasked, "this request and its form"); result != nil {
		return result, nil, nil
	}

	confirmedCtx := auth.WithMCPConfirmedDecision(ctx, auth.MCPConfirmedDecision{
		Procedure: change.confirmedProcedure(),
		Resource:  change.confirmedResource(),
	})
	body, err := protojson.Marshal(change.request)
	if err != nil {
		return formatToolError(errors.Wrap(err, "failed to build the request")), nil, nil
	}
	resp, err := s.apiRequest(confirmedCtx, change.confirmedProcedure(), json.RawMessage(body))
	if why := refusal(resp, err); why != "" {
		if mayHaveApplied(resp, err) {
			return formatToolError(&toolError{
				Code:       "CREATE_UNCONFIRMED",
				Message:    fmt.Sprintf("the create did not finish (%s), and Bytebase could not confirm whether workload identity %q was created", why, change.email),
				Suggestion: fmt.Sprintf("check the workload identities page before trying again, since creating it under another ID makes a second identity for the same repository: %s. If it is there, grant it the %s role on the members page: %s", link, identityRoleTitle, s.consoleLink(ctx, project+"/members")),
			}), nil, nil
		}
		return formatToolError(errors.Errorf("failed to create the workload identity: %s", why)), nil, nil
	}
	if why, unconfirmed := s.grantIdentityRole(ctx, change); why != "" {
		membersLink := s.consoleLink(ctx, project+"/members")
		outcome := fmt.Sprintf("but Bytebase did not grant it the %s role: %s. It can sign in, and it does not have that role until it is granted signed in to the console.", identityRoleTitle, why)
		if unconfirmed {
			outcome = fmt.Sprintf("but Bytebase could not confirm whether it has the %s role: %s. It can sign in. If the members page does not list it with that role, grant the role there, signed in to the console.", identityRoleTitle, why)
		}
		text := fmt.Sprintf("Created workload identity %q in project %q, %s %s\nMembers: %s\nWorkload identities: %s",
			change.email, change.projectID, outcome, identityConsoleOnly, membersLink, link)
		return textResult(text), &AdministerWorkspaceOutput{OperationID: input.OperationID, Changed: true, Message: text, Link: membersLink}, nil
	}
	gitopsLink := s.consoleLink(ctx, project+"/gitops")
	text := fmt.Sprintf("Created: workload identity %q in project %q, with the %s role there. A workflow signs in with that email as BYTEBASE_WORKLOAD_IDENTITY: get the workflow files with get_gitops_workflow, or on the GitOps page. %s\nGitOps: %s\nWorkload identities: %s",
		change.email, change.projectID, identityRoleTitle, identityConsoleOnly, gitopsLink, link)
	return textResult(text), &AdministerWorkspaceOutput{OperationID: input.OperationID, Changed: true, Message: text, Link: gitopsLink}, nil
}

// grantIdentityRole adds the new identity to the role's binding that has no
// condition, or appends that binding, with the etag of the policy it read. It
// returns why the grant was not made, or "", and whether it may have been made
// anyway.
func (s *Server) grantIdentityRole(ctx context.Context, c *identityCreation) (string, bool) {
	project := common.FormatProject(c.projectID)
	member := common.WorkloadIdentityBindingPrefix + c.email
	policy, why := s.readIamPolicy(ctx, project)
	if why != "" {
		return "the project's IAM policy could not be read: " + why, false
	}
	addToRole(policy, identityRole, member)
	body, err := protojson.Marshal(&v1pb.SetIamPolicyRequest{Resource: project, Policy: policy})
	if err != nil {
		return "the grant could not be built: " + err.Error(), false
	}
	confirmedCtx := auth.WithMCPConfirmedDecision(ctx, auth.MCPConfirmedDecision{
		Procedure: v1connect.ProjectServiceSetIamPolicyProcedure,
		Resource:  project,
	})
	resp, err := s.apiRequest(confirmedCtx, v1connect.ProjectServiceSetIamPolicyProcedure, json.RawMessage(body))
	why = refusal(resp, err)
	if why == "" || !mayHaveApplied(resp, err) {
		return why, false
	}
	// Only a read that holds the grant settles it. A call past its deadline may
	// still be storing the grant, and a commit that reports an error returns
	// before store.SetIamPolicy evicts the policy cache, which then serves the
	// policy from before the grant on a server that is not HA.
	if stored, readWhy := s.readIamPolicy(ctx, project); readWhy == "" && hasRole(stored, identityRole, member) {
		return "", false
	}
	return why, true
}

// readIamPolicy reads the project's IAM policy, or says why it could not.
func (s *Server) readIamPolicy(ctx context.Context, project string) (*v1pb.IamPolicy, string) {
	policy := &v1pb.IamPolicy{}
	if err := s.readAPI(ctx, v1connect.ProjectServiceGetIamPolicyProcedure, map[string]any{"resource": project}, policy); err != nil {
		return nil, err.Error()
	}
	return policy, ""
}

// unconditionalBinding is the role's binding with no condition, or nil: the one
// the grant writes and the read-back checks. A binding with a condition would
// give the member its expiry or its database scope, and the policy accepts one
// for an identity before the identity exists.
func unconditionalBinding(policy *v1pb.IamPolicy, role string) *v1pb.Binding {
	for _, binding := range policy.GetBindings() {
		if binding.GetRole() == role && binding.GetCondition().GetExpression() == "" {
			return binding
		}
	}
	return nil
}

// hasRole reports whether member is in the role's binding with no condition.
func hasRole(policy *v1pb.IamPolicy, role, member string) bool {
	return slices.Contains(unconditionalBinding(policy, role).GetMembers(), member)
}

// addToRole adds member to the role's binding with no condition, or appends
// that binding.
func addToRole(policy *v1pb.IamPolicy, role, member string) {
	if binding := unconditionalBinding(policy, role); binding != nil {
		if !slices.Contains(binding.GetMembers(), member) {
			binding.Members = append(binding.Members, member)
		}
		return
	}
	policy.Bindings = append(policy.Bindings, &v1pb.Binding{Role: role, Members: []string{member}})
}

// checkRoleExpiryLimit refuses when the workspace limits how long a role is
// granted. The IAM policy then refuses a binding with no expiry for every role
// but Project Owner (validateBindings), so the grant after the create would
// fail and leave the identity without its role. The API refuses this setting's
// read over MCP, so it is read from the store.
func (s *Server) checkRoleExpiryLimit(ctx context.Context, link string) error {
	profile, err := s.store.GetWorkspaceProfileSetting(ctx, getWorkspaceID(ctx))
	if err != nil {
		return errors.Wrap(err, "failed to read the workspace's role expiry limit")
	}
	if profile.GetMaximumRoleExpiration() == nil {
		return nil
	}
	return &toolError{
		Code:       "ROLE_EXPIRY_REQUIRED",
		Message:    fmt.Sprintf("this workspace limits how long a role can be granted, and administer_workspace grants the %s role with no expiry, so no workload identity was created", identityRoleTitle),
		Suggestion: "create the identity signed in to the Bytebase console, and grant its role there with an expiry the limit allows: " + link,
	}
}

// parseIdentityCreation reads the request and the project it creates the
// identity in.
func parseIdentityCreation(body map[string]any) (*identityCreation, error) {
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, &toolError{Code: "INVALID_REQUEST", Message: "the request body could not be read: " + err.Error()}
	}
	request := &v1pb.CreateWorkloadIdentityRequest{}
	if err := common.ProtojsonUnmarshaler.Unmarshal(encoded, request); err != nil {
		return nil, &toolError{Code: "INVALID_REQUEST", Message: "the request body is not a CreateWorkloadIdentityRequest: " + err.Error()}
	}
	parent := request.GetParent()
	projectID, err := common.GetProjectID(parent)
	if err != nil || projectID == "-" {
		return nil, &toolError{
			Code:       "UNSUPPORTED_CHANGE",
			Message:    fmt.Sprintf("administer_workspace creates a workload identity in a project, and the request's parent is %q", parent),
			Suggestion: `set parent to the project's name, such as "projects/hr"`,
		}
	}
	return &identityCreation{
		request:   request,
		projectID: projectID,
		email:     common.BuildWorkloadIdentityEmail(request.GetWorkloadIdentityId(), projectID),
	}, nil
}

// check refuses what the form could not state. The create refuses the rest,
// an identity ID it cannot keep among them, after the user confirms.
func (c *identityCreation) check(link string) error {
	if field := unlistedField(c.request.ProtoReflect(), "", identityRequestFields); field != "" {
		return &toolError{
			Code:       "FIELD_NOT_SUPPORTED",
			Message:    fmt.Sprintf("the request sets %s, which administer_workspace does not take", field),
			Suggestion: "send parent, workloadIdentityId and workloadIdentity with title and workloadIdentityConfig: providerType and subjectPattern only; the tool sets the issuer and the audience. Set up anything else signed in to the Bytebase console: " + link,
		}
	}
	config := c.config()
	issuer, ok := identityIssuers[config.GetProviderType()]
	if !ok {
		return &toolError{
			Code:       "UNSUPPORTED_CHANGE",
			Message:    fmt.Sprintf("administer_workspace creates identities for GitHub Actions and GitLab CI, and the request's provider is %s", config.GetProviderType()),
			Suggestion: "set workloadIdentityConfig.providerType to GITHUB or GITLAB, or set up another provider signed in to the Bytebase console: " + link,
		}
	}
	if sent := config.GetIssuerUrl(); sent != "" && sent != issuer {
		return &toolError{
			Code:       "UNSUPPORTED_CHANGE",
			Message:    fmt.Sprintf("the issuer %q is not %s, the issuer administer_workspace sets for %s", sent, issuer, config.GetProviderType()),
			Suggestion: "leave issuerUrl out; GitHub Enterprise Server and self-managed GitLab are set up signed in to the Bytebase console: " + link,
		}
	}
	if sent := config.GetAllowedAudiences(); len(sent) > 0 && !slices.Equal(sent, []string{identityAudience}) {
		return &toolError{
			Code:       "UNSUPPORTED_CHANGE",
			Message:    fmt.Sprintf("administer_workspace sets the audience %q, the one the GitOps workflows request, and the request sends %s", identityAudience, quoteAll(sent)),
			Suggestion: "leave allowedAudiences out, or set up another audience signed in to the Bytebase console: " + link,
		}
	}
	if _, ok := readIdentityRepository(config); !ok {
		return &toolError{
			Code:       "UNSUPPORTED_CHANGE",
			Message:    fmt.Sprintf("the subject pattern %q does not name one repository with every job in it, which is what administer_workspace creates an identity for", config.GetSubjectPattern()),
			Suggestion: `send "repo:OWNER/REPO:*" for GitHub, with "@OWNER_ID" after the owner when you know it, or "project_path:GROUP/PROJECT:*" for GitLab. A pattern for a branch, an environment, pull requests or every repository of an owner is set up signed in to the Bytebase console: ` + link,
		}
	}
	return nil
}

// fill sets what the tool chooses, after check has refused another choice: the
// provider's issuer, the audience, and a title for a request that has none, as
// the console does. It runs before the form and the digest, which state the
// request as filled.
func (c *identityCreation) fill() {
	config := c.config()
	config.IssuerUrl = identityIssuers[config.GetProviderType()]
	config.AllowedAudiences = []string{identityAudience}
	if identity := c.request.GetWorkloadIdentity(); strings.TrimSpace(identity.GetTitle()) == "" {
		identity.Title = c.request.GetWorkloadIdentityId()
	}
}

// identityForm builds the form that asks to create the identity: who signs in
// as it, and the role it gets.
func identityForm(ctx context.Context, c *identityCreation, link string) (*adminForm, error) {
	repository, _ := readIdentityRepository(c.config())
	needed := 0
	for _, layout := range identityLayouts(c, c.request.GetWorkloadIdentityId(), repository) {
		var form *adminForm
		if form, needed = fitLayout(ctx, layout); form != nil {
			return form, nil
		}
	}
	suggestion := "create it signed in to the Bytebase console: " + link
	if fitsALayout(ctx, identityLayouts(c, shortestID, repository)) {
		suggestion = "use a shorter identity ID, or " + suggestion
	}
	return nil, &toolError{
		Code:       "CHANGE_TOO_LONG",
		Message:    fmt.Sprintf("this workload identity needs %d lines, more than the %d one confirmation form shows, so no workload identity was created", needed, messageLines),
		Suggestion: suggestion,
	}
}

// identityLayouts are the layouts of the form that creates identityID, fullest
// first; the form is the first that fits. Each keeps the repository, which
// decides who signs in, and the rollouts without approval in the message. The
// role's name is in the message too, or leads the description.
func identityLayouts(c *identityCreation, identityID string, repository identityRepository) []formLayout {
	jobs := "GitLab CI"
	if repository.github {
		jobs = "GitHub Actions"
	}
	signsIn := fmt.Sprintf("Any %s job in %q signs in as it", jobs, repository.path)
	const unlimited = "the MCP access policy does not limit it"
	// The role holds no issue permission, so its rollouts carry no issue; a
	// release-backed plan needs none even where the project requires issue
	// approval (review.IssueRequiredForRollout).
	const rollsOut = "It can roll out without approval."
	role := fmt.Sprintf("Role: %s.", identityRoleTitle)
	question := fmt.Sprintf("Create workload identity %q in %q", identityID, c.projectID)
	// The lines under the question say what kind of identity it is, so a
	// question that needs a second row gives up the word for the repository's.
	dense := question
	if short := fmt.Sprintf("Create identity %q in %q", identityID, c.projectID); len(wrapMessageLine(short)) < len(wrapMessageLine(question)) {
		dense = short
	}
	return []formLayout{
		{question: question, changes: []formChange{{text: signsIn + ", and " + unlimited + "."}, {text: role + " " + rollsOut}}, description: identityDescription(c, repository, "", "")},
		{question: dense, changes: []formChange{{text: signsIn + "."}, {text: role + " " + rollsOut}}, description: identityDescription(c, repository, "", capitalize(unlimited)+".")},
		{question: dense, changes: []formChange{{text: signsIn + ". " + rollsOut}}, description: identityDescription(c, repository, role, capitalize(unlimited)+".")},
	}
}

// identityDescription is what the message leaves out. Fullscreen shows its
// first row only. lead, the role's name when the message has no room for it,
// comes first, and then what the pattern pins on GitHub. moved, the fixed text
// a layout takes out of the message, follows them.
func identityDescription(c *identityCreation, repository identityRepository, lead, moved string) string {
	var sb strings.Builder
	if lead != "" {
		sb.WriteString(lead + "\n")
	}
	if repository.github {
		var pins []string
		if repository.ownerID != "" {
			pins = append(pins, fmt.Sprintf("owner ID %q", repository.ownerID))
		}
		if repository.repoID != "" {
			pins = append(pins, fmt.Sprintf("repository ID %q", repository.repoID))
		}
		owner, _, _ := strings.Cut(repository.path, "/")
		if len(pins) == 0 {
			fmt.Fprintf(&sb, "The rule trusts the owner's name: if %q is renamed or deleted, whoever registers the name can sign in as it.\n", owner)
		} else {
			fmt.Fprintf(&sb, "The pattern pins %s, so a new account under a freed name cannot sign in as it.\n", strings.Join(pins, " and "))
		}
	}
	if moved != "" {
		sb.WriteString(moved + "\n")
	}
	// The role holds bb.taskRuns.create, which runs tasks in every environment.
	fmt.Fprintf(&sb, "Titled %q. It signs in as %s, and its role runs tasks in every environment of the project.", c.request.GetWorkloadIdentity().GetTitle(), c.email)
	return sb.String()
}
