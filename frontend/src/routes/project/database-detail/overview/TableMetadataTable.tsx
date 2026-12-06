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
import { Engine } from "@/types/proto-es/v1/common_pb";
import type {
  Database,
  TableMetadata,
} from "@/types/proto-es/v1/database_service_pb";
import { bytesToString, getDatabaseEngine, hasSchemaProperty } from "@/utils";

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
  const showEngineColumn = databaseEngine !== Engine.POSTGRES;
  const showPartitionedColumn = databaseEngine === Engine.POSTGRES;

  const columns = useMemo(
    () =>
      [
        showSchemaColumn
          ? { key: "schema", label: t("common.schema") }
          : undefined,
        { key: "name", label: t("common.name") },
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
          {rows.map((table) => (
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
              {showEngineColumn && <TableCell>{table.engine || "-"}</TableCell>}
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
          ))}
        </TableBody>
      </Table>
    </div>
  );
}
