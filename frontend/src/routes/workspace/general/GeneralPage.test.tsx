import type { ReactNode } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  ha: false,
  isSaaSMode: false,
  dirty: new Set<string>(),
  pushNotification: vi.fn(),
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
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
  StickyActionFooter: ({ right }: { right: ReactNode }) => <div>{right}</div>,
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
  useAppStore: { getState: () => ({ subscription: { ha: mocks.ha } }) },
}));

vi.mock("@/utils", () => ({
  hasWorkspacePermissionV2: () => true,
}));

const section = vi.hoisted(() => async (name: string) => {
  const { forwardRef, useEffect, useImperativeHandle } = await import("react");
  return forwardRef<unknown, { onDirtyChange?: () => void }>(
    function Section({ onDirtyChange }, ref) {
      useImperativeHandle(ref, () => ({
        isDirty: () => mocks.dirty.has(name),
        revert: () => {},
        update: async () => {
          mocks.dirty.delete(name);
          // Saving re-renders the page, as the store update does in the app.
          onDirtyChange?.();
          await new Promise((resolve) => setTimeout(resolve));
        },
      }));
      useEffect(() => onDirtyChange?.(), [onDirtyChange]);
      return <div data-section={name} />;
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
  mocks.dirty.clear();
  mocks.isSaaSMode = false;
  ({ GeneralPage } = await import("./GeneralPage"));
});

describe("GeneralPage", () => {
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
