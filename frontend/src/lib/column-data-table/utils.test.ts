import { create } from "@bufbuild/protobuf";
import { expect, test, vi } from "vitest";
import {
  getLevelTag,
  getSemanticTypeTag,
  getStringTag,
  LEVEL_TAG_KEY,
  withLevelTag,
  withSemanticTypeTag,
  withStringTag,
} from "@/lib/sensitive-data/catalogTags";
import {
  type DatabaseCatalog,
  DatabaseCatalogSchema,
} from "@/types/proto-es/v1/database_catalog_service_pb";
import {
  updateColumnCatalog,
  updateDatabaseTags,
  updateTableCatalog,
} from "./utils";

const mocks = vi.hoisted(() => ({
  getOrFetchDatabaseCatalog: vi.fn(),
  updateDatabaseCatalog: vi.fn<(catalog: DatabaseCatalog) => Promise<void>>(
    async () => {}
  ),
  pushNotification: vi.fn(),
}));

vi.mock("@/stores/app", () => ({
  useAppStore: { getState: () => mocks },
}));
vi.mock("@/stores", () => ({ pushNotification: mocks.pushNotification }));
vi.mock("@/lib/i18n", () => ({
  default: { t: (key: string) => `translated:${key}` },
}));

test("updates multiple columns and uses the provided localized notification", async () => {
  const catalog = create(DatabaseCatalogSchema, {
    name: "instances/instance/databases/database/catalog",
    schemas: [
      {
        name: "public",
        tables: [
          {
            name: "customers",
            tags: withLevelTag({}, 3),
            kind: {
              case: "columns",
              value: {
                columns: [
                  {
                    name: "email",
                    labels: { owner: "sales" },
                    tags: withLevelTag({}, 2),
                  },
                  { name: "id", tags: withSemanticTypeTag({}, "existing") },
                ],
              },
            },
          },
        ],
      },
    ],
  });
  mocks.getOrFetchDatabaseCatalog.mockResolvedValue(catalog);

  await updateColumnCatalog({
    database: "instances/instance/databases/database",
    schema: "public",
    table: "customers",
    column: ["email", "phone"],
    columnCatalog: (current) => ({
      tags: withSemanticTypeTag(current.tags, "bb.email"),
    }),
    notification: "Updated",
  });

  expect(mocks.updateDatabaseCatalog).toHaveBeenCalledTimes(1);
  const updated = mocks.updateDatabaseCatalog.mock.calls[0]?.[0];
  const table = updated?.schemas[0]?.tables[0];
  expect(table?.tags[LEVEL_TAG_KEY]?.value).toEqual({
    case: "intValue",
    value: 3,
  });
  const columns =
    table?.kind.case === "columns" ? table.kind.value.columns : [];
  expect(columns.map((column) => column.name)).toEqual([
    "email",
    "id",
    "phone",
  ]);
  expect(columns.map((column) => getSemanticTypeTag(column.tags))).toEqual([
    "bb.email",
    "existing",
    "bb.email",
  ]);
  expect(columns[0]?.labels).toEqual({ owner: "sales" });
  expect(columns[0]?.tags[LEVEL_TAG_KEY]?.value).toEqual({
    case: "intValue",
    value: 2,
  });
  const original =
    catalog.schemas[0]?.tables[0]?.kind.case === "columns"
      ? catalog.schemas[0].tables[0].kind.value.columns
      : [];
  expect(getSemanticTypeTag(original[0]?.tags)).toBe("");
  expect(mocks.pushNotification).toHaveBeenCalledTimes(1);
  expect(mocks.pushNotification).toHaveBeenCalledWith(
    expect.objectContaining({ title: "Updated" })
  );
});

// A store whose catalog is replaced only when a slow update resolves, like the
// real one, so a second save read before the first lands would drop its tags.
const useSlowStore = (initial: DatabaseCatalog) => {
  let stored = initial;
  mocks.getOrFetchDatabaseCatalog.mockImplementation(async () => stored);
  mocks.updateDatabaseCatalog.mockImplementation(async (catalog) => {
    await new Promise((resolve) => setTimeout(resolve, 5));
    stored = catalog;
  });
  return () => stored;
};

test("back-to-back database tag updates both land", async () => {
  mocks.updateDatabaseCatalog.mockClear();
  const current = useSlowStore(
    create(DatabaseCatalogSchema, {
      name: "instances/instance/databases/database/catalog",
    })
  );
  const database = "instances/instance/databases/database";

  await Promise.all([
    updateDatabaseTags({
      database,
      tags: (tags) => withLevelTag(tags, 3),
      notification: "Updated",
    }),
    updateDatabaseTags({
      database,
      tags: (tags) => withStringTag(tags, "classification", "Health"),
      notification: "Updated",
    }),
  ]);

  expect(mocks.updateDatabaseCatalog).toHaveBeenCalledTimes(2);
  expect(getLevelTag(current().tags)).toBe(3);
  expect(getStringTag(current().tags, "classification")).toBe("Health");
});

test("back-to-back table and column updates both land", async () => {
  const current = useSlowStore(
    create(DatabaseCatalogSchema, {
      name: "instances/instance/databases/database/catalog",
      schemas: [{ name: "public", tables: [{ name: "customers" }] }],
    })
  );
  const database = "instances/instance/databases/database";

  await Promise.all([
    updateTableCatalog({
      database,
      schema: "public",
      table: "customers",
      tableCatalog: (table) => ({ tags: withLevelTag(table.tags, 2) }),
      notification: "Updated",
    }),
    updateColumnCatalog({
      database,
      schema: "public",
      table: "customers",
      column: "email",
      columnCatalog: (column) => ({
        tags: withSemanticTypeTag(column.tags, "bb.email"),
      }),
      notification: "Updated",
    }),
  ]);

  const table = current().schemas[0]?.tables[0];
  expect(getLevelTag(table?.tags)).toBe(2);
  const columns =
    table?.kind.case === "columns" ? table.kind.value.columns : [];
  expect(getSemanticTypeTag(columns[0]?.tags)).toBe("bb.email");
});

test("a failed update does not block the next one", async () => {
  const current = useSlowStore(
    create(DatabaseCatalogSchema, {
      name: "instances/instance/databases/database/catalog",
    })
  );
  const database = "instances/instance/databases/database";
  mocks.updateDatabaseCatalog.mockRejectedValueOnce(new Error("denied"));

  const failed = updateDatabaseTags({
    database,
    tags: (tags) => withLevelTag(tags, 4),
    notification: "Updated",
  });
  const next = updateDatabaseTags({
    database,
    tags: (tags) => withLevelTag(tags, 1),
    notification: "Updated",
  });

  await expect(failed).rejects.toThrow("denied");
  await next;
  expect(getLevelTag(current().tags)).toBe(1);
});
