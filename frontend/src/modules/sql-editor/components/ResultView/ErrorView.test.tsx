import { create } from "@bufbuild/protobuf";
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import type { SQLResultSetV1 } from "@/types";
import { positionWithOffset } from "@/components/monaco/utils";
import {
  QueryResponseSchema,
  QueryResultSchema,
} from "@/types/proto-es/v1/sql_service_pb";
import { ErrorView } from "./ErrorView";

vi.mock("monaco-editor", () => ({ Selection: vi.fn() }));
vi.mock("@/components/monaco/utils", () => ({ positionWithOffset: vi.fn() }));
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
