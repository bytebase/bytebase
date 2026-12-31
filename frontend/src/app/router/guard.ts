import { redirect } from "react-router";
import { hasWorkspaceSetupDraft } from "@/modules/workspace-setup-guide/selection";
import { readWorkspaceSetupFinished } from "@/modules/workspace-setup-guide/setup";
import { useAppStore } from "@/stores/app";
import { PresetRoleType } from "@/types/iam/role";
import { DatabaseChangeMode } from "@/types/proto-es/v1/setting_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import {
  storageKeyRecentVisit,
  workspaceCacheScope,
} from "@/utils/storage-keys";
import {
  ACCOUNT_ROUTE,
  AUTH_2FA_SETUP_MODULE,
  AUTH_MFA_MODULE,
  AUTH_OAUTH_CALLBACK_MODULE,
  AUTH_OIDC_CALLBACK_MODULE,
  AUTH_PASSWORD_FORGOT_MODULE,
  AUTH_PASSWORD_RESET_MODULE,
  AUTH_SETUP_MODULE,
  AUTH_SIGNIN_MODULE,
  AUTH_SIGNUP_MODULE,
  DATABASE_ROUTE_DASHBOARD,
  ENVIRONMENT_V1_ROUTE_DASHBOARD,
  INSTANCE_ROUTE_DASHBOARD,
  OAUTH2_CONSENT_MODULE,
  PROJECT_V1_ROUTE_DASHBOARD,
  SETTING_ROUTE,
  SQL_EDITOR_HOME_MODULE,
  WORKSPACE_ROOT_MODULE,
  WORKSPACE_ROUTE_403,
  WORKSPACE_ROUTE_404,
  WORKSPACE_ROUTE_CHOOSE_PROJECT,
  WORKSPACE_ROUTE_IDENTITY_PROVIDER_DETAIL,
  WORKSPACE_ROUTE_IDENTITY_PROVIDERS,
  WORKSPACE_ROUTE_LANDING,
} from "./handles";
import { resolvePath } from "./navigation";

const SIGNIN_QUERY_PARAMS = [
  "idp",
  "workspace",
  "email",
  "token",
  "invitation",
] as const;

// Auth/landing route names that don't require an authenticated session.
export function isAuthRelatedRoute(routeName: string): boolean {
  return [
    AUTH_SIGNIN_MODULE,
    AUTH_SIGNUP_MODULE,
    AUTH_MFA_MODULE,
    AUTH_PASSWORD_RESET_MODULE,
    AUTH_PASSWORD_FORGOT_MODULE,
    AUTH_OAUTH_CALLBACK_MODULE,
    AUTH_OIDC_CALLBACK_MODULE,
  ].includes(routeName);
}

function stripSigninQueryParams(fullPath: string): string {
  const url = new URL(fullPath, window.location.origin);
  for (const param of SIGNIN_QUERY_PARAMS) {
    url.searchParams.delete(param);
  }
  return url.pathname + url.search + url.hash;
}

export function buildSigninRedirectQuery(url: URL): Record<string, string> {
  const query: Record<string, string> = {};
  // Forward signin-only query params (consumed by the signin page).
  for (const param of SIGNIN_QUERY_PARAMS) {
    const value = url.searchParams.get(param);
    if (value) query[param] = value;
  }
  const fullPath = url.pathname + url.search + url.hash;
  // Set redirect if not root and not already set; strip signin-only params.
  if (fullPath !== "/" && !url.searchParams.get("redirect")) {
    query["redirect"] = stripSigninQueryParams(fullPath);
  }
  return query;
}

export async function workspaceSetupGuard(url: URL): Promise<Response | null> {
  const store = useAppStore.getState();
  if (!store.isLoggedIn()) {
    return null;
  }

  try {
    await Promise.all([
      store.fetchServerInfo(),
      store.fetchWorkspaceIamPolicy(true),
    ]);
  } catch {
    return redirect(resolvePath(WORKSPACE_ROUTE_LANDING));
  }
  const setupFinished = readWorkspaceSetupFinished(
    store.currentUser?.workspace ?? store.serverInfo?.workspace ?? ""
  );
  if (store.isSaaSMode() && setupFinished === false) {
    return null;
  }
  // Finish adds its invitees before it ends, so an admin whose setup is
  // still in this browser comes back to it though others have joined.
  const resumesSetup = () => {
    const name = store.currentUser?.name;
    return (
      !!name &&
      store.getWorkspaceRolesByName(name).has(PresetRoleType.WORKSPACE_ADMIN) &&
      hasWorkspaceSetupDraft()
    );
  };
  if (
    (!store.isSaaSMode() || setupFinished === undefined) &&
    (store.enableOnboarding() || resumesSetup())
  ) {
    return null;
  }

  const redirectParam = url.searchParams.get("redirect");
  const target =
    redirectParam?.startsWith("/") &&
    !redirectParam.startsWith("//") &&
    !redirectParam.includes("\\")
      ? redirectParam
      : resolvePath(WORKSPACE_ROUTE_LANDING);
  return redirect(target);
}

// Route-name prefixes that an authenticated user may always access.
const ALLOWED_ROUTE_PATTERNS = [
  ACCOUNT_ROUTE,
  ENVIRONMENT_V1_ROUTE_DASHBOARD,
  INSTANCE_ROUTE_DASHBOARD,
  PROJECT_V1_ROUTE_DASHBOARD,
  DATABASE_ROUTE_DASHBOARD,
  SETTING_ROUTE,
  "workspace",
  "sql-editor",
];

// Resolve the redirect target for the bare workspace root ("/"). The root path
// has no page of its own:
//   - EDITOR change-mode workspaces go to the SQL Editor home
//   - otherwise the user's last meaningful visit, if any
//   - falling back to the project chooser
// It reads `appFeatures`, so every caller that navigates here must have loaded
// the workspace profile first:
// `main.ts` awaits it before mounting when the boot already had a session, and
// `login()`/`signup()` await it before navigating when it did not (a signed-out
// boot cannot load it, the setting is authenticated-only). Miss that and an
// EDITOR workspace silently falls through to the project chooser. This loader
// resolves synchronously (see AppRoot), so it does not fetch the profile
function resolveRootRedirect(
  store: ReturnType<typeof useAppStore.getState>
): string {
  if (
    store.appFeatures["bb.feature.database-change-mode"] ===
    DatabaseChangeMode.EDITOR
  ) {
    return resolvePath(SQL_EDITOR_HOME_MODULE);
  }
  return readLastVisit(store) ?? resolvePath(WORKSPACE_ROUTE_CHOOSE_PROJECT);
}

// Read the most-recent visited path from the per-user recent-visit list in
// localStorage (same scoped key + JSON format as `useRecentVisit`).
function readLastVisit(
  store: ReturnType<typeof useAppStore.getState>
): string | undefined {
  try {
    const key = storageKeyRecentVisit(
      workspaceCacheScope(
        store.isSaaSMode(),
        store.currentUser?.workspace ?? ""
      ),
      store.currentUser?.email ?? ""
    );
    const raw = localStorage.getItem(key);
    const list = raw ? JSON.parse(raw) : [];
    return Array.isArray(list)
      ? list.find(
          (path) =>
            typeof path === "string" &&
            path.startsWith("/") &&
            !path.startsWith("//") &&
            !path.includes("\\") &&
            isMeaningfulVisit(path)
        )
      : undefined;
  } catch {
    return undefined;
  }
}

// Ignore root-ish / transient paths so we don't redirect "/" back to itself or
// to a route that itself redirects.
function isMeaningfulVisit(path: string): boolean {
  return !(
    path === "" ||
    path === "/" ||
    path.startsWith("?") ||
    path.startsWith("#") ||
    path.startsWith("/?") ||
    path.startsWith("/#") ||
    path.startsWith("/403") ||
    path.startsWith("/404") ||
    path.startsWith("/choose-project") ||
    path.startsWith("/sql-editor")
  );
}

/**
 * Runs as the react-router root-route loader: the root `.tsx` loader resolves
 * the matched leaf route's `handle.name` (via `matchRoutes`) and calls this.
 * Returns a `redirect()` Response to navigate elsewhere, or `null` to allow the
 * navigation. Session state is read from the app store (the single source of
 * truth).
 */
export function rootGuard({
  name,
  url,
}: {
  name: string | undefined;
  url: URL;
}): Response | null {
  const toName = name ?? "";

  // Error pages can be accessed directly.
  if (
    (toName === WORKSPACE_ROUTE_403 &&
      url.pathname === resolvePath(WORKSPACE_ROUTE_403)) ||
    (toName === WORKSPACE_ROUTE_404 &&
      url.pathname === resolvePath(WORKSPACE_ROUTE_404))
  ) {
    return null;
  }
  // Auth callbacks can be accessed directly.
  if (
    toName === AUTH_OAUTH_CALLBACK_MODULE ||
    toName === AUTH_OIDC_CALLBACK_MODULE
  ) {
    return null;
  }
  // OAuth2 consent requires login but must not redirect away.
  if (toName === OAUTH2_CONSENT_MODULE) {
    return null;
  }

  const store = useAppStore.getState();
  const isLoggedIn = store.isLoggedIn();

  if (
    toName === AUTH_SIGNUP_MODULE &&
    store.authenticationInfo?.restriction?.disallowSignup
  ) {
    return redirect(
      resolvePath(AUTH_SIGNIN_MODULE, {
        query: Object.fromEntries(url.searchParams),
      })
    );
  }

  // Allow 2FA setup / password reset / workspace setup for logged-in users.
  if (
    isLoggedIn &&
    (toName === AUTH_2FA_SETUP_MODULE ||
      toName === AUTH_PASSWORD_RESET_MODULE ||
      toName === AUTH_SETUP_MODULE)
  ) {
    return null;
  }

  // If logged in and trying to access auth pages, redirect to the main app.
  if (
    isAuthRelatedRoute(toName) &&
    isLoggedIn &&
    !store.unauthenticatedOccurred
  ) {
    const relayState = url.searchParams.get("relay_state") ?? undefined;
    const redirectParam = url.searchParams.get("redirect") ?? undefined;
    let target = "/";
    // Validate relay_state to prevent open redirect: relative URLs only,
    // reject protocol-relative (//).
    if (
      relayState &&
      relayState.startsWith("/") &&
      !relayState.startsWith("//")
    ) {
      target = relayState;
    } else if (redirectParam) {
      target = redirectParam;
    }
    return redirect(target);
  }

  // Auth pages: reset caches and allow access.
  if (isAuthRelatedRoute(toName)) {
    store.resetDatabases();
    store.resetInstances();
    store.resetProjects();
    return null;
  }

  // Require authentication for all other pages.
  if (!isLoggedIn) {
    return redirect(
      resolvePath(AUTH_SIGNIN_MODULE, {
        query: buildSigninRedirectQuery(url),
      })
    );
  }

  // Enforce 2FA setup if required.
  const profile = store.getWorkspaceProfile();
  if (
    store.hasFeature(PlanFeature.FEATURE_TWO_FA) &&
    profile.requireMfa &&
    store.currentUser &&
    !store.currentUser.mfaEnabled &&
    toName !== AUTH_2FA_SETUP_MODULE
  ) {
    return redirect(resolvePath(AUTH_2FA_SETUP_MODULE));
  }

  // Enforce password reset if required.
  if (store.requireResetPassword() && toName !== AUTH_PASSWORD_RESET_MODULE) {
    return redirect(resolvePath(AUTH_PASSWORD_RESET_MODULE));
  }

  if (
    store.isSaaSMode() &&
    readWorkspaceSetupFinished(
      store.currentUser?.workspace ?? store.serverInfo?.workspace ?? ""
    ) === false
  ) {
    return redirect(resolvePath(AUTH_SETUP_MODULE));
  }

  // The bare workspace root ("/") has no page, so always redirect.
  if (toName === WORKSPACE_ROOT_MODULE) {
    return redirect(resolveRootRedirect(store));
  }

  if (
    store.isSaaSMode() &&
    (toName === WORKSPACE_ROUTE_IDENTITY_PROVIDERS ||
      toName === WORKSPACE_ROUTE_IDENTITY_PROVIDER_DETAIL)
  ) {
    return redirect(resolvePath(WORKSPACE_ROUTE_404));
  }

  // Allow access to main application routes.
  if (ALLOWED_ROUTE_PATTERNS.some((pattern) => toName.startsWith(pattern))) {
    return null;
  }

  // An unnamed matched route (layout / redirect shell) is allowed — react
  // router only ran this loader because a route matched the URL.
  if (!toName) {
    return null;
  }

  // Fallback: unknown named route → 404.
  return redirect(resolvePath(WORKSPACE_ROUTE_404));
}
