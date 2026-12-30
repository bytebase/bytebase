import { type ReactNode, useId } from "react";
import { useTranslation } from "react-i18next";
import { DatabaseTargetDisplay } from "@/components/DatabaseTargetDisplay";
import { Button } from "@/components/ui/button";
import { Separator } from "@/components/ui/separator";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import { extractDatabaseResourceName } from "@/utils/v1/database";

export type WelcomeDatabasesProps = {
  databases: Database[];
  onSelectDatabase: (database: Database) => void;
  onBrowse: () => void;
  action?: ReactNode;
  children?: ReactNode;
};

export function WelcomeDatabases({
  databases,
  onSelectDatabase,
  onBrowse,
  action,
  children,
}: WelcomeDatabasesProps) {
  const { t } = useTranslation();
  const headingId = useId();
  const title = t("common.databases");

  return (
    <section className="min-w-0 w-full" aria-labelledby={headingId}>
      <div className="mb-3 flex min-w-0 flex-wrap items-center justify-between gap-2">
        <h2
          id={headingId}
          className="min-w-0 break-words text-base font-semibold text-main"
        >
          {title}
        </h2>
        <div className="flex min-w-0 flex-wrap items-center gap-2 touch-ui:gap-y-4">
          <Button
            className="touch-ui:hit-area"
            type="button"
            appearance="secondary"
            size="sm"
            aria-label={t("sql-editor.landing.find-database")}
            onClick={onBrowse}
          >
            {t("sql-editor.landing.find-database")}
          </Button>
          {action}
        </div>
      </div>
      {children ? (
        <>
          <Separator />
          {children}
        </>
      ) : (
        <ul className="@container min-w-0 divide-y divide-block-border rounded-sm border border-block-border">
          {databases.slice(0, 5).map((database) => {
            const instanceTitle =
              database.instanceResource?.title ||
              extractDatabaseResourceName(database.name).instanceName;
            return (
              <li key={database.name} className="min-w-0">
                <Button
                  type="button"
                  appearance="secondary"
                  className="h-auto w-full min-w-0 flex-col items-start justify-start gap-1 rounded-xs px-3 py-3 text-left @lg:flex-row @lg:items-center @lg:justify-between @lg:gap-4"
                  aria-label={database.name}
                  title={database.name}
                  onClick={() => onSelectDatabase(database)}
                >
                  <DatabaseTargetDisplay
                    database={database}
                    showInstance={false}
                    showEnvironment
                    size="sm"
                    className="w-full min-w-0 @lg:flex-1"
                  />
                  <span
                    className="min-w-0 max-w-full truncate text-xs font-normal text-control-light @lg:max-w-1/2"
                    title={instanceTitle}
                  >
                    {instanceTitle}
                  </span>
                </Button>
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}
