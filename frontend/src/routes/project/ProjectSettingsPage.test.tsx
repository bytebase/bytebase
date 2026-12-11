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
  archiveProject: vi.fn(),
}));

vi.mock("@/app/router", () => ({
  router: { push: vi.fn() },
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
  useWorkspaceApprovalSettingStore: { getState: vi.fn() },
}));
vi.mock("@/types", () => ({ isDefaultProject: () => false }));
vi.mock("@/utils", () => ({
  convertLabelsToKVList: () => [],
  convertKVListToLabels: () => ({}),
  extractProjectResourceName: () => "sample",
  hasProjectPermissionV2: (_project: unknown, permission: string) =>
    permission === "bb.projects.delete" || permission === "bb.projects.update",
  hasWorkspacePermissionV2: () => false,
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
  vi.clearAllMocks();
  vi.restoreAllMocks();
});

describe("ProjectSettingsPage", () => {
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
