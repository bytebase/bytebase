import { type LucideIcon, MoreHorizontal, TriangleAlert } from "lucide-react";
import { useId, useSyncExternalStore } from "react";
import { createPortal } from "react-dom";
import { useTranslation } from "react-i18next";
import type { LoadedSelection } from "@/components/loadedSelection";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { getLayerRoot, LAYER_SURFACE_CLASS } from "@/components/ui/layer";
import { Separator } from "@/components/ui/separator";
import { Tooltip } from "@/components/ui/tooltip";
import { cn } from "@/lib/utils";

export interface SelectionAction {
  /** Stable key for React reconciliation. */
  key: string;
  label: string;
  icon?: LucideIcon;
  onClick: () => void;
  disabled?: boolean;
  /**
   * When `disabled` and this is set, the reason is shown as a tooltip
   * on hover/focus.
   */
  disabledReason?: string;
  /** When true, the action is omitted from the bar entirely. */
  hidden?: boolean;
  /**
   * Visual tone. "destructive" applies a red-text/border override on top
   * of the outline variant. Default: "neutral".
   */
  tone?: "neutral" | "destructive";
}

export type SelectionActionBarProps = (
  | { pageSelection: LoadedSelection; allSelected?: never }
  | { pageSelection?: never; allSelected: boolean }
) & {
  /** Number of selected items. The bar renders only when count > 0. */
  count: number;
  /**
   * Pre-formatted label (e.g. "2 selected", "3 databases selected").
   * The call site owns i18n + pluralization.
   */
  label: string;
  /**
   * Toggles between "select every visible item" and "clear selection".
   * Called by the leading checkbox.
   */
  onToggleSelectAll: () => void;
  /** A shared prerequisite blocking every visible action, not a busy state. */
  blockedReason?: string;
  /** Declarative actions. Rendered in order. Hidden actions are omitted. */
  actions?: SelectionAction[];
  /**
   * Override the default responsive cap (1 / 3 / 5 by viewport).
   * Useful when a call site has only 1–2 actions and never wants a
   * More menu — set this to a high number like 99.
   */
  maxVisibleActions?: number;
  /** Renders the bar even when `count` is 0. */
  forceVisible?: boolean;
  /** `viewport` stays below the dashboard scroller; `container` anchors to its parent. */
  placement?: "viewport" | "container";
  /** Hide the selected-count label for narrow containers. */
  hideLabel?: boolean;
  /** Compact spacing for constrained surfaces. */
  density?: "default" | "compact";
};

const MQ_SM = "(min-width: 640px)";
const MQ_LG = "(min-width: 1024px)";

function subscribeMatchMedia(query: string) {
  return (cb: () => void) => {
    if (typeof window === "undefined") return () => {};
    const mql = window.matchMedia(query);
    mql.addEventListener("change", cb);
    return () => mql.removeEventListener("change", cb);
  };
}

function matchesMediaQuery(query: string): boolean {
  if (typeof window === "undefined") return true;
  return window.matchMedia(query).matches;
}

function useSelectionMaxVisible(): number {
  const isLg = useSyncExternalStore(
    subscribeMatchMedia(MQ_LG),
    () => matchesMediaQuery(MQ_LG),
    () => true
  );
  const isSm = useSyncExternalStore(
    subscribeMatchMedia(MQ_SM),
    () => matchesMediaQuery(MQ_SM),
    () => true
  );
  if (isLg) return 5;
  if (isSm) return 3;
  return 1;
}

const DESTRUCTIVE_TONE_CLASS =
  "border-error text-error hover:bg-error/10 hover:text-error focus-visible:ring-error";

export function SelectionActionBar({
  count,
  label,
  allSelected,
  pageSelection,
  onToggleSelectAll,
  blockedReason,
  actions,
  maxVisibleActions,
  forceVisible = false,
  placement = "viewport",
  hideLabel = false,
  density = "default",
}: SelectionActionBarProps) {
  const { t } = useTranslation();
  const warningId = useId();
  const defaultMaxVisible = useSelectionMaxVisible();
  const maxVisible = maxVisibleActions ?? defaultMaxVisible;
  const visible = count > 0 || forceVisible;
  if (!visible) return null;

  const visibleActions = (actions ?? []).filter((a) => !a.hidden);
  const inlineActions = visibleActions.slice(0, maxVisible);
  const overflowActions = visibleActions.slice(maxVisible);
  const compact = density === "compact";
  const checkboxState =
    pageSelection?.checked ??
    (count > 0 ? allSelected || "indeterminate" : false);
  const showLabel = !hideLabel;
  const outsideCount = count - (pageSelection?.selectedCount ?? count);
  const showScope =
    pageSelection &&
    (outsideCount > 0 ||
      pageSelection.selectedCount !== pageSelection.loadedCount);
  const scope = pageSelection
    ? t("list.select-loaded", { n: pageSelection.eligibleCount })
    : undefined;
  const showSeparator =
    showLabel && (inlineActions.length > 0 || overflowActions.length > 0);
  const warning =
    pageSelection &&
    showSeparator &&
    visibleActions.every((action) => action.disabled)
      ? blockedReason
      : undefined;
  const describedBy = warning ? warningId : undefined;
  const checkbox = (
    <Checkbox
      aria-label={scope ?? (hideLabel ? label : t("common.select-all"))}
      title={scope}
      disabled={pageSelection?.disabled}
      checked={checkboxState}
      onCheckedChange={() => {
        // Clearing the last selection unmounts the focused bar.
        if (
          pageSelection?.checked === true &&
          outsideCount === 0 &&
          !forceVisible &&
          document.activeElement?.matches(":focus-visible")
        ) {
          document
            .querySelector<HTMLElement>(
              '#bb-layout-main [data-list-selection]:not([aria-disabled="true"])'
            )
            ?.focus();
        }
        onToggleSelectAll();
      }}
    />
  );

  const slot =
    placement === "viewport"
      ? document.getElementById("bb-layout-selection")
      : null;
  const placementClass =
    placement === "container"
      ? "absolute right-2 bottom-3 left-2 z-10 max-w-none"
      : slot
        ? "mx-auto w-max max-w-full"
        : cn(
            "fixed bottom-6 left-1/2 w-max max-w-[calc(100vw-2rem)] -translate-x-1/2",
            LAYER_SURFACE_CLASS
          );
  const pageRowSpacing = "gap-x-2 px-3 sm:gap-x-4 sm:px-5";
  const actionRow = (
    <div
      className={cn(
        "items-center justify-center",
        pageSelection && showSeparator
          ? "grid grid-cols-[auto_1fr_auto_auto]"
          : "flex",
        placement === "container" ? "flex-wrap" : "flex-nowrap",
        compact ? "gap-x-1.5 gap-y-1 px-2 py-1.5" : "gap-x-3 px-4 py-2",
        pageSelection && pageRowSpacing
      )}
    >
      {hideLabel ? <Tooltip content={label}>{checkbox}</Tooltip> : checkbox}
      {showLabel && pageSelection ? (
        <span
          role="status"
          className="min-w-min flex grow flex-col text-sm font-medium text-control wrap-break-word"
        >
          {/* Keep the separator in the gap so it disappears when the scope wraps. */}
          <span className="flex flex-wrap items-baseline gap-x-4 overflow-hidden">
            <span className="sm:whitespace-nowrap">{label}</span>
            {showScope && (
              <span className="relative font-normal text-control-light before:absolute before:-left-3 before:w-2 before:text-center before:content-['\00b7']">
                {outsideCount > 0
                  ? t("list.outside-results", { n: outsideCount })
                  : pageSelection.eligibleCount !== pageSelection.loadedCount
                    ? t("list.eligible-loaded", {
                        n: pageSelection.eligibleCount,
                        total: pageSelection.loadedCount,
                      })
                    : t("list.loaded", { n: pageSelection.loadedCount })}
              </span>
            )}
          </span>
        </span>
      ) : (
        showLabel && (
          <span className="shrink-0 text-sm font-medium text-control whitespace-nowrap">
            {label}
          </span>
        )
      )}
      {showSeparator && (
        <Separator orientation="vertical" className="h-5 shrink-0" />
      )}
      {/* Actions cluster — inline buttons + optional trailing More dropdown. */}
      <div
        className={cn(
          "flex min-w-0 items-center",
          placement === "container"
            ? "max-w-full flex-wrap justify-center"
            : pageSelection
              ? "max-sm:gap-x-2"
              : "shrink-0",
          compact ? "gap-x-1.5 gap-y-1" : "gap-x-3"
        )}
      >
        {inlineActions.map((action) => {
          const Icon = action.icon;
          const button = (
            <Button
              appearance="outline"
              size={compact ? "xs" : "sm"}
              disabled={action.disabled}
              aria-describedby={describedBy}
              onClick={action.onClick}
              className={cn(
                "min-w-0 max-w-full",
                pageSelection && "h-auto min-h-7 py-1 whitespace-normal",
                action.tone === "destructive" && DESTRUCTIVE_TONE_CLASS
              )}
            >
              {Icon && (
                <Icon
                  className={cn(
                    compact ? "size-3.5" : "size-4",
                    pageSelection && "max-sm:hidden"
                  )}
                  aria-hidden
                />
              )}
              <span
                className={pageSelection ? "min-w-0 wrap-anywhere" : "truncate"}
              >
                {action.label}
              </span>
            </Button>
          );
          if (!warning && action.disabled && action.disabledReason) {
            return (
              <Tooltip key={action.key} content={action.disabledReason}>
                {button}
              </Tooltip>
            );
          }
          return (
            <div key={action.key} className="min-w-0 max-w-full">
              {button}
            </div>
          );
        })}
        {overflowActions.length > 0 && (
          <DropdownMenu>
            <DropdownMenuTrigger
              render={
                <Button
                  appearance="outline"
                  size={compact ? "xs" : "sm"}
                  className="shrink-0"
                  aria-label={t("common.more")}
                  aria-describedby={describedBy}
                >
                  <MoreHorizontal
                    className={cn(compact ? "size-3.5" : "size-4")}
                    aria-hidden
                  />
                </Button>
              }
            />
            <DropdownMenuContent align="end">
              {overflowActions.map((action) => {
                const Icon = action.icon;
                const item = (
                  <DropdownMenuItem
                    key={action.key}
                    disabled={action.disabled}
                    aria-describedby={describedBy}
                    onClick={action.onClick}
                    className={cn(
                      action.tone === "destructive" &&
                        "text-error data-highlighted:bg-error/10 data-highlighted:text-error"
                    )}
                  >
                    {Icon && <Icon className="size-4" aria-hidden />}
                    {action.label}
                  </DropdownMenuItem>
                );
                if (!warning && action.disabled && action.disabledReason) {
                  return (
                    <Tooltip key={action.key} content={action.disabledReason}>
                      <div>{item}</div>
                    </Tooltip>
                  );
                }
                return item;
              })}
            </DropdownMenuContent>
          </DropdownMenu>
        )}
      </div>
    </div>
  );
  const bar = (
    <div
      role="group"
      aria-label={label}
      className={cn(
        placementClass,
        "rounded-lg bg-background border border-control-border",
        pageSelection && "sm:min-w-[min(28rem,100%)] max-sm:w-full",
        warning && "overflow-hidden"
      )}
    >
      {actionRow}
      {warning && (
        <div
          id={warningId}
          role="status"
          className={cn(
            "flex items-start border-t border-control-border bg-warning/5 py-2 text-xs text-main",
            pageRowSpacing
          )}
        >
          <TriangleAlert className="size-4 shrink-0 text-warning" aria-hidden />
          <span className="wrap-anywhere">{warning}</span>
        </div>
      )}
    </div>
  );

  return placement === "viewport"
    ? createPortal(bar, slot ?? getLayerRoot("overlay"))
    : bar;
}
