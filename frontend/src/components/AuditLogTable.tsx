import { create } from "@bufbuild/protobuf";
import dayjs from "dayjs";
import {
  AlertCircle,
  Ban,
  Check,
  ChevronDown,
  ChevronRight,
  Download,
  ExternalLink,
  Search,
  X,
} from "lucide-react";
import {
  Fragment,
  memo,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { auditLogServiceClientConnect } from "@/api";
import { ALL_METHODS_WITH_AUDIT } from "@/api/methods";
import type { SearchParams, ValueOption } from "@/components/AdvancedSearch";
import {
  extractAuditResult,
  extractAuditTarget,
  formatAuditAction,
  formatAuditServiceDataJson,
  formatAuditStatusJson,
  formatPrettyJson,
} from "@/components/audit-log-format";
import { HumanizeTs } from "@/components/HumanizeTs";
import { RouterLink } from "@/components/RouterLink";
import { TimeRangePicker } from "@/components/TimeRangePicker";
import { formatRangeScope, quickRange } from "@/components/time-range";
import { Alert, AlertActions } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { CopyButton } from "@/components/ui/copy-button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { IconButton } from "@/components/ui/icon-button";
import { Input } from "@/components/ui/input";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { BlockTooltip, Tooltip } from "@/components/ui/tooltip";
import { usePlanFeature, useWorkspaceResourceName } from "@/hooks/useAppState";
import { PagedTableFooter } from "@/hooks/usePagedData";
import {
  getPageSizeOptions,
  useSessionPageSize,
} from "@/hooks/useSessionPageSize";
import { cn } from "@/lib/utils";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import {
  getProjectIdPlanUidStageUidFromRolloutName,
  planNamePrefix,
  projectNamePrefix,
  serviceAccountNamePrefix,
  userNamePrefix,
  workloadIdentityNamePrefix,
} from "@/stores/modules/v1/common";
import { getTimeForPbTimestampProtoEs } from "@/types";
import { DEBOUNCE_SEARCH_DELAY } from "@/types/common";
import type {
  AuditLog,
  FederatedIdentity,
  MCPDelegation,
} from "@/types/proto-es/v1/audit_log_service_pb";
import {
  AuditLog_Severity,
  ExportAuditLogsRequestSchema,
  SearchAuditLogsRequestSchema,
} from "@/types/proto-es/v1/audit_log_service_pb";
import { ExportFormat } from "@/types/proto-es/v1/common_pb";
import { IssueService } from "@/types/proto-es/v1/issue_service_pb";
import { PlanService } from "@/types/proto-es/v1/plan_service_pb";
import { RolloutService } from "@/types/proto-es/v1/rollout_service_pb";
import { SQLService } from "@/types/proto-es/v1/sql_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import { AccountType, getAccountTypeByEmail } from "@/types/v1/user";
import { getDefaultPagination, humanizeDurationV1 } from "@/utils";
import { isValidEmail } from "@/utils/util";
import { celString, celTimestampString } from "@/utils/v1/celLiteral";

// ============================================================
// Filter helpers
// ============================================================

interface AuditLogFilter {
  method?: string;
  level?: AuditLog_Severity;
  actor?: string;
  createdTsAfter?: number;
  createdTsBefore?: number;
}

function uniqueValueOptions(options: ValueOption[]): ValueOption[] {
  return [...new Map(options.map((option) => [option.value, option])).values()];
}

const ACTOR_NAME_PREFIXES = [
  userNamePrefix,
  serviceAccountNamePrefix,
  workloadIdentityNamePrefix,
];

// Returns the resource name an actor value stands for, lowercased with the
// canonical prefix: account emails are stored lowercase. A bare email takes
// the account kind its domain names.
export function toActorName(value: string): string {
  const lowered = value.toLowerCase();
  const prefix = ACTOR_NAME_PREFIXES.find((candidate) =>
    lowered.startsWith(candidate.toLowerCase())
  );
  if (prefix) {
    return `${prefix}${lowered.slice(prefix.length)}`;
  }
  switch (getAccountTypeByEmail(lowered)) {
    case AccountType.SERVICE_ACCOUNT:
      return `${serviceAccountNamePrefix}${lowered}`;
    case AccountType.WORKLOAD_IDENTITY:
      return `${workloadIdentityNamePrefix}${lowered}`;
    default:
      return `${userNamePrefix}${lowered}`;
  }
}

function toActorOptions(
  accounts: Array<{ name: string; email: string; title: string }>
): ValueOption[] {
  return accounts.map((account) => ({
    value: account.name,
    keywords: [account.email, account.title],
  }));
}

function displayActorName(actor: string): string {
  if (!actor) return "-";
  if (actor.startsWith(userNamePrefix)) {
    return actor.slice(userNamePrefix.length);
  }
  return actor;
}

function buildFilterString(filter: AuditLogFilter): string {
  const parts: string[] = [];
  if (filter.method) parts.push(`method == ${celString(filter.method)}`);
  if (filter.level !== undefined)
    parts.push(`severity == ${celString(AuditLog_Severity[filter.level])}`);
  if (filter.actor) {
    const actor = toActorName(filter.actor);
    const legacyUser = `${userNamePrefix}${actor.slice(actor.indexOf("/") + 1)}`;
    parts.push(
      actor === legacyUser
        ? `actor == ${celString(actor)}`
        : `(actor == ${celString(actor)} || actor == ${celString(legacyUser)})`
    );
  }
  if (filter.createdTsAfter)
    parts.push(`create_time >= ${celTimestampString(filter.createdTsAfter)}`);
  if (filter.createdTsBefore)
    parts.push(`create_time <= ${celTimestampString(filter.createdTsBefore)}`);
  return parts.join(" && ");
}

function buildAuditLogFilter(params: SearchParams): AuditLogFilter {
  const filter: AuditLogFilter = {};
  const method = params.scopes.find((s) => s.id === "method")?.value;
  if (method) filter.method = method;
  const actor = params.scopes.find((s) => s.id === "actor")?.value;
  if (actor) filter.actor = actor;
  const level = params.scopes.find((s) => s.id === "level")?.value;
  if (level)
    filter.level = AuditLog_Severity[level as keyof typeof AuditLog_Severity];
  const created = params.scopes.find((s) => s.id === "created")?.value;
  if (created) {
    const parts = created.split(",");
    if (parts.length === 2) {
      filter.createdTsAfter = parseInt(parts[0], 10);
      filter.createdTsBefore = parseInt(parts[1], 10);
    }
  }
  return filter;
}

// ============================================================
// View link helper
// ============================================================

function AuditLogViewLink({ log }: { log: AuditLog }) {
  const { t } = useTranslation();
  const staticLink = getViewLink(log);

  // Only attempt the grant fallback when no static link is available.
  const grantName = useMemo(() => {
    if (staticLink) return null;
    try {
      const response = JSON.parse(log.response || "{}") as Record<
        string,
        unknown
      >;
      const value = response["appliedAccessGrant"];
      return typeof value === "string" && value ? value : null;
    } catch {
      return null;
    }
  }, [staticLink, log.response]);

  const fetchAccessGrant = useAppStore((s) => s.fetchAccessGrant);
  const grantIssue = useAppStore((s) =>
    grantName ? (s.accessGrantsByName[grantName]?.issue ?? "") : ""
  );

  useEffect(() => {
    if (grantName && !grantIssue) {
      void fetchAccessGrant(grantName);
    }
  }, [grantName, grantIssue, fetchAccessGrant]);

  const target = staticLink || grantIssue || null;
  if (!target) return null;
  const href = target.startsWith("/") ? target : `/${target}`;
  return (
    <RouterLink
      to={href}
      target="_blank"
      rel="noreferrer"
      className="inline-flex items-center gap-1 text-xs font-medium text-accent hover:text-main hover:underline"
    >
      {t("common.view")}
      <ExternalLink className="size-3 shrink-0" aria-hidden="true" />
    </RouterLink>
  );
}

function getViewLink(auditLog: AuditLog): string | null {
  let parsedRequest: Record<string, unknown>;
  let parsedResponse: Record<string, unknown>;
  try {
    parsedRequest = JSON.parse(auditLog.request || "{}") as Record<
      string,
      unknown
    >;
    parsedResponse = JSON.parse(auditLog.response || "{}") as Record<
      string,
      unknown
    >;
  } catch {
    return null;
  }
  if (Boolean(parsedRequest["validateOnly"])) return null;
  const sections = auditLog.method.split("/").filter((i) => i);
  switch (sections[0]) {
    case RolloutService.typeName:
    case PlanService.typeName:
    case IssueService.typeName:
      return (parsedResponse["name"] as string) || null;
    case SQLService.typeName: {
      if (sections[1] !== "Export") return null;
      const name = parsedRequest["name"] as string | undefined;
      if (!name) return null;
      const [projectId, planId] =
        getProjectIdPlanUidStageUidFromRolloutName(name);
      if (!projectId || !planId) return null;
      return `${projectNamePrefix}${projectId}/${planNamePrefix}${planId}/rollout`;
    }
  }
  return null;
}

// ============================================================
// Actor provenance
// ============================================================

function ProvenanceField({
  label,
  value,
}: Readonly<{ label: string; value: string }>) {
  if (!value) return null;
  return (
    <div className="flex flex-col">
      <span className="opacity-70">{label}</span>
      <span className="font-mono break-all">{value}</span>
    </div>
  );
}

function McpProvenanceDetail({
  delegation,
}: Readonly<{ delegation: MCPDelegation }>) {
  const { t } = useTranslation();
  return (
    <div className="flex flex-col gap-y-1.5 text-xs">
      <span className="font-medium">{t("audit-log.mcp.origin")}</span>
      <ProvenanceField
        label={t("audit-log.mcp.correlation-id")}
        value={delegation.correlationId}
      />
      <ProvenanceField label={t("common.scope")} value={delegation.scope} />
      <ProvenanceField
        label={t("common.resource")}
        value={delegation.resource}
      />
      <ProvenanceField
        label={t("audit-log.mcp.client-id")}
        value={delegation.clientId}
      />
    </div>
  );
}

function FederatedIdentityDetail({
  identity,
}: Readonly<{ identity: FederatedIdentity }>) {
  const { t } = useTranslation();
  return (
    <div className="flex flex-col gap-y-1.5 text-xs">
      <span className="font-medium">
        {t("audit-log.federated-identity.origin")}
      </span>
      <ProvenanceField
        label={t("audit-log.federated-identity.subject")}
        value={identity.subject}
      />
      <ProvenanceField
        label={t("audit-log.federated-identity.issuer")}
        value={identity.issuer}
      />
    </div>
  );
}

function AuditLogActorCell({ log }: Readonly<{ log: AuditLog }>) {
  const { t } = useTranslation();
  const displayName = displayActorName(log.actor);
  const actor = (
    <div className="flex min-w-0 items-center gap-x-1.5">
      {log.actor ? (
        <BlockTooltip
          content={log.actor}
          popupClassName="break-all"
          render={<span className="min-w-0" />}
        >
          <span className="block truncate text-main">{displayName}</span>
        </BlockTooltip>
      ) : (
        <span className="text-control-light">-</span>
      )}
      {log.mcpDelegation && (
        <Tooltip
          content={<McpProvenanceDetail delegation={log.mcpDelegation} />}
          popupClassName="max-w-96"
        >
          <Badge className="shrink-0">{t("audit-log.mcp.badge")}</Badge>
        </Tooltip>
      )}
    </div>
  );
  if (!log.federatedIdentity) return actor;
  return (
    <div className="flex min-w-0 flex-col">
      {actor}
      <BlockTooltip
        content={<FederatedIdentityDetail identity={log.federatedIdentity} />}
        popupClassName="max-w-96"
        render={<span className="min-w-0" />}
      >
        <span className="block truncate text-xs text-control-light">
          {log.federatedIdentity.subject}
        </span>
      </BlockTooltip>
    </div>
  );
}

// ============================================================
// Filter Menus
// ============================================================

function FilterMenuTrigger({
  label,
  value,
  open,
  ...props
}: Readonly<{
  label: string;
  value?: string;
  open?: boolean;
}> &
  React.ComponentProps<typeof Button>) {
  return (
    <Button
      type="button"
      appearance="outline"
      size="md"
      className={cn(
        "max-w-64 justify-between gap-1.5 font-normal",
        value && "border-control-outline bg-control-bg/50"
      )}
      {...props}
    >
      <span className="truncate">
        <span className="text-control-light">{label}</span>
        {value ? (
          <>
            <span className="text-control-light">: </span>
            <span className="font-medium text-main">{value}</span>
          </>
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

function ActionFilterMenu({
  value,
  onChange,
}: Readonly<{
  value?: string;
  onChange: (method?: string) => void;
}>) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [activeIndex, setActiveIndex] = useState(0);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return ALL_METHODS_WITH_AUDIT;
    return ALL_METHODS_WITH_AUDIT.filter((m) => {
      const label = formatAuditAction(m).toLowerCase();
      return label.includes(q) || m.toLowerCase().includes(q);
    });
  }, [query]);

  useEffect(() => {
    setActiveIndex(0);
  }, [query, open]);

  return (
    <Popover
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (!next) setQuery("");
      }}
    >
      <PopoverTrigger
        render={
          <FilterMenuTrigger
            label={t("audit-log.table.action")}
            value={value ? formatAuditAction(value) : undefined}
            open={open}
          />
        }
      />
      <PopoverContent align="start" className="w-80 p-0">
        <div className="border-b border-block-border p-2">
          <div className="relative flex items-center">
            <Search
              aria-hidden="true"
              className="pointer-events-none absolute left-2.5 size-3.5 text-control-light"
            />
            <Input
              aria-label={t("audit-log.filter.search-action")}
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={t("audit-log.filter.search-action")}
              className="pl-8"
              onKeyDown={(e) => {
                if (e.key === "ArrowDown" && filtered.length > 0) {
                  e.preventDefault();
                  setActiveIndex((idx) => (idx + 1) % filtered.length);
                } else if (e.key === "ArrowUp" && filtered.length > 0) {
                  e.preventDefault();
                  setActiveIndex(
                    (idx) => (idx - 1 + filtered.length) % filtered.length
                  );
                } else if (e.key === "Enter" && filtered.length > 0) {
                  e.preventDefault();
                  const chosen = filtered[activeIndex] ?? filtered[0];
                  onChange(chosen === value ? undefined : chosen);
                  setOpen(false);
                }
              }}
            />
          </div>
        </div>
        <div className="max-h-64 overflow-y-auto p-1">
          {value && (
            <Button
              type="button"
              appearance="ghost"
              className="flex h-auto w-full items-center justify-between rounded-xs px-2.5 py-1.5 text-left text-compact font-normal text-control-light hover:bg-control-bg-hover hover:text-main"
              onClick={() => {
                onChange(undefined);
                setOpen(false);
              }}
            >
              <span>{t("audit-log.filter.all-actions")}</span>
            </Button>
          )}
          {filtered.length === 0 ? (
            <div className="px-2.5 py-4 text-center text-xs text-control-light">
              {t("common.no-data")}
            </div>
          ) : (
            filtered.map((method, idx) => {
              const selected = method === value;
              const active = idx === activeIndex;
              return (
                <Button
                  key={method}
                  type="button"
                  appearance="ghost"
                  className={cn(
                    "flex h-auto w-full items-start justify-between gap-2 rounded-xs px-2.5 py-1.5 text-left font-normal hover:bg-control-bg-hover",
                    active && !selected && "bg-control-bg-hover",
                    selected && "bg-selected text-selected-text"
                  )}
                  onMouseEnter={() => setActiveIndex(idx)}
                  onClick={() => {
                    onChange(selected ? undefined : method);
                    setOpen(false);
                  }}
                >
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-compact font-medium">
                      {formatAuditAction(method)}
                    </span>
                    <span className="block truncate font-mono text-xs text-control-light">
                      {method}
                    </span>
                  </span>
                  {selected && (
                    <Check
                      aria-hidden="true"
                      className="mt-0.5 size-3.5 shrink-0"
                    />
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

function isExplicitActorInput(raw: string): boolean {
  const trimmed = raw.trim();
  if (!trimmed) return false;
  const lowered = trimmed.toLowerCase();
  if (
    ACTOR_NAME_PREFIXES.some((prefix) =>
      lowered.startsWith(prefix.toLowerCase())
    )
  ) {
    return true;
  }
  return isValidEmail(trimmed);
}

function ActorFilterMenu({
  value,
  onSearch,
  onChange,
}: Readonly<{
  value?: string;
  onSearch: (keyword: string) => Promise<ValueOption[]>;
  onChange: (actor?: string) => void;
}>) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [options, setOptions] = useState<ValueOption[]>([]);
  const [loading, setLoading] = useState(false);
  const [activeIndex, setActiveIndex] = useState(0);
  const seqRef = useRef(0);

  useEffect(() => {
    if (!open) return;
    const seq = ++seqRef.current;
    setLoading(true);
    const timer = setTimeout(() => {
      void onSearch(query)
        .then((res) => {
          if (seq === seqRef.current) {
            setOptions(res);
            setActiveIndex(0);
          }
        })
        .finally(() => {
          if (seq === seqRef.current) setLoading(false);
        });
    }, DEBOUNCE_SEARCH_DELAY);
    return () => clearTimeout(timer);
  }, [open, query, onSearch]);

  return (
    <Popover
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (!next) {
          setQuery("");
          setActiveIndex(0);
        }
      }}
    >
      <PopoverTrigger
        render={
          <FilterMenuTrigger
            label={t("audit-log.table.actor")}
            value={value ? displayActorName(value) : undefined}
            open={open}
          />
        }
      />
      <PopoverContent align="start" className="w-80 p-0">
        <div className="border-b border-block-border p-2">
          <div className="relative flex items-center">
            <Search
              aria-hidden="true"
              className="pointer-events-none absolute left-2.5 size-3.5 text-control-light"
            />
            <Input
              aria-label={t("audit-log.filter.search-actor")}
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={t("audit-log.filter.search-actor")}
              className="pl-8"
              onKeyDown={(e) => {
                if (e.key === "ArrowDown" && options.length > 0) {
                  e.preventDefault();
                  setActiveIndex((idx) => (idx + 1) % options.length);
                } else if (e.key === "ArrowUp" && options.length > 0) {
                  e.preventDefault();
                  setActiveIndex(
                    (idx) => (idx - 1 + options.length) % options.length
                  );
                } else if (e.key === "Enter") {
                  e.preventDefault();
                  if (!loading && options.length > 0) {
                    const chosen = options[activeIndex] ?? options[0];
                    onChange(chosen.value === value ? undefined : chosen.value);
                    setOpen(false);
                  } else if (isExplicitActorInput(query)) {
                    onChange(query.trim());
                    setOpen(false);
                  }
                }
              }}
            />
          </div>
        </div>
        <div className="max-h-64 overflow-y-auto p-1">
          {value && (
            <Button
              type="button"
              appearance="ghost"
              className="flex h-auto w-full items-center justify-between rounded-xs px-2.5 py-1.5 text-left text-compact font-normal text-control-light hover:bg-control-bg-hover hover:text-main"
              onClick={() => {
                onChange(undefined);
                setOpen(false);
              }}
            >
              <span>{t("audit-log.filter.all-actors")}</span>
            </Button>
          )}
          {loading ? (
            <div className="px-2.5 py-4 text-center text-xs text-control-light">
              {t("common.loading")}
            </div>
          ) : options.length === 0 ? (
            <div className="px-2.5 py-4 text-center text-xs text-control-light">
              {t("common.no-data")}
            </div>
          ) : (
            options.map((opt, idx) => {
              const selected = opt.value === value;
              const active = idx === activeIndex;
              return (
                <Button
                  key={opt.value}
                  type="button"
                  appearance="ghost"
                  className={cn(
                    "flex h-auto w-full items-center justify-between gap-2 rounded-xs px-2.5 py-1.5 text-left text-compact font-normal hover:bg-control-bg-hover",
                    active && !selected && "bg-control-bg-hover",
                    selected && "bg-selected text-selected-text"
                  )}
                  onMouseEnter={() => setActiveIndex(idx)}
                  onClick={() => {
                    onChange(selected ? undefined : opt.value);
                    setOpen(false);
                  }}
                >
                  <span className="min-w-0 flex-1 truncate">
                    {displayActorName(opt.value)}
                  </span>
                  {selected && (
                    <Check aria-hidden="true" className="size-3.5 shrink-0" />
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

const SEVERITY_OPTIONS = Object.keys(AuditLog_Severity).filter(
  (v) => Number.isNaN(Number(v)) && v !== "SEVERITY_UNSPECIFIED"
) as Array<keyof typeof AuditLog_Severity>;

function SeverityFilterMenu({
  value,
  onChange,
}: Readonly<{
  value?: AuditLog_Severity;
  onChange: (level?: AuditLog_Severity) => void;
}>) {
  const { t } = useTranslation();
  const selectedName =
    value !== undefined ? AuditLog_Severity[value] : undefined;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <FilterMenuTrigger
            label={t("audit-log.table.level")}
            value={selectedName}
          />
        }
      />
      <DropdownMenuContent align="start" className="min-w-44">
        {selectedName && (
          <>
            <DropdownMenuItem onClick={() => onChange(undefined)}>
              {t("audit-log.filter.all-levels")}
            </DropdownMenuItem>
            <DropdownMenuSeparator />
          </>
        )}
        {SEVERITY_OPTIONS.map((name) => {
          const enumVal = AuditLog_Severity[name];
          const selected = enumVal === value;
          return (
            <DropdownMenuItem
              key={name}
              onClick={() => onChange(selected ? undefined : enumVal)}
              className="flex items-center justify-between gap-2"
            >
              <span>{name}</span>
              {selected && <Check aria-hidden="true" className="size-3.5" />}
            </DropdownMenuItem>
          );
        })}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

const EMPTY_PROJECTS: readonly { name: string; title: string }[] = [];

function ProjectFilterMenu({
  value,
  onChange,
}: Readonly<{
  value?: string;
  onChange: (projectName?: string) => void;
}>) {
  const { t } = useTranslation();
  const projects = useAppStore((s) => s.projectList ?? EMPTY_PROJECTS);
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return projects;
    return projects.filter(
      (p) =>
        p.title.toLowerCase().includes(q) || p.name.toLowerCase().includes(q)
    );
  }, [projects, query]);

  const selectedProject = projects.find((p) => p.name === value);
  const displayValue =
    selectedProject?.title ??
    (value ? value.replace(projectNamePrefix, "") : undefined);

  if (projects.length === 0 && !value) return null;

  return (
    <Popover
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (!next) setQuery("");
      }}
    >
      <PopoverTrigger
        render={
          <FilterMenuTrigger
            label={t("common.project")}
            value={displayValue}
            open={open}
          />
        }
      />
      <PopoverContent align="start" className="w-72 p-0">
        <div className="border-b border-block-border p-2">
          <div className="relative flex items-center">
            <Search
              aria-hidden="true"
              className="pointer-events-none absolute left-2.5 size-3.5 text-control-light"
            />
            <Input
              aria-label={t("common.search")}
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={t("common.search")}
              className="pl-8"
            />
          </div>
        </div>
        <div className="max-h-64 overflow-y-auto p-1">
          {value && (
            <Button
              type="button"
              appearance="ghost"
              className="flex h-auto w-full items-center justify-between rounded-xs px-2.5 py-1.5 text-left text-compact font-normal text-control-light hover:bg-control-bg-hover hover:text-main"
              onClick={() => {
                onChange(undefined);
                setOpen(false);
              }}
            >
              <span>{t("audit-log.filter.all-projects")}</span>
            </Button>
          )}
          {filtered.length === 0 ? (
            <div className="px-2.5 py-4 text-center text-xs text-control-light">
              {t("common.no-data")}
            </div>
          ) : (
            filtered.map((project) => {
              const selected = project.name === value;
              return (
                <Button
                  key={project.name}
                  type="button"
                  appearance="ghost"
                  className={cn(
                    "flex h-auto w-full items-center justify-between gap-2 rounded-xs px-2.5 py-1.5 text-left text-compact font-normal hover:bg-control-bg-hover",
                    selected && "bg-selected text-selected-text"
                  )}
                  onClick={() => {
                    onChange(selected ? undefined : project.name);
                    setOpen(false);
                  }}
                >
                  <span className="min-w-0 flex-1 truncate">
                    {project.title}
                  </span>
                  {selected && (
                    <Check aria-hidden="true" className="size-3.5 shrink-0" />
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

// ============================================================
// ExportDropdown
// ============================================================

function ExportDropdown({
  disabled,
  tooltip,
  onExport,
}: {
  disabled: boolean;
  tooltip: string;
  onExport: (format: ExportFormat) => void;
}) {
  const { t } = useTranslation();
  const formats = [
    { format: ExportFormat.CSV, label: "CSV" },
    { format: ExportFormat.JSON, label: "JSON" },
    { format: ExportFormat.XLSX, label: "XLSX" },
  ];

  return (
    <Tooltip content={tooltip}>
      <span className="inline-flex">
        <DropdownMenu>
          <DropdownMenuTrigger
            render={
              <Button appearance="outline" disabled={disabled}>
                <Download aria-hidden="true" />
                {t("common.export")}
                <ChevronDown
                  aria-hidden="true"
                  className="size-3.5 text-control-light"
                />
              </Button>
            }
          />
          <DropdownMenuContent align="end" className="min-w-[100px]">
            {formats.map(({ format, label }) => (
              <DropdownMenuItem key={label} onClick={() => onExport(format)}>
                {label}
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      </span>
    </Tooltip>
  );
}

// ============================================================
// Expandable detail panel
// ============================================================

function JsonDetailCard({
  title,
  json,
}: Readonly<{ title: string; json: string }>) {
  return (
    <div className="flex min-w-0 flex-col overflow-hidden rounded-sm border border-block-border bg-background">
      <div className="flex items-center justify-between border-b border-block-border px-3 py-2">
        <span className="text-xs font-medium text-main">{title}</span>
        <CopyButton content={json} size="xs" />
      </div>
      <pre className="max-h-72 overflow-auto p-3 font-mono text-compact leading-5 text-main whitespace-pre-wrap wrap-anywhere">
        {json}
      </pre>
    </div>
  );
}

function AuditLogExpandedDetails({ log }: Readonly<{ log: AuditLog }>) {
  const { t } = useTranslation();
  const target = useMemo(() => extractAuditTarget(log), [log]);
  const requestJson = useMemo(
    () => formatPrettyJson(log.request),
    [log.request]
  );
  const responseJson = useMemo(
    () => formatPrettyJson(log.response),
    [log.response]
  );
  const statusJson = useMemo(() => formatAuditStatusJson(log), [log]);
  const serviceDataJson = useMemo(() => formatAuditServiceDataJson(log), [log]);

  const showStatusCard =
    Boolean(statusJson) &&
    ((log.status?.code ?? 0) !== 0 || (log.status?.details?.length ?? 0) > 0);

  return (
    <div className="flex flex-col gap-4 px-4 py-4 pl-11 max-md:pl-4">
      <dl className="grid grid-cols-1 gap-x-6 gap-y-3 sm:grid-cols-2 lg:grid-cols-4">
        <div className="min-w-0">
          <dt className="text-xs text-control-light">
            {t("audit-log.table.method")}
          </dt>
          <dd className="mt-0.5 font-mono text-compact text-main break-all">
            {log.method || "-"}
          </dd>
        </div>
        <div className="min-w-0">
          <dt className="text-xs text-control-light">
            {t("audit-log.table.target")}
          </dt>
          <dd className="mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-1 font-mono text-compact text-main break-all">
            <span>{target.rawResource || "-"}</span>
            <AuditLogViewLink log={log} />
          </dd>
        </div>
        <div className="min-w-0">
          <dt className="text-xs text-control-light">
            {t("audit-log.detail.ip-address")}
          </dt>
          <dd className="mt-0.5 font-mono text-compact text-main">
            {log.requestMetadata?.callerIp || "-"}
          </dd>
        </div>
        <div className="min-w-0">
          <dt className="text-xs text-control-light">
            {t("audit-log.table.latency")}
          </dt>
          <dd className="mt-0.5 text-compact text-main">
            {humanizeDurationV1(log.latency)}
          </dd>
        </div>
      </dl>

      {(requestJson || responseJson) && (
        <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
          {requestJson && (
            <JsonDetailCard
              title={t("audit-log.table.request")}
              json={requestJson}
            />
          )}
          {responseJson && (
            <JsonDetailCard
              title={t("audit-log.table.response")}
              json={responseJson}
            />
          )}
        </div>
      )}

      {(showStatusCard || serviceDataJson) && (
        <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
          {showStatusCard && (
            <JsonDetailCard
              title={t("audit-log.table.status")}
              json={statusJson}
            />
          )}
          {serviceDataJson && (
            <JsonDetailCard
              title={t("audit-log.table.service-data")}
              json={serviceDataJson}
            />
          )}
        </div>
      )}
    </div>
  );
}

// ============================================================
// Row component
// ============================================================

interface AuditLogRowProps {
  log: AuditLog;
  showProject: boolean;
  expanded: boolean;
  onToggle: () => void;
}

const AuditLogRowView = memo(function AuditLogRowView({
  log,
  showProject,
  expanded,
  onToggle,
}: AuditLogRowProps) {
  const { t } = useTranslation();
  const target = useMemo(() => extractAuditTarget(log), [log]);
  const result = useMemo(() => extractAuditResult(log), [log]);
  const actionLabel = useMemo(
    () => formatAuditAction(log.method),
    [log.method]
  );
  const colSpan = showProject ? 7 : 6;

  return (
    <Fragment>
      <TableRow
        className={cn(
          "cursor-pointer",
          expanded && "bg-control-bg/50 border-b-0"
        )}
        onClick={(e) => {
          const el = e.target as HTMLElement | null;
          if (el?.closest("a, button, [role='button']")) return;
          onToggle();
        }}
      >
        <TableCell className="w-10 align-top pr-0">
          <IconButton
            type="button"
            size="xs"
            icon={expanded ? ChevronDown : ChevronRight}
            aria-expanded={expanded}
            aria-label={
              expanded ? t("common.collapse") : t("common.view-details")
            }
            onClick={onToggle}
          />
        </TableCell>
        <TableCell className="w-40 align-top whitespace-nowrap text-control-light">
          {log.createTime ? (
            <HumanizeTs
              mode="datetime"
              truncate
              tsMs={getTimeForPbTimestampProtoEs(log.createTime)}
            />
          ) : (
            "-"
          )}
        </TableCell>
        <TableCell className="max-w-56 align-top overflow-hidden">
          <AuditLogActorCell log={log} />
        </TableCell>
        {showProject && (
          <TableCell className="max-w-36 align-top overflow-hidden">
            <span className="block truncate text-control-light">
              {target.projectId || "-"}
            </span>
          </TableCell>
        )}
        <TableCell className="max-w-52 align-top overflow-hidden">
          <span className="block truncate text-main">{actionLabel}</span>
        </TableCell>
        <TableCell className="min-w-56 align-top overflow-hidden">
          <div className="min-w-0">
            <div className="truncate">
              {(target.typeKey || target.fallbackTypeLabel) && (
                <span className="text-control-light">
                  {target.typeKey
                    ? t(target.typeKey)
                    : target.fallbackTypeLabel}
                  :{" "}
                </span>
              )}
              <span className="font-medium text-main">{target.primary}</span>
            </div>
            {target.secondary && (
              <div className="truncate text-xs text-control-light">
                {target.secondary.kind === "instance"
                  ? t("audit-log.target.instance-meta", {
                      value: target.secondary.value,
                    })
                  : t("audit-log.target.id-meta", {
                      value: target.secondary.value,
                    })}
              </div>
            )}
          </div>
        </TableCell>
        <TableCell className="w-28 align-top text-right whitespace-nowrap">
          {result === "denied" ? (
            <span className="inline-flex items-center justify-end gap-1 font-medium text-error">
              <Ban className="size-3.5 shrink-0" aria-hidden="true" />
              {t("audit-log.result.denied")}
            </span>
          ) : result === "error" ? (
            <span className="inline-flex items-center justify-end gap-1 font-medium text-error">
              <AlertCircle className="size-3.5 shrink-0" aria-hidden="true" />
              {t("audit-log.result.failed")}
            </span>
          ) : (
            <span className="text-control-light">
              {t("audit-log.result.ok")}
            </span>
          )}
        </TableCell>
      </TableRow>
      {expanded && (
        <TableRow className="bg-control-bg/50 hover:bg-control-bg/50">
          <TableCell colSpan={colSpan} className="p-0">
            <AuditLogExpandedDetails log={log} />
          </TableCell>
        </TableRow>
      )}
    </Fragment>
  );
});

// ============================================================
// AuditLogTable — shared component
// ============================================================

export interface AuditLogTableProps {
  /** Resource parent for the API call (e.g. "projects/-" or "projects/my-project"). */
  parent: string;
  /** Whether the caller can export audit logs. */
  canExport: boolean;
  /** Additional readonly scopes injected into the search params (e.g. project scope). */
  readonlyScopes?: Array<{ id: string; value: string }>;
}

export function AuditLogTable({
  parent,
  canExport,
  readonlyScopes,
}: AuditLogTableProps) {
  const { t } = useTranslation();
  const hasAuditLogFeature = usePlanFeature(PlanFeature.FEATURE_AUDIT_LOG);
  const workspaceResourceName = useWorkspaceResourceName();
  const isWorkspaceScope = parent === `${projectNamePrefix}-`;
  const [selectedProject, setSelectedProject] = useState<string | undefined>();
  const effectiveParent =
    isWorkspaceScope && selectedProject ? selectedProject : parent;
  const projectAccountParent =
    effectiveParent !== `${projectNamePrefix}-` &&
    effectiveParent.startsWith(projectNamePrefix)
      ? effectiveParent
      : "";

  const buildDefaultParams = useCallback((): SearchParams => {
    return {
      query: "",
      scopes: [
        ...(readonlyScopes?.map((s) => ({ ...s, readonly: true })) ?? []),
        {
          id: "created",
          value: formatRangeScope(quickRange("last-30-days")),
          readonly: true,
        },
      ],
    };
  }, [readonlyScopes]);

  const [searchParams, setSearchParams] =
    useState<SearchParams>(buildDefaultParams);

  // Reset search params when readonlyScopes change (e.g. navigating between projects).
  const prevReadonlyScopesRef = useRef(readonlyScopes);
  useEffect(() => {
    if (prevReadonlyScopesRef.current !== readonlyScopes) {
      prevReadonlyScopesRef.current = readonlyScopes;
      setSelectedProject(undefined);
      setSearchParams(buildDefaultParams());
    }
  }, [readonlyScopes, buildDefaultParams]);

  const updateScope = useCallback((id: string, value?: string) => {
    setSearchParams((prev) => {
      const rest = prev.scopes.filter((s) => s.id !== id);
      return {
        ...prev,
        scopes: value ? [...rest, { id, value }] : rest,
      };
    });
  }, []);

  const filter = useMemo(
    () => buildAuditLogFilter(searchParams),
    [searchParams]
  );

  // Data fetching
  const [auditLogs, setAuditLogs] = useState<AuditLog[]>([]);
  const [loading, setLoading] = useState(true);
  const [fetchError, setFetchError] = useState<string | null>(null);
  const nextPageTokenRef = useRef("");
  const [hasMore, setHasMore] = useState(false);
  const [isFetchingMore, setIsFetchingMore] = useState(false);
  const [pageSize, setPageSize] = useSessionPageSize("bb.audit-log-table");
  const fetchIdRef = useRef(0);

  // Expand state
  const [expandedKeys, setExpandedKeys] = useState<ReadonlySet<string>>(
    () => new Set()
  );
  const toggleExpanded = useCallback((key: string) => {
    setExpandedKeys((prev) => {
      const next = new Set(prev);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      return next;
    });
  }, []);

  // Sort state
  const [sortKey, setSortKey] = useState<string | null>(null);
  const [sortOrder, setSortOrder] = useState<"asc" | "desc">("asc");
  const orderBy = sortKey ? `${sortKey} ${sortOrder}` : "";

  const toggleSort = useCallback(
    (key: string) => {
      if (sortKey === key) {
        if (sortOrder === "asc") setSortOrder("desc");
        else {
          setSortKey(null);
          setSortOrder("asc");
        }
      } else {
        setSortKey(key);
        setSortOrder("asc");
      }
    },
    [sortKey, sortOrder]
  );

  const tRef = useRef(t);
  tRef.current = t;

  const fetchAuditLogs = useCallback(
    async (isRefresh: boolean) => {
      if (!hasAuditLogFeature) return;
      const currentFetchId = ++fetchIdRef.current;
      if (isRefresh) {
        setLoading(true);
        setFetchError(null);
      } else {
        setIsFetchingMore(true);
      }
      try {
        const token = isRefresh ? "" : nextPageTokenRef.current;
        const request = create(SearchAuditLogsRequestSchema, {
          parent: effectiveParent,
          filter: buildFilterString(filter),
          orderBy,
          pageSize,
          pageToken: token,
        });
        const resp =
          await auditLogServiceClientConnect.searchAuditLogs(request);
        if (currentFetchId !== fetchIdRef.current) return;
        if (isRefresh) {
          setAuditLogs(resp.auditLogs);
          setExpandedKeys(new Set());
        } else {
          setAuditLogs((prev) => [...prev, ...resp.auditLogs]);
        }
        nextPageTokenRef.current = resp.nextPageToken ?? "";
        setHasMore(Boolean(resp.nextPageToken));
      } catch (e) {
        if (e instanceof Error && e.name === "AbortError") return;
        const message =
          (e as { message?: string }).message || tRef.current("common.failed");
        if (isRefresh) {
          setAuditLogs([]);
          nextPageTokenRef.current = "";
          setHasMore(false);
          setFetchError(message);
        } else {
          pushNotification({
            module: "bytebase",
            style: "CRITICAL",
            title: tRef.current("common.failed"),
            description: message,
          });
        }
      } finally {
        if (currentFetchId === fetchIdRef.current) {
          setLoading(false);
          setIsFetchingMore(false);
        }
      }
    },
    [hasAuditLogFeature, effectiveParent, filter, orderBy, pageSize]
  );

  useEffect(() => {
    fetchAuditLogs(true);
  }, [fetchAuditLogs]);

  const loadMore = useCallback(() => {
    if (nextPageTokenRef.current && !isFetchingMore && !loading)
      fetchAuditLogs(false);
  }, [isFetchingMore, loading, fetchAuditLogs]);

  // Export
  const [exporting, setExporting] = useState(false);
  const handleExport = useCallback(
    async (format: ExportFormat) => {
      setExporting(true);
      try {
        let pageToken = "";
        const blobs: Uint8Array[] = [];
        do {
          const request = create(ExportAuditLogsRequestSchema, {
            parent: effectiveParent,
            filter: buildFilterString(filter),
            orderBy,
            format,
            pageSize: 5000,
            pageToken,
          });
          const resp =
            await auditLogServiceClientConnect.exportAuditLogs(request);
          blobs.push(resp.content);
          pageToken = resp.nextPageToken;
        } while (pageToken);

        for (let j = 0; j < blobs.length; j++) {
          const blob = new Blob([new Uint8Array(blobs[j]).buffer]);
          const url = URL.createObjectURL(blob);
          const a = document.createElement("a");
          a.href = url;
          a.download = `audit-log.file${j + 1}.${dayjs().format("YYYY-MM-DDTHH-mm-ss")}.${ExportFormat[format].toLowerCase()}`;
          a.click();
          URL.revokeObjectURL(url);
        }
      } catch (e) {
        pushNotification({
          module: "bytebase",
          style: "CRITICAL",
          title: t("common.failed"),
          description: (e as { message?: string }).message,
        });
      } finally {
        setExporting(false);
      }
    },
    [effectiveParent, filter, orderBy, t]
  );

  const disableExportTip = useMemo(() => {
    if (!filter.createdTsAfter || !filter.createdTsBefore)
      return t("audit-log.export-tooltip");
    if (
      filter.createdTsBefore - filter.createdTsAfter >
      30 * 24 * 60 * 60 * 1000
    )
      return t("audit-log.export-tooltip");
    return "";
  }, [filter, t]);

  const listUsers = useAppStore((state) => state.listUsers);
  const listServiceAccounts = useAppStore((state) => state.listServiceAccounts);
  const listWorkloadIdentities = useAppStore(
    (state) => state.listWorkloadIdentities
  );
  const searchActors = useCallback(
    async (keyword: string): Promise<ValueOption[]> => {
      const actor = toActorName(keyword.trim());
      // The account lists match display names and emails, not resource names.
      const query = actor.slice(actor.indexOf("/") + 1);
      const pageSize = getDefaultPagination();
      // The server checks the list permissions; silent keeps a denied list
      // from redirecting to /403, and allSettled then drops it.
      const accountParams = (parent: string) => ({
        parent,
        pageSize,
        showDeleted: false,
        filter: { query },
        skipCache: true,
        silent: true,
      });
      const accountParents = [
        workspaceResourceName,
        projectAccountParent,
      ].filter(Boolean);

      const results = await Promise.allSettled([
        listUsers({ pageSize, filter: { query } }).then(({ users }) =>
          toActorOptions(users)
        ),
        ...accountParents.map((parent) =>
          listServiceAccounts(accountParams(parent)).then(
            ({ serviceAccounts }) => toActorOptions(serviceAccounts)
          )
        ),
        ...accountParents.map((parent) =>
          listWorkloadIdentities(accountParams(parent)).then(
            ({ workloadIdentities }) => toActorOptions(workloadIdentities)
          )
        ),
      ]);
      // The lists reach only this page's parents and skip deleted accounts, so
      // a full service account or workload identity email is offered as typed.
      const typedAccount =
        isValidEmail(query) && !actor.startsWith(userNamePrefix)
          ? [{ value: actor, keywords: [query] }]
          : [];
      return uniqueValueOptions([
        ...typedAccount,
        ...results.flatMap((result) =>
          result.status === "fulfilled" ? result.value : []
        ),
      ]);
    },
    [
      listUsers,
      listServiceAccounts,
      listWorkloadIdentities,
      workspaceResourceName,
      projectAccountParent,
    ]
  );

  const hasActiveFilters = Boolean(
    filter.method ||
      filter.actor ||
      filter.level !== undefined ||
      selectedProject
  );
  const clearFilters = useCallback(() => {
    setSelectedProject(undefined);
    setSearchParams((prev) => ({
      ...prev,
      scopes: prev.scopes.filter(
        (s) => s.id !== "method" && s.id !== "actor" && s.id !== "level"
      ),
    }));
  }, []);

  const pageSizeOptions = getPageSizeOptions();
  const colSpan = isWorkspaceScope ? 7 : 6;

  return (
    <div className="flex flex-col gap-y-4">
      {/* Filter toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <TimeRangePicker
            params={searchParams}
            onParamsChange={setSearchParams}
            label={t("audit-log.filter.timeframe")}
          />
          <ActionFilterMenu
            value={filter.method}
            onChange={(method) => updateScope("method", method)}
          />
          <ActorFilterMenu
            value={filter.actor}
            onSearch={searchActors}
            onChange={(actor) => updateScope("actor", actor)}
          />
          <SeverityFilterMenu
            value={filter.level}
            onChange={(level) =>
              updateScope(
                "level",
                level !== undefined ? AuditLog_Severity[level] : undefined
              )
            }
          />
          {isWorkspaceScope && (
            <ProjectFilterMenu
              value={selectedProject}
              onChange={setSelectedProject}
            />
          )}
          {hasActiveFilters && (
            <Button
              type="button"
              appearance="ghost"
              size="md"
              onClick={clearFilters}
            >
              <X aria-hidden="true" className="size-3.5" />
              {t("common.clear")}
            </Button>
          )}
        </div>
        {canExport && (
          <ExportDropdown
            disabled={!hasAuditLogFeature || !!disableExportTip || exporting}
            tooltip={disableExportTip}
            onExport={handleExport}
          />
        )}
      </div>

      {/* Table */}
      {hasAuditLogFeature ? (
        <div>
          {fetchError ? (
            <Alert
              variant="error"
              title={t("common.failed")}
              description={fetchError}
              actions={
                <AlertActions>
                  <Button
                    type="button"
                    appearance="outline"
                    size="sm"
                    onClick={() => fetchAuditLogs(true)}
                  >
                    {t("common.retry")}
                  </Button>
                </AlertActions>
              }
            />
          ) : (
            <>
              <div className="overflow-x-auto rounded-sm border border-block-border">
                <Table>
                  <TableHeader>
                    <TableRow className="bg-control-bg">
                      <TableHead className="w-10 pr-0">
                        <span className="sr-only">
                          {t("common.view-details")}
                        </span>
                      </TableHead>
                      <TableHead
                        className="w-40 text-main whitespace-nowrap"
                        sortable
                        sortActive={sortKey === "create_time"}
                        sortDir={sortOrder}
                        onSort={() => toggleSort("create_time")}
                      >
                        {t("audit-log.table.created-ts")}
                      </TableHead>
                      <TableHead className="text-main whitespace-nowrap">
                        {t("audit-log.table.actor")}
                      </TableHead>
                      {isWorkspaceScope && (
                        <TableHead className="text-main whitespace-nowrap">
                          {t("common.project")}
                        </TableHead>
                      )}
                      <TableHead className="text-main whitespace-nowrap">
                        {t("audit-log.table.action")}
                      </TableHead>
                      <TableHead className="text-main whitespace-nowrap">
                        {t("audit-log.table.target")}
                      </TableHead>
                      <TableHead className="w-28 text-right text-main whitespace-nowrap">
                        {t("audit-log.table.result")}
                      </TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {loading && auditLogs.length === 0 ? (
                      <TableRow>
                        <TableCell
                          colSpan={colSpan}
                          className="py-8 text-center text-control-placeholder"
                        >
                          {t("common.loading")}
                        </TableCell>
                      </TableRow>
                    ) : auditLogs.length === 0 ? (
                      <TableRow>
                        <TableCell
                          colSpan={colSpan}
                          className="py-8 text-center text-control-placeholder"
                        >
                          {t("common.no-data")}
                        </TableCell>
                      </TableRow>
                    ) : (
                      auditLogs.map((log, idx) => {
                        const rowKey = log.name || String(idx);
                        return (
                          <AuditLogRowView
                            key={rowKey}
                            log={log}
                            showProject={isWorkspaceScope}
                            expanded={expandedKeys.has(rowKey)}
                            onToggle={() => toggleExpanded(rowKey)}
                          />
                        );
                      })
                    )}
                  </TableBody>
                </Table>
              </div>

              {/* Pagination footer */}
              <div className="mt-4">
                <PagedTableFooter
                  pageSize={pageSize}
                  pageSizeOptions={pageSizeOptions}
                  onPageSizeChange={setPageSize}
                  hasMore={hasMore}
                  isFetchingMore={isFetchingMore || loading}
                  onLoadMore={loadMore}
                />
              </div>
            </>
          )}
        </div>
      ) : (
        <div className="flex items-center justify-center rounded-sm border py-12 text-control-placeholder">
          {t("common.no-data")}
        </div>
      )}
    </div>
  );
}
