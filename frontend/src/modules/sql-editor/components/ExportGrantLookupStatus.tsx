import { LoaderCircle } from "lucide-react";
import {
  createContext,
  type ReactNode,
  type RefObject,
  useContext,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { Alert, AlertActions, AlertRetryButton } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";

// Tabs can keep the outgoing panel mounted after the next result takes over.
export const ExportGrantResultActiveContext = createContext(true);

// The batch checks the latest execution on each database. The selected
// result can be an older execution, so share recovery, not authorization.
const LookupGroup = createContext<{
  batchFailed: boolean;
  setBatchFailed: (failed: boolean) => void;
  resultRetry: RefObject<(() => void) | null>;
} | null>(null);

export function ExportGrantLookupGroup({ children }: { children: ReactNode }) {
  const [batchFailed, setBatchFailed] = useState(false);
  const resultRetry = useRef<(() => void) | null>(null);
  return (
    <LookupGroup.Provider value={{ batchFailed, setBatchFailed, resultRetry }}>
      {children}
    </LookupGroup.Provider>
  );
}

export function ExportGrantLookupStatus({
  loading,
  failed,
  onRetry,
  batch = false,
}: {
  loading: boolean;
  failed: boolean;
  onRetry: () => void;
  batch?: boolean;
}) {
  const { t } = useTranslation();
  const active = useContext(ExportGrantResultActiveContext);
  const { batchFailed, setBatchFailed, resultRetry } =
    useContext(LookupGroup) ?? {};
  useLayoutEffect(() => {
    if (!active || loading || !failed || !setBatchFailed || !resultRetry)
      return;
    if (batch) {
      setBatchFailed(true);
      return () => setBatchFailed(false);
    }
    resultRetry.current = onRetry;
    return () => {
      if (resultRetry.current === onRetry) resultRetry.current = null;
    };
  }, [active, batch, failed, loading, onRetry, resultRetry, setBatchFailed]);

  if (!active) return null;
  if (loading)
    return (
      <Button size="sm" appearance="secondary" disabled>
        <LoaderCircle className="animate-spin" />
        {t("sql-editor.export-grant-lookup-loading")}
      </Button>
    );
  if (!failed || (!batch && batchFailed)) return null;
  const retry = () => {
    onRetry();
    if (batch) resultRetry?.current?.();
  };
  return (
    <Alert
      variant="error"
      actions={
        <AlertActions>
          <AlertRetryButton onClick={retry}>
            {t("sql-editor.export-grant-lookup-retry")}
          </AlertRetryButton>
        </AlertActions>
      }
    >
      {batch
        ? t("sql-editor.batch-export.lookup-failed")
        : t("sql-editor.export-grant-lookup-failed")}
    </Alert>
  );
}
