import { afterEach, describe, expect, test } from "vitest";
import { ExprType } from "@/modules/cel/types";
import { WorkspaceApprovalSetting_Rule_Source as Source } from "@/types/proto-es/v1/setting_service_pb";
import {
  type ApprovalRuleEditorSnapshot,
  getApprovalRuleEditorContext,
  isSavedApprovalRuleTarget,
  normalizeApprovalReviewerFlow,
  registerApprovalRuleEditor,
} from "./approvalPageContext";

const scope = {
  workspaceName: "workspaces/example",
  userName: "users/member@example.com",
};
const fields = (): ApprovalRuleEditorSnapshot => ({
  mode: "create",
  source: Source.CHANGE_DATABASE,
  title: "Production review",
  description: "Owner review",
  condition: { type: ExprType.ConditionGroup, operator: "_&&_", args: [] },
  conditionComplete: false,
  roles: ["roles/projectOwner"],
  noApprovalRequired: false,
});
const cleanups: (() => void)[] = [];
const register = (
  getSnapshot: () =>
    | ApprovalRuleEditorSnapshot
    | Promise<ApprovalRuleEditorSnapshot | undefined>
    | undefined
) => {
  const cleanup = registerApprovalRuleEditor(scope, getSnapshot);
  cleanups.push(cleanup);
  return cleanup;
};
afterEach(() => {
  for (const cleanup of cleanups.splice(0)) cleanup();
});

describe("approvalPageContext", () => {
  test("accepts only a compact lowercase SHA-256 saved-rule fingerprint", () => {
    const target = { index: 0, baselineHash: "a".repeat(64) };
    expect(isSavedApprovalRuleTarget(target)).toBe(true);
    for (const baselineHash of [
      "",
      "a".repeat(63),
      "a".repeat(65),
      "A".repeat(64),
      "g".repeat(64),
    ]) {
      expect(isSavedApprovalRuleTarget({ ...target, baselineHash })).toBe(
        false
      );
    }
    expect(
      isSavedApprovalRuleTarget({ index: 0, baseline: '{"rules":[]}' })
    ).toBe(false);
  });

  test("captures only immutable flow fields without an editor binding", () => {
    const current = fields();
    const captured = normalizeApprovalReviewerFlow(current);
    expect(captured).toEqual({
      source: current.source,
      title: current.title,
      roles: current.roles,
    });
    expect(captured?.roles).not.toBe(current.roles);
    current.roles.push("roles/workspaceDBA");
    current.title = "Edited later";
    expect(captured).toEqual({
      source: Source.CHANGE_DATABASE,
      title: "Production review",
      roles: ["roles/projectOwner"],
    });
  });

  test.each([
    null,
    {},
    { ...fields(), source: -1 },
    { ...fields(), title: 17 },
    { ...fields(), title: "x".repeat(20001) },
    { ...fields(), roles: [] },
    { ...fields(), roles: ["invalid"] },
    { ...fields(), roles: [17] },
  ])("rejects invalid captured reviewer flow %j", (value) => {
    expect(normalizeApprovalReviewerFlow(value)).toBeNull();
  });

  test("exposes current local fields as unsaved evidence without sharing mutable values", async () => {
    const current = fields();
    register(() => current);
    const result = await getApprovalRuleEditorContext(scope);
    expect(result).toMatchObject({
      status: "available",
      provenance: "local-unsaved",
      title: "Production review",
      source: "CHANGE_DATABASE",
      conditionComplete: false,
    });
    if (result.status !== "available")
      throw new Error("Expected a local editor");
    result.roles.push("roles/other");
    expect(current.roles).toEqual(["roles/projectOwner"]);
    current.title = "Updated locally";
    expect(await getApprovalRuleEditorContext(scope)).toMatchObject({
      title: "Updated locally",
    });
  });

  test.each([
    { ...scope, workspaceName: "workspaces/other" },
    { ...scope, userName: "users/other@example.com" },
  ])(
    "does not expose another editor scope: $workspaceName $userName",
    async (other) => {
      register(fields);
      expect(await getApprovalRuleEditorContext(other)).toEqual({
        status: "not_open",
      });
    }
  );

  test("unregisters only the matching owner", async () => {
    const old = register(fields);
    register(() => ({ ...fields(), title: "New editor", mode: "edit" }));
    old();
    expect(await getApprovalRuleEditorContext(scope)).toMatchObject({
      title: "New editor",
      mode: "edit",
    });
    cleanups.at(-1)!();
    expect(await getApprovalRuleEditorContext(scope)).toEqual({
      status: "not_open",
    });
  });

  test("discards snapshots from a replaced owner while an asynchronous read is pending", async () => {
    let resolve!: (value: ApprovalRuleEditorSnapshot) => void;
    register(
      () =>
        new Promise((done) => {
          resolve = done;
        })
    );
    const pending = getApprovalRuleEditorContext(scope);
    register(fields);
    resolve(fields());
    expect(await pending).toEqual({ status: "unavailable" });
  });

  test("reports oversized or failed snapshots as unavailable, not a truncated valid condition", async () => {
    register(() => ({ ...fields(), description: "x".repeat(30000) }));
    expect(await getApprovalRuleEditorContext(scope)).toEqual({
      status: "unavailable",
    });
    register(() => {
      throw new Error("editor unavailable");
    });
    expect(await getApprovalRuleEditorContext(scope)).toEqual({
      status: "unavailable",
    });
  });
});
