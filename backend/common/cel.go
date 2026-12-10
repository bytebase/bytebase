//nolint:revive
package common

import (
	"slices"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/google/cel-go/cel"
	celtypes "github.com/google/cel-go/common/types"
	"github.com/google/cel-go/ext"
	lru "github.com/hashicorp/golang-lru/v2"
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
			return connect.NewError(connect.CodeInvalidArgument,
				errors.Errorf("fallback rules can only use resource.project_id in conditions: %v", issues.Err()))
		}
		return connect.NewError(connect.CodeInvalidArgument, errors.Errorf("invalid approval rule condition: %v", issues.Err()))
	}
	if source != storepb.WorkspaceApprovalSetting_Rule_SOURCE_UNSPECIFIED && source != storepb.WorkspaceApprovalSetting_Rule_CHANGE_DATABASE {
		for _, ref := range ast.NativeRep().ReferenceMap() {
			if ref.Name == CELAttributeIssueLabels {
				return connect.NewError(connect.CodeInvalidArgument, errors.New("issue.labels is only supported for database change approval rules"))
			}
		}
	}
	return nil
}

func compileConnectCEL(envFn func() (*cel.Env, error), expression string) (cel.Program, error) {
	e, err := envFn()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	ast, issues := e.Compile(expression)
	if issues != nil && issues.Err() != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, issues.Err())
	}
	prog, err := e.Program(ast)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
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
	return compileConnectCEL(MaskingRuleCELEnv, expression)
}

func ValidateMaskingExemptionCELExpr(expression *expr.Expr) (cel.Program, error) {
	if expression.GetExpression() == "" {
		return nil, nil
	}
	return compileConnectCEL(MaskingExemptionCELEnv, expression.Expression)
}

func ValidateProjectMemberCELExpr(expression *expr.Expr) (cel.Program, error) {
	if expression.GetExpression() == "" {
		return nil, nil
	}
	return compileConnectCEL(IAMConditionCELEnv, expression.Expression)
}

// CELPrograms memoizes the programs compile builds, by expression. A workspace
// has few distinct conditions and every check would otherwise compile each
// again; a cel.Program is safe for concurrent use.
type CELPrograms struct {
	compile func(expression string) (cel.Program, error)
	cache   *lru.Cache[string, celProgram]
}

type celProgram struct {
	program cel.Program
	err     error
}

func NewCELPrograms(compile func(expression string) (cel.Program, error)) *CELPrograms {
	cache, err := lru.New[string, celProgram](4096)
	if err != nil {
		panic(err)
	}
	return &CELPrograms{compile: compile, cache: cache}
}

func (p *CELPrograms) Get(expression string) (cel.Program, error) {
	if cached, ok := p.cache.Get(expression); ok {
		return cached.program, cached.err
	}
	program, err := p.compile(expression)
	p.cache.Add(expression, celProgram{program: program, err: err})
	return program, err
}

// bindingConditionPrograms evaluate partially, because only request.time is
// supplied.
var bindingConditionPrograms = NewCELPrograms(func(expression string) (cel.Program, error) {
	e, err := IAMConditionCELEnv()
	if err != nil {
		return nil, errors.Wrap(err, "failed to new cel env")
	}
	ast, iss := e.Compile(expression)
	if iss != nil && iss.Err() != nil {
		return nil, errors.Wrapf(iss.Err(), "failed to compile expr %q", expression)
	}
	prg, err := e.Program(ast, cel.EvalOptions(cel.OptPartialEval))
	return prg, errors.Wrap(err, "failed to construct program")
})

func EvalBindingCondition(expression string, requestTime time.Time) (bool, error) {
	if expression == "" {
		return true, nil
	}
	prg, err := bindingConditionPrograms.Get(expression)
	if err != nil {
		return false, err
	}
	e, err := IAMConditionCELEnv()
	if err != nil {
		return false, errors.Wrap(err, "failed to new cel env")
	}
	vars, err := e.PartialVars(map[string]any{CELAttributeRequestTime: requestTime})
	if err != nil {
		return false, errors.Wrap(err, "failed to get vars")
	}
	out, _, err := prg.Eval(vars)
	if err != nil {
		return false, errors.Wrap(err, "failed to eval cel expr")
	}
	// A residual expression means the request.time check did not evaluate to false.
	if !celtypes.IsBool(out) {
		return true, nil
	}
	res, ok := out.Equal(celtypes.True).Value().(bool)
	if !ok {
		return false, errors.New("failed to convert cel result to bool")
	}
	return res, nil
}
