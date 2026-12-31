import {
  type ReactNode,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { HumanizeTs } from "@/components/HumanizeTs";
import { RouterLink } from "@/components/RouterLink";
import {
  TIMESTAMP_COLUMN_MIN_WIDTH,
  TIMESTAMP_COLUMN_WIDTH,
} from "@/components/timestampColumn";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { EllipsisText } from "@/components/ui/ellipsis-text";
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
import { BlockTooltip } from "@/components/ui/tooltip";
import {
  type ColumnWithWidth,
  distributeColumnWidths,
  fillableWidth,
  useColumnWidths,
} from "@/hooks/useColumnWidths";
import { useTimeReading } from "@/hooks/useTimeReading";
import { extractUserEmail } from "@/stores/modules/v1/common";
import { getTimeForPbTimestampProtoEs } from "@/types";
import type { AccessGrant } from "@/types/proto-es/v1/access_grant_service_pb";
import type { Issue } from "@/types/proto-es/v1/issue_service_pb";
import {
  type AccessGrantDisplayStatus,
  accessGrantStatusReading,
  getAccessGrantDisplayStatusText,
  getAccessGrantExpirationText,
  getAccessGrantStatusTagType,
} from "@/utils/accessGrant";
import { AccessGrantActions } from "./AccessGrantActions";

export type AccessGrantSortKey = "creator" | "create_time" | "expire_time";
export type AccessGrantSortDir = "asc" | "desc";

type GrantColumnKey =
  | "status"
  | "creator"
  | "databases"
  | "statement"
  | "expiration"
  | "created"
  | "actions";

type GrantColumn = ColumnWithWidth & {
  key: GrantColumnKey;
  title?: string;
  minWidth: number;
  sortKey?: AccessGrantSortKey;
  resizable?: boolean;
};

export const grantColumns = (
  t: (key: string) => string,
  actionsWidth = 112
): GrantColumn[] => [
  {
    key: "status",
    title: t("common.status"),
    defaultWidth: 160,
    minWidth: 128,
  },
  {
    key: "creator",
    title: t("common.creator"),
    defaultWidth: 200,
    minWidth: 128,
    sortKey: "creator",
    yieldOrder: 3,
  },
  {
    key: "databases",
    title: t("common.databases"),
    defaultWidth: 240,
    minWidth: 128,
    yieldOrder: 4,
  },
  {
    key: "statement",
    title: t("common.statement"),
    defaultWidth: 400,
    minWidth: 180,
    yieldOrder: 2,
  },
  {
    key: "expiration",
    title: t("common.expiration"),
    defaultWidth: TIMESTAMP_COLUMN_WIDTH.operational,
    minWidth: TIMESTAMP_COLUMN_MIN_WIDTH,
    grow: false,
    sortKey: "expire_time",
    yieldOrder: 1,
  },
  {
    key: "created",
    title: t("common.created-at"),
    defaultWidth: TIMESTAMP_COLUMN_WIDTH.operational,
    minWidth: TIMESTAMP_COLUMN_MIN_WIDTH,
    grow: false,
    sortKey: "create_time",
    yieldOrder: 1,
  },
  {
    key: "actions",
    defaultWidth: actionsWidth,
    minWidth: actionsWidth,
    resizable: false,
  },
];

function getDatabaseName(target: string) {
  const match = target.match(/databases\/(.+)$/);
  return match ? match[1] : target;
}

function statusTagVariant(
  status: AccessGrantDisplayStatus
): "success" | "warning" | "destructive" | "default" {
  const tagType = getAccessGrantStatusTagType(status);
  if (tagType === "error") return "destructive";
  return tagType;
}

type AccessGrantsTableProps = {
  rows: readonly AccessGrant[];
  issueByGrantName?: ReadonlyMap<string, Issue>;
  sortKey?: AccessGrantSortKey | "";
  sortDir?: AccessGrantSortDir;
  onSort?: (key: AccessGrantSortKey) => void;
  canActivate?: boolean;
  canRevoke?: boolean;
  onActivate?: (grant: AccessGrant) => void | Promise<void>;
  onRevoke?: (grant: AccessGrant) => void | Promise<void>;
  renderActions?: (
    grant: AccessGrant,
    context: { status: AccessGrantDisplayStatus; expireTimeMs?: number }
  ) => ReactNode;
  actionsWidth?: number;
  ariaBusy?: boolean;
};

export function AccessGrantsTable({
  rows,
  issueByGrantName,
  sortKey = "",
  sortDir = "desc",
  onSort,
  canActivate = false,
  canRevoke = false,
  onActivate,
  onRevoke,
  renderActions,
  actionsWidth = 112,
  ariaBusy = false,
}: AccessGrantsTableProps) {
  const { t } = useTranslation();
  const columns = useMemo(
    () => grantColumns(t, actionsWidth),
    [t, actionsWidth]
  );
  const { widths, totalWidth, onResizeStart, setWidths } =
    useColumnWidths(columns);
  const didFitColumnsRef = useRef(false);
  const fitTableContainer = useCallback(
    (node: HTMLDivElement | null) => {
      if (!node || didFitColumnsRef.current) return;
      const width = fillableWidth(node);
      if (width <= 0) return;
      didFitColumnsRef.current = true;
      setWidths(distributeColumnWidths(columns, width));
    },
    [columns, setWidths]
  );

  if (rows.length === 0) return null;

  return (
    <div
      ref={fitTableContainer}
      className="min-w-0 w-full border border-block-border rounded-sm overflow-x-auto"
    >
      <Table
        aria-busy={ariaBusy}
        className="w-auto table-fixed"
        style={{ width: `${totalWidth}px` }}
      >
        <colgroup>
          {widths.map((width, index) => (
            <col key={columns[index].key} style={{ width: `${width}px` }} />
          ))}
        </colgroup>
        <TableHeader>
          <TableRow className="bg-control-bg">
            {columns.map((column, index) => {
              const sortColumn = column.sortKey;
              const sortable = sortColumn !== undefined && onSort !== undefined;
              const resizable = column.resizable !== false;
              return (
                <TableHead
                  key={column.key}
                  sortable={sortable}
                  sortActive={sortable && sortKey === sortColumn}
                  sortDir={sortDir}
                  onSort={sortable ? () => onSort(sortColumn) : undefined}
                  resizable={resizable}
                  onResizeStart={
                    resizable
                      ? (event) => onResizeStart(index, event)
                      : undefined
                  }
                >
                  {column.title ?? null}
                </TableHead>
              );
            })}
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((grant) => (
            <AccessGrantRow
              key={grant.name}
              columns={columns}
              grant={grant}
              issue={issueByGrantName?.get(grant.name)}
              canActivate={canActivate && onActivate !== undefined}
              canRevoke={canRevoke && onRevoke !== undefined}
              onActivate={() => onActivate?.(grant)}
              onRevoke={() => onRevoke?.(grant)}
              renderActions={renderActions}
            />
          ))}
        </TableBody>
      </Table>
    </div>
  );
}

export function AccessGrantRow({
  columns,
  grant,
  issue,
  canActivate,
  canRevoke,
  onActivate,
  onRevoke,
  renderActions,
}: {
  columns: readonly { key: GrantColumnKey }[];
  grant: AccessGrant;
  issue?: Issue;
  canActivate: boolean;
  canRevoke: boolean;
  onActivate: () => void | Promise<void>;
  onRevoke: () => void | Promise<void>;
  renderActions?: AccessGrantsTableProps["renderActions"];
}) {
  const { t } = useTranslation();
  const status = useTimeReading(accessGrantStatusReading, { grant, issue });
  const createdTimeMs = getTimeForPbTimestampProtoEs(grant.createTime);
  const expiration = getAccessGrantExpirationText(grant);
  const expireTimeMs =
    expiration.type === "datetime" ? expiration.expireTimeMs : undefined;

  const cells: Record<GrantColumnKey, ReactNode> = {
    status: (
      <Badge variant={statusTagVariant(status)}>
        {getAccessGrantDisplayStatusText(status)}
      </Badge>
    ),
    creator: <EllipsisText text={extractUserEmail(grant.creator)} />,
    databases: <DatabaseTargets targets={grant.targets} />,
    statement: (
      <div className="flex min-w-0 flex-wrap items-center gap-1">
        <div className="w-full min-w-0">
          <TruncatedQuery query={grant.query} />
        </div>
        {grant.unmask && (
          <Badge variant="warning" className="shrink-0">
            {t("sql-editor.grant-type-unmask")}
          </Badge>
        )}
        {grant.export && (
          <Badge variant="default" className="shrink-0">
            {t("sql-editor.grant-type-export")}
          </Badge>
        )}
      </div>
    ),
    expiration:
      expireTimeMs !== undefined ? (
        <HumanizeTs mode="operational" truncate tsMs={expireTimeMs} />
      ) : status === "REJECTED" || status === "CANCELED" ? (
        "-"
      ) : expiration.type === "duration" ? (
        <span className="whitespace-normal wrap-anywhere">
          {t("issue.access-grant.duration-after-approval", {
            duration: expiration.value,
          })}
        </span>
      ) : (
        t("project.members.never-expires")
      ),
    created:
      createdTimeMs !== undefined ? (
        <HumanizeTs mode="operational" truncate tsMs={createdTimeMs} />
      ) : (
        "-"
      ),
    actions: renderActions ? (
      renderActions(grant, { status, expireTimeMs })
    ) : (
      <AccessGrantActions
        issue={grant.issue}
        status={status}
        expireTimeMs={expireTimeMs}
        canActivate={canActivate}
        canRevoke={canRevoke}
        onActivate={onActivate}
        onRevoke={onRevoke}
      />
    ),
  };

  return (
    <TableRow>
      {columns.map((column) => (
        <TableCell key={column.key}>{cells[column.key]}</TableCell>
      ))}
    </TableRow>
  );
}

function TruncatedQuery({ query }: { query: string }) {
  const ref = useRef<HTMLSpanElement>(null);
  const [isTruncated, setIsTruncated] = useState(false);
  const [open, setOpen] = useState(false);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const check = () => {
      setIsTruncated(el.scrollWidth > el.clientWidth);
    };
    check();
    const ro = new ResizeObserver(check);
    ro.observe(el);
    return () => ro.disconnect();
  }, [query]);

  return (
    <BlockTooltip
      content={
        <pre className="text-compact max-w-lg whitespace-pre-wrap font-mono">
          {query}
        </pre>
      }
      delayDuration={300}
      open={isTruncated && open}
      onOpenChange={setOpen}
      popupClassName="max-w-lg"
      render={
        <span
          ref={ref}
          tabIndex={isTruncated ? 0 : undefined}
          className="block font-mono text-xs truncate min-w-0 flex-1"
        />
      }
    >
      {query}
    </BlockTooltip>
  );
}

function DatabaseTargets({ targets }: { targets: string[] }) {
  const { t } = useTranslation();
  if (targets.length === 0) return <span>-</span>;

  const visible = targets.slice(0, 2);
  const rest = targets.length - visible.length;

  const renderLink = (target: string) => (
    <RouterLink
      key={target}
      to={{ path: `/${target}` }}
      className="normal-link hover:underline text-sm whitespace-normal wrap-anywhere"
    >
      {getDatabaseName(target)}
    </RouterLink>
  );

  return (
    <div className="flex flex-col items-start gap-1">
      {visible.map(renderLink)}
      {rest > 0 && (
        <Popover>
          <PopoverTrigger
            render={
              <Button
                appearance="outline"
                size="xs"
                aria-label={`${t("common.databases")} (${targets.length})`}
              />
            }
          >
            +{rest}
          </PopoverTrigger>
          <PopoverContent
            align="start"
            aria-label={t("common.databases")}
            className="flex flex-col gap-2 max-h-64 overflow-y-auto max-w-sm"
          >
            {targets.map(renderLink)}
          </PopoverContent>
        </Popover>
      )}
    </div>
  );
}
