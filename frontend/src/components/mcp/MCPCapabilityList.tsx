import { Check, X } from "lucide-react";
import { type ReactNode, useState } from "react";
import { useTranslation } from "react-i18next";
import { MCP_FADE_IN_CLASS, MCPReveal } from "@/components/mcp/MCPMotion";
import type {
  MCPCapabilityRow,
  MCPCapabilityTier,
} from "@/components/mcp/mcpCapabilityRows";
import {
  MCP_CAPABILITY_GROUPS,
  MCP_CAPABILITY_ROWS,
  mcpGroupKey,
  mcpRowKey,
  mcpTierKey,
} from "@/components/mcp/mcpCapabilityRows";
import type { BadgeProps } from "@/components/ui/badge";
import { Badge } from "@/components/ui/badge";
import { Switch } from "@/components/ui/switch";
import { cn } from "@/lib/utils";

const TIER_VARIANT: Record<MCPCapabilityTier, BadgeProps["variant"]> = {
  read: "success",
  write: "warning",
};

export interface MCPCapabilityListProps {
  readonly allowed: readonly MCPCapabilityRow[];
  readonly showRefused: boolean;
  readonly onShowRefusedChange: (showRefused: boolean) => void;
}

const HEADING_CLASS =
  "flex flex-wrap items-baseline gap-x-2 pb-0.5 text-sm font-medium text-main";

/** The allowed rows in their groups; a switch adds the rest under each group's. */
export function MCPCapabilityList({
  allowed,
  showRefused,
  onShowRefusedChange,
  heading: Heading,
}: MCPCapabilityListProps & {
  /** The level under the page's own heading for the list. */
  readonly heading: "h3" | "h4";
}) {
  const { t } = useTranslation();
  const refused = MCP_CAPABILITY_ROWS.length - allowed.length;
  const items = (rows: readonly MCPCapabilityRow[], served: boolean) =>
    rows.map((row) => (
      <MCPCapabilityItem key={row.id} served={served}>
        {t(mcpRowKey(row))}
        {served && (
          <>
            {" "}
            <MCPTierBadge tier={row.tier} />
          </>
        )}
      </MCPCapabilityItem>
    ));

  return (
    <div className="flex flex-col gap-y-3">
      {/* Above the rows, so it stays under the pointer when they appear. */}
      {refused > 0 && (
        <div className="flex text-sm text-control [&>label]:py-2 pointer-coarse:[&>label]:py-3">
          <Switch
            size="sm"
            checked={showRefused}
            onCheckedChange={onShowRefusedChange}
            label={t("settings.mcp.ladder.show-refused", { refused })}
          />
        </div>
      )}
      <div className="flex flex-col">
        <div className="flex flex-col gap-y-3">
          {MCP_CAPABILITY_GROUPS.map((group) => {
            const listed = group.rows.filter((row) => allowed.includes(row));
            const rest = group.rows.filter((row) => !allowed.includes(row));
            return (
              <section key={group.id} className="flex flex-col">
                <Heading className={HEADING_CLASS}>
                  {t(mcpGroupKey(group))}{" "}
                  <MCPGroupCount rows={group.rows} allowed={allowed} />
                </Heading>
                {listed.length > 0 && (
                  <ul role="list" className="-mx-1">
                    {items(listed, true)}
                  </ul>
                )}
                {/* Keyed by its rows: they ease in for the switch, but when the
                    policy changes they swap places, and only the fold moves. */}
                <AddedRows
                  key={rest.map(({ id }) => id).join()}
                  shown={showRefused && rest.length > 0}
                >
                  <ul role="list" className="-ml-1">
                    {items(rest, false)}
                  </ul>
                </AddedRows>
              </section>
            );
          })}
        </div>
        {/* Keyed like the groups: only the switch eases it in. */}
        <AddedRows key={String(refused > 0)} shown={showRefused && refused > 0}>
          <section className="flex flex-col pt-3">
            <Heading className={HEADING_CLASS}>
              {t("settings.mcp.ladder.floor.title")}
            </Heading>
            <ul role="list" className="-ml-1">
              <MCPCapabilityItem served={false}>
                {t("settings.mcp.ladder.floor.text")}
              </MCPCapabilityItem>
            </ul>
          </section>
        </AddedRows>
      </div>
    </div>
  );
}

/** What the switch adds: it fades in for the switch, not where it is there at once. */
function AddedRows({
  shown,
  children,
}: {
  readonly shown: boolean;
  readonly children: ReactNode;
}) {
  const [fades, setFades] = useState(!shown);
  if (!shown && !fades) setFades(true);
  return (
    <MCPReveal shown={shown}>
      <div className={cn(fades && MCP_FADE_IN_CLASS)}>{children}</div>
    </MCPReveal>
  );
}

/** How many of a group's rows are allowed, beside the group's name. */
export function MCPGroupCount({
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
  return <Badge variant={TIER_VARIANT[tier]}>{t(mcpTierKey(tier))}</Badge>;
}

/** One line of a capability list, behind its allowed or not-allowed mark. */
function MCPCapabilityItem({
  served,
  children,
}: {
  readonly served: boolean;
  readonly children: ReactNode;
}) {
  return (
    <li className="flex items-start gap-x-2 px-1 py-1">
      <Mark served={served} />
      <span
        className={cn(
          "min-w-0 text-sm",
          served ? "text-main" : "text-control-light"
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
