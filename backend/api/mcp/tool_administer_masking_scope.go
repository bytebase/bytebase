package mcp

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/google/cel-go/cel"
	celast "github.com/google/cel-go/common/ast"
	"github.com/google/cel-go/common/operators"
	"github.com/google/cel-go/common/types"

	"github.com/bytebase/bytebase/backend/common"
)

var (
	maskingScopeAttributes = []string{"environment_id", "project_id", "instance_id", "database_name", "schema_name", "table_name", "column_name"}
	comparisonOps          = map[string]string{
		operators.Less: "<", operators.LessEquals: "<=",
		operators.Greater: ">", operators.GreaterEquals: ">=",
		operators.Equals: "==", operators.NotEquals: "!=",
	}
	flippedComparisonOps = map[string]string{
		operators.Less: ">", operators.LessEquals: ">=",
		operators.Greater: "<", operators.GreaterEquals: "<=",
		operators.Equals: "==", operators.NotEquals: "!=",
	}
)

type classificationScope struct{ single, lower, upper string }

func (c *classificationScope) add(op string, values []int64) bool {
	if c.single != "" {
		return false
	}
	switch op {
	case operators.Equals, operators.In, operators.NotEquals:
		if c.lower != "" || c.upper != "" || (op == operators.In && len(values) == 0) || (op != operators.In && len(values) != 1) {
			return false
		}
		if op == operators.NotEquals {
			c.single = fmt.Sprintf("!= %d", values[0])
		} else if len(values) == 1 {
			c.single = strconv.FormatInt(values[0], 10)
		} else {
			parts := make([]string, len(values))
			for i, v := range values {
				parts[i] = strconv.FormatInt(v, 10)
			}
			c.single = "(" + strings.Join(parts, ", ") + ")"
		}
	case operators.Greater, operators.GreaterEquals:
		if c.lower != "" || len(values) != 1 {
			return false
		}
		c.lower = fmt.Sprintf("%s %d", comparisonOps[op], values[0])
	case operators.Less, operators.LessEquals:
		if c.upper != "" || len(values) != 1 {
			return false
		}
		c.upper = fmt.Sprintf("%s %d", comparisonOps[op], values[0])
	default:
		return false
	}
	return true
}

func (c *classificationScope) phrase() string {
	if c.single != "" {
		return "classification level " + c.single
	}
	if c.lower != "" && c.upper != "" {
		return "classification level " + c.lower + " and " + c.upper
	}
	return "classification level " + cmp.Or(c.lower, c.upper)
}

type maskingScope struct {
	attrs           map[string][]string
	semanticTypeSet bool
	level           *classificationScope
}

// parseMaskingScope parses an && chain of supported resource attribute tests
// into a structured maskingScope, returning false for any other CEL shape.
func parseMaskingScope(condition string) (*maskingScope, bool) {
	parsed, ok := parseCEL(common.MaskingRuleCELEnv, condition)
	if !ok {
		return nil, false
	}
	scope := &maskingScope{attrs: map[string][]string{}}
	for _, term := range conjuncts(parsed.Expr()) {
		if !scope.addTerm(term) {
			return nil, false
		}
	}
	return scope, true
}

func (s *maskingScope) addTerm(e celast.Expr) bool {
	if e.Kind() != celast.CallKind || len(e.AsCall().Args()) != 2 {
		return false
	}
	attr, ok := resourceAttribute(e.AsCall().Args()[0])
	if !ok {
		return false
	}
	fn, right := e.AsCall().FunctionName(), e.AsCall().Args()[1]
	switch {
	case attr == "semantic_type" && fn == operators.NotEquals:
		if s.attrs[attr] != nil || s.semanticTypeSet {
			return false
		}
		v, ok := stringLiteral(right)
		s.semanticTypeSet = ok && v == ""
		return s.semanticTypeSet
	case attr == "semantic_type" || slices.Contains(maskingScopeAttributes, attr):
		if s.attrs[attr] != nil || (attr == "semantic_type" && s.semanticTypeSet) {
			return false
		}
		values, ok := stringMatchValues(fn, right)
		if !ok {
			return false
		}
		s.attrs[attr] = values
		return true
	case attr == "classification_level":
		var values []int64
		if fn == operators.In {
			if values, ok = intLiterals(right); !ok || len(values) == 0 {
				return false
			}
		} else if v, ok := intLiteral(right); ok {
			values = []int64{v}
		} else {
			return false
		}
		if s.level == nil {
			s.level = &classificationScope{}
		}
		return s.level.add(fn, values)
	default:
		return false
	}
}

// hasUnguardedClassificationUpperBound reports whether condition compares
// resource.classification_level with < K or <= K (K > 0) without a positive
// lower bound in an enclosing conjunction, which would match level 0.
func hasUnguardedClassificationUpperBound(condition string) bool {
	parsed, ok := parseCEL(common.MaskingRuleCELEnv, condition)
	return ok && hasUnguardedUpperBound(parsed.Expr(), false)
}

func hasUnguardedUpperBound(e celast.Expr, guarded bool) bool {
	if e.Kind() != celast.CallKind {
		return false
	}
	call := e.AsCall()
	switch call.FunctionName() {
	case operators.LogicalAnd:
		terms := conjuncts(e)
		next := guarded || slices.ContainsFunc(terms, isPositiveClassificationGuard)
		return slices.ContainsFunc(terms, func(t celast.Expr) bool { return hasUnguardedUpperBound(t, next) })
	case operators.LogicalNot:
		return false
	default:
		if op, v, ok := classificationComparison(e); ok && (op == "<" || op == "<=") && v > 0 {
			return !guarded
		}
		return slices.ContainsFunc(call.Args(), func(arg celast.Expr) bool { return hasUnguardedUpperBound(arg, guarded) })
	}
}

func isPositiveClassificationGuard(e celast.Expr) bool {
	if op, v, ok := classificationComparison(e); ok {
		return (op == ">" && v >= 0) || ((op == ">=" || op == "==") && v >= 1) || (op == "!=" && v == 0)
	}
	if e.Kind() == celast.CallKind && e.AsCall().FunctionName() == operators.In && len(e.AsCall().Args()) == 2 {
		if attr, ok := resourceAttribute(e.AsCall().Args()[0]); ok && attr == "classification_level" {
			values, ok := intLiterals(e.AsCall().Args()[1])
			return ok && len(values) > 0 && !slices.ContainsFunc(values, func(v int64) bool { return v < 1 })
		}
	}
	return false
}

func classificationComparison(e celast.Expr) (string, int64, bool) {
	if e.Kind() != celast.CallKind || len(e.AsCall().Args()) != 2 {
		return "", 0, false
	}
	left, right, fn := e.AsCall().Args()[0], e.AsCall().Args()[1], e.AsCall().FunctionName()
	if attr, ok := resourceAttribute(left); ok && attr == "classification_level" {
		if v, ok := intLiteral(right); ok {
			sym, valid := comparisonOps[fn]
			return sym, v, valid
		}
	}
	if attr, ok := resourceAttribute(right); ok && attr == "classification_level" {
		if v, ok := intLiteral(left); ok {
			sym, valid := flippedComparisonOps[fn]
			return sym, v, valid
		}
	}
	return "", 0, false
}

func (s *maskingScope) phrase() string {
	var parts []string
	for _, level := range [][2]string{{"environment_id", "env"}, {"project_id", "project"}, {"instance_id", "instance"}} {
		if values := s.attrs[level[0]]; values != nil {
			parts = append(parts, level[1]+" "+scopeValues(values))
		}
	}
	schema, table, columns := s.attrs["schema_name"], s.attrs["table_name"], s.attrs["column_name"]
	if db := s.attrs["database_name"]; db != nil {
		parts = append(parts, "db "+scopeValues(db))
	} else if schema != nil || table != nil || columns != nil {
		parts = append(parts, "any db")
	}
	if schema != nil && (table == nil || columns == nil) {
		parts = append(parts, "schema "+scopeValues(schema))
	}
	hasColumnFilter := s.attrs["semantic_type"] != nil || s.semanticTypeSet || s.level != nil
	switch {
	case table != nil && columns != nil:
		path := []string{scopeValues(table), scopeValues(columns)}
		if schema != nil {
			path = append([]string{scopeValues(schema)}, path...)
		}
		parts = append(parts, strings.Join(path, "."))
	case table != nil && hasColumnFilter:
		parts = append(parts, "table "+scopeValues(table))
	case table != nil:
		parts = append(parts, "table "+scopeValues(table)+", every column")
	case len(columns) == 1:
		parts = append(parts, "any table, column "+scopeValues(columns))
	case columns != nil:
		parts = append(parts, "any table, columns "+scopeValues(columns))
	case !hasColumnFilter:
		parts = append(parts, "every column")
	default:
	}
	if s.semanticTypeSet {
		parts = append(parts, "semantic type is set")
	} else if st := s.attrs["semantic_type"]; len(st) == 1 {
		parts = append(parts, "semantic type "+scopeValues(st))
	} else if len(st) > 1 {
		parts = append(parts, "semantic types "+scopeValues(st))
	}
	if s.level != nil {
		parts = append(parts, s.level.phrase())
	}
	return strings.Join(parts, ", ")
}

func scopeValues(values []string) string {
	if len(values) == 1 {
		return quoteAll(values)
	}
	return "(" + quoteAll(values) + ")"
}

// conditionText returns condition's scope phrase unless no phrase exists or
// another rule in the diff shares the same scope phrase, falling back to raw CEL.
func (d *maskingRulesDiff) conditionText(condition string) string {
	if text, ok := d.texts[condition]; ok {
		return text
	}
	text := conditionText(condition)
	if scope := d.scope(condition); scope != nil && !d.sharesScope(condition, scope) {
		text = scope.phrase()
	}
	if d.texts == nil {
		d.texts = map[string]string{}
	}
	d.texts[condition] = text
	return text
}

func (d *maskingRulesDiff) scope(condition string) *maskingScope {
	if scope, ok := d.scopes[condition]; ok {
		return scope
	}
	scope, _ := parseMaskingScope(condition)
	if d.scopes == nil {
		d.scopes = map[string]*maskingScope{}
	}
	d.scopes[condition] = scope
	return scope
}

func (d *maskingRulesDiff) sharesScope(condition string, scope *maskingScope) bool {
	phrase := scope.phrase()
	for _, other := range d.conditions {
		if other != condition && mayShareScope(other, scope) {
			if otherScope := d.scope(other); otherScope != nil && otherScope.phrase() == phrase {
				return true
			}
		}
	}
	return false
}

// mayShareScope pre-filters unrelated rules with zero allocations on plain literals
// while letting escaped, raw, and triple-quoted CEL strings pass through to parsing.
func mayShareScope(other string, scope *maskingScope) bool {
	if (scope.semanticTypeSet && !strings.Contains(other, "semantic_type")) ||
		(scope.level != nil && !strings.Contains(other, "classification_level")) {
		return false
	}
	plain := !strings.ContainsAny(other, "\\\r") && !strings.Contains(other, "'''") && !strings.Contains(other, `"""`)
	for attr, values := range scope.attrs {
		if !strings.Contains(other, attr) {
			return false
		}
		if !plain {
			continue
		}
		for _, v := range values {
			if !strings.Contains(other, v) || (!strings.Contains(other, `"`+v+`"`) && !strings.Contains(other, `'`+v+`'`)) {
				return false
			}
		}
	}
	return true
}

func parseCEL(envFn func() (*cel.Env, error), condition string) (*celast.AST, bool) {
	env, err := envFn()
	if err != nil {
		return nil, false
	}
	parsed, issues := env.Parse(condition)
	if issues != nil && issues.Err() != nil {
		return nil, false
	}
	return parsed.NativeRep(), true
}

func conjuncts(e celast.Expr) []celast.Expr {
	if e.Kind() != celast.CallKind || e.AsCall().FunctionName() != operators.LogicalAnd {
		return []celast.Expr{e}
	}
	var terms []celast.Expr
	for _, arg := range e.AsCall().Args() {
		terms = append(terms, conjuncts(arg)...)
	}
	return terms
}

func selectIdent(e celast.Expr, root string) (string, bool) {
	if e.Kind() != celast.SelectKind {
		return "", false
	}
	if op := e.AsSelect().Operand(); op.Kind() != celast.IdentKind || op.AsIdent() != root {
		return "", false
	}
	return e.AsSelect().FieldName(), true
}

func resourceAttribute(e celast.Expr) (string, bool) { return selectIdent(e, "resource") }

func stringLiteral(e celast.Expr) (string, bool) {
	if e.Kind() != celast.LiteralKind {
		return "", false
	}
	v, ok := e.AsLiteral().(types.String)
	return string(v), ok
}

func intLiteral(e celast.Expr) (int64, bool) {
	if e.Kind() == celast.CallKind && e.AsCall().FunctionName() == operators.Negate && len(e.AsCall().Args()) == 1 {
		v, ok := intLiteral(e.AsCall().Args()[0])
		return -v, ok && v != math.MinInt64
	}
	if e.Kind() != celast.LiteralKind {
		return 0, false
	}
	v, ok := e.AsLiteral().(types.Int)
	return int64(v), ok
}

func listLiterals[T any](e celast.Expr, elem func(celast.Expr) (T, bool)) ([]T, bool) {
	if e.Kind() != celast.ListKind {
		return nil, false
	}
	elems := e.AsList().Elements()
	values := make([]T, 0, len(elems))
	for _, el := range elems {
		v, ok := elem(el)
		if !ok {
			return nil, false
		}
		values = append(values, v)
	}
	return values, true
}

func intLiterals(e celast.Expr) ([]int64, bool) { return listLiterals(e, intLiteral) }

func stringMatchValues(fn string, right celast.Expr) ([]string, bool) {
	switch fn {
	case operators.Equals:
		v, ok := stringLiteral(right)
		return []string{v}, ok
	case operators.In:
		values, ok := listLiterals(right, stringLiteral)
		return values, ok && len(values) > 0
	default:
		return nil, false
	}
}
