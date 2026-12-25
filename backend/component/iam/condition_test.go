package iam

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
)

func TestConditionScopesResources(t *testing.T) {
	testCases := []struct {
		name       string
		expression string
		want       bool
		wantErr    bool
	}{
		{name: "unconditional", expression: "", want: false},
		{
			name:       "expiry only",
			expression: `request.time < timestamp("2099-01-01T00:00:00Z")`,
			want:       false,
		},
		{name: "database equality", expression: `resource.database == "instances/i/databases/d"`, want: true},
		{name: "database negated", expression: `resource.database != "instances/i/databases/d"`, want: true},
		{name: "database list", expression: `resource.database in ["a", "b"]`, want: true},
		{name: "environment", expression: `resource.environment_id == "prod"`, want: true},
		{name: "schema", expression: `resource.schema_name == "public"`, want: true},
		{name: "table", expression: `resource.table_name.startsWith("audit_")`, want: true},
		{
			name:       "scope plus expiry",
			expression: `resource.database == "instances/i/databases/d" && request.time < timestamp("2099-01-01T00:00:00Z")`,
			want:       true,
		},
		{
			// A macro hides the reference from a plain syntax-tree walk.
			name:       "scope inside a comprehension",
			expression: `["a", "b"].exists(d, d == resource.database)`,
			want:       true,
		},
		{name: "not an expression", expression: "this is not cel", wantErr: true},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := conditionScopesResources(tc.expression)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestMayHoldFrom(t *testing.T) {
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	prod := map[string]any{common.CELAttributeResourceEnvironmentID: "prod"}
	const past, future = `timestamp("2029-01-01T00:00:00Z")`, `timestamp("2031-01-01T00:00:00Z")`
	for _, tc := range []struct {
		name, condition string
		attributes      map[string]any
		want            bool
	}{
		{"no condition", "", nil, true},
		{"it holds now", "request.time < " + future, nil, true},
		{"it has ended", "request.time < " + past, nil, false},
		{"it starts later", "request.time > " + future, nil, true},
		{"it holds for a while later", `request.time > ` + future + ` && request.time < timestamp("2032-01-01T00:00:00Z")`, nil, true},
		{"a later start in seconds", "request.time > timestamp(4102444800)", nil, true},
		{"a later start in a raw string", `request.time > timestamp (r"2031-01-01T00:00:00Z")`, nil, true},
		{"a computed later start", "request.time > " + past + ` + duration("20000h")`, nil, true},
		{"a computed end that has passed", "request.time < " + past + ` + duration("1h")`, nil, false},
		{"recurring hours", "request.time.getHours() == 5", nil, true},
		{"it never holds there", `resource.environment_id == "test" && request.time < ` + future, prod, false},
		{"it has ended there and not elsewhere", `(resource.environment_id == "prod" && request.time < ` + past + `) || resource.environment_id == "test"`, prod, false},
		{"it starts there later", `resource.environment_id == "prod" && request.time > ` + future, prod, true},
		{"it depends on the database", `resource.database == "instances/a/databases/b"`, prod, true},
		{"it depends on the database and has ended", `resource.database == "instances/a/databases/b" && request.time < ` + past, prod, false},
	} {
		got, err := mayHoldFrom(now, tc.condition, tc.attributes)
		require.NoError(t, err, tc.name)
		require.Equal(t, tc.want, got, tc.name)
	}
	_, err := mayHoldFrom(now, "no_such_variable == 1", nil)
	require.Error(t, err)
}
