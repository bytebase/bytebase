import { create } from "@bufbuild/protobuf";
import { ConnectError } from "@connectrpc/connect";
import { useCallback, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { databaseServiceClientConnect } from "@/api";
import { pushNotification } from "@/stores";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import {
  GetDatabaseSDLSchemaRequest_SDLFormat,
  GetDatabaseSDLSchemaRequestSchema,
} from "@/types/proto-es/v1/database_service_pb";

const extractDatabaseName = (resource: string) => {
  const matches = resource.match(
    /(?:^|\/)instances\/[^/]+\/databases\/(?<databaseName>[^/]+)(?:$|\/)/
  );
  return matches?.groups?.databaseName ?? "";
};

export function useDatabaseSchemaExport(database: Database) {
  const { t } = useTranslation();
  const [exporting, setExporting] = useState(false);

  const options = useMemo(
    () => [
      {
        key: GetDatabaseSDLSchemaRequest_SDLFormat.SINGLE_FILE,
        label: t("database.export-schema-single-file"),
      },
      {
        key: GetDatabaseSDLSchemaRequest_SDLFormat.MULTI_FILE,
        label: t("database.export-schema-multi-file"),
      },
    ],
    [t]
  );

  const handleExport = useCallback(
    async (format: GetDatabaseSDLSchemaRequest_SDLFormat) => {
      setExporting(true);

      try {
        const response =
          await databaseServiceClientConnect.getDatabaseSDLSchema(
            create(GetDatabaseSDLSchemaRequestSchema, {
              name: `${database.name}/sdlSchema`,
              format,
            })
          );

        const databaseName = extractDatabaseName(database.name);
        const isArchive = response.contentType.includes("application/zip");
        const filename = isArchive
          ? `${databaseName}_schema.zip`
          : `${databaseName}_schema.sql`;
        const blob = isArchive
          ? new Blob([response.schema.slice().buffer], {
              type: "application/zip",
            })
          : new Blob([new TextDecoder().decode(response.schema)], {
              type: "text/plain",
            });

        const downloadLink = document.createElement("a");
        downloadLink.href = URL.createObjectURL(blob);
        downloadLink.download = filename;
        document.body.appendChild(downloadLink);
        downloadLink.click();
        document.body.removeChild(downloadLink);
        URL.revokeObjectURL(downloadLink.href);

        pushNotification({
          module: "bytebase",
          style: "SUCCESS",
          title: t("database.successfully-exported-schema"),
        });
      } catch (error) {
        pushNotification({
          module: "bytebase",
          style: "CRITICAL",
          title: t("database.failed-to-export-schema"),
          description: (error as ConnectError).message,
        });
      } finally {
        setExporting(false);
      }
    },
    [database, t]
  );

  return { exporting, options, exportSchema: handleExport };
}
