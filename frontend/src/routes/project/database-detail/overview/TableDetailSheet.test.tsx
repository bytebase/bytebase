import { create, toJsonString } from "@bufbuild/protobuf";
import type {
  ButtonHTMLAttributes,
  InputHTMLAttributes,
  ReactNode,
} from "react";
import {
  act,
  Children,
  createContext,
  createElement,
  isValidElement,
  useContext,
  useState,
} from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";
import {
  type CatalogTags,
  getLevelTag,
  getSemanticTypeTag,
  withLevelTag,
  withSemanticTypeTag,
} from "@/lib/sensitive-data/catalogTags";
import { Engine } from "@/types/proto-es/v1/common_pb";
import {
  type ColumnCatalog,
  TableCatalogSchema,
} from "@/types/proto-es/v1/database_catalog_service_pb";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import { Setting_SettingName } from "@/types/proto-es/v1/setting_service_pb";
import type { TableDetailSheetData } from "./TableDetailSheet";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  useTranslation: vi.fn(() => ({
    t: (key: string) => key,
    i18n: { exists: () => false },
  })),
  useDatabaseCatalog: vi.fn(),
  updateDatabaseCatalog: vi.fn(),
  getTableCatalog: vi.fn(),
  pushNotification: vi.fn(),
  getOrFetchSettingByName: vi.fn(),
  getSettingByName: vi.fn(),
  updateColumnCatalog: vi.fn(),
  updateTableCatalog: vi.fn(),
  getDatabaseProject: vi.fn(),
  getInstanceResource: vi.fn(),
  instanceV1MaskingForNoSQL: vi.fn(),
  hasProjectPermissionV2: vi.fn(),
  hasWorkspacePermissionV2: vi.fn(),
}));

let TableDetailSheet: typeof import("./TableDetailSheet").TableDetailSheet;

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: mocks.useTranslation,
}));

vi.mock("@/components/ui/dialog", () => ({
  Dialog: ({ open, children }: { open: boolean; children: ReactNode }) =>
    open ? <div data-testid="dialog-root">{children}</div> : null,
  DialogContent: ({ children }: { children: ReactNode }) => (
    <div>{children}</div>
  ),
  DialogTitle: ({ children }: { children: ReactNode }) => <h1>{children}</h1>,
}));

vi.mock("@/components/ui/sheet", () => ({
  Sheet: ({
    open,
    children,
    onOpenChange,
  }: {
    open: boolean;
    children: ReactNode;
    onOpenChange: (open: boolean) => void;
  }) => (
    <div data-testid="sheet-root" data-open={open}>
      <button
        type="button"
        data-testid="sheet-close"
        onClick={() => onOpenChange(false)}
      >
        Close
      </button>
      {children}
    </div>
  ),
  SheetBody: ({ children }: { children: ReactNode }) => <div>{children}</div>,
  SheetContent: ({
    children,
    width,
  }: {
    children: ReactNode;
    width: string;
  }) => <div data-sheet-width={width}>{children}</div>,
  SheetHeader: ({ children }: { children: ReactNode }) => <div>{children}</div>,
  SheetTitle: ({ children }: { children: ReactNode }) => <h1>{children}</h1>,
}));

vi.mock("@/components/ui/popover", () => ({
  Popover: ({ children }: { children: ReactNode }) => (
    <div data-testid="inline-picker">{children}</div>
  ),
  PopoverContent: ({ children }: { children: ReactNode }) => (
    <div>{children}</div>
  ),
  PopoverTrigger: ({
    children,
    ...props
  }: ButtonHTMLAttributes<HTMLButtonElement>) => (
    <button type="button" {...props}>
      {children}
    </button>
  ),
}));

vi.mock("@/components/ui/input", () => ({
  Input: (props: InputHTMLAttributes<HTMLInputElement>) => <input {...props} />,
}));

vi.mock("@/components/ui/search-input", () => ({
  SearchInput: (props: InputHTMLAttributes<HTMLInputElement>) => (
    <input {...props} />
  ),
}));

vi.mock("@/components/ui/button", () => ({
  Button: ({ children, ...props }: ButtonHTMLAttributes<HTMLButtonElement>) => (
    <button type="button" {...props}>
      {children}
    </button>
  ),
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

vi.mock("@/components/ui/select", () => {
  const textOf = (node: ReactNode): string =>
    Children.toArray(node)
      .map((child) =>
        isValidElement<{ children?: ReactNode }>(child)
          ? textOf(child.props.children)
          : String(child)
      )
      .join("");
  const SelectContext = createContext<{
    value?: string;
    onValueChange?: (value: string) => void;
  }>({});
  return {
    Select: ({
      value,
      onValueChange,
      children,
    }: {
      value?: string;
      onValueChange?: (value: string) => void;
      children: ReactNode;
    }) => (
      <SelectContext.Provider value={{ value, onValueChange }}>
        {children}
      </SelectContext.Provider>
    ),
    SelectTrigger: ({
      children,
      "aria-label": ariaLabel,
    }: {
      children: ReactNode;
      "aria-label"?: string;
    }) => <div data-label={ariaLabel}>{children}</div>,
    SelectValue: ({
      children,
    }: {
      children?: ReactNode | ((value: string | undefined) => ReactNode);
    }) => {
      const { value } = useContext(SelectContext);
      return (
        <span data-testid="select-value">
          {typeof children === "function" ? children(value) : children}
        </span>
      );
    },
    SelectContent: ({ children }: { children: ReactNode }) => {
      const { value, onValueChange } = useContext(SelectContext);
      return (
        <select
          value={value}
          onChange={(event) => onValueChange?.(event.target.value)}
        >
          {children}
        </select>
      );
    },
    SelectItem: ({
      value,
      children,
    }: {
      value: string;
      children: ReactNode;
    }) => <option value={value}>{textOf(children)}</option>,
  };
});

vi.mock("@/stores", () => ({
  pushNotification: mocks.pushNotification,
}));

vi.mock("@/hooks/useDatabaseCatalog", () => ({
  useDatabaseCatalog: () => mocks.useDatabaseCatalog(),
}));

vi.mock("@/stores/app/databaseCatalog", () => ({
  getTableCatalog: mocks.getTableCatalog,
}));

vi.mock("@/stores/app", () => {
  const getState = () => ({
    updateDatabaseCatalog: mocks.updateDatabaseCatalog,
    getOrFetchSettingByName: mocks.getOrFetchSettingByName,
    getSettingByName: mocks.getSettingByName,
  });
  return {
    useAppStore: Object.assign(
      (selector?: (s: ReturnType<typeof getState>) => unknown) =>
        selector ? selector(getState()) : getState(),
      { getState }
    ),
  };
});

vi.mock("@/utils", () => ({
  getDatabaseProject: mocks.getDatabaseProject,
  getInstanceResource: mocks.getInstanceResource,
  instanceV1MaskingForNoSQL: mocks.instanceV1MaskingForNoSQL,
  hasProjectPermissionV2: mocks.hasProjectPermissionV2,
  hasWorkspacePermissionV2: mocks.hasWorkspacePermissionV2,
}));

vi.mock("@/lib/column-data-table/utils", () => ({
  updateColumnCatalog: mocks.updateColumnCatalog,
  updateTableCatalog: mocks.updateTableCatalog,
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

const press = (element: HTMLElement) => {
  act(() => {
    element.dispatchEvent(
      new MouseEvent("mousedown", { bubbles: true, cancelable: true })
    );
    element.dispatchEvent(
      new MouseEvent("click", { bubbles: true, cancelable: true })
    );
  });
};

const changeValue = (
  element: HTMLInputElement | HTMLTextAreaElement,
  value: string
) => {
  act(() => {
    const descriptor = Object.getOwnPropertyDescriptor(
      Object.getPrototypeOf(element),
      "value"
    );
    descriptor?.set?.call(element, value);
    element.dispatchEvent(new Event("input", { bubbles: true }));
    element.dispatchEvent(new Event("change", { bubbles: true }));
  });
};

const changeSelect = (select: HTMLSelectElement, value: string) => {
  act(() => {
    const descriptor = Object.getOwnPropertyDescriptor(
      HTMLSelectElement.prototype,
      "value"
    );
    descriptor?.set?.call(select, value);
    select.dispatchEvent(new Event("change", { bubbles: true }));
  });
};

// The select a LevelTagSelect or CustomTagSelect renders inside `scope`.
const selectIn = (scope: Element, label: string) =>
  scope
    .querySelector(`[data-label="${label}"]`)
    ?.parentElement?.querySelector("select") as HTMLSelectElement;

const makeDatabase = (engine = Engine.POSTGRES): Database =>
  ({
    name: "instances/inst1/databases/db",
    project: "projects/proj1",
    instanceResource: {
      name: "instances/inst1",
      engine,
    },
  }) as Database;

beforeEach(async () => {
  mocks.useTranslation.mockReset();
  mocks.useTranslation.mockReturnValue({
    t: (key: string) => key,
    i18n: { exists: () => false },
  });
  mocks.getOrFetchSettingByName.mockReset();
  mocks.getSettingByName.mockReset();
  mocks.getSettingByName.mockImplementation((name: Setting_SettingName) => {
    if (name !== Setting_SettingName.CATALOG_TAGS) {
      return undefined;
    }
    return {
      value: {
        value: {
          case: "catalogTags",
          value: {
            semanticTypes: [
              { id: "bb.email", title: "Email" },
              { id: "PHONE", title: "Phone" },
            ],
            levels: [
              { level: 1, title: "L1" },
              { level: 2, title: "L2" },
              { level: 3, title: "L3" },
            ],
            customTags: [
              {
                key: "classification",
                title: "Classification",
                allowedValues: ["Contact", "Health"],
              },
            ],
          },
        },
      },
    };
  });
  mocks.useDatabaseCatalog.mockReset();
  mocks.useDatabaseCatalog.mockReturnValue({
    name: "instances/inst1/databases/db/catalog",
    schemas: [],
  });
  mocks.updateDatabaseCatalog.mockReset();
  mocks.updateDatabaseCatalog.mockResolvedValue(undefined);
  mocks.getTableCatalog.mockReset();
  mocks.getTableCatalog.mockImplementation(
    (
      catalog: {
        schemas?: Array<{ name: string; tables: Array<{ name?: string }> }>;
      },
      schema: string,
      tableName: string
    ) =>
      catalog.schemas
        ?.find((schemaCatalog) => schemaCatalog.name === schema)
        ?.tables.find((tableCatalog) => tableCatalog.name === tableName) ??
      create(TableCatalogSchema, { name: tableName })
  );
  mocks.pushNotification.mockReset();
  mocks.updateColumnCatalog.mockReset();
  mocks.updateColumnCatalog.mockResolvedValue(undefined);
  mocks.updateTableCatalog.mockReset();
  mocks.updateTableCatalog.mockResolvedValue(undefined);
  mocks.getDatabaseProject.mockReset();
  mocks.getDatabaseProject.mockReturnValue({
    name: "projects/proj1",
  });
  mocks.getInstanceResource.mockReset();
  mocks.getInstanceResource.mockImplementation(
    (database?: { instanceResource?: { name: string; engine: Engine } }) =>
      database?.instanceResource ?? {
        name: "instances/inst1",
        engine: Engine.POSTGRES,
      }
  );
  mocks.instanceV1MaskingForNoSQL.mockReset();
  mocks.instanceV1MaskingForNoSQL.mockImplementation(
    (instanceOrEngine: Engine | { engine: Engine }) =>
      (typeof instanceOrEngine === "number"
        ? instanceOrEngine
        : instanceOrEngine.engine) === Engine.MONGODB
  );
  mocks.hasProjectPermissionV2.mockReset();
  mocks.hasProjectPermissionV2.mockReturnValue(true);
  mocks.hasWorkspacePermissionV2.mockReset();
  mocks.hasWorkspacePermissionV2.mockReturnValue(true);

  vi.resetModules();
  ({ TableDetailSheet } = await import("./TableDetailSheet"));
});

describe("TableDetailSheet", () => {
  test("renders table details in a huge sheet instead of a dialog", async () => {
    const { container, render, unmount } = renderIntoContainer(
      createElement(TableDetailSheet, {
        open: true,
        onOpenChange: vi.fn(),
        table: {
          database: makeDatabase(),
          name: '"public"."audit"',
          schema: "public",
          tableName: "audit",
          columns: [],
          rowCount: "0",
          dataSize: "8 KB",
          indexSize: "32 KB",
          indexes: [],
          showIndexes: false,
        },
      })
    );

    render();
    await flush();

    expect(container.querySelector('[data-testid="sheet-root"]')).not.toBeNull();
    expect(container.querySelector('[data-sheet-width="huge"]')).not.toBeNull();
    expect(container.querySelector('[data-testid="dialog-root"]')).toBeNull();

    unmount();
  });

  test("preserves table content while the sheet closes", async () => {
    const table: TableDetailSheetData = {
      database: makeDatabase(),
      name: '"public"."audit"',
      schema: "public",
      tableName: "audit",
      columns: [],
      rowCount: "0",
      dataSize: "8 KB",
      indexSize: "32 KB",
      indexes: [],
      showIndexes: false,
    };

    function Harness() {
      const [open, setOpen] = useState(true);
      const [selectedTable, setSelectedTable] = useState<
        TableDetailSheetData | undefined
      >(table);

      return createElement(TableDetailSheet, {
        open,
        table: selectedTable,
        onOpenChange: (nextOpen) => {
          setOpen(nextOpen);
          if (!nextOpen) {
            setSelectedTable(undefined);
          }
        },
      });
    }

    const { container, render, unmount } = renderIntoContainer(
      createElement(Harness)
    );

    render();
    await flush();
    click(container.querySelector('[data-testid="sheet-close"]') as HTMLElement);
    await flush();

    expect(
      container.querySelector('[data-testid="sheet-root"]')?.getAttribute(
        "data-open"
      )
    ).toBe("false");
    expect(container.textContent).toContain('"public"."audit"');

    unmount();
  });

  test("restores the legacy table detail sections for columns and indexes", async () => {
    const { container, render, unmount } = renderIntoContainer(
      createElement(TableDetailSheet, {
        open: true,
        onOpenChange: vi.fn(),
        table: {
          database: makeDatabase(),
          editable: true,
          name: '"public"."audit"',
          schema: "public",
          tableName: "audit",
          tableTags: withLevelTag({}, 1),
          columns: [
            {
              name: "id",
              type: "integer",
              defaultValue: "nextval('public.audit_id_seq'::regclass)",
              nullable: false,
              collation: "",
              comment: "",
            },
            {
              name: "query",
              tags: withSemanticTypeTag({}, "PHONE"),
              type: "text",
              defaultValue: "No default",
              nullable: true,
              collation: "en_US",
              comment: "query text",
            },
          ],
          rowCount: "0",
          dataSize: "8 KB",
          indexSize: "32 KB",
          collation: "en_US",
          indexes: [
            {
              name: "audit_pkey",
              expressions: ["id"],
              unique: true,
              visible: true,
              comment: "",
            },
          ],
          showColumnCollation: true,
          showCollation: true,
          showIndexComment: true,
          showIndexes: true,
          showIndexSize: true,
          showIndexVisible: false,
          showSemanticType: true,
          showTags: true,
        },
      })
    );

    render();
    await flush();

    expect(container.textContent).toContain("database.catalog-tags.level");
    expect(container.textContent).toContain("1 (L1)");
    expect(container.textContent).toContain("Classification");
    expect(container.textContent).toContain("Phone");
    expect(container.textContent).toContain(
      "settings.sensitive-data.semantic-types.table.semantic-type"
    );
    expect(container.textContent).toContain("common.default");
    expect(container.textContent).toContain("database.nullable");
    expect(container.textContent).toContain("db.collation");
    expect(container.textContent).toContain("database.indexes");
    expect(container.textContent).toContain("audit_pkey");
    expect(container.textContent).toContain("database.expression");
    expect(container.textContent).toContain("database.unique");
    expect(container.textContent).toContain(
      "nextval('public.audit_id_seq'::regclass)"
    );
    expect(container.textContent).toContain("query text");

    unmount();
  });

  test("edits table and column tags", async () => {
    const columnTags = withSemanticTypeTag(withLevelTag({}, 1), "bb.email");
    const { container, render, unmount } = renderIntoContainer(
      createElement(TableDetailSheet, {
        open: true,
        onOpenChange: vi.fn(),
        table: {
          database: makeDatabase(),
          editable: true,
          tagsEditable: true,
          name: '"public"."audit"',
          schema: "public",
          tableName: "audit",
          tableTags: withLevelTag({}, 1),
          columns: [
            {
              name: "query",
              tags: columnTags,
              type: "text",
              defaultValue: "No default",
              nullable: true,
            },
          ],
          rowCount: "0",
          dataSize: "8 KB",
          indexSize: "32 KB",
          indexes: [],
          showIndexes: false,
          showSemanticType: true,
          showTags: true,
        },
      })
    );

    render();
    await flush();

    const [summary] = Array.from(container.querySelectorAll(".grid"));
    changeSelect(selectIn(summary, "database.catalog-tags.level"), "2");
    await flush();
    expect(mocks.updateTableCatalog).toHaveBeenCalledWith(
      expect.objectContaining({
        database: "instances/inst1/databases/db",
        schema: "public",
        table: "audit",
      })
    );
    const tableUpdate = mocks.updateTableCatalog.mock.calls[0][0] as {
      tableCatalog: (current: { tags: CatalogTags }) => { tags: CatalogTags };
    };
    expect(getLevelTag(tableUpdate.tableCatalog({ tags: {} }).tags)).toBe(2);

    press(
      container.querySelector(
        '[data-testid="column-semantic-type-query-edit"]'
      ) as HTMLElement
    );
    await flush();
    click(
      container.querySelector(
        '[data-testid="semantic-type-option-PHONE"]'
      ) as HTMLElement
    );
    await flush();

    const row = container.querySelector("tbody tr") as HTMLElement;
    changeSelect(selectIn(row, "Classification"), "Health");
    await flush();

    const columnUpdate = (call: number) => {
      const { column, columnCatalog } = mocks.updateColumnCatalog.mock.calls[
        call
      ][0] as {
        column: string;
        columnCatalog: (current: ColumnCatalog) => { tags: CatalogTags };
      };
      expect(column).toBe("query");
      return columnCatalog({ tags: columnTags } as ColumnCatalog).tags;
    };
    expect(getSemanticTypeTag(columnUpdate(0))).toBe("PHONE");
    expect(getLevelTag(columnUpdate(0))).toBe(1);
    const second = columnUpdate(1);
    expect(second.classification?.value).toEqual({
      case: "stringValue",
      value: "Health",
    });
    expect(getSemanticTypeTag(second)).toBe("bb.email");

    unmount();
  });

  test("rapid level and custom tag edits on a column compose", async () => {
    const columnTags = withSemanticTypeTag(withLevelTag({}, 1), "bb.email");
    const { container, render, unmount } = renderIntoContainer(
      createElement(TableDetailSheet, {
        open: true,
        onOpenChange: vi.fn(),
        table: {
          database: makeDatabase(),
          tagsEditable: true,
          name: '"public"."audit"',
          schema: "public",
          tableName: "audit",
          columns: [
            {
              name: "query",
              tags: columnTags,
              type: "text",
              defaultValue: "",
              nullable: true,
            },
          ],
          rowCount: "0",
          dataSize: "8 KB",
          indexSize: "32 KB",
          indexes: [],
          showIndexes: false,
          showTags: true,
        },
      })
    );

    render();
    await flush();

    // Both edits fire before either save resolves, against the same render.
    const row = container.querySelector("tbody tr") as HTMLElement;
    changeSelect(selectIn(row, "database.catalog-tags.level"), "3");
    changeSelect(selectIn(row, "Classification"), "Health");
    await flush();

    expect(mocks.updateColumnCatalog).toHaveBeenCalledTimes(2);
    // The store applies each update to the tags the previous one saved.
    const stored = mocks.updateColumnCatalog.mock.calls.reduce(
      (tags: CatalogTags, [call]) =>
        (
          call as {
            columnCatalog: (current: ColumnCatalog) => { tags: CatalogTags };
          }
        ).columnCatalog({ tags } as ColumnCatalog).tags,
      columnTags
    );
    expect(getLevelTag(stored)).toBe(3);
    expect(stored.classification?.value).toEqual({
      case: "stringValue",
      value: "Health",
    });
    expect(getSemanticTypeTag(stored)).toBe("bb.email");

    unmount();
  });

  test("keeps tags read-only for a table without a catalog target", async () => {
    const { container, render, unmount } = renderIntoContainer(
      createElement(TableDetailSheet, {
        open: true,
        onOpenChange: vi.fn(),
        table: {
          tagsEditable: true,
          name: "audit",
          tableTags: withLevelTag({}, 2),
          columns: [],
          rowCount: "0",
          dataSize: "8 KB",
          indexSize: "32 KB",
          indexes: [],
          showTags: true,
        },
      })
    );

    render();
    await flush();

    expect(container.querySelector("select")).toBeNull();
    expect(container.textContent).toContain("2 (L2)");

    unmount();
  });

  test("offers the workspace semantic types in the column picker", async () => {
    const { container, render, unmount } = renderIntoContainer(
      createElement(TableDetailSheet, {
        open: true,
        onOpenChange: vi.fn(),
        table: {
          database: makeDatabase(),
          editable: true,
          tagsEditable: true,
          name: '"public"."audit"',
          schema: "public",
          tableName: "audit",
          columns: [
            {
              name: "email",
              type: "text",
              defaultValue: "No default",
              nullable: true,
            },
          ],
          rowCount: "0",
          dataSize: "8 KB",
          indexSize: "32 KB",
          indexes: [],
          showIndexes: false,
          showSemanticType: true,
        },
      })
    );

    render();
    await flush();

    press(
      container.querySelector(
        '[data-testid="column-semantic-type-email-edit"]'
      ) as HTMLElement
    );
    await flush();

    expect(
      container.querySelector('[data-testid="semantic-type-option-bb-email"]')
    ).not.toBeNull();
    expect(
      container.querySelector('[data-testid="semantic-type-option-PHONE"]')
    ).not.toBeNull();

    unmount();
  });

  test("keeps tags read-only when tag editing is not allowed", async () => {
    const { container, render, unmount } = renderIntoContainer(
      createElement(TableDetailSheet, {
        open: true,
        onOpenChange: vi.fn(),
        table: {
          database: makeDatabase(),
          editable: true,
          tagsEditable: false,
          name: '"public"."audit"',
          schema: "public",
          tableName: "audit",
          tableTags: withLevelTag({}, 2),
          columns: [
            {
              name: "query",
              tags: withSemanticTypeTag({}, "PHONE"),
              type: "text",
              defaultValue: "No default",
              nullable: true,
            },
          ],
          rowCount: "0",
          dataSize: "8 KB",
          indexSize: "32 KB",
          indexes: [],
          showIndexes: false,
          showSemanticType: true,
          showTags: true,
        },
      })
    );

    render();
    await flush();

    expect(container.querySelector("select")).toBeNull();
    expect(
      container.querySelector(
        '[data-testid="column-semantic-type-query-edit"]'
      )
    ).toBeNull();
    expect(container.textContent).toContain("2 (L2)");
    expect(container.textContent).toContain("Phone");

    unmount();
  });

  test("shows the effective level a column inherits from its containers", async () => {
    const { container, render, unmount } = renderIntoContainer(
      createElement(TableDetailSheet, {
        open: true,
        onOpenChange: vi.fn(),
        table: {
          database: makeDatabase(),
          editable: false,
          name: '"public"."audit"',
          schema: "public",
          tableName: "audit",
          containerLevel: 3,
          tableTags: withLevelTag({}, 1),
          columns: [
            {
              name: "query",
              tags: withLevelTag({}, 2),
              type: "text",
              defaultValue: "No default",
              nullable: true,
            },
          ],
          rowCount: "0",
          dataSize: "8 KB",
          indexSize: "32 KB",
          indexes: [],
          showIndexes: false,
          showTags: true,
        },
      })
    );

    render();
    await flush();

    const hints = container.textContent?.match(
      /database\.catalog-tags\.effective-level3 \(L3\)/g
    );
    // Once for the table and once for its column.
    expect(hints).toHaveLength(2);

    unmount();
  });

  test("restores partition and trigger sections in the React table detail sheet", async () => {
    const { container, render, unmount } = renderIntoContainer(
      createElement(TableDetailSheet, {
        open: true,
        onOpenChange: vi.fn(),
        table: {
          database: makeDatabase(),
          editable: true,
          name: '"public"."audit"',
          schema: "public",
          tableName: "audit",
          columns: [],
          rowCount: "0",
          dataSize: "8 KB",
          indexSize: "32 KB",
          indexes: [],
          partitions: [
            {
              name: "audit_2026",
              type: "RANGE",
              expression: "FOR VALUES FROM ('2026-01-01') TO ('2027-01-01')",
              children: [],
            },
          ],
          triggers: [
            {
              name: "audit_before_insert",
              event: "INSERT",
              timing: "BEFORE",
              body: "EXECUTE FUNCTION audit_insert()",
            },
          ],
          showIndexes: false,
          showPartitionTables: true,
          showTriggers: true,
        },
      })
    );

    render();
    await flush();

    expect(container.textContent).toContain("database.partition-tables");
    expect(container.textContent).toContain("audit_2026");
    expect(container.textContent).toContain("db.triggers");
    expect(container.textContent).toContain("audit_before_insert");
    expect(container.textContent).toContain("EXECUTE FUNCTION audit_insert()");

    unmount();
  });

  test("restores the legacy NoSQL catalog editor and upload flow", async () => {
    const updateDatabaseCatalog = mocks.updateDatabaseCatalog;
    mocks.useDatabaseCatalog.mockReturnValue({
      name: "instances/inst1/databases/db/catalog",
      schemas: [
        {
          name: "",
          tables: [
            create(TableCatalogSchema, {
              name: "orders",
              tags: withLevelTag({}, 2),
            }),
          ],
        },
      ],
    });

    const { container, render, unmount } = renderIntoContainer(
      createElement(TableDetailSheet, {
        open: true,
        onOpenChange: vi.fn(),
        table: {
          database: makeDatabase(Engine.MONGODB),
          editable: true,
          name: "orders",
          schema: "",
          tableName: "orders",
          columns: [],
          rowCount: "0",
          dataSize: "8 KB",
          indexSize: "0 KB",
          indexes: [],
          showIndexes: false,
        },
      })
    );

    render();
    await flush();

    expect(container.textContent).toContain("common.catalog");
    expect(container.textContent).toContain("db.catalog.description");

    const textarea = container.querySelector("textarea");
    expect(textarea).not.toBeNull();
    expect((textarea as HTMLTextAreaElement).value).toContain(
      '"name": "orders"'
    );
    expect((textarea as HTMLTextAreaElement).value).toContain('"bb.level"');

    changeValue(
      textarea as HTMLTextAreaElement,
      toJsonString(
        TableCatalogSchema,
        create(TableCatalogSchema, {
          name: "orders",
          tags: withLevelTag({}, 3),
        }),
        { prettySpaces: 2 }
      )
    );
    await flush();

    const uploadButton = container.querySelector(
      '[data-testid="nosql-catalog-upload"]'
    );
    expect(uploadButton).not.toBeNull();

    click(uploadButton as HTMLButtonElement);
    await flush();

    expect(updateDatabaseCatalog).toHaveBeenCalledWith(
      expect.objectContaining({
        schemas: expect.arrayContaining([
          expect.objectContaining({
            name: "",
            tables: expect.arrayContaining([
              expect.objectContaining({
                name: "orders",
                tags: withLevelTag({}, 3),
              }),
            ]),
          }),
        ]),
      })
    );
    expect(mocks.pushNotification).toHaveBeenCalledWith(
      expect.objectContaining({
        style: "SUCCESS",
        title: "common.updated",
      })
    );

    unmount();
  });
});
