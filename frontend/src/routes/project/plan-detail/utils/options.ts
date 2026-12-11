import { Engine } from "@/types/proto-es/v1/common_pb";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import {
  BACKUP_AVAILABLE_ENGINES,
  instanceV1SupportsTransactionMode,
  isolationLevelsForEngines,
} from "@/utils/v1/instance";

export const getPlanOptionVisibility = ({
  databases,
  isSheetBasedDatabaseChange,
  isChangeDatabaseConfig,
}: {
  databases: Database[];
  isChangeDatabaseConfig: boolean;
  isSheetBasedDatabaseChange: boolean;
}) => {
  const hasDatabases = databases.length > 0;
  const showTransactionMode =
    hasDatabases &&
    isSheetBasedDatabaseChange &&
    databases.every(
      ({ instanceResource }) =>
        instanceResource &&
        instanceV1SupportsTransactionMode(instanceResource.engine)
    );
  const showInstanceRole =
    hasDatabases &&
    isSheetBasedDatabaseChange &&
    databases.every(
      (database) => database.instanceResource?.engine === Engine.POSTGRES
    );
  const isolationLevels = isSheetBasedDatabaseChange
    ? isolationLevelsForEngines(
        databases.map(
          (database) =>
            database.instanceResource?.engine ?? Engine.ENGINE_UNSPECIFIED
        )
      )
    : [];
  const showIsolationLevel = isolationLevels.length > 0;
  const showPreBackup =
    hasDatabases &&
    isChangeDatabaseConfig &&
    databases.every((database) =>
      BACKUP_AVAILABLE_ENGINES.includes(
        database.instanceResource?.engine ?? Engine.ENGINE_UNSPECIFIED
      )
    );
  const showGhost =
    hasDatabases &&
    isSheetBasedDatabaseChange &&
    databases.every((database) =>
      allowGhostForDatabase(
        database.instanceResource?.engine ?? Engine.ENGINE_UNSPECIFIED,
        database.instanceResource?.engineVersion ?? ""
      )
    );

  return {
    isolationLevels,
    showGhost,
    showInstanceRole,
    showIsolationLevel,
    showPreBackup,
    showTransactionMode,
    shouldShow:
      showTransactionMode ||
      showInstanceRole ||
      showIsolationLevel ||
      showPreBackup ||
      showGhost,
  };
};

export function allowGhostForDatabase(engine: Engine, engineVersion: string) {
  if (engine === Engine.MYSQL) return engineVersion >= "5.6.0";
  if (engine === Engine.MARIADB) return engineVersion >= "10.6.0";
  return false;
}
