package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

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

func inactiveTier(p *storepb.SubscriptionPayload) bool {
	return (p.GetPlan() == storepb.SubscriptionPayload_TEAM || p.GetPlan() == storepb.SubscriptionPayload_ENTERPRISE) &&
		(p.Status == storepb.SubscriptionPayload_CANCELED ||
			(p.Status == storepb.SubscriptionPayload_STATUS_UNSPECIFIED && p.StripeCheckoutSessionId != ""))
}

func (sub *SubscriptionMessage) HasTierCheckout() bool {
	return sub != nil && sub.Payload.GetPlan() != storepb.SubscriptionPayload_CLOUD && sub.Payload.GetStripeCheckoutSessionId() != ""
}

func (sub *SubscriptionMessage) isTierCancellationOf(previous *SubscriptionMessage) bool {
	if sub == nil || previous == nil || sub.Workspace != previous.Workspace || !previous.MatchesBilling(false) {
		return false
	}
	before := previous.Payload
	if before.StripeSubscriptionId == "" || (before.Status != storepb.SubscriptionPayload_ACTIVE && before.Status != storepb.SubscriptionPayload_PAUSED) {
		return false
	}
	canceled := proto.CloneOf(before)
	canceled.Status = storepb.SubscriptionPayload_CANCELED
	return proto.Equal(canceled, sub.Payload)
}

// An unpaid checkout does not extend the lifetime of a signed tier license.
func (sub *SubscriptionMessage) MatchesBilling(cloud bool) bool {
	return cloud == (sub.Payload.GetPlan() == storepb.SubscriptionPayload_CLOUD) ||
		(cloud && inactiveTier(sub.Payload))
}

// A paid tier replacement may supersede a checkout that never owned a Stripe subscription.
func (sub *SubscriptionMessage) IsUnboundCloudCheckout() bool {
	p := sub.Payload
	return p.GetPlan() == storepb.SubscriptionPayload_CLOUD &&
		p.CloudCheckoutId != "" && p.StripeSubscriptionId == "" && p.StripeCustomerId == "" &&
		(p.Status == storepb.SubscriptionPayload_STATUS_UNSPECIFIED ||
			(p.Status == storepb.SubscriptionPayload_CANCELED && p.StripeCheckoutSessionId == ""))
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
		(current != nil && (current.Workspace != workspace || !current.MatchesBilling(true))) {
		return false, errors.New("invalid Cloud subscription transition")
	}
	return s.compareAndSwapSubscription(ctx, workspace, current, next, nil)
}

// SetTierCheckout records the session before exposing its URL. It shares the
// Cloud reservation's revision check but must not replace a signed license.
func (s *Store) SetTierCheckout(ctx context.Context, workspace string, current *SubscriptionMessage, plan storepb.SubscriptionPayload_Plan, sessionID string) (bool, error) {
	if (current == nil && sessionID == "") || (plan != storepb.SubscriptionPayload_TEAM && plan != storepb.SubscriptionPayload_ENTERPRISE) {
		return false, errors.New("invalid tier checkout")
	}
	next := &storepb.SubscriptionPayload{Plan: plan}
	if current != nil {
		if current.Workspace != workspace || !current.MatchesBilling(false) {
			return false, errors.New("invalid tier checkout workspace")
		}
		next = proto.CloneOf(current.Payload)
	}
	next.StripeCheckoutSessionId = sessionID
	if sessionID == "" && next.Status == storepb.SubscriptionPayload_STATUS_UNSPECIFIED {
		next.Status = storepb.SubscriptionPayload_CANCELED
	}
	saved, err := s.compareAndSwapSubscription(ctx, workspace, current, next, nil)
	if err != nil || saved || current == nil || current.Payload.StripeSubscriptionId == "" || sessionID == "" {
		return saved, err
	}
	// A plan change cancels the old subscription before Stripe creates the
	// fallback checkout. Retry only across that cancellation, never a new order.
	latest, err := s.GetSubscriptionByWorkspace(ctx, workspace)
	if err != nil || !latest.isTierCancellationOf(current) {
		return false, err
	}
	next = proto.CloneOf(latest.Payload)
	next.StripeCheckoutSessionId = sessionID
	return s.compareAndSwapSubscription(ctx, workspace, latest, next, nil)
}

// CompareAndSwapTierSubscription commits the tier and its signed license together.
// A cancellation clears the license only if the same billing revision is still current.
func (s *Store) CompareAndSwapTierSubscription(ctx context.Context, workspace string, current *SubscriptionMessage, next *storepb.SubscriptionPayload, license string) (bool, error) {
	replacingCheckout := current != nil && current.IsUnboundCloudCheckout() &&
		next.GetStatus() == storepb.SubscriptionPayload_ACTIVE && next.StripeSubscriptionId != ""
	if (next.GetPlan() != storepb.SubscriptionPayload_TEAM && next.GetPlan() != storepb.SubscriptionPayload_ENTERPRISE) ||
		(current != nil && (current.Workspace != workspace || (!current.MatchesBilling(false) && !replacingCheckout))) ||
		(next.Status == storepb.SubscriptionPayload_ACTIVE) != (license != "") {
		return false, errors.New("invalid tier subscription transition")
	}
	return s.compareAndSwapSubscription(ctx, workspace, current, next, &license)
}

func (s *Store) compareAndSwapSubscription(ctx context.Context, workspace string, current *SubscriptionMessage, next *storepb.SubscriptionPayload, license *string) (bool, error) {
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
	cloud := next.Plan == storepb.SubscriptionPayload_CLOUD
	eligible, err := s.lockBillingWorkspace(ctx, tx, workspace, cloud)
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
	if license != nil {
		result, err = tx.ExecContext(ctx, `
			UPDATE setting SET value = jsonb_set(value, '{license}', to_jsonb($3::text))
			WHERE workspace = $1 AND name = $2`, workspace, storepb.SettingName_SYSTEM.String(), *license)
		if err != nil {
			return false, errors.Wrap(err, "failed to update tier license")
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return false, errors.New("failed to find workspace system setting")
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	if license != nil {
		s.publishSetting(ctx, workspace, storepb.SettingName_SYSTEM, nil)
	}
	return true, nil
}
