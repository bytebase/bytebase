import { Check, X } from "lucide-react";
import { useTranslation } from "react-i18next";
import type {
  MCPCapabilityRow,
  MCPCapabilityTier,
} from "@/components/mcp/mcpCapabilityRows";
import {
  MCP_CAPABILITY_GROUPS,
  mcpGroupKey,
  mcpRowKey,
  mcpTierKey,
} from "@/components/mcp/mcpCapabilityRows";
import type { BadgeProps } from "@/components/ui/badge";
import { Badge } from "@/components/ui/badge";
import { Separator } from "@/components/ui/separator";
import { cn } from "@/lib/utils";

const TIER_VARIANT: Record<MCPCapabilityTier, BadgeProps["variant"]> = {
  read: "success",
  write: "warning",
};

interface Props {
  readonly allowed: readonly MCPCapabilityRow[];
  /** The level that nests the group headings under the caller's own. */
  readonly headingLevel: 3 | 4;
  /** Tighter rows, for a page that has to fit a phone. */
  readonly compact?: boolean;
}

/**
 * The capability rows shared by policy configuration and consent, in groups
 * that keep their place in every mode, ending with what no mode serves.
 */
export function MCPCapabilityList({
  allowed,
  headingLevel,
  compact = false,
}: Props) {
  const { t } = useTranslation();
  const Heading = headingLevel === 3 ? "h3" : "h4";
  const rowsClass = cn(
    "flex flex-col gap-y-2",
    compact && "-mx-1 gap-y-0 sm:gap-y-1"
  );
  return (
    <div className="flex flex-col gap-y-4">
      {MCP_CAPABILITY_GROUPS.map((group) => (
        <section key={group.id} className="flex flex-col gap-y-1">
          <Heading className={GROUP_HEADING_CLASS}>
            {t(mcpGroupKey(group))}
            <MCPCapabilityCount rows={group.rows} allowed={allowed} />
          </Heading>
          <ul role="list" className={rowsClass}>
            {group.rows.map((row) => (
              <CapabilityRow
                key={row.id}
                row={row}
                served={allowed.includes(row)}
              />
            ))}
          </ul>
        </section>
      ))}
      <Separator />
      <section className="flex flex-col gap-y-1">
        <Heading className={GROUP_HEADING_CLASS}>
          {t("settings.mcp.ladder.floor.title")}
        </Heading>
        <ul role="list" className={rowsClass}>
          <FloorRow />
        </ul>
      </section>
    </div>
  );
}

const GROUP_HEADING_CLASS =
  "flex flex-wrap items-baseline gap-x-2 text-sm font-medium text-main";

/** How many of `rows` are allowed, beside the heading over them. */
export function MCPCapabilityCount({
  rows,
  allowed,
}: {
  readonly rows: readonly MCPCapabilityRow[];
  readonly allowed: readonly MCPCapabilityRow[];
}) {
  const { t } = useTranslation();
  return (
    <span className="text-xs font-normal text-control-light">
      {t("settings.mcp.ladder.count", {
        allowed: rows.filter((row) => allowed.includes(row)).length,
        total: rows.length,
      })}
    </span>
  );
}

/** Says whether a capability reads or writes, the same wherever it is shown. */
export function MCPTierBadge({ tier }: { readonly tier: MCPCapabilityTier }) {
  const { t } = useTranslation();
  return (
    <Badge variant={TIER_VARIANT[tier]} className="px-2 py-0 text-xs">
      {t(mcpTierKey(tier))}
    </Badge>
  );
}

function CapabilityRow({
  row,
  served,
}: {
  row: MCPCapabilityRow;
  served: boolean;
}) {
  const { t } = useTranslation();
  return (
    <li className="flex items-start gap-x-2 px-1 py-1">
      <Mark served={served} />
      <span
        className={cn("min-w-0 text-sm", served ? "text-main" : "text-control")}
      >
        {t(mcpRowKey(row))}
        {served && (
          <>
            {" "}
            <MCPTierBadge tier={row.tier} />
          </>
        )}
      </span>
    </li>
  );
}

function Mark({ served }: { served: boolean }) {
  const { t } = useTranslation();
  return (
    <span
      className={cn(
        "mt-0.5 flex size-4 shrink-0 items-center justify-center rounded-full",
        served
          ? "bg-success/10 text-success"
          : "bg-control-bg text-control-light"
      )}
    >
      {served ? (
        <Check className="size-3" aria-hidden="true" />
      ) : (
        <X className="size-3" aria-hidden="true" />
      )}
      <span className="sr-only">
        {served
          ? t("settings.mcp.ladder.mark.allowed")
          : t("settings.mcp.ladder.mark.refused")}
      </span>
    </span>
  );
}

function FloorRow() {
  const { t } = useTranslation();
  return (
    <li className="flex items-start gap-x-2 px-1 py-1">
      <Mark served={false} />
      <span className="text-sm text-control">
        {t("settings.mcp.ladder.floor.text")}
      </span>
    </li>
  );
}
