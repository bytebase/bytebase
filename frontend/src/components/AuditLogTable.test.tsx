import { create } from "@bufbuild/protobuf";
import { anyPack, timestampFromMs } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { fireEvent, screen } from "@testing-library/react";
import type { ReactElement } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { DEBOUNCE_SEARCH_DELAY } from "@/types/common";
import { StatusSchema } from "@/types/proto-es/google/rpc/status_pb";
import {
  AuditLog_Severity,
  AuditLogSchema,
} from "@/types/proto-es/v1/audit_log_service_pb";
import { PermissionDeniedDetailSchema } from "@/types/proto-es/v1/common_pb";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

interface ListActorParams {
  parent?: string;
  filter?: { query?: string };
  silent?: boolean;
}

const mocks = vi.hoisted(() => ({
  searchAuditLogs: vi.fn(),
  fetchProjectList: vi.fn(async () => ({
    projects: [{ name: "projects/orders", title: "Order processing" }],
    nextPageToken: "",
  })),
  getOrFetchProjectByName: vi.fn(async (name: string) => ({
    name,
    title: "Order processing",
  })),
  exportAuditLogs: vi.fn(),
  useTranslation: vi.fn(() => ({ t: (key: string) => key })),
  pushNotification: vi.fn(),
  usePlanFeature: vi.fn(() => true),
  listUsers: vi.fn(
    async (
      _params?: ListActorParams
    ): Promise<{
      users: Array<{ name: string; email: string; title: string }>;
    }> => ({ users: [] })
  ),
  listServiceAccounts: vi.fn(
    async (
      _params?: ListActorParams
    ): Promise<{
      serviceAccounts: Array<{ name: string; email: string; title: string }>;
    }> => ({ serviceAccounts: [] })
  ),
  listWorkloadIdentities: vi.fn(
    async (
      _params?: ListActorParams
    ): Promise<{
      workloadIdentities: Array<{ name: string; email: string; title: string }>;
    }> => ({ workloadIdentities: [] })
  ),
  scopeOptions: { value: undefined as unknown },
  onSearchParamsChange: { value: undefined as unknown },
  onTimeRangeParamsChange: { value: undefined as unknown },
}));

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: mocks.useTranslation,
}));

vi.mock("@/api", () => ({
  auditLogServiceClientConnect: {
    searchAuditLogs: mocks.searchAuditLogs,
    exportAuditLogs: mocks.exportAuditLogs,
  },
}));

vi.mock("@/stores", () => ({
  pushNotification: mocks.pushNotification,
}));

vi.mock("@/stores/app", () => ({
  useAppStore: Object.assign(
    (selector: (state: unknown) => unknown) => selector(mocks),
    { getState: () => mocks }
  ),
}));

vi.mock("@/stores/app/utils", () => ({ listCallOptions: () => ({}) }));
vi.mock("@/lib/toast", () => ({ pushNotification: mocks.pushNotification }));

vi.mock("@/hooks/useAppState", () => ({
  usePlanFeature: mocks.usePlanFeature,
  useWorkspaceResourceName: () => "workspaces/default",
}));

vi.mock("@/stores/modules/v1/common", () => ({
  extractUserEmail: (name: string) => name.replace("users/", ""),
  getProjectIdPlanUidStageUidFromRolloutName: () => [
    "project",
    "plan",
    "stage",
  ],
  planNamePrefix: "plans/",
  projectNamePrefix: "projects/",
  serviceAccountNamePrefix: "serviceAccounts/",
  userNamePrefix: "users/",
  workloadIdentityNamePrefix: "workloadIdentities/",
}));

vi.mock("@/components/AdvancedSearch", () => ({
  AdvancedSearch: ({
    scopeOptions,
    onParamsChange,
  }: {
    scopeOptions: unknown;
    onParamsChange: unknown;
  }) => {
    mocks.scopeOptions.value = scopeOptions;
    mocks.onSearchParamsChange.value = onParamsChange;
    return <div data-testid="advanced-search" />;
  },
}));

vi.mock("@/components/TimeRangePicker", () => ({
  TimeRangePicker: ({
    onParamsChange,
  }: {
    onParamsChange: unknown;
  }) => {
    mocks.onTimeRangeParamsChange.value = onParamsChange;
    return <div data-testid="time-range-picker" />;
  },
}));

vi.mock("@/components/FeatureAttention", () => ({
  FeatureAttention: () => null,
}));

vi.mock("@/hooks/useSessionPageSize", () => ({
  getPageSizeOptions: () => [10],
  useSessionPageSize: () => [10, vi.fn()],
}));

vi.mock("@/api/methods", () => ({
  ALL_METHODS_WITH_AUDIT: [],
}));

vi.mock("@/utils", () => ({
  getDefaultPagination: () => 1000,
  extractProjectResourceName: (name: string) => name.slice("projects/".length),
  humanizeDurationV1: () => "0ms",
}));

vi.mock("@/types", () => ({
  isValidProjectName: (name: string) => name.startsWith("projects/"),
  getTimeForPbTimestampProtoEs: () => new Date("2026-04-27T00:00:00Z").getTime(),
}));

globalThis.ResizeObserver = class ResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
};

let AuditLogTable: typeof import("./AuditLogTable").AuditLogTable;

const renderIntoContainer = (element: ReactElement) => {
  const container = document.createElement("div");
  const root = createRoot(container);
  document.body.appendChild(container);
  return {
    container,
    render: async () => {
      await act(async () => {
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

const ACTORS = {
  user: {
    name: "users/alice@example.com",
    email: "alice@example.com",
    title: "Alice",
  },
  serviceAccount: {
    name: "serviceAccounts/deploy@service.bytebase.com",
    email: "deploy@service.bytebase.com",
    title: "Deploy",
  },
  workloadIdentity: {
    name: "workloadIdentities/ci@workload.bytebase.com",
    email: "ci@workload.bytebase.com",
    title: "CI",
  },
  projectServiceAccount: {
    name: "serviceAccounts/deployer@project-a.service.bytebase.com",
    email: "deployer@project-a.service.bytebase.com",
    title: "Deployer",
  },
};

// Mirrors the server's filter: a case-insensitive contains match on the
// display name or the email, never on the resource name.
const matchesQuery =
  (params?: ListActorParams) =>
  ({ email, title }: { email: string; title: string }) => {
    const query = params?.filter?.query?.toLowerCase() ?? "";
    return (
      email.toLowerCase().includes(query) || title.toLowerCase().includes(query)
    );
  };

// Like the server, a project parent lists only that project's accounts and a
// workspace parent only workspace-level ones.
const seedActors = () => {
  mocks.listUsers.mockImplementation(async (params) => ({
    users: [ACTORS.user].filter(matchesQuery(params)),
  }));
  mocks.listServiceAccounts.mockImplementation(async (params) => ({
    serviceAccounts: (params?.parent === "projects/project-a"
      ? [ACTORS.projectServiceAccount]
      : [ACTORS.serviceAccount]
    ).filter(matchesQuery(params)),
  }));
  mocks.listWorkloadIdentities.mockImplementation(async (params) => ({
    workloadIdentities: (params?.parent === "projects/project-a"
      ? []
      : [ACTORS.workloadIdentity]
    ).filter(matchesQuery(params)),
  }));
};

const openActorMenu = async (container: HTMLElement) => {
  const trigger = [...container.querySelectorAll("button")].find((button) =>
    button.textContent?.includes("audit-log.table.actor")
  );
  expect(trigger).toBeInstanceOf(HTMLButtonElement);
  await act(async () => {
    fireEvent.click(trigger as HTMLButtonElement);
    await vi.advanceTimersByTimeAsync(DEBOUNCE_SEARCH_DELAY);
  });
  return screen.getByRole("textbox", {
    name: "audit-log.filter.search-actor",
  });
};

beforeEach(async () => {
  vi.clearAllMocks();
  ({ AuditLogTable } = await import("./AuditLogTable"));
});

afterEach(() => {
  // Restore here, not in the test body: an assertion that throws before the
  // restore would leak fake timers into every later test in the file.
  vi.useRealTimers();
  document.body.innerHTML = "";
});

describe("AuditLogTable", () => {
  test("preserves the selected end-of-day millisecond in the search filter", async () => {
    mocks.searchAuditLogs.mockResolvedValue({ auditLogs: [], nextPageToken: "" });
    const { render, unmount } = renderIntoContainer(
      <AuditLogTable parent="projects/-" canExport={false} />
    );
    await render();

    const from = Date.UTC(2026, 10, 24);
    const to = Date.UTC(2026, 10, 24, 23, 59, 59, 999);
    await act(async () => {
      (
        mocks.onTimeRangeParamsChange.value as (params: {
          query: string;
          scopes: Array<{ id: string; value: string }>;
        }) => void
      )({
        query: "",
        scopes: [{ id: "created", value: `${from},${to}` }],
      });
    });

    expect(mocks.searchAuditLogs.mock.lastCall?.[0].filter).toContain(
      'create_time <= "2026-11-24T23:59:59.999Z"'
    );
    unmount();
  });

  test("explains why a range larger than 30 days cannot be exported", async () => {
    vi.useFakeTimers();
    mocks.searchAuditLogs.mockResolvedValue({ auditLogs: [], nextPageToken: "" });

    const { container, render, unmount } = renderIntoContainer(
      <AuditLogTable parent="projects/-" canExport />
    );
    await render();

    await act(async () => {
      (
        mocks.onTimeRangeParamsChange.value as
          | ((params: {
              query: string;
              scopes: Array<{ id: string; value: string }>;
            }) => void)
          | undefined
      )?.({
        query: "",
        scopes: [{ id: "created", value: "1000,2678401001" }],
      });
    });

    const exportButton = [...container.querySelectorAll("button")].find(
      (button) => button.textContent === "common.export"
    );
    expect(exportButton).toBeInstanceOf(HTMLButtonElement);
    expect((exportButton as HTMLButtonElement).disabled).toBe(true);

    await act(async () => {
      exportButton?.parentElement?.dispatchEvent(
        new FocusEvent("focusin", { bubbles: true })
      );
      vi.advanceTimersByTime(100);
    });

    expect(document.getElementById("bb-react-layer-overlay")?.textContent).toContain(
      "audit-log.export-tooltip"
    );

    unmount();
  });

  test("keeps the timestamp whole and truncates cleanly", async () => {
    mocks.searchAuditLogs.mockResolvedValue({
      auditLogs: [
        create(AuditLogSchema, {
          name: "auditLogs/1",
          createTime: timestampFromMs(Date.UTC(2026, 2, 2, 12)),
        }),
      ],
      nextPageToken: "",
    });
    const { container, render, unmount } = renderIntoContainer(
      <AuditLogTable parent="projects/-" canExport={false} />
    );
    await render();

    // First cell is expand chevron, second cell is exact timestamp.
    const date = container.querySelector("tbody tr td:nth-child(2)");
    expect(date?.querySelector(".shrink-0")).not.toBeNull();
    expect(date?.querySelector(".truncate")).not.toBeNull();
    unmount();
  });

  test.each([
    ACTORS.user,
    ACTORS.serviceAccount,
    ACTORS.workloadIdentity,
    ACTORS.projectServiceAccount,
  ])("finds $name typed into the actor filter menu", async (actor) => {
    vi.useFakeTimers();
    seedActors();
    mocks.searchAuditLogs.mockResolvedValue({ auditLogs: [], nextPageToken: "" });

    const { container, render, unmount } = renderIntoContainer(
      <AuditLogTable parent="projects/-" canExport={false} />
    );
    await render();

    const input = await openActorMenu(container);
    await act(async () => {
      fireEvent.change(input, { target: { value: actor.name } });
      await vi.advanceTimersByTimeAsync(DEBOUNCE_SEARCH_DELAY);
    });

    expect(mocks.listUsers).toHaveBeenLastCalledWith(
      expect.objectContaining({ filter: { query: actor.email } })
    );
    const expectedLabel = actor.name.startsWith("users/")
      ? actor.email
      : actor.name;
    expect(screen.getByText(expectedLabel)).toBeInstanceOf(HTMLElement);

    unmount();
  });

  test("lists every actor kind from the workspace and the project", async () => {
    vi.useFakeTimers();
    seedActors();
    mocks.searchAuditLogs.mockResolvedValue({ auditLogs: [], nextPageToken: "" });

    const { container, render, unmount } = renderIntoContainer(
      <AuditLogTable parent="projects/project-a" canExport={false} />
    );
    await render();
    await openActorMenu(container);

    expect(screen.getByText(ACTORS.user.email)).toBeInstanceOf(HTMLElement);
    expect(screen.getByText(ACTORS.serviceAccount.name)).toBeInstanceOf(
      HTMLElement
    );
    expect(screen.getByText(ACTORS.projectServiceAccount.name)).toBeInstanceOf(
      HTMLElement
    );
    expect(screen.getByText(ACTORS.workloadIdentity.name)).toBeInstanceOf(
      HTMLElement
    );

    unmount();
  });

  test("leaves the account list permissions to the server", async () => {
    vi.useFakeTimers();
    seedActors();
    mocks.searchAuditLogs.mockResolvedValue({ auditLogs: [], nextPageToken: "" });

    const { container, render, unmount } = renderIntoContainer(
      <AuditLogTable parent="projects/project-a" canExport={false} />
    );
    await render();
    await openActorMenu(container);

    for (const list of [
      mocks.listServiceAccounts,
      mocks.listWorkloadIdentities,
    ]) {
      expect(
        list.mock.calls.map(([params]) => [params?.parent, params?.silent])
      ).toEqual([
        ["workspaces/default", true],
        ["projects/project-a", true],
      ]);
    }

    unmount();
  });

  test("matches a resource prefix in any case", async () => {
    vi.useFakeTimers();
    seedActors();
    mocks.searchAuditLogs.mockResolvedValue({ auditLogs: [], nextPageToken: "" });

    const { container, render, unmount } = renderIntoContainer(
      <AuditLogTable parent="projects/-" canExport={false} />
    );
    await render();
    const input = await openActorMenu(container);
    await act(async () => {
      fireEvent.change(input, {
        target: { value: "ServiceAccounts/Deploy@service.bytebase.com" },
      });
      await vi.advanceTimersByTimeAsync(DEBOUNCE_SEARCH_DELAY);
    });

    expect(screen.getByText(ACTORS.serviceAccount.name)).toBeInstanceOf(
      HTMLElement
    );
    expect(screen.queryByText(ACTORS.user.email)).toBeNull();

    unmount();
  });

  test("keeps the other actor kinds when one list fails", async () => {
    vi.useFakeTimers();
    seedActors();
    mocks.listWorkloadIdentities.mockRejectedValueOnce(new Error("unavailable"));
    mocks.searchAuditLogs.mockResolvedValue({ auditLogs: [], nextPageToken: "" });

    const { container, render, unmount } = renderIntoContainer(
      <AuditLogTable parent="projects/-" canExport={false} />
    );
    await render();
    await openActorMenu(container);

    expect(screen.getByText(ACTORS.user.email)).toBeInstanceOf(HTMLElement);
    expect(screen.getByText(ACTORS.serviceAccount.name)).toBeInstanceOf(
      HTMLElement
    );
    expect(screen.queryByText(ACTORS.workloadIdentity.name)).toBeNull();

    unmount();
  });

  const serviceAccountFilter =
    '(actor == "serviceAccounts/deploy@service.bytebase.com" || actor == "users/deploy@service.bytebase.com")';
  test.each([
    [ACTORS.serviceAccount.name, serviceAccountFilter],
    ["serviceaccounts/deploy@service.bytebase.com", serviceAccountFilter],
    [ACTORS.serviceAccount.email, serviceAccountFilter],
    [
      ACTORS.workloadIdentity.email,
      '(actor == "workloadIdentities/ci@workload.bytebase.com" || actor == "users/ci@workload.bytebase.com")',
    ],
    [ACTORS.user.email, 'actor == "users/alice@example.com"'],
  ])("filters the actor value %s", async (value, filter) => {
    vi.useFakeTimers();
    mocks.searchAuditLogs.mockResolvedValue({ auditLogs: [], nextPageToken: "" });

    const { container, render, unmount } = renderIntoContainer(
      <AuditLogTable parent="projects/-" canExport={false} />
    );
    await render();
    const input = await openActorMenu(container);
    await act(async () => {
      fireEvent.change(input, { target: { value } });
      await vi.advanceTimersByTimeAsync(DEBOUNCE_SEARCH_DELAY);
    });
    await act(async () => {
      fireEvent.keyDown(input, { key: "Enter" });
      await Promise.resolve();
    });

    expect(mocks.searchAuditLogs.mock.lastCall?.[0].filter).toContain(filter);

    unmount();
  });

  test("renders a special-account actor as its full principal name", async () => {
    mocks.searchAuditLogs.mockResolvedValue({
      auditLogs: [
        create(AuditLogSchema, {
          name: "auditLogs/1",
          method: "/bytebase.v1.SQLService/Query",
          actor: "serviceAccounts/deploy@service.bytebase.com",
        }),
      ],
      nextPageToken: "",
    });

    const { container, render, unmount } = renderIntoContainer(
      <AuditLogTable parent="projects/-" canExport={false} />
    );
    await render();
    await act(async () => {
      await Promise.resolve();
    });

    expect(container.textContent).toContain(
      "serviceAccounts/deploy@service.bytebase.com"
    );
    expect(container.querySelector("a")).toBeNull();

    unmount();
  });

  test("shows the full actor value on hover", async () => {
    vi.useFakeTimers();
    const actor = "serviceAccounts/terraform@example.com";
    mocks.searchAuditLogs.mockResolvedValue({
      auditLogs: [
        create(AuditLogSchema, {
          name: "auditLogs/1",
          method: "/bytebase.v1.SQLService/Query",
          actor,
        }),
      ],
      nextPageToken: "",
    });

    const { container, render, unmount } = renderIntoContainer(
      <AuditLogTable parent="projects/-" canExport={false} />
    );
    await render();
    await act(async () => {
      await Promise.resolve();
    });

    const trigger = [...container.querySelectorAll("span")].find(
      (element) => element.textContent === actor
    );
    expect(trigger).toBeInstanceOf(HTMLSpanElement);
    await act(async () => {
      trigger?.dispatchEvent(new FocusEvent("focusin", { bubbles: true }));
      vi.advanceTimersByTime(100);
    });

    expect(document.getElementById("bb-react-layer-overlay")?.textContent).toContain(actor);

    unmount();
  });

  test("renders status details with PermissionDeniedDetail", async () => {
    const permissionDeniedDetail = create(PermissionDeniedDetailSchema, {
      method: "/bytebase.v1.SQLService/Query",
      requiredPermissions: ["bb.sql.select"],
      resources: ["instances/prod/databases/app"],
    });
    const status = create(StatusSchema, {
      code: 7,
      message: "permission denied",
      details: [anyPack(PermissionDeniedDetailSchema, permissionDeniedDetail)],
    });
    const auditLog = create(AuditLogSchema, {
      name: "auditLogs/1",
      severity: AuditLog_Severity.ERROR,
      method: "/bytebase.v1.SQLService/Query",
      actor: "users/user@example.com",
      status,
    });
    mocks.searchAuditLogs.mockResolvedValue({
      auditLogs: [auditLog],
      nextPageToken: "",
    });

    const { container, render, unmount } = renderIntoContainer(
      <AuditLogTable parent="projects/-" canExport={false} />
    );

    await render();
    await act(async () => {
      await Promise.resolve();
    });

    expect(container.textContent).toContain("audit-log.result.denied");
    const expandButton = container.querySelector(
      'button[aria-label="common.view-details"]'
    );
    expect(expandButton).toBeInstanceOf(HTMLButtonElement);
    await act(async () => {
      fireEvent.click(expandButton as HTMLButtonElement);
    });

    expect(container.textContent).toContain("PermissionDeniedDetail");
    expect(container.textContent).toContain("bb.sql.select");

    unmount();
  });

  test("expands row details in place with metadata and request/response cards", async () => {
    mocks.searchAuditLogs.mockResolvedValue({
      auditLogs: [
        create(AuditLogSchema, {
          name: "projects/orders/auditLogs/1",
          method: "/bytebase.v1.SQLService/Query",
          actor: "users/jordan@example.com",
          resource: "projects/orders/instances/hr-primary/databases/hr_prod_us",
          request: JSON.stringify({ statement: "SELECT * FROM salary LIMIT 100;" }),
          response: JSON.stringify({ results: [{ error: "permission denied" }] }),
          requestMetadata: { callerIp: "203.0.113.24" },
        }),
      ],
      nextPageToken: "",
    });

    const { container, render, unmount } = renderIntoContainer(
      <AuditLogTable parent="projects/orders" canExport={false} />
    );
    await render();
    await act(async () => {
      await Promise.resolve();
    });

    expect(container.textContent).toContain("jordan@example.com");
    expect(container.textContent).toContain("Query");
    expect(container.textContent).toContain("hr_prod_us");
    expect(container.textContent).toContain("audit-log.target.instance-meta");
    expect(container.textContent).not.toContain("203.0.113.24");

    const expandButton = container.querySelector(
      'button[aria-label="common.view-details"]'
    );
    await act(async () => {
      fireEvent.click(expandButton as HTMLButtonElement);
    });

    expect(container.textContent).toContain("/bytebase.v1.SQLService/Query");
    expect(container.textContent).toContain("203.0.113.24");
    expect(container.textContent).toContain("SELECT * FROM salary LIMIT 100;");
    expect(container.textContent).toContain("permission denied");

    unmount();
  });

  test("commits the matched actor option rather than raw display-name text on Enter", async () => {
    vi.useFakeTimers();
    seedActors();
    mocks.searchAuditLogs.mockResolvedValue({ auditLogs: [], nextPageToken: "" });

    const { container, render, unmount } = renderIntoContainer(
      <AuditLogTable parent="projects/-" canExport={false} />
    );
    await render();

    const input = await openActorMenu(container);
    await act(async () => {
      fireEvent.change(input, { target: { value: "Alice" } });
      await vi.advanceTimersByTimeAsync(DEBOUNCE_SEARCH_DELAY);
    });
    await act(async () => {
      fireEvent.keyDown(input, { key: "Enter" });
      await Promise.resolve();
    });

    expect(mocks.searchAuditLogs.mock.lastCall?.[0].filter).toContain(
      'actor == "users/alice@example.com"'
    );
    const reopened = await openActorMenu(container);
    expect((reopened as HTMLInputElement).value).toBe("");
    expect(screen.getByText(ACTORS.serviceAccount.name)).toBeInstanceOf(
      HTMLElement
    );

    unmount();
  });

  test("filters workspace logs by a fetched project and clears back to all projects", async () => {
    mocks.searchAuditLogs.mockResolvedValue({
      auditLogs: [],
      nextPageToken: "",
    });
    const { container, render, unmount } = renderIntoContainer(
      <AuditLogTable parent="projects/-" canExport={false} />
    );
    await render();
    expect(mocks.fetchProjectList).toHaveBeenCalledWith(
      expect.objectContaining({
        filter: { query: "", excludeDefault: false },
      })
    );
    const picker = screen.getByLabelText("audit-log.filter.all-projects");
    await act(async () => {
      fireEvent.click(picker);
    });
    await act(async () => {
      fireEvent.click(screen.getByText("Order processing"));
    });
    expect(mocks.searchAuditLogs.mock.lastCall?.[0].parent).toBe(
      "projects/orders"
    );
    await act(async () => {
      fireEvent.click(screen.getByText("common.clear"));
    });
    expect(mocks.searchAuditLogs.mock.lastCall?.[0].parent).toBe("projects/-");
    expect(container.textContent).toContain("audit-log.filter.all-projects");
    unmount();
  });

  test("ignores late failures from a superseded search", async () => {
    let rejectFirst!: (error: Error) => void;
    mocks.searchAuditLogs
      .mockImplementationOnce(
        () =>
          new Promise((_, reject) => {
            rejectFirst = reject;
          })
      )
      .mockResolvedValueOnce({
        auditLogs: [
          create(AuditLogSchema, {
            name: "projects/orders/auditLogs/1",
            actor: "users/current@example.com",
          }),
        ],
        nextPageToken: "",
      });
    const { container, render, unmount } = renderIntoContainer(
      <AuditLogTable parent="projects/orders" canExport={false} />
    );
    await render();
    expect(mocks.fetchProjectList).not.toHaveBeenCalled();
    await act(async () => {
      (mocks.onTimeRangeParamsChange.value as (params: unknown) => void)({
        query: "",
        scopes: [{ id: "created", value: "1000,2000" }],
      });
    });
    expect(container.textContent).toContain("current@example.com");
    await act(async () => {
      rejectFirst(new Error("outdated"));
    });
    expect(container.textContent).toContain("current@example.com");
    expect(container.textContent).not.toContain("list.load-failed");
    expect(mocks.pushNotification).not.toHaveBeenCalled();
    unmount();
  });

  test("retries a failed page with the same token but clears logs on permission loss", async () => {
    mocks.searchAuditLogs
      .mockResolvedValueOnce({
        auditLogs: [
          create(AuditLogSchema, {
            name: "projects/orders/auditLogs/1",
            actor: "users/current@example.com",
          }),
        ],
        nextPageToken: "page-two",
      })
      .mockRejectedValueOnce(new Error("temporary"))
      .mockRejectedValueOnce(new ConnectError("denied", Code.PermissionDenied));
    const { container, render, unmount } = renderIntoContainer(
      <AuditLogTable parent="projects/orders" canExport={false} />
    );
    await render();
    const more = screen.getByText("common.load-more");
    await act(async () => {
      fireEvent.click(more);
    });
    expect(container.textContent).toContain("current@example.com");
    expect(mocks.pushNotification).toHaveBeenCalledTimes(1);
    await act(async () => {
      fireEvent.click(more);
    });
    expect(
      mocks.searchAuditLogs.mock.calls.map(([req]) => req.pageToken)
    ).toEqual(["", "page-two", "page-two"]);
    expect(container.textContent).toContain("common.access-denied");
    expect(container.textContent).not.toContain("common.retry");
    expect(container.textContent).not.toContain("current@example.com");
    expect(mocks.pushNotification).toHaveBeenCalledTimes(1);
    unmount();
  });

  test("replaces stale rows with an error alert when a subsequent query fails", async () => {
    mocks.searchAuditLogs
      .mockResolvedValueOnce({
        auditLogs: [
          create(AuditLogSchema, {
            name: "projects/orders/auditLogs/1",
            method: "/bytebase.v1.SQLService/Query",
            actor: "users/jordan@example.com",
          }),
        ],
        nextPageToken: "",
      })
      .mockRejectedValueOnce(new Error("backend unavailable"));

    const { container, render, unmount } = renderIntoContainer(
      <AuditLogTable parent="projects/-" canExport={false} />
    );
    await render();
    expect(container.textContent).toContain("jordan@example.com");

    await act(async () => {
      (
        mocks.onTimeRangeParamsChange.value as (params: {
          query: string;
          scopes: Array<{ id: string; value: string }>;
        }) => void
      )({
        query: "",
        scopes: [{ id: "created", value: "1000,2000" }],
      });
    });

    expect(container.textContent).toContain("list.load-failed");
    expect(container.textContent).not.toContain("jordan@example.com");
    expect(container.querySelector("table")).toBeNull();
    expect(container.textContent).toContain("common.retry");

    unmount();
  });

  test("badges only the rows carrying MCP delegation provenance", async () => {
    mocks.searchAuditLogs.mockResolvedValue({
      auditLogs: [
        create(AuditLogSchema, {
          name: "auditLogs/1",
          method: "/bytebase.v1.SQLService/Query",
          actor: "users/agent@example.com",
          mcpDelegation: { correlationId: "corr-1" },
        }),
        create(AuditLogSchema, {
          name: "auditLogs/2",
          method: "/bytebase.v1.SQLService/Query",
          actor: "users/human@example.com",
        }),
      ],
      nextPageToken: "",
    });

    const { container, render, unmount } = renderIntoContainer(
      <AuditLogTable parent="projects/-" canExport={false} />
    );
    await render();
    await act(async () => {
      await Promise.resolve();
    });

    const rows = [...container.querySelectorAll("tbody tr")];
    expect(rows).toHaveLength(2);
    expect(rows[0].textContent).toContain("agent@example.com");
    expect(rows[0].textContent).toContain("audit-log.mcp.badge");
    expect(rows[1].textContent).toContain("human@example.com");
    expect(rows[1].textContent).not.toContain("audit-log.mcp.badge");

    unmount();
  });

  test("shows the external subject under a workload identity's actor", async () => {
    vi.useFakeTimers();
    mocks.searchAuditLogs.mockResolvedValue({
      auditLogs: [
        create(AuditLogSchema, {
          name: "auditLogs/1",
          method: "/bytebase.v1.ProjectService/UpdateProject",
          actor: "workloadIdentities/ci@workload.bytebase.com",
          federatedIdentity: {
            issuer: "https://token.actions.githubusercontent.com",
            subject: "repo:my-org/app:ref:refs/heads/main",
          },
        }),
        create(AuditLogSchema, {
          name: "auditLogs/2",
          method: "/bytebase.v1.ProjectService/UpdateProject",
          actor: "users/human@example.com",
        }),
      ],
      nextPageToken: "",
    });

    const { container, render, unmount } = renderIntoContainer(
      <AuditLogTable parent="projects/-" canExport={false} />
    );
    await render();
    await act(async () => {
      await Promise.resolve();
    });

    const rows = [...container.querySelectorAll("tbody tr")];
    expect(rows).toHaveLength(2);
    expect(rows[0].textContent).toContain("ci@workload.bytebase.com");
    expect(rows[0].textContent).toContain(
      "repo:my-org/app:ref:refs/heads/main"
    );
    expect(rows[1].textContent).not.toContain("repo:");

    // The issuer repeats on every row of one identity, so it lives in the
    // tooltip rather than the cell.
    expect(rows[0].textContent).not.toContain("token.actions");
    const subject = [...rows[0].querySelectorAll("span")].find(
      (el) => el.textContent === "repo:my-org/app:ref:refs/heads/main"
    );
    await act(async () => {
      subject?.dispatchEvent(new FocusEvent("focusin", { bubbles: true }));
      vi.advanceTimersByTime(100);
    });
    const overlay = document.getElementById("bb-react-layer-overlay");
    const pairs: Record<string, string> = {};
    for (const row of overlay?.querySelectorAll("div") ?? []) {
      const spans = row.querySelectorAll(":scope > span");
      if (spans.length === 2) {
        pairs[spans[0].textContent ?? ""] = spans[1].textContent ?? "";
      }
    }
    expect(pairs).toEqual({
      "audit-log.federated-identity.subject":
        "repo:my-org/app:ref:refs/heads/main",
      "audit-log.federated-identity.issuer":
        "https://token.actions.githubusercontent.com",
    });

    unmount();
  });

  test("a delegation whose every field is empty still badges the row", async () => {
    // Presence of the message is the marker: a pre-grant legacy session — a
    // plain web-session token at /mcp — stores no scope, resource, or client
    // ID, and must still be badged.
    mocks.searchAuditLogs.mockResolvedValue({
      auditLogs: [
        create(AuditLogSchema, {
          name: "auditLogs/1",
          method: "/bytebase.v1.SQLService/Query",
          actor: "users/agent@example.com",
          mcpDelegation: {},
        }),
      ],
      nextPageToken: "",
    });

    const { container, render, unmount } = renderIntoContainer(
      <AuditLogTable parent="projects/-" canExport={false} />
    );
    await render();
    await act(async () => {
      await Promise.resolve();
    });

    expect(container.textContent).toContain("audit-log.mcp.badge");

    unmount();
  });

  // Reads the tooltip as label -> value pairs rather than flat text, so a
  // field rendered under the wrong label fails instead of passing on
  // substring presence.
  const openTooltipFields = async (container: HTMLElement) => {
    // The Tooltip trigger wraps the Badge, so both spans carry the same
    // textContent; the first in document order is the trigger. focusin
    // bubbles, so either would open the tooltip.
    const trigger = [...container.querySelectorAll("span")].find(
      (el) => el.textContent === "audit-log.mcp.badge"
    );
    expect(trigger).toBeInstanceOf(HTMLSpanElement);
    await act(async () => {
      trigger?.dispatchEvent(new FocusEvent("focusin", { bubbles: true }));
      vi.advanceTimersByTime(100);
    });
    const overlay = document.getElementById("bb-react-layer-overlay");
    expect(overlay).toBeInstanceOf(HTMLDivElement);
    const pairs: Record<string, string> = {};
    for (const row of overlay?.querySelectorAll("div") ?? []) {
      const spans = row.querySelectorAll(":scope > span");
      if (spans.length === 2) {
        pairs[spans[0].textContent ?? ""] = spans[1].textContent ?? "";
      }
    }
    return { overlayText: overlay?.textContent ?? "", pairs };
  };

  test("the badge tooltip pairs each grant field with its own label", async () => {
    vi.useFakeTimers();
    // The ordinary grant-backed session: every field populated, including the
    // consented scope that decides read-only vs read-write.
    mocks.searchAuditLogs.mockResolvedValue({
      auditLogs: [
        create(AuditLogSchema, {
          name: "auditLogs/1",
          method: "/bytebase.v1.SQLService/Query",
          actor: "users/agent@example.com",
          mcpDelegation: {
            clientId: "bb_oauth_client",
            correlationId: "8b1f0a1e-corr",
            resource: "https://example.com/mcp",
            scope: "mcp:read-write",
          },
        }),
      ],
      nextPageToken: "",
    });

    const { container, render, unmount } = renderIntoContainer(
      <AuditLogTable parent="projects/-" canExport={false} />
    );
    await render();
    await act(async () => {
      await Promise.resolve();
    });

    const { overlayText, pairs } = await openTooltipFields(container);
    expect(overlayText).toContain("audit-log.mcp.origin");
    expect(pairs).toEqual({
      "audit-log.mcp.correlation-id": "8b1f0a1e-corr",
      "common.scope": "mcp:read-write",
      "common.resource": "https://example.com/mcp",
      "audit-log.mcp.client-id": "bb_oauth_client",
    });

    unmount();
  });

  test("the tooltip omits the fields a scope-omitting grant left empty", async () => {
    vi.useFakeTimers();
    // A client that omitted `scope` at consent — a steady-state population,
    // since discovery deliberately does not advertise the vocabulary until
    // P1b enforces it. See DelegatedGrant in backend/common/context.go.
    mocks.searchAuditLogs.mockResolvedValue({
      auditLogs: [
        create(AuditLogSchema, {
          name: "auditLogs/1",
          method: "/bytebase.v1.SQLService/Query",
          actor: "users/agent@example.com",
          mcpDelegation: {
            correlationId: "8b1f0a1e-corr",
            resource: "https://example.com/mcp",
          },
        }),
      ],
      nextPageToken: "",
    });

    const { container, render, unmount } = renderIntoContainer(
      <AuditLogTable parent="projects/-" canExport={false} />
    );
    await render();
    await act(async () => {
      await Promise.resolve();
    });

    const { overlayText, pairs } = await openTooltipFields(container);
    expect(overlayText).toContain("audit-log.mcp.origin");
    expect(pairs).toEqual({
      "audit-log.mcp.correlation-id": "8b1f0a1e-corr",
      "common.resource": "https://example.com/mcp",
    });
    expect(overlayText).not.toContain("common.scope");
    expect(overlayText).not.toContain("audit-log.mcp.client-id");

    unmount();
  });
});
