import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { authInterceptor } from "@/api/middlewares/authInterceptorMiddleware";
import { getApprovalRuleEditorContext } from "@/modules/agent/logic/approvalPageContext";
import type { ApprovalRuleDraft } from "@/modules/agent/logic/approvalRuleDraft";
import { applyApprovalRuleDraftInEditor, getApprovalRuleEditorSnapshot } from "@/modules/agent/logic/approvalRuleDraftTarget";
import { ExprType } from "@/modules/cel";
import { buildCELExpr as actualBuildCELExpr } from "@/modules/cel/logic/build";
import { ExprSchema } from "@/types/proto-es/google/api/expr/v1alpha1/syntax_pb";
import { CelService } from "@/types/proto-es/v1/cel_service_pb";
import { WorkspaceApprovalSetting_Rule_Source as Source } from "@/types/proto-es/v1/setting_service_pb";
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
const cel = vi.hoisted(() => ({ build: vi.fn(), parse: vi.fn(), deparse: vi.fn(), legacyDeparse: vi.fn(), refresh: vi.fn() }));
const help = vi.hoisted(() => ({ canStart: vi.fn(), start: vi.fn() }));
vi.mock("@/modules/agent/logic/approvalRuleHelp", () => ({ canStartApprovalRuleHelp: help.canStart, startApprovalRuleHelp: help.start }));
vi.mock("@/modules/cel", async (original) => ({ ...await original<typeof import("@/modules/cel")>(), buildCELExpr: cel.build }));
const appState = () => ({
  currentUser: { name: identity.userName, workspace: identity.workspaceName },
  serverInfo: { workspace: identity.workspaceName },
  workspace: { name: identity.workspaceName },
  workspaceResourceName: () => identity.workspaceName,
  hasWorkspacePermission: () => true,
  hasInstanceFeature: () => true,
});
vi.mock("@/stores/app", () => ({
  useAppStore: Object.assign((select: (state: unknown) => unknown) => select(appState()), { getState: () => appState() }),
}));
vi.mock("@/modules/agent/store/agent", () => {
  const getState = () => ({ workspaceName: identity.workspaceName, currentChatId: "chat", getChat: () => ({ workspaceName: identity.workspaceName }) });
  return { useAgentStore: Object.assign((select: (state: unknown) => unknown) => select(getState()), { getState }) };
});
vi.mock("@/components/ExprEditor", () => ({ ExprEditor: ({ onUpdate }: any) => <button onClick={() => onUpdate({ type: "ConditionGroup", operator: "_&&_", args: [{ type: "RawString", content: "false" }] })}>Change condition</button> }));
vi.mock("@/modules/agent/logic/approvalRuleDraft", () => ({ assertApprovalRuleDraftContext: vi.fn() }));
vi.mock("./approvalDraftSave", async (original) => ({ ...await original<typeof import("./approvalDraftSave")>() }));
vi.mock("@/api", () => ({ celServiceClientConnect: { batchParse: cel.parse, batchDeparse: cel.deparse } }));
vi.mock("@/api/refreshToken", () => ({ refreshTokens: cel.refresh }));
vi.mock("@/app/router", () => ({ router: { currentRoute: { value: { name: "workspace.setting.approval" } }, push: vi.fn() } }));
vi.mock("@/stores", () => ({ pushNotification: vi.fn() }));
vi.mock("./ApprovalStepsTable", () => ({ ApprovalStepsTable: ({ onRolesChange }: any) => <button onClick={() => onRolesChange(["roles/projectOwner"])}>Change roles</button> }));
vi.mock("./utils", () => ({
  approvalSourceText: () => "Access request",
  approvalRuleTemplates: [],
  filterTemplatesBySource: () => [],
  getApprovalFactorList: () => [],
  getApprovalOptionConfigMap: () => new Map(),
  isApprovalFlowValid: (roles: string[], noApproval: boolean) => roles.length > 0 || noApproval,
}));
vi.mock("@/utils", () => ({
  batchConvertCELStringToParsedExpr: vi.fn(async () => []),
  batchConvertParsedExprToCELString: cel.legacyDeparse,
}));
afterEach(cleanup);
const parsedTrue = () => create(ExprSchema, { exprKind: { case: "constExpr", value: { constantKind: { case: "boolValue", value: true } } } });
beforeEach(() => {
  Object.assign(identity, scope);
  help.canStart.mockReset().mockReturnValue(true);
  help.start.mockReset().mockImplementation((options) => options.isCurrent() && options.bindChat(options.editor.chatId ?? "help-chat"));
  cel.build.mockReset().mockResolvedValue(parsedTrue());
  cel.parse.mockReset().mockResolvedValue({ expressions: [parsedTrue()] });
  cel.deparse.mockReset().mockResolvedValue({ expressions: ["true"] });
  cel.legacyDeparse.mockReset().mockResolvedValue(["true"]);
  cel.refresh.mockReset().mockResolvedValue(undefined);
});

const draft = (): ApprovalRuleDraft => ({
  source: Source.REQUEST_ACCESS, title: "Agent review", description: "Owner review", condition: "true",
  conditionExpr: { type: ExprType.ConditionGroup, operator: "_&&_", args: [{ type: ExprType.RawString, content: "true" }] },
  roles: ["roles/workspaceAdmin"], noApprovalRequired: false, baseline: "before",
});
const origin = { ...scope, chatId: "chat", messageId: "message", draftId: "draft" };
const baseProps = () => ({ open: true, onOpenChange: vi.fn(), mode: "create" as const, source: Source.REQUEST_ACCESS, allowAdmin: true, hasFeature: true, onShowFeatureModal: vi.fn(), onSave: vi.fn() });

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
  expect(button).not.toHaveClass("h-9");
});

test.each(["title", "description", "condition", "roles", "noApprovalRequired"])("offers refinement after a local %s edit", (field) => {
  render(<RuleEditSheet {...baseProps()} />);
  if (field === "title" || field === "description") fireEvent.change(screen.getByRole("textbox", { name: field === "title" ? /Title/ : "Description" }), { target: { value: "Local requirement" } });
  else fireEvent.click(field === "noApprovalRequired" ? screen.getByRole("switch") : screen.getByRole("button", { name: field === "condition" ? "Change condition" : "Change roles" }));
  expect(screen.getByRole("button", { name: "Refine with Agent" })).toBeEnabled();
});

test("does not advertise Agent editing for saved-rule editors", () => {
  render(<RuleEditSheet {...baseProps()} mode="edit" />);
  expect(screen.queryByRole("button", { name: /(?:Draft|Refine) with Agent/ })).toBeNull();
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
  else fireEvent.click(field === "noApprovalRequired" ? screen.getByRole("switch") : screen.getByRole("button", { name: field === "condition" ? "Change condition" : "Change roles" }));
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
  else fireEvent.click(field === "noApprovalRequired" ? screen.getByRole("switch") : screen.getByRole("button", { name: field === "condition" ? "Change condition" : "Change roles" }));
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

test.each(["changed", "uncertain"] as const)("a %s save outcome preserves native review fields", async (reason) => {
  const props = baseProps();
  props.onSave.mockRejectedValue(new ApprovalDraftSaveError(reason));
  render(<RuleEditSheet {...props} initialAgentDraft={{ draft: draft(), origin }} />);
  fireEvent.change(screen.getByRole("textbox", { name: "Description" }), { target: { value: "Keep this local review" } });
  fireEvent.click(screen.getByRole("button", { name: "Create" }));
  await waitFor(() => expect(screen.getByRole("alert")).toBeInTheDocument());
  expect(screen.getByRole("textbox", { name: "Description" })).toHaveValue("Keep this local review");
  expect(props.onOpenChange).not.toHaveBeenCalled();
});

test("native field edits during conversion prevent submitting stale fields", async () => {
  let finish!: (value: object) => void;
  cel.build.mockReturnValue(new Promise((resolve) => { finish = resolve; }));
  const props = baseProps();
  render(<RuleEditSheet {...props} initialAgentDraft={{ draft: draft(), origin }} />);
  fireEvent.click(screen.getByRole("button", { name: "Create" }));
  fireEvent.change(screen.getByRole("textbox", { name: "Description" }), { target: { value: "New local requirement" } });
  await act(async () => finish({}));
  expect(props.onSave).not.toHaveBeenCalled();
  expect(screen.getByRole("textbox", { name: "Description" })).toHaveValue("New local requirement");
});

test("leaving the native owner during conversion prevents submitting its draft", async () => {
  let finish!: (value: object) => void;
  cel.build.mockReturnValue(new Promise((resolve) => { finish = resolve; }));
  const props = baseProps();
  const view = render(<RuleEditSheet {...props} initialAgentDraft={{ draft: draft(), origin }} />);
  fireEvent.click(screen.getByRole("button", { name: "Create" }));
  view.unmount();
  await act(async () => finish({}));
  expect(props.onSave).not.toHaveBeenCalled();
});

test("a second native Create cannot submit while conversion is pending", async () => {
  let finish!: (value: object) => void;
  cel.build.mockReturnValue(new Promise((resolve) => { finish = resolve; }));
  const props = baseProps();
  render(<RuleEditSheet {...props} initialAgentDraft={{ draft: draft(), origin }} />);
  fireEvent.click(screen.getByRole("button", { name: "Create" }));
  fireEvent.click(screen.getByRole("button", { name: "Saving..." }));
  await act(async () => finish({}));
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
  fireEvent.click(screen.getByRole("button", { name: "Change roles" }));
  fireEvent.click(screen.getByRole("button", { name: "Create" }));
  await waitFor(() => expect(props.onSave).toHaveBeenCalledOnce());
  expect(cel.legacyDeparse).toHaveBeenCalledOnce();
  expect(cel.deparse).not.toHaveBeenCalled();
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
import { create } from "@bufbuild/protobuf";
import { createClient } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";
