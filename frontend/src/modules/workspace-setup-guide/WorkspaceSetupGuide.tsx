import {
  ArrowUpRight,
  CheckCircle,
  Circle,
  CircleHelp,
  ListChecks,
  X,
} from "lucide-react";
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import {
  type BehaviorMetricName,
  createBehaviorMetric,
} from "@/app/analytics/behavior";
import { behaviorAnalytics } from "@/app/analytics/provider";
import { router, useCurrentRoute } from "@/app/router";
import {
  getHowBytebaseWorksGuideContent,
  HowBytebaseWorksSheet,
} from "@/components/HowBytebaseWorksSheet";
import { SQLEditorButton } from "@/components/SQLEditorButton";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { BlockTooltip, Tooltip } from "@/components/ui/tooltip";
import { useIntroStateByKey } from "@/hooks/useAppState";
import { preCreateIssue } from "@/lib/plan/issue";
import { PRODUCT_INTRO_QUERY_KEY } from "@/lib/productIntro";
import { cn } from "@/lib/utils";
import { useAppStore } from "@/stores/app";
import { getGuideAnalyticsProperties } from "./analytics";
import { useSharedGuideContext } from "./GuideContextProvider";
import {
  GUIDE_PROGRESS_KEYS,
  guideCompletionAcknowledgedKey,
  guideProgressObservedKey,
} from "./progress";
import { resolveGuide } from "./resolve";
import { getGuideJourney } from "./scenarios";
import {
  readGuideWorkspaceUsage,
  readSelectedGuideScenarioId,
} from "./selection";
import { GUIDE_STEP_DEFINITIONS } from "./steps";
import type { GuideAction, GuideStepId, ResolvedGuideStep } from "./types";

export function WorkspaceSetupGuide({
  editorProjectName,
}: {
  editorProjectName?: string;
}) {
  const { i18n, t } = useTranslation();
  const currentRoute = useCurrentRoute();
  const scenarioId = readSelectedGuideScenarioId();
  const workspaceUsage = readGuideWorkspaceUsage();
  const journey = useMemo(
    () => getGuideJourney(scenarioId, workspaceUsage),
    [scenarioId, workspaceUsage]
  );
  const dismissed = useIntroStateByKey(GUIDE_PROGRESS_KEYS.dismissed);
  const completionAcknowledged = useIntroStateByKey(
    guideCompletionAcknowledgedKey(journey.id)
  );
  const progressObservedKey = guideProgressObservedKey(journey.id);
  const progressObserved = useIntroStateByKey(progressObservedKey);
  const allowMultipleMembers =
    workspaceUsage === "team" && !completionAcknowledged;
  const guideEnabled = useAppStore((state) =>
    state.workspaceSetupGuideEnabled(allowMultipleMembers)
  );
  const productModelAvailable = !!getHowBytebaseWorksGuideContent(
    i18n.resolvedLanguage ?? "en-US"
  );
  const { context, contextReady } = useSharedGuideContext();
  const hasContextualProductIntro =
    typeof currentRoute.query?.[PRODUCT_INTRO_QUERY_KEY] === "string";
  const [productModelOpen, setProductModelOpen] = useState(false);
  const [selectedStepId, setSelectedStepId] = useState<GuideStepId>();
  const [stepsOverflow, setStepsOverflow] = useState(false);
  const stepViewportRef = useRef<HTMLDivElement>(null);
  const stepMeasurementRef = useRef<HTMLDivElement>(null);
  const analyticsJourneyRef = useRef<string | undefined>(undefined);
  const completedStepsRef = useRef<readonly GuideStepId[] | undefined>(
    undefined
  );
  const wasIncompleteRef = useRef(false);
  const observedProgressKeyRef = useRef<string | undefined>(undefined);
  const guide = useMemo(
    () =>
      resolveGuide({
        journey,
        definitions: GUIDE_STEP_DEFINITIONS,
        context,
        selectedStepId,
      }),
    [context, journey, selectedStepId]
  );
  const primaryAction = guide.actionStep?.actions.primary;
  const isActionStepRouteActive =
    guide.actionStep?.definition.matchesRoute(context.route) ?? false;
  const guideAnalyticsProperties = useMemo(
    () =>
      getGuideAnalyticsProperties({
        guide,
        journey,
        scenarioId,
        workspaceUsage,
      }),
    [guide, journey, scenarioId, workspaceUsage]
  );
  const compactStep =
    guide.highlightedStep ?? guide.actionStep ?? guide.steps[0];
  const compactStepIndex = compactStep
    ? guide.steps.findIndex(
        (step) => step.definition.id === compactStep.definition.id
      )
    : -1;

  useLayoutEffect(() => {
    const viewport = stepViewportRef.current;
    const measurement = stepMeasurementRef.current;
    if (!viewport || !measurement) return;

    const updateOverflow = () => {
      setStepsOverflow(measurement.scrollWidth > viewport.clientWidth);
    };
    const observer = new ResizeObserver(updateOverflow);
    observer.observe(viewport);
    observer.observe(measurement);
    updateOverflow();
    return () => observer.disconnect();
  }, [guide.steps, i18n.resolvedLanguage]);
  const captureGuideMetric = (
    event: BehaviorMetricName,
    properties: Record<string, unknown> = {}
  ) => {
    behaviorAnalytics.captureMetric(
      createBehaviorMetric(event, {
        properties: { ...guideAnalyticsProperties, ...properties },
      })
    );
  };
  const guideVisible =
    !dismissed &&
    guideEnabled &&
    contextReady &&
    !(guide.complete && completionAcknowledged);

  useEffect(() => {
    if (
      !guideVisible ||
      progressObserved ||
      observedProgressKeyRef.current === progressObservedKey
    ) {
      return;
    }

    observedProgressKeyRef.current = progressObservedKey;
    try {
      useAppStore.getState().saveIntroStateByKey({
        key: progressObservedKey,
        newState: true,
      });
    } catch {
      // Analytics markers must not interrupt guide rendering when storage fails.
    }
    captureGuideMetric("workspace setup guide progress observed", {
      observation: "initial",
    });
  }, [captureGuideMetric, guideVisible, progressObserved, progressObservedKey]);

  useEffect(() => {
    if (!guideVisible) return;

    const completedSteps = guideAnalyticsProperties.completed_steps;
    if (analyticsJourneyRef.current !== journey.id) {
      analyticsJourneyRef.current = journey.id;
      completedStepsRef.current = completedSteps;
      wasIncompleteRef.current = !guide.complete;
      return;
    }

    const previousCompletedSteps = new Set(completedStepsRef.current);
    for (const step of completedSteps) {
      if (!previousCompletedSteps.has(step)) {
        captureGuideMetric("workspace setup guide step completed", { step });
      }
    }
    if (wasIncompleteRef.current && guide.complete) {
      captureGuideMetric("workspace setup guide completed");
    }
    completedStepsRef.current = completedSteps;
    wasIncompleteRef.current = !guide.complete;
  }, [
    captureGuideMetric,
    guide.complete,
    guideAnalyticsProperties,
    guideVisible,
    journey.id,
  ]);

  const captureStepAction = (step: ResolvedGuideStep, action: GuideAction) => {
    captureGuideMetric("workspace setup guide step action selected", {
      step: step.definition.id,
      action_type: action.type,
    });
  };
  // Editor Home can retain worksheets for a different project than the guide's database.
  const openQueryInNewTab =
    !editorProjectName || editorProjectName !== context.databaseProjectName;
  const opensEditorTab = (step: ResolvedGuideStep) =>
    openQueryInNewTab && !step.blocked && step.definition.id === "query-data";
  const stepDescription = (step: ResolvedGuideStep) =>
    opensEditorTab(step) ? t("sql-editor.open-in-new-tab") : undefined;
  const stepIndicator = (step: ResolvedGuideStep) =>
    opensEditorTab(step) && (
      <ArrowUpRight aria-hidden="true" className="size-3.5 shrink-0" />
    );
  const onSelectStep = (step: ResolvedGuideStep) => {
    setSelectedStepId(step.definition.id);
    const action = step.actions.select;
    if (action) captureStepAction(step, action);
    if (action?.type === "navigate") {
      if (opensEditorTab(step)) {
        window.open(
          router.resolve(action.target).fullPath,
          "_blank",
          "noopener,noreferrer"
        );
      } else {
        void router.push(action.target);
      }
    }
    if (action?.type === "create-change") {
      void preCreateIssue(action.project, [action.database]);
    }
  };

  const handleDismiss = () => {
    captureGuideMetric("workspace setup guide dismissed");
    useAppStore.getState().saveIntroStateByKey({
      key: guide.complete
        ? guideCompletionAcknowledgedKey(journey.id)
        : GUIDE_PROGRESS_KEYS.dismissed,
      newState: true,
    });
  };

  if (!guideVisible) {
    return null;
  }

  return (
    <>
      <div
        data-testid="workspace-setup-guide"
        className="flex w-full shrink-0 flex-wrap items-center gap-2 border-t border-block-border bg-background px-3 py-2 md:px-4 md:py-3 2xl:gap-x-4 2xl:px-5 2xl:py-4 touch-ui:min-h-12 touch-ui:gap-4"
      >
        <div className="flex min-w-0 flex-[1_1_26rem] items-center gap-x-2 max-sm:basis-60 2xl:gap-x-4 touch-ui:gap-x-4">
          <div className="flex shrink-0 items-center gap-x-1">
            <div className="shrink-0 text-sm font-semibold text-main max-sm:sr-only">
              {t("workspace-setup-guide.getting-started")}
            </div>
            {productModelAvailable && (
              <Tooltip content={t("workspace-setup-guide.product-model")}>
                <Button
                  type="button"
                  appearance="secondary"
                  size="sm"
                  className="w-7 px-0 touch-ui:hit-area"
                  data-testid="open-product-model"
                  aria-label={t("workspace-setup-guide.product-model")}
                  onClick={() => setProductModelOpen(true)}
                >
                  <CircleHelp className="size-4" />
                </Button>
              </Tooltip>
            )}
          </div>
          <div
            ref={stepViewportRef}
            data-testid="guide-step-viewport"
            className="relative min-w-0 flex-1 overflow-x-clip pr-1 touch-ui:pr-2 2xl:pr-2"
          >
            <div
              ref={stepMeasurementRef}
              data-testid="guide-step-measurement"
              aria-hidden
              className="pointer-events-none invisible absolute left-0 top-0 flex w-max items-center gap-x-2 2xl:gap-x-3"
            >
              {guide.steps.map((step, index) => (
                <div
                  key={step.definition.id}
                  className="inline-flex items-center gap-x-2 2xl:gap-x-3"
                >
                  <Button
                    type="button"
                    appearance="secondary"
                    tabIndex={-1}
                    className="inline-flex h-auto items-center justify-start gap-x-1 rounded-xs px-2.5 py-1.5 text-sm font-medium whitespace-nowrap 2xl:gap-x-2 2xl:px-3 2xl:py-2"
                  >
                    {step.done ? (
                      <CheckCircle className="size-4 2xl:size-5" />
                    ) : (
                      <Circle className="size-4 2xl:size-5" />
                    )}
                    <span>{t(step.definition.labelKey)}</span>
                    {stepIndicator(step)}
                  </Button>
                  {index < guide.steps.length - 1 && (
                    <span className="text-sm">&rsaquo;</span>
                  )}
                </div>
              ))}
            </div>

            {stepsOverflow && compactStep ? (
              <div
                data-testid="compact-step-navigator"
                className="flex min-w-0 items-center gap-x-2 touch-ui:gap-x-4"
              >
                {guide.complete ? (
                  <span className="flex min-w-0 flex-1 items-center gap-x-1 text-sm text-control-light">
                    <CheckCircle className="size-4 shrink-0 text-success 2xl:size-5" />
                    <span className="truncate">
                      {t("workspace-setup-guide.all-steps-completed")}
                    </span>
                  </span>
                ) : (
                  <>
                    <span className="shrink-0 text-xs text-control-light">
                      {t("workspace-setup-guide.step-progress", {
                        current: compactStepIndex + 1,
                        total: guide.steps.length,
                      })}
                    </span>
                    <BlockTooltip
                      content={
                        compactStep.blocked
                          ? t("workspace-setup-guide.previous-step-required")
                          : t(compactStep.definition.descriptionKey)
                      }
                    >
                      <Button
                        type="button"
                        appearance="secondary"
                        size="sm"
                        data-testid="compact-active-step"
                        className="inline-flex w-full min-w-0 items-center justify-start gap-x-1.5 rounded-xs bg-accent/10 px-2.5 text-compact font-medium text-accent touch-ui:hit-area 2xl:h-8 2xl:gap-x-2 2xl:px-3"
                        disabled={compactStep.blocked}
                        aria-description={stepDescription(compactStep)}
                        onClick={() => onSelectStep(compactStep)}
                      >
                        {compactStep.done ? (
                          <CheckCircle className="size-4 shrink-0 text-success 2xl:size-5" />
                        ) : (
                          <Circle className="size-4 shrink-0 2xl:size-5" />
                        )}
                        <span className="truncate">
                          {t(compactStep.definition.labelKey)}
                        </span>
                        {stepIndicator(compactStep)}
                      </Button>
                    </BlockTooltip>
                  </>
                )}
                <DropdownMenu>
                  <DropdownMenuTrigger
                    render={
                      <Button
                        type="button"
                        appearance="secondary"
                        size="sm"
                        className="w-7 px-0 touch-ui:hit-area"
                        data-testid="open-step-list"
                        aria-label={t("workspace-setup-guide.view-all-steps")}
                        title={t("workspace-setup-guide.view-all-steps")}
                      >
                        <ListChecks className="size-4" />
                      </Button>
                    }
                  />
                  <DropdownMenuContent align="end" className="w-64">
                    {guide.steps.map((step) => {
                      const highlighted =
                        !guide.complete &&
                        step.definition.id === compactStep.definition.id;
                      return (
                        <DropdownMenuItem
                          key={step.definition.id}
                          className={cn(
                            "gap-x-2",
                            highlighted && "bg-control-bg"
                          )}
                          disabled={step.blocked}
                          aria-description={stepDescription(step)}
                          onClick={() => onSelectStep(step)}
                        >
                          {step.done ? (
                            <CheckCircle className="size-4 shrink-0 text-success" />
                          ) : (
                            <Circle className="size-4 shrink-0" />
                          )}
                          <span className="truncate">
                            {t(step.definition.labelKey)}
                          </span>
                          {stepIndicator(step)}
                        </DropdownMenuItem>
                      );
                    })}
                  </DropdownMenuContent>
                </DropdownMenu>
              </div>
            ) : (
              <div
                data-testid="guide-step-list"
                className="flex w-max items-center gap-x-2 2xl:gap-x-3"
              >
                {guide.steps.map((step, index) => {
                  const highlighted =
                    step.definition.id === guide.highlightedStep?.definition.id;
                  return (
                    <div
                      key={step.definition.id}
                      className="inline-flex items-center gap-x-2 2xl:gap-x-3"
                    >
                      <Tooltip
                        content={
                          step.blocked
                            ? t("workspace-setup-guide.previous-step-required")
                            : t(step.definition.descriptionKey)
                        }
                      >
                        <Button
                          type="button"
                          appearance="secondary"
                          data-testid={`setup-step-${step.definition.id}`}
                          className={cn(
                            "inline-flex h-auto items-center justify-start gap-x-1 rounded-xs px-2.5 py-1.5 text-sm font-medium whitespace-nowrap 2xl:gap-x-2 2xl:px-3 2xl:py-2",
                            highlighted
                              ? "bg-accent/10 text-accent"
                              : step.done
                                ? "text-control-light"
                                : "text-control"
                          )}
                          disabled={step.blocked}
                          aria-description={stepDescription(step)}
                          onClick={() => onSelectStep(step)}
                        >
                          {step.done ? (
                            <CheckCircle className="size-4 text-success 2xl:size-5" />
                          ) : (
                            <Circle className="size-4 2xl:size-5" />
                          )}
                          <span>{t(step.definition.labelKey)}</span>
                          {stepIndicator(step)}
                        </Button>
                      </Tooltip>
                      {index < guide.steps.length - 1 && (
                        <span className="text-sm text-control-light">
                          &rsaquo;
                        </span>
                      )}
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        </div>

        <div className="ml-auto flex shrink-0 items-center gap-x-2 touch-ui:gap-x-4">
          {!guide.complete &&
            !isActionStepRouteActive &&
            primaryAction?.type === "open-sql-editor" && (
              <span
                onClickCapture={() => {
                  if (guide.actionStep) {
                    captureStepAction(guide.actionStep, primaryAction);
                  }
                }}
              >
                <SQLEditorButton
                  data-testid="active-action"
                  database={primaryAction.database}
                  query={primaryAction.query}
                  openInNewTab={openQueryInNewTab}
                  size="sm"
                  className="touch-ui:hit-area 2xl:h-8 2xl:gap-1.5 2xl:px-3"
                  label={t("workspace-setup-guide.actions.query")}
                />
              </span>
            )}
          <Button
            type="button"
            data-testid="dismiss-guide"
            aria-label={t("workspace-setup-guide.dismiss")}
            appearance="secondary"
            size="sm"
            className="text-control-light hover:text-control w-7 shrink-0 px-0 touch-ui:hit-area 2xl:size-8"
            onClick={handleDismiss}
          >
            <X className="size-4" />
          </Button>
        </div>
      </div>
      {productModelAvailable && (
        <HowBytebaseWorksSheet
          open={productModelOpen && !hasContextualProductIntro}
          onOpenChange={setProductModelOpen}
        />
      )}
    </>
  );
}
