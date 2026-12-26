import { X } from "lucide-react";
import { useEffect, useId, useState } from "react";
import { useTranslation } from "react-i18next";
import { MCPProjectPicker } from "@/components/mcp/MCPProjectPicker";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { IconButton } from "@/components/ui/icon-button";
import { Switch } from "@/components/ui/switch";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { useAppStore } from "@/stores/app";
import { State } from "@/types/proto-es/v1/common_pb";
import type { Project } from "@/types/proto-es/v1/project_service_pb";
import { extractProjectResourceName } from "@/utils";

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
  projects: readonly string[],
  defaultProject: string
): string[] =>
  projects.includes(defaultProject)
    ? [...projects.filter((name) => name !== defaultProject), defaultProject]
    : [...projects];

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
        <h3 className="text-base font-medium text-main">
          {t("settings.mcp.policy.projects.title")}
        </h3>
        <p className="textinfolabel">
          {t("settings.mcp.policy.projects.description")}
        </p>
      </div>
      <div className="flex min-h-8 flex-wrap items-center justify-between gap-2">
        <div className="flex flex-col gap-y-1">
          <label className="flex w-fit min-w-0 items-start gap-2">
            <Switch
              checked={allProjects}
              disabled={disabled}
              aria-label={t("settings.mcp.policy.projects.allow-all")}
              aria-describedby={helpId}
              onCheckedChange={(checked) =>
                onChange({ allProjects: checked, projects })
              }
            />
            <span className="flex min-w-0 flex-col gap-1 wrap-anywhere">
              <span className="text-sm font-medium text-main">
                {t("settings.mcp.policy.projects.allow-all")}
              </span>
              <span id={helpId} className="text-xs text-control-light">
                {allProjects
                  ? t("settings.mcp.policy.projects.allow-all-on")
                  : t("settings.mcp.policy.projects.allow-all-off")}
              </span>
            </span>
          </label>
        </div>
        {!allProjects && (
          <MCPProjectPicker
            selected={projects}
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
          <ProjectTable
            names={projects}
            projectOf={(name) => known[name]}
            disabled={disabled}
            onRemove={(removed) =>
              onChange({
                allProjects,
                projects: projects.filter((name) => name !== removed),
              })
            }
          />
        ))}
    </div>
  );
}

function ProjectTable({
  names,
  projectOf,
  disabled,
  onRemove,
}: {
  readonly names: readonly string[];
  /** The project of a name, or undefined while it is not loaded. */
  readonly projectOf: (name: string) => Project | undefined;
  readonly disabled?: boolean;
  readonly onRemove: (name: string) => void;
}) {
  const { t } = useTranslation();
  const defaultProject = useAppStore(
    (state) => state.serverInfo?.defaultProject ?? ""
  );
  return (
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
          {defaultProjectLast(names, defaultProject).map((name) => {
            const project = projectOf(name);
            const id = extractProjectResourceName(name);
            const title = project?.title.trim() || id;
            return (
              <TableRow key={name}>
                <TableCell>
                  <span className="flex min-w-0 items-center gap-x-2">
                    <span className="min-w-0 wrap-anywhere">{title}</span>
                    {project?.state === State.DELETED && (
                      <Badge>
                        {t("settings.mcp.policy.projects.archived")}
                      </Badge>
                    )}
                  </span>
                  {name === defaultProject && (
                    <span className="text-xs text-control-light">
                      {t("settings.mcp.policy.projects.default-description")}
                    </span>
                  )}
                </TableCell>
                <TableCell className="hidden text-control-light wrap-anywhere sm:table-cell">
                  {id}
                </TableCell>
                <TableCell className="w-12">
                  <IconButton
                    type="button"
                    icon={X}
                    appearance="secondary"
                    disabled={disabled}
                    aria-label={t("settings.mcp.policy.projects.remove", {
                      project: title,
                    })}
                    onClick={() => onRemove(name)}
                  />
                </TableCell>
              </TableRow>
            );
          })}
        </TableBody>
      </Table>
    </div>
  );
}
