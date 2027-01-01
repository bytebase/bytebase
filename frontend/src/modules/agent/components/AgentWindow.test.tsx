import { create } from "@bufbuild/protobuf";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import type { ReactElement } from "react";
import { act, cloneElement, useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { aiServiceClientConnect } from "@/api";
import { getLayerRoot } from "@/components/ui/layer";
import enUS from "@/locales/en-US.json";
import { PRESET_BY_ID } from "@/modules/sql-editor/components/theme/presets";
import type { SQLEditorTheme } from "@/modules/sql-editor/components/theme/types";
import { type AccessGrant, AccessGrantSchema } from "@/types/proto-es/v1/access_grant_service_pb";
import { Engine, State } from "@/types/proto-es/v1/common_pb";
import { type AIChatResponse, AIChatResponseSchema } from "@/types/proto-es/v1/ai_service_pb";
import { type DatabaseMetadata, DatabaseMetadataSchema } from "@/types/proto-es/v1/database_service_pb";
import { storageKeyAiConversations } from "@/utils/storage-keys";
import { createAgentStore, getAgentStateKey, useAgentStore } from "../store/agent";
import { DEFAULT_AGENT_PREFERENCES, getAgentPreferencesKey } from "../store/preferences";
import type { AgentPageResource } from "../logic/chatContext";
import { openAgentPageHelp } from "../logic/contextualHelp";
import type { AccessGrantDraft } from "../logic/deniedQueryAccess";
import type { AgentDraft } from "../logic/types";
import { type AgentSqlEditorHost, registerAgentSqlEditorHost } from "../logic/sqlEditorHost";
import type { AgentSqlContextCapture, AgentSqlEditorSnapshot } from "../logic/sqlEditorContext";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  freeSpaceAndRetryActionRef: undefined as { current: (() => Promise<boolean>) | null } | undefined,
  inputUnmounted: vi.fn(),
  notify: vi.fn(),
  accessGrantDrawerOnClose: undefined as (() => void) | undefined,
  accessGrantDrawerOnCreated: undefined as ((grant: AccessGrant) => void) | undefined,
  routeName: "project.plan.detail",
  activeSQLTheme: undefined as SQLEditorTheme | undefined,
  useTranslation: vi.fn(() => ({
    t: (key: string) => key,
    i18n: { language: "en-US" },
  })),
  getOrFetchSettingByName: vi.fn(),
  aiEnabled: undefined as boolean | undefined,
  batchFetchProjects: vi.fn(),
  projectErrorsByName: {} as Record<string, Error | undefined>,
  currentContext: "projects/orders" as string | undefined,
  pageResource: undefined as AgentPageResource | undefined,
  getOrFetchDatabaseByName: vi.fn(),
  getOrFetchDatabaseMetadata: vi.fn(),
  metadataByName: {} as Record<string, DatabaseMetadata>,
  getIssue: vi.fn(),
  getPlan: vi.fn(),
  loadProjectIamPolicy: vi.fn(),
  searchAgentProjects: vi.fn(),
  searchAgentDatabases: vi.fn(),
  searchAgentIssues: vi.fn(),
  searchAgentPlans: vi.fn(),
  canListReferences: true,
  planPolicyKnown: true,
  planPermissions: {
    workspaceList: true,
    workspaceGet: true,
    projectList: true,
    projectGet: true,
  },
  projectsByName: {
    "projects/orders": { title: "Order service" },
    "projects/analytics": { title: "Analytics" },
  } as Record<string, { title: string }>,
  workspace: { name: "workspaces/acme", title: "Acme workspace" },
  currentUser: {
    name: "users/first@example.com",
    email: "first@example.com",
    workspace: "workspaces/acme",
  } as
    | { name: string; email: string; workspace: string }
    | undefined,
}));

function createMockStorage(): Storage {
  let store: Record<string, string> = {};
  return {
    get length() {
      return Object.keys(store).length;
    },
    key(index: number) {
      return Object.keys(store)[index] ?? null;
    },
    getItem(key: string) {
      return store[key] ?? null;
    },
    setItem(key: string, value: string) {
      store[key] = String(value);
    },
    removeItem(key: string) {
      delete store[key];
    },
    clear() {
      store = {};
    },
  };
}

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: mocks.useTranslation,
}));

vi.mock("@/stores/app", () => {
  const state = {
    notify: mocks.notify,
    getOrFetchSettingByName: mocks.getOrFetchSettingByName,
    get serverInfo() {
      return { aiEnabled: mocks.aiEnabled };
    },
    batchFetchProjects: mocks.batchFetchProjects,
    get projectsByName() {
      return mocks.projectsByName;
    },
    get projectErrorsByName() {
      return mocks.projectErrorsByName;
    },
    get projectPoliciesByName() {
      return mocks.planPolicyKnown ? { "projects/orders": {} } : {};
    },
    get currentUser() {
      return mocks.currentUser;
    },
    roles: [{}],
    workspacePolicy: {},
    getOrFetchDatabaseByName: mocks.getOrFetchDatabaseByName,
    getOrFetchDatabaseMetadata: mocks.getOrFetchDatabaseMetadata,
    getCachedDatabaseMetadata: (database: string) => mocks.metadataByName[database],
    loadProjectIamPolicy: mocks.loadProjectIamPolicy,
    hasWorkspacePermission: (permission: string) =>
      permission === "bb.plans.list"
        ? mocks.planPermissions.workspaceList
        : permission === "bb.plans.get"
          ? mocks.planPermissions.workspaceGet
          : mocks.canListReferences,
    hasProjectPermission: (_project: unknown, permission: string) =>
      permission === "bb.plans.list"
        ? mocks.planPermissions.projectList
        : permission === "bb.plans.get"
          ? mocks.planPermissions.projectGet
          : mocks.canListReferences,
    get workspace() {
      return mocks.workspace;
    },
  };
  const useAppStore = <T,>(selector: (value: typeof state) => T) =>
    selector(state);
  useAppStore.getState = () => state;
  useAppStore.subscribe = vi.fn(() => () => {});
  return { useAppStore };
});

vi.mock("../logic/chatContext", () => ({
  getCurrentChatContext: () => mocks.currentContext,
  getCurrentAgentPageResource: () => mocks.pageResource,
}));

vi.mock("@/hooks/useReactiveRoute", () => ({
  useReactiveRoute: () => ({ name: mocks.routeName }),
}));

vi.mock("@/modules/sql-editor/components/theme/useActiveSQLEditorTheme", () => ({
  useActiveSQLEditorTheme: () => mocks.activeSQLTheme,
}));

vi.mock("@/hooks/useAppState", () => ({
  useProjectList: () => ({
    projects: Object.entries(mocks.projectsByName).map(([name, project]) => ({ name, title: project.title })),
    isLoading: false,
    isFetchingMore: false,
    hasMore: false,
    loadMore: vi.fn(),
  }),
}));

vi.mock("../logic/resourceSearch", () => ({
  searchAgentProjects: mocks.searchAgentProjects,
  searchAgentDatabases: mocks.searchAgentDatabases,
  searchAgentIssues: mocks.searchAgentIssues,
  searchAgentPlans: mocks.searchAgentPlans,
}));

vi.mock("@/api", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/api")>();
  return {
    ...actual,
    issueServiceClientConnect: {
      ...actual.issueServiceClientConnect,
      getIssue: mocks.getIssue,
    },
    planServiceClientConnect: {
      ...actual.planServiceClientConnect,
      getPlan: mocks.getPlan,
    },
  };
});

vi.mock("@/modules/access-control/AccessGrantRequestDrawer", () => ({
  AccessGrantRequestDrawer: ({onClose, onCreated, ...props}: {onClose: () => void; onCreated?: (grant: AccessGrant) => void; query?: string}) => {
    mocks.accessGrantDrawerOnClose = onClose;
    mocks.accessGrantDrawerOnCreated = onCreated;
    const [draft, setDraft] = useState(props);
    return <><button type="button" data-testid="access-grant-drawer" data-draft={JSON.stringify(draft)} onClick={onClose} /><input aria-label="Draft query" value={draft.query ?? ""} onChange={(event) => setDraft({...draft, query: event.target.value})} /></>;
  },
}));

vi.mock("./AgentChat", () => ({
  AgentChat: ({
    contextLabel,
    onSelectSuggestion,
    onContinueAction,
    onOpenAccessGrantDraft,
    onFreeSpaceAndRetry,
  }: {
    contextLabel?: string;
    onFreeSpaceAndRetry?: () => Promise<boolean>;
    onOpenAccessGrantDraft?: (draft: AccessGrantDraft, source: {chatId: string; messageId: string}) => boolean;
    onSelectSuggestion?: (starterId: "project-open-blockers") => void;
    onContinueAction?: (
      chatId: string,
      prompt: string,
      references: { kind: "project"; name: string; project: string; label: string }[],
      followUpSourceId?: string
    ) => void;
  }) => {
    const [storageRecoveryResult, setStorageRecoveryResult] = useState<boolean>();
    const openDraft = (draft: AccessGrantDraft) => {
      const state = useAgentStore.getState();
      const chatId = state.currentChatId ?? state.createChat({context: draft.project}).id;
      const message = state.addMessage({chatId, role: "assistant", content: "Review the access request.", metadata: {accessRequestDraft: draft}});
      onOpenAccessGrantDraft?.(draft, {chatId, messageId: message!.id});
    };
    return (
    <div data-testid="agent-chat" data-context-label={contextLabel} data-storage-recovery-result={storageRecoveryResult}>
      <button type="button" data-testid="agent-free-storage" disabled={!onFreeSpaceAndRetry} onClick={async () => setStorageRecoveryResult(await onFreeSpaceAndRetry?.() ?? false)} />
      <button type="button" data-testid="open-access-draft" onClick={() => {
        openDraft({ project: "projects/orders", sourceDatabase: "instances/prod/databases/orders", targets: ["instances/prod/databases/orders"], statement: "SELECT 1", schema: "", container: "", unmask: true, reason: "Investigate missing order" });
      }} />
      <button type="button" data-testid="open-another-access-draft" onClick={() => {
        openDraft({ project: "projects/analytics", sourceDatabase: "instances/staging/databases/analytics", targets: ["instances/staging/databases/analytics"], statement: "SELECT 2", schema: "public", container: "warehouse", unmask: false, reason: "Investigate analytics" });
      }} />
      <button
        type="button"
        data-testid="agent-empty-suggestion"
        onClick={() => onSelectSuggestion?.("project-open-blockers")}
      />
      <button
        type="button"
        data-testid="agent-continue-action"
        onClick={() =>
          onContinueAction?.(
            useAgentStore.getState().currentChatId ?? "",
            "What should I review next?",
            []
          )
        }
      />
      <button
        type="button"
        data-testid="agent-continue-with-source"
        onClick={() => {
          const store = useAgentStore.getState();
          const chatId = store.currentChatId ?? "";
          const source = store.getMessages(chatId).find((message) => message.role === "assistant");
          onContinueAction?.(chatId, "How can I request access to unmasked data?", [], source?.id);
        }}
      />
      <button
        type="button"
        data-testid="agent-continue-with-empty-source"
        onClick={() => onContinueAction?.(
          useAgentStore.getState().currentChatId ?? "",
          "How can I request access to unmasked data?",
          [],
          ""
        )}
      />
      <button
        type="button"
        data-testid="agent-continue-with-project"
        onClick={() =>
          onContinueAction?.(
            useAgentStore.getState().currentChatId ?? "",
            "What should I review next?",
            [
              {
                kind: "project",
                name: "projects/orders",
                project: "projects/orders",
                label: "Orders",
              },
            ]
          )
        }
      />
    </div>
    );
  },
}));

vi.mock("./AgentInput", () => ({
  AgentInput: ({ freeSpaceAndRetryActionRef }: { freeSpaceAndRetryActionRef?: { current: (() => Promise<boolean>) | null } }) => {
    mocks.freeSpaceAndRetryActionRef = freeSpaceAndRetryActionRef;
    const [answer, setAnswer] = useState("");
    useEffect(() => () => mocks.inputUnmounted(), []);
    return <div data-testid="agent-input"><input aria-label="Mock pending answer" value={answer} onChange={(event) => setAnswer(event.target.value)} /></div>;
  },
}));

let AgentWindow: typeof import("./AgentWindow").AgentWindow;

const sqlSnapshot = (database = "instances/primary/databases/shared"): AgentSqlEditorSnapshot => ({
  version: 1,
  project: "projects/orders",
  tab: { id: "sql-tab", mode: "SAVED_QUERY" },
  connection: { database, project: "projects/orders", engine: Engine.POSTGRES, querySchema: "public" },
  batchActive: false,
});

const sqlHost = () => {
  const slot = document.createElement("div");
  document.body.appendChild(slot);
  let unregister: (() => void) | undefined;
  return {
    update(capture: AgentSqlContextCapture, options: Pick<AgentSqlEditorHost, "captureSelection"> = {}) {
      unregister = registerAgentSqlEditorHost({
        id: "sql-host", slot, mainColumn: slot, resizer: slot, paneRatio: 0.3,
        captureContext: () => capture,
        ...options,
      });
    },
    cleanup() { unregister?.(); slot.remove(); },
  };
};

const renderIntoContainer = (element: ReactElement) => {
  const container = document.createElement("div");
  document.body.appendChild(container);
  const root = createRoot(container);

  return {
    container,
    render: () => {
      act(() => {
        root.render(cloneElement(element));
      });
    },
    unmount: () =>
      act(() => {
        root.unmount();
        container.remove();
      }),
  };
};

function expectRegularAgentCommand(button: Element | null | undefined, compact = false) {
  if (compact) {
    expect(button).toHaveClass("h-auto", "min-h-7", "min-w-0", "max-w-full", "px-2", "py-1", "text-xs", "leading-4", "gap-1.5", "whitespace-normal", "wrap-anywhere");
    expect(button).not.toHaveClass("h-7", "min-h-8", "text-compact", "whitespace-nowrap");
  } else {
    expect(button).toHaveClass("h-auto", "min-h-8", "min-w-0", "max-w-full", "px-3", "py-1.5", "text-compact", "leading-5", "gap-1.5", "whitespace-normal", "wrap-anywhere");
    expect(button).not.toHaveClass("h-7", "text-xs", "whitespace-nowrap");
  }
  for (const icon of button?.querySelectorAll("svg") ?? []) {
    if (compact) {
      expect(icon).toHaveAttribute("width", "14");
      expect(icon).toHaveAttribute("height", "14");
      expect(icon).toHaveClass("shrink-0");
    } else {
      expect(icon).toHaveClass("size-4", "shrink-0");
    }
  }
}

function expectAgentUtilityButton(button: Element | null | undefined) {
  expect(button).toHaveClass("h-7");
  expect(button).not.toHaveClass("h-6", "px-1.5");
  expect(button?.querySelector("svg")).toHaveAttribute("width", "16");
  expect(button?.querySelector("svg")).toHaveAttribute("height", "16");
}

function expectRegularAgentConfirmation(surface: HTMLElement) {
  const actions = surface.querySelector("[data-agent-action-group]")!;
  const buttons = within(actions as HTMLElement).getAllByRole("button");
  for (const button of buttons) expectRegularAgentCommand(button);
  expect(actions).toHaveClass("flex-wrap", "gap-2");
  expect(buttons.filter(button => button.classList.contains("bg-primary") || button.classList.contains("bg-error"))).toHaveLength(1);
  expect(buttons[0]).toHaveClass("border", "border-control-border", "bg-background", "text-control");
}

const getCurrentQueuedUserMessage = () => {
  const store = useAgentStore.getState();
  return store.currentChatId
    ? store.queuedUserMessagesByChatId[store.currentChatId]
    : undefined;
};

const openChatList = async (width: number, archived = false) => {
  if (width < 480 || (!archived && width < 750)) {
    await act(async () => {
      screen.getByRole("button", { name: "agent.chat-list-label" }).click();
      await Promise.resolve();
    });
  }
  if (archived) {
    await act(async () => {
      screen.getByRole("button", { name: "agent.archived-only-chats" }).click();
      await Promise.resolve();
    });
  }
};

const openChatMenu = async (chatId: string) => {
  const trigger = document.body.querySelector(
    `[data-agent-chat-row="${chatId}"] [data-agent-chat-menu]`
  ) as HTMLButtonElement;
  expect(trigger).toBeInstanceOf(HTMLButtonElement);
  await act(async () => {
    trigger.click();
    await Promise.resolve();
  });
  return trigger;
};

const beginChatRename = async (chatId: string) => {
  await openChatMenu(chatId);
  const rename = getLayerRoot("agent").querySelector(
    "[data-agent-rename-chat]"
  ) as HTMLElement;
  expect(rename).toHaveAttribute("role", "menuitem");
  await act(async () => {
    rename.click();
    await Promise.resolve();
  });
  const input = document.body.querySelector(
    `[data-agent-chat-row="${chatId}"] [data-agent-chat-title-input]`
  ) as HTMLInputElement;
  expect(input).toBeInstanceOf(HTMLInputElement);
  return input;
};

const selectChatMenuAction = async (chatId: string, selector: string) => {
  await openChatMenu(chatId);
  const action = getLayerRoot("agent").querySelector(selector) as HTMLElement;
  expect(action).toHaveAttribute("role", "menuitem");
  await act(async () => {
    action.click();
    await Promise.resolve();
  });
};

const deleteChatConfirmation = () => getLayerRoot("agent").querySelector("[data-agent-delete-chat-confirmation]")?.closest<HTMLElement>('[role="dialog"]') ?? null;

beforeEach(async () => {
  mocks.freeSpaceAndRetryActionRef = undefined;
  mocks.inputUnmounted.mockClear();
  mocks.notify.mockReset();
  vi.stubGlobal("localStorage", createMockStorage());
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      disconnect() {}
    }
  );
  vi.stubGlobal("PointerEvent", MouseEvent);
  vi.stubGlobal("innerWidth", 1600);
  vi.stubGlobal("innerHeight", 1000);
  Object.defineProperty(window, "matchMedia", {
    configurable: true,
    writable: true,
    value: vi.fn().mockImplementation(() => ({
      matches: true,
      media: "",
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
      dispatchEvent: vi.fn(),
    })),
  });

  const initialState = createAgentStore().getState();
  useAgentStore.setState({
    visible: initialState.visible,
    size: initialState.size,
    sidebarWidth: initialState.sidebarWidth,
    minimized: initialState.minimized,
    workspaceName: initialState.workspaceName,
    userEmail: initialState.userEmail,
    chats: initialState.chats,
    messagesByChatId: initialState.messagesByChatId,
    pendingAskByChatId: initialState.pendingAskByChatId,
    currentChatId: initialState.currentChatId,
    landingDraft: initialState.landingDraft,
    landingContext: initialState.landingContext,
    chatProtectionReady: true,
    abortControllersByChatId: {},
    queuedUserMessagesByChatId: {},
    queuedUserMessageInFlightByChatId: {},
  });
  useAgentStore
    .getState()
    .setWorkspaceName(mocks.workspace.name, "first@example.com");
  useAgentStore.setState({
    visible: true,
    minimized: false,
    size: { width: 1200, height: 450 },
    sidebarWidth: 200,
    preferences: {...useAgentStore.getState().preferences, historyVisible: true},
  });

  mocks.useTranslation.mockReset();
  mocks.useTranslation.mockReturnValue({
    t: (key: string) => key,
    i18n: { language: "en-US" },
  });
  mocks.getOrFetchSettingByName.mockReset();
  mocks.getOrFetchSettingByName.mockResolvedValue(undefined);
  mocks.aiEnabled = true;
  mocks.batchFetchProjects.mockReset();
  mocks.batchFetchProjects.mockResolvedValue([]);
  mocks.projectsByName = {
    "projects/orders": { title: "Order service" },
    "projects/analytics": { title: "Analytics" },
  };
  mocks.projectErrorsByName = {};
  mocks.currentContext = "projects/orders";
  mocks.pageResource = undefined;
  mocks.routeName = "project.plan.detail";
  mocks.activeSQLTheme = PRESET_BY_ID.light;
  mocks.currentUser = {
    name: "users/first@example.com",
    email: "first@example.com",
    workspace: "workspaces/acme",
  };
  mocks.getOrFetchDatabaseByName.mockReset();
  mocks.getOrFetchDatabaseMetadata.mockReset();
  mocks.getOrFetchDatabaseMetadata.mockResolvedValue(undefined);
  mocks.metadataByName = {};
  mocks.getIssue.mockReset();
  mocks.getPlan.mockReset();
  mocks.loadProjectIamPolicy.mockReset();
  mocks.loadProjectIamPolicy.mockResolvedValue(undefined);
  for (const search of [mocks.searchAgentProjects, mocks.searchAgentDatabases, mocks.searchAgentIssues, mocks.searchAgentPlans]) {
    search.mockReset();
    search.mockResolvedValue({ items: [], nextPageToken: "" });
  }
  mocks.canListReferences = true;
  mocks.planPolicyKnown = true;
  mocks.planPermissions = {
    workspaceList: true,
    workspaceGet: true,
    projectList: true,
    projectGet: true,
  };

  ({ AgentWindow } = await import("./AgentWindow"));
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  document.body.innerHTML = "";
});

test.each([1200, 700, 390])("uses compact neutral header controls at width %s", (width) => {
  useAgentStore.setState({ size: { width, height: 600 } });
  const { render, unmount } = renderIntoContainer(<AgentWindow />);
  render();
  try {
    const header = document.querySelector<HTMLElement>("[data-agent-window-header]")!;
    const close = within(header).getByRole("button", { name: "agent.close" });
    for (const control of within(header).getAllByRole("button")) {
      expect(control).toHaveClass("h-7", control.getAttribute("aria-expanded")==="true" ? "text-accent" : "text-control");
      expect(control).not.toHaveClass("text-control-placeholder");
      expect(control.querySelector("svg")).toHaveAttribute("width", "16");
      expect(control.querySelector("svg")).toHaveAttribute("aria-hidden", "true");
    }
    expect(close.querySelector("svg")).toHaveClass("lucide-x");
    act(() => close.click());
    expect(useAgentStore.getState().visible).toBe(false);
  } finally {
    unmount();
  }
});

test("offers non-destructive recovery when saved conversations cannot initialize", async () => {
  const key = getAgentStateKey("workspaces/acme", "first@example.com")!.replace(
    "bb-agent-state-v3",
    "bb-agent-state-v2"
  );
  const saved = "{unreadable saved history";
  localStorage.clear();
  localStorage.setItem(key, saved);
  useAgentStore.setState({ workspaceName: null, userEmail: null, visible: true });
  const view = renderIntoContainer(<AgentWindow />);
  try {
    view.render();
    const recovery = screen.getByRole("dialog", {
      name: "agent.storage.load-unavailable",
    });
    expect(recovery).toHaveAccessibleDescription("agent.storage.load-unavailable-description");
    expect(recovery).toHaveClass("max-w-md");
    expect(recovery.className).not.toMatch(/\b2xl:max-w-/);
    const alert = within(recovery).getByRole("alert");
    expect(alert).toHaveTextContent("agent.storage.load-unavailable-description");
    const retry = within(alert).getByRole("button", { name: "agent.storage.retry-loading" });
    expect(retry.closest('[data-slot="alert-actions"]')).not.toBeNull();
    expect(retry.lastElementChild).toHaveClass("lucide-refresh-cw", "size-3.5");
    const close = within(recovery).getByRole("button", { name: "common.close" });
    expectRegularAgentCommand(close);
    expect(alert).not.toContainElement(close);
    expect(document.querySelector("[data-agent-window]")).toBeNull();
    expect(screen.queryByTestId("agent-chat")).not.toBeInTheDocument();
    expect(localStorage.getItem(key)).toBe(saved);
    const failedOwner = JSON.stringify(["workspaces/acme", "first@example.com"]);
    expect(useAgentStore.getState().initializationFailureIdentity).toBe(failedOwner);
    await act(async () => {
      within(recovery).getByRole("button", {
        name: "agent.storage.retry-loading",
      }).click();
    });
    expect(localStorage.getItem(key)).toBe(saved);
    expect(useAgentStore.getState().workspaceName).toBeNull();
    expect(useAgentStore.getState().userEmail).toBeNull();
    expect(useAgentStore.getState().initializationFailureIdentity).toBe(failedOwner);
    await act(async () => {
      within(recovery).getByRole("button", { name: "common.close" }).click();
    });
    expect(useAgentStore.getState().visible).toBe(false);
    expect(localStorage.getItem(key)).toBe(saved);
    expect(useAgentStore.getState().initializationFailureIdentity).toBe(failedOwner);
  } finally {
    view.unmount();
  }
});

test("Retry loads the current owner's available history without replaying a request", async () => {
  const key = getAgentStateKey("workspaces/acme", "first@example.com")!.replace(
    "bb-agent-state-v3",
    "bb-agent-state-v2"
  );
  localStorage.clear();
  localStorage.setItem(key, "{unreadable saved history");
  useAgentStore.setState({ workspaceName: null, userEmail: null, visible: true });
  const view = renderIntoContainer(<AgentWindow />);
  try {
    view.render();
    const recovery = screen.getByRole("dialog", {
      name: "agent.storage.load-unavailable",
    });
    localStorage.setItem(key, JSON.stringify({
      currentChatId: "recovered",
      chats: [{ id: "recovered", title: "Recovered conversation", context: "projects/orders" }],
      messagesByChatId: { recovered: [{ id: "old-message", role: "user", content: "An earlier question" }] },
    }));
    await act(async () => {
      within(recovery).getByRole("button", {
        name: "agent.storage.retry-loading",
      }).click();
    });
    expect(document.querySelector("[data-agent-window]")).not.toBeNull();
    expect(useAgentStore.getState().workspaceName).toBe("workspaces/acme");
    expect(useAgentStore.getState().userEmail).toBe("first@example.com");
    expect(useAgentStore.getState().initializationFailureIdentity).toBeUndefined();
    expect(useAgentStore.getState().chats.some((chat) => chat.id === "recovered")).toBe(true);
    expect(useAgentStore.getState().queuedUserMessagesByChatId).toEqual({});
    expect(screen.queryByRole("dialog", {
      name: "agent.storage.load-unavailable",
    })).not.toBeInTheDocument();
  } finally {
    view.unmount();
  }
});

test("switching owners clears a failed load without altering the previous owner's saved history", () => {
  const key = getAgentStateKey("workspaces/acme", "first@example.com")!.replace(
    "bb-agent-state-v3",
    "bb-agent-state-v2"
  );
  const saved = "{unreadable saved history";
  localStorage.clear();
  localStorage.setItem(key, saved);
  useAgentStore.setState({ workspaceName: null, userEmail: null, visible: true });
  const view = renderIntoContainer(<AgentWindow />);
  try {
    view.render();
    expect(useAgentStore.getState().initializationFailureIdentity).toBe(
      JSON.stringify(["workspaces/acme", "first@example.com"])
    );
    mocks.currentUser = {
      name: "users/second@example.com",
      email: "second@example.com",
      workspace: "workspaces/acme",
    };
    view.render();
    expect(useAgentStore.getState().initializationFailureIdentity).toBeUndefined();
    expect(useAgentStore.getState().userEmail).toBe("second@example.com");
    expect(localStorage.getItem(key)).toBe(saved);
  } finally {
    view.unmount();
  }
});

test("a deferred workspace switch does not expose or stop the other conversation", async () => {
  const previous = useAgentStore.getState().chats[0]!;
  useAgentStore.setState({
    workspaceName: "workspaces/other",
    chats: [{ ...previous, id: "previous-owner", title: "Private other-workspace conversation", status: "running" }],
    currentChatId: "previous-owner",
  });
  const view = renderIntoContainer(<AgentWindow />);
  try {
    view.render();
    const recovery = screen.getByRole("dialog", {
      name: "agent.storage.load-unavailable",
    });
    expect(screen.queryByText("Private other-workspace conversation")).not.toBeInTheDocument();
    expect(screen.queryByTestId("agent-chat")).not.toBeInTheDocument();
    await act(async () => {
      within(recovery).getByRole("button", {
        name: "agent.storage.retry-loading",
      }).click();
    });
    expect(useAgentStore.getState().workspaceName).toBe("workspaces/other");
    expect(useAgentStore.getState().chats[0]?.status).toBe("running");
  } finally {
    view.unmount();
  }
});

test.each([
  { width: 750, archived: false, listSelector: "[data-agent-chat-sidebar]" },
  { width: 700, archived: false, listSelector: "[data-agent-compact-drawer]" },
  { width: 479, archived: false, listSelector: "[data-agent-mobile-chat-list]" },
  { width: 750, archived: true, listSelector: "[data-agent-chat-sidebar]" },
  { width: 700, archived: true, listSelector: "[data-agent-compact-drawer]" },
  { width: 479, archived: true, listSelector: "[data-agent-mobile-chat-list]" },
])("opens retention information on demand at width $width with archived=$archived", async ({ width, archived, listSelector }) => {
  useAgentStore.setState({ size: { width, height: 600 } });
  const { render, unmount } = renderIntoContainer(<AgentWindow />);
  try {
    render();
    await openChatList(width, archived);
    const history = document.body.querySelector(listSelector) as HTMLElement;

    expect(screen.queryByText("agent.storage.retention-policy")).toBeNull();
    expect(enUS.agent.storage["retention-policy"]).toBe(
      "Query-result previews are cleared first. If more space is needed, older completed chats, archived or not, are removed. Open chats, unfinished runs, and drafts are kept."
    );
    expect(within(history).queryByRole("alert")).toBeNull();

    const trigger = screen.getByRole("button", { name: "agent.storage.retention-info" });
    expect(trigger).toBeVisible();
    expect(trigger).toHaveClass("h-7", "text-control");
    expect(trigger.querySelector("svg")).toHaveAttribute("width", "16");
    trigger.focus();
    await act(async () => {
      trigger.click();
      await Promise.resolve();
    });

    const popover = screen.getByRole("dialog", { name: "agent.storage.retention-info" });
    expect(within(popover).getByText("agent.storage.retention-policy")).toBeVisible();
    expect(getLayerRoot("agent")).toContainElement(popover);
    expect(getLayerRoot("overlay")).not.toContainElement(popover);
    expect(within(history).queryByText("agent.storage.retention-policy")).toBeNull();

    await act(async () => {
      fireEvent.keyDown(popover, { key: "Escape" });
      await Promise.resolve();
    });

    expect(screen.queryByRole("dialog", { name: "agent.storage.retention-info" })).toBeNull();
    expect(document.activeElement).toBe(trigger);
    expect(history).toBeVisible();
  } finally {
    unmount();
  }
});

test.each([1200, 700, 390])("waits for selected-chat protection before rendering its conversation at width %s", (width) => {
  const store = useAgentStore.getState();
  const nextChat = store.createChat({
    title: "Protected conversation",
    context: "projects/analytics",
    select: false,
  });
  store.addMessage({ chatId: nextChat.id, role: "user", content: "Saved discussion" });
  store.setDraft(nextChat.id, { text: "Keep this unsent draft" });
  useAgentStore.setState({ size: { width, height: 600 } });
  const { render, unmount } = renderIntoContainer(<AgentWindow />);
  try {
    render();
    act(() => {
      store.setCurrentChat(nextChat.id);
      store.releaseChatProtection();
    });

    expect(screen.queryByTestId("agent-chat")).toBeNull();
    expect(screen.queryByTestId("agent-input")).toBeNull();
    expect(screen.getByRole("status")).toHaveTextContent("common.loading");
    expect(store.getDraft(nextChat.id).text).toBe("Keep this unsent draft");

    act(() => store.refreshChatProtection());

    expect(screen.getByTestId("agent-chat")).toBeVisible();
    expect(screen.getByTestId("agent-input")).toBeVisible();
    expect(screen.queryByText("common.loading")).toBeNull();
    expect(store.getDraft(nextChat.id).text).toBe("Keep this unsent draft");
    expect(store.getMessages(nextChat.id).map((message) => message.content)).toEqual(["Saved discussion"]);
  } finally {
    unmount();
  }
});

test("keeps the conversation available when protection readiness is unspecified", () => {
  const { render, unmount } = renderIntoContainer(<AgentWindow />);
  try {
    render();
    act(() => useAgentStore.setState({ chatProtectionReady: undefined }));

    expect(screen.getByTestId("agent-chat")).toBeVisible();
    expect(screen.getByTestId("agent-input")).toBeVisible();
  } finally {
    unmount();
  }
});

test.each([1200, 390])("preserves the mounted conversation while its protection is temporarily released at width %s", async (width) => {
  const store = useAgentStore.getState();
  const chat = store.createChat({ title: "Current question", context: mocks.workspace.name });
  await act(async () => store.refreshChatProtection());
  useAgentStore.setState({ size: { width, height: 600 } });
  const { render, unmount } = renderIntoContainer(<AgentWindow />);
  try {
    render();
    const conversation = screen.getByTestId("agent-chat");
    const input = screen.getByTestId("agent-input");
    act(() => fireEvent.change(screen.getByRole("textbox", { name: "Mock pending answer" }), { target: { value: "Keep this custom answer" } }));

    act(() => store.releaseChatProtection());

    expect(screen.getByTestId("agent-chat")).toBe(conversation);
    expect(screen.getByTestId("agent-input")).toBe(input);
    expect(mocks.inputUnmounted).not.toHaveBeenCalled();
    expect(input).not.toBeVisible();
    expect(input.closest("[inert]")).not.toBeNull();
    expect(screen.getByRole("status")).toHaveTextContent("common.loading");

    act(() => store.refreshChatProtection());

    expect(screen.getByTestId("agent-input")).toBe(input);
    expect(screen.getByRole("textbox", { name: "Mock pending answer" })).toHaveValue("Keep this custom answer");
    expect(input).toBeVisible();
    expect(input.closest("[inert]")).toBeNull();
    expect(store.getChat(chat.id)).not.toBeNull();
  } finally {
    unmount();
  }
});

test("does not block an unselected conversation while chat protection is pending", () => {
  const { render, unmount } = renderIntoContainer(<AgentWindow />);
  try {
    render();
    act(() => useAgentStore.setState({ currentChatId: null, chatProtectionReady: false }));

    expect(screen.getByTestId("agent-chat")).toBeVisible();
    expect(screen.getByTestId("agent-input")).toBeVisible();
    expect(screen.queryByText("common.loading")).toBeNull();
  } finally {
    unmount();
  }
});

test("keeps landing and preferences available while chat protection is pending", () => {
  mocks.pageResource = { kind: "project", name: "projects/orders", project: "projects/orders" };
  const { render, unmount } = renderIntoContainer(<AgentWindow />);
  try {
    render();
    act(() => useAgentStore.setState({ chatProtectionReady: false }));

    expect(document.body.querySelector("[data-agent-contextual-start]")).toBeVisible();
    expect(screen.queryByText("common.loading")).toBeNull();
    act(() => screen.getByRole("button", { name: "agent.preferences.title" }).click());

    expect(screen.getByRole("region", { name: "agent.preferences.title" })).toBeVisible();
  } finally {
    unmount();
  }
});

test("keeps the inline access draft mounted while minimized and switching chats, and clears it on close", async () => {
  const { render, unmount } = renderIntoContainer(<AgentWindow />);
  try {
    render();
    await act(async () => screen.getByTestId("open-access-draft").click());
    await screen.findByTestId("access-grant-drawer");
    const drawer = screen.getByTestId("access-grant-drawer");
    expect(JSON.parse(drawer.getAttribute("data-draft")!)).toMatchObject({project: "projects/orders", targets: ["instances/prod/databases/orders"], query: "SELECT 1", schema: "", container: "", unmask: true, reason: "Investigate missing order"});
    expect(JSON.parse(drawer.getAttribute("data-draft")!)).not.toHaveProperty("theme");
    act(() => useAgentStore.setState({ minimized: true }));
    expect(screen.getByTestId("access-grant-drawer")).toBe(drawer);
    act(() => { useAgentStore.getState().createChat({context: "projects/analytics"}); });
    expect(screen.getByTestId("access-grant-drawer")).toBe(drawer);
    act(() => useAgentStore.setState({ minimized: false }));
    expect(screen.getByTestId("access-grant-drawer")).toBe(drawer);
    mocks.routeName = "sql-editor.database";
    render();
    expect(screen.getByTestId("access-grant-drawer")).toBe(drawer);
    act(() => useAgentStore.setState({ visible: false }));
    expect(screen.queryByTestId("access-grant-drawer")).toBeNull();
    act(() => useAgentStore.setState({ visible: true, minimized: false }));
    expect(screen.queryByTestId("access-grant-drawer")).toBeNull();
  } finally { unmount(); }
});

test("links the submitted grant to its source message after switching chats", async () => {
  const {render, unmount} = renderIntoContainer(<AgentWindow />);
  try {
    render();
    await act(async () => screen.getByTestId("open-access-draft").click());
    await screen.findByTestId("access-grant-drawer");
    const source = useAgentStore.getState().getMessages(useAgentStore.getState().currentChatId).at(-1)!;
    const onCreated = mocks.accessGrantDrawerOnCreated;
    expect(onCreated).toBeTypeOf("function");
    act(() => { useAgentStore.getState().createChat({context: "projects/analytics"}); });
    const grant = create(AccessGrantSchema, {
      name: "projects/orders/accessGrants/submitted",
      creator: "users/first@example.com",
      query: "SELECT id FROM orders",
      targets: ["instances/prod/databases/orders"],
      unmask: false,
      export: true,
      schema: "edited_schema",
      container: "edited_container",
      issue: "projects/orders/issues/123",
    });
    act(() => onCreated!(grant));
    const linked = useAgentStore.getState().getMessages(source.chatId).at(-1)!;
    expect(linked.id).toBe(source.id);
    expect(linked.metadata?.actionReceipts).toEqual([
      expect.objectContaining({grant: expect.objectContaining({
        name: grant.name, query: grant.query, export: true,
        schema: grant.schema, container: grant.container, issue: grant.issue,
      })}),
    ]);
    expect(useAgentStore.getState().getMessages(useAgentStore.getState().currentChatId)).toEqual([]);
  } finally { unmount(); }
});

test.each(["logout", "user", "workspace", "delete"])("does not link a late submission after %s", async (change) => {
  const {render, unmount} = renderIntoContainer(<AgentWindow />);
  const currentUser = mocks.currentUser;
  const workspace = mocks.workspace;
  try {
    render();
    await act(async () => screen.getByTestId("open-access-draft").click());
    await screen.findByTestId("access-grant-drawer");
    const source = useAgentStore.getState().getMessages(useAgentStore.getState().currentChatId).at(-1)!;
    const onCreated = mocks.accessGrantDrawerOnCreated;
    expect(onCreated).toBeTypeOf("function");
    if (change === "logout") mocks.currentUser = undefined;
    if (change === "user") mocks.currentUser = {...currentUser!, email: "second@example.com"};
    if (change === "workspace") mocks.workspace = {name: "workspaces/other", title: "Other"};
    if (change === "delete") act(() => useAgentStore.getState().deleteChat(source.chatId));
    act(() => onCreated!(create(AccessGrantSchema, {
      name: "projects/orders/accessGrants/submitted",
      creator: "users/first@example.com",
      query: "SELECT 1", targets: ["instances/prod/databases/orders"],
    })));
    expect(useAgentStore.getState().getMessages(source.chatId).some((message) => message.metadata?.actionReceipts?.length)).toBe(false);
  } finally {
    mocks.currentUser = currentUser;
    mocks.workspace = workspace;
    unmount();
  }
});

test("resets the form for each explicitly opened access draft without losing edits on restore", async () => {
  const { render, unmount } = renderIntoContainer(<AgentWindow />);
  try {
    render();
    await act(async () => screen.getByTestId("open-access-draft").click());
    await screen.findByTestId("access-grant-drawer");
    const firstDrawer = screen.getByTestId("access-grant-drawer");
    act(() => fireEvent.change(screen.getByRole("textbox", { name: "Draft query" }), {target: {value: "SELECT edited"}}));
    act(() => useAgentStore.setState({ minimized: true }));
    act(() => useAgentStore.setState({ minimized: false }));
    expect(screen.getByTestId("access-grant-drawer")).toBe(firstDrawer);
    expect(screen.getByRole("textbox", { name: "Draft query" })).toHaveValue("SELECT edited");
    act(() => screen.getByTestId("open-another-access-draft").click());
    expect(screen.getByTestId("access-grant-drawer")).not.toBe(firstDrawer);
    expect(JSON.parse(screen.getByTestId("access-grant-drawer").getAttribute("data-draft")!)).toEqual({project: "projects/analytics", targets: ["instances/staging/databases/analytics"], query: "SELECT 2", schema: "public", container: "warehouse", unmask: false, reason: "Investigate analytics"});
    expect(screen.getByRole("textbox", { name: "Draft query" })).toHaveValue("SELECT 2");
  } finally { unmount(); }
});

test("keeps the minimized launcher available to consult the chat without losing draft edits", async () => {
  const { render, unmount } = renderIntoContainer(<AgentWindow />);
  try {
    render();
    await act(async () => screen.getByTestId("open-access-draft").click());
    await screen.findByTestId("access-grant-drawer");
    const drawer = screen.getByTestId("access-grant-drawer");
    act(() => fireEvent.change(screen.getByRole("textbox", { name: "Draft query" }), {target: {value: "SELECT edited"}}));
    act(() => useAgentStore.setState({ minimized: true }));
    act(() => screen.getByRole("button", {name: "agent.self"}).click());
    expect(useAgentStore.getState().minimized).toBe(false);
    expect(screen.getByTestId("access-grant-drawer")).toBe(drawer);
    expect(screen.getByRole("textbox", { name: "Draft query" })).toHaveValue("SELECT edited");
    act(() => useAgentStore.setState({ minimized: true }));
    expect(screen.getByRole("button", {name: "agent.self"})).toBeInTheDocument();
    act(() => screen.getByTestId("access-grant-drawer").click());
    expect(screen.getByRole("button", {name: "agent.self"})).toBeInTheDocument();
    expect(useAgentStore.getState().minimized).toBe(true);
  } finally { unmount(); }
});

test.each([
  ["dark", PRESET_BY_ID.dark],
  ["custom", { ...PRESET_BY_ID.dark, id: "custom-review", name: "Custom review" }],
])("preserves the active SQL Editor %s theme when opening an access draft", async (_name, theme) => {
  mocks.routeName = "sql-editor.detail";
  mocks.activeSQLTheme = theme;
  const { render, unmount } = renderIntoContainer(<AgentWindow />);
  try {
    render();
    await act(async () => screen.getByTestId("open-access-draft").click());
    await screen.findByTestId("access-grant-drawer");
    expect(JSON.parse(screen.getByTestId("access-grant-drawer").getAttribute("data-draft")!)).toMatchObject({theme});
  } finally { unmount(); }
});

test("does not apply a retained SQL Editor admin theme to a console access draft", async () => {
  mocks.activeSQLTheme = PRESET_BY_ID.dark;
  const { render, unmount } = renderIntoContainer(<AgentWindow />);
  try {
    render();
    await act(async () => screen.getByTestId("open-access-draft").click());
    await screen.findByTestId("access-grant-drawer");
    expect(JSON.parse(screen.getByTestId("access-grant-drawer").getAttribute("data-draft")!)).not.toHaveProperty("theme");
  } finally { unmount(); }
});

test("does not let an earlier access draft close its replacement", async () => {
  const { render, unmount } = renderIntoContainer(<AgentWindow />);
  try {
    render();
    await act(async () => screen.getByTestId("open-access-draft").click());
    await screen.findByTestId("access-grant-drawer");
    const closeFirstDraft = mocks.accessGrantDrawerOnClose!;
    act(() => screen.getByTestId("open-another-access-draft").click());
    const replacement = screen.getByTestId("access-grant-drawer");
    act(() => closeFirstDraft());
    expect(screen.getByTestId("access-grant-drawer")).toBe(replacement);
    act(() => screen.getByTestId("access-grant-drawer").click());
    expect(screen.queryByTestId("access-grant-drawer")).toBeNull();
  } finally { unmount(); }
});

test.each(["logout", "user", "workspace"])("discards the inline access draft on %s changes", async (change) => {
  const { render, unmount } = renderIntoContainer(<AgentWindow />);
  try {
    render();
    await act(async () => screen.getByTestId("open-access-draft").click());
    await screen.findByTestId("access-grant-drawer");
    expect(screen.getByTestId("access-grant-drawer")).toBeInTheDocument();
    const currentUser = mocks.currentUser;
    const workspace = mocks.workspace;
    if (change === "logout") mocks.currentUser = undefined;
    if (change === "user") mocks.currentUser = { ...currentUser!, email: "second@example.com" };
    if (change === "workspace") mocks.workspace = {name: "workspaces/other", title: "Other"};
    render();
    expect(screen.queryByTestId("access-grant-drawer")).toBeNull();
    mocks.currentUser = currentUser;
    mocks.workspace = workspace;
    render();
    expect(screen.queryByTestId("access-grant-drawer")).toBeNull();
  } finally { unmount(); }
});

test("dismisses the inline access draft without navigating or closing the Agent", async () => {
  const { render, unmount } = renderIntoContainer(<AgentWindow />);
  try {
    render();
    await act(async () => screen.getByTestId("open-access-draft").click());
    await screen.findByTestId("access-grant-drawer");
    act(() => screen.getByTestId("access-grant-drawer").click());
    expect(screen.queryByTestId("access-grant-drawer")).toBeNull();
    expect(useAgentStore.getState().visible).toBe(true);
  } finally { unmount(); }
});

test("opens preferences without unmounting the conversation and restores trigger focus", () => {
  const { render, unmount } = renderIntoContainer(<AgentWindow />);
  try {
    render();
    const input = document.body.querySelector('[data-testid="agent-input"]');
    const chatId = useAgentStore.getState().currentChatId;
    const trigger = screen.getByRole("button", { name: "agent.preferences.title" });
    act(() => trigger.click());

    expect(screen.getByRole("heading", { name: "agent.preferences.title" })).toBeInTheDocument();
    const header = document.body.querySelector<HTMLElement>("[data-agent-window-header]")!;
    expect(within(header).getByRole("heading", { name: "agent.self" })).toBeInTheDocument();
    expect(within(screen.getByRole("region", { name: "agent.preferences.title" })).getByRole("heading", { name: "agent.preferences.title" })).toBeInTheDocument();
    expect(trigger).not.toBeVisible();
    expect(document.body.querySelector('[data-testid="agent-input"]')).toBe(input);
    expect(input?.closest("[inert]")).not.toBeNull();
    expect(useAgentStore.getState().currentChatId).toBe(chatId);

    act(() => screen.getByRole("button", { name: "agent.preferences.back" }).click());
    expect(document.body.querySelector("[data-agent-preferences]")).toBeNull();
    expect(document.body.querySelector('[data-testid="agent-input"]')).toBe(input);
    expect(trigger).toHaveFocus();
  } finally {
    unmount();
  }
});

test("keeps the preference description visible beside the body heading", () => {
  const { render, unmount } = renderIntoContainer(<AgentWindow />);
  try {
    render();
    act(() => screen.getByRole("button", { name: "agent.preferences.title" }).click());
    const preferences = screen.getByRole("region", { name: "agent.preferences.title" });
    expect(within(preferences).getByRole("heading", { name: "agent.preferences.title" })).toBeVisible();
    expect(within(preferences).getByText("agent.preferences.scope")).toBeVisible();
    expect(screen.queryByRole("button", { name: "agent.preferences.storage" })).toBeNull();
  } finally {
    unmount();
  }
});

test("continues the last eligible contextual chat on initial entry when preferred", () => {
  const store = useAgentStore.getState();
  const chat = store.createChat({
    context: "projects/orders", workspaceName: mocks.workspace.name,
    page: { path: "/projects/orders", title: "Orders" },
  });
  store.setDraft(chat.id, { text: "Keep this draft" });
  mocks.pageResource = { kind: "project", name: "projects/orders", project: "projects/orders" };
  useAgentStore.setState({
    preferences: { sendWithEnter: true, tokenLimitPerRun: 60000, openingBehavior: "continue" },
  });
  const { render, unmount } = renderIntoContainer(<AgentWindow />);
  try {
    render();
    expect(document.body.querySelector("[data-agent-contextual-start]")).toBeNull();
    expect(useAgentStore.getState().currentChatId).toBe(chat.id);
    expect(useAgentStore.getState().getDraft(chat.id).text).toBe("Keep this draft");
  } finally {
    unmount();
  }
});

test("uses persisted opening preferences on cold owner hydration", () => {
  const chat = useAgentStore.getState().createChat({
    context: "projects/orders", workspaceName: mocks.workspace.name,
    page: { path: "/projects/orders", title: "Orders" },
  });
  const key = getAgentPreferencesKey(mocks.workspace.name, "first@example.com");
  localStorage.setItem(key!, JSON.stringify({ ...DEFAULT_AGENT_PREFERENCES, openingBehavior: "continue" }));
  useAgentStore.setState({ workspaceName: null, userEmail: null, preferences: { ...DEFAULT_AGENT_PREFERENCES } });
  mocks.pageResource = { kind: "project", name: "projects/orders", project: "projects/orders" };
  const { render, unmount } = renderIntoContainer(<AgentWindow />);
  try {
    render();
    expect(document.body.querySelector("[data-agent-contextual-start]")).toBeNull();
    expect(useAgentStore.getState().currentChatId).toBe(chat.id);
  } finally {
    unmount();
  }
});

test.each([false, true])("opens an unsent SQL selection in the composer (landing already visible: %s)", (alreadyOpen) => {
  const store = useAgentStore.getState();
  const host = sqlHost();
  host.update({ kind: "ready", snapshot: sqlSnapshot() });
  mocks.pageResource = { kind: "project", name: "projects/orders", project: "projects/orders" };
  const { render, unmount } = renderIntoContainer(<AgentWindow />);
  try {
    if (alreadyOpen) {
      render();
      expect(document.body.querySelector("[data-agent-contextual-start]")).not.toBeNull();
    }
    let chatId = "";
    act(() => {
      const page = { path: "/sql-editor", title: "Editor", sqlEditor: { version: 1 as const, project: "projects/orders", attachment: { kind: "selection" as const, sql: "SELECT 2" } } };
      chatId = store.createChat({ context: "projects/orders", workspaceName: mocks.workspace.name, page }).id;
      store.setDraft(chatId, {text: "SELECT 2", queuedSqlPage: page});
      store.open();
    });
    if (!alreadyOpen) render();
    expect(document.body.querySelector("[data-agent-contextual-start]")).toBeNull();
    expect(screen.getByTestId("agent-input")).toBeVisible();
    expect(store.getDraft(chatId).text).toBe("SELECT 2");
    expect(getCurrentQueuedUserMessage()).toBeFalsy();
    expect(store.getMessages(chatId)).toHaveLength(0);
    act(() => {
      mocks.pageResource = { kind: "project", name: "projects/other", project: "projects/other" };
      host.update({ kind: "ready", snapshot: { version: 1, project: "projects/other" } });
    });
    expect(document.body.querySelector("[data-agent-contextual-start]")).not.toBeNull();
    act(() => store.minimize());
    act(() => store.restore());
    expect(document.body.querySelector("[data-agent-contextual-start]")).not.toBeNull();
    expect(store.getDraft(chatId).text).toBe("SELECT 2");
  } finally { unmount(); host.cleanup(); }
});

describe("SQL Editor scoped history", () => {
  const seed = (archived = false) => {
    useAgentStore.setState({ chats: [], currentChatId: null, messagesByChatId: {} });
    const store = useAgentStore.getState();
    const project = store.createChat({ title: "Project conversation", context: "projects/orders", archived });
    const console = store.createChat({ title: "Console conversation", context: "projects/orders", archived, select: false });
    const foreign = store.createChat({ title: "Other Project conversation", context: "projects/analytics", archived, select: false });
    const workspace = store.createChat({ title: "Workspace conversation", context: mocks.workspace.name, archived, select: false });
    const unscoped = store.createChat({ title: "Legacy conversation", archived, select: false });
    return { store, project, console, foreign, workspace, unscoped };
  };
  const rowIds = () => Array.from(document.querySelectorAll<HTMLElement>("[data-agent-chat-row]")).map(row => row.dataset.agentChatRow);

  test.each([750, 700, 479].flatMap(width => [false, true].map(archived => ({ width, archived }))))(
    "shows a flat Project-only list at width $width with archived=$archived without a database",
    async ({ width, archived }) => {
      useAgentStore.setState({ size: { width, height: 600 } });
      const { project, console } = seed(archived);
      const host = sqlHost();
      host.update({ kind: "ready", snapshot: { version: 1, project: "projects/orders" } });
      const view = renderIntoContainer(<AgentWindow />);
      try {
        view.render();
        await openChatList(width, archived);
        expect(new Set(rowIds())).toEqual(new Set([project.id, console.id]));
        expect(document.querySelector("[data-agent-chat-group]")).toBeNull();
        expect(document.querySelector("[data-agent-new-chat-for-context]")).toBeNull();
      } finally { view.unmount(); host.cleanup(); }
    }
  );

  test.each(["pending", "workspace"] as const)("does not expose Project chats for %s SQL scope", capture => {
    const { workspace } = seed();
    const host = sqlHost();
    host.update(capture === "pending" ? { kind: "pending" } : { kind: "ready", snapshot: { version: 1 } });
    const view = renderIntoContainer(<AgentWindow />);
    try {
      view.render();
      expect(rowIds()).toEqual(capture === "pending" ? [] : [workspace.id]);
      expect(document.querySelector("[data-agent-chat-group]")).toBeNull();
    } finally { view.unmount(); host.cleanup(); }
  });

  test("keeps already imported SQL history readable and read-only in its Project", async () => {
    const { store, project, foreign } = seed();
    const messages = [{
      id: "saved-answer", chatId: project.id, role: "assistant" as const,
      content: "SELECT * FROM employee;", createdTs: 11,
      metadata: { legacySqlStatus: "DONE" as const },
    }];
    useAgentStore.setState(state => ({
      size: { width: 750, height: 600 },
      chats: state.chats.map(chat => [project.id, foreign.id].includes(chat.id) ? {
        ...chat,
        archived: true,
        title: chat.id === project.id ? "Saved SQL conversation" : "Foreign SQL conversation",
        legacySqlImport: { version: 1 as const, sourceId: chat.id, readOnly: true as const, instance: "instances/main", database: "orders" },
      } : chat),
      messagesByChatId: { ...state.messagesByChatId, [project.id]: messages },
    }));
    const host = sqlHost();
    host.update({ kind: "ready", snapshot: { version: 1, project: "projects/orders" } });
    const view = renderIntoContainer(<AgentWindow />);
    try {
      view.render();
      await openChatList(750, true);
      expect(rowIds()).toEqual([project.id]);
      const row = document.querySelector<HTMLElement>(`[data-agent-chat-row="${project.id}"]`)!;
      act(() => row.click());
      expect(useAgentStore.getState().currentChatId).toBe(project.id);
      expect(store.getChat(project.id)?.context).toBe("projects/orders");
      expect(screen.getByText("common.read-only")).toBeVisible();
      const newChat = screen.getByText("common.read-only").parentElement?.querySelector("button");
      expectRegularAgentCommand(newChat, true);
      expect(newChat).toHaveClass("border", "border-control-border", "bg-background", "text-control");
      expect(screen.queryByTestId("agent-input")).toBeNull();
      expect(store.getMessages(project.id)).toEqual(messages);
      expect(store.addMessage({ chatId: project.id, role: "user", content: "Do not execute" })).toBeNull();
      expect(store.getMessages(project.id)).toEqual(messages);
      expect(screen.queryByText("Foreign SQL conversation")).toBeNull();
    } finally { view.unmount(); host.cleanup(); }
  });

  test("keeps Project history on database changes and restores global groups outside SQL Editor", () => {
    const { store, project, console, foreign, workspace, unscoped } = seed();
    store.setDraft(project.id, { text: "Keep my draft" });
    const host = sqlHost();
    host.update({ kind: "ready", snapshot: sqlSnapshot() });
    const view = renderIntoContainer(<AgentWindow />);
    try {
      view.render();
      expect(new Set(rowIds())).toEqual(new Set([project.id, console.id]));
      act(() => host.update({ kind: "ready", snapshot: sqlSnapshot("instances/primary/databases/other") }));
      expect(new Set(rowIds())).toEqual(new Set([project.id, console.id]));
      act(() => host.update({ kind: "ready", snapshot: { version: 1, project: "projects/analytics" } }));
      expect(rowIds()).toEqual([foreign.id]);
      expect(store.getDraft(project.id).text).toBe("Keep my draft");
      act(() => host.cleanup());
      expect(new Set(rowIds())).toEqual(new Set([project.id, console.id, foreign.id, workspace.id, unscoped.id]));
      expect(document.querySelector('[data-agent-chat-group="projects/orders"]')).not.toBeNull();
      expect(document.querySelector('[data-agent-chat-group="workspaces/acme"]')).not.toBeNull();
    } finally { view.unmount(); host.cleanup(); }
  });

  test.each(["archive", "unarchive", "delete"] as const)("limits bulk %s to the visible Project", async action => {
    const archived = action !== "archive";
    useAgentStore.setState({ size: { width: 750, height: 600 } });
    mocks.useTranslation.mockReturnValue({
      t: (key: string, options?: { count?: number }) => options?.count === undefined ? key : `${key} (${options.count})`,
      i18n: { language: "en-US" },
    });
    const { store, project, console, foreign, workspace, unscoped } = seed(archived);
    if (action === "archive") store.startChatRun(foreign.id);
    if (action === "delete") {
      const { normalizeAgentApiAttempts } = await import("../logic/apiAttempt");
      const [attempt] = normalizeAgentApiAttempts([null], foreign.id)!;
      useAgentStore.setState(state => {
        state.chats.find(chat => chat.id === foreign.id)!.apiAttempts = [{ ...attempt, reviewedExternallyAt: 10 }];
      });
    }
    const preserved = [foreign, workspace, unscoped].map(chat => structuredClone(store.getChat(chat.id)));
    const host = sqlHost();
    host.update({ kind: "ready", snapshot: { version: 1, project: "projects/orders" } });
    const view = renderIntoContainer(<AgentWindow />);
    try {
      view.render();
      await openChatList(750, archived);
      await act(async () => {
        document.querySelector<HTMLButtonElement>('[data-agent-chat-sidebar-actions] [aria-label="common.more"]')!.click();
      });
      await act(async () => {
        getLayerRoot("agent").querySelector<HTMLElement>(`[data-agent-${action}-all-chats]`)!.click();
      });
      if (action !== "unarchive") {
        const confirmation = getLayerRoot("agent").querySelector<HTMLElement>(`[data-agent-${action}-all-chats-confirmation]`)!;
        expectRegularAgentConfirmation(confirmation);
        expect(confirmation).toHaveTextContent(`agent.${action}-all-chats-confirmation (2)`);
        if (action === "delete") expect(confirmation).not.toHaveTextContent("agent.api-recovery.delete-warning");
        act(() => within(confirmation).getByRole("button", { name: `common.${action}` }).click());
      }
      for (const chat of [project, console]) {
        if (action === "delete") expect(store.getChat(chat.id)).toBeNull();
        else expect(store.getChat(chat.id)?.archived).toBe(action === "archive");
      }
      expect([foreign, workspace, unscoped].map(chat => store.getChat(chat.id))).toEqual(preserved);
      const current = store.getChat(useAgentStore.getState().currentChatId);
      expect(current === null || current.context === "projects/orders").toBe(true);
    } finally { view.unmount(); host.cleanup(); }
  });

  test.each(["archive", "unarchive", "delete"] as const)("does not select a hidden chat after removing the current row with %s", async action => {
    const archived = action !== "archive";
    const { store, project, foreign } = seed(archived);
    useAgentStore.setState(state => {
      state.chats = state.chats.filter(chat => chat.id === project.id || chat.id === foreign.id);
    });
    store.setCurrentChat(project.id);
    const host = sqlHost();
    host.update({ kind: "ready", snapshot: { version: 1, project: "projects/orders" } });
    const view = renderIntoContainer(<AgentWindow />);
    try {
      view.render();
      await openChatList(1200, archived);
      act(() => document.querySelector<HTMLButtonElement>(`[data-agent-chat-row="${project.id}"] button`)!.click());
      await selectChatMenuAction(project.id, `[data-agent-${action}-chat]`);
      if (action === "archive") {
        const confirmation = getLayerRoot("agent").querySelector<HTMLElement>("[data-agent-archive-chat-confirmation]")!;
        act(() => within(confirmation).getByRole("button", { name: "common.archive" }).click());
      } else if (action === "delete") {
        act(() => within(getLayerRoot("agent")).getByRole("button", { name: "common.delete" }).click());
      }
      expect(useAgentStore.getState().currentChatId).toBeNull();
      expect(store.getChat(foreign.id)).not.toBeNull();
    } finally { view.unmount(); host.cleanup(); }
  });

  test("does not keep a hidden running chat selected after deleting the current archived chat", async () => {
    const { store, project, foreign } = seed(true);
    store.unarchiveChat(foreign.id);
    store.startChatRun(foreign.id);
    store.setDraft(foreign.id, { text: "Keep running draft" });
    store.setCurrentChat(project.id);
    const host = sqlHost();
    host.update({ kind: "ready", snapshot: { version: 1, project: "projects/orders" } });
    const view = renderIntoContainer(<AgentWindow />);
    try {
      view.render();
      await openChatList(1200, true);
      act(() => document.querySelector<HTMLButtonElement>(`[data-agent-chat-row="${project.id}"] button`)!.click());
      await selectChatMenuAction(project.id, "[data-agent-delete-chat]");
      act(() => within(getLayerRoot("agent")).getByRole("button", { name: "common.delete" }).click());
      expect(useAgentStore.getState().currentChatId).not.toBe(foreign.id);
      expect(store.getChat(foreign.id)?.status).toBe("running");
      expect(store.getDraft(foreign.id).text).toBe("Keep running draft");
    } finally { view.unmount(); host.cleanup(); }
  });

  test.each(["bulk-archive", "single-delete"] as const)("dismisses a pending %s confirmation when the Project changes", async action => {
    const archived = action === "single-delete";
    useAgentStore.setState({ size: { width: 750, height: 600 } });
    const { store, project, foreign } = seed(archived);
    const host = sqlHost();
    host.update({ kind: "ready", snapshot: { version: 1, project: "projects/orders" } });
    const view = renderIntoContainer(<AgentWindow />);
    try {
      view.render();
      await openChatList(750, archived);
      if (archived) await selectChatMenuAction(project.id, "[data-agent-delete-chat]");
      else {
        await act(async () => document.querySelector<HTMLButtonElement>('[data-agent-chat-sidebar-actions] [aria-label="common.more"]')!.click());
        await act(async () => getLayerRoot("agent").querySelector<HTMLElement>("[data-agent-archive-all-chats]")!.click());
      }
      const selector = archived ? "[data-agent-delete-chat-confirmation]" : "[data-agent-archive-all-chats-confirmation]";
      expect(getLayerRoot("agent").querySelector(selector)).not.toBeNull();
      act(() => host.update({ kind: "ready", snapshot: { version: 1, project: "projects/analytics" } }));
      expect(getLayerRoot("agent").querySelector(selector)).toBeNull();
      expect(store.getChat(project.id)?.archived).toBe(archived);
      expect(store.getChat(foreign.id)?.archived).toBe(archived);
    } finally { view.unmount(); host.cleanup(); }
  });
});

describe("SQL Editor starter handoff", () => {
  const selected = (connected = true): AgentSqlEditorSnapshot => {
    const base = connected ? sqlSnapshot() : { version: 1 as const, project: "projects/orders", tab: { id: "sql-tab", mode: "SAVED_QUERY" as const } };
    return {
      ...base,
      editorTarget: {
        actor: "users/first@example.com", workspace: mocks.workspace.name, hostId: "sql-host", mountId: "native-mount",
        project: "projects/orders", tabId: "sql-tab", tabMode: "SAVED_QUERY", modelUri: "inmemory://sql/tab", modelVersion: 1,
        ...(base.connection ? { connection: base.connection } : {}), selection: { start: 2, end: 20, caret: 20 },
      },
    };
  };
  const showProject = () => {
    mocks.pageResource = { kind: "project", name: "projects/orders", project: "projects/orders" };
  };

  const schemaSuggestions = (source: AgentSqlEditorSnapshot) => {
    const database = source.connection!.database;
    mocks.metadataByName[database] = create(DatabaseMetadataSchema, { name: `${database}/metadata`, schemas: [{ name: "public", tables: [{ name: "employees", columns: [{ name: "salary", type: "int" }] }] }] });
    return vi.spyOn(aiServiceClientConnect, "chat").mockResolvedValue(create(AIChatResponseSchema, { content: JSON.stringify({ questions: ["What is the average salary?"] }) }));
  };

  test.each(["preferences", "compact history"] as const)("does not generate behind %s when metadata arrives", async surface => {
    showProject();
    if (surface === "compact history") useAgentStore.setState({ size: { width: 700, height: 600 } });
    const source = sqlSnapshot();
    const ai = schemaSuggestions(source);
    const metadata = mocks.metadataByName[source.connection!.database];
    mocks.metadataByName = {};
    const host = sqlHost(); host.update({ kind: "ready", snapshot: source });
    const view = renderIntoContainer(<AgentWindow />);
    try {
      view.render();
      expect(ai).not.toHaveBeenCalled();
      if (surface === "preferences") act(() => screen.getByRole("button", { name: "agent.preferences.title" }).click());
      else await openChatList(700);
      if (surface === "compact history") expect(document.querySelector("[data-agent-chat-panels]")).toHaveAttribute("inert");
      mocks.metadataByName[source.connection!.database] = metadata;
      view.render();
      await act(async () => {});
      expect(ai).not.toHaveBeenCalled();
    } finally { view.unmount(); host.cleanup(); ai.mockRestore(); }
  });

  test("queues a schema-generated question with the click-time SQL snapshot", async () => {
    showProject();
    const source = sqlSnapshot();
    const ai = schemaSuggestions(source);
    let completeSuggestions!: (value: AIChatResponse) => void;
    ai.mockImplementation(() => new Promise(resolve => { completeSuggestions = resolve; }));
    const host = sqlHost(); host.update({ kind: "ready", snapshot: source });
    const view = renderIntoContainer(<AgentWindow />);
    try {
      view.render();
      const input = document.querySelector<HTMLTextAreaElement>("[data-agent-contextual-input] textarea")!;
      expect(input).toBeEnabled();
      expect(document.querySelectorAll("[data-agent-sql-suggestion-placeholder]")).toHaveLength(3);
      expect(document.querySelector('[data-agent-sql-starter="explore-database"]')).toBeNull();
      await act(async () => completeSuggestions(create(AIChatResponseSchema, { content: JSON.stringify({ questions: ["What is the average salary?"] }) })));
      const prompt = await screen.findByRole("button", { name: "What is the average salary?" });
      expect(document.querySelector("[data-agent-contextual-input] textarea")).toBe(input);
      expect(document.querySelectorAll("[data-agent-sql-suggestion-placeholder]")).toHaveLength(0);
      expect(document.querySelector('[data-agent-sql-starter="explore-database"]')).toBeNull();
      act(() => prompt.click());
      const queued = getCurrentQueuedUserMessage();
      expect(queued).toMatchObject({ text: "What is the average salary?", runMode: "default", page: { sqlEditor: source } });
      expect(queued?.starterId).toBeUndefined();
      expect(ai).toHaveBeenCalledTimes(1);
    } finally { view.unmount(); host.cleanup(); ai.mockRestore(); }
  });

  test.each(["database", "schema", "project", "data source", "owner", "disconnected"] as const)("rejects a rendered database question after %s changes before rerender", async change => {
    showProject();
    const source = sqlSnapshot();
    const ai = schemaSuggestions(source);
    const host = sqlHost(); host.update({ kind: "ready", snapshot: source });
    const view = renderIntoContainer(<AgentWindow />);
    try {
      view.render();
      const prompt = await screen.findByRole("button", { name: "What is the average salary?" });
      const input = document.querySelector<HTMLTextAreaElement>("[data-agent-contextual-input] textarea")!;
      fireEvent.change(input, { target: { value: "Keep my draft" } });
      const chats = structuredClone(useAgentStore.getState().chats);
      if (change === "database") source.connection!.database = "instances/primary/databases/other";
      else if (change === "schema") source.connection!.querySchema = "private";
      else if (change === "data source") source.connection!.dataSourceId = "other";
      else if (change === "project") { source.project = "projects/analytics"; source.connection!.project = source.project; }
      else if (change === "owner") mocks.currentUser = { ...mocks.currentUser!, email: "other@example.com" };
      else delete source.connection;
      act(() => prompt.click());
      expect(getCurrentQueuedUserMessage()).toBeUndefined();
      expect(useAgentStore.getState().chats).toEqual(chats);
      expect(input).toHaveValue("Keep my draft");
    } finally { view.unmount(); host.cleanup(); ai.mockRestore(); }
  });

  test("starts SQL error help without a database or implicit SQL attachment", () => {
    showProject();
    const source = selected(false);
    source.editorTarget!.selection = { start: 2, end: 2, caret: 2 };
    const captureSelection = vi.fn(() => ({ status: "ready" as const, sql: "SELECT private_buffer;" }));
    const host = sqlHost();
    host.update({ kind: "ready", snapshot: source }, { captureSelection });
    const view = renderIntoContainer(<AgentWindow />);
    try {
      view.render();
      const prompt = screen.getByRole("button", { name: "agent.contextual-start.sql-fix-error" });
      expect(getCurrentQueuedUserMessage()).toBeUndefined();
      act(() => prompt.click());
      const queued = getCurrentQueuedUserMessage()!;
      expect(queued).toMatchObject({ text: "agent.contextual-start.sql-fix-error", runMode: "default", page: { sqlEditor: source } });
      expect(queued.starterId).toBeUndefined();
      expect(queued.page.sqlEditor?.connection).toBeUndefined();
      expect(queued.page.sqlEditor?.attachment).toBeUndefined();
      expect(captureSelection).not.toHaveBeenCalled();
      act(() => host.update({ kind: "ready", snapshot: sqlSnapshot() }));
      expect(useAgentStore.getState().queuedUserMessagesByChatId[queued.chatId]?.page.sqlEditor).toEqual(source);
    } finally { view.unmount(); host.cleanup(); }
  });

  test.each([false, true])("starts normal SQL assistance with connected=%s after any suggestion fallback and freezes click-time context", async connected => {
    showProject();
    const source = connected ? sqlSnapshot() : { version: 1 as const, project: "projects/orders" };
    if (connected) mocks.getOrFetchDatabaseMetadata.mockRejectedValueOnce(new Error("Metadata unavailable"));
    const host = sqlHost();
    host.update({ kind: "ready", snapshot: source });
    const view = renderIntoContainer(<AgentWindow />);
    try {
      view.render();
      await waitFor(() => expect(document.querySelector('[data-agent-sql-starter="write-query"]')).not.toBeNull());
      expect(screen.queryByText("agent.landing-starters.project-next")).toBeNull();
      act(() => document.querySelector<HTMLButtonElement>('[data-agent-sql-starter="write-query"]')!.click());
      const queued = getCurrentQueuedUserMessage();
      expect(queued).toMatchObject({ text: "agent.contextual-start.sql-write-query", runMode: "default", page: { sqlEditor: source } });
      expect(queued?.starterId).toBeUndefined();
      act(() => host.update({ kind: "ready", snapshot: { version: 1, project: "projects/analytics" } }));
      expect(useAgentStore.getState().queuedUserMessagesByChatId[queued!.chatId]?.page.sqlEditor).toEqual(source);
    } finally { view.unmount(); host.cleanup(); }
  });

  test.each([false, true].flatMap(connected => [
    { starter: "explain-selection", kind: "explain" },
    { starter: "review-selection", kind: "find-problems" },
    { starter: "improve-selection", kind: "selection" },
  ].map(action => ({ ...action, connected }))))("attaches exact selection for $starter with connected=$connected only after clicking", ({ starter, kind, connected }) => {
    showProject();
    const source = selected(connected);
    const sql = " \r\nSELECT 42;\r\n";
    const captureSelection = vi.fn(() => ({ status: "ready" as const, sql }));
    const host = sqlHost();
    host.update({ kind: "ready", snapshot: source }, { captureSelection });
    const view = renderIntoContainer(<AgentWindow />);
    try {
      view.render();
      expect(captureSelection).not.toHaveBeenCalled();
      act(() => document.querySelector<HTMLButtonElement>(`[data-agent-sql-starter="${starter}"]`)!.click());
      expect(captureSelection).toHaveBeenCalledExactlyOnceWith(source.editorTarget);
      const queued = getCurrentQueuedUserMessage()!;
      expect(queued).toMatchObject({
        text: `agent.contextual-start.sql-${starter}`, runMode: "default",
        page: { sqlEditor: { ...source, attachment: { kind, sql } } },
      });
      source.editorTarget!.modelVersion = 2;
      act(() => host.update({ kind: "ready", snapshot: { version: 1, project: "projects/analytics" } }));
      expect(useAgentStore.getState().queuedUserMessagesByChatId[queued.chatId]?.page.sqlEditor?.attachment).toEqual({ kind, sql });
      expect(useAgentStore.getState().queuedUserMessagesByChatId[queued.chatId]?.page.sqlEditor?.editorTarget?.modelVersion).toBe(1);
    } finally { view.unmount(); host.cleanup(); }
  });

  test.each(["stale", "readonly", "unavailable", "empty", "oversized", "nul", "throws", "cleared"] as const)("keeps the draft and sends nothing when selection is %s", failure => {
    showProject();
    const source = selected();
    const captureSelection: NonNullable<AgentSqlEditorHost["captureSelection"]> = () => {
      if (failure === "throws") throw new Error("Editor is gone");
      if (failure === "stale" || failure === "readonly" || failure === "unavailable") return { status: failure };
      return { status: "ready", sql: failure === "empty" ? " \r\n" : failure === "oversized" ? "x".repeat(32769) : failure === "nul" ? "SELECT\0 1" : "SELECT 1" };
    };
    const host = sqlHost();
    host.update({ kind: "ready", snapshot: source }, { captureSelection });
    const view = renderIntoContainer(<AgentWindow />);
    try {
      view.render();
      const input = document.querySelector<HTMLTextAreaElement>("[data-agent-contextual-input] textarea")!;
      fireEvent.change(input, { target: { value: "Keep my unsent draft" } });
      const chats = structuredClone(useAgentStore.getState().chats);
      if (failure === "cleared") {
        source.editorTarget!.selection.end = source.editorTarget!.selection.start;
        source.editorTarget!.selection.caret = source.editorTarget!.selection.start;
      }
      act(() => document.querySelector<HTMLButtonElement>('[data-agent-sql-starter="explain-selection"]')!.click());
      expect(useAgentStore.getState().chats).toEqual(chats);
      expect(getCurrentQueuedUserMessage()).toBeUndefined();
      expect(input).toHaveValue("Keep my unsent draft");
      expect(mocks.notify).toHaveBeenCalledWith(expect.objectContaining({ title: "plugin.ai.actions.sql-attachment-unavailable", style: "WARN" }));
    } finally { view.unmount(); host.cleanup(); }
  });

  test.each(["identity", "host"] as const)("rejects a selection when %s changes during capture", change => {
    showProject();
    const source = selected();
    const host = sqlHost();
    host.update({ kind: "ready", snapshot: source }, { captureSelection: () => {
      if (change === "identity") useAgentStore.setState({ userEmail: "other@example.com" });
      else host.update({ kind: "ready", snapshot: sqlSnapshot("instances/primary/databases/other") });
      return { status: "ready", sql: "SELECT 1" };
    } });
    const queue = vi.spyOn(useAgentStore.getState(), "queueUserMessage");
    const view = renderIntoContainer(<AgentWindow />);
    try {
      view.render();
      act(() => document.querySelector<HTMLButtonElement>('[data-agent-sql-starter="explain-selection"]')!.click());
      expect(queue).not.toHaveBeenCalled();
    } finally { view.unmount(); host.cleanup(); queue.mockRestore(); }
  });
});

test("keeps a cold-hydrated queued request ahead of the opening preference", () => {
  const store = useAgentStore.getState();
  const chat = store.createChat({ context: "projects/orders", workspaceName: mocks.workspace.name });
  store.queueUserMessage({ chatId: chat.id, text: "Queued question", page: { path: "/projects/orders", title: "Orders" } });
  store.saveState();
  useAgentStore.setState({ workspaceName: null, userEmail: null, chats: [], currentChatId: null, queuedUserMessagesByChatId: {} });
  mocks.pageResource = { kind: "project", name: "projects/orders", project: "projects/orders" };
  const { render, unmount } = renderIntoContainer(<AgentWindow />);
  try {
    render();
    expect(document.body.querySelector("[data-agent-contextual-start]")).toBeNull();
    expect(useAgentStore.getState().currentChatId).toBe(chat.id);
    expect(useAgentStore.getState().queuedUserMessagesByChatId[chat.id]?.text).toBe("Queued question");
  } finally {
    unmount();
  }
});

test("applies the next owner's opening preference while Agent remains open", () => {
  const second = createAgentStore();
  second.getState().setWorkspaceName(mocks.workspace.name, "second@example.com");
  const chat = second.getState().createChat({ context: "projects/orders", workspaceName: mocks.workspace.name });
  second.getState().updatePreferences({ openingBehavior: "continue" });
  second.getState().saveState();
  mocks.pageResource = { kind: "project", name: "projects/orders", project: "projects/orders" };
  const { render, unmount } = renderIntoContainer(<AgentWindow />);
  try {
    render();
    expect(document.body.querySelector("[data-agent-contextual-start]")).toBeInTheDocument();
    mocks.currentUser = { name: "users/second@example.com", email: "second@example.com", workspace: mocks.workspace.name };
    render();
    expect(document.body.querySelector("[data-agent-contextual-start]")).toBeNull();
    expect(useAgentStore.getState().currentChatId).toBe(chat.id);
  } finally {
    unmount();
  }
});

test("applies a changed opening choice on the next open without disrupting the current view", () => {
  const store = useAgentStore.getState();
  const chat = store.createChat({ context: "projects/orders", workspaceName: mocks.workspace.name });
  mocks.pageResource = { kind: "project", name: "projects/orders", project: "projects/orders" };
  const { render, unmount } = renderIntoContainer(<AgentWindow />);
  try {
    render();
    act(() => store.updatePreferences({ openingBehavior: "continue" }));
    expect(document.body.querySelector("[data-agent-contextual-start]")).toBeInTheDocument();
    act(() => store.toggle());
    act(() => store.open());
    expect(document.body.querySelector("[data-agent-contextual-start]")).toBeNull();
    expect(useAgentStore.getState().currentChatId).toBe(chat.id);
    act(() => store.updatePreferences({ openingBehavior: "landing" }));
    expect(document.body.querySelector("[data-agent-contextual-start]")).toBeNull();
    act(() => store.toggle());
    act(() => store.open());
    expect(document.body.querySelector("[data-agent-contextual-start]")).toBeInTheDocument();
  } finally {
    unmount();
  }
});

test("preserves a minimized view when the opening preference has changed", () => {
  const store = useAgentStore.getState();
  store.createChat({ context: "projects/orders", workspaceName: mocks.workspace.name });
  mocks.pageResource = { kind: "project", name: "projects/orders", project: "projects/orders" };
  const { render, unmount } = renderIntoContainer(<AgentWindow />);
  try {
    render();
    act(() => store.updatePreferences({ openingBehavior: "continue" }));
    act(() => store.minimize());
    act(() => store.restore());
    expect(document.body.querySelector("[data-agent-contextual-start]")).toBeInTheDocument();
    act(() => store.toggle());
    act(() => store.open());
    expect(document.body.querySelector("[data-agent-contextual-start]")).toBeNull();
  } finally {
    unmount();
  }
});

test("falls back to the landing view when the preferred last chat is unavailable", () => {
  mocks.pageResource = { kind: "project", name: "projects/orders", project: "projects/orders" };
  useAgentStore.setState({
    preferences: { sendWithEnter: true, tokenLimitPerRun: 60000, openingBehavior: "continue" },
    chats: [], currentChatId: null,
  });
  const { render, unmount } = renderIntoContainer(<AgentWindow />);
  try {
    render();
    expect(document.body.querySelector('[data-agent-contextual-start="project"]')).toBeInTheDocument();
    expect(useAgentStore.getState().queuedUserMessagesByChatId).toEqual({});
  } finally {
    unmount();
  }
});

describe("landing after active chats are exhausted", () => {
  test("keeps the general-page composer mounted when its context picker selects a project", () => {
    mocks.currentContext = mocks.workspace.name;
    useAgentStore.setState({ chats: [], currentChatId: null });
    const store = useAgentStore.getState();
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    try {
      render();
      const input = screen.getByTestId("agent-input");
      expect(screen.getByTestId("agent-chat")).toHaveAttribute(
        "data-context-label",
        mocks.workspace.title
      );
      act(() => store.setLandingDraft({ text: "" }, "projects/orders"));

      expect(screen.getByTestId("agent-input")).toBe(input);
      expect(mocks.inputUnmounted).not.toHaveBeenCalled();
      expect(
        document.body.querySelector("[data-agent-contextual-start]")
      ).toBeNull();
      expect(screen.getByTestId("agent-chat")).toHaveAttribute(
        "data-context-label",
        "Order service"
      );
      expect(useAgentStore.getState().currentChatId).toBeNull();
      expect(useAgentStore.getState().chats).toEqual([]);
      expect(useAgentStore.getState().landingContext).toBe("projects/orders");
    } finally {
      unmount();
    }
  });

  test.each(
    [1200, 700, 390].flatMap((width) =>
      [false, true].map((archived) => ({ width, archived }))
    )
  )(
    "starts a general-page chat only after selecting a landing starter at $width px with archived=$archived",
    ({ width, archived }) => {
      const store = useAgentStore.getState();
      if (archived) store.archiveAllActiveChats();
      useAgentStore.setState({
        size: { width, height: 600 },
        ...(archived ? {} : { chats: [] }),
        currentChatId: null,
      });
      const chats = useAgentStore.getState().chats;
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        render();
        expect(screen.getByTestId("agent-chat")).toBeVisible();
        expect(useAgentStore.getState().currentChatId).toBeNull();
        expect(useAgentStore.getState().chats).toEqual(chats);
        expect(useAgentStore.getState().queuedUserMessagesByChatId).toEqual({});

        act(() => screen.getByTestId("agent-empty-suggestion").click());

        const chatId = useAgentStore.getState().currentChatId;
        expect(chatId).toBeTruthy();
        expect(useAgentStore.getState().chats).toHaveLength(chats.length + 1);
        expect(store.getChat(chatId)?.archived).toBe(false);
        expect(store.getChat(chatId)?.context).toBe("projects/orders");
        expect(getCurrentQueuedUserMessage()?.text).toBe(
          "agent.landing-starters.project-open-blockers"
        );
        expect(store.getMessages(chatId)).toEqual([]);
      } finally {
        unmount();
      }
    }
  );

  test.each([1200, 700, 390])(
    "shows the existing landing with no chats at %ipx",
    (width) => {
      mocks.pageResource = {
        kind: "project",
        name: "projects/orders",
        project: "projects/orders",
      };
      useAgentStore.setState({
        size: { width, height: 600 },
        chats: [],
        currentChatId: null,
      });
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        render();
        expect(
          document.body.querySelector('[data-agent-contextual-start="project"]')
        ).toBeInTheDocument();
        expect(screen.queryByTestId("agent-input")).toBeNull();
        expect(useAgentStore.getState().chats).toEqual([]);
      } finally {
        unmount();
      }
    }
  );

  test.each([1200, 700, 390])(
    "shows the existing landing when every chat is archived at %ipx",
    (width) => {
      const store = useAgentStore.getState();
      store.archiveAllActiveChats();
      mocks.pageResource = {
        kind: "project",
        name: "projects/orders",
        project: "projects/orders",
      };
      useAgentStore.setState({ size: { width, height: 600 } });
      const chats = useAgentStore.getState().chats;
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        render();
        expect(
          document.body.querySelector('[data-agent-contextual-start="project"]')
        ).toBeInTheDocument();
        expect(screen.queryByTestId("agent-input")).toBeNull();
        expect(useAgentStore.getState().chats).toEqual(chats);
      } finally {
        unmount();
      }
    }
  );

  test.each(
    [1200, 700, 390].flatMap((width) =>
      ["last", "all"].map((operation) => ({ width, operation }))
    )
  )(
    "returns to the existing landing after $operation archive at $width px",
    async ({ width, operation }) => {
      const store = useAgentStore.getState();
      const chat = store.createChat({
        title: "Last discussion",
        context: "projects/orders",
        workspaceName: mocks.workspace.name,
      });
      store.addMessage({
        chatId: chat.id,
        role: "user",
        content: "Earlier question",
      });
      const other =
        operation === "all"
          ? store.createChat({
              title: "Other discussion",
              context: "projects/orders",
              select: false,
            })
          : undefined;
      useAgentStore.setState({
        size: { width, height: 600 },
        chats: [store.getChat(chat.id)!, ...(other ? [other] : [])],
      });
      mocks.pageResource = {
        kind: "project",
        name: "projects/orders",
        project: "projects/orders",
      };
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        render();
        act(() => {
          (
            document.body.querySelector(
              "[data-agent-contextual-continue]"
            ) as HTMLButtonElement
          ).click();
        });
        expect(screen.getByTestId("agent-input")).toBeInTheDocument();
        await openChatList(width);
        if (operation === "all" && width < 750) {
          act(() => store.archiveAllActiveChats());
        } else if (operation === "all") {
          await act(async () => {
            (
              document.body.querySelector(
                '[data-agent-chat-sidebar-actions] [aria-label="common.more"]'
              ) as HTMLButtonElement
            ).click();
          });
          await act(async () => {
            (
              getLayerRoot("agent").querySelector(
                "[data-agent-archive-all-chats]"
              ) as HTMLButtonElement
            ).click();
          });
        } else {
          await selectChatMenuAction(chat.id, "[data-agent-archive-chat]");
        }
        if (operation === "last" || width >= 750) {
          const confirmation = getLayerRoot("agent").querySelector(
            operation === "all"
              ? "[data-agent-archive-all-chats-confirmation]"
              : "[data-agent-archive-chat-confirmation]"
          ) as HTMLElement;
          await act(async () => {
            within(confirmation)
              .getByRole("button", { name: "common.archive" })
              .click();
          });
        }
        expect(store.getChat(chat.id)?.archived).toBe(true);
        expect(
          document.body.querySelector('[data-agent-contextual-start="project"]')
        ).toBeInTheDocument();
        expect(screen.queryByTestId("agent-input")).toBeNull();
        expect(useAgentStore.getState().chats).toHaveLength(other ? 2 : 1);
        expect(
          useAgentStore.getState().chats.every((entry) => entry.archived)
        ).toBe(true);
        expect(store.getMessages(chat.id).at(-1)?.content).toBe(
          "Earlier question"
        );
      } finally {
        unmount();
      }
    }
  );

  test.each([1200, 700, 390])(
    "still opens an explicitly selected archived conversation at %ipx",
    async (width) => {
      const store = useAgentStore.getState();
      const archived = store.createChat({
        title: "Saved archived discussion",
        context: "projects/orders",
        archived: true,
      });
      store.addMessage({
        chatId: archived.id,
        role: "user",
        content: "Saved question",
      });
      store.archiveAllActiveChats();
      useAgentStore.setState({
        size: { width, height: 600 },
        currentChatId: null,
      });
      mocks.pageResource = {
        kind: "project",
        name: "projects/orders",
        project: "projects/orders",
      };
      const count = useAgentStore.getState().chats.length;
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        render();
        await openChatList(width, true);
        const row = document.body.querySelector(
          `[data-agent-chat-row="${archived.id}"]`
        ) as HTMLElement;
        expect(row).toBeInTheDocument();
        act(() => row.querySelector<HTMLButtonElement>("button")!.click());

        expect(useAgentStore.getState().currentChatId).toBe(archived.id);
        expect(
          document.body.querySelector("[data-agent-contextual-start]")
        ).toBeNull();
        expect(screen.getByRole("status")).toHaveTextContent(
          "agent.chat-archived-notice"
        );
        expect(screen.queryByTestId("agent-input")).toBeNull();
        expect(store.getChat(archived.id)?.archived).toBe(true);
        expect(store.getMessages(archived.id).at(-1)?.content).toBe(
          "Saved question"
        );
        expect(useAgentStore.getState().chats).toHaveLength(count);
      } finally {
        unmount();
      }
    }
  );

  test("keeps the existing conversation when the visible chat group is collapsed or archived browsing is empty", async () => {
    const store = useAgentStore.getState();
    const chat = store.createChat({
      title: "Current discussion",
      context: "projects/orders",
      workspaceName: mocks.workspace.name,
    });
    store.addMessage({ chatId: chat.id, role: "user", content: "Question" });
    mocks.pageResource = {
      kind: "project",
      name: "projects/orders",
      project: "projects/orders",
    };
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    try {
      render();
      act(() => {
        (
          document.body.querySelector(
            "[data-agent-contextual-continue]"
          ) as HTMLButtonElement
        ).click();
      });
      const group = document.body.querySelector(
        '[data-agent-chat-group-toggle="projects/orders"]'
      ) as HTMLButtonElement;
      act(() => group.click());
      expect(
        document.body.querySelector(`[data-agent-chat-row="${chat.id}"]`)
      ).toBeNull();
      expect(screen.getByTestId("agent-input")).toBeInTheDocument();
      expect(
        document.body.querySelector("[data-agent-contextual-start]")
      ).toBeNull();
      await openChatList(1200, true);
      expect(
        document.body.querySelector(`[data-agent-chat-row="${chat.id}"]`)
      ).toBeNull();
      expect(useAgentStore.getState().currentChatId).toBe(chat.id);
      expect(screen.getByTestId("agent-input")).toBeInTheDocument();
      expect(
        document.body.querySelector("[data-agent-contextual-start]")
      ).toBeNull();
    } finally {
      unmount();
    }
  });
});

test("shows an empty start on general pages without discarding the previous discussion", () => {
  const store = useAgentStore.getState();
  const chat = store.createChat({ context: "projects/orders", workspaceName: mocks.workspace.name });
  store.addMessage({ chatId: chat.id, role: "user", content: "Previous discussion" });
  const { render, unmount } = renderIntoContainer(<AgentWindow />);
  try {
    render();
    const state = useAgentStore.getState();
    expect(state.currentChatId).not.toBe(chat.id);
    expect(state.getMessages()).toEqual([]);
    expect(state.getMessages(chat.id).at(-1)?.content).toBe("Previous discussion");
  } finally {
    unmount();
  }
});

describe("AgentWindow", () => {
  test.each(["console", "sql-editor"] as const)("opening %s skips SQL history import without Web Locks", async (surface) => {
    vi.stubGlobal("navigator", { locks: undefined });
    const key = storageKeyAiConversations(mocks.workspace.name, "first@example.com");
    const raw = JSON.stringify({ version: 1, conversations: [{
      id: "retained-source", name: "Original SQL history", created_ts: 10,
      instance: "instances/main", database: "orders", messageList: [],
    }] });
    localStorage.setItem(key, raw);
    const readSource = localStorage.getItem.bind(localStorage);
    const reads = vi.spyOn(localStorage, "getItem");
    const writes = vi.spyOn(localStorage, "setItem");
    const removals = vi.spyOn(localStorage, "removeItem");
    const host = surface === "sql-editor" ? sqlHost() : undefined;
    host?.update({ kind: "ready", snapshot: { version: 1, project: "projects/orders" } });
    const view = renderIntoContainer(<AgentWindow />);
    try {
      await act(async () => { view.render(); await Promise.resolve(); });
      expect(document.querySelector("[data-agent-window]")).not.toBeNull();
      expect(reads.mock.calls.filter(([name]) => name === key)).toEqual([]);
      expect(writes.mock.calls.filter(([name]) => name === key)).toEqual([]);
      expect(removals.mock.calls.filter(([name]) => name === key)).toEqual([]);
      expect(readSource(key)).toBe(raw);
      expect(useAgentStore.getState().chats.some(chat => chat.legacySqlImport?.sourceId === "retained-source")).toBe(false);
      expect(mocks.getOrFetchDatabaseByName).not.toHaveBeenCalled();
      expect(screen.queryByRole("button", { name: "common.history" })).toBeNull();
    } finally {
      view.unmount();
      host?.cleanup();
      reads.mockRestore(); writes.mockRestore(); removals.mockRestore();
    }
  });
  test("tracks the SQL slot without remounting the composer or changing floating preferences", () => {
    const store = useAgentStore.getState();
    const view = renderIntoContainer(<AgentWindow />);
    const mainColumn = document.createElement("div");
    const slot = document.createElement("div");
    const resizer = document.createElement("div");
    document.body.appendChild(mainColumn);
    mainColumn.append(resizer, slot);
    let available = 960;
    let top = 100;
    vi.spyOn(mainColumn, "getBoundingClientRect").mockImplementation(() => new DOMRect(0, 0, available, 800));
    vi.spyOn(resizer, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 8, 800));
    vi.spyOn(slot, "getBoundingClientRect").mockImplementation(() => new DOMRect(500, top, parseFloat(slot.style.width) || 0, 700));
    const notifyResize = new Set<() => void>();
    vi.stubGlobal("ResizeObserver", class {
      constructor(private callback: () => void) {}
      observe(element: HTMLElement) { if (element === mainColumn) notifyResize.add(this.callback); }
      disconnect() { notifyResize.delete(this.callback); }
    });
    let unregister = () => {};
    let unregisterReplacement = () => {};
    try {
      view.render();
      const chat = store.ensureCurrentChat(undefined, "projects/orders");
      const controller = new AbortController();
      act(() => {
        store.setDraft(chat.id, {text: "Unsent follow-up"});
        store.startChatRun(chat.id, {path: "/", title: "Orders"});
        store.setAbortController(chat.id, controller);
        store.awaitUser(chat.id, {toolCallId: "confirm", kind: "confirm", prompt: "Proceed?"});
      });
      const input = screen.getByTestId("agent-input");
      const frame = input.closest<HTMLElement>("[data-agent-window]")!;
      act(() => fireEvent.change(screen.getByRole("textbox", {name:"Mock pending answer"}), {target:{value:"My answer"}}));
      const floatSize = {...useAgentStore.getState().size};
      act(() => {
        unregister = registerAgentSqlEditorHost({ id: "editor", mainColumn, slot, resizer, paneRatio: 0.8, captureContext: () => ({kind: "pending"}) });
      });
      expect(frame.dataset.agentPresentation).toBe("sql-editor-docked");
      expect(frame.parentElement).toBe(getLayerRoot("agent"));
      expect(slot.style.width).toBe("472px");
      expect(frame).toHaveStyle({left:"500px",top:"100px",width:"472px",height:"700px"});
      expect(frame.querySelector("[data-agent-window-resize-zone]")).toBeNull();
      top = 56;
      act(() => mainColumn.dispatchEvent(new Event("scroll")));
      expect(frame.style.top).toBe("56px");
      available = 1300;
      act(() => notifyResize.forEach((listener) => listener()));
      expect(slot.style.width).toBe("640px");
      available = 959;
      act(() => notifyResize.forEach((listener) => listener()));
      expect(frame.dataset.agentPresentation).toBe("sql-editor-overlay");
      expect(slot.style.width).toBe("");
      expect(frame.style.left).toBe("");
      expect(screen.getByTestId("agent-input")).toBe(input);
      expect(screen.getByRole("textbox", {name:"Mock pending answer"})).toHaveValue("My answer");
      expect(mocks.inputUnmounted).not.toHaveBeenCalled();
      available = 1100;
      const replacement = document.createElement("div");
      mainColumn.appendChild(replacement);
      vi.spyOn(replacement, "getBoundingClientRect").mockImplementation(() =>
        new DOMRect(700, 80, parseFloat(replacement.style.width) || 0, 600));
      act(() => {
        unregisterReplacement = registerAgentSqlEditorHost({ id: "new-editor", mainColumn, slot: replacement, resizer, paneRatio: 0.3, captureContext: () => ({kind: "pending"}) });
      });
      act(unregister);
      expect(frame.dataset.agentPresentation).toBe("sql-editor-docked");
      expect(replacement.style.width).toBe("460px");
      expect(frame.style.left).toBe("700px");
      expect(slot.style.width).toBe("");
      expect(screen.getByTestId("agent-input")).toBe(input);
      expect(useAgentStore.getState().size).toEqual(floatSize);
      act(() => store.minimize());
      expect(replacement.style.width).toBe("");
      expect(mocks.inputUnmounted).toHaveBeenCalledOnce();
      act(() => store.restore());
      expect(replacement.style.width).toBe("460px");
      expect(screen.getByTestId("agent-input")).toBeVisible();
      act(unregisterReplacement);
      expect(screen.getByTestId("agent-input").closest("[data-agent-window]")).toHaveAttribute("data-agent-presentation", "floating");
      expect(replacement.style.width).toBe("");
      expect(store.getDraft(chat.id)?.text).toBe("Unsent follow-up");
      expect(useAgentStore.getState().pendingAskByChatId[chat.id]?.toolCallId).toBe("confirm");
      expect(controller.signal.aborted).toBe(false);
    } finally {
      act(unregister);
      act(unregisterReplacement);
      view.unmount();
      mainColumn.remove();
    }
  });
  test("does not offer execution recovery when the archived chat has no input handler", () => {
    const store = useAgentStore.getState();
    const chat = store.createChat({ title: "Archived question", context: mocks.workspace.name });
    store.archiveChat(chat.id);
    store.setCurrentChat(chat.id);
    const view = renderIntoContainer(<AgentWindow />);
    view.render();
    try {
      expect(screen.queryByTestId("agent-input")).toBeNull();
      expect(screen.getByTestId("agent-free-storage")).toBeDisabled();
    } finally { view.unmount(); }
  });

  test("delegates transcript storage recovery to the input handler and preserves its boolean result", async () => {
    const store = useAgentStore.getState();
    store.createChat({ title: "Current question", context: mocks.workspace.name });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();
    try {
      const recover = screen.getByTestId("agent-free-storage");
      await act(async () => recover.click());
      expect(screen.getByTestId("agent-chat")).toHaveAttribute("data-storage-recovery-result", "false");
      expect(mocks.freeSpaceAndRetryActionRef).toBeDefined();
      const recovery = vi.fn(async () => true);
      mocks.freeSpaceAndRetryActionRef!.current = recovery;
      await act(async () => recover.click());
      expect(recovery).toHaveBeenCalledOnce();
      expect(screen.getByTestId("agent-chat")).toHaveAttribute("data-storage-recovery-result", "true");
      recovery.mockResolvedValueOnce(false);
      await act(async () => recover.click());
      expect(recovery).toHaveBeenCalledTimes(2);
      expect(screen.getByTestId("agent-chat")).toHaveAttribute("data-storage-recovery-result", "false");
    } finally {
      unmount();
    }
  });

  test("preserves the input through real history reclamation and protection reacquisition", async () => {
    const held = new Set<{ name: string; mode: LockMode }>();
    const waiters = new Set<() => void>();
    let releaseCleanup!: () => void;
    const cleanup = new Promise<void>((resolve) => { releaseCleanup = resolve; });
    let enterCleanup!: () => void;
    const enteredCleanup = new Promise<void>((resolve) => { enterCleanup = resolve; });
    let pauseCleanup = true;
    const locks = {
      request: async <T,>(name: string, options: LockOptions, action: (lock: Lock | null) => T | PromiseLike<T>): Promise<T> => {
        const mode = options.mode ?? "exclusive";
        const unavailable = () => [...held].some((lock) => lock.name === name && (mode === "exclusive" || lock.mode === "exclusive"));
        await Promise.resolve();
        while (unavailable()) {
          if (options.ifAvailable) return await action(null);
          if (options.signal?.aborted) throw options.signal.reason;
          await new Promise<void>((resolve) => waiters.add(resolve));
        }
        if (options.signal?.aborted) throw options.signal.reason;
        const lock = { name, mode };
        held.add(lock);
        try {
          if (pauseCleanup && mode === "exclusive" && name.startsWith("bb-agent-chat-protection:")) {
            pauseCleanup = false;
            enterCleanup();
            await cleanup;
          }
          return await action(lock);
        } finally {
          held.delete(lock);
          for (const resolve of waiters) resolve();
          waiters.clear();
        }
      },
      query: async () => ({ held: [...held].map((lock) => ({ ...lock, clientId: "test" })), pending: [] }),
    };
    vi.stubGlobal("navigator", { locks });
    const store = useAgentStore.getState();
    store.createChat({ title: "Current question", context: mocks.workspace.name });
    await act(async () => { store.refreshChatProtection(); await store.flushRunPersistence(); });
    await waitFor(() => expect(useAgentStore.getState().chatProtectionReady).toBe(true));
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    try {
      render();
      const input = screen.getByTestId("agent-input");
      act(() => fireEvent.change(screen.getByRole("textbox", { name: "Mock pending answer" }), { target: { value: "Keep this custom answer" } }));
      const recovery = vi.fn(async () => (await store.freeAgentStorage()) && mocks.inputUnmounted.mock.calls.length === 0);
      mocks.freeSpaceAndRetryActionRef!.current = recovery;

      await act(async () => {
        screen.getByTestId("agent-free-storage").click();
        await enteredCleanup;
      });

      expect(useAgentStore.getState().chatProtectionReady).toBe(false);
      expect(screen.getByTestId("agent-input")).toBe(input);
      expect(input).not.toBeVisible();
      expect(mocks.inputUnmounted).not.toHaveBeenCalled();

      await act(async () => { releaseCleanup(); await cleanup; });
      await waitFor(() => expect(useAgentStore.getState().chatProtectionReady).toBe(true));
      await waitFor(() => expect(screen.getByTestId("agent-chat")).toHaveAttribute("data-storage-recovery-result", "true"));

      expect(screen.getByTestId("agent-input")).toBe(input);
      expect(screen.getByRole("textbox", { name: "Mock pending answer" })).toHaveValue("Keep this custom answer");
      expect(input).toBeVisible();
      expect(recovery).toHaveBeenCalledOnce();
    } finally {
      releaseCleanup();
      unmount();
      await act(async () => {
        store.releaseChatProtection();
        vi.unstubAllGlobals();
        store.refreshChatProtection();
      });
    }
  });

  test("retains an explicitly unresolved follow-up source instead of dropping provenance", () => {
    const store = useAgentStore.getState();
    const chat = store.ensureCurrentChat(undefined, "projects/orders");
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    try {
      render();
      act(() => document.body.querySelector<HTMLButtonElement>(
        '[data-testid="agent-continue-with-empty-source"]'
      )?.click());
      expect(getCurrentQueuedUserMessage()).toMatchObject({
        chatId: chat.id,
        followUpSourceId: "",
      });
    } finally {
      unmount();
    }
  });

  test.each([
    { width: 1200, action: "change" },
    { width: 390, action: "change" },
    { width: 1200, action: "reset" },
    { width: 390, action: "reset" },
  ])("keeps preferences open after $action with current page help at $width px", async ({ width, action }) => {
    vi.stubGlobal("innerWidth", width);
    useAgentStore.setState({ size: { width, height: 600 } });
    const store = useAgentStore.getState();
    store.updatePreferences({ openingBehavior: action === "reset" ? "continue" : "landing" });
    const chat = store.createChat({ context: mocks.workspace.name, workspaceName: mocks.workspace.name });
    store.setDraft(chat.id, { text: "Keep this draft" });
    store.addMessage({ chatId: chat.id, role: "user", content: "Existing discussion" });
    const onStart = vi.fn(() => true);
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    let revoke = () => {};
    try {
      render();
      act(() => { revoke = openAgentPageHelp({ page: { kind: "global-masking" }, maskingRuleEditor: true, onStart }); });
      const chatCount = useAgentStore.getState().chats.length;
      act(() => screen.getByRole("button", { name: "agent.preferences.title" }).click());

      if (action === "change") {
        act(() => screen.getByRole("radio", { name: "agent.preferences.continue-last-chat" }).click());
      } else {
        await act(async () => screen.getByRole("button", { name: "agent.preferences.reset" }).click());
        const confirmation = screen.getByRole("dialog", { name: "agent.preferences.reset-confirmation" });
        await act(async () => within(confirmation).getByRole("button", { name: "common.reset" }).click());
      }

      expect(screen.getByRole("region", { name: "agent.preferences.title" })).toBeVisible();
      expect(screen.getByRole("radio", { name: action === "change" ? "agent.preferences.continue-last-chat" : "agent.preferences.show-landing" })).toBeChecked();
      if (action === "reset") {
        expect(useAgentStore.getState().preferences).toEqual(DEFAULT_AGENT_PREFERENCES);
      }
      act(() => screen.getByRole("button", { name: "agent.preferences.back" }).click());
      expect(document.body.querySelector('[data-agent-contextual-start="global-masking"]')).toBeVisible();
      expect(useAgentStore.getState().currentChatId).toBe(chat.id);
      expect(useAgentStore.getState().chats).toHaveLength(chatCount);
      expect(store.getDraft(chat.id).text).toBe("Keep this draft");
      expect(store.getMessages(chat.id)).toHaveLength(1);
      expect(onStart).not.toHaveBeenCalled();
      expect(getCurrentQueuedUserMessage()).toBeUndefined();
    } finally {
      act(() => revoke());
      unmount();
    }
  });

  test.each(["reopen", "new help"])("dismisses preferences on %s while page help is current", (action) => {
    const store = useAgentStore.getState();
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    let revoke = () => {};
    try {
      render();
      act(() => { revoke = openAgentPageHelp({ page: { kind: "global-masking" } }); });
      act(() => screen.getByRole("button", { name: "agent.preferences.title" }).click());
      expect(screen.getByRole("region", { name: "agent.preferences.title" })).toBeVisible();

      if (action === "reopen") {
        act(() => store.toggle());
        act(() => store.open());
      } else {
        act(() => { revoke = openAgentPageHelp({ page: { kind: "semantic-types" } }); });
      }

      expect(screen.queryByRole("region", { name: "agent.preferences.title" })).toBeNull();
      expect(document.body.querySelector(`[data-agent-contextual-start="${action === "reopen" ? "global-masking" : "semantic-types"}"]`)).toBeVisible();
      expect(getCurrentQueuedUserMessage()).toBeUndefined();
    } finally {
      act(() => revoke());
      unmount();
    }
  });

  test.each([false, true])("opens editor help without submitting and dismisses only when started=%s", (started) => {
    const store = useAgentStore.getState();
    const owner = store.createChat({ context: mocks.workspace.name, workspaceName: mocks.workspace.name });
    store.addMessage({ chatId: owner.id, role: "user", content: "Existing rule discussion" });
    const onStart = vi.fn(() => started);
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    let revoke = () => {};
    try {
      render();
      const chatCount = useAgentStore.getState().chats.length;
      act(() => { revoke = openAgentPageHelp({ page: { kind: "global-masking" }, maskingRuleEditor: true, onStart }); });
      expect(document.body.querySelector('[data-agent-contextual-start="global-masking"]')).toBeInstanceOf(HTMLElement);
      const suggestions = [...document.body.querySelectorAll<HTMLButtonElement>("[data-agent-contextual-suggestion]")];
      expect(suggestions.map((button) => button.textContent)).toEqual([
        "agent.contextual-start.masking-rule-configure",
        "agent.contextual-start.masking-rule-effect",
        "agent.contextual-start.masking-rule-review",
      ]);
      expect(document.body.querySelector("[data-agent-contextual-continue]")).toBeNull();
      expect(onStart).not.toHaveBeenCalled();
      expect(useAgentStore.getState().chats).toHaveLength(chatCount);
      expect(store.getMessages(owner.id)).toHaveLength(1);
      expect(getCurrentQueuedUserMessage()).toBeUndefined();
      act(() => suggestions[0].click());
      expect(onStart).toHaveBeenCalledWith("agent.contextual-start.masking-rule-configure");
      expect(Boolean(document.body.querySelector("[data-agent-contextual-start]"))).toBe(!started);
      expect(store.getMessages(owner.id)).toHaveLength(1);
      expect(getCurrentQueuedUserMessage()).toBeUndefined();
    } finally {
      act(() => revoke());
      unmount();
    }
  });

  test("updates busy editor help starters when its source becomes ready", () => {
    let ready = false;
    const readinessListeners = new Set<() => void>();
    const onStart = vi.fn(() => true);
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    let revoke = () => {};
    try {
      render();
      act(() => { revoke = openAgentPageHelp({ page: { kind: "global-masking" }, maskingRuleEditor: true, onStart, canStart: () => ready, subscribeCanStart: (listener) => {
        readinessListeners.add(listener);
        return () => readinessListeners.delete(listener);
      } }); });
      let starter = document.body.querySelector<HTMLButtonElement>("[data-agent-contextual-suggestion]");
      expect(starter?.disabled).toBe(true);
      act(() => starter?.click());
      expect(onStart).not.toHaveBeenCalled();
      act(() => {
        ready = true;
        for (const listener of readinessListeners) listener();
      });
      starter = document.body.querySelector<HTMLButtonElement>("[data-agent-contextual-suggestion]");
      expect(starter?.disabled).toBe(false);
      ready = false;
      act(() => starter?.click());
      expect(onStart).not.toHaveBeenCalled();
      act(() => {
        for (const listener of readinessListeners) listener();
      });
      expect(starter?.disabled).toBe(true);
      expect(document.body.querySelector("[data-agent-contextual-start]")).toBeInstanceOf(HTMLElement);
    } finally {
      act(() => revoke());
      expect(readinessListeners.size).toBe(0);
      unmount();
    }
  });

  test.each(["source", "member"] as const)("does not start stale editor help after its %s changes", (change) => {
    let available = true;
    const onStart = vi.fn(() => true);
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    let revoke = () => {};
    try {
      render();
      act(() => { revoke = openAgentPageHelp({ page: { kind: "global-masking" }, maskingRuleEditor: true, onStart, isAvailable: () => available }); });
      const starter = document.body.querySelector<HTMLButtonElement>("[data-agent-contextual-suggestion]");
      if (change === "source") available = false;
      else mocks.currentUser = { name: "users/second@example.com", email: "second@example.com", workspace: mocks.workspace.name };
      act(() => starter?.click());
      expect(onStart).not.toHaveBeenCalled();
      expect(getCurrentQueuedUserMessage()).toBeUndefined();
      act(() => revoke());
      expect(document.body.querySelector("[data-agent-contextual-start]")).toBeNull();
    } finally {
      act(() => revoke());
      unmount();
    }
  });

  test("keeps explicitly opened list-page help in its captured workspace after navigation", () => {
    mocks.currentContext = mocks.workspace.name;
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    let revoke = () => {};
    try {
      render();
      const count = useAgentStore.getState().chats.length;
      act(() => { revoke = openAgentPageHelp({ page: { kind: "global-masking" } }); });
      expect(getCurrentQueuedUserMessage()).toBeUndefined();
      expect(useAgentStore.getState().chats).toHaveLength(count);
      const starter = document.body.querySelector<HTMLButtonElement>("[data-agent-contextual-suggestion]");
      expect(starter?.textContent).toBe("agent.contextual-start.masking-global-effect");
      mocks.currentContext = "projects/analytics";
      mocks.pageResource = { kind: "project", name: "projects/analytics", project: "projects/analytics" };
      act(() => starter?.click());
      expect(getCurrentQueuedUserMessage()).toMatchObject({ text: "agent.contextual-start.masking-global-effect", runMode: "read-only" });
      expect(useAgentStore.getState().chats).toHaveLength(count + 1);
      expect(useAgentStore.getState().getChat(useAgentStore.getState().currentChatId)?.context).toBe(mocks.workspace.name);
      expect(document.body.querySelector("[data-agent-contextual-start]")).toBeNull();
    } finally {
      act(() => revoke());
      unmount();
    }
  });

  test("uses the header bot icon for the minimized launcher", () => {
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    act(() => useAgentStore.getState().minimize());

    expect(
      document.body.querySelector("[data-agent-window] .lucide-bot")
    ).toBeInstanceOf(SVGElement);
    unmount();
  });

  test("shows pending feedback in the same status slot and keeps it after selecting the chat", () => {
    const store = useAgentStore.getState();
    const waiting = store.createChat({ title: "Waiting for a choice", context: "projects/orders" });
    store.awaitUser(waiting.id, { toolCallId: "ask", kind: "choose", prompt: "Which environment?", options: [{ label: "Staging", value: "staging" }] });
    const selected = store.createChat({ title: "Another chat", context: "projects/orders" });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    try {
      render();
      const row = () => document.querySelector(`[data-agent-chat-row="${waiting.id}"]`)!;
      expect(row().querySelector('[aria-label="agent.attention.needs-attention"]')).toBeInstanceOf(SVGElement);
      expect(row().querySelector('[data-agent-chat-status="attention"]')).not.toBeNull();
      expect(document.querySelector(`[data-agent-chat-row="${selected.id}"] [data-agent-chat-status="idle"]`)).not.toBeNull();
      act(() => (row().querySelector("button") as HTMLButtonElement).click());
      expect(useAgentStore.getState().currentChatId).toBe(waiting.id);
      expect(store.getPendingAsk(waiting.id)).not.toBeNull();
      expect(row().querySelector('[data-agent-chat-status="attention"]')).not.toBeNull();
      act(() => store.setChatStatus(waiting.id, "running"));
      expect(row().querySelector('[data-agent-chat-status="running"]')).not.toBeNull();
      expect(row().querySelector('[aria-label="common.running"]')).toBeInstanceOf(SVGElement);
    } finally { unmount(); }
  });

  test.each([
    ["awaiting_user", "agent.attention.needs-attention"],
    ["running", "common.running"],
  ] as const)(
    "shows the %s status tooltip when the chat button receives focus",
    async (status, label) => {
      const store = useAgentStore.getState();
      const chat = store.createChat({
        title: "Status chat",
        context: "projects/orders",
      });
      if (status === "awaiting_user") {
        store.awaitUser(chat.id, {
          toolCallId: "ask",
          kind: "input",
          prompt: "Which environment?",
        });
      } else {
        store.setChatStatus(chat.id, status);
      }
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        render();
        const row = document.querySelector<HTMLElement>(
          `[data-agent-chat-row="${chat.id}"]`
        )!;
        const button = within(row).getByRole("button", {
          name: (name) => name.startsWith(label) && name.endsWith("Status chat"),
        });
        const matches = button.matches.bind(button);
        vi.spyOn(button, "matches").mockImplementation(
          (selector) => selector === ":focus-visible" || matches(selector)
        );
        await act(async () => button.focus());
        expect(button).toHaveFocus();
        const tooltip = await screen.findByText(label);
        expect(tooltip).toHaveAttribute("data-agent-tooltip-content");
      } finally {
        unmount();
      }
    }
  );

  test("opens the exact waiting chat from its minimized preview without answering it", async () => {
    const store = useAgentStore.getState();
    const waiting = store.createChat({ title: "Waiting chat", context: "projects/orders" });
    store.awaitUser(waiting.id, { toolCallId: "ask", kind: "input", prompt: "Which environment?" });
    const selected = store.createChat({ title: "Selected chat", context: "projects/orders" });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    try {
      render();
      act(() => store.minimize());
      await waitFor(() => expect(document.querySelector("[data-agent-attention-preview]")).not.toBeNull());
      expect(useAgentStore.getState().currentChatId).toBe(selected.id);
      const preview = document.querySelector("[data-agent-attention-preview]")!;
      expect(preview.textContent).toContain("Which environment?");
      act(() => (within(preview as HTMLElement).getByRole("button", { name: /Waiting chat/ })).click());
      expect(useAgentStore.getState().minimized).toBe(false);
      expect(useAgentStore.getState().currentChatId).toBe(waiting.id);
      expect(store.getPendingAsk(waiting.id)?.toolCallId).toBe("ask");
      expect(store.getMessages(waiting.id)).toEqual([]);
    } finally { unmount(); }
  });

  test.each([1000, 2000])(
    "uses the existing token-limit wording in the minimized preview with a %i token budget",
    async (limit) => {
      const store = useAgentStore.getState();
      const chat = store.createChat({ title: "Paused run", context: "projects/orders" });
      const message = store.addMessage({
        chatId: chat.id,
        role: "user",
        content: "Review database access",
        metadata: { runId: "run-1" },
      })!;
      useAgentStore.setState({
        chats: [{
          ...chat,
          status: "paused",
          runId: "run-1",
          runBudget: { version: 1, runId: "run-1", limit, totalTokensUsed: 1000, hasUnreportedUsage: false, providerAttemptCount: 1, revision: 1 },
          runCheckpoint: {
            version: 1,
            runId: "run-1",
            suspension: "token-limit",
            rootUserMessageId: message.id,
            throughMessageId: message.id,
            bindings: { page: { path: "/projects/orders", title: "Order service" }, context: "projects/orders", references: [], runMode: "read-only" },
            maskingSections: [],
            phase: "working",
            startupComplete: true,
          },
        }],
      });
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        render();
        act(() => store.minimize());
        const preview = await screen.findByRole("region", { name: "agent.attention.needs-input" });
        expect(within(preview).getByText("agent.token-budget.paused")).toBeVisible();
      } finally { unmount(); }
    }
  );

  test("does not label an empty pending question as a token-limit pause", async () => {
    const store = useAgentStore.getState();
    const chat = store.createChat({ title: "Empty question", context: "projects/orders" });
    store.awaitUser(chat.id, { toolCallId: "ask", kind: "input", prompt: "" });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    try {
      render();
      act(() => store.minimize());
      const preview = await screen.findByRole("region", { name: "agent.attention.needs-input" });
      expect(within(preview).getByRole("button", { name: "Empty question" })).toBeVisible();
      expect(within(preview).queryByText("agent.token-budget.paused")).toBeNull();
    } finally { unmount(); }
  });

  test.each(["landing", "continue"] as const)(
    "honors a preview selection before the new member's first open with the %s preference",
    async (openingBehavior) => {
      mocks.pageResource = {
        kind: "project",
        name: "projects/orders",
        project: "projects/orders",
      };
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        render();
        act(() => useAgentStore.getState().minimize());
        mocks.currentUser = {
          name: "users/second@example.com",
          email: "second@example.com",
          workspace: mocks.workspace.name,
        };
        render();
        const store = useAgentStore.getState();
        expect(store.userEmail).toBe(mocks.currentUser.email);
        expect(store.minimized).toBe(true);
        let waitingId = "";
        act(() => {
          store.updatePreferences({ openingBehavior });
          store.createChat({
            title: "Current page chat",
            context: "projects/orders",
            workspaceName: mocks.workspace.name,
          });
          const waiting = store.createChat({
            title: "Waiting chat",
            context: "projects/analytics",
            workspaceName: mocks.workspace.name,
            select: false,
          });
          store.awaitUser(waiting.id, {
            toolCallId: "ask",
            kind: "input",
            prompt: "Which environment?",
          });
          waitingId = waiting.id;
        });
        const preview = await screen.findByRole("region", {
          name: "agent.attention.needs-input",
        });
        act(() =>
          within(preview).getByRole("button", { name: /Waiting chat/ }).click()
        );
        expect(useAgentStore.getState().currentChatId).toBe(waitingId);
        expect(document.querySelector("[data-agent-contextual-start]")).toBeNull();
        expect(store.getPendingAsk(waitingId)?.toolCallId).toBe("ask");
      } finally {
        unmount();
      }
    }
  );

  test("does not show a waiting-chat preview when closed and does not expose protected request details", async () => {
    const store = useAgentStore.getState();
    const waiting = store.createChat({ title: "Review a change", context: "projects/orders" });
    store.awaitUser(waiting.id, { toolCallId: "permission", kind: "confirm", prompt: "UPDATE private_table SET secret_value = 1", apiPermission: { actionId: "one-time", operationId: "UpdateProject" } });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    try {
      render();
      act(() => store.minimize());
      await waitFor(() => expect(document.querySelector("[data-agent-attention-preview]")).not.toBeNull());
      const preview = document.querySelector("[data-agent-attention-preview]")!;
      expect(preview.textContent).toContain("agent.attention.review-request");
      expect(preview.textContent).not.toContain("secret_value");
      act(() => { store.open(); store.toggle(); });
      expect(useAgentStore.getState().visible).toBe(false);
      expect(document.querySelector("[data-agent-attention-preview]")).toBeNull();
      expect(store.getPendingAsk(waiting.id)).not.toBeNull();
    } finally { unmount(); }
  });

  test.each([
    { width: 1600, height: 1000, footerHeight: 72 },
    { width: 390, height: 844, footerHeight: 120 },
  ])(
    "keeps the minimized launcher above the sticky action footer at $width px",
    ({ width, height, footerHeight }) => {
      vi.stubGlobal("innerWidth", width);
      vi.stubGlobal("innerHeight", height);
      const footer = document.createElement("footer");
      footer.dataset.slot = "sticky-action-footer";
      document.body.appendChild(footer);
      const rectSpy = vi
        .spyOn(Element.prototype, "getBoundingClientRect")
        .mockImplementation(function (this: Element) {
          if (this === footer) {
            return new DOMRect(0, height - footerHeight, width, footerHeight);
          }
          if (
            this instanceof HTMLButtonElement &&
            this.hasAttribute("data-agent-window")
          ) {
            const bottom = Number.parseFloat(this.style.bottom) || 16;
            return new DOMRect(width - 56, height - bottom - 40, 40, 40);
          }
          return new DOMRect();
        });
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        render();
        act(() => useAgentStore.getState().minimize());
        const launcher = document.body.querySelector<HTMLButtonElement>(
          "button[data-agent-window]"
        );
        expect(launcher).toBeInstanceOf(HTMLButtonElement);
        expect(launcher?.parentElement).toBe(getLayerRoot("agent"));
        expect(launcher!.getBoundingClientRect().bottom).toBeLessThanOrEqual(
          height - footerHeight - 16
        );
      } finally {
        unmount();
        rectSpy.mockRestore();
        footer.remove();
      }
    }
  );

  test("opens the selected chat from the minimized Agent button", () => {
    const store = useAgentStore.getState();
    const chatId = store.currentChatId;
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    try {
      render();
      act(() => store.minimize());
      const launcher = document.body.querySelector(
        'button[data-agent-window][aria-label="agent.self"]'
      ) as HTMLButtonElement;
      expect(launcher).toBeInstanceOf(HTMLButtonElement);
      act(() => launcher.click());

      expect(useAgentStore.getState().visible).toBe(true);
      expect(useAgentStore.getState().minimized).toBe(false);
      expect(useAgentStore.getState().currentChatId).toBe(chatId);
      expect(document.body.querySelector('[data-testid="agent-input"]')).toBeInstanceOf(HTMLElement);
    } finally {
      unmount();
    }
  });

  test.each([
    { width: 1600, height: 1000 },
    { width: 390, height: 844 },
  ])(
    "remembers the dragged launcher position across reopening and minimizing at $width px",
    ({ width, height }) => {
      vi.stubGlobal("innerWidth", width);
      vi.stubGlobal("innerHeight", height);
      const rectSpy = vi
        .spyOn(Element.prototype, "getBoundingClientRect")
        .mockImplementation(function (this: Element) {
          if (
            this instanceof HTMLButtonElement &&
            this.hasAttribute("data-agent-window")
          ) {
            const right = Number.parseFloat(this.style.right) || 16;
            const bottom = Number.parseFloat(this.style.bottom) || 16;
            return new DOMRect(
              window.innerWidth - right - 40,
              window.innerHeight - bottom - 40,
              40,
              40
            );
          }
          return new DOMRect();
        });
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      const getLauncher = () =>
        document.body.querySelector<HTMLButtonElement>(
          "button[data-agent-window]"
        )!;
      try {
        render();
        act(() => useAgentStore.getState().minimize());
        const launcher = getLauncher();
        launcher.setPointerCapture = vi.fn();
        launcher.releasePointerCapture = vi.fn();
        const pointer = (type: string, x: number, y: number) => {
          const event = new MouseEvent(type, {
            bubbles: true,
            button: 0,
            clientX: x,
            clientY: y,
          });
          Object.defineProperties(event, {
            pointerId: { value: 1 },
            isPrimary: { value: true },
          });
          act(() => launcher.dispatchEvent(event));
        };
        pointer("pointerdown", width - 36, height - 36);
        pointer("pointermove", width - 136, height - 136);
        pointer("pointerup", width - 136, height - 136);
        expect(launcher.style.right).toBe("116px");
        expect(launcher.style.bottom).toBe("116px");

        for (let i = 0; i < 2; i++) {
          act(() => getLauncher().click());
          const chatWindow = document.body.querySelector<HTMLElement>(
            "div[data-agent-window]"
          )!;
          if(width===390){
            expect(chatWindow.style.width).toBe("390px");
            expect(chatWindow.style.height).toBe("844px");
          }else{
            expect(chatWindow.style.right).toBe("16px");
            expect(chatWindow.style.bottom).toBe("16px");
          }
          act(() => useAgentStore.getState().minimize());
          expect(getLauncher().style.right).toBe("116px");
          expect(getLauncher().style.bottom).toBe("116px");
        }
      } finally {
        unmount();
        rectSpy.mockRestore();
      }
    }
  );

  test("hides the Agent window while the authenticated member is unavailable", () => {
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();
    expect(document.body.querySelector("[data-agent-window]")).toBeInstanceOf(
      HTMLElement
    );

    mocks.currentUser = undefined;
    render();
    expect(document.body.querySelector("[data-agent-window]")).toBeNull();
    expect(useAgentStore.getState().workspaceName).toBeNull();
    unmount();
  });

  test("switches visible chats when another member signs in to the same workspace", () => {
    const store = useAgentStore.getState();
    const firstChatId = store.currentChatId!;
    store.addMessage({
      chatId: firstChatId,
      role: "user",
      content: "Private first-member question",
    });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    mocks.currentUser = {
      name: "users/second@example.com",
      email: "second@example.com",
      workspace: mocks.workspace.name,
    };
    render();
    expect(useAgentStore.getState().userEmail).toBe("second@example.com");
    expect(useAgentStore.getState().getChat(firstChatId)).toBeNull();
    expect(document.body.querySelector("[data-agent-window]")).toBeInstanceOf(
      HTMLElement
    );
    unmount();
  });

  test("shows a chat queued from the page composer instead of the contextual start", () => {
    const store = useAgentStore.getState();
    const page = { path: "/projects/orders", title: "Order service" };
    const chat = store.selectOrCreateChatForContext(
      "projects/orders",
      page,
      mocks.workspace.name
    );
    expect(chat).not.toBeNull();
    mocks.pageResource = {
      kind: "project",
      name: "projects/orders",
      project: "projects/orders",
    };
    useAgentStore.setState({ visible: false });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    act(() => {
      store.queueUserMessage({
        chatId: chat!.id,
        text: "What should I do next?",
        page,
      });
      store.open();
    });

    expect(document.body.querySelector("[data-agent-contextual-start]")).toBeNull();
    expect(document.body.querySelector('[data-testid="agent-chat"]')).toBeInstanceOf(HTMLElement);
    expect(document.body.querySelector('[data-testid="agent-input"]')).toBeInstanceOf(HTMLElement);
    expect(useAgentStore.getState().currentChatId).toBe(chat!.id);
    unmount();
  });

  test("keeps the new member's selected chat after switching members while open", () => {
    mocks.pageResource = { kind: "project", name: "projects/orders", project: "projects/orders" };
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    try {
      render();
      mocks.currentUser = {
        name: "users/second@example.com",
        email: "second@example.com",
        workspace: mocks.workspace.name,
      };
      render();
      let chatId = "";
      act(() => {
        const store = useAgentStore.getState();
        const chat = store.createChat({ context: "projects/analytics", workspaceName: mocks.workspace.name });
        chatId = chat.id;
        store.addMessage({ chatId, role: "user", content: "Second member's question" });
      });
      expect(useAgentStore.getState().preferences.historyVisible).toBeUndefined();
      if(!document.querySelector("[data-agent-chat-sidebar]")){
        act(() => screen.getByRole("button",{name:"agent.chat-list-label"}).click());
      }
      act(() => {
        (document.body.querySelector(`[data-agent-chat-row="${chatId}"] button`) as HTMLButtonElement).click();
      });
      act(() => useAgentStore.getState().toggle());
      act(() => useAgentStore.getState().open());

      expect(useAgentStore.getState().userEmail).toBe("second@example.com");
      expect(useAgentStore.getState().currentChatId).toBe(chatId);
      expect(document.body.querySelector("[data-agent-contextual-start]")).toBeNull();
      expect(document.body.querySelector('[data-testid="agent-input"]')).toBeInstanceOf(HTMLElement);
    } finally {
      unmount();
    }
  });

  test.each([
    { width: 1200, action: "close" },
    { width: 700, action: "close" },
    { width: 390, action: "close" },
    { width: 1200, action: "minimize" },
    { width: 700, action: "minimize" },
    { width: 390, action: "minimize" },
  ])("keeps the selected conversation after $action at $width px", ({ width, action }) => {
    const store = useAgentStore.getState();
    const chat = store.createChat({
      context: "projects/orders",
      workspaceName: mocks.workspace.name,
    });
    store.addMessage({ chatId: chat.id, role: "user", content: "Earlier question" });
    store.setDraft(chat.id, { text: "Unsent follow-up" });
    useAgentStore.setState({ size: { width, height: 450 } });
    mocks.pageResource = {
      kind: "project",
      name: "projects/orders",
      project: "projects/orders",
    };
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    try {
      render();
      act(() => {
        (document.body.querySelector("[data-agent-contextual-continue]") as HTMLButtonElement).click();
      });
      const before = store.getChat(chat.id);
      act(() => {
        if (action === "close") store.toggle();
        else store.minimize();
      });
      mocks.currentContext = "projects/analytics";
      mocks.pageResource = {
        kind: "project",
        name: "projects/analytics",
        project: "projects/analytics",
      };
      act(() => {
        if (action === "close") store.open();
        else store.restore();
      });

      expect(document.body.querySelector("[data-agent-contextual-start]")).toBeNull();
      expect(document.body.querySelector('[data-testid="agent-input"]')).toBeInstanceOf(HTMLElement);
      expect(useAgentStore.getState().currentChatId).toBe(chat.id);
      expect(store.getChat(chat.id)).toEqual(before);
      expect(store.getDraft(chat.id).text).toBe("Unsent follow-up");
      if (width === 390) {
        expect(document.body.querySelector("[data-agent-mobile-conversation]")).toBeInstanceOf(HTMLElement);
      }
    } finally {
      unmount();
    }
  });

  test.each([1200, 700, 390])("opens the contextual landing for a new empty chat at %ipx", (width) => {
    const store = useAgentStore.getState();
    const previous = store.createChat({ context: "projects/orders", workspaceName: mocks.workspace.name });
    store.addMessage({ chatId: previous.id, role: "user", content: "Earlier question" });
    const chatCount = useAgentStore.getState().chats.length;
    useAgentStore.setState({ size: { width, height: 450 } });
    mocks.pageResource = { kind: "project", name: "projects/orders", project: "projects/orders" };
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    try {
      render();
      act(() => {
        (document.body.querySelector("[data-agent-contextual-continue]") as HTMLButtonElement).click();
      });
      if (width === 390) {
        act(() => {
          (document.body.querySelector('[aria-label="agent.chat-list-label"]') as HTMLButtonElement).click();
        });
      }
      act(() => {
        (document.body.querySelector('[aria-label="agent.new-chat"]') as HTMLButtonElement).click();
      });

      const chatId = useAgentStore.getState().currentChatId!;
      expect(chatId).not.toBe(previous.id);
      expect(store.getMessages(chatId)).toEqual([]);
      expect(document.body.querySelector('[data-agent-contextual-start="project"]')).toBeInstanceOf(HTMLElement);
      expect(document.body.querySelector('[data-testid="agent-input"]')).toBeNull();
      expect(useAgentStore.getState().chats).toHaveLength(chatCount);
      act(() => {
        (document.body.querySelector('[data-agent-contextual-suggestion]') as HTMLButtonElement).click();
      });
      expect(useAgentStore.getState().chats).toHaveLength(chatCount + 1);
      expect(store.getChat(useAgentStore.getState().currentChatId)?.context).toBe("projects/orders");
      expect(getCurrentQueuedUserMessage()?.chatId).toBe(useAgentStore.getState().currentChatId);
    } finally {
      unmount();
    }
  });

  test("shows the project start view first without replacing the selected draft", () => {
    const store = useAgentStore.getState();
    const existing = store.createChat({ context: "projects/analytics" });
    store.setDraft(existing.id, { text: "Unfinished analytics question" });
    const count = useAgentStore.getState().chats.length;
    mocks.pageResource = {
      kind: "project",
      name: "projects/orders",
      project: "projects/orders",
    };

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    expect(document.body.querySelector('[data-agent-contextual-start="project"]')).toBeInstanceOf(HTMLElement);
    expect(document.body.querySelector('[data-testid="agent-input"]')).toBeNull();
    expect(useAgentStore.getState().currentChatId).toBe(existing.id);
    expect(useAgentStore.getState().chats).toHaveLength(count);
    expect(store.getDraft(existing.id).text).toBe("Unfinished analytics question");
    expect(
      document.body.querySelector(
        `[data-agent-chat-row="${existing.id}"] [aria-current]`
      )
    ).toBeNull();

    act(() => {
      (document.body.querySelector('[data-agent-contextual-suggestion]') as HTMLButtonElement).click();
    });
    const next = store.getChat(useAgentStore.getState().currentChatId);
    expect(next?.id).not.toBe(existing.id);
    expect(next?.context).toBe("projects/orders");
    expect(store.getDraft(next?.id).text).toBe("");
    expect(getCurrentQueuedUserMessage()).toMatchObject({
      chatId: next?.id,
      text: "agent.landing-starters.project-next",
      runMode: "read-only",
    });
    expect(store.getDraft(existing.id).text).toBe("Unfinished analytics question");
    expect(document.body.querySelector('[data-testid="agent-input"]')).toBeInstanceOf(HTMLElement);
    unmount();
  });

  describe("custom contextual questions", () => {
    const getPrompt = () =>
      screen.getByRole<HTMLTextAreaElement>("textbox", {
        name: "agent.input-placeholder",
      });
    const typePrompt = (text: string) =>
      fireEvent.change(getPrompt(), { target: { value: text } });
    const submitPrompt = () =>
      fireEvent.click(screen.getByRole("button", { name: "agent.send" }));

    beforeEach(() => {
      mocks.pageResource = {
        kind: "project",
        name: "projects/orders",
        project: "projects/orders",
      };
    });

    test.each([1200, 700, 390])("reuses the startup chat for the first contextual message at %ipx", async (width) => {
      vi.stubGlobal("innerWidth", width);
      useAgentStore.setState({ size: { width, height: 600 } });
      const initialChatId = useAgentStore.getState().currentChatId!;
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        render();
        typePrompt("Explain this project's databases");
        submitPrompt();

        const store = useAgentStore.getState();
        expect(store.currentChatId).toBe(initialChatId);
        expect(store.chats).toHaveLength(1);
        expect(store.getChat(initialChatId)).toMatchObject({
          context: "projects/orders",
          workspaceName: "workspaces/acme",
          page: { path: expect.any(String), title: document.title },
        });
        expect(getCurrentQueuedUserMessage()).toMatchObject({
          chatId: initialChatId,
          text: "Explain this project's databases",
          runMode: "default",
        });
        await openChatList(width);
        expect(document.querySelector('[data-agent-chat-group="unscoped"]')).toBeNull();
      } finally {
        unmount();
      }
    });

    test("reuses the startup chat for the first contextual starter", () => {
      const initialChatId = useAgentStore.getState().currentChatId!;
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        render();
        act(() => document.querySelector<HTMLButtonElement>("[data-agent-contextual-suggestion]")!.click());
        expect(useAgentStore.getState().currentChatId).toBe(initialChatId);
        expect(useAgentStore.getState().chats).toHaveLength(1);
        expect(getCurrentQueuedUserMessage()).toMatchObject({ chatId: initialChatId, runMode: "read-only" });
        expect(document.querySelector('[data-agent-chat-group="unscoped"]')).toBeNull();
      } finally {
        unmount();
      }
    });

    test.each(["title", "context", "page", "history", "text-draft", "project-draft", "resource-draft", "remote-run", "interrupted", "diagnostic"])(
      "preserves a selected unscoped chat with %s when starting a contextual message",
      (state) => {
        const store = useAgentStore.getState();
        const initialChatId = store.currentChatId!;
        if (state === "title") store.renameChat(initialChatId, "Keep this chat");
        if (state === "context") store.selectChatContext("projects/analytics", undefined, mocks.workspace.name);
        if (state === "page") store.ensureCurrentChat({ path: "/landing", title: "Workspace" });
        if (state === "history") store.addMessage({ chatId: initialChatId, role: "user", content: "Earlier question" });
        if (state === "text-draft") store.setDraft(initialChatId, { text: "Unsent question" });
        if (state === "project-draft") store.setDraft(initialChatId, { text: "", project: { name: "projects/analytics", title: "Analytics" } });
        if (state === "resource-draft") store.setDraft(initialChatId, { text: "", resource: { kind: "project", name: "projects/analytics", project: "projects/analytics", label: "Analytics" } });
        if (state === "remote-run") useAgentStore.setState({ remoteBusyChatIds: { [initialChatId]: true } });
        if (state === "interrupted" || state === "diagnostic") useAgentStore.setState({
          chats: useAgentStore.getState().chats.map((chat) => ({ ...chat,
            ...(state === "interrupted" ? { interrupted: true } : { capability: { kind: "diagnostic" as const, resource: { kind: "plan" as const, name: "projects/orders/plans/7", project: "projects/orders", label: "Plan" } } }),
          })),
        });
        const original = store.getChat(initialChatId);
        const messages = store.getMessages(initialChatId);
        const draft = store.getDraft(initialChatId);
        const count = useAgentStore.getState().chats.length;
        const { render, unmount } = renderIntoContainer(<AgentWindow />);
        try {
          render();
          typePrompt("Explain this project");
          submitPrompt();

          expect(useAgentStore.getState().currentChatId).not.toBe(initialChatId);
          expect(useAgentStore.getState().chats).toHaveLength(count + 1);
          expect(store.getChat(initialChatId)).toEqual(original);
          expect(store.getMessages(initialChatId)).toEqual(messages);
          expect(store.getDraft(initialChatId)).toEqual(draft);
          expect(getCurrentQueuedUserMessage()?.text).toBe("Explain this project");
        } finally {
          unmount();
        }
      }
    );

    test.each([
      { kind: "project", name: "projects/orders", label: "Orders", category: "project" },
      { kind: "plan", name: "projects/orders/plans/42", label: "Review schema (#42)", category: "plan" },
    ] as const)("retains a picked $kind through preferences and minimize, then binds it to a new chat", async ({ kind, name, label, category }) => {
      const store = useAgentStore.getState();
      const previous = store.createChat({ context: "projects/orders", workspaceName: mocks.workspace.name });
      store.addMessage({ chatId: previous.id, role: "user", content: "Earlier question" });
      store.setDraft(previous.id, { text: "Unsent earlier follow-up" });
      const originalChat = store.getChat(previous.id);
      const originalMessages = store.getMessages(previous.id);
      const originalDraft = store.getDraft(previous.id);
      const count = useAgentStore.getState().chats.length;
      mocks.searchAgentProjects.mockResolvedValue({ items: [{ name: "projects/orders", title: "Orders" }], nextPageToken: "" });
      mocks.searchAgentPlans.mockResolvedValue({ items: [{ name: "projects/orders/plans/42", title: "Review schema", state: State.ACTIVE }], nextPageToken: "" });
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        render();
        typePrompt("Explain @");
        const categoryButton = document.querySelector<HTMLButtonElement>(`[data-agent-resource-category="${category}"]`);
        expect(categoryButton).toBeInstanceOf(HTMLButtonElement);
        await act(async () => { categoryButton!.click(); await Promise.resolve(); });
        const resourceButton = document.querySelector<HTMLButtonElement>(`[data-agent-resource-${kind}="${name}"]`);
        expect(resourceButton).toBeInstanceOf(HTMLButtonElement);
        await act(async () => { resourceButton!.click(); await Promise.resolve(); });
        expect(getPrompt()).toHaveValue(`Explain @${label} `);
        expect(document.querySelector("[data-agent-inline-mention]")?.textContent).toBe(`@${label}`);

        fireEvent.click(screen.getByRole("button", { name: "agent.preferences.title" }));
        fireEvent.click(screen.getByRole("button", { name: "agent.preferences.back" }));
        act(() => store.minimize());
        act(() => store.restore());
        expect(getPrompt()).toHaveValue(`Explain @${label} `);
        expect(document.querySelector("[data-agent-inline-mention]")?.textContent).toBe(`@${label}`);
        expect(useAgentStore.getState().currentChatId).toBe(previous.id);
        expect(store.getChat(previous.id)).toEqual(originalChat);
        expect(store.getMessages(previous.id)).toEqual(originalMessages);
        expect(store.getDraft(previous.id)).toEqual(originalDraft);
        expect(useAgentStore.getState().chats).toHaveLength(count);
        expect(useAgentStore.getState().queuedUserMessagesByChatId).toEqual({});

        submitPrompt();
        const next = store.getChat(useAgentStore.getState().currentChatId);
        expect(next?.id).not.toBe(previous.id);
        expect(next).toMatchObject({ context: "projects/orders", workspaceName: mocks.workspace.name });
        expect(useAgentStore.getState().chats).toHaveLength(count + 1);
        expect(getCurrentQueuedUserMessage()).toMatchObject({
          chatId: next?.id,
          text: `Explain @${label}`,
          runMode: "default",
          resourceReference: { kind, name, project: "projects/orders", label },
        });
        expect(store.getChat(previous.id)).toEqual(originalChat);
        expect(store.getMessages(previous.id)).toEqual(originalMessages);
        expect(store.getDraft(previous.id)).toEqual(originalDraft);
      } finally {
        unmount();
      }
    });

    test.each([1200, 700, 390])("disables landing context switching at %ipx without changing chats or drafts", (width) => {
      vi.stubGlobal("innerWidth", width);
      useAgentStore.setState({ size: { width, height: 600 } });
      const store = useAgentStore.getState();
      const orders = store.createChat({ context: "projects/orders", workspaceName: mocks.workspace.name });
      store.setDraft(orders.id, { text: "Earlier orders draft" });
      const analytics = store.createChat({ context: "projects/analytics", workspaceName: mocks.workspace.name });
      store.setDraft(analytics.id, { text: "Earlier analytics draft" });
      const originalChats = [...useAgentStore.getState().chats];
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        render();
        typePrompt("Investigate the latest failures");
        const trigger = document.querySelector<HTMLButtonElement>("[data-agent-context-trigger]")!;
        expect(trigger).toHaveTextContent("Order service");
        expect(trigger).toBeDisabled();
        fireEvent.click(trigger);
        fireEvent.keyDown(trigger, { key: "Enter" });
        expect(document.querySelector("[data-agent-context-options]")).toBeNull();
        expect(getPrompt()).toHaveValue("Investigate the latest failures");
        expect(useAgentStore.getState().currentChatId).toBe(analytics.id);
        expect(useAgentStore.getState().chats).toHaveLength(originalChats.length);
        expect(originalChats.map((chat) => store.getChat(chat.id))).toEqual(originalChats);
        expect(store.getDraft(orders.id).text).toBe("Earlier orders draft");
        expect(store.getDraft(analytics.id).text).toBe("Earlier analytics draft");
        expect(useAgentStore.getState().queuedUserMessagesByChatId).toEqual({});
        expect(document.querySelector("[data-agent-contextual-start]")).not.toBeNull();
      } finally {
        unmount();
      }
    });

    test("shows a new chat's zero token usage instead of the previous chat's usage", () => {
      const store = useAgentStore.getState();
      const previous = store.createChat({ context: "projects/orders", workspaceName: mocks.workspace.name });
      useAgentStore.setState((state) => ({ chats: state.chats.map((chat) => chat.id === previous.id ? { ...chat, totalTokensUsed: 1234 } : chat) }));
      mocks.useTranslation.mockReturnValue({
        t: (key: string, values?: Record<string, unknown>) => key === "agent.chat-total-tokens" ? `Chat tokens: ${values?.count}` : key,
        i18n: { language: "en-US" },
      });
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        render();
        const footer = document.querySelector<HTMLElement>("[data-agent-contextual-input] [data-agent-input-footer]")!;
        expect(footer?.textContent).toContain("Order service");
        expect(within(footer).getByRole("button", { name: "Chat tokens: 0" })).toHaveTextContent("0");
        expect(within(footer).queryByRole("button", { name: "Chat tokens: 1,234" })).toBeNull();
        expect(store.getChat(previous.id)?.totalTokensUsed).toBe(1234);
      } finally {
        unmount();
      }
    });

    test("does not offer resource picking or context switching to a prompt-only page-help owner", () => {
      const onStart = vi.fn(() => false);
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      let revoke = () => {};
      try {
        render();
        act(() => { revoke = openAgentPageHelp({ page: { kind: "global-masking" }, onStart }); });
        const count = useAgentStore.getState().chats.length;
        typePrompt("Explain @");
        expect(document.querySelector("[data-agent-resource-picker]")).toBeNull();
        expect(document.querySelector<HTMLButtonElement>("[data-agent-context-trigger]")).toBeDisabled();
        submitPrompt();
        expect(onStart).toHaveBeenCalledWith("Explain @");
        expect(getPrompt()).toHaveValue("Explain @");
        expect(useAgentStore.getState().chats).toHaveLength(count);
        expect(useAgentStore.getState().queuedUserMessagesByChatId).toEqual({});
      } finally {
        act(() => revoke());
        unmount();
      }
    });

    test.each([1200, 700, 390])(
      "starts a custom contextual question in a new captured project chat at %ipx",
      (width) => {
        vi.stubGlobal("innerWidth", width);
        useAgentStore.setState({ size: { width, height: 600 } });
        const store = useAgentStore.getState();
        const previous = store.createChat({
          context: "projects/orders",
          workspaceName: mocks.workspace.name,
        });
        store.addMessage({ chatId: previous.id, role: "user", content: "Previous question" });
        store.setDraft(previous.id, { text: "Unsent follow-up" });
        const originalChat = store.getChat(previous.id);
        const originalMessages = store.getMessages(previous.id);
        const count = useAgentStore.getState().chats.length;
        const { render, unmount } = renderIntoContainer(<AgentWindow />);
        try {
          render();
          expect(getPrompt()).toBeVisible();
          typePrompt("  Explain the slow queries  ");

          expect(useAgentStore.getState().chats).toHaveLength(count);
          expect(useAgentStore.getState().currentChatId).toBe(previous.id);
          expect(store.getChat(previous.id)).toEqual(originalChat);
          expect(store.getMessages(previous.id)).toEqual(originalMessages);
          expect(store.getDraft(previous.id).text).toBe("Unsent follow-up");
          expect(useAgentStore.getState().queuedUserMessagesByChatId).toEqual({});

          mocks.currentContext = "projects/analytics";
          submitPrompt();

          const next = store.getChat(useAgentStore.getState().currentChatId);
          expect(next?.id).not.toBe(previous.id);
          expect(next).toMatchObject({ context: "projects/orders", workspaceName: mocks.workspace.name });
          expect(useAgentStore.getState().chats).toHaveLength(count + 1);
          expect(getCurrentQueuedUserMessage()).toMatchObject({
            chatId: next?.id,
            text: "Explain the slow queries",
            runMode: "default",
            page: { path: expect.any(String), title: document.title },
          });
          expect(getCurrentQueuedUserMessage()).not.toHaveProperty("starterId");
          expect(store.getChat(previous.id)).toEqual(originalChat);
          expect(store.getMessages(previous.id)).toEqual(originalMessages);
          expect(store.getDraft(previous.id).text).toBe("Unsent follow-up");
          expect(document.body.querySelector("[data-agent-contextual-start]")).toBeNull();
        } finally {
          unmount();
        }
      }
    );

    test("keeps a custom contextual draft through preferences and minimize", () => {
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        render();
        typePrompt("Keep this unsent contextual question");
        const count = useAgentStore.getState().chats.length;
        fireEvent.click(screen.getByRole("button", { name: "agent.preferences.title" }));
        fireEvent.click(screen.getByRole("button", { name: "agent.preferences.back" }));
        expect(getPrompt()).toHaveValue("Keep this unsent contextual question");

        act(() => useAgentStore.getState().minimize());
        act(() => useAgentStore.getState().restore());
        expect(getPrompt()).toBeVisible();
        expect(getPrompt()).toHaveValue("Keep this unsent contextual question");
        expect(useAgentStore.getState().chats).toHaveLength(count);
        expect(useAgentStore.getState().queuedUserMessagesByChatId).toEqual({});
      } finally {
        unmount();
      }
    });

    test("clears a custom contextual draft when a new help request opens", () => {
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      let revoke = () => {};
      try {
        render();
        typePrompt("Unsent project question");
        act(() => { revoke = openAgentPageHelp({ page: { kind: "global-masking" } }); });
        expect(getPrompt()).toHaveValue("");
        typePrompt("Unsent masking question");
        act(() => { revoke = openAgentPageHelp({ page: { kind: "semantic-types" } }); });
        expect(getPrompt()).toHaveValue("");
        expect(document.body.querySelector('[data-agent-contextual-start="semantic-types"]')).toBeVisible();
        expect(useAgentStore.getState().queuedUserMessagesByChatId).toEqual({});
      } finally {
        act(() => revoke());
        unmount();
      }
    });

    test("sends a custom contextual Plan question with its exact bound reference", async () => {
      mocks.pageResource = {
        kind: "plan",
        name: "projects/orders/plans/42",
        project: "projects/orders",
      };
      mocks.getPlan.mockResolvedValue({
        name: "projects/orders/plans/42",
        title: "Review schema",
        state: State.ACTIVE,
      });
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        await act(async () => {
          render();
          await Promise.resolve();
        });
        typePrompt("Explain the proposed indexes");
        submitPrompt();

        expect(getCurrentQueuedUserMessage()).toMatchObject({
          chatId: useAgentStore.getState().currentChatId,
          text: "@Review schema (#42) Explain the proposed indexes",
          runMode: "default",
          resourceReference: {
            kind: "plan",
            name: "projects/orders/plans/42",
            project: "projects/orders",
            label: "Review schema (#42)",
          },
        });
        expect(getCurrentQueuedUserMessage()).not.toHaveProperty("starterId");
      } finally {
        unmount();
      }
    });

    test("keeps a custom contextual editor draft until its owner accepts it", () => {
      let started = false;
      const onStart = vi.fn(() => started);
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      let revoke = () => {};
      try {
        render();
        act(() => { revoke = openAgentPageHelp({ page: { kind: "global-masking" }, maskingRuleEditor: true, onStart }); });
        const count = useAgentStore.getState().chats.length;
        typePrompt("Mask the email columns");
        submitPrompt();

        expect(onStart).toHaveBeenLastCalledWith("Mask the email columns");
        expect(getPrompt()).toHaveValue("Mask the email columns");
        expect(document.body.querySelector('[data-agent-contextual-start="global-masking"]')).toBeVisible();
        expect(useAgentStore.getState().chats).toHaveLength(count);
        expect(useAgentStore.getState().queuedUserMessagesByChatId).toEqual({});

        started = true;
        submitPrompt();
        expect(onStart).toHaveBeenCalledTimes(2);
        expect(document.body.querySelector("[data-agent-contextual-start]")).toBeNull();
        expect(useAgentStore.getState().chats).toHaveLength(count);
        expect(useAgentStore.getState().queuedUserMessagesByChatId).toEqual({});
      } finally {
        act(() => revoke());
        unmount();
      }
    });

    test("rechecks source availability before dispatching a custom contextual question", () => {
      let available = true;
      const onStart = vi.fn(() => true);
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      let revoke = () => {};
      try {
        render();
        act(() => { revoke = openAgentPageHelp({ page: { kind: "global-masking" }, onStart, isAvailable: () => available }); });
        typePrompt("Explain this masking configuration");
        const submit = screen.getByRole("button", { name: "agent.send" });
        expect(submit).toBeEnabled();
        const count = useAgentStore.getState().chats.length;
        available = false;
        fireEvent.click(submit);

        expect(onStart).not.toHaveBeenCalled();
        expect(getPrompt()).toHaveValue("Explain this masking configuration");
        expect(useAgentStore.getState().chats).toHaveLength(count);
        expect(useAgentStore.getState().queuedUserMessagesByChatId).toEqual({});
      } finally {
        act(() => revoke());
        unmount();
      }
    });
  });

  describe("contextual chat continuation", () => {
    beforeEach(() => {
      mocks.pageResource = {
        kind: "project",
        name: "projects/orders",
        project: "projects/orders",
      };
    });

    test.each([1200, 700, 390])(
      "continues the newest matching chat at %ipx without changing chat data",
      async (width) => {
        const store = useAgentStore.getState();
        const older = store.createChat({
          context: "projects/orders",
          workspaceName: mocks.workspace.name,
        });
        const matching = store.createChat({
          context: "projects/orders",
          workspaceName: mocks.workspace.name,
        });
        const unrelated = store.createChat({
          context: "projects/analytics",
          workspaceName: mocks.workspace.name,
        });
        useAgentStore.setState((state) => ({
          size: { width, height: 450 },
          chats: state.chats.map((chat) => ({
            ...chat,
            updatedTs: chat.id === matching.id ? 20 : 10,
          })),
        }));
        const chats = useAgentStore.getState().chats;
        const { render, unmount } = renderIntoContainer(<AgentWindow />);
        try {
          render();
          expect(useAgentStore.getState().currentChatId).toBe(unrelated.id);
          const button = document.body.querySelector(
            "[data-agent-contextual-continue]"
          ) as HTMLButtonElement;
          expect(button).toBeInstanceOf(HTMLButtonElement);
          if (width === 1200) {
            const group = document.body.querySelector(
              '[data-agent-chat-group-toggle="projects/orders"]'
            ) as HTMLButtonElement;
            act(() => group.click());
            expect(group).toHaveAttribute("aria-expanded", "false");
          } else if (width === 700) {
            await act(async () => {
              (document.body.querySelector(
                '[data-agent-compact-rail] [aria-label="agent.chat-list-label"]'
              ) as HTMLButtonElement).click();
              await Promise.resolve();
            });
            expect(document.body.querySelector("[data-agent-compact-drawer]")).toBeInstanceOf(HTMLElement);
          }
          act(() => button.click());

          expect(useAgentStore.getState().currentChatId).toBe(matching.id);
          expect(useAgentStore.getState().currentChatId).not.toBe(older.id);
          expect(useAgentStore.getState().chats).toEqual(chats);
          expect(document.body.querySelector("[data-agent-contextual-start]")).toBeNull();
          if (width === 390) {
            expect(document.body.querySelector("[data-agent-mobile-conversation]")).toBeInstanceOf(HTMLElement);
          } else if (width === 700) {
            expect(document.body.querySelector("[data-agent-compact-drawer]")).toBeNull();
          } else {
            expect(document.body.querySelector(
              '[data-agent-chat-group-toggle="projects/orders"]'
            )).toHaveAttribute("aria-expanded", "true");
          }
        } finally {
          unmount();
        }
      }
    );

    test("hides Continue without a matching chat and preserves the selected draft", () => {
      const store = useAgentStore.getState();
      const unrelated = store.createChat({
        context: "projects/analytics",
        workspaceName: mocks.workspace.name,
      });
      store.setDraft(unrelated.id, { text: "Keep this draft" });
      const chats = useAgentStore.getState().chats;
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        render();
        expect(document.body.querySelector("[data-agent-contextual-continue]")).toBeNull();
        expect(document.body.querySelector("[data-agent-contextual-suggestion]")).toBeInstanceOf(HTMLButtonElement);
        expect(useAgentStore.getState().currentChatId).toBe(unrelated.id);
        expect(useAgentStore.getState().chats).toEqual(chats);
        expect(store.getDraft(unrelated.id).text).toBe("Keep this draft");
      } finally {
        unmount();
      }
    });

    test("uses the captured Workspace scope after navigating to a Project", () => {
      const store = useAgentStore.getState();
      const matching = store.createChat({
        context: mocks.workspace.name,
        workspaceName: mocks.workspace.name,
      });
      store.createChat({
        context: "projects/analytics",
        workspaceName: mocks.workspace.name,
      });
      mocks.pageResource = { kind: "global-masking" };
      mocks.currentContext = mocks.workspace.name;
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        render();
        mocks.currentContext = "projects/analytics";
        mocks.pageResource = {
          kind: "project",
          name: "projects/analytics",
          project: "projects/analytics",
        };
        render();
        expect(document.body.querySelector('[data-agent-contextual-start="global-masking"]')).toBeInstanceOf(HTMLElement);
        act(() => {
          (document.body.querySelector("[data-agent-contextual-continue]") as HTMLButtonElement).click();
        });
        expect(useAgentStore.getState().currentChatId).toBe(matching.id);
      } finally {
        unmount();
      }
    });

    test("invalidates the captured scope when the Workspace changes", () => {
      const originalWorkspace = mocks.workspace;
      const originalUser = mocks.currentUser;
      const store = useAgentStore.getState();
      store.createChat({
        context: "projects/orders",
        workspaceName: mocks.workspace.name,
      });
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        render();
        expect(document.body.querySelector("[data-agent-contextual-continue]")).toBeInstanceOf(HTMLButtonElement);
        mocks.workspace = { name: "workspaces/other", title: "Other Workspace" };
        mocks.currentUser = { ...originalUser!, workspace: mocks.workspace.name };
        render();
        expect(document.body.querySelector("[data-agent-contextual-continue]")).toBeNull();
        let nextChatId: string;
        act(() => {
          nextChatId = useAgentStore.getState().createChat({
            context: "projects/orders",
            workspaceName: mocks.workspace.name,
          }).id;
        });
        expect(document.body.querySelector("[data-agent-contextual-start]")).toBeInstanceOf(HTMLElement);
        act(() => (document.body.querySelector("[data-agent-contextual-continue]") as HTMLButtonElement).click());
        expect(useAgentStore.getState().currentChatId).toBe(nextChatId!);
        expect(useAgentStore.getState().getChat(nextChatId!)?.workspaceName).toBe("workspaces/other");
      } finally {
        unmount();
        mocks.workspace = originalWorkspace;
        mocks.currentUser = originalUser;
      }
    });

    test("does not enrich the resumed chat after navigating to a non-contextual page", () => {
      const store = useAgentStore.getState();
      const matching = store.createChat({
        context: "projects/orders",
        workspaceName: mocks.workspace.name,
      });
      store.createChat({ context: "projects/analytics" });
      const before = store.getChat(matching.id);
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        render();
        mocks.pageResource = undefined;
        mocks.currentContext = mocks.workspace.name;
        render();
        act(() => {
          (document.body.querySelector("[data-agent-contextual-continue]") as HTMLButtonElement).click();
        });
        expect(useAgentStore.getState().currentChatId).toBe(matching.id);
        expect(store.getChat(matching.id)).toEqual(before);
      } finally {
        unmount();
      }
    });

    test.each(["archive", "delete"] as const)(
      "rechecks the candidate when it is removed by %s before the click",
      (operation) => {
        const store = useAgentStore.getState();
        const matching = store.createChat({
          context: "projects/orders",
          workspaceName: mocks.workspace.name,
        });
        const unrelated = store.createChat({ context: "projects/analytics" });
        const { render, unmount } = renderIntoContainer(<AgentWindow />);
        try {
          render();
          const button = document.body.querySelector("[data-agent-contextual-continue]") as HTMLButtonElement;
          act(() => {
            if (operation === "archive") store.archiveChat(matching.id);
            else store.deleteChat(matching.id);
            button.click();
          });
          expect(document.body.querySelector("[data-agent-contextual-start]")).toBeInstanceOf(HTMLElement);
          expect(useAgentStore.getState().currentChatId).toBe(unrelated.id);
        } finally {
          unmount();
        }
      }
    );

    test("falls back to the next matching chat when the newest is archived before the click", () => {
      const store = useAgentStore.getState();
      const older = store.createChat({ context: "projects/orders", workspaceName: mocks.workspace.name });
      const newest = store.createChat({ context: "projects/orders", workspaceName: mocks.workspace.name });
      store.createChat({ context: "projects/analytics" });
      useAgentStore.setState((state) => ({
        chats: state.chats.map((chat) => ({ ...chat, updatedTs: chat.id === newest.id ? 20 : 10 })),
      }));
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        render();
        const button = document.body.querySelector("[data-agent-contextual-continue]") as HTMLButtonElement;
        act(() => {
          store.archiveChat(newest.id);
          button.click();
        });
        expect(useAgentStore.getState().currentChatId).toBe(older.id);
        expect(store.getChat(newest.id)?.archived).toBe(true);
      } finally {
        unmount();
      }
    });

    test("keeps the landing visible when selection is rejected", () => {
      const store = useAgentStore.getState();
      store.createChat({ context: "projects/orders", workspaceName: mocks.workspace.name });
      const unrelated = store.createChat({ context: "projects/analytics" });
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        render();
        const button = document.body.querySelector("[data-agent-contextual-continue]") as HTMLButtonElement;
        act(() => {
          useAgentStore.setState({ setCurrentChat: () => {} });
          button.click();
        });
        expect(useAgentStore.getState().currentChatId).toBe(unrelated.id);
        expect(document.body.querySelector("[data-agent-contextual-start]")).toBeInstanceOf(HTMLElement);
      } finally {
        act(() => useAgentStore.setState({ setCurrentChat: store.setCurrentChat }));
        unmount();
      }
    });

    test.each(["idle", "running", "awaiting_user", "error"] as const)(
      "preserves the matching %s chat's conversation and execution state",
      (status) => {
        const store = useAgentStore.getState();
        const matching = store.createChat({
          context: "projects/orders",
          workspaceName: mocks.workspace.name,
        });
        store.addMessage({ chatId: matching.id, role: "user", content: "Earlier question" });
        store.setDraft(matching.id, { text: "Unsent follow-up" });
        const page = { path: "/projects/orders", title: "Orders" };
        const controller = new AbortController();
        if (status === "running") {
          store.startChatRun(matching.id, page);
          store.setAbortController(matching.id, controller);
        } else if (status === "awaiting_user") {
          store.awaitUser(matching.id, { toolCallId: "ask", prompt: "Proceed?", kind: "confirm" });
        } else if (status === "error") {
          store.setChatStatus(matching.id, "error", { lastError: "Request failed" });
        }
        store.createChat({ context: "projects/analytics" });
        const before = useAgentStore.getState();
        const { render, unmount } = renderIntoContainer(<AgentWindow />);
        try {
          render();
          act(() => {
            (document.body.querySelector("[data-agent-contextual-continue]") as HTMLButtonElement).click();
          });
          const after = useAgentStore.getState();
          expect(after.currentChatId).toBe(matching.id);
          expect(after.chats).toEqual(before.chats);
          expect(after.messagesByChatId).toEqual(before.messagesByChatId);
          expect(after.draftsByChatId).toEqual(before.draftsByChatId);
          expect(after.pendingAskByChatId).toEqual(before.pendingAskByChatId);
          expect(after.queuedUserMessagesByChatId).toEqual(before.queuedUserMessagesByChatId);
          expect(after.getAbortController(matching.id)).toBe(before.getAbortController(matching.id));
          expect(controller.signal.aborted).toBe(false);
        } finally {
          unmount();
        }
      }
    );
  });

  test("shows AI setup on the page-detected start when ai_enabled is false", () => {
    mocks.aiEnabled = false;
    mocks.pageResource = {
      kind: "project",
      name: "projects/orders",
      project: "projects/orders",
    };

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    const start = document.body.querySelector(
      '[data-agent-contextual-start="project"]'
    );
    expect(start?.textContent).toContain("agent.ai-not-configured.title");
    unmount();
  });

  test("sends a contextual project starter through its direct read-only path", () => {
    mocks.pageResource = {
      kind: "project",
      name: "projects/orders",
      project: "projects/orders",
    };
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    const suggestions = document.body.querySelectorAll<HTMLButtonElement>(
      "[data-agent-contextual-suggestion]"
    );
    act(() => suggestions[1].click());

    expect(getCurrentQueuedUserMessage()).toMatchObject({
      chatId: useAgentStore.getState().currentChatId,
      text: "agent.landing-starters.project-open-blockers",
      runMode: "read-only",
      starterId: "project-open-blockers",
    });
    unmount();
  });

  test.each([
    {
      kind: "plan-create" as const,
      page: {
        kind: "plan-create" as const,
        project: "projects/orders",
      },
      context: "projects/orders",
      heading: "agent.contextual-start.plan-create-heading",
      suggestions: ["agent.contextual-start.plan-create-sql"],
    },
    {
      kind: "instance" as const,
      page: { kind: "instance" as const, name: "instances/primary" },
      context: "workspaces/acme",
      heading: "agent.contextual-start.instance-heading",
      suggestions: [
        "agent.contextual-start.instance-sync",
        "agent.contextual-start.instance-connection-permissions",
      ],
    },
    {
      kind: "instance-create" as const,
      page: {
        kind: "instance-create" as const,
        project: "projects/orders",
      },
      context: "projects/orders",
      heading: "agent.contextual-start.instance-create-heading",
      suggestions: [
        "agent.contextual-start.instance-create-details",
        "agent.contextual-start.instance-create-transport",
        "agent.contextual-start.instance-create-troubleshoot",
      ],
    },
    {
      kind: "instance" as const,
      page: {
        kind: "instance" as const,
        name: "projects/orders/instances/primary",
        project: "projects/orders",
      },
      context: "projects/orders",
      heading: "agent.contextual-start.instance-heading",
      suggestions: [
        "agent.contextual-start.instance-sync",
        "agent.contextual-start.instance-connection-permissions",
      ],
    },
  ])("starts an instance contextual chat for $kind", ({
    kind,
    page,
    context,
    heading,
    suggestions,
  }) => {
    mocks.currentContext = context;
    mocks.pageResource = page;

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    const start = document.body.querySelector(
      `[data-agent-contextual-start="${kind}"]`
    );
    expect(start?.textContent).toContain(heading);
    expect(start?.querySelector("[data-agent-contextual-mention]")).toBeNull();
    expect(
      Array.from(
        start?.querySelectorAll("[data-agent-contextual-suggestion]") ?? [],
        (element) => element.textContent
      )
    ).toEqual(suggestions);

    act(() => {
      (start?.querySelector("[data-agent-contextual-suggestion]") as HTMLButtonElement).click();
    });

    const chat = useAgentStore
      .getState()
      .getChat(useAgentStore.getState().currentChatId);
    expect(chat?.context).toBe(context);
    expect(getCurrentQueuedUserMessage()).toMatchObject({
      chatId: chat?.id,
      text: suggestions[0],
      runMode: "read-only",
    });
    expect(getCurrentQueuedUserMessage()).not.toHaveProperty("starterId");
    unmount();
  });

  test("prefills a bound database mention from the detail page", async () => {
    mocks.pageResource = {
      kind: "database",
      project: "projects/orders",
      names: ["projects/orders/instances/primary/databases/app"],
    };
    mocks.getOrFetchDatabaseByName.mockResolvedValue({
      name: "projects/orders/instances/primary/databases/app",
      project: "projects/orders",
      instanceResource: { title: "Primary" },
    });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    await act(async () => {
      render();
      await Promise.resolve();
    });

    const mentionButton = document.body.querySelector('[data-agent-contextual-mention]') as HTMLButtonElement;
    expect(mentionButton).toBeInstanceOf(HTMLButtonElement);
    expect(mentionButton.disabled).toBe(false);
    act(() => mentionButton.click());

    const store = useAgentStore.getState();
    const chat = store.getChat(useAgentStore.getState().currentChatId);
    expect(chat?.context).toBe("projects/orders");
    expect(store.getDraft(chat?.id)).toEqual({
      text: "@app (Primary) ",
      mentions: [{
        resource: {
          kind: "database",
          name: "projects/orders/instances/primary/databases/app",
          project: "projects/orders",
          label: "app (Primary)",
        },
        range: { start: 0, end: 14 },
      }],
    });
    expect(store.getMessages(chat?.id)).toEqual([]);
    unmount();
  });

  test("prefills a bound database mention from the database catalog page", async () => {
    mocks.pageResource = {
      kind: "database-catalog",
      project: "projects/orders",
      names: ["projects/orders/instances/primary/databases/app"],
    };
    mocks.getOrFetchDatabaseByName.mockResolvedValue({
      name: "projects/orders/instances/primary/databases/app",
      project: "projects/orders",
      instanceResource: { title: "Primary" },
    });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    await act(async () => {
      render();
      await Promise.resolve();
    });

    const mentionButton = document.body.querySelector(
      '[data-agent-contextual-mention]'
    ) as HTMLButtonElement;
    expect(mentionButton).toBeInstanceOf(HTMLButtonElement);
    expect(mentionButton.disabled).toBe(false);
    expect(mentionButton.textContent).toContain("@app (Primary)");

    act(() => mentionButton.click());
    const store = useAgentStore.getState();
    const chat = useAgentStore
      .getState()
      .getChat(useAgentStore.getState().currentChatId);
    expect(store.getDraft(chat?.id)).toMatchObject({
      text: "@app (Primary) ",
      mentions: [
        {
          resource: {
            kind: "database",
            name: "projects/orders/instances/primary/databases/app",
            project: "projects/orders",
            label: "app (Primary)",
          },
        },
      ],
    });
    unmount();
  });

  test("binds the Plan-create starter to its selected database", async () => {
    mocks.pageResource = {
      kind: "plan-create",
      project: "projects/orders",
      databaseName: "instances/primary/databases/app",
    };
    mocks.getOrFetchDatabaseByName.mockResolvedValue({
      name: "instances/primary/databases/app",
      project: "projects/orders",
      instanceResource: { title: "Primary" },
    });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    await act(async () => {
      render();
      await Promise.resolve();
    });

    const start = document.body.querySelector(
      '[data-agent-contextual-start="plan-create"]'
    );
    const mention = start?.querySelector(
      "[data-agent-contextual-mention]"
    ) as HTMLButtonElement;
    expect(mention).toBeInstanceOf(HTMLButtonElement);
    expect(mention.textContent).toContain("@app (Primary)");

    act(() => {
      (
        start?.querySelector(
          "[data-agent-contextual-suggestion]"
        ) as HTMLButtonElement
      ).click();
    });

    expect(getCurrentQueuedUserMessage()).toMatchObject({
      text: "@app (Primary) agent.contextual-start.plan-create-sql",
      resourceReference: {
        kind: "database",
        name: "instances/primary/databases/app",
        project: "projects/orders",
        label: "app (Primary)",
      },
      runMode: "read-only",
    });
    unmount();
  });

  test("does not offer a database mention without list permission", () => {
    mocks.canListReferences = false;
    mocks.pageResource = {
      kind: "database",
      project: "projects/orders",
      names: ["instances/primary/databases/app"],
    };
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    expect(document.body.querySelector('[data-agent-contextual-mention]')).toBeNull();
    expect(mocks.getOrFetchDatabaseByName).not.toHaveBeenCalled();
    expect(document.body.querySelector('[data-agent-contextual-start="database"]')?.textContent).toContain(
      "agent.contextual-start.resource-unavailable"
    );
    unmount();
  });

  test("prefills a bound issue mention and continues a matching Project chat", async () => {
    const store = useAgentStore.getState();
    const existing = store.createChat({
      context: "projects/orders",
      workspaceName: mocks.workspace.name,
    });
    store.createChat({ context: "projects/analytics" });
    mocks.pageResource = {
      kind: "issue",
      name: "projects/orders/issues/42",
      project: "projects/orders",
    };
    mocks.getIssue.mockResolvedValue({
      name: "projects/orders/issues/42",
      title: "Review database change",
    });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    await act(async () => {
      render();
      await Promise.resolve();
    });
    expect(
      Array.from(document.body.querySelectorAll("[data-agent-contextual-suggestion]"), (element) =>
        element.textContent
      )
    ).toEqual([
      "agent.contextual-start.issue-summary",
      "agent.contextual-start.issue-changes",
      "agent.contextual-start.issue-security",
    ]);

    act(() => {
      (document.body.querySelector('[data-agent-contextual-continue]') as HTMLButtonElement).click();
    });
    expect(useAgentStore.getState().currentChatId).toBe(existing.id);
    expect(document.body.querySelector('[data-testid="agent-input"]')).toBeInstanceOf(HTMLElement);

    act(() => {
      (document.body.querySelector('[aria-label="agent.new-chat"]') as HTMLButtonElement).click();
    });
    await act(async () => Promise.resolve());
    const suggestion = document.body.querySelector('[data-agent-contextual-suggestion]') as HTMLButtonElement;
    act(() => suggestion.click());
    const chat = store.getChat(useAgentStore.getState().currentChatId);
    expect(chat?.context).toBe("projects/orders");
    expect(store.getDraft(chat?.id).text).toBe(
      ""
    );
    expect(getCurrentQueuedUserMessage()).toMatchObject({
      chatId: chat?.id,
      text: "@Review database change agent.contextual-start.issue-summary",
      runMode: "read-only",
      resourceReference: {
        kind: "issue",
        name: "projects/orders/issues/42",
      },
    });
    unmount();
  });

  test("prefills a bound Plan mention from the detail page", async () => {
    mocks.pageResource = {
      kind: "plan",
      name: "projects/orders/plans/42",
      project: "projects/orders",
    };
    mocks.getPlan.mockResolvedValue({
      name: "projects/orders/plans/42",
      title: "Review schema",
      state: State.ACTIVE,
    });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    await act(async () => {
      render();
      await Promise.resolve();
    });

    expect(document.body.querySelector('[data-agent-contextual-start="plan"]')?.textContent).toContain(
      "Review schema (#42)"
    );
    expect(
      Array.from(document.body.querySelectorAll("[data-agent-contextual-suggestion]"), (element) =>
        element.textContent
      )
    ).toEqual([
      "agent.contextual-start.plan-changes",
      "agent.contextual-start.plan-risks",
      "agent.contextual-start.plan-status",
    ]);
    act(() => {
      (document.body.querySelector('[data-agent-contextual-mention]') as HTMLButtonElement).click();
    });

    const store = useAgentStore.getState();
    const chat = useAgentStore.getState().getChat(useAgentStore.getState().currentChatId);
    expect(chat?.context).toBe("projects/orders");
    expect(store.getDraft(chat?.id)).toEqual({
      text: "@Review schema (#42) ",
      mentions: [{
        resource: {
          kind: "plan",
          name: "projects/orders/plans/42",
          project: "projects/orders",
          label: "Review schema (#42)",
        },
        range: { start: 0, end: 20 },
      }],
    });
    expect(store.getMessages(chat?.id)).toEqual([]);
    unmount();
  });

  test("sends a Plan question with its exact bound reference", async () => {
    const store = useAgentStore.getState();
    const previous = store.createChat({ context: "projects/analytics" });
    mocks.pageResource = {
      kind: "plan",
      name: "projects/orders/plans/42",
      project: "projects/orders",
    };
    mocks.getPlan.mockResolvedValue({
      name: "projects/orders/plans/42",
      title: "Review schema",
      state: State.ACTIVE,
    });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    await act(async () => {
      render();
      await Promise.resolve();
    });

    expect(document.body.querySelector('[data-agent-contextual-continue]')).toBeNull();
    act(() => {
      (document.body.querySelector('[data-agent-contextual-suggestion]') as HTMLButtonElement).click();
    });
    const chat = store.getChat(useAgentStore.getState().currentChatId);
    expect(chat?.id).not.toBe(previous.id);
    expect(getCurrentQueuedUserMessage()).toMatchObject({
      chatId: chat?.id,
      text: "@Review schema (#42) agent.contextual-start.plan-changes",
      runMode: "read-only",
      resourceReference: {
        kind: "plan",
        name: "projects/orders/plans/42",
        project: "projects/orders",
      },
    });
    unmount();
  });

  test("offers a page-detected Plan mention with get permission only", async () => {
    mocks.planPermissions = {
      workspaceList: false,
      workspaceGet: true,
      projectList: false,
      projectGet: true,
    };
    mocks.pageResource = {
      kind: "plan",
      name: "projects/orders/plans/42",
      project: "projects/orders",
    };
    mocks.getPlan.mockResolvedValue({
      name: "projects/orders/plans/42",
      title: "Review schema",
      state: State.ACTIVE,
    });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    await act(async () => {
      render();
      await Promise.resolve();
    });

    expect(mocks.getPlan).toHaveBeenCalledOnce();
    expect(document.body.querySelector('[data-agent-contextual-mention]')).toBeInstanceOf(HTMLButtonElement);
    unmount();
  });

  test("offers a page-detected Plan mention with project-only get permission", async () => {
    mocks.planPermissions.workspaceList = false;
    mocks.planPermissions.workspaceGet = false;
    mocks.planPermissions.projectList = false;
    mocks.planPermissions.projectGet = true;
    mocks.pageResource = {
      kind: "plan",
      name: "projects/orders/plans/42",
      project: "projects/orders",
    };
    mocks.getPlan.mockResolvedValue({
      name: "projects/orders/plans/42",
      title: "Review schema",
      state: State.ACTIVE,
    });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    await act(async () => {
      render();
      await Promise.resolve();
    });

    expect(document.body.querySelector('[data-agent-contextual-mention]')).toBeInstanceOf(HTMLButtonElement);
    unmount();
  });

  test("lets the backend decide when the Plan policy has not loaded", async () => {
    mocks.planPermissions = {
      workspaceList: false,
      workspaceGet: false,
      projectList: false,
      projectGet: false,
    };
    mocks.planPolicyKnown = false;
    mocks.pageResource = {
      kind: "plan",
      name: "projects/orders/plans/42",
      project: "projects/orders",
    };
    mocks.getPlan.mockResolvedValue({
      name: "projects/orders/plans/42",
      title: "Review schema",
      state: State.ACTIVE,
    });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    await act(async () => {
      render();
      await Promise.resolve();
    });

    expect(mocks.getPlan).toHaveBeenCalledOnce();
    expect(document.body.querySelector('[data-agent-contextual-mention]')).toBeInstanceOf(HTMLButtonElement);
    unmount();
  });

  test("does not bind a Plan when the detail fetch returns another or deleted Plan", async () => {
    mocks.pageResource = {
      kind: "plan",
      name: "projects/orders/plans/42",
      project: "projects/orders",
    };
    mocks.getPlan.mockResolvedValue({
      name: "projects/orders/plans/43",
      title: "Other Plan",
      state: State.ACTIVE,
    });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    await act(async () => {
      render();
      await Promise.resolve();
    });
    expect(document.body.querySelector('[data-agent-contextual-mention]')).toBeNull();

    act(() => useAgentStore.getState().toggle());
    mocks.getPlan.mockResolvedValue({
      name: "projects/orders/plans/42",
      title: "Deleted Plan",
      state: State.DELETED,
    });
    act(() => useAgentStore.getState().toggle());
    await act(async () => Promise.resolve());
    expect(document.body.querySelector('[data-agent-contextual-mention]')).toBeNull();
    unmount();
  });

  test("continues an active matching chat instead of the archived selection", () => {
    const store = useAgentStore.getState();
    const active = store.createChat({
      context: "projects/orders",
      workspaceName: mocks.workspace.name,
    });
    const archived = store.createChat({
      context: "projects/orders",
      archived: true,
    });
    mocks.pageResource = {
      kind: "project",
      name: "projects/orders",
      project: "projects/orders",
    };

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    try {
      render();
      expect(useAgentStore.getState().currentChatId).toBe(archived.id);
      expect(
        document.body.querySelector(`[data-agent-chat-row="${archived.id}"]`)
      ).toBeNull();
      expect(
        document.body.querySelector("[data-agent-contextual-continue]")
      ).toBeInstanceOf(HTMLButtonElement);

      act(() => {
        (
          document.body.querySelector(
            "[data-agent-contextual-continue]"
          ) as HTMLButtonElement
        ).click();
      });
      expect(useAgentStore.getState().currentChatId).toBe(active.id);
      expect(
        document.body.querySelector("[data-agent-contextual-start]")
      ).toBeNull();
      expect(
        document.body.querySelector('[data-testid="agent-input"]')
      ).toBeInstanceOf(HTMLElement);
    } finally {
      unmount();
    }
  });

  test("does not offer Continue chat when no active chat can be selected", () => {
    const store = useAgentStore.getState();
    const archived = store.createChat({ archived: true });
    store.archiveAllActiveChats();
    mocks.pageResource = {
      kind: "project",
      name: "projects/orders",
      project: "projects/orders",
    };

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    try {
      render();
      expect(useAgentStore.getState().currentChatId).toBe(archived.id);
      expect(
        document.body.querySelector("[data-agent-contextual-continue]")
      ).toBeNull();
    } finally {
      unmount();
    }
  });

  test("keeps the start view when the Agent is reopened and refreshes it for a new chat", () => {
    mocks.pageResource = {
      kind: "project",
      name: "projects/orders",
      project: "projects/orders",
    };
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();
    mocks.pageResource = {
      kind: "project",
      name: "projects/analytics",
      project: "projects/analytics",
    };
    mocks.currentContext = "projects/analytics";
    render();

    expect(document.body.querySelector('[data-agent-contextual-start="project"]')?.textContent).toContain("Order service");
    expect(document.body.querySelector('[data-agent-contextual-start="project"]')?.textContent).not.toContain("Analytics");

    act(() => useAgentStore.getState().toggle());
    act(() => useAgentStore.getState().toggle());
    expect(document.body.querySelector('[data-agent-contextual-start="project"]')?.textContent).toContain("Order service");
    act(() => {
      (document.body.querySelector('[aria-label="agent.new-chat"]') as HTMLButtonElement).click();
    });
    expect(document.body.querySelector('[data-agent-contextual-start="project"]')?.textContent).toContain("Analytics");
    unmount();
  });

  test("opens the selected sidebar chat without entering rename mode", () => {
    const chat = useAgentStore.getState().createChat({
      context: "projects/analytics",
    });
    mocks.pageResource = {
      kind: "project",
      name: "projects/orders",
      project: "projects/orders",
    };
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    act(() => {
      (
        document.body.querySelector(
          `[data-agent-chat-row="${chat.id}"] button`
        ) as HTMLButtonElement
      ).click();
    });
    expect(document.body.querySelector("[data-agent-contextual-start]")).toBeNull();
    expect(document.body.querySelector("[data-agent-inline-rename-input]")).toBeNull();
    expect(useAgentStore.getState().currentChatId).toBe(chat.id);
    unmount();
  });

  test.each([1200, 700, 390])(
    "selects chats by title without entering rename mode at %ipx",
    async (width) => {
      useAgentStore.setState({ size: { width, height: 600 } });
      const chat = useAgentStore.getState().createChat({
        title: "Inspect the database settings",
        context: "projects/orders",
        select: false,
      });
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        render();
        await openChatList(width);
        const title = document.body.querySelector(
          `[data-agent-chat-row="${chat.id}"] button`
        ) as HTMLButtonElement;
        act(() => title.click());
        expect(useAgentStore.getState().currentChatId).toBe(chat.id);
        expect(document.body.querySelector("[data-agent-chat-title-input]")).toBeNull();

        if (width < 750) await openChatList(width);
        const selectedTitle = document.body.querySelector(
          `[data-agent-chat-row="${chat.id}"] button`
        ) as HTMLButtonElement;
        act(() => selectedTitle.click());
        expect(useAgentStore.getState().currentChatId).toBe(chat.id);
        expect(document.body.querySelector("[data-agent-chat-title-input]")).toBeNull();
        expect(document.body.querySelector("[data-agent-inline-rename-input]")).toBeNull();
      } finally {
        unmount();
      }
    }
  );

  test.each([1200, 700, 390].flatMap((width) =>
    [false, true].map((archived) => ({ width, archived }))
  ))(
    "renames a row without selecting or restoring it at $width px when archived=$archived",
    async ({ width, archived }) => {
      useAgentStore.setState({ size: { width, height: 600 } });
      const store = useAgentStore.getState();
      const selectedChatId = store.currentChatId;
      const selectedChat = store.getChat(selectedChatId);
      const target = store.createChat({
        title: "Saved database discussion",
        context: "projects/orders",
        archived,
        select: false,
      });
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        render();
        await openChatList(width, archived);
        const trigger = await openChatMenu(target.id);
        expect(trigger).toHaveAccessibleName("common.more: Saved database discussion");
        expectAgentUtilityButton(trigger);
        const menu = getLayerRoot("agent").querySelector("[data-agent-dropdown-menu-content]");
        expect(menu).toHaveAttribute("role", "menu");
        expect(menu?.querySelector("[data-agent-rename-chat]")).toBeInstanceOf(HTMLElement);
        expect(menu?.querySelector(archived ? "[data-agent-unarchive-chat]" : "[data-agent-archive-chat]")).toBeInstanceOf(HTMLElement);
        expect(menu?.querySelector("[data-agent-delete-chat]") !== null).toBe(archived);
        expect(getLayerRoot("overlay").querySelector("[data-agent-rename-chat]")).toBeNull();
        await act(async () => {
          (menu?.querySelector("[data-agent-rename-chat]") as HTMLElement).click();
          await Promise.resolve();
        });
        const row = document.body.querySelector(`[data-agent-chat-row="${target.id}"]`);
        const input = row?.querySelector("[data-agent-chat-title-input]") as HTMLInputElement;
        expect(input).toBeInstanceOf(HTMLInputElement);
        expect(input).toHaveValue("Saved database discussion");
        expect(document.activeElement).toBe(input);
        expect([input.selectionStart, input.selectionEnd]).toEqual([0, input.value.length]);
        expect(useAgentStore.getState().currentChatId).toBe(selectedChatId);
        expect(store.getChat(target.id)?.archived).toBe(archived);
        act(() => fireEvent.change(input, { target: { value: "  Renamed discussion  " } }));
        const save = row?.querySelector("[data-agent-save-chat-title]") as HTMLButtonElement;
        expect(save).toHaveAccessibleName("common.save");
        expectAgentUtilityButton(save);
        expectAgentUtilityButton(row?.querySelector("[data-agent-cancel-chat-title]"));
        act(() => save.click());
        expect(store.getChat(target.id)?.title).toBe("Renamed discussion");
        expect(store.getChat(target.id)?.archived).toBe(archived);
        expect(store.getChat(selectedChatId)?.title).toBe(selectedChat?.title);
        expect(useAgentStore.getState().currentChatId).toBe(selectedChatId);
        expect(document.body.querySelector("[data-agent-chat-title-input]")).toBeNull();
        expect(document.body.querySelector(`[data-agent-chat-row="${target.id}"] button`)).toHaveAccessibleName("Renamed discussion");
      } finally {
        unmount();
      }
    }
  );

  test.each([1200, 700, 390])(
    "discards canceled rename edits and ignores composing Enter at %ipx",
    async (width) => {
      useAgentStore.setState({ size: { width, height: 600 } });
      const store = useAgentStore.getState();
      const selectedChatId = store.currentChatId;
      const target = store.createChat({
        title: "Original discussion",
        context: "projects/orders",
        select: false,
      });
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        render();
        await openChatList(width);
        let input = await beginChatRename(target.id);
        act(() => fireEvent.change(input, { target: { value: "Uncommitted name" } }));
        act(() => fireEvent.keyDown(input, { key: "Escape" }));
        expect(store.getChat(target.id)?.title).toBe("Original discussion");
        expect(document.body.querySelector("[data-agent-chat-title-input]")).toBeNull();

        input = await beginChatRename(target.id);
        act(() => fireEvent.change(input, { target: { value: "Canceled name" } }));
        const cancel = document.body.querySelector("[data-agent-cancel-chat-title]") as HTMLButtonElement;
        expect(cancel).toHaveAccessibleName("common.cancel");
        act(() => cancel.click());
        expect(store.getChat(target.id)?.title).toBe("Original discussion");
        expect(document.body.querySelector("[data-agent-chat-title-input]")).toBeNull();

        input = await beginChatRename(target.id);
        act(() => fireEvent.change(input, { target: { value: "  Enter-saved name  " } }));
        act(() => fireEvent.keyDown(input, { key: "Enter", isComposing: true }));
        expect(store.getChat(target.id)?.title).toBe("Original discussion");
        expect(input).toHaveFocus();
        expect(input.isConnected).toBe(true);
        act(() => fireEvent.keyDown(input, { key: "Enter" }));
        expect(store.getChat(target.id)?.title).toBe("Enter-saved name");
        expect(useAgentStore.getState().currentChatId).toBe(selectedChatId);
        expect(document.body.querySelector("[data-agent-chat-title-input]")).toBeNull();
      } finally {
        unmount();
      }
    }
  );

  test.each([1200, 700, 390].flatMap((width) =>
    [
      { value: "  Renamed discussion  ", expected: "Renamed discussion" },
      { value: "   ", expected: "Original discussion" },
      { value: "  Original discussion  ", expected: "Original discussion" },
    ].map((rename) => ({ width, ...rename }))
  ))(
    "finishes rename on blur without moving focus at $width px for '$value'",
    async ({ width, value, expected }) => {
      useAgentStore.setState({ size: { width, height: 600 } });
      const store = useAgentStore.getState();
      const selectedChatId = store.currentChatId;
      const target = store.createChat({
        title: "Original discussion",
        context: "projects/orders",
        select: false,
      });
      const destination = store.createChat({
        title: "Destination discussion",
        context: "projects/orders",
        select: false,
      });
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        render();
        await openChatList(width);
        const input = await beginChatRename(target.id);
        act(() => fireEvent.change(input, { target: { value } }));
        const destinationButton = document.body.querySelector(
          `[data-agent-chat-row="${destination.id}"] button`
        ) as HTMLButtonElement;
        act(() => destinationButton.focus());
        expect(store.getChat(target.id)?.title).toBe(expected);
        expect(document.body.querySelector("[data-agent-chat-title-input]")).toBeNull();
        expect(destinationButton).toHaveFocus();
        expect(useAgentStore.getState().currentChatId).toBe(selectedChatId);
      } finally {
        unmount();
      }
    }
  );

  test.each([1200, 700, 390].flatMap((width) =>
    ["   ", "  Original discussion  "].map((value) => ({ width, value }))
  ))(
    "finishes unchanged rename on Enter at $width px for '$value'",
    async ({ width, value }) => {
      useAgentStore.setState({ size: { width, height: 600 } });
      const store = useAgentStore.getState();
      const target = store.createChat({
        title: "Original discussion",
        context: "projects/orders",
        select: false,
      });
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        render();
        await openChatList(width);
        const input = await beginChatRename(target.id);
        act(() => fireEvent.change(input, { target: { value } }));
        expect(document.body.querySelector("[data-agent-save-chat-title]")).toBeDisabled();
        act(() => fireEvent.keyDown(input, { key: "Enter" }));
        expect(store.getChat(target.id)?.title).toBe("Original discussion");
        expect(document.body.querySelector("[data-agent-chat-title-input]")).toBeNull();
        expect(document.body.querySelector(
          `[data-agent-chat-row="${target.id}"] [data-agent-chat-menu]`
        )).toHaveFocus();
      } finally {
        unmount();
      }
    }
  );

  test.each([1200, 700, 390].flatMap((width) =>
    ["pointer", "keyboard"].map((interaction) => ({ width, interaction }))
  ))(
    "does not save before $interaction Cancel at $width px",
    async ({ width, interaction }) => {
      useAgentStore.setState({ size: { width, height: 600 } });
      const store = useAgentStore.getState();
      const target = store.createChat({
        title: "Original discussion",
        context: "projects/orders",
        select: false,
      });
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        render();
        await openChatList(width);
        const input = await beginChatRename(target.id);
        act(() => fireEvent.change(input, { target: { value: "Canceled discussion" } }));
        const cancel = document.body.querySelector(
          "[data-agent-cancel-chat-title]"
        ) as HTMLButtonElement;
        if (interaction === "pointer") {
          act(() => {
            const shouldFocus = fireEvent.pointerDown(cancel, {
              button: 0,
              clientX: 100,
              clientY: 100,
            });
            if (shouldFocus) cancel.focus();
          });
        } else {
          const save = document.body.querySelector(
            "[data-agent-save-chat-title]"
          ) as HTMLButtonElement;
          act(() => save.focus());
          expect(save).toHaveFocus();
          act(() => cancel.focus());
          expect(cancel).toHaveFocus();
        }
        expect(store.getChat(target.id)?.title).toBe("Original discussion");
        expect(cancel.isConnected).toBe(true);
        act(() => cancel.click());
        expect(store.getChat(target.id)?.title).toBe("Original discussion");
        expect(document.body.querySelector("[data-agent-chat-title-input]")).toBeNull();
      } finally {
        unmount();
      }
    }
  );

  test.each([1200, 700, 390].flatMap((width) =>
    [false, true].map((selected) => ({ width, selected }))
  ))(
    "finishes rename when clicking a chat at $width px (already selected: $selected)",
    async ({ width, selected }) => {
      useAgentStore.setState({ size: { width, height: 600 } });
      const store = useAgentStore.getState();
      const target = store.createChat({
        title: "Original discussion",
        context: "projects/orders",
        select: false,
      });
      const destination = store.createChat({
        title: "Destination discussion",
        context: "projects/orders",
        select: selected,
      });
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        render();
        await openChatList(width);
        const input = await beginChatRename(target.id);
        act(() => fireEvent.change(input, { target: { value: "Renamed discussion" } }));
        const destinationButton = document.body.querySelector(
          `[data-agent-chat-row="${destination.id}"] button`
        ) as HTMLButtonElement;
        act(() => {
          const shouldFocus = fireEvent.mouseDown(destinationButton, { button: 0 });
          expect(shouldFocus).toBe(false);
          if (shouldFocus) destinationButton.focus();
        });
        expect(input).toHaveFocus();
        expect(store.getChat(target.id)?.title).toBe("Original discussion");
        act(() => destinationButton.click());
        expect(store.getChat(target.id)?.title).toBe("Renamed discussion");
        expect(store.getChat(destination.id)?.title).toBe("Destination discussion");
        expect(useAgentStore.getState().currentChatId).toBe(destination.id);
        expect(document.body.querySelector("[data-agent-chat-title-input]")).toBeNull();
        if (width >= 750) expect(destinationButton).toHaveFocus();
      } finally {
        unmount();
      }
    }
  );

  test.each(["close/open", "minimize/restore"])(
    "refocuses the unsaved rename draft after %s",
    async (transition) => {
      const store = useAgentStore.getState();
      const selectedChatId = store.currentChatId;
      const target = store.createChat({
        title: "Original discussion",
        context: "projects/orders",
        select: false,
      });
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        render();
        const input = await beginChatRename(target.id);
        act(() => fireEvent.change(input, { target: { value: "Unsaved discussion" } }));
        act(() => {
          if (transition === "close/open") store.toggle();
          else store.minimize();
        });
        expect(document.body.querySelector("[data-agent-chat-title-input]")).toBeNull();
        act(() => {
          if (transition === "close/open") store.open();
          else store.restore();
        });

        const reopenedInput = document.body.querySelector(
          `[data-agent-chat-row="${target.id}"] [data-agent-chat-title-input]`
        ) as HTMLInputElement;
        expect(reopenedInput).toHaveValue("Unsaved discussion");
        expect(document.activeElement).toBe(reopenedInput);
        expect([reopenedInput.selectionStart, reopenedInput.selectionEnd]).toEqual([
          0,
          reopenedInput.value.length,
        ]);
        expect(store.getChat(target.id)?.title).toBe("Original discussion");
        expect(useAgentStore.getState().currentChatId).toBe(selectedChatId);
      } finally {
        unmount();
      }
    }
  );

  test("allows a contextual chat to start while another chat is running", () => {
    const store = useAgentStore.getState();
    const running = store.createChat({ context: "projects/analytics" });
    store.setChatStatus(running.id, "running");
    mocks.pageResource = {
      kind: "project",
      name: "projects/orders",
      project: "projects/orders",
    };
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    expect(document.body.querySelector('[data-agent-contextual-start="project"]')).toBeInstanceOf(HTMLElement);
    const suggestion = document.body.querySelector(
      '[data-agent-contextual-suggestion]'
    ) as HTMLButtonElement;
    expect(suggestion.disabled).toBe(false);
    act(() => suggestion.click());
    const current = useAgentStore.getState().getChat(
      useAgentStore.getState().currentChatId
    );
    expect(current?.id).not.toBe(running.id);
    expect(current?.context).toBe("projects/orders");
    expect(useAgentStore.getState().getChat(running.id)?.status).toBe("running");
    unmount();
  });

  test("allows a new chat and switching back while a chat is running", () => {
    const store = useAgentStore.getState();
    const running = store.createChat({ context: "projects/orders" });
    store.setChatStatus(running.id, "running");
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    const newChat = document.body.querySelector(
      '[data-agent-window-header] [aria-label="agent.new-chat"]'
    ) as HTMLButtonElement;
    expect(newChat.disabled).toBe(false);
    act(() => newChat.click());
    const nextChatId = useAgentStore.getState().currentChatId;
    expect(nextChatId).not.toBe(running.id);
    expect(useAgentStore.getState().getChat(running.id)?.status).toBe("running");

    const runningChatRow = document.body.querySelector(
      `[data-agent-chat-row="${running.id}"] button`
    ) as HTMLButtonElement;
    expect(runningChatRow.disabled).toBe(false);
    expect(
      runningChatRow.querySelector('[aria-label="common.running"]')
    ).toBeInstanceOf(SVGElement);
    act(() => runningChatRow.click());
    expect(useAgentStore.getState().currentChatId).toBe(running.id);
    unmount();
  });

  test("sends an empty-chat suggestion for the current context", () => {
    const chat = useAgentStore.getState().ensureCurrentChat(
      undefined,
      "projects/orders"
    );
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    expect(
      document.body.querySelector('[data-testid="agent-chat"]')
    ).toHaveAttribute("data-context-label", "Order service");
    act(() => {
      (document.body.querySelector('[data-testid="agent-empty-suggestion"]') as HTMLButtonElement).click();
    });
    expect(useAgentStore.getState().getDraft(chat.id).text).toBe("");
    expect(getCurrentQueuedUserMessage()).toMatchObject({
      chatId: chat.id,
      text: "agent.landing-starters.project-open-blockers",
      runMode: "read-only",
      starterId: "project-open-blockers",
    });
    expect(useAgentStore.getState().getMessages(chat.id)).toEqual([]);
    unmount();
  });

  test("does not replace an existing draft with a suggested prompt", () => {
    const store = useAgentStore.getState();
    const chat = store.ensureCurrentChat(undefined, "projects/orders");
    store.setDraft(chat.id, { text: "Unfinished question" });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    act(() => {
      (document.body.querySelector('[data-testid="agent-empty-suggestion"]') as HTMLButtonElement).click();
    });
    expect(store.getDraft(chat.id).text).toBe("Unfinished question");
    unmount();
  });

  test("holds SQL contextual suggestions until Project initialization resolves", () => {
    mocks.pageResource = { kind: "project", name: "projects/orders", project: "projects/orders" };
    const host = sqlHost();
    host.update({ kind: "pending" });
    const view = renderIntoContainer(<AgentWindow />);
    try {
      view.render();
      const suggestion = document.body.querySelector<HTMLButtonElement>("[data-agent-contextual-suggestion]");
      expect(suggestion).not.toBeNull();
      expect(suggestion).toBeDisabled();
      const chats = useAgentStore.getState().chats;
      act(() => suggestion?.click());
      expect(useAgentStore.getState().chats).toEqual(chats);
      expect(getCurrentQueuedUserMessage()).toBeUndefined();
    } finally { view.unmount(); host.cleanup(); }
  });

  test("moves to the selected SQL Project landing without rebinding the running chat", () => {
    const store = useAgentStore.getState();
    const chat = store.createChat({ context: "projects/orders", workspaceName: mocks.workspace.name });
    store.addMessage({ chatId: chat.id, role: "user", content: "Keep investigating" });
    store.setDraft(chat.id, { text: "Unsent Orders draft" });
    store.startChatRun(chat.id);
    const host = sqlHost();
    const view = renderIntoContainer(<AgentWindow />);
    try {
      view.render();
      act(() => host.update({ kind: "ready", snapshot: sqlSnapshot() }));
      const messages = store.getMessages(chat.id);
      mocks.currentContext = "projects/analytics";
      mocks.pageResource = { kind: "project", name: "projects/analytics", project: "projects/analytics" };
      act(() => host.update({ kind: "ready", snapshot: { version: 1, project: "projects/analytics" } }));
      expect(document.body.querySelector('[data-agent-contextual-start="project"]')).not.toBeNull();
      expect(document.body.querySelector("[data-agent-contextual-input]")?.textContent).toContain("Analytics");
      expect(store.getChat(chat.id)).toMatchObject({ context: "projects/orders", status: "running" });
      expect(store.getMessages(chat.id)).toEqual(messages);
      expect(store.getDraft(chat.id).text).toBe("Unsent Orders draft");
      expect(store.chats).toHaveLength(1);
    } finally { view.unmount(); host.cleanup(); }
  });

  test("retains unsent SQL landing drafts with their selected Project", () => {
    const host = sqlHost();
    mocks.pageResource = { kind: "project", name: "projects/orders", project: "projects/orders" };
    host.update({ kind: "ready", snapshot: { version: 1, project: "projects/orders" } });
    const view = renderIntoContainer(<AgentWindow />);
    const prompt = () => document.querySelector<HTMLTextAreaElement>("[data-agent-contextual-input] textarea")!;
    const selectProject = (project: string) => {
      mocks.currentContext = project;
      mocks.pageResource = { kind: "project", name: project, project };
      act(() => host.update({ kind: "ready", snapshot: { version: 1, project } }));
    };
    try {
      view.render();
      const chatCount = useAgentStore.getState().chats.length;
      fireEvent.change(prompt(), { target: { value: "Unsent Orders question" } });
      selectProject("projects/analytics");
      expect(prompt()).toHaveValue("");
      fireEvent.change(prompt(), { target: { value: "Unsent Analytics question" } });
      selectProject("projects/orders");
      expect(prompt()).toHaveValue("Unsent Orders question");
      selectProject("projects/analytics");
      expect(prompt()).toHaveValue("Unsent Analytics question");
      expect(useAgentStore.getState().chats).toHaveLength(chatCount);
    } finally { view.unmount(); host.cleanup(); }
  });

  test.each(["pending", "other-project"])("keeps explicit page help independent of %s SQL scope", (change) => {
    const host = sqlHost();
    host.update({ kind: "ready", snapshot: sqlSnapshot() });
    const view = renderIntoContainer(<AgentWindow />);
    const onStart = vi.fn(() => false);
    let revoke = () => {};
    try {
      view.render();
      act(() => { revoke = openAgentPageHelp({ page: { kind: "global-masking" }, onStart }); });
      fireEvent.change(document.querySelector<HTMLTextAreaElement>("[data-agent-contextual-input] textarea")!, { target: { value: "Explain this exact draft" } });
      if (change === "other-project") {
        mocks.currentContext = "projects/analytics";
        mocks.pageResource = { kind: "project", name: "projects/analytics", project: "projects/analytics" };
      }
      act(() => host.update(change === "pending" ? { kind: "pending" } : { kind: "ready", snapshot: { version: 1, project: "projects/analytics" } }));
      expect(document.querySelector('[data-agent-contextual-start="global-masking"]')).not.toBeNull();
      const send = document.querySelector<HTMLButtonElement>("[data-agent-contextual-input] [data-agent-send]")!;
      expect(send).toBeEnabled();
      act(() => send.click());
      expect(onStart).toHaveBeenCalledWith("Explain this exact draft");
      expect(document.querySelector("[data-agent-contextual-input] textarea")).toHaveValue("Explain this exact draft");
    } finally { act(() => revoke()); view.unmount(); host.cleanup(); }
  });

  test("captures SQL context for the contextual first Send without a database", () => {
    mocks.pageResource = { kind: "project", name: "projects/orders", project: "projects/orders" };
    const host = sqlHost();
    const snapshot: AgentSqlEditorSnapshot = { version: 1, project: "projects/orders" };
    host.update({ kind: "ready", snapshot });
    const view = renderIntoContainer(<AgentWindow />);
    try {
      view.render();
      act(() => document.body.querySelector<HTMLButtonElement>("[data-agent-contextual-suggestion]")?.click());
      expect(getCurrentQueuedUserMessage()?.page.sqlEditor).toEqual(snapshot);
      expect(useAgentStore.getState().getChat(useAgentStore.getState().currentChatId)?.context).toBe("projects/orders");
    } finally { view.unmount(); host.cleanup(); }
  });

  test.each([
    { connected: false, action: "send" },
    { connected: true, action: "send" },
    { connected: false, action: "starter" },
    { connected: true, action: "starter" },
  ] as const)("New Chat starts a separate SQL conversation with connected=$connected through $action", async ({ connected, action }) => {
    const store = useAgentStore.getState();
    const previous = store.createChat({ context: "projects/orders", workspaceName: mocks.workspace.name });
    store.addMessage({ chatId: previous.id, role: "user", content: "Earlier SQL question" });
    store.setDraft(previous.id, { text: "Keep the earlier draft" });
    useAgentStore.setState((state) => ({ chats: state.chats.map((chat) => chat.id === previous.id ? { ...chat, totalTokensUsed: 1234 } : chat) }));
    const previousMessages = structuredClone(store.getMessages(previous.id));
    const previousDraft = structuredClone(store.getDraft(previous.id));
    const count = useAgentStore.getState().chats.length;
    mocks.pageResource = { kind: "project", name: "projects/orders", project: "projects/orders" };
    const snapshot: AgentSqlEditorSnapshot = connected ? sqlSnapshot() : { version: 1, project: "projects/orders" };
    if (connected) mocks.getOrFetchDatabaseMetadata.mockRejectedValueOnce(new Error("Metadata unavailable"));
    const host = sqlHost();
    host.update({ kind: "ready", snapshot });
    const view = renderIntoContainer(<AgentWindow />);
    try {
      view.render();
      act(() => document.querySelector<HTMLButtonElement>('[aria-label="agent.new-chat"]')!.click());
      expect(useAgentStore.getState().currentChatId).toBeNull();
      if (action === "send") {
        fireEvent.change(document.querySelector<HTMLTextAreaElement>("[data-agent-contextual-input] textarea")!, { target: { value: "Write a new SQL statement" } });
        act(() => document.querySelector<HTMLButtonElement>("[data-agent-contextual-input] [data-agent-send]")!.click());
      } else {
        const starter = await waitFor(() => {
          const button = document.querySelector<HTMLButtonElement>('[data-agent-sql-starter="write-query"]');
          expect(button).not.toBeNull();
          return button!;
        });
        act(() => starter.click());
      }
      const currentId = useAgentStore.getState().currentChatId;
      expect(currentId).not.toBe(previous.id);
      expect(useAgentStore.getState().chats).toHaveLength(count + 1);
      expect(store.getChat(currentId)).toMatchObject({ context: "projects/orders", totalTokensUsed: 0 });
      expect(getCurrentQueuedUserMessage()).toMatchObject({
        chatId: currentId,
        text: action === "send" ? "Write a new SQL statement" : "agent.contextual-start.sql-write-query",
        page: { sqlEditor: snapshot },
      });
      expect(store.getMessages(previous.id)).toEqual(previousMessages);
      expect(store.getDraft(previous.id)).toEqual(previousDraft);
      expect(store.getChat(previous.id)?.totalTokensUsed).toBe(1234);
    } finally { view.unmount(); host.cleanup(); }
  });

  test("retries a rejected New Chat submission without creating another empty SQL chat", () => {
    const store = useAgentStore.getState();
    const previous = store.createChat({ context: "projects/orders", workspaceName: mocks.workspace.name });
    store.addMessage({ chatId: previous.id, role: "user", content: "Earlier SQL question" });
    const count = useAgentStore.getState().chats.length;
    mocks.pageResource = { kind: "project", name: "projects/orders", project: "projects/orders" };
    const host = sqlHost();
    host.update({ kind: "ready", snapshot: { version: 1, project: "projects/orders" } });
    const view = renderIntoContainer(<AgentWindow />);
    let restoreQueue = () => {};
    try {
      view.render();
      act(() => document.querySelector<HTMLButtonElement>('[aria-label="agent.new-chat"]')!.click());
      fireEvent.change(document.querySelector<HTMLTextAreaElement>("[data-agent-contextual-input] textarea")!, { target: { value: "Keep my new question" } });
      const current = useAgentStore.getState();
      const enqueue = current.queueUserMessage;
      let rejected = true;
      const queue = vi.fn<typeof enqueue>((request) => {
        if (!rejected) enqueue(request);
      });
      act(() => useAgentStore.setState({ queueUserMessage: queue }));
      restoreQueue = () => act(() => useAgentStore.setState({ queueUserMessage: enqueue }));
      const send = document.querySelector<HTMLButtonElement>("[data-agent-contextual-input] [data-agent-send]")!;
      act(() => send.click());
      const next = useAgentStore.getState().currentChatId;
      expect(queue).toHaveBeenCalledTimes(1);
      expect(next).not.toBe(previous.id);
      expect(useAgentStore.getState().chats).toHaveLength(count + 1);
      expect(getCurrentQueuedUserMessage()).toBeUndefined();
      expect(document.querySelector("[data-agent-contextual-input] textarea")).toHaveValue("Keep my new question");
      rejected = false;
      act(() => send.click());
      expect(queue).toHaveBeenCalledTimes(2);
      expect(useAgentStore.getState().currentChatId).toBe(next);
      expect(useAgentStore.getState().chats).toHaveLength(count + 1);
      expect(getCurrentQueuedUserMessage()).toMatchObject({ chatId: next, text: "Keep my new question" });
      expect(store.getMessages(previous.id)).toHaveLength(1);
    } finally { restoreQueue(); view.unmount(); host.cleanup(); }
  });

  test.each(["pending", "other-project"])("submits explicit page help without ambient %s SQL context", (change) => {
    const host = sqlHost();
    host.update({ kind: "ready", snapshot: sqlSnapshot() });
    const view = renderIntoContainer(<AgentWindow />);
    let revoke = () => {};
    try {
      view.render();
      act(() => { revoke = openAgentPageHelp({ page: { kind: "global-masking" } }); });
      act(() => host.update(change === "pending" ? { kind: "pending" } : { kind: "ready", snapshot: { version: 1, project: "projects/analytics" } }));
      act(() => document.querySelector<HTMLButtonElement>("[data-agent-contextual-suggestion]")?.click());
      expect(getCurrentQueuedUserMessage()).toMatchObject({ text: "agent.contextual-start.masking-global-effect" });
      expect(getCurrentQueuedUserMessage()?.page.sqlEditor).toBeUndefined();
      expect(useAgentStore.getState().getChat(useAgentStore.getState().currentChatId)?.context).toBe(mocks.workspace.name);
    } finally { act(() => revoke()); view.unmount(); host.cleanup(); }
  });

  test("keeps an SQL landing draft when queue admission is rejected", () => {
    const host = sqlHost();
    mocks.pageResource = { kind: "project", name: "projects/orders", project: "projects/orders" };
    host.update({ kind: "ready", snapshot: { version: 1, project: "projects/orders" } });
    const view = renderIntoContainer(<AgentWindow />);
    const queue = vi.spyOn(useAgentStore.getState(), "queueUserMessage").mockImplementation(() => {});
    try {
      view.render();
      fireEvent.change(document.querySelector<HTMLTextAreaElement>("[data-agent-contextual-input] textarea")!, { target: { value: "Keep my question" } });
      act(() => document.querySelector<HTMLButtonElement>("[data-agent-contextual-input] [data-agent-send]")?.click());
      expect(queue).toHaveBeenCalled();
      expect(document.querySelector("[data-agent-contextual-input] textarea")).toHaveValue("Keep my question");
      expect(getCurrentQueuedUserMessage()).toBeUndefined();
    } finally { queue.mockRestore(); view.unmount(); host.cleanup(); }
  });

  test.each([false, true])("Ask next freezes its source SQL snapshot and rejects mismatches=%s", (mismatch) => {
    const store = useAgentStore.getState();
    const original = sqlSnapshot();
    const live = sqlSnapshot("projects/orders/instances/secondary/databases/shared");
    const chat = store.createChat({ context: "projects/orders", page: { path: "/sql-editor", title: "SQL Editor", sqlEditor: live } });
    store.addMessage({ chatId: chat.id, role: "user", content: "Original question", metadata: { sqlEditor: original } });
    const answer = store.addMessage({ chatId: chat.id, role: "assistant", content: "Original answer", metadata: { route: "/sql-editor", sqlEditor: mismatch ? live : original } })!;
    const host = sqlHost();
    host.update({ kind: "ready", snapshot: live });
    const view = renderIntoContainer(<AgentWindow />);
    try {
      view.render();
      act(() => document.body.querySelector<HTMLButtonElement>('[data-testid="agent-continue-with-source"]')?.click());
      if (mismatch) expect(getCurrentQueuedUserMessage()).toBeUndefined();
      else {
        expect(getCurrentQueuedUserMessage()?.page.sqlEditor).toEqual(original);
        expect(getCurrentQueuedUserMessage()?.followUpSourceId).toBe(answer.id);
      }
    } finally { view.unmount(); host.cleanup(); }
  });

  test("queues a response follow-up to send immediately", () => {
    const store = useAgentStore.getState();
    const chat = store.ensureCurrentChat(undefined, "projects/orders");
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    act(() => {
      document.body
        .querySelector<HTMLButtonElement>('[data-testid="agent-continue-action"]')
        ?.click();
    });
    expect(store.getDraft(chat.id).text).toBe("");
    expect(getCurrentQueuedUserMessage()).toMatchObject({
      chatId: chat.id,
      text: "What should I review next?",
      runMode: "default",
    });
    expect(store.getMessages(chat.id)).toEqual([]);
    unmount();
  });

  test("Continue preserves the diagnostic chat capability after completion", () => {
    const store = useAgentStore.getState();
    const resource = { kind: "plan" as const, name: "projects/orders/plans/7", project: "projects/orders", label: "projects/orders/plans/7" };
    const capability = { kind: "diagnostic" as const, resource };
    const chat = store.createChat({ context: resource.project, capability });
    store.startChatRun(chat.id, { path: "/projects/orders/plans/7", title: "Plan" });
    store.finishChatRun(chat.id);
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();
    act(() => {
      document.body.querySelector<HTMLButtonElement>('[data-testid="agent-continue-action"]')?.click();
    });
    expect(getCurrentQueuedUserMessage()).toMatchObject({ chatId: chat.id, text: "What should I review next?" });
    expect(store.getChat(chat.id)?.capability).toEqual(capability);
    unmount();
  });

  test("keeps the referenced project bound when sending a follow-up", () => {
    const store = useAgentStore.getState();
    const chat = store.ensureCurrentChat(undefined, "projects/orders");
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    act(() => {
      document.body
        .querySelector<HTMLButtonElement>(
          '[data-testid="agent-continue-with-project"]'
        )
        ?.click();
    });
    expect(store.getDraft(chat.id).text).toBe("");
    expect(getCurrentQueuedUserMessage()).toMatchObject({
      chatId: chat.id,
      text: "@Orders What should I review next?",
      runMode: "default",
      resourceReferences: [
        {
          kind: "project",
          name: "projects/orders",
          project: "projects/orders",
          label: "Orders",
        },
      ],
    });
    expect(store.getMessages(chat.id)).toEqual([]);
    unmount();
  });

  test("queues a response follow-up immediately without replacing an existing draft", () => {
    const store = useAgentStore.getState();
    const chat = store.ensureCurrentChat(undefined, "projects/orders");
    store.setDraft(chat.id, { text: "Unfinished question" });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    act(() => {
      document.body
        .querySelector<HTMLButtonElement>(
          '[data-testid="agent-continue-action"]'
        )
        ?.click();
    });
    expect(store.getDraft(chat.id).text).toBe("Unfinished question");
    expect(getCurrentQueuedUserMessage()).toMatchObject({
      chatId: chat.id,
      text: "What should I review next?",
      runMode: "default",
    });
    unmount();
  });

  test("queues an older answer's follow-up source without replacing the composer draft", () => {
    const store = useAgentStore.getState();
    const chat = store.ensureCurrentChat(undefined, "projects/orders");
    store.addMessage({ chatId: chat.id, role: "user", content: "Query contacts" });
    const source = store.addMessage({
      chatId: chat.id,
      role: "assistant",
      content: "Contacts returned.",
      metadata: { route: "/projects/orders/databases/contacts" },
    })!;
    store.addMessage({ chatId: chat.id, role: "user", content: "Query employees" });
    store.addMessage({ chatId: chat.id, role: "assistant", content: "Employees returned." });
    store.setDraft(chat.id, { text: "Keep my unsent draft." });
    const draft = structuredClone(store.getDraft(chat.id));
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    const previousTitle = document.title;
    document.title = "Employees";

    try {
      render();
      act(() => document.body.querySelector<HTMLButtonElement>(
        '[data-testid="agent-continue-with-source"]'
      )?.click());
      expect(getCurrentQueuedUserMessage()).toMatchObject({
        chatId: chat.id,
        text: "How can I request access to unmasked data?",
        followUpSourceId: source.id,
        page: { path: "/projects/orders/databases/contacts", title: "" },
      });
      expect(getCurrentQueuedUserMessage()?.page.sqlEditor).toBeUndefined();
      expect(store.getDraft(chat.id)).toEqual(draft);
    } finally {
      document.title = previousTitle;
      unmount();
    }
  });

  test.each([
    {
      name: "project-only",
      draft: { text: "", project: { name: "projects/analytics", title: "Analytics" } },
    },
    {
      name: "resource-only",
      draft: {
        text: "",
        resource: { kind: "project", name: "projects/analytics", project: "projects/analytics", label: "Analytics" },
      },
    },
    {
      name: "mention",
      draft: {
        text: "@Analytics Unfinished question",
        mentions: [{
          resource: { kind: "project", name: "projects/analytics", project: "projects/analytics", label: "Analytics" },
          range: { start: 0, end: 10 },
        }],
      },
    },
  ] satisfies { name: string; draft: AgentDraft }[])(
    "sends a bound response follow-up independently of a $name draft",
    ({ draft }) => {
      const store = useAgentStore.getState();
      const chat = store.ensureCurrentChat(undefined, "projects/orders");
      store.setDraft(chat.id, draft);
      const originalDraft = structuredClone(store.getDraft(chat.id));
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      render();

      try {
        act(() => {
          document.body.querySelector<HTMLButtonElement>(
            '[data-testid="agent-continue-with-project"]'
          )?.click();
        });
        expect(getCurrentQueuedUserMessage()).toMatchObject({
          chatId: chat.id,
          text: "@Orders What should I review next?",
          runMode: "default",
          resourceReferences: [{
            kind: "project",
            name: "projects/orders",
            project: "projects/orders",
            label: "Orders",
          }],
        });
        expect(store.getDraft(chat.id)).toEqual(originalDraft);
        expect(store.getMessages(chat.id)).toEqual([]);
      } finally {
        unmount();
      }
    }
  );

  test.each(["running", "awaiting_user", "archived", "queued"] as const)(
    "blocks a response follow-up for a %s chat without changing its draft",
    (state) => {
      const store = useAgentStore.getState();
      const chat = store.ensureCurrentChat(undefined, "projects/orders");
      store.setDraft(chat.id, { text: "Keep this draft" });
      if (state === "queued") {
        store.queueUserMessage({
          chatId: chat.id,
          text: "An already queued question",
          page: { path: "/projects/orders", title: "Orders" },
        });
      } else {
        useAgentStore.setState((current) => ({
          chats: current.chats.map((entry) => entry.id !== chat.id
            ? entry
            : state === "archived"
              ? { ...entry, archived: true }
              : { ...entry, status: state }),
        }));
      }
      const queued = getCurrentQueuedUserMessage();
      const draft = structuredClone(store.getDraft(chat.id));
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      render();

      try {
        act(() => {
          document.body.querySelector<HTMLButtonElement>(
            '[data-testid="agent-continue-action"]'
          )?.click();
        });
        expect(getCurrentQueuedUserMessage()).toEqual(queued);
        expect(store.getDraft(chat.id)).toEqual(draft);
        expect(store.getMessages(chat.id)).toEqual([]);
      } finally {
        unmount();
      }
    }
  );

  test("does not replace a queued response follow-up", () => {
    const store = useAgentStore.getState();
    const chat = store.ensureCurrentChat(undefined, "projects/orders");
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    act(() => {
      document.body
        .querySelector<HTMLButtonElement>('[data-testid="agent-continue-action"]')
        ?.click();
    });
    const queued = getCurrentQueuedUserMessage();
    act(() => {
      document.body
        .querySelector<HTMLButtonElement>(
          '[data-testid="agent-continue-with-project"]'
        )
        ?.click();
    });
    expect(getCurrentQueuedUserMessage()).toEqual(queued);
    unmount();
  });

  test("uses the compact rail below the roomy agent-window width", () => {
    useAgentStore.setState({ size: { width: 700, height: 450 } });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    expect(
      document.body.querySelector("[data-agent-compact-rail]")
    ).toBeInstanceOf(HTMLElement);
    expect(
      document.body.querySelector("[data-agent-chat-sidebar]")
    ).toBeNull();

    unmount();
  });

  test("does not render a sidebar resize handle in compact view", () => {
    useAgentStore.setState({ size: { width: 700, height: 450 } });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    expect(
      document.body.querySelector("[data-agent-sidebar-resize]")
    ).toBeNull();

    unmount();
  });

  test("keeps the compact rail at the 480px agent-window boundary", () => {
    useAgentStore.setState({ size: { width: 480, height: 450 } });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      expect(
        document.body.querySelector("[data-agent-compact-rail]")
      ).toBeInstanceOf(HTMLElement);
      expect(
        document.body.querySelector("[data-agent-mobile-chat-list]")
      ).toBeNull();
    } finally {
      unmount();
    }
  });

  test("moves keyboard focus from the opener to Agent, the launcher and back", () => {
    const opener = document.createElement("button");
    document.body.append(opener);
    opener.focus();
    const {render,unmount} = renderIntoContainer(<AgentWindow />);
    render();
    try {
      expect(document.querySelector("div[data-agent-window]")).toHaveFocus();
      act(()=> screen.getByRole("button",{name:"agent.minimize"}).click());
      const launcher = screen.getByRole("button",{name:"agent.self"});
      expect(launcher).toHaveFocus();
      act(()=>launcher.click());
      expect(document.querySelector("div[data-agent-window]")).toHaveFocus();
      act(()=>screen.getByRole("button",{name:"agent.close"}).click());
      expect(opener).toHaveFocus();
    } finally {
      unmount();
    }
  });

  test("adapts history to the Agent width until the user chooses, then restores the choice across layouts and reloads", () => {
    const store = useAgentStore.getState();
    store.resetPreferences();
    const resize = (width: number) => act(() => useAgentStore.setState({size: {width, height: 500}}));
    const sidebar = () => document.querySelector("[data-agent-chat-sidebar]");
    const chats = () => screen.getByRole("button", {name:"agent.chat-list-label"});
    resize(750);
    const {render, unmount} = renderIntoContainer(<AgentWindow />);
    render();
    try {
      expect(sidebar()).toBeNull();
      resize(800);
      expect(sidebar()).toBeInTheDocument();
      resize(750);
      act(() => chats().click());
      expect(sidebar()).toBeInTheDocument();
      expect(chats()).toHaveAttribute("aria-expanded","true");
      resize(640);
      expect(sidebar()).toBeNull();
      act(() => chats().click());
      expect(document.querySelector("[data-agent-compact-drawer]")).toBeInTheDocument();
      resize(390);
      expect(sidebar()).toBeNull();
      act(() => chats().click());
      act(() => screen.getByRole("button",{name:"common.back"}).click());
      resize(750);
      expect(sidebar()).toBeInTheDocument();
      act(() => chats().click());
      resize(1000);
      expect(sidebar()).toBeNull();
      act(() => {
        useAgentStore.setState({preferences:store.preferences});
        store.syncPreferences();
      });
      expect(useAgentStore.getState().preferences.historyVisible).toBe(false);
      act(() => store.resetPreferences());
      expect(sidebar()).toBeInTheDocument();
    } finally {
      unmount();
    }
  });

  test("shows navigation rail, chat list, and conversation together when the agent window has room", () => {
    useAgentStore.setState({ size: { width: 750, height: 450 } });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      const body = document.body.querySelector("[data-agent-window-body]");
      const rail = document.querySelector("[data-agent-compact-rail]");
      const list = body?.querySelector("[data-agent-chat-sidebar]");
      const panels = body?.querySelector("[data-agent-chat-panels]");
      expect(rail).toBeInstanceOf(HTMLElement);
      expect(list).toBeInstanceOf(HTMLElement);
      expect(panels).toBeInstanceOf(HTMLElement);
      expect(rail).not.toContainElement(list as HTMLElement);
      expect(body?.querySelector("[data-agent-compact-drawer]")).toBeNull();
    } finally {
      unmount();
    }
  });

  test.each([750, 700, 480])("uses shared compact utility controls in the %ipx navigation rail", (width) => {
    useAgentStore.setState({ size: { width, height: 450 } });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      const rail = document.body.querySelector("[data-agent-compact-rail]")!;
      const controls = rail.querySelectorAll<HTMLButtonElement>("button");
      expect(controls).toHaveLength(2);
      for (const control of controls) {
        expect(control).toHaveClass("h-7", "hover:bg-control-bg");
        expect(control).not.toHaveClass("h-6", "text-control-light", "hover:bg-control-bg-hover");
        expect(control.querySelector("svg")).toHaveAttribute("width", "16");
        expect(control.querySelector("svg")).toHaveAttribute("height", "16");
        expect(control.querySelector("svg")).toHaveAttribute("aria-hidden", "true");
      }
      const newChat = screen.getByRole("button", { name: "agent.new-chat" });
      expect(newChat).toHaveClass("text-control");
      expect(newChat.querySelector("svg")).toHaveClass("lucide-square-pen");
      const archived = within(rail as HTMLElement).getByRole("button", { name: "agent.archived-only-chats" });
      expect(archived).toHaveClass("text-control");
      act(() => archived.click());
      expect(archived).toHaveClass("bg-accent/10", "text-accent");
      expect(archived).toHaveAttribute("aria-expanded", "true");
    } finally {
      unmount();
    }
  });

  test("switches the persistent chat list between active and archived chats from the rail", () => {
    useAgentStore.setState({ size: { width: 750, height: 450 } });
    const archivedChat = useAgentStore.getState().createChat({
      title: "Archived analytics",
      context: "projects/analytics",
      archived: true,
      select: false,
    });
    const activeChatId = useAgentStore.getState().currentChatId!;

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      const rail = document.body.querySelector("[data-agent-compact-rail]");
      const archiveButton = rail?.querySelector(
        '[aria-label="agent.archived-only-chats"]'
      ) as HTMLButtonElement;
      const chatsButton = rail?.querySelector(
        '[aria-label="agent.chat-list-label"]'
      ) as HTMLButtonElement;
      expect(archiveButton).toBeInstanceOf(HTMLButtonElement);
      expect(chatsButton).toBeInstanceOf(HTMLButtonElement);

      act(() => archiveButton.click());
      const archivedList = document.body.querySelector(
        "[data-agent-chat-sidebar]"
      );
      expect(archivedList?.textContent).toContain("agent.archived-only-chats");
      expect(
        archivedList?.querySelector(`[data-agent-chat-row="${archivedChat.id}"]`)
      ).toBeInstanceOf(HTMLElement);
      expect(
        archivedList?.querySelector(`[data-agent-chat-row="${activeChatId}"]`)
      ).toBeNull();
      expect(archivedList?.querySelector('[aria-label="agent.new-chat"]')).toBeNull();
      expect(archivedList?.querySelector("[data-agent-new-chat-for-context]")).toBeNull();

      act(() => chatsButton.click());
      const activeList = document.body.querySelector("[data-agent-chat-sidebar]");
      expect(activeList?.querySelector(`[data-agent-chat-row="${activeChatId}"]`)).toBeInstanceOf(
        HTMLElement
      );
      expect(activeList?.querySelector(`[data-agent-chat-row="${archivedChat.id}"]`)).toBeNull();
      expect(document.body.querySelector("[data-agent-compact-drawer]")).toBeNull();
    } finally {
      unmount();
    }
  });

  test.each([
    ["large", 750],
    ["compact", 700],
  ])("highlights the selected %s rail destination", async (_name, width) => {
    useAgentStore.setState({ size: { width, height: 450 } });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      const rail = document.body.querySelector("[data-agent-compact-rail]");
      const chatsButton = rail?.querySelector(
        '[aria-label="agent.chat-list-label"]'
      ) as HTMLButtonElement;
      const archiveButton = rail?.querySelector(
        '[aria-label="agent.archived-only-chats"]'
      ) as HTMLButtonElement;

      if (width === 750) {
        expect(chatsButton).toHaveAttribute("aria-expanded", "true");
      } else {
        expect(chatsButton).toHaveAttribute("aria-expanded","false");
      }
      expect(archiveButton).toHaveAttribute("aria-expanded","false");

      act(() => archiveButton.click());
      expect(chatsButton).toHaveAttribute("aria-expanded","false");
      expect(archiveButton).toHaveAttribute("aria-expanded", "true");

      if (width === 700) {
        const closeButton = document.body.querySelector(
          '[data-agent-compact-drawer] [aria-label="agent.close"]'
        ) as HTMLButtonElement;
        expect(closeButton).toHaveClass("h-7", "text-control");
        expect(closeButton.querySelector("svg")).toHaveClass("lucide-x");
        expect(closeButton.querySelector("svg")).toHaveAttribute("width", "16");
        await act(async () => {
          closeButton.click();
          await Promise.resolve();
        });
        expect(archiveButton).toHaveAttribute("aria-expanded","false");
        expect(useAgentStore.getState().visible).toBe(true);
      }
    } finally {
      unmount();
    }
  });

  test.each([
    ["large", 750],
    ["compact", 700],
  ])("creates an active chat from the archived %s rail", async (_name, width) => {
    useAgentStore.setState({ size: { width, height: 450 } });
    const archivedChat = useAgentStore.getState().createChat({
      title: "Archived analytics",
      context: "projects/analytics",
      archived: true,
      select: false,
    });
    const previousChatId = useAgentStore.getState().currentChatId;

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      const rail = document.body.querySelector("[data-agent-compact-rail]");
      const archiveButton = rail?.querySelector(
        '[aria-label="agent.archived-only-chats"]'
      ) as HTMLButtonElement;
      const newChatButton = document.querySelector(
        '[aria-label="agent.new-chat"]'
      ) as HTMLButtonElement;
      expect(newChatButton).toBeInstanceOf(HTMLButtonElement);

      act(() => archiveButton.click());
      expect(document.querySelector('[aria-label="agent.new-chat"]')).toBe(
        newChatButton
      );

      await act(async () => {
        newChatButton.click();
        await Promise.resolve();
      });

      expect(document.body.querySelector('[data-agent-contextual-start="project"]')).toBeInstanceOf(HTMLElement);
      act(() => {
        (document.body.querySelector('[data-agent-contextual-suggestion]') as HTMLButtonElement).click();
      });

      const currentChatId = useAgentStore.getState().currentChatId;
      expect(currentChatId).not.toBe(previousChatId);
      expect(useAgentStore.getState().getChat(currentChatId!)?.archived).toBe(
        false
      );
      if (width === 750) {
        const list = document.body.querySelector("[data-agent-chat-sidebar]");
        expect(list?.querySelector(`[data-agent-chat-row="${currentChatId}"]`)).toBeInstanceOf(
          HTMLElement
        );
        expect(list?.querySelector(`[data-agent-chat-row="${archivedChat.id}"]`)).toBeNull();
      } else {
        expect(document.body.querySelector("[data-agent-compact-drawer]")).toBeNull();
        const chatsButton = rail?.querySelector(
          '[aria-label="agent.chat-list-label"]'
        ) as HTMLButtonElement;
        await act(async () => {
          chatsButton.click();
          await Promise.resolve();
        });
        expect(
          document.body.querySelector(
            `[data-agent-compact-drawer] [data-agent-chat-row="${currentChatId}"]`
          )
        ).toBeInstanceOf(HTMLElement);
      }
    } finally {
      unmount();
    }
  });

  test("keeps the current conversation selected while the large rail switches list modes", () => {
    useAgentStore.setState({ size: { width: 750, height: 450 } });
    const activeChatId = useAgentStore.getState().currentChatId!;
    useAgentStore.getState().createChat({
      title: "Archived analytics",
      context: "projects/analytics",
      archived: true,
      select: false,
    });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      const rail = document.body.querySelector("[data-agent-compact-rail]");
      const archiveButton = rail?.querySelector(
        '[aria-label="agent.archived-only-chats"]'
      ) as HTMLButtonElement;
      const chatsButton = rail?.querySelector(
        '[aria-label="agent.chat-list-label"]'
      ) as HTMLButtonElement;

      act(() => archiveButton.click());
      expect(useAgentStore.getState().currentChatId).toBe(activeChatId);
      expect(document.body.querySelector("[data-agent-chat-panels]")).not.toHaveAttribute(
        "aria-hidden"
      );
      expect(document.body.querySelector("[data-agent-compact-drawer]")).toBeNull();

      act(() => chatsButton.click());
      expect(useAgentStore.getState().currentChatId).toBe(activeChatId);
      expect(
        document.body.querySelector(
          `[data-agent-chat-row="${activeChatId}"] [aria-current="true"]`
        )
      ).toBeInstanceOf(HTMLButtonElement);
    } finally {
      unmount();
    }
  });

  test.each([1200, 700, 390])("restores the viewed archived chat into active chats at %ipx", async (width) => {
    vi.stubGlobal("innerWidth", Math.max(width, 390));
    useAgentStore.setState({ size: { width, height: 600 } });
    const store = useAgentStore.getState();
    const archivedChat = store.createChat({
      title: "Saved discussion",
      context: "projects/orders",
      workspaceName: mocks.workspace.name,
      archived: true,
      select: false,
    });
    const otherArchivedChat = store.createChat({
      title: "Other archived discussion",
      context: "projects/orders",
      workspaceName: mocks.workspace.name,
      archived: true,
      select: false,
    });
    store.addMessage({ chatId: archivedChat.id, role: "user", content: "Review the database settings" });
    store.setDraft(archivedChat.id, { text: "Saved unsent question" });
    const messages = store.getMessages(archivedChat.id);
    const chatCount = useAgentStore.getState().chats.length;
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      if (width === 390) {
        act(() => screen.getByRole("button", { name: "agent.chat-list-label" }).click());
      }
      await act(async () => {
        screen.getByRole("button", { name: "agent.archived-only-chats" }).click();
        await Promise.resolve();
      });
      const row = document.body.querySelector(`[data-agent-chat-row="${archivedChat.id}"]`);
      const chatButton = row?.querySelector<HTMLButtonElement>("button");
      expect.soft(chatButton).toHaveAccessibleName("Saved discussion");
      expect.soft(chatButton).toHaveAttribute("title", "Saved discussion");
      act(() => row?.querySelector<HTMLButtonElement>("button")?.click());

      expect(useAgentStore.getState().currentChatId).toBe(archivedChat.id);
      const notice = screen.getByRole("status");
      expect(notice).toHaveTextContent("agent.chat-archived-notice");
      const restoreButton = notice.parentElement?.querySelector<HTMLButtonElement>("button");
      expect(restoreButton).toHaveAccessibleName("agent.unarchive-chat");
      expectRegularAgentCommand(restoreButton, true);
      expect(restoreButton).toHaveClass("border", "border-control-border", "bg-background", "text-control");
      expect(store.getMessages(archivedChat.id)).toEqual(messages);
      expect(store.getDraft(archivedChat.id)?.text).toBe("Saved unsent question");

      act(() => restoreButton?.click());

      expect(useAgentStore.getState().currentChatId).toBe(archivedChat.id);
      expect(store.getChat(archivedChat.id)?.archived).toBe(false);
      expect(store.getChat(otherArchivedChat.id)?.archived).toBe(true);
      expect(store.getMessages(archivedChat.id)).toEqual(messages);
      expect(store.getDraft(archivedChat.id)?.text).toBe("Saved unsent question");
      expect(useAgentStore.getState().chats).toHaveLength(chatCount);
      expect(getCurrentQueuedUserMessage()).toBeUndefined();
      expect(screen.queryByRole("status")).toBeNull();

      if (width < 750) {
        await act(async () => {
          screen.getByRole("button", { name: "agent.chat-list-label" }).click();
          await Promise.resolve();
        });
      }
      const restoredRow = document.body.querySelector(`[data-agent-chat-row="${archivedChat.id}"]`);
      expect(restoredRow?.querySelector('[aria-current="true"]')).toBeInstanceOf(HTMLButtonElement);
      expect(document.body.querySelector(`[data-agent-chat-row="${otherArchivedChat.id}"]`)).toBeNull();
    } finally {
      unmount();
    }
  });

  describe.each(["page help", "queued message"] as const)("after %s", (source) => {
    test.each([1200, 700, 390])("keeps the archived list when selecting an archived chat at %ipx", async (width) => {
      vi.stubGlobal("innerWidth", width === 390 ? 390 : 1600);
      useAgentStore.setState({ size: { width, height: 600 } });
      const store = useAgentStore.getState();
      const archivedChat = store.createChat({
        title: "Saved discussion",
        context: "projects/orders",
        workspaceName: mocks.workspace.name,
        select: false,
      });
      store.addMessage({ chatId: archivedChat.id, role: "user", content: "Review the database settings" });
      if (source === "queued message") {
        store.queueUserMessage({
          chatId: archivedChat.id,
          text: "Saved queued question",
          page: { path: "/projects/orders", title: "Order service" },
        });
      }
      store.archiveChat(archivedChat.id);
      const messages = store.getMessages(archivedChat.id);
      const queuedMessage = useAgentStore.getState().queuedUserMessagesByChatId[archivedChat.id];
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      let revoke = () => {};
      render();

      try {
        if (source === "page help") {
          act(() => { revoke = openAgentPageHelp({ page: { kind: "global-masking" } }); });
        }
        if (width === 390) {
          act(() => screen.getByRole("button", { name: "agent.chat-list-label" }).click());
        }
        await act(async () => {
          screen.getByRole("button", { name: "agent.archived-only-chats" }).click();
          await Promise.resolve();
        });
        const row = document.body.querySelector(`[data-agent-chat-row="${archivedChat.id}"]`);
        expect(row).toBeInstanceOf(HTMLElement);
        act(() => row?.querySelector<HTMLButtonElement>("button")?.click());

        expect(useAgentStore.getState().currentChatId).toBe(archivedChat.id);
        expect(screen.getByRole("status")).toHaveTextContent("agent.chat-archived-notice");
        if (width === 390) {
          act(() => screen.getByRole("button", { name: "agent.chat-list-label" }).click());
        } else if (width === 700) {
          act(() => useAgentStore.setState({ size: { width: 1200, height: 600 } }));
        }

        const expectArchivedSelection = () => {
          const selectedRow = document.body.querySelector(`[data-agent-chat-row="${archivedChat.id}"]`);
          expect(selectedRow?.querySelector('[aria-current="true"]')).toBeInstanceOf(HTMLButtonElement);
          expect(store.getChat(archivedChat.id)?.archived).toBe(true);
          expect(store.getMessages(archivedChat.id)).toEqual(messages);
          expect(useAgentStore.getState().queuedUserMessagesByChatId[archivedChat.id]).toEqual(queuedMessage);
        };
        expectArchivedSelection();

        act(() => store.toggle());
        act(() => store.open());
        if (width === 390) {
          act(() => screen.getByRole("button", { name: "agent.chat-list-label" }).click());
        }
        expectArchivedSelection();
      } finally {
        act(() => revoke());
        unmount();
      }
    });
  });

  test("keeps an unrelated active conversation selected when restoring and deleting archived chats", async () => {
    useAgentStore.setState({ size: { width: 750, height: 450 } });
    const activeChatId = useAgentStore.getState().currentChatId!;
    const restoredChat = useAgentStore.getState().createChat({
      title: "Restore analytics",
      archived: true,
      select: false,
    });
    const deletedChat = useAgentStore.getState().createChat({
      title: "Delete analytics",
      archived: true,
      select: false,
    });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      const rail = document.body.querySelector("[data-agent-compact-rail]");
      act(() =>
        (
          rail?.querySelector(
            '[aria-label="agent.archived-only-chats"]'
          ) as HTMLButtonElement
        ).click()
      );

      const openRowMenu = async (chatId: string) => {
        const menuButton = document.body.querySelector(
          `[data-agent-chat-row="${chatId}"] [data-agent-archived-chat-menu]`
        ) as HTMLButtonElement;
        await act(async () => {
          menuButton.click();
          await Promise.resolve();
        });
      };

      await openRowMenu(restoredChat.id);
      act(() =>
        (
          getLayerRoot("agent").querySelector(
            "[data-agent-unarchive-chat]"
          ) as HTMLElement
        ).click()
      );
      expect(useAgentStore.getState().getChat(restoredChat.id)?.archived).toBe(
        false
      );
      expect(useAgentStore.getState().currentChatId).toBe(activeChatId);

      await openRowMenu(deletedChat.id);
      act(() =>
        (
          getLayerRoot("agent").querySelector(
            "[data-agent-delete-chat]"
          ) as HTMLElement
        ).click()
      );
      const confirmation = deleteChatConfirmation()!;
      const confirmButton = Array.from(
        confirmation.querySelectorAll("button")
      ).find((button) => button.textContent === "common.delete");
      act(() => confirmButton?.click());

      expect(useAgentStore.getState().getChat(deletedChat.id)).toBeNull();
      expect(useAgentStore.getState().currentChatId).toBe(activeChatId);

      act(() =>
        (
          rail?.querySelector('[aria-label="agent.chat-list-label"]') as HTMLButtonElement
        ).click()
      );
      expect(
        document.body.querySelector(
          `[data-agent-chat-row="${activeChatId}"] [aria-current="true"]`
        )
      ).toBeInstanceOf(HTMLButtonElement);
    } finally {
      unmount();
    }
  });

  test("keeps an unrelated active conversation selected when unarchiving all chats", async () => {
    useAgentStore.setState({ size: { width: 750, height: 450 } });
    const activeChatId = useAgentStore.getState().currentChatId!;
    useAgentStore.getState().createChat({
      title: "Archived analytics",
      archived: true,
      select: false,
    });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      act(() =>
        (
          document.body.querySelector(
            '[data-agent-compact-rail] [aria-label="agent.archived-only-chats"]'
          ) as HTMLButtonElement
        ).click()
      );
      const menuButton = document.body.querySelector(
        '[data-agent-chat-sidebar-actions] [aria-label="common.more"]'
      ) as HTMLButtonElement;
      await act(async () => {
        menuButton.click();
        await Promise.resolve();
      });
      act(() =>
        (
          getLayerRoot("agent").querySelector(
            "[data-agent-unarchive-all-chats]"
          ) as HTMLElement
        ).click()
      );

      expect(useAgentStore.getState().currentChatId).toBe(activeChatId);
    } finally {
      unmount();
    }
  });

  test("warns before deleting archived recovery evidence and keeps the active conversation selected", async () => {
    useAgentStore.setState({ size: { width: 750, height: 450 } });
    const activeChatId = useAgentStore.getState().currentChatId!;
    const archivedChat = useAgentStore.getState().createChat({
      title: "Archived analytics",
      archived: true,
      select: false,
    });
    const { normalizeAgentApiAttempts } = await import("../logic/apiAttempt");
    const [reviewed] = normalizeAgentApiAttempts([null], archivedChat.id)!;
    useAgentStore.setState(s => {s.chats.find(c=>c.id===archivedChat.id)!.apiAttempts=[{...reviewed,reviewedExternallyAt:10}];});
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      act(() =>
        (
          document.body.querySelector(
            '[data-agent-compact-rail] [aria-label="agent.archived-only-chats"]'
          ) as HTMLButtonElement
        ).click()
      );
      const menuButton = document.body.querySelector(
        '[data-agent-chat-sidebar-actions] [aria-label="common.more"]'
      ) as HTMLButtonElement;
      await act(async () => {
        menuButton.click();
        await Promise.resolve();
      });
      act(() =>
        (
          getLayerRoot("agent").querySelector(
            "[data-agent-delete-all-chats]"
          ) as HTMLElement
        ).click()
      );
      const confirmation = getLayerRoot("agent").querySelector(
        "[data-agent-delete-all-chats-confirmation]"
      ) as HTMLElement;
      expect(confirmation).toHaveTextContent("agent.api-recovery.delete-warning");
      act(() => within(confirmation).getByRole("button", { name: "common.delete" }).click());

      expect(useAgentStore.getState().getChat(archivedChat.id)).toBeNull();
      expect(useAgentStore.getState().currentChatId).toBe(activeChatId);
    } finally {
      unmount();
    }
  });

  test("keeps an unrelated archived conversation selected when archiving active chats", async () => {
    useAgentStore.setState({ size: { width: 750, height: 450 } });
    const firstActiveChatId = useAgentStore.getState().currentChatId!;
    useAgentStore.getState().createChat({
      title: "Second active",
      select: false,
    });
    const archivedChat = useAgentStore.getState().createChat({
      title: "Archived analytics",
      archived: true,
    });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      await selectChatMenuAction(firstActiveChatId, "[data-agent-archive-chat]");
      const confirmation = getLayerRoot("agent").querySelector(
        "[data-agent-archive-chat-confirmation]"
      ) as HTMLElement;
      await act(async () => {
        Array.from(confirmation.querySelectorAll("button"))
          .find((button) => button.textContent === "common.archive")!
          .click();
      });
      expect(useAgentStore.getState().currentChatId).toBe(archivedChat.id);

      const menuButton = document.body.querySelector(
        '[data-agent-chat-sidebar-actions] [aria-label="common.more"]'
      ) as HTMLButtonElement;
      await act(async () => {
        menuButton.click();
        await Promise.resolve();
      });
      act(() =>
        (
          getLayerRoot("agent").querySelector(
            "[data-agent-archive-all-chats]"
          ) as HTMLElement
        ).click()
      );
      const bulkConfirmation = getLayerRoot("agent").querySelector(
        "[data-agent-archive-all-chats-confirmation]"
      ) as HTMLElement;
      act(() => within(bulkConfirmation).getByRole("button", { name: "common.archive" }).click());
      expect(useAgentStore.getState().getChat(firstActiveChatId)?.archived).toBe(true);
      expect(useAgentStore.getState().currentChatId).toBe(archivedChat.id);
    } finally {
      unmount();
    }
  });

  test("does not reveal the compact drawer when resizing an archived large list", async () => {
    useAgentStore.setState({ size: { width: 750, height: 450 } });
    const archivedChat = useAgentStore.getState().createChat({
      title: "Archived analytics",
      context: "projects/analytics",
      archived: true,
      select: false,
    });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      const archiveButton = document.body.querySelector(
        '[data-agent-compact-rail] [aria-label="agent.archived-only-chats"]'
      ) as HTMLButtonElement;
      act(() => archiveButton.click());
      expect(document.body.querySelector("[data-agent-chat-sidebar]")).toBeInstanceOf(
        HTMLElement
      );

      act(() => useAgentStore.setState({ size: { width: 700, height: 450 } }));
      expect(document.body.querySelector("[data-agent-chat-sidebar]")).toBeNull();
      expect(document.body.querySelector("[data-agent-compact-drawer]")).toBeNull();
      expect(document.body.querySelector("[data-agent-chat-panels]")).not.toHaveAttribute(
        "aria-hidden"
      );

      await act(async () => {
        archiveButton.click();
        await Promise.resolve();
      });
      expect(
        document.body.querySelector(
          `[data-agent-compact-drawer] [data-agent-chat-row="${archivedChat.id}"]`
        )
      ).toBeInstanceOf(HTMLElement);
    } finally {
      unmount();
    }
  });

  test("offers Rename, Restore, and Delete in one archived chat row menu", async () => {
    mocks.useTranslation.mockReturnValue({
      t: (key: string) =>
        key === "agent.unarchive-chat" ? enUS.agent["unarchive-chat"] : key,
      i18n: { language: "en-US" },
    });
    useAgentStore.setState({ size: { width: 750, height: 450 } });
    const archivedChat = useAgentStore.getState().createChat({
      title: "Archived analytics",
      context: "projects/analytics",
      archived: true,
      select: false,
    });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      const archiveButton = document.body.querySelector(
        '[data-agent-compact-rail] [aria-label="agent.archived-only-chats"]'
      ) as HTMLButtonElement;
      expect(archiveButton).toBeInstanceOf(HTMLButtonElement);
      act(() => archiveButton.click());

      const list = document.body.querySelector("[data-agent-chat-sidebar]");
      const row = list?.querySelector(
        `[data-agent-chat-row="${archivedChat.id}"]`
      );
      const menuButton = row?.querySelector(
        "[data-agent-archived-chat-menu]"
      ) as HTMLButtonElement;
      expect(menuButton).toBeInstanceOf(HTMLButtonElement);
      expect(row?.querySelector("[data-agent-unarchive-chat]")).toBeNull();
      expect(row?.querySelector("[data-agent-delete-chat]")).toBeNull();
      expect(list?.querySelector('[aria-label="agent.new-chat"]')).toBeNull();
      expect(list?.querySelector("[data-agent-new-chat-for-context]")).toBeNull();

      await act(async () => {
        menuButton.dispatchEvent(
          new MouseEvent("click", { bubbles: true, cancelable: true })
        );
        await Promise.resolve();
      });

      const agentRoot = getLayerRoot("agent");
      expect(agentRoot.querySelector("[data-agent-rename-chat]")).toBeInstanceOf(
        HTMLElement
      );
      expect(
        agentRoot.querySelector("[data-agent-unarchive-chat]")
      ).toBeInstanceOf(HTMLElement);
      expect(
        agentRoot.querySelector("[data-agent-unarchive-chat]")?.textContent
      ).toBe("Restore chat");
      expect(agentRoot.querySelector("[data-agent-delete-chat]")).toBeInstanceOf(
        HTMLElement
      );
    } finally {
      unmount();
    }
  });

  test("deletes an archived chat from the compact drawer row menu", async () => {
    useAgentStore.setState({ size: { width: 700, height: 450 } });
    const archivedChat = useAgentStore.getState().createChat({
      title: "Delete archived analytics",
      context: "projects/analytics",
      archived: true,
      select: false,
    });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      const archiveButton = document.body.querySelector(
        '[data-agent-compact-rail] [aria-label="agent.archived-only-chats"]'
      ) as HTMLButtonElement;
      await act(async () => {
        archiveButton.click();
        await Promise.resolve();
      });

      const drawer = document.body.querySelector(
        "[data-agent-compact-drawer]"
      ) as HTMLElement;
      const row = drawer.querySelector(
        `[data-agent-chat-row="${archivedChat.id}"]`
      ) as HTMLElement;
      expect(row).toBeInstanceOf(HTMLElement);
      const menuButton = row.querySelector(
        "[data-agent-archived-chat-menu]"
      ) as HTMLButtonElement;
      await act(async () => {
        menuButton.click();
        await Promise.resolve();
      });

      const deleteButton = getLayerRoot("agent").querySelector(
        "[data-agent-delete-chat]"
      ) as HTMLElement;
      expect(deleteButton).toBeInstanceOf(HTMLElement);
      await act(async () => {
        deleteButton.click();
        await Promise.resolve();
      });

      const confirmation = deleteChatConfirmation()!;
      expect(confirmation?.textContent).toContain(
        "agent.delete-chat-confirmation"
      );
      const cancelButton = within(confirmation).getByRole("button", { name: "common.cancel" });
      const confirmButton = within(confirmation).getByRole("button", { name: "common.delete" });
      expect(confirmation).toHaveAttribute("role", "dialog");
      expect(cancelButton).toHaveClass("h-7", "px-2", "text-xs", "leading-4", "border", "border-control-border", "bg-background", "text-control");
      expect(confirmButton).toHaveClass("h-auto", "min-h-7", "px-2", "text-xs", "leading-4", "bg-error");
      expect(confirmButton.parentElement).toHaveClass("flex-wrap", "justify-end", "gap-2");
      act(() => confirmButton.click());

      expect(useAgentStore.getState().getChat(archivedChat.id)).toBeNull();
    } finally {
      unmount();
    }
  });

  test("reviews named chat deletion at its surviving row trigger and returns focus on Cancel", async () => {
    useAgentStore.setState({ size: { width: 750, height: 600 } });
    const store = useAgentStore.getState();
    const chat = store.createChat({ title: "Saved investigation", archived: true, select: false });
    const { normalizeAgentApiAttempts } = await import("../logic/apiAttempt");
    const [reviewed] = normalizeAgentApiAttempts([null], chat.id)!;
    useAgentStore.setState((state) => { state.chats.find((item) => item.id === chat.id)!.apiAttempts = [{ ...reviewed, reviewedExternallyAt: 10 }]; });
    mocks.useTranslation.mockReturnValue({ t: (key: string, values?: Record<string, unknown>) => key === "agent.delete-chat-title" ? `Delete ${values?.title}` : key, i18n: { language: "en-US" } });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();
    try {
      await openChatList(750, true);
      const trigger = document.querySelector<HTMLButtonElement>(`[data-agent-chat-row="${chat.id}"] [data-agent-chat-menu]`)!;
      await selectChatMenuAction(chat.id, "[data-agent-delete-chat]");
      const confirmation = deleteChatConfirmation()!;
      expect(confirmation).toHaveAttribute("role", "dialog");
      expect(confirmation).toHaveAccessibleName("Delete Saved investigation");
      expect(confirmation).toHaveTextContent("agent.api-recovery.delete-warning");
      expect(confirmation.closest("[data-bb-layer-family]")).toBe(getLayerRoot("agent"));
      expect(getLayerRoot("overlay").querySelector("[data-agent-delete-chat-confirmation]")).toBeNull();
      expect(getLayerRoot("agent").querySelector("[data-agent-dialog-content]")).toBeNull();
      expect(trigger.isConnected).toBe(true);
      expect(trigger).toHaveClass("opacity-100");
      expect(store.getChat(chat.id)).not.toBeNull();
      expect(within(confirmation).getByRole("button", { name: "common.delete" })).toBeVisible();
      await act(async () => within(confirmation).getByRole("button", { name: "common.cancel" }).click());
      await waitFor(() => expect(deleteChatConfirmation()).toBeNull());
      expect(store.getChat(chat.id)).not.toBeNull();
      await waitFor(() => expect(trigger).toHaveFocus());
    } finally { unmount(); }
  });

  test("renders the compact drawer as a bounded dialog", async () => {
    useAgentStore.setState({ size: { width: 700, height: 450 } });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      const listButton = document.body.querySelector(
        'button[aria-label="agent.chat-list-label"]'
      ) as HTMLButtonElement;
      await act(async () => {
        listButton.click();
        await Promise.resolve();
      });

      const drawer = document.body.querySelector(
        "[data-agent-compact-drawer]"
      ) as HTMLElement;
      const body = document.body.querySelector(
        "[data-agent-window-body]"
      ) as HTMLDivElement;
      expect(body).toContainElement(drawer);
      expect(drawer).toHaveAttribute("role", "dialog");
      expect(
        document.body.querySelector("[data-agent-chat-panels]")
      ).toHaveAttribute("aria-hidden", "true");
      expect(
        document.body.querySelector("[data-agent-chat-panels]")
      ).toHaveAttribute("inert");
      expect(
        document.body.querySelector("[data-agent-window-header]")
      ).toHaveAttribute("inert");
      expect(
        document.body.querySelector("[data-agent-compact-header-overlay]")
      ).toBeNull();
      expect(
        document.body.querySelector("[data-agent-window-resize-zone]")
      ).toBeNull();
      expect(
        document.body.querySelector("[data-agent-compact-rail]")
      ).toBeInstanceOf(HTMLElement);
    } finally {
      unmount();
    }
  });

  test("keeps an active critical layer accessible while the compact drawer is open", async () => {
    useAgentStore.setState({ size: { width: 700, height: 450 } });
    const criticalRoot = getLayerRoot("critical");
    const criticalAction = document.createElement("button");
    criticalAction.textContent = "Critical action";
    criticalRoot.appendChild(criticalAction);

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      const listButton = document.body.querySelector(
        'button[aria-label="agent.chat-list-label"]'
      ) as HTMLButtonElement;
      await act(async () => {
        listButton.click();
        await Promise.resolve();
      });

      await vi.waitFor(() => {
        expect(criticalRoot).not.toHaveAttribute("aria-hidden");
        expect(criticalRoot).not.toHaveAttribute("inert");
        expect(criticalRoot).not.toHaveAttribute("data-base-ui-inert");
      });
    } finally {
      unmount();
    }
  });

  test("names the compact drawer Close hint and restores focus to its rail trigger", async () => {
    useAgentStore.setState({ size: { width: 700, height: 450 } });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      const listButton = document.body.querySelector<HTMLButtonElement>(
        '[data-agent-compact-rail] [aria-label="agent.chat-list-label"]'
      )!;
      await act(async () => {
        listButton.focus();
        listButton.click();
      });

      const drawer = document.body.querySelector<HTMLElement>(
        "[data-agent-compact-drawer]"
      )!;
      const close = within(drawer).getByRole("button", { name: "agent.close" });
      expect(close).toHaveAttribute("title", "agent.close");
      await act(async () => close.click());

      expect(document.body.querySelector("[data-agent-compact-drawer]")).toBeNull();
      await waitFor(() => expect(listButton).toHaveFocus());
    } finally {
      unmount();
    }
  });

  test("returns focus to the compact rail after Escape closes its drawer", async () => {
    useAgentStore.setState({ size: { width: 700, height: 450 } });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    const listButton = document.body.querySelector(
      'button[aria-label="agent.chat-list-label"]'
    ) as HTMLButtonElement;
    listButton.focus();
    await act(async () => {
      listButton.click();
      await Promise.resolve();
    });

    try {
      const drawer = document.body.querySelector(
        "[data-agent-compact-drawer]"
      ) as HTMLElement;
      expect(listButton.isConnected).toBe(true);
      // The drawer takes focus on a later animation frame.
      await waitFor(() =>
        expect(drawer).toContainElement(document.activeElement as HTMLElement)
      );

      const pressEscape = () =>
        act(async () => {
          document.activeElement?.dispatchEvent(
            new KeyboardEvent("keydown", { key: "Escape", bubbles: true })
          );
          await Promise.resolve();
        });

      // The focused button's tooltip is the top layer, so it takes the first Escape.
      const tooltip = () =>
        document.body.querySelector("[data-agent-tooltip-content]");
      await waitFor(() => expect(tooltip()).not.toBeNull());
      await pressEscape();
      expect(tooltip()).toBeNull();
      expect(drawer.isConnected).toBe(true);

      await pressEscape();
      expect(
        document.body.querySelector("[data-agent-compact-drawer]")
      ).toBeNull();
      expect(document.activeElement).toBe(listButton);
    } finally {
      unmount();
    }
  });

  test("closes the compact chat list after selecting another conversation", async () => {
    useAgentStore.setState({ size: { width: 700, height: 450 } });
    const otherChat = useAgentStore.getState().createChat({
      title: "Review analytics",
      context: "projects/analytics",
      select: false,
    });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      const listButton = document.body.querySelector(
        '[data-agent-compact-rail] [aria-label="agent.chat-list-label"]'
      ) as HTMLButtonElement;
      await act(async () => {
        listButton.click();
        await Promise.resolve();
      });
      expect(document.body.querySelector("[data-agent-compact-drawer]")).toBeInstanceOf(
        HTMLElement
      );

      const rowButton = document.body.querySelector(
        `[data-agent-compact-drawer] [data-agent-chat-row="${otherChat.id}"] button`
      ) as HTMLButtonElement;
      act(() => rowButton.click());

      expect(useAgentStore.getState().currentChatId).toBe(otherChat.id);
      expect(document.body.querySelector("[data-agent-compact-drawer]")).toBeNull();
      expect(document.body.querySelector("[data-agent-chat-panels]")).toBeInstanceOf(
        HTMLElement
      );
    } finally {
      unmount();
    }
  });

  test("closes the compact chat list after creating a chat in a context group", async () => {
    useAgentStore.setState({ size: { width: 700, height: 450 } });
    useAgentStore.getState().createChat({
      title: "Previous analytics",
      context: "projects/analytics",
      select: false,
    });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      const listButton = document.body.querySelector(
        '[data-agent-compact-rail] [aria-label="agent.chat-list-label"]'
      ) as HTMLButtonElement;
      await act(async () => {
        listButton.click();
        await Promise.resolve();
      });

      const newChatButton = document.body.querySelector(
        '[data-agent-compact-drawer] [data-agent-new-chat-for-context="projects/analytics"]'
      ) as HTMLButtonElement;
      expectAgentUtilityButton(newChatButton);
      act(() => newChatButton.click());

      expect(document.body.querySelector('[data-agent-contextual-start="project"]')?.textContent).toContain("Analytics");
      expect(document.body.querySelector("[data-agent-compact-drawer]")).toBeNull();
      act(() => {
        (document.body.querySelector('[data-agent-contextual-suggestion]') as HTMLButtonElement).click();
      });

      const chatId = useAgentStore.getState().currentChatId!;
      expect(useAgentStore.getState().getChat(chatId)?.context).toBe(
        "projects/analytics"
      );
      expect(useAgentStore.getState().getMessages(chatId)).toEqual([]);
      expect(document.body.querySelector("[data-agent-compact-drawer]")).toBeNull();
    } finally {
      unmount();
    }
  });

  test("opens the mobile agent directly in its current conversation", async () => {
    useAgentStore.setState({
      visible: false,
      minimized: false,
      size: { width: 479, height: 450 },
    });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      await act(async () => {
        useAgentStore.getState().open();
        await Promise.resolve();
      });

      expect(
        document.body.querySelector("[data-agent-mobile-conversation]")
      ).toBeInstanceOf(HTMLDivElement);
      expect(
        document.body.querySelector("[data-agent-mobile-chat-list]")
      ).toBeNull();
      expect(
        document.body.querySelector("[data-agent-compact-rail]")
      ).toBeNull();

      const menu = document.body.querySelector(
        '[aria-label="agent.chat-list-label"]'
      ) as HTMLButtonElement;
      expect(menu.querySelector("svg.lucide-panel-left")).not.toBeNull();
      expect(menu.querySelector("svg.lucide-chevron-left")).toBeNull();
      const matches = menu.matches.bind(menu);
      vi.spyOn(menu, "matches").mockImplementation(
        (selector) => selector === ":focus-visible" || matches(selector)
      );
      await act(async () => menu.focus());
      const tooltip = await screen.findByText("agent.chat-list-label");
      expect(tooltip).toHaveAttribute("data-agent-tooltip-content");
      act(() => menu.click());
      expect(
        document.body.querySelector("[data-agent-mobile-chat-list]")
      ).toBeInstanceOf(HTMLDivElement);
    } finally {
      unmount();
    }
  });

  test("keeps the mobile chat list after restoring on a contextual page", () => {
    useAgentStore.setState({ size: { width: 479, height: 450 } });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    try {
      render();

      const back = document.body.querySelector(
        '[aria-label="agent.chat-list-label"]'
      ) as HTMLButtonElement;
      act(() => back.click());
      expect(
        document.body.querySelector("[data-agent-mobile-chat-list]")
      ).toBeInstanceOf(HTMLDivElement);

      mocks.pageResource = {
        kind: "project",
        name: "projects/orders",
        project: "projects/orders",
      };
      act(() => useAgentStore.getState().minimize());
      act(() => useAgentStore.getState().restore());
      expect(
        document.body.querySelector("[data-agent-mobile-chat-list]")
      ).toBeInstanceOf(HTMLDivElement);
      expect(document.body.querySelector("[data-agent-contextual-start]")).toBeNull();
    } finally {
      unmount();
    }
  });

  test("restores the mobile chat list when there is no contextual resource", () => {
    useAgentStore.setState({ size: { width: 479, height: 450 } });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    try {
      render();

      const back = document.body.querySelector(
        '[aria-label="agent.chat-list-label"]'
      ) as HTMLButtonElement;
      act(() => back.click());
      act(() => useAgentStore.getState().minimize());
      act(() => useAgentStore.getState().restore());

      expect(
        document.body.querySelector("[data-agent-mobile-chat-list]")
      ).toBeInstanceOf(HTMLDivElement);
      expect(
        document.body.querySelector("[data-agent-contextual-start]")
      ).toBeNull();
    } finally {
      unmount();
    }
  });

  test("keeps title selection separate from rename in the mobile chat list", () => {
    useAgentStore.setState({ size: { width: 479, height: 450 } });
    const chatId = useAgentStore.getState().currentChatId!;

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    const back = document.body.querySelector(
      '[aria-label="agent.chat-list-label"]'
    ) as HTMLButtonElement;
    act(() => back.click());

    const row = document.body.querySelector(
      `[data-agent-chat-row="${chatId}"] button`
    ) as HTMLButtonElement;
    act(() => row.click());

    expect(
      document.body.querySelector("[data-agent-inline-rename-input]")
    ).toBeNull();
    expect(
      document.body.querySelector("[data-agent-mobile-conversation]")
    ).toBeInstanceOf(HTMLDivElement);

    unmount();
  });

  test("returns an archived mobile conversation to archived chats", () => {
    useAgentStore.setState({ size: { width: 479, height: 450 } });
    const activeChatId = useAgentStore.getState().currentChatId!;
    const archivedChat = useAgentStore.getState().createChat({
      title: "Archived mobile chat",
      archived: true,
      select: false,
    });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    const conversationBack = document.body.querySelector(
      '[aria-label="agent.chat-list-label"]'
    ) as HTMLButtonElement;
    act(() => conversationBack.click());

    const archiveButton = document.body.querySelector(
      '[aria-label="agent.archived-only-chats"]'
    ) as HTMLButtonElement;
    act(() => archiveButton.click());

    const archivedChatButton = document.body.querySelector(
      `[data-agent-chat-row="${archivedChat.id}"] button`
    ) as HTMLButtonElement;
    act(() => archivedChatButton.click());

    const archivedConversationBack = document.body.querySelector(
      '[aria-label="agent.chat-list-label"]'
    ) as HTMLButtonElement;
    act(() => archivedConversationBack.click());

    expect(
      document.body.querySelector("[data-agent-mobile-chat-list]")
    ).toBeInstanceOf(HTMLDivElement);
    expect(
      document.body.querySelector(`[data-agent-chat-row="${archivedChat.id}"]`)
    ).toBeInstanceOf(HTMLDivElement);
    expect(
      document.body.querySelector(`[data-agent-chat-row="${activeChatId}"]`)
    ).toBeNull();

    unmount();
  });

  test("names the archived mobile Back hint and returns to active chats", async () => {
    useAgentStore.setState({ size: { width: 479, height: 450 } });
    const activeChatId = useAgentStore.getState().currentChatId!;
    const archivedChat = useAgentStore.getState().createChat({
      title: "Archived mobile chat",
      archived: true,
      select: false,
    });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      const conversationMenu = screen.getByRole("button", { name: "agent.chat-list-label" });
      act(() => conversationMenu.click());
      act(() => screen.getByRole("button", { name: "agent.archived-only-chats" }).click());

      const back = screen.getByRole("button", { name: "agent.chat-list-label" });
      expect(back.querySelector("svg.lucide-chevron-left")).not.toBeNull();
      const matches = back.matches.bind(back);
      vi.spyOn(back, "matches").mockImplementation(
        (selector) => selector === ":focus-visible" || matches(selector)
      );
      await act(async () => back.focus());
      const tooltip = await screen.findByText("agent.chat-list-label");
      expect(tooltip).toHaveAttribute("data-agent-tooltip-content");
      expect(tooltip.closest("#bb-react-layer-agent")).not.toBeNull();
      act(() => back.click());

      expect(document.body.querySelector(`[data-agent-chat-row="${activeChatId}"]`)).not.toBeNull();
      expect(document.body.querySelector(`[data-agent-chat-row="${archivedChat.id}"]`)).toBeNull();
    } finally {
      unmount();
    }
  });

  test.each(["restored", "unavailable"])("does not delete an archived chat when fresh storage is %s", async (outcome) => {
    useAgentStore.setState({ size: { width: 750, height: 600 } });
    const archivedChat = useAgentStore.getState().createChat({ title: "Review before deleting", archived: true, select: false });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();
    const originalSync = useAgentStore.getState().syncState;
    const originalDelete = useAgentStore.getState().deleteChat;
    const deleteStoredChat = vi.fn(originalDelete);
    try {
      await openChatList(750, true);
      await selectChatMenuAction(archivedChat.id, "[data-agent-delete-chat]");
      const confirmation = deleteChatConfirmation();
      expect(confirmation).not.toBeNull();
      act(() => useAgentStore.setState({ deleteChat: deleteStoredChat, syncState: () => {
          if (outcome === "unavailable") return false;
          useAgentStore.setState({ chats: useAgentStore.getState().chats.map((chat) => chat.id === archivedChat.id ? { ...chat, archived: false } : chat) });
          return true;
        } }));
      await act(async () => within(confirmation!).getByRole("button", { name: "common.delete" }).click());
      expect(deleteStoredChat).not.toHaveBeenCalled();
      expect(useAgentStore.getState().getChat(archivedChat.id)).not.toBeNull();
    } finally {
      act(() => useAgentStore.setState({ syncState: originalSync, deleteChat: originalDelete }));
      unmount();
    }
  });

  test("restores and deletes archived chats from the mobile archive view", async () => {
    useAgentStore.setState({ size: { width: 479, height: 450 } });
    const store = useAgentStore.getState();
    const restoredChat = store.createChat({
      title: "Restore me",
      archived: true,
      select: false,
    });
    const deletedChat = store.createChat({
      title: "Delete me",
      archived: true,
      select: false,
    });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    const back = document.body.querySelector(
      '[aria-label="agent.chat-list-label"]'
    ) as HTMLButtonElement;
    act(() => back.click());

    const archiveButton = document.body.querySelector(
      '[aria-label="agent.archived-only-chats"]'
    ) as HTMLButtonElement;
    act(() => archiveButton.click());

    await selectChatMenuAction(restoredChat.id, "[data-agent-unarchive-chat]");
    expect(useAgentStore.getState().getChat(restoredChat.id)?.archived).toBe(
      false
    );

    await selectChatMenuAction(deletedChat.id, "[data-agent-delete-chat]");
    const confirmButton = Array.from(
      document.body.querySelectorAll("button")
    ).find((button) => button.textContent === "common.delete");
    act(() => confirmButton?.click());
    expect(useAgentStore.getState().getChat(deletedChat.id)).toBeNull();

    unmount();
  });

  test("opens the compact chat list before renaming the selected chat", async () => {
    useAgentStore.setState({ size: { width: 700, height: 450 } });
    const chatId = useAgentStore.getState().currentChatId!;

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    const listButton = document.body.querySelector(
      'button[aria-label="agent.chat-list-label"]'
    ) as HTMLButtonElement;
    await act(async () => {
      listButton.click();
      await Promise.resolve();
    });

    const input = await beginChatRename(chatId);
    expect(input).toBeInstanceOf(HTMLInputElement);
    expect(useAgentStore.getState().currentChatId).toBe(chatId);

    unmount();
  });

  test("binds the initial empty chat when opened under a project", () => {
    const chatId = useAgentStore.getState().currentChatId!;
    expect(useAgentStore.getState().getChat(chatId)?.context).toBeUndefined();

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    expect(useAgentStore.getState().getChat(chatId)?.context).toBe(
      "projects/orders"
    );
    unmount();
  });

  test("binds a new empty chat to the current resource context", async () => {
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    const trigger = document.body.querySelector(
      "[aria-label='agent.new-chat']"
    ) as HTMLButtonElement | null;
    await act(async () => trigger?.click());

    expect(useAgentStore.getState().currentChatId).toBeNull();
    act(() => {
      (document.body.querySelector('[data-agent-contextual-suggestion]') as HTMLButtonElement).click();
    });

    const chatId = useAgentStore.getState().currentChatId!;
    expect(useAgentStore.getState().getChat(chatId)?.context).toBe(
      "projects/orders"
    );
    expect(useAgentStore.getState().getMessages(chatId)).toEqual([]);
    unmount();
  });

  test("keeps context groups in a stable workspace-first order", () => {
    const store = useAgentStore.getState();
    const legacyChat = store.createChat({
      title: "Legacy chat",
      select: false,
    });
    const workspaceChat = store.createChat({
      title: "List databases",
      context: "workspaces/acme",
      select: false,
    });
    const analyticsChat = store.createChat({
      title: "Investigate analytics",
      context: "projects/analytics",
      select: false,
    });
    useAgentStore.setState((state) => ({
      chats: state.chats.map((chat) => {
        if (chat.id === legacyChat.id) return { ...chat, updatedTs: 4_000 };
        if (chat.id === analyticsChat.id) return { ...chat, updatedTs: 3_000 };
        if (chat.id === workspaceChat.id) return { ...chat, updatedTs: 2_000 };
        return { ...chat, updatedTs: 1_000 };
      }),
    }));

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    const groups = Array.from(
      document.body.querySelectorAll("[data-agent-chat-group]")
    ) as HTMLDivElement[];
    expect(groups.map((group) => group.dataset.agentChatGroup)).toEqual([
      "workspaces/acme",
      "projects/orders",
      "projects/analytics",
      "unscoped",
    ]);
    expect(groups[0]?.textContent).toContain("Acme workspace");
    expect(groups[1]?.textContent).toContain("Order service");
    expect(groups[2]?.textContent).toContain("Analytics");
    expect(groups[3]?.textContent).toContain("agent.other-chats");
    expect(groups[3]?.textContent).toContain("Legacy chat");
    expect(
      document.body.querySelector("[data-agent-chat-updated-ts]")
    ).toBeNull();

    unmount();
  });

  test.each([
    { name: "large sidebar", width: 750, listSelector: "[data-agent-chat-sidebar]" },
    { name: "compact drawer", width: 700, listSelector: "[data-agent-compact-drawer]" },
    { name: "mobile chat list", width: 479, listSelector: "[data-agent-mobile-chat-list]" },
  ])("exposes full clipped group and chat titles in the $name", async ({
    width,
    listSelector,
  }) => {
    useAgentStore.setState({ size: { width, height: 450 } });
    const longTitle =
      "How do I connect the orders database and review every pending change?";
    const chat = useAgentStore.getState().createChat({
      title: longTitle,
      context: "projects/orders",
      select: false,
    });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      if (width === 700) {
        const listButton = document.body.querySelector(
          '[data-agent-compact-rail] [aria-label="agent.chat-list-label"]'
        ) as HTMLButtonElement;
        await act(async () => {
          listButton.click();
          await Promise.resolve();
        });
      } else if (width === 479) {
        const backButton = document.body.querySelector(
          '[aria-label="agent.chat-list-label"]'
        ) as HTMLButtonElement;
        act(() => backButton.click());
      }

      const list = document.body.querySelector(listSelector) as HTMLElement;
      const groupToggle = list.querySelector(
        '[data-agent-chat-group-toggle="projects/orders"]'
      ) as HTMLButtonElement;
      const chatButton = list.querySelector(
        `[data-agent-chat-row="${chat.id}"] button`
      ) as HTMLButtonElement;
      expect(groupToggle).toHaveAttribute("title", "Order service");
      expect(chatButton).toHaveAttribute("title", longTitle);
    } finally {
      unmount();
    }
  });

  test.each([
    { name: "large sidebar", width: 750, listSelector: "[data-agent-chat-sidebar]" },
    { name: "compact drawer", width: 700, listSelector: "[data-agent-compact-drawer]" },
    { name: "mobile chat list", width: 479, listSelector: "[data-agent-mobile-chat-list]" },
  ])("uses the full chat-list width for group and chat rows in the $name", async ({
    width,
    listSelector,
  }) => {
    useAgentStore.setState({ size: { width, height: 450 } });
    const chat = useAgentStore.getState().createChat({
      title: "Inspect analytics",
      context: "projects/analytics",
      select: false,
    });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      if (width === 700) {
        const listButton = document.body.querySelector(
          '[data-agent-compact-rail] [aria-label="agent.chat-list-label"]'
        ) as HTMLButtonElement;
        await act(async () => {
          listButton.click();
          await Promise.resolve();
        });
      } else if (width === 479) {
        const backButton = document.body.querySelector(
          '[aria-label="agent.chat-list-label"]'
        ) as HTMLButtonElement;
        act(() => backButton.click());
      }

      const list = document.body.querySelector(listSelector) as HTMLElement;
      const header = list.querySelector(
        '[data-agent-chat-group-header="projects/analytics"]'
      ) as HTMLElement;
      const children = list.querySelector(
        '[data-agent-chat-group-children="projects/analytics"]'
      ) as HTMLElement;
      const row = children.querySelector(
        `[data-agent-chat-row="${chat.id}"]`
      ) as HTMLElement;

      expect(header).toHaveClass("w-full");
      expect(header).not.toHaveClass("px-2");
      expect(children).not.toHaveClass("pl-7");
      expect(row).toHaveClass("w-full");
      expect(row).toHaveClass("pl-5");
    } finally {
      unmount();
    }
  });

  test("toggles a group in the full chat sidebar", () => {
    const chat = useAgentStore.getState().createChat({
      title: "Investigate analytics",
      context: "projects/analytics",
      select: false,
    });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      const toggle = document.body.querySelector(
        '[data-agent-chat-group-toggle="projects/analytics"]'
      ) as HTMLButtonElement;
      const header = document.body.querySelector(
        '[data-agent-chat-group-header="projects/analytics"]'
      ) as HTMLDivElement;
      expect(toggle).toHaveAttribute("aria-expanded", "true");
      const children = document.body.querySelector(
        '[data-agent-chat-group-children="projects/analytics"]'
      ) as HTMLDivElement;
      const chatRow = document.body.querySelector(
        `[data-agent-chat-row="${chat.id}"]`
      ) as HTMLDivElement;
      expect(header).toContainElement(toggle);
      expect(header).not.toContainElement(children);
      expect(children).not.toHaveClass("ml-8", "pl-4");
      expect(children).toContainElement(chatRow);
      expect(chatRow).toHaveClass("w-full", "min-h-10");
      expect(toggle.querySelector("svg.lucide-folder-open")).toBeInstanceOf(
        SVGElement
      );
      expect(toggle.querySelector("svg.lucide-chevron-right")).toBeNull();

      act(() => toggle.click());
      expect(toggle).toHaveAttribute("aria-expanded", "false");
      expect(toggle.querySelector("svg.lucide-folder")).toBeInstanceOf(
        SVGElement
      );
      expect(toggle.querySelector("svg.lucide-folder-open")).toBeNull();
      expect(
        document.body.querySelector(`[data-agent-chat-row="${chat.id}"]`)
      ).toBeNull();

      act(() => toggle.click());
      expect(toggle).toHaveAttribute("aria-expanded", "true");
      expect(toggle.querySelector("svg.lucide-folder-open")).toBeInstanceOf(
        SVGElement
      );
      expect(
        document.body.querySelector(`[data-agent-chat-row="${chat.id}"]`)
      ).toBeInstanceOf(HTMLDivElement);
    } finally {
      unmount();
    }
  });

  test("toggles a group in the compact chat drawer", async () => {
    useAgentStore.setState({ size: { width: 700, height: 450 } });
    const chat = useAgentStore.getState().createChat({
      title: "Investigate analytics",
      context: "projects/analytics",
      select: false,
    });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      const listButton = document.body.querySelector(
        'button[aria-label="agent.chat-list-label"]'
      ) as HTMLButtonElement;
      await act(async () => {
        listButton.click();
        await Promise.resolve();
      });

      const drawer = document.body.querySelector(
        "[data-agent-compact-drawer]"
      ) as HTMLElement;
      expect(drawer).toBeInstanceOf(HTMLElement);
      const toggle = drawer.querySelector(
        '[data-agent-chat-group-toggle="projects/analytics"]'
      ) as HTMLButtonElement;
      expect(toggle).toHaveAttribute("aria-expanded", "true");

      act(() => toggle.click());
      expect(toggle).toHaveAttribute("aria-expanded", "false");
      expect(drawer.querySelector(`[data-agent-chat-row="${chat.id}"]`)).toBeNull();
    } finally {
      unmount();
    }
  });

  test("toggles a group in the mobile chat list", () => {
    useAgentStore.setState({ size: { width: 479, height: 450 } });
    const chat = useAgentStore.getState().createChat({
      title: "Investigate analytics",
      context: "projects/analytics",
      select: false,
    });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      const back = document.body.querySelector(
        '[aria-label="agent.chat-list-label"]'
      ) as HTMLButtonElement;
      act(() => back.click());

      const list = document.body.querySelector(
        "[data-agent-mobile-chat-list]"
      ) as HTMLDivElement;
      expect(list).toBeInstanceOf(HTMLDivElement);
      const toggle = list.querySelector(
        '[data-agent-chat-group-toggle="projects/analytics"]'
      ) as HTMLButtonElement;
      const header = list.querySelector(
        '[data-agent-chat-group-header="projects/analytics"]'
      ) as HTMLDivElement;
      expect(toggle).toHaveAttribute("aria-expanded", "true");
      const children = list.querySelector(
        '[data-agent-chat-group-children="projects/analytics"]'
      ) as HTMLDivElement;
      const chatRow = list.querySelector(
        `[data-agent-chat-row="${chat.id}"]`
      ) as HTMLDivElement;
      expect(header).toContainElement(toggle);
      expect(header).not.toContainElement(children);
      expect(children).not.toHaveClass("ml-8", "pl-4");
      expect(children).toContainElement(chatRow);
      expect(chatRow).toHaveClass("w-full", "min-h-10");

      act(() => toggle.click());
      expect(toggle).toHaveAttribute("aria-expanded", "false");
      expect(list.querySelector(`[data-agent-chat-row="${chat.id}"]`)).toBeNull();
    } finally {
      unmount();
    }
  });

  test("creates a new chat in the selected context group", async () => {
    const store = useAgentStore.getState();
    store.createChat({
      title: "Workspace chat",
      context: "workspaces/acme",
      select: false,
    });
    store.createChat({
      title: "Analytics chat",
      context: "projects/analytics",
      select: false,
    });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    const workspaceToggle = document.body.querySelector(
      '[data-agent-chat-group-toggle="workspaces/acme"]'
    ) as HTMLButtonElement;
    act(() => workspaceToggle.click());
    expect(workspaceToggle).toHaveAttribute("aria-expanded", "false");

    const workspaceButton = document.body.querySelector(
      '[data-agent-new-chat-for-context="workspaces/acme"]'
    ) as HTMLButtonElement | null;
    expect(workspaceButton).toBeInstanceOf(HTMLButtonElement);
    expectAgentUtilityButton(workspaceButton);
    await act(async () => workspaceButton?.click());

    const workspaceChatId = useAgentStore.getState().currentChatId!;
    expect(useAgentStore.getState().getChat(workspaceChatId)?.context).toBe(
      "workspaces/acme"
    );
    expect(useAgentStore.getState().getMessages(workspaceChatId)).toEqual([]);
    expect(
      document.body.querySelector(
        '[data-agent-chat-group-toggle="workspaces/acme"]'
      )
    ).toHaveAttribute("aria-expanded", "true");
    expect(
      document.body.querySelector(
        `[data-agent-chat-row="${workspaceChatId}"]`
      )
    ).toBeInstanceOf(HTMLDivElement);

    const projectButton = document.body.querySelector(
      '[data-agent-new-chat-for-context="projects/analytics"]'
    ) as HTMLButtonElement | null;
    expect(projectButton).toBeInstanceOf(HTMLButtonElement);
    expectAgentUtilityButton(projectButton);
    await act(async () => projectButton?.click());
    expect(document.body.querySelector('[data-agent-contextual-start="project"]')?.textContent).toContain("Analytics");
    act(() => {
      (document.body.querySelector('[data-agent-contextual-suggestion]') as HTMLButtonElement).click();
    });

    const projectChatId = useAgentStore.getState().currentChatId!;
    expect(useAgentStore.getState().getChat(projectChatId)?.context).toBe(
      "projects/analytics"
    );
    expect(useAgentStore.getState().getMessages(projectChatId)).toEqual([]);
    expect(
      document.body.querySelector('[data-agent-new-chat-for-context="unscoped"]')
    ).toBeNull();

    unmount();
  });

  test.each([
    ["large", 750],
    ["mobile", 470],
  ])("gives the %s group new-chat button a stronger hover background", (_layout, width) => {
    useAgentStore.setState({ size: { width, height: 450 } });
    useAgentStore.getState().createChat({
      title: "Analytics chat",
      context: "projects/analytics",
      select: false,
    });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      if (width === 470) {
        const backButton = document.body.querySelector(
          '[aria-label="agent.chat-list-label"]'
        ) as HTMLButtonElement;
        act(() => backButton.click());
      }

      const groupHeader = document.body.querySelector(
        '[data-agent-chat-group-header="projects/analytics"]'
      );
      const newChatButton = groupHeader?.querySelector(
        '[data-agent-new-chat-for-context="projects/analytics"]'
      );
      expect(newChatButton).toHaveClass("hover:bg-control/25");
    } finally {
      unmount();
    }
  });

  test("hides new-chat actions from the archived full sidebar", async () => {
    useAgentStore.setState({ size: { width: 750, height: 450 } });
    useAgentStore.getState().createChat({
      title: "Archived analytics",
      context: "projects/analytics",
      archived: true,
      select: false,
    });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    const archiveButton = document.body.querySelector(
      '[data-agent-compact-rail] [aria-label="agent.archived-only-chats"]'
    ) as HTMLButtonElement;
    expect(archiveButton).toBeInstanceOf(HTMLButtonElement);
    act(() => archiveButton.click());

    try {
      const actions = document.body.querySelector(
        "[data-agent-chat-sidebar-actions]"
      );
      expect(
        actions?.querySelector("[aria-label='agent.new-chat']")
      ).toBeNull();
      expect(
        actions?.querySelector("[aria-label='common.more']")
      ).toBeInstanceOf(HTMLButtonElement);
      expect(
        document.body.querySelector(
          '[data-agent-new-chat-for-context="projects/analytics"]'
        )
      ).toBeNull();
    } finally {
      unmount();
    }
  });

  test.each([
    { width: 750, action: "archive", archived: false, label: "common.archive" },
    { width: 1200, action: "archive", archived: false, label: "common.archive" },
    { width: 750, action: "delete", archived: true, label: "common.delete" },
    { width: 1200, action: "delete", archived: true, label: "common.delete" },
  ])("confirms $action all chats in an anchored popover at width $width", async ({ width, action, archived, label }) => {
    useAgentStore.setState({ size: { width, height: 600 } });
    const store = useAgentStore.getState();
    const activeChatId = store.currentChatId!;
    const otherActiveChat = store.createChat({ title: "Other active chat", select: false });
    const archivedChat = store.createChat({ title: "Archived chat", archived: true, select: false });
    const otherArchivedChat = store.createChat({ title: "Other archived chat", archived: true, select: false });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    try {
      render();
      await openChatList(width, archived);
      const trigger = document.body.querySelector(
        '[data-agent-chat-sidebar-actions] [aria-label="common.more"]'
      ) as HTMLButtonElement;
      const agentRoot = getLayerRoot("agent");
      const selector = `[data-agent-${action}-all-chats-confirmation]`;
      const openConfirmation = async () => {
        await act(async () => trigger.click());
        await act(async () => {
          (agentRoot.querySelector(`[data-agent-${action}-all-chats]`) as HTMLElement).click();
        });
        return agentRoot.querySelector(selector) as HTMLElement;
      };
      const expectUnchanged = () => {
        expect(store.getChat(activeChatId)?.archived).toBe(false);
        expect(store.getChat(otherActiveChat.id)?.archived).toBe(false);
        expect(store.getChat(archivedChat.id)?.archived).toBe(true);
        expect(store.getChat(otherArchivedChat.id)?.archived).toBe(true);
        expect(useAgentStore.getState().currentChatId).toBe(activeChatId);
      };

      let confirmation = await openConfirmation();
      expectUnchanged();
      expect(confirmation).toHaveAttribute("role", "dialog");
      expect(confirmation).toHaveAccessibleName(`agent.${action}-all-chats-confirmation`);
      expect(within(confirmation).getByRole("button", { name: label })).toHaveClass("bg-error");
      expect(agentRoot.querySelector("[data-agent-delete-chat-confirmation]")).toBeNull();
      expect(getLayerRoot("overlay").querySelector(selector)).toBeNull();
      await waitFor(() => expect(confirmation).toContainElement(document.activeElement as HTMLElement));
      await act(async () => within(confirmation).getByRole("button", { name: "common.cancel" }).click());
      expect(agentRoot.querySelector(selector)).toBeNull();
      expectUnchanged();
      await waitFor(() => expect(trigger).toHaveFocus());

      confirmation = await openConfirmation();
      await act(async () => fireEvent.keyDown(confirmation, { key: "Escape" }));
      expect(agentRoot.querySelector(selector)).toBeNull();
      expectUnchanged();

      confirmation = await openConfirmation();
      await act(async () => within(confirmation).getByRole("button", { name: label }).click());
      expect(agentRoot.querySelector(selector)).toBeNull();
      if (archived) {
        expect(store.getChat(archivedChat.id)).toBeNull();
        expect(store.getChat(otherArchivedChat.id)).toBeNull();
        expect(store.getChat(activeChatId)?.archived).toBe(false);
        expect(store.getChat(otherActiveChat.id)?.archived).toBe(false);
        expect(useAgentStore.getState().currentChatId).toBe(activeChatId);
      } else {
        expect(store.getChat(activeChatId)?.archived).toBe(true);
        expect(store.getChat(otherActiveChat.id)?.archived).toBe(true);
        expect(store.getChat(archivedChat.id)?.archived).toBe(true);
        expect(store.getChat(otherArchivedChat.id)?.archived).toBe(true);
      }
    } finally {
      unmount();
    }
  });

  test.each([
    { action: "archive", archived: false, label: "common.archive" },
    { action: "delete", archived: true, label: "common.delete" },
  ])("disables $action all confirmation if a chat starts running", async ({ action, archived, label }) => {
    const store = useAgentStore.getState();
    const activeChatId = store.currentChatId!;
    const archivedChat = store.createChat({ title: "Archived chat", archived: true, select: false });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    try {
      render();
      await openChatList(1200, archived);
      await act(async () => {
        (document.body.querySelector('[data-agent-chat-sidebar-actions] [aria-label="common.more"]') as HTMLButtonElement).click();
      });
      await act(async () => {
        (getLayerRoot("agent").querySelector(`[data-agent-${action}-all-chats]`) as HTMLElement).click();
      });
      act(() => store.startChatRun(activeChatId, { path: "/projects/orders", title: "Orders" }));
      const confirmation = getLayerRoot("agent").querySelector(`[data-agent-${action}-all-chats-confirmation]`) as HTMLElement;
      const confirmButton = within(confirmation).getByRole("button", { name: label });
      expect(confirmButton.parentElement).toHaveClass("flex-wrap", "justify-end");
      expect(confirmButton).toBeDisabled();
      act(() => confirmButton.click());
      expect(store.getChat(activeChatId)?.archived).toBe(false);
      expect(store.getChat(archivedChat.id)?.archived).toBe(true);
    } finally {
      unmount();
    }
  });

  test("only offers the destructive Archive all action in the active list menu", async () => {
    useAgentStore.setState({ size: { width: 750, height: 450 } });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      const list = document.body.querySelector("[data-agent-chat-sidebar]");
      const menuButton = list?.querySelector(
        '[data-agent-chat-sidebar-actions] [aria-label="common.more"]'
      ) as HTMLButtonElement;
      expect(menuButton).toBeInstanceOf(HTMLButtonElement);

      await act(async () => {
        menuButton.click();
        await Promise.resolve();
      });

      const menu = getLayerRoot("agent").querySelector(
        "[data-agent-dropdown-menu-content]"
      ) as HTMLElement;
      expect(menu).toBeInstanceOf(HTMLElement);
      expect(menu.querySelectorAll('[role="menuitem"]')).toHaveLength(1);
      expect(menu.querySelector("[data-agent-archive-all-chats]")).toHaveClass(
        "text-error"
      );
      expect(menu.querySelector("[data-agent-chat-list-mode]")).toBeNull();
    } finally {
      unmount();
    }
  });

  test("only offers Unarchive all and Delete all in the archived list menu", async () => {
    useAgentStore.setState({ size: { width: 750, height: 450 } });
    useAgentStore.getState().createChat({
      title: "Archived analytics",
      context: "projects/analytics",
      archived: true,
      select: false,
    });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      const archiveButton = document.body.querySelector(
        '[data-agent-compact-rail] [aria-label="agent.archived-only-chats"]'
      ) as HTMLButtonElement;
      act(() => archiveButton.click());
      const list = document.body.querySelector("[data-agent-chat-sidebar]");
      const menuButton = list?.querySelector(
        '[data-agent-chat-sidebar-actions] [aria-label="common.more"]'
      ) as HTMLButtonElement;
      expect(menuButton).toBeInstanceOf(HTMLButtonElement);

      await act(async () => {
        menuButton.click();
        await Promise.resolve();
      });

      const menu = getLayerRoot("agent").querySelector(
        "[data-agent-dropdown-menu-content]"
      ) as HTMLElement;
      expect(menu).toBeInstanceOf(HTMLElement);
      expect(menu.querySelectorAll('[role="menuitem"]')).toHaveLength(2);
      expect(menu.querySelector("[data-agent-unarchive-all-chats]")).toBeInstanceOf(
        HTMLElement
      );
      expect(menu.querySelector("[data-agent-delete-all-chats]")).toHaveClass(
        "text-error"
      );
      expect(menu.querySelector("[data-agent-chat-list-mode]")).toBeNull();
    } finally {
      unmount();
    }
  });

  test("toggles a group in archived chats", async () => {
    const chat = useAgentStore.getState().createChat({
      title: "Archived analytics",
      context: "projects/analytics",
      archived: true,
      select: false,
    });
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    try {
      const archiveButton = document.body.querySelector(
        '[data-agent-compact-rail] [aria-label="agent.archived-only-chats"]'
      ) as HTMLButtonElement;
      expect(archiveButton).toBeInstanceOf(HTMLButtonElement);
      act(() => archiveButton.click());

      const toggle = document.body.querySelector(
        '[data-agent-chat-group-toggle="projects/analytics"]'
      ) as HTMLButtonElement;
      expect(toggle).toHaveAttribute("aria-expanded", "true");

      act(() => toggle.click());
      expect(toggle).toHaveAttribute("aria-expanded", "false");
      expect(
        document.body.querySelector(`[data-agent-chat-row="${chat.id}"]`)
      ).toBeNull();
    } finally {
      unmount();
    }
  });

  test("keeps the compact rail new-chat action while viewing archived chats", async () => {
    useAgentStore.setState({ size: { width: 700, height: 450 } });
    useAgentStore.getState().createChat({
      title: "Archived analytics",
      context: "projects/analytics",
      archived: true,
      select: false,
    });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    const archiveButton = document.body.querySelector(
      "[data-agent-compact-rail] [aria-label='agent.archived-only-chats']"
    ) as HTMLButtonElement;
    await act(async () => {
      archiveButton.click();
      await Promise.resolve();
    });

    try {
      const header = document.body.querySelector("[data-agent-window-header]");
      expect(
        header?.querySelector("[aria-label='agent.new-chat']")
      ).toBeInstanceOf(HTMLButtonElement);
      expect(
        document.body.querySelector(
          '[data-agent-new-chat-for-context="projects/analytics"]'
        )
      ).toBeNull();
    } finally {
      unmount();
    }
  });

  test("hydrates uncached project chat contexts before rendering their labels", async () => {
    mocks.projectsByName = {};
    mocks.batchFetchProjects.mockImplementation(async () => {
      mocks.projectsByName = {
        "projects/new-project-8i6r": { title: "New project" },
      };
      return [];
    });
    useAgentStore.getState().createChat({
      title: "Set up collaboration",
      context: "projects/new-project-8i6r",
      select: false,
    });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    await act(async () => {
      await vi.waitFor(() =>
        expect(mocks.batchFetchProjects).toHaveBeenCalledWith(
          ["projects/new-project-8i6r"],
          true
        )
      );
    });
    render();
    expect(document.body.textContent).toContain("New project");
    unmount();
  });

  test("keeps the project resource id when an old chat's project is unavailable", async () => {
    mocks.projectsByName = {};
    useAgentStore.getState().createChat({
      title: "Set up collaboration",
      context: "projects/deleted-project",
      select: false,
    });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    await act(async () => {
      await vi.waitFor(() =>
        expect(mocks.batchFetchProjects).toHaveBeenCalledWith(
          ["projects/deleted-project"],
          true
        )
      );
    });
    expect(document.body.textContent).toContain("deleted-project");
    unmount();
  });

  test("marks the active chat when ai_enabled is false", async () => {
    const chatId = useAgentStore.getState().currentChatId!;
    mocks.aiEnabled = false;
    useAgentStore.setState({ visible: false });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);

    render();
    await act(async () => {
      useAgentStore.getState().toggle();
      await Promise.resolve();
    });

    expect(useAgentStore.getState().getChat(chatId)).toMatchObject({
      requiresAIConfiguration: true,
    });

    unmount();
  });

  test.each([true, undefined])("does not consult private AI settings when ai_enabled is %s", async (aiEnabled) => {
    const chatId = useAgentStore.getState().currentChatId!;
    mocks.aiEnabled = aiEnabled;
    mocks.getOrFetchSettingByName.mockResolvedValue({
      value: {
        value: {
          case: "ai",
          value: { enabled: false },
        },
      },
    });
    useAgentStore.setState({ visible: false });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();
    await act(async () => {
      useAgentStore.getState().toggle();
      await Promise.resolve();
    });

    expect(mocks.getOrFetchSettingByName).not.toHaveBeenCalled();
    expect(useAgentStore.getState().getChat(chatId)?.requiresAIConfiguration).not.toBe(true);
    unmount();
  });

  test("uses an accessible panel separator for the chat sidebar", () => {
    const { render, unmount } = renderIntoContainer(<AgentWindow />);

    render();

    const separator = document.body.querySelector(
      "[data-agent-sidebar-resize]"
    );

    expect(separator).toHaveAttribute("role", "separator");
    expect(separator).toHaveAttribute("data-separator");
    expect(separator).not.toBeInstanceOf(HTMLButtonElement);

    unmount();
  });

  test("uses compact borderless controls in the chat sidebar header", () => {
    const { render, unmount } = renderIntoContainer(<AgentWindow />);

    render();

    const actions = document.body.querySelector(
      "[data-agent-chat-sidebar-actions]"
    ) as HTMLDivElement | null;
    const controls = actions?.querySelectorAll("button");

    expect(controls).toHaveLength(1);
    for (const control of controls ?? []) {
      expect(control).toHaveClass("h-7", "text-control");
      expect(control).not.toHaveClass("border");
      expect(control.querySelector("svg")).toHaveAttribute("width", "16");
      expect(control.querySelector("svg")).toHaveAttribute("aria-hidden", "true");
    }

    unmount();
  });

  test("keeps the selected chat row stable while its actions are revealed", () => {
    const { render, unmount } = renderIntoContainer(<AgentWindow />);

    render();

    const title = document.body.querySelector("[data-agent-chat-title]");
    const titleButton = title?.closest("button");

    expect(titleButton?.className).toContain("hover:bg-transparent");

    unmount();
  });

  test("mounts the agent shell into the agent layer root", () => {
    const { render, unmount } = renderIntoContainer(<AgentWindow />);

    render();

    const agentRoot = document.getElementById("bb-react-layer-agent");
    expect(agentRoot).toBeInstanceOf(HTMLDivElement);
    expect(agentRoot?.querySelector("[data-agent-window]")).toBeInstanceOf(
      HTMLDivElement
    );

    unmount();
  });

  test("keeps chat status and token usage out of the window header", () => {
    const chatId = useAgentStore.getState().currentChatId!;
    useAgentStore.setState({
      chats: useAgentStore
        .getState()
        .chats.map((chat) =>
          chat.id === chatId
            ? { ...chat, status: "running", totalTokensUsed: 1234 }
            : chat
        ),
    });

    mocks.useTranslation.mockReturnValue({
      t: (key: string, values?: Record<string, unknown>) =>
        key === "agent.chat-total-tokens"
          ? `Tokens used: ${values?.count ?? ""}`
          : key,
      i18n: { language: "en-US" },
    });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);

    render();

    const header = document.body.querySelector(
      "[data-agent-window-header]"
    ) as HTMLDivElement | null;

    expect(header).toBeInstanceOf(HTMLDivElement);
    expect(header?.textContent).toContain("agent.self");
    expect(header?.textContent).not.toContain("agent.chat-status-running");
    expect(header?.textContent).not.toContain("Tokens used");

    unmount();
  });

  test("mounts agent menu and delete dialog into the agent layer root", async () => {
    const archivedChat = useAgentStore.getState().createChat({
      title: "Archived chat",
      archived: true,
      select: false,
    });

    useAgentStore.setState({
      chats: useAgentStore.getState().chats.map((chat) => {
        if (chat.id === archivedChat.id) {
          return { ...chat, updatedTs: 2000 };
        }
        return chat;
      }),
    });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);

    render();

    try {
      const archiveButton = document.body.querySelector(
        '[data-agent-compact-rail] [aria-label="agent.archived-only-chats"]'
      ) as HTMLButtonElement;
      expect(archiveButton).toBeInstanceOf(HTMLButtonElement);
      act(() => archiveButton.click());

      const row = document.body.querySelector(
        `[data-agent-chat-row="${archivedChat.id}"]`
      );
      const menuButton = row?.querySelector(
        "[data-agent-archived-chat-menu]"
      ) as HTMLButtonElement;
      expect(menuButton).toBeInstanceOf(HTMLButtonElement);
      await act(async () => {
        menuButton.dispatchEvent(
          new MouseEvent("click", { bubbles: true, cancelable: true })
        );
        await Promise.resolve();
      });

      const agentRoot = document.getElementById("bb-react-layer-agent");
      const overlayRoot = document.getElementById("bb-react-layer-overlay");
      expect(
        agentRoot?.querySelector("[data-agent-dropdown-menu-content]")
      ).toBeInstanceOf(HTMLDivElement);
      expect(agentRoot?.querySelector("[data-agent-delete-chat]")).toBeInstanceOf(
        HTMLElement
      );
      expect(
        overlayRoot?.querySelector("[data-agent-dropdown-menu-content]") ?? null
      ).toBeNull();

      const deleteButton = agentRoot?.querySelector(
        "[data-agent-delete-chat]"
      ) as HTMLElement;
      await act(async () => {
        deleteButton.dispatchEvent(
          new MouseEvent("click", { bubbles: true, cancelable: true })
        );
        await Promise.resolve();
      });

      expect(
        agentRoot?.querySelector("[data-agent-delete-chat-confirmation]")
      ).toBeInstanceOf(HTMLDivElement);
      expect(agentRoot?.textContent?.includes("agent.delete-chat-confirmation")).toBe(
        true
      );
      expect(
        overlayRoot?.querySelector("[data-agent-delete-chat-confirmation]") ?? null
      ).toBeNull();
    } finally {
      unmount();
    }
  });

  test("mounts agent tooltip content into the agent layer root", async () => {
    vi.useFakeTimers();

    const { render, unmount } = renderIntoContainer(<AgentWindow />);

    render();

    const trigger = document.body.querySelector(
      "[aria-label='agent.new-chat']"
    ) as HTMLButtonElement | null;

    expect(trigger).toBeInstanceOf(HTMLButtonElement);

    await act(async () => {
      trigger?.dispatchEvent(new FocusEvent("focusin", { bubbles: true }));
      vi.advanceTimersByTime(100);
    });

    const agentRoot = document.getElementById("bb-react-layer-agent");
    const overlayRoot = document.getElementById("bb-react-layer-overlay");

    expect(
      agentRoot?.querySelector("[data-agent-tooltip-content]")
    ).toBeInstanceOf(HTMLDivElement);
    expect(agentRoot?.textContent).toContain("agent.new-chat");
    expect(
      overlayRoot?.querySelector("[data-agent-tooltip-content]") ?? null
    ).toBeNull();

    unmount();
  });

  test("selects the next archived chat after deleting the current archived chat", async () => {
    const activeChatId = useAgentStore.getState().currentChatId!;
    const firstArchivedChat = useAgentStore.getState().createChat({
      title: "First archived",
      archived: true,
      select: false,
    });
    const secondArchivedChat = useAgentStore.getState().createChat({
      title: "Second archived",
      archived: true,
      select: false,
    });

    useAgentStore.setState({
      chats: useAgentStore.getState().chats.map((chat) => {
        if (chat.id === activeChatId) {
          return { ...chat, updatedTs: 3000 };
        }
        if (chat.id === firstArchivedChat.id) {
          return { ...chat, updatedTs: 2000 };
        }
        if (chat.id === secondArchivedChat.id) {
          return { ...chat, updatedTs: 1000 };
        }
        return chat;
      }),
      currentChatId: firstArchivedChat.id,
    });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);

    render();

    try {
      const archiveButton = document.body.querySelector(
        '[data-agent-compact-rail] [aria-label="agent.archived-only-chats"]'
      ) as HTMLButtonElement;
      expect(archiveButton).toBeInstanceOf(HTMLButtonElement);
      act(() => archiveButton.click());

      const firstRow = document.body.querySelector(
        `[data-agent-chat-row="${firstArchivedChat.id}"]`
      );
      const menuButton = firstRow?.querySelector(
        "[data-agent-archived-chat-menu]"
      ) as HTMLButtonElement;
      expect(menuButton).toBeInstanceOf(HTMLButtonElement);
      await act(async () => {
        menuButton.dispatchEvent(
          new MouseEvent("click", { bubbles: true, cancelable: true })
        );
        await Promise.resolve();
      });

      const deleteButton = document.body.querySelector(
        "[data-agent-delete-chat]"
      ) as HTMLElement;
      expect(deleteButton).toBeInstanceOf(HTMLElement);
      act(() => {
        deleteButton.dispatchEvent(
          new MouseEvent("click", { bubbles: true, cancelable: true })
        );
      });

      const confirmButton = Array.from(
        document.body.querySelectorAll("button")
      ).find((button) => button.textContent === "common.delete");

      act(() => {
        confirmButton?.dispatchEvent(
          new MouseEvent("click", { bubbles: true, cancelable: true })
        );
      });

      expect(useAgentStore.getState().getChat(firstArchivedChat.id)).toBeNull();
      expect(useAgentStore.getState().currentChatId).toBe(secondArchivedChat.id);
    } finally {
      unmount();
    }
  });

  test("marks single-chat Archive as a destructive menu action", async () => {
    const chatId = useAgentStore.getState().currentChatId!;
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    try {
      render();
      await openChatMenu(chatId);
      expect(getLayerRoot("agent").querySelector("[data-agent-archive-chat]")).toHaveClass(
        "text-error",
        "data-highlighted:bg-error/10"
      );
    } finally {
      unmount();
    }
  });

  test.each([1200, 700, 390])(
    "confirms archiving the chosen chat from its Agent menu at width %s",
    async (width) => {
      useAgentStore.setState({ size: { width, height: 600 } });
      const store = useAgentStore.getState();
      const currentChatId = store.currentChatId!;
      const targetChat = store.createChat({
        title: "Archive this conversation",
        context: "projects/orders",
        select: false,
      });
      const { render, unmount } = renderIntoContainer(<AgentWindow />);
      try {
        render();
        if (width < 480) {
          act(() => {
            (
              document.body.querySelector(
                '[aria-label="agent.chat-list-label"]'
              ) as HTMLButtonElement
            ).click();
          });
        } else if (width < 720) {
          await act(async () => {
            (
              document.body.querySelector(
                '[data-agent-compact-rail] [aria-label="agent.chat-list-label"]'
              ) as HTMLButtonElement
            ).click();
          });
        }

        await selectChatMenuAction(targetChat.id, "[data-agent-archive-chat]");

        expect(store.getChat(targetChat.id)?.archived).toBe(false);
        expect(useAgentStore.getState().currentChatId).toBe(currentChatId);
        const agentRoot = getLayerRoot("agent");
        let confirmation = agentRoot.querySelector(
          "[data-agent-archive-chat-confirmation]"
        ) as HTMLElement;
        expect(confirmation).toHaveAttribute("role", "dialog");
        expectRegularAgentConfirmation(confirmation);
        expect(confirmation.textContent).toContain("agent.archive-chat-confirmation");
        expect(confirmation.textContent).toContain("agent.archive-chat-consequences");
        expect(within(confirmation).getByRole("button", { name: "common.archive" })).toHaveClass("bg-error");
        expect(
          getLayerRoot("overlay").querySelector(
            "[data-agent-archive-chat-confirmation]"
          )
        ).toBeNull();

        await act(async () => {
          Array.from(confirmation.querySelectorAll("button"))
            .find((button) => button.textContent === "common.cancel")!
            .click();
        });
        expect(store.getChat(targetChat.id)?.archived).toBe(false);
        expect(agentRoot.querySelector("[data-agent-archive-chat-confirmation]")).toBeNull();

        await selectChatMenuAction(targetChat.id, "[data-agent-archive-chat]");
        confirmation = agentRoot.querySelector(
          "[data-agent-archive-chat-confirmation]"
        ) as HTMLElement;
        await act(async () => {
          Array.from(confirmation.querySelectorAll("button"))
            .find((button) => button.textContent === "common.archive")!
            .click();
        });
        expect(store.getChat(targetChat.id)?.archived).toBe(true);
        expect(store.getChat(currentChatId)?.archived).toBe(false);
        expect(useAgentStore.getState().currentChatId).toBe(currentChatId);
      } finally {
        unmount();
      }
    }
  );

  test("keeps the running chat selected when archiving it from the active list", async () => {
    const chatId = useAgentStore.getState().currentChatId!;
    useAgentStore.getState().startChatRun(chatId, {
      path: "/projects/demo",
      title: "Demo",
    });

    const { render, unmount } = renderIntoContainer(<AgentWindow />);

    render();

    await selectChatMenuAction(chatId, "[data-agent-archive-chat]");

    const confirmation = getLayerRoot("agent").querySelector(
      "[data-agent-archive-chat-confirmation]"
    ) as HTMLElement;
    expect(useAgentStore.getState().getChat(chatId)?.archived).toBe(false);
    await act(async () => {
      Array.from(confirmation.querySelectorAll("button"))
        .find((button) => button.textContent === "common.archive")!
        .click();
    });

    expect(useAgentStore.getState().getChat(chatId)?.archived).toBe(true);
    expect(useAgentStore.getState().currentChatId).toBe(chatId);

    unmount();
  });

  test("vertically aligns each chat title with its action menu", () => {
    const { render, unmount } = renderIntoContainer(<AgentWindow />);
    render();

    const menuButton = document.body.querySelector(
      "[data-agent-chat-menu]"
    ) as HTMLButtonElement | null;
    const title = document.body.querySelector(
      "[data-agent-chat-title]"
    ) as HTMLDivElement | null;
    const rowContent = title?.parentElement?.parentElement;

    expect(menuButton).toBeInstanceOf(HTMLButtonElement);
    expect(rowContent).toBeInstanceOf(HTMLDivElement);
    expect(rowContent?.className).toContain("items-center");

    unmount();
  });

  test("anchors the window at the bottom right without a drag affordance", () => {
    const { render, unmount } = renderIntoContainer(<AgentWindow />);

    render();

    const windowEl = document.body.querySelector(
      "[data-agent-window]"
    ) as HTMLDivElement | null;
    const header = document.body.querySelector(
      "[data-agent-window-header]"
    ) as HTMLDivElement | null;

    expect(windowEl).toBeInstanceOf(HTMLDivElement);
    expect(header).toBeInstanceOf(HTMLDivElement);
    expect(windowEl?.style.right).toBe("16px");
    expect(windowEl?.style.bottom).toBe("16px");
    expect(windowEl?.style.left).toBe("");
    expect(windowEl?.style.top).toBe("");
    expect(header?.className).not.toContain("cursor-move");
    expect(
      Array.from(
        document.body.querySelectorAll("[data-agent-window-resize-zone]"),
        (zone) => zone.getAttribute("data-agent-window-resize-zone")
      )
    ).toEqual(["n", "w", "nw"]);

    act(() => {
      header?.dispatchEvent(
        new PointerEvent("pointerdown", {
          bubbles: true,
          button: 0,
          clientX: 150,
          clientY: 150,
        })
      );
      document.dispatchEvent(
        new PointerEvent("pointermove", {
          bubbles: true,
          clientX: 180,
          clientY: 190,
        })
      );
      document.dispatchEvent(
        new PointerEvent("pointerup", {
          bubbles: true,
          clientX: 180,
          clientY: 190,
        })
      );
    });

    expect(windowEl?.style.right).toBe("16px");
    expect(windowEl?.style.bottom).toBe("16px");
    expect(windowEl?.style.left).toBe("");
    expect(windowEl?.style.top).toBe("");

    unmount();
  });

});
