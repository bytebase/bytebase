// @vitest-environment node
import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { useAppStore } from "@/stores/app";
import { ActuatorInfoSchema } from "@/types/proto-es/v1/actuator_service_pb";
import { State } from "@/types/proto-es/v1/common_pb";
import { ProjectSchema } from "@/types/proto-es/v1/project_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import { WorkspaceSchema } from "@/types/proto-es/v1/workspace_service_pb";
import {
  getProjectReferenceInputName,
  resolveProjectReferenceInput,
} from "./projectReferenceInput";

const api = vi.hoisted(() => ({ getProject: vi.fn(), listProjects: vi.fn() }));
vi.mock("@/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/api")>()),
  projectServiceClientConnect: api,
}));

const defaults = useAppStore.getInitialState();
const context = {
  workspaceName: "workspaces/example",
  userName: "users/member@example.com",
};
const project = () =>
  create(ProjectSchema, {
    name: "projects/sample-project",
    title: "Sample Project",
    state: State.ACTIVE,
  });
const options = (text = "projects/sample-project", allowProjectId = false) => ({
  ...context,
  text,
  allowProjectId,
  isCurrent: () => true,
});

beforeEach(() => {
  useAppStore.setState(
    {
      ...defaults,
      workspace: create(WorkspaceSchema, { name: context.workspaceName }),
      workspaceResourceName: () => context.workspaceName,
      currentUser: create(UserSchema, {
        name: context.userName,
        email: "member@example.com",
        workspace: context.workspaceName,
      }),
      serverInfo: create(ActuatorInfoSchema, {
        workspace: context.workspaceName,
      }),
      hasWorkspacePermission: () => false,
    },
    true
  );
  api.getProject.mockReset().mockResolvedValue(project());
  api.listProjects.mockReset();
});
afterEach(() => useAppStore.setState(defaults, true));

test.each([
  ["projects/sample-project", false, "projects/sample-project"],
  [" projects/sample-project \n", false, "projects/sample-project"],
  ["sample-project", true, "projects/sample-project"],
  ["sample-project", false, undefined],
  ["projects/-", true, undefined],
  ["projects/sample-project/issues/1", true, undefined],
  ["projects/sample-project projects/another", false, undefined],
  ["Tell me about projects/sample-project", false, undefined],
  ["projects/" + "a".repeat(200), false, "projects/" + "a".repeat(200)],
  ["projects/" + "a".repeat(201), false, undefined],
])("parses only exact Project input %j", (text, allowProjectId, expected) => {
  expect(getProjectReferenceInputName(text, allowProjectId)).toBe(expected);
  expect(api.getProject).not.toHaveBeenCalled();
});

test.each([
  ["projects/sample-project", false],
  [" projects/sample-project \n", false],
  ["sample-project", true],
])(
  "resolves exact Project input %j without listing permission",
  async (text, allowProjectId) => {
    expect(
      await resolveProjectReferenceInput(options(text, allowProjectId))
    ).toEqual({
      kind: "project",
      name: "projects/sample-project",
      project: "projects/sample-project",
      label: "Sample Project",
    });
    expect(api.getProject).toHaveBeenCalledOnce();
    expect(api.getProject).toHaveBeenCalledWith(
      expect.objectContaining({ name: "projects/sample-project" }),
      expect.objectContaining({ contextValues: expect.anything() })
    );
    expect(api.listProjects).not.toHaveBeenCalled();
  }
);

test.each([
  ["sample-project", false],
  ["Sample Project", true],
  ["Tell me about projects/sample-project", false],
  ["projects/sample-project projects/another", false],
  ["projects/sample-project/issues/1", false],
  ["projects/-", false],
  ["-", true],
  ["projects/*", false],
  ["workspaces/example/projects/sample-project", false],
  ["", true],
  ["projects/" + "a".repeat(201), false],
])(
  "ignores unsupported or ambiguous Project input %j",
  async (text, allowProjectId) => {
    expect(
      await resolveProjectReferenceInput(options(text, allowProjectId))
    ).toBeUndefined();
    expect(api.getProject).not.toHaveBeenCalled();
  }
);

test("permits an exact Project input in the required scope", async () => {
  expect(
    await resolveProjectReferenceInput({
      ...options(),
      requiredProject: "projects/sample-project",
    })
  ).toMatchObject({ name: "projects/sample-project" });
  expect(api.getProject).toHaveBeenCalledOnce();
});

test.each([
  "projects/another",
  "projects/-",
  "sample-project",
  "projects/sample-project/issues/1",
  "",
])(
  "rejects required Project scope %j before any request",
  async (requiredProject) => {
    await expect(
      resolveProjectReferenceInput({ ...options(), requiredProject })
    ).rejects.toThrow();
    expect(api.getProject).not.toHaveBeenCalled();
  }
);

test.each([Code.PermissionDenied, Code.NotFound, Code.Unavailable])(
  "rejects an exact Project input when GetProject fails with %s",
  async (code) => {
    api.getProject.mockRejectedValueOnce(new ConnectError("Unavailable", code));
    await expect(resolveProjectReferenceInput(options())).rejects.toThrow();
    expect(api.listProjects).not.toHaveBeenCalled();
  }
);

test.each([
  { name: "projects/another", state: State.ACTIVE },
  { name: "projects/sample-project", state: State.DELETED },
  { name: "projects/sample-project", state: State.STATE_UNSPECIFIED },
])(
  "rejects an inaccessible or mismatched Project response %j",
  async (response) => {
    api.getProject.mockResolvedValueOnce(create(ProjectSchema, response));
    await expect(resolveProjectReferenceInput(options())).rejects.toThrow();
  }
);

test("uses the exact Project ID when the verified title is empty", async () => {
  api.getProject.mockResolvedValueOnce({ ...project(), title: "  " });
  expect(await resolveProjectReferenceInput(options())).toMatchObject({
    label: "sample-project",
  });
});

test.each([
  "user",
  "user Workspace",
  "Workspace",
  "server Workspace",
  "execution",
])("rejects a lookup when %s is already stale", async (reason) => {
  const input = options();
  if (reason === "user")
    useAppStore.setState({
      currentUser: {
        ...useAppStore.getState().currentUser!,
        name: "users/another@example.com",
      },
    });
  if (reason === "user Workspace")
    useAppStore.setState({
      currentUser: {
        ...useAppStore.getState().currentUser!,
        workspace: "workspaces/another",
      },
    });
  if (reason === "Workspace")
    useAppStore.setState({
      workspace: create(WorkspaceSchema, { name: "workspaces/another" }),
    });
  if (reason === "server Workspace")
    useAppStore.setState({
      serverInfo: create(ActuatorInfoSchema, {
        workspace: "workspaces/another",
      }),
    });
  if (reason === "execution") input.isCurrent = () => false;
  await expect(resolveProjectReferenceInput(input)).rejects.toThrow();
  expect(api.getProject).not.toHaveBeenCalled();
});

test.each(["user", "Workspace", "execution"])(
  "discards a verified Project if %s changes while its read is pending",
  async (reason) => {
    let finish!: (value: ReturnType<typeof project>) => void;
    let current = true;
    api.getProject.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve;
        })
    );
    const pending = resolveProjectReferenceInput({
      ...options(),
      isCurrent: () => current,
    });
    expect(api.getProject).toHaveBeenCalledOnce();
    if (reason === "user")
      useAppStore.setState({
        currentUser: {
          ...useAppStore.getState().currentUser!,
          name: "users/another@example.com",
        },
      });
    if (reason === "Workspace")
      useAppStore.setState({
        workspaceResourceName: () => "workspaces/another",
      });
    if (reason === "execution") current = false;
    finish(project());
    await expect(pending).rejects.toThrow();
  }
);
