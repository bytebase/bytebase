import i18n from "@/lib/i18n";
import { isValidInstanceName, unknownInstance } from "@/types";
import { Engine } from "@/types/proto-es/v1/common_pb";
// Using proto-es types directly, no conversions needed
import type {
  Instance,
  InstanceResource,
} from "@/types/proto-es/v1/instance_service_pb";
import {
  type DataSource,
  DataSourceType,
} from "@/types/proto-es/v1/instance_service_pb";
import { PlanType } from "@/types/proto-es/v1/subscription_service_pb";
import { appStoreUtilBridge } from "@/utils/app-store-bridge";

type InstanceOrEngine = Instance | InstanceResource | Engine;

export function instanceV1Name(instance: Instance | InstanceResource) {
  const currentPlan = appStoreUtilBridge()?.currentPlan() ?? PlanType.FREE;
  let name = instance.title;
  // For unknown instance, we will use the name as the title.
  if (instance.title === unknownInstance().title) {
    name = extractInstanceResourceName(instance.name);
  }
  if (
    isValidInstanceName(instance.name) &&
    !instance.activation &&
    currentPlan !== PlanType.FREE
  ) {
    name += ` (${i18n.t("common.no-license")})`;
  }
  return name;
}

export const extractInstanceResourceName = (name: string) => {
  const pattern = /(?:^|\/)instances\/([^/]+)(?:$|\/)/;
  const matches = name.match(pattern);
  return matches?.[1] ?? "";
};

export const readableDataSourceType = (type: DataSourceType): string => {
  if (type === DataSourceType.ADMIN) {
    return i18n.t("data-source.admin");
  } else if (type === DataSourceType.READ_ONLY) {
    return i18n.t("data-source.read-only");
  } else {
    return "Unknown";
  }
};

export const hostPortOfDataSource = (ds: DataSource | undefined): string => {
  if (!ds) {
    return "";
  }
  // GCP data sources (Spanner, BigQuery) identify the target by
  // project ID (+ instance ID); host/port only optionally override
  // the Google API endpoint.
  if (ds.projectId) {
    if (ds.instanceId) {
      return `projects/${ds.projectId}/instances/${ds.instanceId}`;
    }
    return ds.projectId;
  }
  const parts = [ds.host];
  if (ds.port) {
    parts.push(ds.port);
  }
  return parts.join(":");
};

export const hostPortOfInstanceV1 = (instance: Instance | InstanceResource) => {
  const ds =
    instance.dataSources.find((ds) => ds.type === DataSourceType.ADMIN) ??
    instance.dataSources[0];
  return hostPortOfDataSource(ds);
};

export const supportedEngineV1List = () => {
  return [
    Engine.MYSQL,
    Engine.POSTGRES,
    Engine.ORACLE,
    Engine.MSSQL,
    Engine.SNOWFLAKE,
    Engine.CLICKHOUSE,
    Engine.MONGODB,
    Engine.REDIS,
    Engine.TIDB,
    Engine.OCEANBASE,
    Engine.SPANNER,
    Engine.REDSHIFT,
    Engine.MARIADB,
    Engine.STARROCKS,
    Engine.HIVE,
    Engine.ELASTICSEARCH,
    Engine.BIGQUERY,
    Engine.DYNAMODB,
    Engine.DATABRICKS,
    Engine.COCKROACHDB,
    Engine.COSMOSDB,
    Engine.CASSANDRA,
    Engine.TRINO,
    Engine.DORIS,
  ];
};

export const instanceV1HasAlterSchema = (
  instanceOrEngine: InstanceOrEngine
): boolean => {
  return engineOfInstanceV1(instanceOrEngine) !== Engine.REDIS;
};

export const enginesSupportCreateDatabase = () => {
  return [
    Engine.MYSQL,
    Engine.POSTGRES,
    Engine.MSSQL,
    Engine.SNOWFLAKE,
    Engine.CLICKHOUSE,
    Engine.MONGODB,
    Engine.TIDB,
    Engine.OCEANBASE,
    Engine.REDSHIFT,
    Engine.MARIADB,
    Engine.STARROCKS,
    Engine.HIVE,
    Engine.COCKROACHDB,
    Engine.DORIS,
  ];
};

export const instanceV1HasSSL = (
  instanceOrEngine: InstanceOrEngine
): boolean => {
  const engine = engineOfInstanceV1(instanceOrEngine);
  return [
    Engine.CLICKHOUSE,
    Engine.MYSQL,
    Engine.TIDB,
    Engine.POSTGRES,
    Engine.COCKROACHDB,
    Engine.REDIS,
    Engine.ORACLE,
    Engine.MARIADB,
    Engine.OCEANBASE,
    Engine.STARROCKS,
    Engine.DORIS,
    Engine.MONGODB,
    Engine.ELASTICSEARCH,
    Engine.MSSQL,
    Engine.CASSANDRA,
    Engine.TRINO,
  ].includes(engine);
};

export const instanceV1HasSSH = (
  instanceOrEngine: InstanceOrEngine
): boolean => {
  const engine = engineOfInstanceV1(instanceOrEngine);
  return [
    Engine.MYSQL,
    Engine.TIDB,
    Engine.MARIADB,
    Engine.OCEANBASE,
    Engine.POSTGRES,
    Engine.REDIS,
  ].includes(engine);
};

export const instanceV1HasExtraParameters = (
  instanceOrEngine: InstanceOrEngine
): boolean => {
  const engine = engineOfInstanceV1(instanceOrEngine);
  return [
    Engine.MYSQL,
    Engine.TIDB,
    Engine.MARIADB,
    Engine.OCEANBASE,
    Engine.POSTGRES,
    Engine.ORACLE,
    Engine.MSSQL,
    Engine.MONGODB,
  ].includes(engine);
};

export const instanceV1HasCollationAndCharacterSet = (
  instanceOrEngine: InstanceOrEngine
) => {
  const engine = engineOfInstanceV1(instanceOrEngine);

  const excludedList: Engine[] = [
    Engine.MONGODB,
    Engine.CLICKHOUSE,
    Engine.SNOWFLAKE,
    Engine.REDSHIFT,
    Engine.STARROCKS,
    Engine.DORIS,
    Engine.COSMOSDB,
  ];
  return !excludedList.includes(engine);
};

export const instanceV1AllowsCrossDatabaseQuery = (
  instanceOrEngine: InstanceOrEngine
) => {
  const engine = engineOfInstanceV1(instanceOrEngine);
  return [
    Engine.MYSQL,
    Engine.TIDB,
    Engine.CLICKHOUSE,
    Engine.MARIADB,
    Engine.OCEANBASE,
    Engine.STARROCKS,
    Engine.DORIS,
  ].includes(engine);
};

export const instanceV1AllowsExplain = (instanceOrEngine: InstanceOrEngine) => {
  const engine = engineOfInstanceV1(instanceOrEngine);
  return [
    Engine.MYSQL,
    Engine.MARIADB,
    Engine.TIDB,
    Engine.CLICKHOUSE,
    Engine.COCKROACHDB,
    Engine.DATABRICKS,
    Engine.ELASTICSEARCH,
    Engine.HIVE,
    Engine.MSSQL,
    Engine.ORACLE,
    Engine.POSTGRES,
    Engine.REDSHIFT,
    Engine.SNOWFLAKE,
    Engine.STARROCKS,
    Engine.DORIS,
    Engine.SPANNER,
    Engine.TRINO,
    Engine.OCEANBASE,
    Engine.MONGODB,
  ].includes(engine);
};

export const instanceV1SupportsExternalTable = (
  instanceOrEngine: InstanceOrEngine
) => {
  const engine = engineOfInstanceV1(instanceOrEngine);
  return [Engine.POSTGRES, Engine.HIVE].includes(engine);
};

export const instanceV1SupportsPackage = (
  instanceOrEngine: InstanceOrEngine
) => {
  const engine = engineOfInstanceV1(instanceOrEngine);
  return [Engine.ORACLE].includes(engine);
};

export const instanceV1SupportsSequence = (
  instanceOrEngine: InstanceOrEngine
) => {
  const engine = engineOfInstanceV1(instanceOrEngine);
  return [Engine.POSTGRES].includes(engine);
};

export const instanceV1SupportsTrigger = (
  instanceOrEngine: InstanceOrEngine
) => {
  const engine = engineOfInstanceV1(instanceOrEngine);
  return [Engine.MYSQL].includes(engine);
};

export const instanceV1SupportsColumn = (
  instanceOrEngine: InstanceOrEngine
) => {
  const engine = engineOfInstanceV1(instanceOrEngine);
  return ![Engine.MONGODB, Engine.COSMOSDB].includes(engine);
};

export const instanceV1SupportsIndex = (instanceOrEngine: InstanceOrEngine) => {
  const engine = engineOfInstanceV1(instanceOrEngine);
  return ![Engine.SNOWFLAKE].includes(engine);
};

export const instanceV1MaskingForNoSQL = (
  instanceOrEngine: InstanceOrEngine
) => {
  const engine = engineOfInstanceV1(instanceOrEngine);
  return [Engine.MONGODB, Engine.COSMOSDB, Engine.ELASTICSEARCH].includes(
    engine
  );
};

export const engineOfInstanceV1 = (
  instanceOrEngine: InstanceOrEngine
): Engine => {
  if (typeof instanceOrEngine === "number") {
    return instanceOrEngine;
  }
  return instanceOrEngine.engine;
};

const ENGINE_NAMES: Partial<Record<Engine, string>> = {
  [Engine.CLICKHOUSE]: "ClickHouse",
  [Engine.MYSQL]: "MySQL",
  [Engine.POSTGRES]: "PostgreSQL",
  [Engine.COCKROACHDB]: "CockroachDB",
  [Engine.SNOWFLAKE]: "Snowflake",
  [Engine.TIDB]: "TiDB",
  [Engine.MONGODB]: "MongoDB",
  [Engine.SPANNER]: "Spanner",
  [Engine.REDIS]: "Redis",
  [Engine.ORACLE]: "Oracle",
  [Engine.MSSQL]: "MSSQL",
  [Engine.REDSHIFT]: "Redshift",
  [Engine.MARIADB]: "MariaDB",
  [Engine.OCEANBASE]: "OceanBase (MySQL)",
  [Engine.STARROCKS]: "StarRocks",
  [Engine.DORIS]: "Doris",
  [Engine.HIVE]: "Hive",
  [Engine.ELASTICSEARCH]: "Elasticsearch",
  [Engine.BIGQUERY]: "BigQuery",
  [Engine.DYNAMODB]: "DynamoDB",
  [Engine.DATABRICKS]: "Databricks",
  [Engine.COSMOSDB]: "CosmosDB",
  [Engine.CASSANDRA]: "Cassandra",
  [Engine.TRINO]: "Trino",
};

export const engineNameV1 = (type: Engine): string => ENGINE_NAMES[type] ?? "";

// The server refuses a query schema on any other engine (engines.Schemas).
export const hasSchemaProperty = (databaseEngine: Engine) => {
  return [
    Engine.POSTGRES,
    Engine.SNOWFLAKE,
    Engine.MSSQL,
    Engine.REDSHIFT,
    Engine.COCKROACHDB,
    Engine.SPANNER,
    Engine.TRINO,
    Engine.DATABRICKS,
  ].includes(databaseEngine);
};

export const instanceAllowsSchemaScopedQuery = (
  instanceOrEngine: InstanceOrEngine
) => {
  const engine = engineOfInstanceV1(instanceOrEngine);
  return engine !== Engine.MSSQL && hasSchemaProperty(engine);
};

export const hasTableEngineProperty = (instanceOrEngine: InstanceOrEngine) => {
  const engine = engineOfInstanceV1(instanceOrEngine);
  return ![
    Engine.POSTGRES,
    Engine.COCKROACHDB,
    Engine.SNOWFLAKE,
    Engine.MONGODB,
    Engine.COSMOSDB,
  ].includes(engine);
};

export const hasIndexSizeProperty = (instanceOrEngine: InstanceOrEngine) => {
  const engine = engineOfInstanceV1(instanceOrEngine);
  return ![Engine.CLICKHOUSE, Engine.SNOWFLAKE].includes(engine);
};

export const RE_GCP_PROJECT_ID = /^[a-z\d.:-]+$/;
export const RE_GCP_INSTANCE_ID = /^[a-z\d-]+$/;

export const getFixedPrimaryKey = (engine: Engine) => {
  // For MySQL and TiDB, the name of a primary key is always PRIMARY.
  if ([Engine.MYSQL, Engine.TIDB].includes(engine)) {
    return "PRIMARY";
  }
  return undefined;
};

// supportGetStringSchema returns true if the engine supports getting schema string.
export const supportGetStringSchema = (engine: Engine) => {
  return [
    Engine.MYSQL,
    Engine.OCEANBASE,
    Engine.POSTGRES,
    Engine.TIDB,
    Engine.CLICKHOUSE,
    Engine.REDSHIFT,
    Engine.ORACLE,
    Engine.MSSQL,
  ].includes(engine);
};

// instanceV1SupportsTransactionMode returns true if the engine supports configurable transaction mode.
export const instanceV1SupportsTransactionMode = (engine: Engine): boolean => {
  // Exclude NoSQL databases that don't have traditional SQL transactions
  const noSQLEngines = [
    Engine.MONGODB,
    Engine.REDIS,
    Engine.DYNAMODB,
    Engine.COSMOSDB,
    Engine.CASSANDRA,
    Engine.ELASTICSEARCH,
  ];

  return !noSQLEngines.includes(engine);
};

// Engines that support schema diff rollback (generate reverse DDL via schema comparison)
// These engines compute a metadata diff in backend via schema.DiffMigration
export const instanceV1SupportsSchemaRollback = (engine: Engine): boolean => {
  return [
    Engine.MYSQL,
    Engine.OCEANBASE,
    Engine.TIDB,
    Engine.POSTGRES,
    Engine.ORACLE,
    Engine.MSSQL,
  ].includes(engine);
};

export type IsolationLevel =
  | "READ_UNCOMMITTED"
  | "READ_COMMITTED"
  | "REPEATABLE_READ"
  | "SERIALIZABLE";

export const ISOLATION_LEVELS: IsolationLevel[] = [
  "READ_UNCOMMITTED",
  "READ_COMMITTED",
  "REPEATABLE_READ",
  "SERIALIZABLE",
];

// The levels each engine runs a change script's -- txn-isolation directive at.
// A level the engine refuses or silently runs as another is left out: TiDB
// and Oracle refuse theirs; Postgres, OceanBase and CockroachDB run READ
// UNCOMMITTED as READ COMMITTED, and CockroachDB, by default, REPEATABLE READ
// as SERIALIZABLE.
const ENGINE_ISOLATION_LEVELS = new Map<Engine, IsolationLevel[]>([
  [Engine.MYSQL, ISOLATION_LEVELS],
  [Engine.MARIADB, ISOLATION_LEVELS],
  [Engine.MSSQL, ISOLATION_LEVELS],
  [Engine.TIDB, ["READ_COMMITTED", "REPEATABLE_READ"]],
  [Engine.OCEANBASE, ["READ_COMMITTED", "REPEATABLE_READ", "SERIALIZABLE"]],
  [Engine.POSTGRES, ["READ_COMMITTED", "REPEATABLE_READ", "SERIALIZABLE"]],
  [Engine.ORACLE, ["READ_COMMITTED", "SERIALIZABLE"]],
  [Engine.COCKROACHDB, ["READ_COMMITTED", "SERIALIZABLE"]],
]);

// isolationLevelsForEngines returns the levels every engine runs, none when
// there is no engine or one of them takes no isolation directive.
export const isolationLevelsForEngines = (
  engines: Engine[]
): IsolationLevel[] => {
  if (engines.length === 0) {
    return [];
  }
  return ISOLATION_LEVELS.filter((level) =>
    engines.every((engine) =>
      ENGINE_ISOLATION_LEVELS.get(engine)?.includes(level)
    )
  );
};

// Engines whose prior backup a change can request.
export const BACKUP_AVAILABLE_ENGINES = [
  Engine.MYSQL,
  Engine.MARIADB,
  Engine.TIDB,
  Engine.MSSQL,
  Engine.ORACLE,
  Engine.POSTGRES,
];
