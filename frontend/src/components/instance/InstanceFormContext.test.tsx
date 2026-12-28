import { create } from "@bufbuild/protobuf";
import { fireEvent, renderHook } from "@testing-library/react";
import { Code, ConnectError } from "@connectrpc/connect";
import type { ReactElement } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { Engine, State } from "@/types/proto-es/v1/common_pb";
import type { DataSource } from "@/types/proto-es/v1/instance_service_pb";
import {
  DataSource_AuthenticationType,
  DataSource_AWSCredentialSchema,
  DataSourceExternalSecret_SecretType,
  DataSourceExternalSecretSchema,
  DataSourceSchema,
  DataSourceType,
  InstanceSchema,
  SyncDatabasesSchema,
} from "@/types/proto-es/v1/instance_service_pb";
import { ProjectSchema } from "@/types/proto-es/v1/project_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import { unknownInstance } from "@/types/v1/instance";
import type { EditDataSource } from "./common";
import { createDataSourceDraft } from "./common";
import {
  InstanceFormProvider,
  useInstanceFormContext,
} from "./InstanceFormContext";
import { ScanIntervalInput } from "./ScanIntervalInput";

const mocks = vi.hoisted(() => ({
  translate: (key: string) => key,
  hasInstancePermission: vi.fn(() => true),
  pushNotification: vi.fn(),
  createInstance: vi.fn(),
  isSaaSMode: false,
  hasSSL: false,
  hasExtraParameters: false,
  listInstanceDatabases: vi.fn(async () => ({
    databases: ["app", "analytics"],
  })),
}));

vi.mock("@/components/EngineIcon", () => ({ EngineIcon: () => null }));
vi.mock("@/components/EnvironmentSelect", () => ({
  EnvironmentSelect: ({ className }: { className?: string }) => (
    <div data-testid="environment-select" className={className} />
  ),
}));
vi.mock("@/components/FeatureBadge", () => ({ FeatureBadge: () => null }));
vi.mock("@/components/LabelListEditor", () => ({
  LabelListEditor: () => <div data-testid="label-list-editor" />,
}));
vi.mock("@/components/LearnMoreLink", () => ({ LearnMoreLink: () => null }));
vi.mock("@/components/ResourceIdField", () => ({
  ResourceIdField: () => null,
}));
vi.mock("@/components/RouterLink", () => ({ RouterLink: () => null }));
vi.mock("./DataSourceForm", () => ({
  DataSourceForm: () => null,
  RedisSentinelFields: () => null,
}));
vi.mock("./DataSourceSection", () => ({ DataSourceSection: () => null }));

vi.mock("./permission", () => ({
  hasInstancePermission: mocks.hasInstancePermission,
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({
    t: mocks.translate,
  }),
}));

vi.mock("@/lib/i18n", () => ({
  default: {
    t: mocks.translate,
  },
}));

vi.mock("monaco-editor", () => ({}));

vi.mock(
  "@codingame/monaco-vscode-editor-api/vscode/src/vs/editor/standalone/browser/standalone-tokens.css",
  () => ({})
);

vi.mock("@/types", () => ({
  DATASOURCE_ADMIN_USER_NAME: "bytebase",
  UNKNOWN_ID: "-",
  UNKNOWN_INSTANCE_NAME: "instances/-",
  isValidEnvironmentName: () => true,
  unknownDataSource: () => ({
    id: "admin",
    type: 1,
    host: "",
    port: "",
    username: "",
    password: "",
    database: "",
    additionalAddresses: [],
    extraConnectionParameters: {},
  }),
}));

vi.mock("@/stores", () => ({
  pushNotification: mocks.pushNotification,
}));

let mockEnvironmentList: { id: string; name: string }[] = [];

vi.mock("@/stores/app", () => {
  const appState = () => ({
    createDataSource: vi.fn(),
    createInstance: mocks.createInstance,
    listInstanceDatabases: mocks.listInstanceDatabases,
    updateDataSource: vi.fn(),
    hasUnifiedInstanceLicense: () => false,
    hasFeature: () => true,
    getMinimumRequiredPlan: () => 0,
    getEnvironmentByName: (name: string) => ({ name }),
    hasInstanceFeature: (
      feature: PlanFeature,
      instance?: { activation: boolean }
    ) =>
      feature === PlanFeature.FEATURE_CUSTOM_INSTANCE_SYNC_TIME &&
      !!instance?.activation,
    instanceLicenseCount: () => 1,
    activatedInstanceCount: () => 0,
    currentPlan: () => 1,
    isSaaSMode: () => mocks.isSaaSMode,
    environmentList: mockEnvironmentList,
  });
  return {
    useAppStore: Object.assign(
      (selector: (state: unknown) => unknown) => selector(appState()),
      { getState: appState }
    ),
  };
});

vi.mock("@/utils", () => ({
  MAX_LABEL_VALUE_LENGTH: 63,
  calcUpdateMask: () => [],
  convertKVListToLabels: (list: { key: string; value: string }[]) =>
    Object.fromEntries(list.map(({ key, value }) => [key, value])),
  convertLabelsToKVList: (labels: Record<string, string>) =>
    Object.entries(labels).map(([key, value]) => ({ key, value })),
  engineNameV1: () => "PostgreSQL",
  extractInstanceResourceName: () => "instance",
  hasWorkspacePermissionV2: () => true,
  instanceV1HasExtraParameters: () => mocks.hasExtraParameters,
  instanceV1HasSSH: () => false,
  instanceV1HasSSL: () => mocks.hasSSL,
  isValidSpannerDataSource: (ds: { projectId: string; instanceId: string }) =>
    ds.projectId !== "" && ds.instanceId !== "",
  isValidBigQueryDataSource: (ds: { projectId: string }) =>
    ds.projectId !== "",
  onlyAllowNumber: (value: string) => value,
  RE_GCP_INSTANCE_ID: /^[a-z]+$/,
  RE_GCP_PROJECT_ID: /^[a-z]+$/,
  supportedEngineV1List: () => [],
  urlfy: (value: string) => value,
}));

vi.mock("@/utils/connect", () => ({
  extractGrpcErrorMessage: (error: unknown) =>
    error instanceof Error ? error.message : String(error),
}));

vi.mock("@/components/ui/feature-modal", () => ({
  FeatureModal: ({
    open,
    feature,
    instance,
    onOpenChange,
  }: {
    open: boolean;
    feature: number | undefined;
    instance?: { name: string };
    onOpenChange: (open: boolean) => void;
  }) =>
    open ? (
      <div
        data-testid="feature-modal"
        data-feature={String(feature)}
        data-instance={instance?.name}
      >
        <button
          data-testid="feature-modal-close"
          type="button"
          onClick={() => onOpenChange(false)}
        />
      </div>
    ) : null,
}));

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const Probe = () => {
  const ctx = useInstanceFormContext();
  return (
    <div
      data-title={ctx.basicInfo.title}
      data-name={ctx.basicInfo.name}
      data-parent={ctx.parent}
      data-host={ctx.adminDataSource.host}
      data-environment={ctx.basicInfo.environment}
      data-value-changed={String(ctx.valueChanged)}
      data-is-editing={String(ctx.isEditing)}
      data-can-update={String(ctx.hasPermission("bb.instances.update"))}
    />
  );
};

const ConnectionProbe = ({
  host,
  silent = false,
  onResult,
}: {
  host: string;
  silent?: boolean;
  onResult?: (result: { message: string; failureCategory: string }) => void;
}) => {
  const ctx = useInstanceFormContext();
  return (
    <button
      type="button"
      onClick={async () => {
        const result = await ctx.testConnection(
          { ...ctx.adminDataSource, host },
          silent
        );
        onResult?.(result);
      }}
    >
      Test
    </button>
  );
};

const DataSourceResetProbe = () => {
  const ctx = useInstanceFormContext();
  return (
    <button
      type="button"
      data-reset-event={String(ctx.dataSourceResetEvent)}
      onClick={ctx.resetDataSource}
    />
  );
};

const renderIntoContainer = () => {
  const container = document.createElement("div");
  const root = createRoot(container);

  return {
    container,
    render: async (nextElement: ReactElement) => {
      await act(async () => {
        root.render(nextElement);
      });
    },
    unmount: () => {
      act(() => {
        root.unmount();
      });
    },
  };
};

describe("InstanceFormProvider", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.hasInstancePermission.mockReturnValue(true);
    mocks.isSaaSMode = false;
    mocks.hasSSL = false;
    mocks.hasExtraParameters = false;
    mocks.createInstance.mockResolvedValue(create(InstanceSchema, {}));
    mockEnvironmentList = [];
    vi.useRealTimers();
  });

  test("keeps unsaved edits when license activation changes", async () => {
    const { render, container, unmount } = renderIntoContainer();
    const Edit = () => {
      const { basicInfo, setBasicInfo } = useInstanceFormContext();
      return (
        <button
          type="button"
          onClick={() => setBasicInfo({ ...basicInfo, title: "Draft" })}
        >
          {basicInfo.title}:{String(basicInfo.activation)}
        </button>
      );
    };
    const form = (activation: boolean) => (
      <InstanceFormProvider
        instance={create(InstanceSchema, {
          name: "instances/prod",
          title: "Original",
          engine: Engine.POSTGRES,
          activation,
        })}
      >
        <Edit />
      </InstanceFormProvider>
    );
    try {
      await render(form(false));
      act(() => container.querySelector("button")!.click());
      await render(form(true));
      expect(container.textContent).toContain("Draft:true");
      await render(form(false));
      expect(container.textContent).toContain("Draft:false");
    } finally {
      unmount();
    }
  });

  test("shows and submits the persisted scan interval until activation returns", async () => {
    const { render, container, unmount } = renderIntoContainer();
    const saved = create(InstanceSchema, {
      name: "instances/prod",
      title: "Original",
      engine: Engine.POSTGRES,
      state: State.ACTIVE,
      syncInterval: { seconds: 3600n },
    });
    const Edit = () => {
      const { instance, basicInfo, setBasicInfo, allowEdit } =
        useInstanceFormContext();
      return (
        <>
          <button
            type="button"
            onClick={() => setBasicInfo({ ...basicInfo, title: "Draft" })}
          >
            {basicInfo.title}:{String(basicInfo.syncInterval?.seconds)}
          </button>
          <ScanIntervalInput
            instance={instance!}
            scanInterval={basicInfo.syncInterval}
            allowEdit={allowEdit}
            onScanIntervalChange={(syncInterval) =>
              setBasicInfo({ ...basicInfo, syncInterval })
            }
          />
        </>
      );
    };
    const form = (activation: boolean) => (
      <InstanceFormProvider instance={{ ...saved, activation }}>
        <Edit />
      </InstanceFormProvider>
    );
    const minutes = () =>
      container.querySelector<HTMLInputElement>('input[type="number"]')!;
    try {
      await render(form(true));
      act(() => container.querySelector("button")!.click());
      fireEvent.change(minutes(), { target: { value: "120" } });
      expect(container.textContent).toContain("Draft:7200");

      await render(form(false));
      expect(minutes()).toBeDisabled();
      expect(minutes()).toHaveValue(60);
      expect(container.textContent).toContain("Draft:3600");

      await render(form(true));
      expect(minutes()).toBeEnabled();
      expect(minutes()).toHaveValue(120);
      expect(container.textContent).toContain("Draft:7200");
    } finally {
      unmount();
    }
  });

  test.each([0, 1])(
    "keeps the database list mounted when toggling database %i",
    async (index) => {
      const { SyncDatabases } = await import("./InstanceFormBody");
      const Selector = () => {
        const { basicInfo, setBasicInfo } = useInstanceFormContext();
        return (
          <SyncDatabases
            isCreating={false}
            showLabel={false}
            allowEdit
            syncDatabases={basicInfo.syncDatabases}
            onSyncDatabasesChange={(databases, syncAll) => {
              setBasicInfo((prev) => ({
                ...prev,
                syncDatabases: syncAll
                  ? undefined
                  : create(SyncDatabasesSchema, { databases }),
              }));
            }}
          />
        );
      };
      vi.useFakeTimers();
      const harness = renderIntoContainer();
      try {
        await harness.render(
          <InstanceFormProvider
            instance={create(InstanceSchema, {
              name: "instances/prod",
              engine: Engine.POSTGRES,
              syncDatabases: { databases: ["app"] },
            })}
          >
            <Probe />
            <Selector />
          </InstanceFormProvider>
        );
        await act(async () => {
          await vi.advanceTimersByTimeAsync(300);
        });
        const checkbox =
          harness.container.querySelectorAll<HTMLElement>('[role="checkbox"]')[
            index
          ];
        expect(checkbox).toBeDefined();
        mocks.listInstanceDatabases.mockClear();
        mocks.listInstanceDatabases.mockImplementation(
          () => new Promise(() => {})
        );
        await act(async () => {
          checkbox.click();
        });
        await act(async () => {
          await vi.advanceTimersByTimeAsync(300);
        });

        expect(harness.container.contains(checkbox)).toBe(true);
        expect(harness.container.textContent).not.toContain("common.loading");
        expect(mocks.listInstanceDatabases).not.toHaveBeenCalled();
        expect(
          harness.container.firstElementChild?.getAttribute(
            "data-value-changed"
          )
        ).toBe("true");

        await act(async () => {
          checkbox.click();
        });
        await act(async () => {
          await vi.advanceTimersByTimeAsync(300);
        });
        expect(harness.container.contains(checkbox)).toBe(true);
        expect(mocks.listInstanceDatabases).not.toHaveBeenCalled();
        expect(
          harness.container.firstElementChild?.getAttribute(
            "data-value-changed"
          )
        ).toBe("false");
      } finally {
        harness.unmount();
        vi.useRealTimers();
        mocks.listInstanceDatabases.mockResolvedValue({
          databases: ["app", "analytics"],
        });
      }
    }
  );

  test("updates the sync database selection after the instance loads", async () => {
    const { SyncDatabases } = await import("./InstanceFormBody");
    const instance = create(InstanceSchema, {
      name: "instances/production",
      engine: Engine.POSTGRES,
    });
    const selectedDatabases = create(SyncDatabasesSchema, {
      databases: ["app"],
    });
    const harness = renderIntoContainer();

    try {
      await harness.render(
        <InstanceFormProvider instance={instance}>
          <SyncDatabases
            isCreating={false}
            showLabel={false}
            allowEdit
            syncDatabases={undefined}
            onSyncDatabasesChange={() => undefined}
          />
        </InstanceFormProvider>
      );

      await harness.render(
        <InstanceFormProvider instance={instance}>
          <SyncDatabases
            isCreating={false}
            showLabel={false}
            allowEdit
            syncDatabases={selectedDatabases}
            onSyncDatabasesChange={() => undefined}
          />
        </InstanceFormProvider>
      );

      expect(harness.container.querySelector('[role="switch"]')).toHaveAttribute(
        "aria-checked",
        "false"
      );
    } finally {
      harness.unmount();
    }
  });

  test("lists selected databases before unselected databases", async () => {
    const { SyncDatabases } = await import("./InstanceFormBody");
    mocks.listInstanceDatabases.mockResolvedValue({
      databases: ["analytics", "app", "warehouse"],
    });
    const instance = create(InstanceSchema, {
      name: "instances/production",
      engine: Engine.POSTGRES,
      syncDatabases: { databases: ["app"] },
    });
    const harness = renderIntoContainer();

    try {
      await harness.render(
        <InstanceFormProvider instance={instance}>
          <SyncDatabases
            isCreating={false}
            showLabel={false}
            allowEdit
            syncDatabases={instance.syncDatabases}
            onSyncDatabasesChange={() => undefined}
          />
        </InstanceFormProvider>
      );
      await act(async () => {
        await Promise.resolve();
      });

      expect(
        Array.from(harness.container.querySelectorAll('[role="checkbox"]')).map(
          (checkbox) => checkbox.parentElement?.textContent
        )
      ).toEqual(["app", "analytics", "warehouse"]);
    } finally {
      harness.unmount();
    }
  });

  test("finishes loading after an equivalent instance refresh", async () => {
    const { SyncDatabases } = await import("./InstanceFormBody");
    let resolveDatabases: (value: { databases: string[] }) => void;
    mocks.listInstanceDatabases.mockImplementation(
      () =>
        new Promise<{ databases: string[] }>((resolve) => {
          resolveDatabases = resolve;
        })
    );
    const instance = create(InstanceSchema, {
      name: "instances/production",
      engine: Engine.POSTGRES,
      syncDatabases: { databases: ["app"] },
    });
    const harness = renderIntoContainer();

    try {
      await harness.render(
        <InstanceFormProvider instance={instance}>
          <SyncDatabases
            isCreating={false}
            showLabel={false}
            allowEdit
            syncDatabases={instance.syncDatabases}
            onSyncDatabasesChange={() => undefined}
          />
        </InstanceFormProvider>
      );
      expect(harness.container.textContent).toContain("common.loading");

      const refreshedInstance = create(InstanceSchema, {
        name: instance.name,
        engine: instance.engine,
        syncDatabases: instance.syncDatabases,
      });
      expect(refreshedInstance).not.toBe(instance);
      await harness.render(
        <InstanceFormProvider instance={refreshedInstance}>
          <SyncDatabases
            isCreating={false}
            showLabel={false}
            allowEdit
            syncDatabases={refreshedInstance.syncDatabases}
            onSyncDatabasesChange={() => undefined}
          />
        </InstanceFormProvider>
      );
      await act(async () => {
        resolveDatabases!({ databases: ["app"] });
      });

      expect(harness.container.textContent).not.toContain("common.loading");
    } finally {
      harness.unmount();
      mocks.listInstanceDatabases.mockResolvedValue({
        databases: ["app", "analytics"],
      });
    }
  });

  test("does not reload the database preview when selection changes during creation", async () => {
    const { SyncDatabases } = await import("./InstanceFormBody");
    const CreateSelector = () => {
      const { basicInfo, setBasicInfo } = useInstanceFormContext();
      return (
        <SyncDatabases
          isCreating
          showLabel={false}
          allowEdit
          syncDatabases={basicInfo.syncDatabases}
          onSyncDatabasesChange={(databases, syncAll) => {
            setBasicInfo((prev) => ({
              ...prev,
              syncDatabases: syncAll
                ? undefined
                : create(SyncDatabasesSchema, { databases }),
            }));
          }}
        />
      );
    };
    vi.useFakeTimers();
    const harness = renderIntoContainer();
    try {
      await harness.render(
        <InstanceFormProvider>
          <CreateSelector />
        </InstanceFormProvider>
      );
      await act(async () => {
        const syncScope = harness.container.querySelector<HTMLElement>(
          '[role="switch"]'
        );
        expect(syncScope).not.toBeNull();
        syncScope!.click();
        await vi.advanceTimersByTimeAsync(600);
      });

      const checkbox = harness.container.querySelector<HTMLElement>(
        '[role="checkbox"]'
      );
      expect(checkbox).not.toBeNull();
      mocks.listInstanceDatabases.mockClear();
      mocks.listInstanceDatabases.mockImplementation(
        () => new Promise(() => {})
      );

      await act(async () => {
        checkbox!.click();
        await vi.advanceTimersByTimeAsync(300);
      });

      expect(mocks.listInstanceDatabases).not.toHaveBeenCalled();
      expect(harness.container.textContent).not.toContain("common.loading");
    } finally {
      harness.unmount();
      vi.useRealTimers();
      mocks.listInstanceDatabases.mockResolvedValue({
        databases: ["app", "analytics"],
      });
    }
  });

  test("refreshes database previews when the create connection changes", async () => {
    const { SyncDatabases } = await import("./InstanceFormBody");
    const CreateSelector = () => {
      const { setDataSourceEditState } = useInstanceFormContext();
      return (
        <>
          <button
            type="button"
            data-testid="change-host"
            onClick={() => {
              setDataSourceEditState((prev) => ({
                ...prev,
                dataSources: prev.dataSources.map((ds) => ({
                  ...ds,
                  host: "new-host",
                })),
              }));
            }}
          >
            Change host
          </button>
          <SyncDatabases
            isCreating
            showLabel={false}
            allowEdit
            syncDatabases={create(SyncDatabasesSchema, {})}
            onSyncDatabasesChange={() => {}}
          />
        </>
      );
    };
    vi.useFakeTimers();
    const harness = renderIntoContainer();
    try {
      await harness.render(
        <InstanceFormProvider>
          <CreateSelector />
        </InstanceFormProvider>
      );
      await act(async () => {
        await vi.advanceTimersByTimeAsync(300);
      });
      mocks.listInstanceDatabases.mockClear();
      await act(async () => {
        harness.container
          .querySelector<HTMLButtonElement>('[data-testid="change-host"]')
          ?.click();
      });
      await act(async () => {
        await vi.advanceTimersByTimeAsync(300);
      });
      expect(mocks.listInstanceDatabases).toHaveBeenCalledTimes(1);
      expect(mocks.listInstanceDatabases).toHaveBeenCalledWith(
        expect.any(String),
        expect.objectContaining({
          dataSources: [expect.objectContaining({ host: "new-host" })],
        })
      );
    } finally {
      harness.unmount();
      vi.useRealTimers();
    }
  });

  test("uses project ownership for create names and permissions", async () => {
    const project = create(ProjectSchema, { name: "projects/app" });
    const harness = renderIntoContainer();

    await harness.render(
      <InstanceFormProvider parent="projects/app" project={project}>
        <Probe />
      </InstanceFormProvider>
    );

    const probe = harness.container.firstElementChild as HTMLElement;
    expect(probe.dataset.name).toBe("projects/app/instances/-");
    expect(probe.dataset.parent).toBe("projects/app");
    expect(probe.dataset.canUpdate).toBe("true");
    expect(mocks.hasInstancePermission).toHaveBeenCalledWith(
      project,
      "bb.instances.update"
    );

    harness.unmount();
  });

  test("selects the first environment by default when creating an instance", async () => {
    mockEnvironmentList = [{ id: "dev", name: "environments/dev" }];
    const harness = renderIntoContainer();

    await harness.render(
      <InstanceFormProvider>
        <Probe />
      </InstanceFormProvider>
    );

    const probe = harness.container.firstElementChild as HTMLElement;
    expect(probe.dataset.environment).toBe("environments/dev");

    harness.unmount();
  });

  test("emits a data source reset event for consumers with local form state", async () => {
    const harness = renderIntoContainer();

    await harness.render(
      <InstanceFormProvider>
        <DataSourceResetProbe />
      </InstanceFormProvider>
    );

    const trigger = harness.container.firstElementChild as HTMLButtonElement;
    expect(trigger.dataset.resetEvent).toBe("0");

    await act(async () => {
      trigger.click();
    });

    expect(trigger.dataset.resetEvent).toBe("1");
    harness.unmount();
  });

  test.each([undefined, "projects/app"])("creation defaults stay clean but edits are protected immediately under %s", (parent) => {
    const { result, rerender, unmount } = renderHook(useInstanceFormContext, {
      wrapper: ({ children }) => (
        <InstanceFormProvider parent={parent}>{children}</InstanceFormProvider>
      ),
    });
    try {
      expect(result.current.valueChanged).toBe(false);
      const name = parent ? parent + "/instances/generated" : "instances/generated";
      act(() => result.current.setGeneratedName(name));
      expect(result.current.valueChanged).toBe(false);
      const defaults = result.current.basicInfo;
      act(() => result.current.setBasicInfo({ ...defaults, title: "Draft" }));
      expect(result.current.valueChanged).toBe(true);
      mockEnvironmentList = [{ id: "prod", name: "environments/prod" }];
      rerender();
      expect(result.current.valueChanged).toBe(true);
      act(() => result.current.setBasicInfo((info) => ({ ...info, title: defaults.title })));
      expect(result.current.valueChanged).toBe(false);
      act(() => result.current.setBasicInfo((info) => ({ ...info, name: name + "-manual" })));
      expect(result.current.valueChanged).toBe(true);
      act(() => result.current.setBasicInfo((info) => ({ ...info, name })));
      expect(result.current.valueChanged).toBe(false);
      act(() => result.current.setLabelKVList([{key:"",value:""}]));
      expect(result.current.valueChanged).toBe(true);
      act(() => result.current.setLabelKVList([]));
      const original = result.current.dataSourceEditState;
      act(() => result.current.setDataSourceEditState({
        ...original, dataSources: [{ ...result.current.adminDataSource, host: "db.example.com" }],
      }));
      expect(result.current.valueChanged).toBe(true);
      act(() => result.current.setDataSourceEditState(original));
      expect(result.current.valueChanged).toBe(false);
    } finally {
      mockEnvironmentList = [];
      unmount();
    }
  });

  test.each([
    [true, "projects/app"],
    [false, undefined],
  ] as const)("preserves activation=%s when testing external secrets under %s", async (activation, parent) => {
    const externalSecret = create(DataSourceExternalSecretSchema, {
      secretType: DataSourceExternalSecret_SecretType.AZURE_KEY_VAULT,
    });
    const { result, unmount } = renderHook(useInstanceFormContext, {
      wrapper: ({ children }) => (
        <InstanceFormProvider parent={parent}>{children}</InstanceFormProvider>
      ),
    });
    try {
      act(() => result.current.setBasicInfo(info => ({ ...info, activation, title: "" })));
      await act(async () => {
        await result.current.testConnection(
          { ...result.current.adminDataSource, externalSecret },
          true
        );
      });
      expect(mocks.createInstance).toHaveBeenCalledExactlyOnceWith(
        expect.objectContaining({
          name: parent ? `${parent}/instances/connection-test` : "instances/connection-test",
          activation,
          dataSources: [expect.objectContaining({ externalSecret })],
        }),
        true,
        parent ? { parent } : undefined
      );
    } finally {
      unmount();
    }
  });

  test.each([
    [Code.PermissionDenied, undefined, false],
    [Code.PermissionDenied, "permission_denied", false],
    [Code.InvalidArgument, undefined, false],
    [Code.InvalidArgument, "auth_failed", true],
    [Code.Internal, "unknown", true],
  ] as const)("only identifies database failures for %s / %s", async (code, category, isConnectionFailure) => {
    mocks.createInstance.mockRejectedValue(new ConnectError("rejected",code,
      category ? {"bytebase-connection-failure-category":category} : undefined));
    const onResult = vi.fn();
    const harness = renderIntoContainer();
    await harness.render(<InstanceFormProvider>
      <ConnectionProbe host="db.example.com" silent onResult={onResult} />
    </InstanceFormProvider>);
    await act(async () => (harness.container.firstElementChild as HTMLButtonElement).click());
    expect(mocks.createInstance).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({name:"instances/connection-test",labels:{},dataSources:[expect.objectContaining({host:"db.example.com"})]}),
      true,undefined
    );
    expect(onResult).toHaveBeenCalledWith(expect.objectContaining({isConnectionFailure}));
    harness.unmount();
  });

  test.each([
    ["HTTP 504", Code.Unavailable, false, false],
    ["HTTP 504", Code.Unavailable, true, false],
    ["the operation timed out", Code.DeadlineExceeded, false, false],
    ["HTTP 504", Code.Unavailable, false, true],
  ])(
    "explains %s (code %s, cloud %s, silent %s)",
    async (message, code, cloud, silent) => {
      mocks.isSaaSMode = cloud;
      mocks.createInstance.mockRejectedValue(new ConnectError(message, code));
      const onResult = vi.fn();
      const harness = renderIntoContainer();
      await harness.render(
        <InstanceFormProvider>
          <ConnectionProbe
            host="db.example.com"
            silent={silent}
            onResult={onResult}
          />
        </InstanceFormProvider>
      );
      await act(async () => {
        (harness.container.firstElementChild as HTMLButtonElement).click();
      });

      expect(onResult).toHaveBeenCalledWith(
        expect.objectContaining({
          success: false,
          failureCategory: "timeout",
          message: expect.stringContaining(message),
        })
      );
      if (silent) {
        expect(mocks.pushNotification).not.toHaveBeenCalled();
      } else {
        expect(mocks.pushNotification).toHaveBeenCalledWith(
          expect.objectContaining({
            title: "instance.connection-recovery.timeout.test-title",
            description: expect.stringContaining(
              cloud
                ? "instance.connection-recovery.timeout.description-saas"
                : "instance.connection-recovery.timeout.description-self-hosted"
            ),
          })
        );
        expect(mocks.pushNotification).toHaveBeenCalledWith(
          expect.objectContaining({
            description: expect.stringContaining(
              `error-page.error-details: ${message}`
            ),
          })
        );
      }
      harness.unmount();
    }
  );

  test.each([
    ["HTTP 503", Code.Unavailable, undefined, "unknown"],
    ["invalid password", Code.Unauthenticated, "auth_failed", "auth_failed"],
    ["HTTP 504", Code.Unavailable, "ssl_tls_failed", "ssl_tls_failed"],
  ])(
    "preserves the category for %s (code %s, metadata %s)",
    async (message, code, category, expected) => {
      mocks.createInstance.mockRejectedValue(
        new ConnectError(
          message,
          code,
          category
            ? {
                "bytebase-connection-failure-category": category,
              }
            : undefined
        )
      );
      const onResult = vi.fn();
      const harness = renderIntoContainer();
      await harness.render(
        <InstanceFormProvider>
          <ConnectionProbe host="db.example.com" onResult={onResult} />
        </InstanceFormProvider>
      );
      await act(async () => {
        (harness.container.firstElementChild as HTMLButtonElement).click();
      });
      expect(onResult).toHaveBeenCalledWith(
        expect.objectContaining({
          failureCategory: expected,
          message,
        })
      );
      expect(mocks.pushNotification).toHaveBeenCalledWith(
        expect.objectContaining({
          title: "instance.failed-to-connect-instance",
          description: message,
        })
      );
      harness.unmount();
    }
  );

  test("explains local-only hosts in Bytebase Cloud without Docker advice", async () => {
    mocks.isSaaSMode = true;
    mocks.createInstance.mockRejectedValue(new Error("connection refused"));
    const harness = renderIntoContainer();

    await harness.render(
      <InstanceFormProvider>
        <ConnectionProbe host="127.1.2.3" />
      </InstanceFormProvider>
    );
    await act(async () => {
      (harness.container.firstElementChild as HTMLButtonElement).click();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(mocks.pushNotification).toHaveBeenCalledWith(
      expect.objectContaining({
        description: expect.stringContaining(
          "instance.failed-to-connect-instance-saas-local-host"
        ),
      })
    );
    expect(mocks.pushNotification).not.toHaveBeenCalledWith(
      expect.objectContaining({
        description: expect.stringContaining(
          "instance.failed-to-connect-instance-localhost"
        ),
      })
    );

    harness.unmount();
  });

  test("keeps Docker host advice for self-hosted local connections", async () => {
    mocks.createInstance.mockRejectedValue(new Error("connection refused"));
    const harness = renderIntoContainer();

    await harness.render(
      <InstanceFormProvider>
        <ConnectionProbe host="0.0.0.0" />
      </InstanceFormProvider>
    );
    await act(async () => {
      (harness.container.firstElementChild as HTMLButtonElement).click();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(mocks.pushNotification).toHaveBeenCalledWith(
      expect.objectContaining({
        description: expect.stringContaining(
          "instance.failed-to-connect-instance-localhost"
        ),
      })
    );

    harness.unmount();
  });

  test("refreshes form state when an unknown instance is replaced by the fetched instance", async () => {
    const fetchedInstance = create(InstanceSchema, {
      name: "instances/prod",
      title: "Production",
      engine: Engine.POSTGRES,
      environment: "environments/prod",
      dataSources: [
        create(DataSourceSchema, {
          id: "admin",
          type: DataSourceType.ADMIN,
          host: "prod.example.com",
          port: "5432",
        }),
      ],
    });
    const harness = renderIntoContainer();

    await harness.render(
      <InstanceFormProvider instance={unknownInstance()}>
        <Probe />
      </InstanceFormProvider>
    );
    await harness.render(
      <InstanceFormProvider instance={fetchedInstance}>
        <Probe />
      </InstanceFormProvider>
    );

    const probe = harness.container.firstElementChild as HTMLElement;
    expect(probe.dataset.title).toBe("Production");
    expect(probe.dataset.host).toBe("prod.example.com");

    harness.unmount();
  });

  test("does not mark an archived instance as changed after restore", async () => {
    vi.useFakeTimers();
    const archivedInstance = create(InstanceSchema, {
      name: "instances/prod",
      state: State.DELETED,
      title: "Production",
      engine: Engine.POSTGRES,
      environment: "environments/prod",
      dataSources: [
        create(DataSourceSchema, {
          id: "admin",
          type: DataSourceType.ADMIN,
          host: "prod.example.com",
          port: "5432",
        }),
      ],
    });
    const restoredInstance = create(InstanceSchema, {
      ...archivedInstance,
      state: State.ACTIVE,
    });
    const harness = renderIntoContainer();

    await harness.render(
      <InstanceFormProvider instance={archivedInstance}>
        <Probe />
      </InstanceFormProvider>
    );
    await act(async () => {
      vi.advanceTimersByTime(350);
    });
    await harness.render(
      <InstanceFormProvider instance={restoredInstance}>
        <Probe />
      </InstanceFormProvider>
    );
    await act(async () => {
      vi.advanceTimersByTime(350);
    });

    const probe = harness.container.firstElementChild as HTMLElement;
    expect(probe.dataset.valueChanged).toBe("false");
    expect(probe.dataset.isEditing).toBe("false");

    harness.unmount();
    vi.useRealTimers();
  });

  // Regression test for BYT-9696: setting missingFeature (e.g. saving a
  // read-only connection on an unlicensed instance) must surface the
  // FeatureModal paywall instead of failing silently.
  test("renders the FeatureModal when missingFeature is set", async () => {
    const instance = create(InstanceSchema, {
      name: "instances/prod",
      title: "Production",
      engine: Engine.POSTGRES,
      environment: "environments/prod",
      dataSources: [
        create(DataSourceSchema, {
          id: "admin",
          type: DataSourceType.ADMIN,
          host: "prod.example.com",
          port: "5432",
        }),
      ],
    });

    const MissingFeatureProbe = () => {
      const ctx = useInstanceFormContext();
      return (
        <button
          data-testid="set-missing-feature"
          type="button"
          onClick={() =>
            ctx.setMissingFeature(
              PlanFeature.FEATURE_INSTANCE_READ_ONLY_CONNECTION
            )
          }
        />
      );
    };

    const harness = renderIntoContainer();
    await harness.render(
      <InstanceFormProvider instance={instance}>
        <MissingFeatureProbe />
      </InstanceFormProvider>
    );

    expect(
      harness.container.querySelector("[data-testid='feature-modal']")
    ).toBeNull();

    const trigger = harness.container.querySelector(
      "[data-testid='set-missing-feature']"
    ) as HTMLButtonElement;
    await act(async () => {
      trigger.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });

    const modal = harness.container.querySelector(
      "[data-testid='feature-modal']"
    ) as HTMLElement;
    expect(modal).not.toBeNull();
    expect(modal.dataset.feature).toBe(
      String(PlanFeature.FEATURE_INSTANCE_READ_ONLY_CONNECTION)
    );
    expect(modal.dataset.instance).toBe("instances/prod");

    const close = harness.container.querySelector(
      "[data-testid='feature-modal-close']"
    ) as HTMLButtonElement;
    await act(async () => {
      close.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    });
    expect(
      harness.container.querySelector("[data-testid='feature-modal']")
    ).toBeNull();

    harness.unmount();
  });

  test.each([
    DataSource_AuthenticationType.AWS_RDS_IAM,
    DataSource_AuthenticationType.GOOGLE_CLOUD_SQL_IAM,
    DataSource_AuthenticationType.AZURE_IAM,
  ])("omits inactive password sources from IAM payloads for method %s", async (authenticationType) => {
    let context!: ReturnType<typeof useInstanceFormContext>;
    const Capture = () => { context = useInstanceFormContext(); return null; };
    const harness = renderIntoContainer();
    try {
      await harness.render(<InstanceFormProvider><Capture /></InstanceFormProvider>);
      const draft = createDataSourceDraft(Engine.MYSQL, create(DataSourceSchema, {
        authenticationType,
        host: "project:region:instance",
        region: "us-east-1",
        password: "{{inactive-password}}",
        sshHost: "jump.example.com",
        sshPassword: "inactive-tunnel",
        externalSecret: { secretType: DataSourceExternalSecret_SecretType.AZURE_KEY_VAULT },
      }));
      expect(context.checkDataSource([draft])).toBe(true);
      const payload = context.extractDataSourceFromEdit(Engine.MYSQL, draft);
      expect(payload.externalSecret).toBeUndefined();
      expect(payload.password).toBe("");
      expect(payload.sshPassword).toBe("");
      expect(payload.sshHost).toBe("");
      expect(draft.externalSecret).toBeDefined();
      expect(draft.password).toBe("{{inactive-password}}");
    } finally {
      harness.unmount();
    }
  });

  test.each([
    DataSource_AuthenticationType.AWS_RDS_IAM,
    DataSource_AuthenticationType.GOOGLE_CLOUD_SQL_IAM,
    DataSource_AuthenticationType.AZURE_IAM,
  ])(
    "keeps TLS drafts editable after switching to IAM method %s",
    async (authenticationType) => {
      mocks.hasSSL = true;
      const { DataSourceForm } = await vi.importActual<
        typeof import("./DataSourceForm")
      >("./DataSourceForm");
      let context!: ReturnType<typeof useInstanceFormContext>;
      const Editor = () => {
        context = useInstanceFormContext();
        return (
          <DataSourceForm
            dataSource={context.adminDataSource}
            onDataSourceChange={(ds) =>
              context.setDataSourceEditState((state) => ({
                ...state,
                dataSources: [ds],
              }))
            }
            optionsOnly
          />
        );
      };
      const harness = renderIntoContainer();
      try {
        await harness.render(
          <InstanceFormProvider><Editor /></InstanceFormProvider>
        );
        await act(async () => {
          context.setDataSourceEditState((state) => ({
            ...state,
            dataSources: [{
              ...context.adminDataSource,
              authenticationType: DataSource_AuthenticationType.PASSWORD,
              useSsl: true,
              verifyTlsCertificate: true,
              sslCaPath: "relative.pem",
              updateSsl: undefined,
            }],
          }));
        });
        const caInput = () => harness.container.querySelector<HTMLInputElement>(
          'input[value="relative.pem"]'
        );
        expect(caInput()).not.toBeNull();
        await act(async () => {
          context.setDataSourceEditState((state) => ({
            ...state,
            dataSources: [{ ...context.adminDataSource, authenticationType }],
          }));
        });
        expect(caInput()).not.toBeNull();
        expect(caInput()?.disabled).toBe(false);
        expect(context.extractDataSourceFromEdit(
          Engine.MYSQL, context.adminDataSource
        ).useSsl).toBe(true);
      } finally {
        harness.unmount();
      }
    }
  );

  test.each(["add", "rename"])(
    "shows forbidden parameter feedback immediately after %s",
    async (operation) => {
      mocks.hasExtraParameters = true;
      const { DataSourceForm } = await vi.importActual<
        typeof import("./DataSourceForm")
      >("./DataSourceForm");
      let context!: ReturnType<typeof useInstanceFormContext>;
      const Editor = () => {
        context = useInstanceFormContext();
        return (
          <DataSourceForm
            dataSource={context.adminDataSource}
            onDataSourceChange={(ds) => context.setDataSourceEditState((state) => ({
              ...state, dataSources: [ds],
            }))}
            optionsOnly
          />
        );
      };
      const harness = renderIntoContainer();
      const button = (text: string) => Array.from(
        harness.container.querySelectorAll("button")
      ).find((element) => element.textContent === text)!;
      const input = (value: string) => Array.from(
        harness.container.querySelectorAll<HTMLInputElement>(
          'input[aria-label="instance.parameter-name-placeholder"]'
        )
      ).find((element) => element.value === value)!;
      try {
        await harness.render(
          <InstanceFormProvider><Editor /></InstanceFormProvider>
        );
        await act(async () => {
          context.setDataSourceEditState((state) => ({
            ...state,
            dataSources: [{ ...context.adminDataSource, host: "db.example.com" }],
          }));
        });
        expect(context.checkDataSource([context.adminDataSource])).toBe(true);
        await act(async () => { button("instance.add-parameter").click(); });
        await act(async () => {
          fireEvent.change(input(""), {
            target: { value: operation === "add" ? "allowAllFiles" : "timeout" },
          });
        });
        await act(async () => { button("common.add").click(); });
        if (operation === "rename") {
          await act(async () => {
            fireEvent.change(input("timeout"), { target: { value: "allowAllFiles" } });
          });
        }
        expect(context.checkDataSource([context.adminDataSource])).toBe(false);
        expect(harness.container.textContent).toContain("instance.validation.forbidden-parameter");
        expect(input("allowAllFiles").getAttribute("aria-invalid")).toBe("true");
        const errorId = input("allowAllFiles").getAttribute("aria-describedby");
        expect(errorId).toBeTruthy();
        expect(harness.container.querySelector(`[id="${errorId}"]`)?.textContent).toBe(
          "instance.validation.forbidden-parameter"
        );
        await act(async () => {
          fireEvent.change(input("allowAllFiles"), { target: { value: "timeout" } });
        });
        expect(context.checkDataSource([context.adminDataSource])).toBe(true);
        expect(harness.container.textContent).not.toContain("instance.validation.forbidden-parameter");
      } finally {
        harness.unmount();
      }
    }
  );

  const tlsExtraParameters = {
    SSL: "FALSE",
    "ssl verify": "TRUE",
    WALLET: "/etc/oracle-wallet",
    SERVER: "standby.example.com:2484",
  };

  test.each<{
    name: string;
    engine: Engine;
    useSsl: boolean;
    notices: Partial<Record<string, string>>;
  }>([
    {
      name: "Oracle with TLS mode TLS",
      engine: Engine.ORACLE,
      useSsl: true,
      notices: {
        SSL: "data-source.extra-params.overridden-by-tls",
        "ssl verify": "data-source.extra-params.overridden-by-tls",
        WALLET: "data-source.extra-params.wallet-overridden-by-tls",
      },
    },
    {
      name: "Oracle with TLS mode Disabled",
      engine: Engine.ORACLE,
      useSsl: false,
      notices: {},
    },
    {
      name: "MySQL with TLS on",
      engine: Engine.MYSQL,
      useSsl: true,
      notices: {},
    },
  ])(
    "marks extra parameters the TLS section overrides: $name",
    async ({ engine, useSsl, notices }) => {
      mocks.hasSSL = true;
      mocks.hasExtraParameters = true;
      const { DataSourceForm } = await vi.importActual<
        typeof import("./DataSourceForm")
      >("./DataSourceForm");
      let context!: ReturnType<typeof useInstanceFormContext>;
      const Editor = () => {
        context = useInstanceFormContext();
        return (
          <DataSourceForm
            dataSource={context.adminDataSource}
            onDataSourceChange={(ds) => context.setDataSourceEditState((state) => ({
              ...state, dataSources: [ds],
            }))}
            optionsOnly
          />
        );
      };
      const harness = renderIntoContainer();
      const notice = (key: string) => {
        const input = Array.from(
          harness.container.querySelectorAll<HTMLInputElement>(
            'input[aria-label="instance.parameter-name-placeholder"]'
          )
        ).find((element) => element.value === key);
        expect(input).toBeDefined();
        const ids = input?.getAttribute("aria-describedby")?.split(" ") ?? [];
        const texts = ids.map(
          (id) => harness.container.querySelector(`[id="${id}"]`)?.textContent
        );
        return texts.length > 0 ? texts.join(" ") : undefined;
      };
      try {
        await harness.render(
          <InstanceFormProvider><Editor /></InstanceFormProvider>
        );
        await act(async () => {
          context.setBasicInfo((previous) => ({ ...previous, engine }));
          context.setDataSourceEditState((state) => ({
            ...state,
            dataSources: [{
              ...context.adminDataSource,
              host: "db.example.com",
              serviceName: "ORCLPDB1",
              useSsl,
              extraConnectionParameters: tlsExtraParameters,
            }],
          }));
        });
        for (const key of Object.keys(tlsExtraParameters)) {
          expect(notice(key), key).toBe(notices[key]);
        }
        expect(context.checkDataSource([context.adminDataSource])).toBe(true);
      } finally {
        harness.unmount();
      }
    }
  );

  test("places add parameter in the extra parameters form field", async () => {
    mocks.hasExtraParameters = true;
    const { DataSourceForm } = await vi.importActual<
      typeof import("./DataSourceForm")
    >("./DataSourceForm");
    const Editor = () => {
      const context = useInstanceFormContext();
      return (
        <DataSourceForm
          dataSource={context.adminDataSource}
          onDataSourceChange={() => undefined}
          optionsOnly
        />
      );
    };
    const harness = renderIntoContainer();

    try {
      await harness.render(
        <InstanceFormProvider>
          <Editor />
        </InstanceFormProvider>
      );

      const addParameter = Array.from(
        harness.container.querySelectorAll("button")
      ).find((element) => element.textContent === "instance.add-parameter");
      const field = addParameter?.closest('[data-slot="form-field"]');

      expect(field).not.toBeNull();
      expect(
        field?.querySelector('[data-slot="form-field-title"]')?.textContent
      ).toBe("data-source.extra-params.self");
      expect(addParameter?.className).toContain("h-7");
      expect(addParameter?.className).toContain("border-control-border");
      expect(addParameter?.className).toContain("self-start");
      expect(addParameter?.querySelector("svg")).not.toBeNull();
    } finally {
      harness.unmount();
    }
  });

  test("keeps the optional username info icon close to its title", async () => {
    const { DataSourceForm } = await vi.importActual<
      typeof import("./DataSourceForm")
    >("./DataSourceForm");
    const Editor = () => {
      const context = useInstanceFormContext();
      return (
        <DataSourceForm
          dataSource={context.adminDataSource}
          onDataSourceChange={() => undefined}
          onOpenInfoPanel={() => undefined}
        />
      );
    };
    const harness = renderIntoContainer();

    try {
      await harness.render(
        <InstanceFormProvider>
          <Editor />
        </InstanceFormProvider>
      );

      const usernameTitle = Array.from(
        harness.container.querySelectorAll('[data-slot="form-field-title"]')
      ).find((title) => title.textContent?.includes("common.username"));
      const infoButton = usernameTitle?.querySelector<HTMLButtonElement>(
        'button[aria-label="instance.authentication"]'
      );

      expect(infoButton).not.toBeNull();
      expect(infoButton?.className).toContain("w-6");
      expect(infoButton?.className).not.toContain("h-auto");
      expect(infoButton?.className).toContain("-ml-1");
      expect(infoButton?.parentElement?.className).toContain("gap-x-1");
    } finally {
      harness.unmount();
    }
  });

  test("clears errors when deleting the final invalid label unmounts its editor", async () => {
    const { LabelListEditor } = await vi.importActual<
      typeof import("@/components/LabelListEditor")
    >("@/components/LabelListEditor");
    let context!: ReturnType<typeof useInstanceFormContext>;
    const Labels = () => {
      context = useInstanceFormContext();
      return context.labelKVList.length > 0 ? (
        <LabelListEditor
          kvList={context.labelKVList}
          onChange={context.setLabelKVList}
          onErrorsChange={context.setLabelErrors}
          readonly={false}
          showErrors
        />
      ) : null;
    };
    const harness = renderIntoContainer();
    try {
      await harness.render(
        <InstanceFormProvider
          instance={create(InstanceSchema, {
            name: "instances/prod",
            labels: { team: "platform" },
            engine: Engine.POSTGRES,
          })}
        >
          <Labels />
        </InstanceFormProvider>
      );
      await act(async () => {
        context.setLabelKVList([{ key: "team", value: "" }]);
      });
      expect(context.labelErrors).toEqual(["label.error.value-necessary"]);
      const remove = harness.container.querySelector<HTMLButtonElement>("button")!;
      await act(async () => { remove.click(); });
      expect(context.labelKVList).toEqual([]);
      expect(harness.container.querySelector("input")).toBeNull();
      expect(context.labelErrors).toEqual([]);
    } finally {
      harness.unmount();
    }
  });

  test.each([Engine.BIGQUERY, Engine.SPANNER])("requires resource ID and valid labels when creating GCP engine %s", async (engine) => {
    let context!: ReturnType<typeof useInstanceFormContext>;
    const Capture = () => { context = useInstanceFormContext(); return null; };
    const harness = renderIntoContainer();
    await harness.render(<InstanceFormProvider><Capture /></InstanceFormProvider>);
    await act(async () => {
      context.setBasicInfo((previous) => ({ ...previous, engine, title: "Production" }));
      context.setDataSourceEditState((previous) => ({ ...previous, dataSources: [{ ...createDataSourceDraft(engine), id: "admin", type: DataSourceType.ADMIN, projectId: "valid-project", instanceId: "valid-instance" }] }));
    });
    expect(context.allowCreate).toBe(false);
    await act(async () => { context.setResourceIdValidated(true); });
    expect(context.allowCreate).toBe(true);
    await act(async () => { context.setLabelErrors(["invalid label"]); });
    expect(context.allowCreate).toBe(false);
    harness.unmount();
  });

  describe("checkDataSource AWS region requirement", () => {
    const awsDataSource = (region: string, withCredential: boolean) => {
      const ds = createDataSourceDraft(
        Engine.MYSQL,
        create(DataSourceSchema, {
          id: "admin",
          type: DataSourceType.ADMIN,
          authenticationType: DataSource_AuthenticationType.AWS_RDS_IAM,
          host: "db.example.com",
          region,
        })
      );
      if (withCredential) {
        ds.iamExtension = {
          case: "awsCredential",
          value: create(DataSource_AWSCredentialSchema, {}),
        };
      }
      return ds;
    };

    const CheckDataSourceProbe = () => {
      const ctx = useInstanceFormContext();
      return (
        <div
          data-credential-no-region={String(
            ctx.checkDataSource([awsDataSource("", true)])
          )}
          data-credential-with-region={String(
            ctx.checkDataSource([awsDataSource("us-east-1", true)])
          )}
          data-default-chain-no-region={String(
            ctx.checkDataSource([awsDataSource("", false)])
          )}
        />
      );
    };

    const instanceOfEngine = (engine: Engine) =>
      create(InstanceSchema, {
        name: "instances/aws-check",
        title: "AWS check",
        engine,
        environment: "environments/prod",
        dataSources: [
          create(DataSourceSchema, { id: "admin", type: DataSourceType.ADMIN }),
        ],
      });

    test("DynamoDB requires a region only with a specific credential", async () => {
      const harness = renderIntoContainer();

      await harness.render(
        <InstanceFormProvider instance={instanceOfEngine(Engine.DYNAMODB)}>
          <CheckDataSourceProbe />
        </InstanceFormProvider>
      );

      const probe = harness.container.firstElementChild as HTMLElement;
      expect(probe.dataset.credentialNoRegion).toBe("false");
      expect(probe.dataset.credentialWithRegion).toBe("true");
      expect(probe.dataset.defaultChainNoRegion).toBe("true");

      harness.unmount();
    });

    test("other engines require a region for AWS IAM even on the default credential chain", async () => {
      const harness = renderIntoContainer();

      await harness.render(
        <InstanceFormProvider instance={instanceOfEngine(Engine.POSTGRES)}>
          <CheckDataSourceProbe />
        </InstanceFormProvider>
      );

      const probe = harness.container.firstElementChild as HTMLElement;
      expect(probe.dataset.credentialNoRegion).toBe("false");
      expect(probe.dataset.credentialWithRegion).toBe("true");
      expect(probe.dataset.defaultChainNoRegion).toBe("false");

      harness.unmount();
    });
  });

  // The server refuses to carry a stored Kerberos keytab to a destination the
  // caller moved, so the form has to fail the data source before it offers to
  // save it — otherwise the refusal arrives as a connection failure.
  describe("checkDataSource Kerberos keytab resupply", () => {
    const storedDataSource = create(DataSourceSchema, {
      id: "admin",
      type: DataSourceType.ADMIN,
      host: "hive.example.com",
      port: "10000",
      saslConfig: {
        mechanism: {
          case: "krbConfig",
          value: {
            primary: "bytebase",
            realm: "EXAMPLE.COM",
            kdcHost: "kdc.example.com",
            kdcPort: "88",
          },
        },
      },
    });

    const editedDataSource = (edit: (ds: EditDataSource) => void) => {
      const ds = createDataSourceDraft(Engine.HIVE, storedDataSource);
      edit(ds);
      return ds;
    };

    const movedHost = () =>
      editedDataSource((ds) => {
        ds.host = "hive-2.example.com";
      });

    const KeytabProbe = () => {
      const ctx = useInstanceFormContext();
      return (
        <div
          data-username-only={String(
            ctx.checkDataSource([
              editedDataSource((ds) => {
                ds.username = "hive";
              }),
            ])
          )}
          data-moved-host={String(ctx.checkDataSource([movedHost()]))}
          data-moved-kdc={String(
            ctx.checkDataSource([
              editedDataSource((ds) => {
                if (ds.saslConfig?.mechanism?.case === "krbConfig") {
                  ds.saslConfig.mechanism.value.kdcHost = "kdc-2.example.com";
                }
              }),
            ])
          )}
          data-moved-with-keytab={String(
            ctx.checkDataSource([
              editedDataSource((ds) => {
                ds.host = "hive-2.example.com";
                if (ds.saslConfig?.mechanism?.case === "krbConfig") {
                  ds.saslConfig.mechanism.value.keytab = new Uint8Array([5, 2]);
                }
              }),
            ])
          )}
          data-needs-resupply={String(ctx.needsKeytabResupply(movedHost()))}
        />
      );
    };

    test("a moved destination fails the data source until the keytab is uploaded again", async () => {
      const harness = renderIntoContainer();

      await harness.render(
        <InstanceFormProvider
          instance={create(InstanceSchema, {
            name: "instances/hive",
            title: "Hive",
            engine: Engine.HIVE,
            environment: "environments/prod",
            dataSources: [storedDataSource],
          })}
        >
          <KeytabProbe />
        </InstanceFormProvider>
      );

      const probe = harness.container.firstElementChild as HTMLElement;
      expect(probe.dataset.usernameOnly).toBe("true");
      expect(probe.dataset.movedHost).toBe("false");
      expect(probe.dataset.movedKdc).toBe("false");
      expect(probe.dataset.movedWithKeytab).toBe("true");
      expect(probe.dataset.needsResupply).toBe("true");

      harness.unmount();
    });

    const ResupplyProbe = ({ build }: { build: () => EditDataSource }) => {
      const ctx = useInstanceFormContext();
      return <div data-needs-resupply={String(ctx.needsKeytabResupply(build()))} />;
    };

    const renderWithStored = async (
      stored: DataSource[],
      build: () => EditDataSource
    ) => {
      const harness = renderIntoContainer();
      await harness.render(
        <InstanceFormProvider
          instance={create(InstanceSchema, {
            name: "instances/hive",
            title: "Hive",
            engine: Engine.HIVE,
            environment: "environments/prod",
            dataSources: stored,
          })}
        >
          <ResupplyProbe build={build} />
        </InstanceFormProvider>
      );
      const probe = harness.container.firstElementChild as HTMLElement;
      const result = probe.dataset.needsResupply;
      harness.unmount();
      return result;
    };

    // The comparison runs on what the form would send, not on the edit state,
    // because that is what the server merges and then compares.
    test("the port the form fills in for the engine counts as a move", async () => {
      const withoutPort = create(DataSourceSchema, {
        ...storedDataSource,
        port: "",
      });
      expect(
        await renderWithStored([withoutPort], () =>
          createDataSourceDraft(Engine.HIVE, withoutPort)
        )
      ).toBe("true");
    });

    test("an SSH tunnel the form drops for the engine counts as a move", async () => {
      const withTunnel = create(DataSourceSchema, {
        ...storedDataSource,
        sshHost: "bastion.example.com",
        sshPort: "22",
      });
      expect(
        await renderWithStored([withTunnel], () =>
          createDataSourceDraft(Engine.HIVE, withTunnel)
        )
      ).toBe("true");
    });

    // checkDataSource runs over every data source, so the stored record has to
    // be the one with the same ID rather than whichever comes first.
    test("each data source is compared against its own stored record", async () => {
      const readonlyDataSource = create(DataSourceSchema, {
        ...storedDataSource,
        id: "readonly",
        type: DataSourceType.READ_ONLY,
        host: "hive-replica.example.com",
      });
      expect(
        await renderWithStored([storedDataSource, readonlyDataSource], () =>
          createDataSourceDraft(Engine.HIVE, readonlyDataSource)
        )
      ).toBe("false");
      expect(
        await renderWithStored([storedDataSource, readonlyDataSource], () => {
          const ds = createDataSourceDraft(Engine.HIVE, readonlyDataSource);
          ds.host = "hive-replica-2.example.com";
          return ds;
        })
      ).toBe("true");
    });
  });
});
