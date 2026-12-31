import { useCallback } from "react";
import { useTranslation } from "react-i18next";
import { ListResults } from "@/components/ListFeedback";
import { PagedTableFooter, usePagedData } from "@/hooks/usePagedData";
import { useAppStore } from "@/stores/app";
import type { Changelog } from "@/types/proto-es/v1/changelog_service_pb";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import { DatabaseChangelogTable } from "../changelog/DatabaseChangelogTable";

export function DatabaseChangelogPanel({ database }: { database: Database }) {
  const { t } = useTranslation();
  const listChangelogs = useAppStore((state) => state.listChangelogs);
  const fetchChangelogList = useCallback(
    async ({
      pageToken,
      pageSize,
    }: {
      pageToken: string;
      pageSize: number;
    }) => {
      const { nextPageToken, changelogs } = await listChangelogs({
        parent: database.name,
        report: { byCaller: true },
        pageSize,
        pageToken,
      });
      return {
        nextPageToken,
        list: changelogs,
      };
    },
    [database.name, listChangelogs]
  );
  const label = t("common.changelog");
  const paged = usePagedData<Changelog>({
    sessionKey: `bb.paged-changelog-table.${database.name}`,
    fetchList: fetchChangelogList,
    loadMoreErrorMessage: t("list.append-failed", { resource: label }),
  });

  return (
    <div className="flex flex-col gap-y-4">
      <ListResults
        resource={{ label }}
        failure={paged.failure}
        onRetry={paged.retry}
      >
        <DatabaseChangelogTable
          changelogs={paged.dataList}
          loading={paged.isLoading && paged.dataList.length === 0}
        />
        <PagedTableFooter
          pageSize={paged.pageSize}
          pageSizeOptions={paged.pageSizeOptions}
          onPageSizeChange={paged.onPageSizeChange}
          hasMore={paged.hasMore}
          isFetchingMore={paged.isFetchingMore}
          onLoadMore={paged.loadMore}
        />
      </ListResults>
    </div>
  );
}
