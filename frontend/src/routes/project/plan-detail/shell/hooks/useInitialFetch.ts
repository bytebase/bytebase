import { type RefObject, useCallback } from "react";
import { useDetailLoad } from "@/routes/project/useDetailLoad";
import { unknownPlan } from "@/types/v1/issue/plan";
import type { PlanDetailStoreApi } from "../../shared/stores/usePlanDetailStore";
import { fetchPlanSnapshot } from "./fetchPlanSnapshot";
import type { PlanDetailPageSnapshot } from "./types";

export interface UseInitialFetchParams {
  projectId: string;
  planId: string;
  routeQueryRef: RefObject<Record<string, unknown>>;
  storeApi: PlanDetailStoreApi;
  patchState: (patch: Partial<PlanDetailPageSnapshot>) => void;
}

export function useInitialFetch({
  projectId,
  planId,
  routeQueryRef,
  storeApi,
  patchState,
}: UseInitialFetchParams) {
  const load = useCallback(async () => {
    storeApi.setState({ editingScopes: {} });
    patchState({
      projectId,
      planId,
      pageKey: `${projectId}/${planId}`,
      projectTitle: "",
      isCreating: planId.toLowerCase() === "create",
      isInitializing: true,
      plan: unknownPlan(),
      issue: undefined,
      rollout: undefined,
      planCheckRuns: [],
      taskRuns: [],
    });

    const patch = await fetchPlanSnapshot(
      projectId,
      planId,
      routeQueryRef.current
    );
    return { ...patch, isInitializing: false };
  }, [patchState, planId, projectId, routeQueryRef, storeApi]);
  return useDetailLoad(`${projectId}/${planId}`, load, patchState);
}
