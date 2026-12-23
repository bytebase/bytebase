import {
  Ban,
  CircleCheck,
  CircleDashed,
  GitBranch,
  LoaderCircle,
  RotateCw,
} from "lucide-react";
import { useId, useState } from "react";
import { useTranslation } from "react-i18next";
import { Alert, AlertActions, AlertRetryButton } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { SearchInput } from "@/components/ui/search-input";
import { SegmentedControl } from "@/components/ui/segmented-control";
import {
  Table,
  TableBody,
  TableCell,
  TableEmptyView,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Tooltip } from "@/components/ui/tooltip";
import { cn } from "@/lib/utils";
import type { NeonBranch } from "@/types/proto-es/v1/instance_service_pb";
import { NeonWarning } from "./NeonWarning";
import {
  branchAvailable,
  branchKey,
  formatClock,
  type NeonImportDraft,
  type NeonRequestFailure,
  neonLimitWarning,
  neonReasonText,
  statusReason,
} from "./neon-import";

export type NeonProjectFailure = {
  projectId: string;
  reason: string;
  message: string;
  retrying: boolean;
};

export type NeonDiscoveryStatus = {
  // False until a first page has been applied to the list.
  started: boolean;
  loading: boolean;
  complete: boolean;
  pageFailure?: NeonRequestFailure;
  retryInSeconds: number;
  // When Neon allows the next page request, while that is still ahead.
  retryAt?: number;
};

const checkedState = (selected: number, total: number) =>
  selected === 0 ? false : selected === total ? true : "indeterminate";

const COLUMN_COUNT = 6;

// Widens a table checkbox's tap target to about 44px without moving it.
export const CHECKBOX_HIT_AREA =
  "relative after:absolute after:-inset-x-3.5 after:-inset-y-3 after:content-['']";
export const CHECKBOX_HIT_AREA_DENSE =
  "relative after:absolute after:-inset-x-3.5 after:-inset-y-2 after:content-['']";

export const NEON_CHILD_ROW_CLASS =
  "data-[state=selected]:!bg-accent/5 data-[state=selected]:hover:!bg-accent/10";

export function NeonSelectStep({
  drafts,
  status,
  failures,
  capacity,
  activationLimited = false,
  onSelect,
  onLoadMore,
  onLoadAll,
  onRetryProject,
  onRestart,
}: {
  drafts: readonly NeonImportDraft[];
  status: NeonDiscoveryStatus;
  failures: readonly NeonProjectFailure[];
  // The number of instances the workspace can still add; undefined is no limit.
  capacity?: number;
  activationLimited?: boolean;
  onSelect: (keys: readonly string[], selected: boolean) => void;
  onLoadMore: () => void;
  onLoadAll: () => void;
  onRetryProject: (projectId: string) => void;
  onRestart: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const [view, setView] = useState<"loaded" | "selected">("loaded");
  const [filter, setFilter] = useState("");

  const selectedCount = drafts.filter((row) => row.selected).length;

  // Filtering before every page is loaded would hide Neon projects that have
  // not been returned yet behind what looks like a complete search.
  const query = status.complete ? filter.trim().toLowerCase() : "";
  const shown = drafts.filter(
    (row) =>
      (view === "loaded" || row.selected) &&
      (!query ||
        [
          row.branch.projectTitle,
          row.branch.projectId,
          row.branch.branchTitle,
          row.branch.branchId,
        ]
          .join(" ")
          .toLowerCase()
          .includes(query))
  );

  const shownAvailable = shown.filter((row) => branchAvailable(row.branch));
  const shownSelected = shownAvailable.filter((row) => row.selected).length;
  const allSelected =
    shownAvailable.length > 0 && shownSelected === shownAvailable.length;
  const overLimit =
    capacity === undefined ? 0 : Math.max(0, selectedCount - capacity);

  const neonProjects = (count: number) =>
    t("instance.neon.count.neon-projects", { count });

  const selectAllLabel = !status.started
    ? t("instance.neon.select.select-all-label")
    : view === "selected"
      ? t("instance.neon.select.selected-shown", {
          count: shownAvailable.length,
        })
      : shownAvailable.length === 0
        ? ""
        : query
          ? allSelected
            ? t("instance.neon.select.all-selected-matching", {
                count: shownAvailable.length,
              })
            : t("instance.neon.select.select-all-matching", {
                count: shownAvailable.length,
              })
          : allSelected
            ? t("instance.neon.select.all-selected", {
                count: shownAvailable.length,
              })
            : t("instance.neon.select.select-all", {
                count: shownAvailable.length,
              });

  const unavailableReason = (branch: NeonBranch) =>
    branch.discoveryError
      ? neonReasonText(
          t,
          statusReason(branch.discoveryError),
          t("instance.neon.reason.inspection-failed")
        )
      : t("instance.neon.reason.no-databases");

  const pageFailureText = (failure: NeonRequestFailure, retryAt?: number) => {
    switch (failure.kind) {
      case "rate-limited":
        return [
          t("instance.neon.select.page-error-rate"),
          retryAt !== undefined && retryAt > Date.now()
            ? t("instance.neon.select.page-error-retry-in", {
                time: formatClock(new Date(retryAt)),
              })
            : t("instance.neon.select.page-error-retry-now"),
        ].join(" ");
      case "unavailable":
        return t("instance.neon.select.page-error-unavailable");
      case "key-invalid":
        return t("instance.neon.select.page-error-key");
      case "token-invalid":
        return t("instance.neon.select.page-error-token");
      default:
        return failure.message || t("instance.neon.connect.error.other-body");
    }
  };

  return (
    <div className="flex w-full flex-col gap-4">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <SegmentedControl
          size="sm"
          appearance="soft"
          ariaLabel={t("instance.neon.select.view-label")}
          value={view}
          onValueChange={setView}
          options={[
            {
              value: "loaded",
              label: (
                <span className="px-2 text-xs font-medium tabular-nums">
                  {t("instance.neon.select.view-loaded", {
                    count: drafts.length,
                  })}
                </span>
              ),
            },
            {
              value: "selected",
              label: (
                <span className="px-2 text-xs font-medium tabular-nums">
                  {t("instance.neon.select.view-selected", {
                    count: selectedCount,
                  })}
                </span>
              ),
            },
          ]}
        />
        <SearchInput
          size="sm"
          wrapperClassName="w-56 max-w-full flex-none"
          aria-label={t("instance.neon.select.filter-label")}
          placeholder={t("instance.neon.select.filter-placeholder")}
          disabled={!status.complete}
          value={filter}
          onChange={(event) => setFilter(event.target.value)}
        />
        {!status.complete && (
          <span className="text-xs leading-4 text-control-light">
            {t("instance.neon.select.filter-locked")}
          </span>
        )}
        <Tooltip
          content={t("instance.neon.select.restart-help")}
          render={<span className="ml-auto inline-flex" />}
        >
          <Button
            appearance="secondary"
            size="sm"
            disabled={status.loading}
            onClick={onRestart}
          >
            <RotateCw className="size-3.5" aria-hidden="true" />
            {t("instance.neon.select.restart")}
          </Button>
        </Tooltip>
      </div>

      <div
        role="status"
        className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs leading-4 tabular-nums text-control-light"
      >
        {!status.started ? (
          <span className="inline-flex items-center gap-1.5">
            <LoaderCircle
              className="size-4 motion-safe:animate-spin"
              aria-hidden="true"
            />
            {t("instance.neon.select.status.listing")}
          </span>
        ) : status.complete ? (
          <span className="inline-flex items-center gap-1.5 text-main">
            {failures.length === 0 && (
              <CircleCheck className="size-4 text-success" aria-hidden="true" />
            )}
            {t("instance.neon.select.status.complete", {
              projects: neonProjects(drafts.length),
            })}
          </span>
        ) : (
          <span className="inline-flex items-center gap-1.5 text-main">
            <CircleDashed
              className="size-4 text-control-light"
              aria-hidden="true"
            />
            {t("instance.neon.select.status.partial", {
              projects: neonProjects(drafts.length),
            })}
          </span>
        )}
        {failures.length > 0 && (
          <span className="text-warning-hover">
            {t("instance.neon.select.status.failed-projects", {
              count: failures.length,
            })}
          </span>
        )}
      </div>

      {capacity === 0 ? (
        <Alert variant="error" {...neonLimitWarning(t, activationLimited)} />
      ) : (
        overLimit > 0 &&
        capacity !== undefined && (
          <Alert
            variant="error"
            title={t("instance.neon.select.over-limit-title", {
              projects: neonProjects(selectedCount),
              instances: t("instance.neon.count.more-instances", {
                count: capacity,
              }),
            })}
            description={[
              t("instance.neon.select.over-limit-body", {
                projects: neonProjects(overLimit),
              }),
              activationLimited && t("subscription.usage.free-activations"),
            ]
              .filter(Boolean)
              .join(" ")}
          />
        )
      )}

      <div className="overflow-x-auto rounded-sm border border-block-border">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className="w-10">
                {status.started && (
                  <Checkbox
                    className={CHECKBOX_HIT_AREA_DENSE}
                    aria-label={
                      view === "selected"
                        ? t("instance.neon.select.deselect-shown")
                        : selectAllLabel ||
                          t("instance.neon.select.select-all-label")
                    }
                    checked={checkedState(shownSelected, shownAvailable.length)}
                    disabled={shownAvailable.length === 0}
                    onCheckedChange={(checked) =>
                      onSelect(
                        shownAvailable.map((row) => branchKey(row.branch)),
                        checked
                      )
                    }
                  />
                )}
              </TableHead>
              <TableHead>
                <span>{t("instance.neon.select.col.project")}</span>
                {status.started && selectAllLabel && (
                  <span className="ml-2 text-xs font-normal tabular-nums text-control-light">
                    {selectAllLabel}
                  </span>
                )}
              </TableHead>
              <TableHead className="hidden whitespace-nowrap sm:table-cell">
                {t("instance.neon.select.col.default-branch")}
              </TableHead>
              <TableHead className="hidden whitespace-nowrap md:table-cell">
                {t("instance.neon.select.col.databases")}
              </TableHead>
              <TableHead className="hidden whitespace-nowrap lg:table-cell">
                {t("instance.neon.select.col.roles")}
              </TableHead>
              <TableHead className="hidden whitespace-nowrap sm:table-cell">
                {t("common.status")}
              </TableHead>
            </TableRow>
          </TableHeader>

          {!status.started && (
            <TableBody striped={false} aria-hidden="true">
              {Array.from({ length: 6 }, (_, index) => (
                <TableRow key={index}>
                  <TableCell>
                    <div className="size-4 rounded-sm bg-control-bg" />
                  </TableCell>
                  <TableCell>
                    <div className="h-4 w-40 max-w-full rounded-xs bg-control-bg" />
                    <div className="mt-1.5 h-3 w-48 max-w-full rounded-xs bg-control-bg" />
                  </TableCell>
                  <TableCell className="hidden sm:table-cell">
                    <div className="h-4 w-20 rounded-xs bg-control-bg" />
                  </TableCell>
                  <TableCell className="hidden md:table-cell">
                    <div className="h-4 w-32 rounded-xs bg-control-bg" />
                  </TableCell>
                  <TableCell className="hidden lg:table-cell">
                    <div className="h-4 w-32 rounded-xs bg-control-bg" />
                  </TableCell>
                  <TableCell className="hidden sm:table-cell">
                    <div className="h-4 w-16 rounded-xs bg-control-bg" />
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          )}

          {failures.length > 0 && (
            <TableBody striped={false}>
              {failures.map((failure) => (
                <TableRow key={failure.projectId}>
                  <TableCell colSpan={COLUMN_COUNT}>
                    <Alert
                      variant="error"
                      title={t("instance.neon.select.project-failed", {
                        id: failure.projectId,
                      })}
                      description={neonReasonText(
                        t,
                        failure.reason,
                        failure.message
                      )}
                      actions={
                        <AlertActions>
                          <AlertRetryButton
                            aria-label={t(
                              "instance.neon.select.retry-project",
                              {
                                id: failure.projectId,
                              }
                            )}
                            aria-busy={failure.retrying}
                            disabled={failure.retrying}
                            onClick={() => onRetryProject(failure.projectId)}
                          >
                            {failure.retrying
                              ? t("instance.neon.select.retrying")
                              : t("instance.neon.select.retry")}
                          </AlertRetryButton>
                        </AlertActions>
                      }
                    />
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          )}

          {shown.length > 0 && (
            <TableBody striped={false}>
              {shown.map((row) => {
                const { branch } = row;
                const available = branchAvailable(branch);
                const checkboxId = `${id}-${branchKey(branch)}`;
                const branchName = branch.branchTitle || branch.branchId;
                return (
                  <TableRow
                    key={branchKey(branch)}
                    className={NEON_CHILD_ROW_CLASS}
                    data-state={row.selected ? "selected" : undefined}
                  >
                    <TableCell className="align-top">
                      <Checkbox
                        id={checkboxId}
                        className={CHECKBOX_HIT_AREA}
                        aria-label={t("instance.neon.select.row-select-label", {
                          name: row.title,
                        })}
                        checked={row.selected}
                        disabled={!available}
                        onCheckedChange={(checked) =>
                          onSelect([branchKey(branch)], checked)
                        }
                      />
                    </TableCell>
                    <TableCell className="w-full max-w-0 align-top">
                      <label
                        htmlFor={checkboxId}
                        className={cn("block", available && "cursor-pointer")}
                      >
                        <div
                          className={cn(
                            "truncate font-medium",
                            available ? "text-main" : "text-control-light"
                          )}
                        >
                          {branch.projectTitle || branch.projectId}
                        </div>
                        <div className="mt-0.5 flex items-center gap-1.5 text-xs leading-4 text-control-light">
                          {branch.projectTitle && (
                            <span className="truncate font-mono">
                              {branch.projectId}
                            </span>
                          )}
                          <span className="inline-flex min-w-0 items-center gap-1 sm:hidden">
                            {branch.projectTitle && (
                              <span aria-hidden="true">·</span>
                            )}
                            <GitBranch
                              className="size-3 shrink-0"
                              aria-hidden="true"
                            />
                            <span className="truncate">{branchName}</span>
                          </span>
                        </div>
                      </label>
                      {branch.databases.length > 0 && (
                        <div className="mt-1 truncate text-xs leading-4 md:hidden">
                          {branch.databases.map((db) => db.name).join(", ")}
                        </div>
                      )}
                      {!available && (
                        <div className="mt-1 text-xs leading-4 text-control sm:hidden">
                          <span className="inline-flex items-center gap-1 font-medium">
                            <Ban className="size-3.5" aria-hidden="true" />
                            {t("instance.neon.select.cannot-import")}
                          </span>
                          {" · "}
                          {unavailableReason(branch)}
                        </div>
                      )}
                    </TableCell>
                    <TableCell className="hidden align-top whitespace-nowrap sm:table-cell">
                      <span className="inline-flex max-w-44 items-center gap-1.5">
                        <GitBranch
                          className="size-3.5 shrink-0 text-control-light"
                          aria-hidden="true"
                        />
                        <span className="truncate">{branchName}</span>
                      </span>
                    </TableCell>
                    <TableCell className="hidden align-top whitespace-nowrap md:table-cell">
                      {branch.databases.length > 0 ? (
                        branch.databases.map((db) => db.name).join(", ")
                      ) : (
                        <span className="text-control-light">
                          {t("instance.neon.select.not-available")}
                        </span>
                      )}
                    </TableCell>
                    <TableCell className="hidden align-top whitespace-nowrap lg:table-cell">
                      {branch.roles.length > 0 ? (
                        branch.roles.join(", ")
                      ) : (
                        <span className="text-control-light">
                          {t("instance.neon.select.not-available")}
                        </span>
                      )}
                    </TableCell>
                    <TableCell className="hidden align-top sm:table-cell">
                      {available ? (
                        <span className="whitespace-nowrap text-control-light">
                          {t("instance.neon.select.available")}
                        </span>
                      ) : (
                        <>
                          <div className="inline-flex items-center gap-1 font-medium whitespace-nowrap text-control">
                            <Ban className="size-3.5" aria-hidden="true" />
                            {t("instance.neon.select.cannot-import")}
                          </div>
                          <div className="w-40 text-xs leading-4 text-control-light">
                            {unavailableReason(branch)}
                          </div>
                        </>
                      )}
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          )}

          {status.started &&
            shown.length === 0 &&
            (drafts.length > 0 ||
              failures.length === 0 ||
              !status.complete) && (
              <TableBody striped={false}>
                <TableEmptyView
                  colSpan={COLUMN_COUNT}
                  contentClassName="min-h-24 flex-col gap-2"
                >
                  {query ? (
                    <>
                      {t("instance.neon.select.empty-filter", {
                        query: filter,
                      })}
                      <Button
                        appearance="outline"
                        size="sm"
                        onClick={() => setFilter("")}
                      >
                        {t("instance.neon.select.clear-filter")}
                      </Button>
                    </>
                  ) : view === "selected" ? (
                    t("instance.neon.select.empty-selected")
                  ) : status.complete ? (
                    t("instance.neon.select.empty")
                  ) : (
                    t("instance.neon.select.empty-more")
                  )}
                </TableEmptyView>
              </TableBody>
            )}
        </Table>

        {status.started && !status.complete && !status.pageFailure && (
          <div className="flex flex-wrap items-center justify-center gap-2 border-t border-block-border px-4 py-3">
            <Button
              appearance="outline"
              size="sm"
              disabled={status.loading}
              onClick={onLoadMore}
            >
              {status.loading && (
                <LoaderCircle
                  className="size-3.5 motion-safe:animate-spin"
                  aria-hidden="true"
                />
              )}
              {status.loading
                ? t("instance.neon.select.loading")
                : t("instance.neon.select.load-more")}
            </Button>
            <Button
              appearance="secondary"
              size="sm"
              disabled={status.loading}
              onClick={onLoadAll}
            >
              {t("instance.neon.select.load-all")}
            </Button>
          </div>
        )}
        {status.pageFailure && (
          <div className="border-t border-block-border p-3">
            <NeonWarning
              title={t("instance.neon.select.page-error-title")}
              description={pageFailureText(status.pageFailure, status.retryAt)}
              actions={
                <AlertActions>
                  <AlertRetryButton
                    disabled={status.loading || status.retryInSeconds > 0}
                    onClick={onLoadMore}
                  >
                    {t("instance.neon.select.retry-page")}
                  </AlertRetryButton>
                </AlertActions>
              }
            />
          </div>
        )}
      </div>
    </div>
  );
}
