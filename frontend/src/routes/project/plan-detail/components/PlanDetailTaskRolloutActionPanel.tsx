import { Loader2 } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import {
  firstLineOf,
  parseReleaseFileError,
} from "@/components/task-run-log/model";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { FormError, FormField, FormLabel } from "@/components/ui/form";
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
import { Tooltip } from "@/components/ui/tooltip";
import { useCurrentUser } from "@/hooks/useAppState";
import { useAppStore } from "@/stores/app";
import { projectNamePrefix } from "@/stores/modules/v1/common";
import type { Stage, Task } from "@/types/proto-es/v1/rollout_service_pb";
import { Task_Status, Task_Type } from "@/types/proto-es/v1/rollout_service_pb";
import { isReleaseBasedTask } from "@/utils/v1/issue/rollout";
import {
  CANCELABLE_TASK_STATUSES,
  canRolloutTasks,
  preloadRolloutPermissionContext,
  RUNNABLE_TASK_STATUSES,
} from "../../issue-detail/utils/rollout";
import {
  ScheduledRunTimeInput,
  TASK_ROLLOUT_ACTION_SHEET_WIDTH,
  TaskRolloutRecoveryNotice,
  useTaskRolloutAction,
} from "../../utils/taskRolloutActionPanel";
import type { TaskRolloutAction } from "../../utils/taskRolloutSubmission";
import { usePlanDetailContext } from "../shell/PlanDetailContext";
import { PlanTargetDisplay } from "./PlanTargetDisplay";

const DEFAULT_RUN_DELAY_MS = 60 * 60 * 1000;

export type PlanDetailTaskRolloutAction = TaskRolloutAction;

export type PlanDetailTaskRolloutTarget = {
  type: "tasks";
  tasks?: Task[];
  stage?: Stage;
};

const pluralizedLabel = (raw: string, count: number): string => {
  const [singular, plural] = raw.split("|").map((part) => part.trim());
  if (!plural) return singular;
  return count === 1 ? singular : plural;
};

export function PlanDetailTaskRolloutActionPanel({
  action,
  onConfirm,
  onOpenChange,
  open,
  target,
}: {
  action?: PlanDetailTaskRolloutAction;
  onConfirm?: () => Promise<void> | void;
  onOpenChange: (open: boolean) => void;
  open: boolean;
  target: PlanDetailTaskRolloutTarget;
}) {
  const { t } = useTranslation();
  const page = usePlanDetailContext();
  const currentUser = useCurrentUser();
  const projectName = `${projectNamePrefix}${page.projectId}`;
  const projectsByName = useAppStore((s) => s.projectsByName);
  const project = useMemo(
    () => useAppStore.getState().getProjectByName(projectName),
    [projectsByName, projectName]
  );
  const [permissionLoading, setPermissionLoading] = useState(false);
  const [canRun, setCanRun] = useState(true);
  const [comment, setComment] = useState("");
  const [runTimeInMS, setRunTimeInMS] = useState<number | undefined>();
  const [skipPriorBackup, setSkipPriorBackup] = useState(false);

  const allRolloutTasks = useMemo(
    () => page.rollout?.stages.flatMap((stage) => stage.tasks) ?? [],
    [page.rollout]
  );
  const rolloutType = useMemo(() => {
    if (
      allRolloutTasks.every((task) => task.type === Task_Type.DATABASE_CREATE)
    ) {
      return "DATABASE_CREATE";
    }
    return "DATABASE_CHANGE";
  }, [allRolloutTasks]);
  const isDatabaseCreate = rolloutType === "DATABASE_CREATE";
  const baseTasks = useMemo(() => {
    if (target.tasks) {
      return target.tasks;
    }
    if (isDatabaseCreate) {
      return allRolloutTasks;
    }
    return target.stage?.tasks ?? [];
  }, [allRolloutTasks, isDatabaseCreate, target.stage, target.tasks]);
  const {
    handleConfirm,
    handleOpenChange,
    isReadRecovery,
    loading,
    recovery,
    retry,
  } = useTaskRolloutAction({
    action,
    open,
    onConfirm,
    onOpenChange,
    rolloutName: page.rollout?.name,
    scope: baseTasks,
  });
  const eligibleTasks = useMemo(() => {
    if (retry) return retry.batches.flatMap((batch) => batch.tasks);
    if (action === "RUN" || action === "SKIP") {
      return baseTasks.filter((task) =>
        RUNNABLE_TASK_STATUSES.includes(task.status)
      );
    }
    if (action === "CANCEL") {
      return baseTasks.filter((task) =>
        CANCELABLE_TASK_STATUSES.includes(task.status)
      );
    }
    return [];
  }, [action, baseTasks, retry]);
  const hasPriorBackupTasks = useMemo(() => {
    return eligibleTasks.some((task) => {
      const spec = page.plan.specs.find((item) => item.id === task.specId);
      return (
        spec?.config.case === "changeDatabaseConfig" &&
        spec.config.value.enablePriorBackup
      );
    });
  }, [eligibleTasks, page.plan.specs]);
  // A release-backed skip leaves no other trace of why the migration was
  // bypassed (D7); a UIOps skip keeps the API's optional reason.
  const reasonRequired =
    action === "SKIP" && eligibleTasks.some(isReleaseBasedTask);
  const showStageInfo = !isDatabaseCreate && !recovery;
  const showTaskInfo = !isReadRecovery && (!isDatabaseCreate || !!retry);
  const permissionEnvironment = retry
    ? retry.options.permissionEnvironment
    : target.stage?.environment;
  const taskCountSuffix = useMemo(() => {
    if (
      eligibleTasks.length <= 1 ||
      !showStageInfo ||
      !target.stage?.tasks.length
    ) {
      return "";
    }
    const total = target.stage.tasks.length;
    return eligibleTasks.length === total
      ? String(eligibleTasks.length)
      : `${eligibleTasks.length} / ${total}`;
  }, [eligibleTasks.length, showStageInfo, target.stage?.tasks.length]);

  useEffect(() => {
    if (!open) {
      setComment("");
      setRunTimeInMS(undefined);
      setSkipPriorBackup(false);
      return;
    }

    let canceled = false;
    const prepare = async () => {
      setPermissionLoading(true);
      setCanRun(false);
      await preloadRolloutPermissionContext({
        environment: permissionEnvironment,
        projectName: project?.name ?? "",
        tasks: eligibleTasks,
      });
      if (canceled) return;
      setCanRun(
        project
          ? canRolloutTasks({
              currentUser,
              environment: permissionEnvironment,
              issue: page.issue,
              project,
              tasks: eligibleTasks,
            })
          : false
      );
      setPermissionLoading(false);
    };

    void prepare();
    return () => {
      canceled = true;
    };
  }, [
    currentUser,
    eligibleTasks,
    open,
    page.issue,
    project,
    permissionEnvironment,
  ]);

  useEffect(() => {
    if (!open || isReadRecovery) return;
    if (retry) {
      setComment(retry.options.comment);
      setRunTimeInMS(retry.options.runTimeInMS);
      setSkipPriorBackup(retry.options.skipPriorBackup);
      return;
    }
    const runTimes = new Set(
      eligibleTasks.map((task) => task.runTime).filter(Boolean)
    );
    if (runTimes.size !== 1) return;
    const runTime = [...runTimes][0];
    if (!runTime) return;
    setRunTimeInMS(Number(runTime.seconds) * 1000 + runTime.nanos / 1000000);
  }, [eligibleTasks, isReadRecovery, open, retry]);

  const validationErrors = useMemo(() => {
    const errors: string[] = [];
    if (eligibleTasks.length === 0) {
      errors.push(t("common.no-data"));
    }
    if (!canRun) {
      errors.push(t("task.no-permission"));
    }
    if (reasonRequired && !comment.trim()) {
      errors.push(t("task.skip-reason-required"));
    }
    if (
      action === "RUN" &&
      runTimeInMS !== undefined &&
      runTimeInMS <= Date.now()
    ) {
      errors.push(t("task.error.scheduled-time-must-be-in-the-future"));
    }
    return errors;
  }, [
    action,
    canRun,
    comment,
    eligibleTasks.length,
    reasonRequired,
    runTimeInMS,
    t,
  ]);

  if (!action) {
    return null;
  }

  const title =
    action === "RUN"
      ? pluralizedLabel(t("task.run-task"), eligibleTasks.length)
      : action === "SKIP"
        ? pluralizedLabel(t("task.skip-task"), eligibleTasks.length)
        : pluralizedLabel(t("task.cancel-task"), eligibleTasks.length);
  const confirmButtonText =
    recovery?.type === "refresh"
      ? t("common.refresh")
      : recovery?.type === "verify"
        ? t("task.check-status")
        : action === "RUN"
          ? t("common.run")
          : action === "SKIP"
            ? t("common.skip")
            : t("common.cancel");

  return (
    <Sheet onOpenChange={handleOpenChange} open={open}>
      <SheetContent aria-busy={loading} width={TASK_ROLLOUT_ACTION_SHEET_WIDTH}>
        <SheetHeader closeDisabled={loading}>
          <SheetTitle>{title}</SheetTitle>
        </SheetHeader>
        <SheetBody className="relative">
          <div className="flex h-full flex-col gap-y-4 px-1">
            <TaskRolloutRecoveryNotice recovery={recovery} />
            {!isReadRecovery && validationErrors.length > 0 && (
              <div className="rounded-xs border border-error/30 bg-error/5 px-4 py-3">
                <div className="mb-1 font-medium text-error">
                  {t("rollout.task-execution-errors")}
                </div>
                <ul className="flex list-inside list-disc flex-col gap-y-1 text-sm text-error">
                  {validationErrors.map((error) => (
                    <li key={error}>{error}</li>
                  ))}
                </ul>
              </div>
            )}

            {showStageInfo && target.stage?.environment && (
              <div className="flex shrink-0 flex-row items-center justify-start gap-x-2 overflow-y-hidden">
                <label className="font-medium text-control">
                  {t("common.stage")}
                </label>
                <PlanDetailStageEnvironment
                  environmentName={target.stage.environment}
                />
              </div>
            )}

            {showTaskInfo && (
              <div className="flex shrink-0 flex-col gap-y-1">
                <label className="text-control">
                  <span className="font-medium">{t("common.task")}</span>
                  {taskCountSuffix && (
                    <span className="opacity-80"> ({taskCountSuffix})</span>
                  )}
                </label>
                <div className="max-h-64 overflow-y-auto">
                  <ul className="flex flex-col gap-y-2 text-sm">
                    {eligibleTasks.map((task) => {
                      const errorLine = taskErrorLine(
                        task,
                        page.taskRunsByTaskName.get(task.name)?.[0]?.detail
                      );
                      return (
                        <li
                          className="flex flex-col gap-y-1"
                          data-testid="rollout-action-task"
                          key={task.name}
                        >
                          <div className="flex min-h-8 items-center gap-x-2">
                            <PlanDetailTaskDatabaseName task={task} />
                            <Badge
                              variant={
                                TASK_STATUS_VARIANT[task.status] ?? "default"
                              }
                              data-testid="task-status-chip"
                            >
                              {t(
                                `task.status.${Task_Status[task.status].toLowerCase().replaceAll("_", "-")}`
                              )}
                            </Badge>
                          </div>
                          {errorLine ? (
                            <div
                              className="truncate text-xs text-error"
                              data-testid="task-error-line"
                            >
                              {errorLine}
                            </div>
                          ) : null}
                        </li>
                      );
                    })}
                  </ul>
                </div>
              </div>
            )}

            {!isReadRecovery && action === "CANCEL" && (
              <p className="text-sm text-control-light">
                {t("task.cancel-task-description")}
              </p>
            )}

            {!isReadRecovery && action === "RUN" && (
              <div className="flex flex-col">
                <h3 className="mb-1 font-medium text-control">
                  {t("task.execution-time")}
                </h3>
                <label className="flex items-center gap-x-2 text-sm">
                  <Switch
                    checked={runTimeInMS !== undefined}
                    onCheckedChange={(checked) =>
                      setRunTimeInMS(
                        checked ? Date.now() + DEFAULT_RUN_DELAY_MS : undefined
                      )
                    }
                  />
                  <span>{t("task.schedule-for-later.self")}</span>
                </label>
                <div className="mt-1 text-sm text-control-light">
                  {runTimeInMS === undefined
                    ? t("task.run-immediately.description")
                    : t("task.schedule-for-later.description")}
                </div>
                {runTimeInMS !== undefined && (
                  <ScheduledRunTimeInput
                    className="mt-2"
                    onChange={setRunTimeInMS}
                    placeholder={t("task.select-scheduled-time")}
                    value={runTimeInMS}
                  />
                )}
              </div>
            )}

            {!isReadRecovery && action === "RUN" && hasPriorBackupTasks && (
              <div className="flex flex-col">
                <label className="inline-flex items-center gap-x-2 text-sm">
                  <Checkbox
                    checked={skipPriorBackup}
                    onCheckedChange={(checked) => setSkipPriorBackup(checked)}
                  />
                  <span>{t("task.skip-prior-backup")}</span>
                </label>
                <div className="ml-6 text-sm text-control-light">
                  {t("task.skip-prior-backup-description")}
                </div>
              </div>
            )}

            {!isReadRecovery && action === "SKIP" && (
              <FormField data-testid="skip-reason-field">
                <FormLabel htmlFor="skip-reason">
                  {t("common.reason")}
                  {reasonRequired && <span className="text-error"> *</span>}
                </FormLabel>
                <Textarea
                  id="skip-reason"
                  className="min-h-28"
                  maxLength={1000}
                  onChange={(event) => setComment(event.target.value)}
                  placeholder={t("issue.leave-a-comment")}
                  value={comment}
                />
                {reasonRequired && !comment.trim() && (
                  <FormError>{t("task.skip-reason-required")}</FormError>
                )}
              </FormField>
            )}
          </div>

          {(loading || (!isReadRecovery && permissionLoading)) && (
            <div className="absolute inset-0 flex items-center justify-center bg-background/50">
              <Loader2 className="h-6 w-6 animate-spin text-control" />
            </div>
          )}
        </SheetBody>
        <SheetFooter>
          <Button
            disabled={loading}
            onClick={() => handleOpenChange(false)}
            appearance="secondary"
          >
            {t("common.close")}
          </Button>
          <Tooltip
            content={
              !isReadRecovery && validationErrors.length > 0 ? (
                <ul className="flex list-inside list-disc flex-col gap-y-1">
                  {validationErrors.map((error) => (
                    <li key={error}>{error}</li>
                  ))}
                </ul>
              ) : null
            }
          >
            <div>
              <Button
                disabled={
                  loading ||
                  (!isReadRecovery &&
                    (permissionLoading || validationErrors.length > 0))
                }
                onClick={() =>
                  void handleConfirm({
                    allowWrite:
                      !permissionLoading && validationErrors.length === 0,
                    options: {
                      comment,
                      permissionEnvironment,
                      runTimeInMS,
                      skipPriorBackup,
                    },
                    tasks: eligibleTasks,
                    taskRuns: page.taskRuns,
                  })
                }
              >
                {loading && <Loader2 className="h-4 w-4 animate-spin" />}
                {confirmButtonText}
              </Button>
            </div>
          </Tooltip>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  );
}

const TASK_STATUS_VARIANT: Partial<
  Record<Task_Status, "success" | "secondary" | "destructive" | "warning">
> = {
  [Task_Status.DONE]: "success",
  [Task_Status.RUNNING]: "secondary",
  [Task_Status.FAILED]: "destructive",
  [Task_Status.CANCELED]: "warning",
};

// The same text the failed task's folded card shows: the failed version, then
// the error's first line without the executor's prefix.
function taskErrorLine(task: Task, detail: string | undefined) {
  if (task.status !== Task_Status.FAILED || !detail) return "";
  const fileError = isReleaseBasedTask(task)
    ? parseReleaseFileError(detail)
    : undefined;
  return fileError
    ? `${fileError.version} ${firstLineOf(fileError.message)}`
    : firstLineOf(detail);
}

function PlanDetailTaskDatabaseName({ task }: { task: Task }) {
  if (task.target) {
    return <PlanTargetDisplay showEnvironment target={task.target} />;
  }
  return <span className="truncate">{task.name.split("/").at(-1)}</span>;
}

function PlanDetailStageEnvironment({
  environmentName,
}: {
  environmentName: string;
}) {
  const environmentList = useAppStore((s) => s.environmentList);
  const environment = useMemo(
    () => useAppStore.getState().getEnvironmentByName(environmentName),
    [environmentList, environmentName]
  );

  return (
    <span className="text-sm text-control">
      {environment.title || environmentName.split("/").at(-1)}
    </span>
  );
}
