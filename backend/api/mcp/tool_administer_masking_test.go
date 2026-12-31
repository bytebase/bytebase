package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/bytebase/bytebase/backend/api/auth"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/config"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
)

const (
	administerUpdatePolicy = "OrgPolicyService/UpdatePolicy"
	maskingPolicyName      = "workspaces/ws-test/policies/masking_rule"
	journeyCondition       = `resource.environment_id == "prod" && resource.column_name in ["birth_date", "gender", "amount"]`
)

type maskingMock struct {
	mu      sync.Mutex
	stored  *v1pb.MaskingRulePolicy
	types   []*v1pb.SemanticTypeSetting_SemanticType
	updates []approvalCall
	serverCheck
}

func (m *maskingMock) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	m.mu.Lock()
	defer m.mu.Unlock()
	notFound := func() {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"code":"not_found","message":"not found"}`))
	}
	switch r.URL.Path {
	case v1connect.OrgPolicyServiceGetPolicyProcedure:
		if m.stored == nil {
			notFound()
			return
		}
		body, _ := protojson.Marshal(&v1pb.Policy{Name: maskingPolicyName, Type: v1pb.PolicyType_MASKING_RULE,
			Policy: &v1pb.Policy_MaskingRulePolicy{MaskingRulePolicy: m.stored}})
		_, _ = w.Write(body)
	case v1connect.SettingServiceGetSettingProcedure:
		if m.types == nil {
			notFound()
			return
		}
		body, _ := protojson.Marshal(&v1pb.Setting{Name: common.SettingNamePrefix + v1pb.Setting_SEMANTIC_TYPES.String(),
			Value: &v1pb.SettingValue{Value: &v1pb.SettingValue_SemanticType{SemanticType: &v1pb.SemanticTypeSetting{Types: m.types}}}})
		_, _ = w.Write(body)
	case v1connect.OrgPolicyServiceUpdatePolicyProcedure:
		call := approvalCall{preview: auth.IsMCPFormPreview(r.Context())}
		_ = json.NewDecoder(r.Body).Decode(&call.body)
		if confirmed, ok := auth.MCPConfirmedDecisionFromContext(r.Context()); ok {
			call.confirmed = &confirmed
		}
		if m.answer(w, r, call.body) {
			return
		}
		m.updates = append(m.updates, call)
		_, _ = w.Write([]byte(`{"name":"` + maskingPolicyName + `"}`))
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (m *maskingMock) calls() []approvalCall {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.updates)
}

func (m *maskingMock) setStored(rules ...*v1pb.MaskingRulePolicy_MaskingRule) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stored = &v1pb.MaskingRulePolicy{Rules: rules}
}

func (m *maskingMock) reset(stored []*v1pb.MaskingRulePolicy_MaskingRule, types []*v1pb.SemanticTypeSetting_SemanticType) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if stored == nil {
		m.stored = nil
	} else {
		m.stored = &v1pb.MaskingRulePolicy{Rules: stored}
	}
	m.types = types
	m.updates = nil
}

func resetAsker(a *asker, answer *mcp.ElicitResult, whileAsked func()) {
	a.mu.Lock()
	a.last = nil
	a.mu.Unlock()
	a.asked.Store(0)
	a.answer = answer
	a.whileAsked = whileAsked
}

func connectToMaskingServer(t *testing.T, mock *maskingMock, opts *mcp.ClientOptions) (*Server, *mcp.ClientSession) {
	t.Helper()
	profile := &config.Profile{Mode: common.ReleaseModeDev, ExternalURL: "https://bb.example.com"}
	s, err := newServerWithStore(newTestServerStore(), profile, revalidationSecret, mock)
	require.NoError(t, err)
	e := echo.New()
	s.RegisterRoutes(e)
	ts := httptest.NewServer(e)
	t.Cleanup(ts.Close)
	token := mintMCPToken(t, "alice@example.com", "client-A", "ws-test", "mcp:read-write", time.Hour)
	return s, connectLegacy(t, ts.URL+mcpResourcePath, token, opts)
}

func signedMaskingState(t *testing.T, s *Server, stored []*v1pb.MaskingRulePolicy_MaskingRule, body map[string]any, askedAt time.Time) string {
	t.Helper()
	change, err := parseMaskingRulesChange(body, "ws-test")
	require.NoError(t, err)
	types := semanticTypesFromSetting(nil)
	diff, err := diffMaskingRules(stored, change.request.GetPolicy().GetMaskingRulePolicy().GetRules(), types, "")
	require.NoError(t, err)
	alice := withOAuth2ClientID(withUserEmail(withWorkspaceID(context.Background(), "ws-test"), "alice@example.com"), "client-A")
	form, err := maskingRulesForm(alice, diff, "")
	require.NoError(t, err)
	return s.signConfirmationState(alice, change, maskingFormDigest(form, change.request, stored, nil), askedAt)
}

func maskingRule(id, title, condition, semanticType string) *v1pb.MaskingRulePolicy_MaskingRule {
	return &v1pb.MaskingRulePolicy_MaskingRule{Id: id, Condition: &expr.Expr{Expression: condition, Title: title}, SemanticType: semanticType} //nolint:staticcheck // tests legacy semantic_type rules
}

func algMaskingRule(id, title, condition string, algorithm *v1pb.Algorithm) *v1pb.MaskingRulePolicy_MaskingRule {
	return &v1pb.MaskingRulePolicy_MaskingRule{Id: id, Condition: &expr.Expr{Expression: condition, Title: title}, Algorithm: algorithm}
}

func fullMaskAlg(sub string) *v1pb.Algorithm {
	return &v1pb.Algorithm{Mask: &v1pb.Algorithm_FullMask_{FullMask: &v1pb.Algorithm_FullMask{Substitution: sub}}}
}

func rangeMaskAlg(slices ...*v1pb.Algorithm_RangeMask_Slice) *v1pb.Algorithm {
	return &v1pb.Algorithm{Mask: &v1pb.Algorithm_RangeMask_{RangeMask: &v1pb.Algorithm_RangeMask{Slices: slices}}}
}

func innerOuterAlg(maskType v1pb.Algorithm_InnerOuterMask_MaskType, prefixLen, suffixLen int32, sub string) *v1pb.Algorithm {
	return &v1pb.Algorithm{Mask: &v1pb.Algorithm_InnerOuterMask_{InnerOuterMask: &v1pb.Algorithm_InnerOuterMask{
		Type: maskType, PrefixLen: prefixLen, SuffixLen: suffixLen, Substitution: sub,
	}}}
}

func sha256Alg() *v1pb.Algorithm {
	return &v1pb.Algorithm{Mask: &v1pb.Algorithm_Sha256Mask{Sha256Mask: &v1pb.Algorithm_SHA256Mask{}}}
}

func md5Alg(salt string) *v1pb.Algorithm {
	return &v1pb.Algorithm{Mask: &v1pb.Algorithm_Md5Mask{Md5Mask: &v1pb.Algorithm_MD5Mask{Salt: salt}}}
}

func maskingRequest(allowMissing bool, rules ...*v1pb.MaskingRulePolicy_MaskingRule) *v1pb.UpdatePolicyRequest {
	return &v1pb.UpdatePolicyRequest{
		Policy: &v1pb.Policy{Name: maskingPolicyName, Type: v1pb.PolicyType_MASKING_RULE,
			Policy: &v1pb.Policy_MaskingRulePolicy{MaskingRulePolicy: &v1pb.MaskingRulePolicy{Rules: rules}}},
		UpdateMask:   &fieldmaskpb.FieldMask{Paths: []string{"masking_rule_policy"}},
		AllowMissing: allowMissing,
	}
}

func maskingBody(t *testing.T, request *v1pb.UpdatePolicyRequest) map[string]any {
	t.Helper()
	encoded, err := protojson.Marshal(request)
	require.NoError(t, err)
	var body map[string]any
	require.NoError(t, json.Unmarshal(encoded, &body))
	return body
}

func maskingParams(body map[string]any) *mcp.CallToolParams {
	return &mcp.CallToolParams{Arguments: map[string]any{"operationId": administerUpdatePolicy, "body": body}}
}

func semanticType(id, title string, algorithm *v1pb.Algorithm) *v1pb.SemanticTypeSetting_SemanticType {
	return &v1pb.SemanticTypeSetting_SemanticType{Id: id, Title: title, Algorithm: algorithm}
}

func columnsCondition(table, prefix string, n int) string {
	terms := make([]string, n)
	for i := range n {
		terms[i] = fmt.Sprintf(`resource.column_name == "%s%02d"`, prefix, i)
	}
	return `resource.table_name == "` + table + `" && (` + strings.Join(terms, " || ") + ")"
}

func TestAdministerMaskingRulesAsksForTheJourneyRuleOnAWorkspaceWithNone(t *testing.T) {
	mock := &maskingMock{}
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})
	body := maskingBody(t, maskingRequest(true, algMaskingRule("7d3c1a52-1f6e-4a5b-9d0e-2b8f4c6a1e09", "Personal data in prod", journeyCondition, fullMaskAlg(""))))

	res := callAdminister(t, session, maskingParams(body))
	require.False(t, res.IsError, resultText(t, res))
	asked := user.lastParams(t)
	title, labels := choiceLabels(t, asked)
	require.Equal(t, "Action", title)
	require.Equal(t, []string{"Save rules", "Change it in chat"}, labels)
	require.Equal(t, strings.Join([]string{
		`Change the masking rules, as alice@example.com?`,
		"Add rule 1 \"Personal data in prod\", Full mask: env \"prod\", any db,",
		"> any table, columns (\"birth_date\", \"gender\", \"amount\")",
	}, "\n"), asked.Message)
	for _, line := range strings.Split(asked.Message, "\n") {
		require.LessOrEqual(t, lineColumns(line), messageLineWidth, line)
	}
	require.Equal(t, "The masking rules, in the order masking tries them:\n"+
		"1. \"Personal data in prod\" (new), Full mask: `"+journeyCondition+"`", unwrapMessage(choiceDescription(t, asked)))
	for _, row := range strings.Split(choiceDescription(t, asked), "\n") {
		require.LessOrEqual(t, lineColumns(row), descriptionLineWidth, row)
	}

	calls := mock.calls()
	require.Len(t, calls, 1)
	require.Equal(t, body, calls[0].body)
	require.Equal(t, &auth.MCPConfirmedDecision{Procedure: v1connect.OrgPolicyServiceUpdatePolicyProcedure, Resource: maskingPolicyName, Actions: []auth.MCPAction{auth.MCPActionManageDataPolicies}}, calls[0].confirmed)
	output, err := json.Marshal(res.StructuredContent)
	require.NoError(t, err)
	require.JSONEq(t, `{"operationId":"OrgPolicyService/UpdatePolicy","changed":true,
		"message":"Applied: the masking rules now hold 1 rule. `+maskingRulesApply+`\nMasking rules: https://bb.example.com/global-masking",
		"link":"https://bb.example.com/global-masking"}`, string(output))
}

func TestAdministerMaskingRulesAuthorsAllV11AlgorithmsAndScopes(t *testing.T) {
	mock := &maskingMock{}
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})
	for name, tc := range map[string]struct {
		rule        *v1pb.MaskingRulePolicy_MaskingRule
		wantPhrase  string
		wantScope   string
		wantUnmasks bool
	}{
		"full mask default":             {algMaskingRule("r1", "All tagged", `resource.semantic_type != ""`, fullMaskAlg("")), `Full mask`, `semantic type is set`, false},
		"full mask custom substitution": {algMaskingRule("r1", "National ID", `resource.semantic_type == "bb.national_id"`, fullMaskAlg("REDACTED")), `Full mask ("REDACTED")`, `semantic type "bb.national_id"`, false},
		"range mask with negative end":  {algMaskingRule("r1", "Card", `resource.semantic_type == "bb.credit_card"`, rangeMaskAlg(&v1pb.Algorithm_RangeMask_Slice{Start: 0, End: -4, Substitution: "*"})), `Partial mask ([0:-4]="*")`, `semantic type "bb.credit_card"`, true},
		"inner outer mask INNER":        {algMaskingRule("r1", "Email", `resource.semantic_type == "bb.email"`, innerOuterAlg(v1pb.Algorithm_InnerOuterMask_INNER, 2, 4, "*")), `Inner mask (prefix 2, suffix 4, "*")`, `semantic type "bb.email"`, true},
		"inner outer mask OUTER":        {algMaskingRule("r1", "Schema PII", `resource.schema_name == "pii" && resource.classification_level > 0 && resource.classification_level <= 2`, innerOuterAlg(v1pb.Algorithm_InnerOuterMask_OUTER, 1, 2, "#")), `Outer mask (prefix 1, suffix 2, "#")`, `any db, schema "pii", classification level > 0 and <= 2`, true},
		"sha256 hash":                   {algMaskingRule("r1", "Phone", `resource.semantic_type == "bb.phone"`, sha256Alg()), `Hash (SHA-256)`, `semantic type "bb.phone"`, true},
	} {
		t.Run(name, func(t *testing.T) {
			mock.reset(nil, nil)
			resetAsker(user, confirmAnswer(confirmChoiceApply), nil)
			body := maskingBody(t, maskingRequest(true, tc.rule))
			res := callAdminister(t, session, maskingParams(body))
			require.False(t, res.IsError, resultText(t, res))
			asked := user.lastParams(t)
			fullText := unwrapMessage(asked.Message + "\n" + choiceDescription(t, asked))
			require.Contains(t, fullText, tc.wantPhrase)
			require.Contains(t, fullText, tc.wantScope)
			require.Equal(t, tc.wantUnmasks, strings.Contains(asked.Message, maskingRulesEffect))
			require.Len(t, mock.calls(), 1)
			require.Equal(t, body, mock.calls()[0].body)
		})
	}
}

func TestAdministerMaskingRulesPreservesUntouchedLegacyRulesAndSupportsMigration(t *testing.T) {
	legacyDefault := maskingRule("r-legacy-1", "Legacy default", `resource.environment_id == "prod"`, "bb.default")
	legacyCustom := maskingRule("r-legacy-2", "Legacy email", `resource.column_name == "email"`, "email")
	legacyMD5 := algMaskingRule("r-legacy-md5", "Legacy MD5", `resource.column_name == "token"`, md5Alg("keep-secret-salt"))
	legacyUnguarded := maskingRule("r-legacy-level", "Legacy level", `resource.classification_level <= 2`, "bb.default-partial")

	mock := &maskingMock{}
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})

	t.Run("untouched legacy rules are preserved verbatim alongside a new algorithm rule", func(t *testing.T) {
		mock.reset([]*v1pb.MaskingRulePolicy_MaskingRule{legacyDefault, legacyCustom, legacyMD5, legacyUnguarded},
			[]*v1pb.SemanticTypeSetting_SemanticType{semanticType("email", "Email", md5Alg(""))})
		resetAsker(user, confirmAnswer(confirmChoiceApply), nil)

		body := maskingBody(t, maskingRequest(false,
			proto.CloneOf(legacyDefault), proto.CloneOf(legacyCustom), proto.CloneOf(legacyMD5), proto.CloneOf(legacyUnguarded),
			algMaskingRule("r-new", "Mask Phone", `resource.semantic_type == "bb.phone"`, sha256Alg()),
		))
		res := callAdminister(t, session, maskingParams(body))
		require.False(t, res.IsError, resultText(t, res))
		asked := user.lastParams(t)
		require.NotContains(t, asked.Message+choiceDescription(t, asked), "keep-secret-salt")
		require.Contains(t, unwrapMessage(asked.Message), `Add rule 5 "Mask Phone", Hash (SHA-256): semantic type "bb.phone"`)
		require.Equal(t, body, mock.calls()[0].body)
	})

	t.Run("migrating a legacy semanticType rule to an explicit algorithm", func(t *testing.T) {
		mock.reset([]*v1pb.MaskingRulePolicy_MaskingRule{legacyDefault, legacyUnguarded}, nil)
		resetAsker(user, confirmAnswer(confirmChoiceApply), nil)

		body := maskingBody(t, maskingRequest(false,
			algMaskingRule("r-legacy-1", "Legacy default", `resource.environment_id == "prod"`, fullMaskAlg("")),
			proto.CloneOf(legacyUnguarded),
		))
		res := callAdminister(t, session, maskingParams(body))
		require.False(t, res.IsError, resultText(t, res))
		asked := user.lastParams(t)
		require.Contains(t, unwrapMessage(asked.Message), `Change mask, legacy "bb.default" (Full mask) to Full mask: env "prod", every column`)
		require.NotContains(t, asked.Message, maskingRulesEffect)
		require.Equal(t, body, mock.calls()[0].body)
	})
}

func TestAdministerMaskingRulesStatesWhatEachMaskDoes(t *testing.T) {
	types := semanticTypesFromSetting([]*v1pb.SemanticTypeSetting_SemanticType{
		semanticType("email", "Email", md5Alg("")),
		semanticType("plain", "Plain", nil),
		semanticType("empty-range", "Empty range", rangeMaskAlg()),
		semanticType("outer-noop", "Outer noop", innerOuterAlg(v1pb.Algorithm_InnerOuterMask_OUTER, 0, 0, "*")),
		semanticType("outer", "Outer", innerOuterAlg(v1pb.Algorithm_InnerOuterMask_OUTER, 1, 0, "*")),
		semanticType("redacted", "Redacted", fullMaskAlg("*")),
		semanticType("bb.default", "Stored default", nil),
	})
	for id, want := range map[string]struct {
		phrase          string
		masksEveryValue bool
	}{
		"bb.default":         {"Full mask", true},
		"redacted":           {`"Redacted" (Full mask)`, true},
		"bb.default-partial": {"Partial mask", false},
		"email":              {`"Email" (Hash (MD5))`, false},
		"plain":              {`"Plain" (masks nothing)`, false},
		"empty-range":        {`"Empty range" (masks nothing)`, false},
		"outer-noop":         {`"Outer noop" (masks nothing)`, false},
		"outer":              {`"Outer" (Inner/Outer mask)`, false},
		"bb.email":           {`"Email" (masks nothing)`, false},
		"bb.typo":            {`"bb.typo" (no such type, masks nothing)`, false},
		"":                   {"no type (each column's own type)", false},
	} {
		rule := maskingRule("r1", "", `resource.environment_id == "prod"`, id)
		diff, err := diffMaskingRules([]*v1pb.MaskingRulePolicy_MaskingRule{rule}, nil, types, "")
		require.NoError(t, err, id)
		require.Equal(t, []formChange{{"Remove, " + want.phrase + ": env \"prod\", every column", true}}, diff.changes, id)
		require.Equal(t, want.masksEveryValue, diff.masksEveryValue(rule), id)
	}
}

func TestAdministerMaskingRulesStatesEachKindOfChange(t *testing.T) {
	types := semanticTypesFromSetting(nil)
	partialAlg := rangeMaskAlg(&v1pb.Algorithm_RangeMask_Slice{Start: 0, End: 4, Substitution: "*"})
	prod := algMaskingRule("r1", "Prod", `resource.environment_id == "prod"`, fullMaskAlg(""))
	test := algMaskingRule("r2", "Test", `resource.environment_id == "test"`, partialAlg)
	legacyProd := maskingRule("r1", "Prod", `resource.environment_id == "prod"`, "bb.default")
	with := func(rule *v1pb.MaskingRulePolicy_MaskingRule, fn func(*v1pb.MaskingRulePolicy_MaskingRule)) *v1pb.MaskingRulePolicy_MaskingRule {
		c := proto.CloneOf(rule)
		fn(c)
		return c
	}
	rules := func(r ...*v1pb.MaskingRulePolicy_MaskingRule) []*v1pb.MaskingRulePolicy_MaskingRule { return r }
	for name, tc := range map[string]struct {
		stored, requested []*v1pb.MaskingRulePolicy_MaskingRule
		want              []formChange
	}{
		"removed":                {rules(prod), nil, []formChange{{"Remove, Full mask: env \"prod\", every column", true}}},
		"full mask added first":  {rules(test), rules(prod, test), []formChange{{"Add rule 1 \"Prod\", Full mask: env \"prod\", every column", false}}},
		"partial mask added end": {rules(prod), rules(prod, test), []formChange{{"Add rule 2 \"Test\", Partial mask ([0:4]=\"*\"): env \"test\", every column", true}}},
		"moved":                  {rules(prod, test), rules(test, prod), []formChange{{"Move to rule 2, Full mask, now behind \"Test\" (Partial mask ([0:4]=\"*\")): env \"prod\", every column", true}}},
		"given partial mask":     {rules(prod), rules(with(prod, func(r *v1pb.MaskingRulePolicy_MaskingRule) { r.Algorithm = proto.CloneOf(partialAlg) })), []formChange{{"Change mask, Full mask to Partial mask ([0:4]=\"*\"): env \"prod\", every column", true}}},
		"given full mask":        {rules(test), rules(with(test, func(r *v1pb.MaskingRulePolicy_MaskingRule) { r.Algorithm = fullMaskAlg("") })), []formChange{{"Change mask, Partial mask ([0:4]=\"*\") to Full mask: env \"test\", every column", false}}},
		"legacy to full mask":    {rules(legacyProd), rules(algMaskingRule("r1", "Prod", `resource.environment_id == "prod"`, fullMaskAlg(""))), []formChange{{"Change mask, legacy \"bb.default\" (Full mask) to Full mask: env \"prod\", every column", false}}},
		"legacy to sha256":       {rules(legacyProd), rules(algMaskingRule("r1", "Prod", `resource.environment_id == "prod"`, sha256Alg())), []formChange{{"Change mask, legacy \"bb.default\" (Full mask) to Hash (SHA-256): env \"prod\", every column", true}}},
		"renamed":                {rules(prod), rules(with(prod, func(r *v1pb.MaskingRulePolicy_MaskingRule) { r.Condition.Title = "Production" })), []formChange{{"Rename to \"Production\": env \"prod\", every column", false}}},
		"partial renamed":        {rules(test), rules(with(test, func(r *v1pb.MaskingRulePolicy_MaskingRule) { r.Condition.Title = "Testing" })), []formChange{{"Rename to \"Testing\": env \"test\", every column", false}}},
		"renamed to no title":    {rules(prod), rules(with(prod, func(r *v1pb.MaskingRulePolicy_MaskingRule) { r.Condition.Title = "" })), []formChange{{"Rename to untitled: env \"prod\", every column", false}}},
		"mask, moved, renamed": {
			rules(test, prod),
			rules(prod, with(test, func(r *v1pb.MaskingRulePolicy_MaskingRule) {
				r.Algorithm = fullMaskAlg("")
				r.Condition.Title = "Testing"
			})),
			[]formChange{{"Change mask, Partial mask ([0:4]=\"*\") to Full mask; move to rule 2, now behind 1 rule with the same mask; rename to \"Testing\": env \"test\", every column", true}},
		},
		"condition changed": {
			rules(prod), rules(algMaskingRule("r3", "Prod", `resource.environment_id == "production"`, fullMaskAlg(""))),
			[]formChange{{"Remove, Full mask: env \"prod\", every column", true}, {"Add rule 1 \"Prod\", Full mask: env \"production\", every column", false}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			diff, err := diffMaskingRules(tc.stored, tc.requested, types, "")
			require.NoError(t, err)
			require.Equal(t, tc.want, diff.changes)
		})
	}
}

func TestAdministerMaskingRulesMoveAndPassedRuleNaming(t *testing.T) {
	types := semanticTypesFromSetting([]*v1pb.SemanticTypeSetting_SemanticType{
		semanticType("email", "Email", md5Alg("")),
		semanticType("plain", "Plain", nil),
		semanticType("redacted", "Redacted", fullMaskAlg("*")),
		semanticType("contact", "Customer contact data", md5Alg("")),
	})
	alice := withUserEmail(context.Background(), "alice@example.com")

	// Move names the rule it passes and remains unambiguous even past the list cut.
	full := maskingRule("r1", "SSN", `resource.column_name == "ssn"`, "bb.default")
	partial := maskingRule("r2", "PII", `resource.column_name in ["email", "ssn"]`, "bb.default-partial")
	diff, err := diffMaskingRules([]*v1pb.MaskingRulePolicy_MaskingRule{full, partial}, []*v1pb.MaskingRulePolicy_MaskingRule{partial, full}, types, "")
	require.NoError(t, err)
	form, err := maskingRulesForm(alice, diff, "")
	require.NoError(t, err)
	require.Contains(t, unwrapMessage(form.message), `Move to rule 2, Full mask, now behind "PII" (Partial mask): any db, any table, column "ssn"`)
	require.Equal(t, "The masking rules, in the order masking tries them:\n"+
		"1. \"PII\" (kept), Partial mask: any db, any table, columns (\"email\", \"ssn\")\n"+
		"2. \"SSN\" (changed), Full mask: `resource.column_name == \"ssn\"`\n"+maskingRulesApply, unwrapMessage(form.description))

	var kept []*v1pb.MaskingRulePolicy_MaskingRule
	for i := range 9 {
		kept = append(kept, maskingRule(fmt.Sprintf("r%d", i), fmt.Sprintf("Rule %d", i+1), fmt.Sprintf(`resource.column_name == "column_%02d"`, i), "bb.default"))
	}
	table := maskingRule("r-table", "Employee table", `resource.table_name == "employee"`, "bb.default-partial")
	for _, tc := range []struct {
		salaryType, want string
	}{
		{"bb.default", `Move to rule 11, Full mask, now behind "Employee table" (Partial mask): any db, "employee"."salary"`},
		{"bb.default-partial", `Move to rule 11, Partial mask, now behind 1 rule with the same mask: any db, "employee"."salary"`},
	} {
		salary := maskingRule("r-salary", "Salary", `resource.table_name == "employee" && resource.column_name == "salary"`, tc.salaryType)
		d, err := diffMaskingRules(slices.Concat(kept, []*v1pb.MaskingRulePolicy_MaskingRule{salary, table}), slices.Concat(kept, []*v1pb.MaskingRulePolicy_MaskingRule{table, salary}), types, "")
		require.NoError(t, err)
		f, err := maskingRulesForm(alice, d, "")
		require.NoError(t, err)
		require.Contains(t, f.description, "... and 3 more rules, tried after these.")
		require.Contains(t, unwrapMessage(f.message), tc.want)
	}

	// Passed-rule width cutoff (passedNameWidth = 48).
	const pad = `resource.table_name == "a_table_with_a_long_name_that_takes_the_row" && resource.schema_name == "a_schema_with_a_long_name_too" && `
	for name, tc := range map[string]struct {
		title, st, want string
	}{
		"title":          {"Emails", "bb.default-partial", `now ahead of "Emails" (Partial mask)`},
		"untitled":       {"", "bb.default-partial", "now ahead of rule 2 (Partial mask)"},
		"custom type":    {"Emails", "contact", `now ahead of "Emails" ("Customer contact data" (Hash (MD5)))`},
		"48 cols":        {strings.Repeat("T", 31), "bb.default-partial", `now ahead of "` + strings.Repeat("T", 31) + `" (Partial mask)`},
		"49 cols":        {strings.Repeat("T", 32), "bb.default-partial", "now ahead of 1 rule with no full mask"},
		"same mask long": {strings.Repeat("T", 60), "bb.default", "now ahead of 1 rule with the same mask"},
	} {
		mover := maskingRule("r-mover", "Mover", `resource.column_name == "mover"`, "bb.default")
		passed := maskingRule("r-passed", tc.title, pad+`resource.column_name == "passed"`, tc.st)
		d, err := diffMaskingRules([]*v1pb.MaskingRulePolicy_MaskingRule{passed, mover}, []*v1pb.MaskingRulePolicy_MaskingRule{mover, passed}, types, "")
		require.NoError(t, err, name)
		require.Equal(t, []formChange{{text: "Move to rule 1, Full mask, " + tc.want + `: any db, any table, column "mover"`, effect: true}}, d.changes, name)
	}

	// Masking-specific weak/same/other passed-rule counts (shared passedSide branches are covered in tool_administer_test.go).
	for name, tc := range map[string]struct {
		mover  string
		passed []string
		want   string
	}{
		"same mask":               {"bb.default", []string{"bb.default", "bb.default"}, "Full mask, now behind 2 rules with the same mask"},
		"hash and partial":        {"bb.default", []string{"email", "bb.default-partial"}, "Full mask, now behind 2 rules with no full mask"},
		"noop, unknown, empty":    {"redacted", []string{"plain", "bb.typo", ""}, `"Redacted" (Full mask), now behind 3 rules with no full mask`},
		"mixed full and weak":     {"bb.default", []string{"bb.default", "email", "", "redacted"}, "Full mask, now behind 4 rules, 2 with no full mask and 1 with other masks"},
		"weak mover behind mixed": {"bb.default-partial", []string{"bb.default-partial", "email", "bb.default"}, "Partial mask, now behind 3 rules, 2 with other masks (1 with no full mask)"},
		"no-type mover same":      {"", []string{"", ""}, "no type (each column's own type), now behind 2 rules with the same mask"},
	} {
		mover := maskingRule("r-mover", "Mover", `resource.column_name == "mover"`, tc.mover)
		var passed []*v1pb.MaskingRulePolicy_MaskingRule
		for i, st := range tc.passed {
			passed = append(passed, maskingRule(fmt.Sprintf("r%d", i), fmt.Sprintf("Rule %d", i+1), fmt.Sprintf(`resource.column_name == "c%d"`, i), st))
		}
		stored := slices.Concat([]*v1pb.MaskingRulePolicy_MaskingRule{mover}, passed)
		requested := slices.Concat(passed, []*v1pb.MaskingRulePolicy_MaskingRule{mover})
		down, err := diffMaskingRules(stored, requested, types, "")
		require.NoError(t, err, name)
		require.Equal(t, []formChange{{text: fmt.Sprintf("Move to rule %d, %s: any db, any table, column \"mover\"", len(requested), tc.want), effect: true}}, down.changes, name)
		up, err := diffMaskingRules(requested, stored, types, "")
		require.NoError(t, err, name)
		require.Equal(t, []formChange{{text: fmt.Sprintf("Move to rule 1, %s: any db, any table, column \"mover\"", strings.Replace(tc.want, "now behind", "now ahead of", 1)), effect: true}}, up.changes, name)
	}
}

func TestAdministerMaskingRulesAddedRuleLineStatesEveryFieldOfTheRule(t *testing.T) {
	covered := map[string]bool{
		"id": true, "condition.expression": true, "condition.title": true, "semantic_type": true,
		"algorithm.full_mask.substitution":  true,
		"algorithm.range_mask.slices.start": true, "algorithm.range_mask.slices.end": true, "algorithm.range_mask.slices.substitution": true,
		"algorithm.md5_mask.salt":               true,
		"algorithm.inner_outer_mask.prefix_len": true, "algorithm.inner_outer_mask.suffix_len": true,
		"algorithm.inner_outer_mask.type": true, "algorithm.inner_outer_mask.substitution": true,
		"algorithm.sha256_mask": true,
	}
	require.ElementsMatch(t, requestRuleFields(maskingRequestFields, maskingRulesPath), slices.Collect(maps.Keys(covered)))

	types := semanticTypesFromSetting(nil)
	alice := withUserEmail(context.Background(), "alice@example.com")
	for name, tc := range map[string]struct {
		alg   *v1pb.Algorithm
		words []string
	}{
		"fullMask":       {fullMaskAlg("###"), []string{"Add rule ", `any db, "payroll"."amount"`, `"Payroll numbers", `, `Full mask ("###")`}},
		"rangeMask":      {rangeMaskAlg(&v1pb.Algorithm_RangeMask_Slice{Start: 1, End: 5, Substitution: "X"}), []string{"Add rule ", `any db, "payroll"."amount"`, `"Payroll numbers", `, `Partial mask ([1:5]="X")`}},
		"innerOuterMask": {innerOuterAlg(v1pb.Algorithm_InnerOuterMask_INNER, 2, 4, "*"), []string{"Add rule ", `any db, "payroll"."amount"`, `"Payroll numbers", `, `Inner mask (prefix 2, suffix 4, "*")`}},
		"sha256Mask":     {sha256Alg(), []string{"Add rule ", `any db, "payroll"."amount"`, `"Payroll numbers", `, `Hash (SHA-256)`}},
	} {
		added := algMaskingRule("r-new", "Payroll numbers", `resource.table_name == "payroll" && resource.column_name == "amount"`, tc.alg)
		for _, kept := range []int{0, 9, 40} {
			var stored []*v1pb.MaskingRulePolicy_MaskingRule
			for i := range kept {
				stored = append(stored, algMaskingRule(fmt.Sprintf("r%d", i), fmt.Sprintf("Rule %d", i+1), fmt.Sprintf(`resource.column_name == "column_%02d"`, i), fullMaskAlg("")))
			}
			for _, place := range []int{0, len(stored)} {
				diff, err := diffMaskingRules(stored, slices.Insert(slices.Clone(stored), place, added), types, "")
				require.NoError(t, err, name)
				require.Len(t, diff.changes, 1)
				for _, w := range tc.words {
					require.Contains(t, diff.changes[0].text, w)
				}
				form, err := maskingRulesForm(alice, diff, "")
				require.NoError(t, err)
				require.Contains(t, unwrapMessage(form.message+"\n"+form.description), diff.changes[0].text)
			}
		}
	}
	diff, err := diffMaskingRules(nil, []*v1pb.MaskingRulePolicy_MaskingRule{algMaskingRule("r-new", "", `resource.column_name == "ssn"`, fullMaskAlg(""))}, types, "")
	require.NoError(t, err)
	require.Equal(t, []formChange{{text: `Add rule 1, Full mask: any db, any table, column "ssn"`}}, diff.changes)
}

func TestMaskingFormDisambiguatesCollidingScopesAndTypeLabels(t *testing.T) {
	types := semanticTypesFromSetting([]*v1pb.SemanticTypeSetting_SemanticType{
		semanticType("card-4", "Card", rangeMaskAlg(&v1pb.Algorithm_RangeMask_Slice{Start: 0, End: 4, Substitution: "*"})),
		semanticType("card-12", "Card", rangeMaskAlg(&v1pb.Algorithm_RangeMask_Slice{Start: 0, End: 12, Substitution: "*"})),
		semanticType("email", "Email", md5Alg("")),
	})
	alice := withUserEmail(context.Background(), "alice@example.com")

	// Colliding custom type labels include their IDs; unique labels omit them.
	for _, tc := range []struct{ id, want string }{
		{"card-4", `Remove, "Card" (Partial mask, ID "card-4"): any db, any table, column "pan"`},
		{"card-12", `Remove, "Card" (Partial mask, ID "card-12"): any db, any table, column "pan"`},
		{"email", `Remove, "Email" (Hash (MD5)): any db, any table, column "pan"`},
	} {
		diff, err := diffMaskingRules([]*v1pb.MaskingRulePolicy_MaskingRule{maskingRule("r1", "Cards", `resource.column_name == "pan"`, tc.id)}, nil, types, "")
		require.NoError(t, err)
		require.Equal(t, tc.want, diff.changes[0].text)
	}

	// Colliding scope spellings fall back to raw CEL on every line and kept row.
	const first, second = `resource.table_name == "pay" && resource.column_name == "amount"`, `resource.column_name in ['amount'] && resource.table_name == "pay"`
	require.Equal(t, scopeText(first), scopeText(second))
	var stored []*v1pb.MaskingRulePolicy_MaskingRule
	for i := range 6 {
		stored = append(stored, maskingRule(fmt.Sprintf("f%d", i), "", fmt.Sprintf(`resource.table_name == "a_table_with_a_long_name_%02d" && resource.column_name == "a_column_with_a_long_name_%02d"`, i, i), "bb.default"))
	}
	stored = append(stored,
		maskingRule("r-first", "", first, "bb.default"),
		maskingRule("r-between", "", `resource.table_name == "pay"`, "bb.default-partial"),
		maskingRule("r-second", "", second, "bb.default"))
	clone := func() []*v1pb.MaskingRulePolicy_MaskingRule {
		out := make([]*v1pb.MaskingRulePolicy_MaskingRule, len(stored))
		for i, r := range stored {
			out[i] = proto.CloneOf(r)
		}
		return out
	}
	for name, change := range map[string]func([]*v1pb.MaskingRulePolicy_MaskingRule, int) []*v1pb.MaskingRulePolicy_MaskingRule{
		"removed": func(r []*v1pb.MaskingRulePolicy_MaskingRule, i int) []*v1pb.MaskingRulePolicy_MaskingRule {
			return slices.Delete(r, i, i+1)
		},
		"migrated": func(r []*v1pb.MaskingRulePolicy_MaskingRule, i int) []*v1pb.MaskingRulePolicy_MaskingRule {
			r[i].SemanticType, r[i].Algorithm = "", sha256Alg() //nolint:staticcheck // exercises legacy rule migration
			return r
		},
		"renamed": func(r []*v1pb.MaskingRulePolicy_MaskingRule, i int) []*v1pb.MaskingRulePolicy_MaskingRule {
			r[i].Condition.Title = "Pay"
			return r
		},
		"moved": func(r []*v1pb.MaskingRulePolicy_MaskingRule, i int) []*v1pb.MaskingRulePolicy_MaskingRule {
			moved := r[i]
			return slices.Insert(slices.Delete(r, i, i+1), 0, moved)
		},
	} {
		var forms []string
		for _, pair := range []struct {
			i    int
			cond string
		}{{6, first}, {8, second}} {
			d, err := diffMaskingRules(stored, change(clone(), pair.i), types, "")
			require.NoError(t, err, name)
			require.True(t, strings.HasSuffix(d.changes[0].text, ": "+conditionText(pair.cond)))
			f, err := maskingRulesForm(alice, d, "")
			require.NoError(t, err)
			forms = append(forms, f.message+"\n"+f.description)
		}
		require.NotEqual(t, forms[0], forms[1], name)
	}

	diff, err := diffMaskingRules(stored, clone()[1:], types, "")
	require.NoError(t, err)
	require.Equal(t, `Remove, Full mask: any db, "a_table_with_a_long_name_00"."a_column_with_a_long_name_00"`, diff.changes[0].text)

	one := []*v1pb.MaskingRulePolicy_MaskingRule{maskingRule("r-first", "", first, "bb.default")}
	diff, err = diffMaskingRules(one, append(slices.Clone(one), algMaskingRule("r-second", "", second, sha256Alg())), types, "")
	require.NoError(t, err)
	require.Equal(t, []formChange{{text: "Add rule 2, Hash (SHA-256): " + conditionText(second), effect: true}}, diff.changes)
	form, err := maskingRulesForm(alice, diff, "")
	require.NoError(t, err)
	require.Contains(t, unwrapMessage(form.description), "1. untitled (kept), Full mask: "+conditionText(first))
}

func TestAdministerMaskingRulesLeavesTheRestToTheGeneralForm(t *testing.T) {
	prod := algMaskingRule("r1", "Prod", `resource.environment_id == "prod"`, fullMaskAlg(""))
	withPolicy := func(fn func(*v1pb.UpdatePolicyRequest)) *v1pb.UpdatePolicyRequest {
		r := maskingRequest(true, proto.CloneOf(prod))
		fn(r)
		return r
	}
	described := algMaskingRule("r9", "Stored", `resource.environment_id == "test"`, fullMaskAlg(""))
	described.Condition.Description = "set through the API"
	located := algMaskingRule("r9", "Stored", `resource.environment_id == "test"`, fullMaskAlg(""))
	located.Condition.Location = "set through the API"
	for name, tc := range map[string]struct {
		stored  []*v1pb.MaskingRulePolicy_MaskingRule
		request *v1pb.UpdatePolicyRequest
	}{
		"another policy":          {request: withPolicy(func(r *v1pb.UpdatePolicyRequest) { r.Policy.Name = "workspaces/ws-test/policies/masking_exemption" })},
		"another workspace":       {request: withPolicy(func(r *v1pb.UpdatePolicyRequest) { r.Policy.Name = "workspaces/ws-other/policies/masking_rule" })},
		"policy type in capitals": {request: withPolicy(func(r *v1pb.UpdatePolicyRequest) { r.Policy.Name = "workspaces/ws-test/policies/MASKING_RULE" })},
		"another policy type":     {request: withPolicy(func(r *v1pb.UpdatePolicyRequest) { r.Policy.Type = v1pb.PolicyType_MASKING_EXEMPTION })},
		"another mask": {request: withPolicy(func(r *v1pb.UpdatePolicyRequest) {
			r.UpdateMask = &fieldmaskpb.FieldMask{Paths: []string{"masking_rule_policy", "enforce"}}
		})},
		"another field alone": {request: withPolicy(func(r *v1pb.UpdatePolicyRequest) {
			r.Policy.Policy, r.UpdateMask = nil, &fieldmaskpb.FieldMask{Paths: []string{"enforce"}}
		})},
		"inherit from parent":          {request: withPolicy(func(r *v1pb.UpdatePolicyRequest) { r.Policy.InheritFromParent = true })},
		"condition description":        {request: maskingRequest(true, described)},
		"stored condition description": {stored: []*v1pb.MaskingRulePolicy_MaskingRule{described}, request: maskingRequest(true, prod)},
		"condition location":           {request: maskingRequest(true, located)},
		"stored condition location":    {stored: []*v1pb.MaskingRulePolicy_MaskingRule{located}, request: maskingRequest(true, prod)},
	} {
		t.Run(name, func(t *testing.T) {
			mock := &maskingMock{}
			mock.handsOver = true
			mock.setStored(tc.stored...)
			user := &asker{answer: confirmAnswer(confirmChoiceApply)}
			_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})
			body := maskingBody(t, tc.request)
			res := callAdminister(t, session, maskingParams(body))
			requireHandedOver(t, res, user, mock.calls(), body)
		})
	}
}

func TestAdministerMaskingRulesRefusesBeforeAsking(t *testing.T) {
	prod := algMaskingRule("r1", "Prod", `resource.environment_id == "prod"`, fullMaskAlg(""))
	withPolicy := func(fn func(*v1pb.UpdatePolicyRequest)) *v1pb.UpdatePolicyRequest {
		r := maskingRequest(true, proto.CloneOf(prod))
		fn(r)
		return r
	}
	bothSet := algMaskingRule("r1", "Both", `resource.environment_id == "prod"`, fullMaskAlg(""))
	bothSet.SemanticType = "bb.default" //nolint:staticcheck // tests rejecting both algorithm and legacy semantic_type

	mock := &maskingMock{}
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})

	for name, tc := range map[string]struct {
		stored  []*v1pb.MaskingRulePolicy_MaskingRule
		none    bool
		request *v1pb.UpdatePolicyRequest
		want    string
	}{
		"no rule list":                        {request: withPolicy(func(r *v1pb.UpdatePolicyRequest) { r.Policy.Policy = nil }), want: "no policy.maskingRulePolicy"},
		"no id":                               {request: maskingRequest(true, algMaskingRule("", "Prod", `resource.environment_id == "prod"`, fullMaskAlg(""))), want: "rule 1 has no id"},
		"duplicate id":                        {request: maskingRequest(true, prod, algMaskingRule("r1", "Test", `resource.environment_id == "test"`, fullMaskAlg(""))), want: "two rules have the id"},
		"kept rule with new id":               {stored: []*v1pb.MaskingRulePolicy_MaskingRule{prod}, request: maskingRequest(true, algMaskingRule("r2", "Prod", `resource.environment_id == "prod"`, fullMaskAlg(""))), want: "the stored rule for that condition has the id"},
		"no condition":                        {request: maskingRequest(true, &v1pb.MaskingRulePolicy_MaskingRule{Id: "r1", Algorithm: fullMaskAlg("")}), want: "rule 1 has no condition"},
		"invalid condition":                   {request: maskingRequest(true, algMaskingRule("r1", "", `resource.environment == "prod"`, fullMaskAlg(""))), want: "is not a masking rule condition"},
		"duplicate requested condition":       {request: maskingRequest(true, prod, algMaskingRule("r2", "Again", `resource.environment_id == "prod"`, fullMaskAlg(""))), want: "two requested masking rules have the condition"},
		"duplicate stored condition":          {stored: []*v1pb.MaskingRulePolicy_MaskingRule{prod, algMaskingRule("r2", "Again", `resource.environment_id == "prod"`, fullMaskAlg(""))}, request: maskingRequest(true, prod), want: "two stored masking rules have the condition"},
		"missing policy without allowMissing": {none: true, request: maskingRequest(false, prod), want: "allowMissing"},
		"both algorithm and semanticType":     {request: maskingRequest(true, bothSet), want: "sets both algorithm and semanticType"},
		"new rule with semanticType":          {request: maskingRequest(true, maskingRule("r1", "Legacy", `resource.environment_id == "prod"`, "bb.default")), want: "sets deprecated semanticType"},
		"changed rule setting semanticType":   {stored: []*v1pb.MaskingRulePolicy_MaskingRule{maskingRule("r1", "Legacy", `resource.environment_id == "prod"`, "bb.default")}, request: maskingRequest(false, maskingRule("r1", "Legacy", `resource.environment_id == "prod"`, "bb.default-partial")), want: "sets deprecated semanticType"},
		"no algorithm":                        {request: maskingRequest(true, maskingRule("r1", "Empty", `resource.environment_id == "prod"`, "")), want: "rule 1 has no algorithm"},
		"empty algorithm":                     {request: maskingRequest(true, algMaskingRule("r1", "Empty", `resource.environment_id == "prod"`, &v1pb.Algorithm{})), want: "rule 1 has no algorithm"},
		"new rule with md5Mask":               {request: maskingRequest(true, algMaskingRule("r1", "MD5", `resource.environment_id == "prod"`, md5Alg(""))), want: "uses deprecated md5Mask"},
		"changed rule switching to md5Mask":   {stored: []*v1pb.MaskingRulePolicy_MaskingRule{prod}, request: maskingRequest(false, algMaskingRule("r1", "Prod", `resource.environment_id == "prod"`, md5Alg("s"))), want: "uses deprecated md5Mask"},
		"fullMask substitution > 16 bytes":    {request: maskingRequest(true, algMaskingRule("r1", "Long", `resource.environment_id == "prod"`, fullMaskAlg("12345678901234567"))), want: "fullMask.substitution exceeds the 16-byte limit"},
		"rangeMask with no slices":            {request: maskingRequest(true, algMaskingRule("r1", "NoSlices", `resource.environment_id == "prod"`, rangeMaskAlg())), want: "rangeMask has no slices"},
		"rangeMask start >= end":              {request: maskingRequest(true, algMaskingRule("r1", "BadSlice", `resource.environment_id == "prod"`, rangeMaskAlg(&v1pb.Algorithm_RangeMask_Slice{Start: 4, End: 2, Substitution: "*"}))), want: "rangeMask slice 1 must have start (4) less than end (2)"},
		"rangeMask negative start >= end":     {request: maskingRequest(true, algMaskingRule("r1", "BadNegSlice", `resource.environment_id == "prod"`, rangeMaskAlg(&v1pb.Algorithm_RangeMask_Slice{Start: -1, End: -4, Substitution: "*"}))), want: "rangeMask slice 1 must have start (-1) less than end (-4)"},
		"rangeMask negative start nonneg end": {request: maskingRequest(true, algMaskingRule("r1", "BadMixedSlice", `resource.environment_id == "prod"`, rangeMaskAlg(&v1pb.Algorithm_RangeMask_Slice{Start: -1, End: 2, Substitution: "*"}))), want: "rangeMask slice 1 cannot have negative start (-1) with non-negative end (2)"},
		"innerOuterMask unspecified type":     {request: maskingRequest(true, algMaskingRule("r1", "Unspec", `resource.environment_id == "prod"`, innerOuterAlg(v1pb.Algorithm_InnerOuterMask_MASK_TYPE_UNSPECIFIED, 1, 1, "*"))), want: "innerOuterMask.type must be INNER or OUTER"},
		"innerOuterMask negative prefix":      {request: maskingRequest(true, algMaskingRule("r1", "NegPrefix", `resource.environment_id == "prod"`, innerOuterAlg(v1pb.Algorithm_InnerOuterMask_INNER, -1, 2, "*"))), want: "innerOuterMask prefixLen and suffixLen must be non-negative"},
		"innerOuterMask negative suffix":      {request: maskingRequest(true, algMaskingRule("r1", "NegSuffix", `resource.environment_id == "prod"`, innerOuterAlg(v1pb.Algorithm_InnerOuterMask_OUTER, 2, -1, "*"))), want: "innerOuterMask prefixLen and suffixLen must be non-negative"},
		"innerOuterMask outer zero margins":   {request: maskingRequest(true, algMaskingRule("r1", "ZeroOuter", `resource.environment_id == "prod"`, innerOuterAlg(v1pb.Algorithm_InnerOuterMask_OUTER, 0, 0, "*"))), want: "outer innerOuterMask requires prefixLen or suffixLen greater than 0"},
		"innerOuterMask empty substitution":   {request: maskingRequest(true, algMaskingRule("r1", "EmptyInner", `resource.environment_id == "prod"`, innerOuterAlg(v1pb.Algorithm_InnerOuterMask_INNER, 1, 1, ""))), want: "innerOuterMask.substitution cannot be empty"},
		"innerOuterMask substitution > 16":    {request: maskingRequest(true, algMaskingRule("r1", "LongInner", `resource.environment_id == "prod"`, innerOuterAlg(v1pb.Algorithm_InnerOuterMask_INNER, 1, 2, "12345678901234567"))), want: "innerOuterMask.substitution exceeds the 16-byte limit"},
		"unguarded classification_level < K":  {request: maskingRequest(true, algMaskingRule("r1", "Low", `resource.classification_level < 3`, fullMaskAlg(""))), want: "without excluding unclassified columns (level 0)"},
		"unguarded classification_level <= K": {request: maskingRequest(true, algMaskingRule("r1", "Low", `resource.environment_id == "prod" && resource.classification_level <= 2`, fullMaskAlg(""))), want: "without excluding unclassified columns (level 0)"},
	} {
		t.Run(name, func(t *testing.T) {
			stored := tc.stored
			if !tc.none && stored == nil {
				stored = []*v1pb.MaskingRulePolicy_MaskingRule{}
			}
			mock.reset(stored, nil)
			resetAsker(user, confirmAnswer(confirmChoiceApply), nil)
			res := callAdminister(t, session, maskingParams(maskingBody(t, tc.request)))
			require.True(t, res.IsError, resultText(t, res))
			require.Contains(t, resultText(t, res), tc.want)
			require.Zero(t, user.asked.Load())
			require.Empty(t, mock.calls())
		})
	}
}

func TestMaskingRulesWithNoConditionAreADuplicateToo(t *testing.T) {
	types := semanticTypesFromSetting(nil)
	prod := maskingRule("r1", "Prod", `resource.environment_id == "prod"`, "bb.default")
	empty := []*v1pb.MaskingRulePolicy_MaskingRule{maskingRule("r2", "One", "", "bb.default"), maskingRule("r3", "Two", "", "bb.default")}
	for name, tc := range map[string]struct {
		stored, requested []*v1pb.MaskingRulePolicy_MaskingRule
		want              string
	}{
		"stored":    {slices.Concat([]*v1pb.MaskingRulePolicy_MaskingRule{prod}, empty), []*v1pb.MaskingRulePolicy_MaskingRule{prod}, `two stored masking rules have the condition ""`},
		"requested": {[]*v1pb.MaskingRulePolicy_MaskingRule{prod}, slices.Concat([]*v1pb.MaskingRulePolicy_MaskingRule{prod}, empty), `two requested masking rules have the condition ""`},
	} {
		_, err := diffMaskingRules(tc.stored, tc.requested, types, "")
		var refused *toolError
		require.ErrorAs(t, err, &refused, name)
		require.Equal(t, "DUPLICATE_CONDITION", refused.Code)
		require.Contains(t, refused.Message, tc.want)
	}
}

func TestAdministerMaskingRulesRefusesStaleConfirmation(t *testing.T) {
	mock := &maskingMock{}
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	s, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})

	keptEmail := maskingRule("r1", "Emails", `resource.column_name == "email"`, "email")
	for name, tc := range map[string]struct {
		stored, requested []*v1pb.MaskingRulePolicy_MaskingRule
		types             []*v1pb.SemanticTypeSetting_SemanticType
		whileAsked        func()
		wantReread        bool
	}{
		"stored rule renamed": {
			stored:    []*v1pb.MaskingRulePolicy_MaskingRule{maskingRule("r1", "Prod", `resource.environment_id == "prod"`, "bb.default")},
			requested: []*v1pb.MaskingRulePolicy_MaskingRule{maskingRule("r1", "Prod", `resource.environment_id == "prod"`, "bb.default"), algMaskingRule("r2", "Test", `resource.environment_id == "test"`, fullMaskAlg(""))},
			whileAsked: func() {
				mock.setStored(maskingRule("r1", "Production", `resource.environment_id == "prod"`, "bb.default"))
			},
			wantReread: true,
		},
		"referenced semantic type changed": {
			stored:    []*v1pb.MaskingRulePolicy_MaskingRule{keptEmail},
			requested: []*v1pb.MaskingRulePolicy_MaskingRule{proto.CloneOf(keptEmail), algMaskingRule("r2", "Prod", `resource.environment_id == "prod"`, fullMaskAlg(""))},
			types:     []*v1pb.SemanticTypeSetting_SemanticType{semanticType("email", "Email", md5Alg(""))},
			whileAsked: func() {
				mock.mu.Lock()
				mock.types = []*v1pb.SemanticTypeSetting_SemanticType{semanticType("email", "Email", nil)}
				mock.mu.Unlock()
			},
		},
		"unreferenced semantic type changed": {
			stored:    []*v1pb.MaskingRulePolicy_MaskingRule{},
			requested: []*v1pb.MaskingRulePolicy_MaskingRule{algMaskingRule("r1", "Prod", `resource.environment_id == "prod"`, fullMaskAlg(""))},
			types:     []*v1pb.SemanticTypeSetting_SemanticType{semanticType("email", "Email", md5Alg(""))},
			whileAsked: func() {
				mock.mu.Lock()
				mock.types = []*v1pb.SemanticTypeSetting_SemanticType{semanticType("email", "Email", nil)}
				mock.mu.Unlock()
			},
		},
		"removed rule switched to like-named type": {
			stored:     []*v1pb.MaskingRulePolicy_MaskingRule{maskingRule("r1", "SSN", `resource.column_name == "ssn"`, "secret-a")},
			requested:  nil,
			types:      []*v1pb.SemanticTypeSetting_SemanticType{semanticType("secret-a", "Secret", fullMaskAlg("*")), semanticType("secret-b", "Secret", fullMaskAlg("#"))},
			whileAsked: func() { mock.setStored(maskingRule("r1", "SSN", `resource.column_name == "ssn"`, "secret-b")) },
		},
	} {
		t.Run(name, func(t *testing.T) {
			mock.reset(tc.stored, tc.types)
			resetAsker(user, confirmAnswer(confirmChoiceApply), tc.whileAsked)
			res := callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false, tc.requested...))))
			require.True(t, res.IsError, resultText(t, res))
			require.Contains(t, resultText(t, res), "STALE_CONFIRMATION")
			if tc.wantReread {
				require.Contains(t, resultText(t, res), maskingRules.reread())
			}
			require.Empty(t, mock.calls())
		})
	}

	t.Run("answer replayed for another rule id", func(t *testing.T) {
		mock.reset([]*v1pb.MaskingRulePolicy_MaskingRule{}, nil)
		resetAsker(user, confirmAnswer(confirmChoiceApply), nil)
		state := signedMaskingState(t, s, nil, maskingBody(t, maskingRequest(false, algMaskingRule("r1", "Prod", `resource.environment_id == "prod"`, fullMaskAlg("")))), time.Now())
		params := maskingParams(maskingBody(t, maskingRequest(false, algMaskingRule("r2", "Prod", `resource.environment_id == "prod"`, fullMaskAlg("")))))
		params.InputResponses = mcp.InputResponseMap{confirmDecisionRequestID: confirmAnswer(confirmChoiceApply)}
		params.RequestState = state
		res := callAdminister(t, session, params)
		require.True(t, res.IsError, resultText(t, res))
		require.Contains(t, resultText(t, res), "STALE_CONFIRMATION")
		require.Empty(t, mock.calls())
	})
}

func TestAdministerMaskingRulesFormLayoutsAndOverflow(t *testing.T) {
	mock := &maskingMock{}
	user := &asker{answer: &mcp.ElicitResult{Action: "decline"}}
	_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})

	var eleven []*v1pb.MaskingRulePolicy_MaskingRule
	for i := range descriptionLines + 1 {
		eleven = append(eleven, algMaskingRule(fmt.Sprintf("r-%d", i), "", fmt.Sprintf(`resource.environment_id == "e%d"`, i), fullMaskAlg("")))
	}
	var thirty []*v1pb.MaskingRulePolicy_MaskingRule
	for i := range 30 {
		thirty = append(thirty, maskingRule(fmt.Sprintf("r-%d", i), fmt.Sprintf("Rule %d", i+1), fmt.Sprintf(`resource.column_name == "column_%02d"`, i), "bb.default"))
	}
	keptA := maskingRule("r1", "A", `resource.environment_id == "a"`, "bb.default")
	ssn := maskingRule("r2", "SSN", `resource.column_name == "ssn"`, "bb.default")
	email := maskingRule("r3", "Email", `resource.column_name == "email"`, "bb.default-partial")
	longReplaceCond := `resource.environment_id == "prod" && (resource.column_name == "birth_date" || resource.column_name == "gender" || resource.column_name == "amount")`
	longSalaryCond := `resource.database_name == "hr_test" && resource.table_name == "salary" && (resource.column_name == "amount" || resource.column_name == "bonus")`
	longRemovalCond := `resource.environment_id == "prod" && resource.database_name == "hr_prod" && (resource.column_name == "amount" || resource.column_name == "bonus" || resource.column_name == "commission" || resource.column_name == "allowance")`

	for name, tc := range map[string]struct {
		stored, requested []*v1pb.MaskingRulePolicy_MaskingRule
		types             []*v1pb.SemanticTypeSetting_SemanticType
		answer            *mcp.ElicitResult
		wantErr           string
		wantMessage       string
		wantDesc          string
		check             func(t *testing.T, res *mcp.CallToolResult, asked *mcp.ElicitParams)
	}{
		"removal shows unmask line and empty rule list": {
			stored:      []*v1pb.MaskingRulePolicy_MaskingRule{maskingRule("r1", "Prod", `resource.environment_id == "prod"`, "bb.default")},
			answer:      &mcp.ElicitResult{Action: "decline"},
			wantMessage: "Change the masking rules, as alice@example.com?\nRemove, Full mask: env \"prod\", every column\n" + maskingRulesUnmask,
			wantDesc:    "No masking rule is left, so each column keeps its own mask.",
		},
		"3 adds leave fixed sentence to description": {
			stored: []*v1pb.MaskingRulePolicy_MaskingRule{keptA},
			requested: []*v1pb.MaskingRulePolicy_MaskingRule{proto.CloneOf(keptA),
				algMaskingRule("r2", "B", `resource.environment_id == "b"`, fullMaskAlg("")),
				algMaskingRule("r3", "C", `resource.environment_id == "c"`, fullMaskAlg("")),
				algMaskingRule("r4", "D", `resource.environment_id == "d"`, fullMaskAlg(""))},
			answer:      &mcp.ElicitResult{Action: "decline"},
			wantMessage: "Change the masking rules, as alice@example.com?\nAdd rule 2 \"B\", Full mask: env \"b\", every column\nAdd rule 3 \"C\", Full mask: env \"c\", every column\nAdd rule 4 \"D\", Full mask: env \"d\", every column",
			wantDesc:    "The masking rules, in the order masking tries them:\n1. \"A\" (kept), Full mask: env \"a\", every column\n2. \"B\" (new), Full mask: `resource.environment_id == \"b\"`\n3. \"C\" (new), Full mask: `resource.environment_id == \"c\"`\n4. \"D\" (new), Full mask: `resource.environment_id == \"d\"`\n" + maskingRulesApply,
		},
		"4 adds list changes under Action": {
			stored:      []*v1pb.MaskingRulePolicy_MaskingRule{},
			requested:   eleven[:4],
			answer:      confirmAnswer(confirmChoiceApply),
			wantMessage: "Change the masking rules, as alice@example.com?\nAdd 4 rules, listed under Action.\n" + maskingRulesApply,
			check: func(t *testing.T, _ *mcp.CallToolResult, asked *mcp.ElicitParams) {
				require.Contains(t, choiceDescription(t, asked), "Add rule 1, Full mask: env \"e0\", every column")
				require.Contains(t, choiceDescription(t, asked), "1. untitled (new), Full mask\n")
				require.Len(t, mock.calls(), 1)
			},
		},
		"10 adds fit description": {
			stored:    []*v1pb.MaskingRulePolicy_MaskingRule{},
			requested: eleven[:descriptionLines],
			answer:    confirmAnswer(confirmChoiceApply),
			check: func(t *testing.T, _ *mcp.CallToolResult, asked *mcp.ElicitParams) {
				require.Equal(t, "Add 10 rules, listed under Action.", strings.Split(asked.Message, "\n")[1])
			},
		},
		"11 adds refused as CHANGE_TOO_LONG with steps advice": {
			stored:    []*v1pb.MaskingRulePolicy_MaskingRule{},
			requested: eleven,
			wantErr:   "CHANGE_TOO_LONG",
			check: func(t *testing.T, res *mcp.CallToolResult, _ *mcp.ElicitParams) {
				refusal := resultToolError(t, res)
				require.Equal(t, "this change needs 11 lines, more than the 10 one confirmation form has room for under its choice, so the masking rules were not changed", refusal.Message)
				for _, want := range []string{"make the change in smaller steps, a few rules at a time", "a smaller step changes fewer rules, never a condition", "add a rule under a new UUID before removing the one it replaces", "call_api OrgPolicyService/GetPolicy", "https://bb.example.com/global-masking"} {
					require.Contains(t, refusal.Suggestion, want)
				}
			},
		},
		"unmask effect folds into question when its line does not fit": {
			types:       []*v1pb.SemanticTypeSetting_SemanticType{semanticType("secret", "Secret", fullMaskAlg("*"))},
			stored:      []*v1pb.MaskingRulePolicy_MaskingRule{maskingRule("r1", "Pay", `resource.database_name == "hr_test" && (resource.column_name == "amount" || resource.column_name == "bonus")`, "secret"), ssn, email},
			requested:   []*v1pb.MaskingRulePolicy_MaskingRule{proto.CloneOf(ssn), proto.CloneOf(email)},
			answer:      &mcp.ElicitResult{Action: "decline"},
			wantMessage: "Change the masking rules (can unmask data, for you too), as alice@example.com?\nRemove, \"Secret\" (Full mask): `resource.database_name == \"hr_test\" &&\n> (resource.column_name == \"amount\" || resource.column_name ==\n> \"bonus\")`",
			wantDesc:    "The masking rules, in the order masking tries them:\n1. \"SSN\" (kept), Full mask: any db, any table, column \"ssn\"\n2. \"Email\" (kept), Partial mask: any db, any table, column \"email\"\n" + maskingRulesApply,
		},
		"replace a rule in one form under Action": {
			stored:      []*v1pb.MaskingRulePolicy_MaskingRule{maskingRule("r1", "Prod", `resource.environment_id == "prod"`, "bb.default")},
			requested:   []*v1pb.MaskingRulePolicy_MaskingRule{algMaskingRule("r1", "Personal data in prod", longReplaceCond, fullMaskAlg(""))},
			answer:      confirmAnswer(confirmChoiceApply),
			wantMessage: "Change the masking rules, as alice@example.com?\nRemove 1 rule and add 1, listed under Action.\n" + maskingRulesUnmask,
			check: func(t *testing.T, _ *mcp.CallToolResult, asked *mcp.ElicitParams) {
				require.Equal(t, []string{
					`Remove, Full mask: env "prod", every column`,
					"Add rule 1 \"Personal data in prod\", Full mask: `" + longReplaceCond + "`",
					`The masking rules, in the order masking tries them:`,
					`1. "Personal data in prod" (new), Full mask`,
				}, strings.Split(unwrapMessage(choiceDescription(t, asked)), "\n"))
			},
		},
		"long removal listed under Action": {
			stored:      []*v1pb.MaskingRulePolicy_MaskingRule{maskingRule("r1", "Pay", longRemovalCond, "bb.default")},
			answer:      confirmAnswer(confirmChoiceApply),
			wantMessage: "Change the masking rules, as alice@example.com?\nRemove 1 rule, listed under Action.\n" + maskingRulesUnmask,
			check: func(t *testing.T, _ *mcp.CallToolResult, asked *mcp.ElicitParams) {
				require.Equal(t, "Remove, Full mask: `"+longRemovalCond+"`\nNo masking rule is left, so each column keeps its own mask.", unwrapMessage(choiceDescription(t, asked)))
			},
		},
		"30-column removal too long for any form": {
			stored:  []*v1pb.MaskingRulePolicy_MaskingRule{maskingRule("r1", "Pay", columnsCondition("t", "column_", 30), "bb.default")},
			wantErr: "needs more lines than the 10 one confirmation form has room for under its choice",
			check: func(t *testing.T, res *mcp.CallToolResult, _ *mcp.ElicitParams) {
				require.Contains(t, resultText(t, res), "do not shorten the rule's condition to make it fit")
			},
		},
		"30-rule list cut to descriptionLines": {
			stored:    thirty,
			requested: append(slices.Clone(thirty), algMaskingRule("r-new", "SSN", `resource.column_name == "ssn"`, fullMaskAlg(""))),
			answer:    &mcp.ElicitResult{Action: "decline"},
			check: func(t *testing.T, _ *mcp.CallToolResult, asked *mcp.ElicitParams) {
				rows := strings.Split(choiceDescription(t, asked), "\n")
				require.Len(t, rows, descriptionLines)
				require.Equal(t, `... and 23 more rules, tried after these.`, rows[9])
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			mock.reset(tc.stored, tc.types)
			resetAsker(user, tc.answer, nil)
			res := callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false, tc.requested...))))
			if tc.wantErr != "" {
				require.True(t, res.IsError, resultText(t, res))
				require.Contains(t, resultText(t, res), tc.wantErr)
				require.Zero(t, user.asked.Load())
				if tc.check != nil {
					tc.check(t, res, nil)
				}
				return
			}
			require.False(t, res.IsError, resultText(t, res))
			asked := user.lastParams(t)
			if tc.wantMessage != "" {
				require.Equal(t, tc.wantMessage, asked.Message)
			}
			if tc.wantDesc != "" {
				require.Equal(t, tc.wantDesc, choiceDescription(t, asked))
			}
			if tc.check != nil {
				tc.check(t, res, asked)
			}
		})
	}

	// Change-in-chat step advice: offered when listed changes each fit alone (including folded unmask), withheld for whole forms, un-fittable single rules, and moves.
	t.Run("change in chat step advice", func(t *testing.T) {
		const base = "Not changed: the user wants to change this request. Ask them what to change, then call administer_workspace with the revised rules."
		resetAsker(user, confirmAnswer(confirmChoiceChange), nil)
		mock.reset([]*v1pb.MaskingRulePolicy_MaskingRule{}, nil)

		listed := resultText(t, callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false, eleven[:4]...)))))
		require.Contains(t, listed, "make the change in smaller steps, a rule or two at a time")
		require.Equal(t, base, resultText(t, callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false, eleven[:2]...))))))

		mock.reset([]*v1pb.MaskingRulePolicy_MaskingRule{maskingRule("r-folded", "Pay", longSalaryCond, "bb.default")}, nil)
		require.Contains(t, resultText(t, callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false, eleven[:2]...))))), "The form listed the rule changes under its choice")

		mock.reset([]*v1pb.MaskingRulePolicy_MaskingRule{}, nil)
		longRule := algMaskingRule("r-long", "", longRemovalCond, fullMaskAlg(""))
		require.Equal(t, base, resultText(t, callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false, longRule, eleven[0]))))))

		var pairs, swapped []*v1pb.MaskingRulePolicy_MaskingRule
		for i := range 4 {
			wide := maskingRule(fmt.Sprintf("rw%d", i), "", columnsCondition(fmt.Sprintf("t%d", i), "c", 10), "bb.default")
			narrow := maskingRule(fmt.Sprintf("rn%d", i), "", fmt.Sprintf(`resource.column_name == "s%d"`, i), "bb.default")
			pairs, swapped = append(pairs, wide, narrow), append(swapped, narrow, wide)
		}
		mock.reset(pairs, nil)
		require.Equal(t, base, resultText(t, callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false, swapped...))))))
	})

	// No-op request asks nothing and writes nothing.
	t.Run("nothing changes", func(t *testing.T) {
		prod := maskingRule("r1", "Prod", `resource.environment_id == "prod"`, "bb.default")
		mock.reset([]*v1pb.MaskingRulePolicy_MaskingRule{prod}, nil)
		resetAsker(user, confirmAnswer(confirmChoiceApply), nil)
		res := callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false, proto.CloneOf(prod)))))
		require.False(t, res.IsError, resultText(t, res))
		require.Contains(t, resultText(t, res), "Nothing to change")
		require.Zero(t, user.asked.Load())
		require.Empty(t, mock.calls())
	})
}

func TestAdministerMaskingRulesGivesEachChangedRuleOneLine(t *testing.T) {
	types := semanticTypesFromSetting(nil)
	rule := func(id, title, column string, alg *v1pb.Algorithm) *v1pb.MaskingRulePolicy_MaskingRule {
		return algMaskingRule(id, title, `resource.column_name == "`+column+`"`, alg)
	}
	stored := []*v1pb.MaskingRulePolicy_MaskingRule{
		rule("a", "A", "a", fullMaskAlg("")), rule("b", "B", "b", fullMaskAlg("")),
		rule("c", "C", "c", fullMaskAlg("")), rule("d", "D", "d", fullMaskAlg("")),
	}
	requested := []*v1pb.MaskingRulePolicy_MaskingRule{
		rule("c", "C", "c", fullMaskAlg("")), rule("b", "B2", "b", sha256Alg()), rule("e", "E", "e", fullMaskAlg("")),
	}
	diff, err := diffMaskingRules(stored, requested, types, "")
	require.NoError(t, err)
	require.Equal(t, []string{"kept", "changed", "new"}, diff.marks)
	require.Len(t, diff.changes, 4)
	require.Equal(t, "Remove 2 rules, add 1 and change 1, listed under Action.", countLine(len(diff.changes), diff.marks, 0))
}

func TestMaskingFormParsesNoRuleItCannotShow(t *testing.T) {
	types := semanticTypesFromSetting(nil)
	ctx := withUserEmail(context.Background(), "alice@example.com")
	var stored []*v1pb.MaskingRulePolicy_MaskingRule
	for i := range 300 {
		stored = append(stored, maskingRule(fmt.Sprintf("r%d", i), fmt.Sprintf("Rule %d", i+1), fmt.Sprintf(`resource.table_name == "t" && resource.column_name == "c%03d"`, i), "bb.default"))
	}
	requested := append(slices.Clone(stored), algMaskingRule("new", "New", `resource.column_name == "new"`, fullMaskAlg("")))
	build := func() {
		diff, err := diffMaskingRules(stored, requested, types, "")
		require.NoError(t, err)
		form, err := maskingRulesForm(ctx, diff, "")
		require.NoError(t, err)
		require.Contains(t, form.description, "... and 293 more rules, tried after these.")
	}
	build()
	require.Less(t, allocated(build), uint64(3<<20))
}

func TestMaskingReorderAndAddRemoveSymmetry(t *testing.T) {
	types := semanticTypesFromSetting(nil)
	alice := withUserEmail(context.Background(), "alice@example.com")

	// Add -> remove/swap symmetry across message-fit, listed, and refused lengths.
	short := algMaskingRule("r-short", "Short", `resource.column_name == "ssn"`, sha256Alg())
	evalForm := func(stored, requested []*v1pb.MaskingRulePolicy_MaskingRule) (asked, whole bool, rows int) {
		diff, err := diffMaskingRules(stored, requested, types, "LINK")
		require.NoError(t, err)
		form, err := maskingRulesForm(alice, diff, "LINK")
		return err == nil, err == nil && !strings.Contains(form.message, "listed under Action"), len(wrapLine(diff.changes[0].text, descriptionLineWidth))
	}
	added, addedWhole, noForm := 0, 0, 0
	for _, n := range []int{1, 40, 120, 180, 260, 420, 620, 720, 800} {
		for _, alg := range []*v1pb.Algorithm{fullMaskAlg(""), sha256Alg()} {
			rule := algMaskingRule("r1", "", `resource.environment_id == "prod" && (resource.column_name == "amount" || resource.column_name == "`+strings.Repeat("c", n)+`")`, alg)
			asked, whole, addRows := evalForm(nil, []*v1pb.MaskingRulePolicy_MaskingRule{rule})
			if !asked {
				noForm++
				continue
			}
			added++
			removed, removedWhole, _ := evalForm([]*v1pb.MaskingRulePolicy_MaskingRule{rule}, nil)
			swapped, swappedWhole, _ := evalForm([]*v1pb.MaskingRulePolicy_MaskingRule{rule, short}, []*v1pb.MaskingRulePolicy_MaskingRule{short, rule})
			require.True(t, removed && swapped, "n=%d", n)
			if whole {
				addedWhole++
				require.True(t, removedWhole && swappedWhole, "n=%d", n)
			}
			longer := algMaskingRule("r0", "Longer", `resource.environment_id == "prod" && (resource.column_name == "amount" || resource.column_name == "`+strings.Repeat("c", n+2*descriptionLineWidth)+`")`, alg)
			moved, _, moveRows := evalForm([]*v1pb.MaskingRulePolicy_MaskingRule{rule, longer}, []*v1pb.MaskingRulePolicy_MaskingRule{longer, rule})
			require.LessOrEqual(t, moveRows, addRows+1)
			require.Equal(t, moveRows <= descriptionLines, moved)
		}
	}
	require.True(t, addedWhole > 0 && added > addedWhole && noForm > 0)

	// Boundary flip: a rule whose move takes descriptionLines moves alone; one row more leaves it in place.
	ssn := maskingRule("r-ssn", "SSN", `resource.column_name == "ssn"`, "bb.default")
	email := maskingRule("r-email", "Email", `resource.column_name == "email"`, "bb.default-partial")
	diffOf := func(pad int) *maskingRulesDiff {
		wide := maskingRule("r-wide", "", columnsCondition("orders", "m", 16)+` || resource.column_name == "`+strings.Repeat("m", pad)+`"`, "bb.default")
		d, err := diffMaskingRules([]*v1pb.MaskingRulePolicy_MaskingRule{wide, ssn, email}, []*v1pb.MaskingRulePolicy_MaskingRule{ssn, email, wide}, types, "")
		require.NoError(t, err)
		return d
	}
	pad := 0
	for diffOf(pad+1).moves == 1 {
		pad++
		require.Less(t, pad, 400)
	}
	require.Len(t, wrapLine(diffOf(pad).changes[0].text, descriptionLineWidth), descriptionLines)
	require.Equal(t, 2, diffOf(pad+1).moves)
}

func TestAdministerMaskingRulesRequestNormalizationAndFieldClassification(t *testing.T) {
	for _, key := range []string{"updateMask", "update_mask"} {
		for _, mask := range []any{"masking_rule_policy", "maskingRulePolicy", nil} {
			body := maskingBody(t, maskingRequest(true, algMaskingRule("r1", "", `resource.environment_id == "prod"`, fullMaskAlg(""))))
			delete(body, "updateMask")
			if mask != nil {
				body[key] = mask
			}
			change, err := parseMaskingRulesChange(body, "ws-test")
			require.NoError(t, err, "%s: %v", key, mask)
			require.Equal(t, []string{"masking_rule_policy"}, change.request.GetUpdateMask().GetPaths())
		}
	}

	req := maskingRequest(true, algMaskingRule("r1", "", `resource.environment_id == "prod"`, fullMaskAlg("")))
	req.Policy.Enforce = true
	req.Policy.ResourceType = v1pb.PolicyResourceType_WORKSPACE
	_, err := parseMaskingRulesChange(maskingBody(t, req), "ws-test")
	require.NoError(t, err)

	requireEveryFieldClassified(t, (&v1pb.UpdatePolicyRequest{}).ProtoReflect().Descriptor(), "", maskingRequestFields, map[string]bool{
		"policy.inherit_from_parent":                true,
		maskingRulesPath + ".condition.description": true,
		maskingRulesPath + ".condition.location":    true,
	})
}

func TestAdministerMaskingRulesConfirmationOutcomesAndUnavailableClient(t *testing.T) {
	mock := &maskingMock{}
	user := &asker{}
	_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})
	body := maskingBody(t, maskingRequest(false, algMaskingRule("r1", "", `resource.environment_id == "prod"`, fullMaskAlg(""))))
	for name, tc := range map[string]struct {
		answer *mcp.ElicitResult
		want   string
	}{
		"declined":        {&mcp.ElicitResult{Action: "decline"}, "Not changed: the user declined, so the masking rules stay as they are"},
		"cancelled":       {&mcp.ElicitResult{Action: "cancel"}, "Not changed: the user cancelled, so the masking rules stay as they are"},
		"changed in chat": {confirmAnswer(confirmChoiceChange), "Not changed: the user wants to change this request. Ask them what to change, then call administer_workspace with the revised rules."},
	} {
		t.Run(name, func(t *testing.T) {
			mock.reset([]*v1pb.MaskingRulePolicy_MaskingRule{}, nil)
			resetAsker(user, tc.answer, nil)
			res := callAdminister(t, session, maskingParams(body))
			require.Contains(t, resultText(t, res), tc.want)
			require.Empty(t, mock.calls())
		})
	}

	t.Run("client cannot confirm", func(t *testing.T) {
		noFormMock := &maskingMock{}
		_, noFormSession := connectToMaskingServer(t, noFormMock, nil)
		res := callAdminister(t, noFormSession, maskingParams(maskingBody(t, maskingRequest(true, algMaskingRule("r1", "", `resource.environment_id == "prod"`, fullMaskAlg(""))))))
		require.True(t, res.IsError)
		require.Contains(t, resultText(t, res), "CONFIRMATION_UNAVAILABLE")
		require.Contains(t, resultText(t, res), "https://bb.example.com/global-masking")
		require.Empty(t, noFormMock.calls())
	})
}
