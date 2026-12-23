import { create, toJsonString } from "@bufbuild/protobuf";
import { Code, createClient } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";
import { waitFor } from "@testing-library/react";
import { beforeEach, expect, test, vi } from "vitest";
import { authInterceptor } from "@/api/middlewares/authInterceptorMiddleware";
import {
  type ApprovalRuleDraft,
  ApprovalRuleDraftBaselineChangedError,
} from "@/modules/agent/logic/approvalRuleDraft";
import { emptySimpleExpr, wrapAsGroup } from "@/modules/cel";
import { ExprSchema } from "@/types/proto-es/google/api/expr/v1alpha1/syntax_pb";
import {
  BatchParseResponseSchema,
  CelService,
} from "@/types/proto-es/v1/cel_service_pb";
import { ApprovalFlowSchema } from "@/types/proto-es/v1/issue_service_pb";
import {
  SettingSchema,
  SettingService,
  WorkspaceApprovalSetting_Rule_Source as Source,
} from "@/types/proto-es/v1/setting_service_pb";
import { saveApprovalRuleDraft } from "./approvalDraftSave";

const mocks = vi.hoisted(() => ({
  validate: vi.fn(),
  assert: vi.fn(),
  build: vi.fn(),
  baseline: vi.fn(),
  get: vi.fn(),
  update: vi.fn(),
  cache: vi.fn(),
  resolve: vi.fn(),
  sync: vi.fn(),
  allowed: true,
  feature: true,
  refresh: vi.fn(),
  parse: vi.fn(),
  BaselineChangedError: class extends Error {},
}));
vi.mock("@/api/refreshToken", () => ({ refreshTokens: mocks.refresh }));
vi.mock("@/app/router", () => ({
  router: {
    currentRoute: { value: { name: "workspace.setting.approval" } },
    push: vi.fn(),
  },
}));
vi.mock("@/lib/i18n", () => ({ default: { t: (key: string) => key } }));
vi.mock("@/stores", () => ({ pushNotification: vi.fn() }));
vi.mock("@/api", () => ({
  settingServiceClientConnect: {
    getSetting: mocks.get,
    updateSetting: mocks.update,
  },
  celServiceClientConnect: { batchParse: mocks.parse },
}));
vi.mock("@/modules/agent/logic/approvalRuleDraft", () => ({
  validateApprovalRuleDraft: mocks.validate,
  assertApprovalRuleDraftContext: mocks.assert,
  buildApprovalRuleDraftSetting: mocks.build,
  canonicalApprovalRuleDraftBaseline: mocks.baseline,
  ApprovalRuleDraftBaselineChangedError: mocks.BaselineChangedError,
}));
vi.mock("@/stores/app", () => ({
  useAppStore: {
    getState: () => ({
      setSettingByName: mocks.cache,
      hasWorkspacePermission: () => mocks.allowed,
      hasInstanceFeature: () => mocks.feature,
    }),
  },
}));
vi.mock("@/stores/workspaceApprovalSetting", () => ({
  useWorkspaceApprovalSettingStore: { setState: mocks.sync },
}));
vi.mock("@/utils/workspaceApprovalSetting", () => ({
  resolveLocalApprovalConfig: mocks.resolve,
}));

const context = {
  workspaceName: "workspaces/example",
  userName: "users/member@example.com",
  chatId: "chat",
};
const setting = () =>
  create(SettingSchema, {
    name: "settings/WORKSPACE_APPROVAL",
    value: { value: { case: "workspaceApproval", value: { rules: [] } } },
  });
const makeDraft = (): ApprovalRuleDraft => ({
  source: Source.REQUEST_ACCESS,
  title: "Review",
  description: "",
  condition: "true",
  conditionExpr: wrapAsGroup(emptySimpleExpr()),
  roles: ["roles/workspaceAdmin"],
  noApprovalRequired: false,
  baseline: "before",
});
const rule = () => ({
  source: Source.REQUEST_ACCESS,
  title: "Native review",
  description: "Edited",
  condition: "true",
  flow: create(ApprovalFlowSchema, { roles: ["roles/workspaceAdmin"] }),
});
beforeEach(() => {
  vi.resetAllMocks();
  mocks.allowed = true;
  mocks.feature = true;
  mocks.validate.mockImplementation(async () => makeDraft());
  mocks.build.mockReturnValue(setting());
  mocks.baseline.mockReturnValue("before");
  mocks.get.mockImplementation(async () => setting());
  mocks.update.mockImplementation(async () => setting());
  mocks.resolve.mockResolvedValue({ rules: [] });
  mocks.refresh.mockResolvedValue(undefined);
  mocks.parse.mockReset().mockResolvedValue({
    expressions: [
      create(ExprSchema, {
        exprKind: {
          case: "constExpr",
          value: { constantKind: { case: "boolValue", value: true } },
        },
      }),
    ],
  });
});

const authFailure = () =>
  new Response(
    JSON.stringify({ code: "unauthenticated", message: "Session expired" }),
    { status: 401, headers: { "content-type": "application/json" } }
  );
const savedResponse = () =>
  new Response(toJsonString(SettingSchema, setting()), {
    status: 200,
    headers: { "content-type": "application/json" },
  });
const clientWithAuth = (fetch: typeof globalThis.fetch) =>
  createClient(
    SettingService,
    createConnectTransport({
      baseUrl: "http://localhost",
      useBinaryFormat: false,
      interceptors: [authInterceptor],
      fetch,
    })
  );

test("the actual auth interceptor never refreshes or replays an agent-origin persistent update", async () => {
  const dispatch = vi
    .fn()
    .mockResolvedValueOnce(authFailure())
    .mockImplementation(async () => savedResponse());
  const client = clientWithAuth(dispatch);
  mocks.update.mockImplementation((request, options) =>
    client.updateSetting(request, options)
  );
  const draft = makeDraft();
  await expect(
    saveApprovalRuleDraft(rule(), draft, context, () => true)
  ).rejects.toMatchObject({ reason: "uncertain" });
  expect(dispatch).toHaveBeenCalledOnce();
  expect(mocks.refresh).not.toHaveBeenCalled();
  await expect(
    saveApprovalRuleDraft(rule(), draft, context, () => true)
  ).rejects.toMatchObject({ reason: "uncertain" });
  expect(dispatch).toHaveBeenCalledOnce();
});

test.each(["owner", "local-edit"])(
  "%s changes during a failed privileged read cannot trigger auth refresh or replay",
  async (change) => {
    let finishRead!: (response: Response) => void;
    const dispatch = vi
      .fn()
      .mockImplementationOnce(
        () =>
          new Promise<Response>((resolve) => {
            finishRead = resolve;
          })
      )
      .mockImplementation(async () => savedResponse());
    const client = clientWithAuth(dispatch);
    mocks.get.mockImplementation((request, options) =>
      client.getSetting(request, options)
    );
    let current = true;
    const save = saveApprovalRuleDraft(
      rule(),
      makeDraft(),
      context,
      () => current
    );
    const rejected = expect(save).rejects.toMatchObject({
      code: Code.Unauthenticated,
    });
    await waitFor(() => expect(dispatch).toHaveBeenCalledOnce());
    if (change === "owner")
      mocks.assert.mockImplementation(() => {
        throw new Error("Owner changed");
      });
    else current = false;
    finishRead(authFailure());
    await rejected;
    expect(dispatch).toHaveBeenCalledOnce();
    expect(mocks.refresh).not.toHaveBeenCalled();
    expect(mocks.update).not.toHaveBeenCalled();
    expect(mocks.cache).not.toHaveBeenCalled();
  }
);

test("the actual auth interceptor never refreshes or replays a native save's fresh setting reads", async () => {
  const dispatch = vi
    .fn()
    .mockResolvedValueOnce(authFailure())
    .mockImplementation(async () => savedResponse());
  const client = clientWithAuth(dispatch);
  mocks.get.mockImplementation((request, options) =>
    client.getSetting(request, options)
  );
  await expect(
    saveApprovalRuleDraft(rule(), makeDraft(), context, () => true)
  ).rejects.toMatchObject({ code: Code.Unauthenticated });
  expect(dispatch).toHaveBeenCalledOnce();
  expect(mocks.refresh).not.toHaveBeenCalled();
  expect(mocks.update).not.toHaveBeenCalled();
});

test.each(["allowed", "feature"] as const)(
  "%s loss during the final fresh read prevents dispatch",
  async (key) => {
    mocks.get.mockImplementation(async () => {
      mocks[key] = false;
      return setting();
    });
    await expect(
      saveApprovalRuleDraft(rule(), makeDraft(), context, () => true)
    ).rejects.toMatchObject({ reason: "stale" });
    expect(mocks.update).not.toHaveBeenCalled();
  }
);

test("a chat switch during the fresh configuration read prevents dispatch", async () => {
  let currentChat = context.chatId;
  mocks.assert.mockImplementation(() => {
    if (currentChat !== context.chatId) throw new Error("chat changed");
  });
  mocks.get.mockImplementation(async () => {
    currentChat = "other-chat";
    return setting();
  });
  await expect(
    saveApprovalRuleDraft(rule(), makeDraft(), context, () => true)
  ).rejects.toThrow("chat changed");
  expect(mocks.update).not.toHaveBeenCalled();
});

test("the fresh appended protobuf is dispatched intact with existing rule order", async () => {
  const before = setting();
  const appended = create(SettingSchema, {
    name: "settings/WORKSPACE_APPROVAL",
    value: {
      value: {
        case: "workspaceApproval",
        value: {
          rules: [
            {
              source: Source.CHANGE_DATABASE,
              condition: {
                expression: "true",
                title: "Preserve expression metadata",
                description: "Existing condition",
              },
              template: {
                title: "First",
                description: "Existing description",
                flow: { roles: ["roles/projectOwner", "roles/workspaceAdmin"] },
              },
            },
            {
              source: Source.REQUEST_ACCESS,
              condition: { expression: "true" },
              template: {
                title: "Second",
                flow: { roles: ["roles/projectOwner"] },
              },
            },
            {
              source: Source.REQUEST_ACCESS,
              condition: { expression: "true" },
              template: {
                title: "Appended",
                flow: { roles: ["roles/workspaceAdmin"] },
              },
            },
          ],
        },
      },
    },
  });
  mocks.build.mockReturnValue(appended);
  mocks.get.mockResolvedValueOnce(before).mockResolvedValueOnce(appended);
  mocks.baseline.mockImplementation((value) =>
    value === before ? "before" : "after"
  );
  await saveApprovalRuleDraft(rule(), makeDraft(), context, () => true);
  expect(mocks.update.mock.calls[0][0].setting).toEqual(appended);
  expect(mocks.cache).toHaveBeenCalledWith(appended);
});

test("verification must observe the intended saved setting before success", async () => {
  const intended = setting();
  mocks.build.mockReturnValue(intended);
  mocks.baseline.mockImplementation((value) =>
    value === intended ? "intended" : "before"
  );
  await expect(
    saveApprovalRuleDraft(rule(), makeDraft(), context, () => true)
  ).rejects.toMatchObject({ reason: "uncertain" });
  expect(mocks.cache).not.toHaveBeenCalled();
});

test("explicit native save validates current fields and rereads before synchronizing", async () => {
  const draft = makeDraft();
  await saveApprovalRuleDraft(rule(), draft, context, () => true);
  expect(mocks.validate).toHaveBeenCalledWith(
    {
      source: "REQUEST_ACCESS",
      title: "Native review",
      description: "Edited",
      condition: "true",
      roles: ["roles/workspaceAdmin"],
      noApprovalRequired: false,
    },
    context,
    undefined
  );
  expect(mocks.update).toHaveBeenCalledOnce();
  expect(mocks.update.mock.calls[0][0].validateOnly).toBe(false);
  expect(mocks.get).toHaveBeenCalledTimes(2);
  expect(mocks.cache).toHaveBeenCalledOnce();
  expect(mocks.sync).toHaveBeenCalledWith({ config: { rules: [] } });
});

test("saved-rule refinement validates and saves the captured replacement target", async () => {
  const draft = { ...makeDraft(), ruleIndex: 1 };
  mocks.validate.mockResolvedValue(draft);
  await saveApprovalRuleDraft(rule(), draft, context, () => true);
  expect(mocks.validate).toHaveBeenCalledWith(
    expect.objectContaining({ title: "Native review", description: "Edited" }),
    context,
    {
      index: 1,
      baselineHash:
        "6db7d803e74f1ffa7d8f5adc0bf95b3e15bf4c8373fffadf546227cc6c6742cb",
    }
  );
  expect(mocks.build).toHaveBeenCalledWith(draft);
  expect(mocks.update).toHaveBeenCalledOnce();
});

test("a saved-rule baseline validation mismatch refreshes the saved policy without writing or rebasing the draft", async () => {
  const draft = { ...makeDraft(), ruleIndex: 1 };
  const localRule = rule();
  const before = structuredClone({ draft, localRule });
  const latest = setting();
  mocks.validate.mockRejectedValue(new ApprovalRuleDraftBaselineChangedError());
  mocks.get.mockResolvedValue(latest);
  await expect(
    saveApprovalRuleDraft(localRule, draft, context, () => true)
  ).rejects.toMatchObject({ reason: "changed" });
  expect(mocks.get).toHaveBeenCalledOnce();
  expect(mocks.cache).toHaveBeenCalledExactlyOnceWith(latest);
  expect(mocks.sync).toHaveBeenCalledExactlyOnceWith({ config: { rules: [] } });
  expect(mocks.update).not.toHaveBeenCalled();
  expect(mocks.build).not.toHaveBeenCalled();
  expect({ draft, localRule }).toEqual(before);
});

test("permission loss during a saved-rule baseline mismatch prevents the recovery read", async () => {
  mocks.validate.mockImplementation(async () => {
    mocks.allowed = false;
    throw new ApprovalRuleDraftBaselineChangedError();
  });
  await expect(
    saveApprovalRuleDraft(
      rule(),
      { ...makeDraft(), ruleIndex: 1 },
      context,
      () => true
    )
  ).rejects.toMatchObject({ reason: "stale" });
  expect(mocks.get).not.toHaveBeenCalled();
  expect(mocks.cache).not.toHaveBeenCalled();
  expect(mocks.sync).not.toHaveBeenCalled();
  expect(mocks.update).not.toHaveBeenCalled();
});

test("local edits during the baseline recovery read prevent stale cache synchronization", async () => {
  let current = true;
  mocks.validate.mockRejectedValue(new ApprovalRuleDraftBaselineChangedError());
  mocks.get.mockImplementation(async () => {
    current = false;
    return setting();
  });
  await expect(
    saveApprovalRuleDraft(
      rule(),
      { ...makeDraft(), ruleIndex: 1 },
      context,
      () => current
    )
  ).rejects.toMatchObject({ reason: "stale" });
  expect(mocks.cache).not.toHaveBeenCalled();
  expect(mocks.sync).not.toHaveBeenCalled();
  expect(mocks.update).not.toHaveBeenCalled();
});

test("changed saved configuration refreshes native rules without dispatch", async () => {
  mocks.validate.mockResolvedValue({ ...makeDraft(), baseline: "changed" });
  await expect(
    saveApprovalRuleDraft(rule(), makeDraft(), context, () => true)
  ).rejects.toMatchObject({ reason: "changed" });
  expect(mocks.update).not.toHaveBeenCalled();
  expect(mocks.cache).toHaveBeenCalledOnce();
  expect(mocks.sync).toHaveBeenCalledOnce();
});

test("a configuration change during backend validation refuses append", async () => {
  mocks.baseline.mockReturnValue("changed");
  await expect(
    saveApprovalRuleDraft(rule(), makeDraft(), context, () => true)
  ).rejects.toMatchObject({ reason: "changed" });
  expect(mocks.update).not.toHaveBeenCalled();
});

test.each(["read", "rights", "local-edit"])(
  "%s loss before dispatch leaves settings untouched",
  async (kind) => {
    let current = true;
    if (kind === "read") mocks.get.mockRejectedValue(new Error("unavailable"));
    if (kind === "rights")
      mocks.assert.mockImplementation(() => {
        throw new Error("denied");
      });
    if (kind === "local-edit")
      mocks.validate.mockImplementation(async () => {
        current = false;
        return makeDraft();
      });
    await expect(
      saveApprovalRuleDraft(rule(), makeDraft(), context, () => current)
    ).rejects.toBeDefined();
    expect(mocks.update).not.toHaveBeenCalled();
  }
);

test("double clicks cannot dispatch two appends", async () => {
  let finish!: (draft: ApprovalRuleDraft) => void;
  mocks.validate.mockReturnValue(
    new Promise((resolve) => {
      finish = resolve;
    })
  );
  const draft = makeDraft();
  const pending = saveApprovalRuleDraft(rule(), draft, context, () => true);
  await expect(
    saveApprovalRuleDraft(rule(), draft, context, () => true)
  ).rejects.toMatchObject({ reason: "busy" });
  finish(makeDraft());
  await pending;
  expect(mocks.update).toHaveBeenCalledOnce();
});

test.each(["update", "verification"])(
  "uncertain %s outcome prevents repeated Create from the same reviewed draft",
  async (kind) => {
    const draft = makeDraft();
    if (kind === "update")
      mocks.update.mockRejectedValue(new Error("connection lost"));
    else
      mocks.get
        .mockResolvedValueOnce(setting())
        .mockRejectedValueOnce(new Error("verification unavailable"));
    await expect(
      saveApprovalRuleDraft(rule(), draft, context, () => true)
    ).rejects.toMatchObject({ reason: "uncertain" });
    await expect(
      saveApprovalRuleDraft(rule(), draft, context, () => true)
    ).rejects.toMatchObject({ reason: "uncertain" });
    expect(mocks.update).toHaveBeenCalledOnce();
    expect(mocks.cache).not.toHaveBeenCalled();
  }
);

test("real synchronization parsing cannot refresh or replay after a 401 owner change", async () => {
  const { resolveLocalApprovalConfig } = await vi.importActual<
    typeof import("@/utils/workspaceApprovalSetting")
  >("@/utils/workspaceApprovalSetting");
  mocks.resolve.mockImplementation(resolveLocalApprovalConfig);
  const saved = setting();
  if (saved.value?.value.case !== "workspaceApproval")
    throw new Error("missing setting");
  saved.value.value.value.rules.push({
    $typeName: "bytebase.v1.WorkspaceApprovalSetting.Rule",
    source: Source.REQUEST_ACCESS,
    condition: {
      $typeName: "google.type.Expr",
      expression: "true",
      title: "",
      description: "",
      location: "",
    },
  });
  mocks.get.mockResolvedValue(saved);
  mocks.build.mockReturnValue(saved);
  const dispatch = vi.fn(async () => {
    mocks.assert.mockImplementation(() => {
      throw new Error("Owner changed");
    });
    return authFailure();
  });
  const client = createClient(
    CelService,
    createConnectTransport({
      baseUrl: "http://localhost",
      useBinaryFormat: false,
      interceptors: [authInterceptor],
      fetch: dispatch,
    })
  );
  mocks.parse.mockImplementation((request, options) =>
    client.batchParse(request, options)
  );
  await expect(
    saveApprovalRuleDraft(rule(), makeDraft(), context, () => true)
  ).rejects.toMatchObject({ reason: "uncertain" });
  expect(dispatch).toHaveBeenCalledOnce();
  expect(mocks.refresh).not.toHaveBeenCalled();
  expect(mocks.cache).not.toHaveBeenCalled();
  expect(mocks.sync).not.toHaveBeenCalled();
});

test.each(["owner", "local-edit"])(
  "real synchronization parsing detects %s changes before caches or success",
  async (change) => {
    const { resolveLocalApprovalConfig } = await vi.importActual<
      typeof import("@/utils/workspaceApprovalSetting")
    >("@/utils/workspaceApprovalSetting");
    mocks.resolve.mockImplementation(resolveLocalApprovalConfig);
    const saved = create(SettingSchema, {
      name: "settings/WORKSPACE_APPROVAL",
      value: {
        value: {
          case: "workspaceApproval",
          value: {
            rules: [
              {
                source: Source.REQUEST_ACCESS,
                condition: { expression: "true" },
              },
            ],
          },
        },
      },
    });
    mocks.get.mockResolvedValue(saved);
    mocks.build.mockReturnValue(saved);
    let current = true;
    const dispatch = vi.fn(async () => {
      if (change === "owner")
        mocks.assert.mockImplementation(() => {
          throw new Error("Owner changed");
        });
      else current = false;
      return new Response(
        toJsonString(
          BatchParseResponseSchema,
          create(BatchParseResponseSchema, {
            expressions: [
              create(ExprSchema, {
                exprKind: {
                  case: "constExpr",
                  value: { constantKind: { case: "boolValue", value: true } },
                },
              }),
            ],
          })
        ),
        { status: 200, headers: { "content-type": "application/json" } }
      );
    });
    const client = createClient(
      CelService,
      createConnectTransport({
        baseUrl: "http://localhost",
        useBinaryFormat: false,
        interceptors: [authInterceptor],
        fetch: dispatch,
      })
    );
    mocks.parse.mockImplementation((request, options) =>
      client.batchParse(request, options)
    );
    await expect(
      saveApprovalRuleDraft(rule(), makeDraft(), context, () => current)
    ).rejects.toMatchObject({ reason: "uncertain" });
    expect(dispatch).toHaveBeenCalledOnce();
    expect(mocks.cache).not.toHaveBeenCalled();
    expect(mocks.sync).not.toHaveBeenCalled();
  }
);
