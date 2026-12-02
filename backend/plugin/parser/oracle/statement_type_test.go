package oracle

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestGetStatementTypesSeam(t *testing.T) {
	parsed, err := base.ParseStatements(storepb.Engine_ORACLE, "CREATE TABLE t (id NUMBER); INSERT INTO t VALUES (1); INSERT INTO t VALUES (2);")
	require.NoError(t, err)

	var asts []base.AST
	for _, stmt := range parsed {
		if stmt.AST != nil {
			asts = append(asts, stmt.AST)
		}
	}

	types, err := base.GetStatementTypes(storepb.Engine_ORACLE, asts)
	require.NoError(t, err)
	require.Equal(t, []storepb.StatementType{
		storepb.StatementType_CREATE_TABLE,
		storepb.StatementType_INSERT,
	}, types)

	_, err = base.GetStatementTypes(storepb.Engine_ORACLE, []base.AST{&fakeAST{}})
	require.ErrorContains(t, err, "expected an AST from an omni engine")
}
