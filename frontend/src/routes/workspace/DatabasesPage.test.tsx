import { create } from "@bufbuild/protobuf";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { act, type ComponentProps, useEffect } from "react";
import { createRoot } from "react-dom/client";
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { TransferProjectSheet as RealTransferProjectSheet } from "@/components/database/TransferProjectSheet";
import { type BatchUpdateDatabasesRequest, type Database, DatabaseSchema$ } from "@/types/proto-es/v1/database_service_pb";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  routerPush: vi.fn(),
  routerReplace: vi.fn(),
  currentRoute: { query: {} as Record<string, string> },
  batchSyncDatabases: vi.fn(),
  batchUpdateDatabases: vi.fn(),
  pushNotification: vi.fn(),
  removeDatabaseMetadataCache: vi.fn(),
  useProductIntro: vi.fn(),
  hasWorkspacePermission: true,
  databaseTableRows: [] as unknown[],
  databaseTableLoading: false,
  databaseTableSelectedNames: [] as string[],
  batchOperationDatabases: [] as { name: string }[],
  scopeValues: {} as Record<string, string | undefined>,
  databasesByName: {} as Record<string, Database>,
  onSelectionChange: undefined as ((names: Set<string>) => void) | undefined,
}));

let DatabasesPage: typeof import("./DatabasesPage").DatabasesPage;

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("@/app/router", () => ({
  router: {
    currentRoute: {
      get value() {
        return mocks.currentRoute;
      },
    },
    push: mocks.routerPush,
    replace: mocks.routerReplace,
  },
  useCurrentRoute: () => mocks.currentRoute,
}));

vi.mock("@/components/AdvancedSearch", () => ({
  AdvancedSearch: () => <div data-testid="advanced-search" />,
  getValueFromScopes: (_params: unknown, id: string) => mocks.scopeValues[id],
}));

vi.mock("@/components/EditEnvironmentSheet", () => ({
  EditEnvironmentSheet: () => null,
}));

vi.mock("@/components/ProjectSelect", () => ({
  ProjectSelect: ({ value, disabled, onChange }: {
    value: string;
    disabled?: boolean;
    onChange: (name: string) => void;
  }) => (
    <select aria-label="Destination project" value={value} disabled={disabled} onChange={(event) => onChange(event.target.value)}>
      <option value="">Select project</option>
      <option value="projects/destination">Destination</option>
    </select>
  ),
}));

vi.mock("@/components/EngineIcon", () => ({
  EngineIcon: () => <span data-testid="engine-icon" />,
}));

vi.mock("@/components/EnvironmentLabel", () => ({
  EnvironmentLabel: () => <span data-testid="environment-label" />,
}));

vi.mock("@/components/PermissionGuard", () => ({
  PermissionGuard: ({ children }: { children: React.ReactNode }) => (
    <>{children}</>
  ),
}));

vi.mock("@/components/WorkspacePageLayout", () => ({
  WorkspacePageLayout: ({ children }: { children: React.ReactNode }) => (
    <div>{children}</div>
  ),
  WorkspacePageToolbar: ({ children }: { children: React.ReactNode }) => (
    <div>{children}</div>
  ),
}));

vi.mock("@/lib/productIntro", () => ({
  PREPARE_DATABASE_PRODUCT_INTRO: "prepare-database",
  PREPARE_DATABASE_TRANSFER_TIP: "transfer-databases-to-project",
  PRODUCT_INTRO_TIP_QUERY_KEY: "tip",
  useProductIntro: mocks.useProductIntro,
}));

vi.mock("@/components/database", () => ({
  CreateDatabaseSheet: ({ open }: { open: boolean }) => (
    <div data-testid="create-database-sheet" data-open={String(open)} />
  ),
  DatabaseBatchOperationsBar: ({
    databases,
    onTransferProject,
  }: {
    databases: { name: string }[];
    onTransferProject?: () => void;
  }) => {
    mocks.batchOperationDatabases = databases;
    return <button onClick={onTransferProject}>Transfer project</button>;
  },
  DatabaseTableView: ({ databases }: { databases: Database[] }) => (
    <ul aria-label="Reviewed databases">
      {databases.map((database) => <li key={database.name}>{database.name}</li>)}
    </ul>
  ),
  DatabaseTable: ({
    filter,
    emptyPlaceholder,
    selectionColumnIntroTarget,
    onSelectedNamesChange,
    onDatabasesChange,
    onLoadingChange,
    refreshToken,
  }: {
    filter?: { instance?: string };
    emptyPlaceholder?: React.ReactNode;
    selectionColumnIntroTarget?: string;
    onSelectedNamesChange?: (selectedNames: Set<string>) => void;
    onDatabasesChange?: (databases: unknown[]) => void;
    onLoadingChange?: (loading: boolean) => void;
    refreshToken?: number;
  }) => (
    <DatabaseTableMock
      filter={filter}
      emptyPlaceholder={emptyPlaceholder}
      selectionColumnIntroTarget={selectionColumnIntroTarget}
      onSelectedNamesChange={onSelectedNamesChange}
      onDatabasesChange={onDatabasesChange}
      onLoadingChange={onLoadingChange}
      refreshToken={refreshToken}
    />
  ),
  LabelEditorSheet: () => null,
  TransferProjectSheet: (props: ComponentProps<typeof RealTransferProjectSheet>) => (
    <div
      data-testid="transfer-project-sheet"
      data-initial-project={props.initialProjectName ?? ""}
      data-open={String(props.open)}
    >
      <RealTransferProjectSheet {...props} />
    </div>
  ),
}));

const DatabaseTableMock = ({
  filter,
  emptyPlaceholder,
  selectionColumnIntroTarget,
  onSelectedNamesChange,
  onDatabasesChange,
  onLoadingChange,
  refreshToken,
}: {
  filter?: { instance?: string };
  emptyPlaceholder?: React.ReactNode;
  selectionColumnIntroTarget?: string;
  onSelectedNamesChange?: (selectedNames: Set<string>) => void;
  onDatabasesChange?: (databases: unknown[]) => void;
  onLoadingChange?: (loading: boolean) => void;
  refreshToken?: number;
}) => {
  mocks.onSelectionChange = onSelectedNamesChange;
  useEffect(() => {
    onDatabasesChange?.(mocks.databaseTableRows);
  }, [onDatabasesChange]);
  useEffect(() => {
    onSelectedNamesChange?.(new Set(mocks.databaseTableSelectedNames));
  }, [onSelectedNamesChange]);
  useEffect(() => {
    onLoadingChange?.(mocks.databaseTableLoading);
  }, [onLoadingChange]);
  return (
    <div
      data-testid="database-table"
      data-instance-filter={filter?.instance ?? ""}
      data-selection-column-intro-target={selectionColumnIntroTarget ?? ""}
      data-refresh-token={refreshToken}
    >
      {emptyPlaceholder}
    </div>
  );
};

vi.mock("@/stores/app", () => {
  const appState = {
    get databasesByName() { return mocks.databasesByName; },
    environmentList: [],
    getDatabaseByName: (name: string) => mocks.databasesByName[name] ?? { name },
    removeDatabaseMetadataCache: mocks.removeDatabaseMetadataCache,
    serverInfo: { defaultProject: "projects/default" },
  };
  const useAppStore = (selector: (state: typeof appState) => unknown) =>
    selector(appState);
  useAppStore.getState = () => ({
    ...appState,
    batchSyncDatabases: mocks.batchSyncDatabases,
    batchUpdateDatabases: mocks.batchUpdateDatabases,
    fetchInstanceList: vi.fn(async () => ({ instances: [] })),
    fetchProjectList: vi.fn(async () => ({ projects: [] })),
    getIntroStateByKey: vi.fn(() => true),
    saveIntroStateByKey: vi.fn(),
  });
  return { useAppStore };
});

vi.mock("@/stores", () => ({
  pushNotification: mocks.pushNotification,
}));

vi.mock("@/utils", async () => {
  const actual = await vi.importActual<typeof import("@/utils")>("@/utils");
  return {
    ...actual,
    engineNameV1: () => "PostgreSQL",
    extractInstanceResourceName: (name: string) =>
      name.replace(/^instances\//, ""),
    extractProjectResourceName: (name: string) =>
      name.replace(/^projects\//, ""),
    getDefaultPagination: () => 1000,
    hasWorkspacePermissionV2: () => mocks.hasWorkspacePermission,
    supportedEngineV1List: () => [],
  };
});

beforeEach(async () => {
  vi.clearAllMocks();
  mocks.hasWorkspacePermission = true;
  mocks.currentRoute = { query: {} };
  mocks.databaseTableRows = [];
  mocks.databaseTableLoading = false;
  mocks.databaseTableSelectedNames = [];
  mocks.batchOperationDatabases = [];
  mocks.scopeValues = {};
  mocks.databasesByName = {};
  mocks.onSelectionChange = undefined;
  mocks.batchUpdateDatabases.mockReset().mockResolvedValue(undefined);
  ({ DatabasesPage } = await import("./DatabasesPage"));
});

afterEach(cleanup);

describe("DatabasesPage", () => {
  const first = create(DatabaseSchema$, {
    name: "instances/shared/databases/first",
    project: "projects/source",
  });
  const second = create(DatabaseSchema$, {
    name: "instances/shared/databases/second",
    project: "projects/source",
  });

  const firstTransfer = [
    { name: first.name, project: "projects/destination", paths: ["project"] },
  ];

  const submittedTransfers = () =>
    mocks.batchUpdateDatabases.mock.calls.map(([request]) =>
      (request as BatchUpdateDatabasesRequest).requests.map(
        ({ database, updateMask }) => ({
          name: database?.name,
          project: database?.project,
          paths: updateMask?.paths,
        })
      )
    );

  async function openTransfer() {
    mocks.databasesByName = { [first.name]: first, [second.name]: second };
    mocks.databaseTableSelectedNames = [first.name];
    mocks.currentRoute.query.targetProject = "projects/destination";
    render(<MemoryRouter><DatabasesPage /></MemoryRouter>);
    fireEvent.click(screen.getByRole("button", { name: "Transfer project" }));
    await screen.findByRole("dialog", { name: "database.transfer-project" });
    return screen.getByRole("button", { name: "common.transfer" });
  }

  test("transfers the reviewed snapshot when the live selection changes", async () => {
    const transfer = await openTransfer();
    act(() => mocks.onSelectionChange?.(new Set([second.name])));
    expect(mocks.batchOperationDatabases).toEqual([second]);
    expect(screen.getByRole("list", { name: "Reviewed databases" })).toHaveTextContent(first.name);
    expect(screen.getByRole("list", { name: "Reviewed databases" })).not.toHaveTextContent(second.name);

    fireEvent.click(transfer);

    await waitFor(() => expect(submittedTransfers()).toEqual([firstTransfer]));
    expect(screen.getByTestId("transfer-project-sheet")).toHaveAttribute("data-open", "false");
  });

  test("keeps a rejected review open and retries the same targets", async () => {
    mocks.batchUpdateDatabases.mockRejectedValueOnce(new Error("transfer failed"));
    const transfer = await openTransfer();
    fireEvent.click(transfer);

    expect(await screen.findByText("transfer failed")).toBeVisible();
    expect(screen.getByTestId("transfer-project-sheet")).toHaveAttribute("data-open", "true");
    expect(screen.getByTestId("database-table")).toHaveAttribute("data-refresh-token", "0");
    expect(mocks.batchOperationDatabases).toEqual([first]);
    expect(mocks.pushNotification).not.toHaveBeenCalledWith(expect.objectContaining({ style: "SUCCESS" }));
    expect(transfer).toBeEnabled();

    act(() => mocks.onSelectionChange?.(new Set([second.name])));
    fireEvent.click(transfer);

    await waitFor(() => expect(screen.getByTestId("transfer-project-sheet")).toHaveAttribute("data-open", "false"));
    expect(submittedTransfers()).toEqual([firstTransfer, firstTransfer]);
    expect(screen.getByTestId("database-table")).toHaveAttribute("data-refresh-token", "1");
    expect(mocks.pushNotification.mock.calls.filter(([notification]) => notification.style === "SUCCESS")).toHaveLength(1);
  });

  test("awaits transfer success before refreshing or closing the review", async () => {
    let finish!: () => void;
    mocks.batchUpdateDatabases.mockImplementationOnce(() => new Promise<void>((resolve) => { finish = resolve; }));
    const transfer = await openTransfer();
    act(() => { transfer.click(); transfer.click(); });

    expect(mocks.batchUpdateDatabases).toHaveBeenCalledOnce();
    expect(transfer).toBeDisabled();
    expect(screen.getByRole("button", { name: "common.cancel" })).toBeDisabled();
    expect(screen.getByTestId("database-table")).toHaveAttribute("data-refresh-token", "0");
    expect(screen.getByTestId("transfer-project-sheet")).toHaveAttribute("data-open", "true");
    expect(mocks.pushNotification).not.toHaveBeenCalled();

    await act(async () => finish());

    expect(screen.getByTestId("transfer-project-sheet")).toHaveAttribute("data-open", "false");
    expect(screen.getByTestId("database-table")).toHaveAttribute("data-refresh-token", "1");
    expect(mocks.pushNotification).toHaveBeenCalledWith(expect.objectContaining({ style: "SUCCESS" }));
  });

  test("carries the Project Home transfer target into the transfer sheet", async () => {
    mocks.currentRoute = {
      query: { targetProject: "projects/orders" },
    };
    const container = document.createElement("div");
    const root = createRoot(container);

    await act(async () => {
      root.render(
        <MemoryRouter>
          <DatabasesPage />
        </MemoryRouter>
      );
      await Promise.resolve();
    });

    expect(
      container
        .querySelector("[data-testid='transfer-project-sheet']")
        ?.getAttribute("data-initial-project")
    ).toBe("projects/orders");

    act(() => root.unmount());
  });

  test("passes selected project-instance databases to batch operations", async () => {
    const databaseName =
      "projects/app/instances/bound/databases/project-database";
    mocks.databaseTableSelectedNames = [databaseName];
    const container = document.createElement("div");
    const root = createRoot(container);

    await act(async () => {
      root.render(
        <MemoryRouter>
          <DatabasesPage />
        </MemoryRouter>
      );
      await Promise.resolve();
    });

    expect(mocks.batchOperationDatabases).toEqual([{ name: databaseName }]);

    act(() => {
      root.unmount();
    });
  });

  test("preserves a canonical project-instance filter", async () => {
    mocks.scopeValues.instance = "projects/app/instances/prod";
    const container = document.createElement("div");
    const root = createRoot(container);

    await act(async () => {
      root.render(
        <MemoryRouter>
          <DatabasesPage />
        </MemoryRouter>
      );
      await Promise.resolve();
    });

    expect(
      container
        .querySelector("[data-testid='database-table']")
        ?.getAttribute("data-instance-filter")
    ).toBe("projects/app/instances/prod");

    act(() => {
      root.unmount();
    });
  });

  test("offers Clear filters for a search and returns to the default scope",async()=>{
    render(<MemoryRouter initialEntries={["/?q=missing"]}><DatabasesPage/></MemoryRouter>);
    expect(screen.getByRole("status")).toHaveTextContent("list.no-matches");
    fireEvent.click(screen.getByRole("button",{name:"common.clear-filters"}));
    expect(screen.getByRole("status")).toHaveTextContent("db.instance-no-databases-title");
    expect(screen.queryByRole("button",{name:"common.clear-filters"})).toBeNull();
  });

  test("does not pass an action as the empty table placeholder", async () => {
    const container = document.createElement("div");
    const root = createRoot(container);

    await act(async () => {
      root.render(
        <MemoryRouter>
          <DatabasesPage />
        </MemoryRouter>
      );
      await Promise.resolve();
    });

    expect(container.querySelector("[role=status]")?.textContent).toBe("db.instance-no-databases-title");
    expect(
      container.querySelector("[data-testid='database-table'] button")
    ).toBeNull();
    expect(
      container
        .querySelector("[data-testid='create-database-sheet']")
        ?.getAttribute("data-open")
    ).toBe("false");
    expect(mocks.useProductIntro).toHaveBeenCalledWith({
      id: "prepare-database",
      title: "workspace-setup-guide.intro.database-title",
      description: "workspace-setup-guide.intro.database-description",
    });

    act(() => {
      root.unmount();
    });
  });

  test("opens the create database sheet from the toolbar action", async () => {
    const container = document.createElement("div");
    const root = createRoot(container);

    await act(async () => {
      root.render(
        <MemoryRouter>
          <DatabasesPage />
        </MemoryRouter>
      );
      await Promise.resolve();
    });

    const createButton = Array.from(container.querySelectorAll("button")).find(
      (button) => button.textContent?.includes("database.create-database")
    ) as HTMLButtonElement;
    expect(createButton).toBeTruthy();
    expect(createButton.getAttribute("data-product-intro-target")).toBe(
      "prepare-database"
    );

    await act(async () => {
      createButton.click();
      await Promise.resolve();
    });

    expect(mocks.routerPush).not.toHaveBeenCalled();
    expect(
      container
        .querySelector("[data-testid='create-database-sheet']")
        ?.getAttribute("data-open")
    ).toBe("true");

    act(() => {
      root.unmount();
    });
  });

  test("shows a transfer tip from the prepare database query", async () => {
    mocks.currentRoute = {
      query: {
        intro: "prepare-database",
        tip: "transfer-databases-to-project",
      },
    };
    mocks.databaseTableRows = [{ name: "instances/i/databases/db" }];
    const container = document.createElement("div");
    const root = createRoot(container);

    await act(async () => {
      root.render(
        <MemoryRouter>
          <DatabasesPage />
        </MemoryRouter>
      );
      await Promise.resolve();
    });

    expect(container.textContent).toContain(
      "workspace-setup-guide.prepare-database-tip"
    );
    const alert = container.querySelector("[role='note']");
    expect(alert).toHaveClass("w-full");
    expect(alert).not.toHaveClass("mx-4");
    expect(alert?.hasAttribute("data-product-intro-target")).toBe(false);
    expect(
      container
        .querySelector("[data-testid='database-table']")
        ?.getAttribute("data-selection-column-intro-target")
    ).toBe("prepare-database");
    expect(mocks.useProductIntro).toHaveBeenCalledWith({
      id: "prepare-database",
      title: "workspace-setup-guide.intro.transfer-title",
      description: "workspace-setup-guide.intro.transfer-description",
    });
    expect(
      Array.from(container.querySelectorAll("button"))
        .find((button) =>
          button.textContent?.includes("database.create-database")
        )
        ?.hasAttribute("data-product-intro-target")
    ).toBe(false);

    act(() => {
      root.unmount();
    });
  });

  test("waits for the table to load before highlighting the transfer selection column", async () => {
    mocks.currentRoute = {
      query: {
        intro: "prepare-database",
        tip: "transfer-databases-to-project",
      },
    };
    mocks.databaseTableLoading = true;
    mocks.databaseTableRows = [{ name: "instances/i/databases/db" }];
    const container = document.createElement("div");
    const root = createRoot(container);

    await act(async () => {
      root.render(
        <MemoryRouter>
          <DatabasesPage />
        </MemoryRouter>
      );
      await Promise.resolve();
    });

    expect(mocks.useProductIntro).toHaveBeenCalledWith(
      expect.objectContaining({
        id: "prepare-database",
        disabled: true,
      })
    );
    expect(
      container
        .querySelector("[data-testid='database-table']")
        ?.getAttribute("data-selection-column-intro-target")
    ).toBe("");
    expect(
      Array.from(container.querySelectorAll("button"))
        .find((button) =>
          button.textContent?.includes("database.create-database")
        )
        ?.hasAttribute("data-product-intro-target")
    ).toBe(false);

    act(() => {
      root.unmount();
    });
  });

  test("falls back to highlighting create database after transfer context loads with no rows", async () => {
    mocks.currentRoute = {
      query: {
        intro: "prepare-database",
        tip: "transfer-databases-to-project",
      },
    };
    mocks.databaseTableRows = [];
    const container = document.createElement("div");
    const root = createRoot(container);

    await act(async () => {
      root.render(
        <MemoryRouter>
          <DatabasesPage />
        </MemoryRouter>
      );
      await Promise.resolve();
    });

    expect(container.textContent).not.toContain(
      "workspace-setup-guide.prepare-database-tip"
    );
    expect(
      container
        .querySelector("[data-testid='database-table']")
        ?.getAttribute("data-selection-column-intro-target")
    ).toBe("");
    expect(
      Array.from(container.querySelectorAll("button"))
        .find((button) =>
          button.textContent?.includes("database.create-database")
        )
        ?.getAttribute("data-product-intro-target")
    ).toBe("prepare-database");

    act(() => {
      root.unmount();
    });
  });
});
