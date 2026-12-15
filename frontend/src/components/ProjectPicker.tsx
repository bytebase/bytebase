import { create } from "@bufbuild/protobuf";
import { Code, ConnectError, createContextValues } from "@connectrpc/connect";
import type { MouseEvent as ReactMouseEvent, ReactNode } from "react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { projectServiceClientConnect } from "@/api";
import { ignoredCodesContextKey, silentContextKey } from "@/api/context-key";
import { ProjectTable } from "@/components/ProjectTable";
import { Alert, AlertActions, AlertRetryButton } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { SearchInput } from "@/components/ui/search-input";
import { Tabs, TabsList, TabsPanel, TabsTrigger } from "@/components/ui/tabs";
import { PagedTableFooter, usePagedData } from "@/hooks/usePagedData";
import { getProjectName } from "@/lib/resourceName";
import { cn } from "@/lib/utils";
import { useAppStore } from "@/stores/app";
import { getListProjectFilter } from "@/stores/app/project";
import { MAX_RECENT_PROJECT } from "@/stores/app/utils";
import { State } from "@/types/proto-es/v1/common_pb";
import {
  BatchGetProjectsRequestSchema,
  GetProjectRequestSchema,
  type Project,
  ProjectSchema,
  SearchProjectsRequestSchema,
} from "@/types/proto-es/v1/project_service_pb";
import { isValidProjectName } from "@/types/v1/project";
import {
  storageKeyRecentProjects,
  workspaceCacheScope,
} from "@/utils/storage-keys";

export interface ProjectPickerProps {
  onSelectProject: (
    project: Project,
    event: ReactMouseEvent<HTMLElement>
  ) => void;
  currentProjectName?: string;
  excludeDefaultProject?: boolean;
  toolbarActions?: ReactNode;
  className?: string;
  scrollAreaClassName?: string;
}

type PickerTab = "recent" | "all";
type RecentState = {
  status: "loading" | "ready" | "error";
  projects: Project[];
};

function pickerIdentity(app: ReturnType<typeof useAppStore.getState>) {
  return JSON.stringify([
    app.currentUser?.name,
    app.currentUser?.email,
    app.currentUser?.workspace,
    app.serverInfo?.workspace,
    app.serverInfo?.defaultProject,
    app.isSaaSMode(),
  ]);
}

function validProjectName(name: string | undefined): name is string {
  return isValidProjectName(name) && !getProjectName(name).includes("/");
}

function readRecentNames(scope: string, email: string, excludedName: string) {
  if (!email) return [];
  try {
    const parsed: unknown = JSON.parse(
      localStorage.getItem(storageKeyRecentProjects(scope, email)) ?? "[]"
    );
    if (!Array.isArray(parsed)) return [];
    return [
      ...new Set(
        parsed.filter(
          (name): name is string =>
            typeof name === "string" &&
            validProjectName(name) &&
            name !== excludedName
        )
      ),
    ].slice(0, MAX_RECENT_PROJECT);
  } catch {
    return [];
  }
}

function isUnavailableProject(error: unknown) {
  return (
    error instanceof ConnectError &&
    (error.code === Code.NotFound || error.code === Code.PermissionDenied)
  );
}

function staleRequestError() {
  const error = new Error("Project picker request is no longer current");
  error.name = "AbortError";
  return error;
}

async function fetchRecentProjects(
  names: string[],
  signal: AbortSignal,
  isCurrent: () => boolean
) {
  const options = {
    signal,
    contextValues: createContextValues()
      .set(ignoredCodesContextKey, [Code.NotFound, Code.PermissionDenied])
      .set(silentContextKey, true),
  };
  if (!isCurrent()) throw staleRequestError();
  try {
    const response = await projectServiceClientConnect.batchGetProjects(
      create(BatchGetProjectsRequestSchema, { names }),
      options
    );
    return response.projects;
  } catch (error) {
    signal.throwIfAborted();
    if (!isCurrent()) throw staleRequestError();
    if (!isUnavailableProject(error)) throw error;
    // A denied name fails the whole batch; individual fresh reads salvage the rest.
    const projects = await Promise.all(
      names.map(async (name) => {
        signal.throwIfAborted();
        if (!isCurrent()) throw staleRequestError();
        try {
          return await projectServiceClientConnect.getProject(
            create(GetProjectRequestSchema, { name }),
            options
          );
        } catch (error) {
          if (isUnavailableProject(error)) return undefined;
          throw error;
        }
      })
    );
    return projects.filter((project): project is Project => Boolean(project));
  }
}

export function ProjectPicker(props: ProjectPickerProps) {
  const identity = useAppStore(pickerIdentity);
  return (
    <ProjectPickerContent
      key={JSON.stringify([identity, props.excludeDefaultProject ?? true])}
      {...props}
      identity={identity}
    />
  );
}

function ProjectPickerContent({
  identity,
  onSelectProject,
  currentProjectName,
  excludeDefaultProject = true,
  toolbarActions,
  className,
  scrollAreaClassName,
}: ProjectPickerProps & { identity: string }) {
  const { t } = useTranslation();
  const mounted = useRef(true);
  const interacted = useRef(false);
  const [searchText, setSearchText] = useState("");
  const [selectedTab, setSelectedTab] = useState<PickerTab>("all");
  const [recent, setRecent] = useState<RecentState>({
    status: "loading",
    projects: [],
  });
  const [recentAttempt, setRecentAttempt] = useState(0);
  const [failure, setFailure] = useState<{
    context: string;
    pageToken: string;
  }>();
  const request = useRef(0);
  const currentRequestContext = useRef("");
  const app = useAppStore.getState();
  const actorReady = Boolean(app.currentUser?.name);
  const defaultProjectName = app.serverInfo?.defaultProject ?? "";
  const query = searchText.trim();
  const cacheKey = JSON.stringify([
    "project-picker",
    identity,
    query,
    excludeDefaultProject,
  ]);
  const isCurrent = useCallback(
    () =>
      mounted.current && pickerIdentity(useAppStore.getState()) === identity,
    [identity]
  );

  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);

  const allowedProject = useCallback(
    (project: Project) =>
      validProjectName(project.name) &&
      project.state === State.ACTIVE &&
      (!excludeDefaultProject || project.name !== defaultProjectName),
    [defaultProjectName, excludeDefaultProject]
  );

  useEffect(() => {
    if (!actorReady || !isCurrent()) return;
    const controller = new AbortController();
    const app = useAppStore.getState();
    const scope = workspaceCacheScope(
      app.isSaaSMode(),
      app.currentUser?.workspace || app.serverInfo?.workspace || ""
    );
    const names = readRecentNames(
      scope,
      app.currentUser?.email ?? "",
      excludeDefaultProject ? defaultProjectName : ""
    );
    setRecent({ status: "loading", projects: [] });
    const load = async () => {
      try {
        const projects = names.length
          ? await fetchRecentProjects(names, controller.signal, isCurrent)
          : [];
        if (controller.signal.aborted || !isCurrent()) return;
        const byName = new Map(
          projects
            .filter(allowedProject)
            .map((project) => [project.name, project])
        );
        setRecent({
          status: "ready",
          projects: names.flatMap((name) =>
            byName.has(name) ? [byName.get(name)!] : []
          ),
        });
      } catch {
        if (!controller.signal.aborted && isCurrent())
          setRecent({ status: "error", projects: [] });
      }
    };
    void load();
    return () => controller.abort();
  }, [
    actorReady,
    allowedProject,
    defaultProjectName,
    excludeDefaultProject,
    isCurrent,
    recentAttempt,
  ]);

  useEffect(() => {
    if (
      recent.status === "ready" &&
      recent.projects.length > 0 &&
      !interacted.current
    ) {
      setSelectedTab("recent");
    }
  }, [recent]);

  const filteredRecentProjects = useMemo(() => {
    const keyword = query.toLowerCase();
    return recent.projects.filter(
      (project) =>
        project.title.toLowerCase().includes(keyword) ||
        project.name.toLowerCase().includes(keyword)
    );
  }, [query, recent.projects]);
  const actualSelectedTab: PickerTab =
    query && filteredRecentProjects.length === 0 ? "all" : selectedTab;

  const fetchList = useCallback(
    async ({
      pageSize,
      pageToken,
    }: {
      pageSize: number;
      pageToken: string;
    }) => {
      const context = JSON.stringify([cacheKey, pageSize]);
      const id = ++request.current;
      if (!isCurrent() || currentRequestContext.current !== context)
        throw staleRequestError();
      setFailure(undefined);
      try {
        const response = await projectServiceClientConnect.searchProjects(
          create(SearchProjectsRequestSchema, {
            pageSize,
            pageToken,
            filter: getListProjectFilter({
              query,
              excludeDefault: excludeDefaultProject,
            }),
            orderBy: "title",
            showDeleted: false,
          }),
          { contextValues: createContextValues().set(silentContextKey, true) }
        );
        if (
          !isCurrent() ||
          request.current !== id ||
          currentRequestContext.current !== context
        )
          throw staleRequestError();
        return {
          list: response.projects.filter(allowedProject),
          nextPageToken: response.nextPageToken,
        };
      } catch (error) {
        if (
          !isCurrent() ||
          request.current !== id ||
          currentRequestContext.current !== context
        )
          throw staleRequestError();
        if (
          isCurrent() &&
          request.current === id &&
          currentRequestContext.current === context &&
          !(error instanceof Error && error.name === "AbortError")
        )
          setFailure({ context, pageToken });
        throw error;
      }
    },
    [allowedProject, cacheKey, excludeDefaultProject, isCurrent, query]
  );
  const paged = usePagedData<Project>({
    sessionKey: "project-picker",
    cacheKey,
    fetchList,
    enabled: actorReady,
  });
  const context = JSON.stringify([cacheKey, paged.pageSize]);
  currentRequestContext.current = context;
  const failed = failure?.context === context;
  const allProjects = useMemo(
    () =>
      Array.from(
        new Map(
          paged.dataList
            .filter(allowedProject)
            .map((project) => [project.name, project])
        ).values()
      ),
    [allowedProject, paged.dataList]
  );
  const visibleProjects =
    actualSelectedTab === "recent" ? filteredRecentProjects : allProjects;
  const currentProject = currentProjectName
    ? create(ProjectSchema, { name: currentProjectName })
    : undefined;
  const handleSelect = (
    project: Project,
    event: ReactMouseEvent<HTMLElement>
  ) => {
    if (
      !isCurrent() ||
      !visibleProjects.includes(project) ||
      !allowedProject(project)
    )
      return;
    onSelectProject(project, event);
  };
  const retryAll = () => {
    if (!isCurrent() || !failed) return;
    if (failure.pageToken) paged.loadMore();
    else paged.refresh();
  };
  const selectTab = (tab: PickerTab) => {
    if (!isCurrent()) return;
    interacted.current = true;
    setSelectedTab(tab);
  };

  return (
    <Tabs
      className={cn("flex min-h-0 min-w-0 flex-col", className)}
      value={actualSelectedTab}
      onValueChange={(value) => selectTab(value as PickerTab)}
    >
      <div className="mb-2 flex min-w-0 shrink-0 flex-wrap items-center justify-between gap-2">
        <TabsList>
          <TabsTrigger
            value="recent"
            onClick={() => {
              if (!isCurrent()) return;
              selectTab("recent");
              setRecentAttempt((attempt) => attempt + 1);
            }}
          >
            {t("common.recent")}
          </TabsTrigger>
          <TabsTrigger value="all" onClick={() => selectTab("all")}>
            {t("common.all")}
          </TabsTrigger>
        </TabsList>
        <div className="flex min-w-0 max-w-full flex-1 items-center justify-end gap-2 sm:flex-none">
          <SearchInput
            size="sm"
            wrapperClassName="min-w-0 sm:w-44"
            aria-label={t("common.search")}
            placeholder={t("common.filter-by-name")}
            value={searchText}
            onInput={() => {
              interacted.current = true;
            }}
            onChange={(event) => {
              if (!isCurrent()) return;
              interacted.current = true;
              setSearchText(event.target.value);
            }}
          />
          {toolbarActions}
        </div>
      </div>
      {recent.status === "error" ? (
        <Alert
          variant="error"
          className="mb-2 shrink-0"
          actions={
            <AlertActions>
              <AlertRetryButton
                onClick={() => {
                  if (isCurrent()) setRecentAttempt((attempt) => attempt + 1);
                }}
              >
                {t("common.retry")}
              </AlertRetryButton>
            </AlertActions>
          }
        >
          {t("project.picker.recent-error")}
        </Alert>
      ) : null}
      <TabsPanel
        value="recent"
        className={cn(
          "mt-0 min-h-0 flex-1 flex-col",
          actualSelectedTab === "recent" && "flex"
        )}
      >
        <div
          className={cn(
            "min-h-0 min-w-0 flex-1 overflow-x-hidden overflow-y-auto",
            scrollAreaClassName
          )}
        >
          <ProjectTable
            pickerLayout
            className="table-fixed"
            projectList={filteredRecentProjects}
            currentProject={currentProject}
            keyword={query}
            loading={recent.status === "loading"}
            emptyContent={
              recent.status === "error"
                ? ""
                : t("project.picker.no-recent-projects")
            }
            showLabels={false}
            onRowClick={handleSelect}
          />
        </div>
      </TabsPanel>
      <TabsPanel
        value="all"
        className={cn(
          "mt-0 min-h-0 flex-1 flex-col",
          actualSelectedTab === "all" && "flex"
        )}
      >
        {failed ? (
          <Alert
            variant="error"
            className="mb-2 shrink-0"
            actions={
              <AlertActions>
                <AlertRetryButton onClick={retryAll}>
                  {t("common.retry")}
                </AlertRetryButton>
              </AlertActions>
            }
          >
            {t("project.picker.load-error")}
          </Alert>
        ) : null}
        <div
          className={cn(
            "min-h-0 min-w-0 flex-1 overflow-x-hidden overflow-y-auto",
            scrollAreaClassName
          )}
        >
          <ProjectTable
            pickerLayout
            className="table-fixed"
            projectList={allProjects}
            currentProject={currentProject}
            keyword={query}
            loading={paged.isLoading}
            emptyContent={
              failed || paged.hasMore ? (
                ""
              ) : query ? (
                <div className="flex flex-col items-center gap-2">
                  {t("project.picker.no-matches")}
                  <Button
                    size="sm"
                    appearance="outline"
                    onClick={() => {
                      if (isCurrent()) setSearchText("");
                    }}
                  >
                    {t("common.clear")}
                  </Button>
                </div>
              ) : (
                t("project.picker.no-projects")
              )
            }
            showLabels={false}
            onRowClick={handleSelect}
          />
        </div>
        <div className="mt-2 shrink-0">
          <PagedTableFooter
            pageSize={paged.pageSize}
            pageSizeOptions={paged.pageSizeOptions}
            onPageSizeChange={(size) => {
              if (isCurrent()) paged.onPageSizeChange(size);
            }}
            hasMore={paged.hasMore && !failed}
            isFetchingMore={paged.isFetchingMore}
            onLoadMore={() => {
              if (isCurrent()) paged.loadMore();
            }}
          />
        </div>
      </TabsPanel>
    </Tabs>
  );
}
