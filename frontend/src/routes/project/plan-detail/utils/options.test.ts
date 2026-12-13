// @vitest-environment node
import { describe, expect, test } from "vitest";
import { Engine } from "@/types/proto-es/v1/common_pb";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import { getPlanOptionVisibility } from "./options";

const databaseWithEngine = (engine: Engine, engineVersion = "") =>
  ({
    instanceResource: {
      engine,
      engineVersion,
    },
  }) as Database;

describe("getPlanOptionVisibility", () => {
  test("shows MySQL sheet-backed change options", () => {
    expect(
      getPlanOptionVisibility({
        databases: [databaseWithEngine(Engine.MYSQL, "8.0.0")],
        isChangeDatabaseConfig: true,
        isSheetBasedDatabaseChange: true,
      })
    ).toMatchObject({
      shouldShow: true,
      showGhost: true,
      showIsolationLevel: true,
      showPreBackup: true,
      showTransactionMode: true,
    });
  });

  test("shows pre-backup for MariaDB change database configs", () => {
    expect(
      getPlanOptionVisibility({
        databases: [databaseWithEngine(Engine.MARIADB, "10.11.0")],
        isChangeDatabaseConfig: true,
        isSheetBasedDatabaseChange: true,
      })
    ).toMatchObject({
      showPreBackup: true,
    });
  });

  test("hides sheet-only options for release-backed specs", () => {
    expect(
      getPlanOptionVisibility({
        databases: [databaseWithEngine(Engine.POSTGRES, "15.0")],
        isChangeDatabaseConfig: true,
        isSheetBasedDatabaseChange: false,
      })
    ).toMatchObject({
      shouldShow: true,
      showGhost: false,
      showInstanceRole: false,
      showPreBackup: true,
      showTransactionMode: false,
    });
  });

  test("offers only the isolation levels every target engine runs", () => {
    const levels = (...engines: Engine[]) =>
      getPlanOptionVisibility({
        databases: engines.map((engine) => databaseWithEngine(engine)),
        isChangeDatabaseConfig: true,
        isSheetBasedDatabaseChange: true,
      }).isolationLevels;
    expect(levels(Engine.MARIADB)).toEqual([
      "READ_UNCOMMITTED",
      "READ_COMMITTED",
      "REPEATABLE_READ",
      "SERIALIZABLE",
    ]);
    expect(levels(Engine.TIDB)).toEqual(["READ_COMMITTED", "REPEATABLE_READ"]);
    expect(levels(Engine.OCEANBASE)).toEqual([
      "READ_COMMITTED",
      "REPEATABLE_READ",
      "SERIALIZABLE",
    ]);
    expect(levels(Engine.MSSQL)).toEqual([
      "READ_UNCOMMITTED",
      "READ_COMMITTED",
      "REPEATABLE_READ",
      "SERIALIZABLE",
    ]);
    expect(levels(Engine.POSTGRES)).toEqual([
      "READ_COMMITTED",
      "REPEATABLE_READ",
      "SERIALIZABLE",
    ]);
    expect(levels(Engine.ORACLE)).toEqual(["READ_COMMITTED", "SERIALIZABLE"]);
    expect(levels(Engine.COCKROACHDB)).toEqual([
      "READ_COMMITTED",
      "SERIALIZABLE",
    ]);
    expect(levels(Engine.CLICKHOUSE)).toEqual([]);
    expect(levels(Engine.MYSQL, Engine.TIDB)).toEqual([
      "READ_COMMITTED",
      "REPEATABLE_READ",
    ]);
    expect(levels(Engine.ORACLE, Engine.TIDB)).toEqual(["READ_COMMITTED"]);
    expect(levels(Engine.MYSQL, Engine.CLICKHOUSE)).toEqual([]);
  });

  test("hides all options until target databases are loaded", () => {
    expect(
      getPlanOptionVisibility({
        databases: [],
        isChangeDatabaseConfig: true,
        isSheetBasedDatabaseChange: true,
      })
    ).toMatchObject({
      shouldShow: false,
      showGhost: false,
      showInstanceRole: false,
      showIsolationLevel: false,
      showPreBackup: false,
      showTransactionMode: false,
    });
  });
});
