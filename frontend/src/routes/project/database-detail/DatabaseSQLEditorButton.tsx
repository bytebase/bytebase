import { useTranslation } from "react-i18next";
import { useCurrentRoute } from "@/app/router";
import { SQLEditorButton } from "@/components/SQLEditorButton";
import type { Database } from "@/types/proto-es/v1/database_service_pb";

export function DatabaseSQLEditorButton({
  database,
  disabled = false,
}: {
  database: Database;
  disabled?: boolean;
}) {
  const { t } = useTranslation();
  const route = useCurrentRoute();

  return (
    <SQLEditorButton
      database={database}
      disabled={disabled}
      openInNewTab={!route.name?.startsWith("sql-editor")}
      appearance="solid"
      size="md"
      label={t("database.open-sql-editor")}
    />
  );
}
