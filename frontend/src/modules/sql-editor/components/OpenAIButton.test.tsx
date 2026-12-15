import { AgentEntryPoints } from "./AgentEntryPoints";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import type { ReactElement } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  useTranslation: vi.fn(() => ({ t: (key: string) => key })),
  // Per-test controllable tab-derived state.
  tabState: {
    isDisconnected: false,
    currentMode: "SAVED_QUERY" as string | undefined,
  },
  state: { visible: false, minimized: false },
  toggle: vi.fn(),
  useSettingV1Store: vi.fn(),
  aiEnabled: true as boolean | undefined,
  aiSetting: undefined as unknown,
  getOrFetchSettingByName: vi.fn().mockResolvedValue(undefined),
  hasWorkspacePermissionV2: vi.fn(() => true),
  routerPush: vi.fn(),
}));

vi.mock("react-i18next", () => ({
  useTranslation: mocks.useTranslation,
}));

vi.mock("@/stores", () => ({
  useSettingV1Store: mocks.useSettingV1Store,
}));

vi.mock("@/stores/app", () => {
  const state = {
    get serverInfo() {
      return { aiEnabled: mocks.aiEnabled };
    },
    getOrFetchSettingByName: mocks.getOrFetchSettingByName,
    getSettingByName: () => mocks.aiSetting,
  };
  return {
    useAppStore: Object.assign(
      (selector: (s: typeof state) => unknown) => selector(state),
      { getState: () => state }
    ),
  };
});

// Zustand tab store — derived hook + selector hook for connection/mode.
vi.mock("@/modules/sql-editor/store/tab", () => ({
  useIsDisconnected: () => mocks.tabState.isDisconnected,
  useSQLEditorTabState: (
    selector: (s: {
      currentTabId: string;
      tabsById: Map<string, { mode: string | undefined }>;
    }) => unknown
  ) =>
    selector({
      currentTabId: "tab1",
      tabsById: new Map([["tab1", { mode: mocks.tabState.currentMode }]]),
    }),
}));

vi.mock("@/modules/agent/store/agent", () => ({
  useAgentStore: (selector: (s: typeof mocks.state & { toggle: () => void }) => unknown) => selector({ ...mocks.state, toggle: mocks.toggle }),
}));

vi.mock("@/utils", () => ({
  hasWorkspacePermissionV2: mocks.hasWorkspacePermissionV2,
}));

vi.mock("@/app/router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/app/router")>()),
  router: {
    push: mocks.routerPush,
    resolve: (to: unknown) => ({ href: String(to), fullPath: String(to) }),
  },
}));

vi.mock("@/components/ui/tooltip", () => ({
  Tooltip: ({
    children,
    content,
  }: {
    children: React.ReactNode;
    content: React.ReactNode;
  }) => (
    <div data-testid="tooltip" data-content={String(content)}>
      {children}
    </div>
  ),
}));

let OpenAIButton: typeof import("./OpenAIButton").OpenAIButton;

const renderIntoContainer = (element: ReactElement) => {
  const container = document.createElement("div");
  const root = createRoot(container);
  document.body.appendChild(container);
  return {
    container,
    render: () => {
      act(() => {
        root.render(element);
      });
    },
    unmount: () => {
      act(() => {
        root.unmount();
      });
      container.remove();
    },
  };
};

// Default state: connected, saved query mode, AI enabled, visible=false
type StateValues = {
  isDisconnected: boolean;
  currentMode: string | undefined;
  visible: boolean;
  openAIEnabled: boolean;
};

const setupDefaultMocks = (overrides: Partial<StateValues> = {}) => {
  const values: StateValues = {
    isDisconnected: false,
    currentMode: "SAVED_QUERY",
    visible: false,
    openAIEnabled: true,
    ...overrides,
  };

  mocks.state.visible = values.visible;
  mocks.tabState.isDisconnected = values.isDisconnected;
  mocks.tabState.currentMode = values.currentMode;

  mocks.aiEnabled = values.openAIEnabled;
  mocks.aiSetting = { value: { value: { case: "ai", value: { enabled: values.openAIEnabled } } } };
};

beforeEach(async () => {
  vi.clearAllMocks();
  mocks.useTranslation.mockReturnValue({ t: (key: string) => key });
  mocks.hasWorkspacePermissionV2.mockReturnValue(true);
  ({ OpenAIButton } = await import("./OpenAIButton"));
});

describe("OpenAIButton", () => {
  test.each([true, false])("uses the compact Agent identity when configured=%s", (openAIEnabled) => {
    setupDefaultMocks({ openAIEnabled });
    const view = renderIntoContainer(<OpenAIButton />);
    try {
      view.render();
      const button = view.container.querySelector("button")!;
      expect(button).toHaveAttribute("aria-label", "agent.self");
      expect(button).toHaveClass("h-7", "text-control");
      expect(button).not.toHaveClass("border", "text-accent");
      expect(button).toHaveTextContent("");
      expect(button.querySelector("svg")).toHaveClass("lucide-bot");
      expect(button.querySelector("svg")).toHaveAttribute("width", "16");
      expect(button.querySelector("svg")).toHaveAttribute("aria-hidden", "true");
    } finally {
      view.unmount();
    }
  });

  test("exposes exactly one trigger as toolbars mount and unmount", () => {
    setupDefaultMocks();
    const container = document.createElement("div");
    const root = createRoot(container);
    const renderEntries = (toolbar: boolean) => act(() => root.render(
      <AgentEntryPoints>
        <div data-testid="fallback"><OpenAIButton fallback /></div>
        {toolbar && <div data-testid="native"><OpenAIButton /></div>}
      </AgentEntryPoints>
    ));
    try {
      for (const toolbar of [false, true, false]) {
        renderEntries(toolbar);
        expect(container.querySelectorAll("button")).toHaveLength(1);
        expect(container.querySelector(`[data-testid="${toolbar ? "native" : "fallback"}"] button`)).not.toBeNull();
      }
    } finally {
      act(() => root.unmount());
    }
  });

  test("does not show configuration recovery for an unresolved setting", () => {
    setupDefaultMocks();
    mocks.aiSetting = undefined;
    const view = renderIntoContainer(<OpenAIButton />);
    view.render();
    expect(view.container.querySelector("button")).not.toHaveAttribute("aria-haspopup");
    expect(document.body.textContent).not.toContain("plugin.ai.not-configured.self");
    view.unmount();
  });

  test.each([undefined, { value: { value: { case: "ai", value: { enabled: false } } } }])(
    "opens the enabled Agent without access to a current AI setting (%s)",
    (aiSetting) => {
      setupDefaultMocks();
      mocks.aiSetting = aiSetting;
      mocks.hasWorkspacePermissionV2.mockReturnValue(false);
      const view = renderIntoContainer(<OpenAIButton />);
      try {
        view.render();
        fireEvent.click(view.container.querySelector("button")!);

        expect(mocks.toggle).toHaveBeenCalledOnce();
        expect(mocks.getOrFetchSettingByName).not.toHaveBeenCalled();
        expect(screen.queryByRole("dialog", { name: "agent.self" })).toBeNull();
      } finally {
        view.unmount();
      }
    }
  );

  test("uses public disabled readiness despite a stale enabled private setting", async () => {
    setupDefaultMocks({ openAIEnabled: false });
    mocks.aiSetting = { value: { value: { case: "ai", value: { enabled: true } } } };
    const view = renderIntoContainer(<OpenAIButton />);
    try {
      view.render();
      fireEvent.click(view.container.querySelector("button")!);

      expect(await screen.findByRole("dialog", { name: "agent.self" })).toBeVisible();
      expect(mocks.toggle).not.toHaveBeenCalled();
      expect(mocks.getOrFetchSettingByName).not.toHaveBeenCalled();
    } finally {
      view.unmount();
    }
  });

  test("does not treat unknown public readiness as disabled AI", () => {
    setupDefaultMocks({ openAIEnabled: false });
    mocks.aiEnabled = undefined;
    const view = renderIntoContainer(<OpenAIButton />);
    try {
      view.render();
      fireEvent.click(view.container.querySelector("button")!);

      expect(mocks.toggle).toHaveBeenCalledOnce();
      expect(mocks.getOrFetchSettingByName).not.toHaveBeenCalled();
      expect(screen.queryByRole("dialog", { name: "agent.self" })).toBeNull();
    } finally {
      view.unmount();
    }
  });
  test("offers the shared Agent when disconnected", () => {
    setupDefaultMocks({ isDisconnected: true });
    const { container, render, unmount } = renderIntoContainer(
      <OpenAIButton />
    );
    render();

    expect(container.querySelector("button")).not.toBeNull();

    unmount();
  });

  test("offers the shared Agent when not in SAVED_QUERY mode", () => {
    setupDefaultMocks({ currentMode: "ADMIN" });
    const { container, render, unmount } = renderIntoContainer(
      <OpenAIButton />
    );
    render();

    expect(container.querySelector("button")).not.toBeNull();

    unmount();
  });

  test("opens configuration recovery by clicking the unconfigured Agent", async () => {
    setupDefaultMocks({ openAIEnabled: false });
    const view = renderIntoContainer(<OpenAIButton />);
    try {
      view.render();
      const button = view.container.querySelector("button")!;
      expect(document.body.textContent).not.toContain("plugin.ai.not-configured.self");

      fireEvent.click(button);

      await waitFor(() => {
        expect(document.body.textContent).toContain("plugin.ai.not-configured.self");
      });
      expect(screen.getByRole("dialog", { name: "agent.self" })).toBeVisible();
      expect(mocks.toggle).not.toHaveBeenCalled();
    } finally {
      view.unmount();
    }
  });

  test("keeps hover recovery available without toggling the Agent", async () => {
    setupDefaultMocks({ openAIEnabled: false });
    const view = renderIntoContainer(<OpenAIButton />);
    try {
      view.render();
      fireEvent.mouseEnter(view.container.querySelector("button")!);

      await waitFor(() => {
        expect(document.body.textContent).toContain("plugin.ai.not-configured.self");
      });
      expect(mocks.toggle).not.toHaveBeenCalled();
    } finally {
      view.unmount();
    }
  });

  test("opens configuration recovery from keyboard activation and focuses Configure", async () => {
    setupDefaultMocks({ openAIEnabled: false });
    const view = renderIntoContainer(<OpenAIButton />);
    try {
      view.render();
      const button = view.container.querySelector("button")!;
      expect(button).toHaveAttribute("aria-haspopup", "dialog");
      expect(button).toHaveAttribute("aria-expanded", "false");
      expect(button).not.toHaveAttribute("aria-disabled", "true");
      expect(button.tabIndex).toBe(0);

      act(() => button.focus());
      fireEvent.keyDown(button, { key: "Enter" });
      fireEvent.click(button, { detail: 0 });

      await waitFor(() => {
        expect(button).toHaveAttribute("aria-expanded", "true");
      });
      const configureLink = document.querySelector<HTMLAnchorElement>("[role='dialog'] a")!;
      const alert = screen.getByRole("alert");
      expect(alert).toHaveTextContent("plugin.ai.not-configured.self");
      expect(alert.querySelector('[data-slot="alert-actions"]')).toContainElement(configureLink);
      expect(configureLink).toHaveClass("border-control-border", "min-h-7");
      expect(configureLink.tabIndex).toBe(0);
      await waitFor(() => expect(configureLink).toHaveFocus());
      fireEvent.click(configureLink, { detail: 0 });

      expect(mocks.routerPush).toHaveBeenCalledOnce();
      expect(mocks.toggle).not.toHaveBeenCalled();
      await waitFor(() => expect(button).toHaveAttribute("aria-expanded", "false"));
    } finally {
      view.unmount();
    }
  });

  test("preserves contact-admin recovery without settings permission", async () => {
    setupDefaultMocks({ openAIEnabled: false });
    mocks.hasWorkspacePermissionV2.mockReturnValue(false);
    const view = renderIntoContainer(<OpenAIButton />);
    try {
      view.render();
      fireEvent.click(view.container.querySelector("button")!);

      await waitFor(() => {
        expect(document.body.textContent).toContain("plugin.ai.not-configured.contact-admin-to-configure");
      });
      expect(screen.getByRole("dialog", { name: "agent.self" })).toBeVisible();
      expect(document.querySelector("[role='dialog'] a")).toBeNull();
      const alert = screen.getByRole("alert");
      expect(alert).toHaveTextContent("plugin.ai.not-configured.contact-admin-to-configure");
      expect(alert.querySelector('[data-slot="alert-actions"]')).toBeNull();
      expect(mocks.toggle).not.toHaveBeenCalled();
    } finally {
      view.unmount();
    }
  });

  test("routes AI configure link to general settings with intro", async () => {
    setupDefaultMocks({ openAIEnabled: false });
    const { container, render, unmount } = renderIntoContainer(
      <OpenAIButton />
    );
    render();
    fireEvent.click(container.querySelector("button")!);

    const configureLink = await waitFor(() => {
      const link = document.querySelector<HTMLAnchorElement>("[role='dialog'] a");
      expect(link).not.toBeNull();
      return link!;
    });

    expect(configureLink).toBeTruthy();

    act(() => {
      configureLink.click();
    });

    expect(mocks.routerPush).toHaveBeenCalledWith({
      name: "setting.workspace.general",
      hash: "#ai-assistant",
      query: { intro: "ai-assistant" },
    });

    unmount();
  });

  test("uses the icon only to toggle the panel without an action menu", () => {
    setupDefaultMocks();
    const LegacyOpenAIButton = OpenAIButton as React.ComponentType<{
      statement?: string;
    }>;
    const { container, render, unmount } = renderIntoContainer(
      <LegacyOpenAIButton statement="SELECT 1" />
    );
    render();

    expect(container.querySelector("[data-testid='dropdown-menu']")).toBeNull();
    expect(
      container
        .querySelector("[data-testid='tooltip']")
        ?.getAttribute("data-content")
    ).toBe("agent.self");

    const button = container.querySelector(
      "button"
    ) as HTMLButtonElement | null;
    expect(button).not.toBeNull();

    act(() => {
      button?.click();
    });

    expect(mocks.toggle).toHaveBeenCalledOnce();

    unmount();
  });
});
