import type { Timestamp } from "@bufbuild/protobuf/wkt";
import {
  type TaskRun,
  TaskRun_Status,
  type TaskRunSession_Postgres,
  type TaskRunSession_Postgres_Session,
} from "@/types/proto-es/v1/rollout_service_pb";
import { normalizeAgentDiagnosticCapability } from "./diagnosticCapability";
import type { AgentDiagnosticContext } from "./diagnosticHelp";

export const SESSION_SNAPSHOT_MAX_AGE_MS = 15_000;

const RUN_NAME =
  /^(?<plan>(?<project>projects\/[a-z](?:[a-z0-9-]{0,61}[a-z0-9])?)\/plans\/[1-9]\d*)\/rollout\/stages\/(?:[a-z](?:[a-z0-9-]*[a-z0-9])?|[1-9]\d*|-)\/tasks\/[1-9]\d*\/taskRuns\/[1-9]\d*$/;
const SESSION_STATES = new Set([
  "active",
  "idle",
  "idle in transaction",
  "idle in transaction (aborted)",
  "fastpath function call",
  "disabled",
]);
const MAX_RELATED_SESSIONS = 2;
const MAX_BLOCKED_BY_PIDS = 4;
const WAIT_EVENT_TYPES = new Set([
  "Activity",
  "BufferPin",
  "Client",
  "Extension",
  "IO",
  "IPC",
  "Lock",
  "LWLock",
  "Timeout",
  "InjectionPoint",
]);
const WAIT_EVENTS = new Set([
  "relation",
  "extend",
  "frozenid",
  "page",
  "tuple",
  "transactionid",
  "virtualxid",
  "spectoken",
  "object",
  "userlock",
  "advisory",
  "applytransaction",
  "ClientRead",
  "ClientWrite",
  "DataFileRead",
  "DataFileWrite",
  "WALRead",
  "WALWrite",
  "WALSync",
  "PgSleep",
]);

function validPid(pid: string): boolean {
  return /^[1-9]\d{0,9}$/.test(pid) && Number(pid) <= 2_147_483_647;
}

function blockerPids(values: readonly string[]): string[] {
  // PostgreSQL represents prepared-transaction blockers as 0, without a session.
  return [
    ...new Set(values.filter((pid) => pid === "0" || validPid(pid))),
  ].sort((left, right) => Number(left) - Number(right));
}

function ageSeconds(timestamp: Timestamp | undefined, capturedAt: number) {
  if (!timestamp) return undefined;
  const start = Number(timestamp.seconds) * 1000 + timestamp.nanos / 1_000_000;
  const age = Math.floor((capturedAt - start) / 1000);
  return Number.isSafeInteger(age) && age >= 0 ? age : undefined;
}

function sessionEvidence(
  row: TaskRunSession_Postgres_Session,
  capturedAt: number
) {
  const blockedBy = blockerPids(row.blockedByPids);
  return {
    pid: row.pid,
    blockedByPids: blockedBy.slice(0, MAX_BLOCKED_BY_PIDS),
    ...(blockedBy.length > MAX_BLOCKED_BY_PIDS
      ? { omittedBlockedByPids: blockedBy.length - MAX_BLOCKED_BY_PIDS }
      : {}),
    state: row.state && SESSION_STATES.has(row.state) ? row.state : undefined,
    waitEventType:
      row.waitEventType && WAIT_EVENT_TYPES.has(row.waitEventType)
        ? row.waitEventType
        : undefined,
    waitEvent:
      row.waitEvent && WAIT_EVENTS.has(row.waitEvent)
        ? row.waitEvent
        : undefined,
    transactionAgeSeconds: ageSeconds(row.xactStart, capturedAt),
    queryAgeSeconds: ageSeconds(row.queryStart, capturedAt),
  };
}

export function getSessionBlockingDiagnostic({
  run,
  snapshot,
  now,
}: {
  run: Pick<TaskRun, "name" | "status">;
  snapshot: {
    taskRunName: string;
    capturedAt: number;
    session: TaskRunSession_Postgres;
  };
  now: number;
}): AgentDiagnosticContext | undefined {
  const age = now - snapshot.capturedAt;
  const match = RUN_NAME.exec(run.name);
  if (
    run.status !== TaskRun_Status.RUNNING ||
    !match ||
    match[0] !== run.name ||
    run.name.length > 512 ||
    snapshot.taskRunName !== run.name ||
    !Number.isFinite(now) ||
    !Number.isFinite(snapshot.capturedAt) ||
    !Number.isFinite(new Date(snapshot.capturedAt).getTime()) ||
    age < 0 ||
    age > SESSION_SNAPSHOT_MAX_AGE_MS
  )
    return undefined;

  const resource = normalizeAgentDiagnosticCapability({
    kind: "diagnostic",
    resource: {
      kind: "plan",
      name: match.groups!.plan,
      project: match.groups!.project,
      label: match.groups!.plan,
    },
  })?.resource;
  const current = snapshot.session.session;
  if (!resource || !current || !validPid(current.pid)) return undefined;

  const related = (rows: readonly TaskRunSession_Postgres_Session[]) =>
    [...rows]
      .filter((row) => validPid(row.pid) && row.pid !== current.pid)
      .sort((left, right) => Number(left.pid) - Number(right.pid));
  const blocking = related(snapshot.session.blockingSessions);
  const blocked = related(snapshot.session.blockedSessions);
  if (
    blockerPids(current.blockedByPids).length === 0 &&
    blocking.length === 0 &&
    blocked.length === 0
  )
    return undefined;

  // Bound the graph before generic prompt serialization, which truncates prose
  // and would otherwise turn a large JSON graph into incomplete evidence.
  const graph = {
    current: sessionEvidence(current, snapshot.capturedAt),
    blocking: blocking
      .slice(0, MAX_RELATED_SESSIONS)
      .map((row) => sessionEvidence(row, snapshot.capturedAt)),
    blocked: blocked
      .slice(0, MAX_RELATED_SESSIONS)
      .map((row) => sessionEvidence(row, snapshot.capturedAt)),
    counts: { blocking: blocking.length, blocked: blocked.length },
    omitted: {
      blocking: Math.max(0, blocking.length - MAX_RELATED_SESSIONS),
      blocked: Math.max(0, blocked.length - MAX_RELATED_SESSIONS),
    },
  };
  let detail = JSON.stringify(graph);
  while (detail.length > 1900) {
    const direction =
      graph.blocking.length >= graph.blocked.length ? "blocking" : "blocked";
    if (graph[direction].length === 0) return undefined;
    graph[direction].pop();
    graph.omitted[direction]++;
    detail = JSON.stringify(graph);
  }
  return {
    kind: "session-blocking",
    resource,
    sourceId: run.name,
    summary:
      "PostgreSQL blocking relationships returned by the session UI request for this running Task Run; session attribution is not independently verified.",
    detail,
    facts: [
      {
        label: "Captured at",
        value: new Date(snapshot.capturedAt).toISOString(),
      },
      {
        label: "Status",
        value: "RUNNING at capture; subsequent state is unknown.",
      },
      {
        label: "Attribution",
        value:
          "UI-fetched observation requested for this Task Run; session ownership is not independently verified. Verify attribution before taking action.",
      },
      {
        label: "Related sessions",
        value:
          "Blocking and blocked sessions may belong to other projects; their project ownership is unknown.",
      },
      {
        label: "Recovery",
        value:
          "Unknown; this snapshot does not establish execution effects or recovery.",
      },
      {
        label: "Omitted data",
        value:
          "SQL, database, login, application and client identity fields are not included. Unrecognized state and wait names are omitted.",
      },
    ],
  };
}
