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
import {
  getLevelTag,
  getSemanticTypeTag,
  getStringTag,
  withLevelTag,
  withSemanticTypeTag,
} from "@/lib/sensitive-data/catalogTags";
import type { DatabaseCatalog } from "@/types/proto-es/v1/database_catalog_service_pb";
import { ObjectSchema_Type } from "@/types/proto-es/v1/database_catalog_service_pb";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import { Setting_SettingName } from "@/types/proto-es/v1/setting_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const makeColumn = () => ({
  name: "email",
  tags: withSemanticTypeTag(withLevelTag({}, 2), "EMAIL"),
});

const makeObjectSchema = () => ({
  type: ObjectSchema_Type.OBJECT,
  semanticType: "",
  kind: {
    case: "structKind" as const,
    value: {
      properties: {
        contact: {
          type: ObjectSchema_Type.OBJECT,
          semanticType: "",
          kind: {
            case: "structKind" as const,
            value: {
              properties: {
                email: {
                  type: ObjectSchema_Type.STRING,
                  semanticType: "EMAIL",
                },
                phone: {
                  type: ObjectSchema_Type.STRING,
                  semanticType: "PHONE",
                },
              },
            },
          },
        },
      },
    },
  },
});

const makeDatabaseCatalog = (): DatabaseCatalog =>
  ({
    tags: {},
    schemas: [
      {
        name: "public",
        tables: [
          {
            name: "book",
            kind: {
              case: "columns",
              value: {
                columns: [makeColumn()],
              },
            },
            tags: {},
          },
          {
            name: "profile",
            kind: {
              case: "objectSchema",
              value: makeObjectSchema(),
            },
            tags: {},
          },
        ],
      },
    ],
  }) as DatabaseCatalog;

const makeSimpleCatalog = (): DatabaseCatalog =>
  ({
    tags: {},
    schemas: [
      {
        name: "public",
        tables: [
          {
            name: "book",
            kind: {
              case: "columns",
              value: {
                columns: [makeColumn()],
              },
            },
            tags: {},
          },
        ],
      },
    ],
  }) as DatabaseCatalog;

const makeDatabase = (): Database =>
  ({
    name: "instances/inst1/databases/db1",
    project: "projects/proj1",
  }) as Database;

const click = (element: HTMLElement) => {
  act(() => {
    element.dispatchEvent(
      new MouseEvent("click", { bubbles: true, cancelable: true })
    );
  });
};

const changeSelect = async (select: HTMLSelectElement, value: string) => {
  act(() => {
    const descriptor = Object.getOwnPropertyDescriptor(
      HTMLSelectElement.prototype,
      "value"
    );
    descriptor?.set?.call(select, value);
    select.dispatchEvent(new Event("change", { bubbles: true }));
  });

  await flush();
};

const flush = async () => {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
  });
};

const renderIntoContainer = (element: ReturnType<typeof createElement>) => {
  const container = document.createElement("div");
  const root = createRoot(container);
  return {
    container,
    render: (nextElement = element) => {
      act(() => {
        root.render(nextElement);
      });
    },
    unmount: () =>
      act(() => {
        root.unmount();
      }),
  };
};

const catalogTagSetting = () => ({
  value: {
    value: {
      case: "catalogTags",
      value: {
        semanticTypes: [
          { id: "EMAIL", title: "Email" },
          { id: "PHONE", title: "Phone" },
        ],
        levels: [
          { level: 1, title: "Public" },
          { level: 2, title: "Internal" },
          { level: 3, title: "Confidential" },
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
});

const mocks = vi.hoisted(() => {
  const localStorage = {
    clear: vi.fn(),
    getItem: vi.fn(() => null),
    removeItem: vi.fn(),
    setItem: vi.fn(),
  };

  vi.stubGlobal("localStorage", localStorage);

  const hasProjectPermissionV2 = vi.fn(
    (_project?: unknown, _permission?: string) => true
  );

  return {
    localStorage,
    featureToRef: vi.fn(() => ({ value: true })),
    useDatabaseCatalog: vi.fn(() => makeDatabaseCatalog()),
    getOrFetchPolicyByParentAndType: vi.fn(),
    upsertPolicy: vi.fn(),
    updateColumnCatalog: vi.fn(),
    updateDatabaseCatalog: vi.fn(),
    getOrFetchSettingByName: vi.fn(),
    updateDatabaseTags: vi.fn(),
    getSettingByName: vi.fn(() => catalogTagSetting()),
    pushNotification: vi.fn(),
    getDatabaseProject: vi.fn((database: { project: string }) => ({
      name: database.project,
    })),
    getInstanceResource: vi.fn(() => ({
      name: "instances/inst1",
      engine: 1,
    })),
    instanceV1MaskingForNoSQL: vi.fn(() => false),
    useAppDatabaseMetadata: vi.fn(() => ({
      schemas: [
        {
          name: "public",
          tables: [
            {
              name: "book",
              columns: [{ name: "email" }, { name: "phone" }],
            },
          ],
        },
      ],
    })),
    hasProjectPermissionV2,
    autoDatabaseRoute: vi.fn(() => ({ name: "database" })),
    routerResolve: vi.fn(() => ({ fullPath: "/database/route" })),
    PermissionGuard: vi.fn(
      ({
        project,
        permissions,
        children,
      }: {
        project?: { name: string };
        permissions: string[];
        children: (props: { disabled: boolean }) => ReactNode;
      }) => {
        const disabled =
          !project ||
          !permissions.every((permission) =>
            hasProjectPermissionV2(project, permission)
          );
        return children({ disabled });
      }
    ),
    FeatureAttention: vi.fn(() => <div data-testid="feature-attention" />),
    FeatureModal: vi.fn(
      ({
        open,
        onFeatureUnlocked,
      }: {
        open: boolean;
        onFeatureUnlocked?: () => void;
      }) =>
        open ? (
          <div data-testid="feature-modal">
            <button type="button" onClick={onFeatureUnlocked}>
              unlock-feature
            </button>
          </div>
        ) : null
    ),
    FeatureBadge: vi.fn(() => <div data-testid="feature-badge" />),
    Button: (props: ButtonHTMLAttributes<HTMLButtonElement>) => (
      <button {...props} />
    ),
    Input: (props: InputHTMLAttributes<HTMLInputElement>) => (
      <input {...props} />
    ),
    Dialog: ({ open, children }: { open: boolean; children: ReactNode }) =>
      open ? <div data-testid="dialog-root">{children}</div> : null,
    DialogContent: ({ children }: { children: ReactNode }) => (
      <div>{children}</div>
    ),
    DialogTitle: ({ children }: { children: ReactNode }) => <h1>{children}</h1>,
    Sheet: ({ open, children }: { open: boolean; children: ReactNode }) =>
      open ? <div data-testid="sheet-root">{children}</div> : null,
    SheetBody: ({ children }: { children: ReactNode }) => <div>{children}</div>,
    SheetContent: ({ children }: { children: ReactNode }) => (
      <div>{children}</div>
    ),
    SheetDescription: ({ children }: { children: ReactNode }) => (
      <p>{children}</p>
    ),
    SheetFooter: ({ children }: { children: ReactNode }) => (
      <div>{children}</div>
    ),
    SheetHeader: ({ children }: { children: ReactNode }) => (
      <div>{children}</div>
    ),
    SheetTitle: ({ children }: { children: ReactNode }) => <h1>{children}</h1>,
    AlertDialog: ({
      open,
      children,
    }: {
      open: boolean;
      children: ReactNode;
    }) => (open ? <div data-testid="alert-dialog-root">{children}</div> : null),
    AlertDialogContent: ({ children }: { children: ReactNode }) => (
      <div>{children}</div>
    ),
    AlertDialogClose: ({ children }: { children: ReactNode }) => (
      <>{children}</>
    ),
    AlertDialogDescription: ({ children }: { children: ReactNode }) => (
      <p>{children}</p>
    ),
    AlertDialogFooter: ({ children }: { children: ReactNode }) => (
      <div>{children}</div>
    ),
    AlertDialogTitle: ({ children }: { children: ReactNode }) => (
      <h1>{children}</h1>
    ),
    Select: ({
      value,
      disabled,
      onValueChange,
      children,
    }: {
      value?: string;
      disabled?: boolean;
      onValueChange?: (value: string) => void;
      children: ReactNode;
    }) => (
      <select
        value={value}
        disabled={disabled}
        onChange={(event) => onValueChange?.(event.target.value)}
      >
        {children}
      </select>
    ),
    SelectTrigger: ({ children }: { children: ReactNode }) => <>{children}</>,
    SelectValue: ({ children }: { children: ReactNode }) => (
      <option value="">{children}</option>
    ),
    SelectContent: ({ children }: { children: ReactNode }) => <>{children}</>,
    SelectItem: ({
      value,
      children,
    }: {
      value: string;
      children: ReactNode;
    }) => <option value={value}>{children}</option>,
    Tooltip: ({
      content,
      children,
    }: {
      content: ReactNode;
      children: ReactNode;
    }) => (
      <span data-testid="tooltip" data-content={String(content)}>
        {children}
      </span>
    ),
    DatabaseResourceSelector: vi.fn(() => (
      <div data-testid="resource-selector" />
    )),
    ExprEditor: vi.fn(() => <div data-testid="expr-editor" />),
    AccountMultiSelect: vi.fn(() => <div data-testid="account-multi-select" />),
    ExpirationPicker: vi.fn(() => <div data-testid="expiration-picker" />),
    GrantAccessDialog: vi.fn(
      ({
        open,
        columnList,
      }: {
        open: boolean;
        columnList: Array<{ maskData: { column: string } }>;
      }) => (
        <div
          data-testid="grant-access-dialog"
          data-open={open ? "true" : "false"}
          data-column-count={columnList.length}
          data-columns={JSON.stringify(
            columnList.map(({ maskData }) => maskData.column)
          )}
        />
      )
    ),
    useTranslation: vi.fn(() => ({
      t: (key: string) => key,
      i18n: { exists: () => false },
    })),
    useProductIntro: vi.fn(),
  };
});

let DatabaseCatalogPanel: typeof import("./DatabaseCatalogPanel").DatabaseCatalogPanel;

vi.stubGlobal("localStorage", mocks.localStorage);

vi.mock("react-i18next", async (importOriginal) => ({
  ...(await importOriginal<typeof import("react-i18next")>()),
  useTranslation: mocks.useTranslation,
}));

vi.mock("@/stores", () => ({
  featureToRef: mocks.featureToRef,
  pushNotification: mocks.pushNotification,
}));

vi.mock("@/lib/productIntro", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/lib/productIntro")>()),
  useProductIntro: mocks.useProductIntro,
}));

vi.mock("@/hooks/useDatabaseCatalog", () => ({
  useDatabaseCatalog: () => mocks.useDatabaseCatalog(),
}));

vi.mock("@/hooks/useAppDatabaseMetadata", () => ({
  useAppDatabaseMetadata: () => mocks.useAppDatabaseMetadata(),
}));

vi.mock("@/lib/column-data-table/utils", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/lib/column-data-table/utils")>()),
  updateColumnCatalog: mocks.updateColumnCatalog,
  updateDatabaseTags: mocks.updateDatabaseTags,
}));

vi.mock("@/stores/app", () => {
  const getState = () => ({
    getOrFetchDatabaseCatalog: async () => mocks.useDatabaseCatalog(),
    updateDatabaseCatalog: mocks.updateDatabaseCatalog,
    getOrFetchPolicyByParentAndType: mocks.getOrFetchPolicyByParentAndType,
    upsertPolicy: mocks.upsertPolicy,
    getOrFetchSettingByName: mocks.getOrFetchSettingByName,
    getSettingByName: mocks.getSettingByName,
    hasFeature: () => mocks.featureToRef().value,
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
  autoDatabaseRoute: mocks.autoDatabaseRoute,
  getDatabaseProject: mocks.getDatabaseProject,
  getInstanceResource: mocks.getInstanceResource,
  hasProjectPermissionV2: mocks.hasProjectPermissionV2,
  instanceV1MaskingForNoSQL: mocks.instanceV1MaskingForNoSQL,
}));

vi.mock("@/app/router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/app/router")>()),
  router: {
    resolve: mocks.routerResolve,
  },
}));

vi.mock("@/components/FeatureAttention", () => ({
  FeatureAttention: mocks.FeatureAttention,
}));

vi.mock("@/components/FeatureBadge", () => ({
  FeatureBadge: mocks.FeatureBadge,
}));

vi.mock("@/components/ui/feature-modal", () => ({
  FeatureModal: mocks.FeatureModal,
}));

vi.mock("@/components/PermissionGuard", () => ({
  PermissionGuard: mocks.PermissionGuard,
}));

vi.mock("@/components/ui/alert-dialog", () => ({
  AlertDialog: mocks.AlertDialog,
  AlertDialogClose: mocks.AlertDialogClose,
  AlertDialogContent: mocks.AlertDialogContent,
  AlertDialogDescription: mocks.AlertDialogDescription,
  AlertDialogFooter: mocks.AlertDialogFooter,
  AlertDialogTitle: mocks.AlertDialogTitle,
}));

vi.mock("@/components/ui/button", () => ({
  Button: mocks.Button,
}));

vi.mock("@/components/ui/dialog", () => ({
  Dialog: mocks.Dialog,
  DialogContent: mocks.DialogContent,
  DialogTitle: mocks.DialogTitle,
}));

vi.mock("@/components/ui/input", () => ({
  Input: mocks.Input,
}));

vi.mock("@/components/ui/sheet", () => ({
  Sheet: mocks.Sheet,
  SheetBody: mocks.SheetBody,
  SheetContent: mocks.SheetContent,
  SheetDescription: mocks.SheetDescription,
  SheetFooter: mocks.SheetFooter,
  SheetHeader: mocks.SheetHeader,
  SheetTitle: mocks.SheetTitle,
}));

vi.mock("@/components/ui/select", () => {
  // A native <option> may hold only text, and items can render markup — a
  // semantic type's title over its masking effect — so the mock flattens it.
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
    disabled?: boolean;
    onValueChange?: (value: string) => void;
  }>({});
  return {
    Select: ({
      value,
      disabled,
      onValueChange,
      children,
    }: {
      value?: string;
      disabled?: boolean;
      onValueChange?: (value: string) => void;
      children: ReactNode;
    }) => (
      <SelectContext.Provider value={{ value, disabled, onValueChange }}>
        {children}
      </SelectContext.Provider>
    ),
    SelectTrigger: ({ children }: { children: ReactNode }) => (
      <div data-testid="select-trigger">{children}</div>
    ),
    SelectValue: ({
      children,
    }: {
      children?: ReactNode | ((value: string | undefined) => ReactNode);
    }) => {
      const { value } = useContext(SelectContext);
      return (
        <span data-testid="select-value">
          {typeof children === "function"
            ? children(value)
            : (children ?? value)}
        </span>
      );
    },
    SelectContent: ({ children }: { children: ReactNode }) => {
      const { value, disabled, onValueChange } = useContext(SelectContext);
      return (
        <select
          value={value}
          disabled={disabled}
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

vi.mock("@/components/ui/tooltip", () => ({
  Tooltip: mocks.Tooltip,
  BlockTooltip: mocks.Tooltip,
}));

vi.mock("../catalog/GrantAccessDialog", () => ({
  GrantAccessDialog: mocks.GrantAccessDialog,
}));

const getButton = (container: HTMLElement, label: string) =>
  Array.from(container.querySelectorAll("button")).find(
    (button) => button.textContent === label
  );

const getCheckboxes = (container: HTMLElement) =>
  Array.from(
    container.querySelectorAll('input[type="checkbox"]')
  ) as HTMLInputElement[];

beforeEach(async () => {
  vi.stubGlobal("localStorage", mocks.localStorage);
  mocks.useTranslation.mockReset();
  mocks.useTranslation.mockReturnValue({
    t: (key: string) => key,
    i18n: { exists: () => false },
  });
  mocks.useDatabaseCatalog.mockReset();
  mocks.useDatabaseCatalog.mockReturnValue(makeDatabaseCatalog());
  mocks.getOrFetchPolicyByParentAndType.mockReset();
  mocks.upsertPolicy.mockReset();
  mocks.updateDatabaseCatalog.mockReset();
  mocks.updateDatabaseCatalog.mockResolvedValue(undefined);
  mocks.updateColumnCatalog.mockReset();
  mocks.updateColumnCatalog.mockResolvedValue(undefined);
  mocks.getOrFetchSettingByName.mockReset();
  mocks.updateDatabaseTags.mockReset();
  mocks.updateDatabaseTags.mockResolvedValue(undefined);
  mocks.getSettingByName.mockReset();
  mocks.getSettingByName.mockReturnValue(catalogTagSetting());
  mocks.pushNotification.mockReset();
  mocks.getDatabaseProject.mockReset();
  mocks.getDatabaseProject.mockImplementation(
    (database: { project: string }) => ({
      name: database.project,
    })
  );
  mocks.getInstanceResource.mockReset();
  mocks.getInstanceResource.mockReturnValue({
    name: "instances/inst1",
    engine: 1,
  });
  mocks.instanceV1MaskingForNoSQL.mockReset();
  mocks.instanceV1MaskingForNoSQL.mockReturnValue(false);
  mocks.useAppDatabaseMetadata.mockReset();
  mocks.useAppDatabaseMetadata.mockReturnValue({
    schemas: [
      {
        name: "public",
        tables: [
          {
            name: "book",
            columns: [{ name: "email" }, { name: "phone" }],
          },
        ],
      },
    ],
  });
  mocks.featureToRef.mockReset();
  mocks.featureToRef.mockReturnValue({ value: true });
  mocks.hasProjectPermissionV2.mockReset();
  mocks.hasProjectPermissionV2.mockReturnValue(true);
  mocks.PermissionGuard.mockClear();
  mocks.FeatureAttention.mockClear();
  mocks.FeatureModal.mockClear();
  mocks.FeatureBadge.mockClear();
  mocks.GrantAccessDialog.mockClear();
  mocks.DatabaseResourceSelector.mockClear();
  mocks.ExprEditor.mockClear();
  mocks.AccountMultiSelect.mockClear();
  mocks.ExpirationPicker.mockClear();
  mocks.autoDatabaseRoute.mockClear();
  mocks.routerResolve.mockClear();
  vi.resetModules();
  ({ DatabaseCatalogPanel } = await import("./DatabaseCatalogPanel"));
});

describe("DatabaseCatalogPanel", () => {
  test("groups Agent help with catalog actions after search", async () => {
    const { container, render, unmount } = renderIntoContainer(
      createElement(DatabaseCatalogPanel, {
        database: makeDatabase(),
      })
    );

    render();
    await flush();

    const helpButton = getButton(container, "agent.masking.ask-agent-short");
    const searchInput = container.querySelector<HTMLInputElement>(
      'input[placeholder="common.search"]'
    );
    const markSensitiveButton = getButton(
      container,
      "settings.sensitive-data.mark-sensitive-data"
    );
    expect(helpButton).toBeDefined();
    expect(searchInput).toBeDefined();
    expect(markSensitiveButton).toBeDefined();
    expect(
      Boolean(
        searchInput!.compareDocumentPosition(helpButton!) &
          Node.DOCUMENT_POSITION_FOLLOWING
      )
    ).toBe(true);
    expect(
      Boolean(
        helpButton!.compareDocumentPosition(markSensitiveButton!) &
          Node.DOCUMENT_POSITION_FOLLOWING
      )
    ).toBe(true);

    unmount();
  });

  test("renders flattened relational and object-schema rows", async () => {
    const { container, render, unmount } = renderIntoContainer(
      createElement(DatabaseCatalogPanel, {
        database: makeDatabase(),
      })
    );

    render();
    await flush();

    expect(container.textContent).toContain("public.book");
    expect(container.textContent).toContain("email");
    expect(container.textContent).toContain("public.profile");
    expect(container.textContent).toContain("contact.email");

    unmount();
  });

  test("shows mark sensitive data when catalog update is permitted", async () => {
    mocks.featureToRef.mockReturnValue({ value: false });

    const { container, render, unmount } = renderIntoContainer(
      createElement(DatabaseCatalogPanel, {
        database: makeDatabase(),
      })
    );

    render();
    await flush();

    const button = getButton(
      container,
      "settings.sensitive-data.mark-sensitive-data"
    );
    expect(button).toBeDefined();
    expect(button?.getAttribute("data-product-intro-target")).toBe(
      "mark-sensitive-data"
    );

    unmount();
  });

  test("hides mark sensitive data for NoSQL databases", async () => {
    mocks.instanceV1MaskingForNoSQL.mockReturnValue(true);

    const { container, render, unmount } = renderIntoContainer(
      createElement(DatabaseCatalogPanel, {
        database: makeDatabase(),
      })
    );

    render();
    await flush();

    expect(
      getButton(
        container,
        "settings.sensitive-data.mark-sensitive-data"
      )
    ).toBeUndefined();

    unmount();
  });

  test("hides mark sensitive data without catalog update permission", async () => {
    mocks.hasProjectPermissionV2.mockImplementation(
      (_project, permission) => permission !== "bb.databaseCatalogs.update"
    );

    const { container, render, unmount } = renderIntoContainer(
      createElement(DatabaseCatalogPanel, {
        database: makeDatabase(),
      })
    );

    render();
    await flush();

    expect(
      getButton(
        container,
        "settings.sensitive-data.mark-sensitive-data"
      )
    ).toBeUndefined();

    unmount();
  });

  test("opens the shared feature modal when marking requires data masking", async () => {
    mocks.featureToRef.mockReturnValue({ value: false });

    const { container, render, unmount } = renderIntoContainer(
      createElement(DatabaseCatalogPanel, {
        database: makeDatabase(),
      })
    );

    render();
    await flush();

    click(
      getButton(
        container,
        "settings.sensitive-data.mark-sensitive-data"
      ) as HTMLElement
    );
    await flush();

    expect(container.querySelector('[data-testid="feature-modal"]')).not.toBeNull();
    expect(container.querySelector('[data-testid="sheet-root"]')).toBeNull();

    unmount();
  });

  test("continues to mark sensitive data after the trial unlocks masking", async () => {
    mocks.featureToRef.mockReturnValue({ value: false });

    const { container, render, unmount } = renderIntoContainer(
      createElement(DatabaseCatalogPanel, {
        database: makeDatabase(),
      })
    );

    render();
    await flush();
    click(
      getButton(
        container,
        "settings.sensitive-data.mark-sensitive-data"
      ) as HTMLElement
    );
    await flush();

    click(getButton(container, "unlock-feature") as HTMLElement);
    await flush();

    expect(container.querySelector('[data-testid="feature-modal"]')).toBeNull();
    expect(container.querySelector('[data-testid="sheet-root"]')).not.toBeNull();
    unmount();
  });

  test("marks a selected database column with a semantic type", async () => {
    const { container, render, unmount } = renderIntoContainer(
      createElement(DatabaseCatalogPanel, {
        database: makeDatabase(),
      })
    );

    render();
    await flush();

    click(
      getButton(
        container,
        "settings.sensitive-data.mark-sensitive-data"
      ) as HTMLElement
    );
    await flush();

    const sheet = container.querySelector('[data-testid="sheet-root"]');
    expect(sheet).not.toBeNull();

    let selects = Array.from(sheet?.querySelectorAll("select") ?? []);
    // Schema, table, columns, semantic type, and level.
    expect(selects).toHaveLength(5);
    await changeSelect(selects[0] as HTMLSelectElement, "0");
    let renderedValues = Array.from(
      sheet?.querySelectorAll('[data-testid="select-value"]') ?? []
    );
    expect(renderedValues[0]?.textContent).toBe("public");

    selects = Array.from(sheet?.querySelectorAll("select") ?? []);
    await changeSelect(selects[1] as HTMLSelectElement, "0");
    renderedValues = Array.from(
      sheet?.querySelectorAll('[data-testid="select-value"]') ?? []
    );
    expect(renderedValues[1]?.textContent).toBe("book");

    selects = Array.from(sheet?.querySelectorAll("select") ?? []);
    await changeSelect(selects[2] as HTMLSelectElement, "email");
    expect(
      Array.from(selects[3]?.options ?? []).map((option) => option.value)
    ).toEqual(expect.arrayContaining(["EMAIL", "PHONE"]));
    await changeSelect(selects[3] as HTMLSelectElement, "PHONE");

    click(
      getButton(
        sheet as HTMLElement,
        "settings.sensitive-data.apply-masking"
      ) as HTMLElement
    );
    await flush();

    expect(mocks.updateColumnCatalog).toHaveBeenCalledWith({
      database: "instances/inst1/databases/db1",
      schema: "public",
      table: "book",
      column: "email",
      columnCatalog: expect.any(Function),
      notification: "common.updated",
    });
    const { columnCatalog } = mocks.updateColumnCatalog.mock.calls[0][0] as {
      columnCatalog: (current: { tags: Record<string, never> }) => {
        tags: Parameters<typeof getSemanticTypeTag>[0];
      };
    };
    expect(getSemanticTypeTag(columnCatalog({ tags: {} }).tags)).toBe("PHONE");

    unmount();
  });

  test("offers the workspace semantic types in the sensitive-column table", async () => {
    mocks.useDatabaseCatalog.mockReturnValue(makeSimpleCatalog());

    const { container, render, unmount } = renderIntoContainer(
      createElement(DatabaseCatalogPanel, {
        database: makeDatabase(),
      })
    );

    render();
    await flush();

    const semanticTypeSelect =
      container.querySelector<HTMLSelectElement>("table select");
    expect(
      Array.from(semanticTypeSelect?.options ?? []).map(
        (option) => option.value
      )
    ).toEqual(["__EMPTY__", "EMAIL", "PHONE"]);
    expect(
      container.querySelector('table [data-testid="select-value"]')?.textContent
    ).toBe("Email");

    unmount();
  });

  test("edits the database level and custom tags", async () => {
    const { container, render, unmount } = renderIntoContainer(
      createElement(DatabaseCatalogPanel, {
        database: makeDatabase(),
      })
    );

    render();
    await flush();

    const section = container.querySelector("section") as HTMLElement;
    expect(section.textContent).toContain(
      "database.catalog-tags.database-tags"
    );
    const [levelSelect, classificationSelect] = Array.from(
      section.querySelectorAll("select")
    );
    expect(
      Array.from(classificationSelect?.options ?? []).map(
        (option) => option.value
      )
    ).toEqual(["__NONE__", "Contact", "Health"]);

    await changeSelect(levelSelect as HTMLSelectElement, "3");
    const update = mocks.updateDatabaseTags.mock.calls[0]?.[0] as {
      database: string;
      tags: (current: Record<string, never>) => Parameters<typeof getLevelTag>[0];
    };
    expect(update.database).toBe("instances/inst1/databases/db1");
    expect(getLevelTag(update.tags({}))).toBe(3);

    await changeSelect(classificationSelect as HTMLSelectElement, "Health");
    const second = mocks.updateDatabaseTags.mock.calls[1]?.[0] as typeof update;
    expect(getStringTag(second.tags({}), "classification")).toBe("Health");

    unmount();
  });

  test("keeps database tags read-only without the Enterprise feature", async () => {
    mocks.featureToRef.mockReturnValue({ value: false });

    const { container, render, unmount } = renderIntoContainer(
      createElement(DatabaseCatalogPanel, {
        database: makeDatabase(),
      })
    );

    render();
    await flush();

    const section = container.querySelector("section") as HTMLElement;
    expect(section.querySelector("select")).toBeNull();
    expect(mocks.FeatureAttention).toHaveBeenCalledWith(
      { feature: PlanFeature.FEATURE_DATA_CLASSIFICATION },
      undefined
    );

    unmount();
  });

  test("enables grant access after selecting a row", async () => {
    const { container, render, unmount } = renderIntoContainer(
      createElement(DatabaseCatalogPanel, {
        database: makeDatabase(),
      })
    );

    render();
    await flush();

    const grantAccessButton = getButton(
      container,
      "settings.sensitive-data.grant-access"
    );
    expect(grantAccessButton?.hasAttribute("disabled")).toBe(true);

    const checkboxes = getCheckboxes(container);
    expect(checkboxes).toHaveLength(4);
    click(checkboxes[1]);
    await flush();

    const enabledGrantAccessButton = getButton(
      container,
      "settings.sensitive-data.grant-access-count"
    );
    expect(enabledGrantAccessButton?.hasAttribute("disabled")).toBe(false);

    unmount();
  });

  test("continues to grant access after the trial unlocks masking", async () => {
    mocks.featureToRef.mockReturnValue({ value: false });

    const { container, render, unmount } = renderIntoContainer(
      createElement(DatabaseCatalogPanel, {
        database: makeDatabase(),
      })
    );

    render();
    await flush();

    const checkboxes = getCheckboxes(container);
    expect(checkboxes).toHaveLength(4);
    click(checkboxes[1]);
    await flush();

    click(
      getButton(
        container,
        "settings.sensitive-data.grant-access-count"
      ) as HTMLElement
    );
    await flush();

    expect(container.querySelector('[data-testid="feature-modal"]')).not.toBeNull();
    expect(mocks.GrantAccessDialog).toHaveBeenLastCalledWith(
      expect.objectContaining({
        open: false,
      }),
      undefined
    );
    expect(
      container
        .querySelector('[data-testid="grant-access-dialog"]')
        ?.getAttribute("data-open")
    ).toBe("false");

    click(getButton(container, "unlock-feature") as HTMLElement);
    await flush();

    expect(container.querySelector('[data-testid="feature-modal"]')).toBeNull();
    expect(
      container
        .querySelector('[data-testid="grant-access-dialog"]')
        ?.getAttribute("data-open")
    ).toBe("true");

    unmount();
  });

  test("passes permission inputs to the grant-access guard", async () => {
    const { render, unmount } = renderIntoContainer(
      createElement(DatabaseCatalogPanel, {
        database: makeDatabase(),
      })
    );

    render();
    await flush();

    expect(mocks.PermissionGuard).toHaveBeenCalledWith(
      expect.objectContaining({
        permissions: [
          "bb.policies.createMaskingExemptionPolicy",
          "bb.policies.updateMaskingExemptionPolicy",
          "bb.databaseCatalogs.get",
        ],
        project: expect.objectContaining({
          name: "projects/proj1",
        }),
      }),
      undefined
    );

    unmount();
  });

  test("clears a selected row from checked selection when deleted", async () => {
    const updateDatabaseCatalog = mocks.updateDatabaseCatalog;

    const { container, render, unmount } = renderIntoContainer(
      createElement(DatabaseCatalogPanel, {
        database: makeDatabase(),
      })
    );

    render();
    await flush();

    const checkboxes = getCheckboxes(container);
    expect(checkboxes).toHaveLength(4);
    click(checkboxes[1]);
    await flush();

    expect(
      getButton(
        container,
        "settings.sensitive-data.grant-access-count"
      )?.hasAttribute("disabled")
    ).toBe(false);

    const deleteButton = container.querySelector(
      'button[aria-label="settings.sensitive-data.remove-sensitive-column-tips"]'
    );
    expect(deleteButton).not.toBeNull();
    click(deleteButton as HTMLElement);
    await flush();

    const confirmButton = getButton(container, "common.delete");
    expect(confirmButton).not.toBeNull();
    click(confirmButton as HTMLElement);
    await flush();

    expect(updateDatabaseCatalog).toHaveBeenCalledTimes(1);
    expect(
      getButton(
        container,
        "settings.sensitive-data.grant-access"
      )?.hasAttribute("disabled")
    ).toBe(true);

    unmount();
  });

  test("keeps the delete dialog open with the error when removal fails", async () => {
    mocks.useDatabaseCatalog.mockReturnValue(makeSimpleCatalog());
    let rejectUpdate: (error: Error) => void = () => {};
    mocks.updateDatabaseCatalog.mockImplementationOnce(
      () =>
        new Promise((_, reject) => {
          rejectUpdate = reject;
        })
    );

    const { container, render, unmount } = renderIntoContainer(
      createElement(DatabaseCatalogPanel, {
        database: makeDatabase(),
      })
    );

    render();
    await flush();

    click(
      container.querySelector(
        'button[aria-label="settings.sensitive-data.remove-sensitive-column-tips"]'
      ) as HTMLElement
    );
    await flush();
    click(getButton(container, "common.delete") as HTMLElement);
    await flush();

    const dialog = container.querySelector(
      '[data-testid="alert-dialog-root"]'
    ) as HTMLElement;
    expect(getButton(dialog, "common.delete")?.disabled).toBe(true);
    expect(getButton(dialog, "common.cancel")?.disabled).toBe(true);

    await act(async () => {
      rejectUpdate(new Error("permission denied"));
    });
    await flush();

    expect(
      container.querySelector('[data-testid="alert-dialog-root"]')
    ).not.toBeNull();
    expect(container.textContent).toContain("permission denied");
    expect(getButton(dialog, "common.delete")?.disabled).toBe(false);
    expect(mocks.pushNotification).not.toHaveBeenCalled();

    click(getButton(dialog, "common.cancel") as HTMLElement);
    await flush();
    expect(
      container.querySelector('[data-testid="alert-dialog-root"]')
    ).toBeNull();

    unmount();
  });

  test("labels the selection checkboxes and search input", async () => {
    mocks.useDatabaseCatalog.mockReturnValue(makeSimpleCatalog());

    const { container, render, unmount } = renderIntoContainer(
      createElement(DatabaseCatalogPanel, {
        database: makeDatabase(),
      })
    );

    render();
    await flush();

    expect(
      Array.from(container.querySelectorAll('[role="checkbox"]')).map(
        (checkbox) => checkbox.getAttribute("aria-label")
      )
    ).toEqual(["common.select-all", "settings.sensitive-data.select-item"]);
    expect(
      container
        .querySelector('input[placeholder="common.search"]')
        ?.getAttribute("aria-label")
    ).toBe("common.search");
    expect(
      container
        .querySelector('label[for="database-catalog-level"]')
        ?.textContent
    ).toBe("database.catalog-tags.level");

    unmount();
  });

  test("updates semantic type and level independently", async () => {
    const updateDatabaseCatalog = mocks.updateDatabaseCatalog;
    const getOrFetchSettingByName = mocks.getOrFetchSettingByName;
    const catalog = makeSimpleCatalog();
    mocks.useDatabaseCatalog.mockReturnValue(catalog);

    const { container, render, unmount } = renderIntoContainer(
      createElement(DatabaseCatalogPanel, {
        database: makeDatabase(),
      })
    );

    render();
    await flush();

    expect(getOrFetchSettingByName).toHaveBeenCalledWith(
      Setting_SettingName.CATALOG_TAGS,
      true
    );

    const selects = Array.from(container.querySelectorAll("table select"));
    expect(selects).toHaveLength(2);

    const columnOf = (updated: DatabaseCatalog) => {
      const table = updated.schemas[0]?.tables[0];
      if (!table || table.kind.case !== "columns") {
        throw new Error("expected a column-backed table catalog");
      }
      return table.kind.value.columns[0];
    };

    await changeSelect(selects[0] as HTMLSelectElement, "__EMPTY__");
    expect(updateDatabaseCatalog).toHaveBeenCalledTimes(1);
    const first = updateDatabaseCatalog.mock.calls[0][0] as DatabaseCatalog;
    expect(getSemanticTypeTag(columnOf(first)?.tags)).toBe("");
    expect(getLevelTag(columnOf(first)?.tags)).toBe(2);

    await changeSelect(selects[1] as HTMLSelectElement, "3");
    expect(updateDatabaseCatalog).toHaveBeenCalledTimes(2);
    const second = updateDatabaseCatalog.mock.calls[1][0] as DatabaseCatalog;
    expect(getLevelTag(columnOf(second)?.tags)).toBe(3);
    expect(getSemanticTypeTag(columnOf(second)?.tags)).toBe("EMAIL");

    // The cached catalog is only replaced by the server's response.
    expect(getSemanticTypeTag(columnOf(catalog)?.tags)).toBe("EMAIL");

    expect(mocks.pushNotification).toHaveBeenCalledWith(
      expect.objectContaining({
        style: "SUCCESS",
        title: "common.updated",
      })
    );

    unmount();
  });

  test("renders an empty state when catalog data is not loaded", async () => {
    mocks.useDatabaseCatalog.mockReturnValue(
      undefined as unknown as DatabaseCatalog
    );

    const { container, render, unmount } = renderIntoContainer(
      createElement(DatabaseCatalogPanel, {
        database: makeDatabase(),
      })
    );

    render();
    await flush();

    expect(container.textContent).toContain("common.no-data");
    expect(container.querySelector('input[type="checkbox"]')).toBeNull();

    unmount();
  });

  test("disables row selection in NoSQL mode and keeps object-schema rows", async () => {
    mocks.instanceV1MaskingForNoSQL.mockReturnValue(true);

    const { container, render, unmount } = renderIntoContainer(
      createElement(DatabaseCatalogPanel, {
        database: makeDatabase(),
      })
    );

    render();
    await flush();

    expect(container.querySelector('input[type="checkbox"]')).toBeNull();
    expect(container.textContent).toContain("public.profile");
    expect(container.textContent).toContain("contact.email");

    unmount();
  });

  test("guards column-scoped grant-access selections in the dialog", async () => {
    const { container, render, unmount } = renderIntoContainer(
      createElement(DatabaseCatalogPanel, {
        database: makeDatabase(),
      })
    );

    render();
    await flush();

    const checkboxes = getCheckboxes(container);
    expect(checkboxes).toHaveLength(4);
    click(checkboxes[0]);
    await flush();

    click(
      getButton(
        container,
        "settings.sensitive-data.grant-access-count"
      ) as HTMLElement
    );
    await flush();

    const grantAccessDialog = container.querySelector(
      '[data-testid="grant-access-dialog"]'
    );
    expect(grantAccessDialog?.getAttribute("data-open")).toBe("true");
    expect(grantAccessDialog?.getAttribute("data-column-count")).toBe("3");
    expect(grantAccessDialog?.getAttribute("data-columns")).toContain("email");
    expect(grantAccessDialog?.getAttribute("data-columns")).toContain(
      "contact.email"
    );
    expect(grantAccessDialog?.getAttribute("data-columns")).toContain(
      "contact.phone"
    );

    unmount();
  });

  test("hides operation controls when catalog update permission is missing", async () => {
    mocks.hasProjectPermissionV2.mockImplementation(
      (_project?: unknown, permission?: string) =>
        permission !== "bb.databaseCatalogs.update"
    );

    const { container, render, unmount } = renderIntoContainer(
      createElement(DatabaseCatalogPanel, {
        database: makeDatabase(),
      })
    );

    render();
    await flush();

    const select = container.querySelector(
      "table select"
    ) as HTMLSelectElement | null;
    expect(select).not.toBeNull();
    expect(select?.disabled).toBe(true);
    expect(
      container.querySelector(
        'button[aria-label="settings.sensitive-data.remove-sensitive-column-tips"]'
      )
    ).toBeNull();

    unmount();
  });
});
