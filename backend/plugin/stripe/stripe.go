// Package stripe provides Stripe integration for SaaS subscription management.
package stripe

import (
	"fmt"
	"os"
	"strconv"

	"github.com/pkg/errors"
	stripego "github.com/stripe/stripe-go/v87"
	billingportalsession "github.com/stripe/stripe-go/v87/billingportal/session"
	checkoutsession "github.com/stripe/stripe-go/v87/checkout/session"
	"github.com/stripe/stripe-go/v87/invoice"
	stripesubscription "github.com/stripe/stripe-go/v87/subscription"

	"github.com/bytebase/bytebase/backend/enterprise/pricing"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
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
	model := params.PriceModel
	if params.Workspace == "" || params.IdempotencyKey == "" || params.ExpiresAt == 0 ||
		model == nil || model.Plan == nil || model.Plan.Plan != storepb.SubscriptionPayload_CLOUD ||
		model.Interval != storepb.SubscriptionPayload_MONTH || model.GetPrice() <= 0 {
		return nil, errors.New("invalid Cloud checkout parameters")
	}
	metadata := GetMetadata(params.Workspace, model)
	metadata[CloudCheckoutKey] = params.IdempotencyKey
	metadata[CloudOrderKey] = params.IdempotencyKey
	checkoutParams := &stripego.CheckoutSessionParams{
		Metadata:     metadata,
		AutomaticTax: &stripego.CheckoutSessionAutomaticTaxParams{Enabled: stripego.Bool(false)},
		Mode:         stripego.String(string(stripego.CheckoutSessionModeSubscription)),
		LineItems: []*stripego.CheckoutSessionLineItemParams{{
			PriceData: &stripego.CheckoutSessionLineItemPriceDataParams{
				ProductData: &stripego.CheckoutSessionLineItemPriceDataProductDataParams{
					Name:        stripego.String("Bytebase Cloud additional seats"),
					Description: stripego.String(fmt.Sprintf("%d seats and %d instances included", model.Plan.FreeSeatCount, model.Plan.InstanceCount)),
				},
				UnitAmount: stripego.Int64(model.Plan.PricePerSeatPerMonth),
				Currency:   stripego.String(string(stripego.CurrencyUSD)),
				Recurring: &stripego.CheckoutSessionLineItemPriceDataRecurringParams{
					Interval: stripego.String("month"), IntervalCount: stripego.Int64(1),
				},
			},
			Quantity: stripego.Int64(int64(model.Seats - model.Plan.FreeSeatCount)),
		}},
		SuccessURL:              stripego.String(params.SuccessURL),
		CancelURL:               stripego.String(params.CancelURL),
		ExpiresAt:               stripego.Int64(params.ExpiresAt),
		SubscriptionData:        &stripego.CheckoutSessionSubscriptionDataParams{Metadata: metadata},
		PaymentMethodCollection: stripego.String(string(stripego.CheckoutSessionPaymentMethodCollectionAlways)),
		// A checkout must not expire locally while a delayed payment can still settle.
		AllowedPaymentMethodTypes: []*string{stripego.String("card")},
	}
	checkoutParams.SetIdempotencyKey(params.IdempotencyKey)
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
	if sub.Customer == nil || sub.Customer.ID == "" {
		return nil, errors.Errorf("no customer in subscription %s", sub.ID)
	}

	invoices := invoice.List(&stripego.InvoiceListParams{
		Subscription: stripego.String(sub.ID),
		Customer:     stripego.String(sub.Customer.ID),
		Status:       stripego.String(string(stripego.InvoiceStatusPaid)),
		ListParams:   stripego.ListParams{Limit: stripego.Int64(1)},
	})
	if !invoices.Next() {
		if err := invoices.Err(); err != nil {
			return nil, errors.Wrapf(err, "error listing invoices for subscription %s", sub.ID)
		}
		return nil, errors.Errorf("no paid invoices found for subscription %s", sub.ID)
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
