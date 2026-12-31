package cleaner

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/store"
)

func TestSystemLogRetentionDays(t *testing.T) {
	t.Parallel()
	require.Equal(t, int32(90), NewDataCleaner(nil, nil, true).systemLogRetentionDays)
	require.Zero(t, NewDataCleaner(nil, nil, false).systemLogRetentionDays, "self-hosted follows each workspace's setting")
}

func TestCleanupKeepsAIUsageFor90Days(t *testing.T) {
	t.Parallel()
	db, s, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(t.Context(), `INSERT INTO workspace (resource_id) VALUES ('workspace-a')`)
	require.NoError(t, err)
	const retention = 90 * 24 * time.Hour
	for session, age := range map[string]time.Duration{"kept": retention - 2*time.Hour, "expired": retention + 2*time.Hour} {
		require.NoError(t, s.AddAIUsage(t.Context(), &store.AIRequestMessage{
			Workspace: "workspace-a",
			StartTime: time.Now().Add(-age),
			Session:   session,
		}))
	}

	NewDataCleaner(s, nil, false).cleanup(t.Context())

	var kept string
	require.NoError(t, db.QueryRowContext(t.Context(), `SELECT COALESCE(string_agg(session, ', '), '') FROM ai_usage`).Scan(&kept))
	require.Equal(t, "kept", kept)
}
