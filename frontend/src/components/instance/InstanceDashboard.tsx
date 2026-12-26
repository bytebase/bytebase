import { create } from "@bufbuild/protobuf";
import { FieldMaskSchema } from "@bufbuild/protobuf/wkt";
import {
  ChevronDown,
  ChevronUp,
  GraduationCap,
  Plus,
  RefreshCw,
  SquareStack,
} from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { router, useCurrentRoute } from "@/app/router";
import { useListScrollRestorationLoadMore } from "@/app/router/NavigationScrollRestoration";
import {
  AdvancedSearch,
  getValueFromScopes,
  type ScopeOption,
  type SearchParams,
} from "@/components/AdvancedSearch";
import { EngineIcon } from "@/components/EngineIcon";
import { EnvironmentLabel } from "@/components/EnvironmentLabel";
import { InstanceAssignmentSheet } from "@/components/InstanceAssignmentSheet";
import { PermissionGuard } from "@/components/PermissionGuard";
import {
  ProjectPageContent,
  ProjectPageFooter,
  ProjectPageToolbar,
} from "@/components/ProjectPageLayout";
import {
  type SelectionAction,
  SelectionActionBar,
} from "@/components/SelectionActionBar";
import { SubscriptionLoadError } from "@/components/SubscriptionLoadError";
import { Alert, AlertActions, AlertRetryButton } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { EllipsisText } from "@/components/ui/ellipsis-text";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import {
  Table,
  TableBody,
  TableCell,
  TableEmptyView,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { TableCellContent } from "@/components/ui/table-cell-content";
import {
  WorkspacePageContent,
  WorkspacePageFooter,
  WorkspacePageToolbar,
} from "@/components/WorkspacePageLayout";
import { useColumnWidths } from "@/hooks/useColumnWidths";
import { PagedTableFooter } from "@/hooks/usePagedData";
import {
  getPageSizeOptions,
  useSessionPageSize,
} from "@/hooks/useSessionPageSize";
import {
  createAdvancedSearchParser,
  serializeAdvancedSearch,
  useURLSearchParam,
} from "@/hooks/useURLSearchParam";
import {
  CREATE_INSTANCE_PRODUCT_INTRO,
  useProductIntro,
} from "@/lib/productIntro";
import {
  defaultActiveStateSearchParams,
  getResourceStateFilter,
} from "@/lib/resourceStateFilter";
import { cn } from "@/lib/utils";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import type { InstanceFilter } from "@/stores/app/types";
import { environmentNamePrefix } from "@/stores/modules/v1/common";
import {
  DEFAULT_ENVIRONMENT_COLOR,
  isValidInstanceName,
  UNKNOWN_ENVIRONMENT_NAME,
  unknownEnvironment,
} from "@/types";
import { Engine, State } from "@/types/proto-es/v1/common_pb";
import type { Instance } from "@/types/proto-es/v1/instance_service_pb";
import {
  UpdateInstanceRequestSchema,
  Vendor,
} from "@/types/proto-es/v1/instance_service_pb";
import type { Project } from "@/types/proto-es/v1/project_service_pb";
import {
  engineNameV1,
  hostPortOfDataSource,
  hostPortOfInstanceV1,
  supportedEngineV1List,
} from "@/utils";
import { InstanceActionDropdown } from "./InstanceActionDropdown";
import { hasInstancePermission } from "./permission";

const ASSIGN_LICENSE_QUERY = "assignLicense";
const ASSIGN_LICENSE_INSTANCES_QUERY = "instances";
const parseInstanceSearch = createAdvancedSearchParser([
  "environment",
  "engine",
  "label",
  "state",
  "host",
  "port",
]);

interface InstanceColumn {
  key: string;
  title: React.ReactNode;
  defaultWidth: number;
  minWidth?: number;
  resizable?: boolean;
  sortable?: boolean;
  sortKey?: string;
  cellClassName?: string;
  render: (instance: Instance) => React.ReactNode;
  onCellClick?: (instance: Instance, e: React.MouseEvent) => void;
  onHeaderClick?: (e: React.MouseEvent) => void;
}

export interface InstanceDashboardProps {
  parent?: string;
  project?: Project;
  layout: "workspace" | "project";
  onCreate: () => void;
  onOpen: (instance: Instance, event: React.MouseEvent) => void;
}

// ============================================================
// LabelsDisplay
// ============================================================

function LabelsDisplay({ labels }: { labels: { [key: string]: string } }) {
  const entries = Object.entries(labels);
  if (entries.length === 0)
    return <span className="text-control-placeholder">-</span>;

  const displayEntries = entries.slice(0, 3);
  const hasMore = entries.length > 3;

  return (
    <div className="flex items-center gap-x-1">
      {displayEntries.map(([key, value]) => (
        <span
          key={key}
          className="rounded-xs bg-control-bg py-0.5 px-2 text-sm"
        >
          {key}:{value}
        </span>
      ))}
      {hasMore && <span>...</span>}
    </div>
  );
}

// ============================================================
// EditEnvironmentSheet
// ============================================================

function EditEnvironmentSheet({
  open,
  onClose,
  onUpdate,
}: {
  open: boolean;
  onClose: () => void;
  onUpdate: (environment: string) => Promise<void>;
}) {
  const { t } = useTranslation();
  const environments = useAppStore((s) => s.environmentList ?? []);
  const [selected, setSelected] = useState("");
  useEffect(() => {
    if (open) setSelected("");
  }, [open]);

  return (
    <Sheet open={open} onOpenChange={(next) => !next && onClose()}>
      <SheetContent width="narrow">
        <SheetHeader>
          <SheetTitle>{t("common.environment")}</SheetTitle>
        </SheetHeader>
        <SheetBody>
          <RadioGroup
            className="flex-col items-stretch gap-y-2"
            value={selected}
            onValueChange={(value) => setSelected(value as string)}
          >
            {environments.map((env) => (
              <RadioGroupItem
                key={env.name}
                value={env.name}
                className={cn(
                  "flex items-center gap-x-3 px-3 py-2 rounded-xs cursor-pointer border",
                  selected === env.name
                    ? "border-accent bg-accent/5"
                    : "border-transparent hover:bg-control-bg"
                )}
              >
                <div className="flex items-center gap-x-2">
                  <span
                    className="inline-block size-3 rounded-full"
                    style={{
                      backgroundColor: env.color || DEFAULT_ENVIRONMENT_COLOR,
                    }}
                  />
                  <span>{env.title}</span>
                </div>
              </RadioGroupItem>
            ))}
          </RadioGroup>
        </SheetBody>
        <SheetFooter>
          <Button appearance="secondary" onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button
            disabled={!selected}
            onClick={async () => {
              await onUpdate(selected);
              onClose();
            }}
          >
            {t("common.update")}
          </Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  );
}

// ============================================================
// InstancesPage (main)
// ============================================================

export function InstanceDashboard({
  parent,
  project,
  layout,
  onCreate,
  onOpen,
}: InstanceDashboardProps) {
  const { t } = useTranslation();
  const route = useCurrentRoute();

  const defaultSearchParams = useMemo<SearchParams>(
    () => defaultActiveStateSearchParams(route.query.state),
    [route.query.state]
  );
  const [searchParams, setSearchParams] = useURLSearchParam<SearchParams>({
    param: "q",
    parse: parseInstanceSearch,
    serialize: serializeAdvancedSearch,
    defaultValue: defaultSearchParams,
  });

  // Scope options
  const canUndelete = hasInstancePermission(project, "bb.instances.undelete");
  const environments = useAppStore((s) => s.environmentList ?? []);
  const scopeOptions: ScopeOption[] = useMemo(() => {
    const options: ScopeOption[] = [
      {
        id: "environment",
        title: t("common.environment"),
        description: t("issue.advanced-search.scope.environment.description"),
        options: [unknownEnvironment(), ...environments].map((env) => {
          const isUnknown = env.name === UNKNOWN_ENVIRONMENT_NAME;
          return {
            value: env.id,
            keywords: isUnknown
              ? ["unassigned", "none", env.id]
              : [env.id, env.title],
            custom: true,
            render: () => <EnvironmentLabel environment={env} />,
          };
        }),
      },
      {
        id: "engine",
        title: t("database.engine"),
        description: t("issue.advanced-search.scope.engine.description"),
        options: supportedEngineV1List().map((engine) => ({
          value: Engine[engine],
          keywords: [Engine[engine].toLowerCase(), engineNameV1(engine)],
          custom: true,
          render: () => (
            <span className="inline-flex items-center gap-x-1.5">
              <EngineIcon alt="" engine={engine} className="h-4 w-4" />
              <span>{engineNameV1(engine)}</span>
            </span>
          ),
        })),
        allowMultiple: true,
      },
      {
        id: "label",
        title: t("common.labels"),
        description: t("issue.advanced-search.scope.label.description"),
        allowMultiple: true,
      },
      {
        id: "state",
        title: t("common.state"),
        description: t("issue.advanced-search.scope.state.description"),
        options: [
          {
            value: "ACTIVE",
            keywords: ["active"],
            custom: true,
            render: () => <span>{t("common.active")}</span>,
          },
          ...(canUndelete
            ? [
                {
                  value: "DELETED",
                  keywords: ["archived", "deleted"],
                  custom: true,
                  render: () => <span>{t("common.archived")}</span>,
                },
                {
                  value: "ALL",
                  keywords: ["all"],
                  custom: true,
                  render: () => <span>{t("common.all")}</span>,
                },
              ]
            : []),
        ],
      },
      {
        id: "host",
        title: t("instance.advanced-search.scope.host.title"),
        description: t("instance.advanced-search.scope.host.description"),
      },
      {
        id: "port",
        title: t("instance.advanced-search.scope.port.title"),
        description: t("instance.advanced-search.scope.port.description"),
      },
    ];
    return options;
  }, [t, canUndelete, environments]);

  // Derived filter values — trivial lookups, no memo needed
  const searchText = searchParams.query;

  const stateFilterVal = getValueFromScopes(searchParams, "state");
  const selectedState = getResourceStateFilter(stateFilterVal);

  const envVal = getValueFromScopes(searchParams, "environment");
  const selectedEnvironment = envVal
    ? `${environmentNamePrefix}${envVal}`
    : undefined;

  const selectedHost = getValueFromScopes(searchParams, "host") || undefined;
  const selectedPort = getValueFromScopes(searchParams, "port") || undefined;

  const selectedEngines = useMemo(
    () =>
      searchParams.scopes
        .filter((s) => s.id === "engine")
        .map((s) => Engine[s.value as keyof typeof Engine])
        .filter((e): e is Engine => e !== undefined),
    [searchParams]
  );

  const selectedLabels = useMemo(
    () =>
      searchParams.scopes.filter((s) => s.id === "label").map((s) => s.value),
    [searchParams]
  );

  // Instance count warning
  const subscriptionUnavailable = useAppStore((s) =>
    s.subscriptionUnavailable()
  );
  const instanceCountLimit = useAppStore((s) => s.instanceCountLimit());
  const totalInstanceCount = useAppStore((s) => s.totalInstanceCount());
  const hasSplitInstanceLicense = useAppStore((s) =>
    s.hasSplitInstanceLicense()
  );
  const quotaExhausted =
    !subscriptionUnavailable && totalInstanceCount >= instanceCountLimit;

  // Data fetching
  const [instances, setInstances] = useState<Instance[]>([]);
  const [selectedNames, setSelectedNames] = useState<Set<string>>(new Set());
  const [loading, setLoading] = useState(true);
  const [failedRequest, setFailedRequest] = useState<"refresh" | "more">();
  const nextPageTokenRef = useRef("");
  const [hasMore, setHasMore] = useState(false);
  const [isFetchingMore, setIsFetchingMore] = useState(false);
  const [pageSize, setPageSize] = useSessionPageSize("bb.instance-table");
  const fetchIdRef = useRef(0);
  const previousParentRef = useRef(parent);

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

  const filter: InstanceFilter = useMemo(
    () => ({
      environment: selectedEnvironment,
      host: selectedHost,
      port: selectedPort,
      query: searchText,
      engines: selectedEngines,
      labels: selectedLabels.length > 0 ? selectedLabels : undefined,
      state: selectedState,
    }),
    [
      selectedEnvironment,
      selectedHost,
      selectedPort,
      searchText,
      selectedEngines,
      selectedLabels,
      selectedState,
    ]
  );

  const fetchInstances = useCallback(
    async (isRefresh: boolean) => {
      const currentFetchId = ++fetchIdRef.current;
      setFailedRequest(undefined);

      if (isRefresh) {
        setLoading(true);
      } else {
        setIsFetchingMore(true);
      }

      try {
        const token = isRefresh ? "" : nextPageTokenRef.current;
        const result = await useAppStore.getState().fetchInstanceList({
          report: { byCaller: true },
          parent,
          pageToken: token,
          pageSize,
          filter,
          orderBy,
        });

        if (currentFetchId !== fetchIdRef.current) return;

        if (isRefresh) {
          setInstances(result.instances);
          setSelectedNames((selected) => {
            if (!selected.size) return selected;
            const visible = new Set(result.instances.map((item) => item.name));
            return new Set([...selected].filter((name) => visible.has(name)));
          });
        } else {
          setInstances((prev) => [...prev, ...result.instances]);
        }
        nextPageTokenRef.current = result.nextPageToken ?? "";
        setHasMore(Boolean(result.nextPageToken));
      } catch (e) {
        if (
          currentFetchId !== fetchIdRef.current ||
          (e instanceof Error && e.name === "AbortError")
        )
          return;
        if (isRefresh) {
          setInstances([]);
          setSelectedNames(new Set());
          nextPageTokenRef.current = "";
          setHasMore(false);
        }
        setFailedRequest(isRefresh ? "refresh" : "more");
      } finally {
        if (currentFetchId === fetchIdRef.current) {
          setLoading(false);
          setIsFetchingMore(false);
        }
      }
    },
    [parent, pageSize, filter, orderBy]
  );

  // Fetch on mount + re-fetch on filter/sort/pageSize changes
  useEffect(() => {
    if (previousParentRef.current !== parent) {
      previousParentRef.current = parent;
      setInstances([]);
      nextPageTokenRef.current = "";
      setHasMore(false);
      setIsFetchingMore(false);
      setSelectedNames(new Set());
    }
    fetchInstances(true);
  }, [fetchInstances, parent]);

  const loadMore = useCallback(() => {
    if (
      nextPageTokenRef.current &&
      !loading &&
      !isFetchingMore &&
      !failedRequest
    ) {
      fetchInstances(false);
    }
  }, [loading, isFetchingMore, failedRequest, fetchInstances]);
  useListScrollRestorationLoadMore({
    dataList: instances,
    hasMore: hasMore && !failedRequest,
    isFetchingMore,
    isLoading: loading,
    loadMore,
  });

  const selectedInstanceList = useMemo(() => {
    if (selectedNames.size === 0) return [];
    return Array.from(selectedNames)
      .filter((name) => isValidInstanceName(name))
      .map((name) => useAppStore.getState().getInstanceByName(name));
  }, [selectedNames]);

  const toggleSelection = useCallback((name: string) => {
    setSelectedNames((prev) => {
      const next = new Set(prev);
      if (next.has(name)) next.delete(name);
      else next.add(name);
      return next;
    });
  }, []);

  const toggleSelectAll = useCallback(() => {
    setSelectedNames((prev) => {
      if (prev.size === instances.length) return new Set();
      return new Set(instances.map((i) => i.name));
    });
  }, [instances]);

  // Batch operations — all mutation logic lives here in the parent
  const [syncing, setSyncing] = useState(false);
  const [showEditEnvDrawer, setShowEditEnvDrawer] = useState(false);
  const [showAssignLicenseSheet, setShowAssignLicenseSheet] = useState(false);
  const [assignLicenseNames, setAssignLicenseNames] = useState<string[]>([]);

  const handleSync = useCallback(
    async (enableFullSync: boolean) => {
      setSyncing(true);
      try {
        await useAppStore
          .getState()
          .batchSyncInstances(
            Array.from(selectedNames),
            enableFullSync,
            parent
          );
        pushNotification({
          module: "bytebase",
          style: "INFO",
          title: t("db.start-to-sync-schema"),
        });
      } finally {
        setSyncing(false);
      }
    },
    [parent, selectedNames, t]
  );

  const handleEnvironmentUpdate = useCallback(
    async (environment: string) => {
      try {
        await useAppStore.getState().batchUpdateInstances(
          selectedInstanceList.map((instance) =>
            create(UpdateInstanceRequestSchema, {
              instance: { ...instance, environment },
              updateMask: create(FieldMaskSchema, { paths: ["environment"] }),
            })
          ),
          parent
        );
        // Re-fetch the full list to get fresh data
        fetchInstances(true);
        pushNotification({
          module: "bytebase",
          style: "SUCCESS",
          title: t("common.updated"),
        });
      } catch (error: unknown) {
        pushNotification({
          module: "bytebase",
          style: "CRITICAL",
          title: t("common.environment"),
          description: (error as { message?: string }).message,
        });
      }
    },
    [parent, selectedInstanceList, t, fetchInstances]
  );

  const handleRowAction = useCallback(() => {
    fetchInstances(true);
    setSelectedNames(new Set());
  }, [fetchInstances]);

  const handleAssignLicense = useCallback(
    (names: string[]) => {
      if (!hasSplitInstanceLicense) {
        return;
      }
      setAssignLicenseNames(names);
      setShowAssignLicenseSheet(true);
    },
    [hasSplitInstanceLicense]
  );

  // Depend on the two primitive params, not `route.query` — the route object
  // is rebuilt every render, which would re-run this effect each time.
  const assignLicenseFlag = route.query[ASSIGN_LICENSE_QUERY];
  const rawAssignLicenseInstances = route.query[ASSIGN_LICENSE_INSTANCES_QUERY];
  useEffect(() => {
    if (layout !== "workspace" || assignLicenseFlag !== "1") {
      return;
    }

    const names =
      typeof rawAssignLicenseInstances === "string"
        ? rawAssignLicenseInstances.split(",").filter(Boolean)
        : [];
    handleAssignLicense(names);

    const nextQuery = { ...router.currentRoute.value.query };
    delete nextQuery[ASSIGN_LICENSE_QUERY];
    delete nextQuery[ASSIGN_LICENSE_INSTANCES_QUERY];
    router.replace({ query: nextQuery });
  }, [
    assignLicenseFlag,
    rawAssignLicenseInstances,
    handleAssignLicense,
    layout,
  ]);

  // Data source toggle
  const [expandedDataSources, setExpandedDataSources] = useState<Set<string>>(
    new Set()
  );

  const toggleDataSource = useCallback((name: string) => {
    setExpandedDataSources((prev) => {
      const next = new Set(prev);
      if (next.has(name)) next.delete(name);
      else next.add(name);
      return next;
    });
  }, []);

  const handleRowClick = useCallback(
    (instance: Instance, e: React.MouseEvent) => {
      onOpen(instance, e);
    },
    [onOpen]
  );

  const canCreate = hasInstancePermission(project, "bb.instances.create");
  useProductIntro({
    id: CREATE_INSTANCE_PRODUCT_INTRO,
    title: t("workspace-setup-guide.intro.instance-title"),
    description: t("workspace-setup-guide.intro.instance-description"),
    disabled: !canCreate,
  });
  const allSelected =
    instances.length > 0 && selectedNames.size === instances.length;
  const someSelected =
    selectedNames.size > 0 && selectedNames.size < instances.length;
  const pageSizeOptions = getPageSizeOptions();

  const columns: InstanceColumn[] = [
    {
      key: "select",
      title: (
        <Checkbox
          checked={someSelected ? "indeterminate" : allSelected}
          onCheckedChange={toggleSelectAll}
          onClick={(e) => e.stopPropagation()}
        />
      ),
      defaultWidth: 48,
      onCellClick: (instance, e) => {
        e.stopPropagation();
        toggleSelection(instance.name);
      },
      onHeaderClick: (e) => {
        e.stopPropagation();
        toggleSelectAll();
      },
      render: (instance) => (
        <Checkbox
          checked={selectedNames.has(instance.name)}
          onCheckedChange={() => toggleSelection(instance.name)}
          onClick={(e) => e.stopPropagation()}
        />
      ),
    },
    {
      key: "title",
      title: t("common.name"),
      defaultWidth: 280,
      minWidth: 160,
      resizable: true,
      sortable: true,
      render: (instance) => (
        <div className="flex items-center gap-x-2 min-w-0">
          <EngineIcon engine={instance.engine} className="size-5" />
          <EllipsisText text={instance.title} />
          {instance.vendor === Vendor.NEON && (
            <Badge>{t("instance.vendor.neon")}</Badge>
          )}
        </div>
      ),
    },
    {
      key: "environment",
      title: t("common.environment"),
      defaultWidth: 220,
      minWidth: 120,
      resizable: true,
      sortable: true,
      render: (instance) => (
        <EnvironmentLabel environmentName={instance.environment ?? ""} />
      ),
    },
    {
      key: "state",
      title: t("common.state"),
      defaultWidth: 120,
      minWidth: 100,
      resizable: true,
      render: (instance) =>
        instance.state === State.DELETED ? (
          <Badge variant="warning" className="text-xs">
            {t("common.archived")}
          </Badge>
        ) : (
          <Badge variant="success" className="text-xs">
            {t("common.active")}
          </Badge>
        ),
    },
    {
      key: "address",
      title: t("common.address"),
      defaultWidth: 280,
      minWidth: 150,
      resizable: true,
      render: (instance) => {
        const isExpanded = expandedDataSources.has(instance.name);
        const hasMultipleDS = instance.dataSources.length > 1;
        return (
          <div className="flex items-center gap-x-2 min-w-0">
            <span className="truncate">
              {isExpanded
                ? instance.dataSources.map((ds, idx) => (
                    <div key={idx}>{hostPortOfDataSource(ds)}</div>
                  ))
                : hostPortOfInstanceV1(instance)}
            </span>
            {hasMultipleDS && (
              <Button
                type="button"
                appearance="secondary"
                size="xs"
                className="w-6 shrink-0 p-0"
                onClick={(e) => {
                  e.stopPropagation();
                  toggleDataSource(instance.name);
                }}
              >
                {isExpanded ? (
                  <ChevronUp className="w-4 h-4" />
                ) : (
                  <ChevronDown className="w-4 h-4" />
                )}
              </Button>
            )}
          </div>
        );
      },
    },
    {
      key: "labels",
      title: t("common.labels"),
      defaultWidth: 240,
      minWidth: 150,
      resizable: true,
      render: (instance) => <LabelsDisplay labels={instance.labels} />,
    },
    {
      key: "license",
      title: t("subscription.instance-assignment.license"),
      defaultWidth: 100,
      render: (instance) => (instance.activation ? "Y" : ""),
    },
    {
      key: "actions",
      title: "",
      defaultWidth: 50,
      render: (instance) => (
        <div
          className="flex w-full justify-end"
          onClick={(e) => e.stopPropagation()}
        >
          <InstanceActionDropdown
            instance={instance}
            project={project}
            compact
            onArchived={handleRowAction}
            onDeleted={handleRowAction}
            onRestored={handleRowAction}
          />
        </div>
      ),
    },
  ];

  const { widths, totalWidth, onResizeStart } = useColumnWidths(columns);
  const PageToolbar =
    layout === "project" ? ProjectPageToolbar : WorkspacePageToolbar;
  const PageContent =
    layout === "project" ? ProjectPageContent : WorkspacePageContent;
  const PageFooter =
    layout === "project" ? ProjectPageFooter : WorkspacePageFooter;
  const retry = failedRequest && (
    <Alert
      variant="error"
      className="text-left"
      actions={
        <AlertActions>
          <AlertRetryButton
            onClick={() => void fetchInstances(failedRequest === "refresh")}
          >
            {t("common.retry")}
          </AlertRetryButton>
        </AlertActions>
      }
    >
      {t("instance.load-failed")}
    </Alert>
  );

  return (
    <>
      {/* Instance count warning */}
      {subscriptionUnavailable && <SubscriptionLoadError />}
      {quotaExhausted && (
        <Alert
          variant="warning"
          title={t("subscription.usage.instance-count.title")}
          description={t("subscription.usage.instance-count.runoutof", {
            count: totalInstanceCount,
            total: instanceCountLimit,
          })}
        />
      )}

      {/* Header: Search + Create */}
      <PageToolbar align="end">
        <AdvancedSearch
          className="grow basis-64"
          params={searchParams}
          scopeOptions={scopeOptions}
          placeholder={t("instance.filter-instance-name")}
          onParamsChange={setSearchParams}
        />
        <PermissionGuard
          permissions={["bb.instances.create"]}
          project={project}
        >
          <Button
            data-product-intro-target={CREATE_INSTANCE_PRODUCT_INTRO}
            disabled={!canCreate || subscriptionUnavailable || quotaExhausted}
            onClick={() => onCreate()}
          >
            <Plus className="h-4 w-4 mr-1" />
            {t("instance.connect-instance")}
          </Button>
        </PermissionGuard>
      </PageToolbar>

      <PageContent className="@container overflow-x-auto border rounded-sm">
        <Table className="table-fixed" style={{ minWidth: `${totalWidth}px` }}>
          <colgroup>
            {widths.map((w, i) => (
              <col key={columns[i].key} style={{ width: `${w}px` }} />
            ))}
          </colgroup>
          <TableHeader>
            <TableRow className="bg-control-bg">
              {columns.map((col, colIdx) => (
                <TableHead
                  key={col.key}
                  sortable={col.sortable}
                  sortActive={
                    col.sortable && sortKey === (col.sortKey ?? col.key)
                  }
                  sortDir={sortOrder}
                  onSort={
                    col.sortable
                      ? () => toggleSort(col.sortKey ?? col.key)
                      : undefined
                  }
                  resizable={col.resizable}
                  onResizeStart={
                    col.resizable ? (e) => onResizeStart(colIdx, e) : undefined
                  }
                  className={cn(col.onHeaderClick && "cursor-pointer")}
                  onClick={col.onHeaderClick}
                >
                  {col.title}
                </TableHead>
              ))}
            </TableRow>
          </TableHeader>
          <TableBody>
            {instances.length === 0 ? (
              <TableEmptyView
                colSpan={columns.length}
                className="px-0 py-8"
                contentClassName="sticky left-0 min-h-0 max-w-[100cqi] gap-2 px-4"
              >
                {retry ?? (
                  <span role="status" className="flex items-center gap-2">
                    {loading && (
                      <span className="animate-spin size-4 rounded-full border-2 border-accent border-t-transparent" />
                    )}
                    {loading ? t("common.loading") : t("common.no-data")}
                  </span>
                )}
              </TableEmptyView>
            ) : (
              instances.map((instance) => (
                <TableRow
                  key={instance.name}
                  className="cursor-pointer"
                  onClick={(e) => handleRowClick(instance, e)}
                >
                  {columns.map((col) => (
                    <TableCell
                      key={col.key}
                      className={cn(
                        "overflow-hidden",
                        col.cellClassName,
                        col.onCellClick && "cursor-pointer"
                      )}
                      onClick={
                        col.onCellClick
                          ? (e) => col.onCellClick!(instance, e)
                          : undefined
                      }
                    >
                      <TableCellContent>
                        {col.render(instance)}
                      </TableCellContent>
                    </TableCell>
                  ))}
                </TableRow>
              ))
            )}
          </TableBody>
        </Table>
      </PageContent>

      {failedRequest === "more" && instances.length > 0 && retry}
      <PageFooter nested={false}>
        <PagedTableFooter
          pageSize={pageSize}
          pageSizeOptions={pageSizeOptions}
          onPageSizeChange={setPageSize}
          hasMore={hasMore && !failedRequest}
          isFetchingMore={isFetchingMore}
          onLoadMore={loadMore}
        />
      </PageFooter>

      {/* Batch operations bar is fixed within the visible main content. */}
      {(() => {
        const canSync = hasInstancePermission(project, "bb.instances.sync");
        const canUpdate = hasInstancePermission(project, "bb.instances.update");
        const syncDisabled = !canSync || syncing;
        const instanceActions: SelectionAction[] = [
          {
            key: "sync-new",
            label: syncing
              ? t("instance.syncing")
              : t("instance.sync.sync-new"),
            icon: RefreshCw,
            onClick: () => handleSync(false),
            disabled: syncDisabled,
          },
          {
            key: "sync-all",
            label: t("instance.sync.sync-all"),
            icon: RefreshCw,
            onClick: () => handleSync(true),
            disabled: syncDisabled,
          },
          {
            key: "edit-env",
            label: t("database.edit-environment"),
            icon: SquareStack,
            onClick: () => setShowEditEnvDrawer(true),
            disabled: !canUpdate,
          },
          {
            key: "assign-license",
            label: t("subscription.instance-assignment.assign-license"),
            icon: GraduationCap,
            onClick: () =>
              handleAssignLicense(
                selectedInstanceList.map((instance) => instance.name)
              ),
            disabled: !canUpdate,
            hidden: layout === "project" || !hasSplitInstanceLicense,
          },
        ];
        const allSelected =
          instances.length > 0 &&
          instances.every((i) => selectedNames.has(i.name));
        return (
          <SelectionActionBar
            count={selectedInstanceList.length}
            label={t("common.n-selected", { n: selectedInstanceList.length })}
            allSelected={allSelected}
            onToggleSelectAll={() => {
              if (allSelected) setSelectedNames(new Set());
              else setSelectedNames(new Set(instances.map((i) => i.name)));
            }}
            actions={instanceActions}
          />
        );
      })()}

      {/* Modals (portaled, position-independent) */}
      <EditEnvironmentSheet
        open={showEditEnvDrawer}
        onClose={() => setShowEditEnvDrawer(false)}
        onUpdate={handleEnvironmentUpdate}
      />
      {layout === "workspace" && hasSplitInstanceLicense && (
        <InstanceAssignmentSheet
          open={showAssignLicenseSheet}
          selectedInstanceList={assignLicenseNames}
          onOpenChange={setShowAssignLicenseSheet}
          onUpdated={handleRowAction}
        />
      )}
    </>
  );
}
