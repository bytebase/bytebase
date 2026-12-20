import { ScrollText, X } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { MCPSetting_Capability } from "@/types/proto-es/v1/setting_service_pb";
import {
  MCPConsentCard,
  MCPConsentLines,
  MCPConsentMode,
} from "./MCPConsentCard";

interface Props {
  readonly workspaceTitle: string;
  /** The workspace and account rows; the switcher lets a SaaS user move to a workspace that permits MCP. */
  readonly facts: ReactNode;
  readonly onDismiss: () => void;
  readonly dismissing: boolean;
}

/**
 * The consent a disabled workspace never grants.
 *
 * This stops the person before they press Approve. Dismissing posts a denial
 * rather than walking history back, so the client waiting on the callback gets
 * access_denied instead of nothing; that path returns before the ceiling check
 * (backend/api/oauth2/authorize.go), so it writes no ceiling-refusal row. The
 * audit line here is about an attempt that reaches the grant path anyway,
 * which the backend refuses and records (backend/api/oauth2/consent_audit.go).
 */
export function MCPConsentDisabled({
  workspaceTitle,
  facts,
  onDismiss,
  dismissing,
}: Props) {
  const { t } = useTranslation();

  return (
    <MCPConsentCard
      title={t("oauth2.consent.mcp.disabled.title")}
      // The workspace load is fire-and-forget and swallows its error, so the
      // title can be empty. Naming a workspace with nothing in the blank reads
      // worse than not naming one.
      description={
        <span className="wrap-anywhere">
          {workspaceTitle
            ? t("oauth2.consent.mcp.disabled.description", {
                workspace: workspaceTitle,
              })
            : t("oauth2.consent.mcp.disabled.description-no-workspace")}
        </span>
      }
      label={t("oauth2.consent.mcp.disabled.policy-label")}
      facts={
        <>
          {facts}
          <MCPConsentMode
            label={t("oauth2.consent.mcp.disabled.policy-label")}
            mode={MCPSetting_Capability.DISABLED}
          />
        </>
      }
      footer={
        <div className="flex flex-col gap-2 border-t border-block-border px-4 py-3 sm:px-6 sm:py-4">
          <Button
            appearance="outline"
            size="lg"
            className="sm:min-w-38 sm:self-end"
            disabled={dismissing}
            onClick={onDismiss}
          >
            {t("common.close")}
          </Button>
          <p className="text-xs text-control-light text-center sm:text-right">
            {t("oauth2.consent.mcp.disabled.ask-admin")}
          </p>
        </div>
      }
    >
      <MCPConsentLines
        lines={[
          {
            key: "no-session",
            icon: <X className="size-4 text-error" />,
            text: t("oauth2.consent.mcp.disabled.line.no-session"),
          },
          {
            key: "recorded",
            icon: <ScrollText className="size-4 text-control-light" />,
            text: t("oauth2.consent.mcp.disabled.line.recorded"),
          },
        ]}
      />
    </MCPConsentCard>
  );
}
