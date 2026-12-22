import * as stylex from "@stylexjs/stylex";
import { Loader2, Plus } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Alert, AlertActions, AlertRetryButton } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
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
import { usePaginatedSelect } from "@/hooks/usePaginatedSelect";
import { cn } from "@/lib/utils";
import { useAppStore } from "@/stores/app";
import { State } from "@/types/proto-es/v1/common_pb";
import type { Project } from "@/types/proto-es/v1/project_service_pb";
import { extractProjectResourceName, getDefaultPagination } from "@/utils";

/** What to call a project: its title, or its ID when the title is blank. */
export const mcpProjectTitle = ({ name, title }: Project) =>
  title.trim() || extractProjectResourceName(name);

/**
 * The active projects matching a query, a page at a time: all of them but the
 * default project, or, with `available`, only those MCP may reach and the
 * person can open, the default project included.
 */
export function useMCPProjectPages(available: boolean) {
  // The query `items` answers, or undefined while a new one has no answer.
  const [answered, setAnswered] = useState<string>();
  const [failed, setFailed] = useState(false);
  const fetchPage = useCallback(
    async (query: string, pageToken: string, signal: AbortSignal) => {
      setFailed(false);
      if (!pageToken) setAnswered(undefined);
      try {
        const result = await useAppStore.getState().fetchProjectList({
          signal,
          filter: { query, excludeDefault: !available, state: State.ACTIVE },
          pageSize: getDefaultPagination(),
          pageToken,
          mcpOnly: available,
        });
        if (!signal.aborted) setAnswered(query);
        return { items: result.projects, nextPageToken: result.nextPageToken };
      } catch (error) {
        if (!signal.aborted) setFailed(true);
        throw error;
      }
    },
    [available]
  );
  const pages = usePaginatedSelect({ fetchPage });
  // usePaginatedSelect keeps the rows of the previous query until the next one
  // is answered.
  const items = answered === undefined ? [] : pages.items;
  return { ...pages, items, answered, failed };
}

/** Under a list of projects: that it is loading, failed, or has more. */
export function MCPProjectPagesStatus({
  pages: { answered, failed, hasMore, loadingMore, loadMore, search },
  query,
}: {
  readonly pages: ReturnType<typeof useMCPProjectPages>;
  readonly query: string;
}) {
  const { t } = useTranslation();
  if (failed) {
    return (
      <Alert
        variant="error"
        description={t("settings.mcp.policy.projects.load-failed")}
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
    );
  }
  if (answered === undefined) {
    return (
      <Loader2
        role="status"
        aria-label={t("common.loading")}
        className="size-4 animate-spin text-control-light"
      />
    );
  }
  return hasMore ? (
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
  ) : null;
}

interface MCPProjectPickerProps {
  readonly selected: readonly string[];
  readonly onToggle: (project: Project) => void;
  readonly disabled?: boolean;
  /** Offer only the projects MCP may reach and the person can open. */
  readonly available?: boolean;
  /** At this many picks, the other projects cannot be checked. */
  readonly max?: number;
}

/** "Add projects": a panel that searches projects and checks them on or off. */
export function MCPProjectPicker({
  selected,
  onToggle,
  disabled,
  available = false,
  max = Number.POSITIVE_INFINITY,
}: MCPProjectPickerProps) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        render={
          <Button
            type="button"
            appearance="outline"
            size="sm"
            disabled={disabled}
          >
            <Plus className="size-4" />
            {t("settings.mcp.policy.projects.add")}
          </Button>
        }
      />
      <PopoverContent
        // A pick makes the page taller, which would move an absolute panel away
        // from its button.
        positionMethod="fixed"
        aria-label={t("settings.mcp.policy.projects.add")}
        className="flex max-h-(--available-height) w-80 max-w-(--available-width) flex-col gap-y-2 overflow-y-auto p-2"
      >
        <PickerPanel
          selected={selected}
          onToggle={onToggle}
          available={available}
          max={max}
        />
      </PopoverContent>
    </Popover>
  );
}

function PickerPanel({
  selected,
  onToggle,
  available,
  max,
}: Required<Omit<MCPProjectPickerProps, "disabled">>) {
  const { t } = useTranslation();
  const defaultProject = useAppStore(
    (state) => state.serverInfo?.defaultProject ?? ""
  );
  const [query, setQuery] = useState("");
  const pages = useMCPProjectPages(available);
  const { items, answered, failed, search } = pages;

  useEffect(() => {
    void search(query);
  }, [query, search]);

  // Kept out of the paged list so it always comes last, however many projects
  // are still to load.
  const pinned =
    !available && defaultProject
      ? useAppStore.getState().getProjectByName(defaultProject)
      : undefined;
  const keyword = query.trim().toLowerCase();
  const pinnedMatches =
    pinned !== undefined &&
    [pinned.title, extractProjectResourceName(pinned.name)].some((text) =>
      text.toLowerCase().includes(keyword)
    );

  const full = selected.length >= max;
  const rowStyle = stylex.props(menuRowStyle("sm"));
  const row = (project: Project) => {
    const checked = selected.includes(project.name);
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
          onCheckedChange={() => onToggle(project)}
        />
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="truncate">{mcpProjectTitle(project)}</span>
          <span className="text-xs text-control-light wrap-anywhere">
            {project.name === defaultProject
              ? t("settings.mcp.policy.projects.default-description")
              : extractProjectResourceName(project.name)}
          </span>
        </span>
      </label>
    );
  };

  return (
    <>
      <SearchInput
        value={query}
        placeholder={t("settings.mcp.policy.projects.search")}
        aria-label={t("settings.mcp.policy.projects.search")}
        onChange={(e) => setQuery(e.target.value)}
        className="h-7"
      />
      {full && (
        <p className="px-1 text-xs text-control">
          {t("settings.mcp.policy.projects.limit", { max })}
        </p>
      )}
      <div
        role="group"
        aria-label={t("settings.mcp.policy.projects.add")}
        className="flex flex-col gap-y-2"
      >
        {items.length > 0 && (
          <div className="max-h-72 overflow-y-auto">{items.map(row)}</div>
        )}
        {answered !== undefined &&
          !failed &&
          items.length === 0 &&
          !pinnedMatches && (
            <div className="flex flex-col items-center gap-y-2 px-3 py-6 text-center text-sm text-control-light">
              {available && !answered
                ? t("settings.mcp.policy.projects.none-available")
                : t("common.no-data")}
              {answered && (
                <Button
                  type="button"
                  appearance="outline"
                  size="sm"
                  onClick={() => setQuery("")}
                >
                  {t("settings.mcp.policy.projects.clear-search")}
                </Button>
              )}
            </div>
          )}
        <MCPProjectPagesStatus pages={pages} query={query} />
        {pinnedMatches && (
          <>
            {items.length > 0 && <Separator />}
            {row(pinned)}
          </>
        )}
      </div>
    </>
  );
}
