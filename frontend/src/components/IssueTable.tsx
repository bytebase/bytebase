import { create } from "@bufbuild/protobuf";
import { ArrowUpDown, Check, Loader2 } from "lucide-react";
import { memo, useCallback, useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { useShallow } from "zustand/react/shallow";
import { issueServiceClientConnect } from "@/api";
import { router } from "@/app/router";
import { PROJECT_V1_ROUTE_DETAIL } from "@/app/router/handles";
import {
  AdvancedSearch,
  type ScopeOption,
  type SearchParams,
  type SearchScope,
  type ValueOption,
} from "@/components/AdvancedSearch";
import { HighlightLabelText } from "@/components/HighlightLabelText";
import { IssueRisk } from "@/components/IssueRisk";
import { IssueSummary } from "@/components/IssueSummary";
import { ListEmpty, ListResults } from "@/components/ListFeedback";
import {
  type LoadedSelection,
  loadedSelection,
} from "@/components/loadedSelection";
import { RouterLink } from "@/components/RouterLink";
import { SelectionActionBar } from "@/components/SelectionActionBar";
import { TimeRangePicker } from "@/components/TimeRangePicker";
import { UserHoverCard } from "@/components/UserHoverCard";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { EllipsisText } from "@/components/ui/ellipsis-text";
import { FormField, FormLabel } from "@/components/ui/form";
import { SectionTabs } from "@/components/ui/section-tabs";
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { Textarea } from "@/components/ui/textarea";
import { useCurrentUser } from "@/hooks/useAppState";
import { useEscapeKey } from "@/hooks/useEscapeKey";
import type { ListFailure } from "@/hooks/usePagedData";
import { invalidateProjectPlansPagedDataCacheForIssues } from "@/lib/projectPagedDataCache";
import { projectNamePrefix } from "@/lib/resourceName";
import { displayRoleTitleFromList } from "@/lib/role";
import { cn } from "@/lib/utils";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import {
  AccountType,
  getAccountTypeByEmail,
  isValidProjectName,
} from "@/types";
import {
  ApprovalStatus,
  IssueStatus,
  RiskLevel,
} from "@/types/proto-es/v1/common_pb";
import type { Issue } from "@/types/proto-es/v1/issue_service_pb";
import {
  BatchUpdateIssuesStatusRequestSchema,
  Issue_Type,
} from "@/types/proto-es/v1/issue_service_pb";
import type { Label } from "@/types/proto-es/v1/project_service_pb";
import {
  colorToHex,
  extractProjectResourceName,
  getDefaultPagination,
  getIssueRoute,
  getValueFromSearchParams,
  getValuesFromSearchParams,
  projectOfIssue,
  upsertScope,
} from "@/utils";

// ===========================================================================
// IssueSearchBar (AdvancedSearch + TimeRange + Sort)
// ===========================================================================

export function IssueSearchBar({
  params,
  onParamsChange,
  orderBy,
  onOrderByChange,
  scopeOptions,
}: {
  params: SearchParams;
  onParamsChange: (p: SearchParams) => void;
  orderBy: string;
  onOrderByChange: (v: string) => void;
  scopeOptions: ScopeOption[];
}) {
  const { t } = useTranslation();
  return (
    <div className="flex flex-wrap items-center gap-2">
      <div className="min-w-0 basis-80 grow">
        <AdvancedSearch
          params={params}
          onParamsChange={onParamsChange}
          scopeOptions={scopeOptions}
        />
      </div>
      <TimeRangePicker
        params={params}
        onParamsChange={onParamsChange}
        label={t("common.created")}
      />
      <IssueSortDropdown orderBy={orderBy} onOrderByChange={onOrderByChange} />
    </div>
  );
}

// ===========================================================================
// IssueSortDropdown
// ===========================================================================

function IssueSortDropdown({
  orderBy,
  onOrderByChange,
}: {
  orderBy: string;
  onOrderByChange: (v: string) => void;
}) {
  const { t } = useTranslation();

  const sortOptions = useMemo(
    () => [
      {
        label: t("issue.sort.created"),
        children: [
          { key: "create_time desc", label: t("issue.sort.descending") },
          { key: "create_time asc", label: t("issue.sort.ascending") },
        ],
      },
      {
        label: t("issue.sort.updated"),
        children: [
          { key: "update_time desc", label: t("issue.sort.descending") },
          { key: "update_time asc", label: t("issue.sort.ascending") },
        ],
      },
    ],
    [t]
  );

  const activeGroup = sortOptions.find((group) =>
    group.children.some((option) => option.key === orderBy)
  );
  const activeSort = activeGroup?.children.find(
    (option) => option.key === orderBy
  );
  const handleSelect = (key: string) => {
    onOrderByChange(key === orderBy ? "" : key);
  };

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            appearance="secondary"
            size="sm"
            aria-label={[
              t("issue.sort.sort"),
              activeGroup?.label,
              activeSort?.label,
            ]
              .filter(Boolean)
              .join(", ")}
            className={cn(
              orderBy
                ? "text-accent hover:text-main"
                : "text-control-placeholder hover:text-control"
            )}
          >
            <ArrowUpDown className="size-4" />
            <span className="hidden md:inline ml-1">
              {t("issue.sort.sort")}
            </span>
          </Button>
        }
      />
      <DropdownMenuContent className="min-w-[180px]">
        {sortOptions.map((group) => (
          <div key={group.label}>
            <DropdownMenuLabel className="px-3 font-medium">
              {group.label}
            </DropdownMenuLabel>
            {group.children.map((opt) => (
              <DropdownMenuItem
                key={opt.key}
                aria-label={`${group.label}, ${opt.label}`}
                className="gap-x-2"
                onClick={() => handleSelect(opt.key)}
              >
                <Check
                  className={cn(
                    "size-3",
                    orderBy === opt.key ? "text-accent" : "text-transparent"
                  )}
                />
                {opt.label}
              </DropdownMenuItem>
            ))}
          </div>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

// ===========================================================================
// PresetButtons
// ===========================================================================

export function PresetButtons({
  params,
  onParamsChange,
}: {
  params: SearchParams;
  onParamsChange: (p: SearchParams) => void;
}) {
  const { t } = useTranslation();
  const me = useCurrentUser();

  type PresetValue = "WAITING_APPROVAL" | "OPEN" | "CLOSED" | "ALL";

  const presets: { value: PresetValue; label: string }[] = useMemo(
    () => [
      { value: "WAITING_APPROVAL", label: t("issue.waiting-approval") },
      { value: "OPEN", label: t("issue.table.open") },
      { value: "CLOSED", label: t("issue.table.closed") },
      { value: "ALL", label: t("common.all") },
    ],
    [t]
  );

  const isActive = useCallback(
    (preset: PresetValue): boolean => {
      const vp = params as SearchParams;
      if (preset === "WAITING_APPROVAL") {
        return (
          getValueFromSearchParams(vp, "approval") ===
          ApprovalStatus[ApprovalStatus.PENDING]
        );
      }
      if (preset === "OPEN") {
        const status = getValueFromSearchParams(vp, "status");
        const approval = getValueFromSearchParams(vp, "approval");
        return status === IssueStatus[IssueStatus.OPEN] && !approval;
      }
      const statuses = getValuesFromSearchParams(vp, "status");
      if (preset === "CLOSED") {
        return (
          statuses.includes(IssueStatus[IssueStatus.DONE]) &&
          !statuses.includes(IssueStatus[IssueStatus.OPEN])
        );
      }
      if (preset === "ALL") {
        return statuses.length === 0;
      }
      return false;
    },
    [params]
  );

  const activePreset = presets.find((p) => isActive(p.value))?.value ?? "";

  const selectPreset = useCallback(
    (preset: PresetValue) => {
      const myEmail = me?.email ?? "";
      const readonlyScopes = params.scopes.filter((s) => s.readonly);
      let newParams: SearchParams = {
        query: "",
        scopes: [...readonlyScopes],
      };

      if (preset === "WAITING_APPROVAL") {
        newParams = upsertScope({
          params: newParams,
          scopes: [
            { id: "status", value: IssueStatus[IssueStatus.OPEN] },
            {
              id: "approval",
              value: ApprovalStatus[ApprovalStatus.PENDING],
            },
            { id: "current-approver", value: myEmail },
          ],
        });
      } else if (preset === "OPEN") {
        newParams = upsertScope({
          params: newParams,
          scopes: [{ id: "status", value: IssueStatus[IssueStatus.OPEN] }],
        });
      } else if (preset === "CLOSED") {
        newParams = upsertScope({
          params: newParams,
          scopes: [
            { id: "status", value: IssueStatus[IssueStatus.DONE] },
            { id: "status", value: IssueStatus[IssueStatus.CANCELED] },
          ],
          allowMultiple: true,
        });
      }

      onParamsChange({
        query: newParams.query,
        scopes: newParams.scopes.map((s) => ({
          id: s.id,
          value: s.value,
          readonly: (s as SearchScope & { readonly?: boolean }).readonly,
        })),
      });
    },
    [params, me, onParamsChange]
  );

  return (
    <SectionTabs
      // Custom filters may match no preset. Keep that state controlled.
      value={activePreset || null}
      onValueChange={(value) => selectPreset(value as PresetValue)}
      items={presets}
    />
  );
}

// ===========================================================================
// IssueListPanel
// ===========================================================================

const issueProjectName = (issue: Issue) =>
  projectNamePrefix + extractProjectResourceName(issue.name);

function useEligibleIssues(issues: Issue[]) {
  const candidates = useMemo(
    () =>
      issues.filter(
        ({ status }) =>
          status === IssueStatus.OPEN || status === IssueStatus.CANCELED
      ),
    [issues]
  );
  const projects = useMemo(
    () => new Set(candidates.map(issueProjectName)),
    [candidates]
  );
  const workspaceAccess = useAppStore((s) =>
    s.hasWorkspacePermission("bb.issues.update")
  );
  // My Issues can include projects that haven't passed through ProjectRouteGate.
  useEffect(() => {
    if (workspaceAccess) return;
    const store = useAppStore.getState();
    for (const name of projects) {
      void store.loadProjectIamPolicy(name, true);
    }
  }, [projects, workspaceAccess]);
  const allowed = useAppStore(
    useShallow((s) => {
      const names = new Set<string>();
      if (!workspaceAccess) {
        for (const name of projects) {
          const project = s.projectsByName[name];
          if (project && s.hasProjectPermission(project, "bb.issues.update")) {
            names.add(name);
          }
        }
      }
      return names;
    })
  );
  return useMemo(
    () =>
      workspaceAccess
        ? candidates
        : candidates.filter((issue) => allowed.has(issueProjectName(issue))),
    [workspaceAccess, candidates, allowed]
  );
}

type BatchAction = "CLOSE" | "REOPEN";

function canTransition(issues: Issue[], action: BatchAction) {
  const status = action === "CLOSE" ? IssueStatus.OPEN : IssueStatus.CANCELED;
  return (
    issues.length > 0 &&
    issues.every(
      (issue) =>
        issue.status === status &&
        issueProjectName(issue) === issueProjectName(issues[0])
    )
  );
}

export function IssueListPanel({
  params,
  onParamsChange,
  onClear,
  failure,
  onRetry,
  isLoading,
  issues,
  onBatchUpdated,
  onOpenIssue,
  showProject,
}: {
  params: SearchParams;
  onParamsChange: (params: SearchParams) => void;
  onClear?: () => void;
  failure?: ListFailure;
  onRetry: () => void;
  isLoading: boolean;
  issues: Issue[];
  onBatchUpdated: () => void;
  onOpenIssue?: () => void;
  showProject?: boolean;
}) {
  const { t } = useTranslation();
  const eligible = useEligibleIssues(issues);
  const eligibleNames = useMemo(
    () => new Set(eligible.map((i) => i.name)),
    [eligible]
  );
  const [selectedNames, setSelectedNames] = useState(new Set<string>());
  const selected = eligible.filter((issue) => selectedNames.has(issue.name));
  const selection = loadedSelection(eligible, selectedNames, {
    loadedCount: issues.length,
  });
  const [batch, setBatch] = useState<{
    action: BatchAction;
    targets: Issue[];
  }>();
  useEffect(() => {
    setSelectedNames((prev) => {
      const next = new Set([...prev].filter((name) => eligibleNames.has(name)));
      return next.size === prev.size ? prev : next;
    });
  }, [eligibleNames]);
  const toggleSelection = useCallback((name: string) => {
    setSelectedNames((prev) => {
      const next = new Set(prev);
      if (next.has(name)) next.delete(name);
      else next.add(name);
      return next;
    });
  }, []);
  const validBatch =
    batch &&
    batch.targets.length === selected.length &&
    batch.targets.every(
      (issue) => eligibleNames.has(issue.name) && selectedNames.has(issue.name)
    ) &&
    canTransition(selected, batch.action);
  useEffect(() => {
    if (batch && !validBatch) setBatch(undefined);
  }, [batch, validBatch]);
  const presets = (
    <PresetButtons params={params} onParamsChange={onParamsChange} />
  );

  return (
    <div className="flex flex-col gap-4">
      <ListResults
        resource="issues"
        failure={failure}
        onRetry={onRetry}
        fallback={presets}
      >
        <div className="overflow-hidden rounded-sm border border-block-border">
          {presets}
          {isLoading && !issues.length ? (
            <div className="flex justify-center py-8 text-control-light">
              <Loader2
                aria-label={t("common.loading")}
                className="size-5 animate-spin"
              />
            </div>
          ) : issues.length === 0 ? (
            <div className="px-4 py-8">
              <ListEmpty
                message={
                  params.scopes.some((s) => s.id === "approval")
                    ? t("list.no-approvals")
                    : t("list.no-issues")
                }
                onClear={onClear}
              />
            </div>
          ) : (
            issues.map((issue) => (
              <IssueListItem
                key={issue.name}
                issue={issue}
                selected={
                  eligibleNames.has(issue.name) && selectedNames.has(issue.name)
                }
                onToggleSelection={
                  eligibleNames.has(issue.name) ? toggleSelection : undefined
                }
                onOpenIssue={onOpenIssue}
                highlightText={params.query}
                showProject={showProject}
              />
            ))
          )}
        </div>
      </ListResults>
      {selected.length > 0 && (
        <BatchActionBar
          issues={selected}
          pageSelection={selection}
          onToggleSelectAll={() => setSelectedNames(selection.toggle())}
          onStartAction={(action) => setBatch({ action, targets: selected })}
        />
      )}
      {batch && validBatch && (
        <BatchIssueStatusActionDrawer
          issues={batch.targets}
          action={batch.action}
          onClose={() => setBatch(undefined)}
          onUpdated={() => {
            setBatch(undefined);
            setSelectedNames(new Set());
            onBatchUpdated();
          }}
        />
      )}
    </div>
  );
}

// ===========================================================================
// useIssueSearchScopeOptions
// ===========================================================================

export function useIssueSearchScopeOptions(
  projectName?: string
): ScopeOption[] {
  const { t } = useTranslation();
  const listUsers = useAppStore((state) => state.listUsers);
  const me = useCurrentUser();

  const [projectLabels, setProjectLabels] = useState<Label[]>([]);

  useEffect(() => {
    if (!projectName || !isValidProjectName(projectName)) return;
    useAppStore
      .getState()
      .getOrFetchProjectByName(projectName)
      .then((project) => {
        const labels = new Map<string, Label>();
        for (const label of project.issueLabels) {
          labels.set(
            `${label.value}-${label.color ? colorToHex(label.color) : ""}`,
            label
          );
        }
        setProjectLabels([...labels.values()]);
      });
  }, [projectName]);

  const searchPrincipal = useCallback(
    async (keyword: string): Promise<ValueOption[]> => {
      const resp = await listUsers({
        pageSize: getDefaultPagination(),
        filter: { query: keyword },
      });
      return resp.users.map<ValueOption>((user) => ({
        value: user.email,
        keywords: [user.email, user.title],
        render: () => (
          <div className="flex items-center gap-x-1">
            <span>{user.title}</span>
            {user.name === me?.name && (
              <span className="text-xs text-control-light">
                ({t("common.you")})
              </span>
            )}
          </div>
        ),
      }));
    },
    [listUsers, me, t]
  );

  return useMemo(
    (): ScopeOption[] => [
      {
        id: "status",
        title: t("common.status"),
        description: t("issue.advanced-search.scope.status.description"),
        allowMultiple: true,
        options: [
          {
            value: IssueStatus[IssueStatus.OPEN],
            keywords: ["open"],
            render: () => <span>{t("issue.table.open")}</span>,
          },
          {
            value: IssueStatus[IssueStatus.DONE],
            keywords: ["closed", "done"],
            render: () => <span>{t("common.approved")}</span>,
          },
          {
            value: IssueStatus[IssueStatus.CANCELED],
            keywords: ["closed", "canceled"],
            render: () => <span>{t("common.closed")}</span>,
          },
        ],
      },
      {
        id: "approval",
        title: t("issue.advanced-search.scope.approval.title"),
        description: t("issue.advanced-search.scope.approval.description"),
        options: [
          {
            value: ApprovalStatus[ApprovalStatus.CHECKING],
            keywords: ["checking"],
            render: () => (
              <span>
                {t("issue.advanced-search.scope.approval.value.checking")}
              </span>
            ),
          },
          {
            value: ApprovalStatus[ApprovalStatus.PENDING],
            keywords: ["pending"],
            render: () => (
              <span>
                {t("issue.advanced-search.scope.approval.value.pending")}
              </span>
            ),
          },
          {
            value: ApprovalStatus[ApprovalStatus.APPROVED],
            keywords: ["approved", "done"],
            render: () => (
              <span>
                {t("issue.advanced-search.scope.approval.value.approved")}
              </span>
            ),
          },
          {
            value: ApprovalStatus[ApprovalStatus.REJECTED],
            keywords: ["rejected"],
            render: () => (
              <span>
                {t("issue.advanced-search.scope.approval.value.rejected")}
              </span>
            ),
          },
          {
            value: ApprovalStatus[ApprovalStatus.SKIPPED],
            keywords: ["skipped"],
            render: () => (
              <span>
                {t("issue.advanced-search.scope.approval.value.skipped")}
              </span>
            ),
          },
        ],
      },
      {
        id: "issue-type",
        title: t("issue.advanced-search.scope.issue-type.title"),
        description: t("issue.advanced-search.scope.issue-type.description"),
        allowMultiple: true,
        options: [
          {
            value: Issue_Type[Issue_Type.DATABASE_CHANGE],
            keywords: ["database", "change"],
            render: () => (
              <span>
                {t(
                  "issue.advanced-search.scope.issue-type.value.database-change"
                )}
              </span>
            ),
          },
          {
            value: Issue_Type[Issue_Type.ROLE_GRANT],
            keywords: ["grant", "request"],
            render: () => (
              <span>
                {t("issue.advanced-search.scope.issue-type.value.role-grant")}
              </span>
            ),
          },
          {
            value: Issue_Type[Issue_Type.ACCESS_GRANT],
            keywords: ["access", "grant"],
            render: () => (
              <span>
                {t("issue.advanced-search.scope.issue-type.value.access-grant")}
              </span>
            ),
          },
        ],
      },
      {
        id: "creator",
        title: t("issue.advanced-search.scope.creator.title"),
        description: t("issue.advanced-search.scope.creator.description"),
        onSearch: searchPrincipal,
      },
      {
        id: "current-approver",
        title: t("issue.advanced-search.scope.current-approver.title"),
        description: t(
          "issue.advanced-search.scope.current-approver.description"
        ),
        onSearch: searchPrincipal,
      },
      {
        id: "issue-label",
        title: t("issue.advanced-search.scope.issue-label.title"),
        description: t("issue.advanced-search.scope.issue-label.description"),
        allowMultiple: true,
        options: projectLabels.map((label) => ({
          value: label.value,
          keywords: [label.value],
          render: () => (
            <div className="flex items-center gap-x-2">
              <div
                className="size-4 rounded-xs"
                style={{
                  backgroundColor: label.color
                    ? colorToHex(label.color)
                    : undefined,
                }}
              />
              {label.value}
            </div>
          ),
        })),
      },
      {
        id: "risk-level",
        title: t("issue.risk-level.self"),
        description: t("issue.risk-level.filter"),
        allowMultiple: true,
        options: [
          {
            value: RiskLevel[RiskLevel.HIGH],
            keywords: ["high"],
            render: () => <span>{t("issue.risk-level.high")}</span>,
          },
          {
            value: RiskLevel[RiskLevel.MODERATE],
            keywords: ["moderate"],
            render: () => <span>{t("issue.risk-level.moderate")}</span>,
          },
          {
            value: RiskLevel[RiskLevel.LOW],
            keywords: ["low"],
            render: () => <span>{t("issue.risk-level.low")}</span>,
          },
        ],
      },
    ],
    [t, searchPrincipal, projectLabels]
  );
}

// ===========================================================================
// IssueListItem
// ===========================================================================

export const IssueListItem = memo(function IssueListItem({
  issue,
  selected,
  onToggleSelection,
  onOpenIssue,
  highlightText = "",
  showProject = false,
}: {
  issue: Issue;
  selected: boolean;
  onToggleSelection?: (name: string) => void;
  onOpenIssue?: () => void;
  highlightText?: string;
  showProject?: boolean;
}) {
  const { t } = useTranslation();
  const issueProject = useMemo(() => projectOfIssue(issue), [issue]);

  const issueUrl = useMemo(() => {
    const issueRoute = getIssueRoute(issue);
    return router.resolve({
      name: issueRoute.name,
      params: issueRoute.params,
    }).fullPath;
  }, [issue.name]);

  const onRowClick = useCallback(
    (e: React.MouseEvent) => {
      if (e.ctrlKey || e.metaKey) {
        window.open(issueUrl, "_blank");
      } else {
        onOpenIssue?.();
        router.push(issueUrl);
      }
    },
    [issueUrl, onOpenIssue]
  );
  const onTitleClick = useCallback(
    (e: React.MouseEvent) => {
      e.stopPropagation();
      if (
        !e.metaKey &&
        !e.ctrlKey &&
        !e.shiftKey &&
        !e.altKey &&
        e.button === 0
      ) {
        onOpenIssue?.();
      }
    },
    [onOpenIssue]
  );

  // Labels
  const labels = useMemo(() => {
    if (!issueProject?.issueLabels) return [];
    const pool = new Set(issueProject.issueLabels.map((l: Label) => l.value));
    const validValues = issue.labels.filter((l) => pool.has(l));
    return issueProject.issueLabels.filter((l: Label) =>
      validValues.includes(l.value)
    );
  }, [issue.labels, issueProject]);

  // Search highlighting
  const highlightWords = useMemo(
    () => (highlightText ? highlightText.toLowerCase().split(" ") : []),
    [highlightText]
  );

  const expanded =
    highlightText &&
    issue.description &&
    highlightWords.some((word) =>
      issue.description.toLowerCase().includes(word)
    );

  return (
    <div
      data-slot="issue-list-item"
      data-testid="issue-list-item"
      data-scroll-restoration-anchor={issue.name}
      className="flex items-start gap-x-2 px-4 py-3 cursor-pointer border-b border-block-border transition-colors last:border-b-0 hover:bg-control-bg/60"
      onClick={onRowClick}
    >
      <div
        className={cn(
          "shrink-0 self-stretch",
          !onToggleSelection && "cursor-not-allowed"
        )}
        onClick={(e) => {
          e.stopPropagation();
          onToggleSelection?.(issue.name);
        }}
      >
        <Checkbox
          aria-label={`${issue.title} (${issue.name})`}
          data-list-selection=""
          disabled={!onToggleSelection}
          checked={selected}
          onCheckedChange={() => onToggleSelection?.(issue.name)}
          onClick={(e) => e.stopPropagation()}
        />
      </div>

      <div className="flex-1 min-w-0 flex flex-col sm:flex-row sm:items-start sm:gap-x-2">
        <div className="flex-1 min-w-0">
          <IssueSummary
            issue={issue}
            titleContent={
              issue.title ? (
                <RouterLink
                  to={issueUrl}
                  className="font-medium text-main text-base hover:underline min-w-0 block"
                  onClick={onTitleClick}
                >
                  <EllipsisText text={issue.title}>
                    <HighlightLabelText
                      text={issue.title}
                      keyword={highlightWords}
                    />
                  </EllipsisText>
                </RouterLink>
              ) : (
                <RouterLink
                  to={issueUrl}
                  className="font-medium text-base truncate hover:underline italic text-control-placeholder"
                  onClick={onTitleClick}
                >
                  {t("common.untitled")}
                </RouterLink>
              )
            }
            titleTrailing={
              <>
                <IssueRisk presentation="list" riskLevel={issue.riskLevel} />
                {labels.map((label: Label) => (
                  <span
                    key={label.value}
                    className="inline-flex items-center gap-x-1 px-1.5 py-0.5 rounded-xs text-xs whitespace-nowrap border shrink-0"
                  >
                    <span
                      className="size-2.5 rounded-xs shrink-0"
                      style={{
                        backgroundColor: label.color
                          ? colorToHex(label.color)
                          : undefined,
                      }}
                    />
                    {label.value}
                  </span>
                ))}
              </>
            }
            renderCreator={(creator) =>
              getAccountTypeByEmail(creator.email) === AccountType.USER ? (
                <UserHoverCard
                  email={creator.email}
                  fallbackTitle={creator.title}
                >
                  <span
                    className="cursor-default"
                    onClick={(e) => {
                      e.stopPropagation();
                    }}
                  >
                    {creator.title}
                  </span>
                </UserHoverCard>
              ) : (
                <span>{creator.title}</span>
              )
            }
            metadataTrailing={
              showProject &&
              issueProject && (
                <>
                  <span>&middot;</span>
                  <RouterLink
                    className="hover:underline"
                    to={{
                      name: PROJECT_V1_ROUTE_DETAIL,
                      params: {
                        projectId: extractProjectResourceName(
                          issueProject.name
                        ),
                      },
                    }}
                    onClick={(e) => {
                      e.stopPropagation();
                    }}
                  >
                    {issueProject.title}
                  </RouterLink>
                </>
              )
            }
            timeTooltip
          />
          {expanded && (
            <div className="mt-2 max-h-80 overflow-auto whitespace-pre-wrap break-all text-sm text-control-light">
              <HighlightLabelText
                text={issue.description}
                keyword={highlightWords}
              />
            </div>
          )}
        </div>

        <IssueApprovalStatusTag issue={issue} />
      </div>
    </div>
  );
});

// ===========================================================================
// IssueApprovalStatusTag
// ===========================================================================

function IssueApprovalStatusTag({ issue }: { issue: Issue }) {
  const { t } = useTranslation();
  const roleList = useAppStore((state) => state.roleList);
  const approvalSteps = issue.approvalTemplate?.flow?.roles ?? [];

  if (issue.approvalStatus === ApprovalStatus.CHECKING) {
    return (
      <span className="shrink-0 mt-1 inline-flex items-center rounded-xs border border-transparent bg-control-bg px-1.5 py-0.5 text-xs text-control-light">
        {t("custom-approval.issue-review.generating-approval-flow")}
      </span>
    );
  }

  const progressText = t("issue.table.approval-progress", {
    approved: issue.approvers.length,
    total: approvalSteps.length,
  });

  if (approvalSteps.length > 0) {
    const status = issue.approvalStatus;
    if (status === ApprovalStatus.APPROVED) {
      return (
        <div className="shrink-0 flex flex-row sm:flex-col items-center sm:items-end gap-x-1.5 sm:gap-x-0 mt-1">
          <span className="inline-flex items-center rounded-xs border border-transparent bg-success/10 px-1.5 py-0.5 text-xs text-success">
            {t("issue.table.approved")}
          </span>
          <span className="text-xs text-control-light whitespace-nowrap sm:mt-1">
            {progressText}
          </span>
        </div>
      );
    }
    if (status === ApprovalStatus.REJECTED) {
      return (
        <div className="shrink-0 flex flex-row sm:flex-col items-center sm:items-end gap-x-1.5 sm:gap-x-0 mt-1">
          <span className="inline-flex items-center rounded-xs border border-transparent bg-warning/10 px-1.5 py-0.5 text-xs text-warning">
            {t("common.rejected")}
          </span>
          <span className="text-xs text-control-light whitespace-nowrap sm:mt-1">
            {progressText}
          </span>
        </div>
      );
    }
    if (status === ApprovalStatus.PENDING) {
      const currentRoleIndex = issue.approvers.length;
      const role = approvalSteps[currentRoleIndex];
      const roleName = role ? displayRoleTitleFromList(role, roleList) : "";
      return (
        <div className="shrink-0 flex flex-row sm:flex-col items-center sm:items-end gap-x-1.5 sm:gap-x-0 mt-1">
          <span className="inline-flex items-center rounded-xs border border-transparent bg-control-bg px-1.5 py-0.5 text-xs text-control-light">
            {progressText}
          </span>
          {roleName && (
            <span className="text-xs text-control-light whitespace-nowrap sm:mt-1">
              {t("issue.table.waiting-role", { role: roleName })}
            </span>
          )}
        </div>
      );
    }
  }

  return (
    <span className="shrink-0 mt-1 inline-flex items-center rounded-xs border border-transparent bg-control-bg px-1.5 py-0.5 text-xs text-control-light">
      {t("custom-approval.approval-flow.skip")}
    </span>
  );
}

// ===========================================================================
// BatchActionBar
// ===========================================================================

function BatchActionBar({
  issues,
  pageSelection,
  onToggleSelectAll,
  onStartAction,
}: {
  issues: Issue[];
  pageSelection: LoadedSelection;
  onToggleSelectAll: () => void;
  onStartAction: (action: BatchAction) => void;
}) {
  const { t } = useTranslation();

  const project = issueProjectName(issues[0]);
  const canClose = canTransition(issues, "CLOSE");
  const canReopen = canTransition(issues, "REOPEN");
  const blockedReason =
    canClose || canReopen
      ? undefined
      : issues.some((issue) => issueProjectName(issue) !== project)
        ? t("issue.batch-transition.single-project")
        : t("issue.batch-transition.mixed-status");

  return (
    <SelectionActionBar
      count={issues.length}
      label={t("common.n-selected", { n: issues.length })}
      blockedReason={blockedReason}
      pageSelection={pageSelection}
      onToggleSelectAll={onToggleSelectAll}
      actions={[
        {
          key: "close",
          label: t("issue.batch-transition.close"),
          onClick: () => onStartAction("CLOSE"),
          disabled: !canClose,
          disabledReason:
            canClose || blockedReason
              ? undefined
              : t("issue.batch-transition.not-allowed-tips", {
                  operation: t("issue.batch-transition.closed"),
                }),
        },
        {
          key: "reopen",
          label: t("issue.batch-transition.reopen"),
          onClick: () => onStartAction("REOPEN"),
          disabled: !canReopen,
          disabledReason:
            canReopen || blockedReason
              ? undefined
              : t("issue.batch-transition.not-allowed-tips", {
                  operation: t("issue.batch-transition.reopened"),
                }),
        },
      ]}
    />
  );
}

// ===========================================================================
// BatchIssueStatusActionDrawer
// ===========================================================================

function BatchIssueStatusActionDrawer({
  issues,
  action,
  onClose,
  onUpdated,
}: {
  issues: Issue[];
  action: BatchAction;
  onClose: () => void;
  onUpdated: () => void;
}) {
  const { t } = useTranslation();
  const [comment, setComment] = useState("");
  const [loading, setLoading] = useState(false);

  useEscapeKey(true, onClose);

  const handleConfirm = async () => {
    if (loading || !canTransition(issues, action)) return;
    const store = useAppStore.getState();
    if (
      !store.hasProjectPermission(projectOfIssue(issues[0]), "bb.issues.update")
    ) {
      onClose();
      return;
    }
    setLoading(true);
    try {
      const statusMap: Record<string, IssueStatus> = {
        CLOSE: IssueStatus.CANCELED,
        REOPEN: IssueStatus.OPEN,
      };
      const request = create(BatchUpdateIssuesStatusRequestSchema, {
        parent: issueProjectName(issues[0]),
        issues: issues.map((i) => i.name),
        status: statusMap[action],
        reason: comment,
      });
      await issueServiceClientConnect.batchUpdateIssuesStatus(request);
      invalidateProjectPlansPagedDataCacheForIssues(issues);
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("common.updated"),
      });
      onUpdated();
    } finally {
      setLoading(false);
    }
  };

  const title =
    action === "CLOSE"
      ? t("issue.batch-transition.close")
      : t("issue.batch-transition.reopen");

  return (
    <Sheet open onOpenChange={(nextOpen) => !nextOpen && onClose()}>
      <SheetContent width="medium">
        <SheetHeader>
          <SheetTitle>
            {title} ({issues.length})
          </SheetTitle>
        </SheetHeader>

        <SheetBody className="p-6 gap-y-4">
          <div className="flex flex-col gap-y-1">
            <div className="font-medium text-control">{t("common.issues")}</div>
            <ul
              className={cn(
                "flex flex-col text-sm text-control-light",
                issues.length > 1 && "list-disc pl-4"
              )}
            >
              {issues.map((issue) => (
                <li key={issue.name}>{issue.title}</li>
              ))}
            </ul>
          </div>

          <FormField>
            <FormLabel htmlFor="issue-batch-comment">
              {t("common.comment")}
            </FormLabel>
            <Textarea
              id="issue-batch-comment"
              value={comment}
              onChange={(e) => setComment(e.target.value)}
            />
          </FormField>
        </SheetBody>

        <SheetFooter>
          <Button appearance="outline" onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button
            disabled={loading || issues.length === 0}
            onClick={handleConfirm}
          >
            {loading && <Loader2 className="size-4 mr-1 animate-spin" />}
            {t("common.confirm")}
          </Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  );
}
