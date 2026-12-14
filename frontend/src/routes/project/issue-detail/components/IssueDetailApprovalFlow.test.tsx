import { create } from "@bufbuild/protobuf";
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { ApprovalStatus } from "@/types/proto-es/v1/common_pb";
import { IssueSchema } from "@/types/proto-es/v1/issue_service_pb";
import { IssueDetailApprovalFlow } from "./IssueDetailApprovalFlow";

const mocks = vi.hoisted(() => ({ page: undefined as unknown }));
vi.mock("react-i18next", () => ({ initReactI18next: { type: "3rdParty", init: () => {} }, useTranslation: () => ({ t: (key: string) => key }) }));
vi.mock("@/api", () => ({ issueServiceClientConnect: {} }));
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
