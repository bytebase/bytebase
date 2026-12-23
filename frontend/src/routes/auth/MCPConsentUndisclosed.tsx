import { ScrollText } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Alert, AlertActions, AlertRetryButton } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  MCP_CONSENT_ACTION_CLASS,
  MCPConsentActions,
  MCPConsentCard,
  MCPConsentLines,
} from "./MCPConsentCard";

/** Why this page cannot say what approving would grant. */
export type UndisclosedReason = "unknown" | "undisclosable";

interface Props {
  readonly reason: UndisclosedReason;
  /** The workspace and account rows; the switcher lets a SaaS user move to a workspace that permits MCP. */
  readonly facts: ReactNode;
  /** Omitted where re-reading returns the same answer. See retryFor. */
  readonly onRetry?: () => void;
  readonly retrying: boolean;
  readonly onDismiss: () => void;
  readonly dismissing: boolean;
}

/**
 * The consent this page will not collect, because it cannot say what it is for.
 *
 * Every grant this server issues is an MCP grant and the workspace ceiling
 * decides what one is worth, so with no ceiling to disclose there is no Allow:
 * the disclosure is the consent (BOT-106).
 *
 * The button has to go rather than be left to fail. Of the two states, only
 * undisclosable also refuses the POST (backend/api/oauth2/consent_audit.go); a
 * failed read here says nothing about the read the POST makes for itself.
 */
export function MCPConsentUndisclosed({
  reason,
  facts,
  onRetry,
  retrying,
  onDismiss,
  dismissing,
}: Props) {
  const { t } = useTranslation();
  const key = `oauth2.consent.mcp.undisclosed.${reason}`;

  return (
    <MCPConsentCard
      title={t(`${key}.title`)}
      description={t(`${key}.description`)}
      // No mode: this card exists because there is no ceiling to name.
      label={t("oauth2.consent.mcp.undisclosed.policy-label")}
      facts={facts}
      footer={
        <MCPConsentActions>
          <Button
            appearance="outline"
            size="lg"
            className={MCP_CONSENT_ACTION_CLASS}
            disabled={dismissing || retrying}
            onClick={onDismiss}
          >
            {t("common.close")}
          </Button>
        </MCPConsentActions>
      }
    >
      {/* Announce why Allow is absent once the policy read settles. */}
      <Alert
        variant="error"
        description={t(`${key}.line`)}
        actions={
          onRetry ? (
            <AlertActions>
              <AlertRetryButton
                disabled={dismissing || retrying}
                onClick={onRetry}
              >
                {t(`${key}.retry`)}
              </AlertRetryButton>
            </AlertActions>
          ) : undefined
        }
      />
      <div className="flex flex-col gap-2">
        <p className="text-sm text-control-light">
          {t("oauth2.consent.mcp.undisclosed.policy-label")}
        </p>
        <MCPConsentLines
          lines={[
            {
              key: "nothing-approved",
              icon: <ScrollText className="size-4 text-control-light" />,
              text: t("oauth2.consent.mcp.undisclosed.line.nothing-approved"),
            },
          ]}
        />
      </div>
    </MCPConsentCard>
  );
}
