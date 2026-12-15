import { create as createProto } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { v4 as uuidv4 } from "uuid";
import { create } from "zustand";
import { settingServiceClientConnect } from "@/api";
import { settingNamePrefix } from "@/lib/resourceName";
import { useAppStore } from "@/stores/app";
import type { ErrorReport } from "@/stores/app/types";
import { callOptions } from "@/stores/app/utils";
import type { LocalApprovalConfig, LocalApprovalRule } from "@/types";
import {
  Setting_SettingName,
  SettingSchema,
  SettingValueSchema,
  UpdateSettingRequestSchema,
  type WorkspaceApprovalSetting,
  type WorkspaceApprovalSetting_Rule_Source,
} from "@/types/proto-es/v1/setting_service_pb";
import {
  buildWorkspaceApprovalSetting,
  resolveLocalApprovalConfig,
} from "@/utils";

const approvalSettingName = `${settingNamePrefix}${Setting_SettingName[Setting_SettingName.WORKSPACE_APPROVAL]}`;

const approvalScope = () => {
  const app = useAppStore.getState();
  return {
    workspace: app.workspaceResourceName(),
    user: app.currentUser?.name,
  };
};

const isCurrentScope = (scope: ReturnType<typeof approvalScope>) => {
  const current = approvalScope();
  return current.workspace === scope.workspace && current.user === scope.user;
};

// Workspace approval `config` + rule mutators. Reads/writes the
// WORKSPACE_APPROVAL setting through the app store (fetch) and the setting
// service (upsert), then syncs the app store cache.
export type WorkspaceApprovalSettingState = {
  config: LocalApprovalConfig;
  deletingRuleUid?: string;
  fetchConfig: () => Promise<void>;
  getRulesBySource: (
    source: WorkspaceApprovalSetting_Rule_Source
  ) => LocalApprovalRule[];
  addRule: (
    rule: Omit<LocalApprovalRule, "uid">,
    report?: ErrorReport
  ) => Promise<void>;
  updateRule: (
    uid: string,
    updates: Partial<LocalApprovalRule>,
    report?: ErrorReport
  ) => Promise<void>;
  deleteRule: (uid: string, report?: ErrorReport) => Promise<void>;
  reorderRules: (
    source: WorkspaceApprovalSetting_Rule_Source,
    fromIndex: number,
    toIndex: number
  ) => Promise<void>;
};

export const useWorkspaceApprovalSettingStore =
  create<WorkspaceApprovalSettingState>()((set, get) => {
    let pendingOptimisticWrites = 0;
    const writeApprovalSetting = (
      approvalSetting: WorkspaceApprovalSetting,
      report?: ErrorReport
    ) =>
      settingServiceClientConnect.updateSetting(
        createProto(UpdateSettingRequestSchema, {
          setting: createProto(SettingSchema, {
            name: approvalSettingName,
            value: createProto(SettingValueSchema, {
              value: { case: "workspaceApproval", value: approvalSetting },
            }),
          }),
          allowMissing: true,
        }),
        callOptions(report)
      );

    // Optimistically apply `nextConfig`, persist it, and roll back on failure.
    const applyAndPersist = async (
      nextConfig: LocalApprovalConfig,
      report?: ErrorReport
    ) => {
      if (get().deletingRuleUid) {
        throw new ConnectError(
          "An approval setting update is in progress.",
          Code.FailedPrecondition
        );
      }
      const backup = get().config;
      pendingOptimisticWrites += 1;
      set({ config: nextConfig });
      try {
        const response = await writeApprovalSetting(
          await buildWorkspaceApprovalSetting(nextConfig),
          report
        );
        useAppStore.getState().setSettingByName(response);
      } catch (err) {
        set({ config: backup });
        throw err;
      } finally {
        pendingOptimisticWrites -= 1;
      }
    };

    return {
      config: { rules: [] },

      fetchConfig: async () => {
        const originalConfig = get().config;
        const scope = approvalScope();
        try {
          const setting = await useAppStore
            .getState()
            .getOrFetchSettingByName(Setting_SettingName.WORKSPACE_APPROVAL);
          if (setting?.value?.value?.case === "workspaceApproval") {
            const config = await resolveLocalApprovalConfig(
              setting.value.value.value
            );
            if (
              isCurrentScope(scope) &&
              get().config === originalConfig &&
              !get().deletingRuleUid
            ) {
              set({ config });
            }
          }
        } catch (ex) {
          console.error(ex);
        }
      },

      getRulesBySource: (source) =>
        get().config.rules.filter((rule) => rule.source === source),

      addRule: async (rule, report) => {
        const newRule: LocalApprovalRule = { ...rule, uid: uuidv4() };
        await applyAndPersist(
          {
            ...get().config,
            rules: [...get().config.rules, newRule],
          },
          report
        );
      },

      updateRule: async (uid, updates, report) => {
        await applyAndPersist(
          {
            ...get().config,
            rules: get().config.rules.map((rule) =>
              rule.uid === uid ? { ...rule, ...updates } : rule
            ),
          },
          report
        );
      },

      deleteRule: async (uid, report) => {
        const { config, deletingRuleUid } = get();
        if (deletingRuleUid || pendingOptimisticWrites > 0) {
          throw new ConnectError(
            "An approval setting update is in progress.",
            Code.FailedPrecondition
          );
        }
        if (!config.rules.some((rule) => rule.uid === uid)) {
          throw new ConnectError(
            "The approval rule is no longer available.",
            Code.FailedPrecondition
          );
        }
        const scope = approvalScope();
        const nextConfig = {
          ...config,
          rules: config.rules.filter((rule) => rule.uid !== uid),
        };
        set({ deletingRuleUid: uid });
        try {
          const setting = await buildWorkspaceApprovalSetting(nextConfig);
          if (!isCurrentScope(scope))
            throw new ConnectError(
              "The workspace changed.",
              Code.FailedPrecondition
            );
          const response = await writeApprovalSetting(setting, report);
          if (!isCurrentScope(scope)) throw new Error("The workspace changed.");
          useAppStore.getState().setSettingByName(response);
          // The row owns the confirmation, so keep it mounted until deletion is confirmed.
          set({ config: nextConfig });
        } finally {
          set({ deletingRuleUid: undefined });
        }
      },

      reorderRules: async (source, fromIndex, toIndex) => {
        const sourceRules = get().config.rules.filter(
          (rule) => rule.source === source
        );
        const otherRules = get().config.rules.filter(
          (rule) => rule.source !== source
        );
        const [moved] = sourceRules.splice(fromIndex, 1);
        sourceRules.splice(toIndex, 0, moved);
        await applyAndPersist({
          ...get().config,
          rules: [...otherRules, ...sourceRules],
        });
      },
    };
  });
