import { type IRange, Selection } from "monaco-editor";
import type { ReactNode } from "react";
import { flushSync } from "react-dom";
import { useTranslation } from "react-i18next";
import { positionWithOffset } from "@/components/monaco/utils";
import { Alert, AlertActions } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { AgentHelpButton } from "@/modules/agent/components/AgentHelpButton";
import { activeSQLEditorRef } from "@/modules/sql-editor/components/StandardPanel/state";
import { sqlEditorEvents } from "@/modules/sql-editor/model/events";
import { useSQLEditorStore } from "@/modules/sql-editor/store";
import type { SQLEditorQueryParams, SQLResultSetV1 } from "@/types";
import type { QueryResult } from "@/types/proto-es/v1/sql_service_pb";
import { PostgresError } from "./PostgresError";
import { statementAsTyped } from "./statementText";

interface ErrorViewProps {
  error?: string;
  executeParams?: SQLEditorQueryParams;
  result?: QueryResult;
  resultSet?: SQLResultSetV1;
  recoveryAction?: ReactNode;
  // Shown below the error where no action recovers from it.
  hint?: string;
  onDiagnose?: () => void;
}

export function ErrorView({
  error,
  executeParams,
  result,
  resultSet,
  recoveryAction,
  hint,
  onDiagnose,
}: ErrorViewProps) {
  const { t } = useTranslation();

  const failed = result ?? resultSet?.results.find((item) => item.error);
  const failingStatement = failed?.statement.trim();
  const detailedError = failed?.detailedError;
  const errorPosition =
    detailedError?.case === "syntaxError"
      ? detailedError.value.startPosition
      : undefined;
  const position =
    errorPosition && errorPosition.line > 0
      ? positionWithOffset(
          errorPosition.line,
          errorPosition.column,
          executeParams?.selection
        )
      : undefined;

  const canShowInEditor = !!position || !!failingStatement;

  const findStatementRange = (): IRange | undefined => {
    if (!failingStatement) return undefined;

    const editor = activeSQLEditorRef.value;
    const model = editor?.getModel();
    if (!model) return undefined;

    const statement = statementAsTyped(failingStatement);
    if (!statement) return undefined;
    let matches = model.findMatches(
      statement,
      false,
      false,
      false,
      null,
      false
    );
    if (matches.length > 0) return matches[0].range;

    matches = model.findMatches(
      `${statement};`,
      false,
      false,
      false,
      null,
      false
    );
    if (matches.length > 0) return matches[0].range;
    return undefined;
  };

  const positionLabel = position
    ? `L${position[0]}:C${position[1]}`
    : t("sql-editor.show-in-editor");

  const showInEditor = () => {
    let range: IRange | undefined;
    if (position) {
      const [line, col] = position;
      range = new Selection(line, col, line, col);
    } else {
      range = findStatementRange();
    }
    if (range) {
      const store = useSQLEditorStore.getState();
      if (store.resultPanelMaximized) {
        flushSync(() => store.setResultPanelMaximized(false));
      }
      void sqlEditorEvents.emit("set-editor-selection", range);
    }
  };

  return (
    <Alert
      variant="error"
      className="shrink-0"
      actions={
        canShowInEditor || onDiagnose || recoveryAction ? (
          <AlertActions>
            {canShowInEditor && (
              <Button
                size="sm"
                appearance="secondary"
                className="h-auto min-h-7 max-w-full py-1 whitespace-normal wrap-anywhere"
                onClick={showInEditor}
              >
                {positionLabel}
              </Button>
            )}
            {onDiagnose && (
              <AgentHelpButton onClick={onDiagnose}>
                {t("sql-editor.agent.diagnose-error")}
              </AgentHelpButton>
            )}
            {recoveryAction}
          </AlertActions>
        ) : undefined
      }
    >
      <span className="wrap-anywhere">{error ?? failed?.error}</span>
      {detailedError?.case === "postgresError" && (
        <PostgresError error={detailedError.value} />
      )}
      {hint && <div className="mt-1">{hint}</div>}
    </Alert>
  );
}
