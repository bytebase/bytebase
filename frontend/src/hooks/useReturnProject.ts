import { useCallback, useEffect, useState } from "react";
import { fetchRecentProjects, readRecentNames } from "@/lib/recentProjects";
import { getProjectName } from "@/lib/resourceName";
import { useAppStore } from "@/stores/app";
import { State } from "@/types/proto-es/v1/common_pb";
import { workspaceCacheScope } from "@/utils/storage-keys";

type ReturnTarget = {
  key: string;
  projectId?: string;
  projectTitle?: string;
};

export function useReturnProject(projectId?: string, resume = false) {
  const scope = useAppStore((s) =>
    workspaceCacheScope(
      s.isSaaSMode(),
      s.currentUser?.workspace || s.serverInfo?.workspace || ""
    )
  );
  const email = useAppStore((s) => s.currentUser?.email ?? "");
  const excluded = useAppStore((s) => s.serverInfo?.defaultProject ?? "");
  const actor = JSON.stringify([scope, email, excluded]);
  const [origin, setOrigin] = useState<{ actor: string; name: string }>();
  const onProjectVisit = useCallback(
    (name: string) => {
      setOrigin(name === excluded ? undefined : { actor, name });
    },
    [actor, excluded]
  );

  // Only an explicit workspace resume may substitute a saved project for this tab's origin.
  const from = origin?.actor === actor ? origin.name : undefined;
  const key =
    !projectId && email && (resume || from)
      ? JSON.stringify([actor, from, resume])
      : undefined;
  const [target, setTarget] = useState<ReturnTarget>();
  useEffect(() => {
    setTarget(undefined);
    if (!key) return;
    const recent = resume ? readRecentNames(scope, email, excluded) : [];
    const names = from ? [...new Set([from, ...recent])] : recent;
    if (!names.length) {
      setTarget({ key });
      return;
    }
    const controller = new AbortController();
    // Cached metadata may outlive a grant. Check the server before offering a return link.
    void fetchRecentProjects(names, controller.signal).then(
      (projects) => {
        if (controller.signal.aborted) return;
        const active = projects.filter((p) => p.state === State.ACTIVE);
        const project = names
          .map((name) => active.find((p) => p.name === name))
          .find(Boolean);
        setTarget({
          key,
          projectId: project ? getProjectName(project.name) : undefined,
          projectTitle: project?.title || undefined,
        });
      },
      () => {
        if (!controller.signal.aborted) setTarget({ key });
      }
    );
    return () => controller.abort();
  }, [key, from, scope, email, excluded, resume]);

  const current = key && target?.key === key ? target : undefined;
  return {
    projectId: current?.projectId,
    projectTitle: current?.projectTitle,
    pending: !!key && !current,
    onProjectVisit,
  };
}
