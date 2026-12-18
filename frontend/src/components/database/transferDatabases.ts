import { create } from "@bufbuild/protobuf";
import { FieldMaskSchema } from "@bufbuild/protobuf/wkt";
import { databaseServiceClientConnect } from "@/api";
import i18n from "@/lib/i18n";
import { useAppStore } from "@/stores/app";
import {
  BatchGetDatabasesRequestSchema,
  BatchUpdateDatabasesRequestSchema,
  type Database,
  DatabaseSchema$ as DatabaseSchema,
  ListDatabasesRequestSchema,
  UpdateDatabaseRequestSchema,
} from "@/types/proto-es/v1/database_service_pb";
import { celString } from "@/utils/v1/celLiteral";
import { extractDatabaseResourceName } from "@/utils/v1/database";

const findDatabaseInWorkspace = async (
  name: string,
  workspaceName: string
): Promise<Database> => {
  const { instance, database, databaseName } =
    extractDatabaseResourceName(name);
  if (database !== name) {
    throw new Error(i18n.t("database.transfer-source-changed"));
  }

  const filter = `instance == ${celString(instance)} && name.contains(${celString(databaseName)})`;
  let pageToken = "";
  do {
    const response = await databaseServiceClientConnect.listDatabases(
      create(ListDatabasesRequestSchema, {
        parent: workspaceName,
        filter,
        pageSize: 100,
        pageToken,
      })
    );
    const current = response.databases.find(
      (database) => database.name === name
    );
    if (current) return current;
    pageToken = response.nextPageToken;
  } while (pageToken);

  throw new Error(i18n.t("database.transfer-source-changed"));
};

export async function transferDatabasesToProject(
  databases: readonly Database[],
  projectName: string,
  workspaceName?: string
): Promise<void> {
  // Workspace transfers must also work with list/update-only custom roles.
  const current =
    workspaceName === undefined
      ? (
          await databaseServiceClientConnect.batchGetDatabases(
            create(BatchGetDatabasesRequestSchema, {
              parent: "-",
              names: databases.map((database) => database.name),
            })
          )
        ).databases
      : await Promise.all(
          databases.map((database) =>
            findDatabaseInWorkspace(database.name, workspaceName)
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
