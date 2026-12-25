import { SHA256 } from "crypto-js";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import {
  PROJECT_V1_ROUTE_PLAN_DETAIL,
  PROJECT_V1_ROUTE_PLAN_DETAIL_SPEC_DETAIL,
} from "@/app/router/handles";
import {
  type AgentSqlFixSource,
  type AgentSqlFixTargetState,
  notifyAgentSqlFixTargetChanged,
  registerAgentSqlFixTarget,
} from "../logic/sqlFix";
import { useAgentStore } from "../store/agent";
import { AgentSqlFixReviewAction } from "./AgentSqlFixReviewAction";

const mocks = vi.hoisted(() => ({
  notify: vi.fn(),
  push: vi.fn(),
  userName: "users/member@example.com",
  workspaceName: "workspaces/demo",
  route: {
    name: "",
    fullPath: "/projects/other/plans/7",
    params: { projectId: "other", planId: "7" } as Record<string, string | undefined>,
  },
}));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));
vi.mock("@/stores", () => ({ pushNotification: mocks.notify }));
vi.mock("@/app/router", () => ({
  router: {
    push: mocks.push,
    resolve: (to: { params: Record<string, string> }) => ({ fullPath: `/projects/${to.params.projectId}/plans/${to.params.planId}${to.params.specId ? `/specs/${to.params.specId}` : ""}` }),
    get currentRoute() { return { value: mocks.route }; },
  },
}));
vi.mock("@/stores/app", () => {
  const state = {
    get currentUser() { return { name: mocks.userName }; },
    workspaceResourceName: () => mocks.workspaceName,
  };
  const useAppStore = <T,>(selector: (value: typeof state) => T) => selector(state);
  useAppStore.getState = () => state;
  return { useAppStore };
});
vi.mock("@/components/monaco/DiffMonaco", () => ({
  DiffMonaco: ({ original, modified }: { original: string; modified: string }) => (
    <div><pre aria-label="original SQL">{original}</pre><pre aria-label="proposed SQL">{modified}</pre></div>
  ),
}));

const original = "CREATE TABLE sample (\n  id INT,\n);";
const proposed = "CREATE TABLE sample (\n  id INT\n);";
const hash = SHA256(original).toString();
const resource = { kind: "plan" as const, name: "projects/p/plans/42", project: "projects/p", label: "projects/p/plans/42" };
let chatId: string;
let source: AgentSqlFixSource;
let currentSql: string;
let targetStatus: AgentSqlFixTargetState["status"];
let staleReason: AgentSqlFixTargetState["staleReason"];
let unregister: () => void;
let revealCount: number;
let applyCount: number;

beforeEach(() => {
  mocks.notify.mockClear();
  mocks.push.mockReset();
  mocks.userName = "users/member@example.com";
  mocks.workspaceName = "workspaces/demo";
  mocks.route = { name: "", fullPath: "/projects/other/plans/7", params: { projectId: "other", planId: "7" } };
  mocks.push.mockImplementation(async (to: { name: string; params: Record<string, string> }) => {
    mocks.route = {
      name: to.name,
      fullPath: `/projects/${to.params.projectId}/plans/${to.params.planId}${to.params.specId ? `/specs/${to.params.specId}` : ""}`,
      params: { ...to.params },
    };
  });
  useAgentStore.setState({
    workspaceName: "workspaces/demo", userEmail: "member@example.com",
    chats: [], messagesByChatId: {}, currentChatId: null,
    sqlFixSourcesByChatId: {}, sqlFixDraftsById: {},
    queuedUserMessagesByChatId: {}, queuedUserMessageInFlightByChatId: {},
    abortControllersByChatId: {}, remoteBusyChatIds: {}, visible: true, minimized: false,
  });
  chatId = useAgentStore.getState().createChat({ context: resource.project, workspaceName: "workspaces/demo", capability: { kind: "diagnostic", resource } }).id;
  source = {
    identity: JSON.stringify(["workspaces/demo", "users/member@example.com"]),
    pageKey: "projects/p/plans/42", resource, sourceId: "projects/p/plans/42/planCheckRun",
    plan: resource.name, specId: "spec-1", sheet: `projects/p/sheets/${hash}`,
    targets: ["instances/i/databases/app"], sha256: hash, sql: original,
  };
  useAgentStore.setState({ sqlFixDraftsById: { "fix-1": { id: "fix-1", chatId, source, sql: proposed } } });
  currentSql = original; targetStatus = "ready"; revealCount = 0; applyCount = 0;
  staleReason = undefined;
  unregister = registerAgentSqlFixTarget({
    capture: () => undefined,
    reveal: () => { revealCount++; return true; },
    inspect: () => ({ status: targetStatus, currentSql, staleReason }),
    apply: (_source, sql) => {
      applyCount++;
      if (targetStatus !== "ready" || currentSql !== original) return false;
      currentSql = sql; return true;
    },
  });
});

afterEach(() => { cleanup(); unregister(); });

const show = () => render(<AgentSqlFixReviewAction action={{ kind: "review-sql-fix", draftId: "fix-1" }} chatId={chatId} />);
const open = () => {
  const entry =
    document.querySelector<HTMLButtonElement>("[data-agent-action-review-sql-fix]") ??
    document.querySelector<HTMLButtonElement>("[data-agent-action-view-sql-fix]");
  if (!entry) throw new Error("Missing SQL fix review or preview action");
  fireEvent.click(entry);
};
const dialog = () => within(screen.getByRole("dialog"));
const expectPreview = () => {
  expect(screen.getByRole("dialog", { name: "agent.sql-fix.view-suggestion" })).toBeDefined();
  expect(dialog().queryByRole("button", { name: "agent.sql-fix.apply" })).toBeNull();
  expect(dialog().queryByRole("button", { name: "common.cancel" })).toBeNull();
  expect(dialog().getAllByRole("button", { name: "common.close" }).length).toBeGreaterThan(0);
};

describe("AgentSqlFixReviewAction", () => {
  test("offers only Review SQL fix when the exact source is ready", () => {
    show();
    const review = screen.getByRole("button", { name: "agent.sql-fix.review" });
    expect(review).toBeEnabled();
    expect(review.querySelector("svg")).toHaveAttribute("width", "14");
    expect(review.querySelector("svg")).toHaveAttribute("height", "14");
    expect(screen.queryByRole("button", { name: "agent.sql-fix.view-suggestion" })).toBeNull();
    expect(screen.queryByRole("button", { name: "agent.sql-fix.review-current" })).toBeNull();
    expect(screen.queryByRole("button", { name: "agent.sql-fix.open-original" })).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  test.each(["stale", "readonly", "permission-denied", "unavailable", "busy"] as const)("keeps %s recovery commands inside the framed status alert footer", (status) => {
    targetStatus = status === "busy" ? "ready" : status;
    if (status === "busy") useAgentStore.setState({ remoteBusyChatIds: { [chatId]: true } });
    const { container } = show();
    const reason = screen.getByRole(status === "busy" ? "note" : "alert");
    const commands = screen.getAllByRole("button");
    const row = commands[0].closest("[data-slot='alert-actions']");
    const footer = reason.querySelector("[data-slot='alert-footer']");
    expect(row).not.toBeNull();
    expect(footer).not.toBeNull();
    expect(row?.parentElement).toBe(footer);
    expect(footer?.parentElement?.parentElement).toBe(reason);
    expect(footer?.parentElement?.lastElementChild).toBe(footer);
    const region = status === "busy" ? screen.getByRole("status") : reason;
    expect(region.parentElement).toBe(container.firstElementChild);
    expect(region.parentElement?.lastElementChild).toBe(region);
    expect(row).toHaveClass("justify-start", "flex-wrap", "gap-2");
    expect(within(reason).getAllByRole("button")).toEqual(commands);
    for (const command of commands) expect(command.parentElement).toBe(row);
  });

  test.each(["busy", "stale", "readonly", "permission-denied", "unavailable"] as const)("uses the same framed %s status alert in the response and dialog", async (status) => {
    const { container } = show();
    const entryStatus = screen.getByRole("status");
    expect(entryStatus).toBeEmptyDOMElement();
    open();
    await screen.findByLabelText("original SQL");
    const dialogStatus = dialog().getByRole("status");
    expect(dialogStatus).toBeEmptyDOMElement();
    act(() => {
      if (status === "busy") useAgentStore.setState({ remoteBusyChatIds: { [chatId]: true } });
      else {
        targetStatus = status;
        notifyAgentSqlFixTargetChanged();
      }
    });
    const role = status === "busy" ? "note" : "alert";
    const entry = within(container).getByRole(role, { hidden: true });
    const preview = dialog().getByRole(role);
    expect(within(container).getByRole("status", { hidden: true })).toBe(entryStatus);
    expect(dialog().getByRole("status")).toBe(dialogStatus);
    if (status === "busy") {
      expect(entryStatus).toContainElement(entry);
      expect(dialogStatus).toContainElement(preview);
    } else {
      expect(entryStatus).toBeEmptyDOMElement();
      expect(dialogStatus).toBeEmptyDOMElement();
    }
    expect(entry).toHaveTextContent(`agent.sql-fix.${status}`);
    expect(preview).toHaveTextContent(`agent.sql-fix.${status}`);
    expect(entry).toHaveClass("border", "px-4", "py-3", "text-sm");
    expect(entry).not.toHaveClass("bg-transparent", "border-0", "p-0", "text-xs");
    expect(preview.className).toBe(entry.className);
    expect(preview).toHaveClass(status === "busy" ? "border-info/40" : "border-warning/40");
    expect(preview.querySelector("svg")?.getAttribute("class")).toBe(entry.querySelector("svg")?.getAttribute("class"));
    expect(dialog().queryByRole("button", { name: "agent.sql-fix.apply" })).toBeNull();
    expect(currentSql).toBe(original);
    expect(applyCount).toBe(0);
  });

  test("uses one informational alert while loading without offering Apply", async () => {
    targetStatus = "loading";
    show(); open();
    await screen.findByLabelText("original SQL");
    const alert = within(dialog().getByRole("status")).getByRole("note");
    expect(alert).toHaveTextContent("agent.sql-fix.loading");
    expect(alert).toHaveClass("border-info/40");
    expect(screen.getAllByRole("status")).toHaveLength(1);
    expect(dialog().queryByRole("button", { name: "agent.sql-fix.apply" })).toBeNull();
    expect(currentSql).toBe(original);
    expect(applyCount).toBe(0);
  });

  test("keeps review commands in the final action row after the unsaved notice", () => {
    show(); open();
    const apply = screen.getByRole("button", { name: "agent.sql-fix.apply" });
    const actions = apply.closest("[data-agent-action-group]");
    expect(actions).not.toBeNull();
    expect(actions?.parentElement?.lastElementChild).toBe(actions);
    expect(actions?.previousElementSibling?.textContent).toContain("agent.sql-fix.unsaved-only");
    expect(screen.getByRole("button", { name: "common.cancel" }).parentElement).toBe(actions);
    for (const command of within(actions as HTMLElement).getAllByRole("button")) {
      expect(command).toHaveClass("h-auto", "min-h-8", "px-3", "py-1.5", "gap-1.5", "text-compact", "leading-5");
      expect(command).not.toHaveClass("min-h-7", "px-2", "py-2", "text-xs", "leading-4");
    }
  });

  test("keeps the stale SQL handoff beside the other final review commands", () => {
    targetStatus = "stale";
    show(); open();
    const current = dialog().getByRole("button", { name: "agent.sql-fix.review-current" });
    const close = dialog().getAllByRole("button", { name: "common.close" }).at(-1);
    expect(current.closest("[data-agent-action-group]")).toBe(close?.closest("[data-agent-action-group]"));
    for (const command of [current, close!]) {
      expect(command).toHaveClass("h-auto", "min-h-8", "px-3", "py-1.5", "gap-1.5", "text-compact", "leading-5");
      expect(command).not.toHaveClass("min-h-7", "px-2", "py-2", "text-xs", "leading-4");
    }
    expectPreview();
  });

  test("reviews exact original/proposed SQL without changing the editor until Apply", async () => {
    show();
    expect(revealCount).toBe(0);
    expect(applyCount).toBe(0);
    open();
    expect(revealCount).toBe(1);
    expect((await screen.findByLabelText("original SQL")).textContent).toBe(original);
    expect(screen.getByLabelText("proposed SQL").textContent).toBe(proposed);
    expect(currentSql).toBe(original);
    expect(applyCount).toBe(0);
    fireEvent.click(screen.getByRole("button", { name: "agent.sql-fix.apply" }));
    expect(currentSql).toBe(proposed);
    expect(applyCount).toBe(1);
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(useAgentStore.getState().minimized).toBe(true);
  });

  test("Cancel leaves the editor and chat unchanged", () => {
    show(); open();
    fireEvent.click(screen.getByRole("button", { name: "common.cancel" }));
    expect(currentSql).toBe(original);
    expect(applyCount).toBe(0);
    expect(useAgentStore.getState().minimized).toBe(false);
  });

  test("closes the review through a compact neutral header control without applying SQL", async () => {
    show(); open();
    await screen.findByLabelText("original SQL");
    const close = dialog().getByRole("button", { name: "common.close" });
    expect(close).toHaveClass("h-7", "text-control");
    expect(close).not.toHaveClass("text-accent", "hover:bg-accent/10");
    expect(close.querySelector("svg")).toHaveClass("lucide-x");
    expect(close.querySelector("svg")).toHaveAttribute("width", "16");
    expect(close.querySelector("svg")).toHaveAttribute("aria-hidden", "true");
    fireEvent.click(close);
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(currentSql).toBe(original);
    expect(applyCount).toBe(0);
    expect(useAgentStore.getState().minimized).toBe(false);
  });

  test.each(["stale", "readonly", "permission-denied", "unavailable"] as const)("explains a %s editor before opening a preview without Apply", (status) => {
    targetStatus = status;
    show();
    expect(screen.getByRole("alert")).toHaveTextContent(`agent.sql-fix.${status}`);
    expect(screen.queryByRole("button", { name: "agent.sql-fix.review" })).toBeNull();
    expect(screen.getByRole("button", { name: "agent.sql-fix.view-suggestion" })).toBeEnabled();
    open();
    expectPreview();
    expect(dialog().getByRole("alert")).toHaveTextContent(`agent.sql-fix.${status}`);
    expect(revealCount).toBe(0);
    expect(mocks.push).not.toHaveBeenCalled();
    expect(currentSql).toBe(original);
    expect(applyCount).toBe(0);
  });

  test.each([
    "context-mismatch", "spec-mismatch", "revision-mismatch", "targets-mismatch", "sql-mismatch",
  ] as const)("explains the %s reason before opening a read-only suggestion", (reason) => {
    targetStatus = "stale";
    staleReason = reason;
    show();
    const message = `agent.sql-fix.stale-reasons.${reason}`;
    expect(screen.getByRole("alert")).toHaveTextContent(message);
    const recovery = reason === "context-mismatch" || reason === "spec-mismatch" ? "open-original" : "review-current";
    const primary = screen.getByRole("button", { name: `agent.sql-fix.${recovery}` });
    const view = screen.getByRole("button", { name: "agent.sql-fix.view-suggestion" });
    expect(within(screen.getByRole("alert")).getAllByRole("button")).toEqual([view, primary]);
    expect(primary).toBeEnabled();
    expect(primary).toHaveAttribute("data-agent-primary-action");
    expect(view).not.toHaveAttribute("data-agent-primary-action");
    expect(primary).toHaveClass("bg-accent/10", "text-accent");
    expect(view).toHaveClass("border", "border-control-border", "bg-transparent", "text-control", "hover:bg-control-bg");
    expect(view).not.toHaveClass("bg-control-bg", "hover:underline", "text-accent");
    for (const command of [view, primary]) {
      expect(command).toHaveClass("h-auto", "min-h-7", "px-2", "py-1", "gap-1.5", "text-xs", "leading-4", "whitespace-normal", "wrap-anywhere");
      expect(command).not.toHaveClass("min-h-8", "px-3", "py-1.5", "gap-2", "text-compact", "leading-5");
    }
    expect(view.lastChild).toBe(view.lastElementChild);
    expect(view.firstChild).not.toBe(view.lastElementChild);
    expect(view.lastElementChild).toHaveClass("lucide-eye", "shrink-0");
    expect(view.lastElementChild).toHaveAttribute("width", "14");
    expect(view.lastElementChild).toHaveAttribute("height", "14");
    open();
    expectPreview();
    expect(dialog().getByRole("alert")).toHaveTextContent(message);
    expect(dialog().getByRole("button", { name: `agent.sql-fix.${recovery}` })).toBeEnabled();
    expect(revealCount).toBe(0);
    expect(mocks.push).not.toHaveBeenCalled();
    expect(applyCount).toBe(0);
  });

  test.each(["readonly", "permission-denied"] as const)("offers only View suggestion for a %s target", (status) => {
    targetStatus = status;
    show();
    expect(screen.getByRole("button", { name: "agent.sql-fix.view-suggestion" })).toHaveAttribute("data-agent-primary-action");
    expect(screen.queryByRole("button", { name: "agent.sql-fix.review-current" })).toBeNull();
    expect(screen.queryByRole("button", { name: "agent.sql-fix.open-original" })).toBeNull();
    open();
    expectPreview();
    expect(dialog().queryByRole("button", { name: "agent.sql-fix.review-current" })).toBeNull();
    expect(dialog().queryByRole("button", { name: "agent.sql-fix.open-original" })).toBeNull();
  });

  test("keeps an unknown stale reason actionable as current SQL rather than Apply", () => {
    targetStatus = "stale";
    show();
    expect(screen.getByRole("alert")).toHaveTextContent("agent.sql-fix.stale");
    expect(screen.getByRole("button", { name: "agent.sql-fix.review-current" })).toHaveAttribute("data-agent-primary-action");
    open();
    expectPreview();
  });

  test("does not invent an original-change route for an unsaved draft", () => {
    source.plan = "projects/p/plans/-101";
    source.sheet = "projects/p/sheets/-102";
    source.pageKey = "p/create";
    targetStatus = "stale";
    staleReason = "context-mismatch";
    show();
    expect(screen.getByRole("alert")).toHaveTextContent("agent.sql-fix.stale-reasons.context-mismatch");
    expect(screen.getByRole("button", { name: "agent.sql-fix.view-suggestion" })).toBeEnabled();
    expect(screen.queryByRole("button", { name: "agent.sql-fix.open-original" })).toBeNull();
    expect(screen.queryByRole("button", { name: "agent.sql-fix.review-current" })).toBeNull();
    open();
    expectPreview();
    expect(dialog().queryByRole("button", { name: "agent.sql-fix.open-original" })).toBeNull();
    expect(mocks.push).not.toHaveBeenCalled();
    expect(revealCount).toBe(0);
  });

  test("explains an SQL mismatch even when the adapter reports ready", () => {
    currentSql = "SELECT 1;";
    show();
    expect(screen.getByRole("alert")).toHaveTextContent("agent.sql-fix.stale-reasons.sql-mismatch");
    expect(screen.getByRole("button", { name: "agent.sql-fix.review-current" })).toBeEnabled();
    open();
    expectPreview();
    expect(dialog().getByRole("alert")).toHaveTextContent("agent.sql-fix.stale-reasons.sql-mismatch");
    expect(revealCount).toBe(0);
    expect(applyCount).toBe(0);
  });

  test("refreshes the explanation when the blocking reason changes", () => {
    targetStatus = "stale";
    staleReason = "targets-mismatch";
    show(); open();
    act(() => {
      staleReason = "sql-mismatch";
      notifyAgentSqlFixTargetChanged();
    });
    expect(dialog().getByRole("alert")).toHaveTextContent("agent.sql-fix.stale-reasons.sql-mismatch");
    expectPreview();
  });

  test("requires explicit review when an open preview becomes ready", async () => {
    targetStatus = "stale";
    staleReason = "sql-mismatch";
    show(); open();
    expect(dialog().getByRole("alert")).toHaveTextContent("agent.sql-fix.stale-reasons.sql-mismatch");
    act(() => {
      targetStatus = "ready";
      staleReason = undefined;
      notifyAgentSqlFixTargetChanged();
    });
    expectPreview();
    expect(dialog().queryByRole("alert")).toBeNull();
    expect(dialog().getByRole("button", { name: "agent.sql-fix.review" })).toBeEnabled();
    expect(revealCount).toBe(0);
    await act(async () => fireEvent.click(dialog().getByRole("button", { name: "agent.sql-fix.review" })));
    expect(screen.getByRole("dialog", { name: "agent.sql-fix.review" })).toBeDefined();
    expect(dialog().getByRole("button", { name: "agent.sql-fix.apply" })).toBeEnabled();
    expect(revealCount).toBe(1);
    expect(applyCount).toBe(0);
  });

  test("keeps loading review enabled so it can mount the original editor", () => {
    targetStatus = "loading";
    show();
    expect(screen.getByRole("button", { name: "agent.sql-fix.review" })).toBeEnabled();
    expect(screen.queryByRole("button", { name: "agent.sql-fix.view-suggestion" })).toBeNull();
    open();
    expect(revealCount).toBe(1);
    expect(screen.getByRole("dialog", { name: "agent.sql-fix.review" })).toBeDefined();
    expect(dialog().getByRole("status")).toHaveTextContent("agent.sql-fix.loading");
    expect(dialog().queryByRole("button", { name: "agent.sql-fix.apply" })).toBeNull();
    act(() => {
      targetStatus = "ready";
      notifyAgentSqlFixTargetChanged();
    });
    expect(dialog().getByRole("button", { name: "agent.sql-fix.apply" })).toBeEnabled();
    expect(dialog().queryByRole("alert")).toBeNull();
    expect(applyCount).toBe(0);
  });

  test("rechecks a ready entry before revealing a newly readonly editor", () => {
    show();
    targetStatus = "readonly";
    fireEvent.click(screen.getByRole("button", { name: "agent.sql-fix.review" }));
    expectPreview();
    expect(dialog().getByRole("alert")).toHaveTextContent("agent.sql-fix.readonly");
    expect(revealCount).toBe(0);
    expect(applyCount).toBe(0);
  });

  test("rechecks the source SQL before opening a ready review", () => {
    show();
    currentSql = "SELECT 1;";
    fireEvent.click(screen.getByRole("button", { name: "agent.sql-fix.review" }));
    expectPreview();
    expect(dialog().getByRole("alert")).toHaveTextContent("agent.sql-fix.stale-reasons.sql-mismatch");
    expect(revealCount).toBe(0);
    expect(currentSql).toBe("SELECT 1;");
    expect(applyCount).toBe(0);
  });

  test("rechecks ownership before acting on an entry rendered for another identity", () => {
    show();
    mocks.userName = "users/other@example.com";
    fireEvent.click(screen.getByRole("button", { name: "agent.sql-fix.review" }));
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(revealCount).toBe(0);
    expect(mocks.push).not.toHaveBeenCalled();
    expect(applyCount).toBe(0);
  });

  test.each(["ready", "stale", "readonly", "unavailable"] as const)("disables every %s entry command while its chat is busy", (status) => {
    targetStatus = status;
    useAgentStore.setState({ remoteBusyChatIds: { [chatId]: true } });
    show();
    const buttons = screen.getAllByRole("button");
    expect(buttons.length).toBeGreaterThan(0);
    for (const button of buttons) expect(button).toBeDisabled();
    for (const button of buttons) fireEvent.click(button);
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(revealCount).toBe(0);
    expect(mocks.push).not.toHaveBeenCalled();
  });

  test.each(["running", "awaiting_user", "paused", "error", "queued", "in-flight", "archived"] as const)("does not review SQL while its chat is %s", (reason) => {
    if (reason === "queued") {
      useAgentStore.setState({ queuedUserMessagesByChatId: {
        [chatId]: { id: "queued-message", chatId, text: "Inspect the plan", page: { path: "/projects/p/plans/42", title: "Plan" } },
      } });
    } else if (reason === "in-flight") {
      useAgentStore.setState({ queuedUserMessageInFlightByChatId: { [chatId]: true } });
    } else {
      useAgentStore.setState(state => ({ chats: state.chats.map(chat => chat.id === chatId
        ? { ...chat, ...(reason === "archived" ? { archived: true } : { status: reason }) }
        : chat) }));
    }
    show();
    const review = screen.getByRole("button", { name: "agent.sql-fix.review" });
    expect(review).toBeDisabled();
    expect(screen.getByRole("status")).toHaveTextContent("agent.sql-fix.busy");
    fireEvent.click(review);
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(revealCount).toBe(0);
    expect(applyCount).toBe(0);
    expect(useAgentStore.getState().minimized).toBe(false);
  });

  test("rejects a target that becomes stale immediately before Apply", () => {
    show(); open();
    currentSql = "SELECT 1;"; targetStatus = "stale";
    fireEvent.click(screen.getByRole("button", { name: "agent.sql-fix.apply" }));
    expect(currentSql).toBe("SELECT 1;");
    expect(applyCount).toBe(0);
    expect(screen.getByRole("dialog")).toBeDefined();
    expect(dialog().getByRole("alert").textContent).toContain("agent.sql-fix.stale");
    expectPreview();
  });

  test("updates Apply eligibility when editor permissions change", () => {
    show(); open();
    act(() => { targetStatus = "permission-denied"; notifyAgentSqlFixTargetChanged(); });
    expectPreview();
    expect(dialog().getByRole("alert").textContent).toContain("agent.sql-fix.permission-denied");
  });

  test.each(["loading", "readonly", "permission-denied", "unavailable"] as const)("rechecks an editor that becomes %s immediately before Apply", (status) => {
    show(); open();
    targetStatus = status;
    fireEvent.click(dialog().getByRole("button", { name: "agent.sql-fix.apply" }));
    expect(dialog().queryByRole("button", { name: "agent.sql-fix.apply" })).toBeNull();
    expect(dialog().getByRole(status === "loading" ? "status" : "alert")).toHaveTextContent(`agent.sql-fix.${status}`);
    expect(currentSql).toBe(original);
    expect(applyCount).toBe(0);
    expect(mocks.notify).not.toHaveBeenCalled();
    expect(useAgentStore.getState().minimized).toBe(false);
  });

  test("rechecks the exact SQL immediately before Apply even if the editor reports ready", () => {
    show(); open();
    currentSql = "SELECT 1;";
    fireEvent.click(dialog().getByRole("button", { name: "agent.sql-fix.apply" }));
    expectPreview();
    expect(dialog().getByRole("alert")).toHaveTextContent("agent.sql-fix.stale-reasons.sql-mismatch");
    expect(currentSql).toBe("SELECT 1;");
    expect(applyCount).toBe(0);
    expect(mocks.notify).not.toHaveBeenCalled();
    expect(useAgentStore.getState().minimized).toBe(false);
  });

  test("does not reconstruct a missing runtime source from a persisted action", () => {
    useAgentStore.setState({ sqlFixDraftsById: {} });
    show();
    expect(screen.queryByLabelText("original SQL")).toBeNull();
    expect(screen.getByRole("alert").textContent).toContain("agent.sql-fix.original-unavailable");
    expect(screen.getAllByText("agent.sql-fix.original-unavailable")).toHaveLength(1);
    expect(screen.queryByRole("button")).toBeNull();
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(revealCount).toBe(0);
    expect(mocks.push).not.toHaveBeenCalled();
    expect(applyCount).toBe(0);
  });

  test("rejects Apply after another chat becomes selected", () => {
    show(); open();
    act(() => { useAgentStore.getState().createChat({ context: "projects/other" }); });
    expect(screen.queryByRole("button", { name: "agent.sql-fix.apply" })).toBeNull();
    expect(screen.queryByLabelText("original SQL")).toBeNull();
    expect(applyCount).toBe(0);
  });

  test("does not minimize or claim success when the editor rejects Apply", () => {
    unregister();
    unregister = registerAgentSqlFixTarget({ capture: () => undefined, reveal: () => {}, inspect: () => ({ status: "ready", currentSql }), apply: () => false });
    show(); open();
    fireEvent.click(screen.getByRole("button", { name: "agent.sql-fix.apply" }));
    expect(currentSql).toBe(original);
    expect(screen.getByRole("dialog")).toBeDefined();
    expect(screen.getByRole("alert").textContent).toContain("agent.sql-fix.apply-failed");
    expect(dialog().getByRole("alert")).toHaveClass("border-error/40", "bg-error/10");
    expect(useAgentStore.getState().minimized).toBe(false);
  });

  test("waits for guarded navigation before opening the Agent-layer review", async () => {
    let finishReveal!: () => void;
    unregister();
    unregister = registerAgentSqlFixTarget({ capture: () => undefined, reveal: () => new Promise<void>(resolve => { finishReveal = resolve; }), inspect: () => ({ status: "ready", currentSql }), apply: () => false });
    show(); open();
    expect(screen.queryByRole("dialog")).toBeNull();
    await act(async () => finishReveal());
    expect(screen.getByRole("dialog")).toBeDefined();
    expect(applyCount).toBe(0);
  });

  test("does not open a pending review after the selected chat changes", async () => {
    let finishReveal!: () => void;
    unregister();
    unregister = registerAgentSqlFixTarget({ capture: () => undefined, reveal: () => new Promise<void>(resolve => { finishReveal = resolve; }), inspect: () => ({ status: "ready", currentSql }), apply: () => false });
    show(); open();
    await act(async () => {
      useAgentStore.getState().createChat({ context: "projects/other" });
      finishReveal();
    });
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(applyCount).toBe(0);
  });

  test("does not open a pending review after the authenticated identity changes", async () => {
    let finishReveal!: () => void;
    unregister();
    unregister = registerAgentSqlFixTarget({ capture: () => undefined, reveal: () => new Promise<void>(resolve => { finishReveal = resolve; }), inspect: () => ({ status: "ready", currentSql }), apply: () => false });
    show(); open();
    await act(async () => {
      mocks.userName = "users/other@example.com";
      finishReveal();
    });
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(useAgentStore.getState().minimized).toBe(false);
    expect(applyCount).toBe(0);
  });

  test("does not open a pending review after its runtime draft is removed", async () => {
    let finishReveal!: () => void;
    unregister();
    unregister = registerAgentSqlFixTarget({ capture: () => undefined, reveal: () => new Promise<void>(resolve => { finishReveal = resolve; }), inspect: () => ({ status: "ready", currentSql }), apply: () => false });
    show(); open();
    await act(async () => {
      useAgentStore.setState({ sqlFixDraftsById: {} });
      finishReveal();
    });
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(useAgentStore.getState().minimized).toBe(false);
  });

  test("does not open a pending review for a replacement draft with the same ID", async () => {
    let finishReveal!: () => void;
    unregister();
    unregister = registerAgentSqlFixTarget({ capture: () => undefined, reveal: () => new Promise<void>(resolve => { finishReveal = resolve; }), inspect: () => ({ status: "ready", currentSql }), apply: () => false });
    show(); open();
    await act(async () => {
      useAgentStore.setState({ sqlFixDraftsById: { "fix-1": { id: "fix-1", chatId, source: { ...source }, sql: "SELECT 2;" } } });
      finishReveal();
    });
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(screen.getByRole("button", { name: "agent.sql-fix.review" })).toBeEnabled();
    expect(applyCount).toBe(0);
    expect(useAgentStore.getState().minimized).toBe(false);
  });

  test.each(["stale", "readonly", "permission-denied", "unavailable"] as const)("opens only a preview when a loading editor becomes %s during reveal", async (status) => {
    let finishReveal!: () => void;
    targetStatus = "loading";
    unregister();
    unregister = registerAgentSqlFixTarget({ capture: () => undefined, reveal: () => new Promise<void>(resolve => { finishReveal = resolve; }), inspect: () => ({ status: targetStatus, currentSql }), apply: () => false });
    show(); open();
    await act(async () => {
      targetStatus = status;
      finishReveal();
    });
    expectPreview();
    expect(dialog().getByRole("alert")).toHaveTextContent(`agent.sql-fix.${status}`);
    act(() => {
      targetStatus = "ready";
      notifyAgentSqlFixTargetChanged();
    });
    expectPreview();
    expect(dialog().getByRole("button", { name: "agent.sql-fix.review" })).toBeEnabled();
    expect(applyCount).toBe(0);
    expect(useAgentStore.getState().minimized).toBe(false);
  });

  test.each(["ready", "stale"] as const)("prevents duplicate reveal requests for a %s target", async (status) => {
    let finishReveal!: (revealed: boolean) => void;
    targetStatus = status;
    unregister();
    unregister = registerAgentSqlFixTarget({ capture: () => undefined, reveal: () => {
      revealCount++;
      return new Promise<boolean>(resolve => { finishReveal = resolve; });
    }, inspect: () => ({ status: targetStatus, currentSql }), apply: () => false });
    show();
    const command = screen.getByRole("button", { name: status === "ready" ? "agent.sql-fix.review" : "agent.sql-fix.review-current" });
    fireEvent.click(command);
    expect(command).toBeDisabled();
    expect(command).toHaveAttribute("aria-busy", "true");
    fireEvent.click(command);
    expect(revealCount).toBe(1);
    await act(async () => finishReveal(true));
    expect(applyCount).toBe(0);
    expect(useAgentStore.getState().minimized).toBe(status === "stale");
    if (status === "ready") expect(screen.getByRole("dialog", { name: "agent.sql-fix.review" })).toBeDefined();
    else expect(screen.queryByRole("dialog")).toBeNull();
  });

  test("does not open a pending review after the chat becomes busy", async () => {
    let finishReveal!: () => void;
    unregister();
    unregister = registerAgentSqlFixTarget({ capture: () => undefined, reveal: () => new Promise<void>(resolve => { finishReveal = resolve; }), inspect: () => ({ status: "ready", currentSql }), apply: () => false });
    show(); open();
    await act(async () => {
      useAgentStore.setState({ remoteBusyChatIds: { [chatId]: true } });
      finishReveal();
    });
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(useAgentStore.getState().minimized).toBe(false);
  });

  test("reports a failed ready-review reveal without claiming Apply failed", async () => {
    let fail = true;
    unregister();
    unregister = registerAgentSqlFixTarget({ capture: () => undefined, reveal: () => fail ? Promise.reject(new Error("navigation failed")) : true, inspect: () => ({ status: "ready", currentSql }), apply: () => false });
    show();
    await act(async () => open());
    expect(screen.getByRole("alert")).toHaveTextContent("agent.sql-fix.open-failed");
    expect(screen.getByRole("alert")).toHaveClass("border-error/40", "bg-error/10");
    expect(screen.queryByText("agent.sql-fix.apply-failed")).toBeNull();
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(useAgentStore.getState().minimized).toBe(false);
    fail = false;
    await act(async () => open());
    expect(screen.getByRole("dialog", { name: "agent.sql-fix.review" })).toBeDefined();
    expect(dialog().getByRole("button", { name: "agent.sql-fix.apply" })).toBeEnabled();
    expect(applyCount).toBe(0);
  });

  test("does not cover an unsaved-leave confirmation after canceled navigation", async () => {
    unregister();
    unregister = registerAgentSqlFixTarget({ capture: () => undefined, reveal: async () => false, inspect: () => ({ status: "ready", currentSql }), apply: () => false });
    show();
    await act(async () => open());
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(applyCount).toBe(0);
  });

  test("hands off to the current SQL without applying the stale proposal", async () => {
    targetStatus = "stale";
    show(); open();
    await act(async () => fireEvent.click(dialog().getByRole("button", { name: "agent.sql-fix.review-current" })));
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(useAgentStore.getState().minimized).toBe(true);
    expect(revealCount).toBe(1);
    expect(mocks.push).not.toHaveBeenCalled();
    expect(currentSql).toBe(original);
    expect(applyCount).toBe(0);
  });

  test("keeps the Agent available when revealing current SQL fails", async () => {
    let fail = true;
    targetStatus = "stale";
    unregister();
    unregister = registerAgentSqlFixTarget({ capture: () => undefined, reveal: () => fail ? Promise.reject(new Error("navigation failed")) : true, inspect: () => ({ status: "stale", currentSql }), apply: () => false });
    show();
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "agent.sql-fix.review-current" })));
    expect(screen.getByRole("alert").textContent).toContain("agent.sql-fix.open-failed");
    expect(screen.queryByText("agent.sql-fix.apply-failed")).toBeNull();
    expect(useAgentStore.getState().minimized).toBe(false);
    expect(applyCount).toBe(0);
    fail = false;
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "agent.sql-fix.review-current" })));
    expect(useAgentStore.getState().minimized).toBe(true);
  });

  test("does not minimize when the old page cannot reveal current SQL", async () => {
    targetStatus = "stale";
    unregister();
    unregister = registerAgentSqlFixTarget({
      capture: () => undefined,
      reveal: () => undefined,
      inspect: () => ({ status: "stale", currentSql }),
      apply: () => false,
    });
    show();
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "agent.sql-fix.review-current" })));
    expect(useAgentStore.getState().minimized).toBe(false);
    expect(applyCount).toBe(0);
  });

  test("rechecks a recovery command that becomes readonly before its click", () => {
    targetStatus = "stale";
    show();
    targetStatus = "readonly";
    fireEvent.click(screen.getByRole("button", { name: "agent.sql-fix.review-current" }));
    expectPreview();
    expect(dialog().getByRole("alert")).toHaveTextContent("agent.sql-fix.readonly");
    expect(revealCount).toBe(0);
    expect(mocks.push).not.toHaveBeenCalled();
    expect(useAgentStore.getState().minimized).toBe(false);
  });

  test.each(["context-mismatch", "sql-mismatch"] as const)("rechecks a recovery command whose stale reason becomes %s before its click", async (reason) => {
    targetStatus = "stale";
    staleReason = reason === "context-mismatch" ? "sql-mismatch" : "context-mismatch";
    show();
    const command = screen.getByRole("button", { name: reason === "context-mismatch" ? "agent.sql-fix.review-current" : "agent.sql-fix.open-original" });
    staleReason = reason;
    await act(async () => fireEvent.click(command));
    if (reason === "context-mismatch") {
      expect(mocks.push).toHaveBeenCalledWith({
        name: PROJECT_V1_ROUTE_PLAN_DETAIL_SPEC_DETAIL,
        params: { projectId: "p", planId: "42", specId: "spec-1" },
      });
      expect(revealCount).toBe(0);
    } else {
      expect(mocks.push).not.toHaveBeenCalled();
      expect(revealCount).toBe(1);
    }
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(useAgentStore.getState().minimized).toBe(true);
    expect(currentSql).toBe(original);
    expect(applyCount).toBe(0);
  });

  test("does not reopen a preview after current-SQL recovery is canceled", async () => {
    targetStatus = "stale";
    unregister();
    unregister = registerAgentSqlFixTarget({ capture: () => undefined, reveal: async () => false, inspect: () => ({ status: "stale", currentSql }), apply: () => false });
    show(); open();
    await act(async () => fireEvent.click(dialog().getByRole("button", { name: "agent.sql-fix.review-current" })));
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(useAgentStore.getState().minimized).toBe(false);
    expect(currentSql).toBe(original);
    expect(applyCount).toBe(0);
  });

  test.each(["context-mismatch", "unavailable"] as const)("opens the original saved spec for a %s target", async (reason) => {
    targetStatus = reason === "unavailable" ? "unavailable" : "stale";
    staleReason = reason === "context-mismatch" ? reason : undefined;
    show();
    expect(screen.getByRole("button", { name: "agent.sql-fix.open-original" })).toHaveAttribute("data-agent-primary-action");
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "agent.sql-fix.open-original" })));
    expect(mocks.push).toHaveBeenCalledWith({
      name: PROJECT_V1_ROUTE_PLAN_DETAIL_SPEC_DETAIL,
      params: { projectId: "p", planId: "42", specId: "spec-1" },
    });
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(useAgentStore.getState().minimized).toBe(true);
    expect(revealCount).toBe(0);
    expect(currentSql).toBe(original);
    expect(applyCount).toBe(0);
  });

  test("opens the original plan without a missing spec", async () => {
    targetStatus = "stale";
    staleReason = "spec-mismatch";
    show(); open();
    await act(async () => fireEvent.click(dialog().getByRole("button", { name: "agent.sql-fix.open-original" })));
    expect(mocks.push).toHaveBeenCalledWith({
      name: PROJECT_V1_ROUTE_PLAN_DETAIL,
      params: { projectId: "p", planId: "42" },
    });
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(useAgentStore.getState().minimized).toBe(true);
    expect(revealCount).toBe(0);
    expect(applyCount).toBe(0);
  });

  test("does not reopen a preview over a canceled original-change navigation", async () => {
    targetStatus = "stale";
    staleReason = "context-mismatch";
    mocks.push.mockResolvedValue(undefined);
    show(); open();
    await act(async () => fireEvent.click(dialog().getByRole("button", { name: "agent.sql-fix.open-original" })));
    expect(mocks.push).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(useAgentStore.getState().minimized).toBe(false);
    expect(screen.queryByText("agent.sql-fix.apply-failed")).toBeNull();
    expect(applyCount).toBe(0);
  });

  test("does not minimize after canceling missing-spec recovery within the same plan", async () => {
    targetStatus = "stale";
    staleReason = "spec-mismatch";
    mocks.route = {
      name: PROJECT_V1_ROUTE_PLAN_DETAIL_SPEC_DETAIL,
      fullPath: "/projects/p/plans/42/specs/other-spec",
      params: { projectId: "p", planId: "42", specId: "other-spec" },
    };
    mocks.push.mockResolvedValue(undefined);
    show();
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "agent.sql-fix.open-original" })));
    expect(useAgentStore.getState().minimized).toBe(false);
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(applyCount).toBe(0);
  });

  test("returns focus to the primary recovery command when the review trigger is replaced", async () => {
    show();
    const review = screen.getByRole("button", { name: "agent.sql-fix.review" });
    review.focus();
    await act(async () => fireEvent.click(review));
    act(() => {
      targetStatus = "stale";
      notifyAgentSqlFixTargetChanged();
    });
    expect(review.isConnected).toBe(false);
    await act(async () => fireEvent.click(dialog().getAllByRole("button", { name: "common.close" }).at(-1)!));
    await waitFor(() => expect(screen.getByRole("button", { name: "agent.sql-fix.review-current" })).toHaveFocus());
  });

  test.each(["stale", "ready"] as const)("returns focus to the entry command after closing a %s preview", async (nextStatus) => {
    targetStatus = "stale";
    show();
    const view = screen.getByRole("button", { name: "agent.sql-fix.view-suggestion" });
    view.focus();
    await act(async () => fireEvent.click(view));
    expect(view.isConnected).toBe(true);
    if (nextStatus === "ready") {
      act(() => {
        targetStatus = "ready";
        notifyAgentSqlFixTargetChanged();
      });
    }
    await act(async () => fireEvent.click(dialog().getAllByRole("button", { name: "common.close" }).at(-1)!));
    await waitFor(() => {
      expect(screen.getByRole("button", { name: nextStatus === "ready" ? "agent.sql-fix.review" : "agent.sql-fix.view-suggestion" })).toHaveFocus();
    });
  });

  test.each(["projectId", "planId", "specId"] as const)("does not accept an original-change destination with the wrong %s", async (param) => {
    targetStatus = "stale";
    staleReason = "context-mismatch";
    mocks.push.mockImplementation(async () => {
      mocks.route = {
        name: PROJECT_V1_ROUTE_PLAN_DETAIL_SPEC_DETAIL,
        fullPath: "/different-destination",
        params: { projectId: "p", planId: "42", specId: "spec-1", [param]: "different" },
      };
    });
    show();
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "agent.sql-fix.open-original" })));
    expect(useAgentStore.getState().minimized).toBe(false);
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(screen.getByRole("button", { name: "agent.sql-fix.open-original" })).toBeEnabled();
    expect(applyCount).toBe(0);
  });

  test("reports failed original-change navigation separately from Apply and permits retry", async () => {
    targetStatus = "stale";
    staleReason = "context-mismatch";
    const navigate = mocks.push.getMockImplementation()!;
    mocks.push.mockRejectedValueOnce(new Error("navigation failed"));
    show();
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "agent.sql-fix.open-original" })));
    expect(screen.getByRole("alert")).toHaveTextContent("agent.sql-fix.open-failed");
    expect(screen.queryByText("agent.sql-fix.apply-failed")).toBeNull();
    expect(useAgentStore.getState().minimized).toBe(false);
    expect(screen.getByRole("button", { name: "agent.sql-fix.open-original" })).toBeEnabled();
    mocks.push.mockImplementation(navigate);
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "agent.sql-fix.open-original" })));
    expect(mocks.push).toHaveBeenCalledTimes(2);
    expect(useAgentStore.getState().minimized).toBe(true);
    expect(applyCount).toBe(0);
  });

  test.each(["chat", "identity", "draft"] as const)("does not complete pending original-change navigation after the %s changes", async (change) => {
    let finishNavigation!: () => void;
    targetStatus = "stale";
    staleReason = "context-mismatch";
    mocks.push.mockImplementation(() => new Promise<void>(resolve => {
      finishNavigation = () => {
        mocks.route = {
          name: PROJECT_V1_ROUTE_PLAN_DETAIL_SPEC_DETAIL,
          fullPath: "/projects/p/plans/42/specs/spec-1",
          params: { projectId: "p", planId: "42", specId: "spec-1" },
        };
        resolve();
      };
    }));
    show();
    fireEvent.click(screen.getByRole("button", { name: "agent.sql-fix.open-original" }));
    expect(screen.queryByRole("dialog")).toBeNull();
    await act(async () => {
      if (change === "chat") useAgentStore.getState().createChat({ context: "projects/other" });
      if (change === "identity") mocks.userName = "users/other@example.com";
      if (change === "draft") useAgentStore.setState({ sqlFixDraftsById: { "fix-1": { id: "fix-1", chatId, source: { ...source }, sql: proposed } } });
      finishNavigation();
    });
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(useAgentStore.getState().minimized).toBe(false);
    expect(applyCount).toBe(0);
  });

  test.each(["chat", "identity", "draft"] as const)("does not complete pending current-SQL recovery after the %s changes", async (change) => {
    let finishReveal!: (revealed: boolean) => void;
    targetStatus = "stale";
    unregister();
    unregister = registerAgentSqlFixTarget({ capture: () => undefined, reveal: () => new Promise<boolean>(resolve => { finishReveal = resolve; }), inspect: () => ({ status: "stale", currentSql }), apply: () => false });
    show();
    fireEvent.click(screen.getByRole("button", { name: "agent.sql-fix.review-current" }));
    await act(async () => {
      if (change === "chat") useAgentStore.getState().createChat({ context: "projects/other" });
      if (change === "identity") mocks.userName = "users/other@example.com";
      if (change === "draft") useAgentStore.setState({ sqlFixDraftsById: { "fix-1": { id: "fix-1", chatId, source: { ...source }, sql: proposed } } });
      finishReveal(true);
    });
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(useAgentStore.getState().minimized).toBe(false);
    expect(applyCount).toBe(0);
  });
});
