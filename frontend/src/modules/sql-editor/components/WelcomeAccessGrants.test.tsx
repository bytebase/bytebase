import { create } from "@bufbuild/protobuf";
import { timestampFromMs } from "@bufbuild/protobuf/wkt";
import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { advanceSeconds } from "@/test-utils/clock";
import {
  AccessGrantSchema,
  AccessGrant_Status,
} from "@/types/proto-es/v1/access_grant_service_pb";
import { DatabaseSchema$ } from "@/types/proto-es/v1/database_service_pb";
import { ProjectSchema } from "@/types/proto-es/v1/project_service_pb";

const mocks = vi.hoisted(() => ({
  currentUser: {
    name: "users/alice",
    email: "alice@example.com",
    workspace: "workspaces/demo",
  },
  workspace: "workspaces/demo",
  editorProject: "projects/orders",
  hasJIT: true,
  canCreate: true,
  search: vi.fn(),
  hydrate: vi.fn(),
  batchHydrate: vi.fn(),
  openSidebar: vi.fn(),
  emit: vi.fn(),
  query: vi.fn(),
  grants: {} as Record<string, unknown>,
}));

vi.mock("react-i18next", async (importOriginal) => ({
  ...(await importOriginal<typeof import("react-i18next")>()),
  useTranslation: () => ({ t: (key: string) => key }),
}));
vi.mock("@/stores/app", () => {
  const state = () => ({
    currentUser: mocks.currentUser,
    workspaceResourceName: () => mocks.workspace,
    isSaaSMode: () => false,
    hasFeature: () => mocks.hasJIT,
    hasProjectPermission: () => mocks.canCreate,
    searchMyAccessGrants: mocks.search,
    getOrFetchDatabaseByName: mocks.hydrate,
    batchGetOrFetchDatabases: mocks.batchHydrate,
    accessGrantsByName: mocks.grants,
    projectsByName: {},
    databasesByName: {},
    environmentList: [],
    query: mocks.query,
  });
  return {
    useAppStore: Object.assign(
      (selector: (value: ReturnType<typeof state>) => unknown) =>
        selector(state()),
      { getState: state }
    ),
  };
});
vi.mock("@/modules/sql-editor/hooks/useSQLEditorState", () => ({
  useSQLEditorFeature: () => mocks.hasJIT,
}));
vi.mock("@/modules/sql-editor/store/editor", () => ({
  getSQLEditorEditorState: () => ({ project: mocks.editorProject }),
  subscribeSQLEditorEditorState: () => () => {},
}));
vi.mock("@/modules/sql-editor/model/events", () => ({
  sqlEditorEvents: { emit: mocks.emit },
}));
vi.mock("@/app/router", () => ({
  router: { resolve: (to: string) => ({ href: to }), push: vi.fn() },
}));
vi.mock("./AccessGrantRequestDrawer", () => ({
  AccessGrantRequestDrawer: ({ onClose }: { onClose: () => void }) => (
    <div role="dialog" aria-label="Request access">
      <button type="button" onClick={onClose}>
        Close request
      </button>
    </div>
  ),
}));

import { getSQLEditorTabsState } from "@/modules/sql-editor/store/tab";
import { WelcomeAccessGrants } from "./WelcomeAccessGrants";

const project = create(ProjectSchema, {
  name: "projects/orders",
  title: "Orders",
  allowJustInTimeAccess: true,
});
const grant = (
  id = "one",
  overrides: Parameters<typeof create<typeof AccessGrantSchema>>[1] = {}
) =>
  create(AccessGrantSchema, {
    name: `${project.name}/accessGrants/${id}`,
    creator: "users/alice@example.com",
    status: AccessGrant_Status.ACTIVE,
    query: `SELECT '${id}'`,
    targets: ["instances/primary/databases/orders"],
    expiration: {
      case: "expireTime",
      value: timestampFromMs(Date.now() + 3_600_000),
    },
    ...overrides,
  });
const response = (accessGrants: ReturnType<typeof grant>[] = []) => ({
  accessGrants,
  nextPageToken: "",
});
const deferred = <T,>() => {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((done) => {
    resolve = done;
  });
  return { promise, resolve };
};
const region = () =>
  screen.getByRole("region", { name: "sql-editor.landing.my-access-grants" });
const renderOverview = () =>
  render(
    <WelcomeAccessGrants project={project} onViewAll={mocks.openSidebar} />
  );
const serve = (...items: ReturnType<typeof grant>[]) => {
  mocks.search.mockImplementation(
    async ({ filter }: { filter?: { name?: string } }) => {
      const accessGrants = items.filter(
        (item) => !filter?.name || filter.name === item.name
      );
      for (const item of accessGrants) mocks.grants[item.name] = item;
      return response(accessGrants);
    }
  );
};

beforeEach(() => {
  vi.clearAllMocks();
  mocks.currentUser = {
    name: "users/alice",
    email: "alice@example.com",
    workspace: "workspaces/demo",
  };
  mocks.workspace = "workspaces/demo";
  mocks.editorProject = project.name;
  mocks.hasJIT = true;
  mocks.canCreate = true;
  mocks.grants = {};
  mocks.search.mockReset().mockResolvedValue(response());
  mocks.batchHydrate.mockReset().mockResolvedValue([]);
  mocks.hydrate
    .mockReset()
    .mockImplementation(async (name: string) =>
      create(DatabaseSchema$, { name, project: project.name })
    );
  getSQLEditorTabsState().reset();
});
afterEach(() => vi.useRealTimers());

describe("WelcomeAccessGrants", () => {
  test("loads three caller-specific active or pending grants without listing project grants", async () => {
    serve(grant("one"), grant("two"), grant("three"), grant("four"));
    renderOverview();
    await screen.findByText("SELECT 'one'");
    expect(mocks.search).toHaveBeenCalledWith({
      parent: project.name,
      pageSize: 3,
      filter: { status: ["ACTIVE", "PENDING"] },
    }, { byCaller: true });
    expect(within(region()).getAllByRole("row")).toHaveLength(4);
    expect(screen.queryByText("SELECT 'four'")).toBeNull();
    const viewAll = screen.getByRole("button", {
      name: "sql-editor.landing.view-all",
    });
    fireEvent.click(viewAll);
    expect(mocks.openSidebar).toHaveBeenCalledExactlyOnceWith(viewAll);
  });

  test("renders the native grant table without sorting a bounded preview", async () => {
    serve(grant("table", { unmask: true, export: true }));
    renderOverview();
    await screen.findByText("SELECT 'table'");
    const table = within(region()).getByRole("table");
    expect(
      within(table)
        .getAllByRole("columnheader")
        .map((head) => head.textContent)
    ).toEqual([
      "common.status",
      "common.creator",
      "common.databases",
      "common.statement",
      "common.expiration",
      "common.created-at",
      "",
    ]);
    expect(within(table).getByText("alice@example.com")).toBeVisible();
    expect(
      within(table).getByText("sql-editor.grant-type-unmask")
    ).toBeVisible();
    expect(
      within(table).getByText("sql-editor.grant-type-export")
    ).toBeVisible();
    expect(
      within(table).queryByRole("button", { name: "common.more" })
    ).toBeNull();
    const creator = within(table).getByRole("columnheader", {
      name: "common.creator",
    });
    expect(creator).not.toHaveAttribute("aria-sort");
    expect(creator.querySelector("svg")).toBeNull();
    fireEvent.click(creator);
    expect(mocks.search).toHaveBeenCalledOnce();
    expect(table.parentElement).toHaveClass("overflow-x-auto");
  });

  test.each(["project", "feature"])(
    "hides the overview and performs no request when %s access grants are disabled",
    (gate) => {
      if (gate === "feature") mocks.hasJIT = false;
      render(
        <WelcomeAccessGrants
          project={
            gate === "project"
              ? { ...project, allowJustInTimeAccess: false }
              : project
          }
          onViewAll={mocks.openSidebar}
        />
      );
      expect(screen.queryByRole("region")).toBeNull();
      expect(mocks.search).not.toHaveBeenCalled();
    }
  );

  test("does not fetch or offer actions without a signed-in identity", () => {
    mocks.currentUser.email = "";
    renderOverview();
    expect(mocks.search).not.toHaveBeenCalled();
    expect(
      screen.queryByRole("button", { name: "sql-editor.request-access-grant" })
    ).toBeNull();
    expect(screen.getByText("sql-editor.landing.unavailable")).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  test("filters foreign callers, foreign projects, and ineligible statuses", async () => {
    serve(
      grant("own"),
      grant("other-user", { creator: "users/bob@example.com" }),
      grant("other-project", { name: "projects/other/accessGrants/foreign" }),
      grant("revoked", { status: AccessGrant_Status.REVOKED }),
      grant("expired", {
        expiration: {
          case: "expireTime",
          value: timestampFromMs(Date.now() - 1),
        },
      })
    );
    renderOverview();
    await screen.findByText("SELECT 'own'");
    expect(within(region()).getAllByRole("row")).toHaveLength(2);
  });

  test("distinguishes loading, empty, and a retryable failure", async () => {
    const pending = deferred<ReturnType<typeof response>>();
    mocks.search.mockReturnValueOnce(pending.promise);
    renderOverview();
    expect(screen.getByRole("status").textContent).toBe("common.loading");
    expect(screen.queryByText("sql-editor.no-access-grants")).toBeNull();
    await act(async () => pending.resolve(response()));
    expect(screen.getByText("sql-editor.no-access-grants")).toBeTruthy();
    mocks.search.mockRejectedValueOnce(new Error("Temporary failure"));
    fireEvent.click(
      screen.getByRole("button", { name: "sql-editor.request-access-grant" })
    );
    fireEvent.click(screen.getByRole("button", { name: "Close request" }));
    await screen.findByText("sql-editor.landing.access-grants-error");
    expect(screen.getByRole("alert")).toHaveClass("border-error/40");
    const retry = screen.getByRole("button", { name: "common.retry" });
    expect(retry.closest('[data-slot="alert-footer"]')).not.toBeNull();
    expect(retry).toHaveClass("h-auto", "min-h-7", "gap-1.5", "whitespace-normal", "wrap-anywhere");
    expect(retry.lastChild).toHaveClass("lucide-refresh-cw", "size-3.5", "shrink-0");
    mocks.search.mockResolvedValue(response([grant()]));
    fireEvent.click(screen.getByRole("button", { name: "common.retry" }));
    await screen.findByText("SELECT 'one'");
  });

  test("hides request access without create permission while preserving caller discovery", async () => {
    mocks.canCreate = false;
    renderOverview();
    await screen.findByText("sql-editor.no-access-grants");
    expect(mocks.search).toHaveBeenCalledOnce();
    expect(
      screen.queryByRole("button", { name: "sql-editor.request-access-grant" })
    ).toBeNull();
  });

  test("opens a fresh native SQL tab with exact SQL, schema, container, and batch targets without execution or changing drafts", async () => {
    const item = grant("batch", {
      query: "\nSELECT * FROM c\n",
      schema: "APP",
      container: "orders",
      targets: [
        "instances/primary/databases/orders",
        "projects/orders/instances/secondary/databases/archive",
      ],
    });
    serve(item);
    const draft = getSQLEditorTabsState().addTab({
      statement: "Unfinished draft",
    });
    renderOverview();
    await screen.findByText("SELECT * FROM c");
    fireEvent.click(
      screen.getByRole("button", { name: "sql-editor.landing.open-query" })
    );
    await waitFor(() =>
      expect(getSQLEditorTabsState().openTmpTabList).toHaveLength(2)
    );
    const tabs = getSQLEditorTabsState();
    expect(tabs.tabsById.get(draft.id)?.statement).toBe("Unfinished draft");
    expect(tabs.tabsById.get(tabs.currentTabId)).toMatchObject({
      statement: "\nSELECT * FROM c\n",
      connection: {
        instance: "instances/primary",
        database: item.targets[0],
        schema: "APP",
        table: "orders",
      },
      batchQueryContext: { databases: item.targets },
    });
    expect(mocks.hydrate.mock.calls.map(([name]) => name)).toEqual(
      item.targets
    );
    expect(mocks.search).toHaveBeenLastCalledWith({
      parent: project.name,
      pageSize: 1,
      filter: { name: item.name, status: ["ACTIVE"] },
    }, { byCaller: true });
    expect(mocks.emit).not.toHaveBeenCalled();
    expect(mocks.query).not.toHaveBeenCalled();
  });

  test("uses a project-scoped native Bytebase Issue link for pending requests", async () => {
    serve(
      grant("pending", {
        status: AccessGrant_Status.PENDING,
        issue: "projects/orders/issues/123",
      })
    );
    renderOverview();
    const link = await screen.findByRole("link", {
      name: "sql-editor.landing.view-request",
    });
    expect(link.getAttribute("href")).toBe("/projects/orders/issues/123");
    expect(
      screen.queryByRole("button", { name: "sql-editor.landing.open-query" })
    ).toBeNull();
  });

  test.each(["project", "email", "name", "user-workspace", "workspace"])(
    "clears rows and ignores an old response on %s changes",
    async (identity) => {
      const pending = deferred<ReturnType<typeof response>>();
      const old = grant("old");
      mocks.search.mockReturnValueOnce(pending.promise);
      const view = renderOverview();
      const nextProject =
        identity === "project"
          ? { ...project, name: "projects/next" }
          : project;
      mocks.editorProject = nextProject.name;
      if (identity === "email")
        mocks.currentUser = { ...mocks.currentUser, email: "bob@example.com" };
      if (identity === "name")
        mocks.currentUser = { ...mocks.currentUser, name: "users/replaced" };
      if (identity === "user-workspace")
        mocks.currentUser = {
          ...mocks.currentUser,
          workspace: "workspaces/next",
        };
      if (identity === "workspace") mocks.workspace = "workspaces/next";
      mocks.search.mockResolvedValue(response());
      view.rerender(
        <WelcomeAccessGrants
          project={nextProject}
          onViewAll={mocks.openSidebar}
        />
      );
      expect(screen.queryByText("SELECT 'old'")).toBeNull();
      await act(async () => pending.resolve(response([old])));
      await screen.findByText("sql-editor.no-access-grants");
      expect(screen.queryByText("SELECT 'old'")).toBeNull();
    }
  );

  test.each([
    "projects/other/issues/123",
    "projects/orders/issues/123/comments/456",
    "projects/orders/issues/",
  ])("does not navigate to an invalid pending issue %s", async (issue) => {
    serve(grant("pending", { status: AccessGrant_Status.PENDING, issue }));
    renderOverview();
    await screen.findByText("SELECT 'pending'");
    expect(
      screen.queryByRole("link", { name: "sql-editor.landing.view-request" })
    ).toBeNull();
  });

  test.each([
    { schema: "changed" },
    { container: "changed" },
    { unmask: true },
    { export: true },
    { creator: "users/other@example.com" },
    { targets: ["instances/other/databases/orders"] },
  ])(
    "refuses an open query when cached authorization scope changes: %j",
    async (changed) => {
      const item = grant();
      serve(item);
      renderOverview();
      await screen.findByText("SELECT 'one'");
      mocks.grants[item.name] = { ...item, ...changed };
      fireEvent.click(
        screen.getByRole("button", { name: "sql-editor.landing.open-query" })
      );
      expect(
        await screen.findByText("sql-editor.landing.open-query-error")
      ).toBeVisible();
      expect(mocks.search).toHaveBeenCalledOnce();
      expect(mocks.hydrate).not.toHaveBeenCalled();
      expect(getSQLEditorTabsState().openTmpTabList).toHaveLength(0);
      expect(mocks.query).not.toHaveBeenCalled();
    }
  );

  test("refuses actions from the previous actor before a rerender", async () => {
    serve(grant());
    renderOverview();
    await screen.findByText("SELECT 'one'");
    mocks.currentUser = { ...mocks.currentUser, email: "bob@example.com" };
    fireEvent.click(
      screen.getByRole("button", { name: "sql-editor.landing.open-query" })
    );
    fireEvent.click(
      screen.getByRole("button", { name: "sql-editor.landing.view-all" })
    );
    fireEvent.click(
      screen.getByRole("button", { name: "sql-editor.request-access-grant" })
    );
    expect(getSQLEditorTabsState().openTmpTabList).toHaveLength(0);
    expect(mocks.search).toHaveBeenCalledOnce();
    expect(mocks.openSidebar).not.toHaveBeenCalled();
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  test("does not reveal a response when the workspace changes before React rerenders", async () => {
    const pending = deferred<ReturnType<typeof response>>();
    mocks.search.mockReturnValueOnce(pending.promise);
    renderOverview();
    mocks.workspace = "workspaces/replaced";
    await act(async () => pending.resolve(response([grant("private")])));
    expect(screen.queryByText("SELECT 'private'")).toBeNull();
    expect(mocks.batchHydrate).not.toHaveBeenCalled();
  });

  test("removes loaded rows and the request drawer immediately on an identity switch", async () => {
    serve(grant("old"));
    const view = renderOverview();
    await screen.findByText("SELECT 'old'");
    fireEvent.click(
      screen.getByRole("button", { name: "sql-editor.request-access-grant" })
    );
    mocks.currentUser = { ...mocks.currentUser, email: "bob@example.com" };
    const pending = deferred<ReturnType<typeof response>>();
    mocks.search.mockReturnValue(pending.promise);
    view.rerender(
      <WelcomeAccessGrants project={project} onViewAll={mocks.openSidebar} />
    );
    expect(screen.queryByText("SELECT 'old'")).toBeNull();
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(screen.getByRole("status").textContent).toBe("common.loading");
    await act(async () => pending.resolve(response()));
  });

  test("refuses a freshly revoked grant without hydrating targets or opening a tab", async () => {
    const item = grant();
    serve(item);
    renderOverview();
    await screen.findByText("SELECT 'one'");
    mocks.search.mockResolvedValue(
      response([{ ...item, status: AccessGrant_Status.REVOKED }])
    );
    fireEvent.click(
      screen.getByRole("button", { name: "sql-editor.landing.open-query" })
    );
    await screen.findByText("sql-editor.landing.open-query-error");
    expect(screen.getByRole("alert")).toHaveClass("border-error/40");
    expect(mocks.hydrate).not.toHaveBeenCalled();
    expect(getSQLEditorTabsState().openTmpTabList).toHaveLength(0);
  });

  test.each([
    { targets: [] },
    { targets: ["invalid-target"] },
    { targets: ["projects/other/instances/main/databases/orders"] },
    { targets: ["instances/main/databases/orders/tables/items"] },
  ])(
    "does not offer open query for invalid targets $targets",
    async ({ targets }) => {
      serve(grant("invalid", { targets }));
      renderOverview();
      await screen.findByText("SELECT 'invalid'");
      expect(
        screen.queryByRole("button", { name: "sql-editor.landing.open-query" })
      ).toBeNull();
    }
  );

  test.each([
    "identity",
    "project",
    "deadline",
    "revocation",
    "target",
    "query",
  ])(
    "refuses an open query invalidated by %s during hydration",
    async (change) => {
      const item = grant();
      serve(item);
      const hydration =
        deferred<ReturnType<typeof create<typeof DatabaseSchema$>>>();
      mocks.hydrate.mockReturnValue(hydration.promise);
      renderOverview();
      await screen.findByText("SELECT 'one'");
      fireEvent.click(
        screen.getByRole("button", { name: "sql-editor.landing.open-query" })
      );
      await waitFor(() => expect(mocks.hydrate).toHaveBeenCalledOnce());
      if (change === "identity") mocks.workspace = "workspaces/replaced";
      if (change === "project") mocks.editorProject = "projects/other";
      if (change === "deadline")
        mocks.grants[item.name] = {
          ...item,
          expiration: {
            case: "expireTime",
            value: timestampFromMs(Date.now() - 1),
          },
        };
      if (change === "revocation")
        mocks.grants[item.name] = {
          ...item,
          status: AccessGrant_Status.REVOKED,
        };
      if (change === "query")
        mocks.grants[item.name] = { ...item, query: "SELECT 'changed'" };
      await act(async () =>
        hydration.resolve(
          create(DatabaseSchema$, {
            name: item.targets[0],
            project: change === "target" ? "projects/other" : project.name,
          })
        )
      );
      expect(getSQLEditorTabsState().openTmpTabList).toHaveLength(0);
      expect(mocks.emit).not.toHaveBeenCalled();
    }
  );

  test("updates expiration at the active deadline without a manual refresh", async () => {
    vi.useFakeTimers();
    const item = grant("brief", {
      expiration: {
        case: "expireTime",
        value: timestampFromMs(Date.now() + 2_000),
      },
    });
    serve(item);
    renderOverview();
    await act(async () => {});
    expect(
      screen.getByRole("button", { name: "sql-editor.landing.open-query" })
    ).toBeTruthy();
    advanceSeconds(2);
    expect(
      screen.queryByRole("button", { name: "sql-editor.landing.open-query" })
    ).toBeNull();
    advanceSeconds(1);
    expect(screen.getByText("Expired")).toBeTruthy();
  });
});
