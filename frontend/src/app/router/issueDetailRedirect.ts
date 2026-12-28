import { create } from "@bufbuild/protobuf";
import type { LoaderFunctionArgs } from "react-router";
import { issueServiceClientConnect, planServiceClientConnect } from "@/api";
import { canonicalRedirect } from "@/app/router/canonicalRedirect";
import { buildPlanDetailLegacySearch } from "@/app/router/planDetailRouteQuery";
import { shouldStayOnPlanDetailPage } from "@/lib/plan/workflow";
import { listCallOptions } from "@/stores/app/utils";
import { issueNamePrefix, projectNamePrefix } from "@/stores/modules/v1/common";
import {
  GetIssueRequestSchema,
  type Issue,
  Issue_Type,
} from "@/types/proto-es/v1/issue_service_pb";
import {
  GetPlanRequestSchema,
  type Plan,
} from "@/types/proto-es/v1/plan_service_pb";
import { extractPlanUID } from "@/utils/v1/issue/plan";

export const issuePlanDetailPath = (
  projectId: string,
  issue: Issue,
  plan: Plan | undefined,
  requestUrl: string
): string | undefined => {
  if (!issue.plan) return;
  if (
    !issue.draft &&
    (issue.type !== Issue_Type.DATABASE_CHANGE ||
      !plan ||
      !shouldStayOnPlanDetailPage(plan))
  )
    return;
  const planId = extractPlanUID(issue.plan);
  if (!planId) return;
  const query = buildPlanDetailLegacySearch(requestUrl);
  return `/projects/${projectId}/plans/${planId}${query ? `?${query}` : ""}`;
};

// Plan Detail is the canonical review surface for Draft Review Issues and
// schema/data change plans. Drafts redirect directly from their linked plan;
// submitted create-database, export, and grant issues stay on Issue Detail.
//
// For submitted DATABASE_CHANGE issues, the plan specs distinguish schema
// changes from create-database plans. Drafts do not need that fetch: their
// lifecycle and metadata always belong on the linked Plan Detail surface.
//
// A valid legacy phase remains authoritative. A generic issue URL redirects to
// the plan root so Plan Detail can derive the current lifecycle phase from its
// snapshot without a second navigation.
export async function issueDetailRedirectLoader({
  params,
  request,
}: LoaderFunctionArgs): Promise<Response | null> {
  const { projectId, issueId } = params;
  if (!projectId || !issueId || issueId.toLowerCase() === "create") {
    return null;
  }
  const options = listCallOptions({ byCaller: true });
  try {
    const issue = await issueServiceClientConnect.getIssue(
      create(GetIssueRequestSchema, {
        name: `${projectNamePrefix}${projectId}/${issueNamePrefix}${issueId}`,
      }),
      options
    );
    const plan =
      issue.plan && !issue.draft && issue.type === Issue_Type.DATABASE_CHANGE
        ? await planServiceClientConnect.getPlan(
            create(GetPlanRequestSchema, { name: issue.plan }),
            options
          )
        : undefined;
    const path = issuePlanDetailPath(projectId, issue, plan, request.url);
    return path ? canonicalRedirect(path) : null;
  } catch {
    // 404/403/network → fall through to Issue Detail, which has its own
    // not-found / permission-denied handling. Avoids turning a transient error
    // into a broken redirect.
    return null;
  }
}
