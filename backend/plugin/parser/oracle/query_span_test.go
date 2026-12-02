package oracle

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

func strPtr(s string) *string { return &s }

func TestGetQuerySpanSeam(t *testing.T) {
	localDB := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Name: "APP",
		Schemas: []*metadatapb.SchemaMetadata{{
			Tables: []*metadatapb.TableMetadata{{Name: "EMP", Columns: []*metadatapb.ColumnMetadata{{Name: "ID", Type: "NUMBER"}}}},
		}},
		LinkedDatabases: []*metadatapb.LinkedDatabaseMetadata{{Name: "REMOTE_LINK", Username: "REMOTE_APP"}},
	}, nil, nil, storepb.Engine_ORACLE, false)
	remoteDB := model.NewDatabaseMetadata(&metadatapb.DatabaseSchemaMetadata{
		Name: "REMOTE_APP",
		Schemas: []*metadatapb.SchemaMetadata{{
			Tables: []*metadatapb.TableMetadata{{Name: "DEPT", Columns: []*metadatapb.ColumnMetadata{{Name: "NAME", Type: "VARCHAR2"}}}},
		}},
	}, nil, nil, storepb.Engine_ORACLE, false)

	gCtx := base.GetQuerySpanContext{
		InstanceID: "inst-local",
		GetDatabaseMetadataFunc: func(_ context.Context, _, dbName string) (string, *model.DatabaseMetadata, error) {
			switch dbName {
			case "APP":
				return dbName, localDB, nil
			case "MISSING":
				return "", nil, &base.ResourceNotFoundError{Err: errors.New("db missing"), Database: strPtr("MISSING")}
			default:
				return "", nil, nil
			}
		},
		GetLinkedDatabaseMetadataFunc: func(_ context.Context, _, link, _ string) (string, string, *model.DatabaseMetadata, error) {
			if link == "REMOTE_LINK" {
				return "inst-remote", "REMOTE_APP", remoteDB, nil
			}
			return "", "", nil, nil
		},
	}
	querySpan := func(text string) *base.QuerySpan {
		spans, err := base.GetQuerySpan(context.Background(), gCtx, storepb.Engine_ORACLE, []base.Statement{{Text: text}}, "APP", "", false)
		require.NoError(t, err)
		require.Len(t, spans, 1)
		return spans[0]
	}

	span := querySpan("SELECT id FROM emp")
	require.Equal(t, base.Select, span.Type)
	require.Equal(t, base.SourceColumnSet{{Database: "APP", Table: "EMP", Column: "ID"}: true}, span.Results[0].SourceColumns)

	// A database link resolves through the linked-database getter.
	span = querySpan("SELECT name FROM dept@remote_link")
	require.Equal(t, base.SourceColumnSet{{Instance: "inst-remote", Server: "REMOTE_LINK", Database: "REMOTE_APP", Table: "DEPT"}: true}, span.SourceColumns)

	// The getter's ResourceNotFoundError comes back as the span's own.
	span = querySpan("SELECT id FROM missing.t")
	var notFoundErr *base.ResourceNotFoundError
	require.ErrorAs(t, span.NotFoundError, &notFoundErr)
	require.Equal(t, strPtr("MISSING"), notFoundErr.Database)
}
