import { getProjectName } from "@/lib/resourceName";
import type { Project } from "@/types/proto-es/v1/project_service_pb";

export function projectSelection(
  projects: readonly Project[],
  selected: ReadonlySet<string>
) {
  const eligible = projects.filter(
    (project) => getProjectName(project.name) !== "default"
  );
  const count = eligible.filter((project) => selected.has(project.name)).length;
  const checked =
    count === 0
      ? false
      : count === eligible.length
        ? true
        : ("indeterminate" as const);
  return {
    checked,
    disabled: eligible.length === 0,
    toggle() {
      const next = new Set(selected);
      for (const { name } of eligible) {
        if (checked === true) next.delete(name);
        else next.add(name);
      }
      return next;
    },
  };
}
