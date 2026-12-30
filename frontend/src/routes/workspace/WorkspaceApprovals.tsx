import { Code, ConnectError } from "@connectrpc/connect";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { WORKSPACE_ROUTE_MY_ISSUES } from "@/app/router/handles";
import { HomeIssueList } from "@/components/HomeIssueList";
import { Alert, AlertActions, AlertRetryButton } from "@/components/ui/alert";
import { useAppStore } from "@/stores/app";
import { ApprovalStatus, IssueStatus } from "@/types/proto-es/v1/common_pb";
import type { Issue } from "@/types/proto-es/v1/issue_service_pb";
import { extractProjectResourceName } from "@/utils";

export function WorkspaceApprovals({ memberName }: { memberName: string }) {
  const { t } = useTranslation();
  const listIssues = useAppStore((state) => state.listIssues);
  const projects = useAppStore((state) => state.projectsByName);
  const [issues, setIssues] = useState<Issue[]>([]);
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
        return { issue, detail: projects[`projects/${id}`]?.title || id };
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
