import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { within } from "@testing-library/react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { Engine } from "@/types/proto-es/v1/common_pb";
import {
  DataSource_AuthenticationType,
  DataSourceExternalSecret_SecretType,
  DataSourceSchema,
  DataSourceType,
  InstanceSchema,
  SyncDatabasesSchema,
  Vendor,
} from "@/types/proto-es/v1/instance_service_pb";
import { InstanceFormButtons } from "./InstanceFormButtons";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  routerCurrentName: "workspace.instance.create",
  routerCurrentQuery: {} as Record<string, unknown>,
  routerPush: vi.fn(),
  pushNotification: vi.fn(),
  createInstance: vi.fn(),
  updateInstance: vi.fn(),
  getInstanceByName: vi.fn(),
  fetchDatabases: vi.fn(),
  batchUpdateDatabases: vi.fn(),
  captureMetric: vi.fn(),
  hasFeature: vi.fn(() => true),
  onCreated: vi.fn(),
  context: undefined as Record<string, unknown> | undefined,
}));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("@/lib/i18n", () => ({
  default: {
    t: (key: string) => key,
  },
}));

vi.mock("@/app/router", () => ({
  router: {
    push: mocks.routerPush,
    currentRoute: {
      get value() {
        return {
          name: mocks.routerCurrentName,
          query: mocks.routerCurrentQuery,
        };
      },
    },
  },
}));

vi.mock("@/app/analytics/provider", () => ({
  behaviorAnalytics: {
    captureMetric: mocks.captureMetric,
  },
}));

vi.mock("@/stores/app", () => {
  const appState = {
    hasFeature: mocks.hasFeature,
    isSaaSMode: () => false,
    createInstance: mocks.createInstance,
    updateInstance: mocks.updateInstance,
    getInstanceByName: mocks.getInstanceByName,
    fetchDatabases: mocks.fetchDatabases,
    batchUpdateDatabases: mocks.batchUpdateDatabases,
  };
  const useAppStore = Object.assign(
    (selector: (state: typeof appState) => unknown) => selector(appState),
    { getState: () => appState }
  );
  return { useAppStore };
});

vi.mock("@/stores", () => ({
  pushNotification: mocks.pushNotification,
}));

vi.mock("@/utils", () => ({
  calcUpdateMask: () => [],
  convertKVListToLabels: (list: { key: string; value: string }[]) =>
    Object.fromEntries(list.map(({ key, value }) => [key, value])),
  engineNameV1: () => "PostgreSQL",
  extractInstanceResourceName: (name: string) => name.split("/").at(-1) ?? "",
  isValidSpannerDataSource: (ds: { projectId: string; instanceId: string }) =>
    ds.projectId !== "" && ds.instanceId !== "",
  isValidBigQueryDataSource: (ds: { projectId: string }) =>
    ds.projectId !== "",
}));

vi.mock("../ui/dialog", () => ({
  Dialog: ({
    children,
    open,
  }: {
    children: React.ReactNode;
    open?: boolean;
  }) => (open ? <div>{children}</div> : null),
  DialogContent: ({
    children,
    className,
  }: {
    children: React.ReactNode;
    className?: string;
  }) => (
    <div className={className} data-testid="dialog-content">
      {children}
    </div>
  ),
  DialogDescription: (props: React.ComponentProps<"p">) => (
    <p data-testid="dialog-description" {...props} />
  ),
  DialogFooter: ({ children }: { children: React.ReactNode }) => (
    <div>{children}</div>
  ),
  DialogTitle: ({ children }: { children: React.ReactNode }) => (
    <div>{children}</div>
  ),
}));

vi.mock("../ui/button", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../ui/button")>()),
  Button: ({
    children,
    disabled,
    "aria-disabled": ariaDisabled,
    onClick,
    appearance,
    variant,
    size,
    className,
  }: {
    children: React.ReactNode;
    disabled?: boolean;
    "aria-disabled"?: boolean;
    onClick?: () => void;
    appearance?: string;
    variant?: string;
    size?: string;
    className?: string;
  }) => (
    <button
      data-appearance={appearance}
      data-variant={variant}
      data-size={size}
      className={className}
      disabled={disabled}
      aria-disabled={ariaDisabled}
      type="button"
      onClick={onClick}
    >
      {children}
    </button>
  ),
}));

vi.mock("../ui/sticky-action-footer", () => ({
  StickyActionFooter: ({
    contentClassName,
    left,
    right,
  }: {
    contentClassName?: string;
    left?: React.ReactNode;
    right?: React.ReactNode;
  }) => (
    <div
      data-testid="sticky-action-footer"
      data-content-class={contentClassName}
    >
      {left}
      {right}
    </div>
  ),
}));

vi.mock("./InstanceFormContext", () => ({
  useInstanceFormContext: () => mocks.context,
}));

const flushPromises = async () => {
  await Promise.resolve();
  await Promise.resolve();
};

beforeEach(() => {
  vi.clearAllMocks();
  mocks.hasFeature.mockReturnValue(true);
  mocks.routerCurrentName = "workspace.instance.create";
  mocks.routerCurrentQuery = {};

  const adminDataSource = {
    ...create(DataSourceSchema, {
      id: "admin",
      type: DataSourceType.ADMIN,
      host: "127.0.0.1",
      port: "5432",
    }),
    pendingCreate: true,
    updatedPassword: "",
    updatedMasterPassword: "",
    updatedToken: "",
  };

  mocks.context = {
    state: { isRequesting: false, isTestingConnection: false },
    setState: vi.fn((updater) => {
      if (!mocks.context) return;
      const nextState =
        typeof updater === "function" ? updater(mocks.context.state) : updater;
      mocks.context = { ...mocks.context, state: nextState };
    }),
    instance: undefined,
    isCreating: true,
    allowEdit: true,
    allowCreate: true,
    specs: { showSSH: true, showSSL: true },
    hasPermission: () => true,
    resourceIdFieldRef: { current: null },
    basicInfo: create(InstanceSchema, {
      title: "Production",
      engine: Engine.POSTGRES,
      environment: "environments/prod",
    }),
    setBasicInfo: vi.fn(),
    labelKVList: [],
    labelErrors: [],
    adminDataSource,
    editingDataSource: adminDataSource,
    readonlyDataSourceList: [],
    setDataSourceEditState: vi.fn(),
    hasReadonlyReplicaFeature: true,
    setMissingFeature: vi.fn(),
    testConnection: vi.fn(async () => ({ success: true, message: "" })),
    checkDataSource: vi.fn(() => true),
    extractDataSourceFromEdit: vi.fn(() =>
      create(DataSourceSchema, {
        id: "admin",
        type: DataSourceType.ADMIN,
        host: "127.0.0.1",
        port: "5432",
      })
    ),
    valueChanged: true,
    onDismiss: vi.fn(),
    emitShowConnectionOptions: vi.fn(),
    emitDataSourceReset: vi.fn(),
  };

  mocks.createInstance.mockResolvedValue(
    create(InstanceSchema, {
      name: "instances/prod",
      title: "Production",
      engine: Engine.POSTGRES,
    })
  );
  mocks.batchUpdateDatabases.mockResolvedValue([]);
});

describe("InstanceFormButtons", () => {
  test("invalid connection actions offer field review without submitting", async () => {
    const review = vi.fn();
    const testConnection = vi.fn();
    mocks.context = {
      ...mocks.context,
      testConnection,
      allowCreate: false,
      checkDataSource: () => false,
      getDataSourceErrors: () => ({ host: "required" }),
      labelErrors: ["Missing label key"],
      resourceIdValidated: false,
    };
    const container = document.createElement("div");
    const root = createRoot(container);
    try {
      await act(async () => root.render(<InstanceFormButtons onInvalid={review} />));
      const testButton = within(container).getByText("instance.test-connection");
      const createButton = within(container).getByText("common.add-instance");
      for (const button of [testButton, createButton]) {
        expect(button).toBeEnabled();
        expect(button).not.toHaveAttribute("aria-disabled", "true");
        await act(async () => button.click());
      }
      expect(review).toHaveBeenNthCalledWith(1, new Set(["host"]));
      expect(review).toHaveBeenNthCalledWith(2, new Set(["host", "resourceId", "labels"]));
      expect(testConnection).not.toHaveBeenCalled();
      expect(mocks.createInstance).not.toHaveBeenCalled();
    } finally {
      await act(async () => root.unmount());
    }
  });

  test("review does not override permissions, missing handlers or pending requests", async () => {
    const review = vi.fn();
    mocks.context = {
      ...mocks.context,
      allowCreate: false,
      checkDataSource: () => false,
      hasPermission: () => false,
    };
    const container = document.createElement("div");
    const root = createRoot(container);
    try {
      await act(async () => root.render(<InstanceFormButtons />));
      expect(within(container).getByText("instance.test-connection")).toBeDisabled();
      expect(within(container).getByText("common.add-instance")).toBeDisabled();
      await act(async () => root.render(<InstanceFormButtons onInvalid={review} />));
      expect(within(container).getByText("instance.test-connection")).toBeEnabled();
      expect(within(container).getByText("common.add-instance")).toBeDisabled();
      mocks.context = {
        ...mocks.context,
        hasPermission: () => true,
        state: { isTestingConnection: true, isRequesting: false },
      };
      await act(async () => root.render(<InstanceFormButtons onInvalid={review} />));
      expect(within(container).getByText("instance.testing-connection")).toBeDisabled();
      expect(within(container).getByText("common.add-instance")).toBeDisabled();
    } finally {
      await act(async () => root.unmount());
    }
  });

  test.each([
    ["lookup DB.example.com. on 127.0.0.1:53: no such host", true, true],
    ["unknown host: db.example.com", true, true],
    ["getaddrinfo ENOTFOUND db.example.com", true, true],
    ['could not translate host name "db.example.com" to address: Name or service not known', true, true],
    ["connecting to db.example.com: lookup vault.example.com: no such host", false, false],
    ["getaddrinfo ENOTFOUND db.example.com.other", false, false],
    ["lookup vault.db.example.com: no such host", false, false],
    ["unknown host", false, false],
    ["name or service not known", false, false],
    ["ECONNREFUSED", false, true],
    ["network unreachable", false, true],
  ] as const)("identifies direct DNS failures: %s", async (message, missing, reviewHost) => {
    mocks.context = {
      ...mocks.context,
      editingDataSource: create(DataSourceSchema, {
        host: "db.example.com",
        authenticationType: DataSource_AuthenticationType.PASSWORD,
      }),
      testConnection: vi.fn().mockResolvedValue({
        success: false, failureCategory: "network_unreachable", message,
      }),
    };
    const onHostNotFound = vi.fn();
    const container = document.createElement("div");
    const root = createRoot(container);
    try {
      await act(async () => root.render(<InstanceFormButtons onHostNotFound={onHostNotFound} onReviewField={vi.fn()} />));
      await act(async () => within(container).getByText("instance.test-connection").click());
      expect(onHostNotFound).toHaveBeenLastCalledWith(missing);
      expect(
        within(container).queryAllByText(
          "instance.connection-recovery.network.host-not-found-title"
        )
      ).toHaveLength(missing ? 1 : 0);
      expect(
        within(container).queryAllByText("instance.review-host")
      ).toHaveLength(reviewHost && !missing ? 1 : 0);
      expect(
        within(container).queryAllByText("instance.set-up-ssh-tunnel")
      ).toHaveLength(reviewHost ? 1 : 0);
      if (!reviewHost) {
        expect(within(container).getByText("instance.connection-recovery.unknown.title")).toBeTruthy();
        expect(within(container).getByText(message)).toBeTruthy();
      }
    } finally {
      await act(async () => root.unmount());
    }
  });

  test.each([
    ["auth_failed", "instance.connection-recovery.auth.title"],
    ["unknown", "instance.connection-recovery.unknown.title"],
  ])("shows one expandable, redacted %s result in the form until the connection changes", async (failureCategory, title) => {
    const testConnection = vi.fn().mockResolvedValue({
      success: false,
      failureCategory,
      message: "driver error 123; password=hidden-value",
    });
    mocks.context = { ...mocks.context, testConnection };
    const container = document.createElement("div");
    const feedback = document.createElement("div");
    const root = createRoot(container);
    const render = () => root.render(<InstanceFormButtons feedbackContainer={feedback} />);
    try {
      await act(async () => render());
      await act(async () => within(container).getByText("instance.test-connection").click());
      expect(testConnection).toHaveBeenCalledExactlyOnceWith(mocks.context.editingDataSource, true);
      expect(mocks.createInstance).not.toHaveBeenCalled();
      expect(mocks.pushNotification).not.toHaveBeenCalled();
      expect(container.querySelector('[role="alert"]')).toBeNull();
      const alert = within(feedback).getByRole("alert");
      expect(alert).toHaveTextContent(title);
      expect(alert.querySelector("details")).not.toHaveAttribute("open");
      expect(alert.querySelector("details")).toHaveTextContent("driver error 123");
      expect(alert).not.toHaveTextContent("hidden-value");
      mocks.context = { ...mocks.context, editingDataSource: { useSsl: true } };
      await act(async () => render());
      expect(feedback).toBeEmptyDOMElement();
      expect(testConnection).toHaveBeenCalledTimes(1);
    } finally {
      await act(async () => root.unmount());
    }
  });

  test.each([
    ["instance.test-connection", true],
    ["instance.test-connection", false],
    ["common.add-instance", true],
    ["common.add-instance", false],
  ] as const)("ignores a late %s response (success: %s) after edits", async (action, success) => {
    let finish!: () => void;
    const testConnection = vi.fn(() => new Promise(resolve => {
      finish = () => resolve({ success, failureCategory: "auth_failed", message: "old result" });
    }));
    mocks.context = { ...mocks.context, testConnection };
    const container = document.createElement("div");
    const root = createRoot(container);
    try {
      await act(async () => root.render(<InstanceFormButtons />));
      await act(async () => within(container).getByText(action).click());
      const next = { host: "other.example.com" };
      mocks.context = { ...mocks.context, editingDataSource: next, adminDataSource: next };
      await act(async () => root.render(<InstanceFormButtons />));
      await act(async () => finish());
      expect(testConnection).toHaveBeenCalledTimes(1);
      expect(container.querySelector('[role="alert"], [role="status"], [data-testid="dialog-content"]')).toBeNull();
      expect(mocks.pushNotification).not.toHaveBeenCalled();
      expect(mocks.createInstance).not.toHaveBeenCalled();
    } finally {
      await act(async () => root.unmount());
    }
  });

  test.each(["success", "failure", "scope change"])(
    "keeps submitted Create results tied to the form, not draft revisions: %s",
    async (outcome) => {
      const result = Promise.withResolvers<{ name: string }>();
      mocks.createInstance.mockReturnValueOnce(result.promise);
      const container = document.createElement("div");
      const root = createRoot(container);
      const render = () =>
        act(async () => root.render(<InstanceFormButtons onCreated={mocks.onCreated} />));
      try {
        await render();
        await act(async () => within(container).getByText("common.add-instance").click());
        expect(mocks.createInstance).toHaveBeenCalledOnce();
        mocks.context = {
          ...mocks.context,
          basicInfo: create(InstanceSchema, { engine: Engine.POSTGRES, title: "Changed" }),
          parent: outcome === "scope change" ? "projects/other" : undefined,
        };
        await render();
        const instance = create(InstanceSchema, { name: "instances/prod", title: "Production" });
        await act(async () => {
          if (outcome === "failure") {
            result.reject(new ConnectError("permission denied", Code.PermissionDenied));
          } else {
            result.resolve(instance);
          }
        });
        if (outcome === "success") {
          expect(mocks.onCreated).toHaveBeenCalledExactlyOnceWith(instance);
          expect(mocks.pushNotification).toHaveBeenCalledOnce();
        } else {
          expect(mocks.onCreated).not.toHaveBeenCalled();
          expect(mocks.pushNotification).not.toHaveBeenCalled();
          if (outcome === "failure") {
            expect(within(container).getByRole("alert")).toHaveTextContent("permission denied");
          }
        }
      } finally {
        await act(async () => root.unmount());
      }
    }
  );

  test("a late Create response cannot redirect or notify after leaving", async () => {
    const result = Promise.withResolvers<{name: string}>();
    mocks.createInstance.mockReturnValueOnce(result.promise);
    const container = document.createElement("div");
    const root = createRoot(container);
    await act(async () => root.render(<InstanceFormButtons onCreated={mocks.onCreated} />));
    await act(async () => within(container).getByText("common.add-instance").click());
    expect(mocks.createInstance).toHaveBeenCalledOnce();
    await act(async () => root.unmount());
    await act(async () => result.resolve(create(InstanceSchema, { name: "instances/example" })));
    expect(mocks.onCreated).not.toHaveBeenCalled();
    expect(mocks.routerPush).not.toHaveBeenCalled();
    expect(mocks.pushNotification).not.toHaveBeenCalled();
  });

  test.each(["pending", "completed"])("invalidates a %s connection check when the vendor changes", async (phase) => {
    let finish!: () => void;
    const testConnection = vi.fn(() => new Promise(resolve => {
      finish = () => resolve({ success: true, message: "" });
    }));
    const container = document.createElement("div");
    const root = createRoot(container);
    const render = (vendor: Vendor, title = "Production") => {
      const basicInfo = create(InstanceSchema, { engine: Engine.POSTGRES, title, vendor });
      mocks.context = { ...mocks.context, basicInfo, testConnection };
      root.render(<InstanceFormButtons />);
    };
    try {
      await act(async () => render(Vendor.VENDOR_UNSPECIFIED));
      await act(async () => within(container).getByText("instance.test-connection").click());
      if (phase === "completed") {
        await act(async () => finish());
        await act(async () => render(Vendor.VENDOR_UNSPECIFIED, "Renamed"));
        expect(within(container).getByRole("status")).toHaveTextContent("instance.successfully-connected-instance");
      }
      await act(async () => render(Vendor.NEON, "Renamed"));
      if (phase === "pending") await act(async () => finish());
      expect(within(container).queryByRole("status")).toBeNull();
      expect(testConnection).toHaveBeenCalledTimes(1);
    } finally {
      await act(async () => root.unmount());
    }
  });

  test("does not offer a write when Bytebase denies the validation request", async () => {
    const testConnection = vi.fn().mockResolvedValue({
      success: false, isConnectionFailure: false, message: "permission denied",
      failureCategory: "unknown",
    });
    mocks.context = { ...mocks.context, testConnection };
    const container = document.createElement("div");
    const root = createRoot(container);
    try {
      await act(async () => root.render(<InstanceFormButtons />));
      await act(async () => within(container).getByText("common.add-instance").click());
      expect(within(container).getByRole("alert")).toHaveTextContent("permission denied");
      expect(within(container).queryByText("common.continue-anyway")).toBeNull();
      expect(mocks.createInstance).not.toHaveBeenCalled();
    } finally {
      await act(async () => root.unmount());
    }
  });

  test("shows a rejected instance ID only at the resource ID field", async () => {
    const field = {resourceId: "example", addValidationError: vi.fn()};
    mocks.context = {...mocks.context, basicInfo: create(InstanceSchema, {name:"instances/example", title:"Example",engine:Engine.POSTGRES}), resourceIdFieldRef:{current:field}};
    mocks.createInstance.mockRejectedValue(new ConnectError("ID already exists", Code.AlreadyExists));
    const container = document.createElement("div");
    const root = createRoot(container);
    try {
      await act(async () => root.render(<InstanceFormButtons />));
      await act(async () => within(container).getByText("common.add-instance").click());
      expect(field.addValidationError).toHaveBeenCalledExactlyOnceWith("resource-id.validation.duplicated", {focus:true});
      expect(within(container).queryByRole("alert")).toBeNull();
      expect(mocks.createInstance).toHaveBeenCalledExactlyOnceWith(expect.anything(),false,{report:{byCaller:true}});
    } finally {
      await act(async () => root.unmount());
    }
  });

  test("only explicit confirmation proceeds past a failed preflight", async () => {
    const testConnection = vi.fn().mockResolvedValue({
      isConnectionFailure: true,
      success: false, failureCategory: "unknown", message: "failure",
    });
    mocks.context = { ...mocks.context, testConnection };
    const container = document.createElement("div");
    const root = createRoot(container);
    try {
      await act(async () => root.render(<InstanceFormButtons />));
      const start = () => within(container).getByText("common.add-instance").click();
      await act(async () => start());
      const dialog = () => within(within(container).getByTestId("dialog-content"));
      await act(async () => dialog().getByText("common.cancel").click());
      expect(mocks.createInstance).not.toHaveBeenCalled();
      await act(async () => start());
      await act(async () => dialog().getByText("common.continue-anyway").click());
      expect(testConnection).toHaveBeenCalledTimes(2);
      expect(mocks.createInstance).toHaveBeenCalledTimes(1);
    } finally {
      await act(async () => root.unmount());
    }
  });

  test("does not require the external-secret feature for an inactive IAM draft", async () => {
    mocks.hasFeature.mockReturnValue(false);
    const dataSource = create(DataSourceSchema, {
      id: "admin", type: DataSourceType.ADMIN,
      authenticationType: DataSource_AuthenticationType.AZURE_IAM,
      host: "db.example.com", password: "{{inactive-password}}",
      externalSecret: { secretType: DataSourceExternalSecret_SecretType.AZURE_KEY_VAULT },
    });
    const saved = create(InstanceSchema, {
      name: "instances/prod", title: "Before", engine: Engine.POSTGRES,
      dataSources: [dataSource],
    });
    mocks.getInstanceByName.mockReturnValue(saved);
    mocks.updateInstance.mockResolvedValue(saved);
    mocks.context = {
      ...mocks.context, instance: saved, isCreating: false,
      basicInfo: { ...saved, title: "After" },
      adminDataSource: dataSource, editingDataSource: dataSource,
    };
    const container = document.createElement("div");
    const root = createRoot(container);
    try {
      await act(async () => { root.render(<InstanceFormButtons />); });
      const update = Array.from(container.querySelectorAll("button")).find((button) => button.textContent === "common.update")!;
      await act(async () => { update.click(); });
      expect(mocks.context.setMissingFeature).not.toHaveBeenCalled();
      expect(mocks.updateInstance).toHaveBeenCalledOnce();
    } finally {
      await act(async () => { root.unmount(); });
    }
  });

  test.each([
    { title: "Production", labelErrors: ["invalid label"] },
    { title: "   ", labelErrors: [] },
  ])("blocks Update but allows connection testing for invalid metadata: %j", async ({ title, labelErrors }) => {
    mocks.context = {
      ...mocks.context,
      isCreating: false,
      instance: create(InstanceSchema, { name: "instances/prod" }),
      basicInfo: create(InstanceSchema, { title, engine: Engine.POSTGRES }),
      labelErrors,
    };
    const container = document.createElement("div");
    const root = createRoot(container);
    try {
      await act(async () => { root.render(<InstanceFormButtons />); });
      const buttons = Array.from(container.querySelectorAll("button"));
      const update = buttons.find((button) => button.textContent === "common.update")!;
      const testConnection = buttons.find((button) => button.textContent === "instance.test-connection")!;
      expect(update.disabled).toBe(true);
      expect(testConnection.disabled).toBe(false);
      await act(async () => {
        update.click();
        testConnection.click();
      });
      expect(mocks.updateInstance).not.toHaveBeenCalled();
      expect(mocks.context.testConnection).toHaveBeenCalledExactlyOnceWith(
        mocks.context.editingDataSource, false
      );
    } finally {
      await act(async () => { root.unmount(); });
    }
  });

  test.each(["isRequesting", "isTestingConnection"])(
    "blocks connection testing during %s on edit",
    async (pendingState) => {
      mocks.context = {
        ...mocks.context,
        isCreating: false,
        instance: create(InstanceSchema, { name: "instances/prod" }),
        state: { isRequesting: false, isTestingConnection: false, [pendingState]: true },
      };
      const container = document.createElement("div");
      const root = createRoot(container);
      try {
        await act(async () => { root.render(<InstanceFormButtons />); });
        const testConnection = Array.from(container.querySelectorAll("button")).find(
          (button) => ["instance.test-connection", "instance.testing-connection"].includes(button.textContent ?? "")
        )!;
        expect(testConnection.disabled).toBe(true);
        await act(async () => { testConnection.click(); });
        expect(mocks.context.testConnection).not.toHaveBeenCalled();
      } finally {
        await act(async () => { root.unmount(); });
      }
    }
  );

  test("invalidates provider drafts only after a successful server-backed save", async () => {
    const saved = create(InstanceSchema, {
      name: "instances/prod",
      title: "Updated production",
      engine: Engine.POSTGRES,
      dataSources: [
        create(DataSourceSchema, {
          id: "admin",
          type: DataSourceType.ADMIN,
          host: "127.0.0.1",
          port: "5432",
        }),
      ],
    });
    let finishSave!: () => void;
    mocks.updateInstance.mockImplementation(
      () =>
        new Promise<void>((resolve) => {
          finishSave = resolve;
        })
    );
    mocks.getInstanceByName.mockReturnValue(saved);
    const emitDataSourceReset = vi.fn();
    mocks.context = {
      ...mocks.context,
      instance: create(InstanceSchema, { ...saved, title: "Old production" }),
      basicInfo: saved,
      isCreating: false,
      emitDataSourceReset,
    };
    const container = document.createElement("div");
    const root = createRoot(container);
    await act(async () => {
      root.render(<InstanceFormButtons />);
    });
    const update = Array.from(container.querySelectorAll("button")).find(
      (button) => button.textContent === "common.update"
    )!;
    expect(update.disabled).toBe(false);
    await act(async () => {
      update.click();
    });
    expect(mocks.updateInstance).toHaveBeenCalledOnce();
    expect(emitDataSourceReset).not.toHaveBeenCalled();
    await act(async () => {
      finishSave();
    });
    expect(mocks.getInstanceByName).toHaveBeenCalledWith(saved.name);
    expect(emitDataSourceReset).toHaveBeenCalledOnce();
    expect(mocks.context?.setDataSourceEditState).toHaveBeenCalledOnce();
    await act(async () => {
      root.unmount();
    });
  });

  test("uses Add instance for the project creation action", async () => {
    mocks.context = { ...mocks.context, parent: "projects/demo" };
    const container = document.createElement("div");
    const root = createRoot(container);

    await act(async () => {
      root.render(<InstanceFormButtons />);
    });

    expect(container.textContent).toContain(
      "common.add-instance"
    );
    expect(container.textContent).not.toContain("instance.connect-database-to-project");

    await act(async () => {
      root.unmount();
    });
  });

  test("passes project context to instance creation without client-side database transfer", async () => {
    mocks.routerCurrentName = "workspace.project.instance.create";
    mocks.context = { ...mocks.context, parent: "projects/demo" };
    mocks.createInstance.mockResolvedValue(
      create(InstanceSchema, {
        name: "projects/demo/instances/prod",
        title: "Production",
        engine: Engine.POSTGRES,
      })
    );
    const container = document.createElement("div");
    const root = createRoot(container);

    await act(async () => {
      root.render(<InstanceFormButtons onCreated={mocks.onCreated} />);
    });

    const createButton = Array.from(container.querySelectorAll("button")).find(
      (button) =>
        button.textContent?.includes("common.add-instance")
    ) as HTMLButtonElement;
    await act(async () => {
      createButton.click();
      await flushPromises();
    });

    expect(mocks.createInstance).toHaveBeenCalledWith(
      expect.anything(),
      false,
      {
        parent: "projects/demo",
        report: { byCaller: true },
      }
    );
    expect(mocks.fetchDatabases).not.toHaveBeenCalled();
    expect(mocks.batchUpdateDatabases).not.toHaveBeenCalled();
    expect(mocks.onCreated).toHaveBeenCalledWith(
      expect.objectContaining({ name: "projects/demo/instances/prod" })
    );
    expect(mocks.routerPush).not.toHaveBeenCalled();
    expect(mocks.context?.onDismiss).not.toHaveBeenCalled();
    expect(mocks.captureMetric).toHaveBeenCalledWith({
      event: "instance create clicked",
      properties: {
        route_id: "workspace.project.instance.create",
        resource: "projects/demo",
      },
    });

    await act(async () => {
      root.unmount();
    });
  });

  test("captures standalone connection test clicks on instance edit", async () => {
    mocks.routerCurrentName = "workspace.instance.detail";
    const adminDataSource = create(DataSourceSchema, {
      id: "admin",
      type: DataSourceType.ADMIN,
      host: "127.0.0.1",
      port: "5432",
    });
    mocks.context = {
      ...mocks.context,
      instance: create(InstanceSchema, {
        name: "instances/prod",
        title: "Production",
        engine: Engine.POSTGRES,
        dataSources: [adminDataSource],
      }),
      isCreating: false,
      adminDataSource: {
        ...adminDataSource,
        pendingCreate: false,
        updatedPassword: "",
        updatedMasterPassword: "",
        updatedToken: "",
      },
      editingDataSource: {
        ...adminDataSource,
        pendingCreate: false,
        updatedPassword: "",
        updatedMasterPassword: "",
        updatedToken: "",
      },
      valueChanged: true,
    };
    const container = document.createElement("div");
    const root = createRoot(container);

    await act(async () => {
      root.render(<InstanceFormButtons />);
    });

    const testConnectionButton = Array.from(
      container.querySelectorAll("button")
    ).find((button) =>
      button.textContent?.includes("instance.test-connection")
    ) as HTMLButtonElement;
    await act(async () => {
      testConnectionButton.click();
      await flushPromises();
    });

    expect(mocks.captureMetric).toHaveBeenCalledWith({
      event: "instance connection test clicked",
      properties: {
        route_id: "workspace.instance.detail",
      },
    });

    await act(async () => {
      root.unmount();
    });
  });

  test("sets empty sync databases when sync-all is unchecked and no databases are selected", async () => {
    mocks.context = {
      ...mocks.context,
      basicInfo: create(InstanceSchema, {
        title: "Production",
        engine: Engine.POSTGRES,
        environment: "environments/prod",
        syncDatabases: create(SyncDatabasesSchema, { databases: [] }),
      }),
    };
    const container = document.createElement("div");
    const root = createRoot(container);

    await act(async () => {
      root.render(<InstanceFormButtons />);
    });

    const createButton = Array.from(container.querySelectorAll("button")).find(
      (button) => button.textContent?.includes("common.add-instance")
    ) as HTMLButtonElement;
    await act(async () => {
      createButton.click();
      await flushPromises();
    });

    expect(mocks.createInstance).toHaveBeenCalledWith(
      expect.objectContaining({
        syncDatabases: create(SyncDatabasesSchema, { databases: [] }),
      }),
      false,
      { report: { byCaller: true } }
    );

    await act(async () => {
      root.unmount();
    });
  });

  test("redirects no-project instance creation to the instance databases tab", async () => {
    mocks.routerCurrentQuery = {};
    const container = document.createElement("div");
    const root = createRoot(container);

    await act(async () => {
      root.render(<InstanceFormButtons />);
    });

    const createButton = Array.from(container.querySelectorAll("button")).find(
      (button) => button.textContent?.includes("common.add-instance")
    ) as HTMLButtonElement;
    await act(async () => {
      createButton.click();
      await flushPromises();
    });

    expect(mocks.routerPush).toHaveBeenCalledWith({
      name: "workspace.instance.detail",
      params: { instanceId: "prod" },
      query: {
        syncingInstance: "prod",
        intro: "prepare-database",
        tip: "transfer-databases-to-project",
      },
      hash: "databases",
    });

    await act(async () => {
      root.unmount();
    });
  });

  test("does not render general Agent help in the instance creation footer", async () => {
    const onAskAgent = vi.fn();
    const container = document.createElement("div");
    const root = createRoot(container);

    await act(async () => {
      root.render(<InstanceFormButtons onAskAgent={onAskAgent} />);
    });

    expect(
      Array.from(container.querySelectorAll("button")).some((button) =>
        button.textContent?.includes("instance.ask-agent")
      )
    ).toBe(false);
    expect(onAskAgent).not.toHaveBeenCalled();

    await act(async () => {
      root.unmount();
    });
  });

  test("offers Agent help with safe connection failure context", async () => {
    const onAskAgent = vi.fn();
    const context = mocks.context as {
      testConnection: ReturnType<typeof vi.fn>;
    };
    context.testConnection.mockResolvedValue({
      success: false,
      message:
        "dial tcp private-host.example.com:5432: i/o timeout; password=top-secret",
      failureCategory: "network_unreachable",
    });

    const container = document.createElement("div");
    const root = createRoot(container);

    await act(async () => {
      root.render(<InstanceFormButtons onAskAgent={onAskAgent} />);
    });

    const testButton = Array.from(container.querySelectorAll("button")).find(
      (button) => button.textContent?.includes("instance.test-connection")
    );
    await act(async () => {
      testButton?.click();
      await flushPromises();
    });

    const alert = within(container).getByRole("alert");
    const evidence = alert.querySelector("p[data-agent-sensitive]");
    expect(evidence).toHaveTextContent("private-host.example.com:5432: i/o timeout");
    expect(evidence).toHaveClass("whitespace-pre-wrap", "wrap-anywhere", "text-main");
    expect(evidence).not.toHaveClass("text-error");

    const askAgentButton = Array.from(
      container.querySelectorAll("button")
    ).find((button) =>
      button.textContent?.includes("instance.ask-agent-about-error")
    );
    expect(askAgentButton).toBeDefined();
    expect(askAgentButton).toHaveAttribute("data-appearance", "ghost");
    expect(askAgentButton).toHaveAttribute("data-size", "sm");
    expect(askAgentButton?.closest('[data-slot="alert-footer"]')).not.toBeNull();
    expect(askAgentButton?.closest('[data-slot="alert-actions"]')).not.toBeNull();
    expect(askAgentButton).not.toHaveClass("border-accent");
    expect(askAgentButton?.querySelector(".lucide-bot")).not.toBeNull();

    await act(async () => {
      askAgentButton?.click();
    });

    expect(onAskAgent).toHaveBeenCalledOnce();
    const prompt = onAskAgent.mock.calls[0][0] as string;
    expect(prompt).toContain("network_unreachable");
    expect(prompt).toContain("private-host.example.com:5432: i/o timeout");
    expect(prompt).toContain("password=[redacted]");
    expect(prompt).not.toContain("top-secret");

    await act(async () => {
      root.unmount();
    });
  });

  test("offers Agent help when instance creation fails", async () => {
    const onAskAgent = vi.fn();
    mocks.createInstance.mockRejectedValue(
      new ConnectError("permission denied", Code.PermissionDenied)
    );

    const container = document.createElement("div");
    const root = createRoot(container);

    await act(async () => {
      root.render(<InstanceFormButtons onAskAgent={onAskAgent} />);
    });

    const createButton = Array.from(container.querySelectorAll("button")).find(
      (button) => button.textContent?.includes("common.add-instance")
    );
    await act(async () => {
      createButton?.click();
      await flushPromises();
    });

    expect(container.textContent).toContain("permission denied");
    expect(
      container.querySelector('[role="alert"] [data-agent-sensitive]')
    ).toHaveTextContent("permission denied");
    const askAgentButton = Array.from(
      container.querySelectorAll("button")
    ).find((button) =>
      button.textContent?.includes("instance.ask-agent-about-error")
    );
    expect(askAgentButton).toBeDefined();

    expect(askAgentButton).toHaveAttribute("data-appearance", "ghost");
    expect(askAgentButton).toHaveAttribute("data-size", "sm");
    expect(askAgentButton?.querySelector(".lucide-bot")).not.toBeNull();
    const alert = container.querySelector('[role="alert"]');
    const footer = alert?.querySelector('[data-slot="alert-footer"]');
    const actions = askAgentButton?.closest('[data-slot="alert-actions"]');
    expect(footer).not.toBeNull();
    expect(footer?.parentElement).toBe(alert?.querySelector("h5")?.parentElement);
    expect(footer).toBe(footer?.parentElement?.lastElementChild);
    expect(actions?.parentElement).toBe(footer);
    expect(actions).toHaveClass("justify-start", "w-full", "flex-wrap");
    expect(askAgentButton).toHaveClass("bg-background", "border-control-border", "text-control");
    expect(askAgentButton).not.toHaveClass("text-accent", "mt-3");

    await act(async () => {
      askAgentButton?.click();
    });

    expect(onAskAgent).toHaveBeenCalledOnce();
    const prompt = onAskAgent.mock.calls[0][0] as string;
    expect(prompt).toContain("instance creation");
    expect(prompt).toContain("Server status: PermissionDenied");
    expect(prompt).toContain("permission denied");

    await act(async () => {
      root.unmount();
    });
  });

  test("uses structured recovery category from connection test failures", async () => {
    const context = mocks.context as {
      emitShowConnectionOptions: ReturnType<typeof vi.fn>;
      testConnection: ReturnType<typeof vi.fn>;
    };
    context.testConnection.mockResolvedValue({
      success: false,
      message: "dial tcp 10.0.0.5:5432: i/o timeout",
      isConnectionFailure: true,
      failureCategory: "ssl_tls_failed",
    });

    const container = document.createElement("div");
    const root = createRoot(container);

    await act(async () => {
      root.render(<InstanceFormButtons />);
    });

    const createButton = Array.from(container.querySelectorAll("button")).find(
      (button) => button.textContent?.includes("common.add-instance")
    ) as HTMLButtonElement;
    await act(async () => {
      createButton.click();
      await flushPromises();
    });

    expect(container.textContent).toContain(
      "instance.connection-recovery.tls.title"
    );
    expect(container.textContent).toContain(
      "instance.connection-recovery.tls.description"
    );
    expect(container.textContent).toContain(
      "instance.failed-to-connect-instance"
    );
    expect(container.textContent).not.toContain("common.warning");
    expect(context.emitShowConnectionOptions).not.toHaveBeenCalled();
    expect(mocks.createInstance).not.toHaveBeenCalled();

    await act(async () => {
      root.unmount();
    });
  });

  test("renders a wider connection failure dialog", async () => {
    const context = mocks.context as {
      testConnection: ReturnType<typeof vi.fn>;
    };
    context.testConnection.mockResolvedValue({
      success: false,
      message: "permission denied",
      isConnectionFailure: true,
      failureCategory: "permission_denied",
    });

    const container = document.createElement("div");
    const root = createRoot(container);

    await act(async () => {
      root.render(<InstanceFormButtons />);
    });

    const createButton = Array.from(container.querySelectorAll("button")).find(
      (button) => button.textContent?.includes("common.add-instance")
    ) as HTMLButtonElement;
    await act(async () => {
      createButton.click();
      await flushPromises();
    });

    expect(
      container.querySelector('[data-testid="dialog-content"]')
    ).toHaveClass("max-w-2xl");

    await act(async () => {
      root.unmount();
    });
  });

  test("keeps a create failure visible without an empty footer when Agent help is unavailable", async () => {
    mocks.createInstance.mockRejectedValue(new ConnectError("permission denied", Code.PermissionDenied));
    const container = document.createElement("div");
    const root = createRoot(container);
    try {
      await act(async () => root.render(<InstanceFormButtons />));
      const createButton = Array.from(container.querySelectorAll("button")).find(button => button.textContent?.includes("common.add-instance"));
      await act(async () => {
        createButton?.click();
        await flushPromises();
      });
      const alert = container.querySelector('[role="alert"]');
      expect(alert).toHaveTextContent("permission denied");
      expect(alert?.querySelector('[data-slot="alert-footer"]')).toBeNull();
      expect(alert?.querySelector("button")).toBeNull();
    } finally {
      await act(async () => root.unmount());
    }
  });

  test("opens read-only Agent help instead of continuing after a failed create-time test", async () => {
    const onAskAgent = vi.fn();
    const context = mocks.context as {
      testConnection: ReturnType<typeof vi.fn>;
    };
    context.testConnection.mockResolvedValue({
      success: false,
      message: "database authentication failed",
      isConnectionFailure: true,
      failureCategory: "auth_failed",
    });

    const container = document.createElement("div");
    const root = createRoot(container);

    await act(async () => {
      root.render(<InstanceFormButtons onAskAgent={onAskAgent} />);
    });

    const createButton = Array.from(container.querySelectorAll("button")).find(
      (button) => button.textContent?.includes("common.add-instance")
    );
    await act(async () => {
      createButton?.click();
      await flushPromises();
    });

    const dialog = within(container).getByTestId("dialog-content");
    const alert = within(dialog).getByRole("alert");
    expect(alert).toHaveClass("mt-4");
    const evidence = within(alert).getByTestId("dialog-description");
    expect(evidence).toHaveTextContent("instance.unable-to-connect");
    expect(evidence).toHaveAttribute("data-agent-sensitive");
    expect(evidence).toHaveClass("whitespace-pre-wrap", "wrap-anywhere", "text-main");
    const actions = alert.querySelector('[data-slot="alert-footer"] [data-slot="alert-actions"]');
    expect(actions).toContainElement(within(alert).getByRole("link"));
    const askAgentButton = within(alert).getByRole("button", {
      name: "instance.ask-agent-about-error",
    });
    expect(actions).toContainElement(askAgentButton);
    expect(askAgentButton).toHaveAttribute("data-appearance", "ghost");
    expect(askAgentButton).toHaveAttribute("data-size", "sm");
    expect(askAgentButton.querySelector(".lucide-bot")).not.toBeNull();
    for (const name of ["common.cancel", "common.continue-anyway"]) {
      expect(alert).not.toContainElement(within(dialog).getByRole("button", { name }));
    }

    await act(async () => {
      askAgentButton.click();
    });

    expect(within(container).queryByTestId("dialog-content")).toBeNull();
    expect(onAskAgent).toHaveBeenCalledOnce();
    expect(onAskAgent.mock.calls[0][0]).toContain("auth_failed");
    expect(mocks.createInstance).not.toHaveBeenCalled();

    await act(async () => {
      root.unmount();
    });
  });

  // Pins the contract every field-level validation in this form rests on:
  // failing checkDataSource is what keeps a data source away from the
  // connection test, so the operator reads the form's own message instead of a
  // connection failure. The keytab resupply gate is one caller of it; this
  // test covers the wiring, not that gate — InstanceFormContext.test.tsx
  // covers which data sources checkDataSource fails.
  test("a failing data source check keeps both save actions off the connection test", async () => {
    const adminDataSource = create(DataSourceSchema, {
      id: "admin",
      type: DataSourceType.ADMIN,
      host: "prod.example.com",
      port: "5432",
    });
    const editState = {
      ...adminDataSource,
      pendingCreate: false,
      updatedPassword: "",
      updatedMasterPassword: "",
      updatedToken: "",
    };
    mocks.context = {
      ...mocks.context,
      instance: create(InstanceSchema, {
        name: "instances/prod",
        title: "Production",
        engine: Engine.POSTGRES,
        dataSources: [adminDataSource],
      }),
      isCreating: false,
      adminDataSource: editState,
      editingDataSource: editState,
      checkDataSource: vi.fn(() => false),
      valueChanged: true,
    };
    const context = mocks.context as {
      testConnection: ReturnType<typeof vi.fn>;
    };

    const container = document.createElement("div");
    const root = createRoot(container);

    await act(async () => {
      root.render(<InstanceFormButtons />);
    });

    const buttons = Array.from(container.querySelectorAll("button"));
    const updateButton = buttons.find((button) =>
      button.textContent?.includes("common.update")
    ) as HTMLButtonElement;
    const testConnectionButton = buttons.find((button) =>
      button.textContent?.includes("instance.test-connection")
    ) as HTMLButtonElement;

    expect(updateButton.disabled).toBe(true);
    expect(testConnectionButton.disabled).toBe(true);

    await act(async () => {
      updateButton.click();
      testConnectionButton.click();
      await flushPromises();
    });

    expect(context.testConnection).not.toHaveBeenCalled();

    await act(async () => {
      root.unmount();
    });
  });

  test("aligns sticky footer and failure banners with contentClassName", async () => {
    const context = mocks.context as {
      testConnection: ReturnType<typeof vi.fn>;
    };
    context.testConnection.mockResolvedValue({
      success: false,
      message: "connection refused",
      failureCategory: "network_unreachable",
    });
    mocks.createInstance.mockRejectedValue(
      new ConnectError("permission denied", Code.PermissionDenied)
    );

    const container = document.createElement("div");
    const root = createRoot(container);

    await act(async () => {
      root.render(
        <InstanceFormButtons contentClassName="mx-auto w-full max-w-5xl" />
      );
    });

    expect(
      container.querySelector('[data-testid="sticky-action-footer"]')
    ).toHaveAttribute("data-content-class", "mx-auto w-full max-w-5xl");

    const testButton = Array.from(container.querySelectorAll("button")).find(
      (button) => button.textContent?.includes("instance.test-connection")
    );
    await act(async () => {
      testButton?.click();
      await flushPromises();
    });

    expect(within(container).getByRole("alert").parentElement).toHaveClass(
      "mx-auto", "w-full", "max-w-5xl"
    );

    await act(async () => {
      root.unmount();
    });
  });
});
