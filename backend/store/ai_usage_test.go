package store_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
)

const (
	annActor   = "users/ann@example.com"
	joannActor = "users/joann@example.com"
	beaActor   = "users/bea@example.com"
)

func newAIRequest() *store.AIRequestMessage {
	return &store.AIRequestMessage{
		Workspace: "workspace-a",
		StartTime: time.Date(2026, 12, 29, 10, 5, 0, 0, time.UTC),
		Actor:     annActor,
		ProjectID: "project-a",
		Feature:   storepb.AIUsage_AGENT,
		Session:   "session-a",
		Provider:  storepb.AISetting_CLAUDE,
		Model:     "model-a",
	}
}

// Each change gives a request another value in one key column. An unspecified
// feature or provider is saved like any other, so that the request still counts.
var aiUsageKeyChanges = []struct {
	column string
	apply  func(*store.AIRequestMessage)
}{
	{"workspace", func(r *store.AIRequestMessage) { r.Workspace = "workspace-b" }},
	{"hour", func(r *store.AIRequestMessage) { r.StartTime = r.StartTime.Add(time.Hour) }},
	{"actor", func(r *store.AIRequestMessage) { r.Actor = joannActor }},
	{"project", func(r *store.AIRequestMessage) { r.ProjectID = "project-b" }},
	{"feature", func(r *store.AIRequestMessage) { r.Feature = storepb.AIUsage_FEATURE_UNSPECIFIED }},
	{"session", func(r *store.AIRequestMessage) { r.Session = "session-b" }},
	{"provider", func(r *store.AIRequestMessage) { r.Provider = storepb.AISetting_PROVIDER_UNSPECIFIED }},
	{"model", func(r *store.AIRequestMessage) { r.Model = "model-b" }},
}

type aiUsageRecord struct {
	workspace, hour, actor, project, feature, session, provider, model string
	requests, failed                                                   int
	// Input, cached input, cache write and output tokens.
	tokens [4]sql.NullInt64
}

// recordOf is the record that holds the given number of requests like this one,
// none of which failed or reported tokens.
func recordOf(request *store.AIRequestMessage, requests int) aiUsageRecord {
	return aiUsageRecord{
		workspace: request.Workspace,
		hour:      request.StartTime.UTC().Format("2006-01-02 15:00"),
		actor:     request.Actor,
		project:   request.ProjectID,
		feature:   request.Feature.String(),
		session:   request.Session,
		provider:  request.Provider.String(),
		model:     request.Model,
		requests:  requests,
	}
}

func setTokens(request *store.AIRequestMessage, tokens [4]*int32) {
	request.InputTokens, request.CachedInputTokens, request.CacheWriteTokens, request.OutputTokens = tokens[0], tokens[1], tokens[2], tokens[3]
}

func setupAIUsage(t *testing.T) (*sql.DB, *store.Store) {
	t.Helper()
	db, s, _ := testcontainer.NewMetadataDB(t)
	_, err := db.ExecContext(t.Context(), `
		INSERT INTO workspace (resource_id) VALUES ('workspace-a'), ('workspace-b');
		INSERT INTO principal (name, email, password_hash) VALUES ('ann', 'ann@example.com', 'x');
	`)
	require.NoError(t, err)
	return db, s
}

func addAIUsage(t *testing.T, s *store.Store, requests ...*store.AIRequestMessage) {
	t.Helper()
	for _, request := range requests {
		require.NoError(t, s.AddAIUsage(t.Context(), request))
	}
}

func listAIUsage(t *testing.T, db *sql.DB) []aiUsageRecord {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), `
		SELECT workspace, to_char(hour AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI'), actor, project, feature, session, provider, model,
			requests, failed_requests,
			input_tokens, cached_input_tokens, cache_write_tokens, output_tokens
		FROM ai_usage
	`)
	require.NoError(t, err)
	defer rows.Close()
	var records []aiUsageRecord
	for rows.Next() {
		var r aiUsageRecord
		require.NoError(t, rows.Scan(&r.workspace, &r.hour, &r.actor, &r.project, &r.feature, &r.session, &r.provider, &r.model,
			&r.requests, &r.failed,
			&r.tokens[0], &r.tokens[1], &r.tokens[2], &r.tokens[3]))
		records = append(records, r)
	}
	require.NoError(t, rows.Err())
	return records
}

func TestAddAIUsageAddsUp(t *testing.T) {
	t.Parallel()
	db, s := setupAIUsage(t)

	succeeded, failed, refused := newAIRequest(), newAIRequest(), newAIRequest()
	setTokens(succeeded, [4]*int32{new(int32(100)), new(int32(20)), new(int32(30)), new(int32(4))})
	setTokens(failed, [4]*int32{new(int32(1000)), new(int32(200)), new(int32(300)), new(int32(40))})
	failed.Failed, refused.Failed = true, true
	addAIUsage(t, s, succeeded, failed, refused)

	want := recordOf(succeeded, 3)
	want.failed = 2
	want.tokens = [4]sql.NullInt64{{Int64: 1100, Valid: true}, {Int64: 220, Valid: true}, {Int64: 330, Valid: true}, {Int64: 44, Valid: true}}
	require.Equal(t, []aiUsageRecord{want}, listAIUsage(t, db))
}

func TestAddAIUsageSplitsByKey(t *testing.T) {
	t.Parallel()
	for _, change := range aiUsageKeyChanges {
		t.Run(change.column, func(t *testing.T) {
			t.Parallel()
			db, s := setupAIUsage(t)
			request, changed := newAIRequest(), newAIRequest()
			change.apply(changed)
			addAIUsage(t, s, request, changed, request)
			require.ElementsMatch(t, []aiUsageRecord{recordOf(request, 2), recordOf(changed, 1)}, listAIUsage(t, db))
		})
	}
}

func TestAddAIUsageKeepsUnknownApartFromZero(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		counts []*int32
		want   sql.NullInt64
	}{
		{name: "unknown then 5", counts: []*int32{nil, new(int32(5))}, want: sql.NullInt64{Int64: 5, Valid: true}},
		{name: "5 then unknown", counts: []*int32{new(int32(5)), nil}, want: sql.NullInt64{Int64: 5, Valid: true}},
		{name: "only unknown", counts: []*int32{nil, nil}},
		{name: "reported zero", counts: []*int32{new(int32(0))}, want: sql.NullInt64{Valid: true}},
		{name: "unknown then zero", counts: []*int32{nil, new(int32(0))}, want: sql.NullInt64{Valid: true}},
		{name: "zero then unknown", counts: []*int32{new(int32(0)), nil}, want: sql.NullInt64{Valid: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db, s := setupAIUsage(t)
			var want []aiUsageRecord
			// Each session reports one kind of token, so the others stay unknown.
			for i, session := range []string{"input", "cached input", "cache write", "output"} {
				request := newAIRequest()
				request.Session = session
				for _, count := range tc.counts {
					var tokens [4]*int32
					tokens[i] = count
					setTokens(request, tokens)
					addAIUsage(t, s, request)
				}
				record := recordOf(request, len(tc.counts))
				record.tokens[i] = tc.want
				want = append(want, record)
			}
			require.ElementsMatch(t, want, listAIUsage(t, db))
		})
	}
}

func TestAddAIUsageConcurrently(t *testing.T) {
	t.Parallel()
	db, s := setupAIUsage(t)
	const requests = 200
	request := newAIRequest()
	request.InputTokens = new(int32(3))

	var g errgroup.Group
	for range requests {
		g.Go(func() error { return s.AddAIUsage(t.Context(), request) })
	}
	require.NoError(t, g.Wait())

	want := recordOf(request, requests)
	want.tokens[0] = sql.NullInt64{Int64: 3 * requests, Valid: true}
	require.Equal(t, []aiUsageRecord{want}, listAIUsage(t, db))
}

func TestAddAIUsageUTCHour(t *testing.T) {
	t.Parallel()
	db, s := setupAIUsage(t)
	for _, start := range []time.Time{
		time.Date(2026, 12, 29, 10, 59, 59, int(999*time.Millisecond), time.UTC),
		time.Date(2026, 12, 29, 11, 0, 0, 0, time.UTC),
		// 10:45 UTC.
		time.Date(2026, 12, 29, 16, 15, 0, 0, time.FixedZone("", 5*60*60+30*60)),
	} {
		request := newAIRequest()
		request.StartTime = start
		addAIUsage(t, s, request)
	}

	ten, eleven := recordOf(newAIRequest(), 2), recordOf(newAIRequest(), 1)
	ten.hour, eleven.hour = "2026-12-29 10:00", "2026-12-29 11:00"
	require.ElementsMatch(t, []aiUsageRecord{ten, eleven}, listAIUsage(t, db))
}

func TestDeleteExpiredAIUsage(t *testing.T) {
	t.Parallel()
	db, s := setupAIUsage(t)
	_, err := db.ExecContext(t.Context(), `UPDATE workspace SET deleted = TRUE WHERE resource_id = 'workspace-b'`)
	require.NoError(t, err)

	const day = 24 * time.Hour
	now := time.Now()
	var kept []aiUsageRecord
	for _, workspace := range []string{"workspace-a", "workspace-b"} {
		recent, expired := newAIRequest(), newAIRequest()
		recent.Workspace, expired.Workspace = workspace, workspace
		recent.StartTime, expired.StartTime = now.Add(-89*day), now.Add(-91*day)
		addAIUsage(t, s, recent, expired)
		kept = append(kept, recordOf(recent, 1))
	}
	require.Len(t, listAIUsage(t, db), 4)

	deleted, err := s.DeleteExpiredAIUsage(t.Context(), 90*day)
	require.NoError(t, err)
	require.EqualValues(t, 2, deleted)
	require.ElementsMatch(t, kept, listAIUsage(t, db))
}

func TestDeleteExpiredAIUsageSkipsLockedRecords(t *testing.T) {
	t.Parallel()
	db, s := setupAIUsage(t)
	const day = 24 * time.Hour
	expired := time.Now().Add(-91 * day)
	before, held, after := newAIRequest(), newAIRequest(), newAIRequest()
	before.StartTime, held.StartTime, after.StartTime = expired, expired, expired
	before.Session, held.Session, after.Session = "session-1", "session-2", "session-3"
	addAIUsage(t, s, before, held, after)

	tx, err := db.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	defer tx.Rollback()
	_, err = tx.ExecContext(t.Context(), `SELECT 1 FROM ai_usage WHERE session = 'session-2' FOR KEY SHARE`)
	require.NoError(t, err)

	// A cleanup that waits for the held record fails with a timeout.
	ctx, cancel := context.WithTimeout(t.Context(), maintenanceLockWait)
	defer cancel()
	deleted, err := s.DeleteExpiredAIUsage(ctx, 90*day)
	require.NoError(t, err)
	require.EqualValues(t, 2, deleted)
	require.Equal(t, []aiUsageRecord{recordOf(held, 1)}, listAIUsage(t, db))

	require.NoError(t, tx.Rollback())
	deleted, err = s.DeleteExpiredAIUsage(t.Context(), 90*day)
	require.NoError(t, err)
	require.EqualValues(t, 1, deleted)
	require.Empty(t, listAIUsage(t, db))
}

func renameAnnToBea(ctx context.Context, s *store.Store) error {
	user, err := s.GetUserByEmail(ctx, "ann@example.com")
	if err != nil {
		return err
	}
	_, err = s.UpdateUserEmail(ctx, user, "bea@example.com")
	return err
}

func TestDeleteExpiredAIUsageDuringUserEmailChange(t *testing.T) {
	t.Parallel()
	db, s := setupAIUsage(t)
	const day = 24 * time.Hour
	expired := time.Now().Add(-91 * day)
	ann, joann := newAIRequest(), newAIRequest()
	ann.StartTime, joann.StartTime = expired, expired
	joann.Actor = joannActor
	addAIUsage(t, s, ann, joann)

	const barrierID = 9985
	// The barrier releases its lock in a cleanup, after t.Context() is canceled.
	barrier := newMaintenanceLockBarrier(context.WithoutCancel(t.Context()), t, db, barrierID)
	installMaintenanceLockBarrier(t, db, barrierID, "AFTER UPDATE ON ai_usage FOR EACH STATEMENT")
	renamed := make(chan error, 1)
	go func() { renamed <- renameAnnToBea(t.Context(), s) }()
	waitForMaintenanceBarrier(t.Context(), t, db, barrierID)

	// The email change holds ann's record. A cleanup that waits for it fails with a timeout.
	ctx, cancel := context.WithTimeout(t.Context(), maintenanceLockWait)
	defer cancel()
	deleted, err := s.DeleteExpiredAIUsage(ctx, 90*day)
	require.NoError(t, err)
	require.EqualValues(t, 1, deleted)

	barrier.release(t)
	requireMaintenanceResult(t, renamed)
	moved := recordOf(ann, 1)
	moved.actor = beaActor
	require.Equal(t, []aiUsageRecord{moved}, listAIUsage(t, db))
}

func TestUpdateUserEmailMovesAIUsage(t *testing.T) {
	t.Parallel()
	db, s := setupAIUsage(t)

	blocked, existing, joann, automatic := newAIRequest(), newAIRequest(), newAIRequest(), newAIRequest()
	existing.Actor = beaActor
	// bea has no record with these two keys, so only the actor keeps them in place.
	joann.Actor, joann.Session = joannActor, "session-joann"
	automatic.Actor, automatic.Session = "", "session-automatic"
	var want []aiUsageRecord
	for _, request := range []*store.AIRequestMessage{blocked, existing, joann, automatic} {
		addAIUsage(t, s, request)
		want = append(want, recordOf(request, 1))
	}
	for _, change := range aiUsageKeyChanges {
		if change.column == "actor" {
			continue
		}
		request := newAIRequest()
		change.apply(request)
		addAIUsage(t, s, request)
		moved := recordOf(request, 1)
		moved.actor = beaActor
		want = append(want, moved)
	}

	user, err := s.GetUserByEmail(t.Context(), "ann@example.com")
	require.NoError(t, err)
	user, err = s.UpdateUserEmail(t.Context(), user, "bea@example.com")
	require.NoError(t, err)
	require.Equal(t, "bea@example.com", user.Email)
	require.ElementsMatch(t, want, listAIUsage(t, db))
}

func TestFailedUserEmailChangeLeavesAIUsage(t *testing.T) {
	t.Parallel()
	db, s := setupAIUsage(t)
	addAIUsage(t, s, newAIRequest())
	// Fails at commit, after every statement of the email change succeeded.
	_, err := db.ExecContext(t.Context(), `
		CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'refused at commit'; END $$;
		CREATE CONSTRAINT TRIGGER refuse AFTER UPDATE ON principal DEFERRABLE INITIALLY DEFERRED
			FOR EACH ROW EXECUTE FUNCTION refuse();
	`)
	require.NoError(t, err)

	user, err := s.GetUserByEmail(t.Context(), "ann@example.com")
	require.NoError(t, err)
	_, err = s.UpdateUserEmail(t.Context(), user, "bea@example.com")
	require.ErrorContains(t, err, "refused at commit")
	require.Equal(t, []aiUsageRecord{recordOf(newAIRequest(), 1)}, listAIUsage(t, db))
}

func TestUpdateUserEmailRefusesStaleUser(t *testing.T) {
	t.Parallel()
	db, s := setupAIUsage(t)
	addAIUsage(t, s, newAIRequest())
	stale, err := s.GetUserByEmail(t.Context(), "ann@example.com")
	require.NoError(t, err)
	require.NoError(t, renameAnnToBea(t.Context(), s))

	_, err = s.UpdateUserEmail(t.Context(), stale, "cal@example.com")
	require.Equal(t, common.Conflict, common.ErrorCode(err))
	user, err := s.GetUserByID(t.Context(), stale.ID)
	require.NoError(t, err)
	require.Equal(t, "bea@example.com", user.Email)
	moved := recordOf(newAIRequest(), 1)
	moved.actor = beaActor
	require.Equal(t, []aiUsageRecord{moved}, listAIUsage(t, db))
}

func TestUpdateUserEmailAndAddAIUsageBothCommit(t *testing.T) {
	t.Parallel()
	moved := newAIRequest()
	moved.Actor = beaActor
	for _, tc := range []struct {
		name      string
		barrierID int
		// The writer parked mid-transaction, holding the record's lock.
		parkRename bool
		want       []aiUsageRecord
	}{
		{
			name:       "request lands while the rename holds the record",
			barrierID:  9983,
			parkRename: true,
			want:       []aiUsageRecord{recordOf(moved, 1), recordOf(newAIRequest(), 1)},
		},
		{
			name:      "rename lands while the request holds the record",
			barrierID: 9984,
			want:      []aiUsageRecord{recordOf(moved, 2)},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db, s := setupAIUsage(t)
			addAIUsage(t, s, newAIRequest())
			// The barrier releases its lock in a cleanup, after t.Context() is canceled.
			barrier := newMaintenanceLockBarrier(context.WithoutCancel(t.Context()), t, db, tc.barrierID)
			installMaintenanceLockBarrier(t, db, tc.barrierID, "AFTER UPDATE ON ai_usage FOR EACH STATEMENT")

			rename := func() error { return renameAnnToBea(t.Context(), s) }
			add := func() error { return s.AddAIUsage(t.Context(), newAIRequest()) }
			first, second := add, rename
			if tc.parkRename {
				first, second = rename, add
			}

			firstDone := make(chan error, 1)
			go func() { firstDone <- first() }()
			waitForMaintenanceBarrier(t.Context(), t, db, tc.barrierID)
			parkedPID := maintenanceBarrierWaitingPID(t.Context(), t, db, tc.barrierID)

			secondDone := make(chan error, 1)
			go func() { secondDone <- second() }()
			waitForBackendBlockedByPID(t.Context(), t, db, parkedPID)
			barrier.release(t)

			requireMaintenanceResult(t, firstDone)
			requireMaintenanceResult(t, secondDone)
			require.ElementsMatch(t, tc.want, listAIUsage(t, db))
		})
	}
}
