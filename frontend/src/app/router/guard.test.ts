import { matchRoutes, RouterContextProvider } from "react-router";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { DatabaseChangeMode } from "@/types/proto-es/v1/setting_service_pb";

// Configurable fake session, controlled per test.
const session = {
  isLoggedIn: false,
  unauthenticatedOccurred: false,
  requireResetPassword: false,
  requireMfa: false,
  hasTwoFa: false,
  isSaaSMode: false,
  disallowSignup: false,
  enableOnboarding: false,
  currentUser: undefined as { mfaEnabled: boolean; name?: string } | undefined,
  workspaceAdmin: false,
  workspaceSetupFinished: undefined as boolean | undefined,
  workspaceSetupDraft: false,
  // Mirrors the store default: PIPELINE until the workspace profile loads.
  databaseChangeMode: DatabaseChangeMode.PIPELINE,
};

const resets = {
  resetDatabases: vi.fn(),
  resetInstances: vi.fn(),
  resetProjects: vi.fn(),
};

const workspaceSetup = {
  fetchServerInfo: vi.fn<() => Promise<unknown>>(),
  fetchWorkspaceIamPolicy: vi.fn<() => Promise<unknown>>(),
};

vi.mock("@/stores/app", () => ({
  useAppStore: {
    getState: () => ({
      isLoggedIn: () => session.isLoggedIn,
      unauthenticatedOccurred: session.unauthenticatedOccurred,
      requireResetPassword: () => session.requireResetPassword,
      getWorkspaceProfile: () => ({ requireMfa: session.requireMfa }),
      hasFeature: () => session.hasTwoFa,
      isSaaSMode: () => session.isSaaSMode,
      enableOnboarding: () => session.enableOnboarding,
      getWorkspaceRolesByName: () =>
        new Set(session.workspaceAdmin ? ["roles/workspaceAdmin"] : []),
      fetchServerInfo: workspaceSetup.fetchServerInfo,
      fetchWorkspaceIamPolicy: workspaceSetup.fetchWorkspaceIamPolicy,
      authenticationInfo: {
        restriction: { disallowSignup: session.disallowSignup },
      },
      currentUser: session.currentUser,
      appFeatures: {
        "bb.feature.database-change-mode": session.databaseChangeMode,
      },
      ...resets,
    }),
  },
}));

vi.mock("@/modules/workspace-setup-guide/setup", () => ({
  readWorkspaceSetupFinished: () => session.workspaceSetupFinished,
}));

vi.mock("@/modules/workspace-setup-guide/selection", () => ({
  hasWorkspaceSetupDraft: () => session.workspaceSetupDraft,
}));

import { buildSigninRedirectQuery, rootGuard } from "./guard";
import {
  ACCOUNT_ROUTE,
  ACCOUNT_ROUTE_TWO_FACTOR,
  AUTH_2FA_SETUP_MODULE,
  AUTH_OAUTH_CALLBACK_MODULE,
  AUTH_PASSWORD_RESET_MODULE,
  AUTH_SETUP_MODULE,
  AUTH_SIGNIN_MODULE,
  AUTH_SIGNUP_MODULE,
  PROJECT_V1_ROUTE_DASHBOARD,
  SQL_EDITOR_HOME_MODULE,
  WORKSPACE_ROOT_MODULE,
  WORKSPACE_ROUTE_404,
  WORKSPACE_ROUTE_CHOOSE_PROJECT,
  WORKSPACE_ROUTE_LANDING,
} from "./handles";
import { setRouteNameIndex } from "./navigation";
import { routes } from "./routes";

beforeEach(() => {
  session.isLoggedIn = false;
  session.unauthenticatedOccurred = false;
  session.requireResetPassword = false;
  session.requireMfa = false;
  session.hasTwoFa = false;
  session.isSaaSMode = false;
  session.disallowSignup = false;
  session.enableOnboarding = false;
  session.currentUser = undefined;
  session.workspaceAdmin = false;
  session.workspaceSetupFinished = undefined;
  session.workspaceSetupDraft = false;
  session.databaseChangeMode = DatabaseChangeMode.PIPELINE;
  vi.clearAllMocks();
  workspaceSetup.fetchServerInfo.mockResolvedValue({});
  workspaceSetup.fetchWorkspaceIamPolicy.mockResolvedValue({});
  setRouteNameIndex(
    new Map<string, string>([
      [AUTH_SIGNIN_MODULE, "/auth"],
      [AUTH_2FA_SETUP_MODULE, "/auth/2fa-setup"],
      [AUTH_PASSWORD_RESET_MODULE, "/auth/password-reset"],
      [AUTH_SETUP_MODULE, "/auth/setup"],
      [WORKSPACE_ROUTE_404, "/404"],
      [SQL_EDITOR_HOME_MODULE, "/sql-editor"],
      [WORKSPACE_ROUTE_LANDING, "/landing"],
      [WORKSPACE_ROUTE_CHOOSE_PROJECT, "/choose-project"],
    ])
  );
});

const loc = (location: (typeof window)["location"] | undefined) => location;
void loc; // keep TS happy if unused

function run(name: string | undefined, path: string) {
  return rootGuard({ name, url: new URL(`https://app.example.com${path}`) });
}

function location(result: Response | null): string | null {
  return result instanceof Response ? result.headers.get("Location") : null;
}

async function runCatchAllLoader(path: string): Promise<Response> {
  const matched = matchRoutes(routes, path);
  const leafRoute = matched?.at(-1)?.route;
  if (typeof leafRoute?.loader !== "function") {
    throw new Error(`No loader matched ${path}`);
  }
  const url = new URL(`https://app.example.com${path}`);
  return leafRoute.loader({
    request: new Request(url),
    url,
    pattern: "*",
    params: {},
    context: new RouterContextProvider(),
  }) as Response | Promise<Response>;
}

async function runWorkspaceSetupLoader(
  path = "/auth/setup"
): Promise<Response | null> {
  const matched = matchRoutes(routes, path);
  const leafRoute = matched?.at(-1)?.route;
  if (typeof leafRoute?.loader !== "function") {
    return null;
  }
  const url = new URL(`https://app.example.com${path}`);
  return leafRoute.loader({
    request: new Request(url),
    url,
    pattern: "/auth/setup",
    params: {},
    context: new RouterContextProvider(),
  }) as Response | null | Promise<Response | null>;
}

describe("rootGuard", () => {
  test("error page is allowed directly", () => {
    expect(run(WORKSPACE_ROUTE_404, "/404")).toBeNull();
  });

  test("root sends an EDITOR workspace to the SQL Editor", () => {
    session.isLoggedIn = true;
    session.databaseChangeMode = DatabaseChangeMode.EDITOR;

    expect(location(run(WORKSPACE_ROOT_MODULE, "/"))).toBe("/sql-editor");
  });

  // Documents why `login()` must load the workspace profile before it
  // navigates: this guard cannot tell "not loaded" from "PIPELINE", and the
  // last-visit fallback ignores /sql-editor, so an EDITOR workspace whose
  // profile is still unloaded lands here instead of the editor.
  test("root falls back to the project chooser while the workspace profile is unloaded", () => {
    session.isLoggedIn = true;
    session.databaseChangeMode = DatabaseChangeMode.PIPELINE;

    expect(location(run(WORKSPACE_ROOT_MODULE, "/"))).toBe("/choose-project");
  });

  test("restores the previous dashboard visit after editor or transient entries", () => {
    session.isLoggedIn = true;
    const read = vi
      .spyOn(Storage.prototype, "getItem")
      .mockReturnValue(
        JSON.stringify([
          "/sql-editor/projects/billing",
          "/choose-project",
          "/projects/checkout",
          "/issues",
        ])
      );
    try {
      expect(location(run(WORKSPACE_ROOT_MODULE, "/"))).toBe(
        "/projects/checkout"
      );
    } finally {
      read.mockRestore();
    }
  });

  test("logged-out user on an unknown URL matched by the 404 catch-all is redirected to signin", () => {
    const target = location(run(WORKSPACE_ROUTE_404, "/ioewjfiwoejf"));
    expect(target).toBe("/auth?redirect=%2Fioewjfiwoejf");
  });

  test("logged-out catch-all route loader redirects to signin before 404", async () => {
    const response = await runCatchAllLoader("/ioewjfiwoejf");
    expect(response.headers.get("Location")).toBe(
      "/auth?redirect=%2Fioewjfiwoejf"
    );
  });

  test("logged-in catch-all route loader redirects to 404", async () => {
    session.isLoggedIn = true;
    const response = await runCatchAllLoader("/ioewjfiwoejf");
    expect(response.headers.get("Location")).toBe("/404");
  });

  test("/auth/admin matches the catch-all route", () => {
    const matched = matchRoutes(routes, "/auth/admin");
    const leafRoute = matched?.at(-1)?.route;
    const handle = leafRoute?.handle as { name?: string } | undefined;
    expect(handle?.name).toBe(WORKSPACE_ROUTE_404);
  });

  test("the legacy /setup path is no longer a setup route", () => {
    const matched = matchRoutes(routes, "/setup");
    const leafRoute = matched?.at(-1)?.route;
    const handle = leafRoute?.handle as { name?: string } | undefined;

    expect(handle?.name).toBe(WORKSPACE_ROUTE_404);
  });

  test("matches the unified workspace setup route under /auth", () => {
    const matched = matchRoutes(routes, "/auth/setup");

    expect(matched?.at(-1)?.route.handle).toEqual({ name: "auth.setup" });
  });

  test("allows the sole workspace admin to enter workspace setup", async () => {
    session.isLoggedIn = true;
    session.enableOnboarding = true;

    expect(await runWorkspaceSetupLoader()).toBeNull();
  });

  test("ignores the SaaS setup marker for self-host onboarding", async () => {
    session.isLoggedIn = true;
    session.enableOnboarding = true;
    session.workspaceSetupFinished = true;

    expect(await runWorkspaceSetupLoader()).toBeNull();
  });

  test("lets a workspace admin back into the setup draft this browser holds once others have joined", async () => {
    session.isLoggedIn = true;
    session.currentUser = { mfaEnabled: false, name: "users/ed@example.com" };
    session.workspaceAdmin = true;
    session.workspaceSetupDraft = true;

    expect(await runWorkspaceSetupLoader()).toBeNull();
  });

  test("keeps a workspace admin with no setup draft out once others have joined", async () => {
    session.isLoggedIn = true;
    session.currentUser = { mfaEnabled: false, name: "users/ed@example.com" };
    session.workspaceAdmin = true;

    expect(location(await runWorkspaceSetupLoader())).toBe("/landing");
  });

  test("keeps an account that is not a workspace admin out of a setup draft", async () => {
    session.isLoggedIn = true;
    session.currentUser = { mfaEnabled: false, name: "users/ed@example.com" };
    session.workspaceSetupDraft = true;

    expect(location(await runWorkspaceSetupLoader())).toBe("/landing");
  });

  test("redirects an ineligible user away from workspace setup", async () => {
    session.isLoggedIn = true;

    expect(location(await runWorkspaceSetupLoader())).toBe("/landing");
  });

  test("refreshes the member count before checking setup eligibility", async () => {
    session.isLoggedIn = true;
    session.enableOnboarding = true;
    workspaceSetup.fetchServerInfo.mockImplementation(async () => {
      session.enableOnboarding = false;
      return {};
    });

    expect(location(await runWorkspaceSetupLoader())).toBe("/landing");
  });

  test("preserves a valid setup redirect for an ineligible user", async () => {
    session.isLoggedIn = true;

    expect(
      location(
        await runWorkspaceSetupLoader(
          "/auth/setup?redirect=%2Fprojects%2Fexample"
        )
      )
    ).toBe("/projects/example");
  });

  test("rejects an external setup redirect for an ineligible user", async () => {
    session.isLoggedIn = true;

    expect(
      location(
        await runWorkspaceSetupLoader(
          "/auth/setup?redirect=https%3A%2F%2Fexample.com"
        )
      )
    ).toBe("/landing");
  });

  test("rejects a same-origin full URL setup redirect", async () => {
    session.isLoggedIn = true;

    expect(
      location(
        await runWorkspaceSetupLoader(
          "/auth/setup?redirect=https%3A%2F%2Fapp.example.com%2Fprojects%2Fexample"
        )
      )
    ).toBe("/landing");
  });

  test("rejects a backslash-normalized external setup redirect", async () => {
    session.isLoggedIn = true;

    expect(
      location(
        await runWorkspaceSetupLoader("/auth/setup?redirect=%2F%5Cevil.example")
      )
    ).toBe("/landing");
  });

  test("rejects a malformed setup redirect", async () => {
    session.isLoggedIn = true;

    expect(
      location(await runWorkspaceSetupLoader("/auth/setup?redirect=%2F%5C"))
    ).toBe("/landing");
  });

  test("redirects away from workspace setup when IAM loading fails", async () => {
    session.isLoggedIn = true;
    session.enableOnboarding = true;
    workspaceSetup.fetchWorkspaceIamPolicy.mockRejectedValue(
      new Error("policy unavailable")
    );

    expect(location(await runWorkspaceSetupLoader())).toBe("/landing");
  });

  test("oauth callback is allowed directly", () => {
    expect(run(AUTH_OAUTH_CALLBACK_MODULE, "/auth/oauth/callback")).toBeNull();
  });

  test("logged-in user on 2FA-setup route is allowed", () => {
    session.isLoggedIn = true;
    expect(run(AUTH_2FA_SETUP_MODULE, "/auth/2fa-setup")).toBeNull();
  });

  test("logged-in user on the signin route is redirected home", () => {
    session.isLoggedIn = true;
    expect(location(run(AUTH_SIGNIN_MODULE, "/auth"))).toBe("/");
  });

  test("logged-in user on signin with ?redirect goes there", () => {
    session.isLoggedIn = true;
    expect(location(run(AUTH_SIGNIN_MODULE, "/auth?redirect=/projects"))).toBe(
      "/projects"
    );
  });

  test("auth route resets caches and allows access", () => {
    expect(run(AUTH_SIGNIN_MODULE, "/auth")).toBeNull();
    expect(resets.resetDatabases).toHaveBeenCalled();
    expect(resets.resetInstances).toHaveBeenCalled();
    expect(resets.resetProjects).toHaveBeenCalled();
  });

  test("redirects to signin when signup is disallowed", () => {
    session.disallowSignup = true;

    expect(
      location(
        run(
          AUTH_SIGNUP_MODULE,
          "/auth/signup?email=alice%40example.com&invitation=invite-1"
        )
      )
    ).toBe("/auth?email=alice%40example.com&invitation=invite-1");
  });

  test("not-logged-in user is redirected to signin with a redirect query", () => {
    const target = location(run(PROJECT_V1_ROUTE_DASHBOARD, "/projects/p1"));
    expect(target).toBe("/auth?redirect=%2Fprojects%2Fp1");
  });

  test("builds signin query while stripping signin-only params from redirect", () => {
    expect(
      buildSigninRedirectQuery(
        new URL(
          "https://app.example.com/projects?idp=idp-1&email=alice%40example.com&foo=bar&invitation=invite-1#section"
        )
      )
    ).toEqual({
      idp: "idp-1",
      email: "alice@example.com",
      invitation: "invite-1",
      redirect: "/projects?foo=bar#section",
    });
  });

  test.each(["/2fa/setup", "/auth/setup"])(
    "signing in again during %s keeps only the original destination",
    (path) => {
      const url = new URL(path, "https://example.com");
      url.searchParams.set("redirect", "/projects/demo?tab=db#details");
      expect(buildSigninRedirectQuery(url)).toEqual({
        redirect: "/projects/demo?tab=db#details",
      });
      url.searchParams.set("redirect", "/auth/mfa?mfaTempToken=expired");
      expect(buildSigninRedirectQuery(url)).toEqual({});
    }
  );

  test("enforces 2FA setup when required", () => {
    session.isLoggedIn = true;
    session.hasTwoFa = true;
    session.requireMfa = true;
    session.currentUser = { mfaEnabled: false };
    expect(
      location(run(PROJECT_V1_ROUTE_DASHBOARD, "/projects/p1?tab=db#details"))
    ).toBe("/auth/2fa-setup?redirect=%2Fprojects%2Fp1%3Ftab%3Ddb%23details");
  });

  test("enforces password reset when required", () => {
    session.isLoggedIn = true;
    session.requireResetPassword = true;
    expect(location(run(PROJECT_V1_ROUTE_DASHBOARD, "/projects/p1"))).toBe(
      "/auth/password-reset?redirect=%2Fprojects%2Fp1"
    );
  });

  test("allows an authenticated user on an allowed route", () => {
    session.isLoggedIn = true;
    expect(run(PROJECT_V1_ROUTE_DASHBOARD, "/projects/p1")).toBeNull();
  });

  test.each(["/idps", "/idps/google"])(
    "keeps %s self-hosted only after sign-in",
    (path) => {
      const name = matchRoutes(routes, path)?.at(-1)?.route.handle.name;
      session.isSaaSMode = true;
      expect(location(run(name, path))).toBe(
        `/auth?redirect=${encodeURIComponent(path)}`
      );
      session.isLoggedIn = true;
      expect(location(run(name, path))).toBe("/404");
      session.isSaaSMode = false;
      expect(run(name, path)).toBeNull();
    }
  );

  test("redirects unfinished SaaS setup back to the setup route", () => {
    session.isLoggedIn = true;
    session.isSaaSMode = true;
    session.workspaceSetupFinished = false;

    expect(location(run(PROJECT_V1_ROUTE_DASHBOARD, "/projects/p1"))).toBe(
      "/auth/setup?redirect=%2Fprojects%2Fp1"
    );
  });

  test("does not gate legacy or finished SaaS workspaces", () => {
    session.isLoggedIn = true;
    session.isSaaSMode = true;

    expect(run(PROJECT_V1_ROUTE_DASHBOARD, "/projects/p1")).toBeNull();
    session.workspaceSetupFinished = true;
    expect(run(PROJECT_V1_ROUTE_DASHBOARD, "/projects/p1")).toBeNull();
  });

  test("does not apply the local setup gate to self-host", () => {
    session.isLoggedIn = true;
    session.workspaceSetupFinished = false;

    expect(run(PROJECT_V1_ROUTE_DASHBOARD, "/projects/p1")).toBeNull();
  });

  test("password reset takes priority over unfinished SaaS setup", () => {
    session.isLoggedIn = true;
    session.isSaaSMode = true;
    session.requireResetPassword = true;
    session.workspaceSetupFinished = false;

    expect(location(run(PROJECT_V1_ROUTE_DASHBOARD, "/projects/p1"))).toBe(
      "/auth/password-reset?redirect=%2Fprojects%2Fp1"
    );
  });

  test("revalidates the root guard on client-side navigation", () => {
    expect(routes[0].shouldRevalidate?.({} as never)).toBe(true);
  });

  // Personal account routes live outside the /setting tree, so they need
  // their own entry in the allowlist. Without it a full page load of /account
  // lands on 404 while in-app navigation still appears to work.
  test("allows an authenticated user on their account page", () => {
    session.isLoggedIn = true;
    expect(run(ACCOUNT_ROUTE, "/account")).toBeNull();
    expect(run(ACCOUNT_ROUTE_TWO_FACTOR, "/account/two-factor")).toBeNull();
  });

  test("unknown named route falls back to 404", () => {
    session.isLoggedIn = true;
    expect(location(run("some.unknown.route", "/whatever"))).toBe("/404");
  });

  test("unnamed matched route is allowed", () => {
    session.isLoggedIn = true;
    expect(run(undefined, "/projects/p1/some-shell")).toBeNull();
  });
});
