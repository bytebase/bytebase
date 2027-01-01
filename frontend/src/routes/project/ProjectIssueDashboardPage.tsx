import { useCallback, useEffect, useMemo } from "react";
import { useTranslation } from "react-i18next";
import {
  markListScrollRestorationEntry,
  useListScrollRestorationKey,
  useListScrollRestorationLoadMore,
} from "@/app/router/NavigationScrollRestoration";
import type { SearchParams, SearchScope } from "@/components/AdvancedSearch";
import {
  DEFAULT_ISSUE_ORDER_BY,
  IssueListPanel,
  IssueSearchBar,
  PresetButtons,
  useIssueSearchScopeOptions,
} from "@/components/IssueTable";
import {
  ProjectPageContent,
  ProjectPageFooter,
  ProjectPageLayout,
} from "@/components/ProjectPageLayout";
import { useCurrentUser } from "@/hooks/useAppState";
import { PagedTableFooter, usePagedData } from "@/hooks/usePagedData";
import { useURLSearchParam } from "@/hooks/useURLSearchParam";
import { refreshIssueList } from "@/lib/issue/issueListRefresh";
import { projectIssuesPagedDataCacheScope } from "@/lib/projectPagedDataCache";
import { useAppStore } from "@/stores/app";
import { projectNamePrefix } from "@/stores/modules/v1/common";
import { ApprovalStatus, IssueStatus } from "@/types/proto-es/v1/common_pb";
import type { Issue } from "@/types/proto-es/v1/issue_service_pb";
import {
  buildIssueFilterBySearchParams,
  buildSearchParamsBySearchText,
  buildSearchTextBySearchParams,
  mergeSearchParams,
} from "@/utils";

// The project comes from the route path, so it stays out of the query string.
const serializeSearchParams = (params: SearchParams): string =>
  buildSearchTextBySearchParams({
    ...params,
    scopes: params.scopes.filter((scope) => scope.id !== "project"),
  });

export function ProjectIssueDashboardPage({
  projectId,
}: {
  projectId: string;
}) {
  const { t } = useTranslation();
  const listScrollRestorationKey = useListScrollRestorationKey();
  const batchGetOrFetchUsers = useAppStore(
    (state) => state.batchGetOrFetchUsers
  );
  const me = useCurrentUser();

  const projectName = `${projectNamePrefix}${projectId}`;

  // Read-only scopes
  const readonlyScopes: SearchScope[] = useMemo(
    () => [{ id: "project", value: projectId, readonly: true }],
    [projectId]
  );

  const defaultSearchParams = useMemo((): SearchParams => {
    const myEmail = me?.email ?? "";
    return {
      query: "",
      scopes: [
        ...readonlyScopes,
        { id: "status", value: IssueStatus[IssueStatus.OPEN] },
        {
          id: "approval",
          value: ApprovalStatus[ApprovalStatus.PENDING],
        },
        { id: "current-approver", value: myEmail },
      ],
    };
  }, [readonlyScopes, me]);

  const parseSearchParams = useCallback(
    (query: string): SearchParams => {
      const urlParams = buildSearchParamsBySearchText(query);
      return mergeSearchParams(
        { query: "", scopes: [...readonlyScopes] },
        {
          ...urlParams,
          // The project is owned by the route path, not the query string.
          scopes: urlParams.scopes.filter((scope) => scope.id !== "project"),
        }
      );
    },
    [readonlyScopes]
  );
  const [searchParams, setSearchParams] = useURLSearchParam({
    param: "q",
    parse: parseSearchParams,
    serialize: serializeSearchParams,
    defaultValue: defaultSearchParams,
  });
  const [orderBy, setOrderBy] = useURLSearchParam({
    param: "order",
    defaultValue: DEFAULT_ISSUE_ORDER_BY,
  });
  const effectiveOrderBy = orderBy || DEFAULT_ISSUE_ORDER_BY;
  const search = serializeSearchParams(searchParams);
  const viewCacheKey = JSON.stringify([
    "project-issues",
    projectName,
    me?.workspace,
    me?.email,
    search,
    effectiveOrderBy,
  ]);
  const filtered =
    search !== "" && search !== serializeSearchParams(defaultSearchParams);

  // Issue filter
  const issueFilter = useMemo(() => {
    const filter = buildIssueFilterBySearchParams(searchParams);
    filter.orderBy = effectiveOrderBy;
    return filter;
  }, [searchParams, effectiveOrderBy]);

  const fetchIssueList = useCallback(
    async (params: { pageSize: number; pageToken: string }) => {
      const { nextPageToken, issues } = await useAppStore
        .getState()
        .listIssues({
          report: { byCaller: true },
          find: issueFilter,
          pageSize: params.pageSize,
          pageToken: params.pageToken,
        });
      return { list: issues, nextPageToken };
    },
    [issueFilter]
  );

  const paged = usePagedData<Issue>({
    sessionKey: "bb.issue-table.project-issues",
    loadMoreErrorMessage: t("list.issues-append-failed"),
    cacheKey: viewCacheKey,
    cacheScope: projectIssuesPagedDataCacheScope(projectId),
    cacheRestoreToken: listScrollRestorationKey,
    fetchList: fetchIssueList,
  });
  useListScrollRestorationLoadMore(paged);

  useEffect(() => {
    if (paged.dataList.length === 0) {
      return;
    }
    void batchGetOrFetchUsers(paged.dataList.map((issue) => issue.creator));
  }, [batchGetOrFetchUsers, paged.dataList]);

  // Scope options
  const scopeOptions = useIssueSearchScopeOptions(projectName);

  const handleBatchUpdated = useCallback(() => {
    refreshIssueList();
    paged.refresh();
  }, [paged]);

  return (
    <ProjectPageLayout>
      <div className="flex flex-col gap-y-3">
        <PresetButtons params={searchParams} onParamsChange={setSearchParams} />
        <IssueSearchBar
          params={searchParams}
          onParamsChange={setSearchParams}
          scopeOptions={scopeOptions}
        />
      </div>

      <ProjectPageContent>
        <IssueListPanel
          params={searchParams}
          onParamsChange={setSearchParams}
          orderBy={effectiveOrderBy}
          onOrderByChange={setOrderBy}
          projectName={projectName}
          onClear={
            filtered ? () => setSearchParams(defaultSearchParams) : undefined
          }
          failure={paged.failure}
          onRetry={paged.retry}
          isLoading={paged.isLoading}
          issues={paged.dataList}
          onBatchUpdated={handleBatchUpdated}
          onOpenIssue={markListScrollRestorationEntry}
        />
        {paged.dataList.length > 0 && (
          <ProjectPageFooter>
            <PagedTableFooter
              pageSize={paged.pageSize}
              pageSizeOptions={paged.pageSizeOptions}
              onPageSizeChange={paged.onPageSizeChange}
              hasMore={paged.hasMore && paged.failure !== "refresh"}
              isFetchingMore={paged.isFetchingMore}
              onLoadMore={paged.loadMore}
            />
          </ProjectPageFooter>
        )}
      </ProjectPageContent>
    </ProjectPageLayout>
  );
}
