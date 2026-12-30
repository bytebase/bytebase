import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { orgPolicyServiceClientConnect } from "@/api";
import { RequestQueryButton } from "@/modules/sql-editor/components/RequestQueryButton";
import { RequestUnmaskButton } from "@/modules/sql-editor/components/RequestUnmaskButton";
import { useAppStore } from "@/stores/app";
import type { SQLEditorQueryParams } from "@/types";
import { ActuatorInfoSchema } from "@/types/proto-es/v1/actuator_service_pb";
import {
  Engine,
  ExportDestination,
  ExportFormat,
} from "@/types/proto-es/v1/common_pb";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import {
  PolicySchema,
  PolicyType,
  QueryDataPolicySchema,
} from "@/types/proto-es/v1/org_policy_service_pb";
import {
  QueryResult_MaskingRefusal_Reason,
  QueryResult_QueryPlanSchema,
  QueryResult_PostgresErrorSchema,
  QueryResultSchema,
  QueryRowSchema,
  RowValueSchema,
} from "@/types/proto-es/v1/sql_service_pb";
import { hasProjectPermissionV2 } from "@/utils/iam/permission";
import { extractDatabaseResourceName } from "@/utils/v1/database";
import { ResultView } from "./ResultView";

const {
  exportData,
  exportAccess,
  exportDestination,
  exportRequest,
  executionAgent,
  useExportGrantBypass,
  accessGrants,
} = vi.hoisted(() => ({
  exportData: vi.fn(),
  exportAccess: { databasesWithExport: [] as string[] },
  exportDestination: {
    destinations: [] as number[],
    sharepointUrl: undefined as string | undefined,
  },
  exportRequest: {
    destination: 1,
    resolve: (_outcome: unknown) => {},
    reject: (_reason: unknown) => {},
    controller: new AbortController(),
  },
  executionAgent: {
    handoff: vi.fn(),
    setup: { tabMode: "SAVED_QUERY" },
  },
  useExportGrantBypass: vi.fn(),
  accessGrants: { available: true as boolean | undefined },
}));

vi.mock("react-i18next", () => ({
  initReactI18next: {
    init: vi.fn(),
    type: "3rdParty",
  },
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("@/components/DataExportButton", () => ({
  DataExportButton: () => null,
}));

vi.mock("@/modules/sql-editor/components/RequestExportButton", () => ({
  RequestExportButton: ({ targets }: { targets: string[] }) => (
    <div data-testid="request-export">{targets.join(",")}</div>
  ),
}));

vi.mock("@/modules/sql-editor/components/RequestQueryButton", () => ({
  RequestQueryButton: vi.fn(() => null),
}));

vi.mock("@/modules/sql-editor/components/RequestUnmaskButton", () => ({
  RequestUnmaskButton: vi.fn(() => null),
}));

vi.mock("@/modules/sql-editor/hooks/useAccessGrantsAvailable", () => ({
  useAccessGrantsAvailable: () => accessGrants.available,
}));

vi.mock("@/modules/sql-editor/components/useExportGrantBypass", () => ({
  useExportGrantBypass,
}));

vi.mock("@/modules/sql-editor/components/useExportDestination", () => ({
  useExportDestination: () => exportDestination,
}));

vi.mock("@/modules/sql-editor/hooks/useSQLEditorState", () => ({
  useSQLEditorDatabasesWithExport: (databases: Database[]) =>
    new Set(
      databases
        .map((database) => database.name)
        .filter((name) => exportAccess.databasesWithExport.includes(name))
    ),
  useSQLEditorQueryDataPolicy: () => undefined,
}));

vi.mock("@/modules/sql-editor/model/agentHandoff", () => ({
  handoffSqlEditorExecution: executionAgent.handoff,
}));

vi.mock("@/modules/sql-editor/store", () => ({
  useSQLEditorStore: { getState: () => ({ resultPanelMaximized: false }) },
}));

vi.mock("monaco-editor", () => ({ Selection: vi.fn() }));
vi.mock("@/components/monaco/utils", () => ({ positionWithOffset: vi.fn() }));

vi.mock("@/modules/sql-editor/store/editor", () => ({
  useSQLEditorEditorState: (
    selector: (state: { project: string }) => unknown
  ) => selector({ project: "projects/prod" }),
  useSQLEditorEditorStore: {},
}));

vi.mock("@/modules/sql-editor/store/tab", () => ({
  getSQLEditorTabsState: () => ({
    currentTabId: "",
    tabsById: new Map(),
  }),
  useSQLEditorTabState: (
    selector: (state: {
      currentTabId: string;
      tabsById: Map<string, { mode: string }>;
    }) => unknown
  ) =>
    selector({
      currentTabId: "tab",
      tabsById: new Map([["tab", { mode: executionAgent.setup.tabMode }]]),
    }),
  useSQLEditorTabsStore: {},
}));

vi.mock("@/utils/iam/permission", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/utils/iam/permission")>()),
  hasProjectPermissionV2: vi.fn(() => false),
}));

vi.mock("@/utils/v1/database", () => ({
  extractDatabaseResourceName: vi.fn(() => ({ databaseName: "main" })),
  getDatabaseProject: () => "projects/prod",
  getInstanceResource: () => ({ engine: Engine.POSTGRES }),
}));

vi.mock("./EmptyView", () => ({
  EmptyView: () => <div data-testid="empty-view" />,
}));

vi.mock("./SingleResultView", () => ({
  SingleResultView: ({
    execution,
    exportGrantError,
    onExport,
    requestExportSlot,
    showExport,
  }: {
    execution?: unknown;
    exportGrantError?: React.ReactNode;
    onExport: (request: unknown) => void;
    requestExportSlot?: React.ReactNode;
    showExport: boolean;
  }) => (
    <>
      {exportGrantError}
      {execution && <button type="button">Analyze with Agent</button>}
      {showExport ? (
        <button
          type="button"
          onClick={() =>
            onExport({
              options: {
                format: ExportFormat.CSV,
                limit: 100,
                password: "",
                destination: exportRequest.destination,
              },
              resolve: exportRequest.resolve,
              reject: exportRequest.reject,
              signal: exportRequest.controller.signal,
              statement: "SELECT * FROM c",
            })
          }
        >
          export
        </button>
      ) : (
        requestExportSlot
      )}
    </>
  ),
}));

const executeParams: SQLEditorQueryParams = {
  connection: {
    database: "instances/prod/databases/main",
    instance: "instances/prod",
  },
  engine: Engine.POSTGRES,
  explain: false,
  selection: null,
  statement: "select secret from customer",
};

const database = {
  effectiveEnvironment: "environments/prod",
  name: "instances/prod/databases/main",
  project: "projects/prod",
} as Database;

const failedStatement = (name: string) =>
  create(QueryResultSchema, {
    statement: `SELECT * FROM ${name} LIMIT 100`,
    error: `Failed ${name}`,
    detailedError: {
      case: "postgresError",
      value: create(QueryResult_PostgresErrorSchema, {
        hint: `Hint for ${name}`,
      }),
    },
  });

const DIAGNOSE = "sql-editor.agent.diagnose-error";

const grantLookup = ({ grantName = "", unmatchedDatabases = [] as string[] }) =>
  useExportGrantBypass.mockReturnValue({
    loading: false,
    failedDatabases: [],
    matchedDatabases: [],
    unmatchedDatabases,
    retry: vi.fn(),
    grantName,
    tooltip: undefined,
  });

describe("ResultView", () => {
  afterEach(() => vi.restoreAllMocks());
  beforeEach(() => {
    vi.mocked(RequestQueryButton).mockReset();
    vi.mocked(RequestUnmaskButton).mockReset();
    accessGrants.available = true;
    vi.mocked(hasProjectPermissionV2).mockReset();
    vi.mocked(extractDatabaseResourceName).mockReset();
    vi.spyOn(orgPolicyServiceClientConnect, "getPolicy").mockImplementation(
      () => new Promise(() => {})
    );
    useAppStore.setState(useAppStore.getInitialState(), true);
    useAppStore.setState({
      serverInfo: create(ActuatorInfoSchema, {
        workspace: "workspaces/demo",
        aiEnabled: true,
      }),
      policyMapByName: {
        "workspaces/demo/policies/data_query": create(PolicySchema, {
          name: "workspaces/demo/policies/data_query",
        }),
        "environments/prod/policies/data_query": create(PolicySchema, {
          name: "environments/prod/policies/data_query",
        }),
      },
      exportData,
      getOrFetchDatabaseMetadata: vi.fn(),
      notify: vi.fn(),
      syncDatabase: vi.fn(),
    });
    exportData.mockReset();
    exportData.mockResolvedValue({ content: new Uint8Array(), uri: "" });
    exportAccess.databasesWithExport = [];
    exportDestination.destinations = [
      ExportDestination.SHAREPOINT,
      ExportDestination.DOWNLOAD,
    ];
    exportDestination.sharepointUrl =
      "https://contoso.sharepoint.com/sites/x/Exports";
    exportRequest.destination = ExportDestination.DOWNLOAD;
    exportRequest.resolve = vi.fn();
    exportRequest.reject = vi.fn();
    exportRequest.controller = new AbortController();
    grantLookup({});
    executionAgent.handoff.mockReset();
    executionAgent.handoff.mockReturnValue(true);
    executionAgent.setup.tabMode = "SAVED_QUERY";
  });

  test("blocks analytics recording for query results", () => {
    const { container } = render(
      <ResultView executeParams={executeParams} database={database} />
    );

    expect(container.firstElementChild).toHaveClass("ph-no-capture");
  });

  test("diagnoses the selected failure with its real index and submitted SQL", () => {
    const first = failedStatement("first_example");
    const second = failedStatement("second_example");
    const params = {
      ...executeParams,
      statement:
        "SET statement_timeout = '1s'; SELECT * FROM first_example; SELECT * FROM second_example LIMIT 100",
    };
    const execution = { id: "execution", beginTimestampMS: 123 };
    render(
      <ResultView
        executeParams={params}
        database={database}
        resultSet={{
          error: "",
          results: [
            create(QueryResultSchema, {
              statement: "SET statement_timeout = '1s'",
            }),
            first,
            second,
          ],
        }}
        execution={execution}
      />
    );
    fireEvent.click(screen.getByRole("tab", { name: "common.query #2" }));

    const alert = screen.getByRole("alert");
    expect(alert).toHaveTextContent(second.error);
    expect(alert).toHaveTextContent("Hint for second_example");
    expect(alert).not.toHaveTextContent("Hint for first_example");
    const diagnose = screen.getByRole("button", { name: DIAGNOSE });
    expect(diagnose.closest('[data-slot="alert-footer"]')).toBeTruthy();
    expect(alert).toContainElement(diagnose);

    fireEvent.click(diagnose);

    expect(executionAgent.handoff).toHaveBeenCalledExactlyOnceWith(
      {
        kind: "query-error",
        database,
        params,
        execution,
        result: second,
        resultIndex: 2,
        resultCount: 3,
      },
      "sql-editor.agent.error-prompt"
    );
  });

  test("uses index zero and count one for a single failed statement", () => {
    const result = failedStatement("example");
    render(
      <ResultView
        executeParams={executeParams}
        database={database}
        execution={{ id: "execution" }}
        resultSet={{ error: "", results: [result] }}
      />
    );
    fireEvent.click(screen.getByRole("button", { name: DIAGNOSE }));
    expect(executionAgent.handoff).toHaveBeenCalledWith(
      expect.objectContaining({ resultIndex: 0, resultCount: 1 }),
      "sql-editor.agent.error-prompt"
    );
  });

  test.each([
    "missing execution",
    "protected copying",
    "Admin",
    "Data Explorer",
    "AI disabled",
    "AI unavailable",
  ])("does not offer diagnosis with %s", (reason) => {
    if (reason === "protected copying") {
      useAppStore.setState((state) => ({
        policyMapByName: {
          ...state.policyMapByName,
          "environments/prod/policies/data_query": create(PolicySchema, {
            name: "environments/prod/policies/data_query",
            type: PolicyType.DATA_QUERY,
            policy: {
              case: "queryDataPolicy",
              value: create(QueryDataPolicySchema, { disableCopyData: true }),
            },
          }),
        },
      }));
    }
    if (reason === "AI disabled") {
      useAppStore.setState({
        serverInfo: create(ActuatorInfoSchema, { aiEnabled: false }),
      });
    }
    if (reason === "AI unavailable") {
      useAppStore.setState({ serverInfo: undefined });
    }
    executionAgent.setup.tabMode = reason === "Admin" ? "ADMIN" : "SAVED_QUERY";
    render(
      <ResultView
        executeParams={executeParams}
        database={database}
        execution={
          reason === "missing execution" ? undefined : { id: "execution" }
        }
        presentation={reason === "Data Explorer" ? "DATA_EXPLORER" : "STANDARD"}
        resultSet={{ error: "", results: [failedStatement("example")] }}
      />
    );
    expect(screen.getByRole("alert")).toHaveTextContent("Failed example");
    expect(screen.queryByRole("button", { name: DIAGNOSE })).toBeNull();
    expect(executionAgent.handoff).not.toHaveBeenCalled();
  });

  test("public AI readiness offers diagnosis without fetching the administrative AI setting", () => {
    const fetchSetting = vi
      .spyOn(useAppStore.getState(), "getOrFetchSettingByName")
      .mockRejectedValue(new ConnectError("Forbidden", Code.PermissionDenied));
    const getSetting = vi.spyOn(useAppStore.getState(), "getSettingByName");
    render(
      <ResultView
        executeParams={executeParams}
        database={database}
        execution={{ id: "execution" }}
        resultSet={{ error: "", results: [failedStatement("example")] }}
      />
    );
    expect(screen.getByRole("button", { name: DIAGNOSE })).toBeInTheDocument();
    expect(getSetting).not.toHaveBeenCalled();
    expect(fetchSetting).not.toHaveBeenCalled();
  });

  test.each(["workspaces/demo", "environments/prod"])(
    "unknown and pending %s policy hides both execution actions until confirmed absent",
    (parent) => {
      const key = `${parent}/policies/data_query`;
      const props = { executeParams, database, execution: { id: "execution" } };
      useAppStore.setState((state) => {
        const { [key]: _, ...policyMapByName } = state.policyMapByName;
        return { policyMapByName };
      });
      const { rerender } = render(
        <ResultView
          {...props}
          resultSet={{
            error: "",
            results: [failedStatement("example")],
          }}
        />
      );
      expect(screen.queryByRole("button", { name: DIAGNOSE })).toBeNull();
      rerender(
        <ResultView
          {...props}
          resultSet={{
            error: "",
            results: [create(QueryResultSchema, { statement: "SELECT 1" })],
          }}
        />
      );
      expect(
        screen.queryByRole("button", { name: "Analyze with Agent" })
      ).toBeNull();
      act(() =>
        useAppStore.setState((state) => ({
          policyMapByName: {
            ...state.policyMapByName,
            [key]: create(PolicySchema, { name: key }),
          },
          policyRequests: { [key]: Promise.resolve(undefined) },
        }))
      );
      rerender(
        <ResultView
          {...props}
          resultSet={{
            error: "",
            results: [create(QueryResultSchema, { statement: "SELECT 1" })],
          }}
        />
      );
      expect(
        screen.queryByRole("button", { name: "Analyze with Agent" })
      ).toBeNull();
      act(() => useAppStore.setState({ policyRequests: {} }));
      rerender(
        <ResultView
          {...props}
          resultSet={{
            error: "",
            results: [create(QueryResultSchema, { statement: "SELECT 1" })],
          }}
        />
      );
      expect(
        screen.getByRole("button", { name: "Analyze with Agent" })
      ).toBeInTheDocument();
    }
  );

  test("a forbidden environment policy read leaves execution help unavailable", async () => {
    const getPolicy = vi
      .spyOn(orgPolicyServiceClientConnect, "getPolicy")
      .mockRejectedValueOnce(
        new ConnectError("Forbidden", Code.PermissionDenied)
      );
    useAppStore.setState((state) => ({
      policyMapByName: {
        "workspaces/demo/policies/data_query":
          state.policyMapByName["workspaces/demo/policies/data_query"],
      },
    }));
    render(
      <ResultView
        executeParams={executeParams}
        database={database}
        execution={{ id: "execution" }}
        resultSet={{ error: "", results: [failedStatement("example")] }}
      />
    );
    await waitFor(() => expect(getPolicy).toHaveBeenCalled());
    await waitFor(() =>
      expect(useAppStore.getState().policyRequests).toEqual({})
    );
    expect(screen.queryByRole("button", { name: DIAGNOSE })).toBeNull();
    expect(executionAgent.handoff).not.toHaveBeenCalled();
    getPolicy.mockRestore();
  });

  test.each([Code.PermissionDenied, Code.Unavailable])(
    "failed %s environment revalidation keeps cached execution help closed until recovery",
    async (code) => {
      const find = {
        parentPath: "environments/prod",
        policyType: PolicyType.DATA_QUERY,
        refresh: true,
      };
      const cached = useAppStore.getState().getPolicyByParentAndType(find);
      render(
        <ResultView
          executeParams={executeParams}
          database={database}
          execution={{ id: "execution" }}
          resultSet={{ error: "", results: [failedStatement("example")] }}
        />
      );
      expect(
        screen.getByRole("button", { name: DIAGNOSE })
      ).toBeInTheDocument();

      let rejectPolicy!: (error: Error) => void;
      vi.mocked(orgPolicyServiceClientConnect.getPolicy).mockReturnValueOnce(
        new Promise((_, reject) => {
          rejectPolicy = reject;
        })
      );
      let request!: Promise<unknown>;
      act(() => {
        request = useAppStore.getState().getOrFetchPolicyByParentAndType(find);
      });
      expect(screen.queryByRole("button", { name: DIAGNOSE })).toBeNull();
      await act(async () => {
        rejectPolicy(new ConnectError("Read failed", code));
        await request;
      });
      expect(useAppStore.getState().getPolicyByParentAndType(find)).toBe(
        cached
      );
      expect(screen.queryByRole("button", { name: DIAGNOSE })).toBeNull();
      expect(executionAgent.handoff).not.toHaveBeenCalled();

      vi.mocked(orgPolicyServiceClientConnect.getPolicy).mockRejectedValueOnce(
        new ConnectError("Absent", Code.NotFound)
      );
      await act(async () => {
        await useAppStore.getState().getOrFetchPolicyByParentAndType(find);
      });
      expect(
        screen.getByRole("button", { name: DIAGNOSE })
      ).toBeInTheDocument();
    }
  );

  test("groups the access request with Show in editor in one alert", () => {
    vi.mocked(RequestQueryButton).mockReturnValue(
      <button type="button">Request access</button>
    );
    const denied = create(QueryResultSchema, {
      statement: executeParams.statement,
      error: "Access denied",
      detailedError: {
        case: "permissionDenied",
        value: {
          requiredPermissions: ["bb.sql.select"],
          resources: [database.name],
        },
      },
    });
    render(
      <ResultView
        executeParams={executeParams}
        database={database}
        resultSet={{ error: "", results: [denied] }}
      />
    );
    const alert = screen.getByRole("alert");
    const row = alert.querySelector('[data-slot="alert-actions"]');
    expect(row).toContainElement(
      screen.getByRole("button", { name: "Request access" })
    );
    expect(row).toContainElement(
      screen.getByRole("button", { name: "sql-editor.show-in-editor" })
    );
    expect(vi.mocked(RequestQueryButton).mock.calls[0][0]).toMatchObject({
      size: "sm",
      statement: executeParams.statement,
      permissionDeniedDetail: denied.detailedError.value,
    });
  });

  const CONTACT_ADMIN = "sql-editor.masking-refusal.contact-admin";
  const RUN_BY_ITSELF = "sql-editor.masking-refusal.run-by-itself";
  const refusedStatement = (databases = [database.name]) =>
    create(QueryResultSchema, {
      statement: "SELECT id FROM users WHERE ssn = 'x'",
      error: "Using sensitive columns in query conditions is not allowed",
      detailedError: {
        case: "maskingRefusal",
        value: {
          reason: QueryResult_MaskingRefusal_Reason.MASKED_CONDITION,
          objects: ["main.public.users.ssn"],
          databases,
        },
      },
    });

  test("offers an unmask request for a statement masking refused", () => {
    vi.mocked(RequestUnmaskButton).mockReturnValue(
      <button type="button">Request unmask</button>
    );
    const refused = refusedStatement();
    const params = {
      ...executeParams,
      statement: `${refused.statement}; DELETE FROM users`,
      connection: { ...executeParams.connection, schema: "public" },
    };
    const { rerender } = render(
      <ResultView
        executeParams={params}
        database={database}
        resultSet={{ error: "", results: [refused] }}
      />
    );
    expect(
      screen.getByRole("alert").querySelector('[data-slot="alert-actions"]')
    ).toContainElement(screen.getByRole("button", { name: "Request unmask" }));
    expect(vi.mocked(RequestUnmaskButton).mock.lastCall?.[0]).toEqual({
      statement: refused.statement,
      schema: "public",
      container: "",
      refusal: refused.detailedError.value,
    });
    expect(screen.queryByText(CONTACT_ADMIN)).toBeNull();
    expect(screen.queryByText(RUN_BY_ITSELF)).toBeNull();

    rerender(
      <ResultView
        executeParams={params}
        database={database}
        resultSet={{
          error: "",
          results: [
            refused,
            create(QueryResultSchema, { statement: "SELECT 1" }),
          ],
        }}
      />
    );
    expect(vi.mocked(RequestUnmaskButton).mock.lastCall?.[0].statement).toBe(
      refused.statement
    );
  });

  test.each([
    [false, 1],
    [undefined, 0],
  ])(
    "points to an admin instead where access grants are available: %s",
    (available, hints) => {
      accessGrants.available = available;
      render(
        <ResultView
          executeParams={executeParams}
          database={database}
          resultSet={{ error: "", results: [refusedStatement()] }}
        />
      );
      expect(RequestUnmaskButton).not.toHaveBeenCalled();
      expect(screen.queryAllByText(CONTACT_ADMIN)).toHaveLength(hints);
    }
  );

  test.each([
    [true, RUN_BY_ITSELF],
    [false, CONTACT_ADMIN],
    [undefined, undefined],
  ])(
    "offers no request no grant can cover, where access grants are available: %s",
    (available, hint) => {
      accessGrants.available = available;
      render(
        <ResultView
          executeParams={executeParams}
          database={database}
          resultSet={{ error: "", results: [refusedStatement([])] }}
        />
      );
      expect(RequestUnmaskButton).not.toHaveBeenCalled();
      expect(
        [RUN_BY_ITSELF, CONTACT_ADMIN].filter((text) => screen.queryByText(text))
      ).toEqual(hint ? [hint] : []);
    }
  );

  function renderMissingDatabase(canSync: boolean) {
    vi.mocked(hasProjectPermissionV2).mockReturnValue(canSync);
    vi.mocked(extractDatabaseResourceName).mockReturnValue({
      database: database.name,
      databaseName: "main",
      instance: "instances/prod",
      instanceName: "prod",
    });
    render(
      <ResultView
        executeParams={executeParams}
        database={database}
        resultSet={{ error: "resource not found", results: [] }}
      />
    );
  }

  test("keeps sync in the missing database alert and only syncs on request", async () => {
    renderMissingDatabase(true);
    const { syncDatabase, getOrFetchDatabaseMetadata } = useAppStore.getState();
    const sync = screen.getByRole("button", { name: "database.sync-database" });
    const row = screen
      .getByRole("alert")
      .querySelector('[data-slot="alert-actions"]');
    expect(row).toContainElement(sync);
    expect(sync).toHaveClass("min-h-7", "whitespace-normal", "wrap-anywhere");
    expect(syncDatabase).not.toHaveBeenCalled();
    fireEvent.click(sync);
    await waitFor(() =>
      expect(getOrFetchDatabaseMetadata).toHaveBeenCalledWith({
        database: database.name,
        skipCache: true,
      })
    );
    expect(syncDatabase).toHaveBeenCalledWith(database.name);
  });

  test("leaves no visible recovery row without sync permission", () => {
    renderMissingDatabase(false);
    expect(screen.queryByRole("button")).toBeNull();
    const row = screen
      .getByRole("alert")
      .querySelector('[data-slot="alert-actions"]');
    expect(row).toBeEmptyDOMElement();
    expect(row).toHaveClass("empty:hidden");
  });

  test("does not offer diagnosis for permission denials or errors with no result", () => {
    const denied = create(QueryResultSchema, {
      error: "Access denied",
      detailedError: { case: "permissionDenied", value: {} },
    });
    const props = { executeParams, database, execution: { id: "execution" } };
    const { rerender } = render(
      <ResultView {...props} resultSet={{ error: "", results: [denied] }} />
    );
    expect(screen.queryByRole("button", { name: DIAGNOSE })).toBeNull();
    rerender(
      <ResultView
        {...props}
        resultSet={{ error: "Connection unavailable", results: [] }}
      />
    );
    expect(screen.queryByRole("button", { name: DIAGNOSE })).toBeNull();
    expect(executionAgent.handoff).not.toHaveBeenCalled();
  });

  test("includes the selected CosmosDB container in export requests", async () => {
    exportAccess.databasesWithExport = [database.name];
    render(
      <ResultView
        executeParams={{
          ...executeParams,
          engine: Engine.COSMOSDB,
          connection: {
            ...executeParams.connection,
            table: "customers",
          },
        }}
        database={database}
        resultSet={{
          error: "",
          results: [
            create(QueryResultSchema, {
              statement: "SELECT * FROM c",
            }),
          ],
        }}
      />
    );

    fireEvent.click(screen.getByRole("button", { name: "export" }));

    await waitFor(() => {
      expect(exportData).toHaveBeenCalledWith(
        expect.objectContaining({ container: "customers" }),
        exportRequest.controller.signal
      );
    });
  });

  const queryResult = {
    error: "",
    results: [create(QueryResultSchema, { statement: "SELECT 1" })],
  };

  test.each([1, 2])("keeps one retryable export error outside the controls for %i result sets", (count) => {
    const retry = vi.fn();
    useExportGrantBypass.mockReturnValue({
      loading: false, failedDatabases: [database.name], matchedDatabases: [],
      unmatchedDatabases: [database.name], grantName: "", retry,
    });
    render(<ResultView executeParams={executeParams} database={database}
      resultSet={{ error: "", results: Array.from({ length: count }, () => queryResult.results[0]) }} />);
    const notice = screen.getByRole("alert");
    expect(notice).toHaveClass("bg-error/10", "border-error/40");
    expect(notice.closest('[role="tablist"], .result-toolbar')).toBeNull();
    expect(notice.parentElement).toHaveClass("mb-2", "shrink-0");
    if (count === 2) {
      const panel = screen.getByRole("tabpanel");
      const header = notice.parentElement?.previousElementSibling;
      expect(header?.contains(screen.getByRole("tablist"))).toBe(true);
      expect(panel.previousElementSibling).toBe(notice.parentElement);
      expect(notice.parentElement).toHaveClass("mt-2");
      expect(panel.parentElement).not.toHaveClass("overflow-hidden");
      expect(panel).toHaveClass("mt-0");
      expect(panel).not.toHaveClass("overflow-hidden");
    } else {
      expect(notice.parentElement).not.toHaveClass("mt-2");
    }
    expect(screen.queryByTestId("request-export")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "sql-editor.export-grant-lookup-retry" }));
    expect(retry).toHaveBeenCalledOnce();
  });

  test("bb.sql.export offers Export without looking up a grant", () => {
    exportAccess.databasesWithExport = [database.name];
    render(
      <ResultView
        executeParams={executeParams}
        database={database}
        resultSet={queryResult}
      />
    );

    expect(screen.getByRole("button", { name: "export" })).toBeInTheDocument();
    expect(screen.queryByTestId("request-export")).not.toBeInTheDocument();
    expect(useExportGrantBypass).toHaveBeenLastCalledWith(
      expect.objectContaining({ enabled: false })
    );
  });

  test("a matching export grant offers Export without bb.sql.export", () => {
    grantLookup({ grantName: "projects/prod/accessGrants/g" });
    render(
      <ResultView
        executeParams={executeParams}
        database={database}
        resultSet={queryResult}
      />
    );

    expect(screen.getByRole("button", { name: "export" })).toBeInTheDocument();
    expect(useExportGrantBypass).toHaveBeenLastCalledWith(
      expect.objectContaining({ enabled: true, project: "projects/prod" })
    );
  });

  test("without bb.sql.export or a grant, offers Request export", () => {
    grantLookup({ unmatchedDatabases: [database.name] });
    render(
      <ResultView
        executeParams={executeParams}
        database={database}
        resultSet={queryResult}
      />
    );

    expect(
      screen.queryByRole("button", { name: "export" })
    ).not.toBeInTheDocument();
    expect(screen.getByTestId("request-export")).toHaveTextContent(
      database.name
    );
  });

  test("bb.sql.export scoped to one database offers Export there and Request export elsewhere", () => {
    const other = {
      ...database,
      name: "instances/prod/databases/other",
    } as Database;
    exportAccess.databasesWithExport = [database.name];
    grantLookup({ unmatchedDatabases: [other.name] });

    const { unmount } = render(
      <ResultView
        executeParams={executeParams}
        database={database}
        resultSet={queryResult}
      />
    );
    expect(screen.getByRole("button", { name: "export" })).toBeInTheDocument();
    expect(screen.queryByTestId("request-export")).not.toBeInTheDocument();
    unmount();

    render(
      <ResultView
        executeParams={executeParams}
        database={other}
        resultSet={queryResult}
      />
    );
    expect(
      screen.queryByRole("button", { name: "export" })
    ).not.toBeInTheDocument();
    expect(screen.getByTestId("request-export")).toHaveTextContent(other.name);
    expect(useExportGrantBypass).toHaveBeenLastCalledWith(
      expect.objectContaining({
        enabled: true,
        targets: [expect.objectContaining({ database: other.name })],
      })
    );
  });

  test("keeps Export but hides Request export when no destination is offered", () => {
    exportDestination.destinations = [];
    exportDestination.sharepointUrl = undefined;
    exportAccess.databasesWithExport = [database.name];
    const { unmount } = render(
      <ResultView
        executeParams={executeParams}
        database={database}
        resultSet={queryResult}
      />
    );
    expect(screen.getByRole("button", { name: "export" })).toBeInTheDocument();
    unmount();

    exportAccess.databasesWithExport = [];
    grantLookup({ unmatchedDatabases: [database.name] });
    render(
      <ResultView
        executeParams={executeParams}
        database={database}
        resultSet={queryResult}
      />
    );
    expect(screen.queryByTestId("request-export")).not.toBeInTheDocument();
  });

  test("offers Export when only SharePoint is offered", () => {
    exportDestination.destinations = [ExportDestination.SHAREPOINT];
    exportAccess.databasesWithExport = [database.name];
    render(
      <ResultView
        executeParams={executeParams}
        database={database}
        resultSet={queryResult}
      />
    );

    expect(screen.getByRole("button", { name: "export" })).toBeInTheDocument();
  });

  test("resolves a SharePoint export with its exported folder", async () => {
    exportAccess.databasesWithExport = [database.name];
    exportRequest.destination = ExportDestination.SHAREPOINT;
    exportData.mockResolvedValue({
      content: new Uint8Array(),
      uri: "https://contoso.sharepoint.com/sites/x/Exports/20261022-main",
    });
    render(
      <ResultView
        executeParams={executeParams}
        database={database}
        resultSet={queryResult}
      />
    );

    fireEvent.click(screen.getByRole("button", { name: "export" }));

    await waitFor(() => {
      expect(exportRequest.resolve).toHaveBeenCalledWith({
        sharepoint: [
          {
            name: database.name,
            database: "main",
            status: "EXPORTED",
            uri: "https://contoso.sharepoint.com/sites/x/Exports/20261022-main",
          },
        ],
      });
    });
    expect(exportData).toHaveBeenCalledWith(
      expect.objectContaining({ destination: ExportDestination.SHAREPOINT }),
      exportRequest.controller.signal
    );
  });

  test("reports a SharePoint export canceled in flight as canceled", async () => {
    exportAccess.databasesWithExport = [database.name];
    exportRequest.destination = ExportDestination.SHAREPOINT;
    exportData.mockImplementation(
      (_request: unknown, signal: AbortSignal) =>
        new Promise((_resolve, reject) => {
          signal.addEventListener("abort", () =>
            reject(new ConnectError("aborted", Code.Canceled))
          );
        })
    );
    render(
      <ResultView
        executeParams={executeParams}
        database={database}
        resultSet={queryResult}
      />
    );

    fireEvent.click(screen.getByRole("button", { name: "export" }));
    exportRequest.controller.abort();

    await waitFor(() => {
      expect(exportRequest.resolve).toHaveBeenCalledWith({
        sharepoint: [
          { name: database.name, database: "main", status: "CANCELED" },
        ],
      });
    });
    expect(exportRequest.reject).not.toHaveBeenCalled();
  });

  test("reports an unconfirmed SharePoint export instead of rejecting", async () => {
    exportAccess.databasesWithExport = [database.name];
    exportRequest.destination = ExportDestination.SHAREPOINT;
    exportData.mockRejectedValue(
      new ConnectError("could not be confirmed", Code.Unavailable)
    );
    render(
      <ResultView
        executeParams={executeParams}
        database={database}
        resultSet={queryResult}
      />
    );

    fireEvent.click(screen.getByRole("button", { name: "export" }));

    await waitFor(() => {
      expect(exportRequest.resolve).toHaveBeenCalledWith({
        sharepoint: [
          {
            name: database.name,
            database: "main",
            status: "UNCONFIRMED",
            failure: { message: "could not be confirmed" },
          },
        ],
      });
    });
    expect(exportRequest.reject).not.toHaveBeenCalled();
  });

  /** A PostgreSQL plan result whose root costs `totalCost`. */
  const planResult = (totalCost: number) =>
    create(QueryResultSchema, {
      statement: "SELECT 1",
      columnNames: ["QUERY PLAN"],
      queryPlan: create(QueryResult_QueryPlanSchema, {}),
      rows: [
        create(QueryRowSchema, {
          values: [
            create(RowValueSchema, {
              kind: {
                case: "stringValue",
                value: JSON.stringify([
                  {
                    Plan: { "Node Type": "Seq Scan", "Total Cost": totalCost },
                  },
                ]),
              },
            }),
          ],
        }),
      ],
    });

  const tabs = () => screen.getAllByRole("tab").map((tab) => tab.textContent);

  test("says which of several plans is the one to read", () => {
    render(
      <ResultView
        executeParams={executeParams}
        database={database}
        resultSet={{ error: "", results: [planResult(90), planResult(10)] }}
      />
    );

    expect(tabs()[0]).toContain("90%");
    expect(tabs()[1]).toContain("10%");
  });

  test("leaves the tabs alone when the script's whole cost is unknown", () => {
    render(
      <ResultView
        executeParams={executeParams}
        database={database}
        resultSet={{
          error: "",
          results: [
            planResult(90),
            create(QueryResultSchema, { statement: "SELECT 2" }),
          ],
        }}
      />
    );

    expect(tabs().join()).not.toContain("%");
  });
});
