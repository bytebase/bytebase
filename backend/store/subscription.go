package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// SubscriptionMessage is the message for a workspace subscription.
type SubscriptionMessage struct {
	Workspace string
	Payload   *storepb.SubscriptionPayload
	Etag      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// A canceled subscription can still have an outstanding replacement checkout.
func (sub *SubscriptionMessage) IsSettledHistory() bool {
	p := sub.Payload
	return (p.GetPlan() == storepb.SubscriptionPayload_TEAM || p.GetPlan() == storepb.SubscriptionPayload_ENTERPRISE) &&
		p.Status == storepb.SubscriptionPayload_CANCELED && p.StripeCheckoutSessionId == ""
}

func inactiveTier(p *storepb.SubscriptionPayload) bool {
	return (p.GetPlan() == storepb.SubscriptionPayload_TEAM || p.GetPlan() == storepb.SubscriptionPayload_ENTERPRISE) &&
		(p.Status == storepb.SubscriptionPayload_CANCELED ||
			(p.Status == storepb.SubscriptionPayload_STATUS_UNSPECIFIED && p.StripeCheckoutSessionId != ""))
}

// UpsertSubscription creates or replaces a subscription.
func (s *Store) UpsertSubscription(ctx context.Context, workspace string, payload *storepb.SubscriptionPayload) (*SubscriptionMessage, error) {
	p, err := protojson.Marshal(payload)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to marshal payload")
	}

	sub := &SubscriptionMessage{
		Payload: &storepb.SubscriptionPayload{},
	}
	var payloadBytes []byte
	if err := s.GetDB().QueryRowContext(ctx,
		`INSERT INTO subscription (workspace, payload) VALUES ($1, $2)
		 ON CONFLICT (workspace) DO UPDATE SET payload = $2, updated_at = now()
		 RETURNING workspace, payload, created_at, updated_at`,
		workspace, p,
	).Scan(&sub.Workspace, &payloadBytes, &sub.CreatedAt, &sub.UpdatedAt); err != nil {
		return nil, errors.Wrapf(err, "failed to upsert subscription")
	}
	if err := common.ProtojsonUnmarshaler.Unmarshal(payloadBytes, sub.Payload); err != nil {
		return nil, errors.Wrapf(err, "failed to unmarshal payload")
	}
	sub.Etag = fmt.Sprintf("%d", sub.UpdatedAt.UnixMilli())
	return sub, nil
}

// GetSubscriptionByWorkspace gets a subscription by workspace.
// Returns (nil, nil) if not found.
func (s *Store) GetSubscriptionByWorkspace(ctx context.Context, workspace string) (*SubscriptionMessage, error) {
	return getSubscriptionByWorkspace(ctx, s.GetDB(), workspace)
}

func getSubscriptionByWorkspace(ctx context.Context, db rowQuerier, workspace string) (*SubscriptionMessage, error) {
	sub := &SubscriptionMessage{
		Payload: &storepb.SubscriptionPayload{},
	}
	var payload []byte
	if err := db.QueryRowContext(ctx,
		`SELECT workspace, payload, created_at, updated_at FROM subscription WHERE workspace = $1`,
		workspace,
	).Scan(&sub.Workspace, &payload, &sub.CreatedAt, &sub.UpdatedAt); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, errors.Wrapf(err, "failed to get subscription")
	}
	if err := common.ProtojsonUnmarshaler.Unmarshal(payload, sub.Payload); err != nil {
		return nil, errors.Wrapf(err, "failed to unmarshal payload")
	}
	sub.Etag = generateEtag(sub.UpdatedAt)
	if sub.Payload.Plan == storepb.SubscriptionPayload_CLOUD {
		sub.Etag = fmt.Sprint(sub.UpdatedAt.UnixMicro())
	}
	return sub, nil
}

// CompareAndSwapCloudSubscription reserves a checkout or reconciles a Stripe
// event only if the workspace and billing record are still the ones read.
// A nil current record means insert only. No database lock spans a Stripe call.
func (s *Store) CompareAndSwapCloudSubscription(ctx context.Context, workspace string, current *SubscriptionMessage, next *storepb.SubscriptionPayload) (bool, error) {
	if next.GetPlan() != storepb.SubscriptionPayload_CLOUD ||
		(current != nil && (current.Workspace != workspace ||
			(current.Payload.GetPlan() != storepb.SubscriptionPayload_CLOUD && !current.IsSettledHistory()))) {
		return false, errors.New("invalid Cloud subscription transition")
	}
	payload, err := protojson.Marshal(next)
	if err != nil {
		return false, errors.Wrap(err, "failed to marshal subscription")
	}
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if err := lockSeatQuota(ctx, tx, workspace); err != nil {
		return false, err
	}
	eligible, err := s.lockBillingWorkspace(ctx, tx, workspace, true)
	if err != nil || !eligible {
		return false, err
	}
	var result sql.Result
	if current == nil {
		result, err = tx.ExecContext(ctx, `
			INSERT INTO subscription (workspace, payload) VALUES ($1, $2)
			ON CONFLICT (workspace) DO NOTHING`, workspace, payload)
	} else {
		result, err = tx.ExecContext(ctx, `
			UPDATE subscription SET payload = $2, updated_at = GREATEST(clock_timestamp(), updated_at + interval '1 microsecond')
			WHERE workspace = $1 AND updated_at = $3`, workspace, payload, current.UpdatedAt)
	}
	if err != nil {
		return false, errors.Wrap(err, "failed to update subscription")
	}
	n, err := result.RowsAffected()
	if err != nil || n != 1 {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}
