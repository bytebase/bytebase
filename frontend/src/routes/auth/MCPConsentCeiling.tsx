import type { TFunction } from "i18next";
import { useTranslation } from "react-i18next";
import { ChoiceCard } from "@/components/instance/ChoiceCard";
import { MCPCapabilityList } from "@/components/mcp/MCPCapabilityList";
import type { MCPCapabilityCategory } from "@/components/mcp/mcpCapabilityRows";
import {
  isRowServed,
  MCP_CAPABILITY_ROWS,
  servedRows,
} from "@/components/mcp/mcpCapabilityRows";
import type { MCPServingMode } from "@/components/mcp/mcpPolicy";
import { RadioGroup } from "@/components/ui/radio-group";
import { cn } from "@/lib/utils";
import { MCPSetting_Capability } from "@/types/proto-es/v1/setting_service_pb";
import {
  MCP_CONSENT_FACT_CLASS,
  MCP_CONSENT_FACT_COLUMN_CLASS,
  MCP_CONSENT_FOOTER_LINE_CLASS,
  MCPConsentFold,
} from "./MCPConsentCard";
import { MCPConsentWords } from "./MCPConsentMotion";

/** The scope the consent form posts, one per mode a person can pick. */
export type MCPConsentPermissionScope = "mcp:read-only" | "mcp:read-write";

export const consentPermissionMode = (
  scope: MCPConsentPermissionScope
): MCPServingMode =>
  scope === "mcp:read-write"
    ? MCPSetting_Capability.READ_WRITE
    : MCPSetting_Capability.READ_ONLY;

const permissionTitle = (t: TFunction, mode: MCPServingMode) =>
  mode === MCPSetting_Capability.READ_WRITE
    ? t("oauth2.consent.mcp.permission.read-write.title")
    : t("oauth2.consent.mcp.permission.read-only.title");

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
          className="flex-col items-stretch gap-2"
        >
          <ChoiceCard
            value="mcp:read-only"
            title={t("oauth2.consent.mcp.permission.read-only.title")}
            description={t(
              "oauth2.consent.mcp.permission.read-only.description"
            )}
          />
          <ChoiceCard
            value="mcp:read-write"
            title={t("oauth2.consent.mcp.permission.read-write.title")}
            description={t(
              "oauth2.consent.mcp.permission.read-write.description"
            )}
          />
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
const summaryGroups = (
  t: TFunction
): readonly {
  readonly label: string;
  readonly categories: readonly MCPCapabilityCategory[];
}[] => [
  {
    label: t("oauth2.consent.mcp.summary.databases"),
    categories: ["databases"],
  },
  { label: t("oauth2.consent.mcp.summary.changes"), categories: ["changes"] },
  {
    label: t("oauth2.consent.mcp.summary.workspace"),
    categories: ["workspace", "policies"],
  },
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
        {summaryGroups(t).map((group) => (
          <div
            key={group.label}
            className={cn("flex flex-col sm:flex-row", MCP_CONSENT_FACT_CLASS)}
          >
            <dt
              className={cn(
                "font-medium text-main",
                MCP_CONSENT_FACT_COLUMN_CLASS
              )}
            >
              {group.label}
            </dt>
            <dd className="text-control">
              <MCPConsentWords>
                {permissionTitle(
                  t,
                  servesWritesIn(mode, group.categories)
                    ? MCPSetting_Capability.READ_WRITE
                    : MCPSetting_Capability.READ_ONLY
                )}
              </MCPConsentWords>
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
    <MCPConsentFold
      label={t("oauth2.consent.mcp.full-list")}
      value={
        <MCPConsentWords>
          {count === total
            ? t("oauth2.consent.mcp.full-list-all", { total })
            : t("oauth2.consent.mcp.full-list-some", { count, total })}
        </MCPConsentWords>
      }
    >
      <MCPCapabilityList
        mode={mode}
        allowedHeading={t("oauth2.consent.mcp.title")}
        refusedHeading={t("oauth2.consent.mcp.title-refused")}
        headingLevel={3}
        compact
      />
    </MCPConsentFold>
  );
}

/**
 * What bounds and records every capability above, pinned with the buttons so it
 * is read before Allow.
 */
export function MCPConsentCaption() {
  const { t } = useTranslation();
  return (
    <p className={MCP_CONSENT_FOOTER_LINE_CLASS}>
      {t("oauth2.consent.mcp.caption")}
    </p>
  );
}
