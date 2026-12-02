import { useMemo } from "react";
import { useTranslation } from "react-i18next";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { useDatabaseCatalog } from "@/hooks/useDatabaseCatalog";
import { updateTableCatalog } from "@/lib/column-data-table/utils";
import { getEffectiveLevel } from "@/lib/sensitive-data/catalogTags";
import { getTableCatalog } from "@/stores/app/databaseCatalog";
import { Engine } from "@/types/proto-es/v1/common_pb";
import type {
  Database,
  TableMetadata,
} from "@/types/proto-es/v1/database_service_pb";
import {
  bytesToString,
  getDatabaseEngine,
  getDatabaseProject,
  hasProjectPermissionV2,
  hasSchemaProperty,
} from "@/utils";
import {
  EffectiveLevelHint,
  LevelTagSelect,
  useCatalogTagFeature,
} from "../catalog/CatalogTagControls";

export function TableMetadataTable({
  database,
  schemaName,
  rows,
  loading = false,
  onRowClick,
}: {
  database: Database;
  schemaName: string;
  rows: TableMetadata[];
  loading?: boolean;
  onRowClick?: (table: TableMetadata) => void;
}) {
  const { t } = useTranslation();
  const databaseEngine = getDatabaseEngine(database);
  const showSchemaColumn = hasSchemaProperty(databaseEngine);
  const catalog = useDatabaseCatalog(database.name, false);
  const project = getDatabaseProject(database);
  const hasTagFeature = useCatalogTagFeature();
  const editable =
    hasTagFeature &&
    hasProjectPermissionV2(project, "bb.databaseCatalogs.update");
  const containerLevel = getEffectiveLevel(
    catalog?.tags,
    catalog?.schemas.find((schema) => schema.name === schemaName)?.tags
  );

  const showEngineColumn = databaseEngine !== Engine.POSTGRES;
  const showPartitionedColumn = databaseEngine === Engine.POSTGRES;

  const columns = useMemo(
    () =>
      [
        showSchemaColumn
          ? { key: "schema", label: t("common.schema") }
          : undefined,
        { key: "name", label: t("common.name") },
        { key: "level", label: t("database.catalog-tags.level") },
        showEngineColumn
          ? {
              key: "engine",
              label: t("database.engine"),
            }
          : undefined,
        showPartitionedColumn
          ? {
              key: "partitioned",
              label: t("database.partitioned"),
            }
          : undefined,
        { key: "rowCount", label: t("database.row-count-est") },
        { key: "dataSize", label: t("database.data-size") },
        { key: "indexSize", label: t("database.index-size") },
        { key: "comment", label: t("common.comment") },
      ].filter((column) => column !== undefined),
    [showEngineColumn, showPartitionedColumn, showSchemaColumn, t]
  );

  if (loading) {
    return (
      <div className="rounded-sm border border-dashed border-block-border px-4 py-6 text-sm text-control-light">
        {t("common.loading")}
      </div>
    );
  }

  if (rows.length === 0) {
    return (
      <div className="rounded-sm border border-dashed border-block-border px-4 py-6 text-sm text-control-light">
        -
      </div>
    );
  }

  return (
    <div className="overflow-hidden rounded-sm border border-block-border">
      <Table className="min-w-full">
        <TableHeader className="bg-control-bg">
          <TableRow className="hover:bg-control-bg">
            {columns.map((column) => (
              <TableHead key={column.key}>{column.label}</TableHead>
            ))}
          </TableRow>
        </TableHeader>
        <TableBody className="bg-background">
          {rows.map((table) => {
            const tableCatalog = catalog
              ? getTableCatalog(catalog, schemaName, table.name)
              : undefined;
            const tableTags = tableCatalog?.tags;

            return (
              <TableRow
                key={`${database.name}.${schemaName}.${table.name}`}
                className={onRowClick ? "cursor-pointer" : undefined}
                role={onRowClick ? "button" : undefined}
                tabIndex={onRowClick ? 0 : undefined}
                onClick={onRowClick ? () => onRowClick(table) : undefined}
                onKeyDown={
                  onRowClick
                    ? (event) => {
                        if (event.target !== event.currentTarget) {
                          return;
                        }
                        if (event.key === "Enter" || event.key === " ") {
                          event.preventDefault();
                          onRowClick(table);
                        }
                      }
                    : undefined
                }
              >
                {showSchemaColumn && (
                  <TableCell className="text-main">
                    {schemaName || t("db.schema.default")}
                  </TableCell>
                )}
                <TableCell className="text-main">{table.name}</TableCell>
                <TableCell>
                  <div
                    data-testid={`table-row-level-${table.name}-action`}
                    className="inline-flex flex-wrap items-center gap-2"
                    onClick={(event) => event.stopPropagation()}
                    onMouseDown={(event) => event.stopPropagation()}
                    onPointerDown={(event) => event.stopPropagation()}
                    onKeyDown={(event) => event.stopPropagation()}
                  >
                    <LevelTagSelect
                      tags={tableTags}
                      readonly={!editable}
                      onChange={async (tags) => {
                        await updateTableCatalog({
                          database: database.name,
                          schema: schemaName,
                          table: table.name,
                          tableCatalog: { tags },
                          notification: t("common.updated"),
                        });
                      }}
                    />
                    <EffectiveLevelHint
                      tags={tableTags}
                      effectiveLevel={Math.max(
                        containerLevel,
                        getEffectiveLevel(tableTags)
                      )}
                    />
                  </div>
                </TableCell>
                {showEngineColumn && (
                  <TableCell>{table.engine || "-"}</TableCell>
                )}
                {showPartitionedColumn && (
                  <TableCell>
                    {(table.partitions?.length ?? 0) > 0 ? "True" : ""}
                  </TableCell>
                )}
                <TableCell>{String(table.rowCount)}</TableCell>
                <TableCell>{bytesToString(Number(table.dataSize))}</TableCell>
                <TableCell>{bytesToString(Number(table.indexSize))}</TableCell>
                <TableCell>{table.comment || "-"}</TableCell>
              </TableRow>
            );
          })}
        </TableBody>
      </Table>
    </div>
  );
}
