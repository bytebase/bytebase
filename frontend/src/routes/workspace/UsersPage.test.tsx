import { create } from "@bufbuild/protobuf";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { useAppStore } from "@/stores/app";
import { State } from "@/types/proto-es/v1/common_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import { UsersPage } from "./UsersPage";

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("@/components/ComponentPermissionGuard", () => ({
  ComponentPermissionGuard: ({ children }: { children: ReactNode }) => (
    <div>{children}</div>
  ),
}));

vi.mock("@/components/RouterLink", () => ({
  RouterLink: ({ children }: { children: ReactNode }) => <a>{children}</a>,
}));

vi.mock("@/components/UserCell", () => ({
  UserCell: ({ title, subtitle }: { title?: string; subtitle?: string }) => (
    <span>{title || subtitle || ""}</span>
  ),
}));

vi.mock("@/lib/productIntro", () => ({
  CREATE_USER_PRODUCT_INTRO: "create-user",
  useProductIntro: () => {},
}));

vi.mock("@/utils", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/utils")>()),
  hasWorkspacePermissionV2: () => true,
}));

vi.mock("./shared/AADSyncSheet", () => ({
  AADSyncSheet: () => null,
}));

vi.mock("./users/EditUserSheet", () => ({
  EditUserSheet: () => null,
}));

vi.mock("./users/UserFormSheet", () => ({
  UserFormSheet: ({
    open,
    onCreated,
    onClose,
  }: {
    open: boolean;
    onCreated: (user: typeof activeUser) => void;
    onClose: () => void;
  }) =>
    open ? (
      <button
        type="button"
        onClick={() => {
          onCreated(
            create(UserSchema, {
              name: "users/new@example.com",
              title: "New User",
              email: "new@example.com",
              state: State.ACTIVE,
            })
          );
          onClose();
        }}
      >
        confirm-create-user
      </button>
    ) : null,
}));

vi.mock("./users/UserRowMenu", () => ({
  UserRowMenu: () => null,
}));

const activeUser = create(UserSchema, {
  name: "users/active@example.com",
  title: "Active User",
  email: "active@example.com",
  state: State.ACTIVE,
});

const inactiveUser = create(UserSchema, {
  name: "users/inactive@example.com",
  title: "Inactive User",
  email: "inactive@example.com",
  state: State.DELETED,
});

const defaults = useAppStore.getInitialState();
const listUsers = vi.fn();

beforeEach(() => {
  vi.clearAllMocks();
  listUsers.mockImplementation(
    async ({ showDeleted }: { showDeleted?: boolean }) => ({
      users: showDeleted ? [inactiveUser] : [activeUser],
      nextPageToken: "",
    })
  );
  useAppStore.setState(
    {
      ...defaults,
      currentUser: activeUser,
      isSaaSMode: () => false,
      hasWorkspacePermission: () => true,
      hasFeature: () => true,
      listUsers,
      batchGetOrFetchGroups: vi.fn(async () => []),
    },
    true
  );
});

afterEach(() => {
  cleanup();
  useAppStore.setState(defaults, true);
});

test("switches between active and inactive users from the toolbar state filter", async () => {
  render(<UsersPage />);

  expect(await screen.findByText("Active User")).toBeVisible();
  expect(screen.queryByText("Inactive User")).not.toBeInTheDocument();

  const trigger = screen.getByRole("combobox", { name: "common.state" });
  fireEvent.click(trigger);
  const activeOption = await screen.findByRole("option", {
    name: "common.active",
  });
  fireEvent.keyDown(activeOption, { key: "ArrowDown" });
  const inactiveOption = screen.getByRole("option", {
    name: "common.inactive",
  });
  fireEvent.keyDown(inactiveOption, { key: "Enter" });

  expect(await screen.findByText("Inactive User")).toBeVisible();
  expect(screen.queryByText("Active User")).not.toBeInTheDocument();
  await waitFor(() =>
    expect(listUsers).toHaveBeenCalledWith(
      expect.objectContaining({
        showDeleted: true,
        filter: expect.objectContaining({ state: State.DELETED }),
      })
    )
  );
});

test("keeps the table frame rendered when the filtered list is empty", async () => {
  listUsers.mockResolvedValue({ users: [], nextPageToken: "" });

  render(<UsersPage />);

  expect(await screen.findByRole("table")).toBeVisible();
  expect(screen.getByText("list.no-active-users")).toBeVisible();
});

test("returns to active users after creating a user while viewing inactive users", async () => {
  render(<UsersPage />);

  expect(await screen.findByText("Active User")).toBeVisible();

  const trigger = screen.getByRole("combobox", { name: "common.state" });
  fireEvent.click(trigger);
  const activeOption = await screen.findByRole("option", {
    name: "common.active",
  });
  fireEvent.keyDown(activeOption, { key: "ArrowDown" });
  fireEvent.keyDown(screen.getByRole("option", { name: "common.inactive" }), {
    key: "Enter",
  });
  expect(await screen.findByText("Inactive User")).toBeVisible();

  fireEvent.click(screen.getByRole("button", { name: "common.create" }));
  fireEvent.click(await screen.findByRole("button", { name: "confirm-create-user" }));

  expect(await screen.findByText("Active User")).toBeVisible();
  expect(trigger).toHaveTextContent("common.active");
});
