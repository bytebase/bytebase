import { create } from "@bufbuild/protobuf";
import type { Timestamp as TimestampPb } from "@bufbuild/protobuf/wkt";
import {
  type Plan_Spec,
  type PlanCheckRun,
  type PlanCheckRun_Result,
  PlanCheckRun_Result_Type,
  PlanCheckRun_ResultSchema,
  PlanCheckRun_Status,
  PlanCheckRunSchema,
} from "@/types/proto-es/v1/plan_service_pb";
import type { CheckReleaseResponse_CheckResult } from "@/types/proto-es/v1/release_service_pb";
import { Advice_Level } from "@/types/proto-es/v1/sql_service_pb";
import { extractSheetUID } from "@/utils/v1/sheet";

export interface PlanCheckSummary {
  error: number;
  running: number;
  success: number;
  total: number;
  warning: number;
}

// How the plan page reads one result: P0 and P1 are findings, an estimate
// describes the SQL, and the rest say whether the SQL review ran.
export type PlanCheckClass =
  | "p0"
  | "p1"
  | "estimate"
  | "not-reviewed"
  | "clean";

// The advise check's code for an engine without a rule-based SQL review.
const UNSUPPORTED_CODE = 3;

export const classifyPlanCheckResult = (
  result: PlanCheckRun_Result
): PlanCheckClass => {
  if (result.status === Advice_Level.ERROR) return "p0";
  if (result.type === PlanCheckRun_Result_Type.STATEMENT_SUMMARY_REPORT) {
    return "estimate";
  }
  if (result.status === Advice_Level.WARNING) return "p1";
  if (
    result.type === PlanCheckRun_Result_Type.STATEMENT_ADVISE &&
    result.code === UNSUPPORTED_CODE
  ) {
    return "not-reviewed";
  }
  return "clean";
};

export interface PlanCheckDatabaseFindings {
  target: string;
  // P0s, then P1s.
  results: PlanCheckRun_Result[];
}

// What the Checks row and its drawer show. It counts findings only: a clean
// or unreviewed database is listed, never counted as a pass.
export type PlanCheckDisplay =
  | { state: "none" }
  | { state: "running" }
  | { state: "stopped"; error: string }
  | {
      state: "done";
      p0: number;
      p1: number;
      findings: PlanCheckDatabaseFindings[];
      clean: string[];
      notReviewed: string[];
    };

const startPositionKey = (result: PlanCheckRun_Result): string | undefined => {
  if (result.report?.case !== "sqlReviewReport") return undefined;
  const position = result.report.value.startPosition;
  return position ? `${position.line}:${position.column}` : undefined;
};

const errorKey = (result: PlanCheckRun_Result): string | undefined => {
  const position = startPositionKey(result);
  if (result.status !== Advice_Level.ERROR || position === undefined) {
    return undefined;
  }
  return JSON.stringify([
    result.target,
    result.sheetSha256,
    result.code,
    result.content,
    position,
  ]);
};

// The statement report and the SQL review both report one parse failure. The
// report's copy is left out only when the review's carries the same position.
const duplicateReportErrorFilter = (results: PlanCheckRun_Result[]) => {
  const adviseErrors = new Set(
    results
      .filter(
        (result) => result.type === PlanCheckRun_Result_Type.STATEMENT_ADVISE
      )
      .map(errorKey)
      .filter((key) => key !== undefined)
  );
  return (result: PlanCheckRun_Result) => {
    if (result.type !== PlanCheckRun_Result_Type.STATEMENT_SUMMARY_REPORT) {
      return false;
    }
    const key = errorKey(result);
    return key !== undefined && adviseErrors.has(key);
  };
};

export const isStoppedPlanCheckRun = (run: PlanCheckRun): boolean =>
  run.status === PlanCheckRun_Status.FAILED ||
  run.status === PlanCheckRun_Status.CANCELED;

// Why a run stopped. A run failed for exceeding the time limit keeps its
// reason in an ERROR result instead of in `error`.
export const stoppedPlanCheckRunError = (run: PlanCheckRun): string =>
  run.error ||
  run.results.find((result) => result.status === Advice_Level.ERROR)?.content ||
  "";

export const getPlanCheckDisplay = (
  planCheckRuns: PlanCheckRun[]
): PlanCheckDisplay => {
  if (planCheckRuns.length === 0) return { state: "none" };
  // A queued run arrives as STATUS_UNSPECIFIED, so anything not finished runs.
  if (
    planCheckRuns.some(
      (run) =>
        run.status !== PlanCheckRun_Status.DONE && !isStoppedPlanCheckRun(run)
    )
  ) {
    return { state: "running" };
  }
  const stopped = planCheckRuns.find(isStoppedPlanCheckRun);
  if (stopped) {
    return { state: "stopped", error: stoppedPlanCheckRunError(stopped) };
  }

  const results = planCheckRuns.flatMap((run) => run.results);
  const isDuplicateReportError = duplicateReportErrorFilter(results);
  const byTarget = new Map<
    string,
    {
      p0: PlanCheckRun_Result[];
      p1: PlanCheckRun_Result[];
      notReviewed: boolean;
    }
  >();
  let p0 = 0;
  let p1 = 0;
  for (const result of results) {
    let entry = byTarget.get(result.target);
    if (!entry) {
      entry = { p0: [], p1: [], notReviewed: false };
      byTarget.set(result.target, entry);
    }
    const kind = classifyPlanCheckResult(result);
    if (kind === "p0" && !isDuplicateReportError(result)) {
      entry.p0.push(result);
      p0++;
    } else if (kind === "p1") {
      entry.p1.push(result);
      p1++;
    } else if (kind === "not-reviewed") {
      entry.notReviewed = true;
    }
  }

  const findings: PlanCheckDatabaseFindings[] = [];
  const clean: string[] = [];
  const notReviewed: string[] = [];
  for (const [target, entry] of byTarget) {
    if (entry.p0.length + entry.p1.length > 0) {
      findings.push({ target, results: [...entry.p0, ...entry.p1] });
    } else if (entry.notReviewed) {
      notReviewed.push(target);
    } else {
      clean.push(target);
    }
  }
  return { state: "done", p0, p1, findings, clean, notReviewed };
};

// The plan's status counts stand in only until its run loads. They count
// statuses, so an incomplete estimate reads as a P1 and an engine without SQL
// review as clean.
export const getPlanCheckDisplayWithFallback = (
  planCheckRuns: PlanCheckRun[],
  statusCount: Record<string, number> | undefined
): PlanCheckDisplay => {
  if (planCheckRuns.length > 0) return getPlanCheckDisplay(planCheckRuns);
  const counts = statusCount ?? {};
  const count = (key: string) => counts[key] || 0;
  if (count("AVAILABLE") + count("RUNNING") > 0) return { state: "running" };
  if (count("FAILED") + count("CANCELED") > 0) {
    return { state: "stopped", error: "" };
  }
  if (Object.values(counts).every((value) => !value)) return { state: "none" };
  return {
    state: "done",
    p0: count(Advice_Level[Advice_Level.ERROR]),
    p1: count(Advice_Level[Advice_Level.WARNING]),
    findings: [],
    clean: [],
    notReviewed: [],
  };
};

export interface ResultGroup {
  key: string;
  type: PlanCheckRun_Result_Type;
  target: string;
  createTime?: TimestampPb;
  results: PlanCheckRun_Result[];
}

export const getPlanCheckSummaryWithFallback = (
  planCheckRuns: PlanCheckRun[],
  statusCount: Record<string, number> | undefined
): PlanCheckSummary => {
  if (planCheckRuns.length > 0) return getPlanCheckSummary(planCheckRuns);
  const counts = statusCount ?? {};
  const running = counts[PlanCheckRun_Status[PlanCheckRun_Status.RUNNING]] || 0;
  const success = counts[Advice_Level[Advice_Level.SUCCESS]] || 0;
  const warning = counts[Advice_Level[Advice_Level.WARNING]] || 0;
  // A plan has one check run; its ERROR result already represents a failed run.
  const error = Math.max(
    counts[Advice_Level[Advice_Level.ERROR]] || 0,
    counts[PlanCheckRun_Status[PlanCheckRun_Status.FAILED]] || 0,
    counts[PlanCheckRun_Status[PlanCheckRun_Status.CANCELED]] || 0
  );
  return {
    error,
    running,
    success,
    total: running + success + warning + error,
    warning,
  };
};

export const getPlanCheckSummary = (
  planCheckRuns: PlanCheckRun[]
): PlanCheckSummary => {
  let running = 0;
  let success = 0;
  let warning = 0;
  let error = 0;

  for (const checkRun of planCheckRuns) {
    if (checkRun.status === PlanCheckRun_Status.RUNNING) running++;
    if (
      (checkRun.status === PlanCheckRun_Status.FAILED ||
        checkRun.status === PlanCheckRun_Status.CANCELED) &&
      !checkRun.results.some((result) => result.status === Advice_Level.ERROR)
    ) {
      error++;
    }
    for (const result of checkRun.results) {
      if (result.status === Advice_Level.ERROR) error++;
      else if (result.status === Advice_Level.WARNING) warning++;
      else if (result.status === Advice_Level.SUCCESS) success++;
    }
  }

  return {
    error,
    running,
    success,
    total: running + success + warning + error,
    warning,
  };
};

const targetsForSpec = (spec: Plan_Spec): string[] => {
  if (spec.config.case === "changeDatabaseConfig") {
    return spec.config.value.targets ?? [];
  }
  return [];
};

// A sheet's name ends in its content hash, which results record as sheetSha256.
const sheetSha256ForSpec = (spec: Plan_Spec): string =>
  spec.config.case === "changeDatabaseConfig" && spec.config.value.sheet
    ? extractSheetUID(spec.config.value.sheet).toLowerCase()
    : "";

// The plan-check scheduler expands a db-group spec into per-database targets
// before running checks (see backend/runner/plancheck/derive.go), so result.target
// is always a database resource name. The spec, however, still stores the
// db-group name. The caller is responsible for resolving any db-group target to
// its matched database names before calling this function; otherwise checks for
// db-group specs would silently render empty. Two specs can target one
// database, so a result must also name the spec's sheet; one stored before
// results recorded their sheet matches any.
export const planCheckRunListForSpec = (
  planCheckRuns: PlanCheckRun[],
  spec: Plan_Spec,
  expandedTargets?: string[]
): PlanCheckRun[] => {
  const targets = expandedTargets ?? targetsForSpec(spec);
  const targetSet = new Set(targets);
  if (targetSet.size === 0) {
    return [];
  }
  const sheetSha256 = sheetSha256ForSpec(spec);
  return planCheckRuns.flatMap((run) => {
    const matchingResults = run.results.filter(
      (result) =>
        targetSet.has(result.target) &&
        (!sheetSha256 ||
          !result.sheetSha256 ||
          result.sheetSha256.toLowerCase() === sheetSha256)
    );
    if (matchingResults.length > 0) {
      return [{ ...run, results: matchingResults }];
    }
    if (
      (run.status === PlanCheckRun_Status.RUNNING ||
        run.status === PlanCheckRun_Status.FAILED ||
        run.status === PlanCheckRun_Status.CANCELED) &&
      run.results.length === 0
    ) {
      return [{ ...run, results: [] }];
    }
    return [];
  });
};

export const expandSpecTargets = (
  spec: Plan_Spec,
  resolveDatabaseGroup: (name: string) => string[] | undefined
): string[] => {
  const raw = targetsForSpec(spec);
  return raw.flatMap((target) => {
    const databases = resolveDatabaseGroup(target);
    return databases ?? [target];
  });
};

export const getFilteredResultGroups = ({
  includeRunFailure = false,
  planCheckRuns,
  runCanceledContent,
  runCanceledTitle,
  runFailureContent,
  runFailureTitle,
  selectedStatus,
}: {
  includeRunFailure?: boolean;
  planCheckRuns: PlanCheckRun[];
  runCanceledContent?: string;
  runCanceledTitle?: string;
  runFailureContent?: string;
  runFailureTitle?: string;
  selectedStatus?: Advice_Level;
}): ResultGroup[] => {
  const groups: ResultGroup[] = [];
  const groupMap = new Map<string, ResultGroup>();

  for (const checkRun of planCheckRuns) {
    if (
      includeRunFailure &&
      (checkRun.status === PlanCheckRun_Status.FAILED ||
        checkRun.status === PlanCheckRun_Status.CANCELED) &&
      !checkRun.results.some(
        (result) => result.status === Advice_Level.ERROR
      ) &&
      (selectedStatus === undefined || selectedStatus === Advice_Level.ERROR)
    ) {
      const canceled = checkRun.status === PlanCheckRun_Status.CANCELED;
      groups.push({
        createTime: checkRun.createTime,
        key: `${canceled ? "canceled" : "failed"}-${checkRun.name}`,
        results: [
          create(PlanCheckRun_ResultSchema, {
            code: 0,
            content:
              checkRun.error ||
              (canceled ? runCanceledContent : runFailureContent),
            status: Advice_Level.ERROR,
            title: canceled ? runCanceledTitle : runFailureTitle,
          }),
        ],
        target: "",
        type: PlanCheckRun_Result_Type.TYPE_UNSPECIFIED,
      });
    }

    for (const result of checkRun.results) {
      if (selectedStatus !== undefined && result.status !== selectedStatus) {
        continue;
      }
      const key = `${result.type}-${result.target}`;
      let group = groupMap.get(key);
      if (!group) {
        group = {
          createTime: checkRun.createTime,
          key,
          results: [],
          target: result.target,
          type: result.type,
        };
        groupMap.set(key, group);
        groups.push(group);
      }
      group.results.push(result);
    }
  }

  return groups;
};

// The advice code CheckRelease reports for an incomplete row estimate.
const ESTIMATE_INCOMPLETE_CODE = 218;

// Turns CheckRelease's results into a plan check run, so checks before creation
// read as they do after it: each estimate becomes a statement report, and a
// database with no finding gets the advise result the plan check would write.
export const transformReleaseCheckResultsToPlanCheckRuns = (
  results: CheckReleaseResponse_CheckResult[]
): PlanCheckRun[] => {
  const allResults: PlanCheckRun_Result[] = [];

  for (const result of results) {
    const incomplete = result.advices.find(
      (advice) => advice.code === ESTIMATE_INCOMPLETE_CODE
    );
    const advices = result.advices.filter((advice) => advice !== incomplete);
    // CheckRelease returns 0 for no rows and for no estimate alike, so a zero
    // shows no estimate unless it is marked incomplete.
    if (result.affectedRows > 0n || incomplete) {
      allResults.push(
        create(PlanCheckRun_ResultSchema, {
          code: incomplete?.code ?? 0,
          content: incomplete?.content ?? "",
          report: {
            case: "sqlSummaryReport",
            value: { affectedRows: result.affectedRows },
          },
          status: incomplete ? Advice_Level.WARNING : Advice_Level.SUCCESS,
          target: result.target,
          title: incomplete?.title ?? "OK",
          type: PlanCheckRun_Result_Type.STATEMENT_SUMMARY_REPORT,
        })
      );
    }
    if (advices.length === 0) {
      allResults.push(
        create(PlanCheckRun_ResultSchema, {
          code: 0,
          status: Advice_Level.SUCCESS,
          target: result.target,
          title: "OK",
          type: PlanCheckRun_Result_Type.STATEMENT_ADVISE,
        })
      );
      continue;
    }
    for (const advice of advices) {
      allResults.push(
        create(PlanCheckRun_ResultSchema, {
          code: advice.code,
          content: advice.content,
          report: {
            case: "sqlReviewReport",
            value: {
              startPosition: advice.startPosition,
            },
          },
          status:
            advice.status === Advice_Level.ERROR
              ? Advice_Level.ERROR
              : advice.status === Advice_Level.WARNING
                ? Advice_Level.WARNING
                : Advice_Level.SUCCESS,
          target: result.target,
          title: advice.title,
          type: PlanCheckRun_Result_Type.STATEMENT_ADVISE,
        })
      );
    }
  }

  if (allResults.length === 0) {
    return [];
  }

  return [
    create(PlanCheckRunSchema, {
      createTime: { nanos: 0, seconds: BigInt(Math.floor(Date.now() / 1000)) },
      name: "check-run-0",
      results: allResults,
      status: PlanCheckRun_Status.DONE,
    }),
  ];
};
