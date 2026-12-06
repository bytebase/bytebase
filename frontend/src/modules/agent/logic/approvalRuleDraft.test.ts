// @vitest-environment node
import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError, createClient } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { authInterceptor } from "@/api/middlewares/authInterceptorMiddleware";
import { ExprType } from "@/modules/cel/types";
import type { AppStoreState } from "@/stores/app/types";
import {
  type Expr,
  ExprSchema,
} from "@/types/proto-es/google/api/expr/v1alpha1/syntax_pb";
import { CelService } from "@/types/proto-es/v1/cel_service_pb";
import { State } from "@/types/proto-es/v1/common_pb";
import {
  InstanceSchema,
  InstanceService,
} from "@/types/proto-es/v1/instance_service_pb";
import {
  ProjectSchema,
  ProjectService,
} from "@/types/proto-es/v1/project_service_pb";
import { RoleSchema, RoleService } from "@/types/proto-es/v1/role_service_pb";
import {
  SettingSchema,
  SettingService,
  WorkspaceApprovalSetting_Rule_Source as Source,
} from "@/types/proto-es/v1/setting_service_pb";
import {
  PlanType,
  SubscriptionSchema,
  SubscriptionService,
} from "@/types/proto-es/v1/subscription_service_pb";
import {
  assertApprovalRuleDraftContext,
  buildApprovalRuleDraftSetting,
  canonicalApprovalRuleDraftBaseline,
  consumeApprovalRuleDraft,
  getApprovalRuleDraft,
  getApprovalRuleDraftSource,
  prepareApprovalRuleDraft,
  revalidateApprovalRuleDraft,
  validateApprovalRuleDraft,
} from "./approvalRuleDraft";
import { getObservedApprovalRuleDraft } from "./approvalRuleDraftObservation";
import type { ApprovalRuleDraftEditorSnapshot } from "./approvalRuleDraftTarget";

const mocks = vi.hoisted(() => ({
  state: undefined as unknown as AppStoreState,
  getSetting: vi.fn(),
  updateSetting: vi.fn(),
  getRole: vi.fn(),
  getProject: vi.fn(),
  getInstance: vi.fn(),
  batchParse: vi.fn(),
  batchDeparse: vi.fn(),
  getSnapshot: vi.fn(),
  getSubscription: vi.fn(),
  refreshTokens: vi.fn(),
  permission: vi.fn(),
  feature: vi.fn(),
  agent: {
    currentChatId: "approval-chat",
    workspaceName: "workspaces/example",
    getChat: vi.fn(),
  },
}));
vi.mock("@/stores/app", () => ({
  useAppStore: { getState: () => mocks.state },
}));
vi.mock("@/api", () => ({
  settingServiceClientConnect: {
    getSetting: mocks.getSetting,
    updateSetting: mocks.updateSetting,
  },
  roleServiceClientConnect: { getRole: mocks.getRole },
  projectServiceClientConnect: { getProject: mocks.getProject },
  instanceServiceClientConnect: { getInstance: mocks.getInstance },
  subscriptionServiceClientConnect: { getSubscription: mocks.getSubscription },
  celServiceClientConnect: {
    batchParse: mocks.batchParse,
    batchDeparse: mocks.batchDeparse,
  },
}));
vi.mock("@/lib/i18n", () => ({ default: { t: (key: string) => key } }));
vi.mock("@/api/refreshToken", () => ({ refreshTokens: mocks.refreshTokens }));
vi.mock("@/app/router", () => ({
  router: {
    currentRoute: { value: { name: "workspace.setting.approval" } },
    push: vi.fn(),
  },
}));
vi.mock("@/stores", () => ({ pushNotification: vi.fn() }));
vi.mock("./approvalRuleDraftTarget", () => ({
  getApprovalRuleEditorSnapshot: mocks.getSnapshot,
}));
vi.mock("../store/agent", () => ({
  useAgentStore: { getState: () => mocks.agent },
}));

const context = {
  workspaceName: "workspaces/example",
  userName: "users/member@example.com",
  chatId: "approval-chat",
};
const input = {
  source: "CHANGE_DATABASE",
  title: "Review changes",
  description: "Before execution",
  condition: 'resource.project_id == "example"',
  roles: ["roles/projectOwner", "roles/workspaceDBA"],
  noApprovalRequired: false,
};
const ident = (name: string) =>
  create(ExprSchema, { exprKind: { case: "identExpr", value: { name } } });
const string = (value: string) =>
  create(ExprSchema, {
    exprKind: {
      case: "constExpr",
      value: { constantKind: { case: "stringValue", value } },
    },
  });
const boolean = (value: boolean) =>
  create(ExprSchema, {
    exprKind: {
      case: "constExpr",
      value: { constantKind: { case: "boolValue", value } },
    },
  });
const integer = (value: bigint) =>
  create(ExprSchema, {
    exprKind: {
      case: "constExpr",
      value: { constantKind: { case: "int64Value", value } },
    },
  });
const call = (fn: string, args: Expr[]) =>
  create(ExprSchema, {
    exprKind: { case: "callExpr", value: { function: fn, args } },
  });
const equal = (factor: string, value: string) =>
  call("_==_", [ident(factor), string(value)]);
const collection = (factor: string, values: string[], negative = false) => {
  const membership = call("@in", [
    ident(factor),
    create(ExprSchema, {
      exprKind: { case: "listExpr", value: { elements: values.map(string) } },
    }),
  ]);
  return negative ? call("!_", [membership]) : membership;
};
const conjunction = (...args: Expr[]) =>
  args.reduce((left, right) => call("_&&_", [left, right]));
const expressions = new Map<string, Expr>();
const conditionInput = (condition: string, expression: Expr) => {
  expressions.set(condition, expression);
  mocks.batchDeparse.mockResolvedValue({ expressions: [condition] });
  return { ...input, condition };
};
const saved = () =>
  create(SettingSchema, {
    name: "settings/WORKSPACE_APPROVAL",
    value: {
      value: {
        case: "workspaceApproval",
        value: {
          rules: [
            {
              source: Source.REQUEST_ACCESS,
              condition: {
                expression: "true",
                title: "Keep condition metadata",
              },
              template: {
                title: "Existing",
                description: "Preserved",
                flow: { roles: ["roles/projectOwner"] },
              },
            },
          ],
        },
      },
    },
  });
const snapshot = (): ApprovalRuleDraftEditorSnapshot => ({
  sessionId: "session",
  revision: "revision",
  mode: "create",
  source: Source.CHANGE_DATABASE,
  title: "Unsaved",
  description: "",
  condition: { type: ExprType.ConditionGroup, operator: "_&&_", args: [] },
  conditionComplete: false,
  roles: [],
  noApprovalRequired: false,
});
const ids: string[] = [];

beforeEach(() => {
  vi.resetAllMocks();
  expressions.clear();
  expressions.set(input.condition, equal("resource.project_id", "example"));
  expressions.set("true", boolean(true));
  mocks.state = {
    currentUser: { name: context.userName, workspace: context.workspaceName },
    serverInfo: { workspace: context.workspaceName },
    workspace: { name: context.workspaceName },
    workspaceResourceName: () => context.workspaceName,
    hasWorkspacePermission: mocks.permission,
    hasInstanceFeature: mocks.feature,
    refreshSubscription: mocks.getSubscription,
  } as unknown as AppStoreState;
  mocks.permission.mockReturnValue(true);
  mocks.feature.mockReturnValue(true);
  mocks.getSubscription.mockResolvedValue(
    create(SubscriptionSchema, { plan: PlanType.ENTERPRISE })
  );
  mocks.refreshTokens.mockResolvedValue(undefined);
  mocks.agent.currentChatId = context.chatId;
  mocks.agent.workspaceName = context.workspaceName;
  mocks.agent.getChat.mockReturnValue({ workspaceName: context.workspaceName });
  mocks.getSetting.mockImplementation(async (request) =>
    request.name === "settings/ENVIRONMENT"
      ? create(SettingSchema, {
          name: request.name,
          value: {
            value: {
              case: "environment",
              value: {
                environments: [
                  {
                    name: "environments/prod",
                    id: "prod",
                    title: "Production",
                  },
                ],
              },
            },
          },
        })
      : saved()
  );
  mocks.getRole.mockImplementation(async (request) =>
    create(RoleSchema, { name: request.name })
  );
  mocks.getProject.mockImplementation(async (request) =>
    create(ProjectSchema, { name: request.name, state: State.ACTIVE })
  );
  mocks.getInstance.mockImplementation(async (request) =>
    create(InstanceSchema, { name: request.name, state: State.ACTIVE })
  );
  mocks.batchParse.mockImplementation(async (request) => ({
    expressions: request.expressions.map(
      (expression: string) => expressions.get(expression) ?? create(ExprSchema)
    ),
  }));
  mocks.batchDeparse.mockResolvedValue({ expressions: [input.condition] });
  mocks.getSnapshot.mockResolvedValue(undefined);
  mocks.updateSetting.mockImplementation(async (request) => request.setting);
});
afterEach(() => {
  vi.useRealTimers();
  for (const id of ids.splice(0)) consumeApprovalRuleDraft(id, context);
});

describe("validated approval rule drafts", () => {
  it("validates and appends to fresh saved protobuf rules without persistent writes", async () => {
    const existing = saved();
    const draft = await validateApprovalRuleDraft(input, context);
    expect(draft.source).toBe(Source.CHANGE_DATABASE);
    expect(draft.roles).toEqual(input.roles);
    expect(draft.conditionExpr.args).toHaveLength(1);
    expect(draft.baseline).toBe(canonicalApprovalRuleDraftBaseline(existing));
    const setting = buildApprovalRuleDraftSetting(draft);
    expect(setting.value?.value.case).toBe("workspaceApproval");
    if (setting.value?.value.case !== "workspaceApproval")
      throw new Error("missing setting");
    expect(setting.value.value.value.rules[0]).toEqual(
      existing.value?.value.case === "workspaceApproval"
        ? existing.value.value.value.rules[0]
        : undefined
    );
    expect(setting.value.value.value.rules[1]).toMatchObject({
      source: Source.CHANGE_DATABASE,
      condition: { expression: input.condition },
      template: {
        title: input.title,
        description: input.description,
        flow: { roles: input.roles },
      },
    });
    expect(mocks.updateSetting).toHaveBeenCalledOnce();
    expect(mocks.updateSetting.mock.calls[0][0]).toMatchObject({
      validateOnly: true,
      allowMissing: true,
    });
  });

  it.each([
    "CHANGE_DATABASE",
    "CREATE_DATABASE",
    "REQUEST_ROLE",
    "REQUEST_ACCESS",
    "SOURCE_UNSPECIFIED",
  ])("supports %s and explicit true catch-all", async (source) => {
    const draft = await validateApprovalRuleDraft(
      { ...input, source, condition: "true" },
      context
    );
    expect(draft.condition).toBe("true");
    expect(draft.conditionExpr.args).toEqual([
      { type: ExprType.RawString, content: "true" },
    ]);
  });

  it("requires an explicit no-approval choice with an empty sequence", async () => {
    const draft = await validateApprovalRuleDraft(
      { ...input, noApprovalRequired: true, roles: [] },
      context
    );
    expect(draft.noApprovalRequired).toBe(true);
    expect(buildApprovalRuleDraftSetting(draft).value?.value.case).toBe(
      "workspaceApproval"
    );
  });

  it.each([
    { source: 1 },
    { source: "EXPORT_DATA" },
    { source: "UNKNOWN" },
    { title: "" },
    { title: "x".repeat(201) },
    { description: "x".repeat(1001) },
    { condition: "x".repeat(20001) },
    { condition: "" },
    { title: "bad\0title" },
    { roles: [] },
    { roles: ["Project owner"] },
    { roles: Array.from({ length: 21 }, () => "roles/projectOwner") },
    { noApprovalRequired: undefined },
    { noApprovalRequired: "true" },
    { noApprovalRequired: true },
    { baseline: "{}" },
    { extra: true },
  ])(
    "rejects invalid or model-controlled fields %j before RPC",
    async (change) => {
      await expect(
        validateApprovalRuleDraft({ ...input, ...change }, context)
      ).rejects.toThrow();
      expect(mocks.getSetting).not.toHaveBeenCalled();
      expect(mocks.updateSetting).not.toHaveBeenCalled();
    }
  );

  it("allows omitted description without inventing content", async () => {
    const { description: _, ...raw } = input;
    expect((await validateApprovalRuleDraft(raw, context)).description).toBe(
      ""
    );
  });

  it.each(["actor", "workspace", "permission"])(
    "rejects stale %s before any privileged RPC",
    async (loss) => {
      if (loss === "actor")
        mocks.state.currentUser!.name = "users/other@example.com";
      if (loss === "workspace")
        mocks.state.serverInfo!.workspace = "workspaces/other";
      if (loss === "permission") mocks.permission.mockReturnValue(false);
      await expect(validateApprovalRuleDraft(input, context)).rejects.toThrow();
      expect(mocks.getSubscription).not.toHaveBeenCalled();
      expect(mocks.getSetting).not.toHaveBeenCalled();
      expect(mocks.batchParse).not.toHaveBeenCalled();
    }
  );

  it.each([undefined, false, "reject"])(
    "fails closed on unverified subscription %s",
    async (value) => {
      if (value === "reject")
        mocks.getSubscription.mockRejectedValue(new Error("offline"));
      else mocks.getSubscription.mockResolvedValue(value);
      await expect(validateApprovalRuleDraft(input, context)).rejects.toThrow(
        /feature|subscription/i
      );
      expect(mocks.getSetting).not.toHaveBeenCalled();
    }
  );

  it("rejects unavailable feature after refreshing subscription", async () => {
    mocks.feature.mockReturnValue(false);
    await expect(validateApprovalRuleDraft(input, context)).rejects.toThrow(
      /feature/i
    );
    expect(mocks.getSetting).not.toHaveBeenCalled();
  });

  it.each(["name", "oneof", "missing"])(
    "rejects partial saved setting %s",
    async (partial) => {
      mocks.getSetting.mockResolvedValue(
        partial === "name"
          ? { ...saved(), name: "settings/OTHER" }
          : partial === "oneof"
            ? create(SettingSchema, {
                name: "settings/WORKSPACE_APPROVAL",
                value: { value: { case: "environment", value: {} } },
              })
            : undefined
      );
      await expect(validateApprovalRuleDraft(input, context)).rejects.toThrow(
        /setting|configuration/i
      );
      expect(mocks.updateSetting).not.toHaveBeenCalled();
    }
  );

  it.each(["missing", "wrong"])(
    "rejects unverified current role identity %s",
    async (partial) => {
      mocks.getRole.mockResolvedValue(
        partial === "missing"
          ? undefined
          : create(RoleSchema, { name: "roles/other" })
      );
      await expect(validateApprovalRuleDraft(input, context)).rejects.toThrow(
        /role/i
      );
      expect(mocks.updateSetting).not.toHaveBeenCalled();
    }
  );

  it("rejects role lookup failures without producing an action", async () => {
    mocks.getRole.mockRejectedValue(new Error("role unavailable"));
    await expect(prepareApprovalRuleDraft(input, context)).rejects.toThrow();
    expect(mocks.updateSetting).not.toHaveBeenCalled();
  });

  it.each(["request.unmask", "resource.table_name"])(
    "does not broaden unsupported fallback factor %s",
    async (factor) => {
      expressions.set(input.condition, equal(factor, "example"));
      await expect(
        validateApprovalRuleDraft(
          { ...input, source: "SOURCE_UNSPECIFIED" },
          context
        )
      ).rejects.toThrow(/selector|factor/i);
      expect(mocks.updateSetting).not.toHaveBeenCalled();
    }
  );

  it("rejects lossy selector conversion of integer to string", async () => {
    expressions.set(
      input.condition,
      call("_==_", [ident("resource.project_id"), integer(123n)])
    );
    await expect(validateApprovalRuleDraft(input, context)).rejects.toThrow(
      /selector|condition/i
    );
    expect(mocks.updateSetting).not.toHaveBeenCalled();
  });

  it("rejects changed deparse roundtrips", async () => {
    expressions.set("changed", equal("resource.project_id", "other"));
    mocks.batchDeparse.mockResolvedValue({ expressions: ["changed"] });
    await expect(validateApprovalRuleDraft(input, context)).rejects.toThrow(
      /condition|conversion/i
    );
    expect(mocks.updateSetting).not.toHaveBeenCalled();
  });

  it.each([
    "resource.project_id",
    "resource.instance_id",
    "resource.environment_id",
    "request.role",
  ])("verifies literal %s identities", async (factor) => {
    const value = factor === "request.role" ? "roles/customReviewer" : "prod";
    expressions.set(input.condition, equal(factor, value));
    await validateApprovalRuleDraft(
      {
        ...input,
        source: factor === "request.role" ? "REQUEST_ROLE" : "CHANGE_DATABASE",
      },
      context
    );
    if (factor === "resource.project_id")
      expect(mocks.getProject).toHaveBeenCalledWith(
        expect.objectContaining({ name: "projects/prod" }),
        expect.anything()
      );
    if (factor === "resource.instance_id")
      expect(mocks.getInstance).toHaveBeenCalledWith(
        expect.objectContaining({ name: "instances/prod" }),
        expect.anything()
      );
    if (factor === "resource.environment_id")
      expect(mocks.getSetting).toHaveBeenCalledWith(
        expect.objectContaining({ name: "settings/ENVIRONMENT" }),
        expect.anything()
      );
    if (factor === "request.role")
      expect(mocks.getRole).toHaveBeenCalledWith(
        expect.objectContaining({ name: "roles/customReviewer" }),
        expect.anything()
      );
  });

  it("rejects inactive or mismatched literal resource identities", async () => {
    mocks.getProject.mockResolvedValue(
      create(ProjectSchema, { name: "projects/other", state: State.ACTIVE })
    );
    await expect(validateApprovalRuleDraft(input, context)).rejects.toThrow(
      /project/i
    );
    expect(mocks.updateSetting).not.toHaveBeenCalled();
  });

  it("checks actor and permission again after every awaited privileged call", async () => {
    mocks.getRole.mockImplementation(async () => {
      mocks.permission.mockReturnValue(false);
      return create(RoleSchema, { name: input.roles[0] });
    });
    await expect(validateApprovalRuleDraft(input, context)).rejects.toThrow(
      /permission/i
    );
    expect(mocks.getRole).toHaveBeenCalledOnce();
    expect(mocks.updateSetting).not.toHaveBeenCalled();
  });

  it("propagates authoritative validate-only failure with no persistent fallback", async () => {
    mocks.updateSetting.mockRejectedValue(
      new Error("backend validation refused")
    );
    await expect(validateApprovalRuleDraft(input, context)).rejects.toThrow(
      /backend validation/
    );
    expect(mocks.updateSetting).toHaveBeenCalledOnce();
    expect(mocks.updateSetting.mock.calls[0][0].validateOnly).toBe(true);
  });

  it("refuses an incomplete validate-only response instead of preparing an action", async () => {
    mocks.updateSetting.mockResolvedValue(
      create(SettingSchema, { name: "settings/WORKSPACE_APPROVAL" })
    );
    await expect(prepareApprovalRuleDraft(input, context)).rejects.toThrow(
      /validation|setting|configuration/i
    );
    expect(mocks.updateSetting).toHaveBeenCalledOnce();
    expect(mocks.updateSetting.mock.calls[0][0].validateOnly).toBe(true);
  });

  it("scopes ephemeral drafts and consumes them once", async () => {
    const prepared = await prepareApprovalRuleDraft(input, context);
    ids.push(prepared.draftId);
    prepared.draft.roles.push("roles/changed");
    const stored = getApprovalRuleDraft(prepared.draftId, context);
    expect(stored?.roles).toEqual(input.roles);
    stored?.roles.push("roles/alsoChanged");
    expect(getApprovalRuleDraft(prepared.draftId, context)?.roles).toEqual(
      input.roles
    );
    expect(
      getApprovalRuleDraft(prepared.draftId, { ...context, chatId: "other" })
    ).toBeUndefined();
    consumeApprovalRuleDraft(prepared.draftId, { ...context, chatId: "other" });
    expect(getApprovalRuleDraft(prepared.draftId, context)).toBeDefined();
    consumeApprovalRuleDraft(prepared.draftId, context);
    expect(getApprovalRuleDraft(prepared.draftId, context)).toBeUndefined();
  });

  it("expires drafts after thirty minutes", async () => {
    vi.useFakeTimers();
    const prepared = await prepareApprovalRuleDraft(input, context);
    ids.push(prepared.draftId);
    vi.advanceTimersByTime(30 * 60 * 1000);
    expect(getApprovalRuleDraft(prepared.draftId, context)).toBeUndefined();
    await expect(
      revalidateApprovalRuleDraft(prepared.draftId, context)
    ).rejects.toThrow(/expired/i);
    await expect(
      revalidateApprovalRuleDraft(prepared.draftId, context)
    ).rejects.toMatchObject({ name: "DraftHandoffBlockedError" });
  });

  it("evicts the oldest draft after one hundred proposals", async () => {
    for (let index = 0; index < 101; index++)
      ids.push((await prepareApprovalRuleDraft(input, context)).draftId);
    expect(getApprovalRuleDraft(ids[0], context)).toBeUndefined();
    expect(getApprovalRuleDraft(ids[100], context)).toBeDefined();
  });

  it("captures detached source ownership and requires the observed revision", async () => {
    const current = snapshot();
    mocks.getSnapshot.mockResolvedValue(current);
    const prepared = await prepareApprovalRuleDraft(input, context, {
      requireSourceMatch: true,
      source: current,
    });
    ids.push(prepared.draftId);
    const observed = getApprovalRuleDraftSource(prepared.draftId, context);
    expect(observed).toEqual(current);
    observed!.roles.push("roles/changed");
    expect(
      getApprovalRuleDraftSource(prepared.draftId, context)?.roles
    ).toEqual([]);
    await expect(
      prepareApprovalRuleDraft(input, context, {
        requireSourceMatch: true,
        source: { ...current, revision: "old" },
      })
    ).rejects.toThrow(/editor|changed/i);
  });

  it.each([
    {},
    { revision: "edited" },
    { sessionId: "reopened" },
    { mode: "edit" as const },
    { source: Source.REQUEST_ACCESS },
    { chatId: "another-chat" },
    { roles: ["roles/workspaceDBA"] },
    {
      condition: {
        type: ExprType.ConditionGroup,
        operator: "_&&_",
        args: [{ type: ExprType.RawString, content: "false" }],
      },
    },
  ])(
    "checks the original restored editor against the live form after clarification: %j",
    async (change) => {
      const original = snapshot();
      const observed = getObservedApprovalRuleDraft(
        [
          { role: "user", content: "Configure approval" },
          {
            role: "assistant",
            toolCalls: [
              { id: "read", name: "get_approval_rule_draft", arguments: "{}" },
            ],
          },
          {
            role: "tool",
            toolCallId: "read",
            content: JSON.stringify({
              status: "unsaved",
              provenance: "local-unsaved",
              draft: original,
            }),
          },
          {
            role: "assistant",
            toolCalls: [
              {
                id: "scope",
                name: "ask_user",
                arguments: '{"kind":"input","prompt":"Which requests?"}',
              },
            ],
          },
          {
            role: "tool",
            toolCallId: "scope",
            content: '{"kind":"input","answer":"All Database Changes"}',
          },
          {
            role: "assistant",
            toolCalls: [
              {
                id: "reviewers",
                name: "ask_user",
                arguments: '{"kind":"input","prompt":"Who should review?"}',
              },
            ],
          },
          {
            role: "tool",
            toolCallId: "reviewers",
            content: '{"kind":"input","answer":"Project Owner"}',
          },
        ],
        context.chatId
      );
      expect(observed).toEqual(original);
      mocks.getSnapshot.mockResolvedValue({ ...original, ...change });
      const prepared = prepareApprovalRuleDraft(input, context, {
        requireSourceMatch: true,
        source: observed,
      });
      if (Object.keys(change).length) {
        await expect(prepared).rejects.toThrow(/editor|changed|form/i);
        expect(mocks.updateSetting).not.toHaveBeenCalled();
      } else {
        const result = await prepared;
        ids.push(result.draftId);
        expect(getApprovalRuleDraftSource(result.draftId, context)).toEqual(
          original
        );
        expect(
          mocks.updateSetting.mock.calls.every(
            ([request]) => request.validateOnly
          )
        ).toBe(true);
      }
    }
  );

  it.each([
    { mode: "edit" as const },
    { source: Source.REQUEST_ACCESS },
    { chatId: "other" },
  ])("refuses an unrelated active editor %j", async (change) => {
    mocks.getSnapshot.mockResolvedValue({ ...snapshot(), ...change });
    await expect(prepareApprovalRuleDraft(input, context)).rejects.toThrow(
      /editor|form/i
    );
    expect(mocks.getSetting).not.toHaveBeenCalled();
  });

  it("refuses asynchronous local edits during preparation", async () => {
    mocks.getSnapshot
      .mockResolvedValueOnce(snapshot())
      .mockResolvedValueOnce({ ...snapshot(), revision: "changed" });
    await expect(prepareApprovalRuleDraft(input, context)).rejects.toThrow(
      /editor|changed/i
    );
  });

  it("refuses changed saved configuration instead of silently rebasing", async () => {
    const prepared = await prepareApprovalRuleDraft(input, context);
    ids.push(prepared.draftId);
    const changed = saved();
    if (changed.value?.value.case === "workspaceApproval")
      changed.value.value.value.rules[0].template!.title = "Concurrent change";
    mocks.getSetting.mockResolvedValue(changed);
    await expect(
      revalidateApprovalRuleDraft(prepared.draftId, context)
    ).rejects.toThrow(/configuration|changed/i);
    await expect(
      revalidateApprovalRuleDraft(prepared.draftId, context)
    ).rejects.toMatchObject({ name: "DraftHandoffBlockedError" });
    expect(getApprovalRuleDraft(prepared.draftId, context)?.baseline).toBe(
      canonicalApprovalRuleDraftBaseline(saved())
    );
    expect(
      mocks.updateSetting.mock.calls.every(
        ([request]) => request.validateOnly === true
      )
    ).toBe(true);
  });

  it("keeps a temporarily unavailable source retryable without consuming it", async () => {
    mocks.getSnapshot.mockResolvedValue(snapshot());
    const prepared = await prepareApprovalRuleDraft(input, context);
    ids.push(prepared.draftId);
    mocks.getSnapshot.mockResolvedValue(undefined);
    const failure = await revalidateApprovalRuleDraft(
      prepared.draftId,
      context
    ).catch((error) => error);
    expect(failure).toMatchObject({ name: "Error" });
    expect(failure.message).toMatch(/unavailable/i);
    expect(getApprovalRuleDraft(prepared.draftId, context)).toBeDefined();
    mocks.getSnapshot.mockResolvedValue(snapshot());
    await expect(
      revalidateApprovalRuleDraft(prepared.draftId, context)
    ).resolves.toBeDefined();
  });

  it("exports a synchronous current-context assertion", () => {
    expect(() => assertApprovalRuleDraftContext(context)).not.toThrow();
    mocks.state.currentUser!.name = "users/other@example.com";
    expect(() => assertApprovalRuleDraftContext(context)).toThrow(/context/i);
  });

  it.each([
    "workspace",
    "workspaceName",
    "userWorkspace",
    "chat",
    "chatWorkspace",
    "agentWorkspace",
  ])("rejects mixed stale ownership facet %s", async (facet) => {
    if (facet === "workspace") mocks.state.workspace!.name = "workspaces/other";
    if (facet === "workspaceName")
      mocks.state.workspaceResourceName = () => "workspaces/other";
    if (facet === "userWorkspace")
      mocks.state.currentUser!.workspace = "workspaces/other";
    if (facet === "chat") mocks.agent.currentChatId = "other-chat";
    if (facet === "chatWorkspace")
      mocks.agent.getChat.mockReturnValue({
        workspaceName: "workspaces/other",
      });
    if (facet === "agentWorkspace")
      mocks.agent.workspaceName = "workspaces/other";
    await expect(validateApprovalRuleDraft(input, context)).rejects.toThrow(
      /context/i
    );
    expect(mocks.getSetting).not.toHaveBeenCalled();
    expect(mocks.getSubscription).not.toHaveBeenCalled();
  });

  it("accepts a current custom reviewer role with a hyphenated resource ID", async () => {
    const value = await validateApprovalRuleDraft(
      { ...input, roles: ["roles/custom-reviewer"] },
      context
    );
    expect(value.roles).toEqual(["roles/custom-reviewer"]);
  });

  it("refuses a chat switch during an awaited read before another RPC", async () => {
    mocks.getSetting.mockImplementation(async () => {
      mocks.agent.currentChatId = "other-chat";
      return saved();
    });
    await expect(validateApprovalRuleDraft(input, context)).rejects.toThrow(
      /context/i
    );
    expect(mocks.batchParse).not.toHaveBeenCalled();
    expect(mocks.updateSetting).not.toHaveBeenCalled();
  });

  describe("closed-set condition values", () => {
    const catalogs = [
      { factor: "risk.level", valid: "HIGH", invalid: "HGIH" },
      { factor: "resource.db_engine", valid: "MYSQL", invalid: "MYQSL" },
      {
        factor: "statement.sql_type",
        valid: "DROP_TABLE",
        invalid: "DROP_TABEL",
      },
    ];
    for (const { factor, valid, invalid } of catalogs) {
      it.each(["_==_", "_!=_", "@in", "@not_in"])(
        `rejects unknown ${factor} literal for %s`,
        async (operator) => {
          const expression =
            operator === "@in" || operator === "@not_in"
              ? collection(factor, [valid, invalid], operator === "@not_in")
              : call(operator, [ident(factor), string(invalid)]);
          await expect(
            validateApprovalRuleDraft(
              conditionInput(`${factor} invalid ${operator}`, expression),
              context
            )
          ).rejects.toThrow(/unsupported|unknown|value/i);
          expect(mocks.updateSetting).not.toHaveBeenCalled();
        }
      );

      it.each(["_==_", "_!=_", "@in", "@not_in"])(
        `accepts current ${factor} catalog value for %s`,
        async (operator) => {
          const expression =
            operator === "@in" || operator === "@not_in"
              ? collection(factor, [valid], operator === "@not_in")
              : call(operator, [ident(factor), string(valid)]);
          const raw = conditionInput(`${factor} valid ${operator}`, expression);
          expect(
            (await validateApprovalRuleDraft(raw, context)).condition
          ).toBe(raw.condition);
        }
      );
    }

    it("does not treat a supported engine pattern as a literal enum value", async () => {
      const expression = create(ExprSchema, {
        exprKind: {
          case: "callExpr",
          value: {
            function: "startsWith",
            target: ident("resource.db_engine"),
            args: [string("POST")],
          },
        },
      });
      const raw = conditionInput(
        'resource.db_engine.startsWith("POST")',
        expression
      );
      expect((await validateApprovalRuleDraft(raw, context)).condition).toBe(
        raw.condition
      );
    });

    it("keeps free-form resource names outside closed-set validation", async () => {
      const raw = conditionInput(
        'resource.database_name == "app.v2"',
        equal("resource.database_name", "app.v2")
      );
      expect((await validateApprovalRuleDraft(raw, context)).condition).toBe(
        raw.condition
      );
    });
  });

  describe("canonical instance identity", () => {
    const raw = () =>
      conditionInput(
        'resource.project_id == "billing" && resource.instance_id == "primary"',
        conjunction(
          equal("resource.project_id", "billing"),
          equal("resource.instance_id", "primary")
        )
      );

    it("verifies a project-owned instance through its exact positive Project scope", async () => {
      mocks.getInstance.mockImplementation(async (request) => {
        if (request.name !== "projects/billing/instances/primary")
          throw new ConnectError("not found", Code.NotFound);
        return create(InstanceSchema, {
          name: request.name,
          state: State.ACTIVE,
        });
      });
      const result = await validateApprovalRuleDraft(raw(), context);
      expect(result.conditionExpr.args).toHaveLength(2);
      expect(
        mocks.getInstance.mock.calls.map(([request]) => request.name)
      ).toEqual(["projects/billing/instances/primary"]);
    });

    it("retains workspace instances used by databases in the constrained Project", async () => {
      mocks.getInstance.mockImplementation(async (request) => {
        if (request.name.startsWith("projects/"))
          throw new ConnectError("not found", Code.NotFound);
        return create(InstanceSchema, {
          name: request.name,
          state: State.ACTIVE,
        });
      });
      await validateApprovalRuleDraft(raw(), context);
      expect(
        mocks.getInstance.mock.calls.map(([request]) => request.name)
      ).toEqual(["projects/billing/instances/primary", "instances/primary"]);
    });

    it.each([Code.PermissionDenied, Code.Unavailable, Code.Internal])(
      "does not use workspace fallback after project lookup failure %s",
      async (code) => {
        mocks.getInstance.mockRejectedValue(
          new ConnectError("unavailable", code)
        );
        await expect(
          validateApprovalRuleDraft(raw(), context)
        ).rejects.toThrow();
        expect(
          mocks.getInstance.mock.calls.map(([request]) => request.name)
        ).toEqual(["projects/billing/instances/primary"]);
        expect(mocks.updateSetting).not.toHaveBeenCalled();
      }
    );

    it.each(["projects/other/instances/primary", "instances/primary"])(
      "rejects a shortened or foreign response name %s from the project endpoint",
      async (name) => {
        mocks.getInstance.mockResolvedValue(
          create(InstanceSchema, { name, state: State.ACTIVE })
        );
        await expect(validateApprovalRuleDraft(raw(), context)).rejects.toThrow(
          /instance/i
        );
        expect(mocks.getInstance).toHaveBeenCalledOnce();
        expect(mocks.updateSetting).not.toHaveBeenCalled();
      }
    );

    it("rejects an inactive project-owned instance", async () => {
      mocks.getInstance.mockResolvedValue(
        create(InstanceSchema, {
          name: "projects/billing/instances/primary",
          state: State.DELETED,
        })
      );
      await expect(validateApprovalRuleDraft(raw(), context)).rejects.toThrow(
        /instance/i
      );
      expect(mocks.updateSetting).not.toHaveBeenCalled();
    });

    it("verifies the active Project before reading its canonical instance even when the predicate appears later", async () => {
      const ordered = conditionInput(
        'resource.instance_id == "primary" && resource.project_id == "billing"',
        conjunction(
          equal("resource.instance_id", "primary"),
          equal("resource.project_id", "billing")
        )
      );
      mocks.getProject.mockResolvedValue(
        create(ProjectSchema, {
          name: "projects/billing",
          state: State.DELETED,
        })
      );
      await expect(validateApprovalRuleDraft(ordered, context)).rejects.toThrow(
        /project/i
      );
      expect(mocks.getInstance).not.toHaveBeenCalled();
    });

    it.each(["OR", "negative"])(
      "does not infer project ownership from %s predicates",
      async (kind) => {
        const project =
          kind === "OR"
            ? call("_||_", [
                equal("resource.project_id", "billing"),
                equal("resource.project_id", "other"),
              ])
            : call("_!=_", [ident("resource.project_id"), string("billing")]);
        const raw = conditionInput(
          `unbounded project ${kind}`,
          conjunction(project, equal("resource.instance_id", "primary"))
        );
        mocks.getInstance.mockRejectedValue(
          new ConnectError("not found", Code.NotFound)
        );
        await expect(validateApprovalRuleDraft(raw, context)).rejects.toThrow();
        expect(
          mocks.getInstance.mock.calls.map(([request]) => request.name)
        ).toEqual(["instances/primary"]);
        expect(mocks.updateSetting).not.toHaveBeenCalled();
      }
    );

    it("supports an exact positive singleton Project list", async () => {
      const raw = conditionInput(
        'resource.project_id in ["billing"] && resource.instance_id == "primary"',
        conjunction(
          collection("resource.project_id", ["billing"]),
          equal("resource.instance_id", "primary")
        )
      );
      mocks.getInstance.mockImplementation(async (request) => {
        if (request.name !== "projects/billing/instances/primary")
          throw new ConnectError("not found", Code.NotFound);
        return create(InstanceSchema, {
          name: request.name,
          state: State.ACTIVE,
        });
      });
      await validateApprovalRuleDraft(raw, context);
      expect(
        mocks.getInstance.mock.calls.map(([request]) => request.name)
      ).toEqual(["projects/billing/instances/primary"]);
    });
  });

  describe("bounded identity verification", () => {
    it("reads one fresh environment setting for multiple exact environment literals", async () => {
      const environments = ["prod", "test", "staging"];
      mocks.getSetting.mockImplementation(async (request) =>
        request.name === "settings/ENVIRONMENT"
          ? create(SettingSchema, {
              name: request.name,
              value: {
                value: {
                  case: "environment",
                  value: {
                    environments: environments.map((id) => ({
                      id,
                      name: `environments/${id}`,
                    })),
                  },
                },
              },
            })
          : saved()
      );
      const raw = conditionInput(
        'resource.environment_id in ["prod", "test", "staging"]',
        collection("resource.environment_id", environments)
      );
      await validateApprovalRuleDraft(raw, context);
      expect(
        mocks.getSetting.mock.calls.filter(
          ([request]) => request.name === "settings/ENVIRONMENT"
        )
      ).toHaveLength(1);
    });

    it("rejects more than fifty distinct identity lookups before dispatching any of them", async () => {
      const projects = Array.from(
        { length: 49 },
        (_, index) => `project-${index}`
      );
      const raw = conditionInput(
        "many project identities",
        collection("resource.project_id", projects)
      );
      await expect(validateApprovalRuleDraft(raw, context)).rejects.toThrow(
        /narrow|50|fifty|many/i
      );
      expect(mocks.getRole).not.toHaveBeenCalled();
      expect(mocks.getProject).not.toHaveBeenCalled();
      expect(mocks.getInstance).not.toHaveBeenCalled();
      expect(mocks.updateSetting).not.toHaveBeenCalled();
    });

    it("allows exactly fifty distinct identity lookups", async () => {
      const projects = Array.from(
        { length: 48 },
        (_, index) => `project-${index}`
      );
      const raw = conditionInput(
        "fifty identity lookups",
        collection("resource.project_id", projects)
      );
      await validateApprovalRuleDraft(raw, context);
      expect(mocks.getRole).toHaveBeenCalledTimes(2);
      expect(mocks.getProject).toHaveBeenCalledTimes(48);
    });

    it("budgets potential canonical and workspace instance paths before any identity read", async () => {
      const instances = Array.from(
        { length: 24 },
        (_, index) => `instance-${index}`
      );
      const raw = conditionInput(
        "many canonical instance identities",
        conjunction(
          equal("resource.project_id", "billing"),
          collection("resource.instance_id", instances)
        )
      );
      await expect(validateApprovalRuleDraft(raw, context)).rejects.toThrow(
        /narrow|50|fifty|many/i
      );
      expect(mocks.getRole).not.toHaveBeenCalled();
      expect(mocks.getProject).not.toHaveBeenCalled();
      expect(mocks.getInstance).not.toHaveBeenCalled();
    });

    it("allows twenty reviewer roles and one exact Project", async () => {
      const roles = Array.from(
        { length: 20 },
        (_, index) => `roles/reviewer-${index}`
      );
      expect(
        (await validateApprovalRuleDraft({ ...input, roles }, context)).roles
      ).toEqual(roles);
      expect(mocks.getRole).toHaveBeenCalledTimes(20);
      expect(mocks.getProject).toHaveBeenCalledOnce();
    });
  });

  describe("one-shot authenticated validation reads", () => {
    it.each([
      "subscription",
      "settings",
      "role",
      "project",
      "instance",
      "parse",
      "deparse",
      "validate-only",
    ])("does not replay %s after a 401 changes the owner", async (stage) => {
      const dispatch = vi.fn(async () => {
        mocks.state.currentUser!.name = "users/other@example.com";
        return new Response(
          JSON.stringify({
            code: "unauthenticated",
            message: "Session expired",
          }),
          { status: 401, headers: { "content-type": "application/json" } }
        );
      });
      const transport = createConnectTransport({
        baseUrl: "http://localhost",
        useBinaryFormat: false,
        interceptors: [authInterceptor],
        fetch: dispatch,
      });
      const settings = createClient(SettingService, transport);
      const roles = createClient(RoleService, transport);
      const projects = createClient(ProjectService, transport);
      const instances = createClient(InstanceService, transport);
      const cel = createClient(CelService, transport);
      const subscription = createClient(SubscriptionService, transport);
      if (stage === "subscription")
        mocks.getSubscription.mockImplementation((request, options) =>
          subscription.getSubscription(request, options)
        );
      if (stage === "settings")
        mocks.getSetting.mockImplementation((request, options) =>
          settings.getSetting(request, options)
        );
      if (stage === "role")
        mocks.getRole.mockImplementation((request, options) =>
          roles.getRole(request, options)
        );
      if (stage === "project")
        mocks.getProject.mockImplementation((request, options) =>
          projects.getProject(request, options)
        );
      if (stage === "instance")
        mocks.getInstance.mockImplementation((request, options) =>
          instances.getInstance(request, options)
        );
      if (stage === "parse")
        mocks.batchParse.mockImplementation((request, options) =>
          cel.batchParse(request, options)
        );
      if (stage === "deparse")
        mocks.batchDeparse.mockImplementation((request, options) =>
          cel.batchDeparse(request, options)
        );
      if (stage === "validate-only")
        mocks.updateSetting.mockImplementation((request, options) =>
          settings.updateSetting(request, options)
        );
      const raw =
        stage === "instance"
          ? conditionInput(
              'resource.instance_id == "primary"',
              equal("resource.instance_id", "primary")
            )
          : input;
      await expect(validateApprovalRuleDraft(raw, context)).rejects.toThrow();
      expect(dispatch).toHaveBeenCalledOnce();
      expect(mocks.refreshTokens).not.toHaveBeenCalled();
    });

    it("uses fresh subscription feature evidence instead of a stale cached plan", async () => {
      mocks.getSubscription.mockResolvedValue(
        create(SubscriptionSchema, { plan: PlanType.FREE })
      );
      await expect(validateApprovalRuleDraft(input, context)).rejects.toThrow(
        /feature|subscription/i
      );
      expect(mocks.getSetting).not.toHaveBeenCalled();
    });

    it("rejects a freshly observed expired subscription", async () => {
      mocks.getSubscription.mockResolvedValue(
        create(SubscriptionSchema, {
          plan: PlanType.ENTERPRISE,
          expiresTime: timestampFromDate(new Date(Date.now() - 1_000)),
        })
      );
      await expect(validateApprovalRuleDraft(input, context)).rejects.toThrow(
        /feature|subscription/i
      );
      expect(mocks.getSetting).not.toHaveBeenCalled();
    });
  });
});
