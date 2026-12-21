import * as stylex from "@stylexjs/stylex";
import { Plus, X } from "lucide-react";
import { useCallback, useEffect, useId, useState } from "react";
import { useTranslation } from "react-i18next";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { IconButton } from "@/components/ui/icon-button";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import { SearchInput } from "@/components/ui/search-input";
import { Separator } from "@/components/ui/separator";
import {
  menuRowStateClassName,
  menuRowStyle,
} from "@/components/ui/styles.stylex";
import { Switch } from "@/components/ui/switch";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { usePaginatedSelect } from "@/hooks/usePaginatedSelect";
import { cn } from "@/lib/utils";
import { useAppStore } from "@/stores/app";
import { State } from "@/types/proto-es/v1/common_pb";
import type { Project } from "@/types/proto-es/v1/project_service_pb";
import { extractProjectResourceName, getDefaultPagination } from "@/utils";

export interface MCPProjectScope {
  allProjects: boolean;
  /** Project names, `projects/{id}`, in the order they were added. */
  projects: string[];
}

interface MCPProjectScopeFieldProps extends MCPProjectScope {
  disabled?: boolean;
  /** The saved list is empty, as when its projects were all deleted. */
  emptyStored?: boolean;
  onChange: (next: MCPProjectScope) => void;
}

/** The listed names with the default project moved to the end. */
export const defaultProjectLast = (
  projects: string[],
  defaultProject: string
): string[] =>
  projects.includes(defaultProject)
    ? [...projects.filter((name) => name !== defaultProject), defaultProject]
    : projects;

/**
 * The projects MCP may reach: every project, or a list. The list is edited
 * here and saved with the rest of the access policy.
 */
export function MCPProjectScopeField({
  allProjects,
  projects,
  disabled,
  emptyStored,
  onChange,
}: MCPProjectScopeFieldProps) {
  const { t } = useTranslation();
  const helpId = useId();
  const defaultProject = useAppStore(
    (state) => state.serverInfo?.defaultProject ?? ""
  );
  // Projects already fetched, by name, so a row added from the picker shows
  // its title at once.
  const [known, setKnown] = useState<Record<string, Project>>({});

  useEffect(() => {
    const missing = projects.filter((name) => !known[name]);
    if (missing.length === 0) return;
    let cancelled = false;
    const store = useAppStore.getState();
    void store
      .batchGetOrFetchProjects(missing)
      .catch(() => [])
      .then(() => {
        if (cancelled) return;
        // Every name gets an entry, a placeholder when it was not found, or
        // this effect would look it up again without end.
        setKnown((prev) => ({
          ...prev,
          ...Object.fromEntries(
            missing.map((name) => [
              name,
              useAppStore.getState().getProjectByName(name),
            ])
          ),
        }));
      });
    return () => {
      cancelled = true;
    };
  }, [projects, known]);

  const toggle = (project: Project) => {
    setKnown((prev) => ({ ...prev, [project.name]: project }));
    onChange({
      allProjects,
      projects: projects.includes(project.name)
        ? projects.filter((name) => name !== project.name)
        : [...projects, project.name],
    });
  };

  return (
    <div className="flex flex-col gap-y-3">
      <div className="flex flex-col gap-y-1">
        <h4 className="text-base font-medium text-main">
          {t("settings.mcp.policy.projects.title")}
        </h4>
        <p className="textinfolabel">
          {t("settings.mcp.policy.projects.description")}
        </p>
      </div>
      <div className="flex min-h-9 flex-wrap items-center justify-between gap-2">
        <div className="flex flex-col gap-y-1">
          <label className="flex w-fit items-center gap-x-3">
            <span className="text-sm font-medium text-main">
              {t("settings.mcp.policy.projects.allow-all")}
            </span>
            <Switch
              checked={allProjects}
              disabled={disabled}
              aria-label={t("settings.mcp.policy.projects.allow-all")}
              aria-describedby={helpId}
              onCheckedChange={(checked) =>
                onChange({ allProjects: checked, projects })
              }
            />
          </label>
          <span id={helpId} className="text-xs text-control-light">
            {allProjects
              ? t("settings.mcp.policy.projects.allow-all-on")
              : t("settings.mcp.policy.projects.allow-all-off")}
          </span>
        </div>
        {!allProjects && (
          <ProjectPicker
            selected={projects}
            defaultProject={defaultProject}
            disabled={disabled}
            onToggle={toggle}
          />
        )}
      </div>

      {!allProjects &&
        (projects.length === 0 ? (
          <Alert
            variant="warning"
            description={
              emptyStored
                ? t("settings.mcp.policy.projects.none-left")
                : t("settings.mcp.policy.projects.empty")
            }
          />
        ) : (
          <div className="overflow-x-auto rounded-sm border border-block-border">
            <Table>
              <TableHeader>
                <TableRow className="bg-control-bg">
                  <TableHead>{t("common.project")}</TableHead>
                  <TableHead className="hidden sm:table-cell">
                    {t("common.id")}
                  </TableHead>
                  <TableHead className="w-12">
                    <span className="sr-only">
                      {t("settings.mcp.policy.projects.remove-column")}
                    </span>
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {defaultProjectLast(projects, defaultProject).map((name) => {
                  const project = known[name];
                  const id = extractProjectResourceName(name);
                  const title = project?.title || id;
                  return (
                    <TableRow key={name}>
                      <TableCell>
                        <span className="flex min-w-0 items-center gap-x-2">
                          <span className="truncate">{title}</span>
                          {project?.state === State.DELETED && (
                            <Badge>
                              {t("settings.mcp.policy.projects.archived")}
                            </Badge>
                          )}
                        </span>
                        {name === defaultProject && (
                          <span className="text-xs text-control-light">
                            {t(
                              "settings.mcp.policy.projects.default-description"
                            )}
                          </span>
                        )}
                      </TableCell>
                      <TableCell className="hidden text-control-light sm:table-cell">
                        {id}
                      </TableCell>
                      <TableCell className="w-12">
                        <IconButton
                          icon={X}
                          appearance="secondary"
                          disabled={disabled}
                          aria-label={t("settings.mcp.policy.projects.remove", {
                            project: title,
                          })}
                          onClick={() =>
                            onChange({
                              allProjects,
                              projects: projects.filter((n) => n !== name),
                            })
                          }
                        />
                      </TableCell>
                    </TableRow>
                  );
                })}
              </TableBody>
            </Table>
          </div>
        ))}
    </div>
  );
}

function ProjectPicker({
  selected,
  defaultProject,
  disabled,
  onToggle,
}: {
  selected: string[];
  defaultProject: string;
  disabled?: boolean;
  onToggle: (project: Project) => void;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");

  const fetchPage = useCallback(
    async (search: string, pageToken: string, signal: AbortSignal) => {
      const result = await useAppStore.getState().fetchProjectList({
        signal,
        filter: { query: search, excludeDefault: true, state: State.ACTIVE },
        pageSize: getDefaultPagination(),
        pageToken,
      });
      return { items: result.projects, nextPageToken: result.nextPageToken };
    },
    []
  );
  const { items, search, hasMore, loadingMore, loadMore } = usePaginatedSelect({
    fetchPage,
  });

  useEffect(() => {
    if (open) void search(query);
  }, [open, query, search]);

  // Kept out of the paged list so it always comes last, however many projects
  // are still to load.
  const pinned = defaultProject
    ? useAppStore.getState().getProjectByName(defaultProject)
    : undefined;
  const keyword = query.trim().toLowerCase();
  const pinnedMatches =
    pinned !== undefined &&
    [pinned.title, extractProjectResourceName(pinned.name)].some((text) =>
      text.toLowerCase().includes(keyword)
    );

  const rowStyle = stylex.props(menuRowStyle("sm"));
  const row = (project: Project, description: string) => (
    <label
      key={project.name}
      className={cn(rowStyle.className, menuRowStateClassName)}
      style={rowStyle.style}
    >
      <Checkbox
        size="sm"
        checked={selected.includes(project.name)}
        onCheckedChange={() => onToggle(project)}
      />
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="truncate">{project.title}</span>
        <span className="text-xs text-control-light wrap-anywhere">
          {description}
        </span>
      </span>
    </label>
  );

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        render={
          <Button appearance="outline" size="sm" disabled={disabled}>
            <Plus className="size-4" />
            {t("settings.mcp.policy.projects.add")}
          </Button>
        }
      />
      <PopoverContent className="flex w-80 flex-col gap-y-2 p-2">
        <SearchInput
          value={query}
          placeholder={t("settings.mcp.policy.projects.search")}
          onChange={(e) => setQuery(e.target.value)}
          className="h-7"
        />
        <div
          role="group"
          aria-label={t("settings.mcp.policy.projects.add")}
          className="flex flex-col gap-y-2"
        >
          {items.length > 0 && (
            <div className="max-h-72 overflow-y-auto">
              {items.map((project) =>
                row(project, extractProjectResourceName(project.name))
              )}
            </div>
          )}
          {items.length === 0 && !pinnedMatches && (
            <div className="px-3 py-6 text-center text-sm text-control-placeholder">
              {t("common.no-data")}
            </div>
          )}
          {hasMore && (
            <Button
              appearance="secondary"
              size="sm"
              disabled={loadingMore}
              onClick={() => void loadMore()}
            >
              {loadingMore ? t("common.loading") : t("common.load-more")}
            </Button>
          )}
          {pinnedMatches && (
            <>
              {items.length > 0 && <Separator />}
              {row(
                pinned,
                t("settings.mcp.policy.projects.default-description")
              )}
            </>
          )}
        </div>
      </PopoverContent>
    </Popover>
  );
}
