package store

import (
	"context"
	"database/sql"
	stderrors "errors"
	"fmt"
	"log/slog"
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
func (sub *SubscriptionMessage) IsSettled() bool {
	p := sub.Payload
	_, known := storepb.SubscriptionPayload_Plan_name[int32(p.GetPlan())]
	return known && p.GetPlan() != storepb.SubscriptionPayload_PLAN_UNSPECIFIED &&
		p.GetStatus() == storepb.SubscriptionPayload_CANCELED && p.StripeCheckoutSessionId == ""
}

// Cloud billing may replace a different billing record only after settlement.
func (sub *SubscriptionMessage) AllowsCloudBilling() bool {
	if sub == nil || sub.IsSettled() {
		return true
	}
	return sub.Payload.GetPlan() == storepb.SubscriptionPayload_CLOUD && sub.Payload.GetStatus() != storepb.SubscriptionPayload_CANCELED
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
	sub.Etag = fmt.Sprint(sub.UpdatedAt.UnixMicro())
	return sub, nil
}

var errMalformedSubscription = errors.New("malformed subscription payload")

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
		return nil, stderrors.Join(errMalformedSubscription, err)
	}
	sub.Etag = fmt.Sprint(sub.UpdatedAt.UnixMicro())
	return sub, nil
}

// CompareAndSwapCloudSubscription reserves a checkout or reconciles a Stripe
// event only if the workspace and billing record are still the ones read.
// A nil current record means insert only. No database lock spans a Stripe call.
func (s *Store) CompareAndSwapCloudSubscription(ctx context.Context, workspace string, current *SubscriptionMessage, next *storepb.SubscriptionPayload) (bool, error) {
	if next.GetPlan() != storepb.SubscriptionPayload_CLOUD || !current.AllowsCloudBilling() ||
		(current != nil && current.Workspace != workspace) {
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
	terms, err := s.lockBillingWorkspace(ctx, tx, workspace)
	if err != nil || terms == nil || !terms.Cloud || terms.Manual {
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
	if err := s.syncCloudLicense(ctx, tx, workspace, terms, next); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Store) syncCloudLicense(ctx context.Context, tx *sql.Tx, workspace string, terms *CapacityTerms, p *storepb.SubscriptionPayload) error {
	if terms.License == "" && p.Status != storepb.SubscriptionPayload_ACTIVE {
		return nil
	}
	if s.cloudLicenses == nil {
		return errors.New("Cloud license provider not configured")
	}
	license, err := s.cloudLicenses.SignCloudSubscription(workspace, p, terms)
	if err != nil || license == terms.License {
		return err
	}
	// Older replicas only recognize the CLOUD workspace marker, not the
	// signed CLOUD plan. Pin Stripe workspaces before publishing their grant.
	if license != "" && terms.Stripe == nil {
		if _, err := tx.ExecContext(ctx, `
			UPDATE workspace SET payload = jsonb_set(payload, '{pricingVersion}', '"CLOUD"')
			WHERE resource_id = $1 AND payload->>'pricingVersion' IS DISTINCT FROM 'CLOUD'`, workspace); err != nil {
			return err
		}
	}
	return writeCloudLicense(ctx, tx, workspace, license)
}

func writeCloudLicense(ctx context.Context, tx *sql.Tx, workspace, license string) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO setting (workspace, name, value) VALUES ($1, $2, jsonb_build_object('license', $3::text))
		ON CONFLICT (workspace, name) DO UPDATE
		SET value = jsonb_set(setting.value, '{license}', to_jsonb($3::text))`, workspace, storepb.SettingName_SYSTEM.String(), license)
	return err
}

// BackfillCloudLicenses also repairs writes from replicas that only persist
// billing. Include inactive subscriptions only if a grant may need revoking.
func (s *Store) BackfillCloudLicenses(ctx context.Context) error {
	rows, err := s.GetDB().QueryContext(ctx, `
		SELECT b.workspace, b.updated_at FROM subscription b
		JOIN workspace w ON w.resource_id = b.workspace AND NOT w.deleted
		WHERE b.payload->>'plan' IN ('CLOUD', $1)
			AND (b.payload->>'status' IN ('ACTIVE', $2) OR EXISTS (
				SELECT 1 FROM setting s WHERE s.workspace = b.workspace AND s.name = 'SYSTEM'
					AND s.value->>'license' <> ''
			))`, fmt.Sprint(int32(storepb.SubscriptionPayload_CLOUD)), fmt.Sprint(int32(storepb.SubscriptionPayload_ACTIVE)))
	if err != nil {
		return err
	}
	defer rows.Close()
	// Compare committed revisions, not a wall-clock watermark: an old writer
	// can commit after a scan with an updated_at from before the scan began.
	previous := s.reconciledBilling.Load()
	revisions := make(map[string]time.Time)
	for rows.Next() {
		var workspace string
		var updated time.Time
		if err := rows.Scan(&workspace, &updated); err != nil {
			return err
		}
		revisions[workspace] = updated
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for workspace, updated := range revisions {
		if previous != nil && (*previous)[workspace].Equal(updated) {
			continue
		}
		reconciled, err := s.backfillCloudLicense(ctx, workspace)
		if err != nil {
			if errors.Is(err, errMalformedSubscription) {
				slog.ErrorContext(ctx, "Cannot reconcile malformed Cloud subscription; retaining existing license", slog.String("workspace", workspace))
				continue
			}
			return errors.Wrapf(err, "failed to sync Cloud license for workspace %s", workspace)
		}
		// A manual or legacy license can expire without a billing write.
		if !reconciled {
			delete(revisions, workspace)
		}
	}
	s.reconciledBilling.Store(&revisions)
	return nil
}

func (s *Store) backfillCloudLicense(ctx context.Context, workspace string) (bool, error) {
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	terms, err := s.lockBillingWorkspace(ctx, tx, workspace)
	if err != nil || terms == nil || !terms.Cloud || terms.Manual {
		return false, err
	}
	current, err := getSubscriptionByWorkspace(ctx, tx, workspace)
	if err != nil || current == nil || current.Payload.Plan != storepb.SubscriptionPayload_CLOUD {
		return false, err
	}
	p := current.Payload
	if p.Status == storepb.SubscriptionPayload_ACTIVE && (p.StripeSubscriptionId == "" || p.Seat <= 0 || !p.ExpiresAt.IsValid()) {
		return false, errMalformedSubscription
	}
	if err := s.syncCloudLicense(ctx, tx, workspace, terms, current.Payload); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// UpdateCloudLicense serializes manual activation with checkout reservation.
func (s *Store) UpdateCloudLicense(ctx context.Context, workspace, license string) error {
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	terms, err := s.lockBillingWorkspace(ctx, tx, workspace)
	if err != nil {
		return err
	}
	current, err := getSubscriptionByWorkspace(ctx, tx, workspace)
	if err != nil {
		return err
	}
	if terms == nil || !terms.Cloud || (current != nil && !current.IsSettled()) {
		return ErrCloudBillingUnresolved
	}
	if err := writeCloudLicense(ctx, tx, workspace, license); err != nil {
		return err
	}
	return tx.Commit()
}
