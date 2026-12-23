import type { ButtonHTMLAttributes, ReactNode } from "react";
import { act, useState } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Engine, State } from "@/types/proto-es/v1/common_pb";
import { IssueComment_ThreadState } from "@/types/proto-es/v1/issue_service_pb";
import type { PlanCheckRun } from "@/types/proto-es/v1/plan_service_pb";
import type { CheckReleaseResponse_CheckResult } from "@/types/proto-es/v1/release_service_pb";
import type { PlanDetailPageState } from "../shell/hooks/types";
import { PlanDetailProvider } from "../shell/PlanDetailContext";
import {
  DatabaseGroupTarget,
  PlanDetailChangesBranch,
} from "./PlanDetailChangesBranch";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  completeDraftChecks: undefined as undefined | ((content: Uint8Array | undefined, results: CheckReleaseResponse_CheckResult[] | undefined) => void),
  issueComments: [] as unknown[],
  sheetsByName: {} as Record<
    string,
    { content: Uint8Array; contentSize: bigint; name: string }
  >,
  fetchDatabases: vi.fn(),
  fetchDBGroupListByProjectName: vi.fn(),
  getDatabaseByName: vi.fn(),
  getDBGroupByName: vi.fn(),
  getInstanceResource: vi.fn(),
  getPlanOptionVisibility: vi.fn(),
  getProjectByName: vi.fn(),
  selectedSelectValueChange: undefined as
    | ((value: string | null | undefined) => void)
    | undefined,
  instanceRoleServiceClientConnect: {
    listInstanceRoles: vi.fn(async () => ({
      roles: [] as Array<{ roleName: string }>,
    })),
  },
  localSheets: new Map<
    string,
    { content: Uint8Array; contentSize: bigint; name: string }
  >(),
  localSheetsVersion: 0,
  localSheetListeners: new Set<() => void>(),
  patchState: vi.fn(),
  routerPush: vi.fn(),
  setDisplayedSpecId: vi.fn(),
  databaseStore: {
    batchGetOrFetchDatabases: vi.fn(async () => []),
    fetchDatabases: vi.fn(),
    getDatabaseByName: vi.fn(),
  },
  dbGroupStore: {
    fetchDBGroupListByProjectName: vi.fn(),
    getDBGroupByName: vi.fn(),
    getOrFetchDBGroupByName: vi.fn(async () => ({
      name: "projects/foo/databaseGroups/group-a",
      matchedDatabases: [] as Array<{ name: string }>,
    })),
    createSheet: vi.fn(async (_projectName, sheet) => sheet),
    getOrFetchSheetByName: vi.fn(async () => undefined),
  },
  environmentStore: {
    getEnvironmentByName: vi.fn(),
  },
  projectStore: {
    getProjectByName: vi.fn(),
  },
}));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({
    t: (
      key: string,
      options?: Record<string, string | number>
    ): string => {
      if (key === "plan.spec.change-reference.accessible-label") {
        return `Change ${options?.index}: ${options?.label}`;
      }
      if (key === "plan.spec.change-reference.database-count") {
        return `${options?.count} databases`;
      }
      if (key === "plan.spec.change-reference.environment-overflow") {
        return `${options?.environment} +${options?.count} environments`;
      }
      if (key === "plan.spec.change-reference.new-change") {
        return "New change";
      }
      return key;
    },
  }),
}));

vi.mock("@bufbuild/protobuf", () => ({
  clone: (_schema: unknown, message: unknown) =>
    JSON.parse(JSON.stringify(message)),
  create: (_schema: unknown, init?: Record<string, unknown>) => ({ ...init }),
}));

vi.mock("@/hooks/useSessionPageSize", () => ({
  useSessionPageSize: () => [20, () => {}],
}));

vi.mock("@/components/EngineIcon", () => ({
  EngineIcon: () => null,
}));

vi.mock("@/components/EnvironmentLabel", () => ({
  EnvironmentLabel: () => null,
}));

vi.mock("@/components/ui/button", () => ({
  Button: ({ children, ...props }: ButtonHTMLAttributes<HTMLButtonElement>) => (
    <button {...props}>{children}</button>
  ),
}));

vi.mock("@/components/ui/dropdown-menu", () => ({
  DropdownMenu: ({ children }: { children: ReactNode }) => <>{children}</>,
  DropdownMenuContent: ({ children }: { children: ReactNode }) => (
    <div>{children}</div>
  ),
  DropdownMenuItem: ({ children }: { children: ReactNode }) => (
    <div>{children}</div>
  ),
  DropdownMenuTrigger: ({ children }: { children: ReactNode }) => (
    <button>{children}</button>
  ),
}));

vi.mock("@/components/ui/search-input", () => ({
  SearchInput: ({
    wrapperClassName,
    ...props
  }: React.InputHTMLAttributes<HTMLInputElement> & {
    wrapperClassName?: string;
  }) => (
    <div
      className={`relative flex-1 ${wrapperClassName ?? ""}`}
      data-testid="targets-search-wrapper"
      data-wrapper-class-name={wrapperClassName}
    >
      <input {...props} />
    </div>
  ),
}));

vi.mock("@/components/ui/select", () => ({
  Select: ({
    children,
    onValueChange,
  }: {
    children: ReactNode;
    onValueChange?: (value: string | null | undefined) => void;
  }) => {
    mocks.selectedSelectValueChange = onValueChange;
    return <div>{children}</div>;
  },
  SelectContent: ({ children }: { children: ReactNode }) => (
    <div>{children}</div>
  ),
  SelectItem: ({
    children,
    value,
  }: {
    children: ReactNode;
    value?: string;
  }) => {
    const onValueChange = mocks.selectedSelectValueChange;
    return (
      <button onClick={() => onValueChange?.(value)} type="button">
        {children}
      </button>
    );
  },
  SelectTrigger: ({ children }: { children: ReactNode }) => (
    <button>{children}</button>
  ),
  SelectValue: ({ placeholder }: { placeholder?: string }) => (
    <span>{placeholder}</span>
  ),
}));

vi.mock("@/components/ui/sheet", () => ({
  Sheet: ({ children, open }: { children: ReactNode; open: boolean }) =>
    open ? <div>{children}</div> : null,
  SheetBody: ({
    children,
    className,
  }: {
    children: ReactNode;
    className?: string;
  }) => (
    <div
      className={`flex flex-1 flex-col overflow-y-auto px-6 py-4 ${className ?? ""}`}
      data-testid="targets-sheet-body"
    >
      {children}
    </div>
  ),
  SheetContent: ({ children }: { children: ReactNode }) => (
    <div>{children}</div>
  ),
  SheetFooter: ({ children }: { children: ReactNode }) => <div>{children}</div>,
  SheetHeader: ({ children }: { children: ReactNode }) => <div>{children}</div>,
  SheetTitle: ({ children }: { children: ReactNode }) => <h2>{children}</h2>,
}));

vi.mock("@/components/ui/switch", () => ({
  Switch: ({
    checked,
    disabled,
    onCheckedChange,
  }: {
    checked: boolean;
    disabled?: boolean;
    onCheckedChange: (checked: boolean) => void;
  }) => (
    <button
      disabled={disabled}
      onClick={() => onCheckedChange(!checked)}
      type="button"
    >
      {checked ? "switch-on" : "switch-off"}
    </button>
  ),
}));

vi.mock("@/components/ui/tooltip", () => ({
  Tooltip: ({ children }: { children: ReactNode }) => <>{children}</>,
  BlockTooltip: ({ children }: { children: ReactNode }) => <>{children}</>,
}));

vi.mock("@/components/ui/popover", () => ({
  Popover: ({ children }: { children: ReactNode }) => <div>{children}</div>,
  PopoverContent: ({ children }: { children: ReactNode }) => (
    <div>{children}</div>
  ),
  PopoverTrigger: ({ children }: { children: ReactNode }) => (
    <button type="button">{children}</button>
  ),
}));

vi.mock("@/lib/utils", () => ({
  cn: (...classes: Array<string | false | null | undefined>) =>
    classes.filter(Boolean).join(" "),
}));

vi.mock("@/app/router", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/app/router")>()),
  router: {
    push: mocks.routerPush,
    resolve: () => ({ href: "/database-group-detail" }),
  },
}));

vi.mock("@/types", () => ({
  getTimeForPbTimestampProtoEs: () => 0,
  isValidDatabaseGroupName: (name: string) =>
    name?.includes("/databaseGroups/"),
  isValidDatabaseName: (name: string) => name?.includes("/databases/"),
  isValidReleaseName: (name: string) => name?.includes("/releases/"),
  unknownDatabaseGroup: () => ({ name: "", matchedDatabases: [] }),
}));

vi.mock("@/api", () => ({
  instanceRoleServiceClientConnect: mocks.instanceRoleServiceClientConnect,
  planServiceClientConnect: {
    updatePlan: vi.fn(async (request) => request.plan),
  },
}));

vi.mock("@/stores", () => ({
  getProjectNameAndDatabaseGroupName: (name: string) =>
    name.split("/databaseGroups/"),
  pushNotification: vi.fn(),
}));

vi.mock("../shared/stores/usePlanDetailStore", () => ({
  usePlanDetailStore: (selector: (state: unknown) => unknown) =>
    selector({
      placements: new Map(),
      placementTargets: new Map(),
      setDisplayedSpecId: mocks.setDisplayedSpecId,
    }),
}));

// The migrated component reads resource state via imperative
// `useAppStore.getState().<method>()` and reactive selectors over app-store
// maps. Delegate map lookups to the existing store mocks so per-test setup
// keeps working.
vi.mock("@/stores/app", async () => {
  const { DatabaseGroupView } = await vi.importActual<
    typeof import("@/types/proto-es/v1/database_group_service_pb")
  >("@/types/proto-es/v1/database_group_service_pb");
  const databasesByName = new Proxy({} as Record<string, unknown>, {
    get: (_t, key) =>
      typeof key === "string"
        ? mocks.databaseStore.getDatabaseByName(key)
        : undefined,
  });
  const dbGroupsByName = new Proxy({} as Record<string, unknown>, {
    get: (_t, key) =>
      typeof key === "string"
        ? mocks.dbGroupStore.getDBGroupByName(key)
        : undefined,
  });
  const dbGroupViewByName = new Proxy({} as Record<string, unknown>, {
    get: (_t, key) =>
      typeof key === "string" ? DatabaseGroupView.FULL : undefined,
  });
  const projectsByName = new Proxy({} as Record<string, unknown>, {
    get: (_t, key) =>
      typeof key === "string"
        ? mocks.projectStore.getProjectByName(key)
        : undefined,
  });
  const useAppStore = Object.assign(
    (
      selector: (s: {
        databasesByName: Record<string, unknown>;
        dbGroupsByName: Record<string, unknown>;
        dbGroupViewByName: Record<string, unknown>;
        projectsByName: Record<string, unknown>;
        environmentList: unknown[];
        sheetsByName: typeof mocks.sheetsByName;
        getIssueComments: (issueName: string) => unknown[];
      }) => unknown
    ) =>
      selector({
        databasesByName,
        dbGroupsByName,
        dbGroupViewByName,
        projectsByName,
        environmentList: [],
        sheetsByName: mocks.sheetsByName,
        getIssueComments: () => mocks.issueComments,
      }),
    {
      getState: () => ({
        ...mocks.databaseStore,
        ...mocks.dbGroupStore,
        getProjectByName: mocks.projectStore.getProjectByName,
        getEnvironmentByName: mocks.environmentStore.getEnvironmentByName,
        getSheetByName: () => undefined,
        getOrFetchSheetByName: async () => undefined,
      }),
    }
  );
  return { useAppStore };
});

vi.mock("@/hooks/useAppState", () => ({
  useCurrentUser: () => ({
    name: "users/me@example.com",
    email: "me@example.com",
  }),
}));

vi.mock("@/utils", () => ({
  extractDatabaseResourceName: (name: string) => ({
    databaseName: name.split("/databases/")[1] ?? name,
    instance: name.split("/databases/")[0],
  }),
  getDatabaseEnvironment: () => undefined,
  getInstanceResource: mocks.getInstanceResource,
  hasProjectPermissionV2: () => true,
}));

vi.mock("@/utils/sheet", () => ({
  getStatementSize: () => 0,
}));

vi.mock("@/utils/v1/databaseGroup", () => ({
  extractDatabaseGroupName: (name: string) =>
    name.split("/databaseGroups/")[1] ?? name,
}));

vi.mock("../utils/localSheet", async () => {
  const { useSyncExternalStore } = await import("react");
  return {
    getLocalSheetByName: (name: string) => {
      const existing = mocks.localSheets.get(name);
      if (existing) return existing;
      const sheet = { name, content: new Uint8Array(), contentSize: 0n };
      mocks.localSheets.set(name, sheet);
      return sheet;
    },
    getNextLocalSheetUID: () => "-1",
    getSpecStatementContent: (spec: {
      config?: { case?: string; value?: { sheet?: string } };
    }) => {
      if (spec.config?.case !== "changeDatabaseConfig") return undefined;
      const sheetName = spec.config.value?.sheet;
      const sheet = sheetName ? mocks.localSheets.get(sheetName) : undefined;
      return sheet?.content;
    },
    isSameStatementContent: (a?: Uint8Array, b?: Uint8Array) => {
      if (a === b) return true;
      if (!a || !b || a.length !== b.length) return false;
      return a.every((byte, index) => byte === b[index]);
    },
    removeLocalSheet: vi.fn(),
    setLocalSheetStatement: (
      sheet: { content: Uint8Array; contentSize: bigint },
      statement: string
    ) => {
      const content = new TextEncoder().encode(statement);
      sheet.content = content;
      sheet.contentSize = BigInt(content.byteLength);
      mocks.localSheetsVersion += 1;
      for (const listener of mocks.localSheetListeners) listener();
    },
    useLocalSheetsVersion: () =>
      useSyncExternalStore(
        (listener) => {
          mocks.localSheetListeners.add(listener);
          return () => mocks.localSheetListeners.delete(listener);
        },
        () => mocks.localSheetsVersion
      ),
  };
});

vi.mock("../utils/options", () => ({
  allowGhostForDatabase: () => false,
  getPlanOptionVisibility: mocks.getPlanOptionVisibility,
}));

vi.mock("@/lib/plan/check", async () => ({
  ...(await vi.importActual<typeof import("@/lib/plan/check")>(
    "@/lib/plan/check"
  )),
  transformReleaseCheckResultsToPlanCheckRuns: (
    results: CheckReleaseResponse_CheckResult[]
  ) =>
    results.map(
      (result) =>
        ({
          name: result.target,
          results: [],
        }) as unknown as PlanCheckRun
    ),
}));

vi.mock("../utils/specMutation", () => ({
  updateSpecSheetWithStatement: vi.fn(),
}));

vi.mock("./PlanDetailAggregateChecks", () => ({
  PlanDetailAggregateChecks: () => null,
}));

vi.mock("./PlanDetailDraftChecks", () => ({
  PlanDetailDraftChecks: ({
    checkedContent,
    onCheckResultsChange,
    selectedSpec,
  }: {
    checkedContent?: Uint8Array;
    checkResults?: CheckReleaseResponse_CheckResult[];
    onCheckResultsChange: (
      content: Uint8Array | undefined,
      results: CheckReleaseResponse_CheckResult[] | undefined
    ) => void;
    selectedSpec: {
      config?: { case?: string; value?: { sheet?: string } };
      id: string;
    };
  }) => {
    mocks.completeDraftChecks = onCheckResultsChange;
    return (
      <button
        data-checked-sql={checkedContent ? new TextDecoder().decode(checkedContent) : ""}
        onClick={() => {
          const sheetName =
            selectedSpec.config?.case === "changeDatabaseConfig"
              ? selectedSpec.config.value?.sheet
              : undefined;
          const sheet = sheetName
            ? mocks.localSheets.get(sheetName)
            : undefined;
          const results = [
            {
              advices: [],
              target: `check-run-for-${selectedSpec.id}`,
            } as unknown as CheckReleaseResponse_CheckResult,
          ];
          onCheckResultsChange(sheet?.content, results);
        }}
      >
        run draft checks
      </button>
    );
  },
}));

vi.mock("./PlanDetailStatementSection", () => ({
  PlanDetailStatementSection: ({
    planCheckRuns,
    spec,
    statementVersion,
  }: {
    planCheckRuns?: PlanCheckRun[];
    statementVersion?: number;
    spec: { id: string };
  }) => (
    <div data-testid="statement-section">
      {spec.id}:{planCheckRuns?.map((run) => run.name).join(",") ?? ""}:
      {statementVersion ?? 0}
    </div>
  ),
}));

vi.mock("./PlanDetailTabStrip", () => ({
  PlanDetailTabItem: ({
    accessibleLabel,
    children,
    onSelect,
  }: {
    accessibleLabel?: string;
    children: ReactNode;
    onSelect?: () => void;
  }) => (
    <button aria-label={accessibleLabel} onClick={onSelect}>
      {children}
    </button>
  ),
  PlanDetailTabStrip: ({
    action,
    trailing,
    children,
  }: {
    action?: ReactNode;
    trailing?: ReactNode;
    children: ReactNode;
  }) => (
    <div>
      {action}
      {children}
      {trailing}
    </div>
  ),
}));

const DB_WIDGETS = "instances/test/databases/widgets";
const DB_COGS = "instances/test/databases/cogs";

let container: HTMLDivElement;
let root: ReturnType<typeof createRoot>;

beforeEach(() => {
  vi.useFakeTimers();
  vi.clearAllMocks();
  mocks.completeDraftChecks = undefined;
  mocks.localSheets.clear();
  mocks.issueComments = [];
  mocks.sheetsByName = {};
  mocks.getPlanOptionVisibility.mockReturnValue({
    isolationLevels: [],
    shouldShow: false,
    showGhost: false,
    showInstanceRole: false,
    showIsolationLevel: false,
    showPreBackup: false,
    showTransactionMode: false,
  });
  mocks.getInstanceResource.mockReturnValue({
    engine: Engine.MYSQL,
    engineVersion: "",
    name: "instances/test",
    title: "test",
  });
  mocks.databaseStore.fetchDatabases.mockResolvedValue({
    databases: [{ name: DB_WIDGETS }, { name: DB_COGS }],
    nextPageToken: "",
  });
  mocks.dbGroupStore.fetchDBGroupListByProjectName.mockResolvedValue([
    {
      name: "projects/foo/databaseGroups/group-a",
      title: "group-a",
    },
  ]);
  mocks.databaseStore.getDatabaseByName.mockImplementation((name: string) => ({
    name,
    effectiveEnvironment: "environments/prod",
  }));
  mocks.dbGroupStore.getDBGroupByName.mockReturnValue({
    name: "",
    matchedDatabases: [],
  });
  mocks.projectStore.getProjectByName.mockReturnValue({
    name: "projects/foo",
    title: "Foo",
  });

  container = document.createElement("div");
  document.body.appendChild(container);
  root = createRoot(container);
});

afterEach(() => {
  act(() => {
    root.unmount();
  });
  vi.useRealTimers();
  document.body.removeChild(container);
});

function buildPageState(): PlanDetailPageState {
  return {
    activePhases: new Set(["changes"]),
    bypassLeaveGuardOnce: vi.fn(),
    creationIssueLabels: [],
    currentUser: {
      name: "users/me@example.com",
    } as PlanDetailPageState["currentUser"],
    expandPhase: vi.fn(),
    isCreating: true,
    isEditing: false,
    isInitializing: false,
    isRunningChecks: false,
    pageKey: "foo/create/spec-1",
    patchState: mocks.patchState,
    pendingLeaveConfirm: false,
    plan: {
      name: "projects/foo/plans/create",
      creator: "users/me@example.com",
      hasRollout: false,
      state: State.ACTIVE,
      specs: [
        {
          id: "spec-1",
          config: {
            case: "changeDatabaseConfig",
            value: {
              targets: [],
            },
          },
        },
      ],
    } as unknown as PlanDetailPageState["plan"],
    planCheckRuns: [],
    planId: "create",
    project: {
      name: "projects/foo",
      title: "Foo",
    } as PlanDetailPageState["project"],
    projectCanCreateRollout: true,
    projectId: "foo",
    projectRequireIssueApproval: false,
    projectRequirePlanCheckNoError: false,
    projectTitle: "Foo",
    readonly: false,
    ready: true,
    refreshState: vi.fn(async () => {}),
    resolveLeaveConfirm: vi.fn(),
    routeName: undefined,
    routePhase: "changes",
    selectedTaskName: undefined,
    setCreationIssueLabels: vi.fn(),
    setEditing: vi.fn(),
    setIsRunningChecks: vi.fn(),
    taskRuns: [],
    taskRunsByTaskName: new Map(),
    togglePhase: vi.fn(),
  };
}

function TestHarness({ rerenderToken }: { rerenderToken: number }) {
  return (
    <PlanDetailProvider
      value={{ ...buildPageState(), pageKey: String(rerenderToken) }}
    >
      <PlanDetailChangesBranch
        selectedSpecId="spec-1"
        onSelectedSpecIdChange={vi.fn()}
      />
    </PlanDetailProvider>
  );
}

it("uses the shared warning frame for targets without an environment", async () => {
  mocks.databaseStore.getDatabaseByName.mockImplementation((name: string) => ({ name, effectiveEnvironment: "" }));
  const page = buildPageState();
  if (page.plan.specs[0].config.case === "changeDatabaseConfig") {
    page.plan.specs[0].config.value.targets = [DB_WIDGETS];
  }
  act(() => root.render(<PlanDetailProvider value={page}><PlanDetailChangesBranch selectedSpecId="spec-1" onSelectedSpecIdChange={vi.fn()} /></PlanDetailProvider>));
  await flush();
  const warning = container.querySelector('[role="alert"]');
  expect(warning?.textContent).toContain("plan.targets.non-env-warning.one");
  expect(warning?.classList.contains("px-4")).toBe(true);
  expect(warning?.classList.contains("py-3")).toBe(true);
  expect(warning?.classList.contains("px-3")).toBe(false);
  expect(warning?.classList.contains("py-2")).toBe(false);
  expect(warning?.classList.contains("text-main")).toBe(true);
});

function StatefulSpecHarness({
  targets = [[], []],
}: {
  targets?: [string[], string[]];
}) {
  const [selectedSpecId, setSelectedSpecId] = useState("spec-1");
  const page = buildPageState();
  page.plan.specs = [
    {
      id: "spec-1",
      config: {
        case: "changeDatabaseConfig",
        value: {
          targets: targets[0],
        },
      },
    },
    {
      id: "spec-2",
      config: {
        case: "changeDatabaseConfig",
        value: {
          targets: targets[1],
        },
      },
    },
  ] as unknown as PlanDetailPageState["plan"]["specs"];

  return (
    <PlanDetailProvider value={page}>
      <PlanDetailChangesBranch
        selectedSpecId={selectedSpecId}
        onSelectedSpecIdChange={setSelectedSpecId}
      />
    </PlanDetailProvider>
  );
}

function renderHarness(rerenderToken: number) {
  act(() => {
    root.render(<TestHarness rerenderToken={rerenderToken} />);
  });
}

async function flush() {
  await act(async () => {
    vi.runOnlyPendingTimers();
    await Promise.resolve();
    await Promise.resolve();
  });
}

describe("PlanDetailChangesBranch", () => {
  it("publishes the change on screen, which is the first when none is selected", async () => {
    const page = buildPageState();
    page.plan.specs = [
      { id: "spec-1", config: { case: "changeDatabaseConfig", value: { targets: [] } } },
      { id: "spec-2", config: { case: "changeDatabaseConfig", value: { targets: [] } } },
    ] as unknown as PlanDetailPageState["plan"]["specs"];
    const render = (selectedSpecId: string) =>
      act(() => {
        root.render(
          <PlanDetailProvider value={page}>
            <PlanDetailChangesBranch selectedSpecId={selectedSpecId} onSelectedSpecIdChange={vi.fn()} />
          </PlanDetailProvider>
        );
      });

    render("");
    expect(mocks.setDisplayedSpecId).toHaveBeenLastCalledWith("spec-1");
    render("spec-2");
    expect(mocks.setDisplayedSpecId).toHaveBeenLastCalledWith("spec-2");
    act(() => root.render(null));
    expect(mocks.setDisplayedSpecId).toHaveBeenLastCalledWith(undefined);
  });

  it("shows a count of unresolved threads on the tabs of the changes they anchor to", async () => {
    const page = buildPageState();
    page.issue = { name: "projects/foo/issues/1" } as PlanDetailPageState["issue"];
    const sha = "a".repeat(64);
    page.plan.specs = [
      { id: "spec-orders", config: { case: "changeDatabaseConfig", value: { targets: [DB_WIDGETS], sheet: `projects/foo/sheets/${sha}` } } },
      { id: "spec-cogs", config: { case: "changeDatabaseConfig", value: { targets: [DB_COGS], sheet: `projects/foo/sheets/${sha}` } } },
    ] as unknown as PlanDetailPageState["plan"]["specs"];
    const thread = (id: string, spec: string, opts: { resolved?: boolean; sheetSha256?: string; line?: number } = {}) => ({
      name: `projects/foo/issues/1/issueComments/${id}`,
      comment: id,
      threadState: opts.resolved
        ? IssueComment_ThreadState.RESOLVED
        : IssueComment_ThreadState.OPEN,
      statementAnchor: {
        spec,
        sheetSha256: opts.sheetSha256 ?? sha,
        startPosition: { line: opts.line ?? 1, column: 0 },
        endPosition: { line: opts.line ?? 1, column: 0 },
      },
    });
    mocks.issueComments = [
      thread("a", "spec-orders"),
      thread("b", "spec-orders", { line: 2 }),
      thread("c", "spec-orders", { resolved: true }),
      // Anchored to an older statement: unresolved, but not shown in the editor.
      thread("stale", "spec-orders", { sheetSha256: "b".repeat(64) }),
      thread("d", "spec-cogs", { resolved: true }),
      { name: "projects/foo/issues/1/issueComments/reply", comment: "reply", root: thread("a", "spec-orders").name },
    ];

    act(() => {
      root.render(
        <PlanDetailProvider value={page}>
          <PlanDetailChangesBranch selectedSpecId="spec-orders" onSelectedSpecIdChange={vi.fn()} />
        </PlanDetailProvider>
      );
    });
    await flush();

    const pills = [...container.querySelectorAll("[data-testid='spec-unresolved-threads']")];
    expect(pills.map((pill) => pill.textContent)).toEqual(["2"]);
    expect(pills[0].closest("[aria-label]")?.getAttribute("aria-label")).toContain("widgets");

    const content = new TextEncoder().encode("first\nsecond");
    mocks.sheetsByName = {
      [`projects/foo/sheets/${sha}`]: {
        name: `projects/foo/sheets/${sha}`,
        content,
        contentSize: BigInt(content.byteLength + 1),
      },
    };
    act(() => {
      root.render(
        <PlanDetailProvider value={page}>
          <PlanDetailChangesBranch selectedSpecId="spec-orders" onSelectedSpecIdChange={vi.fn()} />
        </PlanDetailProvider>
      );
    });
    expect(container.querySelector("[data-testid='spec-unresolved-threads']")?.textContent).toBe("1");
  });

  it("renders target-derived change references instead of generic types", async () => {
    const page = buildPageState();
    page.plan.specs = [
      {
        id: "spec-orders",
        config: {
          case: "changeDatabaseConfig",
          value: { targets: [DB_WIDGETS] },
        },
      },
      {
        id: "spec-cogs",
        config: {
          case: "changeDatabaseConfig",
          value: { targets: [DB_COGS] },
        },
      },
    ] as unknown as PlanDetailPageState["plan"]["specs"];

    act(() => {
      root.render(
        <PlanDetailProvider value={page}>
          <PlanDetailChangesBranch
            selectedSpecId="spec-orders"
            onSelectedSpecIdChange={vi.fn()}
          />
        </PlanDetailProvider>
      );
    });
    await flush();

    const references = [
      ...container.querySelectorAll("[data-plan-change-reference]"),
    ];
    expect(
      references.map((reference) =>
        reference.getAttribute("data-plan-change-reference-label")
      )
    ).toEqual(["widgets", "cogs"]);
    expect(references.map((reference) => reference.textContent)).toEqual([
      "widgets",
      "cogs",
    ]);
    expect(container.textContent).not.toContain(
      "plan.spec.type.database-change"
    );
    expect(mocks.databaseStore.batchGetOrFetchDatabases).toHaveBeenCalledWith([
      DB_WIDGETS,
      DB_COGS,
    ], true);
  });

  it("keeps base references when database enrichment fails", async () => {
    mocks.databaseStore.batchGetOrFetchDatabases.mockRejectedValueOnce(
      new Error("database enrichment failed")
    );
    const page = buildPageState();
    page.plan.specs = [
      {
        id: "spec-widgets",
        config: {
          case: "changeDatabaseConfig",
          value: { targets: [DB_WIDGETS] },
        },
      },
    ] as unknown as PlanDetailPageState["plan"]["specs"];

    act(() => {
      root.render(
        <PlanDetailProvider value={page}>
          <PlanDetailChangesBranch
            selectedSpecId="spec-widgets"
            onSelectedSpecIdChange={vi.fn()}
          />
        </PlanDetailProvider>
      );
    });
    await flush();

    expect(mocks.databaseStore.batchGetOrFetchDatabases).toHaveBeenCalledWith(
      [DB_WIDGETS],
      true
    );
    expect(
      container
        .querySelector("[data-plan-change-reference]")
        ?.getAttribute("data-plan-change-reference-label")
    ).toBe("widgets");
  });

  it("keeps same-target changes distinct through their accessible indexes", async () => {
    const page = buildPageState();
    page.plan.specs = [
      {
        id: "spec-1",
        config: {
          case: "changeDatabaseConfig",
          value: { targets: [DB_WIDGETS] },
        },
      },
      {
        id: "spec-2",
        config: {
          case: "changeDatabaseConfig",
          value: { targets: [DB_WIDGETS] },
        },
      },
    ] as unknown as PlanDetailPageState["plan"]["specs"];

    act(() => {
      root.render(
        <PlanDetailProvider value={page}>
          <PlanDetailChangesBranch
            selectedSpecId="spec-1"
            onSelectedSpecIdChange={vi.fn()}
          />
        </PlanDetailProvider>
      );
    });
    await flush();

    const referenceButtons = [
      ...container.querySelectorAll("[data-plan-change-reference]"),
    ].map((reference) => reference.closest("button"));
    expect(
      referenceButtons.map((button) => button?.getAttribute("aria-label"))
    ).toEqual(["Change 1: widgets", "Change 2: widgets"]);
    expect(
      [...container.querySelectorAll("[data-plan-change-reference]")].map(
        (reference) => reference.textContent
      )
    ).toEqual(["1widgets", "2widgets"]);
  });

  it("updates the reference when targets change without changing selection", async () => {
    const page = buildPageState();
    page.plan.specs = [
      {
        id: "spec-1",
        config: {
          case: "changeDatabaseConfig",
          value: { targets: [DB_WIDGETS] },
        },
      },
    ] as unknown as PlanDetailPageState["plan"]["specs"];
    const render = () =>
      root.render(
        <PlanDetailProvider value={page}>
          <PlanDetailChangesBranch
            selectedSpecId="spec-1"
            onSelectedSpecIdChange={vi.fn()}
          />
        </PlanDetailProvider>
      );

    act(render);
    await flush();
    expect(
      container
        .querySelector("[data-plan-change-reference]")
        ?.getAttribute("data-plan-change-reference-label")
    ).toBe("widgets");

    page.plan.specs = [
      {
        id: "spec-1",
        config: {
          case: "changeDatabaseConfig",
          value: { targets: [DB_COGS] },
        },
      },
    ] as unknown as PlanDetailPageState["plan"]["specs"];
    act(render);
    await flush();

    expect(
      container
        .querySelector("[data-plan-change-reference]")
        ?.getAttribute("data-plan-change-reference-label")
    ).toBe("cogs");
  });

  it("renders all targets in a single scrollable sheet list", async () => {
    const page = buildPageState();
    const targets = Array.from(
      { length: 21 },
      (_, index) => `instances/test/databases/db_${index}`
    );
    page.plan.specs = [
      {
        id: "spec-1",
        config: {
          case: "changeDatabaseConfig",
          value: {
            targets,
          },
        },
      },
    ] as unknown as PlanDetailPageState["plan"]["specs"];

    act(() => {
      root.render(
        <PlanDetailProvider value={page}>
          <PlanDetailChangesBranch
            selectedSpecId="spec-1"
            onSelectedSpecIdChange={vi.fn()}
          />
        </PlanDetailProvider>
      );
    });
    await flush();

    const viewAllButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "plan.targets.view-all"
    );
    expect(viewAllButton).toBeTruthy();

    await act(async () => {
      viewAllButton?.click();
    });
    await flush();

    const sheetBody = container.querySelector(
      "[data-testid='targets-sheet-body']"
    );
    const elements = Array.from(sheetBody?.querySelectorAll("*") ?? []);
    const scrollArea = elements.find(
      (element) =>
        element.className.includes("min-h-0") &&
        element.className.includes("flex-1") &&
        element.className.includes("overflow-y-auto")
    );
    const targetList = scrollArea
      ? Array.from(scrollArea.querySelectorAll("*")).find(
          (element) =>
            element.className.includes("flex") &&
            element.className.includes("flex-col") &&
            element.className.includes("gap-2")
        )
      : undefined;
    const searchWrapper = container.querySelector(
      "[data-testid='targets-search-wrapper']"
    );
    const targetRows =
      targetList?.querySelectorAll(".w-full.rounded-sm.border") ?? [];

    expect(sheetBody?.className).toContain("overflow-hidden");
    expect(searchWrapper?.getAttribute("data-wrapper-class-name")).toContain(
      "flex-none"
    );
    expect(scrollArea).toBeTruthy();
    expect(targetList).toBeTruthy();
    expect(targetRows.length).toBe(targets.length);
  });

  it("renders database group overflow as a popover action", async () => {
    mocks.dbGroupStore.getDBGroupByName.mockReturnValue({
      name: "projects/foo/databaseGroups/group-a",
      matchedDatabases: Array.from({ length: 8 }, (_, index) => ({
        name: `instances/test/databases/db_${index}`,
      })),
    });
    mocks.dbGroupStore.getOrFetchDBGroupByName.mockResolvedValue({
      name: "projects/foo/databaseGroups/group-a",
      matchedDatabases: Array.from({ length: 8 }, (_, index) => ({
        name: `instances/test/databases/db_${index}`,
      })),
    });

    act(() => {
      root.render(
        <DatabaseGroupTarget target="projects/foo/databaseGroups/group-a" />
      );
    });
    await flush();

    const moreButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "common.n-more"
    );

    expect(moreButton).toBeTruthy();
    expect(container.textContent).toContain("common.databases");
  });

  it("keeps Add Change target selection when the page rerenders", async () => {
    renderHarness(0);

    const addChangeButton = [...container.querySelectorAll("button")].find(
      (button) => button.getAttribute("aria-label") === "plan.add-spec"
    );
    expect(addChangeButton).toBeTruthy();

    await act(async () => {
      addChangeButton?.click();
    });
    await flush();

    const groupTab = [...container.querySelectorAll("button")].find((button) =>
      button.textContent?.includes("common.database-group")
    );
    expect(groupTab).toBeTruthy();

    await act(async () => {
      groupTab?.click();
    });
    await flush();
    expect(container.textContent).toContain("group-a");

    renderHarness(0);
    await flush();

    expect(container.textContent).toContain("group-a");
  });

  it("gives a database group change the check runs of its matched databases", async () => {
    mocks.dbGroupStore.getDBGroupByName.mockReturnValue({
      name: "projects/foo/databaseGroups/group-a",
      matchedDatabases: [{ name: DB_WIDGETS }],
    });
    const page = buildPageState();
    page.isCreating = false;
    page.plan.specs = [
      {
        id: "spec-1",
        config: {
          case: "changeDatabaseConfig",
          value: { targets: ["projects/foo/databaseGroups/group-a"] },
        },
      },
    ] as unknown as PlanDetailPageState["plan"]["specs"];
    page.planCheckRuns = [
      { name: "run-widgets", results: [{ target: DB_WIDGETS }] },
      { name: "run-cogs", results: [{ target: DB_COGS }] },
    ] as unknown as PlanCheckRun[];

    act(() => {
      root.render(
        <PlanDetailProvider value={page}>
          <PlanDetailChangesBranch
            selectedSpecId="spec-1"
            onSelectedSpecIdChange={vi.fn()}
          />
        </PlanDetailProvider>
      );
    });
    await flush();

    expect(
      container.querySelector('[data-testid="statement-section"]')?.textContent
    ).toBe("spec-1:run-widgets:0");
  });

  it("discards a pending change when navigating to another plan", async () => {
    const page = buildPageState();
    page.isCreating = false;
    page.pageKey = "foo/plan-1";
    page.planId = "plan-1";
    page.plan.name = "projects/foo/plans/plan-1";

    act(() => {
      root.render(
        <PlanDetailProvider value={page}>
          <PlanDetailChangesBranch
            selectedSpecId="spec-1"
            onSelectedSpecIdChange={vi.fn()}
          />
        </PlanDetailProvider>
      );
    });
    await flush();

    await act(async () => {
      (
        [...container.querySelectorAll("button")].find(
          (button) => button.getAttribute("aria-label") === "plan.add-spec"
        ) as HTMLButtonElement
      ).click();
    });
    await flush();
    await act(async () => {
      (
        [...container.querySelectorAll("button")].find((button) =>
          button.textContent?.includes("common.database-group")
        ) as HTMLButtonElement
      ).click();
    });
    await flush();
    await act(async () => {
      (
        [...container.querySelectorAll("tr")].find((row) =>
          row.textContent?.includes("group-a")
        ) as HTMLTableRowElement
      ).click();
    });
    await flush();
    await act(async () => {
      (
        [...container.querySelectorAll("button")].find(
          (button) => button.textContent === "common.confirm"
        ) as HTMLButtonElement
      ).click();
    });
    await flush();

    expect(
      [...container.querySelectorAll("button")].filter((button) =>
        button.querySelector("[data-plan-change-reference]")
      )
    ).toHaveLength(2);
    expect(
      [...container.querySelectorAll("[data-plan-change-reference]")].map(
        (reference) =>
          reference.getAttribute("data-plan-change-reference-label")
      )
    ).toEqual(["New change", "group-a"]);
    expect(
      (
        [...container.querySelectorAll("button")].find(
          (button) => button.getAttribute("aria-label") === "plan.add-spec"
        ) as HTMLButtonElement
      ).disabled
    ).toBe(true);

    const nextPage = buildPageState();
    nextPage.isCreating = false;
    nextPage.pageKey = "foo/plan-2";
    nextPage.planId = "plan-2";
    nextPage.plan.name = "projects/foo/plans/plan-2";
    act(() => {
      root.render(
        <PlanDetailProvider value={nextPage}>
          <PlanDetailChangesBranch
            selectedSpecId="spec-1"
            onSelectedSpecIdChange={vi.fn()}
          />
        </PlanDetailProvider>
      );
    });
    await flush();

    expect(
      [...container.querySelectorAll("button")].filter((button) =>
        button.querySelector("[data-plan-change-reference]")
      )
    ).toHaveLength(1);
    expect(
      (
        [...container.querySelectorAll("button")].find(
          (button) => button.getAttribute("aria-label") === "plan.add-spec"
        ) as HTMLButtonElement
      ).disabled
    ).toBe(false);
    expect(container.textContent).toContain("spec-1::0");
  });

  it("clears per-spec editor state when the page identity changes", async () => {
    const sheetName = "projects/foo/sheets/-1";
    mocks.localSheets.set(sheetName, {
      name: sheetName,
      content: new TextEncoder().encode("select 1;"),
      contentSize: 0n,
    });
    mocks.getPlanOptionVisibility.mockReturnValue({
      isolationLevels: [],
      shouldShow: true,
      showGhost: false,
      showInstanceRole: false,
      showIsolationLevel: false,
      showPreBackup: false,
      showTransactionMode: true,
    });
    const page = buildPageState();
    page.pageKey = "foo/create-1";
    page.plan.specs = [
      {
        id: "spec-1",
        config: {
          case: "changeDatabaseConfig",
          value: { sheet: sheetName, targets: [DB_WIDGETS] },
        },
      },
    ] as unknown as PlanDetailPageState["plan"]["specs"];

    act(() => {
      root.render(
        <PlanDetailProvider value={page}>
          <PlanDetailChangesBranch
            selectedSpecId="spec-1"
            onSelectedSpecIdChange={vi.fn()}
          />
        </PlanDetailProvider>
      );
    });
    await flush();

    await act(async () => {
      (
        [...container.querySelectorAll("button")].find(
          (button) => button.textContent === "run draft checks"
        ) as HTMLButtonElement
      ).click();
    });
    await flush();
    expect(container.textContent).toContain("spec-1:check-run-for-spec-1:0");

    await act(async () => {
      (
        [...container.querySelectorAll("button")].find(
          (button) => button.textContent === "switch-on"
        ) as HTMLButtonElement
      ).click();
    });
    await flush();
    await act(async () => {
      (
        [...container.querySelectorAll("button")].find(
          (button) => button.textContent === "run draft checks"
        ) as HTMLButtonElement
      ).click();
    });
    await flush();
    expect(container.textContent).toContain("spec-1:check-run-for-spec-1:1");

    act(() => {
      root.render(
        <PlanDetailProvider value={{ ...page, pageKey: "foo/create-2" }}>
          <PlanDetailChangesBranch
            selectedSpecId="spec-1"
            onSelectedSpecIdChange={vi.fn()}
          />
        </PlanDetailProvider>
      );
    });
    await flush();

    expect(container.textContent).toContain("spec-1::0");
    expect(container.textContent).not.toContain("check-run-for-spec-1");
  });

  it("does not navigate while adding a change to a creating plan", async () => {
    const onSelectedSpecIdChange = vi.fn();

    act(() => {
      root.render(
        <PlanDetailProvider value={buildPageState()}>
          <PlanDetailChangesBranch
            selectedSpecId="spec-1"
            onSelectedSpecIdChange={onSelectedSpecIdChange}
          />
        </PlanDetailProvider>
      );
    });

    const addChangeButton = [...container.querySelectorAll("button")].find(
      (button) => button.getAttribute("aria-label") === "plan.add-spec"
    );
    expect(addChangeButton).toBeTruthy();

    await act(async () => {
      addChangeButton?.click();
    });
    await flush();

    const groupTab = [...container.querySelectorAll("button")].find((button) =>
      button.textContent?.includes("common.database-group")
    );
    expect(groupTab).toBeTruthy();

    await act(async () => {
      groupTab?.click();
    });
    await flush();

    const groupRow = [...container.querySelectorAll("tr")].find((row) =>
      row.textContent?.includes("group-a")
    );
    expect(groupRow).toBeTruthy();

    await act(async () => {
      (groupRow as HTMLElement | undefined)?.click();
    });
    await flush();

    const confirmButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "common.confirm"
    );
    expect(confirmButton).toBeTruthy();
    expect(confirmButton?.disabled).toBe(false);

    await act(async () => {
      confirmButton?.click();
    });
    await flush();

    expect(onSelectedSpecIdChange).toHaveBeenCalled();
    expect(mocks.routerPush).not.toHaveBeenCalled();
  });

  it("does not copy draft check runs between creating plan changes", async () => {
    act(() => {
      root.render(<StatefulSpecHarness />);
    });

    await act(async () => {
      (
        [...container.querySelectorAll("button")].find(
          (button) => button.textContent === "run draft checks"
        ) as HTMLButtonElement
      ).click();
    });
    await flush();

    expect(container.textContent).toContain("spec-1:check-run-for-spec-1");

    const specTabs = [...container.querySelectorAll("button")].filter(
      (button) => button.querySelector("[data-plan-change-reference]")
    );
    expect(specTabs.length).toBe(2);

    await act(async () => {
      specTabs[1]?.click();
    });
    await flush();

    expect(container.textContent).toContain("spec-2:");
    expect(container.textContent).not.toContain("spec-2:check-run-for-spec-1");
  });

  it("does not show target loading when switching between cached changes", () => {
    mocks.databaseStore.batchGetOrFetchDatabases.mockImplementation(
      () => new Promise(() => {})
    );

    act(() => {
      root.render(
        <StatefulSpecHarness targets={[[DB_WIDGETS], [DB_COGS]]} />
      );
    });

    expect(
      container.querySelector('[data-testid="targets-loading"]')
    ).toBeNull();

    const specTabs = [...container.querySelectorAll("button")].filter(
      (button) => button.querySelector("[data-plan-change-reference]")
    );
    expect(specTabs.length).toBe(2);

    act(() => {
      specTabs[1]?.click();
    });

    expect(
      container.querySelector('[data-testid="targets-loading"]')
    ).toBeNull();
  });

  it("marks Targets as required only while the change on screen has none", () => {
    const targetsHeading = () =>
      [...container.querySelectorAll("div")].find(
        (element) =>
          element.children.length > 0 &&
          element.textContent?.replace("*", "") === "plan.targets.title"
      )?.textContent;

    act(() => {
      root.render(<StatefulSpecHarness targets={[[], [DB_WIDGETS]]} />);
    });

    expect(targetsHeading()).toBe("plan.targets.title*");

    const specTabs = [...container.querySelectorAll("button")].filter(
      (button) => button.querySelector("[data-plan-change-reference]")
    );
    act(() => {
      specTabs[1]?.click();
    });

    expect(targetsHeading()).toBe("plan.targets.title");
  });

  it("offers Select targets in place of the pencil while an editable change has none", async () => {
    const buttons = () => [...container.querySelectorAll("button")];
    const selectTargets = () =>
      buttons().find((button) => button.textContent === "plan.select-targets");
    const editPencil = () =>
      buttons().find(
        (button) => button.getAttribute("aria-label") === "common.edit"
      );

    act(() => {
      root.render(<StatefulSpecHarness targets={[[], [DB_WIDGETS]]} />);
    });

    expect(selectTargets()).toBeTruthy();
    expect(editPencil()).toBeUndefined();
    expect(container.textContent).not.toContain("common.database-group");

    await act(async () => {
      selectTargets()?.click();
    });
    await flush();

    expect(container.textContent).toContain("common.database-group");
  });

  it("tells a reader that no targets are selected without offering to select them", () => {
    const page = buildPageState();
    page.readonly = true;
    page.plan.specs = [
      { id: "spec-1", config: { case: "changeDatabaseConfig", value: { targets: [] } } },
    ] as unknown as PlanDetailPageState["plan"]["specs"];

    act(() => {
      root.render(
        <PlanDetailProvider value={page}>
          <PlanDetailChangesBranch selectedSpecId="spec-1" onSelectedSpecIdChange={vi.fn()} />
        </PlanDetailProvider>
      );
    });

    expect(container.textContent).toContain("plan.targets.no-targets-selected");
    expect(container.textContent).not.toContain("plan.select-targets");
  });

  it("loads the other targets when a database group fails to load", async () => {
    mocks.databaseStore.getDatabaseByName.mockReturnValue({ name: "" });
    mocks.dbGroupStore.getOrFetchDBGroupByName.mockImplementation((async (
      name: string
    ) => {
      if (name.endsWith("/deleted")) throw new Error("group not found");
      return { name, matchedDatabases: [{ name: DB_WIDGETS }, { name: DB_COGS }] };
    }) as never);

    act(() => {
      root.render(
        <StatefulSpecHarness
          targets={[
            [
              DB_WIDGETS,
              "projects/foo/databaseGroups/deleted",
              "projects/foo/databaseGroups/group-a",
            ],
            [],
          ]}
        />
      );
    });
    await flush();

    // The repeated name sets this request apart from the change reference's,
    // which asks for each database once.
    expect(mocks.databaseStore.batchGetOrFetchDatabases).toHaveBeenCalledWith(
      [DB_WIDGETS, DB_WIDGETS, DB_COGS],
      true
    );
  });

  it("shows target loading while a change target is not cached", () => {
    mocks.databaseStore.getDatabaseByName.mockReturnValue({ name: "" });
    mocks.databaseStore.batchGetOrFetchDatabases.mockImplementation(
      () => new Promise(() => {})
    );

    act(() => {
      root.render(<StatefulSpecHarness targets={[[DB_WIDGETS], []]} />);
    });

    expect(
      container.querySelector('[data-testid="targets-loading"]')
    ).not.toBeNull();
  });

  it("keeps hook order stable when the selected spec appears after an empty render", async () => {
    const consoleError = vi
      .spyOn(console, "error")
      .mockImplementation(() => undefined);
    const emptyPage = buildPageState();
    emptyPage.plan.specs =
      [] as unknown as PlanDetailPageState["plan"]["specs"];
    const page = buildPageState();

    try {
      act(() => {
        root.render(
          <PlanDetailProvider value={emptyPage}>
            <PlanDetailChangesBranch
              selectedSpecId="spec-1"
              onSelectedSpecIdChange={vi.fn()}
            />
          </PlanDetailProvider>
        );
      });
      await flush();

      expect(container.textContent).toContain("common.no-data");

      act(() => {
        root.render(
          <PlanDetailProvider value={page}>
            <PlanDetailChangesBranch
              selectedSpecId="spec-1"
              onSelectedSpecIdChange={vi.fn()}
            />
          </PlanDetailProvider>
        );
      });
      await flush();
    } finally {
      consoleError.mockRestore();
    }

    expect(
      consoleError.mock.calls.some((call) =>
        String(call[0]).includes(
          "React has detected a change in the order of Hooks"
        )
      )
    ).toBe(false);
  });

  it("does not render the spec sections with duplicate React keys", async () => {
    // View mode (not creating) renders the Targets/Statement/Options sections.
    const page = buildPageState();
    page.isCreating = false;
    const renderBranch = () =>
      act(() => {
        root.render(
          <PlanDetailProvider value={{ ...page }}>
            <PlanDetailChangesBranch
              selectedSpecId="spec-1"
              onSelectedSpecIdChange={vi.fn()}
            />
          </PlanDetailProvider>
        );
      });

    // React only flags duplicate sibling keys during update reconciliation —
    // the live page hits this constantly as it re-renders (data loads,
    // polling). The spec sections must not share key={selectedSpec.id}.
    renderBranch();
    await flush();
    const consoleError = vi
      .spyOn(console, "error")
      .mockImplementation(() => undefined);
    renderBranch();
    await flush();
    const fired = consoleError.mock.calls.some((call) =>
      String(call[0]).includes("two children with the same key")
    );
    consoleError.mockRestore();

    expect(fired).toBe(false);
  });

  it("passes the checked statement bytes to draft diagnostic help", async () => {
    const sheetName = "projects/foo/sheets/-1";
    mocks.localSheets.set(sheetName, {
      name: sheetName,
      content: new TextEncoder().encode("select 1;"),
      contentSize: 0n,
    });
    const page = buildPageState();
    if (page.plan.specs[0].config.case === "changeDatabaseConfig") {
      page.plan.specs[0].config.value.sheet = sheetName;
    }
    act(() => root.render(<PlanDetailProvider value={page}><PlanDetailChangesBranch selectedSpecId="spec-1" onSelectedSpecIdChange={vi.fn()} /></PlanDetailProvider>));
    await flush();
    await act(async () => {
      ([...container.querySelectorAll("button")].find((button) => button.textContent === "run draft checks") as HTMLButtonElement).click();
    });
    await flush();

    expect(container.querySelector("[data-checked-sql]")?.getAttribute("data-checked-sql")).toBe("select 1;");
  });

  it("ignores a late draft check response after changing the create-plan route", async () => {
    const sheetName = "projects/foo/sheets/-1";
    const content = new TextEncoder().encode("select 1;");
    mocks.localSheets.set(sheetName, { name: sheetName, content, contentSize: 0n });
    const page = buildPageState();
    if (page.plan.specs[0].config.case === "changeDatabaseConfig") {
      page.plan.specs[0].config.value.sheet = sheetName;
    }
    const render = () => root.render(<PlanDetailProvider value={page}><PlanDetailChangesBranch selectedSpecId="spec-1" onSelectedSpecIdChange={vi.fn()} /></PlanDetailProvider>);
    act(render);
    await flush();
    const completeOriginalChecks = mocks.completeDraftChecks!;
    page.pageKey = "foo/create/new-draft";
    act(render);
    await flush();

    await act(async () => completeOriginalChecks(content, [{ target: "check-run-from-old-page", advices: [] } as unknown as CheckReleaseResponse_CheckResult]));
    await flush();

    expect(container.textContent).not.toContain("check-run-from-old-page");
    expect(container.querySelector("[data-checked-sql]")?.getAttribute("data-checked-sql")).toBe("");
  });

  it("hides stale draft check runs after the create-plan statement changes", async () => {
    const sheetName = "projects/foo/sheets/-1";
    mocks.localSheets.set(sheetName, {
      name: sheetName,
      content: new TextEncoder().encode("select 1;"),
      contentSize: 0n,
    });
    const page = buildPageState();
    page.plan.specs = [
      {
        id: "spec-1",
        config: {
          case: "changeDatabaseConfig",
          value: {
            sheet: sheetName,
            targets: [],
          },
        },
      },
    ] as unknown as PlanDetailPageState["plan"]["specs"];

    const render = () => {
      root.render(
        <PlanDetailProvider value={page}>
          <PlanDetailChangesBranch
            selectedSpecId="spec-1"
            onSelectedSpecIdChange={vi.fn()}
          />
        </PlanDetailProvider>
      );
    };

    act(render);
    await flush();

    await act(async () => {
      (
        [...container.querySelectorAll("button")].find(
          (button) => button.textContent === "run draft checks"
        ) as HTMLButtonElement
      ).click();
    });
    await flush();

    expect(container.textContent).toContain("spec-1:check-run-for-spec-1");

    mocks.localSheets.set(sheetName, {
      name: sheetName,
      content: new TextEncoder().encode("create table t(id int);"),
      contentSize: 0n,
    });
    // A real statement edit goes through setLocalSheetStatement, which bumps the
    // local-sheet version so subscribed consumers re-read the content.
    mocks.localSheetsVersion += 1;

    act(render);
    await flush();

    expect(container.textContent).toContain("spec-1::0");
    expect(container.textContent).not.toContain("check-run-for-spec-1");
  });

  it("hides draft check runs after the create-plan targets change", async () => {
    const sheetName = "projects/foo/sheets/-1";
    mocks.localSheets.set(sheetName, {
      name: sheetName,
      content: new TextEncoder().encode("select 1;"),
      contentSize: 0n,
    });
    const page = buildPageState();
    const specWithTargets = (targets: string[]) =>
      [
        {
          id: "spec-1",
          config: {
            case: "changeDatabaseConfig",
            value: { sheet: sheetName, targets },
          },
        },
      ] as unknown as PlanDetailPageState["plan"]["specs"];
    page.plan.specs = specWithTargets(["instances/i/databases/a"]);

    const render = () => {
      root.render(
        <PlanDetailProvider value={page}>
          <PlanDetailChangesBranch
            selectedSpecId="spec-1"
            onSelectedSpecIdChange={vi.fn()}
          />
        </PlanDetailProvider>
      );
    };

    act(render);
    await flush();
    await act(async () => {
      (
        [...container.querySelectorAll("button")].find(
          (button) => button.textContent === "run draft checks"
        ) as HTMLButtonElement
      ).click();
    });
    await flush();
    expect(container.textContent).toContain("spec-1:check-run-for-spec-1");

    page.plan = {
      ...page.plan,
      specs: specWithTargets(["instances/i/databases/b"]),
    } as PlanDetailPageState["plan"];
    act(render);
    await flush();

    expect(container.textContent).not.toContain("check-run-for-spec-1");
  });

  it("keeps draft check runs when the statement is reverted to the checked text", async () => {
    const sheetName = "projects/foo/sheets/-1";
    mocks.localSheets.set(sheetName, {
      name: sheetName,
      content: new TextEncoder().encode("select 1;"),
      contentSize: 0n,
    });
    const page = buildPageState();
    page.plan.specs = [
      {
        id: "spec-1",
        config: {
          case: "changeDatabaseConfig",
          value: {
            sheet: sheetName,
            targets: [],
          },
        },
      },
    ] as unknown as PlanDetailPageState["plan"]["specs"];

    const render = () => {
      root.render(
        <PlanDetailProvider value={page}>
          <PlanDetailChangesBranch
            selectedSpecId="spec-1"
            onSelectedSpecIdChange={vi.fn()}
          />
        </PlanDetailProvider>
      );
    };

    act(render);
    await flush();

    await act(async () => {
      (
        [...container.querySelectorAll("button")].find(
          (button) => button.textContent === "run draft checks"
        ) as HTMLButtonElement
      ).click();
    });
    await flush();

    expect(container.textContent).toContain("spec-1:check-run-for-spec-1");

    // Reverting to the same text mints a fresh Uint8Array (new reference) with
    // identical bytes; the prior checks are still valid, so they must stay.
    mocks.localSheets.set(sheetName, {
      name: sheetName,
      content: new TextEncoder().encode("select 1;"),
      contentSize: 0n,
    });

    act(render);
    await flush();

    expect(container.textContent).toContain("spec-1:check-run-for-spec-1");
  });

  it("refreshes the statement section after changing create-plan options", async () => {
    mocks.getPlanOptionVisibility.mockReturnValue({
      isolationLevels: [],
      shouldShow: true,
      showGhost: false,
      showInstanceRole: false,
      showIsolationLevel: false,
      showPreBackup: false,
      showTransactionMode: true,
    });
    const page = buildPageState();
    page.plan.specs = [
      {
        id: "spec-1",
        config: {
          case: "changeDatabaseConfig",
          value: {
            sheet: "projects/foo/sheets/-1",
            targets: [DB_WIDGETS],
          },
        },
      },
    ] as unknown as PlanDetailPageState["plan"]["specs"];

    act(() => {
      root.render(
        <PlanDetailProvider value={page}>
          <PlanDetailChangesBranch
            selectedSpecId="spec-1"
            onSelectedSpecIdChange={vi.fn()}
          />
        </PlanDetailProvider>
      );
    });
    await flush();

    expect(container.textContent).toContain("spec-1::0");

    await act(async () => {
      (
        [...container.querySelectorAll("button")].find(
          (button) => button.textContent === "switch-on"
        ) as HTMLButtonElement | undefined
      )?.click();
    });
    await flush();

    expect(container.textContent).toContain("spec-1::1");
  });

  it("clears the selected role with the default role option", async () => {
    mocks.getPlanOptionVisibility.mockReturnValue({
      isolationLevels: [],
      shouldShow: true,
      showGhost: false,
      showInstanceRole: true,
      showIsolationLevel: false,
      showPreBackup: false,
      showTransactionMode: false,
    });
    mocks.instanceRoleServiceClientConnect.listInstanceRoles.mockResolvedValue({
      roles: [{ roleName: "bbsample" }],
    });
    const sheetName = "projects/foo/sheets/-1";
    const statement =
      "/* === Bytebase Role Setter. DO NOT EDIT. === */\nSET ROLE bbsample;\nSELECT 1;";
    mocks.localSheets.set(sheetName, {
      name: sheetName,
      content: new TextEncoder().encode(statement),
      contentSize: 0n,
    });
    const page = buildPageState();
    page.plan.specs = [
      {
        id: "spec-1",
        config: {
          case: "changeDatabaseConfig",
          value: {
            sheet: sheetName,
            targets: [DB_WIDGETS],
          },
        },
      },
    ] as unknown as PlanDetailPageState["plan"]["specs"];

    act(() => {
      root.render(
        <PlanDetailProvider value={page}>
          <PlanDetailChangesBranch
            selectedSpecId="spec-1"
            onSelectedSpecIdChange={vi.fn()}
          />
        </PlanDetailProvider>
      );
    });
    await flush();

    expect(container.textContent).toContain("instance.default-role");
    expect(container.textContent).toContain("bbsample");

    await act(async () => {
      (
        [...container.querySelectorAll("button")].find(
          (button) => button.textContent === "instance.default-role"
        ) as HTMLButtonElement | undefined
      )?.click();
    });
    await flush();

    expect(container.textContent).toContain("spec-1::1");
    expect(
      new TextDecoder().decode(mocks.localSheets.get(sheetName)?.content)
    ).toBe("SELECT 1;");
  });
});
