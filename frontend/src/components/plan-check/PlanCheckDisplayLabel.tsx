import {
  CircleAlert,
  CircleCheck,
  CircleDashed,
  CircleSlash,
  CircleX,
  Loader2,
} from "lucide-react";
import { useTranslation } from "react-i18next";
import type { PlanCheckDisplay } from "@/lib/plan/check";
import { cn } from "@/lib/utils";
import { useAppStore } from "@/stores/app";
import { engineNameV1 } from "@/utils/v1/instance";

// The engine named when no database got a SQL review: one engine by name, or
// none when the databases span several or have not loaded.
export function useNotReviewedEngine(targets: string[]): string | undefined {
  const databasesByName = useAppStore((s) => s.databasesByName);
  const engines = new Set(
    targets.map((target) => databasesByName[target]?.instanceResource?.engine)
  );
  if (engines.size !== 1) return undefined;
  const [engine] = engines;
  return engine === undefined ? undefined : engineNameV1(engine) || undefined;
}

// What the Checks row says, as text, for the surfaces that summarize it.
export function usePlanCheckDisplayText(display: PlanCheckDisplay): string {
  const { t } = useTranslation();
  const engine = useNotReviewedEngine(
    display.state === "done" ? display.notReviewed : []
  );
  switch (display.state) {
    case "none":
      return t("plan.overview.no-checks");
    case "running":
      return t("common.running");
    case "stopped":
      return display.error
        ? t("plan.checks.couldnt-run", { error: display.error })
        : t("plan.automated-review.failed");
  }
  if (display.p0 + display.p1 > 0) {
    return (["p0", "p1"] as const)
      .filter((priority) => display[priority] > 0)
      .map((priority) =>
        t("plan.findings.n-priority", {
          count: display[priority],
          priority: priority.toUpperCase(),
        })
      )
      .join(t("plan.findings.separator"));
  }
  if (planCheckUnsupported(display)) {
    return engine
      ? t("plan.checks.sql-review-unavailable-for", { engine })
      : t("plan.checks.sql-review-unavailable");
  }
  return t("plan.automated-review.no-findings");
}

// The review covered no database and found nothing.
export const planCheckUnsupported = (display: PlanCheckDisplay): boolean =>
  display.state === "done" &&
  display.p0 + display.p1 === 0 &&
  display.notReviewed.length > 0 &&
  display.clean.length === 0;

// Red for a P0 or a stopped run, amber for a P1, green when nothing was found.
export function PlanCheckDisplayIcon({
  display,
  className,
}: {
  display: PlanCheckDisplay;
  className?: string;
}) {
  const classes = cn("shrink-0", className);
  switch (display.state) {
    case "none":
      return (
        <CircleDashed className={cn(classes, "text-control-placeholder")} />
      );
    case "running":
      return (
        <Loader2 className={cn(classes, "animate-spin text-control-light")} />
      );
    case "stopped":
      return <CircleX className={cn(classes, "text-error")} />;
  }
  if (display.p0 > 0) {
    return <CircleAlert className={cn(classes, "text-error")} />;
  }
  if (display.p1 > 0) {
    return <CircleAlert className={cn(classes, "text-warning")} />;
  }
  if (planCheckUnsupported(display)) {
    return <CircleSlash className={cn(classes, "text-control-light")} />;
  }
  return <CircleCheck className={cn(classes, "text-success")} />;
}
