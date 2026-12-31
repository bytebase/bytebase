import { create } from "@bufbuild/protobuf";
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
import { isEqual } from "lodash-es";
import { GripVertical, Pencil, Plus, Shield, Trash2 } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { v4 as uuidv4 } from "uuid";
import { DatabaseTargetDisplay } from "@/components/DatabaseTargetDisplay";
import type { OptionConfig } from "@/components/ExprEditor";
import { FeatureAttention } from "@/components/FeatureAttention";
import { LearnMoreLink } from "@/components/LearnMoreLink";
import { ProjectLabel } from "@/components/ProjectLabel";
import { Alert, AlertActions } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ColumnResizeHandle } from "@/components/ui/column-resize-handle";
import { ConfirmationPopover } from "@/components/ui/confirmation-popover";
import { IconButton } from "@/components/ui/icon-button";
import { Separator } from "@/components/ui/separator";
import { Tooltip } from "@/components/ui/tooltip";
import {
  WorkspacePageInfo,
  WorkspacePageLayout,
  WorkspacePageToolbar,
} from "@/components/WorkspacePageLayout";
import { useColumnWidths } from "@/hooks/useColumnWidths";
import { useSemanticTypes } from "@/hooks/useSemanticTypes";
import { useUnsavedChangesGuard } from "@/hooks/useUnsavedChangesGuard";
import {
  createDefaultMaskingRules,
  formatAlgorithmSummary,
  getClassificationLevelOptions,
  hasSemanticTypeMaskingRule,
  resolveLegacySemanticTypeAlgorithmLabel,
} from "@/lib/sensitive-data/components-utils";
import { cn } from "@/lib/utils";
import { AgentHelpButton } from "@/modules/agent/components/AgentHelpButton";
import { createMaskingRuleActionReceipt } from "@/modules/agent/logic/actionReceipt";
import { openAgentPageHelp } from "@/modules/agent/logic/contextualHelp";
import {
  type MaskingRuleDraft,
  parseMaskingRuleDraftCondition,
  validateMaskingRuleDraft,
} from "@/modules/agent/logic/maskingRuleDraft";
import {
  type MaskingRuleDraftOrigin,
  type MaskingRuleEditorSnapshot,
  registerMaskingRuleDraftTarget,
} from "@/modules/agent/logic/maskingRuleDraftTarget";
import { readSemanticTypeSetting } from "@/modules/agent/logic/semanticTypeSetting";
import { useAgentStore } from "@/modules/agent/store/agent";
import type { ConditionGroupExpr, Factor } from "@/modules/cel";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import type {
  MaskingRulePolicy_MaskingRule,
  Policy,
} from "@/types/proto-es/v1/org_policy_service_pb";
import {
  MaskingRulePolicy_MaskingRuleSchema,
  MaskingRulePolicySchema,
  PolicyResourceType,
  PolicyType,
} from "@/types/proto-es/v1/org_policy_service_pb";
import {
  type SemanticTypeSetting_SemanticType,
  Setting_SettingName,
} from "@/types/proto-es/v1/setting_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import {
  filterSelectableSemanticTypes,
  isLegacyBuiltinSemanticTypeId,
} from "@/types/semanticTypes";
import {
  getDatabaseIdOptionConfig,
  getInstanceIdOptionConfig,
  getProjectIdOptionConfig,
  hasWorkspacePermissionV2,
} from "@/utils";
import {
  CEL_ATTRIBUTE_RESOURCE_CLASSIFICATION_LEVEL,
  CEL_ATTRIBUTE_RESOURCE_COLUMN_NAME,
  CEL_ATTRIBUTE_RESOURCE_DATABASE_NAME,
  CEL_ATTRIBUTE_RESOURCE_ENVIRONMENT_ID,
  CEL_ATTRIBUTE_RESOURCE_INSTANCE_ID,
  CEL_ATTRIBUTE_RESOURCE_PROJECT_ID,
  CEL_ATTRIBUTE_RESOURCE_SCHEMA_NAME,
  CEL_ATTRIBUTE_RESOURCE_SEMANTIC_TYPE,
  CEL_ATTRIBUTE_RESOURCE_TABLE_NAME,
} from "@/utils/cel-attributes";
import { getErrorDetail } from "@/utils/connect";
import {
  type MaskingRuleEditorHandle,
  MaskingRuleEditSheet,
  type MaskingRuleInitialDraft,
} from "./MaskingRuleEditSheet";

interface ActiveRuleEditor {
  mode: "CREATE" | "EDIT";
  index: number;
  rule: MaskingRulePolicy_MaskingRule;
  initialDraft?: MaskingRuleInitialDraft;
}

function RuleAlgorithmSummary({
  rule,
  semanticTypes,
}: {
  rule: MaskingRulePolicy_MaskingRule;
  semanticTypes: SemanticTypeSetting_SemanticType[];
}) {
  const { t } = useTranslation();

  if (rule.algorithm?.mask?.case) {
    const summary = formatAlgorithmSummary(rule.algorithm, t);
    return (
      <span className="block truncate text-sm text-main" title={summary}>
        {summary}
      </span>
    );
  }

  if (rule.semanticType) {
    const semanticType = semanticTypes.find(
      (type) => type.id === rule.semanticType
    );
    const label =
      resolveLegacySemanticTypeAlgorithmLabel(
        semanticType,
        rule.semanticType,
        t
      ) ||
      semanticType?.title ||
      rule.semanticType;
    return (
      <div className="flex min-w-0 items-center gap-1.5">
        <span className="truncate text-sm text-main" title={label}>
          {label}
        </span>
        <Badge variant="attention" className="shrink-0">
          {t("settings.sensitive-data.global-rules.legacy-rule-badge")}
        </Badge>
      </div>
    );
  }

  return <span className="text-sm text-control-light">—</span>;
}

function SortableMaskingRuleRow({
  rule,
  index,
  semanticTypes,
  canEdit,
  canDrag,
  actionsDisabled,
  gridStyle,
  onEdit,
  onDelete,
}: {
  rule: MaskingRulePolicy_MaskingRule;
  index: number;
  semanticTypes: SemanticTypeSetting_SemanticType[];
  canEdit: boolean;
  canDrag: boolean;
  actionsDisabled: boolean;
  gridStyle: React.CSSProperties;
  onEdit: (index: number) => void;
  onDelete: (index: number) => Promise<boolean>;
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
  } = useSortable({ id: rule.id, disabled: !canDrag });

  const style: React.CSSProperties = {
    ...gridStyle,
    transform: CSS.Transform.toString(transform),
    transition,
    opacity: isDragging ? 0.45 : undefined,
  };

  const title =
    rule.condition?.title ||
    `${t("settings.sensitive-data.global-rules.condition-order")} ${index + 1}`;
  const expression = rule.condition?.expression || "";

  return (
    <div
      ref={setNodeRef}
      style={style}
      data-testid="masking-rule-row"
      className="grid min-h-12 items-center border-b border-block-border transition-colors last:border-b-0 hover:bg-control-bg/50"
    >
      <div className="flex items-center gap-1 px-2 py-2">
        {canEdit && (
          <IconButton
            type="button"
            icon={GripVertical}
            size="xs"
            appearance="ghost"
            disabled={!canDrag}
            aria-label={t("settings.sensitive-data.global-rules.re-order")}
            className={cn(
              "text-control-placeholder",
              canDrag
                ? "cursor-grab hover:text-main active:cursor-grabbing"
                : "cursor-default"
            )}
            {...(canDrag ? attributes : {})}
            {...(canDrag ? listeners : {})}
          />
        )}
        <span className="min-w-5 text-center text-xs tabular-nums text-control-light">
          {index + 1}
        </span>
      </div>

      <div className="min-w-0 px-3 py-2">
        <span className="block truncate font-medium text-main" title={title}>
          {title}
        </span>
      </div>

      <div className="min-w-0 px-3 py-2">
        <code
          className="block truncate font-mono text-xs text-control"
          title={expression || "true"}
        >
          {expression || "true"}
        </code>
      </div>

      <div className="min-w-0 px-3 py-2">
        <RuleAlgorithmSummary rule={rule} semanticTypes={semanticTypes} />
      </div>

      {canEdit && (
        <div className="flex items-center justify-end gap-1 px-3 py-2">
          <Tooltip
            content={t(
              "settings.sensitive-data.global-rules.edit-rule-tooltip"
            )}
          >
            <IconButton
              type="button"
              icon={Pencil}
              size="sm"
              appearance="secondary"
              aria-label={t("settings.sensitive-data.global-rules.edit-rule", {
                name: title,
              })}
              disabled={actionsDisabled}
              onClick={() => onEdit(index)}
            />
          </Tooltip>
          <ConfirmationPopover
            open={confirmingDelete}
            onOpenChange={setConfirmingDelete}
            title={t("settings.sensitive-data.global-rules.delete-rule-tip")}
            description={
              <>
                <span className="block break-words">{title}</span>
                <code className="mt-1 block max-h-32 overflow-auto break-all text-xs">
                  {expression || "true"}
                </code>
              </>
            }
            confirmLabel={t("common.delete")}
            failureTitle={t("common.failed")}
            disabled={actionsDisabled}
            onConfirm={() => onDelete(index)}
            trigger={
              <IconButton
                type="button"
                icon={Trash2}
                size="sm"
                appearance="secondary"
                aria-label={t(
                  "settings.sensitive-data.global-rules.delete-rule"
                )}
                disabled={actionsDisabled}
              />
            }
          />
        </div>
      )}
    </div>
  );
}

function MaskingRuleRowOverlay({
  rule,
  index,
  semanticTypes,
  canEdit,
  gridStyle,
}: {
  rule: MaskingRulePolicy_MaskingRule;
  index: number;
  semanticTypes: SemanticTypeSetting_SemanticType[];
  canEdit: boolean;
  gridStyle: React.CSSProperties;
}) {
  const { t } = useTranslation();
  const title =
    rule.condition?.title ||
    `${t("settings.sensitive-data.global-rules.condition-order")} ${index + 1}`;
  const expression = rule.condition?.expression || "";

  return (
    <div
      style={gridStyle}
      className="grid min-h-12 items-center rounded-sm border border-accent/40 bg-background text-sm"
    >
      <div className="flex items-center gap-1 px-2 py-2">
        {canEdit && (
          <span className="inline-flex size-6 items-center justify-center text-control-placeholder">
            <GripVertical className="size-4" aria-hidden="true" />
          </span>
        )}
        <span className="min-w-5 text-center text-xs tabular-nums text-control-light">
          {index + 1}
        </span>
      </div>
      <div className="min-w-0 px-3 py-2">
        <span className="block truncate font-medium text-main">{title}</span>
      </div>
      <div className="min-w-0 px-3 py-2">
        <code className="block truncate font-mono text-xs text-control">
          {expression || "true"}
        </code>
      </div>
      <div className="min-w-0 px-3 py-2">
        <RuleAlgorithmSummary rule={rule} semanticTypes={semanticTypes} />
      </div>
      {canEdit && <div className="px-3 py-2" />}
    </div>
  );
}

function TableLoadingSkeleton({
  gridStyle,
  canEdit,
}: {
  gridStyle: React.CSSProperties;
  canEdit: boolean;
}) {
  return (
    <div aria-busy="true" aria-label="Loading">
      {[0, 1, 2].map((row) => (
        <div
          key={row}
          style={gridStyle}
          className="grid min-h-12 items-center border-b border-block-border last:border-b-0"
        >
          <div className="flex items-center justify-center px-2 py-2">
            <div className="h-4 w-8 animate-pulse rounded-xs bg-control-bg" />
          </div>
          <div className="px-3 py-2">
            <div className="h-4 w-3/4 animate-pulse rounded-xs bg-control-bg" />
          </div>
          <div className="px-3 py-2">
            <div className="h-4 w-5/6 animate-pulse rounded-xs bg-control-bg" />
          </div>
          <div className="px-3 py-2">
            <div className="h-4 w-2/3 animate-pulse rounded-xs bg-control-bg" />
          </div>
          {canEdit && (
            <div className="flex justify-end gap-1 px-3 py-2">
              <div className="size-7 animate-pulse rounded-xs bg-control-bg" />
              <div className="size-7 animate-pulse rounded-xs bg-control-bg" />
            </div>
          )}
        </div>
      ))}
    </div>
  );
}

// Matches the ID as a whole CEL string literal, so "bb.default-partial" does
// not count as a reference to "bb.default".
export function collectReferencedLegacySemanticTypeIds(
  expressions: string[],
  semanticTypeIds: string[]
): Set<string> {
  const referenced = new Set<string>();
  for (const id of semanticTypeIds) {
    if (!isLegacyBuiltinSemanticTypeId(id)) continue;
    const literals = [`"${id}"`, `'${id}'`];
    if (
      expressions.some((expr) =>
        literals.some((literal) => expr.includes(literal))
      )
    ) {
      referenced.add(id);
    }
  }
  return referenced;
}

export function GlobalMaskingPage() {
  const { t } = useTranslation();
  const hasSensitiveDataFeature = useAppStore((s) =>
    s.hasFeature(PlanFeature.FEATURE_DATA_MASKING)
  );
  const hasPermission = hasWorkspacePermissionV2(
    "bb.policies.updateMaskingRulePolicy"
  );
  const canEdit = hasPermission && hasSensitiveDataFeature;
  const { semanticTypes } = useSemanticTypes();

  const [rules, setRules] = useState<MaskingRulePolicy_MaskingRule[]>([]);
  const [editorState, setEditorState] = useState<ActiveRuleEditor | null>(null);
  const [loaded, setLoaded] = useState(false);
  const [processing, setProcessing] = useState(false);
  const [draftDirty, setDraftDirty] = useState(false);
  const [mutationError, setMutationError] = useState<{
    detail?: string;
    draftCheck?: boolean;
  }>();
  const [draftPreparing, setDraftPreparing] = useState(false);
  const [activeDragId, setActiveDragId] = useState<string | null>(null);

  type QueuedDraft = {
    id: string;
    draft: MaskingRuleDraft;
    expr: ConditionGroupExpr;
    status: "pending" | "editing" | "created";
  };
  type DraftQueue = {
    drafts: QueuedDraft[];
    chatId: string;
    workspaceName: string;
    userName: string;
    baseline: { rules: MaskingRulePolicy_MaskingRule[]; semantic: unknown };
    needsRecheck: boolean;
  };
  const [draftQueue, setDraftQueue] = useState<DraftQueue>();
  const queue = useRef<DraftQueue>(undefined);
  const replaceQueue = (next: DraftQueue) => {
    queue.current = next;
    setDraftQueue(next);
  };
  const updateQueueDrafts = (drafts: QueuedDraft[]) => {
    if (queue.current) replaceQueue({ ...queue.current, drafts });
  };
  const ruleDrafts = draftQueue?.drafts ?? [];
  const unfinishedDrafts = ruleDrafts.filter(
    (draft) => draft.status !== "created"
  );
  const queueNeedsRecheck = draftQueue?.needsRecheck ?? false;
  const draftOperation = useRef(false);
  const pageActive = useRef(true);
  useEffect(() => {
    pageActive.current = true;
    return () => {
      pageActive.current = false;
    };
  }, []);

  const editorRef = useRef<MaskingRuleEditorHandle>(null);
  const draftOrigins = useRef(new Map<string, MaskingRuleDraftOrigin>());
  const workspaceName = useAppStore((s) => s.workspaceResourceName());
  const userName = useAppStore((s) => s.currentUser?.name);

  const pageState = useRef({
    rules,
    editorState,
    loaded,
    canEdit,
    processing,
  });
  pageState.current = { rules, editorState, loaded, canEdit, processing };

  const updateRules = (next: MaskingRulePolicy_MaskingRule[]) => {
    pageState.current.rules = next;
    setRules(next);
  };
  const updateEditor = (next: ActiveRuleEditor | null) => {
    pageState.current.editorState = next;
    setEditorState(next);
  };

  const activeEditor = editorState !== null;
  const hasPendingQueue = unfinishedDrafts.length > 0;
  useUnsavedChangesGuard(
    (activeEditor && draftDirty) ||
      ruleDrafts.some((draft) => draft.status !== "created")
  );

  const { widths: resizableWidths, onResizeStart } = useColumnWidths([
    { defaultWidth: 200, minWidth: 120 },
    { defaultWidth: 260, minWidth: 160 },
  ]);
  const [nameWidth, algorithmWidth] = resizableWidths;

  const gridStyle = useMemo<React.CSSProperties>(() => {
    const orderColWidth = canEdit ? 64 : 44;
    const opsColWidth = canEdit ? 92 : 0;
    return {
      gridTemplateColumns: canEdit
        ? `${orderColWidth}px ${nameWidth}px minmax(200px, 1fr) ${algorithmWidth}px ${opsColWidth}px`
        : `${orderColWidth}px ${nameWidth}px minmax(200px, 1fr) ${algorithmWidth}px`,
      minWidth: orderColWidth + nameWidth + 200 + algorithmWidth + opsColWidth,
    };
  }, [canEdit, nameWidth, algorithmWidth]);

  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 4 } }),
    useSensor(KeyboardSensor, {
      coordinateGetter: sortableKeyboardCoordinates,
    })
  );

  const assertQueueOwner = () => {
    const owner = queue.current;
    const app = useAppStore.getState();
    const agent = useAgentStore.getState();
    const chat = owner && agent.getChat(owner.chatId);
    if (
      !owner ||
      !pageActive.current ||
      app.workspaceResourceName() !== owner.workspaceName ||
      app.currentUser?.name !== owner.userName ||
      agent.currentChatId !== owner.chatId ||
      !chat ||
      chat.archived ||
      chat.workspaceName !== owner.workspaceName ||
      !hasWorkspacePermissionV2("bb.policies.updateMaskingRulePolicy") ||
      !app.hasFeature(PlanFeature.FEATURE_DATA_MASKING)
    )
      throw new Error("The masking rule draft queue is no longer current.");
    return owner;
  };

  const readQueueBaseline = async () => {
    const app = useAppStore.getState();
    const policy = await app.fetchPolicyByParentAndType({
      parentPath: workspaceName,
      policyType: PolicyType.MASKING_RULE,
      refresh: true,
    });
    if (
      policy === undefined ||
      (policy !== null && policy.policy.case !== "maskingRulePolicy")
    )
      throw new Error("The masking rule policy could not be verified.");
    const { setting } = await readSemanticTypeSetting();
    if (
      app.workspaceResourceName() !== workspaceName ||
      useAppStore.getState().currentUser?.name !== userName
    )
      throw new Error("The masking rule draft context is no longer current.");
    useAppStore.getState().setSettingByName(setting);
    return {
      rules: structuredClone(
        policy?.policy.case === "maskingRulePolicy"
          ? policy.policy.value.rules
          : []
      ),
      semantic: structuredClone(setting.value),
    };
  };

  const captureQueueEditor = () => {
    const fields = editorRef.current?.getLocalState();
    const owner = queue.current;
    if (!fields || !owner) return;
    updateQueueDrafts(
      owner.drafts.map((entry) =>
        entry.status === "editing"
          ? {
              ...entry,
              draft: {
                ...entry.draft,
                title: fields.title,
                algorithm: fields.algorithm,
                semanticType: fields.semanticType,
              },
              expr: fields.expr,
            }
          : entry
      )
    );
  };

  const checkQueue = async (recheck = false) => {
    let owner = assertQueueOwner();
    if (!(await useAppStore.getState().refreshSubscription()))
      throw new Error("The masking feature could not be verified.");
    const baseline = await readQueueBaseline();
    assertQueueOwner();
    if (
      !recheck &&
      (owner.needsRecheck || !isEqual(baseline, owner.baseline))
    ) {
      replaceQueue({ ...owner, needsRecheck: true });
      throw new Error("Recheck the masking rule drafts before continuing.");
    }
    for (const entry of owner.drafts.filter(
      (draft) => draft.status !== "created"
    )) {
      await validateMaskingRuleDraft(
        entry.draft,
        {
          workspaceName: owner.workspaceName,
          userName: owner.userName,
          chatId: owner.chatId,
        },
        { purpose: "review" }
      );
      assertQueueOwner();
    }
    if (recheck) {
      owner = { ...owner, baseline, needsRecheck: false };
      replaceQueue(owner);
      updateRules(baseline.rules);
    }
    return owner;
  };

  const draftCallbacks = useRef({
    getSnapshot: async (): Promise<MaskingRuleEditorSnapshot | undefined> =>
      undefined,
    open: async (
      _draft: MaskingRuleDraft,
      _chatId: string,
      _active: () => boolean,
      _origin?: MaskingRuleDraftOrigin
    ) => {},
    openMany: async (
      _drafts: MaskingRuleDraft[],
      _chatId: string,
      _active: () => boolean,
      _origin?: MaskingRuleDraftOrigin
    ) => {},
    apply: async (
      _draft: MaskingRuleDraft,
      _expected: MaskingRuleEditorSnapshot,
      _chatId: string,
      _active: () => boolean,
      _origin?: MaskingRuleDraftOrigin
    ) => {},
  });

  const assertDraftAvailable = (
    active: () => boolean,
    expectsEditor: boolean,
    chatId: string,
    allowExisting = false
  ) => {
    const current = pageState.current;
    const app = useAppStore.getState();
    const agent = useAgentStore.getState();
    const chat = agent.getChat(chatId);
    const hasEditor = current.editorState !== null;
    if (
      !active() ||
      !current.loaded ||
      !current.canEdit ||
      current.processing ||
      hasEditor !== expectsEditor ||
      (expectsEditor &&
        !allowExisting &&
        current.editorState?.mode !== "CREATE") ||
      agent.currentChatId !== chatId ||
      !chat ||
      chat.archived ||
      chat.workspaceName !== workspaceName ||
      app.workspaceResourceName() !== workspaceName ||
      app.currentUser?.name !== userName
    )
      throw new Error(
        "The masking rule editor is unavailable or already in use."
      );
  };

  draftCallbacks.current = {
    getSnapshot: async () => {
      if (
        draftOperation.current ||
        pageState.current.processing ||
        !pageState.current.editorState
      )
        return undefined;
      const chatId = useAgentStore.getState().currentChatId;
      if (!chatId) return undefined;
      try {
        assertDraftAvailable(() => true, true, chatId, true);
        const editor = editorRef.current;
        const snapshot = await editor?.getSnapshot();
        assertDraftAvailable(() => true, true, chatId, true);
        if (editor !== editorRef.current) return undefined;
        return snapshot;
      } catch {
        return undefined;
      }
    },
    open: async (draft, chatId, active, origin) => {
      if (queue.current?.drafts.some((entry) => entry.status !== "created"))
        throw new Error("Finish the current masking rule draft queue first.");
      assertDraftAvailable(active, false, chatId);
      if (draftOperation.current)
        throw new Error("The masking rule editor is busy.");
      draftOperation.current = true;
      setDraftPreparing(true);
      try {
        const expr = await parseMaskingRuleDraftCondition(draft.condition);
        assertDraftAvailable(active, false, chatId);
        setMutationError(undefined);
        setDraftDirty(true);
        const id = uuidv4();
        updateEditor({
          mode: "CREATE",
          index: pageState.current.rules.length,
          rule: create(MaskingRulePolicy_MaskingRuleSchema, { id }),
          initialDraft: { draft, expr, chatId },
        });
        if (origin) draftOrigins.current.set(id, origin);
      } finally {
        draftOperation.current = false;
        setDraftPreparing(false);
      }
    },
    openMany: async (drafts, chatId, active, origin) => {
      assertDraftAvailable(active, false, chatId);
      if (
        draftOperation.current ||
        queue.current?.drafts.some((entry) => entry.status !== "created")
      )
        throw new Error("The masking rule editor is busy.");
      draftOperation.current = true;
      setDraftPreparing(true);
      try {
        if (!(await useAppStore.getState().refreshSubscription()))
          throw new Error("The masking feature could not be verified.");
        const parsed: QueuedDraft[] = [];
        for (const [index, draft] of drafts.entries()) {
          await validateMaskingRuleDraft(draft, {
            workspaceName,
            userName: userName!,
            chatId,
          });
          parsed.push({
            id: `${uuidv4()}-${index}`,
            draft: structuredClone(draft),
            expr: await parseMaskingRuleDraftCondition(draft.condition),
            status: index === 0 ? "editing" : "pending",
          });
        }
        const baseline = await readQueueBaseline();
        assertDraftAvailable(active, false, chatId);
        replaceQueue({
          drafts: parsed,
          chatId,
          workspaceName,
          userName: userName!,
          baseline,
          needsRecheck: false,
        });
        if (origin) {
          for (const entry of parsed)
            draftOrigins.current.set(entry.id, origin);
        }
        setMutationError(undefined);
        setDraftDirty(true);
        const first = parsed[0];
        updateRules(baseline.rules);
        updateEditor({
          mode: "CREATE",
          index: baseline.rules.length,
          rule: create(MaskingRulePolicy_MaskingRuleSchema, { id: first.id }),
          initialDraft: { draft: first.draft, expr: first.expr, chatId },
        });
      } finally {
        draftOperation.current = false;
        setDraftPreparing(false);
      }
    },
    apply: async (draft, expected, chatId, active, origin) => {
      const assertApplyAvailable = () => {
        assertDraftAvailable(active, true, chatId, true);
        editorRef.current?.assertSource(expected, chatId);
        assertDraftAvailable(active, true, chatId);
      };
      assertApplyAvailable();
      if (draftOperation.current)
        throw new Error("The masking rule editor is busy.");
      const editor = editorRef.current;
      if (!editor) throw new Error("The masking rule editor is not ready.");
      draftOperation.current = true;
      setDraftPreparing(true);
      try {
        const expr = await parseMaskingRuleDraftCondition(draft.condition);
        assertApplyAvailable();
        if (editor !== editorRef.current)
          throw new Error("The masking rule editor has changed.");
        await editor.apply(draft, expr, expected, chatId);
        const activeRuleId =
          pageState.current.editorState?.mode === "CREATE"
            ? pageState.current.editorState.rule.id
            : undefined;
        if (activeRuleId) {
          if (origin) draftOrigins.current.set(activeRuleId, origin);
          else draftOrigins.current.delete(activeRuleId);
        }
        if (queue.current?.drafts.some((entry) => entry.id === activeRuleId)) {
          updateQueueDrafts(
            queue.current.drafts.map((entry) =>
              entry.id === activeRuleId
                ? { ...entry, draft: structuredClone(draft), expr }
                : entry
            )
          );
        }
        setDraftDirty(true);
        setMutationError(undefined);
      } finally {
        draftOperation.current = false;
        setDraftPreparing(false);
      }
    },
  };

  useEffect(() => {
    if (!loaded || !canEdit || !workspaceName || !userName) return;
    let active = true;
    const unregister = registerMaskingRuleDraftTarget(
      { workspaceName, userName },
      {
        getSnapshot: () => draftCallbacks.current.getSnapshot(),
        open: (draft, chatId, origin) =>
          draftCallbacks.current.open(draft, chatId, () => active, origin),
        openMany: (drafts, chatId, origin) =>
          draftCallbacks.current.openMany(drafts, chatId, () => active, origin),
        apply: (draft, expected, chatId, origin) =>
          draftCallbacks.current.apply(
            draft,
            expected,
            chatId,
            () => active,
            origin
          ),
      }
    );
    return () => {
      active = false;
      unregister();
    };
  }, [loaded, canEdit, workspaceName, userName]);

  const factorList = useMemo(
    (): Factor[] => [
      CEL_ATTRIBUTE_RESOURCE_ENVIRONMENT_ID,
      CEL_ATTRIBUTE_RESOURCE_PROJECT_ID,
      CEL_ATTRIBUTE_RESOURCE_INSTANCE_ID,
      CEL_ATTRIBUTE_RESOURCE_DATABASE_NAME,
      CEL_ATTRIBUTE_RESOURCE_SCHEMA_NAME,
      CEL_ATTRIBUTE_RESOURCE_TABLE_NAME,
      CEL_ATTRIBUTE_RESOURCE_COLUMN_NAME,
      CEL_ATTRIBUTE_RESOURCE_SEMANTIC_TYPE,
      CEL_ATTRIBUTE_RESOURCE_CLASSIFICATION_LEVEL,
    ],
    []
  );
  const environmentList = useAppStore((s) => s.environmentList);
  const environmentOptions = useMemo(
    () =>
      environmentList.map((env) => ({
        label: `${env.title} (${env.id})`,
        value: env.id,
      })),
    [environmentList]
  );
  const classificationSettingsByName = useAppStore((s) => s.settingsByName);
  const classificationOptions = useMemo(
    () => getClassificationLevelOptions(),
    [classificationSettingsByName]
  );
  const referencedLegacySemanticTypeIds = useMemo(
    () =>
      collectReferencedLegacySemanticTypeIds(
        rules.map((rule) => rule.condition?.expression ?? ""),
        semanticTypes.map((st) => st.id)
      ),
    [rules, semanticTypes]
  );
  const semanticTypeOptions = useMemo(
    () =>
      filterSelectableSemanticTypes(
        semanticTypes,
        referencedLegacySemanticTypeIds
      ).map((st) => ({
        label: st.title ? `${st.title} (${st.id})` : st.id,
        value: st.id,
      })),
    [semanticTypes, referencedLegacySemanticTypeIds]
  );
  const factorOptionsMap = useMemo((): Map<Factor, OptionConfig> => {
    const wsName = useAppStore.getState().workspaceResourceName();
    return factorList.reduce((map, factor) => {
      switch (factor) {
        case CEL_ATTRIBUTE_RESOURCE_ENVIRONMENT_ID:
          map.set(factor, { options: environmentOptions });
          break;
        case CEL_ATTRIBUTE_RESOURCE_INSTANCE_ID:
          map.set(factor, getInstanceIdOptionConfig());
          break;
        case CEL_ATTRIBUTE_RESOURCE_PROJECT_ID:
          map.set(factor, getProjectIdOptionConfig());
          break;
        case CEL_ATTRIBUTE_RESOURCE_SEMANTIC_TYPE:
          map.set(factor, { options: semanticTypeOptions });
          break;
        case CEL_ATTRIBUTE_RESOURCE_CLASSIFICATION_LEVEL:
          map.set(factor, { options: classificationOptions });
          break;
        case CEL_ATTRIBUTE_RESOURCE_DATABASE_NAME:
          map.set(factor, getDatabaseIdOptionConfig(wsName));
          break;
        default:
          map.set(factor, { options: [] });
      }
      return map;
    }, new Map<Factor, OptionConfig>());
  }, [
    factorList,
    environmentOptions,
    semanticTypeOptions,
    classificationOptions,
  ]);

  useEffect(() => {
    let cancelled = false;
    const load = async () => {
      const policy = await useAppStore
        .getState()
        .getOrFetchPolicyByParentAndType({
          parentPath: useAppStore.getState().workspaceResourceName(),
          policyType: PolicyType.MASKING_RULE,
        });
      if (cancelled) return;
      const loadedRules =
        policy?.policy?.case === "maskingRulePolicy"
          ? policy.policy.value.rules
          : [];
      updateRules(loadedRules);
      setLoaded(true);
      await Promise.all([
        useAppStore
          .getState()
          .getOrFetchSettingByName(Setting_SettingName.SEMANTIC_TYPES, true),
        useAppStore
          .getState()
          .getOrFetchSettingByName(
            Setting_SettingName.DATA_CLASSIFICATION,
            true
          ),
      ]);
    };
    void load();
    return () => {
      cancelled = true;
    };
  }, []);

  const upsertPolicy = useCallback(
    async (currentRules: MaskingRulePolicy_MaskingRule[]) => {
      const patch: Partial<Policy> = {
        type: PolicyType.MASKING_RULE,
        resourceType: PolicyResourceType.WORKSPACE,
        policy: {
          case: "maskingRulePolicy",
          value: create(MaskingRulePolicySchema, {
            rules: currentRules,
          }),
        },
      };
      await useAppStore.getState().upsertPolicy({
        parentPath: useAppStore.getState().workspaceResourceName(),
        policy: patch,
        report: { byCaller: true },
      });
    },
    []
  );

  const persist = async (
    nextRules: MaskingRulePolicy_MaskingRule[],
    notification: string,
    failureTarget: "inline" | "popover" = "inline"
  ) => {
    if (
      pageState.current.processing ||
      !pageState.current.canEdit ||
      draftOperation.current
    )
      return false;
    pageState.current.processing = true;
    setProcessing(true);
    setMutationError(undefined);
    try {
      await upsertPolicy(nextRules);
      updateRules(nextRules);
      setDraftDirty(false);
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: notification,
      });
      return true;
    } catch (error) {
      if (failureTarget === "popover") throw error;
      setMutationError({ detail: getErrorDetail(error) });
      return false;
    } finally {
      setProcessing(false);
      pageState.current.processing = false;
    }
  };

  const addNewRule = () => {
    const current = pageState.current;
    if (
      !current.canEdit ||
      !current.loaded ||
      current.editorState !== null ||
      current.processing ||
      draftOperation.current ||
      hasPendingQueue
    )
      return;
    setMutationError(undefined);
    setDraftDirty(false);
    updateEditor({
      mode: "CREATE",
      index: current.rules.length,
      rule: create(MaskingRulePolicy_MaskingRuleSchema, { id: uuidv4() }),
    });
  };

  const onEdit = (index: number) => {
    const current = pageState.current;
    const rule = current.rules[index];
    if (
      !rule ||
      !current.canEdit ||
      current.editorState !== null ||
      current.processing ||
      draftOperation.current ||
      hasPendingQueue
    )
      return;
    setMutationError(undefined);
    setDraftDirty(false);
    updateEditor({
      mode: "EDIT",
      index,
      rule,
    });
  };

  const onCancel = () => {
    if (pageState.current.processing || draftOperation.current) return;
    const cancelledId = pageState.current.editorState?.rule.id;
    if (
      queue.current?.drafts.some(
        (entry) => entry.id === cancelledId && entry.status !== "created"
      )
    )
      updateQueueDrafts(
        queue.current.drafts.map((entry) =>
          entry.id === cancelledId ? { ...entry, status: "pending" } : entry
        )
      );
    else if (cancelledId) draftOrigins.current.delete(cancelledId);
    updateEditor(null);
    setDraftDirty(false);
    setMutationError(undefined);
  };

  const onConfirm = async (rule: MaskingRulePolicy_MaskingRule) => {
    const active = pageState.current.editorState;
    if (!active) return false;
    const isCreate = active.mode === "CREATE";
    const origin = draftOrigins.current.get(rule.id);
    const queued = queue.current?.drafts.find(
      (entry) => entry.id === rule.id && entry.status !== "created"
    );
    if (queued) {
      if (draftOperation.current || pageState.current.processing) return false;
      captureQueueEditor();
      draftOperation.current = true;
      try {
        await checkQueue();
        const owner = assertQueueOwner();
        const validated = await validateMaskingRuleDraft(
          {
            ...queued.draft,
            title: rule.condition?.title || queued.draft.title,
            algorithm: rule.algorithm,
            semanticType: rule.semanticType,
            condition: rule.condition?.expression ?? "",
          },
          {
            workspaceName: owner.workspaceName,
            userName: owner.userName,
            chatId: owner.chatId,
          }
        );
        assertQueueOwner();
        if (!isEqual(await readQueueBaseline(), owner.baseline)) {
          replaceQueue({ ...owner, needsRecheck: true });
          throw new Error("Recheck the masking rule drafts before continuing.");
        }
        assertQueueOwner();
        if (rule.condition)
          rule = {
            ...rule,
            condition: { ...rule.condition, expression: validated.condition },
          };
      } catch {
        setMutationError(
          queue.current?.needsRecheck ? undefined : { draftCheck: true }
        );
        return false;
      } finally {
        draftOperation.current = false;
      }
    }

    const currentRules = pageState.current.rules;
    const nextRules = isCreate
      ? [...currentRules, rule]
      : currentRules.map((item, i) => (i === active.index ? rule : item));
    const saved = await persist(
      nextRules,
      t(isCreate ? "common.created" : "common.updated")
    );
    if (!saved) return false;

    updateEditor(null);

    if (origin) {
      draftOrigins.current.delete(rule.id);
      const app = useAppStore.getState();
      if (
        app.workspaceResourceName() === origin.workspaceName &&
        app.currentUser?.name === origin.userName &&
        app.currentUser.email
      ) {
        try {
          const receipt = createMaskingRuleActionReceipt(
            `${origin.workspaceName}/policies/MASKING_RULE`,
            rule,
            origin.draftId
          );
          if (receipt)
            useAgentStore
              .getState()
              .recordActionReceipt(origin.chatId, origin.messageId, receipt, {
                workspaceName: origin.workspaceName,
                userEmail: app.currentUser.email,
              });
        } catch {
          // A local receipt failure cannot turn a successful policy save into failure.
        }
      }
    }
    if (queued && queue.current) {
      replaceQueue({
        ...queue.current,
        baseline: {
          ...queue.current.baseline,
          rules: structuredClone(nextRules),
        },
        drafts: queue.current.drafts.map((entry) =>
          entry.id === rule.id ? { ...entry, status: "created" } : entry
        ),
      });
    }
    return true;
  };

  const onRuleDelete = (index: number) =>
    persist(
      pageState.current.rules.filter((_, i) => i !== index),
      t("common.deleted"),
      "popover"
    );

  const handleDragStart = (event: DragStartEvent) => {
    setActiveDragId(String(event.active.id));
  };

  const handleDragEnd = async (event: DragEndEvent) => {
    const { active, over } = event;
    setActiveDragId(null);

    if (!over || active.id === over.id) return;
    if (
      !canEdit ||
      processing ||
      draftPreparing ||
      activeEditor ||
      hasPendingQueue
    )
      return;

    const previous = pageState.current.rules;
    const oldIndex = previous.findIndex((r) => r.id === active.id);
    const newIndex = previous.findIndex((r) => r.id === over.id);
    if (oldIndex < 0 || newIndex < 0 || oldIndex === newIndex) return;

    const reordered = arrayMove(previous, oldIndex, newIndex);
    updateRules(reordered);
    const saved = await persist(reordered, t("common.updated"));
    if (!saved) {
      updateRules(previous);
    }
  };

  const hasSemanticTypeRule = useMemo(
    () => hasSemanticTypeMaskingRule(rules),
    [rules]
  );

  const addDefaultRules = async () => {
    const current = pageState.current;
    if (
      !current.canEdit ||
      !current.loaded ||
      current.processing ||
      current.editorState !== null ||
      draftOperation.current ||
      hasPendingQueue
    )
      return;
    const existingIds = new Set(current.rules.map((rule) => rule.id));
    const defaultsToAppend = createDefaultMaskingRules().filter(
      (rule) => !existingIds.has(rule.id)
    );
    if (defaultsToAppend.length === 0) return;
    await persist([...current.rules, ...defaultsToAppend], t("common.updated"));
  };

  const reviewQueuedDraft = async (id: string) => {
    if (draftOperation.current || pageState.current.processing) return;
    captureQueueEditor();
    draftOperation.current = true;
    setDraftPreparing(true);
    try {
      const owner = await checkQueue();
      const selected = owner.drafts.find(
        (entry) => entry.id === id && entry.status === "pending"
      );
      if (!selected) return;
      updateQueueDrafts(
        owner.drafts.map((entry) =>
          entry.id === id
            ? { ...entry, status: "editing" }
            : entry.status === "editing"
              ? { ...entry, status: "pending" }
              : entry
        )
      );
      updateEditor({
        mode: "CREATE",
        index: pageState.current.rules.length,
        rule: create(MaskingRulePolicy_MaskingRuleSchema, { id }),
        initialDraft: {
          draft: selected.draft,
          expr: selected.expr,
          chatId: owner.chatId,
        },
      });
      setDraftDirty(true);
      setMutationError(undefined);
    } catch {
      setMutationError(
        queue.current?.needsRecheck ? undefined : { draftCheck: true }
      );
    } finally {
      draftOperation.current = false;
      setDraftPreparing(false);
    }
  };

  const actionsDisabled =
    processing || draftPreparing || activeEditor || hasPendingQueue;
  const canDrag = canEdit && loaded && !actionsDisabled && rules.length > 1;

  const activeDragIndex = activeDragId
    ? rules.findIndex((r) => r.id === activeDragId)
    : -1;
  const activeDragRule = activeDragIndex >= 0 ? rules[activeDragIndex] : null;

  const checkFailure = t("agent.masking-rule-draft.queue.check-failed");
  const failureTitle = mutationError?.draftCheck
    ? checkFailure
    : t("settings.sensitive-data.global-rules.error.save-failed");
  const saveErrorAlert = mutationError &&
    !(mutationError.draftCheck && queueNeedsRecheck) && (
      <Alert
        variant="error"
        title={mutationError.detail ? failureTitle : undefined}
        description={mutationError.detail || failureTitle}
      />
    );

  const pendingQueueSection = hasPendingQueue ? (
    <section
      aria-label={t("agent.masking-rule-draft.queue.title", {
        count: unfinishedDrafts.length,
      })}
      className="flex min-w-0 flex-col gap-2"
    >
      <h2 className="text-base font-semibold">
        {t("agent.masking-rule-draft.queue.title", {
          count: unfinishedDrafts.length,
        })}
      </h2>
      {queueNeedsRecheck && (
        <Alert
          variant={mutationError?.draftCheck ? "error" : "warning"}
          description={
            mutationError?.draftCheck
              ? checkFailure
              : t("agent.masking-rule-draft.queue.needs-recheck")
          }
          actions={
            <AlertActions>
              <Button
                appearance="outline"
                size="sm"
                className="h-auto min-h-7 min-w-0 max-w-full justify-start gap-1.5 bg-background py-1 text-left whitespace-normal wrap-anywhere hover:bg-control-bg-hover hover:text-control-hover"
                disabled={draftPreparing || processing || !canEdit}
                onClick={async () => {
                  if (draftOperation.current) return;
                  captureQueueEditor();
                  draftOperation.current = true;
                  setDraftPreparing(true);
                  try {
                    await checkQueue(true);
                    setMutationError(undefined);
                  } catch {
                    setMutationError({ draftCheck: true });
                  } finally {
                    draftOperation.current = false;
                    setDraftPreparing(false);
                  }
                }}
              >
                {t("agent.masking-rule-draft.queue.recheck")}
              </Button>
            </AlertActions>
          }
        />
      )}
      <ul className="flex min-w-0 flex-col gap-2">
        {unfinishedDrafts.map((entry) => (
          <li
            key={entry.id}
            className="flex min-w-0 flex-wrap items-center gap-2"
          >
            <div className="flex min-w-0 flex-1 flex-col gap-1">
              <span className="wrap-anywhere text-sm">{entry.draft.title}</span>
              <dl className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-xs text-control-light">
                <dt className="sr-only">
                  {t("agent.masking-rule-draft.scope")}
                </dt>
                <dd className="min-w-0 max-w-full">
                  {entry.draft.scope.kind === "workspace" ? (
                    t("agent.masking-rule-draft.all-databases")
                  ) : entry.draft.scope.kind === "project" ? (
                    <ProjectLabel
                      projectName={entry.draft.scope.project}
                      className="inline-flex min-w-0 max-w-full"
                    />
                  ) : (
                    <DatabaseTargetDisplay
                      target={entry.draft.scope.database}
                      showEngine={false}
                      className="text-xs"
                    />
                  )}
                </dd>
                <dt className="sr-only">
                  {t("settings.sensitive-data.global-rules.algorithm")}
                </dt>
                <dd className="flex min-w-0 items-baseline gap-2 wrap-anywhere">
                  <span aria-hidden="true">&middot;</span>
                  {entry.draft.algorithm?.mask?.case
                    ? formatAlgorithmSummary(entry.draft.algorithm, t)
                    : (semanticTypes.find(
                        (type) => type.id === entry.draft.semanticType
                      )?.title ?? entry.draft.semanticType)}
                </dd>
              </dl>
            </div>
            <Badge
              variant={entry.status === "editing" ? "secondary" : "default"}
            >
              {entry.status === "editing"
                ? t("agent.masking-rule-draft.queue.editing")
                : t("agent.masking-rule-draft.queue.pending")}
            </Badge>
            {entry.status === "pending" && (
              <Button
                appearance="ghost"
                size="sm"
                disabled={
                  draftPreparing || processing || queueNeedsRecheck || !canEdit
                }
                onClick={() => {
                  void reviewQueuedDraft(entry.id);
                }}
              >
                {t("agent.masking-rule-draft.queue.review")}
              </Button>
            )}
          </li>
        ))}
      </ul>
      <Separator />
    </section>
  ) : null;

  return (
    <WorkspacePageLayout>
      <FeatureAttention feature={PlanFeature.FEATURE_DATA_MASKING} />
      <WorkspacePageInfo
        description={
          <>
            {hasSensitiveDataFeature && (
              <>{t("custom-approval.rule.first-match-wins")} </>
            )}
            {t("settings.sensitive-data.global-rules.description")}{" "}
            <LearnMoreLink href="https://docs.bytebase.com/security/data-masking/overview/?source=console" />
          </>
        }
      />

      <div className="flex min-w-0 flex-col gap-4">
        <WorkspacePageToolbar className="flex-wrap gap-y-3">
          <span className="shrink-0 whitespace-nowrap text-sm tabular-nums text-control-light">
            {t("settings.sensitive-data.global-rules.rule-count", {
              count: rules.length,
            })}
          </span>
          <div className="ml-auto flex min-w-0 max-w-full flex-wrap items-center justify-end gap-2">
            <AgentHelpButton
              onClick={() => {
                if (pageState.current.editorState) {
                  editorRef.current?.openHelp();
                } else {
                  openAgentPageHelp({ page: { kind: "global-masking" } });
                }
              }}
            >
              {t("agent.masking.ask-agent-short")}
            </AgentHelpButton>
            <Button
              disabled={!canEdit || !loaded || actionsDisabled}
              onClick={addNewRule}
            >
              <Plus className="size-4" />
              {t("settings.sensitive-data.global-rules.create-rule")}
            </Button>
          </div>
        </WorkspacePageToolbar>

        {!activeEditor && saveErrorAlert}

        {loaded && !hasSemanticTypeRule && (
          <Alert
            variant="info"
            title={t(
              "settings.sensitive-data.global-rules.default-rules-banner.title"
            )}
            description={t(
              "settings.sensitive-data.global-rules.default-rules-banner.description"
            )}
            actions={
              canEdit ? (
                <AlertActions>
                  <Button
                    type="button"
                    appearance="outline"
                    size="sm"
                    className="h-auto min-h-7 min-w-0 max-w-full justify-start py-1 text-left whitespace-normal wrap-anywhere"
                    disabled={actionsDisabled}
                    onClick={() => void addDefaultRules()}
                  >
                    <Plus className="size-3.5 shrink-0" />
                    {t(
                      "settings.sensitive-data.global-rules.default-rules-banner.action"
                    )}
                  </Button>
                </AlertActions>
              ) : undefined
            }
          />
        )}

        {!activeEditor && pendingQueueSection}

        <div className="overflow-x-auto rounded-sm border border-block-border text-sm">
          <div
            style={gridStyle}
            className="grid h-10 items-center border-b border-block-border bg-control-bg/50 text-xs font-medium text-control-light"
          >
            <div className="px-2 text-center">#</div>
            <div className="relative px-3">
              {t("settings.sensitive-data.global-rules.name")}
              <ColumnResizeHandle onMouseDown={(e) => onResizeStart(0, e)} />
            </div>
            <div className="px-3">
              {t("settings.sensitive-data.global-rules.condition")}
            </div>
            <div className="relative px-3">
              {t("settings.sensitive-data.global-rules.algorithm")}
              <ColumnResizeHandle onMouseDown={(e) => onResizeStart(1, e)} />
            </div>
            {canEdit && (
              <div className="px-3 text-right">{t("common.operations")}</div>
            )}
          </div>

          {!loaded ? (
            <TableLoadingSkeleton gridStyle={gridStyle} canEdit={canEdit} />
          ) : rules.length === 0 ? (
            <div className="flex flex-col items-center justify-center gap-3 px-6 py-12 text-center">
              <div className="flex size-10 items-center justify-center rounded-sm bg-control-bg text-control-light">
                <Shield className="size-5" aria-hidden="true" />
              </div>
              <div className="flex max-w-md flex-col gap-1">
                <p className="text-sm font-medium text-main">
                  {t("common.no-data")}
                </p>
                <p className="text-xs text-control-light">
                  {t("settings.sensitive-data.global-rules.description")}
                </p>
              </div>
              {canEdit && (
                <Button
                  size="sm"
                  disabled={actionsDisabled}
                  onClick={addNewRule}
                >
                  <Plus className="size-4" />
                  {t("settings.sensitive-data.global-rules.create-rule")}
                </Button>
              )}
            </div>
          ) : (
            <DndContext
              sensors={sensors}
              collisionDetection={closestCenter}
              onDragStart={handleDragStart}
              onDragEnd={(event) => void handleDragEnd(event)}
              onDragCancel={() => setActiveDragId(null)}
            >
              <SortableContext
                items={rules.map((r) => r.id)}
                strategy={verticalListSortingStrategy}
              >
                {rules.map((rule, index) => (
                  <SortableMaskingRuleRow
                    key={rule.id}
                    rule={rule}
                    index={index}
                    semanticTypes={semanticTypes}
                    canEdit={canEdit}
                    canDrag={canDrag}
                    actionsDisabled={actionsDisabled}
                    gridStyle={gridStyle}
                    onEdit={onEdit}
                    onDelete={onRuleDelete}
                  />
                ))}
              </SortableContext>
              <DragOverlay>
                {activeDragRule ? (
                  <MaskingRuleRowOverlay
                    rule={activeDragRule}
                    index={activeDragIndex}
                    semanticTypes={semanticTypes}
                    canEdit={canEdit}
                    gridStyle={gridStyle}
                  />
                ) : null}
              </DragOverlay>
            </DndContext>
          )}
        </div>
      </div>

      <MaskingRuleEditSheet
        open={activeEditor}
        index={(editorState?.index ?? rules.length) + 1}
        disabled={processing || draftPreparing || !canEdit}
        mode={editorState?.mode ?? "CREATE"}
        factorList={factorList}
        optionConfigMap={factorOptionsMap}
        maskingRule={editorState?.rule}
        initialDraft={editorState?.initialDraft}
        topContent={
          <>
            {pendingQueueSection}
            {activeEditor && saveErrorAlert}
          </>
        }
        editorRef={editorRef}
        onCancel={onCancel}
        onConfirm={onConfirm}
        onDirtyChange={setDraftDirty}
      />
    </WorkspacePageLayout>
  );
}
