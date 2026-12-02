import { create } from "@bufbuild/protobuf";
import { cloneDeep } from "lodash-es";
import type { CatalogTags } from "@/lib/sensitive-data/catalogTags";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import type {
  ColumnCatalog,
  DatabaseCatalog,
  TableCatalog,
} from "@/types/proto-es/v1/database_catalog_service_pb";
import {
  ColumnCatalogSchema,
  SchemaCatalogSchema,
  TableCatalog_ColumnsSchema,
  TableCatalogSchema,
} from "@/types/proto-es/v1/database_catalog_service_pb";

const catalogWrites = new Map<string, Promise<void>>();

// updateDatabaseCatalog replaces the whole catalog, so writes to one database
// run one at a time and each mutates the catalog its predecessor stored.
// `mutate` returns false to skip the write.
export const mutateDatabaseCatalog = (
  database: string,
  mutate: (pending: DatabaseCatalog) => boolean | void
): Promise<void> => {
  const previous = catalogWrites.get(database) ?? Promise.resolve();
  const write = previous.then(async () => {
    const store = useAppStore.getState();
    const catalog = await store.getOrFetchDatabaseCatalog({ database });
    const pending = cloneDeep(catalog);
    if (mutate(pending) === false) {
      return;
    }
    await store.updateDatabaseCatalog(pending);
  });
  const settled = write.catch(() => {});
  catalogWrites.set(database, settled);
  void settled.then(() => {
    if (catalogWrites.get(database) === settled) {
      catalogWrites.delete(database);
    }
  });
  return write;
};

export const updateColumnCatalog = async ({
  database,
  schema,
  table,
  column,
  columnCatalog,
  notification,
}: {
  database: string;
  schema: string;
  table: string;
  column: string | string[];
  // A function receives each column's current catalog, so per-column fields
  // such as other tags survive the update.
  columnCatalog:
    | Partial<ColumnCatalog>
    | ((current: ColumnCatalog) => Partial<ColumnCatalog>);
  notification: string;
}) => {
  await mutateDatabaseCatalog(database, (pendingUpdateCatalog) => {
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
      const current =
        columnIndex < 0
          ? create(ColumnCatalogSchema, { name })
          : columns[columnIndex];
      const patch =
        typeof columnCatalog === "function"
          ? columnCatalog(current)
          : columnCatalog;
      const next = { ...current, ...patch, name };
      if (columnIndex < 0) {
        columns.push(next);
      } else {
        columns[columnIndex] = next;
      }
    }
  });

  pushNotification({
    module: "bytebase",
    style: "SUCCESS",
    title: notification,
  });
};

export const updateTableCatalog = async ({
  database,
  schema,
  table,
  tableCatalog,
  notification,
}: {
  database: string;
  schema: string;
  table: string;
  tableCatalog:
    | Partial<TableCatalog>
    | ((current: TableCatalog) => Partial<TableCatalog>);
  notification: string;
}) => {
  await mutateDatabaseCatalog(database, (pendingUpdateCatalog) => {
    let targetSchema = pendingUpdateCatalog.schemas.find(
      (s) => s.name === schema
    );
    if (!targetSchema) {
      targetSchema = create(SchemaCatalogSchema, { name: schema, tables: [] });
      pendingUpdateCatalog.schemas.push(targetSchema);
    }

    const tableIndex = targetSchema.tables.findIndex((t) => t.name === table);
    const current =
      tableIndex < 0
        ? create(TableCatalogSchema, {
            name: table,
            kind: {
              case: "columns",
              value: create(TableCatalog_ColumnsSchema, {}),
            },
          })
        : targetSchema.tables[tableIndex];
    const patch =
      typeof tableCatalog === "function" ? tableCatalog(current) : tableCatalog;
    const next = { ...current, ...patch, name: table };
    if (tableIndex < 0) {
      targetSchema.tables.push(next);
    } else {
      targetSchema.tables[tableIndex] = next;
    }
  });

  pushNotification({
    module: "bytebase",
    style: "SUCCESS",
    title: notification,
  });
};

// Replaces the tags attached to the database itself.
export const updateDatabaseTags = async ({
  database,
  tags,
  notification,
}: {
  database: string;
  tags: (current: CatalogTags) => CatalogTags;
  notification: string;
}) => {
  await mutateDatabaseCatalog(database, (pendingUpdateCatalog) => {
    pendingUpdateCatalog.tags = tags(pendingUpdateCatalog.tags);
  });

  pushNotification({
    module: "bytebase",
    style: "SUCCESS",
    title: notification,
  });
};
