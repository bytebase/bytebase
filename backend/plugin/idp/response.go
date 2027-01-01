package idp

import (
	"net/http"
	"net/http/httptrace"
	"sync/atomic"

	"github.com/pkg/errors"
	"golang.org/x/oauth2"
)

// loggableErrorCodes are the OAuth2 error codes that are safe to log: those of
// RFC 6749, and those GitHub documents for its token endpoint.
var loggableErrorCodes = map[string]bool{
	"invalid_request":              true,
	"invalid_client":               true,
	"invalid_grant":                true,
	"invalid_scope":                true,
	"unauthorized_client":          true,
	"unsupported_grant_type":       true,
	"access_denied":                true,
	"server_error":                 true,
	"temporarily_unavailable":      true,
	"bad_verification_code":        true,
	"incorrect_client_credentials": true,
	"redirect_uri_mismatch":        true,
	"unverified_user_email":        true,
}

// ResponseRecorder is a transport that notes how far a provider's response got.
// Until a response begins, an error describes the connection and is safe to log.
// After that, the HTTP, OAuth2, OIDC and JSON libraries can quote the response in
// it, so errors from reading or decoding the body must go through Error too.
type ResponseRecorder struct {
	transport http.RoundTripper
	began     atomic.Bool
	status    atomic.Int64
}

// RecordResponses returns a copy of client for one operation, and the recorder
// of its responses.
func RecordResponses(client *http.Client) (*http.Client, *ResponseRecorder) {
	transport := client.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	recorder := &ResponseRecorder{transport: transport}
	recording := *client
	recording.Transport = recorder
	return &recording, recorder
}

// RoundTrip implements [http.RoundTripper].
func (r *ResponseRecorder) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx := httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
		GotFirstResponseByte: func() { r.began.Store(true) },
	})
	resp, err := r.transport.RoundTrip(req.WithContext(ctx))
	if err != nil {
		return nil, err
	}
	r.began.Store(true)
	r.status.Store(int64(resp.StatusCode))
	return resp, nil
}

// Error returns err, the failure of the recorded operation, in a form that is
// safe to log. endpoint names what was called.
func (r *ResponseRecorder) Error(endpoint string, err error) error {
	if !r.began.Load() {
		return err
	}
	status := r.status.Load()
	if status == 0 {
		return errors.Errorf("%s returned an invalid HTTP response", endpoint)
	}
	var retrieveErr *oauth2.RetrieveError
	if errors.As(err, &retrieveErr) && retrieveErr.ErrorCode != "" {
		if !loggableErrorCodes[retrieveErr.ErrorCode] {
			return errors.Errorf("%s returned status %d with an unknown error code", endpoint, status)
		}
		return errors.Errorf("%s returned status %d %q", endpoint, status, retrieveErr.ErrorCode)
	}
	return errors.Errorf("%s returned an unusable response with status %d", endpoint, status)
}
