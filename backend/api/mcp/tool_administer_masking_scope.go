package mcp

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/google/cel-go/cel"
	celast "github.com/google/cel-go/common/ast"
	"github.com/google/cel-go/common/operators"
	"github.com/google/cel-go/common/types"

	"github.com/bytebase/bytebase/backend/common"
)

// maskingScopeAttributes are the string location attributes of a masking
// condition, in the order a scope phrase names them.
var maskingScopeAttributes = []string{"environment_id", "project_id", "instance_id", "database_name", "schema_name", "table_name", "column_name"}

// maskingScopeEnv is the CEL environment a masking condition is parsed in,
// built once: a form parses a condition for each rule it shows, and cel-go's
// parser keeps its state per call (parser.Parser.Parse), so every form shares
// one environment.
var maskingScopeEnv = sync.OnceValues(func() (*cel.Env, error) {
	return cel.NewEnv(common.MaskingRulePolicyCELAttributes...)
})

// classificationBound is one lower or upper bound on resource.classification_level.
type classificationBound struct {
	op    string
	value int64
}

// classificationScope is what one or two classification_level terms in an &&
// chain match.
type classificationScope struct {
	exact       []int64
	hasNotEqual bool
	notEqual    int64
	lower       *classificationBound
	upper       *classificationBound
}

func (c *classificationScope) add(op string, values []int64) bool {
	if c.exact != nil || c.hasNotEqual {
		return false
	}
	switch op {
	case operators.Equals:
		if c.lower != nil || c.upper != nil || len(values) != 1 {
			return false
		}
		c.exact = values
		return true
	case operators.In:
		if c.lower != nil || c.upper != nil || len(values) == 0 {
			return false
		}
		c.exact = values
		return true
	case operators.NotEquals:
		if c.lower != nil || c.upper != nil || len(values) != 1 {
			return false
		}
		c.hasNotEqual = true
		c.notEqual = values[0]
		return true
	case operators.Greater, operators.GreaterEquals:
		if c.lower != nil || len(values) != 1 {
			return false
		}
		sym := ">"
		if op == operators.GreaterEquals {
			sym = ">="
		}
		c.lower = &classificationBound{op: sym, value: values[0]}
		return true
	case operators.Less, operators.LessEquals:
		if c.upper != nil || len(values) != 1 {
			return false
		}
		sym := "<"
		if op == operators.LessEquals {
			sym = "<="
		}
		c.upper = &classificationBound{op: sym, value: values[0]}
		return true
	default:
		return false
	}
}

func (c *classificationScope) phrase() string {
	switch {
	case len(c.exact) == 1:
		return fmt.Sprintf("classification level %d", c.exact[0])
	case len(c.exact) > 1:
		parts := make([]string, len(c.exact))
		for i, v := range c.exact {
			parts[i] = strconv.FormatInt(v, 10)
		}
		return "classification level (" + strings.Join(parts, ", ") + ")"
	case c.hasNotEqual:
		return fmt.Sprintf("classification level != %d", c.notEqual)
	case c.lower != nil && c.upper != nil:
		return fmt.Sprintf("classification level %s %d and %s %d", c.lower.op, c.lower.value, c.upper.op, c.upper.value)
	case c.lower != nil:
		return fmt.Sprintf("classification level %s %d", c.lower.op, c.lower.value)
	case c.upper != nil:
		return fmt.Sprintf("classification level %s %d", c.upper.op, c.upper.value)
	default:
		return ""
	}
}

// maskingScope is what a masking condition matches when it is an && chain of
// resource attribute tests: location attributes, semantic_type (==, in, != ""),
// and classification_level comparisons.
type maskingScope struct {
	attrs           map[string][]string
	semanticTypeSet bool
	level           *classificationScope
}

// parseMaskingScope reads condition as an && chain of resource tests:
//   - location attributes (environment_id, project_id, instance_id, database_name,
//     schema_name, table_name, column_name) with == "v" or in ["v", ...]
//   - semantic_type with == "v", in ["v", ...], or != ""
//   - classification_level with ==, !=, <, <=, >, >=, in [...], or a lower and
//     upper bound pair (e.g. > 0 && <= 2)
//
// Every attribute is bound when masking evaluates a rule, so such a chain
// matches exactly the columns its terms name, in any term order. Any other
// condition reports false.
func parseMaskingScope(condition string) (*maskingScope, bool) {
	env, err := maskingScopeEnv()
	if err != nil {
		return nil, false
	}
	parsed, issues := env.Parse(condition)
	if issues != nil && issues.Err() != nil {
		return nil, false
	}
	scope := &maskingScope{attrs: map[string][]string{}}
	for _, term := range conjuncts(parsed.NativeRep().Expr()) {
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
	attribute, ok := resourceAttribute(e.AsCall().Args()[0])
	if !ok {
		return false
	}
	fn := e.AsCall().FunctionName()
	right := e.AsCall().Args()[1]
	switch {
	case slices.Contains(maskingScopeAttributes, attribute):
		if s.attrs[attribute] != nil {
			return false
		}
		values, ok := stringMatchValues(fn, right)
		if !ok {
			return false
		}
		s.attrs[attribute] = values
		return true
	case attribute == "semantic_type":
		if s.attrs[attribute] != nil || s.semanticTypeSet {
			return false
		}
		if fn == operators.NotEquals {
			value, ok := stringLiteral(right)
			if !ok || value != "" {
				return false
			}
			s.semanticTypeSet = true
			return true
		}
		values, ok := stringMatchValues(fn, right)
		if !ok {
			return false
		}
		s.attrs[attribute] = values
		return true
	case attribute == "classification_level":
		var values []int64
		if fn == operators.In {
			var ok bool
			values, ok = intLiterals(right)
			if !ok || len(values) == 0 {
				return false
			}
		} else {
			v, ok := intLiteral(right)
			if !ok {
				return false
			}
			values = []int64{v}
		}
		if s.level == nil {
			s.level = &classificationScope{}
		}
		return s.level.add(fn, values)
	default:
		return false
	}
}

func stringMatchValues(fn string, right celast.Expr) ([]string, bool) {
	switch fn {
	case operators.Equals:
		value, ok := stringLiteral(right)
		return []string{value}, ok
	case operators.In:
		values, ok := stringLiterals(right)
		return values, ok && len(values) > 0
	default:
		return nil, false
	}
}

func intLiteral(e celast.Expr) (int64, bool) {
	if e.Kind() == celast.CallKind && e.AsCall().FunctionName() == operators.Negate && len(e.AsCall().Args()) == 1 {
		v, ok := intLiteral(e.AsCall().Args()[0])
		if !ok || v == math.MinInt64 {
			return 0, false
		}
		return -v, true
	}
	if e.Kind() != celast.LiteralKind {
		return 0, false
	}
	value, ok := e.AsLiteral().(types.Int)
	return int64(value), ok
}

func intLiterals(e celast.Expr) ([]int64, bool) {
	if e.Kind() != celast.ListKind {
		return nil, false
	}
	var values []int64
	for _, element := range e.AsList().Elements() {
		value, ok := intLiteral(element)
		if !ok {
			return nil, false
		}
		values = append(values, value)
	}
	return values, true
}

// hasUnguardedClassificationUpperBound reports whether condition uses
// resource.classification_level < K or <= K (with K > 0) without a positive
// lower-bound guard (such as resource.classification_level > 0) in an enclosing
// conjunction, which would accidentally match unclassified columns (level 0).
func hasUnguardedClassificationUpperBound(condition string) bool {
	env, err := maskingScopeEnv()
	if err != nil {
		return false
	}
	parsed, issues := env.Parse(condition)
	if issues != nil && issues.Err() != nil {
		return false
	}
	return hasUnguardedUpperBound(parsed.NativeRep().Expr(), false)
}

func hasUnguardedUpperBound(e celast.Expr, guarded bool) bool {
	if e.Kind() != celast.CallKind {
		return false
	}
	call := e.AsCall()
	switch call.FunctionName() {
	case operators.LogicalAnd:
		terms := conjuncts(e)
		nextGuarded := guarded
		for _, term := range terms {
			if isPositiveClassificationGuard(term) {
				nextGuarded = true
			}
		}
		for _, term := range terms {
			if hasUnguardedUpperBound(term, nextGuarded) {
				return true
			}
		}
		return false
	case operators.LogicalNot:
		return false
	default:
		if isClassificationUpperBound(e) {
			return !guarded
		}
		for _, arg := range call.Args() {
			if hasUnguardedUpperBound(arg, guarded) {
				return true
			}
		}
		return false
	}
}

func isClassificationUpperBound(e celast.Expr) bool {
	op, value, ok := classificationComparison(e)
	return ok && (op == "<" || op == "<=") && value > 0
}

func isPositiveClassificationGuard(e celast.Expr) bool {
	if op, value, ok := classificationComparison(e); ok {
		switch op {
		case ">":
			return value >= 0
		case ">=", "==":
			return value >= 1
		case "!=":
			return value == 0
		default:
			return false
		}
	}
	if e.Kind() == celast.CallKind && e.AsCall().FunctionName() == operators.In && len(e.AsCall().Args()) == 2 {
		if attr, ok := resourceAttribute(e.AsCall().Args()[0]); ok && attr == "classification_level" {
			if values, ok := intLiterals(e.AsCall().Args()[1]); ok && len(values) > 0 {
				for _, v := range values {
					if v < 1 {
						return false
					}
				}
				return true
			}
		}
	}
	return false
}

// classificationComparison normalizes a comparison between
// resource.classification_level and an integer literal so the attribute is
// always on the left.
func classificationComparison(e celast.Expr) (op string, value int64, ok bool) {
	if e.Kind() != celast.CallKind || len(e.AsCall().Args()) != 2 {
		return "", 0, false
	}
	left, right := e.AsCall().Args()[0], e.AsCall().Args()[1]
	fn := e.AsCall().FunctionName()
	if attr, isAttr := resourceAttribute(left); isAttr && attr == "classification_level" {
		v, isInt := intLiteral(right)
		if !isInt {
			return "", 0, false
		}
		switch fn {
		case operators.Less:
			return "<", v, true
		case operators.LessEquals:
			return "<=", v, true
		case operators.Greater:
			return ">", v, true
		case operators.GreaterEquals:
			return ">=", v, true
		case operators.Equals:
			return "==", v, true
		case operators.NotEquals:
			return "!=", v, true
		default:
			return "", 0, false
		}
	}
	if attr, isAttr := resourceAttribute(right); isAttr && attr == "classification_level" {
		v, isInt := intLiteral(left)
		if !isInt {
			return "", 0, false
		}
		switch fn {
		case operators.Less:
			return ">", v, true
		case operators.LessEquals:
			return ">=", v, true
		case operators.Greater:
			return "<", v, true
		case operators.GreaterEquals:
			return "<=", v, true
		case operators.Equals:
			return "==", v, true
		case operators.NotEquals:
			return "!=", v, true
		default:
			return "", 0, false
		}
	}
	return "", 0, false
}

// phrase states the scope in the order environment, project, instance,
// database, objects, semantic type, and classification level. A level the
// condition does not name matches any value: "any db" says so when a lower
// object level is named, a table and its columns read as a quoted path, and a
// path with no schema matches the table in every schema, as the console's
// masking rules do.
func (s *maskingScope) phrase() string {
	var parts []string
	for _, level := range []struct{ attribute, label string }{
		{"environment_id", "env"}, {"project_id", "project"}, {"instance_id", "instance"},
	} {
		if values := s.attrs[level.attribute]; values != nil {
			parts = append(parts, level.label+" "+scopeValues(values))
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
	case table != nil:
		if hasColumnFilter {
			parts = append(parts, "table "+scopeValues(table))
		} else {
			parts = append(parts, "table "+scopeValues(table)+", every column")
		}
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

// scopeValues quotes one value alone and a list in parentheses, so no value can
// pose as a label or a separator of the phrase.
func scopeValues(values []string) string {
	if len(values) == 1 {
		return quoteAll(values)
	}
	return "(" + quoteAll(values) + ")"
}

// conditionText states a masking rule's condition: as its scope phrase, or as
// typed when it has none, or when another rule of the stored or the requested
// list reads as the same scope. Two conditions can spell one scope, and a line
// that removes or changes one of the two rules has to say which.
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

// scope is condition's scope, or nil when it has none.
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

// sharesScope reports whether another condition of the lists reads as scope.
// A condition that does holds each string literal of scope.attrs and each
// non-literal attribute (semantic_type, classification_level) the scope names,
// so it parses only the smallest candidate bucket (plus unruled when using
// string literals).
func (d *maskingRulesDiff) sharesScope(condition string, scope *maskingScope) bool {
	if d.literals == nil {
		d.indexLiterals()
	}
	var fewest []string
	picked := false
	needUnruled := false
	for _, values := range scope.attrs {
		for _, value := range values {
			if held := d.literals[value]; !picked || len(held) < len(fewest) {
				fewest, picked, needUnruled = held, true, true
			}
		}
	}
	if scope.semanticTypeSet {
		if held := d.byAttr["semantic_type"]; !picked || len(held) < len(fewest) {
			fewest, picked, needUnruled = held, true, false
		}
	}
	if scope.level != nil {
		if held := d.byAttr["classification_level"]; !picked || len(held) < len(fewest) {
			fewest, needUnruled = held, false
		}
	}
	phrase := scope.phrase()
	buckets := [][]string{fewest}
	if needUnruled {
		buckets = append(buckets, d.unruled)
	}
	for _, others := range buckets {
		for _, other := range others {
			if other == condition {
				continue
			}
			if otherScope := d.scope(other); otherScope != nil && otherScope.phrase() == phrase {
				return true
			}
		}
	}
	return false
}

// indexLiterals maps each text that stands between two quotes of one kind in
// a condition to the conditions it stands in, and indexes conditions that name
// semantic_type or classification_level. A string literal with no escape holds
// its value as written between two such quotes, unless it is triple-quoted:
// only such a literal can hold a quote of its own kind, or a carriage return,
// which the parser reads as a line feed (cel-go, parser/gen/CEL.g4, STRING;
// parser/unescape.go). An escape starts with a backslash. So a condition with
// a backslash or a triple quote goes to unruled, which literal searches also
// inspect.
func (d *maskingRulesDiff) indexLiterals() {
	d.literals = map[string][]string{}
	d.byAttr = map[string][]string{}
	for _, condition := range d.conditions {
		if strings.Contains(condition, "semantic_type") {
			d.byAttr["semantic_type"] = append(d.byAttr["semantic_type"], condition)
		}
		if strings.Contains(condition, "classification_level") {
			d.byAttr["classification_level"] = append(d.byAttr["classification_level"], condition)
		}
		if strings.Contains(condition, `\`) || strings.Contains(condition, `"""`) || strings.Contains(condition, `'''`) {
			d.unruled = append(d.unruled, condition)
			continue
		}
		for _, quote := range []string{`"`, `'`} {
			for _, text := range strings.Split(condition, quote) {
				d.literals[text] = append(d.literals[text], condition)
			}
		}
	}
}
