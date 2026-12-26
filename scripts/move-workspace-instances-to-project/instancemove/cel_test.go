package instancemove

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// backslash keeps escape sequences in these fixtures out of reach of tools
// that would decode them.
const backslash = `\`

// The analyzer under test moves "prod" into "payments" and "stage" into
// "ledger". "prod" has databases "app" and "hr"; "stage" has none.
func TestConditionPlan(t *testing.T) {
	t.Parallel()
	analyzer, err := newConditionAnalyzer(
		map[string]string{"prod": "payments", "stage": "ledger"},
		map[string][]string{"prod": {"app", "hr"}},
	)
	require.NoError(t, err)

	for _, tc := range []struct {
		name       string
		expression string
		// want is the rewritten condition; empty means unchanged.
		want string
		// wantRewrittenFor lists the instances the condition is rewritten for.
		wantRewrittenFor []string
		wantStale        []string
		wantUnmatched    []string
	}{
		{
			name:             "equality in both quote styles",
			expression:       `resource.database == "instances/prod/databases/app" || resource.database != 'instances/prod/databases/b'`,
			want:             `resource.database == "projects/payments/instances/prod/databases/app" || resource.database != 'projects/payments/instances/prod/databases/b'`,
			wantRewrittenFor: []string{"prod"},
		},
		{
			name:             "literal on the left and parentheses",
			expression:       `"instances/prod/databases/app" == (resource.database)`,
			want:             `"projects/payments/instances/prod/databases/app" == (resource.database)`,
			wantRewrittenFor: []string{"prod"},
		},
		{
			name:             "list across two moved instances and a sibling",
			expression:       `resource.database in ["instances/prod/databases/a", 'instances/stage/databases/b', "instances/prod-2/databases/a"]`,
			want:             `resource.database in ["projects/payments/instances/prod/databases/a", 'projects/ledger/instances/stage/databases/b', "instances/prod-2/databases/a"]`,
			wantRewrittenFor: []string{"prod", "stage"},
		},
		{
			name:             "raw and triple-quoted literals",
			expression:       `resource.database in [r"instances/prod/databases/a", """instances/prod/databases/b"""]`,
			want:             `resource.database in [r"projects/payments/instances/prod/databases/a", """projects/payments/instances/prod/databases/b"""]`,
			wantRewrittenFor: []string{"prod"},
		},
		{
			name:             "startsWith on the whole instance",
			expression:       `resource.database.startsWith("instances/prod/")`,
			want:             `resource.database.startsWith("projects/payments/instances/prod/")`,
			wantRewrittenFor: []string{"prod"},
		},
		{
			name:             "escaped quote and backslash stay as written",
			expression:       `resource.database in ["instances/prod/databases/a\"b", "instances/prod/databases/c\\d"]`,
			want:             `resource.database in ["projects/payments/instances/prod/databases/a\"b", "projects/payments/instances/prod/databases/c\\d"]`,
			wantRewrittenFor: []string{"prod"},
		},
		{
			name:             "non-ASCII text before and inside a literal",
			expression:       `resource.table_name == "é" && resource.database == "instances/prod/databases/é" && resource.database == "instances/prod/databases/z"`,
			want:             `resource.table_name == "é" && resource.database == "projects/payments/instances/prod/databases/é" && resource.database == "projects/payments/instances/prod/databases/z"`,
			wantRewrittenFor: []string{"prod"},
		},
		{
			name:             "escape spelling the instance is requoted",
			expression:       `resource.database != 'instances/` + backslash + `u0070rod/databases/app'`,
			want:             `resource.database != "projects/payments/instances/prod/databases/app"`,
			wantRewrittenFor: []string{"prod"},
		},
		{
			name:             "octal escape in a database name stays as written",
			expression:       `resource.database == "instances/prod/databases/\101"`,
			want:             `resource.database == "projects/payments/instances/prod/databases/\101"`,
			wantRewrittenFor: []string{"prod"},
		},
		{
			name:       "comment naming the instance",
			expression: "resource.database == \"instances/prod-2/databases/app\" // instances/prod",
		},
		{
			name:       "sibling instance only",
			expression: `resource.database == "instances/prod-2/databases/app"`,
		},
		{
			name:       "written against the new name before the move",
			expression: `resource.database == "projects/payments/instances/prod/databases/app"`,
			wantStale:  []string{"prod"},
		},
		{
			name:       "named under another project",
			expression: `resource.database == "projects/other/instances/prod/databases/app"`,
			wantStale:  []string{"prod"},
		},
		{
			name:          "prefix that stops at the instance",
			expression:    `resource.database.startsWith("instances/prod")`,
			wantStale:     []string{"prod"},
			wantUnmatched: []string{"prod"},
		},
		{
			name:          "prefix shorter than the instance name",
			expression:    `resource.database.startsWith("instances/pr")`,
			wantUnmatched: []string{"prod"},
		},
		{
			name:          "prefix covering every workspace instance",
			expression:    `resource.database.startsWith("instances/")`,
			wantUnmatched: []string{"prod", "stage"},
		},
		{
			name:       "equality with the bare instance",
			expression: `resource.database == "instances/prod"`,
			wantStale:  []string{"prod"},
		},
		{
			name:          "anchored pattern naming the instance",
			expression:    `!resource.database.matches("^instances/prod/databases/secret$")`,
			wantStale:     []string{"prod"},
			wantUnmatched: []string{"prod", "stage"},
		},
		{
			name:          "pattern spelling the instance with an escape",
			expression:    `resource.database.matches("^instances/\x70rod/databases/nothing-yet$")`,
			wantStale:     []string{"prod"},
			wantUnmatched: []string{"prod", "stage"},
		},
		{
			name:          "free-function matches fails closed",
			expression:    `matches(resource.database, "payments.*_ro$")`,
			wantUnmatched: []string{"prod", "stage"},
		},
		{
			name:          "unanchored pattern without instance name fails closed",
			expression:    `resource.database.matches("/databases/hr$")`,
			wantUnmatched: []string{"prod", "stage"},
		},
		{
			name:             "pattern on another attribute does not block database rewrite",
			expression:       `resource.database == "instances/prod/databases/app" && resource.table_name.matches("^orders_")`,
			want:             `resource.database == "projects/payments/instances/prod/databases/app" && resource.table_name.matches("^orders_")`,
			wantRewrittenFor: []string{"prod"},
		},
		{
			name:       "suffix that matches either name",
			expression: `resource.database.endsWith("/databases/hr")`,
		},
		{
			name:       "contains naming the instance",
			expression: `resource.database.contains("instances/prod/")`,
			wantStale:  []string{"prod"},
		},
		{
			name:       "literal compared with another attribute",
			expression: `resource.table_name == "instances/prod/databases/app"`,
			wantStale:  []string{"prod"},
		},
		{
			name:          "literal reaching resource.database through a macro",
			expression:    `["instances/prod/databases/app"].exists(d, resource.database == d)`,
			wantStale:     []string{"prod"},
			wantUnmatched: []string{"prod", "stage"},
		},
		{
			name:          "list mixing a literal with another expression stays untouched",
			expression:    `resource.database in ["instances/prod/databases/app", resource.table_name, "instances/stage"]`,
			wantStale:     []string{"prod", "stage"},
			wantUnmatched: []string{"prod", "stage"},
		},
		{
			name:          "compound allow and negated regex exclusion is not half-spliced",
			expression:    `resource.database.startsWith("instances/prod/") && !resource.database.matches("^instances/prod/databases/pci_.*")`,
			wantStale:     []string{"prod"},
			wantUnmatched: []string{"prod", "stage"},
		},
		{
			name:       "mixed rewritable and stale moved instances report both in stale",
			expression: `resource.database == "instances/prod/databases/app" || resource.database == "instances/stage"`,
			wantStale:  []string{"prod", "stage"},
		},
		{
			name:          "bytes literal",
			expression:    `resource.database == b"instances/prod/databases/app"`,
			wantStale:     []string{"prod"},
			wantUnmatched: []string{"prod", "stage"},
		},
		{
			name:       "expression that does not parse",
			expression: `resource.database == "instances/prod/databases/app`,
			wantStale:  []string{"prod"},
		},
		{
			name:          "substring of the target project's name",
			expression:    `resource.database.contains("payments")`,
			wantUnmatched: []string{"prod"},
		},
		{
			name:          "negated prefix covering every project instance",
			expression:    `!resource.database.startsWith("projects/")`,
			wantUnmatched: []string{"prod", "stage"},
		},
		{
			name:             "leading dot rewrite",
			expression:       `.resource.database == "instances/prod/databases/app"`,
			want:             `.resource.database == "projects/payments/instances/prod/databases/app"`,
			wantRewrittenFor: []string{"prod"},
		},
		{
			name:          "leading dot unmatched leaves compound expression untouched",
			expression:    `.resource.database == "instances/prod/databases/app" || !.resource.database.startsWith("instances/")`,
			wantStale:     []string{"prod"},
			wantUnmatched: []string{"prod", "stage"},
		},
		{
			name:          "name bound to a macro variable",
			expression:    `[resource.database].exists(d, !d.startsWith("instances/"))`,
			wantUnmatched: []string{"prod", "stage"},
		},
		{
			name:          "function this analysis does not evaluate",
			expression:    `resource.database.indexOf("instances/") != 0`,
			wantUnmatched: []string{"prod", "stage"},
		},
		{
			name:       "presence test",
			expression: `has(resource.database) && resource.table_name == "t"`,
		},
		{
			name:       "condition without a database",
			expression: `request.time < timestamp("2030-01-01T00:00:00Z")`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			want := tc.want
			if want == "" {
				want = tc.expression
			}
			got := analyzer.plan(tc.expression)
			require.Equal(t, want, got.rewritten)
			require.Equal(t, tc.wantStale, got.stale)
			require.Equal(t, tc.wantUnmatched, got.unmatched)
			wantNamed := slices.Sorted(slices.Values(slices.Concat(tc.wantRewrittenFor, tc.wantStale)))
			require.Equal(t, slices.Compact(wantNamed), got.named)

			require.Equal(t, got.rewritten, analyzer.plan(got.rewritten).rewritten, "a rewritten condition must not be rewritten again")
		})
	}

	require.False(t, analyzer.plan("").scopesResource)
	require.False(t, analyzer.plan(`request.time < timestamp("2030-01-01T00:00:00Z")`).scopesResource)
	require.False(t, analyzer.plan(`resource.environment_id in ["prod"]`).scopesResource)
	require.False(t, analyzer.plan(`resource.environment_id in [] && request.time < timestamp("2030-01-01T00:00:00Z")`).scopesResource)
	require.True(t, analyzer.plan(`resource.database == "instances/prod/databases/app"`).scopesResource)
	require.True(t, analyzer.plan(`resource.table_name == "orders"`).scopesResource)
	require.True(t, analyzer.plan(`has(resource.database)`).scopesResource)
}

// A condition must not escape because its text happens to match the stand-in
// database names as well as the target project's name.
func TestConditionPlanEmptyInstance(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		project    string
		expression string
	}{
		{project: "payments-prod", expression: `resource.database.contains("-")`},
		{project: "bb-ops", expression: `!resource.database.contains("bb-")`},
		{project: "move", expression: `resource.database.contains("move")`},
		{project: "team0", expression: `resource.database.contains("0")`},
		{project: "data", expression: `resource.database.contains("ta/")`},
		{project: "payments", expression: `resource.database.matches("^projects/payments/|/databases/[a-z0-9]$")`},
	} {
		t.Run(tc.expression, func(t *testing.T) {
			t.Parallel()
			analyzer, err := newConditionAnalyzer(map[string]string{"stage": tc.project}, nil)
			require.NoError(t, err)
			require.Equal(t, []string{"stage"}, analyzer.plan(tc.expression).unmatched)
		})
	}
}

func TestConditionPlanLargeList(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		count int
		// wantRewritten is false when the rewritten condition would pass the
		// server's size limit.
		wantRewritten bool
	}{
		{name: "within the server limit", count: 10000, wantRewritten: true},
		{name: "past the server limit once rewritten", count: 20000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			names := make([]string, 0, tc.count)
			before := make([]string, 0, tc.count)
			after := make([]string, 0, tc.count)
			for i := range tc.count {
				names = append(names, fmt.Sprintf("db%d", i))
				before = append(before, fmt.Sprintf(`"instances/prod/databases/db%d"`, i))
				after = append(after, fmt.Sprintf(`"projects/payments/instances/prod/databases/db%d"`, i))
			}
			analyzer, err := newConditionAnalyzer(map[string]string{"prod": "payments"}, map[string][]string{"prod": names})
			require.NoError(t, err)
			expression := "resource.database in [" + strings.Join(before, ", ") + "]"
			require.LessOrEqual(t, len(expression), serverExpressionSizeLimit)

			got := analyzer.plan(expression)
			require.Empty(t, got.unmatched)
			if !tc.wantRewritten {
				require.True(t, got.rewritten == expression, "the condition must be left as it is")
				require.Equal(t, []string{"prod"}, got.stale)
				return
			}
			require.True(t, got.rewritten == "resource.database in ["+strings.Join(after, ", ")+"]", "every literal must be rewritten")
			require.Empty(t, got.stale)
		})
	}
}
