import { Check } from "lucide-react";
import { useEffect, useRef } from "react";
import { useTranslation } from "react-i18next";
import type { ProjectPickerProps } from "@/components/ProjectPicker";
import { Alert, AlertActions, AlertRetryButton } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { SearchInput } from "@/components/ui/search-input";
import { SegmentedControl } from "@/components/ui/segmented-control";
import { getProjectName } from "@/lib/resourceName";
import type { Project } from "@/types/proto-es/v1/project_service_pb";

type Props = Pick<
  ProjectPickerProps,
  "toolbarActions" | "currentProjectName" | "onSelectProject"
> & {
  tab: "recent" | "all";
  onSelectTab: (tab: "recent" | "all") => void;
  hasRecent: boolean;
  total?: number;
  search: string;
  onSearch: (value: string) => void;
  projects: Project[];
  loading: boolean;
  fetchingMore: boolean;
  loadMore?: () => void;
  retryRecent?: () => void;
  retry?: () => void;
};

function Retry({ message, onRetry }: { message: string; onRetry: () => void }) {
  const { t } = useTranslation();
  return (
    <Alert
      variant="error"
      className="m-1"
      actions={
        <AlertActions className="max-md:[&_button]:min-h-11">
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
  tab,
  onSelectTab,
  hasRecent,
  total,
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
  retry,
}: Props) {
  const { t } = useTranslation();
  const input = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const more = useRef<HTMLButtonElement>(null);
  const query = search.trim();
  useEffect(() => {
    if (list.current) list.current.scrollTop = 0;
  }, [query, tab]);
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

  const row = (project: Project) => {
    const current = project.name === currentProjectName;
    const id = getProjectName(project.name);
    return (
      <Button
        key={project.name}
        type="button"
        appearance="secondary"
        className="flex h-auto w-full justify-start gap-2 rounded-xs px-2.5 py-1.5 text-left text-main hover:bg-link-hover max-md:min-h-14"
        aria-current={current || undefined}
        aria-label={project.title || id}
        aria-description={id}
        onClick={(event) => onSelectProject(project, event)}
      >
        <span className="min-w-0 flex-1">
          <span className="block whitespace-normal wrap-anywhere font-medium">
            {project.title || id}
          </span>
          <span
            title={id}
            className="block truncate font-mono text-xs font-normal text-control-light"
          >
            {id}
          </span>
        </span>
        {current && (
          <Check aria-hidden="true" className="size-4 shrink-0 text-accent" />
        )}
      </Button>
    );
  };
  const allLabel = t("common.all-projects");
  const allWithCount = total ? `${allLabel} (${total})` : allLabel;
  return (
    <>
      <div className="field-group project-picker-search flex shrink-0 items-center gap-1 border-b border-block-border px-1 py-0.5">
        <SearchInput
          ref={input}
          wrapperClassName="min-w-0"
          className="h-10 border-none max-md:min-h-11"
          value={search}
          aria-label={t("common.search")}
          placeholder={t("project.picker.search")}
          onChange={(event) => onSearch(event.target.value)}
        />
        {toolbarActions && (
          <div className="border-l border-block-border pl-1">
            {toolbarActions}
          </div>
        )}
      </div>
      {!query && (
        <div className="shrink-0 px-3.5 pb-1 pt-2">
          {hasRecent ? (
            <SegmentedControl
              ariaLabel={t("project.select")}
              className="max-md:[&>label]:min-h-11! max-md:[&>label]:min-w-11"
              value={tab}
              options={[
                { value: "recent", label: t("common.recent") },
                { value: "all", label: allWithCount },
              ]}
              onValueChange={onSelectTab}
            />
          ) : (
            <div className="text-xs font-medium text-control-light">
              {allWithCount}
            </div>
          )}
        </div>
      )}
      <div
        ref={list}
        className="min-h-14 max-h-[17rem] overflow-y-auto overscroll-contain max-md:max-h-80"
      >
        <div className="p-1">
          {!query && retryRecent && (
            <Retry
              message={t("project.picker.recent-error")}
              onRetry={retryRecent}
            />
          )}
          <div
            role="group"
            aria-label={tab === "recent" ? t("common.recent") : allLabel}
            aria-busy={loading || fetchingMore}
          >
            {!loading && projects.map(row)}
            {loading ? (
              <div role="status" className="p-3 text-control-light">
                {t("common.loading")}
              </div>
            ) : retry ? (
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
                      className="max-md:min-h-11 max-md:min-w-11"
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
    </>
  );
}
