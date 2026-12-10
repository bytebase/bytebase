package mcp

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/cel-go/cel"
	celast "github.com/google/cel-go/common/ast"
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
		`resource.semantic_type == "bb.email"`:                                                            `semantic type "bb.email"`,
		`resource.semantic_type in ["bb.email", "bb.phone"]`:                                              `semantic types ("bb.email", "bb.phone")`,
		`resource.semantic_type in ["bb.email"]`:                                                          `semantic type "bb.email"`,
		`resource.semantic_type != ""`:                                                                    `semantic type is set`,
		`resource.semantic_type == ""`:                                                                    `semantic type ""`,
		`resource.environment_id == "prod" && resource.semantic_type == "bb.email"`:                       `env "prod", semantic type "bb.email"`,
		`resource.database_name == "hr" && resource.schema_name == "pii" && resource.semantic_type != ""`: `db "hr", schema "pii", semantic type is set`,
		`resource.table_name == "users" && resource.semantic_type == "bb.email"`:                          `any db, table "users", semantic type "bb.email"`,
		`resource.database_name == "hr" && resource.table_name == "users" && resource.column_name == "email" && resource.semantic_type == "bb.email"`: `db "hr", "users"."email", semantic type "bb.email"`,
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

func scopeText(condition string) string {
	return (&maskingRulesDiff{}).conditionText(condition)
}

func TestSharesScopeFindsEverySpellingOfAScope(t *testing.T) {
	for _, pair := range [][2]string{
		// Reordered terms, single quotes, in-list, comments, raw strings, triple quotes, and escapes.
		{`resource.table_name == "pay" && resource.column_name == "amount"`, `resource.column_name == 'amount' && resource.table_name == 'pay'`},
		{`resource.table_name == "pay" && resource.column_name == "amount"`, `resource.table_name in [r"pay"] && resource.column_name in [R"amount"]`},
		{`resource.table_name == "pay" && resource.column_name == "amount"`, `(resource.table_name == r'pay') && resource.column_name == 'amount' // "comment"`},
		{`resource.table_name == "pay" && resource.column_name == "amount"`, `resource.table_name == """pay""" && resource.column_name == '''amount'''`},
		{`resource.table_name == "pay" && resource.column_name == "amount"`, `resource.table_name == "\x70\x61\x79" && resource.column_name == "\141mount"`},
		{`resource.table_name == "pay" && resource.column_name == "amount"`, `resource.table_name == "\u0070ay" && resource.column_name == "amount"`},
		{`resource.table_name == "it's" && resource.column_name == "amount"`, `resource.table_name == 'it\'s' && resource.column_name == "amount"`},
		{`resource.table_name == "a\"b" && resource.column_name == "amount"`, `resource.table_name == 'a"b' && resource.column_name == "amount"`},
		{`resource.table_name == "a\\b" && resource.column_name == "amount"`, `resource.table_name == r"a\b" && resource.column_name == "amount"`},
		{`resource.table_name == "two\nlines" && resource.column_name == "amount"`, "resource.table_name == \"\"\"two\r\nlines\"\"\" && resource.column_name == \"amount\""},
		{`resource.table_name == "two\nlines" && resource.column_name == "amount"`, "resource.table_name == '''two\rlines''' && resource.column_name == 'amount'"},
		{`resource.table_name == "" && resource.column_name == "amount"`, `resource.table_name == '' && resource.column_name == "amount"`},
		{`resource.table_name == "naïve" && resource.column_name == "amount"`, `resource.table_name == 'naïve' && resource.column_name == "amount"`},
		// Non-literal attributes.
		{`resource.semantic_type != ""`, `resource.semantic_type != ''`},
		{`resource.classification_level == 2`, `resource.classification_level in [2]`},
		{`resource.classification_level > 0 && resource.classification_level <= 2`, `resource.classification_level <= 2 && resource.classification_level > 0`},
	} {
		a, okA := parseMaskingScope(pair[0])
		b, okB := parseMaskingScope(pair[1])
		require.True(t, okA && okB, pair)
		require.Equal(t, a.phrase(), b.phrase(), pair)
		diff := &maskingRulesDiff{conditions: []string{pair[0], pair[1]}}
		require.Equal(t, conditionText(pair[0]), diff.conditionText(pair[0]), pair)
		require.Equal(t, conditionText(pair[1]), diff.conditionText(pair[1]), pair)
	}

	canonical := `resource.table_name == "pay" && resource.column_name == "amount"`
	swapped := `resource.table_name == "amount" && resource.column_name == "pay"`
	unrelated := `resource.table_name == "payroll" && resource.column_name == "amount"`
	diff := &maskingRulesDiff{conditions: []string{canonical, swapped, unrelated}}
	require.Equal(t, `any db, "pay"."amount"`, diff.conditionText(canonical))
	require.Contains(t, diff.scopes, swapped)
	require.NotContains(t, diff.scopes, unrelated)
	require.Equal(t, `any db, "amount"."pay"`, diff.conditionText(swapped))
}

func TestMaskingScopePhraseAgreesWithMaskingEvaluation(t *testing.T) {
	env, err := cel.NewEnv(common.MaskingRulePolicyCELAttributes...)
	require.NoError(t, err)
	allStringAttrs := append(slices.Clone(maskingScopeAttributes), "semantic_type")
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
		`resource.environment_id == "prod" && resource.semantic_type == "bb.national_id" && resource.classification_level >= 3`,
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
		for _, attr := range allStringAttrs {
			values = append(values, slices.Concat([]string{"zz", ""}, named[attr], reach.attrs[attr]))
		}
		levels := []int64{0}
		if reach.levelCheck != nil {
			levels = []int64{0, 1, 2, 3, 4}
		}
		rows := 0
		for row := range attributeRows(values) {
			for _, level := range levels {
				bound := map[string]any{common.CELAttributeResourceClassificationLevel: level}
				matches := true
				for i, attr := range allStringAttrs {
					bound["resource."+attr] = row[i]
					if want, ok := reach.attrs[attr]; ok && !slices.Contains(want, row[i]) {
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

func decodeScopePhrase(t *testing.T, phrase string) decodedScope {
	t.Helper()
	labels := map[string]string{
		"env": "environment_id", "project": "project_id", "instance": "instance_id",
		"db": "database_name", "schema": "schema_name", "table": "table_name", "column": "column_name", "columns": "column_name",
	}
	reach := decodedScope{attrs: map[string][]string{}}
	for _, part := range splitScope(t, phrase, ", ") {
		switch {
		case part == "any db" || part == "any table" || part == "every column":
		case part == "semantic type is set":
			reach.semanticTypeSet = true
		case strings.HasPrefix(part, "semantic type "):
			reach.attrs["semantic_type"] = decodeScopeValues(t, strings.TrimPrefix(part, "semantic type "))
		case strings.HasPrefix(part, "semantic types "):
			reach.attrs["semantic_type"] = decodeScopeValues(t, strings.TrimPrefix(part, "semantic types "))
		case strings.HasPrefix(part, "classification level "):
			reach.levelCheck = decodeClassificationCheck(t, strings.TrimPrefix(part, "classification level "))
		default:
			if label, value, ok := strings.Cut(part, " "); ok && labels[label] != "" {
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
	}
	return reach
}

func decodeClassificationCheck(t *testing.T, expr string) func(int64) bool {
	t.Helper()
	if inner, ok := strings.CutPrefix(expr, "("); ok {
		var want []int64
		for _, item := range strings.Split(strings.TrimSuffix(inner, ")"), ", ") {
			v, err := strconv.ParseInt(item, 10, 64)
			require.NoError(t, err, expr)
			want = append(want, v)
		}
		return func(v int64) bool { return slices.Contains(want, v) }
	}
	ops := map[string]func(int64, int64) bool{
		"!=": func(v, n int64) bool { return v != n },
		">":  func(v, n int64) bool { return v > n },
		">=": func(v, n int64) bool { return v >= n },
		"<":  func(v, n int64) bool { return v < n },
		"<=": func(v, n int64) bool { return v <= n },
	}
	var checks []func(int64) bool
	for _, part := range strings.Split(expr, " and ") {
		if op, numStr, ok := strings.Cut(part, " "); ok {
			n, err := strconv.ParseInt(numStr, 10, 64)
			require.NoError(t, err, expr)
			fn := ops[op]
			require.NotNil(t, fn, part)
			checks = append(checks, func(v int64) bool { return fn(v, n) })
		} else {
			n, err := strconv.ParseInt(part, 10, 64)
			require.NoError(t, err, expr)
			checks = append(checks, func(v int64) bool { return v == n })
		}
	}
	return func(v int64) bool {
		return !slices.ContainsFunc(checks, func(c func(int64) bool) bool { return !c(v) })
	}
}

func decodeScopeValues(t *testing.T, text string) []string {
	t.Helper()
	if inner, ok := strings.CutPrefix(text, "("); ok {
		var values []string
		for _, item := range splitScope(t, strings.TrimSuffix(inner, ")"), ", ") {
			values = append(values, decodeScopeValues(t, item)...)
		}
		return values
	}
	value, err := strconv.Unquote(text)
	require.NoError(t, err, text)
	return []string{value}
}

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

func conditionValues(t *testing.T, env *cel.Env, condition string) map[string][]string {
	t.Helper()
	parsed, issues := env.Parse(condition)
	require.NoError(t, issues.Err())
	values := map[string][]string{}
	for _, term := range conjuncts(parsed.NativeRep().Expr()) {
		if term.Kind() != celast.CallKind || len(term.AsCall().Args()) != 2 {
			continue
		}
		if attr, ok := resourceAttribute(term.AsCall().Args()[0]); ok {
			if lits, ok := stringMatchValues(term.AsCall().FunctionName(), term.AsCall().Args()[1]); ok {
				values[attr] = append(values[attr], lits...)
			} else if s, ok := stringLiteral(term.AsCall().Args()[1]); ok {
				values[attr] = append(values[attr], s)
			}
		}
	}
	return values
}

func attributeRows(values [][]string) func(yield func([]string) bool) {
	return func(yield func([]string) bool) {
		row := make([]string, len(values))
		var fill func(i int) bool
		fill = func(i int) bool {
			if i == len(values) {
				return yield(slices.Clone(row))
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
