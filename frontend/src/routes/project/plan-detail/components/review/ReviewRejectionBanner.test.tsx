import { create } from "@bufbuild/protobuf";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { ApprovalStatus } from "@/types/proto-es/v1/common_pb";
import { IssueComment_Approval_Status, IssueCommentSchema, IssueSchema } from "@/types/proto-es/v1/issue_service_pb";
import { ReviewRejectionBanner } from "./ReviewRejectionBanner";

const mocks = vi.hoisted(() => ({ readonly: false, request: vi.fn(), patch: vi.fn(), refresh: vi.fn() }));
vi.mock("@/api", () => ({ issueServiceClientConnect: { requestIssue: mocks.request } }));
vi.mock("@/hooks/useAppState", () => ({ useCurrentUser: () => ({ email: "member@example.com" }) }));
vi.mock("@/hooks/usePrincipal", () => ({ usePrincipal: () => ({}), principalLabel: () => "Reviewer" }));
vi.mock("../../shell/PlanDetailContext", () => ({ usePlanDetailContext: () => ({ readonly: mocks.readonly, patchState: mocks.patch, refreshState: mocks.refresh }) }));
vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => {
    const labels: Record<string, string> = {
      "plan.review.rejection.guidance-prefix": "Update your changes to address the feedback, or",
      "plan.review.rejection.re-request-review": "re-request review",
      "plan.review.rejection.guidance-suffix": "without changes",
    };
    return labels[key] ?? key;
  } }),
}));

const comment = create(IssueCommentSchema, { creator: "users/reviewer@example.com", comment: "Please revise the database change.", event: { case: "approval", value: { status: IssueComment_Approval_Status.REJECTED } } });
const issue = create(IssueSchema, { name: "projects/example/issues/1", creator: "users/member@example.com", approvalStatus: ApprovalStatus.REJECTED });
beforeEach(() => { mocks.readonly = false; mocks.request.mockResolvedValue(issue); mocks.refresh.mockResolvedValue(undefined); });
afterEach(() => { cleanup(); vi.clearAllMocks(); });

test("places a compact re-request command below complete rejection guidance", async () => {
  render(<ReviewRejectionBanner comments={[comment]} issue={issue} />);
  const action = screen.getByRole("button", { name: "re-request review" });
  expect(action).toHaveClass("h-auto", "min-h-7", "px-2", "text-xs", "leading-4", "border-control-border", "min-w-0", "max-w-full", "whitespace-normal", "wrap-anywhere", "text-left");
  const actions = action.closest('[data-slot="alert-actions"]');
  expect(actions).toHaveClass("mt-3", "justify-start", "gap-2");
  expect(actions?.parentElement).toHaveAttribute("data-slot", "alert-footer");
  expect(actions?.closest('[role="alert"]')).toContainElement(action);
  expect(screen.getByRole("alert")).toHaveClass("px-4", "py-3", "text-sm");
  expect(screen.getByRole("alert").querySelector(":scope > svg")).toHaveClass("size-5", "lucide-circle-alert");
  expect(actions).not.toContainElement(screen.getByText("Update your changes to address the feedback, or re-request review without changes"));
  expect(screen.getAllByText("Update your changes to address the feedback, or re-request review without changes")).toHaveLength(1);
  expect(action).not.toHaveTextContent("without changes");
  fireEvent.click(action);
  await waitFor(() => expect(mocks.request).toHaveBeenCalledWith(expect.objectContaining({ name: issue.name })));
  await waitFor(() => expect(mocks.refresh).toHaveBeenCalledOnce());
  expect(mocks.patch).toHaveBeenCalledWith({ issue });
});

test.each(["readonly", "other creator"])("keeps the re-request command unavailable for %s", mode => {
  mocks.readonly = mode === "readonly";
  const selected = mode === "other creator" ? create(IssueSchema, { ...issue, creator: "users/other@example.com" }) : issue;
  render(<ReviewRejectionBanner comments={[comment]} issue={selected} />);
  expect(screen.queryByRole("button")).toBeNull();
  expect(screen.getByRole("alert").querySelector('[data-slot="alert-footer"]')).toBeNull();
  expect(screen.getByRole("alert")).toHaveTextContent("re-request review without changes");
});

test("keeps the re-request command disabled while its request is pending", async () => {
  let finish!: (value: typeof issue) => void;
  mocks.request.mockReturnValueOnce(new Promise(resolve => { finish = resolve; }));
  render(<ReviewRejectionBanner comments={[comment]} issue={issue} />);
  const action = screen.getByRole("button", { name: "re-request review" });
  fireEvent.click(action);
  expect(action).toBeDisabled();
  fireEvent.click(action);
  expect(mocks.request).toHaveBeenCalledOnce();
  finish(issue);
  await waitFor(() => expect(action).toBeEnabled());
});
