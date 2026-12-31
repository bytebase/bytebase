import { useCallback, useEffect, useMemo, useRef } from "react";
import { useTranslation } from "react-i18next";
import { Combobox, type ComboboxOption } from "@/components/ui/combobox";
import {
  type SelectPage,
  usePaginatedSelect,
} from "@/hooks/usePaginatedSelect";
import { cn } from "@/lib/utils";
import { useAppStore } from "@/stores/app";
import type { WorkloadIdentity } from "@/types/proto-es/v1/workload_identity_service_pb";
import { getDefaultPagination } from "@/utils";

interface WorkloadIdentitySelectProps {
  projectName: string;
  value: string;
  onChange: (
    value: string,
    workloadIdentity: WorkloadIdentity | undefined
  ) => void;
  placeholder?: string;
  disabled?: boolean;
  className?: string;
  // The line under each identity's name. Defaults to its email.
  describe?: (workloadIdentity: WorkloadIdentity) => string;
  // Why an identity cannot be picked, or undefined when it can. A disabled
  // identity stays listed and shows the reason in place of its description.
  disabledReason?: (workloadIdentity: WorkloadIdentity) => string | undefined;
  // The project's first page of identities, when the owner has already loaded
  // it. The select starts from it instead of loading on mount.
  initialPage?: SelectPage<WorkloadIdentity>;
}

export function WorkloadIdentitySelect({
  projectName,
  value,
  onChange,
  placeholder,
  disabled,
  className,
  describe,
  disabledReason,
  initialPage,
}: WorkloadIdentitySelectProps) {
  const { t } = useTranslation();
  const listWorkloadIdentities = useAppStore(
    (state) => state.listWorkloadIdentities
  );
  const getWorkloadIdentity = useAppStore((state) => state.getWorkloadIdentity);
  const selectedWorkloadIdentity = useAppStore((state) =>
    value ? state.getWorkloadIdentity(value) : undefined
  );

  const listPage = useCallback(
    async (query: string, pageToken: string) => {
      const response = await listWorkloadIdentities({
        parent: projectName,
        filter: { query },
        pageSize: getDefaultPagination(),
        pageToken,
        showDeleted: false,
      });
      return {
        items: response.workloadIdentities,
        nextPageToken: response.nextPageToken,
      };
    },
    [listWorkloadIdentities, projectName]
  );
  const {
    items: workloadIdentities,
    search,
    hasMore,
    loading,
    loadError,
    loadingMore,
    loadMore,
  } = usePaginatedSelect({ fetchPage: listPage, initialPage });

  // The initial page answers the first search only: a later change to what
  // the list queries makes a new `search`, which loads.
  const seededSearch = useRef(initialPage ? search : undefined);
  useEffect(() => {
    if (seededSearch.current !== search) search("");
  }, [search]);

  const options = useMemo(() => {
    const toOption = (identity: WorkloadIdentity): ComboboxOption => {
      const reason = disabledReason?.(identity);
      return {
        value: identity.name,
        label: identity.title || identity.email,
        description: reason ?? describe?.(identity) ?? identity.email,
        disabled: reason !== undefined,
      };
    };
    const options = workloadIdentities.map(toOption);
    if (
      selectedWorkloadIdentity &&
      !workloadIdentities.some(
        (identity) => identity.name === selectedWorkloadIdentity.name
      )
    ) {
      options.push({
        ...toOption(selectedWorkloadIdentity),
        selectedOnly: true,
      });
    }
    return options;
  }, [selectedWorkloadIdentity, workloadIdentities, describe, disabledReason]);

  return (
    <Combobox
      value={value}
      options={options}
      placeholder={placeholder}
      noResultsText={t("common.no-data")}
      onChange={(name) =>
        onChange(name, name ? getWorkloadIdentity(name) : undefined)
      }
      onSearch={search}
      hasMore={hasMore}
      loading={loading}
      loadError={loadError}
      loadingMore={loadingMore}
      onLoadMore={loadMore}
      disabled={disabled}
      className={cn("w-full", className)}
    />
  );
}
