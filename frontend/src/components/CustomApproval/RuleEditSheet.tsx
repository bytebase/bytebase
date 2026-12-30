import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { cloneDeep, isEqual } from "lodash-es";
import { useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { v4 as uuidv4 } from "uuid";
import { ExprEditor } from "@/components/ExprEditor";
import { usePermissionCheck } from "@/components/PermissionGuard";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  FormError,
  FormField,
  FormFieldGroup,
  FormLabel,
} from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { useUnsavedChangesGuard } from "@/hooks/useUnsavedChangesGuard";
import { useAgentDiagnosticHelpAvailable } from "@/modules/agent/components/AgentDiagnosticHelpButton";
import { AgentHelpButton } from "@/modules/agent/components/AgentHelpButton";
import {
  approvalRuleBaselineHash,
  registerApprovalRuleEditor,
} from "@/modules/agent/logic/approvalPageContext";
import {
  APPROVAL_REVIEWER_PERMISSIONS,
  canStartApprovalReviewerHelp,
  startApprovalReviewerHelp,
} from "@/modules/agent/logic/approvalReviewerHelp";
import {
  createApprovalDraftCELConverters,
  resolveSavedApprovalCondition,
} from "@/modules/agent/logic/approvalRuleCEL";
import {
  type ApprovalRuleDraft,
  assertApprovalRuleDraftContext,
  canonicalApprovalRuleDraftBaseline,
} from "@/modules/agent/logic/approvalRuleDraft";
import {
  type ApprovalRuleDraftEditorSnapshot,
  type ApprovalRuleDraftOrigin,
  registerApprovalRuleDraftEditor,
} from "@/modules/agent/logic/approvalRuleDraftTarget";
import {
  canStartApprovalRuleHelp,
  startApprovalRuleHelp,
} from "@/modules/agent/logic/approvalRuleHelp";
import { DraftHandoffBlockedError } from "@/modules/agent/logic/draftHandoffError";
import { useAgentStore } from "@/modules/agent/store/agent";
import type { ConditionGroupExpr } from "@/modules/cel";
import {
  buildCELExpr,
  emptySimpleExpr,
  isRawStringExpr,
  validateSimpleExpr,
  wrapAsGroup,
} from "@/modules/cel";
import { useAppStore } from "@/stores/app";
import { useWorkspaceApprovalSettingStore } from "@/stores/workspaceApprovalSetting";
import type { LocalApprovalRule } from "@/types";
import { ApprovalFlowSchema } from "@/types/proto-es/v1/issue_service_pb";
import type { WorkspaceApprovalSetting_Rule_Source } from "@/types/proto-es/v1/setting_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import {
  batchConvertCELStringToParsedExpr,
  batchConvertParsedExprToCELString,
} from "@/utils";
import { ApprovalStepsTable } from "./ApprovalStepsTable";
import { ApprovalDraftSaveError } from "./approvalDraftSave";
import {
  type ApprovalRuleTemplate,
  approvalRuleTemplates,
  approvalSourceText,
  filterTemplatesBySource,
  getApprovalFactorList,
  getApprovalOptionConfigMap,
  isApprovalFlowValid,
} from "./utils";

export interface AgentApprovalRuleSave {
  draft: ApprovalRuleDraft;
  origin: ApprovalRuleDraftOrigin;
  isCurrent: () => boolean;
  noApprovalRequired: boolean;
}

interface RuleEditSheetProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  mode: "create" | "edit";
  source: WorkspaceApprovalSetting_Rule_Source;
  rule?: LocalApprovalRule;
  isFallback?: boolean;
  allowAdmin: boolean;
  hasFeature: boolean;
  onShowFeatureModal: () => void;
  initialAgentDraft?: {
    draft: ApprovalRuleDraft;
    origin: ApprovalRuleDraftOrigin;
  };
  onSave: (
    rule: Omit<LocalApprovalRule, "uid"> & { uid?: string },
    agentSave?: AgentApprovalRuleSave
  ) => void | Promise<void>;
}

const emptyFields = () => ({
  title: "",
  description: "",
  conditionExpr: wrapAsGroup(emptySimpleExpr()),
  flow: { roles: [] as string[] },
  noApprovalRequired: false,
});
type RuleFields = ReturnType<typeof emptyFields>;

function captureSavedRule(rule: LocalApprovalRule) {
  const localRules = useWorkspaceApprovalSettingStore.getState().config.rules;
  const setting =
    useAppStore.getState().settingsByName["settings/WORKSPACE_APPROVAL"];
  const value = setting?.value?.value;
  const index = localRules.findIndex((item) => item.uid === rule.uid);
  if (
    index < 0 ||
    value?.case !== "workspaceApproval" ||
    value.value.rules.length !== localRules.length ||
    !localRules.every((local, position) => {
      const saved = value.value.rules[position];
      return (
        saved.source === local.source &&
        (saved.condition?.expression ?? "") === local.condition &&
        (saved.template?.title ?? "") === local.title &&
        (saved.template?.description ?? "") === local.description &&
        isEqual(saved.template?.flow?.roles ?? [], local.flow.roles)
      );
    }) ||
    !isEqual(localRules[index], rule)
  )
    return undefined;
  try {
    return {
      index,
      baselineHash: approvalRuleBaselineHash(
        canonicalApprovalRuleDraftBaseline(setting)
      ),
    };
  } catch {
    return undefined;
  }
}

export function RuleEditSheet({
  open,
  onOpenChange,
  mode,
  source,
  rule,
  isFallback,
  allowAdmin,
  hasFeature,
  onShowFeatureModal,
  initialAgentDraft,
  onSave,
}: RuleEditSheetProps) {
  const { t } = useTranslation();
  const [fields, setFields] = useState(emptyFields);
  const { title, description, conditionExpr, flow, noApprovalRequired } =
    fields;
  const fieldsRef = useRef(fields);
  const baseline = useRef(fields);
  useUnsavedChangesGuard(
    open && allowAdmin && !isEqual(fields, baseline.current)
  );
  const revision = useRef(0);
  const mounted = useRef(false);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  const [saving, setSaving] = useState(false);
  const savingRef = useRef(false);
  const [conditionLoading, setConditionLoading] = useState(false);
  const conditionLoadingRef = useRef(false);
  const [conditionReady, setConditionReady] = useState(true);
  const conditionReadyRef = useRef(true);
  const savedRule =
    useRef<ApprovalRuleDraftEditorSnapshot["savedRule"]>(undefined);
  const [saveError, setSaveError] = useState<{
    message: string;
    variant: "warning" | "error";
  }>();
  const appliedDraft = useRef<typeof initialAgentDraft>(undefined);
  const [helpChatId, setHelpChatId] = useState<string>();
  const helpChat = useRef<string | undefined>(undefined);
  const userName = useAppStore((state) => state.currentUser?.name);
  const workspaceName = useAppStore((state) => state.workspaceResourceName());
  const [canReadReviewers] = usePermissionCheck(APPROVAL_REVIEWER_PERMISSIONS);
  const agentAvailable = useAgentDiagnosticHelpAvailable();
  const canStartHelp = useAgentStore((state) =>
    Boolean(
      userName &&
        workspaceName &&
        canStartApprovalRuleHelp(
          { userName, workspaceName },
          appliedDraft.current?.origin.chatId ?? helpChatId,
          state
        )
    )
  );
  const editorScope = useRef<
    | {
        userName: string;
        workspaceName: string;
        sessionId: string;
        invalid: boolean;
      }
    | undefined
  >(undefined);
  const currentProps = useRef({
    open,
    mode,
    source,
    allowAdmin,
    hasFeature,
    ruleUid: rule?.uid,
  });
  if (
    currentProps.current.mode !== mode ||
    currentProps.current.source !== source ||
    currentProps.current.ruleUid !== rule?.uid
  )
    revision.current++;
  currentProps.current = {
    open,
    mode,
    source,
    allowAdmin,
    hasFeature,
    ruleUid: rule?.uid,
  };
  const updateFields = (updates: Partial<RuleFields>) => {
    const next = { ...fieldsRef.current, ...updates };
    fieldsRef.current = next;
    revision.current++;
    setFields(next);
    setSaveError(undefined);
  };
  const isOwnerCurrent = () => {
    const owner = editorScope.current;
    if (!mounted.current || !owner || !currentProps.current.open) return false;
    const state = useAppStore.getState();
    if (
      state.currentUser?.name !== owner.userName ||
      state.workspaceResourceName() !== owner.workspaceName
    )
      owner.invalid = true;
    return !owner.invalid;
  };
  const getSnapshot = (): ApprovalRuleDraftEditorSnapshot | undefined => {
    if (!isOwnerCurrent()) return undefined;
    const current = fieldsRef.current;
    const props = currentProps.current;
    const value = {
      mode: props.mode,
      source: props.source,
      title: current.title,
      description: current.description,
      condition: current.conditionExpr,
      conditionComplete: validateSimpleExpr(current.conditionExpr) === true,
      roles: current.flow.roles,
      noApprovalRequired: current.noApprovalRequired,
      ...(props.mode === "edit" && savedRule.current
        ? { savedRule: { ...savedRule.current } }
        : {}),
    };
    const chatId = appliedDraft.current?.origin.chatId ?? helpChat.current;
    const { savedRule: _savedRule, ...revisionFields } = value;
    return {
      ...value,
      sessionId: editorScope.current!.sessionId,
      revision: `${revision.current}:${JSON.stringify(revisionFields)}`,
      ...(chatId === undefined ? {} : { chatId }),
    };
  };

  const templates = useMemo(
    () => filterTemplatesBySource(approvalRuleTemplates, source),
    [source]
  );

  const factorList = useMemo(() => getApprovalFactorList(source), [source]);
  const optionConfigMap = useMemo(
    () => getApprovalOptionConfigMap(source),
    [source]
  );

  const [titleTouched, setTitleTouched] = useState(false);
  const titleError = allowAdmin && titleTouched && !title.trim();
  const allowSave =
    conditionReady &&
    !conditionLoading &&
    title.trim() !== "" &&
    validateSimpleExpr(conditionExpr) === true &&
    isApprovalFlowValid(flow.roles, noApprovalRequired);

  useEffect(() => {
    setTitleTouched(false);
    helpChat.current = undefined;
    setHelpChatId(undefined);
    savedRule.current = undefined;
    conditionLoadingRef.current = false;
    setConditionLoading(false);
    conditionReadyRef.current = mode === "create";
    setConditionReady(mode === "create");
    if (!open) {
      editorScope.current = undefined;
      appliedDraft.current = undefined;
      return;
    }
    editorScope.current =
      userName && workspaceName
        ? { userName, workspaceName, sessionId: uuidv4(), invalid: false }
        : undefined;
    appliedDraft.current = undefined;
    updateFields(emptyFields());
    baseline.current = fieldsRef.current;
    if (mode === "create" && initialAgentDraft) {
      const { draft, origin } = initialAgentDraft;
      try {
        assertApprovalRuleDraftContext(origin);
        if (draft.source === source && allowAdmin && hasFeature) {
          appliedDraft.current = initialAgentDraft;
          updateFields({
            title: draft.title,
            description: draft.description,
            conditionExpr: cloneDeep(draft.conditionExpr),
            flow: { roles: [...draft.roles] },
            noApprovalRequired: draft.noApprovalRequired,
          });
        }
      } catch {
        setSaveError({
          message: t("custom-approval.agent-draft.save-failed"),
          variant: "error",
        });
      }
      return;
    }
    if (mode === "edit" && rule) {
      savedRule.current = captureSavedRule(rule);
      updateFields({
        title: rule.title || "",
        description: rule.description || "",
        flow: cloneDeep({ roles: [...rule.flow.roles] }),
        noApprovalRequired: rule.flow.roles.length === 0,
      });
      baseline.current = fieldsRef.current;
      const sessionId = editorScope.current?.sessionId;
      if (!rule.condition) {
        conditionReadyRef.current = true;
        setConditionReady(true);
      } else {
        conditionLoadingRef.current = true;
        setConditionLoading(true);
        batchConvertCELStringToParsedExpr([rule.condition])
          .then(async (parsedExprs) => {
            const celExpr = parsedExprs[0];
            if (
              isOwnerCurrent() &&
              editorScope.current?.sessionId === sessionId
            ) {
              if (!celExpr)
                throw new Error("The approval condition is unavailable.");
              const conditionExpr = await resolveSavedApprovalCondition(
                rule.condition,
                celExpr,
                source
              );
              if (
                !isOwnerCurrent() ||
                editorScope.current?.sessionId !== sessionId
              )
                return;
              updateFields({ conditionExpr });
              baseline.current = { ...baseline.current, conditionExpr };
              conditionReadyRef.current = true;
              setConditionReady(true);
            }
          })
          .catch(() => {
            if (
              isOwnerCurrent() &&
              editorScope.current?.sessionId === sessionId
            )
              setSaveError({
                message: t("custom-approval.agent-draft.save-failed"),
                variant: "error",
              });
          })
          .finally(() => {
            if (
              isOwnerCurrent() &&
              editorScope.current?.sessionId === sessionId
            ) {
              conditionLoadingRef.current = false;
              setConditionLoading(false);
            }
          });
      }
    }
  }, [open, mode, source, rule?.uid]);

  useEffect(() => {
    if (!open || !userName || !workspaceName || !isOwnerCurrent()) return;
    const scope = { userName, workspaceName };
    const unregisterContext = registerApprovalRuleEditor(scope, () => {
      const value = getSnapshot();
      if (!value) return undefined;
      const {
        sessionId: _sessionId,
        revision: _revision,
        chatId: _chatId,
        ...fields
      } = value;
      return fields;
    });
    const unregisterTarget = registerApprovalRuleDraftEditor(scope, {
      getSnapshot,
      apply: (draft, expected, origin) => {
        assertApprovalRuleDraftContext(origin);
        const current = getSnapshot();
        const props = currentProps.current;
        if (
          !current ||
          !props.allowAdmin ||
          !props.hasFeature ||
          savingRef.current
        )
          throw new Error("The approval rule editor is unavailable or busy.");
        if (
          !isEqual(current, expected) ||
          (current.mode === "edit"
            ? !current.savedRule ||
              draft.ruleIndex !== current.savedRule.index ||
              approvalRuleBaselineHash(draft.baseline) !==
                current.savedRule.baselineHash
            : draft.ruleIndex !== undefined) ||
          conditionLoadingRef.current ||
          !conditionReadyRef.current ||
          current.source !== draft.source ||
          (current.chatId && current.chatId !== origin.chatId)
        )
          throw new DraftHandoffBlockedError(
            "The approval rule editor changed."
          );
        appliedDraft.current = { draft, origin };
        updateFields({
          title: draft.title,
          description: draft.description,
          conditionExpr: cloneDeep(draft.conditionExpr),
          flow: { roles: [...draft.roles] },
          noApprovalRequired: draft.noApprovalRequired,
        });
      },
    });
    return () => {
      unregisterContext();
      unregisterTarget();
    };
  }, [open, userName, workspaceName]);

  const applyTemplate = (template: ApprovalRuleTemplate) => {
    updateFields({
      title: template.title(),
      conditionExpr: cloneDeep(template.expr),
      flow: { roles: [...template.roles] },
      noApprovalRequired: false,
    });
  };

  const handleNoApprovalRequiredChange = (value: boolean) => {
    updateFields({
      noApprovalRequired: value,
      ...(value ? { flow: { roles: [] } } : {}),
    });
  };

  const handleAgentHelp = () => {
    const expected = getSnapshot();
    if (!expected || !userName || !workspaceName) return;
    let chatId = expected.chatId;
    const isCurrent = () => {
      const current = getSnapshot();
      return Boolean(
        current &&
          current.mode === expected.mode &&
          (current.mode !== "edit" || Boolean(current.savedRule)) &&
          current.sessionId === expected.sessionId &&
          current.source === expected.source &&
          current.revision === expected.revision &&
          current.chatId === chatId &&
          currentProps.current.allowAdmin &&
          currentProps.current.hasFeature &&
          !savingRef.current &&
          !conditionLoadingRef.current &&
          conditionReadyRef.current
      );
    };
    const started = startApprovalRuleHelp({
      context: { userName, workspaceName },
      editor: expected,
      prompt:
        expected.mode === "create" && isEqual(fieldsRef.current, emptyFields())
          ? t("custom-approval.agent-draft.help-prompt", {
              source: approvalSourceText(expected.source),
            })
          : t("custom-approval.agent-draft.refine-prompt", {
              source: approvalSourceText(expected.source),
            }),
      isCurrent,
      bindChat: (id) => {
        if (!isCurrent() || (chatId && chatId !== id)) return false;
        helpChat.current = id;
        chatId = id;
        setHelpChatId(id);
        return true;
      },
    });
    if (!started)
      setSaveError({
        message: t("custom-approval.agent-draft.help-unavailable"),
        variant: "error",
      });
  };

  const handleReviewerPreview = () => {
    const current = fieldsRef.current;
    if (
      !isOwnerCurrent() ||
      !userName ||
      !workspaceName ||
      !currentProps.current.hasFeature ||
      savingRef.current ||
      current.noApprovalRequired ||
      !isApprovalFlowValid(current.flow.roles, false)
    )
      return;
    const context = { userName, workspaceName };
    if (!canStartApprovalReviewerHelp(context)) return;
    setSaveError(
      startApprovalReviewerHelp(
        context,
        t("custom-approval.reviewers.help-prompt"),
        {
          source: currentProps.current.source,
          title: current.title,
          roles: [...current.flow.roles],
        }
      )
        ? undefined
        : {
            message: t("custom-approval.reviewers.help-unavailable"),
            variant: "error",
          }
    );
  };

  const ownerChangedWarning = {
    message: t("custom-approval.editor-owner-changed"),
    variant: "warning",
  } as const;
  const visibleSaveError =
    !open || !saveError
      ? undefined
      : isOwnerCurrent()
        ? saveError
        : ownerChangedWarning;
  const saveErrorRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (saveError && visibleSaveError?.message)
      saveErrorRef.current?.scrollIntoView?.({ block: "nearest" });
  }, [saveError, visibleSaveError?.message]);

  const handleSave = async () => {
    if (!hasFeature) {
      onShowFeatureModal();
      return;
    }

    if (!allowSave || !allowAdmin || savingRef.current) {
      return;
    }
    const expected = getSnapshot();
    if (!expected) return setSaveError(ownerChangedWarning);
    const agentDraft = appliedDraft.current;
    const isCurrent = () =>
      isOwnerCurrent() &&
      isEqual(getSnapshot(), expected) &&
      appliedDraft.current === agentDraft &&
      currentProps.current.allowAdmin &&
      currentProps.current.hasFeature;
    savingRef.current = true;
    setSaving(true);
    setSaveError(undefined);
    try {
      const checkAgentOwner = () => {
        if (!agentDraft) return;
        assertApprovalRuleDraftContext(agentDraft.origin);
        const state = useAppStore.getState();
        if (
          !isCurrent() ||
          !state.hasWorkspacePermission("bb.settings.get") ||
          !state.hasWorkspacePermission("bb.settings.set") ||
          !state.hasFeature(PlanFeature.FEATURE_APPROVAL_WORKFLOW)
        )
          throw new Error("The approval rule editor changed.");
      };
      const converters = agentDraft
        ? createApprovalDraftCELConverters(checkAgentOwner)
        : undefined;
      checkAgentOwner();
      const celexpr = await buildCELExpr(conditionExpr, converters?.parse);
      checkAgentOwner();
      if (!celexpr?.exprKind.case)
        throw new Error("The approval rule condition could not be parsed.");
      // Macro-expanded ASTs cannot always be deparsed back to saved raw CEL.
      const rawCondition =
        mode === "edit" &&
        conditionExpr.args.length === 1 &&
        isRawStringExpr(conditionExpr.args[0])
          ? conditionExpr.args[0].content
          : undefined;
      const expressions =
        rawCondition !== undefined
          ? [rawCondition]
          : converters
            ? await converters.deparse([celexpr])
            : await batchConvertParsedExprToCELString([celexpr]);
      checkAgentOwner();
      if (!isCurrent()) throw new Error("The approval rule editor changed.");
      if (expressions.length !== 1 || !expressions[0]?.trim())
        throw new Error("The approval rule condition could not be converted.");
      const ruleData: Omit<LocalApprovalRule, "uid"> & { uid?: string } = {
        title,
        description,
        condition: expressions[0],
        conditionExpr: cloneDeep(conditionExpr),
        flow: create(ApprovalFlowSchema, { roles: [...flow.roles] }),
        source,
      };
      if (rule) ruleData.uid = rule.uid;
      await onSave(
        ruleData,
        agentDraft
          ? { ...agentDraft, isCurrent, noApprovalRequired }
          : undefined
      );
    } catch (error) {
      if (
        !mounted.current ||
        !currentProps.current.open ||
        editorScope.current?.sessionId !== expected.sessionId
      )
        return;
      if (!isOwnerCurrent()) return setSaveError(ownerChangedWarning);
      // Only validation feedback belongs to the submitted revision.
      if (
        error instanceof ConnectError &&
        (error.code === Code.InvalidArgument ||
          error.code === Code.FailedPrecondition) &&
        getSnapshot()?.revision !== expected.revision
      )
        return;
      const reason =
        error instanceof ApprovalDraftSaveError ? error.reason : undefined;
      const detail =
        !agentDraft && error instanceof ConnectError && error.rawMessage.trim();
      setSaveError({
        message:
          reason === "changed"
            ? t("custom-approval.agent-draft.changed")
            : reason === "uncertain"
              ? t("custom-approval.agent-draft.uncertain")
              : detail || t("custom-approval.agent-draft.save-failed"),
        variant: reason === "uncertain" ? "warning" : "error",
      });
    } finally {
      savingRef.current = false;
      setSaving(false);
    }
  };

  return (
    <Sheet
      open={open}
      onOpenChange={(next) => {
        if (!savingRef.current) onOpenChange(next);
      }}
    >
      <SheetContent width="wide">
        <SheetHeader
          className="items-center"
          actions={
            allowAdmin &&
            hasFeature &&
            agentAvailable &&
            useAppStore.getState().hasWorkspacePermission("bb.settings.get") &&
            useAppStore.getState().hasWorkspacePermission("bb.settings.set") ? (
              <AgentHelpButton
                appearance="outline"
                size="sm"
                className="text-accent"
                disabled={
                  saving ||
                  conditionLoading ||
                  !conditionReady ||
                  (mode === "edit" && !savedRule.current) ||
                  !canStartHelp ||
                  !isOwnerCurrent()
                }
                onClick={handleAgentHelp}
              >
                {mode === "create" && isEqual(fields, emptyFields())
                  ? t("custom-approval.agent-draft.draft-with-agent")
                  : t("custom-approval.agent-draft.refine-with-agent")}
              </AgentHelpButton>
            ) : undefined
          }
        >
          <SheetTitle>{t("custom-approval.rule.self")}</SheetTitle>
        </SheetHeader>

        <SheetBody inert={saving} className="gap-4">
          {visibleSaveError && (
            <Alert
              ref={saveErrorRef}
              variant={visibleSaveError.variant}
              description={visibleSaveError.message}
            />
          )}
          {/* Fallback hint */}
          {isFallback && (
            <Alert
              variant="warning"
              description={t(
                "custom-approval.approval-flow.fallback-rules-hint"
              )}
            />
          )}

          <FormFieldGroup>
            {/* Template presets (create mode only) */}
            {mode === "create" && (
              <FormField
                title={t(
                  "custom-approval.approval-flow.template.presets-title"
                )}
              >
                <div className="flex flex-wrap gap-2">
                  {templates.map((template, index) => (
                    <Button
                      key={index}
                      appearance="outline"
                      size="sm"
                      disabled={!allowAdmin}
                      title={template.description()}
                      onClick={() => applyTemplate(template)}
                    >
                      {template.title()}
                    </Button>
                  ))}
                </div>
              </FormField>
            )}

            {/* Title field */}
            <FormField>
              <FormLabel htmlFor="approval-rule-title">
                {t("common.title")}
                {allowAdmin && (
                  <span aria-hidden="true" className="ml-0.5 text-error">
                    *
                  </span>
                )}
              </FormLabel>
              <Input
                id="approval-rule-title"
                value={title}
                readOnly={!allowAdmin}
                required={allowAdmin}
                aria-invalid={titleError || undefined}
                aria-describedby={
                  titleError ? "approval-rule-title-error" : undefined
                }
                onBlur={() => setTitleTouched(true)}
                onChange={(e) => updateFields({ title: e.target.value })}
              />
              {titleError && (
                <FormError id="approval-rule-title-error">
                  {t("custom-approval.title-required")}
                </FormError>
              )}
            </FormField>

            {/* Description field */}
            <FormField>
              <FormLabel htmlFor="approval-rule-description">
                {t("common.description")}
              </FormLabel>
              <Textarea
                id="approval-rule-description"
                value={description}
                readOnly={!allowAdmin}
                onChange={(e) => updateFields({ description: e.target.value })}
              />
            </FormField>

            {/* Condition editor */}
            <FormField
              title={
                <>
                  {t("cel.condition.self")}{" "}
                  <span className="text-error">*</span>
                </>
              }
              description={t("cel.condition.description-tips")}
              className="flex-1"
            >
              <ExprEditor
                expr={conditionExpr}
                readonly={!allowAdmin || conditionLoading}
                factorList={factorList}
                optionConfigMap={optionConfigMap}
                onUpdate={(conditionExpr: ConditionGroupExpr) => {
                  conditionReadyRef.current = true;
                  setConditionReady(true);
                  updateFields({ conditionExpr });
                }}
              />
            </FormField>

            {/* Approval flow section */}
            <FormField
              title={
                <div className="flex items-center justify-between gap-x-4">
                  <span>
                    {t("custom-approval.approval-flow.node.nodes")}
                    {!noApprovalRequired && (
                      <span className="text-error"> *</span>
                    )}
                  </span>
                  <div className="flex text-sm font-normal text-control-placeholder">
                    <Switch
                      label={t("custom-approval.approval-flow.skip")}
                      checked={noApprovalRequired}
                      onCheckedChange={handleNoApprovalRequiredChange}
                      disabled={!allowAdmin}
                    />
                  </div>
                </div>
              }
              description={
                !noApprovalRequired
                  ? t("custom-approval.approval-flow.node.description")
                  : undefined
              }
            >
              {!noApprovalRequired && (
                <ApprovalStepsTable
                  roles={flow.roles}
                  editable={allowAdmin}
                  allowAdmin={allowAdmin}
                  actions={
                    hasFeature && canReadReviewers && agentAvailable ? (
                      <AgentHelpButton
                        appearance="outline"
                        size="md"
                        disabled={
                          saving ||
                          !isOwnerCurrent() ||
                          !isApprovalFlowValid(flow.roles, false)
                        }
                        onClick={handleReviewerPreview}
                      >
                        {t("custom-approval.reviewers.ask-agent")}
                      </AgentHelpButton>
                    ) : undefined
                  }
                  onRolesChange={(newRoles) =>
                    updateFields({ flow: { roles: newRoles } })
                  }
                />
              )}
            </FormField>
          </FormFieldGroup>
        </SheetBody>

        <SheetFooter data-slot="sheet-footer">
          <Button
            appearance="outline"
            disabled={saving}
            onClick={() => onOpenChange(false)}
          >
            {t("common.cancel")}
          </Button>
          {allowAdmin && (
            <Button disabled={!allowSave || saving} onClick={handleSave}>
              {saving
                ? t("custom-approval.agent-draft.saving")
                : mode === "create"
                  ? t("common.create")
                  : t("common.update")}
            </Button>
          )}
        </SheetFooter>
      </SheetContent>
    </Sheet>
  );
}
