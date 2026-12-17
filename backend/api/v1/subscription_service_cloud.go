package v1

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	stripego "github.com/stripe/stripe-go/v87"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	stripeapi "github.com/bytebase/bytebase/backend/api/stripe"
	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/enterprise"
	"github.com/bytebase/bytebase/backend/enterprise/pricing"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	v1pb "github.com/bytebase/bytebase/backend/generated-go/v1"
	stripeplugin "github.com/bytebase/bytebase/backend/plugin/stripe"
	"github.com/bytebase/bytebase/backend/store"
)

func managedCloudPurchase(existing *store.SubscriptionMessage) bool {
	return existing != nil && existing.Payload.GetStripeSubscriptionId() != "" &&
		(existing.Payload.Status == storepb.SubscriptionPayload_ACTIVE || existing.Payload.Status == storepb.SubscriptionPayload_PAUSED)
}

func cloudSubscriptionChanged() error {
	return connect.NewError(connect.CodeAborted, stripeplugin.ErrCloudSubscriptionChanged)
}

func paymentDeclined(err error) bool {
	var stripeErr *stripego.Error
	return errors.As(err, &stripeErr) && stripeErr.HTTPStatusCode == http.StatusPaymentRequired
}

func invalidCloudQuantity(err error) bool {
	var invalid *stripego.Error
	return errors.As(err, &invalid) && invalid.HTTPStatusCode == http.StatusBadRequest && invalid.Type == stripego.ErrorTypeInvalidRequest &&
		(invalid.Param == "line_items[0][quantity]" || invalid.Param == "items[0][quantity]" || invalid.Code == stripego.ErrorCodeAmountTooLarge)
}

func cloudBillingError(err error) error {
	if errors.Is(err, stripeplugin.ErrCloudSubscriptionChanged) {
		return cloudSubscriptionChanged()
	}
	if paymentDeclined(err) {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("payment failed; check the payment method before retrying"))
	}
	if invalidCloudQuantity(err) {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("billing provider rejected the seat count"))
	}
	slog.Error("Cloud billing request failed", log.BBError(err))
	return connect.NewError(connect.CodeUnavailable, errors.New("billing unavailable; refresh the subscription before retrying"))
}

func saveCloudBilling(ctx context.Context, stores *store.Store, workspace string, current *store.SubscriptionMessage, next *storepb.SubscriptionPayload) error {
	ok, err := stores.CompareAndSwapCloudSubscription(ctx, workspace, current, next)
	if err != nil {
		return cloudBillingError(err)
	}
	if !ok {
		return cloudSubscriptionChanged()
	}
	return nil
}

func reserveCloudBilling(ctx context.Context, stores *store.Store, workspace string, current *store.SubscriptionMessage, next *storepb.SubscriptionPayload) (*store.SubscriptionMessage, error) {
	if err := saveCloudBilling(ctx, stores, workspace, current, next); err != nil {
		return nil, err
	}
	row, err := stores.GetSubscriptionByWorkspace(ctx, workspace)
	if err != nil {
		return nil, cloudBillingError(err)
	}
	// A retry or a webhook may already have advanced the order.
	if row == nil || !proto.Equal(row.Payload, next) {
		return nil, cloudSubscriptionChanged()
	}
	return row, nil
}

func cloudBuyer(ctx context.Context) (string, error) {
	buyer, ok := GetUserFromContext(ctx)
	if !ok || buyer == nil || buyer.Email == "" {
		return "", connect.NewError(connect.CodeUnauthenticated, errors.New("missing buyer"))
	}
	return common.FormatUserEmail(buyer.Email), nil
}

func recordCloudOrder(next *storepb.SubscriptionPayload, model *pricing.PriceModel, buyer string) {
	next.CloudSeatPrice = model.Plan.PricePerSeatPerMonth
	next.PreviousCloudOrder = next.CloudOrder
	next.CloudOrder = &storepb.SubscriptionPayload_CloudOrder{Id: uuid.NewString(), Buyer: buyer, CreateTime: timestamppb.Now()}
}

func cloudCheckoutSession(current *store.SubscriptionMessage) (*stripeplugin.CheckoutSessionInfo, error) {
	p := current.Payload
	if p.CloudCheckoutId == "" || p.Status != storepb.SubscriptionPayload_STATUS_UNSPECIFIED || p.StripeSubscriptionId != "" {
		return nil, cloudSubscriptionChanged()
	}
	if p.StripeCheckoutSessionId == "" {
		if !p.ExpiresAt.IsValid() {
			return nil, cloudSubscriptionChanged()
		}
		return nil, nil
	}
	info, err := stripeplugin.GetCheckoutSessionInfo(p.StripeCheckoutSessionId)
	if err != nil {
		return nil, cloudBillingError(err)
	}
	if info.Workspace != current.Workspace || info.CloudCheckoutID != p.CloudCheckoutId {
		return nil, cloudSubscriptionChanged()
	}
	return info, nil
}

// A completed checkout can be waiting for its webhook. Never open a second
// subscription or delete the workspace while that payment is settling.
func pendingCloudSession(current *store.SubscriptionMessage) (*stripeplugin.CheckoutSessionInfo, error) {
	info, err := cloudCheckoutSession(current)
	if err != nil || info == nil {
		return nil, err
	}
	switch info.Status {
	case "open", "expired":
		return info, nil
	default:
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("checkout is awaiting payment confirmation"))
	}
}

func expirePendingCloudCheckout(ctx context.Context, stores *store.Store, current *store.SubscriptionMessage) error {
	info, err := pendingCloudSession(current)
	if err != nil {
		return err
	}
	if info == nil && current.Payload.ExpiresAt.AsTime().After(time.Now()) {
		return cloudSubscriptionChanged()
	}
	if info != nil && info.Status == "open" {
		if err := stripeplugin.ExpireCheckoutSession(current.Payload.StripeCheckoutSessionId); err != nil {
			return cloudBillingError(err)
		}
	}
	next := proto.CloneOf(current.Payload)
	next.Status = storepb.SubscriptionPayload_CANCELED
	next.StripeCheckoutSessionId = ""
	return saveCloudBilling(ctx, stores, current.Workspace, current, next)
}

func (s *SubscriptionService) createCloudCheckout(ctx context.Context, workspace string, existing *store.SubscriptionMessage, req *v1pb.CreatePurchaseRequest) (*connect.Response[v1pb.PurchaseResponse], error) {
	model, err := pricing.NewPriceModel(convertV1PlanToStore(req.Plan), convertV1IntervalToStore(req.Interval), req.Seats)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if !s.profile.StripeEnabled() {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("checkout is not configured"))
	}

	buyer, err := cloudBuyer(ctx)
	if err != nil {
		return nil, err
	}
	var pending *storepb.SubscriptionPayload
	if existing != nil && existing.Payload.Status != storepb.SubscriptionPayload_CANCELED {
		info, err := pendingCloudSession(existing)
		if err != nil {
			return nil, err
		}
		sameOrder := existing.Payload.Seat == req.Seats && existing.Payload.CloudSeatPrice == model.Plan.PricePerSeatPerMonth &&
			existing.Payload.GetCloudOrder().GetBuyer() == buyer && existing.Payload.CloudOrder.Id == existing.Payload.CloudCheckoutId
		if info == nil && existing.Payload.ExpiresAt.AsTime().After(time.Now()) {
			// Recover an interrupted request using its original Stripe idempotency key.
			if !sameOrder {
				return nil, cloudSubscriptionChanged()
			}
			pending = existing.Payload
		} else if info != nil && info.Status == "open" {
			if sameOrder && info.URL != "" {
				return connect.NewResponse(&v1pb.PurchaseResponse{SessionId: existing.Payload.StripeCheckoutSessionId, PaymentUrl: info.URL}), nil
			}
			if err := stripeplugin.ExpireCheckoutSession(existing.Payload.StripeCheckoutSessionId); err != nil {
				return nil, cloudBillingError(err)
			}
		}
	}
	if pending == nil {
		pending = &storepb.SubscriptionPayload{
			Plan: model.Plan.Plan, Interval: model.Interval, Seat: model.Seats, InstanceCount: model.Plan.InstanceCount,
			ExpiresAt: timestamppb.New(time.Now().Add(time.Hour)),
		}
		recordCloudOrder(pending, model, buyer)
		pending.CloudCheckoutId = pending.CloudOrder.Id
		existing, err = reserveCloudBilling(ctx, s.store, workspace, existing, pending)
		if err != nil {
			return nil, err
		}
	}
	redirect := fmt.Sprintf("%s/setting/subscription", s.profile.ExternalURL)
	session, err := stripeplugin.CreateCheckoutSession(&stripeplugin.CheckoutParams{
		Workspace: workspace, PriceModel: model, SuccessURL: redirect + "?session_id={CHECKOUT_SESSION_ID}", CancelURL: redirect,
		IdempotencyKey: pending.CloudCheckoutId, ExpiresAt: pending.ExpiresAt.Seconds,
	})
	if err != nil {
		// A rejected quantity created no session. Keep the reservation on
		// ambiguous failures so a retry cannot create a second checkout.
		if invalidCloudQuantity(err) {
			next := proto.CloneOf(pending)
			next.Status = storepb.SubscriptionPayload_CANCELED
			if saveErr := saveCloudBilling(ctx, s.store, workspace, existing, next); saveErr != nil {
				return nil, saveErr
			}
		}
		return nil, cloudBillingError(err)
	}
	if session.SessionID == "" || session.URL == "" {
		return nil, cloudSubscriptionChanged()
	}
	next := proto.CloneOf(pending)
	next.StripeCheckoutSessionId = session.SessionID
	if err := saveCloudBilling(ctx, s.store, workspace, existing, next); err != nil {
		return nil, err
	}
	return connect.NewResponse(&v1pb.PurchaseResponse{SessionId: session.SessionID, PaymentUrl: session.URL}), nil
}

func (s *SubscriptionService) updateCloudSeats(ctx context.Context, existing *store.SubscriptionMessage, req *v1pb.UpdatePurchaseRequest) (*connect.Response[v1pb.PurchaseResponse], error) {
	if !managedCloudPurchase(existing) || existing.Payload.Status != storepb.SubscriptionPayload_ACTIVE {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("no active Cloud subscription to update"))
	}
	if req.Etag == "" || req.Etag != existing.Etag {
		return nil, cloudSubscriptionChanged()
	}
	model, err := pricing.NewPriceModel(convertV1PlanToStore(req.Plan), convertV1IntervalToStore(req.Interval), req.Seats)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	buyer, err := cloudBuyer(ctx)
	if err != nil {
		return nil, err
	}
	p := existing.Payload
	if p.CloudCancelPending || p.CloudCancelAtPeriodEnd || p.GetCloudOrder().GetId() == "" || p.CloudSeatPrice != model.Plan.PricePerSeatPerMonth ||
		!p.ExpiresAt.AsTime().After(time.Now()) || (p.PendingSeat != 0 && p.PendingSeat != model.Seats) {
		return nil, cloudSubscriptionChanged()
	}
	order := p
	if p.PendingSeat == 0 {
		if model.Seats == p.Seat {
			return connect.NewResponse(&v1pb.PurchaseResponse{}), nil
		}
		order = proto.CloneOf(p)
		recordCloudOrder(order, model, buyer)
		order.PendingSeat = model.Seats
	}
	live, err := stripeplugin.GetSubscription(p.StripeSubscriptionId, []string{"latest_invoice"})
	if err != nil {
		return nil, cloudBillingError(err)
	}
	apply, err := stripeplugin.PrepareCloudSeatUpdate(existing.Workspace, order, model, live)
	if err != nil {
		return nil, cloudBillingError(err)
	}
	if apply == nil {
		// A retry can see the new Stripe quantity before the webhook arrives.
		// Require the same payment evidence as the webhook, without a second charge.
		next := stripeapi.CloudBillingState(p, live)
		if next == nil {
			return nil, cloudSubscriptionChanged()
		}
		if !proto.Equal(p, next) {
			if err := saveCloudBilling(ctx, s.store, existing.Workspace, existing, next); err != nil {
				return nil, err
			}
		}
		return connect.NewResponse(&v1pb.PurchaseResponse{}), nil
	}
	if p.PendingSeat == 0 {
		if err := saveCloudBilling(ctx, s.store, existing.Workspace, existing, order); err != nil {
			return nil, err
		}
	}
	// A decline is final for this key. An uncertain write must instead
	// retain its reservation, and increases always require a paid invoice.
	writeErr := apply()
	rejected := paymentDeclined(writeErr) || invalidCloudQuantity(writeErr)
	if rejected || (writeErr == nil && model.Seats < p.Seat) {
		if err := s.finishCloudSeatEdit(ctx, existing.Workspace, order, rejected); err != nil {
			return nil, err
		}
	}
	if writeErr != nil {
		return nil, cloudBillingError(writeErr)
	}
	return connect.NewResponse(&v1pb.PurchaseResponse{}), nil
}

func (s *SubscriptionService) finishCloudSeatEdit(ctx context.Context, workspace string, order *storepb.SubscriptionPayload, rejected bool) error {
	// A renewal or the edit's own webhook can win the comparison. Recheck
	// the same order on the newer term without repeating the Stripe write.
	for range 2 {
		row, err := s.store.GetSubscriptionByWorkspace(ctx, workspace)
		if err != nil {
			return cloudBillingError(err)
		}
		if row == nil || row.Payload.GetCloudOrder().GetId() != order.CloudOrder.Id ||
			row.Payload.PendingSeat != order.PendingSeat || row.Payload.CloudOrder.EffectiveTime != nil {
			return nil
		}
		next := proto.CloneOf(row.Payload)
		if rejected {
			next.CloudOrder = next.PreviousCloudOrder
			next.PreviousCloudOrder = nil
			next.PendingSeat = 0
		} else {
			next.CloudOrder.EffectiveTime = next.ExpiresAt
		}
		if err := saveCloudBilling(ctx, s.store, workspace, row, next); connect.CodeOf(err) != connect.CodeAborted {
			return err
		}
	}
	return cloudSubscriptionChanged()
}

func (s *SubscriptionService) cancelCloudPurchase(ctx context.Context, existing *store.SubscriptionMessage, feedback, comment string) (*connect.Response[v1pb.PurchaseResponse], error) {
	p := existing.Payload
	if p.GetCloudOrder().GetId() == "" {
		return nil, cloudSubscriptionChanged()
	}
	sub, err := stripeplugin.GetSubscription(p.StripeSubscriptionId, []string{"latest_invoice"})
	if err != nil && !stripeplugin.IsResourceMissingError(err) {
		return nil, cloudBillingError(err)
	}
	if err != nil && p.PendingSeat > p.Seat {
		return nil, cloudSubscriptionChanged()
	}
	next := proto.CloneOf(p)
	next.Status = storepb.SubscriptionPayload_CANCELED
	next.PendingSeat = 0
	next.CloudCancelPending = false
	next.CloudCancelAtPeriodEnd = false
	next.PreviousCloudOrder = nil
	next.CloudOrder.EffectiveTime = nil
	if err == nil {
		if !stripeplugin.MatchesCloudCancellation(sub, existing.Workspace, p) {
			return nil, cloudSubscriptionChanged()
		}
		if sub.Status != stripego.SubscriptionStatusCanceled {
			// A paid renewal can arrive at Stripe before its webhook updates this
			// replica. Never cancel a newly paid term based on an old expiry.
			if _, err := stripeplugin.CloudPriceModel(sub); err != nil {
				return nil, cloudSubscriptionChanged()
			}
			immediate := p.Status == storepb.SubscriptionPayload_PAUSED || !p.ExpiresAt.AsTime().After(time.Now())
			if sub.Status == stripego.SubscriptionStatusActive && (immediate || sub.Items.Data[0].CurrentPeriodEnd != p.ExpiresAt.GetSeconds()) {
				return nil, cloudSubscriptionChanged()
			}
			if !p.CloudCancelPending {
				reservation := proto.CloneOf(p)
				reservation.CloudCancelPending = true
				existing, err = reserveCloudBilling(ctx, s.store, existing.Workspace, existing, reservation)
				if err != nil {
					return nil, err
				}
			}
			if immediate {
				err = stripeplugin.CancelCloudSubscriptionImmediately(sub, existing.Workspace)
			} else {
				err = stripeplugin.CancelCloudSubscription(sub, existing.Workspace, feedback, comment)
				next = proto.CloneOf(p)
				next.CloudCancelPending = false
				next.CloudCancelAtPeriodEnd = true
			}
			if err != nil {
				var invalid *stripego.Error
				if errors.As(err, &invalid) && invalid.HTTPStatusCode == http.StatusBadRequest && invalid.Type == stripego.ErrorTypeInvalidRequest {
					previous := proto.CloneOf(p)
					previous.CloudCancelPending = false
					if saveErr := saveCloudBilling(ctx, s.store, existing.Workspace, existing, previous); saveErr != nil {
						return nil, saveErr
					}
					return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("billing provider rejected the cancellation request"))
				}
				return nil, cloudBillingError(err)
			}
		}
	}
	if err := saveCloudBilling(ctx, s.store, existing.Workspace, existing, next); err != nil {
		if connect.CodeOf(err) != connect.CodeAborted {
			return nil, err
		}
		latest, readErr := s.store.GetSubscriptionByWorkspace(ctx, existing.Workspace)
		if readErr != nil || latest == nil || latest.Payload.StripeSubscriptionId != p.StripeSubscriptionId ||
			(latest.Payload.Status != storepb.SubscriptionPayload_CANCELED && !latest.Payload.CloudCancelAtPeriodEnd) {
			return nil, err
		}
	}
	return connect.NewResponse(&v1pb.PurchaseResponse{}), nil
}

func cloudPaymentInfo(row *store.SubscriptionMessage) (*v1pb.PaymentInfo, error) {
	p := row.Payload
	now := time.Now()
	info := &v1pb.PaymentInfo{
		Etag: row.Etag, Seats: enterprise.CloudSubscriptionFromBilling(row, now).Seats,
		PendingSeats: p.PendingSeat, Currency: string(stripego.CurrencyUSD),
	}
	switch p.Status {
	case storepb.SubscriptionPayload_STATUS_UNSPECIFIED:
		session, err := cloudCheckoutSession(row)
		if err != nil {
			return nil, err
		}
		// Only use the reservation deadline until there is a Stripe session.
		// A completed session may still be awaiting payment confirmation.
		if (session == nil && !now.Before(p.ExpiresAt.AsTime())) || (session != nil && session.Status == "expired") {
			info.Status = v1pb.PaymentInfo_CANCELED
			return info, nil
		}
		info.Status = v1pb.PaymentInfo_CHECKOUT_PENDING
		info.PendingSeats = p.Seat
		return info, nil
	case storepb.SubscriptionPayload_CANCELED:
		info.Status = v1pb.PaymentInfo_CANCELED
		return info, nil
	case storepb.SubscriptionPayload_ACTIVE:
		info.Status = v1pb.PaymentInfo_ACTIVE
	case storepb.SubscriptionPayload_PAUSED:
		info.Status = v1pb.PaymentInfo_PAUSED
	default:
		info.Status = v1pb.PaymentInfo_STATUS_UNSPECIFIED
	}
	if p.StartedAt.IsValid() {
		info.PeriodStart = p.StartedAt.AsTime().Format(time.DateOnly)
	}
	if p.ExpiresAt.IsValid() {
		info.PeriodEnd = p.ExpiresAt.AsTime().Format(time.DateOnly)
	}
	if p.CloudCancelAtPeriodEnd {
		info.PendingSeats = pricing.GetPlanLimit(p.Plan).FreeSeatCount
		info.EffectiveTime = p.ExpiresAt
		info.CancelAtPeriodEnd = true
	} else if p.CloudCancelPending {
		info.PendingSeats = pricing.GetPlanLimit(p.Plan).FreeSeatCount
	} else if p.PendingSeat > 0 {
		info.EffectiveTime = p.GetCloudOrder().GetEffectiveTime()
	}
	return info, nil
}
