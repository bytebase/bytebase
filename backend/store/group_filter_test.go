package store

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
)

func TestGetListGroupFilter(t *testing.T) {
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
			name:     "title filter",
			filter:   `title == "Developers"`,
			wantSQL:  "(name = $1)",
			wantArgs: []any{"Developers"},
			wantErr:  false,
		},
		{
			name:     "email filter",
			filter:   `email == "dev@example.com"`,
			wantSQL:  "(email = $1)",
			wantArgs: []any{"dev@example.com"},
			wantErr:  false,
		},
		{
			name:     "title contains",
			filter:   `title.contains("dev")`,
			wantSQL:  "(LOWER(name) LIKE $1 ESCAPE '\\')",
			wantArgs: []any{"%dev%"},
			wantErr:  false,
		},
		{
			name:     "email contains",
			filter:   `email.contains("example")`,
			wantSQL:  "(LOWER(email) LIKE $1 ESCAPE '\\')",
			wantArgs: []any{"%example%"},
			wantErr:  false,
		},
		{
			name:     "AND condition with title and email",
			filter:   `title == "Developers" && email == "dev@example.com"`,
			wantSQL:  "((name = $1 AND email = $2))",
			wantArgs: []any{"Developers", "dev@example.com"},
			wantErr:  false,
		},
		{
			name:     "OR condition with title",
			filter:   `title == "Developers" || title == "Admins"`,
			wantSQL:  "((name = $1 OR name = $2))",
			wantArgs: []any{"Developers", "Admins"},
			wantErr:  false,
		},
		{
			name:     "complex nested AND/OR",
			filter:   `(title == "Developers" || title == "Admins") && email.contains("example")`,
			wantSQL:  "(((name = $1 OR name = $2) AND LOWER(email) LIKE $3 ESCAPE '\\'))",
			wantArgs: []any{"Developers", "Admins", "%example%"},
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
			name:        "empty contains value",
			filter:      `title.contains("")`,
			wantErr:     true,
			errContains: "empty value",
		},
		{
			name:        "matches is unsupported",
			filter:      `title.matches("dev")`,
			wantErr:     true,
			errContains: "unexpected function matches",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			find := &FindGroupMessage{}
			q, err := GetListGroupFilter(find, tt.filter)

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

func TestGetListGroupFilterProject(t *testing.T) {
	t.Parallel()
	// Test project filter separately since it modifies the find struct
	find := &FindGroupMessage{}
	q, err := GetListGroupFilter(find, `project == "projects/test-project"`)

	require.NoError(t, err)
	require.NotNil(t, q)

	sql, args, err := q.ToSQL()
	require.NoError(t, err)
	require.Equal(t, "(TRUE)", sql)
	require.Empty(t, args)
	require.NotNil(t, find.ProjectID)
	require.Equal(t, "test-project", *find.ProjectID)
}

func TestGetListGroupFilterInvalidNames(t *testing.T) {
	t.Parallel()
	for _, filter := range []string{
		`name in []`,
		`name in ["dev@example.com"]`,
		`name in ["groups/"]`,
		`name in [1]`,
		`name in "groups/dev@example.com"`,
	} {
		_, err := GetListGroupFilter(&FindGroupMessage{}, filter)
		require.ErrorContains(t, err, "name filter", filter)
	}
	_, err := GetListGroupFilter(&FindGroupMessage{}, `title in ["Developers"]`)
	require.ErrorContains(t, err, "unsupport variable")
}

func TestProjectMembersGroupJoinCondition(t *testing.T) {
	t.Parallel()
	sql, args, err := projectMembersGroupJoinCondition().ToSQL()
	require.NoError(t, err)
	require.Contains(t, sql, "user_group.email")
	require.Contains(t, sql, "user_group.id")
	require.Equal(t, []any{common.AllUsers}, args)
}
