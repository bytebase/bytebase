import { ExternalLink } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import {
  MCPCapabilityItem,
  MCPTierBadge,
} from "@/components/mcp/MCPCapabilityList";
import { MCP_FADE_IN_CLASS, MCPReveal } from "@/components/mcp/MCPMotion";
import {
  MCP_CAPABILITY_GROUPS,
  MCP_CAPABILITY_ROWS,
  type MCPCapabilityRow,
  mcpGroupKey,
  mcpRowKey,
} from "@/components/mcp/mcpCapabilityRows";
import { Switch } from "@/components/ui/switch";
import { cn } from "@/lib/utils";
import { MCPFold } from "./MCPFold";

/** The docs table that lists what each capability row covers. */
export const MCP_CAPABILITY_DOCS_URL =
  "https://docs.bytebase.com/integrations/mcp#what-each-mode-allows";

interface ListProps {
  readonly allowed: readonly MCPCapabilityRow[];
  readonly showRefused: boolean;
  readonly onShowRefusedChange: (showRefused: boolean) => void;
}

interface Props extends ListProps {
  readonly expanded: boolean;
  readonly onExpandedChange: (expanded: boolean) => void;
  /** Takes the list's place where the admin picks the rows. */
  readonly children?: ReactNode;
}

/** What a policy allows: one line, and the capability rows folded behind it. */
export function MCPCapabilityLadder({
  expanded,
  onExpandedChange,
  children,
  ...list
}: Props) {
  const { t } = useTranslation();
  return (
    <MCPFold
      title={t("settings.mcp.ladder.heading")}
      count={t("settings.mcp.ladder.total", {
        allowed: list.allowed.length,
        total: MCP_CAPABILITY_ROWS.length,
      })}
      open={expanded}
      onOpenChange={onExpandedChange}
    >
      {children || <AllowedList {...list} />}
      <a
        href={MCP_CAPABILITY_DOCS_URL}
        target="_blank"
        rel="noopener noreferrer"
        className="inline-flex w-fit items-center gap-x-1 text-sm text-accent hover:underline"
      >
        {t("settings.mcp.ladder.docs-link")}
        <ExternalLink className="size-3" aria-hidden="true" />
      </a>
    </MCPFold>
  );
}

const HEADING_CLASS =
  "flex flex-wrap items-baseline gap-x-2 text-sm font-medium text-main";

/** The allowed rows in their groups; a switch adds the rest under each group's. */
function AllowedList({ allowed, showRefused, onShowRefusedChange }: ListProps) {
  const { t } = useTranslation();
  const refused = MCP_CAPABILITY_ROWS.length - allowed.length;
  const items = (rows: readonly MCPCapabilityRow[], served: boolean) =>
    rows.map((row) => (
      <MCPCapabilityItem
        key={row.id}
        served={served}
        className={served ? undefined : "text-control-light"}
      >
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
    <>
      {/* Above the rows, so it stays under the pointer when they appear. */}
      <div className="text-sm text-control">
        <Switch
          size="sm"
          checked={showRefused}
          onCheckedChange={onShowRefusedChange}
          label={
            refused > 0
              ? t("settings.mcp.ladder.show-refused", { refused })
              : t("settings.mcp.ladder.show-floor")
          }
        />
      </div>
      <div className="flex flex-col">
        <div className="flex flex-col gap-y-3">
          {MCP_CAPABILITY_GROUPS.map((group) => {
            const rest = group.rows.filter((row) => !allowed.includes(row));
            return (
              <section key={group.id} className="flex flex-col">
                <h4 className={HEADING_CLASS}>
                  {t(mcpGroupKey(group))}{" "}
                  <MCPGroupCount rows={group.rows} allowed={allowed} />
                </h4>
                <ul role="list" className="-mx-1">
                  {items(
                    group.rows.filter((row) => allowed.includes(row)),
                    true
                  )}
                </ul>
                <MCPReveal shown={showRefused && rest.length > 0}>
                  <ul role="list" className={cn("-ml-1", MCP_FADE_IN_CLASS)}>
                    {items(rest, false)}
                  </ul>
                </MCPReveal>
              </section>
            );
          })}
        </div>
        <MCPReveal shown={showRefused}>
          <section className={cn("flex flex-col pt-3", MCP_FADE_IN_CLASS)}>
            <h4 className={HEADING_CLASS}>
              {t("settings.mcp.ladder.floor.title")}
            </h4>
            <ul role="list" className="-ml-1">
              <MCPCapabilityItem served={false} className="text-control-light">
                {t("settings.mcp.ladder.floor.text")}
              </MCPCapabilityItem>
            </ul>
          </section>
        </MCPReveal>
      </div>
    </>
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
      {t("settings.mcp.ladder.group-count", {
        allowed: rows.filter((row) => allowed.includes(row)).length,
        total: rows.length,
      })}
    </span>
  );
}
