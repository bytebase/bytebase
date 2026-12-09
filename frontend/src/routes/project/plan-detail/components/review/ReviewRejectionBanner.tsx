import { create } from "@bufbuild/protobuf";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { issueServiceClientConnect } from "@/api";
import { HumanizeTs } from "@/components/HumanizeTs";
import { Alert, AlertActions } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useCurrentUser } from "@/hooks/useAppState";
import { principalLabel, usePrincipal } from "@/hooks/usePrincipal";
import { pushNotification } from "@/stores";
import {
  getIssueCommentType,
  IssueCommentType,
} from "@/stores/app/issueComment";
import { userNamePrefix } from "@/stores/modules/v1/common";
import { getTimeForPbTimestampProtoEs } from "@/types";
import { ApprovalStatus } from "@/types/proto-es/v1/common_pb";
import type { Issue, IssueComment } from "@/types/proto-es/v1/issue_service_pb";
import {
  IssueComment_Approval_Status,
  RequestIssueRequestSchema,
} from "@/types/proto-es/v1/issue_service_pb";
import { usePlanDetailContext } from "../../shell/PlanDetailContext";

function findLastRejection(comments: IssueComment[]): IssueComment | undefined {
  for (let i = comments.length - 1; i >= 0; i--) {
    const comment = comments[i];
    if (
      getIssueCommentType(comment) === IssueCommentType.APPROVAL &&
      comment.event.case === "approval" &&
      comment.event.value.status === IssueComment_Approval_Status.REJECTED
    ) {
      return comment;
    }
  }
  return undefined;
}

export function ReviewRejectionBanner({
  comments,
  issue,
}: {
  comments: IssueComment[];
  issue: Issue;
}) {
  const { t } = useTranslation();
  const page = usePlanDetailContext();
  const currentUser = useCurrentUser();
  const [reRequesting, setReRequesting] = useState(false);
  const rejection = useMemo(() => findLastRejection(comments), [comments]);
  const rejector = usePrincipal(rejection?.creator);

  if (issue.approvalStatus !== ApprovalStatus.REJECTED || !rejection) {
    return null;
  }

  const isCreator =
    issue.creator === `${userNamePrefix}${currentUser?.email ?? ""}`;

  const handleReRequest = async () => {
    if (reRequesting) return;
    try {
      setReRequesting(true);
      const response = await issueServiceClientConnect.requestIssue(
        create(RequestIssueRequestSchema, { name: issue.name })
      );
      page.patchState({ issue: response });
      await page.refreshState();
    } catch (error) {
      pushNotification({
        module: "bytebase",
        style: "CRITICAL",
        title: t("common.failed"),
        description: String(error),
      });
    } finally {
      setReRequesting(false);
    }
  };

  return (
    <Alert
      className="mx-4 mt-3 w-auto px-3 py-2"
      showIcon={false}
      variant="error"
      actions={
        isCreator && !page.readonly ? (
          <AlertActions>
            <Button
              appearance="outline"
              className="h-auto min-h-7 min-w-0 max-w-full justify-start py-1 text-left whitespace-normal wrap-anywhere"
              disabled={reRequesting}
              onClick={() => void handleReRequest()}
              size="sm"
              type="button"
            >
              {t("plan.review.rejection.re-request-review")}
            </Button>
          </AlertActions>
        ) : undefined
      }
      title={
        <span className="flex items-center gap-x-2 text-error">
          <span>
            {t("plan.review.rejection.title", {
              user: principalLabel(rejector),
            })}
          </span>
          {rejection.createTime && (
            <>
              <span className="text-error/50">·</span>
              <HumanizeTs
                className="text-xs font-normal text-error/70"
                tsMs={getTimeForPbTimestampProtoEs(rejection.createTime)}
              />
            </>
          )}
        </span>
      }
    >
      <div className="mt-1 flex flex-col gap-y-1 text-xs text-control-light">
        {rejection.comment && (
          <span className="wrap-anywhere whitespace-pre-wrap text-sm text-control">
            {rejection.comment}
          </span>
        )}
        <span>
          {t("plan.review.rejection.guidance-prefix")}{" "}
          {t("plan.review.rejection.re-request-review")}{" "}
          {t("plan.review.rejection.guidance-suffix")}
        </span>
      </div>
    </Alert>
  );
}
