package store_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/store"
)

func TestSheetFullCacheWithoutEnableCache(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, s, _ := testcontainer.NewMetadataDBWithCache(t, false)
	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('default');
		INSERT INTO project (resource_id, workspace, name) VALUES
			('project-a', 'default', 'Project A'),
			('project-b', 'default', 'Project B');
	`)
	require.NoError(t, err)

	const statement = "SELECT 1;"
	sheets, err := s.CreateSheets(ctx, "project-a", &store.SheetMessage{Statement: statement})
	require.NoError(t, err)
	sha256Hex := sheets[0].Sha256

	first, err := s.GetSheetFull(ctx, sha256Hex)
	require.NoError(t, err)
	require.NotNil(t, first)
	require.Equal(t, statement, first.Statement)

	// Production never rewrites a blob; doing it here tells a cache hit from a query.
	_, err = db.ExecContext(ctx, `UPDATE sheet_blob SET content = 'from database' WHERE sha256 = decode($1, 'hex')`, sha256Hex)
	require.NoError(t, err)

	second, err := s.GetSheetFull(ctx, sha256Hex)
	require.NoError(t, err)
	require.NotNil(t, second)
	require.Equal(t, statement, second.Statement)

	granted, err := s.GetSheetForProject(ctx, "project-a", sha256Hex, true)
	require.NoError(t, err)
	require.NotNil(t, granted)
	require.Equal(t, statement, granted.Statement)

	denied, err := s.GetSheetForProject(ctx, "project-b", sha256Hex, true)
	require.NoError(t, err)
	require.Nil(t, denied)
}
