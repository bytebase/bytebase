import { create as createProto, equals } from "@bufbuild/protobuf";
import { Code, ConnectError, createContextValues } from "@connectrpc/connect";
import { v4 as uuidv4 } from "uuid";
import { create } from "zustand";
import { settingServiceClientConnect } from "@/api";
import { ignoredCodesContextKey, silentContextKey } from "@/api/context-key";
import { settingNamePrefix } from "@/lib/resourceName";
import { useAppStore } from "@/stores/app";
import type { LocalApprovalConfig, LocalApprovalRule } from "@/types";
import {
  GetSettingRequestSchema,
  Setting_SettingName,
  SettingSchema,
  SettingValueSchema,
  UpdateSettingRequestSchema,
  type WorkspaceApprovalSetting,
  type WorkspaceApprovalSetting_Rule_Source,
  WorkspaceApprovalSettingSchema,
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

type PendingApprovalDelete = {
  uid: string;
  scope: ReturnType<typeof approvalScope>;
  baseline: WorkspaceApprovalSetting;
  intended: WorkspaceApprovalSetting;
  nextConfig: LocalApprovalConfig;
  status: "unknown" | "changed";
};

// Workspace approval `config` + rule mutators. Reads/writes the
// WORKSPACE_APPROVAL setting through the app store (fetch) and the setting
// service (upsert), then syncs the app store cache.
export type WorkspaceApprovalSettingState = {
  config: LocalApprovalConfig;
  deletingRuleUid?: string;
  pendingDelete?: PendingApprovalDelete;
  fetchConfig: () => Promise<void>;
  getRulesBySource: (
    source: WorkspaceApprovalSetting_Rule_Source
  ) => LocalApprovalRule[];
  addRule: (rule: Omit<LocalApprovalRule, "uid">) => Promise<void>;
  updateRule: (
    uid: string,
    updates: Partial<LocalApprovalRule>
  ) => Promise<void>;
  deleteRule: (uid: string) => Promise<boolean>;
  reorderRules: (
    source: WorkspaceApprovalSetting_Rule_Source,
    fromIndex: number,
    toIndex: number
  ) => Promise<void>;
};

export const useWorkspaceApprovalSettingStore =
  create<WorkspaceApprovalSettingState>()((set, get) => {
    let pendingOptimisticWrites = 0;
    const writeApprovalSetting = (approvalSetting: WorkspaceApprovalSetting) =>
      settingServiceClientConnect.updateSetting(
        createProto(UpdateSettingRequestSchema, {
          setting: createProto(SettingSchema, {
            name: approvalSettingName,
            value: createProto(SettingValueSchema, {
              value: { case: "workspaceApproval", value: approvalSetting },
            }),
          }),
          allowMissing: true,
        })
      );

    // Optimistically apply `nextConfig`, persist it, and roll back on failure.
    const applyAndPersist = async (nextConfig: LocalApprovalConfig) => {
      if (get().deletingRuleUid || get().pendingDelete) {
        throw new Error("An approval rule deletion is not settled.");
      }
      const backup = get().config;
      pendingOptimisticWrites += 1;
      set({ config: nextConfig });
      try {
        const response = await writeApprovalSetting(
          await buildWorkspaceApprovalSetting(nextConfig)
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
              !get().deletingRuleUid &&
              !get().pendingDelete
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

      addRule: async (rule) => {
        const newRule: LocalApprovalRule = { ...rule, uid: uuidv4() };
        await applyAndPersist({
          ...get().config,
          rules: [...get().config.rules, newRule],
        });
      },

      updateRule: async (uid, updates) => {
        await applyAndPersist({
          ...get().config,
          rules: get().config.rules.map((rule) =>
            rule.uid === uid ? { ...rule, ...updates } : rule
          ),
        });
      },

      deleteRule: async (uid) => {
        const { config, deletingRuleUid, pendingDelete } = get();
        if (
          deletingRuleUid ||
          pendingOptimisticWrites > 0 ||
          (pendingDelete && pendingDelete.uid !== uid)
        ) {
          throw new Error("An approval setting update is in progress.");
        }
        if (!config.rules.some((rule) => rule.uid === uid)) {
          throw new Error("The approval rule is no longer available.");
        }
        set({ deletingRuleUid: uid });
        try {
          if (pendingDelete) {
            if (!isCurrentScope(pendingDelete.scope)) return false;
            const response = await settingServiceClientConnect.getSetting(
              createProto(GetSettingRequestSchema, {
                name: approvalSettingName,
              }),
              {
                contextValues: createContextValues()
                  .set(silentContextKey, true)
                  .set(ignoredCodesContextKey, [Code.Unauthenticated]),
              }
            );
            if (
              !isCurrentScope(pendingDelete.scope) ||
              response.name !== approvalSettingName ||
              response.value?.value.case !== "workspaceApproval"
            ) {
              return false;
            }
            const saved = response.value.value.value;
            if (
              equals(
                WorkspaceApprovalSettingSchema,
                saved,
                pendingDelete.intended
              )
            ) {
              useAppStore.getState().setSettingByName(response);
              set({
                config: pendingDelete.nextConfig,
                pendingDelete: undefined,
              });
              return true;
            }
            if (
              equals(
                WorkspaceApprovalSettingSchema,
                saved,
                pendingDelete.baseline
              )
            ) {
              // Verification is read-only, even after proving the original write did not apply.
              set({ pendingDelete: undefined });
            } else {
              set({ pendingDelete: { ...pendingDelete, status: "changed" } });
            }
            return false;
          }

          const scope = approvalScope();
          const nextConfig = {
            ...config,
            rules: config.rules.filter((rule) => rule.uid !== uid),
          };
          const baseline = await buildWorkspaceApprovalSetting(config);
          const intended = await buildWorkspaceApprovalSetting(nextConfig);
          if (!isCurrentScope(scope)) return false;
          try {
            const response = await writeApprovalSetting(intended);
            if (!isCurrentScope(scope)) return false;
            useAppStore.getState().setSettingByName(response);
          } catch (error) {
            if (!isCurrentScope(scope)) return false;
            const code = ConnectError.from(error).code;
            if (
              code === Code.PermissionDenied ||
              code === Code.Unauthenticated ||
              code === Code.InvalidArgument ||
              code === Code.FailedPrecondition
            )
              throw error;
            set({
              pendingDelete: {
                uid,
                scope,
                baseline,
                intended,
                nextConfig,
                status: "unknown",
              },
            });
            return false;
          }
          // The row owns the confirmation, so keep it mounted until deletion is confirmed.
          set({ config: nextConfig });
          return true;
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
