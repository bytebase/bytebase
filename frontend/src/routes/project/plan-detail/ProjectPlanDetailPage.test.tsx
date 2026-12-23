import type { ReactNode } from "react";
import { act, useRef } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { MAIN_SCROLL_RESTORATION_ID } from "@/app/router/NavigationScrollRestoration";
import type { AgentSqlFixTargetAdapter } from "@/modules/agent/logic/sqlFix";
import { IssueStatus, State } from "@/types/proto-es/v1/common_pb";
import type { PlanDetailPageState } from "./shell/hooks/types";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  reviewState: undefined as unknown,
  localStorage: {
    clear: vi.fn(),
    getItem: vi.fn(() => null),
    removeItem: vi.fn(),
    setItem: vi.fn(),
  },
  branchMountCount: { value: 0 },
  routerPush: vi.fn(),
  routerReplace: vi.fn(),
  selectedSpecRender: vi.fn(),
  usePlanDetailPage: vi.fn(),
  sqlFixTarget: undefined as AgentSqlFixTargetAdapter | undefined,
}));

vi.mock("@/modules/agent/logic/sqlFix", () => ({
  getAgentSqlFixIdentity: () => '["workspaces/example","users/me@example.com"]',
  notifyAgentSqlFixTargetChanged: () => {},
  registerAgentSqlFixTarget: (adapter: AgentSqlFixTargetAdapter) => { mocks.sqlFixTarget = adapter; return () => { mocks.sqlFixTarget = undefined; }; },
}));

vi.stubGlobal("localStorage", mocks.localStorage);

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("@/app/router", () => ({
  router: {
    push: mocks.routerPush,
    replace: mocks.routerReplace,
  },
}));

vi.mock("@/components/ui/dialog", () => ({
  Dialog: ({ children }: { children: ReactNode }) => <>{children}</>,
  DialogContent: ({ children }: { children: ReactNode }) => (
    <div>{children}</div>
  ),
  DialogFooter: ({ children }: { children: ReactNode }) => (
    <div>{children}</div>
  ),
  DialogTitle: ({ children }: { children: ReactNode }) => (
    <div>{children}</div>
  ),
}));

vi.mock("@/components/ui/badge", () => ({
  Badge: ({ children }: { children: ReactNode }) => <span>{children}</span>,
}));

vi.mock("@/components/ui/button", () => ({
  Button: ({
    children,
    onClick,
  }: {
    children: ReactNode;
    onClick?: () => void;
  }) => <button onClick={onClick}>{children}</button>,
}));

vi.mock("@/lib/utils", () => ({
  cn: (...classes: Array<string | false | null | undefined>) =>
    classes.filter(Boolean).join(" "),
}));

vi.mock("./components/release/ReleaseFileViewer", () => ({
  ReleaseFileViewerProvider: ({ children }: { children: ReactNode }) => children,
  ReleaseFileViewerDock: ({ children }: { children: ReactNode }) => children,
  VIEWER_DOCK_MIN_WIDTH: 1280,
  useOpenReleaseFile: () => undefined,
}));
vi.mock("./components/deploy/DeployBranch", () => ({
  DeployBranch: () => <div data-testid="deploy-branch">deploy branch</div>,
}));

vi.mock("./components/review/PlanReviewSection", () => ({
  PlanReviewSection: () => <div data-testid="plan-review-section" />,
}));

vi.mock("./components/PlanDetailChangesBranch", () => ({
  PlanDetailChangesBranch: ({
    onSelectedSpecIdChange,
    selectedSpecId,
  }: {
    onSelectedSpecIdChange: (specId: string) => void;
    selectedSpecId: string;
  }) => {
    const mountId = useRef(0);
    if (mountId.current === 0) {
      mocks.branchMountCount.value += 1;
      mountId.current = mocks.branchMountCount.value;
    }
    mocks.selectedSpecRender(selectedSpecId);
    return (
      <div>
        <div data-testid="changes-mount-id">{mountId.current}</div>
        <div data-testid="selected-spec-id">{selectedSpecId}</div>
        <button onClick={() => onSelectedSpecIdChange("spec-2")}>
          select second spec
        </button>
      </div>
    );
  },
}));

vi.mock("./components/PlanDetailDeployFuture", () => ({
  PlanDetailDeployFuture: () => (
    <button data-testid="deploy-future-control">deploy future control</button>
  ),
}));

vi.mock("./components/PlanDetailHeader", () => ({
  PlanDetailHeader: () => null,
}));

vi.mock("./components/PlanDetailHeaderDetails", () => ({
  PlanDetailHeaderDetails: () => null,
}));

vi.mock("./shell/hooks/usePlanDetailPage", () => ({
  usePlanDetailPage: mocks.usePlanDetailPage,
}));

vi.mock("./utils/phaseSummary", () => ({
  buildChangesSummary: () => "",
  buildDeploySummary: () => "",
  buildReviewSummary: () => "",
  buildReviewSummaryV2: () => ["review summary v2"],
}));

vi.mock("./hooks/usePlanReviewState", () => ({
  usePlanReviewState: () => mocks.reviewState,
}));

vi.mock("./components/PlanDetailDeployWaiting", () => ({
  PlanDetailDeployWaiting: () => <div data-testid="deploy-waiting" />,
}));

import { emptyFindings } from "./utils/planGates";
import { ProjectPlanDetailPage } from "./ProjectPlanDetailPage";

let container: HTMLDivElement;
let root: ReturnType<typeof createRoot>;

beforeEach(() => {
  vi.clearAllMocks();
  mocks.reviewState = undefined;
  mocks.branchMountCount.value = 0;
  container = document.createElement("div");
  document.body.appendChild(container);
  root = createRoot(container);
});

afterEach(() => {
  act(() => {
    root.unmount();
  });
  document.body.removeChild(container);
});

const buildPage = (): PlanDetailPageState =>
  ({
    activePhases: new Set(["changes"]),
    bypassLeaveGuardOnce: vi.fn(),
    currentUser: { name: "users/me@example.com" },
    expandPhase: vi.fn(),
    isCreating: true,
    isEditing: false,
    isInitializing: false,
    pageKey: "foo/create/spec-1",
    patchState: vi.fn(),
    pendingLeaveConfirm: false,
    plan: {
      name: "projects/foo/plans/create",
      creator: "users/me@example.com",
      hasRollout: false,
      state: State.ACTIVE,
      specs: [{ id: "spec-1" }, { id: "spec-2" }],
    },
    planCheckRuns: [],
    planId: "create",
    project: { name: "projects/foo", title: "Foo" },
    projectCanCreateRollout: true,
    projectId: "foo",
    projectRequireIssueApproval: false,
    projectRequirePlanCheckNoError: false,
    projectTitle: "Foo",
    readonly: false,
    ready: true,
    refreshState: vi.fn(async () => {}),
    resolveLeaveConfirm: vi.fn(),
    routeName: undefined,
    routePhase: "changes",
    selectedTaskName: undefined,
    setEditing: vi.fn(),
    taskRuns: [],
    togglePhase: vi.fn(),
  }) as unknown as PlanDetailPageState;

const selectedSpecIdText = () =>
  container.querySelector('[data-testid="selected-spec-id"]')?.textContent;
const changesMountIdText = () =>
  container.querySelector('[data-testid="changes-mount-id"]')?.textContent;

describe("ProjectPlanDetailPage", () => {
  it("keeps the SQL-fix target available when saved Changes is collapsed", async () => {
    const page = buildPage();
    page.isCreating = false;
    page.activePhases = new Set(["review"]);
    mocks.usePlanDetailPage.mockReturnValue(page);
    await act(async () => { root.render(<ProjectPlanDetailPage planId="42" projectId="foo" />); });
    expect(changesMountIdText()).toBeUndefined();
    expect(mocks.sqlFixTarget).toBeDefined();
  });
  it("only expands phases while creating a plan", async () => {
    const page = buildPage();
    mocks.usePlanDetailPage.mockReturnValue(page);

    await act(async () => {
      root.render(
        <ProjectPlanDetailPage
          planId="create"
          projectId="foo"
          routeQuery={{}}
        />
      );
      await Promise.resolve();
    });

    const phaseRow = container.querySelector("#plan-phase-changes");
    const phaseDot = phaseRow?.firstElementChild
      ?.firstElementChild as HTMLElement | null;
    if (!phaseDot) throw new Error("Missing Changes phase selector");
    act(() => phaseDot.click());

    expect(page.expandPhase).toHaveBeenCalledWith("changes");
    expect(page.bypassLeaveGuardOnce).not.toHaveBeenCalled();
    expect(mocks.routerPush).not.toHaveBeenCalled();
  });

  it("keeps phase selection local on an existing plan", async () => {
    const page = buildPage();
    page.isCreating = false;
    page.isEditing = true;
    mocks.usePlanDetailPage.mockReturnValue(page);

    await act(async () => {
      root.render(<ProjectPlanDetailPage planId="1" projectId="foo" />);
      await Promise.resolve();
    });

    const phaseRow = container.querySelector("#plan-phase-review");
    const phaseDot = phaseRow?.firstElementChild
      ?.firstElementChild as HTMLElement | null;
    if (!phaseDot) throw new Error("Missing Review phase selector");
    act(() => phaseDot.click());

    expect(page.expandPhase).toHaveBeenCalledWith("review");
    expect(page.bypassLeaveGuardOnce).not.toHaveBeenCalled();
    expect(mocks.routerPush).not.toHaveBeenCalled();
  });

  it("uses the dashboard main pane as its vertical scroll owner", async () => {
    mocks.usePlanDetailPage.mockReturnValue(buildPage());

    await act(async () => {
      root.render(
        <div data-scroll-restoration-id={MAIN_SCROLL_RESTORATION_ID}>
          <ProjectPlanDetailPage
            planId="create"
            projectId="foo"
            specId="spec-1"
          />
        </div>
      );
      await Promise.resolve();
    });

    const scrollHost = container.querySelector<HTMLElement>(
      `[data-scroll-restoration-id='${MAIN_SCROLL_RESTORATION_ID}']`
    );
    const pageHost = container.querySelector<HTMLElement>(
      '[data-testid="plan-detail-page"]'
    );
    const header = pageHost?.querySelector("header");
    if (!scrollHost || !pageHost || !header) {
      throw new Error("Missing plan-detail scroll test elements");
    }

    const pageHostClasses = pageHost.className.split(/\s+/);
    expect(pageHostClasses).toContain("min-h-full");
    expect(pageHostClasses).toContain("overflow-x-clip");
    expect(pageHostClasses).not.toContain("h-full");
    expect(pageHostClasses).not.toContain("overflow-x-hidden");

    act(() => {
      scrollHost.scrollTop = 1;
      scrollHost.dispatchEvent(new Event("scroll"));
    });
    expect(header.className).toContain("border-b");
  });

  it("keeps local spec selection on creating plans with a stale route spec id", async () => {
    mocks.usePlanDetailPage.mockReturnValue(buildPage());

    await act(async () => {
      root.render(
        <ProjectPlanDetailPage
          planId="create"
          projectId="foo"
          specId="spec-1"
        />
      );
      await Promise.resolve();
    });

    expect(selectedSpecIdText()).toBe("spec-1");

    await act(async () => {
      (
        [...container.querySelectorAll("button")].find(
          (button) => button.textContent === "select second spec"
        ) as HTMLButtonElement
      ).click();
      await Promise.resolve();
    });

    expect(selectedSpecIdText()).toBe("spec-2");
  });

  it("selects the first client-local spec on the first create-route render", async () => {
    mocks.usePlanDetailPage.mockReturnValue(buildPage());

    await act(async () => {
      root.render(
        <ProjectPlanDetailPage planId="create" projectId="foo" routeQuery={{}} />
      );
    });

    expect(
      mocks.selectedSpecRender.mock.calls.every(([id]) => id === "spec-1")
    ).toBe(true);
    expect(selectedSpecIdText()).toBe("spec-1");
  });

  it("keeps Plan-create Changes mounted while the phase is collapsed", async () => {
    const page = buildPage();
    mocks.usePlanDetailPage.mockReturnValue(page);

    await act(async () => {
      root.render(
        <ProjectPlanDetailPage
          planId="create"
          projectId="foo"
          routeQuery={{}}
        />
      );
      await Promise.resolve();
    });

    expect(changesMountIdText()).toBe("1");

    page.activePhases = new Set();
    await act(async () => {
      root.render(
        <ProjectPlanDetailPage
          planId="create"
          projectId="foo"
          routeQuery={{}}
        />
      );
    });

    const changesContent = container.querySelector(
      '[data-testid="changes-mount-id"]'
    );
    expect(changesMountIdText()).toBe("1");
    expect(changesContent?.closest("[hidden]")).not.toBeNull();
  });

  it("keeps the current Plan-create target in the route context", async () => {
    const page = buildPage();
    page.isEditing = true;
    const spec = {
      id: "spec-1",
      config: {
        case: "changeDatabaseConfig",
        value: { targets: ["instances/i1/databases/db-a"] },
      },
    };
    page.plan.specs = [spec] as unknown as PlanDetailPageState["plan"]["specs"];
    mocks.usePlanDetailPage.mockReturnValue(page);

    await act(async () => {
      root.render(
        <ProjectPlanDetailPage
          planId="create"
          projectId="foo"
          routeQuery={{
            databaseList: "instances/i1/databases/db-a",
            sqlStorageKey: "keep-this-query",
          }}
        />
      );
    });
    expect(mocks.routerReplace).not.toHaveBeenCalled();
    expect(page.bypassLeaveGuardOnce).not.toHaveBeenCalled();

    page.plan.specs = [
      {
        ...spec,
        config: {
          ...spec.config,
          value: { targets: ["instances/i1/databases/db-b"] },
        },
      },
    ] as unknown as PlanDetailPageState["plan"]["specs"];
    await act(async () => {
      root.render(
        <ProjectPlanDetailPage
          planId="create"
          projectId="foo"
          routeQuery={{
            databaseList: "instances/i1/databases/db-a",
            sqlStorageKey: "keep-this-query",
          }}
        />
      );
    });

    expect(mocks.routerReplace).toHaveBeenCalledWith(
      {
        query: {
          agentDatabaseName: "instances/i1/databases/db-b",
          databaseList: "instances/i1/databases/db-a",
          sqlStorageKey: "keep-this-query",
        },
      },
      { preventScrollReset: true }
    );
    expect(page.bypassLeaveGuardOnce).toHaveBeenCalledOnce();
    expect(
      vi.mocked(page.bypassLeaveGuardOnce).mock.invocationCallOrder[0]
    ).toBeLessThan(mocks.routerReplace.mock.invocationCallOrder[0]);
  });

  it("renders a route-selected spec without an intermediate stale spec", async () => {
    const page = buildPage();
    page.isCreating = false;
    page.pageKey = "foo/plan-1";
    page.planId = "plan-1";
    mocks.usePlanDetailPage.mockReturnValue(page);

    await act(async () => {
      root.render(
        <ProjectPlanDetailPage
          planId="plan-1"
          projectId="foo"
          specId="spec-1"
        />
      );
      await Promise.resolve();
    });
    expect(selectedSpecIdText()).toBe("spec-1");
    expect(changesMountIdText()).toBe("1");

    mocks.selectedSpecRender.mockClear();
    await act(async () => {
      root.render(
        <ProjectPlanDetailPage
          planId="plan-1"
          projectId="foo"
          specId="spec-2"
        />
      );
    });

    expect(mocks.selectedSpecRender.mock.calls.map(([id]) => id)).toEqual([
      "spec-2",
    ]);
    expect(selectedSpecIdText()).toBe("spec-2");
    expect(changesMountIdText()).toBe("1");
  });

  it("resets spec selection when navigating to another plan", async () => {
    const firstPage = buildPage();
    firstPage.isCreating = false;
    firstPage.pageKey = "foo/plan-1";
    firstPage.planId = "plan-1";
    mocks.usePlanDetailPage.mockReturnValue(firstPage);

    await act(async () => {
      root.render(
        <ProjectPlanDetailPage
          planId="plan-1"
          projectId="foo"
          specId="spec-1"
        />
      );
      await Promise.resolve();
    });

    await act(async () => {
      (
        [...container.querySelectorAll("button")].find(
          (button) => button.textContent === "select second spec"
        ) as HTMLButtonElement
      ).click();
      await Promise.resolve();
    });
    expect(selectedSpecIdText()).toBe("spec-2");

    const secondPage = buildPage();
    secondPage.isCreating = false;
    secondPage.pageKey = "foo/plan-2";
    secondPage.planId = "plan-2";
    secondPage.plan.specs = [
      { id: "new-spec" },
    ] as typeof secondPage.plan.specs;
    mocks.usePlanDetailPage.mockReturnValue(secondPage);
    await act(async () => {
      root.render(<ProjectPlanDetailPage planId="plan-2" projectId="foo" />);
      await Promise.resolve();
    });

    expect(selectedSpecIdText()).toBe("new-spec");
    expect(changesMountIdText()).toBe("2");
  });

  it("renders the review phase for sheet-backed plans with an issue", async () => {
    mocks.usePlanDetailPage.mockReturnValue({
      ...buildPage(),
      issue: { name: "projects/foo/issues/1" },
    } as unknown as PlanDetailPageState);

    await act(async () => {
      root.render(
        <ProjectPlanDetailPage
          planId="create"
          projectId="foo"
          specId="spec-1"
        />
      );
      await Promise.resolve();
    });

    expect(container.textContent).toContain("plan.navigator.review");
  });

  it("shows the review phase for sheet-backed plans without an issue", async () => {
    mocks.usePlanDetailPage.mockReturnValue(buildPage());

    await act(async () => {
      root.render(
        <ProjectPlanDetailPage
          planId="create"
          projectId="foo"
          specId="spec-1"
        />
      );
      await Promise.resolve();
    });

    // CI/CD UI (sheet-backed) plans always surface the review phase, even
    // before an issue exists — it renders as an upcoming "future" step.
    expect(container.textContent).toContain("plan.navigator.review");
    expect(container.textContent).toContain("plan.phase.review-description");
  });

  it("recognizes a linked Draft Review Issue as the active draft changes phase", async () => {
    const page = buildPage();
    page.isCreating = false;
    page.planId = "1";
    page.plan.name = "projects/foo/plans/1";
    page.plan.issue = "projects/foo/issues/1";
    page.issue = {
      name: "projects/foo/issues/1",
      draft: true,
    } as PlanDetailPageState["issue"];
    mocks.usePlanDetailPage.mockReturnValue(page);

    await act(async () => {
      root.render(
        <ProjectPlanDetailPage planId="1" projectId="foo" specId="spec-1" />
      );
      await Promise.resolve();
    });

    expect(container.textContent).toContain("common.draft");
    expect(container.textContent).not.toContain("common.under-review");
  });

  it("does not surface rollout controls for a draft issue with stale rollout data", async () => {
    const page = buildPage();
    page.isCreating = false;
    page.planId = "1";
    page.pageKey = "foo/1";
    page.plan.name = "projects/foo/plans/1";
    page.plan.issue = "projects/foo/issues/1";
    page.issue = {
      name: "projects/foo/issues/1",
      draft: true,
    } as PlanDetailPageState["issue"];
    page.rollout = {
      name: "projects/foo/plans/1/rollout",
      stages: [
        {
          name: "projects/foo/plans/1/rollout/stages/prod",
          tasks: [{ status: 1 }],
        },
      ],
    } as PlanDetailPageState["rollout"];
    mocks.usePlanDetailPage.mockReturnValue(page);

    await act(async () => {
      root.render(
        <ProjectPlanDetailPage planId="1" projectId="foo" specId="spec-1" />
      );
      await Promise.resolve();
    });

    expect(container.textContent).toContain("common.draft");
    expect(container.querySelector("[data-testid='deploy-branch']")).toBeNull();
    expect(
      container.querySelector("[data-testid='deploy-future-control']")
    ).toBeNull();
    expect(container.textContent).not.toContain("common.not-started");
  });

  it("without SQL Review V2 a draft opens Review too, for its AI review and comments", async () => {
    const page = buildPage();
    page.isCreating = false;
    page.planId = "1";
    page.plan.name = "projects/foo/plans/1";
    page.plan.issue = "projects/foo/issues/1";
    page.activePhases = new Set(["changes", "review"]);
    page.issue = {
      name: "projects/foo/issues/1",
      draft: true,
      status: IssueStatus.OPEN,
    } as PlanDetailPageState["issue"];
    mocks.usePlanDetailPage.mockReturnValue(page);
    mocks.reviewState = undefined;

    await act(async () => {
      root.render(
        <ProjectPlanDetailPage planId="1" projectId="foo" specId="spec-1" />
      );
      await Promise.resolve();
    });

    expect(container.querySelector("[data-testid='plan-review-section']")).not.toBeNull();
    expect(container.textContent).not.toContain("plan.phase.review-description");
    expect(container.querySelector("[data-testid='deploy-waiting']")).toBeNull();
  });

  it("under SQL Review V2 a draft opens Review and Deploy lists what it waits on", async () => {
    const page = buildPage();
    page.isCreating = false;
    page.planId = "1";
    page.plan.name = "projects/foo/plans/1";
    page.plan.issue = "projects/foo/issues/1";
    page.activePhases = new Set(["changes", "review"]);
    page.issue = {
      name: "projects/foo/issues/1",
      draft: true,
      status: IssueStatus.OPEN,
    } as PlanDetailPageState["issue"];
    mocks.usePlanDetailPage.mockReturnValue(page);
    mocks.reviewState = {
      rows: [
        {
          reviewer: "review",
          conclusion: "open",
          findings: { open: 2, resolved: 0, openP0: 0 },
          holdsRollout: true,
        },
      ],
      gates: [],
      openDiscussions: 0,
    };

    await act(async () => {
      root.render(
        <ProjectPlanDetailPage planId="1" projectId="foo" specId="spec-1" />
      );
      await Promise.resolve();
    });

    expect(container.querySelector("[data-testid='plan-review-section']")).not.toBeNull();
    expect(container.textContent).not.toContain("plan.phase.review-description");
    expect(container.querySelector("[data-testid='deploy-waiting']")).not.toBeNull();
    expect(container.querySelector("[data-testid='phase-attention']")).not.toBeNull();
  });

  it.each([
    ["a rule-based P1 alone", "policy", { open: 1, p0: 0, p1: 1 }, false, false],
    ["a rule-based P0", "policy", { open: 1, p0: 1, p1: 0 }, true, true],
    ["an AI review P1", "review", { open: 1, p0: 0, p1: 1 }, true, true],
  ] as const)("under SQL Review V2 the Review dot marks %s only when it holds the rollout", async (_, reviewer, counts, holdsRollout, dot) => {
    const page = buildPage();
    page.isCreating = false;
    page.planId = "1";
    page.plan.name = "projects/foo/plans/1";
    page.plan.issue = "projects/foo/issues/1";
    page.issue = {
      name: "projects/foo/issues/1",
      draft: false,
      status: IssueStatus.OPEN,
    } as PlanDetailPageState["issue"];
    mocks.usePlanDetailPage.mockReturnValue(page);
    mocks.reviewState = {
      rows: [
        { reviewer: "review", conclusion: "passed", findings: emptyFindings(), holdsRollout: false },
        { reviewer, conclusion: "open", findings: { ...emptyFindings(), ...counts }, holdsRollout },
      ].slice(reviewer === "review" ? 1 : 0),
      gates: [],
      openDiscussions: 0,
    };

    await act(async () => {
      root.render(
        <ProjectPlanDetailPage planId="1" projectId="foo" specId="spec-1" />
      );
      await Promise.resolve();
    });

    expect(container.querySelector("[data-testid='phase-attention']") !== null).toBe(dot);
  });

  it("under SQL Review V2 a canceled issue's Deploy waits on nothing", async () => {
    const page = buildPage();
    page.isCreating = false;
    page.planId = "1";
    page.plan.name = "projects/foo/plans/1";
    page.plan.issue = "projects/foo/issues/1";
    page.issue = {
      name: "projects/foo/issues/1",
      draft: false,
      status: IssueStatus.CANCELED,
    } as PlanDetailPageState["issue"];
    mocks.usePlanDetailPage.mockReturnValue(page);
    mocks.reviewState = { rows: [], gates: [], openDiscussions: 0 };

    await act(async () => {
      root.render(
        <ProjectPlanDetailPage planId="1" projectId="foo" specId="spec-1" />
      );
      await Promise.resolve();
    });

    expect(container.querySelector("[data-testid='deploy-waiting']")).toBeNull();
    expect(
      container.querySelector("[data-testid='deploy-future-control']")
    ).not.toBeNull();
  });

  it("shows an incomplete state for a persisted plan without its Draft Review Issue", async () => {
    const page = buildPage();
    page.isCreating = false;
    page.planId = "1";
    page.plan.name = "projects/foo/plans/1";
    page.plan.issue = "";
    page.issue = undefined;
    mocks.usePlanDetailPage.mockReturnValue(page);

    await act(async () => {
      root.render(
        <ProjectPlanDetailPage planId="1" projectId="foo" specId="spec-1" />
      );
      await Promise.resolve();
    });

    expect(container.textContent).toContain("plan.lifecycle.incomplete");
  });

  it("hides the review phase for GitOps plans with release-backed specs", async () => {
    const page = buildPage();
    page.plan.specs = [
      {
        id: "spec-1",
        config: {
          case: "changeDatabaseConfig",
          value: {
            release: "projects/foo/releases/abc",
            sheet: "",
            targets: [],
            enablePriorBackup: false,
          },
        },
      },
    ] as unknown as PlanDetailPageState["plan"]["specs"];
    mocks.usePlanDetailPage.mockReturnValue(page);

    await act(async () => {
      root.render(
        <ProjectPlanDetailPage
          planId="create"
          projectId="foo"
          specId="spec-1"
        />
      );
      await Promise.resolve();
    });

    expect(container.textContent).not.toContain("plan.navigator.review");
  });
});
