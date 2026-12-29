import {
  Check,
  ChevronDown,
  ChevronsUpDown,
  GalleryHorizontalEnd,
  LayoutGrid,
} from "lucide-react";
import {
  type MouseEvent as ReactMouseEvent,
  type ReactNode,
  useContext,
  useEffect,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import {
  DashboardSwitchContext,
  SidebarVisibilityContext,
} from "@/app/dashboard-shell";
import {
  runBeforeEachGuards,
  useCurrentRoute,
  useNavigate,
  WORKSPACE_ROUTE_LANDING,
} from "@/app/router";
import { Button } from "@/components/ui/button";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import { useProject, useWorkspace } from "@/hooks/useAppState";
import { projectNamePrefix } from "@/lib/resourceName";
import { cn } from "@/lib/utils";
import { ProjectCreateDialog } from "./ProjectCreateDialog";
import {
  ProjectSwitchPanel,
  type ProjectSwitchPanelProps,
} from "./ProjectSwitchPanel";
import { useWorkspaceSwitch } from "./useWorkspaceSwitch";

export type HeaderBreadcrumbProps = {
  inline?: boolean;
  projectId?: string;
  currentProjectName?: string;
  projectSwitchExcludeDefaultProject?: boolean;
  onSelectWorkspace?: (
    workspaceName: string,
    event: ReactMouseEvent<HTMLElement>
  ) => void;
  onSelectProject?: NonNullable<ProjectSwitchPanelProps["onSelectProject"]>;
};

export function HeaderBreadcrumb({
  inline = false,
  projectId: override,
  currentProjectName,
  projectSwitchExcludeDefaultProject,
  onSelectProject,
  onSelectWorkspace,
}: HeaderBreadcrumbProps) {
  const { t } = useTranslation();
  const route = useCurrentRoute();
  const projectId = override ?? (route.params.projectId as string | undefined);
  const workspace = useWorkspace();
  const projectName =
    currentProjectName ?? (projectId ? projectNamePrefix + projectId : "");
  const project = useProject(projectName);
  const workspaceTrigger = !projectName && !onSelectWorkspace;
  const title = projectName
    ? project?.title || projectId || projectName
    : t("project.select");
  const [open, setOpen] = useState(false);
  const visible = useContext(SidebarVisibilityContext);
  const dashboard = useContext(DashboardSwitchContext);
  const popup = useRef<HTMLDivElement>(null);
  const close = () => setOpen(false);
  useEffect(() => {
    setOpen(false);
  }, [route.fullPath, visible]);

  return (
    <>
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger
          aria-label={t("project.select")}
          aria-description={projectName ? title : undefined}
          className={cn(
            "flex min-w-0 items-center gap-1 rounded-xs text-left cursor-pointer hover:bg-link-hover focus-visible:outline-indicator max-md:min-h-11 max-md:min-w-11",
            inline ? "max-w-full py-1" : "h-[34px] shrink-0 px-2",
            workspaceTrigger && "gap-2 text-control",
            !inline &&
              !workspaceTrigger &&
              "border border-control-border bg-background",
            workspaceTrigger && open && "bg-link-hover",
            !inline &&
              (onSelectWorkspace ? "w-48 max-w-full shrink" : "w-full"),
            open && "border-accent text-accent"
          )}
        >
          {workspaceTrigger && (
            <GalleryHorizontalEnd
              aria-hidden="true"
              className="size-4 shrink-0"
            />
          )}
          <span
            title={title}
            className="min-w-0 flex-1 truncate text-sm leading-5 font-medium"
          >
            {title}
          </span>
          {inline || workspaceTrigger ? (
            <ChevronDown
              className={cn(
                "size-4 shrink-0",
                workspaceTrigger && open ? "rotate-180" : "text-control-light"
              )}
              aria-hidden="true"
            />
          ) : (
            <ChevronsUpDown
              aria-hidden="true"
              className="size-4 shrink-0 text-control-light"
            />
          )}
        </PopoverTrigger>
        <PopoverContent
          ref={popup}
          initialFocus={() => popup.current?.querySelector("input") ?? true}
          align="start"
          collisionAvoidance={{ side: "shift", align: "shift" }}
          aria-label={t("project.select")}
          className="flex max-h-[calc(100dvh-1rem)] w-[17rem] max-w-[calc(100vw-2rem)] flex-col overflow-y-auto p-0"
        >
          <ProjectSwitchPanel
            currentProjectName={projectName}
            excludeDefaultProject={projectSwitchExcludeDefaultProject}
            onSelectProject={onSelectProject}
            onClose={close}
            onRequestCreate={() => {
              close();
              dashboard?.requestCreate();
            }}
          />
          {onSelectWorkspace && (
            <div className="shrink-0 border-t border-block-border p-1">
              <Button
                appearance="secondary"
                className="h-auto w-full justify-start gap-2 rounded-xs px-2.5 py-2 text-sm font-medium text-main hover:bg-link-hover max-md:min-h-11"
                aria-current={!projectName || undefined}
                onClick={(event) => {
                  if (workspace?.name) {
                    onSelectWorkspace(workspace.name, event);
                    close();
                  }
                }}
              >
                <LayoutGrid
                  aria-hidden="true"
                  className="size-4 shrink-0 text-control-light"
                />
                {t("project.picker.editor-home")}
                {!projectName && (
                  <Check
                    aria-hidden="true"
                    className="ml-auto size-4 shrink-0 text-accent"
                  />
                )}
              </Button>
            </div>
          )}
        </PopoverContent>
      </Popover>
    </>
  );
}

export function DashboardSwitchProvider({ children }: { children: ReactNode }) {
  // The inline switcher unmounts when the desktop sidebar becomes visible.
  const [createOpen, setCreateOpen] = useState(false);
  const current = useCurrentRoute();
  const { resolve } = useNavigate();
  const { start, dialog } = useWorkspaceSwitch();
  const [leaving, setLeaving] = useState(false);
  // Unmount the confirmed form before reloading, so beforeunload doesn't ask twice.
  useEffect(() => {
    if (leaving) window.location.href = "/choose-project?resume=1";
  }, [leaving]);

  function requestSwitch(workspace: string) {
    const proceed = () => start(workspace, () => setLeaving(true));
    const target = {
      ...current,
      name: WORKSPACE_ROUTE_LANDING,
      fullPath: resolve({ name: WORKSPACE_ROUTE_LANDING }).fullPath,
      params: {},
      query: {},
      hash: "",
      requiredPermissions: [],
    };
    if (!runBeforeEachGuards(target, current, { onWorkspaceLeave: proceed }))
      proceed();
  }
  if (leaving) return null;
  return (
    <DashboardSwitchContext.Provider
      value={{ requestSwitch, requestCreate: () => setCreateOpen(true) }}
    >
      {children}
      {dialog}
      <ProjectCreateDialog
        open={createOpen}
        onClose={() => setCreateOpen(false)}
      />
    </DashboardSwitchContext.Provider>
  );
}
