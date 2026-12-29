import type { ReactElement, ReactNode } from "react";
import { cloneElement, createContext, useContext } from "react";
import { act } from "react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { createPortal } from "react-dom";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { PROJECT_V1_ROUTE_DETAIL } from "@/app/router/handles";
import { getLayerRoot } from "@/components/ui/layer";
import { DashboardSwitchContext, SidebarVisibilityContext } from "@/app/dashboard-shell";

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
  guard: vi.fn(),
  portalPopovers: false,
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
  runBeforeEachGuards: mocks.guard,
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
  useWorkspaceList: () => [],
  useSwitchWorkspace: () => mocks.switchWorkspace,
  useWorkspace: () => ({
    name: "workspaces/default",
    title: "Default Workspace",
  }),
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
  ({ HeaderBreadcrumb } = await import("./HeaderBreadcrumb"));
});

describe("HeaderBreadcrumb", () => {
  test.each([true, false])(
    "only switches workspace after an accepted dashboard navigation (blocked: %s)",
    async (blocked) => {
      const { DashboardSwitchProvider } = await import(
        "./HeaderBreadcrumb"
      );
      function SwitchAction() {
        const context = useContext(DashboardSwitchContext);
        return <button onClick={()=>context?.requestSwitch("workspaces/other")}>Switch</button>;
      }
      function Shell() {
        mocks.guard.mockReturnValue(blocked);
        return (
          <DashboardSwitchProvider>
            <SwitchAction />
          </DashboardSwitchProvider>
        );
      }
      const router = createMemoryRouter([{ path: "*", Component: Shell }], {
        initialEntries: ["/setting/general"],
      });
      const view = renderIntoContainer(<RouterProvider router={router} />);
      view.render();
      try {
        await act(async () => view.container.querySelector("button")!.click());
        expect(router.state.location.pathname).toBe(
          "/setting/general"
        );
        if (blocked) expect(mocks.switchWorkspace).not.toHaveBeenCalled();
        else
          expect(mocks.switchWorkspace).toHaveBeenCalledExactlyOnceWith(
            "workspaces/other",
            expect.any(Function), false, undefined
          );
      } finally {
        view.unmount();
        router.dispose();
      }
    }
  );

  test("closes the portaled picker when its sidebar becomes hidden", () => {
    mocks.portalPopovers = true;
    const tree = (visible: boolean) => <SidebarVisibilityContext.Provider value={visible}><div hidden={!visible}><HeaderBreadcrumb /></div></SidebarVisibilityContext.Provider>;
    const view = renderIntoContainer(tree(true));
    view.render();
    const opener = view.container.querySelector<HTMLButtonElement>("button")!;
    act(() => opener.click());
    expect(document.querySelectorAll('[data-testid="breadcrumb-popover"]')).toHaveLength(1);
    expect(document.querySelector('[data-testid="breadcrumb-popover"]')).not.toBeNull();
    view.render(tree(false));
    expect(document.querySelector('[data-testid="breadcrumb-popover"]')).toBeNull();
    view.render(tree(true));
    expect(document.querySelector('[data-testid="breadcrumb-popover"]')).toBeNull();
    expect(view.container.contains(opener)).toBe(true);
    view.unmount();
  });

  test("closes the picker and delegates creation to the persistent shell", () => {
    const requestCreate=vi.fn();
    const view=renderIntoContainer(<DashboardSwitchContext.Provider value={{requestCreate, requestSwitch:vi.fn()}}><HeaderBreadcrumb /></DashboardSwitchContext.Provider>);
    view.render();
    act(()=>view.container.querySelector("button")!.click());
    act(()=>view.container.querySelector<HTMLButtonElement>('[data-testid="project-switch-panel"] button')!.click());
    expect(requestCreate).toHaveBeenCalledOnce();
    expect(view.container.querySelector('[data-testid="breadcrumb-popover"]')).toBeNull();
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

  test("workspace opens the picker without marking a recent project as current", () => {
    const view = renderIntoContainer(<HeaderBreadcrumb currentProjectName="" />);
    view.render();
    try {
      const trigger = view.container.querySelector("button")!;
      expect(trigger).toHaveTextContent("Select project");
      expect(trigger).toHaveClass("border", "w-full");
      expect(trigger.querySelectorAll("svg")).toHaveLength(1);
      expect(trigger).not.toHaveAttribute("aria-description");
      act(() => trigger.click());
      expect(mocks.projectSwitchPanelProps).toMatchObject({ currentProjectName: "" });
      expect(view.container).not.toHaveTextContent("project.picker.editor-home");
    } finally {
      view.unmount();
    }
  });

  test.each([true,false])("uses a single picker trigger for dashboard scope (inline: %s)",(inline)=>{
    const view=renderIntoContainer(<HeaderBreadcrumb inline={inline}/>);
    view.render();
    const trigger=view.container.querySelector("button")!;
    expect(view.container.querySelectorAll("button")).toHaveLength(1);
    expect(trigger).toHaveTextContent("Recent Project");
    expect(trigger.textContent).toBe("Recent Project");
    act(()=>trigger.click());
    const picker = view.container.querySelector('[data-testid="breadcrumb-popover"]')!;
    expect(picker).not.toHaveTextContent("Default Workspace");
    expect(picker.querySelector("a")).toBeNull();
    expect(view.container.querySelector('[aria-label="common.switch-workspace"]')).toBeNull();
    expect(mocks.projectSwitchPanelProps).toMatchObject({currentProjectName:"projects/recent-project"});
    view.unmount();
  });

  test.each(["ctrlKey","metaKey"] as const)("routes SQL Editor home through the editor callback with %s", modifier=>{
    const onSelectProject=vi.fn();
    const onOpenChange = vi.fn();
    const view=renderIntoContainer(<HeaderBreadcrumb onOpenChange={onOpenChange} onSelectProject={onSelectProject} onSelectWorkspace={mocks.onSelectWorkspace}/>);
    view.render();
    act(()=>view.container.querySelector("button")!.click());
    expect(view.container.querySelector("a")).toBeNull();
    expect(mocks.projectSwitchPanelProps).toMatchObject({onSelectProject});
    expect(onOpenChange).toHaveBeenLastCalledWith(true);
    const all=Array.from(view.container.querySelectorAll("button")).find(b=>b.textContent==="project.picker.editor-home")!;
    act(()=>{all.dispatchEvent(new window.MouseEvent("click",{bubbles:true,[modifier]:true}))});
    expect(mocks.onSelectWorkspace).toHaveBeenCalledWith("workspaces/default",expect.objectContaining({[modifier]:true}));
    expect(onOpenChange).toHaveBeenLastCalledWith(false);
    expect(view.container.querySelector('[data-testid="breadcrumb-popover"]')).toBeNull();
    view.unmount();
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
