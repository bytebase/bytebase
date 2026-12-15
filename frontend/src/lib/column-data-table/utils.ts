import { create } from "@bufbuild/protobuf";
import { cloneDeep } from "lodash-es";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import type { ErrorReport } from "@/stores/app/types";
import type { ColumnCatalog } from "@/types/proto-es/v1/database_catalog_service_pb";
import {
  ColumnCatalogSchema,
  SchemaCatalogSchema,
  TableCatalog_ColumnsSchema,
  TableCatalogSchema,
} from "@/types/proto-es/v1/database_catalog_service_pb";

export const updateColumnCatalog = async ({
  database,
  schema,
  table,
  column,
  columnCatalog,
  notification,
  report,
}: {
  database: string;
  schema: string;
  table: string;
  column: string | string[];
  columnCatalog: Partial<ColumnCatalog>;
  notification: string;
  report?: ErrorReport;
}) => {
  const dbCatalogStore = useAppStore.getState();
  const catalog = await dbCatalogStore.getOrFetchDatabaseCatalog({
    database,
    report,
  });

  const pendingUpdateCatalog = cloneDeep(catalog);
  let targetSchema = pendingUpdateCatalog.schemas.find(
    (s) => s.name === schema
  );
  if (!targetSchema) {
    targetSchema = create(SchemaCatalogSchema, { name: schema, tables: [] });
    pendingUpdateCatalog.schemas.push(targetSchema);
  }

  let targetTable = targetSchema.tables.find((t) => t.name === table);
  if (!targetTable) {
    targetTable = create(TableCatalogSchema, {
      name: table,
      kind: {
        case: "columns",
        value: create(TableCatalog_ColumnsSchema, {}),
      },
    });
    targetSchema.tables.push(targetTable);
  }
  if (!targetTable.kind || targetTable.kind.case !== "columns") {
    targetTable.kind = {
      case: "columns",
      value: create(TableCatalog_ColumnsSchema, {}),
    };
  }

  const columns = targetTable.kind.value.columns || [];
  for (const name of Array.isArray(column) ? column : [column]) {
    const columnIndex = columns.findIndex((c) => c.name === name);
    if (columnIndex < 0) {
      columns.push(
        create(ColumnCatalogSchema, {
          name,
          semanticType: columnCatalog.semanticType,
          classification: columnCatalog.classification,
          objectSchema: columnCatalog.objectSchema,
        })
      );
    } else {
      columns[columnIndex] = {
        ...columns[columnIndex],
        ...columnCatalog,
      };
    }
  }
  await dbCatalogStore.updateDatabaseCatalog(pendingUpdateCatalog, report);

  pushNotification({
    module: "bytebase",
    style: "SUCCESS",
    title: notification,
  });
};
