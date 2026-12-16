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

var ErrCloudSubscriptionChanged = errors.New("subscription changed; refresh Cloud billing before trying again")

func configureCloudCheckout(params *CheckoutParams, checkout *stripego.CheckoutSessionParams) error {
	model := params.PriceModel
	if params.Workspace == "" || params.IdempotencyKey == "" || params.ExpiresAt == 0 ||
		params.PromotionCode != "" || model.Interval != storepb.SubscriptionPayload_MONTH || model.GetPrice() <= 0 {
		return errors.New("invalid Cloud checkout parameters")
	}
	checkout.SetIdempotencyKey(params.IdempotencyKey)
	checkout.ExpiresAt = stripego.Int64(params.ExpiresAt)
	checkout.SubscriptionData.Metadata[CloudCheckoutKey] = params.IdempotencyKey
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
		return current.StripeSubscriptionId == "" && current.StripeCustomerId == ""
	}
	return sub.ID == current.StripeSubscriptionId && sub.Customer.ID == current.StripeCustomerId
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

// UpdateCloudSeats edits the existing subscription item. Stripe rejects the
// entire change on payment failure; only a verified paid invoice grants seats.
func UpdateCloudSeats(workspace string, current *storepb.SubscriptionPayload, model *pricing.PriceModel, etag string) error {
	if etag == "" || current.GetStatus() != storepb.SubscriptionPayload_ACTIVE || current.Plan != storepb.SubscriptionPayload_CLOUD ||
		current.StripeSubscriptionId == "" || !current.ExpiresAt.AsTime().After(time.Now()) ||
		model.Plan.Plan != current.Plan || model.Interval != storepb.SubscriptionPayload_MONTH || model.GetPrice() <= 0 {
		return ErrCloudSubscriptionChanged
	}
	sub, err := GetSubscription(current.StripeSubscriptionId, []string{"latest_invoice"})
	if err != nil {
		return err
	}
	if !MatchesCloudSubscription(sub, workspace, current) || sub.Status != stripego.SubscriptionStatusActive ||
		sub.CancelAtPeriodEnd || sub.CancelAt != 0 || sub.PauseCollection != nil || sub.PendingUpdate != nil ||
		sub.LatestInvoice == nil || sub.LatestInvoice.ID == "" || sub.LatestInvoice.Status != stripego.InvoiceStatusPaid {
		return ErrCloudSubscriptionChanged
	}
	before, err := CloudPriceModel(sub)
	if err != nil || before.Seats != current.Seat || sub.Items.Data[0].CurrentPeriodEnd != current.ExpiresAt.Seconds ||
		sub.Items.Data[0].CurrentPeriodStart != current.StartedAt.GetSeconds() {
		return ErrCloudSubscriptionChanged
	}
	if before.Seats == model.Seats {
		return nil
	}
	params := &stripego.SubscriptionParams{
		Items: []*stripego.SubscriptionItemsParams{{
			ID:       stripego.String(sub.Items.Data[0].ID),
			Quantity: stripego.Int64(int64(model.Seats - model.Plan.FreeSeatCount)),
		}},
		Metadata:          GetMetadata(workspace, model),
		PaymentBehavior:   stripego.String("error_if_incomplete"),
		ProrationBehavior: stripego.String("always_invoice"),
	}
	params.Metadata[CloudCheckoutKey] = current.CloudCheckoutId
	// Competing edits from one billing revision must share a key, even for different quantities.
	params.SetIdempotencyKey(fmt.Sprintf("cloud-seats:%s:%s:%s", sub.ID, sub.LatestInvoice.ID, etag))
	_, err = stripesubscription.Update(sub.ID, params)
	return errors.Wrap(err, "failed to update Cloud seats")
}

// CancelCloudSubscription ends service immediately. Prorating an unpaid
// renewal would create a refund for time the customer never purchased.
func CancelCloudSubscription(sub *stripego.Subscription, workspace, feedback, comment string) error {
	if sub.LatestInvoice == nil || sub.LatestInvoice.Status == "" {
		return ErrCloudSubscriptionChanged
	}
	_, err := cancelImmediately(sub.ID, workspace, sub.LatestInvoice.Status == stripego.InvoiceStatusPaid, feedback, comment)
	return err
}
