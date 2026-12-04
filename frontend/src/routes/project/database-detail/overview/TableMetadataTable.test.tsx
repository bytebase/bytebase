import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { Engine } from "@/types/proto-es/v1/common_pb";
import type { Database } from "@/types/proto-es/v1/database_service_pb";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  useTranslation: vi.fn(() => ({
    t: (key: string) => key,
  })),
  getDatabaseEngine: vi.fn(() => Engine.POSTGRES),
  bytesToString: vi.fn((value: number) => `${value} B`),
  hasSchemaProperty: vi.fn(() => true),
}));

let TableMetadataTable: typeof import("./TableMetadataTable").TableMetadataTable;

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: mocks.useTranslation,
}));

vi.mock("@/utils", () => ({
  bytesToString: mocks.bytesToString,
  getDatabaseEngine: mocks.getDatabaseEngine,
  hasSchemaProperty: mocks.hasSchemaProperty,
}));

vi.mock("@/components/ui/table", () => ({
  Table: ({
    children,
    ...props
  }: React.TableHTMLAttributes<HTMLTableElement>) => (
    <table {...props}>{children}</table>
  ),
  TableBody: ({
    children,
    ...props
  }: React.HTMLAttributes<HTMLTableSectionElement>) => (
    <tbody {...props}>{children}</tbody>
  ),
  TableCell: ({
    children,
    ...props
  }: React.TdHTMLAttributes<HTMLTableCellElement>) => (
    <td {...props}>{children}</td>
  ),
  TableHead: ({
    children,
    ...props
  }: React.ThHTMLAttributes<HTMLTableCellElement>) => (
    <th {...props}>{children}</th>
  ),
  TableHeader: ({
    children,
    ...props
  }: React.HTMLAttributes<HTMLTableSectionElement>) => (
    <thead {...props}>{children}</thead>
  ),
  TableRow: ({
    children,
    ...props
  }: React.HTMLAttributes<HTMLTableRowElement>) => (
    <tr {...props}>{children}</tr>
  ),
}));

const renderIntoContainer = (element: ReturnType<typeof createElement>) => {
  const container = document.createElement("div");
  const root = createRoot(container);

  return {
    container,
    render: () => {
      act(() => {
        root.render(element);
      });
    },
    unmount: () =>
      act(() => {
        root.unmount();
      }),
  };
};

const flush = async () => {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
  });
};

const click = (element: HTMLElement) => {
  act(() => {
    element.dispatchEvent(
      new MouseEvent("click", { bubbles: true, cancelable: true })
    );
  });
};

const makeDatabase = (): Database =>
  ({
    name: "instances/inst1/databases/db",
    project: "projects/proj1",
    instanceResource: {
      name: "instances/inst1",
      engine: Engine.POSTGRES,
    },
  }) as Database;

beforeEach(async () => {
  mocks.useTranslation.mockReset();
  mocks.useTranslation.mockReturnValue({
    t: (key: string) => key,
  });
  mocks.getDatabaseEngine.mockReset();
  mocks.getDatabaseEngine.mockReturnValue(Engine.POSTGRES);
  mocks.bytesToString.mockReset();
  mocks.bytesToString.mockImplementation((value: number) => `${value} B`);
  mocks.hasSchemaProperty.mockReset();
  mocks.hasSchemaProperty.mockReturnValue(true);

  vi.resetModules();
  ({ TableMetadataTable } = await import("./TableMetadataTable"));
});

describe("TableMetadataTable", () => {
  test("opens table detail when clicking a row and omits table-level classification", async () => {
    const onRowClick = vi.fn();
    const { container, render, unmount } = renderIntoContainer(
      createElement(TableMetadataTable, {
        database: makeDatabase(),
        schemaName: "public",
        rows: [
          {
            name: "audit",
            rowCount: 0,
            dataSize: 128n,
            indexSize: 64n,
            comment: "audit table",
            partitions: [],
          } as never,
        ],
        onRowClick,
      })
    );

    render();
    await flush();

    const headers = Array.from(container.querySelectorAll("th")).map(
      (th) => th.textContent
    );
    expect(headers).toEqual([
      "common.schema",
      "common.name",
      "database.partitioned",
      "database.row-count-est",
      "database.data-size",
      "database.index-size",
      "common.comment",
    ]);
    expect(headers).not.toContain("database.classification.self");

    const row = Array.from(container.querySelectorAll("tr")).find((row) =>
      row.textContent?.includes("audit")
    );
    expect(row).not.toBeNull();

    click(row as HTMLElement);
    await flush();

    expect(onRowClick).toHaveBeenCalledTimes(1);

    unmount();
  });
});
