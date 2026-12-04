package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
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
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
)

const (
	administerUpdatePolicy = "OrgPolicyService/UpdatePolicy"
	maskingPolicyName      = "workspaces/ws-test/policies/masking_rule"
	// journeyCondition is the rule journey 3's agent writes: CEL in double
	// quotes, as the console's rule editor saves it too.
	journeyCondition = `resource.environment_id == "prod" && resource.column_name in ["birth_date", "gender", "amount"]`
)

// maskingMock is the internal API behind the masking entry: the stored rules,
// the stored semantic types, and the update, recorded with its confirmation.
type maskingMock struct {
	mu sync.Mutex
	// stored is nil for a workspace that never saved masking rules.
	stored *v1pb.MaskingRulePolicy
	// types is nil for a workspace that stores no semantic type of its own.
	types   []*v1pb.SemanticTypeSetting_SemanticType
	updates []approvalCall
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
		call := approvalCall{}
		_ = json.NewDecoder(r.Body).Decode(&call.body)
		if confirmed, ok := auth.MCPConfirmedDecisionFromContext(r.Context()); ok {
			call.confirmed = &confirmed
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
	return append([]approvalCall(nil), m.updates...)
}

func (m *maskingMock) setStored(rules ...*v1pb.MaskingRulePolicy_MaskingRule) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stored = &v1pb.MaskingRulePolicy{Rules: rules}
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

// signedMaskingState is the request state the masking entry signs when it asks
// about body over the stored rules, on a workspace with only the built-in
// semantic types.
func signedMaskingState(t *testing.T, s *Server, stored []*v1pb.MaskingRulePolicy_MaskingRule, body map[string]any, askedAt time.Time) string {
	t.Helper()
	change, err := parseMaskingRulesChange(body, "ws-test", "")
	require.NoError(t, err)
	types, err := semanticTypesFromSetting(nil)
	require.NoError(t, err)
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
	require.Equal(t, body, calls[0].body, "the update must be the request the user confirmed")
	require.Equal(t, &auth.MCPConfirmedDecision{Procedure: v1connect.OrgPolicyServiceUpdatePolicyProcedure, Resource: maskingPolicyName},
		calls[0].confirmed, "the update must carry the confirmation for this policy")
	output, err := json.Marshal(res.StructuredContent)
	require.NoError(t, err)
	require.JSONEq(t, `{"operationId":"OrgPolicyService/UpdatePolicy","changed":true,
		"message":"Applied: the masking rules now hold 1 rule. `+maskingRulesApply+`\nMasking rules: https://bb.example.com/global-masking",
		"link":"https://bb.example.com/global-masking"}`, string(output))
}

func TestAdministerMaskingRulesAuthorsAllV11AlgorithmsAndScopes(t *testing.T) {
	for name, tc := range map[string]struct {
		rule        *v1pb.MaskingRulePolicy_MaskingRule
		wantPhrase  string
		wantScope   string
		wantUnmasks bool
	}{
		"full mask default": {
			rule:        algMaskingRule("r1", "All tagged", `resource.semantic_type != ""`, fullMaskAlg("")),
			wantPhrase:  `Full mask`,
			wantScope:   `semantic type is set`,
			wantUnmasks: false,
		},
		"full mask custom substitution": {
			rule:        algMaskingRule("r1", "SSN", `resource.semantic_type == "bb.ssn"`, fullMaskAlg("REDACTED")),
			wantPhrase:  `Full mask ("REDACTED")`,
			wantScope:   `semantic type "bb.ssn"`,
			wantUnmasks: false,
		},
		"range mask with negative end": {
			rule:        algMaskingRule("r1", "Card", `resource.semantic_type == "bb.credit_card"`, rangeMaskAlg(&v1pb.Algorithm_RangeMask_Slice{Start: 0, End: -4, Substitution: "*"})),
			wantPhrase:  `Partial mask ([0:-4]="*")`,
			wantScope:   `semantic type "bb.credit_card"`,
			wantUnmasks: true,
		},
		"inner outer mask INNER": {
			rule:        algMaskingRule("r1", "Email", `resource.semantic_type == "bb.email"`, innerOuterAlg(v1pb.Algorithm_InnerOuterMask_INNER, 2, 4, "*")),
			wantPhrase:  `Inner mask (prefix 2, suffix 4, "*")`,
			wantScope:   `semantic type "bb.email"`,
			wantUnmasks: true,
		},
		"inner outer mask OUTER": {
			rule:        algMaskingRule("r1", "Schema PII", `resource.schema_name == "pii" && resource.classification_level > 0 && resource.classification_level <= 2`, innerOuterAlg(v1pb.Algorithm_InnerOuterMask_OUTER, 1, 2, "#")),
			wantPhrase:  `Outer mask (prefix 1, suffix 2, "#")`,
			wantScope:   `any db, schema "pii", classification level > 0 and <= 2`,
			wantUnmasks: true,
		},
		"sha256 hash": {
			rule:        algMaskingRule("r1", "Phone", `resource.semantic_type == "bb.phone"`, sha256Alg()),
			wantPhrase:  `Hash (SHA-256)`,
			wantScope:   `semantic type "bb.phone"`,
			wantUnmasks: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			mock := &maskingMock{}
			user := &asker{answer: confirmAnswer(confirmChoiceApply)}
			_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})
			body := maskingBody(t, maskingRequest(true, tc.rule))

			res := callAdminister(t, session, maskingParams(body))
			require.False(t, res.IsError, resultText(t, res))
			asked := user.lastParams(t)
			fullText := unwrapMessage(asked.Message + "\n" + choiceDescription(t, asked))
			require.Contains(t, fullText, tc.wantPhrase)
			require.Contains(t, fullText, tc.wantScope)
			if tc.wantUnmasks {
				require.Contains(t, asked.Message, maskingRulesEffect)
			} else {
				require.NotContains(t, asked.Message, maskingRulesEffect)
			}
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

	t.Run("untouched legacy rules are preserved verbatim alongside a new algorithm rule", func(t *testing.T) {
		mock := &maskingMock{
			types: []*v1pb.SemanticTypeSetting_SemanticType{semanticType("email", "Email", md5Alg(""))},
		}
		mock.setStored(legacyDefault, legacyCustom, legacyMD5, legacyUnguarded)
		user := &asker{answer: confirmAnswer(confirmChoiceApply)}
		_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})

		newRule := algMaskingRule("r-new", "Mask Phone", `resource.semantic_type == "bb.phone"`, sha256Alg())
		body := maskingBody(t, maskingRequest(false,
			proto.CloneOf(legacyDefault),
			proto.CloneOf(legacyCustom),
			proto.CloneOf(legacyMD5),
			proto.CloneOf(legacyUnguarded),
			newRule,
		))
		res := callAdminister(t, session, maskingParams(body))
		require.False(t, res.IsError, resultText(t, res))
		asked := user.lastParams(t)
		require.NotContains(t, asked.Message+choiceDescription(t, asked), "keep-secret-salt", "MD5 salt must never appear on the form")
		require.Contains(t, unwrapMessage(asked.Message), `Add rule 5 "Mask Phone", Hash (SHA-256): semantic type "bb.phone"`)
		require.Len(t, mock.calls(), 1)
		require.Equal(t, body, mock.calls()[0].body)
	})

	t.Run("migrating a legacy semanticType rule to an explicit algorithm", func(t *testing.T) {
		mock := &maskingMock{}
		mock.setStored(legacyDefault, legacyUnguarded)
		user := &asker{answer: confirmAnswer(confirmChoiceApply)}
		_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})

		migrated := algMaskingRule("r-legacy-1", "Legacy default", `resource.environment_id == "prod"`, fullMaskAlg(""))
		body := maskingBody(t, maskingRequest(false, migrated, proto.CloneOf(legacyUnguarded)))
		res := callAdminister(t, session, maskingParams(body))
		require.False(t, res.IsError, resultText(t, res))
		asked := user.lastParams(t)
		require.Contains(t, unwrapMessage(asked.Message), `Change mask, legacy "bb.default" (Full mask) to Full mask: env "prod", every column`)
		require.NotContains(t, asked.Message, maskingRulesEffect, "migrating to a full mask cannot unmask data")
		require.Len(t, mock.calls(), 1)
		require.Equal(t, body, mock.calls()[0].body)
	})
}

// An added rule can take a column from a later rule or from the column's own
// mask, so any mask but a full mask can unmask data. Stored legacy semantic
// types are also described accurately when removed or kept.
func TestAdministerMaskingRulesStatesWhatEachMaskDoes(t *testing.T) {
	fullMask := fullMaskAlg("*")
	md5 := md5Alg("")
	noSlice := rangeMaskAlg()
	noMargin := innerOuterAlg(v1pb.Algorithm_InnerOuterMask_OUTER, 0, 0, "*")
	outerMask := innerOuterAlg(v1pb.Algorithm_InnerOuterMask_OUTER, 1, 0, "*")
	types, err := semanticTypesFromSetting([]*v1pb.SemanticTypeSetting_SemanticType{
		semanticType("email", "Email", md5),
		semanticType("plain", "Plain", nil),
		semanticType("empty-range", "Empty range", noSlice),
		semanticType("outer-noop", "Outer noop", noMargin),
		semanticType("outer", "Outer", outerMask),
		semanticType("redacted", "Redacted", fullMask),
		// A stored copy of a built-in type is ignored, as masking ignores it.
		semanticType("bb.default", "Stored default", nil),
	})
	require.NoError(t, err)

	// New algorithm rules: FullMask has effect=false; partial/inner-outer/hash have effect=true.
	for name, tc := range map[string]struct {
		alg     *v1pb.Algorithm
		phrase  string
		unmasks bool
	}{
		"full default": {fullMaskAlg(""), `Full mask`, false},
		"full custom":  {fullMaskAlg("#"), `Full mask ("#")`, false},
		"range single": {rangeMaskAlg(&v1pb.Algorithm_RangeMask_Slice{Start: 0, End: 4, Substitution: "*"}), `Partial mask ([0:4]="*")`, true},
		"inner":        {innerOuterAlg(v1pb.Algorithm_InnerOuterMask_INNER, 2, 4, "*"), `Inner mask (prefix 2, suffix 4, "*")`, true},
		"outer":        {innerOuterAlg(v1pb.Algorithm_InnerOuterMask_OUTER, 1, 1, "#"), `Outer mask (prefix 1, suffix 1, "#")`, true},
		"sha256":       {sha256Alg(), `Hash (SHA-256)`, true},
	} {
		diff, err := diffMaskingRules(nil, []*v1pb.MaskingRulePolicy_MaskingRule{algMaskingRule("r1", "", `resource.environment_id == "prod"`, tc.alg)}, types, "")
		require.NoError(t, err, name)
		require.Equal(t, []formChange{{"Add rule 1, " + tc.phrase + ": env \"prod\", every column", tc.unmasks}}, diff.changes, name)
	}

	// Stored legacy semantic types (and built-in entity types with no algorithm)
	// state what each type does when removed or kept.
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
	types, err := semanticTypesFromSetting(nil)
	require.NoError(t, err)
	partialAlg := rangeMaskAlg(&v1pb.Algorithm_RangeMask_Slice{Start: 0, End: 4, Substitution: "*"})
	prod := algMaskingRule("r1", "Prod", `resource.environment_id == "prod"`, fullMaskAlg(""))
	test := algMaskingRule("r2", "Test", `resource.environment_id == "test"`, partialAlg)
	legacyProd := maskingRule("r1", "Prod", `resource.environment_id == "prod"`, "bb.default")
	with := func(rule *v1pb.MaskingRulePolicy_MaskingRule, change func(*v1pb.MaskingRulePolicy_MaskingRule)) *v1pb.MaskingRulePolicy_MaskingRule {
		changed := proto.CloneOf(rule)
		change(changed)
		return changed
	}
	rules := func(rules ...*v1pb.MaskingRulePolicy_MaskingRule) []*v1pb.MaskingRulePolicy_MaskingRule { return rules }
	for name, tc := range map[string]struct {
		stored, requested []*v1pb.MaskingRulePolicy_MaskingRule
		want              []formChange
	}{
		"removed": {stored: rules(prod), requested: nil,
			want: []formChange{{"Remove, Full mask: env \"prod\", every column", true}}},
		"a full mask added before the kept rules": {stored: rules(test), requested: rules(prod, test),
			want: []formChange{{"Add rule 1 \"Prod\", Full mask: env \"prod\", every column", false}}},
		"a partial mask added after the kept rules": {stored: rules(prod), requested: rules(prod, test),
			want: []formChange{{"Add rule 2 \"Test\", Partial mask ([0:4]=\"*\"): env \"test\", every column", true}}},
		"moved": {stored: rules(prod, test), requested: rules(test, prod),
			want: []formChange{{"Move to rule 2, Full mask, now behind \"Test\" (Partial mask ([0:4]=\"*\")): env \"prod\", every column", true}}},
		"given a partial mask": {stored: rules(prod),
			requested: rules(with(prod, func(r *v1pb.MaskingRulePolicy_MaskingRule) { r.Algorithm = proto.CloneOf(partialAlg) })),
			want:      []formChange{{"Change mask, Full mask to Partial mask ([0:4]=\"*\"): env \"prod\", every column", true}}},
		"given a full mask": {stored: rules(test),
			requested: rules(with(test, func(r *v1pb.MaskingRulePolicy_MaskingRule) { r.Algorithm = fullMaskAlg("") })),
			want:      []formChange{{"Change mask, Partial mask ([0:4]=\"*\") to Full mask: env \"test\", every column", false}}},
		"legacy migrated to full mask": {stored: rules(legacyProd),
			requested: rules(algMaskingRule("r1", "Prod", `resource.environment_id == "prod"`, fullMaskAlg(""))),
			want:      []formChange{{"Change mask, legacy \"bb.default\" (Full mask) to Full mask: env \"prod\", every column", false}}},
		"legacy migrated to sha256": {stored: rules(legacyProd),
			requested: rules(algMaskingRule("r1", "Prod", `resource.environment_id == "prod"`, sha256Alg())),
			want:      []formChange{{"Change mask, legacy \"bb.default\" (Full mask) to Hash (SHA-256): env \"prod\", every column", true}}},
		"renamed": {stored: rules(prod),
			requested: rules(with(prod, func(r *v1pb.MaskingRulePolicy_MaskingRule) { r.Condition.Title = "Production" })),
			want:      []formChange{{"Rename to \"Production\": env \"prod\", every column", false}}},
		"a partial mask renamed": {stored: rules(test),
			requested: rules(with(test, func(r *v1pb.MaskingRulePolicy_MaskingRule) { r.Condition.Title = "Testing" })),
			want:      []formChange{{"Rename to \"Testing\": env \"test\", every column", false}}},
		"renamed to no title": {stored: rules(prod),
			requested: rules(with(prod, func(r *v1pb.MaskingRulePolicy_MaskingRule) { r.Condition.Title = "" })),
			want:      []formChange{{"Rename to untitled: env \"prod\", every column", false}}},
		"given a full mask, moved and renamed": {stored: rules(test, prod),
			requested: rules(prod, with(test, func(r *v1pb.MaskingRulePolicy_MaskingRule) {
				r.Algorithm = fullMaskAlg("")
				r.Condition.Title = "Testing"
			})),
			want: []formChange{{"Change mask, Partial mask ([0:4]=\"*\") to Full mask; move to rule 2, now behind 1 rule with the same mask; rename to \"Testing\": env \"test\", every column", true}}},
		"condition changed": {stored: rules(prod),
			requested: rules(algMaskingRule("r3", "Prod", `resource.environment_id == "production"`, fullMaskAlg(""))),
			want: []formChange{
				{"Remove, Full mask: env \"prod\", every column", true},
				{"Add rule 1 \"Prod\", Full mask: env \"production\", every column", false},
			}},
	} {
		t.Run(name, func(t *testing.T) {
			diff, err := diffMaskingRules(tc.stored, tc.requested, types, "")
			require.NoError(t, err)
			require.Equal(t, tc.want, diff.changes)
		})
	}
}

// A change that can unmask data says so in the message: masking applies to the
// user's own queries too.
func TestAdministerMaskingRulesSaysAChangeCanUnmaskData(t *testing.T) {
	mock := &maskingMock{}
	mock.setStored(maskingRule("r1", "Prod", `resource.environment_id == "prod"`, "bb.default"))
	user := &asker{answer: &mcp.ElicitResult{Action: "decline"}}
	_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})

	res := callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false))))
	require.Contains(t, resultText(t, res), "Not changed: the user declined")
	require.Equal(t, strings.Join([]string{
		`Change the masking rules, as alice@example.com?`,
		"Remove, Full mask: env \"prod\", every column",
		maskingRulesUnmask,
	}, "\n"), user.lastParams(t).Message)
	require.Equal(t, "No masking rule is left, so each column keeps its own mask.", choiceDescription(t, user.lastParams(t)))
	require.Empty(t, mock.calls())
}

// With the question and three change lines, the message is full, so the fixed
// sentence ends the description. Kept rules say what they decide.
func TestAdministerMaskingRulesLeavesTheFixedSentenceToAFullDescription(t *testing.T) {
	mock := &maskingMock{}
	kept := maskingRule("r1", "A", `resource.environment_id == "a"`, "bb.default")
	mock.setStored(kept)
	user := &asker{answer: &mcp.ElicitResult{Action: "decline"}}
	_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})

	res := callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false, proto.CloneOf(kept),
		algMaskingRule("r2", "B", `resource.environment_id == "b"`, fullMaskAlg("")),
		algMaskingRule("r3", "C", `resource.environment_id == "c"`, fullMaskAlg("")),
		algMaskingRule("r4", "D", `resource.environment_id == "d"`, fullMaskAlg(""))))))
	require.Contains(t, resultText(t, res), "Not changed: the user declined")
	require.Equal(t, strings.Join([]string{
		`Change the masking rules, as alice@example.com?`,
		"Add rule 2 \"B\", Full mask: env \"b\", every column",
		"Add rule 3 \"C\", Full mask: env \"c\", every column",
		"Add rule 4 \"D\", Full mask: env \"d\", every column",
	}, "\n"), user.lastParams(t).Message)
	require.Equal(t, "The masking rules, in the order masking tries them:\n"+
		"1. \"A\" (kept), Full mask: env \"a\", every column\n"+
		"2. \"B\" (new), Full mask: `resource.environment_id == \"b\"`\n"+
		"3. \"C\" (new), Full mask: `resource.environment_id == \"c\"`\n"+
		"4. \"D\" (new), Full mask: `resource.environment_id == \"d\"`\n"+maskingRulesApply,
		choiceDescription(t, user.lastParams(t)))
}

// The first matching rule decides a column's mask, so a move's line gives the
// moved rule's type and says what the rule passed: the rule it is now behind
// takes the columns both match.
func TestAdministerMaskingRulesMoveStatesItsTypeAndTheRuleItPasses(t *testing.T) {
	types, err := semanticTypesFromSetting(nil)
	require.NoError(t, err)
	full := maskingRule("r1", "SSN", `resource.column_name == "ssn"`, "bb.default")
	partial := maskingRule("r2", "PII", `resource.column_name in ["email", "ssn"]`, "bb.default-partial")
	diff, err := diffMaskingRules([]*v1pb.MaskingRulePolicy_MaskingRule{full, partial}, []*v1pb.MaskingRulePolicy_MaskingRule{partial, full}, types, "")
	require.NoError(t, err)
	form, err := maskingRulesForm(withUserEmail(context.Background(), "alice@example.com"), diff, "")
	require.NoError(t, err)
	require.Contains(t, unwrapMessage(form.message), `Move to rule 2, Full mask, now behind "PII" (Partial mask): any db, any table, column "ssn"`)
	require.Equal(t, "The masking rules, in the order masking tries them:\n"+
		"1. \"PII\" (kept), Partial mask: any db, any table, columns (\"email\", \"ssn\")\n"+
		"2. \"SSN\" (changed), Full mask: `resource.column_name == \"ssn\"`\n"+maskingRulesApply, unwrapMessage(form.description))
}

// The rule list under the choice is cut, so the move's line alone must tell
// two moves apart that mask a column differently: after nine rules, a swap
// that takes a column from a full mask to a partial one, and the same swap of
// two partial masks.
func TestAdministerMaskingRulesMoveTellsWhichMaskWinsPastTheListsCut(t *testing.T) {
	asked := func(salaryType string) (message, description string) {
		var kept []*v1pb.MaskingRulePolicy_MaskingRule
		for i := range 9 {
			kept = append(kept, maskingRule(fmt.Sprintf("r%d", i), fmt.Sprintf("Rule %d", i+1), fmt.Sprintf(`resource.column_name == "column_%02d"`, i), "bb.default"))
		}
		salary := maskingRule("r-salary", "Salary", `resource.table_name == "employee" && resource.column_name == "salary"`, salaryType)
		table := maskingRule("r-table", "Employee table", `resource.table_name == "employee"`, "bb.default-partial")
		message, description, refusal := askedMaskingChange(t, slices.Concat(kept, []*v1pb.MaskingRulePolicy_MaskingRule{salary, table}), slices.Concat(kept, []*v1pb.MaskingRulePolicy_MaskingRule{table, salary}))
		require.Empty(t, refusal)
		return unwrapMessage(message), description
	}
	full, description := asked("bb.default")
	require.Contains(t, description, "... and 3 more rules, tried after these.", "the list is cut before the two rules")
	require.NotContains(t, description, "Salary")
	require.Contains(t, full, `Move to rule 11, Full mask, now behind "Employee table" (Partial mask): any db, "employee"."salary"`)
	partial, _ := asked("bb.default-partial")
	require.Contains(t, partial, `Move to rule 11, Partial mask, now behind 1 rule with the same mask: any db, "employee"."salary"`)
}

// The rule list under the choice is cut, so the line that adds a rule states
// every field the request sets on it, wherever the rule lands in the list.
func TestAdministerMaskingRulesAddedRuleLineStatesEveryFieldOfTheRule(t *testing.T) {
	// Every leaf field under maskingRulesPath is accounted for: either stated
	// on an added rule's line for its algorithm variant, or refused on new rules
	// (deprecated semantic_type and md5_mask).
	covered := map[string]bool{
		"id":                                       true,
		"condition.expression":                     true,
		"condition.title":                          true,
		"semantic_type":                            true,
		"algorithm.full_mask.substitution":         true,
		"algorithm.range_mask.slices.start":        true,
		"algorithm.range_mask.slices.end":          true,
		"algorithm.range_mask.slices.substitution": true,
		"algorithm.md5_mask.salt":                  true,
		"algorithm.inner_outer_mask.prefix_len":    true,
		"algorithm.inner_outer_mask.suffix_len":    true,
		"algorithm.inner_outer_mask.type":          true,
		"algorithm.inner_outer_mask.substitution":  true,
		"algorithm.sha256_mask":                    true,
	}
	require.ElementsMatch(t, requestRuleFields(maskingRequestFields, maskingRulesPath), slices.Collect(maps.Keys(covered)))

	types, err := semanticTypesFromSetting(nil)
	require.NoError(t, err)
	alice := withUserEmail(context.Background(), "alice@example.com")

	for name, tc := range map[string]struct {
		alg   *v1pb.Algorithm
		words []string
	}{
		"fullMask": {
			alg:   fullMaskAlg("###"),
			words: []string{"Add rule ", `any db, "payroll"."amount"`, `"Payroll numbers", `, `Full mask ("###")`},
		},
		"rangeMask": {
			alg:   rangeMaskAlg(&v1pb.Algorithm_RangeMask_Slice{Start: 1, End: 5, Substitution: "X"}),
			words: []string{"Add rule ", `any db, "payroll"."amount"`, `"Payroll numbers", `, `Partial mask ([1:5]="X")`},
		},
		"innerOuterMask": {
			alg:   innerOuterAlg(v1pb.Algorithm_InnerOuterMask_INNER, 2, 4, "*"),
			words: []string{"Add rule ", `any db, "payroll"."amount"`, `"Payroll numbers", `, `Inner mask (prefix 2, suffix 4, "*")`},
		},
		"sha256Mask": {
			alg:   sha256Alg(),
			words: []string{"Add rule ", `any db, "payroll"."amount"`, `"Payroll numbers", `, `Hash (SHA-256)`},
		},
	} {
		t.Run(name, func(t *testing.T) {
			added := algMaskingRule("r-new", "Payroll numbers", `resource.table_name == "payroll" && resource.column_name == "amount"`, tc.alg)
			for _, kept := range []int{0, 2, 9, 40} {
				var stored []*v1pb.MaskingRulePolicy_MaskingRule
				for i := range kept {
					stored = append(stored, algMaskingRule(fmt.Sprintf("r%d", i), fmt.Sprintf("Rule %d", i+1), fmt.Sprintf(`resource.column_name == "column_%02d"`, i), fullMaskAlg("")))
				}
				for _, place := range []int{0, len(stored)} {
					diff, err := diffMaskingRules(stored, slices.Insert(slices.Clone(stored), place, added), types, "")
					require.NoError(t, err)
					require.Len(t, diff.changes, 1)
					for _, words := range tc.words {
						require.Contains(t, diff.changes[0].text, words, "%s, %d kept rules", words, kept)
					}
					form, err := maskingRulesForm(alice, diff, "")
					require.NoError(t, err)
					require.Contains(t, unwrapMessage(form.message+"\n"+form.description), diff.changes[0].text, "%d kept rules", kept)
				}
			}
		})
	}

	// A rule with no title says nothing of one.
	diff, err := diffMaskingRules(nil, []*v1pb.MaskingRulePolicy_MaskingRule{algMaskingRule("r-new", "", `resource.column_name == "ssn"`, fullMaskAlg(""))}, types, "")
	require.NoError(t, err)
	require.Equal(t, []formChange{{text: `Add rule 1, Full mask: any db, any table, column "ssn"`}}, diff.changes)
}

// A masking move counts the rules it passes as an approval move does. A rule
// of the moved rule's mask changes no mask. Only a full mask hides every
// value, so a rule with none is counted apart: a hash, a partial mask, a type
// that masks nothing, an unknown type and no type. A moved rule with none can
// pass rules of its own mask, which have none either. A side where it passes
// one of them and a rule of another mask with none counts the rules of other
// masks, and gives in brackets how many of those have none.
func TestMaskingMoveCountsTheRulesItPasses(t *testing.T) {
	types, err := semanticTypesFromSetting([]*v1pb.SemanticTypeSetting_SemanticType{
		semanticType("email", "Email", &v1pb.Algorithm{Mask: &v1pb.Algorithm_Md5Mask{Md5Mask: &v1pb.Algorithm_MD5Mask{}}}),
		semanticType("plain", "Plain", nil),
		semanticType("redacted", "Redacted", &v1pb.Algorithm{Mask: &v1pb.Algorithm_FullMask_{FullMask: &v1pb.Algorithm_FullMask{Substitution: "*"}}}),
	})
	require.NoError(t, err)
	for name, tc := range map[string]struct {
		mover  string
		passed []string
		want   string
	}{
		"rules of its mask":                   {"bb.default", []string{"bb.default", "bb.default"}, "Full mask, now behind 2 rules with the same mask"},
		"a hash and a partial mask":           {"bb.default", []string{"email", "bb.default-partial"}, "Full mask, now behind 2 rules with no full mask"},
		"a type that masks nothing":           {"bb.default", []string{"plain", "bb.default", "bb.default"}, "Full mask, now behind 3 rules, 1 of them with no full mask"},
		"an unknown type and no type":         {"redacted", []string{"bb.typo", ""}, `"Redacted" (Full mask), now behind 2 rules with no full mask`},
		"another full mask":                   {"bb.default", []string{"redacted", "redacted"}, "Full mask, now behind 2 rules with other masks"},
		"another full mask among its mask":    {"bb.default", []string{"redacted", "bb.default"}, "Full mask, now behind 2 rules, 1 of them with other masks"},
		"every kind":                          {"bb.default", []string{"bb.default", "email", "", "redacted"}, "Full mask, now behind 4 rules, 2 with no full mask and 1 with other masks"},
		"two rules with no type, as its own":  {"", []string{"", ""}, "no type (each column's own type), now behind 2 rules with the same mask"},
		"a partial mask behind full masks":    {"bb.default-partial", []string{"bb.default", "redacted"}, "Partial mask, now behind 2 rules with other masks"},
		"a partial mask behind another's":     {"bb.default-partial", []string{"email", "email"}, "Partial mask, now behind 2 rules with no full mask"},
		"a partial mask behind partial masks": {"bb.default-partial", []string{"bb.default-partial", "bb.default-partial"}, "Partial mask, now behind 2 rules with the same mask"},
		"a partial mask, its mask and a hash": {"bb.default-partial", []string{"bb.default-partial", "email"}, "Partial mask, now behind 2 rules, 1 with other masks (no full mask)"},
		"a partial mask behind every kind":    {"bb.default-partial", []string{"bb.default-partial", "email", "bb.default"}, "Partial mask, now behind 3 rules, 2 with other masks (1 with no full mask)"},
		"a hash, its mask and three types":    {"email", []string{"email", "plain", "bb.typo", ""}, `"Email" (Hash (MD5)), now behind 4 rules, 3 with other masks (no full mask)`},
		"two hashes among every kind":         {"email", []string{"email", "email", "plain", "", "bb.typo", "bb.default"}, `"Email" (Hash (MD5)), now behind 6 rules, 4 with other masks (3 with no full mask)`},
		"a partial mask, none of its mask":    {"bb.default-partial", []string{"email", "bb.default", "plain"}, "Partial mask, now behind 3 rules, 2 with no full mask and 1 with other masks"},
		"a partial mask, its mask and a full": {"bb.default-partial", []string{"bb.default-partial", "bb.default"}, "Partial mask, now behind 2 rules, 1 of them with other masks"},
	} {
		t.Run(name, func(t *testing.T) {
			mover := maskingRule("r-mover", "Mover", `resource.column_name == "mover"`, tc.mover)
			var passed []*v1pb.MaskingRulePolicy_MaskingRule
			for i, semanticType := range tc.passed {
				passed = append(passed, maskingRule(fmt.Sprintf("r%d", i), fmt.Sprintf("Rule %d", i+1), fmt.Sprintf(`resource.column_name == "c%d"`, i), semanticType))
			}
			stored := slices.Concat([]*v1pb.MaskingRulePolicy_MaskingRule{mover}, passed)
			requested := slices.Concat(passed, []*v1pb.MaskingRulePolicy_MaskingRule{mover})
			diff, err := diffMaskingRules(stored, requested, types, "")
			require.NoError(t, err)
			require.Equal(t, []formChange{{text: fmt.Sprintf("Move to rule %d, %s: any db, any table, column \"mover\"", len(requested), tc.want), effect: true}}, diff.changes)
			// The way back reads from the other side.
			back, err := diffMaskingRules(requested, stored, types, "")
			require.NoError(t, err)
			require.Equal(t, []formChange{{text: fmt.Sprintf("Move to rule 1, %s: any db, any table, column \"mover\"", strings.Replace(tc.want, "now behind", "now ahead of", 1)), effect: true}}, back.changes)
		})
	}
}

// Two conditions can spell one scope: the terms in another order, "in" for one
// value, another quote. A scope phrase would then name two rules, so each is
// stated as typed, on every line and row that names it. Here the order of the
// two decides a mask: the partial mask between them takes "pay"."amount" once
// the first is gone, and six rules ahead of them fill the rows of the list.
func TestMaskingFormTellsRulesThatReadAsOneScopeApart(t *testing.T) {
	types, err := semanticTypesFromSetting(nil)
	require.NoError(t, err)
	alice := withUserEmail(context.Background(), "alice@example.com")
	const first, second = `resource.table_name == "pay" && resource.column_name == "amount"`, `resource.column_name in ['amount'] && resource.table_name == "pay"`
	require.Equal(t, scopeText(first), scopeText(second), "the two read as one scope")
	var stored []*v1pb.MaskingRulePolicy_MaskingRule
	for i := range 6 {
		stored = append(stored, maskingRule(fmt.Sprintf("f%d", i), "", fmt.Sprintf(`resource.table_name == "a_table_with_a_long_name_%02d" && resource.column_name == "a_column_with_a_long_name_%02d"`, i, i), "bb.default"))
	}
	stored = append(stored,
		maskingRule("r-first", "", first, "bb.default"),
		maskingRule("r-between", "", `resource.table_name == "pay"`, "bb.default-partial"),
		maskingRule("r-second", "", second, "bb.default"))
	clone := func() []*v1pb.MaskingRulePolicy_MaskingRule {
		var rules []*v1pb.MaskingRulePolicy_MaskingRule
		for _, rule := range stored {
			rules = append(rules, proto.CloneOf(rule))
		}
		return rules
	}
	for name, change := range map[string]func(rules []*v1pb.MaskingRulePolicy_MaskingRule, i int) []*v1pb.MaskingRulePolicy_MaskingRule{
		"removed": func(rules []*v1pb.MaskingRulePolicy_MaskingRule, i int) []*v1pb.MaskingRulePolicy_MaskingRule {
			return slices.Delete(rules, i, i+1)
		},
		"given another mask": func(rules []*v1pb.MaskingRulePolicy_MaskingRule, i int) []*v1pb.MaskingRulePolicy_MaskingRule {
			rules[i].SemanticType = "" //nolint:staticcheck // exercises legacy rule migration
			rules[i].Algorithm = sha256Alg()
			return rules
		},
		"renamed": func(rules []*v1pb.MaskingRulePolicy_MaskingRule, i int) []*v1pb.MaskingRulePolicy_MaskingRule {
			rules[i].Condition.Title = "Pay"
			return rules
		},
		"moved first": func(rules []*v1pb.MaskingRulePolicy_MaskingRule, i int) []*v1pb.MaskingRulePolicy_MaskingRule {
			moved := rules[i]
			return slices.Insert(slices.Delete(rules, i, i+1), 0, moved)
		},
	} {
		t.Run(name, func(t *testing.T) {
			var forms []string
			for i, condition := range map[int]string{6: first, 8: second} {
				diff, err := diffMaskingRules(stored, change(clone(), i), types, "")
				require.NoError(t, err)
				require.Len(t, diff.changes, 1)
				require.True(t, strings.HasSuffix(diff.changes[0].text, ": "+conditionText(condition)), diff.changes[0].text)
				form, err := maskingRulesForm(alice, diff, "")
				require.NoError(t, err)
				forms = append(forms, form.message+"\n"+form.description)
			}
			require.NotEqual(t, forms[0], forms[1])
		})
	}

	// A rule no other reads as keeps its scope, in the same list.
	diff, err := diffMaskingRules(stored, clone()[1:], types, "")
	require.NoError(t, err)
	require.Equal(t, `Remove, Full mask: any db, "a_table_with_a_long_name_00"."a_column_with_a_long_name_00"`, diff.changes[0].text)

	// A new rule that reads as a stored one is stated as typed, and so is the
	// stored one, in its row of the list.
	one := []*v1pb.MaskingRulePolicy_MaskingRule{maskingRule("r-first", "", first, "bb.default")}
	diff, err = diffMaskingRules(one, append(slices.Clone(one), algMaskingRule("r-second", "", second, sha256Alg())), types, "")
	require.NoError(t, err)
	require.Equal(t, []formChange{{text: "Add rule 2, Hash (SHA-256): " + conditionText(second), effect: true}}, diff.changes)
	form, err := maskingRulesForm(alice, diff, "")
	require.NoError(t, err)
	require.Contains(t, unwrapMessage(form.description), "1. untitled (kept), Full mask: "+conditionText(first))
}

// Two stored types can have one title and one algorithm, with other settings.
// A stored rule can hold either, so each is named with its ID too. A type no
// other reads as is named as before.
func TestMaskingFormNamesATypeByItsIDWhenAnotherReadsTheSame(t *testing.T) {
	rangeMask := func(end int32) *v1pb.Algorithm {
		return &v1pb.Algorithm{Mask: &v1pb.Algorithm_RangeMask_{RangeMask: &v1pb.Algorithm_RangeMask{Slices: []*v1pb.Algorithm_RangeMask_Slice{{Start: 0, End: end, Substitution: "*"}}}}}
	}
	types, err := semanticTypesFromSetting([]*v1pb.SemanticTypeSetting_SemanticType{
		semanticType("card-4", "Card", rangeMask(4)),
		semanticType("card-12", "Card", rangeMask(12)),
		semanticType("plain-a", "Plain", nil),
		semanticType("plain-b", "Plain", nil),
		semanticType("email", "Email", &v1pb.Algorithm{Mask: &v1pb.Algorithm_Md5Mask{Md5Mask: &v1pb.Algorithm_MD5Mask{}}}),
		// A stored type can have a built-in type's title and algorithm. The
		// built-in one is named by its algorithm alone, so the two read apart.
		semanticType("mine", "Default", &v1pb.Algorithm{Mask: &v1pb.Algorithm_FullMask_{FullMask: &v1pb.Algorithm_FullMask{Substitution: "*"}}}),
	})
	require.NoError(t, err)
	diff := &maskingRulesDiff{types: types}
	card4, card12 := diff.typePhrase("card-4"), diff.typePhrase("card-12")
	require.Equal(t, `"Card" (Partial mask, ID "card-4")`, card4)
	require.Equal(t, `"Card" (Partial mask, ID "card-12")`, card12)
	require.Equal(t, `"Plain" (masks nothing, ID "plain-a")`, diff.typePhrase("plain-a"))
	require.Equal(t, `"Plain" (masks nothing, ID "plain-b")`, diff.typePhrase("plain-b"))
	require.Equal(t, `"Email" (Hash (MD5))`, diff.typePhrase("email"))
	require.Equal(t, `"Default" (Full mask)`, diff.typePhrase("mine"))
	require.Equal(t, "Full mask", diff.typePhrase("bb.default"))

	// Removing either stored legacy rule names it with its distinguishing ID.
	var lines []string
	for _, id := range []string{"card-4", "card-12"} {
		diff, err := diffMaskingRules([]*v1pb.MaskingRulePolicy_MaskingRule{maskingRule("r1", "Cards", `resource.column_name == "pan"`, id)}, nil, types, "")
		require.NoError(t, err)
		require.Len(t, diff.changes, 1)
		lines = append(lines, diff.changes[0].text)
	}
	require.Equal(t, `Remove, `+card4+`: any db, any table, column "pan"`, lines[0])
	require.Equal(t, `Remove, `+card12+`: any db, any table, column "pan"`, lines[1])
}

// A move names the one rule it passes on a side when that rule has another
// mask and its label is within passedNameWidth: by its title, or by its place
// when it has none, with its mask.
func TestMaskingMoveNamesAPassedRuleWithinItsWidth(t *testing.T) {
	types, err := semanticTypesFromSetting([]*v1pb.SemanticTypeSetting_SemanticType{
		semanticType("contact", "Customer contact data", &v1pb.Algorithm{Mask: &v1pb.Algorithm_Md5Mask{Md5Mask: &v1pb.Algorithm_MD5Mask{}}}),
	})
	require.NoError(t, err)
	// Two rows of padding keep the padded rule in place: the other move is
	// shorter.
	const pad = `resource.table_name == "a_table_with_a_long_name_that_takes_the_row" && resource.schema_name == "a_schema_with_a_long_name_too" && `
	for name, tc := range map[string]struct {
		title, semanticType string
		want                string
	}{
		"a title":                   {"Emails", "bb.default-partial", `now ahead of "Emails" (Partial mask)`},
		"no title":                  {"", "bb.default-partial", "now ahead of rule 2 (Partial mask)"},
		"a type with a title":       {"Emails", "contact", `now ahead of "Emails" ("Customer contact data" (Hash (MD5)))`},
		"a label of 48 columns":     {strings.Repeat("T", 31), "bb.default-partial", `now ahead of "` + strings.Repeat("T", 31) + `" (Partial mask)`},
		"a label of 49 columns":     {strings.Repeat("T", 32), "bb.default-partial", "now ahead of 1 rule with no full mask"},
		"a type that takes it past": {"Emails here", "contact", "now ahead of 1 rule with no full mask"},
		"its own mask, any length":  {strings.Repeat("T", 60), "bb.default", "now ahead of 1 rule with the same mask"},
	} {
		t.Run(name, func(t *testing.T) {
			mover := maskingRule("r-mover", "Mover", `resource.column_name == "mover"`, "bb.default")
			passed := maskingRule("r-passed", tc.title, pad+`resource.column_name == "passed"`, tc.semanticType)
			diff, err := diffMaskingRules([]*v1pb.MaskingRulePolicy_MaskingRule{passed, mover}, []*v1pb.MaskingRulePolicy_MaskingRule{mover, passed}, types, "")
			require.NoError(t, err)
			require.Equal(t, []formChange{{text: "Move to rule 1, Full mask, " + tc.want + `: any db, any table, column "mover"`, effect: true}}, diff.changes)
		})
	}
}

func TestAdministerMaskingRulesRefusesBeforeAsking(t *testing.T) {
	prod := algMaskingRule("r1", "Prod", `resource.environment_id == "prod"`, fullMaskAlg(""))
	withPolicy := func(change func(*v1pb.UpdatePolicyRequest)) *v1pb.UpdatePolicyRequest {
		request := maskingRequest(true, proto.CloneOf(prod))
		change(request)
		return request
	}
	described := algMaskingRule("r9", "Stored", `resource.environment_id == "test"`, fullMaskAlg(""))
	described.Condition.Description = "set through the API"
	located := algMaskingRule("r9", "Stored", `resource.environment_id == "test"`, fullMaskAlg(""))
	located.Condition.Location = "set through the API"
	bothSet := algMaskingRule("r1", "Both", `resource.environment_id == "prod"`, fullMaskAlg(""))
	bothSet.SemanticType = "bb.default" //nolint:staticcheck // tests rejecting both algorithm and legacy semantic_type
	for name, tc := range map[string]struct {
		stored  []*v1pb.MaskingRulePolicy_MaskingRule
		none    bool
		request *v1pb.UpdatePolicyRequest
		want    string
	}{
		"another policy": {request: withPolicy(func(r *v1pb.UpdatePolicyRequest) { r.Policy.Name = "workspaces/ws-test/policies/masking_exemption" }),
			want: "UNSUPPORTED_CHANGE"},
		"another workspace": {request: withPolicy(func(r *v1pb.UpdatePolicyRequest) { r.Policy.Name = "workspaces/ws-other/policies/masking_rule" }),
			want: "UNSUPPORTED_CHANGE"},
		"the policy type in capitals": {request: withPolicy(func(r *v1pb.UpdatePolicyRequest) { r.Policy.Name = "workspaces/ws-test/policies/MASKING_RULE" }),
			want: "UNSUPPORTED_CHANGE"},
		"another policy type": {request: withPolicy(func(r *v1pb.UpdatePolicyRequest) { r.Policy.Type = v1pb.PolicyType_MASKING_EXEMPTION }),
			want: "UNSUPPORTED_CHANGE"},
		"no rule list": {request: withPolicy(func(r *v1pb.UpdatePolicyRequest) { r.Policy.Policy = nil }),
			want: "no policy.maskingRulePolicy"},
		"another update mask": {request: withPolicy(func(r *v1pb.UpdatePolicyRequest) { r.UpdateMask.Paths = []string{"enforce"} }),
			want: "updateMask"},
		"inherit from parent": {request: withPolicy(func(r *v1pb.UpdatePolicyRequest) { r.Policy.InheritFromParent = true }),
			want: "policy.inherit_from_parent"},
		"a condition description": {request: maskingRequest(true, described),
			want: "policy.masking_rule_policy.rules.condition.description"},
		"a stored condition description": {stored: []*v1pb.MaskingRulePolicy_MaskingRule{described}, request: maskingRequest(true, prod),
			want: "a stored masking rule sets policy.masking_rule_policy.rules.condition.description"},
		"a condition location": {request: maskingRequest(true, located),
			want: "policy.masking_rule_policy.rules.condition.location"},
		"a stored condition location": {stored: []*v1pb.MaskingRulePolicy_MaskingRule{located}, request: maskingRequest(true, prod),
			want: "a stored masking rule sets policy.masking_rule_policy.rules.condition.location"},
		"no id": {request: maskingRequest(true, algMaskingRule("", "Prod", `resource.environment_id == "prod"`, fullMaskAlg(""))),
			want: "rule 1 has no id"},
		"an id twice": {request: maskingRequest(true, prod, algMaskingRule("r1", "Test", `resource.environment_id == "test"`, fullMaskAlg(""))),
			want: "two rules have the id"},
		"a kept rule with a new id": {stored: []*v1pb.MaskingRulePolicy_MaskingRule{prod},
			request: maskingRequest(true, algMaskingRule("r2", "Prod", `resource.environment_id == "prod"`, fullMaskAlg(""))),
			want:    "the stored rule for that condition has the id"},
		"no condition": {request: maskingRequest(true, &v1pb.MaskingRulePolicy_MaskingRule{Id: "r1", Algorithm: fullMaskAlg("")}),
			want: "rule 1 has no condition"},
		"an invalid condition": {request: maskingRequest(true, algMaskingRule("r1", "", `resource.environment == "prod"`, fullMaskAlg(""))),
			want: "is not a masking rule condition"},
		"one condition twice": {request: maskingRequest(true, prod, algMaskingRule("r2", "Again", `resource.environment_id == "prod"`, fullMaskAlg(""))),
			want: "two requested masking rules have the condition"},
		"one stored condition twice": {stored: []*v1pb.MaskingRulePolicy_MaskingRule{prod, algMaskingRule("r2", "Again", `resource.environment_id == "prod"`, fullMaskAlg(""))},
			request: maskingRequest(true, prod),
			want:    "two stored masking rules have the condition"},
		"no stored policy and no allowMissing": {none: true, request: maskingRequest(false, prod),
			want: "allowMissing"},
		"both algorithm and semanticType": {request: maskingRequest(true, bothSet),
			want: "sets both algorithm and semanticType"},
		"new rule with deprecated semanticType": {request: maskingRequest(true, maskingRule("r1", "Legacy", `resource.environment_id == "prod"`, "bb.default")),
			want: "sets deprecated semanticType"},
		"changed rule setting deprecated semanticType": {
			stored:  []*v1pb.MaskingRulePolicy_MaskingRule{maskingRule("r1", "Legacy", `resource.environment_id == "prod"`, "bb.default")},
			request: maskingRequest(false, maskingRule("r1", "Legacy", `resource.environment_id == "prod"`, "bb.default-partial")),
			want:    "sets deprecated semanticType",
		},
		"new rule with no algorithm": {request: maskingRequest(true, maskingRule("r1", "Empty", `resource.environment_id == "prod"`, "")),
			want: "rule 1 has no algorithm"},
		"new rule with empty algorithm message": {request: maskingRequest(true, algMaskingRule("r1", "Empty", `resource.environment_id == "prod"`, &v1pb.Algorithm{})),
			want: "rule 1 has no algorithm"},
		"new rule with deprecated md5Mask": {request: maskingRequest(true, algMaskingRule("r1", "MD5", `resource.environment_id == "prod"`, md5Alg(""))),
			want: "uses deprecated md5Mask"},
		"changed rule switching to md5Mask": {
			stored:  []*v1pb.MaskingRulePolicy_MaskingRule{prod},
			request: maskingRequest(false, algMaskingRule("r1", "Prod", `resource.environment_id == "prod"`, md5Alg("s"))),
			want:    "uses deprecated md5Mask",
		},
		"fullMask substitution exceeds 16 bytes": {request: maskingRequest(true, algMaskingRule("r1", "Long", `resource.environment_id == "prod"`, fullMaskAlg("12345678901234567"))),
			want: "fullMask.substitution exceeds the 16-byte limit"},
		"rangeMask with no slices": {request: maskingRequest(true, algMaskingRule("r1", "NoSlices", `resource.environment_id == "prod"`, rangeMaskAlg())),
			want: "rangeMask has no slices"},
		"rangeMask with start >= end": {request: maskingRequest(true, algMaskingRule("r1", "BadSlice", `resource.environment_id == "prod"`, rangeMaskAlg(&v1pb.Algorithm_RangeMask_Slice{Start: 4, End: 2, Substitution: "*"}))),
			want: "rangeMask slice 1 must have start (4) less than end (2)"},
		"rangeMask with negative start >= end": {request: maskingRequest(true, algMaskingRule("r1", "BadNegSlice", `resource.environment_id == "prod"`, rangeMaskAlg(&v1pb.Algorithm_RangeMask_Slice{Start: -1, End: -4, Substitution: "*"}))),
			want: "rangeMask slice 1 must have start (-1) less than end (-4)"},
		"rangeMask with negative start and non-negative end": {request: maskingRequest(true, algMaskingRule("r1", "BadMixedSlice", `resource.environment_id == "prod"`, rangeMaskAlg(&v1pb.Algorithm_RangeMask_Slice{Start: -1, End: 2, Substitution: "*"}))),
			want: "rangeMask slice 1 cannot have negative start (-1) with non-negative end (2)"},
		"innerOuterMask unspecified type": {request: maskingRequest(true, algMaskingRule("r1", "Unspec", `resource.environment_id == "prod"`, innerOuterAlg(v1pb.Algorithm_InnerOuterMask_MASK_TYPE_UNSPECIFIED, 1, 1, "*"))),
			want: "innerOuterMask.type must be INNER or OUTER"},
		"innerOuterMask negative prefix": {request: maskingRequest(true, algMaskingRule("r1", "NegPrefix", `resource.environment_id == "prod"`, innerOuterAlg(v1pb.Algorithm_InnerOuterMask_INNER, -1, 2, "*"))),
			want: "innerOuterMask prefixLen and suffixLen must be non-negative"},
		"innerOuterMask negative suffix": {request: maskingRequest(true, algMaskingRule("r1", "NegSuffix", `resource.environment_id == "prod"`, innerOuterAlg(v1pb.Algorithm_InnerOuterMask_OUTER, 2, -1, "*"))),
			want: "innerOuterMask prefixLen and suffixLen must be non-negative"},
		"innerOuterMask outer zero margins": {request: maskingRequest(true, algMaskingRule("r1", "ZeroOuter", `resource.environment_id == "prod"`, innerOuterAlg(v1pb.Algorithm_InnerOuterMask_OUTER, 0, 0, "*"))),
			want: "outer innerOuterMask requires prefixLen or suffixLen greater than 0"},
		"innerOuterMask empty substitution": {request: maskingRequest(true, algMaskingRule("r1", "EmptyInner", `resource.environment_id == "prod"`, innerOuterAlg(v1pb.Algorithm_InnerOuterMask_INNER, 1, 1, ""))),
			want: "innerOuterMask.substitution cannot be empty"},
		"innerOuterMask substitution exceeds 16 bytes": {request: maskingRequest(true, algMaskingRule("r1", "LongInner", `resource.environment_id == "prod"`, innerOuterAlg(v1pb.Algorithm_InnerOuterMask_INNER, 1, 2, "12345678901234567"))),
			want: "innerOuterMask.substitution exceeds the 16-byte limit"},
		"unguarded classification_level < K": {request: maskingRequest(true, algMaskingRule("r1", "Low", `resource.classification_level < 3`, fullMaskAlg(""))),
			want: "without excluding unclassified columns (level 0)"},
		"unguarded classification_level <= K": {request: maskingRequest(true, algMaskingRule("r1", "Low", `resource.environment_id == "prod" && resource.classification_level <= 2`, fullMaskAlg(""))),
			want: "without excluding unclassified columns (level 0)"},
	} {
		t.Run(name, func(t *testing.T) {
			mock := &maskingMock{}
			if !tc.none {
				mock.setStored(tc.stored...)
			}
			user := &asker{answer: confirmAnswer(confirmChoiceApply)}
			_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})
			res := callAdminister(t, session, maskingParams(maskingBody(t, tc.request)))
			require.True(t, res.IsError, resultText(t, res))
			require.Contains(t, resultText(t, res), tc.want)
			require.Zero(t, user.asked.Load(), "a refused change is refused before the user is asked")
			require.Empty(t, mock.calls())
		})
	}
}

// The entry refuses a requested rule with no condition before the rules are
// compared, so only the comparison itself can see two of them.
func TestMaskingRulesWithNoConditionAreADuplicateToo(t *testing.T) {
	types, err := semanticTypesFromSetting(nil)
	require.NoError(t, err)
	prod := maskingRule("r1", "Prod", `resource.environment_id == "prod"`, "bb.default")
	empty := []*v1pb.MaskingRulePolicy_MaskingRule{maskingRule("r2", "One", "", "bb.default"), maskingRule("r3", "Two", "", "bb.default")}
	for name, tc := range map[string]struct {
		stored, requested []*v1pb.MaskingRulePolicy_MaskingRule
		want              string
	}{
		"stored":    {stored: slices.Concat([]*v1pb.MaskingRulePolicy_MaskingRule{prod}, empty), requested: []*v1pb.MaskingRulePolicy_MaskingRule{prod}, want: `two stored masking rules have the condition ""`},
		"requested": {stored: []*v1pb.MaskingRulePolicy_MaskingRule{prod}, requested: slices.Concat([]*v1pb.MaskingRulePolicy_MaskingRule{prod}, empty), want: `two requested masking rules have the condition ""`},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := diffMaskingRules(tc.stored, tc.requested, types, "")
			var refused *toolError
			require.ErrorAs(t, err, &refused)
			require.Equal(t, "DUPLICATE_CONDITION", refused.Code)
			require.Contains(t, refused.Message, tc.want)
		})
	}
}

func TestAdministerMaskingRulesRefusesAnAnswerOverRulesThatChanged(t *testing.T) {
	mock := &maskingMock{}
	mock.setStored(maskingRule("r1", "Prod", `resource.environment_id == "prod"`, "bb.default"))
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	// Another admin renames the stored rule while the form is open.
	user.whileAsked = func() {
		mock.setStored(maskingRule("r1", "Production", `resource.environment_id == "prod"`, "bb.default"))
	}
	_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})

	res := callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false,
		maskingRule("r1", "Prod", `resource.environment_id == "prod"`, "bb.default"),
		algMaskingRule("r2", "Test", `resource.environment_id == "test"`, fullMaskAlg(""))))))
	require.True(t, res.IsError)
	require.Contains(t, resultText(t, res), "STALE_CONFIRMATION")
	require.Contains(t, resultText(t, res), maskingRules.reread())
	require.Empty(t, mock.calls())
}

// The form states what each rule's type does, so an answer over a type that
// changed is refused even when only the description reads differently.
func TestAdministerMaskingRulesRefusesAnAnswerOverTypesThatChanged(t *testing.T) {
	md5 := &v1pb.Algorithm{Mask: &v1pb.Algorithm_Md5Mask{Md5Mask: &v1pb.Algorithm_MD5Mask{}}}
	mock := &maskingMock{types: []*v1pb.SemanticTypeSetting_SemanticType{semanticType("email", "Email", md5)}}
	kept := maskingRule("r1", "Emails", `resource.column_name == "email"`, "email")
	mock.setStored(kept)
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	// Another admin removes the email type's algorithm while the form is open.
	user.whileAsked = func() {
		mock.mu.Lock()
		defer mock.mu.Unlock()
		mock.types = []*v1pb.SemanticTypeSetting_SemanticType{semanticType("email", "Email", nil)}
	}
	_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})

	res := callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false,
		proto.CloneOf(kept), algMaskingRule("r2", "Prod", `resource.environment_id == "prod"`, fullMaskAlg(""))))))
	require.True(t, res.IsError, resultText(t, res))
	require.Contains(t, resultText(t, res), "STALE_CONFIRMATION")
	require.Empty(t, mock.calls())
}

// A type no rule names shows nowhere on the form, so the digest binds every
// type read.
func TestAdministerMaskingRulesRefusesAnAnswerOverATypeNoRuleNames(t *testing.T) {
	md5 := &v1pb.Algorithm{Mask: &v1pb.Algorithm_Md5Mask{Md5Mask: &v1pb.Algorithm_MD5Mask{}}}
	mock := &maskingMock{types: []*v1pb.SemanticTypeSetting_SemanticType{semanticType("email", "Email", md5)}}
	mock.setStored()
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	user.whileAsked = func() {
		mock.mu.Lock()
		defer mock.mu.Unlock()
		mock.types = []*v1pb.SemanticTypeSetting_SemanticType{semanticType("email", "Email", nil)}
	}
	_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})

	res := callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false,
		algMaskingRule("r1", "Prod", `resource.environment_id == "prod"`, fullMaskAlg(""))))))
	require.True(t, res.IsError, resultText(t, res))
	require.Contains(t, resultText(t, res), "STALE_CONFIRMATION")
	require.Empty(t, mock.calls())
}

// Two types can read the same on the form, so a removed rule that moves to the
// other one changes nothing the form shows; the digest binds the stored rules.
func TestAdministerMaskingRulesRefusesAnAnswerOverARemovedRuleMovedToALikeType(t *testing.T) {
	starred := &v1pb.Algorithm{Mask: &v1pb.Algorithm_FullMask_{FullMask: &v1pb.Algorithm_FullMask{Substitution: "*"}}}
	hashed := &v1pb.Algorithm{Mask: &v1pb.Algorithm_FullMask_{FullMask: &v1pb.Algorithm_FullMask{Substitution: "#"}}}
	mock := &maskingMock{types: []*v1pb.SemanticTypeSetting_SemanticType{semanticType("secret-a", "Secret", starred), semanticType("secret-b", "Secret", hashed)}}
	mock.setStored(maskingRule("r1", "SSN", `resource.column_name == "ssn"`, "secret-a"))
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	user.whileAsked = func() { mock.setStored(maskingRule("r1", "SSN", `resource.column_name == "ssn"`, "secret-b")) }
	_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})

	res := callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false))))
	require.True(t, res.IsError, resultText(t, res))
	require.Contains(t, resultText(t, res), "STALE_CONFIRMATION")
	require.Empty(t, mock.calls())
}

func TestAdministerMaskingRulesRefusesAnAnswerToAnotherRequest(t *testing.T) {
	mock := &maskingMock{}
	mock.setStored()
	s, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: (&asker{}).handle})
	state := signedMaskingState(t, s, nil, maskingBody(t, maskingRequest(false,
		algMaskingRule("r1", "Prod", `resource.environment_id == "prod"`, fullMaskAlg("")))), time.Now())
	// The same form: an added rule's id is not in it.
	params := maskingParams(maskingBody(t, maskingRequest(false,
		algMaskingRule("r2", "Prod", `resource.environment_id == "prod"`, fullMaskAlg("")))))
	params.InputResponses = mcp.InputResponseMap{confirmDecisionRequestID: confirmAnswer(confirmChoiceApply)}
	params.RequestState = state
	res := callAdminister(t, session, params)
	require.True(t, res.IsError, resultText(t, res))
	require.Contains(t, resultText(t, res), "STALE_CONFIRMATION")
	require.Empty(t, mock.calls())
}

// Four rules need five message lines. The message then counts them, and the
// description lists them first, since Claude Code's fullscreen renderer shows
// only its first row.
func TestAdministerMaskingRulesListsAChangeTooLongForTheMessageUnderTheChoice(t *testing.T) {
	mock := &maskingMock{}
	mock.setStored()
	var rules []*v1pb.MaskingRulePolicy_MaskingRule
	for _, environment := range []string{"a", "b", "c", "d"} {
		rules = append(rules, algMaskingRule("r-"+environment, "", `resource.environment_id == "`+environment+`"`, fullMaskAlg("")))
	}
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})
	res := callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false, rules...))))
	require.False(t, res.IsError, resultText(t, res))
	asked := user.lastParams(t)
	require.Equal(t, strings.Join([]string{
		`Change the masking rules, as alice@example.com?`,
		`Add 4 rules, listed under Action.`,
		maskingRulesApply,
	}, "\n"), asked.Message)
	require.Equal(t, strings.Join([]string{
		`Add rule 1, Full mask: env "a", every column`,
		`Add rule 2, Full mask: env "b", every column`,
		`Add rule 3, Full mask: env "c", every column`,
		`Add rule 4, Full mask: env "d", every column`,
		`The masking rules, in the order masking tries them:`,
		`1. untitled (new), Full mask`,
		`2. untitled (new), Full mask`,
		`3. untitled (new), Full mask`,
		`4. untitled (new), Full mask`,
	}, "\n"), choiceDescription(t, asked), "the changes above state each new rule's condition, so the list does not repeat it")
	require.Len(t, mock.calls(), 1, "one form makes the whole change in one write")
}

// A form taller than the terminal loses its top in Claude Code's default
// renderer, the question first, so a change that needs more rows than the
// description's budget is still made in steps.
func TestAdministerMaskingRulesRefusesAChangeTooLongForTheDescription(t *testing.T) {
	mock := &maskingMock{}
	mock.setStored()
	var rules []*v1pb.MaskingRulePolicy_MaskingRule
	for i := range descriptionLines + 1 {
		rules = append(rules, algMaskingRule(fmt.Sprintf("r-%d", i), "", fmt.Sprintf(`resource.environment_id == "e%d"`, i), fullMaskAlg("")))
	}
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})
	res := callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false, rules...))))
	refusal := resultToolError(t, res)
	require.Equal(t, "CHANGE_TOO_LONG", refusal.Code)
	require.Equal(t, "this change needs 11 lines, more than the 10 one confirmation form has room for under its choice, so the masking rules were not changed", refusal.Message)
	require.Contains(t, refusal.Suggestion, "make the change in smaller steps, a few rules at a time")
	require.Contains(t, refusal.Suggestion, "a smaller step changes fewer rules, never a condition")
	require.Contains(t, refusal.Suggestion, "add a rule under a new UUID before removing the one it replaces")
	require.Contains(t, refusal.Suggestion, "read the rules again with call_api OrgPolicyService/GetPolicy")
	require.Contains(t, refusal.Suggestion, "https://bb.example.com/global-masking")
	require.Zero(t, user.asked.Load())
	require.Empty(t, mock.calls())

	res = callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false, rules[:descriptionLines]...))))
	require.False(t, res.IsError, resultText(t, res))
	require.Equal(t, "Add 10 rules, listed under Action.", strings.Split(user.lastParams(t).Message, "\n")[1])
}

// An edit to a rule's condition removes one rule and adds another. Both go in
// one form and one write, so the edited rule keeps its id and the columns are
// never left to neither rule.
func TestAdministerMaskingRulesReplacesARuleInOneForm(t *testing.T) {
	mock := &maskingMock{}
	prod := maskingRule("r1", "Prod", `resource.environment_id == "prod"`, "bb.default")
	mock.setStored(prod)
	condition := `resource.environment_id == "prod" && (resource.column_name == "birth_date" || resource.column_name == "gender" || resource.column_name == "amount")`
	require.Len(t, wrapMessageLine("Add rule 1 \"Personal data in prod\", Full mask: "+scopeText(condition)), 3, "the added rule takes three lines")
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})

	res := callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false, algMaskingRule("r1", "Personal data in prod", condition, fullMaskAlg(""))))))
	require.False(t, res.IsError, resultText(t, res))
	asked := user.lastParams(t)
	require.Equal(t, strings.Join([]string{
		`Change the masking rules, as alice@example.com?`,
		`Remove 1 rule and add 1, listed under Action.`,
		maskingRulesUnmask,
	}, "\n"), asked.Message)
	description := strings.Split(unwrapMessage(choiceDescription(t, asked)), "\n")
	require.Equal(t, []string{
		`Remove, Full mask: env "prod", every column`,
		"Add rule 1 \"Personal data in prod\", Full mask: `" + condition + "`",
		`The masking rules, in the order masking tries them:`,
		`1. "Personal data in prod" (new), Full mask`,
	}, description, "the removal leads, and each change reads as a message line would")
	require.LessOrEqual(t, len(strings.Split(choiceDescription(t, asked), "\n")), descriptionLines)
	require.EqualValues(t, 1, user.asked.Load())
	require.Len(t, mock.calls(), 1)
}

// The condition takes three of the four lines, which leaves the removal no line
// for the unmask effect.
func TestAdministerMaskingRulesRemovesALongRuleItAdded(t *testing.T) {
	mock := &maskingMock{}
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})
	rule := algMaskingRule("r1", "Salary amounts", `resource.database_name == "hr_test" && resource.table_name == "salary" && (resource.column_name == "amount" || resource.column_name == "bonus")`, fullMaskAlg(""))

	res := callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(true, rule))))
	require.False(t, res.IsError, resultText(t, res))
	mock.setStored(rule)
	res = callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false))))
	require.False(t, res.IsError, resultText(t, res))
	require.EqualValues(t, 2, user.asked.Load())
	require.Len(t, mock.calls(), 2)
	require.Contains(t, user.lastParams(t).Message, "can unmask data, for you too")
}

func TestAdministerMaskingRulesPutsTheUnmaskEffectInTheQuestionWhenItsLineDoesNotFit(t *testing.T) {
	fullMask := &v1pb.Algorithm{Mask: &v1pb.Algorithm_FullMask_{FullMask: &v1pb.Algorithm_FullMask{Substitution: "*"}}}
	mock := &maskingMock{types: []*v1pb.SemanticTypeSetting_SemanticType{semanticType("secret", "Secret", fullMask)}}
	ssn := maskingRule("r2", "SSN", `resource.column_name == "ssn"`, "bb.default")
	email := maskingRule("r3", "Email", `resource.column_name == "email"`, "bb.default-partial")
	mock.setStored(maskingRule("r1", "Pay", `resource.database_name == "hr_test" && (resource.column_name == "amount" || resource.column_name == "bonus")`, "secret"), ssn, email)
	user := &asker{answer: &mcp.ElicitResult{Action: "decline"}}
	_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})

	res := callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false, proto.CloneOf(ssn), proto.CloneOf(email)))))
	require.Contains(t, resultText(t, res), "Not changed: the user declined")
	require.Equal(t, strings.Join([]string{
		"Change the masking rules (can unmask data, for you too), as alice@example.com?",
		"Remove, \"Secret\" (Full mask): `resource.database_name == \"hr_test\" &&",
		"> (resource.column_name == \"amount\" || resource.column_name ==",
		"> \"bonus\")`",
	}, "\n"), user.lastParams(t).Message)
	require.Equal(t, "The masking rules, in the order masking tries them:\n"+
		"1. \"SSN\" (kept), Full mask: any db, any table, column \"ssn\"\n"+
		"2. \"Email\" (kept), Partial mask: any db, any table, column \"email\"\n"+maskingRulesApply,
		choiceDescription(t, user.lastParams(t)))
	require.LessOrEqual(t, lineColumns(maskingRulesQuestionWithEffect), messageLineWidth, "the effect comes before the account, which a narrow terminal cuts")
}

// A long removal fits the message with the unmask effect in the question. With
// an added rule beside it, the change goes under the choice in one form.
func TestAdministerMaskingRulesReplacesALongRuleInOneForm(t *testing.T) {
	mock := &maskingMock{}
	long := maskingRule("r1", "Salary amounts", `resource.database_name == "hr_test" && resource.table_name == "salary" && (resource.column_name == "amount" || resource.column_name == "bonus")`, "bb.default")
	short := algMaskingRule("r2", "Amounts", `resource.column_name == "amount"`, fullMaskAlg(""))
	mock.setStored(long)
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})

	res := callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false, short))))
	require.False(t, res.IsError, resultText(t, res))
	asked := user.lastParams(t)
	require.Equal(t, strings.Join([]string{
		`Change the masking rules, as alice@example.com?`,
		`Remove 1 rule and add 1, listed under Action.`,
		maskingRulesUnmask,
	}, "\n"), asked.Message)
	require.True(t, strings.HasPrefix(choiceDescription(t, asked), "Remove, Full mask: `resource.database_name == \"hr_test\" &&"), choiceDescription(t, asked))
	require.EqualValues(t, 1, user.asked.Load())
	require.Len(t, mock.calls(), 1)
}

// Each rule a change removes, adds or changes gets one change line, which is
// what lets the count line read the removals off the marks.
func TestAdministerMaskingRulesGivesEachChangedRuleOneLine(t *testing.T) {
	types, err := semanticTypesFromSetting(nil)
	require.NoError(t, err)
	rule := func(id, title, column string, alg *v1pb.Algorithm) *v1pb.MaskingRulePolicy_MaskingRule {
		return algMaskingRule(id, title, `resource.column_name == "`+column+`"`, alg)
	}
	stored := []*v1pb.MaskingRulePolicy_MaskingRule{
		rule("a", "A", "a", fullMaskAlg("")),
		rule("b", "B", "b", fullMaskAlg("")),
		rule("c", "C", "c", fullMaskAlg("")),
		rule("d", "D", "d", fullMaskAlg("")),
	}
	// b changes mask, is renamed and moved at once; a and d are removed; c is kept.
	requested := []*v1pb.MaskingRulePolicy_MaskingRule{
		rule("c", "C", "c", fullMaskAlg("")),
		rule("b", "B2", "b", sha256Alg()),
		rule("e", "E", "e", fullMaskAlg("")),
	}
	diff, err := diffMaskingRules(stored, requested, types, "")
	require.NoError(t, err)
	require.Equal(t, []string{"kept", "changed", "new"}, diff.marks)
	require.Len(t, diff.changes, 4, "two removals, and one line for each new or changed rule: %v", diff.changes)
	require.Equal(t, "Remove 2 rules, add 1 and change 1, listed under Action.", countLine(len(diff.changes), diff.marks, 0))
}

// BYT-10598: a removal states the unmask effect and adding a full-mask rule
// does not, so a rule one form could add fit no form that removed it. Whatever
// a form adds, a form removes, and what the message states whole when it is
// added, the message states whole when it is removed. The same holds when the
// rule trades places with a shorter one, which is then the moved rule.
//
// A move's own line says what the rule passed, so it is longer than the add's,
// by less than a row. When the rule it trades places with is longer still,
// this rule moves: within that row of a limit its move goes under the choice,
// or gets no form.
//
// A rule with no title has the shortest line that adds it, so its removal has
// the least room to spare.
func TestAdministerMaskingRulesRemovesOrMovesEveryRuleOneFormAdds(t *testing.T) {
	types, err := semanticTypesFromSetting(nil)
	require.NoError(t, err)
	alice := withUserEmail(context.Background(), "alice@example.com")
	// form reports whether a form states the change, and whether its message
	// states it whole, with the rows of its first change line.
	form := func(stored, requested []*v1pb.MaskingRulePolicy_MaskingRule) (asked, whole bool, rows int) {
		diff, err := diffMaskingRules(stored, requested, types, "")
		require.NoError(t, err)
		require.Len(t, diff.changes, 1)
		form, err := maskingRulesForm(alice, diff, "")
		return err == nil, err == nil && !strings.Contains(form.message, "listed under Action"), len(wrapLine(diff.changes[0].text, descriptionLineWidth))
	}
	short := algMaskingRule("r-short", "Short", `resource.column_name == "ssn"`, sha256Alg())
	conditions := []func(name string) string{
		func(name string) string {
			return `resource.database_name == "hr_test" && resource.table_name == "salary" && resource.column_name == "` + name + `"`
		},
		func(name string) string {
			return `resource.environment_id == "prod" && (resource.column_name == "amount" || resource.column_name == "` + name + `")`
		},
	}
	for _, sweep := range []struct {
		condition func(name string) string
		title     string
	}{{conditions[0], "Long"}, {conditions[1], "Long"}, {conditions[0], ""}, {conditions[1], ""}} {
		condition := sweep.condition
		added, addedWhole, noForm, listed := 0, 0, 0, 0
		for n := 1; n <= 800; n++ {
			for _, alg := range []*v1pb.Algorithm{fullMaskAlg(""), sha256Alg()} {
				rule := algMaskingRule("r1", sweep.title, condition(strings.Repeat("c", n)), alg)
				asked, whole, addRows := form(nil, []*v1pb.MaskingRulePolicy_MaskingRule{rule})
				if !asked {
					continue
				}
				added++
				removed, removedWhole, _ := form([]*v1pb.MaskingRulePolicy_MaskingRule{rule}, nil)
				swapped, swappedWhole, _ := form([]*v1pb.MaskingRulePolicy_MaskingRule{rule, short}, []*v1pb.MaskingRulePolicy_MaskingRule{short, rule})
				require.True(t, removed && swapped, "%q", rule.GetCondition().GetExpression())
				if whole {
					addedWhole++
					require.True(t, removedWhole && swappedWhole, "%q", rule.GetCondition().GetExpression())
				}
				// The other rule's move takes more rows, so this rule is the
				// one that moved.
				longer := algMaskingRule("r0", "Longer", condition(strings.Repeat("c", n+2*descriptionLineWidth)), alg)
				moved, movedWhole, moveRows := form([]*v1pb.MaskingRulePolicy_MaskingRule{rule, longer}, []*v1pb.MaskingRulePolicy_MaskingRule{longer, rule})
				require.LessOrEqual(t, moveRows, addRows+1, "%q", rule.GetCondition().GetExpression())
				require.Equal(t, moveRows <= descriptionLines, moved, "%q", rule.GetCondition().GetExpression())
				if !moved {
					noForm++
				}
				if whole && !movedWhole {
					listed++
				}
			}
		}
		require.Greater(t, addedWhole, 0, "the sweep must reach a rule the message states whole")
		require.Greater(t, added, addedWhole, "and one it lists under the choice")
		require.Less(t, added, 1600, "and one no form states")
		// Each name is one character longer, and each of the two types has
		// its own limit.
		require.Greater(t, noForm, 0)
		require.Less(t, noForm, 2*descriptionLineWidth, "the names within one row of the longest a form adds")
		require.Greater(t, listed, 0)
		require.Less(t, listed, 2*messageLineWidth, "the names within one row of the longest the message states whole")
	}
}

// One rule too long for the message goes under the choice like a list of
// rules: the form says what it does, and the description starts with it.
func TestAdministerMaskingRulesListsARemovalTooLongForTheMessage(t *testing.T) {
	mock := &maskingMock{}
	condition := `resource.environment_id == "prod" && resource.database_name == "hr_prod" && (resource.column_name == "amount" || resource.column_name == "bonus" || resource.column_name == "commission" || resource.column_name == "allowance")`
	mock.setStored(maskingRule("r1", "Pay", condition, "bb.default"))
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})

	res := callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false))))
	require.False(t, res.IsError, resultText(t, res))
	asked := user.lastParams(t)
	require.Equal(t, strings.Join([]string{
		`Change the masking rules, as alice@example.com?`,
		`Remove 1 rule, listed under Action.`,
		maskingRulesUnmask,
	}, "\n"), asked.Message)
	require.Equal(t, "Remove, Full mask: `"+condition+"`\nNo masking rule is left, so each column keeps its own mask.",
		unwrapMessage(choiceDescription(t, asked)))
	require.Len(t, mock.calls(), 1)
}

func TestAdministerMaskingRulesSendsARemovalNoFormFitsToTheConsole(t *testing.T) {
	mock := &maskingMock{}
	var columns []string
	for i := range 30 {
		columns = append(columns, fmt.Sprintf(`resource.column_name == "column_%02d"`, i))
	}
	mock.setStored(maskingRule("r1", "Pay", `resource.environment_id == "prod" && (`+strings.Join(columns, " || ")+`)`, "bb.default"))
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})

	res := callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false))))
	require.True(t, res.IsError, resultText(t, res))
	require.Contains(t, resultText(t, res), "needs more lines than the 10 one confirmation form has room for under its choice")
	require.Contains(t, resultText(t, res), "make that change signed in to the Bytebase console")
	require.Contains(t, resultText(t, res), "do not shorten the rule's condition to make it fit")
	require.Zero(t, user.asked.Load())
	require.Empty(t, mock.calls())
}

// The rule list grows with the workspace's rules. It is cut to the rows the
// description has, from the top, since the first matching rule decides.
func TestAdministerMaskingRulesCutsALongRuleListToTheDescription(t *testing.T) {
	mock := &maskingMock{}
	var stored []*v1pb.MaskingRulePolicy_MaskingRule
	for i := range 30 {
		stored = append(stored, maskingRule(fmt.Sprintf("r-%d", i), fmt.Sprintf("Rule %d", i+1), fmt.Sprintf(`resource.column_name == "column_%02d"`, i), "bb.default"))
	}
	mock.setStored(stored...)
	user := &asker{answer: &mcp.ElicitResult{Action: "decline"}}
	_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})

	requested := append(slices.Clone(stored), algMaskingRule("r-new", "SSN", `resource.column_name == "ssn"`, fullMaskAlg("")))
	callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false, requested...))))
	asked := user.lastParams(t)
	require.Equal(t, strings.Join([]string{
		`Change the masking rules, as alice@example.com?`,
		`Add rule 31 "SSN", Full mask: any db, any table, column "ssn"`,
		maskingRulesApply,
	}, "\n"), asked.Message)
	rows := strings.Split(choiceDescription(t, asked), "\n")
	require.Len(t, rows, descriptionLines)
	require.Equal(t, `The masking rules, in the order masking tries them:`, rows[0])
	require.Equal(t, `1. "Rule 1" (kept), Full mask: any db, any table, column "column_00"`, rows[1])
	require.Equal(t, `8. "Rule 8" (kept), Full mask: any db, any table, column "column_07"`, rows[8])
	require.Equal(t, `... and 23 more rules, tried after these.`, rows[9])
}

// A description shows a few rules of the list, so a form for one added rule
// must not parse the condition of every rule the workspace keeps: only of
// those that could read as the scope of a rule it states, and here none can.
func TestMaskingFormParsesNoRuleItCannotShow(t *testing.T) {
	types, err := semanticTypesFromSetting(nil)
	require.NoError(t, err)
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
	// The first form builds the CEL environment every form shares.
	build()
	// The form takes 1.2 MB, most of it the diff's. A row for each rule of
	// the list, with its condition parsed, takes 4.8 MB more.
	require.Less(t, allocated(build), uint64(3<<20))
}

// askedMaskingChange sends requested to a workspace that stores stored, and
// returns the form the user was asked or the result when none was.
func askedMaskingChange(t *testing.T, stored, requested []*v1pb.MaskingRulePolicy_MaskingRule) (message, description, refusal string) {
	t.Helper()
	mock := &maskingMock{}
	mock.setStored(stored...)
	user := &asker{answer: &mcp.ElicitResult{Action: "decline"}}
	_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})
	res := callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false, requested...))))
	if user.asked.Load() == 0 {
		return "", "", resultText(t, res)
	}
	asked := user.lastParams(t)
	return asked.Message, choiceDescription(t, asked), ""
}

// columnsCondition matches n columns of one table, in about 33 characters
// each.
func columnsCondition(table, prefix string, n int) string {
	var terms []string
	for i := range n {
		terms = append(terms, fmt.Sprintf(`resource.column_name == "%s%02d"`, prefix, i))
	}
	return `resource.table_name == "` + table + `" && (` + strings.Join(terms, " || ") + ")"
}

// The masking form states the move that takes fewer rows too: a swap that a
// form makes, a form swaps back, also when one of the two rules is too long for
// any form.
func TestAdministerMaskingRulesSwapsBackWhatItSwaps(t *testing.T) {
	swap := func(stored, requested []*v1pb.MaskingRulePolicy_MaskingRule) (message, refusal string) {
		message, _, refusal = askedMaskingChange(t, stored, requested)
		return message, refusal
	}
	columns := func(n int) string { return columnsCondition("orders", "c", n) }
	short := maskingRule("r-short", "Short", `resource.column_name == "ssn"`, "bb.default")
	for n := 2; n <= 30; n += 2 {
		many := maskingRule("r-many", "Many columns", columns(n), "bb.default")
		message, refusal := swap([]*v1pb.MaskingRulePolicy_MaskingRule{short, many}, []*v1pb.MaskingRulePolicy_MaskingRule{many, short})
		require.Empty(t, refusal, "%d columns", n)
		require.Contains(t, unwrapMessage(message), `Move to rule 2, Full mask, now behind 1 rule with the same mask: any db, any table, column "ssn"`)
		_, refusal = swap([]*v1pb.MaskingRulePolicy_MaskingRule{many, short}, []*v1pb.MaskingRulePolicy_MaskingRule{short, many})
		require.Empty(t, refusal, "%d columns, swapped back", n)
	}

	// The move that takes fewer rows is the one stated, whichever way the
	// two rules trade places, also where both moves fit a form.
	for _, n := range []int{2, 30} {
		many := maskingRule("r-many", "Many columns", columns(n), "bb.default")
		message, _ := swap([]*v1pb.MaskingRulePolicy_MaskingRule{many, short}, []*v1pb.MaskingRulePolicy_MaskingRule{short, many})
		require.Contains(t, unwrapMessage(message), `Move to rule 1, Full mask, now ahead of 1 rule with the same mask: any db, any table, column "ssn"`, "%d columns", n)
	}
	// Two moves that take the same rows: the earlier rule of the request
	// stays in place, so the rule that ends second is the moved one.
	email := maskingRule("r-email", "Email", `resource.column_name == "email"`, "bb.default")
	message, _ := swap([]*v1pb.MaskingRulePolicy_MaskingRule{email, short}, []*v1pb.MaskingRulePolicy_MaskingRule{short, email})
	require.Contains(t, unwrapMessage(message), `Move to rule 2, Full mask, now behind 1 rule with the same mask: any db, any table, column "email"`)
	long := maskingRule("r-many", "Many columns", columns(30), "bb.default")
	// Two rules that are each too long for any form cannot trade places in
	// one, by either description or in steps.
	other := maskingRule("r-other", "Other columns", columnsCondition("orders", "d", 30), "bb.default")
	_, refusal := swap([]*v1pb.MaskingRulePolicy_MaskingRule{long, other}, []*v1pb.MaskingRulePolicy_MaskingRule{other, long})
	require.Contains(t, refusal, "CHANGE_TOO_LONG")
	require.Contains(t, refusal, "Move to rule 2, ")
	require.NotContains(t, refusal, "Move to rule 1, ")
	require.Contains(t, refusal, "make that change signed in to the Bytebase console")
	require.NotContains(t, refusal, "smaller steps")
}

// Two swaps in one request, each of a long rule and a short one: the two short
// rules are the moved ones. Each line takes two rows with what the move
// passed, so the two are listed under the choice. A reorder with no room in
// one form is sent to smaller steps, and each step gets a form.
func TestAdministerMaskingRulesDescribesAReorderByTheMovesThatFit(t *testing.T) {
	wideA := maskingRule("r-a", "Many columns A", columnsCondition("orders", "a", 24), "bb.default")
	ssn := maskingRule("r-b", "SSN", `resource.column_name == "ssn"`, "bb.default")
	email := maskingRule("r-c", "Email", `resource.column_name == "email"`, "bb.default-partial")
	wideD := maskingRule("r-d", "Many columns D", columnsCondition("orders", "d", 24), "bb.default-partial")
	stored := []*v1pb.MaskingRulePolicy_MaskingRule{wideA, ssn, email, wideD}
	swapped := []*v1pb.MaskingRulePolicy_MaskingRule{ssn, wideA, wideD, email}
	for _, request := range [][2][]*v1pb.MaskingRulePolicy_MaskingRule{{stored, swapped}, {swapped, stored}} {
		message, description, refusal := askedMaskingChange(t, request[0], request[1])
		require.Empty(t, refusal)
		require.Contains(t, message, "Change 2 rules, listed under Action.")
		rows := strings.Split(unwrapMessage(description), "\n")
		require.Regexp(t, `^Move to rule [12], Full mask, now (behind|ahead of) 1 rule with the same mask: any db, any table, column "ssn"$`, rows[0])
		require.Regexp(t, `^Move to rule [34], Partial mask, now (behind|ahead of) 1 rule with the same mask: any db, any table, column "email"$`, rows[1])
	}

	// Swaps of a rule whose move takes three rows and a rule whose move takes
	// two: the moves of three rows have no room, and five of two rows take the
	// ten rows a form has.
	swaps := func(n, columns int) (pairs, traded []*v1pb.MaskingRulePolicy_MaskingRule) {
		for i := range n {
			wide := maskingRule(fmt.Sprintf("r-wide-%d", i), "", columnsCondition(fmt.Sprintf("t%d", i), "c", columns), "bb.default")
			narrow := maskingRule(fmt.Sprintf("r-narrow-%d", i), "", fmt.Sprintf(`resource.column_name == "s%d"`, i), "bb.default")
			pairs, traded = append(pairs, wide, narrow), append(traded, narrow, wide)
		}
		return pairs, traded
	}
	narrowMove := func(pair int) string {
		return fmt.Sprintf(`Move to rule %d, Full mask, now ahead of 1 rule with the same mask: any db, any table, column "s%d"`, 2*pair+1, pair)
	}
	pairs, traded := swaps(5, 3)
	message, description, refusal := askedMaskingChange(t, pairs, traded)
	require.Empty(t, refusal)
	require.Contains(t, message, "Change 5 rules, listed under Action.")
	require.Equal(t, descriptionLines, strings.Count(description, "\n")+1)
	require.True(t, strings.HasSuffix(unwrapMessage(description), narrowMove(4)), description)

	// Six swaps of a wide rule and a narrow one have no room in one form, and
	// each has room alone.
	pairs, traded = swaps(6, 24)
	_, _, refusal = askedMaskingChange(t, pairs, traded)
	require.Contains(t, refusal, "this change needs 12 lines, more than the 10 one confirmation form has room for")
	require.Contains(t, refusal, "make the change in smaller steps, a few rules at a time")
	from := pairs
	for pair := range 6 {
		step := slices.Clone(from)
		step[2*pair], step[2*pair+1] = traded[2*pair], traded[2*pair+1]
		message, _, refusal := askedMaskingChange(t, from, step)
		require.Empty(t, refusal, "pair %d alone", pair)
		require.Contains(t, unwrapMessage(message), narrowMove(pair))
		from = step
	}
}

// A rule whose move fills the rows a form has for its changes is the moved
// one. With one row more its move fits no form, so it stays in place and the
// two rules it traded order with move instead.
func TestMaskingReorderLeavesInPlaceARuleWhoseMoveFitsNoForm(t *testing.T) {
	alice := withUserEmail(context.Background(), "alice@example.com")
	types, err := semanticTypesFromSetting(nil)
	require.NoError(t, err)
	ssn := maskingRule("r-ssn", "SSN", `resource.column_name == "ssn"`, "bb.default")
	email := maskingRule("r-email", "Email", `resource.column_name == "email"`, "bb.default-partial")
	diffOf := func(pad int) *maskingRulesDiff {
		wide := maskingRule("r-wide", "", columnsCondition("orders", "m", 16)+` || resource.column_name == "`+strings.Repeat("m", pad)+`"`, "bb.default")
		diff, err := diffMaskingRules([]*v1pb.MaskingRulePolicy_MaskingRule{wide, ssn, email}, []*v1pb.MaskingRulePolicy_MaskingRule{ssn, email, wide}, types, "")
		require.NoError(t, err)
		return diff
	}
	pad := 0
	for diffOf(pad+1).moves == 1 {
		pad++
		require.Less(t, pad, 400)
	}
	fits := diffOf(pad)
	require.Len(t, fits.changes, 1)
	require.True(t, strings.HasPrefix(fits.changes[0].text, "Move to rule 3, Full mask, now behind 2 rules, 1 of them with no full mask: `resource.table_name == \"orders\" && ("), fits.changes[0].text)
	require.Len(t, wrapLine(fits.changes[0].text, descriptionLineWidth), descriptionLines, "the last move that fits takes every row a form has")
	form, err := maskingRulesForm(alice, fits, "")
	require.NoError(t, err)
	require.Contains(t, form.message, "Change 1 rule, listed under Action.")
	require.Equal(t, descriptionLines, strings.Count(form.description, "\n")+1)

	stays := diffOf(pad + 1)
	require.Equal(t, []formChange{
		{text: `Move to rule 1, Full mask, now ahead of 1 rule with the same mask: any db, any table, column "ssn"`, effect: true},
		{text: `Move to rule 2, Partial mask, now ahead of rule 3 (Full mask): any db, any table, column "email"`, effect: true},
	}, stays.changes)
	form, err = maskingRulesForm(alice, stays, "")
	require.NoError(t, err)
	require.Contains(t, form.message, "Change 2 rules, listed under Action.")
	require.True(t, strings.HasPrefix(unwrapMessage(form.description), stays.changes[0].text+"\n"+stays.changes[1].text+"\n"), form.description)
}

// wantMaskingMoveLine derives the change line of requested[moved] as a moved
// rule that changes in no other way, from the two lists alone: a rule gives
// its mask, and a weak rule's mask is not a full mask.
func wantMaskingMoveLine(types map[string]*storepb.SemanticTypeSetting_SemanticType, stored, requested []*v1pb.MaskingRulePolicy_MaskingRule, moved int) string {
	diff := &maskingRulesDiff{types: types}
	var conditions []string
	for _, rule := range stored {
		conditions = append(conditions, rule.GetCondition().GetExpression())
	}
	var rules []passedRule
	for i, rule := range requested {
		name := fmt.Sprintf("rule %d", i+1)
		if title := rule.GetCondition().GetTitle(); title != "" {
			name = fmt.Sprintf("%q", title)
		}
		rules = append(rules, passedRule{condition: rule.GetCondition().GetExpression(), gives: ruleMaskKey(rule),
			weak: !diff.masksEveryValue(rule), label: fmt.Sprintf("%s (%s)", name, diff.rulePhrase(rule))})
	}
	passed, _, _ := wantPassedOf(conditions, rules, moved, "with the same mask", "with no full mask", "with other masks")
	return fmt.Sprintf("Move to rule %d, %s, now %s: %s", moved+1, diff.rulePhrase(requested[moved]), passed, scopeText(requested[moved].GetCondition().GetExpression()))
}

// Of every description of a masking reorder, a form states one whose moves
// cost the least: the fewest lines too long for any form, then the fewest
// moves, then the fewest rows. Each description's lines are derived here from
// the rules' places. The request gets a form when the stated lines have room,
// is sent to smaller steps when each of them has room alone, and to the
// console otherwise.
func TestMaskingReorderIsStatedByItsCheapestMoves(t *testing.T) {
	alice := withUserEmail(context.Background(), "alice@example.com")
	types, err := semanticTypesFromSetting(nil)
	require.NoError(t, err)
	random := rand.New(rand.NewPCG(22234, 13))
	semanticTypes := []string{"bb.default", "bb.default-partial", ""}
	var forms, toSteps, toConsole, moreMoves, fewerRows int
	for range 500 {
		n := 2 + random.IntN(5)
		var stored []*v1pb.MaskingRulePolicy_MaskingRule
		for i := range n {
			// Conditions of every length, so that a column more or less
			// decides a row.
			columns := []int{1, 1, 2, 4, 8, 16, 20, 24}[random.IntN(8)]
			condition := columnsCondition(fmt.Sprintf("t%d", i), "c", columns) + strings.Repeat(" ", random.IntN(40))
			stored = append(stored, maskingRule(fmt.Sprintf("r%d", i), []string{"", "Pay"}[random.IntN(2)], condition, semanticTypes[random.IntN(len(semanticTypes))]))
		}
		was := reorderedPlaces(random, n)
		var requested []*v1pb.MaskingRulePolicy_MaskingRule
		for _, place := range was {
			requested = append(requested, proto.CloneOf(stored[place]))
		}
		diff, err := diffMaskingRules(stored, requested, types, "LINK")
		require.NoError(t, err)
		if diff.moves == 0 {
			continue
		}
		lines, rows := make([]string, n), make([]int, n)
		for i := range requested {
			lines[i] = wantMaskingMoveLine(types, stored, requested, i)
			rows[i] = len(wrapLine(lines[i], descriptionLineWidth))
		}
		var least, fewest *moveTotal
		everyDescription(was, func(inOrder []bool) {
			total := &moveTotal{}
			for i, in := range inOrder {
				if !in {
					total.add(rows[i], descriptionLines)
				}
			}
			if least == nil || total.less(*least) {
				least = total
			}
			if fewest == nil || total.moves < fewest.moves || total.moves == fewest.moves && total.rows > fewest.rows {
				fewest = total
			}
		})
		var stated moveTotal
		var want []string
		for i, mark := range diff.marks {
			if mark == "changed" {
				stated.add(rows[i], descriptionLines)
				want = append(want, lines[i])
			}
		}
		var got []string
		for _, change := range diff.changes {
			got = append(got, change.text)
		}
		require.Equal(t, want, got)
		require.Equal(t, *least, stated, "stored %v\nrequested %v", stored, requested)
		require.Equal(t, stated.moves, diff.moves)

		_, err = maskingRulesForm(alice, diff, "LINK")
		switch {
		case stated.tooLong > 0:
			require.False(t, advisesSteps(t, err), "stored %v\nrequested %v", stored, requested)
			toConsole++
		case stated.rows > descriptionLines:
			require.True(t, advisesSteps(t, err), "stored %v\nrequested %v", stored, requested)
			toSteps++
		default:
			require.NoError(t, err, "stored %v\nrequested %v", stored, requested)
			forms++
		}
		if stated.moves > fewest.moves {
			moreMoves++
		}
		if stated.moves == fewest.moves && stated.rows < fewest.rows {
			fewerRows++
		}
	}
	require.Greater(t, forms, 100)
	require.Greater(t, toSteps, 20)
	require.Greater(t, toConsole, 50)
	require.Greater(t, moreMoves, 15, "reorders stated by more moves than the fewest, since a rule too long for a form stays in place")
	require.Greater(t, fewerRows, 50, "reorders whose fewest moves can take more rows than the ones stated")
}

// On a form that lists its changes under the choice, a user who cannot read
// them there can ask for the change in steps, which the message states whole.
func TestAdministerMaskingRulesOffersStepsWhenAListedChangeIsChangedInChat(t *testing.T) {
	mock := &maskingMock{}
	mock.setStored()
	var rules []*v1pb.MaskingRulePolicy_MaskingRule
	for _, environment := range []string{"a", "b", "c", "d"} {
		rules = append(rules, algMaskingRule("r-"+environment, "", `resource.environment_id == "`+environment+`"`, fullMaskAlg("")))
	}
	user := &asker{answer: confirmAnswer(confirmChoiceChange)}
	_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})

	const changed = "Not changed: the user wants to change this request. Ask them what to change, then call administer_workspace with the revised rules."
	listed := resultText(t, callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false, rules...)))))
	require.True(t, strings.HasPrefix(listed, changed+" The form listed the rule changes under its choice"), listed)
	require.Contains(t, listed, "make the change in smaller steps, a rule or two at a time, and keep each rule's condition unchanged")
	require.Contains(t, listed, "read the rules again with call_api OrgPolicyService/GetPolicy")

	whole := resultText(t, callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false, rules[:2]...)))))
	require.Equal(t, changed, whole)

	// A rule the message states alone only with the unmask effect in its
	// question counts as one a step can state.
	folded := maskingRule("r-folded", "Pay", `resource.database_name == "hr_test" && resource.table_name == "salary" && (resource.column_name == "amount" || resource.column_name == "bonus")`, "bb.default")
	mock.setStored(folded)
	byFold := resultText(t, callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false, rules[:2]...)))))
	require.True(t, strings.HasPrefix(byFold, changed+" The form listed the rule changes under its choice"), byFold)
	mock.setStored()

	// Steps cannot put a rule in the message that fits no message alone.
	long := algMaskingRule("r-long", "", `resource.environment_id == "prod" && resource.database_name == "hr_prod" && (resource.column_name == "amount" || resource.column_name == "bonus" || resource.column_name == "commission" || resource.column_name == "allowance")`, fullMaskAlg(""))
	alone := resultText(t, callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false, long)))))
	require.Equal(t, changed, alone)
	both := resultText(t, callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false, long, rules[0])))))
	require.Equal(t, changed, both)

	// A form that lists a move offers no steps, though each of its lines fits
	// a message alone: a step is a request of its own, and its rules decide
	// which of two rules that trade places it calls moved.
	var pairs, swapped []*v1pb.MaskingRulePolicy_MaskingRule
	for i := range 4 {
		var columns []string
		for c := range 10 {
			columns = append(columns, fmt.Sprintf(`resource.column_name == "c%02d"`, c))
		}
		wide := maskingRule(fmt.Sprintf("r-wide-%d", i), "", fmt.Sprintf(`resource.table_name == "t%d" && (`, i)+strings.Join(columns, " || ")+")", "bb.default")
		narrow := maskingRule(fmt.Sprintf("r-narrow-%d", i), "", fmt.Sprintf(`resource.column_name == "s%d"`, i), "bb.default")
		pairs, swapped = append(pairs, wide, narrow), append(swapped, narrow, wide)
	}
	mock.setStored(pairs...)
	withMoves := resultText(t, callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false, swapped...)))))
	require.Equal(t, changed, withMoves)
	asked := user.lastParams(t)
	require.Contains(t, asked.Message, "Change 4 rules, listed under Action.")
	require.Contains(t, unwrapMessage(choiceDescription(t, asked)), `Move to rule 1, Full mask, now ahead of 1 rule with the same mask: any db, any table, column "s0"`)
	require.Empty(t, mock.calls())
}

func TestAdministerMaskingRulesAsksNothingWhenNothingChanges(t *testing.T) {
	mock := &maskingMock{}
	prod := maskingRule("r1", "Prod", `resource.environment_id == "prod"`, "bb.default")
	mock.setStored(prod)
	user := &asker{answer: confirmAnswer(confirmChoiceApply)}
	_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})
	res := callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false, proto.CloneOf(prod)))))
	require.False(t, res.IsError, resultText(t, res))
	require.Contains(t, resultText(t, res), "Nothing to change")
	require.Zero(t, user.asked.Load())
	require.Empty(t, mock.calls())
}

// The agent may leave the update mask out, or write its one path as the API
// names it or in the JSON form, under either name of the field.
func TestAdministerMaskingRulesSetsTheUpdateMask(t *testing.T) {
	for _, key := range []string{"updateMask", "update_mask"} {
		for _, mask := range []any{"masking_rule_policy", "maskingRulePolicy", nil} {
			body := maskingBody(t, maskingRequest(true, algMaskingRule("r1", "", `resource.environment_id == "prod"`, fullMaskAlg(""))))
			delete(body, "updateMask")
			if mask != nil {
				body[key] = mask
			}
			change, err := parseMaskingRulesChange(body, "ws-test", "")
			require.NoError(t, err, "%s: %v", key, mask)
			require.Equal(t, []string{"masking_rule_policy"}, change.request.GetUpdateMask().GetPaths(), "%s: %v", key, mask)
		}
	}
}

// An agent may send the policy as GetPolicy returns it, with policy.enforce and
// policy.resource_type, which the write ignores.
func TestAdministerMaskingRulesTakesThePolicyAsGetPolicyReturnsIt(t *testing.T) {
	request := maskingRequest(true, algMaskingRule("r1", "", `resource.environment_id == "prod"`, fullMaskAlg("")))
	request.Policy.Enforce = true
	request.Policy.ResourceType = v1pb.PolicyResourceType_WORKSPACE
	_, err := parseMaskingRulesChange(maskingBody(t, request), "ws-test", "")
	require.NoError(t, err)
}

func TestStoreSemanticTypeKeepsEveryAlgorithmField(t *testing.T) {
	for name, algorithm := range map[string]*v1pb.Algorithm{
		"full":   {Mask: &v1pb.Algorithm_FullMask_{FullMask: &v1pb.Algorithm_FullMask{Substitution: "#"}}},
		"range":  {Mask: &v1pb.Algorithm_RangeMask_{RangeMask: &v1pb.Algorithm_RangeMask{Slices: []*v1pb.Algorithm_RangeMask_Slice{{Start: 1, End: 3, Substitution: "*"}}}}},
		"md5":    {Mask: &v1pb.Algorithm_Md5Mask{Md5Mask: &v1pb.Algorithm_MD5Mask{Salt: "s"}}},
		"outer":  {Mask: &v1pb.Algorithm_InnerOuterMask_{InnerOuterMask: &v1pb.Algorithm_InnerOuterMask{PrefixLen: 1, SuffixLen: 2, Type: v1pb.Algorithm_InnerOuterMask_OUTER, Substitution: "*"}}},
		"sha256": {Mask: &v1pb.Algorithm_Sha256Mask{Sha256Mask: &v1pb.Algorithm_SHA256Mask{}}},
	} {
		stored, err := storeSemanticType(semanticType("t", "T", algorithm))
		require.NoError(t, err, name)
		encodedAPI, err := protojson.Marshal(algorithm)
		require.NoError(t, err)
		encodedStore, err := protojson.Marshal(stored.GetAlgorithm())
		require.NoError(t, err)
		require.JSONEq(t, string(encodedAPI), string(encodedStore), name)
		require.NotNil(t, stored.GetAlgorithm().GetMask(), name)

		direct, err := storeAlgorithm(algorithm)
		require.NoError(t, err, name)
		encodedDirect, err := protojson.Marshal(direct)
		require.NoError(t, err)
		require.JSONEq(t, string(encodedAPI), string(encodedDirect), name)
		require.NotNil(t, direct.GetMask(), name)
	}
}

func TestAdministerMaskingRulesClassifiesEveryRequestField(t *testing.T) {
	requireEveryFieldClassified(t, (&v1pb.UpdatePolicyRequest{}).ProtoReflect().Descriptor(), "", maskingRequestFields, map[string]bool{
		"policy.inherit_from_parent":                true,
		maskingRulesPath + ".condition.description": true,
		maskingRulesPath + ".condition.location":    true,
	})
}

func TestAdministerMaskingRulesChangesNothingUnlessApplied(t *testing.T) {
	for name, tc := range map[string]struct {
		answer *mcp.ElicitResult
		want   string
	}{
		"declined":  {&mcp.ElicitResult{Action: "decline"}, "Not changed: the user declined, so the masking rules stay as they are"},
		"cancelled": {&mcp.ElicitResult{Action: "cancel"}, "Not changed: the user cancelled, so the masking rules stay as they are"},
		"changed in chat": {confirmAnswer(confirmChoiceChange),
			"Not changed: the user wants to change this request. Ask them what to change, then call administer_workspace with the revised rules."},
	} {
		t.Run(name, func(t *testing.T) {
			mock := &maskingMock{}
			mock.setStored()
			_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: (&asker{answer: tc.answer}).handle})
			res := callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false, algMaskingRule("r1", "", `resource.environment_id == "prod"`, fullMaskAlg(""))))))
			require.Contains(t, resultText(t, res), tc.want)
			require.Empty(t, mock.calls())
		})
	}
}

func TestAdministerMaskingRulesRefusesAClientThatCannotConfirm(t *testing.T) {
	mock := &maskingMock{}
	_, session := connectToMaskingServer(t, mock, nil)
	res := callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(true, algMaskingRule("r1", "", `resource.environment_id == "prod"`, fullMaskAlg(""))))))
	require.True(t, res.IsError)
	require.Contains(t, resultText(t, res), "CONFIRMATION_UNAVAILABLE")
	require.Contains(t, resultText(t, res), "https://bb.example.com/global-masking")
	require.Empty(t, mock.calls())
}
