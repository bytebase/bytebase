package v1

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/component/export"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	"github.com/bytebase/bytebase/backend/plugin/sharepoint"
	"github.com/bytebase/bytebase/backend/store"
)

const (
	mockGraphDriveID       = "drive-1"
	mockGraphDestItemID    = "dest-item-1"
	mockGraphClientID      = "test-client-id"
	mockGraphChunkAlign    = 320 * 1024
	mockStreamScratchBytes = 32 << 10
	mockCaptureWindowBytes = 4 << 10
	mockScanOverlapBytes   = 64
	e2eMaskedMarker        = "***MASKED***"
	e2eRawEmailPrefix      = "secret.user."
)

// streamedFileStats aggregates bounded verification metrics over an uploaded
// stream without retaining the full payload in the mock server's heap.
type streamedFileStats struct {
	name         string
	folder       string
	usedSession  bool
	totalBytes   int64
	newlineCount int64
	chunkCount   int
	chunkRanges  []string
	firstWindow  []byte
	lastWindow   []byte
	tail         []byte
	sawMasked    bool
	sawRawEmail  bool
	diskPath     string
}

func (s *streamedFileStats) ingest(chunk []byte) {
	if len(chunk) == 0 {
		return
	}
	s.totalBytes += int64(len(chunk))
	s.newlineCount += int64(bytes.Count(chunk, []byte{'\n'}))

	if len(s.firstWindow) < mockCaptureWindowBytes {
		take := min(len(chunk), mockCaptureWindowBytes-len(s.firstWindow))
		s.firstWindow = append(s.firstWindow, chunk[:take]...)
	}

	if len(chunk) >= mockCaptureWindowBytes {
		s.lastWindow = append(s.lastWindow[:0], chunk[len(chunk)-mockCaptureWindowBytes:]...)
	} else {
		overflow := len(s.lastWindow) + len(chunk) - mockCaptureWindowBytes
		if overflow > 0 {
			copy(s.lastWindow, s.lastWindow[overflow:])
			s.lastWindow = s.lastWindow[:len(s.lastWindow)-overflow]
		}
		s.lastWindow = append(s.lastWindow, chunk...)
	}

	s.scanMarkers(chunk)
}

func (s *streamedFileStats) scanMarkers(chunk []byte) {
	maskedBytes := []byte(e2eMaskedMarker)
	rawEmailBytes := []byte(e2eRawEmailPrefix)

	if !s.sawMasked && bytes.Contains(chunk, maskedBytes) {
		s.sawMasked = true
	}
	if !s.sawRawEmail && bytes.Contains(chunk, rawEmailBytes) {
		s.sawRawEmail = true
	}

	if len(s.tail) > 0 {
		headLen := min(len(chunk), mockScanOverlapBytes)
		var boundary [2 * mockScanOverlapBytes]byte
		n := copy(boundary[:], s.tail)
		n += copy(boundary[n:], chunk[:headLen])
		if !s.sawMasked && bytes.Contains(boundary[:n], maskedBytes) {
			s.sawMasked = true
		}
		if !s.sawRawEmail && bytes.Contains(boundary[:n], rawEmailBytes) {
			s.sawRawEmail = true
		}
	}

	if len(chunk) >= mockScanOverlapBytes {
		s.tail = append(s.tail[:0], chunk[len(chunk)-mockScanOverlapBytes:]...)
	} else {
		combinedLen := len(s.tail) + len(chunk)
		if combinedLen > mockScanOverlapBytes {
			drop := combinedLen - mockScanOverlapBytes
			copy(s.tail, s.tail[drop:])
			s.tail = s.tail[:len(s.tail)-drop]
		}
		s.tail = append(s.tail, chunk...)
	}
}

type mockUploadSession struct {
	mu            sync.Mutex
	key           string
	folder        string
	fileName      string
	expectedTotal int64
	stats         *streamedFileStats
	diskFile      *os.File
}

// streamingMockGraphServer implements Microsoft Graph SharePoint upload routes
// with O(1) memory retention by streaming request bodies through a 32 KiB
// scratch buffer.
type streamingMockGraphServer struct {
	server      *httptest.Server
	xlsxDumpDir string

	mu                 sync.Mutex
	folders            map[string]bool
	files              map[string]*streamedFileStats
	sessions           map[string]*mockUploadSession
	sessionSeq         int
	resolveCalls       int
	createSessionCalls int
	simpleUploadCalls  int
	chunkPutCalls      int
	protocolErrs       []string
	lastResultFile     *streamedFileStats

	probe atomic.Pointer[exportMemProbe]
}

func newStreamingMockGraphServer(t *testing.T) *streamingMockGraphServer {
	t.Helper()
	s := &streamingMockGraphServer{
		xlsxDumpDir: t.TempDir(),
		folders:     make(map[string]bool),
		files:       make(map[string]*streamedFileStats),
		sessions:    make(map[string]*mockUploadSession),
	}
	s.server = httptest.NewServer(s)
	t.Cleanup(s.server.Close)
	return s
}

func (s *streamingMockGraphServer) URL() string {
	return s.server.URL
}

func (s *streamingMockGraphServer) Client() *http.Client {
	return s.server.Client()
}

func (s *streamingMockGraphServer) setProbe(p *exportMemProbe) {
	s.probe.Store(p)
}

func (s *streamingMockGraphServer) resetRun() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lastResultFile = nil
	s.protocolErrs = nil
}

func (s *streamingMockGraphServer) recordProtocolError(format string, args ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.protocolErrs = append(s.protocolErrs, fmt.Sprintf(format, args...))
}

func (s *streamingMockGraphServer) protocolErrors() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.protocolErrs))
	copy(out, s.protocolErrs)
	return out
}

func (s *streamingMockGraphServer) latestResultFile() *streamedFileStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastResultFile
}

func writeMockGraphJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeMockGraphError(w http.ResponseWriter, status int, code, msg string) {
	writeMockGraphJSON(w, status, map[string]any{
		"error": map[string]any{"code": code, "message": msg},
	})
}

func parseContentRange(header string) (start, end, total int64, ok bool) {
	rest, found := strings.CutPrefix(header, "bytes ")
	if !found {
		return 0, 0, 0, false
	}
	rangePart, totalPart, found := strings.Cut(rest, "/")
	if !found {
		return 0, 0, 0, false
	}
	startPart, endPart, found := strings.Cut(rangePart, "-")
	if !found {
		return 0, 0, 0, false
	}
	var err error
	if start, err = strconv.ParseInt(startPart, 10, 64); err != nil {
		return 0, 0, 0, false
	}
	if end, err = strconv.ParseInt(endPart, 10, 64); err != nil {
		return 0, 0, 0, false
	}
	if total, err = strconv.ParseInt(totalPart, 10, 64); err != nil {
		return 0, 0, 0, false
	}
	if start < 0 || end < start || total <= 0 || end >= total {
		return 0, 0, 0, false
	}
	return start, end, total, true
}

func (s *streamingMockGraphServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/shares/") && strings.HasSuffix(r.URL.Path, "/driveItem"):
		s.handleResolve(w, r)
	case strings.HasPrefix(r.URL.Path, "/uploadSessions/"):
		s.handleUploadSession(w, r)
	case strings.HasPrefix(r.URL.Path, "/drives/"+mockGraphDriveID+"/items/"):
		s.handleDriveItem(w, r)
	default:
		s.recordProtocolError("unexpected Graph request %s %s", r.Method, r.URL.Path)
		writeMockGraphError(w, http.StatusNotFound, "itemNotFound", "unknown route")
	}
}

func (s *streamingMockGraphServer) checkBearerAuth(r *http.Request) bool {
	if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
		s.recordProtocolError("%s %s: unexpected Authorization header %q", r.Method, r.URL.Path, got)
		return false
	}
	return true
}

func (s *streamingMockGraphServer) handleResolve(w http.ResponseWriter, r *http.Request) {
	if !s.checkBearerAuth(r) {
		writeMockGraphError(w, http.StatusUnauthorized, "unauthenticated", "missing bearer token")
		return
	}
	s.mu.Lock()
	s.resolveCalls++
	s.mu.Unlock()
	writeMockGraphJSON(w, http.StatusOK, map[string]any{
		"id":              mockGraphDestItemID,
		"webUrl":          exportFixtureSharePointURL,
		"folder":          map[string]any{},
		"parentReference": map[string]any{"driveId": mockGraphDriveID},
	})
}

func (s *streamingMockGraphServer) handleDriveItem(w http.ResponseWriter, r *http.Request) {
	if !s.checkBearerAuth(r) {
		writeMockGraphError(w, http.StatusUnauthorized, "unauthenticated", "missing bearer token")
		return
	}

	prefix := "/drives/" + mockGraphDriveID + "/items/"
	rel := strings.TrimPrefix(r.URL.Path, prefix)

	if strings.HasSuffix(rel, "/children") {
		folderID := strings.TrimSuffix(rel, "/children")
		if r.Method == http.MethodPost {
			var body struct {
				Name string `json:"name"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				s.recordProtocolError("POST children decode error: %v", err)
				writeMockGraphError(w, http.StatusBadRequest, "invalidRequest", err.Error())
				return
			}
			s.mu.Lock()
			s.folders[body.Name] = true
			s.mu.Unlock()
			writeMockGraphJSON(w, http.StatusCreated, map[string]any{
				"id":     body.Name,
				"name":   body.Name,
				"webUrl": exportFixtureSharePointURL + "/" + body.Name,
				"folder": map[string]any{},
			})
			return
		}
		if r.Method == http.MethodGet {
			s.mu.Lock()
			var items []map[string]any
			for _, f := range s.files {
				if f.folder == folderID {
					items = append(items, map[string]any{
						"id":        f.folder + "/" + f.name,
						"name":      f.name,
						"size":      f.totalBytes,
						"createdBy": map[string]any{"application": map[string]any{"id": mockGraphClientID}},
					})
				}
			}
			s.mu.Unlock()
			writeMockGraphJSON(w, http.StatusOK, map[string]any{"value": items})
			return
		}
	}

	pathRest, ok := strings.CutPrefix(rel, mockGraphDestItemID+":/")
	if !ok {
		s.recordProtocolError("unexpected drive item path %s %s", r.Method, r.URL.Path)
		writeMockGraphError(w, http.StatusNotFound, "itemNotFound", "not found")
		return
	}
	folderName, sub, ok := strings.Cut(pathRest, "/")
	if !ok {
		s.recordProtocolError("malformed path-addressed item %s %s", r.Method, r.URL.Path)
		writeMockGraphError(w, http.StatusBadRequest, "invalidRequest", "missing filename")
		return
	}

	switch {
	case r.Method == http.MethodPost && strings.HasSuffix(sub, ":/createUploadSession"):
		if p := s.probe.Load(); p != nil {
			p.enterPhase2()
		}
		fileName := strings.TrimSuffix(sub, ":/createUploadSession")
		key := folderName + "/" + fileName

		var diskFile *os.File
		var diskPath string
		if strings.HasSuffix(strings.ToLower(fileName), ".xlsx") {
			f, err := os.CreateTemp(s.xlsxDumpDir, "uploaded-*.xlsx")
			if err != nil {
				s.recordProtocolError("failed to create xlsx dump file: %v", err)
				writeMockGraphError(w, http.StatusInternalServerError, "generalException", err.Error())
				return
			}
			diskFile = f
			diskPath = f.Name()
		}

		s.mu.Lock()
		if _, exists := s.files[key]; exists {
			s.mu.Unlock()
			if diskFile != nil {
				_ = diskFile.Close()
				_ = os.Remove(diskPath)
			}
			writeMockGraphError(w, http.StatusConflict, "nameAlreadyExists", "file exists")
			return
		}
		s.folders[folderName] = true
		s.sessionSeq++
		s.createSessionCalls++
		id := strconv.Itoa(s.sessionSeq)
		s.sessions[id] = &mockUploadSession{
			key:      key,
			folder:   folderName,
			fileName: fileName,
			stats: &streamedFileStats{
				name:        fileName,
				folder:      folderName,
				usedSession: true,
				diskPath:    diskPath,
			},
			diskFile: diskFile,
		}
		s.mu.Unlock()

		writeMockGraphJSON(w, http.StatusOK, map[string]any{
			"uploadUrl": s.server.URL + "/uploadSessions/" + id,
		})

	case r.Method == http.MethodPut && strings.HasSuffix(sub, ":/content"):
		if p := s.probe.Load(); p != nil {
			p.enterPhase2()
		}
		fileName := strings.TrimSuffix(sub, ":/content")
		key := folderName + "/" + fileName
		stats := &streamedFileStats{
			name:   fileName,
			folder: folderName,
		}
		if err := streamIntoStats(r.Body, stats, nil); err != nil {
			s.recordProtocolError("simple upload %q read failed: %v", key, err)
			writeMockGraphError(w, http.StatusInternalServerError, "generalException", err.Error())
			return
		}

		s.mu.Lock()
		if _, exists := s.files[key]; exists {
			s.mu.Unlock()
			writeMockGraphError(w, http.StatusConflict, "nameAlreadyExists", "file exists")
			return
		}
		s.folders[folderName] = true
		s.simpleUploadCalls++
		s.files[key] = stats
		if strings.Contains(fileName, ".result.") {
			s.lastResultFile = stats
		}
		s.mu.Unlock()

		writeMockGraphJSON(w, http.StatusCreated, map[string]any{
			"id":        key,
			"name":      fileName,
			"size":      stats.totalBytes,
			"createdBy": map[string]any{"application": map[string]any{"id": mockGraphClientID}},
		})

	case r.Method == http.MethodGet:
		key := folderName + "/" + sub
		s.mu.Lock()
		stats, exists := s.files[key]
		s.mu.Unlock()
		if !exists {
			writeMockGraphError(w, http.StatusNotFound, "itemNotFound", "not found")
			return
		}
		writeMockGraphJSON(w, http.StatusOK, map[string]any{
			"id":        key,
			"name":      stats.name,
			"size":      stats.totalBytes,
			"createdBy": map[string]any{"application": map[string]any{"id": mockGraphClientID}},
		})

	default:
		s.recordProtocolError("unexpected drive item request %s %s", r.Method, r.URL.Path)
		writeMockGraphError(w, http.StatusBadRequest, "invalidRequest", "unsupported")
	}
}

func (s *streamingMockGraphServer) handleUploadSession(w http.ResponseWriter, r *http.Request) {
	if auth := r.Header.Get("Authorization"); auth != "" {
		s.recordProtocolError("upload session %s must not send Authorization header", r.URL.Path)
		writeMockGraphError(w, http.StatusBadRequest, "invalidRequest", "unexpected Authorization")
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/uploadSessions/")
	s.mu.Lock()
	session, ok := s.sessions[id]
	s.mu.Unlock()
	if !ok {
		writeMockGraphError(w, http.StatusNotFound, "itemNotFound", "unknown upload session")
		return
	}

	session.mu.Lock()
	defer session.mu.Unlock()

	if r.Method == http.MethodGet {
		writeMockGraphJSON(w, http.StatusOK, map[string]any{
			"nextExpectedRanges": []string{fmt.Sprintf("%d-", session.stats.totalBytes)},
		})
		return
	}
	if r.Method != http.MethodPut {
		s.recordProtocolError("upload session unexpected method %s", r.Method)
		writeMockGraphError(w, http.StatusMethodNotAllowed, "invalidRequest", "method not allowed")
		return
	}

	contentRange := r.Header.Get("Content-Range")
	start, end, total, valid := parseContentRange(contentRange)
	if !valid {
		s.recordProtocolError("invalid Content-Range %q on %s", contentRange, session.key)
		writeMockGraphError(w, http.StatusBadRequest, "invalidRequest", "invalid Content-Range")
		return
	}
	if session.expectedTotal == 0 {
		session.expectedTotal = total
	} else if session.expectedTotal != total {
		s.recordProtocolError("Content-Range total changed from %d to %d on %s", session.expectedTotal, total, session.key)
		writeMockGraphError(w, http.StatusBadRequest, "invalidRequest", "total mismatch")
		return
	}
	if start != session.stats.totalBytes {
		writeMockGraphError(w, http.StatusRequestedRangeNotSatisfiable, "invalidRange", "range mismatch")
		return
	}

	chunkLen := end - start + 1
	isFinal := end+1 == total
	if !isFinal {
		if chunkLen%mockGraphChunkAlign != 0 {
			s.recordProtocolError("non-final chunk length %d is not a multiple of 320 KiB on %s", chunkLen, session.key)
		}
		if chunkLen != int64(sharepoint.UploadChunkSize) {
			s.recordProtocolError("non-final chunk length %d != UploadChunkSize (%d) on %s", chunkLen, sharepoint.UploadChunkSize, session.key)
		}
	}

	beforeBytes := session.stats.totalBytes
	if err := streamIntoStats(r.Body, session.stats, session.diskFile); err != nil {
		s.recordProtocolError("upload session %q chunk read failed: %v", session.key, err)
		writeMockGraphError(w, http.StatusInternalServerError, "generalException", err.Error())
		return
	}
	gotLen := session.stats.totalBytes - beforeBytes
	if gotLen != chunkLen {
		s.recordProtocolError("chunk body length %d != Content-Range span %d on %s", gotLen, chunkLen, session.key)
		writeMockGraphError(w, http.StatusBadRequest, "invalidRequest", "body length mismatch")
		return
	}

	session.stats.chunkCount++
	session.stats.chunkRanges = append(session.stats.chunkRanges, contentRange)
	s.mu.Lock()
	s.chunkPutCalls++
	s.mu.Unlock()

	// Sample GC-settled live heap while graphClient.uploadChunks still holds its
	// 20 MiB chunkBuf for this in-flight HTTP PUT.
	if p := s.probe.Load(); p != nil {
		p.checkpointLive()
	}

	if session.stats.totalBytes < total {
		writeMockGraphJSON(w, http.StatusAccepted, map[string]any{
			"nextExpectedRanges": []string{fmt.Sprintf("%d-", session.stats.totalBytes)},
		})
		return
	}

	if session.diskFile != nil {
		if err := session.diskFile.Close(); err != nil {
			s.recordProtocolError("failed to close xlsx dump file %q: %v", session.stats.diskPath, err)
		}
		session.diskFile = nil
	}

	s.mu.Lock()
	s.files[session.key] = session.stats
	if strings.Contains(session.fileName, ".result.") {
		s.lastResultFile = session.stats
	}
	s.mu.Unlock()

	writeMockGraphJSON(w, http.StatusCreated, map[string]any{
		"id":        session.key,
		"name":      session.fileName,
		"size":      total,
		"createdBy": map[string]any{"application": map[string]any{"id": mockGraphClientID}},
	})
}

func streamIntoStats(body io.Reader, stats *streamedFileStats, diskFile *os.File) error {
	buf := make([]byte, mockStreamScratchBytes)
	for {
		n, err := body.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			stats.ingest(chunk)
			if diskFile != nil {
				if _, werr := diskFile.Write(chunk); werr != nil {
					return werr
				}
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

type exportMemProbe struct {
	mu                  sync.Mutex
	gcMu                sync.Mutex
	phase2Once          sync.Once
	inPhase2            atomic.Bool
	spilledFileObserved atomic.Bool
	tmpDir              string

	peakSampledHeapAlloc uint64
	peakSampledHeapInuse uint64
	phase1PeakLiveAlloc  uint64
	phase1PeakLiveInuse  uint64
	phase2PeakLiveAlloc  uint64
	phase2PeakLiveInuse  uint64
	phase1Checkpoints    int
	phase2Checkpoints    int
	sampleCount          int
}

func (p *exportMemProbe) observeSpillFile() {
	if p.spilledFileObserved.Load() {
		return
	}
	entries, err := os.ReadDir(p.tmpDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "export-") {
			p.spilledFileObserved.Store(true)
			return
		}
	}
}

func (p *exportMemProbe) sampleOnce() {
	p.observeSpillFile()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	p.mu.Lock()
	p.sampleCount++
	if ms.HeapAlloc > p.peakSampledHeapAlloc {
		p.peakSampledHeapAlloc = ms.HeapAlloc
	}
	if ms.HeapInuse > p.peakSampledHeapInuse {
		p.peakSampledHeapInuse = ms.HeapInuse
	}
	p.mu.Unlock()
}

func (p *exportMemProbe) checkpointLive() {
	p.observeSpillFile()
	p.gcMu.Lock()
	defer p.gcMu.Unlock()

	runtime.GC() //nolint:revive // settle live heap at phase checkpoint
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)

	phase2 := p.inPhase2.Load()
	p.mu.Lock()
	if ms.HeapAlloc > p.peakSampledHeapAlloc {
		p.peakSampledHeapAlloc = ms.HeapAlloc
	}
	if ms.HeapInuse > p.peakSampledHeapInuse {
		p.peakSampledHeapInuse = ms.HeapInuse
	}
	if phase2 {
		p.phase2Checkpoints++
		if ms.HeapAlloc > p.phase2PeakLiveAlloc {
			p.phase2PeakLiveAlloc = ms.HeapAlloc
		}
		if ms.HeapInuse > p.phase2PeakLiveInuse {
			p.phase2PeakLiveInuse = ms.HeapInuse
		}
	} else {
		p.phase1Checkpoints++
		if ms.HeapAlloc > p.phase1PeakLiveAlloc {
			p.phase1PeakLiveAlloc = ms.HeapAlloc
		}
		if ms.HeapInuse > p.phase1PeakLiveInuse {
			p.phase1PeakLiveInuse = ms.HeapInuse
		}
	}
	p.mu.Unlock()
}

func (p *exportMemProbe) enterPhase2() {
	p.phase2Once.Do(func() {
		p.observeSpillFile()
		p.mu.Lock()
		needPhase1Checkpoint := p.phase1Checkpoints == 0
		p.mu.Unlock()
		if needPhase1Checkpoint {
			p.checkpointLive()
		}
		p.inPhase2.Store(true)
	})
}

type exportMemReport struct {
	duration              time.Duration
	baselineHeapAlloc     uint64
	baselineHeapInuse     uint64
	phase1LiveAllocDelta  int64
	phase1LiveInuseDelta  int64
	phase2LiveAllocDelta  int64
	phase2LiveInuseDelta  int64
	peakLiveAllocDelta    int64
	peakLiveInuseDelta    int64
	peakSampledAllocDelta int64
	peakSampledInuseDelta int64
	afterAllocDelta       int64
	afterInuseDelta       int64
	totalAllocDelta       uint64
	mallocsDelta          uint64
	phase1Checkpoints     int
	phase2Checkpoints     int
	sampleCount           int
	spilledFileObserved   bool
}

func clampedDelta(v, base uint64) int64 {
	if v <= base {
		return 0
	}
	return int64(v - base)
}

func measureExportMemory(t *testing.T, dataDir string, graph *streamingMockGraphServer, fn func() error) exportMemReport {
	t.Helper()

	runtime.GC() //nolint:revive // settle live heap before measuring export delta
	runtime.GC() //nolint:revive // ensure finalizers from prior subtest have drained
	var before runtime.MemStats
	runtime.ReadMemStats(&before)

	probe := &exportMemProbe{
		tmpDir: filepath.Join(dataDir, "tmp"),
	}
	graph.setProbe(probe)
	defer graph.setProbe(nil)

	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(2 * time.Millisecond)
		defer ticker.Stop()
		ticks := 0
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				ticks++
				probe.sampleOnce()
				if ticks%20 == 0 {
					probe.checkpointLive()
				}
			}
		}
	}()

	start := time.Now()
	err := fn()
	elapsed := time.Since(start)

	close(stop)
	<-done
	require.NoError(t, err)

	runtime.GC() //nolint:revive // settle live heap after export completion
	var after runtime.MemStats
	runtime.ReadMemStats(&after)

	requireNoOrphanSpoolFiles(t, dataDir)

	probe.mu.Lock()
	defer probe.mu.Unlock()

	p1AllocDelta := clampedDelta(probe.phase1PeakLiveAlloc, before.HeapAlloc)
	p1InuseDelta := clampedDelta(probe.phase1PeakLiveInuse, before.HeapInuse)
	p2AllocDelta := clampedDelta(probe.phase2PeakLiveAlloc, before.HeapAlloc)
	p2InuseDelta := clampedDelta(probe.phase2PeakLiveInuse, before.HeapInuse)

	return exportMemReport{
		duration:              elapsed,
		baselineHeapAlloc:     before.HeapAlloc,
		baselineHeapInuse:     before.HeapInuse,
		phase1LiveAllocDelta:  p1AllocDelta,
		phase1LiveInuseDelta:  p1InuseDelta,
		phase2LiveAllocDelta:  p2AllocDelta,
		phase2LiveInuseDelta:  p2InuseDelta,
		peakLiveAllocDelta:    max(p1AllocDelta, p2AllocDelta),
		peakLiveInuseDelta:    max(p1InuseDelta, p2InuseDelta),
		peakSampledAllocDelta: clampedDelta(probe.peakSampledHeapAlloc, before.HeapAlloc),
		peakSampledInuseDelta: clampedDelta(probe.peakSampledHeapInuse, before.HeapInuse),
		afterAllocDelta:       clampedDelta(after.HeapAlloc, before.HeapAlloc),
		afterInuseDelta:       clampedDelta(after.HeapInuse, before.HeapInuse),
		totalAllocDelta:       after.TotalAlloc - before.TotalAlloc,
		mallocsDelta:          after.Mallocs - before.Mallocs,
		phase1Checkpoints:     probe.phase1Checkpoints,
		phase2Checkpoints:     probe.phase2Checkpoints,
		sampleCount:           probe.sampleCount,
		spilledFileObserved:   probe.spilledFileObserved.Load(),
	}
}

func verifyStreamedXLSX(t *testing.T, xlsxPath string, wantDataRows int) {
	t.Helper()
	require.NotEmpty(t, xlsxPath, "expected streamed xlsx dump path")
	defer func() { _ = os.Remove(xlsxPath) }()

	zr, err := zip.OpenReader(xlsxPath)
	require.NoError(t, err)
	defer func() { _ = zr.Close() }()

	entries := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		entries[f.Name] = f
	}
	for _, required := range []string{
		"[Content_Types].xml",
		"_rels/.rels",
		"xl/workbook.xml",
		"xl/_rels/workbook.xml.rels",
		"xl/styles.xml",
		"xl/worksheets/sheet1.xml",
	} {
		require.Contains(t, entries, required, "missing OOXML part %s", required)
	}

	rc, err := entries["xl/worksheets/sheet1.xml"].Open()
	require.NoError(t, err)
	defer func() { _ = rc.Close() }()

	var (
		buf         = make([]byte, mockStreamScratchBytes)
		tail        []byte
		rowTag      = []byte("<row ")
		maskedBytes = []byte(e2eMaskedMarker)
		rawBytes    = []byte(e2eRawEmailPrefix)
		rowCount    int
		sawMasked   bool
		sawRawEmail bool
	)
	for {
		n, readErr := rc.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			rowCount += bytes.Count(chunk, rowTag)
			if !sawMasked && bytes.Contains(chunk, maskedBytes) {
				sawMasked = true
			}
			if !sawRawEmail && bytes.Contains(chunk, rawBytes) {
				sawRawEmail = true
			}
			if len(tail) > 0 {
				var boundary [2 * mockScanOverlapBytes]byte
				bn := copy(boundary[:], tail)
				bn += copy(boundary[bn:], chunk[:min(len(chunk), mockScanOverlapBytes)])
				// Count only boundary-spanning <row tags not already counted in tail or chunk.
				rowCount += bytes.Count(boundary[:bn], rowTag) -
					bytes.Count(tail, rowTag) -
					bytes.Count(chunk[:min(len(chunk), mockScanOverlapBytes)], rowTag)
				if !sawMasked && bytes.Contains(boundary[:bn], maskedBytes) {
					sawMasked = true
				}
				if !sawRawEmail && bytes.Contains(boundary[:bn], rawBytes) {
					sawRawEmail = true
				}
			}
			if len(chunk) >= mockScanOverlapBytes {
				tail = append(tail[:0], chunk[len(chunk)-mockScanOverlapBytes:]...)
			} else {
				combinedLen := len(tail) + len(chunk)
				if combinedLen > mockScanOverlapBytes {
					drop := combinedLen - mockScanOverlapBytes
					copy(tail, tail[drop:])
					tail = tail[:len(tail)-drop]
				}
				tail = append(tail, chunk...)
			}
		}
		if readErr == io.EOF {
			break
		}
		require.NoError(t, readErr)
	}

	require.Equal(t, wantDataRows+1, rowCount, "sheet1.xml must contain header row plus all data rows")
	require.True(t, sawMasked, "sheet1.xml must contain masked email marker")
	require.False(t, sawRawEmail, "sheet1.xml must not leak plaintext email")
}

func TestExportSharePointE2EMemoryProof(t *testing.T) {
	f := newPGExportFixture(t)

	// Keep FramedSpool's production 20 MiB frame size with a 2 MiB RAM cap so
	// every format spills to <DataDir>/tmp during Phase 1 and streams through
	// ReadAt into 20 MiB Microsoft Graph HTTP upload chunks in Phase 2.
	f.service.exportSpoolOptions = func(format v1pb.ExportFormat, tempDir string, maxLogicalBytes int64) export.SpoolOptions {
		return export.SpoolOptions{
			TempDir:              tempDir,
			DisableCompression:   format == v1pb.ExportFormat_XLSX,
			FrameSize:            export.DefaultSpoolFrameSize,
			MaxMemoryBytes:       2 << 20,
			MaxLogicalBytes:      maxLogicalBytes,
			FreeDiskReserveBytes: -1,
		}
	}

	// Outbound transport: real sharepoint.*graphClient over HTTP/TCP against a
	// zero-retention streaming mock Microsoft Graph server.
	graph := newStreamingMockGraphServer(t)
	f.service.newSharePointClient = func(sharepoint.Config) (sharepoint.Client, error) {
		return sharepoint.NewGraphClientForTest(graph.URL(), graph.Client()), nil
	}

	// Inbound transport: real Connect HTTP/TCP handler and client.
	connectServer := connect.NewServer(func(next connect.ServerFunc) connect.ServerFunc {
		return func(ctx context.Context, spec connect.Spec, stream connect.ServerStream) error {
			ctx = context.WithValue(ctx, common.WorkspaceIDContextKey, "default")
			ctx = context.WithValue(ctx, common.UserContextKey, &store.UserMessage{Email: "exporter@example.com"})
			return next(ctx, spec, stream)
		}
	})
	v1connect.RegisterSQLServiceHandler(connectServer, f.service)
	mux := http.NewServeMux()
	connecthttp.Mount(mux, connectServer)
	rpcServer := httptest.NewServer(mux)
	t.Cleanup(rpcServer.Close)
	rpcClient := v1connect.NewSQLServiceClient(connect.NewClient(connecthttp.NewTransport(rpcServer.Client(), rpcServer.URL, connecthttp.WithReadMaxBytes(0))))

	// Populate 250,000 rows once so all subtests scan the same indexed table
	// with realistic columns and incompressible payload segments (ensuring both
	// zstd-compressed spools spill past 2 MiB and XLSX exceeds the 4 MiB simple
	// upload threshold).
	_, err := f.targetDB.ExecContext(f.ctx, `
		CREATE TABLE public.export_records (
			id bigint PRIMARY KEY,
			email text NOT NULL,
			name text NOT NULL,
			dept text NOT NULL,
			amount float8 NOT NULL,
			created_at timestamptz NOT NULL,
			payload text NOT NULL
		);
		INSERT INTO public.export_records (id, email, name, dept, amount, created_at, payload)
		SELECT
			g,
			'secret.user.' || g || '@example.com',
			'User ' || g,
			CASE g % 4 WHEN 0 THEN 'engineering' WHEN 1 THEN 'finance' WHEN 2 THEN 'sales' ELSE 'ops' END,
			(g % 10000) / 100.0,
			TIMESTAMP WITH TIME ZONE '2026-01-01 00:00:00+00' + (g || ' seconds')::interval,
			md5(g::text) || '-' || md5((g * 31)::text) || '-' || repeat('p', 130)
		FROM generate_series(1, 250000) AS g;
	`)
	require.NoError(t, err)
	require.NoError(t, f.syncer.SyncDatabaseSchema(f.ctx, f.database))

	maskingPolicy, err := protojson.Marshal(&storepb.MaskingRulePolicy{
		Rules: []*storepb.MaskingRulePolicy_MaskingRule{{
			Id:        "mask-email",
			Condition: &expr.Expr{Expression: `resource.column_name == "email"`},
			Algorithm: &storepb.Algorithm{
				Mask: &storepb.Algorithm_FullMask_{
					FullMask: &storepb.Algorithm_FullMask{Substitution: e2eMaskedMarker},
				},
			},
		}},
	})
	require.NoError(t, err)
	_, err = f.stores.CreatePolicy(f.ctx, &store.PolicyMessage{
		Workspace:    "default",
		ResourceType: storepb.Policy_WORKSPACE,
		Resource:     common.FormatWorkspace("default"),
		Type:         storepb.Policy_MASKING_RULE,
		Payload:      string(maskingPolicy),
		Enforce:      true,
	})
	require.NoError(t, err)

	runExport := func(t *testing.T, label string, format v1pb.ExportFormat, rowCount int) (*streamedFileStats, exportMemReport) {
		t.Helper()
		graph.resetRun()
		stmt := fmt.Sprintf(
			"SELECT id, email, name, dept, amount, created_at, payload FROM public.export_records WHERE id <= %d",
			rowCount,
		)
		var resp *v1pb.ExportResponse
		report := measureExportMemory(t, f.dataDir, graph, func() error {
			var callErr error
			resp, callErr = rpcClient.Export(context.Background(), &v1pb.ExportRequest{
				Name:        f.exportRes,
				Statement:   stmt,
				Format:      format,
				Destination: v1pb.ExportDestination_SHAREPOINT,
				Limit:       0,
			})
			return callErr
		})

		require.Empty(t, graph.protocolErrors(), "Graph HTTP protocol errors")
		require.NotNil(t, resp)
		require.Empty(t, resp.Content)
		require.True(t, strings.HasPrefix(resp.Uri, exportFixtureSharePointURL+"/"), "unexpected SharePoint URI %q", resp.Uri)

		stats := graph.latestResultFile()
		require.NotNil(t, stats, "expected uploaded result file for %s", label)
		require.True(t, stats.usedSession, "%s must upload via createUploadSession", label)
		require.GreaterOrEqual(t, stats.chunkCount, 1, "%s must upload at least 1 Content-Range chunk", label)
		require.True(t, report.spilledFileObserved, "%s must spill FramedSpool to <DataDir>/tmp", label)
		require.GreaterOrEqual(t, report.phase1Checkpoints, 1, "%s must sample Phase 1 live heap", label)
		require.GreaterOrEqual(t, report.phase2Checkpoints, 1, "%s must sample Phase 2 live heap", label)

		t.Logf("[%s] rows=%d uploaded=%.2f MiB chunks=%d dur=%s | liveAllocDelta p1=%.2f p2=%.2f peak=%.2f MiB | liveInuseDelta p1=%.2f p2=%.2f peak=%.2f MiB | sampledPeakInuseDelta=%.2f MiB | afterInuseDelta=%.2f MiB | totalAlloc=%.2f MiB | checkpoints(p1=%d,p2=%d,samples=%d)",
			label,
			rowCount,
			float64(stats.totalBytes)/(1<<20),
			stats.chunkCount,
			report.duration.Round(time.Millisecond),
			float64(report.phase1LiveAllocDelta)/(1<<20),
			float64(report.phase2LiveAllocDelta)/(1<<20),
			float64(report.peakLiveAllocDelta)/(1<<20),
			float64(report.phase1LiveInuseDelta)/(1<<20),
			float64(report.phase2LiveInuseDelta)/(1<<20),
			float64(report.peakLiveInuseDelta)/(1<<20),
			float64(report.peakSampledInuseDelta)/(1<<20),
			float64(report.afterInuseDelta)/(1<<20),
			float64(report.totalAllocDelta)/(1<<20),
			report.phase1Checkpoints,
			report.phase2Checkpoints,
			report.sampleCount,
		)

		return stats, report
	}

	const maxPeakLiveHeapDelta = int64(100 << 20)

	t.Run("all_4_formats_100k_rows_disk_spill_and_masking", func(t *testing.T) {
		const wantRows = 100_000
		formats := []v1pb.ExportFormat{
			v1pb.ExportFormat_CSV,
			v1pb.ExportFormat_JSON,
			v1pb.ExportFormat_SQL,
			v1pb.ExportFormat_XLSX,
		}
		for _, format := range formats {
			t.Run(format.String(), func(t *testing.T) {
				stats, report := runExport(t, "100k-"+format.String(), format, wantRows)

				switch format {
				case v1pb.ExportFormat_CSV:
					require.Equal(t, "statement-1.result.csv", stats.name)
					require.Greater(t, stats.totalBytes, int64(20<<20))
					require.GreaterOrEqual(t, stats.chunkCount, 2)
					require.Equal(t, int64(wantRows), stats.newlineCount)
					require.True(t, strings.HasPrefix(string(stats.firstWindow), "id,email,name,dept,amount,created_at,payload\n"))
					require.True(t, stats.sawMasked)
					require.False(t, stats.sawRawEmail)
				case v1pb.ExportFormat_JSON:
					require.Equal(t, "statement-1.result.json", stats.name)
					require.Greater(t, stats.totalBytes, int64(20<<20))
					require.GreaterOrEqual(t, stats.chunkCount, 2)
					require.True(t, strings.HasPrefix(strings.TrimSpace(string(stats.firstWindow)), "["))
					require.True(t, strings.HasSuffix(strings.TrimSpace(string(stats.lastWindow)), "]"))
					require.True(t, stats.sawMasked)
					require.False(t, stats.sawRawEmail)
				case v1pb.ExportFormat_SQL:
					require.Equal(t, "statement-1.result.sql", stats.name)
					require.Greater(t, stats.totalBytes, int64(20<<20))
					require.GreaterOrEqual(t, stats.chunkCount, 2)
					require.Equal(t, int64(wantRows-1), stats.newlineCount)
					require.True(t, strings.HasPrefix(string(stats.firstWindow), `INSERT INTO "public"."export_records"`))
					require.True(t, strings.HasSuffix(strings.TrimSpace(string(stats.lastWindow)), ");"))
					require.True(t, stats.sawMasked)
					require.False(t, stats.sawRawEmail)
				case v1pb.ExportFormat_XLSX:
					require.Equal(t, "statement-1.result.xlsx", stats.name)
					require.Greater(t, stats.totalBytes, int64(4<<20))
					require.True(t, bytes.HasPrefix(stats.firstWindow, []byte{'P', 'K', 0x03, 0x04}), "XLSX must start with ZIP local file header")
					verifyStreamedXLSX(t, stats.diskPath, wantRows)
				default:
					require.FailNowf(t, "unexpected format", "%v", format)
				}

				require.Less(t, report.peakLiveAllocDelta, maxPeakLiveHeapDelta, "%s peak live HeapAlloc delta must stay under 100 MiB", format)
				require.Less(t, report.peakLiveInuseDelta, maxPeakLiveHeapDelta, "%s peak live HeapInuse delta must stay under 100 MiB", format)
				require.Less(t, report.afterInuseDelta, maxPeakLiveHeapDelta, "%s post-export HeapInuse delta must stay bounded", format)
			})
		}
	})

	t.Run("O1_scaling_invariance_50k_vs_250k_rows", func(t *testing.T) {
		stats50k, report50k := runExport(t, "scale-50k-CSV", v1pb.ExportFormat_CSV, 50_000)
		stats250k, report250k := runExport(t, "scale-250k-CSV", v1pb.ExportFormat_CSV, 250_000)

		require.Equal(t, int64(50_000), stats50k.newlineCount)
		require.Equal(t, int64(250_000), stats250k.newlineCount)
		require.True(t, stats50k.sawMasked)
		require.False(t, stats50k.sawRawEmail)
		require.True(t, stats250k.sawMasked)
		require.False(t, stats250k.sawRawEmail)

		require.Greater(t, stats50k.totalBytes, int64(12<<20), "50k CSV export should exceed 12 MiB")
		require.Greater(t, stats250k.totalBytes, int64(60<<20), "250k CSV export should exceed 60 MiB")
		require.Equal(t, 4, stats250k.chunkCount, "250k CSV (~65 MiB) must span 4 separate 20 MiB Graph PUT chunks")

		sizeRatio := float64(stats250k.totalBytes) / float64(stats50k.totalBytes)
		t.Logf("[O(1) scaling] bytes 50k=%.2f MiB -> 250k=%.2f MiB (%.2fx) | peakLiveAllocDelta 50k=%.2f MiB -> 250k=%.2f MiB | peakLiveInuseDelta 50k=%.2f MiB -> 250k=%.2f MiB",
			float64(stats50k.totalBytes)/(1<<20),
			float64(stats250k.totalBytes)/(1<<20),
			sizeRatio,
			float64(report50k.peakLiveAllocDelta)/(1<<20),
			float64(report250k.peakLiveAllocDelta)/(1<<20),
			float64(report50k.peakLiveInuseDelta)/(1<<20),
			float64(report250k.peakLiveInuseDelta)/(1<<20),
		)

		require.InDelta(t, 5.0, sizeRatio, 0.15, "uploaded byte size must scale ~5x from 50k to 250k rows")
		require.Less(t, report250k.peakLiveAllocDelta, maxPeakLiveHeapDelta, "250k-row peak live HeapAlloc delta must stay under 100 MiB")
		require.Less(t, report250k.peakLiveInuseDelta, maxPeakLiveHeapDelta, "250k-row peak live HeapInuse delta must stay under 100 MiB")

		// A 5x larger export (~13 MiB -> ~65 MiB) caps at the same 20 MiB frame
		// and upload chunk ceiling rather than scaling linearly with row count.
		const maxConstantGrowth = int64(50 << 20)
		require.Less(t, report250k.peakLiveAllocDelta-report50k.peakLiveAllocDelta, maxConstantGrowth,
			"peak live HeapAlloc delta must remain flat within a constant bound across 5x dataset growth")
		require.Less(t, report250k.peakLiveInuseDelta-report50k.peakLiveInuseDelta, maxConstantGrowth,
			"peak live HeapInuse delta must remain flat within a constant bound across 5x dataset growth")
	})
}
