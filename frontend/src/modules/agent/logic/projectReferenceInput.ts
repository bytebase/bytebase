import { create } from "@bufbuild/protobuf";
import { createContextValues } from "@connectrpc/connect";
import { projectServiceClientConnect } from "@/api";
import { silentContextKey } from "@/api/context-key";
import { useAppStore } from "@/stores/app";
import { State } from "@/types/proto-es/v1/common_pb";
import { GetProjectRequestSchema } from "@/types/proto-es/v1/project_service_pb";
import type { AgentResourceReference } from "./types";

export function getProjectReferenceInputName(
  text: string,
  allowProjectId = false
): string | undefined {
  const value = text.trim();
  const id = value.startsWith("projects/")
    ? value.slice("projects/".length)
    : allowProjectId
      ? value
      : undefined;
  return id && id !== "-" && /^[A-Za-z0-9_-]{1,200}$/.test(id)
    ? `projects/${id}`
    : undefined;
}

export async function resolveProjectReferenceInput(options: {
  text: string;
  allowProjectId?: boolean;
  requiredProject?: string;
  workspaceName: string;
  userName: string;
  isCurrent: () => boolean;
}): Promise<AgentResourceReference | undefined> {
  const name = getProjectReferenceInputName(
    options.text,
    options.allowProjectId
  );
  if (!name) return undefined;
  if (
    options.requiredProject !== undefined &&
    options.requiredProject !== name
  ) {
    throw new Error("The Project input does not match the required scope.");
  }
  const email = useAppStore.getState().currentUser?.email;
  const assertCurrent = () => {
    const app = useAppStore.getState();
    if (
      !options.isCurrent() ||
      !/^workspaces\/[A-Za-z0-9_-]+$/.test(options.workspaceName) ||
      !/^users\/.+$/.test(options.userName) ||
      app.workspace?.name !== options.workspaceName ||
      app.workspaceResourceName() !== options.workspaceName ||
      app.serverInfo?.workspace !== options.workspaceName ||
      app.currentUser?.name !== options.userName ||
      app.currentUser?.workspace !== options.workspaceName ||
      !email ||
      app.currentUser.email !== email
    ) {
      throw new Error("The Project input is no longer current.");
    }
  };
  assertCurrent();
  const project = await projectServiceClientConnect.getProject(
    create(GetProjectRequestSchema, { name }),
    { contextValues: createContextValues().set(silentContextKey, true) }
  );
  assertCurrent();
  if (project.name !== name || project.state !== State.ACTIVE) {
    throw new Error("The Project input could not be verified.");
  }
  return {
    kind: "project",
    name,
    project: name,
    label: project.title.trim() || name.slice("projects/".length),
  };
}
