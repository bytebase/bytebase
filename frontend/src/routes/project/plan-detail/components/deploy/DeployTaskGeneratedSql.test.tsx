import { create } from "@bufbuild/protobuf";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeAll, beforeEach, expect, test, vi } from "vitest";
import i18n from "@/lib/i18n";
import {
  TaskRun_Status,
  TaskRunLogEntry_Type,
  TaskRunLogEntrySchema,
  TaskRunSchema,
} from "@/types/proto-es/v1/rollout_service_pb";
import { DeployTaskGeneratedSql } from "./DeployTaskGeneratedSql";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  useFinishedTaskRunLogEntries: vi.fn(),
}));

vi.mock("@/components/task-run-log/useTaskRunLogData", () => ({
  useFinishedTaskRunLogEntries: mocks.useFinishedTaskRunLogEntries,
}));

vi.mock("@/components/monaco", () => ({
  ReadonlyMonaco: ({ content }: { content: string }) => (
    <pre data-testid="generated-sql">{content}</pre>
  ),
}));

beforeAll(async () => {
  await i18n.changeLanguage("en-US");
});

beforeEach(() => {
  mocks.useFinishedTaskRunLogEntries.mockReset();
});

const statement = (seconds: number, text: string) =>
  create(TaskRunLogEntrySchema, {
    type: TaskRunLogEntry_Type.COMMAND_EXECUTE,
    logTime: { seconds: BigInt(seconds), nanos: 0 },
    commandExecute: { statement: text },
  });

const render = () => {
  const container = document.createElement("div");
  const root = createRoot(container);
  act(() =>
    root.render(
      <DeployTaskGeneratedSql
        taskRun={create(TaskRunSchema, {
          name: "projects/p/plans/1/rollout/stages/test/tasks/1/taskRuns/1",
          status: TaskRun_Status.DONE,
        })}
      />
    )
  );
  return {
    container,
    unmount: () => act(() => root.unmount()),
  };
};

test("a run that ran statements shows them under Statement", () => {
  mocks.useFinishedTaskRunLogEntries.mockReturnValue({
    entries: [
      statement(1, "ALTER TABLE t ADD COLUMN c int;"),
      statement(2, "\nALTER TABLE t ADD UNIQUE (c)"),
    ],
    status: "success",
  });
  const view = render();
  expect(view.container.textContent).toContain("Statement");
  expect(
    view.container.querySelector('[data-testid="generated-sql"]')?.textContent
  ).toBe("ALTER TABLE t ADD COLUMN c int;\nALTER TABLE t ADD UNIQUE (c);");
  view.unmount();
});

test("a run that ran nothing says the database already matches the schema", () => {
  mocks.useFinishedTaskRunLogEntries.mockReturnValue({
    entries: [],
    status: "success",
  });
  const view = render();
  expect(view.container.textContent).toBe(
    "Already up to date. The database matches the schema."
  );
  view.unmount();
});

test("while the log loads the editor's place holds Loading, and a failed load shows nothing", () => {
  mocks.useFinishedTaskRunLogEntries.mockReturnValue({
    entries: [],
    status: "loading",
  });
  const loading = render();
  expect(loading.container.textContent).toContain("Statement");
  expect(loading.container.textContent).toContain("Loading");
  loading.unmount();

  mocks.useFinishedTaskRunLogEntries.mockReturnValue({
    entries: [],
    status: "error",
  });
  const failed = render();
  expect(failed.container.textContent).toBe("");
  failed.unmount();
});
