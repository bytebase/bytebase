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
} from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { getLevelTag, withLevelTag } from "@/lib/sensitive-data/catalogTags";
import { Engine } from "@/types/proto-es/v1/common_pb";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import { Setting_SettingName } from "@/types/proto-es/v1/setting_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  useTranslation: vi.fn(() => ({
    t: (key: string) => key,
    i18n: { exists: () => false },
  })),
  useDatabaseCatalog: vi.fn(),
  getTableCatalog: vi.fn(),
  featureToRef: vi.fn(() => ({ value: true })),
  updateTableCatalog: vi.fn(),
  getDatabaseEngine: vi.fn(() => Engine.POSTGRES),
  getDatabaseProject: vi.fn(() => ({
    name: "projects/proj1",
  })),
  bytesToString: vi.fn((value: number) => `${value} B`),
  getInstanceResource: vi.fn(() => ({
    name: "instances/inst1",
    engine: Engine.POSTGRES,
  })),
  instanceV1MaskingForNoSQL: vi.fn(() => false),
  hasProjectPermissionV2: vi.fn(() => true),
  hasSchemaProperty: vi.fn(() => true),
  hasWorkspacePermissionV2: vi.fn(() => true),
  getOrFetchSettingByName: vi.fn(),
  getSettingByName: vi.fn(),
  hasFeature: vi.fn(() => true),
  updateDatabaseCatalog: vi.fn(),
}));

let TableMetadataTable: typeof import("./TableMetadataTable").TableMetadataTable;

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: mocks.useTranslation,
}));

vi.mock("@/stores", () => ({
  featureToRef: mocks.featureToRef,
}));

vi.mock("@/stores/app", () => {
  const getState = () => ({
    getOrFetchSettingByName: mocks.getOrFetchSettingByName,
    getSettingByName: mocks.getSettingByName,
    hasFeature: mocks.hasFeature,
    updateDatabaseCatalog: mocks.updateDatabaseCatalog,
  });
  return {
    useAppStore: Object.assign(
      (selector?: (s: ReturnType<typeof getState>) => unknown) =>
        selector ? selector(getState()) : getState(),
      { getState }
    ),
  };
});

vi.mock("@/hooks/useDatabaseCatalog", () => ({
  useDatabaseCatalog: () => mocks.useDatabaseCatalog(),
}));

vi.mock("@/stores/app/databaseCatalog", async (importOriginal) => ({
  ...(await importOriginal<
    typeof import("@/stores/app/databaseCatalog")
  >()),
  getTableCatalog: mocks.getTableCatalog,
}));

vi.mock("@/utils", () => ({
  bytesToString: mocks.bytesToString,
  getDatabaseEngine: mocks.getDatabaseEngine,
  getDatabaseProject: mocks.getDatabaseProject,
  getInstanceResource: mocks.getInstanceResource,
  instanceV1MaskingForNoSQL: mocks.instanceV1MaskingForNoSQL,
  hasProjectPermissionV2: mocks.hasProjectPermissionV2,
  hasSchemaProperty: mocks.hasSchemaProperty,
  hasWorkspacePermissionV2: mocks.hasWorkspacePermissionV2,
}));

vi.mock("@/lib/column-data-table/utils", () => ({
  updateTableCatalog: mocks.updateTableCatalog,
}));

vi.mock("@/components/ui/dialog", () => ({
  Dialog: ({ open, children }: { open: boolean; children: ReactNode }) =>
    open ? (
      <div
        onClick={(event) => event.stopPropagation()}
        onMouseDown={(event) => event.stopPropagation()}
      >
        {children}
      </div>
    ) : null,
  DialogContent: ({ children }: { children: ReactNode }) => (
    <div
      onClick={(event) => event.stopPropagation()}
      onMouseDown={(event) => event.stopPropagation()}
    >
      {children}
    </div>
  ),
  DialogTitle: ({ children }: { children: ReactNode }) => <h1>{children}</h1>,
}));

vi.mock("@/components/ui/popover", () => ({
  Popover: ({ children }: { children: ReactNode }) => <div>{children}</div>,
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
    SelectTrigger: ({ children }: { children: ReactNode }) => (
      <div>{children}</div>
    ),
    SelectValue: () => null,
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

vi.mock("@/components/FeatureAttention", () => ({
  FeatureAttention: ({ feature }: { feature: PlanFeature }) => (
    <div>{PlanFeature[feature]}</div>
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

const auditRow = {
  name: "audit",
  rowCount: 0,
  dataSize: 128n,
  indexSize: 64n,
  comment: "audit table",
  partitions: [],
} as never;

const keydown = (element: HTMLElement, key: string) => {
  act(() => {
    element.dispatchEvent(
      new KeyboardEvent("keydown", { bubbles: true, cancelable: true, key })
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
    i18n: { exists: () => false },
  });
  mocks.useDatabaseCatalog.mockReset();
  mocks.useDatabaseCatalog.mockReturnValue({ tags: {}, schemas: [] });
  mocks.getTableCatalog.mockReset();
  mocks.getTableCatalog.mockReturnValue({
    tags: withLevelTag({}, 1),
  });
  mocks.featureToRef.mockReset();
  mocks.featureToRef.mockReturnValue({ value: true });
  mocks.getDatabaseEngine.mockReset();
  mocks.getDatabaseEngine.mockReturnValue(Engine.POSTGRES);
  mocks.getDatabaseProject.mockReset();
  mocks.getDatabaseProject.mockReturnValue({
    name: "projects/proj1",
  });
  mocks.bytesToString.mockReset();
  mocks.bytesToString.mockImplementation((value: number) => `${value} B`);
  mocks.getInstanceResource.mockReset();
  mocks.getInstanceResource.mockReturnValue({
    name: "instances/inst1",
    engine: Engine.POSTGRES,
  });
  mocks.instanceV1MaskingForNoSQL.mockReset();
  mocks.instanceV1MaskingForNoSQL.mockReturnValue(false);
  mocks.hasProjectPermissionV2.mockReset();
  mocks.hasProjectPermissionV2.mockReturnValue(true);
  mocks.hasSchemaProperty.mockReset();
  mocks.hasSchemaProperty.mockReturnValue(true);
  mocks.hasWorkspacePermissionV2.mockReset();
  mocks.hasWorkspacePermissionV2.mockReturnValue(true);
  mocks.getOrFetchSettingByName.mockReset();
  mocks.getSettingByName.mockReset();
  mocks.hasFeature.mockReset();
  mocks.hasFeature.mockReturnValue(true);
  mocks.getSettingByName.mockImplementation((name: Setting_SettingName) =>
    name === Setting_SettingName.CATALOG_TAGS
      ? {
          value: {
            value: {
              case: "catalogTags",
              value: {
                semanticTypes: [],
                levels: [
                  { level: 1, title: "Level 1" },
                  { level: 2, title: "Level 2" },
                  { level: 3, title: "Level 3" },
                ],
                customTags: [],
              },
            },
          },
        }
      : undefined
  );
  mocks.updateTableCatalog.mockReset();
  mocks.updateTableCatalog.mockResolvedValue(undefined);

  vi.resetModules();
  ({ TableMetadataTable } = await import("./TableMetadataTable"));
});

describe("TableMetadataTable", () => {
  test("opens table detail from the table name button", async () => {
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

    const nameButton = Array.from(container.querySelectorAll("button")).find(
      (button) => button.textContent === "audit"
    );
    expect(nameButton?.getAttribute("type")).toBe("button");
    expect(nameButton?.closest("tr")?.getAttribute("role")).toBeNull();

    click(nameButton as HTMLElement);
    await flush();

    expect(onRowClick).toHaveBeenCalledTimes(1);

    unmount();
  });

  test("changing the table level does not trigger row open", async () => {
    const onRowClick = vi.fn();
    const { container, render, unmount } = renderIntoContainer(
      createElement(TableMetadataTable, {
        database: makeDatabase(),
        schemaName: "public",
        rows: [auditRow],
        onRowClick,
      })
    );

    render();
    await flush();

    expect(container.textContent).toContain("database.catalog-tags.level");
    const actionRegion = container.querySelector(
      '[data-testid="table-row-level-audit-action"]'
    ) as HTMLElement;
    const select = actionRegion.querySelector("select") as HTMLSelectElement;
    expect(select.value).toBe("1");

    press(select);
    keydown(select, "Enter");
    changeSelect(select, "2");
    await flush();

    expect(mocks.updateTableCatalog).toHaveBeenCalledWith(
      expect.objectContaining({
        database: "instances/inst1/databases/db",
        schema: "public",
        table: "audit",
      })
    );
    const { tableCatalog } = mocks.updateTableCatalog.mock.calls[0][0] as {
      tableCatalog: (current: { tags: Parameters<typeof getLevelTag>[0] }) => {
        tags: Parameters<typeof getLevelTag>[0];
      };
    };
    expect(getLevelTag(tableCatalog({ tags: {} }).tags)).toBe(2);
    expect(onRowClick).not.toHaveBeenCalled();
    expect(mocks.getOrFetchSettingByName).toHaveBeenCalledWith(
      Setting_SettingName.CATALOG_TAGS,
      true
    );

    unmount();
  });

  test("shows the effective level inherited from the database", async () => {
    mocks.useDatabaseCatalog.mockReturnValue({
      tags: withLevelTag({}, 3),
      schemas: [],
    });
    const { container, render, unmount } = renderIntoContainer(
      createElement(TableMetadataTable, {
        database: makeDatabase(),
        schemaName: "public",
        rows: [auditRow],
      })
    );

    render();
    await flush();

    expect(container.textContent).toContain(
      "database.catalog-tags.effective-level3 (Level 3)"
    );

    unmount();
  });

  test("shows the level read-only without the Enterprise feature", async () => {
    mocks.hasFeature.mockReturnValue(false);
    const { container, render, unmount } = renderIntoContainer(
      createElement(TableMetadataTable, {
        database: makeDatabase(),
        schemaName: "public",
        rows: [auditRow],
      })
    );

    render();
    await flush();

    expect(container.querySelector("select")).toBeNull();
    expect(container.textContent).toContain("1 (Level 1)");

    unmount();
  });
});
