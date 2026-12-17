package stripe

import (
	"context"
	"database/sql"
	"time"

	"github.com/pkg/errors"
	stripego "github.com/stripe/stripe-go/v87"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/bytebase/bytebase/backend/enterprise/pricing"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	stripeplugin "github.com/bytebase/bytebase/backend/plugin/stripe"
)

func isCloudMetadata(metadata map[string]string) bool {
	return metadata["plan"] == storepb.SubscriptionPayload_CLOUD.String() ||
		metadata[stripeplugin.CloudCheckoutKey] != "" || metadata[stripeplugin.CloudOrderKey] != ""
}

// Webhooks can be duplicated or delivered out of order. Reconcile against
// live Stripe state and only replace the exact billing record we verified.
func (h *WebhookHandler) reconcileCloud(ctx context.Context, event *stripego.Subscription, invoice *stripego.Invoice) error {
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
		!stripeplugin.MatchesCloudSubscription(sub, workspace, row.Payload) {
		return nil
	}
	next := cloudEventState(row.Payload, sub, invoice)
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

func cloudEventState(current *storepb.SubscriptionPayload, sub *stripego.Subscription, invoice *stripego.Invoice) *storepb.SubscriptionPayload {
	if invoice == nil {
		return CloudBillingState(current, sub)
	}
	// A proration can already be the latest invoice when the signed renewal
	// arrives. Verify the full term at the old quantity before applying the edit.
	if invoice.BillingReason == stripego.InvoiceBillingReasonSubscriptionCycle &&
		current.PendingSeat != 0 && current.GetPreviousCloudOrder().GetId() != "" &&
		sub.Status == stripego.SubscriptionStatusActive && sub.PauseCollection == nil &&
		sub.Metadata[stripeplugin.CloudOrderKey] == current.GetCloudOrder().GetId() {
		live, err := stripeplugin.CloudPriceModel(sub)
		if err != nil || current.CloudSeatPrice != live.Plan.PricePerSeatPerMonth || live.Seats != current.PendingSeat {
			return nil
		}
		before, err := pricing.NewPriceModel(current.Plan, current.Interval, current.Seat)
		if err == nil && paidCloudInvoice(current, sub, invoice, before, current.PreviousCloudOrder.Id) != nil {
			renewed := proto.CloneOf(current)
			renewed.Status = storepb.SubscriptionPayload_ACTIVE
			renewed.StartedAt = timestamppb.New(time.Unix(sub.Items.Data[0].CurrentPeriodStart, 0))
			renewed.ExpiresAt = timestamppb.New(time.Unix(sub.Items.Data[0].CurrentPeriodEnd, 0))
			renewed.CloudOrder.EffectiveTime = nil
			if edited := CloudBillingState(renewed, sub); edited != nil {
				return edited
			}
			return renewed
		}
	}
	if sub.LatestInvoice == nil || sub.LatestInvoice.ID != invoice.ID {
		return nil
	}
	return CloudBillingState(current, sub)
}

// CloudBillingState derives the billing record from a live Stripe subscription
// with its latest invoice expanded. Callers must verify MatchesCloudSubscription first.
func CloudBillingState(current *storepb.SubscriptionPayload, sub *stripego.Subscription) *storepb.SubscriptionPayload {
	next := proto.CloneOf(current)
	next.StripeCustomerId = sub.Customer.ID
	next.StripeSubscriptionId = sub.ID
	next.StripeCheckoutSessionId = ""
	switch {
	case sub.Status == stripego.SubscriptionStatusCanceled || sub.Status == stripego.SubscriptionStatusIncompleteExpired:
		next.Status = storepb.SubscriptionPayload_CANCELED
		next.PendingSeat = 0
		next.PreviousCloudOrder = nil
		next.CloudCancelPending = false
		next.CloudCancelAtPeriodEnd = false
	case sub.Status == stripego.SubscriptionStatusPaused || sub.PauseCollection != nil:
		next.Status = storepb.SubscriptionPayload_PAUSED
	case sub.Status == stripego.SubscriptionStatusPastDue || sub.Status == stripego.SubscriptionStatusUnpaid:
		if sub.LatestInvoice != nil && sub.LatestInvoice.BillingReason == stripego.InvoiceBillingReasonSubscriptionUpdate {
			return nil // A failed seat edit cannot revoke the existing paid term.
		}
		// Leave the last paid expiry intact. The resolver bounds grace even
		// if no more callbacks arrive after this payment attempt.
		if current.Status == storepb.SubscriptionPayload_ACTIVE && time.Now().Before(current.ExpiresAt.AsTime().Add(pricing.CloudRenewalGrace)) {
			return nil
		}
		next.Status = storepb.SubscriptionPayload_PAUSED
	case sub.Status == stripego.SubscriptionStatusActive:
		model, err := stripeplugin.CloudPriceModel(sub)
		if err != nil || current.CloudSeatPrice != model.Plan.PricePerSeatPerMonth || current.GetCloudOrder().GetId() == "" {
			return nil
		}
		item := sub.Items.Data[0]
		orderID := sub.Metadata[stripeplugin.CloudOrderKey]
		sameTerm := item.CurrentPeriodStart == current.StartedAt.GetSeconds() && item.CurrentPeriodEnd == current.ExpiresAt.GetSeconds()
		unchanged := orderID == current.CloudOrder.Id && current.PendingSeat == 0 && model.Seats == current.Seat
		reduction := orderID == current.CloudOrder.Id && current.PendingSeat == model.Seats && model.Seats < current.Seat
		resumeUnapplied := current.Status == storepb.SubscriptionPayload_PAUSED && current.PendingSeat != 0 &&
			current.CloudOrder.EffectiveTime == nil && orderID == current.GetPreviousCloudOrder().GetId() && model.Seats == current.Seat
		if sameTerm && current.Status == storepb.SubscriptionPayload_PAUSED && (reduction || resumeUnapplied) {
			// Neither a scheduled reduction nor an edit that never reached Stripe
			// has a new invoice. Verify the paid order without retiring the edit.
			before, err := pricing.NewPriceModel(current.Plan, current.Interval, current.Seat)
			confirmed := proto.CloneOf(current)
			confirmed.PendingSeat, confirmed.CloudOrder = 0, current.PreviousCloudOrder
			if err != nil || paidCloudInvoice(confirmed, sub, sub.LatestInvoice, before, confirmed.GetCloudOrder().GetId()) == nil {
				return nil
			}
			next.Status = storepb.SubscriptionPayload_ACTIVE
		}
		// Stripe can reverse cancellation or acknowledge a reduction without
		// issuing a new invoice. Neither operation changes this term's paid seats.
		if next.Status == storepb.SubscriptionPayload_ACTIVE && sameTerm && (unchanged || reduction || resumeUnapplied) {
			next.CloudCancelAtPeriodEnd = sub.CancelAtPeriodEnd
			if sub.CancelAtPeriodEnd {
				next.CloudCancelPending = false
			}
			if reduction {
				next.CloudOrder.EffectiveTime = next.ExpiresAt
			}
			return next
		}
		period := paidCloudInvoice(current, sub, sub.LatestInvoice, model, orderID)
		if period == nil {
			return nil
		}
		next.Status = storepb.SubscriptionPayload_ACTIVE
		next.StartedAt = timestamppb.New(time.Unix(item.CurrentPeriodStart, 0))
		next.ExpiresAt = timestamppb.New(time.Unix(item.CurrentPeriodEnd, 0))
		next.Seat = model.Seats
		next.InstanceCount = model.Plan.InstanceCount
		next.Interval = model.Interval
		next.CloudCancelAtPeriodEnd = sub.CancelAtPeriodEnd
		if sub.CancelAtPeriodEnd || item.CurrentPeriodEnd > current.ExpiresAt.GetSeconds() {
			next.CloudCancelPending = false
		}
		// An unchanged renewal can settle between the edit's preflight and
		// Stripe write. Advance the term without discarding the reserved order.
		if orderID == current.GetPreviousCloudOrder().GetId() {
			next.CloudOrder.EffectiveTime = nil
			return next
		}
		if current.StartedAt == nil || current.PendingSeat != 0 {
			next.CloudOrder.EffectiveTime = timestamppb.New(time.Unix(period.Start, 0))
		}
		next.PreviousCloudOrder = nil
		next.PendingSeat = 0
	default:
		return nil
	}
	return next
}

// A renewal must match the reserved edit or its unchanged predecessor.
func matchesCloudOrder(current *storepb.SubscriptionPayload, orderID string, seats int32, newCycle bool) bool {
	if orderID == "" || current.GetCloudOrder().GetId() == "" {
		return false
	}
	if current.PendingSeat == 0 {
		return orderID == current.GetCloudOrder().GetId() && seats == current.Seat
	}
	if orderID == current.GetPreviousCloudOrder().GetId() {
		return newCycle && seats == current.Seat
	}
	return orderID == current.GetCloudOrder().GetId() && seats == current.PendingSeat && (newCycle || seats > current.Seat)
}

func paidCloudInvoice(current *storepb.SubscriptionPayload, sub *stripego.Subscription, inv *stripego.Invoice, model *pricing.PriceModel, orderID string) *stripego.Period {
	if inv == nil || inv.ID == "" || inv.Status != stripego.InvoiceStatusPaid || inv.Currency != stripego.CurrencyUSD ||
		inv.Customer == nil || inv.Customer.ID != sub.Customer.ID || inv.Parent == nil || inv.Parent.SubscriptionDetails == nil ||
		inv.Lines == nil || inv.Lines.HasMore || inv.AmountRemaining != 0 || inv.AmountPaid < inv.AmountDue || inv.Total < 0 {
		return nil
	}
	parent := inv.Parent.SubscriptionDetails
	if parent.Subscription == nil || parent.Subscription.ID != sub.ID {
		return nil
	}
	// Match the immutable invoice snapshot, not mutable line metadata.
	expected := stripeplugin.GetMetadata(sub.Metadata["workspace"], model)
	expected[stripeplugin.CloudCheckoutKey] = current.CloudCheckoutId
	expected[stripeplugin.CloudOrderKey] = orderID
	for key, value := range expected {
		if parent.Metadata[key] != value {
			return nil
		}
	}
	item := sub.Items.Data[0]
	startSec, endSec := item.CurrentPeriodStart, item.CurrentPeriodEnd
	nowSec := time.Now().Unix()
	if startSec <= 0 || startSec > nowSec || endSec <= nowSec {
		return nil
	}
	update := inv.BillingReason == stripego.InvoiceBillingReasonSubscriptionUpdate
	// Near term end, a paid proration and its debit line can both round to zero.
	if inv.Total == 0 && (!update || inv.AmountDue != 0 || inv.AmountPaid != 0) {
		return nil
	}
	sameTerm := startSec == current.StartedAt.GetSeconds() && endSec == current.ExpiresAt.GetSeconds()
	newCycle := inv.BillingReason == stripego.InvoiceBillingReasonSubscriptionCycle && !sameTerm
	if !matchesCloudOrder(current, parent.Metadata[stripeplugin.CloudOrderKey], model.Seats, newCycle) {
		return nil
	}
	switch inv.BillingReason {
	case stripego.InvoiceBillingReasonSubscriptionCreate:
		if current.PendingSeat != 0 || (current.StartedAt != nil && !sameTerm) {
			return nil
		}
	case stripego.InvoiceBillingReasonSubscriptionCycle:
		if (newCycle && startSec < current.ExpiresAt.GetSeconds()) || (sameTerm && current.PendingSeat != 0) {
			return nil
		}
	case stripego.InvoiceBillingReasonSubscriptionUpdate:
		if !sameTerm {
			return nil
		}
	default:
		return nil
	}

	// An increase credits the old quantity and bills the new one for the
	// remaining term. The credit may be the first line.
	amount := model.GetPrice()
	for _, line := range inv.Lines.Data {
		if line == nil || line.Parent == nil || line.Parent.SubscriptionItemDetails == nil ||
			line.Period == nil || line.Period.Start < startSec || line.Period.Start >= endSec || line.Period.End != endSec ||
			line.Pricing == nil || line.Pricing.PriceDetails == nil || line.Pricing.PriceDetails.Price == nil ||
			line.Pricing.PriceDetails.Price.ID != item.Price.ID || line.Quantity != int64(model.Seats-model.Plan.FreeSeatCount) || line.Amount < 0 || line.Amount > amount {
			continue
		}
		detail := line.Parent.SubscriptionItemDetails
		if detail.Subscription == sub.ID && detail.SubscriptionItem == item.ID && detail.Proration == update &&
			((update && inv.Total <= line.Amount) || (!update && line.Period.Start == startSec && line.Amount == amount && inv.Total == amount)) {
			return line.Period
		}
	}
	return nil
}
