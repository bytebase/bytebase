import * as stylex from "@stylexjs/stylex";
import { Loader2 } from "lucide-react";
import { useCallback, useEffect, useId, useState } from "react";
import { useTranslation } from "react-i18next";
import { Alert, AlertActions, AlertRetryButton } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { SearchInput } from "@/components/ui/search-input";
import {
  menuRowStateClassName,
  menuRowStyle,
} from "@/components/ui/styles.stylex";
import { Switch } from "@/components/ui/switch";
import { usePaginatedSelect } from "@/hooks/usePaginatedSelect";
import { cn } from "@/lib/utils";
import { useAppStore } from "@/stores/app";
import { State } from "@/types/proto-es/v1/common_pb";
import type { Project } from "@/types/proto-es/v1/project_service_pb";
import { extractProjectResourceName } from "@/utils";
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
const PAGE_SIZE = 50;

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
    shown = picked[0].title;
  }
  return (
    <MCPConsentFold
      label={t("common.projects")}
      value={
        <span
          id={MCP_CONSENT_PROJECTS_VALUE_ID}
          className={cn(pickedNoProject(value) && "text-error")}
        >
          {shown}
        </span>
      }
    >
      <ProjectPicker value={value} onChange={onChange} />
    </MCPConsentFold>
  );
}

function ProjectPicker({ value, onChange }: Props) {
  const { t } = useTranslation();
  const helpId = useId();
  const { all, picked } = value;
  const [query, setQuery] = useState("");
  // The query the list shown answers, or undefined before the first answer.
  const [answered, setAnswered] = useState<string>();
  const [failed, setFailed] = useState(false);

  const fetchPage = useCallback(
    async (search: string, pageToken: string, signal: AbortSignal) => {
      setFailed(false);
      try {
        const result = await useAppStore.getState().fetchProjectList({
          signal,
          filter: { query: search, state: State.ACTIVE },
          pageSize: PAGE_SIZE,
          pageToken,
          mcpOnly: true,
        });
        if (!signal.aborted) setAnswered(search);
        return { items: result.projects, nextPageToken: result.nextPageToken };
      } catch (error) {
        if (!signal.aborted) setFailed(true);
        throw error;
      }
    },
    []
  );
  const { items, search, hasMore, loadingMore, loadMore } = usePaginatedSelect({
    fetchPage,
  });

  useEffect(() => {
    void search(query);
  }, [query, search]);

  const full = picked.length >= MAX_PICKED;
  const isPicked = (project: Project) =>
    picked.some(({ name }) => name === project.name);
  const toggle = (project: Project) =>
    onChange({
      all,
      picked: isPicked(project)
        ? picked.filter(({ name }) => name !== project.name)
        : [...picked, project],
    });

  const empty = answered !== undefined && items.length === 0 && !failed;
  const rowStyle = stylex.props(menuRowStyle("sm"));

  return (
    <div className="flex flex-col gap-y-3">
      <div className="flex flex-col gap-y-1">
        <label className="flex w-fit items-center gap-x-3">
          <span className="text-sm text-main">
            {t("oauth2.consent.mcp.projects.switch")}
          </span>
          <Switch
            checked={all}
            aria-label={t("oauth2.consent.mcp.projects.switch")}
            aria-describedby={helpId}
            onCheckedChange={(checked) => {
              // The search box shows only while picking.
              setQuery("");
              onChange({ all: checked, picked });
            }}
          />
        </label>
        <span id={helpId} className="text-xs text-control-light">
          {all
            ? t("oauth2.consent.mcp.projects.switch-on")
            : t("oauth2.consent.mcp.projects.switch-off")}
        </span>
      </div>

      {!all && !(empty && answered === "") && (
        <SearchInput
          value={query}
          placeholder={t("settings.mcp.policy.projects.search")}
          aria-label={t("settings.mcp.policy.projects.search")}
          onChange={(event) => setQuery(event.target.value)}
        />
      )}

      {items.length > 0 &&
        (all ? (
          <ul
            role="list"
            aria-label={t("common.projects")}
            className="flex flex-wrap gap-x-4 gap-y-1 text-sm text-main"
          >
            {items.map((project) => (
              <li key={project.name} className="min-w-0 wrap-anywhere">
                {project.title}
              </li>
            ))}
          </ul>
        ) : (
          <div
            role="group"
            aria-label={t("common.projects")}
            // On a phone the body is shorter than this, and scrolls by itself.
            className="sm:max-h-60 sm:overflow-y-auto"
          >
            {items.map((project) => {
              const checked = isPicked(project);
              return (
                <label
                  key={project.name}
                  className={cn(rowStyle.className, menuRowStateClassName)}
                  style={rowStyle.style}
                >
                  <Checkbox
                    size="sm"
                    checked={checked}
                    disabled={full && !checked}
                    onCheckedChange={() => toggle(project)}
                  />
                  <span className="flex min-w-0 flex-1 flex-col">
                    <span className="truncate">{project.title}</span>
                    <span className="text-xs text-control-light wrap-anywhere">
                      {extractProjectResourceName(project.name)}
                    </span>
                  </span>
                </label>
              );
            })}
          </div>
        ))}

      {!all && full && (
        <p className="text-xs text-control">
          {t("oauth2.consent.mcp.projects.limit", { max: MAX_PICKED })}
        </p>
      )}
      {answered === undefined && !failed && (
        <Loader2
          role="status"
          aria-label={t("common.loading")}
          className="size-4 animate-spin text-control-light"
        />
      )}
      {empty && (
        <p className="text-sm text-control">
          {answered === ""
            ? t("oauth2.consent.mcp.projects.none-available")
            : t("common.no-data")}
        </p>
      )}
      {failed && (
        <Alert
          variant="error"
          description={t("oauth2.consent.mcp.projects.load-failed")}
          actions={
            <AlertActions>
              <AlertRetryButton
                onClick={() => void (hasMore ? loadMore() : search(query))}
              >
                {t("common.retry")}
              </AlertRetryButton>
            </AlertActions>
          }
        />
      )}
      {hasMore && !failed && (
        <Button
          type="button"
          appearance="secondary"
          size="sm"
          className="self-start"
          disabled={loadingMore}
          onClick={() => void loadMore()}
        >
          {loadingMore ? t("common.loading") : t("common.load-more")}
        </Button>
      )}
    </div>
  );
}
