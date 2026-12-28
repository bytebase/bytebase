import { Code, ConnectError } from "@connectrpc/connect";
import { expect, test, vi } from "vitest";
import { useSQLReviewStore } from "./sqlReview";

const app = vi.hoisted(() => ({
  upsertPolicy: vi.fn(),
  deletePolicy: vi.fn(),
  fetchPolicyByParentAndType: vi.fn(),
}));
vi.mock("@/stores/app", () => ({ useAppStore: { getState: () => app } }));
vi.mock("@/api", () => ({ reviewConfigServiceClientConnect: {} }));
test("a binding change only writes the selected project, even when both rules are shared", async () => {
  const project = "projects/demo";
  const current = {
    id: "reviewConfigs/a",
    name: "A",
    enforce: true,
    ruleList: [],
    resources: [project, "projects/old"],
  };
  const next = {
    ...current,
    id: "reviewConfigs/b",
    resources: ["projects/new"],
  };
  useSQLReviewStore.setState({ reviewPolicyList: [current, next] });
  app.upsertPolicy.mockRejectedValueOnce(
    new ConnectError("lost", Code.Unavailable)
  );
  app.fetchPolicyByParentAndType.mockResolvedValueOnce({
    policy: {
      case: "tagPolicy",
      value: { tags: { "bb.tag.review_config": next.id } },
    },
  });
  await useSQLReviewStore.getState().setProjectReview(project, next.id);
  expect(app.upsertPolicy).toHaveBeenCalledExactlyOnceWith(
    expect.objectContaining({ parentPath: project, report: { byCaller: true } })
  );
  expect(app.deletePolicy).not.toHaveBeenCalled();
  expect(
    useSQLReviewStore.getState().reviewPolicyList.map((rule) => rule.resources)
  ).toEqual([["projects/old"], ["projects/new", project]]);
  await useSQLReviewStore.getState().setProjectReview(project);
  expect(app.deletePolicy).toHaveBeenCalledExactlyOnceWith(
    "projects/demo/policies/tag",
    { byCaller: true }
  );
  expect(
    useSQLReviewStore.getState().getReviewPolicyByResouce(project)
  ).toBeUndefined();
});
