import { act } from "react";
import { render, fireEvent, cleanup } from "@testing-library/react";
import { Engine } from "@/types/proto-es/v1/common_pb";
import { Vendor } from "@/types/proto-es/v1/instance_service_pb";
import { Code, ConnectError } from "@connectrpc/connect";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  useUnsavedChangesGuard: vi.fn(),
  onDismiss: vi.fn(),
  onCreated: vi.fn(),
  prepareSampleProjectInstance: vi.fn(),
  captureMetric: vi.fn(),
  pushNotification: vi.fn(),
  openAgent: vi.fn(),
  isSaaSMode: false,
  sampleAvailable: true,
  sampleInstances: [] as { instance: string }[],
  totalInstanceCount: 0,
  instanceCountLimit: 10,
  subscriptionUnavailable: false,
  loadSubscription: vi.fn(),
  activatedInstanceCount: 0,
  instanceLicenseCount: undefined as number | undefined,
  providerProps: undefined as Record<string, unknown> | undefined,
  instanceFormContext: {
    basicInfo: { engine: 0, vendor: 0 },
    state: { isRequesting: false, isTestingConnection: false },
    setState: vi.fn(),
    valueChanged: false,
  },
}));

let CreateInstanceView: typeof import("./CreateInstanceView").CreateInstanceView;

vi.mock("./NeonImportForm", () => ({
  NeonStepIndicator: () => <div data-testid="neon-steps" />,
  NeonImportForm: ({
    active,
    onStepChange,
    onBusyChange,
    onDirtyChange,
  }: {
    active: boolean;
    onStepChange: (step: number) => void;
    onBusyChange: (busy: boolean) => void;
    onDirtyChange: (dirty: boolean) => void;
  }) => (
    <div hidden={!active}>
      <input
        aria-label="discovery draft"
        defaultValue=""
        onChange={() => onDirtyChange(true)}
      />
      <button type="button" onClick={() => onStepChange(1)}>
        mock discovered
      </button>
      <button type="button" onClick={() => onStepChange(0)}>
        mock back to connect
      </button>
      <button type="button" onClick={() => onBusyChange(true)}>
        mock busy
      </button>
    </div>
  ),
}));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({
    t: (key: string, values?: { total?: number }) => {
      const translation =
        ({
        "instance.use-sample-instance":
          "Use sample instance (Available for 7 days)",
        "instance.use-sample-instance-self-host": "Use sample instance",
        "instance.preparing-sample-instance":
          "Preparing Sample Project Instance…",
        "instance.prepare-sample-instance-failed":
          "Failed to prepare Sample Project Instance.",
        "instance.sample-project-instance-description":
          "Use a Sample Project Instance to explore Bytebase with a ready-to-use database for 7 days.",
        "instance.sample-project-instance-description-self-host":
          "Use a Sample Project Instance to explore Bytebase with a ready-to-use database.",
        "instance.sample-project-instance-title":
          "Try a Sample Project Instance",
        "subscription.usage.instance-count.title": "Instance quota reached",
        "subscription.usage.instance-count.runoutof":
          "You have reached the limit of {{total}} instances.",
        })[key] ?? key;
      return translation.replace("{{total}}", String(values?.total ?? ""));
    },
  }),
}));

vi.mock("@/hooks/useUnsavedChangesGuard", () => ({
  useUnsavedChangesGuard: mocks.useUnsavedChangesGuard,
}));

vi.mock("@/app/analytics/provider", () => ({
  behaviorAnalytics: { captureMetric: mocks.captureMetric },
}));

vi.mock("@/stores/app", () => ({
  useAppStore: Object.assign(
    <T,>(selector: (state: Record<string, unknown>) => T) =>
      selector({
        isSaaSMode: () => mocks.isSaaSMode,
        serverInfo: {
          sample: {
            available: mocks.sampleAvailable,
            instances: mocks.sampleInstances,
          },
        },
        totalInstanceCount: () => mocks.totalInstanceCount,
        subscriptionUnavailable: () => mocks.subscriptionUnavailable,
        loadSubscription: mocks.loadSubscription,
        instanceCountLimit: () => mocks.instanceCountLimit,
        instanceLicenseCount: () => mocks.instanceLicenseCount ?? mocks.instanceCountLimit,
        activatedInstanceCount: () => mocks.activatedInstanceCount,
        prepareSampleProjectInstance: mocks.prepareSampleProjectInstance,
      }),
    {
      getState: () => ({
        instanceCountLimit: () => mocks.instanceCountLimit,
        activatedInstanceCount: () => mocks.activatedInstanceCount,
      }),
    }
  ),
}));

vi.mock("@/stores", () => ({
  pushNotification: mocks.pushNotification,
}));

vi.mock("@/modules/agent/store/agent", () => ({
  useAgentStore: {
    getState: () => ({ open: mocks.openAgent }),
  },
}));

vi.mock("@/modules/agent/logic/instanceConnectionHelp", () => ({
  openAgentWithPrompt: vi.fn(),
}));

vi.mock("@/components/instance", () => ({
  InfoPanel: ({
    children,
    mode,
    visible,
  }: {
    children: React.ReactNode;
    mode?: string;
    visible?: boolean;
  }) => (
    <div data-testid={`info-panel-${mode}`} data-visible={String(!!visible)}>
      {children}
    </div>
  ),
  InfoPanelContent: () => <div />,
  InstanceFormBody: ({
    hideEngine,
    onOpenInfoPanel,
    onAskAgent,
  }: {
    hideEngine?: boolean;
    onOpenInfoPanel?: (section: string) => void;
    onAskAgent?: () => void;
  }) => (
    <div data-testid="instance-form-body">
      {hideEngine && <input aria-label="manual draft" defaultValue="" />}
      {hideEngine && onOpenInfoPanel && (
        <button type="button" onClick={() => onOpenInfoPanel("host")}>
          open host info
        </button>
      )}
      {onAskAgent && (
        <button type="button" onClick={() => onAskAgent()}>
          instance.ask-agent
        </button>
      )}
    </div>
  ),
  InstanceFormButtons: ({
    className,
    contentClassName,
  }: {
    className?: string;
    contentClassName?: string;
  }) => (
    <div>
      <button
        type="button"
        data-testid="instance-form-buttons"
        data-content-class={contentClassName}
        className={className}
        disabled={mocks.instanceFormContext.state.isRequesting}
      >
        Create
      </button>
    </div>
  ),
  InstanceFormProvider: ({
    children,
    onDismiss,
    ...props
  }: {
    children: React.ReactNode;
    onDismiss?: () => void;
    parent?: string;
    project?: unknown;
  }) => (
    <div
      ref={() => {
        mocks.providerProps = props;
      }}
    >
        <button type="button" data-testid="dismiss" onClick={onDismiss}>
          dismiss
        </button>
        {children}
      </div>
  ),
  useInstanceFormContext: () => mocks.instanceFormContext,
}));

beforeEach(async () => {
  vi.clearAllMocks();
  mocks.isSaaSMode = false;
  mocks.sampleAvailable = true;
  mocks.sampleInstances = [];
  mocks.totalInstanceCount = 0;
  mocks.instanceCountLimit = 10;
  mocks.subscriptionUnavailable = false;
  mocks.activatedInstanceCount = 0;
  mocks.instanceLicenseCount = undefined;
  mocks.prepareSampleProjectInstance.mockResolvedValue({
    name: "projects/demo/instances/sample",
  });
  mocks.providerProps = undefined;
  mocks.instanceFormContext.state.isRequesting = false;
  mocks.instanceFormContext.state.isTestingConnection = false;
  mocks.instanceFormContext.basicInfo = { engine: 0, vendor: 0 };
  mocks.instanceFormContext.setState.mockImplementation(
    (
      updater: (state: typeof mocks.instanceFormContext.state) => typeof mocks.instanceFormContext.state
    ) => {
      mocks.instanceFormContext.state = updater(
        mocks.instanceFormContext.state
      );
    }
  );
  mocks.instanceFormContext.valueChanged = false;
  globalThis.ResizeObserver = class ResizeObserver {
    observe() {}
    unobserve() {}
    disconnect() {}
  } as typeof ResizeObserver;
  ({ CreateInstanceView } = await import("./CreateInstanceView"));
});

describe("CreateInstanceView", () => {
  test("opens the page-detected Agent landing from the create-instance form", async () => {
    const container = document.createElement("div");
    const root = createRoot(container);

    await act(async () => {
      root.render(
        <CreateInstanceView
          onDismiss={mocks.onDismiss}
          onCreated={mocks.onCreated}
        />
      );
    });

    const askAgentButton = Array.from(
      container.querySelectorAll("button")
    ).find((button) => button.textContent?.includes("instance.ask-agent"));
    expect(askAgentButton).toBeDefined();

    await act(async () => {
      askAgentButton?.click();
    });

    expect(mocks.openAgent).toHaveBeenCalledOnce();

    await act(async () => {
      root.unmount();
    });
  });

  test("keeps the scroll container flush with the page edge", () => {
    const container = document.createElement("div");
    const root = createRoot(container);

    act(() => {
      root.render(
        <CreateInstanceView
          onDismiss={mocks.onDismiss}
          onCreated={mocks.onCreated}
        />
      );
    });

    const page = container.firstElementChild;
    expect(page).not.toHaveClass("px-4");
    expect(page).not.toHaveClass("sm:px-6");

    const scroller = container
      .querySelector("[data-testid='instance-form-body']")
      ?.closest(".overflow-auto");
    expect(scroller).not.toHaveClass("scrollbar-gutter-stable");
    expect(scroller?.firstElementChild).toHaveClass("mx-auto");
    expect(scroller?.firstElementChild).toHaveClass("max-w-5xl");
    expect(scroller?.firstElementChild).toHaveClass("px-page");
    expect(scroller?.firstElementChild).not.toHaveClass("sm:px-6");

    const buttons = container.querySelector(
      "[data-testid='instance-form-buttons']"
    );
    expect(buttons).not.toHaveClass("px-4");
    expect(buttons).not.toHaveClass("sm:px-6");
    expect(buttons).toHaveAttribute(
      "data-content-class",
      "mx-auto w-full max-w-5xl"
    );

    act(() => {
      root.unmount();
    });
  });

  test("guards navigation when the create form has unsaved changes", () => {
    const container = document.createElement("div");
    const root = createRoot(container);

    act(() => {
      root.render(
        <CreateInstanceView
          onDismiss={mocks.onDismiss}
          onCreated={mocks.onCreated}
        />
      );
    });

    expect(mocks.useUnsavedChangesGuard).toHaveBeenLastCalledWith(false);

    mocks.instanceFormContext.valueChanged = true;
    act(() => {
      root.render(
        <CreateInstanceView
          onDismiss={mocks.onDismiss}
          onCreated={mocks.onCreated}
        />
      );
    });

    expect(mocks.useUnsavedChangesGuard).toHaveBeenLastCalledWith(true);

    mocks.instanceFormContext.state.isRequesting = true;
    act(() => {
      root.render(
        <CreateInstanceView
          onDismiss={mocks.onDismiss}
          onCreated={mocks.onCreated}
        />
      );
    });

    expect(mocks.useUnsavedChangesGuard).toHaveBeenLastCalledWith(true);

    act(() => {
      root.unmount();
    });
  });

  test("locks manual edits only during the submitted write", () => {
    mocks.instanceFormContext.state.isTestingConnection = true;
    const view = render(<CreateInstanceView {...props} />);
    try {
      const draft = view.getByLabelText("manual draft");
      expect(draft.closest("[inert]")).toBeNull();
      mocks.instanceFormContext.state = { isTestingConnection: false, isRequesting: true };
      view.rerender(<CreateInstanceView {...props} />);
      expect(draft.closest("[inert]")).not.toBeNull();
      mocks.instanceFormContext.state.isRequesting = false;
      view.rerender(<CreateInstanceView {...props} />);
      expect(draft.closest("[inert]")).toBeNull();
    } finally {
      view.unmount();
    }
  });

  test("uses the provided dismissal callback", () => {
    const container = document.createElement("div");
    const root = createRoot(container);

    act(() => {
      root.render(
        <CreateInstanceView
          onDismiss={mocks.onDismiss}
          onCreated={mocks.onCreated}
        />
      );
    });

    const dismiss = container.querySelector(
      "[data-testid='dismiss']"
    ) as HTMLButtonElement;
    act(() => {
      dismiss.click();
    });

    expect(mocks.onDismiss).toHaveBeenCalledOnce();

    act(() => {
      root.unmount();
    });
  });

  test("forwards project ownership to the form provider", () => {
    const container = document.createElement("div");
    const root = createRoot(container);
    const project = { name: "projects/demo" };

    act(() => {
      root.render(
        <CreateInstanceView
          parent="projects/demo"
          project={project as never}
          onDismiss={mocks.onDismiss}
          onCreated={mocks.onCreated}
        />
      );
    });

    expect(mocks.providerProps).toEqual({
      parent: "projects/demo",
      project,
    });

    act(() => {
      root.unmount();
    });
  });

  test("retries an unknown quota without dismissing the create page", () => {
    mocks.subscriptionUnavailable = true;
    mocks.instanceCountLimit = 0;
    const view = render(<CreateInstanceView {...props} />);
    expect(mocks.onDismiss).not.toHaveBeenCalled();
    expect(mocks.pushNotification).not.toHaveBeenCalled();
    expect(view.getByRole("alert")).toHaveTextContent(
      "subscription.load-failed"
    );
    expect(view.queryByRole("button", { name: "Create" })).toBeNull();
    fireEvent.click(view.getByRole("button", { name: "common.retry" }));
    expect(mocks.loadSubscription).toHaveBeenCalledOnce();

    mocks.subscriptionUnavailable = false;
    mocks.instanceCountLimit = 10;
    view.rerender(<CreateInstanceView {...props} />);
    expect(view.queryByRole("alert")).toBeNull();
    expect(view.getByRole("button", { name: "Create" })).toBeEnabled();
    cleanup();
  });

  test("counts unassigned instances toward the registration limit on entry", () => {
    mocks.isSaaSMode = true;
    mocks.instanceCountLimit = 1;
    mocks.totalInstanceCount = 1;
    const container = document.createElement("div");
    const root = createRoot(container);

    act(() => {
      root.render(
        <CreateInstanceView
          parent="projects/demo"
          onDismiss={mocks.onDismiss}
          onCreated={mocks.onCreated}
        />
      );
    });

    expect(mocks.pushNotification).toHaveBeenCalledWith({
      module: "bytebase",
      style: "CRITICAL",
      title: "Instance quota reached",
      description: "You have reached the limit of 1 instances.",
    });
    expect(mocks.onDismiss).toHaveBeenCalledOnce();

    act(() => {
      root.unmount();
    });
  });

  test("keeps the form open when an import fills the last slot", () => {
    const props = { onCreated: mocks.onCreated, onDismiss: mocks.onDismiss };
    const view = render(<CreateInstanceView {...props} />);
    mocks.totalInstanceCount = mocks.instanceCountLimit;
    view.rerender(
      <CreateInstanceView {...props} onDismiss={() => mocks.onDismiss()} />
    );
    expect(mocks.onDismiss).not.toHaveBeenCalled();
    cleanup();
  });

  test("prepares the sample instance and follows the existing created flow", async () => {
    mocks.isSaaSMode = true;
    const instance = { name: "projects/demo/instances/sample" };
    mocks.prepareSampleProjectInstance.mockResolvedValue(instance);
    const container = document.createElement("div");
    const root = createRoot(container);

    act(() => {
      root.render(
        <CreateInstanceView
          parent="projects/demo"
          onDismiss={mocks.onDismiss}
          onCreated={mocks.onCreated}
        />
      );
    });

    const button = [...container.querySelectorAll("button")].find((element) =>
      element.textContent?.includes("Use sample instance")
    ) as HTMLButtonElement;
    expect(button.closest('[data-slot="alert-footer"]')).not.toBeNull();
    expect(button.closest('[data-slot="alert-actions"]')).not.toBeNull();
    expect(button).toHaveClass("min-h-7", "whitespace-normal");
    await act(async () => {
      button.click();
    });

    expect(mocks.prepareSampleProjectInstance).toHaveBeenCalledWith(
      "projects/demo"
    );
    expect(mocks.captureMetric).toHaveBeenCalledWith({
      event: "sample instance requested",
      properties: { source: "instance_creation" },
    });
    expect(mocks.captureMetric.mock.invocationCallOrder[0]).toBeLessThan(
      mocks.prepareSampleProjectInstance.mock.invocationCallOrder[0]
    );
    expect(mocks.onCreated).toHaveBeenCalledWith(instance);
    expect(mocks.useUnsavedChangesGuard).toHaveBeenLastCalledWith(false);

    act(() => {
      root.unmount();
    });
  });

  test("sample creation releases the Neon guard before navigating", async () => {
    neon();
    mocks.instanceFormContext.valueChanged = true;
    const result = Promise.withResolvers<{ name: string }>();
    mocks.prepareSampleProjectInstance.mockReturnValueOnce(result.promise);
    const view = render(<CreateInstanceView {...props} parent="projects/demo" />);
    try {
      const draft = view.getByLabelText("discovery draft");
      fireEvent.click(view.getByRole("button", { name: /Use sample instance/ }));
      expect(draft).toBeVisible();
      await act(async () => result.resolve({ name: "projects/demo/instances/sample" }));
      expect(draft).not.toBeVisible();
      expect(mocks.onCreated).toHaveBeenCalledOnce();
    } finally {
      view.unmount();
    }
  });

  test("late sample creation cannot navigate after leaving the form", async () => {
    mocks.isSaaSMode = true;
    const result = Promise.withResolvers<{ name: string }>();
    mocks.prepareSampleProjectInstance.mockReturnValueOnce(result.promise);
    const view = render(<CreateInstanceView {...props} parent="projects/demo" />);
    fireEvent.click(view.getByRole("button", { name: /Use sample instance/ }));
    expect(mocks.prepareSampleProjectInstance).toHaveBeenCalledOnce();
    view.unmount();
    await act(async () => result.resolve({name: "projects/demo/instances/sample"}));
    expect(mocks.onCreated).not.toHaveBeenCalled();
  });

  test("hides sample instance creation when the target is unavailable", () => {
    mocks.isSaaSMode = true;
    mocks.sampleAvailable = false;
    const container = document.createElement("div");
    const root = createRoot(container);

    act(() => {
      root.render(
        <CreateInstanceView
          parent="projects/demo"
          onDismiss={mocks.onDismiss}
          onCreated={mocks.onCreated}
        />
      );
    });

    expect(container.textContent).not.toContain("Use sample instance");

    act(() => {
      root.unmount();
    });
  });

  test("hides sample instance creation when a sample was already provisioned", () => {
    mocks.isSaaSMode = true;
    mocks.sampleInstances = [{ instance: "instances/sample" }];
    const container = document.createElement("div");
    const root = createRoot(container);

    act(() => {
      root.render(
        <CreateInstanceView
          parent="projects/demo"
          onDismiss={mocks.onDismiss}
          onCreated={mocks.onCreated}
        />
      );
    });

    expect(container.textContent).not.toContain("Use sample instance");

    act(() => {
      root.unmount();
    });
  });

  test("hides sample instance creation when the workspace has an instance", () => {
    mocks.isSaaSMode = true;
    mocks.totalInstanceCount = 1;
    const container = document.createElement("div");
    const root = createRoot(container);

    act(() => {
      root.render(
        <CreateInstanceView
          parent="projects/demo"
          onDismiss={mocks.onDismiss}
          onCreated={mocks.onCreated}
        />
      );
    });

    expect(container.textContent).not.toContain("Use sample instance");

    act(() => {
      root.unmount();
    });
  });

  test("disables the sample action while preparation is running", async () => {
    mocks.isSaaSMode = true;
    let resolvePreparation: (instance: { name: string }) => void;
    mocks.prepareSampleProjectInstance.mockReturnValue(
      new Promise((resolve) => {
        resolvePreparation = resolve;
      })
    );
    const container = document.createElement("div");
    const root = createRoot(container);

    act(() => {
      root.render(
        <CreateInstanceView
          parent="projects/demo"
          onDismiss={mocks.onDismiss}
          onCreated={mocks.onCreated}
        />
      );
    });

    const button = [...container.querySelectorAll("button")].find((element) =>
      element.textContent?.includes("Use sample instance")
    ) as HTMLButtonElement;
    act(() => {
      button.click();
    });

    expect(button).toBeDisabled();
    expect(button).toHaveTextContent("Preparing Sample Project Instance…");
    expect(
      container.querySelector("[data-testid='instance-form-buttons']")
    ).toBeDisabled();

    await act(async () => {
      resolvePreparation!({ name: "projects/demo/instances/sample" });
    });

    act(() => {
      root.unmount();
    });
  });

  test.each(["isTestingConnection", "isRequesting"] as const)(
    "disables the sample action during manual creation (%s)",
    (pending) => {
      mocks.isSaaSMode = true;
      mocks.instanceFormContext.state[pending] = true;
      const view = render(
        <CreateInstanceView
          parent="projects/demo"
          onDismiss={mocks.onDismiss}
          onCreated={mocks.onCreated}
        />
      );
      expect(
        view.getByRole("button", { name: /Use sample instance/ })
      ).toBeDisabled();
      cleanup();
    }
  );

  test("shows localized feedback when sample preparation fails", async () => {
    mocks.isSaaSMode = true;
    mocks.prepareSampleProjectInstance.mockRejectedValue(
      new ConnectError(
        "The sample instance cannot be provisioned. Try again later.",
        Code.Internal
      )
    );
    const container = document.createElement("div");
    const root = createRoot(container);

    act(() => {
      root.render(
        <CreateInstanceView
          parent="projects/demo"
          onDismiss={mocks.onDismiss}
          onCreated={mocks.onCreated}
        />
      );
    });

    const button = [...container.querySelectorAll("button")].find((element) =>
      element.textContent?.includes("Use sample instance")
    ) as HTMLButtonElement;
    await act(async () => {
      button.click();
    });

    expect(mocks.pushNotification).toHaveBeenCalledTimes(1);
    expect(mocks.pushNotification).toHaveBeenCalledWith({
      module: "bytebase",
      style: "CRITICAL",
      title: "Failed to prepare Sample Project Instance.",
      description:
        "[internal] The sample instance cannot be provisioned. Try again later.",
    });
    expect(mocks.captureMetric).toHaveBeenCalledWith({
      event: "sample instance requested",
      properties: { source: "instance_creation" },
    });

    act(() => {
      root.unmount();
    });
  });

  test("shows permanent sample creation for a self-hosted project", () => {
    const container = document.createElement("div");
    const root = createRoot(container);

    act(() => {
      root.render(
        <CreateInstanceView
          parent="projects/demo"
          onDismiss={mocks.onDismiss}
          onCreated={mocks.onCreated}
        />
      );
    });

    expect(container.textContent).toContain("Use sample instance");
    expect(container.textContent).toContain("ready-to-use database.");
    expect(container.textContent).not.toContain("7 days");

    act(() => {
      root.unmount();
    });
  });

  test("keeps seven-day sample copy for SaaS", () => {
    mocks.isSaaSMode = true;
    const container = document.createElement("div");
    const root = createRoot(container);

    act(() => {
      root.render(
        <CreateInstanceView
          parent="projects/demo"
          onDismiss={mocks.onDismiss}
          onCreated={mocks.onCreated}
        />
      );
    });

    expect(container.textContent).toContain(
      "Use sample instance (Available for 7 days)"
    );
    expect(container.textContent).toContain("ready-to-use database for 7 days.");

    act(() => {
      root.unmount();
    });
  });

  test("keeps sample creation out of workspace-owned instance creation", () => {
    mocks.isSaaSMode = true;
    const container = document.createElement("div");
    const root = createRoot(container);

    act(() => {
      root.render(
        <CreateInstanceView
          onDismiss={mocks.onDismiss}
          onCreated={mocks.onCreated}
        />
      );
    });

    expect(container.textContent).not.toContain("Use sample instance");

    act(() => {
      root.unmount();
    });
  });
});

const neon = () => {
  mocks.instanceFormContext.basicInfo = {
    engine: Engine.POSTGRES,
    vendor: Vendor.NEON,
  };
};
const props = { onDismiss: mocks.onDismiss, onCreated: mocks.onCreated };

test("Neon reveals both setup methods as peers and keeps a separate draft for each", () => {
  neon();
  const view = render(<CreateInstanceView {...props} />);
  const discovery = view.getByRole("radio", {
    name: /instance.neon.method.discover/,
  });
  expect(discovery).toHaveAttribute("aria-checked", "true");
  const methodGroup = view.getByRole("radiogroup", {
    name: "instance.neon.method.title",
  });
  const steps = view.getByTestId("neon-steps");
  expect(steps).toBeInTheDocument();
  expect(
    methodGroup.compareDocumentPosition(steps) &
      Node.DOCUMENT_POSITION_FOLLOWING
  ).toBeTruthy();
  fireEvent.change(view.getByLabelText("discovery draft"), {
    target: { value: "retained key" },
  });
  fireEvent.click(
    view.getByRole("radio", { name: /instance.neon.method.manual/ })
  );
  expect(view.getByLabelText("manual draft")).toBeVisible();
  expect(view.getByLabelText("discovery draft")).not.toBeVisible();
  // Manual entry is the existing form, with no step indicator.
  expect(view.queryByTestId("neon-steps")).toBeNull();
  fireEvent.change(view.getByLabelText("manual draft"), {
    target: { value: "retained host" },
  });
  fireEvent.click(discovery);
  expect(view.getByLabelText("discovery draft")).toHaveValue("retained key");
  fireEvent.click(
    view.getByRole("radio", { name: /instance.neon.method.manual/ })
  );
  expect(view.getByLabelText("manual draft")).toHaveValue("retained host");
  cleanup();
});

test("collapses the engine, hosting, and method controls after Connect", () => {
  neon();
  const view = render(<CreateInstanceView {...props} />);
  const scroller = view.container.querySelector(
    ".overflow-auto"
  ) as HTMLElement;
  expect(scroller.firstElementChild).toHaveClass("mx-auto", "max-w-5xl");
  const engine = view.getAllByTestId("instance-form-body")[0];
  expect(engine).toBeVisible();
  expect(
    view.getByRole("radiogroup", { name: "instance.neon.method.title" })
  ).toBeVisible();
  fireEvent.click(view.getByText("mock discovered"));
  expect(scroller.firstElementChild).toHaveClass("mx-auto", "max-w-5xl");
  expect(engine).not.toBeVisible();
  expect(
    view.queryByRole("radiogroup", { name: "instance.neon.method.title" })
  ).toBeNull();
  fireEvent.click(view.getByText("mock back to connect"));
  expect(scroller.firstElementChild).toHaveClass("mx-auto", "max-w-5xl");
  expect(engine).toBeVisible();
  expect(
    view.getByRole("radiogroup", { name: "instance.neon.method.title" })
  ).toBeVisible();
  cleanup();
});

test("opens each wizard step at its top", () => {
  neon();
  const view = render(<CreateInstanceView {...props} />);
  const scroller = view.container.querySelector(".overflow-auto") as HTMLElement;
  scroller.scrollTop = 480;
  fireEvent.click(view.getByText("mock discovered"));
  expect(scroller.scrollTop).toBe(0);
  scroller.scrollTop = 480;
  fireEvent.click(view.getByText("mock back to connect"));
  expect(scroller.scrollTop).toBe(0);
  cleanup();
});

test("explains exhausted activation licenses separately from total Neon capacity", () => {
  neon();
  mocks.instanceCountLimit = 50;
  mocks.totalInstanceCount = 20;
  mocks.instanceLicenseCount = 10;
  mocks.activatedInstanceCount = 10;
  const view = render(<CreateInstanceView {...props} />);
  expect(view.getByText("subscription.usage.activation-limit")).toBeVisible();
  expect(view.getByText("subscription.usage.free-activations")).toBeVisible();
  expect(view.queryByText("instance.neon.limit-reached.body")).toBeNull();
  cleanup();
});

test("warns on the Neon entry screen, for either method, when no instance can be added", () => {
  neon();
  mocks.totalInstanceCount = 10;
  const view = render(<CreateInstanceView {...props} />);
  expect(view.getByText("instance.neon.limit-reached.title")).toBeVisible();
  fireEvent.click(
    view.getByRole("radio", { name: /instance.neon.method.manual/ })
  );
  expect(view.getByText("instance.neon.limit-reached.title")).toBeVisible();
  cleanup();
  mocks.totalInstanceCount = 9;
  const room = render(<CreateInstanceView {...props} />);
  expect(room.queryByText("instance.neon.limit-reached.title")).toBeNull();
  cleanup();
});

test("keeps the engine and hosting pickers visible on Connect when Neon is chosen", () => {
  neon();
  const view = render(<CreateInstanceView {...props} />);
  const engine = view.getAllByTestId("instance-form-body")[0];
  expect(engine).toBeVisible();
  cleanup();
});

test("omits the destination row on the entry screen and keeps the Step 0 heading screen-reader only", () => {
  neon();
  const workspace = render(<CreateInstanceView {...props} />);
  expect(workspace.queryByText(/instance\.neon\.destination/)).toBeNull();
  expect(workspace.queryByText("instance.neon.title")).toBeNull();
  expect(workspace.queryAllByRole("combobox")).toHaveLength(0);
  const heading = workspace.container.querySelector("[data-step-heading]");
  expect(heading).toHaveClass("sr-only");
  expect(heading).toHaveTextContent("instance.neon.steps.connect");
  cleanup();

  const project = render(
    <CreateInstanceView {...props} parent="projects/checkout" />
  );
  expect(project.queryByText(/instance\.neon\.destination/)).toBeNull();
  expect(project.queryAllByRole("combobox")).toHaveLength(0);
  cleanup();
});

test("disables switching methods while either one is submitting", () => {
  neon();
  const view = render(<CreateInstanceView {...props} />);
  fireEvent.click(view.getByText("mock busy"));
  for (const radio of view.getAllByRole("radio"))
    expect(radio).toHaveAttribute("aria-disabled", "true");
  cleanup();
  mocks.instanceFormContext.state.isRequesting = true;
  const manual = render(<CreateInstanceView {...props} />);
  for (const radio of manual.getAllByRole("radio"))
    expect(radio).toHaveAttribute("aria-disabled", "true");
  cleanup();
});

test("closes an open manual-mode InfoPanel when switching back to Neon API key setup", () => {
  neon();
  const view = render(<CreateInstanceView {...props} />);
  fireEvent.click(
    view.getByRole("radio", { name: /instance.neon.method.manual/ })
  );
  fireEvent.click(view.getByText("open host info"));
  expect(view.getByTestId("info-panel-overlay")).toHaveAttribute(
    "data-visible",
    "true"
  );
  fireEvent.click(
    view.getByRole("radio", { name: /instance.neon.method.discover/ })
  );
  expect(view.getByTestId("info-panel-overlay")).toHaveAttribute(
    "data-visible",
    "false"
  );
  expect(view.getByTestId("info-panel-docked")).toHaveAttribute(
    "data-visible",
    "false"
  );
  cleanup();
});
