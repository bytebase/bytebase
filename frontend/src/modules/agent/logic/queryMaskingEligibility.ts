import { useAppStore } from "@/stores/app";
import { Engine } from "@/types/proto-es/v1/common_pb";
import { getMaskingSetup } from "./tools/maskingSetup";
import type { AgentQueryMaskingEligibility } from "./types";

// Mirrors the ColumnMasking and DocumentMasking capabilities in
// backend/common/engines/engines.go.
const MASKING_ENGINES = new Set<Engine>([
  Engine.BIGQUERY,
  Engine.CASSANDRA,
  Engine.COSMOSDB,
  Engine.ELASTICSEARCH,
  Engine.MARIADB,
  Engine.MONGODB,
  Engine.MSSQL,
  Engine.MYSQL,
  Engine.OCEANBASE,
  Engine.ORACLE,
  Engine.POSTGRES,
  Engine.REDSHIFT,
  Engine.SNOWFLAKE,
  Engine.SPANNER,
  Engine.TIDB,
  Engine.TRINO,
]);

// An uncached database has no engine evidence, which does not block the offer.
function engineSupportsMasking(database: string): boolean {
  const engine =
    useAppStore.getState().databasesByName?.[database]?.instanceResource
      ?.engine;
  return (
    engine === undefined ||
    engine === Engine.ENGINE_UNSPECIFIED ||
    MASKING_ENGINES.has(engine)
  );
}

export async function resolveQueryMaskingEligibility(
  workspaceName: string,
  database: string
): Promise<AgentQueryMaskingEligibility> {
  if (!/^workspaces\/(?!-$)[A-Za-z0-9_-]+$/.test(workspaceName))
    return { database, allowed: false };
  try {
    if (!engineSupportsMasking(database)) return { database, allowed: false };
    const setup = await getMaskingSetup({ workspaceName });
    const global = setup.steps.find((step) => step.id === "global-masking");
    return {
      database,
      allowed:
        setup.features.masking === "available" &&
        global?.configure.status === "allowed" &&
        global.readAccess.status === "allowed",
    };
  } catch {
    return { database, allowed: false };
  }
}
