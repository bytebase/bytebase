import type { MouseEvent, ReactElement, ReactNode } from "react";
import { cloneElement, createContext, useContext } from "react";
import { act } from "react";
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
  }: {
    render: ReactElement<{ onClick?: () => void; children?: ReactNode }>;
    children: ReactNode;
  }) => {
    const context = useContext(PopoverContext);
    return cloneElement(render, {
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

  test("opens project switcher only from the chevron and links title to project home", () => {
    const { container, render, unmount } = renderIntoContainer(
      <HeaderBreadcrumb />
    );

    render();

    const projectLink = container.querySelector<HTMLAnchorElement>(
      `a[data-route-name="${PROJECT_V1_ROUTE_DETAIL}"]`
    );
    expect(projectLink).not.toBeNull();
    expect(projectLink?.textContent).toContain("Recent Project");
    expect(projectLink?.dataset.projectId).toBe("recent-project");

    act(() => {
      projectLink?.click();
    });
    expect(
      container.querySelector('[data-testid="project-switch-panel"]')
    ).toBeNull();

    const projectSwitchButton = container.querySelector<HTMLButtonElement>(
      "button"
    );
    act(() => {
      projectSwitchButton?.click();
    });
    expect(
      container.querySelector('[data-testid="project-switch-panel"]')
    ).not.toBeNull();

    unmount();
  });

  test("opens project switcher from the empty project placeholder", () => {
    mocks.project = undefined;
    const { container, render, unmount } = renderIntoContainer(
      <HeaderBreadcrumb />
    );

    render();

    const projectSelector = Array.from(
      container.querySelectorAll<HTMLButtonElement>("button")
    ).find((button) => button.textContent?.includes("Select project"));
    expect(projectSelector).not.toBeUndefined();

    act(() => {
      projectSelector?.click();
    });
    expect(
      container.querySelector('[data-testid="project-switch-panel"]')
    ).not.toBeNull();

    unmount();
  });

  test("uses custom project selection when clicking the project title", () => {
    const onSelectProject = vi.fn();
    const { container, render, unmount } = renderIntoContainer(
      <HeaderBreadcrumb onSelectProject={onSelectProject} />
    );

    render();

    expect(
      container.querySelector(`a[data-route-name="${PROJECT_V1_ROUTE_DETAIL}"]`)
    ).toBeNull();
    const projectButton = Array.from(container.querySelectorAll("button")).find(
      (button) => button.textContent?.includes("Recent Project")
    );
    expect(projectButton).not.toBeUndefined();
    expect(projectButton?.classList.contains("h-7")).toBe(true);
    expect(projectButton?.classList.contains("h-auto")).toBe(false);

    act(() => {
      projectButton?.click();
    });

    expect(onSelectProject).toHaveBeenCalledTimes(1);
    expect(onSelectProject).toHaveBeenCalledWith(
      { name: "projects/recent-project", title: "Recent Project" },
      expect.objectContaining({ ctrlKey: false, metaKey: false })
    );
    expect(mocks.record).not.toHaveBeenCalled();

    unmount();
  });

  test("uses custom workspace selection when clicking the workspace title", () => {
    const { container, render, unmount } = renderIntoContainer(
      <HeaderBreadcrumb onSelectWorkspace={mocks.onSelectWorkspace} />
    );

    render();

    expect(
      container.querySelector('a[data-route-name="workspace.landing"]')
    ).toBeNull();
    const workspaceButton = Array.from(
      container.querySelectorAll("button")
    ).find((button) => button.textContent?.includes("Default Workspace"));
    expect(workspaceButton).not.toBeUndefined();
    expect(workspaceButton).not.toHaveTextContent("Free");
    expect(workspaceButton?.classList.contains("h-7")).toBe(true);
    expect(workspaceButton?.classList.contains("h-auto")).toBe(false);

    act(() => {
      workspaceButton?.click();
    });

    expect(mocks.onSelectWorkspace).toHaveBeenCalledWith(
      "workspaces/default",
      expect.objectContaining({ ctrlKey: false, metaKey: false })
    );
    expect(mocks.record).not.toHaveBeenCalled();

    unmount();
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

    const workspaceSwitchButton = Array.from(
      container.querySelectorAll("button")
    ).find((button) => button.textContent === "");
    act(() => {
      workspaceSwitchButton?.click();
    });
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

    const workspaceSwitchButton = container.querySelector<HTMLButtonElement>(
      "button"
    );
    act(() => {
      workspaceSwitchButton?.click();
    });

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

    const workspaceSwitchButton = container.querySelector<HTMLButtonElement>(
      "button"
    );
    act(() => {
      workspaceSwitchButton?.click();
    });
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
