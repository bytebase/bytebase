package iam

import (
	"time"

	"github.com/google/cel-go/cel"
	celast "github.com/google/cel-go/common/ast"
	"github.com/google/cel-go/common/operators"
	"github.com/google/cel-go/common/overloads"
	celtypes "github.com/google/cel-go/common/types"
	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/common"
)

// conditionScopesResources reports whether a binding condition constrains
// anything beyond expiry -- a database, schema, table, or environment scope.
// The generic permission check binds request.time and lets the rest ride, so
// callers that must not honor a data-slice grant use this to drop the binding
// instead.
//
// The check reads the type-checker's reference map rather than walking the
// syntax tree, so it sees through macros and comprehensions, and it asks
// whether any bound variable other than request.time is referenced rather
// than naming today's resource attributes -- a new attribute is treated as
// scoping from the day it is declared.
func conditionScopesResources(expression string) (bool, error) {
	if expression == "" {
		return false, nil
	}
	e, err := common.IAMConditionCELEnv()
	if err != nil {
		return false, errors.Wrapf(err, "failed to new cel env")
	}
	ast, issues := e.Compile(expression)
	if issues != nil && issues.Err() != nil {
		return false, errors.Wrapf(issues.Err(), "failed to compile expr %q", expression)
	}
	checked, err := cel.AstToCheckedExpr(ast)
	if err != nil {
		return false, errors.Wrapf(err, "failed to check expr %q", expression)
	}
	for _, reference := range checked.GetReferenceMap() {
		// Functions and their overloads are not attributes.
		if len(reference.GetOverloadId()) > 0 {
			continue
		}
		if reference.GetName() == common.CELAttributeRequestTime {
			continue
		}
		return true, nil
	}
	return false, nil
}

// ConditionEnd returns a time after which the condition is never true. It
// reports false when it cannot find one, which callers must treat as no end.
func ConditionEnd(expression string) (time.Time, bool, error) {
	env, err := common.IAMConditionCELEnv()
	if err != nil {
		return time.Time{}, false, errors.Wrap(err, "failed to create cel environment")
	}
	ast, iss := env.Parse(expression)
	if iss.Err() != nil {
		return time.Time{}, false, errors.Wrap(iss.Err(), "failed to parse expression")
	}
	end, ok := exprEnd(ast.NativeRep().Expr())
	return end, ok, nil
}

func exprEnd(e celast.Expr) (time.Time, bool) {
	if e.Kind() != celast.CallKind {
		return time.Time{}, false
	}
	args := e.AsCall().Args()
	switch e.AsCall().FunctionName() {
	case operators.LogicalAnd:
		var earliest time.Time
		found := false
		for _, arg := range args {
			if end, ok := exprEnd(arg); ok && (!found || end.Before(earliest)) {
				earliest, found = end, true
			}
		}
		return earliest, found
	case operators.LogicalOr:
		var latest time.Time
		for _, arg := range args {
			end, ok := exprEnd(arg)
			if !ok {
				return time.Time{}, false
			}
			if end.After(latest) {
				latest = end
			}
		}
		return latest, true
	case operators.Less, operators.LessEquals:
		return upperBound(args[0], args[1])
	case operators.Greater, operators.GreaterEquals:
		return upperBound(args[1], args[0])
	default:
		return time.Time{}, false
	}
}

// upperBound reads request.time on the lower side and timestamp("...") on the
// upper side of a comparison.
func upperBound(lower, upper celast.Expr) (time.Time, bool) {
	if lower.Kind() != celast.SelectKind || lower.AsSelect().Operand().Kind() != celast.IdentKind ||
		lower.AsSelect().Operand().AsIdent()+"."+lower.AsSelect().FieldName() != common.CELAttributeRequestTime {
		return time.Time{}, false
	}
	if upper.Kind() != celast.CallKind || upper.AsCall().IsMemberFunction() ||
		upper.AsCall().FunctionName() != overloads.TypeConvertTimestamp || len(upper.AsCall().Args()) != 1 {
		return time.Time{}, false
	}
	literal := upper.AsCall().Args()[0]
	if literal.Kind() != celast.LiteralKind {
		return time.Time{}, false
	}
	value, ok := literal.AsLiteral().Value().(string)
	if !ok {
		return time.Time{}, false
	}
	end, err := time.Parse(time.RFC3339, value)
	return end, err == nil
}

// mayHoldFrom reports whether condition can be true at now or later, given
// attributes. Any other attribute may have any value, so it can report true for a
// condition that never holds, and never the reverse.
func mayHoldFrom(now time.Time, condition string, attributes map[string]any) (bool, error) {
	if condition == "" {
		return true, nil
	}
	env, err := common.IAMConditionCELEnv()
	if err != nil {
		return false, errors.Wrap(err, "failed to create cel environment")
	}
	ast, issues := env.Compile(condition)
	if issues != nil && issues.Err() != nil {
		return false, errors.Wrapf(issues.Err(), "failed to compile expr %q", condition)
	}
	// The state tracks what the attributes settle, for the residual below.
	program, err := env.Program(ast, cel.EvalOptions(cel.OptPartialEval, cel.OptTrackState))
	if err != nil {
		return false, errors.Wrap(err, "failed to construct program")
	}
	vars, err := env.PartialVars(attributes)
	if err != nil {
		return false, errors.Wrap(err, "failed to get vars")
	}
	out, details, err := program.Eval(vars)
	if err != nil {
		return false, errors.Wrap(err, "failed to eval cel expr")
	}
	if celtypes.IsBool(out) {
		return out == celtypes.True, nil
	}
	end, ok := residualEnd(env, ast, details)
	return !ok || end.After(now), nil
}

// residualEnd is ConditionEnd for what an evaluation left open. It reports false
// also when that cannot be read.
func residualEnd(env *cel.Env, ast *cel.Ast, details *cel.EvalDetails) (time.Time, bool) {
	residual, err := env.ResidualAst(ast, details)
	if err != nil {
		return time.Time{}, false
	}
	rest, err := cel.AstToString(residual)
	if err != nil {
		return time.Time{}, false
	}
	end, ok, err := ConditionEnd(rest)
	return end, ok && err == nil
}
