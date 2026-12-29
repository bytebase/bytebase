package export

import (
	"context"
	"testing"

	omnianalysis "github.com/bytebase/omni/analysis"
	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

func TestStatementTables(t *testing.T) {
	columns := []*metadatapb.ColumnMetadata{{Name: "id", Type: "int"}}
	for _, tc := range []struct {
		name       string
		engine     storepb.Engine
		schema     string
		definition string
	}{
		{"an encrypted view", storepb.Engine_MSSQL, "dbo", "/* The definition is encrypted. */"},
		{"a view whose definition does not parse", storepb.Engine_MYSQL, "", "SELECT id FROM"},
		{"a view", storepb.Engine_MYSQL, "", "SELECT id FROM t"},
		{"a view, on an engine that states the tables on the span", storepb.Engine_POSTGRES, "public", "SELECT id FROM t"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			database := store.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{Name: "db", Schemas: []*metadatapb.SchemaMetadata{{
				Name:   tc.schema,
				Tables: []*metadatapb.TableMetadata{{Name: "t", Columns: columns}},
				Views:  []*metadatapb.ViewMetadata{{Name: "v", Definition: tc.definition, Columns: columns}},
			}}}, nil, nil, tc.engine, false).Omni()
			request := omnianalysis.QuerySpanRequest{DefaultDatabase: "db", DefaultSchema: tc.schema, Catalog: omnianalysis.Catalog{
				ListDatabaseNames: func(context.Context) ([]string, error) { return []string{"db"}, nil },
				GetDatabase:       func(context.Context, string) (*omnianalysis.Database, error) { return database, nil },
			}}
			tables, err := statementTables(context.Background(), tc.engine, request, []omnianalysis.QuerySpanStatement{{Text: "SELECT id FROM v"}, {Text: "SELECT id FROM t"}})
			require.NoError(t, err)
			require.Len(t, tables, 2)
			for i, name := range []string{"v", "t"} {
				named := map[string]bool{}
				for table := range tables[i] {
					require.Equal(t, tc.schema, table.Schema)
					named[table.Table] = true
				}
				require.Equal(t, map[string]bool{name: true}, named)
			}
		})
	}
}
