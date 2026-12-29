// @vitest-environment node
import { create } from "@bufbuild/protobuf";
import { describe, expect, test } from "vitest";
import {
  MCPSetting_Capability,
  MCPSetting_Customized_Row,
  MCPSettingSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import {
  isMCPMode,
  isServingMode,
  MCP_CAPABILITY_CHOICES,
  mcpModeKey,
  readConsentCeiling,
} from "./mcpPolicy";

describe("MCP_CAPABILITY_CHOICES", () => {
  // This list is the bundle's copy of the gate's serving table
  // (mcpServingClasses, backend/api/auth/mcp_ceiling.go), and it decides two things:
  // which ceilings the settings radio offers, and which ones the consent page
  // will disclose. A capability a release adds to the enum and forgets here
  // ships a settings page that cannot select it and a consent page that
  // withholds Allow on every workspace using it. Nothing on the Go side notices
  // a TypeScript omission, so the generated enum is the counterpart to check.
  test("covers every capability the enum offers", () => {
    const declared = Object.values(MCPSetting_Capability).filter(
      (value): value is MCPSetting_Capability => typeof value === "number"
    );
    // 0 is the absence of a ceiling, not a ceiling. The reserved 2 needs no
    // exclusion: a reserved number generates no enum member.
    const selectable = declared.filter(
      (value) => value !== MCPSetting_Capability.CAPABILITY_UNSPECIFIED
    );
    expect([...MCP_CAPABILITY_CHOICES].sort((a, b) => a - b)).toEqual(
      selectable.sort((a, b) => a - b)
    );
  });
});

describe("isMCPMode", () => {
  test("accepts only selectable capabilities", () => {
    expect(isMCPMode(MCPSetting_Capability.DISABLED)).toBe(true);
    expect(isMCPMode(MCPSetting_Capability.READ_ONLY)).toBe(true);
    expect(isMCPMode(MCPSetting_Capability.READ_WRITE)).toBe(true);
    expect(isMCPMode(MCPSetting_Capability.CAPABILITY_UNSPECIFIED)).toBe(false);
    expect(isMCPMode(2 as MCPSetting_Capability)).toBe(false);
    expect(isMCPMode(99 as MCPSetting_Capability)).toBe(false);
  });
});

const settingWith = (capability: number) =>
  create(MCPSettingSchema, { capability });

describe("readConsentCeiling", () => {
  test("no response is the policy being unknown, not absent", () => {
    expect(readConsentCeiling(undefined)).toEqual({ kind: "unknown" });
  });

  test("a served ceiling carries the mode", () => {
    expect(
      readConsentCeiling(settingWith(MCPSetting_Capability.READ_WRITE))
    ).toEqual({
      kind: "mode",
      mode: MCPSetting_Capability.READ_WRITE,
    });
  });

  test("disabled is a policy, so it reaches its own screen", () => {
    // Not undisclosable: an admin turned MCP off, which is a decision this page
    // can name and the one refusing ceiling with a screen of its own.
    expect(
      readConsentCeiling(settingWith(MCPSetting_Capability.DISABLED))
    ).toEqual({
      kind: "mode",
      mode: MCPSetting_Capability.DISABLED,
    });
  });

  // The three ways a stored ceiling reaches this page without a name for it.
  // They differed once, by whether the server's serving table carried a row;
  // the remedy the page prints now names both repairs, so they are one state.
  test.each([
    [
      "a value nothing could resolve",
      MCPSetting_Capability.CAPABILITY_UNSPECIFIED,
    ],
    ["the reserved tier", 2],
    ["a tier a newer release wrote", 5],
  ])("%s is undisclosable", (_label, capability) => {
    expect(readConsentCeiling(settingWith(capability))).toEqual({
      kind: "undisclosable",
    });
  });
});

describe("readConsentCeiling with a list of rows", () => {
  const { READ_ONLY, READ_WRITE, CUSTOMIZED } = MCPSetting_Capability;
  const { READ_WORKSPACE, PROPOSE_CHANGES } = MCPSetting_Customized_Row;
  const newer = 999 as MCPSetting_Customized_Row;
  const withRows = (
    capability: MCPSetting_Capability,
    allowedRows?: MCPSetting_Customized_Row[]
  ) =>
    readConsentCeiling(
      create(MCPSettingSchema, {
        capability,
        customized: allowedRows && { allowedRows },
      })
    );

  test("rows this page can name are disclosed", () => {
    expect(withRows(CUSTOMIZED, [READ_WORKSPACE, PROPOSE_CHANGES])).toEqual({
      kind: "mode",
      mode: CUSTOMIZED,
    });
  });

  test.each([
    ["Customized with no list", CUSTOMIZED, undefined],
    ["Customized with an empty list", CUSTOMIZED, []],
    ["Customized with a newer row", CUSTOMIZED, [READ_WORKSPACE, newer]],
    ["Read-only with a newer row", READ_ONLY, [READ_WORKSPACE, newer]],
    ["Read-write with a newer row", READ_WRITE, [READ_WORKSPACE, newer]],
  ])("%s is undisclosable", (_label, capability, rows) => {
    expect(withRows(capability, rows)).toEqual({ kind: "undisclosable" });
  });
});

// The predicate answers "is there a session to describe" once, including for
// the value a mode holds before anyone has picked one.
describe("isServingMode", () => {
  test("admits exactly the ceilings that serve a session", () => {
    expect(isServingMode(MCPSetting_Capability.READ_ONLY)).toBe(true);
    expect(isServingMode(MCPSetting_Capability.READ_WRITE)).toBe(true);
    expect(isServingMode(MCPSetting_Capability.DISABLED)).toBe(false);
  });

  test("refuses the values that are not a ceiling at all", () => {
    expect(isServingMode(undefined)).toBe(false);
    expect(isServingMode(MCPSetting_Capability.CAPABILITY_UNSPECIFIED)).toBe(
      false
    );
    // The reserved 2, and anything a newer release writes.
    expect(isServingMode(2 as MCPSetting_Capability)).toBe(false);
    expect(isServingMode(99 as MCPSetting_Capability)).toBe(false);
  });
});

describe("mcpModeKey", () => {
  test("builds the locale key each mode's copy is stored under", () => {
    expect(mcpModeKey(MCPSetting_Capability.READ_WRITE, "title")).toBe(
      "settings.mcp.policy.mode.read-write.title"
    );
    expect(mcpModeKey(MCPSetting_Capability.DISABLED, "best-for")).toBe(
      "settings.mcp.policy.mode.disabled.best-for"
    );
  });
});
