import { create } from "@bufbuild/protobuf";
import { expect, test, vi } from "vitest";
import {
  getSemanticTypeTag,
  LEVEL_TAG_KEY,
  withLevelTag,
  withSemanticTypeTag,
} from "@/lib/sensitive-data/catalogTags";
import {
  type DatabaseCatalog,
  DatabaseCatalogSchema,
} from "@/types/proto-es/v1/database_catalog_service_pb";
import { updateColumnCatalog } from "./utils";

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
