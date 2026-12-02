package mssql

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestGetStatementTypesSeam(t *testing.T) {
	parsed, err := base.ParseStatements(storepb.Engine_MSSQL, "CREATE TABLE dbo.t (id INT); INSERT INTO dbo.t VALUES (1); INSERT INTO dbo.t VALUES (2);")
	require.NoError(t, err)

	types, err := base.GetStatementTypes(storepb.Engine_MSSQL, base.ExtractASTs(parsed))
	require.NoError(t, err)
	require.Equal(t, []storepb.StatementType{
		storepb.StatementType_CREATE_TABLE,
		storepb.StatementType_INSERT,
	}, types)
}
