package stripe

import (
	"context"
	"database/sql"
	"time"

	"github.com/pkg/errors"
	stripego "github.com/stripe/stripe-go/v87"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	stripeplugin "github.com/bytebase/bytebase/backend/plugin/stripe"
)

func isCloudMetadata(metadata map[string]string) bool {
	return metadata["plan"] == storepb.SubscriptionPayload_CLOUD.String() || metadata[stripeplugin.CloudCheckoutKey] != ""
}

// Webhooks can be duplicated or delivered out of order. Reconcile against
// live Stripe state and only replace the exact billing record we verified.
func (h *WebhookHandler) reconcileCloud(ctx context.Context, event *stripego.Subscription, invoiceID string) error {
	workspace := event.Metadata["workspace"]
	if workspace == "" || event.Metadata["source"] != stripeplugin.WebhookSource {
		return nil
	}
	cloud, err := h.licenseService.IsCloudWorkspace(ctx, workspace)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil || !cloud {
		return err
	}
	row, err := h.store.GetSubscriptionByWorkspace(ctx, workspace)
	if err != nil || row == nil || !stripeplugin.MatchesCloudSubscription(event, workspace, row.Payload) ||
		row.Payload.Status == storepb.SubscriptionPayload_CANCELED {
		return err
	}
	sub, err := stripeplugin.GetSubscription(event.ID, []string{"latest_invoice"})
	if err != nil {
		return err
	}
	if sub.ID != event.ID || sub.Customer == nil || sub.Customer.ID != event.Customer.ID ||
		!stripeplugin.MatchesCloudSubscription(sub, workspace, row.Payload) ||
		(invoiceID != "" && (sub.LatestInvoice == nil || invoiceID != sub.LatestInvoice.ID)) {
		return nil
	}
	next := cloudBillingState(row.Payload, sub)
	if next == nil || proto.Equal(next, row.Payload) {
		return nil
	}
	swapped, err := h.store.CompareAndSwapCloudSubscription(ctx, workspace, row, next)
	if err != nil {
		return err
	}
	if !swapped {
		return errors.New("Cloud billing changed during reconciliation; retry webhook")
	}
	return nil
}

func cloudBillingState(current *storepb.SubscriptionPayload, sub *stripego.Subscription) *storepb.SubscriptionPayload {
	next := proto.CloneOf(current)
	next.StripeCustomerId = sub.Customer.ID
	next.StripeSubscriptionId = sub.ID
	next.StripeCheckoutSessionId = ""
	switch {
	case sub.Status == stripego.SubscriptionStatusCanceled || sub.Status == stripego.SubscriptionStatusIncompleteExpired:
		next.Status = storepb.SubscriptionPayload_CANCELED
	case sub.Status == stripego.SubscriptionStatusPaused || sub.Status == stripego.SubscriptionStatusUnpaid || sub.PauseCollection != nil:
		next.Status = storepb.SubscriptionPayload_PAUSED
	case sub.Status == stripego.SubscriptionStatusPastDue:
		if sub.LatestInvoice != nil && sub.LatestInvoice.BillingReason == stripego.InvoiceBillingReasonSubscriptionUpdate {
			return nil // A failed seat edit cannot revoke the existing paid term.
		}
		next.Status = storepb.SubscriptionPayload_PAUSED
	case sub.Status == stripego.SubscriptionStatusActive:
		model, err := stripeplugin.CloudPriceModel(sub)
		if err != nil || !paidCloudInvoice(current, sub, model.Seats, model.GetPrice()) {
			return nil
		}
		item := sub.Items.Data[0]
		next.Status = storepb.SubscriptionPayload_ACTIVE
		next.StartedAt = timestamppb.New(time.Unix(item.CurrentPeriodStart, 0))
		next.ExpiresAt = timestamppb.New(time.Unix(item.CurrentPeriodEnd, 0))
		next.Seat = model.Seats
		next.InstanceCount = model.Plan.InstanceCount
		next.Interval = model.Interval
	default:
		return nil
	}
	return next
}

func paidCloudInvoice(current *storepb.SubscriptionPayload, sub *stripego.Subscription, seats int32, amount int64) bool {
	inv := sub.LatestInvoice
	if inv == nil || inv.ID == "" || inv.Status != stripego.InvoiceStatusPaid || inv.Currency != stripego.CurrencyUSD ||
		inv.Customer == nil || inv.Customer.ID != sub.Customer.ID || inv.Parent == nil || inv.Parent.SubscriptionDetails == nil ||
		inv.Lines == nil || inv.Lines.HasMore || inv.AmountRemaining != 0 {
		return false
	}
	parent := inv.Parent.SubscriptionDetails
	if parent.Subscription == nil || parent.Subscription.ID != sub.ID || parent.Metadata["source"] != stripeplugin.WebhookSource ||
		parent.Metadata["workspace"] != sub.Metadata["workspace"] || parent.Metadata["plan"] != current.Plan.String() ||
		parent.Metadata[stripeplugin.CloudCheckoutKey] != current.CloudCheckoutId {
		return false
	}
	item := sub.Items.Data[0]
	startSec, endSec := item.CurrentPeriodStart, item.CurrentPeriodEnd
	nowSec := time.Now().Unix()
	if startSec <= 0 || startSec > nowSec || endSec <= nowSec {
		return false
	}
	update := inv.BillingReason == stripego.InvoiceBillingReasonSubscriptionUpdate
	sameTerm := startSec == current.StartedAt.GetSeconds() && endSec == current.ExpiresAt.GetSeconds()
	switch inv.BillingReason {
	case stripego.InvoiceBillingReasonSubscriptionCreate:
		if seats != current.Seat || (current.StartedAt != nil && !sameTerm) {
			return false
		}
	case stripego.InvoiceBillingReasonSubscriptionCycle:
		// A renewal can overtake the previous term's seat edit. Only a new
		// paid term can replace stale seats from its immutable invoice snapshot.
		if !sameTerm && startSec < current.ExpiresAt.GetSeconds() {
			return false
		}
		if (sameTerm || current.StartedAt == nil) && seats != current.Seat {
			return false
		}
		if parent.Metadata["user_count"] != sub.Metadata["user_count"] ||
			parent.Metadata["interval"] != sub.Metadata["interval"] || parent.Metadata["instance_count"] != sub.Metadata["instance_count"] {
			return false
		}
	case stripego.InvoiceBillingReasonSubscriptionUpdate:
		if !sameTerm {
			return false
		}
	default:
		return false
	}

	// An edit credits the old item and charges the new quantity for the
	// remaining term. The credit may come first, or cover the entire charge.
	for _, line := range inv.Lines.Data {
		if line == nil || line.Parent == nil || line.Parent.SubscriptionItemDetails == nil ||
			line.Period == nil || line.Period.Start < startSec || line.Period.Start >= endSec || line.Period.End != endSec ||
			line.Pricing == nil || line.Pricing.PriceDetails == nil || line.Pricing.PriceDetails.Price == nil ||
			line.Pricing.PriceDetails.Price.ID != item.Price.ID || line.Quantity != item.Quantity || line.Amount < 0 {
			continue
		}
		detail := line.Parent.SubscriptionItemDetails
		if detail.Subscription == sub.ID && detail.SubscriptionItem == item.ID && detail.Proration == update &&
			(update || (line.Period.Start == startSec && line.Amount == amount && inv.Total == amount)) {
			return true
		}
	}
	return false
}
