// @vitest-environment node
import { describe, expect, test } from "vitest";
import {
  MCPSetting_Capability,
  MCPSetting_Customized_Row,
} from "@/types/proto-es/v1/setting_service_pb";
import {
  MCP_CAPABILITY_CATEGORIES,
  MCP_CAPABILITY_GROUPS,
  MCP_CAPABILITY_ROWS,
  type MCPCapabilityRowId,
  missingRows,
  servedRows,
} from "./mcpCapabilityRows";
import {
  isServingMode,
  MCP_CAPABILITY_CHOICES,
  type MCPMode,
} from "./mcpPolicy";

describe("mcpCapabilityRows", () => {
  test("every fixed mode serves a prefix of the list", () => {
    for (const mode of [
      MCPSetting_Capability.DISABLED,
      MCPSetting_Capability.READ_ONLY,
      MCPSetting_Capability.READ_WRITE,
    ] as const) {
      const served = servedRows(mode);
      expect(served).toEqual(MCP_CAPABILITY_ROWS.slice(0, served.length));
    }
  });

  test("the served set grows with the mode and never shrinks a read row", () => {
    expect(servedRows(MCPSetting_Capability.DISABLED)).toHaveLength(0);
    expect(
      servedRows(MCPSetting_Capability.READ_ONLY).map((row) => row.id)
    ).toEqual([
      "read-schemas",
      "run-queries",
      "read-changes",
      "read-workspace",
      "read-audit-log",
      "read-policies",
    ]);
    expect(
      servedRows(MCPSetting_Capability.READ_WRITE).map((row) => row.id)
    ).toEqual([
      "read-schemas",
      "run-queries",
      "read-changes",
      "read-workspace",
      "read-audit-log",
      "read-policies",
      "run-statements",
      "export",
      "saved-queries",
      "propose",
      "roll-out",
      "approve",
      "request-access",
      "data-access",
      "instances",
      "databases",
      "projects",
      "accounts",
      "workspace-settings",
      "connected-services",
      "users",
      "custom-roles",
      "sign-in",
      "change-policies",
      "data-policies",
    ]);
  });

  test("rows run reads first, then by category in the design's order", () => {
    const rank = (row: (typeof MCP_CAPABILITY_ROWS)[number]) => [
      row.tier === "read" ? 0 : 1,
      MCP_CAPABILITY_CATEGORIES.indexOf(row.category),
    ];
    const ranks = MCP_CAPABILITY_ROWS.map(rank);
    const sorted = [...ranks].sort((a, b) => a[0] - b[0] || a[1] - b[1]);
    expect(ranks).toEqual(sorted);
    expect(MCP_CAPABILITY_CATEGORIES).toEqual([
      "databases",
      "changes",
      "workspace",
      "policies",
    ]);
  });

  test("the groups hold every row once, and count what a mode serves", () => {
    const groups = (mode: MCPMode) =>
      MCP_CAPABILITY_GROUPS.map((group) => [
        group.id,
        group.rows.filter((row) => servedRows(mode).includes(row)).length,
        group.rows.length,
      ]);
    expect(groups(MCPSetting_Capability.READ_ONLY)).toEqual([
      ["databases", 2, 5],
      ["changes", 1, 6],
      ["workspace", 3, 14],
    ]);
    expect(groups(MCPSetting_Capability.READ_WRITE)).toEqual([
      ["databases", 5, 5],
      ["changes", 6, 6],
      ["workspace", 14, 14],
    ]);
    expect(
      new Set(MCP_CAPABILITY_GROUPS.flatMap((group) => group.rows)).size
    ).toBe(MCP_CAPABILITY_ROWS.length);
  });

  // isServingMode gates the ladder and the consent routing, and is the one mode
  // predicate the compiler does not force: another serving mode breaks SERVES
  // and MCP_MODE_PRESENTATION, but leaves this answering "false" and sending the
  // session to the Disabled consent screen.
  test("a mode serves a session exactly when it serves a row", () => {
    for (const mode of MCP_CAPABILITY_CHOICES) {
      expect(isServingMode(mode), String(mode)).toBe(
        servedRows(mode, [MCPSetting_Customized_Row.READ_WORKSPACE]).length > 0
      );
    }
  });

  test("read-only serves no write row, so no write tag can appear under it", () => {
    expect(
      servedRows(MCPSetting_Capability.READ_ONLY).filter(
        (row) => row.tier === "write"
      )
    ).toEqual([]);
  });

  test("Customized serves the picked rows, in list order", () => {
    expect(
      servedRows(MCPSetting_Capability.CUSTOMIZED, [
        MCPSetting_Customized_Row.PROPOSE_CHANGES,
        MCPSetting_Customized_Row.READ_WORKSPACE,
        MCPSetting_Customized_Row.RUN_READ_ONLY_QUERIES,
        99 as MCPSetting_Customized_Row,
      ]).map((row) => row.id)
    ).toEqual(["run-queries", "read-workspace", "propose"]);
    expect(servedRows(MCPSetting_Capability.CUSTOMIZED)).toEqual([]);
  });

  // The API sends the list back after a change of mode, and it allows nothing
  // there.
  test("a kept list does not change what another mode serves", () => {
    expect(
      servedRows(MCPSetting_Capability.READ_ONLY, [
        MCPSetting_Customized_Row.PROPOSE_CHANGES,
      ])
    ).toEqual(servedRows(MCPSetting_Capability.READ_ONLY));
  });

  test("every row the API has is on the page once", () => {
    const declared = Object.values(MCPSetting_Customized_Row).filter(
      (value): value is MCPSetting_Customized_Row =>
        typeof value === "number" &&
        value !== MCPSetting_Customized_Row.ROW_UNSPECIFIED
    );
    expect(
      MCP_CAPABILITY_ROWS.map((row) => row.value).sort((a, b) => a - b)
    ).toEqual(declared.sort((a, b) => a - b));
  });

  // The works-with table of docs/design/mcp-customized-mode.md.
  test("each row names the rows it works with that are off", () => {
    const needs: Partial<Record<MCPCapabilityRowId, MCPCapabilityRowId[]>> = {
      "run-queries": ["read-schemas"],
      "run-statements": ["run-queries"],
      export: ["run-queries"],
      "saved-queries": ["run-queries"],
      propose: ["read-changes"],
      "roll-out": ["read-changes"],
      approve: ["read-changes"],
      "request-access": ["read-changes"],
      "data-access": ["read-changes", "read-policies"],
      accounts: ["read-policies"],
      "workspace-settings": ["read-policies"],
      "connected-services": ["read-policies"],
      users: ["read-policies"],
      "custom-roles": ["read-policies"],
      "sign-in": ["read-policies"],
      "change-policies": ["read-policies"],
      "data-policies": ["read-policies"],
    };
    for (const row of MCP_CAPABILITY_ROWS) {
      expect(
        missingRows(row, [row]).map(({ id }) => id),
        row.id
      ).toEqual(needs[row.id] ?? []);
      expect(missingRows(row, MCP_CAPABILITY_ROWS), row.id).toEqual([]);
    }
  });

  test("row ids are unique, so a row cannot key another row's copy", () => {
    const ids = MCP_CAPABILITY_ROWS.map((row) => row.id);
    expect(new Set(ids).size).toBe(ids.length);
  });
});
