import { create } from "@bufbuild/protobuf";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeAll, beforeEach, expect, test, vi } from "vitest";
import type {
  RevisionsLinkTarget,
  OpenReleaseFile,
} from "@/components/task-run-log/ReleaseSpineView";
import i18n from "@/lib/i18n";
import { Release_Type } from "@/types/proto-es/v1/release_service_pb";
import {
  Task_Status,
  type TaskRun,
  TaskRun_Status,
  TaskRunSchema,
  TaskSchema,
} from "@/types/proto-es/v1/rollout_service_pb";
import { DeployTaskBody } from "./DeployTaskBody";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  release: undefined as { type: number; files: unknown[] } | undefined,
  openViewer: vi.fn(),
}));

vi.mock("@/hooks/useAppState", () => ({
  useReleaseByName: () => mocks.release,
}));
vi.mock("../release/ReleaseFileViewer", () => ({
  useOpenReleaseFile: () => mocks.openViewer,
}));
vi.mock("@/components/monaco", () => ({ ReadonlyMonaco: () => null }));
vi.mock("./DeployTaskGeneratedSql", () => ({
  DeployTaskGeneratedSql: () => <div data-testid="generated-sql" />,
}));
vi.mock("./DeployLatestTaskRunInfo", () => ({
  DeployLatestTaskRunInfo: ({
    revisionsLink,
    onOpenFile,
  }: {
    revisionsLink?: RevisionsLinkTarget;
    onOpenFile?: OpenReleaseFile;
  }) => (
    <>
      <a data-testid="revisions-link" href={revisionsLink?.href} />
      <button
        data-testid="open-file"
        onClick={() =>
          onOpenFile?.(
            { version: "20261127", path: "schema/*.sql" },
            { kind: "applied" }
          )
        }
      />
    </>
  ),
}));

beforeAll(async () => {
  await i18n.changeLanguage("en-US");
});

beforeEach(() => {
  mocks.release = { type: Release_Type.DECLARATIVE, files: [] };
  mocks.openViewer.mockReset();
});

const releaseTask = create(TaskSchema, {
  status: Task_Status.DONE,
  target: "instances/prod/databases/tenant_01",
  payload: {
    case: "databaseUpdate",
    value: { source: { case: "release", value: "projects/p/releases/r" } },
  },
});

const render = (latestTaskRun?: TaskRun) => {
  const container = document.createElement("div");
  const root = createRoot(container);
  act(() =>
    root.render(
      <DeployTaskBody
        historyCount={1}
        isStatementLoading={false}
        isTruncated={false}
        latestTaskRun={latestTaskRun}
        onShowHistory={() => {}}
        projectId="p"
        statement=""
        task={releaseTask}
        timingDisplay="48.7 ms"
      />
    )
  );
  return {
    editor: () => container.querySelector('[data-testid="generated-sql"]'),
    openFile: () =>
      act(() =>
        container
          .querySelector<HTMLElement>('[data-testid="open-file"]')
          ?.click()
      ),
    link: () =>
      container
        .querySelector('[data-testid="revisions-link"]')
        ?.getAttribute("href"),
    unmount: () => act(() => root.unmount()),
  };
};

const runOf = (status: TaskRun_Status) =>
  create(TaskRunSchema, { name: "runs/1", status });

test("a done declarative run shows the generated SQL and no link, since it writes no revision", () => {
  const view = render(runOf(TaskRun_Status.DONE));
  expect(view.editor()).not.toBeNull();
  expect(view.link()).toBeNull();
  view.unmount();
});

test("a failed or not yet run declarative task has no editor", () => {
  const failed = render(runOf(TaskRun_Status.FAILED));
  expect(failed.editor()).toBeNull();
  failed.unmount();
  const notRun = render();
  expect(notRun.editor()).toBeNull();
  notRun.unmount();
});

test("a migration release keeps the Revisions link and no generated SQL", () => {
  mocks.release = { type: Release_Type.VERSIONED, files: [] };
  const view = render(runOf(TaskRun_Status.DONE));
  expect(view.editor()).toBeNull();
  expect(view.link()).toMatch(/#revision$/);
  view.unmount();
});

test("a file opened from a declarative run tells the viewer its path may be a pattern", () => {
  const view = render(runOf(TaskRun_Status.DONE));
  view.openFile();
  expect(mocks.openViewer.mock.calls[0][0]).toMatchObject({
    file: { path: "schema/*.sql" },
    declarative: true,
  });
  view.unmount();
});
