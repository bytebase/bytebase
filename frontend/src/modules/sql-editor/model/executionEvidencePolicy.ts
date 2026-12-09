import type { AppStoreState } from "@/stores/app";
import { PolicyType } from "@/types/proto-es/v1/org_policy_service_pb";

type ExecutionEvidencePolicyState = Pick<
  AppStoreState,
  | "workspaceResourceName"
  | "getPolicyByParentAndType"
  | "policyRequests"
  | "policyErrorsByName"
>;

export function canShareSqlExecutionEvidence(
  app: ExecutionEvidencePolicyState,
  environment?: string
): boolean {
  const workspace = app.workspaceResourceName();
  if (!workspace) return false;
  return [workspace, ...(environment ? [environment] : [])].every((parent) => {
    const policy = app.getPolicyByParentAndType({
      parentPath: parent,
      policyType: PolicyType.DATA_QUERY,
    });
    // A cached NotFound stand-in is known absence; a missing cache entry is
    // not permission to send execution evidence outside Bytebase.
    const policyName = `${parent}/policies/data_query`;
    if (
      !policy ||
      Object.hasOwn(app.policyRequests, policyName) ||
      app.policyErrorsByName[policyName]
    ) {
      return false;
    }
    return (
      policy.policy.case !== "queryDataPolicy" ||
      !policy.policy.value.disableCopyData
    );
  });
}
