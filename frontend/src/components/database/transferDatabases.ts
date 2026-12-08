import { create } from "@bufbuild/protobuf";
import { FieldMaskSchema } from "@bufbuild/protobuf/wkt";
import { databaseServiceClientConnect } from "@/api";
import i18n from "@/lib/i18n";
import { useAppStore } from "@/stores/app";
import {
  BatchUpdateDatabasesRequestSchema,
  type Database,
  DatabaseSchema$ as DatabaseSchema,
  GetDatabaseRequestSchema,
  UpdateDatabaseRequestSchema,
} from "@/types/proto-es/v1/database_service_pb";

export async function transferDatabasesToProject(
  databases: readonly Database[],
  projectName: string
): Promise<void> {
  const current = await Promise.all(
    databases.map((database) =>
      databaseServiceClientConnect.getDatabase(
        create(GetDatabaseRequestSchema, { name: database.name })
      )
    )
  );
  const remaining = current.filter((database, index) => {
    if (database.project === projectName) return false;
    if (database.project !== databases[index].project) {
      throw new Error(i18n.t("database.transfer-source-changed"));
    }
    return true;
  });
  if (remaining.length === 0) return;

  // Batch updates can commit a prefix before failing; re-read before retrying it.
  await useAppStore.getState().batchUpdateDatabases(
    create(BatchUpdateDatabasesRequestSchema, {
      parent: "-",
      requests: remaining.map((database) =>
        create(UpdateDatabaseRequestSchema, {
          database: create(DatabaseSchema, {
            name: database.name,
            project: projectName,
          }),
          updateMask: create(FieldMaskSchema, { paths: ["project"] }),
        })
      ),
    })
  );
}
