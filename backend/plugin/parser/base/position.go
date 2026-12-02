package base

import (
	"math"

	omnianalysis "github.com/bytebase/omni/analysis"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// ByteOffsetToRunePosition converts a 0-based byte offset in sql to a 1-based line and rune-column Position.
func ByteOffsetToRunePosition(sql string, byteOffset int) *storepb.Position {
	return omniPosition(omnianalysis.PositionAt(sql, byteOffset))
}

func omniPosition(p omnianalysis.Position) *storepb.Position {
	return &storepb.Position{Line: safeIntToInt32(p.Line), Column: safeIntToInt32(p.Column)}
}

func safeIntToInt32(v int) int32 {
	if v > math.MaxInt32 {
		return math.MaxInt32
	}
	if v < math.MinInt32 {
		return math.MinInt32
	}
	return int32(v)
}

// LinePosition returns a 1-based Position for line, clamping non-positive lines to 1.
func LinePosition(line int) *storepb.Position {
	return &storepb.Position{
		Line: safeIntToInt32(max(line, 1)),
	}
}
