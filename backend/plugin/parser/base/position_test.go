package base

import (
	"testing"

	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

func TestLinePosition(t *testing.T) {
	require.Equal(t, &storepb.Position{Line: 1}, LinePosition(-3))
	require.Equal(t, &storepb.Position{Line: 1}, LinePosition(0))
	require.Equal(t, &storepb.Position{Line: 7}, LinePosition(7))
}
