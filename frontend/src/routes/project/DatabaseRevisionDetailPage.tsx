import { LoaderCircle } from "lucide-react";
import { RevisionDetailPanel } from "@/components/revision";
import { autoDatabaseRoute } from "@/utils";
import { DatabaseHistoryLinks } from "./database-detail/DatabaseHistoryLinks";
import { useProjectDatabaseDetail } from "./database-detail/useProjectDatabaseDetail";

export function DatabaseRevisionDetailPage({
  projectId,
  instanceId,
  databaseName,
  revisionId,
  routeQuery,
}: {
  projectId: string;
  instanceId: string;
  databaseName: string;
  revisionId: string;
  routeQuery?: Record<string, string | undefined>;
}) {
  const parent = routeQuery?.parent ?? `instances/${instanceId}`;
  const databaseRouteQuery = { ...routeQuery, parent };
  const detail = useProjectDatabaseDetail({
    parent,
    projectId,
    instanceId,
    databaseName,
  });
  const revisionName = `${detail.databaseName}/revisions/${revisionId}`;

  if (detail.loading) {
    return (
      <div className="flex items-center justify-center py-10">
        <LoaderCircle className="h-4 w-4 animate-spin text-control-light" />
      </div>
    );
  }

  if (!detail.ready) {
    return null;
  }

  const baseDatabaseRoute = autoDatabaseRoute(detail.database);
  const databaseRoute = {
    ...baseDatabaseRoute,
    query: {
      ...databaseRouteQuery,
      ...baseDatabaseRoute.query,
    },
  };

  return (
    <div className="flex min-h-full flex-col gap-y-4 p-4 lg:px-6">
      <DatabaseHistoryLinks
        databaseRoute={databaseRoute}
        databaseName={databaseName}
        tab="revision"
      />

      <RevisionDetailPanel revisionName={revisionName} />
    </div>
  );
}
