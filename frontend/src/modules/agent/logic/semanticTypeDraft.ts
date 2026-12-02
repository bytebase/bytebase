import { isEqual } from "lodash-es";
import { v4 as uuidv4 } from "uuid";
import { useAppStore } from "@/stores/app";
import type { CatalogTagSetting } from "@/types/proto-es/v1/setting_service_pb";
import { readCatalogTagSetting } from "./catalogTagSetting";
import type { MaskingRuleDraftContext } from "./maskingRuleDraft";
import {
  getSemanticTypeDraftEditorSnapshot,
  type SemanticTypeDraftEditorSnapshot,
} from "./semanticTypeDraftTarget";
import { getMaskingSetup } from "./tools/maskingSetup";

// A new semantic type definition for settings/CATALOG_TAGS. It names a kind of
// data; masking rules pick the algorithm.
export interface SemanticTypeDraft {
  id: string;
  title: string;
  description: string;
}

interface DraftEntry {
  draft: SemanticTypeDraft;
  context: MaskingRuleDraftContext;
  createdAt: number;
  source?: SemanticTypeDraftEditorSnapshot;
}

const MAX_AGE = 30 * 60 * 1000;
const MAX_DRAFTS = 100;
const drafts = new Map<string, DraftEntry>();
const uuidPattern =
  /^[\da-f]{8}-[\da-f]{4}-4[\da-f]{3}-[89ab][\da-f]{3}-[\da-f]{12}$/i;

function record(value: unknown): Record<string, unknown> {
  if (!value || typeof value !== "object" || Array.isArray(value))
    throw new Error("A semantic type draft object is required.");
  return value as Record<string, unknown>;
}

function fields(value: Record<string, unknown>, allowed: string[]): void {
  if (Object.keys(value).some((key) => !allowed.includes(key)))
    throw new Error("Unexpected semantic type draft fields.");
}

function text(value: unknown, limit: number, allowEmpty = false): string {
  if (
    typeof value !== "string" ||
    (!allowEmpty && !value.trim()) ||
    value.length > limit ||
    value.includes("\0")
  )
    throw new Error("The semantic type draft text is invalid or too long.");
  return value;
}

function assertContext(context: MaskingRuleDraftContext): void {
  const state = useAppStore.getState();
  if (
    !/^workspaces\/[A-Za-z0-9_-]+$/.test(context.workspaceName) ||
    !context.chatId.trim() ||
    context.chatId.length > 200 ||
    context.chatId.includes("\0") ||
    !context.userName.trim() ||
    context.userName.length > 500 ||
    context.userName.includes("\0") ||
    state.currentUser?.name !== context.userName ||
    state.serverInfo?.workspace !== context.workspaceName
  )
    throw new Error("The semantic type draft context is no longer current.");
}

export async function validateSemanticTypeDraft(
  draft: SemanticTypeDraft,
  context: MaskingRuleDraftContext
): Promise<SemanticTypeDraft> {
  return (await validateSemanticTypeDraftForSave(draft, context)).draft;
}

export async function validateSemanticTypeDraftForSave(
  draft: SemanticTypeDraft,
  context: MaskingRuleDraftContext
): Promise<{ draft: SemanticTypeDraft; catalogTags: CatalogTagSetting }> {
  assertContext(context);
  if (!uuidPattern.test(draft.id))
    throw new Error("A new semantic type requires its own generated UUID.");
  text(draft.title, 200);
  text(draft.description, 2000, true);
  let subscriptionVerified = false;
  try {
    subscriptionVerified = Boolean(
      await useAppStore.getState().refreshSubscription()
    );
  } catch {
    subscriptionVerified = false;
  }
  assertContext(context);
  if (!subscriptionVerified)
    throw new Error(
      "The data classification feature is unverified because its subscription could not be refreshed."
    );
  const setup = await getMaskingSetup({ workspaceName: context.workspaceName });
  assertContext(context);
  if (setup.features.classification !== "available")
    throw new Error(
      "The data classification feature is unavailable or unverified."
    );
  const catalogTags = setup.steps.find((step) => step.id === "catalog-tags");
  for (const evidence of [catalogTags?.readAccess, catalogTags?.configure])
    if (evidence?.status !== "allowed")
      throw new Error(
        `Catalog tag permission check failed. Permission status: ${evidence?.status ?? "unknown"}. Required permissions: ${evidence?.requiredPermissions.join(", ") || "bb.settings.get, bb.settings.set"}.`
      );
  const setting = await readCatalogTagSetting();
  assertContext(context);
  if (setting.semanticTypes.some((existing) => existing.id === draft.id))
    throw new Error(
      "The semantic type ID already exists. Prepare a new draft."
    );
  return { draft: structuredClone(draft), catalogTags: setting };
}

function purgeExpiredDrafts(): void {
  for (const [key, entry] of drafts)
    if (Date.now() - entry.createdAt >= MAX_AGE) drafts.delete(key);
}

function getEntry(
  id: string,
  context: MaskingRuleDraftContext
): DraftEntry | undefined {
  purgeExpiredDrafts();
  const entry = drafts.get(id);
  if (!entry || !isEqual(entry.context, context)) return undefined;
  try {
    assertContext(context);
  } catch {
    return undefined;
  }
  return entry;
}

function assertSource(
  source: SemanticTypeDraftEditorSnapshot | undefined,
  current: SemanticTypeDraftEditorSnapshot | undefined
): void {
  if (!isEqual(source, current))
    throw new Error("The semantic type page changed. Prepare a new draft.");
  if (current?.busy)
    throw new Error("The semantic type page has unsaved changes or is busy.");
}

export async function prepareSemanticTypeDraft(
  raw: unknown,
  context: MaskingRuleDraftContext
): Promise<{ draftId: string; draft: SemanticTypeDraft }> {
  const value = record(raw);
  fields(value, ["title", "description"]);
  const title = text(value.title, 200).trim();
  const description = text(
    value.description === undefined ? "" : value.description,
    2000,
    true
  );
  assertContext(context);
  const source = await getSemanticTypeDraftEditorSnapshot(context);
  assertSource(source, source);
  const draft = await validateSemanticTypeDraft(
    { id: uuidv4(), title, description },
    context
  );
  assertSource(source, await getSemanticTypeDraftEditorSnapshot(context));
  assertContext(context);
  purgeExpiredDrafts();
  if (drafts.size >= MAX_DRAFTS) drafts.delete(drafts.keys().next().value!);
  const draftId = uuidv4();
  drafts.set(draftId, {
    draft,
    context: { ...context },
    createdAt: Date.now(),
    source: source ? structuredClone(source) : undefined,
  });
  return { draftId, draft: structuredClone(draft) };
}

export function getSemanticTypeDraft(
  id: string,
  context: MaskingRuleDraftContext
): SemanticTypeDraft | undefined {
  const draft = getEntry(id, context)?.draft;
  return draft ? structuredClone(draft) : undefined;
}

export function getSemanticTypeDraftSource(
  id: string,
  context: MaskingRuleDraftContext
): SemanticTypeDraftEditorSnapshot | undefined {
  const source = getEntry(id, context)?.source;
  return source ? structuredClone(source) : undefined;
}

export async function revalidateSemanticTypeDraft(
  id: string,
  context: MaskingRuleDraftContext
): Promise<SemanticTypeDraft> {
  const entry = getEntry(id, context);
  if (!entry)
    throw new Error("The semantic type draft is unavailable or expired.");
  assertSource(entry.source, await getSemanticTypeDraftEditorSnapshot(context));
  const draft = await validateSemanticTypeDraft(entry.draft, context);
  assertSource(entry.source, await getSemanticTypeDraftEditorSnapshot(context));
  if (getEntry(id, context) !== entry)
    throw new Error("The semantic type draft is unavailable or expired.");
  return draft;
}

export function consumeSemanticTypeDraft(
  id: string,
  context: MaskingRuleDraftContext
): void {
  if (getEntry(id, context)) drafts.delete(id);
}
