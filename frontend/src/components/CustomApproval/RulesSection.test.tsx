import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { useWorkspaceApprovalSettingStore } from "@/stores/workspaceApprovalSetting";
import { ApprovalFlowSchema } from "@/types/proto-es/v1/issue_service_pb";
import { SettingSchema, SettingValueSchema, WorkspaceApprovalSetting_Rule_Source as Source, type UpdateSettingRequest } from "@/types/proto-es/v1/setting_service_pb";
import { buildWorkspaceApprovalSetting } from "@/utils/workspaceApprovalSetting";
import { RulesSection } from "./RulesSection";

const mocks = vi.hoisted(() => ({ register: vi.fn(), add: vi.fn(), update: vi.fn(), save: vi.fn(), notify: vi.fn(), persist: vi.fn(), read: vi.fn(), sheet: undefined as Record<string, any> | undefined }));
vi.mock("@/modules/agent/logic/approvalRuleDraftTarget", () => ({ registerApprovalRuleDraftOpener: mocks.register }));
vi.mock("@/modules/agent/logic/approvalRuleDraft", () => ({ assertApprovalRuleDraftContext: vi.fn() }));
vi.mock("@/stores/app", () => {
  const state = { currentUser: { name: "users/member@example.com" }, workspaceResourceName: () => "workspaces/example", setSettingByName: vi.fn() };
  return { useAppStore: Object.assign((select: (state: unknown) => unknown) => select(state), { getState: () => state }) };
});
vi.mock("@/api", () => ({ settingServiceClientConnect: { updateSetting: mocks.persist, getSetting: mocks.read } }));
vi.mock("@/stores", () => ({ pushNotification: mocks.notify }));
vi.mock("@/components/PermissionGuard", () => ({ PermissionGuard: ({ children }: any) => children, usePermissionCheck: () => [true] }));
vi.mock("./approvalDraftSave", () => ({ saveApprovalRuleDraft: mocks.save }));
vi.mock("./RuleEditSheet", () => ({ RuleEditSheet: (props: any) => { mocks.sheet = props; return props.open ? <div>{props.initialAgentDraft?.draft.title ?? "Manual rule"}</div> : null; } }));
vi.mock("./utils", () => ({ approvalSourceText: (source: Source) => Source[source], formatApprovalFlow: () => "" }));
vi.mock("react-i18next", () => ({ initReactI18next: { type: "3rdParty", init: () => {} }, useTranslation: () => ({ t: (key: string) => key }) }));

const props = () => ({ source: Source.REQUEST_ACCESS, rules: [], allowAdmin: true, hasFeature: true, onShowFeatureModal: vi.fn() });
const origin = { userName: "users/member@example.com", workspaceName: "workspaces/example", chatId: "chat", messageId: "message", draftId: "draft" };
const draft = { source: Source.REQUEST_ACCESS, title: "Agent review" };
afterEach(cleanup);
beforeEach(() => {
  vi.clearAllMocks();
  mocks.persist.mockReset();
  mocks.read.mockReset();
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
  expect(mocks.notify).not.toHaveBeenCalled();
  fireEvent.click(confirm);
  await waitFor(() => expect(screen.queryByText(rule.title)).not.toBeInTheDocument());
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  expect(screen.getByText(otherRule.title)).toBeVisible();
  expect(mocks.persist).toHaveBeenCalledTimes(2);
  await waitFor(() => expect(screen.getByRole("button", { name: "common.create" })).toHaveFocus());
});

test("verifies a lost approval delete response without writing again even after repeated failed reads", async () => {
  let committed: UpdateSettingRequest["setting"];
  mocks.persist.mockImplementationOnce(async (request: UpdateSettingRequest) => {
    committed = request.setting;
    throw new ConnectError("response lost", Code.Unavailable);
  });
  mocks.read.mockRejectedValueOnce(new ConnectError("cannot read", Code.PermissionDenied));
  mocks.read.mockRejectedValueOnce(new ConnectError("offline", Code.Unavailable));
  mocks.read.mockImplementationOnce(async () => committed);
  const { dialog, confirm } = renderConnectedRules();
  fireEvent.click(confirm);
  await within(dialog).findByText("custom-approval.delete-rule-status-unknown");
  expect(screen.getByText(rule.title)).toBeVisible();
  expect(within(dialog).queryByRole("button", { name: "common.delete" })).not.toBeInTheDocument();

  for (const attempt of [1, 2, 3]) {
    const check = within(dialog).getByRole("button", { name: "common.refresh" });
    fireEvent.click(check);
    await waitFor(() => expect(mocks.read).toHaveBeenCalledTimes(attempt));
    expect(mocks.persist).toHaveBeenCalledTimes(1);
    if (attempt < 3) {
      await waitFor(() => expect(check).toBeEnabled());
      expect(screen.getByText(rule.title)).toBeVisible();
    }
  }
  await waitFor(() => expect(screen.queryByText(rule.title)).not.toBeInTheDocument());
  expect(screen.getByText(otherRule.title)).toBeVisible();
  expect(mocks.notify).toHaveBeenCalledTimes(1);
});

test.each([false, true])("handles an authoritative saved baseline with changed=%s without replaying the delete", async (changed) => {
  const saved = await buildWorkspaceApprovalSetting({
    rules: [rule, changed ? { ...otherRule, title: "Edited rule" } : otherRule],
  });
  mocks.persist.mockRejectedValueOnce(new ConnectError("response lost", Code.Unavailable));
  mocks.persist.mockImplementationOnce(async (request: UpdateSettingRequest) => request.setting);
  mocks.read.mockResolvedValueOnce(create(SettingSchema, {
    name: "settings/WORKSPACE_APPROVAL",
    value: create(SettingValueSchema, { value: { case: "workspaceApproval", value: saved } }),
  }));
  const { dialog, confirm } = renderConnectedRules();
  fireEvent.click(confirm);
  fireEvent.click(await within(dialog).findByRole("button", { name: "common.refresh" }));
  if (changed) {
    expect(await within(dialog).findByText("custom-approval.delete-rule-status-changed")).toBeVisible();
    expect(within(dialog).queryByRole("button", { name: "common.delete" })).not.toBeInTheDocument();
  } else {
    expect(await within(dialog).findByRole("button", { name: "common.delete" })).toBeEnabled();
  }
  expect(mocks.persist).toHaveBeenCalledTimes(1);

  if (!changed) {
    fireEvent.click(within(dialog).getByRole("button", { name: "common.delete" }));
    await waitFor(() => expect(screen.queryByText(rule.title)).not.toBeInTheDocument());
    expect(mocks.persist).toHaveBeenCalledTimes(2);
  }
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
  expect(mocks.add).toHaveBeenCalledWith(rule);
  expect(mocks.save).not.toHaveBeenCalled();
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
