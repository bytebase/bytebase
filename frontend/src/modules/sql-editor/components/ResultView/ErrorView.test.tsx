import { create } from "@bufbuild/protobuf";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { positionWithOffset } from "@/components/monaco/utils";
import type { SQLResultSetV1 } from "@/types";
import {
  QueryResponseSchema,
  QueryResultSchema,
} from "@/types/proto-es/v1/sql_service_pb";
import { ErrorView } from "./ErrorView";

const recovery = vi.hoisted(() => ({
  emit: vi.fn(),
  findMatches: vi.fn(),
  resultPanelMaximized: false,
  setResultPanelMaximized: vi.fn(),
}));

vi.mock("monaco-editor", () => ({ Selection: vi.fn() }));
vi.mock("@/components/monaco/utils", () => ({ positionWithOffset: vi.fn() }));
vi.mock("@/modules/sql-editor/components/StandardPanel/state", () => ({
  activeSQLEditorRef: { value: { getModel: () => ({ findMatches: recovery.findMatches }) } },
}));
vi.mock("@/modules/sql-editor/model/events", () => ({
  sqlEditorEvents: { emit: recovery.emit },
}));
vi.mock("@/modules/sql-editor/store", () => ({
  useSQLEditorStore: { getState: () => recovery },
}));
vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));

afterEach(cleanup);

test("places the editor recovery action below the query error", () => {
  const error = "relation example_table does not exist";
  const resultSet: SQLResultSetV1 = {
    ...create(QueryResponseSchema, {
      results: [
        create(QueryResultSchema, {
          statement: "SELECT * FROM example_table",
          error,
        }),
      ],
    }),
    error,
  };
  render(<ErrorView error={resultSet.error} resultSet={resultSet} />);
  const action = screen.getByRole("button", { name: "sql-editor.show-in-editor" });
  const alert = screen.getByRole("alert");
  const row = action.closest('[data-slot="alert-actions"]');
  expect(row).toHaveClass("mt-3", "flex-wrap", "gap-2");
  const footer = action.closest('[data-slot="alert-footer"]');
  expect(footer).toBeTruthy();
  expect(row?.parentElement).toBe(footer);
  expect(alert).toContainElement(action);
  expect(alert).toHaveTextContent(error);
});

test("omits the footer when the error cannot be located in the editor", () => {
  render(<ErrorView error="The query failed" />);
  expect(screen.queryByRole("button")).toBeNull();
  expect(screen.getByRole("alert").querySelector('[data-slot="alert-footer"]')).toBeNull();
});

test("restores the editor before navigating to the selected failure", () => {
  const result = create(QueryResultSchema, {
    statement: "SELECT * FROM selected_example",
    error: "Selected statement failed",
  });
  const range = { startLineNumber: 4, startColumn: 1, endLineNumber: 4, endColumn: 30 };
  recovery.resultPanelMaximized = true;
  recovery.findMatches.mockReturnValue([{ range }]);
  render(<ErrorView result={result} />);

  fireEvent.click(screen.getByRole("button", { name: "sql-editor.show-in-editor" }));

  expect(recovery.findMatches).toHaveBeenCalledWith(result.statement, false, false, false, null, false);
  expect(recovery.setResultPanelMaximized).toHaveBeenCalledWith(false);
  expect(recovery.emit).toHaveBeenCalledWith("set-editor-selection", range);
  expect(recovery.setResultPanelMaximized).toHaveBeenCalledBefore(recovery.emit);
});

test("labels the action with the syntax error of the statement that failed", () => {
  vi.mocked(positionWithOffset).mockImplementation((line, column) => [line, column]);
  const error = 'syntax error at or near "WHERE"';
  const resultSet: SQLResultSetV1 = {
    ...create(QueryResponseSchema, {
      results: [
        create(QueryResultSchema, { statement: "SELECT 1;" }),
        create(QueryResultSchema, {
          statement: " SELECT * FROM WHERE;",
          error,
          detailedError: {
            case: "syntaxError",
            value: { startPosition: { line: 1, column: 24 } },
          },
        }),
      ],
    }),
    error,
  };
  render(<ErrorView error={resultSet.error} resultSet={resultSet} />);
  expect(screen.getByRole("button", { name: "L1:C24" })).toBeTruthy();
});
