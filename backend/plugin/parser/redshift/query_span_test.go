package redshift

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
		Name: "db",
		Schemas: []*metadatapb.SchemaMetadata{{
			Name:   "public",
			Tables: []*metadatapb.TableMetadata{{Name: "orders", Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "int"}}}},
			Functions: []*metadatapb.FunctionMetadata{{
				Name:       "unsupported_fn",
				Definition: "CREATE FUNCTION public.unsupported_fn() RETURNS int STABLE AS $$ BEGIN RETURN 1; END; $$ LANGUAGE plpgsql;",
				Signature:  "unsupported_fn()",
			}},
		}},
	}, nil, nil, storepb.Engine_REDSHIFT, true)
	gCtx := base.GetQuerySpanContext{
		GetDatabaseMetadataFunc: func(_ context.Context, _, name string) (string, *model.DatabaseMetadata, error) {
			return name, db, nil
		},
		ListDatabaseNamesFunc: func(context.Context, string) ([]string, error) { return []string{"db"}, nil },
	}
	querySpan := func(stmt base.Statement) (*base.QuerySpan, error) {
		spans, err := base.GetQuerySpan(context.Background(), gCtx, storepb.Engine_REDSHIFT, []base.Statement{stmt}, "db", "public", false)
		if err != nil {
			return nil, err
		}
		return spans[0], nil
	}

	span, err := querySpan(base.Statement{Text: "SELECT id FROM orders"})
	require.NoError(t, err)
	require.Equal(t, base.Select, span.Type)
	require.Equal(t, []base.QuerySpanResult{{
		Name:          "id",
		SourceColumns: base.SourceColumnSet{{Database: "db", Schema: "public", Table: "orders", Column: "id"}: true},
		IsPlainField:  true,
	}}, span.Results)

	// An omni FunctionNotSupportedError comes back as base's.
	span, err = querySpan(base.Statement{Text: "SELECT unsupported_fn()"})
	require.NoError(t, err)
	var unsupported *base.FunctionNotSupportedError
	require.ErrorAs(t, span.FunctionNotSupportedError, &unsupported)

	// A syntax error is placed by the statement's start in the script.
	_, err = querySpan(base.Statement{Text: "SELECT * FORM orders;", Start: &storepb.Position{Line: 7, Column: 1}})
	var syntaxErr *base.SyntaxError
	require.ErrorAs(t, err, &syntaxErr)
	require.Equal(t, int32(7), syntaxErr.Position.Line)
}
