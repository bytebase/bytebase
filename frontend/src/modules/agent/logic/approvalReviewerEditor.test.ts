import { create } from "@bufbuild/protobuf";
import { afterEach, beforeEach, expect, test } from "vitest";
import { ExprType } from "@/modules/cel/types";
import { useAppStore } from "@/stores/app";
import { ActuatorInfoSchema } from "@/types/proto-es/v1/actuator_service_pb";
import { WorkspaceApprovalSetting_Rule_Source as Source } from "@/types/proto-es/v1/setting_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import { WorkspaceSchema } from "@/types/proto-es/v1/workspace_service_pb";
import { getApprovalReviewerEditorSnapshot } from "./approvalReviewerEditor";
import {
  type ApprovalRuleDraftEditorSnapshot,
  registerApprovalRuleDraftEditor,
} from "./approvalRuleDraftTarget";

const context = {
  workspaceName: "workspaces/example",
  userName: "users/member@example.com",
};
const ref = { sessionId: "editor-session", revision: "revision-1" };
const defaults = useAppStore.getInitialState();
const cleanups: (() => void)[] = [];
const snapshot = (): ApprovalRuleDraftEditorSnapshot => ({
  ...ref,
  mode: "create",
  source: Source.CHANGE_DATABASE,
  title: "Unsaved title",
  description: "",
  condition: { type: ExprType.ConditionGroup, operator: "_&&_", args: [] },
  conditionComplete: false,
  roles: ["roles/projectOwner"],
  noApprovalRequired: false,
  chatId: "drafting-chat",
});
const register = (
  getSnapshot: () =>
    | ApprovalRuleDraftEditorSnapshot
    | undefined
    | Promise<ApprovalRuleDraftEditorSnapshot | undefined>
) => {
  const unregister = registerApprovalRuleDraftEditor(context, {
    getSnapshot,
    apply: () => {
      throw new Error("Preview must not apply a draft");
    },
  });
  cleanups.push(unregister);
  return unregister;
};

beforeEach(() => {
  useAppStore.setState(
    {
      ...defaults,
      workspace: create(WorkspaceSchema, { name: context.workspaceName }),
      currentUser: create(UserSchema, {
        name: context.userName,
        email: "member@example.com",
        workspace: context.workspaceName,
      }),
      serverInfo: create(ActuatorInfoSchema, {
        workspace: context.workspaceName,
      }),
      hasWorkspacePermission: (permission) => permission !== "bb.settings.set",
      hasInstanceFeature: () => true,
    },
    true
  );
});
afterEach(() => {
  for (const cleanup of cleanups.splice(0)) cleanup();
  useAppStore.setState(defaults, true);
});

test.each(["create", "edit"] as const)(
  "reads the exact %s editor without requiring write permission or rebinding its drafting chat",
  async (mode) => {
    const current = { ...snapshot(), mode };
    register(() => current);
    const read = await getApprovalReviewerEditorSnapshot(
      context,
      ref,
      () => true
    );
    expect(read).toEqual(current);
    read.roles.push("roles/workspaceAdmin");
    expect(current.roles).toEqual(["roles/projectOwner"]);
    expect(current.chatId).toBe("drafting-chat");
  }
);

test.each([
  { sessionId: "replaced-session", revision: ref.revision },
  { sessionId: ref.sessionId, revision: "new-revision" },
  { sessionId: "", revision: "" },
])(
  "rejects stale or malformed editor binding $sessionId/$revision",
  async (binding) => {
    register(snapshot);
    await expect(
      getApprovalReviewerEditorSnapshot(context, binding, () => true)
    ).rejects.toThrow();
  }
);

test("does not fall back to saved rules after the form closes", async () => {
  register(snapshot)();
  await expect(
    getApprovalReviewerEditorSnapshot(context, ref, () => true)
  ).rejects.toThrow(/editor|form/i);
});

test.each(["permission", "identity", "feature", "execution"])(
  "discards an async snapshot after %s changes",
  async (reason) => {
    let resolve!: (value: ApprovalRuleDraftEditorSnapshot) => void;
    let current = true;
    register(
      () =>
        new Promise((done) => {
          resolve = done;
        })
    );
    const read = getApprovalReviewerEditorSnapshot(context, ref, () => current);
    if (reason === "permission")
      useAppStore.setState({ hasWorkspacePermission: () => false });
    if (reason === "identity")
      useAppStore.setState({
        currentUser: create(UserSchema, {
          name: "users/other@example.com",
          email: "other@example.com",
          workspace: context.workspaceName,
        }),
      });
    if (reason === "feature")
      useAppStore.setState({ hasInstanceFeature: () => false });
    if (reason === "execution") current = false;
    resolve(snapshot());
    await expect(read).rejects.toThrow();
  }
);

test.each(
  [[], [""], ["projectOwner"], ["roles/projectOwner", ""]].map((roles) => ({
    roles,
  }))
)("does not preview an incomplete role sequence $roles", async ({ roles }) => {
  register(() => ({ ...snapshot(), roles }));
  await expect(
    getApprovalReviewerEditorSnapshot(context, ref, () => true)
  ).rejects.toThrow(/form changed or is unavailable/);
});

test("rejects a no-approval form instead of reporting its former role holders", async () => {
  register(() => ({ ...snapshot(), noApprovalRequired: true }));
  await expect(
    getApprovalReviewerEditorSnapshot(context, ref, () => true)
  ).rejects.toThrow();
});
