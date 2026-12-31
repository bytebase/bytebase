import { Code, ConnectError } from "@connectrpc/connect";
import { useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { useShallow } from "zustand/react/shallow";
import { WORKSPACE_ROUTE_MY_ISSUES } from "@/app/router/handles";
import { HomeIssueList } from "@/components/HomeIssueList";
import { Alert, AlertActions, AlertRetryButton } from "@/components/ui/alert";
import { useAppStore } from "@/stores/app";
import { ApprovalStatus, IssueStatus } from "@/types/proto-es/v1/common_pb";
import type { Issue } from "@/types/proto-es/v1/issue_service_pb";
import {
  buildSearchTextBySearchParams,
  extractProjectResourceName,
} from "@/utils";
import { PLAN_DETAIL_PERMISSIONS } from "@/utils/iam/permission-utils";

function useRestrictedPlanProjects(issues: Issue[]) {
  const planProjects = useMemo(
    () =>
      new Set(
        issues
          .filter((issue) => issue.plan)
          .map((issue) => `projects/${extractProjectResourceName(issue.name)}`)
      ),
    [issues]
  );
  const workspaceAccess = useAppStore(
    (state) =>
      planProjects.size > 0 &&
      PLAN_DETAIL_PERMISSIONS.every((p) => state.hasWorkspacePermission(p))
  );
  const loadPolicy = useAppStore((state) => state.loadProjectIamPolicy);
  // Workspace Home doesn't pass through ProjectRouteGate to load these policies.
  useEffect(() => {
    if (workspaceAccess) return;
    for (const name of planProjects) {
      void loadPolicy(name, true).catch(() => undefined);
    }
  }, [loadPolicy, planProjects, workspaceAccess]);

  return useAppStore(
    useShallow((state) => {
      const restricted = new Set<string>();
      if (workspaceAccess) return restricted;
      for (const name of planProjects) {
        const project = state.projectsByName[name];
        if (
          !project ||
          PLAN_DETAIL_PERMISSIONS.some(
            (p) => !state.hasProjectPermission(project, p)
          )
        ) {
          restricted.add(name);
        }
      }
      return restricted;
    })
  );
}

function isOpenIssue(issue: Issue) {
  return (
    issue.status !== IssueStatus.DONE && issue.status !== IssueStatus.CANCELED
  );
}

export function WorkspaceIssuePreviews({
  memberName,
  memberEmail,
}: {
  memberName: string;
  memberEmail?: string;
}) {
  const { t } = useTranslation();
  const listIssues = useAppStore((state) => state.listIssues);
  const projects = useAppStore((state) => state.projectsByName);

  const [approvals, setApprovals] = useState<Issue[]>([]);
  const [approvalsResolved, setApprovalsResolved] = useState(false);
  const [approvalsFailed, setApprovalsFailed] = useState(false);
  const [approvalsPending, setApprovalsPending] = useState(false);
  const [approvalAttempt, setApprovalAttempt] = useState(0);

  const [created, setCreated] = useState<Issue[]>([]);
  const [createdFailed, setCreatedFailed] = useState(false);
  const [createdPending, setCreatedPending] = useState(false);
  const [createdAttempt, setCreatedAttempt] = useState(0);

  useEffect(() => {
    let active = true;
    setApprovalsPending(true);
    void listIssues({
      report: { byCaller: true },
      find: {
        project: "projects/-",
        query: "",
        currentApprover: memberName,
        approvalStatus: ApprovalStatus.PENDING,
        statusList: [IssueStatus.OPEN],
        orderBy: "update_time desc",
      },
      pageSize: 3,
    })
      .then(({ issues }) => {
        if (!active) return;
        setApprovals(issues);
        setApprovalsFailed(false);
      })
      .catch((error) => {
        if (active) {
          setApprovalsFailed(
            ConnectError.from(error).code !== Code.PermissionDenied
          );
        }
      })
      .finally(() => {
        if (active) {
          setApprovalsPending(false);
          setApprovalsResolved(true);
        }
      });
    return () => {
      active = false;
    };
  }, [listIssues, memberName, approvalAttempt]);

  useEffect(() => {
    let active = true;
    setCreatedPending(true);
    void listIssues({
      report: { byCaller: true },
      find: {
        project: "projects/-",
        query: "",
        creator: memberName,
        statusList: [IssueStatus.OPEN],
        orderBy: "update_time desc",
      },
      pageSize: 6,
    })
      .then(({ issues }) => {
        if (!active) return;
        setCreated(issues);
        setCreatedFailed(false);
      })
      .catch((error) => {
        if (active) {
          setCreatedFailed(
            ConnectError.from(error).code !== Code.PermissionDenied
          );
        }
      })
      .finally(() => {
        if (active) setCreatedPending(false);
      });
    return () => {
      active = false;
    };
  }, [listIssues, memberName, createdAttempt]);

  const approvalIssues = useMemo(
    () => approvals.filter(isOpenIssue).slice(0, 3),
    [approvals]
  );
  const createdIssues = useMemo(() => {
    if (!approvalsResolved) return [];
    const approvalNames = new Set(approvalIssues.map((issue) => issue.name));
    return created
      .filter((issue) => isOpenIssue(issue) && !approvalNames.has(issue.name))
      .slice(0, 3);
  }, [approvalIssues, approvalsResolved, created]);

  const visibleIssues = useMemo(
    () => [...approvalIssues, ...createdIssues],
    [approvalIssues, createdIssues]
  );
  const restrictedProjects = useRestrictedPlanProjects(visibleIssues);

  const toRows = (issues: Issue[]) =>
    issues.map((issue) => {
      const id = extractProjectResourceName(issue.name);
      const projectName = `projects/${id}`;
      return {
        issue,
        detail: projects[projectName]?.title || id,
        readOnly: Boolean(issue.plan) && restrictedProjects.has(projectName),
      };
    });

  const showApprovals = approvalIssues.length > 0 || approvalsFailed;
  const showCreated = createdIssues.length > 0 || createdFailed;

  if (!showApprovals && !showCreated) return null;

  const createdDestination =
    createdIssues.length > 0 && memberEmail
      ? {
          name: WORKSPACE_ROUTE_MY_ISSUES,
          query: {
            q: buildSearchTextBySearchParams({
              query: "",
              scopes: [
                { id: "status", value: IssueStatus[IssueStatus.OPEN] },
                { id: "creator", value: memberEmail },
              ],
            }),
          },
        }
      : undefined;

  return (
    <>
      {showApprovals && (
        <HomeIssueList
          title={t("landing.awaiting-approval")}
          destination={
            approvalIssues.length > 0
              ? { name: WORKSPACE_ROUTE_MY_ISSUES }
              : undefined
          }
          rows={toRows(approvalIssues)}
        >
          {approvalsFailed && (
            <Alert
              variant="error"
              description={t("landing.approval-error")}
              actions={
                <AlertActions>
                  <AlertRetryButton
                    disabled={approvalsPending}
                    onClick={() => setApprovalAttempt((n) => n + 1)}
                  >
                    {t("common.retry")}
                  </AlertRetryButton>
                </AlertActions>
              }
            />
          )}
        </HomeIssueList>
      )}
      {showCreated && (
        <HomeIssueList
          title={t("landing.created-issues")}
          destination={createdDestination}
          rows={toRows(createdIssues)}
        >
          {createdFailed && (
            <Alert
              variant="error"
              description={t("landing.created-error")}
              actions={
                <AlertActions>
                  <AlertRetryButton
                    disabled={createdPending}
                    onClick={() => setCreatedAttempt((n) => n + 1)}
                  >
                    {t("common.retry")}
                  </AlertRetryButton>
                </AlertActions>
              }
            />
          )}
        </HomeIssueList>
      )}
    </>
  );
}
