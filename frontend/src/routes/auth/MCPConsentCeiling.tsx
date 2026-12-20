import { ChevronDown } from "lucide-react";
import { useTranslation } from "react-i18next";
import { MCPCapabilityList } from "@/components/mcp/MCPCapabilityList";
import type { MCPCapabilityCategory } from "@/components/mcp/mcpCapabilityRows";
import {
  isRowServed,
  MCP_CAPABILITY_ROWS,
  servedRows,
} from "@/components/mcp/mcpCapabilityRows";
import type { MCPServingMode } from "@/components/mcp/mcpPolicy";
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from "@/components/ui/collapsible";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { cn } from "@/lib/utils";
import { MCPSetting_Capability } from "@/types/proto-es/v1/setting_service_pb";

/** The scope the consent form posts, one per mode a person can pick. */
export type MCPConsentPermissionScope = "mcp:read-only" | "mcp:read-write";

export const consentPermissionMode = (
  scope: MCPConsentPermissionScope
): MCPServingMode =>
  scope === "mcp:read-write"
    ? MCPSetting_Capability.READ_WRITE
    : MCPSetting_Capability.READ_ONLY;

const PERMISSION_KEY: Record<MCPConsentPermissionScope, string> = {
  "mcp:read-only": "read-only",
  "mcp:read-write": "read-write",
};

const permissionTitleKey = (mode: MCPServingMode) =>
  mode === MCPSetting_Capability.READ_WRITE
    ? "oauth2.consent.mcp.permission.read-write.title"
    : "oauth2.consent.mcp.permission.read-only.title";

const SECTION_HEADING_CLASS = "text-base font-semibold text-main";
const PERMISSION_HEADING_ID = "oauth2-consent-permission";

/**
 * Read only or Read and write where the person has the choice, and the one
 * mode that applies where they do not (D13).
 */
export function MCPConsentPermission({
  choice,
  value,
  onChange,
}: {
  readonly choice: boolean;
  readonly value: MCPConsentPermissionScope;
  readonly onChange: (value: MCPConsentPermissionScope) => void;
}) {
  const { t } = useTranslation();
  return (
    <section className="flex flex-col gap-2">
      <h2 id={PERMISSION_HEADING_ID} className={SECTION_HEADING_CLASS}>
        {t("oauth2.consent.mcp.permission.label")}
      </h2>
      {choice ? (
        <RadioGroup
          value={value}
          onValueChange={(next) => onChange(next as MCPConsentPermissionScope)}
          aria-labelledby={PERMISSION_HEADING_ID}
          className="flex-col items-stretch gap-0 overflow-hidden rounded-sm border border-control-border"
        >
          {(["mcp:read-only", "mcp:read-write"] as const).map((scope) => (
            <RadioGroupItem
              key={scope}
              value={scope}
              className={cn(
                "items-start gap-x-3 px-3 py-2.5 not-first:border-t not-first:border-block-border",
                value === scope && "bg-accent/5"
              )}
              radioClassName="mt-0.5"
            >
              <span className="block text-main">
                {t(
                  `oauth2.consent.mcp.permission.${PERMISSION_KEY[scope]}.title`
                )}
              </span>
              <span className="block text-xs text-control-light">
                {t(
                  `oauth2.consent.mcp.permission.${PERMISSION_KEY[scope]}.description`
                )}
              </span>
            </RadioGroupItem>
          ))}
        </RadioGroup>
      ) : (
        <p className="text-sm text-main">
          {t("oauth2.consent.mcp.permission.read-only.title")}
        </p>
      )}
    </section>
  );
}

/** The summary's rows, by the plan's plain names (D12). */
const SUMMARY_GROUPS: readonly {
  readonly key: string;
  readonly categories: readonly MCPCapabilityCategory[];
}[] = [
  { key: "databases", categories: ["databases"] },
  { key: "changes", categories: ["changes"] },
  { key: "workspace", categories: ["workspace", "policies"] },
];

const servesWritesIn = (
  mode: MCPServingMode,
  categories: readonly MCPCapabilityCategory[]
) =>
  MCP_CAPABILITY_ROWS.some(
    (row) =>
      row.tier === "write" &&
      categories.includes(row.category) &&
      isRowServed(mode, row)
  );

/** What the chosen permission allows, one row per category. */
export function MCPConsentSummary({ mode }: { readonly mode: MCPServingMode }) {
  const { t } = useTranslation();
  return (
    <section
      data-testid="oauth2-consent-summary"
      className="flex flex-col gap-2"
    >
      <h2 className={SECTION_HEADING_CLASS}>
        {t("oauth2.consent.mcp.summary.title")}
      </h2>
      <dl className="flex flex-col gap-1.5 text-sm">
        {SUMMARY_GROUPS.map((group) => (
          <div key={group.key} className="flex flex-col sm:flex-row sm:gap-6">
            <dt className="font-medium text-main sm:w-58 sm:shrink-0">
              {t(`oauth2.consent.mcp.summary.${group.key}`)}
            </dt>
            <dd className="text-control">
              {t(
                permissionTitleKey(
                  servesWritesIn(mode, group.categories)
                    ? MCPSetting_Capability.READ_WRITE
                    : MCPSetting_Capability.READ_ONLY
                )
              )}
            </dd>
          </div>
        ))}
      </dl>
    </section>
  );
}

/** Every capability row, folded behind its count (D12). */
export function MCPConsentFullList({
  mode,
}: {
  readonly mode: MCPServingMode;
}) {
  const { t } = useTranslation();
  const total = MCP_CAPABILITY_ROWS.length;
  const count = servedRows(mode).length;
  return (
    <Collapsible className="border-y border-block-border">
      <CollapsibleTrigger className="group min-h-11 gap-x-3 text-sm">
        <span className="shrink-0 font-medium text-main">
          {t("oauth2.consent.mcp.full-list")}
        </span>
        <span className="ml-auto min-w-0 truncate text-control">
          {count === total
            ? t("oauth2.consent.mcp.full-list-all", { total })
            : t("oauth2.consent.mcp.full-list-some", { count, total })}
        </span>
        <ChevronDown
          className="size-4 shrink-0 text-control-light transition-transform group-data-[panel-open]:rotate-180"
          aria-hidden="true"
        />
      </CollapsibleTrigger>
      <CollapsiblePanel className="pb-3">
        <MCPCapabilityList
          mode={mode}
          allowedHeading={t("oauth2.consent.mcp.title")}
          refusedHeading={t("oauth2.consent.mcp.title-refused")}
          headingLevel={3}
          compact
        />
      </CollapsiblePanel>
    </Collapsible>
  );
}

/**
 * What bounds and records every capability above, pinned with the buttons so it
 * is read before Allow.
 */
export function MCPConsentCaption() {
  const { t } = useTranslation();
  return (
    <p className="border-t border-block-border px-4 py-2 text-xs text-control sm:px-6">
      {t("oauth2.consent.mcp.caption")}
    </p>
  );
}
