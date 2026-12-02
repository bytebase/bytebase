import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { getApprovalRuleEditorContext } from "@/modules/agent/logic/approvalPageContext";
import { WorkspaceApprovalSetting_Rule_Source as Source } from "@/types/proto-es/v1/setting_service_pb";
import { RuleEditSheet } from "./RuleEditSheet";

const scope = {
  userName: "users/member@example.com",
  workspaceName: "workspaces/example",
};
const identity = vi.hoisted(() => ({
  userName: "users/member@example.com",
  workspaceName: "workspaces/example",
}));
vi.mock("@/stores/app", () => ({
  useAppStore: (select: (state: unknown) => unknown) =>
    select({
      currentUser: { name: identity.userName },
      workspaceResourceName: () => identity.workspaceName,
    }),
}));
vi.mock("@/components/ExprEditor", () => ({ ExprEditor: () => null }));
vi.mock("./ApprovalStepsTable", () => ({ ApprovalStepsTable: () => null }));
vi.mock("./utils", () => ({
  approvalRuleTemplates: [],
  filterTemplatesBySource: () => [],
  getApprovalFactorList: () => [],
  getApprovalOptionConfigMap: () => new Map(),
  isApprovalFlowValid: () => false,
}));
vi.mock("@/utils", () => ({
  batchConvertCELStringToParsedExpr: vi.fn(async () => []),
  batchConvertParsedExprToCELString: vi.fn(async () => []),
}));
afterEach(cleanup);
beforeEach(() => Object.assign(identity, scope));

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
