import { create } from "@bufbuild/protobuf";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { BASIC_WORKSPACE_PERMISSIONS } from "@/types";
import { RoleSchema } from "@/types/proto-es/v1/role_service_pb";
import { RolesPage } from "./RolesPage";

const mocks = vi.hoisted(() => ({
  canUpdate: true,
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
    hasFeature: () => true,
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
  hasWorkspacePermissionV2: (permission: string) =>
    permission !== "bb.roles.update" || mocks.canUpdate,
}));

afterEach(() => {
  mocks.canUpdate = true;
  cleanup();
  vi.clearAllMocks();
  window.history.replaceState(null, "", "/");
});

test("offers View instead of Edit for a read-only custom role", async () => {
  mocks.canUpdate = false;
  mocks.role = create(RoleSchema, { name: "roles/example", title: "Reviewer" });
  render(<RolesPage />);
  fireEvent.click(await screen.findByRole("button", { name: "common.view-target" }));
  expect(screen.queryByRole("button", { name: "common.edit-target" })).toBeNull();
  expect(await screen.findByRole("textbox", { name: "role.title" })).toHaveAttribute("readonly");
  expect(screen.queryByRole("button", { name: "common.update" })).toBeNull();
});

test("keeps the System label neutral and together with the role", async () => {
  mocks.role = create(RoleSchema, { name: "roles/workspaceAdmin" });
  render(<RolesPage />);
  const badge = await screen.findByText("common.system");
  expect(badge).toHaveClass("bg-control-bg-hover", "text-control");
  expect(badge.parentElement).toHaveClass("flex-wrap");
  expect(badge.closest("tr")).toHaveClass("max-sm:grid");
});

test("links the title error and description count without losing the draft", async () => {
  mocks.role = create(RoleSchema, {
    name: "roles/example",
    title: "Reviewer",
    permissions: [...BASIC_WORKSPACE_PERMISSIONS],
  });
  window.history.replaceState(null, "", "/?role=roles/example");
  render(<RolesPage />);
  const title = await screen.findByRole("textbox", { name: "role.title" });
  const description = screen.getByRole("textbox", { name: "common.description" });
  expect(title).toBeRequired();
  expect(title).not.toHaveAttribute("aria-invalid");
  fireEvent.change(description, { target: { value: "Review\nSQL" } });
  expect(description).toHaveAttribute("maxlength", "1000");
  expect(description).toHaveAccessibleDescription(`10 / ${(1000).toLocaleString()}`);
  fireEvent.change(title, { target: { value: "  " } });
  expect(title).toHaveAttribute("aria-invalid", "true");
  expect(title).toHaveAccessibleDescription("role.setting.title-required 2 / 200");
  expect(screen.getByRole("button", { name: "common.update" })).toBeDisabled();
  expect(description).not.toHaveAttribute("aria-invalid");
  expect(description).toHaveValue("Review\nSQL");
  fireEvent.change(title, { target: { value: "Reviewer" } });
  expect(title).toHaveAccessibleDescription("8 / 200");
  expect(screen.queryByText("role.setting.title-required")).toBeNull();
  expect(description).toHaveValue("Review\nSQL");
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
    if (name === "roles/workspaceAdmin") {
      for (const label of ["role.title", "common.description"]) {
        const field = screen.getByRole("textbox", { name: label });
        expect(field).toHaveAttribute("readonly");
        expect(field).not.toBeDisabled();
        expect(field).not.toBeRequired();
        expect(field).toHaveClass("read-only:bg-control-bg");
      }
    }
  }
);
