import { Code, ConnectError } from "@connectrpc/connect";
import { act, fireEvent, render, waitFor, within } from "@testing-library/react";
import { StrictMode, type MouseEvent, type ReactNode } from "react";
import { describe, expect, test, vi } from "vitest";
import { PROJECT_V1_ROUTE_DETAIL } from "@/app/router/handles";
import type { SelectionAction } from "@/components/SelectionActionBar";
import { pushNotification } from "@/stores";
import { State } from "@/types/proto-es/v1/common_pb";
import { ProjectsPage } from "./ProjectsPage";

const mocks = vi.hoisted(() => ({
  fetchProjectList: vi.fn(),
  getProjectByName: vi.fn(),
  getProject: vi.fn(),
  batchDeleteProjects: vi.fn(),
  archiveProject: vi.fn(),
  batchPurgeProjects: vi.fn(),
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
    updateProjectCache: vi.fn(),
    restoreProject: mocks.restoreProject,
    archiveProject: mocks.archiveProject,
    batchDeleteProjects: mocks.batchDeleteProjects,
    batchPurgeProjects: mocks.batchPurgeProjects,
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
  useTranslation: () => ({
    t: (key: string, options?: { count?: number }) => key === "project.batch.archive.title"
      ? `Archive ${options?.count}`
      : key === "project.delete-impact.connected-databases"
      ? "Connected databases are not dropped; Bytebase sample databases are."
      : key,
  }),
}));
vi.mock("@/app/router", () => ({
  router: { push: mocks.routerPush, resolve: mocks.routerResolve },
  useCurrentRoute: () => ({ query: {} }),
}));
vi.mock("@/app/router/NavigationScrollRestoration", () => ({
  useListScrollRestorationKey: () => undefined,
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
    renderActions,
  }: {
    projectList: { name: string }[];
    onRowClick?: (project: { name: string }, event: MouseEvent<HTMLElement>) => void;
    onSelectedChange: (names: string[]) => void;
    selectedProjectNames: string[];
    renderActions: (project: { name: string }) => ReactNode;
  }) => (
    <div>
      <button onClick={() => onSelectedChange(projectList.map((p) => p.name))}>Select projects</button>
      <output aria-label="Selected projects">{selectedProjectNames.join(",")}</output>
      {projectList.map((project) => (
        <div key={project.name}>
          <button
            type="button"
            onClick={(event) => onRowClick?.(project, event)}
          >
            {project.name}
          </button>
          <div role="group" aria-label={`Actions for ${project.name}`}>
            {renderActions(project)}
          </div>
        </div>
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
    useURLSearchParam: ({param}: {param: string}) => [param === "order" ? "" : params, () => {}],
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
  hasProjectPermissionV2: mocks.canManage,
}));

describe("ProjectsPage", () => {
  test.each([
    ["archive", State.ACTIVE, "dialog", mocks.batchDeleteProjects],
    ["delete", State.DELETED, "alertdialog", mocks.batchPurgeProjects],
  ] as const)("denied continuation closes pending %s without submitting it", async (action, state, role, save) => {
    vi.clearAllMocks();
    mocks.canManage.mockReturnValue(true);
    const project = { name: "projects/sample", title: "Sample", state };
    const pending = Promise.withResolvers<never>();
    mocks.fetchProjectList
      .mockResolvedValueOnce({ projects: [project], nextPageToken: "next" })
      .mockReturnValueOnce(pending.promise);
    mocks.getProjectByName.mockReturnValue(project);
    const view = render(<ProjectsPage />);
    try {
      fireEvent.click(await view.findByRole("button", { name: "common.load-more" }));
      fireEvent.click(view.getByRole("button", { name: "Select projects" }));
      fireEvent.click(view.getByRole("button", { name: `common.${action}` }));
      await view.findByRole(role);
      await act(async () => pending.reject(new ConnectError("Denied", Code.PermissionDenied)));
      await waitFor(() => expect(view.queryByRole(role)).toBeNull());
      expect(view.queryByLabelText("Selected projects")).toBeNull();
      expect(view.getByRole("alert")).toHaveTextContent("common.access-denied");
      expect(view.queryByRole("button", { name: "common.load-more" })).toBeNull();
      expect(view.queryByRole("button", { name: "common.retry" })).toBeNull();
      expect(save).not.toHaveBeenCalled();
    } finally {
      view.unmount();
      mocks.canManage.mockReturnValue(false);
    }
  });

  test("a failed refresh cannot resurrect an archived project or repeat the write", async () => {
    vi.clearAllMocks();
    mocks.canManage.mockReturnValue(true);
    const archived = { name: "projects/one", title: "One", state: State.ACTIVE };
    const other = { name: "projects/two", title: "Two", state: State.ACTIVE };
    mocks.fetchProjectList
      .mockResolvedValueOnce({ projects: [archived, other] })
      .mockRejectedValueOnce(new ConnectError("Offline", Code.Unavailable))
      .mockResolvedValueOnce({ projects: [other] });
    mocks.archiveProject.mockResolvedValueOnce(undefined);
    const view = render(<ProjectsPage />);
    try {
      const actions = await view.findByRole("group", { name: `Actions for ${archived.name}` });
      fireEvent.click(within(actions).getByRole("button", { name: "common.more-actions-for" }));
      fireEvent.click(await view.findByRole("menuitem", { name: "common.archive" }));
      fireEvent.click(within(await view.findByRole("dialog")).getByRole("button", {name:"common.archive"}));
      const retry = await view.findByRole("button", {name:"common.retry"});
      expect(view.queryByText(archived.name)).toBeNull();
      expect(view.getByText(other.name)).toBeVisible();
      fireEvent.click(retry);
      await waitFor(() => expect(mocks.fetchProjectList).toHaveBeenCalledTimes(3));
      expect(mocks.archiveProject).toHaveBeenCalledTimes(1);
    } finally {
      view.unmount();
      mocks.canManage.mockReturnValue(false);
    }
  });

  test("archive previews and submits only active targets; cancel preserves selection", async () => {
    vi.clearAllMocks();
    mocks.canManage.mockReturnValue(true);
    const projects = [
      { name: "projects/billing", title: "Billing", state: State.ACTIVE },
      { name: "projects/catalog", title: "Catalog", state: State.DELETED },
    ];
    mocks.fetchProjectList.mockResolvedValue({ projects });
    mocks.getProjectByName.mockImplementation((name) => projects.find((p) => p.name === name));
    mocks.batchDeleteProjects.mockResolvedValueOnce(undefined);
    const view = render(<ProjectsPage />);
    try {
      await view.findByRole("button", { name: projects[0].name });
      fireEvent.click(view.getByRole("button", { name: "Select projects" }));
      const open = async () => {
        fireEvent.click(view.getByRole("button", { name: "common.archive" }));
        return within(await view.findByRole("dialog", { name: "Archive 1" }));
      };
      const preview = await open();
      expect(preview.getByText("Billing")).toBeVisible();
      expect(preview.queryByText("Catalog")).toBeNull();
      fireEvent.click(preview.getByRole("button", { name: "common.cancel" }));
      expect(mocks.batchDeleteProjects).not.toHaveBeenCalled();
      expect(view.getByLabelText("Selected projects")).toHaveTextContent("projects/billing,projects/catalog");
      fireEvent.click((await open()).getByRole("button", { name: "common.archive" }));
      await waitFor(() => expect(mocks.batchDeleteProjects).toHaveBeenCalledWith(["projects/billing"]));
    } finally {
      view.unmount();
      mocks.canManage.mockReturnValue(false);
    }
  });

  test("shows the physical sample exception without sample metadata or extra requests", async () => {
    mocks.canManage.mockReturnValue(true);
    const projects = [
      { name: "projects/archived", title: "Archived project", state: State.DELETED },
      { name: "projects/second", title: "Second project", state: State.DELETED },
    ];
    mocks.fetchProjectList.mockResolvedValue({ projects, nextPageToken: "" });
    mocks.getProjectByName.mockImplementation((name: string) => projects.find((project) => project.name === name));
    const view = render(<ProjectsPage />);
    await view.findByRole("button", { name: projects[0].name });
    const fetch = vi.spyOn(globalThis, "fetch");
    const projectQueries = mocks.fetchProjectList.mock.calls.length;
    const projectReadbacks = mocks.getProject.mock.calls.length;
    fireEvent.click(view.getByRole("button", { name: "Select projects" }));
    fireEvent.click(view.getByRole("button", { name: "common.delete" }));

    const dialog = await view.findByRole("alertdialog");
    expect(within(dialog).getAllByRole("paragraph")).toHaveLength(2);
    const impacts = within(dialog).getAllByRole("listitem");
    expect(impacts.map((impact) => impact.textContent)).toEqual([
      "project.delete-impact.workspace-databases",
      "project.delete-impact.project-instances",
    ]);
    expect(dialog).toHaveAccessibleDescription(/connected databases are not dropped; Bytebase sample databases are/i);
    expect(within(dialog).queryByText("project.batch.delete.warning")).toBeNull();
    expect(fetch).not.toHaveBeenCalled();
    expect(mocks.fetchProjectList).toHaveBeenCalledTimes(projectQueries);
    expect(mocks.getProject).toHaveBeenCalledTimes(projectReadbacks);
    view.unmount();
    fetch.mockRestore();
    mocks.canManage.mockReturnValue(false);
  });

  test.each([
    ["an active project", [State.ACTIVE]],
    ["a mixed selection", [State.ACTIVE, State.DELETED]],
  ] as const)("does not offer permanent deletion for %s", async (_, states) => {
    mocks.canManage.mockReturnValue(true);
    const projects = states.map((state, index) => ({ name: `projects/project-${index}`, state }));
    mocks.fetchProjectList.mockResolvedValue({ projects, nextPageToken: "" });
    mocks.getProjectByName.mockImplementation((name: string) => projects.find((p) => p.name === name));
    const view = render(<ProjectsPage />);
    await view.findByRole("button", { name: projects[0].name });
    fireEvent.click(view.getByRole("button", { name: "Select projects" }));

    expect(view.getByRole("button", { name: "common.delete" })).toBeDisabled();
    expect(view.queryByRole("alertdialog")).toBeNull();
    view.unmount();
    mocks.canManage.mockReturnValue(false);
  });

  test("does not archive an ineligible project after opening confirmation", async () => {
    vi.clearAllMocks();
    mocks.canManage.mockReturnValue(true);
    const project = { name: "projects/review", title: "Review", state: State.ACTIVE };
    mocks.fetchProjectList.mockResolvedValue({ projects: [project], nextPageToken: "" });
    mocks.getProjectByName.mockReturnValue(project);
    const view = render(<ProjectsPage />);
    try {
      await view.findByRole("button", { name: project.name });
      fireEvent.click(view.getByRole("button", { name: "Select projects" }));
      fireEvent.click(view.getByRole("button", { name: "common.archive" }));
      const dialog = within(await view.findByRole("dialog"));
      mocks.getProjectByName.mockReturnValue({ ...project, state: State.DELETED });
      fireEvent.click(dialog.getByRole("button", { name: "common.archive" }));
      expect(await dialog.findByRole("alert")).toHaveTextContent("common.failed");
      expect(mocks.batchDeleteProjects).not.toHaveBeenCalled();
    } finally {
      view.unmount();
      mocks.canManage.mockReturnValue(false);
    }
  });

  test("does not purge a reviewed project restored while the confirmation is open", async () => {
    mocks.canManage.mockReturnValue(true);
    const project = { name: "projects/archived", title: "Archived project", state: State.DELETED };
    mocks.fetchProjectList.mockResolvedValue({ projects: [project], nextPageToken: "" });
    mocks.getProjectByName.mockReturnValue(project);
    const view = render(<ProjectsPage />);
    await view.findByRole("button", { name: project.name });
    fireEvent.click(view.getByRole("button", { name: "Select projects" }));
    fireEvent.click(view.getByRole("button", { name: "common.delete" }));
    const dialog = await view.findByRole("alertdialog");

    mocks.getProjectByName.mockReturnValue({ ...project, state: State.ACTIVE });
    fireEvent.click(within(dialog).getByRole("button", { name: "common.delete" }));

    const alert = await within(dialog).findByRole("alert");
    expect(alert).toHaveTextContent("common.failed");
    expect(alert).toHaveClass("border-error/40", "bg-error/10");
    expect(mocks.batchPurgeProjects).not.toHaveBeenCalled();
    view.unmount();
    mocks.canManage.mockReturnValue(false);
  });

  test.each([
    ["archive", State.ACTIVE, "dialog", mocks.batchDeleteProjects],
    ["delete", State.DELETED, "alertdialog", mocks.batchPurgeProjects],
  ] as const)("batch %s shows a single detailed error in the dialog, cleared on retry", async (action, state, role, save) => {
    vi.clearAllMocks();
    mocks.canManage.mockReturnValue(true);
    const project = { name: "projects/sample", title: "Sample", state };
    mocks.fetchProjectList.mockResolvedValue({ projects: [project], nextPageToken: "" });
    mocks.getProjectByName.mockReturnValue(project);
    save.mockRejectedValueOnce(new Error("Operation blocked by policy"));
    const view = render(<ProjectsPage />);
    try {
      await view.findByRole("button", { name: project.name });
      fireEvent.click(view.getByRole("button", { name: "Select projects" }));
      fireEvent.click(view.getByRole("button", { name: `common.${action}` }));
      const dialog = await view.findByRole(role);
      const submit = within(dialog).getByRole("button", { name: `common.${action}` });
      expect(submit.parentElement).toHaveClass("mt-6");
      fireEvent.click(submit);
      const error = await within(dialog).findByRole("alert");
      expect(error).toHaveTextContent("Operation blocked by policy");
      expect(error).toHaveTextContent(`project.batch.${action}.error`);
      expect(error).toHaveClass("mt-4");
      expect(submit.parentElement).toHaveClass("mt-4");
      expect(save).toHaveBeenCalledWith([project.name]);
      expect(pushNotification).toHaveBeenCalledWith(expect.objectContaining({
        style: "CRITICAL",
        title: `project.batch.${action}.error`,
        description: "Operation blocked by policy",
      }));
      fireEvent.click(submit);
      await waitFor(() => expect(view.queryByRole(role)).toBeNull());
      expect(save).toHaveBeenCalledTimes(2);
      expect(pushNotification).toHaveBeenLastCalledWith(expect.objectContaining({
        style: "SUCCESS",
        title: `project.batch.${action}.success`,
      }));
    } finally {
      view.unmount();
      mocks.canManage.mockReturnValue(false);
    }
  });

  test("a row archive failure keeps one detailed alert in its confirmation", async () => {
    vi.clearAllMocks();
    mocks.canManage.mockReturnValue(true);
    const project = { name: "projects/sample", title: "Sample", state: State.ACTIVE };
    mocks.fetchProjectList.mockResolvedValue({ projects: [project], nextPageToken: "" });
    mocks.archiveProject.mockRejectedValueOnce(new Error("Operation blocked by policy"));
    const view = render(<ProjectsPage />);
    try {
      const actions = await view.findByRole("group", { name: `Actions for ${project.name}` });
      fireEvent.click(within(actions).getByRole("button"));
      fireEvent.click(await view.findByRole("menuitem", { name: "common.archive" }));
      const popover = within(await view.findByRole("dialog"));
      fireEvent.click(popover.getByRole("button", { name: "common.archive" }));
      expect(await popover.findByRole("alert")).toHaveTextContent("Operation blocked by policy");
      expect(mocks.archiveProject).toHaveBeenCalledWith(project);
    } finally {
      view.unmount();
      mocks.canManage.mockReturnValue(false);
    }
  });

  test("restores once and retains only projects still needing restoration after a partial failure", async () => {
    vi.clearAllMocks();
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
