import { isEqual } from "lodash-es";
import { useAppStore } from "@/stores/app";
import type { WorkspaceApprovalSetting_Rule_Source as RuleSource } from "@/types/proto-es/v1/setting_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import { useAgentStore } from "../store/agent";
import {
  type ApprovalRuleEditorSnapshot,
  approvalRuleBaselineHash,
  isSavedApprovalRuleTarget,
} from "./approvalPageContext";
import type {
  ApprovalRuleDraft,
  ApprovalRuleDraftContext,
} from "./approvalRuleDraft";
import { DraftHandoffBlockedError } from "./draftHandoffError";

export interface ApprovalRuleDraftEditorSnapshot
  extends ApprovalRuleEditorSnapshot {
  sessionId: string;
  revision: string;
  chatId?: string;
}

interface ApprovalRuleDraftAction {
  draftId: string;
  messageId: string;
}

export interface ApprovalRuleDraftOrigin
  extends ApprovalRuleDraftContext,
    ApprovalRuleDraftAction {}

type TargetContext = Pick<
  ApprovalRuleDraftContext,
  "workspaceName" | "userName"
>;
interface Opener {
  context: TargetContext;
  source: RuleSource;
  open: (
    draft: ApprovalRuleDraft,
    origin: ApprovalRuleDraftOrigin
  ) => void | Promise<void>;
}
interface Editor {
  context: TargetContext;
  target: {
    getSnapshot: () =>
      | ApprovalRuleDraftEditorSnapshot
      | undefined
      | Promise<ApprovalRuleDraftEditorSnapshot | undefined>;
    apply: (
      draft: ApprovalRuleDraft,
      expected: ApprovalRuleDraftEditorSnapshot,
      origin: ApprovalRuleDraftOrigin
    ) => void | Promise<void>;
  };
}

const openers = new Map<RuleSource, Opener>();
let editor: Editor | undefined;
let busy = false;
// Keep the reservation through the render gap between opening a sheet and its registration.
let opening: Opener | undefined;

function matches(
  context: TargetContext,
  owner: { context: TargetContext }
): boolean {
  return (
    context.workspaceName === owner.context.workspaceName &&
    context.userName === owner.context.userName
  );
}

function assertContext(context: ApprovalRuleDraftContext): void {
  const state = useAppStore.getState();
  const agent = useAgentStore.getState();
  if (
    !/^workspaces\/[A-Za-z0-9_-]+$/.test(context.workspaceName) ||
    !context.chatId?.trim() ||
    state.serverInfo?.workspace !== context.workspaceName ||
    state.workspace?.name !== context.workspaceName ||
    state.workspaceResourceName() !== context.workspaceName ||
    state.currentUser?.workspace !== context.workspaceName ||
    state.currentUser?.name !== context.userName ||
    agent.workspaceName !== context.workspaceName ||
    agent.currentChatId !== context.chatId ||
    agent.getChat(context.chatId)?.workspaceName !== context.workspaceName
  ) {
    throw new DraftHandoffBlockedError(
      "The approval rule draft context is no longer current."
    );
  }
  if (
    !state.hasWorkspacePermission("bb.settings.get") ||
    !state.hasWorkspacePermission("bb.settings.set")
  ) {
    throw new Error("Approval configuration permission is unavailable.");
  }
  if (!state.hasInstanceFeature(PlanFeature.FEATURE_APPROVAL_WORKFLOW)) {
    throw new Error("The approval workflow feature is unavailable.");
  }
}

export function registerApprovalRuleDraftOpener(
  context: TargetContext,
  source: RuleSource,
  open: Opener["open"]
): () => void {
  const owner: Opener = { context: { ...context }, source, open };
  openers.set(source, owner);
  return () => {
    if (openers.get(source) === owner) openers.delete(source);
    if (opening === owner) opening = undefined;
  };
}

export function registerApprovalRuleDraftEditor(
  context: TargetContext,
  target: Editor["target"]
): () => void {
  const owner: Editor = { context: { ...context }, target };
  editor = owner;
  if (opening && matches(context, opening)) opening = undefined;
  return () => {
    if (editor === owner) editor = undefined;
  };
}

export function isApprovalRuleDraftTargetReady(
  context: TargetContext
): boolean {
  return [...openers.values()].some((owner) => matches(context, owner));
}

export async function getApprovalRuleEditorSnapshot(
  context: TargetContext
): Promise<ApprovalRuleDraftEditorSnapshot | undefined> {
  const owner = editor;
  if (!owner) {
    if (opening) throw new Error("The approval rule editor is busy opening.");
    return undefined;
  }
  if (!matches(context, owner))
    throw new Error("The approval rule editor is unavailable.");
  return readSnapshot(owner);
}

async function readSnapshot(
  owner: Editor
): Promise<ApprovalRuleDraftEditorSnapshot> {
  const snapshot = await owner.target.getSnapshot();
  if (editor !== owner)
    throw new DraftHandoffBlockedError("The approval rule editor changed.");
  if (
    !snapshot ||
    typeof snapshot.sessionId !== "string" ||
    !snapshot.sessionId ||
    snapshot.sessionId.length > 200 ||
    typeof snapshot.revision !== "string" ||
    !snapshot.revision ||
    JSON.stringify(snapshot).length > 20_000
  )
    throw new Error(
      "The approval rule editor snapshot is unavailable or too large."
    );
  return structuredClone(snapshot);
}

function matchesDraftTarget(
  snapshot: ApprovalRuleDraftEditorSnapshot,
  draft: ApprovalRuleDraft
): boolean {
  if (draft.ruleIndex === undefined)
    return snapshot.mode === "create" && snapshot.savedRule === undefined;
  return (
    snapshot.mode === "edit" &&
    isSavedApprovalRuleTarget(snapshot.savedRule) &&
    snapshot.savedRule.index === draft.ruleIndex &&
    snapshot.savedRule.baselineHash === approvalRuleBaselineHash(draft.baseline)
  );
}

export async function openApprovalRuleDraftInEditor(
  draft: ApprovalRuleDraft,
  context: ApprovalRuleDraftContext,
  action: ApprovalRuleDraftAction
): Promise<void> {
  assertContext(context);
  if (draft.ruleIndex !== undefined)
    throw new DraftHandoffBlockedError(
      "A saved approval rule refinement requires its original editor."
    );
  if (busy || opening) throw new Error("The approval rule editor is busy.");
  if (editor) throw new Error("An approval rule form is already open.");
  const owner = openers.get(draft.source);
  if (!owner || !matches(context, owner))
    throw new Error("The approval rule editor is not available.");
  busy = true;
  opening = owner;
  try {
    assertContext(context);
    await owner.open(structuredClone(draft), { ...context, ...action });
    assertContext(context);
    if (openers.get(draft.source) !== owner)
      throw new Error("The approval rule editor changed while opening.");
    const currentEditor = editor;
    if (currentEditor) {
      if (!matches(context, currentEditor))
        throw new Error("The approval rule editor changed while opening.");
      const current = await readSnapshot(currentEditor);
      assertContext(context);
      if (
        openers.get(draft.source) !== owner ||
        current.mode !== "create" ||
        current.source !== draft.source ||
        current.chatId !== context.chatId
      )
        throw new Error("The approval rule editor changed while opening.");
    }
  } catch (error) {
    if (opening === owner) opening = undefined;
    throw error;
  } finally {
    busy = false;
  }
}

export async function applyApprovalRuleDraftInEditor(
  draft: ApprovalRuleDraft,
  expected: ApprovalRuleDraftEditorSnapshot,
  context: ApprovalRuleDraftContext,
  action: ApprovalRuleDraftAction
): Promise<void> {
  assertContext(context);
  if (busy || opening) throw new Error("The approval rule editor is busy.");
  const owner = editor;
  if (!owner || !matches(context, owner))
    throw new Error("The approval rule editor is not available.");
  if (
    !matchesDraftTarget(expected, draft) ||
    expected.source !== draft.source ||
    (expected.chatId && expected.chatId !== context.chatId)
  )
    throw new DraftHandoffBlockedError(
      "The approval rule editor changed. Prepare a new draft."
    );
  busy = true;
  try {
    const current = await readSnapshot(owner);
    assertContext(context);
    if (
      editor !== owner ||
      !isEqual(current, expected) ||
      !matchesDraftTarget(current, draft) ||
      current.source !== draft.source ||
      (current.chatId && current.chatId !== context.chatId)
    )
      throw new DraftHandoffBlockedError(
        "The approval rule editor changed. Prepare a new draft."
      );
    await owner.target.apply(
      structuredClone(draft),
      structuredClone(expected),
      { ...context, ...action }
    );
    assertContext(context);
  } finally {
    busy = false;
  }
}
