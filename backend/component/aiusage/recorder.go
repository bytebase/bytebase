// Package aiusage records the requests that Bytebase sends to AI providers.
package aiusage

import (
	"context"
	"log/slog"
	"time"

	"golang.org/x/sync/semaphore"

	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/component/productmetrics"
	"github.com/bytebase/bytebase/backend/plugin/ai"
	"github.com/bytebase/bytebase/backend/store"
)

const (
	// maxConcurrentWrites bounds the database connections that recording holds
	// when the metadata database stalls.
	maxConcurrentWrites = 16
	writeTimeout        = 5 * time.Second
)

type usageStore interface {
	AddAIUsage(ctx context.Context, request *store.AIRequestMessage) error
}

// Recorder saves the usage of each AI request. It is best effort, so that it
// never delays or fails the request: each write runs in the background without
// a retry, and a request that finds every write slot busy is dropped.
type Recorder struct {
	store   usageStore
	metrics *productmetrics.ProductMetrics
	slots   *semaphore.Weighted
}

// NewRecorder creates a recorder. All callers of AI in a server share one, so
// maxConcurrentWrites bounds the writes of the whole server.
func NewRecorder(stores *store.Store, metrics *productmetrics.ProductMetrics) *Recorder {
	return &Recorder{
		store:   stores,
		metrics: metrics,
		slots:   semaphore.NewWeighted(maxConcurrentWrites),
	}
}

// Record implements ai.UsageRecorder.
func (r *Recorder) Record(ctx context.Context, request *ai.SentRequest) {
	if !r.slots.TryAcquire(1) {
		r.metrics.RecordAIUsageWrite(productmetrics.ResultSkipped)
		slog.Warn("dropped the usage of an AI request because too many writes are in flight",
			slog.String("workspace", request.Usage.Workspace))
		return
	}
	go func() {
		defer r.slots.Release(1)
		r.write(ctx, request)
	}()
}

func (r *Recorder) write(ctx context.Context, request *ai.SentRequest) {
	// The caller's context usually ends as soon as the AI request does.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
	defer cancel()

	usage := request.Usage
	if err := r.store.AddAIUsage(ctx, &store.AIRequestMessage{
		Workspace:         usage.Workspace,
		StartTime:         request.StartTime,
		Actor:             usage.Actor,
		ProjectID:         usage.ProjectID,
		Feature:           usage.Feature,
		Session:           usage.Session,
		Provider:          request.Provider,
		Model:             request.Model,
		Failed:            request.Failed,
		InputTokens:       request.InputTokens,
		CachedInputTokens: request.CachedInputTokens,
		CacheWriteTokens:  request.CacheWriteTokens,
		OutputTokens:      request.OutputTokens,
	}); err != nil {
		r.metrics.RecordAIUsageWrite(productmetrics.ResultFailure)
		slog.Warn("failed to save the usage of an AI request",
			slog.String("workspace", usage.Workspace), log.BBError(err))
		return
	}
	r.metrics.RecordAIUsageWrite(productmetrics.ResultSuccess)
}
