package cockroachdb

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
	"github.com/bytebase/bytebase/backend/store/model"
)

func TestGetQuerySpanSeam(t *testing.T) {
	gCtx := base.GetQuerySpanContext{
		GetDatabaseMetadataFunc: func(context.Context, string, string) (string, *model.DatabaseMetadata, error) {
			return "db", databaseMetadata(), nil
		},
	}
	// A view's column also names the table column behind it.
	spans, err := base.GetQuerySpan(context.Background(), gCtx, storepb.Engine_COCKROACHDB, []base.Statement{{Text: "SELECT ssn FROM v"}}, "db", "", false)
	require.NoError(t, err)
	require.Equal(t, base.SourceColumnSet{
		{Database: "db", Schema: "public", Table: "v", Column: "ssn"}: true,
		{Database: "db", Schema: "public", Table: "t", Column: "ssn"}: true,
	}, spans[0].Results[0].SourceColumns)
}
