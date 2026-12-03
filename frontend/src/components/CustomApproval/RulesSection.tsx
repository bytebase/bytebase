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
  useSortable,
  verticalListSortingStrategy,
} from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";
import { GripVertical, Pencil, Plus, Trash2 } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import {
  PermissionGuard,
  usePermissionCheck,
} from "@/components/PermissionGuard";
import { Button } from "@/components/ui/button";
import { ColumnResizeHandle } from "@/components/ui/column-resize-handle";
import { useColumnWidths } from "@/hooks/useColumnWidths";
import {
  type ApprovalRuleDraft,
  assertApprovalRuleDraftContext,
} from "@/modules/agent/logic/approvalRuleDraft";
import {
  type ApprovalRuleDraftOrigin,
  registerApprovalRuleDraftOpener,
} from "@/modules/agent/logic/approvalRuleDraftTarget";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import { useWorkspaceApprovalSettingStore } from "@/stores/workspaceApprovalSetting";
import type { LocalApprovalRule } from "@/types";
import type { WorkspaceApprovalSetting_Rule_Source } from "@/types/proto-es/v1/setting_service_pb";
import { WorkspaceApprovalSetting_Rule_Source as RuleSource } from "@/types/proto-es/v1/setting_service_pb";
import { saveApprovalRuleDraft } from "./approvalDraftSave";
import { type AgentApprovalRuleSave, RuleEditSheet } from "./RuleEditSheet";
import { approvalSourceText, formatApprovalFlow } from "./utils";

interface RulesSectionProps {
  source: WorkspaceApprovalSetting_Rule_Source;
  rules: LocalApprovalRule[];
  allowAdmin: boolean;
  hasFeature: boolean;
  onShowFeatureModal: () => void;
}

function SortableRow({
  rule,
  index,
  allowAdmin,
  hasFeature,
  gridStyle,
  onEdit,
  onDelete,
  onShowFeatureModal,
}: {
  rule: LocalApprovalRule;
  index: number;
  allowAdmin: boolean;
  hasFeature: boolean;
  gridStyle: React.CSSProperties;
  onEdit: (rule: LocalApprovalRule) => void;
  onDelete: (rule: LocalApprovalRule) => void;
  onShowFeatureModal: () => void;
}) {
  const { t } = useTranslation();
  const [confirmingDelete, setConfirmingDelete] = useState(false);

  const {
    attributes,
    listeners,
    setNodeRef,
    transform,
    transition,
    isDragging,
  } = useSortable({ id: rule.uid });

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

  const handleDeleteClick = () => {
    if (!hasFeature) {
      onShowFeatureModal();
      return;
    }
    setConfirmingDelete(true);
  };

  const handleConfirmDelete = () => {
    setConfirmingDelete(false);
    onDelete(rule);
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
        <GripVertical
          className="h-4 w-4 cursor-grab text-control-placeholder active:cursor-grabbing"
          {...attributes}
          {...listeners}
        />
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
        {confirmingDelete ? (
          <div className="flex items-center gap-x-1">
            <Button
              variant="destructive"
              size="xs"
              onClick={handleConfirmDelete}
            >
              {t("common.delete")}
            </Button>
            <Button
              appearance="outline"
              size="xs"
              onClick={() => setConfirmingDelete(false)}
            >
              {t("common.cancel")}
            </Button>
          </div>
        ) : (
          <>
            <Button
              type="button"
              appearance="secondary"
              size="xs"
              className="hover:bg-control-bg-hover"
              onClick={handleEditClick}
            >
              <Pencil className="h-3 w-3" />
            </Button>
            {allowAdmin && (
              <Button
                type="button"
                appearance="secondary"
                size="xs"
                className="hover:bg-control-bg-hover"
                onClick={handleDeleteClick}
              >
                <Trash2 className="h-3 w-3" />
              </Button>
            )}
          </>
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
  const [canEdit] = usePermissionCheck(["bb.settings.set"]);

  const [localRules, setLocalRules] = useState(rules);
  useEffect(() => setLocalRules(rules), [rules]);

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
  const current = useRef({ allowAdmin, hasFeature, canEdit, source });
  current.current = { allowAdmin, hasFeature, canEdit, source };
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
      gridTemplateColumns: `40px ${titleWidth}px minmax(0, 1fr) ${flowWidth}px 140px`,
    }),
    [titleWidth, flowWidth]
  );

  const isFallback = source === RuleSource.SOURCE_UNSPECIFIED;

  const sensors = useSensors(
    useSensor(PointerSensor),
    useSensor(KeyboardSensor)
  );

  const handleAddRule = () => {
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
    setInitialAgentDraft(undefined);
    setDialogMode("edit");
    setEditingRule(rule);
    handleOpenChange(true);
  };

  const handleDeleteRule = async (rule: LocalApprovalRule) => {
    try {
      await store.deleteRule(rule.uid);
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("common.deleted"),
      });
    } catch {
      // Error handled by store
    }
  };

  const handleDragStart = (event: DragStartEvent) => {
    setActiveId(event.active.id as string);
  };

  const handleDragEnd = async (event: DragEndEvent) => {
    const { active, over } = event;
    setActiveId(null);

    if (!over || active.id === over.id) return;

    const oldIndex = localRules.findIndex((r) => r.uid === active.id);
    const newIndex = localRules.findIndex((r) => r.uid === over.id);

    if (oldIndex === newIndex) return;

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
          dialogMode !== "create" ||
          !dialogOpenRef.current ||
          !agentSave.isCurrent()
        )
          throw new Error("The approval rule editor changed.");
        await saveApprovalRuleDraft(
          ruleData,
          agentSave.draft,
          agentSave.origin,
          agentSave.isCurrent,
          agentSave.noApprovalRequired
        );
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
      if (agentSave) throw error;
      // Error handled by store
    }
  };

  const activeRule = activeId
    ? localRules.find((r) => r.uid === activeId)
    : undefined;

  return (
    <div className="flex flex-col gap-y-2">
      <div className="flex items-center justify-between">
        <div className="text-base font-medium">
          {approvalSourceText(source)}
        </div>
        <PermissionGuard permissions={["bb.settings.set"]}>
          <Button
            appearance="outline"
            disabled={!canEdit}
            onClick={handleAddRule}
          >
            <Plus className="h-4 w-4" />
            {t("common.create")}
          </Button>
        </PermissionGuard>
      </div>

      <div className="rounded-sm border border-block-border text-sm">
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
                allowAdmin={allowAdmin}
                hasFeature={hasFeature}
                gridStyle={gridStyle}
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
        allowAdmin={allowAdmin}
        hasFeature={hasFeature}
        onShowFeatureModal={onShowFeatureModal}
        initialAgentDraft={initialAgentDraft}
        onSave={handleSaveRule}
      />
    </div>
  );
}
