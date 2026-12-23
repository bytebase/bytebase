import { matchRoutes, type RouteObject } from "react-router";
import { describe, expect, it } from "vitest";
import {
  PROJECT_V1_ROUTE_DETAIL,
  PROJECT_V1_ROUTE_ISSUES,
  PROJECT_V1_ROUTE_PLAN_DETAIL_SPECS,
  SQL_EDITOR_DATABASE_MODULE,
  WORKSPACE_ROUTE_404,
  WORKSPACE_ROUTE_MCP,
} from "@/app/router/handles";
import { setDevSqlReviewVersion } from "@/utils/featureGates";
import { buildReactRoute } from "./index";
import { routes } from "./routes";
import { sqlEditorRoutes } from "./routes/sqlEditor";

// Guardrail for the "blank body" route bug class. react-router renders a bare
// `{ path, handle }` leaf (no `element`/`lazy`/`Component`) as an empty
// `<Outlet/>`, so the page shows nothing. A leaf must therefore either render
// something or redirect:
//   - `lazy` / `element` / `Component` — renders a page
//   - `loader` — performs a (typically param-aware) redirect()
//   - an ancestor flagged `handle.layoutAsPage` — the ancestor renders the
//     content itself and the child Outlet is intentionally empty (SQL Editor)
//   - `handle.guardRedirect` — `rootGuard` always redirects this route (the
//     dynamic workspace-root "/" redirect that can't be a static <Navigate>)
// Any new bare leaf that doesn't fit one of these will fail this test instead
// of silently shipping a blank page.

type RouteHandle = {
  name?: string;
  layoutAsPage?: boolean;
  guardRedirect?: boolean;
};

function joinPath(parent: string, child: string): string {
  if (!child) return parent || "/";
  const left = parent.endsWith("/") ? parent.slice(0, -1) : parent;
  const right = child.startsWith("/") ? child : `/${child}`;
  return `${left}${right}` || "/";
}

function collectBareLeaves(
  list: RouteObject[],
  parentPath = "",
  underLayoutAsPage = false
): string[] {
  const bare: string[] = [];
  for (const route of list) {
    const handle = route.handle as RouteHandle | undefined;
    const segment = route.path ?? "";
    const fullPath = route.path?.startsWith("/")
      ? segment
      : joinPath(parentPath, segment);
    const layoutAsPage = underLayoutAsPage || handle?.layoutAsPage === true;
    const children = route.children;
    const isLeaf = !children || children.length === 0;
    if (isLeaf) {
      const rendersOrRedirects =
        Boolean(route.lazy) ||
        Boolean(route.element) ||
        Boolean(route.Component) ||
        Boolean(route.loader) ||
        layoutAsPage ||
        handle?.guardRedirect === true;
      if (!rendersOrRedirects) {
        bare.push(
          `${fullPath || "(index)"} [name=${handle?.name ?? "unnamed"}]`
        );
      }
    } else {
      bare.push(...collectBareLeaves(children, fullPath, layoutAsPage));
    }
  }
  return bare;
}

describe("workspace root", () => {
  // The redirect for "/" is decided by `rootGuard` in the index route's loader,
  // not by a static <Navigate>. `login()` and `signup()` rely on that seam:
  // they navigate to "/" and expect the guard to resolve the real destination.
  // Lose the loader and an EDITOR workspace silently lands on the landing page,
  // which is the customer bug this guards.
  it("matches an index route carrying a loader", () => {
    const matched = matchRoutes(routes, "/");
    const leaf = matched?.at(-1)?.route;

    expect(leaf).toBeDefined();
    expect(typeof leaf?.loader).toBe("function");
  });
});

describe("SQL review V1 pages", () => {
  it.each([
    "/sql-review/new",
    "/sql-review/a-policy",
  ])("%s sends SQL Review V2 to the SQL review page", (path) => {
    const leaf = matchRoutes(routes, path)?.at(-1)?.route;
    const leave = leaf?.loader as () => Response | null;

    expect(leave()?.headers.get("Location")).toBe("/sql-review");
    setDevSqlReviewVersion("v1");
    try {
      expect(leave()).toBeNull();
    } finally {
      setDevSqlReviewVersion("v2");
    }
  });
});

describe("MCP integration route", () => {
  it("does not require settings access to open the setup page", () => {
    const matches = matchRoutes(routes, "/integration/mcp");
    const route = buildReactRoute(
      { pathname: "/integration/mcp", search: "", hash: "" },
      (matches ?? []).map((match) => ({ handle: match.route.handle })),
      {}
    );

    expect(route.name).toBe(WORKSPACE_ROUTE_MCP);
    expect(route.requiredPermissions).toEqual([]);
  });
});

describe("react route table reachability", () => {
  it("renders Project Home at the project root while preserving the Issues route", () => {
    const home = matchRoutes(routes, "/projects/orders")?.at(-1)?.route;
    const issues = matchRoutes(routes, "/projects/orders/issues")?.at(-1)?.route;
    expect((home?.handle as { name?: string })?.name).toBe(
      PROJECT_V1_ROUTE_DETAIL
    );
    expect(home?.lazy).toBeTypeOf("function");
    expect(home?.element).toBeUndefined();
    const homeMatches = matchRoutes(routes, "/projects/orders") ?? [];
    const homeRoute = buildReactRoute(
      { pathname: "/projects/orders", search: "", hash: "" },
      homeMatches.map((match) => ({ handle: match.route.handle })),
      { projectId: "orders" }
    );
    expect(homeRoute.requiredPermissions).toEqual(["bb.projects.get"]);
    expect((issues?.handle as { name?: string })?.name).toBe(
      PROJECT_V1_ROUTE_ISSUES
    );
  });

  it("opens the database editor URL without standing query access", () => {
    const pathname = "/sql-editor/projects/orders/instances/prod/databases/app";
    const matches = matchRoutes(routes, pathname) ?? [];
    const route = buildReactRoute(
      { pathname, search: "", hash: "" },
      matches.map((match) => ({ handle: match.route.handle })),
      matches.at(-1)?.params ?? {}
    );

    expect(route.name).toBe(SQL_EDITOR_DATABASE_MODULE);
    expect(route.requiredPermissions).toEqual([
      "bb.projects.get",
      "bb.databases.list",
      "bb.projects.getIamPolicy",
    ]);
  });

  it("marks SQL Editor layout leaves with an explicit null element", () => {
    const children = sqlEditorRoutes[0].children ?? [];

    expect(children.length).toBeGreaterThan(0);
    for (const route of children) {
      expect(route).toHaveProperty("element", null);
    }
  });

  it("every leaf route renders something or redirects (no blank-body bare leaves)", () => {
    expect(collectBareLeaves(routes)).toEqual([]);
  });

  it("the root route declares an errorElement so render crashes show a recovery page", () => {
    // Without this, any uncaught render error anywhere in the app shows
    // react-router's developer-facing default error screen (raw minified
    // stack, "Hey developer" hint) — see issue #20575.
    expect(routes[0].errorElement).toBeTruthy();
  });

  it("dashboard pages sit behind a layout-seam errorElement below BodyLayout", () => {
    // The seam must be a pathless route BELOW BodyLayout: an errorElement
    // ON the layout route would replace the layout (sidebar and all) when
    // a page crashes, instead of rendering the panel in the content area.
    const dashboardRoot = routes[0].children?.find((r) => r.path === "/");
    expect(dashboardRoot).toBeDefined();
    const bodyLayoutRoute = dashboardRoot!.children?.find((r) => r.path === "");
    expect(bodyLayoutRoute).toBeDefined();
    const seam = bodyLayoutRoute!.children?.[0];
    expect(seam?.path).toBeUndefined();
    expect(seam?.errorElement).toBeTruthy();
    expect(seam?.children?.length).toBeGreaterThan(0);
  });

  it.each([
    "/projects/db333/rollouts/605",
    "/projects/db333/data-export",
    "/sql-editor/does-not-exist",
  ])("matches unknown URL %s to the dedicated 404 catch-all route", (path) => {
    const matched = matchRoutes(routes, path);
    const leafRoute = matched?.at(-1)?.route;
    const leafHandle = leafRoute?.handle as { name?: string } | undefined;

    expect(leafHandle?.name).toBe(WORKSPACE_ROUTE_404);
    expect(leafRoute?.loader).toBeTypeOf("function");
  });

  it("keeps the specs collection as a selection-only plan-detail route", () => {
    const path = "/projects/p/plans/1/specs";
    const matched = matchRoutes(routes, path);
    const leaf = matched?.at(-1);
    expect((leaf?.route.handle as { name?: string })?.name).toBe(
      PROJECT_V1_ROUTE_PLAN_DETAIL_SPECS
    );
    expect(leaf?.route.loader).toBeUndefined();
  });
});
