import { create } from "@bufbuild/protobuf";
import { Pencil, Plus, Trash2 } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { v4 as uuidv4 } from "uuid";
import { FeatureAttention } from "@/components/FeatureAttention";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ConfirmationPopover } from "@/components/ui/confirmation-popover";
import { CopyButton } from "@/components/ui/copy-button";
import { IconButton } from "@/components/ui/icon-button";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Tooltip } from "@/components/ui/tooltip";
import {
  WorkspacePageInfo,
  WorkspacePageLayout,
  WorkspacePageToolbar,
} from "@/components/WorkspacePageLayout";
import { useSemanticTypes } from "@/hooks/useSemanticTypes";
import { useUnsavedChangesGuard } from "@/hooks/useUnsavedChangesGuard";
import {
  formatAlgorithmSummary,
  getMaskingType,
} from "@/lib/sensitive-data/components-utils";
import { AgentPageHelpButton } from "@/modules/agent/components/AgentPageHelpButton";
import { DraftHandoffBlockedError } from "@/modules/agent/logic/draftHandoffError";
import {
  type SemanticTypeDraft,
  validateSemanticTypeDraft,
  validateSemanticTypeDraftForSave,
} from "@/modules/agent/logic/semanticTypeDraft";
import {
  registerSemanticTypeDraftTarget,
  type SemanticTypeDraftOrigin,
} from "@/modules/agent/logic/semanticTypeDraftTarget";
import { useAgentStore } from "@/modules/agent/store/agent";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import type { SemanticTypeSetting_SemanticType } from "@/types/proto-es/v1/setting_service_pb";
import {
  SemanticTypeSetting_SemanticTypeSchema,
  Setting_SettingName,
  SettingValueSchema as SettingSettingValueSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import {
  filterSelectableSemanticTypes,
  getSemanticTypeListWithBuiltins,
  isBuiltinSemanticTypeId,
} from "@/types/semanticTypes";
import { hasWorkspacePermissionV2 } from "@/utils";
import { getErrorDetail } from "@/utils/connect";
import { SemanticTypeEditSheet } from "./SemanticTypeEditSheet";

interface ActiveSemanticTypeEditor {
  mode: "CREATE" | "EDIT";
  item: SemanticTypeSetting_SemanticType;
  draftOrigin?: SemanticTypeDraftOrigin;
  draftContext?: Pick<
    SemanticTypeDraftOrigin,
    "workspaceName" | "userName" | "chatId"
  >;
}

function isBuiltinSemanticType(item: SemanticTypeSetting_SemanticType) {
  return isBuiltinSemanticTypeId(item.id);
}

// Custom types sit above the 11 built-in entity types so newly created types
// are immediately visible without scrolling past static defaults.
function toOrderedSemanticTypes(
  semanticTypeList: SemanticTypeSetting_SemanticType[]
): SemanticTypeSetting_SemanticType[] {
  const selectable = filterSelectableSemanticTypes(semanticTypeList);
  const custom = selectable.filter((item) => !isBuiltinSemanticType(item));
  const builtins = selectable.filter((item) => isBuiltinSemanticType(item));
  return [...custom, ...builtins];
}

function getPersistedCustomTypes(
  items: SemanticTypeSetting_SemanticType[]
): SemanticTypeSetting_SemanticType[] {
  return items.filter((item) => !isBuiltinSemanticType(item));
}

export function SemanticTypesPage() {
  const { t } = useTranslation();

  const hasPermission = hasWorkspacePermissionV2("bb.policies.update");
  const hasSensitiveDataFeature = useAppStore((s) =>
    s.hasInstanceFeature(PlanFeature.FEATURE_DATA_MASKING)
  );
  const isReadonly = !hasPermission || !hasSensitiveDataFeature;
  const { semanticTypes } = useSemanticTypes();

  const [items, setItems] = useState<SemanticTypeSetting_SemanticType[]>(() =>
    toOrderedSemanticTypes(semanticTypes)
  );
  const [editorState, setEditorState] =
    useState<ActiveSemanticTypeEditor | null>(null);
  const [editorDirty, setEditorDirty] = useState(false);
  const [loaded, setLoaded] = useState(false);
  const [saving, setSaving] = useState(false);
  const [saveError, setSaveError] = useState<{
    detail?: string;
    draft?: boolean;
  }>();
  const savingRef = useRef(false);
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);

  const [sessionId] = useState(() => uuidv4());
  const workspaceName = useAppStore((s) => s.workspaceResourceName());
  const userName = useAppStore((s) => s.currentUser?.name);

  const pageSignature = JSON.stringify([items, editorState]);
  const revision = useRef({ signature: pageSignature, value: 0 });
  if (revision.current.signature !== pageSignature) {
    revision.current = {
      signature: pageSignature,
      value: revision.current.value + 1,
    };
  }
  const page = useRef({ items, loaded, editorState });
  page.current = { items, loaded, editorState };

  const hasCurrentOwner = useCallback(() => {
    const app = useAppStore.getState();
    return (
      app.workspaceResourceName() === workspaceName &&
      app.currentUser?.name === userName &&
      hasWorkspacePermissionV2("bb.policies.update") &&
      app.hasInstanceFeature(PlanFeature.FEATURE_DATA_MASKING)
    );
  }, [workspaceName, userName]);

  useEffect(() => {
    if (!loaded || isReadonly || !workspaceName || !userName) return;
    let active = true;
    const busy = () => savingRef.current || page.current.editorState !== null;
    const assertAvailable = () => {
      if (!active || !hasCurrentOwner() || !page.current.loaded || busy()) {
        throw new Error("The semantic type editor is no longer available.");
      }
    };
    const unregister = registerSemanticTypeDraftTarget(
      { workspaceName, userName },
      {
        getSnapshot: async () => {
          if (!active || !hasCurrentOwner()) return undefined;
          return {
            sessionId,
            revision: String(revision.current.value),
            busy: busy(),
          };
        },
        open: async (draft, chatId, origin) => {
          assertAvailable();
          const assertSource = () => {
            const agent = useAgentStore.getState();
            const chat = agent.chats.find((chat) => chat.id === chatId);
            if (
              agent.currentChatId !== chatId ||
              !chat ||
              chat.archived ||
              chat.workspaceName !== workspaceName
            ) {
              throw new DraftHandoffBlockedError(
                "The semantic type draft chat has changed."
              );
            }
          };
          const expectedRevision = revision.current.value;
          const context = origin ?? { workspaceName, userName, chatId };
          if (
            context.workspaceName !== workspaceName ||
            context.userName !== userName ||
            context.chatId !== chatId
          ) {
            throw new DraftHandoffBlockedError(
              "The semantic type draft context has changed."
            );
          }
          assertSource();
          const validated = await validateSemanticTypeDraft(draft, context);
          if (revision.current.value !== expectedRevision) {
            throw new DraftHandoffBlockedError(
              "The semantic type editor has changed."
            );
          }
          assertAvailable();
          assertSource();
          setSaveError(undefined);
          setEditorDirty(true);
          setEditorState({
            mode: "CREATE",
            item: create(SemanticTypeSetting_SemanticTypeSchema, validated),
            draftOrigin: origin,
            draftContext: context,
          });
        },
      }
    );
    return () => {
      active = false;
      unregister();
    };
  }, [loaded, isReadonly, workspaceName, userName, sessionId, hasCurrentOwner]);

  useEffect(() => {
    useAppStore
      .getState()
      .getOrFetchSettingByName(Setting_SettingName.SEMANTIC_TYPES)
      .then(() => setLoaded(true));
  }, []);

  useEffect(() => {
    if (!loaded) return;
    setItems(toOrderedSemanticTypes(semanticTypes));
  }, [loaded]);

  const upsertSetting = useCallback(
    async (types: SemanticTypeSetting_SemanticType[], notification: string) => {
      await useAppStore.getState().upsertSetting({
        name: Setting_SettingName.SEMANTIC_TYPES,
        value: create(SettingSettingValueSchema, {
          value: {
            case: "semanticType",
            value: { types },
          },
        }),
      });
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: notification,
      });
    },
    []
  );

  const notifySaveFailure = useCallback(
    (err: unknown, target: "page" | "popover" = "page") => {
      if (!mounted.current) return;
      if (target === "page") setSaveError({ detail: getErrorDetail(err) });
      pushNotification({
        module: "bytebase",
        style: "CRITICAL",
        title: t("settings.sensitive-data.semantic-types.error.save-failed"),
        description: err instanceof Error ? err.message : undefined,
      });
    },
    [t]
  );

  const onAdd = useCallback(() => {
    if (savingRef.current) return;
    setSaveError(undefined);
    setEditorDirty(true);
    setEditorState({
      mode: "CREATE",
      item: create(SemanticTypeSetting_SemanticTypeSchema, {
        id: uuidv4(),
      }),
    });
  }, []);

  const onStartEdit = useCallback((item: SemanticTypeSetting_SemanticType) => {
    if (savingRef.current) return;
    setSaveError(undefined);
    setEditorDirty(false);
    setEditorState({
      mode: "EDIT",
      item,
    });
  }, []);

  const onDismissEditor = useCallback(() => {
    if (savingRef.current) return;
    setSaveError(undefined);
    setEditorState(null);
    setEditorDirty(false);
  }, []);

  const onRemove = useCallback(
    async (id: string): Promise<boolean> => {
      if (savingRef.current || !hasCurrentOwner()) return false;
      const next = items.filter((item) => item.id !== id);
      if (next.length === items.length) return false;
      savingRef.current = true;
      setSaving(true);
      setSaveError(undefined);
      try {
        const types = getPersistedCustomTypes(next);
        await upsertSetting(types, t("common.deleted"));
        if (mounted.current && hasCurrentOwner()) setItems(next);
        return true;
      } catch (err) {
        notifySaveFailure(err, "popover");
        throw err;
      } finally {
        savingRef.current = false;
        if (mounted.current) setSaving(false);
      }
    },
    [upsertSetting, notifySaveFailure, t, items, hasCurrentOwner]
  );

  const saveAgentDraft = useCallback(
    async (
      editor: ActiveSemanticTypeEditor,
      submitted: SemanticTypeSetting_SemanticType
    ) => {
      if (savingRef.current || !editor.draftContext) return;
      savingRef.current = true;
      setSaving(true);
      setSaveError(undefined);
      const expectedRevision = revision.current.value;
      let writeStarted = false;
      const assertCurrent = () => {
        if (
          !mounted.current ||
          !hasCurrentOwner() ||
          editor.draftContext?.workspaceName !== workspaceName ||
          editor.draftContext?.userName !== userName ||
          revision.current.value !== expectedRevision ||
          page.current.editorState !== editor
        ) {
          throw new Error("The semantic type draft is no longer current.");
        }
      };
      try {
        assertCurrent();
        const draft: SemanticTypeDraft = {
          id: submitted.id,
          title: submitted.title,
          description: submitted.description,
          ...(submitted.algorithm ? { algorithm: submitted.algorithm } : {}),
        };
        const { draft: validated, types: existing } =
          await validateSemanticTypeDraftForSave(draft, editor.draftContext);
        assertCurrent();
        const types = [
          ...existing.filter(({ id }) => !isBuiltinSemanticTypeId(id)),
          create(SemanticTypeSetting_SemanticTypeSchema, {
            ...validated,
            icon: submitted.icon,
          }),
        ];
        writeStarted = true;
        await upsertSetting(types, t("common.created"));
        if (editor.draftOrigin) {
          const origin = editor.draftOrigin;
          try {
            useAgentStore
              .getState()
              .recordSemanticTypeDraftHandoff(
                origin.chatId,
                origin.messageId,
                origin.draftId,
                "created"
              );
          } catch {
            // Local chat persistence cannot turn a saved type into a failed save.
          }
        }
        if (mounted.current && hasCurrentOwner()) {
          setItems(
            toOrderedSemanticTypes(getSemanticTypeListWithBuiltins(types, t))
          );
          setEditorState(null);
          setEditorDirty(false);
        }
      } catch {
        const app = useAppStore.getState();
        if (
          !mounted.current ||
          page.current.editorState !== editor ||
          app.workspaceResourceName() !== editor.draftContext.workspaceName ||
          app.currentUser?.name !== editor.draftContext.userName
        ) {
          return;
        }

        // A local access check can block the write before the RPC notifier runs.
        let detail: string | undefined;
        if (!writeStarted && !hasCurrentOwner()) {
          detail = !hasWorkspacePermissionV2("bb.policies.update")
            ? t("common.missing-required-permission", {
                permissions: "bb.policies.update",
              })
            : t("agent.masking.unmask-method.exemption-feature-unavailable");
          pushNotification({
            module: "bytebase",
            style: "CRITICAL",
            title: t("agent.semantic-type-draft.save-failed"),
            description: detail,
          });
        }
        setSaveError({ draft: true, detail });
      } finally {
        savingRef.current = false;
        if (mounted.current) setSaving(false);
      }
    },
    [hasCurrentOwner, workspaceName, userName, upsertSetting, t]
  );

  const onConfirmEditor = useCallback(
    async (submitted: SemanticTypeSetting_SemanticType) => {
      if (savingRef.current || !editorState) return;
      if (editorState.draftContext) {
        await saveAgentDraft(editorState, submitted);
        return;
      }
      if (!hasCurrentOwner()) return;
      savingRef.current = true;
      setSaving(true);
      setSaveError(undefined);
      try {
        const existingCustom = getPersistedCustomTypes(items);
        const nextCustom =
          editorState.mode === "CREATE"
            ? [...existingCustom, submitted]
            : existingCustom.map((existing) =>
                existing.id === submitted.id ? submitted : existing
              );
        const msg = t(
          editorState.mode === "CREATE" ? "common.created" : "common.updated"
        );
        await upsertSetting(nextCustom, msg);
        if (mounted.current && hasCurrentOwner()) {
          setItems(
            toOrderedSemanticTypes(
              getSemanticTypeListWithBuiltins(nextCustom, t)
            )
          );
          setEditorState(null);
          setEditorDirty(false);
        }
      } catch (err) {
        notifySaveFailure(err);
      } finally {
        savingRef.current = false;
        if (mounted.current) setSaving(false);
      }
    },
    [
      editorState,
      saveAgentDraft,
      hasCurrentOwner,
      items,
      t,
      upsertSetting,
      notifySaveFailure,
    ]
  );

  const hasAnyLegacyFallback = useMemo(
    () =>
      items.some(
        (item) =>
          !isBuiltinSemanticType(item) &&
          Boolean(getMaskingType(item.algorithm))
      ),
    [items]
  );

  const customCount = useMemo(
    () => items.filter((item) => !isBuiltinSemanticType(item)).length,
    [items]
  );
  const builtinCount = items.length - customCount;

  const hasUnsavedChanges =
    editorState !== null && (editorState.mode === "CREATE" || editorDirty);
  useUnsavedChangesGuard(hasUnsavedChanges);

  const failureTitle = saveError?.draft
    ? t("agent.semantic-type-draft.save-failed")
    : t("settings.sensitive-data.semantic-types.error.save-failed");
  const saveErrorAlert = saveError && (
    <Alert
      variant="error"
      title={saveError.detail ? failureTitle : undefined}
      description={saveError.detail || failureTitle}
    />
  );

  return (
    <WorkspacePageLayout>
      <FeatureAttention feature={PlanFeature.FEATURE_DATA_MASKING} />
      <WorkspacePageInfo
        description={t("settings.sensitive-data.semantic-types.label")}
      />

      <WorkspacePageToolbar className="flex-wrap gap-y-3">
        <span className="shrink-0 whitespace-nowrap text-sm tabular-nums text-control-light">
          {t("settings.sensitive-data.semantic-types.summary", {
            custom: customCount,
            builtin: builtinCount,
          })}
        </span>
        <div className="ml-auto flex min-w-0 max-w-full flex-wrap items-center justify-end gap-2">
          <AgentPageHelpButton />
          <Button disabled={isReadonly || saving} onClick={onAdd}>
            <Plus />
            {t("common.create")}
          </Button>
        </div>
      </WorkspacePageToolbar>

      {!editorState && saveErrorAlert}

      <div className="overflow-x-auto rounded-sm border border-block-border">
        <Table className={hasAnyLegacyFallback ? "min-w-4xl" : "min-w-2xl"}>
          <TableHeader>
            <TableRow striped={false} className="bg-control-bg/50">
              <TableHead className="w-60">
                {t("settings.sensitive-data.semantic-types.table.title")}
              </TableHead>
              <TableHead className="w-56">{t("common.id")}</TableHead>
              <TableHead>
                {t("settings.sensitive-data.semantic-types.table.description")}
              </TableHead>
              {hasAnyLegacyFallback && (
                <TableHead className="w-64">
                  {t(
                    "settings.sensitive-data.semantic-types.table.masking-algorithm"
                  )}
                </TableHead>
              )}
              {!isReadonly && (
                <TableHead className="w-24 text-right">
                  {t("common.operations")}
                </TableHead>
              )}
            </TableRow>
          </TableHeader>
          <TableBody striped={false}>
            {items.map((item) => (
              <SemanticTypeRow
                key={item.id}
                item={item}
                readonly={isReadonly}
                saving={saving}
                showAlgorithmColumn={hasAnyLegacyFallback}
                onStartEdit={onStartEdit}
                onRemove={onRemove}
              />
            ))}
            {items.length === 0 && (
              <TableRow striped={false}>
                <TableCell
                  colSpan={
                    3 + (hasAnyLegacyFallback ? 1 : 0) + (isReadonly ? 0 : 1)
                  }
                  className="px-4 py-8 text-center text-control-placeholder"
                >
                  {t("common.no-data")}
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </div>

      <SemanticTypeEditSheet
        open={editorState !== null}
        mode={editorState?.mode ?? "CREATE"}
        item={editorState?.item}
        submitting={saving}
        topContent={editorState ? saveErrorAlert : undefined}
        onConfirm={onConfirmEditor}
        onDismiss={onDismissEditor}
        onDirtyChange={setEditorDirty}
      />
    </WorkspacePageLayout>
  );
}

interface SemanticTypeRowProps {
  item: SemanticTypeSetting_SemanticType;
  readonly: boolean;
  saving: boolean;
  showAlgorithmColumn: boolean;
  onStartEdit: (item: SemanticTypeSetting_SemanticType) => void;
  onRemove: (id: string) => Promise<boolean>;
}

function SemanticTypeRow({
  item,
  readonly,
  saving,
  showAlgorithmColumn,
  onStartEdit,
  onRemove,
}: SemanticTypeRowProps) {
  const { t } = useTranslation();
  const [showDeleteConfirm, setShowDeleteConfirm] = useState(false);
  const isBuiltin = isBuiltinSemanticType(item);
  const hasLegacyAlgorithm =
    !isBuiltin && Boolean(getMaskingType(item.algorithm));

  return (
    <TableRow striped={false}>
      <TableCell className="max-w-60">
        <div className="flex min-w-0 items-center gap-2">
          {item.icon && (
            <img
              src={item.icon}
              className="size-5 shrink-0 object-contain"
              alt=""
            />
          )}
          <span
            className="min-w-0 truncate font-medium text-main"
            title={item.title}
          >
            {item.title}
          </span>
          {isBuiltin && (
            <Badge variant="default" className="shrink-0">
              {t("settings.sensitive-data.semantic-types.built-in")}
            </Badge>
          )}
        </div>
      </TableCell>
      <TableCell className="max-w-56">
        <div className="flex min-w-0 items-center gap-1.5">
          <code
            className="min-w-0 truncate font-mono text-xs text-control"
            title={item.id}
          >
            {item.id}
          </code>
          <CopyButton
            content={item.id}
            label={t("settings.sensitive-data.semantic-types.copy-id")}
            size="xs"
            className="shrink-0"
          />
        </div>
      </TableCell>
      <TableCell>
        {item.description ? (
          <span
            className="line-clamp-2 text-sm text-control-light"
            title={item.description}
          >
            {item.description}
          </span>
        ) : (
          <span className="text-sm text-control-placeholder">—</span>
        )}
      </TableCell>
      {showAlgorithmColumn && (
        <TableCell>
          {hasLegacyAlgorithm ? (
            <div className="flex flex-wrap items-center gap-1.5">
              <span className="text-sm text-main">
                {formatAlgorithmSummary(item.algorithm, t)}
              </span>
              <Badge variant="attention" className="shrink-0">
                {t(
                  "settings.sensitive-data.semantic-types.legacy-fallback-algorithm"
                )}
              </Badge>
            </div>
          ) : (
            <span className="text-sm text-control-light">
              {t("settings.sensitive-data.semantic-types.managed-by-rules")}
            </span>
          )}
        </TableCell>
      )}
      {!readonly && (
        <TableCell>
          <div className="flex items-center justify-end gap-1">
            {!isBuiltin && (
              <>
                <Tooltip
                  content={t(
                    "settings.sensitive-data.semantic-types.edit-title"
                  )}
                >
                  <IconButton
                    type="button"
                    icon={Pencil}
                    size="sm"
                    appearance="secondary"
                    aria-label={t("common.edit")}
                    disabled={saving}
                    onClick={() => onStartEdit(item)}
                  />
                </Tooltip>
                <ConfirmationPopover
                  open={showDeleteConfirm}
                  onOpenChange={setShowDeleteConfirm}
                  title={t(
                    "settings.sensitive-data.semantic-types.table.delete"
                  )}
                  description={item.title}
                  confirmLabel={t("common.delete")}
                  failureTitle={t("common.failed")}
                  disabled={saving}
                  onConfirm={() => onRemove(item.id)}
                  trigger={
                    <IconButton
                      type="button"
                      icon={Trash2}
                      size="sm"
                      appearance="secondary"
                      aria-label={t("common.delete")}
                      disabled={saving}
                    />
                  }
                />
              </>
            )}
          </div>
        </TableCell>
      )}
    </TableRow>
  );
}
