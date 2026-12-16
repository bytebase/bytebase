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

	"github.com/bytebase/bytebase/backend/common/log"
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

func cloudBillingError(err error) error {
	if errors.Is(err, stripeplugin.ErrCloudSubscriptionChanged) {
		return cloudSubscriptionChanged()
	}
	if paymentDeclined(err) {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("payment failed; check the payment method before retrying"))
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

// A completed checkout can be waiting for its webhook. Never open a second
// subscription or delete the workspace while that payment is settling.
func pendingCloudSession(current *store.SubscriptionMessage) (*stripeplugin.CheckoutSessionInfo, error) {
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

	var pending *storepb.SubscriptionPayload
	if existing != nil && existing.Payload.Status != storepb.SubscriptionPayload_CANCELED {
		info, err := pendingCloudSession(existing)
		if err != nil {
			return nil, err
		}
		if info == nil && existing.Payload.ExpiresAt.AsTime().After(time.Now()) {
			// Recover an interrupted request using its original Stripe idempotency key.
			if existing.Payload.Seat != req.Seats {
				return nil, cloudSubscriptionChanged()
			}
			pending = existing.Payload
		} else if info != nil && info.Status == "open" {
			if existing.Payload.Seat == req.Seats && info.URL != "" {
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
			CloudCheckoutId: uuid.NewString(), ExpiresAt: timestamppb.New(time.Now().Add(time.Hour)),
		}
		if err := saveCloudBilling(ctx, s.store, workspace, existing, pending); err != nil {
			return nil, err
		}
		existing, err = s.store.GetSubscriptionByWorkspace(ctx, workspace)
		if err != nil {
			return nil, cloudBillingError(err)
		}
		// A concurrent retry can already have attached a session or confirmed payment.
		if existing == nil || !proto.Equal(existing.Payload, pending) {
			return nil, cloudSubscriptionChanged()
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
		var invalid *stripego.Error
		if errors.As(err, &invalid) && invalid.HTTPStatusCode == http.StatusBadRequest && invalid.Type == stripego.ErrorTypeInvalidRequest &&
			(invalid.Param == "line_items[0][quantity]" || invalid.Code == stripego.ErrorCodeAmountTooLarge) {
			next := proto.CloneOf(pending)
			next.Status = storepb.SubscriptionPayload_CANCELED
			if saveErr := saveCloudBilling(ctx, s.store, workspace, existing, next); saveErr != nil {
				return nil, saveErr
			}
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("checkout rejected the seat count"))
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
	if req.Etag != existing.Etag {
		return nil, cloudSubscriptionChanged()
	}
	model, err := pricing.NewPriceModel(convertV1PlanToStore(req.Plan), convertV1IntervalToStore(req.Interval), req.Seats)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := stripeplugin.UpdateCloudSeats(existing.Workspace, existing.Payload, model, existing.Etag); err != nil {
		// Stripe replays a declined request under its original key. Only a
		// definitive decline permits a fresh attempt against the same invoice.
		if paymentDeclined(err) {
			if saveErr := saveCloudBilling(ctx, s.store, existing.Workspace, existing, existing.Payload); saveErr != nil {
				return nil, saveErr
			}
		}
		return nil, cloudBillingError(err)
	}
	return connect.NewResponse(&v1pb.PurchaseResponse{}), nil
}

func (s *SubscriptionService) cancelCloudPurchase(ctx context.Context, existing *store.SubscriptionMessage, feedback, comment string) (*connect.Response[v1pb.PurchaseResponse], error) {
	p := existing.Payload
	sub, err := stripeplugin.GetSubscription(p.StripeSubscriptionId, []string{"latest_invoice"})
	if err == nil {
		if !stripeplugin.MatchesCloudSubscription(sub, existing.Workspace, p) {
			return nil, cloudSubscriptionChanged()
		}
		if sub.Status != stripego.SubscriptionStatusCanceled {
			err = stripeplugin.CancelCloudSubscription(sub, existing.Workspace, feedback, comment)
		}
	}
	if err != nil && !stripeplugin.IsResourceMissingError(err) {
		return nil, cloudBillingError(err)
	}
	// A successful cancellation is authoritative even if the webhook is delayed.
	next := proto.CloneOf(p)
	next.Status = storepb.SubscriptionPayload_CANCELED
	if err := saveCloudBilling(ctx, s.store, existing.Workspace, existing, next); err != nil {
		if connect.CodeOf(err) != connect.CodeAborted {
			return nil, err
		}
		latest, readErr := s.store.GetSubscriptionByWorkspace(ctx, existing.Workspace)
		if readErr != nil || latest == nil || latest.Payload.Status != storepb.SubscriptionPayload_CANCELED ||
			latest.Payload.StripeSubscriptionId != p.StripeSubscriptionId {
			return nil, err
		}
	}
	return connect.NewResponse(&v1pb.PurchaseResponse{}), nil
}
