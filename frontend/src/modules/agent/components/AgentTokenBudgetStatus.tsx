import { useId, useState } from "react";
import { useTranslation } from "react-i18next";
import { Alert, AlertActions } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  FormControlGroup,
  FormControlRow,
  FormError,
  FormLabel,
} from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { getRunTokenBudget } from "../logic/tokenBudget";
import { formatTokenLimit, parseTokenLimit } from "../logic/tokenLimit";
import type { AgentChat } from "../logic/types";
import { AgentActionGroup } from "./AgentActionGroup";
import { AgentErrorDetails } from "./AgentErrorDetails";
import { AgentPrimaryAction } from "./AgentPrimaryAction";
import {
  AgentPopover,
  AgentPopoverContent,
  AgentPopoverTitle,
  AgentPopoverTrigger,
} from "./ui/AgentPopover";

const formatter = new Intl.NumberFormat();

// Expanded diagnostics can leave either the failure or its controls offscreen.
function revealFailedAction(element: HTMLElement | null) {
  element?.scrollIntoView?.({ block: "nearest" });
}

interface AgentTokenBudgetStatusProps {
  chat: AgentChat | null;
  onIncreaseLimit: (value: number) => Promise<boolean | void>;
  onResume: () => Promise<boolean | void> | boolean | void;
  onEndRun: () => Promise<void> | void;
  disabled?: boolean;
  remoteBusy?: boolean;
  canResume?: boolean;
  pendingAttemptId?: string;
  error?: string | null;
}

export function AgentTokenBudgetStatus(props: AgentTokenBudgetStatusProps) {
  return (
    <TokenBudgetStatus
      key={`${props.chat?.id}-${props.chat?.runBudget?.runId}`}
      {...props}
    />
  );
}

function TokenBudgetStatus({
  chat,
  onIncreaseLimit,
  onResume,
  onEndRun,
  disabled = false,
  remoteBusy = false,
  canResume = true,
  pendingAttemptId,
  error,
}: AgentTokenBudgetStatusProps) {
  const { t } = useTranslation();
  const id = useId();
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState("");
  const [pending, setPending] = useState(false);
  const [failed, setFailed] = useState(false);
  const projection = chat
    ? getRunTokenBudget(chat, pendingAttemptId)
    : undefined;
  if (!chat) return null;
  const budget = projection?.budget;
  const state = projection?.state ?? "normal";
  const hasUnreportedUsage = projection?.hasUnreportedUsage ?? false;
  if (!budget || remoteBusy) return null;
  const paused = chat.runCheckpoint?.suspension === "token-limit";
  const showRetry = paused && state !== "exhausted";
  const active = chat.status === "running" || chat.status === "awaiting_user";
  const showThreshold = !paused && active && state !== "normal";
  if (!paused && !showThreshold) return null;
  const actionFailed = failed && !open;
  const minimum = Math.max(budget.limit, budget.totalTokensUsed);
  const minimumLimit = formatTokenLimit(
    minimum < Number.MAX_SAFE_INTEGER ? minimum + 1 : Number.MAX_SAFE_INTEGER
  );
  const roundedLimit = (BigInt(minimum) / 1000n + 1n) * 1000n;
  const defaultLimit =
    roundedLimit <= BigInt(Number.MAX_SAFE_INTEGER)
      ? formatTokenLimit(Number(roundedLimit))
      : minimumLimit;
  const parsed = parseTokenLimit(draft);
  const invalid = parsed === null || parsed <= minimum;
  const busy = disabled || pending;
  const canIncrease = (paused && state === "exhausted") || showThreshold;
  const increaseAndResume = paused && canResume;
  const title = paused
    ? t("agent.token-budget.paused")
    : active && state === "exhausted"
      ? t("agent.token-budget.reached")
      : active && state === "warning"
        ? t("agent.token-budget.warning")
        : t("agent.token-budget.partial");
  const used =
    hasUnreportedUsage && budget
      ? t("agent.token-usage.at-least", {
          count: formatter.format(budget.totalTokensUsed),
        })
      : budget
        ? formatter.format(budget.totalTokensUsed)
        : undefined;

  const handleOpenChange = (nextOpen: boolean) => {
    if (pending) return;
    setOpen(nextOpen);
    setFailed(false);
    if (nextOpen) setDraft(defaultLimit);
  };

  const perform = async (
    action: () => Promise<boolean | void> | boolean | void
  ) => {
    if (busy) return;
    setPending(true);
    setFailed(false);
    try {
      const result = await action();
      if (result === false) setFailed(true);
      else setOpen(false);
    } catch {
      setFailed(true);
    } finally {
      setPending(false);
    }
  };

  const actions = (
    <AlertActions
      ref={actionFailed ? revealFailedAction : undefined}
      data-agent-token-budget-actions
    >
      {paused && (
        <Button
          size="sm"
          className="h-auto min-h-7 min-w-0 max-w-full gap-1.5 py-1 whitespace-normal wrap-anywhere"
          appearance="outline"
          disabled={busy}
          onClick={() => void perform(onEndRun)}
        >
          {t("agent.token-budget.end-run")}
        </Button>
      )}
      {(canIncrease || open) && (
        <AgentPopover open={open} onOpenChange={handleOpenChange}>
          <AgentPopoverTrigger
            render={
              <Button
                size="sm"
                className="h-auto min-h-7 min-w-0 max-w-full gap-1.5 py-1 whitespace-normal wrap-anywhere"
                appearance={paused ? "solid" : "outline"}
                disabled={busy}
              />
            }
          >
            {t("agent.token-budget.increase")}
          </AgentPopoverTrigger>
          <AgentPopoverContent className="w-80 max-w-[calc(100vw-2rem)] p-4">
            <div className="flex flex-col gap-4">
              <AgentPopoverTitle className="font-medium">
                {t("agent.token-budget.increase-title")}
              </AgentPopoverTitle>
              <FormControlGroup>
                <FormLabel htmlFor={`${id}-limit`}>
                  {t("agent.token-budget.run-limit")}
                </FormLabel>
                <FormControlRow>
                  <Input
                    id={`${id}-limit`}
                    type="number"
                    inputMode="decimal"
                    min={minimumLimit}
                    max={formatTokenLimit(Number.MAX_SAFE_INTEGER)}
                    step="0.001"
                    required
                    size="md"
                    className="min-w-0"
                    value={draft}
                    disabled={busy}
                    aria-invalid={invalid}
                    aria-describedby={
                      invalid ? `${id}-unit ${id}-error` : `${id}-unit`
                    }
                    onChange={(event) => {
                      setDraft(event.target.value);
                      setFailed(false);
                    }}
                  />
                  <span
                    id={`${id}-unit`}
                    className="shrink-0 text-sm text-control-light"
                  >
                    {t("agent.preferences.thousand-tokens")}
                  </span>
                </FormControlRow>
                {invalid && (
                  <FormError id={`${id}-error`}>
                    {t("agent.token-budget.invalid-limit", {
                      minimum: formatTokenLimit(minimum),
                    })}
                  </FormError>
                )}
              </FormControlGroup>
              {failed && (
                <Alert variant="error">
                  {t("agent.token-budget.action-failed")}
                </Alert>
              )}
              <AgentActionGroup data-agent-token-budget-popover-actions>
                <Button
                  size="md"
                  className="h-auto min-h-9 min-w-0 max-w-full gap-2 py-1.5 whitespace-normal wrap-anywhere"
                  appearance="outline"
                  disabled={pending}
                  onClick={() => handleOpenChange(false)}
                >
                  {t("common.cancel")}
                </Button>
                <Button
                  size="md"
                  className="h-auto min-h-9 min-w-0 max-w-full gap-2 py-1.5 whitespace-normal wrap-anywhere"
                  disabled={busy || invalid}
                  onClick={() => {
                    if (invalid || parsed === null) return;
                    void perform(async () => {
                      const saved = await onIncreaseLimit(parsed);
                      if (saved === false) return false;
                      setOpen(false);
                      if (increaseAndResume) return await onResume();
                    });
                  }}
                >
                  {increaseAndResume
                    ? t("agent.token-budget.increase-and-resume")
                    : t("agent.token-budget.apply")}
                </Button>
              </AgentActionGroup>
            </div>
          </AgentPopoverContent>
        </AgentPopover>
      )}
      {showRetry && (
        <AgentPrimaryAction
          actionKind="retry"
          disabled={busy || !canResume}
          onClick={() => void perform(onResume)}
        >
          {t("agent.retry-last-chat-turn")}
        </AgentPrimaryAction>
      )}
    </AlertActions>
  );

  return (
    <Alert
      variant={
        actionFailed
          ? "error"
          : (paused && !showRetry) || showThreshold
            ? "warning"
            : "info"
      }
      className="min-w-0 shrink-0"
      role="region"
      aria-label={t("agent.token-budget.title")}
      data-agent-token-budget
      actions={actions}
    >
      <div
        className="flex min-w-0 flex-col gap-2"
        data-agent-token-budget-content
      >
        <span role="status" aria-live="polite" aria-atomic="true">
          {title}
        </span>
        <span className="tabular-nums">
          {t("agent.token-budget.usage", {
            used,
            limit: formatter.format(budget.limit),
          })}
        </span>
        <AgentErrorDetails error={error} />
        {hasUnreportedUsage && (paused || showThreshold) && (
          <span>{t("agent.token-budget.partial")}</span>
        )}
        {actionFailed && (
          <span ref={revealFailedAction} role="alert">
            {t("agent.token-budget.action-failed")}
          </span>
        )}
      </div>
    </Alert>
  );
}
