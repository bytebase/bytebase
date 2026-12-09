import type { QueryResult_PostgresError } from "@/types/proto-es/v1/sql_service_pb";

export function PostgresError({ error }: { error: QueryResult_PostgresError }) {
  if (!error.detail && !error.hint && !error.where) return null;

  return (
    <dl
      className="mt-1 grid gap-1 text-sm text-main"
      style={{ gridTemplateColumns: "auto minmax(0, 1fr)" }}
    >
      {error.detail && (
        <>
          <dt>DETAIL:</dt>
          <dd className="wrap-anywhere">{error.detail}</dd>
        </>
      )}
      {error.hint && (
        <>
          <dt>HINT:</dt>
          <dd className="wrap-anywhere">{error.hint}</dd>
        </>
      )}
      {error.where && (
        <>
          <dt>WHERE:</dt>
          <dd className="wrap-anywhere">{error.where}</dd>
        </>
      )}
    </dl>
  );
}
