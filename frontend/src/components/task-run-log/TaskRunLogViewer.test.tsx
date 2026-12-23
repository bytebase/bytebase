import { create } from "@bufbuild/protobuf";
import { CheckCircle2, XCircle } from "lucide-react";
import { within } from "@testing-library/react";
import { act, createElement, useSyncExternalStore } from "react";
import { createRoot } from "react-dom/client";
import { beforeAll, beforeEach, describe, expect, test, vi } from "vitest";
import i18n from "@/lib/i18n";
import { useAgentStore } from "@/modules/agent/store/agent";
import { retry, runningCommand } from "./taskRunLogEntries";
import {
  Task_ReleaseStateSchema,
  TaskRun_Status,
  type TaskRunLogEntry,
  TaskRunLogEntry_Type,
  TaskRunLogEntrySchema,
} from "@/types/proto-es/v1/rollout_service_pb";
import {
  TaskRunLogViewer,
  type TaskRunLogViewerProps,
} from "./TaskRunLogViewer";
import type { AttemptGroup, Section } from "./types";
import type {
  UseTaskRunLogSectionsOptions,
  useTaskRunLogSections,
} from "./useTaskRunLogSections";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  appState: {
    notify: vi.fn(),
    workspace: { name: "workspaces/example" },
    currentUser: { email: "agent@example.com", workspace: "workspaces/example" },
    serverInfo: { aiEnabled: true },
  },
  useTaskRunLogData: vi.fn(),
  fetchConfiguration: vi.fn(),
  useTaskRunLogSections: vi.fn(),
  actualUseTaskRunLogSections: undefined as
    | typeof useTaskRunLogSections
    | undefined,
}));

vi.mock("./useTaskRunLogData", () => ({
  useTaskRunLogData: mocks.useTaskRunLogData,
}));

vi.mock("./useTaskRunLogSections", async (importOriginal) => {
  const actual =
    await importOriginal<typeof import("./useTaskRunLogSections")>();
  mocks.actualUseTaskRunLogSections = actual.useTaskRunLogSections;
  return { useTaskRunLogSections: mocks.useTaskRunLogSections };
});

// CopyButton reaches the app store, whose import chain is not available here.
vi.mock("@/stores/app", () => ({
  useAppStore: Object.assign(
    <T,>(selector: (state: typeof mocks.appState) => T) => selector(mocks.appState),
    { getState: () => mocks.appState }
  ),
}));
vi.mock("@/app/router", () => ({
  router: { currentRoute: { value: { fullPath: "/projects/other/plans/999" } } },
}));
vi.mock("@/modules/agent/logic/chatContext", () => ({
  getCurrentChatContext: () => "projects/other",
}));
vi.mock("@/stores/modules/v1/setting", () => ({
  useSettingV1Store: {
    getState: () => ({ getOrFetchSettingByName: mocks.fetchConfiguration }),
  },
}));

const diagnosticRunName =
  "projects/example/plans/42/rollout/stages/prod/tasks/2/taskRuns/3";
const diagnosticProps = {
  taskRunName: diagnosticRunName,
  taskRunStatus: TaskRun_Status.FAILED,
  agentHelp: { provenance: "latest" as const },
};
const diagnosticHelp = (container: HTMLElement) =>
  within(container).queryAllByTestId("task-run-diagnostic-help");

const createDefaultData = () => ({
  entries: [],
  sheet: undefined,
  sheetsMap: new Map(),
  metadataFetch: { status: "success" },
  logFetch: { status: "success" },
  sheetFetch: { status: "success", source: "sheet" },
});

const createDefaultSections = () => ({
  rows: [
    {
      kind: "section",
      id: "section-0",
      type: TaskRunLogEntry_Type.COMMAND_EXECUTE,
      label: "Command Execute",
      status: "success",
      statusIcon: CheckCircle2,
      statusClass: "text-green-600",
      duration: "2s",
      entryCount: 1,
      items: [
        {
          key: "item-0",
          time: "12:00:00.000",
          relativeTime: "",
          levelIndicator: "✓",
          levelClass: "text-green-600",
          detail: "SELECT 1;",
          detailClass: "text-gray-600",
          affectedRows: 2,
          duration: "1ms",
        },
      ],
    },
  ],
  hasMultipleReplicas: false,
  hasReleaseFiles: false,
  releaseFileGroups: [],
  replicaGroups: [],
  toggleRow: vi.fn(),
  toggleReplica: vi.fn(),
  toggleReleaseFile: vi.fn(),
  isRowExpanded: () => true,
  isReplicaExpanded: () => true,
  isReleaseFileExpanded: () => true,
  expandAll: vi.fn(),
  collapseAll: vi.fn(),
  areAllExpanded: true,
  totalSections: 1,
  totalEntries: 1,
});

const section = (
  id: string,
  label: string,
  status: "success" | "error" = "success"
): Section => ({
  kind: "section",
  id,
  type: TaskRunLogEntry_Type.COMMAND_EXECUTE,
  label,
  status,
  statusIcon: status === "error" ? XCircle : CheckCircle2,
  statusClass: status === "error" ? "text-error" : "text-success",
  duration: "1.0s",
  entryCount: 1,
  items: [
    {
      key: `${id}-item`,
      time: "12:00:00.000",
      timeMs: undefined,
      relativeTime: "",
      levelIndicator: status === "error" ? "✗" : "✓",
      levelClass: status === "error" ? "text-error" : "text-success",
      detail: `${label} entry`,
      detailClass: status === "error" ? "text-error" : "text-control",
    },
  ],
});

const largeSection = (id: string, label: string): Section => ({
  ...section(id, label),
  entryCount: 60,
  items: Array.from({ length: 60 }, (_, index) => ({
    key: `item-${index}`,
    time: `12:00:${String(index).padStart(2, "0")}.000`,
    timeMs: undefined,
    relativeTime: "",
    levelIndicator: "✓",
    levelClass: "text-success",
    detail: `ROW ${index}`,
    detailClass: "text-control",
  })),
});

const attemptGroup = (attemptCount: number, retrying = false): AttemptGroup => ({
  kind: "attempts",
  id: "attempts-0",
  duration: `${attemptCount}.0s`,
  retrying,
  attempts: Array.from({ length: attemptCount }, (_, index) => ({
    id: `attempts-0-attempt-${index + 1}`,
    number: index + 1,
    reason: `lock timeout ${index + 1}`,
    duration: "1.0s",
    sections: [
      section(`attempts-0-attempt-${index + 1}-section-0`, `Old Command ${index + 1}`, "error"),
    ],
  })),
});

// The hook result for a run with superseded attempts, with expansion driven by
// the set the test hands in.
const sectionsWithAttempts = (
  group: AttemptGroup,
  expandedRows: Set<string> = new Set()
) => ({
  ...createDefaultSections(),
  rows: [group, section("section-1", "Final Command")],
  isRowExpanded: (id: string) => expandedRows.has(id),
});

const button = (container: HTMLElement, name: RegExp) =>
  within(container).getByRole("button", { name });

const renderViewer = (props: Partial<TaskRunLogViewerProps> = {}) => {
  const container = document.createElement("div");
  const root = createRoot(container);
  const rerender = (next: Partial<TaskRunLogViewerProps>) =>
    act(() => {
      root.render(
        createElement(TaskRunLogViewer, { taskRunName: "runs/1", ...next })
      );
    });
  rerender(props);

  return {
    container,
    rerender,
    unmount: () =>
      act(() => {
        root.unmount();
      }),
  };
};

let narrowViewport = false;

beforeAll(async () => {
  await i18n.changeLanguage("en-US");
  // jsdom has no matchMedia; the spine asks it for the phone layout.
  Object.defineProperty(window, "matchMedia", {
    configurable: true,
    writable: true,
    value: (query: string) =>
      ({
        matches: narrowViewport && query === "(max-width: 639px)",
        media: query,
        addEventListener: () => {},
        removeEventListener: () => {},
      }) as unknown as MediaQueryList,
  });
});

beforeEach(() => {
  mocks.useTaskRunLogData.mockReturnValue(createDefaultData());
  mocks.useTaskRunLogSections.mockReturnValue(createDefaultSections());
});

describe("TaskRunLogViewer", () => {
  test.each(["plain", "loading", "empty"] as const)(
    "places failed-run help inside the supplied error alert in the %s layout",
    (layout) => {
      if (layout !== "plain") {
        mocks.useTaskRunLogSections.mockReturnValue({ ...createDefaultSections(), rows: [] });
        mocks.useTaskRunLogData.mockReturnValue({ ...createDefaultData(), logFetch: { status: layout === "loading" ? "loading" : "success" } });
      }
      const view = renderViewer({
        ...diagnosticProps,
        runError: "Shown failure",
        renderErrorAlert: (action) => <div role="alert">Shown failure{action}</div>,
      });
      const alert = within(view.container).getByRole("alert");
      expect(within(alert).getByRole("button", { name: "Ask Agent" })).toBeTruthy();
      expect(diagnosticHelp(view.container)).toHaveLength(1);
      view.unmount();
    }
  );
  test.each(["plain", "sole-section", "loading", "empty"] as const)(
    "shows one exact-run action in the %s FAILED layout",
    (layout) => {
      if (layout === "plain") {
        mocks.useTaskRunLogSections.mockReturnValue({
          ...createDefaultSections(),
          rows: [section("command", "Command"), section("sync", "Sync")],
        });
      } else if (layout === "loading" || layout === "empty") {
        mocks.useTaskRunLogSections.mockReturnValue({
          ...createDefaultSections(),
          rows: [],
        });
        mocks.useTaskRunLogData.mockReturnValue({
          ...createDefaultData(),
          logFetch: { status: layout === "loading" ? "loading" : "success" },
        });
      }
      const { container, unmount } = renderViewer(diagnosticProps);
      expect(diagnosticHelp(container)).toHaveLength(1);
      expect(diagnosticHelp(container)[0]?.dataset.taskRunName).toBe(
        diagnosticRunName
      );
      expect(button(container, /Ask Agent/)).toBeTruthy();
      unmount();
    }
  );

  test("opens a read-only diagnostic bound to the displayed run, not the current Plan", () => {
    mocks.fetchConfiguration.mockClear();
    const store = useAgentStore.getState();
    store.setWorkspaceName("workspaces/example", "agent@example.com");
    useAgentStore.setState({
      chats: [],
      currentChatId: null,
      queuedUserMessagesByChatId: {},
    });
    const view = renderViewer({ ...diagnosticProps, runError: "Shown failure" });
    expect(useAgentStore.getState().chats).toHaveLength(0);
    act(() => button(view.container, /Ask Agent/).click());
    const { chats, queuedUserMessagesByChatId } = useAgentStore.getState();
    expect(chats).toHaveLength(1);
    const resource = {
      kind: "plan",
      name: "projects/example/plans/42",
      project: "projects/example",
      label: "projects/example/plans/42",
    };
    expect(chats[0]?.capability).toEqual({ kind: "diagnostic", resource });
    expect(Object.keys(queuedUserMessagesByChatId)).toEqual([chats[0]?.id]);
    const queued = queuedUserMessagesByChatId[chats[0].id];
    expect(queued).toMatchObject({
      runMode: "read-only",
      resourceReferences: [resource],
    });
    expect(queued.text).toContain(diagnosticRunName);
    expect(queued.text).toContain("Shown failure");
    expect(mocks.useTaskRunLogData).toHaveBeenCalledTimes(1);
    expect(mocks.fetchConfiguration).not.toHaveBeenCalled();
    view.unmount();
  });

  test("leaves a log-only reader and a clean DONE run without an action", () => {
    mocks.useTaskRunLogData.mockReturnValue({
      ...createDefaultData(),
      taskRun: {
        name: diagnosticRunName,
        status: TaskRun_Status.FAILED,
        detail: "Existing failure",
      },
    });
    const view = renderViewer({ taskRunName: diagnosticRunName });
    expect(diagnosticHelp(view.container)).toHaveLength(0);
    view.rerender({ ...diagnosticProps, taskRunStatus: TaskRun_Status.DONE });
    expect(diagnosticHelp(view.container)).toHaveLength(0);
    view.unmount();
  });

  test("waits for a DONE snapshot before showing a completed one-time error", () => {
    const entries = [
      create(TaskRunLogEntrySchema, {
        type: TaskRunLogEntry_Type.DATABASE_SYNC,
        databaseSync: {
          startTime: { seconds: 1n, nanos: 0 },
          endTime: { seconds: 2n, nanos: 0 },
          error: "Recorded sync failure",
        },
      }),
    ];
    const props = { ...diagnosticProps, taskRunStatus: TaskRun_Status.DONE };
    const setSnapshotStatus = (status: TaskRun_Status) =>
      mocks.useTaskRunLogData.mockReturnValue({
        ...createDefaultData(),
        entries,
        logSnapshot: { taskRunName: diagnosticRunName, status },
        taskRun: {
          name: diagnosticRunName,
          status: TaskRun_Status.RUNNING,
          detail: "Stale detail",
        },
      });
    setSnapshotStatus(TaskRun_Status.RUNNING);
    const view = renderViewer(props);
    expect(diagnosticHelp(view.container)).toHaveLength(0);
    setSnapshotStatus(TaskRun_Status.DONE);
    view.rerender({ ...props, runError: "" });
    expect(diagnosticHelp(view.container)).toHaveLength(1);
    view.unmount();
  });
  test("drops the summary scaffolding for a lone section", () => {
    const { container, unmount } = renderViewer();

    // A single section has no structure worth disclosing: no summary bar, but
    // its label and entries render directly.
    expect(container.textContent).not.toContain("1 sections · 1 entries");
    expect(container.textContent).toContain("Command Execute");
    expect(container.textContent).toContain("SELECT 1;");

    unmount();
  });

  test("passes localized detail text into the section builder", () => {
    let capturedOptions: UseTaskRunLogSectionsOptions | undefined;

    mocks.useTaskRunLogSections.mockImplementation(
      (options: UseTaskRunLogSectionsOptions) => {
        capturedOptions = options;
        return createDefaultSections();
      }
    );

    const { unmount } = renderViewer();

    expect(capturedOptions?.detailText?.completed).toBe("Completed");
    expect(capturedOptions?.detailText?.backingUp).toBe("Backing up...");
    expect(
      capturedOptions?.detailText?.runningByType?.[
        TaskRunLogEntry_Type.SCHEMA_DUMP
      ]
    ).toBe("Dumping...");
    expect(capturedOptions?.detailText?.backupCompleted?.(3)).toBe(
      "completed (3 tables)"
    );

    unmount();
  });

  test("renders orphan release-file sections before labeled file headers", () => {
    mocks.useTaskRunLogSections.mockReturnValue({
      rows: [],
      hasMultipleReplicas: false,
      hasReleaseFiles: true,
      releaseFileGroups: [
        {
          id: "orphan",
          version: "",
          filePath: "",
          isOrphan: true,
          rows: [
            {
              kind: "section",
              id: "orphan-section",
              type: TaskRunLogEntry_Type.COMMAND_EXECUTE,
              label: "Orphan Command",
              status: "success",
              statusIcon: CheckCircle2,
              statusClass: "text-green-600",
              duration: "",
              entryCount: 1,
              items: [
                {
                  key: "orphan-item",
                  time: "12:00:00.000",
                  relativeTime: "",
                  levelIndicator: "✓",
                  levelClass: "text-green-600",
                  detail: "ORPHAN SELECT",
                  detailClass: "text-gray-600",
                },
              ],
            },
          ],
        },
        {
          id: "file-0",
          version: "v1",
          filePath: "001.sql",
          rows: [
            {
              kind: "section",
              id: "file-section",
              type: TaskRunLogEntry_Type.COMMAND_EXECUTE,
              label: "Release Command",
              status: "success",
              statusIcon: CheckCircle2,
              statusClass: "text-green-600",
              duration: "",
              entryCount: 1,
              items: [
                {
                  key: "file-item",
                  time: "12:00:01.000",
                  relativeTime: "",
                  levelIndicator: "✓",
                  levelClass: "text-green-600",
                  detail: "RELEASE SELECT",
                  detailClass: "text-gray-600",
                },
              ],
            },
          ],
        },
      ],
      replicaGroups: [],
      toggleRow: vi.fn(),
      toggleReplica: vi.fn(),
      toggleReleaseFile: vi.fn(),
      isRowExpanded: () => true,
      isReplicaExpanded: () => true,
      isReleaseFileExpanded: () => true,
      expandAll: vi.fn(),
      collapseAll: vi.fn(),
      areAllExpanded: true,
      totalSections: 2,
      totalEntries: 2,
    });

    const { container, unmount } = renderViewer();

    // More than one section keeps the summary bar and the disclosure chrome.
    expect(container.textContent).toContain("2 sections · 2 entries");
    expect(container.textContent).toContain("ORPHAN SELECT");
    expect(container.textContent).toContain("v1: 001.sql");
    expect(container.textContent?.indexOf("ORPHAN SELECT") ?? -1).toBeLessThan(
      container.textContent?.indexOf("v1: 001.sql") ?? -1
    );

    const buttonTexts = Array.from(container.querySelectorAll("button")).map(
      (button) => button.textContent?.trim() ?? ""
    );
    expect(buttonTexts).not.toContain("");

    unmount();
  });

  test("folds superseded attempts into one collapsed Previous attempts row", () => {
    const sections = sectionsWithAttempts(attemptGroup(2));
    mocks.useTaskRunLogSections.mockReturnValue(sections);

    const { container, unmount } = renderViewer();

    const umbrella = button(container, /Previous attempts/);
    expect(umbrella).toHaveTextContent("2 attempts");
    expect(umbrella).toHaveTextContent("2.0s");
    expect(umbrella).toHaveAttribute("aria-expanded", "false");
    expect(container.textContent).not.toContain("Attempt 1");
    expect(container.textContent).not.toContain("Old Command");
    expect(container.textContent).toContain("Final Command");
    expect(container.textContent?.indexOf("Previous attempts")).toBeLessThan(
      container.textContent?.indexOf("Final Command") ?? -1
    );

    act(() => {
      umbrella.click();
    });
    expect(sections.toggleRow).toHaveBeenCalledWith("attempts-0");

    unmount();
  });

  test("an expanded umbrella lists one nested row per attempt, each opening onto its sections", () => {
    const group = attemptGroup(2);
    const sections = sectionsWithAttempts(
      group,
      new Set(["attempts-0", "attempts-0-attempt-2"])
    );
    mocks.useTaskRunLogSections.mockReturnValue(sections);

    const { container, unmount } = renderViewer();

    const umbrella = button(container, /Previous attempts/);
    expect(umbrella).toHaveAttribute("aria-expanded", "true");
    const panelId = umbrella.getAttribute("aria-controls");
    expect(panelId).toBeTruthy();
    const panel = container.querySelector(`#${panelId}`);
    expect(panel?.querySelector("[role='list']")).not.toBeNull();

    const first = button(container, /Attempt 1/);
    const second = button(container, /Attempt 2/);
    expect(first).toHaveTextContent("failed: lock timeout 1");
    expect(first).toHaveTextContent("1.0s");
    expect(second).toHaveTextContent("failed: lock timeout 2");
    expect(first).toHaveAttribute("aria-expanded", "false");
    expect(second).toHaveAttribute("aria-expanded", "true");
    expect(container.textContent).not.toContain("Old Command 1");
    expect(container.textContent).toContain("Old Command 2");

    act(() => {
      first.click();
    });
    expect(sections.toggleRow).toHaveBeenCalledWith("attempts-0-attempt-1");

    unmount();
  });

  test("a single previous attempt expands straight to its sections", () => {
    mocks.useTaskRunLogSections.mockReturnValue(
      sectionsWithAttempts(attemptGroup(1), new Set(["attempts-0"]))
    );

    const { container, unmount } = renderViewer();

    expect(button(container, /Previous attempts/)).toHaveTextContent("1 attempt");
    expect(container.textContent).not.toContain("Attempt 1");
    expect(container.textContent).toContain("Old Command 1");

    unmount();
  });

  test("an opened superseded section shows its red error entry untouched", () => {
    mocks.useTaskRunLogSections.mockReturnValue(
      sectionsWithAttempts(
        attemptGroup(1),
        new Set(["attempts-0", "attempts-0-attempt-1-section-0"])
      )
    );

    const { container, unmount } = renderViewer();

    const entry = within(container).getByTestId("task-run-log-row");
    expect(entry).toHaveTextContent("Old Command 1 entry");
    expect(entry).toHaveTextContent("✗");
    expect(entry.querySelector(".text-error")).not.toBeNull();

    unmount();
  });

  test("a scope still retrying says so on its umbrella while the run runs", () => {
    mocks.useTaskRunLogSections.mockReturnValue(
      sectionsWithAttempts(attemptGroup(2, true))
    );

    const { container, unmount } = renderViewer({ taskRunStatus: TaskRun_Status.RUNNING });

    expect(button(container, /Previous attempts/)).toHaveTextContent(
      "2 attempts · retrying"
    );

    unmount();
  });

  test("a running run whose final attempt finished is not called retrying", () => {
    // The run can go on after the retried call, for example to its schema sync.
    mocks.useTaskRunLogSections.mockReturnValue(
      sectionsWithAttempts(attemptGroup(2, false))
    );

    const { container, unmount } = renderViewer({
      taskRunStatus: TaskRun_Status.RUNNING,
    });

    const umbrella = button(container, /Previous attempts/);
    expect(umbrella).toHaveTextContent("2 attempts");
    expect(umbrella).not.toHaveTextContent("retrying");

    unmount();
  });

  // A run whose replica stopped mid-attempt is failed with its last command
  // still unanswered in the log; pages without a status show finished runs.
  for (const taskRunStatus of [TaskRun_Status.FAILED, undefined]) {
    test(`an unfinished attempt is not called retrying when the run is ${taskRunStatus === undefined ? "of unknown status" : TaskRun_Status[taskRunStatus]}`, () => {
      mocks.useTaskRunLogSections.mockReturnValue(
        sectionsWithAttempts(attemptGroup(2, true))
      );

      const { container, unmount } = renderViewer({ taskRunStatus });

      const umbrella = button(container, /Previous attempts/);
      expect(umbrella).toHaveTextContent("2 attempts");
      expect(umbrella).not.toHaveTextContent("retrying");

      unmount();
    });
  }

  test("an umbrella with nothing after it keeps the summary chrome", () => {
    const group = attemptGroup(1);
    mocks.useTaskRunLogSections.mockReturnValue({
      ...sectionsWithAttempts(group),
      rows: [group],
    });

    const { container, unmount } = renderViewer();

    expect(container.textContent).toContain("1 sections · 1 entries");
    button(container, /Previous attempts/);

    unmount();
  });

  test("derives the dataset key from the run name and its marker count", () => {
    const seenKeys: string[] = [];
    mocks.useTaskRunLogSections.mockImplementation(
      (options: UseTaskRunLogSectionsOptions) => {
        seenKeys.push(options.datasetKey);
        return createDefaultSections();
      }
    );

    mocks.useTaskRunLogData.mockReturnValue({
      ...createDefaultData(),
      entries: [
        runningCommand(1),
        retry(2, 1),
        runningCommand(3),
        retry(4, 1),
        runningCommand(5),
      ],
    });
    const { unmount } = renderViewer();
    expect(seenKeys.at(-1)).toBe("runs/1:2");
    unmount();

    mocks.useTaskRunLogData.mockReturnValue({
      ...createDefaultData(),
      entries: [runningCommand(1), runningCommand(3)],
    });
    const plain = renderViewer();
    expect(seenKeys.at(-1)).toBe("runs/1:0");
    plain.unmount();
  });

  test("a marker resets a section's load-more state; an ordinary append keeps it", () => {
    const large = largeSection("section-0", "Big Command");
    mocks.useTaskRunLogSections.mockReturnValue({
      ...createDefaultSections(),
      rows: [large, section("section-1", "Other")],
      totalSections: 2,
      totalEntries: 61,
    });
    mocks.useTaskRunLogData.mockReturnValue({
      ...createDefaultData(),
      entries: [runningCommand(1)],
    });

    const { container, rerender, unmount } = renderViewer();
    act(() => {
      button(container, /Load more/).click();
    });
    expect(container.textContent).toContain("ROW 59");

    // `active` only reaches the mocked data hook; changing it is what makes
    // the memoized viewer render again with the new entries.
    const renderWith = (entries: TaskRunLogEntry[], active: boolean) => {
      mocks.useTaskRunLogData.mockReturnValue({ ...createDefaultData(), entries });
      rerender({ active });
    };

    renderWith([runningCommand(1), runningCommand(2)], false);
    expect(container.textContent).toContain("ROW 59");

    // The marker regroups the list, so the section instance at this position
    // no longer shows the same section; its load-more state must go with it.
    renderWith([runningCommand(1), runningCommand(2), retry(3, 1)], true);
    expect(container.textContent).not.toContain("ROW 59");

    unmount();
  });
});

describe("TaskRunLogViewer row folds", () => {
  const SHOW = "Show full statement";
  const HIDE = "Hide full statement";
  const STATEMENT = "ALTER TABLE t\n  ADD COLUMN c int;";
  const ROW_HEIGHT = 28;

  const ts = (seconds: number) => ({ seconds: BigInt(seconds), nanos: 0 });
  const transaction = (seconds: number) =>
    create(TaskRunLogEntrySchema, {
      type: TaskRunLogEntry_Type.TRANSACTION_CONTROL,
      logTime: ts(seconds),
      transactionControl: {},
    });
  const command = (seconds: number, error: string, replicaId = "") =>
    create(TaskRunLogEntrySchema, {
      type: TaskRunLogEntry_Type.COMMAND_EXECUTE,
      logTime: ts(seconds),
      replicaId,
      commandExecute: {
        logTime: ts(seconds),
        statement: STATEMENT,
        response: { logTime: ts(seconds + 1), error },
      },
    });

  // The viewer is memoized and a poll changes no prop, so new entries have to
  // arrive the way they do in the product: through the data hook's own state.
  const log = {
    entries: [] as TaskRunLogEntry[],
    listeners: new Set<() => void>(),
  };
  const subscribe = (listener: () => void) => {
    log.listeners.add(listener);
    return () => log.listeners.delete(listener);
  };

  const mountViewer = (
    entries: TaskRunLogEntry[],
    props: { taskRunStatus?: TaskRun_Status } = {}
  ) => {
    log.entries = entries;
    const view = renderViewer(props);
    const poll = (next: TaskRunLogEntry[]) =>
      act(() => {
        log.entries = next;
        for (const listener of log.listeners) listener();
      });
    const switchTo = (taskRunName: string) =>
      view.rerender({ ...props, taskRunName });
    const foldControl = () =>
      view.container.querySelector<HTMLButtonElement>(
        `button[aria-label="${SHOW}"], button[aria-label="${HIDE}"]`
      );
    const block = () =>
      view.container.querySelector<HTMLElement>('[data-log-payload="block"]');
    const sectionHeader = (label: string) => {
      const header = Array.from(
        view.container.querySelectorAll<HTMLButtonElement>(
          "button[aria-expanded]"
        )
      ).find((button) => button.textContent?.includes(label));
      if (!header) throw new Error(`no section header "${label}"`);
      return header;
    };
    return { ...view, poll, switchTo, foldControl, block, sectionHeader };
  };

  const click = (element: Element | null) => {
    if (!element) throw new Error("nothing to click");
    act(() => {
      element.dispatchEvent(
        new MouseEvent("click", { bubbles: true, cancelable: true })
      );
    });
  };

  const commandSection = String(TaskRunLogEntry_Type.COMMAND_EXECUTE);

  beforeEach(() => {
    log.listeners.clear();
    mocks.useTaskRunLogData.mockImplementation(() => ({
      ...createDefaultData(),
      entries: useSyncExternalStore(subscribe, () => log.entries),
    }));
    const actual = mocks.actualUseTaskRunLogSections;
    if (!actual) throw new Error("the sections hook was never imported");
    mocks.useTaskRunLogSections.mockImplementation(
      (options: UseTaskRunLogSectionsOptions) =>
        actual({ ...options, getSectionLabel: (type) => String(type) })
    );
  });

  test("forwards the run's status to the section builder", () => {
    const actual = mocks.actualUseTaskRunLogSections;
    let forwarded: TaskRun_Status | undefined;
    mocks.useTaskRunLogSections.mockImplementation(
      (options: UseTaskRunLogSectionsOptions) => {
        forwarded = options.taskRunStatus;
        return actual?.({ ...options, getSectionLabel: (type) => String(type) });
      }
    );

    const view = mountViewer([command(1, "ERROR: exists")], {
      taskRunStatus: TaskRun_Status.DONE,
    });

    expect(forwarded).toBe(TaskRun_Status.DONE);

    view.unmount();
  });

  test("a failed row starts folded, and one the reader unfolds stays so through collapsing its section", () => {
    const view = mountViewer([
      transaction(1),
      command(2, "ERROR: exists"),
      transaction(4),
    ]);

    expect(view.block()).toBeNull();
    click(view.foldControl());
    expect(view.block()).not.toBeNull();

    click(view.sectionHeader(commandSection));
    expect(view.foldControl()).toBeNull();
    click(view.sectionHeader(commandSection));

    expect(view.foldControl()?.getAttribute("aria-expanded")).toBe("true");
    expect(view.block()).not.toBeNull();

    view.unmount();
  });

  test("a row unfolded by clicking its statement stays unfolded through collapsing its section", () => {
    const view = mountViewer([transaction(1), command(2, ""), transaction(4)]);
    const line = () =>
      view.container.querySelector<HTMLElement>('[data-log-payload="line"]');

    click(view.sectionHeader(commandSection));
    expect(view.block()).toBeNull();
    click(line());
    expect(view.block()?.textContent).toContain("ADD COLUMN c int;");

    click(view.sectionHeader(commandSection));
    expect(line()).toBeNull();
    click(view.sectionHeader(commandSection));

    expect(view.block()?.textContent).toContain("ADD COLUMN c int;");
    expect(view.foldControl()?.getAttribute("aria-expanded")).toBe("true");

    view.unmount();
  });

  test("an unfolded row stays unfolded when the sole section gives way to the section tree", () => {
    const view = mountViewer([command(2, "ERROR: exists")]);

    expect(view.container.querySelector("button[aria-expanded]")).toBe(
      view.foldControl()
    );
    click(view.foldControl());
    expect(view.block()).not.toBeNull();

    view.poll([command(2, "ERROR: exists"), transaction(4)]);

    expect(view.sectionHeader(commandSection)).toBeDefined();
    expect(view.foldControl()?.getAttribute("aria-expanded")).toBe("true");
    expect(view.block()).not.toBeNull();

    view.unmount();
  });

  test("an unfolded row stays unfolded when a second replica appears", () => {
    const view = mountViewer([command(2, "ERROR: exists", "replica-a")]);

    click(view.foldControl());
    expect(view.block()).not.toBeNull();

    view.poll([
      command(2, "ERROR: exists", "replica-a"),
      command(6, "", "replica-b"),
    ]);

    expect(view.container.textContent).toContain(
      "Logs are grouped by replica"
    );
    const notice = within(view.container).getByText(/Logs are grouped by replica/).parentElement!;
    expect(notice).toHaveClass("text-main", "border-warning/40", "bg-warning/10", "text-sm");
    expect(notice).not.toHaveClass("text-warning");
    expect(notice.querySelector("svg")).toHaveClass("text-warning-hover");
    expect(view.block()?.textContent).toContain("ADD COLUMN c int;");

    view.unmount();
  });

  test("a row the reader unfolded stays unfolded when a retry marker folds it into Previous attempts", () => {
    const attempt = [
      transaction(1),
      command(2, "ERROR: lock timeout"),
      transaction(4),
    ];
    const view = mountViewer(attempt);
    click(view.foldControl());
    expect(view.block()).not.toBeNull();

    view.poll([...attempt, retry(5, 1), transaction(6)]);
    expect(view.block()).toBeNull();

    click(view.sectionHeader("Previous attempts"));
    expect(view.foldControl()?.getAttribute("aria-expanded")).toBe("true");
    expect(view.block()).not.toBeNull();

    view.unmount();
  });

  test("a different task run starts with no folds", () => {
    const view = mountViewer([command(2, "ERROR: exists")]);

    click(view.foldControl());
    expect(view.block()).not.toBeNull();

    view.switchTo("runs/2");
    expect(view.block()).toBeNull();

    view.unmount();
  });

  test("a failure arriving into a collapsed section leaves it collapsed, then is scrolled to", () => {
    const offsetTop = vi
      .spyOn(HTMLElement.prototype, "offsetTop", "get")
      .mockImplementation(function (this: HTMLElement) {
        const siblings = Array.from(this.parentElement?.children ?? []);
        return siblings.indexOf(this) * ROW_HEIGHT;
      });
    const offsetHeight = vi
      .spyOn(HTMLElement.prototype, "offsetHeight", "get")
      .mockReturnValue(ROW_HEIGHT);
    const clientHeight = vi
      .spyOn(HTMLElement.prototype, "clientHeight", "get")
      .mockReturnValue(10 * ROW_HEIGHT);

    const succeeded = Array.from({ length: 20 }, (_, index) =>
      command(10 + index * 2, "")
    );
    const view = mountViewer([transaction(1), ...succeeded]);

    // Opened, then shut, by the reader.
    click(view.sectionHeader(commandSection));
    click(view.sectionHeader(commandSection));
    expect(
      view.sectionHeader(commandSection).getAttribute("aria-expanded")
    ).toBe("false");

    view.poll([transaction(1), ...succeeded, command(60, "ERROR: exists")]);
    expect(
      view.sectionHeader(commandSection).getAttribute("aria-expanded")
    ).toBe("false");
    expect(view.block()).toBeNull();

    click(view.sectionHeader(commandSection));
    // Brought into view, and still folded: opening it is the reader's move.
    const failedRow = Array.from(
      view.container.querySelectorAll<HTMLElement>(
        '[data-testid="task-run-log-row"]'
      )
    ).find((row) => row.textContent?.includes("ERROR: exists"));
    expect(failedRow?.parentElement?.scrollTop).toBe(20 * ROW_HEIGHT);
    expect(view.block()).toBeNull();

    offsetTop.mockRestore();
    offsetHeight.mockRestore();
    clientHeight.mockRestore();
    view.unmount();
  });
});

describe("TaskRunLogViewer release spine", () => {
  const ts = (seconds: number) => ({ seconds: BigInt(seconds), nanos: 0 });
  const marker = (seconds: number, version: string) =>
    create(TaskRunLogEntrySchema, {
      type: TaskRunLogEntry_Type.RELEASE_FILE_EXECUTE,
      logTime: ts(seconds),
      releaseFileExecute: { version, filePath: `migrations/${version}_change.sql` },
    });
  const run = (seconds: number, error: string, range?: { start: number; end: number }) =>
    create(TaskRunLogEntrySchema, {
      type: TaskRunLogEntry_Type.COMMAND_EXECUTE,
      logTime: ts(seconds),
      commandExecute: {
        logTime: ts(seconds),
        statement: `STATEMENT ${seconds};`,
        range,
        response: { logTime: ts(seconds + 1), error },
      },
    });
  const FILES = ["001", "002", "003", "004", "005", "006", "007", "008"].map((version) => ({
    version,
    path: `migrations/${version}_change.sql`,
    sheet: `projects/p/sheets/${version}`,
  }));
  const useRelease = (entries: TaskRunLogEntry[]) =>
    mocks.useTaskRunLogData.mockReturnValue({
      ...createDefaultData(),
      entries,
      release: { name: "projects/p/releases/r1", type: 1, files: FILES },
    });

  beforeEach(() => {
    mocks.useTaskRunLogSections.mockImplementation(
      (options: UseTaskRunLogSectionsOptions) =>
        mocks.actualUseTaskRunLogSections!(options)
    );
  });

  const failedRun = () => {
    useRelease([
      marker(1, "007"),
      run(2, ""),
      marker(4, "008"),
      run(5, "ERROR: column \"c\" already exists\nDETAIL: more", { start: 10, end: 40 }),
    ]);
  };
  const failedError =
    'failed to execute release file migrations/008_change.sql (version 008): ERROR: column "c" already exists\nDETAIL: more';

  test.each(["spine", "release fallback", "replica"] as const)(
    "shows one exact-run diagnostic in the %s layout",
    (layout) => {
      const entries = [marker(1, "008"), run(2, "boom")];
      if (layout === "spine") {
        useRelease(entries);
      } else if (layout === "replica") {
        useRelease([
          { ...entries[0], replicaId: "r1" },
          { ...entries[1], replicaId: "r2" },
        ]);
      } else {
        mocks.useTaskRunLogData.mockReturnValue({
          ...createDefaultData(),
          entries,
        });
      }
      const view = renderViewer({ ...diagnosticProps, runError: failedError });
      expect(diagnosticHelp(view.container)).toHaveLength(1);
      expect(diagnosticHelp(view.container)[0]?.dataset.taskRunName).toBe(
        diagnosticRunName
      );
      expect(within(view.container).queryByTestId("release-spine") !== null).toBe(
        layout === "spine"
      );
      if (layout === "spine") {
        const row = within(view.container).getByTestId("spine-file-008-row");
        expect(within(row).getByRole("button", { name: "Ask Agent" })).toBeTruthy();
        expect(within(row).getByTestId("spine-file-008").contains(diagnosticHelp(view.container)[0])).toBe(false);
      }
      if (layout === "release fallback") {
        expect(
          button(view.container, /008: migrations\/008_change\.sql/)
        ).toBeTruthy();
      }
      if (layout === "replica") {
        expect(
          within(view.container).getAllByRole("button", {
            name: /Replica #[12]/i,
          })
        ).toHaveLength(2);
      }
      view.unmount();
    }
  );

  test.each(["spine", "plain", "empty"] as const)(
    "says that the log has expired above the %s layout",
    (layout) => {
      const render = (commandsPurged: boolean) => {
        const entries = layout === "empty" ? [] : [marker(1, "008")];
        useRelease(entries);
        const data = mocks.useTaskRunLogData();
        mocks.useTaskRunLogData.mockReturnValue({
          ...data,
          release: layout === "spine" ? data.release : undefined,
          commandsPurged,
        });
        const view = renderViewer({ taskRunStatus: TaskRun_Status.DONE });
        const text = view.container.textContent;
        view.unmount();
        return text;
      };
      expect(render(true)).toMatch(/^This log has expired/);
      expect(render(false)).not.toContain("expired");
    }
  );

  test("a failed run whose log has expired still shows the failed file and its error", () => {
    useRelease([marker(1, "007"), marker(4, "008")]);
    mocks.useTaskRunLogData.mockReturnValue({
      ...mocks.useTaskRunLogData(),
      commandsPurged: true,
    });
    const view = renderViewer({ taskRunStatus: TaskRun_Status.FAILED, runError: failedError });
    expect(view.container.textContent).toContain("This log has expired");
    expect(within(view.container).getByTestId("spine-file-008").textContent).toContain("Failed");
    expect(view.container.textContent).toContain('ERROR: column "c" already exists');
    view.unmount();
  });

  test("the failed section opens on its failed row; collapsed, its header carries the error's first line", () => {
    failedRun();
    const view = renderViewer({ taskRunStatus: TaskRun_Status.FAILED, runError: failedError });
    const header = within(view.container).getByTestId("spine-file-008");
    expect(header.getAttribute("aria-expanded")).toBe("true");
    expect(header.textContent).toContain("008");
    expect(header.textContent).toContain("Failed");
    expect(view.container.textContent).toContain('ERROR: column "c" already exists');
    // Applied sections start collapsed.
    expect(within(view.container).getByTestId("spine-file-007").getAttribute("aria-expanded")).toBe("false");

    act(() => header.click());
    expect(header.getAttribute("aria-expanded")).toBe("false");
    expect(
      within(view.container).getByTestId("spine-file-008-error").textContent
    ).toBe('ERROR: column "c" already exists');
    view.unmount();
  });

  test("the path opens the file viewer at the failed command", () => {
    failedRun();
    const onOpenFile = vi.fn();
    const view = renderViewer({ taskRunStatus: TaskRun_Status.FAILED, runError: failedError, onOpenFile });
    act(() => button(view.container, /migrations\/008_change\.sql/).click());
    expect(onOpenFile).toHaveBeenCalledWith(
      { version: "008", path: "migrations/008_change.sql" },
      {
        kind: "failed",
        error: 'ERROR: column "c" already exists\nDETAIL: more',
        range: { start: 10, end: 40 },
      }
    );
    act(() => button(view.container, /migrations\/007_change\.sql/).click());
    expect(onOpenFile).toHaveBeenLastCalledWith(
      { version: "007", path: "migrations/007_change.sql" },
      { kind: "applied" }
    );
    view.unmount();
  });

  test("the files already applied fold under one line, open indented under it in version order, and open the viewer", () => {
    failedRun();
    const onOpenFile = vi.fn();
    const view = renderViewer({ taskRunStatus: TaskRun_Status.FAILED, runError: failedError, onOpenFile });
    expect(within(view.container).getByTestId("spine-count").textContent).toContain("6 already applied");
    const trigger = within(view.container).getByTestId("spine-already-applied");
    expect(trigger.textContent).toBe("6 files already applied to this database");
    expect(trigger.getAttribute("aria-expanded")).toBe("false");
    expect(within(view.container).queryByRole("button", { name: /^Load/ })).toBeNull();
    const rows = () =>
      within(view.container)
        .queryAllByTestId("spine-already-applied-row")
        .map((row) => row.textContent?.match(/migrations\/\d+_change\.sql/)?.[0]);
    expect(rows()).toEqual([]);
    act(() => trigger.click());
    const panel = within(view.container).getByTestId("spine-already-applied-files");
    expect(within(panel).getAllByTestId("spine-already-applied-row")).toHaveLength(6);
    expect(panel.textContent).not.toContain("Applied");
    expect(rows()).toEqual([
      "migrations/001_change.sql",
      "migrations/002_change.sql",
      "migrations/003_change.sql",
      "migrations/004_change.sql",
      "migrations/005_change.sql",
      "migrations/006_change.sql",
    ]);
    act(() => button(view.container, /migrations\/001_change\.sql/).click());
    expect(onOpenFile).toHaveBeenCalledWith(
      { version: "001", path: "migrations/001_change.sql" },
      { kind: "already-applied", run: true }
    );
    view.unmount();
  });

  test("the Revisions link shows once the run applied a file, failed or done, and not when it applied none", () => {
    const revisionsLink = { href: "/projects/p/instances/i/databases/db#revision", database: "db" };
    const link = (container: HTMLElement) =>
      within(container).queryByRole("link", { name: "Revisions on db" });

    failedRun();
    const partial = renderViewer({ taskRunStatus: TaskRun_Status.FAILED, runError: failedError, revisionsLink });
    expect(link(partial.container)?.getAttribute("href")).toBe(revisionsLink.href);
    partial.unmount();

    useRelease([marker(1, "007"), run(2, "boom")]);
    const none = renderViewer({
      taskRunStatus: TaskRun_Status.FAILED,
      runError: "failed to execute release file migrations/007_change.sql (version 007): boom",
      revisionsLink,
    });
    expect(link(none.container)).toBeNull();
    none.unmount();

    useRelease([]);
    const done = renderViewer({ taskRunStatus: TaskRun_Status.DONE, revisionsLink });
    expect(link(done.container)).not.toBeNull();
    done.unmount();

    failedRun();
    const revisionPage = renderViewer({ taskRunStatus: TaskRun_Status.FAILED, runError: failedError });
    expect(link(revisionPage.container)).toBeNull();
    revisionPage.unmount();
  });

  test("a run-level error and its optional diagnostic share one alert after the files", () => {
    useRelease([marker(1, "008"), run(2, "")]);
    const error = "failed to create revision for version 008: duplicate key";
    const view = renderViewer({ taskRunStatus: TaskRun_Status.FAILED, runError: error });
    const section = within(view.container).getByTestId("spine-run-failed");
    const alert = within(section).getByRole("alert");
    expect(alert).toHaveTextContent("Run failed");
    expect(alert).toHaveTextContent(error);
    expect(alert.querySelector('[data-slot="alert-actions"]')).toBeNull();
    view.unmount();

    const withHelp = renderViewer({ ...diagnosticProps, runError: error });
    const failure = within(withHelp.container).getByRole("alert");
    expect(failure).toHaveTextContent(error);
    expect(failure.querySelector('[data-slot="alert-actions"]')).toContainElement(
      within(failure).getByRole("button", { name: "Ask Agent" })
    );
    expect(diagnosticHelp(withHelp.container)).toHaveLength(1);
    withHelp.unmount();
  });

  test("a failed file with no command response says no statement was identified and carries the run's error", () => {
    useRelease([marker(1, "008")]);
    const view = renderViewer({
      taskRunStatus: TaskRun_Status.FAILED,
      runError: "failed to execute release file migrations/008_change.sql (version 008): ORA-00942: table or view does not exist",
    });
    const content = within(view.container).getByTestId("spine-file-008-content");
    expect(content.textContent).toContain("No statement was identified");
    expect(content.textContent).toContain("ORA-00942: table or view does not exist");
    view.unmount();
  });

  test("the log-only form, without a run error or a stored state, keeps the run's defaults", () => {
    useRelease([marker(1, "007"), run(2, ""), marker(4, "008"), run(5, "boom")]);
    const view = renderViewer({ taskRunStatus: TaskRun_Status.DONE });
    expect(within(view.container).getByTestId("spine-file-008").getAttribute("aria-expanded")).toBe("false");
    expect(within(view.container).getByTestId("spine-already-applied").textContent).toBe("6 files already applied to this database");
    view.unmount();
  });

  test("the failed row opens with its statement block on a wide screen and folded below 640 px", () => {
    failedRun();
    const wide = renderViewer({ taskRunStatus: TaskRun_Status.FAILED, runError: failedError });
    expect(within(wide.container).getByText("STATEMENT 5;")).toBeDefined();
    wide.unmount();
    narrowViewport = true;
    failedRun();
    const narrow = renderViewer({ taskRunStatus: TaskRun_Status.FAILED, runError: failedError });
    expect(within(narrow.container).queryByText("STATEMENT 5;")).toBeNull();
    expect(narrow.container.textContent).toContain('ERROR: column "c" already exists');
    narrowViewport = false;
    narrow.unmount();
  });

  test("inside a file only the rows holding an error start open", () => {
    useRelease([marker(1, "008"), run(2, ""), run(4, "boom")]);
    const view = renderViewer({
      taskRunStatus: TaskRun_Status.FAILED,
      runError: "failed to execute release file migrations/008_change.sql (version 008): boom",
    });
    const content = within(view.container).getByTestId("spine-file-008-content");
    const headers = within(content).getAllByRole("button", { expanded: true });
    expect(headers.some((h) => h.textContent?.includes("Command"))).toBe(true);
    view.unmount();
    useRelease([marker(1, "008"), run(2, "")]);
    const done = renderViewer({ taskRunStatus: TaskRun_Status.FAILED, runError: "failed to execute release file migrations/008_change.sql (version 008): x" });
    expect(
      within(within(done.container).getByTestId("spine-file-008-content")).queryAllByRole("button", { expanded: true })
    ).toHaveLength(0);
    done.unmount();
  });

  test("a failed run opened without its error still marks the file whose command failed", () => {
    failedRun();
    const view = renderViewer({ taskRunStatus: TaskRun_Status.FAILED });
    expect(within(view.container).getByTestId("spine-file-008").textContent).toContain("Failed");
    view.unmount();
  });

  test("a section's accessible name carries its status", () => {
    failedRun();
    const view = renderViewer({ taskRunStatus: TaskRun_Status.FAILED, runError: failedError });
    expect(within(view.container).getByRole("button", { name: /008.*Failed/ })).toBeDefined();
    view.unmount();
  });

  test("a running or canceled file opens the viewer with no settled outcome", () => {
    useRelease([marker(1, "008"), run(2, "")]);
    const onOpenFile = vi.fn();
    const view = renderViewer({ taskRunStatus: TaskRun_Status.CANCELED, runError: "canceled", onOpenFile });
    act(() => button(view.container, /migrations\/008_change\.sql/).click());
    expect(onOpenFile).toHaveBeenCalledWith(
      { version: "008", path: "migrations/008_change.sql" },
      { kind: "unsettled" }
    );
    view.unmount();
  });

  test("without a viewer to open, file paths are plain text", () => {
    failedRun();
    const view = renderViewer({ taskRunStatus: TaskRun_Status.FAILED, runError: failedError });
    expect(within(view.container).queryByRole("button", { name: /migrations\/008_change\.sql/ })).toBeNull();
    expect(view.container.textContent).toContain("migrations/008_change.sql");
    view.unmount();
  });

  test("a re-run version reads Applied again, and every outcome names its earlier revision's deleter and time behind an icon", () => {
    const releaseState = create(Task_ReleaseStateSchema, {
      pendingRanges: [{ start: 6, end: 8 }],
      deletedRevisions: [{ version: "008", deleter: "users/alex@example.com", deleteTime: ts(1_790_000_000) }],
    });
    const info = (container: HTMLElement) =>
      within(within(container).getByTestId("spine-file-008-row")).getByTestId("spine-revision-deleted-info");

    useRelease([marker(1, "007"), run(2, ""), marker(4, "008"), run(5, "")]);
    const done = renderViewer({ taskRunStatus: TaskRun_Status.DONE, releaseState });
    expect(within(done.container).getByTestId("spine-file-008").textContent).toContain("Applied again");
    expect(within(done.container).getByTestId("spine-file-007").textContent).not.toContain("again");
    expect(info(done.container).getAttribute("aria-label")).toMatch(
      /^Earlier revision deleted .*2026.* by alex@example\.com$/
    );
    // Under "Applied" a line reads as if this run's revision was deleted.
    expect(done.container.textContent).not.toContain("alex@example.com");
    done.unmount();

    failedRun();
    const failed = renderViewer({ taskRunStatus: TaskRun_Status.FAILED, runError: failedError, releaseState });
    expect(within(failed.container).getByTestId("spine-file-008").textContent).toContain("Failed");
    expect(info(failed.container).getAttribute("aria-label")).toContain("alex@example.com");
    failed.unmount();
  });

  test("a version the stored state counted applied that the run applied reads Applied again; without a stored state, Applied", () => {
    const info = (container: HTMLElement) =>
      within(within(container).getByTestId("spine-file-008-row")).queryByTestId("spine-revision-deleted-info");
    // At rollout creation 008 had a live revision; it was deleted before the run.
    const countedApplied = create(Task_ReleaseStateSchema, { pendingRanges: [{ start: 6, end: 7 }], appliedCount: 1 });

    useRelease([marker(1, "007"), run(2, ""), marker(4, "008"), run(5, "")]);
    const view = renderViewer({ taskRunStatus: TaskRun_Status.DONE, releaseState: countedApplied });
    expect(within(view.container).getByTestId("spine-file-008").textContent).toContain("Applied again");
    expect(info(view.container)?.getAttribute("aria-label")).toBe(
      "Earlier revision deleted after this rollout was created"
    );
    expect(within(view.container).getByTestId("spine-file-007").textContent).not.toContain("again");
    view.unmount();

    const noState = renderViewer({ taskRunStatus: TaskRun_Status.DONE });
    expect(within(noState.container).getByTestId("spine-file-008").textContent).not.toContain("again");
    expect(info(noState.container)).toBeNull();
    noState.unmount();
  });

  test("the spine waits for the log: a run whose log is still loading shows the loading state", () => {
    mocks.useTaskRunLogData.mockReturnValue({
      ...createDefaultData(),
      logFetch: { status: "loading" },
      entries: [],
      release: { name: "projects/p/releases/r1", type: 1, files: FILES },
    });
    const view = renderViewer({ taskRunStatus: TaskRun_Status.FAILED, runError: "boom" });
    expect(within(view.container).queryByTestId("release-spine")).toBeNull();
    expect(view.container.textContent).toContain("Loading");
    view.unmount();
  });

  test("a run the caller gave no status for takes it from the data hook", () => {
    mocks.useTaskRunLogData.mockReturnValue({
      ...createDefaultData(),
      entries: [marker(1, "007"), run(2, ""), marker(4, "008"), run(5, "boom")],
      release: { name: "projects/p/releases/r1", type: 1, files: FILES },
      taskRun: { name: "runs/1", status: TaskRun_Status.FAILED, detail: failedError },
    });
    const view = renderViewer({});
    expect(within(view.container).getByTestId("spine-file-008").textContent).toContain("Failed");
    view.unmount();
  });

  test("the run's error alert shows only when the spine does not render", () => {
    failedRun();
    const spine = renderViewer({
      taskRunStatus: TaskRun_Status.FAILED,
      runError: failedError,
      renderErrorAlert: () => <div data-testid="error-alert" />,
    });
    expect(within(spine.container).queryByTestId("error-alert")).toBeNull();
    spine.unmount();
    mocks.useTaskRunLogData.mockReturnValue({
      ...createDefaultData(),
      entries: [
        { ...marker(1, "008"), replicaId: "r1" },
        { ...run(2, "boom"), replicaId: "r2" },
      ],
      release: { name: "projects/p/releases/r1", type: 1, files: FILES },
    });
    const replicas = renderViewer({
      taskRunStatus: TaskRun_Status.FAILED,
      runError: failedError,
      renderErrorAlert: () => <div data-testid="error-alert" />,
    });
    expect(within(replicas.container).getByTestId("error-alert")).toBeDefined();
    replicas.unmount();
  });

  test("a failed poll that keeps the entries keeps the spine", () => {
    mocks.useTaskRunLogData.mockReturnValue({
      ...createDefaultData(),
      logFetch: { status: "error", error: "network" },
      entries: [marker(1, "007"), run(2, ""), marker(4, "008"), run(5, "")],
      release: { name: "projects/p/releases/r1", type: 1, files: FILES },
    });
    const view = renderViewer({ taskRunStatus: TaskRun_Status.RUNNING });
    expect(within(view.container).getByTestId("release-spine")).toBeDefined();
    view.unmount();
  });
});
