package mariadb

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
					return "", model.NewDatabaseMetadata(metadata, nil, nil, storepb.Engine_MARIADB, true /* isObjectCaseSensitive */), nil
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
	spans, err := base.GetQuerySpan(context.Background(), gCtx, storepb.Engine_MARIADB, []base.Statement{statement}, "db", "", false)
	if err != nil {
		return nil, err
	}
	return spans[0], nil
}

func TestGetQuerySpanSeam(t *testing.T) {
	metadata := &metadatapb.DatabaseSchemaMetadata{
		Name: "db",
		Schemas: []*metadatapb.SchemaMetadata{{
			Tables: []*metadatapb.TableMetadata{{
				Name:    "t1",
				Columns: []*metadatapb.ColumnMetadata{{Name: "a"}, {Name: "b"}},
			}},
		}},
	}
	getter, lister := buildMockDatabaseMetadataGetter([]*metadatapb.DatabaseSchemaMetadata{metadata})
	gCtx := base.GetQuerySpanContext{
		GetDatabaseMetadataFunc: getter,
		ListDatabaseNamesFunc:   lister,
	}

	// The last argument ignores identifier case.
	spans, err := base.GetQuerySpan(context.Background(), gCtx, storepb.Engine_MARIADB, []base.Statement{
		{Text: "SELECT T1.a FROM t1 WHERE T1.b = 1"},
	}, "db", "", true)
	require.NoError(t, err)
	require.Len(t, spans, 1)
	require.Equal(t, base.Select, spans[0].Type)
	require.Nil(t, spans[0].NotFoundError)
	require.Equal(t, []base.QuerySpanResult{{
		Name:          "a",
		SourceColumns: base.SourceColumnSet{{Database: "db", Table: "t1", Column: "a"}: true},
		IsPlainField:  true,
	}}, spans[0].Results)
	require.Equal(t, base.SourceColumnSet{{Database: "db", Table: "t1", Column: "b"}: true}, spans[0].PredicateColumns)

	_, err = querySpan(gCtx, base.Statement{Text: "SELECT * FROM t1, mysql.user"})
	require.ErrorIs(t, err, base.MixUserSystemTablesError)
}
