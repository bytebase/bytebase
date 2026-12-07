import { create } from "@bufbuild/protobuf";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { ExprType } from "@/modules/cel/types";
import { useAppStore } from "@/stores/app";
import { ActuatorInfoSchema } from "@/types/proto-es/v1/actuator_service_pb";
import { WorkspaceApprovalSetting_Rule_Source as Source } from "@/types/proto-es/v1/setting_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import { WorkspaceSchema } from "@/types/proto-es/v1/workspace_service_pb";
import { useAgentStore } from "../store/agent";
import { startApprovalReviewerHelp } from "./approvalReviewerHelp";
import type { ApprovalRuleDraftEditorSnapshot } from "./approvalRuleDraftTarget";

const route = vi.hoisted(() => ({
  name: "workspace.custom-approval",
  fullPath: "/custom-approval",
}));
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
const appDefaults = useAppStore.getInitialState();
const agentDefaults = useAgentStore.getInitialState();
const prompt =
  "Show me who could review using this unsaved approval rule. Do not change or save anything.";
const editor = (): ApprovalRuleDraftEditorSnapshot => ({
  mode: "create",
  source: Source.CHANGE_DATABASE,
  title: "Local title",
  description: "",
  condition: { type: ExprType.ConditionGroup, operator: "_&&_", args: [] },
  conditionComplete: false,
  roles: ["roles/projectOwner"],
  noApprovalRequired: false,
  sessionId: "editor-session",
  revision: "revision-1",
  chatId: "drafting-chat",
});
beforeEach(() => {
  vi.useFakeTimers();
  localStorage.clear();
  useAppStore.setState(
    {
      ...appDefaults,
      workspace: create(WorkspaceSchema, { name: context.workspaceName }),
      currentUser: create(UserSchema, {
        name: context.userName,
        email: "member@example.com",
        workspace: context.workspaceName,
      }),
      serverInfo: create(ActuatorInfoSchema, {
        workspace: context.workspaceName,
        aiEnabled: true,
      }),
      hasWorkspacePermission: (permission) => permission !== "bb.settings.set",
      hasInstanceFeature: () => true,
    },
    true
  );
  useAgentStore.setState(
    {
      ...agentDefaults,
      chats: [],
      currentChatId: null,
      visible: false,
      workspaceName: context.workspaceName,
      userEmail: "member@example.com",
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
});

test("starts a separate bound read-only preview without rebinding the drafting chat or changing form fields", () => {
  const initialAgent = useAgentStore.getState();
  const existing = initialAgent.createChat({
    context: context.workspaceName,
    workspaceName: context.workspaceName,
  });
  initialAgent.setDraft(existing.id, { text: "Keep my unsent draft" });
  const current = { ...editor(), chatId: existing.id };
  const before = structuredClone(current);
  expect(
    startApprovalReviewerHelp(context, prompt, {
      editor: current,
      isCurrent: () => true,
    })
  ).toBe(true);
  const agent = useAgentStore.getState();
  const chat = agent.getChat(agent.currentChatId!)!;
  expect(chat.id).not.toBe(existing.id);
  expect(chat).toMatchObject({
    approvalReviewerLookup: true,
    approvalReviewerEditor: {
      sessionId: current.sessionId,
      revision: current.revision,
    },
  });
  expect(agent.queuedUserMessagesByChatId[chat.id]).toMatchObject({
    text: prompt,
    runMode: "read-only",
  });
  expect(agent.getDraft(existing.id).text).toBe("Keep my unsent draft");
  expect(current).toEqual(before);
  expect(agent.visible).toBe(true);
});

test.each(["permission", "form"])(
  "rejects %s changes during Agent startup",
  (reason) => {
    let current = true;
    useAgentStore.setState({
      syncState: () => {
        if (reason === "permission")
          useAppStore.setState({ hasWorkspacePermission: () => false });
        else current = false;
        return true;
      },
    });
    expect(
      startApprovalReviewerHelp(context, prompt, {
        editor: editor(),
        isCurrent: () => current,
      })
    ).toBe(false);
    expect(useAgentStore.getState().visible).toBe(false);
    expect(useAgentStore.getState().chats).toHaveLength(0);
  }
);

test.each([
  { roles: [] },
  { roles: [""] },
  { noApprovalRequired: true },
  { sessionId: "" },
  { revision: "" },
])("rejects invalid preview fields %j", (patch) => {
  expect(
    startApprovalReviewerHelp(context, prompt, {
      editor: { ...editor(), ...patch },
      isCurrent: () => true,
    })
  ).toBe(false);
  expect(useAgentStore.getState().chats).toHaveLength(0);
});

test("keeps the page-level lookup unbound to any editor", () => {
  expect(
    startApprovalReviewerHelp(context, "Who can review saved flows?")
  ).toBe(true);
  const agent = useAgentStore.getState();
  expect(
    agent.getChat(agent.currentChatId!)?.approvalReviewerEditor
  ).toBeUndefined();
});

test("does not open a preview if queueing changed its editor binding", () => {
  const queue = useAgentStore.getState().queueUserMessage;
  useAgentStore.setState({
    queueUserMessage: (message) => {
      queue(message);
      useAgentStore.setState((state) => ({
        chats: state.chats.map((chat) =>
          chat.id === message.chatId
            ? {
                ...chat,
                approvalReviewerEditor: {
                  sessionId: "other-session",
                  revision: "other-revision",
                },
              }
            : chat
        ),
      }));
    },
  });
  expect(
    startApprovalReviewerHelp(context, prompt, {
      editor: editor(),
      isCurrent: () => true,
    })
  ).toBe(false);
  expect(useAgentStore.getState().visible).toBe(false);
});
