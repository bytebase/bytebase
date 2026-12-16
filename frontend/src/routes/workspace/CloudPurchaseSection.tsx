import { Code, ConnectError, createContextValues } from "@connectrpc/connect";
import { Check, Cloud, ExternalLink, Loader2, Minus, Plus } from "lucide-react";
import { useCallback, useEffect, useId, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { subscriptionServiceClientConnect } from "@/api";
import { ignoredCodesContextKey, silentContextKey } from "@/api/context-key";
import { Alert, AlertActions, AlertRetryButton } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { IconButton } from "@/components/ui/icon-button";
import { NumberInput } from "@/components/ui/number-input";
import { useAppStore } from "@/stores/app";
import {
  BillingInterval,
  type PaymentInfo,
  PlanFeature,
  PlanType,
  type PurchasePlanAdditional,
  PurchasePlanAdditional_Type,
  type Subscription,
} from "@/types/proto-es/v1/subscription_service_pb";
import { CancelSubscriptionDialog } from "./CancelSubscriptionDialog";

// A rejected checkout link is not a denial of access to the subscription page.
const staleCheckoutCodes = [
  Code.FailedPrecondition,
  Code.PermissionDenied,
  Code.NotFound,
  Code.InvalidArgument,
];

const highlights = [
  PlanFeature.FEATURE_APPROVAL_WORKFLOW,
  PlanFeature.FEATURE_PRE_DEPLOYMENT_SQL_REVIEW,
  PlanFeature.FEATURE_RISK_ASSESSMENT,
  PlanFeature.FEATURE_MULTI_DATABASE_BATCH_CHANGES,
  PlanFeature.FEATURE_JIT,
  PlanFeature.FEATURE_DATA_MASKING,
  PlanFeature.FEATURE_DATA_CLASSIFICATION,
  PlanFeature.FEATURE_CUSTOM_ROLES,
  PlanFeature.FEATURE_GOOGLE_AND_GITHUB_SSO,
  PlanFeature.FEATURE_EMAIL_SUPPORT,
];

interface CloudPurchaseProps {
  readonly subscription: Subscription;
  readonly allowManage: boolean;
}

type Confirmation = { sessionId: string } | { seats: number };

type Billing = {
  additional: PurchasePlanAdditional;
  etag: string;
  payment?: PaymentInfo;
};

export function CloudPurchaseSection({
  subscription,
  allowManage,
}: CloudPurchaseProps) {
  const { t } = useTranslation();
  const revision = useAppStore((s) => s.workspaceRevision);
  const [workspaceRevision] = useState(revision);
  const [billing, setBilling] = useState<Billing>();
  const [attempt, setAttempt] = useState(0);
  const [failed, setFailed] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  const [confirmation, setConfirmation] = useState<Confirmation | undefined>(
    () => {
      const sessionId = new URLSearchParams(window.location.search).get(
        "session_id"
      );
      return sessionId && allowManage ? { sessionId } : undefined;
    }
  );
  const { etag, entitlements } = subscription;
  const freeCount = billing?.additional.freeCount;

  const reload = useCallback(
    async (target: "current" | "confirmation", signal?: AbortSignal) => {
      if (target === "current") {
        setRefreshing(true);
        const fresh = await useAppStore.getState().refreshSubscription();
        if (
          signal?.aborted ||
          revision !== useAppStore.getState().workspaceRevision
        )
          return;
        setRefreshing(false);
        if (confirmation && "sessionId" in confirmation) {
          clearCheckoutSession(confirmation.sessionId);
        }
        setConfirmation(undefined);
        if (!fresh) {
          setFailed(true);
          return;
        }
      }
      setFailed(false);
      setBilling(undefined);
      setAttempt((v) => v + 1);
    },
    [confirmation, revision]
  );

  // Keep private billing data local to the workspace and subscription revision.
  useEffect(() => {
    if (workspaceRevision !== revision) return;
    const controller = new AbortController();
    const options = {
      signal: controller.signal,
      contextValues: createContextValues().set(silentContextKey, true),
    };
    const load = async () => {
      const [{ plans }, payment] = await Promise.all([
        subscriptionServiceClientConnect.listPurchasePlans({}, options),
        etag && allowManage
          ? subscriptionServiceClientConnect.getPaymentInfo({}, options)
          : undefined,
      ]);
      if (controller.signal.aborted) return;
      const additional = plans
        .find(
          (p) =>
            p.type === PlanType.CLOUD &&
            p.selfServicePurchase &&
            p.billingMethods.some((m) => m.interval === BillingInterval.MONTH)
        )
        ?.additionals.find((a) => a.type === PurchasePlanAdditional_Type.USER);
      if (
        !additional ||
        additional.unitPrice <= 0 ||
        additional.freeCount <= 0
      ) {
        setFailed(true);
        return;
      }
      setBilling({ additional, etag, payment });
    };
    void load().catch(() => {
      if (!controller.signal.aborted) setFailed(true);
    });
    return () => controller.abort();
  }, [allowManage, etag, revision, workspaceRevision, attempt]);

  // Cloud never changes plan on payment. Wait for the confirmed capacity, not
  // merely a successful checkout redirect or the old subscription.
  useEffect(() => {
    if (
      !confirmation ||
      !allowManage ||
      freeCount === undefined ||
      workspaceRevision !== revision
    )
      return;
    const controller = new AbortController();
    const { signal } = controller;
    const app = useAppStore.getState();
    const check = async () => {
      const sessionId =
        "sessionId" in confirmation ? confirmation.sessionId : undefined;
      if (sessionId) {
        const { status } =
          await subscriptionServiceClientConnect.verifyCheckoutSession(
            { sessionId },
            {
              signal,
              contextValues: createContextValues().set(
                ignoredCodesContextKey,
                staleCheckoutCodes
              ),
            }
          );
        if (
          signal.aborted ||
          useAppStore.getState().workspaceRevision !== revision
        )
          return;
        if (status === "open" || status === "expired") {
          clearCheckoutSession(sessionId);
          setConfirmation(undefined);
          return;
        }
        if (status !== "complete") {
          setFailed(true);
          return;
        }
      }
      const confirmed = await app.pollSubscriptionUntil(
        (sub) => {
          if (sub.plan !== PlanType.CLOUD) return false;
          const total = sub.entitlements?.maximumSeatCount;
          if ("sessionId" in confirmation) {
            return !!sub.etag && total !== undefined && total > freeCount;
          }
          if (total !== confirmation.seats) return false;
          return total === freeCount ? !sub.etag : !!sub.etag;
        },
        { signal }
      );
      if (
        signal.aborted ||
        useAppStore.getState().workspaceRevision !== revision
      )
        return;
      if (!confirmed) {
        setFailed(true);
        return;
      }
      if (sessionId) clearCheckoutSession(sessionId);
      setConfirmation(undefined);
    };
    void check().catch((error) => {
      if (
        signal.aborted ||
        revision !== useAppStore.getState().workspaceRevision
      )
        return;
      if (
        "sessionId" in confirmation &&
        staleCheckoutCodes.includes(ConnectError.from(error).code)
      ) {
        return reload("current", signal);
      }
      setFailed(true);
    });
    return () => controller.abort();
  }, [
    allowManage,
    confirmation,
    freeCount,
    reload,
    revision,
    workspaceRevision,
    attempt,
  ]);

  if (!entitlements || revision !== workspaceRevision) return null;
  return (
    <section className="mt-6 grid w-full max-w-5xl overflow-hidden rounded-sm border border-block-border bg-background lg:grid-cols-2">
      <div className="min-w-0 p-4 sm:p-6">
        <h2 className="flex items-center gap-2 text-lg font-semibold text-main">
          <Cloud className="size-5 text-accent" />
          {t("subscription.plan.cloud.title")}
        </h2>
        {freeCount !== undefined && (
          <p className="mt-2 text-sm text-control-light">
            {t("subscription.purchase.cloud.included", {
              users: freeCount,
              instances: entitlements.maximumInstanceCount,
            })}
          </p>
        )}
        <ul className="mt-4 grid gap-2 text-sm text-main">
          {highlights
            .filter((f) => entitlements.features.includes(f))
            .map((f) => (
              <li key={f} className="flex items-start gap-2">
                <Check className="mt-0.5 size-4 shrink-0 text-success" />
                {t(`dynamic.subscription.features.${PlanFeature[f]}.title`)}
              </li>
            ))}
        </ul>
      </div>
      <div className="min-w-0 border-t border-block-border p-4 sm:p-6 lg:border-t-0 lg:border-l">
        {failed ? (
          <Alert
            variant="warning"
            title={
              confirmation
                ? t("subscription.purchase.cloud.unconfirmed")
                : t("subscription.load-failed")
            }
            actions={
              <AlertActions>
                <AlertRetryButton
                  disabled={refreshing}
                  aria-busy={refreshing}
                  onClick={() =>
                    reload(confirmation ? "confirmation" : "current")
                  }
                >
                  {t("common.retry")}
                </AlertRetryButton>
                {confirmation && (
                  <Button
                    size="sm"
                    appearance="outline"
                    disabled={refreshing}
                    onClick={() => reload("current")}
                  >
                    {t("subscription.purchase.cloud.view-current")}
                  </Button>
                )}
              </AlertActions>
            }
          />
        ) : confirmation || !billing || billing.etag !== etag ? (
          <div
            role="status"
            className="flex items-center gap-2 text-sm text-control-light"
          >
            <Loader2 className="size-4 motion-safe:animate-spin" />
            {confirmation
              ? t("subscription.purchase.cloud.confirming")
              : t("common.loading")}
          </div>
        ) : (
          <CloudSeatEditor
            key={`${etag}:${entitlements.maximumSeatCount}:${allowManage}`}
            billing={billing}
            allowManage={allowManage}
            currentSeats={entitlements.maximumSeatCount}
            onConfirm={setConfirmation}
          />
        )}
      </div>
    </section>
  );
}

function clearCheckoutSession(sessionId: string) {
  const url = new URL(window.location.href);
  if (url.searchParams.get("session_id") !== sessionId) return;
  url.searchParams.delete("session_id");
  window.history.replaceState(window.history.state, "", url);
}

function CloudSeatEditor({
  billing: { etag, additional, payment },
  allowManage,
  currentSeats,
  onConfirm,
}: {
  billing: Billing;
  allowManage: boolean;
  currentSeats: number;
  onConfirm: (change: Confirmation) => void;
}) {
  const { t, i18n } = useTranslation();
  const { freeCount, minimumCount, maximumCount, unitPrice } = additional;
  const [extra, setExtra] = useState<number | null>(currentSeats - freeCount);
  const [accepted, setAccepted] = useState(false);
  const [showCancel, setShowCancel] = useState(false);
  const [busy, setBusy] = useState(false);
  const [refreshRequired, setRefreshRequired] = useState(false);
  const seatsId = useId();
  const request = useRef<AbortController | undefined>(undefined);
  useEffect(() => () => request.current?.abort(), []);
  const managed = !!etag;
  const paused = allowManage && managed && currentSeats <= freeCount;
  const editable = allowManage && !paused && !payment?.cancelAtPeriodEnd;
  const seats = (extra ?? 0) + freeCount;
  const min = managed ? minimumCount - freeCount : 0;
  const max = (maximumCount < 0 ? 2 ** 31 - 1 : maximumCount) - freeCount;
  const canSubmit =
    editable &&
    seats !== currentSeats &&
    (accepted || managed) &&
    seats >= minimumCount &&
    Number.isInteger(extra) &&
    seats - freeCount <= max;
  const money = (cents: number, currency = "USD") =>
    new Intl.NumberFormat(i18n.language, {
      style: "currency",
      currency: currency || "USD",
      minimumFractionDigits: 0,
      maximumFractionDigits: 2,
    }).format(cents / 100);

  const submit = async (cancel?: { feedback: string; comment: string }) => {
    if (
      request.current ||
      !allowManage ||
      refreshRequired ||
      (cancel ? !managed : !canSubmit)
    )
      return;
    const app = useAppStore.getState();
    const controller = new AbortController();
    request.current = controller;
    const current = () =>
      !controller.signal.aborted &&
      useAppStore.getState().workspaceRevision === app.workspaceRevision;
    setBusy(true);
    let redirecting = false;
    try {
      if (cancel) {
        await subscriptionServiceClientConnect.cancelPurchase({
          ...cancel,
          etag,
        });
        if (current()) onConfirm({ seats: freeCount });
      } else if (managed) {
        await app.updatePurchase(
          PlanType.CLOUD,
          BillingInterval.MONTH,
          seats,
          etag
        );
        if (current()) onConfirm({ seats });
      } else {
        const url = await app.createPurchase(
          PlanType.CLOUD,
          BillingInterval.MONTH,
          seats
        );
        if (!current()) return;
        if (url) {
          window.location.assign(url);
          redirecting = true;
        } else {
          onConfirm({ seats });
        }
      }
    } catch {
      if (current()) setRefreshRequired(true);
    } finally {
      if (!redirecting) {
        request.current = undefined;
        if (current()) setBusy(false);
      }
    }
  };

  return (
    <div className="flex min-w-0 flex-col gap-4 text-sm text-main">
      {paused ? (
        <Alert
          variant="warning"
          description={t("subscription.purchase.cloud.paused")}
        />
      ) : (
        <>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <label className="font-medium" htmlFor={seatsId}>
                {t("subscription.purchase.cloud.additional")}
              </label>
              <p className="mt-1 text-control-light">
                {money(unitPrice)}{" "}
                {t("subscription.purchase.per-user-per-month")}
              </p>
            </div>
            {editable ? (
              <div className="flex items-center gap-2">
                <IconButton
                  icon={Minus}
                  size="md"
                  appearance="outline"
                  aria-label={t("common.remove")}
                  disabled={busy || (extra ?? min) <= min}
                  onClick={() => setExtra((extra ?? min) - 1)}
                />
                <NumberInput
                  id={seatsId}
                  className="w-20"
                  inputClassName="text-center tabular-nums"
                  value={extra}
                  min={min}
                  max={max}
                  step={1}
                  disabled={busy}
                  onValueChange={setExtra}
                />
                <IconButton
                  icon={Plus}
                  size="md"
                  appearance="outline"
                  aria-label={t("common.add")}
                  disabled={busy || (extra ?? min) >= max}
                  onClick={() => setExtra((extra ?? min) + 1)}
                />
              </div>
            ) : (
              <span>{extra}</span>
            )}
          </div>
          <dl className="flex flex-col gap-3 border-t border-block-border pt-4">
            <div className="flex flex-wrap justify-between gap-2">
              <dt>{t("subscription.purchase.cloud.total-users")}</dt>
              <dd className="tabular-nums">{seats}</dd>
            </div>
            <div className="flex flex-wrap items-baseline justify-between gap-2 font-semibold">
              <dt>{t("subscription.purchase.cloud.monthly")}</dt>
              <dd className="text-xl tabular-nums" aria-live="polite">
                {money(unitPrice * (extra ?? 0))}
              </dd>
            </div>
          </dl>
        </>
      )}
      {refreshRequired ? (
        <Alert
          variant="error"
          description={t("subscription.purchase.cloud.refresh")}
          actions={
            <AlertActions>
              <AlertRetryButton
                disabled={busy}
                onClick={async () => {
                  setBusy(true);
                  const result = await useAppStore
                    .getState()
                    .refreshSubscription();
                  setRefreshRequired(!result);
                  setBusy(false);
                }}
              >
                {t("common.refresh")}
              </AlertRetryButton>
            </AlertActions>
          }
        />
      ) : (
        editable && (
          <>
            {managed ? (
              <p className="text-control-light">
                {t("subscription.purchase.cloud.proration")}
              </p>
            ) : (
              <label className="flex items-start gap-2 text-control-light">
                <Checkbox
                  className="mt-0.5"
                  checked={accepted}
                  disabled={busy}
                  onCheckedChange={setAccepted}
                />
                <span>
                  {t("subscription.purchase.accept-terms-prefix")}{" "}
                  <a
                    className="text-accent hover:underline"
                    href="https://www.bytebase.com/legal/terms"
                    target="_blank"
                    rel="noopener noreferrer"
                  >
                    {t("subscription.purchase.terms-of-service")}
                  </a>{" "}
                  {t("subscription.purchase.and")}{" "}
                  <a
                    className="text-accent hover:underline"
                    href="https://www.bytebase.com/privacy"
                    target="_blank"
                    rel="noopener noreferrer"
                  >
                    {t("subscription.purchase.privacy-policy")}
                  </a>
                </span>
              </label>
            )}
            <Button
              className="w-full"
              disabled={busy || !canSubmit}
              onClick={() => void submit()}
            >
              {busy && <Loader2 className="size-4 motion-safe:animate-spin" />}
              {managed
                ? t("subscription.purchase.update")
                : t("subscription.purchase.cloud.checkout")}
            </Button>
          </>
        )
      )}
      {allowManage && payment && (
        <div className="flex flex-col gap-2 border-t border-block-border pt-4">
          <h3 className="font-semibold">
            {t("subscription.purchase.payment-info")}
          </h3>
          {payment.totalPrice && payment.periodStart && payment.periodEnd && (
            <div className="flex flex-wrap justify-between gap-2">
              <span className="text-control-light">
                {payment.periodStart} - {payment.periodEnd}
              </span>
              <span>{money(Number(payment.totalPrice), payment.currency)}</span>
            </div>
          )}
          {payment.nextPeriodPrice && (
            <div className="flex flex-wrap justify-between gap-2">
              <span className="text-control-light">
                {t("subscription.purchase.next-period-price")}
              </span>
              <span>
                {money(Number(payment.nextPeriodPrice), payment.currency)}
              </span>
            </div>
          )}
          {payment.cancelAtPeriodEnd && (
            <Alert
              variant="warning"
              description={t("subscription.purchase.cancel-pending", {
                date: payment.periodEnd,
              })}
            />
          )}
          <div className="flex flex-wrap items-center justify-between gap-2">
            {payment.invoiceUrl && (
              <a
                className="inline-flex items-center gap-2 text-accent hover:underline"
                href={payment.invoiceUrl}
                target="_blank"
                rel="noopener noreferrer"
              >
                {t("subscription.purchase.manage-invoices")}
                <ExternalLink className="size-4" />
              </a>
            )}
            {!payment.cancelAtPeriodEnd && (
              <Button
                appearance="secondary"
                variant="destructive"
                size="sm"
                disabled={busy || refreshRequired}
                onClick={() => setShowCancel(true)}
              >
                {t("subscription.purchase.cancel")}
              </Button>
            )}
          </div>
          <CancelSubscriptionDialog
            open={showCancel}
            onOpenChange={setShowCancel}
            description={t("subscription.purchase.cloud.cancel", {
              users: freeCount,
            })}
            onConfirm={(feedback, comment) => submit({ feedback, comment })}
          />
        </div>
      )}
    </div>
  );
}
