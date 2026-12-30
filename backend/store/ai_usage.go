package store

import (
	"context"
	"time"

	"github.com/pkg/errors"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store/qb"
)

// AIRequestMessage is one request to an AI provider.
type AIRequestMessage struct {
	Workspace string
	StartTime time.Time
	// users/{email} of the person who asked, or empty when no person did.
	Actor string
	// Empty when there is no project.
	ProjectID string
	Feature   storepb.AIUsage_Feature
	// The chat, review run or release check, or empty when there is none.
	Session  string
	Provider storepb.AISetting_Provider
	Model    string
	// A canceled request is not a failed one.
	Failed bool
	// Nil when the provider did not report the count, which is not zero.
	// Input includes the cached and cache-write tokens.
	InputTokens       *int32
	CachedInputTokens *int32
	CacheWriteTokens  *int32
	OutputTokens      *int32
}

// AddAIUsage adds one request to its ai_usage record. Concurrent adds to one
// record wait for its row lock, so none is lost.
func (s *Store) AddAIUsage(ctx context.Context, request *AIRequestMessage) error {
	var failed, reported int
	if request.Failed {
		failed = 1
	}
	if request.InputTokens != nil || request.CachedInputTokens != nil || request.CacheWriteTokens != nil || request.OutputTokens != nil {
		reported = 1
	}

	q := qb.Q().Space(`
		INSERT INTO ai_usage (
			workspace, hour, actor, project, feature, session, provider, model,
			requests, failed_requests, reported_requests,
			input_tokens, cached_input_tokens, cache_write_tokens, output_tokens
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (workspace, hour, actor, project, feature, session, provider, model) DO UPDATE SET
			requests = ai_usage.requests + EXCLUDED.requests,
			failed_requests = ai_usage.failed_requests + EXCLUDED.failed_requests,
			reported_requests = ai_usage.reported_requests + EXCLUDED.reported_requests,
			input_tokens = COALESCE(ai_usage.input_tokens + EXCLUDED.input_tokens, ai_usage.input_tokens, EXCLUDED.input_tokens),
			cached_input_tokens = COALESCE(ai_usage.cached_input_tokens + EXCLUDED.cached_input_tokens, ai_usage.cached_input_tokens, EXCLUDED.cached_input_tokens),
			cache_write_tokens = COALESCE(ai_usage.cache_write_tokens + EXCLUDED.cache_write_tokens, ai_usage.cache_write_tokens, EXCLUDED.cache_write_tokens),
			output_tokens = COALESCE(ai_usage.output_tokens + EXCLUDED.output_tokens, ai_usage.output_tokens, EXCLUDED.output_tokens)
	`,
		request.Workspace,
		// Truncate works on absolute time, so this is the UTC hour in any time zone.
		request.StartTime.Truncate(time.Hour),
		request.Actor, request.ProjectID, request.Feature.String(), request.Session, request.Provider.String(), request.Model,
		failed, reported,
		request.InputTokens, request.CachedInputTokens, request.CacheWriteTokens, request.OutputTokens)

	query, args, err := q.ToSQL()
	if err != nil {
		return errors.Wrapf(err, "failed to build sql")
	}
	if _, err := s.GetDB().ExecContext(ctx, query, args...); err != nil {
		return errors.Wrapf(err, "failed to add AI usage")
	}
	return nil
}

// DeleteExpiredAIUsage deletes the records older than retention, in deleted
// workspaces too. It skips records that another transaction has locked, which a
// later call deletes. Returns the number of deleted rows.
func (s *Store) DeleteExpiredAIUsage(ctx context.Context, retention time.Duration) (int64, error) {
	// An email change locks a user's records in no fixed order, so waiting for one
	// here could deadlock. The join lets the query use the primary key, the only
	// index, which starts with the workspace.
	q := qb.Q().Space(`
		DELETE FROM ai_usage
		WHERE ctid = ANY (ARRAY(
			SELECT ai_usage.ctid
			FROM workspace
			JOIN ai_usage ON ai_usage.workspace = workspace.resource_id
			WHERE ai_usage.hour < now() - make_interval(secs => ?)
			FOR UPDATE OF ai_usage SKIP LOCKED
		))
	`, retention.Seconds())

	query, args, err := q.ToSQL()
	if err != nil {
		return 0, errors.Wrapf(err, "failed to build sql")
	}
	result, err := s.GetDB().ExecContext(ctx, query, args...)
	if err != nil {
		return 0, errors.Wrapf(err, "failed to delete expired AI usage")
	}
	return result.RowsAffected()
}
