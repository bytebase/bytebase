import { Info } from "lucide-react";
import { useTranslation } from "react-i18next";
import {
  MCPCapabilityCount,
  MCPTierBadge,
} from "@/components/mcp/MCPCapabilityList";
import {
  MCP_CAPABILITY_GROUPS,
  MCP_CAPABILITY_ROWS,
  type MCPCapabilityRow,
  mcpGroupKey,
  mcpRowKey,
  missingRows,
} from "@/components/mcp/mcpCapabilityRows";
import { HelpPopover } from "@/components/ui/help-popover";
import { MCPCapabilityDocsLink } from "./MCPCapabilityLadder";
import { MCPSwitchRow } from "./MCPSwitchRow";

const BAND_CLASS =
  "flex flex-wrap items-baseline gap-x-2 border-b border-block-border bg-control-bg px-4 py-2 text-sm font-medium text-main";

interface Props {
  readonly allowed: readonly MCPCapabilityRow[];
  readonly disabled?: boolean;
  readonly onToggle: (row: MCPCapabilityRow, checked: boolean) => void;
}

/**
 * The capability rows as switches, for the mode where the admin picks them. A
 * switch changes its own row only: a row that needs another says so and moves
 * nothing.
 */
export function MCPCapabilitySwitches({ allowed, disabled, onToggle }: Props) {
  const { t } = useTranslation();
  return (
    <section className="flex flex-col gap-y-3">
      <h3 className="flex flex-wrap items-baseline gap-x-2 text-base font-semibold text-main">
        {t("settings.mcp.ladder.heading")}
        <MCPCapabilityCount rows={MCP_CAPABILITY_ROWS} allowed={allowed} />
      </h3>
      <div className="divide-y divide-block-border overflow-hidden rounded-sm border border-block-border">
        {MCP_CAPABILITY_GROUPS.map((group) => (
          <section key={group.id}>
            <h4 className={BAND_CLASS}>
              {t(mcpGroupKey(group))}
              <MCPCapabilityCount rows={group.rows} allowed={allowed} />
            </h4>
            <div className="divide-y divide-block-border">
              {group.rows.map((row) => (
                <CapabilitySwitch
                  key={row.id}
                  row={row}
                  allowed={allowed}
                  disabled={disabled}
                  onToggle={onToggle}
                />
              ))}
            </div>
          </section>
        ))}
        <section>
          <h4 className={BAND_CLASS}>{t("settings.mcp.ladder.floor.title")}</h4>
          <p className="max-w-3xl p-4 text-sm text-control">
            {t("settings.mcp.ladder.floor.text")}
          </p>
        </section>
      </div>
      <MCPCapabilityDocsLink />
    </section>
  );
}

function CapabilitySwitch({
  row,
  allowed,
  disabled,
  onToggle,
}: Props & { readonly row: MCPCapabilityRow }) {
  const { t } = useTranslation();
  const checked = allowed.includes(row);
  const label = t(mcpRowKey(row));

  const noteText = () => {
    const missing = checked ? missingRows(row, allowed) : [];
    if (missing.length === 0) return undefined;
    // The one pair where off is not a wall: the database's own catalog holds
    // the names.
    if (row.id === "run-queries") {
      return t("settings.mcp.policy.capabilities.names-readable");
    }
    return missing
      .map((other) =>
        t("settings.mcp.policy.capabilities.needs", {
          row: t(mcpRowKey(other)),
        })
      )
      .join(" ");
  };

  return (
    <MCPSwitchRow
      label={label}
      extra={
        <>
          {" "}
          <MCPTierBadge tier={row.tier} />
          {row.id === "propose" && (
            <span className="-my-1 ml-1 inline-flex align-middle">
              <HelpPopover
                icon={Info}
                label={t("settings.mcp.policy.capabilities.about", {
                  row: label,
                })}
                content={t("settings.mcp.policy.capabilities.own-rollout")}
              />
            </span>
          )}
        </>
      }
      note={noteText()}
      lockedReason={
        row.id === "read-workspace"
          ? t("settings.mcp.policy.capabilities.always-on")
          : undefined
      }
      checked={checked}
      disabled={disabled}
      onCheckedChange={(next) => onToggle(row, next)}
    />
  );
}
