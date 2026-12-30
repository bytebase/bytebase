package ai

import (
	"context"
	"time"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// Usage says what a caller's requests are for, and where to record them.
type Usage struct {
	Recorder  UsageRecorder
	Workspace string
	// Actor is users/{email} of the person who asked, or empty when no person did.
	Actor     string
	ProjectID string
	Feature   storepb.AIUsage_Feature
	// Session is the piece of work the requests belong to, such as one review
	// run, or empty when there is none.
	Session string
}

// UsageRecorder records the requests that Chat sent.
type UsageRecorder interface {
	// Record must not wait, since Chat calls it before it returns the reply.
	Record(ctx context.Context, request *SentRequest)
}

// SentRequest is one request to a provider.
type SentRequest struct {
	Usage Usage
	// StartTime is when the request entered the HTTP client.
	StartTime time.Time
	Provider  storepb.AISetting_Provider
	Model     string
	// Failed is false for a request that the caller canceled.
	Failed bool
	// A token count is nil when the provider did not report it. Input includes
	// the cached and cache-write tokens, and output the reasoning.
	//
	// The provider spends tokens on a reply that the adapter rejects too, so an
	// adapter sets the counts before it returns any error about the reply. That
	// includes an error of json.Unmarshal, which decodes the other fields after
	// one of the wrong type.
	InputTokens       *int32
	CachedInputTokens *int32
	CacheWriteTokens  *int32
	OutputTokens      *int32
}
