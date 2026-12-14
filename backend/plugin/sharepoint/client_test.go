package sharepoint

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
)

const testAppID = "11111111-2222-3333-4444-555555555555"

func newTestClient(t *testing.T, handler http.Handler) (*graphClient, *[]time.Duration) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	var (
		mu    sync.Mutex
		waits []time.Duration
	)
	client := &graphClient{
		baseURL:    srv.URL,
		clientID:   testAppID,
		token:      func(context.Context) (string, error) { return "test-token", nil },
		httpClient: srv.Client(),
		chunkSize:  4,
		// Files larger than 4 bytes use upload sessions, and uploads run one
		// at a time so tests can assert their order.
		simpleUploadMaxSize:  4,
		maxConcurrentUploads: 1,
		maxAttempts:          3,
		reconcileGrace:       5 * time.Second,
		wait: func(_ context.Context, d time.Duration) error {
			mu.Lock()
			defer mu.Unlock()
			waits = append(waits, d)
			return nil
		},
	}
	return client, &waits
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeGraphError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{"code": code, "message": code}})
}

// resolveShareURL is the decoded form of the URL every resolve test asks for.
const resolveShareURL = "https://contoso.sharepoint.com/sites/finance/Shared Documents/My Exports/project a"

func resolveServer(t *testing.T, itemStatus int, item map[string]any) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer test-token", r.Header.Get("Authorization"))
		shareID := "u!" + base64.RawURLEncoding.EncodeToString([]byte(resolveShareURL))
		switch r.URL.Path {
		case "/shares/" + shareID + "/driveItem":
			require.Equal(t, "id,webUrl,folder,root,parentReference", r.URL.Query().Get("$select"))
			if itemStatus != http.StatusOK {
				writeGraphError(w, itemStatus, "accessDenied")
				return
			}
			writeJSON(w, http.StatusOK, item)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			writeGraphError(w, http.StatusNotFound, "itemNotFound")
		}
	})
}

func TestResolve(t *testing.T) {
	const canonical = "https://contoso.sharepoint.com/sites/finance/Shared%20Documents/My%20Exports/project%20a"
	parent := map[string]any{"driveId": "d1"}

	t.Run("library root", func(t *testing.T) {
		client, _ := newTestClient(t, resolveServer(t, http.StatusOK, map[string]any{
			"id": "root1", "name": "root", "webUrl": "https://contoso.sharepoint.com/sites/finance/Shared%20Documents",
			"folder": map[string]any{"childCount": 2}, "root": map[string]any{}, "parentReference": parent,
		}))
		loc, err := client.Resolve(context.Background(), canonical)
		require.NoError(t, err)
		require.Equal(t, &Location{DriveID: "d1", ItemID: "root1", WebURL: "https://contoso.sharepoint.com/sites/finance/Shared%20Documents", url: canonical}, loc)
	})

	t.Run("folder", func(t *testing.T) {
		client, _ := newTestClient(t, resolveServer(t, http.StatusOK, map[string]any{
			"id": "item1", "name": "project a", "webUrl": canonical, "folder": map[string]any{"childCount": 0}, "parentReference": parent,
		}))
		loc, err := client.Resolve(context.Background(), canonical)
		require.NoError(t, err)
		require.Equal(t, &Location{DriveID: "d1", ItemID: "item1", WebURL: canonical, url: canonical}, loc)
	})

	t.Run("file", func(t *testing.T) {
		client, _ := newTestClient(t, resolveServer(t, http.StatusOK, map[string]any{
			"id": "item1", "name": "project a", "file": map[string]any{}, "parentReference": parent,
		}))
		_, err := client.Resolve(context.Background(), canonical)
		require.ErrorIs(t, err, ErrNotFolder)
	})

	t.Run("forbidden", func(t *testing.T) {
		client, _ := newTestClient(t, resolveServer(t, http.StatusForbidden, nil))
		_, err := client.Resolve(context.Background(), canonical)
		require.ErrorIs(t, err, ErrNotFoundOrNoAccess)
	})

	t.Run("unauthorized", func(t *testing.T) {
		client, _ := newTestClient(t, resolveServer(t, http.StatusUnauthorized, nil))
		_, err := client.Resolve(context.Background(), canonical)
		require.ErrorIs(t, err, ErrCredential)
	})
}

type fakeFile struct {
	content []byte
	appID   string
}

type fakeSession struct {
	key  string
	data []byte
}

// fakeGraph serves a library root "dest" in drive "d1".
type fakeGraph struct {
	t  *testing.T
	mu sync.Mutex
	// folders holds the names of the folders under the destination.
	folders map[string]bool
	// files is keyed by "folderName/fileName".
	files         map[string]fakeFile
	sessions      map[string]*fakeSession
	sessionCount  int
	requestCount  int
	contentRanges []string
	// override handles a request instead of the fake when it returns true.
	override func(w http.ResponseWriter, r *http.Request) bool
	// dropUploadResponse stores the next chunk and then drops the connection.
	dropUploadResponse bool
	// commitThenFail makes the next PUT take effect and then answers it with
	// this status instead of the fake's response.
	commitThenFail int
}

func newFakeGraph(t *testing.T) *fakeGraph {
	return &fakeGraph{t: t, folders: map[string]bool{}, files: map[string]fakeFile{}, sessions: map[string]*fakeSession{}}
}

func (f *fakeGraph) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requestCount++
	if f.override != nil && f.override(w, r) {
		return
	}
	if f.commitThenFail != 0 && r.Method == http.MethodPut {
		status := f.commitThenFail
		f.commitThenFail = 0
		f.serve(httptest.NewRecorder(), r)
		writeGraphError(w, status, "generalException")
		return
	}
	f.serve(w, r)
}

func (f *fakeGraph) serve(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/upload/") {
		f.serveUpload(w, r)
		return
	}
	require.Equal(f.t, "Bearer test-token", r.Header.Get("Authorization"))
	// Files are addressed by path under the destination item "dest".
	rest, ok := strings.CutPrefix(r.URL.Path, "/drives/d1/items/dest:/")
	if !ok {
		writeGraphError(w, http.StatusNotFound, "itemNotFound")
		return
	}
	folderName, sub, ok := strings.Cut(rest, "/")
	if !ok {
		f.t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		writeGraphError(w, http.StatusBadRequest, "invalidRequest")
		return
	}
	switch {
	case r.Method == http.MethodPost && strings.HasSuffix(sub, ":/createUploadSession"):
		key := folderName + "/" + strings.TrimSuffix(sub, ":/createUploadSession")
		if _, exists := f.files[key]; exists {
			writeGraphError(w, http.StatusConflict, "nameAlreadyExists")
			return
		}
		f.folders[folderName] = true
		f.sessionCount++
		id := fmt.Sprint(f.sessionCount)
		f.sessions[id] = &fakeSession{key: key}
		writeJSON(w, http.StatusOK, map[string]any{"uploadUrl": "http://" + r.Host + "/upload/" + id + "?tempauth=secret"})
	case r.Method == http.MethodPut && strings.HasSuffix(sub, ":/content"):
		key := folderName + "/" + strings.TrimSuffix(sub, ":/content")
		if _, exists := f.files[key]; exists {
			writeGraphError(w, http.StatusConflict, "nameAlreadyExists")
			return
		}
		data, _ := io.ReadAll(r.Body)
		f.folders[folderName] = true
		f.files[key] = fakeFile{content: data, appID: testAppID}
		writeJSON(w, http.StatusCreated, map[string]any{"id": key})
	case r.Method == http.MethodGet:
		file, exists := f.files[folderName+"/"+sub]
		if !exists {
			writeGraphError(w, http.StatusNotFound, "itemNotFound")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"size":      len(file.content),
			"createdBy": map[string]any{"application": map[string]any{"id": file.appID}},
		})
	default:
		f.t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		writeGraphError(w, http.StatusBadRequest, "invalidRequest")
	}
}

func (f *fakeGraph) serveUpload(w http.ResponseWriter, r *http.Request) {
	require.Empty(f.t, r.Header.Get("Authorization"))
	session, ok := f.sessions[strings.TrimPrefix(r.URL.Path, "/upload/")]
	if !ok {
		writeGraphError(w, http.StatusNotFound, "itemNotFound")
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, map[string]any{"nextExpectedRanges": []string{fmt.Sprintf("%d-", len(session.data))}})
		return
	}
	contentRange := r.Header.Get("Content-Range")
	var start, end, total int64
	_, err := fmt.Sscanf(contentRange, "bytes %d-%d/%d", &start, &end, &total)
	require.NoError(f.t, err)
	data, err := io.ReadAll(r.Body)
	require.NoError(f.t, err)
	require.Len(f.t, data, int(end-start+1))
	if start != int64(len(session.data)) {
		writeGraphError(w, http.StatusRequestedRangeNotSatisfiable, "invalidRange")
		return
	}
	f.contentRanges = append(f.contentRanges, contentRange)
	session.data = append(session.data, data...)
	if f.dropUploadResponse {
		f.dropUploadResponse = false
		conn, _, err := w.(http.Hijacker).Hijack()
		require.NoError(f.t, err)
		_ = conn.Close()
		return
	}
	if int64(len(session.data)) < total {
		writeJSON(w, http.StatusAccepted, map[string]any{"nextExpectedRanges": []string{fmt.Sprintf("%d-", len(session.data))}})
		return
	}
	f.files[session.key] = fakeFile{content: session.data, appID: testAppID}
	writeJSON(w, http.StatusCreated, map[string]any{"id": session.key})
}

const testFolder = "20261022T010203Z alice@example.com db 42"

var (
	testLocation = &Location{DriveID: "d1", ItemID: "dest", WebURL: "https://sp/dest"}
	testFiles    = []File{
		{Name: "statement.sql", Content: []byte("SELECT 1;\n")},
		{Name: "result #1.csv", Content: []byte("a,b\n1,2\n")},
		{Name: "empty.json", Content: []byte{}},
	}
)

func requireUploaded(t *testing.T, fake *fakeGraph) {
	t.Helper()
	for _, file := range testFiles {
		got, ok := fake.files[testFolder+"/"+file.Name]
		require.True(t, ok, file.Name)
		require.Equal(t, string(file.Content), string(got.content))
	}
}

const testFolderURL = "https://sp/dest/20261022T010203Z%20alice@example.com%20db%2042"

func TestUpload(t *testing.T) {
	fake := newFakeGraph(t)
	client, waits := newTestClient(t, fake)
	folder, err := client.Upload(context.Background(), testLocation, testFolder, testFiles)
	require.NoError(t, err)
	require.Equal(t, &Folder{Name: testFolder, WebURL: testFolderURL}, folder)
	requireUploaded(t, fake)
	require.Equal(t, []string{
		"bytes 0-3/10", "bytes 4-7/10", "bytes 8-9/10",
		"bytes 0-3/8", "bytes 4-7/8",
	}, fake.contentRanges)
	require.Empty(t, *waits)

	// Retrying the same export reuses the folder and the uploaded files.
	folder, err = client.Upload(context.Background(), testLocation, testFolder, testFiles)
	require.NoError(t, err)
	require.Equal(t, &Folder{Name: testFolder, WebURL: testFolderURL}, folder)
	require.Len(t, fake.folders, 1)
	require.Equal(t, 2, fake.sessionCount)
}

func TestUploadFileConflict(t *testing.T) {
	files := []File{{Name: "result.csv", Content: []byte("a,b\n")}}
	tests := []struct {
		name     string
		existing fakeFile
		wantErr  string
	}{
		{name: "uploaded by this application", existing: fakeFile{content: []byte("x,y\n"), appID: testAppID}},
		{name: "different application", existing: fakeFile{content: []byte("a,b\n"), appID: "someone-else"}, wantErr: "a different file named"},
		{name: "different size", existing: fakeFile{content: []byte("a,b,c\n"), appID: testAppID}, wantErr: "a different file named"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeGraph(t)
			fake.folders[testFolder] = true
			fake.files[testFolder+"/result.csv"] = tc.existing
			client, _ := newTestClient(t, fake)
			_, err := client.Upload(context.Background(), testLocation, testFolder, files)
			require.Zero(t, fake.sessionCount)
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.wantErr)
			require.NotErrorIs(t, err, ErrUnconfirmed)
			require.NotErrorIs(t, err, ErrNothingUploaded)
		})
	}
}

func TestUploadHonorsRetryAfter(t *testing.T) {
	fake := newFakeGraph(t)
	throttled := false
	fake.override = func(w http.ResponseWriter, _ *http.Request) bool {
		if throttled {
			return false
		}
		throttled = true
		w.Header().Set("Retry-After", "2")
		writeGraphError(w, http.StatusTooManyRequests, "activityLimitReached")
		return true
	}
	client, waits := newTestClient(t, fake)
	_, err := client.Upload(context.Background(), testLocation, testFolder, testFiles)
	require.NoError(t, err)
	require.Equal(t, []time.Duration{2 * time.Second}, *waits)
	requireUploaded(t, fake)
}

func TestUploadResumesAfterLostChunkResponse(t *testing.T) {
	fake := newFakeGraph(t)
	fake.override = func(_ http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodPut && r.Header.Get("Content-Range") == "bytes 4-7/10" && len(fake.contentRanges) == 1 {
			fake.dropUploadResponse = true
		}
		return false
	}
	client, waits := newTestClient(t, fake)
	_, err := client.Upload(context.Background(), testLocation, testFolder, testFiles)
	require.NoError(t, err)
	requireUploaded(t, fake)
	require.Equal(t, []time.Duration{time.Second}, *waits)
}

func TestUploadRetriesServerErrorAfterCommittedWrite(t *testing.T) {
	for _, status := range []int{http.StatusInternalServerError, http.StatusBadGateway} {
		t.Run(fmt.Sprintf("%d simple upload", status), func(t *testing.T) {
			fake := newFakeGraph(t)
			fake.commitThenFail = status
			client, waits := newTestClient(t, fake)
			client.simpleUploadMaxSize = simpleUploadMaxSize
			_, err := client.Upload(context.Background(), testLocation, testFolder, testFiles)
			require.NoError(t, err)
			requireUploaded(t, fake)
			require.Zero(t, fake.sessionCount)
			require.Equal(t, []time.Duration{time.Second}, *waits)
		})
		t.Run(fmt.Sprintf("%d upload session chunk", status), func(t *testing.T) {
			fake := newFakeGraph(t)
			fake.commitThenFail = status
			client, waits := newTestClient(t, fake)
			_, err := client.Upload(context.Background(), testLocation, testFolder, testFiles)
			require.NoError(t, err)
			requireUploaded(t, fake)
			require.Equal(t, []string{
				"bytes 0-3/10", "bytes 4-7/10", "bytes 8-9/10",
				"bytes 0-3/8", "bytes 4-7/8",
			}, fake.contentRanges)
			require.Equal(t, []time.Duration{time.Second}, *waits)
		})
	}
}

func TestUploadUnconfirmed(t *testing.T) {
	for _, status := range []int{http.StatusInternalServerError, http.StatusBadGateway, http.StatusGatewayTimeout} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			fake := newFakeGraph(t)
			fake.override = func(w http.ResponseWriter, r *http.Request) bool {
				if !strings.HasPrefix(r.URL.Path, "/upload/") {
					return false
				}
				writeGraphError(w, status, "serverError")
				return true
			}
			client, waits := newTestClient(t, fake)
			_, err := client.Upload(context.Background(), testLocation, testFolder, testFiles)
			require.ErrorIs(t, err, ErrUnconfirmed)
			require.NotErrorIs(t, err, ErrNothingUploaded)
			require.ErrorContains(t, err, "statement.sql")
			require.NotContains(t, err.Error(), "tempauth")
			require.Equal(t, []time.Duration{time.Second, 2 * time.Second}, *waits)
		})
	}
}

func TestUploadForbiddenUploadsNothing(t *testing.T) {
	fake := newFakeGraph(t)
	fake.override = func(w http.ResponseWriter, _ *http.Request) bool {
		writeGraphError(w, http.StatusForbidden, "accessDenied")
		return true
	}
	client, _ := newTestClient(t, fake)
	client.maxConcurrentUploads = len(testFiles)
	_, err := client.Upload(context.Background(), testLocation, testFolder, testFiles)
	require.ErrorIs(t, err, ErrNotFoundOrNoAccess)
	require.ErrorIs(t, err, ErrNothingUploaded)
	require.Empty(t, fake.folders)
}

func TestUploadStorageFull(t *testing.T) {
	fake := newFakeGraph(t)
	fake.override = func(w http.ResponseWriter, _ *http.Request) bool {
		writeGraphError(w, http.StatusInsufficientStorage, "quotaLimitReached")
		return true
	}
	client, waits := newTestClient(t, fake)
	_, err := client.Upload(context.Background(), testLocation, testFolder, testFiles)
	require.ErrorIs(t, err, ErrStorageFull)
	require.ErrorIs(t, err, ErrNothingUploaded)
	require.ErrorContains(t, err, "quotaLimitReached")
	require.Empty(t, *waits)
}

func TestUploadRejectionDoesNotDenyAConcurrentUpload(t *testing.T) {
	files := []File{{Name: "a.sql", Content: []byte("a")}, {Name: "b.csv", Content: []byte("b")}}
	rejected := make(chan struct{})
	client, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "b.csv") {
			writeGraphError(w, http.StatusForbidden, "accessDenied")
			close(rejected)
			return
		}
		<-rejected
		writeJSON(w, http.StatusCreated, map[string]any{"id": "a"})
	}))
	client.simpleUploadMaxSize = simpleUploadMaxSize
	client.maxConcurrentUploads = len(files)
	_, err := client.Upload(context.Background(), testLocation, testFolder, files)
	require.ErrorIs(t, err, ErrNotFoundOrNoAccess)
	require.NotErrorIs(t, err, ErrNothingUploaded)
}

// recreatableDestination serves a destination URL that resolves to the item
// named by current, under drive d1. Only the item "dest" holds files.
type recreatableDestination struct {
	fake    *fakeGraph
	current string
	resolve int
}

func newRecreatableDestination(t *testing.T, current string) *recreatableDestination {
	d := &recreatableDestination{fake: newFakeGraph(t), current: current}
	d.fake.override = func(w http.ResponseWriter, r *http.Request) bool {
		if !strings.HasPrefix(r.URL.Path, "/shares/") {
			return false
		}
		d.resolve++
		if d.current == "" {
			writeGraphError(w, http.StatusForbidden, "accessDenied")
			return true
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"id": d.current, "webUrl": "https://sp/" + d.current, "folder": map[string]any{},
			"parentReference": map[string]any{"driveId": "d1"},
		})
		return true
	}
	return d
}

func TestResolveRecent(t *testing.T) {
	dest := newRecreatableDestination(t, "dest")
	client, _ := newTestClient(t, dest.fake)
	now := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
	client.now = func() time.Time { return now }
	ctx := context.Background()

	loc, err := client.ResolveRecent(ctx, resolveShareURL)
	require.NoError(t, err)
	require.Equal(t, "dest", loc.ItemID)
	_, err = client.ResolveRecent(ctx, resolveShareURL)
	require.NoError(t, err)
	require.Equal(t, 1, dest.resolve)

	// Resolve always asks Graph.
	_, err = client.Resolve(ctx, resolveShareURL)
	require.NoError(t, err)
	require.Equal(t, 2, dest.resolve)

	now = now.Add(recentResolveTTL)
	_, err = client.ResolveRecent(ctx, resolveShareURL)
	require.NoError(t, err)
	require.Equal(t, 3, dest.resolve)
}

func TestUploadResolvesReusedDestinationAgain(t *testing.T) {
	ctx := context.Background()
	t.Run("recreated destination receives the export", func(t *testing.T) {
		dest := newRecreatableDestination(t, "deleted")
		client, _ := newTestClient(t, dest.fake)
		_, err := client.ResolveRecent(ctx, resolveShareURL)
		require.NoError(t, err)
		dest.current = "dest"
		loc, err := client.ResolveRecent(ctx, resolveShareURL)
		require.NoError(t, err)
		require.Equal(t, "deleted", loc.ItemID)

		folder, err := client.Upload(ctx, loc, testFolder, testFiles)
		require.NoError(t, err)
		require.Equal(t, testFolderURL, folder.WebURL)
		requireUploaded(t, dest.fake)
		require.Equal(t, 2, dest.resolve)
	})
	t.Run("deleted destination fails without uploading", func(t *testing.T) {
		dest := newRecreatableDestination(t, "deleted")
		client, _ := newTestClient(t, dest.fake)
		_, err := client.ResolveRecent(ctx, resolveShareURL)
		require.NoError(t, err)
		dest.current = ""
		loc, err := client.ResolveRecent(ctx, resolveShareURL)
		require.NoError(t, err)

		_, err = client.Upload(ctx, loc, testFolder, testFiles)
		require.ErrorIs(t, err, ErrNotFoundOrNoAccess)
		require.ErrorIs(t, err, ErrNothingUploaded)
		require.Equal(t, 2, dest.resolve)
	})
	t.Run("fresh resolution is not resolved again", func(t *testing.T) {
		dest := newRecreatableDestination(t, "deleted")
		client, _ := newTestClient(t, dest.fake)
		loc, err := client.ResolveRecent(ctx, resolveShareURL)
		require.NoError(t, err)

		_, err = client.Upload(ctx, loc, testFolder, testFiles)
		require.ErrorIs(t, err, ErrNotFoundOrNoAccess)
		require.Equal(t, 1, dest.resolve)
		// The failure drops the resolution, so the next export asks Graph.
		_, err = client.ResolveRecent(ctx, resolveShareURL)
		require.NoError(t, err)
		require.Equal(t, 2, dest.resolve)
	})
}

func TestTransportErrorOmitsURL(t *testing.T) {
	client, _ := newTestClient(t, http.NotFoundHandler())
	client.maxAttempts = 1
	_, err := client.send(context.Background(), http.MethodPut, "http://127.0.0.1:1/upload/1?tempauth=secret", []byte("x"), nil, false)
	var unknown *unknownOutcomeError
	require.True(t, errors.As(err, &unknown))
	require.NotContains(t, err.Error(), "tempauth")
}

func TestUploadSmallFilesInOneRequestEach(t *testing.T) {
	fake := newFakeGraph(t)
	client, _ := newTestClient(t, fake)
	client.simpleUploadMaxSize = simpleUploadMaxSize
	_, err := client.Upload(context.Background(), testLocation, testFolder, testFiles)
	require.NoError(t, err)
	requireUploaded(t, fake)
	require.Zero(t, fake.sessionCount)
	// One request uploads each file; the first also creates the folder.
	require.Equal(t, len(testFiles), fake.requestCount)
}

func TestUploadInParallel(t *testing.T) {
	files := []File{{Name: "a.sql", Content: []byte("a")}, {Name: "b.csv", Content: []byte("b")}, {Name: "c.json", Content: []byte("c")}}
	var mu sync.Mutex
	inFlight := 0
	allInFlight := make(chan struct{})
	client, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		inFlight++
		if inFlight == len(files) {
			close(allInFlight)
		}
		mu.Unlock()
		select {
		case <-allInFlight:
			writeJSON(w, http.StatusCreated, map[string]any{"id": r.URL.Path})
		case <-time.After(5 * time.Second):
			writeGraphError(w, http.StatusBadRequest, "uploadsNotConcurrent")
		}
	}))
	client.simpleUploadMaxSize = simpleUploadMaxSize
	client.maxConcurrentUploads = len(files)
	_, err := client.Upload(context.Background(), testLocation, testFolder, files)
	require.NoError(t, err)
}

func TestUploadRejectedAfterLostResponseIsUnconfirmed(t *testing.T) {
	puts := 0
	client, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			puts++
			if puts == 1 {
				// The first attempt is committed but its response is lost.
				conn, _, err := w.(http.Hijacker).Hijack()
				require.NoError(t, err)
				_ = conn.Close()
				return
			}
		}
		writeGraphError(w, http.StatusForbidden, "accessDenied")
	}))
	client.simpleUploadMaxSize = simpleUploadMaxSize
	_, err := client.Upload(context.Background(), testLocation, testFolder, []File{{Name: "a.sql", Content: []byte("a")}})
	require.ErrorIs(t, err, ErrUnconfirmed)
	require.NotErrorIs(t, err, ErrNothingUploaded)
	require.Equal(t, 2, puts)
}

// cancelOnUpload cancels the export while the server holds an upload, so the
// client never learns the upload's outcome.
func cancelOnUpload(t *testing.T, cancel context.CancelFunc) func(r *http.Request) {
	return func(r *http.Request) {
		// Reading the body lets the server notice the client going away.
		_, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		cancel()
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
			t.Error("the canceled upload was not abandoned")
		}
	}
}

func TestUploadConfirmsTheFileInFlightWhenCanceled(t *testing.T) {
	files := []File{{Name: "a.sql", Content: []byte("a")}, {Name: "b.csv", Content: []byte("b")}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var (
		mu       sync.Mutex
		requests []string
	)
	upload := cancelOnUpload(t, cancel)
	client, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests = append(requests, r.Method+" "+r.URL.Path)
		mu.Unlock()
		if r.Method == http.MethodPut {
			upload(r)
			return
		}
		// Graph committed the upload whose response the cancel discarded.
		writeJSON(w, http.StatusOK, map[string]any{
			"size":      1,
			"createdBy": map[string]any{"application": map[string]any{"id": testAppID}},
		})
	}))
	client.simpleUploadMaxSize = simpleUploadMaxSize
	_, err := client.Upload(ctx, testLocation, testFolder, files)
	require.ErrorIs(t, err, context.Canceled)
	require.NotErrorIs(t, err, ErrUnconfirmed)
	require.NotErrorIs(t, err, ErrNothingUploaded)
	folderPath := "/drives/d1/items/dest:/" + testFolder + "/"
	require.Equal(t, []string{
		"PUT " + folderPath + "a.sql:/content",
		"GET " + folderPath + "a.sql",
	}, requests)
}

func TestUploadReconcileAfterCancelIsBounded(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	upload := cancelOnUpload(t, cancel)
	client, _ := newTestClient(t, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			upload(r)
			return
		}
		// The lookup never answers.
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
			t.Error("the reconciliation lookup was not bounded")
		}
	}))
	client.simpleUploadMaxSize = simpleUploadMaxSize
	client.reconcileGrace = 50 * time.Millisecond
	_, err := client.Upload(ctx, testLocation, testFolder, []File{{Name: "a.sql", Content: []byte("a")}})
	require.ErrorIs(t, err, ErrUnconfirmed)
}

type readCall struct {
	offset int64
	length int
}

type trackingSource struct {
	data       []byte
	size       int64
	maxPerRead int
	failAt     int64
	failErr    error
	onSize     func()
	beforeRead func(off int64) error

	mu    sync.Mutex
	calls []readCall
}

func newTrackingSource(data []byte) *trackingSource {
	return &trackingSource{data: data, size: int64(len(data)), failAt: -1}
}

func (s *trackingSource) Size() int64 {
	if s.onSize != nil {
		s.onSize()
	}
	return s.size
}

func (s *trackingSource) ReadAt(p []byte, off int64) (int, error) {
	s.mu.Lock()
	s.calls = append(s.calls, readCall{offset: off, length: len(p)})
	s.mu.Unlock()

	if s.beforeRead != nil {
		if err := s.beforeRead(off); err != nil {
			return 0, err
		}
	}
	if s.failErr != nil && off >= s.failAt {
		return 0, s.failErr
	}
	if off < 0 || off >= int64(len(s.data)) {
		return 0, io.EOF
	}
	avail := s.data[off:]
	if s.maxPerRead > 0 && len(avail) > s.maxPerRead {
		avail = avail[:s.maxPerRead]
	}
	n := copy(p, avail)
	if off+int64(n) == int64(len(s.data)) {
		return n, io.EOF
	}
	return n, nil
}

func (s *trackingSource) readCalls() []readCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]readCall, len(s.calls))
	copy(out, s.calls)
	return out
}

type zeroProgressSource struct{}

func (zeroProgressSource) Size() int64                       { return 4 }
func (zeroProgressSource) ReadAt([]byte, int64) (int, error) { return 0, nil }

func TestReadFullAt(t *testing.T) {
	t.Run("empty buffer skips ReadAt", func(t *testing.T) {
		src := newTrackingSource([]byte("abcd"))
		require.NoError(t, readFullAt(src, []byte{}, 0))
		require.Empty(t, src.readCalls())
	})

	t.Run("loops across short reads and accepts exact EOF", func(t *testing.T) {
		src := newTrackingSource([]byte("abcdef"))
		src.maxPerRead = 2
		dst := make([]byte, 5)
		require.NoError(t, readFullAt(src, dst, 1))
		require.Equal(t, "bcdef", string(dst))
		require.Equal(t, []readCall{{1, 5}, {3, 3}, {5, 1}}, src.readCalls())
	})

	t.Run("early EOF returns ErrUnexpectedEOF", func(t *testing.T) {
		src := newTrackingSource([]byte("ab"))
		src.size = 4
		dst := make([]byte, 4)
		require.ErrorIs(t, readFullAt(src, dst, 0), io.ErrUnexpectedEOF)
	})

	t.Run("non-EOF error returned immediately", func(t *testing.T) {
		diskErr := errors.New("disk I/O error")
		src := newTrackingSource([]byte("abcd"))
		src.failAt = 0
		src.failErr = diskErr
		dst := make([]byte, 4)
		require.ErrorIs(t, readFullAt(src, dst, 0), diskErr)
		require.Len(t, src.readCalls(), 1)
	})

	t.Run("zero progress returns ErrNoProgress", func(t *testing.T) {
		dst := make([]byte, 4)
		require.ErrorIs(t, readFullAt(zeroProgressSource{}, dst, 0), io.ErrNoProgress)
	})
}

func TestUploadContentSourceSimpleAndEmpty(t *testing.T) {
	fake := newFakeGraph(t)
	client, _ := newTestClient(t, fake)
	client.simpleUploadMaxSize = simpleUploadMaxSize

	smallSrc := newTrackingSource([]byte("SELECT 1;\n"))
	emptySrc := newTrackingSource(nil)
	precedenceSrc := newTrackingSource([]byte("from-source"))

	files := []File{
		{Name: "statement.sql", Source: smallSrc},
		{Name: "empty.json", Source: emptySrc},
		{Name: "precedence.txt", Content: []byte("ignored-content"), Source: precedenceSrc},
	}

	folder, err := client.Upload(context.Background(), testLocation, testFolder, files)
	require.NoError(t, err)
	require.Equal(t, &Folder{Name: testFolder, WebURL: testFolderURL}, folder)
	require.Zero(t, fake.sessionCount)
	require.Equal(t, len(files), fake.requestCount)
	require.Equal(t, "SELECT 1;\n", string(fake.files[testFolder+"/statement.sql"].content))
	require.Equal(t, "", string(fake.files[testFolder+"/empty.json"].content))
	require.Equal(t, "from-source", string(fake.files[testFolder+"/precedence.txt"].content))
	require.Equal(t, []readCall{{offset: 0, length: len("SELECT 1;\n")}}, smallSrc.readCalls())
	require.Empty(t, emptySrc.readCalls())
}

func TestUploadContentSourceChunkedRetryReusesBuffer(t *testing.T) {
	payload := []byte("0123456789")
	src := newTrackingSource(payload)

	fake := newFakeGraph(t)
	var retries int
	fake.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodPut || !strings.HasPrefix(r.URL.Path, "/upload/") {
			return false
		}
		switch r.Header.Get("Content-Range") {
		case "bytes 0-3/10":
			if retries == 0 {
				retries++
				w.Header().Set("Retry-After", "1")
				writeGraphError(w, http.StatusTooManyRequests, "activityLimitReached")
				return true
			}
		case "bytes 4-7/10":
			if retries == 1 {
				retries++
				writeGraphError(w, http.StatusServiceUnavailable, "serviceNotAvailable")
				return true
			}
		default:
		}
		return false
	}

	client, waits := newTestClient(t, fake)
	_, err := client.Upload(context.Background(), testLocation, testFolder, []File{
		{Name: "result.csv", Source: src},
	})
	require.NoError(t, err)
	require.Equal(t, payload, fake.files[testFolder+"/result.csv"].content)
	require.Equal(t, []string{"bytes 0-3/10", "bytes 4-7/10", "bytes 8-9/10"}, fake.contentRanges)
	require.Len(t, *waits, 2)
	// Transient 429 and 503 retries reuse the filled chunk buffer without re-reading.
	require.Equal(t, []readCall{
		{offset: 0, length: 4},
		{offset: 4, length: 4},
		{offset: 8, length: 2},
	}, src.readCalls())
}

func TestUploadContentSourceResumesOn416Offset(t *testing.T) {
	payload := []byte("abcdefghij")
	src := newTrackingSource(payload)

	fake := newFakeGraph(t)
	returned416 := false
	fake.override = func(w http.ResponseWriter, r *http.Request) bool {
		if !strings.HasPrefix(r.URL.Path, "/upload/") {
			return false
		}
		if r.Method == http.MethodPut && r.Header.Get("Content-Range") == "bytes 4-7/10" && !returned416 {
			returned416 = true
			// Simulate Graph having accepted an unaligned prefix through offset 6
			// and rejecting bytes 4-7 with 416 so the client queries the session.
			session := fake.sessions[strings.TrimPrefix(r.URL.Path, "/upload/")]
			session.data = append(session.data, payload[4:6]...)
			writeGraphError(w, http.StatusRequestedRangeNotSatisfiable, "invalidRange")
			return true
		}
		return false
	}

	client, _ := newTestClient(t, fake)
	_, err := client.Upload(context.Background(), testLocation, testFolder, []File{
		{Name: "result.csv", Source: src},
	})
	require.NoError(t, err)
	require.Equal(t, payload, fake.files[testFolder+"/result.csv"].content)
	require.Equal(t, []string{"bytes 0-3/10", "bytes 6-9/10"}, fake.contentRanges)
	require.Equal(t, []readCall{
		{offset: 0, length: 4},
		{offset: 4, length: 4},
		{offset: 6, length: 4},
	}, src.readCalls())
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func TestUploadLimitsConcurrentLargeSessions(t *testing.T) {
	fake := newFakeGraph(t)
	var (
		activeLarge       atomic.Int32
		maxActiveLarge    atomic.Int32
		firstLargeStarted = make(chan struct{})
		smallUploaded     = make(chan struct{})
		startOnce         sync.Once
		smallOnce         sync.Once
	)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, ":/createUploadSession"):
			cur := activeLarge.Add(1)
			for {
				prev := maxActiveLarge.Load()
				if cur <= prev || maxActiveLarge.CompareAndSwap(prev, cur) {
					break
				}
			}
			rec := &statusRecorder{ResponseWriter: w}
			fake.ServeHTTP(rec, r)
			if rec.status != http.StatusOK {
				activeLarge.Add(-1)
			}
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/upload/"):
			startOnce.Do(func() { close(firstLargeStarted) })
			// Hold the first large session open until a small file uploads
			// concurrently, ensuring waiting large files overlap if unthrottled.
			select {
			case <-smallUploaded:
			case <-time.After(5 * time.Second):
				t.Error("small file did not upload while large session was active")
			}
			rec := &statusRecorder{ResponseWriter: w}
			fake.ServeHTTP(rec, r)
			if rec.status == http.StatusCreated || rec.status == http.StatusOK {
				activeLarge.Add(-1)
			}
		case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, ":/content"):
			select {
			case <-firstLargeStarted:
			case <-time.After(5 * time.Second):
				t.Error("large session did not start")
			}
			fake.ServeHTTP(w, r)
			smallOnce.Do(func() { close(smallUploaded) })
		default:
			fake.ServeHTTP(w, r)
		}
	})

	client, _ := newTestClient(t, handler)
	client.maxConcurrentUploads = 4

	files := []File{
		{Name: "result-1.csv", Source: newTrackingSource([]byte("1111222233"))},
		{Name: "result-2.csv", Source: newTrackingSource([]byte("aaaabbbbcc"))},
		{Name: "statement-1.sql", Source: newTrackingSource([]byte("S1;"))},
		{Name: "statement-2.sql", Source: newTrackingSource([]byte("S2;"))},
		{Name: "result-3.csv", Source: newTrackingSource([]byte("xxxxYYYYzz"))},
	}

	_, err := client.Upload(context.Background(), testLocation, testFolder, files)
	require.NoError(t, err)
	require.Equal(t, int32(1), maxActiveLarge.Load())
	require.Equal(t, int32(0), activeLarge.Load())
	require.Equal(t, 3, fake.sessionCount)
	for _, file := range files {
		got, ok := fake.files[testFolder+"/"+file.Name]
		require.True(t, ok, file.Name)
		want := make([]byte, file.Source.Size())
		require.NoError(t, readFullAt(file.Source, want, 0))
		require.Equal(t, want, got.content, file.Name)
	}

	// Re-uploading reconciles every Source-backed file by size without new sessions.
	_, err = client.Upload(context.Background(), testLocation, testFolder, files)
	require.NoError(t, err)
	require.Equal(t, 3, fake.sessionCount)
}

func TestUploadContentSourceReconcileAndStaleLocation(t *testing.T) {
	t.Run("reconcile compares Source size without reading content", func(t *testing.T) {
		tests := []struct {
			name     string
			existing fakeFile
			wantErr  string
		}{
			{name: "matching size", existing: fakeFile{content: []byte("0123456789"), appID: testAppID}},
			{name: "mismatched size", existing: fakeFile{content: []byte("01234"), appID: testAppID}, wantErr: "a different file named"},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				fake := newFakeGraph(t)
				fake.folders[testFolder] = true
				fake.files[testFolder+"/result.csv"] = tc.existing
				src := newTrackingSource([]byte("abcdefghij"))
				client, _ := newTestClient(t, fake)
				_, err := client.Upload(context.Background(), testLocation, testFolder, []File{
					{Name: "result.csv", Source: src},
				})
				require.Zero(t, fake.sessionCount)
				require.Empty(t, src.readCalls())
				if tc.wantErr == "" {
					require.NoError(t, err)
					return
				}
				require.ErrorContains(t, err, tc.wantErr)
				require.NotErrorIs(t, err, ErrUnconfirmed)
				require.NotErrorIs(t, err, ErrNothingUploaded)
			})
		}
	})

	t.Run("stale cached location re-resolves and re-reads Source", func(t *testing.T) {
		ctx := context.Background()
		dest := newRecreatableDestination(t, "deleted")
		client, _ := newTestClient(t, dest.fake)

		_, err := client.ResolveRecent(ctx, resolveShareURL)
		require.NoError(t, err)
		dest.current = "dest"
		loc, err := client.ResolveRecent(ctx, resolveShareURL)
		require.NoError(t, err)
		require.Equal(t, "deleted", loc.ItemID)

		smallSrc := newTrackingSource([]byte("S1;"))
		largeSrc := newTrackingSource([]byte("0123456789"))
		files := []File{
			{Name: "statement.sql", Source: smallSrc},
			{Name: "result.csv", Source: largeSrc},
		}
		folder, err := client.Upload(ctx, loc, testFolder, files)
		require.NoError(t, err)
		require.Equal(t, testFolderURL, folder.WebURL)
		require.Equal(t, 2, dest.resolve)
		require.Equal(t, "S1;", string(dest.fake.files[testFolder+"/statement.sql"].content))
		require.Equal(t, "0123456789", string(dest.fake.files[testFolder+"/result.csv"].content))
	})
}

func TestUploadContentSourceReadErrors(t *testing.T) {
	diskErr := errors.New("input/output error")

	t.Run("unexpected EOF before any file completes wraps ErrNothingUploaded", func(t *testing.T) {
		fake := newFakeGraph(t)
		client, _ := newTestClient(t, fake)
		truncated := newTrackingSource([]byte("ab"))
		truncated.size = 10

		_, err := client.Upload(context.Background(), testLocation, testFolder, []File{
			{Name: "result.csv", Source: truncated},
		})
		require.ErrorIs(t, err, io.ErrUnexpectedEOF)
		require.ErrorIs(t, err, ErrNothingUploaded)
		require.Empty(t, fake.files)
	})

	t.Run("disk read error on small file before any upload wraps ErrNothingUploaded", func(t *testing.T) {
		fake := newFakeGraph(t)
		client, _ := newTestClient(t, fake)
		broken := newTrackingSource([]byte("S1;"))
		broken.failAt = 0
		broken.failErr = diskErr

		_, err := client.Upload(context.Background(), testLocation, testFolder, []File{
			{Name: "statement.sql", Source: broken},
		})
		require.ErrorIs(t, err, diskErr)
		require.ErrorIs(t, err, ErrNothingUploaded)
		require.Zero(t, fake.requestCount)
	})

	t.Run("read error after one file completes does not wrap ErrNothingUploaded", func(t *testing.T) {
		fake := newFakeGraph(t)
		client, _ := newTestClient(t, fake)
		broken := newTrackingSource([]byte("0123456789"))
		broken.failAt = 4
		broken.failErr = diskErr

		_, err := client.Upload(context.Background(), testLocation, testFolder, []File{
			{Name: "statement.sql", Source: newTrackingSource([]byte("S1;"))},
			{Name: "result.csv", Source: broken},
		})
		require.ErrorIs(t, err, diskErr)
		require.NotErrorIs(t, err, ErrNothingUploaded)
		require.NotErrorIs(t, err, ErrUnconfirmed)
		require.Equal(t, "S1;", string(fake.files[testFolder+"/statement.sql"].content))
	})

	t.Run("negative source size fails before uploading", func(t *testing.T) {
		fake := newFakeGraph(t)
		client, _ := newTestClient(t, fake)
		neg := newTrackingSource(nil)
		neg.size = -1

		_, err := client.Upload(context.Background(), testLocation, testFolder, []File{
			{Name: "statement.sql", Source: newTrackingSource([]byte("S1;"))},
			{Name: "bad.csv", Source: neg},
		})
		require.ErrorContains(t, err, "invalid export file size")
		require.ErrorIs(t, err, ErrNothingUploaded)
		require.Zero(t, fake.requestCount)
	})

	for _, tc := range []struct {
		name   string
		failAt int64
	}{
		{name: "concurrent large files chunk-0 read error preserves ErrNothingUploaded", failAt: 0},
		{name: "concurrent large files chunk-1 read error after 202 preserves ErrNothingUploaded", failAt: 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeGraph(t)
			var (
				firstFile   atomic.Pointer[string]
				sizeChecks  atomic.Int32
				allInFlight = make(chan struct{})
				closeOnce   sync.Once
			)
			// 3 files each call Size() once in Upload validation and once in putFile.
			onSize := func() {
				if sizeChecks.Add(1) >= 6 {
					closeOnce.Do(func() { close(allInFlight) })
				}
			}

			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, ":/createUploadSession") {
					rest := strings.TrimPrefix(r.URL.Path, "/drives/d1/items/dest:/"+testFolder+"/")
					name := strings.TrimSuffix(rest, ":/createUploadSession")
					firstFile.CompareAndSwap(nil, &name)
					// Wait outside fake.mu until sibling large files have entered
					// putFile and parked on largeUploadSem.
					select {
					case <-allInFlight:
					case <-time.After(5 * time.Second):
						t.Error("sibling large uploads did not enter putFile")
					}
					time.Sleep(time.Millisecond)
				}
				fake.ServeHTTP(w, r)
			})

			client, _ := newTestClient(t, handler)
			client.maxConcurrentUploads = 4

			names := []string{"large-1.csv", "large-2.csv", "large-3.csv"}
			sources := make(map[string]*trackingSource, len(names))
			files := make([]File, 0, len(names))
			for _, name := range names {
				src := newTrackingSource([]byte("0123456789"))
				src.onSize = onSize
				fileName := name
				src.beforeRead = func(off int64) error {
					if first := firstFile.Load(); first != nil && *first == fileName && off >= tc.failAt {
						return diskErr
					}
					return nil
				}
				sources[name] = src
				files = append(files, File{Name: name, Source: src})
			}

			_, err := client.Upload(context.Background(), testLocation, testFolder, files)
			require.ErrorIs(t, err, diskErr)
			require.ErrorIs(t, err, ErrNothingUploaded)
			require.NotErrorIs(t, err, ErrUnconfirmed)
			require.Equal(t, 1, fake.sessionCount)
			require.Empty(t, fake.files)
			if tc.failAt == 4 {
				require.Equal(t, []string{"bytes 0-3/10"}, fake.contentRanges)
			}
			first := firstFile.Load()
			require.NotNil(t, first)
			for name, src := range sources {
				if name != *first {
					require.Empty(t, src.readCalls(), "waiting large file %s should not read", name)
				}
			}
		})
	}

	t.Run("concurrent small files pre-canceled before HTTP send preserves ErrNothingUploaded", func(t *testing.T) {
		fake := newFakeGraph(t)
		client, _ := newTestClient(t, fake)
		client.maxConcurrentUploads = 4

		validAtToken := make(chan struct{})
		client.token = func(ctx context.Context) (string, error) {
			close(validAtToken)
			// Hold the sibling at token acquisition until the broken file
			// cancels uploadCtx, then return a valid token so sendOnce's
			// pre-Do ctx.Err() guard is exercised directly.
			select {
			case <-ctx.Done():
				return "test-token", nil
			case <-time.After(5 * time.Second):
				t.Error("uploadCtx was not canceled after read error")
				return "test-token", nil
			}
		}

		broken := newTrackingSource([]byte("S1;"))
		broken.beforeRead = func(int64) error {
			select {
			case <-validAtToken:
			case <-time.After(5 * time.Second):
				t.Error("sibling did not reach token acquisition")
			}
			return diskErr
		}

		_, err := client.Upload(context.Background(), testLocation, testFolder, []File{
			{Name: "broken.sql", Source: broken},
			{Name: "valid.sql", Source: newTrackingSource([]byte("S2;"))},
		})
		require.ErrorIs(t, err, diskErr)
		require.ErrorIs(t, err, ErrNothingUploaded)
		require.NotErrorIs(t, err, ErrUnconfirmed)
		require.Zero(t, fake.requestCount)
	})
}

type patternSource struct {
	size  int64
	mu    sync.Mutex
	calls []readCall
}

func (s *patternSource) Size() int64 { return s.size }

func patternByte(off int64) byte { return byte(off % 251) }

func (s *patternSource) ReadAt(p []byte, off int64) (int, error) {
	s.mu.Lock()
	s.calls = append(s.calls, readCall{offset: off, length: len(p)})
	s.mu.Unlock()
	if off < 0 || off >= s.size {
		return 0, io.EOF
	}
	n := len(p)
	if rem := s.size - off; int64(n) > rem {
		n = int(rem)
	}
	for i := range n {
		p[i] = patternByte(off + int64(i))
	}
	if off+int64(n) == s.size {
		return n, io.EOF
	}
	return n, nil
}

func (s *patternSource) readCalls() []readCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]readCall, len(s.calls))
	copy(out, s.calls)
	return out
}

func TestUploadContentSource64BitAndEdgeRanges(t *testing.T) {
	t.Run("64-bit offsets and reconciliation", func(t *testing.T) {
		const (
			base  int64 = 5 << 30
			total int64 = base + 6
		)
		src := &patternSource{size: total}
		var (
			mu            sync.Mutex
			uploaded      bool
			contentRanges []string
			returned416   bool
		)
		client, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			switch {
			case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, ":/createUploadSession"):
				if uploaded {
					writeGraphError(w, http.StatusConflict, "nameAlreadyExists")
					return
				}
				writeJSON(w, http.StatusOK, map[string]any{"uploadUrl": "http://" + r.Host + "/upload/1"})
			case r.Method == http.MethodGet && r.URL.Path == "/upload/1":
				writeJSON(w, http.StatusOK, map[string]any{"nextExpectedRanges": []string{fmt.Sprintf("%d-", base+2)}})
			case r.Method == http.MethodPut && r.URL.Path == "/upload/1":
				cr := r.Header.Get("Content-Range")
				var start, end, gotTotal int64
				_, err := fmt.Sscanf(cr, "bytes %d-%d/%d", &start, &end, &gotTotal)
				require.NoError(t, err)
				require.Equal(t, total, gotTotal)
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				require.Len(t, body, int(end-start+1))
				for i, b := range body {
					require.Equal(t, patternByte(start+int64(i)), b)
				}
				contentRanges = append(contentRanges, cr)
				switch start {
				case 0:
					writeJSON(w, http.StatusAccepted, map[string]any{"nextExpectedRanges": []string{fmt.Sprintf("%d-", base)}})
				case base:
					if !returned416 {
						returned416 = true
						writeGraphError(w, http.StatusRequestedRangeNotSatisfiable, "invalidRange")
						return
					}
					t.Errorf("unexpected duplicate PUT at offset %d", start)
					writeGraphError(w, http.StatusBadRequest, "invalidRequest")
				case base + 2:
					uploaded = true
					writeJSON(w, http.StatusCreated, map[string]any{"id": "large-64bit"})
				default:
					t.Errorf("unexpected Content-Range %q", cr)
					writeGraphError(w, http.StatusBadRequest, "invalidRequest")
				}
			case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/result.csv"):
				writeJSON(w, http.StatusOK, map[string]any{
					"size":      total,
					"createdBy": map[string]any{"application": map[string]any{"id": testAppID}},
				})
			default:
				t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				writeGraphError(w, http.StatusBadRequest, "invalidRequest")
			}
		}))

		files := []File{{Name: "result.csv", Source: src}}
		_, err := client.Upload(context.Background(), testLocation, testFolder, files)
		require.NoError(t, err)
		require.Equal(t, []string{
			fmt.Sprintf("bytes 0-3/%d", total),
			fmt.Sprintf("bytes %d-%d/%d", base, base+3, total),
			fmt.Sprintf("bytes %d-%d/%d", base+2, base+5, total),
		}, contentRanges)
		wantCalls := []readCall{
			{offset: 0, length: 4},
			{offset: base, length: 4},
			{offset: base + 2, length: 4},
		}
		require.Equal(t, wantCalls, src.readCalls())

		// Retry triggers 409 Conflict and reconciles the 64-bit size without reading.
		_, err = client.Upload(context.Background(), testLocation, testFolder, files)
		require.NoError(t, err)
		require.Equal(t, wantCalls, src.readCalls())
	})

	t.Run("backward nextExpectedRanges re-reads earlier offset", func(t *testing.T) {
		payload := []byte("0123456789")
		src := newTrackingSource(payload)
		fake := newFakeGraph(t)
		rewound := false
		fake.override = func(w http.ResponseWriter, r *http.Request) bool {
			if r.Method == http.MethodPut && r.Header.Get("Content-Range") == "bytes 4-7/10" && !rewound {
				rewound = true
				session := fake.sessions[strings.TrimPrefix(r.URL.Path, "/upload/")]
				session.data = session.data[:2]
				writeJSON(w, http.StatusAccepted, map[string]any{"nextExpectedRanges": []string{"2-"}})
				return true
			}
			return false
		}

		client, _ := newTestClient(t, fake)
		_, err := client.Upload(context.Background(), testLocation, testFolder, []File{
			{Name: "result.csv", Source: src},
		})
		require.NoError(t, err)
		require.Equal(t, payload, fake.files[testFolder+"/result.csv"].content)
		require.Equal(t, []readCall{
			{offset: 0, length: 4},
			{offset: 4, length: 4},
			{offset: 2, length: 4},
			{offset: 6, length: 4},
		}, src.readCalls())
	})

	for _, invalidRange := range []string{"10-", "12-"} {
		t.Run("out-of-bounds offset "+invalidRange+" returns ErrUnconfirmed", func(t *testing.T) {
			fake := newFakeGraph(t)
			fake.override = func(w http.ResponseWriter, r *http.Request) bool {
				if r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/upload/") {
					writeJSON(w, http.StatusAccepted, map[string]any{"nextExpectedRanges": []string{invalidRange}})
					return true
				}
				return false
			}
			client, _ := newTestClient(t, fake)
			_, err := client.Upload(context.Background(), testLocation, testFolder, []File{
				{Name: "result.csv", Source: newTrackingSource([]byte("0123456789"))},
			})
			require.ErrorIs(t, err, ErrUnconfirmed)
			require.NotErrorIs(t, err, ErrNothingUploaded)
		})
	}
}

func TestNewGraphClientForTest(t *testing.T) {
	dest := newRecreatableDestination(t, "dest")
	srv := httptest.NewServer(dest.fake)
	t.Cleanup(srv.Close)

	client := NewGraphClientForTest(srv.URL+"/", srv.Client())
	gc, ok := client.(*graphClient)
	require.True(t, ok)
	require.Equal(t, srv.URL, gc.baseURL)
	require.Equal(t, UploadChunkSize, gc.chunkSize)
	require.Equal(t, simpleUploadMaxSize, gc.simpleUploadMaxSize)
	require.Equal(t, maxConcurrentUploads, gc.maxConcurrentUploads)
	require.Equal(t, maxAttempts, gc.maxAttempts)
	require.Equal(t, reconcileGrace, gc.reconcileGrace)

	loc, err := client.Resolve(context.Background(), resolveShareURL)
	require.NoError(t, err)
	require.Equal(t, "dest", loc.ItemID)

	folder, err := client.Upload(context.Background(), loc, testFolder, testFiles)
	require.NoError(t, err)
	require.Equal(t, testFolder, folder.Name)
	requireUploaded(t, dest.fake)
}
