import { create } from "@bufbuild/protobuf";
import { isEqual } from "lodash-es";
import {
  type ReactNode,
  type Ref,
  useCallback,
  useEffect,
  useId,
  useImperativeHandle,
  useMemo,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { v4 as uuidv4 } from "uuid";
import { router } from "@/app/router";
import { ExprEditor, type OptionConfig } from "@/components/ExprEditor";
import {
  createDefaultFullMaskAlgorithm,
  type MaskingAlgorithmChange,
  MaskingAlgorithmFields,
} from "@/components/MaskingAlgorithmFields";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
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
import { useSemanticTypes } from "@/hooks/useSemanticTypes";
import {
  getMaskingType,
  resolveLegacyRuleAlgorithm,
  resolveLegacySemanticTypeAlgorithmLabel,
} from "@/lib/sensitive-data/components-utils";
import { AgentHelpButton } from "@/modules/agent/components/AgentHelpButton";
import { openAgentPageHelp } from "@/modules/agent/logic/contextualHelp";
import { DraftHandoffBlockedError } from "@/modules/agent/logic/draftHandoffError";
import { openAgentWithPrompt } from "@/modules/agent/logic/instanceConnectionHelp";
import type { MaskingRuleDraft } from "@/modules/agent/logic/maskingRuleDraft";
import type { MaskingRuleEditorSnapshot } from "@/modules/agent/logic/maskingRuleDraftTarget";
import { type AgentState, useAgentStore } from "@/modules/agent/store/agent";
import type { ConditionGroupExpr, Factor, SimpleExpr } from "@/modules/cel";
import {
  buildCELExpr,
  ExprType,
  emptySimpleExpr,
  resolveCELExpr,
  validateSimpleExpr,
  wrapAsGroup,
} from "@/modules/cel";
import { useAppStore } from "@/stores/app";
import { ExprSchema } from "@/types/proto-es/google/type/expr_pb";
import type { MaskingRulePolicy_MaskingRule } from "@/types/proto-es/v1/org_policy_service_pb";
import type { Algorithm } from "@/types/proto-es/v1/setting_service_pb";
import {
  batchConvertCELStringToParsedExpr,
  batchConvertParsedExprToCELString,
} from "@/utils";

export interface MaskingRuleInitialDraft {
  draft: MaskingRuleDraft;
  expr: ConditionGroupExpr;
  chatId: string;
}

export interface MaskingRuleEditorHandle {
  getLocalState: () => {
    title: string;
    algorithm?: Algorithm;
    semanticType: string;
    expr: ConditionGroupExpr;
  };
  openHelp: () => void;
  getSnapshot: () => Promise<MaskingRuleEditorSnapshot | undefined>;
  assertSource: (expected: MaskingRuleEditorSnapshot, chatId: string) => void;
  apply: (
    draft: MaskingRuleDraft,
    expr: ConditionGroupExpr,
    expected: MaskingRuleEditorSnapshot,
    chatId: string
  ) => Promise<void>;
}

export interface MaskingRuleEditSheetProps {
  open: boolean;
  index: number;
  disabled: boolean;
  mode: "EDIT" | "CREATE";
  factorList: Factor[];
  optionConfigMap: Map<Factor, OptionConfig>;
  maskingRule?: MaskingRulePolicy_MaskingRule;
  initialDraft?: MaskingRuleInitialDraft;
  saveError?: boolean;
  topContent?: ReactNode;
  editorRef: Ref<MaskingRuleEditorHandle>;
  onCancel: () => void;
  onConfirm: (rule: MaskingRulePolicy_MaskingRule) => Promise<boolean>;
  onDirtyChange: (dirty: boolean) => void;
}

function reviewChatUnavailable(state: AgentState, chatId: string): boolean {
  const chat = state.chats.find((item) => item.id === chatId);
  return (
    !chat ||
    chat.archived ||
    chat.status === "running" ||
    chat.status === "awaiting_user" ||
    !!state.pendingAskByChatId[chatId] ||
    !!state.queuedUserMessagesByChatId[chatId] ||
    !!state.queuedUserMessageInFlightByChatId[chatId] ||
    !!state.abortControllersByChatId[chatId]
  );
}

function singleRawCondition(expr: SimpleExpr): string | undefined {
  if (expr.type === ExprType.RawString) return expr.content;
  if (expr.type === ExprType.ConditionGroup && expr.args.length === 1)
    return singleRawCondition(expr.args[0]);
  return undefined;
}

export async function parseRuleCondition(
  expression: string
): Promise<ConditionGroupExpr> {
  let resolved: SimpleExpr = expression
    ? { type: ExprType.RawString, content: expression }
    : emptySimpleExpr();
  try {
    if (expression) {
      const [parsed] = await batchConvertCELStringToParsedExpr([expression]);
      if (parsed?.exprKind.case) {
        resolved = resolveCELExpr(parsed, {
          collapseClassificationUpperBoundGuard: true,
        });
      }
    }
  } catch {
    // Retain the original CEL if the selector cannot be loaded.
  }
  return wrapAsGroup(resolved);
}

export function MaskingRuleEditSheet({
  open,
  index,
  disabled,
  mode,
  factorList,
  optionConfigMap,
  maskingRule,
  initialDraft,
  saveError,
  topContent,
  editorRef,
  onCancel,
  onConfirm,
  onDirtyChange,
}: MaskingRuleEditSheetProps) {
  // Freeze last-open props so the inner form stays visually stable while the
  // Sheet plays its close transition, and bump the key on each fresh open.
  const openPropsRef = useRef({
    index,
    mode,
    maskingRule,
    initialDraft,
  });
  const prevOpenRef = useRef(false);
  const sessionRef = useRef(0);
  if (open) {
    openPropsRef.current = {
      index,
      mode,
      maskingRule,
      initialDraft,
    };
    if (!prevOpenRef.current) {
      sessionRef.current += 1;
    }
  }
  prevOpenRef.current = open;
  const stable = openPropsRef.current;

  return (
    <Sheet
      open={open}
      onOpenChange={(nextOpen) => {
        if (!nextOpen && !disabled) {
          onCancel();
        }
      }}
    >
      <SheetContent width="wide">
        {stable.maskingRule && (
          <MaskingRuleEditForm
            key={`${sessionRef.current}-${stable.maskingRule.id}`}
            index={stable.index}
            disabled={disabled}
            mode={stable.mode}
            factorList={factorList}
            optionConfigMap={optionConfigMap}
            maskingRule={stable.maskingRule}
            initialDraft={stable.initialDraft}
            saveError={saveError}
            topContent={topContent}
            editorRef={editorRef}
            onCancel={onCancel}
            onConfirm={onConfirm}
            onDirtyChange={onDirtyChange}
          />
        )}
      </SheetContent>
    </Sheet>
  );
}

interface MaskingRuleEditFormProps {
  index: number;
  disabled: boolean;
  mode: "EDIT" | "CREATE";
  factorList: Factor[];
  optionConfigMap: Map<Factor, OptionConfig>;
  maskingRule: MaskingRulePolicy_MaskingRule;
  initialDraft?: MaskingRuleInitialDraft;
  saveError?: boolean;
  topContent?: ReactNode;
  editorRef: Ref<MaskingRuleEditorHandle>;
  onCancel: () => void;
  onConfirm: (rule: MaskingRulePolicy_MaskingRule) => Promise<boolean>;
  onDirtyChange: (dirty: boolean) => void;
}

function MaskingRuleEditForm({
  index,
  disabled,
  mode,
  factorList,
  optionConfigMap,
  maskingRule,
  initialDraft,
  saveError,
  topContent,
  editorRef,
  onCancel,
  onConfirm,
  onDirtyChange,
}: MaskingRuleEditFormProps) {
  const { t } = useTranslation();
  const { semanticTypes } = useSemanticTypes();

  const isLegacyRule =
    mode === "EDIT" &&
    !maskingRule.algorithm?.mask?.case &&
    Boolean(maskingRule.semanticType);
  const legacySemanticType = useMemo(
    () =>
      isLegacyRule
        ? semanticTypes.find((type) => type.id === maskingRule.semanticType)
        : undefined,
    [isLegacyRule, maskingRule.semanticType, semanticTypes]
  );
  const suggestedLegacyAlgorithm = useMemo(
    () =>
      isLegacyRule
        ? resolveLegacyRuleAlgorithm(
            legacySemanticType,
            maskingRule.semanticType
          )
        : undefined,
    [isLegacyRule, legacySemanticType, maskingRule.semanticType]
  );

  const legacyAlgorithmLabel = isLegacyRule
    ? resolveLegacySemanticTypeAlgorithmLabel(
        legacySemanticType,
        maskingRule.semanticType,
        t
      )
    : "";
  const legacySemanticTypeLabel =
    legacySemanticType?.title || maskingRule.semanticType;

  const [title, setTitle] = useState(
    initialDraft?.draft.title ?? maskingRule.condition?.title ?? ""
  );

  const [initialAlgorithmState] = useState<Algorithm | undefined>(() => {
    if (initialDraft?.draft.algorithm?.mask?.case) {
      return initialDraft.draft.algorithm;
    }
    if (maskingRule.algorithm?.mask?.case) {
      return maskingRule.algorithm;
    }
    if (mode === "CREATE" && initialDraft?.draft.semanticType) {
      const st = semanticTypes.find(
        (type) => type.id === initialDraft.draft.semanticType
      );
      return resolveLegacyRuleAlgorithm(st, initialDraft.draft.semanticType);
    }
    if (mode === "CREATE" && !initialDraft) {
      return createDefaultFullMaskAlgorithm();
    }
    return undefined;
  });

  const [algorithm, setAlgorithm] = useState<Algorithm | undefined>(
    initialAlgorithmState
  );
  const [algorithmInitialForFields, setAlgorithmInitialForFields] = useState<
    Algorithm | undefined
  >(initialAlgorithmState);
  const [algorithmFieldsKey, setAlgorithmFieldsKey] = useState(0);
  const [algorithmErrorMessage, setAlgorithmErrorMessage] = useState("");
  const [algorithmHasUnserializedDraft, setAlgorithmHasUnserializedDraft] =
    useState(false);
  const [configuringAlgorithm, setConfiguringAlgorithm] = useState(() =>
    Boolean(getMaskingType(initialAlgorithmState))
  );
  const [algorithmTouched, setAlgorithmTouched] = useState(false);

  const preservingLegacy = isLegacyRule && !configuringAlgorithm;

  const [expr, setExpr] = useState<ConditionGroupExpr>(
    initialDraft?.expr ?? wrapAsGroup(emptySimpleExpr())
  );
  const [savedExpr, setSavedExpr] = useState(() =>
    wrapAsGroup(emptySimpleExpr())
  );
  const [parsing, setParsing] = useState(!initialDraft);
  const [chatId, setChatId] = useState(initialDraft?.chatId);
  const [touchedCondition, setTouchedCondition] = useState(false);
  const [submitted, setSubmitted] = useState(false);
  const [helpOwner] = useState(() => ({
    userName: useAppStore.getState().currentUser?.name,
    workspaceName: useAppStore.getState().workspaceResourceName(),
  }));
  const helpActive = useRef(true);
  const helpReadinessListeners = useRef(new Set<() => void>());
  const revokeHelp = useRef<(() => void) | undefined>(undefined);
  useEffect(() => {
    helpActive.current = true;
    return () => {
      helpActive.current = false;
      revokeHelp.current?.();
    };
  }, []);
  const [sessionId] = useState(() => uuidv4());
  const [preparing, setPreparing] = useState(false);
  const [conversionError, setConversionError] = useState(false);
  const nameInputId = useId();
  const conditionErrorId = useId();
  const algorithmErrorId = useId();
  const locked = disabled || parsing || preparing;

  useEffect(() => {
    if (initialDraft) return;
    let cancelled = false;
    const load = async () => {
      const group = await parseRuleCondition(
        maskingRule.condition?.expression ?? ""
      );
      if (cancelled) return;
      setExpr(group);
      setSavedExpr(group);
      setParsing(false);
    };
    void load();
    return () => {
      cancelled = true;
    };
  }, [maskingRule, initialDraft]);

  const handleAlgorithmFieldsChange = useCallback(
    (next: MaskingAlgorithmChange) => {
      setAlgorithm(next.algorithm);
      setAlgorithmErrorMessage(next.errorMessage);
      setAlgorithmHasUnserializedDraft(Boolean(next.hasUnserializedDraft));
    },
    []
  );

  const dirty =
    mode === "CREATE"
      ? Boolean(initialDraft) ||
        title !== "" ||
        algorithmTouched ||
        !isEqual(algorithm, initialAlgorithmState) ||
        !isEqual(expr, savedExpr)
      : title !== (maskingRule.condition?.title ?? "") ||
        algorithmTouched ||
        !isEqual(algorithm, maskingRule.algorithm) ||
        !isEqual(expr, savedExpr);

  useEffect(() => {
    onDirtyChange(dirty);
  }, [dirty, onDirtyChange]);

  const currentSemanticType = preservingLegacy ? maskingRule.semanticType : "";
  const algorithmUnchanged =
    mode === "EDIT" &&
    !algorithmHasUnserializedDraft &&
    Boolean(maskingRule.algorithm?.mask?.case) &&
    isEqual(algorithm, maskingRule.algorithm);
  const invalidCondition = !validateSimpleExpr(expr);
  const missingAlgorithm = !preservingLegacy && !getMaskingType(algorithm);
  const invalidAlgorithm =
    missingAlgorithm || (!algorithmUnchanged && Boolean(algorithmErrorMessage));
  const invalidFields = invalidAlgorithm || invalidCondition;

  const fieldSignature = JSON.stringify([
    title,
    algorithm,
    currentSemanticType,
    expr,
  ]);
  const revision = useRef({ signature: fieldSignature, value: 0 });
  if (revision.current.signature !== fieldSignature) {
    revision.current = {
      signature: fieldSignature,
      value: revision.current.value + 1,
    };
  }
  const currentFields = useRef({
    title,
    algorithm,
    semanticType: currentSemanticType,
    expr,
    savedExpr,
    chatId,
    locked,
    revision: String(revision.current.value),
  });
  currentFields.current = {
    title,
    algorithm,
    semanticType: currentSemanticType,
    expr,
    savedExpr,
    chatId,
    locked,
    revision: String(revision.current.value),
  };

  useEffect(() => {
    for (const listener of helpReadinessListeners.current) listener();
  }, [locked, chatId]);

  const assertSource = useCallback(
    (expected: MaskingRuleEditorSnapshot, originatingChatId: string) => {
      const fields = currentFields.current;
      if (
        mode !== "CREATE" ||
        expected.sessionId !== sessionId ||
        expected.revision !== fields.revision ||
        expected.chatId !== fields.chatId ||
        (fields.chatId && fields.chatId !== originatingChatId)
      )
        throw new DraftHandoffBlockedError(
          "The masking rule draft has changed. Prepare it again."
        );
    },
    [mode, sessionId]
  );

  const openHelp = useCallback(() => {
    const isAvailable = () => {
      const app = useAppStore.getState();
      return (
        helpActive.current &&
        app.currentUser?.name === helpOwner.userName &&
        app.workspaceResourceName() === helpOwner.workspaceName
      );
    };
    const canStart = () => {
      const fields = currentFields.current;
      return (
        !fields.locked &&
        (!fields.chatId ||
          !reviewChatUnavailable(useAgentStore.getState(), fields.chatId))
      );
    };
    revokeHelp.current?.();
    revokeHelp.current = openAgentPageHelp({
      page: { kind: "global-masking" },
      maskingRuleEditor: true,
      isAvailable,
      canStart,
      subscribeCanStart: (listener) => {
        helpReadinessListeners.current.add(listener);
        const unsubscribe = useAgentStore.subscribe(listener);
        return () => {
          helpReadinessListeners.current.delete(listener);
          unsubscribe();
        };
      },
      onStart: (prompt) => {
        if (!isAvailable() || !canStart()) return false;
        const text = `${prompt}\n${t("agent.masking-rule-draft.help-prompt")}`;
        const owner = currentFields.current.chatId;
        if (!owner) {
          openAgentWithPrompt(text, undefined, (id) => {
            currentFields.current.chatId = id;
            setChatId(id);
          });
          return true;
        }
        const store = useAgentStore.getState();
        store.setCurrentChat(owner);
        if (useAgentStore.getState().currentChatId !== owner) return false;
        store.queueUserMessage({
          chatId: owner,
          text,
          page: {
            path: router.currentRoute.value.fullPath,
            title: document.title,
          },
          runMode: "read-only",
        });
        store.open();
        return true;
      },
    });
  }, [helpOwner, t]);

  useImperativeHandle(
    editorRef,
    () => ({
      getLocalState: () => ({
        title: currentFields.current.title,
        algorithm: currentFields.current.algorithm
          ? structuredClone(currentFields.current.algorithm)
          : undefined,
        semanticType: currentFields.current.semanticType,
        expr: structuredClone(currentFields.current.expr),
      }),
      openHelp,
      getSnapshot: async () => {
        const fields = currentFields.current;
        if (fields.locked) return undefined;
        const rawCondition = singleRawCondition(fields.expr);
        let condition = rawCondition ?? "";
        let incomplete = !validateSimpleExpr(fields.expr);
        try {
          if (!incomplete && !isEqual(fields.expr, fields.savedExpr)) {
            const parsed = await buildCELExpr(fields.expr, {
              guardClassificationUpperBound: true,
            });
            if (parsed) {
              const [converted] = await batchConvertParsedExprToCELString([
                parsed,
              ]);
              condition = rawCondition ?? converted ?? "";
              incomplete = !converted;
            } else incomplete = true;
          } else if (!incomplete) {
            condition = rawCondition ?? maskingRule.condition?.expression ?? "";
          }
        } catch {
          return undefined;
        }
        incomplete ||= !condition;
        if (
          fields.revision !== currentFields.current.revision ||
          currentFields.current.locked ||
          fields.title.length > 200 ||
          condition.length > 20000
        )
          return undefined;
        return {
          mode: mode === "EDIT" ? "edit" : "create",
          sessionId,
          revision: fields.revision,
          title: fields.title,
          condition,
          algorithm: fields.algorithm
            ? structuredClone(fields.algorithm)
            : undefined,
          semanticType: fields.semanticType,
          chatId: fields.chatId,
          ...(incomplete ? { conditionStatus: "incomplete" as const } : {}),
        };
      },
      assertSource,
      apply: async (draft, nextExpr, expected, originatingChatId) => {
        assertSource(expected, originatingChatId);
        const fields = currentFields.current;
        const nextAlgorithm =
          draft.algorithm ??
          (draft.semanticType
            ? resolveLegacyRuleAlgorithm(
                semanticTypes.find((type) => type.id === draft.semanticType),
                draft.semanticType
              )
            : undefined);
        setTitle(draft.title);
        setAlgorithm(nextAlgorithm);
        setAlgorithmInitialForFields(nextAlgorithm);
        setAlgorithmFieldsKey((k) => k + 1);
        setConfiguringAlgorithm(Boolean(getMaskingType(nextAlgorithm)));
        setAlgorithmErrorMessage("");
        setAlgorithmTouched(false);
        setExpr(nextExpr);
        setChatId(originatingChatId);
        setConversionError(false);
        const signature = JSON.stringify([
          draft.title,
          nextAlgorithm,
          "",
          nextExpr,
        ]);
        if (revision.current.signature !== signature) {
          revision.current = {
            signature,
            value: revision.current.value + 1,
          };
        }
        currentFields.current = {
          ...fields,
          title: draft.title,
          algorithm: nextAlgorithm,
          semanticType: "",
          expr: nextExpr,
          chatId: originatingChatId,
          revision: String(revision.current.value),
        };
      },
    }),
    [assertSource, maskingRule, mode, openHelp, semanticTypes, sessionId]
  );

  const showConditionError =
    !parsing &&
    (((touchedCondition || submitted) && invalidCondition) || conversionError);
  const showMissingAlgorithmError = !parsing && submitted && missingAlgorithm;
  const shouldAutoFocusName =
    Boolean(initialDraft) &&
    !(
      typeof window !== "undefined" &&
      window.matchMedia?.("(hover: none) and (pointer: coarse)")?.matches
    );

  const handleConfirm = async () => {
    setSubmitted(true);
    if (locked || (mode === "EDIT" && !dirty) || invalidFields) return;
    if (!preservingLegacy && !algorithm) return;
    setPreparing(true);
    setConversionError(false);
    try {
      let expression = maskingRule.condition?.expression ?? "";
      // Renaming or changing algorithm must not rewrite an untouched expression.
      if (!isEqual(expr, savedExpr)) {
        const celExpr = await buildCELExpr(expr, {
          guardClassificationUpperBound: true,
        });
        if (!celExpr) {
          setConversionError(true);
          return;
        }
        const [converted] = await batchConvertParsedExprToCELString([celExpr]);
        if (!converted) {
          setConversionError(true);
          return;
        }
        expression = converted;
      }
      const nextCondition = maskingRule.condition
        ? { ...maskingRule.condition, expression, title }
        : create(ExprSchema, { expression, title });
      await onConfirm(
        preservingLegacy
          ? {
              ...maskingRule,
              condition: nextCondition,
            }
          : {
              ...maskingRule,
              semanticType: "",
              algorithm: algorithmUnchanged ? maskingRule.algorithm : algorithm,
              condition: nextCondition,
            }
      );
    } catch {
      setConversionError(true);
    } finally {
      setPreparing(false);
    }
  };

  const canSubmit =
    !locked &&
    (mode === "CREATE" ? dirty || Boolean(initialDraft) : dirty) &&
    !(submitted && invalidFields);

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <SheetHeader
        className="items-center"
        actions={
          <AgentHelpButton appearance="outline" size="sm" onClick={openHelp}>
            {t("agent.masking.ask-agent-short")}
          </AgentHelpButton>
        }
      >
        <SheetTitle>
          {mode === "CREATE"
            ? t("settings.sensitive-data.global-rules.create-rule")
            : t("settings.sensitive-data.global-rules.edit-rule-tooltip")}
        </SheetTitle>
      </SheetHeader>

      <SheetBody>
        {topContent}
        {saveError && (
          <Alert
            variant="error"
            description={t(
              "settings.sensitive-data.global-rules.error.save-failed"
            )}
          />
        )}
        <FormFieldGroup>
          <FormField
            title={
              <FormLabel htmlFor={nameInputId}>
                {t("settings.sensitive-data.global-rules.name")}
              </FormLabel>
            }
          >
            <Input
              id={nameInputId}
              autoFocus={shouldAutoFocusName}
              aria-label={t("settings.sensitive-data.global-rules.name")}
              value={title}
              disabled={locked}
              placeholder={`${t("settings.sensitive-data.global-rules.condition-order")} ${index}`}
              onChange={(event) => setTitle(event.target.value)}
            />
          </FormField>

          <FormField
            title={t("settings.sensitive-data.global-rules.condition")}
            role="group"
            aria-label={t("settings.sensitive-data.global-rules.condition")}
            aria-invalid={showConditionError || undefined}
            aria-describedby={showConditionError ? conditionErrorId : undefined}
          >
            <ExprEditor
              expr={expr}
              readonly={locked}
              guardClassificationUpperBound
              factorList={factorList}
              optionConfigMap={optionConfigMap}
              onUpdate={(next) => {
                setTouchedCondition(true);
                setExpr(next);
              }}
            />
            {showConditionError && (
              <FormError id={conditionErrorId}>
                {t(
                  "settings.sensitive-data.global-rules.error.invalid-condition"
                )}
              </FormError>
            )}
          </FormField>

          <FormField
            title={t("settings.sensitive-data.global-rules.algorithm")}
            description={
              isLegacyRule
                ? preservingLegacy
                  ? t(
                      "settings.sensitive-data.global-rules.legacy-preserve-notice"
                    )
                  : t(
                      "settings.sensitive-data.global-rules.legacy-migration-notice"
                    )
                : undefined
            }
          >
            {configuringAlgorithm ? (
              <div className="rounded-sm border border-block-border p-4">
                <MaskingAlgorithmFields
                  key={algorithmFieldsKey}
                  initialAlgorithm={algorithmInitialForFields}
                  disabled={locked}
                  submitted={submitted && !algorithmUnchanged}
                  onChange={handleAlgorithmFieldsChange}
                />
              </div>
            ) : (
              <div className="flex flex-wrap items-center gap-2">
                {preservingLegacy ? (
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="wrap-anywhere text-sm text-main">
                      {legacyAlgorithmLabel || legacySemanticTypeLabel}
                    </span>
                    {legacyAlgorithmLabel && (
                      <span className="text-xs text-control-light">
                        ({legacySemanticTypeLabel})
                      </span>
                    )}
                    <Badge variant="attention">
                      {t(
                        "settings.sensitive-data.global-rules.legacy-rule-badge"
                      )}
                    </Badge>
                  </div>
                ) : (
                  <span className="text-sm text-control-placeholder">
                    {t("settings.sensitive-data.global-rules.no-algorithm")}
                  </span>
                )}
                <Button
                  type="button"
                  appearance="outline"
                  size="sm"
                  disabled={locked}
                  aria-describedby={
                    showMissingAlgorithmError ? algorithmErrorId : undefined
                  }
                  onClick={() => {
                    const nextInitial =
                      suggestedLegacyAlgorithm ??
                      createDefaultFullMaskAlgorithm();
                    setAlgorithmInitialForFields(nextInitial);
                    setAlgorithm(nextInitial);
                    setAlgorithmFieldsKey((k) => k + 1);
                    setConfiguringAlgorithm(true);
                    setAlgorithmTouched(true);
                  }}
                >
                  {preservingLegacy
                    ? t(
                        "settings.sensitive-data.global-rules.replace-algorithm"
                      )
                    : t(
                        "settings.sensitive-data.global-rules.configure-algorithm"
                      )}
                </Button>
              </div>
            )}
            {showMissingAlgorithmError && (
              <FormError id={algorithmErrorId}>
                {t(
                  "settings.sensitive-data.global-rules.error.missing-algorithm"
                )}
              </FormError>
            )}
          </FormField>
        </FormFieldGroup>
      </SheetBody>

      <SheetFooter>
        <Button
          type="button"
          appearance="outline"
          disabled={locked}
          onClick={onCancel}
        >
          {t("common.cancel")}
        </Button>
        <Button type="button" disabled={!canSubmit} onClick={handleConfirm}>
          {mode === "CREATE"
            ? t("settings.sensitive-data.global-rules.create-rule")
            : t("settings.sensitive-data.global-rules.save-rule")}
        </Button>
      </SheetFooter>
    </div>
  );
}
