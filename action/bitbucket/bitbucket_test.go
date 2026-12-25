package bitbucket

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSendAnnotationsRespectsLimits(t *testing.T) {
	t.Parallel()

	tests := []struct {
		annotations int
		want        []int
	}{
		{annotations: 0},
		{annotations: 1, want: []int{1}},
		{annotations: 100, want: []int{100}},
		{annotations: 101, want: []int{100, 1}},
		{annotations: 1001, want: []int{100, 100, 100, 100, 100, 100, 100, 100, 100, 100}},
	}
	for _, tt := range tests {
		t.Run(strconv.Itoa(tt.annotations), func(t *testing.T) {
			t.Parallel()

			var got []int
			ids := map[string]bool{}
			server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				var batch []Annotation
				assert.NoError(t, json.NewDecoder(r.Body).Decode(&batch))
				got = append(got, len(batch))
				for _, annotation := range batch {
					ids[annotation.ExternalID] = true
				}
			}))
			defer server.Close()

			data := make([]Annotation, tt.annotations)
			for i := range data {
				data[i] = Annotation{ExternalID: strconv.Itoa(i), Severity: "LOW"}
			}
			if tt.annotations > 0 {
				data[tt.annotations-1].Severity = "HIGH"
			}
			require.NoError(t, sendAnnotations(server.Client(), server.URL, data))
			require.Equal(t, tt.want, got)
			require.Len(t, ids, min(tt.annotations, maxAnnotationsPerReport))
			if tt.annotations > 0 {
				require.True(t, ids[strconv.Itoa(tt.annotations-1)], "the error is annotated")
			}
		})
	}
}
