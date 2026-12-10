import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { WorkspaceApprovalSetting_Rule_Source as Source } from "@/types/proto-es/v1/setting_service_pb";
import { create } from "@bufbuild/protobuf";
import { ApprovalFlowSchema } from "@/types/proto-es/v1/issue_service_pb";
import { RulesSection } from "./RulesSection";

const mocks = vi.hoisted(() => ({ register: vi.fn(), add: vi.fn(), update: vi.fn(), save: vi.fn(), notify: vi.fn(), sheet: undefined as Record<string, any> | undefined }));
vi.mock("@/modules/agent/logic/approvalRuleDraftTarget", () => ({ registerApprovalRuleDraftOpener: mocks.register }));
vi.mock("@/modules/agent/logic/approvalRuleDraft", () => ({ assertApprovalRuleDraftContext: vi.fn() }));
vi.mock("@/stores/app", () => ({ useAppStore: (select: (state: unknown) => unknown) => select({ currentUser: { name: "users/member@example.com" }, workspaceResourceName: () => "workspaces/example" }) }));
vi.mock("@/stores/workspaceApprovalSetting", () => ({ useWorkspaceApprovalSettingStore: () => ({ addRule: mocks.add, updateRule: mocks.update }) }));
vi.mock("@/stores", () => ({ pushNotification: mocks.notify }));
vi.mock("@/components/PermissionGuard", () => ({ PermissionGuard: ({ children }: any) => children, usePermissionCheck: () => [true] }));
vi.mock("./approvalDraftSave", () => ({ saveApprovalRuleDraft: mocks.save }));
vi.mock("./RuleEditSheet", () => ({ RuleEditSheet: (props: any) => { mocks.sheet = props; return props.open ? <div>{props.initialAgentDraft?.draft.title ?? "Manual rule"}</div> : null; } }));
vi.mock("./utils", () => ({ approvalSourceText: (source: Source) => Source[source], formatApprovalFlow: () => "" }));
vi.mock("react-i18next", () => ({ useTranslation: () => ({ t: (key: string) => key }) }));

const props = () => ({ source: Source.REQUEST_ACCESS, rules: [], allowAdmin: true, hasFeature: true, onShowFeatureModal: vi.fn() });
const origin = { userName: "users/member@example.com", workspaceName: "workspaces/example", chatId: "chat", messageId: "message", draftId: "draft" };
const draft = { source: Source.REQUEST_ACCESS, title: "Agent review" };
afterEach(cleanup);
beforeEach(() => { vi.clearAllMocks(); mocks.sheet = undefined; });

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
