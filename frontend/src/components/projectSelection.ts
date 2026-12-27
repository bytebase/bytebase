import { loadedSelection } from "@/components/loadedSelection";
import { getProjectName } from "@/lib/resourceName";
import type { Project } from "@/types/proto-es/v1/project_service_pb";

export function projectSelection(
  projects: readonly Project[],
  selected: ReadonlySet<string>
) {
  const eligible = projects.filter(
    (project) => getProjectName(project.name) !== "default"
  );
  return loadedSelection(eligible, selected, {
    outside: "preserve",
    loadedCount: projects.length,
  });
}
