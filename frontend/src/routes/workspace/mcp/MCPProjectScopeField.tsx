import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { MCPProjectPicker } from "@/components/mcp/MCPProjectPicker";
import { MCPProjectTags, mcpProjectTag } from "@/components/mcp/MCPProjectTags";
import { Alert } from "@/components/ui/alert";
import { SwitchField, SwitchList } from "@/components/ui/switch-field";
import { useAppStore } from "@/stores/app";
import type { Project } from "@/types/proto-es/v1/project_service_pb";
import { MCPFold } from "./MCPFold";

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

/** Says how many projects a scope reaches. */
export function useProjectCount() {
  const { t } = useTranslation();
  return (scope: { allProjects: boolean; projects: readonly unknown[] }) => {
    if (scope.allProjects) return t("settings.mcp.policy.projects.all");
    if (scope.projects.length === 0) {
      return t("settings.mcp.policy.projects.none");
    }
    return t("settings.mcp.policy.projects.some", {
      count: scope.projects.length,
    });
  };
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
  const countOf = useProjectCount();
  const [open, setOpen] = useState(true);
  // Projects already fetched, by name, so a tag added from the picker shows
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
    <MCPFold
      title={t("settings.mcp.policy.projects.title")}
      count={countOf({ allProjects, projects })}
      open={open}
      onOpenChange={setOpen}
    >
      <div className="rounded-sm border border-block-border px-4">
        <SwitchList>
          <SwitchField
            compact
            label={t("settings.mcp.policy.projects.allow-all")}
            description={
              allProjects
                ? t("settings.mcp.policy.projects.allow-all-on")
                : t("settings.mcp.policy.projects.allow-all-off")
            }
            checked={allProjects}
            disabled={disabled}
            onCheckedChange={(checked) =>
              onChange({ allProjects: checked, projects })
            }
          />
        </SwitchList>
      </div>
      {!allProjects && (
        <>
          <MCPProjectTags
            projects={projects.map((name) => mcpProjectTag(name, known[name]))}
            picker={
              <MCPProjectPicker
                selected={projects}
                disabled={disabled}
                onToggle={toggle}
              />
            }
            disabled={disabled}
            onRemove={(removed) =>
              onChange({
                allProjects,
                projects: projects.filter((name) => name !== removed),
              })
            }
          />
          {projects.length === 0 && (
            <Alert
              variant="warning"
              description={
                emptyStored
                  ? t("settings.mcp.policy.projects.none-left")
                  : t("settings.mcp.policy.projects.empty")
              }
            />
          )}
        </>
      )}
    </MCPFold>
  );
}
