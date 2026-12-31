import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { useUnsavedChangesGuard } from "@/hooks/useUnsavedChangesGuard";
vi.mock("@/hooks/useUnsavedChangesGuard",()=>({useUnsavedChangesGuard:vi.fn()}));
import { authInterceptor } from "@/api/middlewares/authInterceptorMiddleware";
import { getApprovalRuleEditorContext } from "@/modules/agent/logic/approvalPageContext";
import { APPROVAL_REVIEWER_PERMISSIONS } from "@/modules/agent/logic/approvalReviewerHelp";
import { type ApprovalRuleDraft, canonicalApprovalRuleDraftBaseline, consumeApprovalRuleDraft, prepareApprovalRuleDraft } from "@/modules/agent/logic/approvalRuleDraft";
import { getObservedApprovalRuleDraft } from "@/modules/agent/logic/approvalRuleDraftObservation";
import { applyApprovalRuleDraftInEditor, getApprovalRuleEditorSnapshot } from "@/modules/agent/logic/approvalRuleDraftTarget";
import { type ConditionGroupExpr, ExprType } from "@/modules/cel";
import { buildCELExpr as actualBuildCELExpr } from "@/modules/cel/logic/build";
import { ExprSchema } from "@/types/proto-es/google/api/expr/v1alpha1/syntax_pb";
import { CelService } from "@/types/proto-es/v1/cel_service_pb";
import { SettingSchema, WorkspaceApprovalSetting_Rule_Source as Source, WorkspaceApprovalSetting_RuleSchema } from "@/types/proto-es/v1/setting_service_pb";
import { PlanFeature, PlanType, SubscriptionSchema } from "@/types/proto-es/v1/subscription_service_pb";
import { RuleEditSheet } from "./RuleEditSheet";
import { ApprovalDraftSaveError } from "./approvalDraftSave";

const scope = {
  userName: "users/member@example.com",
  workspaceName: "workspaces/example",
};
const identity = vi.hoisted(() => ({
  userName: "users/member@example.com",
  workspaceName: "workspaces/example",
}));
const cel = vi.hoisted(() => ({ build: vi.fn(), parse: vi.fn(), deparse: vi.fn(), nativeParse: vi.fn(), legacyDeparse: vi.fn(), refresh: vi.fn(), factors: [] as import("@/modules/cel/types").Factor[] }));
const validation = vi.hoisted(() => ({ getSetting: vi.fn(), updateSetting: vi.fn(), getSubscription: vi.fn(), getRole: vi.fn() }));
const saved = vi.hoisted(() => ({ rules: [] as import("@/types").LocalApprovalRule[], setting: undefined as import("@/types/proto-es/v1/setting_service_pb").Setting | undefined }));
const help = vi.hoisted(() => ({ canStart: vi.fn(), start: vi.fn() }));
const reviewer = vi.hoisted(() => ({ start: vi.fn() }));
const availability = vi.hoisted(() => ({
  missingPermission: "",
  aiEnabled: true,
  aiConfigured: true,
  hasFeature: true,
  agentEmail: "member@example.com",
}));
vi.mock("@/modules/agent/logic/approvalRuleHelp", () => ({ canStartApprovalRuleHelp: help.canStart, startApprovalRuleHelp: help.start }));
vi.mock("@/modules/agent/logic/approvalReviewerHelp", async (original) => ({ ...await original<typeof import("@/modules/agent/logic/approvalReviewerHelp")>(), startApprovalReviewerHelp: reviewer.start }));
vi.mock("@/modules/cel", async (original) => ({ ...await original<typeof import("@/modules/cel")>(), buildCELExpr: cel.build }));
const appState = () => ({
  currentUser: { name: identity.userName, workspace: identity.workspaceName, email: "member@example.com" },
  serverInfo: { workspace: identity.workspaceName, aiEnabled: availability.aiEnabled },
  workspace: { name: identity.workspaceName },
  workspaceResourceName: () => identity.workspaceName,
  hasWorkspacePermission: (permission: string) => permission !== availability.missingPermission,
  hasFeature: () => availability.hasFeature,
  settingsByName: { "settings/AI": { value: { value: { case: "ai", value: { enabled: availability.aiConfigured } } } }, ...(saved.setting ? { "settings/WORKSPACE_APPROVAL": saved.setting } : {}) },
});
vi.mock("@/stores/app", () => ({
  useAppStore: Object.assign((select: (state: unknown) => unknown) => select(appState()), { getState: () => appState() }),
}));
vi.mock("@/modules/agent/store/agent", () => {
  const getState = () => ({ workspaceName: identity.workspaceName, userEmail: availability.agentEmail, currentChatId: "chat", getChat: () => ({ workspaceName: identity.workspaceName }) });
  return { useAgentStore: Object.assign((select: (state: unknown) => unknown) => select(getState()), { getState }) };
});
vi.mock("@/components/ExprEditor", () => ({ ExprEditor: ({ onUpdate }: any) => <button onClick={() => onUpdate({ type: "ConditionGroup", operator: "_&&_", args: [{ type: "RawString", content: "false" }] })}>Change condition</button> }));
vi.mock("@/modules/agent/logic/approvalRuleDraft", async (original) => ({ ...await original<typeof import("@/modules/agent/logic/approvalRuleDraft")>(), assertApprovalRuleDraftContext: vi.fn() }));
vi.mock("@/stores/workspaceApprovalSetting", () => ({ useWorkspaceApprovalSettingStore: { getState: () => ({ config: { rules: saved.rules } }) } }));
vi.mock("./approvalDraftSave", async (original) => ({ ...await original<typeof import("./approvalDraftSave")>() }));
vi.mock("@/api", () => ({ celServiceClientConnect: { batchParse: cel.parse, batchDeparse: cel.deparse }, settingServiceClientConnect: { getSetting: validation.getSetting, updateSetting: validation.updateSetting }, subscriptionServiceClientConnect: { getSubscription: validation.getSubscription }, roleServiceClientConnect: { getRole: validation.getRole } }));
vi.mock("@/api/refreshToken", () => ({ refreshTokens: cel.refresh }));
vi.mock("@/app/router", () => ({ router: { currentRoute: { value: { name: "workspace.custom-approval" } }, push: vi.fn() } }));
vi.mock("@/stores", () => ({ pushNotification: vi.fn() }));
vi.mock("@/components/RoleSelect", () => ({ RoleSelect: ({ onChange }: any) => <button onClick={() => onChange(["roles/projectOwner"])}>Change roles</button> }));
vi.mock("./utils", () => ({
  approvalSourceText: () => "Access request",
  approvalRuleTemplates: [],
  filterTemplatesBySource: () => [],
  getApprovalFactorList: () => cel.factors,
  getApprovalOptionConfigMap: () => new Map(),
  isApprovalFlowValid: (roles: string[], noApproval: boolean) => noApproval || (roles.length > 0 && roles.every((role) => role.trim() !== "")),
}));
vi.mock("@/utils", () => ({
  displayRoleTitle: (role: string) => role,
  batchConvertCELStringToParsedExpr: cel.nativeParse,
  batchConvertParsedExprToCELString: cel.legacyDeparse,
}));
afterEach(cleanup);
const parsedTrue = () => create(ExprSchema, { exprKind: { case: "constExpr", value: { constantKind: { case: "boolValue", value: true } } } });
const macroCondition = '  issue.labels.exists(x, x == "security")  ';
const parsedMacro = () => fromJson(ExprSchema, {
  comprehensionExpr: {
    iterVar: "x",
    iterRange: { selectExpr: { operand: { identExpr: { name: "issue" } }, field: "labels" } },
    accuVar: "__result__",
    accuInit: { constExpr: { boolValue: false } },
    loopCondition: { callExpr: { function: "@not_strictly_false", args: [{ callExpr: { function: "!_", args: [{ identExpr: { name: "__result__" } }] } }] } },
    loopStep: { callExpr: { function: "_||_", args: [{ identExpr: { name: "__result__" } }, { callExpr: { function: "_==_", args: [{ identExpr: { name: "x" } }, { constExpr: { stringValue: "security" } }] } }] } },
    result: { identExpr: { name: "__result__" } },
  },
});
beforeEach(() => {
  Object.assign(identity, scope);
  Object.assign(availability, { missingPermission: "", aiEnabled: true, aiConfigured: true, hasFeature: true, agentEmail: "member@example.com" });
  reviewer.start.mockReset().mockReturnValue(true);
  help.canStart.mockReset().mockReturnValue(true);
  help.start.mockReset().mockImplementation((options) => options.isCurrent() && options.bindChat(options.editor.chatId ?? "help-chat"));
  cel.build.mockReset().mockResolvedValue(parsedTrue());
  cel.parse.mockReset().mockResolvedValue({ expressions: [parsedTrue()] });
  cel.deparse.mockReset().mockResolvedValue({ expressions: ["true"] });
  cel.legacyDeparse.mockReset().mockResolvedValue(["true"]);
  cel.nativeParse.mockReset().mockResolvedValue([parsedTrue()]);
  cel.factors = [];
  saved.rules = [];
  saved.setting = undefined;
  validation.getSetting.mockReset().mockImplementation(async () => saved.setting);
  validation.updateSetting.mockReset().mockImplementation(async (request) => request.setting);
  validation.getSubscription.mockReset().mockResolvedValue(create(SubscriptionSchema, {
    plan: PlanType.ENTERPRISE,
    entitlements: { features: [PlanFeature.FEATURE_APPROVAL_WORKFLOW] },
  }));
  validation.getRole.mockReset().mockImplementation(async (request) => ({ name: request.name }));
  cel.refresh.mockReset().mockResolvedValue(undefined);
});

const draft = (): ApprovalRuleDraft => ({
  source: Source.REQUEST_ACCESS, title: "Agent review", description: "Owner review", condition: "true",
  conditionExpr: { type: ExprType.ConditionGroup, operator: "_&&_", args: [{ type: ExprType.RawString, content: "true" }] },
  roles: ["roles/workspaceAdmin"], noApprovalRequired: false, baseline: "before",
});
const origin = { ...scope, chatId: "chat", messageId: "message", draftId: "draft" };
const baseProps = () => ({ open: true, onOpenChange: vi.fn(), mode: "create" as const, source: Source.REQUEST_ACCESS, allowAdmin: true, hasFeature: true, onShowFeatureModal: vi.fn(), onSave: vi.fn() });
const changeRoles = () => fireEvent.click(screen.queryByRole("button", { name: "Change roles" }) ?? screen.getByRole("button", { name: "Add node" }));
const savedFixture = (condition = "true", ruleSource = Source.REQUEST_ACCESS) => {
  const rules = [Source.CHANGE_DATABASE, ruleSource, Source.REQUEST_ACCESS].map((source, index) => ({
    uid: `rule-${index}`, source, title: `Saved ${index}`, description: `Keep ${index}`, condition: index === 1 ? condition : "true", flow: create(ApprovalFlowSchema, { roles: ["roles/projectOwner"] }),
  }));
  saved.rules = rules;
  saved.setting = create(SettingSchema, { name: "settings/WORKSPACE_APPROVAL", value: { value: { case: "workspaceApproval", value: { rules: rules.map((rule) => ({ source: rule.source, condition: { expression: rule.condition }, template: { title: rule.title, description: rule.description, flow: rule.flow } })) } } } });
  cel.nativeParse.mockResolvedValue([parsedTrue()]);
  return rules[1];
};

test("offers the labeled Agent action only in the new-rule sheet header", () => {
  render(<RuleEditSheet {...baseProps()} />);
  const button = screen.getByRole("button", { name: "Draft with Agent" });
  expect(button.parentElement?.parentElement).toContainElement(screen.getByRole("heading", { name: "Custom Approval Rule" }));
  expect(button).toBeEnabled();
  expect(button.querySelector(".lucide-bot")).not.toBeNull();
  expect(help.start).not.toHaveBeenCalled();
});

test.each(["blank", "populated"])("vertically centers the %s form header controls", (state) => {
  render(<RuleEditSheet {...baseProps()} initialAgentDraft={state === "populated" ? { draft: draft(), origin } : undefined} />);
  const heading = screen.getByRole("heading", { name: "Custom Approval Rule" });
  const header = heading.parentElement?.parentElement;
  expect(header).toHaveClass("items-center");
  expect(header).not.toHaveClass("items-start");
});

test.each(["blank", "populated"])("uses a compact Agent action in the %s form header", (state) => {
  render(<RuleEditSheet {...baseProps()} initialAgentDraft={state === "populated" ? { draft: draft(), origin } : undefined} />);
  const button = screen.getByRole("button", { name: state === "populated" ? "Refine with Agent" : "Draft with Agent" });
  expect(button).toHaveClass("h-7", "text-xs");
  expect(button).not.toHaveClass("h-8");
});

test.each(["title", "description", "condition", "roles", "noApprovalRequired"])("offers refinement after a local %s edit", (field) => {
  render(<RuleEditSheet {...baseProps()} />);
  if (field === "title" || field === "description") fireEvent.change(screen.getByRole("textbox", { name: field === "title" ? /Title/ : "Description" }), { target: { value: "Local requirement" } });
  else if (field === "roles") changeRoles();
  else fireEvent.click(field === "noApprovalRequired" ? screen.getByRole("switch") : screen.getByRole("button", { name: "Change condition" }));
  expect(screen.getByRole("button", { name: "Refine with Agent" })).toBeEnabled();
});

test("does not advertise Agent editing for saved-rule editors", () => {
  render(<RuleEditSheet {...baseProps()} mode="edit" />);
  expect(screen.getByRole("button", { name: "Refine with Agent" })).toBeDisabled();
});

test("refines the captured saved rule without saving or changing unrelated fields", async () => {
  const rule = savedFixture();
  const props = baseProps();
  render(<RuleEditSheet {...props} mode="edit" rule={rule} />);
  const button = screen.getByRole("button", { name: "Refine with Agent" });
  await waitFor(() => expect(button).toBeEnabled());
  const before = (await getApprovalRuleEditorSnapshot(scope))!;
  expect(before).toMatchObject({ mode: "edit", title: rule.title, description: rule.description, savedRule: { index: 1, baselineHash: expect.stringMatching(/^[a-f0-9]{64}$/) } });
  fireEvent.click(button);
  expect(help.start.mock.calls[0][0].editor).toEqual(before);
  expect(help.start.mock.calls[0][0].prompt).toContain("improve");
  expect(screen.getByRole("textbox", { name: /Title/ })).toHaveValue(rule.title);
  expect(screen.getByRole("textbox", { name: "Description" })).toHaveValue(rule.description);
  expect(props.onSave).not.toHaveBeenCalled();
});

test("captures a saved form without exposing a large unrelated approval policy", async () => {
  const rule = savedFixture();
  const value = saved.setting!.value!.value;
  if (value.case !== "workspaceApproval") throw new Error("missing approval");
  for (let index = 0; index < 100; index++) {
    const sibling = { ...saved.rules[0], uid: `unrelated-${index}`, description: `Unrelated ${index}: ${"x".repeat(120)}` };
    saved.rules.push(sibling);
    value.value.rules.push(create(WorkspaceApprovalSetting_RuleSchema, { source: sibling.source, condition: { expression: sibling.condition }, template: { title: sibling.title, description: sibling.description, flow: sibling.flow } }));
  }
  expect(JSON.stringify(value.value).length).toBeGreaterThan(20_000);
  render(<RuleEditSheet {...baseProps()} mode="edit" rule={rule} />);
  await waitFor(() => expect(screen.getByRole("button", { name: "Refine with Agent" })).toBeEnabled());
  expect(await getApprovalRuleEditorContext(scope)).toMatchObject({ status: "available", title: rule.title });
  const current = (await getApprovalRuleEditorSnapshot(scope))!;
  expect(JSON.stringify(current).length).toBeLessThan(20_000);
  expect(JSON.stringify(current)).not.toContain("Unrelated 99:");
  const observed = getObservedApprovalRuleDraft([
    { role: "user", content: "Refine reviewers" },
    { role: "assistant", toolCalls: [{ id: "read", name: "get_approval_rule_draft", arguments: "{}" }] },
    { role: "tool", toolCallId: "read", content: JSON.stringify({ status: "unsaved", provenance: "local-unsaved", draft: current }) },
  ], "chat");
  expect(observed).toEqual(current);
});

test("applies saved-rule refinement to local fields and preserves its identity for explicit Save", async () => {
  const rule = savedFixture();
  const props = baseProps();
  render(<RuleEditSheet {...props} mode="edit" rule={rule} />);
  await waitFor(() => expect(screen.getByRole("button", { name: "Refine with Agent" })).toBeEnabled());
  const expected = (await getApprovalRuleEditorSnapshot(scope))!;
  const refined = { ...draft(), ruleIndex: 1, title: rule.title, description: rule.description, roles: ["roles/workspaceAdmin", "roles/projectOwner"], baseline: canonicalApprovalRuleDraftBaseline(saved.setting!) };
  await act(async () => applyApprovalRuleDraftInEditor(refined, expected, origin, origin));
  expect(screen.getByRole("textbox", { name: /Title/ })).toHaveValue(rule.title);
  expect(screen.getByRole("textbox", { name: "Description" })).toHaveValue(rule.description);
  expect((await getApprovalRuleEditorSnapshot(scope))?.roles).toEqual(refined.roles);
  expect(props.onSave).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "Update" }));
  await waitFor(() => expect(props.onSave).toHaveBeenCalledOnce());
  expect(props.onSave.mock.calls[0][0]).toMatchObject({ uid: rule.uid, title: rule.title, description: rule.description });
  expect(props.onSave.mock.calls[0][1]).toMatchObject({ draft: refined, origin });
});

test("does not retarget a captured saved form after the local config is reordered", async () => {
  const rule = savedFixture();
  render(<RuleEditSheet {...baseProps()} mode="edit" rule={rule} />);
  await waitFor(() => expect(screen.getByRole("button", { name: "Refine with Agent" })).toBeEnabled());
  const before = await getApprovalRuleEditorSnapshot(scope);
  saved.rules = [saved.rules[1], saved.rules[0], saved.rules[2]];
  expect(await getApprovalRuleEditorSnapshot(scope)).toEqual(before);
});

test("refuses an optimistic local order that does not match the saved policy", async () => {
  const rule = savedFixture();
  saved.rules = [saved.rules[1], saved.rules[0], saved.rules[2]];
  render(<RuleEditSheet {...baseProps()} mode="edit" rule={rule} />);
  await act(async () => {});
  expect(screen.getByRole("button", { name: "Refine with Agent" })).toBeDisabled();
  expect(help.start).not.toHaveBeenCalled();
});

test("waits for the saved condition conversion before allowing refinement", async () => {
  const rule = savedFixture();
  let finish!: (expressions: ReturnType<typeof parsedTrue>[]) => void;
  cel.nativeParse.mockReturnValue(new Promise((resolve) => { finish = resolve; }));
  render(<RuleEditSheet {...baseProps()} mode="edit" rule={rule} />);
  const button = screen.getByRole("button", { name: "Refine with Agent" });
  expect(button).toBeDisabled();
  fireEvent.click(button);
  expect(help.start).not.toHaveBeenCalled();
  await act(async () => finish([parsedTrue()]));
  expect(button).toBeEnabled();
});

test.each(["failed", "empty"])("keeps saved-rule refinement unavailable after an %s condition read until the user repairs it", async (result) => {
  const rule = savedFixture();
  if (result === "failed") cel.nativeParse.mockRejectedValue(new Error("unavailable"));
  else cel.nativeParse.mockResolvedValue([]);
  render(<RuleEditSheet {...baseProps()} mode="edit" rule={rule} />);
  await waitFor(() => expect(screen.getByRole("alert")).toBeInTheDocument());
  expect(screen.getByRole("button", { name: "Refine with Agent" })).toBeDisabled();
  expect(screen.getByRole("textbox", { name: /Title/ })).toHaveValue(rule.title);
  fireEvent.click(screen.getByRole("button", { name: "Change condition" }));
  expect(screen.getByRole("button", { name: "Refine with Agent" })).toBeEnabled();
  expect(screen.queryByRole("alert")).toBeNull();
});

test.each(["title", "description", "condition", "roles"])("a local saved-rule %s edit invalidates a reviewed refinement", async (field) => {
  const rule = savedFixture();
  render(<RuleEditSheet {...baseProps()} mode="edit" rule={rule} />);
  await waitFor(() => expect(screen.getByRole("button", { name: "Refine with Agent" })).toBeEnabled());
  const expected = (await getApprovalRuleEditorSnapshot(scope))!;
  if (field === "title" || field === "description") fireEvent.change(screen.getByRole("textbox", { name: field === "title" ? /Title/ : "Description" }), { target: { value: "Local edit" } });
  else if (field === "condition") fireEvent.click(screen.getByRole("button", { name: "Change condition" }));
  else changeRoles();
  const before = await getApprovalRuleEditorSnapshot(scope);
  await expect(applyApprovalRuleDraftInEditor({ ...draft(), ruleIndex: 1, baseline: canonicalApprovalRuleDraftBaseline(saved.setting!) }, expected, origin, origin)).rejects.toThrow();
  expect(await getApprovalRuleEditorSnapshot(scope)).toEqual(before);
});

test("a saved refinement cannot be applied after switching to a different rule", async () => {
  const rule = savedFixture();
  const props = baseProps();
  const view = render(<RuleEditSheet {...props} mode="edit" rule={rule} />);
  await waitFor(() => expect(screen.getByRole("button", { name: "Refine with Agent" })).toBeEnabled());
  const expected = (await getApprovalRuleEditorSnapshot(scope))!;
  view.rerender(<RuleEditSheet {...props} mode="edit" rule={saved.rules[2]} />);
  await waitFor(() => expect(screen.getByRole("textbox", { name: /Title/ })).toHaveValue("Saved 2"));
  await expect(applyApprovalRuleDraftInEditor({ ...draft(), ruleIndex: 1, baseline: canonicalApprovalRuleDraftBaseline(saved.setting!) }, expected, origin, origin)).rejects.toThrow();
  expect(screen.getByRole("textbox", { name: /Title/ })).toHaveValue("Saved 2");
  expect(props.onSave).not.toHaveBeenCalled();
});

test("saved-rule refinement preserves an explicit no-approval selection", async () => {
  const rule = savedFixture();
  const props = baseProps();
  render(<RuleEditSheet {...props} mode="edit" rule={rule} />);
  await waitFor(() => expect(screen.getByRole("button", { name: "Refine with Agent" })).toBeEnabled());
  fireEvent.click(screen.getByRole("switch"));
  const expected = (await getApprovalRuleEditorSnapshot(scope))!;
  expect(expected).toMatchObject({ noApprovalRequired: true, roles: [], savedRule: { index: 1 } });
  const refined = { ...draft(), ruleIndex: 1, baseline: canonicalApprovalRuleDraftBaseline(saved.setting!), roles: [], noApprovalRequired: true };
  await act(async () => applyApprovalRuleDraftInEditor(refined, expected, origin, origin));
  fireEvent.click(screen.getByRole("button", { name: "Update" }));
  await waitFor(() => expect(props.onSave).toHaveBeenCalledOnce());
  expect(props.onSave.mock.calls[0][0]).toMatchObject({ uid: rule.uid, flow: { roles: [] } });
  expect(props.onSave.mock.calls[0][1].noApprovalRequired).toBe(true);
});

test("explicit native Update can include further local edits after a saved-rule proposal is applied", async () => {
  const rule = savedFixture();
  const props = baseProps();
  render(<RuleEditSheet {...props} mode="edit" rule={rule} />);
  await waitFor(() => expect(screen.getByRole("button", { name: "Refine with Agent" })).toBeEnabled());
  const expected = (await getApprovalRuleEditorSnapshot(scope))!;
  await act(async () => applyApprovalRuleDraftInEditor({ ...draft(), ruleIndex: 1, baseline: canonicalApprovalRuleDraftBaseline(saved.setting!) }, expected, origin, origin));
  fireEvent.change(screen.getByRole("textbox", { name: "Description" }), { target: { value: "Further local edit" } });
  fireEvent.click(screen.getByRole("button", { name: "Update" }));
  await waitFor(() => expect(props.onSave).toHaveBeenCalledOnce());
  expect(props.onSave.mock.calls[0][0]).toMatchObject({ uid: rule.uid, description: "Further local edit" });
  expect(props.onSave.mock.calls[0][1].draft.ruleIndex).toBe(1);
});

test("a changed saved policy keeps the unsaved refinement and shows recovery guidance", async () => {
  const rule = savedFixture();
  const props = baseProps();
  props.onSave.mockRejectedValue(new ApprovalDraftSaveError("changed"));
  render(<RuleEditSheet {...props} mode="edit" rule={rule} />);
  await waitFor(() => expect(screen.getByRole("button", { name: "Refine with Agent" })).toBeEnabled());
  const expected = (await getApprovalRuleEditorSnapshot(scope))!;
  const refined = { ...draft(), ruleIndex: 1, baseline: canonicalApprovalRuleDraftBaseline(saved.setting!) };
  await act(async () => applyApprovalRuleDraftInEditor(refined, expected, origin, origin));
  fireEvent.change(screen.getByRole("textbox", { name: "Description" }), { target: { value: "Keep this unsaved refinement" } });
  fireEvent.click(screen.getByRole("button", { name: "Update" }));
  await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("changed"));
  expect(screen.getByRole("textbox", { name: "Description" })).toHaveValue("Keep this unsaved refinement");
  expect((await getApprovalRuleEditorSnapshot(scope))?.savedRule).toEqual(expected.savedRule);
  expect(props.onOpenChange).not.toHaveBeenCalled();
});

test.each(["bb.settings.get", "bb.settings.set"])("hides saved-rule refinement without %s", async (permission) => {
  const rule = savedFixture();
  availability.missingPermission = permission;
  render(<RuleEditSheet {...baseProps()} mode="edit" rule={rule} />);
  await act(async () => {});
  expect(screen.queryByRole("button", { name: "Refine with Agent" })).toBeNull();
});

test("hides saved-rule refinement when public AI availability is disabled", async () => {
  const rule = savedFixture();
  availability.aiEnabled = false;
  render(<RuleEditSheet {...baseProps()} mode="edit" rule={rule} />);
  await act(async () => {});
  expect(screen.queryByRole("button", { name: "Refine with Agent" })).toBeNull();
});

test("offers saved-rule refinement when public AI is enabled despite stale private settings", async () => {
  const rule = savedFixture();
  availability.aiConfigured = false;
  render(<RuleEditSheet {...baseProps()} mode="edit" rule={rule} />);
  await waitFor(() => expect(screen.getByRole("button", { name: "Refine with Agent" })).toBeEnabled());
});

test("an unbound native approval snapshot survives the tool-result JSON round trip", async () => {
  render(<RuleEditSheet {...baseProps()} />);
  const snapshot = await getApprovalRuleEditorSnapshot(scope);
  expect(snapshot).toBeDefined();
  expect(snapshot).not.toHaveProperty("chatId");
  expect(JSON.parse(JSON.stringify(snapshot))).toStrictEqual(snapshot);
});

test("starts a blank form with brief step-by-step guidance", () => {
  render(<RuleEditSheet {...baseProps()} />);
  fireEvent.click(screen.getByRole("button", { name: "Draft with Agent" }));
  expect(help.start.mock.calls[0][0].prompt).toBe(
    "Help me set up approval for Access request. Explain what this controls, then guide me one step at a time."
  );
});

test.each(["title", "description", "condition", "roles", "noApprovalRequired"])("uses refinement guidance for a current local %s edit", (field) => {
  render(<RuleEditSheet {...baseProps()} />);
  if (field === "title" || field === "description") fireEvent.change(screen.getByRole("textbox", { name: field === "title" ? /Title/ : "Description" }), { target: { value: "Local requirement" } });
  else if (field === "roles") changeRoles();
  else fireEvent.click(field === "noApprovalRequired" ? screen.getByRole("switch") : screen.getByRole("button", { name: "Change condition" }));
  fireEvent.click(screen.getByRole("button", { name: "Refine with Agent" }));
  expect(help.start.mock.calls[0][0].prompt).toBe(
    "Help me improve this unsaved approval rule for Access request. Use the current form and our conversation, and ask only about what is still unclear."
  );
});

test("starting Agent binds its chat without changing local fields or editor revision", async () => {
  const props = baseProps();
  render(<RuleEditSheet {...props} />);
  fireEvent.change(screen.getByRole("textbox", { name: /Title/ }), { target: { value: "Keep my local title" } });
  const before = (await getApprovalRuleEditorSnapshot(scope))!;
  fireEvent.click(screen.getByRole("button", { name: "Refine with Agent" }));
  const options = help.start.mock.calls[0][0];
  expect(options.context).toEqual(scope);
  expect(options.editor).toEqual(before);
  expect(options.prompt).toContain("Access request");
  expect(options.prompt).not.toContain("Keep my local title");
  expect(await getApprovalRuleEditorSnapshot(scope)).toEqual({ ...before, chatId: "help-chat" });
  expect(options.isCurrent()).toBe(true);
  expect(props.onSave).not.toHaveBeenCalled();
  expect(props.onOpenChange).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "Refine with Agent" }));
  expect(help.start.mock.calls[1][0].editor.chatId).toBe("help-chat");
});

test("refinement continues the applied draft's originating chat", async () => {
  const props = baseProps();
  render(<RuleEditSheet {...props} initialAgentDraft={{ draft: draft(), origin }} />);
  const before = await getApprovalRuleEditorSnapshot(scope);
  fireEvent.click(screen.getByRole("button", { name: "Refine with Agent" }));
  expect(help.start.mock.calls[0][0].editor.chatId).toBe(origin.chatId);
  expect(await getApprovalRuleEditorSnapshot(scope)).toEqual(before);
  expect(props.onSave).not.toHaveBeenCalled();
});

test("closing and reopening discards the previous help chat and callback", async () => {
  const props = baseProps();
  const view = render(<RuleEditSheet {...props} />);
  fireEvent.click(screen.getByRole("button", { name: "Draft with Agent" }));
  const options = help.start.mock.calls[0][0];
  view.rerender(<RuleEditSheet {...props} open={false} />);
  expect(options.isCurrent()).toBe(false);
  view.rerender(<RuleEditSheet {...props} />);
  expect(options.bindChat("old-chat")).toBe(false);
  expect((await getApprovalRuleEditorSnapshot(scope))?.chatId).toBeUndefined();
  fireEvent.click(screen.getByRole("button", { name: "Draft with Agent" }));
  expect(help.start.mock.calls[1][0].editor.chatId).toBeUndefined();
});

test("an unavailable help launch leaves the native draft open with actionable feedback", () => {
  help.start.mockReturnValue(false);
  const props = baseProps();
  render(<RuleEditSheet {...props} initialAgentDraft={{ draft: draft(), origin }} />);
  fireEvent.click(screen.getByRole("button", { name: "Refine with Agent" }));
  expect(screen.getByRole("alert")).toHaveTextContent("Agent help is unavailable for this draft");
  expect(screen.getByRole("textbox", { name: /Title/ })).toHaveValue("Agent review");
  expect(props.onOpenChange).not.toHaveBeenCalled();
  expect(props.onSave).not.toHaveBeenCalled();
});

test("busy help ownership disables the header action", () => {
  help.canStart.mockReturnValue(false);
  render(<RuleEditSheet {...baseProps()} />);
  const button = screen.getByRole("button", { name: "Draft with Agent" });
  expect(button).toBeDisabled();
  fireEvent.click(button);
  expect(help.start).not.toHaveBeenCalled();
});

test.each(["userName", "workspaceName"] as const)("%s changes disable help without rebinding local fields", (key) => {
  const props = baseProps();
  const view = render(<RuleEditSheet {...props} />);
  fireEvent.change(screen.getByRole("textbox", { name: /Title/ }), { target: { value: "Keep this local title" } });
  identity[key] = key === "userName" ? "users/other@example.com" : "workspaces/other";
  view.rerender(<RuleEditSheet {...props} />);
  const button = screen.getByRole("button", { name: "Refine with Agent" });
  expect(button).toBeDisabled();
  fireEvent.click(button);
  expect(help.start).not.toHaveBeenCalled();
  expect(screen.getByRole("textbox", { name: /Title/ })).toHaveValue("Keep this local title");
});

test("native saving disables the Agent entry until conversion finishes", async () => {
  let finish!: (value: ReturnType<typeof parsedTrue>) => void;
  cel.build.mockReturnValue(new Promise((resolve) => { finish = resolve; }));
  render(<RuleEditSheet {...baseProps()} initialAgentDraft={{ draft: draft(), origin }} />);
  fireEvent.click(screen.getByRole("button", { name: "Create" }));
  const button = screen.getByRole("button", { name: "Refine with Agent" });
  expect(button).toBeDisabled();
  fireEvent.click(button);
  expect(help.start).not.toHaveBeenCalled();
  await act(async () => finish(parsedTrue()));
});

test.each(["allowAdmin", "hasFeature"] as const)("%s loss removes the drafting entry", (key) => {
  render(<RuleEditSheet {...baseProps()} {...{ [key]: false }} />);
  expect(screen.queryByRole("button", { name: /(?:Draft|Refine) with Agent/ })).toBeNull();
});

test("marks the native action footer for Agent launcher collision detection", () => {
  render(<RuleEditSheet {...baseProps()} initialAgentDraft={{ draft: draft(), origin }} />);
  const create = screen.getByRole("button", { name: "Create" });
  const cancel = screen.getByRole("button", { name: "Cancel" });
  const footer = create.closest('[data-slot="sheet-footer"]');
  expect(footer).not.toBeNull();
  expect(footer).toContainElement(cancel);
});

test("opens an Agent draft as local fields without saving", async () => {
  const props = baseProps();
  render(<RuleEditSheet {...props} initialAgentDraft={{ draft: draft(), origin }} />);
  expect(screen.getByRole("textbox", { name: /Title/ })).toHaveValue("Agent review");
  expect(await getApprovalRuleEditorSnapshot(scope)).toMatchObject({ title: "Agent review", chatId: "chat" });
  expect(props.onSave).not.toHaveBeenCalled();
});

test("applies only to an exact new-rule revision and updates the snapshot before another apply", async () => {
  const props = baseProps();
  render(<RuleEditSheet {...props} />);
  const expected = (await getApprovalRuleEditorSnapshot(scope))!;
  expect(expected).toBeDefined();
  await act(async () => applyApprovalRuleDraftInEditor(draft(), expected, origin, origin));
  expect((await getApprovalRuleEditorSnapshot(scope))?.title).toBe("Agent review");
  await expect(applyApprovalRuleDraftInEditor(draft(), expected, origin, origin)).rejects.toBeDefined();
  expect(props.onSave).not.toHaveBeenCalled();
});

test("intervening native description edits invalidate an apply target", async () => {
  render(<RuleEditSheet {...baseProps()} />);
  const expected = (await getApprovalRuleEditorSnapshot(scope))!;
  expect(expected).toBeDefined();
  fireEvent.change(screen.getByRole("textbox", { name: "Description" }), { target: { value: "Local description" } });
  await expect(applyApprovalRuleDraftInEditor(draft(), expected, origin, origin)).rejects.toBeDefined();
  expect(screen.getByRole("textbox", { name: "Description" })).toHaveValue("Local description");
});

test.each(["title", "description", "condition", "roles", "noApprovalRequired"])("an intervening %s change invalidates an exact apply target", async (field) => {
  render(<RuleEditSheet {...baseProps()} initialAgentDraft={{ draft: draft(), origin }} />);
  const expected = (await getApprovalRuleEditorSnapshot(scope))!;
  if (field === "title" || field === "description") fireEvent.change(screen.getByRole("textbox", { name: field === "title" ? /Title/ : "Description" }), { target: { value: "Local edit" } });
  else if (field === "roles") changeRoles();
  else fireEvent.click(field === "noApprovalRequired" ? screen.getByRole("switch") : screen.getByRole("button", { name: "Change condition" }));
  const actual = await getApprovalRuleEditorSnapshot(scope);
  expect(actual?.revision).not.toBe(expected.revision);
  await expect(applyApprovalRuleDraftInEditor(draft(), expected, origin, origin)).rejects.toBeDefined();
  expect(await getApprovalRuleEditorSnapshot(scope)).toEqual(actual);
});

test("editing and restoring a field still invalidates an older review", async () => {
  render(<RuleEditSheet {...baseProps()} initialAgentDraft={{ draft: draft(), origin }} />);
  const expected = (await getApprovalRuleEditorSnapshot(scope))!;
  const title = screen.getByRole("textbox", { name: /Title/ });
  fireEvent.change(title, { target: { value: "Temporary local edit" } });
  fireEvent.change(title, { target: { value: "Agent review" } });
  await expect(applyApprovalRuleDraftInEditor(draft(), expected, origin, origin)).rejects.toBeDefined();
});

test("a closed and reopened form has a different session", async () => {
  const props = baseProps();
  const view = render(<RuleEditSheet {...props} />);
  const expected = (await getApprovalRuleEditorSnapshot(scope))!;
  view.rerender(<RuleEditSheet {...props} open={false} />);
  view.rerender(<RuleEditSheet {...props} />);
  expect((await getApprovalRuleEditorSnapshot(scope))?.sessionId).not.toBe(expected.sessionId);
  await expect(applyApprovalRuleDraftInEditor(draft(), expected, origin, origin)).rejects.toBeDefined();
});

test("saved editors reject Agent application", async () => {
  render(<RuleEditSheet {...baseProps()} mode="edit" />);
  const expected = (await getApprovalRuleEditorSnapshot(scope))!;
  expect(expected.mode).toBe("edit");
  await expect(applyApprovalRuleDraftInEditor(draft(), expected, origin, origin)).rejects.toBeDefined();
});

test("returning to the original actor does not revive an invalidated editor", async () => {
  const props = baseProps();
  const view = render(<RuleEditSheet {...props} />);
  identity.userName = "users/other@example.com";
  view.rerender(<RuleEditSheet {...props} />);
  Object.assign(identity, scope);
  view.rerender(<RuleEditSheet {...props} />);
  expect(await getApprovalRuleEditorSnapshot(scope)).toBeUndefined();
  view.rerender(<RuleEditSheet {...props} open={false} />);
  view.rerender(<RuleEditSheet {...props} />);
  expect(await getApprovalRuleEditorSnapshot(scope)).toBeDefined();
});

test.each(["allowAdmin", "hasFeature"] as const)("%s loss prevents local application", async (key) => {
  const props = baseProps();
  const view = render(<RuleEditSheet {...props} />);
  const expected = (await getApprovalRuleEditorSnapshot(scope))!;
  view.rerender(<RuleEditSheet {...props} {...{ [key]: false }} />);
  await expect(applyApprovalRuleDraftInEditor(draft(), expected, origin, origin)).rejects.toBeDefined();
  expect(screen.getByRole("textbox", { name: /Title/ })).toHaveValue("");
});

test("only explicit native Create submits an applied draft with its currentness guard", async () => {
  const props = baseProps();
  render(<RuleEditSheet {...props} initialAgentDraft={{ draft: draft(), origin }} />);
  expect(props.onSave).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "Create" }));
  await waitFor(() => expect(props.onSave).toHaveBeenCalledOnce());
  expect(props.onSave.mock.calls[0][1]).toMatchObject({ origin, draft: draft(), noApprovalRequired: false });
  expect(props.onSave.mock.calls[0][1].isCurrent()).toBe(true);
});

test("native no-approval edits are explicit in the guarded save payload", async () => {
  const props = baseProps();
  render(<RuleEditSheet {...props} initialAgentDraft={{ draft: draft(), origin }} />);
  fireEvent.click(screen.getByRole("switch"));
  fireEvent.click(screen.getByRole("button", { name: "Create" }));
  await waitFor(() => expect(props.onSave).toHaveBeenCalledOnce());
  expect(props.onSave.mock.calls[0][0].flow.roles).toEqual([]);
  expect(props.onSave.mock.calls[0][1].noApprovalRequired).toBe(true);
});

test("a rejected manual update shows the server detail inline and keeps the edited rule", async () => {
  const rule = savedFixture();
  const props = baseProps();
  props.onSave.mockRejectedValueOnce(new ConnectError("Reviewer role is unavailable", Code.FailedPrecondition));
  render(<RuleEditSheet {...props} mode="edit" rule={rule} />);
  const update = screen.getByRole("button", { name: "Update" });
  await waitFor(() => expect(update).toBeEnabled());
  const title = screen.getByRole("textbox", { name: /Title/ });
  fireEvent.change(title, { target: { value: "Edited approval rule" } });
  fireEvent.click(update);
  const alert = await screen.findByRole("alert");
  expect(alert).toHaveTextContent("Reviewer role is unavailable");
  expect(alert).toHaveClass("bg-error/10");
  expect(title).toHaveValue("Edited approval rule");
  expect(props.onOpenChange).not.toHaveBeenCalled();
  fireEvent.change(title, { target: { value: "Fixed rule" } });
  expect(screen.queryByRole("alert")).toBeNull();
});

test.each([
  [new ConnectError("Invalid condition", Code.InvalidArgument), "invalid"],
  [new ConnectError("Invalid reviewer", Code.FailedPrecondition), "invalid"],
  [new ConnectError("Access denied", Code.PermissionDenied), "denied"],
  [new ApprovalDraftSaveError("uncertain"), "uncertain"],
] as const)("editing a condition during Update handles a late %s response", async (error, outcome) => {
  const props = { ...baseProps(), mode: "edit" as const, rule: savedFixture() };
  const pending = Promise.withResolvers<void>();
  props.onSave.mockReturnValueOnce(pending.promise);
  render(<RuleEditSheet {...props} />);
  const update = screen.getByRole("button", { name: "Update" });
  await waitFor(() => expect(update).toBeEnabled());
  fireEvent.click(update);
  await waitFor(() => expect(props.onSave).toHaveBeenCalledOnce());
  fireEvent.click(screen.getByRole("button", { name: "Change condition" }));
  await act(async () => {
    pending.reject(error);
  });
  expect(props.onOpenChange).not.toHaveBeenCalled();
  if (outcome === "uncertain") {
    expect(screen.getByRole("alert")).toHaveClass("bg-warning/10");
  } else if (outcome === "denied") {
    expect(screen.getByRole("alert")).toHaveTextContent("Access denied");
  } else {
    expect(screen.queryByRole("alert")).toBeNull();
    fireEvent.click(update);
    await waitFor(() => expect(props.onSave).toHaveBeenCalledTimes(2));
    expect(props.onSave.mock.calls[1][0].condition).toBe("false");
  }
});

test.each(["userName", "workspaceName"] as const)("changing %s and returning before Update requires reopening without converting the rule", async (key) => {
  const props = { ...baseProps(), mode: "edit" as const, rule: savedFixture() };
  const view = render(<RuleEditSheet {...props} />);
  const update = screen.getByRole("button", { name: "Update" });
  await waitFor(() => expect(update).toBeEnabled());
  identity[key] = key === "userName" ? "users/other@example.com" : "workspaces/other";
  view.rerender(<RuleEditSheet {...props} />);
  Object.assign(identity, scope);
  view.rerender(<RuleEditSheet {...props} />);
  fireEvent.click(update);
  expect(await screen.findByRole("alert")).toHaveTextContent("Reopen the editor");
  expect(cel.build).not.toHaveBeenCalled();
  expect(cel.legacyDeparse).not.toHaveBeenCalled();
  expect(props.onSave).not.toHaveBeenCalled();
});

test.each(["userName", "workspaceName"] as const)("changing %s during Update hides the previous owner's server error", async (key) => {
  const props = { ...baseProps(), mode: "edit" as const, rule: savedFixture() };
  let rejectSave!: (error: Error) => void;
  props.onSave.mockReturnValueOnce(new Promise((_, reject) => { rejectSave = reject; }));
  const view = render(<RuleEditSheet {...props} />);
  const update = screen.getByRole("button", { name: "Update" });
  await waitFor(() => expect(update).toBeEnabled());
  fireEvent.click(update);
  await waitFor(() => expect(props.onSave).toHaveBeenCalledOnce());
  identity[key] = key === "userName" ? "users/other@example.com" : "workspaces/other";
  view.rerender(<RuleEditSheet {...props} />);
  await act(async () => {
    rejectSave(new ConnectError("Old approval rule detail", Code.FailedPrecondition));
  });
  const alert = screen.getByRole("alert");
  expect(alert).toHaveTextContent("Reopen the editor");
  expect(alert).not.toHaveTextContent("Old approval rule detail");
  expect(alert).toHaveClass("bg-warning/10");
});

test("an owner change replaces a visible save error and scrolls the warning into view", async () => {
  const props = { ...baseProps(), mode: "edit" as const, rule: savedFixture() };
  props.onSave.mockRejectedValueOnce(new ConnectError("Old approval rule detail", Code.FailedPrecondition));
  const view = render(<RuleEditSheet {...props} />);
  const update = screen.getByRole("button", { name: "Update" });
  await waitFor(() => expect(update).toBeEnabled());
  fireEvent.click(update);
  const alert = await screen.findByRole("alert");
  expect(alert).toHaveTextContent("Old approval rule detail");
  const reveal = vi.fn();
  alert.scrollIntoView = reveal;
  identity.workspaceName = "workspaces/other";
  view.rerender(<RuleEditSheet {...props} />);
  expect(screen.getByRole("alert")).toHaveTextContent("Reopen the editor");
  expect(screen.queryByText("Old approval rule detail")).toBeNull();
  expect(reveal).toHaveBeenCalledWith({ block: "nearest" });
});

test("a rejected manual save does not report an error in a reopened rule editor", async () => {
  const rule = savedFixture();
  const props = baseProps();
  let rejectSave!: (error: Error) => void;
  props.onSave.mockReturnValueOnce(new Promise((_, reject) => { rejectSave = reject; }));
  const editor = (open: boolean) => <RuleEditSheet {...props} open={open} mode="edit" rule={rule} />;
  const {rerender}=render(editor(true));
  const update = screen.getByRole("button", { name: "Update" });
  await waitFor(() => expect(update).toBeEnabled());
  fireEvent.click(update);
  await waitFor(() => expect(props.onSave).toHaveBeenCalledOnce());
  expect(screen.getByRole("button", { name: "Cancel" })).toBeDisabled();
  rerender(editor(false));
  rerender(editor(true));
  const title = await screen.findByRole("textbox", { name: /Title/ });
  fireEvent.change(title, { target: { value: "New edit" } });
  await act(async () => {
    rejectSave(new ConnectError("First save failed", Code.FailedPrecondition));
  });
  expect(screen.queryByRole("alert")).toBeNull();
  expect(title).toHaveValue("New edit");
  expect(screen.getByRole("button", { name: "Update" })).toBeEnabled();
});

test.each(["changed", "uncertain"] as const)("a %s save outcome preserves native review fields", async (reason) => {
  const props = baseProps();
  props.onSave.mockRejectedValue(new ApprovalDraftSaveError(reason));
  render(<RuleEditSheet {...props} initialAgentDraft={{ draft: draft(), origin }} />);
  fireEvent.change(screen.getByRole("textbox", { name: "Description" }), { target: { value: "Keep this local review" } });
  fireEvent.click(screen.getByRole("button", { name: "Create" }));
  await waitFor(() => expect(screen.getByRole("alert")).toBeInTheDocument());
  const alert = screen.getByRole("alert");
  expect(alert.parentElement).toHaveClass("gap-4");
  expect(alert).toHaveClass(reason === "uncertain" ? "bg-warning/10" : "bg-error/10");
  expect(alert).toHaveClass("text-main");
  expect(alert.querySelector(reason === "uncertain" ? ".lucide-triangle-alert" : ".lucide-circle-alert")).not.toBeNull();
  expect(screen.getByRole("textbox", { name: "Description" })).toHaveValue("Keep this local review");
  expect(props.onOpenChange).not.toHaveBeenCalled();
});

test("a confirmed save failure does not inherit an earlier unverified outcome's warning style", async () => {
  const props = baseProps();
  props.onSave
    .mockRejectedValueOnce(new ApprovalDraftSaveError("uncertain"))
    .mockRejectedValueOnce(new Error("Save failed"));
  render(<RuleEditSheet {...props} initialAgentDraft={{ draft: draft(), origin }} />);

  fireEvent.click(screen.getByRole("button", { name: "Create" }));
  await waitFor(() => expect(screen.getByRole("alert")).toHaveClass("bg-warning/10"));
  fireEvent.click(screen.getByRole("button", { name: "Create" }));
  await waitFor(() => expect(screen.getByRole("alert")).toHaveClass("bg-error/10", "text-main"));
  expect(screen.getByRole("alert")).not.toHaveClass("bg-warning/10");
  expect(props.onSave).toHaveBeenCalledTimes(2);
});

test.each(["Refine with Agent", "Who can review?"])("a failed %s launch does not inherit an unverified save's warning style", async (action) => {
  const props = baseProps();
  props.onSave.mockRejectedValue(new ApprovalDraftSaveError("uncertain"));
  help.start.mockReturnValue(false);
  reviewer.start.mockReturnValue(false);
  render(<RuleEditSheet {...props} initialAgentDraft={{ draft: draft(), origin }} />);

  fireEvent.click(screen.getByRole("button", { name: "Create" }));
  await waitFor(() => expect(screen.getByRole("alert")).toHaveClass("bg-warning/10"));
  fireEvent.click(screen.getByRole("button", { name: action }));
  expect(screen.getByRole("alert")).toHaveClass("bg-error/10", "text-main");
  expect(screen.getByRole("alert")).not.toHaveClass("bg-warning/10");
  expect(props.onSave).toHaveBeenCalledOnce();
});

test("editing the draft clears unverified-save feedback", async () => {
  const props = baseProps();
  props.onSave.mockRejectedValue(new ApprovalDraftSaveError("uncertain"));
  render(<RuleEditSheet {...props} initialAgentDraft={{ draft: draft(), origin }} />);

  fireEvent.click(screen.getByRole("button", { name: "Create" }));
  await waitFor(() => expect(screen.getByRole("alert")).toHaveClass("bg-warning/10"));
  fireEvent.change(screen.getByRole("textbox", { name: "Description" }), { target: { value: "Updated review" } });
  expect(screen.queryByRole("alert")).toBeNull();
});

test("native field edits during conversion prevent submitting stale fields", async () => {
  let finish!: (value: ReturnType<typeof parsedTrue>) => void;
  cel.build.mockReturnValue(new Promise((resolve) => { finish = resolve; }));
  const props = baseProps();
  render(<RuleEditSheet {...props} initialAgentDraft={{ draft: draft(), origin }} />);
  fireEvent.click(screen.getByRole("button", { name: "Create" }));
  fireEvent.change(screen.getByRole("textbox", { name: "Description" }), { target: { value: "New local requirement" } });
  await act(async () => finish(parsedTrue()));
  expect(props.onSave).not.toHaveBeenCalled();
  expect(screen.getByRole("textbox", { name: "Description" })).toHaveValue("New local requirement");
});

test("leaving the native owner during conversion prevents submitting its draft", async () => {
  let finish!: (value: ReturnType<typeof parsedTrue>) => void;
  cel.build.mockReturnValue(new Promise((resolve) => { finish = resolve; }));
  const props = baseProps();
  const view = render(<RuleEditSheet {...props} initialAgentDraft={{ draft: draft(), origin }} />);
  fireEvent.click(screen.getByRole("button", { name: "Create" }));
  view.unmount();
  await act(async () => finish(parsedTrue()));
  expect(props.onSave).not.toHaveBeenCalled();
});

test("a second native Create cannot submit while conversion is pending", async () => {
  let finish!: (value: ReturnType<typeof parsedTrue>) => void;
  cel.build.mockReturnValue(new Promise((resolve) => { finish = resolve; }));
  const props = baseProps();
  render(<RuleEditSheet {...props} initialAgentDraft={{ draft: draft(), origin }} />);
  fireEvent.click(screen.getByRole("button", { name: "Create" }));
  fireEvent.click(screen.getByRole("button", { name: "Saving..." }));
  await act(async () => finish(parsedTrue()));
  expect(cel.build).toHaveBeenCalledOnce();
  expect(props.onSave).toHaveBeenCalledOnce();
});

test.each(["parse", "deparse"])("the actual auth interceptor cannot replay Agent native %s after the owner changes", async (stage) => {
  const dispatch = vi.fn(async () => {
    identity.userName = "users/other@example.com";
    return new Response(JSON.stringify({ code: "unauthenticated", message: "Session expired" }), { status: 401, headers: { "content-type": "application/json" } });
  });
  const client = createClient(CelService, createConnectTransport({ baseUrl: "http://localhost", useBinaryFormat: false, interceptors: [authInterceptor], fetch: dispatch }));
  if (stage === "parse") {
    cel.build.mockImplementation(actualBuildCELExpr);
    cel.parse.mockImplementation((request, options) => client.batchParse(request, options));
  } else {
    cel.deparse.mockImplementation((request, options) => client.batchDeparse(request, options));
    cel.legacyDeparse.mockImplementation(async (expressions) => (await client.batchDeparse({ expressions })).expressions);
  }
  const props = baseProps();
  render(<RuleEditSheet {...props} initialAgentDraft={{ draft: draft(), origin }} />);
  fireEvent.click(screen.getByRole("button", { name: "Create" }));
  await waitFor(() => expect(screen.getByRole("alert")).toBeInTheDocument());
  expect(dispatch).toHaveBeenCalledOnce();
  expect(cel.refresh).not.toHaveBeenCalled();
  expect(props.onSave).not.toHaveBeenCalled();
});

test.each(["owner", "local-edit"])("%s changes between native build and deparse prevent the next RPC", async (change) => {
  let finish!: (value: ReturnType<typeof parsedTrue>) => void;
  cel.build.mockReturnValue(new Promise((resolve) => { finish = resolve; }));
  const props = baseProps();
  render(<RuleEditSheet {...props} initialAgentDraft={{ draft: draft(), origin }} />);
  fireEvent.click(screen.getByRole("button", { name: "Create" }));
  if (change === "owner") identity.userName = "users/other@example.com";
  else fireEvent.change(screen.getByRole("textbox", { name: "Description" }), { target: { value: "Changed during conversion" } });
  await act(async () => finish(parsedTrue()));
  expect(cel.deparse).not.toHaveBeenCalled();
  expect(cel.legacyDeparse).not.toHaveBeenCalled();
  expect(props.onSave).not.toHaveBeenCalled();
});

test("ordinary manual Create retains the default CEL conversion path", async () => {
  const props = baseProps();
  render(<RuleEditSheet {...props} />);
  fireEvent.change(screen.getByRole("textbox", { name: /Title/ }), { target: { value: "Manual rule" } });
  fireEvent.click(screen.getByRole("button", { name: "Change condition" }));
  changeRoles();
  fireEvent.click(screen.getByRole("button", { name: "Create" }));
  await waitFor(() => expect(props.onSave).toHaveBeenCalledOnce());
  expect(cel.legacyDeparse).toHaveBeenCalledOnce();
  expect(cel.deparse).not.toHaveBeenCalled();
});

test.each(["title", "reviewers"])("native Update preserves a saved raw macro after a %s-only edit without deparsing", async (field) => {
  const rule = savedFixture(macroCondition, Source.CHANGE_DATABASE);
  cel.build.mockImplementation(actualBuildCELExpr);
  cel.nativeParse.mockResolvedValue([parsedMacro()]);
  cel.parse.mockResolvedValue({ expressions: [parsedMacro()] });
  cel.deparse.mockRejectedValue(new Error("Macros cannot be deparsed"));
  cel.legacyDeparse.mockResolvedValue([""]);
  const props = baseProps();
  render(<RuleEditSheet {...props} mode="edit" source={rule.source} rule={rule} />);
  await waitFor(() => expect(screen.getByRole("button", { name: "Refine with Agent" })).toBeEnabled());
  const condition = (await getApprovalRuleEditorSnapshot(scope))!.condition;
  expect(condition).toEqual({ type: ExprType.ConditionGroup, operator: "_&&_", args: [{ type: ExprType.RawString, content: macroCondition }] });
  if (field === "title") fireEvent.change(screen.getByRole("textbox", { name: /Title/ }), { target: { value: "Renamed review" } });
  else fireEvent.click(screen.getByRole("button", { name: "Add node" }));
  const current = (await getApprovalRuleEditorSnapshot(scope))!;
  if (field === "reviewers") expect(current.roles).not.toEqual(rule.flow.roles);
  fireEvent.click(screen.getByRole("button", { name: "Update" }));
  await waitFor(() => expect(props.onSave).toHaveBeenCalledOnce());
  expect(props.onSave.mock.calls[0][0]).toMatchObject({ uid: rule.uid, condition: macroCondition, conditionExpr: condition, title: field === "title" ? "Renamed review" : rule.title, flow: { roles: current.roles } });
  expect(props.onSave.mock.calls[0][1]).toBeUndefined();
  expect(cel.parse).toHaveBeenCalledWith(expect.objectContaining({ expressions: [macroCondition] }), expect.anything());
  expect(cel.deparse).not.toHaveBeenCalled();
  expect(cel.legacyDeparse).not.toHaveBeenCalled();
});

test("native Update preserves an Agent-applied raw macro and its save ownership without deparsing", async () => {
  const rule = savedFixture(macroCondition, Source.CHANGE_DATABASE);
  cel.build.mockImplementation(actualBuildCELExpr);
  cel.nativeParse.mockResolvedValue([parsedMacro()]);
  cel.parse.mockResolvedValue({ expressions: [parsedMacro()] });
  cel.deparse.mockRejectedValue(new Error("Macros cannot be deparsed"));
  cel.legacyDeparse.mockResolvedValue([""]);
  const props = baseProps();
  render(<RuleEditSheet {...props} mode="edit" source={rule.source} rule={rule} />);
  await waitFor(() => expect(screen.getByRole("button", { name: "Refine with Agent" })).toBeEnabled());
  const expected = (await getApprovalRuleEditorSnapshot(scope))!;
  const refined = { ...draft(), source: rule.source, ruleIndex: 1, condition: macroCondition, conditionExpr: expected.condition, baseline: canonicalApprovalRuleDraftBaseline(saved.setting!) };
  await act(async () => applyApprovalRuleDraftInEditor(refined, expected, origin, origin));
  fireEvent.click(screen.getByRole("button", { name: "Update" }));
  await waitFor(() => expect(props.onSave).toHaveBeenCalledOnce());
  expect(props.onSave.mock.calls[0][0]).toMatchObject({ uid: rule.uid, condition: macroCondition, conditionExpr: expected.condition, flow: { roles: refined.roles } });
  const agentSave = props.onSave.mock.calls[0][1];
  expect(agentSave).toMatchObject({ draft: refined, origin, noApprovalRequired: false });
  expect(agentSave.isCurrent()).toBe(true);
  identity.userName = "users/other@example.com";
  expect(agentSave.isCurrent()).toBe(false);
  expect(cel.parse).toHaveBeenCalledWith(expect.objectContaining({ expressions: [macroCondition] }), expect.anything());
  expect(cel.deparse).not.toHaveBeenCalled();
  expect(cel.legacyDeparse).not.toHaveBeenCalled();
});

test.each([
  { name: "empty", expressions: [""] },
  { name: "blank", expressions: [" \n "] },
  { name: "missing", expressions: [] },
])("native Update rejects $name deparse output for a selector condition", async ({ expressions }) => {
  const rule = savedFixture("request.unmask == true");
  const condition: ConditionGroupExpr = { type: ExprType.ConditionGroup, operator: "_&&_", args: [{ type: ExprType.Condition, operator: "_==_", args: ["request.unmask", true] }] };
  const parsed = await actualBuildCELExpr(condition);
  cel.factors = ["request.unmask"];
  cel.build.mockImplementation(actualBuildCELExpr);
  cel.nativeParse.mockResolvedValue([parsed]);
  cel.legacyDeparse.mockResolvedValue(expressions);
  const props = baseProps();
  render(<RuleEditSheet {...props} mode="edit" rule={rule} />);
  await waitFor(() => expect(screen.getByRole("button", { name: "Refine with Agent" })).toBeEnabled());
  expect((await getApprovalRuleEditorSnapshot(scope))!.condition).toEqual(condition);
  fireEvent.click(screen.getByRole("button", { name: "Update" }));
  await waitFor(() => expect(screen.getByRole("alert")).toHaveClass("bg-error/10"));
  expect(props.onSave).not.toHaveBeenCalled();
  expect(props.onOpenChange).not.toHaveBeenCalled();
});

test.each(["valid", "invalid"])("native Update syntax-checks a %s edited saved raw condition", async (syntax) => {
  const rule = savedFixture(macroCondition, Source.CHANGE_DATABASE);
  cel.build.mockImplementation(actualBuildCELExpr);
  cel.nativeParse.mockResolvedValue([parsedMacro()]);
  if (syntax === "invalid") cel.parse.mockRejectedValue(new Error("Invalid CEL expression"));
  else cel.parse.mockResolvedValue({ expressions: [create(ExprSchema, { exprKind: { case: "constExpr", value: { constantKind: { case: "boolValue", value: false } } } })] });
  const log = vi.spyOn(console, "error").mockImplementation(() => {});
  try {
    const props = baseProps();
    render(<RuleEditSheet {...props} mode="edit" source={rule.source} rule={rule} />);
    await waitFor(() => expect(screen.getByRole("button", { name: "Refine with Agent" })).toBeEnabled());
    fireEvent.click(screen.getByRole("button", { name: "Change condition" }));
    fireEvent.click(screen.getByRole("button", { name: "Update" }));
    await waitFor(() => expect(cel.parse).toHaveBeenCalledWith(expect.objectContaining({ expressions: ["false"] }), expect.anything()));
    if (syntax === "invalid") {
      await waitFor(() => expect(screen.getByRole("alert")).toHaveClass("bg-error/10"));
      expect(props.onSave).not.toHaveBeenCalled();
    } else {
      await waitFor(() => expect(props.onSave).toHaveBeenCalledOnce());
      expect(props.onSave.mock.calls[0][0]).toMatchObject({ uid: rule.uid, condition: "false", conditionExpr: { type: ExprType.ConditionGroup, operator: "_&&_", args: [{ type: ExprType.RawString, content: "false" }] } });
    }
    expect(cel.deparse).not.toHaveBeenCalled();
    expect(cel.legacyDeparse).not.toHaveBeenCalled();
  } finally {
    log.mockRestore();
  }
});

test.each(["userName", "workspaceName"] as const)(
  "does not rebind an open editor's local fields after %s changes",
  async (key) => {
    const props = {
      open: true,
      onOpenChange: vi.fn(),
      mode: "create" as const,
      source: Source.REQUEST_ACCESS,
      allowAdmin: true,
      hasFeature: true,
      onShowFeatureModal: vi.fn(),
      onSave: vi.fn(),
    };
    const view = render(<RuleEditSheet {...props} />);
    fireEvent.change(screen.getByRole("textbox", { name: /Title/ }), {
      target: { value: "Private local draft" },
    });
    identity[key] =
      key === "userName" ? "users/other@example.com" : "workspaces/other";
    view.rerender(<RuleEditSheet {...props} />);
    expect(await getApprovalRuleEditorContext({ ...identity })).toEqual({
      status: "not_open",
    });
    expect(await getApprovalRuleEditorContext(scope)).toEqual({ status: "not_open" });
  }
);

test("publishes current unsaved approval fields without saving and removes them when closed", async () => {
  const onSave = vi.fn();
  const props = {
    open: true,
    onOpenChange: vi.fn(),
    mode: "create" as const,
    source: Source.REQUEST_ACCESS,
    allowAdmin: true,
    hasFeature: true,
    onShowFeatureModal: vi.fn(),
    onSave,
  };
  const view = render(<RuleEditSheet {...props} />);
  fireEvent.change(screen.getByRole("textbox", { name: /Title/ }), {
    target: { value: "Review unmasked access" },
  });
  fireEvent.change(screen.getByRole("textbox", { name: "Description" }), {
    target: { value: "Require owner review" },
  });
  await waitFor(async () => {
    expect(await getApprovalRuleEditorContext(scope)).toMatchObject({
      status: "available",
      provenance: "local-unsaved",
      mode: "create",
      source: "REQUEST_ACCESS",
      title: "Review unmasked access",
      description: "Require owner review",
      conditionComplete: false,
    });
  });
  expect(onSave).not.toHaveBeenCalled();
  view.rerender(<RuleEditSheet {...props} open={false} />);
  expect(await getApprovalRuleEditorContext(scope)).toEqual({ status: "not_open" });
});

test("offers Who can review beside Add node with aligned neutral form controls", () => {
  render(<RuleEditSheet {...baseProps()} initialAgentDraft={{ draft: draft(), origin }} />);
  const preview = screen.getByRole("button", { name: "Who can review?" });
  const add = screen.getByRole("button", { name: "Add node" });
  expect(preview.parentElement).toBe(add.parentElement);
  expect(preview.parentElement).toHaveClass("items-center", "gap-2");
  expect(add).toHaveClass("h-8", "border-control-border", "text-control");
  expect(preview).toHaveClass("h-8", "border-control-border", "text-control");
  expect(preview).not.toHaveClass("text-accent");
  expect(preview.querySelector(".lucide-bot")).not.toBeNull();
  expect(preview).toBeEnabled();
  expect(reviewer.start).not.toHaveBeenCalled();
});

test("starts Who can review with the same guided request as the approval page", () => {
  render(<RuleEditSheet {...baseProps()} initialAgentDraft={{ draft: draft(), origin }} />);
  fireEvent.click(screen.getByRole("button", { name: "Who can review?" }));
  expect(reviewer.start.mock.calls[0][1]).toBe("Show me who can review in these approval flows. Guide me one step at a time.");
  expect(reviewer.start.mock.calls[0][2]).toEqual({ source: Source.REQUEST_ACCESS, title: "Agent review", roles: ["roles/workspaceAdmin"] });
});

test("only guards navigation after a rule is edited", () => {
  render(<RuleEditSheet {...baseProps()} />);
  expect(useUnsavedChangesGuard).toHaveBeenLastCalledWith(false);
  fireEvent.change(screen.getByRole("textbox", { name: "Title" }), {
    target: { value: "Review changes" },
  });
  expect(useUnsavedChangesGuard).toHaveBeenLastCalledWith(true);
});

test.each([true, false])("previews a saved rule with allowAdmin=%s without settings-write permission", async (allowAdmin) => {
  availability.missingPermission = "bb.settings.set";
  const props = baseProps();
  const rule = { uid: "saved-rule", title: "Saved rule", description: "Owner review", source: Source.REQUEST_ACCESS, condition: "true", flow: create(ApprovalFlowSchema, { roles: ["roles/projectOwner"] }) };
  render(<RuleEditSheet {...props} mode="edit" allowAdmin={allowAdmin} rule={rule} />);
  await waitFor(async () => expect((await getApprovalRuleEditorSnapshot(scope))?.conditionComplete).toBe(true));
  const before = await getApprovalRuleEditorSnapshot(scope);
  const preview = screen.getByRole("button", { name: "Who can review?" });
  expect(preview).toBeEnabled();
  fireEvent.click(preview);
  expect(reviewer.start).toHaveBeenCalledOnce();
  expect(reviewer.start.mock.calls[0][2]).toEqual({ source: Source.REQUEST_ACCESS, title: "Saved rule", roles: ["roles/projectOwner"] });
  expect(screen.queryByRole("alert")).toBeNull();
  expect(await getApprovalRuleEditorSnapshot(scope)).toEqual(before);
  if (!allowAdmin) {
    expect(screen.queryByRole("button", { name: "Add node" })).toBeNull();
    for (const name of ["Title", "Description"]) {
      const field = screen.getByRole("textbox", { name });
      expect(field).toHaveAttribute("readonly");
      expect(field).not.toBeDisabled();
      expect(field).not.toBeRequired();
    }
  }
  expect(props.onSave).not.toHaveBeenCalled();
});

test.each(APPROVAL_REVIEWER_PERMISSIONS)("hides reviewer preview without %s", (permission) => {
  availability.missingPermission = permission;
  render(<RuleEditSheet {...baseProps()} initialAgentDraft={{ draft: draft(), origin }} />);
  expect(screen.queryByRole("button", { name: "Who can review?" })).toBeNull();
});

test.each(["server AI", "Agent owner", "feature"])("hides reviewer preview when %s is unavailable", (reason) => {
  if (reason === "server AI") availability.aiEnabled = false;
  if (reason === "Agent owner") availability.agentEmail = "other@example.com";
  render(<RuleEditSheet {...baseProps()} hasFeature={reason !== "feature"} initialAgentDraft={{ draft: draft(), origin }} />);
  expect(screen.queryByRole("button", { name: "Who can review?" })).toBeNull();
});

test("keeps reviewer preview available when the private AI setting cache is stale", () => {
  availability.aiConfigured = false;
  render(<RuleEditSheet {...baseProps()} initialAgentDraft={{ draft: draft(), origin }} />);
  const preview = screen.getByRole("button", { name: "Who can review?" });
  expect(preview).toBeEnabled();
  fireEvent.click(preview);
  expect(reviewer.start).toHaveBeenCalledOnce();
});

test("disables reviewer preview until the form has complete reviewer roles", async () => {
  const props = baseProps();
  render(<RuleEditSheet {...props} />);
  expect(screen.getByRole("button", { name: "Who can review?" })).toBeDisabled();
  fireEvent.click(screen.getByRole("button", { name: "Add node" }));
  expect(screen.getByRole("button", { name: "Who can review?" })).toBeEnabled();
  const expected = (await getApprovalRuleEditorSnapshot(scope))!;
  await act(async () => applyApprovalRuleDraftInEditor({ ...draft(), roles: [""] }, expected, origin, origin));
  expect(screen.getByRole("button", { name: "Who can review?" })).toBeDisabled();
  expect(reviewer.start).not.toHaveBeenCalled();
});

test("hides reviewer preview when no approval is required", () => {
  render(<RuleEditSheet {...baseProps()} initialAgentDraft={{ draft: draft(), origin }} />);
  fireEvent.click(screen.getByRole("switch"));
  expect(screen.queryByRole("button", { name: "Who can review?" })).toBeNull();
});

test("starts a detached preview without rebinding the drafting chat or changing form fields", async () => {
  const props = baseProps();
  render(<RuleEditSheet {...props} initialAgentDraft={{ draft: draft(), origin }} />);
  const before = (await getApprovalRuleEditorSnapshot(scope))!;
  fireEvent.click(screen.getByRole("button", { name: "Who can review?" }));
  const [context, prompt, captured] = reviewer.start.mock.calls[0];
  expect(context).toEqual(scope);
  expect(prompt).toBe("Show me who can review in these approval flows. Guide me one step at a time.");
  expect(captured).toEqual({ source: Source.REQUEST_ACCESS, title: "Agent review", roles: ["roles/workspaceAdmin"] });
  captured.roles.push("roles/projectDeveloper");
  expect(await getApprovalRuleEditorSnapshot(scope)).toEqual(before);
  expect(screen.getByRole("textbox", { name: /Title/ })).toHaveValue(before.title);
  expect(screen.getByRole("textbox", { name: "Description" })).toHaveValue(before.description);
  fireEvent.click(screen.getByRole("button", { name: "Refine with Agent" }));
  expect(help.start.mock.calls[0][0].editor.chatId).toBe(origin.chatId);
  expect(props.onSave).not.toHaveBeenCalled();
  expect(props.onOpenChange).not.toHaveBeenCalled();
});

test("shows reviewer startup refusal without changing or saving the form", async () => {
  reviewer.start.mockReturnValue(false);
  const props = baseProps();
  render(<RuleEditSheet {...props} initialAgentDraft={{ draft: draft(), origin }} />);
  const before = await getApprovalRuleEditorSnapshot(scope);
  fireEvent.click(screen.getByRole("button", { name: "Who can review?" }));
  expect(screen.getByRole("alert")).toHaveTextContent("The reviewer lookup could not be started. Try again.");
  expect(await getApprovalRuleEditorSnapshot(scope)).toEqual(before);
  expect(props.onSave).not.toHaveBeenCalled();
  expect(props.onOpenChange).not.toHaveBeenCalled();
});

test("keeps the captured reviewer flow after editing the form", () => {
  render(<RuleEditSheet {...baseProps()} initialAgentDraft={{ draft: draft(), origin }} />);
  fireEvent.click(screen.getByRole("button", { name: "Who can review?" }));
  const captured = reviewer.start.mock.calls[0][2];
  fireEvent.change(screen.getByRole("textbox", { name: /Title/ }), { target: { value: "Changed local rule" } });
  changeRoles();
  expect(captured).toEqual({ source: Source.REQUEST_ACCESS, title: "Agent review", roles: ["roles/workspaceAdmin"] });
});

test("keeps the captured reviewer flow after closing and reopening the form", () => {
  const props = baseProps();
  const view = render(<RuleEditSheet {...props} initialAgentDraft={{ draft: draft(), origin }} />);
  fireEvent.click(screen.getByRole("button", { name: "Who can review?" }));
  const captured = reviewer.start.mock.calls[0][2];
  view.rerender(<RuleEditSheet {...props} open={false} />);
  view.rerender(<RuleEditSheet {...props} source={Source.CHANGE_DATABASE} />);
  expect(captured).toEqual({ source: Source.REQUEST_ACCESS, title: "Agent review", roles: ["roles/workspaceAdmin"] });
});

test.each(["permission", "server AI", "owner"])("rechecks %s before capturing a reviewer flow", (reason) => {
  const props = baseProps();
  render(<RuleEditSheet {...props} initialAgentDraft={{ draft: draft(), origin }} />);
  const preview = screen.getByRole("button", { name: "Who can review?" });
  if (reason === "permission") availability.missingPermission = "bb.users.get";
  if (reason === "server AI") availability.aiEnabled = false;
  if (reason === "owner") identity.userName = "users/other@example.com";
  fireEvent.click(preview);
  expect(reviewer.start).not.toHaveBeenCalled();
  expect(props.onSave).not.toHaveBeenCalled();
});

test("disables a new reviewer lookup while saving without changing its captured flow", async () => {
  let finish!: (value: ReturnType<typeof parsedTrue>) => void;
  cel.build.mockReturnValue(new Promise((resolve) => { finish = resolve; }));
  render(<RuleEditSheet {...baseProps()} initialAgentDraft={{ draft: draft(), origin }} />);
  fireEvent.click(screen.getByRole("button", { name: "Who can review?" }));
  const captured = reviewer.start.mock.calls[0][2];
  fireEvent.click(screen.getByRole("button", { name: "Create" }));
  expect(screen.getByRole("button", { name: "Who can review?" })).toBeDisabled();
  expect(captured).toEqual({ source: Source.REQUEST_ACCESS, title: "Agent review", roles: ["roles/workspaceAdmin"] });
  await act(async () => finish(parsedTrue()));
});

test("disables reviewer preview after the editor owner changes", () => {
  const props = baseProps();
  const view = render(<RuleEditSheet {...props} initialAgentDraft={{ draft: draft(), origin }} />);
  identity.userName = "users/other@example.com";
  view.rerender(<RuleEditSheet {...props} initialAgentDraft={{ draft: draft(), origin }} />);
  expect(screen.getByRole("button", { name: "Who can review?" })).toBeDisabled();
});
import { create, fromJson } from "@bufbuild/protobuf";
import { ApprovalFlowSchema } from "@/types/proto-es/v1/issue_service_pb";
import { Code, ConnectError, createClient } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";

test.each([
  {
    name: "a computed boolean",
    source: Source.REQUEST_ACCESS,
    condition: "request.unmask == !false",
    parsed: () =>
      create(ExprSchema, {
        exprKind: {
          case: "callExpr",
          value: {
            function: "_==_",
            args: [
              create(ExprSchema, {
                exprKind: {
                  case: "identExpr",
                  value: { name: "request.unmask" },
                },
              }),
              create(ExprSchema, {
                exprKind: {
                  case: "callExpr",
                  value: {
                    function: "!_",
                    args: [
                      create(ExprSchema, {
                        exprKind: {
                          case: "constExpr",
                          value: {
                            constantKind: { case: "boolValue", value: false },
                          },
                        },
                      }),
                    ],
                  },
                },
              }),
            ],
          },
        },
      }),
  },
  {
    name: "an unsafe integer",
    source: Source.CHANGE_DATABASE,
    condition: "statement.affected_rows >= 9007199254740993",
    parsed: () =>
      create(ExprSchema, {
        exprKind: {
          case: "callExpr",
          value: {
            function: "_>=_",
            args: [
              create(ExprSchema, {
                exprKind: {
                  case: "identExpr",
                  value: { name: "statement.affected_rows" },
                },
              }),
              create(ExprSchema, {
                exprKind: {
                  case: "constExpr",
                  value: {
                    constantKind: {
                      case: "int64Value",
                      value: 9007199254740993n,
                    },
                  },
                },
              }),
            ],
          },
        },
      }),
  },
])("preserves $name from saved form capture through roles-only preparation", async ({ source, condition, parsed }) => {
  const rule = savedFixture();
  rule.source = source;
  rule.condition = condition;
  const value = saved.setting!.value!.value;
  if (value.case !== "workspaceApproval") throw new Error("missing approval");
  value.value.rules[1].source = source;
  value.value.rules[1].condition!.expression = condition;
  cel.factors = source === Source.REQUEST_ACCESS
    ? ["request.unmask"]
    : ["statement.affected_rows"];
  cel.nativeParse.mockResolvedValue([parsed()]);
  cel.parse.mockResolvedValue({ expressions: [parsed()] });
  const props = baseProps();
  render(<RuleEditSheet {...props} mode="edit" source={source} rule={rule} />);
  await waitFor(() =>
    expect(screen.getByRole("button", { name: "Refine with Agent" })).toBeEnabled()
  );
  const snapshot = (await getApprovalRuleEditorSnapshot(scope))!;
  expect(snapshot.condition).toEqual({
    type: ExprType.ConditionGroup,
    operator: "_&&_",
    args: [{ type: ExprType.RawString, content: condition }],
  });

  const context = { ...scope, chatId: "chat" };
  const prepared = await prepareApprovalRuleDraft(
    { roles: ["roles/workspaceAdmin", "roles/projectOwner"] },
    context,
    { requireSourceMatch: true, source: snapshot }
  );
  expect(prepared.draft).toMatchObject({
    condition,
    conditionExpr: snapshot.condition,
    title: rule.title,
    description: rule.description,
    roles: ["roles/workspaceAdmin", "roles/projectOwner"],
    ruleIndex: 1,
  });
  expect(props.onSave).not.toHaveBeenCalled();
  expect(validation.updateSetting.mock.calls.every(([request]) => request.validateOnly)).toBe(true);
  consumeApprovalRuleDraft(prepared.draftId, context);
});
