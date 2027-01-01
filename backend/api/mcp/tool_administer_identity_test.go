package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2/connecthttp"
	"github.com/labstack/echo/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/config"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/store"
)

const (
	administerCreateIdentity = "WorkloadIdentityService/CreateWorkloadIdentity"
	journeyFourEmail         = "hr-migrations-ci@hr.workload.bytebase.com"
	journeyFourMember        = "workloadIdentity:" + journeyFourEmail
	journeyFourEtag          = "etag-1"
)

// journeyFourBody is journey 4's request as an agent writes it from the
// search_api note: camelCase, the provider by name, no issuer.
const journeyFourBody = `{
  "parent": "projects/hr",
  "workloadIdentityId": "hr-migrations-ci",
  "workloadIdentity": {
    "title": "HR migrations CI",
    "workloadIdentityConfig": {
      "providerType": "GITHUB",
      "allowedAudiences": ["bytebase"],
      "subjectPattern": "repo:example-org/hr-migrations:*"
    }
  }
}`

// journeyFourResult is what the entry returns once both writes are made.
const journeyFourResult = `Created: workload identity "` + journeyFourEmail + `" in project "hr", with the GitOps Service Agent role there. ` +
	"A workflow signs in with that email as BYTEBASE_WORKLOAD_IDENTITY: get the workflow files with get_gitops_workflow, or on the GitOps page.\n" +
	"GitOps: https://bb.example.com/projects/hr/gitops\n" +
	"Workload identities: https://bb.example.com/projects/hr/workload-identities"

// identityMock is the internal API behind the identity entry: the create, and
// the project's IAM policy the grant reads and writes, each write recorded with
// its confirmation.
type identityMock struct {
	mu sync.Mutex
	// createRefusal, grantRefusal and policyReadStatus, when set, are the HTTP
	// status the create, the grant or the policy read answers with.
	createRefusal    int
	grantNotRun      bool
	grantRefusal     int
	policyReadStatus int
	// policyReadFailsFrom is the first policy read, counted from 1, that answers
	// with policyReadStatus. Zero means every one.
	policyReadFailsFrom int
	// createFails and grantFails, when set, are how the create or the grant
	// fails without refusing, and readBackStatus the status a policy read after
	// a grant answers with.
	createFails    writeFailure
	grantFails     writeFailure
	readBackStatus int
	// release ends a write that runs past its caller's deadline.
	release     chan struct{}
	policy      *v1pb.IamPolicy
	creations   []approvalCall
	grants      []approvalCall
	policyReads int
	// grantChecks are the policies sent to check the grant before asking, and
	// grantCheckRefusal, when set, is why the grant would be refused.
	grantChecks       []*v1pb.IamPolicy
	grantCheckRefusal string
	serverCheck
}

// writeFailure is how the create or the grant fails: with a 5xx, or by running
// past the caller's deadline, before or after it stores the write.
type writeFailure int

const (
	fails500BeforeStore writeFailure = iota + 1
	fails500AfterStore
	timesOutBeforeStore
	timesOutAfterStore
)

func newIdentityMock() *identityMock {
	return &identityMock{policy: &v1pb.IamPolicy{
		Bindings: []*v1pb.Binding{{Role: "roles/projectOwner", Members: []string{"user:alice@example.com"}}},
		Etag:     journeyFourEtag,
	}, release: make(chan struct{})}
}

// fail answers as failure makes the write fail, calling store first when it
// fails after storing, and reports whether it failed.
func (m *identityMock) fail(failure writeFailure, refuse func(status int, code, message string), store func()) bool {
	switch failure {
	case fails500BeforeStore:
		refuse(http.StatusInternalServerError, "internal", "failed to begin transaction")
	case fails500AfterStore:
		store()
		refuse(http.StatusInternalServerError, "internal", "failed to commit transaction")
	case timesOutBeforeStore:
		m.runPastTheDeadline()
	case timesOutAfterStore:
		store()
		m.runPastTheDeadline()
	default:
		return false
	}
	return true
}

// runPastTheDeadline keeps the write running, without the lock, until the test
// releases it.
func (m *identityMock) runPastTheDeadline() {
	m.mu.Unlock()
	<-m.release
	m.mu.Lock()
}

// sentPolicy is the policy a grant's request sets.
func sentPolicy(call approvalCall) *v1pb.IamPolicy {
	encoded, _ := json.Marshal(call.body["policy"])
	policy := &v1pb.IamPolicy{}
	_ = common.ProtojsonUnmarshaler.Unmarshal(encoded, policy)
	return policy
}

func (m *identityMock) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	m.mu.Lock()
	defer m.mu.Unlock()
	refuse := func(status int, code, message string) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "message": message})
	}
	record := func() approvalCall {
		call := approvalCall{preview: auth.IsMCPFormPreview(r.Context())}
		_ = json.NewDecoder(r.Body).Decode(&call.body)
		if confirmed, ok := auth.MCPConfirmedDecisionFromContext(r.Context()); ok {
			call.confirmed = &confirmed
		}
		return call
	}
	switch r.URL.Path {
	case v1connect.WorkloadIdentityServiceCreateWorkloadIdentityProcedure:
		call := record()
		if m.answer(w, r, call.body) {
			return
		}
		m.creations = append(m.creations, call)
		if m.createRefusal != 0 {
			refuse(m.createRefusal, "already_exists", `workload identity with email "`+journeyFourEmail+`" already exists`)
			return
		}
		if m.fail(m.createFails, refuse, func() {}) {
			return
		}
		body, _ := protojson.Marshal(&v1pb.WorkloadIdentity{Name: common.FormatWorkloadIdentityEmail(journeyFourEmail), Email: journeyFourEmail})
		_, _ = w.Write(body)
	case v1connect.ProjectServiceGetIamPolicyProcedure:
		m.policyReads++
		if len(m.grants) > 0 && m.readBackStatus != 0 {
			refuse(m.readBackStatus, "internal", "the policy read failed")
			return
		}
		if m.policyReadStatus != 0 && m.policyReads >= m.policyReadFailsFrom {
			refuse(m.policyReadStatus, "permission_denied", "permission denied")
			return
		}
		body, _ := protojson.Marshal(m.policy)
		_, _ = w.Write(body)
	case v1connect.ProjectServiceSetIamPolicyProcedure:
		call := record()
		if call.preview {
			m.grantChecks = append(m.grantChecks, sentPolicy(call))
			if m.grantCheckRefusal != "" {
				refuse(http.StatusForbidden, "permission_denied", m.grantCheckRefusal)
				return
			}
			_ = connecthttp.NewErrorWriter().Write(w, r, auth.MCPChangeConfirmationRequired(&auth.MCPChange{Verb: "Save"}))
			return
		}
		m.grants = append(m.grants, call)
		if m.grantNotRun {
			w.Header().Set(auth.MCPNotRunHeader, "true")
			refuse(http.StatusInternalServerError, "internal", "the grant did not run")
			return
		}
		if m.grantRefusal != 0 {
			refuse(m.grantRefusal, "invalid_argument", "failed to validate expiration for binding roles/gitopsServiceAgent: the maximum role expiration requires a condition that ends the access")
			return
		}
		store := func() { m.policy = sentPolicy(call) }
		if m.fail(m.grantFails, refuse, store) {
			return
		}
		store()
		_, _ = w.Write([]byte(`{}`))
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (m *identityMock) calls() (creations, grants []approvalCall, policyReads int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]approvalCall(nil), m.creations...), append([]approvalCall(nil), m.grants...), m.policyReads
}

func connectToIdentityServer(t *testing.T, mock *identityMock, stores *testServerStore, opts *mcp.ClientOptions) (*Server, *mcp.ClientSession) {
	t.Helper()
	profile := &config.Profile{Mode: common.ReleaseModeDev, ExternalURL: "https://bb.example.com"}
	s, err := newServerWithStore(stores, profile, revalidationSecret, mock)
	require.NoError(t, err)
	e := echo.New()
	s.RegisterRoutes(e)
	ts := httptest.NewServer(e)
	t.Cleanup(ts.Close)
	token := mintMCPToken(t, "alice@example.com", "client-A", "ws-test", "mcp:read-write", time.Hour)
	return s, connectLegacy(t, ts.URL+mcpResourcePath, token, opts)
}

// identityBody is journey 4's request with edit applied to it and to its
// config, as decoded JSON.
func identityBody(t *testing.T, edit func(request, config map[string]any)) map[string]any {
	t.Helper()
	var body map[string]any
	require.NoError(t, json.Unmarshal([]byte(journeyFourBody), &body))
	if edit != nil {
		identity, ok := body["workloadIdentity"].(map[string]any)
		require.True(t, ok)
		config, ok := identity["workloadIdentityConfig"].(map[string]any)
		require.True(t, ok)
		edit(body, config)
	}
	return body
}

func identityParams(body map[string]any) *mcp.CallToolParams {
	return &mcp.CallToolParams{Arguments: map[string]any{"operationId": administerCreateIdentity, "body": body}}
}

// signedIdentityState is the request state the identity entry signs when it
// asks about body, as alice, at askedAt.
func signedIdentityState(t *testing.T, s *Server, body map[string]any, askedAt time.Time) string {
	t.Helper()
	change, err := parseIdentityCreation(body)
	require.NoError(t, err)
	change.fill()
	alice := withOAuth2ClientID(withUserEmail(withWorkspaceID(context.Background(), "ws-test"), "alice@example.com"), "client-A")
	form, err := identityForm(alice, change, "")
	require.NoError(t, err)
	return s.signConfirmationState(alice, change, adminFormDigest(form, change.request), askedAt)
}

func TestAdministerIdentityCreatesJourneyFoursIdentityWithItsRole(t *testing.T) {
	mock := newIdentityMock()
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	_, session := connectToIdentityServer(t, mock, newTestServerStore(), &mcp.ClientOptions{ElicitationHandler: user.handle})

	res := callAdminister(t, session, identityParams(identityBody(t, nil)))
	require.False(t, res.IsError, resultText(t, res))
	asked := user.lastParams(t)
	title, labels := choiceLabels(t, asked)
	require.Equal(t, "Action", title)
	require.Equal(t, []string{"Create identity", "Change it in chat"}, labels)
	require.Equal(t, strings.Join([]string{
		`Create workload identity "hr-migrations-ci" in "hr", as alice@example.com?`,
		`Any GitHub Actions job in "example-org/hr-migrations" signs in as it,`,
		`> and the MCP access policy does not limit it.`,
		`Role: GitOps Service Agent. It can roll out without approval.`,
	}, "\n"), asked.Message)
	for _, line := range strings.Split(asked.Message, "\n")[1:] {
		require.LessOrEqual(t, lineColumns(line), messageLineWidth, line)
	}
	require.Equal(t, strings.Join([]string{
		`The rule trusts the owner's name: if "example-org" is renamed or deleted, whoever registers the name can sign in as it.`,
		`Titled "HR migrations CI". It signs in as hr-migrations-ci@hr.workload.bytebase.com, and its role runs tasks in every environment of the project.`,
	}, "\n"), choiceDescription(t, asked))

	creations, grants, _ := mock.calls()
	require.Len(t, creations, 1)
	require.JSONEq(t, `{
		"parent": "projects/hr",
		"workloadIdentityId": "hr-migrations-ci",
		"workloadIdentity": {
			"title": "HR migrations CI",
			"workloadIdentityConfig": {
				"providerType": "GITHUB",
				"issuerUrl": "https://token.actions.githubusercontent.com",
				"allowedAudiences": ["bytebase"],
				"subjectPattern": "repo:example-org/hr-migrations:*"
			}
		}
	}`, jsonString(t, creations[0].body), "the tool sets the issuer")
	require.Equal(t, &auth.MCPConfirmedDecision{
		Procedure: v1connect.WorkloadIdentityServiceCreateWorkloadIdentityProcedure,
		Resource:  "workloadIdentities/" + journeyFourEmail,
		Actions:   []auth.MCPAction{auth.MCPActionManageServiceAccounts},
	}, creations[0].confirmed)

	require.Len(t, grants, 1)
	require.JSONEq(t, `{
		"resource": "projects/hr",
		"policy": {
			"bindings": [
				{"role": "roles/projectOwner", "members": ["user:alice@example.com"]},
				{"role": "roles/gitopsServiceAgent", "members": ["`+journeyFourMember+`"]}
			],
			"etag": "`+journeyFourEtag+`"
		}
	}`, jsonString(t, grants[0].body), "the grant adds the identity and keeps every stored binding, with the etag it read")
	require.Equal(t, &auth.MCPConfirmedDecision{Procedure: v1connect.ProjectServiceSetIamPolicyProcedure, Resource: "projects/hr", Actions: []auth.MCPAction{auth.MCPActionManageServiceAccounts}}, grants[0].confirmed)

	require.Equal(t, journeyFourResult, resultText(t, res))
	output, err := json.Marshal(res.StructuredContent)
	require.NoError(t, err)
	require.JSONEq(t, `{"operationId":"`+administerCreateIdentity+`","changed":true,
		"message":`+jsonString(t, journeyFourResult)+`,"link":"https://bb.example.com/projects/hr/gitops"}`, string(output))
}

func TestAdministerIdentityFitsTheOtherShapesInFourLines(t *testing.T) {
	for name, tc := range map[string]struct {
		edit func(request, config map[string]any)
		want []string
	}{
		"a longer path wraps once": {
			func(request, config map[string]any) {
				request["parent"], request["workloadIdentityId"] = "projects/data-platform", "analytics-pipeline-ci"
				config["subjectPattern"] = "repo:data-platform-org/analytics-migrations:*"
			},
			[]string{
				`Create workload identity "analytics-pipeline-ci" in "data-platform", as alice@example.com?`,
				`Any GitHub Actions job in "data-platform-org/analytics-migrations"`,
				`> signs in as it, and the MCP access policy does not limit it.`,
				`Role: GitOps Service Agent. It can roll out without approval.`,
			},
		},
		"a GitLab project in a subgroup": {
			func(_, config map[string]any) {
				config["providerType"], config["subjectPattern"] = "GITLAB", "project_path:acme/team/deploy:*"
			},
			[]string{
				`Create workload identity "hr-migrations-ci" in "hr", as alice@example.com?`,
				`Any GitLab CI job in "acme/team/deploy" signs in as it, and the MCP`,
				`> access policy does not limit it.`,
				`Role: GitOps Service Agent. It can roll out without approval.`,
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			user := &asker{answer: &mcp.ElicitResult{Action: "decline"}}
			_, session := connectToIdentityServer(t, newIdentityMock(), newTestServerStore(), &mcp.ClientOptions{ElicitationHandler: user.handle})
			callAdminister(t, session, identityParams(identityBody(t, tc.edit)))
			require.Equal(t, strings.Join(tc.want, "\n"), user.lastParams(t).Message)
		})
	}
}

func TestAdministerIdentityWarnsOfTheOwnersNameOnlyWithNeitherID(t *testing.T) {
	for pattern, firstLine := range map[string]string{
		"repo:example-org/hr-migrations:*":         `The rule trusts the owner's name: if "example-org" is renamed or deleted, whoever registers the name can sign in as it.`,
		"repo:example-org@111/hr-migrations:*":     `The pattern pins owner ID "111", so a new account under a freed name cannot sign in as it.`,
		"repo:example-org/hr-migrations@456:*":     `The pattern pins repository ID "456", so a new account under a freed name cannot sign in as it.`,
		"repo:example-org@111/hr-migrations@456:*": `The pattern pins owner ID "111" and repository ID "456", so a new account under a freed name cannot sign in as it.`,
		"project_path:example-org/hr-migrations:*": `Titled "HR migrations CI". It signs in as hr-migrations-ci@hr.workload.bytebase.com, and its role runs tasks in every environment of the project.`,
	} {
		t.Run(pattern, func(t *testing.T) {
			user := &asker{answer: &mcp.ElicitResult{Action: "decline"}}
			_, session := connectToIdentityServer(t, newIdentityMock(), newTestServerStore(), &mcp.ClientOptions{ElicitationHandler: user.handle})
			callAdminister(t, session, identityParams(identityBody(t, func(_, config map[string]any) {
				config["subjectPattern"] = pattern
				if strings.HasPrefix(pattern, "project_path:") {
					config["providerType"] = "GITLAB"
				}
			})))
			first, _, _ := strings.Cut(choiceDescription(t, user.lastParams(t)), "\n")
			require.Equal(t, firstLine, first)
		})
	}
}

func TestReadIdentityRepositoryNamesTheRepositoryAndItsIDs(t *testing.T) {
	github := v1pb.WorkloadIdentityConfig_GITHUB
	for pattern, want := range map[string]identityRepository{
		"repo:example-org/hr-migrations:*":         {github: true, path: "example-org/hr-migrations"},
		"repo:example-org@111/hr-migrations:*":     {github: true, path: "example-org/hr-migrations", ownerID: "111"},
		"repo:example-org/hr-migrations@456:*":     {github: true, path: "example-org/hr-migrations", repoID: "456"},
		"repo:example-org@111/hr-migrations@456:*": {github: true, path: "example-org/hr-migrations", ownerID: "111", repoID: "456"},
	} {
		got, ok := readIdentityRepository(&v1pb.WorkloadIdentityConfig{ProviderType: github, SubjectPattern: pattern})
		require.True(t, ok, pattern)
		require.Equal(t, want, got, pattern)
	}
	got, ok := readIdentityRepository(&v1pb.WorkloadIdentityConfig{ProviderType: v1pb.WorkloadIdentityConfig_GITLAB, SubjectPattern: "project_path:acme/team/deploy:*"})
	require.True(t, ok)
	require.Equal(t, identityRepository{path: "acme/team/deploy"}, got)
	for provider, pattern := range map[v1pb.WorkloadIdentityConfig_ProviderType]string{
		github:                             "project_path:acme/deploy:*",
		v1pb.WorkloadIdentityConfig_GITLAB: "repo:acme/deploy:*",
		v1pb.WorkloadIdentityConfig_OIDC:   "repo:example-org/hr-migrations:*",
		v1pb.WorkloadIdentityConfig_PROVIDER_TYPE_UNSPECIFIED: "repo:example-org/hr-migrations:*",
	} {
		_, ok := readIdentityRepository(&v1pb.WorkloadIdentityConfig{ProviderType: provider, SubjectPattern: pattern})
		require.False(t, ok, "%s %q", provider, pattern)
	}
}

func TestAdministerIdentityLeavesTheRestToTheGeneralForm(t *testing.T) {
	for name, edit := range map[string]func(request, config map[string]any){
		"another provider": func(_, config map[string]any) { config["providerType"] = "OIDC" },
		"no provider":      func(_, config map[string]any) { delete(config, "providerType") },
		"another issuer": func(_, config map[string]any) {
			config["issuerUrl"] = "https://ghe.example.com/_services/token"
		},
		"GitHub's issuer on GitLab": func(_, config map[string]any) {
			config["providerType"], config["subjectPattern"], config["issuerUrl"] = "GITLAB", "project_path:acme/deploy:*", "https://token.actions.githubusercontent.com"
		},
		"a key URL": func(_, config map[string]any) { config["jwksUrl"] = "https://keys.example.com/jwks" },
		"an email": func(request, _ map[string]any) {
			request["workloadIdentity"].(map[string]any)["email"] = journeyFourEmail
		},
		"another audience":     func(_, config map[string]any) { config["allowedAudiences"] = []any{"sts.amazonaws.com"} },
		"a second audience":    func(_, config map[string]any) { config["allowedAudiences"] = []any{"bytebase", "sts.amazonaws.com"} },
		"a workspace identity": func(request, _ map[string]any) { request["parent"] = "workspaces/ws-test" },
		"every project":        func(request, _ map[string]any) { request["parent"] = "projects/-" },
		"a branch pattern": func(_, config map[string]any) {
			config["subjectPattern"] = "repo:example-org/hr-migrations:ref:refs/heads/main"
		},
		"every repository": func(_, config map[string]any) { config["subjectPattern"] = "repo:example-org/*" },
	} {
		t.Run(name, func(t *testing.T) {
			mock := newIdentityMock()
			mock.handsOver = true
			user := &asker{answer: confirmAnswer(confirmChoiceApply)}
			_, session := connectToIdentityServer(t, mock, newTestServerStore(), &mcp.ClientOptions{ElicitationHandler: user.handle})
			body := identityBody(t, edit)
			res := callAdminister(t, session, identityParams(body))
			creations, grants, _ := mock.calls()
			requireHandedOver(t, res, user, creations, body)
			require.Empty(t, grants, "no role is granted")
		})
	}
}

func TestAdministerIdentityRefusesBeforeAsking(t *testing.T) {
	for name, tc := range map[string]struct {
		edit func(request, config map[string]any)
		code string
		// words are the refusal's own, for the cases whose code another check
		// shares.
		words string
	}{
		"a path too long to fit": {func(_, config map[string]any) {
			config["subjectPattern"] = "repo:" + strings.Repeat("o", 39) + "/" + strings.Repeat("r", 100) + ":*"
		}, "CHANGE_TOO_LONG", "this workload identity needs 5 lines"},
		"an unknown request body": {func(request, _ map[string]any) { request["parent"] = 7 }, "INVALID_REQUEST", ""},
	} {
		t.Run(name, func(t *testing.T) {
			mock := newIdentityMock()
			user := &asker{answer: confirmAnswer(confirmChoiceApply)}
			_, session := connectToIdentityServer(t, mock, newTestServerStore(), &mcp.ClientOptions{ElicitationHandler: user.handle})
			refusal := resultToolError(t, callAdminister(t, session, identityParams(identityBody(t, tc.edit))))
			require.Equal(t, tc.code, refusal.Code, refusal.Message)
			if tc.words != "" {
				require.Contains(t, refusal.Message, tc.words)
			}
			require.Zero(t, user.asked.Load(), "no form may be sent")
			creations, grants, _ := mock.calls()
			require.Empty(t, creations)
			require.Empty(t, grants)
		})
	}
}

// The form promises a role, so it is asked only if both writes can be made.
func TestAdministerIdentityChecksTheGrantBeforeAsking(t *testing.T) {
	for name, tc := range map[string]struct {
		mock *identityMock
		says string
	}{
		"the grant would be refused": {&identityMock{policy: &v1pb.IamPolicy{}, grantCheckRefusal: "permission denied: bb.projects.setIamPolicy"}, "bb.projects.setIamPolicy"},
		"the policy cannot be read":  {&identityMock{policyReadStatus: http.StatusForbidden}, "IAM policy could not be read"},
	} {
		user := &asker{answer: confirmAnswer(confirmChoiceApply)}
		_, session := connectToIdentityServer(t, tc.mock, newTestServerStore(), &mcp.ClientOptions{ElicitationHandler: user.handle})
		res := callAdminister(t, session, identityParams(identityBody(t, nil)))
		require.True(t, res.IsError, name)
		require.Contains(t, resultToolError(t, res).Message, "no workload identity was created", name)
		require.Contains(t, resultToolError(t, res).Message, tc.says, name)
		require.Zero(t, user.asked.Load(), name)
		creations, _, _ := tc.mock.calls()
		require.Empty(t, creations, name)
	}

	mock := newIdentityMock()
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	_, session := connectToIdentityServer(t, mock, newTestServerStore(), &mcp.ClientOptions{ElicitationHandler: user.handle})
	res := callAdminister(t, session, identityParams(identityBody(t, nil)))
	require.False(t, res.IsError, resultText(t, res))
	_, grants, _ := mock.calls()
	require.Len(t, grants, 1)
	require.Len(t, mock.grantChecks, 2, "before asking and before the create")
	for _, checked := range mock.grantChecks {
		require.True(t, proto.Equal(sentPolicy(grants[0]), checked), "the grant is checked as it is made")
	}
}

// A shorter identity ID is advised only when one gets a form. The question's
// rows alone do not tell: the repository's line needs rows too.
func TestAdministerIdentityOffersAShorterIDOnlyWhenOneFits(t *testing.T) {
	repository := func(path int) string {
		return "repo:" + strings.Repeat("o", 39) + "/" + strings.Repeat("r", path-40) + ":*"
	}
	for name, tc := range map[string]struct {
		parent, id, pattern string
		shorter             bool
	}{
		"an ID too long for its project":                      {"projects/hr", strings.Repeat("a", 63), repository(100), true},
		"a project ID that leaves no room":                    {"projects/" + strings.Repeat("p", 63), "a", repository(100), false},
		"two IDs that take the question to two rows together": {"projects/" + strings.Repeat("p", 63), strings.Repeat("a", 63), "repo:example-org/hr-migrations:*", true},
		"a repository path too long with any ID":              {"projects/hr", strings.Repeat("a", 63), repository(140), false},
	} {
		t.Run(name, func(t *testing.T) {
			mock := newIdentityMock()
			user := &asker{answer: &mcp.ElicitResult{Action: "decline"}}
			_, session := connectToIdentityServer(t, mock, newTestServerStore(), &mcp.ClientOptions{ElicitationHandler: user.handle})
			refusal := resultToolError(t, callAdminister(t, session, identityParams(identityBody(t, func(request, config map[string]any) {
				request["parent"], request["workloadIdentityId"] = tc.parent, tc.id
				config["subjectPattern"] = tc.pattern
			}))))
			require.Equal(t, "CHANGE_TOO_LONG", refusal.Code)
			require.Equal(t, tc.shorter, strings.HasPrefix(refusal.Suggestion, "use a shorter identity ID"), refusal.Suggestion)
			require.Zero(t, user.asked.Load())
		})
	}
}

// The repository decides who signs in, so it stays in the message. What moves
// under the choice is text every identity's form carries.
func TestAdministerIdentityFitsOrdinaryRepositoryPaths(t *testing.T) {
	const policy = "The MCP access policy does not limit it."
	for name, tc := range map[string]struct {
		edit    func(request, config map[string]any)
		message []string
		lead    string
		moved   string
	}{
		"a question of 70 columns": {
			edit: func(request, _ map[string]any) { request["workloadIdentityId"] = strings.Repeat("a", 34) },
			message: []string{
				`Create workload identity "` + strings.Repeat("a", 34) + `" in "hr", as alice@example.com?`,
				`Any GitHub Actions job in "example-org/hr-migrations" signs in as it,`,
				`> and the MCP access policy does not limit it.`,
				`Role: GitOps Service Agent. It can roll out without approval.`,
			},
		},
		"a GitHub path of 47": {
			edit: func(_, config map[string]any) {
				config["subjectPattern"] = "repo:acme-corp/payments-platform-database-migrations:*"
			},
			message: []string{
				`Create workload identity "hr-migrations-ci" in "hr", as alice@example.com?`,
				`Any GitHub Actions job in "acme-corp/payments-platform-database-migrat`,
				`>ions" signs in as it, and the MCP access policy does not limit it.`,
				`Role: GitOps Service Agent. It can roll out without approval.`,
			},
		},
		"a GitHub path of 57 moves the policy sentence": {
			edit: func(_, config map[string]any) {
				config["subjectPattern"] = "repo:acme-financial-services/payments-ledger-schema-migrations:*"
			},
			message: []string{
				`Create workload identity "hr-migrations-ci" in "hr", as alice@example.com?`,
				`Any GitHub Actions job in "acme-financial-services/payments-ledger-`,
				`>schema-migrations" signs in as it.`,
				`Role: GitOps Service Agent. It can roll out without approval.`,
			},
			moved: policy,
		},
		"a nested GitLab path of 80 moves the policy sentence": {
			edit: func(_, config map[string]any) {
				config["providerType"] = "GITLAB"
				config["subjectPattern"] = "project_path:acme-financial-services/platform-engineering/data/payments-ledger/schema-migrations:*"
			},
			message: []string{
				`Create workload identity "hr-migrations-ci" in "hr", as alice@example.com?`,
				`Any GitLab CI job in "acme-financial-services/platform-engineering/`,
				`>data/payments-ledger/schema-migrations" signs in as it.`,
				`Role: GitOps Service Agent. It can roll out without approval.`,
			},
			moved: policy,
		},
		// The lines under the question say what kind of identity it is, so a
		// question that needs a second row gives up the word.
		"two long IDs shorten the question": {
			edit: func(request, config map[string]any) {
				request["parent"], request["workloadIdentityId"] = "projects/payments-platform", "payments-migrations-ci"
				config["subjectPattern"] = "repo:acme-corp/payments-platform-database-migrations:*"
			},
			message: []string{
				`Create identity "payments-migrations-ci" in "payments-platform", as alice@example.com?`,
				`Any GitHub Actions job in`,
				`> "acme-corp/payments-platform-database-migrations" signs in as it.`,
				`Role: GitOps Service Agent. It can roll out without approval.`,
			},
			moved: policy,
		},
		"two long IDs and a nested GitLab path of 80": {
			edit: func(request, config map[string]any) {
				request["parent"], request["workloadIdentityId"] = "projects/payments-platform", "payments-migrations-ci"
				config["providerType"] = "GITLAB"
				config["subjectPattern"] = "project_path:acme-financial-services/platform-engineering/data/payments-ledger/schema-migrations:*"
			},
			message: []string{
				`Create identity "payments-migrations-ci" in "payments-platform", as alice@example.com?`,
				`Any GitLab CI job in "acme-financial-services/platform-engineering/`,
				`>data/payments-ledger/schema-migrations" signs in as it.`,
				`Role: GitOps Service Agent. It can roll out without approval.`,
			},
			moved: policy,
		},
		"two IDs that still need a second row move the role's name to the row fullscreen shows": {
			edit: func(request, config map[string]any) {
				request["parent"], request["workloadIdentityId"] = "projects/payments-platform-production", "payments-ledger-migrations-ci"
				config["subjectPattern"] = "repo:acme-corp/payments-platform-database-migrations:*"
			},
			message: []string{
				`Create workload identity "payments-ledger-migrations-ci" in`,
				`> "payments-platform-production", as alice@example.com?`,
				`Any GitHub Actions job in "acme-corp/payments-platform-database-`,
				`>migrations" signs in as it. It can roll out without approval.`,
			},
			lead:  "Role: GitOps Service Agent.",
			moved: policy,
		},
	} {
		t.Run(name, func(t *testing.T) {
			user := &asker{answer: &mcp.ElicitResult{Action: "decline"}}
			_, session := connectToIdentityServer(t, newIdentityMock(), newTestServerStore(), &mcp.ClientOptions{ElicitationHandler: user.handle})
			res := callAdminister(t, session, identityParams(identityBody(t, tc.edit)))
			require.False(t, res.IsError, resultText(t, res))
			asked := user.lastParams(t)
			require.Equal(t, tc.message, strings.Split(asked.Message, "\n"))
			description := strings.Split(choiceDescription(t, asked), "\n")
			require.True(t, strings.HasPrefix(description[len(description)-1], "Titled "), "%q", description)
			// The role's name is in the message, or on the description's first
			// row, which fullscreen shows.
			require.Equal(t, tc.lead == "", strings.Contains(asked.Message, "GitOps Service Agent"), asked.Message)
			require.Equal(t, tc.lead != "", strings.Contains(description[0], "GitOps Service Agent"), "%q", description)
			if tc.lead != "" {
				require.Equal(t, tc.lead, description[0])
			}
			if tc.moved == "" {
				require.NotContains(t, choiceDescription(t, asked), policy)
				return
			}
			require.Equal(t, tc.moved, description[len(description)-2], "what moves follows what the pattern pins and leads the rest")
		})
	}
}

// The server, which has checked the policy, the project and the permission, tells
// that the role cannot be granted, before the form and once more before the create.
func TestAdministerIdentityRefusesAWorkspaceThatLimitsRoleExpiry(t *testing.T) {
	w := newAdministration(t)
	limit := func(maximum *durationpb.Duration) {
		_, err := w.stores.UpsertSetting(context.Background(), &store.SettingMessage{Name: storepb.SettingName_WORKSPACE_PROFILE, Workspace: "ws-test", Value: &storepb.WorkspaceProfileSetting{MaximumRoleExpiration: maximum}})
		require.NoError(t, err)
	}
	refused := func(user *asker) string {
		res := w.administer(t, user, administerCreateIdentity, identityBody(t, nil))
		require.True(t, res.IsError, resultText(t, res))
		require.Equal(t, "0", w.one(t, `SELECT count(*) FROM workload_identity`))
		require.Contains(t, resultText(t, res), "no workload identity was created")
		return resultText(t, res)
	}
	const says = "the maximum role expiration requires a condition that ends the access"

	limit(durationpb.New(90 * 24 * time.Hour))
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	text := refused(user)
	require.Contains(t, text, says)
	require.Contains(t, text, "GitOps Service Agent")
	require.Contains(t, text, "https://bb.example.com/projects/hr/workload-identities")
	require.Zero(t, user.asked.Load(), "no form may promise a role the grant cannot make")

	limit(nil)
	user = &asker{answer: confirmAnswer(confirmChoiceApply), whileAsked: func() { limit(durationpb.New(90 * 24 * time.Hour)) }}
	require.Contains(t, refused(user), says)
	require.Equal(t, int32(1), user.asked.Load())

	// Whoever may not create an identity is not told about the limit.
	w.token = mintMCPToken(t, "bob@example.com", "client-A", "ws-test", "mcp:read-write", time.Hour)
	require.NotContains(t, refused(&asker{answer: confirmAnswer(confirmChoiceApply)}), "expir")
}

func TestAdministerIdentityChangesNothingUnlessApplied(t *testing.T) {
	for name, tc := range map[string]struct {
		answer *mcp.ElicitResult
		want   string
	}{
		"declined":        {&mcp.ElicitResult{Action: "decline"}, "Not changed: the user declined, so no workload identity was created. Do not retry unless the user asks."},
		"cancelled":       {&mcp.ElicitResult{Action: "cancel"}, "Not changed: the user cancelled, so no workload identity was created. Do not retry unless the user asks."},
		"changed in chat": {confirmAnswer(confirmChoiceChange), "Not changed: the user wants to change this request. Ask them what to change, then call administer_workspace with the revised request."},
	} {
		t.Run(name, func(t *testing.T) {
			mock := newIdentityMock()
			_, session := connectToIdentityServer(t, mock, newTestServerStore(), &mcp.ClientOptions{ElicitationHandler: (&asker{answer: tc.answer}).handle})
			res := callAdminister(t, session, identityParams(identityBody(t, nil)))
			require.Equal(t, tc.want, resultText(t, res))
			creations, grants, _ := mock.calls()
			require.Empty(t, creations)
			require.Empty(t, grants)
		})
	}
}

func TestAdministerIdentityChangesNothingForAnAnswerWithNoChoice(t *testing.T) {
	mock := newIdentityMock()
	s, session := connectToIdentityServer(t, mock, newTestServerStore(), &mcp.ClientOptions{ElicitationHandler: (&asker{}).handle})
	body := identityBody(t, nil)
	params := identityParams(body)
	params.InputResponses = mcp.InputResponseMap{confirmDecisionRequestID: &mcp.ElicitResult{Action: "accept", Content: map[string]any{}}}
	params.RequestState = signedIdentityState(t, s, body, time.Now())
	res := callAdminister(t, session, params)
	require.Equal(t, "Not changed: the answer chose none of the form's choices, so no workload identity was created. Do not retry unless the user asks.", resultText(t, res))
	creations, _, _ := mock.calls()
	require.Empty(t, creations)
}

func TestAdministerIdentityRefusesAnAnswerToAnotherRequest(t *testing.T) {
	mock := newIdentityMock()
	s, session := connectToIdentityServer(t, mock, newTestServerStore(), &mcp.ClientOptions{ElicitationHandler: (&asker{}).handle})
	state := signedIdentityState(t, s, identityBody(t, nil), time.Now())
	// The answer comes back with another repository.
	params := identityParams(identityBody(t, func(_, config map[string]any) { config["subjectPattern"] = "repo:example-org/payroll:*" }))
	params.InputResponses = mcp.InputResponseMap{confirmDecisionRequestID: confirmAnswer(confirmChoiceApply)}
	params.RequestState = state
	refusal := resultToolError(t, callAdminister(t, session, params))
	require.Equal(t, "STALE_CONFIRMATION", refusal.Code)
	require.Contains(t, refusal.Message, "so no workload identity was created")
	require.Equal(t, creationSubject{}.reread(), refusal.Suggestion)
	creations, _, _ := mock.calls()
	require.Empty(t, creations)
}

// An answer is acted on only for the request it was asked about, so a request
// signed with another owner ID is refused, and the one asked about is created.
func TestAdministerIdentityRefusesAnAnswerOverAnotherOwnerID(t *testing.T) {
	pinned := func(id string) map[string]any {
		return identityBody(t, func(_, config map[string]any) {
			config["subjectPattern"] = "repo:example-org@" + id + "/hr-migrations:*"
		})
	}
	t.Run("another owner ID", func(t *testing.T) {
		mock := newIdentityMock()
		s, session := connectToIdentityServer(t, mock, newTestServerStore(), &mcp.ClientOptions{ElicitationHandler: (&asker{}).handle})
		params := identityParams(pinned("999"))
		params.InputResponses = mcp.InputResponseMap{confirmDecisionRequestID: confirmAnswer(confirmChoiceApply)}
		params.RequestState = signedIdentityState(t, s, pinned("111"), time.Now())
		require.Equal(t, "STALE_CONFIRMATION", resultToolError(t, callAdminister(t, session, params)).Code)
		creations, _, _ := mock.calls()
		require.Empty(t, creations)
	})
	t.Run("the same request", func(t *testing.T) {
		mock := newIdentityMock()
		s, session := connectToIdentityServer(t, mock, newTestServerStore(), &mcp.ClientOptions{ElicitationHandler: (&asker{}).handle})
		params := identityParams(pinned("111"))
		params.InputResponses = mcp.InputResponseMap{confirmDecisionRequestID: confirmAnswer(confirmChoiceApply)}
		params.RequestState = signedIdentityState(t, s, pinned("111"), time.Now())
		res := callAdminister(t, session, params)
		require.False(t, res.IsError, resultText(t, res))
		creations, _, _ := mock.calls()
		require.Len(t, creations, 1)
	})
}

func TestAdministerIdentityCreatesAGitLabIdentityWithGitLabsIssuer(t *testing.T) {
	mock := newIdentityMock()
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	_, session := connectToIdentityServer(t, mock, newTestServerStore(), &mcp.ClientOptions{ElicitationHandler: user.handle})
	res := callAdminister(t, session, identityParams(identityBody(t, func(_, config map[string]any) {
		config["providerType"], config["subjectPattern"] = "GITLAB", "project_path:acme/team/deploy:*"
	})))
	require.False(t, res.IsError, resultText(t, res))
	creations, grants, _ := mock.calls()
	require.Len(t, creations, 1)
	require.Len(t, grants, 1)
	identity, ok := creations[0].body["workloadIdentity"].(map[string]any)
	require.True(t, ok)
	config, ok := identity["workloadIdentityConfig"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "https://gitlab.com", config["issuerUrl"])
	require.Equal(t, []any{"bytebase"}, config["allowedAudiences"])
	require.Equal(t, "project_path:acme/team/deploy:*", config["subjectPattern"])
	require.Equal(t, journeyFourResult, resultText(t, res), "a GitLab identity's result names no GitHub-only change")
}

func TestAdministerIdentityCreatesNothingWhenItCanNoLongerGrantTheRole(t *testing.T) {
	const reads = storepb.MCPSetting_Customized_READ_POLICIES
	var rows atomic.Pointer[[]auth.MCPRow]
	stores, without, mock := newCustomizedStore(), newCustomizedStore(reads).rows, newIdentityMock()
	rows.Store(&stores.rows)
	stores.rowsNow = func() []auth.MCPRow { return *rows.Load() }
	user := &asker{answer: confirmAnswer(confirmChoiceApply), whileAsked: func() { rows.Store(&without) }}
	_, gated, session := connectToGatedServer(t, mock, stores, user)
	res := callAdminister(t, session, identityParams(identityBody(t, nil)))
	require.Equal(t, int32(1), user.asked.Load(), resultText(t, res))
	require.Equal(t, "PERMISSION_DENIED", resultToolError(t, res).Code)
	require.Contains(t, resultText(t, res), "no workload identity was created")
	require.Contains(t, resultText(t, res), auth.MCPRowLabel(reads))
	require.Zero(t, gated.attempted.Load())
}

func TestAdministerIdentityRefusesAnExpiredAnswer(t *testing.T) {
	mock := newIdentityMock()
	s, session := connectToIdentityServer(t, mock, newTestServerStore(), &mcp.ClientOptions{ElicitationHandler: (&asker{}).handle})
	body := identityBody(t, nil)
	params := identityParams(body)
	params.InputResponses = mcp.InputResponseMap{confirmDecisionRequestID: confirmAnswer(confirmChoiceApply)}
	params.RequestState = signedIdentityState(t, s, body, time.Now().Add(-confirmationLifetime-time.Minute))
	res := callAdminister(t, session, params)
	require.True(t, res.IsError, resultText(t, res))
	require.Contains(t, resultText(t, res), "the user was asked more than 10 minutes ago")
	creations, _, _ := mock.calls()
	require.Empty(t, creations)
}

func TestAdministerIdentityRefusesAClientThatCannotConfirm(t *testing.T) {
	mock := newIdentityMock()
	_, session := connectToIdentityServer(t, mock, newTestServerStore(), nil)
	refusal := resultToolError(t, callAdminister(t, session, identityParams(identityBody(t, nil))))
	require.Equal(t, "CONFIRMATION_UNAVAILABLE", refusal.Code)
	require.Contains(t, refusal.Suggestion, "https://bb.example.com/projects/hr/workload-identities")
	creations, _, _ := mock.calls()
	require.Empty(t, creations)
}

func TestAdministerIdentityGrantsOnTheBindingWithNoCondition(t *testing.T) {
	expiring := &expr.Expr{Expression: `request.time < timestamp("2027-01-01T00:00:00Z")`}
	for name, tc := range map[string]struct {
		stored, want []*v1pb.Binding
	}{
		"joins the role's binding with no condition": {
			stored: []*v1pb.Binding{{Role: identityRole, Members: []string{"user:bot@example.com"}}},
			want:   []*v1pb.Binding{{Role: identityRole, Members: []string{"user:bot@example.com", journeyFourMember}}},
		},
		"leaves a binding with a condition alone": {
			stored: []*v1pb.Binding{{Role: identityRole, Members: []string{"user:bot@example.com"}, Condition: expiring}},
			want: []*v1pb.Binding{
				{Role: identityRole, Members: []string{"user:bot@example.com"}, Condition: expiring},
				{Role: identityRole, Members: []string{journeyFourMember}},
			},
		},
		"adds no member twice": {
			stored: []*v1pb.Binding{{Role: identityRole, Members: []string{journeyFourMember}}},
			want:   []*v1pb.Binding{{Role: identityRole, Members: []string{journeyFourMember}}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			policy := &v1pb.IamPolicy{Bindings: tc.stored}
			addToRole(policy, identityRole, journeyFourMember)
			require.JSONEq(t, mustProtoJSON(t, &v1pb.IamPolicy{Bindings: tc.want}), mustProtoJSON(t, policy))
		})
	}
}

func mustProtoJSON(t *testing.T, policy *v1pb.IamPolicy) string {
	t.Helper()
	encoded, err := protojson.Marshal(policy)
	require.NoError(t, err)
	return string(encoded)
}

func TestAdministerIdentityGrantsNothingWhenTheCreateIsRefused(t *testing.T) {
	mock := newIdentityMock()
	mock.createRefusal = http.StatusConflict
	_, session := connectToIdentityServer(t, mock, newTestServerStore(), &mcp.ClientOptions{ElicitationHandler: (&asker{answer: confirmAnswer(confirmChoiceApply)}).handle})
	res := callAdminister(t, session, identityParams(identityBody(t, nil)))
	require.True(t, res.IsError)
	require.Equal(t, `failed to create the workload identity: HTTP 409: workload identity with email "`+journeyFourEmail+`" already exists`, resultText(t, res))
	_, grants, policyReads := mock.calls()
	require.Empty(t, grants)
	require.Equal(t, 2, policyReads, "the policy is read before asking and before the create, and not again")
}

func TestAdministerIdentityReportsARoleItCouldNotGrant(t *testing.T) {
	for name, tc := range map[string]struct {
		refuse func(*identityMock)
		reason string
		grants int
	}{
		"the grant is refused":  {func(m *identityMock) { m.grantRefusal = http.StatusBadRequest }, "the maximum role expiration requires a condition that ends the access", 1},
		"the grant did not run": {func(m *identityMock) { m.grantNotRun = true }, "HTTP 500: the grant did not run", 1},
		"the policy cannot be read by then": {func(m *identityMock) { m.policyReadStatus, m.policyReadFailsFrom = http.StatusForbidden, 3 },
			"the project's IAM policy could not be read: HTTP 403: permission denied", 0},
	} {
		t.Run(name, func(t *testing.T) {
			mock := newIdentityMock()
			tc.refuse(mock)
			_, session := connectToIdentityServer(t, mock, newTestServerStore(), &mcp.ClientOptions{ElicitationHandler: (&asker{answer: confirmAnswer(confirmChoiceApply)}).handle})
			res := callAdminister(t, session, identityParams(identityBody(t, nil)))
			require.False(t, res.IsError, "the identity was created, so the result is not a refusal")
			text := resultText(t, res)
			require.True(t, strings.HasPrefix(text, `Created workload identity "`+journeyFourEmail+`" in project "hr", but Bytebase did not grant it the GitOps Service Agent role: `), text)
			require.Contains(t, text, tc.reason)
			require.Contains(t, text, "It can sign in, and it does not have that role until it is granted signed in to the console.")
			require.True(t, strings.HasSuffix(text, "\nMembers: https://bb.example.com/projects/hr/members\n"+
				"Workload identities: https://bb.example.com/projects/hr/workload-identities"), text)
			output, err := json.Marshal(res.StructuredContent)
			require.NoError(t, err)
			require.Contains(t, string(output), `"changed":true`)
			_, grants, policyReads := mock.calls()
			require.Len(t, grants, tc.grants)
			require.Equal(t, 3, policyReads, "a refused grant and a failed read are not read back")
		})
	}
}

func TestAdministerIdentityReportsACreateItCannotConfirm(t *testing.T) {
	for name, failure := range map[string]writeFailure{
		"a timeout after the store": timesOutAfterStore,
		"a 5xx":                     fails500BeforeStore,
	} {
		t.Run(name, func(t *testing.T) {
			mock := newIdentityMock()
			mock.createFails = failure
			s, session := connectToIdentityServer(t, mock, newTestServerStore(), &mcp.ClientOptions{ElicitationHandler: (&asker{answer: confirmAnswer(confirmChoiceApply)}).handle})
			s.internalAPITimeoutOverride = 200 * time.Millisecond
			// Registered last, so it runs first and ends a create still running.
			t.Cleanup(func() { close(mock.release) })

			res := callAdminister(t, session, identityParams(identityBody(t, nil)))
			refusal := resultToolError(t, res)
			require.Equal(t, "CREATE_UNCONFIRMED", refusal.Code)
			require.Contains(t, refusal.Message, `Bytebase could not confirm whether workload identity "`+journeyFourEmail+`" was created`)
			require.Equal(t, "check the workload identities page before trying again, since creating it under another ID makes a second identity for the same repository: "+
				"https://bb.example.com/projects/hr/workload-identities. If it is there, grant it the GitOps Service Agent role on the members page: "+
				"https://bb.example.com/projects/hr/members", refusal.Suggestion)
			_, grants, policyReads := mock.calls()
			require.Empty(t, grants)
			require.Equal(t, 2, policyReads, "the policy is read before asking and before the create, and not again")
		})
	}
}

func TestAdministerIdentityReadsBackAGrantThatDidNotFinish(t *testing.T) {
	unconfirmed := `Created workload identity "` + journeyFourEmail + `" in project "hr", but Bytebase could not confirm whether it has the GitOps Service Agent role: `
	for name, tc := range map[string]struct {
		fails          writeFailure
		readBackStatus int
		// heldExpired puts the identity in an expired binding of the role before
		// the create, as the policy accepts for an identity that does not exist.
		heldExpired bool
		// want is the whole result when the read holds the grant, and wantPrefix
		// the start of the result otherwise.
		want, wantPrefix string
	}{
		"a read that holds the grant, after a timeout with the grant still running": {fails: timesOutAfterStore, want: journeyFourResult},
		"a read that holds the grant, after a 5xx":                                  {fails: fails500AfterStore, want: journeyFourResult},
		"a read without the grant, after a 5xx":                                     {fails: fails500BeforeStore, wantPrefix: unconfirmed + "HTTP 500: failed to begin transaction. "},
		"a read without the grant, after a timeout":                                 {fails: timesOutBeforeStore, wantPrefix: unconfirmed + "HTTP 504: the server did not answer: context deadline exceeded. "},
		"a read that holds the identity only in an expired binding of the role": {
			fails: fails500BeforeStore, heldExpired: true, wantPrefix: unconfirmed + "HTTP 500: failed to begin transaction. ",
		},
		"a read that fails": {fails: fails500AfterStore, readBackStatus: http.StatusInternalServerError, wantPrefix: unconfirmed + "HTTP 500: failed to commit transaction. "},
	} {
		t.Run(name, func(t *testing.T) {
			mock := newIdentityMock()
			mock.grantFails = tc.fails
			mock.readBackStatus = tc.readBackStatus
			if tc.heldExpired {
				mock.policy.Bindings = append(mock.policy.Bindings, &v1pb.Binding{
					Role:      "roles/gitopsServiceAgent",
					Members:   []string{journeyFourMember},
					Condition: &expr.Expr{Expression: `request.time < timestamp("2026-01-01T00:00:00Z")`},
				})
			}
			s, session := connectToIdentityServer(t, mock, newTestServerStore(), &mcp.ClientOptions{ElicitationHandler: (&asker{answer: confirmAnswer(confirmChoiceApply)}).handle})
			s.internalAPITimeoutOverride = 200 * time.Millisecond
			// Registered last, so it runs first and ends a grant still running.
			t.Cleanup(func() { close(mock.release) })

			res := callAdminister(t, session, identityParams(identityBody(t, nil)))
			require.False(t, res.IsError, "the identity was created, so the result is not a refusal: %s", resultText(t, res))
			_, grants, policyReads := mock.calls()
			require.Len(t, grants, 1)
			require.Equal(t, 4, policyReads, "the policy is read before asking, before the create, before the grant and once after it")
			text := resultText(t, res)
			if tc.want != "" {
				require.Equal(t, tc.want, text)
				return
			}
			require.True(t, strings.HasPrefix(text, tc.wantPrefix), text)
			require.Contains(t, text, ". It can sign in. If the members page does not list it with that role, grant the role there, signed in to the console.")
			require.True(t, strings.HasSuffix(text, "\nMembers: https://bb.example.com/projects/hr/members\n"+
				"Workload identities: https://bb.example.com/projects/hr/workload-identities"), text)
			output, err := json.Marshal(res.StructuredContent)
			require.NoError(t, err)
			require.Contains(t, string(output), `"changed":true`)
		})
	}
}

func TestAdministerIdentityClassifiesEveryRequestField(t *testing.T) {
	refused := map[string]bool{
		"workload_identity.name":                              true,
		"workload_identity.state":                             true,
		"workload_identity.email":                             true,
		"workload_identity.create_time":                       true,
		"workload_identity.workload_identity_config.jwks_url": true,
	}
	requireEveryFieldClassified(t, (&v1pb.CreateWorkloadIdentityRequest{}).ProtoReflect().Descriptor(), "", auth.MCPIdentityFields, refused)
}

func TestAdministerIdentitySetsTheAudienceAndATitleItWasNotSent(t *testing.T) {
	mock := newIdentityMock()
	_, session := connectToIdentityServer(t, mock, newTestServerStore(), &mcp.ClientOptions{ElicitationHandler: (&asker{answer: confirmAnswer(confirmChoiceApply)}).handle})
	res := callAdminister(t, session, identityParams(identityBody(t, func(request, config map[string]any) {
		delete(config, "allowedAudiences")
		request["workloadIdentity"].(map[string]any)["title"] = " "
	})))
	require.False(t, res.IsError, resultText(t, res))
	creations, _, _ := mock.calls()
	require.Len(t, creations, 1)
	identity, ok := creations[0].body["workloadIdentity"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "hr-migrations-ci", identity["title"], "a blank title takes the ID, as the console does")
	config, ok := identity["workloadIdentityConfig"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, []any{"bytebase"}, config["allowedAudiences"])
}
