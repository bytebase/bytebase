import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, expect, test, vi } from "vitest";
import { Engine } from "@/types/proto-es/v1/common_pb";
import { type PlanCheckRun_Result, PlanCheckRun_Result_Type, PlanCheckRun_ResultSchema, PlanCheckRun_Status, PlanCheckRunSchema } from "@/types/proto-es/v1/plan_service_pb";
import { Advice_Level } from "@/types/proto-es/v1/sql_service_pb";
import { PlanCheckResultsDrawer, PlanCheckSection } from "./PlanCheckSection";

const mocks = vi.hoisted(() => ({ databasesByName: {} as Record<string, unknown> }));
vi.mock("react-i18next", async (importOriginal) => ({ ...await importOriginal<typeof import("react-i18next")>(), useTranslation: () => ({ t: (key: string, options?: Record<string, unknown>) => [key, ...Object.values(options ?? {})].join(" ") }) }));
vi.mock("@/components/HumanizeTs", () => ({ HumanizeTs: () => null }));
vi.mock("@/types", () => ({ getTimeForPbTimestampProtoEs: () => 0, ruleTemplateMapV2: new Map() }));
vi.mock("@/components/DatabaseTargetDisplay", () => ({ DatabaseTargetDisplay: ({ target }: { target: string }) => <span>{target}</span> }));
vi.mock("@/stores/app", () => ({ useAppStore: (select: (state: unknown) => unknown) => select({ databasesByName: mocks.databasesByName }) }));

const A = "instances/prod/databases/a";
const B = "instances/prod/databases/b";
const CH = "instances/ch/databases/events";
const ADVISE = PlanCheckRun_Result_Type.STATEMENT_ADVISE;
const REPORT = PlanCheckRun_Result_Type.STATEMENT_SUMMARY_REPORT;
const result = (status: Advice_Level, target = A, extra: MessageInitShape<typeof PlanCheckRun_ResultSchema> = {}) => create(PlanCheckRun_ResultSchema, { type: ADVISE, status, target, title: Advice_Level[status], content: "Evidence", ...extra });
const done = (...results: PlanCheckRun_Result[]) => create(PlanCheckRunSchema, { name: "projects/example/plans/42/planCheckRun", status: PlanCheckRun_Status.DONE, results });
const run = () => done(result(Advice_Level.ERROR), result(Advice_Level.WARNING), result(Advice_Level.SUCCESS, B));
const section = (planCheckRuns = [run()], props: Partial<Parameters<typeof PlanCheckSection>[0]> = {}) => render(<PlanCheckSection planCheckRuns={planCheckRuns} canRun={false} isRunning={false} onRun={() => {}} {...props} />);
const row = () => screen.getByTestId("plan-check-row");

beforeEach(() => {
  mocks.databasesByName = {};
});

test.each([undefined, "Unsaved SQL checks"])("keeps the check heading scoped to the displayed SQL: %s", (title) => {
  section([], { title });
  expect(screen.getByRole("heading", { name: title ?? "plan.checks.self" })).toBeInTheDocument();
  expect(screen.getAllByRole("heading")).toHaveLength(1);
});

test("counts problems and never passes", () => {
  section([done(result(Advice_Level.WARNING), result(Advice_Level.SUCCESS, A, { type: REPORT, report: { case: "sqlSummaryReport", value: { affectedRows: 1204n } } }))]);
  expect(row()).toHaveTextContent("P1");
  expect(row()).toHaveTextContent("1");
  expect(row()).not.toHaveTextContent("P0");
  expect(row()).not.toHaveTextContent("common.success");
  expect(row()).not.toHaveTextContent("1204");
});

test.each([
  ["no run", [], "plan.overview.no-checks"],
  ["a queued or running run", [create(PlanCheckRunSchema, { status: PlanCheckRun_Status.RUNNING })], "common.running"],
  ["a stopped run", [create(PlanCheckRunSchema, { status: PlanCheckRun_Status.FAILED, error: "database group not found" })], "plan.checks.couldnt-run database group not found"],
  ["a clean run", [done(result(Advice_Level.SUCCESS), result(Advice_Level.SUCCESS, A, { type: REPORT }))], "plan.automated-review.no-findings"],
])("%s reads as one sentence", (_, planCheckRuns, text) => {
  section(planCheckRuns);
  expect(row()).toHaveTextContent(text);
  expect(row()).not.toHaveTextContent(/P0|P1|common\.success/);
});

test("names the engine when no database got a SQL review", () => {
  mocks.databasesByName = { [CH]: { instanceResource: { engine: Engine.CLICKHOUSE } } };
  section([done(result(Advice_Level.SUCCESS, CH, { code: 3 }))]);
  expect(row()).toHaveTextContent("plan.checks.sql-review-unavailable-for ClickHouse");
});

test.each([
  ["before the instances load", [CH]],
  ["on several engines", [CH, A]],
])("names no engine %s", (_, targets) => {
  mocks.databasesByName = { [CH]: { instanceResource: { engine: Engine.CLICKHOUSE } }, [A]: { instanceResource: { engine: Engine.DYNAMODB } } };
  if (targets.length === 1) mocks.databasesByName = {};
  section([done(...targets.map((target) => result(Advice_Level.SUCCESS, target, { code: 3 })))]);
  expect(row()).toHaveTextContent("plan.checks.sql-review-unavailable");
  expect(row()).not.toHaveTextContent("sql-review-unavailable-for");
});

test("reads the reviewed databases when only some were not reviewed", () => {
  section([done(result(Advice_Level.SUCCESS, A), result(Advice_Level.SUCCESS, CH, { code: 3 }))]);
  expect(row()).toHaveTextContent("plan.automated-review.no-findings");
});

test("reads the plan's counts until the run loads", () => {
  section([], { display: { state: "done", p0: 2, p1: 0, findings: [], clean: [], notReviewed: [] } });
  expect(row()).toHaveTextContent("P0");
  expect(row()).toHaveTextContent("2");
});

test("renders one action beside each visible problem, never on the row", () => {
  const action = vi.fn((selected: PlanCheckRun_Result) => <button type="button">Help {selected.title}</button>);
  section([run()], { renderResultAction: action });
  expect(screen.queryByRole("button", { name: /Help/ })).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: /P0/ }));
  expect(screen.getAllByRole("button", { name: /Help/ })).toHaveLength(1);
  fireEvent.click(screen.getAllByRole("button", { name: /P0/ }).at(-1)!);
  expect(screen.getAllByRole("button", { name: /Help/ })).toHaveLength(2);
  expect([...new Set(action.mock.calls.map(([selected]) => selected.status))]).toEqual([Advice_Level.ERROR, Advice_Level.WARNING]);
});

test.each([PlanCheckRun_Status.FAILED, PlanCheckRun_Status.CANCELED])("provides a synthetic stopped-run problem action for %s", (status) => {
  const stopped = create(PlanCheckRunSchema, { name: "projects/example/plans/42/planCheckRun", status, error: "Check execution stopped" });
  const action = vi.fn(() => <button type="button">Help</button>);
  render(<PlanCheckResultsDrawer open onOpenChange={() => {}} includeRunFailure planCheckRuns={[stopped]} renderResultAction={action} />);
  expect(screen.getAllByRole("button", { name: "Help" })).toHaveLength(1);
  expect(action).toHaveBeenCalledWith(expect.objectContaining({ status: Advice_Level.ERROR, content: stopped.error }));
});

test.each([{ planCheckRuns: [] }, { planCheckRuns: [create(PlanCheckRunSchema, { status: PlanCheckRun_Status.RUNNING })] }])("does not request actions without result evidence", ({ planCheckRuns }) => {
  const action = vi.fn();
  render(<PlanCheckResultsDrawer open onOpenChange={() => {}} planCheckRuns={planCheckRuns} renderResultAction={action} />);
  expect(action).not.toHaveBeenCalled();
});

test("a running run's drawer is empty", () => {
  render(<PlanCheckResultsDrawer open onOpenChange={() => {}} planCheckRuns={[create(PlanCheckRunSchema, { status: PlanCheckRun_Status.RUNNING, createTime: { seconds: 1n } })]} />);
  expect(screen.getByText("plan.checks.no-check-results")).toBeInTheDocument();
  expect(screen.queryByTestId(/^plan-check-database-/)).toBeNull();
  expect(screen.queryByRole("button", { name: /^P[01]/ })).toBeNull();
});

test("preserves refresh on open and supports missing diagnostic context", () => {
  const refresh = vi.fn(async () => {});
  render(<PlanCheckResultsDrawer open onOpenChange={() => {}} onRefreshOnOpen={refresh} planCheckRuns={[run()]} renderResultAction={() => null} />);
  expect(refresh).toHaveBeenCalledTimes(1);
  expect(screen.getByText("ERROR")).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: /Help/ })).toBeNull();
});

const drawer = (planCheckRuns: ReturnType<typeof done>[], props: Partial<Parameters<typeof PlanCheckResultsDrawer>[0]> = {}) => render(<PlanCheckResultsDrawer open onOpenChange={() => {}} planCheckRuns={planCheckRuns} {...props} />);

test("lists findings under their database and folds the rest", () => {
  drawer([done(result(Advice_Level.WARNING, A, { title: "a-p1" }), result(Advice_Level.ERROR, A, { title: "a-p0" }), result(Advice_Level.SUCCESS, B), result(Advice_Level.SUCCESS, CH, { code: 3 }), result(Advice_Level.SUCCESS, A, { type: REPORT, title: "estimate" }))]);
  const database = screen.getByTestId(`plan-check-database-${A}`);
  expect(database).toHaveTextContent(A);
  expect([...database.querySelectorAll("[data-testid=plan-check-result]")].map((card) => card.textContent)).toEqual([expect.stringContaining("a-p0"), expect.stringContaining("a-p1")]);
  expect(screen.queryByText("estimate")).toBeNull();
  expect(screen.getByRole("button", { name: /plan.checks.no-findings-on 1/ })).toHaveAttribute("aria-expanded", "false");
  expect(screen.getByRole("button", { name: /plan.checks.sql-review-unavailable-on 1/ })).toHaveAttribute("aria-expanded", "false");
});

test("opens the fold when nothing was found on a few databases", () => {
  drawer([done(result(Advice_Level.SUCCESS, A), result(Advice_Level.SUCCESS, B))]);
  const fold = screen.getByRole("button", { name: /plan.checks.no-findings-on 2/ });
  expect(fold).toHaveAttribute("aria-expanded", "true");
  expect(screen.getByText(B)).toBeInTheDocument();
});

test("filters by level only when both levels are present", () => {
  drawer([done(result(Advice_Level.WARNING, A, { title: "only-p1" }))]);
  expect(screen.queryByRole("button", { name: /^P1/ })).toBeNull();
  drawer([done(result(Advice_Level.ERROR, B, { title: "b-p0" }), result(Advice_Level.WARNING, A, { title: "a-p1" }))]);
  fireEvent.click(screen.getByRole("button", { name: /^P1/ }));
  expect(screen.getByText("a-p1")).toBeInTheDocument();
  expect(screen.queryByText("b-p0")).toBeNull();
  expect(screen.queryByTestId(`plan-check-database-${B}`)).toBeNull();
});

test("opens at the level the row was clicked at", () => {
  drawer([done(result(Advice_Level.ERROR, B, { title: "b-p0" }), result(Advice_Level.WARNING, A, { title: "a-p1" }))], { initialStatus: Advice_Level.ERROR });
  expect(screen.getByText("b-p0")).toBeInTheDocument();
  expect(screen.queryByText("a-p1")).toBeNull();
});

test("drops a level filter whose level is gone, so no finding is hidden", () => {
  drawer([done(result(Advice_Level.ERROR, B, { title: "b-p0" }))], { initialStatus: Advice_Level.WARNING });
  expect(screen.getByText("b-p0")).toBeInTheDocument();
});

test("pages ten databases at a time", () => {
  const targets = Array.from({ length: 12 }, (_, index) => `instances/prod/databases/db${index}`);
  drawer([done(...targets.map((target) => result(Advice_Level.WARNING, target)))]);
  expect(screen.getAllByTestId(/^plan-check-database-/)).toHaveLength(10);
  fireEvent.click(screen.getByRole("button", { name: /common.load-more/ }));
  expect(screen.getAllByTestId(/^plan-check-database-/)).toHaveLength(12);
});
