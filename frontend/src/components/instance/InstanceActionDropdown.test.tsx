import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { fireEvent, screen } from "@testing-library/react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { State } from "@/types/proto-es/v1/common_pb";
import { InstanceSchema } from "@/types/proto-es/v1/instance_service_pb";
import {
  type Project,
  ProjectSchema,
} from "@/types/proto-es/v1/project_service_pb";
import { InstanceActionDropdown } from "./InstanceActionDropdown";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

globalThis.ResizeObserver ??= class ResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
};

const mocks = vi.hoisted(() => ({
  hasWorkspacePermissionV2: vi.fn(() => true),
  hasInstancePermission: vi.fn(() => true),
  archiveInstance: vi.fn(),
  restoreInstance: vi.fn(),
  deleteInstance: vi.fn(),
  getInstance: vi.fn(),
  listDatabases: vi.fn(),
  routerReplace: vi.fn(),
}));

vi.mock("@/api", () => ({
  instanceServiceClientConnect: { getInstance: mocks.getInstance },
  databaseServiceClientConnect: { listDatabases: mocks.listDatabases },
}));

vi.mock("./permission", () => ({
  hasInstancePermission: mocks.hasInstancePermission,
}));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({
    t: (key: string, values?: { project?: string }) =>
      values?.project ? `${key}: ${values.project}` : key,
  }),
}));

vi.mock("@/app/router", () => ({
  router: {
    replace: mocks.routerReplace,
  },
}));

vi.mock("@/stores/app", () => ({
  useAppStore: {
    getState: () => ({
      archiveInstance: mocks.archiveInstance,
      restoreInstance: mocks.restoreInstance,
      deleteInstance: mocks.deleteInstance,
      serverInfo: { defaultProject: "projects/default-test" },
    }),
  },
}));

vi.mock("@/stores", () => ({
  pushNotification: vi.fn(),
}));

vi.mock("@/utils", async () => {
  const actual = await vi.importActual<typeof import("@/utils")>("@/utils");
  return {
    ...actual,
    hasWorkspacePermissionV2: mocks.hasWorkspacePermissionV2,
  };
});

const renderMenu = async (
  state: State,
  project?: Project,
  callbacks?: { onArchived?: () => void; onDeleted?: () => void; compact?: boolean }
) => {
  const container = document.createElement("div");
  document.body.appendChild(container);
  const root = createRoot(container);
  const instance = create(InstanceSchema, {
    name: project ? `${project.name}/instances/prod` : "instances/prod",
    title: "Production",
    state,
  });

  await act(async () => {
    root.render(
      <InstanceActionDropdown
        instance={instance}
        project={project}
        {...callbacks}
      />
    );
  });
  await act(async () => {
    container
      .querySelector("button")
      ?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
  });
  await vi.waitFor(() => {
    expect(document.body.querySelector("[role='menu']")).toBeTruthy();
  });

  return {
    root,
    text: () => document.body.textContent ?? "",
  };
};

describe("InstanceActionDropdown", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    document.body.innerHTML = "";
    mocks.getInstance.mockReset().mockResolvedValue(
      create(InstanceSchema, { name: "instances/prod", state: State.ACTIVE })
    );
    mocks.listDatabases.mockReset().mockResolvedValue({
      databases: [],
      nextPageToken: "",
    });
  });

  test("offers permanent delete for an active instance", async () => {
    const menu = await renderMenu(State.ACTIVE);

    expect(screen.getByRole("button", { name: "common.more" })).toHaveClass("size-8");
    expect(screen.getByRole("button", { name: "common.more" })).not.toHaveClass("h-7");
    expect(menu.text()).toContain("common.archive");
    expect(menu.text()).toContain("common.delete");

    act(() => menu.root.unmount());
  });

  test("offers permanent delete for an archived instance", async () => {
    const menu = await renderMenu(State.DELETED);

    expect(menu.text()).toContain("common.restore");
    expect(menu.text()).toContain("common.delete");

    act(() => menu.root.unmount());
  });

  test("retains the compact dashboard menu trigger footprint", async () => {
    const menu = await renderMenu(State.ACTIVE, undefined, { compact: true });

    expect(screen.getByRole("button", { name: "common.more" })).toHaveClass("size-6");
    expect(screen.getByRole("button", { name: "common.more" })).not.toHaveClass("size-8", "h-7");

    act(() => menu.root.unmount());
  });

  test("checks project permissions for a project instance", async () => {
    const project = create(ProjectSchema, { name: "projects/app" });
    const menu = await renderMenu(State.ACTIVE, project);

    expect(mocks.hasInstancePermission).toHaveBeenCalledWith(
      project,
      "bb.instances.delete"
    );
    expect(mocks.hasInstancePermission).toHaveBeenCalledWith(
      project,
      "bb.instances.undelete"
    );

    act(() => menu.root.unmount());
  });

  test("opens the default instance list after archiving", async () => {
    const confirmSpy = vi.spyOn(window, "confirm").mockReturnValue(true);
    mocks.archiveInstance.mockResolvedValue(undefined);
    const menu = await renderMenu(State.ACTIVE);
    const archiveItem = Array.from(
      document.body.querySelectorAll("[role='menuitem']")
    ).find((el) => el.textContent === "common.archive");

    await act(async () => {
      archiveItem?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
      await Promise.resolve();
    });

    expect(mocks.archiveInstance).not.toHaveBeenCalled();
    expect(confirmSpy).not.toHaveBeenCalled();
    await act(async () => screen.getByRole("button", { name: "common.archive" }).click());
    expect(mocks.archiveInstance).toHaveBeenCalled();
    expect(mocks.routerReplace).toHaveBeenCalledWith({
      name: "workspace.instance",
    });

    confirmSpy.mockRestore();
    act(() => menu.root.unmount());
  });

  test("uses the owner callback after archiving", async () => {
    const confirmSpy = vi.spyOn(window, "confirm").mockReturnValue(true);
    const onArchived = vi.fn();
    mocks.archiveInstance.mockResolvedValue(undefined);
    const menu = await renderMenu(State.ACTIVE, undefined, { onArchived });
    const archiveItem = Array.from(
      document.body.querySelectorAll("[role='menuitem']")
    ).find((el) => el.textContent === "common.archive");

    await act(async () => {
      archiveItem?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
      await Promise.resolve();
    });

    expect(onArchived).not.toHaveBeenCalled();
    await act(async () => screen.getByRole("button", { name: "common.archive" }).click());
    expect(onArchived).toHaveBeenCalledOnce();
    expect(mocks.routerReplace).not.toHaveBeenCalled();

    confirmSpy.mockRestore();
    act(() => menu.root.unmount());
  });

  test("archives a project instance without force", async () => {
    const confirmSpy = vi.spyOn(window, "confirm").mockReturnValue(true);
    const project = create(ProjectSchema, { name: "projects/app" });
    mocks.archiveInstance.mockResolvedValue(undefined);
    const menu = await renderMenu(State.ACTIVE, project);
    const archiveItem = Array.from(
      document.body.querySelectorAll("[role='menuitem']")
    ).find((el) => el.textContent === "common.archive");

    await act(async () => {
      archiveItem?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
      await Promise.resolve();
    });

    expect(confirmSpy).not.toHaveBeenCalled();
    expect(document.body.textContent).not.toContain("instance.force-archive-description");
    await act(async () => screen.getByRole("button", { name: "common.archive" }).click());
    expect(mocks.archiveInstance).toHaveBeenCalledWith(
      expect.objectContaining({ name: "projects/app/instances/prod" }),
      false
    );

    confirmSpy.mockRestore();
    act(() => menu.root.unmount());
  });

  test("requires explicit force acknowledgment for workspace archive", async () => {
    mocks.archiveInstance.mockResolvedValue(undefined);
    const menu = await renderMenu(State.ACTIVE);
    const item = document.body.querySelector("[role='menuitem']") as HTMLElement;
    await act(async () => item.click());
    expect(mocks.archiveInstance).not.toHaveBeenCalled();
    await act(async () => screen.getByRole("checkbox").click());
    await act(async () => screen.getByRole("button", { name: "common.archive" }).click());
    expect(mocks.archiveInstance).toHaveBeenCalledWith(expect.objectContaining({ name: "instances/prod" }), true);
    act(() => menu.root.unmount());
  });

  test("explains force archive without fetching or listing database details", async () => {
    mocks.listDatabases.mockRejectedValue(new Error("unavailable"));
    const menu = await renderMenu(State.ACTIVE);
    try {
      await act(async () => screen.getByRole("menuitem", { name: "common.archive" }).click());
      await act(async () => screen.getByRole("checkbox").click());
      const review = screen.getByRole("dialog");
      expect(mocks.listDatabases).not.toHaveBeenCalled();
      expect(mocks.getInstance).not.toHaveBeenCalled();
      expect(review).toHaveTextContent("instance.archive-preserves-databases");
      expect(review.querySelector("ul")).toBeNull();
      expect(review).not.toHaveTextContent("projects/default-test");
      expect(screen.queryByRole("button", { name: "common.refresh" })).not.toBeInTheDocument();
      expect(screen.getByRole("button", { name: "common.archive" })).toBeEnabled();
      expect(mocks.archiveInstance).not.toHaveBeenCalled();
      await act(async () => screen.getByRole("button", { name: "common.archive" }).click());
      expect(mocks.archiveInstance).toHaveBeenCalledExactlyOnceWith(
        expect.objectContaining({ name: "instances/prod" }),
        true
      );
    } finally {
      act(() => menu.root.unmount());
    }
  });

  test("waits for the force archive write, blocks duplicate confirmation and dismissal, and freezes its acknowledgment", async () => {
    let finish!: () => void;
    mocks.archiveInstance.mockReturnValueOnce(new Promise<void>((resolve) => { finish = resolve; }));
    const onArchived = vi.fn();
    const menu = await renderMenu(State.ACTIVE, undefined, { onArchived });
    try {
      await act(async () => screen.getByRole("menuitem", { name: "common.archive" }).click());
      await act(async () => screen.getByRole("checkbox").click());
      const confirm = screen.getByRole("button", { name: "common.archive" });
      await act(async () => { confirm.click(); confirm.click(); });
      expect(mocks.archiveInstance).toHaveBeenCalledOnce();
      expect(onArchived).not.toHaveBeenCalled();
      expect(screen.getByRole("dialog")).toHaveAttribute("aria-busy", "true");
      expect(screen.getByRole("checkbox")).toHaveAttribute("aria-disabled", "true");
      expect(screen.getByRole("button", { name: "common.cancel" })).toBeDisabled();
      const more = screen.getByRole("button", { name: "common.more" });
      expect(more).toBeDisabled();
      await act(async () => {
        more.click();
        fireEvent.keyDown(more, { key: "ArrowDown" });
      });
      expect(screen.queryByRole("menu")).not.toBeInTheDocument();
      await act(async () => { fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" }); });
      expect(screen.getByRole("dialog")).toBeInTheDocument();
      await act(async () => finish());
      expect(onArchived).toHaveBeenCalledOnce();
      expect(more).toBeEnabled();
    } finally {
      act(() => menu.root.unmount());
    }
  });

  test.each([false, true])(
    "blocks menu re-entry in the same event turn as archive submission and preserves completion (force=%s)",
    async (force) => {
      let finish!: () => void;
      mocks.archiveInstance.mockReturnValueOnce(new Promise<void>((resolve) => { finish = resolve; }));
      const onArchived = vi.fn();
      const menu = await renderMenu(State.ACTIVE, undefined, { onArchived });
      try {
        await act(async () => screen.getByRole("menuitem", { name: "common.archive" }).click());
        if (force) await act(async () => screen.getByRole("checkbox").click());
        const confirm = screen.getByRole("button", { name: "common.archive" });
        const more = screen.getByRole("button", { name: "common.more" });
        await act(async () => {
          confirm.click();
          more.click();
          fireEvent.keyDown(more, { key: "ArrowDown" });
        });
        expect(mocks.archiveInstance).toHaveBeenCalledExactlyOnceWith(
          expect.objectContaining({ name: "instances/prod" }),
          force
        );
        expect(screen.queryByRole("menu")).not.toBeInTheDocument();
        expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument();
        expect(screen.getByRole("dialog")).toHaveAttribute("aria-busy", "true");
        expect(onArchived).not.toHaveBeenCalled();
        await act(async () => finish());
        expect(onArchived).toHaveBeenCalledOnce();
        expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
        expect(screen.getByRole("button", { name: "common.more" })).toBeEnabled();
      } finally {
        act(() => menu.root.unmount());
      }
    }
  );

  test.each([false, true])("requires a page refresh after an ambiguous archive failure (force=%s)", async (force) => {
    mocks.archiveInstance.mockRejectedValueOnce(new ConnectError("reply lost", Code.Unavailable));
    const menu = await renderMenu(State.ACTIVE);
    try {
      await act(async () => screen.getByRole("menuitem", { name: "common.archive" }).click());
      if (force) await act(async () => screen.getByRole("checkbox").click());
      await act(async () => screen.getByRole("button", { name: "common.archive" }).click());
      expect(screen.getByRole("alert")).toHaveTextContent("common.action-outcome-unknown");
      expect(screen.getByRole("alert")).toHaveClass("text-main");
      expect(screen.getByRole("dialog")).not.toHaveTextContent("common.failed");
      expect(screen.getByRole("button", { name: "common.archive" })).toBeDisabled();
      expect(screen.getByRole("checkbox")).toHaveAttribute("aria-disabled", "true");
      expect(mocks.archiveInstance).toHaveBeenCalledOnce();
      expect(mocks.routerReplace).not.toHaveBeenCalled();
      expect(mocks.getInstance).not.toHaveBeenCalled();
    } finally {
      act(() => menu.root.unmount());
    }
  });

  test("dismissal cannot replay an unverified archive or bypass it through permanent delete", async () => {
    mocks.archiveInstance.mockRejectedValueOnce(new ConnectError("reply lost", Code.Unavailable));
    const menu = await renderMenu(State.ACTIVE, create(ProjectSchema, { name: "projects/app" }));
    try {
      await act(async () => screen.getByRole("menuitem", { name: "common.archive" }).click());
      await act(async () => screen.getByRole("button", { name: "common.archive" }).click());
      await act(async () => screen.getByRole("button", { name: "common.cancel" }).click());
      await act(async () => screen.getByRole("button", { name: "common.more" }).click());
      const remove = await screen.findByRole("menuitem", { name: "common.delete" });
      expect(remove).toHaveAttribute("aria-disabled", "true");
      await act(async () => remove.click());
      expect(screen.queryByRole("alertdialog")).toBeNull();
      await act(async () => screen.getByRole("menuitem", { name: "common.archive" }).click());
      expect(screen.getByRole("alert")).toHaveTextContent("common.action-outcome-unknown");
      const archive = screen.getByRole("button", { name: "common.archive" });
      expect(archive).toBeDisabled();
      await act(async () => archive.click());
      expect(mocks.archiveInstance).toHaveBeenCalledOnce();
      expect(mocks.deleteInstance).not.toHaveBeenCalled();
    } finally {
      act(() => menu.root.unmount());
    }
  });

  test("retains failure feedback and permits an explicit retry for a rejected archive", async () => {
    mocks.archiveInstance.mockRejectedValueOnce(new ConnectError("blocked", Code.FailedPrecondition)).mockResolvedValueOnce(undefined);
    const menu = await renderMenu(State.ACTIVE);
    try {
      await act(async () => screen.getByRole("menuitem", { name: "common.archive" }).click());
      await act(async () => screen.getByRole("button", { name: "common.archive" }).click());
      expect(screen.getByRole("dialog")).toHaveTextContent("common.failed");
      expect(screen.getByRole("button", { name: "common.archive" })).toBeEnabled();
      expect(screen.getByRole("button", { name: "common.more" })).toBeEnabled();
      await act(async () => screen.getByRole("button", { name: "common.archive" }).click());
      expect(mocks.archiveInstance).toHaveBeenCalledTimes(2);
    } finally {
      act(() => menu.root.unmount());
    }
  });

  test("restores directly without a browser confirmation", async () => {
    const confirmSpy = vi.spyOn(window, "confirm").mockReturnValue(false);
    mocks.restoreInstance.mockResolvedValue(undefined);
    const menu = await renderMenu(State.DELETED);
    const item = Array.from(document.body.querySelectorAll("[role='menuitem']")).find((el) => el.textContent === "common.restore") as HTMLElement;
    await act(async () => item.click());
    expect(confirmSpy).not.toHaveBeenCalled();
    expect(mocks.restoreInstance).toHaveBeenCalledOnce();
    expect(document.body.querySelector("[role='dialog']")).toBeNull();
    confirmSpy.mockRestore();
    act(() => menu.root.unmount());
  });

  test("invalidates an archive confirmation when the instance scope changes", async () => {
    const menu = await renderMenu(State.ACTIVE);
    const item = Array.from(document.body.querySelectorAll("[role='menuitem']")).find((el) => el.textContent === "common.archive") as HTMLElement;
    await act(async () => item.click());
    expect(screen.getByRole("dialog")).toBeInTheDocument();
    await act(async () => menu.root.render(<InstanceActionDropdown instance={create(InstanceSchema, {
      name: "projects/other/instances/prod", title: "Other instance", state: State.ACTIVE,
    })} />));
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(mocks.archiveInstance).not.toHaveBeenCalled();
    act(() => menu.root.unmount());
  });

  test("archives before purging an active instance after resource id confirmation", async () => {
    mocks.archiveInstance.mockResolvedValue(undefined);
    mocks.deleteInstance.mockResolvedValue(undefined);
    const menu = await renderMenu(State.ACTIVE);
    const deleteItem = Array.from(
      document.body.querySelectorAll("[role='menuitem']")
    ).find((el) => el.textContent === "common.delete");

    await act(async () => {
      deleteItem?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });

    const input = document.body.querySelector("input") as HTMLInputElement;
    const deleteButtons = Array.from(
      document.body.querySelectorAll("button")
    ).filter((el) => el.textContent === "common.delete");
    const dialogDeleteButton = deleteButtons.at(-1) as HTMLButtonElement;
    expect(dialogDeleteButton.disabled).toBe(true);

    await act(async () => {
      fireEvent.change(input, { target: { value: "prod" } });
    });
    expect(dialogDeleteButton.disabled).toBe(false);

    await act(async () => {
      dialogDeleteButton.dispatchEvent(new MouseEvent("click", { bubbles: true }));
      await Promise.resolve();
    });

    expect(mocks.archiveInstance).toHaveBeenCalledWith(
      expect.objectContaining({ name: "instances/prod" }),
      true
    );
    expect(mocks.deleteInstance).toHaveBeenCalledWith("instances/prod");
    expect(mocks.archiveInstance.mock.invocationCallOrder[0]).toBeLessThan(
      mocks.deleteInstance.mock.invocationCallOrder[0]
    );
    expect(mocks.routerReplace).toHaveBeenCalledWith({
      name: "workspace.instance",
    });

    act(() => menu.root.unmount());
  });

  test("purges an archived instance after resource id confirmation", async () => {
    mocks.deleteInstance.mockResolvedValue(undefined);
    const menu = await renderMenu(State.DELETED);
    const deleteItem = Array.from(
      document.body.querySelectorAll("[role='menuitem']")
    ).find((el) => el.textContent === "common.delete");

    await act(async () => {
      deleteItem?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });

    const input = document.body.querySelector("input") as HTMLInputElement;
    const deleteButtons = Array.from(
      document.body.querySelectorAll("button")
    ).filter((el) => el.textContent === "common.delete");
    const dialogDeleteButton = deleteButtons.at(-1) as HTMLButtonElement;

    await act(async () => {
      fireEvent.change(input, { target: { value: "prod" } });
    });
    await act(async () => {
      dialogDeleteButton.dispatchEvent(new MouseEvent("click", { bubbles: true }));
      await Promise.resolve();
    });

    expect(mocks.archiveInstance).not.toHaveBeenCalled();
    expect(mocks.deleteInstance).toHaveBeenCalledWith("instances/prod");

    act(() => menu.root.unmount());
  });

  test("does not repeat successful archive when permanent deletion needs retry", async () => {
    mocks.archiveInstance.mockResolvedValue(undefined);
    mocks.deleteInstance.mockRejectedValueOnce(new Error("failed")).mockResolvedValueOnce(undefined);
    const menu = await renderMenu(State.ACTIVE);
    const item = Array.from(document.body.querySelectorAll("[role='menuitem']")).find((el) => el.textContent === "common.delete") as HTMLElement;
    await act(async () => item.click());
    await act(async () => fireEvent.change(document.body.querySelector("input")!, { target: { value: "prod" } }));
    await act(async () => screen.getByRole("button", { name: "common.delete" }).click());
    expect(mocks.archiveInstance).toHaveBeenCalledTimes(1);
    expect(mocks.deleteInstance).toHaveBeenCalledTimes(1);
    expect(screen.getByRole("alertdialog")).toBeInTheDocument();
    await act(async () => screen.getByRole("button", { name: "common.delete" }).click());
    expect(mocks.archiveInstance).toHaveBeenCalledTimes(1);
    expect(mocks.deleteInstance).toHaveBeenCalledTimes(2);
    act(() => menu.root.unmount());
  });

  test("archives a project instance without force before purging it", async () => {
    mocks.archiveInstance.mockResolvedValue(undefined);
    mocks.deleteInstance.mockResolvedValue(undefined);
    const project = create(ProjectSchema, { name: "projects/app" });
    const menu = await renderMenu(State.ACTIVE, project);
    const deleteItem = Array.from(
      document.body.querySelectorAll("[role='menuitem']")
    ).find((el) => el.textContent === "common.delete");

    await act(async () => {
      deleteItem?.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });

    const input = document.body.querySelector("input") as HTMLInputElement;
    const deleteButtons = Array.from(
      document.body.querySelectorAll("button")
    ).filter((el) => el.textContent === "common.delete");
    const dialogDeleteButton = deleteButtons.at(-1) as HTMLButtonElement;

    await act(async () => {
      fireEvent.change(input, { target: { value: "prod" } });
      dialogDeleteButton.dispatchEvent(
        new MouseEvent("click", { bubbles: true })
      );
      await Promise.resolve();
    });

    expect(mocks.archiveInstance).toHaveBeenCalledWith(
      expect.objectContaining({ name: "projects/app/instances/prod" }),
      false
    );
    expect(mocks.deleteInstance).toHaveBeenCalledWith(
      "projects/app/instances/prod"
    );

    act(() => menu.root.unmount());
  });
});
