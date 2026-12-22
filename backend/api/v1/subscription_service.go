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
	return connect.NewResponse(s.licenseService.SubscriptionWithEntitlements(effective)), nil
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

// UploadLicense installs a signed license for this workspace.
func (s *SubscriptionService) UploadLicense(ctx context.Context, req *connect.Request[v1pb.UploadLicenseRequest]) (*connect.Response[v1pb.Subscription], error) {
	if s.profile.SaaS && req.Msg.License == "" {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("use purchase APIs in SaaS mode"))
	}

	workspace := common.GetWorkspaceIDFromContext(ctx)
	var err error
	if s.profile.SaaS {
		if err := s.licenseService.ValidateManualCloudLicense(workspace, req.Msg.License); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		if err := s.settleExpiredCheckout(ctx); err != nil {
			return nil, err
		}
		err = s.store.UpdateCloudLicense(ctx, workspace, req.Msg.License)
	} else {
		err = s.licenseService.StoreLicense(ctx, workspace, req.Msg.License)
	}
	if err != nil {
		if errors.Is(err, store.ErrCloudBillingUnresolved) {
			return nil, connect.NewError(connect.CodeFailedPrecondition, err)
		}
		if common.ErrorCode(err) == common.Invalid {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		return nil, connect.NewError(connect.CodeInternal, errors.Wrapf(err, "failed to store license"))
	}

	return s.GetSubscription(ctx, connect.NewRequest(&v1pb.GetSubscriptionRequest{}))
}

func (s *SubscriptionService) cloudBilling(ctx context.Context) (*store.CapacityTerms, error) {
	if !s.profile.SaaS {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("subscription billing is only available in SaaS mode"))
	}
	terms, err := s.store.GetSaaSTerms(ctx, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, enterprise.ErrPolicyUnavailable)
	}
	return terms, nil
}

func (s *SubscriptionService) loadCloudBilling(ctx context.Context) (*store.SubscriptionMessage, error) {
	terms, err := s.cloudBilling(ctx)
	if err != nil {
		return nil, err
	}
	if !terms.Cloud || terms.Manual {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("workspace does not use Cloud billing"))
	}
	existing, err := s.store.GetSubscriptionByWorkspace(ctx, common.GetWorkspaceIDFromContext(ctx))
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to get subscription"))
	}
	if !existing.AllowsCloudBilling() {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("workspace has unresolved billing"))
	}
	return existing, nil
}

func (s *SubscriptionService) loadCloudPurchase(ctx context.Context, plan v1pb.PlanType) (*store.SubscriptionMessage, error) {
	if plan != v1pb.PlanType_CLOUD {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("plan is not offered for this workspace"))
	}
	return s.loadCloudBilling(ctx)
}

// CreatePurchase creates a Stripe Checkout session (SaaS only).
// Only a confirmed Stripe payment grants capacity.
func (s *SubscriptionService) CreatePurchase(ctx context.Context, req *connect.Request[v1pb.CreatePurchaseRequest]) (*connect.Response[v1pb.PurchaseResponse], error) {
	existing, err := s.loadCloudPurchase(ctx, req.Msg.Plan)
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

	return s.createCloudCheckout(ctx, workspaceID, existing, req.Msg)
}

// UpdatePurchase updates an existing subscription (SaaS only).
func (s *SubscriptionService) UpdatePurchase(ctx context.Context, req *connect.Request[v1pb.UpdatePurchaseRequest]) (*connect.Response[v1pb.PurchaseResponse], error) {
	existing, err := s.loadCloudPurchase(ctx, req.Msg.Plan)
	if err != nil {
		return nil, err
	}

	return s.updateCloudSeats(ctx, existing, req.Msg)
}

// CancelPurchase cancels an active subscription (SaaS only).
func (s *SubscriptionService) CancelPurchase(ctx context.Context, req *connect.Request[v1pb.CancelPurchaseRequest]) (*connect.Response[v1pb.PurchaseResponse], error) {
	existing, err := s.loadCloudBilling(ctx)
	if err != nil {
		return nil, err
	}
	if !managedCloudPurchase(existing) {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("no Cloud subscription to cancel"))
	}
	if req.Msg.Etag == "" || req.Msg.Etag != existing.Etag {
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

	return s.cancelCloudPurchase(ctx, existing, feedback, comment)
}

// GetPaymentInfo returns payment details (SaaS only).
func (s *SubscriptionService) GetPaymentInfo(ctx context.Context, _ *connect.Request[v1pb.GetPaymentInfoRequest]) (*connect.Response[v1pb.PaymentInfo], error) {
	existing, err := s.loadCloudBilling(ctx)
	if err != nil {
		return nil, err
	}
	if existing == nil || existing.Payload.GetPlan() != storepb.SubscriptionPayload_CLOUD {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("no Cloud subscription to manage"))
	}
	now := time.Now()
	info, err := cloudPaymentInfo(existing, now)
	if err != nil {
		return nil, err
	}
	if !managedCloudPurchase(existing) {
		return connect.NewResponse(info), nil
	}

	payload := existing.Payload
	sub, err := stripeplugin.GetSubscription(payload.StripeSubscriptionId, nil)
	if err != nil {
		return nil, cloudBillingError(err)
	}
	if !stripeplugin.MatchesCloudSubscription(sub, existing.Workspace, payload) {
		return nil, cloudSubscriptionChanged()
	}
	// A failed renewal during grace may be the last callback Stripe sends.
	if (sub.Status == stripego.SubscriptionStatusPastDue || sub.Status == stripego.SubscriptionStatusUnpaid) &&
		!now.Before(payload.ExpiresAt.AsTime().Add(pricing.CloudRenewalGrace)) {
		info.Status = v1pb.PaymentInfo_PAUSED
	}

	info.Currency = string(sub.Currency)
	info.CancelAtPeriodEnd = info.CancelAtPeriodEnd || sub.CancelAtPeriodEnd
	if info.Status == v1pb.PaymentInfo_ACTIVE && !info.CancelAtPeriodEnd {
		info.RenewalPending = !now.Before(payload.ExpiresAt.AsTime())
	}
	inv, err := stripeplugin.FindLastPaidInvoice(sub)
	if err != nil {
		// A paused subscription still needs access to the payment portal.
		slog.Warn("Cloud invoice unavailable", log.BBError(err))
	} else if inv.BillingReason != stripego.InvoiceBillingReasonSubscriptionUpdate {
		// The latest invoice can cover just an increase, not the entire term.
		info.TotalPrice = strconv.FormatInt(inv.Total, 10)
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
	existing, err := s.loadCloudBilling(ctx)
	if err != nil {
		return nil, err
	}
	if existing == nil || existing.Payload.GetPlan() != storepb.SubscriptionPayload_CLOUD || existing.Payload.GetCloudCheckoutId() == "" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("no Cloud checkout for this workspace"))
	}

	if req.Msg.SessionId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("session_id is required"))
	}

	info, err := stripeplugin.GetCheckoutSessionInfo(req.Msg.SessionId)
	if err != nil {
		return nil, cloudBillingError(err)
	}

	if info.CloudCheckoutID != existing.Payload.CloudCheckoutId || info.Workspace != existing.Workspace {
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
	terms, err := s.cloudBilling(ctx)
	if err != nil {
		return nil, err
	}

	if !terms.Cloud {
		return connect.NewResponse(&v1pb.ListPurchasePlansResponse{}), nil
	}
	limit := pricing.GetPlanLimit(storepb.SubscriptionPayload_CLOUD)
	canPurchase := !terms.Manual && limit.SelfServicePurchase && s.profile.StripeEnabled()
	if canPurchase {
		existing, err := s.store.GetSubscriptionByWorkspace(ctx, common.GetWorkspaceIDFromContext(ctx))
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.Wrap(err, "failed to get subscription"))
		}
		canPurchase = existing.AllowsCloudBilling()
	}
	plan := &v1pb.PurchasePlan{
		Type:                v1pb.PlanType_CLOUD,
		SelfServicePurchase: canPurchase,
		Additionals: []*v1pb.PurchasePlanAdditional{{
			Type:         v1pb.PurchasePlanAdditional_USER,
			UnitPrice:    int32(limit.PricePerSeatPerMonth),
			FreeCount:    limit.FreeSeatCount,
			MinimumCount: limit.FreeSeatCount + 1,
			MaximumCount: limit.MaximumSeatCount,
		}},
		BillingMethods: []*v1pb.PurchaseBillingMethod{{Interval: v1pb.BillingInterval_MONTH}},
	}
	return connect.NewResponse(&v1pb.ListPurchasePlansResponse{Plans: []*v1pb.PurchasePlan{plan}}), nil
}
