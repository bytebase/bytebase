import { Code, ConnectError } from "@connectrpc/connect";
import { camelCase, get, has, isEqual } from "lodash-es";
import type { PolicySlice } from "@/stores/app/types";
import { PolicyType } from "@/types/proto-es/v1/org_policy_service_pb";

export function isUnconfirmed(error: unknown) {
  return (
    !(error instanceof ConnectError) ||
    [
      Code.Canceled,
      Code.Unknown,
      Code.DeadlineExceeded,
      Code.Internal,
      Code.Unavailable,
      Code.DataLoss,
    ].includes(error.code)
  );
}

// Read the submitted fields only. Other fields can change independently,
// and a failed read is not evidence that a write was rejected.
export async function saveAndVerify<T>(
  write: () => Promise<T>,
  verify: () => Promise<T | undefined>
): Promise<T> {
  try {
    return await write();
  } catch (error) {
    if (!isUnconfirmed(error)) throw error;
    const confirmed = await verify().catch(() => undefined);
    if (confirmed === undefined) throw error;
    return confirmed;
  }
}

export function matchesMask(
  actual: object,
  submitted: object,
  paths: string[]
) {
  return (
    paths.length > 0 &&
    paths.every((path) => {
      const key = path.split(".").map(camelCase);
      return (
        has(submitted, key) && isEqual(get(actual, key), get(submitted, key))
      );
    })
  );
}

export function saveReviewPolicy(
  store: PolicySlice,
  request: Parameters<PolicySlice["upsertPolicy"]>[0]
) {
  return saveAndVerify(
    () => store.upsertPolicy({ ...request, report: { byCaller: true } }),
    async () => {
      const { type, policy, enforce } = request.policy;
      if (type !== PolicyType.REVIEW_RULE && type !== PolicyType.REVIEW_AI)
        return;
      const current = await store.fetchPolicyByParentAndType({
        parentPath: request.parentPath,
        policyType: type,
        refresh: true,
      });
      // AI policy updates only patch content, preserving the paused state.
      if (
        !current ||
        (type === PolicyType.REVIEW_RULE && current.enforce !== enforce)
      )
        return;
      return isEqual(current.policy, policy) ? current : undefined;
    }
  );
}

export async function deleteReviewPolicy(
  store: PolicySlice,
  parentPath: string,
  policyType: PolicyType,
  name: string
) {
  await saveAndVerify(
    async () => {
      await store.deletePolicy(name, { byCaller: true });
      return true;
    },
    async () => {
      const current = await store.fetchPolicyByParentAndType({
        parentPath,
        policyType,
        refresh: true,
      });
      return current === null ? true : undefined;
    }
  );
}

export function saveQueryPolicy(
  store: PolicySlice,
  request: Parameters<PolicySlice["upsertPolicy"]>[0]
) {
  return saveAndVerify(
    () => store.upsertPolicy({ ...request, report: { byCaller: true } }),
    async () => {
      const policy = await store.fetchPolicyByParentAndType({
        parentPath: request.parentPath,
        policyType: PolicyType.DATA_QUERY,
        refresh: true,
      });
      return policy && isEqual(policy.policy, request.policy.policy)
        ? policy
        : undefined;
    }
  );
}
