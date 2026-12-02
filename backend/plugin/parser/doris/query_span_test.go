package doris

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func querySpan(gCtx base.GetQuerySpanContext, statement base.Statement, database string, ignoreCaseSensitive bool) (*base.QuerySpan, error) {
	spans, err := base.GetQuerySpan(context.Background(), gCtx, storepb.Engine_DORIS, []base.Statement{statement}, database, "", ignoreCaseSensitive)
	if err != nil {
		return nil, err
	}
	return spans[0], nil
}

func TestGetQuerySpanSeam(t *testing.T) {
	spans, err := base.GetQuerySpan(context.Background(), base.GetQuerySpanContext{}, storepb.Engine_DORIS, []base.Statement{
		{Text: "SELECT id FROM users"},
	}, "testdb", "", false)
	require.NoError(t, err)
	require.Len(t, spans, 1)
	require.Equal(t, base.Select, spans[0].Type)
	require.Equal(t, base.SourceColumnSet{{Database: "testdb", Table: "users"}: true}, spans[0].SourceColumns)

	// Upper-case MYSQL names the system database only when case is ignored.
	span, err := querySpan(base.GetQuerySpanContext{}, base.Statement{Text: "SELECT * FROM MYSQL.user"}, "testdb", true)
	require.NoError(t, err)
	require.Equal(t, base.SelectInfoSchema, span.Type)

	_, err = querySpan(base.GetQuerySpanContext{}, base.Statement{Text: "SELECT * FROM users JOIN information_schema.tables"}, "testdb", false)
	require.ErrorIs(t, err, base.MixUserSystemTablesError)

	// A syntax error is placed relative to the statement's start in the script.
	_, err = querySpan(base.GetQuerySpanContext{}, base.Statement{
		Text:  "SELECT a FROM secret xx yy zz",
		Start: &storepb.Position{Line: 4, Column: 1},
	}, "testdb", false)
	var syntaxErr *base.SyntaxError
	require.ErrorAs(t, err, &syntaxErr)
	require.Equal(t, int32(4), syntaxErr.Position.Line)
}
