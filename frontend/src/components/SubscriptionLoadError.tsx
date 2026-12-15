import { RefreshCw } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Alert, AlertActions } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useAppStore } from "@/stores/app";

export function SubscriptionLoadError({ className }: { className?: string }) {
  const { t } = useTranslation();
  const loadSubscription = useAppStore((state) => state.loadSubscription);
  const pending = useAppStore((state) => !!state.subscriptionRequest);

  return (
    <Alert
      variant="error"
      className={className}
      title={t("subscription.load-failed")}
      actions={
        <AlertActions>
          <Button
            type="button"
            size="sm"
            appearance="outline"
            disabled={pending}
            aria-busy={pending}
            onClick={() => void loadSubscription()}
          >
            {t("common.retry")}
            <RefreshCw className={pending ? "animate-spin" : undefined} />
          </Button>
        </AlertActions>
      }
    />
  );
}
