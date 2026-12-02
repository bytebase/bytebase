// @vitest-environment node
import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { AppStoreState } from "@/stores/app/types";
import {
  type Expr,
  ExprSchema,
} from "@/types/proto-es/google/api/expr/v1alpha1/syntax_pb";
import { State } from "@/types/proto-es/v1/common_pb";
import {
  DatabaseMetadataSchema,
  DatabaseSchema$,
  SyncStatus,
} from "@/types/proto-es/v1/database_service_pb";
import { PolicySchema } from "@/types/proto-es/v1/org_policy_service_pb";
import { ProjectSchema } from "@/types/proto-es/v1/project_service_pb";
import { SettingSchema } from "@/types/proto-es/v1/setting_service_pb";
import {
  PlanType,
  SubscriptionSchema,
} from "@/types/proto-es/v1/subscription_service_pb";
import {
  buildMaskingAlgorithm,
  type MaskingDraftAlgorithm,
  summarizeMaskingAlgorithm,
} from "./maskingAlgorithm";
import {
  consumeMaskingRuleDraft,
  excludeUntaggedLevels,
  getMaskingRuleDraft,
  getMaskingRuleDraftSource,
  getMaskingRuleDrafts,
  type MaskingRuleDraft,
  parseMaskingRuleDraftCondition,
  prepareMaskingRuleDraft,
  prepareMaskingRuleDrafts,
  revalidateMaskingRuleDraft,
  revalidateMaskingRuleDrafts,
  validateMaskingRuleDraft,
} from "./maskingRuleDraft";
import type { MaskingRuleEditorSnapshot } from "./maskingRuleDraftTarget";
import type { getMaskingSetup } from "./tools/maskingSetup";

const mocks = vi.hoisted(() => ({
  state: undefined as unknown as AppStoreState,
  getMaskingSetup: vi.fn<typeof getMaskingSetup>(),
  getSetting: vi.fn(),
  getPolicy: vi.fn(),
  getProject: vi.fn(),
  getDatabase: vi.fn(),
  getDatabaseMetadata: vi.fn(),
  batchParse: vi.fn(),
  batchDeparse: vi.fn(),
  getSnapshot: vi.fn(),
  refreshSubscription: vi.fn<AppStoreState["refreshSubscription"]>(),
}));

vi.mock("@/stores/app", () => ({
  useAppStore: { getState: () => mocks.state },
}));
vi.mock("@/api", () => ({
  settingServiceClientConnect: { getSetting: mocks.getSetting },
  orgPolicyServiceClientConnect: { getPolicy: mocks.getPolicy },
  projectServiceClientConnect: { getProject: mocks.getProject },
  databaseServiceClientConnect: {
    getDatabase: mocks.getDatabase,
    getDatabaseMetadata: mocks.getDatabaseMetadata,
  },
  celServiceClientConnect: {
    batchParse: mocks.batchParse,
    batchDeparse: mocks.batchDeparse,
  },
}));
vi.mock("./tools/maskingSetup", () => ({
  getMaskingSetup: mocks.getMaskingSetup,
}));
vi.mock("./maskingRuleDraftTarget", () => ({
  getMaskingRuleEditorSnapshot: mocks.getSnapshot,
}));

const context = {
  workspaceName: "workspaces/example",
  userName: "users/member@example.com",
  chatId: "masking-chat",
};
const project = "projects/example";
const database = "instances/primary/databases/app.v2";
const expression = 'resource.column_name == "email"';
const algorithm: MaskingDraftAlgorithm = {
  kind: "full-mask",
  substitution: "",
};
const input = {
  title: "Mask email",
  condition: expression,
  algorithm,
  scope: { kind: "workspace" },
};
const draftOf = (patch: Partial<MaskingRuleDraft> = {}): MaskingRuleDraft => ({
  title: input.title,
  condition: input.condition,
  algorithm: buildMaskingAlgorithm(algorithm),
  scope: { kind: "workspace" },
  ...patch,
});
const semanticTypeCondition = (id: string) =>
  `resource.tags.bb.semantic_type == ${JSON.stringify(id)}`;
const catalogTags = (semanticTypes: { id: string; title?: string }[]) =>
  create(SettingSchema, {
    name: "settings/CATALOG_TAGS",
    value: {
      value: {
        case: "catalogTags",
        value: {
          semanticTypes,
          levels: [1, 2, 3, 4].map((level) => ({
            level,
            title: `Level ${level}`,
          })),
        },
      },
    },
  });
const editorAlgorithm = { kind: "full-mask" as const, substitution: "" };

const ident = (name: string) =>
  create(ExprSchema, { exprKind: { case: "identExpr", value: { name } } });
const string = (value: string) =>
  create(ExprSchema, {
    exprKind: {
      case: "constExpr",
      value: { constantKind: { case: "stringValue", value } },
    },
  });
const integer = (value: bigint) =>
  create(ExprSchema, {
    exprKind: {
      case: "constExpr",
      value: { constantKind: { case: "int64Value", value } },
    },
  });
const call = (fn: string, args: Expr[], target?: Expr) =>
  create(ExprSchema, {
    exprKind: { case: "callExpr", value: { function: fn, args, target } },
  });
const equals = (factor: string, value: string) =>
  call("_==_", [ident(factor), string(value)]);
const expressions = new Map<string, Expr>();
const useSemanticTypeCondition = (id: string) => {
  const condition = semanticTypeCondition(id);
  expressions.set(condition, equals("resource.tags.bb.semantic_type", id));
  return condition;
};

function allowedSetup(): Awaited<ReturnType<typeof getMaskingSetup>> {
  const maskingRequirement = {
    feature: "FEATURE_DATA_MASKING",
    featureTitle: "Data masking",
    minimumPlan: "ENTERPRISE",
    minimumPlanTitle: "Enterprise",
  };
  const evidence = {
    status: "allowed" as const,
    scope: context.workspaceName,
    requiredPermissions: [],
    missingPermissions: [],
  };
  return {
    source: "frontend-permission-check",
    justInTime: {
      enabled: false,
      feature: "unavailable",
      featureRequirement: {
        ...maskingRequirement,
        feature: "FEATURE_JIT",
        featureTitle: "Just-in-Time Access",
      },
      create: evidence,
      eligible: false,
      exemptionFallback: false,
    },
    subscription: {
      status: "available",
      plan: "ENTERPRISE",
      planTitle: "Enterprise",
      expired: false,
    },
    featureRequirements: {
      masking: maskingRequirement,
      classification: {
        ...maskingRequirement,
        feature: "FEATURE_DATA_CLASSIFICATION",
        featureTitle: "Data classification",
      },
      catalogMasking: maskingRequirement,
    },
    features: {
      masking: "available",
      classification: "available",
      catalogMasking: "unknown",
    },
    steps: [
      {
        id: "catalog-tags",
        readAccess: evidence,
        configure: evidence,
      },
      {
        id: "global-masking",
        readAccess: evidence,
        configure: evidence,
        additionalRequirements: [
          {
            ...evidence,
            source: "backend",
            permission: "bb.policies.createMaskingRulePolicy",
            condition: "when-policy-missing",
          },
        ],
      },
    ],
  };
}

beforeEach(() => {
  vi.clearAllMocks();
  vi.useFakeTimers();
  vi.setSystemTime(new Date("2026-11-06T00:00:00Z"));
  mocks.state = {
    currentUser: { name: context.userName },
    serverInfo: { workspace: context.workspaceName },
    subscription: create(SubscriptionSchema, { plan: PlanType.ENTERPRISE }),
    refreshSubscription: mocks.refreshSubscription,
  } as unknown as AppStoreState;
  mocks.refreshSubscription.mockImplementation(
    async () => mocks.state.subscription
  );
  mocks.getMaskingSetup.mockResolvedValue(allowedSetup());
  mocks.getSetting.mockResolvedValue(
    catalogTags([
      { id: "bb.email", title: "Email" },
      { id: "example.email", title: "Example email" },
    ])
  );
  mocks.getPolicy.mockResolvedValue(
    create(PolicySchema, {
      policy: { case: "maskingRulePolicy", value: { rules: [] } },
    })
  );
  mocks.getProject.mockResolvedValue(
    create(ProjectSchema, { name: project, state: State.ACTIVE })
  );
  mocks.getDatabase.mockResolvedValue(
    create(DatabaseSchema$, {
      name: database,
      project,
      state: State.ACTIVE,
    })
  );
  mocks.getSnapshot.mockResolvedValue(undefined);
  expressions.clear();
  expressions.set(expression, equals("resource.column_name", "email"));
  mocks.batchParse.mockImplementation(async ({ expressions: values }) => ({
    expressions: values.map((value: string) => {
      const parsed = expressions.get(value);
      if (!parsed) throw new Error(`Unexpected CEL fixture: ${value}`);
      return parsed;
    }),
  }));
  mocks.batchDeparse.mockImplementation(async ({ expressions: values }) => ({
    expressions: values.map((value: Expr) => {
      const text = `converted-${expressions.size}`;
      expressions.set(text, value);
      return text;
    }),
  }));
});

afterEach(() => {
  vi.useRealTimers();
});

describe("masking rule drafts", () => {
  describe("exact target verification", () => {
    const condition =
      'resource.table_name == "staff" && resource.column_name == "email"';
    const exact = () => ({
      ...input,
      condition,
      scope: { kind: "database", project, database },
    });

    beforeEach(() => {
      expressions.set(
        condition,
        call("_&&_", [
          equals("resource.table_name", "staff"),
          equals("resource.column_name", "email"),
        ])
      );
      mocks.getDatabase.mockResolvedValue(
        create(DatabaseSchema$, {
          name: database,
          project,
          state: State.ACTIVE,
          syncStatus: SyncStatus.OK,
          successfulSyncTime: timestampFromDate(new Date()),
        })
      );
      mocks.getDatabaseMetadata.mockResolvedValue(
        create(DatabaseMetadataSchema, {
          name: `${database}/metadata`,
          schemas: [
            {
              name: "public",
              tables: [{ name: "staff", columns: [{ name: "email" }] }],
            },
          ],
        })
      );
    });

    it("automatically checks the exact target before returning a usable draft", async () => {
      const result = await prepareMaskingRuleDraft(exact(), context);

      expect(result).toMatchObject({
        draftId: expect.any(String),
        targetEvidence: {
          status: "found",
          database,
          target: { table: "staff", column: "email" },
        },
      });
      expect(mocks.getDatabaseMetadata).toHaveBeenCalledWith(
        expect.objectContaining({
          name: `${database}/metadata`,
          filter: 'table.contains("staff")',
          limit: 20,
        }),
        expect.anything()
      );
      expect(mocks.getDatabase).toHaveBeenCalledTimes(1);
    });

    it("requires clarification rather than returning a draft for an unmatched exact target", async () => {
      mocks.getDatabaseMetadata.mockResolvedValue(
        create(DatabaseMetadataSchema, {
          name: `${database}/metadata`,
          schemas: [],
        })
      );

      await expect(
        prepareMaskingRuleDraft(exact(), context)
      ).rejects.toMatchObject({
        targetEvidence: [
          expect.objectContaining({
            status: "no-current-match",
            target: { table: "staff", column: "email" },
          }),
        ],
      });
    });

    it("allows an explicitly acknowledged future target without persisting the acknowledgment", async () => {
      mocks.getDatabaseMetadata.mockResolvedValue(
        create(DatabaseMetadataSchema, {
          name: `${database}/metadata`,
          schemas: [],
        })
      );

      const result = await prepareMaskingRuleDraft(
        { ...exact(), allowUnmatchedTarget: true },
        context
      );

      expect(result).toMatchObject({
        draftId: expect.any(String),
        targetEvidence: { status: "no-current-match" },
      });
      expect(result.draft).not.toHaveProperty("allowUnmatchedTarget");
      expect(getMaskingRuleDraft(result.draftId, context)).not.toHaveProperty(
        "allowUnmatchedTarget"
      );
    });

    it("retains an unverified target without treating a denied metadata read as absence", async () => {
      mocks.getDatabaseMetadata.mockRejectedValue(
        new ConnectError("denied", Code.PermissionDenied)
      );

      expect(await prepareMaskingRuleDraft(exact(), context)).toMatchObject({
        draftId: expect.any(String),
        targetEvidence: { status: "unverified" },
      });
    });

    it("shares a metadata read within a batch and returns evidence for every rule", async () => {
      const result = await prepareMaskingRuleDrafts(
        { rules: [exact(), { ...exact(), title: "Another mask" }] },
        context
      );

      expect(result).toMatchObject({
        targetEvidence: [{ status: "found" }, { status: "found" }],
      });
      expect(mocks.getDatabaseMetadata).toHaveBeenCalledTimes(1);
    });

    it("does not return a partial batch when an exact target needs clarification", async () => {
      const missing = 'resource.table_name == "missing"';
      expressions.set(missing, equals("resource.table_name", "missing"));
      mocks.getDatabaseMetadata.mockImplementation(
        async ({ filter }: { filter: string }) =>
          create(DatabaseMetadataSchema, {
            name: `${database}/metadata`,
            schemas:
              filter === 'table.contains("staff")'
                ? [
                    {
                      name: "public",
                      tables: [{ name: "staff", columns: [{ name: "email" }] }],
                    },
                  ]
                : [],
          })
      );

      await expect(
        prepareMaskingRuleDrafts(
          { rules: [exact(), { ...exact(), condition: missing }] },
          context
        )
      ).rejects.toMatchObject({
        targetEvidence: [
          expect.objectContaining({
            status: "no-current-match",
            target: { table: "missing" },
          }),
        ],
      });
    });

    it("rejects a malformed unmatched-target acknowledgment", async () => {
      await expect(
        prepareMaskingRuleDraft(
          { ...exact(), allowUnmatchedTarget: "true" },
          context
        )
      ).rejects.toThrow();
    });
  });

  it.each([
    {
      condition:
        'resource.table_name == "staff" && resource.column_name == "email"',
      ast: call("_&&_", [
        equals("resource.table_name", "staff"),
        equals("resource.column_name", "email"),
      ]),
      args: [
        {
          type: "Condition",
          operator: "_==_",
          args: ["resource.table_name", "staff"],
        },
        {
          type: "Condition",
          operator: "_==_",
          args: ["resource.column_name", "email"],
        },
      ],
    },
    {
      condition: 'resource.table_name == "staff"',
      ast: equals("resource.table_name", "staff"),
      args: [
        {
          type: "Condition",
          operator: "_==_",
          args: ["resource.table_name", "staff"],
        },
      ],
    },
    {
      condition:
        'resource.environment_id == "prod" && resource.column_name == "email"',
      ast: call("_&&_", [
        equals("resource.environment_id", "prod"),
        equals("resource.column_name", "email"),
      ]),
      args: [
        {
          type: "Condition",
          operator: "_==_",
          args: ["resource.environment_id", "prod"],
        },
        {
          type: "Condition",
          operator: "_==_",
          args: ["resource.column_name", "email"],
        },
      ],
    },
    {
      condition: "resource.tags.bb.level >= 3",
      ast: call("_>=_", [ident("resource.tags.bb.level"), integer(3n)]),
      args: [
        {
          type: "Condition",
          operator: "_>=_",
          args: ["resource.tags.bb.level", 3],
        },
      ],
    },
    {
      condition: 'resource.schema_name == "public"',
      ast: equals("resource.schema_name", "public"),
      args: [
        {
          type: "Condition",
          operator: "_==_",
          args: ["resource.schema_name", "public"],
        },
      ],
    },
    {
      condition: 'resource.tags.bb.semantic_type == "bb.email"',
      ast: equals("resource.tags.bb.semantic_type", "bb.email"),
      args: [
        {
          type: "Condition",
          operator: "_==_",
          args: ["resource.tags.bb.semantic_type", "bb.email"],
        },
      ],
    },
  ])(
    "preserves the confirmed resource predicate: $condition",
    async ({ condition, ast, args }) => {
      expressions.set(condition, ast);

      const { draft } = await prepareMaskingRuleDraft(
        { ...input, condition },
        context
      );

      expect(draft.scope).toEqual({ kind: "workspace" });
      expect(await parseMaskingRuleDraftCondition(draft.condition)).toEqual({
        type: "ConditionGroup",
        operator: "_&&_",
        args,
      });
    }
  );

  it("prepares full-email and partial-name rules together without reading catalog tags", async () => {
    const nameCondition = 'resource.column_name == "name"';
    expressions.set(nameCondition, equals("resource.column_name", "name"));

    const { draftId, drafts } = await prepareMaskingRuleDrafts(
      {
        rules: [
          input,
          {
            ...input,
            title: "Partially mask name",
            condition: nameCondition,
            algorithm: { kind: "default-partial-mask" },
          },
        ],
      },
      context
    );

    expect(
      drafts.map((draft) => summarizeMaskingAlgorithm(draft.algorithm))
    ).toEqual([algorithm, { kind: "default-partial-mask" }]);
    expect(getMaskingRuleDrafts(draftId, context)).toEqual(drafts);
    expect(mocks.getSetting).not.toHaveBeenCalled();
    expect(
      await parseMaskingRuleDraftCondition(drafts[0].condition)
    ).toMatchObject({
      args: [{ args: ["resource.column_name", "email"] }],
    });
    expect(
      await parseMaskingRuleDraftCondition(drafts[1].condition)
    ).toMatchObject({
      args: [{ args: ["resource.column_name", "name"] }],
    });
  });

  it("generates a local SHA-256 salt once per proposal and keeps it on revalidation", async () => {
    const sha256 = { ...input, algorithm: { kind: "sha256-mask" } };
    const saltOf = (draft: MaskingRuleDraft) =>
      draft.algorithm.mask.case === "sha256Mask"
        ? draft.algorithm.mask.value.salt
        : undefined;
    const { draftId, drafts } = await prepareMaskingRuleDrafts(
      { rules: [sha256, sha256] },
      context
    );
    const salts = drafts.map(saltOf);
    expect(salts[0]).toBeTruthy();
    expect(salts[1]).toBeTruthy();
    expect(salts[0]).not.toBe(salts[1]);
    const revalidated = await revalidateMaskingRuleDrafts(draftId, context);
    expect(revalidated.map(saltOf)).toEqual(salts);
  });

  describe("untagged level bounds", () => {
    const level = "resource.tags.bb.level";
    const condition = (operator: string, value: number) => ({
      type: "Condition",
      operator,
      args: [level, value],
    });

    it.each(["_<_", "_<=_"])(
      "bounds an upper %s level comparison below by level > 0",
      (operator) => {
        expect(
          excludeUntaggedLevels({
            type: "ConditionGroup",
            operator: "_&&_",
            args: [condition(operator, 2)],
          } as never)
        ).toEqual({
          type: "ConditionGroup",
          operator: "_&&_",
          args: [
            {
              type: "ConditionGroup",
              operator: "_&&_",
              args: [condition("_>_", 0), condition(operator, 2)],
            },
          ],
        });
      }
    );

    it.each([
      ["_>_", 0],
      ["_>=_", 1],
    ])(
      "does not duplicate an enclosing conjunction's %s %i floor, even inside OR",
      (operator, value) => {
        const guarded = {
          type: "ConditionGroup",
          operator: "_&&_",
          args: [
            condition(operator, value),
            {
              type: "ConditionGroup",
              operator: "_||_",
              args: [
                condition("_<=_", 2),
                {
                  type: "Condition",
                  operator: "_==_",
                  args: ["resource.column_name", "email"],
                },
              ],
            },
          ],
        };
        expect(excludeUntaggedLevels(guarded as never)).toEqual(guarded);
      }
    );

    it("leaves lower bounds, equality, and other factors unchanged", () => {
      const expr = {
        type: "ConditionGroup",
        operator: "_||_",
        args: [
          condition("_>=_", 3),
          condition("_==_", 0),
          {
            type: "Condition",
            operator: "_<_",
            args: ["statement.affected_rows", 10],
          },
        ],
      };
      expect(excludeUntaggedLevels(expr as never)).toEqual(expr);
    });

    it("emits the bounded condition in the prepared draft", async () => {
      const raw = "resource.tags.bb.level <= 2";
      expressions.set(raw, call("_<=_", [ident(level), integer(2n)]));

      const { draft } = await prepareMaskingRuleDraft(
        { ...input, condition: raw },
        context
      );

      expect(draft.condition).not.toBe(raw);
      expect(await parseMaskingRuleDraftCondition(draft.condition)).toEqual({
        type: "ConditionGroup",
        operator: "_&&_",
        args: [condition("_>_", 0), condition("_<=_", 2)],
      });
      expect(mocks.getSetting).not.toHaveBeenCalled();
    });
  });

  it("prepares all proposals atomically under one identity-bound, one-use ID", async () => {
    const { draftId, drafts } = await prepareMaskingRuleDrafts(
      { rules: [input, { ...input, title: "Second rule" }] },
      context
    );
    expect(drafts).toHaveLength(2);
    expect(getMaskingRuleDrafts(draftId, context)).toEqual(drafts);
    expect(getMaskingRuleDraft(draftId, context)).toEqual(drafts[0]);
    const revalidated = await revalidateMaskingRuleDrafts(draftId, context);
    expect(revalidated).toHaveLength(2);
    expect(getMaskingRuleDrafts(draftId, context)).toEqual(revalidated);
    expect(getMaskingRuleDraft(draftId, context)).toEqual(revalidated[0]);
    revalidated[0].title = "Mutated outside registry";
    expect(getMaskingRuleDraft(draftId, context)?.title).toBe("Mask email");
    expect(
      getMaskingRuleDrafts(draftId, { ...context, chatId: "other" })
    ).toBeUndefined();
    consumeMaskingRuleDraft(draftId, context);
    expect(getMaskingRuleDrafts(draftId, context)).toBeUndefined();
  });

  it("normalizes each batch scope before comparing confirmed scopes", async () => {
    const { drafts } = await prepareMaskingRuleDrafts(
      {
        rules: [
          {
            ...input,
            scope: { kind: "workspace", project: "", database: "" },
          },
          { ...input, title: "Second rule" },
        ],
      },
      context
    );

    expect(drafts.map((draft) => draft.scope)).toEqual([
      { kind: "workspace" },
      { kind: "workspace" },
    ]);
  });

  it("provides consistent single and batch reads when revalidating a singleton", async () => {
    const { draftId, draft } = await prepareMaskingRuleDraft(input, context);
    expect(getMaskingRuleDrafts(draftId, context)).toEqual([draft]);
    const revalidated = await revalidateMaskingRuleDraft(draftId, context);
    expect(getMaskingRuleDraft(draftId, context)).toEqual(revalidated);
    expect(getMaskingRuleDrafts(draftId, context)).toEqual([revalidated]);
    expect(await revalidateMaskingRuleDrafts(draftId, context)).toHaveLength(1);
  });

  it("allows reviewing a removed semantic type only so the member can replace it", async () => {
    const proposal = draftOf({
      condition: useSemanticTypeCondition("removed"),
    });
    await expect(validateMaskingRuleDraft(proposal, context)).rejects.toThrow(
      /semantic type/i
    );
    await expect(
      validateMaskingRuleDraft(proposal, context, { purpose: "review" })
    ).resolves.toMatchObject({ title: proposal.title });
    const setup = allowedSetup();
    setup.steps[1].configure = {
      ...setup.steps[1].configure,
      status: "denied",
    };
    mocks.getMaskingSetup.mockResolvedValue(setup);
    await expect(
      validateMaskingRuleDraft(proposal, context, { purpose: "review" })
    ).rejects.toThrow(/permission/i);
  });

  it("does not duplicate scoped equality conjuncts when queue drafts are repeatedly validated", async () => {
    let draft = await validateMaskingRuleDraft(
      draftOf({ scope: { kind: "database", database, project } }),
      context
    );
    const original = await parseMaskingRuleDraftCondition(draft.condition);
    for (let index = 0; index < 3; index++) {
      draft = await validateMaskingRuleDraft(draft, context, {
        purpose: "review",
      });
      expect(await parseMaskingRuleDraftCondition(draft.condition)).toEqual(
        original
      );
    }
  });

  it("keeps an independent project restriction when the same equality appears only inside OR", async () => {
    const condition =
      'resource.project_id == "example" || resource.column_name == "email"';
    expressions.set(
      condition,
      call("_||_", [
        equals("resource.project_id", "example"),
        equals("resource.column_name", "email"),
      ])
    );
    const draft = await validateMaskingRuleDraft(
      draftOf({ condition, scope: { kind: "project", project } }),
      context
    );
    const parsed = await parseMaskingRuleDraftCondition(draft.condition);
    expect(parsed).toMatchObject({
      operator: "_&&_",
      args: [
        {
          type: "Condition",
          operator: "_==_",
          args: ["resource.project_id", "example"],
        },
        { type: "ConditionGroup", operator: "_||_" },
      ],
    });
    const repeated = await validateMaskingRuleDraft(draft, context);
    expect(await parseMaskingRuleDraftCondition(repeated.condition)).toEqual(
      parsed
    );
  });

  it.each(
    [
      [],
      [input],
      Array.from({ length: 11 }, () => input),
      [input, { ...input, algorithm: { kind: "unsupported" } }],
      [input, { ...input, scope: { kind: "project", project } }],
    ].map((rules) => [rules])
  )("rejects an invalid batch without partial delivery: %j", async (rules) => {
    await expect(
      prepareMaskingRuleDrafts({ rules }, context)
    ).rejects.toThrow();
  });

  it("does not prepare a batch over an active editor", async () => {
    mocks.getSnapshot.mockResolvedValue({ sessionId: "active", revision: "1" });
    await expect(
      prepareMaskingRuleDrafts({ rules: [input, input] }, context)
    ).rejects.toThrow(/editor/i);
    expect(mocks.getMaskingSetup).not.toHaveBeenCalled();
  });
  it("prepares a bounded unsaved rule with its algorithm", async () => {
    const { draftId, draft } = await prepareMaskingRuleDraft(input, context);

    expect(draftId).toBeTruthy();
    expect(draft).toMatchObject({
      title: "Mask email",
      scope: { kind: "workspace" },
    });
    expect(summarizeMaskingAlgorithm(draft.algorithm)).toEqual(algorithm);
    expect(getMaskingRuleDraft(draftId, context)).toEqual(draft);
    draft.title = "Mutated outside registry";
    expect(getMaskingRuleDraft(draftId, context)?.title).toBe("Mask email");
  });

  it.each([
    {
      scope: { kind: "workspace", project: "", database: "" },
      expected: { kind: "workspace" },
    },
    {
      scope: { kind: "project", project, database: "" },
      expected: { kind: "project", project },
    },
  ])(
    "normalizes empty optional scope fields for $scope.kind rules",
    async ({ scope, expected }) => {
      const { draft } = await prepareMaskingRuleDraft(
        { ...input, scope },
        context
      );

      expect(draft.scope).toEqual(expected);
    }
  );

  it.each([
    { title: "" },
    { title: "x".repeat(201) },
    { condition: "x".repeat(20_001) },
    { condition: "resource.column_name\0" },
    { algorithm: undefined },
    { algorithm: { kind: "full-mask", substitution: "x".repeat(17) } },
    { algorithm: { kind: "sha256-mask", salt: "from-model" } },
    { semanticType: "bb.email" },
    { scope: { kind: "project", project: "projects/-" } },
    { scope: { kind: "project", project: "" } },
    { scope: { kind: "database", project: "", database } },
    { scope: { kind: "database", project, database: "" } },
  ])("rejects malformed or oversized proposal fields: %j", async (patch) => {
    await expect(
      prepareMaskingRuleDraft({ ...input, ...patch }, context)
    ).rejects.toThrow();
  });

  it.each([
    { ...input, unexpected: true },
    { ...input, scope: { kind: "workspace", project } },
    { ...input, scope: { kind: "project", project, database } },
    { ...input, scope: { kind: "database", project, database, mode: "mask" } },
    { ...input, scope: { kind: "workspace", project: null } },
    { ...input, scope: { kind: "workspace", database: false } },
    { ...input, scope: { kind: "workspace", project: " " } },
    { ...input, scope: { kind: "project", project, database: null } },
    { ...input, scope: { kind: "project", project, database: false } },
    { ...input, scope: { kind: "project", project, database: " " } },
    { ...input, scope: { kind: "workspace", unexpected: "" } },
  ])(
    "rejects unexpected draft or scope fields rather than widening scope: %j",
    async (raw) => {
      await expect(prepareMaskingRuleDraft(raw, context)).rejects.toThrow(
        /unexpected/i
      );
    }
  );

  it("rejects lowerAscii rather than silently falling back to raw CEL", async () => {
    const condition = 'resource.column_name.lowerAscii() == "email"';
    expressions.set(
      condition,
      call("_==_", [
        call("lowerAscii", [], ident("resource.column_name")),
        string("email"),
      ])
    );

    await expect(
      prepareMaskingRuleDraft({ ...input, condition }, context)
    ).rejects.toThrow(/selector/i);
  });

  it("rejects a type coercion that would change the proposed condition", async () => {
    const condition = 'resource.tags.bb.level == "confidential"';
    expressions.set(
      condition,
      equals("resource.tags.bb.level", "confidential")
    );

    await expect(parseMaskingRuleDraftCondition(condition)).rejects.toThrow();
  });

  it("rejects a conversion that drops the independently constructed scope", async () => {
    mocks.batchDeparse.mockImplementation(async ({ expressions: values }) => ({
      expressions: values.map(() => expression),
    }));

    await expect(
      prepareMaskingRuleDraft(
        { ...input, scope: { kind: "project", project } },
        context
      )
    ).rejects.toThrow(/conversion/i);
  });

  it("rejects a changed CEL roundtrip", async () => {
    const changed = 'resource.column_name == "other"';
    expressions.set(changed, equals("resource.column_name", "other"));
    mocks.batchDeparse.mockResolvedValue({ expressions: [changed] });

    await expect(parseMaskingRuleDraftCondition(expression)).rejects.toThrow(
      /conversion/i
    );
  });

  it("requires verified global-masking read permission", async () => {
    const setup = allowedSetup();
    setup.steps[1].readAccess = {
      ...setup.steps[1].readAccess,
      status: "unknown",
    };
    mocks.getMaskingSetup.mockResolvedValue(setup);

    await expect(prepareMaskingRuleDraft(input, context)).rejects.toThrow(
      /permission/i
    );
  });

  it("requires catalog-tags read permission only for a tag-value predicate", async () => {
    const setup = allowedSetup();
    setup.steps[0].readAccess = {
      ...setup.steps[0].readAccess,
      status: "unknown",
    };
    mocks.getMaskingSetup.mockResolvedValue(setup);

    await expect(
      prepareMaskingRuleDraft(input, context)
    ).resolves.toBeDefined();
    await expect(
      prepareMaskingRuleDraft(
        { ...input, condition: useSemanticTypeCondition("bb.email") },
        context
      )
    ).rejects.toThrow(/permission/i);
    expect(mocks.getSetting).not.toHaveBeenCalled();
  });

  it("does not accept a semantic type when catalog tags cannot be observed", async () => {
    mocks.getSetting.mockRejectedValue(new Error("Settings unavailable"));
    await expect(
      prepareMaskingRuleDraft(
        { ...input, condition: useSemanticTypeCondition("bb.email") },
        context
      )
    ).rejects.toThrow();
  });

  it("does not accept a raw expression when parsing fails", async () => {
    mocks.batchParse.mockResolvedValue({ expressions: [create(ExprSchema)] });
    await expect(prepareMaskingRuleDraft(input, context)).rejects.toThrow(
      /parsed/i
    );
  });

  it.each(["denied", "unknown"] as const)(
    "rejects %s configuration permission evidence",
    async (status) => {
      const setup = allowedSetup();
      setup.steps[1].configure = { ...setup.steps[1].configure, status };
      mocks.getMaskingSetup.mockResolvedValue(setup);

      await expect(prepareMaskingRuleDraft(input, context)).rejects.toThrow(
        /permission/i
      );
    }
  );

  it.each([
    [1, "readAccess", "bb.policies.getMaskingRulePolicy", "denied"],
    [1, "readAccess", "bb.policies.getMaskingRulePolicy", "unknown"],
    [1, "configure", "bb.policies.updateMaskingRulePolicy", "denied"],
    [1, "configure", "bb.policies.updateMaskingRulePolicy", "unknown"],
    [0, "readAccess", "bb.settings.get", "denied"],
    [0, "readAccess", "bb.settings.get", "unknown"],
  ] as const)(
    "identifies scope, required and missing permissions for %s %s %s %s",
    async (index, access, permission, status) => {
      const setup = allowedSetup();
      setup.steps[index][access] = {
        ...setup.steps[index][access],
        requiredPermissions: [permission],
        missingPermissions: status === "denied" ? [permission] : [],
        status,
      };
      mocks.getMaskingSetup.mockResolvedValue(setup);

      const result = prepareMaskingRuleDraft(
        index === 0
          ? { ...input, condition: useSemanticTypeCondition("bb.email") }
          : input,
        context
      );
      await expect(result).rejects.toThrow(`Permission status: ${status}`);
      await expect(result).rejects.toThrow(`Scope: ${context.workspaceName}`);
      await expect(result).rejects.toThrow(
        `Required permissions: ${permission}`
      );
      await expect(result).rejects.toThrow(
        `Missing permissions: ${status === "denied" ? permission : "unverified"}`
      );
    }
  );

  it.each(["unavailable", "unknown"] as const)(
    "rejects %s masking feature evidence",
    async (status) => {
      const setup = allowedSetup();
      setup.features.masking = status;
      mocks.getMaskingSetup.mockResolvedValue(setup);

      await expect(prepareMaskingRuleDraft(input, context)).rejects.toThrow(
        /feature/i
      );
    }
  );

  it("accepts a semantic type ID from fresh catalog tags", async () => {
    await expect(
      prepareMaskingRuleDraft(
        { ...input, condition: useSemanticTypeCondition("example.email") },
        context
      )
    ).resolves.toBeDefined();
    expect(mocks.getSetting).toHaveBeenCalledWith(
      expect.objectContaining({ name: "settings/CATALOG_TAGS" }),
      expect.anything()
    );
  });

  it("rejects a semantic type absent from fresh catalog tags", async () => {
    await expect(
      prepareMaskingRuleDraft(
        { ...input, condition: useSemanticTypeCondition("example.missing") },
        context
      )
    ).rejects.toThrow(/semantic type/i);
  });

  it("rejects an undefined level for preparation but allows review", async () => {
    const condition = "resource.tags.bb.level == 7";
    expressions.set(
      condition,
      call("_==_", [ident("resource.tags.bb.level"), integer(7n)])
    );

    await expect(
      prepareMaskingRuleDraft({ ...input, condition }, context)
    ).rejects.toThrow(/level 7/i);
    await expect(
      validateMaskingRuleDraft(draftOf({ condition }), context, {
        purpose: "review",
      })
    ).resolves.toBeDefined();
  });

  it.each(["denied", "unknown"] as const)(
    "identifies %s create permission when the masking policy does not exist",
    async (status) => {
      mocks.getPolicy.mockRejectedValue(
        new ConnectError("missing", Code.NotFound)
      );
      const setup = allowedSetup();
      const requirement = setup.steps[1].additionalRequirements![0];
      if (requirement.source !== "backend") throw new Error("fixture");
      requirement.status = status;
      requirement.requiredPermissions = ["bb.policies.createMaskingRulePolicy"];
      requirement.missingPermissions =
        status === "denied" ? ["bb.policies.createMaskingRulePolicy"] : [];
      mocks.getMaskingSetup.mockResolvedValue(setup);

      const result = prepareMaskingRuleDraft(input, context);
      await expect(result).rejects.toThrow(`Permission status: ${status}`);
      await expect(result).rejects.toThrow(`Scope: ${context.workspaceName}`);
      await expect(result).rejects.toThrow(
        "Required permissions: bb.policies.createMaskingRulePolicy"
      );
    }
  );

  it("retains table predicates and conjoins database scope outside an OR on refresh", async () => {
    const condition =
      'resource.table_name == "staff" && (resource.column_name == "email" || resource.project_id == "other")';
    expressions.set(
      condition,
      call("_&&_", [
        equals("resource.table_name", "staff"),
        call("_||_", [
          equals("resource.column_name", "email"),
          equals("resource.project_id", "other"),
        ]),
      ])
    );
    const { draftId, draft } = await prepareMaskingRuleDraft(
      { ...input, condition, scope: { kind: "database", database, project } },
      context
    );
    const parsed = await parseMaskingRuleDraftCondition(draft.condition);

    expect(parsed).toEqual({
      type: "ConditionGroup",
      operator: "_&&_",
      args: [
        {
          type: "Condition",
          operator: "_==_",
          args: ["resource.project_id", "example"],
        },
        {
          type: "Condition",
          operator: "_==_",
          args: ["resource.instance_id", "primary"],
        },
        {
          type: "Condition",
          operator: "_==_",
          args: ["resource.database_name", "app.v2"],
        },
        {
          type: "Condition",
          operator: "_==_",
          args: ["resource.table_name", "staff"],
        },
        {
          type: "ConditionGroup",
          operator: "_||_",
          args: [
            {
              type: "Condition",
              operator: "_==_",
              args: ["resource.column_name", "email"],
            },
            {
              type: "Condition",
              operator: "_==_",
              args: ["resource.project_id", "other"],
            },
          ],
        },
      ],
    });
    const refreshed = await revalidateMaskingRuleDraft(draftId, context);
    expect(await parseMaskingRuleDraftCondition(refreshed.condition)).toEqual(
      parsed
    );
  });

  it.each(["other-project", "deleted-database", "deleted-project"])(
    "rejects fresh scope metadata with %s",
    async (failure) => {
      if (failure === "deleted-project")
        mocks.getProject.mockResolvedValue(
          create(ProjectSchema, { name: project, state: State.DELETED })
        );
      else
        mocks.getDatabase.mockResolvedValue(
          create(DatabaseSchema$, {
            name: database,
            project: failure === "other-project" ? "projects/other" : project,
            state:
              failure === "deleted-database" ? State.DELETED : State.ACTIVE,
          })
        );

      await expect(
        prepareMaskingRuleDraft(
          {
            ...input,
            scope: { kind: "database", database, project },
          },
          context
        )
      ).rejects.toThrow();
    }
  );

  it("revalidates fresh permission evidence instead of reusing the preparation verdict", async () => {
    const { draftId } = await prepareMaskingRuleDraft(input, context);
    const setup = allowedSetup();
    setup.steps[1].configure = {
      ...setup.steps[1].configure,
      status: "denied",
    };
    mocks.getMaskingSetup.mockResolvedValue(setup);

    await expect(revalidateMaskingRuleDraft(draftId, context)).rejects.toThrow(
      /permission/i
    );
  });

  it.each(["unavailable", "failed"])(
    "does not reuse cached entitlement when click-time subscription refresh is %s",
    async (failure) => {
      const { draftId } = await prepareMaskingRuleDraft(input, context);
      if (failure === "unavailable")
        mocks.refreshSubscription.mockResolvedValue(undefined);
      else mocks.refreshSubscription.mockRejectedValue(new Error("network"));

      await expect(
        revalidateMaskingRuleDraft(draftId, context)
      ).rejects.toThrow(/feature.*unverified/i);
      expect(getMaskingRuleDraft(draftId, context)).toBeDefined();
    }
  );

  it("rejects a feature revoked by the fresh click-time subscription", async () => {
    mocks.getMaskingSetup.mockImplementation(async () => {
      const setup = allowedSetup();
      if (mocks.state.subscription?.plan === PlanType.FREE)
        setup.features.masking = "unavailable";
      return setup;
    });
    const { draftId } = await prepareMaskingRuleDraft(input, context);
    mocks.refreshSubscription.mockImplementation(async () => {
      const subscription = create(SubscriptionSchema, { plan: PlanType.FREE });
      mocks.state = { ...mocks.state, subscription };
      return subscription;
    });

    await expect(revalidateMaskingRuleDraft(draftId, context)).rejects.toThrow(
      /feature/i
    );
  });

  it("rejects an actor change while click-time subscription refresh is pending", async () => {
    const { draftId } = await prepareMaskingRuleDraft(input, context);
    mocks.refreshSubscription.mockImplementation(async () => {
      mocks.state = {
        ...mocks.state,
        currentUser: {
          name: "users/other@example.com",
        } as AppStoreState["currentUser"],
      };
      return mocks.state.subscription;
    });

    await expect(revalidateMaskingRuleDraft(draftId, context)).rejects.toThrow(
      /context/i
    );
  });

  it("rejects a semantic type removed after preparation", async () => {
    const { draftId } = await prepareMaskingRuleDraft(
      { ...input, condition: useSemanticTypeCondition("example.email") },
      context
    );
    mocks.getSetting.mockResolvedValue(catalogTags([]));
    await expect(revalidateMaskingRuleDraft(draftId, context)).rejects.toThrow(
      /semantic type/i
    );
  });

  it("rejects a database moved out of the project after preparation", async () => {
    const { draftId } = await prepareMaskingRuleDraft(
      {
        ...input,
        scope: { kind: "database", database, project },
      },
      context
    );
    mocks.getDatabase.mockResolvedValue(
      create(DatabaseSchema$, {
        name: database,
        project: "projects/other",
        state: State.ACTIVE,
      })
    );
    await expect(revalidateMaskingRuleDraft(draftId, context)).rejects.toThrow(
      /outside the project/i
    );
  });

  it("expires the registry after 30 minutes and binds it to actor, workspace, and chat", async () => {
    const { draftId } = await prepareMaskingRuleDraft(input, context);
    for (const changed of [
      { userName: "users/other@example.com" },
      { workspaceName: "workspaces/other" },
      { chatId: "other-chat" },
    ]) {
      const otherContext = { ...context, ...changed };
      expect(getMaskingRuleDraft(draftId, otherContext)).toBeUndefined();
      consumeMaskingRuleDraft(draftId, otherContext);
      expect(getMaskingRuleDraft(draftId, context)).toBeDefined();
    }
    vi.advanceTimersByTime(30 * 60 * 1000);
    expect(getMaskingRuleDraft(draftId, context)).toBeUndefined();
    await expect(
      revalidateMaskingRuleDraft(draftId, context)
    ).rejects.toThrow();
  });

  it("consumes only the matching draft", async () => {
    const { draftId } = await prepareMaskingRuleDraft(input, context);
    consumeMaskingRuleDraft(draftId, context);
    expect(getMaskingRuleDraft(draftId, context)).toBeUndefined();
  });

  it("captures an editor source once and rejects a source from another chat", async () => {
    const source: MaskingRuleEditorSnapshot = {
      sessionId: "editor-session",
      revision: "1",
      title: "Original",
      condition: expression,
      algorithm: editorAlgorithm,
      chatId: context.chatId,
    };
    mocks.getSnapshot.mockResolvedValue(source);
    const { draftId } = await prepareMaskingRuleDraft(input, context);
    mocks.getSnapshot.mockResolvedValue({ ...source, revision: "2" });
    await revalidateMaskingRuleDraft(draftId, context);
    expect(getMaskingRuleDraftSource(draftId, context)).toEqual(source);
    mocks.getSnapshot.mockResolvedValue({ ...source, chatId: "other-chat" });
    await expect(prepareMaskingRuleDraft(input, context)).rejects.toThrow(
      /chat/i
    );
  });

  it.each([undefined, "create"] as const)(
    "preserves new-rule preparation with editor mode %s",
    async (mode) => {
      mocks.getSnapshot.mockResolvedValue({
        sessionId: "new-editor",
        revision: "1",
        mode,
        title: "New email rule",
        condition: expression,
        algorithm: editorAlgorithm,
      });

      const { draftId } = await prepareMaskingRuleDraft(input, context);
      expect(getMaskingRuleDraft(draftId, context)).toBeDefined();
    }
  );

  it.each([false, true])(
    "rejects preparing a full-rule draft from an existing-rule editor with source matching %s",
    async (requireSourceMatch) => {
      const source: MaskingRuleEditorSnapshot = {
        sessionId: "existing-editor",
        revision: "1",
        mode: "edit",
        title: "Existing email rule",
        condition: expression,
        algorithm: editorAlgorithm,
      };
      mocks.getSnapshot.mockResolvedValue(source);

      await expect(
        prepareMaskingRuleDraft(
          input,
          context,
          requireSourceMatch ? { requireSourceMatch: true, source } : undefined
        )
      ).rejects.toThrow(/existing.*review-only/i);
      expect(mocks.getMaskingSetup).not.toHaveBeenCalled();
      expect(mocks.batchParse).not.toHaveBeenCalled();
    }
  );

  it.each([undefined, "previous-revision", "current-revision"])(
    "rejects a current editor not matching the model's last read: %j",
    async (previousRevision) => {
      const current: MaskingRuleEditorSnapshot = {
        sessionId: "editor-session",
        revision: "current-revision",
        title: "Manually changed",
        condition: expression,
        algorithm: editorAlgorithm,
        chatId: context.chatId,
      };
      mocks.getSnapshot.mockResolvedValue(current);

      await expect(
        prepareMaskingRuleDraft(input, context, {
          requireSourceMatch: true,
          source: previousRevision
            ? { ...current, revision: previousRevision, title: "Earlier read" }
            : undefined,
        })
      ).rejects.toThrow(/Read current unsaved draft again/);
    }
  );

  it("prepares a new rule when no unsaved editor was read or is active", async () => {
    const { draftId } = await prepareMaskingRuleDraft(input, context, {
      requireSourceMatch: true,
      source: undefined,
    });

    expect(getMaskingRuleDraft(draftId, context)).toBeDefined();
    expect(getMaskingRuleDraftSource(draftId, context)).toBeUndefined();
  });

  it("anchors the proposal to the exact editor snapshot the model read", async () => {
    const source: MaskingRuleEditorSnapshot = {
      sessionId: "editor-session",
      revision: "1",
      title: "Earlier read",
      condition: expression,
      algorithm: editorAlgorithm,
      chatId: context.chatId,
    };
    mocks.getSnapshot.mockResolvedValue(source);

    const { draftId } = await prepareMaskingRuleDraft(input, context, {
      requireSourceMatch: true,
      source,
    });

    expect(getMaskingRuleDraftSource(draftId, context)).toEqual(source);
  });

  it.each([false, true])(
    "rejects editor changes during metadata validation with source matching %s",
    async (requireSourceMatch) => {
      const source: MaskingRuleEditorSnapshot = {
        sessionId: "editor-session",
        revision: "1",
        title: "Earlier read",
        condition: expression,
        algorithm: editorAlgorithm,
        chatId: context.chatId,
      };
      mocks.getSnapshot.mockResolvedValue(source);
      mocks.getPolicy.mockImplementation(async () => {
        mocks.getSnapshot.mockResolvedValue({
          ...source,
          revision: "2",
          title: "Manually changed during validation",
        });
        return create(PolicySchema, {
          policy: { case: "maskingRulePolicy", value: { rules: [] } },
        });
      });

      await expect(
        prepareMaskingRuleDraft(
          input,
          context,
          requireSourceMatch ? { requireSourceMatch: true, source } : undefined
        )
      ).rejects.toThrow(/Read current unsaved draft again/);
    }
  );

  it.each([undefined, ""])(
    "only treats an undefined source chat as an unbound manual editor: %j",
    async (chatId) => {
      mocks.getSnapshot.mockResolvedValue({
        sessionId: "manual-editor",
        revision: "1",
        title: "Original",
        condition: expression,
        algorithm: editorAlgorithm,
        chatId,
      });
      const result = prepareMaskingRuleDraft(input, context);
      if (chatId === undefined) {
        const { draftId } = await result;
        expect(getMaskingRuleDraftSource(draftId, context)).toMatchObject({
          sessionId: "manual-editor",
        });
      } else await expect(result).rejects.toThrow(/chat/i);
    }
  );

  it("rejects an account switch during fresh validation", async () => {
    mocks.getSetting.mockImplementation(async () => {
      mocks.state = {
        ...mocks.state,
        currentUser: {
          name: "users/other@example.com",
        } as AppStoreState["currentUser"],
      };
      return catalogTags([{ id: "example.email" }]);
    });
    await expect(
      prepareMaskingRuleDraft(
        { ...input, condition: useSemanticTypeCondition("example.email") },
        context
      )
    ).rejects.toThrow(/context/i);
  });
});
