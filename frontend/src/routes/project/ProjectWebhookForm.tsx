import { clone } from "@bufbuild/protobuf";
import { isEqual } from "lodash-es";
import { EllipsisVertical, Info } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { useTranslation } from "react-i18next";
import { router } from "@/app/router";
import {
  PROJECT_V1_ROUTE_WEBHOOK_DETAIL,
  PROJECT_V1_ROUTE_WEBHOOKS,
  WORKSPACE_ROUTE_IM,
} from "@/app/router/handles";
import { ExternalUrlAlert } from "@/components/ExternalUrlAlert";
import { RouterLink } from "@/components/RouterLink";
import {
  Alert,
  AlertActions,
  alertActionLinkClassName,
} from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { ConfirmationPopover } from "@/components/ui/confirmation-popover";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { FormField, FormFieldGroup, FormSection } from "@/components/ui/form";
import { HelpPopover } from "@/components/ui/help-popover";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Separator } from "@/components/ui/separator";
import { StickyActionFooter } from "@/components/ui/sticky-action-footer";
import { Switch } from "@/components/ui/switch";
import { WebhookTypeIcon } from "@/components/WebhookTypeIcon";
import { useUnsavedChangesGuard } from "@/hooks/useUnsavedChangesGuard";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import {
  projectWebhookV1ActivityItemList,
  projectWebhookV1TypeItemList,
} from "@/types";
import { State } from "@/types/proto-es/v1/common_pb";
import type {
  Activity_Type,
  Project,
  Webhook,
} from "@/types/proto-es/v1/project_service_pb";
import { WebhookSchema } from "@/types/proto-es/v1/project_service_pb";
import { Setting_SettingName } from "@/types/proto-es/v1/setting_service_pb";
import { extractProjectWebhookID, hasProjectPermissionV2 } from "@/utils";
import { getErrorDetail } from "@/utils/connect";
import { findAddedWebhook } from "./webhookCreation";

interface Props {
  allowEdit?: boolean;
  create: boolean;
  project: Project;
  webhook: Webhook;
}

export function ProjectWebhookForm({
  allowEdit = true,
  create,
  project,
  webhook,
}: Props) {
  const { t } = useTranslation();
  const createProjectWebhook = useAppStore(
    (state) => state.createProjectWebhook
  );
  const updateProjectWebhook = useAppStore(
    (state) => state.updateProjectWebhook
  );
  const deleteProjectWebhook = useAppStore(
    (state) => state.deleteProjectWebhook
  );
  const testProjectWebhook = useAppStore((state) => state.testProjectWebhook);

  const [state, setState] = useState<Webhook>(() =>
    clone(WebhookSchema, webhook)
  );
  const [loading, setLoading] = useState(false);
  const [failure, setFailure] = useState<{
    draft: Webhook;
    message: string;
    title?: string;
  }>();
  const error = failure?.draft === state ? failure : undefined;
  const [createdDraft, setCreatedDraft] = useState<Webhook>();
  const [deleteTarget, setDeleteTarget] = useState<{
    projectName: string;
    webhook: Webhook;
  } | null>(null);
  const [deleteAnchor, setDeleteAnchor] = useState<HTMLElement | null>(null);
  const currentScope = useRef({
    projectName: project.name,
    webhookName: webhook.name,
    allowEdit,
    create,
  });
  currentScope.current = {
    projectName: project.name,
    webhookName: webhook.name,
    allowEdit,
    create,
  };
  const deleteTargetRef = useRef(deleteTarget);
  deleteTargetRef.current = deleteTarget;
  useEffect(() => {
    setDeleteTarget(null);
  }, [project.name, webhook.name]);

  // Sync state when webhook prop changes (e.g. navigating to a different webhook)
  useEffect(() => {
    setState(clone(WebhookSchema, webhook));
    setCreatedDraft(undefined);
  }, [webhook]);

  // Fetch IM setting on mount
  useEffect(() => {
    useAppStore.getState().getOrFetchSettingByName(Setting_SettingName.APP_IM);
  }, []);

  const webhookTypeItemList = useMemo(() => projectWebhookV1TypeItemList(), []);
  const webhookActivityItemList = useMemo(
    () => projectWebhookV1ActivityItemList(),
    []
  );

  const selectedWebhook = useMemo(
    () => webhookTypeItemList.find((item) => item.type === state.type),
    [webhookTypeItemList, state.type]
  );

  const settingsByName = useAppStore((s) => s.settingsByName);
  const imSetting = useMemo(() => {
    const setting = useAppStore
      .getState()
      .getSettingByName(Setting_SettingName.APP_IM);
    if (!setting?.value?.value) return undefined;
    const value = setting.value.value;
    if (value.case === "appIm") return value.value;
    return undefined;
  }, [settingsByName]);

  const imApp = useMemo(() => {
    if (!selectedWebhook?.supportDirectMessage) return undefined;
    return imSetting?.settings.find(
      (setting) => setting.type === selectedWebhook.type
    );
  }, [imSetting, selectedWebhook]);

  // Mirrors webhook.IsPowerAutomateURL in the backend, which is the authority:
  // both the apex and any subdomain, because ValidateWebhookURL accepts both.
  // The client needs its own copy for a URL the server has never seen, which is
  // every URL on the create form and any the user types over a saved one; for a
  // saved URL it uses the server's answer instead, below.
  const isPowerAutomateURL = useMemo(() => {
    try {
      const hostname = new URL(state.url).hostname.toLowerCase();
      return (
        hostname.endsWith(".powerplatform.com") ||
        hostname === "powerplatform.com" ||
        hostname.endsWith(".logic.azure.com") ||
        hostname === "logic.azure.com"
      );
    } catch {
      return false;
    }
  }, [state.url]);

  // A saved webhook reads back with no URL, since the URL is the credential for
  // posting into the customer's chat. The field is empty until the user types a
  // replacement, and testing an untouched webhook sends no URL at all: the
  // server posts to the one it has stored.
  const urlHidden = useMemo(() => !create && !state.url, [create, state.url]);

  // Whether the URL in play rules direct messages out. For a saved webhook the
  // client cannot tell, because the read does not return the URL, so the server
  // says: url_supports_direct_message is false for a Power Automate workflow
  // endpoint, which direct messages bypass entirely. It describes the STORED
  // URL under its STORED type, so it only answers while both are untouched.
  const urlSupportsDirectMessage = useMemo(() => {
    if (urlHidden && state.type === webhook.type) {
      return webhook.urlSupportsDirectMessage;
    }
    return !isPowerAutomateURL;
  }, [urlHidden, state.type, webhook, isPowerAutomateURL]);

  const webhookSupportDirectMessage = useMemo(
    () => selectedWebhook?.supportDirectMessage && urlSupportsDirectMessage,
    [selectedWebhook, urlSupportsDirectMessage]
  );

  const activitySupportDirectMessage = useMemo(
    () =>
      state.notificationTypes.some(
        (event) =>
          webhookActivityItemList.find((item) => item.activity === event)
            ?.supportDirectMessage
      ),
    [state.notificationTypes, webhookActivityItemList]
  );

  const valueChanged = useMemo(
    () => !isEqual(webhook, state),
    [webhook, state]
  );

  const alreadyCreated = create && isEqual(state, createdDraft);
  useUnsavedChangesGuard(valueChanged && !alreadyCreated);

  const allowCreate = useMemo(
    () =>
      state.title.trim() !== "" &&
      state.url.trim() !== "" &&
      state.notificationTypes.length > 0,
    [state.title, state.url, state.notificationTypes]
  );

  const isEventOn = useCallback(
    (type: Activity_Type) => state.notificationTypes.includes(type),
    [state.notificationTypes]
  );

  const toggleEvent = useCallback((type: Activity_Type, on: boolean) => {
    setState((prev) => {
      const types = [...prev.notificationTypes];
      if (on) {
        if (!types.includes(type)) types.push(type);
      } else {
        const idx = types.indexOf(type);
        if (idx >= 0) types.splice(idx, 1);
      }
      types.sort((a, b) => a - b);
      return clone(WebhookSchema, { ...prev, notificationTypes: types });
    });
  }, []);

  const updateField = useCallback(
    <K extends keyof Webhook>(field: K, value: Webhook[K]) => {
      setState((prev) => clone(WebhookSchema, { ...prev, [field]: value }));
    },
    []
  );

  const discardChanges = useCallback(() => {
    setState(clone(WebhookSchema, webhook));
  }, [webhook]);

  const cancel = useCallback(() => {
    router.push({ name: PROJECT_V1_ROUTE_WEBHOOKS });
  }, []);

  const withLoading = useCallback(
    async <T,>(fn: () => Promise<T>): Promise<T | void> => {
      setFailure(undefined);
      setLoading(true);
      try {
        return await fn();
      } catch (error: unknown) {
        setFailure({
          draft: state,
          message: getErrorDetail(error) || t("common.failed"),
        });
      } finally {
        setLoading(false);
      }
    },
    [state, t]
  );

  const createWebhook = useCallback(() => {
    withLoading(async () => {
      const updatedProject = await createProjectWebhook(project.name, state, {
        byCaller: true,
      });
      useAppStore
        .getState()
        .updateProjectCache({ ...project, ...updatedProject });
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("project.webhook.success-created-prompt", {
          name: state.title,
        }),
      });
      // Straight to the new webhook when the response says which one it is,
      // and to the list when it does not. Guessing would open somebody else's
      // webhook for editing, and staying put would strand the user on a create
      // form for a webhook that already exists.
      const createdWebhook = findAddedWebhook(
        project.webhooks,
        updatedProject.webhooks,
        state
      );
      // The router checks the leave guard synchronously, before batched updates render.
      flushSync(() => setCreatedDraft(state));
      router.push(
        createdWebhook
          ? {
              name: PROJECT_V1_ROUTE_WEBHOOK_DETAIL,
              params: {
                webhookResourceId: extractProjectWebhookID(createdWebhook.name),
              },
            }
          : { name: PROJECT_V1_ROUTE_WEBHOOKS }
      );
    });
  }, [project, state, createProjectWebhook, t, withLoading]);

  const updateWebhook = useCallback(() => {
    withLoading(async () => {
      const updateMask: string[] = [];
      if (state.title !== webhook.title) updateMask.push("title");
      if (state.url !== webhook.url) updateMask.push("url");
      if (state.directMessage !== webhook.directMessage)
        updateMask.push("direct_message");
      if (!isEqual(state.notificationTypes, webhook.notificationTypes))
        updateMask.push("notification_type");

      const updatedProject = await updateProjectWebhook(state, updateMask, {
        byCaller: true,
      });
      useAppStore
        .getState()
        .updateProjectCache({ ...project, ...updatedProject });
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("project.webhook.success-updated-prompt", {
          name: state.title,
        }),
      });
    });
  }, [project, state, webhook, updateProjectWebhook, t, withLoading]);

  const deleteWebhook = useCallback(async () => {
    const target = deleteTarget;
    const scope = currentScope.current;
    if (
      !target ||
      deleteTargetRef.current !== target ||
      scope.projectName !== target.projectName ||
      scope.webhookName !== target.webhook.name ||
      !scope.allowEdit ||
      scope.create
    )
      return false;
    const currentProject = useAppStore
      .getState()
      .getProjectByName(target.projectName);
    if (
      !currentProject ||
      currentProject.state === State.DELETED ||
      !hasProjectPermissionV2(currentProject, "bb.projects.update")
    )
      return false;
    const name = target.webhook.title;
    const updatedProject = await deleteProjectWebhook(target.webhook);
    useAppStore
      .getState()
      .updateProjectCache({ ...currentProject, ...updatedProject });
    if (
      currentScope.current.projectName !== target.projectName ||
      currentScope.current.webhookName !== target.webhook.name ||
      deleteTargetRef.current !== target
    )
      return;
    pushNotification({
      module: "bytebase",
      style: "SUCCESS",
      title: t("project.webhook.success-deleted-prompt", { name }),
    });
    cancel();
  }, [deleteTarget, deleteProjectWebhook, t, cancel]);

  const testWebhook = useCallback(() => {
    withLoading(async () => {
      const result = await testProjectWebhook(project, state, {
        byCaller: true,
      });
      if (result.error) {
        setFailure({
          draft: state,
          title: t("project.webhook.fail-tested-title"),
          message: result.error,
        });
      } else {
        pushNotification({
          module: "bytebase",
          style: "SUCCESS",
          title: t("project.webhook.success-tested-prompt"),
        });
      }
    });
  }, [project, state, testProjectWebhook, t, withLoading]);

  return (
    <div className="flex h-full flex-col">
      <div className="flex-1 px-4 pt-4 pb-8 sm:px-6">
        {!create && (
          <>
            <div className="flex flex-row items-center justify-between">
              <div className="flex flex-row items-center gap-x-2">
                <WebhookTypeIcon type={webhook.type} className="size-6" />
                <h1 className="text-2xl font-semibold text-main">
                  {webhook.title}
                </h1>
              </div>
              {allowEdit && (
                <DetailDropdown
                  loading={loading}
                  onDelete={(anchor) => {
                    if (
                      !allowEdit ||
                      create ||
                      !webhook.name.startsWith(`${project.name}/webhooks/`)
                    )
                      return;
                    setDeleteAnchor(anchor);
                    setDeleteTarget({
                      projectName: project.name,
                      webhook: clone(WebhookSchema, webhook),
                    });
                  }}
                />
              )}
            </div>
            <Separator className="mt-4" />
          </>
        )}

        {/* Missing external URL warning */}
        <ExternalUrlAlert className="mt-4" />

        <div className="divide-y divide-block-border" inert={loading}>
          <FormSection title={t("common.general")}>
            <FormFieldGroup className="max-w-xl">
              {/* Destination type selector (create only) */}
              {create && (
                <FormField title={t("project.webhook.destination")}>
                  <label className="sr-only" htmlFor="webhook-destination">
                    {t("project.webhook.destination")}{" "}
                    <span className="text-error">*</span>
                  </label>
                  <Select
                    disabled={!allowEdit}
                    value={String(state.type)}
                    onValueChange={(value) => {
                      if (value) updateField("type", Number(value));
                    }}
                  >
                    <SelectTrigger id="webhook-destination" className="w-full">
                      <SelectValue>
                        {
                          webhookTypeItemList.find(
                            (item) => item.type === state.type
                          )?.name
                        }
                      </SelectValue>
                    </SelectTrigger>
                    <SelectContent>
                      {webhookTypeItemList.map((item) => (
                        <SelectItem key={item.type} value={String(item.type)}>
                          <span className="flex items-center gap-x-2">
                            <WebhookTypeIcon
                              type={item.type}
                              className="size-4"
                            />
                            {item.name}
                          </span>
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </FormField>
              )}

              {/* Name */}
              <FormField
                title={
                  <>
                    {t("common.name")} <span className="text-error">*</span>
                  </>
                }
              >
                <Input
                  className="w-full"
                  placeholder={`${selectedWebhook?.name ?? "My"} Webhook`}
                  value={state.title}
                  onChange={(e) => updateField("title", e.target.value)}
                  disabled={!allowEdit}
                />
              </FormField>

              {/* URL */}
              <FormField
                title={
                  <>
                    {t("project.webhook.webhook-url")}{" "}
                    <span className="text-error">*</span>
                  </>
                }
                description={
                  <>
                    {t("project.webhook.creation.desc", {
                      destination: selectedWebhook?.name,
                    })}{" "}
                    <a
                      href={selectedWebhook?.docUrl}
                      target="_blank"
                      rel="noreferrer"
                      className="normal-link"
                    >
                      {t("project.webhook.creation.view-doc", {
                        destination: selectedWebhook?.name,
                      })}
                    </a>
                    .
                  </>
                }
              >
                <Input
                  className="w-full"
                  placeholder={selectedWebhook?.urlPlaceholder}
                  value={state.url}
                  onChange={(e) => updateField("url", e.target.value)}
                  disabled={!allowEdit}
                />
                {urlHidden && (
                  <div className="mt-1 text-sm text-control-light">
                    {t("project.webhook.url-hidden")}
                  </div>
                )}
              </FormField>
            </FormFieldGroup>
          </FormSection>

          <FormSection
            title={
              <>
                {t("project.webhook.triggering-activity")}{" "}
                <span className="text-error">*</span>
              </>
            }
          >
            <FormFieldGroup className="max-w-xl">
              <div className="flex flex-col gap-y-4">
                {webhookActivityItemList.map((item) => (
                  <div key={item.activity}>
                    <div className="flex items-center gap-x-1">
                      <label className="flex items-center gap-x-2 cursor-pointer">
                        <Checkbox
                          disabled={!allowEdit}
                          checked={isEventOn(item.activity)}
                          onCheckedChange={(checked) =>
                            toggleEvent(item.activity, checked)
                          }
                        />
                        <span className="text-sm">{item.title}</span>
                      </label>
                      {webhookSupportDirectMessage &&
                        item.supportDirectMessage && (
                          <HelpPopover
                            label={item.title}
                            icon={Info}
                            content={t(
                              "project.webhook.activity-support-direct-message"
                            )}
                          />
                        )}
                    </div>
                    <div className="text-sm text-control-light ml-6">
                      {item.label}
                    </div>
                  </div>
                ))}
              </div>

              {/* Direct messages */}
              {webhookSupportDirectMessage && (
                <>
                  <Separator />
                  <div className="flex flex-col gap-y-2">
                    <div className="text-sm font-medium text-main">
                      {t("project.webhook.direct-messages")}
                    </div>
                    <Alert
                      role="note"
                      variant="info"
                      description={
                        imApp
                          ? t("project.webhook.direct-messages-tip")
                          : t("project.webhook.direct-messages-warning")
                      }
                      actions={
                        !imApp ? (
                          <AlertActions>
                            <RouterLink
                              to={{ name: WORKSPACE_ROUTE_IM }}
                              target="_blank"
                              rel="noreferrer"
                              className={alertActionLinkClassName()}
                            >
                              {t("common.configure-now")}
                            </RouterLink>
                          </AlertActions>
                        ) : undefined
                      }
                    />
                    <span className="text-sm text-control-light">
                      {t("project.webhook.direct-messages-description")}
                      <ul className="list-disc pl-4">
                        {webhookActivityItemList
                          .filter((item) => item.supportDirectMessage)
                          .map((item) => (
                            <li key={item.activity}>{item.title}</li>
                          ))}
                      </ul>
                    </span>
                    <div className="flex items-center pt-1">
                      <label className="flex items-center gap-x-2 cursor-pointer">
                        <Switch
                          checked={state.directMessage}
                          disabled={!allowEdit || !activitySupportDirectMessage}
                          onCheckedChange={(checked) =>
                            updateField("directMessage", checked)
                          }
                        />
                        <span className="text-sm">
                          {t("project.webhook.enable-direct-messages")}
                        </span>
                      </label>
                    </div>
                  </div>
                </>
              )}
            </FormFieldGroup>
          </FormSection>
        </div>
      </div>

      {/* Footer */}
      {allowEdit && (
        <div className="sticky bottom-0 z-10 bg-background">
          {error && (
            <div className="max-h-[30dvh] overflow-y-auto px-(--page-inset) py-2">
              <Alert
                variant="error"
                title={error.title}
                description={error.message}
              />
            </div>
          )}
          <StickyActionFooter
            left={
              create ? (
                <Button
                  appearance="outline"
                  disabled={loading}
                  onClick={cancel}
                >
                  {t("common.cancel")}
                </Button>
              ) : valueChanged ? (
                <Button
                  appearance="outline"
                  disabled={loading}
                  onClick={discardChanges}
                >
                  {t("common.discard-changes")}
                </Button>
              ) : undefined
            }
            right={
              <div className="flex flex-wrap items-center gap-2">
                <Button
                  appearance="outline"
                  disabled={(!state.url && !urlHidden) || loading}
                  onClick={testWebhook}
                >
                  {t("project.webhook.test-webhook")}
                </Button>
                {create ? (
                  <Button
                    disabled={!allowCreate || alreadyCreated || loading}
                    onClick={createWebhook}
                  >
                    {t("common.create")}
                  </Button>
                ) : (
                  <Button
                    disabled={
                      loading ||
                      !valueChanged ||
                      state.notificationTypes.length === 0
                    }
                    onClick={updateWebhook}
                  >
                    {t("common.update")}
                  </Button>
                )}
              </div>
            }
          />
        </div>
      )}

      <ConfirmationPopover
        failureTitle={t("common.failed")}
        key={`${project.name}:${webhook.name}`}
        open={
          deleteTarget !== null &&
          deleteTarget.projectName === project.name &&
          deleteTarget.webhook.name === webhook.name
        }
        onOpenChange={(open) => {
          if (!open) setDeleteTarget(null);
        }}
        anchor={deleteAnchor}
        title={t("project.webhook.deletion.confirm-title", {
          title: deleteTarget?.webhook.title,
        })}
        description={t("project.webhook.deletion.description")}
        confirmLabel={t("common.delete")}
        onConfirm={deleteWebhook}
      />
    </div>
  );
}

function DetailDropdown({
  loading,
  onDelete,
}: {
  loading: boolean;
  onDelete: (anchor: HTMLElement | null) => void;
}) {
  const { t } = useTranslation();
  const triggerRef = useRef<HTMLButtonElement>(null);

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        ref={triggerRef}
        className="p-1 rounded-xs hover:bg-control-bg outline-hidden"
      >
        <EllipsisVertical className="size-4" />
      </DropdownMenuTrigger>
      <DropdownMenuContent>
        <DropdownMenuItem
          className="text-error"
          disabled={loading}
          onClick={() => onDelete(triggerRef.current)}
        >
          {t("common.delete")}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
