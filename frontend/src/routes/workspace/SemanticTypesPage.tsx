import { create } from "@bufbuild/protobuf";
import { Check, Pencil, Plus, Trash2, Undo2, X } from "lucide-react";
import { useCallback, useEffect, useId, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { v4 as uuidv4 } from "uuid";
import { FeatureAttention } from "@/components/FeatureAttention";
import { MaskingAlgorithmDrawer } from "@/components/MaskingAlgorithmDrawer";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ConfirmationPopover } from "@/components/ui/confirmation-popover";
import { FormError } from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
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
import type {
  Algorithm,
  SemanticTypeSetting_SemanticType,
} from "@/types/proto-es/v1/setting_service_pb";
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

type SemanticItemMode = "NORMAL" | "CREATE" | "EDIT";

interface SemanticItem {
  mode: SemanticItemMode;
  dirty: boolean;
  item: SemanticTypeSetting_SemanticType;
  originalItem?: SemanticTypeSetting_SemanticType;
  draftOrigin?: SemanticTypeDraftOrigin;
  draftContext?: Pick<
    SemanticTypeDraftOrigin,
    "workspaceName" | "userName" | "chatId"
  >;
}

function isBuiltinSemanticType(item: SemanticTypeSetting_SemanticType) {
  return isBuiltinSemanticTypeId(item.id);
}

function getPersistedSemanticTypes(
  items: SemanticItem[],
  configuredSemanticTypes: SemanticTypeSetting_SemanticType[]
) {
  const configuredById = new Map(
    configuredSemanticTypes.map((tp) => [tp.id, tp])
  );
  return items.flatMap(({ item, mode, originalItem }) => {
    if (isBuiltinSemanticType(item)) return [];
    if (mode === "NORMAL") return [item];
    if (mode === "EDIT") {
      const persisted = originalItem ?? configuredById.get(item.id);
      return persisted ? [persisted] : [];
    }
    return [];
  });
}

function toSemanticItems(
  semanticTypeList: SemanticTypeSetting_SemanticType[]
): SemanticItem[] {
  return filterSelectableSemanticTypes(semanticTypeList).map((item) => ({
    dirty: false,
    item,
    mode: "NORMAL",
  }));
}

export function SemanticTypesPage() {
  const { t } = useTranslation();

  const hasPermission = hasWorkspacePermissionV2("bb.policies.update");
  const hasSensitiveDataFeature = useAppStore((s) =>
    s.hasInstanceFeature(PlanFeature.FEATURE_DATA_MASKING)
  );
  const isReadonly = !hasPermission || !hasSensitiveDataFeature;
  const { configuredSemanticTypes, semanticTypes } = useSemanticTypes();

  const [items, setItems] = useState<SemanticItem[]>(() =>
    toSemanticItems(semanticTypes)
  );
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
  const [algorithmDrawer, setAlgorithmDrawer] = useState<{
    index: number;
    algorithm?: Algorithm;
  } | null>(null);
  const pageSignature = JSON.stringify([items, algorithmDrawer]);
  const revision = useRef({ signature: pageSignature, value: 0 });
  if (revision.current.signature !== pageSignature) {
    revision.current = {
      signature: pageSignature,
      value: revision.current.value + 1,
    };
  }
  const page = useRef({ items, loaded, algorithmDrawer });
  page.current = { items, loaded, algorithmDrawer };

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
    const busy = () =>
      savingRef.current ||
      page.current.algorithmDrawer !== null ||
      page.current.items.some(({ mode }) => mode !== "NORMAL");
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
          setItems((current) => [
            ...current,
            {
              mode: "CREATE",
              dirty: false,
              item: create(SemanticTypeSetting_SemanticTypeSchema, validated),
              draftOrigin: origin,
              draftContext: context,
            },
          ]);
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
    setItems(toSemanticItems(semanticTypes));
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
    setItems((prev) => [
      ...prev,
      {
        mode: "CREATE",
        dirty: false,
        item: create(SemanticTypeSetting_SemanticTypeSchema, {
          id: uuidv4(),
        }),
      },
    ]);
  }, []);

  const onStartEdit = useCallback((index: number) => {
    if (savingRef.current) return;
    setSaveError(undefined);
    setItems((prev) => {
      const next = [...prev];
      next[index] = {
        ...next[index],
        mode: "EDIT",
        originalItem: next[index].item,
      };
      return next;
    });
  }, []);

  const onRemove = useCallback(
    async (index: number): Promise<boolean> => {
      if (savingRef.current || !hasCurrentOwner()) return false;
      const current = items[index];
      if (!current) return false;
      const next = [...items];
      next.splice(index, 1);
      if (current.mode === "CREATE") {
        setSaveError(undefined);
        setItems(next);
        return true;
      }
      savingRef.current = true;
      setSaving(true);
      setSaveError(undefined);
      try {
        const types = getPersistedSemanticTypes(next, configuredSemanticTypes);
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
    [
      upsertSetting,
      notifySaveFailure,
      t,
      items,
      configuredSemanticTypes,
      hasCurrentOwner,
    ]
  );

  const saveAgentDraft = useCallback(
    async (index: number, current: SemanticItem) => {
      if (savingRef.current || !current.draftContext) return;
      savingRef.current = true;
      setSaving(true);
      setSaveError(undefined);
      const expectedRevision = revision.current.value;
      let writeStarted = false;
      const assertCurrent = () => {
        if (
          !mounted.current ||
          !hasCurrentOwner() ||
          current.draftContext?.workspaceName !== workspaceName ||
          current.draftContext?.userName !== userName ||
          revision.current.value !== expectedRevision ||
          page.current.items[index] !== current
        ) {
          throw new Error("The semantic type draft is no longer current.");
        }
      };
      try {
        assertCurrent();
        const draft: SemanticTypeDraft = {
          id: current.item.id,
          title: current.item.title,
          description: current.item.description,
          ...(current.item.algorithm
            ? { algorithm: current.item.algorithm }
            : {}),
        };
        const { draft: validated, types: existing } =
          await validateSemanticTypeDraftForSave(draft, current.draftContext);
        assertCurrent();
        const types = [
          ...existing.filter(({ id }) => !isBuiltinSemanticTypeId(id)),
          create(SemanticTypeSetting_SemanticTypeSchema, {
            ...validated,
            icon: current.item.icon,
          }),
        ];
        writeStarted = true;
        await upsertSetting(types, t("common.created"));
        if (current.draftOrigin) {
          const origin = current.draftOrigin;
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
          setItems((rows) => {
            const pending = rows.filter(
              (row) => row !== current && row.mode !== "NORMAL"
            );
            const pendingIds = new Set(pending.map(({ item }) => item.id));
            return [
              ...toSemanticItems(
                getSemanticTypeListWithBuiltins(types, t).filter(
                  ({ id }) => !pendingIds.has(id)
                )
              ),
              ...pending,
            ];
          });
        }
      } catch {
        const app = useAppStore.getState();
        if (
          !mounted.current ||
          page.current.items[index] !== current ||
          app.workspaceResourceName() !== current.draftContext.workspaceName ||
          app.currentUser?.name !== current.draftContext.userName
        )
          return;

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

  const onConfirm = useCallback(
    async (index: number) => {
      if (savingRef.current) return;
      const current = items[index];
      if (!current) return;
      if (current.draftContext) {
        await saveAgentDraft(index, current);
        return;
      }
      savingRef.current = true;
      setSaving(true);
      setSaveError(undefined);
      try {
        const msg = t(
          current.mode === "CREATE" ? "common.created" : "common.updated"
        );
        const next = [...items];
        next[index] = {
          ...current,
          dirty: false,
          mode: "NORMAL",
          originalItem: undefined,
        };
        const types = getPersistedSemanticTypes(next, configuredSemanticTypes);
        await upsertSetting(types, msg);
        if (mounted.current) setItems(next);
      } catch (err) {
        notifySaveFailure(err);
      } finally {
        savingRef.current = false;
        if (mounted.current) setSaving(false);
      }
    },
    [
      upsertSetting,
      notifySaveFailure,
      t,
      items,
      configuredSemanticTypes,
      saveAgentDraft,
    ]
  );

  const onCancel = useCallback(
    (index: number) => {
      if (savingRef.current) return;
      setSaveError(undefined);
      setItems((prev) => {
        const next = [...prev];
        const item = next[index];
        if (item.mode === "CREATE") {
          next.splice(index, 1);
        } else {
          const origin =
            item.originalItem ??
            configuredSemanticTypes.find((s) => s.id === item.item.id);
          if (origin) {
            next[index] = { item: origin, mode: "NORMAL", dirty: false };
          }
        }
        return next;
      });
    },
    [configuredSemanticTypes]
  );

  const onInput = useCallback(
    (
      index: number,
      updater: (
        item: SemanticTypeSetting_SemanticType
      ) => SemanticTypeSetting_SemanticType
    ) => {
      if (savingRef.current) return;
      setItems((prev) => {
        const next = [...prev];
        const current = next[index];
        if (!current) return prev;
        next[index] = {
          ...current,
          dirty: true,
          item: updater(current.item),
        };
        return next;
      });
    },
    []
  );

  const algorithmDrawerRef = useRef(algorithmDrawer);
  algorithmDrawerRef.current = algorithmDrawer;

  const onAlgorithmApply = useCallback(
    async (algorithm: Algorithm) => {
      if (savingRef.current) return;
      const drawer = algorithmDrawerRef.current;
      if (drawer === null) return;
      const { index } = drawer;
      const current = items[index];
      if (!current) return;
      const updated: SemanticItem = {
        ...current,
        dirty: true,
        item: { ...current.item, algorithm },
      };
      if (updated.item.title && !updated.draftContext) {
        updated.dirty = false;
        updated.mode = "NORMAL";
        updated.originalItem = undefined;
        const next = [...items];
        next[index] = updated;
        const types = getPersistedSemanticTypes(next, configuredSemanticTypes);
        const msg = t(
          current.mode === "CREATE" ? "common.created" : "common.updated"
        );
        savingRef.current = true;
        setSaving(true);
        setSaveError(undefined);
        try {
          await upsertSetting(types, msg);
          if (mounted.current) {
            setItems(next);
            setAlgorithmDrawer(null);
          }
        } catch (err) {
          notifySaveFailure(err);
        } finally {
          savingRef.current = false;
          if (mounted.current) setSaving(false);
        }
      } else {
        const next = [...items];
        next[index] = updated;
        setItems(next);
        setAlgorithmDrawer(null);
      }
    },
    [upsertSetting, notifySaveFailure, t, items, configuredSemanticTypes]
  );

  const onClearFallbackAlgorithm = useCallback(
    async (index: number) => {
      if (savingRef.current) return;
      const current = items[index];
      if (!current) return;
      const updated: SemanticItem = {
        ...current,
        dirty: true,
        item: { ...current.item, algorithm: undefined },
      };
      if (current.mode === "NORMAL" && !current.draftContext) {
        updated.dirty = false;
        const next = [...items];
        next[index] = updated;
        const types = getPersistedSemanticTypes(next, configuredSemanticTypes);
        savingRef.current = true;
        setSaving(true);
        setSaveError(undefined);
        try {
          await upsertSetting(types, t("common.updated"));
          if (mounted.current) setItems(next);
        } catch (err) {
          notifySaveFailure(err);
        } finally {
          savingRef.current = false;
          if (mounted.current) setSaving(false);
        }
      } else {
        const next = [...items];
        next[index] = updated;
        setItems(next);
      }
    },
    [upsertSetting, notifySaveFailure, t, items, configuredSemanticTypes]
  );

  const onOpenAlgorithmDrawer = useCallback(
    (index: number, algorithm?: Algorithm) => {
      if (savingRef.current) return;
      setSaveError(undefined);
      setAlgorithmDrawer({ index, algorithm });
    },
    []
  );

  const getConfirmDisabledReason = (data: SemanticItem): string | undefined => {
    if (saving) return t("common.loading");
    if (!data.item.title.trim()) {
      return t("settings.sensitive-data.semantic-types.error.title-required");
    }
    if (data.mode === "EDIT" && !data.dirty) {
      return t(
        "settings.sensitive-data.semantic-types.error.no-changes-to-save"
      );
    }
    return undefined;
  };

  const hasUnsavedChanges = items.some(
    ({ dirty, mode }) => mode === "CREATE" || (mode === "EDIT" && dirty)
  );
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

      <WorkspacePageToolbar align="end">
        <div className="flex min-w-0 max-w-full flex-wrap items-center justify-end gap-2">
          <AgentPageHelpButton />
          <Button disabled={isReadonly || saving} onClick={onAdd}>
            <Plus />
            {t("common.create")}
          </Button>
        </div>
      </WorkspacePageToolbar>

      {!algorithmDrawer && saveErrorAlert}

      <div className="overflow-x-auto rounded-sm border border-block-border">
        <Table className="min-w-5xl">
          <TableHeader>
            <TableRow className="bg-control-bg">
              <TableHead className="w-20 text-center">
                {t("settings.sensitive-data.semantic-types.table.icon")}
              </TableHead>
              <TableHead className="w-40">ID</TableHead>
              <TableHead>
                {t("settings.sensitive-data.semantic-types.table.title")}
              </TableHead>
              <TableHead className="w-64">
                {t("settings.sensitive-data.semantic-types.table.description")}
              </TableHead>
              <TableHead>
                {t(
                  "settings.sensitive-data.semantic-types.table.masking-algorithm"
                )}
              </TableHead>
              {!isReadonly && (
                <TableHead className="w-28 text-right">
                  {t("common.edit")}
                </TableHead>
              )}
            </TableRow>
          </TableHeader>
          <TableBody>
            {items.map((row, index) => (
              <SemanticTypeRow
                key={row.item.id}
                row={row}
                index={index}
                readonly={isReadonly}
                saving={saving}
                getConfirmDisabledReason={getConfirmDisabledReason}
                onInput={onInput}
                onRemove={onRemove}
                onConfirm={onConfirm}
                onCancel={onCancel}
                onStartEdit={onStartEdit}
                onOpenAlgorithmDrawer={onOpenAlgorithmDrawer}
                onClearFallbackAlgorithm={onClearFallbackAlgorithm}
              />
            ))}
            {items.length === 0 && (
              <TableRow>
                <TableCell
                  colSpan={isReadonly ? 5 : 6}
                  className="px-3 py-8 text-center text-control-placeholder"
                >
                  {t("common.no-data")}
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </div>

      <MaskingAlgorithmDrawer
        open={algorithmDrawer !== null}
        algorithm={algorithmDrawer?.algorithm}
        submitting={saving}
        topContent={algorithmDrawer && saveErrorAlert}
        onApply={(algorithm) => void onAlgorithmApply(algorithm)}
        onDismiss={() => {
          if (savingRef.current) return;
          setSaveError(undefined);
          setAlgorithmDrawer(null);
        }}
      />
    </WorkspacePageLayout>
  );
}

interface SemanticTypeRowProps {
  row: SemanticItem;
  index: number;
  readonly: boolean;
  saving: boolean;
  getConfirmDisabledReason: (data: SemanticItem) => string | undefined;
  onInput: (
    index: number,
    updater: (
      item: SemanticTypeSetting_SemanticType
    ) => SemanticTypeSetting_SemanticType
  ) => void;
  onRemove: (index: number) => Promise<boolean>;
  onConfirm: (index: number) => Promise<void>;
  onCancel: (index: number) => void;
  onStartEdit: (index: number) => void;
  onOpenAlgorithmDrawer: (index: number, algorithm?: Algorithm) => void;
  onClearFallbackAlgorithm: (index: number) => Promise<void>;
}

function SemanticTypeRow({
  row,
  index,
  readonly,
  saving,
  getConfirmDisabledReason,
  onInput,
  onRemove,
  onConfirm,
  onCancel,
  onStartEdit,
  onOpenAlgorithmDrawer,
  onClearFallbackAlgorithm,
}: SemanticTypeRowProps) {
  const { t } = useTranslation();
  const [showDeleteConfirm, setShowDeleteConfirm] = useState(false);
  const isBuiltin = isBuiltinSemanticType(row.item);
  const isItemReadonly = readonly || isBuiltin;
  const isEditing = row.mode !== "NORMAL";
  const confirmDisabledReason = getConfirmDisabledReason(row);
  const hasLegacyAlgorithm =
    !isBuiltin && Boolean(getMaskingType(row.item.algorithm));

  return (
    <TableRow>
      <TableCell className="text-center">
        {isEditing && !isItemReadonly ? (
          <IconPicker
            value={row.item.icon ?? ""}
            disabled={saving}
            onChange={(icon) => onInput(index, (item) => ({ ...item, icon }))}
          />
        ) : row.item.icon ? (
          <div className="flex items-center justify-center">
            <img src={row.item.icon} className="size-6 object-contain" alt="" />
          </div>
        ) : (
          <span className="text-control-placeholder">-</span>
        )}
      </TableCell>
      <TableCell className="max-w-40 truncate" title={row.item.id}>
        {row.item.id}
      </TableCell>
      <TableCell>
        {isEditing ? (
          <Input
            aria-label={t("settings.sensitive-data.semantic-types.table.title")}
            value={row.item.title}
            size="sm"
            disabled={saving}
            placeholder={t(
              "settings.sensitive-data.semantic-types.table.title"
            )}
            onChange={(e) =>
              onInput(index, (item) => ({ ...item, title: e.target.value }))
            }
          />
        ) : (
          <div className="flex min-w-0 items-center gap-2">
            <span className="truncate">{row.item.title}</span>
            {isBuiltin && (
              <Badge variant="default" className="shrink-0">
                {t("settings.sensitive-data.semantic-types.built-in")}
              </Badge>
            )}
          </div>
        )}
      </TableCell>
      <TableCell>
        {isEditing ? (
          <Input
            aria-label={t(
              "settings.sensitive-data.semantic-types.table.description"
            )}
            value={row.item.description}
            size="sm"
            disabled={saving}
            placeholder={t(
              "settings.sensitive-data.semantic-types.table.description"
            )}
            onChange={(e) =>
              onInput(index, (item) => ({
                ...item,
                description: e.target.value,
              }))
            }
          />
        ) : (
          <span className="truncate">{row.item.description}</span>
        )}
      </TableCell>
      <TableCell>
        <div className="flex flex-wrap items-center gap-2">
          {hasLegacyAlgorithm ? (
            <>
              <span className="text-sm text-main">
                {formatAlgorithmSummary(row.item.algorithm, t)}
              </span>
              <Badge variant="attention">
                {t(
                  "settings.sensitive-data.semantic-types.legacy-fallback-algorithm"
                )}
              </Badge>
              {!isItemReadonly && (
                <div className="flex items-center gap-1">
                  <Tooltip
                    content={t(
                      "settings.sensitive-data.semantic-types.edit-fallback-algorithm"
                    )}
                  >
                    <Button
                      type="button"
                      appearance="secondary"
                      size="xs"
                      aria-label={t(
                        "settings.sensitive-data.semantic-types.edit-fallback-algorithm"
                      )}
                      disabled={saving}
                      className="relative text-control-light hover:bg-control-bg-hover after:absolute after:-inset-1.5 after:content-['']"
                      onClick={() =>
                        onOpenAlgorithmDrawer(index, row.item.algorithm)
                      }
                    >
                      <Pencil className="size-3.5" />
                    </Button>
                  </Tooltip>
                  <Tooltip
                    content={t(
                      "settings.sensitive-data.semantic-types.remove-fallback-algorithm"
                    )}
                  >
                    <Button
                      type="button"
                      appearance="secondary"
                      size="xs"
                      aria-label={t(
                        "settings.sensitive-data.semantic-types.remove-fallback-algorithm"
                      )}
                      disabled={saving}
                      className="relative text-control-light hover:bg-error/10 hover:text-error after:absolute after:-inset-1.5 after:content-['']"
                      onClick={() => void onClearFallbackAlgorithm(index)}
                    >
                      <X className="size-3.5" />
                    </Button>
                  </Tooltip>
                </div>
              )}
            </>
          ) : (
            <span className="text-sm text-control-light">
              {t("settings.sensitive-data.semantic-types.managed-by-rules")}
            </span>
          )}
        </div>
      </TableCell>
      {!readonly && (
        <TableCell>
          <div className="flex items-center justify-end gap-1">
            {!isBuiltin && (
              <>
                {isEditing && (
                  <Button
                    type="button"
                    appearance="secondary"
                    size="xs"
                    aria-label={t("common.cancel")}
                    disabled={saving}
                    className="relative text-control-light hover:bg-control-bg-hover after:absolute after:-inset-1.5 after:content-['']"
                    onClick={() => onCancel(index)}
                  >
                    <Undo2 className="size-4" />
                  </Button>
                )}
                {row.mode === "EDIT" && (
                  <DeleteConfirmButton
                    show={showDeleteConfirm}
                    onShowChange={setShowDeleteConfirm}
                    disabled={saving}
                    message={t(
                      "settings.sensitive-data.semantic-types.table.delete"
                    )}
                    onConfirm={() => onRemove(index)}
                  />
                )}
                {isEditing && (
                  <Tooltip content={confirmDisabledReason}>
                    <span className="inline-flex">
                      <Button
                        type="button"
                        appearance="secondary"
                        size="xs"
                        aria-label={t("common.confirm")}
                        className="relative text-accent hover:bg-accent/10 disabled:cursor-not-allowed disabled:opacity-50 after:absolute after:-inset-1.5 after:content-['']"
                        disabled={saving || !!confirmDisabledReason}
                        onClick={() => void onConfirm(index)}
                      >
                        <Check className="size-4" />
                      </Button>
                    </span>
                  </Tooltip>
                )}
                {row.mode === "NORMAL" && (
                  <Button
                    type="button"
                    appearance="secondary"
                    size="xs"
                    aria-label={t("common.edit")}
                    disabled={saving}
                    className="relative text-control-light hover:bg-control-bg-hover after:absolute after:-inset-1.5 after:content-['']"
                    onClick={() => onStartEdit(index)}
                  >
                    <Pencil className="size-4" />
                  </Button>
                )}
              </>
            )}
          </div>
        </TableCell>
      )}
    </TableRow>
  );
}

const SUPPORTED_IMAGE_EXTENSIONS = [".jpg", ".jpeg", ".png", ".webp", ".svg"];
const MAX_FILE_SIZE_BYTES = 2 * 1024 * 1024; // 2 MiB

interface IconPickerProps {
  value: string;
  disabled?: boolean;
  onChange: (base64: string) => void;
}

function IconPicker({ value, disabled, onChange }: IconPickerProps) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [tempValue, setTempValue] = useState(value);
  const [fileError, setFileError] = useState("");
  const fileInputRef = useRef<HTMLInputElement>(null);
  const fileInputId = useId();
  const fileErrorId = useId();

  const handleOpenChange = (nextOpen: boolean) => {
    if (nextOpen) {
      setTempValue(value);
      setFileError("");
    }
    setOpen(nextOpen);
  };

  const handleFileSelect = (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    if (file.size > MAX_FILE_SIZE_BYTES) {
      setFileError(
        t("settings.sensitive-data.semantic-types.error.icon-too-large")
      );
      e.target.value = "";
      return;
    }
    setFileError("");
    const reader = new FileReader();
    reader.onload = () => setTempValue(reader.result as string);
    reader.readAsDataURL(file);
    // Reset input so the same file can be re-selected
    e.target.value = "";
  };

  return (
    <Popover open={open} onOpenChange={handleOpenChange}>
      <PopoverTrigger
        disabled={disabled}
        aria-label={t("settings.sensitive-data.semantic-types.table.icon")}
        className={
          value
            ? "relative flex items-center gap-1 rounded-xs text-control-light outline-hidden focus-visible:ring-2 focus-visible:ring-accent disabled:cursor-not-allowed disabled:opacity-50 after:absolute after:-inset-1.5 after:content-['']"
            : "relative rounded-xs p-1 text-control-light outline-hidden hover:bg-control-bg-hover focus-visible:ring-2 focus-visible:ring-accent disabled:cursor-not-allowed disabled:opacity-50 after:absolute after:-inset-1.5 after:content-['']"
        }
      >
        {value ? (
          <>
            <img src={value} className="size-6 object-contain" alt="" />
            <span className="rounded-xs p-0.5 hover:bg-control-bg-hover">
              <Pencil className="size-3" />
            </span>
          </>
        ) : (
          <Pencil className="size-4" />
        )}
      </PopoverTrigger>
      <PopoverContent align="start" className="p-3">
        <label
          htmlFor={fileInputId}
          className="relative flex size-48 cursor-pointer items-center justify-center rounded-sm border border-dashed border-control-border focus-within:ring-2 focus-within:ring-accent"
        >
          {tempValue ? (
            <div
              className="size-1/3 rounded-sm bg-contain bg-center bg-no-repeat"
              style={{ backgroundImage: `url(${tempValue})` }}
            />
          ) : (
            <span className="text-sm text-control-placeholder">
              {t("common.upload")}
            </span>
          )}
          <Input
            id={fileInputId}
            ref={fileInputRef}
            type="file"
            aria-label={t("common.upload")}
            aria-invalid={!!fileError || undefined}
            aria-describedby={fileError ? fileErrorId : undefined}
            className="sr-only"
            accept={SUPPORTED_IMAGE_EXTENSIONS.join(",")}
            onChange={handleFileSelect}
          />
        </label>
        {fileError && (
          <FormError id={fileErrorId} className="mt-2">
            {fileError}
          </FormError>
        )}
        <div className="mt-2 flex justify-end gap-2">
          <Button
            type="button"
            appearance="outline"
            size="sm"
            onClick={() => {
              setTempValue("");
              setFileError("");
            }}
          >
            {t("common.clear")}
          </Button>
          <Button
            type="button"
            appearance="outline"
            size="sm"
            onClick={() => setOpen(false)}
          >
            {t("common.cancel")}
          </Button>
          <Button
            type="button"
            size="sm"
            onClick={() => {
              onChange(tempValue);
              setOpen(false);
            }}
          >
            {t("common.update")}
          </Button>
        </div>
      </PopoverContent>
    </Popover>
  );
}

interface DeleteConfirmButtonProps {
  show: boolean;
  onShowChange: (show: boolean) => void;
  disabled?: boolean;
  message: string;
  onConfirm: () => Promise<boolean>;
}

function DeleteConfirmButton({
  show,
  onShowChange,
  disabled,
  message,
  onConfirm,
}: DeleteConfirmButtonProps) {
  const { t } = useTranslation();

  return (
    <ConfirmationPopover
      open={show}
      onOpenChange={onShowChange}
      title={message}
      confirmLabel={t("common.delete")}
      failureTitle={t("common.failed")}
      disabled={disabled}
      onConfirm={onConfirm}
      trigger={
        <Button
          appearance="secondary"
          size="xs"
          disabled={disabled}
          className="relative rounded-xs p-1 text-error outline-hidden hover:bg-error/10 focus-visible:ring-2 focus-visible:ring-accent disabled:cursor-not-allowed disabled:opacity-50 after:absolute after:-inset-1.5 after:content-['']"
          aria-label={t("common.delete")}
        >
          <Trash2 className="size-4" />
        </Button>
      }
    />
  );
}
