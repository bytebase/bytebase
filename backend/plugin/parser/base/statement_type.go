package base

import (
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// StatementTypeWithPosition pairs a classified statement type with its 1-based end line and SQL text.
type StatementTypeWithPosition struct {
	Type storepb.StatementType
	Line int
	Text string
}

// uniqueStatementTypes returns each type once, in the order it first appears.
func uniqueStatementTypes(items []StatementTypeWithPosition) []storepb.StatementType {
	seen := make(map[storepb.StatementType]bool, len(items))
	var types []storepb.StatementType
	for _, item := range items {
		if !seen[item.Type] {
			seen[item.Type] = true
			types = append(types, item.Type)
		}
	}
	return types
}
