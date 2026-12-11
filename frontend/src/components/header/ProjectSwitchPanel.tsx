import { ChevronLeft, Plus } from "lucide-react";
import { type MouseEvent as ReactMouseEvent, useCallback } from "react";
import { useTranslation } from "react-i18next";
import {
  PROJECT_V1_ROUTE_DETAIL,
  useCurrentRoute,
  useNavigate,
  WORKSPACE_ROUTE_LANDING,
} from "@/app/router";
import { ProjectPicker } from "@/components/ProjectPicker";
import { Button } from "@/components/ui/button";
import { Tooltip } from "@/components/ui/tooltip";
import {
  useProject,
  useRecentVisit,
  useWorkspacePermission,
} from "@/hooks/useAppState";
import {
  getProjectName,
  isValidProjectName,
  projectNamePrefix,
} from "@/lib/resourceName";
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
  const { record } = useRecentVisit();
  const navigate = useNavigate();
  const route = useCurrentRoute();
  const projectId = route.params.projectId as string | undefined;
  const currentProjectName =
    currentProjectNameOverride ??
    (projectId ? `${projectNamePrefix}${projectId}` : "");
  const currentProject = useProject(currentProjectName);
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
      record(route.fullPath);
      if (event.ctrlKey || event.metaKey) {
        window.open(route.fullPath, "_blank");
      } else {
        void navigate.push(route);
      }
      onClose();
    },
    [navigate, onClose, onSelectProject, record]
  );

  const handleGotoWorkspace = useCallback(
    (event: ReactMouseEvent<HTMLButtonElement>) => {
      const route = navigate.resolve({ name: WORKSPACE_ROUTE_LANDING });
      record(route.fullPath);
      if (event.ctrlKey || event.metaKey) {
        window.open(route.fullPath, "_blank");
      } else {
        void navigate.push({ name: WORKSPACE_ROUTE_LANDING });
      }
      onClose();
    },
    [navigate, onClose, record]
  );

  return (
    <div className="flex w-full max-h-[calc(100vh-10rem)] flex-col">
      {isValidProjectName(currentProject?.name) ? (
        <Button
          appearance="secondary"
          size="sm"
          className="mb-2 w-fit px-0 text-control-light hover:bg-transparent hover:text-control"
          onClick={handleGotoWorkspace}
        >
          <ChevronLeft size={16} className="opacity-80" />
          {t("common.back-to-workspace")}
        </Button>
      ) : null}
      <ProjectPicker
        currentProjectName={currentProjectName}
        excludeDefaultProject={excludeDefaultProject}
        onSelectProject={handleProjectSelect}
        scrollAreaClassName="-mx-3 max-h-[26rem] overflow-y-auto overflow-x-hidden"
        toolbarActions={
          allowToCreateProject ? (
            <Tooltip content={t("quick-action.new-project")}>
              <Button
                size="sm"
                appearance="outline"
                aria-label={t("quick-action.new-project")}
                onClick={onRequestCreate}
              >
                <Plus size={16} />
              </Button>
            </Tooltip>
          ) : undefined
        }
      />
    </div>
  );
}
