import { ErrorInfoSchema } from "@buf/googleapis_googleapis.bufbuild_es/google/rpc/error_details_pb";
import { Code, ConnectError, createContextValues } from "@connectrpc/connect";
import { ArrowRight, Minus, Plus } from "lucide-react";
import { useCallback, useId, useLayoutEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { subscriptionServiceClientConnect as client } from "@/api";
import { silentContextKey } from "@/api/context-key";
import { Alert, AlertActions, AlertRetryButton } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { FormField, FormLabel } from "@/components/ui/form";
import { IconButton } from "@/components/ui/icon-button";
import { NumberInput } from "@/components/ui/number-input";
import { useAppStore } from "@/stores/app";
import {
  BillingInterval,
  type PaymentInfo,
  PlanType,
  type PurchasePlanAdditional,
  PaymentInfo_Status as Status,
} from "@/types/proto-es/v1/subscription_service_pb";
import { CancelSubscriptionDialog } from "./CancelSubscriptionDialog";

export function formatUSD(cents: number) {
  return `$${(cents / 100).toFixed(cents % 100 ? 2 : 0)}`;
}

type BillingAction =
  | { type: "load" | "refresh" }
  | { type: "create"; seats: number }
  | { type: "update"; seats: number; previous: PaymentInfo }
  | {
      type: "cancel";
      feedback: string;
      comment: string;
      previous: PaymentInfo;
    };

const billingMessages = {
  pending: "subscription.plan.cloud.unconfirmed",
  failed: "subscription.plan.cloud.billing-failed",
  declined: "subscription.plan.cloud.payment-declined",
  invalidSeats: "subscription.plan.cloud.invalid-seat-count",
} as const;

type BillingState =
  | "loading"
  | "confirming"
  | keyof typeof billingMessages
  | { payment: PaymentInfo | null };

function purchaseFailure(error: unknown) {
  const rpc = ConnectError.from(error);
  const info = rpc
    .findDetails(ErrorInfoSchema)
    .find((d) => d.domain === "bytebase.com");
  if (
    rpc.code === Code.FailedPrecondition &&
    info?.reason === "CLOUD_PAYMENT_DECLINED"
  )
    return "declined";
  if (
    rpc.code === Code.InvalidArgument &&
    info?.reason === "CLOUD_SEAT_COUNT_REJECTED"
  )
    return "invalidSeats";
  return "failed";
}

function useCloudBilling(included: number) {
  const poll = useAppStore((s) => s.pollSubscriptionUntil);
  const refresh = useAppStore((s) => s.refreshSubscription);
  const refreshUsage = useAppStore((s) => s.refreshServerInfo);
  const [state, setState] = useState<BillingState>("loading");
  const controller = useRef<AbortController | null>(null);
  const busy = useRef(false);

  const run = useCallback(
    async (action: BillingAction) => {
      if (busy.current || !controller.current) return;
      busy.current = true;
      const { signal } = controller.current;
      const options = {
        signal,
        contextValues: createContextValues().set(silentContextKey, true),
      };
      const plan = { plan: PlanType.CLOUD, interval: BillingInterval.MONTH };
      const session = new URL(window.location.href).searchParams.get(
        "session_id"
      );
      setState("loading");
      try {
        if (action.type === "create") {
          const { paymentUrl } = await client.createPurchase(
            { ...plan, seats: action.seats },
            options
          );
          if (!signal.aborted && paymentUrl) window.location.assign(paymentUrl);
          else if (!signal.aborted) setState("failed");
          return;
        }
        if (action.type === "update") {
          await client.updatePurchase(
            { ...plan, seats: action.seats, etag: action.previous.etag },
            options
          );
        } else if (action.type === "cancel") {
          await client.cancelPurchase(
            {
              feedback: action.feedback,
              comment: action.comment,
              etag: action.previous.etag,
            },
            options
          );
        }
        if (signal.aborted) return;

        const increase =
          action.type === "update" && action.seats > action.previous.seats;
        let confirmedSeats: number | undefined;
        if (increase || (action.type === "load" && session)) {
          setState("confirming");
          const sub = await poll(
            (s) =>
              s.plan === PlanType.CLOUD &&
              (increase ? s.seats === action.seats : s.seats > included),
            { signal }
          );
          if (signal.aborted) return;
          if (!sub) {
            setState("pending");
            return;
          }
          confirmedSeats = sub.seats;
        } else if (action.type === "refresh" || action.type === "cancel") {
          // Cancellation during renewal grace can release paid seats immediately.
          const sub = await refresh();
          if (signal.aborted) return;
          if (sub?.plan !== PlanType.CLOUD) {
            setState("failed");
            return;
          }
          confirmedSeats = sub.seats;
        }

        if (action.type === "load" || action.type === "refresh") {
          await refreshUsage();
          if (signal.aborted) return;
        }
        const payment = await client
          .getPaymentInfo({}, options)
          .catch((error) => {
            // A confirmed Cloud workspace has no billing record before checkout.
            if (ConnectError.from(error).code === Code.FailedPrecondition)
              return null;
            throw error;
          });
        if (signal.aborted) return;
        if (
          payment &&
          (!payment.etag || payment.status === Status.STATUS_UNSPECIFIED)
        ) {
          setState("failed");
          return;
        }
        if (
          "previous" in action &&
          (!payment || payment.etag === action.previous.etag)
        ) {
          setState("pending");
          return;
        }
        if (confirmedSeats !== undefined && confirmedSeats > included) {
          if (
            payment?.status !== Status.ACTIVE ||
            payment.seats !== confirmedSeats
          ) {
            setState("pending");
            return;
          }
          const url = new URL(window.location.href);
          if (session && url.searchParams.get("session_id") === session) {
            if (action.type === "load") {
              const { status } = await client.verifyCheckoutSession(
                { sessionId: session },
                options
              );
              if (signal.aborted) return;
              if (status !== "complete") {
                setState("pending");
                return;
              }
            }
            url.searchParams.delete("session_id");
            window.history.replaceState(window.history.state, "", url);
          }
        }
        setState({ payment });
      } catch (error) {
        if (!signal.aborted) {
          setState(
            action.type === "create" || action.type === "update"
              ? purchaseFailure(error)
              : "failed"
          );
        }
      } finally {
        if (!signal.aborted) busy.current = false;
      }
    },
    [included, poll, refresh, refreshUsage]
  );

  useLayoutEffect(() => {
    controller.current = new AbortController();
    void run({ type: "load" });
    return () => {
      controller.current?.abort();
      controller.current = null;
      busy.current = false;
    };
  }, [run]);
  return { state, run };
}

interface BillingProps {
  rate: PurchasePlanAdditional;
  userLimit: number;
  used: number;
}

export function CloudSeatPricing({
  rate,
  userLimit,
  title,
}: Pick<BillingProps, "rate" | "userLimit"> & { title?: string }) {
  const { t } = useTranslation();
  return (
    <div className="flex flex-col gap-1">
      <h3 className="text-base font-semibold text-main">
        {title ?? t("subscription.plan.cloud.pricing")}
      </h3>
      <p className="text-sm text-control-light">
        {formatUSD(rate.unitPrice)} {t("subscription.plan.cloud.price")}
      </p>
      {userLimit > rate.freeCount && (
        <p className="text-sm text-main">
          {t("subscription.plan.cloud.purchased", {
            seats: userLimit - rate.freeCount,
          })}
        </p>
      )}
    </div>
  );
}

export function CloudSeatBilling(props: BillingProps) {
  const { t } = useTranslation();
  const { rate, userLimit } = props;
  const { state, run } = useCloudBilling(rate.freeCount);
  const result =
    typeof state !== "string" &&
    (state.payment?.seats ?? rate.freeCount) !== userLimit
      ? "pending"
      : state;
  const status = typeof result === "string" ? result : null;
  const payment = typeof result === "string" ? null : result.payment;
  const active = payment?.status === Status.ACTIVE;
  const renewing = payment?.renewalPending;
  const paused = payment?.status === Status.PAUSED;
  const pending = payment?.pendingSeats || 0;
  const scheduled =
    active && !renewing && (payment.cancelAtPeriodEnd || payment.effectiveTime);
  const canceling = pending === rate.freeCount;
  const canEdit = !status && !paused && !scheduled && !canceling && !renewing;
  const loading = status === "loading" || status === "confirming";
  const refreshAction = (
    <AlertActions>
      <AlertRetryButton onClick={() => run({ type: "refresh" })}>
        {t("common.refresh")}
      </AlertRetryButton>
    </AlertActions>
  );

  return (
    <div className="flex flex-col gap-4 text-sm">
      <CloudSeatPricing
        rate={rate}
        userLimit={userLimit}
        title={
          canEdit
            ? active
              ? t("subscription.plan.cloud.manage")
              : t("subscription.plan.cloud.add")
            : undefined
        }
      />
      {payment?.periodEnd && (
        <p className="text-control-light">
          {t("subscription.purchase.billing-period")}: {payment.periodStart} -{" "}
          {payment.periodEnd}
        </p>
      )}
      <div
        role="status"
        aria-label={t("subscription.plan.cloud.pricing")}
        className="empty:sr-only"
      >
        {loading && (
          <p className="text-control-light">
            {status === "confirming"
              ? t("subscription.purchase.pending-title")
              : t("common.loading")}
          </p>
        )}
        {scheduled && payment && (
          <Alert
            variant="info"
            title={t("subscription.plan.cloud.scheduled", {
              seats: payment.cancelAtPeriodEnd ? rate.freeCount : pending,
              date: payment.periodEnd,
            })}
          />
        )}
        {!paused && !scheduled && (renewing || pending > 0) && (
          <Alert
            variant="info"
            title={
              renewing
                ? t("subscription.plan.cloud.renewal-pending")
                : t("subscription.plan.cloud.pending", { seats: pending })
            }
            actions={refreshAction}
          />
        )}
      </div>
      {status && !loading && (
        <Alert
          variant={
            status === "declined" || status === "invalidSeats"
              ? "error"
              : "warning"
          }
          title={t(billingMessages[status])}
          actions={refreshAction}
        />
      )}
      {paused && (
        <Alert variant="warning" title={t("subscription.plan.cloud.paused")} />
      )}
      {!status && (
        <SeatForm {...props} payment={payment} canEdit={canEdit} run={run} />
      )}
    </div>
  );
}

function SeatForm({
  rate,
  used,
  userLimit,
  payment,
  canEdit,
  run,
}: BillingProps & {
  payment: PaymentInfo | null;
  canEdit: boolean;
  run: (action: BillingAction) => Promise<void>;
}) {
  const { t } = useTranslation();
  const inputId = useId();
  const active = payment?.status === Status.ACTIVE;
  const paused = payment?.status === Status.PAUSED;
  const pending = payment?.pendingSeats || 0;
  const retry = active && pending > 0;
  const [seats, setSeats] = useState<number | null>(pending || userLimit);
  const [accepted, setAccepted] = useState(false);
  const [cancelOpen, setCancelOpen] = useState(false);
  const min = active ? rate.minimumCount : rate.freeCount;
  const max = rate.maximumCount > 0 ? rate.maximumCount : undefined;
  // An interrupted reduction can only be retried at its reserved quantity.
  const retryReduction = retry && seats === pending && pending < userLimit;
  const valid =
    seats !== null &&
    Number.isInteger(seats) &&
    seats >= rate.minimumCount &&
    (seats >= used || retryReduction) &&
    (max === undefined || seats <= max) &&
    seats !== userLimit;
  const extraSeats = Math.max(0, (seats ?? 0) - rate.freeCount);
  const monthlyTotal = formatUSD(extraSeats * rate.unitPrice);
  return (
    <>
      {canEdit && (
        <>
          <FormField>
            <div className="flex flex-wrap items-center justify-between gap-2">
              <FormLabel htmlFor={inputId}>
                {t("subscription.plan.cloud.total-seats")}
              </FormLabel>
              <div className="flex items-center gap-1">
                <IconButton
                  icon={Minus}
                  size="md"
                  appearance="outline"
                  aria-label={t("subscription.plan.cloud.decrease")}
                  title={t("subscription.plan.cloud.decrease")}
                  disabled={retry || seats === null || seats <= min}
                  onClick={() => seats !== null && setSeats(seats - 1)}
                />
                <NumberInput
                  id={inputId}
                  className="w-24"
                  inputClassName="text-center tabular-nums"
                  min={min}
                  max={max}
                  step={1}
                  value={seats}
                  disabled={retry}
                  onValueChange={setSeats}
                />
                <IconButton
                  icon={Plus}
                  size="md"
                  appearance="outline"
                  aria-label={t("subscription.plan.cloud.increase")}
                  title={t("subscription.plan.cloud.increase")}
                  disabled={
                    retry ||
                    seats === null ||
                    (max !== undefined && seats >= max)
                  }
                  onClick={() => seats !== null && setSeats(seats + 1)}
                />
              </div>
            </div>
          </FormField>
          {seats !== null && (
            <div className="flex flex-col gap-2 tabular-nums">
              <div className="flex justify-between gap-2 text-control-light">
                <span>
                  {t("subscription.plan.cloud.included-seats", {
                    seats: rate.freeCount,
                  })}
                </span>
                <span>{formatUSD(0)}</span>
              </div>
              <div className="flex justify-between gap-2 text-control-light">
                <span>
                  {t("subscription.plan.cloud.extra-seats", {
                    seats: extraSeats,
                    price: formatUSD(rate.unitPrice),
                  })}
                </span>
                <span>{monthlyTotal}</span>
              </div>
              <div
                aria-live="polite"
                className="flex flex-wrap items-baseline justify-between gap-2 border-t border-block-border pt-3"
              >
                <span className="font-semibold">
                  {t("subscription.plan.cloud.monthly")}
                </span>
                <span className="text-2xl font-semibold tabular-nums">
                  {monthlyTotal}
                </span>
              </div>
            </div>
          )}
          {seats !== null && seats < used && (
            <p className="text-warning">
              {retryReduction
                ? t("subscription.plan.cloud.retry-reduction", { seats: used })
                : t("subscription.plan.cloud.in-use", { seats: used })}
            </p>
          )}
          {active && seats !== null && seats !== userLimit && !retry && (
            <p className="text-control-light">
              {seats > userLimit
                ? t("subscription.plan.cloud.prorate")
                : t("subscription.plan.cloud.reduce", {
                    date: payment.periodEnd,
                  })}
            </p>
          )}
          {!active && (
            <label className="flex cursor-pointer items-start gap-2 text-control-light">
              <Checkbox
                checked={accepted}
                onCheckedChange={setAccepted}
                className="mt-0.5"
              />
              <span>
                {t("subscription.purchase.accept-terms-prefix")}{" "}
                <a
                  href="https://www.bytebase.com/legal/terms"
                  target="_blank"
                  rel="noopener noreferrer"
                  className="underline hover:text-main"
                >
                  {t("subscription.purchase.terms-of-service")}
                </a>{" "}
                {t("subscription.purchase.and")}{" "}
                <a
                  href="https://www.bytebase.com/privacy"
                  target="_blank"
                  rel="noopener noreferrer"
                  className="underline hover:text-main"
                >
                  {t("subscription.purchase.privacy-policy")}
                </a>
              </span>
            </label>
          )}
          <Button
            disabled={!valid || (!active && !accepted)}
            onClick={() => {
              if (!valid || (!active && !accepted)) return;
              void run(
                active
                  ? { type: "update", seats, previous: payment }
                  : { type: "create", seats }
              );
            }}
          >
            {retry ? (
              t("common.retry")
            ) : active ? (
              t("subscription.purchase.update")
            ) : (
              <>
                {t("subscription.plan.cloud.checkout")}
                <ArrowRight className="size-4" aria-hidden="true" />
              </>
            )}
          </Button>
        </>
      )}
      {payment && (active || paused) && (
        <div className="flex flex-wrap items-center justify-between gap-2">
          {payment.invoiceUrl && (
            <a
              href={payment.invoiceUrl}
              target="_blank"
              rel="noopener noreferrer"
              className="text-accent hover:underline"
            >
              {t("subscription.purchase.manage-invoices")}
            </a>
          )}
          {!payment.cancelAtPeriodEnd && (
            <>
              <Button
                appearance="outline"
                size="sm"
                onClick={() => setCancelOpen(true)}
              >
                {t("subscription.plan.cloud.cancel")}
              </Button>
              <CancelSubscriptionDialog
                open={cancelOpen}
                onOpenChange={setCancelOpen}
                onConfirm={(feedback, comment) =>
                  run({ type: "cancel", feedback, comment, previous: payment })
                }
              />
            </>
          )}
        </div>
      )}
    </>
  );
}
