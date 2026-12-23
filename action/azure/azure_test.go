package azure

import (
	"io"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

func TestLoggingReleaseChecksPrintsOnlyProblems(t *testing.T) {
	resp := &v1pb.CheckReleaseResponse{Results: []*v1pb.CheckReleaseResponse_CheckResult{{
		File:   "001.sql",
		Target: "instances/crdb/databases/app",
		Advices: []*v1pb.Advice{
			{Status: v1pb.Advice_WARNING, Code: 218, Title: "estimate incomplete"},
			{Status: v1pb.Advice_SUCCESS, Code: 3, Title: "SQL review is not supported for COCKROACHDB"},
		},
	}}}

	out := captureStdout(t, func() { LoggingReleaseChecks(resp) })

	require.Contains(t, out, "has 1 advices")
	require.Contains(t, out, "(WARNING) Code 218")
	require.NotContains(t, out, "SUCCESS")
	require.NotContains(t, out, "not supported")
}

func captureStdout(t *testing.T, run func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	require.NoError(t, err)
	stdout := os.Stdout
	os.Stdout = w
	run()
	os.Stdout = stdout
	require.NoError(t, w.Close())
	out, err := io.ReadAll(r)
	require.NoError(t, err)
	return string(out)
}
