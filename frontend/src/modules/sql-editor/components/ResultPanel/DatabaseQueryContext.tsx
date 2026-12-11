import { Loader2 } from "lucide-react";
import { useEffect, useRef } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { useElapsedSeconds } from "@/hooks/useElapsed";
import { useExecuteSQL } from "@/hooks/useExecuteSQL";
import type { ResultViewPresentation } from "@/modules/sql-editor/components/ResultView";
import { ResultView } from "@/modules/sql-editor/components/ResultView";
import { getSQLEditorTabsState } from "@/modules/sql-editor/store/tab";
import type {
  SQLEditorDatabaseQueryContext,
  SQLEditorQueryParams,
} from "@/types";
import type { Database } from "@/types/proto-es/v1/database_service_pb";

export interface DatabaseQueryContextProps {
  database: Database;
  context: SQLEditorDatabaseQueryContext;
  presentation?: ResultViewPresentation;
}

/**
 * Three render paths:
 * - EXECUTING — spinner + elapsed-time + cancel button
 * - CANCELLED — re-execute button
 * - default  — `<ResultView>` with the executed result set
 *
 * Auto-runs the query via `useExecuteSQL().runQuery` when status flips to
 * `PENDING`.
 */
export function DatabaseQueryContext({
  database,
  context,
  presentation = "STANDARD",
}: DatabaseQueryContextProps) {
  const { t } = useTranslation();
  const { runQuery } = useExecuteSQL();
  const isExecuting = context.status === "EXECUTING";

  // Trigger run on status === PENDING. Tab store updates surface
  // context.status changes through props; the effect dep array
  // re-fires whenever the status flips back to PENDING (which the
  // re-execute button below does).
  const lastRanContextRef = useRef<string | null>(null);
  useEffect(() => {
    if (context.status !== "PENDING") return;
    const key = `${database.name}:${context.id}`;
    if (lastRanContextRef.current === key) return;
    lastRanContextRef.current = key;
    void runQuery(database, context);
  }, [database, context, runQuery, context.status]);

  const elapsedSeconds = useElapsedSeconds(
    isExecuting ? context.beginTimestampMS : undefined
  );

  const cancelQuery = () => {
    context.abortController?.abort();
    getSQLEditorTabsState().updateDatabaseQueryContext({
      database: database.name,
      contextId: context.id,
      context: { status: "CANCELLED" },
    });
  };

  const execQuery = (params: SQLEditorQueryParams) => {
    const next = getSQLEditorTabsState().updateDatabaseQueryContext({
      database: database.name,
      contextId: context.id,
      context: { params },
    });
    if (!next) return;
    // Reset so the auto-run effect re-fires for this context.
    lastRanContextRef.current = null;
    void runQuery(database, next);
  };

  if (isExecuting) {
    return (
      <div className="w-full h-full flex flex-col justify-center items-center text-sm gap-y-1 bg-background/80">
        <div className="flex items-center gap-x-1">
          <Loader2 className="size-5 animate-spin mr-1" />
          <span>{t("sql-editor.executing-query")}</span>
          <span>-</span>
          <span className="font-mono">
            {elapsedSeconds !== undefined && `${elapsedSeconds}s`}
          </span>
        </div>
        <div>
          <Button size="sm" appearance="outline" onClick={cancelQuery}>
            {t("common.cancel")}
          </Button>
        </div>
      </div>
    );
  }

  if (context.status === "CANCELLED") {
    return (
      <div className="w-full h-full flex flex-col justify-center items-center text-sm gap-y-1 bg-background/80">
        <Button
          size="sm"
          appearance="outline"
          onClick={() => execQuery(context.params)}
        >
          {t("sql-editor.execute-query")}
        </Button>
      </div>
    );
  }

  return (
    <ResultView
      executeParams={context.params}
      database={database}
      resultSet={context.resultSet}
      presentation={presentation}
      execution={
        context.status === "DONE" && presentation === "STANDARD"
          ? { id: context.id, beginTimestampMS: context.beginTimestampMS }
          : undefined
      }
    />
  );
}
