import { create } from "@bufbuild/protobuf";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { State } from "@/types/proto-es/v1/common_pb";
import { DatabaseSchema$ } from "@/types/proto-es/v1/database_service_pb";
import { InstanceResourceSchema } from "@/types/proto-es/v1/instance_service_pb";
import { IssueSchema } from "@/types/proto-es/v1/issue_service_pb";
import { ProjectSchema } from "@/types/proto-es/v1/project_service_pb";
import { PlanSchema } from "@/types/proto-es/v1/plan_service_pb";
import type { AgentSqlContextCapture } from "../logic/sqlEditorContext";
import type { QueueUserMessageInput } from "../store/agent";

const mocks = vi.hoisted(() => ({
  workspace: { name: "workspaces/default" },
  currentUser: { name: "users/member@example.com", email: "member@example.com", workspace: "workspaces/default" },
  currentUserName: "users/member@example.com",
  agentWorkspaceName: "workspaces/default",
  agentUserEmail: "member@example.com",
  sqlHostPresent: true,
  sqlProject: "projects/orders",
  sqlProjectContextReady: true,
  sqlTabPresent: false,
  sqlContext: undefined as AgentSqlContextCapture | undefined,
  onCapture: vi.fn(),
  route: { name: "sql-editor.project", params: { project: "orders" } as Record<string, string>, query: { home: "1" } as Record<string, string>, fullPath: "/sql-editor/projects/orders?home=1" },
  queuedMessages: {} as Record<string, QueueUserMessageInput & { id: string }>,
  canListWorkspaceProjects: true,
  canListWorkspaceDatabases: true,
  canListProjectDatabases: true,
  projectsByName: {} as Record<string, { name: string; title: string }>,
  projectPoliciesByName: {} as Record<string, object>,
  fetchProject: vi.fn(),
  loadProjectIamPolicy: vi.fn(),
  searchAgentProjects: vi.fn(),
  searchAgentDatabases: vi.fn(),
  searchAgentIssues: vi.fn(),
  searchAgentPlans: vi.fn(),
  selectOrCreateChatForContext: vi.fn(() => ({ id: "chat-1" })),
  queueUserMessage: vi.fn<(message: QueueUserMessageInput) => void>(),
  openAgent: vi.fn(),
  preferences: {
    sendWithEnter: true,
    tokenLimitPerRun: 60_000,
    openingBehavior: "landing",
  },
}));

vi.mock("react-i18next", async (importOriginal) => ({
  ...(await importOriginal<typeof import("react-i18next")>()),
  useTranslation: () => ({
    t: (key: string, values?: { project?: string }) =>
      ({
        "agent.sql-editor-landing-starters.databases": "Show databases in this project",
        "agent.sql-editor-landing-starters.recent-queries": "Show my recent queries in this project",
        "agent.sql-editor-landing-starters.projects": "Show projects I can access",
        "agent.sql-editor-landing-starters.prompts.databases": `Read databases in ${values?.project}`,
        "agent.sql-editor-landing-starters.prompts.recent-queries": `Read my recent queries in ${values?.project}`,
        "agent.sql-editor-landing-starters.prompts.projects": "Read projects I can access",
        "agent.resource-picker.add-context": "Add context",
        "agent.resource-picker.projects": "Projects",
        "agent.resource-picker.databases": "Databases",
        "agent.resource-picker.issues": "Issues",
        "agent.resource-picker.plans": "Plans",
        "agent.resource-picker.search-projects": "Search projects",
        "agent.resource-picker.search-databases": "Search databases",
        "agent.resource-picker.search-issues": "Search issues",
        "agent.resource-picker.search-plans": "Search plans",
        "agent.resource-picker.no-projects": "No projects found",
        "agent.resource-picker.no-databases": "No databases found",
        "agent.resource-picker.no-issues": "No issues found",
        "common.back": "Back",
        "common.loading": "Loading",
      })[key] ?? key,
  }),
}));

vi.mock("../logic/resourceSearch", () => ({
  searchAgentProjects: mocks.searchAgentProjects,
  searchAgentDatabases: mocks.searchAgentDatabases,
  searchAgentIssues: mocks.searchAgentIssues,
  searchAgentPlans: mocks.searchAgentPlans,
}));

vi.mock("@/app/router", () => ({ router: { currentRoute: { get value() { return mocks.route; } } } }));

vi.mock("@/modules/sql-editor/store/editor", () => ({
  getSQLEditorEditorState: () => ({ project: mocks.sqlProject, projectContextReady: mocks.sqlProjectContextReady }),
}));
vi.mock("@/modules/sql-editor/store/tab", () => ({
  getCurrentSQLEditorTab: () => mocks.sqlTabPresent ? { id: "query" } : undefined,
}));

vi.mock("@/stores/app", () => {
  const state = {
      get workspace() { return mocks.workspace; },
      get currentUser() { return mocks.currentUser; },
      get currentUserName() { return mocks.currentUserName; },
      hasWorkspacePermission: (permission: string) => {
        if (permission === "bb.projects.list") return mocks.canListWorkspaceProjects;
        if (permission === "bb.databases.list") return mocks.canListWorkspaceDatabases;
        if (permission === "bb.projects.get") return true;
        return false;
      },
      hasProjectPermission: (project: { name: string }, permission: string) =>
        permission === "bb.databases.list" &&
        mocks.canListProjectDatabases &&
        Boolean(project?.name),
      projectsByName: mocks.projectsByName,
      projectPoliciesByName: mocks.projectPoliciesByName,
      fetchProject: mocks.fetchProject,
      loadProjectIamPolicy: mocks.loadProjectIamPolicy,
      getUserByIdentifier: () => undefined,
  };
  return { useAppStore: Object.assign((selector: (value: typeof state) => unknown) => selector(state), { getState: () => state }) };
});

vi.mock("../store/agent", () => ({
  useAgentStore: Object.assign(
    (selector: (state: object) => unknown) =>
      selector({ queuedUserMessagesByChatId: mocks.queuedMessages, preferences: mocks.preferences }),
    {
      getState: () => ({
        selectOrCreateChatForContext: mocks.selectOrCreateChatForContext,
        queueUserMessage: mocks.queueUserMessage,
        open: mocks.openAgent,
        workspaceName: mocks.agentWorkspaceName,
        userEmail: mocks.agentUserEmail,
        queuedUserMessagesByChatId: mocks.queuedMessages,
        sqlEditorHost: mocks.sqlHostPresent ? () => ({ slot: { isConnected: true }, captureContext: () => { const context = mocks.sqlContext; mocks.onCapture(); return context; } }) : undefined,
      }),
    }
  ),
}));

vi.mock("./LandingStarterSelector", () => ({
  LandingStarterSelector: ({ starterIds = [], getLabel, onSelect }: { starterIds?: string[]; getLabel?: (id: string) => string; onSelect: (id: string) => void }) => <>{starterIds.map(id => <button type="button" key={id} data-starter-id={id} onClick={() => onSelect(id)}>{getLabel?.(id) ?? `agent.landing-starters.${id}`}</button>)}</>,
}));

import { LandingAgentComposer } from "./LandingAgentComposer";

const workspaceName = "workspaces/default";
const project = create(ProjectSchema, {
  name: "projects/orders",
  title: "Orders",
});
const database = create(DatabaseSchema$, {
  name: "instances/main/databases/orders",
  project: project.name,
  instanceResource: create(InstanceResourceSchema, {
    title: "Main production",
  }),
});
const issue = create(IssueSchema, {
  name: "projects/orders/issues/42",
  title: "Update orders schema",
});
const plan = create(PlanSchema, {
  name: "projects/orders/plans/7",
  title: "Add orders index",
  state: State.ACTIVE,
});

function renderComposer(contextName: string) {
  return render(
    <LandingAgentComposer
      contextName={contextName}
      contextTitle="Current context"
      workspaceName={workspaceName}
      placeholder="Ask a question"
      starterIds={[]}
    />
  );
}

function triggerMention(value: string) {
  const prompt = screen.getByRole("textbox", {
    name: "Ask a question",
  });
  fireEvent.change(prompt, {
    target: { value, selectionStart: value.length },
  });
  return prompt;
}

beforeEach(() => {
  mocks.workspace = { name: workspaceName };
  mocks.currentUser = { name: "users/member@example.com", email: "member@example.com", workspace: workspaceName };
  mocks.currentUserName = mocks.currentUser.name;
  mocks.agentWorkspaceName = workspaceName;
  mocks.agentUserEmail = mocks.currentUser.email;
  mocks.sqlHostPresent = true;
  mocks.sqlProject = project.name;
  mocks.sqlProjectContextReady = true;
  mocks.sqlTabPresent = false;
  mocks.sqlContext = { kind: "ready", snapshot: { version: 1, project: project.name } };
  mocks.onCapture.mockReset();
  mocks.route = { name: "sql-editor.project", params: { project: "orders" }, query: { home: "1" }, fullPath: "/sql-editor/projects/orders?home=1" };
  mocks.queuedMessages = {};
  mocks.preferences.sendWithEnter = true;
  mocks.canListWorkspaceProjects = true;
  mocks.canListWorkspaceDatabases = true;
  mocks.canListProjectDatabases = true;
  mocks.projectsByName = { [project.name]: project };
  mocks.fetchProject.mockReset();
  mocks.fetchProject.mockImplementation(async (name: string) => mocks.projectsByName[name]);
  mocks.loadProjectIamPolicy.mockReset();
  mocks.loadProjectIamPolicy.mockResolvedValue(undefined);
  mocks.searchAgentProjects.mockReset();
  mocks.searchAgentDatabases.mockReset();
  mocks.searchAgentIssues.mockReset();
  mocks.searchAgentPlans.mockReset();
  mocks.selectOrCreateChatForContext.mockClear();
  mocks.queueUserMessage.mockReset();
  mocks.queueUserMessage.mockImplementation(message => {
    mocks.queuedMessages[message.chatId] = { ...message, id: `queued-${mocks.queueUserMessage.mock.calls.length}` };
  });
  mocks.openAgent.mockClear();
  mocks.searchAgentProjects.mockResolvedValue({
    items: [project],
    nextPageToken: "",
  });
  mocks.searchAgentDatabases.mockResolvedValue({
    items: [database],
    nextPageToken: "",
  });
  mocks.searchAgentIssues.mockResolvedValue({
    items: [issue],
    nextPageToken: "",
  });
  mocks.searchAgentPlans.mockResolvedValue({
    items: [plan],
    nextPageToken: "",
  });
});

afterEach(cleanup);

test("uses the regular wrapping primary command for landing Send", () => {
  renderComposer(project.name);
  const send = screen.getByRole("button", { name: "agent.send" });
  expect(send).toHaveClass("h-auto", "min-h-9", "min-w-0", "max-w-full", "px-3", "py-1.5", "text-sm", "leading-5", "gap-2", "whitespace-normal", "wrap-anywhere", "bg-accent");
  expect(send).not.toHaveClass("h-7", "text-xs", "whitespace-nowrap");
  expect(send.querySelector("svg")).toHaveClass("size-4", "shrink-0");
  expect(send).toBeDisabled();
});

describe("LandingAgentComposer", () => {
  const renderSqlComposer = () => render(<LandingAgentComposer sqlEditor contextName={project.name} contextTitle="Current context" workspaceName={workspaceName} placeholder="Ask a question" compact />);
  const renderWorkspaceSqlComposer = () => {
    mocks.sqlProject = "";
    mocks.route = { name: "sql-editor.home", params: {}, query: {}, fullPath: "/sql-editor" };
    mocks.sqlContext = { kind: "ready", snapshot: { version: 1 } };
    return render(<LandingAgentComposer sqlEditor contextName={workspaceName} contextTitle="Current Workspace" workspaceName={workspaceName} placeholder="Ask a question" compact />);
  };

  test("requires an inline project before SQL Workspace database mentions", async () => {
    renderWorkspaceSqlComposer();
    triggerMention("@");
    expect(screen.queryByRole("button", { name: "Databases" })).toBeNull();
    expect(mocks.searchAgentDatabases).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "Projects" }));
    fireEvent.click(await screen.findByRole("button", { name: "Orders projects/orders" }));
    triggerMention("@Orders @");
    fireEvent.click(screen.getByRole("button", { name: "Databases" }));
    fireEvent.click(await screen.findByRole("button", { name: /Main production.*orders/ }));
    expect(mocks.searchAgentDatabases).toHaveBeenCalledExactlyOnceWith(
      project.name,
      "",
      "",
      expect.any(AbortSignal)
    );
    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));
    expect(mocks.queuedMessages["chat-1"]).toMatchObject({
      page: { sqlEditor: { version: 1 } },
      resourceReferences: [
        { kind: "project", name: project.name },
        { kind: "database", name: database.name, project: project.name },
      ],
    });
  });

  test("keeps SQL Project database mentions scoped to the selected project", async () => {
    renderSqlComposer();
    triggerMention("@");
    fireEvent.click(screen.getByRole("button", { name: "Databases" }));
    await screen.findByRole("button", { name: /Main production.*orders/ });
    expect(mocks.searchAgentDatabases).toHaveBeenCalledExactlyOnceWith(
      project.name,
      "",
      "",
      expect.any(AbortSignal)
    );
  });

  test("shows only actionable project discovery and freezes a no-Project SQL snapshot", () => {
    renderWorkspaceSqlComposer();
    expect(document.querySelectorAll("[data-starter-id]")).toHaveLength(1);
    expect(screen.queryByRole("button", { name: "agent.contextual-start.sql-find-database" })).toBeNull();
    expect(screen.queryByRole("button", { name: "agent.contextual-start.sql-write-query" })).toBeNull();
    expect(screen.queryByRole("button", { name: "agent.contextual-start.sql-fix-error" })).toBeNull();
    expect(screen.queryByText("agent.landing-starters.workspace-next")).toBeNull();
    expect(screen.getByText("agent.context: Current Workspace")).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "Show projects I can access" }));
    expect(mocks.selectOrCreateChatForContext).toHaveBeenCalledWith(workspaceName, expect.objectContaining({ path: "/sql-editor", sqlEditor: { version: 1 } }), workspaceName);
    expect(mocks.queuedMessages["chat-1"]).toMatchObject({ text: "Read projects I can access", runMode: "default", page: { sqlEditor: { version: 1 } } });
    expect(mocks.queuedMessages["chat-1"].page.sqlEditor?.project).toBeUndefined();
    expect(mocks.queuedMessages["chat-1"].starterId).toBeUndefined();
    expect(mocks.openAgent).toHaveBeenCalledOnce();
  });

  test("queues a custom Workspace SQL draft without inventing a Project", () => {
    renderWorkspaceSqlComposer();
    const prompt = triggerMention("Help write SQL");
    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));
    expect(mocks.queuedMessages["chat-1"]).toMatchObject({ text: "Help write SQL", runMode: "default", page: { sqlEditor: { version: 1 } } });
    expect(mocks.selectOrCreateChatForContext).toHaveBeenCalledWith(workspaceName, expect.objectContaining({ sqlEditor: { version: 1 } }), workspaceName);
    expect(prompt).toHaveValue("");
  });

  test.each(["project route", "legacy project route", "other route", "host absent", "unavailable capture", "pending capture", "captured project", "connection", "attachment", "selection", "batch", "actor", "workspace", "Agent owner"])("blocks Workspace SQL Send and starters after %s changes", change => {
    renderWorkspaceSqlComposer();
    const prompt = triggerMention("Keep Workspace draft");
    if (change === "project route") mocks.route = { name: "sql-editor.project", params: { project: "orders" }, query: { home: "1" }, fullPath: "/sql-editor/projects/orders?home=1" };
    else if (change === "legacy project route") mocks.route.query.project = "orders";
    else if (change === "other route") mocks.route.name = "project.detail";
    else if (change === "host absent") mocks.sqlHostPresent = false;
    else if (change === "unavailable capture") mocks.sqlContext = undefined;
    else if (change === "pending capture") mocks.sqlContext = { kind: "pending" };
    else if (change === "captured project") mocks.sqlContext = { kind: "ready", snapshot: { version: 1, project: project.name } };
    else if (change === "connection") mocks.sqlContext = { kind: "ready", snapshot: { version: 1, connection: { database: database.name, project: project.name, engine: 1 } } };
    else if (change === "attachment") mocks.sqlContext = { kind: "ready", snapshot: { version: 1, attachment: { kind: "selection", sql: "SELECT 1" } } };
    else if (change === "selection") mocks.sqlContext = { kind: "ready", snapshot: { version: 1, tab: { id: "query", mode: "SAVED_QUERY" } } };
    else if (change === "batch") mocks.sqlContext = { kind: "ready", snapshot: { version: 1, batchActive: false } };
    else if (change === "actor") { mocks.currentUser.name = "users/other@example.com"; mocks.currentUserName = mocks.currentUser.name; }
    else if (change === "workspace") { mocks.workspace.name = "workspaces/other"; mocks.currentUser.workspace = mocks.workspace.name; }
    else mocks.agentUserEmail = "other@example.com";
    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));
    fireEvent.click(screen.getByRole("button", { name: "Show projects I can access" }));
    expect(mocks.selectOrCreateChatForContext).not.toHaveBeenCalled();
    expect(mocks.queueUserMessage).not.toHaveBeenCalled();
    expect(mocks.openAgent).not.toHaveBeenCalled();
    expect(prompt).toHaveValue("Keep Workspace draft");
  });

  test.each(["starter", "draft"])("uses visible Workspace Home with a retained Project and query tab for %s", submission => {
    renderWorkspaceSqlComposer();
    mocks.sqlProject = project.name;
    mocks.sqlTabPresent = true;
    mocks.sqlProjectContextReady = false;
    if (submission === "draft") {
      triggerMention("Show accessible projects");
      fireEvent.click(screen.getByRole("button", { name: "agent.send" }));
    } else {
      fireEvent.click(screen.getByRole("button", { name: "Show projects I can access" }));
    }
    expect(mocks.selectOrCreateChatForContext).toHaveBeenCalledExactlyOnceWith(workspaceName, expect.objectContaining({ sqlEditor: { version: 1 } }), workspaceName);
    expect(mocks.queuedMessages["chat-1"].page.sqlEditor).toEqual({ version: 1 });
    expect(mocks.queuedMessages["chat-1"].runMode).toBe("default");
    expect(mocks.queuedMessages["chat-1"].starterId).toBeUndefined();
    expect(mocks.openAgent).toHaveBeenCalledOnce();
  });

  test.each(["starter", "draft"])("rejects a stale Project Home after navigation to Workspace Home for %s", submission => {
    renderSqlComposer();
    const prompt = triggerMention("Keep Project draft");
    mocks.route = { name: "sql-editor.home", params: {}, query: {}, fullPath: "/sql-editor" };
    if (submission === "draft") {
      fireEvent.click(screen.getByRole("button", { name: "agent.send" }));
    } else {
      fireEvent.click(screen.getByRole("button", { name: "Show databases in this project" }));
    }
    expect(mocks.selectOrCreateChatForContext).not.toHaveBeenCalled();
    expect(mocks.queueUserMessage).not.toHaveBeenCalled();
    expect(mocks.openAgent).not.toHaveBeenCalled();
    expect(prompt).toHaveValue("Keep Project draft");
  });

  const staleProjectRoutes: (typeof mocks.route)[] = [
    { name: "sql-editor.project", params: { project: "other" }, query: { home: "1" }, fullPath: "/sql-editor/projects/other?home=1" },
    { name: "project.detail", params: { projectId: "orders" }, query: {}, fullPath: "/projects/orders" },
    { name: "sql-editor.database", params: { project: "orders", instance: "main", database: "orders" }, query: {}, fullPath: "/sql-editor/projects/orders/instances/main/databases/orders" },
    { name: "sql-editor.home", params: {}, query: { project: "other" }, fullPath: "/sql-editor?project=other" },
    { name: "sql-editor.project", params: { project: "orders" }, query: { project: "other" }, fullPath: "/sql-editor/projects/orders?project=other" },
  ];

  test.each(staleProjectRoutes)("rejects Project Home Send and starters after navigation to $fullPath", route => {
    renderSqlComposer();
    const prompt = triggerMention("Keep Project draft");
    mocks.route = route;
    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));
    fireEvent.click(screen.getByRole("button", { name: "Show databases in this project" }));
    expect(mocks.selectOrCreateChatForContext).not.toHaveBeenCalled();
    expect(mocks.queueUserMessage).not.toHaveBeenCalled();
    expect(mocks.openAgent).not.toHaveBeenCalled();
    expect(prompt).toHaveValue("Keep Project draft");
  });

  test.each(staleProjectRoutes)("rejects Project Home Send and starters when capture navigates to $fullPath", route => {
    renderSqlComposer();
    const prompt = triggerMention("Keep Project draft");
    mocks.onCapture.mockImplementation(() => { mocks.route = route; });
    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));
    expect(mocks.selectOrCreateChatForContext).not.toHaveBeenCalled();
    expect(mocks.queueUserMessage).not.toHaveBeenCalled();
    expect(mocks.openAgent).not.toHaveBeenCalled();
    expect(prompt).toHaveValue("Keep Project draft");
    mocks.route = { name: "sql-editor.project", params: { project: "orders" }, query: { home: "1" }, fullPath: "/sql-editor/projects/orders?home=1" };
    fireEvent.click(screen.getByRole("button", { name: "Show databases in this project" }));
    expect(mocks.selectOrCreateChatForContext).not.toHaveBeenCalled();
    expect(mocks.queueUserMessage).not.toHaveBeenCalled();
    expect(mocks.openAgent).not.toHaveBeenCalled();
    expect(prompt).toHaveValue("Keep Project draft");
  });

  test("admits matching legacy Project Home route intent", () => {
    mocks.route = { name: "sql-editor.home", params: {}, query: { project: "orders" }, fullPath: "/sql-editor?project=orders" };
    renderSqlComposer();
    fireEvent.click(screen.getByRole("button", { name: "Show databases in this project" }));
    expect(mocks.queuedMessages["chat-1"]).toMatchObject({ text: "Read databases in projects/orders", page: { path: "/sql-editor?project=orders", sqlEditor: { version: 1, project: project.name } } });
    expect(mocks.openAgent).toHaveBeenCalledOnce();
  });

  test.each(["route", "actor", "workspace", "Agent owner"])("rejects Workspace Home submission when %s changes during capture", change => {
    renderWorkspaceSqlComposer();
    const prompt = triggerMention("Keep Workspace draft");
    mocks.onCapture.mockImplementation(() => {
      if (change === "route") mocks.route = { name: "sql-editor.project", params: { project: "orders" }, query: { home: "1" }, fullPath: "/sql-editor/projects/orders?home=1" };
      else if (change === "actor") { mocks.currentUser.name = "users/other@example.com"; mocks.currentUserName = mocks.currentUser.name; }
      else if (change === "workspace") mocks.workspace.name = "workspaces/other";
      else mocks.agentUserEmail = "other@example.com";
    });
    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));
    expect(mocks.selectOrCreateChatForContext).not.toHaveBeenCalled();
    expect(mocks.queueUserMessage).not.toHaveBeenCalled();
    expect(mocks.openAgent).not.toHaveBeenCalled();
    expect(prompt).toHaveValue("Keep Workspace draft");
  });

  test.each(["workspace", "project"])("does not open %s SQL Home when starter queue admission rejects it", scope => {
    if (scope === "workspace") renderWorkspaceSqlComposer();
    else renderSqlComposer();
    const prompt = triggerMention("Keep this draft");
    mocks.queueUserMessage.mockImplementation(() => {});
    fireEvent.click(screen.getByRole("button", { name: scope === "workspace" ? "Show projects I can access" : "Show databases in this project" }));
    expect(mocks.queueUserMessage).toHaveBeenCalledOnce();
    expect(mocks.openAgent).not.toHaveBeenCalled();
    expect(prompt).toHaveValue("Keep this draft");
  });

  test.each([
    ["Show databases in this project", "Read databases in projects/orders"],
    ["Show my recent queries in this project", "Read my recent queries in projects/orders"],
  ])("submits the actionable Project Home prompt for %s", (label, text) => {
    renderSqlComposer();
    expect(screen.queryByText("agent.landing-starters.project-next")).toBeNull();
    expect(screen.queryByRole("button", { name: "agent.contextual-start.sql-write-query" })).toBeNull();
    expect(screen.queryByRole("button", { name: "agent.contextual-start.sql-fix-error" })).toBeNull();
    expect(document.querySelectorAll("[data-starter-id]")).toHaveLength(2);
    fireEvent.click(screen.getByRole("button", { name: label }));
    const queued = mocks.queuedMessages["chat-1"];
    expect(queued).toMatchObject({ text, runMode: "default", page: { path: "/sql-editor/projects/orders?home=1", sqlEditor: { version: 1, project: project.name } } });
    expect(queued.starterId).toBeUndefined();
    expect(mocks.openAgent).toHaveBeenCalledOnce();
  });

  test("freezes SQL landing context on custom Send", () => {
    renderSqlComposer();
    const prompt = triggerMention("Write a query");
    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));
    expect(mocks.queueUserMessage).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ text: "Write a query", page: expect.objectContaining({ sqlEditor: { version: 1, project: project.name } }) }));
    mocks.sqlContext = { kind: "ready", snapshot: { version: 1, project: "projects/other" } };
    expect(mocks.queuedMessages["chat-1"].page.sqlEditor).toEqual({ version: 1, project: project.name });
    expect(prompt).toHaveValue("");
  });

  test.each(["host absent", "pending", "other project", "selected project", "pending scope", "active tab", "tab", "connection", "attachment", "batch", "actor", "workspace", "Agent owner"])("retains a stale SQL draft when %s changes before Send", change => {
    renderSqlComposer();
    const prompt = triggerMention("Keep this question");
    if (change === "host absent") mocks.sqlHostPresent = false;
    else if (change === "pending") mocks.sqlContext = { kind: "pending" };
    else if (change === "other project") mocks.sqlContext = { kind: "ready", snapshot: { version: 1, project: "projects/other" } };
    else if (change === "selected project") mocks.sqlProject = "projects/other";
    else if (change === "pending scope") mocks.sqlProjectContextReady = false;
    else if (change === "active tab") mocks.sqlTabPresent = true;
    else if (change === "tab") mocks.sqlContext = { kind: "ready", snapshot: { version: 1, project: project.name, tab: { id: "query", mode: "SAVED_QUERY" } } };
    else if (change === "connection") mocks.sqlContext = { kind: "ready", snapshot: { version: 1, project: project.name, connection: { database: database.name, project: project.name, engine: 1 } } };
    else if (change === "attachment") mocks.sqlContext = { kind: "ready", snapshot: { version: 1, project: project.name, attachment: { kind: "selection", sql: "SELECT 1" } } };
    else if (change === "batch") mocks.sqlContext = { kind: "ready", snapshot: { version: 1, project: project.name, batchActive: false } };
    else if (change === "actor") { mocks.currentUser.name = "users/other@example.com"; mocks.currentUserName = mocks.currentUser.name; }
    else if (change === "workspace") { mocks.workspace.name = "workspaces/other"; mocks.currentUser.workspace = mocks.workspace.name; }
    else mocks.agentUserEmail = "other@example.com";
    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));
    expect(mocks.selectOrCreateChatForContext).not.toHaveBeenCalled();
    expect(mocks.queueUserMessage).not.toHaveBeenCalled();
    expect(mocks.openAgent).not.toHaveBeenCalled();
    expect(prompt).toHaveValue("Keep this question");
  });

  test("keeps the SQL draft when queue admission rejects it", () => {
    mocks.queueUserMessage.mockImplementation(() => {});
    renderSqlComposer();
    const prompt = triggerMention("Keep this question");
    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));
    expect(mocks.queueUserMessage).toHaveBeenCalledOnce();
    expect(mocks.openAgent).not.toHaveBeenCalled();
    expect(prompt).toHaveValue("Keep this question");
  });

  test.each(["host absent", "other project", "tab"])("blocks a stale SQL starter after %s changes", change => {
    renderSqlComposer();
    const prompt = triggerMention("Keep this question");
    if (change === "host absent") mocks.sqlHostPresent = false;
    else if (change === "other project") mocks.sqlContext = { kind: "ready", snapshot: { version: 1, project: "projects/other" } };
    else mocks.sqlContext = { kind: "ready", snapshot: { version: 1, project: project.name, tab: { id: "query", mode: "SAVED_QUERY" } } };
    fireEvent.click(screen.getByRole("button", { name: "Show databases in this project" }));
    expect(mocks.selectOrCreateChatForContext).not.toHaveBeenCalled();
    expect(mocks.queueUserMessage).not.toHaveBeenCalled();
    expect(mocks.openAgent).not.toHaveBeenCalled();
    expect(prompt).toHaveValue("Keep this question");
  });

  test("preserves both bound references with the frozen SQL landing snapshot", async () => {
    renderSqlComposer();
    triggerMention("@");
    fireEvent.click(screen.getByRole("button", { name: "Projects" }));
    fireEvent.click(await screen.findByRole("button", { name: "Orders projects/orders" }));
    triggerMention("@Orders @");
    fireEvent.click(screen.getByRole("button", { name: "Databases" }));
    fireEvent.click(await screen.findByRole("button", { name: /Main production.*orders/ }));
    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));
    expect(mocks.queuedMessages["chat-1"]).toMatchObject({
      text: "@Orders @orders (Main production)",
      runMode: "default",
      page: { sqlEditor: { version: 1, project: project.name } },
      resourceReferences: [
        { kind: "project", name: project.name, project: project.name },
        { kind: "database", name: database.name, project: project.name },
      ],
    });
  });

  test("keeps generic starter mode and IDs unchanged", () => {
    render(<LandingAgentComposer contextName={project.name} contextTitle="Current context" workspaceName={workspaceName} placeholder="Ask a question" starterIds={["project-next"]} />);
    fireEvent.click(screen.getByRole("button", { name: "agent.landing-starters.project-next" }));
    expect(mocks.queuedMessages["chat-1"]).toMatchObject({ runMode: "read-only", starterId: "project-next" });
    expect(mocks.queuedMessages["chat-1"].page.sqlEditor).toBeUndefined();
  });

  test("keeps a multiline draft and its reference when switching compact layout", async () => {
    const props = {
      contextName: project.name,
      contextTitle: "Current context",
      workspaceName,
      placeholder: "Ask a question",
      starterIds: [],
    };
    const view = render(<LandingAgentComposer {...props} compact />);
    const prompt = screen.getByRole("textbox", {
      name: "Ask a question",
    });
    expect(prompt).toHaveAttribute("rows", "1");

    triggerMention("@");
    fireEvent.click(screen.getByRole("button", { name: "Plans" }));
    fireEvent.click(
      await screen.findByRole("button", {
        name: /Add orders index.*#7/,
      })
    );
    const draft = `@${plan.title} (#7)\nExplain the rollout risks`;
    fireEvent.change(prompt, {
      target: { value: draft, selectionStart: draft.length },
    });

    view.rerender(<LandingAgentComposer {...props} />);
    expect(prompt).toHaveAttribute("rows", "2");
    expect(prompt).toHaveValue(draft);
    view.rerender(<LandingAgentComposer {...props} compact />);
    expect(screen.getByRole("textbox", { name: "Ask a question" })).toBe(prompt);
    expect(prompt).toHaveValue(draft);
    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));

    expect(mocks.queueUserMessage).toHaveBeenCalledWith(
      expect.objectContaining({
        text: draft,
        resourceReference: {
          kind: "plan",
          name: plan.name,
          project: project.name,
          label: `${plan.title} (#7)`,
        },
      })
    );
    expect(prompt).toHaveValue("");
  });

  test.each([
    { sendWithEnter: true, key: "Enter", sends: true },
    { sendWithEnter: true, key: "Enter", shiftKey: true, sends: false },
    { sendWithEnter: true, key: "Enter", ctrlKey: true, sends: false },
    { sendWithEnter: true, key: "Enter", metaKey: true, sends: false },
    { sendWithEnter: false, key: "Enter", sends: false },
    { sendWithEnter: false, key: "Enter", shiftKey: true, sends: false },
    { sendWithEnter: false, key: "Enter", ctrlKey: true, sends: true },
    { sendWithEnter: false, key: "Enter", metaKey: true, sends: true },
    { sendWithEnter: false, key: "Enter", ctrlKey: true, shiftKey: true, sends: false },
    { sendWithEnter: false, key: "Enter", ctrlKey: true, altKey: true, sends: false },
    { sendWithEnter: true, key: "Enter", isComposing: true, sends: false },
    { sendWithEnter: true, key: "Enter", keyCode: 229, sends: false },
    { sendWithEnter: false, key: "Enter", ctrlKey: true, isComposing: true, sends: false },
    { sendWithEnter: false, key: "Enter", metaKey: true, keyCode: 229, sends: false },
  ])("honors the configured send shortcut for %j", ({ sendWithEnter, sends, ...event }) => {
    mocks.preferences.sendWithEnter = sendWithEnter;
    renderComposer(project.name);
    const prompt = screen.getByRole("textbox", { name: "Ask a question" });
    fireEvent.change(prompt, { target: { value: "List recent changes" } });

    const allowsDefault = fireEvent.keyDown(prompt, event);

    expect(allowsDefault).toBe(!sends);
    expect(mocks.queueUserMessage).toHaveBeenCalledTimes(sends ? 1 : 0);
    expect(prompt).toHaveValue(sends ? "" : "List recent changes");
  });

  test.each([true, false])("shows the matching shortcut hint with sendWithEnter %s", (sendWithEnter) => {
    mocks.preferences.sendWithEnter = sendWithEnter;
    renderComposer(project.name);
    expect(screen.getByRole("textbox", { name: "Ask a question" })).toHaveAttribute(
      "placeholder",
      `Ask a question · ${sendWithEnter ? "agent.input-keyboard-hint" : "agent.input-keyboard-hint-newline"}`
    );
  });

  test.each([{ ctrlKey: true }, { metaKey: true }])("does not submit a resource picker selection with modified Enter %j", async (modifiers) => {
    mocks.preferences.sendWithEnter = false;
    renderComposer(project.name);
    const prompt = triggerMention("@");
    await waitFor(() => expect(screen.getByRole("button", { name: "Databases" })).toBeInTheDocument());

    fireEvent.keyDown(prompt, { key: "Enter", ...modifiers });

    expect(mocks.queueUserMessage).not.toHaveBeenCalled();
    expect(prompt).toHaveValue("@");
  });

  test("submits a question from the unified composer footer", () => {
    const { container } = renderComposer(project.name);
    const prompt = screen.getByRole("textbox", { name: "Ask a question" });
    const send = screen.getByRole("button", { name: "agent.send" });
    const composer = container.querySelector("[data-agent-composer]");
    const footer = composer?.querySelector("[data-agent-composer-footer]");

    expect(composer).not.toBeNull();
    expect(prompt.closest("[data-agent-composer]")).toBe(composer);
    expect(prompt.closest("[data-agent-composer-body]")).not.toBeNull();
    expect(footer).toContainElement(send);
    expect(footer).toHaveTextContent("agent.context: Current context");

    fireEvent.change(prompt, { target: { value: "List recent changes" } });
    fireEvent.click(send);

    expect(mocks.selectOrCreateChatForContext).toHaveBeenCalledWith(
      project.name,
      expect.objectContaining({ title: document.title }),
      workspaceName
    );
    expect(mocks.queueUserMessage).toHaveBeenCalledWith(
      expect.objectContaining({ chatId: "chat-1", text: "List recent changes" })
    );
    expect(mocks.openAgent).toHaveBeenCalledOnce();
    expect(prompt).toHaveValue("");
  });

  test("queues a selected Plan from a project landing composer", async () => {
    renderComposer(project.name);
    triggerMention("@");
    fireEvent.click(screen.getByRole("button", { name: "Plans" }));
    await waitFor(() =>
      expect(mocks.searchAgentPlans).toHaveBeenCalledWith(
        project.name,
        "",
        "",
        expect.any(AbortSignal)
      )
    );
    fireEvent.click(
      await screen.findByRole("button", {
        name: /Add orders index.*#7/,
      })
    );
    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));

    expect(mocks.queueUserMessage).toHaveBeenCalledWith(
      expect.objectContaining({
        text: `@${plan.title} (#7)`,
        resourceReference: {
          kind: "plan",
          name: plan.name,
          project: project.name,
          label: `${plan.title} (#7)`,
        },
      })
    );
  });

  test("removes an unfinished @ trigger when the picker is canceled", () => {
    renderComposer(workspaceName);
    const prompt = triggerMention("Check @");

    fireEvent.keyDown(screen.getByRole("button", { name: "Projects" }), {
      key: "Escape",
    });

    expect(prompt).toHaveValue("Check ");
    expect(screen.queryByRole("dialog", { name: "Add context" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));
    expect(mocks.queueUserMessage).toHaveBeenCalledWith(
      expect.objectContaining({ text: "Check" })
    );
  });

  test("searches workspace databases from workspace landing", async () => {
    renderComposer(workspaceName);
    triggerMention("@");
    fireEvent.click(screen.getByRole("button", { name: "Databases" }));

    await waitFor(() =>
      expect(mocks.searchAgentDatabases).toHaveBeenCalledWith(
        workspaceName,
        "",
        "",
        expect.any(AbortSignal)
      )
    );
  });

  test("searches project databases from a project landing page", async () => {
    renderComposer(project.name);
    triggerMention("@");
    fireEvent.click(screen.getByRole("button", { name: "Databases" }));

    await waitFor(() =>
      expect(mocks.searchAgentDatabases).toHaveBeenCalledWith(
        project.name,
        "",
        "",
        expect.any(AbortSignal)
      )
    );
  });

  test("uses an inline project for its database and queues both references", async () => {
    renderComposer("projects/other");
    triggerMention("@");
    fireEvent.click(screen.getByRole("button", { name: "Projects" }));
    fireEvent.click(
      await screen.findByRole("button", { name: "Orders projects/orders" })
    );

    expect(triggerMention("@Orders @")).toHaveValue("@Orders @");
    expect(screen.queryByRole("button", { name: "Projects" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Databases" }));
    const row = await screen.findByRole("button", {
      name: /Main production.*orders/,
    });
    expect(mocks.searchAgentDatabases).toHaveBeenCalledWith(
      project.name,
      "",
      "",
      expect.any(AbortSignal)
    );
    fireEvent.click(row);
    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));

    expect(mocks.selectOrCreateChatForContext).toHaveBeenCalledWith(
      "projects/other",
      expect.objectContaining({ path: expect.any(String) }),
      workspaceName
    );
    expect(mocks.queueUserMessage).toHaveBeenCalledWith({
      chatId: "chat-1",
      text: "@Orders @orders (Main production)",
      page: expect.objectContaining({ path: expect.any(String) }),
      resourceReference: {
        kind: "project",
        name: project.name,
        project: project.name,
        label: project.title,
      },
      resourceReferences: [
        {
          kind: "project",
          name: project.name,
          project: project.name,
          label: project.title,
        },
        {
          kind: "database",
          name: database.name,
          project: project.name,
          label: "orders (Main production)",
        },
      ],
    });
  });

  test("offers issues within the project context and queues a selected issue", async () => {
    renderComposer(project.name);
    triggerMention("@");
    fireEvent.click(screen.getByRole("button", { name: "Issues" }));
    await waitFor(() =>
      expect(mocks.searchAgentIssues).toHaveBeenCalledWith(
        project.name,
        "",
        "",
        expect.any(AbortSignal)
      )
    );
    fireEvent.click(
      await screen.findByRole("button", {
        name: /Update orders schema.*#42/,
      })
    );
    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));

    expect(mocks.queueUserMessage).toHaveBeenCalledWith(
      expect.objectContaining({
        text: `@${issue.title}`,
        resourceReference: {
          kind: "issue",
          name: issue.name,
          project: project.name,
          label: issue.title,
        },
      })
    );
  });

  test("offers issues across accessible projects in a workspace landing composer", async () => {
    renderComposer(workspaceName);
    triggerMention("@");
    fireEvent.click(screen.getByRole("button", { name: "Issues" }));
    await waitFor(() =>
      expect(mocks.searchAgentIssues).toHaveBeenCalledWith(
        "projects/-",
        "",
        "",
        expect.any(AbortSignal)
      )
    );
    fireEvent.click(
      await screen.findByRole("button", { name: /Update orders schema.*#42/ })
    );
    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));

    expect(mocks.selectOrCreateChatForContext).toHaveBeenCalledWith(
      workspaceName,
      expect.objectContaining({ path: expect.any(String) }),
      workspaceName
    );
    expect(mocks.queueUserMessage).toHaveBeenCalledWith(
      expect.objectContaining({
        resourceReference: {
          kind: "issue",
          name: issue.name,
          project: project.name,
          label: issue.title,
        },
      })
    );
  });

  test("offers issues from an inline project in a workspace landing composer", async () => {
    renderComposer(workspaceName);
    triggerMention("@");
    expect(screen.getByRole("button", { name: "Issues" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Projects" }));
    fireEvent.click(
      await screen.findByRole("button", { name: "Orders projects/orders" })
    );

    triggerMention("@Orders @");
    fireEvent.click(screen.getByRole("button", { name: "Issues" }));
    fireEvent.click(
      await screen.findByRole("button", {
        name: /Update orders schema.*#42/,
      })
    );
    fireEvent.click(screen.getByRole("button", { name: "agent.send" }));

    expect(mocks.queueUserMessage).toHaveBeenCalledWith(
      expect.objectContaining({
        resourceReferences: [
          expect.objectContaining({ kind: "project", name: project.name }),
          expect.objectContaining({ kind: "issue", name: issue.name }),
        ],
      })
    );
  });
});
