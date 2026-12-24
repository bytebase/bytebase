import { Check, X } from "lucide-react";
import { useTranslation } from "react-i18next";
import type {
  MCPCapabilityGroup,
  MCPCapabilityRow,
  MCPCapabilityTier,
} from "@/components/mcp/mcpCapabilityRows";
import {
  isRowServed,
  MCP_CAPABILITY_GROUPS,
  mcpGroupKey,
  mcpRowKey,
  mcpTierKey,
} from "@/components/mcp/mcpCapabilityRows";
import type { MCPServingMode } from "@/components/mcp/mcpPolicy";
import type { BadgeProps } from "@/components/ui/badge";
import { Badge } from "@/components/ui/badge";
import { Separator } from "@/components/ui/separator";
import { cn } from "@/lib/utils";

const TIER_VARIANT: Record<MCPCapabilityTier, BadgeProps["variant"]> = {
  read: "success",
  write: "warning",
};

interface Props {
  readonly mode: MCPServingMode;
  /** The level that nests the group headings under the caller's own. */
  readonly headingLevel: 3 | 5;
  /** Tighter rows, for a page that has to fit a phone. */
  readonly compact?: boolean;
}

/**
 * The capability rows shared by policy configuration and consent, in groups
 * that keep their place in every mode, ending with what no mode serves.
 */
export function MCPCapabilityList({
  mode,
  headingLevel,
  compact = false,
}: Props) {
  const { t } = useTranslation();
  const Heading = headingLevel === 3 ? "h3" : "h5";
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
            <GroupCount group={group} mode={mode} />
          </Heading>
          <ul role="list" className={rowsClass}>
            {group.rows.map((row) => (
              <CapabilityRow
                key={row.id}
                row={row}
                served={isRowServed(mode, row)}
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

function GroupCount({
  group,
  mode,
}: {
  group: MCPCapabilityGroup;
  mode: MCPServingMode;
}) {
  const { t } = useTranslation();
  return (
    <span className="text-xs font-normal text-control-light">
      {t("settings.mcp.ladder.count", {
        allowed: group.rows.filter((row) => isRowServed(mode, row)).length,
        total: group.rows.length,
      })}
    </span>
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
            <Badge
              variant={TIER_VARIANT[row.tier]}
              className="px-2 py-0 text-xs"
            >
              {t(mcpTierKey(row.tier))}
            </Badge>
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
        served ? "bg-success/10 text-success" : "bg-error/10 text-error"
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
