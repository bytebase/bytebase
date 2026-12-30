package reviewrun

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/component/bus"
	"github.com/bytebase/bytebase/backend/component/config"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/plugin/ai"
	"github.com/bytebase/bytebase/backend/store"
)

func TestCompletingAReviewRunRequestsARolloutCheck(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name        string
		sqlReviewV2 bool
	}{
		{name: "under SQL Review V2", sqlReviewV2: true},
		{name: "beside SQL Review V1, where open threads hold the rollout", sqlReviewV2: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			stores, issues := setupReviewFixture(ctx, t, 1)
			issue, err := stores.GetIssue(ctx, &store.FindIssueMessage{ProjectIDs: []string{"p"}, UID: &issues[0]})
			require.NoError(t, err)
			require.NotNil(t, issue.PlanUID)
			b, err := bus.New()
			require.NoError(t, err)
			scheduler := &Scheduler{store: stores, bus: b, profile: &config.Profile{SQLReviewV2: test.sqlReviewV2, ReplicaID: "replica-1"}}
			_, err = stores.CreateReviewRun(ctx, "p", issues[0])
			require.NoError(t, err)
			claimed, err := stores.ClaimAvailableReviewRuns(ctx, "replica-1")
			require.NoError(t, err)
			require.Len(t, claimed, 1)

			scheduler.completeReviewRun(ctx, claimed[0], nil, nil)

			select {
			case ref := <-b.RolloutCreationChan:
				require.Equal(t, bus.PlanRef{ProjectID: "p", PlanID: *issue.PlanUID}, ref)
			default:
				require.Fail(t, "completing the run requested no rollout check")
			}
		})
	}
}

func TestAProviderMessageWithANulStillFailsTheRun(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	stores, issues := setupReviewFixture(ctx, t, 1)
	b, err := bus.New()
	require.NoError(t, err)
	scheduler := &Scheduler{store: stores, bus: b, profile: &config.Profile{ReplicaID: "replica-1"}}
	_, err = stores.CreateReviewRun(ctx, "p", issues[0])
	require.NoError(t, err)
	claimed, err := stores.ClaimAvailableReviewRuns(ctx, "replica-1")
	require.NoError(t, err)
	require.Len(t, claimed, 1)

	providerErr := &ai.HTTPError{Provider: "Gemini", StatusCode: 400, Message: "bad\x00value"}
	scheduler.completeReviewRun(ctx, claimed[0], nil, errors.Wrap(providerErr, "model call 1 failed"))

	run, err := stores.GetReviewRun(ctx, "p", issues[0])
	require.NoError(t, err)
	require.Equal(t, storepb.ReviewRun_FAILED, run.Status)
	require.Equal(t, "model call 1 failed: Gemini API returned status 400: bad\uFFFDvalue", run.Payload.GetError())
}

// heldExecutor reports each execution it starts and holds it until the
// execution's context ends or the test releases it.
type heldExecutor struct {
	started chan heldRun
	release chan struct{}
}

type heldRun struct {
	issueUID int64
	ctx      context.Context
}

func (e *heldExecutor) RunOnce(ctx context.Context, claimed *store.ClaimedReviewRun) ([]*store.IssueCommentMessage, error) {
	e.started <- heldRun{issueUID: claimed.IssueUID, ctx: ctx}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-e.release:
		return nil, nil
	}
}

func newHeldScheduler(t *testing.T, stores *store.Store, replicaID string) (*Scheduler, *heldExecutor) {
	t.Helper()
	b, err := bus.New()
	require.NoError(t, err)
	executor := &heldExecutor{started: make(chan heldRun, 10), release: make(chan struct{})}
	return &Scheduler{store: stores, bus: b, profile: &config.Profile{ReplicaID: replicaID}, executor: executor}, executor
}

func TestARerunStopsTheExecutionItSupersedes(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		// otherReplicaClaims is true when another replica claims the rerun, so
		// this replica learns of it only from the store.
		otherReplicaClaims bool
	}{
		{name: "this replica claims the rerun"},
		{name: "another replica claims the rerun", otherReplicaClaims: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			stores, issues := setupReviewFixture(ctx, t, 2)
			rerun, kept := issues[0], issues[1]
			scheduler, executor := newHeldScheduler(t, stores, "replica-1")

			for _, issue := range issues {
				_, err := stores.CreateReviewRun(ctx, "p", issue)
				require.NoError(t, err)
			}
			require.NoError(t, scheduler.scheduleReviewRuns(ctx))
			first := map[int64]heldRun{}
			for range issues {
				run := <-executor.started
				first[run.issueUID] = run
			}
			require.Len(t, first, 2)

			_, err := stores.CreateReviewRun(ctx, "p", rerun)
			require.NoError(t, err)
			if test.otherReplicaClaims {
				claimed, err := stores.ClaimAvailableReviewRuns(ctx, "replica-2")
				require.NoError(t, err)
				require.Len(t, claimed, 1)
			}
			require.NoError(t, first[rerun].ctx.Err(), "nothing stops the execution before the scheduler's next pass")

			require.NoError(t, scheduler.scheduleReviewRuns(ctx))

			require.ErrorIs(t, first[rerun].ctx.Err(), context.Canceled)
			require.NoError(t, first[kept].ctx.Err(), "an execution whose claim holds keeps running")
			if !test.otherReplicaClaims {
				second := <-executor.started
				require.Equal(t, rerun, second.issueUID)
				require.NoError(t, second.ctx.Err())
			}

			close(executor.release)
			scheduler.runs.Wait()

			// The stopped execution wrote nothing: the slot is the rerun's.
			run, err := stores.GetReviewRun(ctx, "p", rerun)
			require.NoError(t, err)
			require.Equal(t, int64(1), run.Attempt)
			require.Empty(t, run.Payload.GetError())
			if test.otherReplicaClaims {
				require.Equal(t, storepb.ReviewRun_RUNNING, run.Status)
			} else {
				require.Equal(t, storepb.ReviewRun_DONE, run.Status)
			}
			run, err = stores.GetReviewRun(ctx, "p", kept)
			require.NoError(t, err)
			require.Equal(t, int64(0), run.Attempt)
			require.Equal(t, storepb.ReviewRun_DONE, run.Status)
		})
	}
}

func TestShutdownLeavesARunningReviewRunToTheReaper(t *testing.T) {
	t.Parallel()
	ctx, shutdown := context.WithCancel(context.Background())
	defer shutdown()
	stores, issues := setupReviewFixture(ctx, t, 1)
	scheduler, executor := newHeldScheduler(t, stores, "replica-1")
	_, err := stores.CreateReviewRun(ctx, "p", issues[0])
	require.NoError(t, err)
	require.NoError(t, scheduler.scheduleReviewRuns(ctx))
	<-executor.started

	shutdown()
	scheduler.runs.Wait()

	run, err := stores.GetReviewRun(context.Background(), "p", issues[0])
	require.NoError(t, err)
	require.Equal(t, storepb.ReviewRun_RUNNING, run.Status)
}

// usageLog keeps the usage of each provider call that a review makes.
type usageLog struct {
	mu     sync.Mutex
	usages []ai.Usage
}

func (l *usageLog) Record(_ context.Context, request *ai.SentRequest) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.usages = append(l.usages, request.Usage)
}

func TestEachAttemptOfAReviewRunRecordsItsOwnSession(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	stores, issues := setupReviewFixture(ctx, t, 1)
	setCISamplingSize(ctx, t, stores, 2)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"content": [{"type": "text", "text": "{\"findings\": []}"}]}`))
	}))
	t.Cleanup(provider.Close)
	_, err := stores.UpsertSetting(ctx, &store.SettingMessage{
		Name:      storepb.SettingName_AI,
		Workspace: "ws",
		Value: &storepb.AISetting{
			Enabled: true, SqlReviewEnabled: true,
			Provider: storepb.AISetting_CLAUDE, Endpoint: provider.URL, Model: "test-model", ApiKey: "test-key",
		},
	})
	require.NoError(t, err)
	b, err := bus.New()
	require.NoError(t, err)
	log := &usageLog{}
	scheduler := &Scheduler{
		store:    stores,
		bus:      b,
		profile:  &config.Profile{ReplicaID: "replica-1"},
		executor: NewReviewExecutor(stores, nil, NewAIReviewExecutor(stores, log, nil)),
	}

	for attempt := range 2 {
		_, err := stores.CreateReviewRun(ctx, "p", issues[0])
		require.NoError(t, err)
		require.NoError(t, scheduler.scheduleReviewRuns(ctx))
		scheduler.runs.Wait()
		run, err := stores.GetReviewRun(ctx, "p", issues[0])
		require.NoError(t, err)
		require.Equal(t, storepb.ReviewRun_DONE, run.Status, run.Payload.GetError())

		usage := ai.Usage{
			Recorder:  log,
			Workspace: "ws",
			ProjectID: "p",
			Feature:   storepb.AIUsage_AI_SQL_REVIEW,
			Session:   fmt.Sprintf("projects/p/issues/%d/reviewRun/%d", issues[0], attempt),
		}
		require.Equal(t, []ai.Usage{usage, usage}, log.usages, "one call for each of the two databases")
		log.usages = nil
	}
}
