import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { orgPolicyServiceClientConnect } from "@/api";
import type { AgentSqlEditorSnapshot } from "@/modules/agent/logic/sqlEditorContext";
import { useAppStore } from "@/stores/app";
import { ActuatorInfoSchema } from "@/types/proto-es/v1/actuator_service_pb";
import { Engine, State } from "@/types/proto-es/v1/common_pb";
import { DatabaseSchema$ } from "@/types/proto-es/v1/database_service_pb";
import {
  type Policy,
  PolicySchema,
  PolicyType,
  QueryDataPolicySchema,
} from "@/types/proto-es/v1/org_policy_service_pb";
import {
  canShareSqlExecutionEvidence,
  canShareSqlExecutionSnapshots,
} from "./executionEvidencePolicy";

const workspace = "workspaces/demo";
const environment = "environments/prod";
const workspaceKey = `${workspace}/policies/data_query`;
const database = "instances/primary/databases/app";
const project = "projects/app";
const executionSnapshot: AgentSqlEditorSnapshot = {
  version: 1,
  project,
  connection: { database, project, engine: Engine.POSTGRES },
  attachment: {
    kind: "query-error",
    sql: "SELECT missing_column;",
    statement: "SELECT missing_column;",
    execution: { id: "recorded", resultIndex: 0, resultCount: 1 },
    error: { message: "Unknown column", truncated: false },
  },
};

function allowSnapshotSharing() {
  useAppStore.setState({
    databasesByName: {
      [database]: create(DatabaseSchema$, {
        name: database,
        project,
        state: State.ACTIVE,
        effectiveEnvironment: environment,
      }),
    },
    policyMapByName: {
      [workspaceKey]: create(PolicySchema, { name: workspaceKey }),
      [`${environment}/policies/data_query`]: create(PolicySchema, {
        name: `${environment}/policies/data_query`,
      }),
    },
  });
}

beforeEach(() => {
  useAppStore.setState(useAppStore.getInitialState(), true);
  useAppStore.setState({
    serverInfo: create(ActuatorInfoSchema, { workspace, aiEnabled: true }),
  });
});

afterEach(() => vi.restoreAllMocks());

test("dispatch checks leave turns without execution evidence unchanged", () => {
  expect(
    canShareSqlExecutionSnapshots(useAppStore.getState(), [
      undefined,
      { version: 1, project },
    ])
  ).toBe(true);
});

test("dispatch checks the frozen execution target rather than the active database", () => {
  allowSnapshotSharing();
  const frozen = structuredClone(executionSnapshot);
  expect(canShareSqlExecutionSnapshots(useAppStore.getState(), [frozen])).toBe(
    true
  );
  const other = {
    ...frozen,
    attachment: undefined,
    connection: {
      ...frozen.connection!,
      database: "instances/other/databases/other",
    },
  };
  const policyName = `${environment}/policies/data_query`;
  useAppStore.setState((state) => ({
    policyMapByName: {
      ...state.policyMapByName,
      [policyName]: create(PolicySchema, {
        name: policyName,
        policy: {
          case: "queryDataPolicy",
          value: create(QueryDataPolicySchema, { disableCopyData: true }),
        },
      }),
    },
  }));
  expect(
    canShareSqlExecutionSnapshots(useAppStore.getState(), [other, frozen])
  ).toBe(false);
  expect(frozen).toEqual(executionSnapshot);
});

test.each([
  "missing",
  "pending",
  "failed",
  "project-changed",
  "deleted",
] as const)("dispatch fails closed when the frozen database is %s", (state) => {
  allowSnapshotSharing();
  const row = useAppStore.getState().databasesByName[database];
  if (state === "missing") useAppStore.setState({ databasesByName: {} });
  if (state === "pending")
    useAppStore.setState({
      databaseRequests: { [database]: new Promise(() => {}) },
    });
  if (state === "failed")
    useAppStore.setState({
      databaseErrorsByName: { [database]: new Error("Read failed") },
    });
  if (state === "project-changed")
    useAppStore.setState({
      databasesByName: { [database]: { ...row, project: "projects/other" } },
    });
  if (state === "deleted")
    useAppStore.setState({
      databasesByName: { [database]: { ...row, state: State.DELETED } },
    });
  expect(
    canShareSqlExecutionSnapshots(useAppStore.getState(), [executionSnapshot])
  ).toBe(false);
});

test.each([workspace, environment])(
  "dispatch blocks a pending, failed, or restricted policy for %s",
  (parent) => {
    allowSnapshotSharing();
    const name = `${parent}/policies/data_query`;
    expect(
      canShareSqlExecutionSnapshots(useAppStore.getState(), [executionSnapshot])
    ).toBe(true);
    useAppStore.setState({ policyRequests: { [name]: new Promise(() => {}) } });
    expect(
      canShareSqlExecutionSnapshots(useAppStore.getState(), [executionSnapshot])
    ).toBe(false);
    useAppStore.setState({
      policyRequests: {},
      policyErrorsByName: { [name]: new Error("Read failed") },
    });
    expect(
      canShareSqlExecutionSnapshots(useAppStore.getState(), [executionSnapshot])
    ).toBe(false);
    useAppStore.setState((state) => ({
      policyErrorsByName: {},
      policyMapByName: {
        ...state.policyMapByName,
        [name]: create(PolicySchema, {
          name,
          policy: {
            case: "queryDataPolicy",
            value: create(QueryDataPolicySchema, { disableCopyData: true }),
          },
        }),
      },
    }));
    expect(
      canShareSqlExecutionSnapshots(useAppStore.getState(), [executionSnapshot])
    ).toBe(false);
  }
);

test("dispatch rechecks the database's current environment without changing evidence", () => {
  allowSnapshotSharing();
  useAppStore.setState((state) => ({
    databasesByName: {
      [database]: {
        ...state.databasesByName[database],
        effectiveEnvironment: "environments/new",
      },
    },
  }));
  expect(
    canShareSqlExecutionSnapshots(useAppStore.getState(), [executionSnapshot])
  ).toBe(false);
});

test("a known database without an environment needs only the workspace policy", () => {
  allowSnapshotSharing();
  useAppStore.setState((state) => ({
    databasesByName: {
      [database]: {
        ...state.databasesByName[database],
        effectiveEnvironment: "",
      },
    },
  }));
  expect(
    canShareSqlExecutionSnapshots(useAppStore.getState(), [executionSnapshot])
  ).toBe(true);
});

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
