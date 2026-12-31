import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { HumanizeTs } from "@/components/HumanizeTs";
import { IssueStatusIcon } from "@/components/IssueStatusIcon";
import { cn } from "@/lib/utils";
import { useAppStore } from "@/stores/app";
import { getTimeForPbTimestampProtoEs, unknownUser } from "@/types";
import { IssueStatus } from "@/types/proto-es/v1/common_pb";
import type { Issue } from "@/types/proto-es/v1/issue_service_pb";
import type { User } from "@/types/proto-es/v1/user_service_pb";
import { extractIssueUID } from "@/utils";

interface IssueSummaryProps {
  issue: Issue;
  titleContent?: ReactNode;
  titleTrailing?: ReactNode;
  renderCreator?: (creator: User) => ReactNode;
  metadataLeading?: ReactNode;
  metadataTrailing?: ReactNode;
  compact?: boolean;
  timeTooltip?: boolean;
}

export function IssueSummary({
  issue,
  titleContent,
  titleTrailing,
  renderCreator,
  metadataLeading,
  metadataTrailing,
  compact = false,
  timeTooltip = false,
}: IssueSummaryProps) {
  const { t } = useTranslation();
  const creatorUser = useAppStore((state) =>
    state.getUserByIdentifier(issue.creator)
  );
  const creator = creatorUser || unknownUser(issue.creator);
  const createTimeMs = getTimeForPbTimestampProtoEs(issue.createTime);
  const statusLabel =
    issue.status === IssueStatus.OPEN
      ? t("issue.table.open")
      : issue.status === IssueStatus.DONE
        ? t("common.done")
        : issue.status === IssueStatus.CANCELED
          ? t("common.canceled")
          : undefined;

  return (
    <div data-slot="issue-summary" className="min-w-0 flex-1">
      <div className="flex flex-wrap items-center gap-x-1.5 gap-y-1">
        <div className="flex h-5 items-center justify-center">
          <IssueStatusIcon status={issue.status} />
        </div>
        {statusLabel && <span className="sr-only">{statusLabel}</span>}
        {titleContent ?? (
          <span
            className={cn(
              "min-w-0 block truncate font-medium text-base",
              issue.title ? "text-main" : "italic text-control-placeholder"
            )}
            title={issue.title || undefined}
          >
            {issue.title || t("common.untitled")}
          </span>
        )}
        {titleTrailing}
      </div>
      {!compact && (
        <div className="mt-1 flex flex-wrap items-center gap-x-1.5 gap-y-1 text-xs text-control-light">
          {metadataLeading}
          <span className="tabular-nums">#{extractIssueUID(issue.name)}</span>
          <span>&middot;</span>
          {renderCreator ? (
            renderCreator(creator)
          ) : (
            <span>{creator.title}</span>
          )}
          {createTimeMs !== undefined && (
            <>
              <span>{t("common.created")}</span>
              <HumanizeTs tsMs={createTimeMs} tooltip={timeTooltip} />
            </>
          )}
          {metadataTrailing}
        </div>
      )}
    </div>
  );
}
