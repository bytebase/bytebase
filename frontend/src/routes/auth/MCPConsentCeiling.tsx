import { useTranslation } from "react-i18next";
import { ChoiceCard } from "@/components/instance/ChoiceCard";
import { MCPCapabilityList } from "@/components/mcp/MCPCapabilityList";
import {
  MCP_CAPABILITY_ROWS,
  servedRows,
} from "@/components/mcp/mcpCapabilityRows";
import type { MCPServingMode } from "@/components/mcp/mcpPolicy";
import { RadioGroup } from "@/components/ui/radio-group";
import { MCPSetting_Capability } from "@/types/proto-es/v1/setting_service_pb";
import {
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
      <MCPCapabilityList mode={mode} headingLevel={3} compact />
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
