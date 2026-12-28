import type { MCPMode } from "@/components/mcp/mcpPolicy";
import {
  MCPSetting_Capability,
  MCPSetting_Customized_Row as Row,
} from "@/types/proto-es/v1/setting_service_pb";

/**
 * The two tiers a capability row can belong to. They are the product's words
 * for the READ and WRITE method classes the gate serves (`mcpServingClasses`,
 * backend/api/auth/mcp_ceiling.go). A fixed mode serves whole tiers, and
 * Customized serves the rows the admin picked.
 */
export type MCPCapabilityTier = "read" | "write";

/**
 * The categories, in list order. A row's category comes from the two questions
 * in D16 of docs/design/mcp-capability-ladder.md.
 */
export const MCP_CAPABILITY_CATEGORIES = [
  "databases",
  "changes",
  "workspace",
  "policies",
] as const;

export type MCPCapabilityCategory = (typeof MCP_CAPABILITY_CATEGORIES)[number];

/**
 * The rows, by the id their copy is keyed under. A union rather than `string`
 * so the table and its consumers cannot drift to an id nothing else knows.
 * Locale coverage is not checked: these keys are built from the id, so a row
 * with no copy renders the raw key.
 */
export type MCPCapabilityRowId =
  | "read-schemas"
  | "run-queries"
  | "read-changes"
  | "read-workspace"
  | "read-audit-log"
  | "read-policies"
  | "run-statements"
  | "export"
  | "saved-queries"
  | "propose"
  | "roll-out"
  | "approve"
  | "request-access"
  | "data-access"
  | "instances"
  | "databases"
  | "projects"
  | "accounts"
  | "workspace-settings"
  | "connected-services"
  | "users"
  | "custom-roles"
  | "sign-in"
  | "change-policies"
  | "data-policies";

export interface MCPCapabilityRow {
  /** Keys the row's title under `settings.mcp.ladder.row.<id>.title`. */
  readonly id: MCPCapabilityRowId;
  /** The row in a Customized policy's stored list. */
  readonly value: Row;
  readonly tier: MCPCapabilityTier;
  readonly category: MCPCapabilityCategory;
  /**
   * The rows it does little without. The policy page advises on them and the
   * server never requires them.
   */
  readonly worksWith?: readonly MCPCapabilityRowId[];
}

/**
 * One ordered list in which every fixed mode is a prefix: read rows first, then
 * write rows, each tier in category order.
 *
 * Between them the rows, titles with their docs sub-items, claim to cover every
 * READ and WRITE method, and nothing checks that: a method annotated into either
 * class is served the moment it is annotated, whether or not a row names it.
 * Which methods each row stands for is NOT here. Reclassifying an RPC means
 * rereading the row table in docs/design/mcp-capability-ladder.md and updating
 * it in the same change.
 *
 * `run-statements` is the one row backed by no method: it names the statement
 * clamp (`mcp_sql_clamp.go`) that Read-write lifts, which is a real difference
 * between the modes that no method name shows. What no mode serves is not a row;
 * `MCPCapabilityList` renders it last, under its own heading.
 */
export const MCP_CAPABILITY_ROWS: readonly MCPCapabilityRow[] = [
  {
    id: "read-schemas",
    value: Row.READ_SCHEMAS,
    tier: "read",
    category: "databases",
  },
  {
    id: "run-queries",
    value: Row.RUN_READ_ONLY_QUERIES,
    tier: "read",
    category: "databases",
    worksWith: ["read-schemas"],
  },
  {
    id: "read-changes",
    value: Row.READ_CHANGES,
    tier: "read",
    category: "changes",
  },
  {
    id: "read-workspace",
    value: Row.READ_WORKSPACE,
    tier: "read",
    category: "workspace",
  },
  {
    id: "read-audit-log",
    value: Row.READ_AUDIT_LOG,
    tier: "read",
    category: "workspace",
  },
  {
    id: "read-policies",
    value: Row.READ_POLICIES,
    tier: "read",
    category: "policies",
  },
  {
    id: "run-statements",
    value: Row.RUN_DML_DDL,
    tier: "write",
    category: "databases",
    worksWith: ["run-queries"],
  },
  {
    id: "export",
    value: Row.EXPORT_QUERY_RESULTS,
    tier: "write",
    category: "databases",
    worksWith: ["run-queries"],
  },
  {
    id: "saved-queries",
    value: Row.MANAGE_SAVED_QUERIES,
    tier: "write",
    category: "databases",
    worksWith: ["run-queries"],
  },
  {
    id: "propose",
    value: Row.PROPOSE_CHANGES,
    tier: "write",
    category: "changes",
    worksWith: ["read-changes"],
  },
  {
    id: "roll-out",
    value: Row.ROLL_OUT_CHANGES,
    tier: "write",
    category: "changes",
    worksWith: ["read-changes"],
  },
  {
    id: "approve",
    value: Row.DECIDE_ISSUES,
    tier: "write",
    category: "changes",
    worksWith: ["read-changes"],
  },
  {
    id: "request-access",
    value: Row.REQUEST_ACCESS,
    tier: "write",
    category: "changes",
    worksWith: ["read-changes"],
  },
  {
    id: "data-access",
    value: Row.MANAGE_DATA_ACCESS,
    tier: "write",
    category: "changes",
    worksWith: ["read-changes", "read-policies"],
  },
  {
    id: "instances",
    value: Row.MANAGE_INSTANCES,
    tier: "write",
    category: "workspace",
  },
  {
    id: "databases",
    value: Row.MANAGE_DATABASES,
    tier: "write",
    category: "workspace",
  },
  {
    id: "projects",
    value: Row.MANAGE_PROJECTS,
    tier: "write",
    category: "workspace",
  },
  {
    id: "accounts",
    value: Row.MANAGE_SERVICE_ACCOUNTS,
    tier: "write",
    category: "workspace",
    worksWith: ["read-policies"],
  },
  {
    id: "workspace-settings",
    value: Row.MANAGE_WORKSPACE_SETTINGS,
    tier: "write",
    category: "workspace",
    worksWith: ["read-policies"],
  },
  {
    id: "connected-services",
    value: Row.MANAGE_CONNECTED_SERVICES,
    tier: "write",
    category: "workspace",
    worksWith: ["read-policies"],
  },
  {
    id: "users",
    value: Row.MANAGE_USERS,
    tier: "write",
    category: "policies",
    worksWith: ["read-policies"],
  },
  {
    id: "custom-roles",
    value: Row.MANAGE_CUSTOM_ROLES,
    tier: "write",
    category: "policies",
    worksWith: ["read-policies"],
  },
  {
    id: "sign-in",
    value: Row.MANAGE_SIGN_IN,
    tier: "write",
    category: "policies",
    worksWith: ["read-policies"],
  },
  {
    id: "change-policies",
    value: Row.MANAGE_CHANGE_POLICIES,
    tier: "write",
    category: "policies",
    worksWith: ["read-policies"],
  },
  {
    id: "data-policies",
    value: Row.MANAGE_DATA_POLICIES,
    tier: "write",
    category: "policies",
    worksWith: ["read-policies"],
  },
];

export type MCPCapabilityGroupId = "databases" | "changes" | "workspace";

export interface MCPCapabilityGroup {
  /** Keys the group's heading under `settings.mcp.ladder.group.<id>`. */
  readonly id: MCPCapabilityGroupId;
  readonly rows: readonly MCPCapabilityRow[];
}

const GROUP_OF: Record<MCPCapabilityCategory, MCPCapabilityGroupId> = {
  databases: "databases",
  changes: "changes",
  workspace: "workspace",
  policies: "workspace",
};

/** The rows as the pages show them: three groups, each in list order. */
export const MCP_CAPABILITY_GROUPS: readonly MCPCapabilityGroup[] = (
  ["databases", "changes", "workspace"] as const
).map((id) => ({
  id,
  rows: MCP_CAPABILITY_ROWS.filter((row) => GROUP_OF[row.category] === id),
}));

/**
 * The bundle's copy of the ceiling the gate evaluates (`mcpServingClasses`,
 * backend/api/auth/mcp_ceiling.go).
 *
 * A table rather than a switch, because a switch is exhaustive over the modes
 * and not over the tiers: a comparison against the tiers that exist today
 * compiles unchanged against a widened union and answers "refused" for rows
 * nobody classified. Every cell here has to be filled in, so adding either a
 * mode or a tier fails to compile until someone decides what it serves.
 */
const SERVES: Record<
  Exclude<MCPMode, MCPSetting_Capability.CUSTOMIZED>,
  Record<MCPCapabilityTier, boolean>
> = {
  [MCPSetting_Capability.DISABLED]: { read: false, write: false },
  [MCPSetting_Capability.READ_ONLY]: { read: true, write: false },
  [MCPSetting_Capability.READ_WRITE]: { read: true, write: true },
};

/**
 * The rows a policy serves. `picked` is the list stored with the policy, which
 * outlives a change of mode and counts only under Customized.
 */
export const servedRows = (
  mode: MCPMode,
  picked: readonly Row[] = []
): readonly MCPCapabilityRow[] =>
  MCP_CAPABILITY_ROWS.filter((row) =>
    mode === MCPSetting_Capability.CUSTOMIZED
      ? picked.includes(row.value)
      : SERVES[mode][row.tier]
  );

/** The rows `row` works with that `allowed` leaves out. */
export const missingRows = (
  row: MCPCapabilityRow,
  allowed: readonly MCPCapabilityRow[]
): readonly MCPCapabilityRow[] =>
  MCP_CAPABILITY_ROWS.filter(
    (other) => row.worksWith?.includes(other.id) && !allowed.includes(other)
  );

/**
 * The locale keys the ladder's copy is stored under, built in one place beside
 * the ids they are built from. These families are template-keyed, so
 * `check-i18n.mjs` exempts them by prefix and cannot report a missing line.
 */
export const mcpTierKey = (tier: MCPCapabilityTier): string =>
  `settings.mcp.ladder.tier.${tier}`;

export const mcpGroupKey = (group: MCPCapabilityGroup): string =>
  `settings.mcp.ladder.group.${group.id}`;

export const mcpRowKey = (row: MCPCapabilityRow): string =>
  `settings.mcp.ladder.row.${row.id}.title`;
