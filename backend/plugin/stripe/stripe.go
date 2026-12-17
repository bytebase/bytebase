// Package stripe provides Stripe integration for SaaS subscription management.
package stripe

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"

	"github.com/pkg/errors"
	stripego "github.com/stripe/stripe-go/v87"
	billingportalsession "github.com/stripe/stripe-go/v87/billingportal/session"
	"github.com/stripe/stripe-go/v87/charge"
	checkoutsession "github.com/stripe/stripe-go/v87/checkout/session"
	"github.com/stripe/stripe-go/v87/invoice"
	"github.com/stripe/stripe-go/v87/price"
	"github.com/stripe/stripe-go/v87/promotioncode"
	"github.com/stripe/stripe-go/v87/refund"
	stripesubscription "github.com/stripe/stripe-go/v87/subscription"

	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/enterprise/pricing"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
)

// WebhookSource is used to filter webhook events from our checkout sessions.
const WebhookSource = "bytebase"

func init() {
	// SDK diagnostics include request URLs and provider messages with checkout
	// session IDs. Disable them before the first backend caches its logger.
	stripego.DefaultLeveledLogger = &stripego.LeveledLogger{Level: stripego.LevelNull}
}

// Init sets the Stripe API key. Must be called before any other Stripe operations.
func Init(apiKey string) {
	stripego.Key = apiKey
}

// CheckoutParams contains the parameters for creating a Stripe Checkout Session.
type CheckoutParams struct {
	Workspace      string
	PriceModel     *pricing.PriceModel
	SuccessURL     string
	CancelURL      string
	PromotionCode  string // optional promotion code string
	IdempotencyKey string
	ExpiresAt      int64
}

// CheckoutResult contains the result of creating a checkout session.
type CheckoutResult struct {
	URL       string
	SessionID string
}

// CreateCheckoutSession creates a Stripe Checkout Session and returns the URL and session ID.
func CreateCheckoutSession(params *CheckoutParams) (*CheckoutResult, error) {
	priceInCents := params.PriceModel.GetPrice()
	metadata := GetMetadata(params.Workspace, params.PriceModel)

	checkoutParams := &stripego.CheckoutSessionParams{
		Metadata: map[string]string{"workspace": params.Workspace},
		AutomaticTax: &stripego.CheckoutSessionAutomaticTaxParams{
			Enabled: stripego.Bool(false),
		},
		Mode: stripego.String(string(stripego.CheckoutSessionModeSubscription)),
		LineItems: []*stripego.CheckoutSessionLineItemParams{
			{
				PriceData: &stripego.CheckoutSessionLineItemPriceDataParams{
					ProductData: &stripego.CheckoutSessionLineItemPriceDataProductDataParams{
						Name: stripego.String(fmt.Sprintf("%s License", params.PriceModel.GetPlanText())),
						Description: stripego.String(fmt.Sprintf(
							"%d Instances, %d Users",
							params.PriceModel.Plan.InstanceCount,
							params.PriceModel.Seats,
						)),
					},
					UnitAmount: stripego.Int64(priceInCents),
					Currency:   stripego.String(string(stripego.CurrencyUSD)),
					Recurring: &stripego.CheckoutSessionLineItemPriceDataRecurringParams{
						Interval:      stripego.String(params.PriceModel.GetStripeInterval()),
						IntervalCount: stripego.Int64(1),
					},
				},
				Quantity: stripego.Int64(1),
			},
		},
		SuccessURL: stripego.String(params.SuccessURL),
		CancelURL:  stripego.String(params.CancelURL),
		SubscriptionData: &stripego.CheckoutSessionSubscriptionDataParams{
			Metadata: metadata,
		},
		PaymentMethodCollection: stripego.String(stripego.CheckoutSessionPaymentMethodCollectionAlways),
	}

	if params.PriceModel.Plan.Plan == storepb.SubscriptionPayload_CLOUD {
		if err := configureCloudCheckout(params, checkoutParams); err != nil {
			return nil, err
		}
	} else if params.PromotionCode != "" {
		promo := GetPromotionByCode(params.PromotionCode, priceInCents)
		if promo != nil {
			checkoutParams.Discounts = []*stripego.CheckoutSessionDiscountParams{
				{PromotionCode: stripego.String(promo.ID)},
			}
		}
	} else {
		// Allow customers to manually enter promotion codes at checkout.
		// This is mutually exclusive with the Discounts param above.
		checkoutParams.AllowPromotionCodes = stripego.Bool(true)
	}

	s, err := checkoutsession.New(checkoutParams)
	if err != nil {
		return nil, errors.Wrap(err, "failed to create checkout session")
	}
	return &CheckoutResult{URL: s.URL, SessionID: s.ID}, nil
}

// CheckoutSessionInfo contains the status and workspace of a checkout session.
type CheckoutSessionInfo struct {
	Status          string
	Workspace       string
	CloudCheckoutID string
	URL             string
}

// Neither the transport error nor Stripe's message is safe to unwrap or log.
func checkoutSessionError(action string, err error) error {
	var apiErr *stripego.Error
	if errors.As(err, &apiErr) {
		return errors.Errorf("failed to %s checkout session (status %d, request %s)", action, apiErr.HTTPStatusCode, apiErr.RequestID)
	}
	return errors.Errorf("failed to %s checkout session", action)
}

// GetCheckoutSessionInfo returns the status and workspace of a Stripe Checkout Session.
func GetCheckoutSessionInfo(sessionID string) (*CheckoutSessionInfo, error) {
	params := &stripego.CheckoutSessionParams{}
	params.AddExpand("subscription")
	s, err := checkoutsession.Get(sessionID, params)
	if err != nil {
		return nil, checkoutSessionError("get", err)
	}
	if s.ID != sessionID {
		return nil, ErrCloudSubscriptionChanged
	}
	metadata := s.Metadata
	if s.Subscription != nil {
		metadata = s.Subscription.Metadata
	}
	return &CheckoutSessionInfo{
		Status:          string(s.Status),
		Workspace:       metadata["workspace"],
		CloudCheckoutID: metadata[CloudCheckoutKey],
		URL:             s.URL,
	}, nil
}

// ExpireCheckoutSession prevents completion of a superseded checkout.
func ExpireCheckoutSession(sessionID string) error {
	session, err := checkoutsession.Expire(sessionID, nil)
	if err != nil {
		return checkoutSessionError("expire", err)
	}
	if session.ID != sessionID || session.Status != stripego.CheckoutSessionStatusExpired {
		return ErrCloudSubscriptionChanged
	}
	return nil
}

// IsResourceMissingError reports whether err is a Stripe "resource_missing"
// error — e.g. attempting to cancel a subscription that no longer exists in
// Stripe (the previous cancel succeeded but its webhook was never delivered).
func IsResourceMissingError(err error) bool {
	var stripeErr *stripego.Error
	if errors.As(err, &stripeErr) {
		return stripeErr.Code == stripego.ErrorCodeResourceMissing
	}
	return false
}

// CancelSubscription cancels a Stripe subscription.
// If prorate is true, cancels immediately with proration and processes refund.
// If prorate is false, schedules cancellation at the end of the current billing period.
// feedback and comment are optional — when feedback is non-empty they are attached
// as Stripe cancellation_details and surface in Stripe's churn analytics.
func CancelSubscription(stripeSubID string, workspace string, prorate bool, feedback string, comment string) (*stripego.Subscription, error) {
	if !prorate {
		// Schedule cancellation at period end — subscription remains active until then.
		params := &stripego.SubscriptionParams{
			CancelAtPeriodEnd: stripego.Bool(true),
		}
		if feedback != "" {
			params.CancellationDetails = buildCancellationDetailsUpdate(feedback, comment)
		}
		sub, err := stripesubscription.Update(stripeSubID, params)
		if err != nil {
			return nil, errors.Wrapf(err, "failed to schedule cancellation for stripe subscription %s", stripeSubID)
		}
		return sub, nil
	}

	return cancelImmediately(stripeSubID, workspace, true, feedback, comment)
}

func cancelImmediately(stripeSubID, workspace string, prorate bool, feedback, comment string) (*stripego.Subscription, error) {
	cancelParams := &stripego.SubscriptionCancelParams{
		InvoiceNow: stripego.Bool(prorate),
		Prorate:    stripego.Bool(prorate),
		Expand:     []*string{stripego.String("customer")},
	}
	if feedback != "" {
		cancelParams.CancellationDetails = buildCancellationDetailsCancel(feedback, comment)
	}
	sub, err := stripesubscription.Cancel(stripeSubID, cancelParams)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to cancel stripe subscription %s", stripeSubID)
	}

	if !prorate {
		return sub, nil
	}
	if err := RefundFromSubscription(sub, workspace); err != nil {
		slog.Error("failed to refund after cancellation",
			log.BBError(err),
			slog.String("stripe_subscription_id", stripeSubID),
			slog.String("workspace", workspace),
		)
		// Don't fail the cancellation itself
	}

	return sub, nil
}

func buildCancellationDetailsUpdate(feedback, comment string) *stripego.SubscriptionCancellationDetailsParams {
	d := &stripego.SubscriptionCancellationDetailsParams{
		Feedback: stripego.String(feedback),
	}
	if comment != "" {
		d.Comment = stripego.String(comment)
	}
	return d
}

func buildCancellationDetailsCancel(feedback, comment string) *stripego.SubscriptionCancelCancellationDetailsParams {
	d := &stripego.SubscriptionCancelCancellationDetailsParams{
		Feedback: stripego.String(feedback),
	}
	if comment != "" {
		d.Comment = stripego.String(comment)
	}
	return d
}

// DirectSubscriptionParams contains the parameters for creating a Stripe subscription directly.
type DirectSubscriptionParams struct {
	CustomerID      string
	PaymentMethodID string // optional, from old subscription
	PriceModel      *pricing.PriceModel
	Metadata        map[string]string
}

// CreateSubscriptionDirect creates a new Stripe subscription using an existing customer's payment method.
func CreateSubscriptionDirect(params *DirectSubscriptionParams) (*stripego.Subscription, error) {
	priceInCents := params.PriceModel.GetPrice()

	newPrice, err := price.New(&stripego.PriceParams{
		ProductData: &stripego.PriceProductDataParams{
			Name: stripego.String(fmt.Sprintf("%s License", params.PriceModel.GetPlanText())),
		},
		UnitAmount: stripego.Int64(priceInCents),
		Currency:   stripego.String(string(stripego.CurrencyUSD)),
		Recurring: &stripego.PriceRecurringParams{
			Interval:      stripego.String(params.PriceModel.GetStripeInterval()),
			IntervalCount: stripego.Int64(1),
		},
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to create stripe price")
	}

	subParams := &stripego.SubscriptionParams{
		Customer: stripego.String(params.CustomerID),
		Items: []*stripego.SubscriptionItemsParams{
			{
				Price:    stripego.String(newPrice.ID),
				Quantity: stripego.Int64(1),
				Metadata: params.Metadata,
			},
		},
		Metadata:        params.Metadata,
		PaymentBehavior: stripego.String("allow_incomplete"),
		Expand:          []*string{stripego.String("customer")},
	}

	if params.PaymentMethodID != "" {
		subParams.DefaultPaymentMethod = stripego.String(params.PaymentMethodID)
	}

	sub, err := stripesubscription.New(subParams)
	if err != nil {
		return nil, errors.Wrap(err, "failed to create stripe subscription")
	}
	return sub, nil
}

// GetSubscription retrieves a Stripe subscription by ID with optional expand fields.
func GetSubscription(stripeSubID string, expand []string) (*stripego.Subscription, error) {
	params := &stripego.SubscriptionParams{}
	for _, e := range expand {
		params.AddExpand(e)
	}
	sub, err := stripesubscription.Get(stripeSubID, params)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to get stripe subscription %s", stripeSubID)
	}
	return sub, nil
}

// GetUpcomingInvoice previews the next invoice for a subscription — the amount
// the customer will be charged at the next renewal. The preview reflects expiring
// discounts, scheduled plan changes, and tax. The caller should skip this when the
// subscription is set to cancel at period end, as there is no upcoming invoice then.
func GetUpcomingInvoice(stripeSubID string, customerID string) (*stripego.Invoice, error) {
	params := &stripego.InvoiceCreatePreviewParams{
		Subscription: stripego.String(stripeSubID),
	}
	if customerID != "" {
		params.Customer = stripego.String(customerID)
	}
	inv, err := invoice.CreatePreview(params)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to preview upcoming invoice for subscription %s", stripeSubID)
	}
	return inv, nil
}

// GetMetadata builds the metadata map for a Stripe subscription.
func GetMetadata(workspace string, model *pricing.PriceModel) map[string]string {
	return map[string]string{
		"workspace":      workspace,
		"plan":           model.Plan.Plan.String(),
		"interval":       model.Interval.String(),
		"instance_count": strconv.Itoa(int(model.Plan.InstanceCount)),
		"user_count":     strconv.Itoa(int(model.Seats)),
		"source":         WebhookSource,
	}
}

// FindLastPaidInvoice finds the last paid invoice for a subscription.
func FindLastPaidInvoice(sub *stripego.Subscription) (*stripego.Invoice, error) {
	return findLastInvoiceByStatus(sub, stripego.InvoiceStatusPaid)
}

func findLastInvoiceByStatus(sub *stripego.Subscription, status stripego.InvoiceStatus) (*stripego.Invoice, error) {
	if sub.Customer == nil || sub.Customer.ID == "" {
		return nil, errors.Errorf("no customer in subscription %s", sub.ID)
	}

	invoices := invoice.List(&stripego.InvoiceListParams{
		Subscription: stripego.String(sub.ID),
		Customer:     stripego.String(sub.Customer.ID),
		Status:       stripego.String(string(status)),
		ListParams:   stripego.ListParams{Limit: stripego.Int64(1)},
	})
	if !invoices.Next() {
		if err := invoices.Err(); err != nil {
			return nil, errors.Wrapf(err, "error listing invoices for subscription %s", sub.ID)
		}
		return nil, errors.Errorf("no %s invoices found for subscription %s", status, sub.ID)
	}

	inv := invoices.Invoice()
	if inv == nil || inv.Lines == nil || len(inv.Lines.Data) == 0 || inv.Lines.Data[0] == nil {
		return nil, errors.Errorf("no line items in invoice for subscription %s", sub.ID)
	}
	if inv.Lines.Data[0].Period == nil {
		return nil, errors.Errorf("no period in invoice line item for subscription %s", sub.ID)
	}

	return inv, nil
}

// RefundFromSubscription refunds proration credit after subscription cancellation.
func RefundFromSubscription(sub *stripego.Subscription, workspace string) error {
	customerID := sub.Customer.ID
	if customerID == "" {
		return errors.Errorf("no customer ID in subscription %s", sub.ID)
	}

	draftInvoice, err := findLastInvoiceByStatus(sub, stripego.InvoiceStatusDraft)
	if err != nil {
		return err
	}

	var refundAmount int64
	for _, line := range draftInvoice.Lines.Data {
		if line.Amount < 0 {
			refundAmount += -line.Amount
		}
	}

	if refundAmount < 100 { // Skip refunds under $1
		return nil
	}

	slog.Info("processing proration refund",
		slog.String("stripe_subscription_id", sub.ID),
		slog.String("workspace", workspace),
		slog.Int64("refund_amount_cents", refundAmount),
	)

	return refundCustomerBalance(customerID, refundAmount, workspace, sub.ID)
}

// refundCustomerBalance refunds a credit balance across multiple charges.
func refundCustomerBalance(customerID string, totalRefundAmount int64, workspace string, stripeSubID string) error {
	charges := charge.List(&stripego.ChargeListParams{
		Customer:   stripego.String(customerID),
		ListParams: stripego.ListParams{Limit: stripego.Int64(20)},
	})

	remaining := totalRefundAmount
	refundCount := 0

	for charges.Next() && remaining > 0 {
		ch := charges.Charge()
		if !ch.Paid || ch.Refunded {
			continue
		}
		available := ch.Amount - ch.AmountRefunded
		if available <= 0 {
			continue
		}

		amount := min(remaining, available)
		result, err := refund.New(&stripego.RefundParams{
			Charge: stripego.String(ch.ID),
			Amount: stripego.Int64(amount),
			Reason: stripego.String(string(stripego.RefundReasonRequestedByCustomer)),
			Metadata: map[string]string{
				"workspace":             workspace,
				"stripe_subscription":   stripeSubID,
				"refund_reason":         "subscription_cancellation_proration",
				"total_balance_refund":  fmt.Sprintf("%d", totalRefundAmount),
				"partial_refund_amount": fmt.Sprintf("%d", amount),
			},
		})
		if err != nil {
			slog.Error("failed to create partial refund",
				slog.String("charge_id", ch.ID),
				slog.Int64("refund_amount", amount),
				log.BBError(err),
			)
			continue
		}

		slog.Info("created partial refund",
			slog.String("refund_id", result.ID),
			slog.String("charge_id", ch.ID),
			slog.Int64("amount_cents", amount),
		)
		remaining -= amount
		refundCount++
	}

	if err := charges.Err(); err != nil {
		return errors.Wrap(err, "error listing charges for refund")
	}

	if remaining > 0 {
		return errors.Errorf("incomplete refund for workspace %s: %d of %d cents remain unrefunded after %d charges",
			workspace, remaining, totalRefundAmount, refundCount)
	}

	slog.Info("refund complete",
		slog.String("workspace", workspace),
		slog.Int64("total_refunded_cents", totalRefundAmount),
		slog.Int("refund_count", refundCount),
	)
	return nil
}

// CreateBillingPortalSession creates a Stripe Billing Portal session for invoice management.
// If STRIPE_BILLING_PORTAL_ID is set, uses that configuration to restrict
// portal features (e.g. disable subscription switching so changes go through our UI).
func CreateBillingPortalSession(customerID string, returnURL string) (string, error) {
	params := &stripego.BillingPortalSessionParams{
		Customer:  stripego.String(customerID),
		ReturnURL: stripego.String(returnURL),
	}
	if configID := os.Getenv("STRIPE_BILLING_PORTAL_ID"); configID != "" {
		params.Configuration = stripego.String(configID)
	}
	s, err := billingportalsession.New(params)
	if err != nil {
		return "", errors.Wrap(err, "failed to create billing portal session")
	}
	return s.URL, nil
}

// GetPromotionDiscount looks up an active promotion code and returns its discount info
// for display in the frontend. Returns nil if the code is invalid or inactive.
func GetPromotionDiscount(code string) *v1pb.PurchaseDiscount {
	iter := promotioncode.List(&stripego.PromotionCodeListParams{
		Code:   stripego.String(code),
		Active: stripego.Bool(true),
	})
	for iter.Next() {
		promo := iter.PromotionCode()
		if promo.Promotion == nil || promo.Promotion.Coupon == nil {
			continue
		}
		c := promo.Promotion.Coupon
		if c.PercentOff > 0 {
			return &v1pb.PurchaseDiscount{
				Type:  v1pb.PurchaseDiscount_PERCENTAGE_OFF,
				Value: int32(c.PercentOff),
			}
		}
		if c.DurationInMonths > 0 && c.AmountOff > 0 {
			return &v1pb.PurchaseDiscount{
				Type:  v1pb.PurchaseDiscount_FIXED_MONTH_OFF,
				Value: int32(c.DurationInMonths),
			}
		}
	}
	if err := iter.Err(); err != nil {
		slog.Error("failed to look up promotion discount", log.BBError(err), slog.String("code", code))
	}
	return nil
}

// GetPromotionByCode looks up an active promotion code eligible for first-time customers.
func GetPromotionByCode(code string, priceInCents int64) *stripego.PromotionCode {
	iter := promotioncode.List(&stripego.PromotionCodeListParams{
		Code:   stripego.String(code),
		Active: stripego.Bool(true),
	})
	for iter.Next() {
		promo := iter.PromotionCode()
		if v := promo.Restrictions; v != nil {
			if v.MinimumAmount <= priceInCents && v.FirstTimeTransaction {
				return promo
			}
		}
	}
	if err := iter.Err(); err != nil {
		slog.Error("failed to get promotion", log.BBError(err), slog.String("code", code))
	}
	return nil
}
