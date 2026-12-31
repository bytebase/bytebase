import { create } from "@bufbuild/protobuf";
import { FieldMaskSchema } from "@bufbuild/protobuf/wkt";
import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
// Static image imports — Vite cannot resolve dynamic src in <img>
import dingtalkIcon from "@/assets/im/dingtalk.png";
import feishuIcon from "@/assets/im/feishu.webp";
import slackIcon from "@/assets/im/slack.png";
import teamsIcon from "@/assets/im/teams.svg";
import wecomIcon from "@/assets/im/wecom.png";
import { LearnMoreLink } from "@/components/LearnMoreLink";
import { ListResults } from "@/components/ListFeedback";
import { SecretInput } from "@/components/SecretInput";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ConfirmationPopover } from "@/components/ui/confirmation-popover";
import { FormField, FormFieldGroup } from "@/components/ui/form";
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import {
  WorkspacePageInfo,
  WorkspacePageLayout,
} from "@/components/WorkspacePageLayout";
import { useUnsavedChangesGuard } from "@/hooks/useUnsavedChangesGuard";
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

type IMProviderType = (typeof IM_TYPES)[number];

const IM_TYPE_KEY: Record<IMProviderType, string> = {
  [WebhookType.SLACK]: "SLACK",
  [WebhookType.FEISHU]: "FEISHU",
  [WebhookType.LARK]: "LARK",
  [WebhookType.WECOM]: "WECOM",
  [WebhookType.DINGTALK]: "DINGTALK",
  [WebhookType.TEAMS]: "TEAMS",
};

const IM_LABELS: Record<IMProviderType, string> = {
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

const IM_FIELDS: Record<IMProviderType, { key: string; label: string }[]> = {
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

const UPDATE_MASKS: Record<IMProviderType, string> = {
  [WebhookType.SLACK]: "value.app_im.slack",
  [WebhookType.FEISHU]: "value.app_im.feishu",
  [WebhookType.LARK]: "value.app_im.lark",
  [WebhookType.WECOM]: "value.app_im.wecom",
  [WebhookType.DINGTALK]: "value.app_im.dingtalk",
  [WebhookType.TEAMS]: "value.app_im_setting_value.teams",
};

// --- Protobuf helpers ---

function createIMSetting(
  wt: IMProviderType,
  init: Record<string, string>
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
  }
}

export function IMPage() {
  const { t } = useTranslation();
  const allowEdit = hasWorkspacePermissionV2("bb.settings.set");

  const setting = useAppStore((s) =>
    s.getSettingByName(Setting_SettingName.APP_IM)
  );
  const payload = setting?.value?.value;
  const providers =
    payload?.case === "appIm" ? payload.value.settings : undefined;
  const configuredTypes = new Set(providers?.map((item) => item.type));
  const [attempt, setAttempt] = useState(0);
  const [loaded, setLoaded] = useState(false);
  const [activeType, setActiveType] = useState<IMProviderType | null>(null);
  const [sessionKey, setSessionKey] = useState(0);

  useEffect(() => {
    let current = true;
    const finish = () => {
      if (current) setLoaded(true);
    };
    void useAppStore
      .getState()
      .getOrFetchSettingByName(Setting_SettingName.APP_IM, true)
      .then(finish, finish);
    return () => {
      current = false;
    };
  }, [attempt]);

  const openProvider = (wt: IMProviderType) => {
    setActiveType(wt);
    setSessionKey((k) => k + 1);
  };

  return (
    <WorkspacePageLayout>
      <WorkspacePageInfo
        description={
          <>
            {t("settings.im-integration.description")}{" "}
            <LearnMoreLink href="https://docs.bytebase.com/change-database/webhook?source=console" />
          </>
        }
      />

      {!loaded ? (
        <div role="status">{t("common.loading")}</div>
      ) : (
        <ListResults
          resource={{ label: t("settings.sidebar.im-integration") }}
          failure={providers ? undefined : "initial"}
          onRetry={() => {
            setLoaded(false);
            setAttempt((n) => n + 1);
          }}
        >
          <div className="overflow-hidden rounded-sm border border-block-border">
            <Table>
              <TableHeader>
                <TableRow className="bg-control-bg">
                  <TableHead>
                    {t("settings.export-destinations.provider")}
                  </TableHead>
                  <TableHead className="hidden sm:table-cell">
                    {t("common.status")}
                  </TableHead>
                  <TableHead />
                </TableRow>
              </TableHeader>
              <TableBody>
                {IM_TYPES.map((wt) => {
                  const key = IM_TYPE_KEY[wt];
                  const label = IM_LABELS[wt];
                  const icon = IM_ICON_MAP[key];
                  const configured = configuredTypes.has(wt);
                  const action = !configured
                    ? t("common.configure")
                    : allowEdit
                      ? t("common.edit")
                      : t("common.view");
                  const statusBadge = configured ? (
                    <Badge variant="success" className="whitespace-nowrap">
                      {t("settings.export-destinations.configured")}
                    </Badge>
                  ) : (
                    <Badge className="whitespace-nowrap">
                      {t("settings.export-destinations.not-configured")}
                    </Badge>
                  );
                  return (
                    <TableRow key={key}>
                      <TableCell>
                        <div className="flex items-center gap-x-3">
                          {icon && (
                            <img
                              src={icon}
                              alt=""
                              className="size-6 shrink-0"
                            />
                          )}
                          <div className="flex min-w-0 flex-col items-start gap-y-1">
                            <span className="font-medium text-main">
                              {label}
                            </span>
                            <span className="sm:hidden">{statusBadge}</span>
                          </div>
                        </div>
                      </TableCell>
                      <TableCell className="hidden sm:table-cell">
                        {statusBadge}
                      </TableCell>
                      <TableCell className="text-right">
                        <Button
                          appearance="outline"
                          size="sm"
                          aria-label={`${action} ${label}`}
                          disabled={!configured && !allowEdit}
                          onClick={() => openProvider(wt)}
                        >
                          {action}
                        </Button>
                      </TableCell>
                    </TableRow>
                  );
                })}
              </TableBody>
            </Table>
          </div>
        </ListResults>
      )}

      <IMProviderSheet
        open={activeType !== null}
        providerType={activeType}
        sessionKey={sessionKey}
        isConfigured={activeType !== null && configuredTypes.has(activeType)}
        allowEdit={allowEdit}
        onClose={() => setActiveType(null)}
      />
    </WorkspacePageLayout>
  );
}

function IMProviderSheet({
  open,
  providerType,
  sessionKey,
  isConfigured,
  allowEdit,
  onClose,
}: {
  open: boolean;
  providerType: IMProviderType | null;
  sessionKey: number;
  isConfigured: boolean;
  allowEdit: boolean;
  onClose: () => void;
}) {
  // Keep the last opened provider stable through the sheet close animation.
  const snapshotRef = useRef<{
    type: IMProviderType;
    isConfigured: boolean;
  } | null>(null);
  if (open && providerType !== null) {
    snapshotRef.current = { type: providerType, isConfigured };
  }
  const snapshot = snapshotRef.current;
  const [saving, setSaving] = useState(false);

  const requestClose = () => {
    if (!saving) onClose();
  };

  return (
    <Sheet open={open} onOpenChange={(next) => !next && requestClose()}>
      <SheetContent width="standard" aria-busy={saving}>
        {snapshot && (
          <IMProviderForm
            key={sessionKey}
            providerType={snapshot.type}
            isConfigured={snapshot.isConfigured}
            allowEdit={allowEdit}
            saving={saving}
            setSaving={setSaving}
            onClose={requestClose}
          />
        )}
      </SheetContent>
    </Sheet>
  );
}

function IMProviderForm({
  providerType,
  isConfigured,
  allowEdit,
  saving,
  setSaving,
  onClose,
}: {
  providerType: IMProviderType;
  isConfigured: boolean;
  allowEdit: boolean;
  saving: boolean;
  setSaving: (next: boolean) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const key = IM_TYPE_KEY[providerType];
  const label = IM_LABELS[providerType];
  const icon = IM_ICON_MAP[key];
  const fields = IM_FIELDS[providerType];
  // APP_IM reads redact every field; a write replaces the whole provider.
  const [values, setValues] = useState<Record<string, string>>({});
  const [confirmingDelete, setConfirmingDelete] = useState(false);
  const [errorMessage, setErrorMessage] = useState<string>();

  const isDirty = fields.some(({ key }) => !!values[key]);
  const canSave =
    allowEdit && !saving && fields.every(({ key }) => !!values[key]?.trim());
  useUnsavedChangesGuard(isDirty || saving);

  const handleSave = async () => {
    if (!canSave) return;
    setSaving(true);
    setErrorMessage(undefined);
    try {
      // Send only the provider being saved; the server splices it into the
      // stored setting and leaves the others alone.
      await useAppStore.getState().upsertSetting({
        report: { byCaller: true },
        name: Setting_SettingName.APP_IM,
        value: create(SettingValueSchema, {
          value: {
            case: "appIm",
            value: create(AppIMSettingSchema, {
              settings: [createIMSetting(providerType, values)],
            }),
          },
        }),
        updateMask: create(FieldMaskSchema, {
          paths: [UPDATE_MASKS[providerType]],
        }),
      });
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("common.updated"),
      });
      onClose();
    } catch (error) {
      setErrorMessage(
        error instanceof Error ? error.message : t("common.failed")
      );
    } finally {
      setSaving(false);
    }
  };

  const handleDelete = async () => {
    if (!allowEdit || saving) return;
    setSaving(true);
    setErrorMessage(undefined);
    try {
      // Masking a provider the payload omits removes it.
      await useAppStore.getState().upsertSetting({
        report: { byCaller: true },
        name: Setting_SettingName.APP_IM,
        value: create(SettingValueSchema, {
          value: {
            case: "appIm",
            value: create(AppIMSettingSchema, { settings: [] }),
          },
        }),
        updateMask: create(FieldMaskSchema, {
          paths: [UPDATE_MASKS[providerType]],
        }),
      });
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("common.deleted"),
      });
      onClose();
    } finally {
      setSaving(false);
    }
  };

  return (
    <>
      <SheetHeader>
        <SheetTitle className="flex items-center gap-x-2">
          {icon && <img src={icon} alt="" className="size-5 shrink-0" />}
          <span>{label}</span>
        </SheetTitle>
        <SheetDescription>
          {t("settings.im-integration.description")}{" "}
          <LearnMoreLink href="https://docs.bytebase.com/change-database/webhook?source=console" />
        </SheetDescription>
      </SheetHeader>

      <SheetBody>
        <FormFieldGroup density="compact">
          {isConfigured && allowEdit && (
            <p className="text-sm text-control-light">
              {t("settings.im-integration.replace-credentials")}
            </p>
          )}
          {fields.map((field) => (
            <FormField key={field.key} title={<>{field.label}</>}>
              <SecretInput
                aria-label={field.label}
                disabled={!allowEdit || saving}
                allowEmpty={false}
                placeholder={t("common.sensitive-placeholder")}
                value={values[field.key] ?? ""}
                onValueChange={(value) => {
                  setValues((prev) => ({ ...prev, [field.key]: value }));
                  if (errorMessage) setErrorMessage(undefined);
                }}
              />
            </FormField>
          ))}
        </FormFieldGroup>

        {errorMessage && (
          <Alert variant="error" className="mt-4" description={errorMessage} />
        )}
      </SheetBody>

      <SheetFooter className="justify-between">
        <div>
          {isConfigured && allowEdit && (
            <ConfirmationPopover
              open={confirmingDelete}
              onOpenChange={setConfirmingDelete}
              title={t("settings.general.im.delete-title", { name: label })}
              confirmLabel={t("common.delete")}
              failureTitle={t("common.failed")}
              onConfirm={handleDelete}
              trigger={
                <Button
                  appearance="outline"
                  variant="destructive"
                  disabled={saving}
                >
                  {t("common.delete")}
                </Button>
              }
            />
          )}
        </div>
        <div className="flex items-center gap-x-2">
          <Button appearance="outline" disabled={saving} onClick={onClose}>
            {t("common.cancel")}
          </Button>
          {allowEdit && (
            <Button disabled={!canSave} onClick={handleSave}>
              {t("common.save")}
            </Button>
          )}
        </div>
      </SheetFooter>
    </>
  );
}
