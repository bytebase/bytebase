package aiusage

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"github.com/pkg/errors"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common/testcontainer"
	"github.com/bytebase/bytebase/backend/component/productmetrics"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/plugin/ai"
	"github.com/bytebase/bytebase/backend/store"
)

func TestMain(m *testing.M) { testcontainer.Main(m) }

type fakeStore func(ctx context.Context) error

func (f fakeStore) AddAIUsage(ctx context.Context, _ *store.AIRequestMessage) error {
	return f(ctx)
}

func newFakeRecorder(add fakeStore) *Recorder {
	recorder := NewRecorder(nil, productmetrics.New(nil, nil))
	recorder.store = add
	return recorder
}

// waitForWrites returns once every write that Record started has ended.
func waitForWrites(t *testing.T, recorder *Recorder) {
	t.Helper()
	require.NoError(t, recorder.slots.Acquire(t.Context(), maxConcurrentWrites))
	recorder.slots.Release(maxConcurrentWrites)
}

// writeCounts reads bytebase_ai_usage_record_total by result.
func writeCounts(recorder *Recorder) map[string]int {
	registry := prometheus.NewRegistry()
	registry.MustRegister(recorder.metrics)
	// The error is about the license metrics, which these tests do not set up.
	families, _ := registry.Gather()
	counts := make(map[string]int)
	for _, family := range families {
		if family.GetName() != "bytebase_ai_usage_record_total" {
			continue
		}
		for _, metric := range family.GetMetric() {
			for _, label := range metric.GetLabel() {
				if label.GetName() == "result" {
					counts[label.GetValue()] = int(metric.GetCounter().GetValue())
				}
			}
		}
	}
	return counts
}

func TestRecordSavesTheRequestOfACallerThatLeft(t *testing.T) {
	t.Parallel()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(t.Context(), `INSERT INTO workspace (resource_id) VALUES ('workspace-a')`)
	require.NoError(t, err)
	recorder := NewRecorder(stores, productmetrics.New(nil, nil))

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	recorder.Record(ctx, &ai.SentRequest{
		Usage: ai.Usage{
			Recorder:  recorder,
			Workspace: "workspace-a",
			Actor:     "users/ann@example.com",
			ProjectID: "project-a",
			Feature:   storepb.AIUsage_AI_SQL_REVIEW,
			Session:   "session-a",
		},
		StartTime:         time.Date(2026, 12, 29, 10, 5, 0, 0, time.UTC),
		Provider:          storepb.AISetting_CLAUDE,
		Model:             "model-a",
		Failed:            true,
		InputTokens:       new(int32(100)),
		CachedInputTokens: new(int32(20)),
		CacheWriteTokens:  new(int32(30)),
		OutputTokens:      new(int32(4)),
	})
	waitForWrites(t, recorder)
	require.Equal(t, map[string]int{"success": 1}, writeCounts(recorder))

	var record string
	require.NoError(t, db.QueryRowContext(t.Context(), `SELECT to_jsonb(ai_usage) - 'hour' || jsonb_build_object('hour', hour AT TIME ZONE 'UTC') FROM ai_usage`).Scan(&record))
	require.JSONEq(t, `{
		"workspace": "workspace-a", "hour": "2026-12-29T10:00:00", "actor": "users/ann@example.com", "project": "project-a",
		"feature": "AI_SQL_REVIEW", "session": "session-a", "provider": "CLAUDE", "model": "model-a",
		"requests": 1, "failed_requests": 1,
		"input_tokens": 100, "cached_input_tokens": 20, "cache_write_tokens": 30, "output_tokens": 4
	}`, record)
}

// The fakes in this file rely on this: the store returns the error of a refused
// write, and a stalled write ends with its context.
func TestStoreFailsAWriteAsTheFakesDo(t *testing.T) {
	t.Parallel()
	db, stores, _ := testcontainer.NewMetadataDB(t)
	request := &store.AIRequestMessage{Workspace: "missing", StartTime: time.Now()}
	require.ErrorContains(t, stores.AddAIUsage(t.Context(), request), "violates foreign key constraint")

	// The lock expires, so a write that ignores its context fails the test instead of hanging it.
	lockCtx, unlock := context.WithTimeout(t.Context(), 10*time.Second)
	defer unlock()
	tx, err := db.BeginTx(lockCtx, nil)
	require.NoError(t, err)
	defer tx.Rollback()
	_, err = tx.ExecContext(t.Context(), `LOCK TABLE ai_usage IN ACCESS EXCLUSIVE MODE`)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	require.ErrorIs(t, stores.AddAIUsage(ctx, request), context.DeadlineExceeded)
}

func TestRecordDoesNotDelayTheReply(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	recorder := newFakeRecorder(func(ctx context.Context) error {
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"done"}]}`))
	}))
	defer server.Close()

	setting := &storepb.AISetting{Provider: storepb.AISetting_CLAUDE, Endpoint: server.URL}
	response, err := ai.Chat(t.Context(), setting, ai.Usage{Recorder: recorder}, &v1pb.AIChatRequest{})
	require.NoError(t, err)
	require.Equal(t, "done", response.GetContent())
	require.Empty(t, writeCounts(recorder), "the write ended before the reply")

	close(release)
	waitForWrites(t, recorder)
	require.Equal(t, map[string]int{"success": 1}, writeCounts(recorder))
}

func TestRecordGivesUpOnAStalledDatabase(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		recorder := newFakeRecorder(func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		})
		start := time.Now()
		recorder.Record(t.Context(), &ai.SentRequest{})
		require.Empty(t, writeCounts(recorder))
		waitForWrites(t, recorder)
		require.Equal(t, 5*time.Second, time.Since(start))
		require.Equal(t, map[string]int{"failure": 1}, writeCounts(recorder))
	})
}

func TestRecordDropsTheRequestPastSixteenWrites(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		recorder := newFakeRecorder(func(context.Context) error {
			<-release
			return nil
		})
		for range 16 {
			recorder.Record(t.Context(), &ai.SentRequest{})
		}
		require.Empty(t, writeCounts(recorder))
		recorder.Record(t.Context(), &ai.SentRequest{})
		require.Equal(t, map[string]int{"skipped": 1}, writeCounts(recorder))

		close(release)
		waitForWrites(t, recorder)
		recorder.Record(t.Context(), &ai.SentRequest{})
		waitForWrites(t, recorder)
		require.Equal(t, map[string]int{"skipped": 1, "success": 17}, writeCounts(recorder))
	})
}

// It is not parallel because it replaces the default logger.
func TestRecordLogsAProblemWithoutTheRecord(t *testing.T) {
	var logs bytes.Buffer
	previous, previousWriter, previousFlags := slog.Default(), log.Writer(), log.Flags()
	defer func() {
		slog.SetDefault(previous)
		// slog.SetDefault also points the log package at the new handler.
		log.SetOutput(previousWriter)
		log.SetFlags(previousFlags)
	}()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))

	request := &ai.SentRequest{Usage: ai.Usage{Workspace: "workspace-a", Actor: "users/ann@example.com"}, Model: "model-a"}
	recorder := newFakeRecorder(func(context.Context) error { return errors.New("database is down") })
	recorder.Record(t.Context(), request)
	waitForWrites(t, recorder)
	require.NoError(t, recorder.slots.Acquire(t.Context(), maxConcurrentWrites))
	recorder.Record(t.Context(), request)

	decoder := json.NewDecoder(&logs)
	var failed, dropped map[string]string
	require.NoError(t, decoder.Decode(&failed))
	require.NoError(t, decoder.Decode(&dropped))
	require.False(t, decoder.More())
	require.Contains(t, failed["error"], "database is down")
	for _, entry := range []map[string]string{failed, dropped} {
		delete(entry, "time")
		delete(entry, "error")
	}
	require.Equal(t, map[string]string{"level": "WARN", "msg": "failed to save the usage of an AI request", "workspace": "workspace-a"}, failed)
	require.Equal(t, map[string]string{"level": "WARN", "msg": "dropped the usage of an AI request because too many writes are in flight", "workspace": "workspace-a"}, dropped)
}
