import { beforeEach, describe, expect, test } from "vitest";
import { createAgentStore, useAgentStore } from "../store/agent";
import {
  beginAgentPageNavigation,
  captureAgentPageHandoffContext,
  minimizeAgentAfterPageHandoff,
  takeAgentPageNavigation,
} from "./pageHandoff";

beforeEach(() => {
  const initial = createAgentStore().getState();
  useAgentStore.setState({
    chats: initial.chats,
    messagesByChatId: initial.messagesByChatId,
    pendingAskByChatId: initial.pendingAskByChatId,
    draftsByChatId: initial.draftsByChatId,
    currentChatId: initial.currentChatId,
    workspaceName: "workspaces/example",
    userEmail: "member@example.com",
    visible: true,
    minimized: false,
    abortControllersByChatId: {},
  });
});

describe("page handoff", () => {
  test("minimizes without interrupting or clearing the source conversation", () => {
    const store = useAgentStore.getState();
    const chat = store.createChat({ context: "projects/example" });
    store.addMessage({
      chatId: chat.id,
      role: "user",
      content: "Help me configure a rule.",
    });
    store.setDraft(chat.id, { text: "Keep this draft" });
    const controller = new AbortController();
    store.setAbortController(chat.id, controller);
    const messages = store.getMessages(chat.id);
    const context = captureAgentPageHandoffContext(chat.id);
    expect(context?.chatId).toBe(chat.id);
    expect(useAgentStore.getState().minimized).toBe(false);
    minimizeAgentAfterPageHandoff(context);
    const current = useAgentStore.getState();
    expect(current.visible).toBe(true);
    expect(current.minimized).toBe(true);
    expect(current.currentChatId).toBe(chat.id);
    expect(current.getMessages(chat.id)).toEqual(messages);
    expect(current.getDraft(chat.id).text).toBe("Keep this draft");
    expect(controller.signal.aborted).toBe(false);
  });

  test.each(["chat", "workspace", "account", "closed"] as const)(
    "does not minimize after the %s changes",
    (change) => {
      const store = useAgentStore.getState();
      store.createChat({ context: "projects/example" });
      const context = captureAgentPageHandoffContext();
      if (change === "chat") store.createChat({ context: "projects/another" });
      if (change === "workspace")
        useAgentStore.setState({ workspaceName: "workspaces/another" });
      if (change === "account")
        useAgentStore.setState({ userEmail: "another@example.com" });
      if (change === "closed") useAgentStore.setState({ visible: false });
      minimizeAgentAfterPageHandoff(context);
      expect(useAgentStore.getState().minimized).toBe(false);
    }
  );

  test("does not capture another chat or a closed window", () => {
    const store = useAgentStore.getState();
    const first = store.createChat({ context: "projects/example" });
    store.createChat({ context: "projects/another" });
    expect(captureAgentPageHandoffContext(first.id)).toBeUndefined();
    useAgentStore.setState({ visible: false });
    expect(captureAgentPageHandoffContext()).toBeUndefined();
    minimizeAgentAfterPageHandoff(undefined);
    expect(useAgentStore.getState().minimized).toBe(false);
  });
});

describe("agent page navigation", () => {
  const destination = "/projects/example/plans/42/specs/spec-1";

  test("hands matching navigation provenance to the guard exactly once", () => {
    const store = useAgentStore.getState();
    const chat = store.createChat({ context: "projects/example" });
    store.addMessage({
      chatId: chat.id,
      role: "user",
      content: "Review the SQL.",
    });
    store.setDraft(chat.id, { text: "Keep this draft" });
    const messages = store.getMessages(chat.id);
    const context = captureAgentPageHandoffContext(chat.id);
    const finish = beginAgentPageNavigation(context, destination);

    expect(takeAgentPageNavigation(destination)).toEqual({
      chatId: chat.id,
      workspaceName: "workspaces/example",
      userEmail: "member@example.com",
    });
    expect(takeAgentPageNavigation(destination)).toBeUndefined();
    finish();
    const current = useAgentStore.getState();
    expect(current.visible).toBe(true);
    expect(current.minimized).toBe(false);
    expect(current.currentChatId).toBe(chat.id);
    expect(current.getMessages(chat.id)).toEqual(messages);
    expect(current.getDraft(chat.id).text).toBe("Keep this draft");
  });

  test.each([
    "/projects/example/plans/43/specs/spec-1",
    "/projects/example/plans/42/specs/spec-10",
    "/projects/example/plans/42/specs/spec-1?view=changes",
    "/projects/example/plans/42/specs/spec-1#statement",
  ])("does not consume provenance for a different destination %s", (other) => {
    useAgentStore.getState().createChat({ context: "projects/example" });
    const context = captureAgentPageHandoffContext();
    const finish = beginAgentPageNavigation(context, destination);

    expect(takeAgentPageNavigation(other)).toBeUndefined();
    expect(takeAgentPageNavigation(destination)).toEqual(context);
    finish();
  });

  test.each([
    "chat",
    "workspace",
    "account",
    "closed",
    "missing-chat",
  ] as const)(
    "rejects and consumes provenance after the %s changes",
    (change) => {
      const store = useAgentStore.getState();
      store.createChat({ context: "projects/example" });
      const context = captureAgentPageHandoffContext();
      const originalState = useAgentStore.getState();
      const finish = beginAgentPageNavigation(context, destination);
      if (change === "chat") store.createChat({ context: "projects/another" });
      if (change === "workspace")
        useAgentStore.setState({ workspaceName: "workspaces/another" });
      if (change === "account")
        useAgentStore.setState({ userEmail: "another@example.com" });
      if (change === "closed") useAgentStore.setState({ visible: false });
      if (change === "missing-chat") useAgentStore.setState({ chats: [] });

      expect(takeAgentPageNavigation(destination)).toBeUndefined();
      useAgentStore.setState({
        chats: originalState.chats,
        currentChatId: originalState.currentChatId,
        workspaceName: originalState.workspaceName,
        userEmail: originalState.userEmail,
        visible: originalState.visible,
      });
      expect(takeAgentPageNavigation(destination)).toBeUndefined();
      finish();
    }
  );

  test("clears an abandoned navigation without granting provenance", () => {
    useAgentStore.getState().createChat({ context: "projects/example" });
    const finish = beginAgentPageNavigation(
      captureAgentPageHandoffContext(),
      destination
    );

    finish();

    expect(takeAgentPageNavigation(destination)).toBeUndefined();
  });

  test("does not grant provenance without a captured source chat", () => {
    const finish = beginAgentPageNavigation(undefined, destination);

    expect(takeAgentPageNavigation(destination)).toBeUndefined();
    finish();
  });

  test.each(["same", "different"] as const)(
    "older cleanup cannot erase a newer navigation to a %s destination",
    (kind) => {
      useAgentStore.getState().createChat({ context: "projects/example" });
      const context = captureAgentPageHandoffContext();
      const finishOlder = beginAgentPageNavigation(context, destination);
      const nextDestination =
        kind === "same" ? destination : "/projects/example/plans/43";
      const finishNewer = beginAgentPageNavigation(context, nextDestination);

      finishOlder();

      if (kind === "different")
        expect(takeAgentPageNavigation(destination)).toBeUndefined();
      expect(takeAgentPageNavigation(nextDestination)).toEqual(context);
      expect(takeAgentPageNavigation(nextDestination)).toBeUndefined();
      finishNewer();
    }
  );
});
