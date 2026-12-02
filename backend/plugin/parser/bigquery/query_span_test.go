package bigquery

import (
	"context"
	"testing"

	metadatapb "github.com/bytebase/omni/metadata"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func querySpan(gCtx base.GetQuerySpanContext, statement string) (*base.QuerySpan, error) {
	spans, err := base.GetQuerySpan(context.Background(), gCtx, storepb.Engine_BIGQUERY, []base.Statement{{Text: statement}}, "ds1", "", false)
	if err != nil {
		return nil, err
	}
	return spans[0], nil
}

// A column read through views carries every column it comes from, so the
// masker finds the table column's semantic type.
func TestGetQuerySpanSeam(t *testing.T) {
	metadata := &metadatapb.DatabaseSchemaMetadata{
		Name: "ds1",
		Schemas: []*metadatapb.SchemaMetadata{{
			Tables: []*metadatapb.TableMetadata{
				{Name: "users", Columns: []*metadatapb.ColumnMetadata{{Name: "id"}, {Name: "email"}}},
			},
			Views: []*metadatapb.ViewMetadata{
				{
					Name:       "contacts",
					Definition: "SELECT u.id, u.email AS mail FROM ds1.users AS u",
					Columns:    []*metadatapb.ColumnMetadata{{Name: "id"}, {Name: "mail"}},
				},
				{
					Name:       "loud_contacts",
					Definition: "SELECT UPPER(c.mail) AS shout FROM ds1.contacts AS c",
					Columns:    []*metadatapb.ColumnMetadata{{Name: "shout"}},
				},
			},
		}},
	}
	getter, lister := buildMockDatabaseMetadataGetter(storepb.Engine_BIGQUERY, []*metadatapb.DatabaseSchemaMetadata{metadata})
	gCtx := base.GetQuerySpanContext{
		GetDatabaseMetadataFunc: getter,
		ListDatabaseNamesFunc:   lister,
	}

	span, err := querySpan(gCtx, "SELECT shout FROM loud_contacts")
	require.NoError(t, err)
	require.Equal(t, base.Select, span.Type)
	require.Equal(t, []string{"contacts.mail", "loud_contacts.shout", "users.email"}, sourcesOf(span.Results[0]))

	_, err = querySpan(gCtx, "SELECT * FROM users JOIN INFORMATION_SCHEMA.TABLES ON TRUE")
	require.ErrorIs(t, err, base.MixUserSystemTablesError)
}
