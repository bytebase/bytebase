import {
  ArrowLeft,
  Building2,
  Check,
  ChevronDown,
  ChevronRight,
  ChevronsUpDown,
  LayoutGrid,
} from "lucide-react";
import {
  type ComponentProps,
  createContext,
  type MouseEvent as ReactMouseEvent,
  type ReactNode,
  type Ref,
  useContext,
  useEffect,
  useLayoutEffect,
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
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { IconButton } from "@/components/ui/icon-button";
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

function CurrentPlan() {
  const { t } = useTranslation();
  const { subscription, isSaaSMode } = useSubscription();
  const plan = subscription?.plan ?? PlanType.PLAN_TYPE_UNSPECIFIED;
  const label = planTitleKey(plan, isSaaSMode);
  return label ? (
    <Badge variant={planVariant(plan)} className="shrink-0 whitespace-nowrap">
      {t(label)}
    </Badge>
  ) : null;
}

function WorkspaceSummary({
  switchRef,
  onSwitch,
}: {
  switchRef: Ref<HTMLButtonElement>;
  onSwitch?: () => void;
}) {
  const { t } = useTranslation();
  const workspace = useWorkspace();
  const row =
    "flex min-h-11 w-full shrink-0 items-center gap-2 border-b border-block-border px-3.5 py-2 text-left text-sm";
  const content = (
    <>
      <Building2
        aria-hidden="true"
        className="size-4 shrink-0 text-control-light"
      />
      <span
        className="min-w-0 line-clamp-2 whitespace-normal wrap-anywhere font-medium text-main"
        title={workspace?.title}
      >
        {workspace?.title}
      </span>
      <CurrentPlan />
    </>
  );
  if (!onSwitch) return <div className={row}>{content}</div>;
  return (
    <Button
      ref={switchRef}
      type="button"
      appearance="secondary"
      className={cn(
        row,
        "h-auto justify-start rounded-none hover:bg-link-hover focus-visible:-outline-offset-2"
      )}
      aria-label={t("common.switch-workspace")}
      aria-description={workspace?.title}
      onClick={onSwitch}
    >
      {content}
      <span className="ml-auto flex shrink-0 items-center gap-1 text-compact font-medium text-accent">
        {t("project.picker.switch")}
        <ChevronRight aria-hidden="true" className="size-4" />
      </span>
    </Button>
  );
}

function WorkspaceChoices({
  onBack,
  onSelect,
}: {
  onBack: () => void;
  onSelect: NonNullable<HeaderBreadcrumbProps["onSelectWorkspace"]>;
}) {
  const { t } = useTranslation();
  const workspace = useWorkspace();
  const list = useWorkspaceList();
  const back = useRef<HTMLButtonElement>(null);
  useLayoutEffect(() => {
    back.current?.focus();
  }, []);
  return (
    <>
      <div className="flex shrink-0 items-center gap-1 border-b border-block-border p-1">
        <IconButton
          ref={back}
          icon={ArrowLeft}
          aria-label={t("common.back")}
          className="max-md:min-h-11 max-md:min-w-11"
          onClick={onBack}
        />
        <span className="font-semibold text-main">
          {t("common.switch-workspace")}
        </span>
      </div>
      <div className="min-h-0 overflow-y-auto overscroll-contain p-1">
        {list.map((ws) => {
          const id = ws.name.startsWith(workspaceNamePrefix)
            ? ws.name.slice(workspaceNamePrefix.length)
            : ws.name;
          const current = ws.name === workspace?.name;
          return (
            <Button
              key={ws.name}
              type="button"
              appearance="secondary"
              className={cn(
                "h-auto w-full justify-start gap-2 rounded-xs px-2.5 py-2 text-left",
                current
                  ? "bg-control-bg text-accent"
                  : "text-control hover:bg-link-hover"
              )}
              aria-current={current || undefined}
              onClick={(event) =>
                current ? onBack() : onSelect(ws.name, event)
              }
            >
              <Building2 aria-hidden="true" className="size-4 shrink-0" />
              <span className="min-w-0 flex-1">
                <span className="block whitespace-normal wrap-anywhere font-medium">
                  {ws.title || id}
                </span>
                <span
                  className="block truncate font-mono text-xs font-normal text-control-light"
                  title={id}
                >
                  {id}
                </span>
              </span>
              {current && (
                <>
                  <CurrentPlan />
                  <Check aria-hidden="true" className="size-4 shrink-0" />
                </>
              )}
            </Button>
          );
        })}
      </div>
    </>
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
  const contextLabel = projectName ? workspace?.title : t("common.workspace");
  const [createOpen, setCreateOpen] = useState(false);
  const workspaces = useWorkspaceList();
  const [panel, setPanel] = useState<"projects" | "workspaces" | null>(null);
  const visible = useContext(SidebarVisibilityContext);
  const dashboard = useContext(DashboardSwitchContext);
  const popup = useRef<HTMLDivElement>(null);
  const switchButton = useRef<HTMLButtonElement>(null);
  const returning = useRef(false);
  const close = () => setPanel(null);
  const back = () => {
    returning.current = true;
    setPanel("projects");
  };
  useLayoutEffect(() => {
    if (panel === "projects" && returning.current)
      switchButton.current?.focus();
    returning.current = false;
  }, [panel]);
  useEffect(() => {
    setPanel(null);
  }, [route.fullPath, visible]);

  return (
    <>
      <Popover
        open={panel !== null}
        onOpenChange={(open, details) => {
          if (
            !open &&
            panel === "workspaces" &&
            details.reason === "escape-key"
          ) {
            details.cancel();
            back();
            return;
          }
          setPanel(open ? "projects" : null);
        }}
      >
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
            {!inline && (
              <span
                className="block truncate text-xs text-control-light"
                title={contextLabel}
              >
                {contextLabel}
              </span>
            )}
            <span
              title={title}
              className={cn(
                "block text-sm leading-5 text-main font-medium",
                inline ? "whitespace-normal wrap-anywhere" : "truncate"
              )}
            >
              {title}
            </span>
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
          ref={popup}
          initialFocus={() => popup.current?.querySelector("input") ?? true}
          align="start"
          collisionAvoidance={{ side: "shift", align: "shift" }}
          aria-label={
            panel === "workspaces"
              ? t("common.switch-workspace")
              : t("project.select")
          }
          className="flex max-h-[calc(100dvh-1rem)] w-96 max-w-[calc(100vw-2rem)] flex-col overflow-y-auto p-0"
        >
          {/* Keep the project search and scroll position intact while switching workspaces. */}
          <div
            className={
              panel === "workspaces" ? "hidden" : "flex min-h-0 flex-col"
            }
          >
            <WorkspaceSummary
              switchRef={switchButton}
              onSwitch={
                workspaces.length > 1 ? () => setPanel("workspaces") : undefined
              }
            />
            <ProjectSwitchPanel
              currentProjectName={projectName}
              excludeDefaultProject={projectSwitchExcludeDefaultProject}
              onSelectProject={onSelectProject}
              onClose={close}
              onRequestCreate={() => {
                close();
                if (dashboard) dashboard.requestCreate();
                else setCreateOpen(true);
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
          </div>
          {panel === "workspaces" && (
            <WorkspaceChoices
              onBack={back}
              onSelect={(name, event) => {
                if (onBeforeSwitchWorkspace && !onBeforeSwitchWorkspace())
                  return;
                close();
                if (onSelectWorkspace) onSelectWorkspace(name, event);
                else dashboard?.requestSwitch(name);
              }}
            />
          )}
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
