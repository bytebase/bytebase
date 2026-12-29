import { Info } from "lucide-react";
import { useTranslation } from "react-i18next";
import {
  MCPGroupCount,
  MCPTierBadge,
} from "@/components/mcp/MCPCapabilityList";
import {
  MCP_CAPABILITY_GROUPS,
  type MCPCapabilityRow,
  mcpGroupKey,
  mcpRowKey,
  rowsItWorksWith,
} from "@/components/mcp/mcpCapabilityRows";
import { HelpPopover } from "@/components/ui/help-popover";
import { SwitchField, SwitchList } from "@/components/ui/switch-field";

const BAND_CLASS =
  "flex flex-wrap items-baseline gap-x-2 border-b border-block-border bg-control-bg px-3 py-2 text-sm font-semibold text-main sm:px-4";

interface Props {
  readonly allowed: readonly MCPCapabilityRow[];
  readonly disabled?: boolean;
  readonly onToggle: (row: MCPCapabilityRow, checked: boolean) => void;
}

/**
 * The capability rows as switches, for the mode where the admin picks them. A
 * switch changes its own row only. What a row needs waits behind its icon,
 * whichever switches are on, so no switch moves the list.
 */
export function MCPCapabilitySwitches({ allowed, disabled, onToggle }: Props) {
  const { t } = useTranslation();
  return (
    <div className="divide-y divide-block-border overflow-hidden rounded-sm border border-block-border">
      {MCP_CAPABILITY_GROUPS.map((group) => (
        <section key={group.id}>
          <h4 className={BAND_CLASS}>
            {t(mcpGroupKey(group))}{" "}
            <MCPGroupCount rows={group.rows} allowed={allowed} />
          </h4>
          <div className="px-3 sm:px-4">
            <SwitchList>
              {group.rows.map((row) => (
                <CapabilitySwitch
                  key={row.id}
                  row={row}
                  allowed={allowed}
                  disabled={disabled}
                  onToggle={onToggle}
                />
              ))}
            </SwitchList>
          </div>
        </section>
      ))}
      <section>
        <h4 className={BAND_CLASS}>{t("settings.mcp.ladder.floor.title")}</h4>
        <p className="max-w-3xl px-3 py-4 text-sm text-control sm:px-4">
          {t("settings.mcp.ladder.floor.text")}
        </p>
      </section>
    </div>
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

  const [needed, alsoNeeded] = rowsItWorksWith(row).map((other) =>
    t(mcpRowKey(other))
  );

  const needs = () => {
    if (!needed) return undefined;
    if (alsoNeeded) {
      return t("settings.mcp.policy.capabilities.needs-both", {
        row: needed,
        other: alsoNeeded,
      });
    }
    // The one pair where off is not a wall: the database's own catalog holds
    // the names.
    return row.id === "run-queries"
      ? t("settings.mcp.policy.capabilities.names-readable", { row: needed })
      : t("settings.mcp.policy.capabilities.needs", { row: needed });
  };
  const about = [
    needs(),
    row.id === "propose"
      ? t("settings.mcp.policy.capabilities.own-rollout")
      : undefined,
  ].filter((line) => line !== undefined);

  return (
    <SwitchField
      compact
      label={label}
      extra={
        <>
          <MCPTierBadge tier={row.tier} />
          {about.length > 0 && (
            <HelpPopover
              icon={Info}
              className="relative pointer-coarse:before:absolute pointer-coarse:before:-inset-2.5"
              label={t("settings.mcp.policy.capabilities.about", {
                row: label,
              })}
              content={
                <div className="flex flex-col gap-y-2">
                  {about.map((line) => (
                    <p key={line}>{line}</p>
                  ))}
                </div>
              }
            />
          )}
        </>
      }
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
