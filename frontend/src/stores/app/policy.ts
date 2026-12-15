import { create as createProto } from "@bufbuild/protobuf";
import { Code, ConnectError, createContextValues } from "@connectrpc/connect";
import { orgPolicyServiceClientConnect } from "@/api";
import { silentContextKey } from "@/api/context-key";
import {
  DeletePolicyRequestSchema,
  GetPolicyRequestSchema,
  type Policy,
  PolicyResourceType,
  PolicySchema,
  PolicyType,
  type QueryDataPolicy,
  QueryDataPolicySchema,
  RolloutPolicySchema,
  UpdatePolicyRequestSchema,
} from "@/types/proto-es/v1/org_policy_service_pb";
import type { AppSliceCreator, PolicySlice } from "./types";
import { callOptions, toError } from "./utils";

const getUpdateMaskFromPolicyType = (policyType: PolicyType): string[] => {
  switch (policyType) {
    case PolicyType.ROLLOUT_POLICY:
      return [PolicySchema.field.rolloutPolicy.name];
    case PolicyType.MASKING_EXEMPTION:
      return [PolicySchema.field.maskingExemptionPolicy.name];
    case PolicyType.MASKING_RULE:
      return [PolicySchema.field.maskingRulePolicy.name];
    case PolicyType.DATA_QUERY:
      return [PolicySchema.field.queryDataPolicy.name];
    case PolicyType.TAG:
      return [PolicySchema.field.tagPolicy.name];
    case PolicyType.REVIEW_RULE:
      // Saving the rules also re-enables a policy that was switched off
      // through the API, since the UI reads an unenforced policy as absent.
      return [
        PolicySchema.field.reviewRulePolicy.name,
        PolicySchema.field.enforce.name,
      ];
    case PolicyType.REVIEW_AI:
      // Saving the text leaves a policy paused through the API paused.
      return [PolicySchema.field.reviewAiPolicy.name];
    default:
      throw new Error(`unexpected policy type ${policyType}`);
  }
};

// Inlined to keep the app store's load graph free of `@/stores/modules/v1/common`.
const POLICY_NAME_PREFIX = "policies/";

// Normalizes `policies/{TYPE}` segments to lowercase so the cache key matches
// what the server returns.
const replacePolicyTypeNameToLowerCase = (name: string): string => {
  const pattern = /(^|\/)policies\/([^/]+)($|\/)/;
  const replaced = name.replace(
    pattern,
    (_, left: string, policyType: string, right: string) =>
      `${left}policies/${policyType.toLowerCase()}${right}`
  );
  return replaced.startsWith("/") ? replaced.slice(1) : replaced;
};

// Stable empty singleton — subscribers compare by reference, so we MUST NOT
// build a fresh object on every call.
const EMPTY_QUERY_DATA_POLICY: QueryDataPolicy = createProto(
  QueryDataPolicySchema,
  { maximumResultRows: -1 }
);

export const getEmptyRolloutPolicy = (
  parentPath: string,
  resourceType: PolicyResourceType
): Policy =>
  createProto(PolicySchema, {
    name: policyResourceName(parentPath, PolicyType.ROLLOUT_POLICY),
    inheritFromParent: false,
    type: PolicyType.ROLLOUT_POLICY,
    resourceType,
    enforce: true,
    policy: {
      case: "rolloutPolicy",
      value: createProto(RolloutPolicySchema, { automatic: false, roles: [] }),
    },
  });

const policyResourceName = (parent: string, policyType: PolicyType) =>
  replacePolicyTypeNameToLowerCase(
    `${parent}/${POLICY_NAME_PREFIX}${PolicyType[policyType]}`
  );

/**
 * `policyMapByName` cache + sync/async getters keyed by resource name.
 */
export const createPolicySlice: AppSliceCreator<PolicySlice> = (set, get) => {
  // Resolves to the policy; to null when the resource has none, caching a
  // stand-in so repeated lookups do not hammer the backend; or to undefined
  // when the read failed, leaving the cache as it was.
  const fetchPolicy = async (
    name: string,
    refresh: boolean
  ): Promise<Policy | null | undefined> => {
    const key = replacePolicyTypeNameToLowerCase(name);
    const cached = get().policyMapByName[key];
    if (cached && !refresh) return cached;
    const pending = get().policyRequests[key];
    if (pending) return pending;

    const request = orgPolicyServiceClientConnect
      .getPolicy(createProto(GetPolicyRequestSchema, { name }), {
        contextValues: createContextValues().set(silentContextKey, true),
      })
      .then((policy) => {
        set((state) => {
          const { [key]: _, ...policyRequests } = state.policyRequests;
          return {
            policyMapByName: {
              ...state.policyMapByName,
              [policy.name]: policy,
            },
            policyErrorsByName: {
              ...state.policyErrorsByName,
              [key]: undefined,
            },
            policyRequests,
          };
        });
        return policy;
      })
      .catch((error): null | undefined => {
        const notFound =
          error instanceof ConnectError && error.code === Code.NotFound;
        set((state) => {
          const { [key]: _, ...policyRequests } = state.policyRequests;
          const policyErrorsByName = {
            ...state.policyErrorsByName,
            [key]: notFound ? undefined : toError(error),
          };
          if (notFound) {
            return {
              policyMapByName: {
                ...state.policyMapByName,
                [key]: createProto(PolicySchema, { name }),
              },
              policyErrorsByName,
              policyRequests,
            };
          }
          return { policyErrorsByName, policyRequests };
        });
        return notFound ? null : undefined;
      });
    set((state) => ({
      policyRequests: { ...state.policyRequests, [key]: request },
    }));
    return request;
  };

  return {
    policyMapByName: {},
    policyRequests: {},
    policyErrorsByName: {},

    getOrFetchPolicyByName: async (name, refresh = false) =>
      (await fetchPolicy(name, refresh)) ?? undefined,

    getPolicyByParentAndType: ({ parentPath, policyType }) =>
      get().policyMapByName[policyResourceName(parentPath, policyType)],

    getOrFetchPolicyByParentAndType: ({ parentPath, policyType, refresh }) =>
      get().getOrFetchPolicyByName(
        policyResourceName(parentPath, policyType),
        refresh
      ),

    fetchPolicyByParentAndType: ({ parentPath, policyType, refresh = false }) =>
      fetchPolicy(policyResourceName(parentPath, policyType), refresh),

    getQueryDataPolicyByParent: (parent) => {
      const policy = get().getPolicyByParentAndType({
        parentPath: parent,
        policyType: PolicyType.DATA_QUERY,
      });
      return policy?.policy?.case === "queryDataPolicy"
        ? policy.policy.value
        : EMPTY_QUERY_DATA_POLICY;
    },

    upsertPolicy: async ({ parentPath, policy }, report) => {
      if (!policy.type) {
        throw new Error("policy type is required");
      }
      const name = policyResourceName(parentPath, policy.type);
      const response = await orgPolicyServiceClientConnect.updatePolicy(
        createProto(UpdatePolicyRequestSchema, {
          policy: createProto(PolicySchema, {
            name,
            inheritFromParent: policy.inheritFromParent ?? false,
            type: policy.type,
            resourceType:
              policy.resourceType ??
              PolicyResourceType.RESOURCE_TYPE_UNSPECIFIED,
            enforce: policy.enforce ?? false,
            policy: policy.policy,
          }),
          updateMask: { paths: getUpdateMaskFromPolicyType(policy.type) },
          allowMissing: true,
        }),
        callOptions(report)
      );
      set((state) => ({
        policyMapByName: {
          ...state.policyMapByName,
          [response.name]: response,
        },
        policyErrorsByName: {
          ...state.policyErrorsByName,
          [name]: undefined,
        },
      }));
      return response;
    },

    deletePolicy: async (name, report) => {
      await orgPolicyServiceClientConnect.deletePolicy(
        createProto(DeletePolicyRequestSchema, { name }),
        callOptions(report)
      );
      const key = replacePolicyTypeNameToLowerCase(name);
      set((state) => {
        const { [key]: _removed, ...policyMapByName } = state.policyMapByName;
        return { policyMapByName };
      });
    },
  };
};
