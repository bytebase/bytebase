import { Check } from "lucide-react";
import { useEffect, useRef } from "react";
import { useTranslation } from "react-i18next";
import type { ProjectPickerProps } from "@/components/ProjectPicker";
import { Alert, AlertActions, AlertRetryButton } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { EllipsisText } from "@/components/ui/ellipsis-text";
import { SearchInput } from "@/components/ui/search-input";
import { getProjectName } from "@/lib/resourceName";
import type { Project } from "@/types/proto-es/v1/project_service_pb";

type Props = Pick<
  ProjectPickerProps,
  "toolbarActions" | "currentProjectName" | "onSelectProject"
> & {
  search: string;
  onSearch: (value: string) => void;
  projects: Project[];
  loading: boolean;
  fetchingMore: boolean;
  loadMore?: () => void;
  retryRecent?: () => void;
  recentOnly: boolean;
  retry?: () => void;
};

function Retry({ message, onRetry }: { message: string; onRetry: () => void }) {
  const { t } = useTranslation();
  return (
    <Alert
      variant="error"
      className="m-1"
      actions={
        <AlertActions className="touch-ui:[&_button]:hit-area touch-ui:py-1.5">
          <AlertRetryButton onClick={onRetry}>
            {t("common.retry")}
          </AlertRetryButton>
        </AlertActions>
      }
    >
      {message}
    </Alert>
  );
}

export function ProjectPickerMenu({
  toolbarActions,
  search,
  onSearch,
  projects,
  currentProjectName,
  onSelectProject,
  loading,
  fetchingMore,
  loadMore,
  retryRecent,
  recentOnly,
  retry,
}: Props) {
  const { t } = useTranslation();
  const input = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const more = useRef<HTMLButtonElement>(null);
  const query = search.trim();
  useEffect(() => {
    if (list.current) list.current.scrollTop = 0;
  }, [query]);
  useEffect(() => {
    if (
      !more.current ||
      !loadMore ||
      loading ||
      fetchingMore ||
      retry ||
      typeof IntersectionObserver === "undefined"
    )
      return;
    const observer = new IntersectionObserver(
      ([entry]) => {
        if (entry.isIntersecting) loadMore();
      },
      { root: list.current }
    );
    observer.observe(more.current);
    return () => observer.disconnect();
  }, [loading, fetchingMore, loadMore, retry]);

  const names = new Set<string>();
  const duplicates = new Set<string>();
  for (const project of projects) {
    const title = project.title || getProjectName(project.name);
    if (names.has(title)) duplicates.add(title);
    names.add(title);
  }
  function focusRow(index: number) {
    if (loading || input.current?.value.trim() !== query) return;
    if (index < 0) input.current?.focus();
    else if (index === projects.length) more.current?.focus();
    else
      list.current
        ?.querySelectorAll<HTMLButtonElement>("[data-project-option]")
        [index]?.focus();
  }
  const row = (project: Project, index: number) => {
    const current = project.name === currentProjectName;
    const id = getProjectName(project.name);
    const title = project.title || id;
    const keyword = query.toLowerCase();
    const showId =
      duplicates.has(title) ||
      (keyword &&
        !title.toLowerCase().includes(keyword) &&
        id.toLowerCase().includes(keyword));
    return (
      <Button
        key={project.name}
        type="button"
        appearance="secondary"
        data-project-option=""
        className="w-full justify-start gap-2 rounded-xs px-2 text-left text-sm font-normal text-main hover:bg-link-hover focus-visible:-outline-offset-2 max-md:min-h-11 aria-current:bg-link-hover"
        aria-current={current || undefined}
        aria-label={title}
        aria-description={id}
        onKeyDown={(event) => {
          if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
          event.preventDefault();
          focusRow(index + (event.key === "ArrowDown" ? 1 : -1));
        }}
        onClick={(event) => onSelectProject(project, event)}
      >
        <EllipsisText text={title} className="min-w-0" />
        {showId && (
          <EllipsisText
            text={id}
            className="min-w-0 max-w-[55%] font-mono text-xs text-control-light"
          />
        )}
        {current && (
          <Check
            aria-hidden="true"
            className="ml-auto size-4 shrink-0 text-accent"
          />
        )}
      </Button>
    );
  };
  return (
    <>
      <div className="field-group project-picker-search flex shrink-0 items-center gap-1 border-b border-block-border px-1 py-0.5">
        <SearchInput
          ref={input}
          wrapperClassName="min-w-0"
          className="h-9 border-none max-md:min-h-11"
          onKeyDown={(event) => {
            if (
              event.nativeEvent.isComposing ||
              !projects.length ||
              loading ||
              event.currentTarget.value.trim() !== query
            )
              return;
            if (event.key === "ArrowDown" || event.key === "ArrowUp") {
              event.preventDefault();
              focusRow(event.key === "ArrowDown" ? 0 : projects.length - 1);
            } else if (event.key === "Enter") {
              event.preventDefault();
              const first = list.current?.querySelector<HTMLButtonElement>(
                "[data-project-option]"
              );
              first?.dispatchEvent(
                new MouseEvent("click", {
                  bubbles: true,
                  ctrlKey: event.ctrlKey,
                  metaKey: event.metaKey,
                })
              );
            }
          }}
          value={search}
          aria-label={t("common.search")}
          placeholder={t("project.picker.search")}
          onChange={(event) => onSearch(event.target.value)}
        />
      </div>
      <div
        ref={list}
        className="min-h-14 max-h-[20rem] overflow-y-auto overscroll-contain max-md:max-h-80"
      >
        <div className="p-1">
          {!query && retryRecent && (
            <Retry
              message={t("project.picker.recent-error")}
              onRetry={retryRecent}
            />
          )}
          {recentOnly && retry && (
            <Retry message={t("project.picker.recent-only")} onRetry={retry} />
          )}
          <div
            role="group"
            aria-label={t("common.all-projects")}
            aria-busy={loading || fetchingMore}
          >
            {!loading && projects.map(row)}
            {loading ? (
              <div role="status" className="p-3 text-control-light">
                {t("common.loading")}
              </div>
            ) : recentOnly ? null : retry ? (
              <Retry message={t("project.picker.load-error")} onRetry={retry} />
            ) : loadMore ? (
              <Button
                ref={more}
                appearance="secondary"
                className="w-full max-md:min-h-11"
                disabled={fetchingMore}
                onClick={loadMore}
              >
                {fetchingMore ? t("common.loading") : t("common.load-more")}
              </Button>
            ) : (
              !projects.length && (
                <div className="flex flex-col items-center gap-2 p-3 text-control-light">
                  <span role="status">
                    {query
                      ? t("project.picker.no-matches")
                      : t("project.picker.no-projects")}
                  </span>
                  {query && (
                    <Button
                      appearance="outline"
                      className="touch-ui:hit-area touch-ui:my-1.5"
                      onClick={() => {
                        onSearch("");
                        input.current?.focus();
                      }}
                    >
                      {t("common.clear")}
                    </Button>
                  )}
                </div>
              )
            )}
          </div>
        </div>
      </div>
      {toolbarActions}
    </>
  );
}
