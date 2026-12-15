import { create } from "@bufbuild/protobuf";
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { ApprovalStatus } from "@/types/proto-es/v1/common_pb";
import { IssueSchema } from "@/types/proto-es/v1/issue_service_pb";
import { IssueDetailApprovalFlow } from "./IssueDetailApprovalFlow";

const mocks = vi.hoisted(() => ({ page: undefined as unknown, retryIssueApproval: vi.fn() }));
vi.mock("react-i18next", () => ({ initReactI18next: { type: "3rdParty", init: () => {} }, useTranslation: () => ({ t: (key: string) => key }) }));
vi.mock("@/api", () => ({ issueServiceClientConnect: { retryIssueApproval: mocks.retryIssueApproval } }));
vi.mock("@/components/FeatureBadge", () => ({ FeatureBadge: () => null }));
vi.mock("@/hooks/useAppState", () => ({ useCurrentUser: () => ({ email: "owner@example.com" }) }));
vi.mock("@/hooks/useProjectByName", () => ({ useProjectByName: () => ({ allowSelfApproval: false }) }));
vi.mock("@/hooks/usePrincipal", () => ({ principalLabel: () => "Owner", usePrincipal: () => undefined }));
vi.mock("@/lib/role", () => ({ displayRoleTitleFromList: () => "Reviewer" }));
vi.mock("@/stores", () => ({ pushNotification: vi.fn() }));
vi.mock("@/stores/app", () => {
  const state = { roleList: [], projectsByName: {}, loadProjectIamPolicy: async () => {}, getOrFetchProjectByName: async () => {} };
  return { useAppStore: Object.assign((selector: (state: unknown) => unknown) => selector(state), { getState: () => state }) };
});
vi.mock("../../useApprovalCandidates", () => ({ useApprovalCandidates: () => ({ candidates: [], isCurrentUserRoleMember: true }) }));
vi.mock("../context/IssueDetailContext", () => ({ useIssueDetailContext: () => mocks.page }));
afterEach(cleanup);

test("keeps approval generation retry inside the status alert while pending", async () => {
  const issue = create(IssueSchema, { name: "projects/p/issues/12", approvalStatus: ApprovalStatus.CHECKING });
  const patchState = vi.fn();
  mocks.page = { projectId: "p", issue, patchState };
  const pending = Promise.withResolvers<typeof issue>();
  mocks.retryIssueApproval.mockReturnValueOnce(pending.promise);
  render(<IssueDetailApprovalFlow />);

  const status = screen.getByRole("status");
  expect(status).toHaveClass("bg-info/10", "border-info/40");
  expect(status).toHaveTextContent("custom-approval.issue-review.generating-approval-flow");
  const retry = within(status).getByRole("button", { name: "custom-approval.issue-review.retry-approval-finding" });
  expect(retry.closest('[data-slot="alert-actions"]')).not.toBeNull();
  fireEvent.click(retry);
  expect(retry).toBeDisabled();
  expect(retry).toHaveAttribute("aria-busy", "true");
  expect(mocks.retryIssueApproval).toHaveBeenCalledWith(expect.objectContaining({ name: issue.name }));

  const updated = create(IssueSchema, { name: issue.name, approvalStatus: ApprovalStatus.PENDING });
  await act(async () => pending.resolve(updated));
  expect(patchState).toHaveBeenCalledWith({ issue: updated });
  expect(retry).toBeEnabled();
});

test("shows self-approval policy guidance as a neutral shared warning", async () => {
  mocks.page = {
    projectId: "p",
    readonly: false,
    issue: create(IssueSchema, { creator: "users/owner@example.com", approvalStatus: ApprovalStatus.PENDING, approvalTemplate: { flow: { roles: ["roles/reviewer"] } } }),
  };
  render(<IssueDetailApprovalFlow />);
  const warning = await screen.findByRole("alert");
  expect(warning).toHaveTextContent("custom-approval.issue-review.self-approval-not-allowed");
  expect(warning).toHaveClass("text-main", "text-sm", "leading-5", "px-4", "py-3");
  expect(warning).not.toHaveClass("text-warning");
  expect(warning.querySelectorAll("svg")).toHaveLength(1);
});
