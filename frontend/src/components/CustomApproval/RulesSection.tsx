import { Code, ConnectError } from "@connectrpc/connect";
import {
  closestCenter,
  DndContext,
  type DragEndEvent,
  DragOverlay,
  type DragStartEvent,
  KeyboardSensor,
  PointerSensor,
  useSensor,
  useSensors,
} from "@dnd-kit/core";
import {
  arrayMove,
  SortableContext,
  sortableKeyboardCoordinates,
  useSortable,
  verticalListSortingStrategy,
} from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";
import { Eye, GripVertical, Pencil, Plus, Trash2 } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import {
  PermissionGuard,
  usePermissionCheck,
} from "@/components/PermissionGuard";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { ColumnResizeHandle } from "@/components/ui/column-resize-handle";
import { ConfirmationPopover } from "@/components/ui/confirmation-popover";
import { IconButton } from "@/components/ui/icon-button";
import { useColumnWidths } from "@/hooks/useColumnWidths";
import { createApprovalRuleActionReceipt } from "@/modules/agent/logic/actionReceipt";
import {
  type ApprovalRuleDraft,
  assertApprovalRuleDraftContext,
} from "@/modules/agent/logic/approvalRuleDraft";
import {
  type ApprovalRuleDraftOrigin,
  registerApprovalRuleDraftOpener,
} from "@/modules/agent/logic/approvalRuleDraftTarget";
import { useAgentStore } from "@/modules/agent/store/agent";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import { useWorkspaceApprovalSettingStore } from "@/stores/workspaceApprovalSetting";
import type { LocalApprovalRule } from "@/types";
import type { WorkspaceApprovalSetting_Rule_Source } from "@/types/proto-es/v1/setting_service_pb";
import { WorkspaceApprovalSetting_Rule_Source as RuleSource } from "@/types/proto-es/v1/setting_service_pb";
import {
  ApprovalDraftSaveError,
  saveApprovalRuleDraft,
} from "./approvalDraftSave";
import { type AgentApprovalRuleSave, RuleEditSheet } from "./RuleEditSheet";
import { approvalSourceText, formatApprovalFlow } from "./utils";

interface RulesSectionProps {
  source: WorkspaceApprovalSetting_Rule_Source;
  rules: LocalApprovalRule[];
  allowAdmin: boolean;
  hasFeature: boolean;
  onShowFeatureModal: () => void;
}

function isWriteOutcomeUnknown(error: unknown) {
  const code = ConnectError.from(error).code;
  return (
    code !== Code.PermissionDenied &&
    code !== Code.Unauthenticated &&
    code !== Code.InvalidArgument &&
    code !== Code.FailedPrecondition
  );
}

function SortableRow({
  rule,
  index,
  allowAdmin,
  hasFeature,
  gridStyle,
  mutationsLocked,
  deleteBlocked,
  onEdit,
  onDelete,
  onShowFeatureModal,
}: {
  rule: LocalApprovalRule;
  index: number;
  allowAdmin: boolean;
  hasFeature: boolean;
  gridStyle: React.CSSProperties;
  mutationsLocked: boolean;
  deleteBlocked: boolean;
  onEdit: (rule: LocalApprovalRule) => void;
  onDelete: (rule: LocalApprovalRule) => Promise<boolean>;
  onShowFeatureModal: () => void;
}) {
  const { t } = useTranslation();
  const [confirmingDelete, setConfirmingDelete] = useState(false);
  const [reloadRequired, setReloadRequired] = useState(false);

  const {
    attributes,
    listeners,
    setNodeRef,
    transform,
    transition,
    isDragging,
  } = useSortable({
    id: rule.uid,
    disabled: !allowAdmin || !hasFeature || mutationsLocked,
  });

  const style = {
    ...gridStyle,
    transform: CSS.Transform.toString(transform),
    transition,
    opacity: isDragging ? 0.5 : undefined,
  };

  const handleEditClick = () => {
    if (!hasFeature) {
      onShowFeatureModal();
      return;
    }
    onEdit(rule);
  };

  return (
    <div
      ref={setNodeRef}
      style={style}
      className={`grid border-b border-block-border last:border-b-0 hover:bg-control-bg/50 ${
        index % 2 === 1 ? "bg-control-bg/50" : ""
      }`}
    >
      <div className="flex items-center justify-center px-2 py-2">
        {allowAdmin && hasFeature ? (
          <IconButton
            {...attributes}
            {...listeners}
            icon={GripVertical}
            aria-label={t("common.reorder-target", { name: rule.title })}
            size="xs"
            appearance="ghost"
            disabled={mutationsLocked}
            className="cursor-grab active:cursor-grabbing"
          />
        ) : (
          index + 1
        )}
      </div>
      <div className="truncate px-3 py-2" title={rule.title}>
        {rule.title || "-"}
      </div>
      <div className="overflow-hidden text-ellipsis whitespace-nowrap px-3 py-2">
        <code className="font-mono text-sm">{rule.condition || "true"}</code>
      </div>
      <div
        className="overflow-hidden text-ellipsis whitespace-nowrap px-3 py-2"
        title={formatApprovalFlow(rule.flow)}
      >
        {formatApprovalFlow(rule.flow)}
      </div>
      <div className="flex items-center gap-x-1 px-3 py-2">
        <Button
          type="button"
          disabled={mutationsLocked}
          appearance="secondary"
          size="xs"
          aria-label={allowAdmin ? t("common.edit") : t("common.view")}
          className="hover:bg-control-bg-hover"
          onClick={handleEditClick}
        >
          {allowAdmin ? (
            <Pencil className="size-3" />
          ) : (
            <Eye className="size-3" />
          )}
        </Button>
        {allowAdmin && (
          <ConfirmationPopover
            open={confirmingDelete}
            onOpenChange={(open) => {
              if (open && !hasFeature) {
                onShowFeatureModal();
                return;
              }
              setConfirmingDelete(open);
            }}
            title={t("custom-approval.delete-rule-title", { name: rule.title })}
            description={
              reloadRequired ? (
                <Alert variant="warning">
                  {t("common.action-outcome-unknown")}
                </Alert>
              ) : undefined
            }
            confirmLabel={t("common.delete")}
            failureTitle={t("common.failed")}
            disabled={deleteBlocked || reloadRequired}
            onConfirm={async () => {
              try {
                return await onDelete(rule);
              } catch (error) {
                if (isWriteOutcomeUnknown(error)) {
                  setReloadRequired(true);
                  return "keep-open" as const;
                }
                throw error;
              }
            }}
            trigger={
              <Button
                type="button"
                disabled={deleteBlocked || reloadRequired}
                appearance="secondary"
                size="xs"
                aria-label={t("common.delete")}
                className="hover:bg-control-bg-hover"
              >
                <Trash2 className="size-3" />
              </Button>
            }
          />
        )}
      </div>
    </div>
  );
}

function RuleRowOverlay({
  rule,
  gridStyle,
}: {
  rule: LocalApprovalRule;
  gridStyle: React.CSSProperties;
}) {
  return (
    <div
      style={gridStyle}
      className="grid border border-block-border bg-info/10 opacity-50"
    >
      <div className="flex items-center justify-center px-2 py-2">
        <GripVertical className="h-4 w-4 text-control-placeholder" />
      </div>
      <div className="truncate px-3 py-2">{rule.title || "-"}</div>
      <div className="overflow-hidden text-ellipsis whitespace-nowrap px-3 py-2">
        <code className="font-mono text-sm">{rule.condition || "true"}</code>
      </div>
      <div className="overflow-hidden text-ellipsis whitespace-nowrap px-3 py-2">
        {formatApprovalFlow(rule.flow)}
      </div>
      <div className="px-3 py-2" />
    </div>
  );
}

export function RulesSection({
  source,
  rules,
  allowAdmin,
  hasFeature,
  onShowFeatureModal,
}: RulesSectionProps) {
  const { t } = useTranslation();
  const store = useWorkspaceApprovalSettingStore();
  const mutationsLocked = !!store.deletingRuleUid;
  const [canEdit] = usePermissionCheck(["bb.settings.set"]);

  const [localRules, setLocalRules] = useState(rules);
  useEffect(() => setLocalRules(rules), [rules]);
  const createButtonRef = useRef<HTMLButtonElement>(null);
  const sourceLabelRef = useRef<HTMLDivElement>(null);
  const deletedRuleRef = useRef<string | null>(null);
  useEffect(() => {
    const deletedRule = deletedRuleRef.current;
    if (!deletedRule || localRules.some((rule) => rule.uid === deletedRule)) {
      return;
    }
    deletedRuleRef.current = null;
    const button = createButtonRef.current;
    (button && !button.disabled ? button : sourceLabelRef.current)?.focus();
  }, [localRules]);

  const [activeId, setActiveId] = useState<string | null>(null);
  const [dialogOpen, setDialogOpen] = useState(false);
  const dialogOpenRef = useRef(false);
  const [initialAgentDraft, setInitialAgentDraft] = useState<{
    draft: ApprovalRuleDraft;
    origin: ApprovalRuleDraftOrigin;
  }>();
  const [dialogMode, setDialogMode] = useState<"create" | "edit">("create");
  const [editingRule, setEditingRule] = useState<
    LocalApprovalRule | undefined
  >();
  const userName = useAppStore((state) => state.currentUser?.name);
  const workspaceName = useAppStore((state) => state.workspaceResourceName());
  const current = useRef({
    allowAdmin,
    hasFeature,
    canEdit,
    source,
    mutationsLocked,
  });
  current.current = {
    allowAdmin,
    hasFeature,
    canEdit,
    source,
    mutationsLocked,
  };
  const handleOpenChange = (open: boolean) => {
    dialogOpenRef.current = open;
    setDialogOpen(open);
    if (!open) setInitialAgentDraft(undefined);
  };
  useEffect(() => {
    if (!userName || !workspaceName || !allowAdmin || !hasFeature || !canEdit)
      return;
    return registerApprovalRuleDraftOpener(
      { userName, workspaceName },
      source,
      (draft, origin) => {
        assertApprovalRuleDraftContext(origin);
        const latest = current.current;
        if (
          dialogOpenRef.current ||
          latest.mutationsLocked ||
          draft.source !== latest.source ||
          !latest.allowAdmin ||
          !latest.hasFeature ||
          !latest.canEdit
        )
          throw new Error("The approval rule editor is not available.");
        setInitialAgentDraft({ draft, origin });
        setDialogMode("create");
        setEditingRule(undefined);
        handleOpenChange(true);
      }
    );
  }, [userName, workspaceName, source, allowAdmin, hasFeature, canEdit]);

  // Only the title and flow columns are resizable; the other three are
  // fixed (40px gripper, flexible content, 140px actions). The shared hook
  // tracks an array of widths positional to its input, so we hand it just
  // the two resizable columns and compose them into the grid template.
  const { widths: resizableWidths, onResizeStart } = useColumnWidths([
    { defaultWidth: 200, minWidth: 80 },
    { defaultWidth: 280, minWidth: 80 },
  ]);
  const [titleWidth, flowWidth] = resizableWidths;

  const gridStyle = useMemo<React.CSSProperties>(
    () => ({
      gridTemplateColumns: `40px ${titleWidth}px minmax(160px, 1fr) ${flowWidth}px 140px`,
      minWidth: 40 + titleWidth + 160 + flowWidth + 140,
    }),
    [titleWidth, flowWidth]
  );

  const isFallback = source === RuleSource.SOURCE_UNSPECIFIED;

  const sensors = useSensors(
    useSensor(PointerSensor),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates })
  );

  const handleAddRule = () => {
    if (mutationsLocked) return;
    if (!hasFeature) {
      onShowFeatureModal();
      return;
    }
    setInitialAgentDraft(undefined);
    setDialogMode("create");
    setEditingRule(undefined);
    handleOpenChange(true);
  };

  const handleEditRule = (rule: LocalApprovalRule) => {
    if (mutationsLocked) return;
    setInitialAgentDraft(undefined);
    setDialogMode("edit");
    setEditingRule(rule);
    handleOpenChange(true);
  };

  const handleDeleteRule = async (rule: LocalApprovalRule) => {
    if (
      !current.current.allowAdmin ||
      !current.current.hasFeature ||
      !current.current.canEdit ||
      rule.source !== current.current.source
    ) {
      throw new ConnectError(
        "The approval rule can no longer be deleted.",
        Code.FailedPrecondition
      );
    }
    deletedRuleRef.current = rule.uid;
    try {
      await store.deleteRule(rule.uid);
    } catch (error) {
      deletedRuleRef.current = null;
      throw error;
    }
    pushNotification({
      module: "bytebase",
      style: "SUCCESS",
      title: t("common.deleted"),
    });
    return true;
  };

  const handleDragStart = (event: DragStartEvent) => {
    setActiveId(event.active.id as string);
  };

  const handleDragEnd = async (event: DragEndEvent) => {
    const { active, over } = event;
    setActiveId(null);

    if (
      !allowAdmin ||
      !canEdit ||
      mutationsLocked ||
      !over ||
      active.id === over.id
    )
      return;

    const oldIndex = localRules.findIndex((r) => r.uid === active.id);
    const newIndex = localRules.findIndex((r) => r.uid === over.id);

    if (oldIndex < 0 || newIndex < 0 || oldIndex === newIndex) return;

    if (!hasFeature) {
      onShowFeatureModal();
      return;
    }

    // Optimistic local reorder
    setLocalRules(arrayMove(localRules, oldIndex, newIndex));

    try {
      await store.reorderRules(source, oldIndex, newIndex);
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("common.updated"),
      });
    } catch {
      // Revert on error
      setLocalRules([...rules]);
    }
  };

  const handleSaveRule = async (
    ruleData: Omit<LocalApprovalRule, "uid"> & { uid?: string },
    agentSave?: AgentApprovalRuleSave
  ) => {
    try {
      if (agentSave) {
        if (
          (dialogMode === "edit" &&
            (!editingRule ||
              ruleData.uid !== editingRule.uid ||
              agentSave.draft.ruleIndex === undefined)) ||
          (dialogMode === "create" &&
            agentSave.draft.ruleIndex !== undefined) ||
          !dialogOpenRef.current ||
          !agentSave.isCurrent()
        )
          throw new Error("The approval rule editor changed.");
        const origin = { ...agentSave.origin };
        const ruleIndex = agentSave.draft.ruleIndex;
        const saved = await saveApprovalRuleDraft(
          ruleData,
          agentSave.draft,
          origin,
          agentSave.isCurrent,
          agentSave.noApprovalRequired
        );
        try {
          const app = useAppStore.getState();
          const value = saved?.value?.value;
          const savedRule =
            value?.case === "workspaceApproval"
              ? value.value.rules[ruleIndex ?? value.value.rules.length - 1]
              : undefined;
          if (
            savedRule &&
            app.workspaceResourceName() === origin.workspaceName &&
            app.currentUser?.name === origin.userName &&
            app.currentUser.email
          ) {
            const receipt = createApprovalRuleActionReceipt(
              origin.workspaceName,
              savedRule,
              origin.draftId
            );
            if (receipt)
              useAgentStore
                .getState()
                .recordActionReceipt(origin.chatId, origin.messageId, receipt, {
                  workspaceName: origin.workspaceName,
                  userEmail: app.currentUser.email,
                });
          }
        } catch {
          // Local chat persistence cannot turn a saved rule into a failed save.
        }
      } else if (dialogMode === "create") {
        await store.addRule(ruleData as Omit<LocalApprovalRule, "uid">);
      } else if (editingRule && ruleData.uid) {
        await store.updateRule(ruleData.uid, ruleData);
      }
      handleOpenChange(false);
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("common.updated"),
      });
    } catch (error) {
      if (!agentSave && isWriteOutcomeUnknown(error)) {
        throw new ApprovalDraftSaveError("uncertain");
      }
      throw error;
    }
  };

  const activeRule = activeId
    ? localRules.find((r) => r.uid === activeId)
    : undefined;

  return (
    <div className="flex flex-col gap-y-2">
      <div className="flex items-center justify-between">
        <div
          ref={sourceLabelRef}
          tabIndex={-1}
          className="text-base font-semibold"
        >
          {approvalSourceText(source)}
        </div>
        <PermissionGuard permissions={["bb.settings.set"]}>
          <Button
            ref={createButtonRef}
            appearance="outline"
            disabled={!canEdit || mutationsLocked}
            onClick={handleAddRule}
          >
            <Plus className="h-4 w-4" />
            {t("common.create")}
          </Button>
        </PermissionGuard>
      </div>

      <div className="overflow-x-auto rounded-sm border border-block-border text-sm">
        {/* Table Header */}
        <div
          style={gridStyle}
          className="grid border-b border-block-border bg-control-bg/50 font-medium text-control"
        >
          <div className="px-2 py-2" />
          <div className="relative px-3 py-2">
            {t("common.title")}
            <ColumnResizeHandle onMouseDown={(e) => onResizeStart(0, e)} />
          </div>
          <div className="px-3 py-2">{t("cel.condition.self")}</div>
          <div className="relative px-3 py-2">
            {t("custom-approval.approval-flow.self")}
            <ColumnResizeHandle onMouseDown={(e) => onResizeStart(1, e)} />
          </div>
          <div className="px-3 py-2">{t("common.operations")}</div>
        </div>

        {/* Draggable Body */}
        <DndContext
          sensors={sensors}
          collisionDetection={closestCenter}
          onDragStart={handleDragStart}
          onDragEnd={handleDragEnd}
          onDragCancel={() => setActiveId(null)}
        >
          <SortableContext
            items={localRules.map((r) => r.uid)}
            strategy={verticalListSortingStrategy}
          >
            {localRules.map((rule, index) => (
              <SortableRow
                key={rule.uid}
                rule={rule}
                index={index}
                allowAdmin={allowAdmin && canEdit}
                hasFeature={hasFeature}
                gridStyle={gridStyle}
                mutationsLocked={mutationsLocked}
                deleteBlocked={
                  mutationsLocked && store.deletingRuleUid !== rule.uid
                }
                onEdit={handleEditRule}
                onDelete={handleDeleteRule}
                onShowFeatureModal={onShowFeatureModal}
              />
            ))}
          </SortableContext>
          <DragOverlay>
            {activeRule ? (
              <RuleRowOverlay rule={activeRule} gridStyle={gridStyle} />
            ) : null}
          </DragOverlay>
        </DndContext>

        {/* Empty State */}
        {localRules.length === 0 && (
          <div className="px-3 py-4 text-center text-control-placeholder">
            {t("common.no-data")}
          </div>
        )}
      </div>

      <RuleEditSheet
        open={dialogOpen}
        onOpenChange={handleOpenChange}
        mode={dialogMode}
        source={source}
        rule={editingRule}
        isFallback={isFallback}
        allowAdmin={allowAdmin && canEdit}
        hasFeature={hasFeature}
        onShowFeatureModal={onShowFeatureModal}
        initialAgentDraft={initialAgentDraft}
        onSave={handleSaveRule}
      />
    </div>
  );
}
