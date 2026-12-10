import { useEffect, useMemo } from "react";
import { useTranslation } from "react-i18next";
import { useAppDatabaseMetadata } from "@/hooks/useAppDatabaseMetadata";
import { useReactiveRoute } from "@/hooks/useReactiveRoute";
import { useConnectionOfCurrentSQLEditorTab } from "@/modules/sql-editor/hooks/useSQLEditorState";
import {
  getSQLEditorTabsState,
  useSQLEditorTabState,
} from "@/modules/sql-editor/store/tab";
import { Engine } from "@/types/proto-es/v1/common_pb";
import { hasSchemaProperty, instanceAllowsSchemaScopedQuery } from "@/utils";
import { ConnectChooser } from "./ConnectChooser";

const SchemaOptionValueUnspecified = "-1";

/**
 * Visible only for engines that support schema-scoped queries.
 * Selected schema persists to the current tab's connection.schema.
 */
export function SchemaChooser() {
  const { t } = useTranslation();
  const { instance, database } = useConnectionOfCurrentSQLEditorTab();

  const engine = instance.engine;
  const databaseName = database.name;
  const tabSchema = useSQLEditorTabState(
    (s) => s.tabsById.get(s.currentTabId)?.connection.schema
  );
  // The ancestor `Panels` drives the metadata fetch; here we only need the
  // cached read.
  const { schemas } = useAppDatabaseMetadata(databaseName, {
    autoFetch: false,
  });

  const show = instanceAllowsSchemaScopedQuery(engine);
  // The server refuses a schema on an engine without schemas. Unknown until
  // the instance loads.
  const hasSchemas =
    engine === Engine.ENGINE_UNSPECIFIED
      ? undefined
      : hasSchemaProperty(engine);

  const options = useMemo(() => {
    const opts = schemas.map((schema) => ({
      value: schema.name,
      label: schema.name || t("db.schema.default"),
    }));
    return [
      {
        value: SchemaOptionValueUnspecified,
        label: t("database.schema.unspecified"),
      },
      ...opts,
    ];
  }, [schemas, t]);

  const value =
    tabSchema === undefined ? SchemaOptionValueUnspecified : tabSchema;
  const isChosen = value !== SchemaOptionValueUnspecified;

  const handleChange = (next: string) => {
    const tabsState = getSQLEditorTabsState();
    const currentTab = tabsState.tabsById.get(tabsState.currentTabId);
    if (!currentTab) return;
    tabsState.updateCurrentTab({
      connection: {
        ...currentTab.connection,
        schema: next === SchemaOptionValueUnspecified ? undefined : next,
      },
    });
  };

  // Seed from URL query parameter on mount and whenever the query param OR
  // the active tab changes, so switching to a new tab with the URL query
  // still present re-seeds the new tab's connection.schema.
  const queryParam = useReactiveRoute().query.schema as string | undefined;
  const currentTabId = useSQLEditorTabState((s) => s.currentTabId);
  useEffect(() => {
    if (hasSchemas && queryParam) handleChange(queryParam);
  }, [queryParam, currentTabId, hasSchemas]);
  useEffect(() => {
    if (hasSchemas === false && tabSchema) {
      handleChange(SchemaOptionValueUnspecified);
    }
  }, [hasSchemas, tabSchema]);

  if (!show) return null;

  return (
    <ConnectChooser
      value={value}
      onChange={handleChange}
      options={options}
      isChosen={isChosen}
      placeholder={t("database.schema.select")}
      dropdownMinWidth={192}
    />
  );
}
