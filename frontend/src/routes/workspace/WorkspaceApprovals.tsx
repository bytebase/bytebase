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
import { extractProjectResourceName } from "@/utils";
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

export function WorkspaceApprovals({ memberName }: { memberName: string }) {
  const { t } = useTranslation();
  const listIssues = useAppStore((state) => state.listIssues);
  const projects = useAppStore((state) => state.projectsByName);
  const [issues, setIssues] = useState<Issue[]>([]);
  const restrictedProjects = useRestrictedPlanProjects(issues);
  const [failed, setFailed] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const [pending, setPending] = useState(false);

  useEffect(() => {
    let active = true;
    setPending(true);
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
        setIssues(issues);
        setFailed(false);
      })
      .catch((error) => {
        if (active)
          setFailed(ConnectError.from(error).code !== Code.PermissionDenied);
      })
      .finally(() => {
        if (active) setPending(false);
      });
    return () => {
      active = false;
    };
  }, [listIssues, memberName, attempt]);

  if (!issues.length && !failed) return null;
  return (
    <HomeIssueList
      title={t("landing.awaiting-approval")}
      destination={{ name: WORKSPACE_ROUTE_MY_ISSUES }}
      rows={issues.map((issue) => {
        const id = extractProjectResourceName(issue.name);
        const projectName = `projects/${id}`;
        return {
          issue,
          detail: projects[projectName]?.title || id,
          readOnly: Boolean(issue.plan) && restrictedProjects.has(projectName),
        };
      })}
    >
      {failed && (
        <Alert
          variant="error"
          description={t("landing.approval-error")}
          actions={
            <AlertActions>
              <AlertRetryButton
                disabled={pending}
                onClick={() => setAttempt((n) => n + 1)}
              >
                {t("common.retry")}
              </AlertRetryButton>
            </AlertActions>
          }
        />
      )}
    </HomeIssueList>
  );
}
