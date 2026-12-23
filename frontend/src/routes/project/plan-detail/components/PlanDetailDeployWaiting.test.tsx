import { create } from "@bufbuild/protobuf";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import {
  IssueComment_ThreadState,
  IssueCommentSchema,
  IssueSchema,
} from "@/types/proto-es/v1/issue_service_pb";
import { State } from "@/types/proto-es/v1/common_pb";
import {
  Plan_ChangeDatabaseConfigSchema,
  Plan_CreateDatabaseConfigSchema,
  type Plan_Spec,
  Plan_SpecSchema,
  PlanSchema,
} from "@/types/proto-es/v1/plan_service_pb";
import type { PlanReviewState } from "../hooks/usePlanReviewState";
import {
  type AutomatedReviewRow,
  emptyFindings,
  type PlanGate,
} from "../utils/planGates";

const mocks = vi.hoisted(() => ({
  comments: [] as unknown[],
  focusInStatement: vi.fn(),
  focusPlanPhase: vi.fn(),
  requestReviewRow: vi.fn(),
  triggerDeploy: vi.fn(),
  weight: "link" as "none" | "link" | "button",
}));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  Trans: ({
    components,
    i18nKey,
    values,
  }: {
    components: Record<string, ReactNode>;
    i18nKey: string;
    values: Record<string, unknown>;
  }) => (
    <span>
      {`${i18nKey}:${JSON.stringify(values)}`}
      {Object.values(components)}
    </span>
  ),
  useTranslation: () => ({
    t: (key: string, options?: Record<string, unknown>) =>
      options ? `${key}:${JSON.stringify(options)}` : key,
  }),
}));

vi.mock("@/lib/role", () => ({
  displayRoleTitleFromList: (role: string) => `title(${role})`,
}));

vi.mock("@/stores/app", () => ({
  useAppStore: (selector: (state: unknown) => unknown) =>
    selector({ roleList: [], getIssueComments: () => mocks.comments }),
}));

vi.mock("../hooks/useFocusThread", () => ({
  useFocusThread: () => ({
    focusInActivity: vi.fn(),
    focusInStatement: mocks.focusInStatement,
  }),
}));

vi.mock("../shared/stores/usePlanDetailStore", () => ({
  usePlanDetailStoreApi: () => ({
    getState: () => ({ requestReviewRow: mocks.requestReviewRow }),
  }),
}));

vi.mock("../shell/focusPhase", () => ({ focusPlanPhase: mocks.focusPlanPhase }));

vi.mock("../shell/PlanDetailContext", () => ({
  usePlanDetailContext: () => ({
    expandPhase: vi.fn(),
    issue: create(IssueSchema, { name: "projects/p/issues/1" }),
  }),
}));

vi.mock("./review/bypassDeploy", () => ({
  BypassAndDeploySheet: () => null,
  useBypassDeploy: () => ({
    creating: false,
    triggerDeploy: mocks.triggerDeploy,
    weight: mocks.weight,
  }),
}));

import { PlanDetailDeployWaiting } from "./PlanDetailDeployWaiting";

const openReview: AutomatedReviewRow = {
  reviewer: "review",
  conclusion: "open",
  findings: { ...emptyFindings(), open: 2, p1: 2 },
  holdsRollout: true,
};

const changeSpec = create(Plan_SpecSchema, {
  id: "change",
  config: {
    case: "changeDatabaseConfig",
    value: create(Plan_ChangeDatabaseConfigSchema),
  },
});
const createDatabaseSpec = create(Plan_SpecSchema, {
  id: "create",
  config: {
    case: "createDatabaseConfig",
    value: create(Plan_CreateDatabaseConfigSchema),
  },
});

const renderWaiting = (
  gates: PlanGate[],
  draft = false,
  rows: AutomatedReviewRow[] = [],
  specs: Plan_Spec[] = [changeSpec]
) =>
  render(
    <PlanDetailDeployWaiting
      issue={create(IssueSchema, { name: "projects/p/issues/1", draft })}
      plan={create(PlanSchema, {
        name: "projects/p/plans/1",
        state: State.ACTIVE,
        specs,
      })}
      state={{ rows, gates, openDiscussions: 0 } as unknown as PlanReviewState}
    />
  );

beforeEach(() => {
  vi.clearAllMocks();
  mocks.comments = [];
  mocks.weight = "link";
});

afterEach(cleanup);

describe("PlanDetailDeployWaiting", () => {
  test("lists what the rollout waits on, each leading to where it is settled", () => {
    mocks.comments = [
      create(IssueCommentSchema, {
        name: "discussion",
        threadState: IssueComment_ThreadState.OPEN,
      }),
    ];
    renderWaiting([
      { kind: "approval", rejected: false, role: "roles/workspaceDBA" },
      { kind: "review", row: openReview },
      { kind: "discussion", open: 1 },
    ]);
    expect(
      screen.getByText(
        'plan.deploy-waiting.approval-from:{"role":"title(roles/workspaceDBA)"}'
      )
    ).toBeDefined();
    // The review's open findings keep the badge they carry in Automated
    // review, with the count outside it.
    const counts = screen.getByTestId("priority-counts");
    expect(counts.textContent).toBe("P12");
    expect(screen.getByText("P1").className).toContain("text-warning");
    const shows = screen.getAllByText("plan.deploy-waiting.show");
    expect(shows).toHaveLength(3);

    fireEvent.click(shows[1]);
    expect(mocks.focusPlanPhase).toHaveBeenCalledWith(
      "review",
      expect.any(Function)
    );
    expect(mocks.requestReviewRow).toHaveBeenCalledWith("review");

    fireEvent.click(shows[2]);
    expect(mocks.focusInStatement).toHaveBeenCalledWith(
      expect.objectContaining({ name: "discussion" })
    );
  });

  test("names a syntax error the report found instead of promising a rollout", () => {
    renderWaiting([{ kind: "statement-error" }]);
    expect(screen.queryByText("plan.deploy-waiting.creating-rollout")).toBeNull();
    expect(
      screen.getByText("plan.deploy-waiting.statement-error")
    ).toBeDefined();

    fireEvent.click(screen.getByText("plan.deploy-waiting.show"));
    expect(mocks.focusPlanPhase).toHaveBeenCalledWith(
      "changes",
      expect.any(Function)
    );
  });

  test("says the rollout is being created once nothing holds it", () => {
    renderWaiting([]);
    expect(
      screen.getByText("plan.deploy-waiting.creating-rollout")
    ).toBeDefined();
    expect(screen.getByText("plan.deploy-waiting.auto-create")).toBeDefined();
  });

  test.each([
    ["a rule-based P1 alone", { reviewer: "policy", conclusion: "open", findings: { ...emptyFindings(), open: 1, p1: 1 }, holdsRollout: false }],
    ["an unsupported SQL review", { reviewer: "policy", conclusion: "unsupported", findings: emptyFindings(), holdsRollout: false }],
  ] as const)("does not say everything passed beside %s", (_, row) => {
    renderWaiting([], false, [row as AutomatedReviewRow]);
    expect(screen.queryByText("plan.deploy-waiting.creating-rollout")).toBeNull();
    expect(screen.getByText("plan.deploy-waiting.creating-rollout-only")).toBeDefined();
    cleanup();
    renderWaiting([], false, [row as AutomatedReviewRow], [changeSpec, createDatabaseSpec]);
    expect(screen.queryByText("plan.deploy-waiting.ready-to-deploy")).toBeNull();
    expect(screen.getByText("plan.deploy-waiting.ready-to-deploy-only")).toBeDefined();
  });

  test("promises no automatic rollout for a plan that creates a database", () => {
    renderWaiting([], false, [], [changeSpec, createDatabaseSpec]);
    expect(
      screen.queryByText("plan.deploy-waiting.creating-rollout")
    ).toBeNull();
    expect(screen.getByText("plan.deploy-waiting.ready-to-deploy")).toBeDefined();
    expect(
      screen.getByText("plan.deploy-waiting.manual-rollout")
    ).toBeDefined();
    expect(screen.queryByText("plan.deploy-waiting.auto-create")).toBeNull();
  });

  test("a draft waits on submission and offers no override", () => {
    renderWaiting([{ kind: "submit" }, { kind: "review", row: openReview }], true);
    expect(screen.getByText("plan.deploy-waiting.submit")).toBeDefined();
    expect(
      screen.queryByText("plan.review.footer.bypass-and-deploy")
    ).toBeNull();
  });

  test("a submitted plan keeps the override beside the list", () => {
    renderWaiting([{ kind: "review", row: openReview }]);
    fireEvent.click(screen.getByText("plan.review.footer.bypass-and-deploy"));
    expect(mocks.triggerDeploy).toHaveBeenCalledOnce();
  });

  test("flags a P0 resolved without a change without holding the rollout", () => {
    renderWaiting([], false, [
      {
        reviewer: "review",
        conclusion: "resolved",
        findings: { ...emptyFindings(), overridden: 1 },
        holdsRollout: false,
      },
    ]);
    expect(
      screen.getByText("plan.deploy-waiting.creating-rollout-only")
    ).toBeDefined();
    const line = screen.getByTestId("deploy-overridden");
    expect(line.textContent).toContain("plan.deploy-waiting.overridden");
    fireEvent.click(screen.getAllByText("plan.deploy-waiting.show")[0]);
    expect(mocks.requestReviewRow).toHaveBeenCalledWith("review");
  });
});
