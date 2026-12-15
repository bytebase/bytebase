import { LoaderCircle } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { PlanCopyButton } from "@/apps/explain-visualizer/PlanCopyButton";
import {
  QueryPlanI18nProvider,
  type QueryPlanTranslate,
} from "@/apps/explain-visualizer/plan-i18n";
import type { PlanTableLookup } from "@/apps/explain-visualizer/plan-model";
import { QueryPlanToolbar } from "@/apps/explain-visualizer/QueryPlanToolbar";
import { QueryPlanView } from "@/apps/explain-visualizer/QueryPlanView";
import { formatPlanSource } from "@/apps/explain-visualizer/QueryPlanViewer";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Tabs, TabsPanel, TabsTrigger } from "@/components/ui/tabs";
import { Tooltip } from "@/components/ui/tooltip";
import { cn } from "@/lib/utils";
import { AgentHelpButton } from "@/modules/agent/components/AgentHelpButton";
import type { VisualizerEngine } from "@/utils/queryPlanEngines";

export interface InlineQueryPlan {
  source: string;
}

/** Fetches the plan; the signal fires when the reader cancels the load. */
type LoadPlan = (signal: AbortSignal) => Promise<InlineQueryPlan | undefined>;
type PlanOrigin = "execution" | "on-demand";

interface Props {
  rawPlan: string;
  initialPlan?: InlineQueryPlan;
  engine?: VisualizerEngine;
  loadPlan?: LoadPlan;
  // The plan was made on demand for a result that already ran, so it is an
  // estimate of now, not a record of that run.
  estimated?: boolean;
  describeTable?: PlanTableLookup;
  onCancel?: () => void;
  onAnalyze?: (source: string, origin: PlanOrigin) => void;
  disallowCopyingData?: boolean;
}

interface LoadRequest {
  rawPlan: string;
  promise: ReturnType<LoadPlan>;
  abort: () => void;
}

type LoadOutcome = { rawPlan: string } & (
  | { plan: InlineQueryPlan; failure?: never }
  | { failure: string; plan?: never }
);

function TextPlan({
  source,
  disallowCopyingData,
  translate,
}: {
  source: string;
  disallowCopyingData: boolean;
  translate: QueryPlanTranslate;
}) {
  const formatted = useMemo(() => formatPlanSource(source), [source]);
  return (
    <div
      className={cn(
        "flex h-full min-h-0 flex-col",
        disallowCopyingData && "select-none"
      )}
    >
      {disallowCopyingData ? null : (
        // The visualizer's own copy control, so a text-only plan offers the
        // same "Copy plan" as the visualizer's Text tab.
        <div className="flex shrink-0 items-center justify-end px-4 py-2">
          <QueryPlanI18nProvider translate={translate}>
            <PlanCopyButton
              content={formatted}
              label={translate("copy.plan")}
            />
          </QueryPlanI18nProvider>
        </div>
      )}
      <pre className="min-h-0 flex-1 overflow-auto px-4 pb-4 font-mono text-xs leading-4 break-words whitespace-pre-wrap text-main">
        {formatted}
      </pre>
    </div>
  );
}

export function QueryPlanResultView({
  rawPlan,
  initialPlan,
  engine,
  loadPlan,
  estimated = false,
  describeTable,
  onCancel,
  onAnalyze,
  disallowCopyingData = false,
}: Props) {
  const { t } = useTranslation();
  const [outcome, setOutcome] = useState<LoadOutcome>();
  const loadRequest = useRef<LoadRequest | undefined>(undefined);
  // The loader's identity changes with unrelated state (e.g. language); only
  // the plan inputs decide whether to load again.
  const loadPlanRef = useRef(loadPlan);
  loadPlanRef.current = loadPlan;
  const canLoad = !!loadPlan;
  const currentOutcome =
    !initialPlan && canLoad && outcome?.rawPlan === rawPlan
      ? outcome
      : undefined;
  const plan = initialPlan ?? currentOutcome?.plan;
  const loading = !initialPlan && canLoad && !currentOutcome;
  const failure = currentOutcome?.failure;
  const translatePlan = useCallback<QueryPlanTranslate>(
    (key, values) => t(`sql-editor.query-plan-viewer.${key}`, values),
    [t]
  );

  useEffect(() => {
    if (initialPlan || !canLoad) return;
    let cancelled = false;
    if (loadRequest.current?.rawPlan !== rawPlan) {
      const controller = new AbortController();
      loadRequest.current = {
        rawPlan,
        promise: loadPlanRef.current!(controller.signal),
        abort: () => controller.abort(),
      };
    }
    void loadRequest.current.promise
      .then((loaded) => {
        if (cancelled) return;
        setOutcome(
          loaded ? { rawPlan, plan: loaded } : { rawPlan, failure: "" }
        );
      })
      .catch((error: unknown) => {
        if (cancelled) return;
        setOutcome({
          rawPlan,
          failure: error instanceof Error ? error.message : String(error),
        });
      });
    return () => {
      cancelled = true;
    };
  }, [initialPlan, canLoad, rawPlan]);

  const cancel = () => {
    loadRequest.current?.abort();
    loadRequest.current = undefined;
    onCancel?.();
  };

  const isEstimate = estimated || !!currentOutcome?.plan;
  const estimateNote = isEstimate ? (
    <Tooltip content={t("sql-editor.query-plan-estimated")}>
      <Badge variant="default">{t("sql-editor.plan-estimated")}</Badge>
    </Tooltip>
  ) : undefined;
  const source = plan?.source ?? rawPlan;
  const analyzeAction =
    onAnalyze &&
    !disallowCopyingData &&
    !loading &&
    failure === undefined &&
    source.trim() ? (
      <AgentHelpButton
        size="sm"
        appearance="outline"
        onClick={() =>
          onAnalyze(source, isEstimate ? "on-demand" : "execution")
        }
      >
        {t("sql-editor.agent.analyze-plan")}
      </AgentHelpButton>
    ) : null;
  if (plan && engine) {
    return (
      <QueryPlanView
        engine={engine}
        planSource={plan.source}
        textPlanSource={rawPlan || undefined}
        note={estimateNote}
        actions={analyzeAction}
        describeTable={describeTable}
        translate={translatePlan}
        disallowCopyingData={disallowCopyingData}
      />
    );
  }

  if (loading) {
    return (
      <div className="flex min-h-0 flex-1 items-center justify-center gap-2 text-sm text-control-light">
        <LoaderCircle className="size-4 animate-spin" />
        {t("common.loading")}
        {onCancel ? (
          <Button size="sm" appearance="secondary" onClick={cancel}>
            {t("common.cancel")}
          </Button>
        ) : null}
      </div>
    );
  }

  if (failure !== undefined) {
    return (
      <div className="flex min-h-0 flex-1 flex-col gap-2 overflow-y-auto p-4">
        <Alert
          className="shrink-0"
          variant="error"
          title={t("sql-editor.query-plan-load-failed")}
          description={failure || undefined}
        />
        {rawPlan ? (
          <div className="min-h-32 flex-1">
            <TextPlan
              source={rawPlan}
              disallowCopyingData={disallowCopyingData}
              translate={translatePlan}
            />
          </div>
        ) : null}
      </div>
    );
  }

  return (
    <Tabs value="plan" className="flex min-h-0 flex-1 flex-col">
      <QueryPlanToolbar note={estimateNote} actions={analyzeAction}>
        <TabsTrigger value="plan">{t("common.plan")}</TabsTrigger>
      </QueryPlanToolbar>

      <TabsPanel
        value="plan"
        className="mt-0 flex min-h-0 flex-1 flex-col overflow-hidden"
      >
        <TextPlan
          source={source}
          disallowCopyingData={disallowCopyingData}
          translate={translatePlan}
        />
      </TabsPanel>
    </Tabs>
  );
}
