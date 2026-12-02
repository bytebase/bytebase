// @vitest-environment node
import { create } from "@bufbuild/protobuf";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { AppStoreState } from "@/stores/app/types";
import { SettingSchema } from "@/types/proto-es/v1/setting_service_pb";
import {
  consumeSemanticTypeDraft,
  getSemanticTypeDraft,
  getSemanticTypeDraftSource,
  prepareSemanticTypeDraft,
  revalidateSemanticTypeDraft,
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
  title: "Employee ID",
  description: "Synthetic",
};
const catalogTags = (semanticTypes: { id: string; title: string }[]) =>
  create(SettingSchema, {
    name: "settings/CATALOG_TAGS",
    value: { value: { case: "catalogTags", value: { semanticTypes } } },
  });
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
    steps: [{ id: "catalog-tags", readAccess: evidence, configure: evidence }],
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
    catalogTags([{ id: "bb.email", title: "Email" }])
  );
  mocks.getSnapshot.mockResolvedValue(undefined);
});
afterEach(() => vi.useRealTimers());

describe("semanticTypeDraft", () => {
  it("prepares a definition without an algorithm beside the built-in types", async () => {
    const prepared = await prepareSemanticTypeDraft(proposal, context);
    const validated = await validateSemanticTypeDraftForSave(
      prepared.draft,
      context
    );

    expect(prepared.draft).toEqual({
      id: expect.stringMatching(/^[\da-f-]{36}$/),
      title: proposal.title,
      description: proposal.description,
    });
    expect(validated.draft).toEqual(prepared.draft);
    expect(validated.catalogTags.semanticTypes.map((type) => type.id)).toEqual([
      "bb.email",
    ]);
  });

  it("prepares a new unsaved type and preserves duplicate title and configuration", async () => {
    const first = await prepareSemanticTypeDraft(proposal, context);
    mocks.getSetting.mockResolvedValue(catalogTags([first.draft]));
    const second = await prepareSemanticTypeDraft(proposal, context);
    expect(first.draft.id).toMatch(/^[\da-f-]{36}$/);
    expect(first.draftId).not.toBe(first.draft.id);
    expect(second.draft.id).not.toBe(first.draft.id);
    expect(second.draft.title).toBe(first.draft.title);
    expect(getSemanticTypeDraft(first.draftId, context)).toEqual(first.draft);
    expect(mocks.getSetting).toHaveBeenCalledWith(
      expect.objectContaining({ name: "settings/CATALOG_TAGS" }),
      expect.anything()
    );
  });

  it("returns the fresh types from the final save validation read", async () => {
    const { draft } = await prepareSemanticTypeDraft(proposal, context);
    mocks.getSetting.mockResolvedValue(
      catalogTags([{ ...draft, id: "other-custom-type" }])
    );
    mocks.getSetting.mockClear();

    const validated = await validateSemanticTypeDraftForSave(draft, context);

    expect(mocks.getSetting).toHaveBeenCalledTimes(1);
    expect(validated.draft).toEqual(draft);
    expect(validated.draft).not.toBe(draft);
    expect(validated.catalogTags.semanticTypes).toEqual([
      expect.objectContaining({ id: "other-custom-type", title: draft.title }),
    ]);
  });

  it.each([
    null,
    { ...proposal, id: "bb.default" },
    { ...proposal, title: " " },
    { ...proposal, title: "x".repeat(201) },
    { ...proposal, description: "x".repeat(2001) },
    { ...proposal, description: null },
    { ...proposal, icon: "🙂" },
    { ...proposal, algorithm: { kind: "full-mask", substitution: "*" } },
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
    unavailable.features.classification = "unavailable";
    mocks.getMaskingSetup.mockResolvedValue(unavailable);
    await expect(prepareSemanticTypeDraft(proposal, context)).rejects.toThrow(
      /feature/i
    );
    mocks.getMaskingSetup.mockResolvedValue(setup());
    mocks.getSetting.mockRejectedValue(new Error("Permission denied"));
    await expect(prepareSemanticTypeDraft(proposal, context)).rejects.toThrow(
      /Permission denied/
    );
    mocks.getSetting.mockResolvedValue(
      create(SettingSchema, { name: "settings/CATALOG_TAGS" })
    );
    await expect(prepareSemanticTypeDraft(proposal, context)).rejects.toThrow(
      /setting/i
    );
  });

  it("detects ID collision during click or explicit route save validation", async () => {
    const { draftId, draft } = await prepareSemanticTypeDraft(
      proposal,
      context
    );
    mocks.getSetting.mockResolvedValue(catalogTags([draft]));
    await expect(revalidateSemanticTypeDraft(draftId, context)).rejects.toThrow(
      /already|exists|collision/i
    );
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
    mocks.getSnapshot.mockResolvedValue({ ...snapshot, busy: true });
    await expect(prepareSemanticTypeDraft(proposal, context)).rejects.toThrow(
      /busy|unsaved/i
    );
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
      return catalogTags([]);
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
      return catalogTags([]);
    });
    await expect(revalidateSemanticTypeDraft(draftId, context)).rejects.toThrow(
      /expired|unavailable/i
    );
    expect(getSemanticTypeDraft(draftId, context)).toBeUndefined();
  });
});
