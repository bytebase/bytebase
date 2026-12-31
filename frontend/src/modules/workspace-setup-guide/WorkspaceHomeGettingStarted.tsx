import { CheckCircle, X } from "lucide-react";
import { useTranslation } from "react-i18next";
import { SQLEditorButton } from "@/components/SQLEditorButton";
import { Button } from "@/components/ui/button";
import { IconButton } from "@/components/ui/icon-button";
import { compactStepActionClassName } from "@/components/ui/styles.stylex";
import { cn } from "@/lib/utils";
import { useAppStore } from "@/stores/app";
import type { GuideAction, ResolvedGuide, ResolvedGuideStep } from "./types";

export function WorkspaceHomeGettingStarted({
  guide,
  projectName,
  onSelectStep,
  onCaptureStepAction,
  onDismiss,
}: {
  guide: ResolvedGuide;
  projectName: string;
  onSelectStep: (step: ResolvedGuideStep) => void;
  onCaptureStepAction: (step: ResolvedGuideStep, action: GuideAction) => void;
  onDismiss: () => void;
}) {
  const { t } = useTranslation();
  const actionStep = guide.activeStep;
  const action = actionStep?.actions.primary;
  const actionLabel = actionStep
    ? actionStep.definition.id === "connect-instance"
      ? t("landing.onboarding.connect-action")
      : t(actionStep.definition.labelKey)
    : undefined;
  const projectTitle = useAppStore(
    (state) => state.projectsByName?.[projectName]?.title
  );
  const completedStepCount = guide.steps.filter((step) => step.done).length;

  return (
    <section data-testid="workspace-home-getting-started" className="min-w-0">
      <div className="flex flex-wrap items-center justify-between gap-2 pb-4">
        <h2 className="text-base font-semibold text-main">
          {t("workspace-setup-guide.getting-started")}
        </h2>
        <span className="text-xs text-control-light">
          {t("landing.onboarding.completed-progress", {
            completed: completedStepCount,
            total: guide.steps.length,
          })}
        </span>
      </div>

      {guide.complete ? (
        <div className="flex items-center gap-3 rounded-sm border border-block-border px-3 py-3">
          <CheckCircle
            aria-hidden="true"
            className="size-5 shrink-0 text-success"
          />
          <span className="min-w-0 flex-1 text-sm font-semibold text-main">
            {t("workspace-setup-guide.all-steps-completed")}
          </span>
          <IconButton
            icon={X}
            tooltip
            type="button"
            className="touch-ui:hit-area touch-ui:mr-2"
            aria-label={t("workspace-setup-guide.dismiss")}
            onClick={onDismiss}
          />
        </div>
      ) : (
        <ol className="divide-y divide-block-border rounded-sm border border-block-border">
          {guide.steps.map((step, index) => {
            const current = step.definition.id === actionStep?.definition.id;
            return (
              <li
                key={step.definition.id}
                aria-current={current ? "step" : undefined}
                className="grid min-w-0 grid-cols-[auto_minmax(0,1fr)] items-start gap-x-3 gap-y-2 px-3 py-3 md:grid-cols-[auto_minmax(0,1fr)_auto] md:items-center"
              >
                {step.done ? (
                  <CheckCircle
                    className="size-5 text-success"
                    aria-label={t("common.done")}
                  />
                ) : (
                  <span
                    aria-hidden="true"
                    className={cn(
                      "flex size-5 items-center justify-center rounded-full text-xs font-semibold",
                      current
                        ? "bg-accent text-accent-text"
                        : "bg-control-bg text-control-light"
                    )}
                  >
                    {index + 1}
                  </span>
                )}
                <div className="min-w-0">
                  <div
                    className={cn(
                      "text-sm text-main",
                      current ? "font-semibold" : "font-medium"
                    )}
                  >
                    {current ? actionLabel : t(step.definition.labelKey)}
                  </div>
                  {current && (
                    <p className="mt-1 text-xs text-control-light">
                      {step.definition.id === "connect-instance" && projectTitle
                        ? t("landing.onboarding.connect-description", {
                            project: projectTitle,
                          })
                        : t(step.definition.descriptionKey)}
                    </p>
                  )}
                </div>
                {current &&
                  actionStep &&
                  actionStep.actions.select &&
                  (action?.type === "open-sql-editor" ? (
                    <span
                      className="max-md:col-start-2 max-md:min-w-0"
                      onClickCapture={() =>
                        onCaptureStepAction(actionStep, action)
                      }
                    >
                      <SQLEditorButton
                        className={compactStepActionClassName}
                        data-testid="workspace-home-next-action"
                        database={action.database}
                        query={action.query}
                        openInNewTab
                        size="sm"
                        label={actionLabel}
                      />
                    </span>
                  ) : (
                    <Button
                      type="button"
                      size="sm"
                      className={cn("shrink-0", compactStepActionClassName)}
                      data-testid="workspace-home-next-action"
                      onClick={() => onSelectStep(actionStep)}
                    >
                      {actionLabel}
                    </Button>
                  ))}
              </li>
            );
          })}
        </ol>
      )}
    </section>
  );
}
