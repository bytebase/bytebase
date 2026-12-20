package store

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGetListDatabaseFilter(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		filter   string
		wantSQL  string
		wantArgs []any
	}{
		{
			name:     "project instance",
			filter:   `instance == "projects/project-a/instances/instance-a"`,
			wantSQL:  "(db.instance = $1 AND instance.project = $2)",
			wantArgs: []any{"instance-a", "project-a"},
		},
		{
			name:     "workspace instance",
			filter:   `instance == "instances/instance-a"`,
			wantSQL:  "(db.instance = $1 AND instance.project IS NULL)",
			wantArgs: []any{"instance-a"},
		},
		{
			name:     "full names",
			filter:   `name in ["instances/instance-a/databases/app", "projects/project-a/instances/instance-b/databases/orders"]`,
			wantSQL:  "((db.instance, db.name, COALESCE(instance.project, '')) IN (SELECT * FROM unnest($1::TEXT[], $2::TEXT[], $3::TEXT[])))",
			wantArgs: []any{[]string{"instance-a", "instance-b"}, []string{"app", "orders"}, []string{"", "project-a"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			query, err := GetListDatabaseFilter("default", tt.filter)
			require.NoError(t, err)

			sql, args, err := query.ToSQL()
			require.NoError(t, err)
			require.Equal(t, tt.wantSQL, sql)
			require.Equal(t, tt.wantArgs, args)
		})
	}
}

func TestGetListDatabaseFilterInvalidNames(t *testing.T) {
	t.Parallel()
	for _, filter := range []string{
		`name in []`,
		`name in ["app"]`,
		`name in ["instances/instance-a"]`,
		`name in [1]`,
		`name in "instances/instance-a/databases/app"`,
	} {
		_, err := GetListDatabaseFilter("default", filter)
		require.ErrorContains(t, err, "name filter", filter)
	}
}
