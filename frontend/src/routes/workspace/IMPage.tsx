import { clone, create } from "@bufbuild/protobuf";
import { FieldMaskSchema } from "@bufbuild/protobuf/wkt";
import { Plus, Trash2 } from "lucide-react";
import { useCallback, useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
// Static image imports — Vite cannot resolve dynamic src in <img>
import dingtalkIcon from "@/assets/im/dingtalk.png";
import feishuIcon from "@/assets/im/feishu.webp";
import slackIcon from "@/assets/im/slack.png";
import teamsIcon from "@/assets/im/teams.svg";
import wecomIcon from "@/assets/im/wecom.png";
import { LearnMoreLink } from "@/components/LearnMoreLink";
import { PermissionGuard } from "@/components/PermissionGuard";
import { SecretInput } from "@/components/SecretInput";
import { Button } from "@/components/ui/button";
import { ConfirmationPopover } from "@/components/ui/confirmation-popover";
import { FormField, FormFieldGroup } from "@/components/ui/form";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  WorkspacePageInfo,
  WorkspacePageLayout,
} from "@/components/WorkspacePageLayout";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import { WebhookType } from "@/types/proto-es/v1/common_pb";
import {
  AppIMSetting_DingTalkSchema,
  AppIMSetting_FeishuSchema,
  type AppIMSetting_IMSetting,
  AppIMSetting_IMSettingSchema,
  AppIMSetting_LarkSchema,
  AppIMSetting_SlackSchema,
  AppIMSetting_TeamsSchema,
  AppIMSetting_WecomSchema,
  AppIMSettingSchema,
  Setting_SettingName,
  SettingValueSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import { hasWorkspacePermissionV2 } from "@/utils";

// --- Constants ---

const IM_TYPES = [
  WebhookType.SLACK,
  WebhookType.FEISHU,
  WebhookType.LARK,
  WebhookType.WECOM,
  WebhookType.DINGTALK,
  WebhookType.TEAMS,
] as const;

const IM_TYPE_KEY: Record<number, string> = {
  [WebhookType.SLACK]: "SLACK",
  [WebhookType.FEISHU]: "FEISHU",
  [WebhookType.LARK]: "LARK",
  [WebhookType.WECOM]: "WECOM",
  [WebhookType.DINGTALK]: "DINGTALK",
  [WebhookType.TEAMS]: "TEAMS",
};

const IM_LABELS: Record<number, string> = {
  [WebhookType.SLACK]: "Slack",
  [WebhookType.FEISHU]: "Feishu",
  [WebhookType.LARK]: "Lark",
  [WebhookType.WECOM]: "WeCom",
  [WebhookType.DINGTALK]: "DingTalk",
  [WebhookType.TEAMS]: "Teams",
};

const IM_ICON_MAP: Record<string, string> = {
  SLACK: slackIcon,
  FEISHU: feishuIcon,
  LARK: feishuIcon,
  WECOM: wecomIcon,
  DINGTALK: dingtalkIcon,
  TEAMS: teamsIcon,
};

const IM_FIELDS: Record<number, { key: string; label: string }[]> = {
  [WebhookType.SLACK]: [{ key: "token", label: "Token" }],
  [WebhookType.FEISHU]: [
    { key: "appId", label: "App ID" },
    { key: "appSecret", label: "App Secret" },
  ],
  [WebhookType.LARK]: [
    { key: "appId", label: "App ID" },
    { key: "appSecret", label: "App Secret" },
  ],
  [WebhookType.WECOM]: [
    { key: "corpId", label: "Corp ID" },
    { key: "agentId", label: "Agent ID" },
    { key: "secret", label: "Secret" },
  ],
  [WebhookType.DINGTALK]: [
    { key: "clientId", label: "Client ID" },
    { key: "clientSecret", label: "Client Secret" },
    { key: "robotCode", label: "Robot Code" },
  ],
  [WebhookType.TEAMS]: [
    { key: "tenantId", label: "Tenant ID" },
    { key: "clientId", label: "Client ID" },
    { key: "clientSecret", label: "Client Secret" },
  ],
};

const UPDATE_MASKS: Record<number, string> = {
  [WebhookType.SLACK]: "value.app_im.slack",
  [WebhookType.FEISHU]: "value.app_im.feishu",
  [WebhookType.LARK]: "value.app_im.lark",
  [WebhookType.WECOM]: "value.app_im.wecom",
  [WebhookType.DINGTALK]: "value.app_im.dingtalk",
  [WebhookType.TEAMS]: "value.app_im_setting_value.teams",
};

// --- Protobuf helpers ---

function webhookTypeFromKey(key: string): WebhookType {
  for (const [num, k] of Object.entries(IM_TYPE_KEY)) {
    if (k === key) return Number(num) as WebhookType;
  }
  return WebhookType.WEBHOOK_TYPE_UNSPECIFIED;
}
function createIMSetting(
  wt: WebhookType,
  init?: Record<string, string>
): AppIMSetting_IMSetting {
  switch (wt) {
    case WebhookType.SLACK:
      return create(AppIMSetting_IMSettingSchema, {
        type: wt,
        payload: {
          case: "slack",
          value: create(AppIMSetting_SlackSchema, init),
        },
      });
    case WebhookType.FEISHU:
      return create(AppIMSetting_IMSettingSchema, {
        type: wt,
        payload: {
          case: "feishu",
          value: create(AppIMSetting_FeishuSchema, init),
        },
      });
    case WebhookType.LARK:
      return create(AppIMSetting_IMSettingSchema, {
        type: wt,
        payload: {
          case: "lark",
          value: create(AppIMSetting_LarkSchema, init),
        },
      });
    case WebhookType.WECOM:
      return create(AppIMSetting_IMSettingSchema, {
        type: wt,
        payload: {
          case: "wecom",
          value: create(AppIMSetting_WecomSchema, init),
        },
      });
    case WebhookType.DINGTALK:
      return create(AppIMSetting_IMSettingSchema, {
        type: wt,
        payload: {
          case: "dingtalk",
          value: create(AppIMSetting_DingTalkSchema, init),
        },
      });
    case WebhookType.TEAMS:
      return create(AppIMSetting_IMSettingSchema, {
        type: wt,
        payload: {
          case: "teams",
          value: create(AppIMSetting_TeamsSchema, init),
        },
      });
    default:
      return create(AppIMSetting_IMSettingSchema, { type: wt });
  }
}

function maskValues(payload: Record<string, unknown>): Record<string, string> {
  const result: Record<string, string> = {};
  for (const [k, v] of Object.entries(payload)) {
    if (k === "$typeName" || k === "$unknown") continue;
    result[k] = typeof v === "string" && v !== "" ? "*********" : "";
  }
  return result;
}

function getStoredIMSetting() {
  const setting = useAppStore
    .getState()
    .getSettingByName(Setting_SettingName.APP_IM);
  if (setting?.value?.value?.case !== "appIm") {
    return create(AppIMSettingSchema, { settings: [] });
  }
  return setting.value.value.value;
}

// --- Derived view model ---

interface IMSettingView {
  type: string;
  typeLabel: string;
  isConfigured: boolean;
  fields: { key: string; label: string }[];
  values: Record<string, string>;
}

function buildSettingsView(
  localSettings: AppIMSetting_IMSetting[],
  configuredTypes: Set<number>
): IMSettingView[] {
  return localSettings.map((item) => {
    const typeKey = IM_TYPE_KEY[item.type] ?? "";
    const fields = IM_FIELDS[item.type] ?? [];
    const payloadObj = (item.payload?.value ?? {}) as Record<string, unknown>;
    return {
      type: typeKey,
      typeLabel: IM_LABELS[item.type] ?? typeKey,
      isConfigured: configuredTypes.has(item.type),
      fields,
      values: configuredTypes.has(item.type)
        ? maskValues(payloadObj)
        : Object.fromEntries(
            fields.map((f) => [f.key, String(payloadObj[f.key] ?? "")])
          ),
    };
  });
}

// --- Component ---

export function IMPage() {
  const { t } = useTranslation();
  const allowEdit = hasWorkspacePermissionV2("bb.settings.set");

  // Subscribe to store changes
  const settingsByName = useAppStore((s) => s.settingsByName);
  const storedSetting = useMemo(() => getStoredIMSetting(), [settingsByName]);

  // Local state
  const [localSettings, setLocalSettings] = useState<AppIMSetting_IMSetting[]>(
    []
  );
  const [localValues, setLocalValues] = useState<Record<string, string>[]>([]);
  const [secretResetKeys, setSecretResetKeys] = useState<
    Record<string, number>
  >({});
  const [pendingSaveType, setPendingSaveType] = useState<string | null>(null);
  const [initialized, setInitialized] = useState(false);

  // Fetch on mount
  useEffect(() => {
    useAppStore
      .getState()
      .getOrFetchSettingByName(Setting_SettingName.APP_IM)
      .then(() => setInitialized(true));
  }, []);

  // Sync local state from store
  const syncFromStore = useCallback(() => {
    const stored = getStoredIMSetting();
    const cloned = stored.settings.map((s) =>
      clone(AppIMSetting_IMSettingSchema, s)
    );
    setLocalSettings(cloned);
  }, []);

  useEffect(() => {
    if (initialized) syncFromStore();
  }, [initialized, storedSetting, syncFromStore]);

  // Derive view model
  const configuredTypes = new Set(storedSetting.settings.map((s) => s.type));
  const settingsView = buildSettingsView(localSettings, configuredTypes);

  // Sync form values when settings view changes
  useEffect(() => {
    setLocalValues(settingsView.map((s) => ({ ...s.values })));
  }, [settingsView.length, initialized]);

  const existingTypes = new Set(localSettings.map((s) => s.type));
  const availableTypes = IM_TYPES.filter(
    (wt) => !configuredTypes.has(wt) && !existingTypes.has(wt)
  ).map((wt) => ({ type: IM_TYPE_KEY[wt], label: IM_LABELS[wt] }));

  // --- Handlers ---

  const handleAdd = (typeKey: string) => {
    const wt = webhookTypeFromKey(typeKey);
    setLocalSettings((prev) => [...prev, createIMSetting(wt)]);
  };

  const handleChangeType = (index: number, newTypeKey: string) => {
    const wt = webhookTypeFromKey(newTypeKey);
    setLocalSettings((prev) => {
      const next = [...prev];
      next[index] = createIMSetting(wt);
      return next;
    });
  };

  const updateField = (index: number, key: string, value: string) => {
    setLocalValues((prev) => {
      const next = [...prev];
      next[index] = { ...next[index], [key]: value };
      return next;
    });
  };

  const isDirty = (index: number) => {
    const local = localValues[index];
    const original = settingsView[index]?.values;
    if (!local || !original) return false;
    return Object.keys(original).some((k) => local[k] !== original[k]);
  };

  const handleDiscard = (index: number) => {
    const original = settingsView[index];
    if (!original) return;
    // If not configured (new item), remove it
    if (!original.isConfigured) {
      setLocalSettings((prev) => prev.filter((_, i) => i !== index));
    } else {
      setSecretResetKeys((prev) => ({
        ...prev,
        [original.type]: (prev[original.type] ?? 0) + 1,
      }));
      setLocalValues((prev) => {
        const next = [...prev];
        next[index] = { ...original.values };
        return next;
      });
    }
  };

  const handleSave = async (index: number, typeKey: string) => {
    const wt = webhookTypeFromKey(typeKey);
    const values = localValues[index] ?? {};
    setPendingSaveType(typeKey);
    try {
      // Send only the provider being saved; the server splices it into the
      // stored setting and leaves the others alone.
      await useAppStore.getState().upsertSetting({
        name: Setting_SettingName.APP_IM,
        value: create(SettingValueSchema, {
          value: {
            case: "appIm",
            value: create(AppIMSettingSchema, {
              settings: [createIMSetting(wt, values)],
            }),
          },
        }),
        updateMask: create(FieldMaskSchema, { paths: [UPDATE_MASKS[wt]] }),
      });
      syncFromStore();
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("common.updated"),
      });
    } finally {
      setPendingSaveType(null);
    }
  };

  const handleDelete = async (index: number, typeKey: string) => {
    const wt = webhookTypeFromKey(typeKey);
    const stored = getStoredIMSetting();
    const wasConfigured = stored.settings.some((s) => s.type === wt);
    if (wasConfigured) {
      // Masking a provider the payload omits removes it.
      await useAppStore.getState().upsertSetting(
        {
          name: Setting_SettingName.APP_IM,
          value: create(SettingValueSchema, {
            value: {
              case: "appIm",
              value: create(AppIMSettingSchema, { settings: [] }),
            },
          }),
          updateMask: create(FieldMaskSchema, { paths: [UPDATE_MASKS[wt]] }),
        },
        { byCaller: true }
      );
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("common.deleted"),
      });
    }
    syncFromStore();
  };

  // --- Render ---

  if (!initialized) return null;

  if (settingsView.length === 0) {
    return (
      <WorkspacePageLayout className="gap-y-4">
        <Description />
        <div className="py-12 border rounded-sm flex flex-col items-center justify-center gap-y-4 text-control-light">
          <span>{t("common.no-data")}</span>
          {availableTypes.length > 0 && (
            <PermissionGuard permissions={["bb.settings.set"]}>
              <Button
                disabled={!allowEdit}
                onClick={() => handleAdd(availableTypes[0].type)}
              >
                <Plus className="h-4 w-4 mr-1" />
                {t("common.create")}
              </Button>
            </PermissionGuard>
          )}
        </div>
      </WorkspacePageLayout>
    );
  }

  return (
    <WorkspacePageLayout className="gap-y-4">
      <Description />

      {settingsView.map((item, i) => (
        <div key={item.type} className="border rounded-sm p-4">
          {item.isConfigured ? (
            <IMTypeLabel type={item.type} label={item.typeLabel} />
          ) : (
            <Select
              value={item.type}
              onValueChange={(value) => {
                if (value !== null) {
                  handleChangeType(i, value);
                }
              }}
            >
              <SelectTrigger className="w-full max-w-xs">
                <SelectValue>{item.typeLabel}</SelectValue>
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={item.type}>{item.typeLabel}</SelectItem>
                {availableTypes
                  .filter((opt) => opt.type !== item.type)
                  .map((opt) => (
                    <SelectItem key={opt.type} value={opt.type}>
                      {opt.label}
                    </SelectItem>
                  ))}
              </SelectContent>
            </Select>
          )}

          <FormFieldGroup density="compact" className="mt-4">
            {item.fields.map((field) => (
              <FormField key={field.key} title={<>{field.label}</>}>
                <SecretInput
                  aria-label={field.label}
                  disabled={!allowEdit}
                  isCreating={!item.isConfigured}
                  resetKey={secretResetKeys[item.type] ?? 0}
                  placeholder={t("common.sensitive-placeholder")}
                  value={localValues[i]?.[field.key] ?? ""}
                  onValueChange={(value) => updateField(i, field.key, value)}
                />
              </FormField>
            ))}
          </FormFieldGroup>

          <div className="flex items-center justify-between mt-4 gap-x-2">
            <div>
              {item.isConfigured && allowEdit && (
                <IntegrationDeleteButton
                  title={item.typeLabel}
                  onConfirm={() => handleDelete(i, item.type)}
                />
              )}
            </div>
            {isDirty(i) && (
              <div className="flex items-center gap-x-2">
                <Button
                  appearance="outline"
                  disabled={!!pendingSaveType}
                  onClick={() => handleDiscard(i)}
                >
                  {t("common.discard-changes")}
                </Button>
                <Button
                  disabled={!!pendingSaveType || !allowEdit}
                  onClick={() => handleSave(i, item.type)}
                >
                  {t("common.save")}
                </Button>
              </div>
            )}
          </div>
        </div>
      ))}

      {availableTypes.length > 0 && (
        <div className="flex justify-end">
          <PermissionGuard permissions={["bb.settings.set"]}>
            <Button
              appearance="outline"
              disabled={!allowEdit}
              onClick={() => handleAdd(availableTypes[0].type)}
            >
              <Plus className="h-4 w-4 mr-1" />
              {t("common.create")}
            </Button>
          </PermissionGuard>
        </div>
      )}
    </WorkspacePageLayout>
  );
}

function Description() {
  const { t } = useTranslation();
  return (
    <WorkspacePageInfo
      description={
        <>
          {t("settings.im-integration.description")}{" "}
          <LearnMoreLink href="https://docs.bytebase.com/change-database/webhook?source=console" />
        </>
      }
    />
  );
}

function IMTypeLabel({ type, label }: { type: string; label: string }) {
  const icon = IM_ICON_MAP[type];
  return (
    <div className="flex items-center gap-x-2">
      {icon && <img src={icon} alt={label} className="h-5 w-5" />}
      <span className="text-sm font-medium">{label}</span>
    </div>
  );
}
function IntegrationDeleteButton({
  title,
  onConfirm,
}: {
  title: string;
  onConfirm: () => Promise<void>;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  return (
    <ConfirmationPopover
      open={open}
      onOpenChange={setOpen}
      title={t("settings.general.im.delete-title", { name: title })}
      confirmLabel={t("common.delete")}
      onConfirm={onConfirm}
      trigger={
        <Button
          appearance="secondary"
          size="sm"
          className="text-error hover:text-error hover:bg-error/10"
          aria-label={t("common.delete")}
        >
          <Trash2 className="size-4" />
        </Button>
      }
    />
  );
}
