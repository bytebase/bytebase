import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { WORKSPACE_ROUTE_CUSTOM_APPROVAL } from "@/app/router/handles";
import { WorkspaceApprovalSetting_Rule_Source as Source } from "@/types/proto-es/v1/setting_service_pb";
import { DraftHandoffBlockedError } from "../logic/draftHandoffError";
import { ApprovalRuleDraftButton } from "./ApprovalRuleDraftButton";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  userName: "users/member@example.com",
  workspaceName: "workspaces/sample",
  currentChatId: "chat-1",
  chat: { id: "chat-1", workspaceName: "workspaces/sample" },
  currentPath: "/initial",
  handoff: undefined as { draftId: string; outcome: "opened" | "applied" } | undefined,
  getDraft: vi.fn(), getSource: vi.fn(), revalidate: vi.fn(), consume: vi.fn(),
  ready: vi.fn(), open: vi.fn(), apply: vi.fn(), push: vi.fn(),
  recordHandoff: vi.fn(), minimize: vi.fn(), updateSetting: vi.fn(),
  failures: {} as Record<string, Record<string, "blocked" | "retryable">>,
}));
vi.mock("react-i18next", () => ({ useTranslation: () => ({ t: (key: string) => key }) }));
vi.mock("@/components/CustomApproval/utils", () => ({ approvalSourceText: () => "Database change" }));
vi.mock("@/utils", () => ({ displayRoleTitle: (role: string) => role === "roles/workspaceDBA" ? "DBA" : "Project owner" }));
vi.mock("@/stores/app", () => {
  const state = { get currentUser() { return { name: mocks.userName }; }, workspaceResourceName: () => mocks.workspaceName };
  const useAppStore = <T,>(select: (value: typeof state) => T) => select(state);
  useAppStore.getState = () => state;
  return { useAppStore };
});
vi.mock("../store/agent", async () => {
  const { useSyncExternalStore } = await import("react");
  const listeners = new Set<() => void>();
  let revision = 0;
  const subscribe = (listener: () => void) => {
    listeners.add(listener);
    return () => { listeners.delete(listener); };
  };
  const state = {
    get draftActionFailuresByChatId() { return mocks.failures; },
    setDraftActionFailure: (chatId: string, key: string, failure?: "blocked" | "retryable") => {
      if (mocks.failures[chatId]?.[key] === failure) return;
      const failures = { ...mocks.failures };
      const entries = { ...failures[chatId] };
      if (failure) entries[key] = failure;
      else delete entries[key];
      if (Object.keys(entries).length) failures[chatId] = entries;
      else delete failures[chatId];
      mocks.failures = failures;
      revision++;
      for (const notify of listeners) notify();
    },
    get currentChatId() { return mocks.currentChatId; }, visible: true,
    get workspaceName() { return mocks.workspaceName; },
    get userEmail() { return mocks.userName; },
    getChat: (id: string) => id === mocks.chat.id ? mocks.chat : null,
    getMessages: () => [{ id: "message-1", metadata: { approvalRuleDraftHandoff: mocks.handoff } }],
    recordApprovalRuleDraftHandoff: mocks.recordHandoff, minimize: mocks.minimize,
  };
  const useAgentStore = <T,>(select: (value: typeof state) => T) => {
    useSyncExternalStore(subscribe, () => revision);
    return select(state);
  };
  useAgentStore.getState = () => state;
  return { useAgentStore };
});
vi.mock("@/app/router", () => ({ router: {
  push: mocks.push, resolve: () => ({ fullPath: "/settings/custom-approval" }),
  get currentRoute() { return { value: { fullPath: mocks.currentPath } }; },
} }));
vi.mock("@/api", () => ({ settingServiceClientConnect: { updateSetting: mocks.updateSetting } }));
vi.mock("../logic/approvalRuleDraft", () => ({
  getApprovalRuleDraft: mocks.getDraft, getApprovalRuleDraftSource: mocks.getSource,
  revalidateApprovalRuleDraft: mocks.revalidate, consumeApprovalRuleDraft: mocks.consume,
}));
vi.mock("../logic/approvalRuleDraftTarget", () => ({
  isApprovalRuleDraftTargetReady: mocks.ready, openApprovalRuleDraftInEditor: mocks.open,
  applyApprovalRuleDraftInEditor: mocks.apply,
}));

const context = { workspaceName: "workspaces/sample", userName: "users/member@example.com", chatId: "chat-1" };
const action = { draftId: "draft-1", messageId: "message-1" };
const draft = { source: Source.CHANGE_DATABASE, title: "Production changes", description: "Review production changes", condition: 'resource.environment_id == "prod"', roles: ["roles/workspaceDBA", "roles/projectOwner"], noApprovalRequired: false, baseline: "internal baseline" };
const source = { sessionId: "editor-1", revision: "revision-1", mode: "create", source: Source.CHANGE_DATABASE, chatId: "chat-1" };
const roots: Root[] = [];
function renderButton() {
  const container = document.createElement("div");
  const root = createRoot(container); roots.push(root);
  const rerender = (draftId: string) => act(() => root.render(<ApprovalRuleDraftButton draftId={draftId} chatId="chat-1" messageId="message-1" />));
  rerender("draft-1");
  const button = container.querySelector("button");
  if (!button) throw new Error("Missing draft button");
  return { container, button, rerender, unmount: () => { act(() => root.unmount()); roots.splice(roots.indexOf(root), 1); } };
}
beforeEach(() => {
  vi.resetAllMocks();
  Object.assign(mocks, context, { currentChatId: context.chatId, chat: { id: context.chatId, workspaceName: context.workspaceName }, currentPath: "/initial", handoff: undefined });
  mocks.failures = {};
  mocks.getDraft.mockReturnValue(draft); mocks.getSource.mockReturnValue(undefined);
  mocks.revalidate.mockResolvedValue(draft); mocks.ready.mockReturnValue(true);
  mocks.recordHandoff.mockImplementation((_chat, _message, draftId, outcome) => { mocks.handoff = { draftId, outcome }; });
  mocks.push.mockImplementation(async () => { mocks.currentPath = "/settings/custom-approval"; });
});
afterEach(() => { act(() => { for (const root of roots.splice(0)) root.unmount(); }); vi.useRealTimers(); });

describe("ApprovalRuleDraftButton", () => {
  test.each(["open", "apply", "opened", "applied", "inactive", "no-approval", "loading", "unavailable"])("left-aligns the %s response action", async (state) => {
    if (state === "apply" || state === "applied") mocks.getSource.mockReturnValue(source);
    if (state === "opened" || state === "applied") {
      mocks.handoff = { draftId: "draft-1", outcome: state };
      mocks.getDraft.mockReturnValue(undefined);
    }
    if (state === "inactive") mocks.getDraft.mockReturnValue(undefined);
    if (state === "no-approval") mocks.getDraft.mockReturnValue({ ...draft, roles: [], noApprovalRequired: true });
    let finish: ((value: typeof draft) => void) | undefined;
    if (state === "loading") mocks.revalidate.mockImplementation(() => new Promise<typeof draft>((resolve) => { finish = resolve; }));
    if (state === "unavailable") mocks.revalidate.mockRejectedValueOnce(new Error("Unavailable"));
    const { button } = renderButton();
    if (state === "loading" || state === "unavailable") await act(async () => button.click());
    const group = button.closest("[data-agent-action-group]");
    expect(group).toHaveClass("justify-start");
    expect(group).not.toHaveClass("justify-end");
    if (finish) await act(async () => finish!(draft));
  });
  test("shows the validated source, title, ordered roles, condition, and unsaved placement warning", () => {
    const { container, button } = renderButton();
    expect(container.textContent).toContain("Database change");
    expect(container.textContent).toContain(draft.title);
    expect(Array.from(container.querySelectorAll("ol li"), (li) => li.textContent)).toEqual(["DBA", "Project owner"]);
    expect(container.querySelector("code")?.textContent).toBe(draft.condition);
    expect(container.querySelector('[role="alert"]')).toBeNull();
    expect(container.textContent).toContain("agent.approval-rule-draft.append-warning");
    expect(container.textContent).toContain("agent.approval-rule-draft.unsaved");
    expect(container.textContent).not.toContain(draft.baseline);
    expect(button.closest("[data-agent-action-group]")?.parentElement?.lastElementChild).toBe(button.closest("[data-agent-action-group]"));
    expect(mocks.open).not.toHaveBeenCalled();
  });
  test("shows a full no-approval warning after the condition and before unsaved draft actions", () => {
    mocks.getDraft.mockReturnValue({ ...draft, roles: [], noApprovalRequired: true });
    const { container, button } = renderButton();
    const warning = container.querySelector('[role="alert"]')!;
    expect(warning).toHaveClass("border", "border-warning/40", "bg-warning/10", "px-4", "py-3", "text-main");
    expect(warning).not.toHaveClass("bg-transparent", "border-0", "p-0", "text-xs");
    expect(warning.querySelector("h5")).toHaveTextContent("agent.approval-rule-draft.no-approval-title");
    expect(warning.querySelector("h5")).toHaveClass("font-semibold");
    expect(warning.textContent).toContain("agent.approval-rule-draft.no-approval-warning");
    expect(warning.previousElementSibling).toBe(container.querySelector("code"));
    expect(warning.nextElementSibling?.textContent).toBe("agent.approval-rule-draft.append-warning");
    expect(warning.nextElementSibling?.nextElementSibling?.textContent).toBe("agent.approval-rule-draft.unsaved");
    expect(button.closest('[role="alert"]')).toBeNull();
    const actions = button.closest("[data-agent-action-group]");
    expect(actions).toHaveClass("justify-start");
    expect(actions?.parentElement?.lastElementChild).toBe(actions);
    expect(container.querySelector("ol")).toBeNull();
  });
  test("explains in-place refinement and applies to the existing editor without saving", async () => {
    const editDraft = { ...draft, ruleIndex: 1 };
    const editSource = { ...source, mode: "edit", savedRule: { index: 1, baselineHash: "a09a5cb3b8de32d4d3068f4fe8f7d9d7c08d858b4917e4a9d96ae995c9b4c0a9" } };
    mocks.getDraft.mockReturnValue(editDraft);
    mocks.getSource.mockReturnValue(editSource);
    mocks.revalidate.mockResolvedValue(editDraft);
    const { container, button } = renderButton();
    expect(container.textContent).toContain("agent.approval-rule-draft.edit-note");
    expect(container.textContent).toContain("agent.approval-rule-draft.unsaved-edit");
    expect(container.textContent).not.toContain("agent.approval-rule-draft.append-warning");
    expect(button.textContent).toBe("agent.approval-rule-draft.apply");
    await act(async () => button.click());
    expect(mocks.apply).toHaveBeenCalledWith(editDraft, editSource, context, action);
    expect(mocks.push).not.toHaveBeenCalled();
    expect(mocks.open).not.toHaveBeenCalled();
    expect(mocks.updateSetting).not.toHaveBeenCalled();
  });
  test("opens only after a member click and records an unsaved handoff without writing settings", async () => {
    const { button } = renderButton();
    expect(button.textContent).toBe("agent.approval-rule-draft.open");
    expect(mocks.revalidate).not.toHaveBeenCalled();
    await act(async () => button.click());
    expect(mocks.revalidate).toHaveBeenCalledWith("draft-1", context);
    expect(mocks.push).toHaveBeenCalledWith({ name: WORKSPACE_ROUTE_CUSTOM_APPROVAL });
    expect(mocks.open).toHaveBeenCalledWith(draft, context, action);
    expect(mocks.recordHandoff).toHaveBeenCalledWith("chat-1", "message-1", "draft-1", "opened");
    expect(mocks.consume).toHaveBeenCalledWith("draft-1", context);
    expect(mocks.minimize).toHaveBeenCalledOnce();
    expect(button.disabled).toBe(true);
    expect(button.textContent).toBe("agent.approval-rule-draft.opened");
    expect(mocks.updateSetting).not.toHaveBeenCalled();
  });
  test("applies only to the captured native editor without navigation", async () => {
    mocks.getSource.mockReturnValue(source);
    const { button } = renderButton();
    expect(button.textContent).toBe("agent.approval-rule-draft.apply");
    await act(async () => button.click());
    expect(mocks.apply).toHaveBeenCalledWith(draft, source, context, action);
    expect(mocks.open).not.toHaveBeenCalled(); expect(mocks.push).not.toHaveBeenCalled();
    expect(mocks.recordHandoff).toHaveBeenCalledWith("chat-1", "message-1", "draft-1", "applied");
    expect(mocks.updateSetting).not.toHaveBeenCalled();
  });
  test.each(["opened", "applied"] as const)("restores only the %s receipt and never replays it", async (outcome) => {
    mocks.handoff = { draftId: "draft-1", outcome }; mocks.getDraft.mockReturnValue(undefined);
    const { button, container } = renderButton();
    expect(button.textContent).toBe(`agent.approval-rule-draft.${outcome}`);
    expect(button.disabled).toBe(true);
    expect(container.querySelector('[role="alert"]')).toBeNull();
    expect(container.textContent).toContain("agent.approval-rule-draft.handoff-note");
    expect(container.textContent).not.toContain("agent.approval-rule-draft.unsaved");
    await act(async () => button.click());
    expect(mocks.revalidate).not.toHaveBeenCalled();
  });
  test.each(["expired", "different-receipt", "wrong-chat", "wrong-workspace"])("disables an unavailable %s draft", (reason) => {
    if (reason === "expired" || reason === "different-receipt") mocks.getDraft.mockReturnValue(undefined);
    if (reason === "different-receipt") mocks.handoff = { draftId: "other", outcome: "opened" };
    if (reason === "wrong-chat") mocks.currentChatId = "other";
    if (reason === "wrong-workspace") mocks.chat.workspaceName = "workspaces/another";
    const { button, container } = renderButton();
    expect(button.disabled).toBe(true);
    expect(container.textContent).toContain("agent.approval-rule-draft.inactive");
    expect(mocks.revalidate).not.toHaveBeenCalled();
  });
  test.each(["user", "workspace", "chat", "chat-owner", "route"])("refuses %s changes while revalidating", async (changed) => {
    let finish!: (value: typeof draft) => void;
    mocks.revalidate.mockImplementation(() => new Promise<typeof draft>((resolve) => { finish = resolve; }));
    const { button, container } = renderButton();
    act(() => button.click());
    if (changed === "user") mocks.userName = "users/another@example.com";
    if (changed === "workspace") mocks.workspaceName = "workspaces/another";
    if (changed === "chat") mocks.currentChatId = "other";
    if (changed === "chat-owner") mocks.chat.workspaceName = "workspaces/another";
    if (changed === "route") mocks.currentPath = "/another";
    await act(async () => finish(draft));
    expect(mocks.open).not.toHaveBeenCalled(); expect(mocks.apply).not.toHaveBeenCalled(); expect(mocks.push).not.toHaveBeenCalled();
    expect(mocks.recordHandoff).not.toHaveBeenCalled(); expect(mocks.consume).not.toHaveBeenCalled(); expect(mocks.minimize).not.toHaveBeenCalled();
    expect(container.querySelector('[role="alert"]')?.textContent).toContain(changed === "route"
      ? "agent.draft-handoff.retry-hint"
      : "agent.approval-rule-draft.unavailable");
  });
  test.each(["permission", "editor-revision"])("keeps %s failures unsaved and retryable", async (reason) => {
    mocks.getSource.mockReturnValue(source);
    if (reason === "permission") mocks.revalidate.mockRejectedValueOnce(new Error("Sensitive details"));
    else mocks.apply.mockRejectedValueOnce(new Error("Sensitive details"));
    const { button, container } = renderButton(); await act(async () => button.click());
    expect(button.disabled).toBe(false); expect(container.textContent).not.toContain("Sensitive details");
    const warning = container.querySelector('[role="alert"]')!;
    expect(warning).toHaveClass("border-warning/40", "bg-warning/10", "px-4", "py-3", "text-main");
    expect(warning).not.toHaveClass("text-error", "border-0", "bg-transparent");
    expect(warning.querySelector("button")).toBeNull();
    expect(button.closest("[data-agent-action-group]")?.previousElementSibling).toBe(warning);
    expect(mocks.recordHandoff).not.toHaveBeenCalled(); expect(mocks.consume).not.toHaveBeenCalled(); expect(mocks.minimize).not.toHaveBeenCalled();
  });
  test("labels a temporary handoff failure as Retry and preserves the unsaved draft", async () => {
    mocks.open.mockRejectedValueOnce(new Error("Temporary editor failure"));
    const { button, container } = renderButton();
    await act(async () => button.click());
    const retry = container.querySelector("button")!;
    expect(retry.textContent).toContain("common.retry");
    expect(retry.disabled).toBe(false);
    expect(container.textContent).not.toContain("agent.approval-rule-draft.unavailable");
    expect(mocks.consume).not.toHaveBeenCalled();
    await act(async () => retry.click());
    expect(mocks.open).toHaveBeenCalledTimes(2);
    expect(mocks.consume).toHaveBeenCalledOnce();
    expect(mocks.recordHandoff).toHaveBeenCalledOnce();
    expect(mocks.updateSetting).not.toHaveBeenCalled();
  });
  test.each(["validation", "apply"])("disables a stale approval proposal rejected during %s", async (stage) => {
    mocks.getSource.mockReturnValue(source);
    const blocked = new DraftHandoffBlockedError("Private stale details");
    if (stage === "validation") mocks.revalidate.mockRejectedValueOnce(blocked);
    else mocks.apply.mockRejectedValueOnce(blocked);
    const { button, container } = renderButton();
    await act(async () => button.click());
    const action = container.querySelector("button")!;
    expect(action.disabled).toBe(true);
    expect(action.textContent).toContain("agent.approval-rule-draft.apply");
    expect(container.textContent).toContain("agent.approval-rule-draft.unavailable");
    expect(container.textContent).not.toContain("Private stale details");
    await act(async () => action.click());
    expect(mocks.revalidate).toHaveBeenCalledOnce();
    expect(mocks.consume).not.toHaveBeenCalled();
    expect(mocks.recordHandoff).not.toHaveBeenCalled();
    expect(mocks.updateSetting).not.toHaveBeenCalled();
  });
  test("does not carry a blocked state into a newly prepared proposal", async () => {
    mocks.revalidate.mockRejectedValueOnce(new DraftHandoffBlockedError("Stale"));
    const { button, container, rerender } = renderButton();
    await act(async () => button.click());
    expect(button.disabled).toBe(true);
    rerender("draft-2");
    expect(button.disabled).toBe(false);
    expect(container.querySelector('[role="alert"]')).toBeNull();
    await act(async () => button.click());
    expect(mocks.revalidate).toHaveBeenCalledTimes(2);
    expect(mocks.consume).toHaveBeenCalledWith("draft-2", context);
  });
  test("retains the blocked state after its action remounts without blocking a fresh proposal", async () => {
    mocks.revalidate.mockRejectedValueOnce(new DraftHandoffBlockedError("Stale"));
    const initial = renderButton();
    await act(async () => initial.button.click());
    expect(initial.button.disabled).toBe(true);
    initial.unmount();
    const reopened = renderButton();
    expect(reopened.button.disabled).toBe(true);
    expect(reopened.container.querySelector('[role="alert"]')).not.toBeNull();
    await act(async () => reopened.button.click());
    expect(mocks.revalidate).toHaveBeenCalledOnce();
    reopened.rerender("draft-2");
    expect(reopened.button.disabled).toBe(false);
    expect(reopened.container.querySelector('[role="alert"]')).toBeNull();
    await act(async () => reopened.button.click());
    expect(mocks.consume).toHaveBeenCalledWith("draft-2", context);
  });
  test("blocks duplicate clicks and minimizes only after the native form finishes filling", async () => {
    let finish!: () => void;
    mocks.open.mockImplementation(() => new Promise<void>((resolve) => { finish = resolve; }));
    const { button } = renderButton();
    await act(async () => { button.click(); button.click(); });
    expect(mocks.revalidate).toHaveBeenCalledOnce(); expect(mocks.open).toHaveBeenCalledOnce();
    expect(mocks.minimize).not.toHaveBeenCalled();
    await act(async () => finish()); expect(mocks.minimize).toHaveBeenCalledOnce();
  });
  test("waits for the native target and rechecks the route before opening", async () => {
    vi.useFakeTimers(); mocks.ready.mockReturnValue(false);
    const { button } = renderButton(); await act(async () => button.click());
    expect(mocks.open).not.toHaveBeenCalled();
    mocks.ready.mockImplementation(() => { mocks.currentPath = "/another"; return true; });
    await act(async () => vi.advanceTimersByTimeAsync(50));
    expect(mocks.open).not.toHaveBeenCalled(); expect(mocks.consume).not.toHaveBeenCalled();
  });
});
