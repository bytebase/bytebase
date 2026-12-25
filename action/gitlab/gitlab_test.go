package gitlab

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

func TestCodeQualityFingerprints(t *testing.T) {
	t.Chdir(t.TempDir())

	advice := func(line int32, title, content string) *v1pb.Advice {
		return &v1pb.Advice{
			Status:        v1pb.Advice_WARNING,
			Code:          402,
			Title:         title,
			Content:       content,
			StartPosition: &v1pb.Position{Line: line},
		}
	}
	require.NoError(t, WriteReleaseCheckToCodeQualityJSON(&v1pb.CheckReleaseResponse{
		Results: []*v1pb.CheckReleaseResponse_CheckResult{
			{File: "1.sql", Target: "instances/i/databases/a", Advices: []*v1pb.Advice{
				advice(1, "column.no-null", "column a is nullable"),
				advice(1, "column.no-null", "column b is nullable"),
				advice(1, "table.require-pk", "column a is nullable"),
				advice(2, "column.no-null", "column a is nullable"),
			}},
			{File: "2.sql", Target: "instances/i/databases/a", Advices: []*v1pb.Advice{
				advice(1, "column.no-null", "column a is nullable"),
			}},
			// The same finding on another target stays one entry.
			{File: "1.sql", Target: "instances/i/databases/b", Advices: []*v1pb.Advice{
				advice(1, "column.no-null", "column a is nullable"),
			}},
		},
	}))

	data, err := os.ReadFile("bytebase_codequality.json")
	require.NoError(t, err)
	var findings []Finding
	require.NoError(t, json.Unmarshal(data, &findings))
	require.Len(t, findings, 7)
	fingerprints := map[string]bool{}
	for _, finding := range findings[:6] {
		fingerprints[finding.Fingerprint] = true
	}
	require.Len(t, fingerprints, 6)
	require.Equal(t, findings[1].Fingerprint, findings[6].Fingerprint)
}
