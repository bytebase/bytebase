import { useEffect, useId } from "react";
import { useTranslation } from "react-i18next";
import { MCP_FADE_IN_CLASS, MCPWords } from "@/components/mcp/MCPMotion";
import {
  MCPProjectPagesStatus,
  MCPProjectPicker,
  mcpProjectTitle,
  useMCPProjectPages,
} from "@/components/mcp/MCPProjectPicker";
import { MCPProjectTags } from "@/components/mcp/MCPProjectTags";
import type {
  MCPCapabilityRow,
  MCPCapabilityRowId,
} from "@/components/mcp/mcpCapabilityRows";
import { Switch } from "@/components/ui/switch";
import { cn } from "@/lib/utils";
import type { Project } from "@/types/proto-es/v1/project_service_pb";
import { MCPConsentFold } from "./MCPConsentCard";

/** The projects a connection is held to: every available one, or the picks. */
export interface ConsentProjects {
  readonly all: boolean;
  /** Kept while `all` is on, so switching it off again brings them back. */
  readonly picked: readonly Project[];
}

export const ALL_CONSENT_PROJECTS: ConsentProjects = { all: true, picked: [] };

export const pickedNoProject = ({ all, picked }: ConsentProjects) =>
  !all && picked.length === 0;

/** Says what is chosen; Allow access refers to it while nothing is picked. */
export const MCP_CONSENT_PROJECTS_VALUE_ID = "oauth2-consent-projects";

// The authorization endpoint refuses more (maxGrantProjects).
const MAX_PICKED = 50;

interface Props {
  readonly value: ConsentProjects;
  readonly onChange: (value: ConsentProjects) => void;
  /** What the connection may do, which decides what no project limits. */
  readonly allowed: readonly MCPCapabilityRow[];
}

// Rows that reach workspace settings, users or roles, which no project limits.
// A service account is a user, and can belong to the workspace.
const WORKSPACE_ROWS: readonly MCPCapabilityRowId[] = [
  "read-policies",
  "workspace-settings",
  "connected-services",
  "accounts",
  "users",
  "custom-roles",
  "sign-in",
  "change-policies",
  "data-policies",
];

/** The projects the connection may reach (D18). */
export function MCPConsentProjects({ value, onChange, allowed }: Props) {
  const { t } = useTranslation();
  const { all, picked } = value;
  let shown = t("settings.mcp.policy.projects.some", { count: picked.length });
  if (all) {
    shown = t("oauth2.consent.mcp.projects.all");
  } else if (picked.length === 0) {
    shown = t("oauth2.consent.mcp.projects.none-picked");
  } else if (picked.length === 1) {
    shown = mcpProjectTitle(picked[0]);
  }
  return (
    <MCPConsentFold
      label={t("common.projects")}
      value={
        <span
          id={MCP_CONSENT_PROJECTS_VALUE_ID}
          className={cn(pickedNoProject(value) && "text-error")}
        >
          <MCPWords>{shown}</MCPWords>
        </span>
      }
    >
      <ProjectChoice value={value} onChange={onChange} allowed={allowed} />
    </MCPConsentFold>
  );
}

function ProjectChoice({ value, onChange, allowed }: Props) {
  const { t } = useTranslation();
  const helpId = useId();
  const { all, picked } = value;
  const names = picked.map(({ name }) => name);
  const switchOff = allowed.some(({ id }) => WORKSPACE_ROWS.includes(id))
    ? t("oauth2.consent.mcp.projects.switch-off")
    : t("oauth2.consent.mcp.projects.switch-off-projects");
  const remove = (removed: string) =>
    onChange({ all, picked: picked.filter(({ name }) => name !== removed) });

  return (
    <div className="flex flex-col gap-y-3">
      <label className="flex w-fit min-w-0 items-start gap-2">
        <Switch
          checked={all}
          aria-label={t("oauth2.consent.mcp.projects.switch")}
          aria-describedby={helpId}
          onCheckedChange={(checked) => onChange({ all: checked, picked })}
        />
        <span className="flex min-w-0 flex-col gap-1 wrap-anywhere">
          <span className="text-sm text-main">
            {t("oauth2.consent.mcp.projects.switch")}
          </span>
          <span id={helpId} className="text-xs text-control-light">
            <MCPWords>
              {all ? t("oauth2.consent.mcp.projects.switch-on") : switchOff}
            </MCPWords>
          </span>
        </span>
      </label>
      {all && <AvailableProjects />}
      {!all && (
        <MCPProjectTags
          projects={picked.map((project) => ({
            name: project.name,
            title: mcpProjectTitle(project),
          }))}
          picker={
            <div className={MCP_FADE_IN_CLASS}>
              <MCPProjectPicker
                available
                max={MAX_PICKED}
                selected={names}
                onToggle={(project) =>
                  names.includes(project.name)
                    ? remove(project.name)
                    : onChange({ all, picked: [...picked, project] })
                }
              />
            </div>
          }
          tagClassName={MCP_FADE_IN_CLASS}
          onRemove={remove}
        />
      )}
    </div>
  );
}

function AvailableProjects() {
  const { t } = useTranslation();
  const pages = useMCPProjectPages(true);
  const { items, answered, failed, search, defaultProject } = pages;
  const projects = defaultProject ? [...items, defaultProject] : items;

  useEffect(() => {
    void search("");
  }, [search]);

  return (
    <>
      {projects.length > 0 && (
        <ul
          role="list"
          aria-label={t("common.projects")}
          className={cn(
            "flex flex-wrap gap-x-4 gap-y-1 text-sm text-main",
            MCP_FADE_IN_CLASS
          )}
        >
          {projects.map((project) => (
            <li key={project.name} className="min-w-0 wrap-anywhere">
              {mcpProjectTitle(project)}
            </li>
          ))}
        </ul>
      )}
      {answered !== undefined && !failed && projects.length === 0 && (
        <p className="text-sm text-control">
          {t("settings.mcp.policy.projects.none-available")}
        </p>
      )}
      <MCPProjectPagesStatus pages={pages} query="" />
    </>
  );
}
