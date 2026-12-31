import { ExternalLink } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import {
  Alert,
  AlertActions,
  alertActionLinkClassName,
} from "@/components/ui/alert";
import { useAppStore } from "@/stores/app";

export type ConnectionFailureCategory =
  | "auth_failed"
  | "network_unreachable"
  | "permission_denied"
  | "ssl_tls_failed"
  | "timeout"
  | "unsupported_engine"
  | "unknown";

const connectionFailureCategorySet = new Set<ConnectionFailureCategory>([
  "auth_failed",
  "network_unreachable",
  "permission_denied",
  "ssl_tls_failed",
  "timeout",
  "unsupported_engine",
  "unknown",
]);

export const connectionFailureCategoryHeader =
  "bytebase-connection-failure-category";

export const normalizeConnectionFailureCategory = (
  value: string | null | undefined
): ConnectionFailureCategory => {
  if (!value) return "unknown";
  if (connectionFailureCategorySet.has(value as ConnectionFailureCategory)) {
    return value as ConnectionFailureCategory;
  }
  return "unknown";
};

export function ConnectionRecovery({
  category,
  className,
  evidence,
  actions,
  compact = false,
  refused = false,
  hostNotFound = false,
}: Readonly<{
  category: ConnectionFailureCategory;
  className?: string;
  evidence?: ReactNode;
  actions?: ReactNode;
  compact?: boolean;
  refused?: boolean;
  hostNotFound?: boolean;
}>) {
  const { t } = useTranslation();
  const isSaaSMode = useAppStore((s) => s.isSaaSMode());
  const recovery = {
    auth_failed: {
      title: t("instance.connection-recovery.auth.title"),
      description: t("instance.connection-recovery.auth.description"),
      steps: [
        t("instance.connection-recovery.auth.steps.credentials"),
        t("instance.connection-recovery.auth.steps.method"),
        t("instance.connection-recovery.auth.steps.retry"),
      ],
    },
    network_unreachable: {
      title: t("instance.connection-recovery.network.title"),
      description: isSaaSMode
        ? t("instance.connection-recovery.network.description-saas")
        : t("instance.connection-recovery.network.description-self-hosted"),
      steps: [
        t("instance.connection-recovery.network.steps.address"),
        isSaaSMode
          ? t("instance.connection-recovery.network.steps.firewall-saas")
          : t(
              "instance.connection-recovery.network.steps.firewall-self-hosted"
            ),
        t("instance.connection-recovery.network.steps.private-network"),
      ],
    },
    permission_denied: {
      title: t("instance.connection-recovery.permission.title"),
      description: t("instance.connection-recovery.permission.description"),
      steps: [
        t("instance.connection-recovery.permission.steps.account"),
        t("instance.connection-recovery.permission.steps.database"),
        t("instance.connection-recovery.permission.steps.workflow"),
      ],
    },
    timeout: {
      title: t("instance.connection-recovery.timeout.title"),
      description: isSaaSMode
        ? t("instance.connection-recovery.timeout.description-saas")
        : t("instance.connection-recovery.timeout.description-self-hosted"),
      steps: [
        t("instance.connection-recovery.timeout.steps.load"),
        t("instance.connection-recovery.timeout.steps.retry"),
        t("instance.connection-recovery.timeout.steps.route"),
      ],
    },
    ssl_tls_failed: {
      title: t("instance.connection-recovery.tls.title"),
      description: t("instance.connection-recovery.tls.description"),
      steps: [
        t("instance.connection-recovery.tls.steps.certificates"),
        t("instance.connection-recovery.tls.steps.hostname"),
        t("instance.connection-recovery.tls.steps.mode"),
      ],
    },
    unsupported_engine: {
      title: t("instance.connection-recovery.unsupported.title"),
      description: t("instance.connection-recovery.unsupported.description"),
      steps: [
        t("instance.connection-recovery.unsupported.steps.engine"),
        t("instance.connection-recovery.unsupported.steps.retry"),
        t("instance.connection-recovery.unsupported.steps.version"),
      ],
    },
    unknown: {
      title: t("instance.connection-recovery.unknown.title"),
      description: t("instance.connection-recovery.unknown.description"),
      steps: [
        t("instance.connection-recovery.unknown.steps.fields"),
        t("instance.connection-recovery.unknown.steps.help"),
        isSaaSMode
          ? t("instance.connection-recovery.unknown.steps.logs-saas")
          : t("instance.connection-recovery.unknown.steps.logs-self-hosted"),
      ],
    },
  }[category];

  const docsHref = isSaaSMode
    ? "https://docs.bytebase.com/get-started/cloud#prerequisites"
    : "https://docs.bytebase.com/get-started/connect/overview?source=console";

  const details = (
    <>
      {evidence}
      <ul className="mt-2 list-disc pl-5 text-sm leading-5">
        {recovery.steps.slice(compact ? 1 : 0).map((step) => (
          <li key={step}>{step}</li>
        ))}
      </ul>
    </>
  );

  if (compact) {
    return (
      <Alert
        variant="error"
        title={
          hostNotFound
            ? t("instance.connection-recovery.network.host-not-found-title")
            : refused
              ? t("instance.connection-recovery.network.refused")
              : recovery.title
        }
        description={recovery.steps[0]}
        className={className}
        actions={
          <AlertActions>
            {actions}
            <a
              className="inline-flex items-center gap-1 text-compact font-medium text-accent hover:text-main hover:underline"
              href={docsHref}
              target="_blank"
              rel="noreferrer"
            >
              {t("instance.connection-recovery.docs")}
              <ExternalLink className="size-3.5 shrink-0" aria-hidden="true" />
            </a>
          </AlertActions>
        }
      >
        <details className="mt-2">
          <summary className="w-fit cursor-pointer text-compact font-medium text-accent hover:text-main">
            {t("instance.connection-recovery.show-full-error")}
          </summary>
          {details}
        </details>
      </Alert>
    );
  }

  return (
    <Alert
      variant="warning"
      title={
        hostNotFound ? (
          <span id="host-lookup-error">{t("instance.host-not-found")}</span>
        ) : refused ? (
          t("instance.connection-recovery.network.refused")
        ) : (
          recovery.title
        )
      }
      description={recovery.description}
      className={className}
      actions={
        <AlertActions>
          <a
            className={alertActionLinkClassName()}
            href={docsHref}
            target="_blank"
            rel="noreferrer"
          >
            {t("instance.connection-recovery.docs")}
            <ExternalLink className="size-3.5 shrink-0" />
          </a>
          {actions}
        </AlertActions>
      }
    >
      {details}
    </Alert>
  );
}
