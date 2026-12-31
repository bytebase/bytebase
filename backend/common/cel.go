//nolint:revive
package common

import (
	"slices"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/google/cel-go/cel"
	celtypes "github.com/google/cel-go/common/types"
	"github.com/google/cel-go/ext"
	"github.com/pkg/errors"
	"google.golang.org/genproto/googleapis/type/expr"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

const celLimit = 1024 * 1024

var ApprovalFactors = []cel.EnvOption{
	cel.Variable(CELAttributeResourceEnvironmentID, cel.StringType),
	cel.Variable(CELAttributeResourceProjectID, cel.StringType),
	cel.Variable(CELAttributeResourceInstanceID, cel.StringType),
	cel.Variable(CELAttributeResourceDBEngine, cel.StringType),
	cel.Variable(CELAttributeResourceDatabaseName, cel.StringType),
	cel.Variable(CELAttributeResourceSchemaName, cel.StringType),
	cel.Variable(CELAttributeResourceTableName, cel.StringType),
	cel.Variable(CELAttributeStatementAffectedRows, cel.IntType),
	cel.Variable(CELAttributeStatementTableRows, cel.IntType),
	cel.Variable(CELAttributeStatementSQLType, cel.StringType),
	cel.Variable(CELAttributeStatementText, cel.StringType),
	cel.Variable(CELAttributeRequestExpirationDays, cel.IntType),
	cel.Variable(CELAttributeRequestRole, cel.StringType),
	cel.Variable(CELAttributeRequestUnmask, cel.BoolType),
	cel.Variable(CELAttributeRequestExport, cel.BoolType),
	cel.Variable(CELAttributeRiskLevel, cel.StringType),
	cel.Variable(CELAttributeIssueLabels, cel.ListType(cel.StringType)),
	ext.Strings(),
	cel.ParserExpressionSizeLimit(celLimit),
}

// FallbackApprovalFactors restricts SOURCE_UNSPECIFIED fallback rules to resource.project_id.
var FallbackApprovalFactors = []cel.EnvOption{
	cel.Variable(CELAttributeResourceProjectID, cel.StringType),
	cel.ParserExpressionSizeLimit(celLimit),
}

var IAMPolicyConditionCELAttributes = []cel.EnvOption{
	cel.Variable(CELAttributeResourceEnvironmentID, cel.StringType),
	cel.Variable(CELAttributeResourceDatabase, cel.StringType),
	cel.Variable(CELAttributeResourceSchemaName, cel.StringType),
	cel.Variable(CELAttributeResourceTableName, cel.StringType),
	cel.Variable(CELAttributeRequestTime, cel.TimestampType),
	ext.Strings(),
	cel.ParserExpressionSizeLimit(celLimit),
}

var maskingColumnCELAttributes = []cel.EnvOption{
	cel.Variable(CELAttributeResourceInstanceID, cel.StringType),
	cel.Variable(CELAttributeResourceDatabaseName, cel.StringType),
	cel.Variable(CELAttributeResourceSchemaName, cel.StringType),
	cel.Variable(CELAttributeResourceTableName, cel.StringType),
	cel.Variable(CELAttributeResourceColumnName, cel.StringType),
	cel.Variable(CELAttributeResourceSemanticType, cel.StringType),
	cel.Variable(CELAttributeResourceClassificationLevel, cel.IntType),
	ext.Strings(),
	cel.ParserExpressionSizeLimit(celLimit),
}

var MaskingRulePolicyCELAttributes = slices.Concat([]cel.EnvOption{
	cel.Variable(CELAttributeResourceEnvironmentID, cel.StringType),
	cel.Variable(CELAttributeResourceProjectID, cel.StringType),
}, maskingColumnCELAttributes)

var MaskingExemptionPolicyCELAttributes = slices.Concat(maskingColumnCELAttributes, []cel.EnvOption{
	cel.Variable(CELAttributeRequestTime, cel.TimestampType),
})

var databaseGroupCELAttributes = []cel.EnvOption{
	cel.Variable(CELAttributeResourceEnvironmentID, cel.StringType),
	cel.Variable(CELAttributeResourceInstanceID, cel.StringType),
	cel.Variable(CELAttributeResourceDatabaseName, cel.StringType),
	cel.Variable(CELAttributeResourceDatabaseLabels, cel.MapType(cel.StringType, cel.StringType)),
	ext.Strings(),
	cel.ParserExpressionSizeLimit(celLimit),
}

func cachedCELEnv(opts []cel.EnvOption) func() (*cel.Env, error) {
	return sync.OnceValues(func() (*cel.Env, error) { return cel.NewEnv(opts...) })
}

var (
	approvalEnv         = cachedCELEnv(ApprovalFactors)
	fallbackApprovalEnv = cachedCELEnv(FallbackApprovalFactors)
	// IAMConditionCELEnv, MaskingRuleCELEnv, and MaskingExemptionCELEnv return
	// cached CEL environments shared across validation, evaluation, and MCP.
	IAMConditionCELEnv     = cachedCELEnv(IAMPolicyConditionCELAttributes)
	MaskingRuleCELEnv      = cachedCELEnv(MaskingRulePolicyCELAttributes)
	MaskingExemptionCELEnv = cachedCELEnv(MaskingExemptionPolicyCELAttributes)
	databaseGroupEnv       = cachedCELEnv(databaseGroupCELAttributes)
)

// ValidateApprovalExprForSource validates source-specific approval expressions.
func ValidateApprovalExprForSource(expression string, source storepb.WorkspaceApprovalSetting_Rule_Source) error {
	if expression == "" || expression == "true" {
		return nil
	}
	envFn := approvalEnv
	if source == storepb.WorkspaceApprovalSetting_Rule_SOURCE_UNSPECIFIED {
		envFn = fallbackApprovalEnv
	}
	e, err := envFn()
	if err != nil {
		return errors.Wrap(err, "failed to create CEL env")
	}
	ast, issues := e.Compile(expression)
	if issues != nil && issues.Err() != nil {
		if source == storepb.WorkspaceApprovalSetting_Rule_SOURCE_UNSPECIFIED {
			return connect.Errorf(connect.CodeInvalidArgument,
				"fallback rules can only use resource.project_id in conditions: %v", issues.Err())
		}
		return connect.Errorf(connect.CodeInvalidArgument, "invalid approval rule condition: %v", issues.Err())
	}
	if source != storepb.WorkspaceApprovalSetting_Rule_SOURCE_UNSPECIFIED && source != storepb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE {
		for _, ref := range ast.NativeRep().ReferenceMap() {
			if ref.Name == CELAttributeIssueLabels {
				return connect.NewError(connect.CodeInvalidArgument, "issue.labels is only supported for database change approval rules")
			}
		}
	}
	return nil
}

// compileConnectCEL compiles expression in the env. A non-nil outputType
// rejects expressions whose checked result type is anything else.
func compileConnectCEL(envFn func() (*cel.Env, error), expression string, outputType *cel.Type) (cel.Program, error) {
	e, err := envFn()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err.Error()).WithCause(err)
	}
	ast, issues := e.Compile(expression)
	if issues != nil && issues.Err() != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, issues.Err().Error())
	}
	if outputType != nil && !ast.OutputType().IsExactType(outputType) {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "expression must evaluate to %s, got %s", outputType, ast.OutputType())
	}
	prog, err := e.Program(ast)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err.Error()).WithCause(err)
	}
	return prog, nil
}

func ValidateGroupCELExpr(expression string) (cel.Program, error) {
	e, err := databaseGroupEnv()
	if err != nil {
		return nil, err
	}
	ast, issues := e.Compile(expression)
	if issues != nil && issues.Err() != nil {
		return nil, issues.Err()
	}
	return e.Program(ast)
}

func ValidateMaskingRuleCELExpr(expression string) (cel.Program, error) {
	return compileConnectCEL(MaskingRuleCELEnv, expression, cel.BoolType)
}

func ValidateMaskingExemptionCELExpr(expression *expr.Expr) (cel.Program, error) {
	if expression.GetExpression() == "" {
		return nil, nil
	}
	return compileConnectCEL(MaskingExemptionCELEnv, expression.Expression, cel.BoolType)
}

func ValidateProjectMemberCELExpr(expression *expr.Expr) (cel.Program, error) {
	if expression.GetExpression() == "" {
		return nil, nil
	}
	return compileConnectCEL(IAMConditionCELEnv, expression.Expression, nil)
}

func EvalBindingCondition(expression string, requestTime time.Time) (bool, error) {
	return evalCondition(IAMConditionCELEnv, expression, map[string]any{CELAttributeRequestTime: requestTime})
}

// EvalMaskingExemptionCondition is EvalBindingCondition for a masking exemption.
func EvalMaskingExemptionCondition(expression string, requestTime time.Time) (bool, error) {
	return evalCondition(MaskingExemptionCELEnv, expression, map[string]any{CELAttributeRequestTime: requestTime})
}

// evalCondition reports whether expression can hold given attributes. An
// attribute left out may have any value.
func evalCondition(env func() (*cel.Env, error), expression string, attributes map[string]any) (bool, error) {
	condition, err := compilePartialCondition(env, expression)
	if err != nil {
		return false, err
	}
	return condition.CanHold(attributes)
}

// PartialCondition is a condition evaluated with some of its attributes.
type PartialCondition struct {
	// env is nil for an empty condition, which always holds.
	env     *cel.Env
	program cel.Program
}

// CompilePartialMaskingRule compiles the condition of a masking rule.
func CompilePartialMaskingRule(expression string) (*PartialCondition, error) {
	return compilePartialCondition(MaskingRuleCELEnv, expression)
}

// CompilePartialMaskingExemption compiles the condition of a masking exemption.
func CompilePartialMaskingExemption(expression string) (*PartialCondition, error) {
	return compilePartialCondition(MaskingExemptionCELEnv, expression)
}

func compilePartialCondition(env func() (*cel.Env, error), expression string) (*PartialCondition, error) {
	if expression == "" {
		return &PartialCondition{}, nil
	}
	e, err := env()
	if err != nil {
		return nil, errors.Wrap(err, "failed to new cel env")
	}
	ast, iss := e.Compile(expression)
	if iss != nil && iss.Err() != nil {
		return nil, errors.Wrapf(iss.Err(), "failed to compile expr %q", expression)
	}
	// Enable partial evaluation because only some attributes are supplied.
	program, err := e.Program(ast, cel.EvalOptions(cel.OptPartialEval))
	if err != nil {
		return nil, errors.Wrap(err, "failed to construct program")
	}
	return &PartialCondition{env: e, program: program}, nil
}

// CanHold reports whether the condition can hold given attributes. An
// attribute left out may have any value.
func (c *PartialCondition) CanHold(attributes map[string]any) (bool, error) {
	holds, known, err := c.eval(attributes)
	return holds || !known, err
}

// MustHold reports whether the condition holds given attributes, whatever the
// value of an attribute left out.
func (c *PartialCondition) MustHold(attributes map[string]any) (bool, error) {
	holds, known, err := c.eval(attributes)
	return holds && known, err
}

// eval reports whether the condition holds given attributes, where known says
// that they decide it. An error counts as known not to hold.
func (c *PartialCondition) eval(attributes map[string]any) (holds, known bool, err error) {
	if c.env == nil {
		return true, true, nil
	}
	vars, err := c.env.PartialVars(attributes)
	if err != nil {
		return false, true, errors.Wrap(err, "failed to get vars")
	}
	out, _, err := c.program.Eval(vars)
	if err != nil {
		return false, true, errors.Wrap(err, "failed to eval cel expr")
	}
	// A residual expression means that the attributes left out decide.
	if !celtypes.IsBool(out) {
		return false, false, nil
	}
	res, ok := out.Equal(celtypes.True).Value().(bool)
	if !ok {
		return false, true, errors.New("failed to convert cel result to bool")
	}
	return res, true, nil
}
