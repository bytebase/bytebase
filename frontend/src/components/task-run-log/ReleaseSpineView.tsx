import { ChevronDown, ChevronRight, Info } from "lucide-react";
import { type ReactNode, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from "@/components/ui/collapsible";
import { CopyButton } from "@/components/ui/copy-button";
import { Tooltip } from "@/components/ui/tooltip";
import { useMediaQuery } from "@/hooks/useMediaQuery";
import { cn } from "@/lib/utils";
import {
  type Task_ReleaseState,
  TaskRun_Status,
  type TaskRunLogEntry,
  type TaskRunLogEntry_Type,
} from "@/types/proto-es/v1/rollout_service_pb";
import type { Sheet } from "@/types/proto-es/v1/sheet_service_pb";
import { formatAbsoluteDateTime } from "@/utils";
import { LogRows, ROW_DIVIDER } from "./LogRows";
import {
  assignEntryKeys,
  buildReleaseSpine,
  buildRowsFromEntries,
  collectLeafSections,
  completedOneTimeError,
  countSpine,
  findFailedCommand,
  firstLineOf,
  formatEntriesDuration,
  hasError,
  isSpineItemOpenByDefault,
  SPINE_LOAD_STEP,
  type SpineCounts,
  type TaskRunLogDetailText,
  windowSpine,
} from "./model";
import type {
  LogRow,
  ReleaseSpineFile,
  SpineFileSection,
  SpineFileStatus,
  SpineItem,
  SpineLoadKey,
  SpineLoads,
  SpineWindowItem,
} from "./types";

// What a file path knows about the file when it opens the viewer.
export type ReleaseFileOpenContext =
  | {
      kind: "failed";
      error: string;
      // Byte offsets of the failed command in the file's sheet.
      range?: { start: number; end: number };
    }
  | { kind: "applied" }
  // `run` is false before the first run: no run passed over it yet.
  | { kind: "already-applied"; run: boolean }
  | { kind: "pending" }
  // Running or canceled: no settled outcome on this database.
  | { kind: "unsettled" };

// The database page's Revisions tab, which the plan page links to.
export interface RevisionsLinkTarget {
  href: string;
  database: string;
}

export type OpenReleaseFile = (
  file: ReleaseSpineFile,
  context: ReleaseFileOpenContext
) => void;

export interface ReleaseSpineViewProps {
  files: ReleaseSpineFile[];
  entries: TaskRunLogEntry[];
  // The latest run; absent before the first run.
  run?: { status: TaskRun_Status; error: string };
  state?: Task_ReleaseState;
  // The run follows an earlier run of the task (D4).
  rerun?: boolean;
  sheetsMap?: Map<string, Sheet>;
  getSectionLabel: (type: TaskRunLogEntry_Type) => string;
  detailText?: TaskRunLogDetailText;
  onOpenFile?: OpenReleaseFile;
  revisionsLink?: RevisionsLinkTarget;
  diagnosticHelp?: ReactNode;
  // The task was skipped: no file is about to apply.
  skipped?: boolean;
  // A declarative release: one file and no count line.
  declarative?: boolean;
}

const STATUS_VARIANT: Record<
  Exclude<SpineFileStatus, "pending">,
  "success" | "secondary" | "destructive" | "default"
> = {
  applied: "success",
  running: "secondary",
  failed: "destructive",
  canceled: "default",
};

// One task's per-database file state: a count line, a fold of the files the
// database already had, a section per file the run reached, task-level steps as
// siblings, the files a running or pending task will apply, and a Run failed
// section for an error no section owns. Long stretches load on demand.
export function ReleaseSpineView({
  files,
  entries,
  run,
  state,
  rerun,
  sheetsMap,
  getSectionLabel,
  detailText,
  onOpenFile,
  revisionsLink,
  diagnosticHelp,
  skipped,
  declarative = false,
}: ReleaseSpineViewProps) {
  const { t } = useTranslation();
  const spine = useMemo(
    () => buildReleaseSpine({ files, entries, run, state, rerun, declarative }),
    [files, entries, run, state, rerun, declarative]
  );
  const [loads, setLoads] = useState<SpineLoads>({});
  const items = useMemo(() => windowSpine(spine.items, loads), [spine, loads]);
  const diagnosticTarget = useMemo(
    () =>
      diagnosticHelp
        ? (spine.items.find(
            (item) => item.kind === "file" && item.status === "failed"
          ) ??
          spine.items.find((item) => item.kind === "run-failed") ??
          spine.items.find(
            (item) =>
              (item.kind === "file" || item.kind === "step") &&
              item.entries.some((entry) =>
                run?.status === TaskRun_Status.DONE
                  ? completedOneTimeError(entry)
                  : hasError(entry)
              )
          ))
        : undefined,
    [diagnosticHelp, run?.status, spine]
  );
  const counts = useMemo(
    () => countSpine(spine.items, files.length),
    [spine, files.length]
  );
  const load = (key: SpineLoadKey, rows: number) =>
    setLoads((prev) => ({ ...prev, [key]: (prev[key] ?? 0) + rows }));
  const entryKeys = useMemo(() => assignEntryKeys(entries), [entries]);
  // Below 640px the failed row opens with its statement block folded.
  const narrow = useMediaQuery(NARROW_MEDIA_QUERY);
  const running = run?.status === TaskRun_Status.RUNNING;

  // Each section's rows, built once per log change rather than per render.
  const rowsById = useMemo(() => {
    const byId = new Map<string, LogRow[]>();
    for (const item of items) {
      if (item.kind !== "file" && item.kind !== "step") continue;
      if (item.entries.length === 0) continue;
      byId.set(
        item.id,
        buildRowsFromEntries(item.entries, {
          getSectionLabel,
          entryKeys,
          sheetsMap,
          detailText,
          fileVersion: item.kind === "file" ? item.version : undefined,
          idPrefix: item.id,
          taskRunStatus: run?.status,
        })
      );
    }
    return byId;
  }, [items, getSectionLabel, entryKeys, sheetsMap, detailText, run?.status]);
  // The failed row: the one the log marks as explaining the outcome.
  const markedKeys = useMemo(
    () =>
      [...rowsById.values()]
        .flatMap((rows) => collectLeafSections(rows))
        .flatMap((section) => section.items)
        .filter((item) => item.marked)
        .map((item) => item.key),
    [rowsById]
  );

  const [overrides, setOverrides] = useState<ReadonlyMap<string, boolean>>(
    () => new Map()
  );
  const [foldOverrides, setFoldOverrides] = useState<
    ReadonlyMap<string, boolean>
  >(() => new Map());
  const effectiveFolds = useMemo(() => {
    const folds = new Map<string, boolean>(
      markedKeys.map((key) => [key, !narrow])
    );
    for (const [key, open] of foldOverrides) folds.set(key, open);
    return folds;
  }, [markedKeys, narrow, foldOverrides]);
  const isOpen = (id: string, item: SpineItem) =>
    overrides.get(id) ?? isSpineItemOpenByDefault(item);
  const toggle = (id: string, item: SpineItem) =>
    setOverrides((prev) => new Map(prev).set(id, !isOpen(id, item)));
  // As in the UIOps log: only the rows that hold an error start open.
  const errorRowIds = useMemo(
    () =>
      new Set(
        [...rowsById.values()].flatMap((rows) =>
          rows
            .filter((row) => row.kind === "section" && row.status === "error")
            .map((row) => row.id)
        )
      ),
    [rowsById]
  );
  // Literal keys, so the locale scanner sees each one.
  const statusLabel = (status: Exclude<SpineFileStatus, "pending">) => {
    switch (status) {
      case "applied":
        return t("task-run.spine.status.applied");
      case "running":
        return t("task-run.spine.status.running");
      case "failed":
        return t("task-run.spine.status.failed");
      case "canceled":
        return t("task-run.spine.status.canceled");
    }
  };
  // The tooltip naming the deleted revision, for a version that runs again.
  const deletedNote = (section: SpineFileSection) => {
    const deleted = section.revisionDeleted;
    if (!deleted) return undefined;
    if (deleted.afterRolloutCreation) {
      return t("task-run.spine.revision-deleted-after-rollout");
    }
    return t("task-run.spine.revision-deleted", {
      date: deleted.time
        ? formatAbsoluteDateTime(Number(deleted.time.seconds) * 1000)
        : "",
      user: deleted.deleter.replace(/^users\//, ""),
    });
  };

  const renderRows = (id: string) => {
    const rows = rowsById.get(id);
    if (!rows) return null;
    return (
      <LogRows
        rows={rows}
        indent
        running={running}
        isRowExpanded={(rowId) =>
          overrides.get(rowId) ?? errorRowIds.has(rowId)
        }
        onToggleRow={(rowId) =>
          setOverrides((prev) =>
            new Map(prev).set(
              rowId,
              !(prev.get(rowId) ?? errorRowIds.has(rowId))
            )
          )
        }
        foldOverrides={effectiveFolds}
        onFoldChange={(key, open) =>
          setFoldOverrides((prev) => new Map(prev).set(key, open))
        }
      />
    );
  };

  const openContextOf = (section: SpineFileSection): ReleaseFileOpenContext => {
    switch (section.status) {
      case "failed": {
        const failed = findFailedCommand(section.entries);
        return {
          kind: "failed",
          error: failed?.error || section.error || "",
          range: failed?.range,
        };
      }
      case "applied":
        return { kind: "applied" };
      case "pending":
        return { kind: "pending" };
      default:
        // A running or canceled file has no settled outcome to state.
        return { kind: "unsettled" };
    }
  };

  const renderFile = (section: SpineFileSection) => {
    const file = { version: section.version, path: section.path };
    const note = deletedNote(section);
    const help = diagnosticTarget === section ? diagnosticHelp : undefined;
    // Below 640px the path takes a second line. A help button needs the
    // room, and a declarative release's long version leaves the path none.
    const stacked = Boolean(help) || declarative;
    const pathLink = (
      <span
        className={cn(
          "flex min-w-0 items-center gap-x-1",
          stacked && "col-start-1 row-start-2 items-start sm:items-center"
        )}
      >
        <FilePath
          label={section.path || section.version}
          wrap={stacked}
          onOpen={
            onOpenFile
              ? () => onOpenFile(file, openContextOf(section))
              : undefined
          }
        />
        {section.path ? (
          <CopyButton
            content={section.path}
            label={t("common.copy-file-path")}
          />
        ) : null}
      </span>
    );
    if (section.status === "pending") {
      return (
        <div
          key={section.id}
          className={cn(ROW_DIVIDER, "flex items-center gap-x-2 px-3 py-1.5")}
          data-testid={`spine-file-${section.version}`}
        >
          <span className="w-3.5 shrink-0" />
          <span className="shrink-0 tabular-nums text-control-light">
            {section.version}
          </span>
          {pathLink}
          <span className="flex-1" />
          <Badge>
            {skipped
              ? t("task-run.spine.not-applied")
              : note
                ? t("task-run.spine.will-apply-again")
                : t("task-run.spine.will-apply")}
            {note ? <RevisionDeletedInfo text={note} /> : null}
          </Badge>
        </div>
      );
    }
    const open = isOpen(section.id, section);
    const duration = formatEntriesDuration(section.entries);
    const identity = (
      <>
        <CollapsibleTrigger
          className="w-auto shrink-0"
          data-testid={`spine-file-${section.version}`}
        >
          <Chevron open={open} />
          <span className="tabular-nums text-control">{section.version}</span>
          <Badge
            variant={
              section.upToDate ? "default" : STATUS_VARIANT[section.status]
            }
          >
            {section.upToDate
              ? t("task-run.spine.status.up-to-date")
              : note && section.status === "applied"
                ? t("task-run.spine.status.applied-again")
                : statusLabel(section.status)}
          </Badge>
        </CollapsibleTrigger>
        {/* Outside the toggle: a focusable icon cannot nest in a button. */}
        {note ? <RevisionDeletedInfo text={note} /> : null}
      </>
    );
    return (
      <Collapsible
        key={section.id}
        open={open}
        onOpenChange={() => toggle(section.id, section)}
        className={ROW_DIVIDER}
      >
        <div
          className={cn(
            "flex items-center gap-x-2 px-3 py-1.5",
            stacked && "grid grid-cols-[minmax(0,1fr)_auto] gap-y-1 sm:flex"
          )}
          data-testid={`spine-file-${section.version}-row`}
        >
          {stacked ? (
            <div className="col-start-1 row-start-1 flex min-w-0 items-center gap-x-2 sm:shrink-0">
              {identity}
            </div>
          ) : (
            identity
          )}
          {pathLink}
          <span className={cn("flex-1", stacked && "hidden sm:block")} />
          {help ? (
            <div className="col-start-2 row-start-1 shrink-0 justify-self-end font-sans">
              {help}
            </div>
          ) : null}
          {duration ? (
            <span
              className={cn(
                "shrink-0 tabular-nums text-control-light",
                stacked &&
                  "col-start-2 row-start-2 self-start justify-self-end sm:self-auto"
              )}
            >
              {duration}
            </span>
          ) : null}
        </div>
        {!open && section.status === "failed" && section.error ? (
          <div
            className="truncate px-9 pb-1.5 text-error"
            data-testid={`spine-file-${section.version}-error`}
          >
            {firstLineOf(section.error)}
          </div>
        ) : null}
        <CollapsiblePanel data-testid={`spine-file-${section.version}-content`}>
          {section.noStatement ? (
            <div className="px-9 py-1.5">
              <div className="text-control-light">
                {t("task-run.spine.no-statement")}
              </div>
              <div className="whitespace-pre-wrap text-error">
                {section.error}
              </div>
            </div>
          ) : null}
          {renderRows(section.id)}
        </CollapsiblePanel>
      </Collapsible>
    );
  };

  const fold = (
    id: string,
    label: ReactNode,
    children: ReactNode,
    item: SpineItem,
    testId?: string
  ) => {
    const open = isOpen(id, item);
    const help = diagnosticTarget === item ? diagnosticHelp : undefined;
    const trigger = (
      <CollapsibleTrigger
        className={cn(TRIGGER_ROW, help && "min-w-0 flex-1")}
        data-testid={testId}
      >
        <Chevron open={open} />
        {label}
      </CollapsibleTrigger>
    );
    return (
      <Collapsible
        key={id}
        open={open}
        onOpenChange={() => toggle(id, item)}
        className={ROW_DIVIDER}
      >
        {help ? (
          <div className="flex items-center gap-x-2">
            {trigger}
            <div className="shrink-0 pr-3 font-sans">{help}</div>
          </div>
        ) : (
          trigger
        )}
        <CollapsiblePanel>{children}</CollapsiblePanel>
      </Collapsible>
    );
  };

  const renderRunFailure = (error: string, help?: ReactNode) => (
    <div
      key="run-failed"
      className={cn(ROW_DIVIDER, "px-3 py-1.5")}
      data-testid="spine-run-failed"
    >
      <div className="flex items-center gap-x-2">
        <ChevronDown className="size-3.5 shrink-0 text-control-placeholder" />
        <span className="text-control">{t("task-run.spine.run-failed")}</span>
        {help ? <div className="ml-auto shrink-0 font-sans">{help}</div> : null}
      </div>
      {error ? (
        <div className="whitespace-pre-wrap break-words px-6 pt-1 text-error">
          {error}
        </div>
      ) : null}
    </div>
  );

  const renderItem = (item: SpineWindowItem): ReactNode => {
    switch (item.kind) {
      case "applied-earlier": {
        const open = isOpen(ALREADY_APPLIED_ID, item);
        return (
          <Collapsible
            key={ALREADY_APPLIED_ID}
            open={open}
            onOpenChange={() => toggle(ALREADY_APPLIED_ID, item)}
            className={ROW_DIVIDER}
          >
            <CollapsibleTrigger
              className={cn(TRIGGER_ROW, "font-sans")}
              data-testid="spine-already-applied"
            >
              <Chevron open={open} />
              {t("task-run.spine.already-applied", {
                count: item.files.length,
              })}
            </CollapsibleTrigger>
            {/* A recessed panel with a guide line down from the caret: its
                edge ends the list, so the first file to apply never reads as
                one more row of it. */}
            <CollapsiblePanel
              className="bg-control-bg py-1"
              data-testid="spine-already-applied-files"
            >
              <div className="ml-4.5 border-l border-control-border">
                {item.files.map((file) => (
                  <div
                    key={file.version}
                    className="flex items-center gap-x-2 py-1 pr-3 pl-4.5"
                    data-testid="spine-already-applied-row"
                  >
                    <span className="shrink-0 tabular-nums text-control-placeholder">
                      {file.version}
                    </span>
                    <span className="flex min-w-0 items-center gap-x-1">
                      <FilePath
                        label={file.path || file.version}
                        onOpen={
                          onOpenFile
                            ? () =>
                                onOpenFile(file, {
                                  kind: "already-applied",
                                  run: run !== undefined,
                                })
                            : undefined
                        }
                      />
                      {file.path ? (
                        <CopyButton
                          content={file.path}
                          label={t("common.copy-file-path")}
                        />
                      ) : null}
                    </span>
                  </div>
                ))}
              </div>
            </CollapsiblePanel>
          </Collapsible>
        );
      }
      case "load":
        return (
          <LoadRow
            key={`load-${item.key}`}
            labelFor={(rows) => loadLabel(item.key, item.more, rows)}
            count={item.count}
            loadKey={item.key}
            onLoad={(rows) => load(item.key, rows)}
          />
        );
      case "file":
        return renderFile(item);
      case "step": {
        const duration = formatEntriesDuration(item.entries);
        return fold(
          item.id,
          <>
            <span className="text-control">{getSectionLabel(item.type)}</span>
            <span className="flex-1" />
            {duration ? <span className="tabular-nums">{duration}</span> : null}
          </>,
          renderRows(item.id),
          item
        );
      }
      case "run-failed":
        return renderRunFailure(
          item.error,
          diagnosticTarget === item ? diagnosticHelp : undefined
        );
    }
  };

  // Literal keys, so the locale scanner sees each one.
  const loadLabel = (key: SpineLoadKey, more: boolean, count: number) => {
    switch (key) {
      case "applied":
        return more
          ? t("task-run.spine.load.more-applied", { count })
          : t("task-run.spine.load.applied", { count });
      case "pending":
        return more
          ? t("task-run.spine.load.more-pending", { count })
          : t("task-run.spine.load.pending", { count });
      case "files":
        return more
          ? t("task-run.spine.load.more-files", { count })
          : t("task-run.spine.load.files", { count });
    }
  };

  if (items.length === 0 && !diagnosticHelp) return null;
  const showFailedFallback =
    diagnosticHelp &&
    !diagnosticTarget &&
    run?.status === TaskRun_Status.FAILED;
  // Applied files can be windowed even when they hold a nonfatal step error.
  const showWindowedHelp =
    diagnosticHelp &&
    diagnosticTarget &&
    !items.some((item) => item === diagnosticTarget);
  return (
    <div
      className="flex w-full flex-col gap-y-1.5 text-xs"
      data-testid="release-spine"
    >
      {declarative ? null : (
        <div className="text-control-light" data-testid="spine-count">
          {countLine(counts, t)}
        </div>
      )}
      <div className="w-full overflow-hidden rounded-sm border border-block-border bg-control-bg/50 font-mono">
        {items.map(renderItem)}
        {showFailedFallback
          ? renderRunFailure(run?.error ?? "", diagnosticHelp)
          : null}
      </div>
      {showWindowedHelp ? (
        <div className="flex justify-end">{diagnosticHelp}</div>
      ) : null}
      {/* Each file writes its revision when it commits, so a run that failed
          after applying a file already has revisions to show. */}
      {revisionsLink &&
      (run?.status === TaskRun_Status.DONE || counts.applied > 0) ? (
        <RevisionsLink target={revisionsLink} />
      ) : null}
    </div>
  );
}

export function RevisionsLink({ target }: { target: RevisionsLinkTarget }) {
  const { t } = useTranslation();
  return (
    <a
      className="self-start pt-1.5 text-sm text-accent hover:underline"
      href={target.href}
    >
      {t("task-run.spine.revisions-on", { database: target.database })}
    </a>
  );
}

// "60 files · 29 applied · 1 running · 30 pending": only the states present.
function countLine(
  counts: SpineCounts,
  t: ReturnType<typeof useTranslation>["t"]
): string {
  const parts = [t("task-run.spine.count.files", { count: counts.files })];
  if (counts.applied > 0)
    parts.push(t("task-run.spine.count.applied", { count: counts.applied }));
  if (counts.running > 0)
    parts.push(t("task-run.spine.count.running", { count: counts.running }));
  if (counts.failed > 0)
    parts.push(t("task-run.spine.count.failed", { count: counts.failed }));
  if (counts.canceled > 0)
    parts.push(t("task-run.spine.count.canceled", { count: counts.canceled }));
  if (counts.pending > 0)
    parts.push(t("task-run.spine.count.pending", { count: counts.pending }));
  if (counts.appliedEarlier > 0)
    parts.push(
      t("task-run.spine.count.already-applied", {
        count: counts.appliedEarlier,
      })
    );
  return parts.join(" · ");
}

// A hidden stretch: one row that loads it, or past SPINE_LOAD_STEP rows, a
// row with "Load N more" and "Load all".
function LoadRow({
  labelFor,
  count,
  loadKey,
  onLoad,
}: {
  labelFor: (rows: number) => string;
  count: number;
  loadKey: SpineLoadKey;
  onLoad: (rows: number) => void;
}) {
  const { t } = useTranslation();
  if (count <= SPINE_LOAD_STEP) {
    return (
      <Button
        type="button"
        appearance="secondary"
        size="sm"
        className={cn(LOAD_ROW, "font-sans")}
        data-testid={`spine-load-${loadKey}`}
        onClick={() => onLoad(count)}
      >
        {labelFor(count)}
      </Button>
    );
  }
  return (
    <div
      className={cn(
        LOAD_ROW,
        "flex items-center justify-center gap-x-4 font-sans"
      )}
      data-testid={`spine-load-${loadKey}`}
    >
      <Button
        type="button"
        appearance="link"
        size="sm"
        className="h-auto p-0 text-xs"
        onClick={() => onLoad(SPINE_LOAD_STEP)}
      >
        {labelFor(SPINE_LOAD_STEP)}
      </Button>
      <Button
        type="button"
        appearance="link"
        size="sm"
        className="h-auto p-0 text-xs"
        onClick={() => onLoad(count)}
      >
        {t("task-run.spine.load.all", { count })}
      </Button>
    </div>
  );
}

const NARROW_MEDIA_QUERY = "(max-width: 639px)";
const ALREADY_APPLIED_ID = "already-applied";
const LOAD_ROW = cn(
  ROW_DIVIDER,
  "h-auto w-full rounded-none py-1.5 text-xs text-accent hover:bg-control-bg-hover"
);
const TRIGGER_ROW =
  "w-full justify-start bg-background px-3 py-1.5 text-control-light hover:bg-control-bg";

// A path opens the file viewer; where there is none it is plain text.
function FilePath({
  label,
  onOpen,
  wrap,
}: {
  label: string;
  onOpen?: () => void;
  wrap?: boolean;
}) {
  const textClass = wrap
    ? "whitespace-normal wrap-anywhere sm:truncate"
    : "truncate";
  if (!onOpen) {
    return (
      <span className={cn("min-w-0 font-mono text-xs", textClass)}>
        {label}
      </span>
    );
  }
  return (
    <Button
      type="button"
      appearance="link"
      size="sm"
      className={cn("h-auto min-w-0 p-0 font-mono text-xs", textClass)}
      onClick={onOpen}
    >
      {label}
    </Button>
  );
}

function Chevron({ open }: { open: boolean }) {
  return (
    <ChevronRight
      className={cn(
        "size-3.5 shrink-0 text-control-placeholder transition-transform",
        open && "rotate-90"
      )}
    />
  );
}

// Who deleted the revision and when: on hover or keyboard focus, so the chip
// stays one short line and the path keeps its width.
function RevisionDeletedInfo({ text }: { text: string }) {
  return (
    <Tooltip
      content={text}
      render={
        <span
          aria-label={text}
          className="inline-flex cursor-help rounded-xs outline-none focus-visible:ring-2 focus-visible:ring-accent"
          data-testid="spine-revision-deleted-info"
          role="img"
          tabIndex={0}
        />
      }
    >
      <Info className="size-3.5 text-control-light" />
    </Tooltip>
  );
}
