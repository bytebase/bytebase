import { useCallback, useEffect, useMemo } from "react";
import { useTranslation } from "react-i18next";
import {
  markListScrollRestorationEntry,
  useListScrollRestorationKey,
  useListScrollRestorationLoadMore,
} from "@/app/router/NavigationScrollRestoration";
import type { SearchParams } from "@/components/AdvancedSearch";
import {
  DEFAULT_ISSUE_ORDER_BY,
  IssueListPanel,
  IssueSearchBar,
  PresetButtons,
  useIssueSearchScopeOptions,
} from "@/components/IssueTable";
import {
  WorkspacePageContent,
  WorkspacePageFooter,
  WorkspacePageLayout,
} from "@/components/WorkspacePageLayout";
import { useCurrentUser } from "@/hooks/useAppState";
import { PagedTableFooter, usePagedData } from "@/hooks/usePagedData";
import { useURLSearchParam } from "@/hooks/useURLSearchParam";
import { refreshIssueList } from "@/lib/issue/issueListRefresh";
import { useAppStore } from "@/stores/app";
import { ApprovalStatus, IssueStatus } from "@/types/proto-es/v1/common_pb";
import type { Issue } from "@/types/proto-es/v1/issue_service_pb";
import {
  buildIssueFilterBySearchParams,
  buildSearchParamsBySearchText,
  buildSearchTextBySearchParams,
} from "@/utils";

const parseSearchParams = (query: string): SearchParams =>
  buildSearchParamsBySearchText(query);
const serializeSearchParams = (params: SearchParams): string =>
  buildSearchTextBySearchParams(params);

export function MyIssuesPage() {
  const { t } = useTranslation();
  const listScrollRestorationKey = useListScrollRestorationKey();
  const batchGetOrFetchUsers = useAppStore(
    (state) => state.batchGetOrFetchUsers
  );
  const me = useCurrentUser();

  const defaultSearchParams = useMemo((): SearchParams => {
    const myEmail = me?.email ?? "";
    return {
      query: "",
      scopes: [
        { id: "status", value: IssueStatus[IssueStatus.OPEN] },
        {
          id: "approval",
          value: ApprovalStatus[ApprovalStatus.PENDING],
        },
        { id: "current-approver", value: myEmail },
      ],
    };
  }, [me]);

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
    "my-issues",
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
    sessionKey: "bb.issue-table.my-issues",
    loadMoreErrorMessage: t("list.issues-append-failed"),
    cacheKey: viewCacheKey,
    cacheScope: "my-issues",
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

  // Scope options (no project scope — cross-project)
  const scopeOptions = useIssueSearchScopeOptions();

  const handleBatchUpdated = useCallback(() => {
    refreshIssueList();
    paged.refresh();
  }, [paged]);

  return (
    <WorkspacePageLayout>
      <div className="flex flex-col gap-y-3">
        <PresetButtons params={searchParams} onParamsChange={setSearchParams} />
        <IssueSearchBar
          params={searchParams}
          onParamsChange={setSearchParams}
          scopeOptions={scopeOptions}
        />
      </div>

      <WorkspacePageContent>
        <IssueListPanel
          params={searchParams}
          onParamsChange={setSearchParams}
          orderBy={effectiveOrderBy}
          onOrderByChange={setOrderBy}
          onClear={
            filtered ? () => setSearchParams(defaultSearchParams) : undefined
          }
          failure={paged.failure}
          onRetry={paged.retry}
          isLoading={paged.isLoading}
          issues={paged.dataList}
          onBatchUpdated={handleBatchUpdated}
          onOpenIssue={markListScrollRestorationEntry}
          showProject
        />
        {paged.dataList.length > 0 && (
          <WorkspacePageFooter>
            <PagedTableFooter
              pageSize={paged.pageSize}
              pageSizeOptions={paged.pageSizeOptions}
              onPageSizeChange={paged.onPageSizeChange}
              hasMore={paged.hasMore && paged.failure !== "refresh"}
              isFetchingMore={paged.isFetchingMore}
              onLoadMore={paged.loadMore}
            />
          </WorkspacePageFooter>
        )}
      </WorkspacePageContent>
    </WorkspacePageLayout>
  );
}
