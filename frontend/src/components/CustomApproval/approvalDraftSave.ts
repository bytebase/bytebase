import { create } from "@bufbuild/protobuf";
import { Code, createContextValues } from "@connectrpc/connect";
import { celServiceClientConnect, settingServiceClientConnect } from "@/api";
import { ignoredCodesContextKey, silentContextKey } from "@/api/context-key";
import { approvalRuleBaselineHash } from "@/modules/agent/logic/approvalPageContext";
import {
  type ApprovalRuleDraft,
  ApprovalRuleDraftBaselineChangedError,
  type ApprovalRuleDraftContext,
  assertApprovalRuleDraftContext,
  buildApprovalRuleDraftSetting,
  canonicalApprovalRuleDraftBaseline,
  validateApprovalRuleDraft,
} from "@/modules/agent/logic/approvalRuleDraft";
import { useAppStore } from "@/stores/app";
import { useWorkspaceApprovalSettingStore } from "@/stores/workspaceApprovalSetting";
import type { LocalApprovalRule } from "@/types";
import type { Expr } from "@/types/proto-es/google/api/expr/v1alpha1/syntax_pb";
import {
  BatchDeparseRequestSchema,
  BatchParseRequestSchema,
} from "@/types/proto-es/v1/cel_service_pb";
import {
  GetSettingRequestSchema,
  type Setting,
  WorkspaceApprovalSetting_Rule_Source as Source,
  UpdateSettingRequestSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import { resolveLocalApprovalConfig } from "@/utils/workspaceApprovalSetting";

export class ApprovalDraftSaveError extends Error {
  constructor(readonly reason: "changed" | "busy" | "uncertain" | "stale") {
    super(reason);
  }
}

const pending = new WeakSet<ApprovalRuleDraft>();
const dispatched = new WeakSet<ApprovalRuleDraft>();

export function createApprovalDraftCELConverters(check: () => void) {
  const options = {
    contextValues: createContextValues()
      .set(silentContextKey, true)
      .set(ignoredCodesContextKey, [Code.Unauthenticated]),
  };
  const read = async <T>(run: () => Promise<T>): Promise<T> => {
    check();
    const result = await run();
    check();
    return result;
  };
  return {
    parse: async (expressions: string[]): Promise<Expr[]> => {
      const response = await read(() =>
        celServiceClientConnect.batchParse(
          create(BatchParseRequestSchema, { expressions }),
          options
        )
      );
      if (
        response.expressions.length !== expressions.length ||
        response.expressions.some((expression) => !expression.exprKind.case)
      )
        throw new Error("The approval rule condition could not be parsed.");
      return response.expressions;
    },
    deparse: async (expressions: Expr[]): Promise<string[]> => {
      const response = await read(() =>
        celServiceClientConnect.batchDeparse(
          create(BatchDeparseRequestSchema, { expressions }),
          options
        )
      );
      if (
        response.expressions.length !== expressions.length ||
        response.expressions.some((expression) => !expression.trim())
      )
        throw new Error("The approval rule condition could not be converted.");
      return response.expressions;
    },
  };
}

export async function saveApprovalRuleDraft(
  rule: Omit<LocalApprovalRule, "uid">,
  draft: ApprovalRuleDraft,
  context: ApprovalRuleDraftContext,
  isCurrent: () => boolean,
  noApprovalRequired = draft.noApprovalRequired
): Promise<Setting> {
  if (dispatched.has(draft)) throw new ApprovalDraftSaveError("uncertain");
  if (pending.has(draft)) throw new ApprovalDraftSaveError("busy");
  const check = () => {
    assertApprovalRuleDraftContext(context);
    const state = useAppStore.getState();
    if (
      !state.hasWorkspacePermission("bb.settings.get") ||
      !state.hasWorkspacePermission("bb.settings.set") ||
      !state.hasInstanceFeature(PlanFeature.FEATURE_APPROVAL_WORKFLOW)
    )
      throw new ApprovalDraftSaveError("stale");
    if (!isCurrent()) throw new ApprovalDraftSaveError("stale");
  };
  // Auth retries must not issue requests outside the native ownership guard.
  const requestOptions = {
    contextValues: createContextValues().set(ignoredCodesContextKey, [
      Code.Unauthenticated,
    ]),
  };
  const read = () =>
    settingServiceClientConnect.getSetting(
      create(GetSettingRequestSchema, { name: "settings/WORKSPACE_APPROVAL" }),
      requestOptions
    );
  const synchronize = async (setting: Setting) => {
    check();
    const value = setting.value?.value;
    if (value?.case !== "workspaceApproval") throw new Error("unavailable");
    const config = await resolveLocalApprovalConfig(
      value.value,
      createApprovalDraftCELConverters(check).parse
    );
    check();
    useAppStore.getState().setSettingByName(setting);
    useWorkspaceApprovalSettingStore.setState({ config });
  };
  pending.add(draft);
  try {
    check();
    if (rule.source !== draft.source) throw new ApprovalDraftSaveError("stale");
    let validated: ApprovalRuleDraft;
    try {
      validated = await validateApprovalRuleDraft(
        {
          source: Source[rule.source],
          title: rule.title,
          description: rule.description,
          condition: rule.condition,
          roles: [...rule.flow.roles],
          noApprovalRequired,
        },
        context,
        draft.ruleIndex === undefined
          ? undefined
          : {
              index: draft.ruleIndex,
              baselineHash: approvalRuleBaselineHash(draft.baseline),
            }
      );
    } catch (error) {
      if (!(error instanceof ApprovalRuleDraftBaselineChangedError))
        throw error;
      check();
      await synchronize(await read());
      throw new ApprovalDraftSaveError("changed");
    }
    check();
    if (validated.baseline !== draft.baseline) {
      await synchronize(await read());
      throw new ApprovalDraftSaveError("changed");
    }
    const latest = await read();
    check();
    if (canonicalApprovalRuleDraftBaseline(latest) !== draft.baseline) {
      await synchronize(latest);
      throw new ApprovalDraftSaveError("changed");
    }
    const setting = buildApprovalRuleDraftSetting(validated);
    check();
    dispatched.add(draft);
    await settingServiceClientConnect.updateSetting(
      create(UpdateSettingRequestSchema, { setting, allowMissing: true }),
      requestOptions
    );
    check();
    const saved = await read();
    check();
    if (
      canonicalApprovalRuleDraftBaseline(saved) !==
      canonicalApprovalRuleDraftBaseline(setting)
    ) {
      throw new ApprovalDraftSaveError("uncertain");
    }
    await synchronize(saved);
    return saved;
  } catch (error) {
    if (dispatched.has(draft)) throw new ApprovalDraftSaveError("uncertain");
    throw error;
  } finally {
    pending.delete(draft);
  }
}
