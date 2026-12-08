import { create } from "@bufbuild/protobuf";
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import type { SQLResultSetV1 } from "@/types";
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
  expect(action.closest('[data-slot="alert-actions"]')).toHaveClass("mt-3");
  expect(alert).toContainElement(action);
  expect(alert).toHaveTextContent(error);
});
