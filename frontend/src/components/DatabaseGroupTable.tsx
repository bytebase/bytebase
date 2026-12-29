import type { ReactNode } from "react";
import { useCallback, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { DatabaseGroupDataTable } from "@/components/DatabaseGroupDataTable";
import { ListResults } from "@/components/ListFeedback";
import { SearchInput } from "@/components/ui/search-input";
import { usePagedData } from "@/hooks/usePagedData";
import { cn } from "@/lib/utils";
import { useAppStore } from "@/stores/app";
import type {
  DatabaseGroup,
  DatabaseGroupView,
} from "@/types/proto-es/v1/database_group_service_pb";

type Props = {
  readonly className?: string;
  /** Leading caption shown to the left of the search box. */
  readonly leadingLabel?: string;
  /** Optional element rendered to the right of the search box (e.g. Create). */
  readonly trailingAction?: ReactNode;
  // --- DataTable forwards ---
  readonly showSelection?: boolean;
  readonly showExternalLink?: boolean;
  readonly showActions?: boolean;
  readonly singleSelection?: boolean;
  readonly selectedDatabaseGroupNames?: string[];
  readonly onSelectedDatabaseGroupNamesChange?: (names: string[]) => void;
  readonly onRowClick?: (e: React.MouseEvent, group: DatabaseGroup) => void;
  readonly onDelete?: (
    group: DatabaseGroup,
    anchor: HTMLElement | null
  ) => void;
  readonly pageSize?: number;
  readonly searchPlaceholder?: string;
};

export function useDatabaseGroups(
  projectName: string,
  view: DatabaseGroupView
) {
  const fetchList = useCallback(
    async () => ({
      list: await useAppStore
        .getState()
        .fetchDBGroupListByProjectName(projectName, view, { byCaller: true }),
    }),
    [projectName, view]
  );
  return usePagedData({ sessionKey: "bb.database-groups", fetchList });
}

export function DatabaseGroupTable({
  projectName,
  view,
  ...props
}: Props & { projectName: string; view: DatabaseGroupView }) {
  const groups = useDatabaseGroups(projectName, view);
  return (
    <DatabaseGroupTableView key={projectName} {...props} groups={groups} />
  );
}

export function DatabaseGroupTableView({
  className,
  groups,
  leadingLabel,
  trailingAction,
  showSelection,
  showExternalLink,
  showActions,
  singleSelection,
  selectedDatabaseGroupNames,
  onSelectedDatabaseGroupNamesChange,
  onRowClick,
  onDelete,
  pageSize,
  searchPlaceholder,
}: Props & { groups: ReturnType<typeof useDatabaseGroups> }) {
  const { t } = useTranslation();

  const [search, setSearch] = useState("");
  const { dataList: sourceList, isLoading: loading, failure, retry } = groups;

  const filtered = useMemo(() => {
    const query = search.trim().toLowerCase();
    if (!query) return sourceList;
    return sourceList.filter(
      (g) =>
        g.name.toLowerCase().includes(query) ||
        g.title.toLowerCase().includes(query)
    );
  }, [sourceList, search]);

  return (
    <div className={cn("flex flex-col gap-y-3", className)}>
      {(leadingLabel || trailingAction) && (
        <div className="w-full flex flex-row justify-between items-center gap-x-2">
          {leadingLabel ? (
            <p className="text-control-light text-sm">{leadingLabel}</p>
          ) : (
            <span />
          )}
          <div className="flex min-w-0 flex-wrap justify-end items-center gap-2">
            <SearchInput
              aria-label={searchPlaceholder ?? t("common.filter-by-name")}
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder={searchPlaceholder ?? t("common.filter-by-name")}
              wrapperClassName="max-w-[16rem]"
            />
            {trailingAction}
          </div>
        </div>
      )}
      {!leadingLabel && !trailingAction && (
        <SearchInput
          aria-label={searchPlaceholder ?? t("common.filter-by-name")}
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          placeholder={searchPlaceholder ?? t("common.filter-by-name")}
          wrapperClassName="max-w-[16rem]"
        />
      )}
      <ListResults
        resource={{ label: t("common.database-group") }}
        failure={failure}
        onRetry={retry}
      >
        <DatabaseGroupDataTable
          onClear={search.trim() ? () => setSearch("") : undefined}
          databaseGroupList={filtered}
          loading={loading}
          showSelection={showSelection}
          showExternalLink={showExternalLink}
          showActions={showActions}
          singleSelection={singleSelection}
          selectedDatabaseGroupNames={selectedDatabaseGroupNames}
          onSelectedDatabaseGroupNamesChange={
            onSelectedDatabaseGroupNamesChange
          }
          onRowClick={onRowClick}
          onDelete={onDelete}
          pageSize={pageSize}
        />
      </ListResults>
    </div>
  );
}
