package store

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMetadataDBConnectionCloseRunsCleanup(t *testing.T) {
	t.Parallel()
	cleanupCalls := 0
	conn := &metadataDBConnection{
		cleanup: func() error {
			cleanupCalls++
			return nil
		},
	}

	err := closeMetadataDBConnection(conn)

	require.NoError(t, err)
	require.Equal(t, 1, cleanupCalls)
}

func TestMetadataDBConnectionCloseReturnsCleanupError(t *testing.T) {
	t.Parallel()
	conn := &metadataDBConnection{
		cleanup: func() error {
			return errors.New("cleanup failed")
		},
	}

	err := closeMetadataDBConnection(conn)

	require.ErrorContains(t, err, "cleanup failed")
}
