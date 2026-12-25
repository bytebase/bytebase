import { create } from "@bufbuild/protobuf";
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import type { ReactNode } from "react";
import { I18nextProvider } from "react-i18next";
import { afterEach, describe, expect, test, vi } from "vitest";
import i18n from "@/lib/i18n";
import { State } from "@/types/proto-es/v1/common_pb";
import { ProjectSchema } from "@/types/proto-es/v1/project_service_pb";
import { ProjectSettingsPage } from "./ProjectSettingsPage";

const mocks = vi.hoisted(() => ({
  project: undefined as unknown,
  canReadSettings: false,
  archiveProject: vi.fn(),
  restoreProject: vi.fn(),
  deleteProject: vi.fn(),
}));

vi.mock("@/app/router", () => ({
  router: { push: vi.fn(), resolve: () => ({ href: "/approval" }) },
  useCurrentRoute: () => ({ params: { projectId: "sample" } }),
}));
vi.mock("@/hooks/useProjectByName", () => ({
  useProjectByName: () => mocks.project,
}));
vi.mock("@/hooks/useUnsavedChangesGuard", () => ({
  useUnsavedChangesGuard: () => undefined,
}));
vi.mock("@/stores", () => ({ pushNotification: vi.fn() }));
vi.mock("@/stores/app", () => {
  const state = {
    projectsByName: {},
    getQueryDataPolicyByParent: () => undefined,
    hasInstanceFeature: () => false,
    hasFeature: () => false,
    getOrFetchPolicyByParentAndType: vi.fn(),
    archiveProject: mocks.archiveProject,
    restoreProject: mocks.restoreProject,
    deleteProject: mocks.deleteProject,
  };
  return {
    useAppStore: Object.assign(
      <T,>(selector: (value: typeof state) => T) => selector(state),
      { getState: () => state }
    ),
  };
});
vi.mock("@/stores/sqlReview", () => {
  const state = {
    reviewPolicyList: [],
    getReviewPolicyByResouce: () => undefined,
  };
  return {
    useSQLReviewStore: Object.assign(() => state, { getState: () => state }),
  };
});
vi.mock("@/stores/workspaceApprovalSetting", () => ({
  useWorkspaceApprovalSettingStore: { getState: () => ({fetchConfig:async()=>{}, getRulesBySource:()=>[]}) },
}));
vi.mock("@/types", () => ({ isDefaultProject: () => false }));
vi.mock("@/utils", () => ({
  convertLabelsToKVList: () => [],
  convertKVListToLabels: () => ({}),
  extractProjectResourceName: () => "sample",
  hasProjectPermissionV2: (_project: unknown, permission: string) =>
    ["bb.projects.delete", "bb.projects.undelete", "bb.projects.update"].includes(permission),
  hasWorkspacePermissionV2: (permission: string) => mocks.canReadSettings && permission === "bb.settings.get",
}));
vi.mock("@/utils/featureGates", () => ({ sqlReviewV2Enabled: () => true }));
vi.mock("@/components/FeatureBadge", () => ({ FeatureBadge: () => null }));
vi.mock("@/components/LabelListEditor", () => ({ LabelListEditor: () => null }));
vi.mock("@/components/PermissionGuard", () => ({
  PermissionGuard: ({ children }: { children: ReactNode }) => children,
}));
vi.mock("@/components/ResourceIdField", () => ({ ResourceIdField: () => null }));
vi.mock("./ProjectExportDestinationField", () => ({
  ProjectExportDestinationField: () => null,
}));

afterEach(() => {
  cleanup();
  mocks.canReadSettings=false;
  vi.clearAllMocks();
  vi.restoreAllMocks();
});

describe("ProjectSettingsPage", () => {
  test("opens approval details independently of the request role switch", async()=>{
    mocks.canReadSettings=true;
    mocks.project=create(ProjectSchema,{name:"projects/sample",title:"Sample project",state:State.ACTIVE});
    render(<ProjectSettingsPage/>);
    const trigger=await screen.findByRole("button",{name:/Allow request role: No approval flow configured/i});
    const control=screen.getByRole("switch",{name:"Allow request role"});
    const checked=control.getAttribute("aria-checked");
    expect(screen.queryByRole("link",{name:"View approval flow"})).toBeNull();
    fireEvent.click(trigger);
    const link=await screen.findByRole("link",{name:"View approval flow"});
    expect(link).toHaveAttribute("href","/approval");
    expect(trigger).toHaveAttribute("aria-expanded","true");
    fireEvent.keyDown(link,{key:"Escape"});
    await vi.waitFor(()=>expect(trigger).toHaveAttribute("aria-expanded","false"));
    expect(control.getAttribute("aria-checked")).toBe(checked);
  });

  test("does not offer permanent deletion for an active project", () => {
    mocks.project = create(ProjectSchema, {
      name: "projects/sample",
      title: "Sample project",
      state: State.ACTIVE,
    });
    render(<ProjectSettingsPage />);

    expect(screen.getByRole("button", { name: "Delete" })).toBeDisabled();
    expect(screen.queryByRole("alertdialog")).toBeNull();
  });

  test("shows concise impacts and the physical sample exception without sample metadata or requests", async () => {
    mocks.project = create(ProjectSchema, {
      name: "projects/sample",
      title: "Sample project",
      state: State.DELETED,
    });
    render(<ProjectSettingsPage />);
    const fetch = vi.spyOn(globalThis, "fetch");

    fireEvent.click(screen.getByRole("button", { name: "Delete" }));

    const dialog = await screen.findByRole("alertdialog");
    expect(dialog).toHaveAccessibleName('Delete "Sample project"?');
    expect(within(dialog).getAllByRole("listitem")).toHaveLength(2);
    expect(within(dialog).getAllByRole("paragraph")).toHaveLength(2);
    expect(dialog).toHaveAccessibleDescription(/permanently deletes this project and its history/i);
    expect(dialog).toHaveAccessibleDescription(/databases on workspace instances move to Unassigned/i);
    expect(dialog).toHaveAccessibleDescription(/project instances.*removed from Bytebase/i);
    expect(dialog).toHaveAccessibleDescription(/connected databases are not dropped; Bytebase sample databases are/i);
    expect(fetch).not.toHaveBeenCalled();
  });

  test.each(["Archive failed", ""])("shows one archive error for %j", async (message) => {
    mocks.project = create(ProjectSchema, {
      name: "projects/sample",
      title: "Sample project",
      state: State.ACTIVE,
    });
    mocks.archiveProject.mockRejectedValueOnce(new Error(message));
    render(<ProjectSettingsPage />);
    fireEvent.click(screen.getByRole("button", { name: "Archive" }));
    const popover = within(await screen.findByRole("dialog"));
    fireEvent.click(popover.getByRole("button", { name: "Archive" }));
    const alert = await popover.findByRole("alert");
    expect(mocks.archiveProject).toHaveBeenCalledWith(mocks.project);
    expect(alert).toHaveTextContent(message || i18n.t("common.failed"));
    expect(alert).toHaveClass("border-error/40", "bg-error/10");
    fireEvent.click(popover.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("alert")).toBeNull();
  });

  test("keeps restore and delete failures on their own surfaces", async () => {
    mocks.project = create(ProjectSchema, {
      name: "projects/sample",
      title: "Sample project",
      state: State.DELETED,
    });
    mocks.restoreProject.mockRejectedValueOnce(new Error("Restore failed"));
    mocks.deleteProject.mockRejectedValueOnce(new Error("Delete failed"));
    render(<ProjectSettingsPage />);
    fireEvent.click(screen.getByRole("button", { name: "Restore" }));
    const restoreAlert = await screen.findByRole("alert");
    expect(mocks.restoreProject).toHaveBeenCalledWith(mocks.project);
    expect(restoreAlert).toHaveTextContent("Restore failed");
    expect(restoreAlert).toHaveClass("border-error/40", "bg-error/10");
    fireEvent.click(screen.getByRole("button", { name: "Delete" }));
    const dialog = within(await screen.findByRole("alertdialog"));
    expect(dialog.queryByRole("alert")).toBeNull();
    expect(dialog.getByRole("button", { name: "Delete" }).parentElement).toHaveClass("mt-6");
    fireEvent.click(dialog.getByRole("button", { name: "Delete" }));
    const deleteAlert = await dialog.findByRole("alert");
    expect(deleteAlert).toHaveTextContent("Delete failed");
    expect(deleteAlert).toHaveClass("border-error/40", "bg-error/10", "mt-4");
    expect(deleteAlert.nextElementSibling).toHaveClass("mt-4");
    fireEvent.click(dialog.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByRole("alert")).toBeNull();
  });

  test.each([
    ["en-US", "Archive Project"],
    ["es-ES", "Archivar Proyecto"],
    ["ja-JP", "プロジェクト をアーカイブ"],
    ["vi-VN", "Lưu trữ Dự án"],
    ["zh-CN", "归档项目"],
  ])("interpolates the archive confirmation title in %s", async (locale, title) => {
    mocks.project = create(ProjectSchema, {
      name: "projects/sample",
      title: "Sample project",
      state: State.ACTIVE,
    });
    const translations = i18n.cloneInstance({ lng: locale, initAsync: false });
    render(
      <I18nextProvider i18n={translations}>
        <ProjectSettingsPage />
      </I18nextProvider>
    );

    fireEvent.click(
      screen.getByRole("button", { name: translations.t("common.archive") })
    );

    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveAccessibleName(title);
    expect(dialog).toHaveAccessibleDescription(
      translations.t("project.settings.confirm-archive-project", {
        name: "Sample project",
      })
    );
    expect(dialog).not.toHaveTextContent("{{");
    expect(mocks.archiveProject).not.toHaveBeenCalled();
  });
});
