import type { ReactElement } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";

  test("keeps group changes available across portals if storage is blocked",()=>{
    mocks.currentRoute.params.projectId="storage-blocked";
    const write=vi.spyOn(Storage.prototype,"setItem").mockImplementation(()=>{throw new Error("Storage unavailable")});
    const desktop=renderIntoContainer(<ProjectSidebar/>);
    const phone=renderIntoContainer(<ProjectSidebar mobile/>);
    try {
      desktop.render();
      phone.render();
      const button=(container:HTMLElement)=>Array.from(container.querySelectorAll("button")).find(b=>b.textContent==="Database")!;
      act(()=>button(desktop.container).click());
      expect(button(phone.container)).toHaveAttribute("aria-expanded","false");
      act(()=>button(phone.container).click());
      expect(button(desktop.container)).toHaveAttribute("aria-expanded","true");
    } finally {
      write.mockRestore();
      desktop.unmount();
      phone.unmount();
    }
  });

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  currentRoute: {
    name: "workspace.project.masking-exemption",
    fullPath: "/projects/sample/masking-exemption",
    params: {
      projectId: "sample",
    } as Record<string, string>,
    query: {},
  },
  viewedPlan: undefined as
    | { name: string; isReleaseBacked: boolean }
    | undefined,
  defaultProject: "",
  currentUser: {workspace:"workspaces/default", email:"demo@example.com"},
  dev: true,
  getOrFetchProjectByName: vi.fn(),
  record: vi.fn(),
  push: vi.fn(),
  resolve: vi.fn(
    (target: string | { name?: string; params?: Record<string, string> }) => {
      const name = typeof target === "string" ? target : target.name;
      return {
        href: `/${name ?? ""}`,
        fullPath: `/${name ?? ""}`,
      };
    }
  ),
}));

const t = vi.hoisted(
  () => (key: string, options?: { count?: number }) =>
    ({
      "common.database": "Database",
      "common.databases": "Databases",
      "common.groups": "Groups",
      "common.home": "Home",
      "common.issues": "Issues",
      "common.instances": "Instances",
      "common.manage": "Manage",
      "common.members": options?.count === 2 ? "Members" : "Member",
      "common.setting": "Setting",
      "common.settings": "Settings",
      "common.webhooks": "Webhooks",
      "database.sync-schema.title": "Sync Schema",
      "gitops.self": "GitOps",
      "plan.plans": "Plans",
      "project.masking-exemption.self": "Masking Exemptions",
      "release.releases": "Releases",
      "settings.members.service-accounts": "Service Accounts",
      "settings.members.workload-identities": "Workload Identities",
      "settings.sidebar.audit-log": "Audit Logs",
      "settings.sidebar.data-access": "Data Access",
      "sql-review.title": "SQL Review",
      "sql-editor.access-grants": "Access Grants",
    })[key] ?? key
);

vi.mock("react-i18next", () => ({
  initReactI18next: {
    type: "3rdParty",
    init: vi.fn(),
  },
  useTranslation: () => ({
    t,
  }),
}));

vi.mock("@/hooks/useRecentVisit", () => ({
  useRecentVisit: () => ({
    record: mocks.record,
  }),
}));

vi.mock("@/app/router", () => ({
  SQL_EDITOR_PROJECT_MODULE:"sql-editor.project",
  router: {
    push: mocks.push,
    resolve: mocks.resolve,
  },
  useCurrentRoute: () => mocks.currentRoute,
}));

vi.mock("@/stores/app", () => {
  const useAppStore = (
    selector: (state: {
      getOrFetchProjectByName: typeof mocks.getOrFetchProjectByName;
      serverInfo: { defaultProject: string };
      currentUser: typeof mocks.currentUser;
      viewedPlan: typeof mocks.viewedPlan;
    }) => unknown
  ) =>
    selector({
      getOrFetchProjectByName: mocks.getOrFetchProjectByName,
      serverInfo: {
        defaultProject: mocks.defaultProject,
      },
      currentUser: mocks.currentUser,
      viewedPlan: mocks.viewedPlan,
    });
  useAppStore.getState = () => ({
    getOrFetchProjectByName: mocks.getOrFetchProjectByName,
  });
  return { useAppStore };
});

vi.mock("@/utils", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/utils")>()),
  isDev: () => mocks.dev,
}));

let ProjectSidebar: typeof import("./ProjectSidebar").ProjectSidebar;

const renderIntoContainer = (element: ReactElement) => {
  const container = document.createElement("div");
  document.body.appendChild(container);
  const root = createRoot(container);
  return {
    container,
    render: () => {
      act(() => {
        root.render(element);
      });
    },
    unmount: () =>
      act(() => {
        root.unmount();
        container.remove();
      }),
  };
};

beforeEach(async () => {
  vi.clearAllMocks();
  localStorage.clear();
  mocks.currentUser={workspace:"workspaces/default",email:"demo@example.com"};
  mocks.currentRoute.name = "workspace.project.masking-exemption";
  mocks.currentRoute.params = {
    projectId: "sample",
  };
  mocks.defaultProject = "";
  mocks.dev = true;
  mocks.viewedPlan = undefined;
  ({ ProjectSidebar } = await import("./ProjectSidebar"));
});

describe("ProjectSidebar", () => {
  test("renders compact groups, 14px destinations and a project SQL Editor link", () => {
    const { container, render, unmount } = renderIntoContainer(
      <ProjectSidebar />
    );
    render();
    for (const row of container.querySelectorAll("nav a,nav button")) {
      expect(row).toHaveClass(
        "gap-2",
        "min-h-11",
        "md:min-h-7.5",
        "hover:bg-link-hover"
      );
      expect(row).toHaveClass("text-sm");
    }
    expect(container.querySelector('a[target="_blank"]')).toHaveAttribute(
      "rel",
      "noopener noreferrer"
    );
    expect(mocks.resolve).toHaveBeenCalledWith({
      name: "sql-editor.project",
      params: { project: "sample" },
    });
    unmount();
  });

  test("emphasizes only the current child", () => {
    mocks.currentRoute.name = "workspace.project.plan";
    const { container, render, unmount } = renderIntoContainer(
      <ProjectSidebar />
    );
    render();

    const childLinks = Array.from(container.querySelectorAll("a")).filter(
      (link) =>
        !["Home", "Issues", "Settings"].includes(link.textContent!.trim())
    );
    expect(childLinks.length).toBeGreaterThan(0);
    expect(container.querySelector('a[aria-current="page"]')).toHaveClass(
      "font-medium"
    );
    for (const link of childLinks) {
      expect(link).toHaveClass(
        link.hasAttribute("aria-current") ? "text-main" : "text-control",
        link.getAttribute("aria-current") === "page"
          ? "font-medium"
          : "font-normal"
      );
      expect(link.classList.contains("text-inherit")).toBe(false);
      expect(link.title).toBe(link.textContent);
    }

    unmount();
  });

  test("uses focusable buttons with expanded state for project navigation groups", () => {
    const view = renderIntoContainer(<ProjectSidebar />);
    view.render();
    const group = Array.from(view.container.querySelectorAll("button")).find(
      (button) => button.textContent?.trim() === "Data Access"
    );
    expect(group).toBeInstanceOf(HTMLButtonElement);
    expect(group?.getAttribute("aria-expanded")).toBe("true");
    act(() => {
      group?.focus();
      group?.click();
    });
    expect(document.activeElement).toBe(group);
    expect(group?.getAttribute("aria-expanded")).toBe("false");
    expect(view.container.textContent).not.toContain("Masking Exemptions");
    act(() => group?.click());
    expect(group?.getAttribute("aria-expanded")).toBe("true");
    view.unmount();
  });

  test("shows Home as the active root route, including for the default project", () => {
    mocks.defaultProject = "projects/sample";
    mocks.currentRoute.name = "workspace.project.detail";
    const { container, render, unmount } = renderIntoContainer(
      <ProjectSidebar />
    );
    render();

    const home = Array.from(container.querySelectorAll("a")).find(
      (link) => link.textContent?.trim() === "Home"
    );
    expect(home?.className).toContain("router-link-active");
    expect(home?.getAttribute("aria-current")).toBe("page");
    expect(home?.getAttribute("href")).toContain("workspace.project.detail");

    unmount();
  });

  test("opens every group on a fresh phone visit",()=>{
    const view=renderIntoContainer(<ProjectSidebar mobile/>);
    view.render();
    expect(Array.from(view.container.querySelectorAll("button[aria-expanded=true]"),row=>row.textContent)).toEqual(["CI/CD","Database","Data Access","Manage"]);
    view.unmount();
  });

  test("persists only the manually collapsed group and scopes it by project, workspace and user",()=>{
    const renderGroup=(mobile=false)=>{
      const view=renderIntoContainer(<ProjectSidebar mobile={mobile}/>);
      view.render();
      const group=Array.from(view.container.querySelectorAll("button")).find(b=>b.textContent==="Data Access")!;
      expect(view.container.querySelectorAll('[aria-expanded=true]').length).toBeGreaterThanOrEqual(3);
      return {group,unmount:view.unmount};
    };
    const first=renderGroup();
    act(()=>first.group.click());
    expect(first.group).toHaveAttribute("aria-description","Masking Exemptions");
    expect(first.group).not.toHaveAttribute("aria-current");
    expect(first.group).toHaveClass("bg-link-hover");
    first.unmount();
    const expectSaved=(closed:boolean)=>{
      const view=renderGroup(true);
      expect(view.group).toHaveAttribute("aria-expanded",String(!closed));
      view.unmount();
    };
    mocks.currentRoute.name="workspace.project.issue";
    expectSaved(true);
    mocks.currentRoute.name="workspace.project.masking-exemption";
    expectSaved(true);
    mocks.currentRoute.params.projectId="second";
    expectSaved(false);
    mocks.currentRoute.params.projectId="sample";
    mocks.currentUser.workspace="workspaces/second";
    expectSaved(false);
    mocks.currentUser.workspace="workspaces/default";
    mocks.currentUser.email="other@example.com";
    expectSaved(false);
    mocks.currentUser.email="demo@example.com";
    expectSaved(true);
  });

  test("renders project instances before databases", () => {
    const { container, render, unmount } = renderIntoContainer(
      <ProjectSidebar />
    );
    render();

    const labels = Array.from(container.querySelectorAll("a")).map((link) =>
      link.textContent?.trim()
    );
    expect(labels.indexOf("Instances")).toBeGreaterThan(-1);
    expect(labels.indexOf("Instances")).toBeLessThan(
      labels.indexOf("Databases")
    );

    unmount();
  });

  test("hides project instances for the default project", () => {
    mocks.defaultProject = "projects/sample";
    const { container, render, unmount } = renderIntoContainer(
      <ProjectSidebar />
    );
    render();

    expect(container.textContent).not.toContain("Instances");

    unmount();
  });

  test("renders project instances in release builds", () => {
    mocks.dev = false;
    const { container, render, unmount } = renderIntoContainer(
      <ProjectSidebar />
    );
    render();

    expect(container.textContent).toContain("Instances");

    unmount();
  });

  test("renders the settings route with a plural label", () => {
    const { container, render, unmount } = renderIntoContainer(
      <ProjectSidebar />
    );
    render();

    const settingsLink = Array.from(container.querySelectorAll("a")).find(
      (link) => link.textContent?.includes("Settings")
    );

    expect(settingsLink).toBeTruthy();

    unmount();
  });

  test("keeps child route labels on one line", () => {
    const { container, render, unmount } = renderIntoContainer(
      <ProjectSidebar />
    );
    render();

    const maskingExemptionsLink = Array.from(
      container.querySelectorAll("a")
    ).find((link) => link.textContent?.includes("Masking Exemptions"));

    expect(maskingExemptionsLink?.className).toContain("whitespace-nowrap");

    unmount();
  });

  test("does not render the workspace logo in the sidebar", () => {
    const { container, render, unmount } = renderIntoContainer(
      <ProjectSidebar />
    );
    render();

    expect(container.querySelector("nav > a > img")).toBeNull();
    expect(
      container.querySelector("nav > div:last-child")?.className
    ).toContain("py-2");

    unmount();
  });

  describe("CI/CD entries", () => {
    const activeLabels = (container: HTMLElement) =>
      Array.from(container.querySelectorAll("a"))
        .filter((link) => link.className.includes("router-link-active"))
        .map((link) => link.textContent?.trim());

    const renderAt = (name: string, params: Record<string, string> = {}) => {
      mocks.currentRoute.name = name;
      mocks.currentRoute.params = { projectId: "sample", ...params };
      const view = renderIntoContainer(<ProjectSidebar />);
      view.render();
      return view;
    };

    test("lists Plans and Releases without a GitOps entry", () => {
      const { container, unmount } = renderAt("workspace.project.plan");

      const labels = Array.from(container.querySelectorAll("a")).map((link) =>
        link.textContent?.trim()
      );
      expect(labels).toEqual(expect.arrayContaining(["Plans", "Releases"]));
      expect(labels).not.toContain("GitOps");

      unmount();
    });

    test("highlights Releases on the GitOps setup page", () => {
      const { container, unmount } = renderAt("workspace.project.gitops");

      expect(activeLabels(container)).toEqual(["Releases"]);

      unmount();
    });

    test("highlights Releases on a GitOps Plan's detail page", () => {
      mocks.viewedPlan = {
        name: "projects/sample/plans/7",
        isReleaseBacked: true,
      };
      const { container, unmount } = renderAt(
        "workspace.project.plan.detail.rollout",
        { planId: "7" }
      );

      expect(activeLabels(container)).toEqual(["Releases"]);

      unmount();
    });

    test("highlights Plans on a ClickOps Plan's detail page", () => {
      mocks.viewedPlan = {
        name: "projects/sample/plans/7",
        isReleaseBacked: false,
      };
      const { container, unmount } = renderAt("workspace.project.plan.detail", {
        planId: "7",
      });

      expect(activeLabels(container)).toEqual(["Plans"]);

      unmount();
    });

    test("ignores a GitOps Plan viewed before the current one", () => {
      mocks.viewedPlan = {
        name: "projects/sample/plans/6",
        isReleaseBacked: true,
      };
      const { container, unmount } = renderAt("workspace.project.plan.detail", {
        planId: "7",
      });

      expect(activeLabels(container)).toEqual(["Plans"]);

      unmount();
    });

    test("lists SQL Review, whichever SQL review the workspace runs", () => {
      const { container, unmount } = renderAt("workspace.project.detail");

      const labels = Array.from(container.querySelectorAll("a")).map((link) =>
        link.textContent?.trim()
      );
      expect(labels).toContain("SQL Review");

      unmount();
    });

    test("hides CI/CD for the default project", () => {
      mocks.defaultProject = "projects/sample";
      const { container, unmount } = renderAt("workspace.project.detail");

      expect(container.textContent).not.toContain("Plans");
      expect(container.textContent).not.toContain("Releases");

      unmount();
    });
  });
});
