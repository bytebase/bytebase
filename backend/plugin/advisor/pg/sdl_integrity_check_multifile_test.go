package pg

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/advisor/code"
)

func TestCheckSDLIntegrity_MultiFileMapRouting(t *testing.T) {
	t.Run("empty input map returns empty results", func(t *testing.T) {
		results, err := CheckSDLIntegrity(map[string]string{})
		require.NoError(t, err)
		require.Empty(t, results)
	})

	t.Run("valid multi-file map returns empty advice slice per file", func(t *testing.T) {
		files := map[string]string{
			"users.sql":  "CREATE TABLE public.users (id int, CONSTRAINT pk_users PRIMARY KEY (id));",
			"orders.sql": "CREATE TABLE public.orders (id int, user_id int, CONSTRAINT fk_u FOREIGN KEY (user_id) REFERENCES public.users(id));",
		}
		results, err := CheckSDLIntegrity(files)
		require.NoError(t, err)
		require.Len(t, results, 2)
		require.Empty(t, results["users.sql"])
		require.Empty(t, results["orders.sql"])
	})

	t.Run("syntax error is keyed to the failing file only", func(t *testing.T) {
		files := map[string]string{
			"valid.sql":   "CREATE TABLE public.users (id int);",
			"invalid.sql": "CREATE TABLE public.orders (id int user_id int);",
		}
		results, err := CheckSDLIntegrity(files)
		require.NoError(t, err)
		require.Empty(t, results["valid.sql"])
		require.Len(t, results["invalid.sql"], 1)
		require.Equal(t, code.StatementSyntaxError.Int32(), results["invalid.sql"][0].Code)
		require.Contains(t, results["invalid.sql"][0].Content, "file 'invalid.sql'")
		require.Nil(t, results["invalid.sql"][0].StartPosition)
	})

	t.Run("routes cross-file duplicates across file map entries", func(t *testing.T) {
		files := map[string]string{
			"a.sql": "CREATE TABLE public.t (id int, CONSTRAINT pk_dup PRIMARY KEY (id));\n" +
				"CREATE INDEX idx_dup ON public.t (id);\n" +
				"CREATE VIEW public.v_dup AS SELECT id FROM public.t;",
			"b.sql": "CREATE TABLE public.t (id int, CONSTRAINT pk_dup PRIMARY KEY (id));\n" +
				"CREATE INDEX idx_dup ON public.t (id);\n" +
				"CREATE VIEW public.v_dup AS SELECT id FROM public.t;",
		}
		results, err := CheckSDLIntegrity(files)
		require.NoError(t, err)

		var all []*storepb.Advice
		for _, advices := range results {
			all = append(all, advices...)
		}
		require.Len(t, all, 4)

		titles := make([]string, 0, len(all))
		for _, a := range all {
			require.Equal(t, storepb.Advice_ERROR, a.Status)
			titles = append(titles, a.Title)
		}
		require.ElementsMatch(t, []string{
			"Duplicate table name across files",
			"Duplicate index name across files",
			"Duplicate view name across files",
			"Duplicate constraint name across files",
		}, titles)
	})
}
