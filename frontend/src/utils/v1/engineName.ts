import { Engine } from "@/types/proto-es/v1/common_pb";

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
