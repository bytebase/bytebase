// @vitest-environment node
import { create } from "@bufbuild/protobuf";
import { afterEach, describe, expect, test, vi } from "vitest";
import { ExprSchema as ConditionExprSchema } from "@/types/proto-es/google/type/expr_pb";
import { BindingSchema } from "@/types/proto-es/v1/iam_policy_pb";
import type * as Utils from "@/utils";
import { getMemberBinding, groupProjectRoleBindings } from "./memberBindings";

const mocks = vi.hoisted(() => ({ permissions: new Set<string>() }));
vi.mock("@/utils", async (importOriginal) => ({
  ...(await importOriginal<typeof Utils>()),
  hasWorkspacePermissionV2: (permission: string) =>
    mocks.permissions.has(permission),
}));

describe("getMemberBinding", () => {
  afterEach(() => mocks.permissions.clear());

  test.each([
    { permission: "bb.users.list", pending: true },
    { permission: "bb.users.get", pending: false },
  ])(
    "an unresolved member is pending with $permission: $pending",
    ({ permission, pending }) => {
      mocks.permissions.add(permission);
      expect(getMemberBinding("user:invited@example.com", "")).toMatchObject({
        title: "invited@example.com",
        pending,
      });
    }
  );
});

describe("groupProjectRoleBindings", () => {
  test("groups repeated roles without dropping distinct bindings", () => {
    const activeProjectDeveloper = create(BindingSchema, {
      role: "roles/projectDeveloper",
      members: ["user:test@example.com"],
    });
    const expiredProjectDeveloper = create(BindingSchema, {
      role: "roles/projectDeveloper",
      members: ["user:test@example.com"],
      condition: create(ConditionExprSchema, {
        expression: 'request.time < timestamp("2000-01-01T00:00:00Z")',
      }),
    });
    const sqlEditorUser = create(BindingSchema, {
      role: "roles/sqlEditorUser",
      members: ["user:test@example.com"],
    });

    const result = groupProjectRoleBindings([
      expiredProjectDeveloper,
      activeProjectDeveloper,
      sqlEditorUser,
    ]);

    expect(result.map((group) => group.role)).toEqual([
      "roles/projectDeveloper",
      "roles/sqlEditorUser",
    ]);
    expect(result[0].bindings).toEqual([
      expiredProjectDeveloper,
      activeProjectDeveloper,
    ]);
  });
});
