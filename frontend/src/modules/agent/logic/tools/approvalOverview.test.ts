// @vitest-environment node
import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { State } from "@/types/proto-es/v1/common_pb";
import { ProjectSchema } from "@/types/proto-es/v1/project_service_pb";
import {
  SettingSchema,
  WorkspaceApprovalSetting_Rule_Source as Source,
  WorkspaceApprovalSetting_RuleSchema,
} from "@/types/proto-es/v1/setting_service_pb";

const mocks = vi.hoisted(() => ({ getSetting: vi.fn(), getProject: vi.fn() }));
vi.mock("@/api", () => ({
  settingServiceClientConnect: { getSetting: mocks.getSetting },
  projectServiceClientConnect: { getProject: mocks.getProject },
}));

import { createApprovalOverviewTool } from "./approvalOverview";

const rule = (source = Source.CHANGE_DATABASE) =>
  create(WorkspaceApprovalSetting_RuleSchema, {
    source,
    condition: { expression: 'resource.environment_id == "prod"' },
    template: {
      title: "Production approval",
      description: "Require an owner",
      flow: { roles: ["roles/projectOwner"] },
    },
  });
const setting = (rules = [rule()]) =>
  create(SettingSchema, {
    name: "settings/WORKSPACE_APPROVAL",
    value: { value: { case: "workspaceApproval", value: { rules } } },
  });
const read = async (projectName?: string) =>
  JSON.parse(await createApprovalOverviewTool({ projectName })());

describe("approvalOverview", () => {
  beforeEach(() => {
    mocks.getSetting.mockReset().mockResolvedValue(setting());
    mocks.getProject.mockReset().mockResolvedValue(
      create(ProjectSchema, {
        name: "projects/demo",
        state: State.ACTIVE,
        requireIssueApproval: true,
        allowSelfApproval: false,
        allowLastPlanEditorApproval: false,
      })
    );
  });

  test("preserves saved rule order and distinguishes skipped conditions from no-approval flows", async () => {
    const skipped = rule(Source.REQUEST_ACCESS);
    skipped.condition = undefined;
    const fallback = rule(Source.SOURCE_UNSPECIFIED);
    fallback.condition!.expression = "true";
    fallback.template!.flow!.roles = [];
    mocks.getSetting.mockResolvedValue(setting([skipped, rule(), fallback]));

    const result = await read();
    expect(result.policy).toMatchObject({
      status: "available",
      provenance: "saved",
      totalRules: 3,
      partial: false,
      rules: [
        { position: 1, source: "REQUEST_ACCESS", conditionBehavior: "skipped" },
        {
          position: 2,
          source: "CHANGE_DATABASE",
          condition: 'resource.environment_id == "prod"',
          flow: { roles: ["roles/projectOwner"], noApprovalRequired: false },
        },
        {
          position: 3,
          source: "SOURCE_UNSPECIFIED",
          conditionBehavior: "catch-all",
          flow: { roles: [], noApprovalRequired: true },
        },
      ],
    });
    expect(result.project).toEqual({ status: "not_selected" });
    expect(mocks.getProject).not.toHaveBeenCalled();
  });

  test("reports bound Project restrictions without claiming a matching rule", async () => {
    const result = await read("projects/demo");
    expect(result.project).toMatchObject({
      status: "available",
      name: "projects/demo",
      requireIssueApproval: true,
      allowSelfApproval: false,
      allowLastPlanEditorApproval: false,
    });
    expect(result).not.toHaveProperty("matchedRule");
    expect(mocks.getSetting.mock.calls[0][0]).toMatchObject({
      name: "settings/WORKSPACE_APPROVAL",
    });
    expect(mocks.getProject.mock.calls[0][0]).toMatchObject({
      name: "projects/demo",
    });
  });

  test.each(["projects/-", "projects/demo/extra", "workspaces/demo"])(
    "rejects invalid bound Project %s without reading configuration",
    async (projectName) => {
      expect(await read(projectName)).toHaveProperty("error");
      expect(mocks.getSetting).not.toHaveBeenCalled();
      expect(mocks.getProject).not.toHaveBeenCalled();
    }
  );

  test("keeps policy evidence when Project settings are unavailable or mismatched", async () => {
    mocks.getProject.mockRejectedValueOnce(
      new ConnectError("denied", Code.PermissionDenied)
    );
    expect(await read("projects/demo")).toMatchObject({
      policy: { status: "available" },
      project: { status: "unavailable" },
    });
    mocks.getProject.mockResolvedValueOnce(
      create(ProjectSchema, { name: "projects/other" })
    );
    expect((await read("projects/demo")).project.status).toBe("unavailable");
  });

  test("does not equate denied or malformed settings with an empty policy", async () => {
    mocks.getSetting.mockRejectedValueOnce(
      new ConnectError("denied", Code.PermissionDenied)
    );
    const denied = await read("projects/demo");
    expect(denied.policy).toMatchObject({ status: "unavailable" });
    expect(denied.policy).not.toHaveProperty("rules");
    expect(denied.project.status).toBe("available");
    mocks.getSetting.mockResolvedValueOnce(
      create(SettingSchema, { name: "settings/OTHER" })
    );
    expect((await read()).policy.status).toBe("unavailable");
  });

  test("does not treat a missing template as a no-approval rule", async () => {
    const malformed = rule();
    malformed.template = undefined;
    mocks.getSetting.mockResolvedValueOnce(setting([malformed]));
    expect((await read()).policy.rules[0].flow).toEqual({
      status: "unavailable",
    });
  });

  test("bounds rule details and marks truncation instead of implying complete coverage", async () => {
    const long = rule();
    long.condition!.expression = "x".repeat(5000);
    long.template!.flow!.roles = Array.from(
      { length: 30 },
      (_, i) => `roles/reviewer${i}`
    );
    mocks.getSetting.mockResolvedValueOnce(
      setting([long, ...Array.from({ length: 60 }, () => rule())])
    );
    const policy = (await read()).policy;
    expect(policy.totalRules).toBe(61);
    expect(policy.rules.length).toBeLessThan(61);
    expect(policy.partial).toBe(true);
    expect(policy.rules[0].condition.length).toBeLessThan(5000);
    expect(policy.rules[0].conditionTruncated).toBe(true);
    expect(policy.rules[0].flow).toMatchObject({
      totalSteps: 30,
      partial: true,
    });
  });

  test("omits oversized role identities without turning them into another role or no-approval flow", async () => {
    const oversized = rule();
    oversized.template!.flow!.roles = ["roles/" + "x".repeat(50000)];
    mocks.getSetting.mockResolvedValueOnce(setting([oversized]));
    const result = await read();
    expect(JSON.stringify(result).length).toBeLessThan(6000);
    expect(result.policy.partial).toBe(true);
    expect(result.policy.rules[0].flow).toMatchObject({
      roles: [],
      totalSteps: 1,
      noApprovalRequired: false,
      partial: true,
      omittedRolePositions: [1],
    });
  });

  test("discards evidence when the execution scope changes while reading", async () => {
    let current = true;
    mocks.getSetting.mockImplementationOnce(async () => {
      current = false;
      return setting();
    });
    const result = JSON.parse(
      await createApprovalOverviewTool({ isCurrent: () => current })()
    );
    expect(result).toHaveProperty("error");
    expect(result).not.toHaveProperty("policy");
  });
});
