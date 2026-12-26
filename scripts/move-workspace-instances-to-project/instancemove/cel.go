package instancemove

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/cel-go/cel"
	celast "github.com/google/cel-go/common/ast"
	"github.com/google/cel-go/common/operators"
)

// probeDatabases stand in for databases the instance does not have yet, so a
// condition that reaches the instance is caught even when the instance is
// empty. They share no character, so no text in a condition can match both
// by their own names.
var probeDatabases = []string{"0", "a"}

// serverExpressionSizeLimit is celLimit in backend/common/cel.go, in code
// points. The server cannot parse a longer condition.
const serverExpressionSizeLimit = 1 << 20

// conditionPlan is what the move does with one IAM condition.
type conditionPlan struct {
	// rewritten is the condition after the move; equal to the input when
	// nothing in it changes.
	rewritten string
	// named lists the moved instances the condition names: those it is
	// rewritten for, and those in stale.
	named []string
	// stale lists the moved instances the rewritten condition still names in
	// a string the move did not write.
	stale []string
	// unmatched lists the moved instances for which the move cannot show
	// that the rewritten condition treats their databases as the original
	// does.
	unmatched []string
	// scopesResource reports whether the condition narrows access by a
	// database, schema, or table attribute (ignoring request.time expiry and
	// the SQL Editor DDL/DML toggle resource.environment_id).
	scopesResource bool
}

// conditionAnalyzer plans IAM conditions for one set of moved instances.
type conditionAnalyzer struct {
	env *cel.Env
	// projects maps a moved instance ID to its target project ID.
	projects map[string]string
	// databases maps a moved instance ID to its databases.
	databases map[string][]databaseName
}

// databaseName is one database under its name before and after the move.
type databaseName struct {
	workspace string
	project   string
}

// newConditionAnalyzer takes the target project and the database names of
// each moved instance, both keyed by instance ID.
func newConditionAnalyzer(projects map[string]string, databaseNames map[string][]string) (*conditionAnalyzer, error) {
	// The limit is above the server's so that no stored condition is refused
	// for its size.
	env, err := cel.NewEnv(cel.ParserExpressionSizeLimit(16 * serverExpressionSizeLimit))
	if err != nil {
		return nil, err
	}
	a := &conditionAnalyzer{env: env, projects: projects, databases: make(map[string][]databaseName, len(projects))}
	for instance := range projects {
		for _, database := range slices.Concat(probeDatabases, databaseNames[instance]) {
			a.databases[instance] = append(a.databases[instance], a.databaseName(instance, database))
		}
	}
	return a, nil
}

func (a *conditionAnalyzer) databaseName(instance, database string) databaseName {
	workspace := "instances/" + instance + "/databases/" + database
	return databaseName{workspace: workspace, project: "projects/" + a.projects[instance] + "/" + workspace}
}

type predicateKind int

const (
	predicateEquals predicateKind = iota
	predicateIn
	predicateStartsWith
	predicateEndsWith
	predicateContains
)

// stringLiteral is a string constant and the ID of its expression.
type stringLiteral struct {
	id    int64
	value string
}

// predicate is one test of resource.database against string literals.
type predicate struct {
	kind     predicateKind
	literals []stringLiteral
	// partial marks a list that holds something other than string literals.
	partial bool
}

// plan rewrites the literals that resource.database is compared with through
// ==, !=, in and startsWith when the entire condition carries over cleanly,
// and reports every moved instance the condition still names or may treat
// differently after the move.
func (a *conditionAnalyzer) plan(expression string) conditionPlan {
	if expression == "" {
		return conditionPlan{}
	}
	parsed, issues := a.env.Parse(expression)
	if issues.Err() != nil {
		// The server rejects a condition it cannot parse, so this is not
		// expected; without a syntax tree only the text can be checked.
		stale := map[string]bool{}
		a.addNamedInstances(stale, expression)
		instances := slices.Sorted(maps.Keys(stale))
		return conditionPlan{rewritten: expression, named: instances, stale: instances, scopesResource: true}
	}
	native := parsed.NativeRep()

	var predicates []predicate
	var constants []stringLiteral
	references, understood := 0, 0
	scopesResource := false
	celast.PostOrderVisit(native.Expr(), celast.NewExprVisitor(func(e celast.Expr) {
		switch e.Kind() {
		case celast.LiteralKind:
			switch v := e.AsLiteral().Value().(type) {
			case string:
				constants = append(constants, stringLiteral{id: e.ID(), value: v})
			case []byte:
				constants = append(constants, stringLiteral{id: e.ID(), value: string(v)})
			default:
			}
		case celast.SelectKind:
			sel := e.AsSelect()
			if operand := sel.Operand(); operand.Kind() == celast.IdentKind &&
				strings.TrimPrefix(operand.AsIdent(), ".") == "resource" &&
				sel.FieldName() != "environment_id" {
				scopesResource = true
			}
			if isResourceDatabase(e) {
				references++
			}
		case celast.CallKind:
			if p, ok := databasePredicate(e.AsCall()); ok {
				predicates = append(predicates, p)
				if !p.partial {
					understood++
				}
			}
		default:
		}
	}))

	replacements := map[int64]string{}
	named := map[string]bool{}
	for _, p := range predicates {
		if p.kind != predicateEquals && p.kind != predicateIn && p.kind != predicateStartsWith {
			continue
		}
		for _, literal := range p.literals {
			if instance, project, ok := a.movedInstance(literal.value); ok {
				replacements[literal.id] = "projects/" + project + "/" + literal.value
				named[instance] = true
			}
		}
	}

	computeIssues := func(active map[int64]string) (map[string]bool, map[string]bool) {
		staleMap := map[string]bool{}
		for _, constant := range constants {
			value := constant.value
			if _, ok := active[constant.id]; ok {
				// The rewritten literal starts with the instance's new name;
				// only what follows can still name an instance.
				value = strings.TrimPrefix(value, "instances/")
			}
			a.addNamedInstances(staleMap, value)
		}
		unmatchedMap := map[string]bool{}
		if references > understood {
			// resource.database is used in a way this analysis cannot evaluate.
			for instance := range a.projects {
				unmatchedMap[instance] = true
			}
		}
		for _, p := range predicates {
			a.addUnmatchedInstances(unmatchedMap, p, active)
		}
		return staleMap, unmatchedMap
	}

	rewritten := expression
	if len(replacements) > 0 {
		spliced, ok := a.splice(expression, native, replacements)
		// A rewrite that pushes the condition past the server's limit would
		// leave a binding the server can no longer read.
		if ok && utf8.RuneCountInString(spliced) > serverExpressionSizeLimit &&
			utf8.RuneCountInString(expression) <= serverExpressionSizeLimit {
			ok = false
		}
		if ok {
			rewritten = spliced
		} else {
			replacements = map[int64]string{}
		}
	}

	stale, unmatched := computeIssues(replacements)
	if (len(stale) > 0 || len(unmatched) > 0) && len(replacements) > 0 {
		// Never emit a half-rewritten expression when another clause still
		// names or changes behavior on a moved instance.
		rewritten = expression
		replacements = map[int64]string{}
		stale, unmatched = computeIssues(replacements)
	}
	maps.Copy(named, stale)
	return conditionPlan{
		rewritten:      rewritten,
		named:          slices.Sorted(maps.Keys(named)),
		stale:          slices.Sorted(maps.Keys(stale)),
		unmatched:      slices.Sorted(maps.Keys(unmatched)),
		scopesResource: scopesResource,
	}
}

// databasePredicate recognizes a call that tests resource.database against
// string literals.
func databasePredicate(call celast.CallExpr) (predicate, bool) {
	args := call.Args()
	if call.IsMemberFunction() {
		if len(args) != 1 || !isResourceDatabase(call.Target()) {
			return predicate{}, false
		}
		literal, ok := asStringLiteral(args[0])
		if !ok {
			return predicate{}, false
		}
		kinds := map[string]predicateKind{
			"startsWith": predicateStartsWith,
			"endsWith":   predicateEndsWith,
			"contains":   predicateContains,
		}
		kind, ok := kinds[call.FunctionName()]
		if !ok {
			return predicate{}, false
		}
		return predicate{kind: kind, literals: []stringLiteral{literal}}, true
	}
	if len(args) != 2 {
		return predicate{}, false
	}
	switch call.FunctionName() {
	case operators.Equals, operators.NotEquals:
		for i, arg := range args {
			if literal, ok := asStringLiteral(args[1-i]); ok && isResourceDatabase(arg) {
				return predicate{kind: predicateEquals, literals: []stringLiteral{literal}}, true
			}
		}
	case operators.In:
		if !isResourceDatabase(args[0]) || args[1].Kind() != celast.ListKind {
			return predicate{}, false
		}
		p := predicate{kind: predicateIn}
		for _, element := range args[1].AsList().Elements() {
			if literal, ok := asStringLiteral(element); ok {
				p.literals = append(p.literals, literal)
			} else {
				p.partial = true
			}
		}
		return p, true
	default:
	}
	return predicate{}, false
}

// isResourceDatabase reports whether e reads the variable resource.database,
// which CEL also accepts with a leading dot.
func isResourceDatabase(e celast.Expr) bool {
	if e.Kind() != celast.SelectKind {
		return false
	}
	sel := e.AsSelect()
	operand := sel.Operand()
	return !sel.IsTestOnly() && sel.FieldName() == "database" &&
		operand.Kind() == celast.IdentKind && strings.TrimPrefix(operand.AsIdent(), ".") == "resource"
}

func asStringLiteral(e celast.Expr) (stringLiteral, bool) {
	if e.Kind() != celast.LiteralKind {
		return stringLiteral{}, false
	}
	value, ok := e.AsLiteral().Value().(string)
	return stringLiteral{id: e.ID(), value: value}, ok
}

// movedInstance returns the instance and its target project when name is a
// resource under a moved instance: "instances/<id>/...".
func (a *conditionAnalyzer) movedInstance(name string) (instance, project string, ok bool) {
	rest, ok := strings.CutPrefix(name, "instances/")
	if !ok {
		return "", "", false
	}
	instance, _, ok = strings.Cut(rest, "/")
	if !ok {
		return "", "", false
	}
	project, ok = a.projects[instance]
	return instance, project, ok
}

// addNamedInstances adds to instances each moved instance that text names:
// "instances/<id>" as a whole path segment. A name under the target project
// counts too, because the instance is not in that project until the move.
func (a *conditionAnalyzer) addNamedInstances(instances map[string]bool, text string) {
	if !strings.Contains(text, "instances/") {
		return
	}
	for instance := range a.projects {
		if instances[instance] {
			continue
		}
		name := "instances/" + instance
		for from := 0; ; {
			i := strings.Index(text[from:], name)
			if i < 0 {
				break
			}
			start, end := from+i, from+i+len(name)
			from = start + 1
			if start > 0 && isResourceIDByte(text[start-1]) {
				continue
			}
			if end < len(text) && isResourceIDByte(text[end]) {
				continue
			}
			instances[instance] = true
			break
		}
	}
}

func isResourceIDByte(b byte) bool {
	return b == '_' || b == '-' || (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// addUnmatchedInstances adds to unmatched each moved instance with a database
// name on which p gives one answer under the workspace name and, after the
// rewrite, another under the project name.
//
// An equality needs no trial: a literal equal to a moved database's workspace
// name is always rewritten, and one equal to its project name is stale.
func (a *conditionAnalyzer) addUnmatchedInstances(unmatched map[string]bool, p predicate, replacements map[int64]string) {
	if p.kind == predicateEquals || p.kind == predicateIn {
		return
	}
	before := p.literals[0].value
	after := before
	if replacement, ok := replacements[p.literals[0].id]; ok {
		after = replacement
	}
	matchBefore, ok := matcher(p.kind, before)
	if !ok {
		return
	}
	matchAfter, ok := matcher(p.kind, after)
	if !ok {
		return
	}
	differs := func(name databaseName) bool {
		return matchBefore(name.workspace) != matchAfter(name.project)
	}
	for instance := range a.projects {
		if !unmatched[instance] && slices.ContainsFunc(a.databases[instance], differs) {
			unmatched[instance] = true
		}
	}
}

// matcher evaluates a string predicate on resource.database the way CEL does.
func matcher(kind predicateKind, literal string) (func(string) bool, bool) {
	switch kind {
	case predicateStartsWith:
		return func(name string) bool { return strings.HasPrefix(name, literal) }, true
	case predicateEndsWith:
		return func(name string) bool { return strings.HasSuffix(name, literal) }, true
	case predicateContains:
		return func(name string) bool { return strings.Contains(name, literal) }, true
	default:
		return nil, false
	}
}

// splice replaces the source text of each literal in replacements, leaving
// the rest of the expression as written. It reports false unless the result
// parses to the original expression with exactly those literals replaced.
func (a *conditionAnalyzer) splice(expression string, native *celast.AST, replacements map[int64]string) (string, bool) {
	type edit struct {
		start, end int
		text       string
	}
	source := []rune(expression)
	var edits []edit
	celast.PostOrderVisit(native.Expr(), celast.NewExprVisitor(func(e celast.Expr) {
		replacement, ok := replacements[e.ID()]
		if !ok {
			return
		}
		// The parser reports where a literal starts in characters but where
		// it ends in bytes, so the end is found by reading the token.
		offsets, ok := native.SourceInfo().GetOffsetRange(e.ID())
		if !ok {
			return
		}
		start := int(offsets.Start)
		contentStart, end, ok := stringToken(source, start)
		if !ok {
			return
		}
		// A replacement is "projects/<project>/" in front of a value that
		// starts with "instances/<instance>/". Where the source spells that
		// start out, inserting the project keeps the literal's own quoting.
		original, _ := asStringLiteral(e)
		inserted := strings.TrimSuffix(replacement, original.value)
		segments := strings.SplitN(original.value, "/", 3)
		anchor := []rune(segments[0] + "/" + segments[1] + "/")
		if isPlainText(inserted) && isPlainText(string(anchor)) &&
			contentStart+len(anchor) <= end && slices.Equal(source[contentStart:contentStart+len(anchor)], anchor) {
			edits = append(edits, edit{start: contentStart, end: contentStart, text: inserted})
			return
		}
		edits = append(edits, edit{start: start, end: end, text: strconv.Quote(replacement)})
	}))
	if len(edits) != len(replacements) {
		return "", false
	}
	slices.SortFunc(edits, func(x, y edit) int { return x.start - y.start })
	var b strings.Builder
	next := 0
	for _, e := range edits {
		if e.start < next {
			return "", false
		}
		b.WriteString(string(source[next:e.start]))
		b.WriteString(e.text)
		next = e.end
	}
	b.WriteString(string(source[next:]))
	rewritten := b.String()

	reparsed, issues := a.env.Parse(rewritten)
	if issues.Err() != nil {
		return "", false
	}
	if canonical(reparsed.NativeRep().Expr(), nil) != canonical(native.Expr(), replacements) {
		return "", false
	}
	return rewritten, true
}

// stringToken reads the string literal starting at source[start] and returns
// where its content starts and where the token ends.
func stringToken(source []rune, start int) (contentStart, end int, ok bool) {
	i := start
	raw := false
	for ; i < len(source) && (source[i] == 'r' || source[i] == 'R'); i++ {
		raw = true
	}
	if i >= len(source) || (source[i] != '"' && source[i] != '\'') {
		return 0, 0, false
	}
	quote := source[i : i+1]
	if i+2 < len(source) && source[i+1] == source[i] && source[i+2] == source[i] {
		quote = source[i : i+3]
	}
	contentStart = i + len(quote)
	for j := contentStart; j < len(source); j++ {
		if !raw && source[j] == '\\' {
			j++
			continue
		}
		if j+len(quote) <= len(source) && slices.Equal(source[j:j+len(quote)], quote) {
			return contentStart, j + len(quote), true
		}
	}
	return 0, 0, false
}

// isPlainText reports whether s reads the same inside every kind of CEL
// string literal.
func isPlainText(s string) bool {
	for i := 0; i < len(s); i++ {
		if !isResourceIDByte(s[i]) && s[i] != '/' && s[i] != '.' {
			return false
		}
	}
	return true
}

// canonical renders e so that two expressions render alike exactly when they
// have the same structure and constants. replacements substitutes literal
// values by expression ID.
func canonical(e celast.Expr, replacements map[int64]string) string {
	var b strings.Builder
	var write func(celast.Expr)
	write = func(e celast.Expr) {
		switch e.Kind() {
		case celast.LiteralKind:
			value := e.AsLiteral().Value()
			if replacement, ok := replacements[e.ID()]; ok {
				value = replacement
			}
			switch v := value.(type) {
			case string:
				b.WriteString("s" + strconv.Quote(v))
			case []byte:
				b.WriteString("b" + strconv.Quote(string(v)))
			default:
				b.WriteString("c" + strconv.Quote(fmt.Sprintf("%T:%v", v, v)))
			}
		case celast.IdentKind:
			b.WriteString("i" + strconv.Quote(e.AsIdent()))
		case celast.SelectKind:
			sel := e.AsSelect()
			b.WriteString("select(")
			write(sel.Operand())
			b.WriteString("," + strconv.Quote(sel.FieldName()) + "," + strconv.FormatBool(sel.IsTestOnly()) + ")")
		case celast.CallKind:
			call := e.AsCall()
			b.WriteString("call(" + strconv.Quote(call.FunctionName()) + "," + strconv.FormatBool(call.IsMemberFunction()))
			if call.IsMemberFunction() {
				b.WriteString(",")
				write(call.Target())
			}
			for _, arg := range call.Args() {
				b.WriteString(",")
				write(arg)
			}
			b.WriteString(")")
		case celast.ListKind:
			b.WriteString("list(")
			for _, element := range e.AsList().Elements() {
				write(element)
				b.WriteString(",")
			}
			b.WriteString(")")
		case celast.MapKind:
			b.WriteString("map(")
			for _, entry := range e.AsMap().Entries() {
				mapEntry := entry.AsMapEntry()
				write(mapEntry.Key())
				b.WriteString(":")
				write(mapEntry.Value())
				b.WriteString("," + strconv.FormatBool(mapEntry.IsOptional()) + ",")
			}
			b.WriteString(")")
		case celast.StructKind:
			st := e.AsStruct()
			b.WriteString("struct(" + strconv.Quote(st.TypeName()))
			for _, field := range st.Fields() {
				structField := field.AsStructField()
				b.WriteString("," + strconv.Quote(structField.Name()) + ":")
				write(structField.Value())
				b.WriteString("," + strconv.FormatBool(structField.IsOptional()))
			}
			b.WriteString(")")
		case celast.ComprehensionKind:
			c := e.AsComprehension()
			b.WriteString("comprehension(" + strconv.Quote(c.IterVar()) + "," + strconv.Quote(c.IterVar2()) + "," + strconv.Quote(c.AccuVar()))
			for _, part := range []celast.Expr{c.IterRange(), c.AccuInit(), c.LoopCondition(), c.LoopStep(), c.Result()} {
				b.WriteString(",")
				write(part)
			}
			b.WriteString(")")
		default:
			b.WriteString("unspecified")
		}
	}
	write(e)
	return b.String()
}
