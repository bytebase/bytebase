package sharepoint

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/pkg/errors"
)

// UploadChunkSize is the upload session chunk size (20 MiB). Graph requires
// upload chunks to be multiples of 320 KiB and smaller than 60 MiB. Each chunk
// pays a fixed round trip, so larger chunks upload faster; chunks above 20 MiB
// measured no faster and resend more after a stalled request.
const UploadChunkSize = 64 * 320 * 1024

const (
	graphBaseURL = "https://graph.microsoft.com/v1.0"
	graphScope   = "https://graph.microsoft.com/.default"
	// Files up to this size upload in one request; larger files use a
	// resumable upload session.
	simpleUploadMaxSize  = 4 << 20
	maxConcurrentUploads = 4
	maxAttempts          = 5
	requestTimeout       = 5 * time.Minute
	// reconcileGrace bounds how long reconciliation keeps checking an upload
	// after the export's request ends.
	reconcileGrace = 30 * time.Second
	// recentResolveTTL bounds how long ResolveRecent reuses a resolution, so a
	// batch export resolves its destination once.
	recentResolveTTL = time.Minute
)

var aadstsPattern = regexp.MustCompile(`AADSTS\d+`)

type tokenSource func(ctx context.Context) (string, error)

type graphClient struct {
	baseURL              string
	clientID             string
	token                tokenSource
	httpClient           *http.Client
	chunkSize            int
	simpleUploadMaxSize  int
	maxConcurrentUploads int
	maxAttempts          int
	wait                 func(ctx context.Context, d time.Duration) error
	reconcileGrace       time.Duration
	// now is time.Now when nil.
	now func() time.Time

	recentMu sync.Mutex
	// recent maps canonical URLs to resolutions made within recentResolveTTL.
	recent map[string]recentLocation
}

type recentLocation struct {
	location Location
	expires  time.Time
}

func newGraphClient(cfg Config) (Client, error) {
	if cfg.TenantID == "" || cfg.ClientID == "" || cfg.ClientSecret == "" {
		return nil, errors.New("SharePoint requires a tenant ID, client ID, and client secret")
	}
	cred, err := azidentity.NewClientSecretCredential(cfg.TenantID, cfg.ClientID, cfg.ClientSecret, nil)
	if err != nil {
		return nil, errors.Wrapf(ErrCredential, "invalid application configuration: %v", err)
	}
	return &graphClient{
		baseURL:              graphBaseURL,
		clientID:             cfg.ClientID,
		token:                credentialTokenSource(cred),
		httpClient:           &http.Client{Timeout: requestTimeout},
		chunkSize:            UploadChunkSize,
		simpleUploadMaxSize:  simpleUploadMaxSize,
		maxConcurrentUploads: maxConcurrentUploads,
		maxAttempts:          maxAttempts,
		wait:                 sleepContext,
		reconcileGrace:       reconcileGrace,
	}, nil
}

// NewGraphClientForTest returns a production-configured Graph Client pointed at
// baseURL with a static bearer token so cross-package tests can exercise real
// HTTP chunked uploads without Entra credentials.
func NewGraphClientForTest(baseURL string, httpClient *http.Client) Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: requestTimeout}
	}
	return &graphClient{
		baseURL:              strings.TrimRight(baseURL, "/"),
		clientID:             "test-client-id",
		token:                func(context.Context) (string, error) { return "test-token", nil },
		httpClient:           httpClient,
		chunkSize:            UploadChunkSize,
		simpleUploadMaxSize:  simpleUploadMaxSize,
		maxConcurrentUploads: maxConcurrentUploads,
		maxAttempts:          maxAttempts,
		wait:                 sleepContext,
		reconcileGrace:       reconcileGrace,
	}
}

func credentialTokenSource(cred azcore.TokenCredential) tokenSource {
	return func(ctx context.Context) (string, error) {
		token, err := cred.GetToken(ctx, policy.TokenRequestOptions{Scopes: []string{graphScope}})
		if err == nil {
			return token.Token, nil
		}
		var authErr *azidentity.AuthenticationFailedError
		if errors.As(err, &authErr) && (authErr.RawResponse == nil || authErr.RawResponse.StatusCode < http.StatusInternalServerError) {
			// Report only the Entra error code; the full error is verbose.
			if code := aadstsPattern.FindString(authErr.Error()); code != "" {
				return "", errors.Wrap(ErrCredential, code)
			}
			return "", errors.WithStack(ErrCredential)
		}
		return "", errors.Wrap(err, "failed to get a Microsoft Entra token")
	}
}

func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

type driveItem struct {
	ID     string    `json:"id"`
	WebURL string    `json:"webUrl"`
	Size   int64     `json:"size"`
	Folder *struct{} `json:"folder"`
	Root   *struct{} `json:"root"`

	ParentReference struct {
		DriveID string `json:"driveId"`
	} `json:"parentReference"`
	CreatedBy struct {
		Application *struct {
			ID string `json:"id"`
		} `json:"application"`
	} `json:"createdBy"`
}

func (c *graphClient) Resolve(ctx context.Context, canonicalURL string) (*Location, error) {
	canonical, err := NormalizeURL(canonicalURL)
	if err != nil {
		return nil, err
	}
	return c.resolveCanonical(ctx, canonical)
}

func (c *graphClient) ResolveRecent(ctx context.Context, canonicalURL string) (*Location, error) {
	canonical, err := NormalizeURL(canonicalURL)
	if err != nil {
		return nil, err
	}
	c.recentMu.Lock()
	entry, ok := c.recent[canonical]
	c.recentMu.Unlock()
	if ok && c.clock().Before(entry.expires) {
		loc := entry.location
		loc.reused = true
		return &loc, nil
	}
	return c.resolveCanonical(ctx, canonical)
}

// resolveCanonical resolves a URL NormalizeURL returned and records the
// outcome for ResolveRecent.
func (c *graphClient) resolveCanonical(ctx context.Context, canonical string) (*Location, error) {
	loc, err := c.lookup(ctx, canonical)
	if err != nil {
		c.forget(canonical)
		return nil, err
	}
	c.recentMu.Lock()
	if c.recent == nil {
		c.recent = map[string]recentLocation{}
	}
	c.recent[canonical] = recentLocation{location: *loc, expires: c.clock().Add(recentResolveTTL)}
	c.recentMu.Unlock()
	return loc, nil
}

func (c *graphClient) forget(canonical string) {
	c.recentMu.Lock()
	defer c.recentMu.Unlock()
	delete(c.recent, canonical)
}

func (c *graphClient) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

func (c *graphClient) lookup(ctx context.Context, canonical string) (*Location, error) {
	u, err := url.Parse(canonical)
	if err != nil {
		return nil, errors.Wrap(err, "invalid SharePoint URL")
	}
	// /shares accepts the URL with unescaped spaces.
	shareID := "u!" + base64.RawURLEncoding.EncodeToString([]byte("https://"+u.Host+u.Path))
	var item driveItem
	if err := c.graphJSON(ctx, http.MethodGet, "/shares/"+shareID+"/driveItem?$select=id,webUrl,folder,root,parentReference", nil, &item); err != nil {
		return nil, errors.Wrapf(err, "failed to resolve %s", canonical)
	}
	if item.Folder == nil && item.Root == nil {
		return nil, errors.Wrap(ErrNotFolder, canonical)
	}
	if item.ID == "" || item.ParentReference.DriveID == "" {
		return nil, errors.Errorf("Microsoft Graph did not return the document library of %s", canonical)
	}
	return &Location{DriveID: item.ParentReference.DriveID, ItemID: item.ID, WebURL: item.WebURL, url: canonical}, nil
}

func (c *graphClient) Upload(ctx context.Context, loc *Location, folderName string, files []File) (*Folder, error) {
	if loc == nil || loc.DriveID == "" || loc.ItemID == "" {
		return nil, errors.New("the SharePoint destination is not resolved")
	}
	if folderName == "" {
		return nil, errors.New("the SharePoint folder name is empty")
	}
	seen := make(map[string]bool, len(files))
	for _, file := range files {
		key := strings.ToLower(file.Name)
		if file.Name == "" || seen[key] {
			return nil, errors.Errorf("invalid or duplicate export file name %q", file.Name)
		}
		if size := file.contentSource().Size(); size < 0 {
			return nil, &nothingUploadedError{err: errors.Errorf("invalid export file size %d for %q", size, file.Name)}
		}
		seen[key] = true
	}

	folder, err := c.uploadFiles(ctx, loc, folderName, files)
	if err == nil || !errors.Is(err, ErrNotFoundOrNoAccess) {
		return folder, err
	}
	c.forget(loc.url)
	if !loc.reused || !errors.Is(err, ErrNothingUploaded) {
		return nil, err
	}
	// The destination may have been deleted or recreated at the same URL since
	// the reused resolution.
	fresh, err := c.resolveCanonical(ctx, loc.url)
	if err != nil {
		return nil, &nothingUploadedError{err: err}
	}
	return c.uploadFiles(ctx, fresh, folderName, files)
}

// uploadFiles addresses files by path, so the first file to arrive creates the
// export folder.
func (c *graphClient) uploadFiles(ctx context.Context, loc *Location, folderName string, files []File) (*Folder, error) {
	folderPath := itemPath(loc.DriveID, loc.ItemID) + ":/" + escapeSegment(folderName) + "/"
	uploadCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
		// Graph creates nothing for a request it rejects, the folder included,
		// so nothing was uploaded when every attempted file left nothing
		// uploaded. A Graph rejection lets the other uploads finish rather than
		// canceling them, because a canceled upload may have been committed.
		attempted, notUploaded int
	)
	slots := make(chan struct{}, max(c.maxConcurrentUploads, 1))
	// Limit large upload sessions to one at a time so concurrent multi-statement
	// exports keep at most one UploadChunkSize buffer in memory.
	largeUploadSem := make(chan struct{}, 1)
	for _, file := range files {
		slots <- struct{}{}
		mu.Lock()
		stop := firstErr != nil || uploadCtx.Err() != nil
		if !stop {
			attempted++
		}
		mu.Unlock()
		if stop {
			<-slots
			break
		}
		wg.Go(func() {
			defer func() { <-slots }()
			fileNotUploaded, cancelOthers, releaseLarge, err := c.uploadFile(uploadCtx, folderPath, file, largeUploadSem)
			if releaseLarge != nil {
				// Release after recording firstErr and canceling uploadCtx so
				// waiting large uploads see the canceled context and do not
				// race to start sessions or overwrite firstErr.
				defer releaseLarge()
			}
			if err == nil {
				return
			}
			mu.Lock()
			if fileNotUploaded {
				notUploaded++
			}
			if firstErr == nil {
				firstErr = err
			}
			if cancelOthers {
				cancel()
			}
			mu.Unlock()
		})
	}
	wg.Wait()
	if firstErr != nil {
		if notUploaded == attempted {
			return nil, &nothingUploadedError{err: firstErr}
		}
		return nil, firstErr
	}
	if attempted < len(files) {
		if attempted == 0 {
			return nil, &nothingUploadedError{err: ctx.Err()}
		}
		return nil, ctx.Err()
	}
	return &Folder{Name: folderName, WebURL: strings.TrimRight(loc.WebURL, "/") + "/" + url.PathEscape(folderName)}, nil
}

type notUploadedError struct{ err error }

func (e *notUploadedError) Error() string { return e.err.Error() }
func (e *notUploadedError) Unwrap() error { return e.err }

// uploadFile reports whether the file left nothing uploaded, whether other
// in-flight uploads should be canceled, any large-upload semaphore release
// callback that the caller must invoke after canceling, and any error.
func (c *graphClient) uploadFile(ctx context.Context, folderPath string, file File, largeUploadSem chan struct{}) (bool, bool, func(), error) {
	releaseLarge, err := c.putFile(ctx, folderPath, file, largeUploadSem)
	if err == nil {
		return false, false, releaseLarge, nil
	}
	var localErr *notUploadedError
	if errors.As(err, &localErr) {
		return true, true, releaseLarge, errors.Wrapf(localErr.err, "failed to upload %q", file.Name)
	}
	if statusOf(err) == http.StatusConflict {
		return false, true, releaseLarge, c.reconcile(ctx, folderPath, file, false)
	}
	var unknown *unknownOutcomeError
	var graphErr *graphError
	if errors.As(err, &unknown) || (errors.As(err, &graphErr) && graphErr.afterUnknownOutcome) {
		return false, true, releaseLarge, c.reconcile(ctx, folderPath, file, true)
	}
	rejected := errors.Is(err, ErrNotFoundOrNoAccess) || errors.Is(err, ErrCredential) || errors.Is(err, ErrStorageFull)
	return rejected, !rejected, releaseLarge, errors.Wrapf(err, "failed to upload %q", file.Name)
}

func (c *graphClient) putFile(ctx context.Context, folderPath string, file File, largeUploadSem chan struct{}) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, &notUploadedError{err: err}
	}
	src := file.contentSource()
	size := src.Size()
	if size < 0 {
		return nil, &notUploadedError{err: errors.Errorf("invalid export file size %d", size)}
	}
	target := folderPath + escapeSegment(file.Name) + ":"
	if size <= int64(c.simpleUploadMaxSize) {
		buf := make([]byte, size)
		if err := readFullAt(src, buf, 0); err != nil {
			return nil, &notUploadedError{err: err}
		}
		if err := ctx.Err(); err != nil {
			return nil, &notUploadedError{err: err}
		}
		err := c.graphRaw(ctx, http.MethodPut, target+"/content?@microsoft.graph.conflictBehavior=fail", buf)
		if err != nil {
			var unknown *unknownOutcomeError
			if !errors.As(err, &unknown) && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
				return nil, &notUploadedError{err: err}
			}
			return nil, err
		}
		return nil, nil
	}
	select {
	case largeUploadSem <- struct{}{}:
	case <-ctx.Done():
		return nil, &notUploadedError{err: ctx.Err()}
	}
	if err := ctx.Err(); err != nil {
		<-largeUploadSem
		return nil, &notUploadedError{err: err}
	}
	releaseLarge := func() { <-largeUploadSem }
	body := map[string]any{"item": map[string]any{"@microsoft.graph.conflictBehavior": "fail"}}
	var session struct {
		UploadURL string `json:"uploadUrl"`
	}
	if err := c.graphJSON(ctx, http.MethodPost, target+"/createUploadSession", body, &session); err != nil {
		if statusOf(err) == http.StatusConflict {
			return releaseLarge, err
		}
		// createUploadSession never creates a file item, so failures here leave
		// nothing uploaded even after a retried 5xx or canceled request.
		if errors.Is(err, ErrNotFoundOrNoAccess) || errors.Is(err, ErrCredential) || errors.Is(err, ErrStorageFull) {
			var graphErr *graphError
			if errors.As(err, &graphErr) {
				graphErr.afterUnknownOutcome = false
			}
			return releaseLarge, err
		}
		return releaseLarge, &notUploadedError{err: err}
	}
	if session.UploadURL == "" {
		return releaseLarge, &notUploadedError{err: errors.New("Microsoft Graph did not return an upload session")}
	}
	return releaseLarge, c.uploadChunks(ctx, session.UploadURL, src, size)
}

func readFullAt(src ContentSource, dst []byte, offset int64) error {
	for read := 0; read < len(dst); {
		n, err := src.ReadAt(dst[read:], offset+int64(read))
		read += n
		if err == nil {
			if n == 0 {
				return io.ErrNoProgress
			}
			continue
		}
		if errors.Is(err, io.EOF) {
			if read == len(dst) {
				return nil
			}
			return io.ErrUnexpectedEOF
		}
		return err
	}
	return nil
}

// uploadChunks uploads src to an upload session. The upload URL is
// pre-authenticated, so it is sent without a token and kept out of errors.
func (c *graphClient) uploadChunks(ctx context.Context, uploadURL string, src ContentSource, total int64) error {
	chunkSize := int64(c.chunkSize)
	// Bound the loop in case the session keeps asking for the same range.
	maxRequests := 2*(total/chunkSize+1) + int64(c.maxAttempts)
	chunkBuf := make([]byte, min(chunkSize, total))
	var offset int64
	for range maxRequests {
		end := min(offset+chunkSize, total)
		chunk := chunkBuf[:end-offset]
		if err := readFullAt(src, chunk, offset); err != nil {
			return &notUploadedError{err: err}
		}
		if err := ctx.Err(); err != nil {
			return &notUploadedError{err: err}
		}
		header := http.Header{}
		header.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, end-1, total))
		resp, err := c.send(ctx, http.MethodPut, uploadURL, chunk, header, false)
		if err != nil {
			var unknown *unknownOutcomeError
			if !errors.As(err, &unknown) && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
				return &notUploadedError{err: err}
			}
			return err
		}
		switch resp.status {
		case http.StatusOK, http.StatusCreated:
			return nil
		case http.StatusAccepted:
			offset, err = nextExpectedOffset(resp.body, end)
		case http.StatusRequestedRangeNotSatisfiable:
			// The previous attempt of this chunk may have been received.
			offset, err = c.uploadSessionOffset(ctx, uploadURL)
		case http.StatusNotFound:
			// The session is gone, possibly because the last chunk completed it.
			return &unknownOutcomeError{cause: errors.New("the upload session no longer exists")}
		default:
			return newGraphError(resp)
		}
		if err != nil {
			return err
		}
		if offset < 0 || offset >= total {
			return &unknownOutcomeError{cause: errors.Errorf("the upload session expects an invalid offset %d", offset)}
		}
	}
	return &unknownOutcomeError{cause: errors.New("the upload session did not complete")}
}

func (c *graphClient) uploadSessionOffset(ctx context.Context, uploadURL string) (int64, error) {
	resp, err := c.send(ctx, http.MethodGet, uploadURL, nil, nil, false)
	if err != nil {
		return 0, err
	}
	if resp.status != http.StatusOK {
		return 0, &unknownOutcomeError{cause: newGraphError(resp)}
	}
	offset, err := nextExpectedOffset(resp.body, -1)
	if err != nil || offset < 0 {
		return 0, &unknownOutcomeError{cause: errors.New("the upload session status is invalid")}
	}
	return offset, nil
}

// nextExpectedOffset returns the start of the first range in an upload
// session's nextExpectedRanges, or fallback when there is none.
func nextExpectedOffset(body []byte, fallback int64) (int64, error) {
	var status struct {
		NextExpectedRanges []string `json:"nextExpectedRanges"`
	}
	if err := json.Unmarshal(body, &status); err != nil {
		return 0, errors.Wrap(err, "failed to parse the upload session status")
	}
	if len(status.NextExpectedRanges) == 0 {
		return fallback, nil
	}
	start, _, _ := strings.Cut(status.NextExpectedRanges[0], "-")
	offset, err := strconv.ParseInt(start, 10, 64)
	if err != nil {
		return 0, errors.Errorf("invalid upload range %q", status.NextExpectedRanges[0])
	}
	return offset, nil
}

// reconcile accepts an existing file as uploaded only if this application
// created it with the same size; export folder names are unique per export.
func (c *graphClient) reconcile(ctx context.Context, folderPath string, file File, outcomeUnknown bool) error {
	lookupCtx, stop := c.reconcileContext(ctx)
	defer stop()
	var item driveItem
	err := c.graphJSON(lookupCtx, http.MethodGet, folderPath+escapeSegment(file.Name)+"?$select=size,folder,createdBy", nil, &item)
	if err == nil && item.Folder == nil && item.Size == file.contentSource().Size() &&
		item.CreatedBy.Application != nil && strings.EqualFold(item.CreatedBy.Application.ID, c.clientID) {
		return nil
	}
	var unknown *unknownOutcomeError
	if outcomeUnknown || errors.As(err, &unknown) {
		return errors.Wrapf(ErrUnconfirmed, "file %q", file.Name)
	}
	if err != nil {
		return errors.Wrapf(err, "failed to check the existing file %q", file.Name)
	}
	return errors.Errorf("a different file named %q already exists in the SharePoint folder", file.Name)
}

// reconcileContext lets a reconciliation lookup outlive ctx by up to
// reconcileGrace, so an export canceled mid-upload still records whether each
// file in flight arrived instead of reporting it unconfirmed.
func (c *graphClient) reconcileContext(ctx context.Context) (context.Context, context.CancelFunc) {
	lookupCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	stopGrace := context.AfterFunc(ctx, func() {
		select {
		case <-lookupCtx.Done():
		case <-time.After(c.reconcileGrace):
			cancel()
		}
	})
	return lookupCtx, func() {
		stopGrace()
		cancel()
	}
}

func itemPath(driveID, itemID string) string {
	return "/drives/" + escapeSegment(driveID) + "/items/" + escapeSegment(itemID)
}

// escapeSegment escapes one path segment. Graph treats ":" as the start of
// path-based addressing, so it is escaped too.
func escapeSegment(s string) string {
	return strings.ReplaceAll(url.PathEscape(s), ":", "%3A")
}
