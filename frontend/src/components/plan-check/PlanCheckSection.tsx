import {
  CheckCircle,
  ChevronRight,
  CircleCheck,
  CircleSlash,
  CircleX,
  Loader2,
  Play,
} from "lucide-react";
import { type ReactNode, useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { DatabaseTargetDisplay } from "@/components/DatabaseTargetDisplay";
import { HumanizeTs } from "@/components/HumanizeTs";
import { LevelPriorityBadge } from "@/components/sql-review/LevelPriorityBadge";
import { Button } from "@/components/ui/button";
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from "@/components/ui/collapsible";
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import {
  getFilteredResultGroups,
  getPlanCheckDisplay,
  type PlanCheckDisplay,
} from "@/lib/plan/check";
import { cn } from "@/lib/utils";
import {
  getRuleLocalization,
  getTimeForPbTimestampProtoEs,
  ruleTemplateMapV2,
  ruleTypeToString,
} from "@/types";
import {
  type PlanCheckRun,
  type PlanCheckRun_Result,
  PlanCheckRun_Status,
} from "@/types/proto-es/v1/plan_service_pb";
import { SQLReviewRule_Type } from "@/types/proto-es/v1/review_config_service_pb";
import { Advice_Level } from "@/types/proto-es/v1/sql_service_pb";
import {
  planCheckUnsupported,
  useNotReviewedEngine,
} from "./PlanCheckDisplayLabel";

const PAGE_SIZE = 10;

interface PlanCheckSectionProps {
  title?: string;
  planCheckRuns: PlanCheckRun[];
  // What the row shows when the runs alone cannot say, such as the plan's
  // status counts before its run loads. Computed from planCheckRuns otherwise.
  display?: PlanCheckDisplay;
  canRun: boolean;
  isRunning: boolean;
  runDisabled?: boolean;
  onRun: () => void | Promise<void>;
  // Called when the drawer opens. The parent owns the refreshed runs and feeds
  // them back through planCheckRuns; the callback result itself is ignored.
  onRefreshOnOpen?: () => Promise<unknown>;
  renderTarget?: (target: string) => ReactNode;
  renderResultAction?: (result: PlanCheckRun_Result) => ReactNode;
  // If true, FAILED and CANCELED runs without error results render as a
  // synthetic error group. Used by plan-detail regular checks.
  includeRunFailure?: boolean;
  // Section heading style; defaults to uppercase.
  headingClassName?: string;
}

export function PlanCheckSection({
  title,
  planCheckRuns,
  display: displayOverride,
  canRun,
  isRunning,
  runDisabled,
  onRun,
  onRefreshOnOpen,
  renderTarget,
  renderResultAction,
  includeRunFailure = false,
  headingClassName = "text-xs font-medium text-control uppercase",
}: PlanCheckSectionProps) {
  const { t } = useTranslation();
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [drawerStatus, setDrawerStatus] = useState<Advice_Level>();

  const display = useMemo(
    () => displayOverride ?? getPlanCheckDisplay(planCheckRuns),
    [displayOverride, planCheckRuns]
  );
  const openDrawer = (status?: Advice_Level) => {
    setDrawerStatus(status);
    setDrawerOpen(true);
  };

  return (
    <div className="flex flex-col gap-y-1">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className={headingClassName}>{title ?? t("plan.checks.self")}</h3>
        {canRun && (
          <Button
            disabled={isRunning || runDisabled}
            onClick={() => void onRun()}
            size="xs"
            appearance="outline"
          >
            <Play className="h-3.5 w-3.5" />
            {t("plan.run")}
          </Button>
        )}
      </div>

      <div
        className="flex min-h-6 min-w-0 flex-wrap items-center gap-x-3 gap-y-1 text-sm text-control"
        data-testid="plan-check-row"
      >
        <PlanCheckRow display={display} onOpen={openDrawer} />
      </div>

      <PlanCheckResultsDrawer
        includeRunFailure={includeRunFailure}
        initialStatus={drawerStatus}
        onOpenChange={setDrawerOpen}
        onRefreshOnOpen={onRefreshOnOpen}
        open={drawerOpen}
        planCheckRuns={planCheckRuns}
        renderTarget={renderTarget}
        renderResultAction={renderResultAction}
      />
    </div>
  );
}

function PlanCheckRow({
  display,
  onOpen,
}: {
  display: PlanCheckDisplay;
  onOpen: (status?: Advice_Level) => void;
}) {
  const { t } = useTranslation();
  const notReviewed = display.state === "done" ? display.notReviewed : [];
  const engine = useNotReviewedEngine(notReviewed);

  if (display.state === "none") {
    return (
      <span className="text-control-placeholder">
        {t("plan.overview.no-checks")}
      </span>
    );
  }
  if (display.state === "running") {
    return (
      <span className="flex items-center gap-x-1.5">
        <Loader2 className="size-4 animate-spin text-control-light" />
        {t("common.running")}
      </span>
    );
  }
  if (display.state === "stopped") {
    return (
      <RowLink onClick={() => onOpen()}>
        <CircleX className="size-4 shrink-0 text-error" />
        <span className="truncate">
          {display.error
            ? t("plan.checks.couldnt-run", { error: display.error })
            : t("plan.automated-review.failed")}
        </span>
      </RowLink>
    );
  }
  if (display.p0 + display.p1 > 0) {
    return (
      <>
        {display.p0 > 0 && (
          <PriorityLink
            count={display.p0}
            level="error"
            onClick={() => onOpen(Advice_Level.ERROR)}
          />
        )}
        {display.p1 > 0 && (
          <PriorityLink
            count={display.p1}
            level="warning"
            onClick={() => onOpen(Advice_Level.WARNING)}
          />
        )}
      </>
    );
  }
  if (planCheckUnsupported(display)) {
    return (
      <RowLink onClick={() => onOpen()}>
        <CircleSlash className="size-4 shrink-0 text-control-light" />
        {engine
          ? t("plan.checks.sql-review-unavailable-for", { engine })
          : t("plan.checks.sql-review-unavailable")}
      </RowLink>
    );
  }
  return (
    <RowLink onClick={() => onOpen()}>
      <CircleCheck className="size-4 shrink-0 text-success" />
      {t("plan.automated-review.no-findings")}
    </RowLink>
  );
}

function RowLink({
  children,
  onClick,
}: {
  children: ReactNode;
  onClick: () => void;
}) {
  return (
    <Button
      appearance="secondary"
      className="group h-auto max-w-full min-w-0 justify-start gap-x-1.5 p-0 text-left font-normal text-control hover:bg-transparent"
      onClick={onClick}
      size="xs"
      type="button"
    >
      <span className="contents underline-offset-2 group-hover:underline">
        {children}
      </span>
    </Button>
  );
}

function PriorityLink({
  count,
  level,
  onClick,
}: {
  count: number;
  level: "error" | "warning";
  onClick: () => void;
}) {
  return (
    <Button
      appearance="secondary"
      className="group h-auto gap-x-1 p-0 font-normal hover:bg-transparent"
      onClick={onClick}
      size="xs"
      type="button"
    >
      <LevelPriorityBadge level={level} />
      <span className="text-sm text-control tabular-nums underline-offset-2 group-hover:underline">
        {count}
      </span>
    </Button>
  );
}

interface PlanCheckResultsDrawerProps {
  open: boolean;
  onOpenChange: (next: boolean) => void;
  planCheckRuns: PlanCheckRun[];
  onRefreshOnOpen?: () => Promise<unknown>;
  includeRunFailure?: boolean;
  renderTarget?: (target: string) => ReactNode;
  renderResultAction?: (result: PlanCheckRun_Result) => ReactNode;
  // The level the drawer shows when it opens; every level when unset.
  initialStatus?: Advice_Level;
}

const defaultRenderTarget = (target: string) => (
  <DatabaseTargetDisplay showEnvironment target={target} />
);

// The findings by database. Databases without findings fold into one line,
// databases the SQL review skipped into another.
export function PlanCheckResultsDrawer({
  open,
  onOpenChange,
  planCheckRuns,
  onRefreshOnOpen,
  includeRunFailure = false,
  renderTarget = defaultRenderTarget,
  renderResultAction,
  initialStatus,
}: PlanCheckResultsDrawerProps) {
  const { t } = useTranslation();
  const [selectedStatus, setSelectedStatus] = useState<
    Advice_Level | undefined
  >(undefined);
  const [displayCount, setDisplayCount] = useState(PAGE_SIZE);
  const [isRefreshing, setIsRefreshing] = useState(false);

  useEffect(() => {
    if (!open) return;
    setSelectedStatus(initialStatus);
    setDisplayCount(PAGE_SIZE);
    if (!onRefreshOnOpen) return;
    let canceled = false;
    const refresh = async () => {
      try {
        setIsRefreshing(true);
        await onRefreshOnOpen();
      } finally {
        if (!canceled) setIsRefreshing(false);
      }
    };
    void refresh();
    return () => {
      canceled = true;
    };
  }, [open, onRefreshOnOpen, initialStatus]);

  useEffect(() => {
    setDisplayCount(PAGE_SIZE);
  }, [selectedStatus]);

  const display = useMemo(
    () => getPlanCheckDisplay(planCheckRuns),
    [planCheckRuns]
  );
  const stoppedResults = useMemo(
    () =>
      getFilteredResultGroups({
        includeRunFailure,
        planCheckRuns: planCheckRuns.filter(
          (run) =>
            run.status === PlanCheckRun_Status.FAILED ||
            run.status === PlanCheckRun_Status.CANCELED
        ),
        runCanceledContent: t("common.canceled"),
        runCanceledTitle: t("common.canceled"),
        runFailureContent: t("common.failed"),
        runFailureTitle: t("common.failed"),
      }).flatMap((group) => group.results),
    [includeRunFailure, planCheckRuns, t]
  );
  const done = display.state === "done" ? display : undefined;
  // The level filter shows only while both levels are present; a refresh that
  // removes one also drops the filter, so no finding is hidden.
  const filterStatus =
    done && done.p0 > 0 && done.p1 > 0 ? selectedStatus : undefined;
  const databases = (done?.findings ?? [])
    .map(({ target, results }) => ({
      target,
      results: results.filter(
        (result) => filterStatus === undefined || result.status === filterStatus
      ),
    }))
    .filter(({ results }) => results.length > 0);
  const displayedDatabases = databases.slice(0, displayCount);
  const remainingCount = Math.max(databases.length - displayCount, 0);
  const databaseCount =
    (done?.findings.length ?? 0) +
    (done?.clean.length ?? 0) +
    (done?.notReviewed.length ?? 0);
  const foldOpen = (done?.findings.length ?? 0) === 0 && databaseCount <= 3;
  const time = planCheckRuns[0]?.createTime;
  const isEmpty = stoppedResults.length === 0 && databaseCount === 0 && !time;

  const card = (result: PlanCheckRun_Result, key: string) => (
    <PlanCheckResultCard
      action={renderResultAction?.(result)}
      key={key}
      result={result}
    />
  );

  return (
    <Sheet onOpenChange={onOpenChange} open={open}>
      <SheetContent width="wide">
        <SheetHeader>
          <SheetTitle>{t("plan.navigator.checks")}</SheetTitle>
        </SheetHeader>
        <SheetBody className="gap-y-4">
          {time && (
            <HumanizeTs
              className="text-sm text-control-light"
              tsMs={getTimeForPbTimestampProtoEs(time)}
            />
          )}
          {done && done.p0 > 0 && done.p1 > 0 && (
            <div className="flex flex-wrap items-center gap-2">
              {(
                [
                  [Advice_Level.ERROR, "error", done.p0],
                  [Advice_Level.WARNING, "warning", done.p1],
                ] as const
              ).map(([status, level, count]) => {
                const isSelected = filterStatus === status;
                return (
                  <Button
                    appearance="secondary"
                    aria-pressed={isSelected}
                    className={cn(
                      "gap-x-1 text-control",
                      isSelected && "bg-control-bg"
                    )}
                    key={level}
                    onClick={() =>
                      setSelectedStatus(isSelected ? undefined : status)
                    }
                    size="sm"
                    type="button"
                  >
                    <LevelPriorityBadge level={level} />
                    <span className="tabular-nums">{count}</span>
                  </Button>
                );
              })}
            </div>
          )}
          {isRefreshing && isEmpty ? (
            <div className="flex flex-col items-center justify-center py-12 text-control-light">
              <Loader2 className="mb-4 h-12 w-12 animate-spin opacity-50" />
            </div>
          ) : isEmpty || display.state === "running" ? (
            <div className="flex flex-col items-center justify-center py-12 text-control-light">
              <div className="text-base font-semibold">
                {t("plan.checks.no-check-results")}
              </div>
            </div>
          ) : (
            <>
              {stoppedResults.map((result, index) =>
                card(result, `stopped-${index}`)
              )}
              {displayedDatabases.map(({ target, results }) => (
                <div
                  className="flex flex-col gap-y-2"
                  data-testid={`plan-check-database-${target}`}
                  key={target}
                >
                  <div className="min-w-0">{renderTarget(target)}</div>
                  {results.map((result, index) =>
                    card(result, `${target}-${index}`)
                  )}
                </div>
              ))}
              {remainingCount > 0 && (
                <div className="flex justify-center">
                  <Button
                    appearance="link"
                    onClick={() =>
                      setDisplayCount((count) => count + PAGE_SIZE)
                    }
                    size="sm"
                    type="button"
                  >
                    {t("common.load-more")} ({remainingCount})
                  </Button>
                </div>
              )}
              {done && done.clean.length > 0 && (
                <DatabaseFold
                  defaultOpen={foldOpen}
                  icon={<CircleCheck className="size-4 text-success" />}
                  label={t("plan.checks.no-findings-on", {
                    count: done.clean.length,
                  })}
                  renderTarget={renderTarget}
                  targets={done.clean}
                />
              )}
              {done && done.notReviewed.length > 0 && (
                <DatabaseFold
                  defaultOpen={foldOpen}
                  icon={<CircleSlash className="size-4 text-control-light" />}
                  label={t("plan.checks.sql-review-unavailable-on", {
                    count: done.notReviewed.length,
                  })}
                  renderTarget={renderTarget}
                  targets={done.notReviewed}
                />
              )}
            </>
          )}
        </SheetBody>
      </SheetContent>
    </Sheet>
  );
}

function DatabaseFold({
  defaultOpen,
  icon,
  label,
  renderTarget,
  targets,
}: {
  defaultOpen: boolean;
  icon: ReactNode;
  label: string;
  renderTarget: (target: string) => ReactNode;
  targets: string[];
}) {
  return (
    <Collapsible defaultOpen={defaultOpen}>
      <CollapsibleTrigger className="group rounded-xs py-1 text-sm text-control">
        <ChevronRight className="size-4 shrink-0 text-control-light transition-transform group-data-[panel-open]:rotate-90" />
        {icon}
        {label}
      </CollapsibleTrigger>
      <CollapsiblePanel>
        <div className="flex flex-col gap-y-1 py-1 pl-6">
          {targets.map((target) => (
            <div className="min-w-0" key={target}>
              {renderTarget(target)}
            </div>
          ))}
        </div>
      </CollapsiblePanel>
    </Collapsible>
  );
}

export function PlanCheckResultCard({
  result,
  action,
}: {
  result: PlanCheckRun_Result;
  action?: ReactNode;
}) {
  const { t } = useTranslation();
  const position =
    result.report?.case === "sqlReviewReport"
      ? result.report.value.startPosition
      : undefined;
  const affectedRows =
    result.report?.case === "sqlSummaryReport"
      ? result.report.value.affectedRows
      : undefined;
  const displayTitle = useMemo(
    () => resolveResultTitle(result.title, result.code, result.report?.case),
    [result.title, result.code, result.report?.case]
  );

  return (
    <div
      className="flex items-start gap-3 rounded-sm border border-control-border bg-control-bg px-3 py-2"
      data-testid="plan-check-result"
    >
      <div className="mt-0.5 shrink-0">{statusIcon(result.status)}</div>
      <div className="flex min-w-0 flex-1 flex-col gap-y-1">
        <div className="flex min-w-0 flex-wrap items-start justify-between gap-2">
          <div className="min-w-0 break-words text-sm font-medium text-main">
            {displayTitle}
          </div>
          {action}
        </div>
        {result.content && (
          <div className="text-sm text-control">{result.content}</div>
        )}
        {position && (position.line > 0 || position.column > 0) && (
          <div className="mt-1 text-sm text-control-light">
            {position.line > 0 ? `${t("common.line")} ${position.line}` : ""}
            {position.line > 0 && position.column > 0 ? ", " : ""}
            {position.column > 0
              ? `${t("common.column")} ${position.column}`
              : ""}
          </div>
        )}
        {affectedRows !== undefined && (
          <div className="mt-1 flex items-center gap-1 text-sm">
            <span className="inline-flex items-center rounded-xs border border-transparent bg-background px-1.5 py-0.5 text-xs text-control">
              {t("task.check-type.affected-rows.self")}
            </span>
            <span>{String(affectedRows)}</span>
            <span className="text-control opacity-80">
              ({t("task.check-type.affected-rows.description")})
            </span>
          </div>
        )}
      </div>
    </div>
  );
}

function statusIcon(status: Advice_Level) {
  if (status === Advice_Level.ERROR) {
    return <LevelPriorityBadge level="error" />;
  }
  if (status === Advice_Level.WARNING) {
    return <LevelPriorityBadge level="warning" />;
  }
  return <CheckCircle className="h-4 w-4 text-success" />;
}

function resolveResultTitle(
  title: string,
  code: number,
  reportCase: PlanCheckRun_Result["report"]["case"]
): string {
  const withCode = (message: string) =>
    code !== 0 ? `${message} #${code}` : message;
  if (title === "OK" || title === "Syntax error") return withCode(title);
  if (reportCase !== "sqlReviewReport") return title;
  if (!code) return title;
  const typeKey = title as keyof typeof SQLReviewRule_Type;
  const typeEnum = SQLReviewRule_Type[typeKey];
  if (typeEnum !== undefined) {
    for (const mapByType of ruleTemplateMapV2.values()) {
      const rule = mapByType.get(typeEnum);
      if (rule) {
        return withCode(
          getRuleLocalization(ruleTypeToString(rule.type), rule.engine).title
        );
      }
    }
  } else if (title.startsWith("builtin.")) {
    return withCode(getRuleLocalization(title).title);
  }
  return withCode(title);
}
