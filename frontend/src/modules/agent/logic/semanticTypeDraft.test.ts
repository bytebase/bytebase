// @vitest-environment node
import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { AppStoreState } from "@/stores/app/types";
import {
  Algorithm_InnerOuterMask_MaskType,
  AlgorithmSchema,
  SettingSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import {
  consumeSemanticTypeDraft,
  getSafeSemanticTypeDraftSummary,
  getSemanticTypeDraft,
  getSemanticTypeDraftSource,
  parseDraftAlgorithm,
  prepareSemanticTypeDraft,
  revalidateSemanticTypeDraft,
  summarizeDraftAlgorithm,
  validateSemanticTypeDraft,
  validateSemanticTypeDraftForSave,
} from "./semanticTypeDraft";
import type { getMaskingSetup } from "./tools/maskingSetup";

const mocks = vi.hoisted(() => ({
  state: undefined as unknown as AppStoreState,
  getSetting: vi.fn(),
  getMaskingSetup: vi.fn<typeof getMaskingSetup>(),
  getSnapshot: vi.fn(),
  refreshSubscription: vi.fn(),
}));
vi.mock("@/stores/app", () => ({
  useAppStore: { getState: () => mocks.state },
}));
vi.mock("@/api", () => ({
  settingServiceClientConnect: { getSetting: mocks.getSetting },
}));
vi.mock("./tools/maskingSetup", () => ({
  getMaskingSetup: mocks.getMaskingSetup,
}));
vi.mock("./semanticTypeDraftTarget", () => ({
  getSemanticTypeDraftEditorSnapshot: mocks.getSnapshot,
}));

const context = {
  workspaceName: "workspaces/example",
  userName: "users/member@example.com",
  chatId: "semantic-chat",
};
const proposal = {
  title: "Email preview",
  description: "Synthetic",
  algorithm: { kind: "full-mask", substitution: "******" },
};
const snapshot = { sessionId: "page-1", revision: "1", busy: false };

function setup(): Awaited<ReturnType<typeof getMaskingSetup>> {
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
      { id: "semantic-types", readAccess: evidence, configure: evidence },
    ],
  };
}
beforeEach(() => {
  vi.clearAllMocks();
  vi.useFakeTimers();
  vi.setSystemTime(new Date("2026-11-09T00:00:00Z"));
  mocks.state = {
    currentUser: { name: context.userName },
    serverInfo: { workspace: context.workspaceName },
    refreshSubscription: mocks.refreshSubscription,
  } as unknown as AppStoreState;
  mocks.refreshSubscription.mockResolvedValue({});
  mocks.getMaskingSetup.mockResolvedValue(setup());
  mocks.getSetting.mockResolvedValue(
    create(SettingSchema, {
      name: "settings/SEMANTIC_TYPES",
      value: { value: { case: "semanticType", value: { types: [] } } },
    })
  );
  mocks.getSnapshot.mockResolvedValue(undefined);
});
afterEach(() => vi.useRealTimers());

describe("semanticTypeDraft", () => {
  it("prepares the first custom type when no semantic type setting exists", async () => {
    mocks.getSetting.mockRejectedValue(
      new ConnectError("Setting not found", Code.NotFound)
    );

    const prepared = await prepareSemanticTypeDraft(proposal, context);
    const validated = await validateSemanticTypeDraftForSave(
      prepared.draft,
      context,
      { byCaller: true }
    );

    expect(mocks.refreshSubscription).toHaveBeenLastCalledWith({
      byCaller: true,
    });
    expect(mocks.getMaskingSetup).toHaveBeenLastCalledWith({
      workspaceName: context.workspaceName,
      report: { byCaller: true },
    });
    expect(prepared.draft.title).toBe(proposal.title);
    expect(validated.draft).toEqual(prepared.draft);
    expect(validated.types).toEqual([]);
  });

  it("prepares a new unsaved type and preserves duplicate title and configuration", async () => {
    const first = await prepareSemanticTypeDraft(proposal, context);
    mocks.getSetting.mockResolvedValue(
      create(SettingSchema, {
        value: {
          value: { case: "semanticType", value: { types: [first.draft] } },
        },
      })
    );
    const second = await prepareSemanticTypeDraft(proposal, context);
    expect(first.draft.id).toMatch(/^[\da-f-]{36}$/);
    expect(first.draftId).not.toBe(first.draft.id);
    expect(second.draft.id).not.toBe(first.draft.id);
    expect(second.draft.title).toBe(first.draft.title);
    expect(second.draft.algorithm).toEqual(first.draft.algorithm);
    expect(getSemanticTypeDraft(first.draftId, context)).toEqual(first.draft);
    expect(mocks.getSetting).toHaveBeenCalledWith(
      expect.objectContaining({ name: "settings/SEMANTIC_TYPES" }),
      expect.anything()
    );
  });

  it("returns the fresh types from the final save validation read", async () => {
    const { draft } = await prepareSemanticTypeDraft(proposal, context);
    const setting = create(SettingSchema, {
      value: {
        value: {
          case: "semanticType",
          value: { types: [{ ...draft, id: "other-custom-type" }] },
        },
      },
    });
    mocks.getSetting.mockResolvedValue(setting);
    mocks.getSetting.mockClear();

    const validated = await validateSemanticTypeDraftForSave(draft, context);

    expect(mocks.getSetting).toHaveBeenCalledTimes(1);
    expect(validated.draft).toEqual(draft);
    expect(validated.draft).not.toBe(draft);
    expect(validated.types).toEqual([
      expect.objectContaining({ id: "other-custom-type", title: draft.title }),
    ]);
  });

  it.each([
    [
      {
        kind: "range-mask",
        slices: [
          { start: 0, end: 2, substitution: "*" },
          { start: 4, end: 8, substitution: "x" },
        ],
      },
      "rangeMask",
    ],
    [{ kind: "md5-mask" }, "md5Mask"],
    [{ kind: "sha256-mask" }, "sha256Mask"],
    [
      {
        kind: "inner-outer-mask",
        type: "inner",
        prefixLen: 1,
        suffixLen: 2,
        substitution: "*",
      },
      "innerOuterMask",
    ],
    [
      {
        kind: "inner-outer-mask",
        type: "outer",
        prefixLen: 1,
        suffixLen: 0,
        substitution: "*",
      },
      "innerOuterMask",
    ],
  ])("builds supported algorithm %j", async (algorithm, expected) => {
    const { draft } = await prepareSemanticTypeDraft(
      { ...proposal, algorithm },
      context
    );
    expect(draft.algorithm?.mask.case).toBe(expected);
    expect(getSafeSemanticTypeDraftSummary(draft).algorithm).toMatchObject(
      algorithm
    );
  });

  it("prepares an algorithm-free semantic type draft when algorithm is omitted", async () => {
    const { draft } = await prepareSemanticTypeDraft(
      { title: "Customer ID", description: "Internal customer identifier" },
      context
    );
    expect(draft.algorithm).toBeUndefined();
    expect(getSafeSemanticTypeDraftSummary(draft).algorithm).toBeUndefined();
  });

  it("generates distinct MD5 salts without putting salt in the safe summary", async () => {
    const first = await prepareSemanticTypeDraft(
      { ...proposal, algorithm: { kind: "md5-mask" } },
      context
    );
    const second = await prepareSemanticTypeDraft(
      { ...proposal, algorithm: { kind: "md5-mask" } },
      context
    );
    expect(first.draft.algorithm?.mask.case).toBe("md5Mask");
    if (
      first.draft.algorithm?.mask.case !== "md5Mask" ||
      second.draft.algorithm?.mask.case !== "md5Mask"
    )
      throw new Error("Expected MD5");
    expect(first.draft.algorithm.mask.value.salt).toBeTruthy();
    expect(first.draft.algorithm.mask.value.salt).not.toBe(
      second.draft.algorithm.mask.value.salt
    );
    expect(
      JSON.stringify(getSafeSemanticTypeDraftSummary(first.draft))
    ).not.toContain(first.draft.algorithm.mask.value.salt);
    expect(getSafeSemanticTypeDraftSummary(first.draft).algorithm).toEqual({
      kind: "md5-mask",
    });
  });

  it("falls back to ****** when summarizing an API-created empty FullMask substitution", () => {
    const emptyFullMask = create(AlgorithmSchema, {
      mask: {
        case: "fullMask",
        value: { substitution: "" },
      },
    });
    expect(summarizeDraftAlgorithm(emptyFullMask)).toEqual({
      kind: "full-mask",
      substitution: "******",
    });
  });

  it("accepts whitespace replacement and the 16-byte Unicode boundary", async () => {
    for (const replacement of [" ", "🙂".repeat(4)]) {
      const { draft } = await prepareSemanticTypeDraft(
        {
          ...proposal,
          algorithm: { kind: "full-mask", substitution: replacement },
        },
        context
      );
      expect(getSafeSemanticTypeDraftSummary(draft).algorithm).toEqual({
        kind: "full-mask",
        substitution: replacement,
      });
    }
  });

  it.each([
    null,
    { ...proposal, id: "bb.default" },
    { ...proposal, title: " " },
    { ...proposal, title: "x".repeat(201) },
    { ...proposal, description: "x".repeat(2001) },
    { ...proposal, description: null },
    { ...proposal, algorithm: { kind: "full-mask", substitution: "" } },
    {
      ...proposal,
      algorithm: { kind: "full-mask", substitution: "🙂".repeat(5) },
    },
    { ...proposal, algorithm: { kind: "full-mask", substitution: "x\0" } },
    { ...proposal, algorithm: { kind: "md5-mask", salt: "from-model" } },
    { ...proposal, algorithm: { kind: "unsupported" } },
    { ...proposal, algorithm: { kind: "range-mask", slices: [] } },
    {
      ...proposal,
      algorithm: {
        kind: "range-mask",
        slices: [{ start: -1, end: 2, substitution: "*" }],
      },
    },
    {
      ...proposal,
      algorithm: {
        kind: "range-mask",
        slices: [{ start: 1, end: 1, substitution: "*" }],
      },
    },
    {
      ...proposal,
      algorithm: {
        kind: "range-mask",
        slices: [{ start: 0.5, end: 2, substitution: "*" }],
      },
    },
    {
      ...proposal,
      algorithm: {
        kind: "range-mask",
        slices: [{ start: 0, end: 2147483648, substitution: "*" }],
      },
    },
    {
      ...proposal,
      algorithm: {
        kind: "range-mask",
        slices: [
          { start: 0, end: 4, substitution: "*" },
          { start: 2, end: 6, substitution: "*" },
        ],
      },
    },
    {
      ...proposal,
      algorithm: {
        kind: "inner-outer-mask",
        type: "unknown",
        prefixLen: 0,
        suffixLen: 0,
        substitution: "*",
      },
    },
    {
      ...proposal,
      algorithm: {
        kind: "inner-outer-mask",
        type: "inner",
        prefixLen: -1,
        suffixLen: 0,
        substitution: "*",
      },
    },
    {
      ...proposal,
      algorithm: {
        kind: "inner-outer-mask",
        type: "inner",
        prefixLen: 2147483647,
        suffixLen: 1,
        substitution: "*",
      },
    },
  ])("rejects invalid or model-owned private fields %j", async (raw) => {
    await expect(prepareSemanticTypeDraft(raw, context)).rejects.toThrow();
    expect(mocks.getSetting).not.toHaveBeenCalled();
  });

  it.each(["readAccess", "configure"] as const)(
    "fails closed for denied or unknown %s",
    async (field) => {
      for (const status of ["denied", "unknown", "needs-scope"] as const) {
        const denied = setup();
        denied.steps[0][field].status = status;
        mocks.getMaskingSetup.mockResolvedValue(denied);
        await expect(
          prepareSemanticTypeDraft(proposal, context)
        ).rejects.toThrow(/permission/i);
      }
      expect(mocks.getSetting).not.toHaveBeenCalled();
    }
  );

  it("requires a fresh subscription, feature availability and actual readable settings", async () => {
    mocks.refreshSubscription.mockResolvedValue(undefined);
    await expect(prepareSemanticTypeDraft(proposal, context)).rejects.toThrow(
      /subscription|feature/i
    );
    mocks.refreshSubscription.mockResolvedValue({});
    const unavailable = setup();
    unavailable.features.masking = "unavailable";
    mocks.getMaskingSetup.mockResolvedValue(unavailable);
    await expect(prepareSemanticTypeDraft(proposal, context)).rejects.toThrow(
      /feature/i
    );
    mocks.getMaskingSetup.mockResolvedValue(setup());
    mocks.getSetting.mockRejectedValue(new Error("Permission denied"));
    await expect(prepareSemanticTypeDraft(proposal, context)).rejects.toThrow(
      /Permission denied/
    );
    mocks.getSetting.mockResolvedValue(create(SettingSchema));
    await expect(prepareSemanticTypeDraft(proposal, context)).rejects.toThrow(
      /setting/i
    );
  });

  it("detects ID collision during click or explicit route save validation", async () => {
    const { draftId, draft } = await prepareSemanticTypeDraft(
      proposal,
      context
    );
    mocks.getSetting.mockResolvedValue(
      create(SettingSchema, {
        value: { value: { case: "semanticType", value: { types: [draft] } } },
      })
    );
    await expect(revalidateSemanticTypeDraft(draftId, context)).rejects.toThrow(
      /already|exists|collision/i
    );
    await expect(
      revalidateSemanticTypeDraft(draftId, context)
    ).rejects.toMatchObject({
      name: "DraftHandoffBlockedError",
    });
    await expect(validateSemanticTypeDraft(draft, context)).rejects.toThrow(
      /already|exists|collision/i
    );
  });

  it("captures source revisions and refuses a busy or changed page", async () => {
    mocks.getSnapshot.mockResolvedValue(snapshot);
    const { draftId } = await prepareSemanticTypeDraft(proposal, context);
    expect(getSemanticTypeDraftSource(draftId, context)).toEqual(snapshot);
    mocks.getSnapshot.mockResolvedValue({ ...snapshot, revision: "2" });
    await expect(revalidateSemanticTypeDraft(draftId, context)).rejects.toThrow(
      /changed/i
    );
    await expect(
      revalidateSemanticTypeDraft(draftId, context)
    ).rejects.toMatchObject({
      name: "DraftHandoffBlockedError",
    });
    mocks.getSnapshot.mockResolvedValue({ ...snapshot, busy: true });
    await expect(prepareSemanticTypeDraft(proposal, context)).rejects.toThrow(
      /busy|unsaved/i
    );
  });

  it.each(["busy", "unavailable"])(
    "keeps a temporarily %s source retryable",
    async (state) => {
      mocks.getSnapshot.mockResolvedValue(snapshot);
      const { draftId } = await prepareSemanticTypeDraft(proposal, context);
      mocks.getSnapshot.mockResolvedValue(
        state === "busy" ? { ...snapshot, busy: true } : undefined
      );
      const failure = await revalidateSemanticTypeDraft(draftId, context).catch(
        (error) => error
      );
      expect(failure).toMatchObject({ name: "Error" });
      expect(failure.message).toMatch(/busy|unavailable/i);
      expect(getSemanticTypeDraft(draftId, context)).toBeDefined();
      mocks.getSnapshot.mockResolvedValue(snapshot);
      await expect(
        revalidateSemanticTypeDraft(draftId, context)
      ).resolves.toBeDefined();
    }
  );

  it("requires a new proposal when a busy page has also changed revision", async () => {
    mocks.getSnapshot.mockResolvedValue(snapshot);
    const { draftId } = await prepareSemanticTypeDraft(proposal, context);
    mocks.getSnapshot.mockResolvedValue({
      ...snapshot,
      revision: "2",
      busy: true,
    });
    await expect(
      revalidateSemanticTypeDraft(draftId, context)
    ).rejects.toMatchObject({
      name: "DraftHandoffBlockedError",
    });
    expect(getSemanticTypeDraft(draftId, context)).toBeDefined();
  });

  it("revalidates permissions on click and returns detached source snapshots", async () => {
    mocks.getSnapshot.mockResolvedValue(snapshot);
    const { draftId } = await prepareSemanticTypeDraft(proposal, context);
    const source = getSemanticTypeDraftSource(draftId, context)!;
    source.revision = "mutated";
    expect(getSemanticTypeDraftSource(draftId, context)).toEqual(snapshot);
    const denied = setup();
    denied.steps[0].configure.status = "denied";
    mocks.getMaskingSetup.mockResolvedValue(denied);
    await expect(revalidateSemanticTypeDraft(draftId, context)).rejects.toThrow(
      /permission/i
    );
  });

  it("rejects a page or identity change while fresh validation awaits", async () => {
    mocks.getSnapshot
      .mockResolvedValueOnce(snapshot)
      .mockResolvedValueOnce({ ...snapshot, revision: "2" });
    await expect(prepareSemanticTypeDraft(proposal, context)).rejects.toThrow(
      /changed/i
    );
    mocks.getSnapshot.mockResolvedValue(undefined);
    mocks.getSetting.mockImplementation(async () => {
      mocks.state = {
        ...mocks.state,
        currentUser: { name: "users/other@example.com" },
      } as AppStoreState;
      return create(SettingSchema, {
        value: { value: { case: "semanticType", value: { types: [] } } },
      });
    });
    await expect(prepareSemanticTypeDraft(proposal, context)).rejects.toThrow(
      /context/i
    );
  });

  it("isolates workspace, user, chat and returned copies and consumes only the matching draft", async () => {
    const { draftId, draft } = await prepareSemanticTypeDraft(
      proposal,
      context
    );
    draft.title = "mutated";
    expect(getSemanticTypeDraft(draftId, context)?.title).toBe(proposal.title);
    expect(
      getSemanticTypeDraft(draftId, { ...context, chatId: "other" })
    ).toBeUndefined();
    consumeSemanticTypeDraft(draftId, { ...context, chatId: "other" });
    expect(getSemanticTypeDraft(draftId, context)).toBeDefined();
    consumeSemanticTypeDraft(draftId, context);
    expect(getSemanticTypeDraft(draftId, context)).toBeUndefined();
  });

  it("expires drafts and rechecks their lifetime after an asynchronous refresh", async () => {
    const { draftId } = await prepareSemanticTypeDraft(proposal, context);
    mocks.getSetting.mockImplementation(async () => {
      vi.advanceTimersByTime(30 * 60 * 1000);
      return create(SettingSchema, {
        value: { value: { case: "semanticType", value: { types: [] } } },
      });
    });
    await expect(revalidateSemanticTypeDraft(draftId, context)).rejects.toThrow(
      /expired|unavailable/i
    );
    await expect(
      revalidateSemanticTypeDraft(draftId, context)
    ).rejects.toMatchObject({
      name: "DraftHandoffBlockedError",
    });
    expect(getSemanticTypeDraft(draftId, context)).toBeUndefined();
  });

  it("rejects outer inner-outer-mask with zero prefix and suffix lengths", () => {
    expect(() =>
      parseDraftAlgorithm({
        kind: "inner-outer-mask",
        type: "outer",
        prefixLen: 0,
        suffixLen: 0,
        substitution: "*",
      })
    ).toThrow(/greater than 0/i);

    const zeroOuter = create(AlgorithmSchema, {
      mask: {
        case: "innerOuterMask",
        value: {
          type: Algorithm_InnerOuterMask_MaskType.OUTER,
          prefixLen: 0,
          suffixLen: 0,
          substitution: "*",
        },
      },
    });
    expect(() => summarizeDraftAlgorithm(zeroOuter)).toThrow(/greater than 0/i);

    expect(
      parseDraftAlgorithm({
        kind: "inner-outer-mask",
        type: "outer",
        prefixLen: 1,
        suffixLen: 0,
        substitution: "*",
      })
    ).toEqual({
      kind: "inner-outer-mask",
      type: "outer",
      prefixLen: 1,
      suffixLen: 0,
      substitution: "*",
    });
  });
});
