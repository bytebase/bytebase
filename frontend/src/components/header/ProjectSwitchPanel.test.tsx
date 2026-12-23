import { create } from "@bufbuild/protobuf";
import { fireEvent, render, screen, within } from "@testing-library/react";
import type { MouseEvent, ReactNode } from "react";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { ProjectSchema, type Project } from "@/types/proto-es/v1/project_service_pb";

type PickerProps = {
  currentProjectName?: string;
  excludeDefaultProject?: boolean;
  onSelectProject: (project: Project, event: MouseEvent<HTMLElement>) => void;
  toolbarActions?: ReactNode;
  scrollAreaClassName?: string;
};

const project = create(ProjectSchema, {
  name: "projects/selected",
  title: "Selected project",
});

const mocks = vi.hoisted(() => ({
  record: vi.fn(),
  push: vi.fn(),
  resolve: vi.fn(({ params }: { params?: { projectId: string } }) => ({
    fullPath: params?.projectId ? `/projects/${params.projectId}` : "/landing",
  })),
  route: { params: { projectId: "current" as string | undefined } },
  requestCreate: vi.fn(),
  close: vi.fn(),
  canCreate: true,
  pickerProps: undefined as PickerProps | undefined,
}));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("@/components/ProjectPicker", () => ({
  ProjectPicker: (props: PickerProps) => {
    mocks.pickerProps = props;
    return (
      <div>
        <div role="toolbar" aria-label="Project toolbar">
          {props.toolbarActions}
        </div>
        <button onClick={(event) => props.onSelectProject(project, event)}>
          Choose project
        </button>
      </div>
    );
  },
}));

vi.mock("@/hooks/useAppState", () => ({
  useRecentVisit: () => ({ record: mocks.record }),
  useProject: (name: string) => name ? { ...project, name } : undefined,
  useWorkspacePermission: () => mocks.canCreate,
}));

vi.mock("@/app/router", () => ({
  useCurrentRoute: () => mocks.route,
  useNavigate: () => ({ resolve: mocks.resolve, push: mocks.push }),
  PROJECT_V1_ROUTE_DETAIL: "workspace.project.detail",
  WORKSPACE_ROUTE_LANDING: "workspace.landing",
}));

import { ProjectSwitchPanel } from "./ProjectSwitchPanel";

beforeEach(() => {
  vi.clearAllMocks();
  mocks.route.params.projectId = "current";
  mocks.canCreate = true;
  mocks.pickerProps = undefined;
  window.open = vi.fn();
});

const view = (props: Partial<Parameters<typeof ProjectSwitchPanel>[0]> = {}) => (
  <ProjectSwitchPanel
    onClose={mocks.close}
    onRequestCreate={mocks.requestCreate}
    {...props}
  />
);

describe("ProjectSwitchPanel", () => {
  test("passes its route context and overlay scrolling constraint to the shared picker", () => {
    render(view());
    expect(mocks.pickerProps).toEqual(expect.objectContaining({
      currentProjectName: "projects/current",
      excludeDefaultProject: true,
      scrollAreaClassName: "-mx-3 max-h-[26rem] overflow-y-auto overflow-x-hidden",
    }));
  });

  test("preserves explicit current and default-project options", () => {
    render(view({ currentProjectName: "projects/override", excludeDefaultProject: false }));
    expect(mocks.pickerProps).toEqual(expect.objectContaining({
      currentProjectName: "projects/override",
      excludeDefaultProject: false,
    }));
  });

  test("records the generic project route and closes after ordinary selection", () => {
    render(view());
    fireEvent.click(screen.getByRole("button", { name: "Choose project" }));
    expect(mocks.resolve).toHaveBeenCalledWith({
      name: "workspace.project.detail",
      params: { projectId: "selected" },
    });
    expect(mocks.record).toHaveBeenCalledExactlyOnceWith("/projects/selected");
    expect(mocks.push).toHaveBeenCalledExactlyOnceWith({ fullPath: "/projects/selected" });
    expect(mocks.close).toHaveBeenCalledOnce();
  });

  test.each(["ctrlKey", "metaKey"])("opens the generic project route for %s selection", (modifier) => {
    render(view());
    fireEvent.click(screen.getByRole("button", { name: "Choose project" }), { [modifier]: true });
    expect(window.open).toHaveBeenCalledWith("/projects/selected", "_blank");
    expect(mocks.record).toHaveBeenCalledWith("/projects/selected");
    expect(mocks.push).not.toHaveBeenCalled();
    expect(mocks.close).toHaveBeenCalledOnce();
  });

  test("delegates modified selection without generic navigation or recording", () => {
    const select = vi.fn();
    render(view({ onSelectProject: select }));
    fireEvent.click(screen.getByRole("button", { name: "Choose project" }), { metaKey: true });
    expect(select).toHaveBeenCalledWith(project, expect.objectContaining({ metaKey: true }));
    expect(mocks.resolve).not.toHaveBeenCalled();
    expect(mocks.record).not.toHaveBeenCalled();
    expect(mocks.push).not.toHaveBeenCalled();
    expect(mocks.close).toHaveBeenCalledOnce();
  });

  test("opens project creation from the shared toolbar", () => {
    render(view());
    const toolbar = screen.getByRole("toolbar", { name: "Project toolbar" });
    fireEvent.click(within(toolbar).getByRole("button", { name: "quick-action.new-project" }));
    expect(mocks.requestCreate).toHaveBeenCalledOnce();
    expect(mocks.close).not.toHaveBeenCalled();
  });

  test("does not expose project creation without permission", () => {
    mocks.canCreate = false;
    render(view());
    expect(screen.queryByRole("button", { name: "quick-action.new-project" })).toBeNull();
  });

  test.each([false, true])("returns to the workspace with modified-click semantics: modified=%s", (modified) => {
    render(view());
    fireEvent.click(screen.getByRole("button", { name: "common.back-to-workspace" }), { metaKey: modified });
    expect(mocks.record).toHaveBeenCalledWith("/landing");
    if (modified) {
      expect(window.open).toHaveBeenCalledWith("/landing", "_blank");
      expect(mocks.push).not.toHaveBeenCalled();
    } else {
      expect(mocks.push).toHaveBeenCalledWith({ name: "workspace.landing" });
    }
    expect(mocks.close).toHaveBeenCalledOnce();
  });

  test("omits Back to workspace without current project context", () => {
    mocks.route.params.projectId = undefined;
    render(view());
    expect(screen.queryByRole("button", { name: "common.back-to-workspace" })).toBeNull();
  });
});
