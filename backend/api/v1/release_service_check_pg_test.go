package v1

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"

	// Blank import registers the PostgreSQL ParseStatements func used by base.ParseStatements.
	_ "github.com/bytebase/bytebase/backend/plugin/parser/pg"
)

// TestPostgresSDLGateAllowsDeclaredEnumType pins the enum round-trip: the pg SDL dump
// emits CREATE TYPE for enum types, so a database with an enum must pass the SDL check
// that dump feeds — the gate has to admit a classified CREATE_TYPE.
func TestPostgresSDLGateAllowsDeclaredEnumType(t *testing.T) {
	t.Parallel()
	sql := "CREATE TYPE public.mood AS ENUM ('sad', 'ok', 'happy');\n"
	stmts, err := base.ParseStatements(storepb.Engine_POSTGRES, sql)
	require.NoError(t, err)
	asts := base.ExtractASTs(stmts)

	got, err := getStatementTypesWithPositionsForEngine(storepb.Engine_POSTGRES, asts)
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Equal(t, storepb.StatementType_CREATE_TYPE, got[0].Type)
	require.True(t, isAllowedInSDL(storepb.Engine_POSTGRES, got[0].Type), "a declared enum type must pass the PostgreSQL SDL gate")

	require.False(t, isAllowedInSDL(storepb.Engine_POSTGRES, storepb.StatementType_DROP_TYPE), "DROP TYPE stays outside the SDL minimum")
	require.False(t, isAllowedInSDL(storepb.Engine_POSTGRES, storepb.StatementType_ALTER_TYPE), "ALTER TYPE stays outside the SDL minimum")
}
