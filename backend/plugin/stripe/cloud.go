package stripe

import (
	"fmt"
	"strconv"
	"time"

	"github.com/pkg/errors"
	stripego "github.com/stripe/stripe-go/v87"
	stripesubscription "github.com/stripe/stripe-go/v87/subscription"

	"github.com/bytebase/bytebase/backend/enterprise/pricing"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
)

// CloudCheckoutKey binds a paid Stripe subscription to a reserved checkout.
const CloudCheckoutKey = "cloud_checkout_id"

// CloudOrderKey identifies the exact requested seat count within a checkout.
const CloudOrderKey = "cloud_order_id"

var ErrCloudSubscriptionChanged = errors.New("subscription changed; refresh Cloud billing before trying again")
var ErrCloudCheckoutPending = errors.New("checkout is awaiting payment confirmation")

func configureCloudCheckout(params *CheckoutParams, checkout *stripego.CheckoutSessionParams) error {
	model := params.PriceModel
	if params.Workspace == "" || params.IdempotencyKey == "" || params.ExpiresAt == 0 ||
		params.PromotionCode != "" || model.Interval != storepb.SubscriptionPayload_MONTH || model.GetPrice() <= 0 {
		return errors.New("invalid Cloud checkout parameters")
	}
	checkout.SetIdempotencyKey(params.IdempotencyKey)
	checkout.ExpiresAt = stripego.Int64(params.ExpiresAt)
	checkout.SubscriptionData.Metadata[CloudCheckoutKey] = params.IdempotencyKey
	checkout.SubscriptionData.Metadata[CloudOrderKey] = params.IdempotencyKey
	checkout.Metadata = checkout.SubscriptionData.Metadata
	// A checkout must not expire locally while a delayed payment can still settle.
	checkout.AllowedPaymentMethodTypes = []*string{stripego.String("card")}
	line := checkout.LineItems[0]
	line.PriceData.ProductData.Name = stripego.String("Bytebase Cloud additional seats")
	line.PriceData.ProductData.Description = stripego.String(fmt.Sprintf("%d seats and %d instances included", model.Plan.FreeSeatCount, model.Plan.InstanceCount))
	line.PriceData.UnitAmount = stripego.Int64(model.Plan.PricePerSeatPerMonth)
	line.Quantity = stripego.Int64(int64(model.Seats - model.Plan.FreeSeatCount))
	return nil
}

// GetCloudCheckout verifies session ownership. A nil session means the reservation
// was committed before the Stripe request returned.
func GetCloudCheckout(workspace string, p *storepb.SubscriptionPayload) (*CheckoutSessionInfo, error) {
	if p.GetPlan() != storepb.SubscriptionPayload_CLOUD || p.CloudCheckoutId == "" || p.StripeSubscriptionId != "" ||
		p.StripeCustomerId != "" || p.Status != storepb.SubscriptionPayload_STATUS_UNSPECIFIED {
		return nil, ErrCloudSubscriptionChanged
	}
	if p.StripeCheckoutSessionId == "" {
		if !p.ExpiresAt.IsValid() {
			return nil, ErrCloudSubscriptionChanged
		}
		return nil, nil
	}
	info, err := GetCheckoutSessionInfo(p.StripeCheckoutSessionId)
	if err != nil {
		return nil, err
	}
	if info.Workspace != workspace || info.CloudCheckoutID != p.CloudCheckoutId {
		return nil, ErrCloudSubscriptionChanged
	}
	return info, nil
}

// CloseUnpaidCloudCheckout must finish before deleting a workspace or replacing
// a reservation. A completed session can still be waiting for its webhook.
func CloseUnpaidCloudCheckout(workspace string, p *storepb.SubscriptionPayload) error {
	info, err := GetCloudCheckout(workspace, p)
	if err != nil {
		return err
	}
	if info == nil {
		if p.ExpiresAt.AsTime().After(time.Now()) {
			return ErrCloudSubscriptionChanged
		}
		return nil
	}
	switch info.Status {
	case "expired":
		return nil
	case "open":
		return ExpireCheckoutSession(p.StripeCheckoutSessionId)
	default:
		return ErrCloudCheckoutPending
	}
}

// MatchesCloudSubscription verifies both the original checkout and, once bound,
// the Stripe customer and subscription that own the workspace's paid terms.
func MatchesCloudSubscription(sub *stripego.Subscription, workspace string, current *storepb.SubscriptionPayload) bool {
	if current.GetPlan() != storepb.SubscriptionPayload_CLOUD || current.CloudCheckoutId == "" ||
		sub == nil || sub.ID == "" || sub.Customer == nil || sub.Customer.ID == "" ||
		sub.Metadata["source"] != WebhookSource || sub.Metadata["workspace"] != workspace ||
		sub.Metadata["plan"] != current.Plan.String() || sub.Metadata[CloudCheckoutKey] != current.CloudCheckoutId {
		return false
	}
	if current.Status == storepb.SubscriptionPayload_STATUS_UNSPECIFIED {
		return current.StripeSubscriptionId == "" && current.StripeCustomerId == "" &&
			sub.Metadata[CloudOrderKey] == current.CloudCheckoutId && current.GetCloudOrder().GetId() == current.CloudCheckoutId
	}
	return sub.ID == current.StripeSubscriptionId && sub.Customer.ID == current.StripeCustomerId
}

// MatchesCloudCancellation allows an uncertain edit to be canceled against
// unchanged terms. An applied increase must first reconcile its paid invoice.
func MatchesCloudCancellation(sub *stripego.Subscription, workspace string, current *storepb.SubscriptionPayload) bool {
	if !MatchesCloudSubscription(sub, workspace, current) || sub.PendingUpdate != nil || current.GetCloudOrder().GetId() == "" {
		return false
	}
	orderID := sub.Metadata[CloudOrderKey]
	if current.PendingSeat == 0 {
		return orderID == current.CloudOrder.Id
	}
	model, err := CloudPriceModel(sub)
	if err != nil || current.CloudSeatPrice != model.Plan.PricePerSeatPerMonth {
		return false
	}
	if orderID == current.CloudOrder.Id {
		return current.PendingSeat < current.Seat && model.Seats == current.PendingSeat
	}
	return orderID != "" && orderID == current.GetPreviousCloudOrder().GetId() &&
		current.CloudOrder.EffectiveTime == nil && model.Seats == current.Seat
}

// CloudPriceModel checks the requested totals against Stripe's actual billed
// quantity and price. Metadata alone is never proof of a seat purchase.
func CloudPriceModel(sub *stripego.Subscription) (*pricing.PriceModel, error) {
	seats, err := strconv.ParseInt(sub.Metadata["user_count"], 10, 32)
	if err != nil {
		return nil, ErrCloudSubscriptionChanged
	}
	model, err := pricing.NewPriceModel(storepb.SubscriptionPayload_CLOUD, storepb.SubscriptionPayload_MONTH, int32(seats))
	if err != nil || sub.Metadata["interval"] != model.Interval.String() ||
		sub.Metadata["instance_count"] != strconv.Itoa(int(model.Plan.InstanceCount)) ||
		sub.CollectionMethod != stripego.SubscriptionCollectionMethodChargeAutomatically ||
		sub.Items == nil || sub.Items.HasMore || len(sub.Items.Data) != 1 {
		return nil, ErrCloudSubscriptionChanged
	}
	item := sub.Items.Data[0]
	if item == nil || item.ID == "" || item.Quantity != int64(model.Seats-model.Plan.FreeSeatCount) ||
		item.Price == nil || item.Price.ID == "" || item.Price.UnitAmount != model.Plan.PricePerSeatPerMonth ||
		item.Price.Currency != stripego.CurrencyUSD || item.Price.Recurring == nil ||
		item.Price.Recurring.Interval != stripego.PriceRecurringIntervalMonth || item.Price.Recurring.IntervalCount != 1 {
		return nil, ErrCloudSubscriptionChanged
	}
	return model, nil
}

// PrepareCloudSeatUpdate returns a write to run after the order is reserved.
// A nil write means Stripe already applied this order; reconcile its invoice instead.
func PrepareCloudSeatUpdate(workspace string, current *storepb.SubscriptionPayload, model *pricing.PriceModel, sub *stripego.Subscription) (func() error, error) {
	orderID := current.GetCloudOrder().GetId()
	if current.GetStatus() != storepb.SubscriptionPayload_ACTIVE || current.Plan != storepb.SubscriptionPayload_CLOUD ||
		current.StripeSubscriptionId == "" || orderID == "" ||
		current.GetPreviousCloudOrder().GetId() == "" || current.GetPreviousCloudOrder().GetId() == orderID ||
		current.PendingSeat != model.Seats || model.Seats == current.Seat || current.CloudSeatPrice != model.Plan.PricePerSeatPerMonth ||
		model.Plan.Plan != current.Plan || model.Interval != storepb.SubscriptionPayload_MONTH || model.GetPrice() <= 0 {
		return nil, ErrCloudSubscriptionChanged
	}
	if !MatchesCloudSubscription(sub, workspace, current) || sub.Status != stripego.SubscriptionStatusActive ||
		sub.CancelAtPeriodEnd || sub.CancelAt != 0 || sub.PauseCollection != nil || sub.PendingUpdate != nil {
		return nil, ErrCloudSubscriptionChanged
	}
	before, err := CloudPriceModel(sub)
	if err != nil || sub.Items.Data[0].CurrentPeriodEnd != current.ExpiresAt.GetSeconds() ||
		sub.Items.Data[0].CurrentPeriodStart != current.StartedAt.GetSeconds() {
		return nil, ErrCloudSubscriptionChanged
	}
	if sub.Metadata[CloudOrderKey] == orderID && before.Seats == model.Seats {
		return nil, nil
	}
	if sub.LatestInvoice == nil || sub.LatestInvoice.ID == "" || sub.LatestInvoice.Status != stripego.InvoiceStatusPaid ||
		sub.Metadata[CloudOrderKey] != current.GetPreviousCloudOrder().GetId() || before.Seats != current.Seat ||
		!current.ExpiresAt.AsTime().After(time.Now()) {
		return nil, ErrCloudSubscriptionChanged
	}
	proration := "none"
	if model.Seats > current.Seat {
		proration = "always_invoice"
	}
	params := &stripego.SubscriptionParams{
		Items: []*stripego.SubscriptionItemsParams{{
			ID:       stripego.String(sub.Items.Data[0].ID),
			Quantity: stripego.Int64(int64(model.Seats - model.Plan.FreeSeatCount)),
		}},
		Metadata:          GetMetadata(workspace, model),
		PaymentBehavior:   stripego.String("error_if_incomplete"),
		ProrationBehavior: stripego.String(proration),
	}
	params.Metadata[CloudCheckoutKey] = current.CloudCheckoutId
	params.Metadata[CloudOrderKey] = orderID
	params.SetIdempotencyKey("cloud-seats:" + orderID)
	return func() error {
		_, err := stripesubscription.Update(sub.ID, params)
		return errors.Wrap(err, "failed to update Cloud seats")
	}, nil
}

// CancelCloudSubscription leaves the current paid term intact.
func CancelCloudSubscription(sub *stripego.Subscription, workspace, feedback, comment string) error {
	if sub.CancelAtPeriodEnd {
		return nil
	}
	updated, err := CancelSubscription(sub.ID, workspace, false, feedback, comment)
	if err != nil {
		return err
	}
	if updated.ID != sub.ID || !updated.CancelAtPeriodEnd {
		return ErrCloudSubscriptionChanged
	}
	return nil
}

// CancelCloudSubscriptionImmediately stops billing for a deleted workspace or
// a subscription with no paid term left, without crediting unpaid time.
func CancelCloudSubscriptionImmediately(sub *stripego.Subscription, workspace string) error {
	canceled, err := cancelImmediately(sub.ID, workspace, false, "", "")
	if err != nil {
		return err
	}
	if canceled.ID != sub.ID || canceled.Status != stripego.SubscriptionStatusCanceled {
		return ErrCloudSubscriptionChanged
	}
	return nil
}
