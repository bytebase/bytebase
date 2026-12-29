import { Code, ConnectError } from "@connectrpc/connect";
import { act, useMemo, useState } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, test, vi } from "vitest";
import type { DatabaseFilter } from "@/lib/databaseFilter";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import { DatabaseTable } from "./DatabaseTable";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  fetchDatabases: vi.fn(),
  routerPush: vi.fn(),
  notify: vi.fn(),
}));

vi.mock("@/stores/app", () => {
  const state = {
    fetchDatabases: mocks.fetchDatabases,
    workspaceResourceName: () => "workspaces/-",
  };
  const useAppStore = <T,>(selector: (s: typeof state) => T) => selector(state);
  useAppStore.getState = () => state;
  return { useAppStore };
});

vi.mock("@/app/router", () => ({
  router: {
    resolve: () => ({ fullPath: "/database" }),
    push: mocks.routerPush,
  },
}));

vi.mock("@/utils", () => ({
  autoDatabaseRoute: () => ({ name: "database" }),
}));

vi.mock("@/hooks/useSessionPageSize", () => ({
  getPageSizeOptions: () => [50],
  useSessionPageSize: () => [50, vi.fn()],
}));

vi.mock("@/lib/toast",()=>({pushNotification:mocks.notify}));
vi.mock("react-i18next",()=>({useTranslation:()=>({t:(key:string)=>key}),initReactI18next:{type:"3rdParty",init:vi.fn()}}));
vi.mock("@/hooks/usePagedData", async(importOriginal) => ({
  ...await importOriginal<typeof import("@/hooks/usePagedData")>(),
  PagedTableFooter: ({
    hasMore,
    isFetchingMore,
    onLoadMore,
  }: {
    hasMore: boolean;
    isFetchingMore: boolean;
    onLoadMore: () => void;
  }) =>
    hasMore ? (
      <button type="button" disabled={isFetchingMore} onClick={onLoadMore}>
        load more
      </button>
    ) : null,
}));

vi.mock("./DatabaseTableView", () => ({
  DatabaseTableView: ({
    databases,
    emptyPlaceholder,
    onRowClick,
    selectOnRowClick,
    selectionColumnIntroTarget,
  }: {
    databases: Database[];
    emptyPlaceholder?: React.ReactNode;
    onRowClick?: (database: Database, event: React.MouseEvent) => void;
    selectOnRowClick?: boolean;
    selectionColumnIntroTarget?: string;
  }) => (
    <div
      data-testid="database-names"
      data-has-row-click={Boolean(onRowClick)}
      data-select-on-row-click={Boolean(selectOnRowClick)}
      data-selection-column-intro-target={selectionColumnIntroTarget ?? ""}
      onClick={(event) => {
        if (databases[0]) onRowClick?.(databases[0], event);
      }}
    >
      {databases.map((database) => database.name).join(",")}
      {emptyPlaceholder && (
        <div data-testid="empty-placeholder">{emptyPlaceholder}</div>
      )}
    </div>
  ),
}));

const db1 = { name: "instances/i/databases/db1" } as Database;
const db2 = { name: "instances/i/databases/db2" } as Database;

function ParentRerenderHarness() {
  const [, setVisibleDatabases] = useState<Database[]>([]);

  const selectedLabels: string[] = [];
  const filter = useMemo<DatabaseFilter>(
    () => ({
      labels: selectedLabels.length > 0 ? selectedLabels : undefined,
    }),
    [selectedLabels]
  );

  return (
    <DatabaseTable
      filter={filter}
      parent="instances/i"
      onDatabasesChange={setVisibleDatabases}
    />
  );
}

describe("DatabaseTable", () => {
  let root: Root | undefined;
  let container: HTMLDivElement | undefined;

  afterEach(() => {
    vi.useRealTimers();
    act(() => {
      root?.unmount();
    });
    root = undefined;
    container = undefined;
    document.body.innerHTML = "";
    mocks.fetchDatabases.mockReset();
    mocks.routerPush.mockReset();
  });

  test("a failed new query drops previous results, pager and selection and retries only the current query",async()=>{
    container=document.createElement("div");
    root=createRoot(container);
    const change=vi.fn();
    const render=(query:string)=>act(async()=>{root!.render(<DatabaseTable filter={{query}} selectedNames={new Set([db1.name])} onSelectedNamesChange={change}/>)});
    mocks.fetchDatabases.mockResolvedValueOnce({databases:[db1],nextPageToken:"next"}).mockRejectedValueOnce(new Error("offline")).mockResolvedValueOnce({databases:[db2]});
    await render("");
    await render("db2");
    expect(container.textContent).toContain("list.load-failed");
    expect(container.textContent).not.toContain("load more");
    expect(container.textContent).not.toContain(db1.name);
    expect(change).toHaveBeenCalledWith(new Set());
    await act(async()=>{container?.querySelector<HTMLButtonElement>("button")?.click()});
    expect(mocks.fetchDatabases).toHaveBeenLastCalledWith(expect.objectContaining({filter:{query:"db2"},pageToken:"",report:{byCaller:true}}));
    expect(container.textContent).toBe(db2.name);
  });

  test("refresh retains rows, append notifies once and denial clears access",async()=>{
    container=document.createElement("div");
    root=createRoot(container);
    const change=vi.fn();
    const render=(refreshToken:number)=>act(async()=>{root!.render(<DatabaseTable filter={{}} selectedNames={new Set([db1.name])} onSelectedNamesChange={change} refreshToken={refreshToken}/>)});
    mocks.fetchDatabases.mockResolvedValueOnce({databases:[db1],nextPageToken:"next"}).mockRejectedValueOnce(new Error("refresh")).mockRejectedValueOnce(new Error("append")).mockRejectedValueOnce(new ConnectError("denied",Code.PermissionDenied));
    await render(0);
    await render(1);
    expect(container.textContent).toContain("list.refresh-failed");
    expect(container.textContent).toContain(db1.name);
    expect(change).not.toHaveBeenCalled();
    const more=Array.from(container.querySelectorAll("button")).find(b=>b.textContent==="load more")!;
    await act(async()=>more.click());
    expect(mocks.notify).toHaveBeenCalledTimes(1);
    expect(container.textContent).toContain(db1.name);
    expect(container.querySelector('[role=alert]')).toBeNull();
    await act(async()=>more.click());
    expect(mocks.fetchDatabases).toHaveBeenLastCalledWith(expect.objectContaining({pageToken:"next"}));
    expect(container.textContent).toContain("common.access-denied");
    expect(container.querySelector("button")).toBeNull();
    expect(change).toHaveBeenCalledWith(new Set());
  });

  test("keeps appended rows when the parent rerenders with an equivalent filter", async () => {
    vi.useFakeTimers();
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);

    mocks.fetchDatabases
      .mockResolvedValueOnce({ databases: [db1], nextPageToken: "next" })
      .mockResolvedValueOnce({ databases: [db2], nextPageToken: "" })
      .mockResolvedValueOnce({ databases: [db1], nextPageToken: "next" });

    await act(async () => {
      root!.render(<ParentRerenderHarness />);
      await Promise.resolve();
    });

    expect(
      container.querySelector("[data-testid='database-names']")?.textContent
    ).toBe(db1.name);

    await act(async () => {
      container!
        .querySelector("button")
        ?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
      await Promise.resolve();
    });

    expect(
      container.querySelector("[data-testid='database-names']")?.textContent
    ).toBe(`${db1.name},${db2.name}`);

    await act(async () => {
      vi.advanceTimersByTime(300);
      await Promise.resolve();
    });

    expect(mocks.fetchDatabases).toHaveBeenCalledTimes(2);
    expect(
      container.querySelector("[data-testid='database-names']")?.textContent
    ).toBe(`${db1.name},${db2.name}`);
  });

  test("refreshes immediately when the filter changes", async () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);

    mocks.fetchDatabases.mockResolvedValue({
      databases: [],
      nextPageToken: "",
    });

    await act(async () => {
      root!.render(
        <DatabaseTable filter={{ query: "" }} parent="instances/i" />
      );
      await Promise.resolve();
    });
    await act(async () => {
      root!.render(
        <DatabaseTable filter={{ query: "payroll" }} parent="instances/i" />
      );
      await Promise.resolve();
    });

    expect(mocks.fetchDatabases).toHaveBeenLastCalledWith(
      expect.objectContaining({ filter: { query: "payroll" } })
    );
  });

  test("forwards empty placeholder only after a truly empty page loads", async () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);

    mocks.fetchDatabases.mockResolvedValueOnce({
      databases: [],
      nextPageToken: "",
    });

    await act(async () => {
      root!.render(
        <DatabaseTable
          filter={{}}
          parent="instances/i"
          emptyPlaceholder={<button type="button">connect database</button>}
        />
      );
      await Promise.resolve();
    });

    expect(
      container.querySelector("[data-testid='empty-placeholder']")?.textContent
    ).toContain("connect database");
  });

  test("does not forward empty placeholder while more pages may exist", async () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);

    mocks.fetchDatabases.mockResolvedValueOnce({
      databases: [],
      nextPageToken: "next",
    });

    await act(async () => {
      root!.render(
        <DatabaseTable
          filter={{}}
          parent="instances/i"
          emptyPlaceholder={<button type="button">connect database</button>}
        />
      );
      await Promise.resolve();
    });

    expect(
      container.querySelector("[data-testid='empty-placeholder']")
    ).toBeNull();
  });

  test("uses selection instead of navigation for selectable rows", async () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);

    mocks.fetchDatabases.mockResolvedValueOnce({
      databases: [db1],
      nextPageToken: "",
    });

    await act(async () => {
      root!.render(
        <DatabaseTable
          filter={{}}
          parent="instances/i"
          selectOnRowClick
          selectedNames={new Set()}
          onSelectedNamesChange={vi.fn()}
        />
      );
      await Promise.resolve();
    });

    const view = container.querySelector("[data-testid='database-names']");
    expect(view?.getAttribute("data-has-row-click")).toBe("false");
    expect(view?.getAttribute("data-select-on-row-click")).toBe("true");
  });

  test("marks the list entry before opening a database", async () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);
    const onOpenDatabase = vi.fn();

    mocks.fetchDatabases.mockResolvedValueOnce({
      databases: [db1],
      nextPageToken: "",
    });

    await act(async () => {
      root!.render(
        <DatabaseTable
          filter={{}}
          parent="instances/i"
          onOpenDatabase={onOpenDatabase}
        />
      );
      await Promise.resolve();
    });

    act(() => {
      container!
        .querySelector<HTMLElement>("[data-testid='database-names']")
        ?.click();
    });

    expect(onOpenDatabase).toHaveBeenCalledOnce();
    expect(mocks.routerPush).toHaveBeenCalledWith("/database");
    expect(onOpenDatabase.mock.invocationCallOrder[0]).toBeLessThan(
      mocks.routerPush.mock.invocationCallOrder[0]
    );
  });

  test("forwards selection column intro target to the table view", async () => {
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);

    mocks.fetchDatabases.mockResolvedValueOnce({
      databases: [db1],
      nextPageToken: "",
    });

    await act(async () => {
      root!.render(
        <DatabaseTable
          filter={{}}
          parent="instances/i"
          selectedNames={new Set()}
          onSelectedNamesChange={vi.fn()}
          selectionColumnIntroTarget="prepare-database"
        />
      );
      await Promise.resolve();
    });

    const view = container.querySelector("[data-testid='database-names']");
    expect(view?.getAttribute("data-selection-column-intro-target")).toBe(
      "prepare-database"
    );
  });
});
