import {
  Eye,
  type LucideIcon,
  PencilLine,
  SlidersHorizontal,
  Unplug,
} from "lucide-react";
import type { BadgeProps } from "@/components/ui/badge";
import {
  type MCPSetting,
  MCPSetting_Capability,
} from "@/types/proto-es/v1/setting_service_pb";
import { MCP_CAPABILITY_ROWS } from "./mcpCapabilityRows";

export type MCPMode =
  | MCPSetting_Capability.DISABLED
  | MCPSetting_Capability.READ_ONLY
  | MCPSetting_Capability.READ_WRITE
  | MCPSetting_Capability.CUSTOMIZED;

/**
 * A mode that admits MCP sessions. Anything describing what a session may do —
 * the capability ladder, the consent disclosure — takes this rather than
 * MCPMode, so "there is a session to describe" is checked by the compiler
 * instead of by a comparison at each call site.
 */
export type MCPServingMode =
  | MCPSetting_Capability.READ_ONLY
  | MCPSetting_Capability.READ_WRITE
  | MCPSetting_Capability.CUSTOMIZED;

/**
 * How a mode identifies itself wherever it appears: the locale-key stem, the
 * glyph, and the chip variant. One row per mode rather than parallel tables;
 * `MCPModeBadge` is what renders it, and says why. The variant is the only
 * place a mode's color appears — the selector cards stay neutral so the accent
 * keeps meaning "selected".
 */
export const MCP_MODE_PRESENTATION: Record<
  MCPMode,
  { key: string; icon: LucideIcon; badge: BadgeProps["variant"] }
> = {
  [MCPSetting_Capability.DISABLED]: {
    key: "disabled",
    icon: Unplug,
    badge: "destructive",
  },
  [MCPSetting_Capability.READ_ONLY]: {
    key: "read-only",
    icon: Eye,
    badge: "success",
  },
  [MCPSetting_Capability.READ_WRITE]: {
    key: "read-write",
    icon: PencilLine,
    badge: "warning",
  },
  [MCPSetting_Capability.CUSTOMIZED]: {
    key: "customized",
    icon: SlidersHorizontal,
    badge: "default",
  },
};

/**
 * The ceilings an admin picks between: the fixed ones from least to most
 * capable, then the one they fill in. The bundle's copy of the serving table
 * the gate evaluates (`mcpServingClasses`, backend/api/auth/mcp_ceiling.go).
 */
export const MCP_CAPABILITY_CHOICES: readonly MCPMode[] = [
  MCPSetting_Capability.DISABLED,
  MCPSetting_Capability.READ_ONLY,
  MCPSetting_Capability.READ_WRITE,
  MCPSetting_Capability.CUSTOMIZED,
];

export const isMCPMode = (
  capability: MCPSetting_Capability
): capability is MCPMode =>
  MCP_CAPABILITY_CHOICES.some((choice) => choice === capability);

/**
 * Whether a mode admits MCP sessions at all.
 *
 * Stated by the modes it admits rather than as "not Disabled", because the
 * caller's mode is often not yet chosen: an unreadable stored ceiling leaves
 * the editor with no pick, and a negation would count that absence as serving.
 */
export const isServingMode = (
  capability: MCPSetting_Capability | undefined
): capability is MCPServingMode =>
  capability === MCPSetting_Capability.READ_ONLY ||
  capability === MCPSetting_Capability.READ_WRITE ||
  capability === MCPSetting_Capability.CUSTOMIZED;

/** The locale keys a mode's strings are stored under, built in one place. */
export const mcpModeKey = (
  mode: MCPMode,
  part: "title" | "caption" | "best-for"
): string =>
  `settings.mcp.policy.mode.${MCP_MODE_PRESENTATION[mode].key}.${part}`;

/**
 * What the consent page can truthfully tell someone about to approve a client.
 *
 * Only `mode` is a policy it can disclose. The other two are the ways it can
 * fail to hold one, kept apart because the remedy differs: retry, or reload and
 * then find an admin (BOT-106).
 */
export type ConsentCeiling =
  /**
   * The disclosable policy: the mode already narrowed to one this bundle can
   * name. The response itself does not travel, so no consumer can re-derive the
   * mode from it and reach a different answer.
   */
  | { kind: "mode"; mode: MCPMode }
  /** Actuator info did not provide a policy. The policy is not known to be anything. */
  | { kind: "unknown" }
  /** A policy this build cannot name in full, whatever wrote it. */
  | { kind: "undisclosable" };

/**
 * Reads the MCP setting in actuator info — or its absence — into that state.
 *
 * The check is local and total: a capability this bundle can name is one it has
 * copy for. That covers a value nothing resolved (CAPABILITY_UNSPECIFIED), the
 * reserved 2, and a tier a newer release wrote, without asking the server which
 * of the three it is. The server lists the rows in force under every mode, so a
 * row a newer release added is caught the same way.
 */
export const readConsentCeiling = (
  setting: MCPSetting | undefined
): ConsentCeiling => {
  if (!setting) {
    return { kind: "unknown" };
  }
  if (!isMCPMode(setting.capability)) {
    return { kind: "undisclosable" };
  }
  const rows = setting.customized?.allowedRows ?? [];
  if (
    (setting.capability === MCPSetting_Capability.CUSTOMIZED &&
      rows.length === 0) ||
    rows.some((row) => !MCP_CAPABILITY_ROWS.some(({ value }) => value === row))
  ) {
    return { kind: "undisclosable" };
  }
  return { kind: "mode", mode: setting.capability };
};
