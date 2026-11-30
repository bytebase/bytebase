import { create } from "@bufbuild/protobuf";
import { createContextValues } from "@connectrpc/connect";
import { AlignHorizontalJustifyStart, Loader2, RefreshCw } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { rolloutServiceClientConnect } from "@/api";
import { silentContextKey } from "@/api/context-key";
import { Alert, AlertActions } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Tooltip } from "@/components/ui/tooltip";
import { usePolling } from "@/hooks/usePolling";
import { sameMessage } from "@/lib/protoIdentity";
import { AgentDiagnosticHelpButton } from "@/modules/agent/components/AgentDiagnosticHelpButton";
import {
  getSessionBlockingDiagnostic,
  SESSION_SNAPSHOT_MAX_AGE_MS,
} from "@/modules/agent/logic/sessionBlockingDiagnostics";
import { getDateForPbTimestampProtoEs } from "@/types";
import {
  GetTaskRunSessionRequestSchema,
  type TaskRun,
  TaskRun_Status,
  type TaskRunSession_Postgres,
  type TaskRunSession_Postgres_Session,
  TaskRunSession_PostgresSchema,
} from "@/types/proto-es/v1/rollout_service_pb";

const SESSION_POLL_INTERVAL_MS = 5000;

interface SessionSnapshot {
  taskRunName: string;
  capturedAt: number;
  session: TaskRunSession_Postgres;
}

export function PlanDetailTaskRunSession({
  taskRun,
  active = true,
}: {
  taskRun: TaskRun;
  active?: boolean;
}) {
  const { t, i18n } = useTranslation();
  const [loading, setLoading] = useState(false);
  const [snapshot, setSnapshot] = useState<SessionSnapshot>();
  const [failed, setFailed] = useState(false);
  const [now, setNow] = useState(Date.now);
  const isRunning = taskRun.status === TaskRun_Status.RUNNING;
  const current =
    isRunning && snapshot?.taskRunName === taskRun.name ? snapshot : undefined;
  const session = current?.session;
  const stale =
    !!current &&
    (now < current.capturedAt ||
      now - current.capturedAt > SESSION_SNAPSHOT_MAX_AGE_MS);
  const diagnostic =
    active && !failed && current
      ? getSessionBlockingDiagnostic({ run: taskRun, snapshot: current, now })
      : undefined;

  // Responses from a hidden stage, previous run, or superseded read must not
  // restore old evidence or its action.
  const sessionFetchSeq = useRef(0);
  const fetchSession = useCallback(async () => {
    const seq = ++sessionFetchSeq.current;
    // Request start bounds observation age when the response is delayed.
    const capturedAt = Date.now();
    try {
      const response = await rolloutServiceClientConnect.getTaskRunSession(
        create(GetTaskRunSessionRequestSchema, { parent: taskRun.name }),
        { contextValues: createContextValues().set(silentContextKey, true) }
      );
      if (seq !== sessionFetchSeq.current) return;
      const next =
        response.session.case === "postgres"
          ? response.session.value
          : undefined;
      setNow(Date.now());
      setFailed(false);
      setSnapshot((prev) =>
        next
          ? {
              taskRunName: taskRun.name,
              capturedAt,
              session:
                prev?.taskRunName === taskRun.name &&
                sameMessage(TaskRunSession_PostgresSchema, prev.session, next)
                  ? prev.session
                  : next,
            }
          : undefined
      );
    } catch {
      if (seq === sessionFetchSeq.current) setFailed(true);
    } finally {
      if (seq === sessionFetchSeq.current) setLoading(false);
    }
  }, [taskRun.name]);

  useEffect(() => {
    setSnapshot(undefined);
    setFailed(false);
    setLoading(active && isRunning);
    if (active && isRunning) void fetchSession();
    return () => {
      sessionFetchSeq.current++;
    };
  }, [active, isRunning, fetchSession]);

  usePolling(active && isRunning, SESSION_POLL_INTERVAL_MS, fetchSession);

  useEffect(() => {
    if (!current || !active) return;
    const expire = () => setNow(Date.now());
    const timer = window.setTimeout(
      expire,
      Math.max(
        0,
        current.capturedAt + SESSION_SNAPSHOT_MAX_AGE_MS + 1 - Date.now()
      )
    );
    document.addEventListener("visibilitychange", expire);
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange", expire);
    };
  }, [active, current]);

  const refreshError = failed || stale;
  const updatedAt = current
    ? new Date(current.capturedAt).toLocaleString(i18n?.language)
    : undefined;
  const status = refreshError ? (
    <Alert
      variant="warning"
      title={
        failed
          ? t("task-run.session-refresh-failed")
          : t("task-run.session-stale")
      }
      description={
        updatedAt
          ? t("task-run.session-snapshot-at", { time: updatedAt })
          : undefined
      }
    >
      <AlertActions>
        <Tooltip content={t("common.refresh")}>
          <Button
            size="md"
            appearance="secondary"
            className="relative after:absolute after:-inset-1"
            aria-label={t("common.refresh")}
            disabled={loading || !active || !isRunning}
            onClick={() => {
              setLoading(true);
              void fetchSession();
            }}
          >
            <RefreshCw className="size-4" />
          </Button>
        </Tooltip>
      </AlertActions>
    </Alert>
  ) : diagnostic ? (
    <Alert
      variant="warning"
      title={t("task-run.session-blocking-detected")}
      description={
        <span aria-live="off">
          {t("task-run.session-snapshot-at", { time: updatedAt })}
        </span>
      }
    >
      <AlertActions>
        <AgentDiagnosticHelpButton
          context={diagnostic}
          getContext={() =>
            active && !failed && current
              ? getSessionBlockingDiagnostic({
                  run: taskRun,
                  snapshot: current,
                  now: Date.now(),
                })
              : undefined
          }
          className="relative after:absolute after:-inset-2"
        />
      </AlertActions>
    </Alert>
  ) : null;

  if (loading && !session) {
    return (
      <div className="flex items-center justify-center py-8 text-control-light">
        <Loader2 className="size-5 animate-spin" />
      </div>
    );
  }

  if (!session?.session) {
    if (status) return <div data-testid="task-run-session-panel">{status}</div>;
    return (
      <div className="rounded-sm border bg-control-bg p-3 text-sm text-control-light">
        {t("task-run.no-session-found")}
      </div>
    );
  }

  return (
    <div
      data-testid="task-run-session-panel"
      className="flex w-full min-w-0 flex-col gap-y-2"
    >
      {status}
      <SessionTable rows={[session.session]} />
      {/* When nothing blocks (the common case), a one-line note replaces the
          header + description + empty table box. */}
      {session.blockingSessions.length > 0 ? (
        <div>
          <div className="flex items-center justify-start gap-x-1 pt-2">
            <span className="text-sm font-medium text-control">
              {t("task-run.blocking-sessions")}
            </span>
            <span className="textinfolabel">
              ({t("task-run.blocking-sessions-description")})
            </span>
          </div>
          <div className="mt-2">
            <SessionTable rows={session.blockingSessions} />
          </div>
        </div>
      ) : (
        <div className="text-sm text-control-light">
          {t("task-run.no-blocking-sessions")}
        </div>
      )}
      {session.blockedSessions.length > 0 && (
        <div>
          <div className="flex items-center justify-start gap-x-2 pt-2">
            <AlignHorizontalJustifyStart className="size-4 opacity-80" />
            <span className="text-sm font-medium text-control">
              {t("task-run.blocked-sessions")}
            </span>
            <span className="textinfolabel">
              {t("task-run.blocked-sessions-description")}
            </span>
          </div>
          <div className="mt-2">
            <SessionTable rows={session.blockedSessions} />
          </div>
        </div>
      )}
    </div>
  );
}

function SessionTable({ rows }: { rows: TaskRunSession_Postgres_Session[] }) {
  const normalizedRows = useMemo(() => rows ?? [], [rows]);

  if (normalizedRows.length === 0) {
    return (
      <div className="rounded-sm border bg-control-bg p-3 text-sm text-control-light">
        -
      </div>
    );
  }

  return (
    <div className="overflow-auto rounded-sm border">
      <Table className="[&_td]:whitespace-nowrap [&_th]:whitespace-nowrap">
        <TableHeader>
          <TableRow className="hover:bg-transparent">
            <TableHead>pid</TableHead>
            <TableHead>blocked_by_pids</TableHead>
            <TableHead>query</TableHead>
            <TableHead>state</TableHead>
            <TableHead>wait_event_type</TableHead>
            <TableHead>wait_event</TableHead>
            <TableHead>datname</TableHead>
            <TableHead>usename</TableHead>
            <TableHead>application_name</TableHead>
            <TableHead>client_addr</TableHead>
            <TableHead>client_port</TableHead>
            <TableHead>backend_start</TableHead>
            <TableHead>xact_start</TableHead>
            <TableHead>query_start</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {normalizedRows.map((row) => (
            <TableRow key={`${row.pid}-${row.queryStart?.seconds ?? 0}`}>
              <TableCell>{row.pid}</TableCell>
              <TableCell>{row.blockedByPids.join(", ") || "-"}</TableCell>
              <TableCell>
                <div className="max-w-[360px] truncate">{row.query || "-"}</div>
              </TableCell>
              <TableCell>{row.state || "-"}</TableCell>
              <TableCell>{row.waitEventType || "-"}</TableCell>
              <TableCell>{row.waitEvent || "-"}</TableCell>
              <TableCell>{row.datname || "-"}</TableCell>
              <TableCell>{row.usename || "-"}</TableCell>
              <TableCell>{row.applicationName || "-"}</TableCell>
              <TableCell>{row.clientAddr || "-"}</TableCell>
              <TableCell>{row.clientPort || "-"}</TableCell>
              <TableCell>{formatSessionTime(row.backendStart)}</TableCell>
              <TableCell>{formatSessionTime(row.xactStart)}</TableCell>
              <TableCell>{formatSessionTime(row.queryStart)}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}

function formatSessionTime(
  ts: TaskRunSession_Postgres_Session["queryStart"] | undefined
) {
  const date = getDateForPbTimestampProtoEs(ts);
  if (!date) {
    return "-";
  }
  return date.toISOString().replace("T", " ").replace("Z", " UTC");
}
