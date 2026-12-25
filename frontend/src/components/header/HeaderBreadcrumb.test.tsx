import type { MouseEvent, ReactElement, ReactNode } from "react";
import { cloneElement, createContext, useContext } from "react";
import { act } from "react";
import { createMemoryRouter, RouterProvider, useBlocker } from "react-router";
import { createPortal } from "react-dom";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { PROJECT_V1_ROUTE_DETAIL } from "@/app/router/handles";
import { getLayerRoot } from "@/components/ui/layer";
import { SidebarVisibilityContext } from "@/app/dashboard-shell";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  currentRoute: {
    name: "workspace.project.database",
    fullPath: "/projects/recent-project/databases",
    params: {
      projectId: "recent-project",
    },
    query: {},
  },
  record: vi.fn(),
  resolve: vi.fn(({ name }: { name: string }) => ({
    fullPath: `/${name}`,
  })),
  project: {
    name: "projects/recent-project",
    title: "Recent Project",
  } as { name: string; title: string } | undefined,
  projectSwitchPanelProps: undefined as
    | { excludeDefaultProject?: boolean }
    | undefined,
  onSelectWorkspace: vi.fn(),
  switchWorkspace: vi.fn(),
  portalPopovers: false,
  workspaceList: [
    {
      name: "workspaces/default",
      title: "Default Workspace",
    },
  ],
}));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({
    t: (key: string) =>
      ({
        "project.select": "Select project",
        "subscription.plan.free.title": "Free",
      })[key] ?? key,
  }),
}));

vi.mock("@/app/router", () => ({
  useCurrentRoute: () => mocks.currentRoute,
  useNavigate: () => ({
    resolve: mocks.resolve,
  }),
  WORKSPACE_ROUTE_LANDING: "workspace.landing",
}));

vi.mock("@/hooks/useAppState", () => ({
  useProject: () => mocks.project,
  useRecentVisit: () => ({
    record: mocks.record,
  }),
  useSubscription: () => ({
    subscription: undefined,
  }),
  useSwitchWorkspace: () => mocks.switchWorkspace,
  useWorkspace: () => ({
    name: "workspaces/default",
    title: "Default Workspace",
  }),
  useWorkspaceList: () => mocks.workspaceList,
}));

vi.mock("@/components/RouterLink", () => ({
  RouterLink: ({
    to,
    children,
    className,
    onClick,
  }: {
    to: { name?: string; params?: Record<string, string | undefined> };
    children: ReactNode;
    className?: string;
    onClick?: () => void;
  }) => (
    <a
      className={className}
      data-route-name={to.name}
      data-project-id={to.params?.projectId}
      href={`/${to.name ?? ""}`}
      onClick={(event: MouseEvent<HTMLAnchorElement>) => {
        event.preventDefault();
        onClick?.();
      }}
    >
      {children}
    </a>
  ),
}));

type PopoverContextValue = {
  open: boolean;
  onOpenChange: (open: boolean) => void;
};

const PopoverContext = createContext<PopoverContextValue | undefined>(
  undefined
);

vi.mock("@/components/ui/popover", () => ({
  Popover: ({
    open,
    onOpenChange,
    children,
  }: PopoverContextValue & { children: ReactNode }) => (
    <PopoverContext.Provider value={{ open, onOpenChange }}>
      {children}
    </PopoverContext.Provider>
  ),
  PopoverContent: ({ children }: { children: ReactNode }) => {
    const context = useContext(PopoverContext);
    if (!context?.open) return null;
    const popup = <div data-testid="breadcrumb-popover">{children}</div>;
    return mocks.portalPopovers ? createPortal(popup, getLayerRoot("overlay")) : popup;
  },
  PopoverTrigger: ({
    render,
    children,
    ...attrs
  }: {
    render: ReactElement<{ onClick?: () => void; children?: ReactNode }>;
    children: ReactNode;
  }) => {
    const context = useContext(PopoverContext);
    return cloneElement(render ?? <button type="button"/>, {
      ...attrs,
      onClick: () => context?.onOpenChange(!context.open),
      children,
    });
  },
}));

vi.mock("@/components/header/ProjectSwitchPanel", () => ({
  ProjectSwitchPanel: (props: { excludeDefaultProject?: boolean; onRequestCreate?: () => void }) => {
    mocks.projectSwitchPanelProps = props;
    return <div data-testid="project-switch-panel"><button type="button" onClick={props.onRequestCreate}>Create project</button></div>;
  },
}));

vi.mock("@/components/header/ProjectCreateDialog", () => ({
  ProjectCreateDialog: ({ open }: { open: boolean }) => open ? createPortal(<div data-testid="project-create-dialog" />, getLayerRoot("overlay")) : null,
}));

let HeaderBreadcrumb: typeof import("./HeaderBreadcrumb").HeaderBreadcrumb;

const renderIntoContainer = (element: ReactElement) => {
  const container = document.createElement("div");
  document.body.appendChild(container);
  const root = createRoot(container);
  return {
    container,
    render: (nextElement = element) => {
      act(() => {
        root.render(nextElement);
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
  mocks.project = {
    name: "projects/recent-project",
    title: "Recent Project",
  };
  mocks.projectSwitchPanelProps = undefined;
  mocks.portalPopovers = false;
  mocks.workspaceList = [
    {
      name: "workspaces/default",
      title: "Default Workspace",
    },
  ];
  ({ HeaderBreadcrumb } = await import("./HeaderBreadcrumb"));
});

describe("HeaderBreadcrumb", () => {
  test.each([true, false])(
    "only switches workspace after an accepted dashboard navigation (blocked: %s)",
    async (blocked) => {
      const { DashboardSwitchProvider } = await import(
        "./HeaderBreadcrumb"
      );
      mocks.workspaceList.push({
        name: "workspaces/other",
        title: "Other Workspace",
      });
      function Shell() {
        useBlocker(blocked);
        return (
          <DashboardSwitchProvider>
            <HeaderBreadcrumb />
          </DashboardSwitchProvider>
        );
      }
      const router = createMemoryRouter([{ path: "*", Component: Shell }], {
        initialEntries: ["/setting/general"],
      });
      const view = renderIntoContainer(<RouterProvider router={router} />);
      view.render();
      try {
        const button = (selector: string) =>
          view.container.querySelector<HTMLButtonElement>(selector)!;
        act(() => button("button").click());
        expect(
          view.container.querySelector('[data-route-name="workspace.project"]')
        ).not.toBeNull();
        act(() =>
          button('button[aria-label="common.switch-workspace"]').click()
        );
        const option = Array.from(
          view.container.querySelectorAll("button")
        ).find((b) => b.textContent?.includes("Other Workspace"))!;
        await act(async () => option.click());
        expect(router.state.location.pathname).toBe(
          blocked ? "/setting/general" : "/workspace.landing"
        );
        if (blocked) expect(mocks.switchWorkspace).not.toHaveBeenCalled();
        else
          expect(mocks.switchWorkspace).toHaveBeenCalledExactlyOnceWith(
            "workspaces/other",
            "/workspace.landing"
          );
      } finally {
        view.unmount();
        router.dispose();
      }
    }
  );

  test.each(["workspace", "project"])("closes the portaled %s switcher when its sidebar becomes hidden", (kind) => {
    mocks.portalPopovers = true;
    mocks.workspaceList = [
      { name: "workspaces/default", title: "Default Workspace" },
      { name: "workspaces/other", title: "Other Workspace" },
    ];
    const tree = (visible: boolean) => <SidebarVisibilityContext.Provider value={visible}><div hidden={!visible}><HeaderBreadcrumb /></div></SidebarVisibilityContext.Provider>;
    const view = renderIntoContainer(tree(true));
    view.render();
    const opener = kind === "project"
      ? view.container.querySelector<HTMLButtonElement>('button[aria-label="Select project"]')!
      : view.container.querySelector<HTMLButtonElement>("button")!;
    act(() => opener.click());
    if(kind==="workspace")act(()=>document.querySelector<HTMLButtonElement>('button[aria-label="common.switch-workspace"]')!.click());
    expect(document.querySelectorAll('[data-testid="breadcrumb-popover"]')).toHaveLength(kind==="workspace"?2:1);
    expect(document.querySelector('[data-testid="breadcrumb-popover"]')).not.toBeNull();
    view.render(tree(false));
    expect(document.querySelector('[data-testid="breadcrumb-popover"]')).toBeNull();
    view.render(tree(true));
    expect(document.querySelector('[data-testid="breadcrumb-popover"]')).toBeNull();
    expect(view.container.contains(opener)).toBe(true);
    view.unmount();
  });

  test("keeps an active project creation dialog open when its sidebar becomes hidden", () => {
    mocks.portalPopovers = true;
    const tree = (visible: boolean) => <SidebarVisibilityContext.Provider value={visible}><div hidden={!visible}><HeaderBreadcrumb /></div></SidebarVisibilityContext.Provider>;
    const view = renderIntoContainer(tree(true));
    view.render();
    act(() => view.container.querySelector<HTMLButtonElement>('button[aria-label="Select project"]')?.click());
    act(() => document.querySelector<HTMLButtonElement>('[data-testid="project-switch-panel"] button')?.click());
    const dialog = document.querySelector('[data-testid="project-create-dialog"]');
    expect(dialog).not.toBeNull();
    view.render(tree(false));
    expect(document.querySelector('[data-testid="project-create-dialog"]')).toBe(dialog);
    view.render(tree(true));
    expect(document.querySelector('[data-testid="project-create-dialog"]')).toBe(dialog);
    view.unmount();
  });

  test("keeps the complete project name available when its label is constrained", () => {
    mocks.project = {
      name: "projects/recent-project",
      title: "A long project name that must remain inspectable on a narrow phone",
    };
    const { container, render, unmount } = renderIntoContainer(
      <HeaderBreadcrumb />
    );
    try {
      render();
      const label = Array.from(container.querySelectorAll("span")).find(
        (element) => element.textContent === mocks.project?.title
      );
      expect(label).toHaveAttribute("title", mocks.project.title);
    } finally {
      unmount();
    }
  });

  test.each([true,false])("uses a single picker trigger for dashboard scope (inline: %s)",(inline)=>{
    const view=renderIntoContainer(<HeaderBreadcrumb inline={inline}/>);
    view.render();
    const trigger=view.container.querySelector("button")!;
    expect(view.container.querySelectorAll("button")).toHaveLength(1);
    expect(trigger).toHaveTextContent("Recent Project");
    expect(trigger.textContent?.includes("Default Workspace")).toBe(!inline);
    act(()=>trigger.click());
    expect(view.container.querySelector('[data-route-name="workspace.project"]')).toHaveTextContent("common.all-projects");
    expect(view.container.querySelector('[aria-label="common.switch-workspace"]')).toBeNull();
    expect(mocks.projectSwitchPanelProps).toMatchObject({currentProjectName:"projects/recent-project"});
    view.unmount();
  });

  test.each(["ctrlKey","metaKey"] as const)("routes All projects through the editor callback with %s", modifier=>{
    const onSelectProject=vi.fn();
    const view=renderIntoContainer(<HeaderBreadcrumb onSelectProject={onSelectProject} onSelectWorkspace={mocks.onSelectWorkspace}/>);
    view.render();
    act(()=>view.container.querySelector("button")!.click());
    expect(view.container.querySelector("a")).toBeNull();
    expect(mocks.projectSwitchPanelProps).toMatchObject({onSelectProject});
    const all=Array.from(view.container.querySelectorAll("button")).find(b=>b.textContent==="common.all-projects")!;
    act(()=>{all.dispatchEvent(new window.MouseEvent("click",{bubbles:true,[modifier]:true}))});
    expect(mocks.onSelectWorkspace).toHaveBeenCalledWith("workspaces/default",expect.objectContaining({[modifier]:true}));
    expect(view.container.querySelector('[data-testid="breadcrumb-popover"]')).toBeNull();
    view.unmount();
  });

  test("uses custom workspace selection when switching workspace", () => {
    mocks.workspaceList = [
      {
        name: "workspaces/default",
        title: "Default Workspace",
      },
      {
        name: "workspaces/other",
        title: "Other Workspace",
      },
    ];
    const onBeforeSwitchWorkspace = vi.fn(() => true);
    const { container, render, unmount } = renderIntoContainer(
      <HeaderBreadcrumb
        onBeforeSwitchWorkspace={onBeforeSwitchWorkspace}
        onSelectWorkspace={mocks.onSelectWorkspace}
      />
    );

    render();

    act(()=>container.querySelector("button")!.click());
    act(()=>container.querySelector<HTMLButtonElement>('[aria-label="common.switch-workspace"]')!.click());
    const otherWorkspaceButton = Array.from(
      container.querySelectorAll("button")
    ).find((button) => button.textContent?.includes("Other Workspace"));
    act(() => {
      otherWorkspaceButton?.click();
    });

    expect(onBeforeSwitchWorkspace).toHaveBeenCalledTimes(1);
    expect(mocks.onSelectWorkspace).toHaveBeenCalledWith(
      "workspaces/other",
      expect.objectContaining({ ctrlKey: false, metaKey: false })
    );
    expect(mocks.switchWorkspace).not.toHaveBeenCalled();

    unmount();
  });

  test("renders inactive workspace options as secondary actions", () => {
    mocks.workspaceList = [
      {
        name: "workspaces/default",
        title: "Default Workspace",
      },
      {
        name: "workspaces/other",
        title: "Other Workspace",
      },
    ];
    const { container, render, unmount } = renderIntoContainer(
      <HeaderBreadcrumb />
    );

    render();

    act(()=>container.querySelector("button")!.click());
    act(()=>container.querySelector<HTMLButtonElement>('[aria-label="common.switch-workspace"]')!.click());

    const otherWorkspaceButton = Array.from(
      container.querySelectorAll("button")
    ).find((button) => button.textContent?.includes("Other Workspace"));
    expect(otherWorkspaceButton?.className).not.toContain("bg-accent");
    expect(otherWorkspaceButton?.className).toContain("text-control");

    unmount();
  });

  test("checks before switching workspace", () => {
    mocks.workspaceList = [
      {
        name: "workspaces/default",
        title: "Default Workspace",
      },
      {
        name: "workspaces/other",
        title: "Other Workspace",
      },
    ];
    const onBeforeSwitchWorkspace = vi.fn(() => false);
    const { container, render, unmount } = renderIntoContainer(
      <HeaderBreadcrumb onBeforeSwitchWorkspace={onBeforeSwitchWorkspace} />
    );

    render();

    act(()=>container.querySelector("button")!.click());
    act(()=>container.querySelector<HTMLButtonElement>('[aria-label="common.switch-workspace"]')!.click());
    const otherWorkspaceButton = Array.from(
      container.querySelectorAll("button")
    ).find((button) => button.textContent?.includes("Other Workspace"));
    act(() => {
      otherWorkspaceButton?.click();
    });

    expect(onBeforeSwitchWorkspace).toHaveBeenCalledTimes(1);
    expect(mocks.switchWorkspace).not.toHaveBeenCalled();

    unmount();
  });

  test("passes default-project visibility to the project switcher", () => {
    const { container, render, unmount } = renderIntoContainer(
      <HeaderBreadcrumb projectSwitchExcludeDefaultProject={false} />
    );

    render();

    const projectSwitchButton = container.querySelector<HTMLButtonElement>(
      "button"
    );
    act(() => {
      projectSwitchButton?.click();
    });
    expect(mocks.projectSwitchPanelProps?.excludeDefaultProject).toBe(false);

    unmount();
  });
});
