import type { ReactNode } from "react";
import { create } from "@bufbuild/protobuf";
import { TimestampSchema } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { silentContextKey } from "@/api/context-key";
import type { AgentPreferences } from "@/modules/agent/store/preferences";
import type { Permission } from "@/types/iam";
import { ApprovalStatus, Engine, IssueStatus, State } from "@/types/proto-es/v1/common_pb";
import { DatabaseSchema$ } from "@/types/proto-es/v1/database_service_pb";
import { InstanceResourceSchema } from "@/types/proto-es/v1/instance_service_pb";
import { IssueSchema, Issue_Type } from "@/types/proto-es/v1/issue_service_pb";
import { PlanSchema } from "@/types/proto-es/v1/plan_service_pb";
import { storageKeyWorkspaceSetupGuideScenario } from "@/utils/storage-keys";

const mocks = vi.hoisted(() => ({
  dev: true,
  isSaaSMode: false,
  state: {
    projectsByName: {
      "projects/orders": {
        name: "projects/orders",
        title: "Order service",
        state: 0,
      },
      "projects/second": {
        name: "projects/second",
        title: "Second project",
        state: 0,
      },
    },
    serverInfo: {
      defaultProject: "projects/default",
      aiEnabled: true,
      workspace: "workspaces/demo",
    },
    currentUser: { name: "users/alice", email: "alice@example.com", workspace: "workspaces/demo" },
    fetchDatabases: vi.fn(),
    fetchInstanceList: vi.fn(),
    listIssues: vi.fn(),
    hasWorkspacePermission: vi.fn((_permission: Permission) => true),
    workspaceResourceName: vi.fn(() => "workspaces/demo"),
    projectPoliciesByName: {
      "projects/orders": { bindings: [{ role: "roles/projectOwner", members: ["user:alice@example.com"] }] },
      "projects/second": { bindings: [{ role: "roles/projectOwner", members: ["user:alice@example.com"] }] },
    },
    environmentList: [{ name: "environments/prod", title: "Production" }],
    loadEnvironmentList: vi.fn(),
    getEnvironmentByName: vi.fn((name: string) =>
      name === "environments/prod"
        ? { name, title: "Production" }
        : undefined
    ),
    hasFeature: vi.fn(() => true),
    loadSubscription: vi.fn(),
    isSaaSMode: () => mocks.isSaaSMode,
  },
  missedPermissions: [] as Permission[],
  probedPermissions: [] as Permission[],
  open: vi.fn(),
  selectOrCreateChatForContext: vi.fn(() => ({ id: "new-chat" })),
  queueUserMessage: vi.fn(),
  listRollouts: vi.fn(),
}));

vi.mock("@/api", () => ({
  rolloutServiceClientConnect: { listRollouts: mocks.listRollouts },
}));
vi.mock("@/utils/featureGates", () => ({
  isSaaSOrDev: (isSaaSMode: boolean) => isSaaSMode || mocks.dev,
}));
vi.mock("react-i18next", async (importOriginal) => ({
  ...(await importOriginal<typeof import("react-i18next")>()),
  useTranslation: () => ({ t: (key: string) => key }),
}));
vi.mock("@/stores/app", () => ({
  useAppStore: Object.assign(
    (selector: (state: typeof mocks.state) => unknown) => selector(mocks.state),
    { getState: () => mocks.state }
  ),
}));
vi.mock("@/components/ComponentPermissionGuard", () => ({
  useComponentPermissionState: ({ permissions }: { permissions: Permission[] }) => {
    mocks.probedPermissions = permissions;
    return { missedPermissions: mocks.missedPermissions };
  },
}));
vi.mock("@/hooks/useAppState", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/hooks/useAppState")>()),
  usePlanFeature: () => mocks.state.hasFeature(),
}));
vi.mock("@/components/ProjectPageLayout", () => ({
  ProjectPageLayout: ({ children }: { children: ReactNode }) => (
    <div>{children}</div>
  ),
}));
vi.mock("@/app/router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/app/router")>()),
  useCurrentRoute: () => ({ params: {} }),
}));
vi.mock("@/components/RouterLink", () => ({
  RouterLink: ({
    to,
    children,
    ...props
  }: {
    to: { name: string; params?: Record<string, string> };
    children: ReactNode;
  }) => (
    <a href={to.name} data-to={JSON.stringify(to)} {...props}>
      {children}
    </a>
  ),
}));
vi.mock("@/modules/agent/store/agent", () => ({
  useAgentStore: Object.assign(
    (selector: (state: { chats: []; queuedUserMessage: null; preferences: AgentPreferences }) => unknown) =>
      selector({ chats: [], queuedUserMessage: null, preferences: { sendWithEnter: true, tokenLimitPerRun: 60000, openingBehavior: "landing" } }),
    {
      getState: () => ({
        open: mocks.open,
        selectOrCreateChatForContext: mocks.selectOrCreateChatForContext,
        queueUserMessage: mocks.queueUserMessage,
        chats: [],
        queuedUserMessage: null,
        preferences: { sendWithEnter: true, tokenLimitPerRun: 60000, openingBehavior: "landing" },
      }),
    }
  ),
  selectHasRunningChat: () => false,
}));

vi.mock("@/modules/agent/components/LandingStarterSelector", () => ({
  LandingStarterSelector: ({
    starterIds,
    disabled,
    onSelect,
  }: {
    starterIds: string[];
    disabled: boolean;
    onSelect: (starterId: string) => void;
  }) => (
    <button
      type="button"
      disabled={disabled}
      data-testid="landing-starter-primary"
      data-starter-ids={starterIds.join(",")}
      onClick={() => onSelect(starterIds[0])}
    >
      {starterIds[0]}
    </button>
  ),
}));

vi.mock("@/modules/agent/components/AgentResourcePicker", () => ({
  AgentResourcePicker: ({
    open,
    hasSelectedReference,
    selectedProjectName,
    onSelectProject,
    onSelectDatabase,
  }: {
    open: boolean;
    hasSelectedReference: boolean;
    selectedProjectName?: string;
    onSelectProject: (project: { name: string; title: string }) => void;
    onSelectDatabase: (database: { name: string; project: string }) => void;
  }) =>
    open ? (
      hasSelectedReference ? (
        <p role="status">agent.resource-picker.one-reference-per-message</p>
      ) : (
        <>
          {!selectedProjectName && (
            <>
              <button
                type="button"
                onClick={() =>
                  onSelectProject({ name: "projects/second", title: "Second project" })
                }
              >
                Select second project
              </button>
              <button
                type="button"
                onClick={() =>
                  onSelectProject({ name: "projects/third", title: "Third project" })
                }
              >
                Select third project
              </button>
            </>
          )}
          <button
            type="button"
            data-selected-project-name={selectedProjectName}
            onClick={() =>
              onSelectDatabase({
                name: "instances/primary/databases/app",
                project: selectedProjectName ?? "projects/orders",
              })
            }
          >
            Select app database
          </button>
        </>
      )
    ) : null,
}));

import { ProjectHomePage } from "./ProjectHomePage";

beforeEach(() => {
  vi.clearAllMocks();
  mocks.state.fetchDatabases.mockReset();
  localStorage.clear();
  mocks.missedPermissions = [];
  mocks.probedPermissions = [];
  mocks.dev = true;
  mocks.isSaaSMode = false;
  mocks.state.serverInfo.aiEnabled = true;
  mocks.state.serverInfo.defaultProject = "projects/default";
  mocks.state.projectsByName["projects/orders"].state = State.ACTIVE;
  mocks.state.projectsByName["projects/second"].state = State.ACTIVE;
  mocks.state.hasFeature.mockReturnValue(true);
  mocks.state.hasWorkspacePermission.mockReturnValue(true);
  mocks.state.fetchDatabases.mockResolvedValue({
    databases: [
      create(DatabaseSchema$, {
        name: "instances/primary/databases/default",
        project: "projects/orders",
      }),
    ],
  });
  mocks.state.fetchInstanceList.mockResolvedValue({ instances: [] });
  mocks.state.listIssues.mockResolvedValue({ issues: [] });
  mocks.listRollouts.mockReset();
  mocks.listRollouts.mockResolvedValue({ rollouts: [] });
});

describe("ProjectHomePage", () => {
  test.each(["proposed", "rolled-out"])("keeps project commands available after a change is %s", async (status) => {
    mocks.listRollouts.mockResolvedValue({
      rollouts: status === "rolled-out" ? [{ name: "projects/orders/rollouts/one" }] : [],
    });
    mocks.state.listIssues.mockImplementation(({ find }) => Promise.resolve({
      issues: status === "proposed" && find.typeList
        ? [create(IssueSchema, { name: "projects/orders/issues/change", type: Issue_Type.DATABASE_CHANGE })]
        : [],
    }));
    render(<ProjectHomePage projectId="orders" />);
    await waitFor(() => expect(mocks.listRollouts).toHaveBeenCalledOnce());
    const actions = screen.getByRole("group", { name: "common.actions" });
    expect(within(actions).getByRole("link", { name: "project.home.query-database" }).getAttribute("data-to"))
      .toBe(JSON.stringify({ name: "sql-editor.project", params: { project: "orders" } }));
    expect(within(actions).getByRole("link", { name: "project.home.change-database" }).getAttribute("href"))
      .toBe("workspace.project.plan.detail");
    expect(screen.getAllByRole("link", { name: "project.home.query-database" })).toHaveLength(1);
    expect(screen.getAllByRole("link", { name: "project.home.change-database" })).toHaveLength(1);
  });

  test.each([
    ["bb.plans.create", true, false],
    ["bb.plans.get", true, false],
    ["bb.planCheckRuns.get", true, false],
    ["bb.taskRuns.list", true, false],
    ["bb.issues.create", true, false],
    ["bb.sheets.create", true, false],
    ["bb.databases.list", false, true],
    ["bb.projects.getIamPolicy", false, true],
  ] as const)("gates project commands independently for missing %s", async (permission, query, change) => {
    mocks.missedPermissions = [permission];
    render(<ProjectHomePage projectId="orders" />);
    await screen.findByText("project.home.no-active-issues");
    const actions = screen.getByRole("group", { name: "common.actions" });
    expect(Boolean(within(actions).queryByRole("link", { name: "project.home.query-database" }))).toBe(query);
    expect(Boolean(within(actions).queryByRole("link", { name: "project.home.change-database" }))).toBe(change);
  });

  test("omits the actions row without query or change permissions", async () => {
    mocks.missedPermissions = ["bb.plans.create", "bb.databases.list"];
    render(<ProjectHomePage projectId="orders" />);
    await screen.findByText("project.home.no-active-issues");
    expect(screen.queryByRole("group", { name: "common.actions" })).toBeNull();
  });

  test("places active work and databases before optional project setup", async () => {
    render(<ProjectHomePage projectId="orders" />);
    const setup = await screen.findByRole("region", { name: "project.home.next-step" });
    expect(screen.queryByRole("heading", { level: 1 })).toBeNull();
    for (const name of ["project.home.active-issues", "project.home.databases"]) {
      const work = screen.getByRole("region", { name });
      const section = within(work).getByRole("heading", { level: 2, name });
      expect(section.classList.contains("text-base")).toBe(true);
      expect(work.compareDocumentPosition(setup) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    }
    expect(within(setup).getByText("project.home.next-step-description")).toBeVisible();
    expect(within(setup).queryByRole("link", { name: "project.home.query-database" })).toBeNull();
    expect(within(setup).queryByRole("link", { name: "project.home.change-database" })).toBeNull();
  });

  test("allows explicit querying but not change creation in the default project", async () => {
    mocks.state.serverInfo.defaultProject = "projects/orders";
    render(<ProjectHomePage projectId="orders" />);
    await screen.findByText("project.home.no-active-issues");
    expect(screen.getByRole("link", { name: "project.home.query-database" })).toBeTruthy();
    expect(screen.queryByRole("link", { name: "project.home.change-database" })).toBeNull();
  });

  test("hides the Agent chatbox in self-hosted release builds", async () => {
    mocks.dev = false;
    render(<ProjectHomePage projectId="orders" />);

    expect(
      screen.queryByRole("textbox", { name: "project.home.ai-placeholder" })
    ).toBeNull();
  });

  test("sends a Project starter in a reusable read-only Agent chat", async () => {
    render(<ProjectHomePage projectId="orders" />);

    const starter = await screen.findByTestId("landing-starter-primary");
    const prompt = screen.getByRole("textbox", {
      name: "project.home.ai-placeholder",
    });
    await waitFor(() => expect(starter).toHaveTextContent("project-next"));
    expect(
      starter.compareDocumentPosition(prompt) & Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy();
    fireEvent.click(starter);

    expect(mocks.selectOrCreateChatForContext).toHaveBeenCalledWith(
      "projects/orders",
      expect.objectContaining({ path: expect.any(String) }),
      "workspaces/demo"
    );
    expect(mocks.queueUserMessage).toHaveBeenCalledWith(
      expect.objectContaining({
        chatId: "new-chat",
        text: "agent.landing-starters.project-next",
        runMode: "read-only",
        starterId: "project-next",
      })
    );
    expect(mocks.open).toHaveBeenCalledOnce();
  });

  test("combines active Project work with database and collaboration starters", async () => {
    mocks.state.listIssues.mockImplementation(({ find }) =>
      Promise.resolve({
        issues: find.typeList
          ? []
          : [
              create(IssueSchema, {
                name: "projects/orders/issues/1",
                status: IssueStatus.OPEN,
              }),
            ],
      })
    );
    render(<ProjectHomePage projectId="orders" />);

    await waitFor(() =>
      expect(screen.getByTestId("landing-starter-primary")).toHaveAttribute(
        "data-starter-ids",
        "project-open-blockers,project-next,project-collaborate,project-open-recent,project-propose-change,project-access,project-review"
      )
    );
  });

  test("does not offer recent activity without audit-log permission", async () => {
    mocks.state.listIssues.mockImplementation(({ find }) =>
      Promise.resolve({
        issues: find.typeList
          ? []
          : [
              create(IssueSchema, {
                name: "projects/orders/issues/1",
                status: IssueStatus.OPEN,
              }),
            ],
      })
    );
    mocks.missedPermissions = ["bb.auditLogs.search"];
    render(<ProjectHomePage projectId="orders" />);

    await waitFor(() =>
      expect(screen.getByTestId("landing-starter-primary")).toHaveAttribute(
        "data-starter-ids",
        "project-open-blockers,project-next,project-collaborate,project-propose-change,project-access,project-review"
      )
    );

  });

  test("does not offer recent activity without the audit-log feature", async () => {
    mocks.state.listIssues.mockImplementation(({ find }) =>
      Promise.resolve({
        issues: find.typeList
          ? []
          : [
              create(IssueSchema, {
                name: "projects/orders/issues/1",
                status: IssueStatus.OPEN,
              }),
            ],
      })
    );
    mocks.state.hasFeature.mockReturnValue(false);
    render(<ProjectHomePage projectId="orders" />);

    await waitFor(() =>
      expect(screen.getByTestId("landing-starter-primary")).toHaveAttribute(
        "data-starter-ids",
        "project-open-blockers,project-next,project-collaborate,project-propose-change,project-access,project-review"
      )
    );
  });

  test("checks project-scoped rollout and open database-change Issue state", async () => {
    render(<ProjectHomePage projectId="orders" />);
    await waitFor(() => expect(mocks.listRollouts).toHaveBeenCalledWith({
      parent: "projects/orders",
      pageSize: 1,
      filter: 'task_type in ["DATABASE_MIGRATE"]',
    }, expect.objectContaining({ contextValues: expect.anything() })));
    expect(mocks.listRollouts.mock.calls[0][1].contextValues.get(silentContextKey)).toBe(true);
    expect(mocks.listRollouts).toHaveBeenCalledOnce();
    expect(mocks.state.listIssues).toHaveBeenCalledWith(
      expect.objectContaining({
        find: expect.objectContaining({
          project: "projects/orders",
          typeList: [Issue_Type.DATABASE_CHANGE],
          statusList: [IssueStatus.OPEN],
        }),
        pageSize: 1,
      })
    );
  });

  test("shows archived status without loading active project data", () => {
    mocks.state.projectsByName["projects/orders"].state = State.DELETED;
    render(<ProjectHomePage projectId="orders" />);

    expect(screen.queryByText("projects/orders")).toBeNull();
    expect(screen.getByText("project.home.archived-description")).toBeTruthy();
    expect(screen.queryByRole("region", { name: "project.home.next-step" })).toBeNull();
    expect(screen.queryByRole("textbox", { name: "project.home.ai-placeholder" })).toBeNull();
    expect(mocks.state.fetchDatabases).not.toHaveBeenCalled();
    expect(mocks.state.fetchInstanceList).not.toHaveBeenCalled();
    expect(mocks.state.listIssues).not.toHaveBeenCalled();
    expect(mocks.listRollouts).not.toHaveBeenCalled();
  });

  test("offers database change creation without plan-list permission", async () => {
    mocks.missedPermissions = ["bb.plans.list"];
    render(<ProjectHomePage projectId="orders" />);

    await screen.findByRole("region", { name: "project.home.next-step" });
    const actions = screen.getByRole("group", { name: "common.actions" });
    expect(within(actions).getByRole("link", { name: "project.home.change-database" })).toBeTruthy();
    const query = within(actions).getByRole("link", { name: "project.home.query-database" });
    expect(JSON.parse(query.getAttribute("data-to") ?? "")).toEqual({
      name: "sql-editor.project",
      params: { project: "orders" },
    });
    expect(query.className).not.toContain("bg-primary");
    expect(query).toHaveAttribute("target", "_blank");
    expect(query.querySelectorAll("svg")).toHaveLength(1);
    expect(query.lastElementChild).toHaveClass("lucide-arrow-up-right");
    expect(mocks.probedPermissions).not.toContain("bb.plans.list");
  });

  test("does not infer database readiness without database-list permission", async () => {
    mocks.missedPermissions = ["bb.databases.list"];
    render(<ProjectHomePage projectId="orders" />);

    const next = await screen.findByRole("region", { name: "project.home.next-step" });
    expect(within(next).queryByRole("link", { name: "project.home.change-database" })).toBeNull();
    expect(within(next).queryByRole("link", { name: "project.home.query-database" })).toBeNull();
    expect(mocks.state.fetchDatabases).not.toHaveBeenCalled();
  });

  test("keeps project starter prompts visible while composing a message", async () => {
    render(<ProjectHomePage projectId="orders" />);
    expect(screen.queryByText("projects/orders")).toBeNull();
    await waitFor(() => {
      expect(screen.getByRole("region", { name: "project.home.next-step" })).toBeTruthy();
    });
    const prompt = screen.getByRole("textbox", { name: "project.home.ai-placeholder" });
    expect(screen.getByTestId("landing-starter-primary")).toBeTruthy();
    expect(screen.getByRole("button", { name: "agent.send" }).hasAttribute("disabled")).toBe(true);
    fireEvent.change(prompt, { target: { value: "List databases" } });
    expect(screen.getByTestId("landing-starter-primary")).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));
    expect(mocks.selectOrCreateChatForContext).toHaveBeenCalledWith(
      "projects/orders",
      expect.objectContaining({ path: expect.any(String) }),
      "workspaces/demo"
    );
    expect(mocks.queueUserMessage).toHaveBeenCalledWith(
      expect.objectContaining({ chatId: "new-chat", text: "List databases" })
    );
    expect(mocks.open).toHaveBeenCalledOnce();
    expect((prompt as HTMLTextAreaElement).value).toBe("");
  });

  test("sends an @Project as a one-turn reference without changing the project chat context", async () => {
    render(<ProjectHomePage projectId="orders" />);
    const prompt = screen.getByRole("textbox", {
      name: "project.home.ai-placeholder",
    });

    fireEvent.change(prompt, {
      target: { value: "Compare @", selectionStart: 9 },
    });
    fireEvent.click(screen.getByRole("button", { name: "Select second project" }));

    expect(prompt).toHaveValue("Compare @Second project ");
    expect(document.querySelector("[data-agent-inline-mention]")).toHaveTextContent(
      "@Second project"
    );
    expect(screen.getByTitle("Order service")).toBeVisible();
    expect(screen.queryByTestId("agent-project-reference")).toBeNull();
    expect(screen.getByTestId("landing-starter-primary")).toBeVisible();
    expect(mocks.queueUserMessage).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));

    expect(mocks.selectOrCreateChatForContext).toHaveBeenCalledWith(
      "projects/orders",
      expect.objectContaining({ path: expect.any(String) }),
      "workspaces/demo"
    );
    expect(mocks.queueUserMessage).toHaveBeenCalledWith({
      chatId: "new-chat",
      text: "Compare @Second project",
      page: expect.objectContaining({ path: expect.any(String) }),
      resourceReference: {
        kind: "project",
        name: "projects/second",
        project: "projects/second",
        label: "Second project",
      },
    });

    fireEvent.change(prompt, { target: { value: "Now check this project" } });
    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));
    expect(mocks.queueUserMessage).toHaveBeenLastCalledWith({
      chatId: "new-chat",
      text: "Now check this project",
      page: expect.objectContaining({ path: expect.any(String) }),
    });
  });

  test("sends an @Database reference for one turn without changing project context", () => {
    render(<ProjectHomePage projectId="orders" />);
    const prompt = screen.getByRole("textbox", {
      name: "project.home.ai-placeholder",
    });

    fireEvent.change(prompt, { target: { value: "Check @", selectionStart: 7 } });
    fireEvent.click(screen.getByRole("button", { name: "Select app database" }));

    expect(prompt).toHaveValue("Check @app (primary) ");
    expect(document.querySelector("[data-agent-inline-mention]")).toHaveTextContent(
      "@app (primary)"
    );
    expect(screen.getByTitle("Order service")).toBeVisible();
    expect(mocks.queueUserMessage).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));
    expect(mocks.selectOrCreateChatForContext).toHaveBeenCalledWith(
      "projects/orders",
      expect.objectContaining({ path: expect.any(String) }),
      "workspaces/demo"
    );
    expect(mocks.queueUserMessage).toHaveBeenCalledWith({
      chatId: "new-chat",
      text: "Check @app (primary)",
      page: expect.objectContaining({ path: expect.any(String) }),
      resourceReference: {
        kind: "database",
        name: "instances/primary/databases/app",
        project: "projects/orders",
        label: "app (primary)",
      },
    });

    fireEvent.change(prompt, { target: { value: "Check this project next" } });
    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));
    expect(mocks.queueUserMessage).toHaveBeenLastCalledWith({
      chatId: "new-chat",
      text: "Check this project next",
      page: expect.objectContaining({ path: expect.any(String) }),
    });
  });

  test("clears the draft and staged Project reference when the project context changes", async () => {
    const view = render(<ProjectHomePage projectId="orders" />);
    const prompt = screen.getByRole("textbox", {
      name: "project.home.ai-placeholder",
    });

    fireEvent.change(prompt, {
      target: { value: "Check @", selectionStart: 7 },
    });
    fireEvent.click(screen.getByRole("button", { name: "Select second project" }));
    expect(prompt).toHaveValue("Check @Second project ");
    expect(document.querySelector("[data-agent-inline-mention]")).toHaveTextContent(
      "@Second project"
    );

    view.rerender(<ProjectHomePage projectId="second" />);

    const nextPrompt = screen.getByRole("textbox", {
      name: "project.home.ai-placeholder",
    });
    await waitFor(() => expect(nextPrompt).toHaveValue(""));
    expect(document.querySelector("[data-agent-inline-mention]")).toBeNull();
    expect(screen.getByTitle("Second project")).toBeVisible();
    expect(screen.getByRole("button", { name: "agent.send" })).toBeDisabled();

    fireEvent.change(nextPrompt, { target: { value: "How many databases?" } });
    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));

    expect(mocks.selectOrCreateChatForContext).toHaveBeenCalledWith(
      "projects/second",
      expect.objectContaining({ path: expect.any(String) }),
      "workspaces/demo"
    );
    expect(mocks.queueUserMessage).toHaveBeenLastCalledWith({
      chatId: "new-chat",
      text: "How many databases?",
      page: expect.objectContaining({ path: expect.any(String) }),
    });
  });

  test("clears a staged Project reference when its inline mention is removed", () => {
    render(<ProjectHomePage projectId="orders" />);
    const prompt = screen.getByRole("textbox", {
      name: "project.home.ai-placeholder",
    });
    fireEvent.change(prompt, { target: { value: "@", selectionStart: 1 } });
    fireEvent.click(screen.getByRole("button", { name: "Select second project" }));

    expect(prompt).toHaveValue("@Second project ");
    fireEvent.change(prompt, { target: { value: "Check status" } });
    expect(document.querySelector("[data-agent-inline-mention]")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));

    expect(screen.getByTitle("Order service")).toBeVisible();
    expect(screen.queryByTestId("agent-project-reference")).toBeNull();
    expect(screen.getByTestId("landing-starter-primary")).toBeVisible();
    expect(mocks.queueUserMessage).toHaveBeenLastCalledWith({
      chatId: "new-chat",
      text: "Check status",
      page: expect.objectContaining({ path: expect.any(String) }),
    });
  });

  test("Backspace inside a selected Project removes its whole mention without losing surrounding text", () => {
    render(<ProjectHomePage projectId="orders" />);
    const prompt = screen.getByRole("textbox", {
      name: "project.home.ai-placeholder",
    }) as HTMLTextAreaElement;
    fireEvent.change(prompt, { target: { value: "Compare @", selectionStart: 9 } });
    fireEvent.click(screen.getByRole("button", { name: "Select second project" }));
    fireEvent.change(prompt, { target: { value: "Compare @Second project status" } });
    expect(document.querySelector("[data-agent-inline-mention]")).toHaveTextContent(
      "@Second project"
    );

    prompt.setSelectionRange(15, 15);
    fireEvent.keyDown(prompt, { key: "Backspace" });

    expect(prompt).toHaveValue("Compare status");
    expect(prompt.selectionStart).toBe(8);
    expect(document.querySelector("[data-agent-inline-mention]")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));
    expect(mocks.queueUserMessage).toHaveBeenLastCalledWith({
      chatId: "new-chat",
      text: "Compare status",
      page: expect.objectContaining({ path: expect.any(String) }),
    });
  });

  test("blocks a second Project reference until the first mention is removed", async () => {
    render(<ProjectHomePage projectId="orders" />);
    await screen.findByText("project.home.no-active-issues");
    const prompt = screen.getByRole("textbox", {
      name: "project.home.ai-placeholder",
    });
    fireEvent.change(prompt, { target: { value: "Compare @", selectionStart: 9 } });
    fireEvent.click(screen.getByRole("button", { name: "Select second project" }));

    const secondTrigger = "Compare @Second project and @";
    fireEvent.change(prompt, {
      target: { value: secondTrigger, selectionStart: secondTrigger.length },
    });
    const composer = prompt.closest("form") as HTMLFormElement;
    expect(within(composer).queryByRole("status")).toBeNull();
    expect(within(composer).queryByRole("alert")).toBeNull();
    expect(screen.queryByRole("button", { name: "Select third project" })).toBeNull();
    expect(screen.getByRole("button", { name: "Select app database" })).toHaveAttribute(
      "data-selected-project-name",
      "projects/second"
    );
    expect(prompt).toHaveValue(secondTrigger);
    expect(document.querySelector("[data-agent-inline-mention]")).toHaveTextContent(
      "@Second project"
    );
    expect(screen.getByRole("button", { name: "agent.send" })).toBeDisabled();

    fireEvent.keyDown(prompt, { key: "Escape" });
    expect(within(composer).queryByRole("status")).toBeNull();
    expect(within(composer).queryByRole("alert")).toBeNull();
    expect(prompt).toHaveValue("Compare @Second project and ");
    expect(screen.getByRole("button", { name: "agent.send" })).toBeEnabled();

    const replacementTrigger = "Compare and @";
    fireEvent.change(prompt, {
      target: { value: replacementTrigger, selectionStart: replacementTrigger.length },
    });
    expect(screen.queryByText("agent.resource-picker.one-reference-per-message")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Select third project" }));
    expect(prompt).toHaveValue("Compare and @Third project ");
    expect(screen.getByRole("button", { name: "agent.send" })).toBeEnabled();

    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));
    expect(mocks.queueUserMessage).toHaveBeenLastCalledWith(
      expect.objectContaining({
        text: "Compare and @Third project",
        resourceReference: {
          kind: "project",
          name: "projects/third",
          project: "projects/third",
          label: "Third project",
        },
      })
    );
  });

  test("allows a database reference after a Project and sends both references", () => {
    render(<ProjectHomePage projectId="orders" />);
    const prompt = screen.getByRole("textbox", {
      name: "project.home.ai-placeholder",
    });
    fireEvent.change(prompt, { target: { value: "Compare @", selectionStart: 9 } });
    fireEvent.click(screen.getByRole("button", { name: "Select second project" }));

    const databaseTrigger = "Compare @Second project and @";
    fireEvent.change(prompt, {
      target: { value: databaseTrigger, selectionStart: databaseTrigger.length },
    });
    const database = screen.getByRole("button", { name: "Select app database" });
    expect(database).toHaveAttribute("data-selected-project-name", "projects/second");
    fireEvent.click(database);

    expect(prompt).toHaveValue("Compare @Second project and @app (primary) ");
    expect(screen.getByRole("button", { name: "agent.send" })).toBeEnabled();
    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));
    expect(mocks.queueUserMessage).toHaveBeenLastCalledWith(
      expect.objectContaining({
        text: "Compare @Second project and @app (primary)",
        resourceReferences: [
          {
            kind: "project",
            name: "projects/second",
            project: "projects/second",
            label: "Second project",
          },
          {
            kind: "database",
            name: "instances/primary/databases/app",
            project: "projects/second",
            label: "app (primary)",
          },
        ],
      })
    );
  });

  test("keeps email addresses literal and does not send while the @Project picker is open", () => {
    render(<ProjectHomePage projectId="orders" />);
    const prompt = screen.getByRole("textbox", {
      name: "project.home.ai-placeholder",
    });
    fireEvent.change(prompt, {
      target: { value: "ed@example.com", selectionStart: 14 },
    });
    expect(
      screen.queryByRole("button", { name: "Select second project" })
    ).toBeNull();

    fireEvent.change(prompt, { target: { value: "@", selectionStart: 1 } });
    expect(screen.getByRole("button", { name: "Select second project" })).toBeVisible();
    expect(fireEvent.keyDown(prompt, { key: "Enter", shiftKey: true })).toBe(true);
    expect(fireEvent.keyDown(prompt, { key: "Enter", isComposing: true })).toBe(true);
    expect(fireEvent.keyDown(prompt, { key: "Enter" })).toBe(false);
    expect(mocks.queueUserMessage).not.toHaveBeenCalled();
  });

  test("sends on Enter and keeps Shift+Enter for a new line", async () => {
    render(<ProjectHomePage projectId="orders" />);
    await waitFor(() => expect(screen.getByRole("region", { name: "project.home.next-step" })).toBeTruthy());
    const prompt = screen.getByRole("textbox", { name: "project.home.ai-placeholder" });
    fireEvent.change(prompt, { target: { value: "Explain this project" } });

    expect(prompt.getAttribute("placeholder")).toBe(
      "project.home.ai-placeholder · agent.input-keyboard-hint"
    );
    expect(screen.queryByText("agent.input-keyboard-hint")).toBeNull();
    expect(
      screen.getByTitle("Order service").closest("[data-agent-composer-footer]")
    ).toHaveClass("flex-nowrap", "items-center");
    const shiftEnterWasNotCanceled = fireEvent.keyDown(prompt, { key: "Enter", shiftKey: true });
    expect(shiftEnterWasNotCanceled).toBe(true);
    expect(mocks.selectOrCreateChatForContext).not.toHaveBeenCalled();

    fireEvent.change(prompt, { target: { value: "Explain this\nproject" } });
    const enterWasCanceled = fireEvent.keyDown(prompt, { key: "Enter" });
    expect(enterWasCanceled).toBe(false);
    expect(mocks.selectOrCreateChatForContext).toHaveBeenCalledOnce();
    expect(mocks.queueUserMessage).toHaveBeenCalledWith(
      expect.objectContaining({ text: "Explain this\nproject" })
    );
  });

  test("does not probe SQL select permission for the Agent composer", async () => {
    mocks.missedPermissions = ["bb.sql.select"];
    render(<ProjectHomePage projectId="orders" />);

    expect(mocks.probedPermissions).not.toContain("bb.sql.select");
    expect(screen.getByRole("textbox", { name: "project.home.ai-placeholder" })).toBeTruthy();
    await waitFor(() => expect(screen.getByRole("region", { name: "project.home.next-step" })).toBeTruthy());
  });

  test("opens instance creation from the setup step without duplicating the empty state action", async () => {
    mocks.state.fetchDatabases.mockResolvedValue({ databases: [] });
    render(<ProjectHomePage projectId="orders" />);
    await waitFor(() => {
      expect(screen.getAllByText("project.home.connect").length).toBeGreaterThan(0);
    });
    const action = within(screen.getByRole("region", { name: "project.home.next-step" }))
      .getByRole("link", { name: "project.home.connect" });
    const emptyIssues = await screen.findByText("project.home.no-active-issues");
    expect(action.compareDocumentPosition(emptyIssues) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(action.getAttribute("href")).toBe(
      "workspace.project.instance.create"
    );
    expect(within(screen.getByRole("region", { name: "project.home.databases" }))
      .queryByRole("link", { name: "project.home.connect" })).toBeNull();
  });

  test("suggests managing members for a new project", async () => {
    mocks.state.fetchDatabases.mockResolvedValue({ databases: [] });
    render(<ProjectHomePage projectId="orders" />);
    const next = await screen.findByRole("region", { name: "project.home.next-step" });
    expect(within(next).getByRole("link", { name: "project.home.members" })).toBeTruthy();
    expect(within(next).getByRole("link", { name: "project.home.members" }).getAttribute("href"))
      .toBe("workspace.project.members");
  });

  test("does not suggest managing members without write permission", async () => {
    mocks.missedPermissions = ["bb.projects.setIamPolicy"];
    mocks.state.fetchDatabases.mockResolvedValue({ databases: [] });
    render(<ProjectHomePage projectId="orders" />);
    await screen.findByRole("region", { name: "project.home.next-step" });
    expect(screen.queryByRole("link", { name: "project.home.members" })).toBeNull();
  });

  test("suggests creating a database when an instance exists but no database does", async () => {
    mocks.state.fetchDatabases.mockResolvedValue({ databases: [] });
    mocks.state.fetchInstanceList.mockResolvedValue({
      instances: [{ name: "projects/orders/instances/primary" }],
    });
    render(<ProjectHomePage projectId="orders" />);
    const next = await screen.findByRole("region", { name: "project.home.next-step" });
    const createLink = await within(next).findByRole("link", {
      name: "project.home.create-database",
    });
    expect(JSON.parse(createLink.getAttribute("data-to")!)).toEqual({
      name: "workspace.project.database",
      params: { projectId: "orders" },
      query: { createDatabase: "1" },
    });
    expect(within(screen.getByRole("region", { name: "project.home.databases" }))
      .queryByRole("link", { name: "project.home.create-database" })).toBeNull();
    expect(within(next).queryByRole("link", { name: "project.home.connect" })).toBeNull();
  });

  test("suggests connecting when only a workspace instance exists", async () => {
    mocks.state.fetchDatabases.mockResolvedValue({ databases: [] });
    mocks.state.fetchInstanceList.mockImplementation(async ({ parent }) => ({
      instances: parent ? [] : [{ name: "instances/shared" }],
    }));
    render(<ProjectHomePage projectId="orders" />);
    const next = await screen.findByRole("region", { name: "project.home.next-step" });
    expect(await within(next).findByRole("link", { name: "project.home.connect" })).toBeTruthy();
    expect(within(next).queryByRole("link", { name: "project.home.create-database" })).toBeNull();
    expect(screen.getByText("project.home.no-databases-description")).toBeTruthy();
    expect(screen.queryByText("project.home.no-databases-create-description")).toBeNull();
    expect(mocks.state.fetchInstanceList).toHaveBeenCalledWith(
      expect.objectContaining({ parent: "projects/orders" })
    );
    expect(mocks.state.fetchInstanceList).not.toHaveBeenCalledWith(
      expect.objectContaining({ parent: undefined })
    );
  });

  test("offers transfer first and connect second when unassigned databases exist", async () => {
    mocks.state.fetchDatabases.mockImplementation(async ({ parent }) => ({
      databases: parent === "workspaces/demo"
        ? [create(DatabaseSchema$, {
            name: "instances/shared/databases/existing",
            project: "projects/default",
          })]
        : [],
    }));
    mocks.state.fetchInstanceList.mockImplementation(async ({ parent }) => ({
      instances: parent ? [] : [{ name: "instances/shared" }],
    }));
    render(<ProjectHomePage projectId="orders" />);
    const next = await screen.findByRole("region", { name: "project.home.next-step" });
    const transfer = await within(next).findByRole("link", {
      name: "project.home.transfer-databases",
    });
    const connectLink = await within(next).findByRole("link", {
      name: "project.home.connect",
    });
    expect(JSON.parse(transfer.getAttribute("data-to")!)).toEqual({
      name: "workspace.database",
      query: {
        intro: "prepare-database",
        tip: "transfer-databases-to-project",
        targetProject: "projects/orders",
      },
    });
    expect(transfer.classList.contains("bg-primary")).toBe(true);
    expect(connectLink.classList.contains("bg-primary")).toBe(false);
    expect(within(next).queryByRole("link", { name: "project.home.create-database" })).toBeNull();
    expect(screen.getByText("project.home.no-databases-transfer-connect-description")).toBeTruthy();
    expect(mocks.state.fetchDatabases).toHaveBeenCalledWith(
      expect.objectContaining({
        parent: "workspaces/demo",
        pageSize: 3,
        filter: { project: "projects/default" },
      })
    );
  });

  test("shows up to three informational database names under Transfer", async () => {
    mocks.state.fetchDatabases.mockImplementation(async ({ parent }) => ({
      databases: parent === "workspaces/demo"
        ? ["inventory", "reporting", "billing", "fourth"].map((name) =>
            create(DatabaseSchema$, {
              name: `instances/shared/databases/${name}`,
              project: "projects/default",
            })
          )
        : [],
    }));
    render(<ProjectHomePage projectId="orders" />);
    const next = await screen.findByRole("region", { name: "project.home.next-step" });
    await within(next).findByRole("link", { name: "project.home.transfer-databases" });
    for (const name of ["inventory", "reporting", "billing"]) {
      expect(within(next).getByText(name)).toBeTruthy();
      expect(within(next).queryByRole("link", { name })).toBeNull();
    }
    expect(within(next).queryByText("fourth")).toBeNull();
  });

  test("does not suggest creation when project instance discovery fails but a workspace instance exists", async () => {
    mocks.state.fetchDatabases.mockResolvedValue({ databases: [] });
    mocks.state.fetchInstanceList.mockImplementation(async ({ parent }) => {
      if (parent) throw new Error("unavailable");
      return { instances: [{ name: "instances/shared" }] };
    });
    render(<ProjectHomePage projectId="orders" />);
    await waitFor(() => expect(mocks.state.fetchInstanceList).toHaveBeenCalled());
    expect(screen.queryByRole("link", { name: "project.home.create-database" })).toBeNull();
    expect(screen.queryByRole("link", { name: "project.home.connect" })).toBeNull();
    expect(screen.queryByText("project.home.no-databases-create-description")).toBeNull();
  });

  test("falls back to connecting when transfer discovery fails", async () => {
    mocks.state.fetchDatabases.mockImplementation(async ({ parent }) => {
      if (parent === "workspaces/demo") throw new Error("unavailable");
      return { databases: [] };
    });
    render(<ProjectHomePage projectId="orders" />);
    expect(await screen.findByRole("link", { name: "project.home.connect" })).toBeTruthy();
    expect(screen.queryByRole("link", { name: "project.home.transfer-databases" })).toBeNull();
    expect(screen.getByText("project.home.no-databases-description")).toBeTruthy();
  });

  test("only describes transfer when connecting is not permitted", async () => {
    mocks.missedPermissions = ["bb.instances.create"];
    mocks.state.fetchDatabases.mockImplementation(async ({ parent }) => ({
      databases: parent === "workspaces/demo"
        ? [create(DatabaseSchema$, {
            name: "instances/shared/databases/existing",
            project: "projects/default",
          })]
        : [],
    }));
    render(<ProjectHomePage projectId="orders" />);
    await screen.findByRole("link", { name: "project.home.transfer-databases" });
    const databases = screen.getByRole("region", { name: "project.home.databases" });
    expect(within(databases).getByText("project.home.transfer-databases-description")).toBeTruthy();
    expect(screen.queryByRole("link", { name: "project.home.connect" })).toBeNull();
    expect(screen.queryByText("project.home.no-databases-transfer-description")).toBeNull();
    expect(screen.queryByText("project.home.no-databases-prerequisite")).toBeNull();
  });

  test("keeps transfer and creation for an empty project with its own instance", async () => {
    mocks.state.fetchDatabases.mockImplementation(async ({ parent }) => ({
      databases: parent === "workspaces/demo"
        ? [create(DatabaseSchema$, {
            name: "instances/shared/databases/existing",
            project: "projects/default",
          })]
        : [],
    }));
    mocks.state.fetchInstanceList.mockResolvedValue({
      instances: [{ name: "projects/orders/instances/primary" }],
    });
    render(<ProjectHomePage projectId="orders" />);
    await screen.findByRole("link", { name: "project.home.transfer-databases" });
    expect(await screen.findByRole("link", { name: "project.home.create-database" })).toBeTruthy();
    expect(screen.queryByRole("link", { name: "project.home.connect" })).toBeNull();
    expect(screen.getByText("project.home.no-databases-transfer-description")).toBeTruthy();
  });

  test("offers transfer without permission to list instances", async () => {
    mocks.missedPermissions = ["bb.instances.list"];
    mocks.state.hasWorkspacePermission.mockImplementation(
      (permission) => permission !== "bb.instances.list"
    );
    mocks.state.fetchDatabases.mockImplementation(async ({ parent }) => ({
      databases: parent === "workspaces/demo"
        ? [create(DatabaseSchema$, {
            name: "instances/shared/databases/existing",
            project: "projects/default",
          })]
        : [],
    }));

    render(<ProjectHomePage projectId="orders" />);

    const next = await screen.findByRole("region", { name: "project.home.next-step" });
    expect(await within(next).findByRole("link", {
      name: "project.home.transfer-databases",
    })).toBeTruthy();
    expect(mocks.state.fetchInstanceList).not.toHaveBeenCalled();
    expect(mocks.state.fetchDatabases).toHaveBeenCalledWith(
      expect.objectContaining({ parent: "workspaces/demo" })
    );
  });

  test("offers database creation for an instance before its first sync without polling", async () => {
    const setTimeoutSpy = vi.spyOn(window, "setTimeout");
    mocks.state.fetchDatabases.mockResolvedValue({ databases: [] });
    mocks.state.fetchInstanceList.mockResolvedValue({
      instances: [{ name: "projects/orders/instances/primary" }],
    });
    const view = render(<ProjectHomePage projectId="orders" />);
    try {
      const next = await screen.findByRole("region", { name: "project.home.next-step" });
      const createLink = await within(next).findByRole("link", { name: "project.home.create-database" });
      expect(JSON.parse(createLink.getAttribute("data-to")!)).toEqual({
        name: "workspace.project.database",
        params: { projectId: "orders" },
        query: { createDatabase: "1" },
      });
      expect(screen.getByText("project.home.no-databases-create-description")).toBeTruthy();
      expect(setTimeoutSpy.mock.calls.some(([, delay]) => delay === 5000)).toBe(false);
      expect(mocks.state.fetchDatabases.mock.calls.filter(
        ([request]) => request.parent === "projects/orders"
      )).toHaveLength(1);
    } finally {
      view.unmount();
      setTimeoutSpy.mockRestore();
    }
  });

  test("retries a failed database preview without leaving Project Home", async () => {
    mocks.state.fetchDatabases.mockRejectedValueOnce(new Error("unavailable"));
    mocks.state.fetchDatabases.mockResolvedValueOnce({
      databases: [create(DatabaseSchema$, {
        name: "instances/primary/databases/orders",
        project: "projects/orders",
      })],
    });
    render(<ProjectHomePage projectId="orders" />);

    const databases = screen.getByRole("region", { name: "project.home.databases" });
    const error = await within(databases).findByRole("alert");
    expect(error).toHaveTextContent("project.home.databases-load-error");
    expect(error).toHaveClass("bg-error/10", "text-main");
    const refresh = within(error).getByRole("button", { name: "common.refresh" });
    expect(refresh.closest('[data-slot="alert-footer"]')).not.toBeNull();
    expect(refresh.lastElementChild).toHaveClass("lucide-refresh-cw", "size-3.5");
    fireEvent.click(refresh);

    await within(databases).findByText("orders");
    expect(within(databases).queryByRole("alert")).toBeNull();
    expect(mocks.state.fetchDatabases).toHaveBeenCalledTimes(2);
  });

  test("does not suggest transfer without workspace update permission", async () => {
    mocks.state.fetchDatabases.mockResolvedValue({ databases: [] });
    mocks.state.fetchInstanceList.mockImplementation(async ({ parent }) => ({
      instances: parent ? [] : [{ name: "instances/shared" }],
    }));
    mocks.state.hasWorkspacePermission.mockImplementation(
      (permission) => permission !== "bb.databases.update"
    );
    render(<ProjectHomePage projectId="orders" />);
    const next = await screen.findByRole("region", { name: "project.home.next-step" });
    expect(await within(next).findByRole("link", { name: "project.home.connect" })).toBeTruthy();
    expect(within(next).queryByRole("link", { name: "project.home.create-database" })).toBeNull();
    expect(within(next).queryByRole("link", { name: "project.home.transfer-databases" })).toBeNull();
    expect(mocks.state.fetchDatabases).not.toHaveBeenCalledWith(
      expect.objectContaining({ parent: "workspaces/demo" })
    );
  });

  test("checks only the first project-owned instance", async () => {
    mocks.state.fetchDatabases.mockResolvedValue({ databases: [] });
    mocks.state.fetchInstanceList.mockImplementation(async ({ parent }) => {
      if (parent) return { instances: [], nextPageToken: "" };
      return { instances: [{ name: "instances/shared" }], nextPageToken: "next" };
    });
    render(<ProjectHomePage projectId="orders" />);
    const next = await screen.findByRole("region", { name: "project.home.next-step" });
    expect(await within(next).findByRole("link", { name: "project.home.connect" })).toBeTruthy();
    expect(mocks.state.fetchInstanceList).toHaveBeenCalledWith(
      expect.objectContaining({ parent: "projects/orders", pageSize: 1 })
    );
    expect(mocks.state.fetchInstanceList).not.toHaveBeenCalledWith(
      expect.objectContaining({ parent: undefined, pageSize: 1 })
    );
    expect(mocks.state.fetchInstanceList).toHaveBeenCalledTimes(1);
  });

  test("does not claim a connection is needed when instance discovery fails", async () => {
    mocks.state.fetchDatabases.mockResolvedValue({ databases: [] });
    mocks.state.fetchInstanceList.mockRejectedValue(new Error("unavailable"));
    render(<ProjectHomePage projectId="orders" />);
    await waitFor(() => expect(mocks.state.fetchInstanceList).toHaveBeenCalled());
    const next = screen.getByRole("region", { name: "project.home.next-step" });
    expect(within(next).getByRole("link", { name: "project.home.members" })).toBeTruthy();
    expect(screen.queryByRole("link", { name: "project.home.connect" })).toBeNull();
  });

  test("does not infer instance absence from an incomplete empty page", async () => {
    mocks.state.fetchDatabases.mockResolvedValue({ databases: [] });
    mocks.state.fetchInstanceList.mockResolvedValue({
      instances: [],
      nextPageToken: "next",
    });
    render(<ProjectHomePage projectId="orders" />);
    await waitFor(() => expect(mocks.state.fetchInstanceList).toHaveBeenCalled());
    expect(screen.queryByRole("link", { name: "project.home.connect" })).toBeNull();
    expect(screen.queryByText("project.home.no-databases-description")).toBeNull();
  });

  test("hides transfer previews when transfer permission is revoked", async () => {
    mocks.state.fetchDatabases.mockImplementation(async ({ parent }) => ({
      databases: parent === "workspaces/demo"
        ? [create(DatabaseSchema$, {
            name: "instances/shared/databases/unassigned-preview",
            project: "projects/default",
          })]
        : [],
    }));
    const view = render(<ProjectHomePage projectId="orders" />);
    await screen.findByText("unassigned-preview");
    mocks.state.hasWorkspacePermission.mockImplementation(
      (permission) => permission !== "bb.databases.update"
    );
    view.rerender(<ProjectHomePage projectId="orders" />);
    expect(screen.queryByText("unassigned-preview")).toBeNull();
    expect(screen.queryByRole("link", { name: "project.home.transfer-databases" })).toBeNull();
    expect(await screen.findByRole("link", { name: "project.home.connect" })).toBeTruthy();
  });

  test("does not carry transfer names into another project's loading state", async () => {
    mocks.state.fetchDatabases.mockImplementation(async ({ parent }) => ({
      databases: parent === "workspaces/demo"
        ? [create(DatabaseSchema$, {
            name: "instances/shared/databases/unassigned-preview",
            project: "projects/default",
          })]
        : [],
    }));
    const view = render(<ProjectHomePage projectId="orders" />);
    await screen.findByText("unassigned-preview");
    mocks.state.fetchDatabases.mockImplementation(() => new Promise(() => {}));
    view.rerender(<ProjectHomePage projectId="second" />);
    expect(screen.queryByText("unassigned-preview")).toBeNull();
    expect(screen.queryByRole("link", { name: "project.home.transfer-databases" })).toBeNull();
  });

  test("does not suggest connecting when the member cannot create instances", async () => {
    mocks.missedPermissions = ["bb.instances.create"];
    mocks.state.fetchDatabases.mockResolvedValue({ databases: [] });
    render(<ProjectHomePage projectId="orders" />);
    await waitFor(() => expect(mocks.state.fetchInstanceList).toHaveBeenCalled());
    expect(screen.queryByRole("link", { name: "project.home.connect" })).toBeNull();
  });

  test("does not infer project instance state without project list permission", async () => {
    mocks.missedPermissions = ["bb.instances.list"];
    mocks.state.hasWorkspacePermission.mockReturnValue(false);
    mocks.state.fetchDatabases.mockResolvedValue({ databases: [] });
    render(<ProjectHomePage projectId="orders" />);

    await waitFor(() => expect(mocks.state.fetchDatabases).toHaveBeenCalled());
    expect(mocks.state.fetchInstanceList).not.toHaveBeenCalled();
    expect(screen.queryByRole("link", { name: "project.home.connect" })).toBeNull();
    expect(screen.queryByRole("link", { name: "project.home.create-database" })).toBeNull();
    expect(screen.getByRole("link", { name: "project.home.members" })).toBeTruthy();
  });

  test("does not infer emptiness from an error or offer project instances for the default project", async () => {
    mocks.state.fetchDatabases.mockRejectedValueOnce(new Error("unavailable"));
    const view = render(<ProjectHomePage projectId="orders" />);
    await waitFor(() =>
      expect(screen.getByText("project.home.databases-load-error")).toBeTruthy()
    );
    expect(screen.queryByText("project.home.connect")).toBeNull();
    view.unmount();

    mocks.state.serverInfo.defaultProject = "projects/orders";
    mocks.state.fetchDatabases.mockResolvedValue({ databases: [] });
    render(<ProjectHomePage projectId="orders" />);
    await waitFor(() => expect(mocks.state.fetchDatabases).toHaveBeenCalled());
    expect(screen.queryByText("project.home.connect")).toBeNull();
  });

  test("hides the Agent region when AI is not enabled", async () => {
    mocks.state.serverInfo.aiEnabled = false;
    render(<ProjectHomePage projectId="orders" />);
    expect(screen.queryByRole("textbox", { name: "project.home.ai-placeholder" })).toBeNull();
    await waitFor(() => expect(screen.getByText("default")).toBeTruthy());
  });

  test("uses the project page top inset and available width without Agent", async () => {
    mocks.state.serverInfo.aiEnabled = false;
    render(<ProjectHomePage projectId="orders" />);
    await waitFor(() => expect(screen.getByRole("region", { name: "project.home.next-step" })).toBeTruthy());

    expect(screen.getByRole("group", { name: "common.actions" }).classList.contains("py-2")).toBe(false);

    const work = screen.getByRole("region", { name: "project.home.next-step" });
    expect(work.parentElement?.classList.contains("lg:max-w-5xl")).toBe(false);
  });

  test("groups actions with databases below the Agent composer", async () => {
    render(<ProjectHomePage projectId="orders" />);
    await waitFor(() => expect(screen.getByRole("region", { name: "project.home.next-step" })).toBeTruthy());

    const actions = screen.getByRole("group", { name: "common.actions" });
    const composer = screen.getByRole("textbox", { name: "project.home.ai-placeholder" });
    expect(screen.getByRole("region", { name: "project.home.databases" })).toContainElement(actions);
    expect(composer.compareDocumentPosition(actions) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(actions.classList.contains("min-w-0")).toBe(true);
    expect(screen.queryByRole("button", { name: "project.home.ask-ai" })).toBeNull();
  });

  test("does not reuse the previous project's database result during navigation", async () => {
    const view = render(<ProjectHomePage projectId="orders" />);
    await waitFor(() => expect(screen.getByRole("region", { name: "project.home.next-step" })).toBeTruthy());

    mocks.state.fetchDatabases.mockImplementation(() => new Promise(() => {}));
    view.rerender(<ProjectHomePage projectId="second" />);
    expect(screen.getByRole("link", { name: "project.home.query-database" })).toHaveAttribute("data-to",
      JSON.stringify({ name: "sql-editor.project", params: { project: "second" } }));
    expect(screen.queryByRole("region", { name: "project.home.next-step" })).toBeNull();
    expect(screen.queryByText("project.home.connect")).toBeNull();
    await waitFor(() =>
      expect(screen.getByText("project.home.no-active-issues")).toBeTruthy()
    );
  });

  test("shows member-related issues and accessible database context", async () => {
    const review = create(IssueSchema, {
      name: "projects/orders/issues/review",
      title: "Review migration",
      status: IssueStatus.OPEN,
      updateTime: create(TimestampSchema, { seconds: 1760000000n }),
    });
    mocks.state.listIssues.mockImplementation(({ find }) =>
      Promise.resolve({ issues: find.currentApprover ? [review] : [] })
    );
    mocks.state.fetchDatabases.mockResolvedValue({
      databases: [
        create(DatabaseSchema$, {
          name: "instances/primary/databases/orders",
          project: "projects/orders",
          effectiveEnvironment: "environments/prod",
          instanceResource: create(InstanceResourceSchema, { engine: Engine.POSTGRES, title: "Primary instance" }),
        }),
      ],
    });

    render(<ProjectHomePage projectId="orders" />);
    await waitFor(() => expect(screen.getByText("Review migration")).toBeTruthy());
    expect(screen.getByRole("heading", { name: "landing.awaiting-approval" })).toBeTruthy();
    const activeIssues = screen.getByRole("region", {
      name: "landing.awaiting-approval",
    });
    expect(activeIssues.querySelector("[data-slot='issue-status-icon']")).toBeTruthy();
    expect(within(activeIssues).queryByText("common.issue")).toBeNull();
    expect(screen.getByText("orders")).toBeTruthy();
    expect(screen.getByText("Production")).toBeTruthy();
    expect(screen.getByText("Primary instance")).toBeTruthy();
    expect(screen.getByRole("region", { name: "landing.awaiting-approval" })).toBeTruthy();
    expect(screen.getByRole("region", { name: "project.home.databases" })).toBeTruthy();
    expect(await screen.findByRole("region", { name: "project.home.next-step" })).toBeTruthy();
    expect(screen.getByRole("textbox", { name: "project.home.ai-placeholder" })).toBeTruthy();
    expect(mocks.state.listIssues).toHaveBeenCalledWith(
      expect.objectContaining({
        find: expect.objectContaining({
          currentApprover: "users/alice",
          approvalStatus: ApprovalStatus.PENDING,
        }),
      })
    );
    expect(mocks.state.listIssues).toHaveBeenCalledWith(
      expect.objectContaining({
        find: expect.objectContaining({
          creator: "users/alice",
          statusList: [IssueStatus.OPEN],
        }),
      })
    );
    expect(mocks.listRollouts).toHaveBeenCalledOnce();
  });

  test("approvals take priority over duplicate created issues without hiding other work", async () => {
    const issues = ["Review", "Second", "Third", "Fourth", "Created"].map((title, i) =>
      create(IssueSchema, {
        name: "projects/orders/issues/" + (i + 1),
        title,
        creator: "users/alice",
        status: IssueStatus.OPEN,
      })
    );
    mocks.state.listIssues.mockImplementation(({ find }) =>
      Promise.resolve({
        issues: find.currentApprover
          ? issues.slice(0, 4)
          : find.creator ? [issues[0], issues[4]] : [],
      })
    );
    render(<ProjectHomePage projectId="orders" />);
    const approvals = await screen.findByRole("region", {
      name: "landing.awaiting-approval",
    });
    expect(within(approvals).getByText("Review")).toBeVisible();
    expect(within(approvals).getAllByRole("listitem")).toHaveLength(3);
    expect(screen.getAllByText("Review")).toHaveLength(1);
    const created = screen.getByRole("region", {
      name: "landing.created-issues",
    });
    expect(within(created).getByText("Created")).toBeVisible();
    expect(within(created).getByText("project.home.view-all")).toHaveAttribute(
      "data-to",
      expect.stringContaining("creator:alice%40example.com")
    );
    const databases = screen.getByRole("region", {
      name: "project.home.databases",
    });
    expect(
      approvals.compareDocumentPosition(created) &
        Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy();
    expect(
      created.compareDocumentPosition(databases) &
        Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy();
  });

  test("aligns linked and read-only issue icons with the same title line", async () => {
    mocks.missedPermissions = ["bb.plans.get"];
    const issues = ["Open issue", "Restricted plan"].map((title, index) =>
      create(IssueSchema, {
        name: `projects/orders/issues/${index + 1}`,
        title,
        plan: index ? "projects/orders/plans/1" : "",
        creator: "users/alice",
        status: IssueStatus.OPEN,
      })
    );
    mocks.state.listIssues.mockImplementation(({ find }) =>
      Promise.resolve({ issues: find.creator ? issues : [] })
    );
    render(<ProjectHomePage projectId="orders" />);
    const link = (await screen.findByText("Open issue")).closest("a");
    expect(link).toBeTruthy();
    const restricted = screen.getByText("Restricted plan");
    expect(restricted.closest("a")).toBeNull();
    for (const row of [link, restricted.parentElement?.parentElement]) {
      expect(row).toHaveClass("items-start");
      expect(row).not.toHaveClass("outline-item");
    }
  });

  test("shows distinct borderless destination links beside both preview headings", async () => {
    const issue = create(IssueSchema, {
      name: "projects/orders/issues/one",
      title: "Recent change",
      creator: "users/alice",
      status: IssueStatus.OPEN,
    });
    mocks.state.listIssues.mockImplementation(({ find }) =>
      Promise.resolve({ issues: find.creator ? [issue] : [] })
    );
    render(<ProjectHomePage projectId="orders" />);
    await waitFor(() => expect(screen.getByText("Recent change")).toBeTruthy());
    const recent = screen.getByRole("region", { name: "landing.created-issues" });
    const databases = screen.getByRole("region", { name: "project.home.databases" });
    const issuesLink = within(recent).getByRole("link", { name: "project.home.view-all" });
    const databasesLink = within(databases).getByRole("link", { name: "project.home.view-all" });
    expect(issuesLink.getAttribute("href")).toBe("workspace.project.issue");
    expect(databasesLink.getAttribute("href")).toBe("workspace.project.database");
    expect(recent.firstElementChild?.contains(issuesLink)).toBe(true);
    expect(databases.firstElementChild?.contains(databasesLink)).toBe(true);
    expect(issuesLink.classList.contains("border")).toBe(false);
    expect(databasesLink.classList.contains("border")).toBe(false);
    expect(issuesLink.classList.contains("outline-item")).toBe(false);
    expect(databasesLink.classList.contains("outline-item")).toBe(false);
  });

  test("keeps completed issues and the empty Issues link off Home", async () => {
    const done = create(IssueSchema, {
      name: "projects/orders/issues/done",
      title: "Completed request",
      creator: "users/alice",
      status: IssueStatus.DONE,
    });
    mocks.state.listIssues.mockImplementation(({ find }) =>
      Promise.resolve({ issues: find.creator ? [done] : [] })
    );

    render(<ProjectHomePage projectId="orders" />);
    await waitFor(() => expect(screen.getByText("project.home.no-active-issues")).toBeTruthy());
    expect(screen.queryByText("Completed request")).toBeNull();
    expect(
      within(screen.getByRole("region", { name: "project.home.active-issues" }))
        .queryByRole("link", { name: "project.home.view-all" })
    ).toBeNull();
  });

  test("hides the project Issues link without list permission", async () => {
    mocks.missedPermissions = ["bb.issues.list"];
    render(<ProjectHomePage projectId="orders" />);
    await waitFor(() => expect(mocks.state.fetchDatabases).toHaveBeenCalled());
    expect(
      within(screen.getByRole("region", { name: "project.home.active-issues" }))
        .queryByRole("link", { name: "project.home.view-all" })
    ).toBeNull();
  });

  test("distinguishes failed active issue discovery from permission denial", async () => {
    mocks.state.listIssues.mockRejectedValue(new Error("network unavailable"));
    const view = render(<ProjectHomePage projectId="orders" />);
    const issues = screen.getByRole("region", { name: "project.home.active-issues" });

    const error = await within(issues).findByRole("alert");
    expect(error).toHaveTextContent("project.home.active-issues-load-error");
    expect(error).toHaveClass("bg-error/10", "text-main");
    const retry = within(error).getByRole("button", { name: "common.retry" });
    expect(retry.closest('[data-slot="alert-footer"]')).not.toBeNull();
    expect(retry).toHaveClass("min-h-7", "whitespace-normal");
    expect(retry.lastElementChild).toHaveClass("lucide-refresh-cw", "size-3.5", "shrink-0");
    expect(retry.lastChild).toBe(retry.querySelector("svg"));
    expect(within(issues).queryByText("project.home.active-issues-unavailable")).toBeNull();
    expect(within(issues).queryByText("project.home.no-active-issues")).toBeNull();
    view.unmount();

    mocks.state.listIssues.mockRejectedValue(new ConnectError("denied", Code.PermissionDenied));
    render(<ProjectHomePage projectId="orders" />);
    const denied = screen.getByRole("region", { name: "project.home.active-issues" });
    expect(await within(denied).findByText("project.home.active-issues-unavailable")).toBeTruthy();
    expect(within(denied).queryByRole("alert")).toBeNull();
    expect(within(denied).queryByRole("button", { name: "common.retry" })).toBeNull();
  });

  test("retains successful active issues while retrying only the failed request", async () => {
    const review = create(IssueSchema, {
      name: "projects/orders/issues/review",
      title: "Available review",
      status: IssueStatus.OPEN,
    });
    let resolveRetry: ((response: { issues: ReturnType<typeof create<typeof IssueSchema>>[] }) => void) | undefined;
    let creatorAttempts = 0;
    mocks.state.listIssues.mockImplementation(({ find }) => {
      if (find.currentApprover) return Promise.resolve({ issues: [review] });
      if (!find.creator) return Promise.resolve({ issues: [] });
      creatorAttempts += 1;
      if (creatorAttempts === 1) return Promise.reject(new Error("network unavailable"));
      return new Promise((resolve) => { resolveRetry = resolve; });
    });
    render(<ProjectHomePage projectId="orders" />);
    const issues = screen.getByRole("region", { name: "project.home.active-issues" });
    expect(await within(issues).findByText("Available review")).toBeTruthy();
    const warning = within(issues).getByRole("alert");
    expect(warning).toHaveTextContent("project.home.active-issues-partial");
    expect(warning).toHaveClass("bg-warning/10", "text-main");
    const retry = within(warning).getByRole("button", { name: "common.retry" });
    fireEvent.click(retry);
    fireEvent.click(retry);
    expect(within(issues).getByText("Available review")).toBeTruthy();
    expect(retry).toBeDisabled();
    await waitFor(() => expect(creatorAttempts).toBe(2));
    expect(mocks.state.listIssues.mock.calls.filter(([request]) => request.find.currentApprover)).toHaveLength(1);
    resolveRetry?.({ issues: [] });
    await waitFor(() => expect(within(issues).queryByText("project.home.active-issues-partial")).toBeNull());
    expect(within(issues).getByText("Available review")).toBeTruthy();
  });

  test("does not report an empty active issue list after a partial failure", async () => {
    mocks.state.listIssues.mockImplementation(({ find }) =>
      find.currentApprover
        ? Promise.reject(new Error("network unavailable"))
        : Promise.resolve({ issues: [] })
    );
    render(<ProjectHomePage projectId="orders" />);
    const issues = screen.getByRole("region", { name: "project.home.active-issues" });
    expect(await within(issues).findByText("project.home.active-issues-partial")).toBeTruthy();
    expect(within(issues).queryByText("project.home.no-active-issues")).toBeNull();
  });

  test("ignores active issue retries after switching projects", async () => {
    let resolveRetry: ((response: { issues: ReturnType<typeof create<typeof IssueSchema>>[] }) => void) | undefined;
    let attempts = 0;
    mocks.state.listIssues.mockImplementation(({ find }) => {
      if (find.project !== "projects/orders" || !find.currentApprover) return Promise.resolve({ issues: [] });
      attempts += 1;
      if (attempts === 1) return Promise.reject(new Error("network unavailable"));
      return new Promise((resolve) => { resolveRetry = resolve; });
    });
    const view = render(<ProjectHomePage projectId="orders" />);
    const issues = screen.getByRole("region", { name: "project.home.active-issues" });
    fireEvent.click(await within(issues).findByRole("button", { name: "common.retry" }));
    await waitFor(() => expect(resolveRetry).toBeDefined());
    view.rerender(<ProjectHomePage projectId="second" />);
    resolveRetry?.({ issues: [create(IssueSchema, { name: "projects/orders/issues/stale", title: "Stale issue", status: IssueStatus.OPEN })] });
    await waitFor(() => expect(within(issues).getByText("project.home.no-active-issues")).toBeTruthy());
    expect(screen.queryByText("Stale issue")).toBeNull();
  });

  test("shows an honest database empty state and connects only when eligible", async () => {
    mocks.state.fetchDatabases.mockResolvedValue({ databases: [] });
    render(<ProjectHomePage projectId="orders" />);
    await waitFor(() => expect(screen.getByText("project.home.no-databases")).toBeTruthy());
    expect((await screen.findByRole("link", { name: "project.home.connect" })).getAttribute("href")).toContain("workspace.project.instance");
    expect(
      within(screen.getByRole("region", { name: "project.home.databases" }))
        .queryByRole("link", { name: "project.home.view-all" })
    ).toBeNull();
  });

  test("explains the database prerequisite without a read-only connect action", async () => {
    mocks.missedPermissions = ["bb.instances.create"];
    mocks.state.fetchDatabases.mockResolvedValue({ databases: [] });
    render(<ProjectHomePage projectId="orders" />);
    await waitFor(() =>
      expect(screen.getByText("project.home.no-databases-prerequisite")).toBeTruthy()
    );
    expect(screen.queryByRole("link", { name: "project.home.connect" })).toBeNull();
  });

  test("does not query protected previews without their permissions", async () => {
    mocks.missedPermissions = ["bb.databases.get", "bb.issues.get"];
    render(<ProjectHomePage projectId="orders" />);
    expect(mocks.state.fetchDatabases).not.toHaveBeenCalled();
    expect(mocks.state.listIssues).not.toHaveBeenCalled();
    expect(screen.getByText("project.home.databases-unavailable")).toBeTruthy();
  });

  test("does not query the database preview without list permission", async () => {
    mocks.missedPermissions = ["bb.databases.list"];
    render(<ProjectHomePage projectId="orders" />);
    expect(mocks.state.fetchDatabases).not.toHaveBeenCalled();
    expect(screen.getByText("project.home.databases-unavailable")).toBeTruthy();
    const databases = screen.getByRole("region", { name: "project.home.databases" });
    expect(within(databases).queryByRole("alert")).toBeNull();
    expect(within(databases).queryByRole("button", { name: "common.refresh" })).toBeNull();
    expect(
      within(screen.getByRole("region", { name: "project.home.databases" })).queryByRole("link", { name: "project.home.view-all" })
    ).toBeNull();
  });

  test("does not show another project's recent work during navigation", async () => {
    const issue = create(IssueSchema, {
      name: "projects/orders/issues/42",
      title: "Orders change",
      creator: "users/alice",
    });
    mocks.state.listIssues.mockImplementation(({ find }) =>
      Promise.resolve({ issues: find.creator ? [issue] : [] })
    );
    const view = render(<ProjectHomePage projectId="orders" />);
    await waitFor(() => expect(screen.getByText("Orders change")).toBeTruthy());

    mocks.state.listIssues.mockImplementation(() => new Promise(() => {}));
    view.rerender(<ProjectHomePage projectId="second" />);
    expect(screen.queryByText("Orders change")).toBeNull();
    await waitFor(() => expect(screen.getByText("default")).toBeTruthy());
  });

  test("replaces shortcuts with project setup steps", async () => {
    mocks.state.fetchDatabases.mockResolvedValue({ databases: [] });
    render(<ProjectHomePage projectId="orders" />);
    const next = await screen.findByRole("region", { name: "project.home.next-step" });
    expect((await within(next).findByRole("link", { name: "project.home.connect" })).getAttribute("href")).toBe(
      "workspace.project.instance.create"
    );
    expect(within(next).getByRole("link", { name: "project.home.members" })).toBeTruthy();
    expect(screen.queryByRole("region", { name: "project.home.shortcuts" })).toBeNull();
    expect(screen.queryByRole("button", { name: "project.home.customize" })).toBeNull();
    expect(
      within(screen.getByRole("region", { name: "project.home.databases" })).queryByRole("link", {
        name: "project.home.connect",
      })
    ).toBeNull();
  });

  test("keeps commands outside optional setup for a query-focused onboarding goal", async () => {
    localStorage.setItem(
      storageKeyWorkspaceSetupGuideScenario("workspaces/demo", "alice@example.com"),
      JSON.stringify("query-data")
    );
    render(<ProjectHomePage projectId="orders" />);
    const next = await screen.findByRole("region", { name: "project.home.next-step" });
    expect(within(next).getAllByRole("link").map((link) => link.textContent)).toEqual([
      "project.home.members",
    ]);
    const actions = screen.getByRole("group", { name: "common.actions" });
    expect(within(actions).getAllByRole("link").map((link) => link.textContent)).toEqual([
      "project.home.query-database",
      "project.home.change-database",
    ]);
  });

  test("shows database change after database creation, but hides setup after a submitted change", async () => {
    const accessIssue = create(IssueSchema, {
      name: "projects/orders/issues/access",
      title: "Access request",
      status: IssueStatus.OPEN,
    });
    mocks.state.listIssues.mockImplementation(({ find }) =>
      Promise.resolve({ issues: find.typeList ? [] : [accessIssue] })
    );
    const view = render(<ProjectHomePage projectId="orders" />);
    await screen.findByRole("region", { name: "project.home.next-step" });
    expect(screen.getByRole("link", { name: "project.home.change-database" }).getAttribute("href"))
      .toBe("workspace.project.plan.detail");
    expect(mocks.listRollouts).toHaveBeenCalledOnce();
    expect(screen.getByRole("region", { name: "project.home.next-step" })).toBeTruthy();
    view.unmount();

    mocks.listRollouts.mockResolvedValue({
      rollouts: [{ name: "projects/orders/rollouts/change" }],
    });
    render(<ProjectHomePage projectId="orders" />);
    await waitFor(() => expect(screen.queryByRole("region", { name: "project.home.next-step" })).toBeNull());
    expect(screen.getByRole("link", { name: "project.home.change-database" })).toBeTruthy();
    expect(screen.getByRole("link", { name: "project.home.query-database" })).toBeTruthy();
  });

  test("hides first-change guidance when a database change Issue is open", async () => {
    mocks.state.listIssues.mockImplementation(({ find }) =>
      Promise.resolve({
        issues: find.typeList?.includes(Issue_Type.DATABASE_CHANGE)
          ? [
              create(IssueSchema, {
                name: "projects/orders/issues/change",
                type: Issue_Type.DATABASE_CHANGE,
                status: IssueStatus.OPEN,
              }),
            ]
          : [],
      })
    );
    render(<ProjectHomePage projectId="orders" />);
    const next = await screen.findByRole("region", { name: "project.home.next-step" });
    await waitFor(() => expect(mocks.listRollouts).toHaveBeenCalledOnce());
    expect(
      within(next).queryByRole("link", { name: "project.home.change-database" })
    ).toBeNull();
    expect(
      within(next).queryByRole("link", { name: "project.home.query-database" })
    ).toBeNull();
    expect(mocks.listRollouts).toHaveBeenCalledOnce();
  });

  test("keeps setup available when rollout discovery is unavailable", async () => {
    mocks.listRollouts.mockRejectedValue(new Error("Unavailable"));
    render(<ProjectHomePage projectId="orders" />);
    const next = await screen.findByRole("region", { name: "project.home.next-step" });
    expect(within(next).getByRole("link", { name: "project.home.members" })).toBeTruthy();
    expect(screen.getByRole("link", { name: "project.home.change-database" })).toBeTruthy();
  });

  test("keeps creation available without rollout-list permission", async () => {
    mocks.missedPermissions = ["bb.rollouts.list"];
    render(<ProjectHomePage projectId="orders" />);
    await screen.findByRole("region", { name: "project.home.next-step" });
    expect(screen.getByRole("link", { name: "project.home.change-database" })).toBeTruthy();
    expect(mocks.listRollouts).not.toHaveBeenCalled();
  });
});
