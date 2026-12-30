import { create } from "@bufbuild/protobuf";
import { DurationSchema, timestampFromMs } from "@bufbuild/protobuf/wkt";
import {
  cleanup,
  fireEvent,
  render,
  screen,
  within,
} from "@testing-library/react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, describe, expect, test, vi } from "vitest";
import {
  TIMESTAMP_COLUMN_MIN_WIDTH,
  TIMESTAMP_COLUMN_WIDTH,
} from "@/components/timestampColumn";
import { distributeColumnWidths } from "@/hooks/useColumnWidths";
import {
  shownTimestampInstants,
  shownTimestampModes,
  shownTimestampTruncates,
} from "@/test-utils/humanizeTs";
import {
  AccessGrant_Status,
  AccessGrantSchema,
} from "@/types/proto-es/v1/access_grant_service_pb";
import { ApprovalStatus } from "@/types/proto-es/v1/common_pb";
import { IssueSchema } from "@/types/proto-es/v1/issue_service_pb";
import { getAccessGrantDisplayStatusText } from "@/utils/accessGrant";

vi.mock("@/hooks/useMediaQuery", () => ({
  useMediaQuery: () => false,
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
  initReactI18next: { type: "3rdParty", init: () => {} },
}));

vi.mock("@/components/HumanizeTs", async () => ({
  ...(await import("@/test-utils/humanizeTs")).humanizeTsStub(),
}));

import {
  AccessGrantRow,
  AccessGrantsTable,
  grantColumns,
} from "./AccessGrantsTable";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

afterEach(cleanup);

describe("AccessGrantsTable", () => {
  const grants = [
    create(AccessGrantSchema, {
      name: "projects/p1/accessGrants/2",
      creator: "users/zoe@example.com",
      status: AccessGrant_Status.ACTIVE,
      query: "SELECT 2",
    }),
    create(AccessGrantSchema, {
      name: "projects/p1/accessGrants/1",
      creator: "users/alice@example.com",
      status: AccessGrant_Status.ACTIVE,
      query: "SELECT 1",
    }),
  ];

  test("shows pending duration, permissions and the full scope independently of the query", async () => {
    const pending = create(AccessGrantSchema, {
      ...grants[0],
      status: AccessGrant_Status.PENDING,
      targets: ["one", "two", "three"].map(
        (name) => "instances/demo/databases/" + name
      ),
      unmask: true,
      export: true,
      expiration: {
        case: "ttl",
        value: create(DurationSchema, { seconds: 3600n }),
      },
    });
    const { rerender } = render(<AccessGrantsTable rows={[pending]} />);
    expect(
      screen.getByText("issue.access-grant.duration-after-approval")
    ).toBeVisible();
    expect(screen.getByText("sql-editor.grant-type-unmask")).toBeVisible();
    expect(screen.getByText("sql-editor.grant-type-export")).toBeVisible();
    expect(screen.getByText(pending.query)).toBeVisible();
    fireEvent.click(
      screen.getByRole("button", { name: "common.databases (3)" })
    );
    expect(await screen.findByText("three")).toBeVisible();
    rerender(
      <AccessGrantsTable
        rows={[pending]}
        issueByGrantName={
          new Map([
            [
              pending.name,
              create(IssueSchema, { approvalStatus: ApprovalStatus.REJECTED }),
            ],
          ])
        }
      />
    );
    expect(
      screen.getByText(getAccessGrantDisplayStatusText("REJECTED"))
    ).toBeVisible();
    expect(
      screen.queryByText("issue.access-grant.duration-after-approval")
    ).toBeNull();
  });

  test("distinguishes expired access from active access using the actual deadline", () => {
    const rows = grants.map((grant, i) =>
      create(AccessGrantSchema, {
        ...grant,
        expiration: {
          case: "expireTime",
          value: timestampFromMs(Date.now() + (i ? -60000 : 60000)),
        },
      })
    );
    render(<AccessGrantsTable rows={rows} />);
    for (const status of ["ACTIVE", "EXPIRED"] as const)
      expect(
        screen.getByText(getAccessGrantDisplayStatusText(status))
      ).toBeVisible();
  });

  test("delegates sorting without rearranging controlled rows", () => {
    const onSort = vi.fn();
    const view = render(
      <AccessGrantsTable
        rows={grants}
        onSort={onSort}
        sortKey="creator"
        sortDir="desc"
      />
    );
    fireEvent.click(
      screen.getByRole("columnheader", { name: "common.creator" })
    );
    expect(onSort).toHaveBeenCalledExactlyOnceWith("creator");
    expect(
      screen
        .getAllByRole("row")
        .slice(1)
        .map((row) => row.querySelectorAll("td")[1].textContent)
    ).toEqual(["zoe@example.com", "alice@example.com"]);
    view.rerender(
      <AccessGrantsTable
        rows={[grants[1], grants[0]]}
        onSort={onSort}
        sortKey="creator"
        sortDir="asc"
      />
    );
    expect(screen.getAllByRole("row")[1]).toHaveTextContent(
      "alice@example.com"
    );
  });

  test("keeps resizing available without pretending to sort a partial result", () => {
    render(<AccessGrantsTable rows={grants} />);
    const table = screen.getByRole("table");
    const header = screen.getByRole("columnheader", { name: "common.status" });
    const handle = header.querySelector("div")!;
    fireEvent.mouseDown(handle, { clientX: 100 });
    fireEvent.mouseMove(document, { clientX: 180 });
    fireEvent.mouseUp(document);
    expect(table.querySelector("col")).toHaveStyle({ width: "240px" });
    expect(table.parentElement).toHaveClass("overflow-x-auto");
    expect(
      screen.queryByRole("button", { name: "common.more" })
    ).not.toBeInTheDocument();
    expect(
      screen
        .getByRole("columnheader", { name: "common.creator" })
        .querySelector("svg")
    ).toBeNull();
  });

  test("gives a caller action slot its own fixed column without native lifecycle actions", () => {
    render(
      <AccessGrantsTable
        rows={[grants[0]]}
        canRevoke
        onRevoke={vi.fn()}
        actionsWidth={224}
        renderActions={(grant, { status }) => (
          <button type="button">
            {grant.query}: {status}
          </button>
        )}
      />
    );
    const table = screen.getByRole("table");
    expect(table.querySelector("col:last-child")).toHaveStyle({
      width: "224px",
    });
    const row = screen.getAllByRole("row")[1];
    expect(
      within(row.querySelector("td:last-child")!).getByRole("button", {
        name: "SELECT 2: ACTIVE",
      })
    ).toBeVisible();
    expect(
      screen.queryByRole("button", { name: "common.more" })
    ).not.toBeInTheDocument();
  });
});

describe("grantColumns", () => {
  const columns = grantColumns((key) => key);
  const at = (key: string) => columns.findIndex((column) => column.key === key);
  const preferred = columns.reduce((sum, c) => sum + c.defaultWidth, 0);
  const floors = columns.reduce(
    (sum, c) => sum + (c.resizable === false ? c.defaultWidth : c.minWidth),
    0
  );
  const full = (widths: number[], key: string) =>
    widths[at(key)] === columns[at(key)].defaultWidth;
  const floored = (widths: number[], key: string) =>
    widths[at(key)] === columns[at(key)].minWidth;

  test("reads status, creator, databases, statement, expiry, creation, then actions", () => {
    expect(columns.map((column) => column.key)).toEqual([
      "status",
      "creator",
      "databases",
      "statement",
      "expiration",
      "created",
      "actions",
    ]);
  });

  test("opens both dates whole once the table holds every column", () => {
    for (const width of [preferred, preferred + 300]) {
      const widths = distributeColumnWidths(columns, width);
      expect(widths[at("created")]).toBe(TIMESTAMP_COLUMN_WIDTH.operational);
      expect(widths[at("expiration")]).toBe(TIMESTAMP_COLUMN_WIDTH.operational);
    }
  });

  test("gives way dates first, then statement, then creator, then databases", () => {
    for (let width = floors; width < preferred; width++) {
      const widths = distributeColumnWidths(columns, width);
      expect(widths.reduce((sum, w) => sum + w, 0)).toBe(width);
      columns.forEach((column, i) => {
        expect(widths[i]).toBeGreaterThanOrEqual(column.minWidth);
      });
      if (!full(widths, "statement")) {
        expect(
          floored(widths, "created") && floored(widths, "expiration")
        ).toBe(true);
      }
      if (!full(widths, "creator")) {
        expect(floored(widths, "statement")).toBe(true);
      }
      if (!full(widths, "databases")) {
        expect(floored(widths, "creator")).toBe(true);
      }
      if (!full(widths, "status")) {
        expect(floored(widths, "databases")).toBe(true);
      }
    }
  });

  test("floors both dates at the timestamp minimum", () => {
    expect(columns[at("created")].minWidth).toBe(TIMESTAMP_COLUMN_MIN_WIDTH);
    expect(columns[at("expiration")].minWidth).toBe(TIMESTAMP_COLUMN_MIN_WIDTH);
  });

  test("keeps compact row actions at their usable width while other columns yield", () => {
    for (const width of [floors - 100, floors, preferred, preferred + 300]) {
      expect(distributeColumnWidths(columns, width)[at("actions")]).toBe(112);
    }
  });
});

describe("AccessGrantRow", () => {
  const roots: ReturnType<typeof createRoot>[] = [];
  afterEach(() => {
    for (const root of roots.splice(0)) {
      act(() => root.unmount());
    }
  });

  test("puts each cell under its own column", () => {
    const columns = grantColumns((key) => key);
    const container = document.createElement("div");
    const root = createRoot(container);
    roots.push(root);
    const nowMs = Date.now();
    const createdMs = nowMs - 60_000;
    const expiresMs = nowMs + 86_400_000;
    act(() =>
      root.render(
        <table>
          <tbody>
            <AccessGrantRow
              columns={columns}
              grant={create(AccessGrantSchema, {
                name: "projects/p1/accessGrants/1",
                creator: "users/alice@example.com",
                status: AccessGrant_Status.ACTIVE,
                query: "SELECT secret FROM vault",
                createTime: timestampFromMs(createdMs),
                expiration: {
                  case: "expireTime",
                  value: timestampFromMs(expiresMs),
                },
              })}
              canActivate={false}
              canRevoke={true}
              onActivate={() => {}}
              onRevoke={() => {}}
            />
          </tbody>
        </table>
      )
    );

    const cells = Array.from(container.querySelectorAll("td"));
    const cell = (key: string) =>
      cells[columns.findIndex((column) => column.key === key)];
    expect(cells).toHaveLength(columns.length);
    expect(cell("status").textContent).toBe(
      getAccessGrantDisplayStatusText("ACTIVE")
    );
    expect(cell("creator").textContent).toBe("alice@example.com");
    expect(cell("databases").textContent).toBe("-");
    expect(cell("statement").textContent).toBe("SELECT secret FROM vault");
    expect(shownTimestampInstants(cell("expiration"))).toEqual([
      String(expiresMs),
    ]);
    expect(shownTimestampInstants(cell("created"))).toEqual([
      String(createdMs),
    ]);
    expect(
      within(cell("actions")).getByRole("button", { name: "common.more" })
    ).toBeInstanceOf(HTMLButtonElement);
    expect(cell("actions").textContent).not.toContain(
      "sql-editor.revoke-access"
    );
  });

  test("dates a grant's creation and expiry in one form, each fitting its box", () => {
    const container = document.createElement("div");
    const root = createRoot(container);
    roots.push(root);
    act(() =>
      root.render(
        <table>
          <tbody>
            <AccessGrantRow
              columns={grantColumns((key) => key)}
              grant={create(AccessGrantSchema, {
                name: "projects/p1/accessGrants/1",
                createTime: timestampFromMs(1_000),
                expiration: {
                  case: "expireTime",
                  value: timestampFromMs(2_000),
                },
              })}
              canActivate={false}
              canRevoke={false}
              onActivate={() => {}}
              onRevoke={() => {}}
            />
          </tbody>
        </table>
      )
    );

    expect(shownTimestampModes(container)).toEqual([
      "operational",
      "operational",
    ]);
    expect(shownTimestampTruncates(container)).toEqual([true, true]);
  });
});
