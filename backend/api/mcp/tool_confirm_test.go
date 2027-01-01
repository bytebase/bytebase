package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"log"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/labstack/echo/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/bytebase/bytebase/backend/api/auth"
	apiv1 "github.com/bytebase/bytebase/backend/api/v1"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/component/review"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
)

// ceilingStore is a server store whose ceiling a test lowers while a form is
// open.
type ceilingStore struct {
	*testServerStore
	current atomic.Int32
	reads   atomic.Int32
	// rows is what Customized allows, unless rowsNow says so.
	rows    []auth.MCPRow
	rowsNow func() []auth.MCPRow
	// readable, when set, is how many reads of the policy succeed.
	readable atomic.Int32
}

func newCeilingStore(capability storepb.MCPSetting_Capability) *ceilingStore {
	s := &ceilingStore{testServerStore: newTestServerStore()}
	s.set(capability)
	return s
}

func (s *ceilingStore) set(capability storepb.MCPSetting_Capability) {
	s.current.Store(int32(capability))
}

func (s *ceilingStore) GetMCPSettings(context.Context, string) (*storepb.MCPSetting, error) {
	if read, readable := s.reads.Add(1), s.readable.Load(); readable > 0 && read > readable {
		return nil, errors.New("the policy cannot be read")
	}
	return s.settings(), nil
}

func (s *ceilingStore) settings() *storepb.MCPSetting {
	rows := s.rows
	if s.rowsNow != nil {
		rows = s.rowsNow()
	}
	return &storepb.MCPSetting{
		Capability: storepb.MCPSetting_Capability(s.current.Load()),
		Customized: &storepb.MCPSetting_Customized{AllowedRows: rows},
	}
}

// stepNeeds is every word a result may send an agent on with, and the rows the
// step needs. TestToolsRunWithTheirRowsOnly holds the tools' rows to the tools.
var stepNeeds = map[string][]auth.MCPRow{
	"query_database":                                 auth.MCPStepQuery.Rows(),
	"SQLService/Export":                              auth.MCPStepExport.Rows(),
	"get_schema":                                     auth.MCPStepGetSchema.Rows(),
	"request_access_grant":                           auth.MCPStepRequestAccess.Rows(),
	"decide_issue":                                   auth.MCPStepDecideIssue.Rows(),
	"set_just_in_time_access":                        auth.MCPStepSetJIT.Rows(),
	"grant_masking_exemption":                        auth.MCPStepGrantExemption.Rows(),
	"revoke_masking_exemption":                       auth.MCPStepChangeExemption.Rows(),
	"RolloutService/ListTaskRuns":                    auth.MCPStepListTaskRuns.Rows(),
	"RolloutService/CreateRollout":                   auth.MCPStepCreateRollout.Rows(),
	"RolloutService/BatchRunTasks":                   auth.MCPStepCreateRollout.Rows(),
	"SQLService/Query":                               auth.MCPStepQuery.Rows(),
	"SettingService/GetSetting":                      {storepb.MCPSetting_Customized_READ_POLICIES},
	"OrgPolicyService/GetPolicy":                     {storepb.MCPSetting_Customized_READ_POLICIES},
	"ProjectService/SetIamPolicy":                    {storepb.MCPSetting_Customized_MANAGE_USERS},
	"OrgPolicyService/UpdatePolicy":                  auth.MCPStepUpdatePolicy.Rows(),
	"InstanceService/AddDataSource":                  {storepb.MCPSetting_Customized_MANAGE_INSTANCES},
	"get_gitops_workflow":                            {storepb.MCPSetting_Customized_READ_POLICIES},
	"WorkloadIdentityService/ListWorkloadIdentities": {storepb.MCPSetting_Customized_READ_POLICIES},
	"propose_database_change":                        {storepb.MCPSetting_Customized_PROPOSE_CHANGES},
	nextActionCreateRollout:                          auth.MCPStepCreateRollout.Rows(),
	nextActionMonitorRollout:                         {storepb.MCPSetting_Customized_READ_CHANGES},
	nextActionWaitPlanCheck:                          {storepb.MCPSetting_Customized_READ_CHANGES},
	// Named only to say that call_api refuses it.
	"IssueService/ApproveIssue": nil,
	// These work with every row off, and refuse a request by its own row.
	"administer_workspace": nil, "call_api": nil, "search_api": nil, "reauthorize": nil,
	"DatabaseService/ListDatabases": nil, "DatabaseService/SearchDatabases": nil, "DatabaseGroupService/ListDatabaseGroups": nil,
	"ProjectService/GetProject": nil, "ActuatorService/GetActuatorInfo": nil,
}

var (
	stepWord         = regexp.MustCompile(`\b[A-Z][A-Za-z]+Service/[A-Z][A-Za-z]+\b|\b[a-z]+(?:_[a-z]+)+\b|\b[A-Z]+(?:_[A-Z]+)+\b`)
	refusedProcedure = regexp.MustCompile(`/bytebase\.v1\.[A-Za-z]+/[A-Za-z]+`)
	// unnamedRead is advice to read what is stored, whichever call does so.
	unnamedRead = regexp.MustCompile(`\bread (?:(?:it|them) (?:again|first)|what is stored)\b`)
	// unnamedStep is advice that the place to follow it has to come after.
	unnamedStep = regexp.MustCompile(`(?i)\bsync (?:it|the database|database %q)|\brequest access to the unmasked data`)
	jsonEscape  = regexp.MustCompile(`\\+(?:u[0-9a-f]{4}|.)`)
)

func rowsThatCloseAStep() []auth.MCPRow {
	var rows []auth.MCPRow
	for _, needs := range stepNeeds {
		rows = append(rows, needs...)
	}
	slices.Sort(rows)
	return slices.Compact(rows)
}

// closedSteps returns the steps text names that a connection may not take, and
// the operations it names that stepNeeds does not list.
// Text is JSON, where an escaped line break would join the word after it.
func closedSteps(text string, settings *storepb.MCPSetting, scope string) []string {
	var closed []string
	text = jsonEscape.ReplaceAllString(text, " ")
	if advice := unnamedRead.FindString(text); advice != "" && !strings.Contains(text, "MCP access policy") {
		closed = append(closed, fmt.Sprintf("%q, and not the MCP access policy", advice))
	}
	for _, word := range stepWord.FindAllString(refusedProcedure.ReplaceAllString(text, ""), -1) {
		needs, known := stepNeeds[word]
		if !known && strings.Contains(word, "Service/") {
			closed = append(closed, word+" (not in stepNeeds)")
		}
		for _, row := range needs {
			if !auth.MCPRowAllowed(settings, scope, row) {
				closed = append(closed, fmt.Sprintf("%s without %q", word, auth.MCPRowLabel(row)))
			}
		}
	}
	return closed
}

// A step that stepNeeds gives no row runs with the workspace basics alone.
func TestAStepWithoutARowNeedsNone(t *testing.T) {
	stores := newCeilingStore(storepb.MCPSetting_CUSTOMIZED)
	stores.rows = []auth.MCPRow{storepb.MCPSetting_Customized_READ_WORKSPACE}
	api := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{}"))
	})
	_, _, session := connectToGatedServer(t, api, stores, nil)
	checked := 0
	for step, needs := range stepNeeds {
		// Its only text says that call_api refuses it.
		if len(needs) > 0 || !strings.Contains(step, "Service/") || step == "IssueService/ApproveIssue" {
			continue
		}
		checked++
		res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "call_api", Arguments: map[string]any{"operationId": step, "body": map[string]any{}}})
		require.NoError(t, err)
		require.False(t, res.IsError, "%s: %s", step, allText(res))
	}
	require.Positive(t, checked)
}

func TestClosedStepsReadsEveryLine(t *testing.T) {
	settings := newCustomizedStore(storepb.MCPSetting_Customized_READ_SCHEMAS, storepb.MCPSetting_Customized_READ_CHANGES).settings()
	for text, closed := range map[string]int{
		"Done.\nget_schema shows the tables":            1,
		"Done.\nRolloutService/ListTaskRuns shows them": 1,
		"Done.\nSomeService/Unlisted shows them":        1,
		"it may have saved some, so read them again":    1,
		"query_database shows the rows":                 0,
	} {
		encoded, err := json.Marshal(map[string]string{"text": text})
		require.NoError(t, err)
		nested, err := json.Marshal(string(encoded))
		require.NoError(t, err)
		require.Len(t, closedSteps(string(nested), settings, ""), closed, text)
	}
}

// namesOnlyOpenSteps fails the test on a tool result that sends the agent to a
// step its session may not take. search_api describes every operation, whatever
// the policy, so its texts are held to the policy's name instead.
func namesOnlyOpenSteps(t *testing.T, settings func() *storepb.MCPSetting, scope string) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			result, err := next(ctx, method, req)
			called, isCall := req.GetParams().(*mcp.CallToolParams)
			res, ok := result.(*mcp.CallToolResult)
			if !ok || !isCall || called.Name == "search_api" {
				return result, err
			}
			text, encodeErr := json.Marshal(res)
			if encodeErr != nil {
				t.Errorf("cannot read the result of %s: %v", called.Name, encodeErr)
			}
			// A result repeats what was called, which is no next step.
			self := []string{called.Name, ""}
			if arguments, ok := called.Arguments.(map[string]any); ok {
				if sent, ok := arguments["operationId"].(string); ok && sent != "" {
					self = append(self, sent, "")
				}
			}
			others := strings.NewReplacer(self...).Replace(string(text))
			if closed := closedSteps(others, settings(), scope); len(closed) > 0 {
				t.Errorf("%s sends the agent to a step its session may not take: %v\n%s", called.Name, closed, text)
			}
			return result, err
		}
	}
}

// newCustomizedStore is a workspace whose policy allows every row but off.
func newCustomizedStore(off ...auth.MCPRow) *ceilingStore {
	s := newCeilingStore(storepb.MCPSetting_CUSTOMIZED)
	every := auth.MCPAllowedRows(&storepb.MCPSetting{Capability: storepb.MCPSetting_READ_WRITE}, "")
	s.rows = slices.DeleteFunc(every, func(row auth.MCPRow) bool { return slices.Contains(off, row) })
	return s
}

// gatedAPI puts the real ceiling gate in front of a mock of the internal API.
type gatedAPI struct {
	t    *testing.T
	gate connect.ServerInterceptor
	next http.Handler

	// attempted counts the writes that reached the gate, and served those it let
	// through. The check before a form is no write.
	attempted atomic.Int32
	served    atomic.Int32
	// refused counts what the policy refused. Each one is an audit line, also
	// where the tool goes on without the answer.
	refused atomic.Int32
	// reads counts the reads served, and afterRead, when set, runs after each.
	reads     atomic.Int32
	afterRead func()
	settings  func() *storepb.MCPSetting
	// readsDown, when set, is the status every read fails with before the gate.
	readsDown int
}

// refuseApprovalRules refuses the check of approval rules for the row that only
// a comparison with the stored rules tells, as the server does behind the gate.
// The fixtures store no rule but the fallback one.
func (g *gatedAPI) refuseApprovalRules(message proto.Message) error {
	request, ok := message.(*v1pb.UpdateSettingRequest)
	if !ok {
		return nil
	}
	for _, rule := range request.GetSetting().GetValue().GetWorkspaceApproval().GetRules() {
		row := storepb.MCPSetting_Customized_MANAGE_DATA_POLICIES
		switch rule.GetSource() {
		case v1pb.WorkspaceApprovalSetting_Rule_SOURCE_UNSPECIFIED:
			continue
		case v1pb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE:
			row = storepb.MCPSetting_Customized_MANAGE_CHANGE_POLICIES
		default:
		}
		if refusal := auth.RefuseMCPRows(g.settings(), "", v1connect.SettingServiceUpdateSettingProcedure, row); refusal != nil {
			return connect.NewError(connect.CodePermissionDenied, refusal.Reason)
		}
	}
	return nil
}

// refuseRollout refuses a rollout whose form this session may not read, as the
// server's handler does behind the gate.
func (g *gatedAPI) refuseRollout(procedure string, message proto.Message) error {
	step, _ := auth.MCPConfirmingStep(procedure, message)
	if refusal := auth.RefuseMCPStep(g.settings(), "", procedure, step); refusal != nil {
		return connect.NewError(connect.CodePermissionDenied, refusal.Reason)
	}
	return nil
}

// questioningAPI asks about each request sent to learn whether the server does.
type questioningAPI struct{ next http.Handler }

func (a questioningAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if auth.IsMCPFormPreview(r.Context()) {
		_ = connecthttp.NewErrorWriter().Write(w, r, auth.MCPChangeConfirmationRequired(&auth.MCPChange{Verb: "Request", Actions: auth.MCPActions()}))
		return
	}
	a.next.ServeHTTP(w, r)
}

// confirmedWriteCode names the tool that tests each function sending a confirmed
// write, or "" for one that only tests a connection.
var confirmedWriteCode = map[string]string{
	"administerApprovalRules": "administer_workspace approval rules",
	"administerIdentity":      "administer_workspace workload identity",
	"administerInstance":      "administer_workspace instance",
	"administerMaskingRules":  "administer_workspace masking rules",
	"answeredRollout":         "administer_workspace rollout",
	"applyIssueDecision":      "decide_issue",
	"applyJustInTimeChange":   "set_just_in_time_access",
	"confirmExemptionWrite":   "grant_masking_exemption",
	"executeQuery":            "query_database write",
	"grantIdentityRole":       "administer_workspace workload identity",
	"sendAsking":              "administer_workspace catalog",
	"sendCovered":             "",
	"unaskedRolloutContext":   "administer_workspace rollout",
}

// codeThatConfirmsWrites lists the functions of this package that send a
// confirmed write.
func codeThatConfirmsWrites(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	var functions []string
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		require.NoError(t, err)
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if call, ok := n.(*ast.SelectorExpr); ok && call.Sel.Name == "WithMCPConfirmedDecision" {
					functions = append(functions, fn.Name.Name)
				}
				return true
			})
		}
	}
	slices.Sort(functions)
	return slices.Compact(functions)
}

// noAnswerStatus makes failNth hand the request on and then never answer it.
const noAnswerStatus = 0

// failNth answers one request with status: the nth after it is armed.
type failNth struct {
	next   http.Handler
	n      int32
	status int
	// notRun marks the failure as one before the handler. A 503 always is.
	notRun bool
	// onWrite fails the confirmed write, and no request before it.
	onWrite bool
	// afterWrite fails every request that follows the confirmed write.
	afterWrite bool

	armed atomic.Bool
	seen  atomic.Int32
	// failed is the procedure it did that to, and wrote is set once a confirmed
	// write has arrived.
	failed atomic.Pointer[string]
	wrote  atomic.Bool
}

func (f *failNth) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !f.armed.Load() {
		f.next.ServeHTTP(w, r)
		return
	}
	body, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	saved := f.wrote.Load()
	if _, confirmed := auth.MCPConfirmedDecisionFromContext(r.Context()); confirmed && !bytes.Contains(body, []byte("validateOnly")) {
		f.wrote.Store(true)
	}
	fails := f.seen.Add(1) == f.n && !f.wrote.Load()
	if f.onWrite {
		fails = f.wrote.Load()
	}
	if f.afterWrite {
		fails = saved
	}
	if !fails {
		f.next.ServeHTTP(w, r)
		return
	}
	f.failed.Store(&r.URL.Path)
	if f.status == noAnswerStatus {
		f.next.ServeHTTP(httptest.NewRecorder(), r)
		<-r.Context().Done()
		return
	}
	if f.notRun || f.status == http.StatusServiceUnavailable {
		w.Header().Set(auth.MCPNotRunHeader, "true")
	}
	w.WriteHeader(f.status)
	_, _ = w.Write([]byte(`{"message":"it failed"}`))
}

// gateStream delivers a decoded request message to the gate.
type gateStream struct {
	connect.ServerStream
	message proto.Message
}

func (s *gateStream) Receive(msg any) error {
	proto.Merge(msg.(proto.Message), s.message)
	return nil
}

func (g *gatedAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	procedure := r.URL.Path
	body, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	class, _, err := auth.MCPAnnotationsOfProcedure(procedure)
	message, decodeErr := decodeRequest(procedure, body)
	if err != nil || decodeErr != nil {
		g.t.Errorf("the gate cannot read %s: %v %v", procedure, err, decodeErr)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	if g.readsDown != 0 && class == v1pb.MCPMethodClass_READ {
		w.WriteHeader(g.readsDown)
		_, _ = w.Write([]byte(`{"message":"the read failed"}`))
		return
	}
	isCheck := auth.IsMCPFormPreview(r.Context())
	isWrite := class == v1pb.MCPMethodClass_WRITE && !isCheck
	if isWrite {
		g.attempted.Add(1)
	}
	ctx := context.WithValue(r.Context(), common.AuthContextKey, &common.AuthContext{MCPMethodClass: class})
	ctx = context.WithValue(ctx, common.WorkspaceIDContextKey, "ws-test")
	err = g.gate(func(_ context.Context, _ connect.Spec, stream connect.ServerStream) error {
		if err := stream.Receive(message.ProtoReflect().New().Interface()); err != nil {
			return err
		}
		if isWrite {
			g.served.Add(1)
		}
		if isCheck {
			if err := g.refuseApprovalRules(message); err != nil {
				return err
			}
		}
		if isRolloutProcedure(procedure) {
			if err := g.refuseRollout(procedure, message); err != nil {
				return err
			}
		}
		g.next.ServeHTTP(w, r)
		if !isWrite && !isCheck {
			g.reads.Add(1)
			if g.afterRead != nil {
				g.afterRead()
			}
		}
		return nil
	})(ctx, connect.Spec{Procedure: procedure, StreamType: connect.StreamTypeUnary}, &gateStream{message: message})
	if err != nil {
		if connect.CodeOf(err) == connect.CodePermissionDenied {
			g.refused.Add(1)
		}
		if connect.CodeOf(err) == connect.CodeUnavailable {
			w.Header().Set(auth.MCPNotRunHeader, "true")
		}
		_ = connecthttp.NewErrorWriter().Write(w, r, err)
	}
}

// decodeRequest decodes body as the procedure's request message.
func decodeRequest(procedure string, body []byte) (proto.Message, error) {
	name := protoreflect.FullName(strings.ReplaceAll(strings.TrimPrefix(procedure, "/"), "/", "."))
	descriptor, err := protoregistry.GlobalFiles.FindDescriptorByName(name)
	if err != nil {
		return nil, err
	}
	method, ok := descriptor.(protoreflect.MethodDescriptor)
	if !ok {
		return nil, errors.Errorf("%s is not a method", name)
	}
	input, err := protoregistry.GlobalTypes.FindMessageByName(method.Input().FullName())
	if err != nil {
		return nil, err
	}
	message := input.New().Interface()
	return message, common.ProtojsonUnmarshaler.Unmarshal(body, message)
}

// confirmedTool is a call of a tool that asks the user to confirm a write, on
// an API where the write succeeds.
type confirmedTool struct {
	name      string
	api       http.Handler
	call      *mcp.CallToolParams
	procedure string
	resource  string
	// notDone is what a refusal says stays unchanged.
	notDone string
	console string
	// feature is the plan feature the write's handler requires, if any.
	feature v1pb.PlanFeature
	// row is the capability the write belongs to, and rowTitle its name.
	row      auth.MCPRow
	rowTitle string
	// readsDown is gatedAPI's.
	readsDown int
}

// confirmedTools lists a call of each tool that refuses a client without the
// form, each on a fresh API.
func confirmedTools(t *testing.T) []confirmedTool {
	t.Helper()
	administer := func(params *mcp.CallToolParams) *mcp.CallToolParams {
		params.Name = "administer_workspace"
		return params
	}
	approvals := &approvalMock{}
	approvals.setStored(fallbackRule())
	return []confirmedTool{
		{
			row: storepb.MCPSetting_Customized_DECIDE_ISSUES, rowTitle: "Approve or reject issues",
			name: "decide_issue", api: changeIssueMock(),
			call:      &mcp.CallToolParams{Name: "decide_issue", Arguments: map[string]any{"issue": decideIssueName, "decision": "approve"}},
			procedure: v1connect.IssueServiceApproveIssueProcedure, resource: decideIssueName,
			notDone: "projects/hr/issues/42 was not approved and nothing changed",
			console: "https://bb.example.com/projects/hr/issues/42",
		},
		{
			row: storepb.MCPSetting_Customized_MANAGE_DATA_POLICIES, rowTitle: "Manage policies for data access",
			name: "set_just_in_time_access", api: &projectMock{},
			call:      &mcp.CallToolParams{Name: "set_just_in_time_access", Arguments: map[string]any{"project": "projects/hr", "enabled": true}},
			procedure: v1connect.ProjectServiceUpdateProjectProcedure, resource: "projects/hr",
			notDone: "just-in-time access in projects/hr was not changed",
			console: "https://bb.example.com/projects/hr/settings",
		},
		{
			row: storepb.MCPSetting_Customized_MANAGE_DATA_ACCESS, rowTitle: "Manage data access",
			name: "grant_masking_exemption", api: &policyMock{databaseProject: "projects/hr"},
			call:      &mcp.CallToolParams{Name: "grant_masking_exemption", Arguments: salaryGrant()},
			procedure: v1connect.OrgPolicyServiceUpdatePolicyProcedure, resource: exemptionPolicyName,
			notDone: "user:bob@example.com was not exempted and nothing changed",
			console: "https://bb.example.com/projects/hr/masking-exemption",
			feature: v1pb.PlanFeature_FEATURE_DATA_MASKING,
		},
		{
			row: storepb.MCPSetting_Customized_MANAGE_DATA_ACCESS, rowTitle: "Manage data access",
			name: "revoke_masking_exemption", api: &policyMock{exemptions: []map[string]any{
				{"members": []any{"user:bob@example.com"}, "condition": map[string]any{"expression": ""}},
			}},
			call: &mcp.CallToolParams{Name: "revoke_masking_exemption", Arguments: map[string]any{
				"project": "projects/hr", "member": "user:bob@example.com", "condition": "",
			}},
			procedure: v1connect.OrgPolicyServiceUpdatePolicyProcedure, resource: exemptionPolicyName,
			notDone: "user:bob@example.com's exemption was not removed and nothing changed",
			console: "https://bb.example.com/projects/hr/masking-exemption",
			feature: v1pb.PlanFeature_FEATURE_DATA_MASKING,
		},
		{
			row: storepb.MCPSetting_Customized_MANAGE_CHANGE_POLICIES, rowTitle: "Manage policies for database changes",
			name: "administer_workspace approval rules", api: approvals,
			call: administer(administerParams(approvalBody(t, fallbackRule(),
				changeRule("Prod", "resource.environment_id == 'prod'", "roles/workspaceDBA")))),
			procedure: v1connect.SettingServiceUpdateSettingProcedure, resource: approvalSettingName,
			notDone: "the approval rules were not changed",
			console: "https://bb.example.com/custom-approval",
			feature: v1pb.PlanFeature_FEATURE_APPROVAL_WORKFLOW,
		},
		{
			row: storepb.MCPSetting_Customized_MANAGE_DATA_POLICIES, rowTitle: "Manage policies for data access",
			name: "administer_workspace masking rules", api: &maskingMock{},
			call: administer(maskingParams(maskingBody(t, maskingRequest(true,
				algMaskingRule("r1", "", `resource.environment_id == "prod"`, fullMaskAlg("")))))),
			procedure: v1connect.OrgPolicyServiceUpdatePolicyProcedure, resource: maskingPolicyName,
			notDone: "the masking rules were not changed",
			console: "https://bb.example.com/global-masking",
			feature: v1pb.PlanFeature_FEATURE_DATA_MASKING,
		},
		{
			row: storepb.MCPSetting_Customized_MANAGE_INSTANCES, rowTitle: "Manage instances",
			name: "administer_workspace instance", api: newInstanceMock(),
			call:      administer(instanceParams(instanceBody(t, nil))),
			procedure: v1connect.InstanceServiceCreateInstanceProcedure, resource: journeyOneInstance,
			notDone: "no instance was added",
			console: "https://bb.example.com/projects/hr/instances/new",
		},
		{
			row: storepb.MCPSetting_Customized_MANAGE_SERVICE_ACCOUNTS, rowTitle: "Manage service accounts and workload identities",
			name: "administer_workspace workload identity", api: newIdentityMock(),
			call:      administer(identityParams(identityBody(t, nil))),
			procedure: v1connect.WorkloadIdentityServiceCreateWorkloadIdentityProcedure, resource: "projects/hr",
			notDone: "no workload identity was created",
			console: "https://bb.example.com/projects/hr/workload-identities",
		},
	}
}

func licensedTools(t *testing.T) []confirmedTool {
	t.Helper()
	tools := slices.DeleteFunc(confirmedTools(t), func(tool confirmedTool) bool {
		return tool.feature == v1pb.PlanFeature_FEATURE_UNSPECIFIED
	})
	require.Len(t, tools, 4)
	return tools
}

type testLicense struct {
	removed atomic.Bool
	checks  atomic.Int32
}

func (l *testLicense) checkFeature(_ context.Context, workspace string, feature v1pb.PlanFeature) error {
	l.checks.Add(1)
	if l.removed.Load() {
		return errors.Errorf("%s is not licensed in %s", feature, workspace)
	}
	return nil
}

func (l *testLicense) remove() { l.removed.Store(true) }

func (tool confirmedTool) licenseRefusal() string {
	return tool.feature.String() + " is not licensed in ws-test"
}

// readOnlyRefusal is the gate's sentence for a write under a READ_ONLY ceiling.
func readOnlyRefusal(procedure string) string {
	return procedure + " is a WRITE method and this workspace's MCP capability ceiling is READ_ONLY, " +
		"which serves READ methods. Ask a workspace admin to raise the MCP ceiling under Integration > MCP > Access policy, " +
		"or perform this action signed in to the Bytebase console instead"
}

// connectToGatedServer stands up the real /mcp route with the real gate before
// api. A nil user is a client that cannot show a form.
func connectToGatedServer(t *testing.T, api http.Handler, stores *ceilingStore, user *asker) (*Server, *gatedAPI, *mcp.ClientSession) {
	t.Helper()
	return connectToGatedServerWithScope(t, api, stores, user, "mcp:read-write")
}

// connectToGatedServerWithScope is connectToGatedServer with the grant
// approved as scope, and held to projects when there are any.
func connectToGatedServerWithScope(t *testing.T, api http.Handler, stores *ceilingStore, user *asker, scope string, projects ...string) (*Server, *gatedAPI, *mcp.ClientSession) {
	t.Helper()
	gated := &gatedAPI{t: t, gate: apiv1.NewInternalMCPGateInterceptor(stores), next: api, settings: stores.settings}
	profile := &config.Profile{Mode: common.ReleaseModeDev, ExternalURL: "https://bb.example.com"}
	s, err := newServerWithStore(stores, profile, revalidationSecret, gated)
	require.NoError(t, err)
	s.accessGrantedAtOnce = func(context.Context, string) (string, error) { return "", nil }
	s.findUnapprovableStep = func(context.Context, string, string) (*review.UnapprovableStep, error) { return nil, nil }
	e := echo.New()
	s.RegisterRoutes(e)
	ts := httptest.NewServer(e)
	t.Cleanup(ts.Close)
	var opts *mcp.ClientOptions
	if user != nil {
		opts = &mcp.ClientOptions{ElicitationHandler: user.handle}
	}
	token := mintMCPToken(t, "alice@example.com", "client-A", "ws-test", scope, time.Hour, projects...)
	return s, gated, connectLegacy(t, ts.URL+mcpResourcePath, token, opts, namesOnlyOpenSteps(t, stores.settings, scope))
}

func allText(res *mcp.CallToolResult) string {
	var text strings.Builder
	for _, content := range res.Content {
		if part, ok := content.(*mcp.TextContent); ok {
			_, _ = text.WriteString(part.Text + "\n")
		}
	}
	return text.String()
}

func callConfirmedTool(t *testing.T, session *mcp.ClientSession, params *mcp.CallToolParams) *mcp.CallToolResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	res, err := session.CallTool(ctx, params)
	require.NoError(t, err)
	return res
}

// auditLines sends slog.Default to a buffer until the test ends and returns a
// reader for the audit lines written so far. slog.Default is process-wide, so a
// test that calls this must not be parallel.
func auditLines(t *testing.T) func() []map[string]any {
	t.Helper()
	var mu sync.Mutex
	var buf bytes.Buffer
	prev, prevWriter, prevFlags := slog.Default(), log.Writer(), log.Flags()
	// slog.SetDefault also points the log package at the new handler, and
	// restoring the slog default does not undo that.
	t.Cleanup(func() {
		slog.SetDefault(prev)
		log.SetOutput(prevWriter)
		log.SetFlags(prevFlags)
	})
	slog.SetDefault(slog.New(slog.NewJSONHandler(lockedWriter{mu: &mu, w: &buf}, nil)))
	return func() []map[string]any {
		mu.Lock()
		defer mu.Unlock()
		var lines []map[string]any
		for _, raw := range bytes.Split(buf.Bytes(), []byte("\n")) {
			var line map[string]any
			if json.Unmarshal(raw, &line) == nil && line["log_type"] == "audit" {
				lines = append(lines, line)
			}
		}
		return lines
	}
}

type lockedWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (l lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

func TestConfirmedToolsRefuseUnderAReadOnlyCeilingBeforeAsking(t *testing.T) {
	for _, canShow := range []bool{true, false} {
		for _, tool := range confirmedTools(t) {
			name := tool.name + "/without the form"
			if canShow {
				name = tool.name + "/with the form"
			}
			t.Run(name, func(t *testing.T) {
				lines := auditLines(t)
				stores := newCeilingStore(storepb.MCPSetting_READ_ONLY)
				user := &asker{answer: confirmAnswer(confirmChoiceApply)}
				var client *asker
				if canShow {
					client = user
				}
				s, gated, session := connectToGatedServer(t, tool.api, stores, client)
				s.profile.RuntimeEnableAuditLogStdout.Store(true)

				res := callConfirmedTool(t, session, tool.call)
				require.True(t, res.IsError)
				refused := resultToolError(t, res)
				require.Equal(t, "PERMISSION_DENIED", refused.Code)
				require.Equal(t, tool.notDone+": "+readOnlyRefusal(tool.procedure), refused.Message)
				require.Contains(t, refused.Suggestion, tool.console)
				require.Zero(t, user.asked.Load(), "no form is sent")
				require.Zero(t, gated.attempted.Load(), "no write is attempted")

				got := lines()
				require.Len(t, got, 1, "the refusal is streamed as the gate's is")
				require.Equal(t, tool.procedure, got[0]["method"])
				require.Equal(t, tool.resource, got[0]["resource"])
				require.Equal(t, "workspaces/ws-test", got[0]["parent"])
				require.Equal(t, "users/alice@example.com", got[0]["user"])
				require.Equal(t, "WARNING", got[0]["severity"])
				require.Equal(t, float64(connect.CodePermissionDenied), got[0]["status_code"])
				require.Equal(t, readOnlyRefusal(tool.procedure), got[0]["status_message"])
				require.Equal(t, internalAPIUserAgent, got[0]["user_agent"])
				require.Equal(t, true, got[0]["mcp"])
				require.Equal(t, "client-A", got[0]["mcp_client_id"])
				require.Equal(t, "mcp:read-write", got[0]["mcp_scope"])
				require.NotEmpty(t, got[0]["mcp_correlation_id"])
				require.NotEmpty(t, got[0]["client_ip"])
				require.NotContains(t, got[0], "request")
				require.Empty(t, stores.auditRows, "and not stored")
			})
		}
	}
}

// TestConfirmedToolsRefuseAReadOnlyGrantBeforeAsking holds a connection approved
// as Read only to reads in a Read-write workspace, before any form is sent, and
// names the connection rather than the admin.
func TestConfirmedToolsRefuseAReadOnlyGrantBeforeAsking(t *testing.T) {
	for _, tool := range confirmedTools(t) {
		t.Run(tool.name, func(t *testing.T) {
			stores := newCeilingStore(storepb.MCPSetting_READ_WRITE)
			user := &asker{answer: confirmAnswer(confirmChoiceApply)}
			_, gated, session := connectToGatedServerWithScope(t, tool.api, stores, user, "mcp:read-only")

			res := callConfirmedTool(t, session, tool.call)
			require.True(t, res.IsError)
			refused := resultToolError(t, res)
			require.Equal(t, "PERMISSION_DENIED", refused.Code)
			require.Contains(t, refused.Message, tool.procedure+" is a WRITE method and this MCP connection was approved as Read only")
			require.Contains(t, refused.Message, auth.MCPGrantReadOnlyWayOut)
			require.NotContains(t, refused.Message, "raise the MCP ceiling")
			require.Zero(t, user.asked.Load(), "no form is sent")
			require.Zero(t, gated.attempted.Load(), "no write is attempted")
		})
	}
}

func TestConfirmedToolsRefuseARowThatIsOffBeforeAsking(t *testing.T) {
	for _, canShow := range []bool{true, false} {
		for _, tool := range confirmedTools(t) {
			t.Run(fmt.Sprintf("%s/form %t", tool.name, canShow), func(t *testing.T) {
				lines := auditLines(t)
				user := &asker{answer: confirmAnswer(confirmChoiceApply)}
				client := user
				if !canShow {
					client = nil
				}
				s, gated, session := connectToGatedServer(t, tool.api, newCustomizedStore(tool.row), client)
				s.profile.RuntimeEnableAuditLogStdout.Store(true)

				res := callConfirmedTool(t, session, tool.call)
				require.True(t, res.IsError)
				refused := resultToolError(t, res)
				require.Equal(t, "PERMISSION_DENIED", refused.Code)
				require.Contains(t, refused.Message, tool.notDone+": ")
				require.Contains(t, refused.Message, fmt.Sprintf("%q, which this workspace's MCP access policy does not allow", tool.rowTitle))
				require.Contains(t, refused.Suggestion, tool.console)
				require.Zero(t, user.asked.Load(), "no form is sent")
				require.Zero(t, gated.attempted.Load(), "no write is attempted")
				require.Len(t, lines(), 1, "the refusal is streamed as the gate's is")
			})
		}
	}
}

// A refusal by the policy, the connection or the project limit comes before
// anything is read. Every stored value a tool reads would change its answer here.
func TestConfirmedToolsReadNothingBeforeARefusal(t *testing.T) {
	type refusal struct {
		scope  string
		rowOff bool
		limit  error
	}
	for name, refused := range map[string]refusal{
		"a row that is off":      {scope: "mcp:read-write", rowOff: true},
		"a Read only connection": {scope: "mcp:read-only"},
		"a project kept out":     {scope: "mcp:read-write", limit: connect.NewError(connect.CodePermissionDenied, "it reaches a project kept out of MCP")},
	} {
		tools := append(confirmedTools(t), confirmedTool{
			name: "administer_workspace catalog", row: storepb.MCPSetting_Customized_MANAGE_DATA_POLICIES, notDone: "nothing changed", resource: "instances/pg/databases/a/catalog",
			call: &mcp.CallToolParams{Name: "administer_workspace", Arguments: map[string]any{"operationId": "DatabaseCatalogService/UpdateDatabaseCatalog", "body": map[string]any{"catalog": map[string]any{"name": "instances/pg/databases/a/catalog"}}}},
		})
		for _, tool := range tools {
			for _, canShow := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s/%s/form %t", name, tool.name, canShow), func(t *testing.T) {
					lines := auditLines(t)
					var requests atomic.Int32
					api := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
						requests.Add(1)
						w.WriteHeader(http.StatusNotFound)
					})
					stores := newCustomizedStore()
					if refused.rowOff {
						stores = newCustomizedStore(tool.row)
						if tool.procedure == v1connect.SettingServiceUpdateSettingProcedure {
							// The stored rules tell which of these two a save uses.
							stores = newCustomizedStore(storepb.MCPSetting_Customized_MANAGE_CHANGE_POLICIES, storepb.MCPSetting_Customized_MANAGE_DATA_POLICIES)
						}
					}
					stores.workspaceProfile.MaximumRoleExpiration = durationpb.New(time.Hour)
					user := &asker{answer: confirmAnswer(confirmChoiceApply)}
					client := user
					if !canShow {
						client = nil
					}
					s, _, session := connectToGatedServerWithScope(t, api, stores, client, refused.scope)
					s.profile.RuntimeEnableAuditLogStdout.Store(true)
					s.accessGrantedAtOnce = func(context.Context, string) (string, error) { return "", errors.New("the approval rules were read") }
					if refused.limit != nil {
						s.checkProjectLimit = func(context.Context, string, *storepb.MCPSetting, []string, string, proto.Message) error {
							return refused.limit
						}
					}

					res := callConfirmedTool(t, session, tool.call)
					require.True(t, res.IsError)
					require.Equal(t, "PERMISSION_DENIED", resultToolError(t, res).Code, resultText(t, res))
					require.Contains(t, resultText(t, res), tool.notDone)
					require.Zero(t, requests.Load(), "nothing is read")
					require.Zero(t, user.asked.Load(), "no form is sent")
					require.Len(t, lines(), 1, "the refusal is streamed")
					require.Equal(t, tool.resource, lines()[0]["resource"])
				})
			}
		}
	}
}

// TestToolsRunWithTheirRowsOnly allows each tool its own capability and the ones
// the policy page says it works with, so a tool that fails over an extra one
// shows here. It then turns each of those off in turn.
func TestToolsRunWithTheirRowsOnly(t *testing.T) {
	const (
		workspace = storepb.MCPSetting_Customized_READ_WORKSPACE
		schemas   = storepb.MCPSetting_Customized_READ_SCHEMAS
		queries   = storepb.MCPSetting_Customized_RUN_READ_ONLY_QUERIES
		changes   = storepb.MCPSetting_Customized_READ_CHANGES
		policies  = storepb.MCPSetting_Customized_READ_POLICIES
	)
	worksWith := map[auth.MCPRow][]auth.MCPRow{
		storepb.MCPSetting_Customized_DECIDE_ISSUES:           {changes},
		storepb.MCPSetting_Customized_MANAGE_DATA_ACCESS:      {changes, policies},
		storepb.MCPSetting_Customized_MANAGE_DATA_POLICIES:    {policies},
		storepb.MCPSetting_Customized_MANAGE_CHANGE_POLICIES:  {policies},
		storepb.MCPSetting_Customized_MANAGE_SERVICE_ACCOUNTS: {policies},
		storepb.MCPSetting_Customized_MANAGE_INSTANCES:        nil,
		storepb.MCPSetting_Customized_PROPOSE_CHANGES:         {changes},
		storepb.MCPSetting_Customized_REQUEST_ACCESS:          {changes},
		storepb.MCPSetting_Customized_RUN_DML_DDL:             {queries},
		storepb.MCPSetting_Customized_ROLL_OUT_CHANGES:        {changes},
		queries: {schemas},
		schemas: nil,
	}
	// The tools that finish without a row theirs works with.
	finishesWithout := map[string]auth.MCPRow{
		"request_access_grant":    changes,
		"query_database":          schemas,
		"set_just_in_time_access": policies,
		"grant_masking_exemption": changes, "revoke_masking_exemption": changes,
	}
	steps := map[string]auth.MCPStep{
		"decide_issue": auth.MCPStepDecideIssue, "set_just_in_time_access": auth.MCPStepSetJIT,
		"grant_masking_exemption": auth.MCPStepGrantExemption, "revoke_masking_exemption": auth.MCPStepChangeExemption,
		"administer_workspace rollout": auth.MCPStepCreateRollout,
		"request_access_grant":         auth.MCPStepRequestAccess, "query_database": auth.MCPStepQuery, "get_schema": auth.MCPStepGetSchema,
	}
	for _, tool := range everyTool(t) {
		require.Contains(t, worksWith, tool.row)
		rows := append([]auth.MCPRow{workspace, tool.row}, worksWith[tool.row]...)
		call := func(t *testing.T, rows []auth.MCPRow) *mcp.CallToolResult {
			t.Helper()
			stores := newCustomizedStore()
			stores.rows = rows
			user := &asker{answer: tool.accept()}
			_, gated, session := connectToGatedServer(t, tool.api, stores, user)
			res := callConfirmedTool(t, session, tool.call)
			if res.IsError {
				require.Zero(t, user.asked.Load(), "nobody is asked about what is then refused")
			} else {
				require.Zero(t, gated.refused.Load(), "a call that works asks for nothing the policy refuses")
			}
			return res
		}
		for _, off := range worksWith[tool.row] {
			t.Run(fmt.Sprintf("%s/without %s", tool.name, auth.MCPRowLabel(off)), func(t *testing.T) {
				res := call(t, slices.DeleteFunc(slices.Clone(rows), func(row auth.MCPRow) bool { return row == off }))
				finishes := finishesWithout[tool.name] == off
				if step, ok := steps[tool.name]; ok {
					require.Equal(t, !finishes, slices.Contains(step.Rows(), off), "the step's rows are what the tool needs")
				}
				if finishes {
					require.False(t, res.IsError, resultText(t, res))
					return
				}
				require.Contains(t, resultText(t, res), auth.MCPRowLabel(off))
			})
		}
		t.Run(tool.name, func(t *testing.T) {
			if step, ok := steps[tool.name]; ok {
				require.Subset(t, rows, step.Rows())
				require.Contains(t, step.Rows(), tool.row)
			}
			res := call(t, rows)
			require.False(t, res.IsError, resultText(t, res))
		})
	}
}

func (tool confirmedTool) accept() *mcp.ElicitResult {
	if tool.row == storepb.MCPSetting_Customized_RUN_DML_DDL {
		return runAnswer(runChoiceRun)
	}
	return confirmAnswer(confirmChoiceApply)
}

// everyTool lists a call of each tool that a row can turn off.
func everyTool(t *testing.T) []confirmedTool {
	t.Helper()
	return append(confirmedTools(t),
		confirmedTool{
			name: "propose_database_change", row: storepb.MCPSetting_Customized_PROPOSE_CHANGES, api: newChangeMock(employeeDatabase()).handler(),
			call: &mcp.CallToolParams{Name: "propose_database_change", Arguments: map[string]any{"database": "employee_db", "sql": "ALTER TABLE t ADD COLUMN c INT", "title": "Add c"}},
		},
		confirmedTool{
			name: "request_access_grant", row: storepb.MCPSetting_Customized_REQUEST_ACCESS, api: &accessGrantMock{project: "projects/hr"},
			call: &mcp.CallToolParams{Name: "request_access_grant", Arguments: map[string]any{"database": "projects/hr/instances/prod/databases/hr", "statement": "SELECT 1", "reason": "report", "durationHours": 1}},
		},
		confirmedTool{name: "query_database", row: storepb.MCPSetting_Customized_RUN_READ_ONLY_QUERIES, api: newConfirmingQueryMock(employeeDatabase()), call: queryParams("SELECT 1")},
		confirmedTool{name: "query_database write", row: storepb.MCPSetting_Customized_RUN_DML_DDL, api: newConfirmingQueryMock(employeeDatabase()), call: queryParams("INSERT INTO employee VALUES (1)")},
		confirmedTool{
			name: "administer_workspace rollout", row: storepb.MCPSetting_Customized_ROLL_OUT_CHANGES, api: newRolloutAPI(),
			call: &mcp.CallToolParams{Name: "administer_workspace", Arguments: map[string]any{"operationId": "RolloutService/CreateRollout", "body": map[string]any{"parent": "projects/hr-system/plans/2002"}}},
		},
		confirmedTool{
			name: "get_schema", row: storepb.MCPSetting_Customized_READ_SCHEMAS, api: newMetadataMock(employeeDatabase(), makeMetadataResponse()).handler(),
			call: &mcp.CallToolParams{Name: "get_schema", Arguments: map[string]any{"database": "employee_db"}},
		},
	)
}

// A result names a next step only where the session may take it, whichever row is
// off and however the user answers. namesOnlyOpenSteps checks each call.
func TestNoResultNamesAStepTheSessionMayNotTake(t *testing.T) {
	t.Parallel()
	decline := &mcp.ElicitResult{Action: "decline"}
	extra := func(name string, row auth.MCPRow, api http.Handler, arguments map[string]any) confirmedTool {
		return confirmedTool{name: name, row: row, api: api, call: &mcp.CallToolParams{Name: name, Arguments: arguments}}
	}
	calls := func(t *testing.T) []confirmedTool {
		access := map[string]any{"database": "projects/hr/instances/prod/databases/hr", "statement": "SELECT 1", "reason": "report", "durationHours": 1, "export": true, "unmask": true}
		return append(everyTool(t),
			extra("request_access_grant", storepb.MCPSetting_Customized_REQUEST_ACCESS, &accessGrantMock{project: "projects/hr"}, access),
			extra("propose_database_change", storepb.MCPSetting_Customized_PROPOSE_CHANGES, newRolloutAPI(),
				map[string]any{"database": "employee_db", "sql": "ALTER TABLE t ADD COLUMN c INT", "title": "Add c", "createRollout": true}),
			extra("administer_workspace", storepb.MCPSetting_Customized_ROLL_OUT_CHANGES, newRolloutAPI(),
				map[string]any{"operationId": "RolloutService/BatchRunTasks", "body": map[string]any{"parent": "projects/hr-system/plans/2002/rollout/stages/prod", "tasks": []any{"projects/hr-system/plans/2002/rollout/stages/prod/tasks/1"}}}),
			extra("administer_workspace", storepb.MCPSetting_Customized_MANAGE_CHANGE_POLICIES, http.NotFoundHandler(),
				map[string]any{"operationId": "SettingService/UpdateSetting", "body": map[string]any{"setting": map[string]any{"name": "settings/WORKSPACE_APPROVAL"}}}),
			extra("administer_workspace", storepb.MCPSetting_Customized_MANAGE_DATA_POLICIES, http.NotFoundHandler(),
				map[string]any{"operationId": "OrgPolicyService/UpdatePolicy", "body": map[string]any{"policy": map[string]any{"name": "workspaces/ws-test/policies/masking_rule", "type": "MASKING_RULE"}}}),
		)
	}
	for _, off := range rowsThatCloseAStep() {
		t.Run(auth.MCPRowLabel(off), func(t *testing.T) {
			t.Parallel()
			for answer, answerOf := range map[string]func(confirmedTool) *mcp.ElicitResult{
				"accepts": confirmedTool.accept, "declines": func(confirmedTool) *mcp.ElicitResult { return decline }, "sees no form": nil,
			} {
				for _, tool := range calls(t) {
					var user *asker
					if answerOf != nil {
						user = &asker{answer: answerOf(tool)}
					}
					s, _, session := connectToGatedServer(t, tool.api, newCustomizedStore(off), user)
					if arguments, ok := tool.call.Arguments.(map[string]any); ok && arguments["export"] != nil && answer == "declines" {
						s.findUnapprovableStep = func(context.Context, string, string) (*review.UnapprovableStep, error) {
							return &review.UnapprovableStep{Position: 1, Role: "roles/projectOwner"}, nil
						}
					}
					callConfirmedTool(t, session, tool.call)
				}
			}
		})
	}
}

// Every operation is sent as call_api sends it, without a confirmation.
func TestNoRefusalNamesAStepTheSessionMayNotTake(t *testing.T) {
	t.Parallel()
	index, err := embeddedOpenAPIIndex()
	require.NoError(t, err)
	bodies := map[string][]map[string]any{
		"SettingService/UpdateSetting": {{"setting": map[string]any{"name": "settings/WORKSPACE_APPROVAL"}}},
		"OrgPolicyService/UpdatePolicy": {
			{"policy": map[string]any{"name": "projects/hr/policies/masking_exemption"}},
			{"policy": map[string]any{"name": "workspaces/ws-test/policies/masking_rule"}},
		},
		"ProjectService/UpdateProject":                   {{"project": map[string]any{"name": "projects/hr"}, "updateMask": "allowJustInTimeAccess"}},
		"WorkloadIdentityService/CreateWorkloadIdentity": {identityBody(t, nil)},
		"IssueService/CreateIssue":                       {{"issue": map[string]any{"type": "ACCESS_GRANT"}}, {"issue": map[string]any{"type": "ROLE_GRANT"}}},
	}
	for _, off := range rowsThatCloseAStep() {
		t.Run(auth.MCPRowLabel(off), func(t *testing.T) {
			t.Parallel()
			_, _, session := connectToGatedServer(t, http.NotFoundHandler(), newCustomizedStore(off), nil)
			for _, service := range index.Services() {
				for _, endpoint := range index.GetServiceEndpoints(service) {
					operation := endpoint.Service + "/" + endpoint.Method
					for _, body := range append(bodies[operation], map[string]any{}) {
						callConfirmedTool(t, session, &mcp.CallToolParams{Name: "call_api", Arguments: map[string]any{"operationId": operation, "body": body}})
					}
				}
			}
		})
	}
}

// A fixed text is the same for every session, so a line that names a step a row
// can turn off says that the policy has to allow it.
func requireNamesThePolicy(t *testing.T, source, text, self string) {
	t.Helper()
	for line := range strings.Lines(text) {
		// A table row or an example call says how to write the tool's own call.
		if strings.HasPrefix(line, "|") || strings.HasPrefix(line, self+"(") || strings.Contains(line, "MCP access policy") {
			continue
		}
		require.NotRegexp(t, unnamedRead, line, "%s advises a read and does not name the MCP access policy", source)
		for _, word := range stepWord.FindAllString(line, -1) {
			needs, known := stepNeeds[word]
			require.True(t, word == self || known || !strings.Contains(word, "Service/"), "%s names %s, which stepNeeds does not list", source, word)
			require.True(t, word == self || len(needs) == 0, "%s names %s and not the MCP access policy: %s", source, word, line)
		}
	}
}

// A result's text takes the name of a step from auth.MCPStepName, which checks
// it. A name written into the code would skip that.
func TestOnlyFixedTextsSpellOutAStep(t *testing.T) {
	// allowed are texts of a tool that has already taken the step in this call,
	// the server instructions, whose first line names the policy, the refusal
	// that says how to open the step, and the refusal of an instance's update,
	// which the gate has held to the row of the step.
	allowed := map[string][]string{
		"server.go":                   {"query_database", "get_schema", "propose_database_change", "RolloutService/CreateRollout", "RolloutService/BatchRunTasks"},
		"tool_call.go":                {"SQLService/Query"},
		"tool_administer.go":          {"SettingService/GetSetting"},
		"tool_administer_masking.go":  {"OrgPolicyService/GetPolicy"},
		"tool_administer_identity.go": {"get_gitops_workflow"},
		"tool_query_confirm.go":       {"query_database"},
		"mcp_sql_write.go":            {"query_database"},
		"mcp_gate.go":                 {"request_access_grant"},
		"mcp_console_parity.go":       {"InstanceService/AddDataSource"},
	}
	var files []string
	for _, pattern := range []string{"*.go", "../auth/mcp*.go", "../v1/*.go", "../../component/query/*.go"} {
		matches, err := filepath.Glob(pattern)
		require.NoError(t, err)
		files = append(files, matches...)
	}
	require.NotEmpty(t, files)
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") || strings.HasSuffix(file, "mcp_step.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		require.NoError(t, err)
		var texts, own []string
		ast.Inspect(parsed, func(node ast.Node) bool {
			literal, ok := node.(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				return true
			}
			text, err := strconv.Unquote(literal.Value)
			require.NoError(t, err)
			if stepNeeds[text] != nil {
				// A word alone is the tool's or the value's own name.
				own = append(own, text)
				return true
			}
			texts = append(texts, refusedProcedure.ReplaceAllString(text, ""))
			return true
		})
		own = append(own, allowed[filepath.Base(file)]...)
		for _, text := range texts {
			for line := range strings.Lines(text) {
				if strings.HasPrefix(line, "|") || strings.Contains(line, "MCP access policy") {
					continue
				}
				for _, word := range stepWord.FindAllString(line, -1) {
					needs, known := stepNeeds[word]
					if !known && strings.Contains(word, "Service/") {
						t.Errorf("%s names %s, which stepNeeds does not list\n%s", file, word, line)
					}
					if len(needs) > 0 && !slices.Contains(own, word) {
						t.Errorf("%s spells out %s: take the name from auth.MCPStepName, or say that the MCP access policy has to allow it\n%s", file, word, line)
					}
				}
				for _, at := range unnamedStep.FindAllStringIndex(line, -1) {
					said := strings.HasSuffix(line[:at[0]], "could not ")
					if !said && !strings.HasPrefix(line[at[1]:], "%s") {
						t.Errorf("%s advises %q and not where: put query.SyncPlace or query.AccessPlace after it\n%s", file, line[at[0]:at[1]], line)
					}
				}
			}
		}
	}
}

// TestAdministerWorkspaceRunsWithItsRowOnly is TestToolsRunWithTheirRowsOnly for
// the capabilities that only the general form serves, on the real services.
func TestAdministerWorkspaceRunsWithItsRowOnly(t *testing.T) {
	const policies = storepb.MCPSetting_Customized_READ_POLICIES
	w := newAdministration(t)
	w.exec(t, `
		INSERT INTO instance (resource_id, workspace, environment, metadata) VALUES ('pg', 'ws-test', 'prod', '{"engine": "POSTGRES"}');
		INSERT INTO db (instance, name, project) VALUES ('pg', 'a', 'hr');
		INSERT INTO db_schema (instance, db_name, metadata) VALUES ('pg', 'a', '{"name": "a", "schemas": [{"name": "public", "tables": [{"name": "t", "columns": [{"name": "c"}]}]}]}');`)
	withField := func(body map[string]any, field string, value any) map[string]any {
		body[field] = value
		return body
	}
	maskEmails := map[string]any{
		"id": "7f1d9c1e-0f5c-4d3a-9a52-0d1c5b8f2a10", "condition": map[string]any{"expression": `resource.column_name == "email"`}, "algorithm": map[string]any{"fullMask": map[string]any{"substitution": "***"}},
	}
	setting := func(name, mask string, value map[string]any) map[string]any {
		return map[string]any{"setting": map[string]any{"name": "settings/" + name, "value": value}, "updateMask": mask, "allowMissing": true}
	}
	for _, tc := range []struct {
		rows      []auth.MCPRow
		operation string
		body      map[string]any
	}{
		{[]auth.MCPRow{storepb.MCPSetting_Customized_MANAGE_PROJECTS}, "ProjectService/CreateProject", map[string]any{"projectId": "new-project", "project": map[string]any{"title": "New"}}},
		{[]auth.MCPRow{storepb.MCPSetting_Customized_MANAGE_DATABASES}, "DatabaseGroupService/CreateDatabaseGroup", map[string]any{
			"parent": "projects/hr", "databaseGroupId": "all", "databaseGroup": map[string]any{"title": "All", "databaseExpr": map[string]any{"expression": "true"}},
		}},
		{[]auth.MCPRow{storepb.MCPSetting_Customized_MANAGE_USERS}, "GroupService/CreateGroup", map[string]any{
			"groupEmail": "empty@example.com", "group": map[string]any{"title": "Nobody yet"},
		}},
		{[]auth.MCPRow{storepb.MCPSetting_Customized_MANAGE_USERS, policies}, "GroupService/CreateGroup", map[string]any{
			"groupEmail": "dba@example.com", "group": map[string]any{"title": "DBAs", "members": []any{map[string]any{"member": "users/bob@example.com", "role": "OWNER"}}},
		}},
		{[]auth.MCPRow{storepb.MCPSetting_Customized_MANAGE_CUSTOM_ROLES}, "RoleService/CreateRole", map[string]any{
			"roleId": "auditor", "role": map[string]any{"title": "Auditor", "permissions": []any{"bb.projects.get"}},
		}},
		{[]auth.MCPRow{storepb.MCPSetting_Customized_MANAGE_SIGN_IN}, "IdentityProviderService/CreateIdentityProvider", map[string]any{
			"identityProviderId": "directory", "identityProvider": map[string]any{"title": "Directory", "domain": "example.com", "type": "LDAP", "config": map[string]any{"ldapConfig": map[string]any{
				"host": "ldap.example.com", "port": 389, "bindDn": "cn=x", "bindPassword": "p", "securityProtocol": "START_TLS", "baseDn": "dc=x", "userFilter": "(uid=%s)", "fieldMapping": map[string]any{"identifier": "mail"},
			}}},
		}},
		{[]auth.MCPRow{storepb.MCPSetting_Customized_MANAGE_WORKSPACE_SETTINGS, policies}, "SettingService/UpdateSetting", setting("WORKSPACE_PROFILE", "value.workspace_profile.announcement", map[string]any{"workspaceProfile": map[string]any{"announcement": map[string]any{"text": "Maintenance tonight", "level": "INFO"}}})},
		{[]auth.MCPRow{storepb.MCPSetting_Customized_MANAGE_CONNECTED_SERVICES, policies}, "SettingService/UpdateSetting", setting("AI", "value.ai.enabled,value.ai.provider,value.ai.endpoint,value.ai.api_key,value.ai.model", map[string]any{"ai": map[string]any{
			"enabled": true, "provider": "OPEN_AI", "endpoint": "https://ai.example.com", "apiKey": "k", "model": "m1",
		}})},
		{[]auth.MCPRow{storepb.MCPSetting_Customized_MANAGE_CHANGE_POLICIES, policies}, "SettingService/UpdateSetting", approvalBody(t, changeRule("A", "resource.environment_id == 'prod'", "roles/projectOwner"))},
		{[]auth.MCPRow{storepb.MCPSetting_Customized_MANAGE_DATA_POLICIES, policies}, "DatabaseCatalogService/UpdateDatabaseCatalog", map[string]any{"catalog": map[string]any{
			"name": "instances/pg/databases/a/catalog", "schemas": []any{map[string]any{"name": "public", "tables": []any{map[string]any{
				"name": "t", "columns": map[string]any{"columns": []any{map[string]any{"name": "c", "semanticType": "bb.email"}}},
			}}}},
		}}},
		{[]auth.MCPRow{storepb.MCPSetting_Customized_MANAGE_SERVICE_ACCOUNTS, policies}, administerCreateIdentity, identityBody(t, nil)},
		{[]auth.MCPRow{storepb.MCPSetting_Customized_MANAGE_SERVICE_ACCOUNTS}, administerCreateIdentity, identityBody(t, func(request, config map[string]any) {
			request["workloadIdentityId"], config["subjectPattern"] = "one-branch", "repo:example-org/hr-migrations:ref:refs/heads/main"
			config["issuerUrl"] = "https://token.actions.githubusercontent.com"
		})},
		// The general form creates the identity alone, and reads no members.
		{[]auth.MCPRow{storepb.MCPSetting_Customized_MANAGE_SERVICE_ACCOUNTS}, administerCreateIdentity, identityBody(t, func(request, config map[string]any) {
			request["workloadIdentityId"], config["issuerUrl"] = "other-issuer", "https://ci.example.com"
		})},
		{[]auth.MCPRow{storepb.MCPSetting_Customized_MANAGE_SERVICE_ACCOUNTS}, administerCreateIdentity, identityBody(t, func(request, config map[string]any) {
			request["workloadIdentityId"], config["issuerUrl"], config["allowedAudiences"] = "other-audience", "https://token.actions.githubusercontent.com", []any{"ci"}
		})},
		{[]auth.MCPRow{storepb.MCPSetting_Customized_MANAGE_SERVICE_ACCOUNTS}, administerCreateIdentity, identityBody(t, func(request, config map[string]any) {
			request["workloadIdentityId"], request["parent"], config["issuerUrl"] = "in-the-workspace", "workspaces/ws-test", "https://token.actions.githubusercontent.com"
		})},
		{[]auth.MCPRow{storepb.MCPSetting_Customized_MANAGE_CHANGE_POLICIES, policies}, "SettingService/UpdateSetting", withField(
			approvalBody(t, changeRule("A", "resource.environment_id == 'prod'", "roles/projectOwner")), "allowMissing", true)},
		{[]auth.MCPRow{storepb.MCPSetting_Customized_MANAGE_DATA_POLICIES, policies}, administerUpdatePolicy, map[string]any{"policy": map[string]any{
			"name": "workspaces/ws-test/policies/masking_rule", "type": "MASKING_RULE", "maskingRulePolicy": map[string]any{"rules": []any{maskEmails}},
		}, "allowMissing": true}},
		{[]auth.MCPRow{storepb.MCPSetting_Customized_MANAGE_USERS, policies}, "GroupService/UpdateGroup", map[string]any{"group": map[string]any{"name": "groups/dba@example.com", "title": "Admins"}, "updateMask": "title"}},
		{[]auth.MCPRow{storepb.MCPSetting_Customized_MANAGE_CUSTOM_ROLES, policies}, "RoleService/UpdateRole", map[string]any{"role": map[string]any{"name": "roles/auditor", "title": "Reader"}, "updateMask": "title"}},
		{[]auth.MCPRow{storepb.MCPSetting_Customized_MANAGE_CUSTOM_ROLES, policies}, "RoleService/DeleteRole", map[string]any{"name": "roles/auditor"}},
		{[]auth.MCPRow{storepb.MCPSetting_Customized_MANAGE_USERS, policies}, "GroupService/DeleteGroup", map[string]any{"name": "groups/dba@example.com"}},
	} {
		t.Run(tc.operation+"/"+auth.MCPRowLabel(tc.rows[0]), func(t *testing.T) {
			// Creating a project asks nothing. Any other request sent without the
			// form is sent to the tool only where the tool gets to ask.
			if tc.operation != "ProjectService/CreateProject" {
				w.allow(t, storepb.MCPSetting_Customized_READ_WORKSPACE, tc.rows[0])
				user := &asker{answer: &mcp.ElicitResult{Action: "decline"}}
				tool := resultText(t, w.administer(t, user, tc.operation, tc.body))
				refused := resultText(t, w.call(t, nil, "call_api", tc.operation, tc.body))
				asked := user.asked.Load() > 0
				require.Equal(t, len(tc.rows) == 1, asked, "%s\n%s", tool, refused)
				require.Equal(t, asked, strings.Contains(refused, "administer_workspace"), "%s\n%s", tool, refused)
				if !asked {
					names := `Service/Get\w+ uses \\?"` + regexp.QuoteMeta(auth.MCPRowLabel(policies))
					require.Regexp(t, names, refused, "the write's own capability is on")
					require.Regexp(t, names, tool)
				}
			}

			w.allow(t, append(tc.rows, storepb.MCPSetting_Customized_READ_WORKSPACE)...)
			res := w.administer(t, &asker{answer: confirmAnswer(confirmChoiceApply)}, tc.operation, tc.body)
			require.False(t, res.IsError, resultText(t, res))
			require.NotContains(t, resultText(t, res), "Not changed")
		})
	}
}

// A policy that is there already is changed with the step for its type, or in
// the console where the session may not read what it would change.
func TestAPolicyThatIsThereNamesAStepTheSessionMayTake(t *testing.T) {
	w := newAdministration(t)
	w.exec(t, `INSERT INTO policy (workspace, resource_type, resource, type, payload, enforce) VALUES
		('ws-test', 'PROJECT', 'projects/hr', 'QUERY_DATA', '{}', true),
		('ws-test', 'PROJECT', 'projects/hr', 'MASKING_EXEMPTION', '{}', true)`)
	writes := []auth.MCPRow{storepb.MCPSetting_Customized_READ_WORKSPACE, storepb.MCPSetting_Customized_MANAGE_DATA_POLICIES, storepb.MCPSetting_Customized_MANAGE_DATA_ACCESS}
	for _, tc := range []struct {
		policy map[string]any
		step   string
	}{
		{map[string]any{"type": "DATA_QUERY", "queryDataPolicy": map[string]any{"disableCopyData": true}}, "with OrgPolicyService/UpdatePolicy"},
		{map[string]any{"type": "MASKING_EXEMPTION", "maskingExemptionPolicy": map[string]any{}}, "with grant_masking_exemption or revoke_masking_exemption"},
	} {
		body := map[string]any{"parent": "projects/hr", "policy": tc.policy}
		w.allow(t, writes...)
		off := resultText(t, w.administer(t, &asker{}, "OrgPolicyService/CreatePolicy", body))
		require.Contains(t, off, "Change it signed in to the Bytebase console")
		w.allow(t, append(writes, storepb.MCPSetting_Customized_READ_POLICIES)...)
		on := resultText(t, w.administer(t, &asker{}, "OrgPolicyService/CreatePolicy", body))
		require.Contains(t, on, "Change it "+tc.step)
	}
}

func TestAWorkloadIdentityNeedsNoRowForMembers(t *testing.T) {
	w := newAdministration(t)
	w.allow(t, storepb.MCPSetting_Customized_READ_WORKSPACE, storepb.MCPSetting_Customized_READ_POLICIES, storepb.MCPSetting_Customized_MANAGE_SERVICE_ACCOUNTS)

	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	res := w.administer(t, user, administerCreateIdentity, identityBody(t, nil))
	require.False(t, res.IsError, resultText(t, res))
	require.Equal(t, int32(1), user.asked.Load())
	require.Contains(t, resultText(t, res), "with the GitOps Service Agent role there")
	require.Equal(t, "1", w.one(t, `SELECT count(*) FROM policy WHERE resource = 'projects/hr' AND payload::text LIKE '%gitopsServiceAgent%'`))

	user = &asker{answer: confirmAnswer(confirmChoiceApply)}
	res = w.administer(t, user, "ProjectService/SetIamPolicy", map[string]any{
		"resource": "projects/hr", "policy": map[string]any{"bindings": []any{map[string]any{"role": "roles/projectOwner", "members": []any{"user:bob@example.com"}}}},
	})
	require.True(t, res.IsError)
	require.Contains(t, resultText(t, res), auth.MCPRowLabel(storepb.MCPSetting_Customized_MANAGE_USERS))
	require.Zero(t, user.asked.Load())
}

// TestApprovalRulesNameTheRowOfTheRulesThatChange edits a rule for role
// requests from a client with no form, which the row for changes would not help.
func TestApprovalRulesNameTheRowOfTheRulesThatChange(t *testing.T) {
	const operation = "SettingService/UpdateSetting"
	body := approvalBody(t, roleRequestRule("roles/projectOwner"))
	w := newAdministration(t)
	read := []auth.MCPRow{storepb.MCPSetting_Customized_READ_WORKSPACE, storepb.MCPSetting_Customized_READ_POLICIES}

	w.allow(t, append(read, storepb.MCPSetting_Customized_MANAGE_DATA_POLICIES)...)
	res := w.administer(t, nil, operation, body)
	require.True(t, res.IsError)
	require.Equal(t, "CONFIRMATION_UNAVAILABLE", resultToolError(t, res).Code, resultText(t, res))

	w.allow(t, append(read, storepb.MCPSetting_Customized_MANAGE_CHANGE_POLICIES)...)
	res = w.administer(t, nil, operation, body)
	require.True(t, res.IsError)
	require.Contains(t, resultText(t, res), auth.MCPRowLabel(storepb.MCPSetting_Customized_MANAGE_DATA_POLICIES))

	// A change to a rule for changes is refused before its contents are.
	w.allow(t, append(read, storepb.MCPSetting_Customized_READ_CHANGES, storepb.MCPSetting_Customized_MANAGE_DATA_POLICIES)...)
	prod := "resource.environment_id == 'prod'"
	for name, rules := range map[string][]*v1pb.WorkspaceApprovalSetting_Rule{
		"a valid rule":                      {changeRule("A", prod, "roles/projectOwner")},
		"an approver that does not exist":   {changeRule("A", prod, "roles/nobody")},
		"an approver written wrong":         {changeRule("A", prod, "projectOwner")},
		"two rules with the same condition": {changeRule("A", prod, "roles/projectOwner"), changeRule("B", prod, "roles/projectOwner")},
		"a rule too long for the form":      {changeRule(strings.Repeat("a long title ", 2000), prod, "roles/projectOwner")},
		"with a rule for role requests":     {changeRule("A", prod, "roles/projectOwner"), roleRequestRule("roles/projectOwner")},
	} {
		for _, user := range []*asker{nil, {}} {
			var issuesRead atomic.Bool
			w.refuse = func(procedure string) error {
				if strings.Contains(procedure, "IssueService") {
					issuesRead.Store(true)
				}
				return nil
			}
			res = w.administer(t, user, operation, approvalBody(t, rules...))
			require.True(t, res.IsError, name)
			require.Equal(t, "PERMISSION_DENIED", resultToolError(t, res).Code, "%s: %s", name, resultText(t, res))
			require.Contains(t, resultText(t, res), auth.MCPRowLabel(storepb.MCPSetting_Customized_MANAGE_CHANGE_POLICIES), name)
			require.False(t, issuesRead.Load(), name)
		}
	}

	// A save that changes no rule needs no particular row, with a form or without.
	w.allow(t, append(read, storepb.MCPSetting_Customized_MANAGE_DATA_POLICIES)...)
	for _, user := range []*asker{nil, {}} {
		res = w.administer(t, user, operation, approvalBody(t))
		require.False(t, res.IsError, resultText(t, res))
		require.Contains(t, resultText(t, res), "Nothing to change")
	}
}

// TestToolDescriptionsNameAnotherToolOnlyWhereThePolicyAllowsIt reads line by
// line, leaving out the parameter tables, which name tools as sources of values.
func TestToolDescriptionsNameAnotherToolOnlyWhereThePolicyAllowsIt(t *testing.T) {
	_, _, session := connectToGatedServer(t, http.NotFoundHandler(), newCustomizedStore(), nil)
	listed, err := session.ListTools(context.Background(), &mcp.ListToolsParams{})
	require.NoError(t, err)
	for _, tool := range listed.Tools {
		requireNamesThePolicy(t, tool.Name, tool.Description, tool.Name)
	}
}

func TestAProposedChangeSaysWhyItsChecksCannotBeRead(t *testing.T) {
	const off = `"Read plans, rollouts, issues and access grants", which this workspace's MCP access policy does not allow`
	stores := newCustomizedStore(storepb.MCPSetting_Customized_READ_CHANGES)
	for _, createRollout := range []bool{true, false} {
		t.Run(fmt.Sprintf("propose_database_change/createRollout %t", createRollout), func(t *testing.T) {
			user := &asker{answer: confirmAnswer(confirmChoiceApply)}
			changes := newChangeMock(employeeDatabase())
			_, _, session := connectToGatedServer(t, changes.handler(), stores, user)

			res := callConfirmedTool(t, session, &mcp.CallToolParams{Name: "propose_database_change", Arguments: map[string]any{
				"database": "employee_db", "sql": "ALTER TABLE t ADD COLUMN c INT", "title": "Add c", "createRollout": createRollout,
			}})
			require.False(t, res.IsError, resultText(t, res))
			require.NotNil(t, changes.getCapturedIssue(), "the change is filed")
			require.Nil(t, changes.getCapturedRollout())
			require.Contains(t, resultText(t, res), off)
			require.Contains(t, resultText(t, res), "the plan check results could not be read")
			require.Contains(t, resultText(t, res), "deferred ("+rolloutNotAllowed+")", "rolling out needs the same capability")
			require.NotContains(t, resultText(t, res), planCheckRunning)
			require.Contains(t, resultText(t, res), "Next action: AWAIT_USER_REQUEST")
			require.Zero(t, user.asked.Load())
		})
	}
	t.Run("query_database files an issue", func(t *testing.T) {
		mock := newConfirmingQueryMock(employeeDatabase())
		mock.changes = newChangeMock(employeeDatabase())
		_, _, session := connectToGatedServer(t, mock, stores, &asker{answer: runAnswer(runChoiceIssue)})

		res := callConfirmedTool(t, session, queryParams("INSERT INTO employee VALUES (1)"))
		require.False(t, res.IsError, resultText(t, res))
		require.NotNil(t, mock.changes.getCapturedIssue(), "the change is filed")
		require.Contains(t, resultText(t, res), off)
		require.NotContains(t, resultText(t, res), "still running")
	})
}

func TestALateAnswerAboutAProposalNamesTheRolloutOnlyWhereItIsAllowed(t *testing.T) {
	const plan = "projects/hr/plans/1"
	for name, tc := range map[string]struct {
		off   []auth.MCPRow
		again bool
	}{
		"rolling out is allowed":                        {nil, true},
		"rolling out was turned off while they thought": {[]auth.MCPRow{storepb.MCPSetting_Customized_ROLL_OUT_CHANGES}, false},
	} {
		t.Run(name, func(t *testing.T) {
			answer := confirmAnswer(confirmChoiceApply)
			s, _, session := connectToGatedServer(t, http.NotFoundHandler(), newCustomizedStore(tc.off...), &asker{answer: answer})
			encoded, err := json.Marshal(&filedProposal{Output: &ChangeOutput{Plan: plan, NextAction: nextActionCreateRollout}})
			require.NoError(t, err)
			filed := base64.RawURLEncoding.EncodeToString(encoded)
			alice := withOAuth2ClientID(withUserEmail(withWorkspaceID(context.Background(), "ws-test"), "alice@example.com"), "client-A")
			state := s.signConfirmationState(alice, proposedRollout(plan, filed), []byte("as shown"), time.Now().Add(-confirmationLifetime-time.Minute))

			res := callConfirmedTool(t, session, &mcp.CallToolParams{
				Name:           "propose_database_change",
				Arguments:      map[string]any{"database": "employee_db", "sql": "SELECT 1", "title": "Read"},
				InputResponses: mcp.InputResponseMap{confirmDecisionRequestID: answer},
				RequestState:   filed + filedStateSeparator + state,
			})
			text := resultText(t, res)
			require.False(t, res.IsError, text)
			require.Contains(t, text, "the user was asked more than 10 minutes ago")
			require.Equal(t, tc.again, strings.Contains(text, "To ask them again, call administer_workspace with RolloutService/CreateRollout"), text)
			require.Equal(t, !tc.again, strings.Contains(text, auth.MCPRowLabel(storepb.MCPSetting_Customized_ROLL_OUT_CHANGES)), text)
			require.NotContains(t, text, "unless the user asks")

			decline := &mcp.ElicitResult{Action: "decline"}
			res = callConfirmedTool(t, session, &mcp.CallToolParams{
				Name:           "propose_database_change",
				Arguments:      map[string]any{"database": "employee_db", "sql": "SELECT 1", "title": "Read"},
				InputResponses: mcp.InputResponseMap{confirmDecisionRequestID: decline},
				RequestState:   filed + filedStateSeparator + state,
			})
			text = resultText(t, res)
			require.Contains(t, text, "the user declined")
			require.Equal(t, tc.again, strings.Contains(text, "Do not roll it out unless the user asks."), text)
		})
	}
}

func TestNoToolAsksWhichDatabaseForARowThatIsOff(t *testing.T) {
	databases := append(employeeDatabase(), makeDatabase("instances/test-pg/databases/employee_db", "instances/test-pg", "projects/hr", "POSTGRES", "ds-2"))
	for _, tc := range []struct {
		off  auth.MCPRow
		call *mcp.CallToolParams
	}{
		{storepb.MCPSetting_Customized_RUN_READ_ONLY_QUERIES, queryParams("SELECT 1")},
		{storepb.MCPSetting_Customized_READ_SCHEMAS, &mcp.CallToolParams{Name: "get_schema", Arguments: map[string]any{"database": "employee_db"}}},
		{storepb.MCPSetting_Customized_PROPOSE_CHANGES, &mcp.CallToolParams{Name: "propose_database_change", Arguments: map[string]any{"database": "employee_db", "sql": "SELECT 1", "title": "Read"}}},
	} {
		t.Run(tc.call.Name, func(t *testing.T) {
			lines := auditLines(t)
			user := &asker{answer: &mcp.ElicitResult{Action: "decline"}}
			s, _, session := connectToGatedServer(t, mockListDatabases(databases), newCustomizedStore(tc.off), user)
			s.profile.RuntimeEnableAuditLogStdout.Store(true)
			res := callConfirmedTool(t, session, tc.call)
			require.True(t, res.IsError)
			require.Contains(t, resultText(t, res), auth.MCPRowLabel(tc.off))
			require.Zero(t, user.asked.Load())
			require.Len(t, lines(), 1, "the refusal is streamed as the gate's is")

			_, _, session = connectToGatedServer(t, mockListDatabases(databases), newCustomizedStore(), user)
			callConfirmedTool(t, session, tc.call)
			require.Equal(t, int32(1), user.asked.Load(), "with the row on, the user is asked")
		})
	}
}

// TestApprovalRulesLeaveOutTheIssuesTheyCannotRead changes the rules in a
// workspace that keeps issues from MCP: the note about them is an extra.
func TestApprovalRulesLeaveOutTheIssuesTheyCannotRead(t *testing.T) {
	approvals := &approvalMock{pendingIssues: []string{"projects/hr/issues/7"}}
	approvals.setStored(fallbackRule())
	call := administerParams(approvalBody(t, fallbackRule(), changeRule("Prod", "resource.environment_id == 'prod'", "roles/workspaceDBA")))
	call.Name = "administer_workspace"
	for _, tc := range []struct {
		name   string
		stores *ceilingStore
		noted  bool
	}{
		{"issues are readable", newCustomizedStore(), true},
		{"issues are off", newCustomizedStore(storepb.MCPSetting_Customized_READ_CHANGES), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			approvals.setStored(fallbackRule())
			user := &asker{answer: confirmAnswer(confirmChoiceApply)}
			_, _, session := connectToGatedServer(t, approvals, tc.stores, user)

			res := callConfirmedTool(t, session, call)
			require.False(t, res.IsError, resultText(t, res))
			require.Equal(t, int32(1), user.asked.Load())
			asked := fmt.Sprint(user.lastParams(t).Message, user.lastParams(t).RequestedSchema)
			require.Equal(t, tc.noted, strings.Contains(asked, "Plan edits recheck your "), asked)
		})
	}
}

func TestQueryFormOffersAnIssueOnlyWhereOneCanBeFiled(t *testing.T) {
	const insert = "INSERT INTO employee VALUES (1)"
	for _, tc := range []struct {
		name    string
		stores  *ceilingStore
		offered bool
	}{
		{"changes can be proposed", newCustomizedStore(), true},
		{"changes cannot be proposed", newCustomizedStore(storepb.MCPSetting_Customized_PROPOSE_CHANGES), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			user := &asker{answer: runAnswer(runChoiceRun)}
			_, _, session := connectToGatedServer(t, newConfirmingQueryMock(employeeDatabase()), tc.stores, user)

			res := callConfirmedTool(t, session, queryParams(insert))
			require.False(t, res.IsError, resultText(t, res))
			asked := fmt.Sprint(user.lastParams(t).RequestedSchema)
			require.Equal(t, tc.offered, strings.Contains(asked, "Create an issue titled"), asked)
		})
	}
}

func TestAProposedChangeStaysFiledWhereItCannotBeRolledOut(t *testing.T) {
	const off = `"Roll out database changes", which this workspace's MCP access policy does not allow`
	for _, createRollout := range []bool{true, false} {
		for _, approval := range []string{"APPROVED", "SKIPPED", "PENDING"} {
			t.Run(fmt.Sprintf("%s/createRollout %t", approval, createRollout), func(t *testing.T) {
				user := &asker{answer: confirmAnswer(confirmChoiceApply)}
				changes := newChangeMock(employeeDatabase())
				changes.issueResponse = defaultIssueResponse(approval)
				_, _, session := connectToGatedServer(t, changes.handler(), newCustomizedStore(storepb.MCPSetting_Customized_ROLL_OUT_CHANGES), user)

				res := callConfirmedTool(t, session, &mcp.CallToolParams{Name: "propose_database_change", Arguments: map[string]any{
					"database": "employee_db", "sql": "ALTER TABLE t ADD COLUMN c INT", "title": "Add c", "createRollout": createRollout,
				}})
				text := resultText(t, res)
				require.False(t, res.IsError, text)
				require.NotNil(t, changes.capturedIssue, "the change is filed")
				require.Nil(t, changes.capturedRollout)
				require.Zero(t, user.asked.Load())
				next := "AWAIT_USER_REQUEST"
				if approval == "PENDING" {
					next = "AWAIT_HUMAN_APPROVAL"
				}
				require.Contains(t, text, "Next action: "+next)
				require.Equal(t, 1, strings.Count(text, off), text)
				structured, ok := res.StructuredContent.(map[string]any)
				require.True(t, ok)
				require.Equal(t, "ROLLOUT_NOT_ALLOWED", structured["rolloutDeferredReason"], "a client may show the model the structured result alone")
			})
		}
	}
}

func TestConfirmedToolsUnderAReadWriteCeiling(t *testing.T) {
	for _, tool := range confirmedTools(t) {
		t.Run(tool.name+"/with the form", func(t *testing.T) {
			lines := auditLines(t)
			user := &asker{answer: confirmAnswer(confirmChoiceApply)}
			s, gated, session := connectToGatedServer(t, tool.api, newCeilingStore(storepb.MCPSetting_READ_WRITE), user)
			s.profile.RuntimeEnableAuditLogStdout.Store(true)

			res := callConfirmedTool(t, session, tool.call)
			require.False(t, res.IsError, resultText(t, res))
			require.Equal(t, int32(1), user.asked.Load())
			require.Positive(t, gated.served.Load())
			require.Equal(t, gated.attempted.Load(), gated.served.Load())
			require.Empty(t, lines())
		})
	}
	for _, tool := range confirmedTools(t) {
		t.Run(tool.name+"/without the form", func(t *testing.T) {
			_, gated, session := connectToGatedServer(t, tool.api, newCeilingStore(storepb.MCPSetting_READ_WRITE), nil)

			res := callConfirmedTool(t, session, tool.call)
			require.True(t, res.IsError)
			refused := resultToolError(t, res)
			require.Equal(t, "CONFIRMATION_UNAVAILABLE", refused.Code)
			require.Equal(t, "this MCP client cannot show the confirmation form "+tool.call.Name+" needs, so "+tool.notDone, refused.Message)
			require.Contains(t, refused.Suggestion, tool.console)
			require.Zero(t, gated.attempted.Load())
		})
	}
}

func TestConfirmedToolsRefuseAWriteWhoseCeilingWasLoweredWhileAsking(t *testing.T) {
	for _, tool := range confirmedTools(t) {
		for _, late := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/after the tool checked %t", tool.name, late), func(t *testing.T) {
				stores := newCeilingStore(storepb.MCPSetting_READ_WRITE)
				lower := func() { stores.set(storepb.MCPSetting_READ_ONLY) }
				user := &asker{answer: confirmAnswer(confirmChoiceApply)}
				_, gated, session := connectToGatedServer(t, tool.api, stores, user)
				user.whileAsked = func() {
					gated.reads.Store(0)
					if late {
						gated.afterRead = lower
					} else {
						lower()
					}
				}

				res := callConfirmedTool(t, session, tool.call)
				require.True(t, res.IsError)
				text := resultText(t, res)
				if refused := (&toolError{}); json.Unmarshal([]byte(text), refused) == nil {
					text = refused.Message
				}
				require.Contains(t, text, "MCP capability ceiling is READ_ONLY")
				require.Equal(t, int32(1), user.asked.Load())
				require.Zero(t, gated.served.Load())
				if !late {
					require.Contains(t, text, readOnlyRefusal(tool.procedure))
					require.Zero(t, gated.reads.Load(), "nothing is read once the policy refuses")
					require.Zero(t, gated.attempted.Load())
				}
			})
		}
	}
}

func TestConfirmedToolsReportADeclineAfterTheWriteBecameRefused(t *testing.T) {
	for _, tool := range confirmedTools(t) {
		t.Run(tool.name, func(t *testing.T) {
			stores, license := newCeilingStore(storepb.MCPSetting_READ_WRITE), &testLicense{}
			user := &asker{
				answer: &mcp.ElicitResult{Action: "decline"},
				whileAsked: func() {
					stores.set(storepb.MCPSetting_READ_ONLY)
					license.remove()
				},
			}
			s, gated, session := connectToGatedServer(t, tool.api, stores, user)
			s.checkFeature = license.checkFeature

			res := callConfirmedTool(t, session, tool.call)
			require.False(t, res.IsError, resultText(t, res))
			require.Contains(t, resultText(t, res), "the user declined")
			require.Zero(t, gated.attempted.Load())
		})
	}
}

// signedWrite is what a form's request state is signed for.
type signedWrite struct{ procedure, resource string }

func (w signedWrite) confirmedProcedure() string { return w.procedure }
func (w signedWrite) confirmedResource() string  { return w.resource }

// The policy may change between a form and its answer, so advice to ask again is
// held to the policy at the time of the answer.
func TestNoAnswerSendsTheAgentToAskAgainForARowTurnedOffMeanwhile(t *testing.T) {
	t.Parallel()
	const issueRow = storepb.MCPSetting_Customized_PROPOSE_CHANGES
	identity, err := parseIdentityCreation(identityBody(t, nil))
	require.NoError(t, err)
	identity.fill()
	asked := func(t *testing.T) []confirmedTool {
		signed := map[string]signedWrite{
			"request_access_grant":                   {procedure: v1connect.AccessGrantServiceCreateAccessGrantProcedure},
			"query_database write":                   {v1connect.SQLServiceQueryProcedure, "instances/prod-pg/databases/employee_db"},
			"administer_workspace rollout":           {v1connect.RolloutServiceCreateRolloutProcedure, "projects/hr-system/plans/2002"},
			"administer_workspace workload identity": {v1connect.WorkloadIdentityServiceCreateWorkloadIdentityProcedure, identity.confirmedResource()},
		}
		var tools []confirmedTool
		for _, tool := range everyTool(t) {
			if w, ok := signed[tool.name]; ok {
				tool.procedure, tool.resource = w.procedure, w.resource
			}
			switch tool.name {
			case "request_access_grant":
				tool.notDone = "no access was requested"
			case "query_database write":
				tool.notDone = "nothing ran and no issue was filed"
			default:
			}
			if tool.procedure != "" {
				tools = append(tools, tool)
			}
		}
		require.Len(t, tools, len(confirmedTools(t))+3)
		approvals := &approvalMock{}
		approvals.setStored(fallbackRule())
		return append(tools, confirmedTool{
			// The approval rules' own form reads the answer to the general one.
			name: "administer_workspace request rules", row: storepb.MCPSetting_Customized_MANAGE_DATA_POLICIES, notDone: "changed", api: approvals,
			procedure: v1connect.SettingServiceUpdateSettingProcedure, resource: approvalSettingName,
			call: &mcp.CallToolParams{Name: "administer_workspace", Arguments: map[string]any{
				"operationId": "SettingService/UpdateSetting", "body": approvalBody(t, fallbackRule(), roleRequestRule("roles/workspaceDBA")),
			}},
		}, confirmedTool{
			name: "administer_workspace catalog", row: storepb.MCPSetting_Customized_MANAGE_DATA_POLICIES, notDone: "nothing changed",
			api:       http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("{}")) }),
			procedure: v1connect.DatabaseCatalogServiceUpdateDatabaseCatalogProcedure,
			call: &mcp.CallToolParams{Name: "administer_workspace", Arguments: map[string]any{"operationId": "DatabaseCatalogService/UpdateDatabaseCatalog", "body": map[string]any{
				"catalog": map[string]any{"name": "instances/pg/databases/a/catalog", "schemas": []any{map[string]any{"name": "public", "tables": []any{map[string]any{"name": "t", "columns": map[string]any{"columns": []any{map[string]any{"name": "c", "semanticType": "bb.default"}}}}}}}},
			}}},
		}, confirmedTool{
			name: "administer_workspace tasks", row: storepb.MCPSetting_Customized_ROLL_OUT_CHANGES, api: newRolloutAPI(),
			procedure: v1connect.RolloutServiceBatchRunTasksProcedure, resource: "projects/hr-system/plans/2002",
			call: &mcp.CallToolParams{Name: "administer_workspace", Arguments: map[string]any{"operationId": "RolloutService/BatchRunTasks", "body": map[string]any{
				"parent": "projects/hr-system/plans/2002/rollout/stages/prod", "tasks": []any{"projects/hr-system/plans/2002/rollout/stages/prod/tasks/1"},
			}}},
		})
	}
	require.ElementsMatch(t, slices.Collect(maps.Keys(confirmedWriteCode)), codeThatConfirmsWrites(t), "every place that sends a confirmed write is held by a tool here")
	for code, name := range confirmedWriteCode {
		require.True(t, name == "" || slices.ContainsFunc(asked(t), func(tool confirmedTool) bool { return tool.name == name }), code)
	}
	answers := map[string]struct {
		answer func(confirmedTool) *mcp.ElicitResult
		advice string
	}{
		"change it in chat": {func(confirmedTool) *mcp.ElicitResult { return confirmAnswer(confirmChoiceChange) }, "Ask them what to change"},
		"too late":          {confirmedTool.accept, "the user was asked more than 10 minutes ago"},
	}
	alice := withOAuth2ClientID(withUserEmail(withWorkspaceID(context.Background(), "ws-test"), "alice@example.com"), "client-A")
	late := time.Now().Add(-confirmationLifetime - time.Minute)
	answeredAt := func(t *testing.T, tool confirmedTool, stores *ceilingStore, answer *mcp.ElicitResult, askedAt time.Time) (*mcp.CallToolResult, *gatedAPI) {
		user := &asker{answer: answer}
		s, gated, session := connectToGatedServer(t, tool.api, stores, user)
		gated.readsDown = tool.readsDown
		tool.call.InputResponses = mcp.InputResponseMap{confirmDecisionRequestID: answer}
		tool.call.RequestState = s.signConfirmationState(alice, signedWrite{tool.procedure, tool.resource}, []byte("as shown"), askedAt)
		res := callConfirmedTool(t, session, tool.call)
		require.Zero(t, user.asked.Load(), "the answer is read, not asked for again")
		require.Zero(t, gated.served.Load(), tool.name)
		return res, gated
	}
	answered := func(t *testing.T, tool confirmedTool, stores *ceilingStore, answer *mcp.ElicitResult) *mcp.CallToolResult {
		res, _ := answeredAt(t, tool, stores, answer, late)
		return res
	}
	for name, tc := range answers {
		for i, tool := range asked(t) {
			t.Run(tool.name+"/"+name, func(t *testing.T) {
				t.Parallel()
				require.Contains(t, resultText(t, answered(t, asked(t)[i], newCustomizedStore(), tc.answer(tool))), tc.advice)

				text := resultText(t, answered(t, tool, newCustomizedStore(tool.row), tc.answer(tool)))
				require.Contains(t, text, auth.MCPRowLabel(tool.row))
				require.NotContains(t, text, tc.advice)
				require.NotContains(t, text, "again")
				require.Equal(t, name == "change it in chat", strings.Contains(text, "the user wants to change this request"), text)
			})
		}
	}

	// The gate refuses a read whose row is off, which would hide a tool that leaves
	// the row out, so the reads fail before it.
	readsFail := func(tool confirmedTool, status int) confirmedTool {
		tool.readsDown = status
		return tool
	}

	// Whatever row keeps a new call from asking also keeps the answer from
	// advising one, such as the row of something the tool reads to ask.
	for _, off := range auth.MCPAllowedRows(&storepb.MCPSetting{Capability: storepb.MCPSetting_READ_WRITE}, "") {
		if off == storepb.MCPSetting_Customized_READ_WORKSPACE {
			continue // The policy page keeps it on.
		}
		t.Run("without "+auth.MCPRowLabel(off), func(t *testing.T) {
			t.Parallel()
			for i, tool := range asked(t) {
				_, _, session := connectToGatedServer(t, tool.api, newCustomizedStore(off), &asker{answer: &mcp.ElicitResult{Action: "decline"}})
				refused := strings.Contains(resultText(t, callConfirmedTool(t, session, tool.call)), auth.MCPRowLabel(off))
				// Only the real server reads what the statement does.
				refused = refused || tool.name == "query_database write" && off == tool.row
				for name, tc := range answers {
					if !refused && name == "too late" {
						continue // The same check decides, and each call opens a server.
					}
					// A tool that cannot read what it asks about holds the answer to the
					// same rows, no fewer and no more.
					text := allText(answered(t, readsFail(asked(t)[i], http.StatusNotFound), newCustomizedStore(off), tc.answer(tool)))
					if tool.name == "query_database write" && name == "too late" {
						// It finds the database first, and advises nothing without it.
						require.Contains(t, text, tool.notDone)
						require.NotContains(t, text, tc.advice)
						continue
					}
					require.Equal(t, refused, strings.Contains(text, auth.MCPRowLabel(off)), "%s/%s: %s", tool.name, name, text)
					require.Equal(t, !refused, strings.Contains(text, tc.advice), "%s/%s: %s", tool.name, name, text)
				}
				// Another client would not help while the policy keeps the form away.
				noForm := asked(t)[i]
				_, _, session = connectToGatedServer(t, noForm.api, newCustomizedStore(off), nil)
				if text := resultText(t, callConfirmedTool(t, session, noForm.call)); strings.Contains(text, "CONFIRMATION_UNAVAILABLE") {
					require.False(t, refused, "%s: %s", tool.name, text)
				}
				if !refused {
					continue
				}
				for name, tc := range answers {
					text := resultText(t, answered(t, asked(t)[i], newCustomizedStore(off), tc.answer(tool)))
					require.Contains(t, text, auth.MCPRowLabel(off), "%s/%s", tool.name, name)
					require.NotContains(t, text, tc.advice, "%s/%s", tool.name, name)
					require.Equal(t, name == "change it in chat", strings.Contains(text, "the user wants to change this request"), "%s/%s: %s", tool.name, name, text)
					if tool.name == "administer_workspace workload identity" && off != tool.row {
						require.Contains(t, text, v1connect.ProjectServiceGetIamPolicyProcedure+" uses", "%s: the create's own row is on", name)
					}
				}
			}
		})
	}

	t.Run("a decline reads nothing", func(t *testing.T) {
		t.Parallel()
		for _, tool := range asked(t) {
			res, gated := answeredAt(t, tool, newCustomizedStore(), &mcp.ElicitResult{Action: "decline"}, time.Now())
			require.Contains(t, resultText(t, res), "the user declined", tool.name)
			require.False(t, res.IsError, tool.name)
			require.Zero(t, gated.reads.Load(), tool.name)
			require.Zero(t, gated.attempted.Load(), tool.name)
		}
	})

	for _, status := range []int{http.StatusForbidden, http.StatusNotFound, http.StatusInternalServerError} {
		t.Run(fmt.Sprintf("every read fails with %d", status), func(t *testing.T) {
			t.Parallel()
			failing := func(t *testing.T, i int) confirmedTool { return readsFail(asked(t)[i], status) }
			for i, tool := range asked(t) {
				change := answers["change it in chat"]
				text := resultText(t, answered(t, failing(t, i), newCustomizedStore(), change.answer(tool)))
				require.Contains(t, text, "the user wants to change this request", tool.name)
				require.Equal(t, !strings.Contains(text, "the read failed"), strings.Contains(text, change.advice), "%s: %s", tool.name, text)
				if status != http.StatusForbidden {
					require.Contains(t, text, change.advice, "%s: only a refusal keeps the user from asking for a change", tool.name)
				}

				if tool.notDone == "" {
					continue // It reads nothing before the write, whose digest the server compares.
				}
				res, _ := answeredAt(t, failing(t, i), newCustomizedStore(), tool.accept(), time.Now())
				if text := allText(res); strings.Contains(text, "the read failed") {
					require.True(t, res.IsError, tool.name)
					require.Contains(t, text, tool.notDone, tool.name)
				}
			}
		})
	}

	t.Run("the policy cannot be read", func(t *testing.T) {
		t.Parallel()
		for i, tool := range asked(t) {
			for name, tc := range answers {
				failed := false
				// Each read but the first of the call, which lets the call in at all.
				for n := int32(1); ; n++ {
					tool, stores, answer := asked(t)[i], newCustomizedStore(), tc.answer(tool)
					s, _, session := connectToGatedServer(t, tool.api, stores, &asker{answer: answer})
					tool.call.InputResponses = mcp.InputResponseMap{confirmDecisionRequestID: answer}
					tool.call.RequestState = s.signConfirmationState(alice, signedWrite{tool.procedure, tool.resource}, []byte("as shown"), late)
					stores.readable.Store(stores.reads.Load() + n)
					res := callConfirmedTool(t, session, tool.call)
					if stores.reads.Load() <= stores.readable.Load() {
						break
					}
					failed = true
					text := allText(res)
					require.True(t, res.IsError, "%s/%s", tool.name, name)
					require.NotContains(t, text, tc.advice, "%s/%s", tool.name, name)
					require.NotContains(t, text, "again", "%s/%s", tool.name, name)
					require.Equal(t, name == "change it in chat", strings.Contains(text, "the user wants to change this request"), "%s/%s: %s", tool.name, name, text)
				}
				require.True(t, failed, "%s/%s reads the policy", tool.name, name)
			}
		}
	})

	// The user answers a real form, and each request the tool sends before the
	// confirmed write fails in turn: from the start, or once the user has answered.
	stopped := map[int]string{http.StatusUnauthorized: "PERMISSION_DENIED", http.StatusForbidden: "PERMISSION_DENIED", http.StatusServiceUnavailable: "CEILING_UNAVAILABLE"}
	for _, tc := range []struct {
		status  int
		atStart bool
		notRun  bool
	}{
		{status: http.StatusBadRequest}, {status: http.StatusInternalServerError}, {status: http.StatusGatewayTimeout},
		{status: http.StatusForbidden}, {status: http.StatusServiceUnavailable},
		{status: http.StatusUnauthorized, atStart: true}, {status: http.StatusForbidden, atStart: true}, {status: http.StatusServiceUnavailable, atStart: true},
		{status: http.StatusInternalServerError, atStart: true}, {status: http.StatusGatewayTimeout, atStart: true},
		{status: http.StatusInternalServerError, notRun: true}, {status: http.StatusInternalServerError, atStart: true, notRun: true},
	} {
		status := tc.status
		t.Run(fmt.Sprintf("a request before the write fails with %d/before the form %t/not run %t", status, tc.atStart, tc.notRun), func(t *testing.T) {
			t.Parallel()
			want := stopped[status]
			if tc.notRun {
				want = "CEILING_UNAVAILABLE"
			}
			for i := range asked(t) {
				for n := int32(1); ; n++ {
					tool := asked(t)[i]
					if tool.name == "request_access_grant" || tool.name == "administer_workspace catalog" {
						tool.api = questioningAPI{next: tool.api}
					}
					failing := &failNth{next: tool.api, n: n, status: status, notRun: tc.notRun}
					failing.armed.Store(tc.atStart)
					var asking atomic.Bool
					tool.api = failing
					_, _, session := connectToGatedServer(t, tool.api, newCustomizedStore(), &asker{answer: tool.accept(), whileAsked: func() {
						asking.Store(true)
						failing.armed.Store(true)
					}})
					res := callConfirmedTool(t, session, tool.call)
					require.True(t, failing.armed.Load(), "%s: the user is asked: %s", tool.name, resultText(t, res))
					failed := failing.failed.Load()
					if failed == nil {
						break
					}
					// These learn whether to ask by sending the write itself, so a failure
					// can follow what it saved.
					sentUnasked := !asking.Load() && *failed == tool.procedure && slices.Contains([]string{
						"query_database write", "request_access_grant", "administer_workspace rollout", "administer_workspace request rules", "administer_workspace catalog",
					}, tool.name)
					if !failing.wrote.Load() && !sentUnasked {
						assert.True(t, res.IsError, "%s, request %d", tool.name, n)
						assert.NotContains(t, allText(res), "may have", "%s, request %d", tool.name, n)
						if !tc.atStart {
							assert.Contains(t, allText(res), tool.notDone, "%s, request %d", tool.name, n)
						}
						if code := want; code != "" {
							text := allText(res)
							refused := &toolError{}
							_ = json.Unmarshal([]byte(text[max(strings.Index(text, "{"), 0):]), refused)
							assert.Equal(t, code, refused.Code, "%s, request %d: %s", tool.name, n, text)
							if !tc.atStart && tool.name != "query_database write" {
								assert.Equal(t, code == "PERMISSION_DENIED", strings.Contains(refused.Suggestion, "Bytebase console"), "%s, request %d: %s", tool.name, n, text)
							}
						}
					}
					if sentUnasked && want != "" && tool.name != "query_database write" {
						assert.Equal(t, want, resultToolError(t, res).Code, "%s, request %d", tool.name, n)
					}
				}
			}
		})
	}

	// Every tool reads the failure of its write the same way.
	for _, tc := range []struct {
		status int
		notRun bool
	}{
		{status: http.StatusUnauthorized}, {status: http.StatusForbidden}, {status: http.StatusServiceUnavailable, notRun: true},
		{status: http.StatusInternalServerError}, {status: http.StatusInternalServerError, notRun: true}, {status: noAnswerStatus},
	} {
		status := tc.status
		t.Run(fmt.Sprintf("the confirmed write fails with %d/not run %t", status, tc.notRun), func(t *testing.T) {
			t.Parallel()
			want := stopped[status]
			if tc.notRun {
				want = "CEILING_UNAVAILABLE"
			}
			for _, tool := range asked(t) {
				if slices.Contains([]string{"request_access_grant", "administer_workspace catalog", "administer_workspace request rules"}, tool.name) {
					tool.api = questioningAPI{next: tool.api}
				}
				failing := &failNth{next: tool.api, status: status, notRun: tc.notRun, onWrite: true}
				failing.armed.Store(true)
				s, _, session := connectToGatedServer(t, failing, newCustomizedStore(), &asker{answer: tool.accept()})
				if status == noAnswerStatus {
					s.internalAPITimeoutOverride = 500 * time.Millisecond
				}
				res := callConfirmedTool(t, session, tool.call)
				text := allText(res)
				require.NotNil(t, failing.failed.Load(), "%s: the write arrives: %s", tool.name, text)
				assert.True(t, res.IsError, tool.name)
				ownWords := tool.name == "query_database write" && !tc.notRun
				if code := want; code != "" && !ownWords {
					refused := &toolError{}
					_ = json.Unmarshal([]byte(text[max(strings.Index(text, "{"), 0):]), refused)
					assert.Equal(t, code, refused.Code, "%s: %s", tool.name, text)
					assert.NotContains(t, text, "may have", tool.name)
				}
				if !tc.notRun && (status == http.StatusInternalServerError || status == noAnswerStatus) {
					assert.Regexp(t, "may have|could not confirm|"+regexp.QuoteMeta(whatRanUnknown), text, tool.name)
					assert.NotContains(t, text, "nothing changed", tool.name)
				}
			}
		})
	}

	// What was saved stays saved, whatever the tool cannot read afterwards.
	for _, status := range []int{http.StatusForbidden, http.StatusServiceUnavailable, http.StatusInternalServerError} {
		t.Run(fmt.Sprintf("a request after the write fails with %d", status), func(t *testing.T) {
			t.Parallel()
			failed := 0
			for _, tool := range asked(t) {
				if slices.Contains([]string{"request_access_grant", "administer_workspace catalog", "administer_workspace request rules"}, tool.name) {
					tool.api = questioningAPI{next: tool.api}
				}
				failing := &failNth{next: tool.api, status: status, afterWrite: true}
				failing.armed.Store(true)
				_, _, session := connectToGatedServer(t, failing, newCustomizedStore(), &asker{answer: tool.accept()})
				res := callConfirmedTool(t, session, tool.call)
				require.True(t, failing.wrote.Load(), tool.name)
				assert.False(t, res.IsError, "%s: %s", tool.name, allText(res))
				if tool.notDone != "" {
					assert.NotContains(t, allText(res), tool.notDone, tool.name)
				}
				if failing.failed.Load() != nil {
					failed++
				}
			}
			require.Positive(t, failed, "some tool sends a request after its write")
		})
	}

	t.Run("the project check fails", func(t *testing.T) {
		t.Parallel()
		for _, tool := range asked(t) {
			if tool.notDone == "" || slices.Contains([]string{"request_access_grant", "query_database write", "administer_workspace catalog", "administer_workspace request rules"}, tool.name) {
				continue // Checked elsewhere, or by the server alone.
			}
			answer := confirmAnswer(confirmChoiceChange)
			s, _, session := connectToGatedServer(t, tool.api, newCustomizedStore(), &asker{answer: answer})
			s.checkProjectLimit = func(context.Context, string, *storepb.MCPSetting, []string, string, proto.Message) error {
				return errors.New("the store is down")
			}
			tool.call.InputResponses = mcp.InputResponseMap{confirmDecisionRequestID: answer}
			tool.call.RequestState = s.signConfirmationState(alice, signedWrite{tool.procedure, tool.resource}, []byte("as shown"), time.Now())
			text := resultText(t, callConfirmedTool(t, session, tool.call))
			require.Contains(t, text, "the user wants to change this request", tool.name)
			require.Contains(t, text, "the store is down", tool.name)
		}
	})

	t.Run("a late Create an issue", func(t *testing.T) {
		t.Parallel()
		for _, tool := range asked(t) {
			if tool.name == "query_database write" {
				text := resultText(t, answered(t, tool, newCustomizedStore(issueRow), runAnswer(runChoiceIssue)))
				require.Contains(t, text, auth.MCPRowLabel(issueRow))
				require.Contains(t, text, "nothing ran and no issue was filed")
				require.Contains(t, text, "tell the user that it cannot be sent from here")
				require.NotContains(t, text, "again")
			}
		}
	})
}

func TestAnAnswerAboutARolloutIsHeldToTheProjectsMCPMayReach(t *testing.T) {
	alice := withOAuth2ClientID(withUserEmail(withWorkspaceID(context.Background(), "ws-test"), "alice@example.com"), "client-A")
	const plan = "projects/hr-system/plans/2002"
	for procedure, body := range map[string]map[string]any{
		v1connect.RolloutServiceCreateRolloutProcedure: {"parent": plan},
		v1connect.RolloutServiceBatchRunTasksProcedure: {"parent": plan + "/rollout/stages/prod", "tasks": []any{plan + "/rollout/stages/prod/tasks/1"}},
	} {
		for _, reached := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/reached %t", procedure, reached), func(t *testing.T) {
				answer := confirmAnswer(confirmChoiceChange)
				s, _, session := connectToGatedServer(t, newRolloutAPI(), newCustomizedStore(), &asker{answer: answer})
				s.checkProjectLimit = func(_ context.Context, _ string, _ *storepb.MCPSetting, _ []string, checked string, request proto.Message) error {
					assert.Equal(t, procedure, checked)
					sent, err := decodeOperation(procedure, body)
					assert.NoError(t, err)
					assert.True(t, proto.Equal(sent, request), "the check reads the plan and every task")
					if reached {
						return nil
					}
					return connect.NewError(connect.CodePermissionDenied, "it reaches a project kept out of MCP")
				}
				res := callConfirmedTool(t, session, &mcp.CallToolParams{
					Name:           "administer_workspace",
					Arguments:      map[string]any{"operationId": strings.TrimPrefix(procedure, "/bytebase.v1."), "body": body},
					InputResponses: mcp.InputResponseMap{confirmDecisionRequestID: answer},
					RequestState:   s.signConfirmationState(alice, signedWrite{procedure, plan}, []byte("as shown"), time.Now()),
				})
				text := resultText(t, res)
				require.Equal(t, reached, strings.Contains(text, "Ask them what to change"), text)
				require.Equal(t, !reached, strings.Contains(text, "PERMISSION_DENIED"), text)
			})
		}
	}
}

func TestAnUnreadablePolicyOffersNoRollout(t *testing.T) {
	stores := newTestServerStore()
	stores.capabilityErr = errors.New("connection refused")
	s, err := newServerWithStore(stores, &config.Profile{Mode: common.ReleaseModeDev, ExternalURL: "https://bb.example.com"}, revalidationSecret, http.NotFoundHandler())
	require.NoError(t, err)

	res, output := s.changeResult(withWorkspaceID(context.Background(), "ws-test"), &ChangeOutput{Plan: "projects/hr/plans/1", NextAction: nextActionCreateRollout}, nil)
	require.Equal(t, nextActionAwaitUser, output.NextAction)
	require.Empty(t, output.RolloutDeferredReason, "nobody knows that the policy refuses it")
	require.NotContains(t, resultText(t, res), "MCP access policy")
}

func TestQueryFormAnswerStandsWhenProposingIsTurnedOnOrOffMeanwhile(t *testing.T) {
	const propose = storepb.MCPSetting_Customized_PROPOSE_CHANGES
	with, without := newCustomizedStore().rows, newCustomizedStore(propose).rows
	const cannotSend = "tell the user that it cannot be sent from here"
	for name, tc := range map[string]struct {
		asked, since []auth.MCPRow
		choice       string
		says         string
		runs         bool
	}{
		"turned off, Run now":         {with, without, runChoiceRun, "Result: 1 rows", true},
		"turned on, Run now":          {without, with, runChoiceRun, "Result: 1 rows", true},
		"turned off, Create an issue": {with, without, runChoiceIssue, cannotSend, false},
	} {
		t.Run(name, func(t *testing.T) {
			var rows atomic.Pointer[[]auth.MCPRow]
			rows.Store(&tc.asked)
			stores := newCustomizedStore()
			stores.rowsNow = func() []auth.MCPRow { return *rows.Load() }
			mock := newConfirmingQueryMock(employeeDatabase())
			mock.changes = newChangeMock(nil)
			user := &asker{answer: runAnswer(tc.choice), whileAsked: func() { rows.Store(&tc.since) }}
			_, _, session := connectToGatedServer(t, mock, stores, user)

			res := callConfirmedTool(t, session, queryParams("INSERT INTO employee VALUES (1)"))
			text := resultText(t, res)
			require.Equal(t, int32(1), user.asked.Load())
			require.Contains(t, text, tc.says)
			calls := mock.calls()
			require.Equal(t, tc.runs, calls[len(calls)-1].Confirmed)
			require.Nil(t, mock.changes.getCapturedSheet())
		})
	}
}

func TestConfirmedToolsRefuseAnUnaskedAnswerUnderAReadOnlyCeiling(t *testing.T) {
	for _, tool := range confirmedTools(t) {
		t.Run(tool.name, func(t *testing.T) {
			user := &asker{answer: confirmAnswer(confirmChoiceApply)}
			_, gated, session := connectToGatedServer(t, tool.api, newCeilingStore(storepb.MCPSetting_READ_ONLY), user)
			tool.call.InputResponses = mcp.InputResponseMap{confirmDecisionRequestID: confirmAnswer(confirmChoiceApply)}
			tool.call.RequestState = "AAAA.1.BBBB"

			res := callConfirmedTool(t, session, tool.call)
			require.True(t, res.IsError)
			require.Contains(t, resultToolError(t, res).Message, readOnlyRefusal(tool.procedure))
			require.Zero(t, user.asked.Load())
			require.Zero(t, gated.attempted.Load())
		})
	}
}

func TestConfirmedToolReportsAnUnreadableCeilingAsAnOutage(t *testing.T) {
	lines := auditLines(t)
	stores := newTestServerStore()
	stores.capabilityErr = errors.New("connection refused")
	mock := changeIssueMock()
	profile := &config.Profile{Mode: common.ReleaseModeDev, ExternalURL: "https://bb.example.com"}
	profile.RuntimeEnableAuditLogStdout.Store(true)
	s, err := newServerWithStore(stores, profile, revalidationSecret, mock)
	require.NoError(t, err)
	s.accessGrantedAtOnce = func(context.Context, string) (string, error) { return "", nil }

	res, _, err := s.handleDecideIssue(withWorkspaceID(context.Background(), "ws-test"), &mcp.CallToolRequest{},
		DecideIssueInput{Issue: decideIssueName, Decision: "approve"})
	require.NoError(t, err)
	refused := resultToolError(t, res)
	require.Equal(t, "CEILING_UNAVAILABLE", refused.Code)
	require.Contains(t, refused.Message, "this workspace's MCP capability ceiling could not be read. Retry shortly")
	require.NotContains(t, resultText(t, res), "connection refused", "the agent gets no storage detail")
	require.Empty(t, lines(), "an outage is not a policy refusal")
	require.Empty(t, mock.calls())
}

func TestConfirmedToolsAskNothingWhenTheCeilingIsLoweredWhilePreparingTheForm(t *testing.T) {
	for _, tool := range confirmedTools(t) {
		if tool.procedure == v1connect.WorkloadIdentityServiceCreateWorkloadIdentityProcedure {
			// Its form is built without reading the API.
			continue
		}
		t.Run(tool.name, func(t *testing.T) {
			stores := newCeilingStore(storepb.MCPSetting_READ_WRITE)
			user := &asker{answer: confirmAnswer(confirmChoiceApply)}
			_, gated, session := connectToGatedServer(t, tool.api, stores, user)
			gated.afterRead = func() { stores.set(storepb.MCPSetting_READ_ONLY) }

			res := callConfirmedTool(t, session, tool.call)
			require.Positive(t, gated.reads.Load())
			require.True(t, res.IsError)
			require.Equal(t, "PERMISSION_DENIED", resultToolError(t, res).Code)
			require.Zero(t, user.asked.Load())
			require.Zero(t, gated.attempted.Load())
		})
	}
}

// ownAnswerCall is a call that ends before its form with an answer of the tool's
// own.
type ownAnswerCall struct {
	api  http.Handler
	call *mcp.CallToolParams
	want string
	// noFormToo is whether a client without the form gets the same answer.
	noFormToo bool
	// reads is whether the answer comes from what is stored.
	reads  bool
	stored int
}

func ownAnswerCalls(t *testing.T) map[string]ownAnswerCall {
	t.Helper()
	administer := func(params *mcp.CallToolParams) *mcp.CallToolParams {
		params.Name = "administer_workspace"
		return params
	}
	decide := func(decision string) *mcp.CallToolParams {
		return &mcp.CallToolParams{Name: "decide_issue", Arguments: map[string]any{"issue": decideIssueName, "decision": decision}}
	}
	unknownType := changeIssueMock()
	unknownType.issue["type"] = "SOMETHING_NEW"
	rule := algMaskingRule("r1", "", `resource.environment_id == "prod"`, fullMaskAlg(""))
	twice := &maskingMock{}
	otherProject := salaryGrant()
	return map[string]ownAnswerCall{
		"decide_issue, an unknown decision": {api: changeIssueMock(), call: decide("maybe"), want: "INVALID_ARGUMENT", noFormToo: true},
		"decide_issue, an unknown type":     {api: unknownType, call: decide("approve"), want: "ISSUE_TYPE_NOT_SUPPORTED", reads: true, stored: 1},
		"grant_masking_exemption, another project's database": {
			api:  &policyMock{databaseProject: "projects/finance"},
			call: &mcp.CallToolParams{Name: "grant_masking_exemption", Arguments: otherProject}, want: "INVALID_ARGUMENT", noFormToo: true, reads: true,
		},
		"revoke_masking_exemption, no match": {
			api: &policyMock{}, call: &mcp.CallToolParams{Name: "revoke_masking_exemption", Arguments: map[string]any{
				"project": "projects/hr", "member": "user:bob@example.com", "condition": "",
			}}, want: "NOT_FOUND", noFormToo: true, reads: true,
		},
		"masking rules, the same condition twice": {
			api: twice, call: administer(maskingParams(maskingBody(t, maskingRequest(true, rule,
				algMaskingRule("r2", "", `resource.environment_id == "prod"`, fullMaskAlg("")))))), want: "DUPLICATE_CONDITION", reads: true,
		},
		"an instance, no username": {
			api: newInstanceMock(), call: administer(instanceParams(instanceBody(t, func(_, _, dataSource map[string]any) { delete(dataSource, "username") }))),
			want: "INVALID_REQUEST", noFormToo: true,
		},
		"an identity, a request that is not one": {
			api: newIdentityMock(), call: administer(identityParams(identityBody(t, func(request, _ map[string]any) { request["parent"] = 7 }))),
			want: "INVALID_REQUEST", noFormToo: true,
		},
	}
}

// A request that cannot be made as it is written says so under any policy. What is
// stored answers only a write the policy allows, with or without the license.
func TestConfirmedToolsKeepTheirOwnAnswers(t *testing.T) {
	for _, ceiling := range []storepb.MCPSetting_Capability{storepb.MCPSetting_READ_ONLY, storepb.MCPSetting_READ_WRITE} {
		for _, licensed := range []bool{true, false} {
			for _, canShow := range []bool{true, false} {
				for name, tc := range ownAnswerCalls(t) {
					if !canShow && !tc.noFormToo {
						continue
					}
					name += "/" + ceiling.String()
					if licensed {
						name += "/licensed"
					} else {
						name += "/unlicensed"
					}
					if canShow {
						name += "/with the form"
					} else {
						name += "/without the form"
					}
					t.Run(name, func(t *testing.T) {
						lines := auditLines(t)
						stores := newCeilingStore(ceiling)
						license := &testLicense{}
						license.removed.Store(!licensed)
						var client *asker
						if canShow {
							client = &asker{answer: confirmAnswer(confirmChoiceApply)}
						}
						s, gated, session := connectToGatedServer(t, tc.api, stores, client)
						s.checkFeature = license.checkFeature
						s.profile.RuntimeEnableAuditLogStdout.Store(true)

						res := callConfirmedTool(t, session, tc.call)
						require.True(t, res.IsError)
						if tc.reads && ceiling == storepb.MCPSetting_READ_ONLY {
							refused := 1
							if resultToolError(t, res).Code == "LICENSE_REQUIRED" {
								require.False(t, licensed)
								refused = 0
							} else {
								require.Equal(t, "PERMISSION_DENIED", resultToolError(t, res).Code)
							}
							require.NotContains(t, resultText(t, res), tc.want)
							require.Zero(t, gated.reads.Load())
							require.Empty(t, stores.auditRows)
							require.Len(t, lines(), refused, "only a refusal by the policy is streamed")
							return
						}
						require.Contains(t, resultText(t, res), tc.want)
						require.NotContains(t, resultText(t, res), "READ_ONLY")
						require.NotContains(t, resultText(t, res), "not licensed")
						require.Zero(t, gated.attempted.Load())
						require.Len(t, stores.auditRows, tc.stored)
						require.Len(t, lines(), tc.stored, "neither check adds a line of its own")
					})
				}
			}
		}
	}
}

func TestAChangeAlreadyInPlaceIsRefusedWhereThePolicyRefusesIt(t *testing.T) {
	rule := algMaskingRule("r1", "", `resource.environment_id == "prod"`, fullMaskAlg(""))
	approvals, maskings := &approvalMock{}, &maskingMock{}
	approvals.setStored(fallbackRule())
	maskings.setStored(rule)
	administer := func(params *mcp.CallToolParams) *mcp.CallToolParams {
		params.Name = "administer_workspace"
		return params
	}
	for name, tc := range map[string]struct {
		api  http.Handler
		call *mcp.CallToolParams
		want string
	}{
		"set_just_in_time_access": {
			api:  &projectMock{enabled: true},
			call: &mcp.CallToolParams{Name: "set_just_in_time_access", Arguments: map[string]any{"project": "projects/hr", "enabled": true}},
			want: "already on",
		},
		"approval rules": {api: approvals, call: administer(administerParams(approvalBody(t, fallbackRule()))), want: "Nothing to change"},
		"masking rules":  {api: maskings, call: administer(maskingParams(maskingBody(t, maskingRequest(false, rule)))), want: "Nothing to change"},
	} {
		for policy, tp := range map[string]struct {
			stores *ceilingStore
			// reason is in the refusal, or "" where the policy allows the change.
			reason string
			// either is named too where a change is allowed by either of two rows.
			either string
		}{
			"Read-write": {stores: newCeilingStore(storepb.MCPSetting_READ_WRITE)},
			"Read-only":  {stores: newCeilingStore(storepb.MCPSetting_READ_ONLY), reason: "READ_ONLY"},
			"Customized, both rows off": {
				stores: newCustomizedStore(storepb.MCPSetting_Customized_MANAGE_DATA_POLICIES, storepb.MCPSetting_Customized_MANAGE_CHANGE_POLICIES),
				reason: auth.MCPRowLabel(storepb.MCPSetting_Customized_MANAGE_DATA_POLICIES),
				either: auth.MCPRowLabel(storepb.MCPSetting_Customized_MANAGE_CHANGE_POLICIES),
			},
		} {
			t.Run(name+"/"+policy, func(t *testing.T) {
				lines := auditLines(t)
				user := &asker{answer: confirmAnswer(confirmChoiceApply)}
				s, gated, session := connectToGatedServer(t, tc.api, tp.stores, user)
				s.profile.RuntimeEnableAuditLogStdout.Store(true)

				res := callConfirmedTool(t, session, tc.call)
				require.Zero(t, user.asked.Load())
				require.Zero(t, gated.attempted.Load())
				if tp.reason == "" {
					require.False(t, res.IsError, resultText(t, res))
					require.Contains(t, resultText(t, res), tc.want)
					require.Empty(t, lines())
					return
				}
				require.True(t, res.IsError, resultText(t, res))
				refused := resultToolError(t, res)
				require.Equal(t, "PERMISSION_DENIED", refused.Code)
				require.Contains(t, refused.Message, tp.reason)
				require.NotContains(t, refused.Message, "not turned on", "it is on")
				if name == "approval rules" {
					require.Contains(t, refused.Message, tp.either)
				}
				require.Len(t, lines(), 1, "the refusal is streamed as the gate's is")
			})
		}
	}
}

func TestConfirmedToolsRefuseAnUnlicensedWriteBeforeTheCeilingAndTheForm(t *testing.T) {
	for _, capability := range []storepb.MCPSetting_Capability{storepb.MCPSetting_READ_ONLY, storepb.MCPSetting_READ_WRITE} {
		for _, canShow := range []bool{true, false} {
			for _, tool := range licensedTools(t) {
				name := tool.name + "/" + capability.String() + "/without the form"
				if canShow {
					name = tool.name + "/" + capability.String() + "/with the form"
				}
				t.Run(name, func(t *testing.T) {
					lines := auditLines(t)
					stores, license := newCeilingStore(capability), &testLicense{}
					license.remove()
					user := &asker{answer: confirmAnswer(confirmChoiceApply)}
					var client *asker
					if canShow {
						client = user
					}
					s, gated, session := connectToGatedServer(t, tool.api, stores, client)
					s.checkFeature = license.checkFeature
					s.profile.RuntimeEnableAuditLogStdout.Store(true)

					res := callConfirmedTool(t, session, tool.call)
					require.True(t, res.IsError)
					require.Equal(t, &toolError{Code: "LICENSE_REQUIRED", Message: tool.notDone + ": " + tool.licenseRefusal()}, resultToolError(t, res))
					require.Zero(t, user.asked.Load(), "no form is sent")
					require.Zero(t, gated.attempted.Load(), "no write is attempted")
					require.Empty(t, lines(), "a license refusal is not a permission denial")
					require.Empty(t, stores.auditRows)
				})
			}
		}
	}
}

func TestConfirmedToolsWithNoFeatureIgnoreTheLicense(t *testing.T) {
	for _, tool := range confirmedTools(t) {
		if tool.feature != v1pb.PlanFeature_FEATURE_UNSPECIFIED {
			continue
		}
		t.Run(tool.name, func(t *testing.T) {
			license := &testLicense{}
			license.remove()
			user := &asker{answer: confirmAnswer(confirmChoiceApply)}
			s, gated, session := connectToGatedServer(t, tool.api, newCeilingStore(storepb.MCPSetting_READ_WRITE), user)
			s.checkFeature = license.checkFeature

			res := callConfirmedTool(t, session, tool.call)
			require.False(t, res.IsError, resultText(t, res))
			require.Equal(t, int32(1), user.asked.Load())
			require.Positive(t, gated.served.Load())
			require.Zero(t, license.checks.Load())
		})
	}
}

func TestConfirmedToolsAskNothingWhenTheLicenseIsRemovedWhilePreparingTheForm(t *testing.T) {
	for _, tool := range licensedTools(t) {
		t.Run(tool.name, func(t *testing.T) {
			license := &testLicense{}
			user := &asker{answer: confirmAnswer(confirmChoiceApply)}
			s, gated, session := connectToGatedServer(t, tool.api, newCeilingStore(storepb.MCPSetting_READ_WRITE), user)
			s.checkFeature = license.checkFeature
			gated.afterRead = license.remove

			res := callConfirmedTool(t, session, tool.call)
			require.Positive(t, gated.reads.Load())
			require.True(t, res.IsError)
			require.Equal(t, "LICENSE_REQUIRED", resultToolError(t, res).Code)
			require.Zero(t, user.asked.Load())
			require.Zero(t, gated.attempted.Load())
		})
	}
}

func TestConfirmedToolsRefuseAnUnaskedAnswerWithoutALicense(t *testing.T) {
	for _, tool := range licensedTools(t) {
		t.Run(tool.name, func(t *testing.T) {
			license := &testLicense{}
			license.remove()
			user := &asker{answer: confirmAnswer(confirmChoiceApply)}
			s, gated, session := connectToGatedServer(t, tool.api, newCeilingStore(storepb.MCPSetting_READ_WRITE), user)
			s.checkFeature = license.checkFeature
			tool.call.InputResponses = mcp.InputResponseMap{confirmDecisionRequestID: confirmAnswer(confirmChoiceApply)}
			tool.call.RequestState = "AAAA.1.BBBB"

			res := callConfirmedTool(t, session, tool.call)
			require.True(t, res.IsError)
			require.Equal(t, "LICENSE_REQUIRED", resultToolError(t, res).Code)
			require.Zero(t, user.asked.Load())
			require.Zero(t, gated.attempted.Load())
		})
	}
}

func TestConfirmedToolsCheckTheProjectLimitBeforeAsking(t *testing.T) {
	const reason = "it reaches a project this workspace keeps out of MCP"
	for _, tool := range confirmedTools(t) {
		t.Run(tool.name, func(t *testing.T) {
			user := &asker{answer: confirmAnswer(confirmChoiceApply)}
			s, gated, session := connectToGatedServerWithScope(t, tool.api, newCeilingStore(storepb.MCPSetting_READ_WRITE), user, auth.MCPScopeReadWrite, "a", "b")
			s.checkProjectLimit = func(_ context.Context, workspace string, settings *storepb.MCPSetting, grantProjects []string, procedure string, request proto.Message) error {
				require.Equal(t, "ws-test", workspace)
				require.Equal(t, storepb.MCPSetting_READ_WRITE, settings.GetCapability())
				// Not require: it would leave the client waiting for an answer.
				assert.Equal(t, []string{"a", "b"}, grantProjects)
				require.Equal(t, tool.procedure, procedure)
				want, err := decodeRequest(procedure, []byte("{}"))
				require.NoError(t, err)
				require.IsType(t, want, request)
				return connect.NewError(connect.CodePermissionDenied, reason)
			}

			res := callConfirmedTool(t, session, tool.call)
			require.True(t, res.IsError)
			refused := resultToolError(t, res)
			require.Equal(t, "PERMISSION_DENIED", refused.Code)
			require.Equal(t, tool.notDone+": "+reason, refused.Message)
			require.Contains(t, refused.Suggestion, tool.console)
			require.Zero(t, user.asked.Load())
			require.Zero(t, gated.attempted.Load())
		})
	}
}

func TestUnlicensedWriteLeavesTheCeilingUnread(t *testing.T) {
	stores, license := newCeilingStore(storepb.MCPSetting_READ_ONLY), &testLicense{}
	license.remove()
	s := newPolicyServer(t, &policyMock{})
	s.store, s.checkFeature = stores, license.checkFeature
	write := &exemptionWrite{policy: exemptionPolicyName}

	err := s.checkBeforeAsking(withWorkspaceID(context.Background(), "ws-test"), write, unaskedWrite{})
	require.ErrorContains(t, err, "LICENSE_REQUIRED")
	require.Zero(t, stores.reads.Load())

	err = s.checkBeforeAsking(context.Background(), write, unaskedWrite{})
	require.ErrorContains(t, err, "no workspace on the session")
	require.Equal(t, int32(1), license.checks.Load(), "a license belongs to a workspace")
}

func TestRefusedWriteNamesItsCallerAsTheAuditInterceptorDoes(t *testing.T) {
	for email, want := range map[string]string{
		"alice@example.com":                  "users/alice@example.com",
		"ci@service.bytebase.com":            "serviceAccounts/ci@service.bytebase.com",
		"ci@hr.service.bytebase.com":         "serviceAccounts/ci@hr.service.bytebase.com",
		journeyFourEmail:                     "workloadIdentities/" + journeyFourEmail,
		"deploy@workload.bytebase.com":       "workloadIdentities/deploy@workload.bytebase.com",
		"service.bytebase.com@example.com":   "users/service.bytebase.com@example.com",
		"mallory@notservice.bytebase.com.co": "users/mallory@notservice.bytebase.com.co",
	} {
		row := newPolicyServer(t, &policyMock{}).refusedWriteRow(withUserEmail(context.Background(), email), &exemptionWrite{policy: exemptionPolicyName}, "")
		require.Equal(t, want, row.User)
	}
}

func TestConfirmedToolsAskNothingTheServerWouldRefuse(t *testing.T) {
	refusing := 0
	for _, tool := range confirmedTools(t) {
		api, ok := tool.api.(interface{ refuseTheSave(status int, why string) })
		if !ok {
			require.Equal(t, "decide_issue", tool.name, "it reads whether the issue can be decided itself")
			continue
		}
		refusing++
		t.Run(tool.name, func(t *testing.T) {
			for status, code := range map[int]string{
				http.StatusConflict: "REQUEST_REFUSED", http.StatusInternalServerError: "REQUEST_REFUSED",
				http.StatusUnauthorized: "PERMISSION_DENIED", http.StatusForbidden: "PERMISSION_DENIED", http.StatusServiceUnavailable: "CEILING_UNAVAILABLE",
			} {
				api.refuseTheSave(status, "it cannot be saved")
				user := &asker{answer: confirmAnswer(confirmChoiceApply)}
				_, gated, session := connectToGatedServer(t, tool.api, newCeilingStore(storepb.MCPSetting_READ_WRITE), user)

				res := callConfirmedTool(t, session, tool.call)
				require.True(t, res.IsError)
				refused := resultToolError(t, res)
				require.Equal(t, code, refused.Code, status)
				require.Equal(t, fmt.Sprintf("%s: HTTP %d: it cannot be saved", tool.notDone, status), refused.Message)
				require.Equal(t, code == "PERMISSION_DENIED", strings.Contains(refused.Suggestion, "Bytebase console"), status)
				require.Zero(t, user.asked.Load(), "no form is sent")
				require.Zero(t, gated.attempted.Load(), "no write is attempted")
			}
		})
	}
	require.Equal(t, 7, refusing)
}
