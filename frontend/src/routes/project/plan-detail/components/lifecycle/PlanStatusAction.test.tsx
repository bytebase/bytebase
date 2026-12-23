import { create } from "@bufbuild/protobuf";
import { fireEvent, render, screen } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, expect, test, vi } from "vitest";
import { Engine } from "@/types/proto-es/v1/common_pb";
import { type AutomatedReviewRow, emptyFindings } from "../../utils/planGates";
import { IssueSchema } from "@/types/proto-es/v1/issue_service_pb";
import { type PlanCheckRun_Result, PlanCheckRun_ResultSchema } from "@/types/proto-es/v1/plan_service_pb";
import { Advice_Level } from "@/types/proto-es/v1/sql_service_pb";

const mocks = vi.hoisted(() => ({ page: {} as Record<string, unknown>, open: vi.fn(), checksDisplay: { state: "done", p0: 1, p1: 0, findings: [], clean: [], notReviewed: [] } as unknown, reviewState: null as unknown, databasesByName: {} as Record<string, unknown> }));
vi.mock("@/api", () => ({ issueServiceClientConnect: {} }));
vi.mock("@/hooks/useAppState", () => ({ useCurrentUser: () => ({ email: "member@example.com" }) }));
vi.mock("@/hooks/usePrincipal", () => ({ usePrincipal: () => null, principalLabel: () => "Member" }));
vi.mock("@/stores", () => ({ pushNotification: vi.fn() }));
vi.mock("@/stores/app", () => {
  const getState = () => ({ roleList: [], workspaceResourceName: () => "workspaces/example", workspace: { name: "workspaces/example" }, currentUser: { name: "users/member@example.com", email: "member@example.com", workspace: "workspaces/example" }, serverInfo: { aiEnabled: true }, settingsByName: {}, databasesByName: mocks.databasesByName });
  return { useAppStore: Object.assign((select: (state: unknown) => unknown) => select(getState()), { getState }) };
});
vi.mock("../../shell/PlanDetailContext", () => ({ usePlanDetailContext: () => mocks.page }));
vi.mock("../../hooks/usePlanReviewState", () => ({ usePlanReviewState: () => mocks.reviewState }));
vi.mock("../review/ReviewApprovalFlow", () => ({ deriveSteps: () => [], ReviewApprovalFlow: () => null }));
vi.mock("../review/bypassDeploy", () => ({ BypassAndDeploySheet: () => null, useBypassDeploy: () => ({ weight: "none", planCheckSummary: { total: 1, error: 1, warning: 0, running: 0, success: 0 }, checksDisplay: mocks.checksDisplay }) }));
vi.mock("@/components/plan-check/PlanCheckSection", () => ({ PlanCheckResultsDrawer: ({ open, renderResultAction }: { open: boolean; renderResultAction?: (result: PlanCheckRun_Result) => ReactNode }) => open ? <div data-testid="checks-drawer">{renderResultAction?.(create(PlanCheckRun_ResultSchema, { status: Advice_Level.ERROR, title: "Check failed", content: "Check execution failed" }))}</div> : null }));
vi.mock("@/modules/agent/logic/instanceConnectionHelp", () => ({ openAgentWithPrompt: (...args: unknown[]) => mocks.open(...args) }));
import { PlanStatusAction } from "./PlanStatusAction";

beforeEach(() => {
  vi.clearAllMocks();
  mocks.reviewState = null;
  mocks.checksDisplay = { state: "done", p0: 1, p1: 0, findings: [], clean: [], notReviewed: [] };
  mocks.databasesByName = {};
  mocks.page = { projectId: "example", plan: { name: "projects/example/plans/42" }, planCheckRuns: [{ name: "projects/example/plans/42/planCheckRun" }] };
});

const openChecks = () => {
  render(<PlanStatusAction issue={create(IssueSchema)} reason="checks-failing" />);
  fireEvent.click(screen.getByRole("button", { name: "Checks failing" }));
  expect(screen.queryByRole("button", { name: "Ask Agent" })).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "View Details" }));
};

test("leaves status popover as details navigation and diagnoses only drawer evidence", () => {
  openChecks();
  expect(screen.getAllByRole("button", { name: "Ask Agent" })).toHaveLength(1);
  expect(mocks.open).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "Ask Agent" }));
  const [prompt, references] = mocks.open.mock.calls[0];
  expect(references).toEqual([expect.objectContaining({ kind: "plan", name: "projects/example/plans/42", project: "projects/example" })]);
  expect(prompt).toContain('"sourceId":"projects/example/plans/42/planCheckRun"');
  expect(prompt).toContain("Check execution failed");
});

test("suppresses help when the Plan belongs to another project", () => {
  mocks.page.projectId = "other";
  openChecks();
  expect(screen.getByTestId("checks-drawer")).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Ask Agent" })).toBeNull();
});

const gateRow = () => {
  render(<PlanStatusAction issue={create(IssueSchema)} reason="checks-failing" />);
  fireEvent.click(screen.getByRole("button", { name: "Checks failing" }));
  return screen.getByTestId("checks-gate-row");
};

test("the checks gate shows a P1 as amber and counts no passes", () => {
  mocks.checksDisplay = { state: "done", p0: 0, p1: 1, findings: [], clean: [], notReviewed: [] };
  const row = gateRow();
  expect(row).toHaveTextContent("1 P1");
  expect(row).not.toHaveTextContent(/passed/i);
  expect(row.querySelector("svg")).toHaveClass("text-warning");
});

test("the checks gate says when SQL review is not available", () => {
  mocks.databasesByName = { "instances/ch/databases/events": { instanceResource: { engine: Engine.CLICKHOUSE } } };
  mocks.checksDisplay = { state: "done", p0: 0, p1: 0, findings: [], clean: [], notReviewed: ["instances/ch/databases/events"] };
  const row = gateRow();
  expect(row).toHaveTextContent("SQL review isn't available for ClickHouse");
  expect(row).not.toHaveTextContent(/passed/i);
});

test("the checks gate says no findings when the checks found nothing", () => {
  mocks.checksDisplay = { state: "done", p0: 0, p1: 0, findings: [], clean: ["instances/prod/databases/a"], notReviewed: [] };
  const row = gateRow();
  expect(row).toHaveTextContent("No findings");
  expect(row).not.toHaveTextContent(/passed/i);
  expect(row.querySelector("svg")).toHaveClass("text-success");
});

const reviewRow = (reviewer: AutomatedReviewRow["reviewer"], conclusion: AutomatedReviewRow["conclusion"], extra: Partial<AutomatedReviewRow> = {}): AutomatedReviewRow => ({ reviewer, conclusion, findings: emptyFindings(), holdsRollout: false, ...extra });
const reviewGateRow = (rows: AutomatedReviewRow[]) => {
  mocks.reviewState = { rows, gates: [], openDiscussions: 0 };
  render(<PlanStatusAction issue={create(IssueSchema)} reason="checks-failing" />);
  fireEvent.click(screen.getByRole("button", { name: "Checks failing" }));
  return screen.getByTestId("automated-review-gate-row");
};

test("the review gate shows a rule-based P1 alone amber, with its count and no attention", () => {
  const row = reviewGateRow([reviewRow("review", "passed"), reviewRow("policy", "open", { findings: { ...emptyFindings(), open: 1, p1: 1 } })]);
  expect(row.querySelector("svg")).toHaveClass("text-warning");
  expect(row).toHaveTextContent("Review policy: P11");
  expect(row).not.toHaveTextContent(/Needs attention|passed/i);
});

test.each([
  ["alone", [reviewRow("policy", "unsupported", { notReviewed: ["instances/ch/databases/events"] })]],
  ["beside a clean review", [reviewRow("review", "passed"), reviewRow("policy", "unsupported", { notReviewed: ["instances/ch/databases/events"] })]],
])("the review gate shows an unsupported SQL review %s as not available", (_, rows) => {
  const row = reviewGateRow(rows);
  expect(row.querySelector("svg")).toHaveClass("lucide-circle-slash");
  expect(row).toHaveTextContent("Review policy: not available");
  expect(row).not.toHaveTextContent(/passed/i);
});

test("the review gate passes when every reviewer passed", () => {
  const row = reviewGateRow([reviewRow("review", "passed"), reviewRow("policy", "passed"), reviewRow("ghost", "off")]);
  expect(row.querySelector("svg")).toHaveClass("text-success");
  expect(row).toHaveTextContent("Automated review passed");
});

test("a held rule-based P0 needs attention", () => {
  const row = reviewGateRow([reviewRow("review", "passed"), reviewRow("policy", "open", { holdsRollout: true, findings: { ...emptyFindings(), open: 1, p0: 1 } })]);
  expect(row.querySelector("svg")).toHaveClass("text-error");
  expect(row).toHaveTextContent("Needs attention: 1 of 2");
});
