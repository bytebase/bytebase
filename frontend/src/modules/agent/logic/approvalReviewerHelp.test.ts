import { create } from "@bufbuild/protobuf";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { useAppStore } from "@/stores/app";
import { ActuatorInfoSchema } from "@/types/proto-es/v1/actuator_service_pb";
import {
  SettingSchema,
  WorkspaceApprovalSetting_Rule_Source as Source,
} from "@/types/proto-es/v1/setting_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import { WorkspaceSchema } from "@/types/proto-es/v1/workspace_service_pb";
import { useAgentStore } from "../store/agent";
import { startApprovalReviewerHelp } from "./approvalReviewerHelp";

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
  "Show me who can review in these approval flows. Guide me one step at a time.";
const flow = () => ({
  source: Source.CHANGE_DATABASE,
  title: "Local title",
  roles: ["roles/projectOwner"],
});
beforeEach(() => {
  vi.useFakeTimers();
  localStorage.clear();
  route.name = "workspace.custom-approval";
  route.fullPath = "/custom-approval";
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
  vi.restoreAllMocks();
  useAgentStore.setState(agentDefaults, true);
  useAppStore.setState(appDefaults, true);
  vi.clearAllTimers();
  vi.useRealTimers();
});

test("starts a separate read-only lookup with a captured flow without rebinding the drafting chat", () => {
  const initialAgent = useAgentStore.getState();
  const existing = initialAgent.createChat({
    context: context.workspaceName,
    workspaceName: context.workspaceName,
  });
  initialAgent.setDraft(existing.id, { text: "Keep my unsent draft" });
  const current = flow();
  expect(startApprovalReviewerHelp(context, prompt, current)).toBe(true);
  current.roles.push("roles/projectDeveloper");
  current.title = "Changed local title";
  const agent = useAgentStore.getState();
  const chat = agent.getChat(agent.currentChatId!)!;
  expect(chat.id).not.toBe(existing.id);
  expect(chat).toMatchObject({
    approvalReviewerLookup: true,
    approvalReviewerFlow: {
      source: Source.CHANGE_DATABASE,
      title: "Local title",
      roles: ["roles/projectOwner"],
    },
  });
  expect(agent.queuedUserMessagesByChatId[chat.id]).toMatchObject({
    text: prompt,
    runMode: "read-only",
  });
  expect(agent.getDraft(existing.id).text).toBe("Keep my unsent draft");
  expect(agent.visible).toBe(true);
});

test("captures the flow before Agent startup can change the caller's fields", () => {
  const current = flow();
  useAgentStore.setState({
    syncState: () => {
      current.roles.push("roles/projectDeveloper");
      current.title = "Changed during startup";
      return true;
    },
  });
  expect(startApprovalReviewerHelp(context, prompt, current)).toBe(true);
  const agent = useAgentStore.getState();
  expect(agent.getChat(agent.currentChatId!)?.approvalReviewerFlow).toEqual({
    source: Source.CHANGE_DATABASE,
    title: "Local title",
    roles: ["roles/projectOwner"],
  });
});

test.each(["permission", "server AI", "identity", "route"])(
  "rejects %s changes during Agent startup",
  (reason) => {
    useAgentStore.setState({
      syncState: () => {
        if (reason === "permission")
          useAppStore.setState({ hasWorkspacePermission: () => false });
        if (reason === "server AI")
          useAppStore.setState({
            serverInfo: create(ActuatorInfoSchema, {
              workspace: context.workspaceName,
              aiEnabled: false,
            }),
          });
        if (reason === "identity")
          useAppStore.setState({
            currentUser: create(UserSchema, {
              name: "users/other@example.com",
              email: "other@example.com",
              workspace: context.workspaceName,
            }),
          });
        if (reason === "route") route.fullPath = "/custom-approval?other";
        return true;
      },
    });
    expect(startApprovalReviewerHelp(context, prompt, flow())).toBe(false);
    expect(useAgentStore.getState().visible).toBe(false);
    expect(useAgentStore.getState().chats).toHaveLength(0);
  }
);

test.each(["before startup", "during startup"])(
  "uses public AI readiness despite a stale disabled private setting %s",
  (when) => {
    const cacheDisabledSetting = () =>
      useAppStore.setState({
        settingsByName: {
          "settings/AI": create(SettingSchema, {
            value: { value: { case: "ai", value: { enabled: false } } },
          }),
        },
      });
    if (when === "before startup") cacheDisabledSetting();
    else
      useAgentStore.setState({
        syncState: () => {
          cacheDisabledSetting();
          return true;
        },
      });
    const readSetting = vi.spyOn(
      useAppStore.getState(),
      "getOrFetchSettingByName"
    );
    expect(startApprovalReviewerHelp(context, prompt, flow())).toBe(true);
    expect(useAgentStore.getState().visible).toBe(true);
    expect(readSetting).not.toHaveBeenCalled();
  }
);

test.each([
  { source: -1 as Source },
  { roles: [] },
  { roles: [""] },
  { roles: ["not-a-role"] },
])("rejects invalid captured flow fields %j", (patch) => {
  expect(
    startApprovalReviewerHelp(context, prompt, { ...flow(), ...patch })
  ).toBe(false);
  expect(useAgentStore.getState().chats).toHaveLength(0);
});

test("keeps the page-level lookup on saved flows", () => {
  expect(
    startApprovalReviewerHelp(context, "Who can review saved flows?")
  ).toBe(true);
  const agent = useAgentStore.getState();
  expect(
    agent.getChat(agent.currentChatId!)?.approvalReviewerFlow
  ).toBeUndefined();
});
