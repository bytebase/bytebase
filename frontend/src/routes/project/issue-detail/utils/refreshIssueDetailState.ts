import { create } from "@bufbuild/protobuf";
import {
  issueServiceClientConnect,
  planServiceClientConnect,
  rolloutServiceClientConnect,
} from "@/api";
import { listAllTaskRuns } from "@/api/taskRun";
import { GetIssueRequestSchema } from "@/types/proto-es/v1/issue_service_pb";
import {
  GetPlanCheckRunRequestSchema,
  GetPlanRequestSchema,
  type PlanCheckRun,
} from "@/types/proto-es/v1/plan_service_pb";
import { GetRolloutRequestSchema } from "@/types/proto-es/v1/rollout_service_pb";
import { UNKNOWN_PLAN_NAME } from "@/types/v1/issue/plan";
import { getRolloutFromPlan } from "@/utils";
import type { IssueDetailPageState } from "../hooks/useIssueDetailPage";

export async function refreshIssueDetailState(
  page: Pick<IssueDetailPageState, "issue" | "patchState" | "plan">,
  { requireRollout = false } = {}
) {
  // Issues without a plan (e.g., access/role grants) use an UNKNOWN placeholder.
  // Fetching it would hit "project -1 not found" — refresh only the issue instead.
  if (!page.plan?.name || page.plan.name === UNKNOWN_PLAN_NAME) {
    if (requireRollout) throw new Error("Rollout not found");
    if (!page.issue?.name) {
      return;
    }
    const issueResult = await issueServiceClientConnect
      .getIssue(
        create(GetIssueRequestSchema, {
          name: page.issue.name,
        })
      )
      .catch(() => undefined);
    page.patchState({ issue: issueResult });
    return;
  }

  const nextPlan = await planServiceClientConnect.getPlan(
    create(GetPlanRequestSchema, {
      name: page.plan.name,
    })
  );

  if (requireRollout && !nextPlan.hasRollout)
    throw new Error("Rollout not found");

  const tolerateReadFailure = (error: unknown) => {
    if (requireRollout) throw error;
    return undefined;
  };
  const [issueResult, planCheckRunResult, rolloutResult] = await Promise.all([
    page.issue?.name
      ? issueServiceClientConnect
          .getIssue(
            create(GetIssueRequestSchema, {
              name: page.issue.name,
            })
          )
          .catch(() => undefined)
      : Promise.resolve(undefined),
    planServiceClientConnect
      .getPlanCheckRun(
        create(GetPlanCheckRunRequestSchema, {
          name: `${page.plan.name}/planCheckRun`,
        })
      )
      .then((result) => [result] as PlanCheckRun[])
      .catch(() => []),
    nextPlan.hasRollout
      ? rolloutServiceClientConnect
          .getRollout(
            create(GetRolloutRequestSchema, {
              name: getRolloutFromPlan(nextPlan.name),
            })
          )
          .catch(tolerateReadFailure)
      : Promise.resolve(undefined),
  ]);

  const nextTaskRuns =
    rolloutResult !== undefined
      ? await listAllTaskRuns(`${rolloutResult.name}/stages/-/tasks/-`).catch(
          (error) => tolerateReadFailure(error) ?? []
        )
      : [];

  page.patchState({
    ...(!requireRollout || issueResult ? { issue: issueResult } : {}),
    plan: nextPlan,
    planCheckRuns: planCheckRunResult,
    rollout: rolloutResult,
    taskRuns: nextTaskRuns,
  });
}
