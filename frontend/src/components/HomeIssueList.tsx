import { ChevronRight } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { IssueStatusIcon } from "@/components/IssueStatusIcon";
import { RouterLink, type RouterLinkProps } from "@/components/RouterLink";
import type { Issue } from "@/types/proto-es/v1/issue_service_pb";
import { getIssueRoute } from "@/utils/v1/issue/issue";

export function HomeIssueList({
  title,
  destination,
  rows,
  children,
}: {
  title: string;
  destination?: RouterLinkProps["to"];
  rows: { issue: Issue; detail: ReactNode; readOnly?: boolean }[];
  children?: ReactNode;
}) {
  const { t } = useTranslation();
  return (
    <section className="min-w-0 flex flex-col gap-3" aria-label={title}>
      <div className="flex min-w-0 items-center justify-between gap-2">
        <h2 className="text-base font-semibold text-main">{title}</h2>
        {destination && (
          <RouterLink
            to={destination}
            className="normal-link shrink-0 text-sm touch-ui:hit-area"
          >
            {t("project.home.view-all")}
          </RouterLink>
        )}
      </div>
      {children}
      {rows.length > 0 && (
        <ul className="divide-y divide-block-border rounded-sm border border-block-border">
          {rows.map(({ issue, detail, readOnly }) => {
            const content = (
              <>
                <IssueStatusIcon status={issue.status} />
                <span className="flex min-w-0 flex-1 flex-wrap items-center justify-between gap-x-4 gap-y-1 max-md:flex-col max-md:items-start">
                  <span className="min-w-0 wrap-anywhere text-sm font-medium">
                    {issue.title || issue.name.split("/").at(-1)}
                  </span>
                  <span className="min-w-0 wrap-anywhere text-xs text-control-light">
                    {detail}
                  </span>
                </span>
                {!readOnly && (
                  <ChevronRight
                    className="size-4 shrink-0 self-center text-control-light"
                    aria-hidden="true"
                  />
                )}
              </>
            );
            return (
              <li key={issue.name}>
                {readOnly ? (
                  <div className="flex min-w-0 items-start gap-2 px-3 py-3 text-main">
                    {content}
                  </div>
                ) : (
                  <RouterLink
                    to={getIssueRoute(issue)}
                    className="flex min-w-0 items-start gap-2 rounded-xs px-3 py-3 text-main no-underline hover:bg-control-bg focus-visible:outline-2 focus-visible:outline-accent focus-visible:outline-offset-2"
                  >
                    {content}
                  </RouterLink>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}
