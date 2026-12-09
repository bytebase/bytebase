import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { orgPolicyServiceClientConnect } from "@/api";
import { useAppStore } from "@/stores/app";
import { ActuatorInfoSchema } from "@/types/proto-es/v1/actuator_service_pb";
import {
  type Policy,
  PolicySchema,
  PolicyType,
  QueryDataPolicySchema,
} from "@/types/proto-es/v1/org_policy_service_pb";
import { canShareSqlExecutionEvidence } from "./executionEvidencePolicy";

const workspace = "workspaces/demo";
const environment = "environments/prod";
const workspaceKey = `${workspace}/policies/data_query`;

beforeEach(() => {
  useAppStore.setState(useAppStore.getInitialState(), true);
  useAppStore.setState({
    serverInfo: create(ActuatorInfoSchema, { workspace, aiEnabled: true }),
  });
});

afterEach(() => vi.restoreAllMocks());

test("unknown and forbidden policy reads stay closed, unlike confirmed absence", async () => {
  const getPolicy = vi.spyOn(orgPolicyServiceClientConnect, "getPolicy");
  const app = useAppStore.getState();
  expect(canShareSqlExecutionEvidence(app)).toBe(false);
  getPolicy.mockRejectedValueOnce(
    new ConnectError("Forbidden", Code.PermissionDenied)
  );
  await app.getOrFetchPolicyByParentAndType({
    parentPath: workspace,
    policyType: PolicyType.DATA_QUERY,
  });
  expect(canShareSqlExecutionEvidence(useAppStore.getState())).toBe(false);
  expect(
    useAppStore.getState().getPolicyByParentAndType({
      parentPath: workspace,
      policyType: PolicyType.DATA_QUERY,
    })
  ).toBeUndefined();

  getPolicy.mockRejectedValueOnce(new ConnectError("Absent", Code.NotFound));
  await app.getOrFetchPolicyByParentAndType({
    parentPath: workspace,
    policyType: PolicyType.DATA_QUERY,
  });
  expect(
    useAppStore.getState().getPolicyByParentAndType({
      parentPath: workspace,
      policyType: PolicyType.DATA_QUERY,
    })
  ).toMatchObject({ name: workspaceKey });
  expect(canShareSqlExecutionEvidence(useAppStore.getState())).toBe(true);
  expect(
    canShareSqlExecutionEvidence(useAppStore.getState(), environment)
  ).toBe(false);

  getPolicy.mockRejectedValueOnce(new ConnectError("Absent", Code.NotFound));
  await app.getOrFetchPolicyByParentAndType({
    parentPath: environment,
    policyType: PolicyType.DATA_QUERY,
  });
  expect(
    canShareSqlExecutionEvidence(useAppStore.getState(), environment)
  ).toBe(true);
});

test("a pending refresh blocks even a cached permissive policy until it settles", async () => {
  useAppStore.setState({
    policyMapByName: {
      [workspaceKey]: create(PolicySchema, { name: workspaceKey }),
    },
  });
  expect(canShareSqlExecutionEvidence(useAppStore.getState())).toBe(true);
  let resolvePolicy!: (policy: Policy) => void;
  vi.spyOn(orgPolicyServiceClientConnect, "getPolicy").mockReturnValueOnce(
    new Promise((resolve) => {
      resolvePolicy = resolve;
    })
  );
  const request = useAppStore.getState().getOrFetchPolicyByParentAndType({
    parentPath: workspace,
    policyType: PolicyType.DATA_QUERY,
    refresh: true,
  });
  expect(canShareSqlExecutionEvidence(useAppStore.getState())).toBe(false);
  resolvePolicy(
    create(PolicySchema, {
      name: workspaceKey,
      type: PolicyType.DATA_QUERY,
      policy: {
        case: "queryDataPolicy",
        value: create(QueryDataPolicySchema, { disableCopyData: true }),
      },
    })
  );
  await request;
  expect(canShareSqlExecutionEvidence(useAppStore.getState())).toBe(false);
});

test.each([
  ["cached allowance", Code.PermissionDenied],
  ["cached absence", Code.PermissionDenied],
  ["cached allowance", Code.Unavailable],
  ["cached absence", Code.Unavailable],
] as const)(
  "%s stays closed after a failed %s refresh until a confirmed read recovers",
  async (initial, code) => {
    const find = {
      parentPath: workspace,
      policyType: PolicyType.DATA_QUERY,
      refresh: true,
    };
    const row = create(PolicySchema, {
      name: workspaceKey,
      type: PolicyType.DATA_QUERY,
      policy: { case: "queryDataPolicy", value: create(QueryDataPolicySchema) },
    });
    const getPolicy = vi.spyOn(orgPolicyServiceClientConnect, "getPolicy");
    if (initial === "cached absence") {
      getPolicy.mockRejectedValueOnce(
        new ConnectError("Absent", Code.NotFound)
      );
    } else {
      getPolicy.mockResolvedValueOnce(row);
    }
    await useAppStore.getState().fetchPolicyByParentAndType(find);
    const cached = useAppStore.getState().getPolicyByParentAndType(find);
    expect(canShareSqlExecutionEvidence(useAppStore.getState())).toBe(true);

    let rejectPolicy!: (error: Error) => void;
    getPolicy.mockReturnValueOnce(
      new Promise((_, reject) => {
        rejectPolicy = reject;
      })
    );
    const request = useAppStore.getState().fetchPolicyByParentAndType(find);
    expect(canShareSqlExecutionEvidence(useAppStore.getState())).toBe(false);
    rejectPolicy(new ConnectError("Read failed", code));
    await request;
    expect(useAppStore.getState().policyRequests).toEqual({});
    expect(useAppStore.getState().getPolicyByParentAndType(find)).toBe(cached);
    expect(canShareSqlExecutionEvidence(useAppStore.getState())).toBe(false);
    await expect(
      useAppStore.getState().getOrFetchPolicyByParentAndType({
        ...find,
        refresh: false,
      })
    ).resolves.toBe(cached);
    expect(canShareSqlExecutionEvidence(useAppStore.getState())).toBe(false);

    if (initial === "cached absence") {
      getPolicy.mockResolvedValueOnce(row);
    } else {
      getPolicy.mockRejectedValueOnce(
        new ConnectError("Absent", Code.NotFound)
      );
    }
    const recovery = useAppStore.getState().fetchPolicyByParentAndType(find);
    expect(canShareSqlExecutionEvidence(useAppStore.getState())).toBe(false);
    await recovery;
    expect(canShareSqlExecutionEvidence(useAppStore.getState())).toBe(true);
  }
);
