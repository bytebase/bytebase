package github

import (
	"io"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// Not parallel: it replaces os.Stdout.
func TestWriteAnnotationsEscapes(t *testing.T) {
	r, w, err := os.Pipe()
	require.NoError(t, err)
	stdout := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = stdout }()

	err = writeAnnotations(&v1pb.CheckReleaseResponse{
		Results: []*v1pb.CheckReleaseResponse_CheckResult{{
			File:   "migrations/100%,b.sql",
			Target: "instances/prod/databases/hr",
			Advices: []*v1pb.Advice{{
				Status:        v1pb.Advice_ERROR,
				Code:          201,
				Title:         "Syntax error: line 2,\ncolumn 1",
				Content:       "unexpected token at 100%\n::warning::related text",
				StartPosition: &v1pb.Position{Line: 2},
			}},
		}},
	})
	require.NoError(t, w.Close())
	require.NoError(t, err)

	got, err := io.ReadAll(r)
	require.NoError(t, err)
	require.Equal(t, "::error  file=migrations/100%25%2Cb.sql,line=2,title=Syntax error%3A line 2%2C%0Acolumn 1 (201)"+
		"::unexpected token at 100%25%0A::warning::related text. Targets: instances/prod/databases/hr"+
		"  https://docs.bytebase.com/sql-review/error-codes#201\n", string(got))
}
