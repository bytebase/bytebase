import { create } from "@bufbuild/protobuf";
import { Archive, Check, EllipsisVertical, Plus, Trash2 } from "lucide-react";
import {
  type ReactNode,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { useShallow } from "zustand/react/shallow";
import { projectServiceClientConnect } from "@/api";
import { router } from "@/app/router";
import { PROJECT_V1_ROUTE_DETAIL } from "@/app/router/handles";
import {
  markListScrollRestorationEntry,
  useListScrollRestorationLoadMore,
} from "@/app/router/NavigationScrollRestoration";
import {
  AdvancedSearch,
  getValueFromScopes,
  type ScopeOption,
} from "@/components/AdvancedSearch";
import { ProjectCreateDialog } from "@/components/header/ProjectCreateDialog";
import { ListEmpty, ListResults } from "@/components/ListFeedback";
import { PermissionGuard } from "@/components/PermissionGuard";
import { ProjectTable } from "@/components/ProjectTable";
import { projectSelection } from "@/components/projectSelection";
import {
  type SelectionAction,
  SelectionActionBar,
} from "@/components/SelectionActionBar";
import { Alert } from "@/components/ui/alert";
import {
  AlertDialog,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { ConfirmationPopover } from "@/components/ui/confirmation-popover";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { IconButton } from "@/components/ui/icon-button";
import { Tooltip } from "@/components/ui/tooltip";
import {
  WorkspacePageContent,
  WorkspacePageFooter,
  WorkspacePageLayout,
  WorkspacePageToolbar,
} from "@/components/WorkspacePageLayout";
import {
  PagedTableFooter,
  type PageRequest,
  usePagedData,
} from "@/hooks/usePagedData";
import { useResourceListQuery } from "@/hooks/useResourceListQuery";
import { createAdvancedSearchParser } from "@/hooks/useURLSearchParam";
import {
  CREATE_PROJECT_PRODUCT_INTRO,
  useProductIntro,
} from "@/lib/productIntro";
import {
  getResourceStateFilter,
  reconcileResourceState,
} from "@/lib/resourceStateFilter";
import { cn } from "@/lib/utils";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import { getProjectName } from "@/stores/modules/v1/common";
import { isDefaultProject } from "@/types";
import { State } from "@/types/proto-es/v1/common_pb";
import {
  GetProjectRequestSchema,
  type Project,
} from "@/types/proto-es/v1/project_service_pb";
import {
  extractProjectResourceName,
  hasProjectPermissionV2,
  hasWorkspacePermissionV2,
} from "@/utils";
import { getErrorDetail } from "@/utils/connect";

const parseProjectSearch = createAdvancedSearchParser(["state", "label"]);

function projectHomeRoute(project: Project) {
  return {
    name: PROJECT_V1_ROUTE_DETAIL,
    params: { projectId: getProjectName(project.name) },
  };
}

const isPurgeableProject = (project: Project) =>
  project.state === State.DELETED && !isDefaultProject(project.name);

function getBatchTargets(names: Iterable<string>, requiredState: State) {
  const store = useAppStore.getState();
  const projects: Project[] = [];
  for (const name of names) {
    const project = store.getProjectByName(name);
    if (
      project?.name !== name ||
      project.state !== requiredState ||
      isDefaultProject(name)
    )
      return;
    projects.push(project);
  }
  return projects.length ? projects : undefined;
}

// ============================================================
// ConfirmDialog
// ============================================================

function ConfirmDialog({
  open,
  variant,
  title,
  description,
  okText,
  failureTitle,
  onOk,
  onCancel,
  children,
}: {
  open: boolean;
  variant: "warning" | "error";
  title: string;
  description: ReactNode;
  okText: string;
  failureTitle: string;
  onOk: () => Promise<void | boolean>;
  onCancel: () => void;
  children?: React.ReactNode;
}) {
  const { t } = useTranslation();
  const pendingRef = useRef(false);
  const [pending, setPending] = useState(false);
  const [failure, setFailure] = useState<{ title?: string; message: string }>();
  useEffect(() => {
    if (open) setFailure(undefined);
  }, [open]);

  if (!open) return null;

  const Root = variant === "error" ? AlertDialog : Dialog;
  const Content = variant === "error" ? AlertDialogContent : DialogContent;
  const Title = variant === "error" ? AlertDialogTitle : DialogTitle;
  const Description =
    variant === "error" ? AlertDialogDescription : DialogDescription;
  const confirm = async () => {
    if (pendingRef.current) return;
    pendingRef.current = true;
    setPending(true);
    setFailure(undefined);
    try {
      if ((await onOk()) === false) setFailure({ message: t("common.failed") });
    } catch (error) {
      const detail = getErrorDetail(error);
      setFailure(
        detail
          ? { title: failureTitle, message: detail }
          : { message: failureTitle }
      );
    } finally {
      pendingRef.current = false;
      setPending(false);
    }
  };

  return (
    <Root
      open
      onOpenChange={(nextOpen) =>
        !nextOpen && !pendingRef.current && onCancel()
      }
    >
      <Content className="max-w-lg">
        <Title>{title}</Title>
        <Description render={<div />} className="mt-2">
          {description}
        </Description>
        {children && <div className="mt-4">{children}</div>}
        {failure && (
          <Alert
            variant="error"
            className="mt-4"
            title={failure.title}
            description={failure.message}
          />
        )}
        <div
          className={cn("flex justify-end gap-x-2", failure ? "mt-4" : "mt-6")}
        >
          <Button appearance="outline" disabled={pending} onClick={onCancel}>
            {t("common.cancel")}
          </Button>
          <Button
            variant={variant === "error" ? "destructive" : "default"}
            disabled={pending}
            onClick={() => void confirm()}
          >
            {okText}
          </Button>
        </div>
      </Content>
    </Root>
  );
}

function ProjectListPreview({
  projects,
  iconColor,
}: {
  projects: Project[];
  iconColor: string;
}) {
  return (
    <div className="max-h-40 overflow-y-auto border rounded-sm p-2 bg-control-bg">
      <div className="flex flex-col gap-y-1">
        {projects.map((project) => (
          <div key={project.name} className="text-sm flex items-center gap-x-2">
            <Check className={cn("size-3", iconColor)} />
            <span>{project.title}</span>
            <span className="text-control-light">
              ({extractProjectResourceName(project.name)})
            </span>
          </div>
        ))}
      </div>
    </div>
  );
}

// ============================================================
// ProjectActionDropdown
// ============================================================

function ProjectActionDropdown({
  project,
  onAction,
}: {
  project: Project;
  onAction: () => void;
}) {
  const { t } = useTranslation();
  const triggerRef = useRef<HTMLButtonElement>(null);
  const [archiveOpen, setArchiveOpen] = useState(false);

  const canDelete = hasProjectPermissionV2(project, "bb.projects.delete");
  const canUndelete = hasProjectPermissionV2(project, "bb.projects.undelete");

  const handleArchive = useCallback(async () => {
    await useAppStore.getState().archiveProject(project);
    pushNotification({
      module: "bytebase",
      style: "SUCCESS",
      title: t("common.archived"),
    });
    onAction();
  }, [project, t, onAction]);

  const handleRestore = useCallback(async () => {
    await useAppStore.getState().restoreProject(project);
    pushNotification({
      module: "bytebase",
      style: "SUCCESS",
      title: t("common.restored"),
    });
    onAction();
  }, [project, t, onAction]);

  if (!canDelete && !canUndelete) return null;

  const isActive = project.state === State.ACTIVE;
  const actionLabel = t("common.more-actions-for", {
    name: `${project.title} (${getProjectName(project.name)})`,
  });

  return (
    <>
      <DropdownMenu>
        <Tooltip content={actionLabel}>
          <DropdownMenuTrigger
            ref={triggerRef}
            render={
              <IconButton icon={EllipsisVertical} aria-label={actionLabel} />
            }
            onClick={(e) => e.stopPropagation()}
          />
        </Tooltip>
        <DropdownMenuContent>
          {isActive && canDelete && (
            <DropdownMenuItem
              onClick={(e) => {
                e.stopPropagation();
                setArchiveOpen(true);
              }}
            >
              <Archive className="h-4 w-4" />
              {t("common.archive")}
            </DropdownMenuItem>
          )}
          {!isActive && canUndelete && (
            <DropdownMenuItem
              onClick={(e) => {
                e.stopPropagation();
                handleRestore();
              }}
            >
              {t("common.restore")}
            </DropdownMenuItem>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
      <ConfirmationPopover
        open={archiveOpen}
        onOpenChange={setArchiveOpen}
        anchor={triggerRef}
        finalFocus={triggerRef}
        title={t("project.settings.confirm-archive-project", {
          name: project.title,
        })}
        confirmLabel={t("common.archive")}
        failureTitle={t("common.failed")}
        onConfirm={handleArchive}
      />
    </>
  );
}

// ============================================================
// ProjectsPage (main)
// ============================================================

export function ProjectsPage() {
  const { t } = useTranslation();
  const isLoggedIn = useAppStore((s) => s.isLoggedIn());
  const {
    searchParams,
    setSearchParams,
    sortKey,
    sortOrder,
    orderBy,
    toggleSort,
    onClear,
    ...cache
  } = useResourceListQuery("projects", parseProjectSearch);

  // Scope options for the AdvancedSearch
  const canUndelete = hasWorkspacePermissionV2("bb.projects.undelete");
  const scopeOptions: ScopeOption[] = useMemo(() => {
    const stateOption: ScopeOption = {
      id: "state",
      title: t("common.state"),
      description: t("issue.advanced-search.scope.state.description"),
      options: [
        {
          value: "ACTIVE",
          keywords: ["active"],
          custom: true,
          render: () => <span>{t("common.active")}</span>,
        },
        ...(canUndelete
          ? [
              {
                value: "DELETED",
                keywords: ["archived", "deleted"],
                custom: true,
                render: () => <span>{t("common.archived")}</span>,
              },
              {
                value: "ALL",
                keywords: ["all"],
                custom: true,
                render: () => <span>{t("common.all")}</span>,
              },
            ]
          : []),
      ],
    };
    const labelOption: ScopeOption = {
      id: "label",
      title: t("common.labels"),
      description: t("issue.advanced-search.scope.label.description"),
      allowMultiple: true,
    };
    return [labelOption, stateOption];
  }, [t, canUndelete]);

  // Derived values from searchParams
  const searchText = searchParams.query;
  const stateFilter = getValueFromScopes(searchParams, "state");
  const selectedLabels = useMemo(
    () =>
      searchParams.scopes.filter((s) => s.id === "label").map((s) => s.value),
    [searchParams]
  );

  const selectedState = getResourceStateFilter(stateFilter);

  const fetchProjects = useCallback(
    async ({ pageSize, pageToken, signal }: PageRequest) => {
      const { projects, nextPageToken } = await useAppStore
        .getState()
        .fetchProjectList({
          signal,
          pageToken,
          pageSize,
          filter: {
            query: searchText,
            excludeDefault: true,
            state: selectedState,
            labels: selectedLabels.length > 0 ? selectedLabels : undefined,
          },
          orderBy,
          cache: true,
        });
      return { list: projects, nextPageToken };
    },
    [searchText, selectedState, selectedLabels, orderBy]
  );
  const paged = usePagedData<Project>({
    sessionKey: "bb.project-table",
    loadMoreErrorMessage: t("list.projects-append-failed"),
    ...cache,
    fetchList: fetchProjects,
    enabled: isLoggedIn,
  });
  useListScrollRestorationLoadMore(paged);
  const { dataList: projects, refresh, failure } = paged;
  const refreshAfterChange = useCallback(
    (names: string[], state?: State) => {
      const changed = new Set(names);
      return refresh({
        reconcile: (rows) =>
          reconcileResourceState(rows, changed, selectedState, state),
      });
    },
    [refresh, selectedState]
  );

  // Selection state
  const [selectedNames, setSelectedNames] = useState<Set<string>>(new Set());

  const pageSelection = projectSelection(projects, selectedNames);
  const selectedProjectList = useAppStore(
    useShallow((state) =>
      Array.from(selectedNames, (name) => state.getProjectByName(name)).filter(
        (p) => p && selectedNames.has(p.name) && !isDefaultProject(p.name)
      )
    )
  );

  // Batch confirm dialog state + handlers (lifted from old BatchOperationsBar)
  const [archiveTargets, setArchiveTargets] = useState<Project[]>();
  const [deleteTargets, setDeleteTargets] = useState<Project[]>();
  const [restoring, setRestoring] = useState(false);
  const restoringRef = useRef(false);

  useEffect(() => {
    if (failure !== "denied") return;
    setSelectedNames(new Set());
    setArchiveTargets(undefined);
    setDeleteTargets(undefined);
  }, [failure]);

  const activeProjects = selectedProjectList.filter(
    (p) => p.state === State.ACTIVE
  );
  const hasArchivedProjects = selectedProjectList.some(
    (p) => p.state === State.DELETED
  );
  const canPurgeSelection =
    selectedNames.size > 0 &&
    selectedNames.size === selectedProjectList.length &&
    selectedProjectList.every(isPurgeableProject);

  const handleBatchArchive = useCallback(async () => {
    if (
      failure === "denied" ||
      !archiveTargets?.length ||
      !hasWorkspacePermissionV2("bb.projects.delete")
    )
      return false;
    const names = archiveTargets.map((p) => p.name);
    if (!getBatchTargets(names, State.ACTIVE)) return false;
    try {
      await useAppStore.getState().batchDeleteProjects(names);
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("project.batch.archive.success", {
          count: names.length,
        }),
      });
      setArchiveTargets(undefined);
      setSelectedNames(new Set());
      void refreshAfterChange(names, State.DELETED);
    } catch (error: unknown) {
      const err = error as { message?: string };
      pushNotification({
        module: "bytebase",
        style: "CRITICAL",
        title: t("project.batch.archive.error"),
        description: err.message,
      });
      throw error;
    }
  }, [archiveTargets, t, refreshAfterChange, failure]);

  const handleBatchRestore = useCallback(async () => {
    if (restoringRef.current) return;
    restoringRef.current = true;
    setRestoring(true);
    try {
      const targets = selectedProjectList.filter(
        (project) => project.state === State.DELETED
      );
      const results = await Promise.allSettled(
        targets.map(async ({ name }) => {
          const read = () =>
            projectServiceClientConnect.getProject(
              create(GetProjectRequestSchema, { name })
            );
          const project = await read();
          if (project.state === State.ACTIVE) {
            useAppStore.getState().updateProjectCache(project);
            return;
          }
          if (project.state !== State.DELETED)
            throw new Error(t("common.failed"));
          try {
            await useAppStore.getState().restoreProject(project);
          } catch (error) {
            // A lost response can mean the restore already succeeded.
            const current = await read();
            if (current.state !== State.ACTIVE) throw error;
            useAppStore.getState().updateProjectCache(current);
          }
        })
      );
      const failedNames = new Set(
        targets
          .filter((_, index) => results[index].status === "rejected")
          .map((p) => p.name)
      );
      setSelectedNames((current) => {
        const next = new Set(current);
        for (const { name } of selectedProjectList) {
          if (!failedNames.has(name)) next.delete(name);
        }
        return next;
      });
      await refreshAfterChange(
        targets.map((p) => p.name).filter((name) => !failedNames.has(name)),
        State.ACTIVE
      );
      const failure = results.find((result) => result.status === "rejected");
      if (failure?.status === "rejected") {
        pushNotification({
          module: "bytebase",
          style: "CRITICAL",
          title: t("common.restore"),
          description: `${Array.from(failedNames).join(", ")}: ${String(failure.reason)}`,
        });
      } else {
        pushNotification({
          module: "bytebase",
          style: "SUCCESS",
          title: t("common.restored"),
        });
      }
    } finally {
      restoringRef.current = false;
      setRestoring(false);
    }
  }, [selectedProjectList, t, refreshAfterChange]);

  const handleBatchDelete = useCallback(async () => {
    if (
      failure === "denied" ||
      !deleteTargets?.length ||
      !hasWorkspacePermissionV2("bb.projects.delete")
    )
      return false;
    const names = deleteTargets.map(({ name }) => name);
    if (!getBatchTargets(names, State.DELETED)) return false;
    try {
      await useAppStore.getState().batchPurgeProjects(names);
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("project.batch.delete.success", {
          count: names.length,
        }),
      });
      setDeleteTargets(undefined);
      setSelectedNames(new Set());
      void refreshAfterChange(names);
    } catch (error: unknown) {
      const err = error as { message?: string };
      pushNotification({
        module: "bytebase",
        style: "CRITICAL",
        title: t("project.batch.delete.error"),
        description: err.message,
      });
      throw error;
    }
  }, [deleteTargets, t, refreshAfterChange, failure]);

  const batchActions: SelectionAction[] = [
    {
      key: "archive",
      label: t("common.archive"),
      icon: Archive,
      onClick: () => setArchiveTargets(activeProjects),
      hidden: activeProjects.length === 0,
      disabled: restoring,
    },
    {
      key: "restore",
      label: t("common.restore"),
      onClick: () => void handleBatchRestore(),
      hidden: !hasArchivedProjects,
      disabled: restoring,
    },
    {
      key: "delete",
      label: t("common.delete"),
      icon: Trash2,
      onClick: () => {
        if (canPurgeSelection)
          setDeleteTargets(getBatchTargets(selectedNames, State.DELETED));
      },
      disabled: restoring || !canPurgeSelection,
      disabledReason: !canPurgeSelection
        ? t("project.batch.delete.archive-first")
        : undefined,
      tone: "destructive",
    },
  ];

  // Create drawer
  const [showCreateDrawer, setShowCreateDrawer] = useState(false);
  const canCreate = hasWorkspacePermissionV2("bb.projects.create");
  const canDelete = hasWorkspacePermissionV2("bb.projects.delete");

  useProductIntro({
    id: CREATE_PROJECT_PRODUCT_INTRO,
    title: t("workspace-setup-guide.intro.project-title"),
    description: t("workspace-setup-guide.intro.project-description"),
    disabled: !canCreate,
  });

  const handleCreated = useCallback((project: Project) => {
    router.push({
      name: PROJECT_V1_ROUTE_DETAIL,
      params: { projectId: getProjectName(project.name) },
    });
  }, []);

  const handleRowClick = useCallback(
    (project: Project, e: React.MouseEvent<HTMLElement>) => {
      const route = router.resolve(projectHomeRoute(project));
      if (e.ctrlKey || e.metaKey) {
        window.open(route.fullPath, "_blank");
      } else {
        markListScrollRestorationEntry();
        router.push(projectHomeRoute(project));
      }
    },
    []
  );

  return (
    <WorkspacePageLayout>
      {/* Header: Search + Create */}
      <WorkspacePageToolbar align="end">
        <AdvancedSearch
          className="grow basis-64"
          params={searchParams}
          scopeOptions={scopeOptions}
          placeholder={t("project.filter-projects")}
          onParamsChange={setSearchParams}
        />
        <PermissionGuard permissions={["bb.projects.create"]}>
          <Button
            data-product-intro-target={CREATE_PROJECT_PRODUCT_INTRO}
            disabled={!canCreate}
            onClick={() => setShowCreateDrawer(true)}
          >
            <Plus />
            {t("common.create")}
          </Button>
        </PermissionGuard>
      </WorkspacePageToolbar>

      <ListResults resource="projects" failure={failure} onRetry={paged.retry}>
        <WorkspacePageContent className="@container overflow-x-auto border rounded-sm">
          <ProjectTable
            className="min-w-[700px]"
            projectList={projects}
            keyword={searchText}
            loading={paged.isLoading}
            emptyContent={
              <ListEmpty
                message={t("project.picker.no-projects")}
                onClear={onClear}
              />
            }
            showSelection={canDelete}
            showLabels
            showState
            showActions
            renderActions={(project) => (
              <ProjectActionDropdown
                project={project}
                onAction={() => {
                  setSelectedNames((current) => {
                    if (!current.has(project.name)) return current;
                    const next = new Set(current);
                    next.delete(project.name);
                    return next;
                  });
                  void refreshAfterChange(
                    [project.name],
                    project.state === State.ACTIVE
                      ? State.DELETED
                      : State.ACTIVE
                  );
                }}
              />
            )}
            selectedProjectNames={Array.from(selectedNames)}
            onSelectedChange={(names) => setSelectedNames(new Set(names))}
            sortKey={sortKey}
            sortOrder={sortOrder}
            onSortChange={(key) => toggleSort(key)}
            onRowClick={(project, e) => handleRowClick(project, e)}
          />
        </WorkspacePageContent>

        <WorkspacePageFooter nested={false}>
          <PagedTableFooter
            pageSize={paged.pageSize}
            pageSizeOptions={paged.pageSizeOptions}
            onPageSizeChange={paged.onPageSizeChange}
            hasMore={paged.hasMore && failure !== "refresh"}
            isFetchingMore={paged.isFetchingMore}
            onLoadMore={paged.loadMore}
          />
        </WorkspacePageFooter>
      </ListResults>

      {/* Batch operations bar is fixed within the visible main content. */}
      {canDelete && failure !== "denied" && (
        <SelectionActionBar
          count={selectedProjectList.length}
          label={t("common.n-selected", { n: selectedProjectList.length })}
          pageSelection={pageSelection}
          onToggleSelectAll={() => setSelectedNames(pageSelection.toggle())}
          actions={batchActions}
        />
      )}

      {/* Modals (portaled, position-independent) */}
      <ProjectCreateDialog
        open={showCreateDrawer}
        onClose={() => setShowCreateDrawer(false)}
        onCreated={handleCreated}
      />

      <ConfirmDialog
        open={!!archiveTargets && failure !== "denied"}
        variant="warning"
        title={t("project.batch.archive.title", {
          count: archiveTargets?.length ?? 0,
        })}
        description={t("project.batch.archive.description")}
        okText={t("common.archive")}
        failureTitle={t("project.batch.archive.error")}
        onOk={handleBatchArchive}
        onCancel={() => setArchiveTargets(undefined)}
      >
        <ProjectListPreview
          projects={archiveTargets ?? []}
          iconColor="text-success"
        />
      </ConfirmDialog>

      <ConfirmDialog
        open={!!deleteTargets && failure !== "denied"}
        variant="error"
        title={t("project.batch.delete.title", {
          count: deleteTargets?.length ?? 0,
        })}
        description={
          <div className="flex flex-col gap-y-3">
            <p>{t("project.batch.delete.description")}</p>
            <ul className="list-disc pl-5 flex flex-col gap-y-1">
              <li>{t("project.delete-impact.workspace-databases")}</li>
              <li>{t("project.delete-impact.project-instances")}</li>
            </ul>
            <p>{t("project.delete-impact.connected-databases")}</p>
          </div>
        }
        okText={t("common.delete")}
        failureTitle={t("project.batch.delete.error")}
        onOk={handleBatchDelete}
        onCancel={() => setDeleteTargets(undefined)}
      >
        <ProjectListPreview
          projects={deleteTargets ?? []}
          iconColor="text-error"
        />
      </ConfirmDialog>
    </WorkspacePageLayout>
  );
}
