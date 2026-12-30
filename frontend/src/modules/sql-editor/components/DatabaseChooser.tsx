import { Database, SquareStack } from "lucide-react";
import { useTranslation } from "react-i18next";
import { EngineIcon } from "@/components/EngineIcon";
import { EnvironmentLabel } from "@/components/EnvironmentLabel";
import { Tooltip } from "@/components/ui/tooltip";
import { ConnectionChooserButton } from "@/modules/sql-editor/components/ConnectionChooserButton";
import { useConnectionOfCurrentSQLEditorTab } from "@/modules/sql-editor/hooks/useSQLEditorState";
import { useSQLEditorStore } from "@/modules/sql-editor/store";
import { useSQLEditorEditorState } from "@/modules/sql-editor/store/editor";
import {
  useCurrentSQLEditorTab,
  useIsInBatchMode,
} from "@/modules/sql-editor/store/tab";
import {
  isValidDatabaseName,
  isValidInstanceName,
  isValidProjectName,
} from "@/types";
import {
  extractDatabaseResourceName,
  getDatabaseEnvironment,
  getInstanceResource,
} from "@/utils";

type DatabaseChooserProps = {
  readonly disabled?: boolean;
};

/**
 * Breadcrumb-style chooser showing the current connection
 * (Environment > Instance > Database). Click opens the connection panel.
 */
export function DatabaseChooser({ disabled = false }: DatabaseChooserProps) {
  const { t } = useTranslation();
  const setShowConnectionPanel = useSQLEditorStore(
    (s) => s.setShowConnectionPanel
  );
  const { database } = useConnectionOfCurrentSQLEditorTab();

  const currentTab = useCurrentSQLEditorTab();
  const isInBatchMode = useIsInBatchMode();
  const projectContextReady = useSQLEditorEditorState(
    (s) => s.projectContextReady
  );
  const projectName = useSQLEditorEditorState((s) => s.project);

  const instance = getInstanceResource(database);
  const environment = getDatabaseEnvironment(database);
  const databaseName = extractDatabaseResourceName(database.name).databaseName;

  const isConnected =
    !!currentTab &&
    isValidInstanceName(instance.name) &&
    isValidDatabaseName(database.name);
  const hasProject = isValidProjectName(projectName);

  const handleClick = () => {
    setShowConnectionPanel(true);
  };

  return (
    <ConnectionChooserButton
      disabled={disabled || !projectContextReady || !hasProject}
      onClick={handleClick}
      className="overflow-hidden"
    >
      {hasProject && isConnected ? (
        <div className="flex flex-row items-center gap-1.5 text-main truncate">
          {isInBatchMode && (
            <Tooltip content={t("sql-editor.batch-query.batch")}>
              <SquareStack className="size-4 text-control-light" />
            </Tooltip>
          )}
          <EnvironmentLabel environmentName={environment.name} />
          <span aria-hidden="true" className="text-control-light">
            /
          </span>
          <div className="flex items-center gap-1 min-w-0">
            <EngineIcon engine={instance.engine} className="size-4 shrink-0" />
            <span className="truncate">{instance.title}</span>
          </div>
          <span aria-hidden="true" className="text-control-light">
            /
          </span>
          <div className="flex items-center gap-1 min-w-0 truncate">
            <Database className="size-3.5 shrink-0 text-control-light" />
            <span className="truncate font-medium">{databaseName}</span>
          </div>
        </div>
      ) : hasProject ? (
        <span className="text-control">
          {t("sql-editor.select-a-database-to-start")}
        </span>
      ) : (
        <span className="text-control">
          {t("sql-editor.select-a-project-to-choose-a-database")}
        </span>
      )}
    </ConnectionChooserButton>
  );
}
