import type { ComponentProps } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import type { Permission } from "@/types";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  route: {
    name: "workspace.settings",
    fullPath: "/settings",
    params: {},
    query: {},
    requiredPermissions: [] as Permission[],
  },
  workspacePermissions: new Set<Permission>(),
  projectPermissions: new Set<Permission>(),
  requestRoleEnabled: true,
  loadWorkspacePermissionState: vi.fn(async () => {}),
  loadProjectIamPolicy: vi.fn(async (_project: string) => undefined),
  loadSubscription: vi.fn(async () => undefined),
}));

vi.mock("@/app/router", () => ({
  useCurrentRoute: () => mocks.route,
}));

vi.mock("@/components/FeatureBadge", () => ({
  FeatureBadge: () => <span data-testid="feature-badge" />,
}));

vi.mock("@/modules/access-control/RequestRoleSheet", () => ({
  RequestRoleSheet: () => <div data-testid="request-role-sheet" />,
}));

vi.mock("@/stores/app", () => ({
  useAppStore: (
    selector: (state: {
      currentUser: { name: string };
      roles: unknown[];
      hasFeature: (feature: PlanFeature) => boolean;
      workspacePolicy: undefined;
      projectPoliciesByName: Record<string, unknown>;
      hasWorkspacePermission: (permission: Permission) => boolean;
      hasProjectPermission: (
        _project: unknown,
        permission: Permission
      ) => boolean;
      loadWorkspacePermissionState: () => Promise<void>;
      loadProjectIamPolicy: (project: string) => Promise<undefined>;
      loadSubscription: () => Promise<undefined>;
    }) => unknown
  ) =>
    selector({
      currentUser: { name: "users/alice@example.com" },
      roles: [],
      hasFeature: (feature) =>
        feature === PlanFeature.FEATURE_REQUEST_ROLE_WORKFLOW &&
        mocks.requestRoleEnabled,
      workspacePolicy: undefined,
      projectPoliciesByName: {},
      hasWorkspacePermission: (permission) =>
        mocks.workspacePermissions.has(permission),
      hasProjectPermission: (_project, permission) =>
        mocks.workspacePermissions.has(permission) ||
        mocks.projectPermissions.has(permission),
      loadWorkspacePermissionState: mocks.loadWorkspacePermissionState,
      loadProjectIamPolicy: mocks.loadProjectIamPolicy,
      loadSubscription: mocks.loadSubscription,
    }),
}));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));

import { RoutePermissionGuardShell } from "./RoutePermissionGuardShell";

const BASIC_PERMISSIONS: Permission[] = [
  "bb.roles.list",
  "bb.workspaces.getIamPolicy",
  "bb.settings.getWorkspaceProfile",
];

let container: HTMLDivElement;
let root: ReturnType<typeof createRoot>;

beforeEach(() => {
  mocks.route.requiredPermissions = [];
  mocks.route.fullPath = "/settings";
  mocks.workspacePermissions = new Set(BASIC_PERMISSIONS);
  mocks.projectPermissions = new Set();
  mocks.requestRoleEnabled = true;
  mocks.loadWorkspacePermissionState.mockReset();
  mocks.loadWorkspacePermissionState.mockResolvedValue(undefined);
  mocks.loadProjectIamPolicy.mockReset();
  mocks.loadProjectIamPolicy.mockResolvedValue(undefined);
  mocks.loadSubscription.mockReset();
  mocks.loadSubscription.mockResolvedValue(undefined);
  container = document.createElement("div");
  document.body.appendChild(container);
  root = createRoot(container);
});

afterEach(() => {
  act(() => {
    root.unmount();
  });
  document.body.removeChild(container);
});

const renderShell = async (
  props: Partial<ComponentProps<typeof RoutePermissionGuardShell>> = {}
) => {
  const onReady = vi.fn();
  await act(async () => {
    root.render(<RoutePermissionGuardShell onReady={onReady} {...props} />);
  });
  await act(async () => {
    await Promise.resolve();
  });
  return onReady;
};

const requestRoleButton = () =>
  Array.from(container.querySelectorAll("button")).find((button) =>
    button.textContent?.includes("issue.title.request-role")
  );

describe("RoutePermissionGuardShell", () => {
  test("exposes a content target when route permissions pass", async () => {
    mocks.route.requiredPermissions = ["bb.settings.get"];
    mocks.workspacePermissions.add("bb.settings.get");

    const onReady = await renderShell({ targetClassName: "h-full min-h-0" });

    expect(onReady).toHaveBeenLastCalledWith(expect.any(HTMLDivElement));
    expect(container.querySelector("[role='alert']")).toBeNull();
    expect(container.firstElementChild?.className).toBe("h-full min-h-0");
    expect(mocks.loadWorkspacePermissionState).toHaveBeenCalledTimes(1);
  });

  test("does not block allowed routes on subscription loading", async () => {
    mocks.route.requiredPermissions = ["bb.settings.get"];
    mocks.workspacePermissions.add("bb.settings.get");
    mocks.loadSubscription.mockImplementation(
      () => new Promise<undefined>(() => undefined)
    );

    const onReady = await renderShell({ targetClassName: "h-full min-h-0" });

    expect(onReady).toHaveBeenLastCalledWith(expect.any(HTMLDivElement));
    expect(container.querySelector("[role='alert']")).toBeNull();
    expect(mocks.loadSubscription).not.toHaveBeenCalled();
  });

  test("withholds the content target and renders an alert when permissions fail", async () => {
    mocks.route.requiredPermissions = ["bb.settings.set"];

    const onReady = await renderShell();

    expect(onReady).toHaveBeenLastCalledWith(null);
    expect(container.querySelector("[role='alert']")).not.toBeNull();
    expect(container.textContent).toContain("bb.settings.set");
    expect(mocks.loadWorkspacePermissionState).toHaveBeenCalledTimes(1);
  });

  test("checks basic workspace permissions before route permissions", async () => {
    mocks.workspacePermissions = new Set();
    mocks.route.requiredPermissions = ["bb.settings.set"];

    await renderShell();

    expect(container.textContent).toContain("bb.roles.list");
    expect(container.textContent).not.toContain("bb.settings.set");
  });

  test("re-emits the content target on route changes", async () => {
    mocks.route.requiredPermissions = ["bb.settings.get"];
    mocks.workspacePermissions.add("bb.settings.get");

    const onReady = vi.fn();
    await act(async () => {
      root.render(<RoutePermissionGuardShell onReady={onReady} />);
    });
    expect(onReady).toHaveBeenLastCalledWith(expect.any(HTMLDivElement));

    mocks.route.fullPath = "/settings?next=foo";
    await act(async () => {
      root.render(<RoutePermissionGuardShell onReady={onReady} />);
    });
    await act(async () => {
      await Promise.resolve();
    });

    expect(onReady).toHaveBeenLastCalledWith(expect.any(HTMLDivElement));
  });

  test("does not reload permissions when onReady callback identity changes", async () => {
    mocks.route.requiredPermissions = ["bb.settings.get"];
    mocks.workspacePermissions.add("bb.settings.get");

    await act(async () => {
      root.render(<RoutePermissionGuardShell onReady={vi.fn()} />);
    });
    await act(async () => {
      await Promise.resolve();
    });
    expect(mocks.loadWorkspacePermissionState).toHaveBeenCalledTimes(1);

    await act(async () => {
      root.render(<RoutePermissionGuardShell onReady={vi.fn()} />);
    });
    await act(async () => {
      await Promise.resolve();
    });

    expect(mocks.loadWorkspacePermissionState).toHaveBeenCalledTimes(1);
  });

  test("uses project permissions when a project is provided", async () => {
    mocks.route.requiredPermissions = ["bb.databases.get"];
    mocks.projectPermissions = new Set(["bb.databases.get"]);

    const onReady = await renderShell({
      project: {
        name: "projects/prod",
        allowRequestRole: true,
      } as never,
    });

    expect(onReady).toHaveBeenLastCalledWith(expect.any(HTMLDivElement));
    expect(container.querySelector("[role='alert']")).toBeNull();
    expect(mocks.loadProjectIamPolicy).toHaveBeenCalledWith("projects/prod");
  });

  test("clears the content target while a new project policy is loading", async () => {
    mocks.route.requiredPermissions = ["bb.databases.get"];
    mocks.projectPermissions = new Set(["bb.databases.get"]);

    const onReady = await renderShell({
      project: {
        name: "projects/prod",
        allowRequestRole: true,
      } as never,
    });
    expect(onReady).toHaveBeenLastCalledWith(expect.any(HTMLDivElement));

    mocks.loadProjectIamPolicy.mockImplementation((project) =>
      project === "projects/next"
        ? new Promise<undefined>(() => undefined)
        : Promise.resolve(undefined)
    );

    await act(async () => {
      root.render(
        <RoutePermissionGuardShell
          onReady={onReady}
          project={
            {
              name: "projects/next",
              allowRequestRole: true,
            } as never
          }
        />
      );
    });

    expect(onReady).toHaveBeenLastCalledWith(null);
    expect(container.querySelector("[role='alert']")).toBeNull();
  });

  test.each([true, false])(
    "checks request role entitlement (%s) independently of project permissions",
    async (enabled) => {
      mocks.route.requiredPermissions = ["bb.databases.get"];
      mocks.projectPermissions = new Set(["bb.issues.create"]);
      mocks.requestRoleEnabled = enabled;

      await renderShell({
        project: {
          name: "projects/prod",
          allowRequestRole: true,
        } as never,
      });

      expect(requestRoleButton()?.disabled).toBe(!enabled);
    }
  );

  test("disables request role CTA when React project permissions are missing", async () => {
    mocks.route.requiredPermissions = ["bb.databases.get"];
    mocks.projectPermissions = new Set();

    await renderShell({
      project: {
        name: "projects/prod",
        allowRequestRole: true,
      } as never,
    });

    expect(requestRoleButton()?.disabled).toBe(true);
  });
});
