import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { skipErrorNotificationContextKey } from "@/api/context-key";
import { useAppStore } from "@/stores/app";
import { useWorkspaceApprovalSettingStore } from "@/stores/workspaceApprovalSetting";
import { ApprovalFlowSchema } from "@/types/proto-es/v1/issue_service_pb";
import { SettingSchema, WorkspaceApprovalSetting_RuleSchema, WorkspaceApprovalSetting_Rule_Source as Source, type UpdateSettingRequest } from "@/types/proto-es/v1/setting_service_pb";
import { RulesSection } from "./RulesSection";

const mocks = vi.hoisted(() => ({ register: vi.fn(), add: vi.fn(), update: vi.fn(), save: vi.fn(), recordReceipt: vi.fn(), notify: vi.fn(), persist: vi.fn(), read: vi.fn(), sheet: undefined as Record<string, any> | undefined }));
vi.mock("@/modules/agent/logic/approvalRuleDraftTarget", () => ({ registerApprovalRuleDraftOpener: mocks.register }));
vi.mock("@/modules/agent/logic/approvalRuleDraft", () => ({ assertApprovalRuleDraftContext: vi.fn() }));
vi.mock("@/stores/app", () => {
  const state = { currentUser: { name: "users/member@example.com", email: "member@example.com" }, workspaceResourceName: () => "workspaces/example", setSettingByName: vi.fn() };
  return { useAppStore: Object.assign((select: (state: unknown) => unknown) => select(state), { getState: () => state }) };
});
vi.mock("@/api", () => ({ settingServiceClientConnect: { updateSetting: mocks.persist, getSetting: mocks.read } }));
vi.mock("@/stores", () => ({ pushNotification: mocks.notify }));
vi.mock("@/modules/agent/store/agent", () => ({ useAgentStore: { getState: () => ({ recordActionReceipt: mocks.recordReceipt }) } }));
vi.mock("@/components/PermissionGuard", () => ({ PermissionGuard: ({ children }: any) => children, usePermissionCheck: () => [true] }));
vi.mock("./approvalDraftSave", async (original) => ({ ...await original<typeof import("./approvalDraftSave")>(), saveApprovalRuleDraft: mocks.save }));
vi.mock("./RuleEditSheet", () => ({ RuleEditSheet: (props: any) => { mocks.sheet = props; return props.open ? <div>{props.initialAgentDraft?.draft.title ?? "Manual rule"}</div> : null; } }));
vi.mock("./utils", () => ({ approvalSourceText: (source: Source) => Source[source], formatApprovalFlow: () => "" }));
vi.mock("react-i18next", () => ({ initReactI18next: { type: "3rdParty", init: () => {} }, useTranslation: () => ({ t: (key: string) => key }) }));

const props = () => ({ source: Source.REQUEST_ACCESS, rules: [], allowAdmin: true, hasFeature: true, onShowFeatureModal: vi.fn() });
const origin = { userName: "users/member@example.com", workspaceName: "workspaces/example", chatId: "chat", messageId: "message", draftId: "draft" };
const draft = { source: Source.REQUEST_ACCESS, title: "Agent review" };
afterEach(() => { cleanup(); vi.restoreAllMocks(); });
beforeEach(() => {
  vi.clearAllMocks();
  mocks.persist.mockReset();
  mocks.read.mockReset();
  mocks.save.mockReset();
  mocks.recordReceipt.mockReset();
  Object.assign(useAppStore.getState().currentUser!, { name: origin.userName, email: "member@example.com" });
  mocks.sheet = undefined;
  useWorkspaceApprovalSettingStore.setState({ ...useWorkspaceApprovalSettingStore.getInitialState(), addRule: mocks.add, updateRule: mocks.update }, true);
});

const rule = {
    uid: "rule-1",
    source: Source.REQUEST_ACCESS,
    title: "Review access",
    description: "",
    condition: "true",
    flow: create(ApprovalFlowSchema),
};
const otherRule = { ...rule, uid: "rule-2", title: "Other rule" };

function renderConnectedRules() {
  useWorkspaceApprovalSettingStore.setState({ config: { rules: [rule, otherRule] } });
  function ConnectedRules() {
    const rules = useWorkspaceApprovalSettingStore((state) => state.config.rules);
    return <RulesSection {...props()} rules={rules} />;
  }
  render(<ConnectedRules />);
  const trigger = screen.getAllByRole("button", { name: "common.delete" })[0];
  fireEvent.click(trigger);
  const dialog = screen.getByRole("dialog");
  return { dialog, confirm: within(dialog).getByRole("button", { name: "common.delete" }) };
}

test("keeps the store-backed row and its confirmation through a failed delete and restores focus after retry succeeds", async () => {
  let rejectWrite!: (error: Error) => void;
  mocks.persist.mockImplementationOnce(() => new Promise((_resolve, reject) => { rejectWrite = reject; }));
  mocks.persist.mockImplementationOnce(async (req: UpdateSettingRequest) => req.setting);
  const { dialog, confirm } = renderConnectedRules();
  fireEvent.click(confirm);
  await waitFor(() => expect(mocks.persist).toHaveBeenCalledTimes(1));

  expect(screen.getByText(rule.title)).toBeVisible();
  expect(dialog).toHaveAttribute("aria-busy", "true");
  expect(confirm).toBeDisabled();
  fireEvent.click(confirm);
  expect(mocks.persist).toHaveBeenCalledTimes(1);
  await act(async () => rejectWrite(new ConnectError("delete failed", Code.FailedPrecondition)));

  expect(within(dialog).getByRole("alert")).toHaveTextContent("common.failed");
  expect(within(dialog).getByRole("alert")).toHaveTextContent("delete failed");
  expect(mocks.persist.mock.calls[0][1]?.contextValues?.get(skipErrorNotificationContextKey)).toBe(true);
  expect(mocks.notify).not.toHaveBeenCalled();
  fireEvent.click(confirm);
  await waitFor(() => expect(screen.queryByText(rule.title)).not.toBeInTheDocument());
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  expect(screen.getByText(otherRule.title)).toBeVisible();
  expect(mocks.persist).toHaveBeenCalledTimes(2);
  await waitFor(() => expect(screen.getByRole("button", { name: "common.create" })).toHaveFocus());
});

test("requires a page reload after an ambiguous approval delete without readback or a persistent sibling lock", async () => {
  mocks.persist.mockRejectedValueOnce(new ConnectError("response lost", Code.Unavailable));
  const { dialog, confirm } = renderConnectedRules();
  fireEvent.click(confirm);
  const warning = await within(dialog).findByRole("alert");
  expect(warning).toHaveTextContent("common.action-outcome-unknown");
  expect(mocks.persist.mock.calls[0][1]?.contextValues?.get(skipErrorNotificationContextKey)).toBe(true);
  expect(warning).toHaveClass("text-main");
  expect(dialog).toHaveAccessibleDescription("common.action-outcome-unknown");
  expect(dialog).not.toHaveTextContent("common.failed");
  expect(screen.getByText(rule.title)).toBeVisible();
  expect(confirm).toBeDisabled();
  expect(within(dialog).queryByRole("button", { name: "common.refresh" })).not.toBeInTheDocument();
  fireEvent.click(confirm);
  expect(mocks.persist).toHaveBeenCalledTimes(1);
  expect(mocks.read).not.toHaveBeenCalled();
  expect(screen.getByRole("button", { name: "common.create" })).toBeEnabled();
  fireEvent.click(within(dialog).getByRole("button", { name: "common.cancel" }));
  expect(screen.getAllByRole("button", { name: "common.delete" })[0]).toBeDisabled();
  expect(screen.getAllByRole("button", { name: "common.delete" })[1]).toBeEnabled();
});

test("blocks competing full-setting writes only while approval deletion is pending", async () => {
  let rejectWrite!: (error: Error) => void;
  mocks.persist.mockImplementationOnce(() => new Promise((_resolve, reject) => { rejectWrite = reject; }));
  const { dialog, confirm } = renderConnectedRules();
  fireEvent.click(confirm);
  expect(screen.getByRole("button", { name: "common.create" })).toBeDisabled();
  const store = useWorkspaceApprovalSettingStore.getState();
  await expect(store.deleteRule(otherRule.uid)).rejects.toMatchObject({ code: Code.FailedPrecondition });
  await expect(store.reorderRules(Source.REQUEST_ACCESS, 0, 1)).rejects.toThrow("in progress");
  await waitFor(() => expect(mocks.persist).toHaveBeenCalledTimes(1));
  await act(async () => rejectWrite(new ConnectError("rejected", Code.FailedPrecondition)));
  expect(within(dialog).getByRole("alert")).toHaveTextContent("common.failed");
  expect(screen.getByRole("button", { name: "common.create" })).toBeEnabled();
  expect(useWorkspaceApprovalSettingStore.getState().deletingRuleUid).toBeUndefined();
  expect(mocks.persist).toHaveBeenCalledTimes(1);
});

test("a delete blocked by an in-flight reorder can retry after the reorder settles", async () => {
  let finishReorder!: () => void;
  mocks.persist.mockImplementationOnce((request: UpdateSettingRequest) => new Promise((resolve) => {
    finishReorder = () => resolve(request.setting);
  }));
  mocks.persist.mockImplementationOnce(async (request: UpdateSettingRequest) => request.setting);
  const { dialog, confirm } = renderConnectedRules();
  let reordering!: Promise<void>;
  act(() => { reordering = useWorkspaceApprovalSettingStore.getState().reorderRules(Source.REQUEST_ACCESS, 0, 1); });
  await waitFor(() => expect(mocks.persist).toHaveBeenCalledTimes(1));
  expect(mocks.persist.mock.calls[0][1]?.contextValues?.get(skipErrorNotificationContextKey)).not.toBe(true);
  fireEvent.click(confirm);
  try {
    expect(await within(dialog).findByRole("alert")).toHaveTextContent("common.failed");
    expect(within(dialog).queryByText("common.action-outcome-unknown")).not.toBeInTheDocument();
    expect(confirm).toBeEnabled();
    expect(mocks.persist).toHaveBeenCalledTimes(1);
  } finally {
    await act(async () => { finishReorder(); await reordering; });
  }
  fireEvent.click(confirm);
  await waitFor(() => expect(screen.queryByText(rule.title)).not.toBeInTheDocument());
  expect(mocks.persist).toHaveBeenCalledTimes(2);
});

test("rejects a missing approval rule before dispatch as a known precondition failure", async () => {
  useWorkspaceApprovalSettingStore.setState({ config: { rules: [otherRule] } });
  await expect(useWorkspaceApprovalSettingStore.getState().deleteRule(rule.uid)).rejects.toMatchObject({ code: Code.FailedPrecondition });
  expect(mocks.persist).not.toHaveBeenCalled();
  expect(useWorkspaceApprovalSettingStore.getState().deletingRuleUid).toBeUndefined();
});

test("a scope change before delete dispatch is known, but a scope change after dispatch stays uncertain", async () => {
  useWorkspaceApprovalSettingStore.setState({ config: { rules: [rule, otherRule] } });
  const workspace = vi.spyOn(useAppStore.getState(), "workspaceResourceName");
  const blocked = useWorkspaceApprovalSettingStore.getState().deleteRule(rule.uid);
  workspace.mockReturnValue("workspaces/other");
  await expect(blocked).rejects.toMatchObject({ code: Code.FailedPrecondition });
  expect(mocks.persist).not.toHaveBeenCalled();
  expect(useWorkspaceApprovalSettingStore.getState().deletingRuleUid).toBeUndefined();

  workspace.mockReturnValue("workspaces/example");
  let finishDelete!: () => void;
  mocks.persist.mockImplementationOnce((request: UpdateSettingRequest) => new Promise((resolve) => {
    finishDelete = () => resolve(request.setting);
  }));
  const { dialog, confirm } = renderConnectedRules();
  fireEvent.click(confirm);
  await waitFor(() => expect(mocks.persist).toHaveBeenCalledTimes(1));
  workspace.mockReturnValue("workspaces/other");
  await act(async () => finishDelete());
  expect(await within(dialog).findByText("common.action-outcome-unknown")).toBeVisible();
  expect(confirm).toBeDisabled();
  expect(screen.getByText(rule.title)).toBeVisible();
});

test("keeps approval row actions in place while reviewing deletion", () => {
  render(<RulesSection {...props()} rules={[{ uid: "rule-1", title: "Review access", condition: "true", flow: { steps: [] } } as any]} />);
  const edit = screen.getByRole("button", { name: "common.edit" });
  fireEvent.click(screen.getByRole("button", { name: "common.delete" }));
  expect(edit).toBeInTheDocument();
  expect(screen.getByRole("dialog")).toBeInTheDocument();
  const row = screen.getByText("Review access").parentElement!;
  expect(row).toHaveStyle({ minWidth: "820px" });
  expect(row.parentElement).toHaveClass("overflow-x-auto");
});

test("preserves compact approval action buttons and their original icon sizing", () => {
  render(<RulesSection {...props()} rules={[{ uid: "rule-1", title: "Review access", condition: "true", flow: { steps: [] } } as any]} />);
  for (const name of ["common.edit", "common.delete"]) {
    const action = screen.getByRole("button", { name });
    expect(action).toHaveClass("h-6", "px-1.5", "hover:bg-control-bg-hover");
    expect(action.querySelector("svg")).toHaveClass("size-3");
  }
});

test("registers the native opener for its request source and fills only an unsaved form", async () => {
  render(<RulesSection {...props()} />);
  expect(mocks.register).toHaveBeenCalledWith({ userName: origin.userName, workspaceName: origin.workspaceName }, Source.REQUEST_ACCESS, expect.any(Function));
  await act(async () => mocks.register.mock.calls[0][2](draft, origin));
  expect(screen.getByText("Agent review")).toBeInTheDocument();
  expect(mocks.add).not.toHaveBeenCalled();
  expect(mocks.save).not.toHaveBeenCalled();
});

test("an existing native form cannot be replaced", async () => {
  render(<RulesSection {...props()} />);
  fireEvent.click(screen.getByRole("button", { name: "common.create" }));
  expect(() => mocks.register.mock.calls[0][2](draft, origin)).toThrow();
  expect(mocks.sheet?.initialAgentDraft).toBeUndefined();
});

test("manual native create retains the existing store path", async () => {
  render(<RulesSection {...props()} />);
  fireEvent.click(screen.getByRole("button", { name: "common.create" }));
  const rule = { title: "Manual" };
  await act(async () => mocks.sheet?.onSave(rule));
  expect(mocks.add).toHaveBeenCalledWith(rule, { byCaller: true });
  expect(mocks.save).not.toHaveBeenCalled();
  expect(mocks.recordReceipt).not.toHaveBeenCalled();
});

test.each(["create", "edit"])("a failed manual %s reports one inline failure and rolls back the optimistic update", async (action) => {
  const store = useWorkspaceApprovalSettingStore;
  store.setState({ ...store.getInitialState(), config: { rules: [rule] } }, true);
  const failure = new ConnectError("Reviewer role is unavailable", Code.FailedPrecondition);
  mocks.persist.mockRejectedValueOnce(failure);
  render(<RulesSection {...props()} rules={[rule]} />);
  fireEvent.click(screen.getByRole("button", { name: `common.${action}` }));
  await act(async () => {
    await expect(mocks.sheet!.onSave({ ...rule, title: "Edited" })).rejects.toBe(failure);
  });
  expect(mocks.persist.mock.calls[0][1]?.contextValues?.get(skipErrorNotificationContextKey)).toBe(true);
  expect(store.getState().config.rules).toEqual([rule]);
  expect(mocks.sheet?.open).toBe(true);
  expect(mocks.notify).not.toHaveBeenCalled();
});

test("a lost manual write response reports an uncertain outcome without a retry", async () => {
  mocks.add.mockRejectedValueOnce(new ConnectError("Response lost", Code.Unavailable));
  render(<RulesSection {...props()} />);
  fireEvent.click(screen.getByRole("button", { name: "common.create" }));
  await expect(mocks.sheet!.onSave(rule)).rejects.toMatchObject({ reason: "uncertain" });
  expect(mocks.add).toHaveBeenCalledOnce();
  expect(mocks.sheet?.open).toBe(true);
  expect(mocks.notify).not.toHaveBeenCalled();
});

test("agent native Create uses the guarded save path instead of cached mutators", async () => {
  render(<RulesSection {...props()} />);
  fireEvent.click(screen.getByRole("button", { name: "common.create" }));
  const rule = { title: "Edited native fields" };
  const agentSave = { draft, origin, isCurrent: () => true, noApprovalRequired: false };
  await act(async () => mocks.sheet?.onSave(rule, agentSave));
  expect(mocks.save).toHaveBeenCalledWith(rule, draft, origin, agentSave.isCurrent, false);
  expect(mocks.add).not.toHaveBeenCalled();
  expect(mocks.update).not.toHaveBeenCalled();
});

test("agent native Save refines the opened rule instead of appending or using cached mutators", async () => {
  const original = { uid: "saved-rule", source: Source.REQUEST_ACCESS, title: "Existing", description: "Keep", condition: "true", flow: create(ApprovalFlowSchema, { roles: ["roles/projectOwner"] }) };
  render(<RulesSection {...props()} rules={[original]} />);
  fireEvent.click(document.querySelector(".lucide-pencil")!.closest("button")!);
  const rule = { ...original, title: "Refined" };
  const refined = { ...draft, ruleIndex: 1 };
  const agentSave = { draft: refined, origin, isCurrent: () => true, noApprovalRequired: false };
  await act(async () => mocks.sheet?.onSave(rule, agentSave));
  expect(mocks.save).toHaveBeenCalledWith(rule, refined, origin, agentSave.isCurrent, false);
  expect(mocks.add).not.toHaveBeenCalled();
  expect(mocks.update).not.toHaveBeenCalled();
});

test("agent native Save rejects another rule identity", async () => {
  const original = { uid: "saved-rule", source: Source.REQUEST_ACCESS, title: "Existing", description: "Keep", condition: "true", flow: create(ApprovalFlowSchema, { roles: ["roles/projectOwner"] }) };
  render(<RulesSection {...props()} rules={[original]} />);
  fireEvent.click(document.querySelector(".lucide-pencil")!.closest("button")!);
  const agentSave = { draft: { ...draft, ruleIndex: 1 }, origin, isCurrent: () => true, noApprovalRequired: false };
  await expect(mocks.sheet?.onSave({ ...original, uid: "another-rule" }, agentSave)).rejects.toThrow("editor changed");
  expect(mocks.save).not.toHaveBeenCalled();
  expect(mocks.update).not.toHaveBeenCalled();
});

const verifiedRule = () => create(WorkspaceApprovalSetting_RuleSchema, {
  source: Source.REQUEST_ACCESS,
  condition: { expression: "request.expiration_days <= 2" },
  template: {
    title: "Edited and saved title",
    description: "Edited and saved description",
    flow: { roles: ["roles/projectOwner"] },
  },
});

const verifiedSetting = () => create(SettingSchema, {
  name: "settings/WORKSPACE_APPROVAL",
  value: { value: { case: "workspaceApproval", value: { rules: [
    create(WorkspaceApprovalSetting_RuleSchema, {
      source: Source.CHANGE_DATABASE,
      condition: { expression: "true" },
      template: { title: "Unrelated", flow: { roles: ["roles/workspaceAdmin"] } },
    }),
    verifiedRule(),
  ] } } },
});

test("records the actual verified appended rule on the originating answer after native Create", async () => {
  let finish!: (setting: ReturnType<typeof verifiedSetting>) => void;
  mocks.save.mockImplementationOnce(() => new Promise((resolve) => { finish = resolve; }));
  render(<RulesSection {...props()} />);
  fireEvent.click(screen.getByRole("button", { name: "common.create" }));
  const submittedOrigin = { ...origin };
  const agentSave = { draft, origin: submittedOrigin, isCurrent: () => true, noApprovalRequired: false };
  let pending!: Promise<void>;
  act(() => { pending = mocks.sheet!.onSave({ title: "Prevalidation fields" }, agentSave); });
  expect(mocks.recordReceipt).not.toHaveBeenCalled();
  submittedOrigin.chatId = "different-chat";
  submittedOrigin.messageId = "different-message";
  await act(async () => { finish(verifiedSetting()); await pending; });

  expect(mocks.recordReceipt).toHaveBeenCalledWith("chat", "message", expect.objectContaining({
    kind: "approval-rule",
    draftId: "draft",
    rule: {
      source: "REQUEST_ACCESS",
      condition: { expression: "request.expiration_days <= 2" },
      template: {
        title: "Edited and saved title",
        description: "Edited and saved description",
        flow: { roles: ["roles/projectOwner"] },
      },
    },
  }), { workspaceName: origin.workspaceName, userEmail: "member@example.com" });
  expect(mocks.sheet?.open).toBe(false);
  expect(mocks.notify).toHaveBeenCalledWith(expect.objectContaining({ style: "SUCCESS" }));
});

test("records the verified edited index rather than the last rule", async () => {
  const original = { ...rule, uid: "saved-rule" };
  const saved = verifiedSetting();
  if (saved.value?.value.case !== "workspaceApproval") throw new Error("fixture");
  saved.value.value.value.rules.reverse();
  mocks.save.mockResolvedValueOnce(saved);
  render(<RulesSection {...props()} rules={[original]} />);
  fireEvent.click(screen.getByRole("button", { name: "common.edit" }));
  const agentSave = { draft: { ...draft, ruleIndex: 0 }, origin, isCurrent: () => true, noApprovalRequired: false };
  await act(async () => mocks.sheet?.onSave(original, agentSave));
  expect(mocks.recordReceipt.mock.calls[0]?.[2].rule.template.title).toBe("Edited and saved title");
  expect(mocks.recordReceipt.mock.calls[0]?.[0]).toBe(origin.chatId);
});

test.each(["failed", "uncertain"])("does not record or close after a %s native save", async (reason) => {
  mocks.save.mockRejectedValueOnce({ reason });
  render(<RulesSection {...props()} />);
  fireEvent.click(screen.getByRole("button", { name: "common.create" }));
  await expect(mocks.sheet?.onSave({}, { draft, origin, isCurrent: () => true, noApprovalRequired: false })).rejects.toMatchObject({ reason });
  expect(mocks.recordReceipt).not.toHaveBeenCalled();
  expect(mocks.sheet?.open).toBe(true);
  expect(mocks.notify).not.toHaveBeenCalled();
});

test.each([undefined, create(SettingSchema), create(SettingSchema, {
  value: { value: { case: "workspaceApproval", value: { rules: [] } } },
})])("omits malformed save receipts without changing a successful native save", async (saved) => {
  mocks.save.mockResolvedValueOnce(saved);
  render(<RulesSection {...props()} />);
  fireEvent.click(screen.getByRole("button", { name: "common.create" }));
  await act(async () => mocks.sheet?.onSave({}, { draft, origin, isCurrent: () => true, noApprovalRequired: false }));
  expect(mocks.recordReceipt).not.toHaveBeenCalled();
  expect(mocks.sheet?.open).toBe(false);
  expect(mocks.notify).toHaveBeenCalledWith(expect.objectContaining({ style: "SUCCESS" }));
});

test.each(["actor", "workspace"])("does not record a native save under a changed %s", async (changed) => {
  let finish!: (setting: ReturnType<typeof verifiedSetting>) => void;
  mocks.save.mockImplementationOnce(() => new Promise((resolve) => { finish = resolve; }));
  render(<RulesSection {...props()} />);
  fireEvent.click(screen.getByRole("button", { name: "common.create" }));
  let pending!: Promise<void>;
  act(() => { pending = mocks.sheet!.onSave({}, { draft, origin, isCurrent: () => true, noApprovalRequired: false }); });
  if (changed === "actor") useAppStore.getState().currentUser!.name = "users/other@example.com";
  else vi.spyOn(useAppStore.getState(), "workspaceResourceName").mockReturnValue("workspaces/other");
  await act(async () => { finish(verifiedSetting()); await pending; });
  expect(mocks.recordReceipt).not.toHaveBeenCalled();
});

test("a local receipt failure cannot turn a verified native save into failure", async () => {
  mocks.save.mockResolvedValueOnce(verifiedSetting());
  mocks.recordReceipt.mockImplementationOnce(() => { throw new Error("Local storage unavailable"); });
  render(<RulesSection {...props()} />);
  fireEvent.click(screen.getByRole("button", { name: "common.create" }));
  await act(async () => mocks.sheet?.onSave({}, { draft, origin, isCurrent: () => true, noApprovalRequired: false }));
  expect(mocks.recordReceipt).toHaveBeenCalledOnce();
  expect(mocks.sheet?.open).toBe(false);
  expect(mocks.notify).toHaveBeenCalledWith(expect.objectContaining({ style: "SUCCESS" }));
});
