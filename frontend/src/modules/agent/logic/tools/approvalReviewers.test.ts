// @vitest-environment node
import { create } from "@bufbuild/protobuf";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { silentContextKey } from "@/api/context-key";
import { State } from "@/types/proto-es/v1/common_pb";
import { GroupSchema } from "@/types/proto-es/v1/group_service_pb";
import { IamPolicySchema } from "@/types/proto-es/v1/iam_policy_pb";
import { ServiceAccountSchema } from "@/types/proto-es/v1/service_account_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import { WorkloadIdentitySchema } from "@/types/proto-es/v1/workload_identity_service_pb";

const mocks = vi.hoisted(() => ({
  getProjectPolicy: vi.fn(),
  getWorkspacePolicy: vi.fn(),
  getGroup: vi.fn(),
  getUser: vi.fn(),
  getServiceAccount: vi.fn(),
  getWorkloadIdentity: vi.fn(),
}));

vi.mock("@/api", () => ({
  projectServiceClientConnect: { getIamPolicy: mocks.getProjectPolicy },
  workspaceServiceClientConnect: { getIamPolicy: mocks.getWorkspacePolicy },
  groupServiceClientConnect: { getGroup: mocks.getGroup },
  userServiceClientConnect: { getUser: mocks.getUser },
  serviceAccountServiceClientConnect: {
    getServiceAccount: mocks.getServiceAccount,
  },
  workloadIdentityServiceClientConnect: {
    getWorkloadIdentity: mocks.getWorkloadIdentity,
  },
}));

import { createApprovalReviewersTool } from "./approvalReviewers";

const ROLE = "roles/projectOwner";
const context = {
  projectName: "projects/orders",
  workspaceName: "workspaces/main",
};

function policy(members: string[], role = ROLE) {
  return create(IamPolicySchema, { bindings: [{ role, members }] });
}

function person(name: string, state = State.ACTIVE) {
  return create(UserSchema, {
    name,
    email: name.slice("users/".length),
    title: "Reviewer",
    state,
  });
}

async function read(args: Record<string, unknown> = { role: ROLE }) {
  return JSON.parse(await createApprovalReviewersTool(context)(args));
}

describe("approvalReviewers", () => {
  test.each(["2099-01-01", "2099-02-30T00:00:00Z", "2099-01-01T00:00:00Z\n"])(
    "does not prove membership from a JavaScript-normalized but backend-invalid timestamp: %s",
    async (timestamp) => {
      mocks.getProjectPolicy.mockResolvedValue(
        create(IamPolicySchema, {
          bindings: [
            {
              role: ROLE,
              members: ["user:reviewer@example.com"],
              condition: {
                expression: `request.time < timestamp("${timestamp}")`,
              },
            },
          ],
        })
      );
      const result = await read();
      expect(result).toMatchObject({
        status: "partial",
        holders: [],
        unresolved: [
          {
            kind: "binding",
            source: "project",
            reason: "condition_not_evaluated",
          },
        ],
      });
      expect(mocks.getUser).not.toHaveBeenCalled();
    }
  );
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-11-30T06:00:00.000Z"));
    for (const mock of Object.values(mocks)) mock.mockReset();
    mocks.getProjectPolicy.mockResolvedValue(create(IamPolicySchema));
    mocks.getWorkspacePolicy.mockResolvedValue(create(IamPolicySchema));
    mocks.getUser.mockImplementation(async ({ name }) => person(name));
  });

  afterEach(() => vi.useRealTimers());

  test.each([undefined, "projects/-", "projects/*", "projects/orders/extra"])(
    "does not inspect an unbound or noncanonical Project: %s",
    async (projectName) => {
      const result = JSON.parse(
        await createApprovalReviewersTool({ ...context, projectName })({
          role: ROLE,
        })
      );
      expect(result.error).toBeTypeOf("string");
      expect(mocks.getProjectPolicy).not.toHaveBeenCalled();
      expect(mocks.getWorkspacePolicy).not.toHaveBeenCalled();
    }
  );

  test.each([
    {},
    { role: "" },
    { role: "roles/*" },
    { role: 5 },
    { role: ROLE, project: "projects/other" },
    { role: ROLE, workspace: "workspaces/other" },
  ])("rejects invalid role or model-supplied scope: %j", async (args) => {
    expect((await read(args)).error).toBeTypeOf("string");
    expect(mocks.getProjectPolicy).not.toHaveBeenCalled();
    expect(mocks.getWorkspacePolicy).not.toHaveBeenCalled();
  });

  test("merges fresh Project and Workspace role holders with group provenance", async () => {
    mocks.getProjectPolicy.mockResolvedValue(
      policy(["user:alice@example.com", "group:reviewers@example.com"])
    );
    mocks.getWorkspacePolicy.mockResolvedValue(
      policy(["user:alice@example.com", "user:carol@example.com"])
    );
    mocks.getGroup.mockResolvedValue(
      create(GroupSchema, {
        name: "groups/reviewers@example.com",
        email: "reviewers@example.com",
        members: [{ member: "users/bob@example.com" }],
      })
    );

    const result = await read();
    expect(result).toMatchObject({
      project: "projects/orders",
      workspace: "workspaces/main",
      role: ROLE,
      observedAt: "2026-11-30T06:00:00.000Z",
      status: "available",
      membershipOnly: true,
      requestEligibility: "not_evaluated",
      holders: [
        {
          name: "users/alice@example.com",
          kind: "user",
          sources: ["project", "workspace"],
          viaGroups: [],
        },
        {
          name: "users/bob@example.com",
          kind: "user",
          sources: ["project"],
          viaGroups: ["groups/reviewers@example.com"],
        },
        {
          name: "users/carol@example.com",
          kind: "user",
          sources: ["workspace"],
          viaGroups: [],
        },
      ],
      allUsers: [],
      unresolved: [],
      truncated: false,
    });
    expect(mocks.getProjectPolicy.mock.calls[0][0].resource).toBe(
      "projects/orders"
    );
    expect(mocks.getWorkspacePolicy.mock.calls[0][0].resource).toBe(
      "workspaces/main"
    );
    expect(
      mocks.getProjectPolicy.mock.calls[0][1].contextValues.get(
        silentContextKey
      )
    ).toBe(true);
    await read();
    expect(mocks.getProjectPolicy).toHaveBeenCalledTimes(2);
    expect(mocks.getWorkspacePolicy).toHaveBeenCalledTimes(2);
    expect(mocks.getGroup).toHaveBeenCalledTimes(2);
    expect(mocks.getUser).toHaveBeenCalledTimes(6);
  });

  test("resolves machine principals only through their typed services", async () => {
    mocks.getProjectPolicy.mockResolvedValue(
      policy([
        "serviceAccount:robot@service.bytebase.com",
        "workloadIdentity:job@workload.bytebase.com",
        "user:robot@service.bytebase.com",
      ])
    );
    mocks.getServiceAccount.mockResolvedValue(
      create(ServiceAccountSchema, {
        name: "serviceAccounts/robot@service.bytebase.com",
        email: "robot@service.bytebase.com",
        title: "Robot",
        state: State.ACTIVE,
      })
    );
    mocks.getWorkloadIdentity.mockResolvedValue(
      create(WorkloadIdentitySchema, {
        name: "workloadIdentities/job@workload.bytebase.com",
        email: "job@workload.bytebase.com",
        title: "Job",
        state: State.ACTIVE,
      })
    );

    expect((await read()).holders).toEqual([
      {
        name: "serviceAccounts/robot@service.bytebase.com",
        kind: "serviceAccount",
        title: "Robot",
        sources: ["project"],
        viaGroups: [],
      },
      {
        name: "workloadIdentities/job@workload.bytebase.com",
        kind: "workloadIdentity",
        title: "Job",
        sources: ["project"],
        viaGroups: [],
      },
    ]);
    expect(mocks.getUser).not.toHaveBeenCalled();
  });

  test("preserves a canonical machine principal's type when normalizing members", async () => {
    mocks.getProjectPolicy.mockResolvedValue(
      policy(["serviceAccounts/robot@service.bytebase.com"])
    );
    mocks.getServiceAccount.mockResolvedValue(
      create(ServiceAccountSchema, {
        name: "serviceAccounts/robot@service.bytebase.com",
        email: "robot@service.bytebase.com",
        state: State.ACTIVE,
      })
    );

    expect(await read()).toMatchObject({
      status: "available",
      holders: [
        {
          name: "serviceAccounts/robot@service.bytebase.com",
          kind: "serviceAccount",
        },
      ],
    });
    expect(mocks.getUser).not.toHaveBeenCalled();
  });

  test("keeps allUsers symbolic instead of manufacturing or enumerating people", async () => {
    mocks.getProjectPolicy.mockResolvedValue(policy(["allUsers"]));
    mocks.getWorkspacePolicy.mockResolvedValue(policy(["allUsers"]));

    expect(await read()).toMatchObject({
      status: "available",
      holders: [],
      allUsers: [{ source: "project" }, { source: "workspace" }],
      requestEligibility: "not_evaluated",
    });
    expect(mocks.getUser).not.toHaveBeenCalled();
    expect(mocks.getGroup).not.toHaveBeenCalled();
  });

  test.each(["user:allUsers", "users/allUsers"])(
    "does not infer universal membership from an unavailable literal principal: %s",
    async (member) => {
      mocks.getProjectPolicy.mockResolvedValue(policy([member]));
      mocks.getUser.mockRejectedValue(new Error("not found"));

      expect(await read()).toMatchObject({
        status: "partial",
        holders: [],
        allUsers: [],
        unresolved: [
          { kind: "user", name: "users/allUsers", reason: "unavailable" },
        ],
      });
      expect(mocks.getUser.mock.calls[0][0].name).toBe("users/allUsers");
    }
  );

  test.each(["user:allUsers", "users/allUsers"])(
    "excludes an inactive literal principal without inferring universal membership: %s",
    async (member) => {
      mocks.getProjectPolicy.mockResolvedValue(policy([member]));
      mocks.getUser.mockResolvedValue(person("users/allUsers", State.DELETED));

      expect(await read()).toMatchObject({
        status: "available",
        holders: [],
        allUsers: [],
        unresolved: [],
      });
      expect(mocks.getUser.mock.calls[0][0].name).toBe("users/allUsers");
    }
  );

  test.each(["user:allUsers", "users/allUsers"])(
    "reports an active literal principal as one holder, not universal membership: %s",
    async (member) => {
      mocks.getProjectPolicy.mockResolvedValue(policy([member]));

      expect(await read()).toMatchObject({
        status: "available",
        holders: [
          {
            name: "users/allUsers",
            kind: "user",
            sources: ["project"],
            viaGroups: [],
          },
        ],
        allUsers: [],
        unresolved: [],
      });
    }
  );

  test("excludes expired and other-role bindings without guessing arbitrary conditions", async () => {
    mocks.getProjectPolicy.mockResolvedValue(
      create(IamPolicySchema, {
        bindings: [
          {
            role: ROLE,
            members: ["user:expired@example.com"],
            condition: {
              expression: 'request.time < timestamp("2026-11-29T00:00:00Z")',
            },
          },
          {
            role: ROLE,
            members: ["user:current@example.com"],
            condition: {
              expression: 'request.time < timestamp("2026-12-01T00:00:00Z")',
            },
          },
          {
            role: ROLE,
            members: ["user:conditional@example.com"],
            condition: { expression: 'resource.database == "orders"' },
          },
          {
            role: "roles/projectDeveloper",
            members: ["user:other@example.com"],
          },
        ],
      })
    );

    const result = await read();
    expect(result.status).toBe("partial");
    expect(
      result.holders.map((holder: { name: string }) => holder.name)
    ).toEqual(["users/current@example.com"]);
    expect(result.unresolved).toContainEqual(
      expect.objectContaining({ reason: "condition_not_evaluated" })
    );
    expect(mocks.getUser).toHaveBeenCalledTimes(1);
  });

  test("retains independently readable holders when policies or groups are unavailable", async () => {
    mocks.getProjectPolicy.mockResolvedValue(
      policy(["user:alice@example.com", "group:hidden@example.com"])
    );
    mocks.getWorkspacePolicy.mockRejectedValue(new Error("forbidden"));
    mocks.getGroup.mockRejectedValue(new Error("forbidden"));

    expect(await read()).toMatchObject({
      status: "partial",
      holders: [{ name: "users/alice@example.com" }],
      sources: {
        projectPolicy: "available",
        workspacePolicy: "unavailable",
      },
      unresolved: [
        {
          kind: "group",
          name: "groups/hidden@example.com",
          reason: "unavailable",
        },
      ],
    });
  });

  test("reports no readable policies as unavailable, not an empty reviewer result", async () => {
    mocks.getProjectPolicy.mockRejectedValue(new Error("forbidden"));
    mocks.getWorkspacePolicy.mockRejectedValue(new Error("forbidden"));
    expect(await read()).toMatchObject({
      status: "unavailable",
      sources: {
        projectPolicy: "unavailable",
        workspacePolicy: "unavailable",
      },
    });
  });

  test("never guesses a Workspace when its bound identity is absent or wildcard", async () => {
    mocks.getProjectPolicy.mockResolvedValue(
      policy(["user:alice@example.com"])
    );
    for (const workspaceName of [undefined, "workspaces/-", "workspaces/*"]) {
      const result = JSON.parse(
        await createApprovalReviewersTool({
          projectName: context.projectName,
          workspaceName,
        })({ role: ROLE })
      );
      expect(result).toMatchObject({
        status: "partial",
        sources: { workspacePolicy: "unavailable" },
        holders: [{ name: "users/alice@example.com" }],
      });
    }
    expect(mocks.getWorkspacePolicy).not.toHaveBeenCalled();
  });

  test("does not turn unavailable, deleted, or mismatched identities into active holders", async () => {
    mocks.getProjectPolicy.mockResolvedValue(
      policy([
        "user:hidden@example.com",
        "user:deleted@example.com",
        "user:wrong@example.com",
      ])
    );
    mocks.getUser.mockImplementation(async ({ name }) => {
      if (name === "users/hidden@example.com") throw new Error("forbidden");
      if (name === "users/deleted@example.com")
        return person(name, State.DELETED);
      return person("users/another@example.com");
    });

    expect(await read()).toMatchObject({
      status: "partial",
      holders: [],
      unresolved: [
        {
          kind: "user",
          name: "users/hidden@example.com",
          reason: "unavailable",
        },
        {
          kind: "user",
          name: "users/wrong@example.com",
          reason: "identity_mismatch",
        },
      ],
    });
  });

  test("bounds group expansion, principal reads, and holder output", async () => {
    mocks.getProjectPolicy.mockResolvedValue(
      policy([
        ...Array.from(
          { length: 12 },
          (_, index) => `group:team${index}@example.com`
        ),
        ...Array.from(
          { length: 25 },
          (_, index) => `user:person${index}@example.com`
        ),
      ])
    );
    mocks.getGroup.mockImplementation(async ({ name }) =>
      create(GroupSchema, { name, email: name.slice("groups/".length) })
    );

    const result = await read();
    expect(result.status).toBe("partial");
    expect(result.truncated).toBe(true);
    expect(result.holders).toHaveLength(20);
    expect(mocks.getGroup).toHaveBeenCalledTimes(10);
    expect(mocks.getUser).toHaveBeenCalledTimes(20);
  });

  test("bounds relevant binding processing and unresolved output", async () => {
    mocks.getProjectPolicy.mockResolvedValue(
      create(IamPolicySchema, {
        bindings: Array.from({ length: 60 }, (_, index) => ({
          role: ROLE,
          members: [`user:conditional${index}@example.com`],
          condition: { expression: 'resource.database == "orders"' },
        })),
      })
    );

    expect(await read()).toMatchObject({
      status: "partial",
      truncated: true,
      holders: [],
      unresolved: expect.any(Array),
    });
    expect((await read()).unresolved).toHaveLength(30);
    expect(mocks.getUser).not.toHaveBeenCalled();
  });

  test("rejects mismatched group evidence and does not expand nested groups", async () => {
    mocks.getProjectPolicy.mockResolvedValue(
      policy(["group:wrong@example.com", "group:nested@example.com"])
    );
    mocks.getGroup.mockImplementation(async ({ name }) =>
      create(GroupSchema, {
        name:
          name === "groups/wrong@example.com"
            ? "groups/unrelated@example.com"
            : name,
        email:
          name === "groups/wrong@example.com"
            ? "unrelated@example.com"
            : "nested@example.com",
        members: [{ member: "groups/not-a-person@example.com" }],
      })
    );

    expect(await read()).toMatchObject({
      status: "partial",
      holders: [],
      unresolved: [
        {
          kind: "group",
          name: "groups/wrong@example.com",
          reason: "identity_mismatch",
        },
        {
          kind: "group",
          name: "groups/nested@example.com",
          reason: "unsupported_member",
        },
      ],
    });
    expect(mocks.getGroup).toHaveBeenCalledTimes(2);
    expect(mocks.getUser).not.toHaveBeenCalled();
  });

  test.each(["scim-reviewers", "92133865-9814-43c0-827a-d879912ef359"])(
    "resolves an ID-bound group's email canonical name with its original policy provenance: %s",
    async (id) => {
      mocks.getProjectPolicy.mockResolvedValue(policy([`group:${id}`]));
      mocks.getWorkspacePolicy.mockResolvedValue(policy([`groups/${id}`]));
      mocks.getGroup.mockResolvedValue(
        create(GroupSchema, {
          name: "groups/reviewers@example.com",
          email: "reviewers@example.com",
          members: [{ member: "users/alice@example.com" }],
        })
      );

      expect(await read()).toMatchObject({
        status: "available",
        holders: [
          {
            name: "users/alice@example.com",
            sources: ["project", "workspace"],
            viaGroups: [`groups/${id}`],
          },
        ],
        unresolved: [],
      });
      expect(mocks.getGroup).toHaveBeenCalledTimes(1);
      expect(mocks.getGroup.mock.calls[0][0].name).toBe(`groups/${id}`);
    }
  );

  test.each(["scim-reviewers", "reviewers@example.com"])(
    "rejects a group response whose name conflicts with its canonical email: %s",
    async (identifier) => {
      mocks.getProjectPolicy.mockResolvedValue(policy([`group:${identifier}`]));
      mocks.getGroup.mockResolvedValue(
        create(GroupSchema, {
          name: `groups/${identifier}`,
          email: "another@example.com",
          members: [{ member: "users/alice@example.com" }],
        })
      );

      expect(await read()).toMatchObject({
        status: "partial",
        holders: [],
        unresolved: [
          {
            kind: "group",
            name: `groups/${identifier}`,
            reason: "identity_mismatch",
          },
        ],
      });
      expect(mocks.getUser).not.toHaveBeenCalled();
    }
  );

  test("resolves an ID-bound group that has no email", async () => {
    mocks.getProjectPolicy.mockResolvedValue(policy(["group:scim-reviewers"]));
    mocks.getGroup.mockResolvedValue(
      create(GroupSchema, {
        name: "groups/scim-reviewers",
        members: [{ member: "users/alice@example.com" }],
      })
    );

    expect(await read()).toMatchObject({
      status: "available",
      holders: [
        {
          name: "users/alice@example.com",
          sources: ["project"],
          viaGroups: ["groups/scim-reviewers"],
        },
      ],
      unresolved: [],
    });
  });

  test("does not dispatch oversized group identifiers from policy bindings", async () => {
    mocks.getProjectPolicy.mockResolvedValue(
      policy([`group:${"x".repeat(600)}@example.com`])
    );
    mocks.getGroup.mockImplementation(async ({ name }) =>
      create(GroupSchema, { name })
    );
    expect(await read()).toMatchObject({
      status: "partial",
      holders: [],
      unresolved: [expect.objectContaining({ reason: "unsupported_member" })],
    });
    expect(mocks.getGroup).not.toHaveBeenCalled();
  });

  test("does not start reads for a stale execution scope", async () => {
    const result = JSON.parse(
      await createApprovalReviewersTool({
        ...context,
        isCurrent: () => false,
      })({ role: ROLE })
    );
    expect(result.error).toBeTypeOf("string");
    expect(mocks.getProjectPolicy).not.toHaveBeenCalled();
    expect(mocks.getWorkspacePolicy).not.toHaveBeenCalled();
  });

  test("discards a pending snapshot when the execution scope changes", async () => {
    let current = true;
    let resolvePolicy: ((value: ReturnType<typeof policy>) => void) | undefined;
    mocks.getProjectPolicy.mockImplementation(
      () =>
        new Promise((resolve) => {
          resolvePolicy = resolve;
        })
    );
    const pending = createApprovalReviewersTool({
      ...context,
      isCurrent: () => current,
    })({ role: ROLE });
    current = false;
    resolvePolicy?.(policy(["user:alice@example.com"]));
    const result = JSON.parse(await pending);
    expect(result.error).toBeTypeOf("string");
    expect(result.holders).toBeUndefined();
    expect(mocks.getUser).not.toHaveBeenCalled();
    expect(mocks.getGroup).not.toHaveBeenCalled();
  });

  test("discards group membership when the execution scope changes during its read", async () => {
    let current = true;
    mocks.getProjectPolicy.mockResolvedValue(
      policy(["group:team@example.com"])
    );
    mocks.getGroup.mockImplementation(async ({ name }) => {
      current = false;
      return create(GroupSchema, {
        name,
        members: [{ member: "users/alice@example.com" }],
      });
    });

    const result = JSON.parse(
      await createApprovalReviewersTool({
        ...context,
        isCurrent: () => current,
      })({ role: ROLE })
    );
    expect(result.error).toBeTypeOf("string");
    expect(result.holders).toBeUndefined();
    expect(mocks.getUser).not.toHaveBeenCalled();
  });

  test("stops principal fanout and discards results when its scope changes", async () => {
    let current = true;
    mocks.getProjectPolicy.mockResolvedValue(
      policy(["user:alice@example.com", "user:bob@example.com"])
    );
    mocks.getUser.mockImplementation(async ({ name }) => {
      current = false;
      return person(name);
    });

    const result = JSON.parse(
      await createApprovalReviewersTool({
        ...context,
        isCurrent: () => current,
      })({ role: ROLE })
    );
    expect(result.error).toBeTypeOf("string");
    expect(result.holders).toBeUndefined();
    expect(mocks.getUser).toHaveBeenCalledTimes(1);
  });
});
