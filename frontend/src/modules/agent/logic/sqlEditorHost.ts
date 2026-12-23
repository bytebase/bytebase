import type { captureAgentQueryResultTarget } from "@/modules/sql-editor/model/agentQueryResult";
import { useAgentStore } from "../store/agent";
import {
  type AgentSqlContextCapture,
  type AgentSqlEditorTarget,
  normalizeAgentSqlEditorSnapshot,
} from "./sqlEditorContext";

export interface AgentSqlTargetState {
  status: "ready" | "stale" | "readonly" | "unavailable";
}

export type AgentSqlSelectionCapture =
  | { status: "ready"; sql: string }
  | { status: Exclude<AgentSqlTargetState["status"], "ready"> };

export type AgentSqlEditRequest = {
  target: AgentSqlEditorTarget;
  sql: string;
} & (
  | { mode: "insert" | "replace-selection" }
  | { mode: "replace-statement"; originalSql: string }
);

export interface AgentSqlEditResult {
  status: "applied" | Exclude<AgentSqlTargetState["status"], "ready">;
}

export interface AgentSqlEditorHost {
  id: string;
  slot: HTMLElement;
  mainColumn: HTMLElement;
  resizer: HTMLElement;
  paneRatio: number;
  settlePaneRatio?: (ratio: number) => void;
  captureContext(): AgentSqlContextCapture;
  captureSelection?(target: AgentSqlEditorTarget): AgentSqlSelectionCapture;
  captureQueryResultTarget?: typeof captureAgentQueryResultTarget;
  inspect?(target: AgentSqlEditorTarget): AgentSqlTargetState;
  applySql?(request: AgentSqlEditRequest): AgentSqlEditResult;
}

export function registerAgentSqlEditorHost(host: AgentSqlEditorHost) {
  const snapshot = { ...host };
  const registration = () => snapshot;
  useAgentStore.setState({ sqlEditorHost: registration });
  return () => {
    if (useAgentStore.getState().sqlEditorHost === registration) {
      useAgentStore.setState({ sqlEditorHost: undefined });
    }
  };
}

export function getRegisteredAgentSqlEditorHost() {
  const host = useAgentStore.getState().sqlEditorHost?.();
  return host?.slot.isConnected ? host : undefined;
}

export function getCurrentAgentSqlEditorContext():
  | AgentSqlContextCapture
  | undefined {
  const host = getRegisteredAgentSqlEditorHost();
  if (!host) return undefined;
  const capture = host.captureContext();
  const snapshot =
    capture?.kind === "ready" &&
    normalizeAgentSqlEditorSnapshot(capture.snapshot);
  return snapshot ? { kind: "ready", snapshot } : { kind: "pending" };
}
