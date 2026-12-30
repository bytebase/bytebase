import { useEffect } from "react";
import { useAppProject } from "@/hooks/useAppProject";
import { useAppStore } from "@/stores/app";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";

/**
 * Whether members of the project can request access grants, or undefined until
 * the subscription loads.
 */
export function useAccessGrantsAvailable(
  projectName: string
): boolean | undefined {
  const project = useAppProject(projectName);
  const loadSubscription = useAppStore((s) => s.loadSubscription);
  // The SQL editor route doesn't mount the dashboard shells that load it.
  useEffect(() => {
    void loadSubscription();
  }, [loadSubscription]);
  const loaded = useAppStore((s) => s.subscription !== undefined);
  const hasFeature = useAppStore((s) => s.hasFeature(PlanFeature.FEATURE_JIT));
  return loaded ? project.allowJustInTimeAccess && hasFeature : undefined;
}
