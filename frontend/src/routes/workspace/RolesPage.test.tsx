import { create } from "@bufbuild/protobuf";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { BASIC_WORKSPACE_PERMISSIONS } from "@/types";
import { RoleSchema } from "@/types/proto-es/v1/role_service_pb";
import { RolesPage } from "./RolesPage";

const mocks = vi.hoisted(() => ({
  role: undefined as unknown,
  upsertRole: vi.fn(),
}));
vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));
vi.mock("@/stores/app", () => {
  const state = {
    get roleList() {
      return [mocks.role];
    },
    listRoles: async () => [mocks.role],
    getRoleByName: () => mocks.role,
    upsertRole: mocks.upsertRole,
    deleteRole: vi.fn(),
    hasInstanceFeature: () => true,
    instanceMissingLicense: () => false,
    getMinimumRequiredPlan: () => 0,
    workspaceRoleMapToUsers: () => new Map(),
  };
  return {
    useAppStore: Object.assign(
      (selector: (value: typeof state) => unknown) => selector(state),
      { getState: () => state }
    ),
  };
});
vi.mock("@/hooks/useAppState", () => ({
  useSubscriptionState: () => ({ hasFeature: true }),
}));
vi.mock("@/components/PermissionGuard", () => ({
  PermissionGuard: ({ children }: { children: React.ReactNode }) => children,
}));
vi.mock("@/components/ComponentPermissionGuard", () => ({
  useComponentPermissionState: () => ({ missedPermissions: [] }),
}));
vi.mock("@/utils", async (original) => ({
  ...(await original<typeof import("@/utils")>()),
  hasWorkspacePermissionV2: () => true,
}));

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  window.history.replaceState(null, "", "/");
});

test("keeps missing-permission recovery content-aligned with a 12px top gap", async () => {
  mocks.role = create(RoleSchema, {
    name: "roles/example",
    title: "Example role",
    permissions: ["bb.sql.select"],
  });
  window.history.replaceState(null, "", "/?role=roles/example");
  render(<RolesPage />);
  const action = await screen.findByRole("button", {
    name: "common.add-permissions",
  });
  const actions = action.closest('[data-slot="alert-actions"]');
  const footer = actions?.parentElement;
  expect(actions).toHaveClass("mt-3", "gap-2", "flex-wrap");
  expect(footer).toHaveAttribute("data-slot", "alert-footer");
  expect(footer?.parentElement?.lastElementChild).toBe(footer);
  expect(action.closest('[role="alert"]')).toContainElement(action);
  expect(action).toHaveClass(
    "min-h-7",
    "text-xs",
    "leading-4",
    "whitespace-normal"
  );
  fireEvent.click(action);
  expect(
    screen.queryByRole("button", { name: "common.add-permissions" })
  ).not.toBeInTheDocument();
  expect(mocks.upsertRole).not.toHaveBeenCalled();
});

test.each([
  ["a complete custom role", "roles/example", [...BASIC_WORKSPACE_PERMISSIONS]],
  ["a built-in role", "roles/workspaceAdmin", []],
])(
  "does not show permission recovery for %s",
  async (_name, name, permissions) => {
    mocks.role = create(RoleSchema, { name, title: "Example role", permissions });
    window.history.replaceState(null, "", `/?role=${name}`);
    render(<RolesPage />);
    await screen.findByRole("dialog");
    expect(
      screen.queryByRole("button", { name: "common.add-permissions" })
    ).not.toBeInTheDocument();
    expect(screen.queryByText("common.missing-permission")).not.toBeInTheDocument();
  }
);
