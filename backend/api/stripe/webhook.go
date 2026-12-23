// Package stripe handles Stripe webhook callbacks for SaaS subscription management.
package stripe

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"

	"github.com/labstack/echo/v5"
	"github.com/pkg/errors"
	stripego "github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"

	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/enterprise"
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

	if !isCloudMetadata(sub.Metadata) {
		return nil
	}
	return h.reconcileCloud(ctx, &sub, nil)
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
	if inv.Parent == nil || inv.Parent.SubscriptionDetails == nil {
		return nil
	}
	parent := inv.Parent.SubscriptionDetails
	if !isCloudMetadata(parent.Metadata) || parent.Subscription == nil || inv.ID == "" ||
		(event.Type == stripego.EventTypeInvoicePaid && inv.Status != stripego.InvoiceStatusPaid) {
		return nil
	}
	return h.reconcileCloud(ctx, &stripego.Subscription{
		ID: parent.Subscription.ID, Customer: inv.Customer, Metadata: parent.Metadata,
	}, &inv)
}
