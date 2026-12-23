// @vitest-environment node
import { create } from "@bufbuild/protobuf";
import { describe, expect, test } from "vitest";
import {
  Plan_SpecSchema,
  PlanCheckRun_Result_Type,
  PlanCheckRun_ResultSchema,
  PlanCheckRun_Status,
  PlanCheckRunSchema,
} from "@/types/proto-es/v1/plan_service_pb";
import { CheckReleaseResponse_CheckResultSchema } from "@/types/proto-es/v1/release_service_pb";
import { Advice_Level, AdviceSchema } from "@/types/proto-es/v1/sql_service_pb";
import {
  classifyPlanCheckResult,
  getFilteredResultGroups,
  getPlanCheckDisplay,
  getPlanCheckDisplayWithFallback,
  getPlanCheckSummary,
  getPlanCheckSummaryWithFallback,
  planCheckRunListForSpec,
  transformReleaseCheckResultsToPlanCheckRuns,
} from "./check";

describe("plan check helpers", () => {
  test("summarizes run-level and result-level statuses", () => {
    const summary = getPlanCheckSummary([
      create(PlanCheckRunSchema, {
        status: PlanCheckRun_Status.RUNNING,
      }),
      create(PlanCheckRunSchema, {
        results: [
          create(PlanCheckRun_ResultSchema, {
            status: Advice_Level.ERROR,
          }),
          create(PlanCheckRun_ResultSchema, {
            status: Advice_Level.WARNING,
          }),
          create(PlanCheckRun_ResultSchema, {
            status: Advice_Level.SUCCESS,
          }),
        ],
        status: PlanCheckRun_Status.FAILED,
      }),
    ]);

    expect(summary).toEqual({
      error: 1,
      running: 1,
      success: 1,
      total: 4,
      warning: 1,
    });
  });

  test("counts incomplete runs once even when a timeout has an error result", () => {
    for (const status of [
      PlanCheckRun_Status.FAILED,
      PlanCheckRun_Status.CANCELED,
    ]) {
      const run = create(PlanCheckRunSchema, {
        status,
        results: [
          create(PlanCheckRun_ResultSchema, { status: Advice_Level.ERROR }),
        ],
      });
      const statusName = PlanCheckRun_Status[status];
      expect(getPlanCheckSummary([run]).error).toBe(1);
      expect(
        getPlanCheckSummaryWithFallback([], { [statusName]: 1, ERROR: 1 }).error
      ).toBe(1);
      expect(
        getPlanCheckSummaryWithFallback([], { [statusName]: 1 }).error
      ).toBe(1);
    }
  });

  test("groups filtered results by type and target", () => {
    const groups = getFilteredResultGroups({
      planCheckRuns: [
        create(PlanCheckRunSchema, {
          results: [
            create(PlanCheckRun_ResultSchema, {
              status: Advice_Level.ERROR,
              target: "databases/db1",
              type: PlanCheckRun_Result_Type.STATEMENT_ADVISE,
            }),
            create(PlanCheckRun_ResultSchema, {
              status: Advice_Level.WARNING,
              target: "databases/db1",
              type: PlanCheckRun_Result_Type.STATEMENT_ADVISE,
            }),
            create(PlanCheckRun_ResultSchema, {
              status: Advice_Level.ERROR,
              target: "databases/db2",
              type: PlanCheckRun_Result_Type.STATEMENT_ADVISE,
            }),
          ],
        }),
      ],
      selectedStatus: Advice_Level.ERROR,
    });

    expect(groups).toHaveLength(2);
    expect(groups.map((group) => group.target)).toEqual([
      "databases/db1",
      "databases/db2",
    ]);
    expect(groups[0]?.results).toHaveLength(1);
  });

  test("shows an incomplete run without duplicating its error result", () => {
    const groups = getFilteredResultGroups({
      includeRunFailure: true,
      planCheckRuns: [
        create(PlanCheckRunSchema, {
          name: "failed-run",
          status: PlanCheckRun_Status.FAILED,
          results: [
            create(PlanCheckRun_ResultSchema, {
              status: Advice_Level.ERROR,
              title: "Plan check run timed out",
            }),
          ],
        }),
        create(PlanCheckRunSchema, {
          name: "canceled-run",
          status: PlanCheckRun_Status.CANCELED,
          error: "Canceled by user",
        }),
      ],
      runCanceledTitle: "Canceled",
      runFailureTitle: "Failed",
    });

    expect(groups).toHaveLength(2);
    expect(groups[0]?.results[0]?.title).toBe("Plan check run timed out");
    expect(groups[1]?.results[0]?.title).toBe("Canceled");
    expect(groups[1]?.results[0]?.content).toBe("Canceled by user");
  });
});

describe("planCheckRunListForSpec", () => {
  const DB = "instances/i/databases/shop";
  const SHEET_A = "a".repeat(64);
  const SHEET_B = "b".repeat(64);
  const spec = (id: string, sheet: string) =>
    create(Plan_SpecSchema, {
      id,
      config: {
        case: "changeDatabaseConfig",
        value: { targets: [DB], sheet: `projects/p/sheets/${sheet}` },
      },
    });
  const report = (title: string, sheetSha256: string) =>
    create(PlanCheckRun_ResultSchema, {
      type: PlanCheckRun_Result_Type.STATEMENT_SUMMARY_REPORT,
      target: DB,
      title,
      sheetSha256,
    });
  const titles = (
    sheet: string,
    runs = [
      create(PlanCheckRunSchema, {
        status: PlanCheckRun_Status.DONE,
        results: [
          report("a", SHEET_A),
          report("b", SHEET_B),
          report("old", ""),
        ],
      }),
    ]
  ) =>
    planCheckRunListForSpec(runs, spec("spec", sheet)).flatMap((run) =>
      run.results.map((result) => result.title)
    );

  test("gives each change on one database only its own sheet's results", () => {
    expect(titles(SHEET_A)).toEqual(["a", "old"]);
    expect(titles(SHEET_B)).toEqual(["b", "old"]);
  });
});

describe("classifyPlanCheckResult", () => {
  const ADVISE = PlanCheckRun_Result_Type.STATEMENT_ADVISE;
  const REPORT = PlanCheckRun_Result_Type.STATEMENT_SUMMARY_REPORT;
  const GHOST = PlanCheckRun_Result_Type.GHOST_SYNC;
  const result = (
    type: PlanCheckRun_Result_Type,
    status: Advice_Level,
    code = 0
  ) => create(PlanCheckRun_ResultSchema, { type, status, code });

  test.each([
    ["an advise ERROR", result(ADVISE, Advice_Level.ERROR), "p0"],
    [
      "a report ERROR (syntax error)",
      result(REPORT, Advice_Level.ERROR, 201),
      "p0",
    ],
    ["a failed gh-ost dry run", result(GHOST, Advice_Level.ERROR), "p0"],
    ["an advise WARNING", result(ADVISE, Advice_Level.WARNING), "p1"],
    ["a report estimate", result(REPORT, Advice_Level.SUCCESS), "estimate"],
    [
      "an incomplete estimate",
      result(REPORT, Advice_Level.WARNING, 218),
      "estimate",
    ],
    [
      "an advise skipped for the engine",
      result(ADVISE, Advice_Level.SUCCESS, 3),
      "not-reviewed",
    ],
    ["a clean advise", result(ADVISE, Advice_Level.SUCCESS), "clean"],
    [
      "a gh-ost dry run that succeeded",
      result(GHOST, Advice_Level.SUCCESS),
      "clean",
    ],
  ])("%s is %s", (_, input, want) => {
    expect(classifyPlanCheckResult(input)).toBe(want);
  });
});

describe("getPlanCheckDisplay", () => {
  const A = "instances/prod/databases/a";
  const B = "instances/prod/databases/b";
  const C = "instances/prod/databases/c";
  const advise = (
    target: string,
    status: Advice_Level,
    extra: Partial<{ code: number; content: string; line: number }> = {}
  ) =>
    create(PlanCheckRun_ResultSchema, {
      type: PlanCheckRun_Result_Type.STATEMENT_ADVISE,
      target,
      status,
      code: extra.code ?? 0,
      content: extra.content ?? "",
      sheetSha256: "s1",
      report:
        extra.line === undefined
          ? undefined
          : {
              case: "sqlReviewReport",
              value: { startPosition: { line: extra.line, column: 1 } },
            },
    });
  const report = (
    target: string,
    status = Advice_Level.SUCCESS,
    extra: Partial<{ code: number; content: string; line: number }> = {}
  ) =>
    create(PlanCheckRun_ResultSchema, {
      ...advise(target, status, extra),
      type: PlanCheckRun_Result_Type.STATEMENT_SUMMARY_REPORT,
    });
  const done = (...results: ReturnType<typeof advise>[]) => [
    create(PlanCheckRunSchema, { status: PlanCheckRun_Status.DONE, results }),
  ];

  test("no run, running, and stopped", () => {
    expect(getPlanCheckDisplay([])).toEqual({ state: "none" });
    expect(
      getPlanCheckDisplay([
        create(PlanCheckRunSchema, { status: PlanCheckRun_Status.RUNNING }),
      ])
    ).toEqual({ state: "running" });
    // A queued run arrives without a status.
    expect(
      getPlanCheckDisplay([
        create(PlanCheckRunSchema, {
          status: PlanCheckRun_Status.STATUS_UNSPECIFIED,
        }),
      ])
    ).toEqual({ state: "running" });
    expect(
      getPlanCheckDisplay([
        create(PlanCheckRunSchema, {
          status: PlanCheckRun_Status.FAILED,
          error: "database group not found",
        }),
      ])
    ).toEqual({ state: "stopped", error: "database group not found" });
    expect(
      getPlanCheckDisplay([
        create(PlanCheckRunSchema, { status: PlanCheckRun_Status.CANCELED }),
      ]).state
    ).toBe("stopped");
    expect(
      getPlanCheckDisplay([
        create(PlanCheckRunSchema, {
          status: PlanCheckRun_Status.FAILED,
          results: [
            create(PlanCheckRun_ResultSchema, {
              status: Advice_Level.ERROR,
              title: "Plan check run timed out",
              content: "exceeded the maximum execution time",
            }),
          ],
        }),
      ])
    ).toEqual({
      state: "stopped",
      error: "exceeded the maximum execution time",
    });
  });

  test("a P1 beside an estimate counts the P1 only", () => {
    const p1 = advise(A, Advice_Level.WARNING);
    expect(getPlanCheckDisplay(done(p1, report(A)))).toEqual({
      state: "done",
      p0: 0,
      p1: 1,
      findings: [{ target: A, results: [p1] }],
      clean: [],
      notReviewed: [],
    });
  });

  test("an incomplete estimate is not a finding", () => {
    const display = getPlanCheckDisplay(
      done(
        advise(A, Advice_Level.SUCCESS),
        report(A, Advice_Level.WARNING, { code: 218 })
      )
    );
    expect(display).toMatchObject({ p0: 0, p1: 0, clean: [A] });
  });

  test("sorts databases into findings, clean and not reviewed", () => {
    const p0 = advise(A, Advice_Level.ERROR, { line: 3 });
    const p1 = advise(A, Advice_Level.WARNING);
    expect(
      getPlanCheckDisplay(
        done(
          p1,
          p0,
          report(A),
          advise(B, Advice_Level.SUCCESS),
          report(B),
          advise(C, Advice_Level.SUCCESS, { code: 3 })
        )
      )
    ).toEqual({
      state: "done",
      p0: 1,
      p1: 1,
      findings: [{ target: A, results: [p0, p1] }],
      clean: [B],
      notReviewed: [C],
    });
  });

  test("a database with only estimates, as under SQL Review V2, is clean", () => {
    expect(getPlanCheckDisplay(done(report(A)))).toMatchObject({
      clean: [A],
      notReviewed: [],
    });
  });

  test("one syntax error reported by both checks counts once", () => {
    const syntax = {
      code: 201,
      content: "syntax error at or near TABL",
      line: 1,
    };
    expect(
      getPlanCheckDisplay(
        done(
          advise(A, Advice_Level.ERROR, syntax),
          report(A, Advice_Level.ERROR, syntax)
        )
      )
    ).toMatchObject({ p0: 1 });
    // Without a position the two cannot be told to be the same error.
    const noPosition = { code: 1, content: "Syntax error" };
    expect(
      getPlanCheckDisplay(
        done(
          advise(A, Advice_Level.ERROR, noPosition),
          report(A, Advice_Level.ERROR, noPosition)
        )
      )
    ).toMatchObject({ p0: 2 });
  });

  test("a syntax error on every database of a large group stays fast", () => {
    const syntax = { code: 201, content: "syntax error", line: 1 };
    const results = Array.from({ length: 20_000 }, (_, i) => [
      advise(`instances/prod/databases/d${i}`, Advice_Level.ERROR, syntax),
      report(`instances/prod/databases/d${i}`, Advice_Level.ERROR, syntax),
    ]).flat();
    const start = performance.now();
    expect(getPlanCheckDisplay(done(...results))).toMatchObject({
      p0: 20_000,
    });
    // Loose enough for a loaded CI runner; a per-report scan takes tens of
    // seconds at this size.
    expect(performance.now() - start).toBeLessThan(10_000);
  });
});

describe("getPlanCheckDisplayWithFallback", () => {
  const fromCounts = (counts?: Record<string, number>) =>
    getPlanCheckDisplayWithFallback([], counts);

  test("reads the plan's status counts until the run loads", () => {
    expect(fromCounts(undefined)).toEqual({ state: "none" });
    expect(fromCounts({})).toEqual({ state: "none" });
    expect(fromCounts({ AVAILABLE: 1 })).toEqual({ state: "running" });
    expect(fromCounts({ RUNNING: 1 })).toEqual({ state: "running" });
    expect(fromCounts({ FAILED: 1, ERROR: 1 })).toEqual({
      state: "stopped",
      error: "",
    });
    expect(fromCounts({ CANCELED: 1 })).toEqual({
      state: "stopped",
      error: "",
    });
    expect(fromCounts({ DONE: 1, ERROR: 2, WARNING: 1, SUCCESS: 3 })).toEqual({
      state: "done",
      p0: 2,
      p1: 1,
      findings: [],
      clean: [],
      notReviewed: [],
    });
    expect(fromCounts({ DONE: 1, SUCCESS: 2 })).toMatchObject({
      state: "done",
      p0: 0,
      p1: 0,
    });
  });

  test("prefers the run once it has loaded", () => {
    const run = create(PlanCheckRunSchema, {
      status: PlanCheckRun_Status.RUNNING,
    });
    expect(
      getPlanCheckDisplayWithFallback([run], { DONE: 1, ERROR: 1 })
    ).toEqual({ state: "running" });
  });
});

describe("transformReleaseCheckResultsToPlanCheckRuns", () => {
  const A = "instances/prod/databases/a";
  const B = "instances/prod/databases/b";
  const C = "instances/prod/databases/c";
  const D = "instances/prod/databases/d";
  const E = "instances/prod/databases/e";
  const F = "instances/prod/databases/f";
  const advice = (status: Advice_Level, code: number, content = "") =>
    create(AdviceSchema, { status, code, content, title: "t" });

  const runs = transformReleaseCheckResultsToPlanCheckRuns([
    create(CheckReleaseResponse_CheckResultSchema, {
      target: A,
      affectedRows: 1204n,
      advices: [advice(Advice_Level.WARNING, 209)],
    }),
    create(CheckReleaseResponse_CheckResultSchema, {
      target: B,
      affectedRows: 14n,
      advices: [advice(Advice_Level.WARNING, 218, "EXPLAIN failed")],
    }),
    create(CheckReleaseResponse_CheckResultSchema, {
      target: C,
      affectedRows: 3n,
      advices: [advice(Advice_Level.SUCCESS, 3)],
    }),
    create(CheckReleaseResponse_CheckResultSchema, {
      target: D,
      advices: [advice(Advice_Level.ERROR, 201)],
    }),
    create(CheckReleaseResponse_CheckResultSchema, { target: E }),
    create(CheckReleaseResponse_CheckResultSchema, {
      target: F,
      advices: [advice(Advice_Level.WARNING, 218, "EXPLAIN failed")],
    }),
  ]);
  const reportFor = (target: string) =>
    runs[0].results.find(
      (result) =>
        result.target === target &&
        result.type === PlanCheckRun_Result_Type.STATEMENT_SUMMARY_REPORT
    );

  test("findings and review coverage read as they do after creation", () => {
    expect(getPlanCheckDisplay(runs)).toMatchObject({
      state: "done",
      p0: 1,
      p1: 1,
      clean: [B, E, F],
      notReviewed: [C],
    });
  });

  test("an estimate becomes a statement report, incomplete as a warning", () => {
    expect(reportFor(A)).toMatchObject({
      status: Advice_Level.SUCCESS,
      report: { case: "sqlSummaryReport", value: { affectedRows: 1204n } },
    });
    expect(reportFor(B)).toMatchObject({
      status: Advice_Level.WARNING,
      content: "EXPLAIN failed",
      report: { case: "sqlSummaryReport", value: { affectedRows: 14n } },
    });
    expect(reportFor(C)).toMatchObject({ status: Advice_Level.SUCCESS });
    expect(reportFor(D)).toBeUndefined();
  });

  test("a zero estimate shows only when it is incomplete", () => {
    expect(reportFor(E)).toBeUndefined();
    expect(reportFor(F)).toMatchObject({
      status: Advice_Level.WARNING,
      report: { case: "sqlSummaryReport", value: { affectedRows: 0n } },
    });
  });
});
