package mcp

import (
	"strconv"
	"strings"
	"testing"

	"github.com/google/cel-go/cel"
	celast "github.com/google/cel-go/common/ast"
	"github.com/google/cel-go/common/types"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
)

func TestMaskingScopePhrase(t *testing.T) {
	for condition, want := range map[string]string{
		`resource.environment_id == "prod" && resource.database_name == "hr_prod" && resource.table_name == "employee" && resource.column_name == "birth_date"`: `env "prod", db "hr_prod", "employee"."birth_date"`,
		`resource.environment_id == "prod" && resource.table_name == "employee" && resource.column_name in ["birth_date", "gender"]`:                            `env "prod", any db, "employee".("birth_date", "gender")`,
		`resource.table_name == "customers" && resource.column_name == "ssn"`:                                                                                   `any db, "customers"."ssn"`,
		`resource.column_name == "ssn"`:                                                                   `any db, any table, column "ssn"`,
		`resource.column_name in ["email", "ssn"]`:                                                        `any db, any table, columns ("email", "ssn")`,
		`resource.environment_id in ["test"]`:                                                             `env "test", every column`,
		`resource.database_name == "hr"`:                                                                  `db "hr", every column`,
		`resource.table_name == "salary"`:                                                                 `any db, table "salary", every column`,
		`resource.schema_name == "hr"`:                                                                    `any db, schema "hr", every column`,
		`resource.schema_name == "hr" && resource.column_name == "ssn"`:                                   `any db, schema "hr", any table, column "ssn"`,
		`resource.schema_name == "hr" && resource.table_name == "t"`:                                      `any db, schema "hr", table "t", every column`,
		`resource.column_name == "c" && resource.table_name == "t" && resource.schema_name == "hr"`:       `any db, "hr"."t"."c"`,
		`resource.project_id == "p" && resource.instance_id in ["a", "b"]`:                                `project "p", instance ("a", "b"), every column`,
		`(resource.database_name == "hr" && (resource.table_name == "t")) && resource.column_name == "c"`: `db "hr", "t"."c"`,
		`resource.table_name == "a.b" && resource.column_name == "c\"d"`:                                  `any db, "a.b"."c\"d"`,
		`resource.schema_name == ""`:                                                                      `any db, schema "", every column`,
		// semantic_type
		`resource.semantic_type == "bb.email"`:                                                            `semantic type "bb.email"`,
		`resource.semantic_type in ["bb.email", "bb.phone"]`:                                              `semantic types ("bb.email", "bb.phone")`,
		`resource.semantic_type in ["bb.email"]`:                                                          `semantic type "bb.email"`,
		`resource.semantic_type != ""`:                                                                    `semantic type is set`,
		`resource.semantic_type == ""`:                                                                    `semantic type ""`,
		`resource.environment_id == "prod" && resource.semantic_type == "bb.email"`:                       `env "prod", semantic type "bb.email"`,
		`resource.database_name == "hr" && resource.schema_name == "pii" && resource.semantic_type != ""`: `db "hr", schema "pii", semantic type is set`,
		`resource.table_name == "users" && resource.semantic_type == "bb.email"`:                          `any db, table "users", semantic type "bb.email"`,
		`resource.database_name == "hr" && resource.table_name == "users" && resource.column_name == "email" && resource.semantic_type == "bb.email"`: `db "hr", "users"."email", semantic type "bb.email"`,
		// classification_level
		`resource.classification_level == 2`:                                                                      `classification level 2`,
		`resource.classification_level in [2]`:                                                                    `classification level 2`,
		`resource.classification_level in [2, 3]`:                                                                 `classification level (2, 3)`,
		`resource.classification_level != 0`:                                                                      `classification level != 0`,
		`resource.classification_level >= 2`:                                                                      `classification level >= 2`,
		`resource.classification_level > 0`:                                                                       `classification level > 0`,
		`resource.classification_level <= 2`:                                                                      `classification level <= 2`,
		`resource.classification_level < 3`:                                                                       `classification level < 3`,
		`resource.classification_level > 0 && resource.classification_level <= 2`:                                 `classification level > 0 and <= 2`,
		`resource.classification_level <= 2 && resource.classification_level > 0`:                                 `classification level > 0 and <= 2`,
		`resource.classification_level >= 1 && resource.classification_level < 3`:                                 `classification level >= 1 and < 3`,
		`resource.environment_id == "prod" && resource.classification_level >= 2`:                                 `env "prod", classification level >= 2`,
		`resource.environment_id == "prod" && resource.semantic_type != "" && resource.classification_level >= 2`: `env "prod", semantic type is set, classification level >= 2`,
		`resource.database_name == "hr" && resource.schema_name == "public" && resource.classification_level > 0 && resource.classification_level <= 2`: `db "hr", schema "public", classification level > 0 and <= 2`,
	} {
		scope, ok := parseMaskingScope(condition)
		require.True(t, ok, condition)
		require.Equal(t, want, scope.phrase(), condition)
	}
}

// These shapes are not an && chain of supported attribute tests, so the form
// shows their CEL.
func TestMaskingScopeLeavesOtherConditionsAsCEL(t *testing.T) {
	for _, condition := range []string{
		`resource.table_name != "t"`,
		`resource.semantic_type != "bb.email"`,
		`resource.semantic_type == "bb.email" && resource.semantic_type != ""`,
		`resource.column_name.startsWith("x")`,
		`resource.table_name == "t" || resource.column_name == "c"`,
		`resource.table_name == "t" && resource.table_name == "u"`,
		`resource.column_name in []`,
		`resource.classification_level in []`,
		`"t" == resource.table_name`,
		`2 <= resource.classification_level`,
		`has(resource.table_name)`,
		`.resource.table_name == "t"`,
		`resource.classification_level >= 2 || resource.classification_level == 1`,
		`resource.classification_level > 0 && resource.classification_level >= 1`,
		`resource.classification_level < 3 && resource.classification_level <= 2`,
		`resource.classification_level == 2 && resource.classification_level <= 3`,
		`resource.classification_level != 0 && resource.classification_level <= 2`,
		`resource.environment_name == "prod"`,
		`resource.table_name == b"t"`,
		`resource.table_name == resource.column_name`,
		`true`,
		`resource.table_name == "t" && true`,
		`!(resource.table_name == "t")`,
		`not CEL`,
	} {
		_, ok := parseMaskingScope(condition)
		require.False(t, ok, condition)
		require.Equal(t, conditionText(condition), scopeText(condition), condition)
	}
}

func TestHasUnguardedClassificationUpperBound(t *testing.T) {
	for _, unguarded := range []string{
		`resource.classification_level < 3`,
		`resource.classification_level <= 2`,
		`3 > resource.classification_level`,
		`2 >= resource.classification_level`,
		`resource.environment_id == "prod" && resource.classification_level <= 2`,
		`resource.classification_level <= 2 || resource.semantic_type == "bb.email"`,
		`resource.classification_level > -1 && resource.classification_level <= 2`,
		`resource.classification_level >= 0 && resource.classification_level <= 2`,
		`resource.classification_level in [0, 1] && resource.classification_level <= 2`,
	} {
		require.True(t, hasUnguardedClassificationUpperBound(unguarded), unguarded)
	}
	for _, guarded := range []string{
		`resource.classification_level > 0 && resource.classification_level <= 2`,
		`resource.classification_level <= 2 && resource.classification_level > 0`,
		`0 < resource.classification_level && resource.classification_level <= 2`,
		`resource.classification_level >= 1 && resource.classification_level < 3`,
		`1 <= resource.classification_level && resource.classification_level < 3`,
		`resource.classification_level != 0 && resource.classification_level <= 2`,
		`resource.environment_id == "prod" && resource.classification_level > 0 && resource.classification_level <= 2`,
		`resource.classification_level > 0 && (resource.classification_level <= 2 || resource.table_name == "t")`,
		`resource.classification_level >= 2`,
		`resource.classification_level == 2`,
		`resource.classification_level == 0`,
		`resource.classification_level <= 0`,
		`!(resource.classification_level <= 2)`,
		`resource.semantic_type == "bb.email"`,
	} {
		require.False(t, hasUnguardedClassificationUpperBound(guarded), guarded)
	}
}

// scopeText is how a form states condition when no other rule reads the same.
func scopeText(condition string) string {
	return (&maskingRulesDiff{}).conditionText(condition)
}

// celStrings spells value as a CEL string literal in every way the grammar
// has: either quote, both triple quotes, raw, and each kind of escape.
func celStrings(value string) []string {
	escape := func(quote byte) string {
		var sb strings.Builder
		for _, r := range value {
			switch {
			case r == '\\' || byte(r) == quote && r < 0x80:
				sb.WriteString(`\` + string(r))
			case r == '\n':
				sb.WriteString(`\n`)
			case r == '\t':
				sb.WriteString(`\t`)
			default:
				sb.WriteRune(r)
			}
		}
		return string(quote) + sb.String() + string(quote)
	}
	spellings := []string{escape('"'), escape('\'')}
	ascii := !strings.ContainsFunc(value, func(r rune) bool { return r >= 0x80 })
	if ascii && value != "" {
		var hex, octal, unicode strings.Builder
		for _, b := range []byte(value) {
			hex.WriteString("\\x" + strconv.FormatInt(int64(b)+0x100, 16)[1:])
			octal.WriteString("\\" + strconv.FormatInt(int64(b)+0o1000, 8)[1:])
			unicode.WriteString("\\u" + strconv.FormatInt(int64(b)+0x10000, 16)[1:])
		}
		spellings = append(spellings, `"`+hex.String()+`"`, `'`+octal.String()+`'`, `"`+unicode.String()+`"`)
	}
	plain := !strings.Contains(value, `\`)
	if plain && !strings.Contains(value, `"`) && !strings.Contains(value, "\n") {
		spellings = append(spellings, `r"`+value+`"`, `R"`+value+`"`)
	}
	if plain && !strings.Contains(value, `'`) && !strings.Contains(value, "\n") {
		spellings = append(spellings, `r'`+value+`'`)
	}
	// A triple-quoted string holds a quote of its own kind, though not at its
	// end, and line breaks. The parser reads a carriage return as a line feed.
	for _, quote := range []string{`"`, `'`} {
		if !plain || strings.HasSuffix(value, quote) || strings.Contains(value, quote+quote+quote) {
			continue
		}
		triple := quote + quote + quote
		spellings = append(spellings, triple+value+triple, "r"+triple+value+triple)
		if strings.Contains(value, "\n") {
			spellings = append(spellings, triple+strings.ReplaceAll(value, "\n", "\r\n")+triple, triple+strings.ReplaceAll(value, "\n", "\r")+triple)
		}
	}
	return spellings
}

// One scope has many spellings: its terms in any order, "==" or a list of one
// value, and every way CEL writes a string. sharesScope parses only a
// condition that may hold the scope's values, so no spelling may slip past
// that test. The parser alone says first that each spelling reads as the
// scope.
func TestSharesScopeFindsEverySpellingOfAScope(t *testing.T) {
	spelled := 0
	for _, value := range []string{"pay", "it's", `a"b`, "", "naïve", `a\b`, "two\nlines", "tab\there", `C:\dir`, `'`, `"quoted" twice`} {
		canonical := `resource.table_name == ` + strconv.Quote(value) + ` && resource.column_name == "amount"`
		scope, ok := parseMaskingScope(canonical)
		require.True(t, ok, canonical)
		for _, literal := range celStrings(value) {
			for _, condition := range []string{
				`resource.column_name == "amount" && resource.table_name == ` + literal,
				`resource.table_name in [` + literal + `] && resource.column_name in ['amount']`,
				"(resource.table_name == " + literal + ")\n\t&& resource.column_name == 'amount' // it's \"a comment\"",
			} {
				if condition == canonical {
					continue
				}
				other, ok := parseMaskingScope(condition)
				require.True(t, ok, condition)
				require.Equal(t, scope.phrase(), other.phrase(), condition)
				diff := &maskingRulesDiff{conditions: []string{canonical, condition}}
				require.Equal(t, conditionText(canonical), diff.conditionText(canonical), "beside %s", condition)
				require.Equal(t, conditionText(condition), diff.conditionText(condition), "beside %s", canonical)
				spelled++
			}
		}
	}
	require.Greater(t, spelled, 150)

	// Non-literal scopes (semantic_type != "", classification_level) must also
	// detect colliding spellings.
	for _, pair := range [][2]string{
		{`resource.semantic_type != ""`, `resource.semantic_type != ''`},
		{`resource.classification_level == 2`, `resource.classification_level in [2]`},
		{`resource.classification_level > 0 && resource.classification_level <= 2`, `resource.classification_level <= 2 && resource.classification_level > 0`},
	} {
		diff := &maskingRulesDiff{conditions: []string{pair[0], pair[1]}}
		require.Equal(t, conditionText(pair[0]), diff.conditionText(pair[0]), pair)
		require.Equal(t, conditionText(pair[1]), diff.conditionText(pair[1]), pair)
	}

	// A condition with the same values in other places is another scope: the
	// text test lets it through, and its parse tells the two apart. A
	// condition that cannot hold the values is never parsed.
	canonical := `resource.table_name == "pay" && resource.column_name == "amount"`
	swapped, unrelated := `resource.table_name == "amount" && resource.column_name == "pay"`, `resource.table_name == "payroll" && resource.column_name == "amount"`
	diff := &maskingRulesDiff{conditions: []string{canonical, swapped, unrelated}}
	require.Equal(t, `any db, "pay"."amount"`, diff.conditionText(canonical))
	require.Contains(t, diff.scopes, swapped)
	require.NotContains(t, diff.scopes, unrelated)
	require.Equal(t, `any db, "amount"."pay"`, diff.conditionText(swapped))
}

// The phrase is what the user approves, so it must state exactly what masking
// evaluates: decode the phrase as a reader would, and compare its reach with
// cel-go over every mix of the values the condition names, another value and
// "", with every attribute bound as masking binds it.
func TestMaskingScopePhraseAgreesWithMaskingEvaluation(t *testing.T) {
	env, err := cel.NewEnv(common.MaskingRulePolicyCELAttributes...)
	require.NoError(t, err)
	allStringAttrs := append(append([]string(nil), maskingScopeAttributes...), "semantic_type")
	for _, condition := range []string{
		`resource.environment_id == "prod" && resource.database_name == "hr_prod" && resource.table_name == "employee" && resource.column_name == "birth_date"`,
		`resource.environment_id == "prod" && resource.table_name == "employee" && resource.column_name in ["birth_date", "gender"]`,
		`resource.column_name in ["email", "ssn", "email"]`,
		`resource.environment_id in ["test"] && resource.project_id == "p"`,
		`resource.instance_id == "i" && resource.database_name in ["a", "b"]`,
		`resource.schema_name == "hr" && resource.table_name == "t" && resource.column_name == "c"`,
		`resource.schema_name == "hr" && resource.column_name in ["c", "d"]`,
		`resource.table_name in ["t", "u"] && resource.schema_name == ""`,
		`resource.table_name == "a.b" && resource.column_name == "x, y"`,
		`resource.column_name == "(c)" && resource.table_name == "名前"`,
		`resource.column_name == "line\nbreak" && resource.database_name == "q\"uote"`,
		`resource.environment_id == ""`,
		`resource.semantic_type == "bb.email"`,
		`resource.semantic_type in ["bb.email", "bb.phone"]`,
		`resource.semantic_type != ""`,
		`resource.semantic_type == ""`,
		`resource.database_name == "hr" && resource.schema_name == "pii" && resource.semantic_type != ""`,
		`resource.classification_level == 2`,
		`resource.classification_level in [1, 3]`,
		`resource.classification_level != 0`,
		`resource.classification_level >= 2`,
		`resource.classification_level > 0 && resource.classification_level <= 2`,
		`resource.environment_id == "prod" && resource.semantic_type == "bb.ssn" && resource.classification_level >= 3`,
	} {
		scope, ok := parseMaskingScope(condition)
		require.True(t, ok, condition)
		reach := decodeScopePhrase(t, scope.phrase())
		ast, issues := env.Compile(condition)
		require.NoError(t, issues.Err(), condition)
		program, err := env.Program(ast)
		require.NoError(t, err)
		named := conditionValues(t, env, condition)
		var values [][]string
		for _, attribute := range allStringAttrs {
			values = append(values, append(append([]string{"zz", ""}, named[attribute]...), reach.attrs[attribute]...))
		}
		levels := []int64{0, 1, 2, 3, 4}
		if reach.levelCheck == nil {
			levels = []int64{0}
		}
		rows := 0
		for row := range attributeRows(values) {
			for _, level := range levels {
				bound := map[string]any{common.CELAttributeResourceClassificationLevel: level}
				matches := true
				for i, attribute := range allStringAttrs {
					bound["resource."+attribute] = row[i]
					if want, ok := reach.attrs[attribute]; ok && !containsString(want, row[i]) {
						matches = false
					}
				}
				if reach.semanticTypeSet && bound[common.CELAttributeResourceSemanticType] == "" {
					matches = false
				}
				if reach.levelCheck != nil && !reach.levelCheck(level) {
					matches = false
				}
				out, _, err := program.Eval(bound)
				require.NoError(t, err, condition)
				require.Equal(t, out.Value(), matches, "%s\nphrase: %s\nrow: %v", condition, scope.phrase(), bound)
				rows++
			}
		}
		require.Positive(t, rows)
	}
}

// The BYT-10598 rule now reads in one line, so its removal fits with the
// unmask line of its own.
func TestAdministerMaskingRulesNamesARuleByItsScope(t *testing.T) {
	mock := &maskingMock{}
	mock.setStored(maskingRule("r1", "Salary amounts", `resource.database_name == "hr_test" && resource.table_name == "salary" && resource.column_name == "amount"`, "bb.default"))
	user := &asker{answer: &mcp.ElicitResult{Action: "decline"}}
	_, session := connectToMaskingServer(t, mock, &mcp.ClientOptions{ElicitationHandler: user.handle})

	res := callAdminister(t, session, maskingParams(maskingBody(t, maskingRequest(false))))
	require.Contains(t, resultText(t, res), "Not changed: the user declined")
	lines := strings.Split(user.lastParams(t).Message, "\n")
	require.Equal(t, []string{
		`Change the masking rules, as alice@example.com?`,
		`Remove, Full mask: db "hr_test", "salary"."amount"`,
		maskingRulesUnmask,
	}, lines[:3])
}

type decodedScope struct {
	attrs           map[string][]string
	semanticTypeSet bool
	levelCheck      func(int64) bool
}

// decodeScopePhrase reads a phrase back into the values each named attribute
// may hold, by the grammar a user reads it with.
func decodeScopePhrase(t *testing.T, phrase string) decodedScope {
	t.Helper()
	labels := map[string]string{"env": "environment_id", "project": "project_id", "instance": "instance_id", "db": "database_name", "schema": "schema_name", "table": "table_name", "column": "column_name", "columns": "column_name"}
	reach := decodedScope{attrs: map[string][]string{}}
	for _, part := range splitScope(t, phrase, ", ") {
		if part == "any db" || part == "any table" || part == "every column" {
			continue
		}
		if part == "semantic type is set" {
			reach.semanticTypeSet = true
			continue
		}
		if rest, ok := strings.CutPrefix(part, "semantic type "); ok {
			reach.attrs["semantic_type"] = decodeScopeValues(t, rest)
			continue
		}
		if rest, ok := strings.CutPrefix(part, "semantic types "); ok {
			reach.attrs["semantic_type"] = decodeScopeValues(t, rest)
			continue
		}
		if rest, ok := strings.CutPrefix(part, "classification level "); ok {
			reach.levelCheck = decodeClassificationCheck(t, rest)
			continue
		}
		if label, value, found := strings.Cut(part, " "); found && labels[label] != "" {
			reach.attrs[labels[label]] = decodeScopeValues(t, value)
			continue
		}
		path := splitScope(t, part, ".")
		require.Contains(t, []int{2, 3}, len(path), part)
		levels := []string{"table_name", "column_name"}
		if len(path) == 3 {
			levels = []string{"schema_name", "table_name", "column_name"}
		}
		for i, level := range levels {
			reach.attrs[level] = decodeScopeValues(t, path[i])
		}
	}
	return reach
}

func decodeClassificationCheck(t *testing.T, expr string) func(int64) bool {
	t.Helper()
	if inner, ok := strings.CutPrefix(expr, "("); ok {
		inner = strings.TrimSuffix(inner, ")")
		var want []int64
		for _, item := range strings.Split(inner, ", ") {
			v, err := strconv.ParseInt(item, 10, 64)
			require.NoError(t, err, expr)
			want = append(want, v)
		}
		return func(v int64) bool {
			for _, w := range want {
				if v == w {
					return true
				}
			}
			return false
		}
	}
	parts := strings.Split(expr, " and ")
	var checks []func(int64) bool
	for _, part := range parts {
		if op, numStr, ok := strings.Cut(part, " "); ok {
			n, err := strconv.ParseInt(numStr, 10, 64)
			require.NoError(t, err, expr)
			switch op {
			case "!=":
				checks = append(checks, func(v int64) bool { return v != n })
			case ">":
				checks = append(checks, func(v int64) bool { return v > n })
			case ">=":
				checks = append(checks, func(v int64) bool { return v >= n })
			case "<":
				checks = append(checks, func(v int64) bool { return v < n })
			case "<=":
				checks = append(checks, func(v int64) bool { return v <= n })
			default:
				require.Fail(t, "unexpected classification operator", part)
			}
		} else {
			n, err := strconv.ParseInt(part, 10, 64)
			require.NoError(t, err, expr)
			checks = append(checks, func(v int64) bool { return v == n })
		}
	}
	return func(v int64) bool {
		for _, check := range checks {
			if !check(v) {
				return false
			}
		}
		return true
	}
}

func decodeScopeValues(t *testing.T, text string) []string {
	t.Helper()
	if inner, ok := strings.CutPrefix(text, "("); ok {
		inner = strings.TrimSuffix(inner, ")")
		var values []string
		for _, item := range splitScope(t, inner, ", ") {
			values = append(values, decodeScopeValues(t, item)...)
		}
		return values
	}
	value, err := strconv.Unquote(text)
	require.NoError(t, err, text)
	return []string{value}
}

// splitScope splits text on sep outside quoted values and parentheses.
func splitScope(t *testing.T, text, sep string) []string {
	t.Helper()
	var parts []string
	depth, start := 0, 0
	for i := 0; i < len(text); {
		if text[i] == '"' {
			quoted, err := strconv.QuotedPrefix(text[i:])
			require.NoError(t, err, text)
			i += len(quoted)
			continue
		}
		if depth == 0 && strings.HasPrefix(text[i:], sep) {
			parts = append(parts, text[start:i])
			i += len(sep)
			start = i
			continue
		}
		switch text[i] {
		case '(':
			depth++
		case ')':
			depth--
		default:
		}
		i++
	}
	return append(parts, text[start:])
}

// conditionValues collects the string literals each attribute is compared
// with, from the condition's own tree.
func conditionValues(t *testing.T, env *cel.Env, condition string) map[string][]string {
	t.Helper()
	parsed, issues := env.Parse(condition)
	require.NoError(t, issues.Err())
	values := map[string][]string{}
	var walk func(e celast.Expr)
	walk = func(e celast.Expr) {
		if e.Kind() != celast.CallKind {
			return
		}
		args := e.AsCall().Args()
		if len(args) == 2 && args[0].Kind() == celast.SelectKind {
			attribute := args[0].AsSelect().FieldName()
			literals := []celast.Expr{args[1]}
			if args[1].Kind() == celast.ListKind {
				literals = args[1].AsList().Elements()
			}
			for _, literal := range literals {
				if literal.Kind() == celast.LiteralKind {
					if s, ok := literal.AsLiteral().(types.String); ok {
						values[attribute] = append(values[attribute], string(s))
					}
				}
			}
		}
		for _, arg := range args {
			walk(arg)
		}
	}
	walk(parsed.NativeRep().Expr())
	return values
}

// attributeRows yields every row that takes one value per attribute.
func attributeRows(values [][]string) func(yield func([]string) bool) {
	return func(yield func([]string) bool) {
		row := make([]string, len(values))
		var fill func(i int) bool
		fill = func(i int) bool {
			if i == len(values) {
				return yield(append([]string(nil), row...))
			}
			for _, value := range values[i] {
				row[i] = value
				if !fill(i + 1) {
					return false
				}
			}
			return true
		}
		fill(0)
	}
}

func containsString(values []string, value string) bool {
	for _, v := range values {
		if v == value {
			return true
		}
	}
	return false
}
