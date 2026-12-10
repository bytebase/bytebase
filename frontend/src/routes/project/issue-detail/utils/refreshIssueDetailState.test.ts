// @vitest-environment node
import { create } from "@bufbuild/protobuf";
import { beforeEach, expect, test, vi } from "vitest";
import { PlanSchema } from "@/types/proto-es/v1/plan_service_pb";
import { RolloutSchema } from "@/types/proto-es/v1/rollout_service_pb";
import { refreshIssueDetailState } from "./refreshIssueDetailState";

const mocks = vi.hoisted(() => ({
  getRollout: vi.fn(),
  listAllTaskRuns: vi.fn(),
}));
vi.mock("@/api", () => ({
  issueServiceClientConnect: { getIssue: vi.fn() },
  planServiceClientConnect: {
    getPlan: async () =>
      create(PlanSchema, { name: "projects/p/plans/1", hasRollout: true }),
    getPlanCheckRun: async () => ({}),
  },
  rolloutServiceClientConnect: { getRollout: mocks.getRollout },
}));
vi.mock("@/api/taskRun", () => ({ listAllTaskRuns: mocks.listAllTaskRuns }));

beforeEach(() => {
  mocks.getRollout.mockResolvedValue(
    create(RolloutSchema, { name: "projects/p/plans/1/rollout" })
  );
  mocks.listAllTaskRuns.mockResolvedValue([]);
});

test.each(["getRollout", "listAllTaskRuns"] as const)(
  "retains issue rollout data when a task-action refresh fails to read %s",
  async (read) => {
    mocks[read].mockRejectedValueOnce(new Error("read unavailable"));
    const patchState = vi.fn();
    const page = {
      plan: create(PlanSchema, { name: "projects/p/plans/1" }),
      patchState,
    };

    await expect(
      refreshIssueDetailState(page, { requireRollout: true })
    ).rejects.toThrow("read unavailable");
    expect(patchState).not.toHaveBeenCalled();
  }
);
