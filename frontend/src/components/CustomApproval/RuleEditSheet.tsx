import { create } from "@bufbuild/protobuf";
import { cloneDeep, isEqual } from "lodash-es";
import { useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { v4 as uuidv4 } from "uuid";
import { ExprEditor } from "@/components/ExprEditor";
import { usePermissionCheck } from "@/components/PermissionGuard";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { FormField, FormFieldGroup, FormTitle } from "@/components/ui/form";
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
import { useAgentDiagnosticHelpAvailable } from "@/modules/agent/components/AgentDiagnosticHelpButton";
import { AgentHelpButton } from "@/modules/agent/components/AgentHelpButton";
import { registerApprovalRuleEditor } from "@/modules/agent/logic/approvalPageContext";
import {
  APPROVAL_REVIEWER_PERMISSIONS,
  canStartApprovalReviewerHelp,
  startApprovalReviewerHelp,
} from "@/modules/agent/logic/approvalReviewerHelp";
import {
  type ApprovalRuleDraft,
  assertApprovalRuleDraftContext,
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
  resolveCELExpr,
  validateSimpleExpr,
  wrapAsGroup,
} from "@/modules/cel";
import { useAppStore } from "@/stores/app";
import type { LocalApprovalRule } from "@/types";
import { ApprovalFlowSchema } from "@/types/proto-es/v1/issue_service_pb";
import type { WorkspaceApprovalSetting_Rule_Source } from "@/types/proto-es/v1/setting_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import {
  batchConvertCELStringToParsedExpr,
  batchConvertParsedExprToCELString,
} from "@/utils";
import { ApprovalStepsTable } from "./ApprovalStepsTable";
import {
  ApprovalDraftSaveError,
  createApprovalDraftCELConverters,
} from "./approvalDraftSave";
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
  const currentProps = useRef({ open, mode, source, allowAdmin, hasFeature });
  if (
    currentProps.current.mode !== mode ||
    currentProps.current.source !== source
  )
    revision.current++;
  currentProps.current = { open, mode, source, allowAdmin, hasFeature };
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
    };
    const chatId = appliedDraft.current?.origin.chatId ?? helpChat.current;
    return {
      ...value,
      sessionId: editorScope.current!.sessionId,
      revision: `${revision.current}:${JSON.stringify(value)}`,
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

  const allowSave =
    title.trim() !== "" &&
    validateSimpleExpr(conditionExpr) === true &&
    isApprovalFlowValid(flow.roles, noApprovalRequired);

  useEffect(() => {
    helpChat.current = undefined;
    setHelpChatId(undefined);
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
      updateFields({
        title: rule.title || "",
        description: rule.description || "",
        flow: cloneDeep({ roles: [...rule.flow.roles] }),
        noApprovalRequired: rule.flow.roles.length === 0,
      });
      const sessionId = editorScope.current?.sessionId;
      if (rule.condition) {
        batchConvertCELStringToParsedExpr([rule.condition]).then(
          (parsedExprs) => {
            const celExpr = parsedExprs[0];
            if (
              celExpr &&
              isOwnerCurrent() &&
              editorScope.current?.sessionId === sessionId
            ) {
              updateFields({
                conditionExpr: wrapAsGroup(resolveCELExpr(celExpr)),
              });
            }
          }
        );
      }
    }
  }, [open, mode, rule]);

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
          current.mode !== "create" ||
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
          current.mode === "create" &&
          current.sessionId === expected.sessionId &&
          current.source === expected.source &&
          current.revision === expected.revision &&
          current.chatId === chatId &&
          currentProps.current.allowAdmin &&
          currentProps.current.hasFeature &&
          !savingRef.current
      );
    };
    const started = startApprovalRuleHelp({
      context: { userName, workspaceName },
      editor: expected,
      prompt: isEqual(fieldsRef.current, emptyFields())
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
        : t("custom-approval.reviewers.help-unavailable")
    );
  };

  const handleSave = async () => {
    if (!hasFeature) {
      onShowFeatureModal();
      return;
    }

    if (!allowSave || !allowAdmin || savingRef.current) {
      return;
    }
    const expected = getSnapshot();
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
          !state.hasInstanceFeature(PlanFeature.FEATURE_APPROVAL_WORKFLOW)
        )
          throw new Error("The approval rule editor changed.");
      };
      const converters = agentDraft
        ? createApprovalDraftCELConverters(checkAgentOwner)
        : undefined;
      checkAgentOwner();
      const celexpr = await buildCELExpr(conditionExpr, converters?.parse);
      checkAgentOwner();
      if (!celexpr) return;
      const expressions = converters
        ? await converters.deparse([celexpr])
        : await batchConvertParsedExprToCELString([celexpr]);
      checkAgentOwner();
      if (!isCurrent()) throw new Error("The approval rule editor changed.");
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
      const reason =
        error instanceof ApprovalDraftSaveError ? error.reason : undefined;
      setSaveError({
        message:
          reason === "changed"
            ? t("custom-approval.agent-draft.changed")
            : reason === "uncertain"
              ? t("custom-approval.agent-draft.uncertain")
              : t("custom-approval.agent-draft.save-failed"),
        variant: reason === "uncertain" ? "warning" : "error",
      });
    } finally {
      savingRef.current = false;
      setSaving(false);
    }
  };

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent width="wide">
        <SheetHeader
          className="items-center"
          actions={
            mode === "create" && allowAdmin && hasFeature ? (
              <AgentHelpButton
                appearance="outline"
                size="sm"
                className="text-accent"
                disabled={saving || !canStartHelp || !isOwnerCurrent()}
                onClick={handleAgentHelp}
              >
                {isEqual(fields, emptyFields())
                  ? t("custom-approval.agent-draft.draft-with-agent")
                  : t("custom-approval.agent-draft.refine-with-agent")}
              </AgentHelpButton>
            ) : undefined
          }
        >
          <SheetTitle>{t("custom-approval.rule.self")}</SheetTitle>
        </SheetHeader>

        <SheetBody>
          {saveError && (
            <Alert
              variant={saveError.variant}
              description={saveError.message}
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
              <FormTitle id="approval-rule-title-title">
                {t("common.title")} <span className="text-error">*</span>
              </FormTitle>
              <Input
                id="approval-rule-title"
                aria-labelledby="approval-rule-title-title"
                value={title}
                placeholder={t("common.title")}
                disabled={!allowAdmin}
                onChange={(e) => updateFields({ title: e.target.value })}
              />
            </FormField>

            {/* Description field */}
            <FormField>
              <FormTitle id="approval-rule-description-title">
                {t("common.description")}
              </FormTitle>
              <Textarea
                id="approval-rule-description"
                aria-labelledby="approval-rule-description-title"
                value={description}
                placeholder={t("common.description")}
                disabled={!allowAdmin}
                rows={2}
                className="min-h-0 resize-none"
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
                readonly={!allowAdmin}
                factorList={factorList}
                optionConfigMap={optionConfigMap}
                onUpdate={(conditionExpr: ConditionGroupExpr) =>
                  updateFields({ conditionExpr })
                }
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
                  <div className="flex items-center gap-x-2">
                    <Switch
                      checked={noApprovalRequired}
                      onCheckedChange={handleNoApprovalRequiredChange}
                      disabled={!allowAdmin}
                    />
                    <span className="text-sm font-normal text-control-placeholder">
                      {t("custom-approval.approval-flow.skip")}
                    </span>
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
          <Button appearance="outline" onClick={() => onOpenChange(false)}>
            {t("common.cancel")}
          </Button>
          <Button
            disabled={!allowSave || !allowAdmin || saving}
            onClick={handleSave}
          >
            {saving
              ? t("custom-approval.agent-draft.saving")
              : mode === "create"
                ? t("common.create")
                : t("common.update")}
          </Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  );
}
