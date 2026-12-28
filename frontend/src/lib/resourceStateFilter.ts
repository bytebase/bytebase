import type { SearchParams } from "@/components/AdvancedSearch";
import { legacyStateSearchParams } from "@/hooks/useURLSearchParam";
import { State } from "@/types/proto-es/v1/common_pb";

export const defaultActiveStateSearchParams = (
  state: unknown
): SearchParams => {
  const legacy = legacyStateSearchParams(state);
  if (legacy.scopes.length > 0) {
    return legacy;
  }
  return { query: "", scopes: [{ id: "state", value: "ACTIVE" }] };
};

export const getResourceStateFilter = (
  stateFilterValue: string | undefined
): State | undefined => {
  if (stateFilterValue === "ACTIVE") {
    return State.ACTIVE;
  }
  if (stateFilterValue === "DELETED") {
    return State.DELETED;
  }
  return undefined;
};

// An absent next state means permanent deletion, even in the All view.
export function reconcileResourceState<
  T extends { name: string; state: State },
>(
  rows: T[],
  changed: Set<string>,
  filter: State | undefined,
  next?: State
): T[] {
  return rows.flatMap((row) => {
    if (!changed.has(row.name)) return [row];
    if (next === undefined || (filter !== undefined && filter !== next))
      return [];
    return [{ ...row, state: next }];
  });
}
