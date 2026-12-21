// @vitest-environment node
import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import type { AppRouterInstance } from "@/app/router";
import i18n from "@/lib/i18n";
import { useAppStore } from "@/stores/app";
import {
  ConstantSchema,
  type Expr,
  Expr_CallSchema,
  Expr_IdentSchema,
  ExprSchema,
} from "@/types/proto-es/google/api/expr/v1alpha1/syntax_pb";
import {
  ApprovalStatus,
  IssueStatus,
  State,
} from "@/types/proto-es/v1/common_pb";
import { DatabaseSchema$ } from "@/types/proto-es/v1/database_service_pb";
import { IamPolicySchema } from "@/types/proto-es/v1/iam_policy_pb";
import {
  ApprovalFlowSchema,
  ApprovalTemplateSchema,
  Issue_Type,
  IssueSchema,
} from "@/types/proto-es/v1/issue_service_pb";
import { PolicySchema } from "@/types/proto-es/v1/org_policy_service_pb";
import {
  AlgorithmSchema,
  WorkspaceApprovalSetting_Rule_Source as ApprovalSource,
} from "@/types/proto-es/v1/setting_service_pb";
import {
  PlanFeature,
  PlanType,
  SubscriptionSchema,
} from "@/types/proto-es/v1/subscription_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import { WorkspaceSchema } from "@/types/proto-es/v1/workspace_service_pb";
import type { MaskingRuleEditorSnapshot } from "../maskingRuleDraftTarget";
import { MaskingRuleTargetClarificationError } from "../maskingRuleTarget";
import { getHistoricalMaskingDatabase } from "../outboundHistory";
import { getMaskingSkillGuidance } from "../skills";
import type { AgentMessage, Message } from "../types";

describe("SQL execution evidence analysis", () => {
  test("keeps metadata reads and completion markers but excludes page and draft mutations", () => {
    const definitions = getToolDefinitions({
      sqlExecutionReview: {
        database: "instances/sample/databases/main",
        project: "projects/sample",
      },
      enableSqlEditorBlocks: true,
    });
    const names = definitions.map((tool) => tool.name);
    expect(names).toContain("search_api");
    expect(names).toContain("call_api");
    expect(names).toContain("done");
    expect(names).not.toContain("dom_action");
    expect(names).not.toContain("navigate");
    expect(names).not.toContain("prepare_access_grant_draft");
    expect(
      JSON.stringify(definitions.find((tool) => tool.name === "done"))
    ).toContain("sql-editor-block");
  });

  test.each([
    [
      "SQLService/Query",
      { name: "instances/sample/databases/main", statement: "SELECT 1" },
    ],
    [
      "SQLService/Export",
      { name: "instances/sample/databases/main", statement: "SELECT 1" },
    ],
    ["SettingService/GetSetting", { name: "settings/WORKSPACE_PROFILE" }],
    [
      "SavedQueryService/CreateSavedQuery",
      {
        parent: "projects/sample",
        savedQuery: { title: "Changed", content: "SELECT 1" },
      },
    ],
  ])("rejects %s before permission or dispatch", async (operationId, body) => {
    mockDispatch.mockClear();
    const execute = createToolExecutor({} as AppRouterInstance, {
      sqlExecutionReview: {
        database: "instances/sample/databases/main",
        project: "projects/sample",
      },
      context: "projects/sample",
    });
    const result = await execute(
      "call_api",
      { operationId, body },
      "analysis-call"
    );
    expect(result).toMatchObject({
      kind: "tool_result",
      result: expect.stringContaining("Execution analysis is review-only"),
    });
    expect(mockDispatch).not.toHaveBeenCalled();
  });

  test("allows a schema read without permitting query execution", async () => {
    mockDispatch.mockClear();
    const execute = createToolExecutor({} as AppRouterInstance, {
      sqlExecutionReview: {
        database: "instances/sample/databases/main",
        project: "projects/sample",
      },
      context: "projects/sample",
    });
    expect(
      await execute(
        "call_api",
        {
          operationId: "DatabaseService/GetDatabaseSchema",
          body: { name: "instances/sample/databases/main/schema" },
        },
        "schema"
      )
    ).toMatchObject({ kind: "tool_result", result: "call_api" });
    expect(mockDispatch).toHaveBeenCalledOnce();
  });

  test("rejects schema reads for a different database", async () => {
    mockDispatch.mockClear();
    const execute = createToolExecutor({} as AppRouterInstance, {
      sqlExecutionReview: {
        database: "instances/sample/databases/main",
        project: "projects/sample",
      },
    });
    expect(
      await execute(
        "call_api",
        {
          operationId: "DatabaseService/GetDatabaseSchema",
          body: { name: "instances/sample/databases/other/schema" },
        },
        "other-schema"
      )
    ).toMatchObject({
      result: expect.stringContaining("Execution analysis is review-only"),
    });
    expect(mockDispatch).not.toHaveBeenCalled();
  });
});

describe("approval reviewer lookup policy", () => {
  test.each([undefined, "projects/referenced"])(
    "keeps captured-flow lookups read-only with Project %s",
    (referencedProject) => {
      const names = getToolDefinitions({
        approvalReviewerLookup: true,
        approvalReviewerFlow: {
          source: ApprovalSource.REQUEST_ACCESS,
          title: "Captured reviewers",
          roles: ["roles/projectOwner"],
        },
        referencedProject,
        runMode: "read-only",
      }).map((tool) => tool.name);
      expect(names).toEqual([
        "get_approval_overview",
        "get_approval_reviewers",
        "get_project_overview",
        "get_skill",
        "ask_user",
        "done",
      ]);
    }
  );
  test.each([undefined, "projects/sample"])(
    "exposes only reviewer reads with Project reference %s",
    (referencedProject) => {
      const names = getToolDefinitions({
        approvalReviewerLookup: true,
        referencedProject,
        runMode: "default",
      }).map((tool) => tool.name);
      expect(names).toEqual([
        "get_approval_overview",
        "get_approval_reviewers",
        "get_project_overview",
        "get_skill",
        "ask_user",
        "done",
      ]);
    }
  );

  test.each([
    "call_api",
    "search_api",
    "navigate",
    "dom_action",
    "get_page_state",
    "prepare_approval_rule_draft",
    "prepare_masking_rule_draft",
  ])("rejects %s even when a Project is referenced", async (name) => {
    const execute = createToolExecutor({} as AppRouterInstance, {
      approvalReviewerLookup: true,
      referencedProject: "projects/sample",
      runMode: "default",
    });
    expect(await execute(name, {}, "blocked")).toMatchObject({
      kind: "tool_result",
      result: expect.stringContaining("read-only approval reviewer lookup"),
    });
  });

  test("does not restrict ordinary referenced-resource API discovery", () => {
    const names = getToolDefinitions({
      referencedProject: "projects/sample",
      runMode: "read-only",
    }).map((tool) => tool.name);
    expect(names).toContain("search_api");
    expect(names).toContain("call_api");
  });

  test("saved-rule lookups cannot inspect an open form", async () => {
    const execute = createToolExecutor({} as AppRouterInstance, {
      approvalReviewerLookup: true,
      runMode: "read-only",
    });
    expect(
      await execute("get_approval_rule_draft", {}, "saved-only")
    ).toMatchObject({
      result: expect.stringContaining("read-only approval reviewer lookup"),
    });
    expect(approvalDraftApi.snapshot).not.toHaveBeenCalled();
  });

  test.each([false, true])(
    "keeps completion explanatory without navigation or draft actions for captured flow %s",
    async (bound) => {
      const execute = createToolExecutor({} as AppRouterInstance, {
        approvalReviewerLookup: true,
        ...(bound
          ? {
              approvalReviewerFlow: {
                source: ApprovalSource.REQUEST_ACCESS,
                title: "Captured reviewers",
                roles: ["roles/projectOwner"],
              },
            }
          : {}),
      });
      expect(
        await execute(
          "done",
          {
            text: "These are visible role holders, not guaranteed approvers.",
            success: true,
            handoff: {
              kind: "review-project-issues",
              project: "projects/sample",
            },
            actions: [
              {
                kind: "open",
                target: {
                  kind: "review-project-issues",
                  project: "projects/sample",
                },
              },
              { kind: "draft-approval-rule", draftId: "invented" },
              { kind: "continue", prompt: "Why these people?" },
            ],
          },
          "complete"
        )
      ).toEqual({
        kind: "done",
        text: "These are visible role holders, not guaranteed approvers.",
        success: true,
        actions: [{ kind: "continue", prompt: "Why these people?" }],
      });
    }
  );
});

describe.each(["ask_masking_rule_scope", "ask_masking_exemption_scope"])(
  "%s historical query candidates",
  (toolName) => {
    const database = "instances/prod/databases/orders";
    const project = "projects/sample";
    const queryHistory = (): AgentMessage[] => [
      {
        id: "query-question",
        chatId: "chat",
        createdTs: 1,
        role: "user",
        content: "Query orders.",
      },
      {
        id: "query-call",
        chatId: "chat",
        createdTs: 2,
        role: "assistant",
        toolCalls: [
          {
            id: "query",
            name: "call_api",
            arguments: JSON.stringify({
              operationId: "SQLService/Query",
              body: { name: database, statement: "SELECT 1" },
            }),
          },
        ],
      },
      {
        id: "query-result",
        chatId: "chat",
        createdTs: 3,
        role: "tool",
        toolCallId: "query",
        content: JSON.stringify({ status: 200, response: {} }),
      },
      {
        id: "masking-question",
        chatId: "chat",
        createdTs: 4,
        role: "user",
        content: "How to mask email?",
      },
    ];

    beforeEach(async () => {
      const actual =
        await vi.importActual<typeof import("./resourceChoices")>(
          "./resourceChoices"
        );
      resourceChoiceApi.validate.mockImplementation(
        actual.validateResourceChoices
      );
      databaseApi.getDatabase.mockResolvedValue(
        create(DatabaseSchema$, {
          name: database,
          project,
          state: State.ACTIVE,
          instanceResource: { title: "Production" },
        })
      );
    });

    test.each([undefined, "", " "])(
      "freshly verifies a queried database with no historical owner and optional filter %j",
      async (blank) => {
        const historicalDatabase = getHistoricalMaskingDatabase(
          queryHistory(),
          project
        );
        expect(historicalDatabase).toEqual({ database });
        const execute = createToolExecutor({} as AppRouterInstance, {
          context: project,
          workspaceName: "workspaces/example",
          historicalDatabase,
        });
        const result = await execute(
          toolName,
          blank === undefined
            ? {}
            : {
                database: blank,
                ...(toolName === "ask_masking_rule_scope"
                  ? { project: blank }
                  : {}),
              },
          "scope"
        );

        expect(result).toMatchObject({
          kind: "ask_user",
          ask: {
            options: expect.arrayContaining([
              { label: "Only orders (Production)", value: database },
            ]),
          },
        });
        if (result.kind !== "ask_user")
          throw new Error("Expected scope choices");
        expect(result.ask.defaultValue).toBeUndefined();
        expect(databaseApi.getDatabase).toHaveBeenCalledExactlyOnceWith(
          expect.objectContaining({ name: database }),
          expect.anything()
        );
      }
    );

    test.each(["denied", "moved", "deleted", "renamed"])(
      "withholds an unknown-owner database after it becomes %s",
      async (change) => {
        if (change === "denied")
          databaseApi.getDatabase.mockRejectedValue(new Error("Forbidden"));
        else
          databaseApi.getDatabase.mockResolvedValue(
            create(DatabaseSchema$, {
              name:
                change === "renamed"
                  ? "instances/prod/databases/renamed"
                  : database,
              project: change === "moved" ? "projects/other" : project,
              state: change === "deleted" ? State.DELETED : State.ACTIVE,
            })
          );
        const execute = createToolExecutor({} as AppRouterInstance, {
          context: project,
          workspaceName: "workspaces/example",
          historicalDatabase: getHistoricalMaskingDatabase(
            queryHistory(),
            project
          ),
        });
        const result = await execute(toolName, {}, "scope");

        expect(result.kind).toBe("ask_user");
        if (result.kind !== "ask_user")
          throw new Error("Expected scope choices");
        expect(result.ask.options?.map((option) => option.value)).not.toContain(
          database
        );
        expect(result.ask.options?.map((option) => option.value)).toContain(
          project
        );
        expect(databaseApi.getDatabase).toHaveBeenCalledOnce();
      }
    );

    test("does not inspect a historically known foreign project", async () => {
      const execute = createToolExecutor({} as AppRouterInstance, {
        context: project,
        workspaceName: "workspaces/example",
        historicalDatabase: { database, project: "projects/other" },
      });
      const result = await execute(toolName, {}, "scope");
      expect(result.kind).toBe("ask_user");
      expect(databaseApi.getDatabase).not.toHaveBeenCalled();
    });

    test("prefers the current database reference over model and historical candidates", async () => {
      const execute = createToolExecutor({} as AppRouterInstance, {
        context: project,
        workspaceName: "workspaces/example",
        referencedDatabase: database,
        historicalDatabase: { database: "instances/prod/databases/previous" },
      });
      const result = await execute(
        toolName,
        { database: "instances/prod/databases/model" },
        "scope"
      );
      expect(result).toMatchObject({
        kind: "ask_user",
        ask: {
          options: expect.arrayContaining([
            expect.objectContaining({ value: database }),
          ]),
        },
      });
      expect(resourceChoiceApi.validate).toHaveBeenCalledWith(
        "database",
        [database],
        project,
        "workspaces/example"
      );
    });

    test("prefers an explicit database candidate over historical scope", async () => {
      const previous = "instances/prod/databases/previous";
      const execute = createToolExecutor({} as AppRouterInstance, {
        context: project,
        workspaceName: "workspaces/example",
        historicalDatabase: { database: previous },
      });
      const result = await execute(toolName, { database }, "scope");

      expect(result.kind).toBe("ask_user");
      if (result.kind !== "ask_user") throw new Error("Expected scope choices");
      const values = result.ask.options?.map((option) => option.value);
      expect(values).toContain(database);
      expect(values).not.toContain(previous);
      expect(result.ask.defaultValue).toBeUndefined();
    });

    test("does not replace an explicit nonblank invalid candidate with historical scope", async () => {
      const execute = createToolExecutor({} as AppRouterInstance, {
        context: project,
        workspaceName: "workspaces/example",
        historicalDatabase: { database },
      });
      const result = await execute(
        toolName,
        { database: "not-a-database" },
        "scope"
      );
      expect(result.kind).toBe("ask_user");
      expect(resourceChoiceApi.validate).toHaveBeenCalledWith(
        "database",
        ["not-a-database"],
        project,
        "workspaces/example"
      );
      expect(databaseApi.getDatabase).not.toHaveBeenCalled();
    });
  }
);

describe("progressive masking tool definitions", () => {
  test("keeps masking schemas out of an unrelated Plan request", () => {
    const names = getToolDefinitions({
      referencedProject: "projects/example",
    }).map((tool) => tool.name);
    expect(names).toContain("get_plan_overview");
    expect(names).toContain("get_skill");
    expect(names).not.toContain("get_masking_overview");
    expect(names).not.toContain("prepare_masking_rule_draft");
  });

  test("advertises only loaded bundles and their overview dependency", () => {
    const tools = getToolDefinitions({ maskingSections: ["rule"] });
    const names = tools.map((tool) => tool.name);
    expect(names).toContain("get_masking_overview");
    expect(names).toContain("ask_masking_rule_scope");
    expect(names).toContain("ask_masking_semantic_type");
    expect(names).not.toContain("prepare_masking_exemption_draft");
    expect(names).not.toContain("prepare_semantic_type_draft");
    expect(new Set(names).size).toBe(names.length);
  });

  test("activates only successful skill loads and acknowledges masking content", async () => {
    const onSkillLoaded = vi.fn();
    const executor = createToolExecutor({} as AppRouterInstance, {
      onSkillLoaded,
    });
    const result = await executor(
      "get_skill",
      { name: "data-masking", section: "rule" },
      "load"
    );
    expect(result).toEqual({
      kind: "tool_result",
      result: JSON.stringify({
        kind: "loaded",
        name: "data-masking",
        section: "rule",
      }),
    });
    expect(onSkillLoaded).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({
        kind: "loaded",
        name: "data-masking",
        section: "rule",
      })
    );
    onSkillLoaded.mockClear();
    await executor(
      "get_skill",
      { name: "data-masking", section: "invalid" },
      "bad"
    );
    await executor("get_skill", {}, "list");
    expect(onSkillLoaded).not.toHaveBeenCalled();
  });
});

const projectApi = vi.hoisted(() => ({ getProject: vi.fn() }));
const reviewerApi = vi.hoisted(() => ({
  projectPolicy: vi.fn(),
  workspacePolicy: vi.fn(),
  group: vi.fn(),
  user: vi.fn(),
  serviceAccount: vi.fn(),
  workloadIdentity: vi.fn(),
}));
const issueApi = vi.hoisted(() => ({ getIssue: vi.fn() }));
const planApi = vi.hoisted(() => ({ getPlan: vi.fn() }));
const databaseApi = vi.hoisted(() => ({ getDatabase: vi.fn() }));
const jitApi = vi.hoisted(() => ({
  overview: vi.fn(async () => "jit_overview"),
  prepare: vi.fn(async () => "jit_draft"),
  create: vi.fn(),
}));
vi.mock("../justInTime", () => ({ createJustInTimeTools: jitApi.create }));
const policyApi = vi.hoisted(() => ({ getPolicy: vi.fn() }));
const semanticApi = vi.hoisted(() => ({
  setting: vi.fn(),
  prepare: vi.fn(),
  summary: vi.fn(),
  setup: vi.fn(),
}));
vi.mock("../semanticTypeDraft", () => ({
  prepareSemanticTypeDraft: semanticApi.prepare,
  getSafeSemanticTypeDraftSummary: semanticApi.summary,
}));
vi.mock("./maskingSetup", () => ({ getMaskingSetup: semanticApi.setup }));
const celApi = vi.hoisted(() => ({ batchParse: vi.fn() }));
const resourceChoiceApi = vi.hoisted(() => ({ validate: vi.fn() }));
const instanceOverviewApi = vi.hoisted(() => ({
  create: vi.fn(() => vi.fn(async () => "instance_overview")),
  resolveName: vi.fn((path: string) =>
    path === "/instances/primary" ? "instances/primary" : undefined
  ),
}));
const maskingOverviewApi = vi.hoisted(() => ({
  create: vi.fn(() => vi.fn(async () => "masking_overview")),
}));
const maskingDraftApi = vi.hoisted(() => ({
  prepare: vi.fn(async () => ({ draftId: "draft-1", draft: {} })),
  prepareMany: vi.fn(async () => ({ draftId: "batch-1", drafts: [{}, {}] })),
  prepareExemption: vi.fn(async () => ({ draftId: "exemption-1", draft: {} })),
  exemptionSnapshot: vi.fn(async (): Promise<unknown> => undefined),
  snapshot: vi.fn<() => Promise<MaskingRuleEditorSnapshot | undefined>>(
    async () => undefined
  ),
}));

const approvalDraftApi = vi.hoisted(() => ({
  prepare: vi.fn(),
  snapshot: vi.fn<() => Promise<unknown>>(async () => undefined),
}));
vi.mock("../approvalRuleDraft", () => ({
  prepareApprovalRuleDraft: approvalDraftApi.prepare,
}));
vi.mock("../approvalRuleDraftTarget", () => ({
  getApprovalRuleEditorSnapshot: approvalDraftApi.snapshot,
}));

vi.mock("../maskingRuleDraft", () => ({
  prepareMaskingRuleDraft: maskingDraftApi.prepare,
  prepareMaskingRuleDrafts: maskingDraftApi.prepareMany,
}));
vi.mock("../maskingExemptionDraft", () => ({
  prepareMaskingExemptionDraft: maskingDraftApi.prepareExemption,
}));
vi.mock("../maskingExemptionDraftTarget", () => ({
  getMaskingExemptionEditorSnapshot: maskingDraftApi.exemptionSnapshot,
}));
vi.mock("../maskingRuleDraftTarget", () => ({
  getMaskingRuleEditorSnapshot: maskingDraftApi.snapshot,
}));

vi.mock("@/api", () => ({
  projectServiceClientConnect: {
    getProject: projectApi.getProject,
    getIamPolicy: reviewerApi.projectPolicy,
  },
  workspaceServiceClientConnect: { getIamPolicy: reviewerApi.workspacePolicy },
  groupServiceClientConnect: { getGroup: reviewerApi.group },
  userServiceClientConnect: { getUser: reviewerApi.user },
  serviceAccountServiceClientConnect: {
    getServiceAccount: reviewerApi.serviceAccount,
  },
  workloadIdentityServiceClientConnect: {
    getWorkloadIdentity: reviewerApi.workloadIdentity,
  },
  issueServiceClientConnect: { getIssue: issueApi.getIssue },
  planServiceClientConnect: { getPlan: planApi.getPlan },
  databaseServiceClientConnect: { getDatabase: databaseApi.getDatabase },
  orgPolicyServiceClientConnect: { getPolicy: policyApi.getPolicy },
  settingServiceClientConnect: { getSetting: semanticApi.setting },
  celServiceClientConnect: { batchParse: celApi.batchParse },
}));

vi.mock("../skills", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../skills")>()),
  getSkill: vi.fn(async () => "skill"),
}));
const mockDispatch = vi.hoisted(() => vi.fn(async () => "call_api"));
vi.mock("./callApi", async (importOriginal) => ({
  ...(await importOriginal<typeof import("./callApi")>()),
  dispatchPreparedApiCall: mockDispatch,
  dispatchApprovedApiCall: mockDispatch,
}));
vi.mock("./apiPermissionPreflight", () => ({
  checkPreparedApiPermission: vi.fn(async () => ({ kind: "allowed" })),
}));
vi.mock("./resourceChoices", () => ({
  validateResourceChoices: resourceChoiceApi.validate,
}));
vi.mock("./databaseCount", () => ({
  createDatabaseCountTool: vi.fn(() => vi.fn(async () => "database_count")),
}));
vi.mock("./databaseOverview", () => ({
  createDatabaseOverviewTool: vi.fn(() =>
    vi.fn(async () => "database_overview")
  ),
}));
vi.mock("./instanceOverview", () => ({
  createInstanceOverviewTool: instanceOverviewApi.create,
  resolveInstanceNameFromPagePath: instanceOverviewApi.resolveName,
}));
vi.mock("./maskingOverview", async (importOriginal) => ({
  ...(await importOriginal<typeof import("./maskingOverview")>()),
  createMaskingOverviewTool: maskingOverviewApi.create,
}));
vi.mock("./domAction", () => ({
  createDomActionTool: vi.fn(() =>
    vi.fn(async () => ({
      kind: "result",
      result: { success: false, message: "manual required" },
    }))
  ),
}));
vi.mock("./navigate", () => ({
  createNavigateTool: vi.fn(() => vi.fn(async () => "navigate")),
}));
vi.mock("./pageState", () => ({
  createPageStateTool: vi.fn(() => vi.fn(async () => "page_state")),
}));
vi.mock("./projectOpenIssues", () => ({
  createProjectOpenIssuesTool: vi.fn(() => vi.fn(async () => "project_issues")),
}));
vi.mock("./projectOverview", () => ({
  createProjectOverviewTool: vi.fn(() => vi.fn(async () => "project_overview")),
}));
vi.mock("./projectGovernanceOverview", () => ({
  createProjectGovernanceOverviewTool: vi.fn(() =>
    vi.fn(async () => "project_governance_overview")
  ),
}));
vi.mock("./approvalOverview", () => ({
  createApprovalOverviewTool: vi.fn(() =>
    vi.fn(async () => "approval_overview")
  ),
}));
vi.mock("./approvalReviewers", () => ({
  createApprovalReviewersTool: vi.fn(() =>
    vi.fn(async () => "approval_reviewers")
  ),
}));
vi.mock("./issueOverview", () => ({
  createIssueOverviewTool: vi.fn(() => vi.fn(async () => "issue_overview")),
}));
vi.mock("./planOverview", () => ({
  createPlanOverviewTool: vi.fn(() => vi.fn(async () => "plan_overview")),
}));
vi.mock("./workspaceOverview", () => ({
  createWorkspaceOverviewTool: vi.fn(() =>
    vi.fn(async () => "workspace_overview")
  ),
}));
vi.mock("./projectRecentActivity", () => ({
  createProjectRecentActivityTool: vi.fn(() =>
    vi.fn(async () => "project_recent_activity")
  ),
}));
vi.mock("./workspaceRecentActivity", () => ({
  createWorkspaceRecentActivityTool: vi.fn(() =>
    vi.fn(async () => "workspace_recent_activity")
  ),
}));
vi.mock("./workspaceAttention", () => ({
  createWorkspaceAttentionTool: vi.fn(() =>
    vi.fn(async () => "workspace_attention")
  ),
}));
vi.mock("./searchApi", async (importOriginal) => ({
  ...(await importOriginal<typeof import("./searchApi")>()),
  searchApi: vi.fn(async () => "search_api"),
}));

import { createToolExecutor, getToolDefinitions } from ".";
import { createApprovalOverviewTool } from "./approvalOverview";
import { createApprovalReviewersTool } from "./approvalReviewers";

describe("approval configuration explanations", () => {
  const approvalScope = {
    workspaceName: "workspaces/example",
    userEmail: "member@example.com",
  };
  let restoreOwner: () => void;
  beforeEach(() => {
    approvalDraftApi.prepare.mockReset();
    approvalDraftApi.snapshot.mockReset().mockResolvedValue(undefined);
    const { workspace, currentUser, workspaceResourceName } =
      useAppStore.getState();
    restoreOwner = () =>
      useAppStore.setState({ workspace, currentUser, workspaceResourceName });
    useAppStore.setState({
      workspace: create(WorkspaceSchema, { name: approvalScope.workspaceName }),
      currentUser: create(UserSchema, {
        name: "users/member@example.com",
        email: approvalScope.userEmail,
        workspace: approvalScope.workspaceName,
        state: State.ACTIVE,
      }),
    });
  });
  afterEach(() => restoreOwner());

  test("offers new-rule preparation only in unrestricted non-diagnostic turns", () => {
    const defaults = getToolDefinitions().map((tool) => tool.name);
    expect(defaults).toContain("get_approval_rule_draft");
    expect(defaults).toContain("prepare_approval_rule_draft");
    for (const options of [
      { runMode: "read-only" as const },
      { referencedProject: "projects/example" },
      { capability: { invalid: true } as never },
    ]) {
      expect(
        getToolDefinitions(options).map((tool) => tool.name)
      ).not.toContain("prepare_approval_rule_draft");
    }
  });

  test("approval preparation derives metadata instead of collecting it as policy intent", () => {
    const tool = getToolDefinitions().find(
      (candidate) => candidate.name === "prepare_approval_rule_draft"
    )!;
    expect(tool.description).toContain("derive a concise editable title");
    expect(tool.description).toContain("one missing policy decision at a time");
    expect(tool.description).toContain("noApprovalRequired must be explicit");
    expect(tool.parametersSchema.required ?? []).toEqual([]);
    expect(tool.description).toContain("omit unchanged fields");
    expect(tool.description).toContain("existing rule in place");
  });

  test("prepares a partial existing-rule refinement without appending or exposing its target", async () => {
    const snapshot = {
      sessionId: "existing-editor",
      revision: "unchanged",
      mode: "edit",
      source: ApprovalSource.CHANGE_DATABASE,
      title: "Production approval",
      description: "Keep this description",
      condition: { type: "ConditionGroup", operator: "_&&_", args: [] },
      conditionComplete: true,
      roles: ["roles/projectOwner"],
      noApprovalRequired: false,
      savedRule: { index: 2, baselineHash: "a".repeat(64) },
    };
    approvalDraftApi.snapshot.mockResolvedValue(snapshot);
    approvalDraftApi.prepare.mockResolvedValue({
      draftId: "refinement",
      draft: {
        ...snapshot,
        condition: "true",
        conditionExpr: snapshot.condition,
        roles: ["roles/workspaceDBA", "roles/projectOwner"],
        baseline: "private saved policy",
        ruleIndex: 2,
        healthCheck: {
          warnings: [
            {
              kind: "shadowed_by_catch_all",
              rulePosition: 4,
              ruleTitle: "Later review",
              earlierRulePosition: 3,
              earlierRuleTitle: snapshot.title,
            },
          ],
          checkedRules: 4,
          partial: false,
          candidateChecked: true,
        },
      },
    });
    const context = {
      workspaceName: approvalScope.workspaceName,
      userName: "users/member@example.com",
      chatId: "approval-chat",
    };
    const execute = createToolExecutor({} as AppRouterInstance, {
      ...context,
      context: context.workspaceName,
      approvalScope,
    });
    const read = await execute("get_approval_rule_draft", {}, "read-existing");
    if (read.kind !== "tool_result") throw new Error("Expected editor read");
    expect(JSON.parse(read.result)).toMatchObject({
      reviewOnly: false,
      draft: snapshot,
    });
    const patch = { roles: ["roles/workspaceDBA", "roles/projectOwner"] };
    const result = await execute(
      "prepare_approval_rule_draft",
      patch,
      "refine"
    );
    expect(approvalDraftApi.prepare).toHaveBeenLastCalledWith(patch, context, {
      requireSourceMatch: true,
      source: snapshot,
    });
    if (result.kind !== "tool_result") throw new Error("Expected proposal");
    const output = JSON.parse(result.result);
    expect(output).toMatchObject({
      draftId: "refinement",
      persisted: false,
      placement: "replace",
    });
    expect(output.draft).not.toHaveProperty("ruleIndex");
    expect(output.draft).not.toHaveProperty("baseline");
    expect(output.draft).not.toHaveProperty("conditionExpr");
    expect(output.draft.healthCheck).toMatchObject({
      warnings: [{ kind: "shadowed_by_catch_all", ruleTitle: "Later review" }],
      partial: false,
      candidateChecked: true,
    });
  });

  test("binds preparation to the last inspected editor and hides its private baseline", async () => {
    const snapshot = {
      sessionId: "editor-1",
      revision: "first",
      mode: "create",
      source: 5,
      title: "Current local form",
      roles: ["roles/projectOwner"],
    };
    approvalDraftApi.snapshot.mockResolvedValue(snapshot);
    approvalDraftApi.prepare.mockResolvedValue({
      draftId: "approval-draft-1",
      draft: {
        title: "Review unmasked requests",
        description: "",
        condition: "request.unmask == true",
        conditionExpr: { private: "parsed" },
        source: 5,
        roles: ["roles/projectOwner"],
        noApprovalRequired: false,
        baseline: "private canonical setting",
      },
    });
    const context = {
      workspaceName: approvalScope.workspaceName,
      userName: "users/member@example.com",
      chatId: "approval-chat",
    };
    const execute = createToolExecutor({} as AppRouterInstance, {
      ...context,
      context: approvalScope.workspaceName,
      approvalScope,
    });
    expect(
      await execute("get_approval_rule_draft", {}, "read-local")
    ).toMatchObject({ result: expect.stringContaining("Current local form") });
    const proposal = { title: "Review unmasked requests" };
    const result = await execute(
      "prepare_approval_rule_draft",
      proposal,
      "prepare"
    );
    expect(approvalDraftApi.prepare).toHaveBeenLastCalledWith(
      proposal,
      context,
      {
        requireSourceMatch: true,
        source: snapshot,
      }
    );
    expect(result).toMatchObject({
      result: expect.stringContaining("approval-draft-1"),
    });
    if (result.kind !== "tool_result") throw new Error("Expected draft result");
    const output = JSON.parse(result.result);
    expect(output.draft).not.toHaveProperty("baseline");
    expect(output.draft).not.toHaveProperty("conditionExpr");
    expect(output).toMatchObject({ persisted: false, placement: "append" });
  });

  test("retains the inspected approval editor across two clarification executors", async () => {
    const context = {
      workspaceName: approvalScope.workspaceName,
      userName: "users/member@example.com",
      chatId: "approval-chat",
    };
    const snapshot = {
      sessionId: "editor-clarification",
      revision: "unchanged",
      chatId: context.chatId,
      mode: "create",
      source: ApprovalSource.CHANGE_DATABASE,
      title: "",
      description: "",
      condition: { type: "ConditionGroup", operator: "_&&_", args: [] },
      conditionComplete: false,
      roles: [],
      noApprovalRequired: false,
    };
    approvalDraftApi.snapshot.mockResolvedValue(snapshot);
    const options = {
      ...context,
      context: context.workspaceName,
      runId: "same-logical-run",
      approvalScope,
    };
    const first = createToolExecutor({} as AppRouterInstance, options);
    const read = await first("get_approval_rule_draft", {}, "initial-read");
    if (read.kind !== "tool_result") throw new Error("Expected editor read");
    const history: Message[] = [
      { role: "user", content: "Help configure approval." },
      {
        role: "assistant",
        toolCalls: [
          {
            id: "initial-read",
            name: "get_approval_rule_draft",
            arguments: "{}",
          },
        ],
      },
      { role: "tool", toolCallId: "initial-read", content: read.result },
    ];
    for (const [id, prompt, answer] of [
      ["scope", "Which Database Changes?", "All Database Changes"],
      ["reviewers", "Who should review?", "Project Owner"],
    ]) {
      const resumed = createToolExecutor({} as AppRouterInstance, {
        ...options,
        approvalRuleDraftHistory: history,
      });
      const args = { kind: "input", prompt };
      const asked = await resumed("ask_user", args, id);
      expect(asked.kind).toBe("ask_user");
      history.push(
        {
          role: "assistant",
          toolCalls: [
            { id, name: "ask_user", arguments: JSON.stringify(args) },
          ],
        },
        {
          role: "tool",
          toolCallId: id,
          content: JSON.stringify({ kind: "input", answer }),
        }
      );
    }
    approvalDraftApi.prepare.mockResolvedValue({
      draftId: "after-clarifications",
      draft: {},
    });
    const resumed = createToolExecutor({} as AppRouterInstance, {
      ...options,
      approvalRuleDraftHistory: history,
    });
    await resumed(
      "prepare_approval_rule_draft",
      { title: "Owner review" },
      "prepare"
    );
    expect(approvalDraftApi.prepare).toHaveBeenLastCalledWith(
      { title: "Owner review" },
      context,
      { requireSourceMatch: true, source: snapshot }
    );
    expect(approvalDraftApi.snapshot).toHaveBeenCalledOnce();
  });

  test.each(["stale-owner", "background", "project-bound", "read-only"])(
    "does not prepare an approval rule for %s",
    async (reason) => {
      approvalDraftApi.prepare.mockClear();
      const execute = createToolExecutor({} as AppRouterInstance, {
        context:
          reason === "project-bound"
            ? "projects/example"
            : approvalScope.workspaceName,
        workspaceName: approvalScope.workspaceName,
        userName: "users/member@example.com",
        chatId: "approval-chat",
        approvalScope: reason === "stale-owner" ? undefined : approvalScope,
        canUseCurrentPage: () => reason !== "background",
        runMode: reason === "read-only" ? "read-only" : "default",
      });
      const result = await execute(
        "prepare_approval_rule_draft",
        {},
        "blocked"
      );
      expect(approvalDraftApi.prepare).not.toHaveBeenCalled();
      expect(result).toMatchObject({
        result: expect.stringContaining("error"),
      });
    }
  );

  test.each([undefined, "", "projects/-", "workspaces/other", "unbound"])(
    "requires a positive current Workspace binding before preparation: %j",
    async (binding) => {
      const execute = createToolExecutor({} as AppRouterInstance, {
        context: binding,
        workspaceName: approvalScope.workspaceName,
        userName: "users/member@example.com",
        chatId: "approval-chat",
        approvalScope,
      });
      const result = await execute(
        "prepare_approval_rule_draft",
        {},
        "unbound"
      );
      expect(approvalDraftApi.prepare).not.toHaveBeenCalled();
      expect(result).toMatchObject({
        result: expect.stringContaining("Workspace chat"),
      });
    }
  );

  test("discards approval preparation results after the current page changes", async () => {
    let current = true;
    approvalDraftApi.snapshot.mockResolvedValue(undefined);
    approvalDraftApi.prepare.mockImplementationOnce(async () => {
      current = false;
      return { draftId: "stale-draft", draft: {} };
    });
    const execute = createToolExecutor({} as AppRouterInstance, {
      context: approvalScope.workspaceName,
      workspaceName: approvalScope.workspaceName,
      userName: "users/member@example.com",
      chatId: "approval-chat",
      approvalScope,
      canUseCurrentPage: () => current,
    });
    const result = await execute("prepare_approval_rule_draft", {}, "stale");
    expect(result).toMatchObject({
      result: expect.stringContaining("not selected"),
    });
    if (result.kind !== "tool_result") throw new Error("Expected stale result");
    expect(result.result).not.toContain("stale-draft");
  });

  test("reports an unreadable active approval editor without treating it as closed", async () => {
    approvalDraftApi.snapshot.mockRejectedValueOnce(
      new Error("The active approval editor is unavailable.")
    );
    const execute = createToolExecutor({} as AppRouterInstance, {
      context: approvalScope.workspaceName,
      workspaceName: approvalScope.workspaceName,
      userName: "users/member@example.com",
      chatId: "approval-chat",
      approvalScope,
    });
    const result = await execute("get_approval_rule_draft", {}, "unreadable");
    expect(result).toMatchObject({ result: expect.stringContaining("error") });
    expect(approvalDraftApi.prepare).not.toHaveBeenCalled();
  });

  test("offers read-only configuration and membership tools without preparation or mutation tools", () => {
    const names = getToolDefinitions({ runMode: "read-only" }).map(
      (tool) => tool.name
    );
    expect(names).toContain("get_approval_overview");
    expect(names).toContain("get_approval_reviewers");
    expect(
      names.some((name) => /^(prepare|apply|save)_approval/.test(name))
    ).toBe(false);
    const reviewers = getToolDefinitions().find(
      (tool) => tool.name === "get_approval_reviewers"
    )!;
    expect(reviewers.parametersSchema).toMatchObject({
      required: ["role"],
      additionalProperties: false,
    });
    expect(reviewers.parametersSchema.properties).not.toHaveProperty("project");
  });

  test("advertises static health checks through the existing read-only overview", () => {
    const overview = getToolDefinitions({ runMode: "read-only" }).find(
      (tool) => tool.name === "get_approval_overview"
    )!;
    expect(overview.description).toContain("configuration health");
    expect(overview.description).toContain("exact duplicate conditions");
    expect(overview.description).toContain("same request type");
    expect(overview.description).toContain("bb.settings.get");
    expect(overview.description).toContain("No Project selection");
  });

  test("reads configuration health without write or reviewer permissions or Project intake", async () => {
    const hasWorkspacePermission =
      useAppStore.getState().hasWorkspacePermission;
    const health = JSON.stringify({
      policy: {
        status: "available",
        healthCheck: { checkedRules: 0, partial: false, findings: [] },
      },
    });
    vi.mocked(createApprovalOverviewTool).mockReturnValueOnce(
      vi.fn(async () => health)
    );
    useAppStore.setState({
      hasWorkspacePermission: (permission) => permission === "bb.settings.get",
    });
    try {
      const execute = createToolExecutor({} as AppRouterInstance, {
        context: approvalScope.workspaceName,
        workspaceName: approvalScope.workspaceName,
        userName: "users/member@example.com",
        chatId: "approval-health",
        approvalScope,
        runMode: "read-only",
      });
      expect(
        await execute("get_approval_overview", {}, "health")
      ).toMatchObject({
        result: health,
      });
      expect(createApprovalOverviewTool).toHaveBeenLastCalledWith({
        projectName: undefined,
        isCurrent: expect.any(Function),
      });
      expect(approvalDraftApi.snapshot).not.toHaveBeenCalled();
      expect(approvalDraftApi.prepare).not.toHaveBeenCalled();
      expect(projectApi.getProject).not.toHaveBeenCalled();
    } finally {
      useAppStore.setState({ hasWorkspacePermission });
    }
  });

  test("reviewer guidance accepts verified typed Projects without allowing tool-level retargeting", () => {
    const reviewers = getToolDefinitions().find(
      (tool) => tool.name === "get_approval_reviewers"
    )!;
    expect(reviewers.description).toContain("verified typed Project ID");
    expect(reviewers.description).toContain("projects/<id>");
    expect(reviewers.description).toContain("direct GetProject");
    expect(reviewers.description).toContain(
      "this tool cannot select a different Project"
    );
    expect(reviewers.parametersSchema.properties).not.toHaveProperty("project");
  });

  test("does not add workspace configuration tools to diagnostic chats", () => {
    const names = getToolDefinitions({
      capability: { invalid: true } as never,
    }).map((tool) => tool.name);
    expect(names).not.toContain("get_approval_overview");
    expect(names).not.toContain("get_approval_reviewers");
  });

  test("uses only the bound Project and Workspace for reviewer reads", async () => {
    const isCurrent = () => true;
    const execute = createToolExecutor({} as AppRouterInstance, {
      context: "projects/example",
      workspaceName: "workspaces/example",
      approvalScope,
      isApiScopeCurrent: isCurrent,
    });
    expect(
      await execute("get_approval_overview", {}, "approval-policy")
    ).toMatchObject({ result: "approval_overview" });
    expect(
      await execute(
        "get_approval_reviewers",
        { role: "roles/projectOwner" },
        "approval-members"
      )
    ).toMatchObject({ result: "approval_reviewers" });
    expect(createApprovalOverviewTool).toHaveBeenLastCalledWith({
      projectName: "projects/example",
      isCurrent: expect.any(Function),
    });
    expect(createApprovalReviewersTool).toHaveBeenLastCalledWith({
      projectName: "projects/example",
      workspaceName: "workspaces/example",
      isCurrent: expect.any(Function),
    });
  });

  test.each(
    ["get_approval_overview", "get_approval_reviewers"].flatMap((tool) =>
      ["workspace", "member", "revision", "missing-origin"].map((change) => ({
        tool,
        change,
      }))
    )
  )(
    "rejects $tool before referenced-Project RPCs when ownership is not current: $change",
    async ({ tool, change }) => {
      let revisionCurrent = true;
      const execute = createToolExecutor({} as AppRouterInstance, {
        context: "workspaces/example",
        workspaceName: "workspaces/example",
        referencedProject: "projects/referenced",
        approvalScope: change === "missing-origin" ? undefined : approvalScope,
        isApiScopeCurrent: () => revisionCurrent,
      });
      if (change === "workspace") {
        useAppStore.setState({
          workspace: create(WorkspaceSchema, { name: "workspaces/other" }),
          workspaceResourceName: () => "workspaces/other",
          currentUser: create(UserSchema, {
            name: "users/member@example.com",
            email: approvalScope.userEmail,
            workspace: "workspaces/other",
            state: State.ACTIVE,
          }),
        });
      } else if (change === "member") {
        useAppStore.setState({
          currentUser: create(UserSchema, {
            name: "users/other@example.com",
            email: "other@example.com",
            workspace: approvalScope.workspaceName,
            state: State.ACTIVE,
          }),
        });
      } else if (change === "revision") revisionCurrent = false;

      const args =
        tool === "get_approval_reviewers" ? { role: "roles/projectOwner" } : {};
      const result = await execute(tool, args, "stale-approval");
      expect(projectApi.getProject).not.toHaveBeenCalled();
      expect(result.kind).toBe("tool_result");
      if (result.kind !== "tool_result")
        throw new Error("Expected a scope rejection");
      expect(JSON.parse(result.result).error).toBeTypeOf("string");
    }
  );

  test.each([
    { tool: "get_approval_overview", expected: "approval_overview" },
    { tool: "get_approval_reviewers", expected: "approval_reviewers" },
  ])(
    "keeps referenced-Project admission for a current $tool scope",
    async ({ tool, expected }) => {
      const execute = createToolExecutor({} as AppRouterInstance, {
        context: "workspaces/example",
        workspaceName: "workspaces/example",
        referencedProject: "projects/referenced",
        approvalScope,
        isApiScopeCurrent: () => true,
      });
      const args =
        tool === "get_approval_reviewers" ? { role: "roles/projectOwner" } : {};
      expect(await execute(tool, args, "current-approval")).toMatchObject({
        result: expected,
      });
      expect(projectApi.getProject).toHaveBeenCalledExactlyOnceWith(
        expect.objectContaining({ name: "projects/referenced" }),
        expect.anything()
      );
    }
  );

  test("does not turn a Workspace chat into a Project membership scope", () => {
    createToolExecutor({} as AppRouterInstance, {
      context: "workspaces/example",
      workspaceName: "workspaces/example",
    });
    expect(createApprovalReviewersTool).toHaveBeenLastCalledWith(
      expect.objectContaining({
        projectName: undefined,
        workspaceName: "workspaces/example",
      })
    );
  });

  test.each([
    { referencedDatabase: "instances/main/databases/demo" },
    { referencedIssue: "projects/example/issues/1" },
    { referencedPlan: "projects/example/plans/1" },
  ])(
    "does not promote a narrower reference into selected Project scope: %j",
    (resource) => {
      createToolExecutor({} as AppRouterInstance, {
        context: "workspaces/example",
        workspaceName: "workspaces/example",
        referencedProject: "projects/example",
        ...resource,
      });
      expect(createApprovalOverviewTool).toHaveBeenLastCalledWith(
        expect.objectContaining({ projectName: undefined })
      );
      expect(createApprovalReviewersTool).toHaveBeenLastCalledWith(
        expect.objectContaining({ projectName: undefined })
      );
    }
  );

  test("retains a Project-bound chat's scope for a resource inside that same Project", () => {
    createToolExecutor({} as AppRouterInstance, {
      context: "projects/example",
      workspaceName: "workspaces/example",
      referencedProject: "projects/example",
      referencedIssue: "projects/example/issues/1",
    });
    expect(createApprovalReviewersTool).toHaveBeenLastCalledWith(
      expect.objectContaining({ projectName: "projects/example" })
    );
  });

  test("retains an explicit Project reference when the same turn also selects a child", () => {
    createToolExecutor({} as AppRouterInstance, {
      context: "workspaces/example",
      workspaceName: "workspaces/example",
      referencedProject: "projects/example",
      approvalProjectReference: "projects/example",
      referencedIssue: "projects/example/issues/1",
    });
    expect(createApprovalReviewersTool).toHaveBeenLastCalledWith(
      expect.objectContaining({ projectName: "projects/example" })
    );
  });
});

describe("captured-flow reviewer lookups", () => {
  const context = {
    workspaceName: "workspaces/example",
    userName: "users/member@example.com",
    chatId: "preview-chat",
  };
  const approvalScope = {
    workspaceName: context.workspaceName,
    userEmail: "member@example.com",
  };
  const snapshot = {
    source: ApprovalSource.REQUEST_ACCESS,
    title: "Captured reviewers",
    roles: ["roles/projectOwner"],
  };
  const options = {
    ...context,
    context: context.workspaceName,
    approvalScope,
    approvalReviewerLookup: true as const,
    approvalReviewerFlow: snapshot,
    runMode: "read-only" as const,
    referencedProject: "projects/referenced",
    approvalProjectReference: "projects/referenced",
    isApiScopeCurrent: () => true,
  };
  let restoreApp: () => void;
  beforeEach(() => {
    const app = useAppStore.getState();
    restoreApp = () => useAppStore.setState(app);
    useAppStore.setState({
      workspace: create(WorkspaceSchema, { name: context.workspaceName }),
      workspaceResourceName: () => context.workspaceName,
      serverInfo: {
        ...app.serverInfo,
        workspace: context.workspaceName,
      } as typeof app.serverInfo,
      currentUser: create(UserSchema, {
        name: context.userName,
        email: approvalScope.userEmail,
        workspace: context.workspaceName,
      }),
      hasWorkspacePermission: (permission) => permission !== "bb.settings.set",
      hasInstanceFeature: () => true,
    });
    approvalDraftApi.snapshot.mockReset().mockResolvedValue(undefined);
    approvalDraftApi.prepare.mockReset();
  });
  afterEach(() => restoreApp());

  test.each([
    {
      kind: "input",
      resourceKind: "database",
      defaultValue: "instances/prod/databases/orders",
    },
    {
      kind: "choose",
      resourceKind: "database",
      options: [{ value: "instances/prod/databases/orders", label: "Orders" }],
    },
  ])(
    "rejects database-backed ask_user $kind before verification even when the form is closed",
    async (args) => {
      approvalDraftApi.snapshot.mockResolvedValue(undefined);
      resourceChoiceApi.validate.mockResolvedValue([
        { value: "instances/prod/databases/orders", label: "Orders" },
      ]);
      const execute = createToolExecutor({} as AppRouterInstance, options);
      expect(
        await execute(
          "ask_user",
          { ...args, prompt: "Choose a database" },
          "forbidden-database-picker"
        )
      ).toMatchObject({
        kind: "tool_result",
        result: expect.stringContaining("read-only approval reviewer lookup"),
      });
      expect(resourceChoiceApi.validate).not.toHaveBeenCalled();
      expect(projectApi.getProject).not.toHaveBeenCalled();
      expect(databaseApi.getDatabase).not.toHaveBeenCalled();
    }
  );

  test.each([
    { kind: "input", prompt: "Select @Project in your reply." },
    {
      kind: "choose",
      resourceKind: "none",
      prompt: "Which role?",
      options: [
        { value: "role", label: "First role" },
        { value: "custom", label: "Another question", kind: "custom-input" },
      ],
    },
  ])("retains ordinary ask_user $kind for a captured flow", async (args) => {
    const execute = createToolExecutor({} as AppRouterInstance, options);
    expect(await execute("ask_user", args, "clarify-preview")).toMatchObject({
      kind: "ask_user",
      ask: { prompt: args.prompt },
    });
    expect(resourceChoiceApi.validate).not.toHaveBeenCalled();
  });

  test.each([
    { change: "permission", captured: true },
    { change: "feature", captured: true },
    { change: "permission", captured: false },
    { change: "feature", captured: false },
  ])(
    "stops group and principal reads if $change is revoked while IAM is pending (captured: $captured)",
    async ({ change, captured }) => {
      const actual = await vi.importActual<
        typeof import("./approvalReviewers")
      >("./approvalReviewers");
      vi.mocked(createApprovalReviewersTool).mockImplementationOnce(
        actual.createApprovalReviewersTool
      );
      let resolvePolicy!: (
        policy: ReturnType<typeof create<typeof IamPolicySchema>>
      ) => void;
      reviewerApi.projectPolicy.mockReset().mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            resolvePolicy = resolve;
          })
      );
      reviewerApi.workspacePolicy
        .mockReset()
        .mockResolvedValue(create(IamPolicySchema));
      reviewerApi.group.mockReset().mockResolvedValue({
        name: "groups/reviewers@example.com",
        email: "reviewers@example.com",
        members: [],
      });
      reviewerApi.user.mockReset().mockResolvedValue(
        create(UserSchema, {
          name: "users/member@example.com",
          email: "member@example.com",
          state: State.ACTIVE,
        })
      );
      const execute = createToolExecutor({} as AppRouterInstance, {
        ...options,
        approvalReviewerFlow: captured ? snapshot : undefined,
      });
      const pending = execute(
        "get_approval_reviewers",
        { role: snapshot.roles[0] },
        "revoked-during-IAM"
      );
      await vi.waitFor(() =>
        expect(reviewerApi.projectPolicy).toHaveBeenCalledOnce()
      );
      if (change === "permission")
        useAppStore.setState({ hasWorkspacePermission: () => false });
      else useAppStore.setState({ hasInstanceFeature: () => false });
      resolvePolicy(
        create(IamPolicySchema, {
          bindings: [
            {
              role: snapshot.roles[0],
              members: [
                "group:reviewers@example.com",
                "user:member@example.com",
              ],
            },
          ],
        })
      );
      const result = await pending;
      expect(reviewerApi.group).not.toHaveBeenCalled();
      expect(reviewerApi.user).not.toHaveBeenCalled();
      expect(result.kind).toBe("tool_result");
      if (result.kind !== "tool_result")
        throw new Error("Expected scope refusal");
      expect(JSON.parse(result.result).error).toBeTypeOf("string");
      expect(result.result).not.toContain("holders");
    }
  );

  test.each(["group", "principal"])(
    "discards membership if permission is revoked while a %s read is pending",
    async (stage) => {
      const actual = await vi.importActual<
        typeof import("./approvalReviewers")
      >("./approvalReviewers");
      vi.mocked(createApprovalReviewersTool).mockImplementationOnce(
        actual.createApprovalReviewersTool
      );
      reviewerApi.projectPolicy.mockReset().mockResolvedValue(
        create(IamPolicySchema, {
          bindings: [
            {
              role: snapshot.roles[0],
              members: ["group:reviewers@example.com"],
            },
          ],
        })
      );
      reviewerApi.workspacePolicy
        .mockReset()
        .mockResolvedValue(create(IamPolicySchema));
      const group = {
        name: "groups/reviewers@example.com",
        email: "reviewers@example.com",
        members: [{ member: context.userName }],
      };
      const user = create(UserSchema, {
        name: context.userName,
        email: approvalScope.userEmail,
        state: State.ACTIVE,
      });
      let finishRead!: () => void;
      reviewerApi.group.mockReset().mockImplementationOnce(() =>
        stage === "group"
          ? new Promise((resolve) => {
              finishRead = () => resolve(group);
            })
          : Promise.resolve(group)
      );
      reviewerApi.user.mockReset().mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            finishRead = () => resolve(user);
          })
      );
      const execute = createToolExecutor({} as AppRouterInstance, options);
      const pending = execute(
        "get_approval_reviewers",
        { role: snapshot.roles[0] },
        "revoked-during-principal"
      );
      await vi.waitFor(() =>
        expect(
          stage === "group" ? reviewerApi.group : reviewerApi.user
        ).toHaveBeenCalledOnce()
      );
      useAppStore.setState({ hasWorkspacePermission: () => false });
      finishRead();
      const result = await pending;
      if (stage === "group") expect(reviewerApi.user).not.toHaveBeenCalled();
      if (result.kind !== "tool_result")
        throw new Error("Expected scope refusal");
      expect(JSON.parse(result.result).error).toBeTypeOf("string");
      expect(result.result).not.toContain("holders");
    }
  );

  test.each([
    "get_approval_overview",
    "get_project_overview",
    "get_approval_reviewers",
  ])(
    "keeps %s available after the form closes or the current page changes",
    async (name) => {
      const execute = createToolExecutor({} as AppRouterInstance, {
        ...options,
        canUseCurrentPage: () => false,
        canUseCurrentChat: () => true,
      });
      expect(
        await execute(name, { role: snapshot.roles[0] }, "closed-form")
      ).toMatchObject({ result: name.slice(4) });
      expect(approvalDraftApi.snapshot).not.toHaveBeenCalled();
    }
  );

  test("rejects lookup reads when the originating chat is no longer current", async () => {
    const read = vi.fn(async () => "must-not-read");
    vi.mocked(createApprovalReviewersTool).mockReturnValueOnce(read);
    const execute = createToolExecutor({} as AppRouterInstance, {
      ...options,
      canUseCurrentChat: () => false,
    });
    const result = await execute(
      "get_approval_reviewers",
      { role: snapshot.roles[0] },
      "background-chat"
    );
    if (result.kind !== "tool_result")
      throw new Error("Expected scope refusal");
    expect(JSON.parse(result.result).error).toBeTypeOf("string");
    expect(read).not.toHaveBeenCalled();
    expect(projectApi.getProject).not.toHaveBeenCalled();
  });

  test.each(["workspaceName", "userName"] as const)(
    "requires an explicit signed-in %s for reviewer reads",
    async (field) => {
      const read = vi.fn(async () => "must-not-read");
      vi.mocked(createApprovalReviewersTool).mockReturnValueOnce(read);
      const execute = createToolExecutor({} as AppRouterInstance, {
        ...options,
        [field]: undefined,
      });
      const result = await execute(
        "get_approval_reviewers",
        { role: snapshot.roles[0] },
        "missing-identity"
      );
      if (result.kind !== "tool_result")
        throw new Error("Expected scope refusal");
      expect(JSON.parse(result.result).error).toBeTypeOf("string");
      expect(read).not.toHaveBeenCalled();
    }
  );

  test.each([
    "call_api",
    "search_api",
    "navigate",
    "dom_action",
    "get_page_state",
    "get_approval_rule_draft",
    "prepare_approval_rule_draft",
  ])("keeps %s blocked with an actual Project mention", async (name) => {
    const execute = createToolExecutor({} as AppRouterInstance, options);
    expect(await execute(name, {}, "blocked-preview")).toMatchObject({
      result: expect.stringContaining("read-only approval reviewer lookup"),
    });
    expect(approvalDraftApi.snapshot).not.toHaveBeenCalled();
  });

  test.each([
    "get_approval_overview",
    "get_project_overview",
    "get_approval_reviewers",
  ])(
    "rejects an invalid capture before any metadata read for %s",
    async (name) => {
      const read = vi.fn(async () => "must-not-read");
      vi.mocked(createApprovalReviewersTool).mockReturnValueOnce(read);
      vi.mocked(createApprovalOverviewTool).mockReturnValueOnce(read);
      vi.mocked(createProjectOverviewTool).mockReturnValueOnce(read);
      const execute = createToolExecutor({} as AppRouterInstance, {
        ...options,
        approvalReviewerFlow: null,
      });
      const result = await execute(
        name,
        { role: snapshot.roles[0] },
        "invalid-capture"
      );
      expect(result).toMatchObject({
        result: expect.stringContaining("captured approval flow"),
      });
      expect(read).not.toHaveBeenCalled();
      expect(projectApi.getProject).not.toHaveBeenCalled();
    }
  );

  test.each(["permission", "identity", "scope"])(
    "rejects changed %s before membership reads",
    async (change) => {
      const read = vi.fn(async () => "must-not-read");
      vi.mocked(createApprovalReviewersTool).mockReturnValueOnce(read);
      const execute = createToolExecutor({} as AppRouterInstance, options);
      if (change === "permission")
        useAppStore.setState({ hasWorkspacePermission: () => false });
      if (change === "identity")
        useAppStore.setState({
          currentUser: create(UserSchema, {
            name: "users/other@example.com",
            email: "other@example.com",
            workspace: context.workspaceName,
          }),
        });
      if (change === "scope")
        useAppStore.setState({
          workspaceResourceName: () => "workspaces/other",
        });
      const result = await execute(
        "get_approval_reviewers",
        { role: snapshot.roles[0] },
        "stale-access"
      );
      expect(result.kind).toBe("tool_result");
      if (result.kind !== "tool_result")
        throw new Error("Expected scope refusal");
      expect(JSON.parse(result.result).error).toBeTypeOf("string");
      expect(read).not.toHaveBeenCalled();
      expect(projectApi.getProject).not.toHaveBeenCalled();
    }
  );

  test("rejects reviewer roles outside the captured flow", async () => {
    const read = vi.fn(async () => "must-not-read");
    vi.mocked(createApprovalReviewersTool).mockReturnValueOnce(read);
    const execute = createToolExecutor({} as AppRouterInstance, options);
    const result = await execute(
      "get_approval_reviewers",
      { role: "roles/workspaceAdmin" },
      "unrelated-role"
    );
    expect(result).toMatchObject({
      result: expect.stringContaining("captured approval flow"),
    });
    expect(read).not.toHaveBeenCalled();
  });

  test.each([
    "get_approval_overview",
    "get_project_overview",
    "get_approval_reviewers",
  ])("does not inspect the form before or after %s", async (name) => {
    const read = vi.fn(async () => {
      return "captured-result";
    });
    vi.mocked(createApprovalReviewersTool).mockReturnValueOnce(read);
    vi.mocked(createApprovalOverviewTool).mockReturnValueOnce(read);
    vi.mocked(createProjectOverviewTool).mockReturnValueOnce(read);
    const execute = createToolExecutor({} as AppRouterInstance, options);
    const result = await execute(
      name,
      { role: snapshot.roles[0] },
      "no-form-read"
    );
    expect(read).toHaveBeenCalledOnce();
    expect(result).toEqual({ kind: "tool_result", result: "captured-result" });
    expect(approvalDraftApi.snapshot).not.toHaveBeenCalled();
  });

  test.each(["permission", "identity", "scope"])(
    "discards membership if %s changes during the read",
    async (change) => {
      const read = vi.fn(async () => {
        if (change === "permission")
          useAppStore.setState({ hasWorkspacePermission: () => false });
        if (change === "identity")
          useAppStore.setState({
            currentUser: create(UserSchema, {
              name: "users/other@example.com",
              email: "other@example.com",
              workspace: context.workspaceName,
            }),
          });
        if (change === "scope")
          useAppStore.setState({
            workspaceResourceName: () => "workspaces/other",
          });
        return "must-not-expose";
      });
      vi.mocked(createApprovalReviewersTool).mockReturnValueOnce(read);
      const execute = createToolExecutor({} as AppRouterInstance, options);
      const result = await execute(
        "get_approval_reviewers",
        { role: snapshot.roles[0] },
        "changed-during-membership"
      );
      expect(read).toHaveBeenCalledOnce();
      if (result.kind !== "tool_result")
        throw new Error("Expected scope refusal");
      expect(JSON.parse(result.result).error).toBeTypeOf("string");
      expect(result.result).not.toContain("must-not-expose");
    }
  );

  test.each([undefined, snapshot])(
    "retains the bound Project with capture %j",
    (approvalReviewerFlow) => {
      createToolExecutor({} as AppRouterInstance, {
        ...options,
        context: "projects/referenced",
        referencedProject: undefined,
        approvalProjectReference: undefined,
        approvalReviewerFlow,
      });
      expect(createApprovalReviewersTool).toHaveBeenLastCalledWith(
        expect.objectContaining({ projectName: "projects/referenced" })
      );
      expect(createApprovalOverviewTool).toHaveBeenLastCalledWith(
        expect.objectContaining({ projectName: "projects/referenced" })
      );
      expect(createProjectOverviewTool).toHaveBeenLastCalledWith({
        projectName: "projects/referenced",
      });
    }
  );

  test.each([undefined, snapshot])(
    "does not promote a narrower reference to a selected Project with capture %j",
    (approvalReviewerFlow) => {
      for (const reference of [
        { referencedDatabase: "instances/prod/databases/orders" },
        { referencedIssue: "projects/referenced/issues/1" },
        { referencedPlan: "projects/referenced/plans/1" },
      ]) {
        createToolExecutor({} as AppRouterInstance, {
          ...options,
          ...reference,
          approvalProjectReference: undefined,
          approvalReviewerFlow,
        });
        expect(createApprovalReviewersTool).toHaveBeenLastCalledWith(
          expect.objectContaining({ projectName: undefined })
        );
        expect(createApprovalOverviewTool).toHaveBeenLastCalledWith(
          expect.objectContaining({ projectName: undefined })
        );
      }
    }
  );

  test("retains Project read admission for a captured flow", async () => {
    projectApi.getProject.mockRejectedValueOnce(
      new ConnectError("Permission denied", Code.PermissionDenied)
    );
    const read = vi.fn(async () => "must-not-read");
    vi.mocked(createApprovalReviewersTool).mockReturnValueOnce(read);
    const execute = createToolExecutor({} as AppRouterInstance, options);
    expect(
      await execute(
        "get_approval_reviewers",
        { role: snapshot.roles[0] },
        "project-denied"
      )
    ).toMatchObject({ result: expect.stringContaining("do not have access") });
    expect(read).not.toHaveBeenCalled();
    expect(approvalDraftApi.snapshot).not.toHaveBeenCalled();
  });

  test("revalidates permissions after Project admission and before membership reads", async () => {
    const read = vi.fn(async () => "must-not-read");
    vi.mocked(createApprovalReviewersTool).mockReturnValueOnce(read);
    projectApi.getProject.mockImplementationOnce(async () => {
      useAppStore.setState({ hasWorkspacePermission: () => false });
      return { name: "projects/referenced", state: State.ACTIVE };
    });
    const execute = createToolExecutor({} as AppRouterInstance, options);
    const result = await execute(
      "get_approval_reviewers",
      { role: snapshot.roles[0] },
      "revoked-during-admission"
    );
    if (result.kind !== "tool_result")
      throw new Error("Expected scope refusal");
    expect(JSON.parse(result.result).error).toBeTypeOf("string");
    expect(read).not.toHaveBeenCalled();
  });

  test("does not follow mutations to the captured role array", async () => {
    const captured = structuredClone(snapshot);
    const read = vi.fn(async () => "captured-result");
    vi.mocked(createApprovalReviewersTool).mockReturnValueOnce(read);
    const execute = createToolExecutor({} as AppRouterInstance, {
      ...options,
      approvalReviewerFlow: captured,
    });
    captured.roles.splice(0, captured.roles.length, "roles/workspaceAdmin");
    expect(
      await execute(
        "get_approval_reviewers",
        { role: snapshot.roles[0] },
        "original-capture"
      )
    ).toEqual({ kind: "tool_result", result: "captured-result" });
    expect(
      await execute(
        "get_approval_reviewers",
        { role: captured.roles[0] },
        "mutated-capture"
      )
    ).toMatchObject({
      result: expect.stringContaining("captured approval flow"),
    });
    expect(read).toHaveBeenCalledOnce();
  });

  test("retains the approved role if call arguments change during Project admission", async () => {
    const args = { role: snapshot.roles[0] };
    const read = vi.fn(async () => "captured-result");
    vi.mocked(createApprovalReviewersTool).mockReturnValueOnce(read);
    projectApi.getProject.mockImplementationOnce(async () => {
      args.role = "roles/workspaceAdmin";
      return { name: "projects/referenced", state: State.ACTIVE };
    });
    const execute = createToolExecutor({} as AppRouterInstance, options);
    expect(
      await execute("get_approval_reviewers", args, "mutated-arguments")
    ).toEqual({ kind: "tool_result", result: "captured-result" });
    expect(read).toHaveBeenCalledExactlyOnceWith({ role: snapshot.roles[0] });
  });

  test("preserves partial and unavailable membership evidence", async () => {
    const result = JSON.stringify({
      status: "partial",
      sources: { projectPolicy: "unavailable", workspacePolicy: "available" },
      holders: [],
      membershipOnly: true,
      requestEligibility: "not_evaluated",
    });
    vi.mocked(createApprovalReviewersTool).mockReturnValueOnce(
      vi.fn(async () => result)
    );
    const execute = createToolExecutor({} as AppRouterInstance, options);
    expect(
      await execute(
        "get_approval_reviewers",
        { role: snapshot.roles[0] },
        "partial-membership"
      )
    ).toEqual({ kind: "tool_result", result });
  });
});

test("an obsolete recovery binding does not hide the normal tool menu", () => {
  const legacy = { runMode: "default" as const, apiRecoveryOnly: true };
  expect(getToolDefinitions(legacy)).toEqual(
    getToolDefinitions({ runMode: "default" })
  );
});

describe("unmask method choices", () => {
  const project = "projects/sample";
  const database = "instances/prod/databases/orders";
  const executor = (options: Parameters<typeof createToolExecutor>[1] = {}) =>
    createToolExecutor({} as AppRouterInstance, {
      context: project,
      workspaceName: "workspaces/example",
      ...options,
    });
  const setup = () => {
    const access = {
      status: "allowed",
      scope: project,
      requiredPermissions: [],
      missingPermissions: [],
    };
    return {
      project: { name: project, state: State.ACTIVE },
      features: { masking: "available" },
      justInTime: { eligible: true },
      scopeAccess: { project: access },
      steps: [
        { id: "masking-exemptions", readAccess: access, configure: access },
      ],
    };
  };
  beforeEach(() => {
    semanticApi.setup.mockClear();
    semanticApi.setup.mockResolvedValue(setup());
    resourceChoiceApi.validate.mockResolvedValue([
      { value: database, label: "orders (Production)" },
    ]);
  });

  test("asks an unselected runtime-owned question when both methods are eligible", async () => {
    const result = await executor()(
      "ask_unmask_method",
      { project, database },
      "method"
    );
    expect(result).toMatchObject({
      kind: "ask_user",
      ask: {
        toolCallId: "method",
        kind: "choose",
        prompt: "How would you like to access unmasked data?",
        options: [
          {
            value: "masking-exemption",
            description: expect.stringContaining("across different queries"),
          },
          {
            value: "just-in-time",
            description: expect.stringContaining("one exact read-only query"),
          },
        ],
      },
    });
    if (result.kind !== "ask_user") throw new Error("Expected method choices");
    expect(result.ask).not.toHaveProperty("defaultValue");
    expect(semanticApi.setup).toHaveBeenCalledExactlyOnceWith({
      workspaceName: "workspaces/example",
      projectName: project,
    });
    expect(resourceChoiceApi.validate).toHaveBeenCalledWith(
      "database",
      [database],
      project,
      "workspaces/example"
    );
    expect(semanticApi.setting).not.toHaveBeenCalled();
    expect(jitApi.prepare).not.toHaveBeenCalled();
    expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
  });

  test.each([
    { args: { queryAccessMissing: true }, method: "just-in-time" },
    { args: { forCurrentUser: false }, method: "masking-exemption" },
  ])(
    "continues directly for the sole eligible method: $method",
    async ({ args, method }) => {
      const result = await executor({ runMode: "read-only" })(
        "ask_unmask_method",
        args,
        "method"
      );
      expect(result.kind).toBe("tool_result");
      if (result.kind !== "tool_result")
        throw new Error("Expected method resolution");
      expect(JSON.parse(result.result)).toMatchObject({
        method,
        project,
        setup: { justInTime: { eligible: true } },
        methodExplanation: {
          label:
            method === "just-in-time" ? "Access Grant" : "Masking exemption",
          description: expect.any(String),
          alternativeReason: args.queryAccessMissing
            ? "A masking exemption cannot grant the query access you are missing."
            : "Access Grants can only be requested for yourself.",
        },
      });
    }
  );

  test("does not claim JIT can grant access to another person", async () => {
    const state = setup();
    state.steps[0].configure.status = "denied";
    semanticApi.setup.mockResolvedValue(state);
    const result = await executor()(
      "ask_unmask_method",
      { forCurrentUser: false },
      "method"
    );
    expect(result.kind).toBe("tool_result");
    if (result.kind !== "tool_result") throw new Error("Expected blockers");
    expect(JSON.parse(result.result)).toMatchObject({
      method: null,
      setup: { steps: [{ configure: { status: "denied" } }] },
    });
  });

  test("asks for scope before offering a method in a workspace chat", async () => {
    const result = await executor({ context: "workspaces/example" })(
      "ask_unmask_method",
      {},
      "method"
    );
    expect(result.kind).toBe("tool_result");
    if (result.kind !== "tool_result")
      throw new Error("Expected scope request");
    expect(JSON.parse(result.result)).toMatchObject({
      method: null,
      needsScope: true,
    });
  });

  test("preserves an explicitly selected project and database in a workspace chat", async () => {
    const result = await executor({ context: "workspaces/example" })(
      "ask_unmask_method",
      { project, database, queryAccessMissing: true },
      "method"
    );
    expect(result.kind).toBe("tool_result");
    if (result.kind !== "tool_result")
      throw new Error("Expected method resolution");
    expect(JSON.parse(result.result)).toMatchObject({
      method: "just-in-time",
      project,
      database,
    });
  });

  test.each([project, "workspaces/example"])(
    "retains the previous query database for unmask follow-ups in %s",
    async (context) => {
      const execute = executor({
        context,
        historicalDatabase: { database, project },
      });
      const result = await execute(
        "ask_unmask_method",
        { queryAccessMissing: true },
        "method"
      );
      expect(result.kind).toBe("tool_result");
      if (result.kind !== "tool_result") throw new Error("Expected a method");
      expect(JSON.parse(result.result)).toMatchObject({
        method: "just-in-time",
        project,
        database,
        needsScope: false,
      });
    }
  );

  test("does not reuse a historical database from another project", async () => {
    const result = await executor({
      historicalDatabase: { database, project: "projects/other" },
    })("ask_unmask_method", { queryAccessMissing: true }, "method");
    expect(result.kind).toBe("tool_result");
    if (result.kind !== "tool_result") throw new Error("Expected a method");
    expect(JSON.parse(result.result)).not.toHaveProperty("database");
    expect(resourceChoiceApi.validate).not.toHaveBeenCalled();
  });

  test("revalidates the historical database before continuing an unmask request", async () => {
    resourceChoiceApi.validate.mockResolvedValue([]);
    const result = await executor({
      historicalDatabase: { database, project },
    })("ask_unmask_method", { queryAccessMissing: true }, "method");
    expect(result).toMatchObject({
      kind: "tool_result",
      result: expect.stringContaining("unavailable in this project"),
    });
  });

  test("uses the current database instead of historical context", async () => {
    const result = await executor({
      referencedDatabase: database,
      historicalDatabase: {
        database: "instances/prod/databases/previous",
        project,
      },
    })("ask_unmask_method", { queryAccessMissing: true }, "method");
    expect(result.kind).toBe("tool_result");
    if (result.kind !== "tool_result") throw new Error("Expected a method");
    expect(JSON.parse(result.result)).toHaveProperty("database", database);
  });

  test.each([
    { project: "projects/other" },
    { project: "projects/-" },
    { project: 3 },
    { database: 3 },
    { queryAccessMissing: "true" },
    { forCurrentUser: "false" },
    { options: [{ value: "masking-exemption", label: "Injected" }] },
    { prompt: "When should it expire?" },
    { defaultValue: "just-in-time" },
  ])("rejects unsafe or model-owned arguments %j", async (args) => {
    const result = await executor()("ask_unmask_method", args, "method");
    expect(result).toMatchObject({
      kind: "tool_result",
      result: expect.stringMatching(/error/i),
    });
    expect(semanticApi.setup).not.toHaveBeenCalled();
  });

  test("does not replace a currently bound database", async () => {
    const result = await executor({ referencedDatabase: database })(
      "ask_unmask_method",
      { database: "instances/prod/databases/other" },
      "method"
    );
    expect(result).toMatchObject({
      kind: "tool_result",
      result: expect.stringMatching(/error/i),
    });
    expect(semanticApi.setup).not.toHaveBeenCalled();
  });

  test("never enables method selection in diagnostic chats", async () => {
    const capability = {
      kind: "diagnostic" as const,
      resource: {
        kind: "database" as const,
        name: database,
        project,
        label: "orders",
      },
    };
    expect(
      getToolDefinitions({ capability, maskingSections: ["exemption"] }).map(
        ({ name }) => name
      )
    ).not.toContain("ask_unmask_method");
    expect(
      await executor({ capability })("ask_unmask_method", {}, "method")
    ).toMatchObject({
      kind: "tool_result",
      result: expect.stringMatching(/diagnostic/i),
    });
    expect(semanticApi.setup).not.toHaveBeenCalled();
  });

  test("advertises only goal evidence, not model-created questions or options", () => {
    expect(
      getToolDefinitions({ maskingSections: ["exemption"] }).find(
        ({ name }) => name === "ask_unmask_method"
      )?.parametersSchema
    ).toEqual({
      type: "object",
      properties: {
        project: expect.objectContaining({ type: "string" }),
        database: expect.objectContaining({ type: "string" }),
        queryAccessMissing: expect.objectContaining({ type: "boolean" }),
        forCurrentUser: expect.objectContaining({ type: "boolean" }),
      },
      additionalProperties: false,
    });
  });
});

describe("JIT tools", () => {
  test.each(["projects/sample", "workspaces/example"])(
    "keeps a successful query's database through the unmask follow-up in %s",
    async (context) => {
      const actual =
        await vi.importActual<typeof import("../justInTime")>("../justInTime");
      jitApi.create.mockImplementationOnce(actual.createJustInTimeTools);
      const database = "instances/main/databases/orders";
      databaseApi.getDatabase.mockResolvedValue(
        create(DatabaseSchema$, {
          name: database,
          project: "projects/sample",
          state: State.ACTIVE,
        })
      );
      const message = {
        chatId: "chat",
        createdTs: 1,
      };
      const messages: AgentMessage[] = [
        {
          ...message,
          id: "query-question",
          role: "user",
          content: "Query orders",
          metadata: {
            resourceReference: {
              kind: "database",
              name: database,
              project: "projects/sample",
              label: "orders",
            },
          },
        },
        {
          ...message,
          id: "query-call",
          role: "assistant",
          toolCalls: [
            {
              id: "query",
              name: "call_api",
              arguments: JSON.stringify({
                operationId: "SQLService/Query",
                body: { name: database, statement: "SELECT * FROM people" },
              }),
            },
          ],
        },
        {
          ...message,
          id: "query-result",
          role: "tool",
          toolCallId: "query",
          content: JSON.stringify({ status: 200, response: { results: [] } }),
        },
        {
          ...message,
          id: "follow-up",
          role: "user",
          content: "How to access unmasked first_name?",
        },
      ];
      const execute = createToolExecutor({} as AppRouterInstance, {
        context,
        workspaceName: "workspaces/example",
        historicalDatabase: getHistoricalMaskingDatabase(messages, context),
      });
      const result = await execute("get_just_in_time_overview", {}, "overview");
      expect(result.kind).toBe("tool_result");
      if (result.kind !== "tool_result") throw new Error("Expected overview");
      expect(JSON.parse(result.result)).toMatchObject({
        project: "projects/sample",
        database,
      });
    }
  );

  test("offers typed overview and draft tools in normal chats", () => {
    const definitions = getToolDefinitions();
    expect(
      definitions.find(({ name }) => name === "prepare_access_grant_draft")
        ?.description
    ).toContain("A denied query alone is not opt-in");
    expect(definitions.map(({ name }) => name)).toEqual(
      expect.arrayContaining([
        "get_just_in_time_overview",
        "prepare_access_grant_draft",
      ])
    );
    expect(
      definitions.find(({ name }) => name === "prepare_access_grant_draft")
        ?.parametersSchema
    ).toMatchObject({
      required: ["project", "database", "statement", "unmask"],
      properties: { reason: { type: "string" } },
      additionalProperties: false,
    });
  });

  test("passes bound context to the JIT tools without navigation", async () => {
    const execute = createToolExecutor({} as AppRouterInstance, {
      context: "projects/sample",
      workspaceName: "workspaces/example",
      referencedDatabase: "instances/main/databases/app",
    });
    expect(jitApi.create).toHaveBeenCalledWith({
      projectName: "projects/sample",
      workspaceName: "workspaces/example",
      databaseName: "instances/main/databases/app",
    });
    const args = {
      project: "projects/sample",
      database: "instances/main/databases/app",
      statement: "SELECT email FROM people",
      reason: "Investigate a discrepancy.",
      unmask: true,
    };
    expect(await execute("get_just_in_time_overview", {}, "overview")).toEqual({
      kind: "tool_result",
      result: "jit_overview",
    });
    expect(await execute("prepare_access_grant_draft", args, "draft")).toEqual({
      kind: "tool_result",
      result: "jit_draft",
    });
    expect(jitApi.prepare).toHaveBeenCalledWith(args);
  });

  test("does not prepare an action after the selected chat changes during verification", async () => {
    let selected = true;
    jitApi.prepare.mockImplementationOnce(async () => {
      selected = false;
      return "jit_draft";
    });
    const execute = createToolExecutor({} as AppRouterInstance, {
      canUseCurrentPage: () => selected,
    });
    const result = await execute("prepare_access_grant_draft", {}, "draft");
    expect(result).toMatchObject({
      kind: "tool_result",
      result: expect.stringContaining("not selected"),
    });
  });

  test("prepares a selected chat's Access Grant draft without live page access", async () => {
    const execute = createToolExecutor({} as AppRouterInstance, {
      context: "projects/sample",
      workspaceName: "workspaces/example",
      canUseCurrentChat: () => true,
      canUseCurrentPage: () => false,
    });
    const args = {
      project: "projects/sample",
      database: "instances/main/databases/app",
      statement: "SELECT email FROM people",
      unmask: false,
    };
    expect(await execute("prepare_access_grant_draft", args, "draft")).toEqual({
      kind: "tool_result",
      result: "jit_draft",
    });
    expect(jitApi.prepare).toHaveBeenCalledExactlyOnceWith(args);
  });

  test.each([false, true])(
    "blocks an unselected chat's Access Grant draft even with page access=%s",
    async (pageAccess) => {
      const execute = createToolExecutor({} as AppRouterInstance, {
        canUseCurrentChat: () => false,
        canUseCurrentPage: () => pageAccess,
      });
      expect(
        await execute("prepare_access_grant_draft", {}, "draft")
      ).toMatchObject({
        kind: "tool_result",
        result: expect.stringContaining("not selected"),
      });
      expect(jitApi.prepare).not.toHaveBeenCalled();
    }
  );

  test("discards an Access Grant draft when chat scope changes during preparation", async () => {
    let current = true;
    jitApi.prepare.mockImplementationOnce(async () => {
      current = false;
      return "jit_draft";
    });
    const execute = createToolExecutor({} as AppRouterInstance, {
      canUseCurrentChat: () => current,
      canUseCurrentPage: () => false,
    });
    expect(
      await execute("prepare_access_grant_draft", {}, "draft")
    ).toMatchObject({
      kind: "tool_result",
      result: expect.stringContaining("not selected"),
    });
    expect(jitApi.prepare).toHaveBeenCalledOnce();
  });
});

import { checkPreparedApiPermission } from "./apiPermissionPreflight";
import { dispatchPreparedApiCall } from "./callApi";
import { createDatabaseCountTool } from "./databaseCount";
import { createDatabaseOverviewTool } from "./databaseOverview";
import { createDomActionTool } from "./domAction";
import { createIssueOverviewTool } from "./issueOverview";
import { createNavigateTool } from "./navigate";
import { createPageStateTool } from "./pageState";
import {
  createPendingApiCall,
  getPendingApiCallPreview,
  resolvePendingApiCall,
} from "./pendingApiCall";
import { createPlanOverviewTool } from "./planOverview";
import { createProjectGovernanceOverviewTool } from "./projectGovernanceOverview";
import { createProjectOpenIssuesTool } from "./projectOpenIssues";
import { createProjectOverviewTool } from "./projectOverview";
import { createProjectRecentActivityTool } from "./projectRecentActivity";
import { createWorkspaceAttentionTool } from "./workspaceAttention";
import { createWorkspaceOverviewTool } from "./workspaceOverview";
import { createWorkspaceRecentActivityTool } from "./workspaceRecentActivity";

test("builds semantic type choices from current settings rather than model options", async () => {
  const execute = createToolExecutor({} as AppRouterInstance, {
    workspaceName: "workspaces/example",
    userName: "users/member@example.com",
    chatId: "chat",
  });
  const result = await execute("ask_masking_semantic_type", {}, "choose-type");
  expect(result.kind).toBe("ask_user");
  if (result.kind !== "ask_user") return;
  expect(result.ask.options?.map((option) => option.value)).toEqual([
    "semantic-type:bb.email",
    "semantic-type:bb.phone",
    "semantic-type:bb.person_name",
    "semantic-type:bb.address",
    "semantic-type:bb.birth_date",
    "semantic-type:bb.national_id",
    "semantic-type:bb.credit_card",
    "semantic-type:bb.bank_account",
    "semantic-type:bb.ip_address",
    "semantic-type:bb.secret",
    "semantic-type:bb.sensitive",
    "action:create-semantic-type",
  ]);
  expect(result.ask.defaultValue).toBeUndefined();
  expect(
    (await execute("ask_masking_semantic_type", { options: [] }, "bad")).kind
  ).toBe("tool_result");
});

test("prepares semantic type drafts without exposing private algorithm fields", async () => {
  const execute = createToolExecutor({} as AppRouterInstance, {
    workspaceName: "workspaces/example",
    userName: "users/member@example.com",
    chatId: "chat",
  });
  const args = { title: "New type", algorithm: { kind: "md5-mask" } };
  expect(
    await execute("prepare_semantic_type_draft", args, "prepare-type")
  ).toEqual({
    kind: "tool_result",
    result: JSON.stringify({
      draftId: "semantic-draft-1",
      draft: {
        id: "new-type",
        title: "New type",
        algorithm: { kind: "md5-mask" },
      },
    }),
  });
  expect(semanticApi.prepare).toHaveBeenCalledWith(args, {
    workspaceName: "workspaces/example",
    userName: "users/member@example.com",
    chatId: "chat",
  });
});

describe("typed skill read failures", () => {
  test.each([
    ["prepare_masking_rule_draft", maskingDraftApi.prepare],
    ["prepare_masking_rule_drafts", maskingDraftApi.prepareMany],
    ["prepare_masking_exemption_draft", maskingDraftApi.prepareExemption],
    ["prepare_semantic_type_draft", semanticApi.prepare],
    ["ask_masking_semantic_type", semanticApi.setup],
    ["ask_masking_rule_scope", semanticApi.setup],
    ["ask_unmask_method", semanticApi.setup],
    ["ask_masking_exemption_scope", semanticApi.setup],
  ] as const)(
    "normalizes %s without exposing diagnostic prose",
    async (name, read) => {
      read.mockRejectedValueOnce(
        new ConnectError("private connection diagnostic", Code.Unavailable)
      );
      const execute = createToolExecutor({} as AppRouterInstance, {
        context: "projects/sample",
        workspaceName: "workspaces/example",
        userName: "users/member@example.com",
        chatId: "chat",
      });
      const result = await execute(
        name,
        name === "prepare_masking_exemption_draft"
          ? { project: "projects/sample" }
          : {},
        "read-failed"
      );
      expect(result.kind).toBe("tool_result");
      if (result.kind !== "tool_result")
        throw new Error("Expected tool result");
      expect(JSON.parse(result.result)).toMatchObject({
        apiError: { source: "connect", code: "unavailable" },
      });
      expect(JSON.parse(result.result)).not.toHaveProperty("status");
      expect(result.result).not.toContain("private connection diagnostic");
      expect(result.result).not.toContain("draftId");
    }
  );

  test("preserves explicit paid-feature evidence from semantic type settings", async () => {
    semanticApi.setting.mockRejectedValueOnce(
      new ConnectError(
        "feature FEATURE_DATA_CLASSIFICATION is a ENTERPRISE feature, please upgrade to access it",
        Code.PermissionDenied
      )
    );
    const execute = createToolExecutor({} as AppRouterInstance, {
      workspaceName: "workspaces/example",
      userName: "users/member@example.com",
      chatId: "chat",
    });
    const result = await execute(
      "ask_masking_semantic_type",
      {},
      "feature-denied"
    );
    expect(result.kind).toBe("tool_result");
    if (result.kind !== "tool_result") throw new Error("Expected tool result");
    expect(JSON.parse(result.result)).toMatchObject({
      apiRecovery: {
        kind: "feature-required",
        feature: "FEATURE_DATA_CLASSIFICATION",
        requiredPlan: "ENTERPRISE",
      },
    });
    expect(JSON.parse(result.result)).not.toHaveProperty("draftId");
  });

  test("preserves local validation rather than inventing API evidence", async () => {
    semanticApi.prepare.mockRejectedValueOnce(
      new Error("Choose an algorithm.")
    );
    const execute = createToolExecutor({} as AppRouterInstance, {
      workspaceName: "workspaces/example",
      userName: "users/member@example.com",
      chatId: "chat",
    });
    expect(await execute("prepare_semantic_type_draft", {}, "invalid")).toEqual(
      {
        kind: "tool_result",
        result: JSON.stringify({ error: "Choose an algorithm." }),
      }
    );
  });
});

test("blocks exemption scope choices when current operation permissions are denied", async () => {
  semanticApi.setup.mockResolvedValue({
    features: { masking: "available" },
    steps: [
      {
        id: "masking-exemptions",
        readAccess: { status: "allowed" },
        configure: {
          status: "denied",
          missingPermissions: ["bb.policies.updateMaskingExemptionPolicy"],
        },
      },
    ],
  });
  const execute = createToolExecutor({} as AppRouterInstance, {
    context: "projects/sample",
    workspaceName: "workspaces/example",
  });
  const result = await execute("ask_masking_exemption_scope", {}, "scope");
  expect(result).toEqual({
    kind: "tool_result",
    result: expect.stringContaining("bb.policies.updateMaskingExemptionPolicy"),
  });
});

beforeEach(() => {
  jitApi.create.mockReturnValue({
    overview: jitApi.overview,
    prepare: jitApi.prepare,
  });
  jitApi.overview.mockClear();
  jitApi.prepare.mockClear();
  useAppStore.setState({
    currentUser: { name: "users/member@example.com" } as ReturnType<
      typeof useAppStore.getState
    >["currentUser"],
    workspaceResourceName: () => "workspaces/example",
    subscription: create(SubscriptionSchema, {
      plan: PlanType.FREE,
      entitlements: {},
    }),
    policyMapByName: {},
    policyRequests: {},
  });
  const access = {
    status: "allowed",
    missingPermissions: [],
    requiredPermissions: [],
    scope: "workspaces/example",
  };
  semanticApi.setup.mockResolvedValue({
    features: { masking: "available" },
    scopeAccess: { project: access, databasePicker: access, projects: access },
    steps: ["semantic-types", "global-masking", "masking-exemptions"].map(
      (id) => ({ id, readAccess: access, configure: access })
    ),
  });
  semanticApi.setting.mockResolvedValue({
    value: { value: { case: "semanticType", value: { types: [] } } },
  });
  semanticApi.prepare.mockResolvedValue({
    draftId: "semantic-draft-1",
    draft: { id: "new-type", algorithm: { salt: "never-leak" } },
  });
  semanticApi.summary.mockReturnValue({
    id: "new-type",
    title: "New type",
    algorithm: { kind: "md5-mask" },
  });
  maskingOverviewApi.create.mockClear();
  resourceChoiceApi.validate.mockReset();
  vi.mocked(checkPreparedApiPermission).mockReset();
  vi.mocked(checkPreparedApiPermission).mockResolvedValue({ kind: "allowed" });
  projectApi.getProject.mockReset();
  vi.mocked(dispatchPreparedApiCall).mockClear();
  projectApi.getProject.mockResolvedValue({
    name: "projects/referenced",
    state: State.ACTIVE,
  });
  issueApi.getIssue.mockReset();
  issueApi.getIssue.mockResolvedValue(
    create(IssueSchema, {
      name: "projects/referenced/issues/12",
      title: "Change account table",
      type: Issue_Type.DATABASE_CHANGE,
      status: IssueStatus.OPEN,
      approvalStatus: ApprovalStatus.PENDING,
      approvalTemplate: create(ApprovalTemplateSchema, {
        flow: create(ApprovalFlowSchema, { roles: ["roles/PROJECT_OWNER"] }),
      }),
      plan: "projects/referenced/plans/12",
    })
  );
  databaseApi.getDatabase.mockReset();
  policyApi.getPolicy.mockReset();
  planApi.getPlan.mockReset();
  planApi.getPlan.mockResolvedValue({
    name: "projects/referenced/plans/12",
    state: State.ACTIVE,
  });
  databaseApi.getDatabase.mockResolvedValue({
    name: "instances/prod/databases/app",
    project: "projects/referenced",
    state: State.ACTIVE,
  });
  celApi.batchParse.mockReset();
});

const ident = (name: string): Expr =>
  create(ExprSchema, {
    exprKind: {
      case: "identExpr",
      value: create(Expr_IdentSchema, { name }),
    },
  });
const literal = (value: string): Expr =>
  create(ExprSchema, {
    exprKind: {
      case: "constExpr",
      value: create(ConstantSchema, {
        constantKind: { case: "stringValue", value },
      }),
    },
  });
const call = (fn: string, ...args: Expr[]): Expr =>
  create(ExprSchema, {
    exprKind: {
      case: "callExpr",
      value: create(Expr_CallSchema, { function: fn, args }),
    },
  });
const projectFilter = (project: string): Expr =>
  call("_==_", ident("project"), literal(project));

describe.each(["prepare_masking_rule_draft", "prepare_masking_rule_drafts"])(
  "%s project boundary",
  (toolName) => {
    const rule = (scope: Record<string, unknown>) => ({
      title: "Mask email",
      condition: 'resource.column_name == "email"',
      semanticType: "bb.default",
      scope,
    });
    const args = (scope: Record<string, unknown>) =>
      toolName === "prepare_masking_rule_drafts"
        ? { rules: [rule(scope), rule(scope)] }
        : rule(scope);
    const prepare =
      toolName === "prepare_masking_rule_drafts"
        ? maskingDraftApi.prepareMany
        : maskingDraftApi.prepare;

    beforeEach(() => {
      maskingDraftApi.prepare.mockClear();
      maskingDraftApi.prepareMany.mockClear();
    });

    test("returns structured target clarification without exposing a draft action", async () => {
      const evidence = {
        status: "no-current-match" as const,
        source: "synchronized-table-metadata" as const,
        checkedAt: "2026-11-17T00:00:00.000Z",
        database: "instances/prod/databases/app",
        target: { table: "staff", column: "invalid" },
        reason: "no-matching-table-metadata",
      };
      prepare.mockRejectedValueOnce(
        new MaskingRuleTargetClarificationError([evidence])
      );
      const execute = createToolExecutor({} as AppRouterInstance, {
        chatId: "chat-1",
        userName: "users/1",
        workspaceName: "workspaces/test",
        context: "projects/sample",
      });

      const result = await execute(
        toolName,
        args({ kind: "project", project: "projects/sample" }),
        "unmatched"
      );

      expect(result.kind).toBe("tool_result");
      if (result.kind !== "tool_result")
        throw new Error("Expected a tool result");
      const content = JSON.parse(result.result);
      expect(content).toMatchObject({
        needsClarification: true,
        targetEvidence: [evidence],
      });
      expect(content).not.toHaveProperty("draftId");
    });

    describe.each([
      {
        context: "workspaces/test",
        referencedProject: "projects/referenced",
      },
      { context: "projects/referenced", referencedProject: undefined },
      {
        context: "projects/other",
        referencedProject: "projects/referenced",
      },
      {
        context: "projects/referenced",
        referencedProject: "projects/invalid/issues/1",
      },
    ])("bound by $context and $referencedProject", (binding) => {
      test.each(["project", "database"])(
        "rejects a foreign %s scope before preparing any draft",
        async (kind) => {
          const execute = createToolExecutor({} as AppRouterInstance, {
            chatId: "chat-1",
            userName: "users/1",
            workspaceName: "workspaces/test",
            ...binding,
          });
          const result = await execute(
            toolName,
            args({
              kind,
              project: "projects/other",
              ...(kind === "database"
                ? { database: "instances/prod/databases/app" }
                : {}),
            }),
            "foreign-project"
          );
          expect(
            result.kind === "tool_result" && JSON.parse(result.result).error
          ).toMatch(/bound project/i);
          expect(prepare).not.toHaveBeenCalled();
        }
      );

      test.each([
        { kind: "workspace" },
        { kind: "project", project: "projects/referenced" },
        {
          kind: "database",
          project: "projects/referenced",
          database: "instances/prod/databases/app",
        },
      ])("allows a confirmed $kind scope", async (scope) => {
        const execute = createToolExecutor({} as AppRouterInstance, {
          chatId: "chat-1",
          userName: "users/1",
          workspaceName: "workspaces/test",
          ...binding,
        });
        const proposal = args(scope);
        const result = await execute(toolName, proposal, "permitted-project");
        expect(
          result.kind === "tool_result" && JSON.parse(result.result)
        ).toEqual(expect.objectContaining({ draftId: expect.any(String) }));
        expect(prepare).toHaveBeenCalledWith(
          proposal,
          {
            chatId: "chat-1",
            userName: "users/1",
            workspaceName: "workspaces/test",
          },
          { requireSourceMatch: true, source: undefined }
        );
      });
    });

    test.each(["project", "database"])(
      "allows an unbound workspace chat to choose a %s scope",
      async (kind) => {
        const execute = createToolExecutor({} as AppRouterInstance, {
          chatId: "chat-1",
          userName: "users/1",
          workspaceName: "workspaces/test",
          context: "workspaces/test",
        });
        const result = await execute(
          toolName,
          args({
            kind,
            project: "projects/chosen",
            ...(kind === "database"
              ? { database: "instances/prod/databases/app" }
              : {}),
          }),
          "choose-project"
        );
        expect(
          result.kind === "tool_result" && JSON.parse(result.result)
        ).toEqual(expect.objectContaining({ draftId: expect.any(String) }));
      }
    );
  }
);

test.each([0, 1])(
  "rejects a foreign project in batch entry %i before preparing the batch",
  async (foreignIndex) => {
    maskingDraftApi.prepareMany.mockClear();
    const execute = createToolExecutor({} as AppRouterInstance, {
      chatId: "chat-1",
      userName: "users/1",
      workspaceName: "workspaces/test",
      referencedProject: "projects/referenced",
    });
    const result = await execute(
      "prepare_masking_rule_drafts",
      {
        rules: [0, 1].map((index) => ({
          title: "Mask email",
          condition: 'resource.column_name == "email"',
          semanticType: "bb.default",
          scope: {
            kind: "project",
            project:
              index === foreignIndex ? "projects/other" : "projects/referenced",
          },
        })),
      },
      "mixed-batch"
    );
    expect(
      result.kind === "tool_result" && JSON.parse(result.result).error
    ).toMatch(/bound project/i);
    expect(maskingDraftApi.prepareMany).not.toHaveBeenCalled();
  }
);

describe("prepare_masking_exemption_draft target evidence", () => {
  const options = {
    chatId: "chat-1",
    userName: "users/1",
    workspaceName: "workspaces/test",
    context: "projects/sample",
    maskingSections: ["exemption"] as const,
  };
  const args = {
    project: options.context,
    scope: { kind: "database", database: "instances/prod/databases/app" },
    members: ["self"],
    condition:
      'resource.schema_name == "public" && resource.column_name == "invalid"',
    description: "Temporary access",
    expirationTimestamp: null,
  };
  const evidence = {
    status: "no-current-match" as const,
    source: "synchronized-table-metadata" as const,
    checkedAt: "2026-11-18T00:00:00.000Z",
    database: args.scope.database,
    target: { schema: "public", column: "invalid" },
    reason: "No exact target observed in synchronized table metadata.",
  };

  test("returns structured clarification with schema evidence and no draft action", async () => {
    maskingDraftApi.prepareExemption.mockRejectedValueOnce(
      new MaskingRuleTargetClarificationError([evidence])
    );
    const execute = createToolExecutor({} as AppRouterInstance, options);

    const result = await execute(
      "prepare_masking_exemption_draft",
      args,
      "missing"
    );

    expect(result.kind).toBe("tool_result");
    if (result.kind !== "tool_result") throw new Error("Expected tool result");
    const content = JSON.parse(result.result);
    expect(content).toMatchObject({
      needsClarification: true,
      targetEvidence: [evidence],
    });
    expect(content).not.toHaveProperty("draftId");
  });

  test("exposes a boolean future-target acknowledgment without changing required exemption fields", () => {
    const tool = getToolDefinitions(options).find(
      (tool) => tool.name === "prepare_masking_exemption_draft"
    );

    expect(tool?.parametersSchema).toMatchObject({
      properties: { allowUnmatchedTarget: { type: "boolean" } },
      required: [
        "project",
        "scope",
        "members",
        "condition",
        "description",
        "expirationTimestamp",
      ],
      additionalProperties: false,
    });
  });
});

describe("done tool", () => {
  test("offers SQL markers only in eligible turns and ignores invalid indexes before their quota", async () => {
    const options = { enableSqlEditorBlocks: true };
    const definition = getToolDefinitions(options).find(
      (tool) => tool.name === "done"
    );
    expect(definition?.parametersSchema).toMatchObject({
      properties: {
        actions: {
          maxItems: 8,
          items: {
            properties: {
              kind: { enum: expect.arrayContaining(["sql-editor-block"]) },
              blockIndex: { type: "integer", minimum: 0 },
            },
          },
        },
      },
    });
    const text = "```sql\r\n  SELECT 1;  \r\n```";
    const action = { kind: "sql-editor-block", blockIndex: 0 };
    const actions = [91, 92, 93, 94, 0].map((blockIndex) => ({
      ...action,
      blockIndex,
    }));
    const qualified = createToolExecutor({} as AppRouterInstance, options);
    const readOnly = createToolExecutor({} as AppRouterInstance, {
      ...options,
      runMode: "read-only",
    });
    await expect(
      qualified("done", { text, success: true, actions }, "done")
    ).resolves.toEqual({
      kind: "done",
      text,
      success: true,
      actions: [action],
    });
    await expect(
      readOnly("done", { text, success: true, actions }, "done")
    ).resolves.toEqual({
      kind: "done",
      text,
      success: true,
    });
  });

  test("identifies current unsaved existing-rule fields as review-only", async () => {
    const snapshot = {
      sessionId: "editor-existing",
      revision: "2",
      mode: "edit" as const,
      title: "Email",
      condition: 'resource.column_name == "email"',
      semanticType: "bb.default",
    };
    maskingDraftApi.snapshot.mockResolvedValueOnce(snapshot);
    const executor = createToolExecutor({} as AppRouterInstance, {
      chatId: "chat-1",
      userName: "users/1",
      workspaceName: "workspaces/test",
    });

    const result = await executor("get_masking_rule_draft", {}, "read-edit");
    expect(result.kind).toBe("tool_result");
    if (result.kind === "tool_result") {
      expect(JSON.parse(result.result)).toMatchObject({
        status: "unsaved",
        reviewOnly: true,
        draft: snapshot,
        explanation: expect.stringMatching(/existing.*review-only/i),
      });
      expect(JSON.parse(result.result)).not.toHaveProperty("draftId");
    }

    maskingDraftApi.prepare.mockRejectedValueOnce(
      new Error("Existing masking rule editors are review-only.")
    );
    const prepared = await executor(
      "prepare_masking_rule_draft",
      {},
      "prepare-edit"
    );
    expect(maskingDraftApi.prepare).toHaveBeenLastCalledWith(
      {},
      expect.anything(),
      { requireSourceMatch: true, source: snapshot }
    );
    expect(prepared.kind).toBe("tool_result");
    if (prepared.kind === "tool_result") {
      expect(JSON.parse(prepared.result)).toEqual({
        error: "Existing masking rule editors are review-only.",
      });
      expect(JSON.parse(prepared.result)).not.toHaveProperty("draftId");
    }
  });

  test("never returns an unsaved editor's MD5 salt to the model", async () => {
    const snapshot = {
      sessionId: "editor-md5",
      revision: "3",
      mode: "edit" as const,
      title: "Hash email",
      condition: 'resource.column_name == "email"',
      algorithm: create(AlgorithmSchema, {
        mask: { case: "md5Mask", value: { salt: "plaintext-salt" } },
      }),
    };
    maskingDraftApi.snapshot.mockResolvedValueOnce(snapshot);
    const executor = createToolExecutor({} as AppRouterInstance, {
      chatId: "chat-1",
      userName: "users/1",
      workspaceName: "workspaces/test",
    });

    const result = await executor("get_masking_rule_draft", {}, "read-md5");
    expect(result.kind).toBe("tool_result");
    if (result.kind === "tool_result") {
      expect(result.result).not.toContain("plaintext-salt");
      expect(JSON.parse(result.result).draft).toEqual({
        sessionId: "editor-md5",
        revision: "3",
        mode: "edit",
        title: "Hash email",
        condition: 'resource.column_name == "email"',
        algorithm: { kind: "md5-mask", saltConfigured: true },
      });
    }

    await executor("prepare_masking_rule_draft", {}, "prepare-md5");
    expect(maskingDraftApi.prepare).toHaveBeenLastCalledWith(
      {},
      expect.anything(),
      { requireSourceMatch: true, source: snapshot }
    );
  });

  test("anchors a refinement to the unsaved snapshot actually read by this run", async () => {
    const snapshot = {
      sessionId: "editor-1",
      revision: "2",
      title: "Email",
      condition: 'resource.column_name == "email"',
      semanticType: "bb.default",
      chatId: "chat-1",
    };
    maskingDraftApi.snapshot.mockResolvedValueOnce(snapshot);
    const executor = createToolExecutor({} as AppRouterInstance, {
      chatId: "chat-1",
      userName: "users/1",
      workspaceName: "workspaces/test",
    });
    await executor("get_masking_rule_draft", {}, "read");
    await executor("prepare_masking_rule_draft", {}, "prepare");
    expect(maskingDraftApi.prepare).toHaveBeenLastCalledWith(
      {},
      expect.anything(),
      { requireSourceMatch: true, source: snapshot }
    );
  });

  test.each(["prepare_masking_rule_drafts", "prepare_masking_exemption_draft"])(
    "prepares %s without writing policy in read-only chats",
    async (name) => {
      const options = {
        chatId: "chat-1",
        userName: "users/1",
        workspaceName: "workspaces/test",
        context: "projects/sample",
        runMode: "read-only" as const,
        maskingSections: ["rule", "exemption"] as const,
      };
      expect(
        getToolDefinitions(options).some((tool) => tool.name === name)
      ).toBe(true);
      const executor = createToolExecutor({} as AppRouterInstance, options);
      const args =
        name === "prepare_masking_rule_drafts"
          ? { rules: [{}, {}] }
          : {
              project: "projects/sample",
              members: ["self"],
              scope: { kind: "project" },
              condition: 'resource.column_name == "email"',
              description: "Temporary access",
              expirationTimestamp: null,
            };
      const result = await executor(name, args, "prepare");
      expect(result).toMatchObject({ kind: "tool_result" });
      expect(
        name === "prepare_masking_rule_drafts"
          ? maskingDraftApi.prepareMany
          : maskingDraftApi.prepareExemption
      ).toHaveBeenCalledWith(
        args,
        {
          chatId: options.chatId,
          userName: options.userName,
          workspaceName: options.workspaceName,
        },
        { requireSourceMatch: true, source: undefined }
      );
    }
  );

  test("rejects exemption proposals for a different bound project before preparing", async () => {
    const executor = createToolExecutor({} as AppRouterInstance, {
      chatId: "chat-1",
      userName: "users/1",
      workspaceName: "workspaces/test",
      context: "projects/sample",
    });
    const result = await executor(
      "prepare_masking_exemption_draft",
      { project: "projects/other" },
      "prepare"
    );
    expect(maskingDraftApi.prepareExemption).not.toHaveBeenCalled();
    expect(
      result.kind === "tool_result" && JSON.parse(result.result).error
    ).toMatch(/project/i);
  });

  test.each([
    "get_masking_exemption_draft",
    "prepare_masking_exemption_draft",
    "prepare_masking_rule_drafts",
  ])("does not inspect or prepare %s from a background chat", async (name) => {
    const executor = createToolExecutor({} as AppRouterInstance, {
      chatId: "chat-1",
      userName: "users/1",
      workspaceName: "workspaces/test",
      canUseCurrentPage: () => false,
    });
    const result = await executor(name, {}, "background");
    expect(
      result.kind === "tool_result" && JSON.parse(result.result).error
    ).toMatch(/not selected/i);
    expect(maskingDraftApi.exemptionSnapshot).not.toHaveBeenCalled();
    expect(maskingDraftApi.prepareExemption).not.toHaveBeenCalled();
    expect(maskingDraftApi.prepareMany).not.toHaveBeenCalled();
  });

  test("prepares a local masking draft with executor-owned identity", async () => {
    const executor = createToolExecutor({} as AppRouterInstance, {
      chatId: "chat-1",
      userName: "users/1",
      workspaceName: "workspaces/test",
      context: "projects/sample",
    });
    const args = {
      title: "Mask email",
      condition: 'resource.column_name == "email"',
      semanticType: "bb.default",
      scope: { kind: "workspace" },
    };
    const result = await executor("prepare_masking_rule_draft", args, "1");
    expect(result).toMatchObject({ kind: "tool_result" });
    expect(maskingDraftApi.prepare).toHaveBeenCalledWith(
      args,
      {
        chatId: "chat-1",
        userName: "users/1",
        workspaceName: "workspaces/test",
      },
      { requireSourceMatch: true, source: undefined }
    );
  });

  test("does not inspect another chat's unsaved masking editor", async () => {
    const executor = createToolExecutor({} as AppRouterInstance, {
      chatId: "chat-1",
      userName: "users/1",
      workspaceName: "workspaces/test",
      canUseCurrentPage: () => false,
    });
    const result = await executor("get_masking_rule_draft", {}, "1");
    expect(result.kind).toBe("tool_result");
    if (result.kind === "tool_result") {
      expect(JSON.parse(result.result)).toHaveProperty("error");
    }
    expect(maskingDraftApi.snapshot).not.toHaveBeenCalled();
  });

  test("requires an explicit task success value", async () => {
    const definition = getToolDefinitions().find(
      (tool) => tool.name === "done"
    );
    expect(definition?.parametersSchema).toMatchObject({
      required: ["text", "success", "actions"],
    });

    const executeTool = createToolExecutor({} as AppRouterInstance);
    await expect(
      executeTool("done", { text: "Finished" }, "tool-done")
    ).rejects.toThrow(/success/i);
    await expect(
      executeTool(
        "done",
        { text: "Could not finish", success: false },
        "tool-done"
      )
    ).resolves.toEqual({
      kind: "done",
      text: "Could not finish",
      success: false,
    });
  });
});

describe("masking overview tool", () => {
  const maskingPage = { kind: "global-masking" as const };

  test("is available after loading overview from ordinary chats and masking pages", () => {
    expect(
      getToolDefinitions().some((tool) => tool.name === "get_masking_overview")
    ).toBe(false);
    expect(
      getToolDefinitions({ maskingSections: ["overview"] }).some(
        (tool) => tool.name === "get_masking_overview"
      )
    ).toBe(true);
    expect(
      getToolDefinitions({ maskingPage, maskingSections: ["overview"] }).some(
        (tool) => tool.name === "get_masking_overview"
      )
    ).toBe(true);
  });

  test("can inspect captured masking scope while another chat is selected", async () => {
    const runOverview = vi.fn(async () => "masking_overview");
    maskingOverviewApi.create.mockReturnValue(runOverview);
    const executor = createToolExecutor({} as AppRouterInstance, {
      maskingPage,
      canUseCurrentPage: () => false,
    });
    const result = await executor("get_masking_overview", {}, "masking-1");

    expect(result.kind).toBe("tool_result");
    if (result.kind === "tool_result") {
      expect(result.result).toBe("masking_overview");
    }
    expect(runOverview).toHaveBeenCalledOnce();
  });

  test("supports an optional exact semantic type lookup without widening the default catalog", async () => {
    const definition = getToolDefinitions({
      maskingSections: ["overview"],
    }).find((tool) => tool.name === "get_masking_overview");
    expect(definition?.parametersSchema).toMatchObject({
      properties: {
        semanticTypeId: { type: "string", minLength: 1, maxLength: 500 },
      },
    });
    expect(definition?.parametersSchema.required ?? []).not.toContain(
      "semanticTypeId"
    );
    const runOverview = vi.fn(async () => "exact_semantic_type");
    maskingOverviewApi.create.mockReturnValue(runOverview);
    const executor = createToolExecutor({} as AppRouterInstance, {
      workspaceName: "workspaces/default",
    });
    await expect(
      executor(
        "get_masking_overview",
        { semanticTypeId: "custom-149" },
        "masking-exact"
      )
    ).resolves.toEqual({ kind: "tool_result", result: "exact_semantic_type" });
    expect(runOverview).toHaveBeenCalledWith({ semanticTypeId: "custom-149" });
  });

  test("runs the bounded snapshot for the selected masking page", async () => {
    const runOverview = vi.fn(async () => "masking_overview");
    maskingOverviewApi.create.mockReturnValue(runOverview);
    const executor = createToolExecutor({} as AppRouterInstance, {
      maskingPage,
      workspaceName: "workspaces/default",
      canUseCurrentPage: () => true,
    });

    await expect(
      executor("get_masking_overview", {}, "masking-2")
    ).resolves.toEqual({ kind: "tool_result", result: "masking_overview" });
    expect(maskingOverviewApi.create).toHaveBeenCalledWith({
      page: maskingPage,
      workspaceName: "workspaces/default",
      context: undefined,
      databaseName: undefined,
    });
    expect(runOverview).toHaveBeenCalledOnce();
  });

  test("binds masking guidance to the selected project rather than the live page", async () => {
    const runOverview = vi.fn(async () => "masking_overview");
    maskingOverviewApi.create.mockReturnValue(runOverview);
    const executor = createToolExecutor({} as AppRouterInstance, {
      context: "projects/original",
      referencedProject: "projects/referenced",
      workspaceName: "workspaces/default",
      maskingPage: { kind: "masking-exemption", project: "projects/original" },
    });

    await executor(
      "get_masking_overview",
      { project: "projects/referenced" },
      "masking-3"
    );
    expect(maskingOverviewApi.create).toHaveBeenCalledWith(
      expect.objectContaining({
        context: "projects/referenced",
      })
    );
    expect(runOverview).toHaveBeenCalledWith({
      project: "projects/referenced",
    });
  });
});

describe("diagnostic capability", () => {
  const capability = {
    kind: "diagnostic" as const,
    resource: {
      kind: "plan" as const,
      name: "projects/referenced/plans/12",
      project: "projects/referenced",
      label: "Selected Plan",
    },
  };

  test("advertises only diagnostic tools even after loading draft skills", () => {
    const tools = getToolDefinitions({
      capability,
      referencedProject: "projects/other",
      instanceName: "instances/primary",
      maskingSections: ["rule", "exemption", "semantic-type"],
    });
    expect(
      tools.map(({ name }) => name).sort((a, b) => a.localeCompare(b))
    ).toEqual([
      "ask_user",
      "call_api",
      "done",
      "get_database_overview",
      "get_issue_overview",
      "get_plan_overview",
      "get_project_governance_overview",
      "get_project_overview",
      "get_skill",
      "search_api",
    ]);
    expect(
      tools.find(({ name }) => name === "call_api")?.description
    ).toContain("projects/referenced");
    expect(
      tools.find(({ name }) => name === "call_api")?.description
    ).toContain("one-time approval");
  });

  test("advertises only Open and Continue answer actions without changing normal drafts", () => {
    const diagnostic = getToolDefinitions({ capability }).find(
      ({ name }) => name === "done"
    )!;
    const normal = getToolDefinitions().find(({ name }) => name === "done")!;
    expect(JSON.stringify(diagnostic)).not.toMatch(
      /draft-|draftId|prepared masking/i
    );
    expect(diagnostic.parametersSchema).toMatchObject({
      properties: {
        actions: {
          items: { properties: { kind: { enum: ["open", "continue"] } } },
        },
      },
    });
    expect(JSON.stringify(normal)).toContain("draft-plan");
    expect(JSON.stringify(normal)).toContain("draft-issue-comment");
  });

  test.each([
    [
      "RolloutService/GetTaskRunSession",
      {
        parent:
          "projects/referenced/plans/12/rollout/stages/prod/tasks/1/taskRuns/1",
      },
    ],
    [
      "RolloutService/BatchRunTasks",
      {
        parent: "projects/referenced/plans/12/rollout/stages/prod",
        tasks: ["projects/referenced/plans/12/rollout/stages/prod/tasks/1"],
      },
    ],
    [
      "RolloutService/CreateRollout",
      { parent: "projects/referenced/plans/12" },
    ],
    [
      "PlanService/UpdatePlan",
      {
        plan: {
          name: "projects/referenced/plans/12",
          title: "Corrected title",
        },
        updateMask: "title",
      },
    ],
  ])(
    "requests exact one-time approval for diagnostic %s",
    async (operationId, body) => {
      databaseApi.getDatabase.mockResolvedValue({
        name: "instances/primary/databases/app",
        project: "projects/referenced",
      });
      const executor = createToolExecutor({} as AppRouterInstance, {
        capability,
        chatId: "diagnostic",
        userName: "users/1",
      });
      const result = await executor(
        "call_api",
        { operationId, body },
        "protected"
      );
      expect(result.kind).toBe("ask_user");
      if (result.kind !== "ask_user" || !result.ask.apiPermission)
        throw new Error("Expected exact API permission");
      expect(result.ask.kind).toBe("confirm");
      const preview = getPendingApiCallPreview({
        actionId: result.ask.apiPermission.actionId,
        chatId: "diagnostic",
        toolCallId: "protected",
        userName: "users/1",
      });
      expect(preview?.operationId).toBe(
        operationId
          .replace("/", ".")
          .replace(/^(?!bytebase\.v1\.)/, "bytebase.v1.")
      );
      expect(JSON.parse(preview!.body)).toMatchObject(body);
      expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
      expect(checkPreparedApiPermission).toHaveBeenCalledOnce();
    }
  );

  test.each([
    ["SQLService/Query", { statement: "SELECT * FROM foreign_db.t" }],
    ["SQLService/Query", { statement: "UPDATE foreign_db.t SET id = 1" }],
    ["SQLService/Query", { statement: "SELECT 1" }],
    ["SQLService/Query", { statement: "SELECT 1", explain: true }],
    ["SQLService/Export", { statement: "SELECT * FROM foreign_db.t" }],
    [
      "SQLService/Export",
      { statement: "SELECT * FROM foreign_db.t", admin: true },
    ],
  ])(
    "rejects diagnostic SQL execution %s %j before requesting approval",
    async (operationId, sql) => {
      const name = "instances/primary/databases/app";
      databaseApi.getDatabase.mockResolvedValue({
        name,
        project: capability.resource.project,
      });
      const result = await createToolExecutor({} as AppRouterInstance, {
        capability,
        chatId: "diagnostic",
        userName: "users/1",
      })("call_api", { operationId, body: { name, ...sql } }, "sql");
      expect(result).toMatchObject({
        kind: "tool_result",
        result: expect.stringMatching(/diagnostic.*scope/i),
      });
      expect(checkPreparedApiPermission).not.toHaveBeenCalled();
      expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
    }
  );

  test.each(["Query", "Export"])(
    "rechecks diagnostic SQL scope for an already-created %s permission",
    async (method) => {
      const name = "instances/primary/databases/app";
      databaseApi.getDatabase.mockResolvedValue({
        name,
        project: capability.resource.project,
      });
      const identity = {
        chatId: "diagnostic-sql",
        userName: "users/1",
        toolCallId: "sql-permission",
      };
      const call = {
        operationId: `bytebase.v1.SQLService.${method}`,
        path: `/bytebase.v1.SQLService/${method}`,
        body: JSON.stringify({ name, statement: "SELECT * FROM foreign_db.t" }),
      };
      const { actionId } = createPendingApiCall({
        ...identity,
        call,
        capability,
      });
      expect(getPendingApiCallPreview({ ...identity, actionId })).toMatchObject(
        {
          operationId: call.operationId,
          body: call.body,
        }
      );
      const context = {
        ...identity,
        scopeKey: "scope",
        rootUserMessageId: "question",
        runId: "run",
        logicalActionId: actionId,
        isCurrent: () => true,
        beginAgentApiAttempt: vi.fn(),
        settleAgentApiAttempt: vi.fn(),
      };
      const result = await resolvePendingApiCall({
        ...identity,
        actionId,
        approved: true,
        capability,
        context,
      });
      expect(JSON.parse(result)).toMatchObject({
        error: expect.stringMatching(/outside this diagnostic scope/i),
        agentExecution: {
          result: "not-sent",
          effects: "none",
          reason: "preflight-rejected",
        },
      });
      expect(
        getPendingApiCallPreview({ ...identity, actionId })
      ).toBeUndefined();
      expect(checkPreparedApiPermission).not.toHaveBeenCalled();
      expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
    }
  );

  test.each([
    ["SettingService/GetSetting", { name: "settings/AI" }],
    ["ProjectService/SearchProjects", {}],
    [
      "PlanService/UpdatePlan",
      {
        plan: { name: "projects/other/plans/12", title: "Other" },
        updateMask: "title",
      },
    ],
  ])(
    "rejects unprovable or foreign diagnostic scope for %s before approval",
    async (operationId, body) => {
      const result = await createToolExecutor({} as AppRouterInstance, {
        capability,
        chatId: "diagnostic",
        userName: "users/1",
      })("call_api", { operationId, body }, "outside");
      expect(result).toMatchObject({
        kind: "tool_result",
        result: expect.stringMatching(
          /(?:diagnostic|project).*scope|outside.*project/i
        ),
      });
      expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
      expect(checkPreparedApiPermission).not.toHaveBeenCalled();
    }
  );

  test("rejects an unknown diagnostic operation without asking for approval", async () => {
    const result = await createToolExecutor({} as AppRouterInstance, {
      capability,
      chatId: "diagnostic",
      userName: "users/1",
    })(
      "call_api",
      {
        operationId: "UnknownService/Unknown",
        body: { name: capability.resource.name },
      },
      "unknown"
    );
    expect(result).toMatchObject({
      kind: "tool_result",
      result: expect.stringMatching(/unknown|not found/i),
    });
    expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
    expect(checkPreparedApiPermission).not.toHaveBeenCalled();
  });

  test.each(["plan", "issue", "database"] as const)(
    "approves exactly one API call without changing the bound %s",
    async (kind) => {
      const bound = {
        kind: "diagnostic" as const,
        resource: {
          kind,
          name:
            kind === "database"
              ? "instances/primary/databases/app"
              : `projects/referenced/${kind}s/12`,
          project: "projects/referenced",
          label: "Recorded problem",
        },
      };
      databaseApi.getDatabase.mockResolvedValue({
        name: "instances/primary/databases/app",
        project: "projects/referenced",
      });
      const identity = {
        chatId: "diagnostic",
        userName: "users/1",
        toolCallId: "diagnostic-write",
      };
      const result = await createToolExecutor({} as AppRouterInstance, {
        ...identity,
        capability: bound,
      })(
        "call_api",
        {
          operationId: "ProjectService/UpdateProject",
          body: {
            project: { name: "projects/referenced", title: "Corrected title" },
            updateMask: "title",
          },
        },
        identity.toolCallId
      );
      expect(result.kind).toBe("ask_user");
      if (result.kind !== "ask_user" || !result.ask.apiPermission)
        throw new Error("Expected API approval");
      expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
      const actionId = result.ask.apiPermission.actionId;
      const context = {
        ...identity,
        scopeKey: "scope",
        rootUserMessageId: "question",
        runId: "run",
        logicalActionId: actionId,
        isCurrent: () => true,
        beginAgentApiAttempt: vi.fn(),
        settleAgentApiAttempt: vi.fn(),
      };
      await expect(
        resolvePendingApiCall({
          ...identity,
          actionId,
          capability: bound,
          context,
          approved: true,
        })
      ).resolves.toBe("call_api");
      expect(dispatchPreparedApiCall).toHaveBeenCalledOnce();
      expect(dispatchPreparedApiCall).toHaveBeenCalledWith(
        expect.objectContaining({
          operationId: "bytebase.v1.ProjectService.UpdateProject",
          body: JSON.stringify({
            project: { name: "projects/referenced", title: "Corrected title" },
            updateMask: "title",
          }),
        }),
        expect.objectContaining({
          context,
          isScopeCurrent: expect.any(Function),
        })
      );
      expect(
        getPendingApiCallPreview({ ...identity, actionId })
      ).toBeUndefined();
      await expect(
        resolvePendingApiCall({
          ...identity,
          actionId,
          capability: bound,
          context,
          approved: true,
        })
      ).resolves.toContain("already used");
      expect(dispatchPreparedApiCall).toHaveBeenCalledOnce();
    }
  );

  test.each(["PlanService/GetPlan", "RolloutService/GetTaskRun"])(
    "allows scoped read %s and keeps the original project",
    async (operationId) => {
      const executor = createToolExecutor({} as AppRouterInstance, {
        capability,
        referencedProject: "projects/other",
        referencedPlan: "projects/other/plans/99",
        context: "projects/other",
      });
      const name =
        operationId === "PlanService/GetPlan"
          ? capability.resource.name
          : "projects/referenced/plans/12/rollout/stages/prod/tasks/1/taskRuns/1";
      await expect(
        executor("call_api", { operationId, body: { name } }, "read")
      ).resolves.toEqual({ kind: "tool_result", result: "call_api" });
      expect(dispatchPreparedApiCall).toHaveBeenCalledOnce();
      expect(projectApi.getProject).toHaveBeenCalledWith(
        expect.objectContaining({ name: "projects/referenced" }),
        expect.anything()
      );
    }
  );

  test("cannot substitute supplied project or a foreign API resource", async () => {
    const executor = createToolExecutor({} as AppRouterInstance, {
      capability,
      referencedProject: "projects/other",
      referencedPlan: "projects/other/plans/99",
    });
    const result = await executor(
      "call_api",
      {
        operationId: "PlanService/GetPlan",
        body: { name: "projects/other/plans/99" },
      },
      "foreign"
    );
    expect(result).toMatchObject({
      kind: "tool_result",
      result: expect.stringMatching(/outside.*referenced project/i),
    });
    expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
  });

  test.each(["workspaces/example", "instances/shared"])(
    "rejects a diagnostic database list under %s without a project constraint",
    async (parent) => {
      const executor = createToolExecutor({} as AppRouterInstance, {
        capability,
      });

      const result = await executor(
        "call_api",
        { operationId: "DatabaseService/ListDatabases", body: { parent } },
        "unscoped-list"
      );

      expect(result).toMatchObject({
        kind: "tool_result",
        result: expect.stringMatching(/outside.*referenced project/i),
      });
      expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
      expect(checkPreparedApiPermission).not.toHaveBeenCalled();
    }
  );

  test.each(["workspaces/example", "instances/shared"])(
    "allows a diagnostic database list under %s with a proven project filter",
    async (parent) => {
      celApi.batchParse.mockResolvedValue({
        expressions: [
          call(
            "_&&_",
            projectFilter("projects/referenced"),
            call("_==_", ident("name"), literal("app"))
          ),
        ],
      });
      const executor = createToolExecutor({} as AppRouterInstance, {
        capability,
      });

      await expect(
        executor(
          "call_api",
          {
            operationId: "DatabaseService/ListDatabases",
            body: {
              parent,
              filter: 'project == "projects/referenced" && name == "app"',
            },
          },
          "scoped-list"
        )
      ).resolves.toEqual({ kind: "tool_result", result: "call_api" });
      expect(dispatchPreparedApiCall).toHaveBeenCalledOnce();
      expect(celApi.batchParse).toHaveBeenCalledOnce();
    }
  );

  test("rejects a diagnostic database list with a project-escaping OR filter", async () => {
    celApi.batchParse.mockResolvedValue({
      expressions: [
        call(
          "_||_",
          projectFilter("projects/referenced"),
          projectFilter("projects/other")
        ),
      ],
    });
    const result = await createToolExecutor({} as AppRouterInstance, {
      capability,
    })(
      "call_api",
      {
        operationId: "DatabaseService/ListDatabases",
        body: {
          parent: "workspaces/example",
          filter:
            'project == "projects/referenced" || project == "projects/other"',
        },
      },
      "escaping-list"
    );

    expect(result).toMatchObject({
      kind: "tool_result",
      result: expect.stringMatching(/outside.*referenced project/i),
    });
    expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
  });

  test("rejects a diagnostic database list when its project filter cannot be verified", async () => {
    celApi.batchParse.mockRejectedValue(new Error("parser unavailable"));
    const result = await createToolExecutor({} as AppRouterInstance, {
      capability,
    })(
      "call_api",
      {
        operationId: "DatabaseService/ListDatabases",
        body: {
          parent: "instances/shared",
          filter: 'project == "projects/referenced"',
        },
      },
      "unverified-list"
    );

    expect(result).toMatchObject({
      kind: "tool_result",
      result: expect.stringMatching(/outside.*referenced project/i),
    });
    expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
  });

  test.each(["projects/referenced", "projects/referenced/instances/primary"])(
    "allows a diagnostic database list with project parent %s",
    async (parent) => {
      const executor = createToolExecutor({} as AppRouterInstance, {
        capability,
      });

      await expect(
        executor(
          "call_api",
          { operationId: "DatabaseService/ListDatabases", body: { parent } },
          "project-list"
        )
      ).resolves.toEqual({ kind: "tool_result", result: "call_api" });
      expect(dispatchPreparedApiCall).toHaveBeenCalledOnce();
      expect(celApi.batchParse).not.toHaveBeenCalled();
    }
  );

  test("preserves normal chats' workspace-wide database lists", async () => {
    const executor = createToolExecutor({} as AppRouterInstance, {
      referencedProject: "projects/referenced",
    });

    await expect(
      executor(
        "call_api",
        {
          operationId: "DatabaseService/ListDatabases",
          body: { parent: "workspaces/example" },
        },
        "normal-list"
      )
    ).resolves.toEqual({ kind: "tool_result", result: "call_api" });
    expect(dispatchPreparedApiCall).toHaveBeenCalledOnce();
  });

  test.each(["plan", "issue", "database"] as const)(
    "binds the selected %s overview to the original resource",
    async (kind) => {
      const resource = {
        ...capability.resource,
        kind,
        name:
          kind === "database"
            ? "instances/prod/databases/app"
            : `projects/referenced/${kind}s/12`,
      };
      const executor = createToolExecutor({} as AppRouterInstance, {
        capability: { kind: "diagnostic", resource },
        referencedProject: "projects/other",
        referencedPlan: "projects/other/plans/99",
        referencedIssue: "projects/other/issues/99",
        referencedDatabase: "instances/other/databases/other",
      });
      const tool = `get_${kind}_overview`;
      const parameter = `${kind}Name`;
      await expect(
        executor(tool, { [parameter]: `${resource.name}-other` }, "wrong")
      ).resolves.toMatchObject({
        kind: "tool_result",
        result: expect.stringMatching(/diagnostic/i),
      });
      await expect(
        executor(tool, { [parameter]: resource.name }, "original")
      ).resolves.toEqual({ kind: "tool_result", result: `${kind}_overview` });
    }
  );

  test.each([
    "navigate",
    "dom_action",
    "get_page_state",
    "get_instance_overview",
    "get_masking_rule_draft",
    "prepare_masking_rule_draft",
    "prepare_masking_exemption_draft",
    "prepare_semantic_type_draft",
    "prepare_access_grant_draft",
  ])("rejects forged diagnostic %s calls", async (name) => {
    const result = await createToolExecutor({} as AppRouterInstance, {
      capability,
      canUseCurrentChat: () => true,
    })(name, {}, "blocked");
    expect(result).toMatchObject({
      kind: "tool_result",
      result: expect.stringMatching(/diagnostic/i),
    });
  });

  test("fails closed for malformed supplied capability", async () => {
    const invalid = {
      ...capability,
      resource: { ...capability.resource, project: "projects/other" },
    };
    expect(
      getToolDefinitions({ capability: invalid }).map(({ name }) => name)
    ).toEqual(["ask_user", "done"]);
    const result = await createToolExecutor({} as AppRouterInstance, {
      capability: invalid,
    })(
      "call_api",
      {
        operationId: "PlanService/GetPlan",
        body: { name: capability.resource.name },
      },
      "invalid"
    );
    expect(result).toMatchObject({
      kind: "tool_result",
      result: expect.stringMatching(/diagnostic/i),
    });
    expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
  });
});

describe("agent tools referenced project", () => {
  const notSent = {
    version: 1,
    result: "not-sent",
    effects: "none",
    reason: "preflight-rejected",
  };
  test("scopes bounded project reads to the reference for one executor only", async () => {
    const referencedExecutor = createToolExecutor({} as AppRouterInstance, {
      context: "projects/original",
      referencedProject: "projects/referenced",
      runMode: "read-only",
    });

    await referencedExecutor("get_project_overview", {}, "tool-project");
    await referencedExecutor(
      "get_project_governance_overview",
      {},
      "tool-policy"
    );
    await referencedExecutor("get_project_open_issues", {}, "tool-issues");
    await referencedExecutor("get_project_recent_activity", {}, "tool-recent");
    await referencedExecutor(
      "get_issue_overview",
      { issueName: "projects/referenced/issues/123" },
      "tool-issue"
    );
    await referencedExecutor(
      "get_plan_overview",
      { planName: "projects/referenced/plans/123" },
      "tool-plan"
    );
    await referencedExecutor(
      "get_database_overview",
      { databaseName: "projects/referenced/instances/prod/databases/app" },
      "tool-database"
    );
    await referencedExecutor("get_database_count", {}, "tool-count");

    expect(projectApi.getProject).toHaveBeenCalledTimes(1);
    expect(projectApi.getProject).toHaveBeenCalledWith(
      expect.objectContaining({ name: "projects/referenced" }),
      expect.anything()
    );
    for (const factory of [
      createProjectOverviewTool,
      createProjectGovernanceOverviewTool,
      createProjectOpenIssuesTool,
      createProjectRecentActivityTool,
      createIssueOverviewTool,
      createPlanOverviewTool,
      createDatabaseOverviewTool,
    ]) {
      expect(factory).toHaveBeenCalledWith({
        projectName: "projects/referenced",
      });
    }
    expect(createDatabaseCountTool).toHaveBeenCalledWith({
      scopeName: "projects/referenced",
    });

    createToolExecutor({} as AppRouterInstance, {
      context: "projects/original",
    });
    expect(createProjectOverviewTool).toHaveBeenLastCalledWith({
      projectName: "projects/original",
    });
  });

  test("does not read stale or inaccessible referenced projects", async () => {
    projectApi.getProject.mockRejectedValue(new Error("not found"));
    const overview = vi.fn(async () => "must not run");
    vi.mocked(createProjectOverviewTool).mockReturnValueOnce(overview);
    const executor = createToolExecutor({} as AppRouterInstance, {
      context: "projects/original",
      referencedProject: "projects/referenced",
    });

    expect(await executor("get_project_overview", {}, "tool-project")).toEqual({
      kind: "tool_result",
      result: JSON.stringify({
        error:
          "The referenced project is unavailable or you do not have access.",
      }),
    });
    expect(
      await executor(
        "call_api",
        {
          operationId: "DatabaseService/ListDatabases",
          body: { parent: "projects/referenced" },
        },
        "tool-api"
      )
    ).toEqual({
      kind: "tool_result",
      result: JSON.stringify({
        error:
          "The referenced project is unavailable or you do not have access.",
        agentExecution: notSent,
      }),
    });
    expect(overview).not.toHaveBeenCalled();
    expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
  });

  test("does not count databases in an inaccessible referenced project", async () => {
    projectApi.getProject.mockRejectedValue(new Error("not found"));
    const count = vi.fn(async () => "must not run");
    vi.mocked(createDatabaseCountTool).mockReturnValueOnce(count);
    const executor = createToolExecutor({} as AppRouterInstance, {
      context: "workspaces/demo",
      referencedProject: "projects/referenced",
    });

    expect(await executor("get_database_count", {}, "tool-count")).toEqual({
      kind: "tool_result",
      result: JSON.stringify({
        error:
          "The referenced project is unavailable or you do not have access.",
      }),
    });
    expect(count).not.toHaveBeenCalled();
  });

  test("allows a selected Issue read when Issue access exists without Project access", async () => {
    projectApi.getProject.mockRejectedValue(new Error("permission denied"));
    const overview = vi.fn(async () => "issue_overview");
    vi.mocked(createIssueOverviewTool).mockReturnValueOnce(overview);
    const executor = createToolExecutor({} as AppRouterInstance, {
      context: "workspaces/demo",
      referencedProject: "projects/referenced",
      referencedIssue: "projects/referenced/issues/12",
    });

    expect(
      await executor(
        "get_issue_overview",
        { issueName: "projects/referenced/issues/12" },
        "tool-issue"
      )
    ).toEqual({ kind: "tool_result", result: "issue_overview" });
    expect(issueApi.getIssue).toHaveBeenCalledWith(
      expect.objectContaining({ name: "projects/referenced/issues/12" }),
      expect.anything()
    );
    expect(overview).toHaveBeenCalledWith({
      issueName: "projects/referenced/issues/12",
    });
  });

  test("allows an exact selected Plan read without Project access", async () => {
    projectApi.getProject.mockRejectedValue(new Error("permission denied"));
    const overview = vi.fn(async () => "plan_overview");
    vi.mocked(createPlanOverviewTool).mockReturnValueOnce(overview);
    const executor = createToolExecutor({} as AppRouterInstance, {
      context: "workspaces/demo",
      referencedProject: "projects/referenced",
      referencedPlan: "projects/referenced/plans/12",
    });

    expect(
      await executor(
        "get_plan_overview",
        { planName: "projects/referenced/plans/12" },
        "tool-plan"
      )
    ).toEqual({ kind: "tool_result", result: "plan_overview" });
    expect(overview).toHaveBeenCalledWith({
      planName: "projects/referenced/plans/12",
    });
    expect(planApi.getPlan).toHaveBeenCalledWith(
      expect.objectContaining({ name: "projects/referenced/plans/12" }),
      expect.anything()
    );

    expect(
      await executor(
        "call_api",
        {
          operationId: "PlanService/GetPlan",
          body: { name: "projects/referenced/plans/12" },
        },
        "tool-api"
      )
    ).toEqual({ kind: "tool_result", result: "call_api" });
    expect(dispatchPreparedApiCall).toHaveBeenCalledTimes(1);
  });

  test("selected Plan access cannot read other Plans or use project-wide APIs", async () => {
    projectApi.getProject.mockRejectedValue(new Error("permission denied"));
    const overview = vi.fn(async () => "must not run");
    vi.mocked(createPlanOverviewTool).mockReturnValueOnce(overview);
    const executor = createToolExecutor({} as AppRouterInstance, {
      referencedProject: "projects/referenced",
      referencedPlan: "projects/referenced/plans/12",
    });

    for (const [name, args] of [
      ["get_plan_overview", { planName: "projects/referenced/plans/other" }],
      ["get_project_overview", {}],
      [
        "call_api",
        {
          operationId: "PlanService/GetPlan",
          body: { name: "projects/referenced/plans/other" },
        },
      ],
      [
        "call_api",
        {
          operationId: "PlanService/UpdatePlan",
          body: { plan: { name: "projects/referenced/plans/12" } },
        },
      ],
      [
        "call_api",
        {
          operationId: "PlanService/ListPlans",
          body: { parent: "projects/referenced" },
        },
      ],
    ] as const) {
      expect(await executor(name, args, `tool-${name}`)).toEqual({
        kind: "tool_result",
        result: JSON.stringify({
          error:
            "The referenced project is unavailable or you do not have access.",
          ...(name === "call_api" && { agentExecution: notSent }),
        }),
      });
    }
    expect(overview).not.toHaveBeenCalled();
    expect(planApi.getPlan).not.toHaveBeenCalled();
    expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
  });

  test("does not accept a deleted or mismatched Plan as access proof", async () => {
    projectApi.getProject.mockRejectedValue(new Error("permission denied"));
    const overview = vi.fn(async () => "must not run");
    vi.mocked(createPlanOverviewTool).mockReturnValueOnce(overview);
    for (const plan of [
      { name: "projects/referenced/plans/12", state: State.DELETED },
      { name: "projects/referenced/plans/other", state: State.ACTIVE },
    ]) {
      planApi.getPlan.mockResolvedValueOnce(plan);
      const executor = createToolExecutor({} as AppRouterInstance, {
        referencedProject: "projects/referenced",
        referencedPlan: "projects/referenced/plans/12",
      });
      expect(
        await executor(
          "get_plan_overview",
          { planName: "projects/referenced/plans/12" },
          "tool-plan"
        )
      ).toEqual({
        kind: "tool_result",
        result: JSON.stringify({
          error:
            "The referenced project is unavailable or you do not have access.",
        }),
      });
    }
    expect(overview).not.toHaveBeenCalled();
  });

  test("allows a selected Issue decision to request permission without Project access", async () => {
    projectApi.getProject.mockRejectedValue(new Error("permission denied"));
    const executor = createToolExecutor({} as AppRouterInstance, {
      chatId: "chat-issue",
      userName: "users/me@example.com",
      context: "workspaces/demo",
      referencedProject: "projects/referenced",
      referencedIssue: "projects/referenced/issues/12",
    });

    const result = await executor(
      "call_api",
      {
        operationId: "IssueService/ApproveIssue",
        body: { name: "projects/referenced/issues/12" },
      },
      "tool-approve"
    );

    expect(result).toMatchObject({
      kind: "ask_user",
      ask: {
        apiPermission: {
          operationId: "bytebase.v1.IssueService.ApproveIssue",
        },
      },
    });
    expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
  });

  test("does not use Issue access for other project or database tools", async () => {
    projectApi.getProject.mockRejectedValue(new Error("permission denied"));
    const projectOverview = vi.fn(async () => "must not run");
    const databaseOverview = vi.fn(async () => "must not run");
    vi.mocked(createProjectOverviewTool).mockReturnValueOnce(projectOverview);
    vi.mocked(createDatabaseOverviewTool).mockReturnValueOnce(databaseOverview);
    const executor = createToolExecutor({} as AppRouterInstance, {
      referencedProject: "projects/referenced",
      referencedIssue: "projects/referenced/issues/12",
    });

    for (const [name, args] of [
      ["get_project_overview", {}],
      [
        "get_database_overview",
        { databaseName: "instances/prod/databases/app" },
      ],
    ] as const) {
      const result = await executor(name, args, `tool-${name}`);
      expect(result).toEqual({
        kind: "tool_result",
        result: JSON.stringify({
          error:
            "The referenced project is unavailable or you do not have access.",
        }),
      });
    }
    expect(projectOverview).not.toHaveBeenCalled();
    expect(databaseOverview).not.toHaveBeenCalled();
    expect(issueApi.getIssue).not.toHaveBeenCalled();
  });

  test("does not use Issue access for a database-reference turn", async () => {
    projectApi.getProject.mockRejectedValue(new Error("permission denied"));
    databaseApi.getDatabase.mockRejectedValue(new Error("permission denied"));
    const executor = createToolExecutor({} as AppRouterInstance, {
      referencedProject: "projects/referenced",
      referencedDatabase: "instances/prod/databases/app",
      referencedIssue: "projects/referenced/issues/12",
    });

    const result = await executor(
      "get_database_count",
      { scope: "referenced-instance" },
      "tool-count"
    );

    expect(result).toEqual({
      kind: "tool_result",
      result: JSON.stringify({
        error:
          "The referenced project is unavailable or you do not have access.",
      }),
    });
    expect(issueApi.getIssue).not.toHaveBeenCalled();
  });

  test("uses selected Database access without requiring Project get access", async () => {
    projectApi.getProject.mockRejectedValue(new Error("permission denied"));
    const databaseOverview = vi.fn(async () => "database_overview");
    const databaseCount = vi.fn(async () => "database_count");
    vi.mocked(createDatabaseOverviewTool).mockReturnValueOnce(databaseOverview);
    vi.mocked(createDatabaseCountTool).mockReturnValueOnce(databaseCount);
    const executor = createToolExecutor({} as AppRouterInstance, {
      referencedProject: "projects/referenced",
      referencedDatabase: "instances/prod/databases/app",
    });

    expect(
      await executor(
        "get_database_overview",
        { databaseName: "instances/prod/databases/app" },
        "tool-overview"
      )
    ).toEqual({ kind: "tool_result", result: "database_overview" });
    expect(
      await executor(
        "get_database_count",
        { scope: "referenced-instance" },
        "tool-count"
      )
    ).toEqual({ kind: "tool_result", result: "database_count" });
    expect(
      await executor(
        "call_api",
        {
          operationId: "DatabaseService/ListDatabases",
          body: { parent: "projects/referenced" },
        },
        "tool-api"
      )
    ).toEqual({ kind: "tool_result", result: "call_api" });
    expect(databaseApi.getDatabase).toHaveBeenCalledTimes(1);
    expect(databaseOverview).toHaveBeenCalledWith({
      databaseName: "instances/prod/databases/app",
    });
    expect(databaseCount).toHaveBeenCalledWith({
      scope: "referenced-instance",
    });
    expect(projectApi.getProject).not.toHaveBeenCalled();
    expect(dispatchPreparedApiCall).toHaveBeenCalledTimes(1);
  });

  test("does not use selected Database access for another project tool", async () => {
    projectApi.getProject.mockRejectedValue(new Error("permission denied"));
    const projectOverview = vi.fn(async () => "must not run");
    vi.mocked(createProjectOverviewTool).mockReturnValueOnce(projectOverview);
    const executor = createToolExecutor({} as AppRouterInstance, {
      referencedProject: "projects/referenced",
      referencedDatabase: "instances/prod/databases/app",
    });

    expect(await executor("get_project_overview", {}, "tool-project")).toEqual({
      kind: "tool_result",
      result: JSON.stringify({
        error:
          "The referenced project is unavailable or you do not have access.",
      }),
    });
    expect(projectOverview).not.toHaveBeenCalled();
    expect(databaseApi.getDatabase).not.toHaveBeenCalled();
  });

  test("does not accept a Database from another project as access proof", async () => {
    projectApi.getProject.mockRejectedValue(new Error("permission denied"));
    databaseApi.getDatabase.mockResolvedValue({
      name: "instances/prod/databases/app",
      project: "projects/other",
      state: State.ACTIVE,
    });
    const databaseOverview = vi.fn(async () => "must not run");
    vi.mocked(createDatabaseOverviewTool).mockReturnValueOnce(databaseOverview);
    const executor = createToolExecutor({} as AppRouterInstance, {
      referencedProject: "projects/referenced",
      referencedDatabase: "instances/prod/databases/app",
    });

    expect(
      await executor(
        "get_database_overview",
        { databaseName: "instances/prod/databases/app" },
        "tool-overview"
      )
    ).toEqual({
      kind: "tool_result",
      result: JSON.stringify({
        error:
          "The referenced project is unavailable or you do not have access.",
      }),
    });
    expect(databaseOverview).not.toHaveBeenCalled();
  });

  test("does not use selected Database access for another Database", async () => {
    projectApi.getProject.mockRejectedValue(new Error("permission denied"));
    const databaseOverview = vi.fn(async () => "must not run");
    vi.mocked(createDatabaseOverviewTool).mockReturnValueOnce(databaseOverview);
    const executor = createToolExecutor({} as AppRouterInstance, {
      referencedProject: "projects/referenced",
      referencedDatabase: "instances/prod/databases/app",
    });

    expect(
      await executor(
        "get_database_overview",
        { databaseName: "instances/prod/databases/other" },
        "tool-overview"
      )
    ).toEqual({
      kind: "tool_result",
      result: JSON.stringify({
        error:
          "The referenced project is unavailable or you do not have access.",
      }),
    });
    expect(databaseOverview).not.toHaveBeenCalled();
    expect(databaseApi.getDatabase).not.toHaveBeenCalled();
  });

  test("does not authorize another project through a mismatched Issue reference", async () => {
    projectApi.getProject.mockRejectedValue(new Error("permission denied"));
    const executor = createToolExecutor({} as AppRouterInstance, {
      referencedProject: "projects/referenced",
      referencedIssue: "projects/other/issues/12",
    });

    const result = await executor(
      "call_api",
      {
        operationId: "IssueService/GetIssue",
        body: { name: "projects/other/issues/12" },
      },
      "tool-other-issue"
    );

    expect(result).toEqual({
      kind: "tool_result",
      result: JSON.stringify({
        error:
          "The referenced project is unavailable or you do not have access.",
        agentExecution: notSent,
      }),
    });
    expect(issueApi.getIssue).not.toHaveBeenCalled();
    expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
  });

  test("does not call an API for another project even when the selected Project is accessible", async () => {
    const executor = createToolExecutor({} as AppRouterInstance, {
      referencedProject: "projects/referenced",
    });

    const result = await executor(
      "call_api",
      {
        operationId: "IssueService/GetIssue",
        body: { name: "projects/other/issues/34" },
      },
      "tool-other-issue"
    );

    expect(result.kind).toBe("tool_result");
    if (result.kind === "tool_result") {
      expect(JSON.parse(result.result).error).toMatch(/referenced project/i);
    }
    expect(projectApi.getProject).toHaveBeenCalledTimes(1);
    expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
  });

  test("does not let selected Database access bypass the API target scope", async () => {
    projectApi.getProject.mockRejectedValue(new Error("permission denied"));
    const executor = createToolExecutor({} as AppRouterInstance, {
      referencedProject: "projects/referenced",
      referencedDatabase: "instances/prod/databases/app",
    });

    const result = await executor(
      "call_api",
      {
        operationId: "IssueService/GetIssue",
        body: { name: "projects/other/issues/34" },
      },
      "tool-other-issue"
    );

    expect(result.kind).toBe("tool_result");
    if (result.kind === "tool_result") {
      expect(JSON.parse(result.result).error).toMatch(/referenced project/i);
    }
    expect(databaseApi.getDatabase).toHaveBeenCalledTimes(1);
    expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
  });

  test("scopes batch Issue status updates by Issue names, not an ignored parent", async () => {
    const executor = createToolExecutor({} as AppRouterInstance, {
      chatId: "chat-issue",
      userName: "users/me@example.com",
      referencedProject: "projects/referenced",
    });

    const result = await executor(
      "call_api",
      {
        operationId: "IssueService/BatchUpdateIssuesStatus",
        body: {
          parent: "projects/other",
          issues: ["projects/referenced/issues/12"],
          status: "OPEN",
        },
      },
      "tool-update-status"
    );

    expect(result).toMatchObject({
      kind: "ask_user",
      ask: {
        apiPermission: {
          operationId: "bytebase.v1.IssueService.BatchUpdateIssuesStatus",
        },
      },
    });
  });

  test("rejects a batch Issue status update targeting another Project", async () => {
    const executor = createToolExecutor({} as AppRouterInstance, {
      chatId: "chat-issue",
      userName: "users/me@example.com",
      referencedProject: "projects/referenced",
    });

    const result = await executor(
      "call_api",
      {
        operationId: "IssueService/BatchUpdateIssuesStatus",
        body: {
          parent: "projects/referenced",
          issues: ["projects/other/issues/34"],
          status: "OPEN",
        },
      },
      "tool-other-status"
    );

    expect(result.kind).toBe("tool_result");
    if (result.kind === "tool_result") {
      expect(JSON.parse(result.result).error).toMatch(/referenced project/i);
    }
    expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
  });

  test("does not run a cross-project database search for a selected Project", async () => {
    const executor = createToolExecutor({} as AppRouterInstance, {
      referencedProject: "projects/referenced",
    });

    const result = await executor(
      "call_api",
      {
        operationId: "DatabaseService/SearchDatabases",
        body: { pageSize: 25 },
      },
      "tool-search-databases"
    );

    expect(result.kind).toBe("tool_result");
    if (result.kind === "tool_result") {
      expect(JSON.parse(result.result).error).toMatch(/referenced project/i);
    }
    expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
  });

  test("allows a database search constrained to the selected Project", async () => {
    celApi.batchParse.mockResolvedValue({
      expressions: [
        call(
          "_&&_",
          projectFilter("projects/referenced"),
          call("_==_", ident("engine"), literal("MYSQL"))
        ),
      ],
    });
    const executor = createToolExecutor({} as AppRouterInstance, {
      referencedProject: "projects/referenced",
    });

    expect(
      await executor(
        "call_api",
        {
          operationId: "DatabaseService/SearchDatabases",
          body: {
            filter: 'project == "projects/referenced" && engine == "MYSQL"',
          },
        },
        "tool-project-search"
      )
    ).toEqual({ kind: "tool_result", result: "call_api" });
    expect(celApi.batchParse).toHaveBeenCalledTimes(1);
    expect(dispatchPreparedApiCall).toHaveBeenCalledTimes(1);
  });

  test("does not accept a database search whose filter can include another Project", async () => {
    celApi.batchParse.mockResolvedValue({
      expressions: [
        call(
          "_||_",
          projectFilter("projects/referenced"),
          projectFilter("projects/other")
        ),
      ],
    });
    const executor = createToolExecutor({} as AppRouterInstance, {
      referencedProject: "projects/referenced",
    });

    const result = await executor(
      "call_api",
      {
        operationId: "DatabaseService/SearchDatabases",
        body: {
          filter:
            'project == "projects/referenced" || project == "projects/other"',
        },
      },
      "tool-other-search"
    );

    expect(result.kind).toBe("tool_result");
    if (result.kind === "tool_result") {
      expect(JSON.parse(result.result).error).toMatch(/referenced project/i);
    }
    expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
  });

  test("does not run a database search when its project filter cannot be verified", async () => {
    celApi.batchParse.mockRejectedValue(new Error("parser unavailable"));
    const executor = createToolExecutor({} as AppRouterInstance, {
      referencedProject: "projects/referenced",
    });

    const result = await executor(
      "call_api",
      {
        operationId: "DatabaseService/SearchDatabases",
        body: { filter: 'project == "projects/referenced"' },
      },
      "tool-unverified-search"
    );

    expect(result.kind).toBe("tool_result");
    if (result.kind === "tool_result") {
      expect(JSON.parse(result.result).error).toMatch(/referenced project/i);
    }
    expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
  });

  test("does not call a database API for a database in another Project", async () => {
    databaseApi.getDatabase.mockResolvedValue({
      name: "instances/prod/databases/app",
      project: "projects/other",
      state: State.ACTIVE,
    });
    const executor = createToolExecutor({} as AppRouterInstance, {
      referencedProject: "projects/referenced",
    });

    const result = await executor(
      "call_api",
      {
        operationId: "SQLService/Query",
        body: {
          name: "instances/prod/databases/app",
          statement: "SELECT 1",
        },
      },
      "tool-other-database"
    );

    expect(result.kind).toBe("tool_result");
    if (result.kind === "tool_result") {
      expect(JSON.parse(result.result).error).toMatch(/referenced project/i);
    }
    expect(databaseApi.getDatabase).toHaveBeenCalledTimes(1);
    expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
  });

  test("does not use selected Issue access for an unrelated API target", async () => {
    projectApi.getProject.mockRejectedValue(new Error("permission denied"));
    const executor = createToolExecutor({} as AppRouterInstance, {
      referencedProject: "projects/referenced",
      referencedIssue: "projects/referenced/issues/12",
    });

    const result = await executor(
      "call_api",
      {
        operationId: "IssueService/GetIssue",
        body: { name: "projects/other/issues/34" },
      },
      "tool-other-issue"
    );

    expect(result).toEqual({
      kind: "tool_result",
      result: JSON.stringify({
        error:
          "The referenced project is unavailable or you do not have access.",
        agentExecution: notSent,
      }),
    });
    expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
  });

  test("does not accept a different Issue from GetIssue as access proof", async () => {
    projectApi.getProject.mockRejectedValue(new Error("permission denied"));
    issueApi.getIssue.mockResolvedValue({
      name: "projects/referenced/issues/13",
    });
    const executor = createToolExecutor({} as AppRouterInstance, {
      referencedProject: "projects/referenced",
      referencedIssue: "projects/referenced/issues/12",
    });

    const result = await executor(
      "get_issue_overview",
      { issueName: "projects/referenced/issues/12" },
      "tool-issue"
    );

    expect(result).toEqual({
      kind: "tool_result",
      result: JSON.stringify({
        error:
          "The referenced project is unavailable or you do not have access.",
      }),
    });
  });

  test("allows a comment on the selected Issue without Project read access", async () => {
    projectApi.getProject.mockRejectedValue(new Error("permission denied"));
    const executor = createToolExecutor({} as AppRouterInstance, {
      chatId: "chat-issue",
      userName: "users/me@example.com",
      referencedProject: "projects/referenced",
      referencedIssue: "projects/referenced/issues/12",
    });

    const result = await executor(
      "call_api",
      {
        operationId: "IssueService/CreateIssueComment",
        body: {
          parent: "projects/referenced/issues/12",
          issueComment: { comment: "Looks ready." },
        },
      },
      "tool-comment"
    );

    expect(result).toMatchObject({
      kind: "ask_user",
      ask: {
        apiPermission: {
          operationId: "bytebase.v1.IssueService.CreateIssueComment",
        },
      },
    });
    expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
  });

  test("passes only the current database reference to the instance count tool", async () => {
    const count = vi.fn(async () => "instance_count");
    vi.mocked(createDatabaseCountTool).mockReturnValueOnce(count);
    const executor = createToolExecutor({} as AppRouterInstance, {
      context: "projects/original",
      referencedProject: "projects/referenced",
      referencedDatabase: "instances/shared/databases/selected",
      runMode: "read-only",
    });

    await expect(
      executor(
        "get_database_count",
        { scope: "referenced-instance" },
        "tool-instance-count"
      )
    ).resolves.toEqual({ kind: "tool_result", result: "instance_count" });
    expect(createDatabaseCountTool).toHaveBeenCalledWith({
      scopeName: "projects/referenced",
      referencedProject: "projects/referenced",
      referencedDatabase: "instances/shared/databases/selected",
    });
    expect(count).toHaveBeenCalledWith({ scope: "referenced-instance" });
    expect(projectApi.getProject).toHaveBeenCalledWith(
      expect.objectContaining({ name: "projects/referenced" }),
      expect.anything()
    );
  });

  test("does not read a soft-deleted referenced project", async () => {
    projectApi.getProject.mockResolvedValue({
      name: "projects/referenced",
      state: State.DELETED,
    });
    const overview = vi.fn(async () => "must not run");
    vi.mocked(createProjectOverviewTool).mockReturnValueOnce(overview);
    const executor = createToolExecutor({} as AppRouterInstance, {
      context: "projects/original",
      referencedProject: "projects/referenced",
    });

    const result = await executor("get_project_overview", {}, "tool-project");

    expect(result).toMatchObject({ kind: "tool_result" });
    expect(
      JSON.parse(result.kind === "tool_result" ? result.result : "{}")
    ).toHaveProperty("error");
    expect(overview).not.toHaveBeenCalled();
  });

  test("reference turns can discover and call APIs without page actions", async () => {
    const definitions = getToolDefinitions({
      referencedProject: "projects/referenced",
    });
    expect(definitions.map((tool) => tool.name)).toEqual(
      expect.arrayContaining(["search_api", "call_api"])
    );
    expect(definitions.map((tool) => tool.name)).not.toEqual(
      expect.arrayContaining(["navigate", "dom_action"])
    );
    const executor = createToolExecutor({} as AppRouterInstance, {
      context: "projects/original",
      referencedProject: "projects/referenced",
    });

    expect(
      await executor("search_api", { query: "list databases" }, "tool-search")
    ).toEqual({
      kind: "tool_result",
      result: "search_api",
    });
    expect(
      await executor(
        "call_api",
        {
          operationId: "DatabaseService/ListDatabases",
          body: { parent: "projects/referenced", pageSize: 25 },
        },
        "tool-read"
      )
    ).toEqual({
      kind: "tool_result",
      result: "call_api",
    });
    expect(dispatchPreparedApiCall).toHaveBeenCalledTimes(1);
    expect(dispatchPreparedApiCall).toHaveBeenCalledWith(
      expect.objectContaining({
        operationId: "bytebase.v1.DatabaseService.ListDatabases",
        body: JSON.stringify({ parent: "projects/referenced", pageSize: 25 }),
      })
    );

    for (const name of ["navigate", "dom_action"]) {
      const result = await executor(name, {}, `tool-${name}`);
      expect(result.kind).toBe("tool_result");
      if (result.kind === "tool_result") {
        expect(JSON.parse(result.result)).toHaveProperty("error");
      }
    }
  });

  test("asks before a referenced-project write API request", async () => {
    const executor = createToolExecutor({} as AppRouterInstance, {
      chatId: "chat-1",
      userName: "users/me@example.com",
      context: "projects/original",
      referencedProject: "projects/referenced",
      runMode: "read-only",
    });
    const args = {
      operationId: "ProjectService/UpdateProject",
      body: {
        project: {
          name: "projects/referenced",
          title: "Renamed project",
        },
        updateMask: { paths: ["title"] },
      },
    };

    expect(await executor("call_api", args, "tool-api")).toMatchObject({
      kind: "ask_user",
      ask: {
        kind: "confirm",
        toolCallId: "tool-api",
        apiPermission: {
          operationId: "bytebase.v1.ProjectService.UpdateProject",
        },
      },
    });
    expect(projectApi.getProject).toHaveBeenCalledTimes(1);
    expect(projectApi.getProject).toHaveBeenCalledWith(
      expect.objectContaining({ name: "projects/referenced" }),
      expect.anything()
    );
    expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
  });

  test("refuses an IAM-denied write before requesting user confirmation", async () => {
    vi.mocked(checkPreparedApiPermission).mockResolvedValue({
      kind: "denied",
      result: JSON.stringify({
        status: 403,
        error:
          "Not called: bb.projects.update is not granted on projects/referenced.",
        response: { requiredPermissions: ["bb.projects.update"] },
      }),
    });
    const executor = createToolExecutor({} as AppRouterInstance, {
      chatId: "chat-1",
      userName: "users/me@example.com",
      context: "projects/referenced",
    });
    const result = await executor(
      "call_api",
      {
        operationId: "ProjectService/UpdateProject",
        body: {
          project: { name: "projects/referenced", title: "Changed" },
          updateMask: "title",
        },
      },
      "tool-denied"
    );
    expect(result).toMatchObject({
      kind: "tool_result",
      result: expect.stringContaining("Not called: bb.projects.update"),
    });
    if (result.kind !== "tool_result") throw new Error("Expected a denial");
    const denial = JSON.parse(result.result);
    expect(denial).toMatchObject({
      preflightStatus: 403,
      preflight: { requiredPermissions: ["bb.projects.update"] },
      agentExecution: {
        result: "not-sent",
        effects: "none",
        reason: "preflight-rejected",
      },
    });
    expect(denial).not.toHaveProperty("status");
    expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
  });

  test("refuses an IAM-denied read without calling the target API", async () => {
    vi.mocked(checkPreparedApiPermission).mockResolvedValue({
      kind: "denied",
      result: JSON.stringify({
        status: 403,
        error: "Not called: bb.projects.get is not granted.",
      }),
    });
    const executor = createToolExecutor({} as AppRouterInstance, {
      context: "projects/referenced",
    });
    const result = await executor(
      "call_api",
      {
        operationId: "ProjectService/GetProject",
        body: { name: "projects/referenced" },
      },
      "tool-denied-read"
    );
    expect(result).toMatchObject({
      kind: "tool_result",
      result: expect.stringContaining("Not called: bb.projects.get"),
    });
    expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
  });

  test("previews the selected Issue approval and potential rollout in permission", async () => {
    const executor = createToolExecutor({} as AppRouterInstance, {
      chatId: "chat-issue",
      userName: "users/me@example.com",
      context: "projects/original",
      referencedProject: "projects/referenced",
      referencedIssue: "projects/referenced/issues/12",
      runMode: "read-only",
    });

    const result = await executor(
      "call_api",
      {
        operationId: "IssueService/ApproveIssue",
        body: { name: "projects/referenced/issues/12" },
      },
      "tool-approve"
    );

    expect(result).toMatchObject({
      kind: "ask_user",
      ask: {
        apiPermission: {
          operationId: "bytebase.v1.IssueService.ApproveIssue",
        },
      },
    });
    if (result.kind !== "ask_user" || !result.ask.apiPermission) {
      throw new Error("Expected permission request");
    }
    expect(result.ask.apiPermission.expiresAt).toBeGreaterThan(Date.now());
    expect(
      getPendingApiCallPreview({
        actionId: result.ask.apiPermission.actionId,
        chatId: "chat-issue",
        toolCallId: "tool-approve",
        userName: "users/me@example.com",
      })
    ).toMatchObject({
      expiresAt: result.ask.apiPermission.expiresAt,
      issueDecision: {
        issueName: "projects/referenced/issues/12",
        issueTitle: "Change account table",
        impact: "final-approval-with-rollout",
      },
    });
    expect(issueApi.getIssue).toHaveBeenCalledTimes(1);
    expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
  });

  test("blocks an Issue decision that targets a different Issue reference", async () => {
    const executor = createToolExecutor({} as AppRouterInstance, {
      chatId: "chat-issue",
      userName: "users/me@example.com",
      referencedProject: "projects/referenced",
      referencedIssue: "projects/referenced/issues/12",
    });

    const result = await executor(
      "call_api",
      {
        operationId: "IssueService/RejectIssue",
        body: { name: "projects/referenced/issues/13" },
      },
      "tool-reject"
    );

    expect(result.kind).toBe("tool_result");
    if (result.kind === "tool_result") {
      expect(JSON.parse(result.result).error).toMatch(/selected Issue/);
      expect(JSON.parse(result.result).agentExecution).toEqual(notSent);
    }
    expect(issueApi.getIssue).not.toHaveBeenCalled();
    expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
  });

  test("asks before SQLService/Query even though its RPC is classified READ", async () => {
    const executor = createToolExecutor({} as AppRouterInstance, {
      chatId: "chat-1",
      userName: "users/me@example.com",
    });

    expect(
      await executor(
        "call_api",
        {
          operationId: "SQLService/Query",
          body: {
            name: "instances/example/databases/app",
            statement: "UPDATE accounts SET active = false",
          },
        },
        "tool-query"
      )
    ).toMatchObject({
      kind: "ask_user",
      ask: {
        kind: "confirm",
        toolCallId: "tool-query",
        apiPermission: { operationId: "bytebase.v1.SQLService.Query" },
      },
    });
    expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
  });

  test("an exact uncertain peer receipt is a warning on the ordinary approval", async () => {
    const identity = {
      chatId: "new-chat",
      userName: "users/me@example.com",
      toolCallId: "new-call",
    };
    const executor = createToolExecutor({} as AppRouterInstance, {
      ...identity,
      priorAttemptIds: () => ["earlier"],
    });
    const args = {
      operationId: "ProjectService/UpdateProject",
      body: { project: { name: "projects/example", title: "New" } },
    };
    const fresh = await executor("call_api", args, identity.toolCallId);
    if (fresh.kind !== "ask_user" || !fresh.ask.apiPermission)
      throw new Error("Expected fresh permission");
    expect(
      getPendingApiCallPreview({
        ...identity,
        actionId: fresh.ask.apiPermission.actionId,
      })
    ).toMatchObject({
      priorAttemptIds: ["earlier"],
    });
    expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
  });

  test.each(["clean", "prior-unknown"])(
    "previews and dispatches a database-referenced SELECT after ordinary approval: %s",
    async (history) => {
      useAppStore.setState({
        subscription: create(SubscriptionSchema, {
          plan: PlanType.ENTERPRISE,
          entitlements: { features: [PlanFeature.FEATURE_QUERY_POLICY] },
        }),
      });
      databaseApi.getDatabase.mockResolvedValue(
        create(DatabaseSchema$, {
          name: "instances/example/databases/app",
          project: "projects/target",
        })
      );
      policyApi.getPolicy.mockImplementation(async ({ name }) => {
        const maximumResultRows = {
          "workspaces/example/policies/data_query": 1000,
          "projects/target/policies/data_query": 30,
        }[name as string];
        if (!maximumResultRows) throw new Error("Unexpected policy scope");
        return create(PolicySchema, {
          name,
          policy: { case: "queryDataPolicy", value: { maximumResultRows } },
        });
      });
      const identity = {
        chatId: "chat-query-preview",
        userName: "users/me@example.com",
        toolCallId: "tool-query-preview",
      };
      const options = {
        ...identity,
        referencedDatabase: "instances/example/databases/app",
        priorAttemptIds: () => (history === "clean" ? [] : ["earlier"]),
      };
      const executor = createToolExecutor({} as AppRouterInstance, options);
      const body: Record<string, unknown> = {
        name: "instances/example/databases/app",
        statement: "SELECT * FROM accounts",
      };

      const result = await executor(
        "call_api",
        { operationId: "SQLService/Query", body },
        identity.toolCallId
      );

      expect(result.kind).toBe("ask_user");
      if (result.kind !== "ask_user" || !result.ask.apiPermission) {
        throw new Error("Expected API permission request");
      }
      const actionId = result.ask.apiPermission.actionId;
      const preview = getPendingApiCallPreview({ ...identity, actionId });
      expect(preview).toMatchObject({
        operationId: "bytebase.v1.SQLService.Query",
        body: JSON.stringify({ ...body, limit: 30 }),
      });
      expect(body).not.toHaveProperty("limit");
      expect(dispatchPreparedApiCall).not.toHaveBeenCalled();

      body.limit = 500;
      body.statement = "SELECT * FROM other_accounts";
      const context = {
        ...identity,
        scopeKey: "scope",
        runId: "run",
        logicalActionId: actionId,
        rootUserMessageId: "root",
        isCurrent: () => true,
        beginAgentApiAttempt: vi.fn(),
        settleAgentApiAttempt: vi.fn(),
      };
      await resolvePendingApiCall({
        ...identity,
        actionId,
        approved: true,
        context,
      });

      expect(dispatchPreparedApiCall).toHaveBeenCalledExactlyOnceWith(
        {
          operationId: "bytebase.v1.SQLService.Query",
          path: "/bytebase.v1.SQLService/Query",
          body: preview?.body,
        },
        { context, signal: undefined, isScopeCurrent: expect.any(Function) }
      );
    }
  );

  test("refuses a write API when no signed-in chat can approve it", async () => {
    const executor = createToolExecutor({} as AppRouterInstance);

    const result = await executor(
      "call_api",
      {
        operationId: "ProjectService/UpdateProject",
        body: { project: { name: "projects/example", title: "Changed" } },
      },
      "tool-write"
    );
    if (result.kind !== "tool_result") throw new Error("Expected a denial");
    expect(JSON.parse(result.result)).toMatchObject({
      error: expect.stringContaining("Cannot request API permission"),
      agentExecution: { ...notSent, reason: "permission-rejected" },
    });
    expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
  });

  test("rejects malformed references and keeps the chat-bound project", async () => {
    const executor = createToolExecutor({} as AppRouterInstance, {
      context: "projects/original",
      referencedProject: "projects/referenced/issues/123",
    });
    await executor("get_project_overview", {}, "tool-project");

    expect(projectApi.getProject).not.toHaveBeenCalled();
    expect(createProjectOverviewTool).toHaveBeenLastCalledWith({
      projectName: "projects/original",
    });
  });

  test("describes the one-turn reference without reclassifying the chat", () => {
    const definitions = getToolDefinitions({
      referencedProject: "projects/referenced",
      runMode: "read-only",
    });
    const projectOverview = definitions.find(
      (tool) => tool.name === "get_project_overview"
    );
    const workspaceOverview = definitions.find(
      (tool) => tool.name === "get_workspace_overview"
    );

    expect(projectOverview?.description).toContain("projects/referenced");
    expect(projectOverview?.description).toContain("this turn");
    expect(workspaceOverview?.description).toContain(
      "workspace bound to this chat"
    );
    expect(
      getToolDefinitions({ referencedProject: "projects/referenced" }).map(
        (tool) => tool.name
      )
    ).toEqual(
      expect.arrayContaining([
        "get_project_open_issues",
        "get_project_recent_activity",
      ])
    );
  });
});

describe("agent tools navigate", () => {
  test("calls onNavigate after a successful navigation result", async () => {
    const navigateTool = vi.fn(async () =>
      JSON.stringify({
        navigated: true,
        currentPath: "/projects/demo",
      })
    );
    vi.mocked(createNavigateTool).mockReturnValue(navigateTool);
    const onNavigate = vi.fn();
    const executeTool = createToolExecutor({} as AppRouterInstance, {
      onNavigate,
    });

    const result = await executeTool(
      "navigate",
      {
        path: "/projects/demo",
      },
      "tool-navigate"
    );

    expect(result).toEqual({
      kind: "tool_result",
      result: JSON.stringify({
        navigated: true,
        currentPath: "/projects/demo",
      }),
    });
    expect(onNavigate).toHaveBeenCalledTimes(1);
  });
});

describe("agent tools get_page_state", () => {
  test("describes a ref-labeled DOM tree", () => {
    const pageState = getToolDefinitions().find(
      (tool) => tool.name === "get_page_state"
    );

    expect(pageState).toBeDefined();
    expect(pageState?.description).toContain("ref-labeled DOM tree");
    expect(pageState?.description).toContain("element refs like [e1]");
    expect(pageState?.description).not.toContain("element indices");
    expect(pageState?.parametersSchema).toEqual(
      expect.objectContaining({
        properties: expect.objectContaining({
          mode: expect.objectContaining({
            description: expect.stringContaining("ref-labeled tree"),
          }),
        }),
      })
    );
  });
});

describe("agent tools dom_action", () => {
  test("exposes ref-based dom_action schema", () => {
    const domAction = getToolDefinitions().find(
      (tool) => tool.name === "dom_action"
    );

    expect(domAction).toBeDefined();
    expect(domAction?.description).toContain(
      '**Always call get_page_state(mode="dom") first** to get the element ref, such as [e1].'
    );
    expect(domAction?.parametersSchema).toEqual(
      expect.objectContaining({
        properties: expect.objectContaining({
          type: expect.objectContaining({
            enum: ["click", "input", "select", "read", "scroll"],
          }),
          ref: expect.objectContaining({
            type: "string",
          }),
        }),
        required: ["type", "ref"],
      })
    );
    expect(domAction?.parametersSchema).not.toEqual(
      expect.objectContaining({
        properties: expect.objectContaining({
          index: expect.anything(),
        }),
      })
    );
  });
});

describe("agent tools read-only mode", () => {
  test("rejects an off-list API with not-sent evidence and no permission ticket or target fetch", async () => {
    const executor = createToolExecutor({} as AppRouterInstance, {
      chatId: "read-only-chat",
      userName: "users/member@example.com",
      runMode: "read-only",
    });
    const result = await executor(
      "call_api",
      {
        operationId: "ProjectService/UpdateProject",
        body: { project: { name: "projects/example", title: "Changed" } },
      },
      "off-list-write"
    );
    expect(result.kind).toBe("tool_result");
    if (result.kind !== "tool_result")
      throw new Error("Expected no permission ticket");
    expect(JSON.parse(result.result)).toEqual({
      error: expect.stringContaining("read-only request"),
      agentExecution: {
        version: 1,
        result: "not-sent",
        effects: "none",
        reason: "preflight-rejected",
      },
    });
    expect(checkPreparedApiPermission).not.toHaveBeenCalled();
    expect(dispatchPreparedApiCall).not.toHaveBeenCalled();
  });
  test("describes database counts as bounded and partial", () => {
    const tool = getToolDefinitions({ runMode: "read-only" }).find(
      ({ name }) => name === "get_database_count"
    );
    expect(tool?.description).toContain("reads one page");
    expect(tool?.description).toContain('report "at least N"');
    expect(tool?.description).not.toContain("follows every");
  });

  test("exposes instance sync overview only for an instance detail page", async () => {
    expect(
      getToolDefinitions({ runMode: "read-only" }).map((tool) => tool.name)
    ).not.toContain("get_instance_overview");
    expect(
      getToolDefinitions({
        runMode: "read-only",
        instanceName: "instances/primary",
      }).map((tool) => tool.name)
    ).toContain("get_instance_overview");

    const executor = createToolExecutor({} as AppRouterInstance, {
      runMode: "read-only",
      pagePath: "/instances/primary",
    });
    await expect(
      executor("get_instance_overview", {}, "tool-instance-overview")
    ).resolves.toEqual({ kind: "tool_result", result: "instance_overview" });

    const unboundExecutor = createToolExecutor({} as AppRouterInstance, {
      runMode: "read-only",
    });
    const result = await unboundExecutor(
      "get_instance_overview",
      {},
      "tool-unbound-instance-overview"
    );
    expect(result.kind).toBe("tool_result");
    if (result.kind === "tool_result") {
      expect(JSON.parse(result.result)).toHaveProperty("error");
    }
  });

  test("only exposes reads, guidance, unsaved drafts, and completion", () => {
    expect(
      getToolDefinitions({ runMode: "read-only" }).map((tool) => tool.name)
    ).toEqual([
      "get_approval_overview",
      "get_approval_rule_draft",
      "get_approval_reviewers",
      "get_page_state",
      "get_project_overview",
      "get_project_governance_overview",
      "get_issue_overview",
      "get_plan_overview",
      "get_database_overview",
      "get_database_count",
      "get_workspace_overview",
      "get_project_open_issues",
      "get_project_recent_activity",
      "get_workspace_attention",
      "get_workspace_recent_activity",
      "get_skill",
      "ask_user",
      "done",
      "get_just_in_time_overview",
      "prepare_access_grant_draft",
    ]);
    expect(getToolDefinitions().map((tool) => tool.name)).not.toContain(
      "get_project_open_issues"
    );
    expect(getToolDefinitions().map((tool) => tool.name)).not.toContain(
      "get_project_recent_activity"
    );
    expect(getToolDefinitions().map((tool) => tool.name)).not.toContain(
      "get_workspace_recent_activity"
    );
    expect(getToolDefinitions().map((tool) => tool.name)).not.toContain(
      "get_workspace_attention"
    );
    expect(getToolDefinitions().map((tool) => tool.name)).toContain(
      "get_project_overview"
    );
    expect(getToolDefinitions().map((tool) => tool.name)).toContain(
      "get_project_governance_overview"
    );
    expect(getToolDefinitions().map((tool) => tool.name)).toContain(
      "get_issue_overview"
    );
    expect(getToolDefinitions().map((tool) => tool.name)).toContain(
      "get_plan_overview"
    );
    expect(getToolDefinitions().map((tool) => tool.name)).toContain(
      "get_database_overview"
    );
    expect(getToolDefinitions().map((tool) => tool.name)).toContain(
      "get_database_count"
    );
  });

  test("keeps loaded local masking workflows available without page or API writes", () => {
    const names = getToolDefinitions({
      runMode: "read-only",
      maskingSections: ["rule", "exemption", "semantic-type"],
    }).map((tool) => tool.name);

    expect(names).toEqual(
      expect.arrayContaining([
        "get_masking_overview",
        "get_masking_rule_draft",
        "prepare_masking_rule_draft",
        "prepare_masking_rule_drafts",
        "ask_masking_rule_scope",
        "get_masking_exemption_draft",
        "prepare_masking_exemption_draft",
        "ask_masking_exemption_scope",
        "ask_masking_semantic_type",
        "prepare_semantic_type_draft",
      ])
    );
    expect(names).not.toContain("call_api");
    expect(names).not.toContain("dom_action");
    expect(names).not.toContain("navigate");
    expect(new Set(names).size).toBe(names.length);
  });

  test.each([
    ["workspace", "workspaces/default"],
    ["project", "projects/sample"],
  ])("uses the chat-bound %s for a database count", async (_, context) => {
    const count = vi.fn(async () => "database_count");
    vi.mocked(createDatabaseCountTool).mockReturnValueOnce(count);
    const executor = createToolExecutor({} as AppRouterInstance, {
      context,
      runMode: "read-only",
    });

    await expect(
      executor("get_database_count", {}, "tool-count")
    ).resolves.toEqual({
      kind: "tool_result",
      result: "database_count",
    });
    expect(createDatabaseCountTool).toHaveBeenLastCalledWith({
      scopeName: context,
    });
    expect(count).toHaveBeenCalledOnce();
  });

  test("uses the chat-bound project for a generic overview lookup", async () => {
    const overviewTool = vi.fn(async () => "project_overview");
    vi.mocked(createProjectOverviewTool).mockReturnValue(overviewTool);
    const executeTool = createToolExecutor({} as AppRouterInstance, {
      context: "projects/sample",
      runMode: "read-only",
    });

    await expect(
      executeTool("get_project_overview", {}, "tool-project-overview")
    ).resolves.toEqual({
      kind: "tool_result",
      result: "project_overview",
    });
    expect(createProjectOverviewTool).toHaveBeenCalledWith({
      projectName: "projects/sample",
    });
    expect(overviewTool).toHaveBeenCalledWith();
  });

  test("uses the chat-bound workspace for a generic overview lookup", async () => {
    const overviewTool = vi.fn(async () => "workspace_overview");
    vi.mocked(createWorkspaceOverviewTool).mockReturnValue(overviewTool);
    const executeTool = createToolExecutor({} as AppRouterInstance, {
      context: "workspaces/default",
      runMode: "read-only",
    });

    await expect(
      executeTool("get_workspace_overview", {}, "tool-workspace-overview")
    ).resolves.toEqual({
      kind: "tool_result",
      result: "workspace_overview",
    });
    expect(createWorkspaceOverviewTool).toHaveBeenCalledWith({
      workspaceName: "workspaces/default",
    });
    expect(overviewTool).toHaveBeenCalledWith();
  });

  test("uses the chat-bound project for a governance overview lookup", async () => {
    const governanceTool = vi.fn(async () => "project_governance_overview");
    vi.mocked(createProjectGovernanceOverviewTool).mockReturnValue(
      governanceTool
    );
    const executeTool = createToolExecutor({} as AppRouterInstance, {
      context: "projects/sample",
      runMode: "read-only",
    });

    await expect(
      executeTool(
        "get_project_governance_overview",
        {},
        "tool-project-governance-overview"
      )
    ).resolves.toEqual({
      kind: "tool_result",
      result: "project_governance_overview",
    });
    expect(createProjectGovernanceOverviewTool).toHaveBeenCalledWith({
      projectName: "projects/sample",
    });
    expect(governanceTool).toHaveBeenCalledWith();
  });

  test("passes only the requested Issue name to a chat-bound Issue overview", async () => {
    const issueOverviewTool = vi.fn(async () => "issue_overview");
    vi.mocked(createIssueOverviewTool).mockReturnValue(issueOverviewTool);
    const executeTool = createToolExecutor({} as AppRouterInstance, {
      context: "projects/sample",
      runMode: "read-only",
    });

    await expect(
      executeTool(
        "get_issue_overview",
        { issueName: "projects/sample/issues/42" },
        "tool-issue-overview"
      )
    ).resolves.toEqual({
      kind: "tool_result",
      result: "issue_overview",
    });
    expect(createIssueOverviewTool).toHaveBeenCalledWith({
      projectName: "projects/sample",
    });
    expect(issueOverviewTool).toHaveBeenCalledWith({
      issueName: "projects/sample/issues/42",
    });
  });

  test("passes only the requested database name to a chat-bound database overview", async () => {
    const databaseOverviewTool = vi.fn(async () => "database_overview");
    vi.mocked(createDatabaseOverviewTool).mockReturnValue(databaseOverviewTool);
    const executeTool = createToolExecutor({} as AppRouterInstance, {
      context: "projects/sample",
      runMode: "read-only",
    });

    await expect(
      executeTool(
        "get_database_overview",
        {
          databaseName: "projects/sample/instances/prod/databases/application",
        },
        "tool-database-overview"
      )
    ).resolves.toEqual({
      kind: "tool_result",
      result: "database_overview",
    });
    expect(createDatabaseOverviewTool).toHaveBeenCalledWith({
      projectName: "projects/sample",
    });
    expect(databaseOverviewTool).toHaveBeenCalledWith({
      databaseName: "projects/sample/instances/prod/databases/application",
    });
  });

  test("describes the database backup field as prior-DML-backup readiness", () => {
    const databaseOverview = getToolDefinitions().find(
      (tool) => tool.name === "get_database_overview"
    );

    expect(databaseOverview?.description).toContain(
      "DML prior-backup readiness"
    );
    expect(databaseOverview?.description).toContain(
      "does not inspect existing backups or recovery points"
    );
  });

  test("does not equate an absent review run with review configuration", () => {
    const issueOverview = getToolDefinitions().find(
      (tool) => tool.name === "get_issue_overview"
    );

    expect(issueOverview?.description).toContain(
      "does not establish whether that review is configured or applicable"
    );
  });

  test("uses the chat-bound Project for a starter issue lookup", async () => {
    const issueTool = vi.fn(async () =>
      JSON.stringify({
        project: "projects/sample",
        issues: [
          {
            name: "projects/sample/issues/1",
            title: "Add customer table",
            relation: "review",
            approvalStatus: "PENDING",
          },
        ],
        partial: false,
      })
    );
    vi.mocked(createProjectOpenIssuesTool).mockReturnValue(issueTool);
    const executeTool = createToolExecutor({} as AppRouterInstance, {
      context: "projects/sample",
      runMode: "read-only",
    });

    await expect(
      executeTool("get_project_open_issues", {}, "tool-issues")
    ).resolves.toEqual({
      kind: "tool_result",
      result: expect.stringContaining("Add customer table"),
    });
    expect(createProjectOpenIssuesTool).toHaveBeenCalledWith({
      projectName: "projects/sample",
    });
    expect(issueTool).toHaveBeenCalledWith();
  });

  test("uses the chat-bound Project for a starter recent-activity lookup", async () => {
    const recentActivityTool = vi.fn(async () => "project_recent_activity");
    vi.mocked(createProjectRecentActivityTool).mockReturnValue(
      recentActivityTool
    );
    const executeTool = createToolExecutor({} as AppRouterInstance, {
      context: "projects/sample",
      runMode: "read-only",
    });

    await expect(
      executeTool("get_project_recent_activity", {}, "tool-recent-activity")
    ).resolves.toEqual({
      kind: "tool_result",
      result: "project_recent_activity",
    });
    expect(createProjectRecentActivityTool).toHaveBeenCalledWith({
      projectName: "projects/sample",
    });
    expect(recentActivityTool).toHaveBeenCalledWith();
  });

  test("uses the chat-bound workspace for a starter recent-activity lookup", async () => {
    const recentActivityTool = vi.fn(async () => "workspace_recent_activity");
    vi.mocked(createWorkspaceRecentActivityTool).mockReturnValue(
      recentActivityTool
    );
    const executeTool = createToolExecutor({} as AppRouterInstance, {
      context: "workspaces/acme",
      runMode: "read-only",
    });

    await expect(
      executeTool("get_workspace_recent_activity", {}, "tool-recent-activity")
    ).resolves.toEqual({
      kind: "tool_result",
      result: "workspace_recent_activity",
    });
    expect(createWorkspaceRecentActivityTool).toHaveBeenCalledWith({
      workspaceName: "workspaces/acme",
    });
    expect(recentActivityTool).toHaveBeenCalledWith();
  });

  test("uses the chat-bound workspace for a starter attention lookup", async () => {
    const attentionTool = vi.fn(async () => "workspace_attention");
    vi.mocked(createWorkspaceAttentionTool).mockReturnValue(attentionTool);
    const executeTool = createToolExecutor({} as AppRouterInstance, {
      context: "workspaces/acme",
      runMode: "read-only",
    });

    await expect(
      executeTool("get_workspace_attention", {}, "tool-attention")
    ).resolves.toEqual({
      kind: "tool_result",
      result: "workspace_attention",
    });
    expect(createWorkspaceAttentionTool).toHaveBeenCalledWith({
      workspaceName: "workspaces/acme",
    });
    expect(attentionTool).toHaveBeenCalledWith();
  });

  test("rejects unavailable tools before they can change the page or make a call", async () => {
    const navigateTool = vi.fn(async () => "navigate");
    vi.mocked(createNavigateTool).mockReturnValue(navigateTool);
    const executeTool = createToolExecutor({} as AppRouterInstance, {
      runMode: "read-only",
    });
    const callApiMock = vi.mocked(dispatchPreparedApiCall);
    const createDomActionToolMock = vi.mocked(createDomActionTool);
    callApiMock.mockClear();
    createDomActionToolMock.mockClear();

    await expect(
      executeTool("call_api", { operationId: "SQLService/Query" }, "tool-api")
    ).resolves.toEqual({
      kind: "tool_result",
      result: expect.stringContaining(
        "not available during a read-only request"
      ),
    });
    await expect(
      executeTool("dom_action", { type: "click", ref: "e1" }, "tool-dom")
    ).resolves.toEqual({
      kind: "tool_result",
      result: expect.stringContaining(
        "not available during a read-only request"
      ),
    });
    await expect(
      executeTool(
        "navigate",
        { path: "/projects/demo/issues" },
        "tool-navigate"
      )
    ).resolves.toEqual({
      kind: "tool_result",
      result: expect.stringContaining(
        "not available during a read-only request"
      ),
    });

    expect(callApiMock).not.toHaveBeenCalled();
    expect(createDomActionToolMock).not.toHaveBeenCalled();
    expect(navigateTool).not.toHaveBeenCalled();
  });
});

describe("agent tools ask_user", () => {
  test.each(["", " \n\t "])(
    "omits blank confirmation labels %j",
    async (label) => {
      const execute = createToolExecutor({} as AppRouterInstance);
      expect(
        await execute(
          "ask_user",
          {
            kind: "confirm",
            prompt: "Prepare this unsaved draft?",
            confirmLabel: label,
            cancelLabel: label,
          },
          "confirm-blank"
        )
      ).toEqual({
        kind: "ask_user",
        ask: {
          kind: "confirm",
          toolCallId: "confirm-blank",
          prompt: "Prepare this unsaved draft?",
        },
      });
    }
  );

  test("trims nonblank custom confirmation labels", async () => {
    const execute = createToolExecutor({} as AppRouterInstance);
    expect(
      await execute(
        "ask_user",
        {
          kind: "confirm",
          prompt: "Prepare this unsaved draft?",
          confirmLabel: "  Prepare draft  ",
          cancelLabel: "  Not now  ",
        },
        "confirm-custom"
      )
    ).toMatchObject({
      kind: "ask_user",
      ask: { confirmLabel: "Prepare draft", cancelLabel: "Not now" },
    });
  });

  test("rejects a legacy scope purpose on an expiration question and preserves the ordinary retry", async () => {
    const execute = createToolExecutor({} as AppRouterInstance, {
      context: "projects/sample",
      workspaceName: "workspaces/example",
    });
    const expiration = {
      kind: "choose",
      resourceKind: "none",
      prompt: "When should this exemption expire?",
      options: [
        { label: "After 24 hours", value: "24-hours" },
        { label: "No expiration", value: "no-expiration" },
      ],
    };

    expect(
      await execute(
        "ask_user",
        { ...expiration, purpose: "masking-exemption-scope" },
        "legacy-expiration"
      )
    ).toMatchObject({
      kind: "tool_result",
      result: expect.stringContaining("ask_masking_exemption_scope"),
    });
    expect(databaseApi.getDatabase).not.toHaveBeenCalled();
    expect(await execute("ask_user", expiration, "expiration")).toEqual({
      kind: "ask_user",
      ask: {
        toolCallId: "expiration",
        kind: "choose",
        prompt: "When should this exemption expire?",
        options: expiration.options,
      },
    });
  });

  describe("database input defaults", () => {
    beforeEach(async () => {
      const actual =
        await vi.importActual<typeof import("./resourceChoices")>(
          "./resourceChoices"
        );
      resourceChoiceApi.validate.mockImplementation(
        actual.validateResourceChoices
      );
      databaseApi.getDatabase.mockImplementation(async ({ name }) =>
        create(DatabaseSchema$, {
          name,
          project: "projects/sample",
          state: State.ACTIVE,
          instanceResource: { title: "Production" },
        })
      );
    });

    test.each([
      { kind: "input", name: "instances/prod/databases/orders" },
      { kind: undefined, name: "instances/prod/databases/orders" },
      {
        kind: "input",
        name: "projects/sample/instances/prod/databases/orders",
      },
    ])(
      "binds a freshly verified $kind default $name",
      async ({ kind, name }) => {
        const executeTool = createToolExecutor({} as AppRouterInstance, {
          context: "projects/sample",
          workspaceName: "workspaces/example",
        });

        expect(
          await executeTool(
            "ask_user",
            {
              kind,
              resourceKind: "database",
              prompt: "Which database?",
              defaultValue: name,
              defaultResource: {
                kind: "database",
                name: "instances/forged/databases/other",
                project: "projects/other",
                label: "Forged label",
              },
            },
            "input-database"
          )
        ).toEqual({
          kind: "ask_user",
          ask: {
            toolCallId: "input-database",
            kind: "input",
            prompt: "Which database?",
            defaultValue: name,
            defaultResource: {
              kind: "database",
              name,
              project: "projects/sample",
              label: "orders (Production)",
            },
          },
        });
      }
    );

    test.each([undefined, "none"])(
      "does not bind an untyped default with resourceKind=%s",
      async (resourceKind) => {
        const executeTool = createToolExecutor({} as AppRouterInstance, {
          context: "projects/sample",
          workspaceName: "workspaces/example",
        });
        expect(
          await executeTool(
            "ask_user",
            {
              resourceKind,
              prompt: "Describe the resource name",
              defaultValue: "instances/prod/databases/orders",
              defaultResource: {
                kind: "database",
                name: "instances/prod/databases/orders",
                project: "projects/sample",
                label: "Forged label",
              },
            },
            "plain-input"
          )
        ).toEqual({
          kind: "ask_user",
          ask: {
            toolCallId: "plain-input",
            kind: "input",
            prompt: "Describe the resource name",
            defaultValue: "instances/prod/databases/orders",
          },
        });
        expect(databaseApi.getDatabase).not.toHaveBeenCalled();
      }
    );

    test.each([undefined, "input"])(
      "allows a database input with kind=%s and no default",
      async (kind) => {
        const executeTool = createToolExecutor({} as AppRouterInstance, {
          context: "workspaces/example",
          workspaceName: "workspaces/example",
        });
        expect(
          await executeTool(
            "ask_user",
            { kind, resourceKind: "database", prompt: "Which database?" },
            "empty-input"
          )
        ).toEqual({
          kind: "ask_user",
          ask: {
            toolCallId: "empty-input",
            kind: "input",
            prompt: "Which database?",
          },
        });
        expect(databaseApi.getDatabase).not.toHaveBeenCalled();
      }
    );

    test("keeps confirmation defaults as plain text", async () => {
      const executeTool = createToolExecutor({} as AppRouterInstance, {
        context: "projects/sample",
        workspaceName: "workspaces/example",
      });
      expect(
        await executeTool(
          "ask_user",
          {
            kind: "confirm",
            resourceKind: "database",
            prompt: "Continue?",
            defaultValue: "instances/prod/databases/orders",
          },
          "confirm-database"
        )
      ).toEqual({
        kind: "ask_user",
        ask: {
          toolCallId: "confirm-database",
          kind: "confirm",
          prompt: "Continue?",
          defaultValue: "instances/prod/databases/orders",
        },
      });
      expect(databaseApi.getDatabase).not.toHaveBeenCalled();
    });

    test.each([
      { context: undefined, workspaceName: "workspaces/example" },
      { context: "workspaces/example", workspaceName: "workspaces/example" },
      { context: "projects/-", workspaceName: "workspaces/example" },
      { context: "projects/sample", workspaceName: undefined },
      { context: "projects/sample", workspaceName: "workspaces/-" },
    ])("rejects a database default without exact scope %j", async (scope) => {
      const executeTool = createToolExecutor({} as AppRouterInstance, scope);
      expect(
        await executeTool(
          "ask_user",
          {
            kind: "input",
            resourceKind: "database",
            prompt: "Which database?",
            defaultValue: "instances/prod/databases/orders",
          },
          "unscoped-input"
        )
      ).toMatchObject({
        kind: "tool_result",
        result: expect.stringContaining("required"),
      });
    });

    test.each([
      "orders",
      "instances/prod/databases/orders/tables/customers",
      " instances/prod/databases/orders ",
      "projects/other/instances/prod/databases/orders",
      null,
      42,
    ])("rejects an invalid database input default %j", async (defaultValue) => {
      const executeTool = createToolExecutor({} as AppRouterInstance, {
        context: "projects/sample",
        workspaceName: "workspaces/example",
      });
      expect(
        await executeTool(
          "ask_user",
          {
            kind: "input",
            resourceKind: "database",
            prompt: "Which database?",
            defaultValue,
          },
          "invalid-input"
        )
      ).toMatchObject({
        kind: "tool_result",
        result: expect.stringContaining("could not be verified"),
      });
    });

    test.each(["denied", "wrong-name", "wrong-project", "deleted"])(
      "rejects a %s database input default using fresh API data",
      async (failure) => {
        databaseApi.getDatabase.mockImplementation(async () => {
          if (failure === "denied") throw new Error("Permission denied");
          return create(DatabaseSchema$, {
            name:
              failure === "wrong-name"
                ? "instances/prod/databases/other"
                : "instances/prod/databases/orders",
            project:
              failure === "wrong-project"
                ? "projects/other"
                : "projects/sample",
            state: failure === "deleted" ? State.DELETED : State.ACTIVE,
          });
        });
        const executeTool = createToolExecutor({} as AppRouterInstance, {
          context: "projects/sample",
          workspaceName: "workspaces/example",
        });
        expect(
          await executeTool(
            "ask_user",
            {
              kind: "input",
              resourceKind: "database",
              prompt: "Which database?",
              defaultValue: "instances/prod/databases/orders",
            },
            "unavailable-input"
          )
        ).toMatchObject({
          kind: "tool_result",
          result: expect.stringContaining("could not be verified"),
        });
      }
    );
  });

  test.each(["projects/sample", "workspaces/example"])(
    "keeps ordinary preferences as choices in %s",
    async (context) => {
      const executeTool = createToolExecutor({} as AppRouterInstance, {
        context,
        workspaceName: "workspaces/example",
      });
      const options = [
        { label: "Fully hide email values", value: "full" },
        { label: "Partially mask email values", value: "partial" },
      ];

      await expect(
        executeTool(
          "ask_user",
          {
            kind: "choose",
            resourceKind: "none",
            prompt: "Should email values be fully hidden or partially masked?",
            options,
          },
          "choose-visibility"
        )
      ).resolves.toEqual({
        kind: "ask_user",
        ask: {
          toolCallId: "choose-visibility",
          kind: "choose",
          prompt: "Should email values be fully hidden or partially masked?",
          options,
        },
      });
      expect(resourceChoiceApi.validate).not.toHaveBeenCalled();
    }
  );

  test.each(["projects/sample", "workspaces/example"])(
    "keeps a mistagged preference retry as a choice in %s",
    async (context) => {
      resourceChoiceApi.validate.mockResolvedValue(undefined);
      const executeTool = createToolExecutor({} as AppRouterInstance, {
        context,
        workspaceName: "workspaces/example",
      });
      const result = await executeTool(
        "ask_user",
        {
          kind: "choose",
          resourceKind: "database",
          prompt: "Should email values be fully hidden or partially masked?",
          options: [{ value: "full" }, { value: "partial" }],
        },
        "choose-visibility"
      );

      expect(result).toMatchObject({
        kind: "tool_result",
        result: expect.stringContaining('resourceKind="none"'),
      });
      if (result.kind === "tool_result") {
        expect(result.result).toContain('kind="choose"');
        expect(result.result).not.toContain("free-form");
      }
    }
  );

  test("rejects mixed database and scope options using the real validator", async () => {
    const actual =
      await vi.importActual<typeof import("./resourceChoices")>(
        "./resourceChoices"
      );
    resourceChoiceApi.validate.mockImplementation(
      actual.validateResourceChoices
    );
    databaseApi.getDatabase.mockResolvedValue(
      create(DatabaseSchema$, {
        name: "instances/prod/databases/orders",
        project: "projects/sample",
        state: State.ACTIVE,
        instanceResource: { title: "Production" },
      })
    );
    const executeTool = createToolExecutor({} as AppRouterInstance, {
      context: "projects/sample",
      workspaceName: "workspaces/example",
    });
    const result = await executeTool(
      "ask_user",
      {
        kind: "choose",
        resourceKind: "database",
        prompt: "Which database scope?",
        options: [
          { value: "instances/prod/databases/orders" },
          { value: "workspace" },
        ],
      },
      "choose-mixed"
    );

    expect(resourceChoiceApi.validate).toHaveBeenCalledWith(
      "database",
      ["instances/prod/databases/orders", "workspace"],
      "projects/sample",
      "workspaces/example"
    );
    expect(result).toMatchObject({
      kind: "tool_result",
      result: expect.stringContaining("could not be verified"),
    });
    expect(databaseApi.getDatabase).not.toHaveBeenCalled();
  });

  test("keeps scope intents separate from the subsequent verified database picker", async () => {
    const actual =
      await vi.importActual<typeof import("./resourceChoices")>(
        "./resourceChoices"
      );
    resourceChoiceApi.validate.mockImplementation(
      actual.validateResourceChoices
    );
    databaseApi.getDatabase.mockResolvedValue(
      create(DatabaseSchema$, {
        name: "instances/prod/databases/orders",
        project: "projects/sample",
        state: State.ACTIVE,
        instanceResource: { title: "Production" },
      })
    );
    const executeTool = createToolExecutor({} as AppRouterInstance, {
      context: "projects/sample",
      workspaceName: "workspaces/example",
    });
    const options = [
      { label: "Only the previously queried database", value: "this_database" },
      { label: "All databases in this project", value: "project" },
      {
        label: "Choose another database in this project",
        value: "another_database",
      },
    ];
    expect(
      await executeTool(
        "ask_user",
        {
          kind: "choose",
          resourceKind: "none",
          prompt: "Which database scope should the global rule cover?",
          options,
        },
        "choose-scope"
      )
    ).toEqual({
      kind: "ask_user",
      ask: {
        toolCallId: "choose-scope",
        kind: "choose",
        prompt: "Which database scope should the global rule cover?",
        options,
      },
    });
    expect(databaseApi.getDatabase).not.toHaveBeenCalled();
    expect(
      await executeTool(
        "ask_user",
        {
          kind: "choose",
          resourceKind: "database",
          prompt: "Which database?",
          options: [
            {
              label: "Unverified label",
              value: "instances/prod/databases/orders",
            },
          ],
        },
        "choose-database"
      )
    ).toEqual({
      kind: "ask_user",
      ask: {
        toolCallId: "choose-database",
        kind: "choose",
        prompt: "Which database?",
        options: [
          {
            label: "orders (Production)",
            value: "instances/prod/databases/orders",
          },
        ],
      },
    });
    expect(databaseApi.getDatabase).toHaveBeenCalledOnce();
  });

  describe("resumed masking database choices", () => {
    const database = "instances/prod/databases/orders";
    const pickerArgs = (kind: "choose" | "input") => ({
      kind,
      resourceKind: "database",
      prompt: "Which database?",
      ...(kind === "choose"
        ? { options: [{ label: "Unverified label", value: database }] }
        : { defaultValue: database }),
    });

    beforeEach(async () => {
      const actual =
        await vi.importActual<typeof import("./resourceChoices")>(
          "./resourceChoices"
        );
      resourceChoiceApi.validate.mockImplementation(
        actual.validateResourceChoices
      );
      databaseApi.getDatabase.mockResolvedValue(
        create(DatabaseSchema$, {
          name: database,
          project: "projects/sample",
          state: State.ACTIVE,
          instanceResource: { title: "Production" },
        })
      );
    });

    test.each(["choose", "input"] as const)(
      "uses the selected project for a workspace chat's database %s",
      async (kind) => {
        const execute = createToolExecutor({} as AppRouterInstance, {
          context: "workspaces/example",
          workspaceName: "workspaces/example",
          databaseChoiceProject: "projects/sample",
        });
        const result = await execute("ask_user", pickerArgs(kind), "database");

        expect(result).toMatchObject({
          kind: "ask_user",
          ask:
            kind === "choose"
              ? { options: [{ label: "orders (Production)", value: database }] }
              : {
                  defaultResource: {
                    kind: "database",
                    name: database,
                    project: "projects/sample",
                    label: "orders (Production)",
                  },
                },
        });
      }
    );

    test.each([
      undefined,
      "projects/-",
      "projects/sample/databases/orders",
      "projects/invalid project",
    ])(
      "does not use an invalid selected project %j",
      async (databaseChoiceProject) => {
        const execute = createToolExecutor({} as AppRouterInstance, {
          context: "workspaces/example",
          workspaceName: "workspaces/example",
          databaseChoiceProject,
        });
        for (const kind of ["choose", "input"] as const) {
          expect(
            await execute("ask_user", pickerArgs(kind), `database-${kind}`)
          ).toMatchObject({
            kind: "tool_result",
            result: expect.stringContaining("required"),
          });
        }
        expect(databaseApi.getDatabase).not.toHaveBeenCalled();
      }
    );

    test.each(["different-project", "inactive", "unavailable"])(
      "revalidates selected-project databases after they become %s",
      async (change) => {
        if (change === "unavailable") {
          databaseApi.getDatabase.mockRejectedValue(
            new Error("Access revoked")
          );
        } else {
          databaseApi.getDatabase.mockResolvedValue(
            create(DatabaseSchema$, {
              name: database,
              project:
                change === "different-project"
                  ? "projects/other"
                  : "projects/sample",
              state: change === "inactive" ? State.DELETED : State.ACTIVE,
            })
          );
        }
        const execute = createToolExecutor({} as AppRouterInstance, {
          context: "workspaces/example",
          workspaceName: "workspaces/example",
          databaseChoiceProject: "projects/sample",
        });
        for (const kind of ["choose", "input"] as const) {
          expect(
            await execute("ask_user", pickerArgs(kind), `database-${kind}`)
          ).toMatchObject({
            kind: "tool_result",
            result: expect.stringContaining("could not be verified"),
          });
        }
        expect(databaseApi.getDatabase).toHaveBeenCalledTimes(2);
      }
    );

    test.each([
      { context: "projects/sample" },
      { context: "workspaces/example", referencedProject: "projects/sample" },
    ])(
      "retains the bound project instead of a conflicting selection %j",
      async (scope) => {
        const execute = createToolExecutor({} as AppRouterInstance, {
          ...scope,
          workspaceName: "workspaces/example",
          databaseChoiceProject: "projects/other",
        });
        expect(
          await execute("ask_user", pickerArgs("choose"), "database")
        ).toMatchObject({
          kind: "ask_user",
          ask: { options: [{ value: database }] },
        });
        databaseApi.getDatabase.mockResolvedValue(
          create(DatabaseSchema$, {
            name: database,
            project: "projects/other",
            state: State.ACTIVE,
          })
        );
        expect(
          await execute("ask_user", pickerArgs("choose"), "foreign-database")
        ).toMatchObject({
          kind: "tool_result",
          result: expect.stringContaining("could not be verified"),
        });
      }
    );

    test("does not narrow a workspace rule to the database picker's project", async () => {
      const execute = createToolExecutor({} as AppRouterInstance, {
        context: "workspaces/example",
        workspaceName: "workspaces/example",
        databaseChoiceProject: "projects/sample",
        userName: "users/member@example.com",
        chatId: "chat",
      });
      expect(
        await execute(
          "prepare_masking_rule_draft",
          {
            title: "Mask email",
            semanticType: "bb.default",
            condition: 'resource.column_name == "email"',
            scope: { kind: "workspace" },
          },
          "rule"
        )
      ).toMatchObject({
        kind: "tool_result",
        result: expect.stringContaining('"draftId":"draft-1"'),
      });
    });
  });

  describe("masking exemption scope choices", () => {
    beforeEach(async () => {
      const actual =
        await vi.importActual<typeof import("./resourceChoices")>(
          "./resourceChoices"
        );
      resourceChoiceApi.validate.mockImplementation(
        actual.validateResourceChoices
      );
      databaseApi.getDatabase.mockResolvedValue(
        create(DatabaseSchema$, {
          name: "instances/prod/databases/orders",
          project: "projects/sample",
          state: State.ACTIVE,
          instanceResource: { title: "Production" },
        })
      );
    });

    test("supplies complete unselected scope choices with the verified database label", async () => {
      const execute = createToolExecutor({} as AppRouterInstance, {
        context: "projects/sample",
        workspaceName: "workspaces/example",
        historicalDatabase: {
          database: "instances/prod/databases/orders",
          project: "projects/sample",
        },
      });
      expect(await execute("ask_masking_exemption_scope", {}, "scope")).toEqual(
        {
          kind: "ask_user",
          ask: {
            toolCallId: "scope",
            kind: "choose",
            prompt: "Which databases should this exemption cover?",
            resourceProject: "projects/sample",
            options: [
              {
                label: "Only orders (Production)",
                value: "instances/prod/databases/orders",
              },
              {
                label: "All databases in this project",
                value: "projects/sample",
              },
              {
                label: "Another database",
                value: "another-database",
                kind: "custom-input",
                placeholder: "Enter a database name",
              },
            ],
          },
        }
      );
    });

    test.each([false, true])(
      "preserves a workspace chat's %s resumed project without rebinding the chat",
      async (resumed) => {
        const execute = createToolExecutor({} as AppRouterInstance, {
          context: "workspaces/example",
          workspaceName: "workspaces/example",
          ...(resumed ? { databaseChoiceProject: "projects/sample" } : {}),
        });
        const result = await execute(
          "ask_masking_exemption_scope",
          {
            ...(resumed ? {} : { project: "projects/sample" }),
            database: "instances/prod/databases/orders",
          },
          "scope"
        );
        expect(result).toMatchObject({
          kind: "ask_user",
          ask: {
            options: [
              { value: "instances/prod/databases/orders" },
              { value: "projects/sample" },
              { value: "another-database" },
            ],
          },
        });
        expect(semanticApi.setup).toHaveBeenCalledWith({
          workspaceName: "workspaces/example",
          projectName: "projects/sample",
        });
      }
    );

    test.each(["denied", "moved", "deleted", "renamed"])(
      "does not offer a %s historical database",
      async (state) => {
        if (state === "denied")
          databaseApi.getDatabase.mockRejectedValue(new Error("Forbidden"));
        else
          databaseApi.getDatabase.mockResolvedValue(
            create(DatabaseSchema$, {
              name:
                state === "renamed"
                  ? "instances/prod/databases/other"
                  : "instances/prod/databases/orders",
              project: state === "moved" ? "projects/other" : "projects/sample",
              state: state === "deleted" ? State.DELETED : State.ACTIVE,
            })
          );
        const execute = createToolExecutor({} as AppRouterInstance, {
          context: "projects/sample",
          workspaceName: "workspaces/example",
          historicalDatabase: {
            database: "instances/prod/databases/orders",
            project: "projects/sample",
          },
        });
        const result = await execute(
          "ask_masking_exemption_scope",
          {},
          "scope"
        );
        expect(result).toMatchObject({
          kind: "ask_user",
          ask: {
            options: [
              {
                label: "All databases in this project",
                value: "projects/sample",
              },
              { label: "Another database", value: "another-database" },
            ],
          },
        });
      }
    );

    test.each([
      { context: "workspaces/example", workspaceName: "workspaces/example" },
      { context: "projects/-", workspaceName: "workspaces/example" },
      { context: "projects/sample", workspaceName: "workspaces/-" },
      { context: "projects/sample", workspaceName: undefined },
    ])("requires an exact Project and Workspace: %j", async (scope) => {
      const execute = createToolExecutor({} as AppRouterInstance, scope);
      expect(
        await execute("ask_masking_exemption_scope", {}, "scope")
      ).toMatchObject({
        kind: "tool_result",
        result: expect.stringContaining("exact Project and Workspace"),
      });
      expect(databaseApi.getDatabase).not.toHaveBeenCalled();
    });

    test("ignores a historical candidate owned by another project", async () => {
      const execute = createToolExecutor({} as AppRouterInstance, {
        context: "projects/sample",
        workspaceName: "workspaces/example",
        historicalDatabase: {
          database: "instances/prod/databases/orders",
          project: "projects/other",
        },
      });
      expect(
        await execute("ask_masking_exemption_scope", {}, "scope")
      ).toMatchObject({
        kind: "ask_user",
        ask: {
          options: [
            { value: "projects/sample" },
            { value: "another-database" },
          ],
        },
      });
      expect(databaseApi.getDatabase).not.toHaveBeenCalled();
    });

    test("uses the explicit database reference before model and historical suggestions", async () => {
      const execute = createToolExecutor({} as AppRouterInstance, {
        context: "projects/sample",
        workspaceName: "workspaces/example",
        referencedDatabase: "instances/prod/databases/orders",
        historicalDatabase: {
          database: "instances/prod/databases/old",
          project: "projects/sample",
        },
      });
      expect(
        await execute(
          "ask_masking_exemption_scope",
          {
            database: "instances/prod/databases/other",
          },
          "scope"
        )
      ).toMatchObject({
        kind: "ask_user",
        ask: {
          options: [
            {
              label: "Only orders (Production)",
              value: "instances/prod/databases/orders",
            },
            { value: "projects/sample" },
            { value: "another-database" },
          ],
        },
      });
      expect(resourceChoiceApi.validate).toHaveBeenCalledWith(
        "database",
        ["instances/prod/databases/orders"],
        "projects/sample",
        "workspaces/example"
      );
    });

    test("verifies an exact database candidate supplied with the scope question", async () => {
      const execute = createToolExecutor({} as AppRouterInstance, {
        context: "projects/sample",
        workspaceName: "workspaces/example",
      });
      expect(
        await execute(
          "ask_masking_exemption_scope",
          {
            database: "instances/prod/databases/orders",
          },
          "scope"
        )
      ).toMatchObject({
        kind: "ask_user",
        ask: {
          options: [
            {
              label: "Only orders (Production)",
              value: "instances/prod/databases/orders",
            },
            { value: "projects/sample" },
            { value: "another-database" },
          ],
        },
      });
    });

    test("localizes the code-owned question and options in every supported language", async () => {
      try {
        for (const language of ["en-US", "zh-CN", "es-ES", "ja-JP", "vi-VN"]) {
          await i18n.changeLanguage(language);
          const execute = createToolExecutor({} as AppRouterInstance, {
            context: "projects/sample",
            workspaceName: "workspaces/example",
          });
          const result = await execute(
            "ask_masking_exemption_scope",
            {},
            "scope"
          );
          expect(result.kind).toBe("ask_user");
          if (result.kind !== "ask_user")
            throw new Error("Expected scope choices");
          const question = i18n.getResource(
            language,
            "translation",
            "agent.masking.exemption-scope.question"
          );
          expect(question).toEqual(expect.any(String));
          expect(result.ask.prompt).toBe(question);
          for (const [index, key] of [
            "project",
            "another-database",
          ].entries()) {
            const translation = i18n.getResource(
              language,
              "translation",
              `agent.masking.exemption-scope.${key}`
            );
            expect(translation).toEqual(expect.any(String));
            expect(result.ask.options?.[index].label).toBe(translation);
          }
          expect(
            i18n.getResource(
              language,
              "translation",
              "agent.masking.exemption-scope.only-database"
            )
          ).toContain("{{database}}");
        }
      } finally {
        await i18n.changeLanguage("en-US");
      }
    });

    test.each([
      { prompt: "When should this exemption expire?" },
      { kind: "input" },
      { options: [{ label: "No expiration", value: "no-expiration" }] },
      { defaultValue: "projects/sample" },
      { purpose: "masking-exemption-scope" },
      { resourceKind: "none" },
      { project: "projects/other" },
    ])("rejects model-owned question fields %j", async (extra) => {
      const execute = createToolExecutor({} as AppRouterInstance, {
        context: "projects/sample",
        workspaceName: "workspaces/example",
      });
      expect(
        await execute("ask_masking_exemption_scope", extra, "scope")
      ).toMatchObject({
        kind: "tool_result",
        result: expect.stringMatching(/error/i),
      });
      expect(databaseApi.getDatabase).not.toHaveBeenCalled();
    });

    test("separates the fixed scope tool schema from ordinary questions", () => {
      const definitions = getToolDefinitions({
        maskingSections: ["exemption"],
      });
      const generic = definitions.find((tool) => tool.name === "ask_user");
      const scope = definitions.find(
        (tool) => tool.name === "ask_masking_exemption_scope"
      );

      expect(generic?.parametersSchema.properties).not.toHaveProperty(
        "purpose"
      );
      expect(generic?.parametersSchema.properties).not.toHaveProperty(
        "database"
      );
      expect(scope?.parametersSchema).toEqual({
        type: "object",
        properties: {
          project: expect.objectContaining({ type: "string" }),
          database: expect.objectContaining({ type: "string" }),
        },
        additionalProperties: false,
      });
    });
  });

  test("replaces model labels with verified resource choices", async () => {
    resourceChoiceApi.validate.mockResolvedValue([
      {
        label: "orders (Production)",
        value: "instances/prod/databases/orders",
      },
    ]);
    const executeTool = createToolExecutor({} as AppRouterInstance, {
      context: "projects/sample",
      workspaceName: "workspaces/example",
    });
    const result = await executeTool(
      "ask_user",
      {
        kind: "choose",
        resourceKind: "database",
        prompt: "Which database?",
        defaultValue: "instances/prod/databases/orders",
        options: [
          { label: "Forged label", value: "instances/prod/databases/orders" },
        ],
      },
      "choose-1"
    );
    expect(resourceChoiceApi.validate).toHaveBeenCalledWith(
      "database",
      ["instances/prod/databases/orders"],
      "projects/sample",
      "workspaces/example"
    );
    expect(result).toEqual({
      kind: "ask_user",
      ask: {
        toolCallId: "choose-1",
        prompt: "Which database?",
        kind: "choose",
        defaultValue: "instances/prod/databases/orders",
        options: [
          {
            label: "orders (Production)",
            value: "instances/prod/databases/orders",
          },
        ],
      },
    });
  });

  test("asks for a Project before offering database choices", async () => {
    const executeTool = createToolExecutor({} as AppRouterInstance, {
      context: "workspaces/example",
      workspaceName: "workspaces/example",
    });
    const result = await executeTool(
      "ask_user",
      {
        kind: "choose",
        resourceKind: "database",
        prompt: "Which database?",
        options: [{ value: "instances/prod/databases/orders" }],
      },
      "choose-1"
    );
    expect(result.kind).toBe("tool_result");
    expect(result).toEqual({
      kind: "tool_result",
      result: expect.stringContaining("A Project is required"),
    });
    expect(resourceChoiceApi.validate).not.toHaveBeenCalled();
  });

  test("does not offer a dedicated environment resource choice", async () => {
    const askUser = getToolDefinitions().find(
      (tool) => tool.name === "ask_user"
    );
    expect(askUser?.parametersSchema).toEqual(
      expect.objectContaining({
        properties: expect.objectContaining({
          resourceKind: expect.objectContaining({
            enum: ["none", "database"],
          }),
        }),
      })
    );

    const executeTool = createToolExecutor({} as AppRouterInstance, {
      context: "projects/sample",
      workspaceName: "workspaces/example",
    });
    const result = await executeTool(
      "ask_user",
      {
        kind: "choose",
        resourceKind: "environment",
        prompt: "Which environment?",
        options: [{ value: "environments/test" }],
      },
      "choose-environment"
    );
    expect(result).toEqual({
      kind: "tool_result",
      result: expect.stringContaining("Unsupported resource choice kind"),
    });
    expect(resourceChoiceApi.validate).not.toHaveBeenCalled();
  });

  test("does not pause for unverified resource options", async () => {
    resourceChoiceApi.validate.mockResolvedValue(undefined);
    const executeTool = createToolExecutor({} as AppRouterInstance, {
      context: "projects/sample",
      workspaceName: "workspaces/example",
    });
    const result = await executeTool(
      "ask_user",
      {
        kind: "choose",
        resourceKind: "database",
        prompt: "Which database?",
        options: [{ value: "instances/prod/databases/orders" }],
      },
      "choose-1"
    );
    expect(result).toEqual({
      kind: "tool_result",
      result: expect.stringContaining("could not be verified"),
    });
    if (result.kind === "tool_result") {
      expect(result.result).toContain('kind="choose"');
      expect(result.result).not.toContain("free-form");
    }
  });

  test("accepts a legacy typed handoff on done", async () => {
    const executeTool = createToolExecutor({} as AppRouterInstance);
    await expect(
      executeTool(
        "done",
        {
          text: "Review the issue queue.",
          success: true,
          handoff: {
            kind: "review-project-issues",
            project: "projects/sample",
          },
        },
        "done-1"
      )
    ).resolves.toEqual({
      kind: "done",
      text: "Review the issue queue.",
      success: true,
      handoff: { kind: "review-project-issues", project: "projects/sample" },
    });
  });

  test("accepts typed Open and Continue proposals on done", async () => {
    const definition = getToolDefinitions().find(
      (tool) => tool.name === "done"
    );
    expect(definition?.description).toContain(
      "up to three distinct contextual Continue questions"
    );
    expect(definition?.parametersSchema).toMatchObject({
      properties: { actions: { type: "array", maxItems: 4 } },
      required: ["text", "success", "actions"],
    });
    const executeTool = createToolExecutor({} as AppRouterInstance);
    await expect(
      executeTool(
        "done",
        {
          text: "Review the issue queue.",
          success: true,
          actions: [
            {
              kind: "open",
              target: {
                kind: "review-project-issues",
                project: "projects/sample",
              },
            },
            { kind: "continue", prompt: "  What is blocked?  " },
            { kind: "continue", prompt: "Who should review it?" },
            { kind: "continue", prompt: "How can I verify it?" },
          ],
        },
        "done-actions"
      )
    ).resolves.toEqual({
      kind: "done",
      text: "Review the issue queue.",
      success: true,
      actions: [
        {
          kind: "open",
          target: {
            kind: "review-project-issues",
            project: "projects/sample",
          },
        },
        { kind: "continue", prompt: "What is blocked?" },
        { kind: "continue", prompt: "Who should review it?" },
        { kind: "continue", prompt: "How can I verify it?" },
      ],
    });
  });

  test.each([
    undefined,
    {
      kind: "diagnostic" as const,
      resource: {
        kind: "plan" as const,
        name: "projects/sample/plans/7",
        project: "projects/sample",
        label: "Plan",
      },
    },
  ])(
    "never accepts model-provided SQL fix review IDs on done: %j",
    async (capability) => {
      const executeTool = createToolExecutor({} as AppRouterInstance, {
        capability,
      });
      await expect(
        executeTool(
          "done",
          {
            text: "Proposed SQL is available.",
            success: true,
            actions: [
              { kind: "review-sql-fix", draftId: "invented" },
              { kind: "continue", prompt: "Why is this safer?" },
            ],
          },
          "model-sql-fix"
        )
      ).resolves.toEqual({
        kind: "done",
        text: "Proposed SQL is available.",
        success: true,
        actions: [{ kind: "continue", prompt: "Why is this safer?" }],
      });
    }
  );

  test("exposes exact Issue, Plan, and failed Task Open targets", () => {
    const definition = getToolDefinitions().find(
      (tool) => tool.name === "done"
    );
    expect(definition?.parametersSchema).toMatchObject({
      properties: {
        actions: {
          items: {
            properties: {
              target: {
                properties: {
                  kind: {
                    enum: expect.arrayContaining([
                      "open-issue",
                      "review-issue-plan",
                      "view-failed-task",
                    ]),
                  },
                  issue: { type: "string" },
                  plan: { type: "string" },
                  task: { type: "string" },
                },
              },
            },
          },
        },
      },
    });
  });

  test("offers a typed draft Plan action without putting SQL in the action", async () => {
    const definition = getToolDefinitions().find(
      (tool) => tool.name === "done"
    );
    expect(definition?.parametersSchema).toMatchObject({
      properties: {
        actions: {
          items: {
            properties: {
              kind: {
                enum: [
                  "open",
                  "draft-plan",
                  "draft-issue-comment",
                  "draft-masking-rule",
                  "draft-approval-rule",
                  "draft-masking-exemption",
                  "draft-semantic-type",
                  "continue",
                ],
              },
              project: { type: "string" },
              database: { type: "string" },
            },
          },
        },
      },
    });
    expect(definition?.parametersSchema).not.toHaveProperty(
      "properties.actions.items.properties.sql"
    );

    const executeTool = createToolExecutor({} as AppRouterInstance);
    await expect(
      executeTool(
        "done",
        {
          text: "```sql\nCREATE TABLE audit_log (id INT);\n```",
          success: true,
          actions: [
            {
              kind: "draft-plan",
              project: "projects/sample",
              database: "instances/prod/databases/app",
            },
          ],
        },
        "done-plan-draft"
      )
    ).resolves.toMatchObject({
      kind: "done",
      success: true,
      actions: [
        {
          kind: "draft-plan",
          project: "projects/sample",
          database: "instances/prod/databases/app",
        },
      ],
    });
  });

  test("describes masking draft actions as runtime-owned member handoffs", () => {
    const definitions = getToolDefinitions({
      maskingSections: ["rule", "semantic-type"],
    });
    const guidance = getMaskingSkillGuidance(["rule", "semantic-type"]);
    const done = definitions.find((tool) => tool.name === "done");
    const prepare = definitions.find(
      (tool) => tool.name === "prepare_masking_rule_draft"
    );

    expect(done?.description).toContain(
      "Runtime supplies eligible prepared masking actions"
    );
    expect(guidance).toContain("draft-masking-rule");
    expect(guidance).toContain("draft-semantic-type");
    expect(guidance).toContain(
      "runtime supplies the latest eligible current-run masking draft action"
    );
    expect(done?.parametersSchema).toMatchObject({
      properties: {
        actions: {
          description: expect.stringContaining(
            "draft-masking-rule opens or applies an unsaved masking form only after a member click"
          ),
          items: {
            properties: {
              draftId: {
                description: expect.stringContaining(
                  "Normally omit the entire draft-masking-rule action"
                ),
              },
            },
          },
        },
      },
    });
    expect(prepare?.description).toContain("No opening or saving occurs");
    expect(guidance).toContain("you do not need to repeat its opaque draft ID");
    expect(guidance).toContain(
      "After a resumed run or source change, read the current form and prepare again"
    );
  });

  test("defers masking catalog and scope choices to permission-aware runtime tools", () => {
    const definitions = getToolDefinitions({ maskingSections: ["rule"] });
    const ask = definitions.find((tool) => tool.name === "ask_user");
    const guidance = getMaskingSkillGuidance(["rule"]);
    expect(ask?.description).toContain(
      "dedicated scope/type pickers, not fabricated alternatives"
    );
    expect(guidance).toContain("ask_masking_semantic_type");
    expect(guidance).toContain("ask_masking_rule_scope");
    expect(definitions.map((tool) => tool.name)).toEqual(
      expect.arrayContaining([
        "ask_masking_semantic_type",
        "ask_masking_rule_scope",
      ])
    );
    expect(ask?.description).not.toContain(
      "ordinary preferences such as full versus partial masking"
    );
  });

  test("keeps existing-rule snapshots review-only in masking draft tool guidance", () => {
    const definitions = getToolDefinitions({ maskingSections: ["rule"] });
    const guidance = getMaskingSkillGuidance(["rule"]);
    const read = definitions.find(
      (tool) => tool.name === "get_masking_rule_draft"
    );
    const prepare = definitions.find(
      (tool) => tool.name === "prepare_masking_rule_draft"
    );

    expect(read?.description).toContain("EDIT is review-only");
    expect(prepare?.description).toContain("refine its CREATE editor");
    expect(guidance).toContain(
      "Only CREATE supports full-rule preparation and Apply to draft"
    );
    expect(guidance).toContain(
      "Never prepare or apply a full-rule replacement in EDIT"
    );
  });

  test.each(["done", "prepare_masking_rule_draft", "get_masking_overview"])(
    "pairs %s with loaded draft-first masking setup guidance",
    (name) => {
      const definition = getToolDefinitions({ maskingSections: ["rule"] }).find(
        (tool) => tool.name === name
      );
      expect(definition).toBeDefined();
      const guidance = getMaskingSkillGuidance(["rule"]);
      expect(guidance).toContain(
        "MUST call prepare_masking_rule_draft before done"
      );
      expect(guidance).toContain(
        "Do not finish a ready setup with only manual steps or an Open settings action"
      );
      expect(guidance).toContain(
        "Conceptual or effect questions, explicitly requested manual-only instructions"
      );
    }
  );

  test("exposes an unsent Issue comment draft action", () => {
    const definition = getToolDefinitions().find(
      (tool) => tool.name === "done"
    );
    expect(definition?.parametersSchema).toMatchObject({
      properties: {
        actions: {
          items: {
            properties: {
              issue: { type: "string" },
              comment: { type: "string" },
            },
          },
        },
      },
    });
  });

  test("drops a malformed legacy handoff", async () => {
    const executeTool = createToolExecutor({} as AppRouterInstance);
    await expect(
      executeTool(
        "done",
        {
          text: "Open the project.",
          success: true,
          handoff: {
            kind: "open-project-instances",
            project: "projects/sample",
            href: "https://example.com",
          },
        },
        "done-1"
      )
    ).resolves.toEqual({
      kind: "done",
      text: "Open the project.",
      success: true,
    });
  });

  test("exposes choose in the ask_user schema", () => {
    const askUser = getToolDefinitions().find(
      (tool) => tool.name === "ask_user"
    );

    expect(askUser).toBeDefined();
    expect(askUser?.parametersSchema).toEqual(
      expect.objectContaining({
        properties: expect.objectContaining({
          kind: expect.objectContaining({
            enum: ["input", "confirm", "choose"],
          }),
          options: expect.any(Object),
        }),
      })
    );
  });

  test.each([undefined, "input"])(
    "marks Project input without listing resources (kind %s)",
    async (kind) => {
      const executeTool = createToolExecutor({} as AppRouterInstance);
      const askUser = getToolDefinitions().find(
        (tool) => tool.name === "ask_user"
      );
      expect(askUser?.parametersSchema).toMatchObject({
        properties: { inputResourceKind: { enum: ["project"] } },
      });
      expect(
        await executeTool(
          "ask_user",
          {
            prompt: "Which project should I check?",
            kind,
            inputResourceKind: "project",
          },
          "project-input"
        )
      ).toMatchObject({
        kind: "ask_user",
        ask: { kind: "input", inputResourceKind: "project" },
      });
      expect(projectApi.getProject).not.toHaveBeenCalled();
      expect(resourceChoiceApi.validate).not.toHaveBeenCalled();
    }
  );

  test.each([
    { kind: "confirm" },
    { kind: "choose", options: [{ label: "Orders", value: "orders" }] },
    { kind: "other" },
    { inputResourceKind: "database" },
    { inputResourceKind: null },
    { options: [] },
    { defaultValue: "projects/orders" },
    { resourceProject: "projects/orders" },
    { defaultResource: { kind: "project", name: "projects/orders" } },
    { apiPermission: { actionId: "action", operationId: "write" } },
    {
      resourceKind: "database",
      defaultValue: "instances/prod/databases/orders",
    },
    { confirmLabel: "Continue" },
    { cancelLabel: "Cancel" },
  ])(
    "rejects malformed Project input metadata before resource reads: %j",
    async (metadata) => {
      const executeTool = createToolExecutor({} as AppRouterInstance);
      expect(
        await executeTool(
          "ask_user",
          {
            prompt: "Which project?",
            inputResourceKind: "project",
            ...metadata,
          },
          "invalid-project-input"
        )
      ).toMatchObject({
        kind: "tool_result",
        result: expect.stringContaining("Project input"),
      });
      expect(projectApi.getProject).not.toHaveBeenCalled();
      expect(resourceChoiceApi.validate).not.toHaveBeenCalled();
    }
  );

  test("parses choose prompts with sanitized options", async () => {
    const executeTool = createToolExecutor({} as AppRouterInstance);

    const result = await executeTool(
      "ask_user",
      {
        prompt: "Which environment should I use?",
        kind: "choose",
        options: [
          {
            label: " Production ",
            value: " prod ",
            description: " Primary ",
          },
          {
            value: "staging",
          },
          {
            label: "Broken",
          },
        ],
      },
      "tool-choose"
    );

    expect(result).toEqual({
      kind: "ask_user",
      ask: {
        toolCallId: "tool-choose",
        prompt: "Which environment should I use?",
        kind: "choose",
        options: [
          {
            label: "Production",
            value: "prod",
            description: "Primary",
          },
          {
            label: "staging",
            value: "staging",
          },
        ],
      },
    });
  });

  test("preserves custom-input option metadata", async () => {
    const executeTool = createToolExecutor({} as AppRouterInstance);
    const option = {
      label: " Custom date and time ",
      value: " custom-expiration ",
      kind: "custom-input",
      placeholder: " Enter a date, time, and timezone ",
    };
    expect(
      await executeTool(
        "ask_user",
        {
          prompt: "When should access expire?",
          kind: "choose",
          options: [option],
        },
        "custom-expiration"
      )
    ).toMatchObject({
      kind: "ask_user",
      ask: {
        options: [
          {
            label: "Custom date and time",
            value: "custom-expiration",
            kind: "custom-input",
            placeholder: "Enter a date, time, and timezone",
          },
        ],
      },
    });
    expect(
      getToolDefinitions().find((tool) => tool.name === "ask_user")
        ?.parametersSchema
    ).toMatchObject({
      properties: {
        options: {
          items: {
            properties: {
              kind: { enum: ["custom-input"] },
              placeholder: { type: "string" },
            },
          },
        },
      },
    });
  });

  test.each([
    { kind: "custom" },
    { kind: 1 },
    { placeholder: "Enter details" },
    { kind: "custom-input", placeholder: 1 },
  ])("rejects malformed custom-input option metadata %j", async (metadata) => {
    const executeTool = createToolExecutor({} as AppRouterInstance);
    await expect(
      executeTool(
        "ask_user",
        {
          prompt: "When should access expire?",
          kind: "choose",
          options: [
            { label: "Custom", value: "custom-expiration", ...metadata },
          ],
        },
        "custom-expiration"
      )
    ).rejects.toThrow("custom-input");
  });

  test("omits nullable custom-input metadata on ordinary choices", async () => {
    const executeTool = createToolExecutor({} as AppRouterInstance);
    const result = await executeTool(
      "ask_user",
      {
        prompt: "When?",
        kind: "choose",
        options: [
          {
            label: "One hour",
            value: "one-hour",
            kind: null,
            placeholder: null,
          },
        ],
      },
      "expiry"
    );
    expect(result).toEqual({
      kind: "ask_user",
      ask: {
        toolCallId: "expiry",
        kind: "choose",
        prompt: "When?",
        options: [{ label: "One hour", value: "one-hour" }],
      },
    });
    if (result.kind !== "ask_user")
      throw new Error("Expected pending question");
    expect(result.ask.options?.[0]).not.toHaveProperty("kind");
    expect(result.ask.options?.[0]).not.toHaveProperty("placeholder");
  });

  test.each(["ask_masking_rule_scope", "ask_masking_exemption_scope"])(
    "%s binds the verified project to workspace-chat resource input",
    async (name) => {
      const executeTool = createToolExecutor({} as AppRouterInstance, {
        context: "workspaces/example",
        workspaceName: "workspaces/example",
      });
      expect(
        await executeTool(name, { project: "projects/sample" }, "scope")
      ).toMatchObject({
        kind: "ask_user",
        ask: { resourceProject: "projects/sample" },
      });
    }
  );

  test("omits resource project metadata until a rule scope project is resolved", async () => {
    const executeTool = createToolExecutor({} as AppRouterInstance, {
      context: "workspaces/example",
      workspaceName: "workspaces/example",
    });
    const result = await executeTool("ask_masking_rule_scope", {}, "scope");
    expect(result.kind).toBe("ask_user");
    if (result.kind !== "ask_user")
      throw new Error("Expected pending question");
    expect(result.ask).not.toHaveProperty("resourceProject");
    expect(result.ask.defaultValue).toBeUndefined();
    expect(
      result.ask.options?.find((option) => option.value === "choose-project")
    ).toMatchObject({ kind: "custom-input", placeholder: "Search projects" });
    expect(
      result.ask.options?.find((option) => option.value === "workspace")
    ).not.toHaveProperty("kind");
  });

  test("does not accept model-provided resource project metadata", async () => {
    const executeTool = createToolExecutor({} as AppRouterInstance);
    const result = await executeTool(
      "ask_user",
      {
        prompt: "Which database?",
        kind: "input",
        resourceProject: "projects/forged",
      },
      "database"
    );
    expect(result.kind).toBe("ask_user");
    if (result.kind !== "ask_user")
      throw new Error("Expected pending question");
    expect(result.ask).not.toHaveProperty("resourceProject");
    expect(
      getToolDefinitions().find((tool) => tool.name === "ask_user")
        ?.parametersSchema.properties
    ).not.toHaveProperty("resourceProject");
  });

  test("rejects custom-input metadata in verified database choices", async () => {
    resourceChoiceApi.validate.mockResolvedValue([
      {
        label: "orders (Production)",
        value: "instances/prod/databases/orders",
      },
    ]);
    const executeTool = createToolExecutor({} as AppRouterInstance, {
      context: "projects/sample",
      workspaceName: "workspaces/example",
    });
    await expect(
      executeTool(
        "ask_user",
        {
          prompt: "Which database?",
          kind: "choose",
          resourceKind: "database",
          options: [
            {
              label: "Orders",
              value: "instances/prod/databases/orders",
              kind: "custom-input",
              placeholder: "Enter another database",
            },
          ],
        },
        "database"
      )
    ).rejects.toThrow("custom-input");
    expect(resourceChoiceApi.validate).not.toHaveBeenCalled();
  });

  test("requests corrected choices when choose options are missing", async () => {
    const executeTool = createToolExecutor({} as AppRouterInstance);

    await expect(
      executeTool(
        "ask_user",
        {
          prompt: "Which environment should I use?",
          kind: "choose",
        },
        "tool-choose"
      )
    ).rejects.toThrow('Retry with kind="choose"');
  });

  test.each([undefined, "input", "confirm", "select"])(
    "rejects expiration options with kind %s instead of dropping them",
    async (kind) => {
      const executeTool = createToolExecutor({} as AppRouterInstance);
      const args = {
        prompt: "When should this exemption expire?",
        kind,
        resourceKind: "none",
        options: [
          { label: "In 1 hour", value: "1-hour" },
          { label: "No expiration", value: "no-expiration" },
        ],
      };

      await expect(executeTool("ask_user", args, "expiration")).rejects.toThrow(
        'Retry with kind="choose"'
      );
      expect(
        await executeTool("ask_user", { ...args, kind: "choose" }, "retry")
      ).toEqual({
        kind: "ask_user",
        ask: {
          toolCallId: "retry",
          prompt: args.prompt,
          kind: "choose",
          options: args.options,
        },
      });
    }
  );

  test("rejects database options without choice mode before verifying an input default", async () => {
    const executeTool = createToolExecutor({} as AppRouterInstance, {
      context: "projects/sample",
      workspaceName: "workspaces/example",
    });
    await expect(
      executeTool(
        "ask_user",
        {
          prompt: "Which database?",
          resourceKind: "database",
          defaultValue: "instances/prod/databases/orders",
          options: [{ value: "instances/prod/databases/orders" }],
        },
        "database"
      )
    ).rejects.toThrow('Retry with kind="choose"');
    expect(resourceChoiceApi.validate).not.toHaveBeenCalled();
    expect(databaseApi.getDatabase).not.toHaveBeenCalled();
  });

  test.each([undefined, "input"])(
    "preserves plain input with kind %s and no choices",
    async (kind) => {
      const executeTool = createToolExecutor({} as AppRouterInstance);
      expect(
        await executeTool(
          "ask_user",
          {
            kind,
            prompt: "Which date and time?",
            options: [],
          },
          "custom-date"
        )
      ).toEqual({
        kind: "ask_user",
        ask: {
          toolCallId: "custom-date",
          kind: "input",
          prompt: "Which date and time?",
        },
      });
    }
  );

  test("requests distinct choice values instead of ambiguous options", async () => {
    const executeTool = createToolExecutor({} as AppRouterInstance);

    await expect(
      executeTool(
        "ask_user",
        {
          prompt: "How should emails be masked?",
          kind: "choose",
          options: [
            { label: "Fully hidden", value: "full" },
            { label: "Partially visible", value: " full " },
          ],
        },
        "tool-choose"
      )
    ).rejects.toThrow('Retry with kind="choose" and distinct option values');
  });
});

describe("agent tools search_api", () => {
  test("renders byte fields as bytes with the UTF-8 call_api note", async () => {
    const { searchApi: actualSearchApi } =
      await vi.importActual<typeof import("./searchApi")>("./searchApi");

    const result = await actualSearchApi({
      operationId: "SheetService/CreateSheet",
    });

    const requestBodyStart = result.indexOf("### Request Body");
    const responseBodyStart = result.indexOf("### Response Body");
    const requestBody =
      requestBodyStart >= 0
        ? result.slice(
            requestBodyStart,
            responseBodyStart >= 0 ? responseBodyStart : undefined
          )
        : "";
    const responseBody =
      responseBodyStart >= 0 ? result.slice(responseBodyStart) : "";
    const requestNote =
      "request body includes protobuf bytes fields; plain strings passed to call_api are UTF-8 encoded automatically.";
    const requestNoteCount = requestBody.split(requestNote).length - 1;

    expect(requestBody).toContain('"sheet": bytebase.v1.Sheet');
    expect(requestBody).toContain(requestNote);
    expect(requestNoteCount).toBe(1);
    expect(responseBody).toContain('"content": bytes');
    expect(responseBody).not.toContain(requestNote);
  });

  test("detects transitive byte fields through external oneof request schemas", async () => {
    const { searchApi: actualSearchApi } =
      await vi.importActual<typeof import("./searchApi")>("./searchApi");

    const result = await actualSearchApi({
      operationId: "CelService/BatchDeparse",
    });

    expect(result).toContain(
      '"expressions": array<google.api.expr.v1alpha1.Expr>'
    );
    expect(result).toContain(
      "Note: request body includes protobuf bytes fields; plain strings passed to call_api are UTF-8 encoded automatically."
    );
  });
});

describe("agent tools concurrency guard", () => {
  test.each(["get_page_state", "navigate", "dom_action"])(
    "does not use the live page for background %s calls",
    async (name) => {
      const pageState = vi.fn(async () => "page_state");
      const navigate = vi.fn(async () => "navigate");
      const domAction = vi.fn(async () => ({
        kind: "result" as const,
        result: { success: false, message: "manual required" },
      }));
      vi.mocked(createPageStateTool).mockReturnValue(pageState);
      vi.mocked(createNavigateTool).mockReturnValue(navigate);
      vi.mocked(createDomActionTool).mockReturnValue(domAction);

      const executeTool = createToolExecutor({} as AppRouterInstance, {
        chatId: "background-chat",
        canUseCurrentChat: () => true,
        canUseCurrentPage: () => false,
      });
      const result = await executeTool(name, {}, `tool-${name}`);

      expect(result).toMatchObject({
        kind: "tool_result",
        result: expect.stringContaining("not selected"),
      });
      expect(pageState).not.toHaveBeenCalled();
      expect(navigate).not.toHaveBeenCalled();
      expect(domAction).not.toHaveBeenCalled();
    }
  );

  test("resumes page tools after reselecting a chat without blocking resource tools", async () => {
    let selected = false;
    const canUseCurrentPage = () => selected;
    const executeTool = createToolExecutor({} as AppRouterInstance, {
      chatId: "background-chat",
      canUseCurrentPage,
    });
    expect(createDomActionTool).toHaveBeenLastCalledWith();

    expect(
      await executeTool("get_project_overview", {}, "tool-overview")
    ).toEqual({
      kind: "tool_result",
      result: "project_overview",
    });
    expect(await executeTool("search_api", {}, "tool-search")).toEqual({
      kind: "tool_result",
      result: "search_api",
    });
    expect(
      await executeTool("get_page_state", {}, "tool-page-1")
    ).toMatchObject({
      kind: "tool_result",
      result: expect.stringContaining("not selected"),
    });

    selected = true;
    expect(await executeTool("get_page_state", {}, "tool-page-2")).toEqual({
      kind: "tool_result",
      result: "page_state",
    });
  });

  test("discards a page-state result if its chat is backgrounded during the read", async () => {
    let selected = true;
    let resolveRead: ((result: string) => void) | undefined;
    const pageState = vi.fn(
      () =>
        new Promise<string>((resolve) => {
          resolveRead = resolve;
        })
    );
    vi.mocked(createPageStateTool).mockReturnValue(pageState);
    const executeTool = createToolExecutor({} as AppRouterInstance, {
      chatId: "background-chat",
      canUseCurrentPage: () => selected,
    });

    const result = executeTool("get_page_state", {}, "tool-page");
    expect(pageState).toHaveBeenCalledTimes(1);
    selected = false;
    resolveRead?.("another chat's page");

    await expect(result).resolves.toMatchObject({
      kind: "tool_result",
      result: expect.stringContaining("not selected"),
    });
  });

  test("blocks concurrent page-changing tools across threads", async () => {
    let releaseNavigation: (() => void) | undefined;
    vi.mocked(createNavigateTool).mockImplementation(() => {
      return vi.fn(
        () =>
          new Promise<string>((resolve) => {
            releaseNavigation = () =>
              resolve(
                JSON.stringify({
                  navigated: true,
                  currentPath: "/projects/demo",
                })
              );
          })
      );
    });

    const firstExecutor = createToolExecutor({} as AppRouterInstance, {
      chatId: "thread-1",
    });
    const secondExecutor = createToolExecutor({} as AppRouterInstance, {
      chatId: "thread-2",
    });

    const firstRun = firstExecutor(
      "navigate",
      { path: "/projects/demo" },
      "tool-navigate-1"
    );

    await expect(
      secondExecutor("navigate", { path: "/projects/other" }, "tool-navigate-2")
    ).rejects.toThrow("Another chat is already using a page-changing tool");

    releaseNavigation?.();
    await expect(firstRun).resolves.toEqual({
      kind: "tool_result",
      result: JSON.stringify({
        navigated: true,
        currentPath: "/projects/demo",
      }),
    });
  });
});
