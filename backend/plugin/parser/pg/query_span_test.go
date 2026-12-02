package pg

import (
	"context"
	"errors"
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
	"github.com/bytebase/bytebase/backend/store/model"
)

func buildSeamMetadataGetter(metas ...*metadatapb.DatabaseSchemaMetadata) base.GetDatabaseMetadataFunc {
	return func(_ context.Context, _, databaseName string) (string, *model.DatabaseMetadata, error) {
		for _, m := range metas {
			if m.Name == databaseName {
				return databaseName, model.NewDatabaseMetadata(m, nil, nil, storepb.Engine_POSTGRES, true), nil
			}
		}
		return "", nil, nil
	}
}

func querySpanError(gCtx base.GetQuerySpanContext, statement, database string) error {
	_, err := base.GetQuerySpan(context.Background(), gCtx, storepb.Engine_POSTGRES, []base.Statement{{Text: statement}}, database, "", false)
	return err
}

func TestGetQuerySpanSeam(t *testing.T) {
	meta := &metadatapb.DatabaseSchemaMetadata{
		Name: "db",
		Schemas: []*metadatapb.SchemaMetadata{
			{
				Name: "app",
				Tables: []*metadatapb.TableMetadata{{
					Name:    "t",
					Columns: []*metadatapb.ColumnMetadata{{Name: "email", Type: "text"}},
				}},
			},
			{
				Name:   "public",
				Tables: []*metadatapb.TableMetadata{{Name: "t", Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "int4"}}}},
			},
		},
	}
	gCtx := base.GetQuerySpanContext{
		InstanceID:              "inst",
		GetDatabaseMetadataFunc: buildSeamMetadataGetter(meta),
	}

	spans, err := base.GetQuerySpan(context.Background(), gCtx, storepb.Engine_POSTGRES, []base.Statement{{Text: "SELECT email FROM t WHERE email = 'a'"}}, "db", "app", false)
	require.NoError(t, err)
	require.Len(t, spans, 1)
	require.Equal(t, base.Select, spans[0].Type)
	require.Equal(t, base.SourceColumnSet{{Database: "db", Schema: "app", Table: "t", Column: "email"}: true}, spans[0].Results[0].SourceColumns)
	require.Equal(t, base.SourceColumnSet{{Database: "db", Schema: "app", Table: "t", Column: "email"}: true}, spans[0].PredicateColumns)

	// The SQL editor refuses a query mixing user and system tables by this error.
	err = querySpanError(gCtx, "SELECT * FROM public.t, pg_catalog.pg_class", "db")
	require.ErrorIs(t, err, base.MixUserSystemTablesError)

	// The metadata getter's three failure shapes; every engine shares this catalog wiring.
	err = querySpanError(base.GetQuerySpanContext{}, "SELECT 1", "db")
	require.ErrorContains(t, err, "cannot look databases up")

	err = querySpanError(gCtx, "SELECT 1", "unsynced")
	require.ErrorContains(t, err, `database metadata for database "unsynced" not found`)

	errCtx := base.GetQuerySpanContext{
		GetDatabaseMetadataFunc: func(context.Context, string, string) (string, *model.DatabaseMetadata, error) {
			return "", nil, errors.New("boom")
		},
	}
	err = querySpanError(errCtx, "SELECT 1", "db")
	require.ErrorContains(t, err, "boom")
}

// Masking follows a view's column to the table column a rule names.
func TestGetQuerySpanThroughView(t *testing.T) {
	meta := &metadatapb.DatabaseSchemaMetadata{
		Name: "db",
		Schemas: []*metadatapb.SchemaMetadata{{
			Name:   "public",
			Tables: []*metadatapb.TableMetadata{{Name: "t", Columns: []*metadatapb.ColumnMetadata{{Name: "ssn", Type: "text"}}}},
			Views:  []*metadatapb.ViewMetadata{{Name: "v", Definition: "SELECT ssn AS s FROM public.t", Columns: []*metadatapb.ColumnMetadata{{Name: "s", Type: "text"}}}},
		}},
	}
	spans, err := base.GetQuerySpan(context.Background(), base.GetQuerySpanContext{InstanceID: "inst", GetDatabaseMetadataFunc: buildSeamMetadataGetter(meta)}, storepb.Engine_POSTGRES, []base.Statement{{Text: "SELECT s FROM v WHERE s = 'a'"}}, "db", "", false)
	require.NoError(t, err)
	want := base.SourceColumnSet{{Database: "db", Schema: "public", Table: "v", Column: "s"}: true, {Database: "db", Schema: "public", Table: "t", Column: "ssn"}: true}
	require.Equal(t, want, spans[0].Results[0].SourceColumns)
	require.Equal(t, want, spans[0].PredicateColumns)
}
