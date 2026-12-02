package snowflake

import (
	"context"
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
	"github.com/bytebase/bytebase/backend/store/model"
)

func TestGetQuerySpanSeam(t *testing.T) {
	db := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Name: "DB1",
		Schemas: []*metadatapb.SchemaMetadata{{
			Name:   "SALES",
			Tables: []*metadatapb.TableMetadata{{Name: "T1", Columns: []*metadatapb.ColumnMetadata{{Name: "A"}, {Name: "B"}}}},
		}},
	}, nil, nil, storepb.Engine_SNOWFLAKE, true)
	gCtx := base.GetQuerySpanContext{
		GetDatabaseMetadataFunc: func(_ context.Context, _, name string) (string, *model.DatabaseMetadata, error) {
			return name, db, nil
		},
		ListDatabaseNamesFunc: func(context.Context, string) ([]string, error) { return []string{"DB1"}, nil },
	}

	spans, err := base.GetQuerySpan(context.Background(), gCtx, storepb.Engine_SNOWFLAKE, []base.Statement{{Text: "SELECT A + B AS TOTAL FROM T1"}}, "DB1", "SALES", false)
	require.NoError(t, err)
	require.Len(t, spans, 1)
	require.Equal(t, base.Select, spans[0].Type)
	require.Equal(t, []base.QuerySpanResult{{
		Name: "TOTAL",
		SourceColumns: base.SourceColumnSet{
			{Database: "DB1", Schema: "SALES", Table: "T1", Column: "A"}: true,
			{Database: "DB1", Schema: "SALES", Table: "T1", Column: "B"}: true,
		},
	}}, spans[0].Results)
}
