package store

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGetListProjectFilter(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		filter      string
		wantSQL     string
		wantArgs    []any
		wantErr     bool
		errContains string
	}{
		{
			name:     "empty filter",
			filter:   "",
			wantSQL:  "",
			wantArgs: nil,
			wantErr:  false,
		},
		{
			name:     "name filter",
			filter:   `name == "test-project"`,
			wantSQL:  "(project.name = $1)",
			wantArgs: []any{"test-project"},
			wantErr:  false,
		},
		{
			name:     "resource_id filter",
			filter:   `resource_id == "test-project-id"`,
			wantSQL:  "(project.resource_id = $1)",
			wantArgs: []any{"test-project-id"},
			wantErr:  false,
		},
		{
			name:     "resource_id list",
			filter:   `resource_id in ["project-a", "project-b"]`,
			wantSQL:  "(project.resource_id = ANY($1))",
			wantArgs: []any{[]string{"project-a", "project-b"}},
		},
		{
			name:        "empty resource_id list",
			filter:      `resource_id in []`,
			wantErr:     true,
			errContains: "empty resource_id filter",
		},
		{
			name:        "resource_id list with a number",
			filter:      `resource_id in ["project-a", 1]`,
			wantErr:     true,
			errContains: "invalid resource_id filter",
		},
		{
			name:        "resource_id in a string",
			filter:      `resource_id in "project-a"`,
			wantErr:     true,
			errContains: "invalid resource_id filter",
		},
		{
			name:        "name list",
			filter:      `name in ["projects/project-a"]`,
			wantErr:     true,
			errContains: "operator for name",
		},
		{
			name:     "exclude_default filter - true",
			filter:   `exclude_default == true`,
			wantSQL:  "(project.resource_id != $1 AND project.resource_id != 'default')",
			wantArgs: []any{"default-test-workspace"},
			wantErr:  false,
		},
		{
			name:     "exclude_default filter - false",
			filter:   `exclude_default == false`,
			wantSQL:  "(TRUE)",
			wantArgs: []any{},
			wantErr:  false,
		},
		{
			name:     "state filter - ACTIVE",
			filter:   `state == "STATE_ACTIVE"`,
			wantSQL:  "(project.deleted = $1)",
			wantArgs: []any{false},
			wantErr:  false,
		},
		{
			name:     "state filter - DELETED",
			filter:   `state == "STATE_DELETED"`,
			wantSQL:  "(project.deleted = $1)",
			wantArgs: []any{true},
			wantErr:  false,
		},
		{
			name:     "name contains",
			filter:   `name.contains("test")`,
			wantSQL:  "(LOWER(project.name) LIKE $1 ESCAPE '\\')",
			wantArgs: []any{"%test%"},
			wantErr:  false,
		},
		{
			name:     "resource_id contains",
			filter:   `resource_id.contains("prod")`,
			wantSQL:  "(LOWER(project.resource_id) LIKE $1 ESCAPE '\\')",
			wantArgs: []any{"%prod%"},
			wantErr:  false,
		},
		{
			name:     "label filter - string",
			filter:   `labels.environment == "production"`,
			wantSQL:  "(project.setting->'labels'->>$1::text = $2)",
			wantArgs: []any{"environment", "production"},
			wantErr:  false,
		},
		{
			name:     "label filter - in operator",
			filter:   `labels.environment in ["production", "staging"]`,
			wantSQL:  "(project.setting->'labels'->>$1::text = ANY($2))",
			wantArgs: []any{"environment", []any{"production", "staging"}},
			wantErr:  false,
		},
		{
			name:     "AND condition with name and resource_id",
			filter:   `name == "test-project" && resource_id == "test-id"`,
			wantSQL:  "((project.name = $1 AND project.resource_id = $2))",
			wantArgs: []any{"test-project", "test-id"},
			wantErr:  false,
		},
		{
			name:     "OR condition with name",
			filter:   `name == "project1" || name == "project2"`,
			wantSQL:  "((project.name = $1 OR project.name = $2))",
			wantArgs: []any{"project1", "project2"},
			wantErr:  false,
		},
		{
			name:     "complex nested AND/OR",
			filter:   `(name == "p1" || name == "p2") && exclude_default == true`,
			wantSQL:  "(((project.name = $1 OR project.name = $2) AND project.resource_id != $3 AND project.resource_id != 'default'))",
			wantArgs: []any{"p1", "p2", "default-test-workspace"},
			wantErr:  false,
		},
		{
			name:        "invalid filter syntax",
			filter:      `invalid syntax {{`,
			wantErr:     true,
			errContains: "invalid filter expression",
		},
		{
			name:        "unsupported variable",
			filter:      `unsupported == "value"`,
			wantErr:     true,
			errContains: "unsupport variable",
		},
		{
			name:        "invalid state value",
			filter:      `state == "INVALID_STATE"`,
			wantErr:     true,
			errContains: "invalid state filter",
		},
		{
			name:        "matches is unsupported",
			filter:      `name.matches("test")`,
			wantErr:     true,
			errContains: "unexpected function matches",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			q, err := GetListProjectFilter("test-workspace", tt.filter)

			if tt.wantErr {
				require.Error(t, err)
				if tt.errContains != "" {
					require.ErrorContains(t, err, tt.errContains)
				}
				return
			}

			require.NoError(t, err)

			if tt.filter == "" {
				require.Nil(t, q)
				return
			}

			require.NotNil(t, q)

			sql, args, err := q.ToSQL()
			require.NoError(t, err)
			require.Equal(t, tt.wantSQL, sql)
			require.Equal(t, tt.wantArgs, args)
		})
	}
}
