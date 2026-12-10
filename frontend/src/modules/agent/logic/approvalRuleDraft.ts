import {
  create,
  fromJsonString,
  toJson,
  toJsonString,
} from "@bufbuild/protobuf";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError, createContextValues } from "@connectrpc/connect";
import { isEqual } from "lodash-es";
import { v4 as uuidv4 } from "uuid";
import {
  celServiceClientConnect,
  instanceServiceClientConnect,
  projectServiceClientConnect,
  roleServiceClientConnect,
  settingServiceClientConnect,
  subscriptionServiceClientConnect,
} from "@/api";
import { ignoredCodesContextKey, silentContextKey } from "@/api/context-key";
import {
  getApprovalFactorList,
  getApprovalOptionConfigMap,
} from "@/components/CustomApproval/utils";
import { buildCELExpr } from "@/modules/cel/logic/build";
import { resolveCELExpr, wrapAsGroup } from "@/modules/cel/logic/resolve";
import { canRenderAsSelector } from "@/modules/cel/logic/selector";
import { validateSimpleExpr } from "@/modules/cel/logic/validate";
import {
  type ConditionGroupExpr,
  ExprType,
  type Factor,
  type SimpleExpr,
} from "@/modules/cel/types";
import { useAppStore } from "@/stores/app";
import { hasFeature } from "@/types/plan";
import {
  type Expr,
  ExprSchema,
} from "@/types/proto-es/google/api/expr/v1alpha1/syntax_pb";
import { ExprSchema as ConditionSchema } from "@/types/proto-es/google/type/expr_pb";
import {
  BatchDeparseRequestSchema,
  BatchParseRequestSchema,
} from "@/types/proto-es/v1/cel_service_pb";
import { State } from "@/types/proto-es/v1/common_pb";
import { GetInstanceRequestSchema } from "@/types/proto-es/v1/instance_service_pb";
import {
  ApprovalFlowSchema,
  ApprovalTemplateSchema,
} from "@/types/proto-es/v1/issue_service_pb";
import { GetProjectRequestSchema } from "@/types/proto-es/v1/project_service_pb";
import { GetRoleRequestSchema } from "@/types/proto-es/v1/role_service_pb";
import {
  GetSettingRequestSchema,
  WorkspaceApprovalSetting_Rule_Source as RuleSource,
  type Setting,
  SettingSchema,
  UpdateSettingRequestSchema,
  WorkspaceApprovalSetting_RuleSchema,
  WorkspaceApprovalSettingSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import {
  GetSubscriptionRequestSchema,
  PlanFeature,
  type Subscription,
} from "@/types/proto-es/v1/subscription_service_pb";
import {
  CEL_ATTRIBUTE_RESOURCE_DB_ENGINE,
  CEL_ATTRIBUTE_RESOURCE_PROJECT_ID,
  CEL_ATTRIBUTE_RISK_LEVEL,
  CEL_ATTRIBUTE_STATEMENT_SQL_TYPE,
} from "@/utils/cel-attributes";
import { useAgentStore } from "../store/agent";
import {
  approvalRuleBaselineHash,
  isSavedApprovalRuleTarget,
  type SavedApprovalRuleTarget,
} from "./approvalPageContext";
import {
  type ApprovalRuleDraftEditorSnapshot,
  getApprovalRuleEditorSnapshot,
} from "./approvalRuleDraftTarget";
import { DraftHandoffBlockedError } from "./draftHandoffError";
import { getMaskingDraftCELShape } from "./maskingDraftCEL";

export class ApprovalRuleDraftBaselineChangedError extends DraftHandoffBlockedError {
  override name = "ApprovalRuleDraftBaselineChangedError";
}

export interface ApprovalRuleDraftContext {
  workspaceName: string;
  userName: string;
  chatId: string;
}

export interface ApprovalRuleDraft {
  source: RuleSource;
  title: string;
  description: string;
  condition: string;
  conditionExpr: ConditionGroupExpr;
  roles: string[];
  noApprovalRequired: boolean;
  baseline: string;
  ruleIndex?: number;
}

type Proposal = Omit<
  ApprovalRuleDraft,
  "conditionExpr" | "baseline" | "ruleIndex"
>;
interface DraftEntry {
  draft: ApprovalRuleDraft;
  context: ApprovalRuleDraftContext;
  source?: ApprovalRuleDraftEditorSnapshot;
  createdAt: number;
}
const SETTING_NAME = "settings/WORKSPACE_APPROVAL";
const MAX_AGE = 30 * 60 * 1000;
const MAX_DRAFTS = 100;
const MAX_IDENTITY_LOOKUPS = 50;
const rolePattern = /^roles\/[A-Za-z][A-Za-z0-9-]{0,62}$/;
const drafts = new Map<string, DraftEntry>();
const sources = [
  "SOURCE_UNSPECIFIED",
  "CHANGE_DATABASE",
  "CREATE_DATABASE",
  "REQUEST_ROLE",
  "REQUEST_ACCESS",
] as const;
const options = {
  contextValues: createContextValues()
    .set(silentContextKey, true)
    .set(ignoredCodesContextKey, [Code.Unauthenticated]),
};

function text(value: unknown, limit: number, allowEmpty = false): string {
  if (
    typeof value !== "string" ||
    (!allowEmpty && !value.trim()) ||
    value.length > limit ||
    value.includes("\0")
  )
    throw new Error("The approval rule draft fields are invalid or too long.");
  return value;
}

function parseProposal(raw: unknown): Proposal {
  if (!raw || typeof raw !== "object" || Array.isArray(raw))
    throw new Error("An approval rule draft is required.");
  const value = raw as Record<string, unknown>;
  if (
    Object.keys(value).some(
      (key) =>
        ![
          "source",
          "title",
          "description",
          "condition",
          "roles",
          "noApprovalRequired",
        ].includes(key)
    )
  )
    throw new Error("Unexpected approval rule draft fields.");
  if (
    typeof value.source !== "string" ||
    !sources.includes(value.source as (typeof sources)[number])
  )
    throw new Error("Select a supported approval rule source.");
  if (
    typeof value.noApprovalRequired !== "boolean" ||
    !Array.isArray(value.roles) ||
    (value.noApprovalRequired
      ? value.roles.length !== 0
      : value.roles.length < 1 || value.roles.length > 20) ||
    !value.roles.every(
      (role) => typeof role === "string" && rolePattern.test(role)
    )
  )
    throw new Error(
      "Provide an explicit no-approval choice or between 1 and 20 canonical reviewer roles."
    );
  return {
    source: RuleSource[value.source as (typeof sources)[number]],
    title: text(value.title, 200).trim(),
    description: text(
      value.description === undefined ? "" : value.description,
      1000,
      true
    ),
    condition: text(value.condition, 20_000).trim(),
    roles: [...value.roles] as string[],
    noApprovalRequired: value.noApprovalRequired,
  };
}

export function assertApprovalRuleDraftContext(
  context: ApprovalRuleDraftContext
): void {
  const state = useAppStore.getState();
  const agent = useAgentStore.getState();
  if (
    !/^workspaces\/[A-Za-z0-9_-]+$/.test(context.workspaceName) ||
    !text(context.chatId, 200) ||
    !text(context.userName, 500) ||
    state.currentUser?.name !== context.userName ||
    state.currentUser?.workspace !== context.workspaceName ||
    state.workspace?.name !== context.workspaceName ||
    state.workspaceResourceName() !== context.workspaceName ||
    state.serverInfo?.workspace !== context.workspaceName ||
    agent.workspaceName !== context.workspaceName ||
    agent.currentChatId !== context.chatId ||
    agent.getChat(context.chatId)?.workspaceName !== context.workspaceName
  )
    throw new DraftHandoffBlockedError(
      "The approval rule draft context is no longer current."
    );
}

function assertAccess(
  context: ApprovalRuleDraftContext,
  requireFeature = true
): void {
  assertApprovalRuleDraftContext(context);
  const state = useAppStore.getState();
  if (
    !state.hasWorkspacePermission("bb.settings.get") ||
    !state.hasWorkspacePermission("bb.settings.set")
  )
    throw new Error(
      "Approval configuration permission is unavailable. Required permissions: bb.settings.get, bb.settings.set."
    );
  if (
    requireFeature &&
    !state.hasInstanceFeature(PlanFeature.FEATURE_APPROVAL_WORKFLOW)
  )
    throw new Error(
      "The approval workflow feature is unavailable or unverified."
    );
}

async function checked<T>(
  context: ApprovalRuleDraftContext,
  run: () => Promise<T>
): Promise<T> {
  assertAccess(context);
  const result = await run();
  assertAccess(context);
  return result;
}

export function canonicalApprovalRuleDraftBaseline(setting: Setting): string {
  if (
    setting?.name !== SETTING_NAME ||
    setting.value?.value.case !== "workspaceApproval"
  )
    throw new Error(
      "The saved approval configuration setting could not be verified."
    );
  return toJsonString(
    WorkspaceApprovalSettingSchema,
    setting.value.value.value
  );
}

export function buildApprovalRuleDraftSetting(
  draft: ApprovalRuleDraft
): Setting {
  const approval = fromJsonString(
    WorkspaceApprovalSettingSchema,
    draft.baseline
  );
  const existing =
    draft.ruleIndex === undefined ? undefined : approval.rules[draft.ruleIndex];
  if (
    draft.ruleIndex !== undefined &&
    (!Number.isInteger(draft.ruleIndex) ||
      draft.ruleIndex < 0 ||
      !existing ||
      existing.source !== draft.source)
  )
    throw new DraftHandoffBlockedError(
      "The saved approval rule target changed."
    );
  const rule = existing ?? create(WorkspaceApprovalSetting_RuleSchema);
  rule.source = draft.source;
  rule.condition ??= create(ConditionSchema);
  rule.condition.expression = draft.condition;
  rule.template ??= create(ApprovalTemplateSchema);
  rule.template.title = draft.title;
  rule.template.description = draft.description;
  rule.template.flow ??= create(ApprovalFlowSchema);
  rule.template.flow.roles = [...draft.roles];
  if (draft.ruleIndex === undefined) approval.rules.push(rule);
  else approval.rules[draft.ruleIndex] = rule;
  return create(SettingSchema, {
    name: SETTING_NAME,
    value: { value: { case: "workspaceApproval", value: approval } },
  });
}

async function parseCondition(
  condition: string,
  context: ApprovalRuleDraftContext
): Promise<Expr> {
  const response = await checked(context, () =>
    celServiceClientConnect.batchParse(
      create(BatchParseRequestSchema, { expressions: [condition] }),
      options
    )
  );
  if (
    response.expressions.length !== 1 ||
    !response.expressions[0]?.exprKind.case
  )
    throw new Error("The approval rule condition could not be parsed.");
  return response.expressions[0];
}

export async function resolveSavedApprovalCondition(
  condition: string,
  expression: Expr,
  source: RuleSource
): Promise<ConditionGroupExpr> {
  const resolved = resolveCELExpr(expression);
  const raw = wrapAsGroup({ type: ExprType.RawString, content: condition });
  if (
    !canRenderAsSelector(resolved, getApprovalFactorList(source)) ||
    !validateSimpleExpr(resolved)
  )
    return raw;
  const built = await buildCELExpr(resolved);
  if (!built) return raw;
  try {
    if (
      isEqual(
        getMaskingDraftCELShape(expression, "rule"),
        getMaskingDraftCELShape(built, "rule")
      )
    )
      return wrapAsGroup(resolved);
  } catch {
    // Unsupported saved expressions remain in their original raw form.
  }
  return raw;
}

async function resolveCondition(
  proposal: Proposal,
  context: ApprovalRuleDraftContext,
  savedCondition?: string
): Promise<{
  condition: string;
  conditionExpr: ConditionGroupExpr;
  preserved?: true;
}> {
  const parsed = await parseCondition(proposal.condition, context);
  if (savedCondition !== undefined) {
    const original = await parseCondition(savedCondition, context);
    if (
      isEqual(approvalConditionShape(parsed), approvalConditionShape(original))
    ) {
      const conditionExpr = await resolveSavedApprovalCondition(
        savedCondition,
        original,
        proposal.source
      );
      assertAccess(context);
      return {
        condition: savedCondition,
        conditionExpr,
        preserved: true,
      };
    }
  }
  if (
    parsed.exprKind.case === "constExpr" &&
    parsed.exprKind.value.constantKind.case === "boolValue" &&
    parsed.exprKind.value.constantKind.value === true
  ) {
    return {
      condition: "true",
      conditionExpr: wrapAsGroup({ type: ExprType.RawString, content: "true" }),
    };
  }
  const resolved = resolveCELExpr(parsed);
  if (
    !canRenderAsSelector(resolved, getApprovalFactorList(proposal.source)) ||
    !validateSimpleExpr(resolved)
  )
    throw new Error(
      "The condition cannot be represented by the approval rule selector for this source."
    );
  validateClosedSetValues(resolved, proposal.source);
  assertAccess(context);
  const built = await buildCELExpr(resolved);
  assertAccess(context);
  if (
    !built ||
    !isEqual(
      getMaskingDraftCELShape(parsed, "rule"),
      getMaskingDraftCELShape(built, "rule")
    )
  )
    throw new Error(
      "The condition cannot be represented losslessly by the approval rule selector."
    );
  const response = await checked(context, () =>
    celServiceClientConnect.batchDeparse(
      create(BatchDeparseRequestSchema, { expressions: [built] }),
      options
    )
  );
  if (response.expressions.length !== 1 || !response.expressions[0])
    throw new Error("The approval rule condition could not be converted.");
  const condition = text(response.expressions[0], 20_000).trim();
  const roundtrip = await parseCondition(condition, context);
  if (
    !isEqual(
      getMaskingDraftCELShape(built, "rule"),
      getMaskingDraftCELShape(roundtrip, "rule")
    )
  )
    throw new Error("The approval rule condition changed during conversion.");
  return { condition, conditionExpr: wrapAsGroup(resolved) };
}

function approvalConditionShape(expression: Expr): unknown {
  // CEL expression and struct-entry IDs locate source text, not policy semantics.
  const normalize = (value: unknown): unknown => {
    if (Array.isArray(value)) return value.map(normalize);
    if (value && typeof value === "object")
      return Object.fromEntries(
        Object.entries(value)
          .filter(([key]) => key !== "id")
          .map(([key, item]) => [key, normalize(item)])
      );
    return value;
  };
  return normalize(toJson(ExprSchema, expression));
}

function literalIdentities(
  expr: SimpleExpr
): { factor: Factor; value: string }[] {
  if (expr.type === ExprType.ConditionGroup)
    return expr.args.flatMap(literalIdentities);
  if (
    expr.type !== ExprType.Condition ||
    !["_==_", "_!=_", "@in", "@not_in"].includes(expr.operator)
  )
    return [];
  return [expr.args[1]]
    .flat()
    .filter((value): value is string => typeof value === "string")
    .map((value) => ({ factor: expr.args[0], value }));
}

function validateClosedSetValues(expr: SimpleExpr, source: RuleSource): void {
  const closedFactors: Factor[] = [
    CEL_ATTRIBUTE_RISK_LEVEL,
    CEL_ATTRIBUTE_RESOURCE_DB_ENGINE,
    CEL_ATTRIBUTE_STATEMENT_SQL_TYPE,
  ];
  const literals = literalIdentities(expr).filter(({ factor }) =>
    closedFactors.includes(factor)
  );
  if (literals.length === 0) return;
  const options = getApprovalOptionConfigMap(source);
  for (const { factor, value } of literals) {
    if (!options.get(factor)?.options.some((option) => option.value === value))
      throw new Error(
        `The approval condition has an unsupported value for ${factor}. Choose a current selector value.`
      );
  }
}

function requiredProject(expr: SimpleExpr): string | undefined {
  if (expr.type === ExprType.ConditionGroup) {
    if (expr.operator !== "_&&_") return undefined;
    const projects = new Set(
      expr.args.map(requiredProject).filter((project) => project !== undefined)
    );
    return projects.size === 1 ? [...projects][0] : undefined;
  }
  if (
    expr.type !== ExprType.Condition ||
    expr.args[0] !== CEL_ATTRIBUTE_RESOURCE_PROJECT_ID
  )
    return undefined;
  if (expr.operator === "_==_" && typeof expr.args[1] === "string")
    return expr.args[1];
  if (
    expr.operator === "@in" &&
    Array.isArray(expr.args[1]) &&
    expr.args[1].length === 1 &&
    typeof expr.args[1][0] === "string"
  )
    return expr.args[1][0];
  return undefined;
}

async function verifyIdentities(
  proposal: Proposal,
  condition: ConditionGroupExpr | undefined,
  context: ApprovalRuleDraftContext
): Promise<void> {
  const roles = new Set(proposal.roles);
  const identities = condition ? literalIdentities(condition) : [];
  const projectIds = new Set<string>();
  const instanceIds = new Set<string>();
  const environmentIds = new Set<string>();
  for (const { factor, value } of identities)
    if (factor === "request.role") {
      if (!rolePattern.test(value))
        throw new Error("The requested role identity is invalid.");
      roles.add(value);
    }
  for (const { factor, value } of identities) {
    if (
      ![
        "resource.project_id",
        "resource.instance_id",
        "resource.environment_id",
      ].includes(factor)
    )
      continue;
    if (!/^(?!-$)[A-Za-z0-9_-]+$/.test(value))
      throw new Error("The approval rule resource identity is invalid.");
    if (factor === "resource.project_id") projectIds.add(value);
    if (factor === "resource.instance_id") instanceIds.add(value);
    if (factor === "resource.environment_id") environmentIds.add(value);
  }
  // Only a globally required positive Project constraint can qualify an instance name.
  const projectId = condition ? requiredProject(condition) : undefined;
  const lookupCount =
    roles.size + projectIds.size + instanceIds.size * (projectId ? 2 : 1);
  if (lookupCount > MAX_IDENTITY_LOOKUPS)
    throw new Error(
      `The approval condition requires more than ${MAX_IDENTITY_LOOKUPS} identity lookups. Narrow the predicate and prepare a new draft.`
    );
  for (const name of roles) {
    const role = await checked(context, () =>
      roleServiceClientConnect.getRole(
        create(GetRoleRequestSchema, { name }),
        options
      )
    );
    if (role?.name !== name)
      throw new Error("The reviewer role identity could not be verified.");
  }
  for (const value of projectIds) {
    const name = `projects/${value}`;
    const project = await checked(context, () =>
      projectServiceClientConnect.getProject(
        create(GetProjectRequestSchema, { name }),
        options
      )
    );
    if (project?.name !== name || project.state !== State.ACTIVE)
      throw new Error("The approval rule project is unavailable or inactive.");
  }
  for (const value of instanceIds) {
    const names = projectId
      ? [`projects/${projectId}/instances/${value}`, `instances/${value}`]
      : [`instances/${value}`];
    for (const [index, name] of names.entries()) {
      try {
        const instance = await checked(context, () =>
          instanceServiceClientConnect.getInstance(
            create(GetInstanceRequestSchema, { name }),
            options
          )
        );
        if (instance?.name !== name || instance.state !== State.ACTIVE)
          throw new Error(
            "The approval rule instance is unavailable or inactive."
          );
        break;
      } catch (error) {
        if (
          !(error instanceof ConnectError) ||
          error.code !== Code.NotFound ||
          index === names.length - 1
        )
          throw error;
      }
    }
  }
  if (environmentIds.size > 0) {
    const setting = await checked(context, () =>
      settingServiceClientConnect.getSetting(
        create(GetSettingRequestSchema, { name: "settings/ENVIRONMENT" }),
        options
      )
    );
    const environmentSetting = setting?.value?.value;
    if (
      setting?.name !== "settings/ENVIRONMENT" ||
      environmentSetting?.case !== "environment" ||
      ![...environmentIds].every((value) =>
        environmentSetting.value.environments.some(
          (environment) =>
            environment.id === value &&
            environment.name === `environments/${value}`
        )
      )
    )
      throw new Error(
        "The approval rule environment identity could not be verified."
      );
  }
}

export async function validateApprovalRuleDraft(
  raw: unknown,
  context: ApprovalRuleDraftContext,
  savedRule?: SavedApprovalRuleTarget
): Promise<ApprovalRuleDraft> {
  const proposal = parseProposal(raw);
  if (savedRule && !isSavedApprovalRuleTarget(savedRule))
    throw new DraftHandoffBlockedError(
      "The saved approval rule target is invalid."
    );
  assertAccess(context, false);
  let subscription: Subscription | undefined;
  try {
    subscription = await subscriptionServiceClientConnect.getSubscription(
      create(GetSubscriptionRequestSchema),
      options
    );
  } catch {
    subscription = undefined;
  }
  assertAccess(context, false);
  if (!subscription)
    throw new Error(
      "The approval workflow feature is unverified because its subscription could not be refreshed."
    );
  const expiresAt = subscription.expiresTime
    ? timestampDate(subscription.expiresTime).getTime()
    : undefined;
  if (
    !hasFeature(subscription.plan, PlanFeature.FEATURE_APPROVAL_WORKFLOW) ||
    (expiresAt !== undefined &&
      (!Number.isFinite(expiresAt) || expiresAt < Date.now()))
  )
    throw new Error(
      "The approval workflow feature is unavailable in the current subscription."
    );
  assertAccess(context);
  const setting = await checked(context, () =>
    settingServiceClientConnect.getSetting(
      create(GetSettingRequestSchema, { name: SETTING_NAME }),
      options
    )
  );
  const baseline = canonicalApprovalRuleDraftBaseline(setting);
  if (
    savedRule &&
    savedRule.baselineHash !== approvalRuleBaselineHash(baseline)
  )
    throw new ApprovalRuleDraftBaselineChangedError(
      "The saved approval configuration changed. Prepare a newly reviewed draft."
    );
  if (
    savedRule &&
    (setting.value?.value.case !== "workspaceApproval" ||
      setting.value.value.value.rules[savedRule.index]?.source !==
        proposal.source)
  )
    throw new DraftHandoffBlockedError(
      "The saved approval rule target changed."
    );
  const savedCondition =
    savedRule && setting.value?.value.case === "workspaceApproval"
      ? setting.value.value.value.rules[savedRule.index].condition?.expression
      : undefined;
  const { preserved, ...condition } = await resolveCondition(
    proposal,
    context,
    savedCondition
  );
  await verifyIdentities(
    proposal,
    preserved ? undefined : condition.conditionExpr,
    context
  );
  const draft: ApprovalRuleDraft = {
    ...proposal,
    ...condition,
    baseline,
    ...(savedRule ? { ruleIndex: savedRule.index } : {}),
  };
  const proposedSetting = buildApprovalRuleDraftSetting(draft);
  const validatedSetting = await checked(context, () =>
    settingServiceClientConnect.updateSetting(
      create(UpdateSettingRequestSchema, {
        setting: proposedSetting,
        validateOnly: true,
        allowMissing: true,
      }),
      options
    )
  );
  if (
    canonicalApprovalRuleDraftBaseline(validatedSetting) !==
    canonicalApprovalRuleDraftBaseline(proposedSetting)
  )
    throw new Error(
      "The approval configuration validation response could not be verified."
    );
  return structuredClone(draft);
}

function purgeExpiredDrafts(): void {
  for (const [key, entry] of drafts)
    if (Date.now() - entry.createdAt >= MAX_AGE) drafts.delete(key);
}

function getEntry(
  id: string,
  context: ApprovalRuleDraftContext
): DraftEntry | undefined {
  purgeExpiredDrafts();
  const entry = drafts.get(id);
  if (!entry || !isEqual(entry.context, context)) return undefined;
  try {
    assertApprovalRuleDraftContext(context);
  } catch {
    return undefined;
  }
  return entry;
}

function assertSource(
  source: ApprovalRuleDraftEditorSnapshot | undefined,
  current: ApprovalRuleDraftEditorSnapshot | undefined,
  proposal: Pick<ApprovalRuleDraft, "source">,
  context: ApprovalRuleDraftContext
): void {
  if (source && !current)
    throw new Error("The approval rule editor is unavailable.");
  if (
    !isEqual(source, current) ||
    (current &&
      ((current.mode !== "create" && current.mode !== "edit") ||
        (current.mode === "edit" &&
          !isSavedApprovalRuleTarget(current.savedRule)) ||
        (current.mode === "create" && current.savedRule !== undefined) ||
        current.source !== proposal.source ||
        (current.chatId && current.chatId !== context.chatId)))
  )
    throw new DraftHandoffBlockedError(
      "The approval rule editor changed or an unrelated form is open. Prepare a new draft."
    );
}

async function resolveProposal(
  raw: unknown,
  source: ApprovalRuleDraftEditorSnapshot | undefined,
  context: ApprovalRuleDraftContext
): Promise<Proposal> {
  if (source?.mode !== "edit") return parseProposal(raw);
  if (!raw || typeof raw !== "object" || Array.isArray(raw))
    throw new Error("An approval rule draft is required.");
  const patch = raw as Record<string, unknown>;
  const proposal = parseProposal({
    source: RuleSource[source.source],
    title: source.title,
    description: source.description,
    condition: "true",
    roles: [...source.roles],
    noApprovalRequired: source.noApprovalRequired,
    ...patch,
  });
  if (Object.hasOwn(patch, "condition")) return proposal;
  if (!source.conditionComplete || !validateSimpleExpr(source.condition))
    throw new Error(
      "The approval rule condition is incomplete. Provide a complete condition."
    );
  if (
    source.condition.args.length === 1 &&
    source.condition.args[0].type === ExprType.RawString
  )
    return {
      ...proposal,
      condition: text(source.condition.args[0].content, 20_000).trim(),
    };
  const built = await buildCELExpr(source.condition, async (expressions) => {
    const result = await checked(context, () =>
      celServiceClientConnect.batchParse(
        create(BatchParseRequestSchema, { expressions }),
        options
      )
    );
    if (
      result.expressions.length !== expressions.length ||
      result.expressions.some((expression) => !expression.exprKind.case)
    )
      throw new Error("The approval rule condition could not be parsed.");
    return result.expressions;
  });
  if (!built)
    throw new Error("The approval rule condition could not be converted.");
  const result = await checked(context, () =>
    celServiceClientConnect.batchDeparse(
      create(BatchDeparseRequestSchema, { expressions: [built] }),
      options
    )
  );
  if (result.expressions.length !== 1)
    throw new Error("The approval rule condition could not be converted.");
  const condition = text(result.expressions[0], 20_000).trim();
  const roundtrip = await parseCondition(condition, context);
  if (
    !isEqual(
      getMaskingDraftCELShape(built, "rule"),
      getMaskingDraftCELShape(roundtrip, "rule")
    )
  )
    throw new Error("The approval rule condition changed during conversion.");
  return { ...proposal, condition };
}

export async function prepareApprovalRuleDraft(
  raw: unknown,
  context: ApprovalRuleDraftContext,
  options?: {
    requireSourceMatch: true;
    source?: ApprovalRuleDraftEditorSnapshot;
  }
): Promise<{ draftId: string; draft: ApprovalRuleDraft }> {
  assertAccess(context, false);
  const source = await getApprovalRuleEditorSnapshot(context);
  assertAccess(context, false);
  assertSource(
    options?.requireSourceMatch ? options.source : source,
    source,
    { source: source?.source ?? RuleSource.SOURCE_UNSPECIFIED },
    context
  );
  const proposal = await resolveProposal(raw, source, context);
  assertSource(source, source, proposal, context);
  const draft = await validateApprovalRuleDraft(
    { ...proposal, source: RuleSource[proposal.source] },
    context,
    source?.savedRule
  );
  assertSource(
    source,
    await getApprovalRuleEditorSnapshot(context),
    draft,
    context
  );
  assertAccess(context);
  purgeExpiredDrafts();
  if (drafts.size >= MAX_DRAFTS) drafts.delete(drafts.keys().next().value!);
  const draftId = uuidv4();
  drafts.set(draftId, {
    draft,
    context: { ...context },
    source: source ? structuredClone(source) : undefined,
    createdAt: Date.now(),
  });
  return { draftId, draft: structuredClone(draft) };
}

export function getApprovalRuleDraft(
  id: string,
  context: ApprovalRuleDraftContext
): ApprovalRuleDraft | undefined {
  const draft = getEntry(id, context)?.draft;
  return draft ? structuredClone(draft) : undefined;
}

export function getApprovalRuleDraftSource(
  id: string,
  context: ApprovalRuleDraftContext
): ApprovalRuleDraftEditorSnapshot | undefined {
  const source = getEntry(id, context)?.source;
  return source ? structuredClone(source) : undefined;
}

export async function revalidateApprovalRuleDraft(
  id: string,
  context: ApprovalRuleDraftContext
): Promise<ApprovalRuleDraft> {
  const entry = getEntry(id, context);
  if (!entry)
    throw new DraftHandoffBlockedError(
      "The approval rule draft is unavailable or expired."
    );
  const source = await getApprovalRuleEditorSnapshot(context);
  assertSource(entry.source, source, entry.draft, context);
  const {
    conditionExpr: _,
    baseline: __,
    ruleIndex: ___,
    ...proposal
  } = entry.draft;
  const draft = await validateApprovalRuleDraft(
    { ...proposal, source: RuleSource[proposal.source] },
    context,
    entry.source?.savedRule
  );
  if (draft.baseline !== entry.draft.baseline)
    throw new ApprovalRuleDraftBaselineChangedError(
      "The saved approval configuration changed. Prepare a newly reviewed draft."
    );
  assertSource(
    entry.source,
    await getApprovalRuleEditorSnapshot(context),
    draft,
    context
  );
  assertAccess(context);
  if (getEntry(id, context) !== entry)
    throw new DraftHandoffBlockedError(
      "The approval rule draft is unavailable or expired."
    );
  entry.draft = draft;
  return structuredClone(draft);
}

export function consumeApprovalRuleDraft(
  id: string,
  context: ApprovalRuleDraftContext
): void {
  if (getEntry(id, context)) drafts.delete(id);
}
