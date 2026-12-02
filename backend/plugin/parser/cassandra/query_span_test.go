package cassandra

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
	metadata := &metadatapb.DatabaseSchemaMetadata{
		Name: "test_keyspace",
		Schemas: []*metadatapb.SchemaMetadata{{
			Tables: []*metadatapb.TableMetadata{{
				Name:    "users",
				Columns: []*metadatapb.ColumnMetadata{{Name: "id"}, {Name: "email"}},
			}},
		}},
	}
	gCtx := base.GetQuerySpanContext{
		GetDatabaseMetadataFunc: func(_ context.Context, _, db string) (string, *model.DatabaseMetadata, error) {
			if db == "test_keyspace" {
				return "", model.NewDatabaseMetadata(metadata, nil, nil, storepb.Engine_CASSANDRA, true), nil
			}
			return "", nil, nil
		},
	}

	// The star expands through the metadata getter.
	spans, err := base.GetQuerySpan(context.Background(), gCtx, storepb.Engine_CASSANDRA, []base.Statement{
		{Text: "SELECT * FROM users WHERE id = 123"},
	}, "test_keyspace", "", false)
	require.NoError(t, err)
	require.Len(t, spans, 1)
	require.Equal(t, base.Select, spans[0].Type)
	require.Equal(t, base.SourceColumnSet{{Database: "test_keyspace", Table: "users", Column: "id"}: true}, spans[0].PredicateColumns)
	require.Len(t, spans[0].Results, 2)
	require.Equal(t, "email", spans[0].Results[1].Name)
}
