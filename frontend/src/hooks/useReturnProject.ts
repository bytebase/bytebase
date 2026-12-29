import { useEffect, useMemo, useRef, useState } from "react";
import { readRecentNames } from "@/lib/recentProjects";
import { getProjectName, projectNamePrefix } from "@/lib/resourceName";
import { useAppStore } from "@/stores/app";
import { State } from "@/types/proto-es/v1/common_pb";
import { workspaceCacheScope } from "@/utils/storage-keys";

// Keep this tab's navigation context separate from workspace-wide route permissions and filters.
export function useReturnProject(projectId?: string) {
  const scope = useAppStore((s) =>
    workspaceCacheScope(
      s.isSaaSMode(),
      s.currentUser?.workspace || s.serverInfo?.workspace || ""
    )
  );
  const email = useAppStore((s) => s.currentUser?.email ?? "");
  const excluded = useAppStore((s) => s.serverInfo?.defaultProject ?? "");
  const previous = useRef<{
    scope: string;
    email: string;
    name: string;
  } | null>(null);
  const recent = useMemo(
    () => readRecentNames(scope, email, excluded),
    [scope, email, excluded]
  );
  const [checked, setChecked] = useState<string[]>([]);
  const last = previous.current;
  const candidates =
    last?.scope === scope && last.email === email
      ? [last.name, ...recent]
      : recent;
  const key = (name: string) => JSON.stringify([scope, email, name]);
  const name = useAppStore((s) =>
    projectId
      ? projectNamePrefix + projectId
      : (candidates.find((candidate) => {
          const project = s.projectsByName[candidate];
          return (
            candidate !== excluded &&
            (project
              ? project.state === State.ACTIVE && project.name === candidate
              : !checked.includes(key(candidate)))
          );
        }) ?? "")
  );
  const project = useAppStore((s) =>
    name ? s.projectsByName[name] : undefined
  );
  const active =
    project?.state === State.ACTIVE &&
    project.name === name &&
    name !== excluded;
  const lookup = !projectId && name && !project ? key(name) : undefined;
  useEffect(() => {
    if (active) previous.current = { scope, email, name };
    if (!lookup) return;
    let stale = false;
    const done = () => {
      if (!stale) setChecked((keys) => [...keys, lookup]);
    };
    void useAppStore
      .getState()
      .getOrFetchProjectByName(name, true)
      .then(done, done);
    return () => {
      stale = true;
    };
  }, [active, email, name, lookup, scope]);
  return {
    projectId: active ? getProjectName(name) : undefined,
    pending: !!lookup,
  };
}
