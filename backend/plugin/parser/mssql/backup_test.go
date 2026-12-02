package mssql

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/parser/base"
)

func TestTransformDMLToSelectSeam(t *testing.T) {
	sql := "\nUSE APP;\nUPDATE dbo.users SET name = 'bob' WHERE id = 1;"

	backups, err := base.TransformDMLToSelect(context.Background(), storepb.Engine_MSSQL, base.TransformContext{}, sql, "app", "backup_db", "bb_")
	require.NoError(t, err)
	require.Len(t, backups, 1)
	require.Equal(t, &storepb.Position{Line: 3, Column: 0}, backups[0].StartPosition)
	require.Equal(t, &storepb.Position{Line: 3, Column: 46}, backups[0].EndPosition)

	// A case-sensitive server collation reaches omni, which then refuses USE APP for database "app".
	_, err = base.TransformDMLToSelect(context.Background(), storepb.Engine_MSSQL, base.TransformContext{CaseSensitiveDatabaseNames: true}, sql, "app", "backup_db", "bb_")
	require.ErrorContains(t, err, "USE APP")
}
