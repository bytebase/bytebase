import type { AgentMessage } from "./types";

// V1 imports were entirely historical. In continued chats only the original
// messages carry a status, so new turns retain their normal Agent metadata.
export function passiveSqlHistory(
  messages: AgentMessage[],
  entireChat: boolean
) {
  return messages.flatMap((message): AgentMessage[] => {
    const status = message.metadata?.legacySqlStatus;
    if (!entireChat && !status) return [message];
    const { id, chatId, role, createdTs, content } = message;
    if (role !== "user" && role !== "assistant") return [];
    return [
      {
        id,
        chatId,
        role,
        createdTs,
        content,
        metadata: {
          legacySqlStatus: status ?? "DONE",
          error: message.metadata?.error,
        },
      },
    ];
  });
}
