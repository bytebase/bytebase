//nolint:revive
package common

import (
	"fmt"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/google/cel-go/cel"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

func TestPartialEval(t *testing.T) {
	t.Parallel()
	t0, err := time.Parse(time.RFC3339, "2024-02-01T00:00:00Z")
	require.NoError(t, err)
	const (
		simple  = `request.time < timestamp("2024-02-01T00:00:00Z")`
		withRes = simple + ` && (resource.database in ["instances/dbdbdb/databases/db_106","instances/dbdbdb/databases/db_108"])`
	)
	for _, tc := range []struct {
		name string
		expr string
		at   time.Time
		want bool
	}{
		{"simple at boundary", simple, t0, false},
		{"simple after", simple, t0.AddDate(0, 0, 1), false},
		{"simple before", simple, t0.AddDate(0, 0, -1), true},
		{"partial at boundary", withRes, t0, false},
		{"partial before", withRes, t0.AddDate(0, 0, -1), true},
	} {
		got, err := EvalBindingCondition(tc.expr, tc.at)
		require.NoError(t, err, tc.name)
		require.Equal(t, tc.want, got, tc.name)
	}
}

func TestPartialMaskingExemption(t *testing.T) {
	now := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	attributes := map[string]any{
		CELAttributeResourceInstanceID:   "prod",
		CELAttributeResourceDatabaseName: "hr",
		CELAttributeRequestTime:          now,
	}
	const hr = `resource.instance_id == "prod" && resource.database_name == "hr"`
	for _, tc := range []struct {
		expression string
		must, can  bool
	}{
		{"", true, true},
		{"true", true, true},
		{hr, true, true},
		{`resource.instance_id == "prod"`, true, true},
		{`resource.database_name in ["crm", "hr"]`, true, true},
		{hr + ` && request.time < timestamp("2027-01-01T00:00:00Z")`, true, true},
		{hr + ` || resource.table_name == "salary"`, true, true},
		{hr + ` && request.time < timestamp("2026-12-01T00:00:00Z")`, false, false},
		{`resource.instance_id == "prod" && resource.database_name == "crm"`, false, false},
		{hr + ` && resource.schema_name == "public"`, false, true},
		{hr + ` && resource.table_name == "salary"`, false, true},
		{hr + ` && !(resource.column_name == "ssn")`, false, true},
		{`resource.semantic_type == "bb.email"`, false, true},
		{`resource.classification_level <= 2`, false, true},
	} {
		condition, err := CompilePartialMaskingExemption(tc.expression)
		require.NoError(t, err, tc.expression)
		must, err := condition.MustHold(attributes)
		require.NoError(t, err, tc.expression)
		require.Equal(t, tc.must, must, "must hold: %s", tc.expression)
		can, err := condition.CanHold(attributes)
		require.NoError(t, err, tc.expression)
		require.Equal(t, tc.can, can, "can hold: %s", tc.expression)
	}
}

func TestApprovalFactorsAndSourceValidation(t *testing.T) {
	t.Parallel()
	require.Len(t, FallbackApprovalFactors, 2)

	for _, tc := range []struct {
		name    string
		expr    string
		source  storepb.WorkspaceApprovalSetting_Rule_Source
		wantErr bool
	}{
		{"fallback project_id", `resource.project_id == "proj-123"`, storepb.WorkspaceApprovalSetting_Rule_SOURCE_UNSPECIFIED, false},
		{"fallback true", `true`, storepb.WorkspaceApprovalSetting_Rule_SOURCE_UNSPECIFIED, false},
		{"fallback empty", ``, storepb.WorkspaceApprovalSetting_Rule_SOURCE_UNSPECIFIED, false},
		{"fallback rejects env", `resource.environment_id == "prod"`, storepb.WorkspaceApprovalSetting_Rule_SOURCE_UNSPECIFIED, true},
		{"fallback rejects stmt", `statement.affected_rows > 100`, storepb.WorkspaceApprovalSetting_Rule_SOURCE_UNSPECIFIED, true},
		{"fallback rejects labels", `"prod" in issue.labels`, storepb.WorkspaceApprovalSetting_Rule_SOURCE_UNSPECIFIED, true},
		{"fallback rejects strings ext", `resource.project_id.split("-")[0] == "proj"`, storepb.WorkspaceApprovalSetting_Rule_SOURCE_UNSPECIFIED, true},
		{"fallback rejects risk", `risk.level == "HIGH"`, storepb.WorkspaceApprovalSetting_Rule_SOURCE_UNSPECIFIED, true},
		{"change db allows risk & env", `risk.level in ["HIGH", "MODERATE"] && resource.environment_id == "prod"`, storepb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE, false},
		{"change db allows labels", `!("security" in issue.labels) && risk.level == "HIGH"`, storepb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE, false},
		{"request role rejects labels", `"prod" in issue.labels`, storepb.WorkspaceApprovalSetting_Rule_REQUEST_ROLE, true},
		{"request role allows label literal", `"issue.labels" == "issue.labels"`, storepb.WorkspaceApprovalSetting_Rule_REQUEST_ROLE, false},
		{"request role allows role & proj", `request.role == "roles/projectViewer" && resource.project_id == "project-a"`, storepb.WorkspaceApprovalSetting_Rule_REQUEST_ROLE, false},
		{"request role allows true", `true`, storepb.WorkspaceApprovalSetting_Rule_REQUEST_ROLE, false},
		{"request role allows empty", ``, storepb.WorkspaceApprovalSetting_Rule_REQUEST_ROLE, false},
	} {
		err := ValidateApprovalExprForSource(tc.expr, tc.source)
		require.Equal(t, tc.wantErr, err != nil, tc.name)
	}
}

func TestStringsExtensionAndConditionOperators(t *testing.T) {
	t.Parallel()
	for _, env := range []struct {
		name string
		fn   func() (*cel.Env, error)
	}{
		{"approval", approvalEnv},
		{"iam", IAMConditionCELEnv},
		{"maskingRule", MaskingRuleCELEnv},
		{"maskingExemption", MaskingExemptionCELEnv},
		{"databaseGroup", databaseGroupEnv},
	} {
		e, err := env.fn()
		require.NoError(t, err, env.name)
		for _, exprStr := range []string{
			`"a-b-c".split("-")[0] == "a"`,
			`["a", "b"].join("-") == "a-b"`,
			`"  x  ".trim() == "x"`,
		} {
			_, issues := e.Compile(exprStr)
			require.Nil(t, issues, "%s: %s", env.name, exprStr)
		}
	}

	for _, nonBool := range []string{`resource.column_name`, `"prod"`, `resource.classification_level`, `resource.table_name.split("_")`} {
		_, err := ValidateMaskingRuleCELExpr(nonBool)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), nonBool)
		_, err = ValidateMaskingExemptionCELExpr(&expr.Expr{Expression: nonBool})
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), nonBool)
	}
	for _, boolExpr := range []string{`true`, `resource.classification_level >= 3`, `resource.semantic_type in ["bb.email", "bb.phone"]`} {
		_, err := ValidateMaskingRuleCELExpr(boolExpr)
		require.NoError(t, err, boolExpr)
		_, err = ValidateMaskingExemptionCELExpr(&expr.Expr{Expression: boolExpr})
		require.NoError(t, err, boolExpr)
	}
	_, err := ValidateMaskingExemptionCELExpr(&expr.Expr{Expression: `request.time < timestamp("2025-04-30T11:10:39.000Z")`})
	require.NoError(t, err)

	prg, err := ValidateMaskingRuleCELExpr(`"3-1-2".split("-")[0] == "3"`)
	require.NoError(t, err)
	out, _, err := prg.Eval(map[string]any{})
	require.NoError(t, err)
	require.Equal(t, true, out.Value())

	scenarios := []struct {
		name     string
		attr     string
		validate func(string) (cel.Program, error)
	}{
		{"approval", CELAttributeResourceTableName, func(s string) (cel.Program, error) {
			if err := ValidateApprovalExprForSource(s, storepb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE); err != nil {
				return nil, err
			}
			return compileConnectCEL(approvalEnv, s, nil)
		}},
		{"iam", CELAttributeResourceTableName, func(s string) (cel.Program, error) { return ValidateProjectMemberCELExpr(&expr.Expr{Expression: s}) }},
		{"masking rule", CELAttributeResourceTableName, ValidateMaskingRuleCELExpr},
		{"masking exemption", CELAttributeResourceTableName, func(s string) (cel.Program, error) { return ValidateMaskingExemptionCELExpr(&expr.Expr{Expression: s}) }},
		{"database group", CELAttributeResourceDatabaseName, ValidateGroupCELExpr},
	}
	operators := []struct {
		name, tmpl string
		wantMatch  bool
	}{
		{"equals", `%s == "orders_archive"`, true},
		{"not equals", `%s != "orders_archive"`, false},
		{"in", `%s in ["orders_archive", "audit_log"]`, true},
		{"not in", `!(%s in ["orders_archive", "audit_log"])`, false},
		{"contains", `%s.contains("archive")`, true},
		{"not contains", `!%s.contains("archive")`, false},
		{"starts with", `%s.startsWith("orders_")`, true},
		{"ends with", `%s.endsWith("_archive")`, true},
		{"matches", `%s.matches("^orders_[a-z]+$")`, true},
	}
	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			t.Parallel()
			for _, op := range operators {
				prg, err := sc.validate(fmt.Sprintf(op.tmpl, sc.attr))
				require.NoError(t, err, op.name)
				for _, in := range []struct {
					val  string
					want bool
				}{{"orders_archive", op.wantMatch}, {"customers", !op.wantMatch}} {
					res, _, err := prg.Eval(map[string]any{sc.attr: in.val})
					require.NoError(t, err)
					require.Equal(t, in.want, res.Value(), "%s/%s", op.name, in.val)
				}
			}
		})
	}
}
