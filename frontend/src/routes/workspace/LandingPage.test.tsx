import {
  type CallOptions,
  Code,
  ConnectError,
  createContextValues,
} from "@connectrpc/connect";
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { silentContextKey } from "@/api/context-key";
import { authInterceptor } from "@/api/middlewares/authInterceptorMiddleware";
import {
  INSTANCE_ROUTE_DASHBOARD,
  PROJECT_V1_ROUTE_DASHBOARD,
  SETTING_ROUTE_WORKSPACE_GENERAL,
  WORKSPACE_ROUTE_IDENTITY_PROVIDERS,
  WORKSPACE_ROUTE_SQL_REVIEW,
} from "@/app/router/handles";
import { ApprovalStatus, IssueStatus } from "@/types/proto-es/v1/common_pb";
import { storageKeyQuickAccess } from "@/utils/storage-keys";
import { LandingPage } from "./LandingPage";

const mocks = vi.hoisted(() => ({
  aiEnabled: true as boolean | undefined,
  canConfigureAI: true,
  canSearchAuditLogs: true,
  canListWorkspaceInstances: true,
  canListWorkspaceDatabases: true,
  hasAuditLogFeature: true,
  chatRunning: false,
  queuedUserMessage: null as { chatId: string } | null,
  selectOrCreateChatForContext: vi.fn(() => ({ id: "workspace-chat" })),
  lastVisitProjectPath: "",
  openAgent: vi.fn(),
  push: vi.fn(),
  queueUserMessage: vi.fn(),
  listIssues: vi.fn(),
  hasWorkspacePermission: vi.fn(),
  hasProjectPermission: vi.fn(),
  loadProjectIamPolicy: vi.fn(),
  searchProjects: vi.fn(),
  listInstances: vi.fn(),
  listDatabases: vi.fn(),
  workspace: { name: "workspaces/acme", title: "Acme workspace" },
  dev: true,
  isSaaSMode: false,
}));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => undefined },
  useTranslation: () => ({
    t: (key: string, options?: { name?: string }) =>
      options?.name ? `${key}: ${options.name}` : key,
  }),
}));

vi.mock("@/app/router", () => ({
  router: {
    push: mocks.push,
    currentRoute: {
      value: {
        name: "workspace.home",
        fullPath: "/",
        requiredPermissions: [],
      },
    },
  },
}));

vi.mock("@/utils/featureGates", () => ({
  isSaaSOrDev: (isSaaSMode: boolean) => isSaaSMode || mocks.dev,
}));

vi.mock("@/api", () => ({
  projectServiceClientConnect: { searchProjects: mocks.searchProjects },
  instanceServiceClientConnect: { listInstances: mocks.listInstances },
  databaseServiceClientConnect: { listDatabases: mocks.listDatabases },
}));

vi.mock("@/components/RouterLink", () => ({
  RouterLink: ({ children, to, className }: { children: ReactNode; to: unknown; className?: string }) => (
    <a href="#" className={className} data-route={JSON.stringify(to)}>{children}</a>
  ),
}));

vi.mock("@/components/ui/quick-link", () => ({
  QuickLinkButton: ({ children }: { children: ReactNode }) => (
    <button type="button">{children}</button>
  ),
  QuickLinkLink: ({ children }: { children: ReactNode }) => (
    <a>{children}</a>
  ),
}));

vi.mock("@/hooks/useAppState", () => ({
  useOptionalCurrentUser: () => ({
    name: "users/creator",
    email: "creator@example.com",
  }),
  useServerState: () => ({ isSaaSMode: mocks.isSaaSMode, version: "", changelogURL: "" }),
  usePlanFeature: () => mocks.hasAuditLogFeature,
  useWorkspacePermission: (permission: string) => {
    if (permission === "bb.auditLogs.search") return mocks.canSearchAuditLogs;
    if (permission === "bb.instances.list") return mocks.canListWorkspaceInstances;
    if (permission === "bb.databases.list") return mocks.canListWorkspaceDatabases;
    return mocks.canConfigureAI;
  },
  useWorkspace: () => mocks.workspace,
}));

vi.mock("@/hooks/useRecentVisit", () => ({
  useRecentVisit: () => ({ lastVisitProjectPath: mocks.lastVisitProjectPath }),
}));

vi.mock("@/modules/agent/store/agent", () => ({
  selectHasRunningChat: () => mocks.chatRunning,
  useAgentStore: Object.assign(
    (selector: (state: object) => unknown) =>
      selector({ queuedUserMessage: mocks.queuedUserMessage, preferences: { sendWithEnter: true, tokenLimitPerRun: 60000, openingBehavior: "landing" } }),
    {
      getState: () => ({
        selectOrCreateChatForContext: mocks.selectOrCreateChatForContext,
        open: mocks.openAgent,
        queueUserMessage: mocks.queueUserMessage,
        queuedUserMessage: mocks.queuedUserMessage,
        preferences: { sendWithEnter: true, tokenLimitPerRun: 60000, openingBehavior: "landing" },
      }),
    }
  ),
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
                  onSelectProject({ name: "projects/orders", title: "Orders" })
                }
              >
                Select Orders project
              </button>
              <button
                type="button"
                onClick={() =>
                  onSelectProject({ name: "projects/billing", title: "Billing" })
                }
              >
                Select Billing project
              </button>
            </>
          )}
          <button
            type="button"
            data-selected-project-name={selectedProjectName}
            onClick={() =>
              onSelectDatabase({
                name: "instances/primary/databases/orders",
                project: selectedProjectName ?? "projects/orders",
              })
            }
          >
            Select Orders database
          </button>
        </>
      )
    ) : null,
}));

vi.mock("./WorkspaceLandingGettingStarted", () => ({
  WorkspaceLandingGettingStarted: () => null,
}));

vi.mock("@/stores/app", () => ({
  useAppStore: Object.assign(
    (selector: (state: object) => unknown) =>
      selector({
        listIssues: mocks.listIssues,
        hasWorkspacePermission: mocks.hasWorkspacePermission,
        hasProjectPermission: mocks.hasProjectPermission,
        loadProjectIamPolicy: mocks.loadProjectIamPolicy,
        projectsByName: {
          "projects/orders": { name: "projects/orders", title: "Orders" },
          "projects/billing": { name: "projects/billing", title: "Billing" },
        },
        serverInfo: { aiEnabled: mocks.aiEnabled },
      }),
    {
      getState: () => ({
        getOrFetchProjectByName: async () => ({
          name: "projects/project-sample",
          title: "Sample project",
        }),
      }),
    }
  ),
}));

beforeEach(() => {
  mocks.aiEnabled = true;
  mocks.canConfigureAI = true;
  mocks.canSearchAuditLogs = true;
  mocks.canListWorkspaceInstances = true;
  mocks.canListWorkspaceDatabases = true;
  mocks.hasAuditLogFeature = true;
  mocks.chatRunning = false;
  mocks.dev = true;
  mocks.isSaaSMode = false;
  mocks.queuedUserMessage = null;
  mocks.lastVisitProjectPath = "";
  mocks.workspace = { name: "workspaces/acme", title: "Acme workspace" };
  mocks.selectOrCreateChatForContext.mockClear();
  mocks.openAgent.mockClear();
  mocks.queueUserMessage.mockClear();
  mocks.push.mockClear();
  mocks.listIssues.mockReset().mockResolvedValue({ issues: [] });
  mocks.hasWorkspacePermission.mockReset().mockReturnValue(false);
  mocks.hasProjectPermission.mockReset().mockReturnValue(false);
  mocks.loadProjectIamPolicy.mockReset().mockResolvedValue(undefined);
  mocks.searchProjects.mockReset();
  mocks.listInstances.mockReset();
  mocks.listDatabases.mockReset();
  mocks.searchProjects.mockResolvedValue({ projects: [] });
  mocks.listInstances.mockResolvedValue({ instances: [] });
  mocks.listDatabases.mockResolvedValue({ databases: [] });
  localStorage.clear();
});

afterEach(cleanup);

describe("LandingPage", () => {
  describe("quick-link customization", () => {
    const storageKey = storageKeyQuickAccess("creator@example.com");

    const openCustomization = async (config: string[]) => {
      localStorage.setItem(storageKey, JSON.stringify(config));
      render(<LandingPage />);
      fireEvent.click(screen.getByRole("button", { name: "project.home.customize" }));
      return screen.findByRole("dialog", { name: "landing.quick-link.manage" });
    };

    test("omits SSO from SaaS quick links even when previously selected", async () => {
      mocks.isSaaSMode = true;
      const sheet = await openCustomization([
        PROJECT_V1_ROUTE_DASHBOARD,
        WORKSPACE_ROUTE_IDENTITY_PROVIDERS,
      ]);
      expect(screen.queryByText("settings.sidebar.sso")).toBeNull();
      expect(
        within(sheet).queryByRole("checkbox", { name: "settings.sidebar.sso" })
      ).toBeNull();
    });

    test("names selected and available checkboxes and persists keyboard selection changes", async () => {
      const sheet = await openCustomization([
        PROJECT_V1_ROUTE_DASHBOARD,
        WORKSPACE_ROUTE_SQL_REVIEW,
      ]);
      const projects = within(sheet).getByRole("checkbox", { name: "common.projects" });
      const instances = within(sheet).getByRole("checkbox", { name: "common.instances" });
      expect(projects).toHaveAttribute("aria-checked", "true");
      expect(instances).toHaveAttribute("aria-checked", "false");
      for (const checkbox of within(sheet).getAllByRole("checkbox")) {
        expect(checkbox).toHaveAccessibleName();
      }

      instances.focus();
      fireEvent.keyDown(instances, { key: " ", code: "Space" });
      fireEvent.keyUp(instances, { key: " ", code: "Space" });
      expect(JSON.parse(localStorage.getItem(storageKey)!)).toEqual([
        PROJECT_V1_ROUTE_DASHBOARD,
        WORKSPACE_ROUTE_SQL_REVIEW,
        INSTANCE_ROUTE_DASHBOARD,
      ]);

      const selectedProjects = within(sheet).getByRole("checkbox", { name: "common.projects" });
      selectedProjects.focus();
      fireEvent.keyDown(selectedProjects, { key: " ", code: "Space" });
      fireEvent.keyUp(selectedProjects, { key: " ", code: "Space" });
      expect(JSON.parse(localStorage.getItem(storageKey)!)).toEqual([
        WORKSPACE_ROUTE_SQL_REVIEW,
        INSTANCE_ROUTE_DASHBOARD,
      ]);
    });

    test("keeps the final quick link selected when its label is activated", async () => {
      const sheet = await openCustomization([PROJECT_V1_ROUTE_DASHBOARD]);
      const projects = within(sheet).getByRole("checkbox", { name: "common.projects" });
      expect(projects).toHaveAttribute("aria-disabled", "true");
      fireEvent.click(within(sheet).getByText("common.projects"));
      expect(JSON.parse(localStorage.getItem(storageKey)!)).toEqual([
        PROJECT_V1_ROUTE_DASHBOARD,
      ]);
    });

    test("toggles selection through the associated item labels without duplicating links", async () => {
      const sheet = await openCustomization([
        PROJECT_V1_ROUTE_DASHBOARD,
        WORKSPACE_ROUTE_SQL_REVIEW,
      ]);
      fireEvent.click(within(sheet).getByText("common.instances"));
      expect(JSON.parse(localStorage.getItem(storageKey)!)).toEqual([
        PROJECT_V1_ROUTE_DASHBOARD,
        WORKSPACE_ROUTE_SQL_REVIEW,
        INSTANCE_ROUTE_DASHBOARD,
      ]);
      fireEvent.click(within(sheet).getByText("common.projects"));
      expect(JSON.parse(localStorage.getItem(storageKey)!)).toEqual([
        WORKSPACE_ROUTE_SQL_REVIEW,
        INSTANCE_ROUTE_DASHBOARD,
      ]);
    });

    test("moves selected links in either direction without changing selection and restores their order", async () => {
      const config = [
        PROJECT_V1_ROUTE_DASHBOARD,
        WORKSPACE_ROUTE_SQL_REVIEW,
        SETTING_ROUTE_WORKSPACE_GENERAL,
      ];
      const sheet = await openCustomization(config);
      const projectsUp = within(sheet).getByRole("button", {
        name: "landing.quick-link.move-up: common.projects",
      });
      expect(projectsUp).toBeDisabled();
      expect(within(sheet).getByRole("button", {
        name: "landing.quick-link.move-down: settings.sidebar.general",
      })).toBeDisabled();

      fireEvent.click(within(sheet).getByRole("button", {
        name: "landing.quick-link.move-down: common.projects",
      }));
      expect(JSON.parse(localStorage.getItem(storageKey)!)).toEqual([
        WORKSPACE_ROUTE_SQL_REVIEW,
        PROJECT_V1_ROUTE_DASHBOARD,
        SETTING_ROUTE_WORKSPACE_GENERAL,
      ]);
      fireEvent.click(within(sheet).getByRole("button", {
        name: "landing.quick-link.move-up: settings.sidebar.general",
      }));
      const reordered = [
        WORKSPACE_ROUTE_SQL_REVIEW,
        SETTING_ROUTE_WORKSPACE_GENERAL,
        PROJECT_V1_ROUTE_DASHBOARD,
      ];
      expect(JSON.parse(localStorage.getItem(storageKey)!)).toEqual(reordered);
      expect(within(sheet).getAllByRole("checkbox", { checked: true })
        .map((checkbox) => checkbox.getAttribute("aria-label"))).toEqual([
        "sql-review.title",
        "settings.sidebar.general",
        "common.projects",
      ]);

      cleanup();
      render(<LandingPage />);
      fireEvent.click(screen.getByRole("button", { name: "project.home.customize" }));
      const reopened = await screen.findByRole("dialog", { name: "landing.quick-link.manage" });
      expect(within(reopened).getAllByRole("checkbox", { checked: true })
        .map((checkbox) => checkbox.getAttribute("aria-label"))).toEqual([
        "sql-review.title",
        "settings.sidebar.general",
        "common.projects",
      ]);
    });

    test("preserves drag reordering for selected links", async () => {
      const sheet = await openCustomization([
        PROJECT_V1_ROUTE_DASHBOARD,
        WORKSPACE_ROUTE_SQL_REVIEW,
      ]);
      const rows = sheet.querySelectorAll("[draggable='true']");
      fireEvent.dragStart(rows[0]);
      fireEvent.dragEnter(rows[1]);
      fireEvent.dragEnd(rows[0]);
      expect(JSON.parse(localStorage.getItem(storageKey)!)).toEqual([
        WORKSPACE_ROUTE_SQL_REVIEW,
        PROJECT_V1_ROUTE_DASHBOARD,
      ]);
    });
  });

  test("hides the Agent chatbox in self-hosted release builds", () => {
    mocks.dev = false;
    render(<LandingPage />);

    expect(
      screen.queryByRole("textbox", { name: "landing.ai-placeholder" })
    ).not.toBeInTheDocument();
    expect(mocks.searchProjects).not.toHaveBeenCalled();
    expect(mocks.listInstances).not.toHaveBeenCalled();
    expect(mocks.listDatabases).not.toHaveBeenCalled();
  });

  test("offers a starter above the empty composer and sends it in a read-only chat", async () => {
    render(<LandingPage />);

    const prompt = screen.getByRole("textbox", {
      name: "landing.ai-placeholder",
    });
    const starter = screen.getByTestId("landing-starter-primary");
    await waitFor(() =>
      expect(starter).toHaveTextContent("workspace-setup-first")
    );
    expect(
      starter.compareDocumentPosition(prompt) & Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy();

    fireEvent.click(starter);

    expect(mocks.selectOrCreateChatForContext).toHaveBeenCalledWith(
      "workspaces/acme",
      expect.objectContaining({ path: expect.any(String) }),
      "workspaces/acme"
    );
    expect(mocks.queueUserMessage).toHaveBeenCalledWith({
      chatId: "workspace-chat",
      text: "agent.landing-starters.workspace-setup-first",
      page: expect.objectContaining({ path: expect.any(String) }),
      runMode: "read-only",
      starterId: "workspace-setup-first",
    });
    expect(mocks.openAgent).toHaveBeenCalledOnce();
  });

  test("keeps starters available while composing without discarding the draft", () => {
    render(<LandingPage />);
    const prompt = screen.getByRole("textbox", {
      name: "landing.ai-placeholder",
    });
    fireEvent.change(prompt, { target: { value: "My unfinished question" } });

    fireEvent.click(screen.getByTestId("landing-starter-primary"));

    expect(prompt).toHaveValue("My unfinished question");
    expect(mocks.queueUserMessage).toHaveBeenCalledWith(
      expect.objectContaining({
        text: expect.stringMatching(/^agent\.landing-starters\./),
        runMode: "read-only",
      })
    );
  });

  test("updates workspace starters when setup resources are found", async () => {
    mocks.searchProjects.mockResolvedValue({
      projects: [{ name: "projects/orders" }],
    });
    render(<LandingPage />);

    await waitFor(() =>
      expect(screen.getByTestId("landing-starter-primary")).toHaveAttribute(
        "data-starter-ids",
        "workspace-attention,workspace-recent"
      )
    );
  });

  test("uses minimal resource reads to discover workspace setup", async () => {
    render(<LandingPage />);

    await waitFor(() =>
      expect(mocks.searchProjects).toHaveBeenCalledWith(
        expect.objectContaining({
          filter: 'exclude_default == true && state == "ACTIVE"',
          pageSize: 1,
        }),
        expect.any(Object)
      )
    );
    expect(mocks.listInstances).toHaveBeenCalledWith(
      expect.objectContaining({ pageSize: 1, showDeleted: false }),
      expect.any(Object)
    );
    expect(mocks.listDatabases).toHaveBeenCalledWith(
      expect.objectContaining({
        parent: "workspaces/acme",
        pageSize: 1,
        showDeleted: false,
      }),
      expect.any(Object)
    );
    for (const probe of [
      mocks.searchProjects,
      mocks.listInstances,
      mocks.listDatabases,
    ]) {
      expect(probe.mock.calls[0][1].contextValues.get(silentContextKey)).toBe(true);
    }
  });

  test.each([
    { instances: false, databases: true },
    { instances: true, databases: false },
    { instances: false, databases: false },
  ])(
    "skips unauthorized workspace probes without assuming setup is empty (%j)",
    async ({ instances, databases }) => {
      mocks.canListWorkspaceInstances = instances;
      mocks.canListWorkspaceDatabases = databases;

      await act(async () => {
        render(<LandingPage />);
      });

      expect(mocks.searchProjects).toHaveBeenCalledOnce();
      expect(mocks.listInstances).toHaveBeenCalledTimes(Number(instances));
      expect(mocks.listDatabases).toHaveBeenCalledTimes(Number(databases));
      expect(screen.getByTestId("landing-starter-primary")).toHaveAttribute(
        "data-starter-ids",
        "workspace-attention,workspace-recent"
      );
    }
  );

  test.each([
    {
      probe: "searchProjects",
      method: "SearchProjects",
      service: "ProjectService",
    },
    { probe: "listInstances", method: "ListInstances", service: "InstanceService" },
    { probe: "listDatabases", method: "ListDatabases", service: "DatabaseService" },
  ] as const)(
    "keeps a rejected optional $probe probe on the landing page",
    async ({ probe, method, service }) => {
      const denied = authInterceptor(async () => {
        throw new ConnectError("permission denied", Code.PermissionDenied);
      });
      mocks[probe].mockImplementation((_request, options?: CallOptions) =>
        denied({
          contextValues: options?.contextValues ?? createContextValues(),
          method: { name: method },
          service: { typeName: `bytebase.v1.${service}` },
        } as never)
      );

      await act(async () => {
        render(<LandingPage />);
      });

      expect(mocks[probe]).toHaveBeenCalledOnce();
      expect(mocks.push).not.toHaveBeenCalled();
      expect(screen.getByTestId("landing-starter-primary")).toHaveAttribute(
        "data-starter-ids",
        "workspace-attention,workspace-recent"
      );
    }
  );

  test("does not assume a workspace needs setup when resource discovery is incomplete", async () => {
    mocks.searchProjects.mockRejectedValue(new Error("permission denied"));
    render(<LandingPage />);

    await waitFor(() =>
      expect(screen.getByTestId("landing-starter-primary")).toHaveAttribute(
        "data-starter-ids",
        "workspace-attention,workspace-recent"
      )
    );
  });

  test("does not offer workspace recent activity without audit-log access", async () => {
    mocks.listInstances.mockResolvedValue({
      instances: [{ name: "instances/primary" }],
    });
    mocks.canSearchAuditLogs = false;
    render(<LandingPage />);

    await waitFor(() =>
      expect(screen.getByTestId("landing-starter-primary")).toHaveAttribute(
        "data-starter-ids",
        "workspace-attention"
      )
    );
  });

  test("sends a prompt in a reusable workspace-bound Agent chat", async () => {
    render(<LandingPage />);

    expect(
      screen.queryByRole("heading", { name: "Acme workspace" })
    ).not.toBeInTheDocument();
    expect(screen.getByText("landing.quick-link.yours")).toBeVisible();
    expect(screen.getByText("settings.sidebar.general")).toBeVisible();
    expect(screen.getByTitle("Acme workspace")).toBeVisible();
    expect(
      screen.queryByRole("button", { name: "project.home.ask-ai" })
    ).not.toBeInTheDocument();

    fireEvent.change(screen.getByRole("textbox", { name: "landing.ai-placeholder" }), {
      target: { value: "  Show the projects in this workspace  " },
    });
    expect(screen.getByTestId("landing-starter-primary")).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));

    expect(mocks.selectOrCreateChatForContext).toHaveBeenCalledWith(
      "workspaces/acme",
      expect.objectContaining({ path: expect.any(String) }),
      "workspaces/acme"
    );
    expect(mocks.queueUserMessage).toHaveBeenCalledWith({
      chatId: "workspace-chat",
      text: "Show the projects in this workspace",
      page: expect.objectContaining({ path: expect.any(String) }),
    });
    expect(mocks.openAgent).toHaveBeenCalledOnce();
    expect(screen.getByRole("textbox", { name: "landing.ai-placeholder" })).toHaveValue("");
  });

  test("stages a Project from @ as a one-turn workspace-chat reference", () => {
    render(<LandingPage />);
    const prompt = screen.getByRole("textbox", {
      name: "landing.ai-placeholder",
    });

    fireEvent.change(prompt, {
      target: { value: "Check @", selectionStart: 7 },
    });
    fireEvent.click(screen.getByRole("button", { name: "Select Orders project" }));

    expect(prompt).toHaveValue("Check @Orders ");
    expect(document.querySelector("[data-agent-inline-mention]")).toHaveTextContent(
      "@Orders"
    );
    expect(screen.getByTitle("Acme workspace")).toBeVisible();
    expect(screen.queryByTestId("agent-project-reference")).toBeNull();
    expect(screen.getByTestId("landing-starter-primary")).toBeVisible();
    expect(mocks.queueUserMessage).not.toHaveBeenCalled();

    fireEvent.change(prompt, {
      target: { value: "Check @Orders database status" },
    });
    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));

    expect(mocks.selectOrCreateChatForContext).toHaveBeenCalledWith(
      "workspaces/acme",
      expect.objectContaining({ path: expect.any(String) }),
      "workspaces/acme"
    );
    expect(mocks.queueUserMessage).toHaveBeenCalledWith({
      chatId: "workspace-chat",
      text: "Check @Orders database status",
      page: expect.objectContaining({ path: expect.any(String) }),
      resourceReference: {
        kind: "project",
        name: "projects/orders",
        project: "projects/orders",
        label: "Orders",
      },
    });
  });

  test("stages a Database from @ without changing workspace chat context", () => {
    render(<LandingPage />);
    const prompt = screen.getByRole("textbox", {
      name: "landing.ai-placeholder",
    });

    fireEvent.change(prompt, {
      target: { value: "Check @", selectionStart: 7 },
    });
    fireEvent.click(screen.getByRole("button", { name: "Select Orders database" }));

    expect(prompt).toHaveValue("Check @orders (primary) ");
    expect(document.querySelector("[data-agent-inline-mention]")).toHaveTextContent(
      "@orders (primary)"
    );
    expect(screen.getByTitle("Acme workspace")).toBeVisible();
    expect(mocks.queueUserMessage).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));
    expect(mocks.selectOrCreateChatForContext).toHaveBeenCalledWith(
      "workspaces/acme",
      expect.objectContaining({ path: expect.any(String) }),
      "workspaces/acme"
    );
    expect(mocks.queueUserMessage).toHaveBeenCalledWith({
      chatId: "workspace-chat",
      text: "Check @orders (primary)",
      page: expect.objectContaining({ path: expect.any(String) }),
      resourceReference: {
        kind: "database",
        name: "instances/primary/databases/orders",
        project: "projects/orders",
        label: "orders (primary)",
      },
    });
  });

  test("clears the Project reference when its inline mention is removed", () => {
    render(<LandingPage />);
    const prompt = screen.getByRole("textbox", {
      name: "landing.ai-placeholder",
    });
    fireEvent.change(prompt, { target: { value: "@", selectionStart: 1 } });
    fireEvent.click(screen.getByRole("button", { name: "Select Orders project" }));

    expect(prompt).toHaveValue("@Orders ");
    fireEvent.change(prompt, { target: { value: "Show project status" } });
    expect(document.querySelector("[data-agent-inline-mention]")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));

    expect(screen.getByTitle("Acme workspace")).toBeVisible();
    expect(screen.getByTestId("landing-starter-primary")).toBeVisible();
    expect(mocks.queueUserMessage).toHaveBeenLastCalledWith({
      chatId: "workspace-chat",
      text: "Show project status",
      page: expect.objectContaining({ path: expect.any(String) }),
    });
  });

  test("Backspace after a selected Project removes the whole mention and its separator", () => {
    render(<LandingPage />);
    const prompt = screen.getByRole("textbox", {
      name: "landing.ai-placeholder",
    }) as HTMLTextAreaElement;
    fireEvent.change(prompt, { target: { value: "Check @", selectionStart: 7 } });
    fireEvent.click(screen.getByRole("button", { name: "Select Orders project" }));

    expect(prompt).toHaveValue("Check @Orders ");
    prompt.setSelectionRange(prompt.value.length, prompt.value.length);
    fireEvent.keyDown(prompt, { key: "Backspace" });

    expect(prompt).toHaveValue("Check ");
    expect(prompt.selectionStart).toBe(6);
    expect(document.querySelector("[data-agent-inline-mention]")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));
    expect(mocks.queueUserMessage).toHaveBeenLastCalledWith({
      chatId: "workspace-chat",
      text: "Check",
      page: expect.objectContaining({ path: expect.any(String) }),
    });
  });

  test.each([
    { name: "Option+Backspace", key: "Backspace", altKey: true },
    { name: "Command+Backspace", key: "Backspace", metaKey: true },
    { name: "Control+Delete", key: "Delete", ctrlKey: true },
  ])("$name inside a selected Project removes the whole mention", (shortcut) => {
    render(<LandingPage />);
    const prompt = screen.getByRole("textbox", {
      name: "landing.ai-placeholder",
    }) as HTMLTextAreaElement;
    fireEvent.change(prompt, { target: { value: "Check @", selectionStart: 7 } });
    fireEvent.click(screen.getByRole("button", { name: "Select Orders project" }));

    prompt.setSelectionRange(9, 9);
    fireEvent.keyDown(prompt, shortcut);

    expect(prompt).toHaveValue("Check ");
    expect(prompt.selectionStart).toBe(6);
    expect(document.querySelector("[data-agent-inline-mention]")).toBeNull();
  });

  test("clears the draft and Project reference when the workspace changes", async () => {
    const view = render(<LandingPage />);
    const prompt = screen.getByRole("textbox", {
      name: "landing.ai-placeholder",
    });
    fireEvent.change(prompt, { target: { value: "Check @", selectionStart: 7 } });
    fireEvent.click(screen.getByRole("button", { name: "Select Orders project" }));
    expect(prompt).toHaveValue("Check @Orders ");
    expect(document.querySelector("[data-agent-inline-mention]")).toHaveTextContent(
      "@Orders"
    );

    mocks.workspace = { name: "workspaces/other", title: "Other workspace" };
    view.rerender(<LandingPage />);

    const newPrompt = screen.getByRole("textbox", {
      name: "landing.ai-placeholder",
    });
    await waitFor(() => expect(newPrompt).toHaveValue(""));
    expect(document.querySelector("[data-agent-inline-mention]")).toBeNull();
    expect(screen.queryByRole("button", { name: "Select Orders project" })).toBeNull();
    expect(screen.getByRole("button", { name: "agent.send" })).toBeDisabled();
    expect(screen.getByTitle("Other workspace")).toBeVisible();

    fireEvent.change(newPrompt, { target: { value: "Show workspace status" } });
    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));
    expect(mocks.selectOrCreateChatForContext).toHaveBeenCalledWith(
      "workspaces/other",
      expect.objectContaining({ path: expect.any(String) }),
      "workspaces/other"
    );
    expect(mocks.queueUserMessage).toHaveBeenLastCalledWith({
      chatId: "workspace-chat",
      text: "Show workspace status",
      page: expect.objectContaining({ path: expect.any(String) }),
    });
  });

  test("blocks a second Project reference until the first mention is removed", () => {
    render(<LandingPage />);
    const prompt = screen.getByRole("textbox", {
      name: "landing.ai-placeholder",
    });
    fireEvent.change(prompt, { target: { value: "Check @", selectionStart: 7 } });
    fireEvent.click(screen.getByRole("button", { name: "Select Orders project" }));

    const secondTrigger = "Check @Orders and @";
    fireEvent.change(prompt, {
      target: { value: secondTrigger, selectionStart: secondTrigger.length },
    });
    expect(screen.queryByRole("status")).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.queryByRole("button", { name: "Select Billing project" })).toBeNull();
    expect(screen.getByRole("button", { name: "Select Orders database" })).toHaveAttribute(
      "data-selected-project-name",
      "projects/orders"
    );
    expect(prompt).toHaveValue(secondTrigger);
    expect(document.querySelector("[data-agent-inline-mention]")).toHaveTextContent(
      "@Orders"
    );
    expect(screen.getByRole("button", { name: "agent.send" })).toBeDisabled();

    fireEvent.keyDown(prompt, { key: "Escape" });
    expect(screen.queryByRole("status")).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(prompt).toHaveValue("Check @Orders and ");
    expect(screen.getByRole("button", { name: "agent.send" })).toBeEnabled();

    const replacementTrigger = "Check and @";
    fireEvent.change(prompt, {
      target: { value: replacementTrigger, selectionStart: replacementTrigger.length },
    });
    expect(screen.queryByText("agent.resource-picker.one-reference-per-message")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Select Billing project" }));
    expect(prompt).toHaveValue("Check and @Billing ");
    expect(screen.getByRole("button", { name: "agent.send" })).toBeEnabled();

    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));
    expect(mocks.queueUserMessage).toHaveBeenLastCalledWith(
      expect.objectContaining({
        text: "Check and @Billing",
        resourceReference: {
          kind: "project",
          name: "projects/billing",
          project: "projects/billing",
          label: "Billing",
        },
      })
    );
  });

  test("allows a database reference after a Project and sends both references", () => {
    render(<LandingPage />);
    const prompt = screen.getByRole("textbox", {
      name: "landing.ai-placeholder",
    });
    fireEvent.change(prompt, { target: { value: "Check @", selectionStart: 7 } });
    fireEvent.click(screen.getByRole("button", { name: "Select Orders project" }));

    const databaseTrigger = "Check @Orders and @";
    fireEvent.change(prompt, {
      target: { value: databaseTrigger, selectionStart: databaseTrigger.length },
    });
    const database = screen.getByRole("button", { name: "Select Orders database" });
    expect(database).toHaveAttribute("data-selected-project-name", "projects/orders");
    fireEvent.click(database);

    expect(prompt).toHaveValue("Check @Orders and @orders (primary) ");
    expect(screen.getByRole("button", { name: "agent.send" })).toBeEnabled();
    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));
    expect(mocks.queueUserMessage).toHaveBeenLastCalledWith(
      expect.objectContaining({
        text: "Check @Orders and @orders (primary)",
        resourceReferences: [
          {
            kind: "project",
            name: "projects/orders",
            project: "projects/orders",
            label: "Orders",
          },
          {
            kind: "database",
            name: "instances/primary/databases/orders",
            project: "projects/orders",
            label: "orders (primary)",
          },
        ],
      })
    );
  });

  test("keeps an email address literal instead of opening the Project picker", () => {
    render(<LandingPage />);
    const prompt = screen.getByRole("textbox", {
      name: "landing.ai-placeholder",
    });
    fireEvent.change(prompt, {
      target: { value: "ed@example.com", selectionStart: 14 },
    });

    expect(prompt).toHaveValue("ed@example.com");
    expect(
      screen.queryByRole("button", { name: "Select Orders project" })
    ).not.toBeInTheDocument();
  });

  test("does not send an @ trigger while the Project picker is open", () => {
    render(<LandingPage />);
    const prompt = screen.getByRole("textbox", {
      name: "landing.ai-placeholder",
    });
    fireEvent.change(prompt, { target: { value: "@", selectionStart: 1 } });

    expect(
      screen.getByRole("button", { name: "Select Orders project" })
    ).toBeVisible();
    expect(fireEvent.keyDown(prompt, { key: "Enter", shiftKey: true })).toBe(true);
    expect(fireEvent.keyDown(prompt, { key: "Enter" })).toBe(false);
    expect(mocks.queueUserMessage).not.toHaveBeenCalled();
  });

  test("shows the keyboard hint and sends only on unmodified Enter", () => {
    render(<LandingPage />);
    const prompt = screen.getByRole("textbox", { name: "landing.ai-placeholder" });
    expect(prompt).toHaveAttribute(
      "placeholder",
      "landing.ai-placeholder · agent.input-keyboard-hint"
    );
    expect(screen.queryByText("agent.input-keyboard-hint")).not.toBeInTheDocument();
    expect(
      screen.getByTitle("Acme workspace").closest("[data-agent-composer-footer]")
    ).toHaveClass("flex-nowrap", "items-center");
    fireEvent.change(prompt, { target: { value: "Workspace\nprojects" } });

    expect(fireEvent.keyDown(prompt, { key: "Enter", shiftKey: true })).toBe(true);
    expect(mocks.selectOrCreateChatForContext).not.toHaveBeenCalled();
    expect(fireEvent.keyDown(prompt, { key: "Enter" })).toBe(false);
    expect(mocks.queueUserMessage).toHaveBeenCalledWith(
      expect.objectContaining({ text: "Workspace\nprojects" })
    );
  });

  test.each([false, true, undefined])(
    "self-hosted admins see neither composer nor setup when AI is %s",
    (value) => {
      mocks.dev = false;
      mocks.aiEnabled = value;
      render(<LandingPage />);
      expect(
        screen.queryByRole("textbox", { name: "landing.ai-placeholder" })
      ).toBeNull();
      expect(screen.queryByText("landing.task-heading")).toBeNull();
      expect(screen.queryByText("landing.ai-setup.title")).toBeNull();
      expect(screen.queryByText("landing.ai-setup.action")).toBeNull();
    }
  );

  test("pending approvals are scoped to the viewer across projects even without AI", async () => {
    mocks.dev = false;
    mocks.aiEnabled = false;
    mocks.listIssues.mockResolvedValue({
      issues: [
        {
          name: "projects/orders/issues/22",
          title: "Approve orders",
          status: IssueStatus.OPEN,
        },
      ],
    });
    render(<LandingPage />);
    const approvals = await screen.findByRole("region", {
      name: "landing.awaiting-approval",
    });
    expect(within(approvals).getByText("Orders")).toBeVisible();
    expect(within(approvals).getByRole("link", { name: /Approve orders/ })).toBeVisible();
    expect(mocks.loadProjectIamPolicy).not.toHaveBeenCalled();
    expect(mocks.listIssues).toHaveBeenCalledWith(
      expect.objectContaining({
        pageSize: 3,
        find: expect.objectContaining({
          project: "projects/-",
          currentApprover: "users/creator",
          statusList: [IssueStatus.OPEN],
          approvalStatus: ApprovalStatus.PENDING,
        }),
      })
    );
  });

  test.each(["bb.plans.get", "bb.planCheckRuns.get", "bb.taskRuns.list"])(
    "only disables links to plans in projects missing %s",
    async (missing) => {
      mocks.listIssues.mockResolvedValue({
        issues: [
          {
            name: "projects/orders/issues/1",
            title: "Change orders",
            plan: "projects/orders/plans/1",
            status: IssueStatus.OPEN,
          },
          {
            name: "projects/billing/issues/2",
            title: "Change billing",
            plan: "projects/billing/plans/2",
            status: IssueStatus.OPEN,
          },
          {
            name: "projects/orders/issues/3",
            title: "Access orders",
            status: IssueStatus.OPEN,
          },
        ],
      });
      const { rerender } = render(<LandingPage />);
      const approvals = within(await screen.findByRole("region", {
        name: "landing.awaiting-approval",
      }));
      expect(approvals.getByText("Change orders").closest("a")).toBeNull();
      expect(approvals.getByText("Change billing").closest("a")).toBeNull();
      expect(approvals.getByRole("link", { name: /Access orders/ })).toBeVisible();
      await waitFor(() => {
        expect(mocks.loadProjectIamPolicy).toHaveBeenCalledWith(
          "projects/orders",
          true
        );
        expect(mocks.loadProjectIamPolicy).toHaveBeenCalledWith(
          "projects/billing",
          true
        );
      });

      mocks.hasProjectPermission.mockImplementation(
        (project: { name: string }, permission: string) =>
          project.name !== "projects/orders" || permission !== missing
      );
      rerender(<LandingPage />);
      expect(approvals.getByText("Change orders").closest("a")).toBeNull();
      expect(approvals.getByRole("link", { name: /Change billing/ })).toBeVisible();
      expect(mocks.loadProjectIamPolicy).toHaveBeenCalledTimes(2);
    }
  );

  test("workspace-wide plan access needs no project policy requests", async () => {
    mocks.hasWorkspacePermission.mockReturnValue(true);
    mocks.listIssues.mockResolvedValue({
      issues: [{
        name: "projects/orders/issues/1",
        title: "Change orders",
        plan: "projects/orders/plans/1",
        status: IssueStatus.OPEN,
      }],
    });
    render(<LandingPage />);
    expect(await screen.findByRole("link", { name: /Change orders/ })).toBeVisible();
    expect(mocks.loadProjectIamPolicy).not.toHaveBeenCalled();
  });

  test("retries a failed approvals preview and hides empty results", async () => {
    mocks.listIssues.mockRejectedValueOnce(new Error("offline"));
    render(<LandingPage />);
    fireEvent.click(
      await screen.findByRole("button", { name: "common.retry" })
    );
    await waitFor(() =>
      expect(screen.queryByText("landing.awaiting-approval")).toBeNull()
    );
    expect(mocks.listIssues).toHaveBeenCalledTimes(3);
  });

  test("shows cross-project created items below approvals, deduplicated with approvals priority", async () => {
    mocks.listIssues.mockImplementation(({ find }) => {
      if (find.currentApprover) {
        return Promise.resolve({
          issues: [
            {
              name: "projects/orders/issues/1",
              title: "Shared approval and created",
              status: IssueStatus.OPEN,
            },
            {
              name: "projects/billing/issues/2",
              title: "Review billing",
              status: IssueStatus.OPEN,
            },
          ],
        });
      }
      if (find.creator) {
        return Promise.resolve({
          issues: [
            {
              name: "projects/orders/issues/1",
              title: "Shared approval and created",
              status: IssueStatus.OPEN,
            },
            {
              name: "projects/orders/issues/3",
              title: "Created in orders",
              status: IssueStatus.OPEN,
            },
            {
              name: "projects/billing/issues/4",
              title: "Created in billing",
              status: IssueStatus.OPEN,
            },
            {
              name: "projects/orders/issues/5",
              title: "Third created item",
              status: IssueStatus.OPEN,
            },
            {
              name: "projects/orders/issues/6",
              title: "Fourth created item",
              status: IssueStatus.OPEN,
            },
          ],
        });
      }
      return Promise.resolve({ issues: [] });
    });

    render(<LandingPage />);
    const approvals = await screen.findByRole("region", {
      name: "landing.awaiting-approval",
    });
    const created = await screen.findByRole("region", {
      name: "landing.created-issues",
    });

    expect(
      approvals.compareDocumentPosition(created) &
        Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy();
    expect(screen.getAllByText("Shared approval and created")).toHaveLength(1);
    expect(within(approvals).getByText("Shared approval and created")).toBeVisible();
    expect(within(created).getAllByRole("listitem")).toHaveLength(3);
    expect(within(created).getByText("Created in orders")).toBeVisible();
    expect(within(created).getByText("Created in billing")).toBeVisible();
    expect(within(created).getByText("Billing")).toBeVisible();
    expect(within(created).queryByText("Fourth created item")).toBeNull();
    expect(
      within(created).getByRole("link", { name: "project.home.view-all" })
    ).toHaveAttribute(
      "data-route",
      expect.stringContaining("status:OPEN creator:creator%40example.com")
    );
    expect(mocks.listIssues).toHaveBeenCalledWith(
      expect.objectContaining({
        pageSize: 6,
        find: expect.objectContaining({
          project: "projects/-",
          creator: "users/creator",
          statusList: [IssueStatus.OPEN],
        }),
      })
    );
  });

  test("restricts plan links in created preview when plan detail permission is missing", async () => {
    mocks.listIssues.mockImplementation(({ find }) =>
      Promise.resolve({
        issues: find.creator
          ? [
              {
                name: "projects/orders/issues/10",
                title: "Restricted created plan",
                plan: "projects/orders/plans/10",
                status: IssueStatus.OPEN,
              },
            ]
          : [],
      })
    );

    render(<LandingPage />);
    const created = await screen.findByRole("region", {
      name: "landing.created-issues",
    });
    expect(
      within(created).getByText("Restricted created plan").closest("a")
    ).toBeNull();
    await waitFor(() => {
      expect(mocks.loadProjectIamPolicy).toHaveBeenCalledWith(
        "projects/orders",
        true
      );
    });
  });

  test("retries a failed created preview independently without hiding approvals", async () => {
    let createdCalls = 0;
    mocks.listIssues.mockImplementation(({ find }) => {
      if (find.currentApprover) {
        return Promise.resolve({
          issues: [
            {
              name: "projects/orders/issues/1",
              title: "Pending approval",
              status: IssueStatus.OPEN,
            },
          ],
        });
      }
      createdCalls += 1;
      if (createdCalls === 1) {
        return Promise.reject(new Error("offline"));
      }
      return Promise.resolve({
        issues: [
          {
            name: "projects/billing/issues/2",
            title: "Recovered created item",
            status: IssueStatus.OPEN,
          },
        ],
      });
    });

    render(<LandingPage />);
    const approvals = await screen.findByRole("region", {
      name: "landing.awaiting-approval",
    });
    expect(within(approvals).getByText("Pending approval")).toBeVisible();
    const created = await screen.findByRole("region", {
      name: "landing.created-issues",
    });
    expect(within(created).getByText("landing.created-error")).toBeVisible();

    fireEvent.click(within(created).getByRole("button", { name: "common.retry" }));
    expect(
      await within(created).findByText("Recovered created item")
    ).toBeVisible();
    expect(within(approvals).getByText("Pending approval")).toBeVisible();
    expect(createdCalls).toBe(2);
  });

  test.each([
    { aiEnabled: false, canConfigureAI: false, isSaaSMode: false },
    { aiEnabled: false, canConfigureAI: true, isSaaSMode: true },
    { aiEnabled: undefined, canConfigureAI: true, isSaaSMode: false },
  ])("does not offer AI setup when configuration is unavailable: %j", ({ aiEnabled, canConfigureAI, isSaaSMode }) => {
    mocks.aiEnabled = aiEnabled;
    mocks.canConfigureAI = canConfigureAI;
    mocks.isSaaSMode = isSaaSMode;
    render(<LandingPage />);

    expect(screen.queryByRole("link", { name: "landing.ai-setup.action" })).not.toBeInTheDocument();
    expect(screen.queryByRole("textbox", { name: "landing.ai-placeholder" })).not.toBeInTheDocument();
  });

  test("keeps an empty prompt disabled but sends while another chat runs", () => {
    const { rerender } = render(<LandingPage />);
    const send = screen.getByRole("button", { name: "agent.send" });
    expect(send).toBeDisabled();

    fireEvent.change(screen.getByRole("textbox", { name: "landing.ai-placeholder" }), {
      target: { value: "What is configured?" },
    });
    expect(send).toBeEnabled();

    mocks.chatRunning = true;
    rerender(<LandingPage />);
    expect(send).toBeEnabled();
    fireEvent.submit(send.closest("form")!);
    expect(mocks.selectOrCreateChatForContext).toHaveBeenCalledOnce();
    expect(mocks.queueUserMessage).toHaveBeenCalledWith(
      expect.objectContaining({ text: "What is configured?" })
    );
  });

  test("shows Last visit as a separate return destination", async () => {
    mocks.lastVisitProjectPath = "/projects/project-sample";
    render(<LandingPage />);
    const link = await screen.findByRole("link", { name: /Sample project/ });
    expect(link).toHaveAttribute(
      "data-route",
      JSON.stringify({ path: mocks.lastVisitProjectPath })
    );
    expect(link.closest("section")).toContainElement(
      screen.getByText("landing.resume")
    );
    expect(link.closest("section")).not.toContainElement(
      screen.getByText("landing.quick-link.yours")
    );
  });
});
