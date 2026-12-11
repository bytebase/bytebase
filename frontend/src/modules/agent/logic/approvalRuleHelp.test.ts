import { create } from "@bufbuild/protobuf";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { ExprType } from "@/modules/cel/types";
import { useAppStore } from "@/stores/app";
import { ActuatorInfoSchema } from "@/types/proto-es/v1/actuator_service_pb";
import {
  SettingSchema,
  WorkspaceApprovalSetting_Rule_Source as Source,
} from "@/types/proto-es/v1/setting_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import { WorkspaceSchema } from "@/types/proto-es/v1/workspace_service_pb";
import { useAgentStore } from "../store/agent";
import type { ApprovalRuleDraftEditorSnapshot } from "./approvalRuleDraftTarget";
import {
  canStartApprovalRuleHelp,
  startApprovalRuleHelp,
} from "./approvalRuleHelp";
import type { AgentChat, AgentRunCheckpoint } from "./types";

const route = vi.hoisted(() => ({ fullPath: "/custom-approval" }));
vi.mock("@/app/router", () => ({
  router: {
    currentRoute: {
      get value() {
        return route;
      },
    },
  },
}));

const context = {
  workspaceName: "workspaces/example",
  userName: "users/member@example.com",
};
const email = "member@example.com";
const appDefaults = useAppStore.getInitialState();
const agentDefaults = useAgentStore.getInitialState();
const snapshot = (): ApprovalRuleDraftEditorSnapshot => ({
  mode: "create",
  source: Source.CHANGE_DATABASE,
  title: "Local title",
  description: "Keep local description",
  condition: { type: ExprType.ConditionGroup, operator: "_&&_", args: [] },
  conditionComplete: false,
  roles: [],
  noApprovalRequired: false,
  sessionId: "editor-session",
  revision: "revision-1",
});
const input = () => {
  const editor = snapshot();
  return {
    context,
    editor,
    prompt: "Help me draft this approval rule.",
    isCurrent: vi.fn(() => true),
    bindChat: vi.fn((id: string) => {
      editor.chatId = id;
      return true;
    }),
  };
};
function ownerChat(patch: Partial<AgentChat> = {}) {
  const chat = useAgentStore.getState().createChat({
    workspaceName: context.workspaceName,
    context: context.workspaceName,
    select: false,
  });
  useAgentStore.setState({ chats: [{ ...chat, ...patch }] });
  return chat.id;
}

beforeEach(() => {
  vi.useFakeTimers();
  localStorage.clear();
  document.title = "Custom Approval";
  route.fullPath = "/custom-approval";
  useAppStore.setState(
    {
      ...appDefaults,
      currentUser: create(UserSchema, {
        name: context.userName,
        email,
        workspace: context.workspaceName,
      }),
      workspace: create(WorkspaceSchema, { name: context.workspaceName }),
      serverInfo: create(ActuatorInfoSchema, {
        workspace: context.workspaceName,
        aiEnabled: true,
      }),
      hasWorkspacePermission: () => true,
      hasInstanceFeature: () => true,
    },
    true
  );
  useAgentStore.setState(
    {
      ...agentDefaults,
      chats: [],
      messagesByChatId: {},
      currentChatId: null,
      visible: false,
      workspaceName: context.workspaceName,
      userEmail: email,
      syncState: vi.fn(() => true),
    },
    true
  );
});
afterEach(() => {
  useAgentStore.setState(agentDefaults, true);
  useAppStore.setState(appDefaults, true);
  vi.clearAllTimers();
  vi.useRealTimers();
  vi.restoreAllMocks();
});

describe("approvalRuleHelp", () => {
  test("creates a fresh Workspace default-mode chat using the real queue contract", () => {
    const other = useAgentStore.getState().createChat({
      context: "projects/other",
      workspaceName: context.workspaceName,
    });
    const options = input();
    const before = structuredClone(options.editor);
    expect(canStartApprovalRuleHelp(context)).toBe(true);
    expect(startApprovalRuleHelp(options)).toBe(true);
    const state = useAgentStore.getState();
    const chatId = state.currentChatId!;
    expect(chatId).not.toBe(other.id);
    expect(state.chats).toHaveLength(2);
    expect(state.getChat(chatId)).toMatchObject({
      workspaceName: context.workspaceName,
      context: context.workspaceName,
      archived: false,
    });
    expect(state.queuedUserMessagesByChatId[chatId]).toMatchObject({
      chatId,
      text: options.prompt,
      runMode: "default",
      page: { path: route.fullPath, title: document.title },
    });
    expect(state.queuedUserMessagesByChatId[chatId]).not.toHaveProperty(
      "resourceReference"
    );
    expect(state.queuedUserMessagesByChatId[chatId]).not.toHaveProperty(
      "resourceReferences"
    );
    expect(options.bindChat).toHaveBeenCalledExactlyOnceWith(chatId);
    expect(options.editor).toEqual({ ...before, chatId });
    expect(state.visible).toBe(true);
  });

  test("binds the native owner before the real queue can observe the request", () => {
    const options = input();
    const queue = useAgentStore.getState().queueUserMessage;
    let ownerAtQueue: string | undefined;
    useAgentStore.setState({
      queueUserMessage: (message) => {
        ownerAtQueue = options.editor.chatId;
        queue(message);
      },
    });
    expect(startApprovalRuleHelp(options)).toBe(true);
    expect(ownerAtQueue).toBe(useAgentStore.getState().currentChatId);
  });

  test("starts refinement for the exact saved-rule editor and keeps its target", () => {
    const options = input();
    options.editor.mode = "edit";
    options.editor.savedRule = { index: 2, baselineHash: "a".repeat(64) };
    const savedRule = structuredClone(options.editor.savedRule);
    expect(startApprovalRuleHelp(options)).toBe(true);
    expect(options.editor.savedRule).toEqual(savedRule);
    expect(
      useAgentStore.getState().queuedUserMessagesByChatId[
        useAgentStore.getState().currentChatId!
      ]?.text
    ).toBe(options.prompt);
  });

  test("refuses saved-rule refinement when public AI is disabled", () => {
    const options = input();
    options.editor.mode = "edit";
    options.editor.savedRule = { index: 0, baselineHash: "a".repeat(64) };
    useAppStore.setState({
      serverInfo: create(ActuatorInfoSchema, {
        workspace: context.workspaceName,
        aiEnabled: false,
      }),
    });
    expect(startApprovalRuleHelp(options)).toBe(false);
    expect(useAgentStore.getState().queuedUserMessagesByChatId).toEqual({});
  });

  test.each([undefined, false, true])(
    "starts saved-rule refinement with public AI enabled and private setting %s",
    (enabled) => {
      const options = input();
      options.editor.mode = "edit";
      options.editor.savedRule = { index: 0, baselineHash: "a".repeat(64) };
      useAppStore.setState({
        settingsByName:
          enabled === undefined
            ? {}
            : {
                "settings/AI": create(SettingSchema, {
                  name: "settings/AI",
                  value: { value: { case: "ai", value: { enabled } } },
                }),
              },
      });
      expect(startApprovalRuleHelp(options)).toBe(true);
      const state = useAgentStore.getState();
      expect(state.queuedUserMessagesByChatId[state.currentChatId!]?.text).toBe(
        options.prompt
      );
    }
  );

  test("rejects saved-rule retargeting while binding the chat", () => {
    const options = input();
    options.editor.mode = "edit";
    options.editor.savedRule = { index: 0, baselineHash: "a".repeat(64) };
    options.bindChat.mockImplementation((id) => {
      options.editor.chatId = id;
      options.editor.savedRule!.index = 1;
      return true;
    });
    expect(startApprovalRuleHelp(options)).toBe(false);
    expect(useAgentStore.getState().queuedUserMessagesByChatId).toEqual({});
  });

  test("continues the exact originating chat without creating or rebinding another", () => {
    const chatId = ownerChat();
    const other = useAgentStore.getState().createChat({
      context: "projects/other",
      workspaceName: context.workspaceName,
    });
    const options = input();
    options.editor.chatId = chatId;
    expect(startApprovalRuleHelp(options)).toBe(true);
    const state = useAgentStore.getState();
    expect(state.chats).toHaveLength(2);
    expect(state.currentChatId).toBe(chatId);
    expect(state.getChat(other.id)?.context).toBe("projects/other");
    expect(state.queuedUserMessagesByChatId[chatId]?.runMode).toBe("default");
  });

  test("uses the supplied state for readiness without replacing an unsent composer", () => {
    const chatId = ownerChat();
    const state = useAgentStore.getState();
    expect(canStartApprovalRuleHelp(context, chatId, state)).toBe(true);
    expect(
      canStartApprovalRuleHelp(context, chatId, {
        ...state,
        draftsByChatId: { [chatId]: { text: "Keep my unsent message" } },
      })
    ).toBe(false);
    expect(canStartApprovalRuleHelp(context, chatId, state)).toBe(true);
    expect(
      canStartApprovalRuleHelp(context, chatId, {
        ...state,
        chats: state.chats.map((chat) => ({
          ...chat,
          context: "projects/other",
        })),
      })
    ).toBe(false);
  });

  test("rejects a missing previously bound chat rather than replacing it", () => {
    const options = input();
    options.editor.chatId = "deleted-chat";
    expect(startApprovalRuleHelp(options)).toBe(false);
    expect(useAgentStore.getState().chats).toHaveLength(0);
    expect(options.bindChat).not.toHaveBeenCalled();
  });

  test.each([
    "actor",
    "member-workspace",
    "app-workspace",
    "server-workspace",
    "agent-workspace",
    "agent-user",
    "get-permission",
    "set-permission",
    "feature",
  ])("refuses %s ownership or access loss", (reason) => {
    const app = useAppStore.getState();
    if (reason === "actor")
      useAppStore.setState({
        currentUser: {
          ...app.currentUser,
          name: "users/other@example.com",
        } as typeof app.currentUser,
      });
    if (reason === "member-workspace")
      useAppStore.setState({
        currentUser: {
          ...app.currentUser,
          workspace: "workspaces/other",
        } as typeof app.currentUser,
      });
    if (reason === "app-workspace")
      useAppStore.setState({
        workspace: create(WorkspaceSchema, { name: "workspaces/other" }),
      });
    if (reason === "server-workspace")
      useAppStore.setState({
        serverInfo: create(ActuatorInfoSchema, {
          workspace: "workspaces/other",
        }),
      });
    if (reason === "agent-workspace")
      useAgentStore.setState({ workspaceName: "workspaces/other" });
    if (reason === "agent-user")
      useAgentStore.setState({ userEmail: "other@example.com" });
    if (reason.endsWith("permission"))
      useAppStore.setState({
        hasWorkspacePermission: (permission) =>
          permission !==
          (reason === "get-permission" ? "bb.settings.get" : "bb.settings.set"),
      });
    if (reason === "feature")
      useAppStore.setState({ hasInstanceFeature: () => false });
    expect(canStartApprovalRuleHelp(context)).toBe(false);
    expect(startApprovalRuleHelp(input())).toBe(false);
    expect(useAgentStore.getState().chats).toHaveLength(0);
  });

  test.each([
    "running",
    "awaiting_user",
    "paused",
    "error",
    "archived",
    "project",
    "workspace",
    "read-only",
    "capability",
    "legacy",
    "checkpoint",
    "remote",
    "pending",
    "queued",
    "inflight",
    "abort",
    "followup",
    "drain",
    "draft",
    "draft-resource",
  ])("refuses an unavailable owner chat: %s", (reason) => {
    const chatId = ownerChat();
    const state = useAgentStore.getState();
    const patch: Partial<AgentChat> = {};
    if (["running", "awaiting_user", "paused", "error"].includes(reason))
      patch.status = reason as AgentChat["status"];
    if (reason === "archived") patch.archived = true;
    if (reason === "project") patch.context = "projects/other";
    if (reason === "workspace") patch.workspaceName = "workspaces/other";
    if (reason === "read-only") patch.runMode = "read-only";
    if (reason === "capability")
      patch.capability = { kind: "diagnostic" } as AgentChat["capability"];
    if (reason === "legacy")
      patch.legacySqlImport = {
        readOnly: true,
      } as AgentChat["legacySqlImport"];
    if (reason === "checkpoint")
      patch.runCheckpoint = {
        version: 1,
        runId: "run",
        suspension: "token-limit",
        rootUserMessageId: "root",
        throughMessageId: "root",
        bindings: {
          page: { path: route.fullPath, title: "" },
          context: context.workspaceName,
          references: [],
          runMode: "default",
        },
        maskingSections: [],
        phase: "working",
      } satisfies AgentRunCheckpoint;
    useAgentStore.setState({ chats: [{ ...state.chats[0], ...patch }] });
    if (reason === "remote")
      useAgentStore.setState({ remoteBusyChatIds: { [chatId]: true } });
    if (reason === "pending")
      useAgentStore.setState({
        pendingAskByChatId: {
          [chatId]: { kind: "input", prompt: "Wait", toolCallId: "pending" },
        },
      });
    if (reason === "queued")
      state.queueUserMessage({
        chatId,
        text: "Earlier request",
        page: { path: route.fullPath, title: "" },
      });
    if (reason === "inflight")
      useAgentStore.setState({
        queuedUserMessageInFlightByChatId: { [chatId]: true },
      });
    if (reason === "abort")
      useAgentStore.setState({
        abortControllersByChatId: { [chatId]: new AbortController() },
      });
    if (reason === "followup")
      useAgentStore.setState({
        followUpQueuesByChatId: {
          [chatId]: {
            paused: false,
            messages: [
              {
                id: "followup",
                chatId,
                text: "Wait",
                page: { path: route.fullPath, title: "" },
              },
            ],
          },
        },
      });
    if (reason === "drain")
      useAgentStore.setState({ followUpDrainChatIds: { [chatId]: true } });
    if (reason === "draft")
      useAgentStore.setState({
        draftsByChatId: { [chatId]: { text: "Keep my draft" } },
      });
    if (reason === "draft-resource")
      useAgentStore.setState({
        draftsByChatId: {
          [chatId]: {
            text: "",
            project: { name: "projects/other", title: "Other" },
          },
        },
      });
    const before = useAgentStore.getState();
    const options = input();
    options.editor.chatId = chatId;
    expect(canStartApprovalRuleHelp(context, chatId)).toBe(false);
    expect(startApprovalRuleHelp(options)).toBe(false);
    expect(useAgentStore.getState().chats).toEqual(before.chats);
    expect(useAgentStore.getState().queuedUserMessagesByChatId).toEqual(
      before.queuedUserMessagesByChatId
    );
    expect(options.bindChat).not.toHaveBeenCalled();
  });

  test.each(["stale", "edit", "empty-prompt", "source", "session"])(
    "refuses invalid local intent: %s",
    (reason) => {
      const options = input();
      if (reason === "stale") options.isCurrent.mockReturnValue(false);
      if (reason === "edit") options.editor.mode = "edit";
      if (reason === "empty-prompt") options.prompt = "  ";
      if (reason === "source") options.editor.source = -1 as Source;
      if (reason === "session") options.editor.sessionId = "";
      expect(startApprovalRuleHelp(options)).toBe(false);
      expect(useAgentStore.getState().chats).toHaveLength(0);
    }
  );

  test("synchronizes before testing an owner's latest busy state", () => {
    const chatId = ownerChat();
    useAgentStore.setState({
      syncState: () => {
        useAgentStore.setState({ remoteBusyChatIds: { [chatId]: true } });
        return true;
      },
    });
    const options = input();
    options.editor.chatId = chatId;
    expect(startApprovalRuleHelp(options)).toBe(false);
    expect(
      useAgentStore.getState().queuedUserMessagesByChatId[chatId]
    ).toBeUndefined();
  });

  test.each([
    "sync",
    "binding",
    "after-binding",
    "source-after-binding",
    "queue-refused",
    "selection-refused",
  ])("does not report success after %s refusal", (reason) => {
    const options = input();
    if (reason === "sync") useAgentStore.setState({ syncState: () => false });
    if (reason === "binding") options.bindChat.mockReturnValue(false);
    if (reason === "after-binding")
      options.bindChat.mockImplementation((id) => {
        options.editor.chatId = id;
        options.isCurrent.mockReturnValue(false);
        return true;
      });
    if (reason === "source-after-binding")
      options.bindChat.mockImplementation((id) => {
        options.editor.chatId = id;
        options.editor.source = Source.REQUEST_ROLE;
        return true;
      });
    if (reason === "queue-refused")
      useAgentStore.setState({ queueUserMessage: vi.fn() });
    if (reason === "selection-refused")
      useAgentStore.setState({ setCurrentChat: vi.fn() });
    expect(startApprovalRuleHelp(options)).toBe(false);
    expect(useAgentStore.getState().visible).toBe(false);
    if (reason !== "queue-refused")
      expect(
        Object.keys(useAgentStore.getState().queuedUserMessagesByChatId)
      ).toHaveLength(0);
  });

  test.each(["actor", "permission", "route", "revision", "session"])(
    "rechecks %s after binding and before queueing",
    (reason) => {
      const options = input();
      options.bindChat.mockImplementation((id) => {
        options.editor.chatId = id;
        if (reason === "actor")
          useAgentStore.setState({ userEmail: "other@example.com" });
        if (reason === "permission")
          useAppStore.setState({ hasWorkspacePermission: () => false });
        if (reason === "route") route.fullPath = "/other-page";
        if (reason === "revision") options.editor.revision = "new-revision";
        if (reason === "session") options.editor.sessionId = "new-session";
        return true;
      });
      expect(startApprovalRuleHelp(options)).toBe(false);
      expect(useAgentStore.getState().queuedUserMessagesByChatId).toEqual({});
      expect(useAgentStore.getState().visible).toBe(false);
    }
  );

  test("does not claim a successful launch after ownership changes during real queueing", () => {
    const queue = useAgentStore.getState().queueUserMessage;
    useAgentStore.setState({
      queueUserMessage: (message) => {
        queue(message);
        useAgentStore.setState({ userEmail: "other@example.com" });
      },
    });
    expect(startApprovalRuleHelp(input())).toBe(false);
    expect(useAgentStore.getState().visible).toBe(false);
  });
});
