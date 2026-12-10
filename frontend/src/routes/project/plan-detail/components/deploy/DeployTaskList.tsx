import { useCallback, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { router } from "@/app/router";
import { buildTaskDetailRoute } from "@/app/router/routeHelpers";
import { Button } from "@/components/ui/button";
import { useLatestRef } from "@/hooks/useLatestRef";
import { useOnKeyChange } from "@/hooks/useOnKeyChange";
import {
  type Stage,
  type Task,
  type TaskRun,
} from "@/types/proto-es/v1/rollout_service_pb";
import { usePlanDetailContext } from "../../shell/PlanDetailContext";
import { DeployTaskItem } from "./DeployTaskItem";
import { DeployTaskToolbar } from "./DeployTaskToolbar";
import {
  type FoldedStatementSummary,
  statementSummaryForTarget,
} from "./foldedTaskDescription";
import { isDeployTaskSelectable } from "./taskActionState";

const DEFAULT_PAGE_SIZE = 20;
const EMPTY_TASK_RUNS: TaskRun[] = [];

// Every task is folded on load, release and UIOps alike (the folded card says
// what happened). Only a task the URL names opens: it is the reader's focus.
const initialExpandedNames = (
  tasks: Task[],
  selectedTaskName?: string
): Set<string> =>
  selectedTaskName && tasks.some((task) => task.name === selectedTaskName)
    ? new Set([selectedTaskName])
    : new Set();

// Grow the page so a deep-linked task beyond the first page is visible.
const initialDisplayedCount = (
  tasks: Task[],
  selectedTaskName?: string
): number => {
  const index = selectedTaskName
    ? tasks.findIndex((task) => task.name === selectedTaskName)
    : -1;
  return Math.max(DEFAULT_PAGE_SIZE, index + 1);
};

export function DeployTaskList({
  stage,
  readonly = false,
  active = true,
}: {
  stage: Stage;
  readonly?: boolean;
  // Every stage's list stays mounted (visibility is the parent's concern);
  // `active` marks the one the user is looking at. The default card expansion
  // (Monaco + log fetch) is deferred to the first activation so loading the
  // page doesn't mount every stage's editors at once.
  active?: boolean;
}) {
  const { t } = useTranslation();
  const page = usePlanDetailContext();
  // One summary object per target, rebuilt only when the plan check runs
  // change, so the memoized cards see the same prop across poll ticks.
  const statementSummaries = useMemo(() => {
    const byTarget = new Map<string, FoldedStatementSummary | undefined>();
    for (const task of stage.tasks) {
      byTarget.set(
        task.target,
        statementSummaryForTarget(page.planCheckRuns, task.target)
      );
    }
    return byTarget;
  }, [page.planCheckRuns, stage.tasks]);
  // Full task resource name resolved from the task resource route.
  const selectedTaskName = page.selectedTaskName;
  const filteredTasks = stage.tasks;
  // The stage object is rebuilt every poll tick, so passing it to the memoized
  // cards would re-render all of them each tick. The cards take the stage's
  // stable identity as primitives and reach the live object through this stable
  // accessor only when the action panel opens.
  const stageRef = useLatestRef(stage);
  const getStage = useCallback(() => stageRef.current, [stageRef]);
  const isTaskInStage = (name: string | undefined): name is string =>
    !!name && filteredTasks.some((task) => task.name === name);

  const [activated, setActivated] = useState(active);
  const [displayedTaskCount, setDisplayedTaskCount] = useState(() =>
    initialDisplayedCount(filteredTasks, selectedTaskName)
  );
  const [expandedTaskNames, setExpandedTaskNames] = useState<Set<string>>(() =>
    active ? initialExpandedNames(filteredTasks, selectedTaskName) : new Set()
  );
  const [selectedTaskNames, setSelectedTaskNames] = useState<Set<string>>(
    new Set()
  );
  // A card scrolls into view only for an EXTERNAL arrival (a shared link or
  // back/forward), never for a task route this list wrote itself. The explicit
  // card-open handler records the value here, and the route-settle handler below
  // CONSUMES it (one-shot). A persistent marker would misread a later external
  // navigation back to a previously self-opened task as a self-write and fail
  // to scroll (BYT-9765).
  const pendingSelfWriteRef = useRef<string | undefined>(undefined);
  const [arrivalTaskName, setArrivalTaskName] = useState<string | undefined>(
    () => (isTaskInStage(selectedTaskName) ? selectedTaskName : undefined)
  );
  // Latest expansion, read by the stable toggle callback without being a dep.
  const expandedTaskNamesRef = useRef(expandedTaskNames);
  expandedTaskNamesRef.current = expandedTaskNames;

  // filteredTasks identity is poll-stable (snapshot gate), so the join runs
  // only when the stage's task set actually changed.
  const taskNamesKey = useMemo(
    () => filteredTasks.map((task) => task.name).join(","),
    [filteredTasks]
  );

  // First activation of a lazily-mounted list: seed the default expansion
  // during render (same BYT-9763 idiom as below) so the stage's first visible
  // paint already shows the right card open.
  if (active && !activated) {
    setActivated(true);
    setDisplayedTaskCount(
      initialDisplayedCount(filteredTasks, selectedTaskName)
    );
    setExpandedTaskNames(initialExpandedNames(filteredTasks, selectedTaskName));
  }

  // When the visible task set changes (a plan edit, a filter change), re-derive
  // the list state during render (useOnKeyChange / BYT-9763), so the first paint
  // after the change already shows the right task expanded. Keyed on task
  // names, not statuses, so polling-driven status changes never reset the
  // user's expansion mid-view.
  useOnKeyChange(taskNamesKey, () => {
    setDisplayedTaskCount(
      initialDisplayedCount(filteredTasks, selectedTaskName)
    );
    // A never-activated (still hidden) list keeps everything collapsed — its
    // default expansion is seeded on first activation above.
    setExpandedTaskNames(
      activated
        ? initialExpandedNames(filteredTasks, selectedTaskName)
        : new Set()
    );
    setSelectedTaskNames((prev) => {
      const remaining = [...prev].filter((taskName) =>
        filteredTasks.some((task) => task.name === taskName)
      );
      return remaining.length === prev.size ? prev : new Set(remaining);
    });
  });

  // When a task route settles in this stage, focus + reveal it. Scroll only
  // when it is an external arrival (not a route we just wrote) — decided
  // here, once the route has settled, so the transient render during our own
  // write can't be mistaken for an arrival.
  useOnKeyChange(selectedTaskName ?? "", () => {
    // Consume the one-shot self-write marker: this settled route value counts
    // as a self-write only if it matches what we just wrote.
    const wasSelfWrite = selectedTaskName === pendingSelfWriteRef.current;
    pendingSelfWriteRef.current = undefined;
    if (isTaskInStage(selectedTaskName)) {
      const index = filteredTasks.findIndex(
        (task) => task.name === selectedTaskName
      );
      setExpandedTaskNames((prev) =>
        prev.has(selectedTaskName) ? prev : new Set(prev).add(selectedTaskName)
      );
      setDisplayedTaskCount((count) => Math.max(count, index + 1));
      setArrivalTaskName(wasSelfWrite ? undefined : selectedTaskName);
    } else {
      setArrivalTaskName(undefined);
    }
  });

  const { isEditing, bypassLeaveGuardOnce } = page;
  const taskNavigationRef = useLatestRef({
    active,
    bypassLeaveGuardOnce,
    isEditing,
    readonly,
    selectedTaskName,
  });

  const visibleTasks = filteredTasks.slice(0, displayedTaskCount);
  const hasMoreTasks = filteredTasks.length > displayedTaskCount;
  const remainingTasksCount = filteredTasks.length - displayedTaskCount;
  const selectedTasks = useMemo(
    () => filteredTasks.filter((task) => selectedTaskNames.has(task.name)),
    [filteredTasks, selectedTaskNames]
  );

  // One control per card: toggle it open or closed (local state; keep-alive
  // preserves it across stage switches). Explicitly opening a task also pushes
  // its resource route. Stable identities so the memoized cards don't re-render
  // when the list does.
  const toggleTask = useCallback(
    (task: Task) => {
      const willExpand = !expandedTaskNamesRef.current.has(task.name);
      setExpandedTaskNames((prev) => {
        const next = new Set(prev);
        if (next.has(task.name)) next.delete(task.name);
        else next.add(task.name);
        return next;
      });
      const navigation = taskNavigationRef.current;
      if (
        willExpand &&
        navigation.active &&
        !navigation.readonly &&
        navigation.selectedTaskName !== task.name
      ) {
        // Only this explicit card-open writes a task route. Expansion state
        // survives keep-alive switches, but cannot rewrite Back/Forward or an
        // explicit stage/phase selection.
        pendingSelfWriteRef.current = task.name;
        if (navigation.isEditing) {
          navigation.bypassLeaveGuardOnce();
        }
        void router.push(buildTaskDetailRoute(task.name), {
          preventScrollReset: true,
        });
      }
    },
    [taskNavigationRef]
  );
  const toggleSelect = useCallback((task: Task) => {
    setSelectedTaskNames((prev) => {
      const next = new Set(prev);
      if (next.has(task.name)) next.delete(task.name);
      else next.add(task.name);
      return next;
    });
  }, []);

  return (
    <div className="w-full">
      {!readonly && (
        <DeployTaskToolbar
          allTasks={filteredTasks}
          onActionComplete={async () => {
            await page.refreshState({ requireRollout: true });
          }}
          onClearSelection={() => setSelectedTaskNames(new Set())}
          onSelectAll={() =>
            setSelectedTaskNames(
              new Set(
                filteredTasks
                  .filter((task) => isDeployTaskSelectable(task))
                  .map((task) => task.name)
              )
            )
          }
          selectedTasks={selectedTasks}
          stage={stage}
        />
      )}

      <div className="task-list flex flex-col gap-3 px-4 py-3">
        {visibleTasks.map((task) => (
          <DeployTaskItem
            active={active}
            currentUser={page.currentUser}
            deepLinked={arrivalTaskName === task.name}
            key={task.name}
            isExpanded={expandedTaskNames.has(task.name)}
            isSelected={selectedTaskNames.has(task.name)}
            isSelectable={!readonly && isDeployTaskSelectable(task)}
            issue={page.issue}
            onRefresh={async () => {
              await page.refreshState({ requireRollout: true });
            }}
            onToggleExpand={toggleTask}
            onToggleSelect={toggleSelect}
            plan={page.plan}
            project={page.project}
            rolloutName={page.rollout?.name ?? ""}
            getStage={getStage}
            stageEnvironment={stage.environment}
            task={task}
            taskRuns={page.taskRunsByTaskName.get(task.name) ?? EMPTY_TASK_RUNS}
            statementSummary={statementSummaries.get(task.target)}
          />
        ))}

        {filteredTasks.length === 0 && (
          <div className="py-8 text-center text-control-light">
            {t("rollout.task.no-tasks")}
          </div>
        )}

        {hasMoreTasks && (
          <div className="flex justify-start">
            <Button
              onClick={() =>
                setDisplayedTaskCount((count) =>
                  Math.min(count + DEFAULT_PAGE_SIZE, filteredTasks.length)
                )
              }
              size="xs"
              appearance="secondary"
            >
              {t("common.show-more")} ({remainingTasksCount}{" "}
              {t("common.remaining")})
            </Button>
          </div>
        )}
      </div>
    </div>
  );
}
