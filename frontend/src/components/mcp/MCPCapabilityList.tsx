import { Check, X } from "lucide-react";
import type { ReactNode } from "react";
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

/**
 * The capability rows on the consent page, in groups that keep their place in
 * every mode, ending with what no mode serves.
 */
export function MCPCapabilityList({
  allowed,
}: {
  readonly allowed: readonly MCPCapabilityRow[];
}) {
  const { t } = useTranslation();
  return (
    <div className="flex flex-col gap-y-4">
      {MCP_CAPABILITY_GROUPS.map((group) => (
        <section key={group.id} className="flex flex-col gap-y-1">
          <h3 className={GROUP_HEADING_CLASS}>
            {t(mcpGroupKey(group))}
            <span className="text-xs font-normal text-control-light">
              {t("settings.mcp.ladder.count", {
                allowed: group.rows.filter((row) => allowed.includes(row))
                  .length,
                total: group.rows.length,
              })}
            </span>
          </h3>
          <ul role="list" className={ROWS_CLASS}>
            {group.rows.map((row) => {
              const served = allowed.includes(row);
              return (
                <MCPCapabilityItem key={row.id} served={served}>
                  {t(mcpRowKey(row))}
                  {served && (
                    <>
                      {" "}
                      <MCPTierBadge tier={row.tier} />
                    </>
                  )}
                </MCPCapabilityItem>
              );
            })}
          </ul>
        </section>
      ))}
      <Separator />
      <section className="flex flex-col gap-y-1">
        <h3 className={GROUP_HEADING_CLASS}>
          {t("settings.mcp.ladder.floor.title")}
        </h3>
        <ul role="list" className={ROWS_CLASS}>
          <MCPCapabilityItem served={false}>
            {t("settings.mcp.ladder.floor.text")}
          </MCPCapabilityItem>
        </ul>
      </section>
    </div>
  );
}

const ROWS_CLASS = "-mx-1 flex flex-col sm:gap-y-1";

const GROUP_HEADING_CLASS =
  "flex flex-wrap items-baseline gap-x-2 text-sm font-medium text-main";

/** Says whether a capability reads or writes, the same wherever it is shown. */
export function MCPTierBadge({ tier }: { readonly tier: MCPCapabilityTier }) {
  const { t } = useTranslation();
  return <Badge variant={TIER_VARIANT[tier]}>{t(mcpTierKey(tier))}</Badge>;
}

/** One line of a capability list, behind its allowed or not-allowed mark. */
export function MCPCapabilityItem({
  served,
  className,
  children,
}: {
  readonly served: boolean;
  readonly className?: string;
  readonly children: ReactNode;
}) {
  return (
    <li className="flex items-start gap-x-2 px-1 py-1">
      <Mark served={served} />
      <span
        className={cn(
          "min-w-0 text-sm",
          served ? "text-main" : "text-control",
          className
        )}
      >
        {children}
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
