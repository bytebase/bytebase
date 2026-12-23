import type { ReactElement } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { screen } from "@testing-library/react";
import { beforeEach, describe, expect, test, vi } from "vitest";
import {
  SQL_EDITOR_DATABASE_MODULE,
  WORKSPACE_ROUTE_MY_ISSUES,
} from "@/app/router";
import { PlanType } from "@/types/proto-es/v1/subscription_service_pb";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  record: vi.fn(),
  openAgent: vi.fn(),
  toggleAgent: vi.fn(),
  resolve: vi.fn(({ name }: { name: string }) => ({
    href: `/${name}`,
    fullPath: `/${name}`,
  })),
  push: vi.fn(),
  currentPlan: 0,
  currentRoute: {
    name: "workspace.project.database.detail",
    fullPath: "/projects/sample-project",
    params: {
      projectId: "sample-project",
      instanceId: "prod",
      databaseName: "db",
    },
    query: {},
  },
}));

vi.mock("react-i18next", () => ({
  initReactI18next: {
    init: vi.fn(),
    type: "3rdParty",
  },
  useTranslation: () => ({
    t: (key: string) =>
      ({
        "agent.self": "Agent",
        "common.want-help": "Want help",
        "sql-editor.self": "SQL Editor",
        "issue.my-issues": "My Issues",
        "common.more": "More",
      })[key] ?? key,
  }),
}));

vi.mock("@/hooks/useAppState", () => ({
  useRecentVisit: () => ({
    record: mocks.record,
  }),
  useSubscription: () => ({
    subscription: {
      plan: mocks.currentPlan,
    },
  }),
}));

vi.mock("@/components/BytebaseLogo", () => ({
  BytebaseLogo: ({ redirect }: { redirect?: string }) => (
    <div data-testid="bytebase-logo" data-redirect={redirect} />
  ),
}));

vi.mock("@/components/header/HeaderBreadcrumb", () => ({
  HeaderBreadcrumb: () => <div data-testid="header-breadcrumb" />,
}));

vi.mock("@/components/header/ProfileMenuTrigger", () => ({
  ProfileMenuTrigger: () => <div data-testid="profile-menu-trigger" />,
}));

vi.mock("@/app/router", () => ({
  router: {
    resolve: mocks.resolve,
    push: mocks.push,
  },
  useCurrentRoute: () => mocks.currentRoute,
  useNavigate: () => ({
    resolve: mocks.resolve,
    push: mocks.push,
  }),
  WORKSPACE_ROUTE_LANDING: "workspace.landing",
  WORKSPACE_ROUTE_MY_ISSUES: "workspace.my-issues",
  SQL_EDITOR_HOME_MODULE: "sql-editor.home",
  SQL_EDITOR_PROJECT_MODULE: "sql-editor.project",
  SQL_EDITOR_DATABASE_MODULE: "sql-editor.database",
}));

vi.mock("@/utils/storage-keys", async (importOriginal) => {
  const actual = await importOriginal();
  return {
    ...(actual as Record<string, unknown>),
  };
});

vi.mock("@/modules/agent/store/agent", () => ({
  useAgentStore: {
    getState: () => ({
      open: mocks.openAgent,
      toggle: mocks.toggleAgent,
    }),
  },
}));

let DashboardHeader: typeof import("./DashboardHeader").DashboardHeader;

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
  Object.defineProperty(window, "innerWidth", {
    configurable: true,
    writable: true,
    value: 1024,
  });
  window.open = vi.fn();
  mocks.currentPlan = PlanType.FREE;
  mocks.currentRoute = {
    name: "workspace.project.database.detail",
    fullPath: "/projects/sample-project",
    params: {
      projectId: "sample-project",
      instanceId: "prod",
      databaseName: "db",
    },
    query: {},
  };
  ({ DashboardHeader } = await import("./DashboardHeader"));
});

describe("DashboardHeader", () => {
  test.each([PlanType.FREE, PlanType.ENTERPRISE])(
    "keeps secondary commands reachable through overflow on narrow phones (%s)",
    async (plan) => {
      window.innerWidth = 320;
      mocks.currentPlan = plan;
      const { container, render, unmount } = renderIntoContainer(
        <DashboardHeader showLogo showMobileSidebarToggle />
      );
      try {
        render();
        expect(container.querySelector('button[aria-label="Agent"]')).not.toBeNull();
        expect(container.querySelector('a[aria-label="SQL Editor"]')).not.toBeNull();
        expect(container.querySelector('button[aria-label="My Issues"]')).toBeNull();

        await act(async () => screen.getByRole("button", { name: "More" }).click());
        const issues = screen.getByRole("menuitem", { name: "My Issues" });
        expect(screen.queryByRole("menuitem", { name: "Want help" }) !== null).toBe(plan === PlanType.FREE);
        await act(async () => issues.click());
        expect(mocks.push).toHaveBeenCalledWith({ name: WORKSPACE_ROUTE_MY_ISSUES });
        expect(mocks.record).toHaveBeenCalledWith(`/${WORKSPACE_ROUTE_MY_ISSUES}`);
      } finally {
        unmount();
      }
    }
  );

  test("uses the shared open action for every Agent launch", async () => {
    const { container, render, unmount } = renderIntoContainer(
      <DashboardHeader showLogo={false} />
    );
    try {
      render();
      const agent = container.querySelector(
        'button[aria-label="Agent"]'
      ) as HTMLButtonElement;
      expect(agent).toHaveClass(
        "h-7",
        "border",
        "border-control-border",
        "text-control",
        "bg-transparent"
      );
      expect(agent).not.toHaveClass("text-accent", "hover:bg-accent/10");
      expect(agent.querySelector("svg")).toHaveClass("shrink-0");
      await act(async () => agent.click());
      await act(async () => agent.click());
      expect(mocks.openAgent).toHaveBeenCalledTimes(2);
      expect(mocks.toggleAgent).not.toHaveBeenCalled();
    } finally {
      unmount();
    }
  });

  test.each([390, 768])(
    "keeps the Agent button square and labeled at %ipx",
    (width) => {
      window.innerWidth = width;
      const { container, render, unmount } = renderIntoContainer(
        <DashboardHeader showLogo={false} />
      );
      try {
        render();
        const agent = container.querySelector('button[aria-label="Agent"]');
        expect(agent).toHaveClass("h-7", "w-7", "px-0", "border", "text-control");
        expect(agent).toHaveAttribute("title", "Agent");
        expect(agent).toHaveTextContent("");
        expect(agent?.querySelector("svg")).toHaveAttribute("width", "16");
      } finally {
        unmount();
      }
    }
  );

  test("renders logo, toggle, and shared entrypoints", () => {
    const onOpenMobileSidebar = vi.fn();
    const { container, render, unmount } = renderIntoContainer(
      <DashboardHeader
        showLogo
        showMobileSidebarToggle
        onOpenMobileSidebar={onOpenMobileSidebar}
      />
    );

    render();

    expect(
      container.querySelector('[data-testid="bytebase-logo"]')
    ).not.toBeNull();
    expect(
      container.querySelector('[data-testid="header-breadcrumb"]')
    ).not.toBeNull();
    expect(
      container.querySelector('[data-label="bb-header-breadcrumb-slot"]')
        ?.className
    ).toContain("hidden md:flex");
    expect(
      container.querySelector('[data-testid="profile-menu-trigger"]')
    ).not.toBeNull();

    const toggleButton = container.querySelector(
      ".md\\:hidden"
    ) as HTMLButtonElement | null;
    expect(toggleButton).not.toBeNull();
    act(() => {
      toggleButton?.click();
    });
    expect(onOpenMobileSidebar).toHaveBeenCalledTimes(1);

    unmount();
  });

  test("routes sql editor and my issues actions correctly", () => {
    const { container, render, unmount } = renderIntoContainer(
      <DashboardHeader showLogo={false} />
    );

    render();

    const sqlEditorLink = container.querySelector(
      'a[aria-label="SQL Editor"]'
    );
    expect(sqlEditorLink?.getAttribute("target")).toBe("_blank");
    expect(sqlEditorLink?.getAttribute("rel")).toBe("noopener noreferrer");
    expect(mocks.resolve).toHaveBeenCalledWith({
      name: SQL_EDITOR_DATABASE_MODULE,
      params: {
        project: "sample-project",
        instance: "prod",
        database: "db",
      },
    });

    const myIssuesButton = Array.from(
      container.querySelectorAll("button")
    ).find((button) => button.textContent?.includes("My Issues"));
    expect(myIssuesButton).not.toBeUndefined();
    act(() => {
      myIssuesButton?.click();
    });
    expect(mocks.record).toHaveBeenCalledWith(`/${WORKSPACE_ROUTE_MY_ISSUES}`);
    expect(mocks.push).toHaveBeenCalledWith({
      name: WORKSPACE_ROUTE_MY_ISSUES,
    });
    expect(localStorage.getItem("bb.components.MY_ISSUES.id")).not.toBeNull();

    unmount();
  });
});
