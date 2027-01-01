import { create } from "@bufbuild/protobuf";
import {
  AlignJustify,
  ArrowUpDown,
  Check,
  ChevronDown,
  CircleDashed,
  Loader2,
  Rows2,
  Search,
  TriangleAlert,
} from "lucide-react";
import {
  memo,
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
} from "react";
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
import { IssueLabel } from "@/components/IssueLabel";
import { IssueRisk } from "@/components/IssueRisk";
import { IssueSummary } from "@/components/IssueSummary";
import { ListEmpty, ListResults } from "@/components/ListFeedback";
import { loadedSelection } from "@/components/loadedSelection";
import { RouterLink } from "@/components/RouterLink";
import { TimeRangePicker } from "@/components/TimeRangePicker";
import { UserHoverCard } from "@/components/UserHoverCard";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { EllipsisText } from "@/components/ui/ellipsis-text";
import { FormField, FormLabel } from "@/components/ui/form";
import { IconButton } from "@/components/ui/icon-button";
import { Input } from "@/components/ui/input";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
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
import { Tooltip } from "@/components/ui/tooltip";
import { useCurrentUser } from "@/hooks/useAppState";
import { useEscapeKey } from "@/hooks/useEscapeKey";
import type { ListFailure } from "@/hooks/usePagedData";
import { useURLSearchParam } from "@/hooks/useURLSearchParam";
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
import { DEBOUNCE_SEARCH_DELAY } from "@/types/common";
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

export type IssueListDensity = "comfortable" | "compact";

const DEFAULT_ISSUE_ORDER_BY = "create_time desc";

export function useIssueOrderBy(query: string) {
  const [orderBy, setOrderBy] = useURLSearchParam({
    param: "order",
    defaultValue: DEFAULT_ISSUE_ORDER_BY,
  });

  // SearchIssues ranks text matches, but getTSQuery drops punctuation, symbols
  // and whitespace. Keep the date preference in the URL for when ranking ends.
  if (/[^\p{P}\p{S}\p{White_Space}]/u.test(query)) {
    return ["", setOrderBy] as const;
  }

  const key = orderBy.trim().replace(/\s+/g, " ") || DEFAULT_ISSUE_ORDER_BY;
  const needsDirection = key === "create_time" || key === "update_time";
  return [needsDirection ? `${key} asc` : key, setOrderBy] as const;
}

const DENSITY_STORAGE_KEY = "bb.issue-list.density";

function readStoredDensity(): IssueListDensity {
  if (typeof window === "undefined") return "comfortable";
  try {
    return window.localStorage.getItem(DENSITY_STORAGE_KEY) === "compact"
      ? "compact"
      : "comfortable";
  } catch {
    return "comfortable";
  }
}

function writeStoredDensity(density: IssueListDensity) {
  if (typeof window === "undefined") return;
  try {
    window.localStorage.setItem(DENSITY_STORAGE_KEY, density);
  } catch {
    // Ignore storage errors in private or restricted environments.
  }
}

function replaceScopeValues(
  params: SearchParams,
  scopeId: string,
  values: string[]
): SearchParams {
  const remaining = params.scopes.filter((s) => s.id !== scopeId);
  const nextScopes = [
    ...remaining,
    ...values.map((value) => ({ id: scopeId, value })),
  ];
  return { ...params, scopes: nextScopes };
}

function toggleMultiScopeValue(
  params: SearchParams,
  scopeId: string,
  value: string
): SearchParams {
  const existing = getValuesFromSearchParams(params, scopeId);
  const next = existing.includes(value)
    ? existing.filter((v) => v !== value)
    : [...existing, value];
  return replaceScopeValues(params, scopeId, next);
}

// ===========================================================================
// IssueSearchBar
// ===========================================================================

export function IssueSearchBar({
  params,
  onParamsChange,
  scopeOptions,
}: {
  params: SearchParams;
  onParamsChange: (p: SearchParams) => void;
  orderBy?: string;
  onOrderByChange?: (v: string) => void;
  scopeOptions: ScopeOption[];
}) {
  return (
    <div className="w-full min-w-0">
      <AdvancedSearch
        params={params}
        onParamsChange={onParamsChange}
        scopeOptions={scopeOptions}
      />
    </div>
  );
}

// ===========================================================================
// PresetButtons (Views above the list)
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
  const myEmail = me?.email ?? "";

  type PresetValue = "WAITING_APPROVAL" | "CREATED_BY_ME" | "ALL";

  const presets: { value: PresetValue; label: string }[] = useMemo(
    () => [
      {
        value: "WAITING_APPROVAL",
        label: t("issue.views.waiting-for-my-approval"),
      },
      {
        value: "CREATED_BY_ME",
        label: t("issue.views.created-by-me"),
      },
      {
        value: "ALL",
        label: t("issue.views.all-issues"),
      },
    ],
    [t]
  );

  const isActive = useCallback(
    (preset: PresetValue): boolean => {
      const approval = getValueFromSearchParams(params, "approval");
      const currentApprover = getValueFromSearchParams(
        params,
        "current-approver"
      );
      const creator = getValueFromSearchParams(params, "creator");
      const statuses = getValuesFromSearchParams(params, "status");

      if (preset === "WAITING_APPROVAL") {
        return (
          approval === ApprovalStatus[ApprovalStatus.PENDING] &&
          currentApprover === myEmail &&
          statuses.length === 1 &&
          statuses[0] === IssueStatus[IssueStatus.OPEN]
        );
      }
      if (preset === "CREATED_BY_ME") {
        return creator === myEmail && !approval && !currentApprover;
      }
      if (preset === "ALL") {
        return !creator && !approval && !currentApprover;
      }
      return false;
    },
    [params, myEmail]
  );

  const activePreset = presets.find((p) => isActive(p.value))?.value ?? "";

  const selectPreset = useCallback(
    (preset: PresetValue) => {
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
      } else if (preset === "CREATED_BY_ME") {
        newParams = upsertScope({
          params: newParams,
          scopes: [{ id: "creator", value: myEmail }],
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
    [params.scopes, myEmail, onParamsChange]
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
// Header Filter Menus
// ===========================================================================

function HeaderFilterTrigger({
  label,
  activeValue,
  count,
  open,
  ...props
}: Readonly<{
  label: string;
  activeValue?: string;
  count?: number;
  open?: boolean;
}> &
  React.ComponentProps<typeof Button>) {
  const active = Boolean(activeValue) || (count !== undefined && count > 0);
  return (
    <Button
      type="button"
      appearance="secondary"
      size="sm"
      className={cn(
        "max-w-44 gap-1 px-2 font-medium",
        active
          ? "bg-selected text-selected-text hover:bg-selected-hover"
          : "text-control-light hover:bg-control-bg-hover hover:text-main"
      )}
      {...props}
    >
      <span className="truncate">
        <span className={cn(active && "text-control-light")}>{label}</span>
        {activeValue ? (
          <>
            <span className="text-control-light">: </span>
            <span className="text-main">{activeValue}</span>
          </>
        ) : count && count > 0 ? (
          <span className="ml-1 tabular-nums text-accent">({count})</span>
        ) : null}
      </span>
      <ChevronDown
        aria-hidden="true"
        className={cn(
          "size-3.5 shrink-0 text-control-light transition-transform",
          open && "rotate-180"
        )}
      />
    </Button>
  );
}

function AuthorFilterMenu({
  value,
  onChange,
}: Readonly<{
  value?: string;
  onChange: (email?: string) => void;
}>) {
  const { t } = useTranslation();
  const listUsers = useAppStore((state) => state.listUsers);
  const me = useCurrentUser();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [loading, setLoading] = useState(false);
  const [users, setUsers] = useState<
    Array<{ email: string; title: string; name: string }>
  >([]);
  const [activeIndex, setActiveIndex] = useState(0);
  const activeRef = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    if (!open) return;
    let canceled = false;
    setLoading(true);
    setUsers([]);
    setActiveIndex(0);
    const timer = window.setTimeout(async () => {
      try {
        const resp = await listUsers({
          pageSize: getDefaultPagination(),
          filter: { query: query.trim() },
        });
        if (!canceled) {
          setUsers(resp.users);
          setActiveIndex(0);
        }
      } catch {
        if (!canceled) setUsers([]);
      } finally {
        if (!canceled) setLoading(false);
      }
    }, DEBOUNCE_SEARCH_DELAY);
    return () => {
      canceled = true;
      window.clearTimeout(timer);
    };
  }, [open, query, listUsers]);

  useEffect(() => {
    if (open) activeRef.current?.scrollIntoView?.({ block: "nearest" });
  }, [open, activeIndex]);

  const handleOpenChange = (next: boolean) => {
    setOpen(next);
    if (!next) {
      setQuery("");
      setUsers([]);
      setActiveIndex(0);
      setLoading(false);
    }
  };

  const activeUser = useAppStore((state) =>
    value ? state.getUserByIdentifier(`users/${value}`) : undefined
  );
  const activeLabel = value ? activeUser?.title || value : undefined;

  return (
    <Popover open={open} onOpenChange={handleOpenChange}>
      <PopoverTrigger
        render={
          <HeaderFilterTrigger
            label={t("issue.filter.author")}
            activeValue={activeLabel}
            open={open}
          />
        }
      />
      <PopoverContent align="end" className="w-64 p-0">
        <div className="border-b border-block-border p-2">
          <div className="relative">
            <Search
              aria-hidden="true"
              className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-control-light"
            />
            <Input
              aria-label={t("issue.filter.search-author")}
              placeholder={t("issue.filter.search-author")}
              value={query}
              onChange={(e) => {
                setQuery(e.target.value);
                setLoading(true);
                setUsers([]);
                setActiveIndex(0);
              }}
              onKeyDown={(e) => {
                if (e.nativeEvent.isComposing) return;
                if (loading || users.length === 0) return;
                if (e.key === "ArrowDown") {
                  e.preventDefault();
                  setActiveIndex((idx) => (idx + 1) % users.length);
                } else if (e.key === "ArrowUp") {
                  e.preventDefault();
                  setActiveIndex(
                    (idx) => (idx - 1 + users.length) % users.length
                  );
                } else if (e.key === "Enter") {
                  e.preventDefault();
                  const chosen = users[activeIndex] ?? users[0];
                  if (chosen) {
                    onChange(chosen.email);
                    handleOpenChange(false);
                  }
                }
              }}
              className="pl-8"
              autoFocus
            />
          </div>
        </div>
        <div className="max-h-60 overflow-y-auto p-1">
          {value && (
            <Button
              type="button"
              appearance="secondary"
              size="sm"
              className="w-full justify-start gap-2 font-normal text-control-light hover:text-main"
              onClick={() => {
                onChange(undefined);
                handleOpenChange(false);
              }}
            >
              <Check aria-hidden="true" className="size-3.5 text-transparent" />
              <span>{t("issue.filter.all-authors")}</span>
            </Button>
          )}
          {loading ? (
            <div className="flex justify-center py-4 text-control-light">
              <Loader2 className="size-4 animate-spin" />
            </div>
          ) : users.length === 0 ? (
            <div className="px-2 py-3 text-center text-xs text-control-light">
              {t("common.no-data")}
            </div>
          ) : (
            users.map((user, idx) => {
              const selected = user.email === value;
              return (
                <Button
                  key={user.email}
                  ref={idx === activeIndex ? activeRef : undefined}
                  type="button"
                  appearance="secondary"
                  size="sm"
                  className={cn(
                    "w-full justify-start gap-2 font-normal",
                    idx === activeIndex && "bg-control-bg"
                  )}
                  onClick={() => {
                    onChange(selected ? undefined : user.email);
                    handleOpenChange(false);
                  }}
                >
                  <Check
                    aria-hidden="true"
                    className={cn(
                      "size-3.5 shrink-0",
                      selected ? "text-accent" : "text-transparent"
                    )}
                  />
                  <span className="truncate text-main">{user.title}</span>
                  {user.name === me?.name && (
                    <span className="shrink-0 text-xs text-control-light">
                      ({t("common.you")})
                    </span>
                  )}
                </Button>
              );
            })
          )}
        </div>
      </PopoverContent>
    </Popover>
  );
}

function MultiOptionFilterMenu({
  label,
  values,
  options,
  onToggle,
  onClear,
}: Readonly<{
  label: string;
  values: string[];
  options: Array<{
    value: string;
    label: string;
    swatchColor?: string;
  }>;
  onToggle: (value: string) => void;
  onClear: () => void;
}>) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const activeValue =
    values.length === 1
      ? options.find((opt) => opt.value === values[0])?.label
      : undefined;

  return (
    <DropdownMenu open={open} onOpenChange={setOpen}>
      <DropdownMenuTrigger
        render={
          <HeaderFilterTrigger
            label={label}
            activeValue={activeValue}
            count={values.length > 1 ? values.length : undefined}
            open={open}
          />
        }
      />
      <DropdownMenuContent align="end" className="min-w-44">
        {options.map((opt) => {
          const selected = values.includes(opt.value);
          return (
            <DropdownMenuItem
              key={opt.value}
              className="gap-x-2"
              onClick={() => onToggle(opt.value)}
            >
              <Check
                aria-hidden="true"
                className={cn(
                  "size-3.5 shrink-0",
                  selected ? "text-accent" : "text-transparent"
                )}
              />
              {opt.swatchColor && (
                <span
                  aria-hidden="true"
                  className="size-2.5 shrink-0 rounded-full"
                  style={{ backgroundColor: opt.swatchColor }}
                />
              )}
              <span className="truncate">{opt.label}</span>
            </DropdownMenuItem>
          );
        })}
        {values.length > 0 && (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuItem className="text-control-light" onClick={onClear}>
              {t("common.clear")}
            </DropdownMenuItem>
          </>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function SingleOptionFilterMenu({
  label,
  value,
  options,
  onChange,
}: Readonly<{
  label: string;
  value?: string;
  options: Array<{ value: string; label: string }>;
  onChange: (value?: string) => void;
}>) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const activeValue = options.find((opt) => opt.value === value)?.label;

  return (
    <DropdownMenu open={open} onOpenChange={setOpen}>
      <DropdownMenuTrigger
        render={
          <HeaderFilterTrigger
            label={label}
            activeValue={activeValue}
            open={open}
          />
        }
      />
      <DropdownMenuContent align="end" className="min-w-44">
        {options.map((opt) => {
          const selected = opt.value === value;
          return (
            <DropdownMenuItem
              key={opt.value}
              className="gap-x-2"
              onClick={() => onChange(selected ? undefined : opt.value)}
            >
              <Check
                aria-hidden="true"
                className={cn(
                  "size-3.5 shrink-0",
                  selected ? "text-accent" : "text-transparent"
                )}
              />
              <span className="truncate">{opt.label}</span>
            </DropdownMenuItem>
          );
        })}
        {value && (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuItem
              className="text-control-light"
              onClick={() => onChange(undefined)}
            >
              {t("common.clear")}
            </DropdownMenuItem>
          </>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function IssueSortDropdown({
  orderBy,
  onOrderByChange,
}: {
  orderBy: string;
  onOrderByChange: (v: string) => void;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);

  const sortOptions = useMemo(
    () => [
      { key: "create_time desc", label: t("issue.sort.newest") },
      { key: "create_time asc", label: t("issue.sort.oldest") },
      { key: "update_time desc", label: t("issue.sort.recently-updated") },
      {
        key: "update_time asc",
        label: t("issue.sort.least-recently-updated"),
      },
    ],
    [t]
  );

  if (!orderBy) {
    return (
      <span className="inline-flex items-center gap-1 px-2 text-xs font-medium text-control-light">
        <ArrowUpDown aria-hidden="true" className="size-3.5" />
        <span className="sr-only">{t("issue.sort.sort")}: </span>
        {t("issue.sort.relevance")}
      </span>
    );
  }
  const activeSort = sortOptions.find((option) => option.key === orderBy);

  return (
    <DropdownMenu open={open} onOpenChange={setOpen}>
      <DropdownMenuTrigger
        render={
          <Button
            type="button"
            appearance="secondary"
            size="sm"
            aria-label={
              activeSort
                ? `${t("issue.sort.sort")}: ${activeSort.label}`
                : t("issue.sort.sort")
            }
            className="gap-1 px-2 font-medium text-control-light hover:bg-control-bg-hover hover:text-main"
          >
            <ArrowUpDown aria-hidden="true" className="size-3.5 shrink-0" />
            <span>{activeSort?.label ?? t("issue.sort.sort")}</span>
            <ChevronDown
              aria-hidden="true"
              className={cn(
                "size-3.5 shrink-0 text-control-light transition-transform",
                open && "rotate-180"
              )}
            />
          </Button>
        }
      />
      <DropdownMenuContent align="end" className="min-w-48">
        {sortOptions.map((opt) => (
          <DropdownMenuItem
            key={opt.key}
            className="gap-x-2"
            onClick={() => onOrderByChange(opt.key)}
          >
            <Check
              aria-hidden="true"
              className={cn(
                "size-3.5 shrink-0",
                orderBy === opt.key ? "text-accent" : "text-transparent"
              )}
            />
            {opt.label}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function DensityToggle({
  density,
  onChange,
}: {
  density: IssueListDensity;
  onChange: (next: IssueListDensity) => void;
}) {
  const { t } = useTranslation();
  return (
    <div
      role="group"
      aria-label={t("issue.list.density")}
      className="inline-flex items-center rounded-xs border border-control-border bg-background p-0.5"
    >
      <IconButton
        type="button"
        size="xs"
        icon={Rows2}
        tooltip
        aria-label={t("issue.list.comfortable")}
        aria-pressed={density === "comfortable"}
        className={cn(
          density === "comfortable"
            ? "bg-selected text-selected-text hover:bg-selected-hover"
            : "text-control-light hover:text-main"
        )}
        onClick={() => onChange("comfortable")}
      />
      <IconButton
        type="button"
        size="xs"
        icon={AlignJustify}
        tooltip
        aria-label={t("issue.list.compact")}
        aria-pressed={density === "compact"}
        className={cn(
          density === "compact"
            ? "bg-selected text-selected-text hover:bg-selected-hover"
            : "text-control-light hover:text-main"
        )}
        onClick={() => onChange("compact")}
      />
    </div>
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

function useProjectIssueLabels(projectName?: string): Label[] {
  const [projectLabels, setProjectLabels] = useState<Label[]>([]);

  useEffect(() => {
    if (!projectName || !isValidProjectName(projectName)) {
      setProjectLabels([]);
      return;
    }
    let canceled = false;
    useAppStore
      .getState()
      .getOrFetchProjectByName(projectName)
      .then((project) => {
        if (canceled) return;
        const labels = new Map<string, Label>();
        for (const label of project.issueLabels) {
          labels.set(
            `${label.value}-${label.color ? colorToHex(label.color) : ""}`,
            label
          );
        }
        setProjectLabels([...labels.values()]);
      })
      .catch(() => {
        if (!canceled) setProjectLabels([]);
      });
    return () => {
      canceled = true;
    };
  }, [projectName]);

  return projectLabels;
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
  orderBy = DEFAULT_ISSUE_ORDER_BY,
  onOrderByChange,
  projectName,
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
  orderBy?: string;
  onOrderByChange?: (orderBy: string) => void;
  projectName?: string;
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
  const warningId = useId();
  const [density, setDensity] = useState<IssueListDensity>(readStoredDensity);
  const projectLabels = useProjectIssueLabels(projectName);

  const handleDensityChange = useCallback((next: IssueListDensity) => {
    setDensity(next);
    writeStoredDensity(next);
  }, []);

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

  // Status quick filters (Open / Closed) in list header
  const statuses = getValuesFromSearchParams(params, "status");
  const isOpenActive =
    statuses.length === 1 && statuses[0] === IssueStatus[IssueStatus.OPEN];
  const isClosedActive =
    statuses.includes(IssueStatus[IssueStatus.DONE]) &&
    !statuses.includes(IssueStatus[IssueStatus.OPEN]);

  const toggleOpenStatus = useCallback(() => {
    if (isOpenActive) {
      onParamsChange(replaceScopeValues(params, "status", []));
    } else {
      onParamsChange(
        replaceScopeValues(params, "status", [IssueStatus[IssueStatus.OPEN]])
      );
    }
  }, [isOpenActive, params, onParamsChange]);

  const toggleClosedStatus = useCallback(() => {
    if (isClosedActive) {
      onParamsChange(replaceScopeValues(params, "status", []));
      return;
    }
    const isPendingApproval =
      getValueFromSearchParams(params, "approval") ===
      ApprovalStatus[ApprovalStatus.PENDING];
    const baseScopes = params.scopes.filter((s) => {
      if (s.id === "status") return false;
      if (
        isPendingApproval &&
        (s.id === "approval" || s.id === "current-approver")
      ) {
        return false;
      }
      return true;
    });
    onParamsChange({
      ...params,
      scopes: [
        ...baseScopes,
        { id: "status", value: IssueStatus[IssueStatus.DONE] },
        { id: "status", value: IssueStatus[IssueStatus.CANCELED] },
      ],
    });
  }, [isClosedActive, params, onParamsChange]);

  const typeOptions = useMemo(
    () => [
      {
        value: Issue_Type[Issue_Type.DATABASE_CHANGE],
        label: t(
          "issue.advanced-search.scope.issue-type.value.database-change"
        ),
      },
      {
        value: Issue_Type[Issue_Type.ROLE_GRANT],
        label: t("issue.advanced-search.scope.issue-type.value.role-grant"),
      },
      {
        value: Issue_Type[Issue_Type.ACCESS_GRANT],
        label: t("issue.advanced-search.scope.issue-type.value.access-grant"),
      },
    ],
    [t]
  );

  const riskOptions = useMemo(
    () => [
      { value: RiskLevel[RiskLevel.HIGH], label: t("issue.risk-level.high") },
      {
        value: RiskLevel[RiskLevel.MODERATE],
        label: t("issue.risk-level.moderate"),
      },
      { value: RiskLevel[RiskLevel.LOW], label: t("issue.risk-level.low") },
    ],
    [t]
  );

  const approvalOptions = useMemo(
    () => [
      {
        value: ApprovalStatus[ApprovalStatus.CHECKING],
        label: t("issue.advanced-search.scope.approval.value.checking"),
      },
      {
        value: ApprovalStatus[ApprovalStatus.PENDING],
        label: t("issue.advanced-search.scope.approval.value.pending"),
      },
      {
        value: ApprovalStatus[ApprovalStatus.APPROVED],
        label: t("issue.advanced-search.scope.approval.value.approved"),
      },
      {
        value: ApprovalStatus[ApprovalStatus.REJECTED],
        label: t("issue.advanced-search.scope.approval.value.rejected"),
      },
      {
        value: ApprovalStatus[ApprovalStatus.SKIPPED],
        label: t("issue.advanced-search.scope.approval.value.skipped"),
      },
    ],
    [t]
  );

  const labelOptions = useMemo(
    () =>
      projectLabels.map((label) => ({
        value: label.value,
        label: label.value,
        swatchColor: label.color ? colorToHex(label.color) : undefined,
      })),
    [projectLabels]
  );

  // Bulk action availability
  const canClose = canTransition(selected, "CLOSE");
  const canReopen = canTransition(selected, "REOPEN");
  const firstProject = selected[0] ? issueProjectName(selected[0]) : "";
  const blockedReason =
    selected.length === 0 || canClose || canReopen
      ? undefined
      : selected.some((issue) => issueProjectName(issue) !== firstProject)
        ? t("issue.batch-transition.single-project")
        : t("issue.batch-transition.mixed-status");

  const showSelectionScope =
    selection.selectedCount !== selection.loadedCount ||
    selection.eligibleCount !== selection.loadedCount;

  const isFatalFailure = failure === "initial" || failure === "denied";

  const selectAllCheckbox = (
    <Checkbox
      aria-label={t("list.select-loaded", { n: selection.eligibleCount })}
      checked={isFatalFailure ? false : selection.checked}
      disabled={isFatalFailure || eligible.length === 0}
      onCheckedChange={() => setSelectedNames(selection.toggle())}
    />
  );

  const filterHeader = (
    <div className="flex min-h-10 flex-wrap items-center justify-between gap-2 px-4 py-1.5">
      <div className="flex items-center gap-x-2">
        {selectAllCheckbox}
        <div className="flex items-center gap-x-1">
          <Button
            type="button"
            appearance="secondary"
            size="sm"
            aria-pressed={isOpenActive}
            className={cn(
              "px-2",
              isOpenActive
                ? "font-semibold text-main"
                : "font-normal text-control-light hover:text-main"
            )}
            onClick={toggleOpenStatus}
          >
            {t("issue.table.open")}
          </Button>
          <Button
            type="button"
            appearance="secondary"
            size="sm"
            aria-pressed={isClosedActive}
            className={cn(
              "px-2",
              isClosedActive
                ? "font-semibold text-main"
                : "font-normal text-control-light hover:text-main"
            )}
            onClick={toggleClosedStatus}
          >
            {t("issue.table.closed")}
          </Button>
        </div>
      </div>

      <div className="flex flex-wrap items-center gap-1">
        <AuthorFilterMenu
          value={getValueFromSearchParams(params, "creator") || undefined}
          onChange={(email) =>
            onParamsChange(
              replaceScopeValues(params, "creator", email ? [email] : [])
            )
          }
        />
        <MultiOptionFilterMenu
          label={t("issue.filter.type")}
          values={getValuesFromSearchParams(params, "issue-type")}
          options={typeOptions}
          onToggle={(value) =>
            onParamsChange(toggleMultiScopeValue(params, "issue-type", value))
          }
          onClear={() =>
            onParamsChange(replaceScopeValues(params, "issue-type", []))
          }
        />
        <MultiOptionFilterMenu
          label={t("issue.filter.risk")}
          values={getValuesFromSearchParams(params, "risk-level")}
          options={riskOptions}
          onToggle={(value) =>
            onParamsChange(toggleMultiScopeValue(params, "risk-level", value))
          }
          onClear={() =>
            onParamsChange(replaceScopeValues(params, "risk-level", []))
          }
        />
        <SingleOptionFilterMenu
          label={t("issue.filter.approval")}
          value={getValueFromSearchParams(params, "approval") || undefined}
          options={approvalOptions}
          onChange={(value) => {
            const next = replaceScopeValues(
              params,
              "approval",
              value ? [value] : []
            );
            // The waiting view's current approver requires a pending step.
            onParamsChange(
              value === ApprovalStatus[ApprovalStatus.PENDING]
                ? next
                : replaceScopeValues(next, "current-approver", [])
            );
          }}
        />
        {labelOptions.length > 0 && (
          <MultiOptionFilterMenu
            label={t("issue.filter.label")}
            values={getValuesFromSearchParams(params, "issue-label")}
            options={labelOptions}
            onToggle={(value) =>
              onParamsChange(
                toggleMultiScopeValue(params, "issue-label", value)
              )
            }
            onClear={() =>
              onParamsChange(replaceScopeValues(params, "issue-label", []))
            }
          />
        )}
        <TimeRangePicker
          appearance="ghost"
          params={params}
          onParamsChange={onParamsChange}
          label={t("common.created")}
        />
        {onOrderByChange && (
          <IssueSortDropdown
            orderBy={orderBy}
            onOrderByChange={onOrderByChange}
          />
        )}
        <DensityToggle density={density} onChange={handleDensityChange} />
      </div>
    </div>
  );

  return (
    <div className="flex flex-col gap-4">
      <ListResults
        resource="issues"
        failure={failure}
        onRetry={onRetry}
        fallback={
          <div className="overflow-hidden rounded-sm border border-block-border bg-control-bg">
            {filterHeader}
          </div>
        }
      >
        <div className="overflow-hidden rounded-sm border border-block-border">
          <div className="border-b border-block-border bg-control-bg">
            {/* Keep select-all in the same DOM position so Space retains focus. */}
            {selected.length > 0 ? (
              <div
                role="group"
                aria-label={t("common.n-selected", { n: selected.length })}
                className="flex min-h-10 flex-wrap items-center justify-between gap-2 px-4 py-1.5"
              >
                <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                  {selectAllCheckbox}
                  <span className="text-xs font-medium text-main tabular-nums">
                    {t("common.n-selected", { n: selected.length })}
                  </span>
                  {showSelectionScope && (
                    <span className="text-xs text-control-light tabular-nums">
                      {selection.eligibleCount === selection.loadedCount
                        ? t("list.loaded", { n: selection.loadedCount })
                        : t("list.eligible-loaded", {
                            n: selection.eligibleCount,
                            total: selection.loadedCount,
                          })}
                    </span>
                  )}
                </div>

                <div className="flex flex-wrap items-center gap-2">
                  <HeaderBulkActionButton
                    label={t("issue.batch-transition.close")}
                    disabled={!canClose}
                    describedBy={blockedReason ? warningId : undefined}
                    disabledReason={
                      canClose || blockedReason
                        ? undefined
                        : t("issue.batch-transition.not-allowed-tips", {
                            operation: t("issue.batch-transition.closed"),
                          })
                    }
                    onClick={() =>
                      setBatch({ action: "CLOSE", targets: selected })
                    }
                  />
                  <HeaderBulkActionButton
                    label={t("issue.batch-transition.reopen")}
                    disabled={!canReopen}
                    describedBy={blockedReason ? warningId : undefined}
                    disabledReason={
                      canReopen || blockedReason
                        ? undefined
                        : t("issue.batch-transition.not-allowed-tips", {
                            operation: t("issue.batch-transition.reopened"),
                          })
                    }
                    onClick={() =>
                      setBatch({ action: "REOPEN", targets: selected })
                    }
                  />
                </div>
              </div>
            ) : (
              filterHeader
            )}
            {blockedReason && (
              <div
                id={warningId}
                role="status"
                className="flex items-center gap-2 border-t border-block-border bg-warning/5 px-4 py-2 text-xs text-control"
              >
                <TriangleAlert
                  aria-hidden="true"
                  className="size-4 shrink-0 text-warning"
                />
                <span>{blockedReason}</span>
              </div>
            )}
          </div>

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
                density={density}
              />
            ))
          )}
        </div>
      </ListResults>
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

function HeaderBulkActionButton({
  label,
  disabled,
  describedBy,
  disabledReason,
  onClick,
}: {
  label: string;
  disabled: boolean;
  describedBy?: string;
  disabledReason?: string;
  onClick: () => void;
}) {
  const button = (
    <Button
      type="button"
      appearance="outline"
      size="sm"
      disabled={disabled}
      aria-describedby={describedBy}
      onClick={onClick}
    >
      {label}
    </Button>
  );
  if (disabled && disabledReason) {
    return (
      <Tooltip content={disabledReason} render={button}>
        {null}
      </Tooltip>
    );
  }
  return button;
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
  const projectLabels = useProjectIssueLabels(projectName);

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
                className="size-3 rounded-full"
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

function issueTypeLabel(
  type: Issue_Type,
  t: ReturnType<typeof useTranslation>["t"]
): string | undefined {
  switch (type) {
    case Issue_Type.DATABASE_CHANGE:
      return t("issue.advanced-search.scope.issue-type.value.database-change");
    case Issue_Type.ROLE_GRANT:
      return t("issue.advanced-search.scope.issue-type.value.role-grant");
    case Issue_Type.ACCESS_GRANT:
      return t("issue.advanced-search.scope.issue-type.value.access-grant");
    default:
      return undefined;
  }
}

export const IssueListItem = memo(function IssueListItem({
  issue,
  selected,
  onToggleSelection,
  onOpenIssue,
  highlightText = "",
  showProject = false,
  density = "comfortable",
}: {
  issue: Issue;
  selected: boolean;
  onToggleSelection?: (name: string) => void;
  onOpenIssue?: () => void;
  highlightText?: string;
  showProject?: boolean;
  density?: IssueListDensity;
}) {
  const { t } = useTranslation();
  const compact = density === "compact";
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
    !compact &&
    Boolean(highlightText) &&
    Boolean(issue.description) &&
    highlightWords.some((word) =>
      issue.description.toLowerCase().includes(word)
    );

  const typeLabel = issueTypeLabel(issue.type, t);
  const showRowRisk =
    issue.riskLevel === RiskLevel.HIGH ||
    issue.riskLevel === RiskLevel.MODERATE;

  const projectLink =
    showProject && issueProject ? (
      <RouterLink
        className="shrink-0 font-medium text-control-light hover:text-main hover:underline"
        to={{
          name: PROJECT_V1_ROUTE_DETAIL,
          params: {
            projectId: extractProjectResourceName(issueProject.name),
          },
        }}
        onClick={(e) => {
          e.stopPropagation();
        }}
      >
        {issueProject.title}
      </RouterLink>
    ) : null;

  return (
    <div
      data-slot="issue-list-item"
      data-testid="issue-list-item"
      data-density={density}
      data-state={selected ? "selected" : undefined}
      data-scroll-restoration-anchor={issue.name}
      className={cn(
        "flex cursor-pointer items-start gap-x-2 border-b border-block-border px-4 transition-colors last:border-b-0 hover:bg-control-bg/60",
        "data-[state=selected]:bg-choice-bg data-[state=selected]:hover:bg-choice-hover",
        "data-[state=selected]:inset-shadow-[3px_0_0] data-[state=selected]:inset-shadow-choice",
        compact ? "py-2" : "py-3"
      )}
      onClick={onRowClick}
    >
      <div
        className={cn(
          "flex h-5 shrink-0 items-center",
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

      <div className="flex min-w-0 flex-1 flex-col gap-y-1.5 sm:flex-row sm:items-center sm:justify-between sm:gap-x-4">
        <div className="min-w-0 flex-1">
          <IssueSummary
            issue={issue}
            compact={compact}
            titleContent={
              issue.title ? (
                <RouterLink
                  to={issueUrl}
                  className="block min-w-0 text-sm font-medium text-main hover:text-accent hover:underline"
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
                  className="truncate text-sm font-medium italic text-control-placeholder hover:underline"
                  onClick={onTitleClick}
                >
                  {t("common.untitled")}
                </RouterLink>
              )
            }
            titleTrailing={
              <>
                {compact && projectLink && (
                  <span className="inline-flex items-center gap-x-1.5 text-xs">
                    {projectLink}
                  </span>
                )}
                {compact && (
                  <IssueRisk presentation="list" riskLevel={issue.riskLevel} />
                )}
                {labels.map((label: Label) => (
                  <IssueLabel key={label.value} label={label} />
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
            metadataLeading={
              projectLink ? (
                <>
                  {projectLink}
                  <span>&middot;</span>
                </>
              ) : undefined
            }
            metadataTrailing={
              <>
                {typeLabel && (
                  <>
                    <span>&middot;</span>
                    <span>{typeLabel}</span>
                  </>
                )}
                {showRowRisk && (
                  <>
                    <span>&middot;</span>
                    <IssueRisk
                      presentation="list"
                      showLabel
                      riskLevel={issue.riskLevel}
                    />
                  </>
                )}
              </>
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
      <div className="flex shrink-0 items-center">
        <Badge variant="default">
          {t("custom-approval.issue-review.generating-approval-flow")}
        </Badge>
      </div>
    );
  }

  const ratioText = `${issue.approvers.length}/${approvalSteps.length}`;
  const progressAccessibleLabel = t("issue.table.approval-progress", {
    approved: issue.approvers.length,
    total: approvalSteps.length,
  });

  if (approvalSteps.length > 0) {
    const status = issue.approvalStatus;
    if (status === ApprovalStatus.APPROVED) {
      return (
        <div className="flex shrink-0 items-center gap-x-2">
          <Badge variant="success">{t("issue.table.approved")}</Badge>
          <span
            aria-label={progressAccessibleLabel}
            className="text-xs text-control-light tabular-nums whitespace-nowrap"
          >
            {ratioText}
          </span>
        </div>
      );
    }
    if (status === ApprovalStatus.REJECTED) {
      return (
        <div className="flex shrink-0 items-center gap-x-2">
          <Badge variant="warning">{t("common.rejected")}</Badge>
          <span
            aria-label={progressAccessibleLabel}
            className="text-xs text-control-light tabular-nums whitespace-nowrap"
          >
            {ratioText}
          </span>
        </div>
      );
    }
    if (status === ApprovalStatus.PENDING) {
      const currentRoleIndex = issue.approvers.length;
      const role = approvalSteps[currentRoleIndex];
      const roleName = role ? displayRoleTitleFromList(role, roleList) : "";
      return (
        <div className="flex shrink-0 items-center gap-x-2 text-xs">
          {roleName && (
            <span className="truncate text-control-light">{roleName}</span>
          )}
          <span
            aria-label={progressAccessibleLabel}
            className="inline-flex shrink-0 items-center gap-x-1 font-medium text-control tabular-nums whitespace-nowrap"
          >
            <CircleDashed
              aria-hidden="true"
              className="size-3.5 text-control-light"
            />
            {ratioText}
          </span>
        </div>
      );
    }
  }

  return (
    <div className="flex shrink-0 items-center">
      <Badge variant="default">{t("custom-approval.approval-flow.skip")}</Badge>
    </div>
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

        <SheetBody className="gap-y-4 p-6">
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
            {loading && <Loader2 className="size-4 animate-spin" />}
            {t("common.confirm")}
          </Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  );
}
