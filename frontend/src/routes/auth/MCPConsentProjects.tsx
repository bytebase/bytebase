import { X } from "lucide-react";
import { useEffect, useId } from "react";
import { useTranslation } from "react-i18next";
import {
  MCPProjectPagesStatus,
  MCPProjectPicker,
  mcpProjectTitle,
  useMCPProjectPages,
} from "@/components/mcp/MCPProjectPicker";
import { IconButton } from "@/components/ui/icon-button";
import { Switch } from "@/components/ui/switch";
import { cn } from "@/lib/utils";
import { useAppStore } from "@/stores/app";
import type { Project } from "@/types/proto-es/v1/project_service_pb";
import { extractProjectResourceName } from "@/utils";
import { MCPConsentFold } from "./MCPConsentCard";
import { MCP_CONSENT_FADE_IN_CLASS, MCPConsentWords } from "./MCPConsentMotion";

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
}

/** The projects the connection may reach (D18). */
export function MCPConsentProjects({ value, onChange }: Props) {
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
          <MCPConsentWords>{shown}</MCPConsentWords>
        </span>
      }
    >
      <ProjectChoice value={value} onChange={onChange} />
    </MCPConsentFold>
  );
}

function ProjectChoice({ value, onChange }: Props) {
  const { t } = useTranslation();
  const helpId = useId();
  const { all, picked } = value;
  const names = picked.map(({ name }) => name);
  const remove = (removed: string) =>
    onChange({ all, picked: picked.filter(({ name }) => name !== removed) });

  return (
    <div className="flex flex-col gap-y-3">
      <div className="flex min-h-9 flex-wrap items-center justify-between gap-2">
        <div className="flex min-w-0 flex-1 flex-col gap-y-1">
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
                <MCPConsentWords>
                  {all
                    ? t("oauth2.consent.mcp.projects.switch-on")
                    : t("oauth2.consent.mcp.projects.switch-off")}
                </MCPConsentWords>
              </span>
            </span>
          </label>
        </div>
        {!all && (
          <div className={MCP_CONSENT_FADE_IN_CLASS}>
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
        )}
      </div>
      {all && <AvailableProjects />}
      {!all && picked.length > 0 && (
        <PickedProjects picked={picked} onRemove={remove} />
      )}
    </div>
  );
}

/** A label for each pick, with a button that removes it. */
function PickedProjects({
  picked,
  onRemove,
}: {
  readonly picked: readonly Project[];
  readonly onRemove: (name: string) => void;
}) {
  const { t } = useTranslation();
  const defaultName = useAppStore((state) => state.serverInfo?.defaultProject);
  const defaultLast = picked.toSorted(
    (a, b) => Number(a.name === defaultName) - Number(b.name === defaultName)
  );
  return (
    <ul
      role="list"
      aria-label={t("common.projects")}
      className="flex flex-wrap gap-1.5"
    >
      {defaultLast.map((project) => {
        const { name } = project;
        const title = mcpProjectTitle(project);
        const shared = picked.some(
          (other) => other.name !== name && mcpProjectTitle(other) === title
        );
        const text = shared
          ? `${title} (${extractProjectResourceName(name)})`
          : title;
        return (
          <li
            key={name}
            className={cn(
              "flex max-w-full items-center rounded-xs bg-control-bg pl-2 text-sm text-main",
              MCP_CONSENT_FADE_IN_CLASS
            )}
          >
            <span className="min-w-0 py-1 wrap-anywhere">{text}</span>
            <IconButton
              type="button"
              icon={X}
              aria-label={t("settings.mcp.policy.projects.remove", {
                project: text,
              })}
              onClick={() => onRemove(name)}
            />
          </li>
        );
      })}
    </ul>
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
            MCP_CONSENT_FADE_IN_CLASS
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
