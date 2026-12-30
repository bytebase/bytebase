import { useState } from "react";
import { useTranslation } from "react-i18next";
import { ChoiceCard } from "@/components/instance/ChoiceCard";
import { MCPCapabilityList } from "@/components/mcp/MCPCapabilityList";
import { MCPWords } from "@/components/mcp/MCPMotion";
import {
  MCP_CAPABILITY_ROWS,
  type MCPCapabilityRow,
  type MCPCapabilityRowId,
  rowsItWorksWith,
} from "@/components/mcp/mcpCapabilityRows";
import { RadioGroup } from "@/components/ui/radio-group";
import {
  MCP_CONSENT_FOOTER_LINE_CLASS,
  MCPConsentFold,
} from "./MCPConsentCard";

/** The scope the consent form posts, one per mode a person can pick. */
export type MCPConsentPermissionScope = "mcp:read-only" | "mcp:read-write";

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

/** The capabilities, folded behind their count (D12). */
export function MCPConsentFullList({
  allowed,
}: {
  readonly allowed: readonly MCPCapabilityRow[];
}) {
  const { t } = useTranslation();
  // Kept while the row is closed, and when the permission changes.
  const [showRefused, setShowRefused] = useState(false);
  const total = MCP_CAPABILITY_ROWS.length;
  const count = allowed.length;
  return (
    <MCPConsentFold
      label={t("oauth2.consent.mcp.full-list")}
      value={
        <MCPWords>
          {count === total
            ? t("oauth2.consent.mcp.full-list-all", { total })
            : t("oauth2.consent.mcp.full-list-some", { count, total })}
        </MCPWords>
      }
    >
      <MCPCapabilityList
        heading="h3"
        allowed={allowed}
        showRefused={showRefused}
        onShowRefusedChange={setShowRefused}
      />
    </MCPConsentFold>
  );
}

/** What Read and write means here, naming only what the policy allows. */
export function MCPConsentWriteCaution({
  allowed,
}: {
  readonly allowed: readonly MCPCapabilityRow[];
}) {
  const { t } = useTranslation();
  const has = (...ids: MCPCapabilityRowId[]) =>
    allowed.some((row) => ids.includes(row.id));
  const changes = has("accounts", "users", "custom-roles", "sign-in")
    ? t("oauth2.consent.mcp.write-caution.changes-identity")
    : t("oauth2.consent.mcp.write-caution.changes");
  const works = (id: MCPCapabilityRowId) =>
    allowed.some(
      (row) =>
        row.id === id && rowsItWorksWith(row).every((other) => has(other.id))
    );
  // The two that run without a question where the client cannot ask one.
  const queries = works("run-statements");
  const rollouts = works("roll-out");
  if (!queries && !rollouts) {
    return t("oauth2.consent.mcp.write-caution.text-asked", { changes });
  }
  const unasked = () => {
    if (queries && rollouts) {
      return t("oauth2.consent.mcp.write-caution.unasked-both");
    }
    return queries
      ? t("oauth2.consent.mcp.write-caution.unasked-queries")
      : t("oauth2.consent.mcp.write-caution.unasked-rollouts");
  };
  return t("oauth2.consent.mcp.write-caution.text", {
    changes,
    unasked: unasked(),
  });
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
