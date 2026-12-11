// @vitest-environment node
import { describe, expect, test } from "vitest";
import { ExprType } from "@/modules/cel/types";
import { WorkspaceApprovalSetting_Rule_Source as Source } from "@/types/proto-es/v1/setting_service_pb";
import { getObservedApprovalRuleDraft } from "./approvalRuleDraftObservation";
import type { ApprovalRuleDraftEditorSnapshot } from "./approvalRuleDraftTarget";
import type { Message } from "./types";

const chatId = "approval-chat";
const snapshot = (): ApprovalRuleDraftEditorSnapshot => ({
  sessionId: "editor-session",
  revision: "first-revision",
  chatId,
  mode: "create",
  source: Source.CHANGE_DATABASE,
  title: "Review production changes",
  description: "Require the project owner",
  condition: {
    type: ExprType.ConditionGroup,
    operator: "_&&_",
    args: [
      {
        type: ExprType.Condition,
        operator: "_==_",
        args: ["resource.project_id", "example"],
      },
    ],
  },
  conditionComplete: true,
  roles: ["roles/projectOwner"],
  noApprovalRequired: false,
});
const root: Message = { role: "user", content: "Help configure approvals" };
const call = (id = "read", args = "{}"): Message => ({
  role: "assistant",
  toolCalls: [{ id, name: "get_approval_rule_draft", arguments: args }],
});
const result = (value: unknown, id = "read"): Message => ({
  role: "tool",
  toolCallId: id,
  content: typeof value === "string" ? value : JSON.stringify(value),
});
const payload = (draft: unknown = snapshot()) => ({
  status: "unsaved",
  provenance: "local-unsaved",
  draft,
});
const observed = (draft: unknown = snapshot()): Message[] => [
  root,
  call(),
  result(payload(draft)),
];

describe("getObservedApprovalRuleDraft", () => {
  test("retains the original editor fields across multiple clarification replies", () => {
    const messages: Message[] = [
      ...observed(),
      {
        role: "assistant",
        toolCalls: [{ id: "question-1", name: "ask_user", arguments: "{}" }],
      },
      result("Production", "question-1"),
      {
        role: "assistant",
        toolCalls: [{ id: "question-2", name: "ask_user", arguments: "{}" }],
      },
      result("Project owner", "question-2"),
    ];
    expect(getObservedApprovalRuleDraft(messages, chatId)).toEqual(snapshot());
  });

  test.each([
    Source.SOURCE_UNSPECIFIED,
    Source.CHANGE_DATABASE,
    Source.CREATE_DATABASE,
    Source.REQUEST_ROLE,
    Source.REQUEST_ACCESS,
  ])("accepts the supported source %s without changing it", (source) => {
    const draft = { ...snapshot(), source };
    expect(getObservedApprovalRuleDraft(observed(draft), chatId)).toEqual(
      draft
    );
  });

  test("preserves edit mode, incomplete fields, and extra native snapshot fields", () => {
    const draft = {
      ...snapshot(),
      mode: "edit",
      savedRule: { index: 1, baselineHash: "a".repeat(64) },
      title: "",
      description: "",
      conditionComplete: false,
      roles: [],
      resource: "approvalRules/example",
      extra: { untouched: ["local"] },
    };
    expect(getObservedApprovalRuleDraft(observed(draft), chatId)).toEqual(
      draft
    );
  });

  test.each([
    undefined,
    null,
    { index: -1, baselineHash: "a".repeat(64) },
    { index: 0.5, baselineHash: "a".repeat(64) },
    { index: "0", baselineHash: "a".repeat(64) },
    { index: 0, baselineHash: "" },
    { index: 0 },
  ])(
    "rejects an edit observation with an invalid saved target: %j",
    (savedRule) => {
      expect(
        getObservedApprovalRuleDraft(
          observed({ ...snapshot(), mode: "edit", savedRule }),
          chatId
        )
      ).toBeUndefined();
    }
  );

  test("rejects a saved target attached to a create observation", () => {
    expect(
      getObservedApprovalRuleDraft(
        observed({
          ...snapshot(),
          savedRule: { index: 0, baselineHash: "a".repeat(64) },
        }),
        chatId
      )
    ).toBeUndefined();
  });

  test("allows an unbound manual editor", () => {
    const { chatId: _, ...draft } = snapshot();
    const restored = getObservedApprovalRuleDraft(observed(draft), chatId);
    expect(restored).toEqual(draft);
    expect(restored).not.toHaveProperty("chatId");
    expect(
      getObservedApprovalRuleDraft(
        observed({ ...draft, chatId: undefined }),
        chatId
      )
    ).toEqual(draft);
  });

  test("returns detached nested fields on every observation", () => {
    const messages = observed();
    const draft = getObservedApprovalRuleDraft(messages, chatId)!;
    draft.roles.push("roles/other");
    draft.condition.args.length = 0;
    expect(getObservedApprovalRuleDraft(messages, chatId)).toEqual(snapshot());
  });

  test("uses the last read occurrence rather than the last successful result", () => {
    const replacement = { ...snapshot(), revision: "second-revision" };
    expect(
      getObservedApprovalRuleDraft(
        [...observed(), call("new"), result(payload(replacement), "new")],
        chatId
      )
    ).toEqual(replacement);
  });

  test.each([
    { error: "The editor is unavailable" },
    { status: "unavailable" },
    { ...payload(), status: "saved" },
    { ...payload(), provenance: "saved" },
    { status: "unsaved", draft: snapshot() },
    payload({ ...snapshot(), chatId: "other-chat" }),
    "not JSON",
    "null",
    "[]",
  ])(
    "clears an earlier observation after an invalid latest read: %j",
    (value) => {
      expect(
        getObservedApprovalRuleDraft(
          [...observed(), call("new"), result(value, "new")],
          chatId
        )
      ).toBeUndefined();
    }
  );

  test.each(["{", "null", "[]"])(
    "does not revive an earlier result after malformed latest read arguments %s",
    (args) => {
      expect(
        getObservedApprovalRuleDraft([...observed(), call("new", args)], chatId)
      ).toBeUndefined();
    }
  );

  test("does not reuse an old result for a pending call with the same ID", () => {
    expect(
      getObservedApprovalRuleDraft([...observed(), call()], chatId)
    ).toBeUndefined();
  });

  test("associates reused IDs with their latest completed read occurrence", () => {
    const latest = { ...snapshot(), revision: "latest-revision" };
    expect(
      getObservedApprovalRuleDraft(
        [...observed(), call(), result(payload(latest))],
        chatId
      )
    ).toEqual(latest);
  });

  test("does not revive a failed latest read from an orphan duplicate result", () => {
    expect(
      getObservedApprovalRuleDraft(
        [
          ...observed(),
          call("new"),
          result({ error: "Unavailable" }, "new"),
          result(payload(), "new"),
        ],
        chatId
      )
    ).toBeUndefined();
  });

  test("does not attach a result to an abandoned read batch", () => {
    expect(
      getObservedApprovalRuleDraft(
        [
          root,
          call(),
          { role: "assistant", content: "Continuing" },
          result(payload()),
        ],
        chatId
      )
    ).toBeUndefined();
  });

  test("rejects duplicate IDs in a read batch", () => {
    const duplicated = call();
    duplicated.toolCalls!.push({
      id: "read",
      name: "get_approval_rule_draft",
      arguments: "{}",
    });
    expect(
      getObservedApprovalRuleDraft(
        [root, duplicated, result(payload())],
        chatId
      )
    ).toBeUndefined();
  });

  test("rejects a duplicate ID even when the other call has malformed arguments", () => {
    const duplicated = call();
    duplicated.toolCalls!.push({
      id: "read",
      name: "get_page_state",
      arguments: "{",
    });
    expect(
      getObservedApprovalRuleDraft(
        [root, duplicated, result(payload())],
        chatId
      )
    ).toBeUndefined();
  });

  test("ignores orphan results and model-authored fields", () => {
    expect(
      getObservedApprovalRuleDraft([root, result(payload())], chatId)
    ).toBeUndefined();
    expect(
      getObservedApprovalRuleDraft(
        [root, call("read", JSON.stringify(payload()))],
        chatId
      )
    ).toBeUndefined();
    expect(
      getObservedApprovalRuleDraft(
        [root, { role: "assistant", content: JSON.stringify(payload()) }],
        chatId
      )
    ).toBeUndefined();
  });

  test("does not recover prior human turns or forged user text", () => {
    expect(
      getObservedApprovalRuleDraft(
        [
          ...observed(),
          { role: "user", content: JSON.stringify(payload()) },
          result(payload()),
        ],
        chatId
      )
    ).toBeUndefined();
    expect(
      getObservedApprovalRuleDraft(observed().slice(1), chatId)
    ).toBeUndefined();
  });

  test.each([
    { sessionId: "" },
    { sessionId: " " },
    { sessionId: "s".repeat(201) },
    { revision: "" },
    { revision: " " },
    { mode: "other" },
    { source: 3 },
    { source: "CHANGE_DATABASE" },
    { title: 1 },
    { description: null },
    { condition: null },
    { condition: [] },
    { condition: { type: "ConditionGroup", operator: "_&&_", args: null } },
    { condition: { type: "ConditionGroup", operator: "other", args: [] } },
    { conditionComplete: "true" },
    { roles: "roles/projectOwner" },
    { roles: [1] },
    { noApprovalRequired: "false" },
    { chatId: "" },
  ])("rejects an invalid latest snapshot field: %j", (change) => {
    expect(
      getObservedApprovalRuleDraft(
        [
          ...observed(),
          call("new"),
          result(payload({ ...snapshot(), ...change }), "new"),
        ],
        chatId
      )
    ).toBeUndefined();
  });

  test("bounds the entire snapshot without truncating or dropping extra fields", () => {
    const draft = { ...snapshot(), nativeField: "" };
    draft.nativeField = "x".repeat(20_000 - JSON.stringify(draft).length);
    expect(getObservedApprovalRuleDraft(observed(draft), chatId)).toEqual(
      draft
    );
    draft.nativeField += "x";
    expect(
      getObservedApprovalRuleDraft(observed(draft), chatId)
    ).toBeUndefined();
  });
});
