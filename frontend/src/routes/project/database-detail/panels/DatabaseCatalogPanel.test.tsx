import type { InputHTMLAttributes, ReactNode } from "react";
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
import type { DatabaseCatalog } from "@/types/proto-es/v1/database_catalog_service_pb";
import { ObjectSchema_Type } from "@/types/proto-es/v1/database_catalog_service_pb";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import { Setting_SettingName } from "@/types/proto-es/v1/setting_service_pb";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const makeColumn = (
  overrides: Partial<{
    name: string;
    semanticType: string;
    classification: string;
  }> = {}
) => ({
  name: overrides.name ?? "email",
  semanticType: overrides.semanticType ?? "EMAIL",
  classification: overrides.classification ?? "PII",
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
          },
          {
            name: "profile",
            kind: {
              case: "objectSchema",
              value: makeObjectSchema(),
            },
          },
        ],
      },
    ],
  }) as DatabaseCatalog;

const makeSimpleCatalog = (): DatabaseCatalog =>
  ({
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
    getProjectClassification: vi.fn(() => ({
      id: "classification-config",
      classification: {
        PII: {
          id: "PII",
          title: "PII",
        },
        CONFIDENTIAL: {
          id: "CONFIDENTIAL",
          title: "Confidential",
        },
      },
    })),
    getSettingByName: vi.fn(() => ({
      value: {
        value: {
          case: "semanticType",
          value: {
            types: [
              {
                id: "EMAIL",
                title: "Email",
              },
              {
                id: "PHONE",
                title: "Phone",
              },
            ],
          },
        },
      },
    })),
    pushNotification: vi.fn(),
    getDatabaseProject: vi.fn((database: { project: string }) => ({
      name: database.project,
      dataClassificationConfigId: "classification-config",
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

vi.mock("@/lib/column-data-table/utils", () => ({
  updateColumnCatalog: mocks.updateColumnCatalog,
}));

vi.mock("@/stores/app", () => {
  const getState = () => ({
    updateDatabaseCatalog: mocks.updateDatabaseCatalog,
    getOrFetchPolicyByParentAndType: mocks.getOrFetchPolicyByParentAndType,
    upsertPolicy: mocks.upsertPolicy,
    getOrFetchSettingByName: mocks.getOrFetchSettingByName,
    getSettingByName: mocks.getSettingByName,
    getProjectClassification: mocks.getProjectClassification,
    hasInstanceFeature: () => mocks.featureToRef().value,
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
  extractDatabaseResourceName: (name: string) => ({ instanceName: name.split("/")[1], databaseName: name.split("/")[3] }),
  autoDatabaseRoute: mocks.autoDatabaseRoute,
  getDatabaseProject: mocks.getDatabaseProject,
  getInstanceResource: mocks.getInstanceResource,
  hasProjectPermissionV2: mocks.hasProjectPermissionV2,
  hasWorkspacePermissionV2: () => false,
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

vi.mock("@/components/ui/confirmation-popover", () => ({
  ConfirmationPopover: ({ open, title, description, confirmLabel, onConfirm, onOpenChange, anchor }: { open: boolean; title: ReactNode; description: ReactNode; confirmLabel: string; onConfirm: () => Promise<unknown>; onOpenChange: (open: boolean) => void; anchor: HTMLElement | null }) => {
    const [error, setError] = useState("");
    return open ? <div role="dialog" data-anchor-tag={anchor?.tagName}><h2>{title}</h2><p>{description}</p>{error}<button onClick={() => onOpenChange(false)}>Cancel removal</button><button onClick={async () => { try { await onConfirm(); } catch (failure) { setError(String(failure)); } }}>{confirmLabel}</button></div> : null;
  },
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
  mocks.getProjectClassification.mockReset();
  mocks.getProjectClassification.mockReturnValue({
    id: "classification-config",
    classification: {
      PII: {
        id: "PII",
        title: "PII",
      },
      CONFIDENTIAL: {
        id: "CONFIDENTIAL",
        title: "Confidential",
      },
    },
  });
  mocks.getSettingByName.mockReset();
  mocks.getSettingByName.mockReturnValue({
    value: {
      value: {
        case: "semanticType",
        value: {
          types: [
            {
              id: "EMAIL",
              title: "Email",
            },
            {
              id: "PHONE",
              title: "Phone",
            },
          ],
        },
      },
    },
  });
  mocks.pushNotification.mockReset();
  mocks.getDatabaseProject.mockReset();
  mocks.getDatabaseProject.mockImplementation(
    (database: { project: string }) => ({
      name: database.project,
      dataClassificationConfigId: "classification-config",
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
    mocks.getSettingByName.mockReturnValue({
      value: {
        value: {
          case: "semanticType",
          value: { types: [] },
        },
      },
    });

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
    expect(selects).toHaveLength(4);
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
    const semanticOptions = Array.from(selects[3]?.options ?? []).map(
      (option) => option.value
    );
    expect(semanticOptions).toEqual(
      expect.arrayContaining(["bb.email", "bb.sensitive"])
    );
    expect(semanticOptions).not.toContain("bb.default");
    expect(semanticOptions).not.toContain("bb.default-partial");
    await changeSelect(selects[3] as HTMLSelectElement, "bb.email");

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
      columnCatalog: {
        semanticType: "bb.email",
      },
      notification: "common.updated",
    });

    unmount();
  });

  test("offers built-in semantic types in the sensitive-column table", async () => {
    const catalog = makeSimpleCatalog();
    const table = catalog.schemas[0]?.tables[0];
    if (!table || table.kind.case !== "columns") {
      throw new Error("expected a column-backed table catalog");
    }
    table.kind.value.columns[0]!.semanticType = "bb.default";
    mocks.useDatabaseCatalog.mockReturnValue(catalog);
    mocks.getSettingByName.mockReturnValue({
      value: {
        value: {
          case: "semanticType",
          value: { types: [] },
        },
      },
    });

    const { container, render, unmount } = renderIntoContainer(
      createElement(DatabaseCatalogPanel, {
        database: makeDatabase(),
      })
    );

    render();
    await flush();

    const semanticTypeSelect = container.querySelector("select");
    expect(
      Array.from(semanticTypeSelect?.options ?? []).map(
        (option) => option.value
      )
    ).toEqual([
      "__EMPTY__",
      "bb.email",
      "bb.phone",
      "bb.person_name",
      "bb.address",
      "bb.birth_date",
      "bb.national_id",
      "bb.credit_card",
      "bb.bank_account",
      "bb.ip_address",
      "bb.secret",
      "bb.sensitive",
      "bb.default",
    ]);
    expect(
      container.querySelector('[data-testid="select-value"]')?.textContent
    ).not.toBe("common.empty");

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
      "settings.sensitive-data.grant-access"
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
        "settings.sensitive-data.grant-access"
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
        "settings.sensitive-data.grant-access"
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

  test("catalog removal preserves the established whole-entry cleanup for broad matching exemptions", async () => {
    const broad = { members: ["user:owner@example.com"], condition: { expression: "" } };
    const unrelated = { members: ["user:other@example.com"], condition: { expression: 'resource.database_name == "unrelated"' } };
    mocks.getOrFetchPolicyByParentAndType.mockResolvedValue({ policy: { case: "maskingExemptionPolicy", value: { exemptions: [broad, unrelated] } } });
    const { container, render, unmount } = renderIntoContainer(createElement(DatabaseCatalogPanel, { database: makeDatabase() }));
    render();
    await flush();
    click(container.querySelector('button[aria-label="settings.sensitive-data.remove-sensitive-column-tips"]') as HTMLElement);
    await flush();
    click(getButton(container, "common.delete") as HTMLElement);
    await flush();
    expect(mocks.upsertPolicy).toHaveBeenCalledOnce();
    const remaining = mocks.upsertPolicy.mock.calls[0][0].policy.policy.value.exemptions;
    expect(remaining).toHaveLength(1);
    expect(remaining[0]).toMatchObject(unrelated);
    unmount();
  });

  test("retries only exemption cleanup after the catalog write has already succeeded", async () => {
    mocks.getOrFetchPolicyByParentAndType.mockResolvedValue({ policy: { case: "maskingExemptionPolicy", value: { exemptions: [] } } });
    mocks.upsertPolicy.mockRejectedValueOnce(new Error("Cleanup failed")).mockResolvedValue(undefined);
    const { container, render, unmount } = renderIntoContainer(createElement(DatabaseCatalogPanel, { database: makeDatabase() }));
    render(); await flush();
    click(container.querySelector('button[aria-label="settings.sensitive-data.remove-sensitive-column-tips"]') as HTMLElement);
    await flush();
    click(getButton(container, "common.delete") as HTMLElement);
    await flush();
    expect(container.textContent).toContain("Cleanup failed");
    expect(container.querySelector('[role="dialog"]')?.getAttribute("data-anchor-tag")).toBe("INPUT");
    mocks.useDatabaseCatalog.mockReturnValue({ schemas: [] } as unknown as DatabaseCatalog);
    click(getButton(container, "Cancel removal") as HTMLElement);
    await flush();
    expect(container.querySelector('[role="dialog"]')).toBeNull();
    expect(container.textContent).toContain("settings.sensitive-data.catalog-cleanup-pending");
    const retry = getButton(container, "common.retry") as HTMLElement;
    expect(retry.closest('[data-slot="alert-footer"]')).not.toBeNull();
    expect(retry.closest('[data-slot="alert-actions"]')?.classList.contains("flex-wrap")).toBe(true);
    expect(retry.classList.contains("min-h-7")).toBe(true);
    expect(retry.classList.contains("whitespace-normal")).toBe(true);
    expect(retry.classList.contains("text-xs")).toBe(true);
    expect(retry.classList.contains("border-control-border")).toBe(true);
    click(retry);
    await flush();
    expect(container.querySelector('[role="dialog"]')?.getAttribute("data-anchor-tag")).toBe("INPUT");
    click(getButton(container, "common.retry") as HTMLElement);
    await flush();
    expect(mocks.updateDatabaseCatalog).toHaveBeenCalledOnce();
    expect(mocks.updateDatabaseCatalog).toHaveBeenCalledWith(expect.anything(), { byCaller: true });
    expect(mocks.upsertPolicy).toHaveBeenCalledWith(expect.anything(), { byCaller: true });
    expect(mocks.upsertPolicy).toHaveBeenCalledTimes(2);
    unmount();
  });

  test("updates semantic type and classification independently", async () => {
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
      Setting_SettingName.SEMANTIC_TYPES,
      true
    );
    expect(getOrFetchSettingByName).toHaveBeenCalledWith(
      Setting_SettingName.DATA_CLASSIFICATION,
      true
    );

    const selects = Array.from(container.querySelectorAll("select"));
    expect(selects).toHaveLength(2);

    await changeSelect(selects[0] as HTMLSelectElement, "");
    expect(updateDatabaseCatalog).toHaveBeenCalledTimes(1);
    const table = catalog.schemas[0]?.tables[0];
    expect(table?.kind.case).toBe("columns");
    if (!table || table.kind.case !== "columns") {
      throw new Error("expected a column-backed table catalog");
    }
    expect(table.kind.value.columns[0]?.semanticType).toBe("");
    expect(table.kind.value.columns[0]?.classification).toBe("PII");

    await changeSelect(selects[1] as HTMLSelectElement, "");
    expect(updateDatabaseCatalog).toHaveBeenCalledTimes(2);
    expect(table.kind.value.columns[0]?.classification).toBe("");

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
        "settings.sensitive-data.grant-access"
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
      "select"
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

  test("only emits rows for sensitive columns and omits untagged tables", async () => {
    mocks.useDatabaseCatalog.mockReturnValue({
      schemas: [
        {
          name: "public",
          tables: [
            {
              name: "book",
              kind: {
                case: "columns",
                value: {
                  columns: [makeColumn({ name: "email", classification: "" })],
                },
              },
            },
            {
              name: "untagged_table",
              kind: {
                case: "columns",
                value: {
                  columns: [],
                },
              },
            },
          ],
        },
      ],
    } as DatabaseCatalog);

    const { container, render, unmount } = renderIntoContainer(
      createElement(DatabaseCatalogPanel, {
        database: makeDatabase(),
      })
    );

    render();
    await flush();

    const bodyRows = Array.from(container.querySelectorAll("tbody tr"));
    expect(bodyRows).toHaveLength(1);
    expect(bodyRows[0]?.textContent).toContain("public.book");
    expect(bodyRows[0]?.textContent).toContain("email");
    expect(container.textContent).not.toContain("untagged_table");

    unmount();
  });
});
