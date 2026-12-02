package base

import (
	"math"

	omnianalysis "github.com/bytebase/omni/analysis"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// StorePosition is an omni position as Bytebase stores and reports it.
func StorePosition(p omnianalysis.Position) *storepb.Position {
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
