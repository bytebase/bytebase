import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Engine } from "@/types/proto-es/v1/common_pb";
import { MatchedDatabaseView } from "./MatchedDatabaseView";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  batchGetOrFetchDatabases: vi.fn(),
  databasesByName: {} as Record<string, unknown>,
  fetchDatabaseGroupMatchList: vi.fn(),
  fetchDatabases: vi.fn(),
  getDatabaseByName: vi.fn(),
  getEnvironmentByName: vi.fn(),
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({
    t: (key: string, params?: Record<string, unknown>) =>
      params?.n !== undefined ? `${key}:${params.n}` : key,
  }),
}));

vi.mock("@/modules/cel", () => ({
  validateSimpleExpr: () => true,
}));

vi.mock("@/components/EngineIcon", () => ({
  EngineIcon: ({
    className,
    engine,
  }: {
    className?: string;
    engine: Engine;
  }) => (
    <span className={className} data-testid="engine-icon">
      {Engine[engine]}
    </span>
  ),
}));

vi.mock("@/components/EnvironmentLabel", () => ({
  EnvironmentLabel: ({
    environment,
  }: {
    environment: { title: string };
  }) => <span>{environment.title}</span>,
}));

vi.mock("@/lib/utils", () => ({
  cn: (...classes: Array<string | false | null | undefined>) =>
    classes.filter(Boolean).join(" "),
}));

vi.mock("@/stores/app", () => {
  const getState = () => ({
    batchGetOrFetchDatabases: mocks.batchGetOrFetchDatabases,
    databasesByName: mocks.databasesByName,
    environmentList: [],
    fetchDatabaseGroupMatchList: mocks.fetchDatabaseGroupMatchList,
    fetchDatabases: mocks.fetchDatabases,
    getDatabaseByName: mocks.getDatabaseByName,
    getEnvironmentByName: mocks.getEnvironmentByName,
  });
  const useAppStore = <T,>(
    selector: (state: ReturnType<typeof getState>) => T
  ) => selector(getState());
  useAppStore.getState = getState;
  return { useAppStore };
});

vi.mock("@/types", () => ({
  DEBOUNCE_SEARCH_DELAY: 0,
  isValidDatabaseName: (name: string) => name.includes("/databases/"),
}));

vi.mock("@/types/v1/database", () => ({
  unknownDatabase: () => ({ name: "", instanceResource: { title: "" } }),
}));

vi.mock("@/utils", () => ({
  extractDatabaseResourceName: (name: string) => ({
    databaseName: name.split("/databases/")[1] ?? name,
  }),
  getDefaultPagination: () => 2,
  getDatabaseEnvironment: (database: { effectiveEnvironment?: string }) => ({
    title: database.effectiveEnvironment?.includes("prod")
      ? "Production"
      : "Staging",
  }),
  getInstanceResource: (database: {
    instanceResource?: { engine: Engine; title: string };
  }) => database.instanceResource,
}));

const matchedDatabase = {
  name: "projects/p/instances/prod/databases/app",
  effectiveEnvironment: "environments/prod",
  instanceResource: {
    engine: Engine.POSTGRES,
    title: "prod-instance",
  },
};

const unmatchedDatabase = {
  name: "projects/p/instances/staging/databases/app_staging",
  effectiveEnvironment: "environments/staging",
  instanceResource: {
    engine: Engine.MYSQL,
    title: "staging-instance",
  },
};

async function flush() {
  await act(async () => {
    vi.runOnlyPendingTimers();
    await Promise.resolve();
    await Promise.resolve();
  });
}

describe("MatchedDatabaseView", () => {
  let container: HTMLDivElement;
  let root: ReturnType<typeof createRoot>;

  beforeEach(() => {
    vi.useFakeTimers();
    container = document.createElement("div");
    document.body.append(container);
    root = createRoot(container);

    mocks.databasesByName = {
      [matchedDatabase.name]: matchedDatabase,
      [unmatchedDatabase.name]: unmatchedDatabase,
    };
    mocks.batchGetOrFetchDatabases.mockResolvedValue(undefined);
    mocks.fetchDatabaseGroupMatchList.mockResolvedValue([]);
    mocks.getDatabaseByName.mockImplementation(
      (name: string) => mocks.databasesByName[name] ?? { name: "" }
    );
    mocks.fetchDatabases.mockResolvedValue({
      databases: [matchedDatabase, unmatchedDatabase],
      nextPageToken: "next",
    });
    mocks.getEnvironmentByName.mockImplementation((name: string) => ({
      name,
      title: name.includes("prod") ? "Production" : "Staging",
    }));
  });

  afterEach(() => {
    act(() => {
      root.unmount();
    });
    container.remove();
    vi.useRealTimers();
    vi.clearAllMocks();
  });

  it("renders matched and unmatched databases with engine, environment, instance, and database name", async () => {
    act(() => {
      root.render(
        <MatchedDatabaseView
          expr={{} as never}
          matchedDatabaseNames={[matchedDatabase.name]}
          project="projects/p"
        />
      );
    });
    await flush();

    expect(container.textContent).toContain("database-group.matched-databases");
    expect(container.textContent).toContain("1");
    expect(container.textContent).toContain("POSTGRES");
    expect(container.textContent).toContain("Production");
    expect(container.textContent).toContain("prod-instance");
    expect(container.textContent).toContain("app");
    expect(container.textContent).toContain(
      "database-group.unmatched-databases"
    );
    expect(container.textContent).toContain("MYSQL");
    expect(container.textContent).toContain("Staging");
    expect(container.textContent).toContain("staging-instance");
    expect(container.textContent).toContain("app_staging");
  });

  it("labels unmatched databases as a preview while more project pages remain", async () => {
    act(() => {
      root.render(
        <MatchedDatabaseView
          expr={{} as never}
          matchedDatabaseNames={[matchedDatabase.name]}
          project="projects/p"
        />
      );
    });
    await flush();

    expect(container.textContent).toContain(
      "database-group.unmatched-databases-preview"
    );
    expect(container.textContent).not.toContain("database-group.n-unmatched");
  });

  it("shows matching failures as shared error alerts", async () => {
    mocks.fetchDatabaseGroupMatchList.mockRejectedValueOnce(
      new Error("Could not evaluate the database group expression.")
    );
    act(() => {
      root.render(<MatchedDatabaseView expr={{} as never} project="projects/p" />);
    });
    await flush();

    expect(container).toHaveTextContent("Could not evaluate the database group expression.");
    const alert = container.querySelector('[role="alert"]');
    expect(alert).not.toBeNull();
    expect(alert).toHaveTextContent("Could not evaluate the database group expression.");
    expect(alert).toHaveClass("bg-error/10", "border-error/40", "px-4", "py-3");
    expect(alert?.querySelector(".lucide-circle-alert")).not.toBeNull();
  });

  it.each(["matched", "unmatched"])("keeps loaded rows and recovery controls when loading more %s databases fails", async (section) => {
    const second = { ...matchedDatabase, name: "projects/p/instances/prod/databases/app_two" };
    const third = { ...matchedDatabase, name: "projects/p/instances/prod/databases/app_three" };
    Object.assign(mocks.databasesByName, { [second.name]: second, [third.name]: third });
    act(() => {
      root.render(
        <MatchedDatabaseView
          expr={{} as never}
          matchedDatabaseNames={[matchedDatabase.name, second.name, third.name]}
          project="projects/p"
        />
      );
    });
    await flush();

    const loadMoreButtons = () => Array.from(container.querySelectorAll("button")).filter(
      (button) => button.textContent === "common.load-more"
    );
    const request = section === "matched" ? mocks.batchGetOrFetchDatabases : mocks.fetchDatabases;
    if (section === "matched") {
      expect(request).toHaveBeenCalledWith(expect.any(Array), false, { byCaller: true });
    }
    request.mockRejectedValueOnce(new Error("Loading more failed."));
    act(() => loadMoreButtons()[section === "matched" ? 0 : 1].click());
    await flush();

    expect(container).toHaveTextContent("database-group.load-database-failed");
    const alert = container.querySelector('[role="alert"]');
    expect(alert).not.toBeNull();
    expect(alert).toHaveTextContent("database-group.load-database-failed");
    expect(alert).toHaveClass("bg-error/10", "border-error/40", "px-4", "py-3");
    expect(alert?.querySelector(".lucide-circle-alert")).not.toBeNull();
    expect(container.textContent).toContain("app_two");
    expect(container.textContent).toContain("app_staging");
    const retry = alert?.querySelector<HTMLButtonElement>('[data-slot="alert-actions"] button');
    if (!retry) throw new Error("Missing retry in the database load error");
    expect(retry).toHaveTextContent("common.retry");
    expect(retry).toBeEnabled();
    expect(loadMoreButtons()).toHaveLength(1);

    const pending = Promise.withResolvers<unknown>();
    request.mockReturnValueOnce(pending.promise);
    act(() => retry.click());
    expect(retry).toBeDisabled();
    expect(retry).toHaveAttribute("aria-busy", "true");
    expect(request.mock.calls.at(-1)).toEqual(request.mock.calls.at(-2));

    const next = { ...unmatchedDatabase, name: "projects/p/instances/staging/databases/app_extra" };
    mocks.databasesByName[next.name] = next;
    pending.resolve(section === "matched" ? undefined : { databases: [next], nextPageToken: "" });
    await flush();
    expect(container.querySelector('[role="alert"]')).toBeNull();
    expect(container).toHaveTextContent(section === "matched" ? "app_three" : "app_extra");
  });
});
