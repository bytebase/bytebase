import { State } from "@/types/proto-es/v1/common_pb";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import { isValidDatabaseName } from "@/types/v1/database";
import { isValidProjectName } from "@/types/v1/project";
import { extractDatabaseResourceName } from "@/utils/v1/database";
import type { AgentChat, AgentMessage } from "../logic/types";
import type { PersistedAgentState } from "./agent";
import {
  AGENT_STORAGE_CLEANUP_TRIGGER_BYTES,
  estimateAgentStorageBytes,
} from "./storageBudget";

// The v1 SQL Assistant bounded each workspace/user history to 20 chats and 1 MiB.
const MAX_CHATS = 20;
const MAX_BYTES = 1024 * 1024;

export const isLegacySqlSourceIds = (ids: unknown): ids is string[] =>
  Array.isArray(ids) &&
  ids.length <= MAX_CHATS &&
  ids.every((id) => typeof id === "string" && !!id.trim() && id.length <= 128);

const isTimestamp = (value: unknown): value is number =>
  typeof value === "number" &&
  value >= 0 &&
  Number.isSafeInteger(value) &&
  Number.isFinite(new Date(value).getTime());

type Transcript = {
  chat: AgentChat & {
    legacySqlImport: NonNullable<AgentChat["legacySqlImport"]>;
  };
  messages: AgentMessage[];
};

const isRecord = (value: unknown): value is Record<string, unknown> =>
  !!value && typeof value === "object" && !Array.isArray(value);

function readTranscript(
  raw: unknown,
  workspaceName: string
): Transcript | undefined {
  if (!isRecord(raw)) return;
  const { id, instance, database, name, created_ts, messageList } = raw;
  if (
    typeof id !== "string" ||
    !id.trim() ||
    id.length > 128 ||
    typeof name !== "string" ||
    !isTimestamp(created_ts) ||
    !isValidDatabaseName(database) ||
    typeof instance !== "string" ||
    !Array.isArray(messageList) ||
    !messageList.length
  )
    return;
  const resource = extractDatabaseResourceName(database);
  if (resource.database !== database || resource.instance !== instance) return;

  const chatId = `legacy-sql:${id}`;
  const messages: AgentMessage[] = [];
  for (const message of messageList) {
    if (!isRecord(message)) return;
    const { author, content, status, error, created_ts: createdTs } = message;
    if (
      (author !== "USER" && author !== "AI") ||
      typeof content !== "string" ||
      typeof error !== "string" ||
      !isTimestamp(createdTs) ||
      (status !== "DONE" && status !== "FAILED" && status !== "LOADING")
    )
      return;
    messages.push({
      id: `${chatId}:${messages.length}`,
      chatId,
      role: author === "USER" ? "user" : "assistant",
      content,
      createdTs,
      metadata: { legacySqlStatus: status, error: error || undefined },
    });
  }
  return {
    chat: {
      id: chatId,
      title:
        name.trim() ||
        messages[0].content?.slice(0, 80) ||
        resource.databaseName,
      workspaceName,
      createdTs: created_ts,
      updatedTs: messages[messages.length - 1].createdTs,
      archived: false,
      status: "idle",
      totalTokensUsed: 0,
      legacySqlImport: {
        version: 2,
        sourceId: id,
        readOnly: false,
        instance,
        database,
      },
    },
    messages,
  };
}

function knownSources(
  state: Pick<PersistedAgentState, "chats" | "legacySqlSourceIds">
) {
  const ids = new Set(state.legacySqlSourceIds);
  for (const chat of state.chats) {
    if (chat.legacySqlImport) ids.add(chat.legacySqlImport.sourceId);
  }
  return ids;
}

export async function resolveLegacySqlChats(
  source: string,
  workspaceName: string,
  state: Pick<PersistedAgentState, "chats" | "legacySqlSourceIds">,
  lookup: (names: string[], silent: boolean) => Promise<Database[]>
): Promise<Transcript[]> {
  if (
    source.length > MAX_BYTES ||
    new TextEncoder().encode(source).length > MAX_BYTES
  )
    return [];
  const raw: unknown = JSON.parse(source);
  if (
    !isRecord(raw) ||
    raw.version !== 1 ||
    !Array.isArray(raw.conversations) ||
    raw.conversations.length > MAX_CHATS
  )
    return [];
  const seen = knownSources(state);
  const pending: Transcript[] = [];
  for (const item of raw.conversations) {
    if (isRecord(item) && typeof item.id === "string" && seen.has(item.id))
      continue;
    const transcript = readTranscript(item, workspaceName);
    if (!transcript) continue;
    seen.add(transcript.chat.legacySqlImport.sourceId);
    pending.push(transcript);
  }

  if (!pending.length) return [];
  const names = new Set(
    pending.map(({ chat }) => chat.legacySqlImport.database)
  );
  // A workspace instance's database may have moved since the tab cached it.
  const databases = await lookup([...names], true);
  return pending
    .filter(({ chat }) => {
      const name = chat.legacySqlImport.database;
      const matches = databases.filter((db) => db.name === name);
      if (matches.length !== 1) return false;
      const { project, state } = matches[0];
      if (
        state !== State.ACTIVE ||
        !isValidProjectName(project) ||
        !/^projects\/[A-Za-z0-9_-]+$/.test(project) ||
        (name.startsWith("projects/") && !name.startsWith(`${project}/`))
      )
        return false;
      chat.context = project;
      return true;
    })
    .sort((a, b) => b.chat.updatedTs - a.chat.updatedTs);
}

// Under both Agent locks, append to the latest encoded snapshot without
// rewriting existing messages, reclaiming history, or changing selection.
export function appendLegacySqlChats(
  storage: Storage,
  key: string,
  transcripts: Transcript[]
) {
  const saved = storage.getItem(key);
  if (!saved) return;
  const state = JSON.parse(saved) as PersistedAgentState;
  if (
    state.legacySqlSourceIds !== undefined &&
    !isLegacySqlSourceIds(state.legacySqlSourceIds)
  )
    return;
  const seen = knownSources(state);
  let remaining =
    AGENT_STORAGE_CLEANUP_TRIGGER_BYTES - estimateAgentStorageBytes(storage);
  let changed = false;
  for (const { chat, messages } of transcripts) {
    const { sourceId } = chat.legacySqlImport;
    if (
      seen.size >= MAX_CHATS ||
      seen.has(sourceId) ||
      state.chats.some((c) => c.id === chat.id)
    )
      continue;
    const bytes =
      2 * JSON.stringify([chat, chat.id, messages, sourceId]).length;
    if (bytes >= remaining) continue;
    remaining -= bytes;
    state.chats.push(chat);
    state.messagesByChatId[chat.id] = messages;
    seen.add(sourceId);
    changed = true;
  }
  if (!changed) return;
  state.legacySqlSourceIds = [...seen];
  const value = JSON.stringify(state);
  if (
    estimateAgentStorageBytes(storage, { key, value }) <
    AGENT_STORAGE_CLEANUP_TRIGGER_BYTES
  ) {
    storage.setItem(key, value);
  }
}
