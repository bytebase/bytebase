import { Code, ConnectError } from "@connectrpc/connect";
import { isEqual } from "lodash-es";
import { Plus } from "lucide-react";
import { useCallback, useState } from "react";
import { flushSync } from "react-dom";
import { useTranslation } from "react-i18next";
import { router } from "@/app/router";
import {
  WORKSPACE_ROUTE_SQL_REVIEW,
  WORKSPACE_ROUTE_SQL_REVIEW_DETAIL,
} from "@/app/router/handles";
import { ResourceIdField } from "@/components/ResourceIdField";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@/components/ui/dialog";
import { FormField, FormFieldGroup } from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { StepIndicator } from "@/components/ui/step-indicator";
import { StickyActionFooter } from "@/components/ui/sticky-action-footer";
import { useUnsavedChangesGuard } from "@/hooks/useUnsavedChangesGuard";
import {
  getRuleKey,
  getRuleMapValidationErrorTitle,
  getTemplateId,
} from "@/lib/sql-review/utils";
import { pushNotification } from "@/stores";
import {
  getReviewConfigId,
  reviewConfigNamePrefix,
} from "@/stores/modules/v1/common";
import { useSQLReviewStore } from "@/stores/sqlReview";
import type {
  RuleTemplateV2,
  SQLReviewPolicy,
  SQLReviewPolicyTemplateV2,
} from "@/types";
import {
  TEMPLATE_LIST_V2 as builtInTemplateList,
  convertRuleMapToPolicyRuleList,
  getRuleMapByEngine,
  isBuiltinRule,
  validateRuleMapByEngine,
  withBuiltinRules,
} from "@/types";
import type { Engine } from "@/types/proto-es/v1/common_pb";
import type { SQLReviewRule_Type } from "@/types/proto-es/v1/review_config_service_pb";
import { hasWorkspacePermissionV2, sqlReviewPolicySlug } from "@/utils";
import { RulesSelectPanel } from "./Panels";
import { RuleTableWithFilter } from "./RuleTable";
import { TabsByEngine } from "./TabsByEngine";
import { TemplateSelector } from "./TemplateSelector";

export interface ReviewCreationProps {
  policy?: SQLReviewPolicy;
  name?: string;
  selectedResources?: string[];
  selectedRuleList?: RuleTemplateV2[];
  onCancel?: () => void;
}

const STEP_BASIC_INFO = 0;
const STEP_CONFIGURE_RULES = 1;

function getInitialRuleList({
  policy,
  selectedRuleList,
}: {
  policy?: SQLReviewPolicy;
  selectedRuleList: RuleTemplateV2[];
}) {
  if (policy || selectedRuleList.length > 0) {
    return selectedRuleList;
  }
  return builtInTemplateList[0]?.ruleList ?? [];
}

export function ReviewCreation({
  policy,
  name: initialName,
  selectedResources = [],
  selectedRuleList = [],
  onCancel,
}: ReviewCreationProps) {
  const { t } = useTranslation();
  const store = useSQLReviewStore();

  const [currentStep, setCurrentStep] = useState(STEP_BASIC_INFO);
  const [policyName, setPolicyName] = useState(
    initialName || t("sql-review.create.basic-info.display-name-default")
  );
  const [resourceId, setResourceId] = useState(
    policy ? getReviewConfigId(policy.id) : ""
  );
  const [attachedResources, _setAttachedResources] =
    useState<string[]>(selectedResources);
  const initialRuleList = getInitialRuleList({ policy, selectedRuleList });
  const [ruleMapByEngine, setRuleMapByEngine] = useState(
    () =>
      withBuiltinRules(getRuleMapByEngine(initialRuleList)) as Map<
        Engine,
        Map<SQLReviewRule_Type, RuleTemplateV2>
      >
  );
  const [selectedTemplateId, setSelectedTemplateId] = useState<
    string | undefined
  >(policy ? getTemplateId(policy) : builtInTemplateList[0]?.id);
  const [ruleUpdated, setRuleUpdated] = useState(false);
  const [pendingApplyTemplate, setPendingApplyTemplate] = useState<
    SQLReviewPolicyTemplateV2 | undefined
  >();
  const [showTemplateReplacement, setShowTemplateReplacement] = useState(false);
  const [showRuleSelectPanel, setShowRuleSelectPanel] = useState(false);
  const [setupFinished, setSetupFinished] = useState(false);
  const [focusedEngine, setFocusedEngine] = useState<Engine | undefined>();
  const [ruleSelectPanelEngine, setRuleSelectPanelEngine] = useState<
    Engine | undefined
  >();
  const [focusedRuleKey, setFocusedRuleKey] = useState<string | undefined>();
  const [focusedRuleSignal, setFocusedRuleSignal] = useState(0);

  const isUpdate = !!policy;

  const finishTitle = isUpdate ? t("common.update") : t("common.create");

  const allowNext =
    currentStep === STEP_BASIC_INFO
      ? !!policyName && !!resourceId
      : ruleMapByEngine.size > 0;
  const initialPolicyName =
    initialName || t("sql-review.create.basic-info.display-name-default");
  const initialResourceId = policy ? getReviewConfigId(policy.id) : "";
  const initialRuleMapByEngine = withBuiltinRules(
    getRuleMapByEngine(initialRuleList)
  ) as Map<Engine, Map<SQLReviewRule_Type, RuleTemplateV2>>;
  const hasUnsavedChanges =
    !setupFinished &&
    (policyName !== initialPolicyName ||
      resourceId !== initialResourceId ||
      !isEqual(selectedResources, attachedResources) ||
      !isEqual(ruleMapByEngine, initialRuleMapByEngine) ||
      pendingApplyTemplate !== undefined);
  useUnsavedChangesGuard(hasUnsavedChanges);

  // --- Template logic ---

  const applyTemplate = useCallback((template: SQLReviewPolicyTemplateV2) => {
    setSelectedTemplateId(template.id);
    setPendingApplyTemplate(undefined);
    setRuleMapByEngine(
      withBuiltinRules(getRuleMapByEngine(template.ruleList)) as Map<
        Engine,
        Map<SQLReviewRule_Type, RuleTemplateV2>
      >
    );
  }, []);

  const tryApplyTemplate = useCallback(
    (template: SQLReviewPolicyTemplateV2) => {
      if (ruleUpdated || policy) {
        if (template.id === selectedTemplateId) {
          setPendingApplyTemplate(undefined);
          return;
        }
        setPendingApplyTemplate(template);
        return;
      }
      applyTemplate(template);
    },
    [ruleUpdated, policy, selectedTemplateId, applyTemplate]
  );

  // --- Rule upsert / remove ---

  const upsertRule = useCallback(
    (rule: RuleTemplateV2, overrides: Partial<RuleTemplateV2>) => {
      setRuleMapByEngine((prev) => {
        const newMap = new Map(prev);
        if (!newMap.has(rule.engine)) {
          newMap.set(
            rule.engine,
            new Map<SQLReviewRule_Type, RuleTemplateV2>()
          );
        }
        const engineMap = new Map(newMap.get(rule.engine)!);
        engineMap.set(rule.type, {
          ...(engineMap.get(rule.type) || rule),
          ...overrides,
        });
        newMap.set(rule.engine, engineMap);
        return newMap;
      });
      setRuleUpdated(true);
    },
    []
  );

  const removeRule = useCallback((rule: RuleTemplateV2) => {
    if (isBuiltinRule(rule)) return;
    setRuleMapByEngine((prev) => {
      const newMap = new Map(prev);
      const engineMap = new Map(newMap.get(rule.engine) || new Map());
      engineMap.delete(rule.type);
      if (engineMap.size === 0) {
        newMap.delete(rule.engine);
      } else {
        newMap.set(rule.engine, engineMap);
      }
      return newMap;
    });
    setRuleUpdated(true);
  }, []);

  const openRuleSelectPanel = useCallback(() => {
    setRuleSelectPanelEngine(focusedEngine);
    setShowRuleSelectPanel(true);
  }, [focusedEngine]);

  // --- Step navigation ---

  const changeStep = (nextIndex: number) => {
    if (currentStep === STEP_BASIC_INFO && nextIndex === STEP_CONFIGURE_RULES) {
      if (pendingApplyTemplate) {
        setShowTemplateReplacement(true);
        return;
      }
    }
    setCurrentStep(nextIndex);
  };

  const handleCancel = (newPolicy?: SQLReviewPolicy) => {
    if (onCancel) {
      onCancel();
    } else if (newPolicy) {
      router.push({
        name: WORKSPACE_ROUTE_SQL_REVIEW_DETAIL,
        params: {
          sqlReviewPolicySlug: sqlReviewPolicySlug(newPolicy),
        },
        query:
          newPolicy.resources.length === 0
            ? { attachResourcePanel: 1 }
            : undefined,
      });
    } else {
      router.push({ name: WORKSPACE_ROUTE_SQL_REVIEW });
    }
  };

  // --- Finish ---

  const tryFinishSetup = async () => {
    if (
      !hasWorkspacePermissionV2(
        isUpdate ? "bb.reviewConfigs.update" : "bb.reviewConfigs.create"
      )
    ) {
      pushNotification({
        module: "bytebase",
        style: "CRITICAL",
        title: t("sql-review.no-permission"),
      });
      return;
    }

    const validationError = validateRuleMapByEngine(ruleMapByEngine);
    if (validationError) {
      if (validationError.type === "EMPTY_STRING_ARRAY") {
        setCurrentStep(STEP_CONFIGURE_RULES);
        setFocusedEngine(validationError.rule.engine);
        setFocusedRuleKey(getRuleKey(validationError.rule));
        setFocusedRuleSignal((signal) => signal + 1);
      }
      pushNotification({
        module: "bytebase",
        style: "CRITICAL",
        title: getRuleMapValidationErrorTitle(validationError),
      });
      return;
    }

    try {
      const result = await store.upsertReviewPolicy({
        title: policyName,
        ruleList: convertRuleMapToPolicyRuleList(ruleMapByEngine),
        resources: isEqual(selectedResources, attachedResources)
          ? undefined
          : attachedResources,
        id: `${reviewConfigNamePrefix}${resourceId}`,
        enforce: isUpdate ? undefined : true,
      });
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: isUpdate
          ? t("sql-review.policy-updated")
          : t("sql-review.policy-created"),
      });
      flushSync(() => setSetupFinished(true));
      handleCancel(result);
    } catch (error) {
      if (error instanceof ConnectError && error.code === Code.AlreadyExists) {
        pushNotification({
          module: "bytebase",
          style: "CRITICAL",
          title: error.message,
        });
      } else {
        pushNotification({
          module: "bytebase",
          style: "CRITICAL",
          title: isUpdate
            ? t("sql-review.policy-update-failed")
            : t("sql-review.policy-create-failed"),
        });
      }
    }
  };

  // --- Validate resource ID ---

  const validateResourceId = useCallback(
    async (id: string) => {
      try {
        await store.getOrFetchReviewPolicyByName(
          `${reviewConfigNamePrefix}${id}`,
          true
        );
        return [
          {
            type: "error" as const,
            message: t("resource-id.validation.duplicated", {
              resource: t("sql-review.review-policy"),
            }),
          },
        ];
      } catch {
        return [];
      }
    },
    [store, t]
  );

  const steps = [
    { title: t("sql-review.create.basic-info.name") },
    { title: t("sql-review.create.configure-rule.name") },
  ];

  return (
    <div className="w-full h-full flex flex-col">
      <Dialog
        open={showTemplateReplacement}
        onOpenChange={setShowTemplateReplacement}
      >
        <DialogContent className="max-w-md">
          <DialogTitle>
            {t("sql-review.create.configure-rule.confirm-override-title")}
          </DialogTitle>
          <DialogDescription>
            {t("sql-review.create.configure-rule.confirm-override-description")}
          </DialogDescription>
          <div className="mt-6 flex justify-end gap-2">
            <Button
              appearance="outline"
              onClick={() => setShowTemplateReplacement(false)}
            >
              {t("common.cancel")}
            </Button>
            <Button
              onClick={() => {
                if (!pendingApplyTemplate) return;
                applyTemplate(pendingApplyTemplate);
                setShowTemplateReplacement(false);
                setCurrentStep(STEP_CONFIGURE_RULES);
              }}
            >
              {t("common.apply")}
            </Button>
          </div>
        </DialogContent>
      </Dialog>
      {/* Step bar */}
      <div className="sticky top-0 z-10 bg-background border-b px-4 pb-4">
        <StepIndicator steps={steps} currentIndex={currentStep} />
      </div>

      {/* Step content */}
      <div className="flex-1 overflow-y-auto p-4">
        {currentStep === STEP_BASIC_INFO && (
          <div className="max-w-2xl">
            <FormFieldGroup>
              <FormField
                title={
                  <>
                    {t("sql-review.create.basic-info.display-name")}
                    <span className="text-error ml-0.5">*</span>
                  </>
                }
                description={t(
                  "sql-review.create.basic-info.display-name-label"
                )}
              >
                <Input
                  value={policyName}
                  onChange={(e) => setPolicyName(e.target.value)}
                />

                <ResourceIdField
                  value={resourceId}
                  resourceName={t("sql-review.review-policy")}
                  resourceTitle={policyName}
                  suffix
                  readonly={!!policy}
                  onChange={setResourceId}
                  validate={validateResourceId}
                />
              </FormField>

              <TemplateSelector
                selectedTemplateId={
                  pendingApplyTemplate?.id ?? selectedTemplateId
                }
                onSelectTemplate={tryApplyTemplate}
              />
            </FormFieldGroup>
          </div>
        )}

        {currentStep === STEP_CONFIGURE_RULES && (
          <div>
            {ruleMapByEngine.size > 0 ? (
              <TabsByEngine
                ruleMapByEngine={ruleMapByEngine}
                selectedEngine={focusedEngine}
                onSelectedEngineChange={(engine) => {
                  setFocusedEngine(engine);
                  setFocusedRuleKey(undefined);
                }}
              >
                {(ruleList, engine) => (
                  <RuleTableWithFilter
                    engine={engine}
                    ruleList={ruleList}
                    editable
                    onRuleUpsert={upsertRule}
                    onRuleRemove={removeRule}
                    focusRuleKey={
                      engine === focusedEngine ? focusedRuleKey : undefined
                    }
                    focusRuleSignal={focusedRuleSignal}
                  />
                )}
              </TabsByEngine>
            ) : (
              <div className="py-12 border rounded-sm flex flex-col items-center gap-y-4 text-control-light">
                <p>{t("common.no-data")}</p>
                <Button onClick={openRuleSelectPanel}>
                  <Plus className="size-4 mr-1" />
                  {t("sql-review.add-rules")}
                </Button>
              </div>
            )}

            <RulesSelectPanel
              show={showRuleSelectPanel}
              selectedRuleMap={ruleMapByEngine}
              selectedEngine={ruleSelectPanelEngine}
              onClose={() => setShowRuleSelectPanel(false)}
              onSelectedEngineChange={setRuleSelectPanelEngine}
              onRuleSelect={(rule) => upsertRule(rule, {})}
              onRuleRemove={removeRule}
            />
          </div>
        )}
      </div>

      {/* Footer navigation */}
      <StickyActionFooter
        left={
          <>
            {currentStep === STEP_BASIC_INFO && (
              <Button appearance="outline" onClick={() => handleCancel()}>
                {t("common.cancel")}
              </Button>
            )}
            {currentStep > STEP_BASIC_INFO && (
              <Button
                appearance="outline"
                onClick={() => changeStep(currentStep - 1)}
              >
                {t("common.previous")}
              </Button>
            )}
          </>
        }
        right={
          <>
            {currentStep === STEP_CONFIGURE_RULES && (
              <Button appearance="outline" onClick={openRuleSelectPanel}>
                {t("sql-review.add-or-remove-rules")}
              </Button>
            )}
            {currentStep < STEP_CONFIGURE_RULES && (
              <Button
                disabled={!allowNext}
                onClick={() => changeStep(currentStep + 1)}
              >
                {t("common.next")}
              </Button>
            )}
            {currentStep === STEP_CONFIGURE_RULES && (
              <Button disabled={!allowNext} onClick={tryFinishSetup}>
                {finishTitle}
              </Button>
            )}
          </>
        }
      />
    </div>
  );
}
