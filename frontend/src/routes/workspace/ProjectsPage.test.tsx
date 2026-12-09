import { act, fireEvent, render, waitFor } from "@testing-library/react";
import { StrictMode, type MouseEvent, type ReactNode } from "react";
import { describe, expect, test, vi } from "vitest";
import { PROJECT_V1_ROUTE_DETAIL } from "@/app/router/handles";
import type { SelectionAction } from "@/components/SelectionActionBar";
import { State } from "@/types/proto-es/v1/common_pb";
import { ProjectsPage } from "./ProjectsPage";

const mocks = vi.hoisted(() => ({
  fetchProjectList: vi.fn(),
  getProjectByName: vi.fn(),
  getProject: vi.fn(),
  restoreProject: vi.fn(),
  canManage: vi.fn(() => false),
  routerPush: vi.fn(),
  routerResolve: vi.fn(() => ({ fullPath: "/projects/visible" })),
}));
vi.mock("@/stores/app", () => {
  const state = {
    isLoggedIn: () => true,
    fetchProjectList: mocks.fetchProjectList,
    getProjectByName: mocks.getProjectByName,
    restoreProject: mocks.restoreProject,
  };
  return {
    useAppStore: Object.assign(
      (selector: (s: typeof state) => unknown) => selector(state),
      { getState: () => state }
    ),
  };
});
vi.mock("@/api", async (original) => ({
  ...(await original<typeof import("@/api")>()),
  projectServiceClientConnect: { getProject: mocks.getProject },
}));
vi.mock("@/stores", () => ({ pushNotification: vi.fn() }));
vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));
vi.mock("@/app/router", () => ({
  router: { push: mocks.routerPush, resolve: mocks.routerResolve },
  useCurrentRoute: () => ({ query: {} }),
}));
vi.mock("@/app/router/NavigationScrollRestoration", () => ({
  useListScrollRestorationLoadMore: () => {},
  markListScrollRestorationEntry: () => {},
}));
vi.mock("@/components/AdvancedSearch", () => ({
  AdvancedSearch: () => null,
  getValueFromScopes: () => "ACTIVE",
}));
vi.mock("@/components/header/ProjectCreateDialog", () => ({
  ProjectCreateDialog: () => null,
}));
vi.mock("@/components/PermissionGuard", () => ({
  PermissionGuard: () => null,
}));
vi.mock("@/components/SelectionActionBar", () => ({
  SelectionActionBar: ({ actions }: { actions: SelectionAction[] }) =>
    actions.filter((action) => !action.hidden).map((action) => (
      <button key={action.key} disabled={action.disabled} onClick={() => action.onClick()}>{action.label}</button>
    )),
}));
vi.mock("@/components/ProjectTable", () => ({
  ProjectTable: ({
    projectList,
    onRowClick,
    onSelectedChange,
    selectedProjectNames,
  }: {
    projectList: { name: string }[];
    onRowClick?: (project: { name: string }, event: MouseEvent<HTMLElement>) => void;
    onSelectedChange: (names: string[]) => void;
    selectedProjectNames: string[];
  }) => (
    <div>
      <button onClick={() => onSelectedChange(projectList.map((p) => p.name))}>Select projects</button>
      <output aria-label="Selected projects">{selectedProjectNames.join(",")}</output>
      {projectList.map((project) => (
        <button
          key={project.name}
          type="button"
          onClick={(event) => onRowClick?.(project, event)}
        >
          {project.name}
        </button>
      ))}
    </div>
  ),
}));
vi.mock("@/components/WorkspacePageLayout", () => {
  const Container = ({ children }: { children: ReactNode }) => (
    <div>{children}</div>
  );
  return {
    WorkspacePageLayout: Container,
    WorkspacePageContent: Container,
    WorkspacePageFooter: Container,
    WorkspacePageToolbar: Container,
  };
});
vi.mock("@/hooks/usePagedData", () => ({ PagedTableFooter: () => null }));
vi.mock("@/hooks/useSessionPageSize", () => ({
  useSessionPageSize: () => [50, () => {}],
  getPageSizeOptions: () => [50],
}));
vi.mock("@/hooks/useURLSearchParam", () => {
  const params = { query: "", scopes: [] };
  return {
    legacyStateSearchParams: () => params,
    createAdvancedSearchParser: () => () => params,
    serializeAdvancedSearch: () => "",
    useURLSearchParam: () => [params, () => {}],
  };
});
vi.mock("@/lib/productIntro", () => ({
  useProductIntro: () => {},
  CREATE_PROJECT_PRODUCT_INTRO: "create",
  CONNECT_DATABASE_PRODUCT_INTRO: "connect",
  PRODUCT_INTRO_QUERY_KEY: "intro",
}));
vi.mock("@/utils", async (original) => ({
  ...(await original<typeof import("@/utils")>()),
  hasWorkspacePermissionV2: mocks.canManage,
}));

describe("ProjectsPage", () => {
  test("restores once and retains only projects still needing restoration after a partial failure", async () => {
    mocks.canManage.mockReturnValue(true);
    const names = ["projects/ok", "projects/lost", "projects/failed"];
    const projects = names.map((name) => ({ name, state: State.DELETED }));
    mocks.fetchProjectList.mockResolvedValue({ projects, nextPageToken: "" });
    mocks.getProjectByName.mockImplementation((name: string) => projects.find((p) => p.name === name));
    const restored = new Set<string>();
    mocks.getProject.mockImplementation(async ({ name }: { name: string }) => ({
      name, state: restored.has(name) ? State.ACTIVE : State.DELETED,
    }));
    let finish!: () => void;
    const gate = new Promise<void>((resolve) => { finish = resolve; });
    mocks.restoreProject.mockImplementation(async ({ name }: { name: string }) => {
      await gate;
      if (name !== names[2]) restored.add(name);
      if (name !== names[0]) throw new Error("lost response");
    });
    const view = render(<ProjectsPage />);
    await view.findByText(names[0]);
    fireEvent.click(view.getByRole("button", { name: "Select projects" }));
    const restore = view.getByRole("button", { name: "common.restore" });
    act(() => { restore.click(); restore.click(); });
    expect(restore).toBeDisabled();
    await waitFor(() => expect(mocks.restoreProject).toHaveBeenCalledTimes(3));
    await act(async () => finish());
    await waitFor(() => expect(view.getByLabelText("Selected projects")).toHaveTextContent(/^projects\/failed$/));
    expect(mocks.fetchProjectList.mock.calls.length).toBeGreaterThan(1);
    restored.add(names[2]);
    fireEvent.click(view.getByRole("button", { name: "common.restore" }));
    await waitFor(() => expect(view.getByLabelText("Selected projects")).toBeEmptyDOMElement());
    expect(mocks.restoreProject).toHaveBeenCalledTimes(3);
    view.unmount();
    mocks.canManage.mockReturnValue(false);
  });

  test("opens Project Home from a project row and in a new tab", async () => {
    mocks.fetchProjectList.mockResolvedValue({
      projects: [{ name: "projects/visible" }],
      nextPageToken: "",
    });
    const open = vi.spyOn(window, "open").mockImplementation(() => null);
    const view = render(<ProjectsPage />);
    const row = await view.findByRole("button", { name: "projects/visible" });
    const destination = {
      name: PROJECT_V1_ROUTE_DETAIL,
      params: { projectId: "visible" },
    };

    fireEvent.click(row);
    expect(mocks.routerPush).toHaveBeenCalledWith(destination);

    fireEvent.click(row, { metaKey: true });
    expect(mocks.routerResolve).toHaveBeenLastCalledWith(destination);
    expect(open).toHaveBeenCalledWith("/projects/visible", "_blank");

    view.unmount();
    open.mockRestore();
  });

  test("restarts the canceled initial fetch during StrictMode replay", async () => {
    const signals: AbortSignal[] = [];
    mocks.fetchProjectList.mockImplementation(
      async ({ signal }: { signal: AbortSignal }) => {
        signals.push(signal);
        await Promise.resolve();
        signal.throwIfAborted();
        return { projects: [{ name: "projects/visible" }], nextPageToken: "" };
      }
    );
    const view = render(
      <StrictMode>
        <ProjectsPage />
      </StrictMode>
    );
    await waitFor(() =>
      expect(view.getByText("projects/visible")).toBeTruthy()
    );
    expect(signals).toHaveLength(2);
    expect(signals[0].aborted).toBe(true);
    expect(signals[1].aborted).toBe(false);
    view.unmount();
    expect(signals[1].aborted).toBe(true);
  });
});
