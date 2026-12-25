import { Info } from "lucide-react";
import { useTranslation } from "react-i18next";
import { IssueRisk } from "@/components/IssueRisk";
import { Tooltip } from "@/components/ui/tooltip";
import type { Issue } from "@/types/proto-es/v1/issue_service_pb";
import { extractIssueUID } from "@/utils/v1/issue/issue";

// The Review advance (Comment / Approve / Reject) lives in the page header's
// lifecycle slot now (BYT-9722), so this section header is title + metadata only
// — no duplicate Review action.
export function PlanReviewSectionHeader({ issue }: { issue: Issue }) {
  const { t } = useTranslation();
  const issueUID = extractIssueUID(issue.name);

  return (
    <div className="flex flex-col gap-y-1.5 px-4 pt-3 sm:flex-row sm:items-center sm:gap-x-2 sm:gap-y-0">
      <div className="flex shrink-0 items-center gap-x-1">
        <h3 className="text-base font-semibold text-main">
          {t("issue.approval-flow.self")}
        </h3>
        {issue.approvalTemplate?.title?.trim() && (
          <Tooltip
            content={issue.approvalTemplate.title.trim()}
            render={
              <span
                role="img"
                aria-label={issue.approvalTemplate.title.trim()}
                tabIndex={0}
                className="inline-flex cursor-help rounded-xs focus-visible:ring-2 focus-visible:ring-indicator"
              />
            }
          >
            <Info aria-hidden="true" className="size-3.5 text-control-light" />
          </Tooltip>
        )}
      </div>
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1.5">
        <IssueRisk presentation="review" riskLevel={issue.riskLevel} />
        {/* Static label, not a link: for change plans the issue route redirects
            back to this Plan Detail page (BYT-9721), so a link would be a no-op. */}
        <span className="inline-flex shrink-0 items-center rounded-xs border px-1.5 py-0.5 text-xs text-control">
          {t("common.issue")} #{issueUID}
        </span>
      </div>
    </div>
  );
}
