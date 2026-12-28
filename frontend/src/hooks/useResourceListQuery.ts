import { useMemo } from "react";
import { router, useCurrentRoute } from "@/app/router";
import { useListScrollRestorationKey } from "@/app/router/NavigationScrollRestoration";
import type { SearchParams } from "@/components/AdvancedSearch";
import { defaultActiveStateSearchParams } from "@/lib/resourceStateFilter";
import { useAppStore } from "@/stores/app";
import {
  serializeAdvancedSearch,
  useURLSearchParam,
} from "./useURLSearchParam";

export function useResourceListQuery(
  resource: "projects" | "instances",
  parse: (query: string) => SearchParams,
  parent?: string
) {
  const route = useCurrentRoute();
  const user = useAppStore((s) => s.currentUser);
  const legacyState = route.query.state;
  const initialSearch = useMemo(
    () => defaultActiveStateSearchParams(legacyState),
    [legacyState]
  );
  const [searchParams, setSearchParams] = useURLSearchParam({
    param: "q",
    parse,
    serialize: serializeAdvancedSearch,
    defaultValue: initialSearch,
  });
  const [order, setOrder] = useURLSearchParam({
    param: "order",
    defaultValue: "",
  });
  const columns =
    resource === "projects" ? ["title"] : ["title", "environment"];
  const sortKey = columns.find(
    (key) => order === `${key} asc` || order === `${key} desc`
  );
  const sortOrder = sortKey && order === `${sortKey} desc` ? "desc" : "asc";
  const orderBy = sortKey ? order : "";
  const toggleSort = (key: string) => {
    if (key !== sortKey) setOrder(`${key} asc`);
    else setOrder(sortOrder === "asc" ? `${key} desc` : "");
  };

  const search = serializeAdvancedSearch(searchParams);
  const filtered =
    search !==
    serializeAdvancedSearch(defaultActiveStateSearchParams(undefined));
  const clearFilters = () => {
    // Legacy state links seed the query, but Clear always returns to active resources.
    const query = { ...route.query };
    delete query.q;
    delete query.state;
    router.replace({ query });
  };
  return {
    searchParams,
    setSearchParams,
    onClear: filtered ? clearFilters : undefined,
    sortKey,
    sortOrder,
    orderBy,
    toggleSort,
    cacheKey: JSON.stringify([
      resource,
      user?.workspace,
      user?.email,
      parent,
      search,
      orderBy,
    ]),
    cacheScope: resource,
    cacheRestoreToken: useListScrollRestorationKey(),
  } as const;
}
