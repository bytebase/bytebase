package starrocks

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func querySpan(gCtx base.GetQuerySpanContext, statement base.Statement, database string, ignoreCaseSensitive bool) (*base.QuerySpan, error) {
	spans, err := base.GetQuerySpan(context.Background(), gCtx, storepb.Engine_STARROCKS, []base.Statement{statement}, database, "", ignoreCaseSensitive)
	if err != nil {
		return nil, err
	}
	return spans[0], nil
}

func TestGetQuerySpanSeam(t *testing.T) {
	spans, err := base.GetQuerySpan(context.Background(), base.GetQuerySpanContext{}, storepb.Engine_STARROCKS, []base.Statement{
		{Text: "SELECT id FROM users"},
	}, "testdb", "", false)
	require.NoError(t, err)
	require.Len(t, spans, 1)
	require.Equal(t, base.Select, spans[0].Type)
	require.Equal(t, base.SourceColumnSet{{Database: "testdb", Table: "users"}: true}, spans[0].SourceColumns)

	// Upper-case SYS names the system database only when case is ignored.
	span, err := querySpan(base.GetQuerySpanContext{}, base.Statement{Text: "SELECT * FROM SYS.grants_to_roles"}, "testdb", true)
	require.NoError(t, err)
	require.Equal(t, base.SelectInfoSchema, span.Type)

	_, err = querySpan(base.GetQuerySpanContext{}, base.Statement{Text: "SELECT * FROM _statistics_.column_statistics JOIN users"}, "testdb", true)
	require.ErrorIs(t, err, base.MixUserSystemTablesError)
}
