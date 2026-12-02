package tidb

import (
	"context"
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
	"github.com/bytebase/bytebase/backend/store/model"
)

func buildMockDatabaseMetadataGetter(databaseMetadata []*metadatapb.DatabaseSchemaMetadata) (base.GetDatabaseMetadataFunc, base.ListDatabaseNamesFunc) {
	return func(_ context.Context, _, databaseName string) (string, *model.DatabaseMetadata, error) {
			for _, metadata := range databaseMetadata {
				if metadata.Name == databaseName {
					return databaseName, model.NewDatabaseMetadata(metadata, nil, nil, storepb.Engine_TIDB, false /* isObjectCaseSensitive */), nil
				}
			}
			return "", nil, errors.Errorf("database %q not found", databaseName)
		}, func(_ context.Context, _ string) ([]string, error) {
			names := make([]string, 0, len(databaseMetadata))
			for _, metadata := range databaseMetadata {
				names = append(names, metadata.Name)
			}
			return names, nil
		}
}

func querySpan(gCtx base.GetQuerySpanContext, statement base.Statement) (*base.QuerySpan, error) {
	spans, err := base.GetQuerySpan(context.Background(), gCtx, storepb.Engine_TIDB, []base.Statement{statement}, "db", "", false)
	if err != nil {
		return nil, err
	}
	return spans[0], nil
}

func TestGetQuerySpanSeam(t *testing.T) {
	metadata := []*metadatapb.DatabaseSchemaMetadata{
		{
			Name: "db",
			Schemas: []*metadatapb.SchemaMetadata{{
				Tables: []*metadatapb.TableMetadata{{
					Name:    "t1",
					Columns: []*metadatapb.ColumnMetadata{{Name: "a"}, {Name: "b"}},
				}},
			}},
		},
		{
			Name: "mysql",
			Schemas: []*metadatapb.SchemaMetadata{{
				Tables: []*metadatapb.TableMetadata{{Name: "user", Columns: []*metadatapb.ColumnMetadata{{Name: "user"}}}},
			}},
		},
	}
	getter, lister := buildMockDatabaseMetadataGetter(metadata)
	gCtx := base.GetQuerySpanContext{
		GetDatabaseMetadataFunc: getter,
		ListDatabaseNamesFunc:   lister,
	}

	span, err := querySpan(gCtx, base.Statement{Text: "SELECT a FROM t1 WHERE b = 1"})
	require.NoError(t, err)
	require.Equal(t, base.Select, span.Type)
	require.Nil(t, span.NotFoundError)
	require.Equal(t, []base.QuerySpanResult{{
		Name:          "a",
		SourceColumns: base.SourceColumnSet{{Database: "db", Table: "t1", Column: "a"}: true},
	}}, span.Results)

	_, err = querySpan(gCtx, base.Statement{Text: "SELECT * FROM t1, mysql.user"})
	require.ErrorIs(t, err, base.MixUserSystemTablesError)
}
