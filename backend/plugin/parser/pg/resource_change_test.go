package pg

import (
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
	"github.com/bytebase/bytebase/backend/store/model"
)

func TestExtractChangedResourcesSeam(t *testing.T) {
	dbMetadata := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Name:       "db",
		SearchPath: `"$user", public`,
		Schemas: []*metadatapb.SchemaMetadata{
			{Name: "app", Tables: []*metadatapb.TableMetadata{{Name: "t1"}}},
			{Name: "public", Tables: []*metadatapb.TableMetadata{{Name: "t1"}}},
		},
	}, nil, nil, storepb.Engine_POSTGRES, true)

	const sql = "SET search_path TO app;\nUPDATE t1 SET a = 1;\nINSERT INTO public.t1 VALUES (1), (2);"
	stmts, err := base.ParseStatements(storepb.Engine_POSTGRES, sql)
	require.NoError(t, err)

	summary, err := base.ExtractChangedResources(storepb.Engine_POSTGRES, "db", "", dbMetadata, base.ExtractASTs(stmts), sql)
	require.NoError(t, err)
	require.Equal(t, 1, summary.DMLCount)
	require.Equal(t, 2, summary.InsertCount)
	// A DML statement replays the search path it ran under.
	require.Equal(t, []string{"SET LOCAL search_path TO \"app\";\nUPDATE t1 SET a = 1;"}, summary.DMLStatements)
	want := model.NewChangedResources(dbMetadata)
	want.AddTable("db", "app", &storepb.ChangedResourceTable{Name: "t1"}, false)
	want.AddTable("db", "public", &storepb.ChangedResourceTable{Name: "t1"}, false)
	require.Equal(t, want, summary.ChangedResources)
}
