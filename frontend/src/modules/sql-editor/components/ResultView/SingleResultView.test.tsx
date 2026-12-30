import { create } from "@bufbuild/protobuf";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useEffect, useState } from "react";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { Alert } from "@/components/ui/alert";
import type { SQLEditorQueryParams } from "@/types";
import { Engine } from "@/types/proto-es/v1/common_pb";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import {
  MaskingReasonSchema,
  QueryOption_ExplainFormat,
  QueryResult_QueryPlanSchema,
  QueryResultSchema,
  QueryRowSchema,
  RowValueSchema,
} from "@/types/proto-es/v1/sql_service_pb";
import { SingleResultView } from "./SingleResultView";

const {
  deltaDecorations,
  findMatches,
  monacoEditor,
  revealRangeInCenter,
  translate,
  writeTextToClipboard,
} = vi.hoisted(() => {
  const ranges = [
    {
      startLineNumber: 2,
      startColumn: 6,
      endLineNumber: 2,
      endColumn: 9,
    },
    {
      startLineNumber: 4,
      startColumn: 6,
      endLineNumber: 4,
      endColumn: 9,
    },
  ];
  const findMatches = vi.fn((query: string) =>
    query ? ranges.map((range) => ({ range })) : []
  );
  const deltaDecorations = vi.fn(() => ["match-1", "match-2"]);
  const revealRangeInCenter = vi.fn();
  return {
    deltaDecorations,
    findMatches,
    monacoEditor: {
      getModel: () => ({ deltaDecorations, findMatches }),
      getLayoutInfo: () => ({
        contentLeft: 48,
        contentWidth: 600,
        glyphMarginLeft: 0,
        glyphMarginWidth: 32,
      }),
      getScrollTop: () => 0,
      getTopForLineNumber: (lineNumber: number) => (lineNumber - 1) * 24,
      onDidChangeCursorPosition: vi.fn(() => ({ dispose: vi.fn() })),
      onDidScrollChange: vi.fn(() => ({ dispose: vi.fn() })),
      onMouseMove: vi.fn(() => ({ dispose: vi.fn() })),
      revealRangeInCenter,
    },
    revealRangeInCenter,
    translate: (key: string) => key,
    writeTextToClipboard: vi.fn(),
  };
});

const { explainPermission, tabState, updateCurrentTab } = vi.hoisted(() => ({
  explainPermission: { granted: true },
  tabState: { resultLayout: undefined as string | undefined },
  updateCurrentTab: vi.fn(),
}));

vi.mock("react-i18next", () => ({
  initReactI18next: {
    init: vi.fn(),
    type: "3rdParty",
  },
  useTranslation: () => ({ t: translate }),
}));

vi.mock("@/components/AdvancedSearch", () => ({
  AdvancedSearch: () => <div data-testid="result-search" />,
}));

vi.mock("@/components/DataExportButton", () => ({
  DataExportButton: () => null,
}));

vi.mock("@/components/DatabaseTargetDisplay", () => ({
  DatabaseTargetDisplay: () => null,
}));

vi.mock("@/components/monaco/MonacoEditor", () => ({
  MonacoEditor: ({
    content,
    onReady,
  }: {
    content: string;
    onReady?: (monaco: unknown, editor: unknown) => void;
  }) => {
    useEffect(() => {
      onReady?.({}, monacoEditor);
    }, [onReady]);
    return <pre data-testid="json-editor">{content}</pre>;
  },
}));

const { runQuery, handoffSqlEditorExecution } = vi.hoisted(() => ({
  runQuery: vi.fn(),
  handoffSqlEditorExecution: vi.fn(() => true),
}));

vi.mock("@/hooks/useExecuteSQL", () => ({
  useExecuteSQL: () => ({ runQuery }),
}));

vi.mock("@/modules/sql-editor/model/agentHandoff", () => ({
  handoffSqlEditorExecution,
}));

vi.mock("@/lib/clipboard", () => ({
  writeTextToClipboard,
}));

vi.mock("@/components/ui/dropdown-menu", () => ({
  DropdownMenu: ({ children }: { children: React.ReactNode }) => <>{children}</>,
  DropdownMenuContent: ({ children }: { children: React.ReactNode }) => (
    <>{children}</>
  ),
  DropdownMenuItem: ({
    children,
    onClick,
  }: {
    children: React.ReactNode;
    onClick?: () => void;
  }) => (
    <button type="button" onClick={onClick}>
      {children}
    </button>
  ),
  DropdownMenuTrigger: ({ render }: { render: React.ReactNode }) => render,
}));

vi.mock("@/components/ui/switch", () => ({
  Switch: ({
    checked,
    onCheckedChange,
  }: {
    checked: boolean;
    onCheckedChange: (checked: boolean) => void;
  }) => (
    <input
      type="checkbox"
      checked={checked}
      onChange={(event) => onCheckedChange(event.target.checked)}
    />
  ),
}));

vi.mock("@/components/ui/tooltip", () => ({
  Tooltip: ({ children, render }: { children: React.ReactNode; render?: React.ReactElement }) => render ?? <>{children}</>,
}));

vi.mock("@/modules/sql-editor/hooks/useSQLEditorState", () => ({
  useSQLEditorQueryDataPolicy: () => ({ maximumResultRows: 1000 }),
}));

vi.mock("@/modules/sql-editor/store/editor", () => ({
  useSQLEditorEditorState: (
    selector: (state: { project: string; resultRowsLimit: number }) => unknown
  ) => selector({ project: "projects/prod", resultRowsLimit: 100 }),
}));

vi.mock("@/modules/sql-editor/store/tab", () => ({
  useSQLEditorTabState: (
    selector: (state: {
      currentTabId: string;
      tabsById: Map<string, { mode: string; resultLayout?: string }>;
      updateCurrentTab: typeof updateCurrentTab;
    }) => unknown
  ) =>
    selector({
      currentTabId: "tab-1",
      tabsById: new Map([
        ["tab-1", { mode: "SAVED_QUERY", resultLayout: tabState.resultLayout }],
      ]),
      updateCurrentTab,
    }),
}));

vi.mock("@/utils/iam/permission", () => ({
  hasProjectPermissionV2: () => explainPermission.granted,
}));

vi.mock("@/utils/v1/instance", () => ({
  instanceV1AllowsExplain: (engine: Engine) =>
    engine === Engine.POSTGRES || engine === Engine.MYSQL,
}));

vi.mock("@/stores/app", () => {
  // Zustand's hook is called with a selector and also carries getState. The
  // plan view reads the database's synced metadata through it; an empty
  // catalog is what a test that has not set one up should see.
  const state = {
    notify: vi.fn(),
    getDatabaseMetadata: () => ({ schemas: [] }),
    getOrFetchDatabaseMetadata: async () => undefined,
    metadataByName: {},
  };
  const useAppStore = (selector?: (s: typeof state) => unknown) =>
    selector ? selector(state) : state;
  useAppStore.getState = () => state;
  return { useAppStore };
});

vi.mock("@/utils/util", () => ({
  isNullOrUndefined: (value: unknown) => value === null || value === undefined,
  // Reached through the app store, which the plan view reads the database's
  // synced metadata from.
  isDev: () => false,
}));

vi.mock("@/utils/v1/database", () => ({
  getDatabaseProject: (database: Database) => ({ name: database.project }),
  getInstanceResource: (database: Database) => database.instanceResource,
  extractDatabaseResourceName: (name: string) => ({
    databaseName: name.split("/").pop() ?? "",
  }),
}));

vi.mock("@/utils/v1/sql", () => ({
  compareQueryRowValues: () => 0,
  extractSQLRowValuePlain: (value?: {
    kind?: { case: string; value?: unknown };
  }) => value?.kind?.value,
}));

vi.mock("./DetailPanel", () => ({
  DetailPanel: ({
    result,
    statement,
  }: {
    result: { rows: unknown[] };
    statement?: string;
  }) => (
    <div
      data-testid="detail-panel"
      data-result-row-count={result.rows.length}
      data-statement={statement}
    />
  ),
}));

vi.mock("./context", () => ({
  SQLResultViewProvider: ({ children }: { children: React.ReactNode }) => (
    <>{children}</>
  ),
  useSelectionContext: () => ({
    canCopyAsInsert: false,
    copying: false,
    copy: vi.fn(),
  }),
}));

vi.mock("./EmptyView", () => ({
  EmptyView: () => <div data-testid="empty-view" />,
}));

vi.mock("./ErrorView", () => ({
  ErrorView: ({ result }: { result: { error: string } }) => <Alert variant="error" data-testid="error-view">{result.error}</Alert>,
}));

vi.mock("./ResultStatusBar", () => ({
  formatQueryTime: () => "-",
  ResultStatusBar: () => <div data-testid="result-status" />,
}));

vi.mock("./QueryPlanResultView", () => ({
  QueryPlanResultView: ({
    rawPlan,
    initialPlan,
    loadPlan,
    estimated,
    disallowCopyingData,
    onAnalyze,
  }: {
    rawPlan: string;
    initialPlan?: { source: string };
    loadPlan?: () => Promise<
      { source: string } | undefined
    >;
    estimated?: boolean;
    disallowCopyingData?: boolean;
    onAnalyze?: (source: string, origin: "execution" | "on-demand") => void;
  }) => {
    const [plan, setPlan] = useState(initialPlan);
    const source = plan?.source || rawPlan;
    return (
      <div
        data-testid="query-plan-result"
        data-copy-disabled={disallowCopyingData}
        data-estimated={estimated ? "true" : "false"}
      >
        <span data-testid="raw-plan">{rawPlan}</span>
        {plan ? <span data-testid="inline-plan">{plan.source}</span> : null}
        {loadPlan ? (
          <button
            type="button"
            onClick={() => void loadPlan().then(setPlan)}
          >
            common.plan
          </button>
        ) : null}
        {onAnalyze && source ? (
          <button type="button" onClick={() => onAnalyze(source, plan !== initialPlan || estimated ? "on-demand" : "execution")}>
            analyze
          </button>
        ) : null}
      </div>
    );
  },
}));

vi.mock("./SelectionCopyTooltips", () => ({
  SelectionCopyTooltips: () => <div data-testid="selection-tooltips" />,
}));

vi.mock("./VirtualDataBlock", () => ({
  VirtualDataBlock: () => <div data-testid="result-block" />,
}));

vi.mock("./VirtualDataTable", () => ({
  VirtualDataTable: ({
    rows,
    columns,
    getMaskingReason,
  }: {
    rows: Array<{
      item: {
        values: Array<{ kind: { case: string; value?: unknown } }>;
      };
    }>;
    columns: Array<{ name: string }>;
    getMaskingReason?: (index: number) => { context: string } | undefined;
  }) => (
    <div data-testid="result-table">
      {columns.map((column) => column.name).join(",")}
      {rows
        .flatMap((row) => row.item.values)
        .map((value) => String(value.kind.value ?? ""))
        .join(",")}
      {columns.map((column, index) => {
        const reason = getMaskingReason?.(index);
        return reason ? (
          <span key={column.name} data-testid={`masked-${column.name}`}>
            {reason.context}
          </span>
        ) : null;
      })}
    </div>
  ),
}));

const params: SQLEditorQueryParams = {
  connection: {
    database: "instances/prod/databases/main",
    instance: "instances/prod",
  },
  engine: Engine.COSMOSDB,
  explain: false,
  selection: null,
  statement: "SELECT * FROM c",
};

const databaseForEngine = (engine: Engine) =>
  ({
    name: "instances/prod/databases/main",
    project: "projects/prod",
    instanceResource: {
      name: "instances/prod",
      engine,
    },
  }) as Database;

const documentResult = () =>
  create(QueryResultSchema, {
    columnNames: ["result"],
    columnTypeNames: ["TEXT"],
    rows: [
      create(QueryRowSchema, {
        values: [
          create(RowValueSchema, {
            kind: {
              case: "stringValue",
              value:
                '{"id":"one","profile":{"tags":["a","b"]},"ssn":"******"}',
            },
          }),
        ],
      }),
    ],
  });

describe("SingleResultView document view", () => {
  beforeEach(() => {
    localStorage.clear();
    deltaDecorations.mockClear();
    findMatches.mockClear();
    revealRangeInCenter.mockClear();
    writeTextToClipboard.mockClear();
  });

  test("does not nest another alert around a partially failed result's ErrorView", () => {
    const result = documentResult();
    result.error = "Synthetic statement failure";
    const { container } = render(<SingleResultView disallowCopyingData={false} params={{ ...params, engine: Engine.POSTGRES }} database={databaseForEngine(Engine.POSTGRES)} result={result} showExport={false} />);
    expect(screen.getAllByRole("alert")).toHaveLength(1);
    expect(screen.getByRole("alert")).toHaveTextContent(result.error);
    expect(container.querySelector('[role="alert"] [role="alert"]')).toBeNull();
    expect(screen.getByTestId("result-table")).toBeInTheDocument();
  });

  test("keeps export recovery outside the wrapping result toolbar", () => {
    const { container } = render(
      <SingleResultView
        disallowCopyingData={false}
        params={{ ...params, engine: Engine.POSTGRES }}
        database={databaseForEngine(Engine.POSTGRES)}
        result={documentResult()}
        showExport={false}
        exportGrantError={<div role="alert">Export lookup failed</div>}
      />
    );
    const toolbar = container.querySelector(".result-toolbar");
    expect(toolbar).toHaveClass("flex-wrap");
    expect(toolbar?.previousElementSibling).toBe(screen.getByRole("alert"));
    expect(screen.getByTestId("result-table").parentElement).toHaveClass("min-h-32");
  });

  test("preserves the JSON viewport when tabs own the export alert", () => {
    render(
      <SingleResultView
        disallowCopyingData={false}
        params={{ ...params, engine: Engine.MONGODB }}
        database={databaseForEngine(Engine.MONGODB)}
        result={documentResult()}
        showExport={false}
        exportGrantErrorInTabs
      />
    );
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(
      screen.getByRole("region", { name: "sql-editor.json-view" })
    ).toHaveClass("min-h-32");
  });

  test.each([Engine.COSMOSDB, Engine.MONGODB])(
    "defaults %s results to native JSON and switches to the table",
    (engine) => {
      render(
        <SingleResultView
          disallowCopyingData
          params={{ ...params, engine }}
          database={databaseForEngine(engine)}
          result={documentResult()}
          showExport={false}
        />
      );

      expect(screen.getByText("sql-editor.table-view")).toBeInTheDocument();
      expect(screen.getByText("sql-editor.json-view")).toBeInTheDocument();
      expect(screen.getByRole("radiogroup", {
        name: "sql-editor.result-view-mode",
      })).toHaveClass("min-h-7", "flex-nowrap");
      expect(
        screen.getByText("sql-editor.json-view").closest("label")
      ).toHaveClass("bg-selected", "text-selected-text");
      expect(
        screen.getByText("sql-editor.json-view").closest("label")
      ).not.toHaveClass("bg-accent", "text-accent-text");
      expect(document.querySelector(".lucide-table-2")).toBeInTheDocument();
      expect(document.querySelector(".lucide-braces")).toBeInTheDocument();
      expect(screen.getByText("sql-editor.table-view")).toHaveClass("sr-only");
      expect(screen.getByText("sql-editor.json-view")).toHaveClass("sr-only");
      expect(
        screen.getByRole("region", { name: "sql-editor.json-view" })
      ).toHaveTextContent('"tags": [');
      expect(screen.getByRole("region")).toHaveTextContent('"ssn": "******"');
      expect(screen.queryByTestId("result-table")).not.toBeInTheDocument();
      expect(screen.queryByTestId("result-search")).not.toBeInTheDocument();
      expect(
        screen.queryByText("sql-editor.vertical-display")
      ).not.toBeInTheDocument();
      expect(screen.queryByText("common.copy-all")).not.toBeInTheDocument();
      expect(screen.queryByTestId("selection-tooltips")).not.toBeInTheDocument();

      fireEvent.click(screen.getByText("sql-editor.table-view"));
      expect(screen.getByTestId("result-table")).toHaveTextContent(
        "id,profile,ssn"
      );
      expect(screen.getByTestId("result-table")).toHaveTextContent("******");
      expect(screen.getByTestId("detail-panel")).toHaveAttribute(
        "data-result-row-count",
        "1"
      );
    }
  );

  test("does not persist the document view selection", () => {
    const props = {
      disallowCopyingData: true,
      params,
      database: databaseForEngine(Engine.COSMOSDB),
      result: documentResult(),
      showExport: false,
    };
    const view = render(<SingleResultView {...props} />);

    fireEvent.click(screen.getByText("sql-editor.table-view"));
    expect(screen.getByTestId("result-table")).toBeInTheDocument();

    view.unmount();
    render(<SingleResultView {...props} />);

    expect(
      screen.getByRole("region", { name: "sql-editor.json-view" })
    ).toBeInTheDocument();
  });

  test("shows an empty document result in JSON view", () => {
    render(
      <SingleResultView
        disallowCopyingData
        params={params}
        database={databaseForEngine(Engine.COSMOSDB)}
        result={
          create(QueryResultSchema, {
            columnNames: ["result"],
            columnTypeNames: ["JSON"],
          })
        }
        showExport={false}
      />
    );

    expect(
      screen.getByRole("region", { name: "sql-editor.json-view" })
    ).toHaveTextContent("[]");
  });

  test("does not offer JSON mode for relational or malformed results", () => {
    const relationalResult = create(QueryResultSchema, {
      columnNames: ["name"],
      columnTypeNames: ["TEXT"],
      rows: [
        create(QueryRowSchema, {
          values: [
            create(RowValueSchema, {
              kind: { case: "stringValue", value: "Ada" },
            }),
          ],
        }),
      ],
    });
    const { rerender } = render(
      <SingleResultView
        disallowCopyingData
        params={{ ...params, engine: Engine.POSTGRES }}
        database={databaseForEngine(Engine.POSTGRES)}
        result={relationalResult}
        showExport={false}
      />
    );

    expect(screen.queryByText("sql-editor.json-view")).not.toBeInTheDocument();

    rerender(
      <SingleResultView
        disallowCopyingData
        params={params}
        database={databaseForEngine(Engine.COSMOSDB)}
        result={
          create(QueryResultSchema, {
            columnNames: ["result"],
            rows: [
              create(QueryRowSchema, {
                values: [
                  create(RowValueSchema, {
                    kind: { case: "stringValue", value: "{" },
                  }),
                ],
              }),
            ],
          })
        }
        showExport={false}
      />
    );

    expect(screen.queryByText("sql-editor.json-view")).not.toBeInTheDocument();
  });

  test("copies JSON", async () => {
    writeTextToClipboard.mockResolvedValueOnce(true);
    render(
      <SingleResultView
        disallowCopyingData={false}
        params={params}
        database={databaseForEngine(Engine.COSMOSDB)}
        result={documentResult()}
        showExport={false}
      />
    );

    const copy = screen.getByRole("button", { name: "common.copy-all" });
    fireEvent.click(copy);
    await waitFor(() => expect(copy.querySelector(".lucide-check")).not.toBeNull());

    expect(writeTextToClipboard).toHaveBeenCalledWith(
      expect.stringContaining('"ssn": "******"')
    );
  });

  test("searches JSON matches and moves the active match", async () => {
    render(
      <SingleResultView
        disallowCopyingData
        params={params}
        database={databaseForEngine(Engine.COSMOSDB)}
        result={documentResult()}
        showExport={false}
      />
    );

    fireEvent.click(screen.getByText("sql-editor.json-view"));
    const search = screen.getByRole("textbox", { name: "common.search" });
    expect(search.parentElement).toHaveClass("flex-1");
    fireEvent.change(search, { target: { value: "ssn" } });

    await waitFor(() => {
      expect(screen.getByText("1 / 2")).toBeInTheDocument();
    });
    expect(findMatches).toHaveBeenLastCalledWith(
      "ssn",
      false,
      false,
      false,
      null,
      false
    );
    expect(revealRangeInCenter).toHaveBeenLastCalledWith(
      expect.objectContaining({ startLineNumber: 2 })
    );

    fireEvent.click(
      screen.getByRole("button", {
        name: "sql-editor.result-detail.next-match",
      })
    );

    await waitFor(() => {
      expect(screen.getByText("2 / 2")).toBeInTheDocument();
    });
    expect(revealRangeInCenter).toHaveBeenLastCalledWith(
      expect.objectContaining({ startLineNumber: 4 })
    );
  });

  test("keeps the existing Elasticsearch table toggle", () => {
    const result = create(QueryResultSchema, {
      columnNames: ["hits"],
      columnTypeNames: ["JSON"],
      rows: [
        create(QueryRowSchema, {
          values: [
            create(RowValueSchema, {
              kind: {
                case: "stringValue",
                value:
                  '{"hits":[{"_id":"one","_score":1,"_source":{"name":"Ada"}}]}',
              },
            }),
          ],
        }),
      ],
    });

    render(
      <SingleResultView
        disallowCopyingData
        params={{ ...params, engine: Engine.ELASTICSEARCH }}
        database={databaseForEngine(Engine.ELASTICSEARCH)}
        result={result}
        showExport={false}
      />
    );

    expect(screen.queryByText("sql-editor.json-view")).not.toBeInTheDocument();
    expect(screen.getByTestId("result-table")).toHaveTextContent(
      "_id,_score,name"
    );

    const [tableViewToggle] = screen.getAllByRole("checkbox");
    fireEvent.click(tableViewToggle);
    expect(screen.getByTestId("result-table")).toHaveTextContent("hits");
  });
});

const textPlanResult = (statement: string) =>
  create(QueryResultSchema, {
    columnNames: ["QUERY PLAN"],
    statement,
    queryPlan: create(QueryResult_QueryPlanSchema, {
      format: QueryOption_ExplainFormat.TEXT,
    }),
    rows: [
      create(QueryRowSchema, {
        values: [
          create(RowValueSchema, {
            kind: { case: "stringValue", value: "Result" },
          }),
        ],
      }),
    ],
  });

describe("SingleResultView explain visualizer", () => {
  beforeEach(() => {
    runQuery.mockReset();
    handoffSqlEditorExecution.mockClear();
  });

  test("PostgreSQL asks for the JSON plan instead of reusing the text plan", async () => {
    const planJSON = '[{"Plan": {"Node Type": "Seq Scan"}}]';
    runQuery.mockImplementation(
      async (
        _database: unknown,
        context: {
          resultSet?: { results: unknown[] };
        }
      ) => {
        context.resultSet = {
          results: [
            create(QueryResultSchema, {
              statement: "EXPLAIN (FORMAT JSON) SELECT 1",
              rows: [
                create(QueryRowSchema, {
                  values: [
                    create(RowValueSchema, {
                      kind: { case: "stringValue", value: planJSON },
                    }),
                  ],
                }),
              ],
            }),
          ],
        };
      }
    );

    render(
      <SingleResultView
        disallowCopyingData={false}
        params={{
          ...params,
          engine: Engine.POSTGRES,
          explain: false,
          statement: "EXPLAIN SELECT 1",
        }}
        database={databaseForEngine(Engine.POSTGRES)}
        result={create(QueryResultSchema, {
          columnNames: ["QUERY PLAN"],
          columnTypeNames: ["TEXT"],
          statement: "EXPLAIN SELECT 1",
          queryPlan: create(QueryResult_QueryPlanSchema, {
            format: QueryOption_ExplainFormat.TEXT,
          }),
          rows: [
            create(QueryRowSchema, {
              values: [
                create(RowValueSchema, {
                  kind: { case: "stringValue", value: "Seq Scan on t" },
                }),
              ],
            }),
          ],
        })}
        showExport={false}
      />
    );

    expect(screen.getByTestId("raw-plan")).toHaveTextContent("Seq Scan on t");
    fireEvent.click(screen.getByText("common.plan"));

    await waitFor(() =>
      expect(screen.getByTestId("inline-plan")).toHaveTextContent(planJSON)
    );
    expect(runQuery).toHaveBeenCalledTimes(1);
    expect(
      runQuery.mock.calls[0][1].params.queryOption?.explainFormat
    ).toBe(QueryOption_ExplainFormat.JSON);
    expect(runQuery.mock.calls[0][1].params.explain).toBe(true);
    expect(runQuery.mock.calls[0][1].params.statement).toBe(
      "EXPLAIN SELECT 1"
    );
  });

  test("re-runs only the statement for the tab the user clicked", async () => {
    runQuery.mockImplementation(
      async (_database: unknown, context: { resultSet?: { results: unknown[] } }) => {
        const plan = (name: string) =>
          create(QueryResultSchema, {
            statement: name,
            rows: [
              create(QueryRowSchema, {
                values: [
                  create(RowValueSchema, {
                    kind: { case: "stringValue", value: `plan of ${name}` },
                  }),
                ],
              }),
            ],
          });
        context.resultSet = { results: [plan("second")] };
      }
    );

    render(
      <SingleResultView
        disallowCopyingData={false}
        params={{
          ...params,
          engine: Engine.POSTGRES,
          explain: true,
          statement: "first; second",
        }}
        database={databaseForEngine(Engine.POSTGRES)}
        result={create(QueryResultSchema, {
          columnNames: ["QUERY PLAN"],
          columnTypeNames: ["TEXT"],
          statement: "second",
          queryPlan: create(QueryResult_QueryPlanSchema, {
            format: QueryOption_ExplainFormat.TEXT,
          }),
          rows: [
            create(QueryRowSchema, {
              values: [
                create(RowValueSchema, {
                  kind: { case: "stringValue", value: "Seq Scan on t" },
                }),
              ],
            }),
          ],
        })}
        resultIndex={1}
        showExport={false}
      />
    );

    fireEvent.click(screen.getByText("common.plan"));

    await waitFor(() => expect(runQuery).toHaveBeenCalled());
    expect(runQuery.mock.calls[0][1].params.statement).toBe("second");
    expect(screen.getByTestId("inline-plan")).toHaveTextContent(
      "plan of second"
    );
  });

  test.each([[Engine.MSSQL, QueryOption_ExplainFormat.XML, "<ShowPlanXML/>"]])(
    "asks engine %s for the plan in the format its visualizer reads",
    async (engine, explainFormat, plan) => {
      runQuery.mockImplementation(
        async (
          _database: unknown,
          context: { resultSet?: { results: unknown[] } }
        ) => {
          context.resultSet = {
            results: [
              create(QueryResultSchema, {
                statement: "SELECT 1",
                rows: [
                  create(QueryRowSchema, {
                    values: [
                      create(RowValueSchema, {
                        kind: { case: "stringValue", value: plan },
                      }),
                    ],
                  }),
                ],
              }),
            ],
          };
        }
      );

      render(
        <SingleResultView
          disallowCopyingData={false}
          params={{ ...params, engine, explain: true }}
          database={databaseForEngine(engine)}
          result={create(QueryResultSchema, {
            columnNames: ["QUERY PLAN"],
            statement: "SELECT 1",
            queryPlan: create(QueryResult_QueryPlanSchema, {
              format: QueryOption_ExplainFormat.TEXT,
            }),
            rows: [
              create(QueryRowSchema, {
                values: [
                  create(RowValueSchema, {
                    kind: { case: "stringValue", value: "a readable plan" },
                  }),
                ],
              }),
            ],
          })}
          showExport={false}
        />
      );

      fireEvent.click(screen.getByText("common.plan"));

      await waitFor(() =>
        expect(screen.getByTestId("inline-plan")).toHaveTextContent(plan)
      );
      expect(
        runQuery.mock.calls[0][1].params.queryOption?.explainFormat
      ).toBe(explainFormat);
    }
  );

  test("Spanner hands over the plan already in the result", async () => {
    const plan = '{"planNodes":[]}';

    render(
      <SingleResultView
        disallowCopyingData={false}
        params={{ ...params, engine: Engine.SPANNER, explain: true }}
        database={databaseForEngine(Engine.SPANNER)}
        result={create(QueryResultSchema, {
          columnNames: ["QUERY PLAN"],
          columnTypeNames: ["JSON"],
          statement: "SELECT 1",
          queryPlan: create(QueryResult_QueryPlanSchema, {
            format: QueryOption_ExplainFormat.JSON,
          }),
          rows: [
            create(QueryRowSchema, {
              values: [
                create(RowValueSchema, {
                  kind: { case: "stringValue", value: plan },
                }),
              ],
            }),
          ],
        })}
        showExport={false}
      />
    );

    expect(runQuery).not.toHaveBeenCalled();
    expect(screen.getByTestId("inline-plan")).toHaveTextContent(plan);
  });

  test("uses a typed structured plan without running another query", async () => {
    const plan = '[{"Plan":{"Node Type":"Result"}}]';

    render(
      <SingleResultView
        disallowCopyingData={false}
        params={{
          ...params,
          engine: Engine.POSTGRES,
          explain: false,
          statement: "EXPLAIN (FORMAT JSON) SELECT 1",
        }}
        database={databaseForEngine(Engine.POSTGRES)}
        result={create(QueryResultSchema, {
          columnNames: ["QUERY PLAN"],
          statement: "EXPLAIN (FORMAT JSON) SELECT 1",
          queryPlan: create(QueryResult_QueryPlanSchema, {
            format: QueryOption_ExplainFormat.JSON,
          }),
          rows: [
            create(QueryRowSchema, {
              values: [
                create(RowValueSchema, {
                  kind: { case: "stringValue", value: plan },
                }),
              ],
            }),
          ],
        })}
        showExport={false}
      />
    );

    expect(runQuery).not.toHaveBeenCalled();
    expect(screen.getByTestId("inline-plan")).toHaveTextContent(plan);
  });

  test("hands off rendered execution plan evidence without executing SQL", () => {
    updateCurrentTab.mockClear();
    const source = '[{"Plan":{"Node Type":"Result"}}]';
    const database = databaseForEngine(Engine.POSTGRES);
    const submitted = {
      ...params,
      engine: Engine.POSTGRES,
      statement: "EXPLAIN (ANALYZE, FORMAT JSON) SELECT 1 LIMIT 7",
    };
    const result = create(QueryResultSchema, {
      columnNames: ["QUERY PLAN"],
      statement: "EXPLAIN (ANALYZE, FORMAT JSON) SELECT 1 LIMIT 7",
      queryPlan: create(QueryResult_QueryPlanSchema, {
        format: QueryOption_ExplainFormat.JSON,
        executed: true,
      }),
      rows: [create(QueryRowSchema, {
        values: [create(RowValueSchema, { kind: { case: "stringValue", value: source } })],
      })],
    });
    const execution = { id: "execution", beginTimestampMS: 123 };
    render(
      <SingleResultView
        disallowCopyingData={false}
        params={submitted}
        database={database}
        result={result}
        execution={execution}
        showExport={false}
      />
    );

    fireEvent.click(screen.getByRole("button", { name: "analyze" }));

    expect(handoffSqlEditorExecution).toHaveBeenCalledExactlyOnceWith(
      {
        kind: "execution-plan",
        database,
        params: submitted,
        execution,
        result,
        resultIndex: 0,
        resultCount: 1,
        plan: { source, origin: "execution", executed: true, format: "JSON" },
      },
      "sql-editor.agent.plan-prompt"
    );
    expect(runQuery).not.toHaveBeenCalled();
    expect(updateCurrentTab).not.toHaveBeenCalled();
  });

  test.each([false, true])("keeps analysis absent with missing execution or copy protection (%s)", (disallowCopyingData) => {
    render(
      <SingleResultView
        disallowCopyingData={disallowCopyingData}
        params={{ ...params, engine: Engine.POSTGRES }}
        database={databaseForEngine(Engine.POSTGRES)}
        result={textPlanResult("EXPLAIN SELECT 1")}
        execution={disallowCopyingData ? { id: "execution" } : undefined}
        showExport={false}
      />
    );

    expect(screen.getByTestId("query-plan-result")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "analyze" })).toBeNull();
  });

  test("does not offer a re-explain after the plan executed the query", () => {
    render(
      <SingleResultView
        disallowCopyingData={false}
        params={{
          ...params,
          engine: Engine.POSTGRES,
          explain: false,
          statement: "EXPLAIN ANALYZE SELECT 1",
        }}
        database={databaseForEngine(Engine.POSTGRES)}
        result={create(QueryResultSchema, {
          columnNames: ["QUERY PLAN"],
          statement: "EXPLAIN ANALYZE SELECT 1",
          queryPlan: create(QueryResult_QueryPlanSchema, {
            format: QueryOption_ExplainFormat.TEXT,
            executed: true,
          }),
          rows: [],
        })}
        showExport={false}
      />
    );

    expect(screen.getByTestId("query-plan-result")).toBeInTheDocument();
    expect(screen.queryByText("common.plan")).toBeNull();
    expect(runQuery).not.toHaveBeenCalled();
  });

  test("does not replay after a result that was not a plan", () => {
    const earlier = create(QueryResultSchema, { statement: "SET x = 1" });
    const current = textPlanResult("EXPLAIN SELECT 1");

    render(
      <SingleResultView
        disallowCopyingData={false}
        params={{ ...params, engine: Engine.POSTGRES }}
        database={databaseForEngine(Engine.POSTGRES)}
        result={current}
        results={[earlier, current]}
        resultIndex={1}
        showExport={false}
      />
    );

    expect(screen.getByTestId("query-plan-result")).toBeInTheDocument();
    expect(screen.queryByText("common.plan")).toBeNull();
  });

  test("ignores later statements when replaying an earlier plan", async () => {
    const current = textPlanResult("EXPLAIN SELECT 1");
    const later = create(QueryResultSchema, { statement: "SET x = 1" });
    runQuery.mockImplementation(
      async (_database: unknown, context: { resultSet?: { results: unknown[] } }) => {
        context.resultSet = {
          results: [
            create(QueryResultSchema, {
              statement: "EXPLAIN (FORMAT JSON) SELECT 1",
              rows: [
                create(QueryRowSchema, {
                  values: [
                    create(RowValueSchema, {
                      kind: { case: "stringValue", value: "[]" },
                    }),
                  ],
                }),
              ],
            }),
          ],
        };
      }
    );

    render(
      <SingleResultView
        disallowCopyingData={false}
        params={{
          ...params,
          engine: Engine.POSTGRES,
          statement: "EXPLAIN SELECT 1; SET x = 1",
        }}
        database={databaseForEngine(Engine.POSTGRES)}
        result={current}
        results={[current, later]}
        resultIndex={0}
        showExport={false}
      />
    );

    fireEvent.click(screen.getByText("common.plan"));

    await waitFor(() => expect(runQuery).toHaveBeenCalled());
    expect(runQuery.mock.calls[0][1].params.statement).toBe(
      "EXPLAIN SELECT 1"
    );
  });

  test("shows a text plan inline for an engine it cannot draw", () => {
    render(
      <SingleResultView
        disallowCopyingData
        params={{ ...params, engine: Engine.MYSQL, explain: true }}
        database={databaseForEngine(Engine.MYSQL)}
        result={create(QueryResultSchema, {
          columnNames: ["EXPLAIN"],
          statement: "SELECT 1",
          queryPlan: create(QueryResult_QueryPlanSchema, {
            format: QueryOption_ExplainFormat.TEXT,
          }),
          rows: [
            create(QueryRowSchema, {
              values: [
                create(RowValueSchema, {
                  kind: { case: "stringValue", value: "-> Table scan on t" },
                }),
              ],
            }),
          ],
        })}
        showExport={false}
      />
    );

    expect(screen.getByTestId("query-plan-result")).toBeInTheDocument();
    expect(screen.getByTestId("query-plan-result")).toHaveAttribute(
      "data-copy-disabled",
      "true"
    );
    expect(screen.getByTestId("raw-plan")).toHaveTextContent(
      "-> Table scan on t"
    );
    expect(runQuery).not.toHaveBeenCalled();
  });

  const tabularPlan = (engine: Engine, format: QueryOption_ExplainFormat) =>
    render(
      <SingleResultView
        disallowCopyingData={false}
        params={{ ...params, engine, explain: true }}
        database={databaseForEngine(engine)}
        result={create(QueryResultSchema, {
          columnNames: ["table", "type"],
          columnTypeNames: ["TEXT", "TEXT"],
          statement: "EXPLAIN SELECT * FROM t",
          queryPlan: create(QueryResult_QueryPlanSchema, { format }),
          rows: [
            create(QueryRowSchema, {
              values: [
                create(RowValueSchema, {
                  kind: { case: "stringValue", value: "t" },
                }),
                create(RowValueSchema, {
                  kind: { case: "stringValue", value: "ALL" },
                }),
              ],
            }),
          ],
        })}
        showExport={false}
      />
    );

  test("keeps multi-column explain output in the result table", () => {
    // Databricks' plan is text and comes back in one column, which is what its
    // parser reads; a grid of several columns is not that plan, and there is no
    // other format to fetch, so the grid is all there is.
    tabularPlan(Engine.DATABRICKS, QueryOption_ExplainFormat.TEXT);

    expect(screen.queryByTestId("query-plan-result")).toBeNull();
    expect(screen.getByTestId("result-table")).toHaveTextContent(
      "table,typet,ALL"
    );
  });

  test("offers a MySQL tabular plan the visualizer, in whatever format it came back", () => {
    // A tabular EXPLAIN can be re-explained as FORMAT=JSON, so it opens the
    // viewer with Visualize rather than staying a grid. An omitted FORMAT is
    // unknown rather than text, and is worth the same offer.
    for (const format of [
      QueryOption_ExplainFormat.TEXT,
      QueryOption_ExplainFormat.EXPLAIN_FORMAT_UNSPECIFIED,
    ]) {
      const { unmount } = tabularPlan(Engine.MYSQL, format);
      expect(screen.getByTestId("query-plan-result")).toBeInTheDocument();
      unmount();
    }
  });

  test("SQL Server multi-column SHOWPLAN_ALL still opens the visualizer", () => {
    render(
      <SingleResultView
        disallowCopyingData={false}
        params={{ ...params, engine: Engine.MSSQL, explain: true }}
        database={databaseForEngine(Engine.MSSQL)}
        result={create(QueryResultSchema, {
          columnNames: ["StmtText", "EstimateRows"],
          columnTypeNames: ["TEXT", "TEXT"],
          statement: "SELECT 1",
          queryPlan: create(QueryResult_QueryPlanSchema, {
            format: QueryOption_ExplainFormat.TEXT,
          }),
          rows: [
            create(QueryRowSchema, {
              values: [
                create(RowValueSchema, {
                  kind: { case: "stringValue", value: "Clustered Index Scan" },
                }),
                create(RowValueSchema, {
                  kind: { case: "stringValue", value: "1" },
                }),
              ],
            }),
          ],
        })}
        showExport={false}
      />
    );

    expect(screen.getByTestId("query-plan-result")).toBeInTheDocument();
  });
});

const rowsResult = (statement = "SELECT * FROM t") =>
  create(QueryResultSchema, {
    statement,
    columnNames: ["id"],
    columnTypeNames: ["INT"],
    rows: [
      create(QueryRowSchema, {
        values: [
          create(RowValueSchema, { kind: { case: "stringValue", value: "1" } }),
        ],
      }),
    ],
  });

describe("SingleResultView detail panel", () => {
  test("gets the statement the user ran, not the one the driver executed", () => {
    render(
      <SingleResultView
        disallowCopyingData={false}
        params={{
          ...params,
          engine: Engine.POSTGRES,
          statement: "SELECT * FROM t",
        }}
        database={databaseForEngine(Engine.POSTGRES)}
        result={rowsResult("SELECT * FROM t LIMIT 1000")}
        showExport={false}
      />
    );

    expect(screen.getByTestId("detail-panel")).toHaveAttribute(
      "data-statement",
      "SELECT * FROM t"
    );
  });
});

describe("SingleResultView plan view", () => {
  beforeEach(() => {
    explainPermission.granted = true;
    tabState.resultLayout = undefined;
    updateCurrentTab.mockClear();
  });

  const renderRows = (
    engine: Engine,
    overrides: Partial<React.ComponentProps<typeof SingleResultView>> = {}
  ) =>
    render(
      <SingleResultView
        disallowCopyingData={false}
        params={{ ...params, engine, statement: "SELECT * FROM t" }}
        database={databaseForEngine(engine)}
        result={rowsResult()}
        showExport={false}
        {...overrides}
      />
    );

  test("draws the plan an engine stated beside the rows, without fetching", () => {
    // BigQuery reports the stages its job ran, so the Plan view has the plan
    // already: nothing is explained again, and what it shows is a record of the
    // run that returned these rows rather than an estimate made since.
    const content = JSON.stringify([{ id: 0, name: "S00: Input" }]);
    renderRows(Engine.BIGQUERY, {
      result: create(QueryResultSchema, {
        statement: "SELECT * FROM t",
        columnNames: ["id"],
        columnTypeNames: ["INT"],
        rows: [
          create(QueryRowSchema, {
            values: [
              create(RowValueSchema, {
                kind: { case: "stringValue", value: "1" },
              }),
            ],
          }),
        ],
        queryPlan: create(QueryResult_QueryPlanSchema, {
          format: QueryOption_ExplainFormat.JSON,
          executed: true,
          content,
        }),
      }),
    });

    // The rows are the query's data, so the table is what opens.
    expect(screen.getByTestId("result-table")).toBeInTheDocument();
    fireEvent.click(screen.getByText("sql-editor.plan-view"));

    expect(screen.getByTestId("inline-plan")).toHaveTextContent("S00: Input");
    expect(screen.getByTestId("query-plan-result")).toHaveAttribute(
      "data-estimated",
      "false"
    );
    // No button to load one: there is nothing left to ask the server for.
    expect(screen.queryByRole("button", { name: "common.plan" })).toBeNull();
    expect(runQuery).not.toHaveBeenCalled();
  });

  test("keeps the bordered view selector aligned with compact toolbar commands", () => {
    renderRows(Engine.POSTGRES);

    expect(screen.getByRole("radiogroup", {
      name: "sql-editor.result-view-mode",
    })).toHaveClass("min-h-7", "flex-nowrap");
    expect(screen.getByRole("button", { name: "common.copy-all" })).toHaveClass("h-7");
    expect(screen.getByRole("button", { name: "common.copy-format" })).toHaveClass("h-7");
  });

  test("offers Plan beside Table and Vertical and shows the plan in place", () => {
    renderRows(Engine.POSTGRES);

    expect(screen.getByText("sql-editor.table-view")).toHaveClass("sr-only");
    expect(screen.getByText("sql-editor.vertical-display")).toHaveClass(
      "sr-only"
    );
    expect(screen.getByText("sql-editor.plan-view")).toHaveClass("sr-only");
    expect(screen.getByTestId("result-table")).toBeInTheDocument();

    fireEvent.click(screen.getByText("sql-editor.plan-view"));

    expect(screen.getByTestId("query-plan-result")).toBeInTheDocument();
    expect(screen.queryByTestId("result-table")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "common.plan" })).toBeEnabled();
    expect(updateCurrentTab).toHaveBeenCalledWith({ resultLayout: "PLAN" });

    fireEvent.click(screen.getByText("sql-editor.table-view"));
    expect(screen.getByTestId("result-table")).toBeInTheDocument();
  });

  test("disables Plan when the user lacks the explain permission", () => {
    explainPermission.granted = false;
    renderRows(Engine.POSTGRES);

    expect(
      screen.getByRole("radio", { name: "sql-editor.plan-view" })
    ).toHaveAttribute("aria-disabled", "true");
    fireEvent.click(screen.getByText("sql-editor.plan-view"));
    expect(screen.getByTestId("result-table")).toBeInTheDocument();
  });

  test("offers no Plan on an engine that cannot explain", () => {
    renderRows(Engine.REDIS);

    expect(screen.getByText("sql-editor.vertical-display")).toBeInTheDocument();
    expect(screen.queryByText("sql-editor.plan-view")).not.toBeInTheDocument();
  });

  test("offers no Plan after an earlier statement of the run", () => {
    const setSearchPath = create(QueryResultSchema, {
      statement: "SET search_path = tenant",
    });
    renderRows(Engine.POSTGRES, {
      results: [setSearchPath, rowsResult()],
      resultIndex: 1,
    });

    expect(screen.queryByText("sql-editor.plan-view")).not.toBeInTheDocument();
  });

  test("opens on the remembered Plan choice, falling back where nothing can be planned", () => {
    tabState.resultLayout = "PLAN";
    const { unmount } = renderRows(Engine.POSTGRES);
    expect(screen.getByTestId("query-plan-result")).toBeInTheDocument();
    unmount();

    renderRows(Engine.REDIS);
    expect(screen.getByTestId("result-table")).toBeInTheDocument();
    expect(
      screen.getByRole("radio", { name: "sql-editor.table-view" })
    ).toHaveAttribute("aria-checked", "true");
  });
});

describe("SingleResultView masking indicators", () => {
  test("marks every masked column, including ones masked without a semantic type", () => {
    const columnNames = ["email", "phone", "full_name", "id"];
    const result = create(QueryResultSchema, {
      columnNames,
      columnTypeNames: columnNames.map(() => "TEXT"),
      rows: [
        create(QueryRowSchema, {
          values: columnNames.map(() =>
            create(RowValueSchema, {
              kind: { case: "stringValue", value: "******" },
            })
          ),
        }),
      ],
      masked: [
        create(MaskingReasonSchema, {
          semanticTypeId: "email",
          semanticTypeTitle: "Email",
          algorithm: "Partial mask",
          context: "Column-level semantic type: prod.main.public.users.email",
        }),
        create(MaskingReasonSchema, {
          maskingRuleId: "rule-1",
          algorithm: "Full mask",
          context: "Global masking rule: Mask phone numbers",
        }),
        create(MaskingReasonSchema, {
          algorithm: "Full mask",
          context: "Multiple source columns",
        }),
        create(MaskingReasonSchema, {}),
      ],
    });

    render(
      <SingleResultView
        disallowCopyingData={false}
        params={{ ...params, engine: Engine.POSTGRES }}
        database={databaseForEngine(Engine.POSTGRES)}
        result={result}
        showExport={false}
      />
    );

    expect(screen.getByTestId("masked-email")).toHaveTextContent(
      "Column-level semantic type: prod.main.public.users.email"
    );
    expect(screen.getByTestId("masked-phone")).toHaveTextContent(
      "Global masking rule: Mask phone numbers"
    );
    expect(screen.getByTestId("masked-full_name")).toHaveTextContent(
      "Multiple source columns"
    );
    expect(screen.queryByTestId("masked-id")).not.toBeInTheDocument();
  });
});
