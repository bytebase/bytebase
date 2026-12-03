import { Check } from "lucide-react";
import type { MouseEvent as ReactMouseEvent, ReactNode } from "react";
import { memo, useCallback, useMemo, useRef } from "react";
import { useTranslation } from "react-i18next";
import { HighlightLabelText } from "@/components/HighlightLabelText";
import { ProjectLabel } from "@/components/ProjectLabel";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { EllipsisText } from "@/components/ui/ellipsis-text";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Tooltip } from "@/components/ui/tooltip";
import { getProjectName } from "@/lib/resourceName";
import { cn } from "@/lib/utils";
import { State } from "@/types/proto-es/v1/common_pb";
import type { Project } from "@/types/proto-es/v1/project_service_pb";

const DEFAULT_LABELS_PLACEHOLDER = "-";
const DEFAULT_LABELS_PREVIEW = 3;

export type ProjectTableSortKey = "title";
export type ProjectTableSortDirection = "asc" | "desc";

type RenderActions = (project: Project) => ReactNode;
type ProjectRowClickEvent = ReactMouseEvent<HTMLElement>;

export interface ProjectTableProps {
  /** Rows to render. */
  readonly projectList: readonly Project[];
  /**
   * When set, the row whose `name` matches gets a leading check icon (used in
   * the project switcher).
   */
  readonly currentProject?: Project;
  /** Highlight keyword for the id and title cells. */
  readonly keyword?: string;
  /**
   * Show the loading spinner row instead of `emptyContent` when there
   * are no projects.
   */
  readonly loading?: boolean;
  /**
   * Custom empty-state node. Defaults to a "No data" placeholder.
   */
  readonly emptyContent?: ReactNode;
  /** Adds a leading checkbox column. */
  readonly showSelection?: boolean;
  /** Shows the labels column. Defaults to true. */
  readonly showLabels?: boolean;
  /** Adds a dedicated state column. */
  readonly showState?: boolean;
  /**
   * When set, the trailing column renders `renderActions(project)` (typically
   * the project action dropdown).
   */
  readonly showActions?: boolean;
  readonly renderActions?: RenderActions;
  /** Currently-checked rows (selection mode). */
  readonly selectedProjectNames?: readonly string[];
  /** Selection-change callback. */
  readonly onSelectedChange?: (names: string[]) => void;
  /** Sortable title column — when active, the header shows the indicator. */
  readonly sortKey?: string | null;
  readonly sortOrder?: ProjectTableSortDirection;
  readonly onSortChange?: (key: ProjectTableSortKey) => void;
  /**
   * Click handler. Receives the original event so callers can detect
   * `ctrl`/`meta` modifiers for "open in new tab".
   */
  readonly onRowClick?: (project: Project, event: ProjectRowClickEvent) => void;
  /** Stacks the ID below the title on narrow picker surfaces. */
  readonly pickerLayout?: boolean;
  readonly className?: string;
}

/**
 * Renders the standard project listing — id / title / labels columns,
 * with optional leading current-project check, leading selection
 * checkboxes, and trailing action-dropdown slot.
 *
 * Two surfaces consume this today:
 *   - `ProjectsPage` (settings) — `showSelection` + `showActions` +
 *     server-side sort by title.
 *   - `ProjectSwitchPanel` (header popover) — `showLabels=false` +
 *     `currentProject` set to the active project.
 */
export function ProjectTable({
  projectList,
  currentProject,
  keyword = "",
  loading = false,
  emptyContent,
  showSelection = false,
  showLabels = true,
  showState = false,
  showActions = false,
  renderActions,
  selectedProjectNames = [],
  onSelectedChange,
  sortKey,
  sortOrder,
  onSortChange,
  onRowClick,
  pickerLayout = false,
  className,
}: ProjectTableProps) {
  const { t } = useTranslation();
  const showLeadingCheck = !!currentProject && !showSelection;
  const currentProjectName = currentProject?.name;
  const allSelectableNames = useMemo(
    () =>
      projectList
        .filter((p) => getProjectName(p.name) !== "default")
        .map((p) => p.name),
    [projectList]
  );
  const selectedNameSet = useMemo(
    () => new Set(selectedProjectNames),
    [selectedProjectNames]
  );
  const allSelected =
    showSelection &&
    allSelectableNames.length > 0 &&
    allSelectableNames.every((name) => selectedNameSet.has(name));

  const totalColumns =
    (showSelection || showLeadingCheck ? 1 : 0) +
    1 + // id
    1 + // title
    (showLabels ? 1 : 0) +
    (showState ? 1 : 0) +
    (showActions ? 1 : 0);

  // Use refs so per-row handlers stay stable across selection changes.
  const selectedNameSetRef = useRef(selectedNameSet);
  selectedNameSetRef.current = selectedNameSet;
  const selectedProjectNamesRef = useRef(selectedProjectNames);
  selectedProjectNamesRef.current = selectedProjectNames;
  const onSelectedChangeRef = useRef(onSelectedChange);
  onSelectedChangeRef.current = onSelectedChange;
  const onRowClickRef = useRef(onRowClick);
  onRowClickRef.current = onRowClick;
  const renderActionsRef = useRef(renderActions);
  renderActionsRef.current = renderActions;

  const handleSelectAll = useCallback(() => {
    const cb = onSelectedChangeRef.current;
    if (!cb) return;
    const everyCurrentlySelected =
      allSelectableNames.length > 0 &&
      allSelectableNames.every((name) => selectedNameSetRef.current.has(name));
    cb(everyCurrentlySelected ? [] : [...allSelectableNames]);
  }, [allSelectableNames]);

  const handleToggleRow = useCallback((name: string) => {
    const cb = onSelectedChangeRef.current;
    if (!cb) return;
    const current = selectedProjectNamesRef.current;
    const next = selectedNameSetRef.current.has(name)
      ? current.filter((n) => n !== name)
      : [...current, name];
    cb(next as string[]);
  }, []);

  const handleRowClick = useCallback(
    (project: Project, event: ProjectRowClickEvent) => {
      onRowClickRef.current?.(project, event);
    },
    []
  );

  const renderActionsStable = useCallback(
    (project: Project) => renderActionsRef.current?.(project) ?? null,
    []
  );

  return (
    <Table className={className}>
      <TableHeader>
        <TableRow className="bg-control-bg">
          {showSelection ? (
            <TableHead
              className="w-12 cursor-pointer"
              onClick={(e) => {
                e.stopPropagation();
                handleSelectAll();
              }}
            >
              <Checkbox
                checked={allSelected}
                aria-label={t("common.select-all")}
                onCheckedChange={handleSelectAll}
                onClick={(e) => e.stopPropagation()}
              />
            </TableHead>
          ) : showLeadingCheck ? (
            <TableHead className="w-8 px-2" />
          ) : null}
          <TableHead
            className={cn(
              pickerLayout ? "hidden w-2/5 sm:table-cell" : "min-w-[128px]"
            )}
          >
            {t("common.id")}
          </TableHead>
          <TableHead
            className={cn(!pickerLayout && "min-w-[200px]")}
            sortable={!!onSortChange}
            sortActive={sortKey === "title"}
            sortDir={sortOrder}
            onSort={() => onSortChange?.("title")}
          >
            {t("project.table.name")}
          </TableHead>
          {showLabels ? (
            <TableHead className="min-w-[240px] hidden md:table-cell">
              {t("common.labels")}
            </TableHead>
          ) : null}
          {showState ? (
            <TableHead className="min-w-[120px]">{t("common.state")}</TableHead>
          ) : null}
          {showActions ? <TableHead className="w-[50px]" /> : null}
        </TableRow>
      </TableHeader>
      <TableBody>
        {loading && projectList.length === 0 ? (
          <TableRow>
            <TableCell
              colSpan={totalColumns}
              className="px-4 py-8 text-center text-control-placeholder"
            >
              <div className="flex items-center justify-center gap-x-2">
                <div className="animate-spin size-4 border-2 border-accent border-t-transparent rounded-full" />
                {t("common.loading")}
              </div>
            </TableCell>
          </TableRow>
        ) : projectList.length === 0 ? (
          <TableRow>
            <TableCell
              colSpan={totalColumns}
              className="px-4 py-8 text-center text-control-placeholder"
            >
              {emptyContent ?? t("common.no-data")}
            </TableCell>
          </TableRow>
        ) : (
          projectList.map((project) => (
            <ProjectRowView
              key={project.name}
              project={project}
              isCurrent={currentProjectName === project.name}
              isSelected={selectedNameSet.has(project.name)}
              showSelection={showSelection}
              showLeadingCheck={showLeadingCheck}
              showLabels={showLabels}
              showState={showState}
              showActions={showActions}
              pickerLayout={pickerLayout}
              keyword={keyword}
              onToggleRow={handleToggleRow}
              onRowClick={onRowClick ? handleRowClick : undefined}
              renderActions={renderActionsStable}
            />
          ))
        )}
      </TableBody>
    </Table>
  );
}

interface ProjectRowViewProps {
  project: Project;
  isCurrent: boolean;
  isSelected: boolean;
  showSelection: boolean;
  showLeadingCheck: boolean;
  showLabels: boolean;
  showState: boolean;
  showActions: boolean;
  pickerLayout: boolean;
  keyword: string;
  onToggleRow: (name: string) => void;
  onRowClick?: (project: Project, event: ProjectRowClickEvent) => void;
  renderActions: (project: Project) => ReactNode;
}

const ProjectRowView = memo(function ProjectRowView({
  project,
  isCurrent,
  isSelected,
  showSelection,
  showLeadingCheck,
  showLabels,
  showState,
  showActions,
  pickerLayout,
  keyword,
  onToggleRow,
  onRowClick,
  renderActions,
}: ProjectRowViewProps) {
  const { t } = useTranslation();
  const resourceId = getProjectName(project.name);
  const isDefault = resourceId === "default";
  const titleText = project.title || resourceId;
  const titleContent = (
    <EllipsisText text={titleText} className="min-w-0">
      <HighlightLabelText text={titleText} keyword={keyword} />
    </EllipsisText>
  );
  const resourceIdContent = (
    <EllipsisText text={resourceId}>
      <HighlightLabelText text={resourceId} keyword={keyword} />
    </EllipsisText>
  );
  return (
    <TableRow
      aria-current={isCurrent ? "true" : undefined}
      className={cn(onRowClick && "cursor-pointer")}
      onClick={onRowClick ? (event) => onRowClick?.(project, event) : undefined}
    >
      {showSelection ? (
        <TableCell
          className={cn("w-12", !isDefault && "cursor-pointer")}
          onClick={(e) => {
            e.stopPropagation();
            if (isDefault) return;
            onToggleRow(project.name);
          }}
        >
          <Checkbox
            checked={isSelected}
            aria-label={t("common.select")}
            disabled={isDefault}
            onCheckedChange={() => onToggleRow(project.name)}
            onClick={(e) => e.stopPropagation()}
            className="disabled:opacity-50"
          />
        </TableCell>
      ) : showLeadingCheck ? (
        <TableCell className="w-8 px-2">
          {isCurrent ? <Check className="size-4 text-accent" /> : null}
        </TableCell>
      ) : null}
      <TableCell className={cn(pickerLayout && "hidden sm:table-cell")}>
        {resourceIdContent}
      </TableCell>
      <TableCell className={cn(pickerLayout && "min-w-0")}>
        <div className="flex items-center gap-x-2 min-w-0">
          {onRowClick ? (
            <Button
              type="button"
              appearance="secondary"
              className="h-auto min-w-0 max-w-full justify-start p-0 text-left font-normal hover:underline"
              onClick={(event) => {
                event.stopPropagation();
                onRowClick(project, event);
              }}
            >
              {titleContent}
            </Button>
          ) : (
            <ProjectLabel
              projectName={project.name}
              link
              className="min-w-0 block hover:underline"
            >
              {titleContent}
            </ProjectLabel>
          )}
          {!showState && project.state === State.DELETED ? (
            <Badge variant="warning" className="text-xs shrink-0">
              {t("common.archived")}
            </Badge>
          ) : null}
        </div>
        {pickerLayout ? (
          <div className="min-w-0 text-xs text-control-light sm:hidden">
            {resourceIdContent}
          </div>
        ) : null}
      </TableCell>
      {showLabels ? (
        <TableCell className="hidden md:table-cell">
          <LabelsCell labels={project.labels ?? {}} />
        </TableCell>
      ) : null}
      {showState ? (
        <TableCell>
          <ResourceStateBadge state={project.state} />
        </TableCell>
      ) : null}
      {showActions ? (
        <TableCell className="w-[50px]" onClick={(e) => e.stopPropagation()}>
          <div className="flex justify-end">{renderActions(project)}</div>
        </TableCell>
      ) : null}
    </TableRow>
  );
});

function ResourceStateBadge({ state }: { state: State }) {
  const { t } = useTranslation();
  if (state === State.DELETED) {
    return (
      <Badge variant="warning" className="text-xs">
        {t("common.archived")}
      </Badge>
    );
  }
  return (
    <Badge variant="success" className="text-xs">
      {t("common.active")}
    </Badge>
  );
}

/**
 * Show up to N labels inline, "..." for the rest, and a tooltip on hover that
 * lists all of them.
 */
function LabelsCell({ labels }: { labels: { [key: string]: string } }) {
  const entries = Object.entries(labels);
  if (entries.length === 0) {
    return (
      <span className="text-control-placeholder">
        {DEFAULT_LABELS_PLACEHOLDER}
      </span>
    );
  }
  const visible = entries.slice(0, DEFAULT_LABELS_PREVIEW);
  const hasMore = entries.length > DEFAULT_LABELS_PREVIEW;
  const trigger = (
    <span className="inline-flex items-center gap-x-1">
      {visible.map(([key, value]) => (
        <span
          key={key}
          className="rounded-xs bg-control-bg py-0.5 px-2 text-sm"
        >
          {key}:{value}
        </span>
      ))}
      {hasMore ? <span>…</span> : null}
    </span>
  );
  if (!hasMore) return trigger;
  return (
    <Tooltip
      content={
        <div className="text-sm flex flex-col gap-y-1">
          {entries.map(([key, value]) => (
            <div key={key}>
              {key}:{value}
            </div>
          ))}
        </div>
      }
    >
      {trigger}
    </Tooltip>
  );
}
