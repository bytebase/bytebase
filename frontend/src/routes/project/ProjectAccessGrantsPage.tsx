import { useCallback, useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import {
  AdvancedSearch,
  emptySearchParams,
  type ScopeOption,
  type SearchParams,
  type ValueOption,
} from "@/components/AdvancedSearch";
import { ComponentPermissionGuard } from "@/components/ComponentPermissionGuard";
import { EngineIcon } from "@/components/EngineIcon";
import { FeatureAttention } from "@/components/FeatureAttention";
import { ListEmpty, ListResults } from "@/components/ListFeedback";
import {
  ProjectPageContent,
  ProjectPageFooter,
  ProjectPageLayout,
  ProjectPageToolbar,
} from "@/components/ProjectPageLayout";
import { TimeRangePicker } from "@/components/TimeRangePicker";
import { useCurrentUser } from "@/hooks/useAppState";
import { useLatestRef } from "@/hooks/useLatestRef";
import { PagedTableFooter, usePagedData } from "@/hooks/usePagedData";
import { useProjectByName } from "@/hooks/useProjectByName";
import {
  type AccessGrantSortDir,
  type AccessGrantSortKey,
  AccessGrantsTable,
} from "@/modules/access-control/AccessGrantsTable";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import type { AccessGrantFilter as AccessFilter } from "@/stores/app/types";
import { projectNamePrefix } from "@/stores/modules/v1/common";
import type { AccessGrant } from "@/types/proto-es/v1/access_grant_service_pb";
import { AccessGrant_Status } from "@/types/proto-es/v1/access_grant_service_pb";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import type { Issue } from "@/types/proto-es/v1/issue_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import {
  type AccessGrantDisplayStatus,
  getAccessGrantDisplayStatus,
  getDefaultPagination,
  hasProjectPermissionV2,
} from "@/utils";
import { extractDatabaseResourceName } from "@/utils/v1/database";

function hashCode(str: string): number {
  let hash = 0;
  for (let i = 0; i < str.length; i++) {
    hash = (hash << 5) - hash + str.charCodeAt(i);
    hash |= 0;
  }
  return Math.abs(hash);
}

function getValuesFromScopes(params: SearchParams, id: string): string[] {
  return params.scopes.filter((s) => s.id === id).map((s) => s.value);
}

function getValueFromScopes(params: SearchParams, id: string): string {
  return params.scopes.find((s) => s.id === id)?.value ?? "";
}

function mapDatabase(db: Database) {
  const { databaseName: dbName } = extractDatabaseResourceName(db.name);
  const inst = db.instanceResource;
  const envId = (db.effectiveEnvironment ?? db.environment ?? "")
    .split("/")
    .pop();
  return {
    value: db.name,
    dbName,
    instanceTitle: inst?.title ?? "",
    envId: envId ?? "",
    engine: inst?.engine,
  };
}

export function ProjectAccessGrantsPage({ projectId }: { projectId: string }) {
  const { t } = useTranslation();
  // subscribe to re-render on project cache change
  const projectsByName = useAppStore((s) => s.projectsByName);
  void projectsByName;
  const listUsers = useAppStore((state) => state.listUsers);
  const listAccessGrants = useAppStore((state) => state.listAccessGrants);
  const fetchIssueByName = useAppStore((state) => state.fetchIssueByName);
  const activateAccessGrant = useAppStore((state) => state.activateAccessGrant);
  const revokeAccessGrant = useAppStore((state) => state.revokeAccessGrant);
  const currentUser = useCurrentUser();

  const projectName = `${projectNamePrefix}${projectId}`;
  const project = useProjectByName(projectName);

  const hasJITFeature = useAppStore((s) =>
    s.hasInstanceFeature(PlanFeature.FEATURE_JIT)
  );
  const canList = useMemo(
    () =>
      project ? hasProjectPermissionV2(project, "bb.accessGrants.list") : false,
    [project]
  );
  const canActivate = useMemo(
    () =>
      project
        ? hasProjectPermissionV2(project, "bb.accessGrants.activate")
        : false,
    [project]
  );
  const canRevoke = useMemo(
    () =>
      project
        ? hasProjectPermissionV2(project, "bb.accessGrants.revoke")
        : false,
    [project]
  );

  // --- Search state ---
  const [searchParams, setSearchParams] =
    useState<SearchParams>(emptySearchParams);

  // --- Sort state ---
  const [sortKey, setSortKey] = useState<AccessGrantSortKey | "">("");
  const [sortDir, setSortDir] = useState<AccessGrantSortDir>("desc");

  const [issueByGrantName, setIssueByGrantName] = useState<Map<string, Issue>>(
    new Map()
  );

  // Server-side search for database filter options
  const searchDatabases = useCallback(
    async (keyword: string): Promise<ValueOption[]> => {
      if (!project || !hasProjectPermissionV2(project, "bb.databases.list")) {
        return [];
      }
      const result = await useAppStore.getState().fetchDatabases({
        parent: projectName,
        pageSize: getDefaultPagination(),
        filter: keyword ? { query: keyword } : undefined,
      });
      return result.databases.map((db) => {
        const mapped = mapDatabase(db);
        return {
          value: mapped.value,
          keywords: [
            mapped.dbName,
            mapped.instanceTitle,
            mapped.envId,
            mapped.value,
          ],
          custom: true,
          render: () => (
            <span className="inline-flex items-center gap-x-1">
              {mapped.engine && (
                <EngineIcon engine={mapped.engine} className="h-4 w-4" />
              )}
              <span>{mapped.instanceTitle}</span>
              <span className="text-control-placeholder">&gt;</span>
              <span>{mapped.envId}</span>
              <span className="text-control-placeholder">&gt;</span>
              <span>{mapped.dbName}</span>
            </span>
          ),
        };
      });
    },
    [projectName, project]
  );

  // Server-side search for creator filter options
  const searchUsers = useCallback(
    async (keyword: string): Promise<ValueOption[]> => {
      const result = await listUsers({
        pageSize: getDefaultPagination(),
        filter: keyword ? { query: keyword } : undefined,
      });
      return result.users.map((u) => ({
        value: u.email,
        keywords: [u.email, u.title],
        custom: true,
        render: () => (
          <span className="inline-flex items-center gap-x-1.5">
            <span
              className="w-5 h-5 rounded-full text-accent-text text-xs flex items-center justify-center shrink-0"
              style={{
                backgroundColor: `hsl(${hashCode(u.title) % 360}, 55%, 55%)`,
              }}
            >
              {u.title.charAt(0).toUpperCase()}
            </span>
            <span>{u.title}</span>
            {currentUser && u.name === currentUser.name && (
              <span className="inline-flex items-center rounded-xs border border-transparent bg-success/10 px-1.5 py-0.5 text-xs text-success">
                {t("common.you")}
              </span>
            )}
            <span className="text-control-light">{u.email}</span>
          </span>
        ),
      }));
    },
    [listUsers, currentUser, t]
  );

  const scopeOptions: ScopeOption[] = useMemo(
    () => [
      {
        id: "status",
        title: t("common.status"),
        description: t(
          "issue.access-grant.advanced-search.scope.status.description"
        ),
        allowMultiple: true,
        options: [
          {
            value: AccessGrant_Status[AccessGrant_Status.ACTIVE],
            keywords: ["active"],
            render: () => <span>{t("common.active")}</span>,
          },
          {
            value: AccessGrant_Status[AccessGrant_Status.PENDING],
            keywords: ["pending"],
            render: () => <span>{t("common.pending")}</span>,
          },
          {
            value: "EXPIRED",
            keywords: ["expired"],
            render: () => <span>{t("sql-editor.expired")}</span>,
          },
          {
            value: AccessGrant_Status[AccessGrant_Status.REVOKED],
            keywords: ["revoked"],
            render: () => <span>{t("common.revoked")}</span>,
          },
          {
            value: "REJECTED",
            keywords: ["rejected"],
            render: () => <span>{t("common.rejected")}</span>,
          },
          {
            value: "CANCELED",
            keywords: ["canceled", "cancelled"],
            render: () => <span>{t("common.canceled")}</span>,
          },
        ],
      },
      {
        id: "database",
        title: t("common.database"),
        description: t("issue.advanced-search.scope.database.description"),
        onSearch: searchDatabases,
      },
      {
        id: "creator",
        title: t("common.creator"),
        description: t("issue.advanced-search.scope.creator.description"),
        onSearch: searchUsers,
      },
      {
        id: "unmask",
        title: t("sql-editor.grant-type-unmask"),
        description: t(
          "issue.access-grant.advanced-search.scope.unmask.description"
        ),
        options: [
          {
            value: "true",
            keywords: ["yes", "true"],
            render: () => <span>{t("common.yes")}</span>,
          },
          {
            value: "false",
            keywords: ["no", "false"],
            render: () => <span>{t("common.no")}</span>,
          },
        ],
      },
      {
        id: "export",
        title: t("sql-editor.grant-type-export"),
        description: t(
          "issue.access-grant.advanced-search.scope.export.description"
        ),
        options: [
          {
            value: "true",
            keywords: ["yes", "true"],
            render: () => <span>{t("common.yes")}</span>,
          },
          {
            value: "false",
            keywords: ["no", "false"],
            render: () => <span>{t("common.no")}</span>,
          },
        ],
      },
    ],
    [t, searchDatabases, searchUsers]
  );

  const orderBy = useMemo(() => {
    if (!sortKey) return "";
    return `${sortKey} ${sortDir}`;
  }, [sortKey, sortDir]);

  const handleSort = useCallback(
    (key: AccessGrantSortKey) => {
      if (sortKey === key) {
        if (sortDir === "desc") {
          setSortDir("asc");
        } else {
          setSortKey("");
          setSortDir("desc");
        }
      } else {
        setSortKey(key);
        setSortDir("desc");
      }
    },
    [sortKey, sortDir]
  );

  const fetchList = useCallback(
    async (params: { pageSize: number; pageToken: string }) => {
      const filter: AccessFilter = {};
      const statuses = getValuesFromScopes(searchParams, "status") as Exclude<
        AccessGrantDisplayStatus,
        "UNKNOWN"
      >[];
      if (statuses.length > 0) {
        filter.status = statuses;
      }
      const creator = getValueFromScopes(searchParams, "creator");
      if (creator) {
        filter.creator = `users/${creator}`;
      }
      const database = getValueFromScopes(searchParams, "database");
      if (database) {
        filter.target = database;
      }
      const unmask = getValueFromScopes(searchParams, "unmask");
      if (unmask === "true" || unmask === "false") {
        filter.unmask = unmask === "true";
      }
      const exportScope = getValueFromScopes(searchParams, "export");
      if (exportScope === "true" || exportScope === "false") {
        filter.export = exportScope === "true";
      }
      const query = searchParams.query.trim();
      if (query) {
        filter.statement = query;
      }
      const createdScope = searchParams.scopes.find((s) => s.id === "created");
      if (createdScope) {
        const parts = createdScope.value.split(",");
        if (parts.length === 2) {
          filter.createdTsAfter = parseInt(parts[0], 10);
          filter.createdTsBefore = parseInt(parts[1], 10);
        }
      }
      const response = await listAccessGrants({
        report: { byCaller: true },
        parent: projectName,
        filter,
        pageSize: params.pageSize,
        pageToken: params.pageToken || undefined,
        orderBy,
      });
      return {
        list: response.accessGrants,
        nextPageToken: response.nextPageToken,
      };
    },
    [projectName, listAccessGrants, searchParams, orderBy]
  );

  const label = t("sql-editor.access-grants");
  const paged = usePagedData<AccessGrant>({
    loadMoreErrorMessage: t("list.append-failed", { resource: label }),
    sessionKey: `project-${projectName}-access-grants`,
    cacheKey: JSON.stringify([
      "project-access-grants",
      projectName,
      searchParams,
      orderBy,
    ]),
    fetchList,
    enabled: canList && hasJITFeature,
  });
  const refreshRef = useLatestRef((updated: AccessGrant) => {
    const statuses = getValuesFromScopes(searchParams, "status");
    const matches =
      !statuses.length ||
      statuses.includes(getAccessGrantDisplayStatus(updated));
    return paged.refresh({
      reconcile: (rows) =>
        matches
          ? rows.map((row) => (row.name === updated.name ? updated : row))
          : rows.filter((row) => row.name !== updated.name),
    });
  });

  useEffect(() => {
    const pendingWithMissingIssue = paged.dataList.filter(
      (g) =>
        g.status === AccessGrant_Status.PENDING &&
        g.issue &&
        !issueByGrantName.has(g.name)
    );
    if (pendingWithMissingIssue.length === 0) {
      return;
    }

    void (async () => {
      const results = await Promise.all(
        pendingWithMissingIssue.map(async (g) => {
          try {
            const issue = await fetchIssueByName(g.issue, true);
            return { grantName: g.name, issue };
          } catch {
            return undefined;
          }
        })
      );
      setIssueByGrantName((prev) => {
        const next = new Map(prev);
        let changed = false;
        for (const r of results) {
          if (r) {
            next.set(r.grantName, r.issue);
            changed = true;
          }
        }
        return changed ? next : prev;
      });
    })();
  }, [fetchIssueByName, issueByGrantName, paged.dataList]);

  const handleAction = useCallback(
    async (type: "activate" | "revoke", grant: AccessGrant) => {
      const updated =
        type === "activate"
          ? await activateAccessGrant(grant.name)
          : await revokeAccessGrant(grant.name);
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title:
          type === "activate" ? t("common.activated") : t("common.revoked"),
      });
      void refreshRef.current(updated);
    },
    [activateAccessGrant, revokeAccessGrant, t, refreshRef]
  );

  return (
    <ProjectPageLayout>
      <FeatureAttention feature={PlanFeature.FEATURE_JIT} />

      <ComponentPermissionGuard
        permissions={["bb.accessGrants.list"]}
        project={project}
      >
        <>
          <ProjectPageToolbar align="start">
            <AdvancedSearch
              className="grow basis-64"
              params={searchParams}
              onParamsChange={setSearchParams}
              scopeOptions={scopeOptions}
              placeholder={t("issue.advanced-search.filter")}
            />
            <TimeRangePicker
              params={searchParams}
              onParamsChange={setSearchParams}
              label={t("common.created")}
            />
          </ProjectPageToolbar>

          <ProjectPageContent>
            <ListResults
              resource={{ label }}
              failure={paged.failure}
              onRetry={paged.retry}
            >
              {hasJITFeature &&
                (paged.isLoading && paged.dataList.length === 0 ? (
                  <div
                    role="status"
                    className="flex justify-center py-8 text-control-light"
                  >
                    {t("common.loading")}
                  </div>
                ) : paged.dataList.length === 0 ? (
                  <div className="flex justify-center py-8 text-control-light">
                    <ListEmpty
                      message={t("sql-editor.no-access-grants")}
                      onClear={
                        searchParams.query.trim() || searchParams.scopes.length
                          ? () => setSearchParams(emptySearchParams())
                          : undefined
                      }
                    />
                  </div>
                ) : null)}
              <AccessGrantsTable
                rows={hasJITFeature ? paged.dataList : []}
                issueByGrantName={issueByGrantName}
                sortKey={sortKey}
                sortDir={sortDir}
                onSort={handleSort}
                canActivate={canActivate}
                canRevoke={canRevoke}
                onActivate={(grant) => handleAction("activate", grant)}
                onRevoke={(grant) => handleAction("revoke", grant)}
                ariaBusy={paged.isLoading}
              />

              {hasJITFeature && paged.dataList.length > 0 && (
                <ProjectPageFooter>
                  <PagedTableFooter
                    pageSize={paged.pageSize}
                    pageSizeOptions={paged.pageSizeOptions}
                    onPageSizeChange={paged.onPageSizeChange}
                    hasMore={paged.hasMore}
                    isFetchingMore={paged.isFetchingMore}
                    onLoadMore={paged.loadMore}
                  />
                </ProjectPageFooter>
              )}
            </ListResults>
          </ProjectPageContent>
        </>
      </ComponentPermissionGuard>
    </ProjectPageLayout>
  );
}
