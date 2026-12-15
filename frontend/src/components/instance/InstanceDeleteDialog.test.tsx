import { create } from "@bufbuild/protobuf";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { pushNotification } from "@/stores";
import { State } from "@/types/proto-es/v1/common_pb";
import {
  type Instance,
  InstanceSchema,
} from "@/types/proto-es/v1/instance_service_pb";
import { InstanceDeleteDialog } from "./InstanceDeleteDialog";

const mocks = vi.hoisted(() => ({
  archiveInstance: vi.fn(),
  deleteInstance: vi.fn(),
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));
vi.mock("@/stores", () => ({ pushNotification: vi.fn() }));
vi.mock("@/stores/app", () => ({
  useAppStore: {
    getState: () => ({
      archiveInstance: mocks.archiveInstance,
      deleteInstance: mocks.deleteInstance,
    }),
  },
}));
vi.mock("@/utils", () => ({
  extractInstanceResourceName: (name: string) => name.split("/").at(-1),
}));

beforeEach(() => {
  vi.resetAllMocks();
  mocks.archiveInstance.mockResolvedValue(undefined);
  mocks.deleteInstance.mockResolvedValue(undefined);
});
afterEach(() => cleanup());

const instance = (id = "example", state = State.ACTIVE) =>
  create(InstanceSchema, { name: `instances/${id}`, title: id, state });

const renderDialog = (initialInstance: Instance) => {
  const onOpenChange = vi.fn();
  const onDeleted = vi.fn();
  const content = (target: Instance, open: boolean) => (
    <InstanceDeleteDialog
      open={open}
      instance={target}
      onOpenChange={onOpenChange}
      onDeleted={onDeleted}
    />
  );
  const view = render(content(initialInstance, true));
  return {
    ...view,
    update: (target: Instance, open = true) =>
      view.rerender(content(target, open)),
    onOpenChange,
    onDeleted,
  };
};

const submit = async (id = "example") => {
  fireEvent.change(screen.getByRole("textbox"), { target: { value: id } });
  await act(async () =>
    screen.getByRole("button", { name: "common.delete" }).click()
  );
};

describe("InstanceDeleteDialog", () => {
  test("archives again after a failed purge is canceled and the same instance is restored", async () => {
    mocks.deleteInstance.mockRejectedValueOnce(new Error("Purge unavailable"));
    const view = renderDialog(instance());
    await submit();
    expect(mocks.archiveInstance).toHaveBeenCalledTimes(1);
    expect(mocks.deleteInstance).toHaveBeenCalledTimes(1);
    view.update(instance("example", State.DELETED));

    fireEvent.click(screen.getByRole("button", { name: "common.cancel" }));
    expect(view.onOpenChange).toHaveBeenLastCalledWith(false);
    view.update(instance("example", State.DELETED), false);
    view.update(instance(), false);
    view.update(instance());
    expect(screen.getByRole("textbox")).toHaveValue("");
    expect(screen.getByRole("button", { name: "common.delete" })).toBeDisabled();
    await submit();

    expect(mocks.archiveInstance).toHaveBeenCalledTimes(2);
    expect(mocks.deleteInstance).toHaveBeenCalledTimes(2);
    expect(mocks.archiveInstance.mock.invocationCallOrder[1]).toBeLessThan(
      mocks.deleteInstance.mock.invocationCallOrder[1]
    );
    expect(view.onDeleted).toHaveBeenCalledOnce();
  });

  test("does not repeat an acknowledged archive during the same failed-purge session with stale active props", async () => {
    mocks.deleteInstance.mockRejectedValueOnce(new Error("Purge unavailable"));
    const view = renderDialog(instance());
    expect(screen.getByRole("button", { name: "common.cancel" }).parentElement).toHaveClass("mt-6");
    await submit();
    const alert = screen.getByRole("alert");
    expect(alert).toHaveTextContent("Purge unavailable");
    expect(alert).toHaveClass("mt-4");
    expect(alert.nextElementSibling).toHaveClass("mt-4");
    expect(pushNotification).toHaveBeenCalledWith(
      expect.objectContaining({ style: "CRITICAL", description: "Purge unavailable" })
    );
    view.update(instance());
    await act(async () =>
      screen.getByRole("button", { name: "common.delete" }).click()
    );

    expect(mocks.archiveInstance).toHaveBeenCalledOnce();
    expect(mocks.deleteInstance).toHaveBeenCalledTimes(2);
    expect(view.onDeleted).toHaveBeenCalledOnce();
  });

  test("archives again after an observed restore while the failed purge remains open", async () => {
    mocks.deleteInstance.mockRejectedValueOnce(new Error("Purge unavailable"));
    const view = renderDialog(instance());
    await submit();
    view.update(instance("example", State.DELETED));
    view.update(instance());
    await submit();

    expect(mocks.archiveInstance).toHaveBeenCalledTimes(2);
    expect(mocks.deleteInstance).toHaveBeenCalledTimes(2);
  });

  test("requires a fresh archive and typed acknowledgment for a different instance", async () => {
    mocks.deleteInstance.mockRejectedValueOnce(new Error("Purge unavailable"));
    const view = renderDialog(instance());
    await submit();
    view.update(instance("other"));
    expect(screen.getByRole("textbox")).toHaveValue("");
    expect(screen.getByRole("button", { name: "common.delete" })).toBeDisabled();
    await submit("other");

    expect(mocks.archiveInstance).toHaveBeenNthCalledWith(
      2,
      expect.objectContaining({ name: "instances/other" }),
      true
    );
    expect(mocks.deleteInstance).toHaveBeenNthCalledWith(2, "instances/other");
  });

  test("retries a failed archive before attempting to purge", async () => {
    mocks.archiveInstance.mockRejectedValueOnce(new Error("Archive unavailable"));
    renderDialog(instance());
    await submit();
    expect(mocks.deleteInstance).not.toHaveBeenCalled();
    expect(screen.getByRole("alert")).toHaveTextContent("Archive unavailable");
    expect(pushNotification).toHaveBeenCalledWith(
      expect.objectContaining({ style: "CRITICAL", description: "Archive unavailable" })
    );
    await submit();

    expect(mocks.archiveInstance).toHaveBeenCalledTimes(2);
    expect(mocks.deleteInstance).toHaveBeenCalledOnce();
  });

  test("prevents duplicate submission and dismissal throughout archive and purge", async () => {
    let finishArchive!: () => void;
    let finishPurge!: () => void;
    mocks.archiveInstance.mockReturnValue(new Promise<void>((resolve) => { finishArchive = resolve; }));
    mocks.deleteInstance.mockReturnValue(new Promise<void>((resolve) => { finishPurge = resolve; }));
    const view = renderDialog(instance());
    await submit();
    const confirm = screen.getByRole("button", { name: "common.delete" });
    fireEvent.click(confirm);
    fireEvent.keyDown(screen.getByRole("alertdialog"), { key: "Escape" });
    expect(confirm).toBeDisabled();
    expect(screen.getByRole("button", { name: "common.cancel" })).toBeDisabled();
    expect(view.onOpenChange).not.toHaveBeenCalled();
    expect(mocks.archiveInstance).toHaveBeenCalledOnce();
    expect(mocks.deleteInstance).not.toHaveBeenCalled();

    await act(async () => finishArchive());
    fireEvent.click(confirm);
    expect(confirm).toBeDisabled();
    expect(mocks.deleteInstance).toHaveBeenCalledOnce();
    await act(async () => finishPurge());
    expect(view.onOpenChange).toHaveBeenCalledExactlyOnceWith(false);
    expect(view.onDeleted).toHaveBeenCalledOnce();
  });
});
