// @vitest-environment node
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ExprType } from "@/modules/cel/types";
import { WorkspaceApprovalSetting_Rule_Source as Source } from "@/types/proto-es/v1/setting_service_pb";
import type { ApprovalRuleDraft } from "./approvalRuleDraft";
import {
  type ApprovalRuleDraftEditorSnapshot,
  applyApprovalRuleDraftInEditor,
  getApprovalRuleEditorSnapshot,
  isApprovalRuleDraftTargetReady,
  openApprovalRuleDraftInEditor,
  registerApprovalRuleDraftEditor,
  registerApprovalRuleDraftOpener,
} from "./approvalRuleDraftTarget";

const mocks = vi.hoisted(() => ({
  state: {
    currentUser: {
      name: "users/member@example.com",
      workspace: "workspaces/example",
    },
    serverInfo: { workspace: "workspaces/example" },
    workspace: { name: "workspaces/example" },
    workspaceResourceName: () => "workspaces/example",
    hasWorkspacePermission: vi.fn(() => true),
    hasInstanceFeature: vi.fn(() => true),
  },
  agent: {
    currentChatId: "approval-chat",
    workspaceName: "workspaces/example",
    getChat: vi.fn(),
  },
}));
vi.mock("@/stores/app", () => ({
  useAppStore: { getState: () => mocks.state },
}));
vi.mock("../store/agent", () => ({
  useAgentStore: { getState: () => mocks.agent },
}));

const context = {
  workspaceName: "workspaces/example",
  userName: "users/member@example.com",
  chatId: "approval-chat",
};
const action = { draftId: "draft-id", messageId: "message-id" };
const condition = {
  type: ExprType.ConditionGroup,
  operator: "_&&_",
  args: [],
} as const;
const draft = (): ApprovalRuleDraft => ({
  source: Source.CHANGE_DATABASE,
  title: "Review changes",
  description: "",
  condition: "true",
  conditionExpr: { ...condition, args: [] },
  roles: ["roles/projectOwner"],
  noApprovalRequired: false,
  baseline: "{}",
});
const snapshot = (): ApprovalRuleDraftEditorSnapshot => ({
  sessionId: "session",
  revision: "revision",
  mode: "create",
  source: Source.CHANGE_DATABASE,
  title: "Local title",
  description: "",
  condition: { ...condition, args: [] },
  conditionComplete: false,
  roles: [],
  noApprovalRequired: false,
});
const cleanups: (() => void)[] = [];
const opener = (source = Source.CHANGE_DATABASE, open = vi.fn()) => {
  cleanups.push(registerApprovalRuleDraftOpener(context, source, open));
  return open;
};
type EditorTarget = Parameters<typeof registerApprovalRuleDraftEditor>[1];
const editor = (
  getSnapshot: EditorTarget["getSnapshot"] = vi.fn(() => snapshot()),
  apply: EditorTarget["apply"] = vi.fn()
) => {
  cleanups.push(
    registerApprovalRuleDraftEditor(context, { getSnapshot, apply })
  );
  return { getSnapshot, apply };
};

beforeEach(() => {
  mocks.state.currentUser.name = context.userName;
  mocks.state.serverInfo.workspace = context.workspaceName;
  mocks.state.hasWorkspacePermission.mockReturnValue(true);
  mocks.state.hasInstanceFeature.mockReturnValue(true);
  mocks.agent.currentChatId = context.chatId;
  mocks.agent.getChat.mockReturnValue({ workspaceName: context.workspaceName });
});
afterEach(() => {
  for (const cleanup of cleanups.splice(0).reverse()) cleanup();
});

describe("approval rule draft native targets", () => {
  it("selects the source-specific opener and passes detached local fields and origin", async () => {
    const other = opener(Source.REQUEST_ACCESS);
    const open = opener();
    const value = draft();
    expect(isApprovalRuleDraftTargetReady(context)).toBe(true);
    await openApprovalRuleDraftInEditor(value, context, action);
    expect(other).not.toHaveBeenCalled();
    expect(open).toHaveBeenCalledWith(value, { ...context, ...action });
    open.mock.calls[0][0].roles.push("roles/changed");
    expect(value.roles).toEqual(["roles/projectOwner"]);
  });

  it("reserves an opening until React registers the editor", async () => {
    const open = opener();
    await openApprovalRuleDraftInEditor(draft(), context, action);
    await expect(
      openApprovalRuleDraftInEditor(draft(), context, action)
    ).rejects.toThrow(/busy/i);
    expect(open).toHaveBeenCalledOnce();
    editor();
    await expect(
      openApprovalRuleDraftInEditor(draft(), context, action)
    ).rejects.toThrow(/open/i);
  });

  it.each(["create", "edit"] as const)(
    "does not replace an open %s form",
    async (mode) => {
      const open = opener();
      editor(vi.fn(() => ({ ...snapshot(), mode })));
      await expect(
        openApprovalRuleDraftInEditor(draft(), context, action)
      ).rejects.toThrow(/open/i);
      expect(open).not.toHaveBeenCalled();
    }
  );

  it("applies only to the exact create-mode session and revision", async () => {
    const current = snapshot();
    const apply = vi.fn();
    editor(
      vi.fn(() => current),
      apply
    );
    await applyApprovalRuleDraftInEditor(draft(), current, context, action);
    expect(apply).toHaveBeenCalledWith(draft(), current, {
      ...context,
      ...action,
    });
    current.revision = "changed";
    await expect(
      applyApprovalRuleDraftInEditor(draft(), snapshot(), context, action)
    ).rejects.toThrow(/changed/i);
    await expect(
      applyApprovalRuleDraftInEditor(draft(), snapshot(), context, action)
    ).rejects.toMatchObject({ name: "DraftHandoffBlockedError" });
    expect(apply).toHaveBeenCalledOnce();
  });

  it("applies a saved-rule proposal only to its captured edit-mode target", async () => {
    const current = {
      ...snapshot(),
      mode: "edit" as const,
      savedRule: {
        index: 1,
        baselineHash:
          "44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a",
      },
    };
    const value = { ...draft(), ruleIndex: 1 };
    const apply = vi.fn();
    editor(() => current, apply);
    await applyApprovalRuleDraftInEditor(value, current, context, action);
    expect(apply).toHaveBeenCalledWith(value, current, {
      ...context,
      ...action,
    });
  });

  it.each(["create", "other-index", "other-baseline", "missing-target"])(
    "rejects saved-rule apply against %s",
    async (kind) => {
      const current = {
        ...snapshot(),
        mode: "edit" as const,
        savedRule: {
          index: 1,
          baselineHash:
            "44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a",
        },
      };
      const expected =
        kind === "create"
          ? snapshot()
          : kind === "missing-target"
            ? { ...snapshot(), mode: "edit" as const }
            : current;
      const value = {
        ...draft(),
        ruleIndex: kind === "other-index" ? 0 : 1,
        baseline: kind === "other-baseline" ? "changed" : "{}",
      };
      const apply = vi.fn();
      editor(() => current, apply);
      await expect(
        applyApprovalRuleDraftInEditor(value, expected, context, action)
      ).rejects.toMatchObject({ name: "DraftHandoffBlockedError" });
      expect(apply).not.toHaveBeenCalled();
    }
  );

  it("never opens a saved-rule refinement as a new rule", async () => {
    const open = opener();
    await expect(
      openApprovalRuleDraftInEditor(
        { ...draft(), ruleIndex: 0 },
        context,
        action
      )
    ).rejects.toThrow(/saved|edit|target|rule/i);
    expect(open).not.toHaveBeenCalled();
  });

  it.each([
    { mode: "edit" as const },
    { source: Source.REQUEST_ACCESS },
    { chatId: "other-chat" },
    { sessionId: "reopened" },
  ])("rejects unrelated or stale editors %j", async (change) => {
    const apply = vi.fn();
    editor(
      vi.fn(() => ({ ...snapshot(), ...change })),
      apply
    );
    await expect(
      applyApprovalRuleDraftInEditor(draft(), snapshot(), context, action)
    ).rejects.toThrow();
    expect(apply).not.toHaveBeenCalled();
  });

  it("returns detached read-only snapshots", async () => {
    const current = snapshot();
    editor(vi.fn(() => current));
    const observed = await getApprovalRuleEditorSnapshot(context);
    observed?.roles.push("roles/changed");
    expect(current.roles).toEqual([]);
    await expect(
      getApprovalRuleEditorSnapshot({
        ...context,
        userName: "users/other@example.com",
      })
    ).rejects.toThrow(/unavailable|editor/i);
  });

  it("refuses a replaced editor after awaiting its snapshot", async () => {
    let resolve!: (value: ApprovalRuleDraftEditorSnapshot) => void;
    editor(
      vi.fn(
        () =>
          new Promise<ApprovalRuleDraftEditorSnapshot>((done) => {
            resolve = done;
          })
      )
    );
    const reading = getApprovalRuleEditorSnapshot(context);
    editor();
    resolve(snapshot());
    await expect(reading).rejects.toThrow(/changed|editor/i);
  });

  it("rechecks permission and identity after asynchronous snapshot reads", async () => {
    let resolve!: (value: ApprovalRuleDraftEditorSnapshot) => void;
    const apply = vi.fn();
    editor(
      vi.fn(
        () =>
          new Promise<ApprovalRuleDraftEditorSnapshot>((done) => {
            resolve = done;
          })
      ),
      apply
    );
    const applying = applyApprovalRuleDraftInEditor(
      draft(),
      snapshot(),
      context,
      action
    );
    mocks.state.hasWorkspacePermission.mockReturnValue(false);
    resolve(snapshot());
    await expect(applying).rejects.toThrow(/permission/i);
    expect(apply).not.toHaveBeenCalled();
  });

  it("rejects lost feature access and stale actors before invoking a target", async () => {
    const open = opener();
    mocks.state.hasInstanceFeature.mockReturnValue(false);
    await expect(
      openApprovalRuleDraftInEditor(draft(), context, action)
    ).rejects.toThrow(/feature/i);
    mocks.state.hasInstanceFeature.mockReturnValue(true);
    mocks.state.currentUser.name = "users/other@example.com";
    await expect(
      openApprovalRuleDraftInEditor(draft(), context, action)
    ).rejects.toThrow(/context/i);
    expect(open).not.toHaveBeenCalled();
  });

  it("blocks concurrent handoffs during an asynchronous apply", async () => {
    let resolve!: () => void;
    const apply = vi.fn(
      () =>
        new Promise<void>((done) => {
          resolve = done;
        })
    );
    editor(
      vi.fn(() => snapshot()),
      apply
    );
    const applying = applyApprovalRuleDraftInEditor(
      draft(),
      snapshot(),
      context,
      action
    );
    await vi.waitFor(() => expect(apply).toHaveBeenCalledOnce());
    await expect(
      applyApprovalRuleDraftInEditor(draft(), snapshot(), context, action)
    ).rejects.toThrow(/busy/i);
    resolve();
    await applying;
  });

  it("rejects a selected chat switch during an asynchronous snapshot before local mutation", async () => {
    let resolve!: (value: ApprovalRuleDraftEditorSnapshot) => void;
    const apply = vi.fn();
    editor(
      vi.fn(
        () =>
          new Promise<ApprovalRuleDraftEditorSnapshot>((done) => {
            resolve = done;
          })
      ),
      apply
    );
    const applying = applyApprovalRuleDraftInEditor(
      draft(),
      snapshot(),
      context,
      action
    );
    mocks.agent.currentChatId = "other-chat";
    resolve(snapshot());
    await expect(applying).rejects.toThrow(/context/i);
    expect(apply).not.toHaveBeenCalled();
  });

  it("does not confuse an unreadable registered editor with a closed form", async () => {
    editor(() => undefined);
    await expect(getApprovalRuleEditorSnapshot(context)).rejects.toThrow(
      /unavailable|editor/i
    );
  });

  it("bounds source snapshots before exposing native fields", async () => {
    editor(() => ({ ...snapshot(), title: "x".repeat(20_001) }));
    await expect(getApprovalRuleEditorSnapshot(context)).rejects.toThrow(
      /large|unavailable|editor/i
    );
  });

  it("does not report a pending opening as a closed editor", async () => {
    opener();
    await openApprovalRuleDraftInEditor(draft(), context, action);
    await expect(getApprovalRuleEditorSnapshot(context)).rejects.toThrow(
      /busy|opening/i
    );
  });

  it.each(["unregistered", "replaced"])(
    "refuses a %s opener after awaiting native opening",
    async (change) => {
      let resolve!: () => void;
      const cleanup = registerApprovalRuleDraftOpener(
        context,
        Source.CHANGE_DATABASE,
        () =>
          new Promise<void>((done) => {
            resolve = done;
          })
      );
      cleanups.push(cleanup);
      const opening = openApprovalRuleDraftInEditor(draft(), context, action);
      if (change === "unregistered") cleanup();
      else opener();
      resolve();
      await expect(opening).rejects.toThrow(/changed|available/i);
    }
  );

  it("refuses an unrelated form mounted during native opening", async () => {
    opener(
      Source.CHANGE_DATABASE,
      vi.fn(() => {
        editor(() => ({
          ...snapshot(),
          source: Source.REQUEST_ACCESS,
          chatId: context.chatId,
        }));
      })
    );
    await expect(
      openApprovalRuleDraftInEditor(draft(), context, action)
    ).rejects.toThrow(/changed|editor/i);
  });
});
