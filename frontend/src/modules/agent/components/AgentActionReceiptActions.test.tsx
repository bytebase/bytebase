import { create } from "@bufbuild/protobuf";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { AccessGrant_Status, AccessGrantSchema } from "@/types/proto-es/v1/access_grant_service_pb";
import { MaskingRulePolicy_MaskingRuleSchema } from "@/types/proto-es/v1/org_policy_service_pb";
import { createAccessGrantActionReceipt, createMaskingRuleActionReceipt } from "../logic/actionReceipt";
import type { AgentActionObservation, AgentActionReceipt } from "../logic/types";
import { AgentActionReceiptActions } from "./AgentActionReceiptActions";

const mocks = vi.hoisted(() => ({check: vi.fn(), record: vi.fn(), agent: {} as Record<string, unknown>, app: {} as Record<string, unknown>}));
vi.mock("react-i18next", () => ({initReactI18next: {type: "3rdParty", init: () => {}}, useTranslation: () => ({t: (key: string) => key})}));
vi.mock("../logic/actionReceiptStatus", () => ({checkActionReceiptStatus: mocks.check}));
vi.mock("../store/agent", () => {
  const useAgentStore = <T,>(selector: (state: typeof mocks.agent) => T) => selector(mocks.agent);
  useAgentStore.getState = () => mocks.agent;
  return {useAgentStore};
});
vi.mock("@/stores/app", () => {
  const useAppStore = <T,>(selector: (state: typeof mocks.app) => T) => selector(mocks.app);
  useAppStore.getState = () => mocks.app;
  return {useAppStore};
});
const receipt = createMaskingRuleActionReceipt("workspaces/demo/policies/MASKING_RULE", create(MaskingRulePolicy_MaskingRuleSchema, {id: "rule-1", semanticType: "ssn", condition: {title: "Saved title", expression: "true"}}), "draft-1", 100)!;
beforeEach(() => {
  vi.clearAllMocks();
  const message = {id: "message-1", metadata: {actions: [{kind: "draft-masking-rule", draftId: "draft-1"}], actionReceipts: [receipt]}};
  mocks.agent = {workspaceName: "workspaces/demo", userEmail: "member@example.com", chats: [{id: "chat-1", workspaceName: "workspaces/demo"}], messagesByChatId: {"chat-1": [message]}, getChat: () => mocks.agent.chats && (mocks.agent.chats as object[])[0], captureApiScope: () => () => true, recordActionObservation: mocks.record};
  mocks.app = {workspace: {name: "workspaces/demo"}, currentUser: {workspace: "workspaces/demo", email: "member@example.com"}};
  mocks.record.mockReturnValue(message);
  mocks.check.mockResolvedValue({status: "CHANGED", observedAt: 200} satisfies AgentActionObservation);
});
afterEach(cleanup);
const show = (value: AgentActionReceipt = receipt) => render(<AgentActionReceiptActions chatId="chat-1" messageId="message-1" receipt={value} />);
const clickCheck = () => fireEvent.click(screen.getByRole("button", {name: "agent.submitted-access-grant.check-status"}));

test("renders a native approval save as passive title and time without resource or status actions", () => {
  const approval: AgentActionReceipt = { kind: "approval-rule", workspaceName: "workspaces/demo", draftId: "approval-draft", savedAt: 100, rule: { condition: { expression: "true" }, template: { title: "Saved approval title" } } };
  const source = { id: "message-1", metadata: { actions: [{ kind: "draft-approval-rule", draftId: "approval-draft" }], actionReceipts: [approval] } };
  mocks.agent.messagesByChatId = { "chat-1": [source] };
  const { container } = show(approval);
  expect(screen.getByText("Saved approval title")).toBeInTheDocument();
  expect(container.querySelector('[data-agent-action-status="SAVED"]')).toHaveTextContent("agent.action-receipt.saved");
  expect(container.textContent).toContain("agent.submitted-access-grant.observed-at");
  expect(screen.queryByRole("button")).toBeNull();
  expect(screen.queryByRole("link")).toBeNull();
  expect(mocks.check).not.toHaveBeenCalled();
  expect(mocks.record).not.toHaveBeenCalled();
});

test.each([
  ["masking-rule", "SAVED", "text-success", "circle-check"],
  ["masking-rule", "MATCHING", "text-success", "circle-check"],
  ["masking-rule", "CHANGED", "text-warning", "circle-alert"],
  ["masking-rule", "NOT_FOUND", "text-warning", "circle-alert"],
  ["access-grant", "ACTIVE", "text-success", "circle-check"],
  ["access-grant", "PENDING", "text-warning", "circle-alert"],
  ["access-grant", "EXPIRED", "text-control", "circle"],
  ["access-grant", "REVOKED", "text-error", "circle-x"],
  ["access-grant", "REJECTED", "text-error", "circle-x"],
  ["access-grant", "CANCELED", "text-control", "circle"],
] as const)("renders %s %s as a passive status stamp distinct from actions", (kind, status, color, icon) => {
  const source = kind === "masking-rule" ? receipt : createAccessGrantActionReceipt(create(AccessGrantSchema, {
    name: "projects/example/accessGrants/1", creator: "users/member@example.com", query: "SELECT 1", targets: ["instances/example/databases/test"],
    status: status === "REVOKED" ? AccessGrant_Status.REVOKED : status === "ACTIVE" || status === "EXPIRED" ? AccessGrant_Status.ACTIVE : AccessGrant_Status.PENDING,
    expiration: status === "EXPIRED" ? { case: "expireTime", value: { seconds: 1n } } : undefined,
  }), 100)!;
  const observation: AgentActionObservation = { status, observedAt: 200 };
  if (status === "REJECTED") observation.issue = { approvalStatus: "REJECTED" };
  if (status === "CANCELED") observation.issue = { status: "CANCELED" };
  const { container } = show({ ...source, observation });
  const stamp = container.querySelector(`[data-agent-action-status="${status}"]`)!;
  expect(stamp.tagName).toBe("SPAN");
  expect(stamp).toHaveClass("rounded-full", "text-xs", color);
  expect(stamp).not.toHaveClass("rounded-xs", "cursor-pointer");
  expect(stamp).not.toHaveAttribute("tabindex");
  expect(stamp).not.toHaveAttribute("role", "button");
  expect(stamp.closest("button, a")).toBeNull();
  expect(stamp.querySelector(`svg.lucide-${icon}`)).toHaveAttribute("aria-hidden", "true");
  expect(stamp.parentElement).toHaveAttribute("aria-live", "polite");
  expect(stamp.parentElement).toHaveTextContent("agent.submitted-access-grant.observed-at");
  expect(screen.getAllByRole("button")).toHaveLength(2);
  expect(mocks.check).not.toHaveBeenCalled();
});

test("uses one filled primary and an equally sized transparent secondary command", () => {
  const { container } = show();
  const open = container.querySelector("[data-agent-action-open-receipt]")!;
  const check = container.querySelector("[data-agent-action-check-receipt]")!;
  expect(open).toHaveClass("bg-accent/10", "text-accent");
  expect(check).toHaveClass("border", "bg-transparent", "text-control");
  expect(check).not.toHaveClass("bg-control-bg", "text-accent", "hover:underline");
  for (const action of [open, check]) {
    expect(action).toHaveClass("h-auto", "min-h-7", "px-2", "py-1", "text-xs", "leading-4", "gap-1.5");
    expect(action).not.toHaveClass("h-7", "min-h-8", "text-compact", "truncate");
  }
  expect(check.lastElementChild).toHaveClass("lucide-refresh-cw", "shrink-0");
  expect(check.lastElementChild).toHaveAttribute("width", "14");
  expect(check.lastElementChild).toHaveAttribute("height", "14");
  expect(open.parentElement).toBe(check.parentElement);
  expect(open.parentElement).toHaveAttribute("data-agent-action-group");
  expect(open.parentElement).toHaveClass("justify-start", "w-full", "min-w-0", "flex-wrap", "gap-2");
  expect(open.parentElement?.parentElement?.lastElementChild).toBe(open.parentElement);
  expect(open.parentElement).not.toHaveClass("-ml-2");
  expect(open.parentElement?.querySelectorAll("[data-agent-primary-action]")).toHaveLength(1);
});

test("shows saved outcome without polling and records only an explicit status check", async () => {
  show();
  expect(screen.getByText("Saved title")).toBeDefined();
  expect(screen.getByText("agent.action-receipt.saved")).toBeDefined();
  expect(mocks.check).not.toHaveBeenCalled();
  await act(async () => clickCheck());
  expect(mocks.check).toHaveBeenCalledExactlyOnceWith(receipt, expect.any(Function));
  expect(mocks.record).toHaveBeenCalledOnce();
  expect(screen.getByText("agent.action-receipt.changed")).toBeDefined();
});

test("keeps the save receipt when checking is unavailable", async () => {
  mocks.check.mockRejectedValue(new Error("permission denied"));
  show();
  await act(async () => clickCheck());
  expect(mocks.record.mock.calls[0]?.[3]).toMatchObject({status: "UNAVAILABLE"});
  expect(screen.getByRole("alert").textContent).toBe("agent.action-receipt.status-unavailable");
  expect(screen.getByRole("alert")).toHaveClass("text-main");
  expect(screen.getByRole("alert")).toHaveClass("border-warning/40", "bg-warning/10", "px-4", "py-3");
  expect(screen.getByRole("alert")).not.toHaveClass("text-warning", "text-error", "border-0", "bg-transparent");
  expect(screen.getByRole("alert").querySelector("button")).toBeNull();
  expect(screen.getByRole("button", { name: "agent.submitted-access-grant.check-status" }).closest("[data-agent-action-group]")?.previousElementSibling).toBe(screen.getByRole("alert"));
  expect(receipt.observation).toBeUndefined();
  expect(mocks.check).toHaveBeenCalledOnce();
});

test("discards checks after the source owner changes or unmounts", async () => {
  let resolve: ((value: AgentActionObservation) => void) | undefined;
  mocks.check.mockImplementation(() => new Promise((done) => {resolve = done;}));
  const {unmount} = show();
  clickCheck();
  unmount();
  await act(async () => resolve?.({status: "CHANGED", observedAt: 200}));
  expect(mocks.record).not.toHaveBeenCalled();
});
