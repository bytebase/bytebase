import { describe, expect, test, vi } from "vitest";
import type { PersistedAgentState } from "./agent";
import { reviewAgentStorageCleanup } from "./storageCleanupReview";

const currentKey = "bb-agent-state-v3.4:test.member@example.com";
const state = (ids = ["current", "other"]): PersistedAgentState => ({
  currentChatId: ids.includes("current") ? "current" : (ids[0] ?? null),
  chats: ids.map((id) => ({
    id,
    title: id,
    status: "idle",
    archived: false,
    createdTs: 1,
    updatedTs: 1,
    totalTokensUsed: 0,
  })),
  messagesByChatId: {},
  draftsByChatId: {},
  pendingAskByChatId: {},
  queuedUserMessagesByChatId: {},
});
const storageWith = (entries: [string, string][]): Storage => {
  const values = new Map(entries);
  return {
    get length() {
      return values.size;
    },
    key: (index) => [...values.keys()][index] ?? null,
    getItem: vi.fn((key) => values.get(key) ?? null),
    setItem: vi.fn((key, value) => values.set(key, value)),
    removeItem: vi.fn((key) => values.delete(key)),
    clear: vi.fn(),
  };
};

describe("reviewAgentStorageCleanup", () => {
  test("bounds the current-chat and other-scope effects without changing storage or exposing titles", () => {
    const peer = state(["private other-account title"]);
    const storage = storageWith([
      [currentKey, JSON.stringify(state())],
      [currentKey.replace("v3", "v2"), JSON.stringify(state())],
      ["bb-agent-state-v3.5:other.other@example.com", JSON.stringify(peer)],
      ["bb-agent-state-v3.opaque", "unreadable"],
      ["unrelated", "private unrelated data"],
    ]);
    const review = reviewAgentStorageCleanup(state(), storage, currentKey);
    expect(review).toMatchObject({ otherChatCount: 1, otherHistoryCount: 1 });
    expect(review?.token).toMatch(/^[a-f0-9]{64}$/);
    expect(JSON.stringify(review)).not.toContain("private");
    expect(storage.setItem).not.toHaveBeenCalled();
    expect(storage.removeItem).not.toHaveBeenCalled();
    expect(storage.clear).not.toHaveBeenCalled();
    expect(storage.getItem).not.toHaveBeenCalledWith("unrelated");
  });

  test("invalidates consent when current chats or another scope change", () => {
    const peerKey = "bb-agent-state-v3.5:other.other@example.com";
    const storage = storageWith([
      [peerKey, JSON.stringify(state(["private"]))],
    ]);
    const first = reviewAgentStorageCleanup(state(), storage, currentKey)!;
    expect(reviewAgentStorageCleanup(state(), storage, currentKey)?.token).toBe(
      first.token
    );
    expect(
      reviewAgentStorageCleanup(state(["current", "new"]), storage, currentKey)
        ?.token
    ).not.toBe(first.token);
    storage.setItem(
      peerKey,
      JSON.stringify({
        ...state(["private"]),
        draftsByChatId: { private: { text: "new draft" } },
      })
    );
    expect(
      reviewAgentStorageCleanup(state(), storage, currentKey)?.token
    ).not.toBe(first.token);
  });

  test("does not claim a review when storage cannot be read", () => {
    const storage = storageWith([]);
    vi.mocked(storage.getItem).mockImplementation(() => {
      throw new Error("Denied");
    });
    expect(reviewAgentStorageCleanup(state(), storage, currentKey)).toBeNull();
  });
});
