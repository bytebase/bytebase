// Package stripe handles Stripe webhook callbacks for SaaS subscription management.
package stripe

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/pkg/errors"
	stripego "github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/customer"
	"github.com/stripe/stripe-go/v87/webhook"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/enterprise"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	stripeplugin "github.com/bytebase/bytebase/backend/plugin/stripe"
	"github.com/bytebase/bytebase/backend/store"
)

// WebhookHandler handles Stripe webhook events.
type WebhookHandler struct {
	store          *store.Store
	licenseService *enterprise.LicenseService
	webhookSecret  string
}

// NewWebhookHandler creates a new WebhookHandler.
func NewWebhookHandler(store *store.Store, licenseService *enterprise.LicenseService, webhookSecret string) *WebhookHandler {
	return &WebhookHandler{
		store:          store,
		licenseService: licenseService,
		webhookSecret:  webhookSecret,
	}
}

// RegisterRoutes registers the Stripe webhook route.
func (h *WebhookHandler) RegisterRoutes(g *echo.Group) {
	g.POST("/callback", h.handleCallback)
}

func (h *WebhookHandler) handleCallback(c *echo.Context) error {
	ctx := c.Request().Context()
	body, err := io.ReadAll(c.Request().Body)
	if err != nil {
		slog.Error("failed to read stripe webhook request body", log.BBError(err))
		return c.String(http.StatusBadRequest, "failed to read request body")
	}

	sig := c.Request().Header.Get("Stripe-Signature")
	// Our Stripe account is pinned to the basil API version, but stripe-go
	// targets endive. Existing webhook endpoints can't have their API version
	// changed in the Stripe Dashboard, so we accept the version mismatch — every
	// Subscription/Invoice field this handler reads is schema-identical between
	// basil and endive. Re-verify that on the next stripe-go major bump.
	event, err := webhook.ConstructEventWithOptions(body, sig, h.webhookSecret, webhook.ConstructEventOptions{
		IgnoreAPIVersionMismatch: true,
	})
	if err != nil {
		slog.Error("stripe webhook signature verification failed", log.BBError(err))
		return c.String(http.StatusBadRequest, "invalid signature")
	}

	if err := h.processEvent(ctx, &event); err != nil {
		slog.Error("failed to process stripe webhook event",
			log.BBError(err),
			slog.String("type", string(event.Type)),
			slog.String("id", event.ID),
		)
		return c.JSON(http.StatusInternalServerError, map[string]string{"status": "error"})
	}

	return c.JSON(http.StatusOK, map[string]string{"status": "success"})
}

func (h *WebhookHandler) processEvent(ctx context.Context, event *stripego.Event) error {
	switch event.Type {
	case
		"customer.subscription.created",
		"customer.subscription.updated",
		"customer.subscription.deleted",
		"customer.subscription.paused",
		"customer.subscription.resumed":
		return h.handleSubscriptionStatusChange(ctx, event)
	case "invoice.paid", "invoice.payment_failed":
		return h.handleInvoice(ctx, event)
	default:
		return nil
	}
}

// A tier switch cancels the old subscription before creating its replacement.
// Route callbacks by the persisted workspace and billing record, not by the
// Free entitlement between those two events.
func (h *WebhookHandler) tierEventSubscription(ctx context.Context, workspace, subscriptionID string, eventType stripego.EventType) (*store.SubscriptionMessage, bool, error) {
	version, err := h.store.GetWorkspacePricingVersion(ctx, workspace)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil || version != storepb.WorkspacePayload_PRICING_VERSION_UNSPECIFIED {
		return nil, false, err
	}
	existing, err := h.store.GetSubscriptionByWorkspace(ctx, workspace)
	if err != nil {
		return nil, false, err
	}
	if existing == nil {
		return nil, true, nil
	}
	current := existing.Payload
	if existing.HasTierCheckout() && subscriptionID == "" {
		return nil, false, nil
	}
	if current.GetPlan() == storepb.SubscriptionPayload_CLOUD {
		// Older tier links were not recorded. Verify late payment events rather
		// than silently accepting a second live subscription.
		if current.Status != storepb.SubscriptionPayload_CANCELED && current.StripeSubscriptionId != "" && subscriptionID != "" &&
			(eventType == stripego.EventTypeInvoicePaid || eventType == stripego.EventTypeCustomerSubscriptionCreated) {
			return existing, true, nil
		}
		accept := existing.IsUnboundCloudCheckout() && subscriptionID != "" &&
			eventType != stripego.EventTypeCustomerSubscriptionDeleted && eventType != stripego.EventTypeCustomerSubscriptionPaused
		return existing, accept, nil
	}
	// Canceled Stripe IDs are terminal, even if a delayed update arrives later.
	canceled := current.GetStatus() == storepb.SubscriptionPayload_CANCELED
	if canceled && (subscriptionID == "" || subscriptionID == current.StripeSubscriptionId) {
		return nil, false, nil
	}
	if subscriptionID != current.StripeSubscriptionId && current.StripeSubscriptionId != "" {
		switch eventType {
		case stripego.EventTypeCustomerSubscriptionDeleted, stripego.EventTypeCustomerSubscriptionPaused:
			return nil, false, nil
		case stripego.EventTypeInvoicePaid:
			// A replacement must establish its ID before an invoice can renew it.
			return existing, subscriptionID == "", nil
		}
	}
	return existing, true, nil
}

func (h *WebhookHandler) saveTierEvent(ctx context.Context, workspace string, eventType stripego.EventType, current *store.SubscriptionMessage, next *storepb.SubscriptionPayload) error {
	saved, err := h.licenseService.ApplyTierSubscription(ctx, workspace, current, next)
	if err != nil || saved {
		return err
	}
	// A replacement may have won while we were fetching the customer. Only
	// ask Stripe to retry if this event is still relevant to the new revision.
	_, accept, err := h.tierEventSubscription(ctx, workspace, next.StripeSubscriptionId, eventType)
	if err != nil || !accept {
		return err
	}
	return errors.New("subscription changed while applying Stripe event")
}

func (h *WebhookHandler) handleSubscriptionStatusChange(ctx context.Context, event *stripego.Event) error {
	var sub stripego.Subscription
	if err := json.Unmarshal(event.Data.Raw, &sub); err != nil {
		slog.Error("failed to unmarshal stripe subscription from webhook",
			log.BBError(err),
			slog.String("event_type", string(event.Type)),
			slog.String("event_id", event.ID),
		)
		return errors.Wrap(err, "failed to unmarshal subscription")
	}

	if sub.Metadata["source"] != stripeplugin.WebhookSource {
		return nil
	}

	workspace := sub.Metadata["workspace"]
	if workspace == "" {
		slog.Error("missing workspace in stripe subscription metadata",
			slog.String("stripe_subscription_id", sub.ID),
			slog.String("event_type", string(event.Type)),
			slog.String("event_id", event.ID),
		)
		return nil
	}

	if isCloudMetadata(sub.Metadata) {
		return h.reconcileCloud(ctx, &sub, nil)
	}
	current, accept, err := h.tierEventSubscription(ctx, workspace, sub.ID, event.Type)
	if err != nil || !accept {
		return err
	}
	return h.applyTierStatus(ctx, workspace, current, event.Type, &sub)
}

func (h *WebhookHandler) applyTierStatus(ctx context.Context, workspace string, current *store.SubscriptionMessage, eventType stripego.EventType, sub *stripego.Subscription) error {
	// An active event can be the first notification of a replacement or a
	// delayed snapshot of its canceled predecessor. Check Stripe before switching IDs.
	replacingCheckout := current != nil && current.Payload.Plan == storepb.SubscriptionPayload_CLOUD
	replacement := current != nil && current.Payload.StripeSubscriptionId != "" && current.Payload.StripeSubscriptionId != sub.ID
	if replacement || replacingCheckout {
		live, err := stripeplugin.GetSubscription(sub.ID, []string{"customer"})
		if stripeplugin.IsResourceMissingError(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if live.ID != sub.ID || live.Metadata["source"] != stripeplugin.WebhookSource || live.Metadata["workspace"] != workspace ||
			isCloudMetadata(live.Metadata) || live.Status == stripego.SubscriptionStatusCanceled || live.Status == stripego.SubscriptionStatusIncompleteExpired {
			return nil
		}
		if replacingCheckout && (live.Status != stripego.SubscriptionStatusActive ||
			(live.Metadata["plan"] != storepb.SubscriptionPayload_TEAM.String() && live.Metadata["plan"] != storepb.SubscriptionPayload_ENTERPRISE.String())) {
			return nil
		}
		if replacingCheckout && current.Payload.StripeSubscriptionId != "" {
			return errors.New("active legacy subscription conflicts with Cloud billing; reconcile both Stripe subscriptions")
		}
		sub = live
	}

	status, err := mapStripeStatus(sub.Status)
	if err != nil {
		slog.Error("unsupported stripe subscription status",
			log.BBError(err),
			slog.String("workspace", workspace),
			slog.String("stripe_subscription_id", sub.ID),
			slog.String("stripe_status", string(sub.Status)),
		)
		return err
	}
	if replacement && eventType != stripego.EventTypeCustomerSubscriptionCreated && status != storepb.SubscriptionPayload_ACTIVE {
		return nil
	}

	stripeCustomer, err := getStripeCustomer(sub.Customer)
	if err != nil {
		slog.Error("failed to get stripe customer",
			log.BBError(err),
			slog.String("workspace", workspace),
			slog.String("stripe_subscription_id", sub.ID),
		)
		return err
	}

	slog.Info("stripe subscription status changed",
		slog.String("event_type", string(eventType)),
		slog.String("workspace", workspace),
		slog.String("stripe_subscription_id", sub.ID),
		slog.String("stripe_status", string(sub.Status)),
		slog.String("mapped_status", status.String()),
	)

	var payload *storepb.SubscriptionPayload
	if current != nil && current.Payload.StripeSubscriptionId == sub.ID {
		payload = current.Payload
	} else {
		payload, err = buildPayloadFromMetadata(sub.Metadata)
		if err != nil {
			slog.Error("failed to build payload from stripe metadata",
				log.BBError(err),
				slog.String("workspace", workspace),
				slog.String("stripe_subscription_id", sub.ID),
			)
			return errors.Wrapf(err, "failed to build payload from metadata for workspace %s", workspace)
		}
	}

	payload.Status = status
	payload.StripeSubscriptionId = sub.ID
	payload.StripeCustomerId = stripeCustomer.ID

	if (eventType == stripego.EventTypeCustomerSubscriptionCreated || payload.ExpiresAt == nil) &&
		sub.Items != nil && len(sub.Items.Data) > 0 && sub.Items.Data[0] != nil && sub.Items.Data[0].CurrentPeriodEnd > 0 {
		expiresAt := time.Unix(sub.Items.Data[0].CurrentPeriodEnd, 0).UTC()
		payload.ExpiresAt = timestamppb.New(expiresAt)
	}

	if replacingCheckout {
		if !payload.ExpiresAt.AsTime().After(time.Now()) {
			return errors.New("replacement subscription has no current paid term")
		}
		if start := sub.Items.Data[0].CurrentPeriodStart; start > 0 {
			payload.StartedAt = timestamppb.New(time.Unix(start, 0))
		}
		if current.Payload.Status != storepb.SubscriptionPayload_CANCELED {
			if err := stripeplugin.CloseUnpaidCloudCheckout(workspace, current.Payload); err != nil {
				return err
			}
		}
	}
	return h.saveTierEvent(ctx, workspace, eventType, current, payload)
}

func (h *WebhookHandler) handleInvoice(ctx context.Context, event *stripego.Event) error {
	var inv stripego.Invoice
	if err := json.Unmarshal(event.Data.Raw, &inv); err != nil {
		slog.Error("failed to unmarshal stripe invoice from webhook",
			log.BBError(err),
			slog.String("event_id", event.ID),
		)
		return errors.Wrap(err, "failed to unmarshal invoice")
	}

	// The invoice parent holds a snapshot; a proration's first line can be
	// a credit for the old quantity and reflect different metadata.
	if inv.Parent != nil && inv.Parent.SubscriptionDetails != nil {
		parent := inv.Parent.SubscriptionDetails
		if isCloudMetadata(parent.Metadata) {
			if parent.Subscription == nil || inv.ID == "" ||
				(event.Type == stripego.EventTypeInvoicePaid && inv.Status != stripego.InvoiceStatusPaid) {
				return nil
			}
			return h.reconcileCloud(ctx, &stripego.Subscription{
				ID: parent.Subscription.ID, Customer: inv.Customer, Metadata: parent.Metadata,
			}, &inv)
		}
	}
	if event.Type != stripego.EventTypeInvoicePaid {
		return nil
	}
	if inv.Lines == nil || len(inv.Lines.Data) == 0 || inv.Lines.Data[0] == nil {
		slog.Error("stripe invoice has no line items",
			slog.String("invoice_id", inv.ID),
			slog.String("event_id", event.ID),
		)
		return errors.Errorf("invoice %s has no line items", inv.ID)
	}

	metadata := inv.Lines.Data[0].Metadata
	if metadata["source"] != stripeplugin.WebhookSource || isCloudMetadata(metadata) {
		return nil
	}

	workspace := metadata["workspace"]
	if workspace == "" {
		slog.Error("missing workspace in invoice metadata",
			slog.String("invoice_id", inv.ID),
			slog.String("event_id", event.ID),
		)
		return nil
	}

	var stripeSubID string
	if inv.Parent != nil && inv.Parent.SubscriptionDetails != nil && inv.Parent.SubscriptionDetails.Subscription != nil {
		stripeSubID = inv.Parent.SubscriptionDetails.Subscription.ID
	}
	existing, accept, err := h.tierEventSubscription(ctx, workspace, stripeSubID, event.Type)
	if err != nil || !accept {
		return err
	}
	if existing != nil && existing.Payload.Plan == storepb.SubscriptionPayload_CLOUD {
		// The invoice may arrive before subscription.created. Use the live
		// tier's terms rather than a potentially stale invoice line.
		return h.applyTierStatus(ctx, workspace, existing, event.Type, inv.Parent.SubscriptionDetails.Subscription)
	}
	stripeCustomer, err := getStripeCustomer(inv.Customer)
	if err != nil {
		slog.Error("failed to get stripe customer from invoice",
			log.BBError(err),
			slog.String("workspace", workspace),
			slog.String("invoice_id", inv.ID),
		)
		return err
	}

	payload, err := buildPayloadFromMetadata(metadata)
	if err != nil {
		slog.Error("failed to build payload from invoice metadata",
			log.BBError(err),
			slog.String("workspace", workspace),
			slog.String("invoice_id", inv.ID),
		)
		return errors.Wrapf(err, "failed to build payload from invoice metadata for workspace %s", workspace)
	}

	lineData := inv.Lines.Data[0]
	startedAt := time.Unix(lineData.Period.Start, 0).UTC()
	expiresAt := time.Unix(lineData.Period.End, 0).UTC()

	slog.Info("stripe invoice paid",
		slog.String("workspace", workspace),
		slog.String("stripe_subscription_id", stripeSubID),
		slog.String("invoice_id", inv.ID),
		slog.String("plan", payload.Plan.String()),
		slog.Int("seats", int(payload.Seat)),
		slog.Int("instances", int(payload.InstanceCount)),
		slog.Time("started_at", startedAt),
		slog.Time("expires_at", expiresAt),
	)

	payload.Status = storepb.SubscriptionPayload_ACTIVE
	payload.StartedAt = timestamppb.New(startedAt)
	payload.ExpiresAt = timestamppb.New(expiresAt)
	payload.StripeSubscriptionId = stripeSubID
	payload.StripeCustomerId = stripeCustomer.ID
	// An invoice for the old subscription does not settle its replacement checkout.
	if existing.HasTierCheckout() && stripeSubID == existing.Payload.StripeSubscriptionId {
		payload.StripeCheckoutSessionId = existing.Payload.StripeCheckoutSessionId
	}

	return h.saveTierEvent(ctx, workspace, event.Type, existing, payload)
}

// buildPayloadFromMetadata constructs a SubscriptionPayload from Stripe metadata.
// Returns error if any required field is missing or invalid.
func buildPayloadFromMetadata(metadata map[string]string) (*storepb.SubscriptionPayload, error) {
	plan, err := parsePlan(metadata["plan"])
	if err != nil {
		return nil, errors.Wrap(err, "metadata missing valid plan")
	}
	interval, err := parseInterval(metadata["interval"])
	if err != nil {
		return nil, errors.Wrap(err, "metadata missing valid interval")
	}
	instanceCount, err := strconv.Atoi(metadata["instance_count"])
	if err != nil {
		return nil, errors.Wrapf(err, "metadata missing valid instance_count %q", metadata["instance_count"])
	}
	userCount, err := strconv.Atoi(metadata["user_count"])
	if err != nil {
		return nil, errors.Wrapf(err, "metadata missing valid user_count %q", metadata["user_count"])
	}

	return &storepb.SubscriptionPayload{
		Plan:          plan,
		Interval:      interval,
		InstanceCount: int32(instanceCount),
		Seat:          int32(userCount),
	}, nil
}

func mapStripeStatus(status stripego.SubscriptionStatus) (storepb.SubscriptionPayload_Status, error) {
	switch status {
	case stripego.SubscriptionStatusActive, stripego.SubscriptionStatusTrialing:
		return storepb.SubscriptionPayload_ACTIVE, nil
	case stripego.SubscriptionStatusCanceled:
		return storepb.SubscriptionPayload_CANCELED, nil
	case stripego.SubscriptionStatusPastDue, stripego.SubscriptionStatusUnpaid,
		stripego.SubscriptionStatusPaused, stripego.SubscriptionStatusIncomplete,
		stripego.SubscriptionStatusIncompleteExpired:
		return storepb.SubscriptionPayload_PAUSED, nil
	default:
		return storepb.SubscriptionPayload_STATUS_UNSPECIFIED, errors.Errorf("unsupported stripe subscription status %v", status)
	}
}

func parsePlan(s string) (storepb.SubscriptionPayload_Plan, error) {
	v, ok := storepb.SubscriptionPayload_Plan_value[s]
	if !ok {
		return storepb.SubscriptionPayload_PLAN_UNSPECIFIED, errors.Errorf("unknown plan %q", s)
	}
	return storepb.SubscriptionPayload_Plan(v), nil
}

func parseInterval(s string) (storepb.SubscriptionPayload_BillingInterval, error) {
	v, ok := storepb.SubscriptionPayload_BillingInterval_value[s]
	if !ok {
		return storepb.SubscriptionPayload_BILLING_INTERVAL_UNSPECIFIED, errors.Errorf("unknown interval %q", s)
	}
	return storepb.SubscriptionPayload_BillingInterval(v), nil
}

// getStripeCustomer gets the full customer object.
// Stripe webhooks may only include the customer ID, not the full object.
func getStripeCustomer(c *stripego.Customer) (*stripego.Customer, error) {
	if c == nil {
		return nil, errors.New("empty customer field")
	}
	if c.ID != "" && c.Email != "" {
		return c, nil
	}
	return customer.Get(c.ID, nil)
}
