import { Plus } from "lucide-react";
import { type MouseEvent as ReactMouseEvent, useCallback } from "react";
import { useTranslation } from "react-i18next";
import {
  PROJECT_V1_ROUTE_DETAIL,
  useCurrentRoute,
  useNavigate,
} from "@/app/router";
import { ProjectPicker } from "@/components/ProjectPicker";
import { Button } from "@/components/ui/button";
import { useWorkspacePermission } from "@/hooks/useAppState";
import { getProjectName, projectNamePrefix } from "@/lib/resourceName";
import type { Project } from "@/types/proto-es/v1/project_service_pb";

export interface ProjectSwitchPanelProps {
  onClose: () => void;
  onRequestCreate: () => void;
  currentProjectName?: string;
  excludeDefaultProject?: boolean;
  onSelectProject?: (
    project: Project,
    event: ReactMouseEvent<HTMLElement>
  ) => void;
}

export function ProjectSwitchPanel({
  onClose,
  onRequestCreate,
  currentProjectName: currentProjectNameOverride,
  excludeDefaultProject = true,
  onSelectProject,
}: ProjectSwitchPanelProps) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const route = useCurrentRoute();
  const projectId = route.params.projectId as string | undefined;
  const currentProjectName =
    currentProjectNameOverride ??
    (projectId ? `${projectNamePrefix}${projectId}` : "");
  const allowToCreateProject = useWorkspacePermission("bb.projects.create");

  const handleProjectSelect = useCallback(
    (project: Project, event: ReactMouseEvent<HTMLElement>) => {
      if (onSelectProject) {
        onSelectProject(project, event);
        onClose();
        return;
      }

      const route = navigate.resolve({
        name: PROJECT_V1_ROUTE_DETAIL,
        params: { projectId: getProjectName(project.name) },
      });
      const openInNewTab = event.ctrlKey || event.metaKey;
      if (openInNewTab && !window.open(route.fullPath, "_blank")) return;
      if (!openInNewTab) void navigate.push(route);
      onClose();
    },
    [navigate, onClose, onSelectProject]
  );

  return (
    <div className="flex min-h-0 w-full flex-col">
      <ProjectPicker
        navigation
        currentProjectName={currentProjectName}
        excludeDefaultProject={excludeDefaultProject}
        onSelectProject={handleProjectSelect}
        toolbarActions={
          allowToCreateProject && !onSelectProject ? (
            <div className="shrink-0 border-t border-block-border p-1">
              <Button
                appearance="secondary"
                className="w-full justify-start gap-2 px-2 text-sm font-normal max-md:min-h-11"
                onClick={onRequestCreate}
              >
                <Plus aria-hidden="true" className="size-4" />
                {t("quick-action.new-project")}
              </Button>
            </div>
          ) : undefined
        }
      />
    </div>
  );
}
