package base

import (
	"testing"

	omnianalysis "github.com/bytebase/omni/analysis"
	"github.com/stretchr/testify/require"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// omniStatementTypesWithPosition maps omni's statement types onto storepb's by name.
func TestOmniStatementTypeNamesMatchStorepb(t *testing.T) {
	named := map[string]bool{}
	for t0 := omnianalysis.StatementTypeUnspecified; t0.String() != "STATEMENT_TYPE_UNSPECIFIED" || t0 == omnianalysis.StatementTypeUnspecified; t0++ {
		_, ok := storepb.StatementType_value[t0.String()]
		require.True(t, ok, "omni statement type %d is named %q, which storepb lacks", t0, t0.String())
		named[t0.String()] = true
	}
	for name := range storepb.StatementType_value {
		require.True(t, named[name], "omni has no statement type named %s", name)
	}
}
