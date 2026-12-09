import { ChevronRight } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { AlertActions } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from "@/components/ui/collapsible";
import { agentControlIconSize } from "@/components/ui/styles.stylex";
import { cn } from "@/lib/utils";

export function AgentErrorDetailsTrigger() {
  const { t } = useTranslation();
  return (
    <CollapsibleTrigger
      render={<Button size="sm" appearance="secondary" />}
      className="group h-auto min-h-7 min-w-0 w-fit max-w-full gap-1.5 py-1 whitespace-normal wrap-anywhere"
      data-agent-error-details
    >
      <ChevronRight
        size={agentControlIconSize.compactLabel}
        className="shrink-0 group-aria-expanded:rotate-90"
        aria-hidden="true"
      />
      <span className="min-w-0 wrap-anywhere">
        {t("error-page.error-details")}
      </span>
    </CollapsibleTrigger>
  );
}

export function AgentErrorDetails({
  error,
  actions,
}: {
  error?: string | null;
  actions?: ReactNode;
}) {
  if (!error && !actions) return null;
  const details = error && (
    <Collapsible className={cn(!actions && "mt-1")}>
      <AgentErrorDetailsTrigger />
      <AgentErrorDetailsPanel error={error} />
    </Collapsible>
  );
  return actions ? (
    <div className="mt-2 flex min-w-0 flex-col gap-2" data-agent-error-footer>
      {details}
      <AlertActions className="mt-0" data-agent-error-actions>
        {actions}
      </AlertActions>
    </div>
  ) : (
    details
  );
}

export function AgentErrorDetailsPanel({ error }: { error: string }) {
  return (
    <CollapsiblePanel className="pt-1">
      <pre className="max-h-40 overflow-auto whitespace-pre-wrap break-words font-mono text-xs">
        {error}
      </pre>
    </CollapsiblePanel>
  );
}
