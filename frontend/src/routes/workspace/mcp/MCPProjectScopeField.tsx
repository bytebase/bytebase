import * as stylex from "@stylexjs/stylex";
import { Plus, X } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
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
      <div className="flex flex-col">
        <h4 className="text-sm font-medium text-main">
          {t("settings.mcp.policy.projects.title")}
        </h4>
        <p className="textinfolabel">
          {t("settings.mcp.policy.projects.description")}
        </p>
      </div>

      <div className="flex items-start gap-x-3">
        <Switch
          checked={allProjects}
          disabled={disabled}
          aria-label={t("settings.mcp.policy.projects.allow-all")}
          onCheckedChange={(checked) =>
            onChange({ allProjects: checked, projects })
          }
        />
        <div className="flex flex-col">
          <span className="text-sm text-main">
            {t("settings.mcp.policy.projects.allow-all")}
          </span>
          <span className="text-xs text-control-light">
            {allProjects
              ? t("settings.mcp.policy.projects.allow-all-on")
              : t("settings.mcp.policy.projects.allow-all-off")}
          </span>
        </div>
      </div>

      {!allProjects && (
        <>
          <div className="flex items-center justify-between gap-x-2">
            <span className="text-sm text-main">
              {t("settings.mcp.policy.projects.count", {
                count: projects.length,
              })}
            </span>
            <ProjectPicker
              selected={projects}
              disabled={disabled}
              onToggle={toggle}
            />
          </div>

          {projects.length === 0 ? (
            <Alert
              variant="warning"
              description={
                emptyStored
                  ? t("settings.mcp.policy.projects.none-left")
                  : t("settings.mcp.policy.projects.empty")
              }
            />
          ) : (
            <div className="rounded-sm border border-control-border">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t("common.project")}</TableHead>
                    <TableHead>{t("common.id")}</TableHead>
                    <TableHead className="w-12">
                      <span className="sr-only">
                        {t("settings.mcp.policy.projects.remove-column")}
                      </span>
                    </TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {projects.map((name) => {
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
                        </TableCell>
                        <TableCell className="text-control-light">
                          {id}
                        </TableCell>
                        <TableCell className="w-12">
                          <IconButton
                            icon={X}
                            appearance="ghost"
                            disabled={disabled}
                            aria-label={t(
                              "settings.mcp.policy.projects.remove",
                              { project: title }
                            )}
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
          )}
        </>
      )}
    </div>
  );
}

function ProjectPicker({
  selected,
  disabled,
  onToggle,
}: {
  selected: string[];
  disabled?: boolean;
  onToggle: (project: Project) => void;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");

  const fetchPage = useCallback(
    async (search: string, pageToken: string, signal: AbortSignal) => {
      // The default project holds every unassigned database, so it can be
      // listed too.
      const result = await useAppStore.getState().fetchProjectList({
        signal,
        filter: { query: search, excludeDefault: false, state: State.ACTIVE },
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

  const rowStyle = stylex.props(menuRowStyle("sm"));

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
          className="max-h-72 overflow-y-auto"
        >
          {items.length === 0 ? (
            <div className="px-3 py-6 text-center text-sm text-control-placeholder">
              {t("common.no-data")}
            </div>
          ) : (
            items.map((project) => (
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
                  <span className="truncate text-xs text-control-light">
                    {extractProjectResourceName(project.name)}
                  </span>
                </span>
              </label>
            ))
          )}
        </div>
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
      </PopoverContent>
    </Popover>
  );
}
