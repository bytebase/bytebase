import { isDefaultProject } from "@/types";
import type { Project } from "@/types/proto-es/v1/project_service_pb";

export const extractProjectResourceName = (name: string) => {
  const pattern = /(?:^|\/)projects\/([^/]+)(?:$|\/)/;
  const matches = name.match(pattern);
  return matches?.[1] ?? "";
};

export function projectV1Name(project: Project) {
  if (isDefaultProject(project.name)) {
    return "Unassigned";
  }

  return project.title;
}
