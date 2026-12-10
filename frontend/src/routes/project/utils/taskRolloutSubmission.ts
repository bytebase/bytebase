import { create } from "@bufbuild/protobuf";
import { TimestampSchema } from "@bufbuild/protobuf/wkt";
import { createContextValues } from "@connectrpc/connect";
import { rolloutServiceClientConnect } from "@/api";
import { silentContextKey } from "@/api/context-key";
import { listAllTaskRuns } from "@/api/taskRun";
import {
  BatchCancelTaskRunsRequestSchema,
  BatchRunTasksRequestSchema,
  BatchSkipTasksRequestSchema,
  GetRolloutRequestSchema,
  type Task,
  type TaskRun,
  TaskRun_Status,
} from "@/types/proto-es/v1/rollout_service_pb";
import { extractStageUID, extractTaskNameFromTaskRunName } from "@/utils";
import { RUNNABLE_TASK_STATUSES } from "../issue-detail/utils/rollout";

export type TaskRolloutAction = "RUN" | "SKIP" | "CANCEL";

export type TaskRolloutOptions = {
  comment: string;
  permissionEnvironment?: string;
  runTimeInMS?: number;
  skipPriorBackup: boolean;
};

type Batch = {
  stageName: string;
  tasks: Task[];
  taskRuns: string[];
};

export type TaskRolloutSubmission = {
  action: TaskRolloutAction;
  rolloutName: string;
  options: TaskRolloutOptions;
  priorRunNames: ReadonlySet<string>;
  batches: Batch[];
};

const isCancelable = (run: TaskRun) =>
  run.status === TaskRun_Status.PENDING ||
  run.status === TaskRun_Status.AVAILABLE ||
  run.status === TaskRun_Status.RUNNING;

export async function prepareTaskRolloutSubmission({
  action,
  rolloutName,
  tasks,
  taskRuns,
  options,
}: {
  action: TaskRolloutAction;
  rolloutName: string;
  tasks: Task[];
  taskRuns: TaskRun[];
  options: TaskRolloutOptions;
}): Promise<TaskRolloutSubmission> {
  const batchesByStage = new Map<string, Batch>();
  for (const task of tasks) {
    const stageId = extractStageUID(task.name);
    if (!stageId) continue;
    const stageName = `${rolloutName}/stages/${stageId}`;
    const batch = batchesByStage.get(stageName) ?? {
      stageName,
      tasks: [],
      taskRuns: [],
    };
    batch.tasks.push(task);
    batchesByStage.set(stageName, batch);
  }

  const batches = [...batchesByStage.values()];
  if (action === "CANCEL") {
    // Discover every exact run ID before sending any of the cancellation RPCs.
    for (const batch of batches) {
      const selectedTasks = new Set(batch.tasks.map((task) => task.name));
      const stageRuns = await listAllTaskRuns(`${batch.stageName}/tasks/-`);
      batch.taskRuns = stageRuns
        .filter(
          (run) =>
            isCancelable(run) &&
            selectedTasks.has(extractTaskNameFromTaskRunName(run.name))
        )
        .map((run) => run.name);
    }
  }

  return {
    action,
    rolloutName,
    options,
    priorRunNames: new Set(
      action === "RUN" ? taskRuns.map((run) => run.name) : []
    ),
    batches:
      action === "CANCEL" ? batches.filter((b) => b.taskRuns.length) : batches,
  };
}

export async function submitTaskRollout({
  action,
  batches,
  options,
}: TaskRolloutSubmission): Promise<{ batches: Batch[]; error?: unknown }> {
  if (action === "CANCEL") {
    const results = await Promise.allSettled(
      batches.map(async ({ stageName, taskRuns }) =>
        rolloutServiceClientConnect.batchCancelTaskRuns(
          create(BatchCancelTaskRunsRequestSchema, {
            parent: `${stageName}/tasks/-`,
            taskRuns,
          })
        )
      )
    );
    const failed = results.find((result) => result.status === "rejected");
    return {
      batches: batches.filter(
        (_, index) => results[index].status === "rejected"
      ),
      error: failed?.reason,
    };
  }

  for (const [index, batch] of batches.entries()) {
    const tasks = batch.tasks.map((task) => task.name);
    try {
      if (action === "RUN") {
        const { runTimeInMS, skipPriorBackup } = options;
        await rolloutServiceClientConnect.batchRunTasks(
          create(BatchRunTasksRequestSchema, {
            parent: batch.stageName,
            tasks,
            skipPriorBackup,
            runTime:
              runTimeInMS === undefined
                ? undefined
                : create(TimestampSchema, {
                    seconds: BigInt(Math.floor(runTimeInMS / 1000)),
                    nanos: (runTimeInMS % 1000) * 1000000,
                  }),
          })
        );
      } else {
        await rolloutServiceClientConnect.batchSkipTasks(
          create(BatchSkipTasksRequestSchema, {
            parent: batch.stageName,
            tasks,
            reason: options.comment,
          })
        );
      }
    } catch (error) {
      return { batches: batches.slice(index), error };
    }
  }
  return { batches: [] };
}

export async function reconcileTaskRollout({
  action,
  batches,
  priorRunNames,
  rolloutName,
}: TaskRolloutSubmission): Promise<Batch[]> {
  const options = {
    contextValues: createContextValues().set(silentContextKey, true),
  };
  const [rollout, runs] = await Promise.all([
    rolloutServiceClientConnect.getRollout(
      create(GetRolloutRequestSchema, { name: rolloutName }),
      options
    ),
    action === "SKIP"
      ? []
      : listAllTaskRuns(`${rolloutName}/stages/-/tasks/-`, options),
  ]);
  if (rollout.name !== rolloutName) throw new Error("Unexpected rollout");
  const tasksByName = new Map(
    rollout.stages.flatMap((stage) =>
      stage.tasks.map((task) => [task.name, task] as const)
    )
  );
  const cancelableRuns = new Set(
    runs.filter(isCancelable).map((run) => run.name)
  );
  // A fast run can already be FAILED again. Compare run identities, not just
  // the task's current status, before permitting another execution request.
  const advancedTasks = new Set(
    runs
      .filter((run) => !priorRunNames.has(run.name))
      .map((run) => extractTaskNameFromTaskRunName(run.name))
  );
  return batches.flatMap((batch) => {
    const taskRuns = batch.taskRuns.filter((run) => cancelableRuns.has(run));
    const cancelableTaskNames = new Set(
      taskRuns.map(extractTaskNameFromTaskRunName)
    );
    const tasks = batch.tasks.flatMap(({ name }) => {
      const task = tasksByName.get(name);
      if (!task) return [];
      const canRetry =
        action === "CANCEL"
          ? cancelableTaskNames.has(name)
          : RUNNABLE_TASK_STATUSES.includes(task.status) &&
            (action !== "RUN" || !advancedTasks.has(name));
      return canRetry ? [task] : [];
    });
    return tasks.length
      ? [
          {
            ...batch,
            tasks,
            taskRuns: taskRuns.filter((run) =>
              tasks.some(
                (task) => task.name === extractTaskNameFromTaskRunName(run)
              )
            ),
          },
        ]
      : [];
  });
}
