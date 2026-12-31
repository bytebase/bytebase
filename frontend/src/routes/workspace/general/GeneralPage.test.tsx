import { Code, ConnectError } from "@connectrpc/connect";
import { fireEvent, render, within } from "@testing-library/react";
import type { ReactNode } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  workspaceProfile: {} as object | undefined,
  workspaceProfileRequest: undefined as Promise<unknown> | undefined,
  loadWorkspaceProfile: vi.fn(),
  ha: false,
  isSaaSMode: false,
  dirty: new Set<string>(),
  failures: new Map<string, Error>(),
  attempts: vi.fn(),
  invalid: new Set<string>(),
  pending: new Set<string>(),
  savedField:"",
  pushNotification: vi.fn(),
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string, args?: { title?: string }) => args?.title ? key + ":" + args.title : key }),
}));

vi.mock("@/components/PermissionGuard", () => ({
  PermissionGuard: ({ children }: { children: ReactNode }) => children,
}));

vi.mock("@/components/WorkspacePageLayout", () => ({
  WorkspacePageLayout: ({ children }: { children: ReactNode }) => (
    <div>{children}</div>
  ),
}));

vi.mock("@/components/ui/sticky-action-footer", () => ({
  StickyActionFooter: ({ left, right }: { left: ReactNode; right: ReactNode }) => <div>{left}{right}</div>,
}));

vi.mock("@/hooks/useAppState", () => ({
  useServerState: () => ({ isSaaSMode: mocks.isSaaSMode }),
}));

vi.mock("@/hooks/useUnsavedChangesGuard", () => ({
  useUnsavedChangesGuard: () => {},
}));

vi.mock("@/stores", () => ({
  pushNotification: mocks.pushNotification,
}));

vi.mock("@/stores/app", () => ({
  useAppStore: Object.assign(
    (select: (state: typeof mocks) => unknown) => select(mocks),
    { getState: () => ({ ...mocks, subscription: { ha: mocks.ha } }) }
  ),
}));

vi.mock("@/utils", () => ({
  hasWorkspacePermissionV2: () => true,
}));

const section = vi.hoisted(() => async (name: string) => {
  const { forwardRef, useEffect, useImperativeHandle, useState } = await import("react");
  return forwardRef<unknown, { onDirtyChange?: () => void }>(
    function Section({ onDirtyChange }, ref) {
      const [revealed, setRevealed] = useState(false);
      useImperativeHandle(ref, () => ({
        isPending: () => mocks.pending.has(name),
        isInvalid: () => mocks.invalid.has(name),
        revealErrors: () => setRevealed(true),
        isDirty: () => mocks.dirty.has(name),
        revert: () => mocks.dirty.delete(name),
        update: async (onSaved?:(name:string)=>void) => {
          if(mocks.savedField)onSaved?.(mocks.savedField);
          await mocks.attempts(name);
          if (mocks.failures.has(name)) throw mocks.failures.get(name);
          mocks.dirty.delete(name);
          // Saving re-renders the page, as the store update does in the app.
          onDirtyChange?.();
          await new Promise((resolve) => setTimeout(resolve));
        },
      }));
      useEffect(() => onDirtyChange?.(), [onDirtyChange]);
      return <div data-section={name}>
        <input aria-label={name} aria-invalid={revealed && mocks.invalid.has(name)} />
      </div>;
    }
  );
});

vi.mock("./GeneralSection", async () => ({
  GeneralSection: await section("general"),
}));
vi.mock("./BrandingSection", async () => ({
  BrandingSection: await section("branding"),
}));
vi.mock("./AccountSection", async () => ({
  AccountSection: await section("account"),
}));
vi.mock("./SecuritySection", async () => ({
  SecuritySection: await section("security"),
}));
vi.mock("./SQLEditorSection", async () => ({
  SQLEditorSection: await section("sql-editor"),
}));
vi.mock("./AIAugmentationSection", async () => ({
  AIAugmentationSection: await section("ai"),
}));
vi.mock("./AnnouncementSection", async () => ({
  AnnouncementSection: await section("announcement"),
}));
vi.mock("./ProductImprovementSection", async () => ({
  ProductImprovementSection: await section("product-improvement"),
}));
vi.mock("./AuditLogSection", async () => ({
  AuditLogSection: await section("log"),
}));
vi.mock("./TaskRunLogSection", async () => ({
  TaskRunLogSection: await section("task-run-log"),
}));
vi.mock("./DangerZoneSection", () => ({
  DangerZoneSection: () => null,
}));

let GeneralPage: typeof import("./GeneralPage").GeneralPage;

const save = async () => {
  const container = document.createElement("div");
  document.body.appendChild(container);
  const root = createRoot(container);
  act(() => {
    root.render(<GeneralPage />);
  });
  const button = [...container.querySelectorAll("button")].find(
    (b) => b.textContent === "common.update"
  );
  expect(button).toBeDefined();
  await act(async () => {
    button?.click();
    await vi.waitFor(() => expect(mocks.pushNotification).toHaveBeenCalled());
  });
  act(() => {
    root.unmount();
    container.remove();
  });
  expect(mocks.pushNotification).toHaveBeenCalledTimes(1);
  return mocks.pushNotification.mock.calls[0][0];
};

beforeEach(async () => {
  vi.clearAllMocks();
  mocks.workspaceProfile = {};
  mocks.workspaceProfileRequest = undefined;
  mocks.savedField="";
  mocks.dirty.clear();
  mocks.pending.clear();
  mocks.invalid.clear();
  mocks.failures.clear();
  mocks.isSaaSMode = false;
  ({ GeneralPage } = await import("./GeneralPage"));
});

describe("GeneralPage", () => {
  test("does not initialize drafts from an unloaded profile and lets the user retry", () => {
    mocks.workspaceProfile = undefined;
    const view = render(<GeneralPage />);
    expect(view.queryByLabelText("general")).toBeNull();
    expect(view.queryByLabelText("account")).toBeNull();
    const retry = view.getByRole("button", { name: "common.retry" });
    fireEvent.click(retry);
    expect(mocks.loadWorkspaceProfile).toHaveBeenCalledExactlyOnceWith(false, { byCaller: true });
    mocks.workspaceProfileRequest = Promise.resolve();
    view.rerender(<GeneralPage />);
    expect(retry).toBeDisabled();
    mocks.workspaceProfileRequest = undefined;
    mocks.workspaceProfile = { externalUrl: "" };
    view.rerender(<GeneralPage />);
    expect(view.queryByRole("alert")).toBeNull();
    expect(view.getByLabelText("general")).toBeVisible();
    expect(view.queryByText("common.update")).toBeNull();
    expect(mocks.attempts).not.toHaveBeenCalled();
    view.unmount();
  });
  test("validates every section before saving, including errors below a valid edit", () => {
    for (const name of ["general", "branding", "ai"]) mocks.dirty.add(name);
    mocks.invalid.add("branding");
    mocks.invalid.add("ai");
    const view = render(<GeneralPage />);
    const update = view.getByText("common.update");
    expect(update).toBeEnabled();
    fireEvent.click(update);
    expect(view.getByLabelText("branding")).toHaveFocus();
    expect(view.getByLabelText("ai")).toHaveAttribute("aria-invalid", "true");
    mocks.invalid.delete("branding");
    view.rerender(<GeneralPage />);
    fireEvent.click(update);
    expect(view.getByLabelText("ai")).toHaveFocus();
    expect(mocks.attempts).not.toHaveBeenCalled();
    expect(mocks.pushNotification).not.toHaveBeenCalled();
    view.unmount();
  });

  test("waits for required AI data rather than submitting an incomplete draft", () => {
    mocks.dirty.add("ai");
    mocks.pending.add("ai");
    const view = render(<GeneralPage />);
    expect(view.getByText("common.update")).toBeDisabled();
    expect(mocks.attempts).not.toHaveBeenCalled();
    view.unmount();
  });

  test("does not announce a late success after leaving Workspace General", async () => {
    const pending = Promise.withResolvers<void>();
    mocks.dirty.add("general");
    mocks.attempts.mockReturnValueOnce(pending.promise);
    const view = render(<GeneralPage />);
    fireEvent.click(view.getByText("common.update"));
    expect(mocks.attempts).toHaveBeenCalledOnce();
    view.unmount();
    pending.resolve();
    await pending.promise;
    await new Promise((resolve) => setTimeout(resolve));
    expect(mocks.pushNotification).not.toHaveBeenCalled();
  });

  test("names confirmed fields even when a second update in the same section fails",async()=>{
    mocks.dirty.add("general");
    mocks.savedField="External URL";
    mocks.failures.set("general",new ConnectError("Landing page failed",Code.InvalidArgument));
    const view=render(<GeneralPage/>);
    fireEvent.click(view.getByText("common.update"));
    const alert=await view.findByRole("alert");
    expect(alert).toHaveTextContent("config-partly-updated:External URL");
    expect(alert).toHaveTextContent("Landing page failed");
    expect(mocks.pushNotification).not.toHaveBeenCalled();
    view.unmount();
  });

  test("one inline alert names the unsaved sections and retry only saves those sections", async () => {
    mocks.ha = true;
    for (const name of ["general", "branding", "log"]) mocks.dirty.add(name);
    mocks.failures.set("general", new ConnectError("invalid external url: console.example.com must start with http:// or https://", Code.InvalidArgument));
    mocks.failures.set("branding", new ConnectError("timeout", Code.DeadlineExceeded));
    const view = render(<GeneralPage />);
    fireEvent.click(view.getByText("common.update"));
    const alert = await view.findByRole("alert");
    expect(alert).toHaveTextContent("config-partly-updated");
    expect(alert).toHaveTextContent("failed-to-update-setting:common.general");
    expect(alert).toHaveTextContent("external-url.invalid");
    expect(alert).not.toHaveTextContent("console.example.com");
    expect(alert).not.toHaveTextContent("timeout");
    expect(alert).toHaveTextContent("save-unconfirmed:settings.general.workspace.branding");
    expect(alert).toHaveTextContent("log-replica-restart");
    expect(mocks.pushNotification).not.toHaveBeenCalled();
    expect(mocks.dirty).toEqual(new Set(["general", "branding"]));
    mocks.failures.delete("branding");
    fireEvent.click(view.getByText("common.update"));
    await vi.waitFor(() => expect(view.getByText("common.update")).toBeEnabled());
    expect(view.getByRole("alert")).toHaveTextContent("log-replica-restart");
    expect(view.getByRole("alert")).not.toHaveTextContent("save-unconfirmed");
    expect(mocks.pushNotification).not.toHaveBeenCalled();
    mocks.failures.clear();
    mocks.attempts.mockClear();
    fireEvent.click(view.getByText("common.update"));
    await vi.waitFor(() => expect(mocks.pushNotification).toHaveBeenCalledOnce());
    expect(mocks.attempts.mock.calls).toEqual([["general"]]);
    expect(mocks.pushNotification).toHaveBeenCalledWith(expect.objectContaining({
      description: "settings.general.workspace.log-replica-restart",
      manualHide: true,
    }));
    expect(view.queryByRole("alert")).toBeNull();
    expect(view.queryByText("common.update")).toBeNull();
    view.unmount();
  });

  test("Cancel discards only the unsaved draft, not the restart reminder", async () => {
    mocks.ha = true;
    mocks.dirty.add("account");
    mocks.dirty.add("log");
    mocks.failures.set("account", new ConnectError("cannot disallow password signin when no identity provider is set", Code.InvalidArgument));
    const view = render(<GeneralPage />);
    fireEvent.click(view.getByText("common.update"));
    const alert = await view.findByRole("alert");
    expect(alert).toHaveTextContent("cannot disallow password signin");
    expect(alert).not.toHaveTextContent("[invalid_argument]");
    fireEvent.click(view.getByText("common.cancel"));
    expect(view.queryByRole("alert")).toBeNull();
    expect(mocks.pushNotification).toHaveBeenCalledWith(expect.objectContaining({
      title: "settings.general.workspace.log-replica-restart",
      manualHide: true,
    }));
    view.unmount();
  });

  test("an uncertain save keeps the draft and stays visible until Cancel without retrying", async () => {
    mocks.dirty.add("general");
    mocks.failures.set("general", new ConnectError("timeout", Code.Unavailable));
    const view = render(<GeneralPage />);
    fireEvent.click(view.getByText("common.update"));
    const alert = await view.findByRole("alert");
    expect(alert).toHaveTextContent("save-unconfirmed:common.general");
    expect(alert).not.toHaveTextContent("failed-to-update-setting");
    expect(within(alert).queryByRole("button")).toBeNull();
    expect(mocks.pushNotification).not.toHaveBeenCalled();
    expect(mocks.dirty.has("general")).toBe(true);
    fireEvent.click(view.getByText("common.cancel"));
    expect(view.queryByRole("alert")).toBeNull();
    expect(view.queryByText("common.update")).toBeNull();
    expect(mocks.attempts).toHaveBeenCalledOnce();
    view.unmount();
  });
  test.each([
    { isSaaSMode: false, shown: true },
    { isSaaSMode: true, shown: false },
  ])("task run log settings with isSaaSMode $isSaaSMode: shown $shown", ({
    isSaaSMode,
    shown,
  }) => {
    mocks.isSaaSMode = isSaaSMode;
    const container = document.createElement("div");
    const root = createRoot(container);
    act(() => root.render(<GeneralPage />));
    expect(container.querySelector("[data-section=general]")).not.toBeNull();
    expect(
      container.querySelector("[data-section=task-run-log]") !== null
    ).toBe(shown);
    act(() => root.unmount());
  });

  test("asks to restart Bytebase when log settings are saved under an HA license", async () => {
    mocks.ha = true;
    mocks.dirty.add("log");
    expect(await save()).toMatchObject({
      style: "SUCCESS",
      title: "settings.general.workspace.config-updated",
      description: "settings.general.workspace.log-replica-restart",
      manualHide: true,
    });
  });

  test("omits the restart note when log settings are unchanged", async () => {
    mocks.ha = true;
    mocks.dirty.add("announcement");
    expect(await save()).toMatchObject({
      description: undefined,
      manualHide: false,
    });
  });

  test("saves the task run log settings without the restart note", async () => {
    mocks.ha = true;
    mocks.dirty.add("task-run-log");
    expect(await save()).toMatchObject({
      style: "SUCCESS",
      description: undefined,
    });
    expect(mocks.dirty.size).toBe(0);
  });

  test("omits the restart note when the license has no HA", async () => {
    mocks.ha = false;
    mocks.dirty.add("log");
    expect(await save()).toMatchObject({
      description: undefined,
      manualHide: false,
    });
  });
});
