package v1

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"connectrpc.com/connect"
	"github.com/pkg/errors"
	stripego "github.com/stripe/stripe-go/v87"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/component/config"
	"github.com/bytebase/bytebase/backend/enterprise"
	"github.com/bytebase/bytebase/backend/enterprise/pricing"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	"github.com/bytebase/bytebase/backend/generated-go/v1/v1connect"
	stripeplugin "github.com/bytebase/bytebase/backend/plugin/stripe"
	"github.com/bytebase/bytebase/backend/store"
)

// SubscriptionService implements the subscription service.
type SubscriptionService struct {
	v1connect.UnimplementedSubscriptionServiceHandler
	profile        *config.Profile
	store          *store.Store
	licenseService *enterprise.LicenseService
}

// NewSubscriptionService creates a new SubscriptionService.
func NewSubscriptionService(
	profile *config.Profile,
	stores *store.Store,
	licenseService *enterprise.LicenseService,
) *SubscriptionService {
	return &SubscriptionService{
		profile:        profile,
		store:          stores,
		licenseService: licenseService,
	}
}

// Only a verified feature denial should prompt an upgrade or a permissions redirect.
func featureAccessError(err error) error {
	if errors.Is(err, enterprise.ErrPolicyUnavailable) {
		return connect.NewError(connect.CodeUnavailable, enterprise.ErrPolicyUnavailable)
	}
	return connect.NewError(connect.CodePermissionDenied, err)
}

// GetSubscription gets the subscription.
func (s *SubscriptionService) GetSubscription(ctx context.Context, _ *connect.Request[v1pb.GetSubscriptionRequest]) (*connect.Response[v1pb.Subscription], error) {
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	effective, err := s.licenseService.LoadEffectiveSubscription(ctx, workspaceID)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, enterprise.ErrPolicyUnavailable)
	}
	subscription := s.licenseService.SubscriptionWithEntitlements(effective)
	// Attach etag from subscription table for optimistic concurrency.
	if s.profile.SaaS && subscription.Plan != v1pb.PlanType_FREE && subscription.Plan != v1pb.PlanType_CLOUD {
		if existing, err := s.store.GetSubscriptionByWorkspace(ctx, workspaceID); err == nil && existing != nil {
			subscription.Etag = existing.Etag
		}
	}
	return connect.NewResponse(subscription), nil
}

// ExportVCSProviderUsers exports active VCS provider users as CSV.
func (s *SubscriptionService) ExportVCSProviderUsers(ctx context.Context, _ *connect.Request[v1pb.ExportVCSProviderUsersRequest]) (*connect.Response[v1pb.ExportVCSProviderUsersResponse], error) {
	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	users, err := s.store.ListActiveVCSProviderUsers(ctx, workspaceID, vcsProviderUserActiveWindow)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to list active VCS provider users"))
	}

	var buf bytes.Buffer
	writer := csv.NewWriter(&buf)
	if err := writer.Write([]string{"vcs_type", "user_id", "user_name", "display_name", "last_seen_at"}); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	for _, user := range users {
		if err := writer.Write([]string{
			user.VCSType.String(),
			escapeCSVFormula(user.UserID),
			escapeCSVFormula(user.Payload.GetUserName()),
			escapeCSVFormula(user.Payload.GetDisplayName()),
			user.LastSeenAt.UTC().Format(time.RFC3339),
		}); err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	return connect.NewResponse(&v1pb.ExportVCSProviderUsersResponse{
		Content: buf.Bytes(),
	}), nil
}

func escapeCSVFormula(value string) string {
	if value == "" {
		return value
	}
	switch value[0] {
	case '=', '+', '-', '@', '\t', '\r', '\n':
		return "'" + value
	default:
		return value
	}
}

// UploadLicense uploads an enterprise license (self-hosted only).
func (s *SubscriptionService) UploadLicense(ctx context.Context, req *connect.Request[v1pb.UploadLicenseRequest]) (*connect.Response[v1pb.Subscription], error) {
	if s.profile.SaaS {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("use purchase APIs in SaaS mode"))
	}

	if err := s.licenseService.StoreLicense(ctx, common.GetWorkspaceIDFromContext(ctx), req.Msg.License); err != nil {
		if common.ErrorCode(err) == common.Invalid {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to store license"))
	}

	return s.GetSubscription(ctx, connect.NewRequest(&v1pb.GetSubscriptionRequest{}))
}

func (s *SubscriptionService) cloudBilling(ctx context.Context) (bool, error) {
	if !s.profile.SaaS {
		return false, connect.NewError(connect.CodeUnimplemented, errors.New("subscription billing is only available in SaaS mode"))
	}
	cloud, err := s.licenseService.IsCloudWorkspace(ctx, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return false, connect.NewError(connect.CodeUnavailable, enterprise.ErrPolicyUnavailable)
	}
	return cloud, nil
}

// A client-supplied plan cannot select a different billing model.
func (s *SubscriptionService) loadBilling(ctx context.Context, plan v1pb.PlanType) (bool, *store.SubscriptionMessage, error) {
	cloud, err := s.cloudBilling(ctx)
	if err != nil {
		return false, nil, err
	}
	if plan != v1pb.PlanType_PLAN_TYPE_UNSPECIFIED && cloud != (plan == v1pb.PlanType_CLOUD) {
		return false, nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("plan is not offered for this workspace"))
	}
	existing, err := s.store.GetSubscriptionByWorkspace(ctx, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return false, nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to get subscription"))
	}
	if existing != nil && !existing.MatchesBilling(cloud) {
		return false, nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("subscription does not match workspace billing"))
	}
	return cloud, existing, nil
}

// StartTrial remains available to older clients. Existing trials run until expiry.
func (s *SubscriptionService) StartTrial(context.Context, *connect.Request[v1pb.StartTrialRequest]) (*connect.Response[v1pb.Subscription], error) {
	if !s.profile.SaaS {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("subscription billing is only available in SaaS mode"))
	}
	return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("Cloud no longer offers new trials"))
}

// CreatePurchase creates a Stripe Checkout session (SaaS only).
// Only a confirmed Stripe payment grants capacity.
func (s *SubscriptionService) CreatePurchase(ctx context.Context, req *connect.Request[v1pb.CreatePurchaseRequest]) (*connect.Response[v1pb.PurchaseResponse], error) {
	cloud, existing, err := s.loadBilling(ctx, req.Msg.Plan)
	if err != nil {
		return nil, err
	}

	workspaceID := common.GetWorkspaceIDFromContext(ctx)

	// Block if workspace already has an active or paused subscription.
	if existing != nil && existing.Payload != nil {
		switch existing.Payload.Status {
		case storepb.SubscriptionPayload_ACTIVE:
			return nil, connect.NewError(connect.CodeAlreadyExists, errors.New("workspace already has an active subscription"))
		case storepb.SubscriptionPayload_PAUSED:
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("subscription is paused due to a payment issue, please resolve it via the billing portal in Payment Info"))
		}
	}

	if cloud {
		return s.createCloudCheckout(ctx, workspaceID, existing, req.Msg)
	}
	return s.createCheckout(ctx, workspaceID, existing, req.Msg.Plan, req.Msg.Interval, req.Msg.Seats)
}

// UpdatePurchase updates an existing subscription (SaaS only).
func (s *SubscriptionService) UpdatePurchase(ctx context.Context, req *connect.Request[v1pb.UpdatePurchaseRequest]) (*connect.Response[v1pb.PurchaseResponse], error) {
	cloud, existing, err := s.loadBilling(ctx, req.Msg.Plan)
	if err != nil {
		return nil, err
	}

	workspaceID := common.GetWorkspaceIDFromContext(ctx)
	if cloud {
		return s.updateCloudSeats(ctx, existing, req.Msg)
	}

	if existing == nil || existing.Payload == nil || existing.Payload.Status == storepb.SubscriptionPayload_CANCELED ||
		(existing.Payload.Status == storepb.SubscriptionPayload_STATUS_UNSPECIFIED && existing.HasTierCheckout()) {
		return s.createCheckout(ctx, workspaceID, existing, req.Msg.Plan, req.Msg.Interval, req.Msg.Seats)
	}

	// ACTIVE or PAUSED — cancel old Stripe subscription and create new one.
	if req.Msg.Etag != existing.Etag {
		return nil, connect.NewError(connect.CodeAborted, errors.New("subscription is out of date, please refresh and try again"))
	}

	plan, interval, seats := convertV1PlanToStore(req.Msg.Plan), convertV1IntervalToStore(req.Msg.Interval), req.Msg.Seats
	priceModel, err := pricing.NewPriceModel(plan, interval, seats)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	// Cancel old Stripe subscription and create new one.
	// No need to clear metadata — the cancel webhook will set status=CANCELED,
	// and the invoice.paid webhook from the new subscription will upsert back to ACTIVE.
	oldPayload := existing.Payload
	if oldPayload.StripeSubscriptionId == "" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("no Stripe subscription to update"))
	}

	// Fetch old subscription to get customer ID and payment method before cancellation.
	oldStripeSub, err := stripeplugin.GetSubscription(oldPayload.StripeSubscriptionId, []string{"default_payment_method", "customer"})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to get stripe subscription, please try again"))
	}

	customerID := oldStripeSub.Customer.ID
	if customerID == "" {
		return nil, connect.NewError(connect.CodeInternal, errors.New("missing customer ID from stripe subscription"))
	}

	var paymentMethodID string
	if oldStripeSub.DefaultPaymentMethod != nil {
		paymentMethodID = oldStripeSub.DefaultPaymentMethod.ID
	}

	// Cancel old subscription. The webhook may briefly set status=CANCELED,
	// but the invoice.paid from the new subscription will upsert back to ACTIVE.
	// No cancellation feedback — this is an internal plan-switch, not a user-initiated cancel.
	if _, err := stripeplugin.CancelSubscription(oldPayload.StripeSubscriptionId, workspaceID, true, "", ""); err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to cancel old subscription"))
	}

	newSub, err := stripeplugin.CreateSubscriptionDirect(&stripeplugin.DirectSubscriptionParams{
		CustomerID:      customerID,
		PaymentMethodID: paymentMethodID,
		PriceModel:      priceModel,
		Metadata:        stripeplugin.GetMetadata(workspaceID, priceModel),
	})
	if err != nil {
		slog.Error("failed to create new stripe subscription directly, falling back to checkout",
			log.BBError(err),
			slog.String("workspace", workspaceID),
		)
		// The cancellation webhook may already have advanced this billing revision.
		current, err := s.store.GetSubscriptionByWorkspace(ctx, workspaceID)
		if err != nil {
			return nil, cloudBillingError(err)
		}
		if current == nil || current.Payload.StripeSubscriptionId != oldPayload.StripeSubscriptionId {
			return nil, cloudSubscriptionChanged()
		}
		return s.createCheckout(ctx, workspaceID, current, req.Msg.Plan, req.Msg.Interval, req.Msg.Seats)
	}

	slog.Info("created new stripe subscription for plan change",
		slog.String("workspace", workspaceID),
		slog.String("old_stripe_sub", oldPayload.StripeSubscriptionId),
		slog.String("new_stripe_sub", newSub.ID),
	)

	return connect.NewResponse(&v1pb.PurchaseResponse{}), nil
}

// A completed checkout may still be waiting for its payment webhook.
func closeTierCheckout(current *store.SubscriptionMessage) error {
	if !current.HasTierCheckout() {
		return nil
	}
	id := current.Payload.StripeCheckoutSessionId
	info, err := stripeplugin.GetCheckoutSessionInfo(id)
	if err != nil {
		return cloudBillingError(err)
	}
	if info.Workspace != current.Workspace || info.CloudCheckoutID != "" {
		return cloudSubscriptionChanged()
	}
	switch info.Status {
	case "expired":
		return nil
	case "open":
		if err := stripeplugin.ExpireCheckoutSession(id); err != nil {
			return cloudBillingError(err)
		}
		return nil
	default:
		return cloudBillingError(stripeplugin.ErrCloudCheckoutPending)
	}
}

func (s *SubscriptionService) createCheckout(ctx context.Context, workspaceID string, existing *store.SubscriptionMessage, v1Plan v1pb.PlanType, v1Interval v1pb.BillingInterval, seats int32) (*connect.Response[v1pb.PurchaseResponse], error) {
	plan, interval := convertV1PlanToStore(v1Plan), convertV1IntervalToStore(v1Interval)
	priceModel, err := pricing.NewPriceModel(plan, interval, seats)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	if err := closeTierCheckout(existing); err != nil {
		return nil, err
	}
	redirectURL := fmt.Sprintf("%s/setting/subscription", s.profile.ExternalURL)
	result, err := stripeplugin.CreateCheckoutSession(&stripeplugin.CheckoutParams{
		Workspace:     workspaceID,
		PriceModel:    priceModel,
		SuccessURL:    redirectURL + "?session_id={CHECKOUT_SESSION_ID}",
		CancelURL:     redirectURL,
		PromotionCode: pricing.GetPromotionCode(plan, interval),
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to create checkout session"))
	}
	if result.SessionID == "" || result.URL == "" {
		return nil, cloudSubscriptionChanged()
	}
	saved, err := s.store.SetTierCheckout(ctx, workspaceID, existing, plan, result.SessionID)
	if err != nil || !saved {
		if expireErr := stripeplugin.ExpireCheckoutSession(result.SessionID); expireErr != nil {
			return nil, cloudBillingError(expireErr)
		}
		if err != nil {
			return nil, cloudBillingError(err)
		}
		return nil, cloudSubscriptionChanged()
	}
	return connect.NewResponse(&v1pb.PurchaseResponse{
		PaymentUrl: result.URL,
		SessionId:  result.SessionID,
	}), nil
}

// CancelPurchase cancels an active subscription (SaaS only).
func (s *SubscriptionService) CancelPurchase(ctx context.Context, req *connect.Request[v1pb.CancelPurchaseRequest]) (*connect.Response[v1pb.PurchaseResponse], error) {
	cloud, existing, err := s.loadBilling(ctx, v1pb.PlanType_PLAN_TYPE_UNSPECIFIED)
	if err != nil {
		return nil, err
	}
	if cloud && !managedCloudPurchase(existing) {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("no Cloud subscription to cancel"))
	}
	if (cloud && req.Msg.Etag == "") || (req.Msg.Etag != "" && (existing == nil || req.Msg.Etag != existing.Etag)) {
		return nil, cloudSubscriptionChanged()
	}

	feedback := req.Msg.Feedback
	if feedback == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("feedback is required"))
	}
	// Silently truncate to Stripe's 500-char limit; the frontend already enforces this.
	// Slice by runes (not bytes) so multibyte characters (CJK etc.) aren't split mid-codepoint.
	comment := req.Msg.Comment
	if runes := []rune(comment); len(runes) > 500 {
		comment = string(runes[:500])
	}

	workspaceID := common.GetWorkspaceIDFromContext(ctx)

	if existing == nil || existing.Payload == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no subscription found"))
	}

	payload := existing.Payload
	if payload.StripeSubscriptionId == "" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("no Stripe subscription to cancel"))
	}

	if cloud {
		return s.cancelCloudPurchase(ctx, existing, feedback, comment)
	}
	// Monthly: immediate cancel with proration + refund.
	// Annual: cancel at period end.
	prorate := payload.Interval == storepb.SubscriptionPayload_MONTH
	if _, err := stripeplugin.CancelSubscription(payload.StripeSubscriptionId, workspaceID, prorate, feedback, comment); err != nil {
		if !stripeplugin.IsResourceMissingError(err) {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to cancel subscription"))
		}
		// Stripe no longer has this subscription — a prior cancel succeeded but its
		// webhook was never delivered, leaving our local status stale. Reconcile to
		// the same end state the customer.subscription.deleted webhook would produce.
		slog.Warn("stripe subscription already canceled, reconciling local state",
			slog.String("workspace", workspaceID),
			slog.String("stripe_subscription_id", payload.StripeSubscriptionId),
		)
		payload.Status = storepb.SubscriptionPayload_CANCELED
		saved, err := s.licenseService.ApplyTierSubscription(ctx, workspaceID, existing, payload)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to reconcile subscription status"))
		}
		if !saved {
			return nil, cloudSubscriptionChanged()
		}
		return connect.NewResponse(&v1pb.PurchaseResponse{}), nil
	}

	// Stripe webhook (customer.subscription.deleted) will update the subscription status and clear the license

	return connect.NewResponse(&v1pb.PurchaseResponse{}), nil
}

// GetPaymentInfo returns payment details (SaaS only).
func (s *SubscriptionService) GetPaymentInfo(ctx context.Context, _ *connect.Request[v1pb.GetPaymentInfoRequest]) (*connect.Response[v1pb.PaymentInfo], error) {
	cloud, existing, err := s.loadBilling(ctx, v1pb.PlanType_PLAN_TYPE_UNSPECIFIED)
	if err != nil {
		return nil, err
	}
	info := &v1pb.PaymentInfo{}
	now := time.Now()
	if cloud {
		if existing == nil || existing.Payload.GetPlan() != storepb.SubscriptionPayload_CLOUD {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("no Cloud subscription to manage"))
		}
		info, err = cloudPaymentInfo(existing, now)
		if err != nil {
			return nil, err
		}
		if !managedCloudPurchase(existing) {
			return connect.NewResponse(info), nil
		}
	}
	if existing == nil || existing.Payload == nil || existing.Payload.StripeSubscriptionId == "" {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no subscription found"))
	}

	payload := existing.Payload
	sub, err := stripeplugin.GetSubscription(payload.StripeSubscriptionId, nil)
	if err != nil {
		if cloud {
			return nil, cloudBillingError(err)
		}
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to get stripe subscription"))
	}
	if cloud {
		if !stripeplugin.MatchesCloudSubscription(sub, existing.Workspace, payload) {
			return nil, cloudSubscriptionChanged()
		}
		// A failed renewal during grace may be the last callback Stripe sends.
		if (sub.Status == stripego.SubscriptionStatusPastDue || sub.Status == stripego.SubscriptionStatusUnpaid) &&
			!now.Before(payload.ExpiresAt.AsTime().Add(pricing.CloudRenewalGrace)) {
			info.Status = v1pb.PaymentInfo_PAUSED
		}
	}

	info.Currency = string(sub.Currency)
	info.CancelAtPeriodEnd = info.CancelAtPeriodEnd || sub.CancelAtPeriodEnd
	if cloud && info.Status == v1pb.PaymentInfo_ACTIVE && !info.CancelAtPeriodEnd {
		info.RenewalPending = !now.Before(payload.ExpiresAt.AsTime())
	}
	inv, err := stripeplugin.FindLastPaidInvoice(sub)
	if err != nil {
		if !cloud {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to get invoice"))
		}
		// A paused subscription still needs access to the payment portal.
		slog.Warn("Cloud invoice unavailable", log.BBError(err))
	} else if cloud {
		// The latest invoice can cover just an increase, not the entire term.
		if inv.BillingReason != stripego.InvoiceBillingReasonSubscriptionUpdate {
			info.TotalPrice = strconv.FormatInt(inv.Total, 10)
		}
	} else {
		period := inv.Lines.Data[0].Period
		info.TotalPrice = strconv.FormatInt(inv.Total, 10)
		info.PeriodStart = time.Unix(period.Start, 0).Format("2006-01-02")
		info.PeriodEnd = time.Unix(period.End, 0).Format("2006-01-02")
	}

	// Preview the next renewal charge. Skip when the subscription won't renew —
	// Stripe has no upcoming invoice in that state. Degrade gracefully on failure
	// so the current-period info is still returned.
	if !info.CancelAtPeriodEnd {
		if preview, err := stripeplugin.GetUpcomingInvoice(payload.StripeSubscriptionId, payload.StripeCustomerId); err != nil {
			slog.Error("failed to preview upcoming invoice",
				log.BBError(err),
				slog.String("stripe_subscription_id", payload.StripeSubscriptionId),
			)
		} else {
			info.NextPeriodPrice = strconv.FormatInt(preview.Total, 10)
		}
	}

	if payload.StripeCustomerId != "" {
		returnURL := fmt.Sprintf("%s/setting/subscription", s.profile.ExternalURL)
		portalURL, err := stripeplugin.CreateBillingPortalSession(payload.StripeCustomerId, returnURL)
		if err != nil {
			slog.Error("failed to create billing portal session", log.BBError(err))
		} else {
			info.InvoiceUrl = portalURL
		}
	}

	return connect.NewResponse(info), nil
}

// VerifyCheckoutSession verifies a Stripe Checkout Session status (SaaS only).
func (s *SubscriptionService) VerifyCheckoutSession(ctx context.Context, req *connect.Request[v1pb.VerifyCheckoutSessionRequest]) (*connect.Response[v1pb.VerifyCheckoutSessionResponse], error) {
	cloud, existing, err := s.loadBilling(ctx, v1pb.PlanType_PLAN_TYPE_UNSPECIFIED)
	if err != nil {
		return nil, err
	}
	if cloud && (existing == nil || existing.Payload.GetCloudCheckoutId() == "") {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("no Cloud checkout for this workspace"))
	}

	if req.Msg.SessionId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("session_id is required"))
	}

	info, err := stripeplugin.GetCheckoutSessionInfo(req.Msg.SessionId)
	if err != nil {
		if cloud {
			return nil, cloudBillingError(err)
		}
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to verify checkout session"))
	}

	// Verify the checkout session belongs to the caller's workspace.
	expectedID := ""
	if cloud {
		expectedID = existing.Payload.CloudCheckoutId
	}
	if info.CloudCheckoutID != expectedID || ((cloud || info.Workspace != "") && info.Workspace != common.GetWorkspaceIDFromContext(ctx)) {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("checkout session does not belong to this workspace"))
	}

	return connect.NewResponse(&v1pb.VerifyCheckoutSessionResponse{
		Status: info.Status,
	}), nil
}

// ListPurchasePlans returns available plans for self-service purchase.
func (s *SubscriptionService) ListPurchasePlans(ctx context.Context, _ *connect.Request[v1pb.ListPurchasePlansRequest]) (*connect.Response[v1pb.ListPurchasePlansResponse], error) {
	if !s.profile.SaaS {
		return connect.NewResponse(&v1pb.ListPurchasePlansResponse{}), nil
	}
	cloud, err := s.cloudBilling(ctx)
	if err != nil {
		return nil, err
	}

	var plans []*v1pb.PurchasePlan
	for _, p := range pricing.Offers() {
		if cloud != (p == storepb.SubscriptionPayload_CLOUD) {
			continue
		}
		limit := pricing.GetPlanLimit(p)
		if limit == nil {
			continue
		}

		plan := &v1pb.PurchasePlan{
			Type:                convertStorePlanToV1(p),
			SelfServicePurchase: limit.SelfServicePurchase && (!cloud || s.profile.StripeEnabled()),
		}
		if limit.SelfServicePurchase {
			plan.Additionals = []*v1pb.PurchasePlanAdditional{
				{
					Type:         v1pb.PurchasePlanAdditional_USER,
					UnitPrice:    int32(limit.PricePerSeatPerMonth),
					FreeCount:    limit.FreeSeatCount,
					MinimumCount: limit.FreeSeatCount + 1,
					MaximumCount: limit.MaximumSeatCount,
				},
			}
		}

		for _, bm := range limit.BillingMethods {
			method := &v1pb.PurchaseBillingMethod{
				Interval: convertStoreIntervalToV1(bm.Interval),
			}
			// Look up discount from Stripe if a promotion code is configured.
			if code := pricing.GetPromotionCode(p, bm.Interval); code != "" {
				method.Discount = stripeplugin.GetPromotionDiscount(code)
			}
			plan.BillingMethods = append(plan.BillingMethods, method)
		}

		plans = append(plans, plan)
	}

	return connect.NewResponse(&v1pb.ListPurchasePlansResponse{Plans: plans}), nil
}

func convertStorePlanToV1(plan storepb.SubscriptionPayload_Plan) v1pb.PlanType {
	switch plan {
	case storepb.SubscriptionPayload_TEAM:
		return v1pb.PlanType_TEAM
	case storepb.SubscriptionPayload_ENTERPRISE:
		return v1pb.PlanType_ENTERPRISE
	case storepb.SubscriptionPayload_CLOUD:
		return v1pb.PlanType_CLOUD
	default:
		return v1pb.PlanType_FREE
	}
}

func convertStoreIntervalToV1(interval storepb.SubscriptionPayload_BillingInterval) v1pb.BillingInterval {
	switch interval {
	case storepb.SubscriptionPayload_MONTH:
		return v1pb.BillingInterval_MONTH
	case storepb.SubscriptionPayload_YEAR:
		return v1pb.BillingInterval_YEAR
	default:
		return v1pb.BillingInterval_BILLING_INTERVAL_UNSPECIFIED
	}
}

func convertV1PlanToStore(plan v1pb.PlanType) storepb.SubscriptionPayload_Plan {
	switch plan {
	case v1pb.PlanType_TEAM:
		return storepb.SubscriptionPayload_TEAM
	case v1pb.PlanType_ENTERPRISE:
		return storepb.SubscriptionPayload_ENTERPRISE
	case v1pb.PlanType_CLOUD:
		return storepb.SubscriptionPayload_CLOUD
	default:
		return storepb.SubscriptionPayload_PLAN_UNSPECIFIED
	}
}

func convertV1IntervalToStore(interval v1pb.BillingInterval) storepb.SubscriptionPayload_BillingInterval {
	switch interval {
	case v1pb.BillingInterval_MONTH:
		return storepb.SubscriptionPayload_MONTH
	case v1pb.BillingInterval_YEAR:
		return storepb.SubscriptionPayload_YEAR
	default:
		return storepb.SubscriptionPayload_BILLING_INTERVAL_UNSPECIFIED
	}
}
