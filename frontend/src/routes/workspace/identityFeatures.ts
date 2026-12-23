import { useAppStore } from "@/stores/app";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";

// Keep locked options when the server offers an upgrade, not when excluded.
export function useIdentityFeatureVisible(feature: PlanFeature) {
  return useAppStore(
    (s) => s.hasFeature(feature) || !!s.getMinimumRequiredPlan(feature)
  );
}

export function useEnforceIdentityDomain() {
  return useAppStore(
    (s) =>
      s.getWorkspaceProfile().enforceIdentityDomain &&
      s.hasFeature(PlanFeature.FEATURE_USER_EMAIL_DOMAIN_RESTRICTION)
  );
}
