import { create } from "@bufbuild/protobuf";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { LandingAgentComposer } from "@/modules/agent/components/LandingAgentComposer";
import { useAgentStore } from "@/modules/agent/store/agent";
import { useAppStore } from "@/stores/app";
import { useWorkspaceApprovalSettingStore } from "@/stores/workspaceApprovalSetting";
import type { Permission } from "@/types";
import { ActuatorInfoSchema } from "@/types/proto-es/v1/actuator_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import { WorkspaceSchema } from "@/types/proto-es/v1/workspace_service_pb";
import { CustomApprovalPage } from "./CustomApprovalPage";

const route = vi.hoisted(() => ({
  name: "workspace.custom-approval",
  fullPath: "/custom-approval",
  params: {},
}));
vi.mock("@/app/router", () => ({
  router: { currentRoute: { get value() { return route; } } },
}));
vi.mock("@/components/CustomApproval/RulesSection", () => ({
  RulesSection: ({ source }: { source: number }) => <section aria-label={`Rules ${source}`} />,
}));
vi.mock("@/components/FeatureAttention", () => ({ FeatureAttention: () => null }));

const workspaceName = "workspaces/example";
const userName = "users/member@example.com";
const requiredPermissions: Permission[] = [
  "bb.settings.get",
  "bb.workspaces.getIamPolicy",
  "bb.projects.getIamPolicy",
  "bb.users.get",
];
const appDefaults = useAppStore.getInitialState();
const agentDefaults = useAgentStore.getInitialState();
const approvalDefaults = useWorkspaceApprovalSettingStore.getInitialState();

beforeEach(() => {
  localStorage.clear();
  document.title = "Custom Approval";
  useAppStore.setState({
    ...appDefaults,
    workspace: create(WorkspaceSchema, { name: workspaceName }),
    currentUser: create(UserSchema, {
      name: userName,
      email: "member@example.com",
      workspace: workspaceName,
    }),
    serverInfo: create(ActuatorInfoSchema, { workspace: workspaceName, aiEnabled: true }),
    hasWorkspacePermission: (permission) => requiredPermissions.includes(permission),
    hasFeature: () => true,
  }, true);
  useAgentStore.setState({
    ...agentDefaults,
    chats: [],
    messagesByChatId: {},
    currentChatId: null,
    visible: false,
    workspaceName,
    userEmail: "member@example.com",
    syncState: vi.fn(() => true),
  }, true);
  useWorkspaceApprovalSettingStore.setState({
    ...approvalDefaults,
    config: { rules: [] },
    fetchConfig: vi.fn(async () => true),
  }, true);
});

afterEach(() => {
  cleanup();
  useAgentStore.setState(agentDefaults, true);
  useAppStore.setState(appDefaults, true);
  useWorkspaceApprovalSettingStore.setState(approvalDefaults, true);
  vi.restoreAllMocks();
});

async function renderPage() {
  await act(async () => { render(<CustomApprovalPage />); });
}

test("shows one reviewer entry in the existing guidance without settings-write or group-read permission", async () => {
  await renderPage();
  const buttons = screen.getAllByRole("button", { name: "Who can review?" });
  expect(buttons).toHaveLength(1);
  const note = screen.getByRole("note");
  const footer = buttons[0].closest('[data-slot="alert-footer"]');
  expect(footer).not.toBeNull();
  expect(footer?.parentElement).toBe(screen.getByRole("list").parentElement);
  expect(footer?.parentElement?.parentElement).toBe(note);
  expect(footer).not.toContainElement(screen.getByRole("list"));
  expect(useAgentStore.getState().chats).toHaveLength(0);
});

test.each(requiredPermissions)("hides the reviewer entry without %s", async (missing) => {
  useAppStore.setState({
    hasWorkspacePermission: (permission) => requiredPermissions.includes(permission) && permission !== missing,
  });
  await renderPage();
  expect(screen.queryByRole("button", { name: "Who can review?" })).not.toBeInTheDocument();
  expect(useAgentStore.getState().chats).toHaveLength(0);
});

test("removes the entry when membership-read permission is revoked", async () => {
  await renderPage();
  expect(screen.getByRole("button", { name: "Who can review?" })).toBeInTheDocument();
  act(() => useAppStore.setState({ hasWorkspacePermission: () => false }));
  expect(screen.queryByRole("button", { name: "Who can review?" })).not.toBeInTheDocument();
});

test.each(["feature", "AI", "Agent owner"])("hides the entry when %s is unavailable", async (reason) => {
  if (reason === "feature") useAppStore.setState({ hasFeature: () => false });
  if (reason === "AI") useAppStore.setState({ serverInfo: create(ActuatorInfoSchema, { workspace: workspaceName, aiEnabled: false }) });
  if (reason === "Agent owner") useAgentStore.setState({ userEmail: "other@example.com" });
  await renderPage();
  expect(screen.queryByRole("button", { name: "Who can review?" })).not.toBeInTheDocument();
});

test("a failed configuration read cannot present empty editable rules", async () => {
  const read = vi.fn().mockResolvedValueOnce(undefined).mockResolvedValueOnce({
    value: { value: { case: "workspaceApproval", value: { rules: [] } } },
  });
  useAppStore.setState({ getOrFetchSettingByName: read });
  useWorkspaceApprovalSettingStore.setState({ fetchConfig: approvalDefaults.fetchConfig });
  await renderPage();
  expect(screen.getByRole("alert")).toBeVisible();
  expect(screen.queryByRole("region", { name: /Rules/ })).toBeNull();
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
  });
  expect(read).toHaveBeenCalledTimes(2);
  expect(screen.queryByRole("alert")).toBeNull();
  expect(screen.getAllByRole("region", { name: /Rules/ }).length).toBeGreaterThan(0);
});

test("waits for the approval configuration before showing the entry", async () => {
  let finish!: (loaded: boolean) => void;
  useWorkspaceApprovalSettingStore.setState({ fetchConfig: () => new Promise<boolean>((resolve) => { finish = resolve; }) });
  render(<CustomApprovalPage />);
  expect(screen.queryByRole("button", { name: "Who can review?" })).not.toBeInTheDocument();
  await act(async () => finish(true));
  expect(screen.getByRole("button", { name: "Who can review?" })).toBeInTheDocument();
});

test("opens a fresh read-only lookup without replacing an existing chat draft or changing approval settings", async () => {
  const agent = useAgentStore.getState();
  const existing = agent.createChat({ context: workspaceName, workspaceName });
  agent.setDraft(existing.id, { text: "Keep my unsent message" });
  const config = useWorkspaceApprovalSettingStore.getState().config;
  await renderPage();
  fireEvent.click(screen.getByRole("button", { name: "Who can review?" }));
  const current = useAgentStore.getState();
  expect(current.chats).toHaveLength(2);
  expect(current.currentChatId).not.toBe(existing.id);
  expect(current.getChat(current.currentChatId!)).toMatchObject({
    context: workspaceName,
    workspaceName,
    approvalReviewerLookup: true,
  });
  expect(current.queuedUserMessagesByChatId[current.currentChatId!]).toMatchObject({
    text: "Show me who can review in these approval flows. Guide me one step at a time.",
    runMode: "read-only",
    page: { path: "/custom-approval", title: "Custom Approval" },
  });
  expect(current.getDraft(existing.id).text).toBe("Keep my unsent message");
  expect(current.visible).toBe(true);
  expect(useWorkspaceApprovalSettingStore.getState().config).toBe(config);
});

test("rechecks permissions after Agent synchronization before starting the lookup", async () => {
  useAgentStore.setState({ syncState: () => {
    useAppStore.setState({ hasWorkspacePermission: () => false });
    return true;
  } });
  await renderPage();
  fireEvent.click(screen.getByRole("button", { name: "Who can review?" }));
  expect(useAgentStore.getState().chats).toHaveLength(0);
  expect(useAgentStore.getState().queuedUserMessagesByChatId).toEqual({});
  expect(useAgentStore.getState().visible).toBe(false);
});

test("landing questions leave a completed reviewer lookup read-only", async () => {
  await renderPage();
  fireEvent.click(screen.getByRole("button", { name: "Who can review?" }));
  const agent = useAgentStore.getState();
  const lookupId = agent.currentChatId!;
  act(() => {
    agent.commitQueuedUserMessage(lookupId);
    agent.finishQueuedUserMessage(lookupId);
    agent.startChatRun(lookupId, undefined, { runMode: "read-only" });
    agent.finishChatRun(lookupId);
  });

  render(<LandingAgentComposer
    contextName={workspaceName}
    contextTitle="Workspace"
    workspaceName={workspaceName}
    placeholder="Ask a Workspace question"
    starterIds={[]}
  />);
  fireEvent.change(screen.getByRole("textbox", { name: "Ask a Workspace question" }), {
    target: { value: "Show recent Workspace activity" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Send" }));

  const current = useAgentStore.getState();
  expect(current.currentChatId).not.toBe(lookupId);
  expect(current.getChat(current.currentChatId!)?.approvalReviewerLookup).toBeUndefined();
  expect(current.queuedUserMessagesByChatId[current.currentChatId!]).toMatchObject({
    text: "Show recent Workspace activity",
  });
  expect(current.getChat(lookupId)?.approvalReviewerLookup).toBe(true);
  expect(current.getMessages(lookupId)).toEqual([
    expect.objectContaining({
      role: "user",
      content: "Show me who can review in these approval flows. Guide me one step at a time.",
    }),
  ]);
});

test("does not open the Agent when the startup message was refused", async () => {
  useAgentStore.setState({ queueUserMessage: () => {} });
  await renderPage();
  fireEvent.click(screen.getByRole("button", { name: "Who can review?" }));
  expect(useAgentStore.getState().visible).toBe(false);
  expect(useAgentStore.getState().queuedUserMessagesByChatId).toEqual({});
  const error = screen.getByRole("alert");
  expect(error).toHaveTextContent("The reviewer lookup could not be started. Try again.");
  const footer = screen.getByRole("button", { name: "Who can review?" }).closest('[data-slot="alert-footer"]');
  expect(footer).not.toContainElement(error);
  expect(error.closest('[role="note"]')).toBeNull();
  expect(error).toHaveClass("bg-error/10", "border-error/40", "text-sm");
});

test("initializes a cold Agent before starting the read-only lookup", async () => {
  useAgentStore.setState({ workspaceName: undefined, userEmail: undefined, syncState: agentDefaults.syncState });
  await renderPage();
  fireEvent.click(screen.getByRole("button", { name: "Who can review?" }));
  const agent = useAgentStore.getState();
  expect(agent.workspaceName).toBe(workspaceName);
  expect(agent.userEmail).toBe("member@example.com");
  expect(agent.visible).toBe(true);
  expect(agent.getChat(agent.currentChatId!)?.approvalReviewerLookup).toBe(true);
  expect(agent.queuedUserMessagesByChatId[agent.currentChatId!]?.runMode).toBe("read-only");
});
