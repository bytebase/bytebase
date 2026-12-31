package cleaner

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSystemLogRetentionDays(t *testing.T) {
	t.Parallel()
	require.Equal(t, int32(90), NewDataCleaner(nil, nil, true).systemLogRetentionDays)
	require.Zero(t, NewDataCleaner(nil, nil, false).systemLogRetentionDays, "self-hosted follows each workspace's setting")
}
