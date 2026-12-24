import { Code, ConnectError } from "@connectrpc/connect";
import { within } from "@testing-library/react";
import { act, type ReactElement, useState } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";
import type { DatabaseResource } from "@/types";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  fetchDatabases: vi.fn(),
  fetchInstanceList: vi.fn(),
  getOrFetchDatabaseMetadata: vi.fn(),
  canListWorkspaceDatabases: false,
  canListProjectDatabases: true,
  instanceStore: undefined as
    | { fetchInstanceList: ReturnType<typeof vi.fn> }
    | undefined,
  environmentStore: {
    environmentList: [],
  },
  extractDatabaseResourceName: vi.fn((name: string) => {
    const parts = name.split("/");
    return {
      instance: parts[1] ?? "",
      instanceName: parts[1] ?? "",
      database: name,
      databaseName: parts[3] ?? name,
    };
  }),
  extractInstanceResourceName: vi.fn((name: string) => {
    const parts = name.split("/");
    return parts[1] ?? name;
  }),
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({
    t: (key: string, options?: { count?: number }) =>
      options?.count === undefined ? key : key,
  }),
}));

vi.mock("@/lib/i18n", () => ({
  default: {
    t: (key: string) => key,
  },
}));

vi.mock("@/components/AdvancedSearch", () => ({
  getValueFromScopes: (
    params: { scopes: { id: string; value: string }[] },
    id: string
  ) => params.scopes.find((scope) => scope.id === id)?.value ?? "",
  AdvancedSearch: ({
    params,
    onParamsChange,
    scopeOptions,
  }: {
    params: { query: string; scopes: { id: string; value: string }[] };
    onParamsChange: (params: {
      query: string;
      scopes: { id: string; value: string }[];
    }) => void;
    scopeOptions: {
      id: string;
      onSearch?: (keyword: string) => Promise<unknown>;
    }[];
  }) => (
    <>
      <button
        type="button"
        onClick={() =>
          onParamsChange({
            query: "salary",
            scopes: [{ id: "table", value: "employee" }],
          })
        }
      >
        <span>advanced-search:{params.query}</span>
      </button>
      <button
        type="button"
        data-testid="search-instances"
        onClick={() => {
          void scopeOptions.find((option) => option.id === "instance")?.onSearch?.("");
        }}
      >
        search instances
      </button>
    </>
  ),
}));

vi.mock("@/types/v1/project", () => ({
  isDefaultProject: (name: string) => name === "projects/default",
}));

vi.mock("@/stores/app", () => {
  const appState = () => ({
    getOrFetchDatabaseMetadata: mocks.getOrFetchDatabaseMetadata,
    fetchInstanceList: mocks.fetchInstanceList,
    fetchDatabases: mocks.fetchDatabases,
    environmentList: mocks.environmentStore.environmentList,
    projectsByName: {
      "projects/project": { name: "projects/project" },
      "projects/default": { name: "projects/default" },
    },
    hasProjectPermission: () =>
      mocks.canListWorkspaceDatabases || mocks.canListProjectDatabases,
    hasWorkspacePermission: () => mocks.canListWorkspaceDatabases,
  });
  return {
    useAppStore: Object.assign(
      (selector: (state: unknown) => unknown) => selector(appState()),
      { getState: appState }
    ),
  };
});

vi.mock("@/components/EnvironmentLabel", () => ({
  EnvironmentLabel: ({ environmentName }: { environmentName: string }) => (
    <span>{environmentName}</span>
  ),
}));

vi.mock("@/components/DatabaseTargetDisplay", () => ({
  DatabaseTargetDisplay: ({
    database,
    keyword,
    target,
  }: {
    database?: { name: string };
    keyword?: string;
    target?: string;
  }) => {
    const name = database?.name ?? target ?? "";
    return (
      <span data-keyword={keyword}>
        {name.split("/databases/").at(-1) ?? name}
      </span>
    );
  },
}));

vi.mock("@/utils", () => ({
  engineNameV1: (engine: number) => `engine-${engine}`,
  extractDatabaseResourceName: mocks.extractDatabaseResourceName,
  extractInstanceResourceName: mocks.extractInstanceResourceName,
  getDefaultPagination: () => 100,
  hasWorkspacePermissionV2: () => true,
  hasProjectPermissionV2: () => true,
  supportedEngineV1List: () => [],
}));

let DatabaseResourceSelector: typeof import("./DatabaseResourceSelector").DatabaseResourceSelector;

const databaseName = "instances/prod/databases/hr";
const metadata = {
  schemas: [
    {
      name: "public",
      tables: [
        {
          name: "employee",
          columns: [{ name: "id" }, { name: "salary" }],
        },
      ],
    },
  ],
};
const schemaLessMetadata = {
  schemas: [
    {
      name: "",
      tables: [
        {
          name: "employee",
          columns: [{ name: "salary" }],
        },
      ],
    },
  ],
};

function Harness({
  includeColumns,
  initialValue = [],
  onValueChange,
  readonly,
  projectName = "projects/project",
}: {
  includeColumns?: boolean;
  initialValue?: DatabaseResource[];
  onValueChange?: (value: DatabaseResource[]) => void;
  readonly?: boolean;
  projectName?: string;
}) {
  const [value, setValue] = useState<DatabaseResource[]>(initialValue);

  return (
    <DatabaseResourceSelector
      projectName={projectName}
      value={value}
      includeColumns={includeColumns}
      readonly={readonly}
      onChange={(next) => {
        setValue(next);
        onValueChange?.(next);
      }}
    />
  );
}

const renderIntoContainer = (element: ReactElement) => {
  const container = document.createElement("div");
  const root = createRoot(container);
  document.body.appendChild(container);
  act(() => {
    root.render(element);
  });
  return {
    container,
    rerender: (element: ReactElement) => {
      act(() => {
        root.render(element);
      });
    },
    unmount: () => {
      act(() => {
        root.unmount();
      });
      container.remove();
    },
  };
};

const flushPromises = async () => {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
    await new Promise((resolve) => setTimeout(resolve, 0));
  });
};

const rowForText = (container: HTMLElement, text: string): HTMLElement => {
  const matches = Array.from(container.querySelectorAll("span")).filter(
    (node) => node.textContent === text
  );
  const match = matches[0];
  if (!match) {
    throw new Error(`row text not found: ${text}`);
  }
  const row = match.closest("label")?.parentElement ?? match.parentElement;
  if (!row) {
    throw new Error(`row not found: ${text}`);
  }
  return row;
};

const clickFirstButtonInRow = (container: HTMLElement, text: string) => {
  const row = rowForText(container, text);
  const button =
    row instanceof HTMLButtonElement ? row : row.querySelector("button");
  if (!button) {
    throw new Error(`button not found: ${text}`);
  }
  act(() => {
    button.dispatchEvent(new MouseEvent("click", { bubbles: true }));
  });
};

const clickCheckboxInRow = (container: HTMLElement, text: string) => {
  const row = rowForText(container, text);
  const checkbox = row.querySelector('[role="checkbox"]');
  if (!checkbox) {
    throw new Error(`checkbox not found: ${text}`);
  }
  act(() => {
    checkbox.dispatchEvent(new MouseEvent("click", { bubbles: true }));
  });
};

const expandDatabase = async (container: HTMLElement) => {
  await waitForText(container, "hr");
  clickFirstButtonInRow(container, "hr");
  await flushPromises();
};

const waitForText = async (container: HTMLElement, text: string) => {
  await vi.waitFor(async () => {
    await flushPromises();
    expect(container.textContent).toContain(text);
  });
};

beforeEach(async () => {
  vi.clearAllMocks();
  mocks.canListWorkspaceDatabases = false;
  mocks.canListProjectDatabases = true;
  mocks.fetchDatabases.mockResolvedValue({
    databases: [
      {
        name: databaseName,
        environment: "environments/prod",
        effectiveEnvironment: "environments/prod",
        instanceResource: { title: "Prod" },
      },
    ],
    nextPageToken: "",
  });
  mocks.fetchInstanceList.mockResolvedValue({
    instances: [],
    nextPageToken: "",
  });
  mocks.getOrFetchDatabaseMetadata.mockResolvedValue(metadata);
  ({ DatabaseResourceSelector } = await import("./DatabaseResourceSelector"));
});

describe("DatabaseResourceSelector", () => {
  test("does not list databases without permission and preserves selected resources", async () => {
    mocks.canListProjectDatabases = false;
    const { container, unmount } = renderIntoContainer(
      <Harness initialValue={[{ databaseFullName: databaseName }]} />
    );
    await flushPromises();

    expect(mocks.fetchDatabases).not.toHaveBeenCalled();
    expect(container.textContent).toContain("hr");
    unmount();
  });

  test.each(["project", "workspace"])(
    "lists databases silently with a %s permission grant",
    async (scope) => {
      mocks.canListProjectDatabases = scope === "project";
      mocks.canListWorkspaceDatabases = scope === "workspace";
      const { container, unmount } = renderIntoContainer(<Harness />);
      await flushPromises();

      expect(mocks.fetchDatabases).toHaveBeenCalledWith(
        expect.objectContaining({ parent: "projects/project", silent: true })
      );
      expect(container.textContent).toContain("hr");
      unmount();
    }
  );

  test("does not list databases before the project is known", async () => {
    const { unmount } = renderIntoContainer(
      <Harness projectName="projects/unknown" />
    );
    await flushPromises();

    expect(mocks.fetchDatabases).not.toHaveBeenCalled();
    unmount();
  });

  test("allows a workspace grant before the project is cached", async () => {
    mocks.canListWorkspaceDatabases = true;
    const { unmount } = renderIntoContainer(
      <Harness projectName="projects/unknown" />
    );
    await flushPromises();

    expect(mocks.fetchDatabases).toHaveBeenCalledWith(
      expect.objectContaining({ parent: "projects/unknown", silent: true })
    );
    unmount();
  });

  test("starts discovery when permission becomes available", async () => {
    mocks.canListProjectDatabases = false;
    const { container, rerender, unmount } = renderIntoContainer(<Harness />);
    await flushPromises();
    expect(mocks.fetchDatabases).not.toHaveBeenCalled();

    mocks.canListProjectDatabases = true;
    rerender(<Harness />);
    await flushPromises();

    expect(mocks.fetchDatabases).toHaveBeenCalledTimes(1);
    expect(container.textContent).toContain("hr");
    unmount();
  });

  test("clears discovered databases and pagination when permission is lost", async () => {
    mocks.fetchDatabases.mockResolvedValue({
      databases: [{ name: "instances/prod/databases/db1" }],
      nextPageToken: "page-2",
    });
    const { container, rerender, unmount } = renderIntoContainer(<Harness />);
    await flushPromises();
    expect(container.textContent).toContain("db1");
    const loadMore = Array.from(container.querySelectorAll("button")).find(
      (button) => button.textContent?.includes("load-more")
    );
    expect(loadMore).toBeTruthy();

    mocks.canListProjectDatabases = false;
    rerender(<Harness />);
    await flushPromises();

    expect(container.textContent).not.toContain("db1");
    expect(container.textContent).not.toContain("load-more");
    expect(mocks.fetchDatabases).toHaveBeenCalledTimes(1);
    unmount();
  });

  test.each(["first page", "next page"])(
    "discards a pending %s when permission is lost",
    async (page) => {
      let resolvePage: (value: unknown) => void = () => {};
      mocks.fetchDatabases.mockReset();
      if (page === "next page") {
        mocks.fetchDatabases.mockResolvedValueOnce({
          databases: [{ name: "instances/prod/databases/db1" }],
          nextPageToken: "page-2",
        });
      }
      mocks.fetchDatabases.mockImplementationOnce(
        () => new Promise((resolve) => { resolvePage = resolve; })
      );
      const { container, rerender, unmount } = renderIntoContainer(<Harness />);
      await flushPromises();
      if (page === "next page") {
        const loadMore = Array.from(container.querySelectorAll("button")).find(
          (button) => button.textContent?.includes("load-more")
        );
        act(() => { loadMore?.click(); });
        await flushPromises();
      }

      mocks.canListProjectDatabases = false;
      rerender(<Harness />);
      await flushPromises();
      resolvePage({
        databases: [{ name: "instances/prod/databases/stale" }],
        nextPageToken: "stale-page",
      });
      await flushPromises();

      expect(container.textContent).not.toContain("stale");
      expect(container.textContent).not.toContain("db1");
      expect(container.textContent).not.toContain("load-more");
      unmount();
    }
  );

  test.each([
    ["unavailable", new ConnectError("unavailable", Code.Unavailable)],
    ["network", new TypeError("Failed to fetch")],
  ])("shows a first-page %s error and retries discovery", async (_kind, error) => {
    mocks.fetchDatabases.mockRejectedValueOnce(error);
    const { container, unmount } = renderIntoContainer(<Harness />);
    await flushPromises();

    expect(within(container).getByRole("alert")).toHaveTextContent(
      "database-group.load-database-failed"
    );
    const refresh = within(container).getByRole("button", {
      name: "common.refresh",
    });
    expect(refresh).toHaveClass(
      "border-control-border", "min-h-7", "whitespace-normal"
    );
    expect(refresh.closest('[data-slot="alert-actions"]')).toHaveClass(
      "gap-2", "mt-3"
    );
    expect(refresh.closest('[data-slot="alert-footer"]')).not.toBeNull();
    expect(refresh.closest('[role="alert"]')).toHaveClass("bg-error/10", "border-error/40", "text-sm");
    expect(refresh.lastElementChild).toHaveClass("lucide-refresh-cw");
    expect(refresh.lastElementChild).toHaveClass("size-3.5", "shrink-0");
    act(() => within(container).getByRole("button", { name: "common.refresh" }).click());
    await flushPromises();

    expect(mocks.fetchDatabases).toHaveBeenCalledTimes(2);
    expect(mocks.fetchDatabases).toHaveBeenLastCalledWith(
      expect.objectContaining({ parent: "projects/project", pageToken: "", silent: true })
    );
    expect(within(container).queryByRole("alert")).toBeNull();
    expect(container.textContent).toContain("hr");
    unmount();
  });

  test("moves only the load failure across both columns in narrow selectors", async () => {
    let resize!: () => void;
    vi.stubGlobal("ResizeObserver", class {
      constructor(callback: () => void) { resize = callback; }
      observe() {}
      disconnect() {}
    });
    mocks.fetchDatabases.mockRejectedValueOnce(new TypeError("Failed to fetch"));
    const { container, unmount } = renderIntoContainer(<Harness />);
    try {
      const picker = container.firstElementChild!;
      const columns = picker.lastElementChild!;
      const width = vi.spyOn(picker, "clientWidth", "get").mockReturnValue(600);
      await flushPromises();
      const error = () => within(container).getByRole("alert");
      expect(columns.firstElementChild).toContainElement(error());
      width.mockReturnValue(300);
      act(() => resize());
      expect(columns.previousElementSibling).toContainElement(error());
      expect(columns.childElementCount).toBe(2);
      width.mockReturnValue(600);
      act(() => resize());
      expect(columns.firstElementChild).toContainElement(error());
      expect(mocks.fetchDatabases).toHaveBeenCalledTimes(1);
    } finally {
      unmount();
      vi.unstubAllGlobals();
    }
  });

  test("keeps a first-page permission denial local without an unhandled rejection", async () => {
    mocks.fetchDatabases.mockRejectedValueOnce(
      new ConnectError("permission denied", Code.PermissionDenied)
    );
    const { container, unmount } = renderIntoContainer(<Harness />);
    await flushPromises();

    expect(mocks.fetchDatabases).toHaveBeenCalledWith(
      expect.objectContaining({ silent: true })
    );
    expect(container.textContent).not.toContain("hr");
    expect(within(container).queryByRole("alert")).toBeNull();
    unmount();
  });

  test("handles a failed optional next page and permits retry", async () => {
    mocks.fetchDatabases
      .mockResolvedValueOnce({
        databases: [{ name: "instances/prod/databases/db1" }],
        nextPageToken: "page-2",
      })
      .mockRejectedValueOnce(new ConnectError("permission denied", Code.PermissionDenied));
    const { container, unmount } = renderIntoContainer(<Harness />);
    await flushPromises();
    const loadMore = Array.from(container.querySelectorAll("button")).find(
      (button) => button.textContent?.includes("load-more")
    );
    act(() => { loadMore?.click(); });
    await flushPromises();

    expect(mocks.fetchDatabases).toHaveBeenLastCalledWith(
      expect.objectContaining({ pageToken: "page-2", silent: true })
    );
    expect(container.textContent).toContain("db1");
    expect(loadMore?.disabled).toBe(false);
    expect(within(container).queryByRole("alert")).toBeNull();
    unmount();
  });

  test("shows a next-page error while preserving rows and allowing retry", async () => {
    let finishRetry!: () => void;
    mocks.fetchDatabases
      .mockResolvedValueOnce({
        databases: [{ name: "instances/prod/databases/db1" }],
        nextPageToken: "page-2",
      })
      .mockRejectedValueOnce(new ConnectError("unavailable", Code.Unavailable))
      .mockImplementationOnce(() => new Promise((resolve) => {
        finishRetry = () => resolve({
          databases: [{ name: "instances/prod/databases/db2" }],
          nextPageToken: "",
        });
      }));
    const { container, unmount } = renderIntoContainer(<Harness />);
    await flushPromises();
    act(() => within(container).getByRole("button", { name: "common.load-more" }).click());
    await flushPromises();

    const alert = within(container).getByRole("alert");
    expect(alert).toHaveTextContent("database-group.load-database-failed");
    expect(within(container).queryByRole("button", { name: "common.load-more" })).toBeNull();
    const retry = within(alert).getByRole("button", { name: "common.retry" });
    expect(retry.closest('[data-slot="alert-footer"]')).not.toBeNull();
    expect(retry.lastElementChild).toHaveClass("lucide-refresh-cw");
    expect(container.textContent).toContain("db1");
    act(() => retry.click());
    expect(alert).toHaveAttribute("aria-busy", "true");
    expect(retry).toHaveAccessibleName("common.loading...");
    expect(retry).toBeDisabled();
    expect(mocks.fetchDatabases).toHaveBeenCalledTimes(3);
    expect(mocks.fetchDatabases.mock.calls[2]).toEqual(mocks.fetchDatabases.mock.calls[1]);
    finishRetry();
    await flushPromises();

    expect(mocks.fetchDatabases).toHaveBeenLastCalledWith(
      expect.objectContaining({ pageToken: "page-2", silent: true })
    );
    expect(within(container).queryByRole("alert")).toBeNull();
    expect(container.textContent).toContain("db1");
    expect(container.textContent).toContain("db2");
    unmount();
  });

  test.each(["first page", "next page"])(
    "ignores a stale %s failure after the project changes",
    async (page) => {
      let rejectPage: (error: unknown) => void = () => {};
      mocks.fetchDatabases.mockReset();
      if (page === "next page") {
        mocks.fetchDatabases.mockResolvedValueOnce({
          databases: [{ name: "instances/prod/databases/db1" }],
          nextPageToken: "page-2",
        });
      }
      mocks.fetchDatabases
        .mockImplementationOnce(() => new Promise((_resolve, reject) => { rejectPage = reject; }))
        .mockResolvedValue({
          databases: [{ name: "instances/prod/databases/fresh" }],
          nextPageToken: "",
        });
      const { container, rerender, unmount } = renderIntoContainer(<Harness />);
      await flushPromises();
      if (page === "next page") {
        act(() => within(container).getByRole("button", { name: "common.load-more" }).click());
        await flushPromises();
      }

      rerender(<Harness projectName="projects/default" />);
      await flushPromises();
      rejectPage(new ConnectError("unavailable", Code.Unavailable));
      await flushPromises();

      expect(within(container).queryByRole("alert")).toBeNull();
      expect(container.textContent).toContain("fresh");
      expect(container.textContent).not.toContain("db1");
      unmount();
    }
  );

  test("only searches workspace instances for the default project", async () => {
    mocks.fetchInstanceList.mockImplementation(async (params) => {
      if (params?.parent) {
        throw new Error("the default project cannot own instances");
      }
      return {
        instances: [{ name: "instances/prod", title: "Prod" }],
        nextPageToken: "",
      };
    });
    const { container, unmount } = renderIntoContainer(
      <Harness projectName="projects/default" />
    );
    await flushPromises();

    const button = container.querySelector(
      '[data-testid="search-instances"]'
    ) as HTMLButtonElement;
    act(() => {
      button.click();
    });
    await flushPromises();

    expect(mocks.fetchInstanceList).toHaveBeenCalledTimes(1);
    expect(mocks.fetchInstanceList).toHaveBeenCalledWith({
      pageSize: 1000,
      filter: undefined,
      silent: true,
    });
    unmount();
  });

  test("passes AdvancedSearch query and table scope to database fetch", async () => {
    const { container, unmount } = renderIntoContainer(<Harness />);
    await flushPromises();
    await waitForText(container, "advanced-search:");

    mocks.fetchDatabases.mockClear();
    clickFirstButtonInRow(container, "advanced-search:");
    await flushPromises();

    expect(mocks.fetchDatabases).toHaveBeenLastCalledWith(
      expect.objectContaining({
        filter: expect.objectContaining({
          query: "salary",
          table: "employee",
        }),
      })
    );

    unmount();
  });

  test("passes the free-text query to database result highlighting", async () => {
    const { container, unmount } = renderIntoContainer(<Harness />);
    await flushPromises();
    await waitForText(container, "advanced-search:");

    clickFirstButtonInRow(container, "advanced-search:");
    await flushPromises();

    const databaseLabel = Array.from(
      container.querySelectorAll("[data-keyword]")
    ).find((element) => element.textContent === "hr") as HTMLElement;
    expect(databaseLabel.dataset.keyword).toBe("salary");
    unmount();
  });

  test("does not expose column rows unless explicitly enabled", async () => {
    const { container, unmount } = renderIntoContainer(<Harness />);
    await flushPromises();
    await expandDatabase(container);
    clickFirstButtonInRow(container, "public");

    expect(container.textContent).toContain("employee");
    expect(container.textContent).not.toContain("salary");

    unmount();
  });

  test("expansion is independent and selecting the page retains selected databases outside it", async () => {
    const onValueChange = vi.fn();
    const other = { databaseFullName: "instances/other/databases/orders" };
    const { container, unmount } = renderIntoContainer(
      <Harness
        includeColumns
        initialValue={[other, { databaseFullName: databaseName, schema: "public", table: "employee", columns: ["id"] }]}
        onValueChange={onValueChange}
      />
    );
    await expandDatabase(container);
    expect(onValueChange).not.toHaveBeenCalled();
    const parent = container.querySelector<HTMLElement>('[role="checkbox"]')!;
    expect(parent).toHaveAttribute("aria-checked", "mixed");
    act(() => parent.click());
    expect(onValueChange).toHaveBeenLastCalledWith([other, {databaseFullName: databaseName}]);
    expect(parent).toHaveAttribute("aria-checked", "true");
    act(() => parent.click());
    expect(onValueChange).toHaveBeenLastCalledWith([other]);
    expect(parent).toHaveAttribute("aria-checked", "false");
    unmount();
  });

  test("selecting all visible databases retains a previously selected database", async () => {
    const second = "instances/prod/databases/sales";
    mocks.fetchDatabases.mockResolvedValue({
      databases: [databaseName, second].map(name => ({name, instanceResource: {title:"Prod"}})),
      nextPageToken: "",
    });
    const onValueChange = vi.fn();
    const {container, unmount} = renderIntoContainer(
      <Harness initialValue={[{databaseFullName:databaseName}]} onValueChange={onValueChange} />
    );
    await waitForText(container, "sales");
    const header = container.querySelector<HTMLElement>('[role="checkbox"]')!;
    expect(header).toHaveAttribute("aria-checked","mixed");
    act(() => header.click());
    expect(onValueChange).toHaveBeenLastCalledWith([{databaseFullName:databaseName},{databaseFullName:second}]);
    unmount();
  });

  test("selects multiple columns as one table-scoped DatabaseResource", async () => {
    const onValueChange = vi.fn();
    const { container, unmount } = renderIntoContainer(
      <Harness includeColumns onValueChange={onValueChange} />
    );
    await flushPromises();
    await expandDatabase(container);
    clickFirstButtonInRow(container, "public");
    clickFirstButtonInRow(container, "employee");

    clickCheckboxInRow(container, "id");
    const table = rowForText(container, "employee").querySelector('[role="checkbox"]');
    expect(table).toHaveAttribute("aria-checked", "mixed");
    clickCheckboxInRow(container, "salary");
    expect(table).toHaveAttribute("aria-checked", "true");
    expect(rowForText(container, "public").querySelector('[role="checkbox"]')).toHaveAttribute("aria-checked", "true");

    expect(onValueChange).toHaveBeenLastCalledWith([
      {
        databaseFullName: databaseName,
        schema: "public",
        table: "employee",
        columns: ["id", "salary"],
      },
    ]);
    expect(container.textContent).toContain("hr.public.employee: id, salary");

    unmount();
  });

  test("omits empty schema segment from column resource labels", async () => {
    mocks.getOrFetchDatabaseMetadata.mockResolvedValue(schemaLessMetadata);
    const { container, unmount } = renderIntoContainer(
      <Harness includeColumns />
    );
    await flushPromises();
    await expandDatabase(container);
    clickFirstButtonInRow(container, "employee");

    clickCheckboxInRow(container, "salary");

    expect(container.textContent).toContain("hr.employee: salary");
    expect(container.textContent).not.toContain("hr..employee: salary");

    unmount();
  });

  test("loads one page at a time instead of draining every page", async () => {
    mocks.fetchDatabases.mockReset();
    mocks.fetchDatabases
      .mockResolvedValueOnce({
        databases: [
          {
            name: "instances/prod/databases/db1",
            environment: "environments/prod",
            effectiveEnvironment: "environments/prod",
            instanceResource: { title: "Prod" },
          },
        ],
        nextPageToken: "page-2",
      })
      .mockResolvedValueOnce({
        databases: [
          {
            name: "instances/prod/databases/db2",
            environment: "environments/prod",
            effectiveEnvironment: "environments/prod",
            instanceResource: { title: "Prod" },
          },
        ],
        nextPageToken: "",
      });

    const { container, unmount } = renderIntoContainer(<Harness />);
    await flushPromises();
    await waitForText(container, "db1");

    // Opening the selector fetches exactly one bounded page, not the whole
    // list — this is the BYT-9785 freeze fix.
    expect(mocks.fetchDatabases).toHaveBeenCalledTimes(1);
    expect(mocks.fetchDatabases).toHaveBeenLastCalledWith(
      expect.objectContaining({ pageSize: 200, pageToken: "" })
    );
    expect(container.textContent).not.toContain("db2");

    const loadMoreButton = Array.from(
      container.querySelectorAll("button")
    ).find((button) => button.textContent?.includes("load-more"));
    expect(loadMoreButton).toBeTruthy();

    act(() => {
      loadMoreButton?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });
    await flushPromises();
    await waitForText(container, "db2");

    expect(mocks.fetchDatabases).toHaveBeenCalledTimes(2);
    expect(mocks.fetchDatabases).toHaveBeenLastCalledWith(
      expect.objectContaining({ pageSize: 200, pageToken: "page-2" })
    );

    unmount();
  });

  test("discards stale load-more results when the filter changes mid-flight", async () => {
    mocks.fetchDatabases.mockReset();
    let resolveStaleLoadMore: (value: unknown) => void = () => {};
    mocks.fetchDatabases
      // Initial first page.
      .mockResolvedValueOnce({
        databases: [
          {
            name: "instances/prod/databases/db1",
            instanceResource: { title: "Prod" },
          },
        ],
        nextPageToken: "page-2",
      })
      // Load-more request: stays pending until we resolve it by hand.
      .mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            resolveStaleLoadMore = resolve;
          })
      )
      // Refetch triggered by the filter change.
      .mockResolvedValueOnce({
        databases: [
          {
            name: "instances/prod/databases/db3",
            instanceResource: { title: "Prod" },
          },
        ],
        nextPageToken: "",
      });

    const { container, unmount } = renderIntoContainer(<Harness />);
    await flushPromises();
    await waitForText(container, "db1");

    // Kick off load more — the request hangs.
    const loadMoreButton = Array.from(
      container.querySelectorAll("button")
    ).find((button) => button.textContent?.includes("load-more"));
    act(() => {
      loadMoreButton?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });
    await flushPromises();

    // Change the filter before load-more resolves -> new first page (db3).
    clickFirstButtonInRow(container, "advanced-search:");
    await flushPromises();
    await waitForText(container, "db3");

    // The stale load-more now resolves with a page from the old filter.
    act(() => {
      resolveStaleLoadMore({
        databases: [
          {
            name: "instances/prod/databases/db2",
            instanceResource: { title: "Prod" },
          },
        ],
        nextPageToken: "",
      });
    });
    await flushPromises();

    // Stale page must not leak into the filtered list.
    expect(container.textContent).not.toContain("db2");
    expect(container.textContent).toContain("db3");

    unmount();
  });

  test("hides Load more while a new filter's first page is refetching", async () => {
    mocks.fetchDatabases.mockReset();
    let resolveRefetch: (value: unknown) => void = () => {};
    mocks.fetchDatabases
      // Initial first page with more pages available.
      .mockResolvedValueOnce({
        databases: [
          {
            name: "instances/prod/databases/db1",
            instanceResource: { title: "Prod" },
          },
        ],
        nextPageToken: "page-2",
      })
      // First page after the filter change — stays pending so we can inspect
      // the in-between state.
      .mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            resolveRefetch = resolve;
          })
      );

    const { container, unmount } = renderIntoContainer(<Harness />);
    await flushPromises();
    await waitForText(container, "db1");

    const hasLoadMore = () =>
      Array.from(container.querySelectorAll("button")).some((button) =>
        button.textContent?.includes("load-more")
      );
    expect(hasLoadMore()).toBe(true);

    // Change the filter; the new first page is still in flight.
    clickFirstButtonInRow(container, "advanced-search:");
    await flushPromises();

    // The stale page token must be cleared so Load more cannot fire a request
    // pairing the old offset token with the new filter.
    expect(hasLoadMore()).toBe(false);

    // Once the new first page resolves, Load more reflects the new token.
    act(() => {
      resolveRefetch({
        databases: [
          {
            name: "instances/prod/databases/db3",
            instanceResource: { title: "Prod" },
          },
        ],
        nextPageToken: "new-page-2",
      });
    });
    await flushPromises();
    await waitForText(container, "db3");
    expect(hasLoadMore()).toBe(true);

    unmount();
  });

  test("selecting a table replaces child column selections", async () => {
    const onValueChange = vi.fn();
    const { container, unmount } = renderIntoContainer(
      <Harness
        includeColumns
        initialValue={[
          {
            databaseFullName: databaseName,
            schema: "public",
            table: "employee",
            columns: ["salary"],
          },
        ]}
        onValueChange={onValueChange}
      />
    );
    await flushPromises();
    await expandDatabase(container);
    clickFirstButtonInRow(container, "public");
    clickCheckboxInRow(container, "employee");

    expect(onValueChange).toHaveBeenLastCalledWith([
      {
        databaseFullName: databaseName,
        schema: "public",
        table: "employee",
      },
    ]);

    unmount();
  });

  test("prevents resource changes when readonly", async () => {
    const onValueChange = vi.fn();
    const { container, unmount } = renderIntoContainer(
      <Harness
        includeColumns
        readonly
        initialValue={[
          {
            databaseFullName: databaseName,
            schema: "public",
            table: "employee",
            columns: ["salary"],
          },
        ]}
        onValueChange={onValueChange}
      />
    );
    await flushPromises();
    await expandDatabase(container);
    clickFirstButtonInRow(container, "public");
    clickFirstButtonInRow(container, "employee");

    const salaryRow = rowForText(container, "salary");
    const salaryCheckbox = salaryRow.querySelector('[role="checkbox"]');
    expect(salaryCheckbox?.getAttribute("aria-disabled")).toBe("true");

    clickCheckboxInRow(container, "id");

    const selectedResource = rowForText(
      container,
      "hr.public.employee: salary"
    );
    expect(selectedResource.querySelector("button")).toBeNull();
    expect(onValueChange).not.toHaveBeenCalled();

    unmount();
  });
});
