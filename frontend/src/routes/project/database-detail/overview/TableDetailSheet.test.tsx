import { create, toJsonString } from "@bufbuild/protobuf";
import type {
  ButtonHTMLAttributes,
  ElementType,
  InputHTMLAttributes,
  ReactNode,
} from "react";
import { act, createElement, useState } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { Engine } from "@/types/proto-es/v1/common_pb";
import {
  ObjectSchema_Type,
  TableCatalogSchema,
} from "@/types/proto-es/v1/database_catalog_service_pb";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import type { DataClassificationSetting_DataClassificationConfig } from "@/types/proto-es/v1/setting_service_pb";
import { Setting_SettingName } from "@/types/proto-es/v1/setting_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import type { TableDetailSheetData } from "./TableDetailSheet";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  useTranslation: vi.fn(() => ({
    t: (key: string) => key,
  })),
  useDatabaseCatalog: vi.fn(),
  updateDatabaseCatalog: vi.fn(),
  getTableCatalog: vi.fn(),
  pushNotification: vi.fn(),
  getOrFetchSettingByName: vi.fn(),
  getSettingByName: vi.fn(),
  getProjectClassification: vi.fn(),
  hasFeature: vi.fn(() => true),
  instanceMissingLicense: vi.fn(() => false),
  updateColumnCatalog: vi.fn(),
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

vi.mock("@/components/ui/confirmation-popover", () => ({
  ConfirmationPopover: ({
    open,
    confirmLabel,
    onConfirm,
    onOpenChange,
  }: {
    open: boolean;
    confirmLabel: string;
    onConfirm: () => Promise<unknown>;
    onOpenChange: (open: boolean) => void;
  }) =>
    open ? (
      <>
        <button
          data-testid="cancel-remove"
          onClick={() => onOpenChange(false)}
        >
          Cancel
        </button>
        <button
          data-testid="confirm-remove"
          onClick={async () => {
            await onConfirm();
            onOpenChange(false);
          }}
        >
          {confirmLabel}
        </button>
      </>
    ) : null,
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

vi.mock("@/components/FeatureAttention", () => ({
  FeatureAttention: ({ feature }: { feature: PlanFeature }) => (
    <div>{PlanFeature[feature]}</div>
  ),
}));

vi.mock("@/types/semanticTypes", () => ({
  isBuiltinSemanticTypeId: (id: string) => id.startsWith("bb."),
  isLegacyBuiltinSemanticTypeId: (id: string) =>
    id === "bb.default" || id === "bb.default-partial",
  filterSelectableSemanticTypes: (
    semanticTypes: Array<{ id: string; title: string }>,
    preserveIds?: Iterable<string>
  ) => {
    const preserved = preserveIds ? new Set(preserveIds) : undefined;
    return semanticTypes.filter(
      ({ id }) =>
        (id !== "bb.default" && id !== "bb.default-partial") ||
        preserved?.has(id) === true
    );
  },
  getSemanticTypeListWithBuiltins: (
    semanticTypeList: Array<{ id: string; title: string }>
  ) => [
    { id: "bb.email", title: "Email" },
    { id: "bb.sensitive", title: "Sensitive" },
    { id: "bb.default", title: "Default" },
    { id: "bb.default-partial", title: "Default Partial" },
    ...semanticTypeList.filter(({ id }) => !id.startsWith("bb.")),
  ],
}));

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
    getProjectClassification: mocks.getProjectClassification,
    hasFeature: mocks.hasFeature,
    instanceMissingLicense: mocks.instanceMissingLicense,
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
  });
  mocks.getOrFetchSettingByName.mockReset();
  mocks.getSettingByName.mockReset();
  mocks.getProjectClassification.mockReset();
  mocks.getProjectClassification.mockReturnValue({
    id: "classification-config",
    levels: [
      { level: 1, title: "Level 1" },
      { level: 2, title: "Level 2" },
    ],
    classification: {
      PII: {
        id: "PII",
        title: "PII",
        level: 1,
      },
      CONFIDENTIAL: {
        id: "CONFIDENTIAL",
        title: "Confidential",
        level: 2,
      },
    },
  });
  mocks.getSettingByName.mockImplementation((name: Setting_SettingName) => {
    if (name !== Setting_SettingName.SEMANTIC_TYPES) {
      return undefined;
    }
    return {
      value: {
        value: {
          case: "semanticType",
          value: {
            types: [
              { id: "EMAIL", title: "Email" },
              { id: "PHONE", title: "Phone" },
            ],
          },
        },
      },
    };
  });
  mocks.hasFeature.mockReset();
  mocks.hasFeature.mockReturnValue(true);
  mocks.instanceMissingLicense.mockReset();
  mocks.instanceMissingLicense.mockReturnValue(false);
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
  mocks.getDatabaseProject.mockReset();
  mocks.getDatabaseProject.mockReturnValue({
    name: "projects/proj1",
    dataClassificationConfigId: "classification-config",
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
    const classificationConfig = {
      id: "classification-config",
      levels: [{ level: 1, title: "L1" }],
      classification: {
        PII: {
          id: "PII",
          title: "PII",
          level: 1,
        },
      },
    } as unknown as DataClassificationSetting_DataClassificationConfig;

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
          classificationConfig,
          columns: [
            {
              name: "id",
              semanticType: "",
              classification: "",
              type: "integer",
              defaultValue: "nextval('public.audit_id_seq'::regclass)",
              nullable: false,
              collation: "",
              comment: "",
            },
            {
              name: "query",
              semanticType: "SQL",
              classification: "PII",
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
          showColumnClassification: true,
          showColumnCollation: true,
          showCollation: true,
          showIndexComment: true,
          showIndexes: true,
          showIndexSize: true,
          showIndexVisible: false,
          showSemanticType: true,
        },
      })
    );

    render();
    await flush();

    expect(container.textContent).toContain("database.classification.self");
    expect(container.textContent).toContain("PII");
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

  test("supports column classification and semantic type editing without table-level classification", async () => {
    const classificationConfig = {
      id: "classification-config",
      levels: [
        { level: 1, title: "Level 1" },
        { level: 2, title: "Level 2" },
      ],
      classification: {
        PII: {
          id: "PII",
          title: "PII",
          level: 1,
        },
        CONFIDENTIAL: {
          id: "CONFIDENTIAL",
          title: "Confidential",
          level: 2,
        },
      },
    } as unknown as DataClassificationSetting_DataClassificationConfig;

    const { container, render, unmount } = renderIntoContainer(
      createElement(TableDetailSheet as unknown as ElementType, {
        open: true,
        onOpenChange: vi.fn(),
        table: {
          database: makeDatabase(),
          editable: true,
          name: '"public"."audit"',
          schema: "public",
          tableName: "audit",
          classificationConfig,
          columns: [
            {
              name: "query",
              semanticType: "EMAIL",
              classification: "PII",
              type: "text",
              defaultValue: "No default",
              nullable: true,
            },
          ],
          rowCount: "0",
          dataSize: "8 KB",
          indexSize: "32 KB",
          indexes: [],
          showColumnClassification: true,
          showIndexes: false,
          showSemanticType: true,
        },
      })
    );

    render();
    await flush();

    expect(
      container.querySelector('[data-testid="table-classification-edit"]')
    ).toBeNull();
    const semanticTypeEditButton = container.querySelector(
      '[data-testid="column-semantic-type-query-edit"]'
    );
    const semanticTypeRemoveButton = container.querySelector(
      '[data-testid="column-semantic-type-query-remove"]'
    );
    const classificationEditButton = container.querySelector(
      '[data-testid="column-classification-query-edit"]'
    );
    const classificationRemoveButton = container.querySelector(
      '[data-testid="column-classification-query-remove"]'
    );

    expect(semanticTypeEditButton).not.toBeNull();
    expect(semanticTypeRemoveButton).not.toBeNull();
    expect(classificationEditButton).not.toBeNull();
    expect(classificationRemoveButton).not.toBeNull();

    press(semanticTypeEditButton as HTMLElement);
    await flush();
    click(
      container.querySelector(
        '[data-testid="semantic-type-option-PHONE"]'
      ) as HTMLElement
    );
    await flush();

    press(classificationEditButton as HTMLElement);
    await flush();
    click(
      container.querySelector(
        '[data-testid="classification-option-CONFIDENTIAL"]'
      ) as HTMLElement
    );
    await flush();

    click(classificationRemoveButton as HTMLElement);
    await flush();
    expect(mocks.updateColumnCatalog).toHaveBeenCalledTimes(2);
    click(container.querySelector('[data-testid="cancel-remove"]') as HTMLElement);
    await flush();
    expect(mocks.updateColumnCatalog).toHaveBeenCalledTimes(2);
    expect(container.querySelector('[data-testid="confirm-remove"]')).toBeNull();

    click(classificationRemoveButton as HTMLElement);
    await flush();
    expect(mocks.updateColumnCatalog).toHaveBeenCalledTimes(2);
    click(container.querySelector('[data-testid="confirm-remove"]') as HTMLElement);
    await flush();
    expect(mocks.updateColumnCatalog).toHaveBeenCalledTimes(3);

    expect(mocks.updateColumnCatalog).toHaveBeenNthCalledWith(
      1,
      expect.objectContaining({
        database: "instances/inst1/databases/db",
        schema: "public",
        table: "audit",
        column: "query",
        columnCatalog: { semanticType: "PHONE" },
        report: undefined,
      })
    );
    expect(mocks.updateColumnCatalog).toHaveBeenNthCalledWith(
      2,
      expect.objectContaining({
        database: "instances/inst1/databases/db",
        schema: "public",
        table: "audit",
        column: "query",
        columnCatalog: { classification: "CONFIDENTIAL" },
        report: undefined,
      })
    );
    expect(mocks.updateColumnCatalog).toHaveBeenNthCalledWith(
      3,
      expect.objectContaining({
        database: "instances/inst1/databases/db",
        schema: "public",
        table: "audit",
        column: "query",
        columnCatalog: { classification: "" },
        report: { byCaller: true },
      })
    );

    unmount();
  });

  test("offers built-in semantic types when the workspace setting is empty", async () => {
    mocks.getSettingByName.mockReturnValue({
      value: {
        value: {
          case: "semanticType",
          value: { types: [] },
        },
      },
    });

    const { container, render, unmount } = renderIntoContainer(
      createElement(TableDetailSheet as unknown as ElementType, {
        open: true,
        onOpenChange: vi.fn(),
        table: {
          database: makeDatabase(),
          editable: true,
          name: '"public"."audit"',
          schema: "public",
          tableName: "audit",
          columns: [
            {
              name: "email",
              semanticType: "",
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
      container.querySelector(
        '[data-testid="semantic-type-option-bb-sensitive"]'
      )
    ).not.toBeNull();
    expect(
      container.querySelector('[data-testid="semantic-type-option-bb-default"]')
    ).toBeNull();
    expect(
      container.querySelector(
        '[data-testid="semantic-type-option-bb-default-partial"]'
      )
    ).toBeNull();

    unmount();
  });

  test("loads classification config from settings when the dialog prop is unavailable", async () => {
    const { container, render, unmount } = renderIntoContainer(
      createElement(TableDetailSheet as unknown as ElementType, {
        open: true,
        onOpenChange: vi.fn(),
        table: {
          database: makeDatabase(),
          editable: true,
          name: '"public"."audit"',
          schema: "public",
          tableName: "audit",
          columns: [
            {
              name: "query",
              semanticType: "EMAIL",
              classification: "PII",
              type: "text",
              defaultValue: "No default",
              nullable: true,
            },
          ],
          rowCount: "0",
          dataSize: "8 KB",
          indexSize: "32 KB",
          indexes: [],
          showColumnClassification: true,
          showIndexes: false,
          showSemanticType: true,
        },
      })
    );

    render();
    await flush();

    expect(
      container.querySelector('[data-testid="table-classification-edit"]')
    ).toBeNull();
    expect(
      container.querySelector(
        '[data-testid="column-classification-query-edit"]'
      )
    ).not.toBeNull();

    press(
      container.querySelector(
        '[data-testid="column-classification-query-edit"]'
      ) as HTMLElement
    );
    await flush();
    click(
      container.querySelector(
        '[data-testid="classification-option-PII"]'
      ) as HTMLElement
    );
    await flush();

    expect(mocks.getOrFetchSettingByName).toHaveBeenCalledWith(
      Setting_SettingName.DATA_CLASSIFICATION,
      true
    );

    unmount();
  });

  test("shows unknown column classification ids instead of replacing them with a placeholder", async () => {
    const { container, render, unmount } = renderIntoContainer(
      createElement(TableDetailSheet as unknown as ElementType, {
        open: true,
        onOpenChange: vi.fn(),
        table: {
          database: makeDatabase(),
          editable: false,
          name: '"public"."audit"',
          schema: "public",
          tableName: "audit",
          columns: [
            {
              name: "query",
              classification: "LEGACY_PII",
              type: "text",
              defaultValue: "No default",
              nullable: true,
            },
          ],
          rowCount: "0",
          dataSize: "8 KB",
          indexSize: "32 KB",
          indexes: [],
          showColumnClassification: true,
          showIndexes: false,
        },
      })
    );

    render();
    await flush();

    expect(container.textContent).toContain("LEGACY_PII");

    unmount();
  });

  test("restores partition and trigger sections in the React table detail sheet", async () => {
    const { container, render, unmount } = renderIntoContainer(
      createElement(TableDetailSheet as unknown as ElementType, {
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
              kind: {
                case: "objectSchema",
                value: {
                  type: ObjectSchema_Type.OBJECT,
                  semanticType: "bb.email",
                },
              },
            }),
          ],
        },
      ],
    });

    const { container, render, unmount } = renderIntoContainer(
      createElement(TableDetailSheet as unknown as ElementType, {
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
    expect((textarea as HTMLTextAreaElement).value).toContain(
      '"semanticType": "bb.email"'
    );

    changeValue(
      textarea as HTMLTextAreaElement,
      toJsonString(
        TableCatalogSchema,
        create(TableCatalogSchema, {
          name: "orders",
          kind: {
            case: "objectSchema",
            value: {
              type: ObjectSchema_Type.OBJECT,
              semanticType: "bb.phone",
            },
          },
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
                kind: expect.objectContaining({
                  case: "objectSchema",
                  value: expect.objectContaining({
                    semanticType: "bb.phone",
                  }),
                }),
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
