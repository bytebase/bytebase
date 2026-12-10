import {
  createContext,
  type ReactNode,
  useContext,
  useLayoutEffect,
  useReducer,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { Alert } from "@/components/ui/alert";
import { DateTimePicker } from "@/components/ui/date-time-picker";
import { pushNotification } from "@/stores";
import type { Task, TaskRun } from "@/types/proto-es/v1/rollout_service_pb";
import {
  prepareTaskRolloutSubmission,
  reconcileTaskRollout,
  submitTaskRollout,
  type TaskRolloutAction,
  type TaskRolloutOptions,
  type TaskRolloutSubmission,
} from "./taskRolloutSubmission";

export const TASK_ROLLOUT_ACTION_SHEET_WIDTH = "standard";

type Recovery =
  | { type: "refresh"; acknowledged: boolean }
  | { type: "verify"; submission: TaskRolloutSubmission; readFailed?: boolean }
  | { type: "retry"; submission: TaskRolloutSubmission };

type RecoveryRecord = { taskNames: ReadonlySet<string>; recovery: Recovery };

const createRecoveryState = () => ({
  records: new Map<string, RecoveryRecord[]>(),
  pending: new Set<string>(),
});

const TaskRolloutRecoveryContext = createContext<ReturnType<
  typeof createRecoveryState
> | null>(null);

export function TaskRolloutRecoveryProvider({
  children,
}: {
  children: ReactNode;
}) {
  const [state] = useState(createRecoveryState);
  return (
    <TaskRolloutRecoveryContext.Provider value={state}>
      {children}
    </TaskRolloutRecoveryContext.Provider>
  );
}

export function useTaskRolloutAction({
  action,
  open,
  rolloutName,
  onConfirm,
  onOpenChange,
  scope,
}: {
  action?: TaskRolloutAction;
  open: boolean;
  rolloutName?: string;
  onConfirm?: () => Promise<void> | void;
  onOpenChange: (open: boolean) => void;
  scope: Task[];
}) {
  const { t } = useTranslation();
  const ownerState = useContext(TaskRolloutRecoveryContext);
  const [localState] = useState(createRecoveryState);
  const [, redraw] = useReducer((version) => version + 1, 0);
  const state = ownerState ?? localState;
  const key = `${rolloutName}/${action}`;
  const scopeKey = `${key}/${scope
    .map((task) => task.name)
    .sort((a, b) => a.localeCompare(b))
    .join("\n")}`;
  // Matching by overlap also protects a row opened after an unresolved bulk action.
  const findRecovery = () =>
    state.records
      .get(key)
      ?.find(({ taskNames }) => scope.some((task) => taskNames.has(task.name)));
  const launcher = useRef<{ key: string; scopeKey: string }>(undefined);
  useLayoutEffect(() => {
    launcher.current = open ? { key, scopeKey } : undefined;
    return () => {
      launcher.current = undefined;
    };
  }, [key, open, scopeKey]);
  const recovery = findRecovery()?.recovery;
  const loading = state.pending.has(key);
  const isReadRecovery = Boolean(recovery && recovery.type !== "retry");
  const retry = recovery?.type === "retry" ? recovery.submission : undefined;

  const handleConfirm = async ({
    allowWrite,
    tasks,
    taskRuns,
    options,
  }: {
    allowWrite: boolean;
    tasks: Task[];
    taskRuns: TaskRun[];
    options: TaskRolloutOptions;
  }) => {
    const isActive = () => launcher.current?.scopeKey === scopeKey;
    if (!rolloutName || !action || !isActive() || state.pending.has(key))
      return;
    let record = findRecovery();
    const current = record?.recovery;
    if ((!current || current.type === "retry") && !allowWrite) return;

    const saveRecovery = (next: Recovery) => {
      if (record) {
        record.recovery = next;
      } else {
        record = {
          taskNames: new Set(tasks.map(({ name }) => name)),
          recovery: next,
        };
        state.records.set(key, [...(state.records.get(key) ?? []), record]);
      }
    };

    const refresh = async (acknowledged: boolean) => {
      saveRecovery({ type: "refresh", acknowledged });
      if (launcher.current?.key !== key) return;
      await onConfirm?.();
      const others = state.records
        .get(key)
        ?.filter((entry) => entry !== record);
      if (others?.length) state.records.set(key, others);
      else state.records.delete(key);
      if (launcher.current?.key === key) onOpenChange(false);
    };
    state.pending.add(key);
    redraw();
    try {
      if (current?.type === "refresh") {
        await refresh(current.acknowledged);
        return;
      }

      let submission: TaskRolloutSubmission;
      if (current) {
        submission = current.submission;
        let batches: TaskRolloutSubmission["batches"];
        try {
          batches = await reconcileTaskRollout(submission);
        } catch {
          saveRecovery({ type: "verify", submission, readFailed: true });
          return;
        }
        if (!batches.length) {
          await refresh(false);
          return;
        }
        const scopeChanged =
          batches.length !== submission.batches.length ||
          batches.some(
            (batch, index) =>
              batch.tasks.length !== submission.batches[index].tasks.length ||
              batch.taskRuns.length !==
                submission.batches[index].taskRuns.length
          );
        submission = {
          ...submission,
          batches,
          options: current.type === "retry" ? options : submission.options,
        };
        if (current.type === "verify" || scopeChanged) {
          saveRecovery({ type: "retry", submission });
          return;
        }
        if (
          action === "RUN" &&
          options.runTimeInMS !== undefined &&
          options.runTimeInMS <= Date.now()
        )
          return;
      } else {
        submission = await prepareTaskRolloutSubmission({
          action,
          rolloutName,
          tasks,
          taskRuns,
          options,
        });
      }

      if (!isActive()) return;
      const result = await submitTaskRollout(submission);
      if (result.batches.length) {
        saveRecovery({
          type: "verify",
          submission: { ...submission, batches: result.batches },
        });
        throw result.error;
      }
      await refresh(true);
    } catch (error) {
      pushNotification({
        module: "bytebase",
        style: "CRITICAL",
        title: t("common.error"),
        description: String(error),
      });
    } finally {
      state.pending.delete(key);
      redraw();
    }
  };

  return {
    loading,
    recovery,
    isReadRecovery,
    retry,
    handleConfirm,
    handleOpenChange: (open: boolean) => {
      if (!state.pending.has(key)) onOpenChange(open);
    },
  };
}

export function TaskRolloutRecoveryNotice({
  recovery,
}: {
  recovery?: Recovery;
}) {
  const { t } = useTranslation();
  if (!recovery) return null;
  const description =
    recovery.type === "refresh"
      ? recovery.acknowledged
        ? t("task.action-applied-refresh-needed")
        : t("task.action-verified-refresh-needed")
      : recovery.type === "retry"
        ? t("task.action-retry-remaining")
        : recovery.readFailed
          ? t("task.action-verification-failed")
          : t("task.action-outcome-unknown");
  return (
    <Alert
      variant={recovery.type === "retry" ? "warning" : "error"}
      description={description}
    />
  );
}

export function ScheduledRunTimeInput({
  className,
  onChange,
  placeholder,
  value,
}: {
  className?: string;
  onChange: (value: number | undefined) => void;
  placeholder: string;
  value: number | undefined;
}) {
  return (
    <DateTimePicker
      className={className}
      minDate={new Date()}
      onChange={(date) => onChange(date ? date.getTime() : undefined)}
      placeholder={placeholder}
      value={value === undefined ? undefined : new Date(value)}
    />
  );
}
