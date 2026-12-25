import {
  Building2,
  Check,
  ChevronDown,
  ChevronsUpDown,
  LayoutGrid,
} from "lucide-react";
import {
  type ComponentProps,
  createContext,
  type MouseEvent as ReactMouseEvent,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { useLocation, useNavigate as useRouterNavigate } from "react-router";
import { v4 as uuidv4 } from "uuid";
import { SidebarVisibilityContext } from "@/app/dashboard-shell";
import {
  useCurrentRoute,
  useNavigate,
  WORKSPACE_ROUTE_LANDING,
} from "@/app/router";
import { PROJECT_V1_ROUTE_DASHBOARD } from "@/app/router/handles";
import { RouterLink } from "@/components/RouterLink";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import {
  useProject,
  useSubscription,
  useSwitchWorkspace,
  useWorkspace,
  useWorkspaceList,
} from "@/hooks/useAppState";
import { projectNamePrefix, workspaceNamePrefix } from "@/lib/resourceName";
import { cn } from "@/lib/utils";
import { planTitleKey } from "@/types/plan";
import { PlanType } from "@/types/proto-es/v1/subscription_service_pb";
import { ProjectCreateDialog } from "./ProjectCreateDialog";
import {
  ProjectSwitchPanel,
  type ProjectSwitchPanelProps,
} from "./ProjectSwitchPanel";

export type HeaderBreadcrumbProps = {
  inline?: boolean;
  projectId?: string;
  onProjectCreated?: ComponentProps<typeof ProjectCreateDialog>["onCreated"];
  currentProjectName?: string;
  projectSwitchExcludeDefaultProject?: boolean;
  onBeforeSwitchWorkspace?: () => boolean;
  onSelectWorkspace?: (
    workspaceName: string,
    event: ReactMouseEvent<HTMLElement>
  ) => void;
  onSelectProject?: NonNullable<ProjectSwitchPanelProps["onSelectProject"]>;
};

function planVariant(
  plan: PlanType
): "default" | "secondary" | "success" | "warning" {
  switch (plan) {
    case PlanType.TEAM:
      return "default";
    case PlanType.ENTERPRISE:
      return "secondary";
    default:
      return "success";
  }
}

function WorkspaceSegment({
  onBeforeSwitchWorkspace,
  onSelectWorkspace,
  onClose,
}: Pick<
  HeaderBreadcrumbProps,
  "onBeforeSwitchWorkspace" | "onSelectWorkspace"
> & { onClose: () => void }) {
  const { t } = useTranslation();
  const workspace = useWorkspace();
  const workspaceList = useWorkspaceList();
  const currentWorkspaceName = workspace?.name ?? "";
  const { subscription, isSaaSMode } = useSubscription();
  const currentPlan = subscription?.plan ?? PlanType.PLAN_TYPE_UNSPECIFIED;
  const labelKey = planTitleKey(currentPlan, isSaaSMode);
  const label = labelKey && t(labelKey);
  const hasMultiple = workspaceList.length > 1;
  const dashboard = useContext(DashboardSwitchContext);
  const [open, setOpen] = useState(false);
  const sidebarVisible = useContext(SidebarVisibilityContext);

  useEffect(() => {
    if (!sidebarVisible) setOpen(false);
  }, [sidebarVisible]);

  const onSwitch = useCallback(
    (workspaceName: string, event: ReactMouseEvent<HTMLElement>) => {
      if (workspaceName === currentWorkspaceName) return;
      if (onBeforeSwitchWorkspace && !onBeforeSwitchWorkspace()) return;
      setOpen(false);
      onClose();
      if (onSelectWorkspace) {
        onSelectWorkspace(workspaceName, event);
        return;
      }
      dashboard?.requestSwitch(workspaceName);
    },
    [
      currentWorkspaceName,
      onBeforeSwitchWorkspace,
      onSelectWorkspace,
      onClose,
      dashboard,
    ]
  );

  const summary = (
    <>
      <Building2
        aria-hidden="true"
        className="size-4 shrink-0 text-control-light"
      />
      <span className="min-w-0 truncate font-medium" title={workspace?.title}>
        {workspace?.title}
      </span>
      {label && (
        <Badge
          variant={planVariant(currentPlan)}
          className="shrink-0 whitespace-nowrap"
        >
          {label}
        </Badge>
      )}
    </>
  );
  const row =
    "flex w-full min-w-0 items-center gap-2 rounded-xs px-2 py-1.5 text-sm max-md:min-h-11";
  if (!hasMultiple) return <div className={row}>{summary}</div>;
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        aria-label={t("common.switch-workspace")}
        aria-description={workspace?.title}
        className={cn(row, "cursor-pointer hover:bg-link-hover")}
      >
        {summary}
        <ChevronDown aria-hidden="true" className="ml-auto size-4 shrink-0" />
      </PopoverTrigger>
      <PopoverContent
        align="start"
        sideOffset={6}
        className="min-w-56 max-w-[calc(100vw-2rem)] overflow-y-auto p-1!"
      >
        {workspaceList.map((ws) => {
          const workspaceId = ws.name.startsWith(workspaceNamePrefix)
            ? ws.name.slice(workspaceNamePrefix.length)
            : ws.name;
          return (
            <Button
              key={ws.name}
              type="button"
              appearance="secondary"
              className={cn(
                "h-auto max-md:min-h-11 w-full flex items-center justify-between rounded-xs px-3 py-1.5 text-sm gap-x-2",
                ws.name === currentWorkspaceName
                  ? "bg-control-bg font-medium text-accent"
                  : "text-control hover:bg-control-bg"
              )}
              onClick={(event) => onSwitch(ws.name, event)}
            >
              <span className="flex flex-col items-start min-w-0">
                <span className="truncate w-full text-left">{ws.title}</span>
                <span
                  className="truncate w-full text-left text-xs font-normal text-control-light"
                  title={workspaceId}
                >
                  {workspaceId}
                </span>
              </span>
              {ws.name === currentWorkspaceName && (
                <Check className="size-4 shrink-0" />
              )}
            </Button>
          );
        })}
      </PopoverContent>
    </Popover>
  );
}

export function HeaderBreadcrumb({
  inline = false,
  projectId: override,
  currentProjectName,
  projectSwitchExcludeDefaultProject,
  onSelectProject,
  onSelectWorkspace,
  onBeforeSwitchWorkspace,
  onProjectCreated,
}: HeaderBreadcrumbProps) {
  const { t } = useTranslation();
  const route = useCurrentRoute();
  const projectId = override ?? (route.params.projectId as string | undefined);
  const workspace = useWorkspace();
  const projectName =
    currentProjectName ?? (projectId ? projectNamePrefix + projectId : "");
  const project = useProject(projectName);
  const title = projectName ? project?.title || projectId : workspace?.title;
  const [createOpen, setCreateOpen] = useState(false);
  const allProjects = t("common.all-projects");
  const allClass = cn(
    "flex w-full items-center gap-2 rounded-xs px-2 py-1.5 text-sm text-control hover:bg-link-hover max-md:min-h-11",
    !projectName && "bg-link-hover font-medium text-main"
  );
  const allLabel = (
    <>
      <LayoutGrid aria-hidden="true" className="size-4 shrink-0" />
      {allProjects}
      {!projectName && (
        <Check aria-hidden="true" className="ml-auto size-4 text-accent" />
      )}
    </>
  );
  const [open, setOpen] = useState(false);
  const visible = useContext(SidebarVisibilityContext);
  const dashboard = useContext(DashboardSwitchContext);
  useEffect(() => {
    setOpen(false);
  }, [route.fullPath]);
  useEffect(() => {
    if (!visible) setOpen(false);
  }, [visible]);
  return (
    <>
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger
          aria-label={t("project.select")}
          aria-description={
            projectId ? [title, workspace?.title].join(", ") : title
          }
          className={cn(
            "flex min-w-0 items-center gap-1 rounded-xs text-left cursor-pointer hover:bg-link-hover focus-visible:outline-indicator",
            inline
              ? "max-w-full py-1 max-md:min-h-11 max-md:min-w-11"
              : cn(
                  "border border-control-border bg-background px-2",
                  onSelectWorkspace
                    ? "h-11 w-48 max-w-full"
                    : "w-full shrink-0 py-1.5"
                )
          )}
        >
          <span className="min-w-0 flex-1">
            <span
              title={title}
              className={cn(
                "block text-sm leading-5 text-main font-medium",
                inline ? "whitespace-normal wrap-anywhere" : "truncate"
              )}
            >
              {title}
            </span>
            {!inline && (
              <span
                className="block truncate text-xs text-control-light"
                title={workspace?.title}
              >
                {projectId ? workspace?.title : t("common.all-projects")}
              </span>
            )}
          </span>
          {inline ? (
            <ChevronDown
              className="size-4 shrink-0 text-control-light"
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
          align="start"
          collisionAvoidance={{ side: "shift", align: "shift" }}
          className="flex max-h-[calc(100dvh-1rem)] w-96 max-w-[calc(100vw-2rem)] flex-col overflow-y-auto"
        >
          <div className="mb-2 flex shrink-0 flex-col gap-1">
            <WorkspaceSegment
              onClose={() => setOpen(false)}
              onBeforeSwitchWorkspace={onBeforeSwitchWorkspace}
              onSelectWorkspace={onSelectWorkspace}
            />
            {onSelectWorkspace ? (
              <Button
                appearance="secondary"
                className={cn(allClass, "h-auto justify-start")}
                aria-current={!projectName || undefined}
                onClick={(event) => {
                  if (workspace?.name) {
                    onSelectWorkspace(workspace.name, event);
                    setOpen(false);
                  }
                }}
              >
                {allLabel}
              </Button>
            ) : (
              <RouterLink
                to={{ name: PROJECT_V1_ROUTE_DASHBOARD }}
                className={allClass}
                aria-current={!projectName || undefined}
                onClick={() => setOpen(false)}
              >
                {allLabel}
              </RouterLink>
            )}
          </div>
          <ProjectSwitchPanel
            currentProjectName={projectName}
            excludeDefaultProject={projectSwitchExcludeDefaultProject}
            onSelectProject={onSelectProject}
            onClose={() => setOpen(false)}
            onRequestCreate={() => {
              setOpen(false);
              if (dashboard) dashboard.requestCreate();
              else setCreateOpen(true);
            }}
          />
        </PopoverContent>
      </Popover>
      {!dashboard && (
        <ProjectCreateDialog
          open={createOpen}
          onCreated={onProjectCreated}
          onClose={() => setCreateOpen(false)}
        />
      )}
    </>
  );
}

const DashboardSwitchContext = createContext<{
  requestSwitch: (workspace: string) => void;
  requestCreate: () => void;
} | null>(null);

export function DashboardSwitchProvider({ children }: { children: ReactNode }) {
  // The inline switcher unmounts when the desktop sidebar becomes visible.
  const [createOpen, setCreateOpen] = useState(false);
  const location = useLocation();
  const navigate = useRouterNavigate();
  const { resolve } = useNavigate();
  const switchWorkspace = useSwitchWorkspace();
  const landingPath = resolve({ name: WORKSPACE_ROUTE_LANDING }).fullPath;
  const pending = useRef<{ workspace: string; token: string } | null>(null);
  useEffect(() => {
    const request = pending.current;
    pending.current = null;
    if (request && location.state?.workspaceSwitch === request.token)
      void switchWorkspace(request.workspace, landingPath);
  }, [location, switchWorkspace, landingPath]);

  // Wait for the router to leave the edited page before changing the server session.
  function requestSwitch(workspace: string) {
    const token = uuidv4();
    pending.current = { workspace, token };
    void navigate(landingPath, {
      state: { workspaceSwitch: token },
    });
  }
  return (
    <DashboardSwitchContext.Provider
      value={{ requestSwitch, requestCreate: () => setCreateOpen(true) }}
    >
      {children}
      <ProjectCreateDialog
        open={createOpen}
        onClose={() => setCreateOpen(false)}
      />
    </DashboardSwitchContext.Provider>
  );
}
