import { type ReactNode, useId } from "react";
import { useTranslation } from "react-i18next";
import { DatabaseTargetDisplay } from "@/components/DatabaseTargetDisplay";
import { Button } from "@/components/ui/button";
import { Separator } from "@/components/ui/separator";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import { extractDatabaseResourceName } from "@/utils/v1/database";

export type WelcomeDatabasesProps = {
  databases: Database[];
  canQuery: boolean;
  onSelectDatabase: (database: Database) => void;
  onBrowse: () => void;
  children?: ReactNode;
};

export function WelcomeDatabases({
  databases,
  canQuery,
  onSelectDatabase,
  onBrowse,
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
        <Button
          type="button"
          appearance="secondary"
          size="sm"
          aria-label={t("sql-editor.landing.find-database")}
          disabled={!canQuery}
          onClick={onBrowse}
        >
          {t("sql-editor.landing.find-database")}
        </Button>
      </div>
      <Separator />
      {children ?? (
        <ul className="min-w-0">
          {databases.slice(0, 5).map((database) => {
            const instanceTitle =
              database.instanceResource?.title ||
              extractDatabaseResourceName(database.name).instanceName;
            return (
              <li
                key={database.name}
                className="min-w-0 border-b border-block-border"
              >
                <Button
                  type="button"
                  appearance="secondary"
                  className="h-auto w-full min-w-0 flex-col items-start justify-start gap-1 rounded-none px-1 py-3 text-left"
                  aria-label={database.name}
                  title={database.name}
                  disabled={!canQuery}
                  onClick={() => onSelectDatabase(database)}
                >
                  <DatabaseTargetDisplay
                    database={database}
                    showInstance={false}
                    showEnvironment
                    size="sm"
                    className="w-full"
                  />
                  <span
                    className="min-w-0 max-w-full truncate text-xs font-normal text-control-light"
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
