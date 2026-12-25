package github

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

func TestUpsertCommentFindsCommentOnLaterPage(t *testing.T) {
	t.Parallel()

	for _, before := range []int{0, 30, 99, 100, 250} {
		t.Run(strconv.Itoa(before), func(t *testing.T) {
			t.Parallel()

			comments := make([]comment, before+1)
			for i := range comments {
				comments[i].ID = int64(i + 1)
			}
			comments[before].Body = commentHeader + "\nold"
			comments[before].User.ID = githubActionUserID

			var written []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					written = append(written, r.Method+" "+r.URL.Path)
					return
				}
				// GitHub's defaults when a parameter is missing.
				perPage, page := 30, 1
				if v, err := strconv.Atoi(r.URL.Query().Get("per_page")); err == nil {
					perPage = v
				}
				if v, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil {
					page = v
				}
				start := min((page-1)*perPage, len(comments))
				end := min(start+perPage, len(comments))
				assert.NoError(t, json.NewEncoder(w).Encode(comments[start:end]))
			}))
			defer server.Close()

			eventPath := filepath.Join(t.TempDir(), "event.json")
			require.NoError(t, os.WriteFile(eventPath, []byte(`{"number": 7}`), 0600))
			require.NoError(t, upsertComment(&v1pb.CheckReleaseResponse{}, &githubEnv{
				APIUrl:    server.URL,
				Repo:      "o/r",
				Token:     "token",
				EventName: "pull_request",
				EventPath: eventPath,
			}))
			require.Equal(t, []string{"PATCH /repos/o/r/issues/comments/" + strconv.Itoa(before+1)}, written)
		})
	}
}
