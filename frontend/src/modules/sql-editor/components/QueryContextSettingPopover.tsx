import { orderBy } from "lodash-es";
import { ChevronDown } from "lucide-react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { MaxRowCountSelect } from "@/components/MaxRowCountSelect";
import { Button } from "@/components/ui/button";
import { IconButton } from "@/components/ui/icon-button";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { Tooltip } from "@/components/ui/tooltip";
import { cn } from "@/lib/utils";
import {
  useConnectionOfCurrentSQLEditorTab,
  useSQLEditorQueryDataPolicy,
} from "@/modules/sql-editor/hooks/useSQLEditorState";
import {
  getSQLEditorEditorState,
  useSQLEditorEditorState,
} from "@/modules/sql-editor/store/editor";
import {
  getSQLEditorTabsState,
  useSQLEditorTabState,
} from "@/modules/sql-editor/store/tab";
import { Engine } from "@/types/proto-es/v1/common_pb";
import type { DataSource } from "@/types/proto-es/v1/instance_service_pb";
import {
  DataSource_RedisType,
  DataSourceType,
} from "@/types/proto-es/v1/instance_service_pb";
import { QueryOption_RedisRunCommandsOn } from "@/types/proto-es/v1/sql_service_pb";
import {
  getInstanceResource,
  keyboardShortcutStr,
  readableDataSourceType,
} from "@/utils";

type Props = {
  readonly disabled?: boolean;
  readonly size?: "sm" | "md";
  readonly explainDisabled?: boolean;
  /** Why the user cannot explain here; disables Explain and says so. */
  readonly explainDisabledReason?: string;
  /** Plans what Run would run, without running it. */
  readonly onExplain?: () => void;
};

/**
 * Run's dropdown: Explain, then the query data source, Redis command mode, and
 * max row count.
 */
export function QueryContextSettingPopover({
  disabled = false,
  size = "sm",
  explainDisabled = false,
  explainDisabledReason,
  onExplain,
}: Props) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const { database, connection: connectionRef } =
    useConnectionOfCurrentSQLEditorTab();
  const project = useSQLEditorEditorState((s) => s.project);

  const currentTabMode = useSQLEditorTabState(
    (s) => s.tabsById.get(s.currentTabId)?.mode
  );
  const resultRowsLimit = useSQLEditorEditorState((s) => s.resultRowsLimit);
  const redisCommandOption = useSQLEditorEditorState(
    (s) => s.redisCommandOption
  );
  const queryDataPolicy = useSQLEditorQueryDataPolicy(project);

  const show = currentTabMode !== "ADMIN";

  const instance = useMemo(() => getInstanceResource(database), [database]);

  const showRedisConfig = useMemo(
    () => instance.engine === Engine.REDIS,
    [instance]
  );

  const selectedDataSourceId = useMemo(
    () => connectionRef?.dataSourceId ?? "",
    [connectionRef]
  );

  const dataSources = useMemo(
    () => orderBy(instance.dataSources, "type"),
    [instance]
  );

  const selectedDataSource = useMemo(
    () => instance.dataSources.find((ds) => ds.id === selectedDataSourceId),
    [instance, selectedDataSourceId]
  );

  const dataSourceUnaccessibleReason = (
    dataSource: DataSource
  ): string | undefined => {
    if (!queryDataPolicy || queryDataPolicy.allowAdminDataSource) {
      return undefined;
    }
    if (dataSource.type !== DataSourceType.ADMIN) {
      return undefined;
    }
    const readOnlyDataSources = dataSources.filter(
      (ds) => ds.type === DataSourceType.READ_ONLY
    );
    if (readOnlyDataSources.length === 0) {
      return undefined;
    }
    return t(
      "sql-editor.query-context.admin-data-source-is-disallowed-to-query"
    );
  };

  const onDataSourceSelected = (dataSourceId: string) => {
    if (!connectionRef) return;
    const nextConnection = { ...connectionRef };
    if (dataSourceId) {
      nextConnection.dataSourceId = dataSourceId;
    } else {
      delete nextConnection.dataSourceId;
    }
    getSQLEditorTabsState().updateCurrentTab({ connection: nextConnection });
  };

  if (!show) return null;

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        render={
          <IconButton
            tooltip
            type="button"
            icon={ChevronDown}
            aria-label={t("sql-editor.query-context.settings")}
            appearance="solid"
            size={size}
            disabled={disabled}
            className="rounded-l-none border-l border-primary-text/50 focus-visible:relative"
          />
        }
      />
      <PopoverContent
        side="bottom"
        align="start"
        aria-label={t("sql-editor.query-context.settings")}
      >
        <div className="flex flex-col gap-1">
          {onExplain && (
            <Tooltip
              content={explainDisabledReason ?? t("sql-editor.explain-hint")}
              side="right"
              render={<div className="-mx-2 flex" />}
            >
              <Button
                appearance="secondary"
                size="md"
                className="flex-1 justify-between gap-4 font-normal"
                disabled={explainDisabled || !!explainDisabledReason}
                onKeyDown={(event) => {
                  // The focused Explain hint otherwise consumes the first Escape.
                  if (event.key === "Escape") setOpen(false);
                }}
                onClick={() => {
                  setOpen(false);
                  onExplain();
                }}
              >
                <span>{t("sql-editor.explain")}</span>
                <span className="text-xs text-control-light">
                  {keyboardShortcutStr("cmd_or_ctrl+E")}
                </span>
              </Button>
            </Tooltip>
          )}

          {/* Data source radio group */}
          <div className={cn(onExplain && "border-t pt-1")}>
            <p className="mb-1 textinfolabel">
              {t("data-source.select-query-data-source")}
            </p>
            <RadioGroup
              className="max-w-44 flex-col items-stretch gap-1"
              value={selectedDataSourceId}
              onValueChange={(value) => onDataSourceSelected(String(value))}
            >
              <RadioGroupItem value="">
                {t("data-source.automatic-query-data-source")}
              </RadioGroupItem>
              {dataSources.map((ds) => {
                const reason = dataSourceUnaccessibleReason(ds);
                const radio = (
                  <RadioGroupItem
                    value={ds.id}
                    disabled={Boolean(reason)}
                    contentClassName="min-w-0"
                  >
                    <div className="max-w-36 flex items-center">
                      <span className="text-xs opacity-60 shrink-0">
                        {readableDataSourceType(ds.type)}
                      </span>
                      <span className="ml-1 truncate">{ds.username}</span>
                    </div>
                  </RadioGroupItem>
                );
                return (
                  <Tooltip key={ds.id} content={reason} side="right">
                    {radio}
                  </Tooltip>
                );
              })}
            </RadioGroup>
          </div>

          {/* Redis cluster config */}
          {showRedisConfig && (
            <Tooltip
              content={
                selectedDataSource?.redisType === DataSource_RedisType.CLUSTER
                  ? null
                  : t("sql-editor.redis-command.only-for-cluster")
              }
              side="right"
            >
              <div className="border-t pt-1">
                <p className="mb-1 textinfolabel">
                  {t("sql-editor.redis-command.self")}
                </p>
                <RadioGroup
                  className="max-w-44 flex-col items-stretch gap-1"
                  value={String(redisCommandOption)}
                  onValueChange={(value) => {
                    getSQLEditorEditorState().setRedisCommandOption(
                      Number(value) as QueryOption_RedisRunCommandsOn
                    );
                  }}
                  aria-disabled={
                    selectedDataSource?.redisType !==
                    DataSource_RedisType.CLUSTER
                  }
                >
                  <RadioGroupItem
                    value={String(QueryOption_RedisRunCommandsOn.SINGLE_NODE)}
                    disabled={
                      selectedDataSource?.redisType !==
                      DataSource_RedisType.CLUSTER
                    }
                  >
                    {t("sql-editor.redis-command.single-node")}
                  </RadioGroupItem>
                  <RadioGroupItem
                    value={String(QueryOption_RedisRunCommandsOn.ALL_NODES)}
                    disabled={
                      selectedDataSource?.redisType !==
                      DataSource_RedisType.CLUSTER
                    }
                  >
                    {t("sql-editor.redis-command.all-nodes")}
                  </RadioGroupItem>
                </RadioGroup>
              </div>
            </Tooltip>
          )}

          {/* Max row count */}
          <div className="border-t pt-1">
            <MaxRowCountSelect
              value={resultRowsLimit ?? 1000}
              onChange={(n) => {
                getSQLEditorEditorState().setResultRowsLimit(n);
              }}
              maximum={Math.min(
                queryDataPolicy?.maximumResultRows ?? 100_000,
                100_000
              )}
              quaternary
            />
          </div>
        </div>
      </PopoverContent>
    </Popover>
  );
}
