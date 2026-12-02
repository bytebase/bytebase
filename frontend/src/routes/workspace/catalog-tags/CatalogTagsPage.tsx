import { create } from "@bufbuild/protobuf";
import { ConnectError } from "@connectrpc/connect";
import { isEqual } from "lodash-es";
import { Pencil, Plus, Trash2 } from "lucide-react";
import {
  type ReactNode,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { v4 as uuidv4 } from "uuid";
import { FeatureAttention } from "@/components/FeatureAttention";
import { Alert } from "@/components/ui/alert";
import {
  AlertDialog,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { FormError, FormSection } from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { StickyActionFooter } from "@/components/ui/sticky-action-footer";
import {
  Table,
  TableBody,
  TableCell,
  TableEmptyView,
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
import { useCatalogTags } from "@/hooks/useCatalogTags";
import { useUnsavedChangesGuard } from "@/hooks/useUnsavedChangesGuard";
import { isBuiltinSemanticTypeId } from "@/lib/sensitive-data/catalogTags";
import { AgentPageHelpButton } from "@/modules/agent/components/AgentPageHelpButton";
import type { MaskingRuleDraftContext } from "@/modules/agent/logic/maskingRuleDraft";
import {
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
import {
  Setting_SettingName,
  SettingValueSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import { hasWorkspacePermissionV2 } from "@/utils";
import { CustomTagSheet } from "./CustomTagSheet";
import {
  appendLevel,
  type CatalogTagsDraft,
  type CustomTagDraft,
  draftFromSetting,
  isLevelsValid,
  type LevelDraft,
  removeLastLevel,
  type SemanticTypeDraft,
  settingFromDraft,
} from "./catalogTagsDraft";
import { SemanticTypeIcon } from "./SemanticTypeIcon";
import { SemanticTypeSheet } from "./SemanticTypeSheet";

const errorMessage = (error: unknown): string =>
  error instanceof ConnectError
    ? error.rawMessage
    : error instanceof Error
      ? error.message
      : String(error);

async function saveCatalogTags(draft: CatalogTagsDraft) {
  await useAppStore.getState().upsertSetting({
    name: Setting_SettingName.CATALOG_TAGS,
    value: create(SettingValueSchema, {
      value: { case: "catalogTags", value: settingFromDraft(draft) },
    }),
  });
}

// A semantic type the Agent proposed, opened in the create sheet for review.
interface AgentProposal {
  draft: SemanticTypeDraft;
  context: MaskingRuleDraftContext;
  origin?: SemanticTypeDraftOrigin;
}

type SheetState =
  | {
      kind: "semantic-type";
      item?: SemanticTypeDraft;
      proposal?: AgentProposal;
    }
  | { kind: "custom-tag"; item?: CustomTagDraft };

type PendingDelete =
  | { kind: "semantic-type"; id: string; name: string }
  | { kind: "custom-tag"; key: string; name: string };

export function CatalogTagsPage() {
  const { t } = useTranslation();
  const { loaded, setting, semanticTypes } = useCatalogTags();
  const hasFeature = useAppStore((s) =>
    s.hasFeature(PlanFeature.FEATURE_DATA_CLASSIFICATION)
  );
  const canEdit = hasFeature && hasWorkspacePermissionV2("bb.settings.set");
  const baseline = useMemo(() => draftFromSetting(setting), [setting]);

  const [sheet, setSheet] = useState<SheetState>();
  const [sheetOpen, setSheetOpen] = useState(false);
  const [pendingDelete, setPendingDelete] = useState<PendingDelete>();
  const [deleting, setDeleting] = useState(false);
  const [deleteError, setDeleteError] = useState<string>();
  // Keeps the dialog title while it animates closed.
  const deleteTargetRef = useRef(pendingDelete);
  if (pendingDelete) deleteTargetRef.current = pendingDelete;
  const deleteTarget = deleteTargetRef.current;
  // Undefined while the levels match the saved setting.
  const [levelDraft, setLevelDraft] = useState<LevelDraft[]>();
  const [savingLevels, setSavingLevels] = useState(false);
  const [levelError, setLevelError] = useState<string>();

  const levels = levelDraft ?? baseline.levels;
  const levelsDirty =
    levelDraft !== undefined && !isEqual(levelDraft, baseline.levels);
  useUnsavedChangesGuard(levelsDirty);

  // The Agent may open a draft only while nothing else is in progress, and
  // only into the page state it last inspected.
  const busy =
    sheetOpen || levelsDirty || savingLevels || pendingDelete !== undefined;
  const signature = JSON.stringify([busy, baseline, levels, sheet]);
  const revision = useRef({ signature, value: 0 });
  if (revision.current.signature !== signature) {
    revision.current = { signature, value: revision.current.value + 1 };
  }
  const page = useRef({ loaded, busy });
  page.current = { loaded, busy };
  const [sessionId] = useState(() => uuidv4());
  const workspaceName = useAppStore((s) => s.workspaceResourceName());
  const userName = useAppStore((s) => s.currentUser?.name);
  const hasCurrentOwner = useCallback(() => {
    const app = useAppStore.getState();
    return (
      app.workspaceResourceName() === workspaceName &&
      app.currentUser?.name === userName &&
      hasWorkspacePermissionV2("bb.settings.set") &&
      app.hasFeature(PlanFeature.FEATURE_DATA_CLASSIFICATION)
    );
  }, [workspaceName, userName]);

  useEffect(() => {
    if (!loaded || !canEdit || !workspaceName || !userName) return;
    let active = true;
    const assertAvailable = () => {
      if (
        !active ||
        !hasCurrentOwner() ||
        !page.current.loaded ||
        page.current.busy
      ) {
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
            busy: page.current.busy,
          };
        },
        open: async (draft, chatId, origin) => {
          assertAvailable();
          const assertSource = () => {
            const agent = useAgentStore.getState();
            const chat = agent.chats.find((item) => item.id === chatId);
            if (
              agent.currentChatId !== chatId ||
              !chat ||
              chat.archived ||
              chat.workspaceName !== workspaceName
            ) {
              throw new Error("The semantic type draft chat has changed.");
            }
          };
          const expectedRevision = revision.current.value;
          const context = origin ?? { workspaceName, userName, chatId };
          if (
            context.workspaceName !== workspaceName ||
            context.userName !== userName ||
            context.chatId !== chatId
          ) {
            throw new Error("The semantic type draft context has changed.");
          }
          assertSource();
          const validated = await validateSemanticTypeDraft(draft, context);
          assertAvailable();
          assertSource();
          if (revision.current.value !== expectedRevision) {
            throw new Error("The semantic type editor has changed.");
          }
          setSheet({
            kind: "semantic-type",
            proposal: {
              draft: { ...validated, icon: "" },
              context: {
                workspaceName: context.workspaceName,
                userName: context.userName,
                chatId: context.chatId,
              },
              origin,
            },
          });
          setSheetOpen(true);
        },
      }
    );
    return () => {
      active = false;
      unregister();
    };
  }, [loaded, canEdit, workspaceName, userName, sessionId, hasCurrentOwner]);

  const persist = async (draft: CatalogTagsDraft, notice: string) => {
    try {
      await saveCatalogTags(draft);
    } catch (error) {
      throw new Error(errorMessage(error));
    }
    pushNotification({ module: "bytebase", style: "SUCCESS", title: notice });
  };

  // Saves the stored setting with one area replaced, so a pending level edit
  // is not saved by a semantic type or custom tag change.
  const save = (patch: Partial<CatalogTagsDraft>, notice: string) =>
    persist({ ...baseline, ...patch }, notice);

  const openSheet = (next: SheetState) => {
    setSheet(next);
    setSheetOpen(true);
  };

  // Revalidates an Agent proposal against the current setting before saving
  // it, then marks the Agent's draft created.
  const saveProposal = async (
    proposal: AgentProposal,
    item: SemanticTypeDraft
  ) => {
    let next: CatalogTagsDraft;
    try {
      const { draft, catalogTags } = await validateSemanticTypeDraftForSave(
        { id: item.id, title: item.title, description: item.description },
        proposal.context
      );
      if (!hasCurrentOwner()) {
        throw new Error("The semantic type draft is no longer current.");
      }
      const current = draftFromSetting(catalogTags);
      next = {
        ...current,
        semanticTypes: [
          ...current.semanticTypes,
          { ...draft, icon: item.icon },
        ],
      };
    } catch {
      throw new Error(t("agent.semantic-type-draft.save-failed"));
    }
    await persist(next, t("common.created"));
    const { origin } = proposal;
    if (origin) {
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
  };

  const saveSemanticType = (item: SemanticTypeDraft) => {
    if (sheet?.kind === "semantic-type" && sheet.proposal) {
      return saveProposal(sheet.proposal, item);
    }
    const editing = sheet?.kind === "semantic-type" ? sheet.item : undefined;
    return save(
      {
        semanticTypes: editing
          ? baseline.semanticTypes.map((existing) =>
              existing.id === editing.id ? item : existing
            )
          : [...baseline.semanticTypes, item],
      },
      t(editing ? "common.updated" : "common.created")
    );
  };

  const saveCustomTag = (item: CustomTagDraft) => {
    const editing = sheet?.kind === "custom-tag" ? sheet.item : undefined;
    return save(
      {
        customTags: editing
          ? baseline.customTags.map((existing) =>
              existing.key === editing.key ? item : existing
            )
          : [...baseline.customTags, item],
      },
      t(editing ? "common.updated" : "common.created")
    );
  };

  const confirmDelete = async () => {
    if (!pendingDelete) return;
    setDeleting(true);
    setDeleteError(undefined);
    try {
      await save(
        pendingDelete.kind === "semantic-type"
          ? {
              semanticTypes: baseline.semanticTypes.filter(
                ({ id }) => id !== pendingDelete.id
              ),
            }
          : {
              customTags: baseline.customTags.filter(
                ({ key }) => key !== pendingDelete.key
              ),
            },
        t("common.deleted")
      );
      setPendingDelete(undefined);
    } catch (error) {
      setDeleteError(errorMessage(error));
    } finally {
      setDeleting(false);
    }
  };

  const saveLevels = async () => {
    setSavingLevels(true);
    setLevelError(undefined);
    try {
      await save({ levels }, t("common.updated"));
      setLevelDraft(undefined);
    } catch (error) {
      setLevelError(errorMessage(error));
    } finally {
      setSavingLevels(false);
    }
  };

  const editLevels = (next: LevelDraft[]) => {
    setLevelError(undefined);
    setLevelDraft(next);
  };

  const rowAction = (
    label: string,
    icon: ReactNode,
    onClick: () => void,
    disabled?: boolean
  ) => (
    <Tooltip
      content={label}
      render={
        <Button
          appearance="secondary"
          size="sm"
          className="relative after:absolute after:-inset-1"
          aria-label={label}
          disabled={disabled}
          onClick={onClick}
        />
      }
    >
      {icon}
    </Tooltip>
  );

  const loading = (colSpan: number) => (
    <TableEmptyView colSpan={colSpan}>{t("common.loading")}</TableEmptyView>
  );

  return (
    <WorkspacePageLayout>
      <FeatureAttention feature={PlanFeature.FEATURE_DATA_CLASSIFICATION} />
      <WorkspacePageInfo description={t("settings.catalog-tags.description")} />
      <WorkspacePageToolbar align="end">
        <AgentPageHelpButton />
      </WorkspacePageToolbar>

      <div className="flex flex-col gap-y-8">
        <FormSection
          layout="single-column"
          padding="none"
          title={t("settings.sensitive-data.semantic-types.self")}
          description={t("settings.catalog-tags.semantic-types.description")}
          action={
            canEdit && (
              <Button
                size="sm"
                disabled={!loaded}
                onClick={() => openSheet({ kind: "semantic-type" })}
              >
                <Plus className="size-4" />
                {t("settings.catalog-tags.semantic-types.add")}
              </Button>
            )
          }
        >
          <div className="overflow-x-auto rounded-sm border border-block-border">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead className="w-16">
                    {t("settings.sensitive-data.semantic-types.table.icon")}
                  </TableHead>
                  <TableHead>{t("common.id")}</TableHead>
                  <TableHead>
                    {t("settings.sensitive-data.semantic-types.table.title")}
                  </TableHead>
                  <TableHead>
                    {t(
                      "settings.sensitive-data.semantic-types.table.description"
                    )}
                  </TableHead>
                  {canEdit && <TableHead className="w-24" />}
                </TableRow>
              </TableHeader>
              <TableBody>
                {!loaded
                  ? loading(canEdit ? 5 : 4)
                  : semanticTypes.map((semanticType) => {
                      const builtin = isBuiltinSemanticTypeId(semanticType.id);
                      const name = semanticType.title || semanticType.id;
                      return (
                        <TableRow key={semanticType.id}>
                          <TableCell>
                            <SemanticTypeIcon icon={semanticType.icon} />
                          </TableCell>
                          <TableCell className="font-mono text-xs">
                            {semanticType.id}
                          </TableCell>
                          <TableCell>
                            <div className="flex min-w-0 items-center gap-2">
                              <span className="min-w-0 wrap-anywhere">
                                {semanticType.title}
                              </span>
                              {builtin && (
                                <Badge>
                                  {t("settings.catalog-tags.built-in")}
                                </Badge>
                              )}
                            </div>
                          </TableCell>
                          <TableCell className="text-control-light">
                            {semanticType.description}
                          </TableCell>
                          {canEdit && (
                            <TableCell>
                              {!builtin && (
                                <div className="flex justify-end gap-2">
                                  {rowAction(
                                    t("settings.catalog-tags.edit-item", {
                                      name,
                                    }),
                                    <Pencil className="size-4" />,
                                    () =>
                                      openSheet({
                                        kind: "semantic-type",
                                        item: baseline.semanticTypes.find(
                                          ({ id }) => id === semanticType.id
                                        ),
                                      })
                                  )}
                                  {rowAction(
                                    t("settings.catalog-tags.delete-item", {
                                      name,
                                    }),
                                    <Trash2 className="size-4" />,
                                    () => {
                                      setDeleteError(undefined);
                                      setPendingDelete({
                                        kind: "semantic-type",
                                        id: semanticType.id,
                                        name,
                                      });
                                    }
                                  )}
                                </div>
                              )}
                            </TableCell>
                          )}
                        </TableRow>
                      );
                    })}
              </TableBody>
            </Table>
          </div>
        </FormSection>

        <FormSection
          layout="single-column"
          padding="none"
          title={t("settings.catalog-tags.levels.title")}
          description={t("settings.catalog-tags.levels.description")}
          action={
            canEdit && (
              <Button
                size="sm"
                disabled={!loaded || savingLevels}
                onClick={() =>
                  editLevels(
                    appendLevel(
                      levels,
                      t("settings.catalog-tags.levels.default-title", {
                        level: levels.length + 1,
                      })
                    )
                  )
                }
              >
                <Plus className="size-4" />
                {t("settings.catalog-tags.levels.add")}
              </Button>
            )
          }
        >
          {levelError && <Alert variant="error" description={levelError} />}
          <div className="overflow-x-auto rounded-sm border border-block-border">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead className="w-24">
                    {t("settings.catalog-tags.levels.level")}
                  </TableHead>
                  <TableHead>{t("common.title")}</TableHead>
                  {canEdit && <TableHead className="w-16" />}
                </TableRow>
              </TableHeader>
              <TableBody>
                {!loaded ? (
                  loading(canEdit ? 3 : 2)
                ) : levels.length === 0 ? (
                  <TableEmptyView colSpan={canEdit ? 3 : 2}>
                    {t("common.no-data")}
                  </TableEmptyView>
                ) : (
                  levels.map((level, index) => (
                    <TableRow key={level.level}>
                      <TableCell className="tabular-nums">
                        {level.level}
                      </TableCell>
                      <TableCell>
                        {canEdit ? (
                          <div className="flex max-w-sm flex-col gap-1">
                            <Input
                              size="sm"
                              aria-label={t(
                                "settings.catalog-tags.levels.title-of",
                                {
                                  level: level.level,
                                }
                              )}
                              aria-invalid={!level.title.trim()}
                              aria-describedby={
                                level.title.trim()
                                  ? undefined
                                  : `level-title-error-${level.level}`
                              }
                              value={level.title}
                              disabled={savingLevels}
                              onChange={(event) =>
                                editLevels(
                                  levels.map((item, i) =>
                                    i === index
                                      ? { ...item, title: event.target.value }
                                      : item
                                  )
                                )
                              }
                            />
                            {!level.title.trim() && (
                              <FormError
                                id={`level-title-error-${level.level}`}
                              >
                                {t(
                                  "settings.sensitive-data.semantic-types.error.title-required"
                                )}
                              </FormError>
                            )}
                          </div>
                        ) : (
                          level.title
                        )}
                      </TableCell>
                      {canEdit && (
                        <TableCell>
                          {index === levels.length - 1 && (
                            <div className="flex justify-end">
                              {rowAction(
                                t("settings.catalog-tags.levels.remove", {
                                  level: level.level,
                                }),
                                <Trash2 className="size-4" />,
                                () => editLevels(removeLastLevel(levels)),
                                savingLevels
                              )}
                            </div>
                          )}
                        </TableCell>
                      )}
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </div>
        </FormSection>

        <FormSection
          layout="single-column"
          padding="none"
          title={t("settings.catalog-tags.custom-tags.title")}
          description={t("settings.catalog-tags.custom-tags.description")}
          action={
            canEdit && (
              <Button
                size="sm"
                disabled={!loaded}
                onClick={() => openSheet({ kind: "custom-tag" })}
              >
                <Plus className="size-4" />
                {t("settings.catalog-tags.custom-tags.add")}
              </Button>
            )
          }
        >
          <div className="overflow-x-auto rounded-sm border border-block-border">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t("common.key")}</TableHead>
                  <TableHead>{t("common.title")}</TableHead>
                  <TableHead>
                    {t("settings.catalog-tags.custom-tags.allowed-values")}
                  </TableHead>
                  {canEdit && <TableHead className="w-24" />}
                </TableRow>
              </TableHeader>
              <TableBody>
                {!loaded ? (
                  loading(canEdit ? 4 : 3)
                ) : baseline.customTags.length === 0 ? (
                  <TableEmptyView colSpan={canEdit ? 4 : 3}>
                    {t("common.no-data")}
                  </TableEmptyView>
                ) : (
                  baseline.customTags.map((tag) => {
                    const name = tag.title || tag.key;
                    return (
                      <TableRow key={tag.key}>
                        <TableCell className="font-mono text-xs">
                          {tag.key}
                        </TableCell>
                        <TableCell>{tag.title}</TableCell>
                        <TableCell>
                          <div className="flex flex-wrap gap-1">
                            {tag.allowedValues.map((value) => (
                              <Badge key={value}>{value}</Badge>
                            ))}
                          </div>
                        </TableCell>
                        {canEdit && (
                          <TableCell>
                            <div className="flex justify-end gap-2">
                              {rowAction(
                                t("settings.catalog-tags.edit-item", { name }),
                                <Pencil className="size-4" />,
                                () =>
                                  openSheet({ kind: "custom-tag", item: tag })
                              )}
                              {rowAction(
                                t("settings.catalog-tags.delete-item", {
                                  name,
                                }),
                                <Trash2 className="size-4" />,
                                () => {
                                  setDeleteError(undefined);
                                  setPendingDelete({
                                    kind: "custom-tag",
                                    key: tag.key,
                                    name,
                                  });
                                }
                              )}
                            </div>
                          </TableCell>
                        )}
                      </TableRow>
                    );
                  })
                )}
              </TableBody>
            </Table>
          </div>
        </FormSection>
      </div>

      {levelsDirty && (
        <StickyActionFooter
          left={
            <Button
              appearance="outline"
              disabled={savingLevels}
              onClick={() => {
                setLevelError(undefined);
                setLevelDraft(undefined);
              }}
            >
              {t("common.revert")}
            </Button>
          }
          right={
            <Button
              disabled={savingLevels || !isLevelsValid(levels)}
              onClick={() => void saveLevels()}
            >
              {t("common.save")}
            </Button>
          }
        />
      )}

      <SemanticTypeSheet
        open={sheetOpen && sheet?.kind === "semantic-type"}
        semanticType={sheet?.kind === "semantic-type" ? sheet.item : undefined}
        proposal={
          sheet?.kind === "semantic-type" ? sheet.proposal?.draft : undefined
        }
        otherIds={semanticTypes
          .map(({ id }) => id)
          .filter(
            (id) => sheet?.kind !== "semantic-type" || id !== sheet.item?.id
          )}
        onClose={() => setSheetOpen(false)}
        onSave={saveSemanticType}
      />
      <CustomTagSheet
        open={sheetOpen && sheet?.kind === "custom-tag"}
        customTag={sheet?.kind === "custom-tag" ? sheet.item : undefined}
        otherKeys={baseline.customTags
          .map(({ key }) => key)
          .filter(
            (key) => sheet?.kind !== "custom-tag" || key !== sheet.item?.key
          )}
        onClose={() => setSheetOpen(false)}
        onSave={saveCustomTag}
      />

      <AlertDialog
        open={pendingDelete !== undefined}
        onOpenChange={(next) =>
          !next && !deleting && setPendingDelete(undefined)
        }
      >
        <AlertDialogContent>
          <AlertDialogTitle>
            {t("settings.catalog-tags.delete-item", {
              name: deleteTarget?.name ?? "",
            })}
          </AlertDialogTitle>
          <AlertDialogDescription>
            {t("settings.catalog-tags.delete-description")}
          </AlertDialogDescription>
          {deleteError && (
            <Alert className="mt-4" variant="error" description={deleteError} />
          )}
          <AlertDialogFooter>
            <Button
              appearance="outline"
              disabled={deleting}
              onClick={() => setPendingDelete(undefined)}
            >
              {t("common.cancel")}
            </Button>
            <Button
              variant="destructive"
              disabled={deleting}
              onClick={() => void confirmDelete()}
            >
              {t("common.delete")}
            </Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </WorkspacePageLayout>
  );
}
