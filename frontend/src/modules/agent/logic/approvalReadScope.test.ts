// @vitest-environment node
import { beforeEach, expect, test, vi } from "vitest";

const mocks = vi.hoisted(() => ({
  getSetting: vi.fn(),
  getProject: vi.fn(),
  getPolicy: vi.fn(),
  app: {
    workspace: { name: "workspaces/a" },
    currentUser: {
      name: "users/member@example.com",
      email: "member@example.com",
      workspace: "workspaces/a",
    },
  },
}));
vi.mock("@/stores/app", () => ({
  useAppStore: {
    getState: () => ({
      ...mocks.app,
      workspaceResourceName: () => mocks.app.workspace.name,
    }),
  },
}));
vi.mock("@/api", () => ({
  settingServiceClientConnect: { getSetting: mocks.getSetting },
  projectServiceClientConnect: {
    getProject: mocks.getProject,
    getIamPolicy: mocks.getPolicy,
  },
  workspaceServiceClientConnect: { getIamPolicy: mocks.getPolicy },
  groupServiceClientConnect: {},
  serviceAccountServiceClientConnect: {},
  workloadIdentityServiceClientConnect: {},
  userServiceClientConnect: {},
}));

import { createApprovalReadScope } from "./approvalReadScope";
import { createApprovalOverviewTool } from "./tools/approvalOverview";
import { createApprovalReviewersTool } from "./tools/approvalReviewers";

const origin = {
  workspaceName: "workspaces/a",
  userEmail: "member@example.com",
};
beforeEach(() => {
  mocks.app = {
    workspace: { name: "workspaces/a" },
    currentUser: {
      name: "users/member@example.com",
      email: "member@example.com",
      workspace: "workspaces/a",
    },
  };
  mocks.getSetting.mockReset();
  mocks.getProject.mockReset();
  mocks.getPolicy.mockReset();
});

test.each(["workspace", "member"] as const)(
  "neither approval reader issues RPCs when the %s is already different at construction",
  async (kind) => {
    if (kind === "workspace") {
      mocks.app.workspace.name = "workspaces/b";
      mocks.app.currentUser.workspace = "workspaces/b";
    } else mocks.app.currentUser.email = "other@example.com";
    const isCurrent = createApprovalReadScope(origin, () => true);
    const overview = createApprovalOverviewTool({
      projectName: "projects/collision",
      isCurrent,
    });
    const reviewers = createApprovalReviewersTool({
      projectName: "projects/collision",
      workspaceName: origin.workspaceName,
      isCurrent,
    });
    expect(JSON.parse(await overview())).toHaveProperty("error");
    expect(
      JSON.parse(await reviewers({ role: "roles/projectOwner" }))
    ).toHaveProperty("error");
    expect(mocks.getSetting).not.toHaveBeenCalled();
    expect(mocks.getProject).not.toHaveBeenCalled();
    expect(mocks.getPolicy).not.toHaveBeenCalled();
  }
);

test("requires complete live ownership as well as an unchanged execution revision", () => {
  const isCurrent = createApprovalReadScope(origin, () => true);
  expect(isCurrent()).toBe(true);
  mocks.app.currentUser.workspace = "workspaces/b";
  expect(isCurrent()).toBe(false);
  mocks.app.currentUser.workspace = "workspaces/a";
  expect(createApprovalReadScope(origin, () => false)()).toBe(false);
  expect(createApprovalReadScope(undefined, () => true)()).toBe(false);
});

test("retains immutable chat ownership after its caller changes and discards pending reads on a tenant switch", async () => {
  const expected = { ...origin };
  const isCurrent = createApprovalReadScope(expected, () => true);
  expected.workspaceName = "workspaces/b";
  expect(isCurrent()).toBe(true);
  mocks.getSetting.mockImplementationOnce(async () => {
    mocks.app.workspace.name = "workspaces/b";
    mocks.app.currentUser.workspace = "workspaces/b";
    return undefined;
  });
  expect(
    JSON.parse(await createApprovalOverviewTool({ isCurrent })())
  ).toHaveProperty("error");
});
