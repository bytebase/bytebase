import { SHA256 } from "crypto-js";
import type { PersistedAgentState } from "./agent";
import { canDiscardStoredAgentHistory } from "./legacyStateRetention";
import { parseAgentStoredState } from "./stateStorage";

export interface AgentStorageCleanupReview {
  token: string;
  otherChatCount: number;
  otherHistoryCount: number;
}

interface AgentStorageCleanupSnapshot {
  review: AgentStorageCleanupReview;
  entries: ReadonlyMap<string, string | null>;
}

const roots = ["bb-agent-state-v2", "bb-agent-state-v3"];

function readAgentStorageEntries(storage: Storage): [string, string | null][] {
  return Array.from({ length: storage.length }, (_, index) =>
    storage.key(index)
  )
    .filter(
      (key): key is string =>
        !!key &&
        roots.some((root) => key === root || key.startsWith(`${root}.`))
    )
    .map((key) => [key, storage.getItem(key)]);
}

export function captureAgentStorageCleanup(
  state: PersistedAgentState,
  storage: Storage,
  currentKey: string
): AgentStorageCleanupSnapshot | null {
  try {
    const root = roots.find(
      (root) => currentKey === root || currentKey.startsWith(`${root}.`)
    );
    if (!root) return null;
    const currentKeys = new Set(
      roots.map((alias) => alias + currentKey.slice(root.length))
    );
    let otherHistoryCount = 0;
    storage.getItem(currentKey);
    const entries = readAgentStorageEntries(storage);
    for (const [key, value] of entries) {
      if (value === null || currentKeys.has(key)) continue;
      try {
        const raw = parseAgentStoredState(value, {
          strictCompressionMarkers: true,
        });
        if (canDiscardStoredAgentHistory(raw, key)) otherHistoryCount++;
      } catch {
        // Unreadable histories are not cleanup candidates.
      }
    }
    entries.sort(([a], [b]) => a.localeCompare(b));
    return {
      review: {
        token: SHA256(
          JSON.stringify({ currentKey, state, entries })
        ).toString(),
        otherChatCount: state.chats.filter(
          (chat) => chat.id !== state.currentChatId
        ).length,
        otherHistoryCount,
      },
      entries: new Map(entries),
    };
  } catch {
    return null;
  }
}

export function reviewAgentStorageCleanup(
  state: PersistedAgentState,
  storage: Storage,
  currentKey: string
): AgentStorageCleanupReview | null {
  return captureAgentStorageCleanup(state, storage, currentKey)?.review ?? null;
}
