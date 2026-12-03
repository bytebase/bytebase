package ghost

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

// frontendFlagManifestPath is the gh-ost flag manifest the "Configure" UI builds
// its parameter list from (frontend/src/components/ghost/constants.ts
// imports it). The path is relative to this package directory, where `go test`
// runs.
const frontendFlagManifestPath = "../../../frontend/src/components/ghost/flags.json"

// TestFrontendFlagManifestInSync fails if the frontend gh-ost flag manifest
// drifts from the backend allowlist/defaults, so a flag added, removed, or
// re-defaulted on one side cannot silently diverge from the other.
func TestFrontendFlagManifestInSync(t *testing.T) {
	data, err := os.ReadFile(frontendFlagManifestPath)
	require.NoErrorf(t, err, "read frontend flag manifest %s", frontendFlagManifestPath)

	var manifest []struct {
		Key     string `json:"key"`
		Type    string `json:"type"`
		Default string `json:"default"`
	}
	require.NoErrorf(t, json.Unmarshal(data, &manifest), "parse %s", frontendFlagManifestPath)

	// 1. The manifest's key set must match the backend allowlist exactly.
	manifestKeys := make(map[string]bool, len(manifest))
	for _, f := range manifest {
		require.Falsef(t, manifestKeys[f.Key], "duplicate flag %q in manifest", f.Key)
		manifestKeys[f.Key] = true
	}
	for _, flag := range supportedFlags {
		require.Truef(t, manifestKeys[flag.name], "backend flag %q is missing from the frontend manifest — add it so the Configure UI exposes it", flag.name)
	}
	require.Len(t, manifestKeys, len(supportedFlags), "the frontend manifest has a flag the backend would reject")

	// 2. Defaults the backend applies must match what the UI shows. Flags left at
	// gh-ost's own default (e.g. max-load, the *-rbr toggles) are not checked.
	for _, f := range manifest {
		if want, ok := defaultFlags[f.Key]; ok {
			require.Equalf(t, want, f.Default, "default for flag %q drifted from backend defaultFlags", f.Key)
		}
	}
}
