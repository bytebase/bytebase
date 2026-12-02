package mssql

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
	dbMeta := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Name: "app",
		Schemas: []*metadatapb.SchemaMetadata{{
			Name: "dbo",
			Tables: []*metadatapb.TableMetadata{{
				Name:    "users",
				Columns: []*metadatapb.ColumnMetadata{{Name: "id", Type: "int"}, {Name: "name", Type: "nvarchar"}},
			}},
		}},
	}, nil, nil, storepb.Engine_MSSQL, false)
	gCtx := base.GetQuerySpanContext{
		InstanceID: "inst-1",
		ListDatabaseNamesFunc: func(context.Context, string) ([]string, error) {
			return []string{"app"}, nil
		},
		GetDatabaseMetadataFunc: func(_ context.Context, _, dbName string) (string, *model.DatabaseMetadata, error) {
			if dbName != "app" {
				return "", nil, nil
			}
			return dbName, dbMeta, nil
		},
	}
	querySpans := func(statements ...string) ([]*base.QuerySpan, error) {
		stmts := make([]base.Statement, 0, len(statements))
		for _, s := range statements {
			stmts = append(stmts, base.Statement{Text: s})
		}
		return base.GetQuerySpan(context.Background(), gCtx, storepb.Engine_MSSQL, stmts, "app", "dbo", true)
	}

	spans, err := querySpans("SELECT name FROM users WHERE id = 1;")
	require.NoError(t, err)
	require.Len(t, spans, 1)
	require.Equal(t, base.Select, spans[0].Type)
	require.Equal(t, base.SourceColumnSet{{Database: "app", Schema: "dbo", Table: "users", Column: "name"}: true}, spans[0].Results[0].SourceColumns)
	require.Equal(t, base.SourceColumnSet{{Database: "app", Schema: "dbo", Table: "users", Column: "id"}: true}, spans[0].PredicateColumns)

	// An omni TypeNotSupportedError comes back as base's.
	var typeErr *base.TypeNotSupportedError
	_, err = querySpans("SELECT * FROM CONTAINSTABLE(dbo.users, name, 'x');")
	require.ErrorAs(t, err, &typeErr)
	require.Equal(t, "*ast.FullTextTableRef", typeErr.Type)
}
