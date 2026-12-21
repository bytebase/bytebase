package store

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGetAccountListFilter(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		filter      string
		wantSQL     string
		wantArgs    []any
		wantProject *string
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
			filter:   `name == "ed"`,
			wantSQL:  "(name = $1)",
			wantArgs: []any{"ed"},
			wantErr:  false,
		},
		{
			name:     "email filter",
			filter:   `email == "test@example.com"`,
			wantSQL:  "(email = $1)",
			wantArgs: []any{"test@example.com"},
			wantErr:  false,
		},
		{
			name:     "email list",
			filter:   `email in ["a@example.com", "B@Example.com"]`,
			wantSQL:  "(email = ANY($1))",
			wantArgs: []any{[]string{"a@example.com", "b@example.com"}},
		},
		{
			name:        "empty email list",
			filter:      `email in []`,
			wantErr:     true,
			errContains: "empty email filter",
		},
		{
			name:        "email list with a number",
			filter:      `email in ["a@example.com", 1]`,
			wantErr:     true,
			errContains: "invalid email filter",
		},
		{
			name:        "email in a string",
			filter:      `email in "a@example.com"`,
			wantErr:     true,
			errContains: "invalid email filter",
		},
		{
			name:        "name list",
			filter:      `name in ["ed"]`,
			wantErr:     true,
			errContains: `only "email" supports "in" operator`,
		},
		{
			name:     "name contains",
			filter:   `name.contains("ED")`,
			wantSQL:  "(LOWER(name) LIKE $1 ESCAPE '\\')",
			wantArgs: []any{"%ed%"},
			wantErr:  false,
		},
		{
			name:     "email contains",
			filter:   `email.contains("test")`,
			wantSQL:  "(LOWER(email) LIKE $1 ESCAPE '\\')",
			wantArgs: []any{"%test%"},
			wantErr:  false,
		},
		{
			name:     "state filter - STATE_ACTIVE",
			filter:   `state == "STATE_ACTIVE"`,
			wantSQL:  "(deleted = $1)",
			wantArgs: []any{false},
			wantErr:  false,
		},
		{
			name:     "state filter - STATE_DELETED",
			filter:   `state == "STATE_DELETED"`,
			wantSQL:  "(deleted = $1)",
			wantArgs: []any{true},
			wantErr:  false,
		},
		{
			name:        "project filter",
			filter:      `project == "projects/sample-project"`,
			wantSQL:     "(TRUE)",
			wantArgs:    []any{},
			wantProject: func() *string { s := "sample-project"; return &s }(),
			wantErr:     false,
		},
		{
			name:     "AND condition",
			filter:   `name == "ed" && email == "ed@test.com"`,
			wantSQL:  "((name = $1 AND email = $2))",
			wantArgs: []any{"ed", "ed@test.com"},
			wantErr:  false,
		},
		{
			name:     "OR condition",
			filter:   `name == "ed" || name == "alice"`,
			wantSQL:  "((name = $1 OR name = $2))",
			wantArgs: []any{"ed", "alice"},
			wantErr:  false,
		},
		{
			name:     "complex nested condition",
			filter:   `(name == "ed" || name == "alice")`,
			wantSQL:  "((name = $1 OR name = $2))",
			wantArgs: []any{"ed", "alice"},
			wantErr:  false,
		},
		{
			name:        "unsupported variable",
			filter:      `title == "ed"`,
			wantErr:     true,
			errContains: "unsupported variable",
		},
		{
			name:        "invalid filter syntax",
			filter:      `invalid syntax {{`,
			wantErr:     true,
			errContains: "invalid filter expression",
		},
		{
			name:        "invalid state",
			filter:      `state == "INVALID_STATE"`,
			wantErr:     true,
			errContains: "invalid state filter",
		},
		{
			name:        "matches is unsupported",
			filter:      `name.matches("ed")`,
			wantErr:     true,
			errContains: "unexpected function matches",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result, err := GetAccountListFilter(tt.filter)

			if tt.wantErr {
				require.Error(t, err)
				if tt.errContains != "" {
					require.ErrorContains(t, err, tt.errContains)
				}
				return
			}

			require.NoError(t, err)
			require.NotNil(t, result)

			if tt.wantProject != nil {
				require.NotNil(t, result.ProjectID)
				require.Equal(t, *tt.wantProject, *result.ProjectID)
			} else {
				require.Nil(t, result.ProjectID)
			}

			if query := result.Query; query != nil {
				sql, args, err := query.ToSQL()
				require.NoError(t, err)
				require.Equal(t, tt.wantSQL, sql)
				require.Equal(t, tt.wantArgs, args)
			}
		})
	}
}
