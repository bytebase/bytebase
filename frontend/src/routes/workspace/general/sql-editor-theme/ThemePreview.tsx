import { create } from "@bufbuild/protobuf";
import { Play } from "lucide-react";
import { useTranslation } from "react-i18next";
import type { SearchParams } from "@/components/AdvancedSearch";
import { MonacoEditor } from "@/components/monaco/MonacoEditor";
import { Button } from "@/components/ui/button";
import { SQLResultViewProvider } from "@/modules/sql-editor/components/ResultView/context";
import type {
  ResultTableColumn,
  ResultTableRow,
} from "@/modules/sql-editor/components/ResultView/types";
import { VirtualDataTable } from "@/modules/sql-editor/components/ResultView/VirtualDataTable";
import { monacoThemeName } from "@/modules/sql-editor/components/theme/derive";
import { SQLEditorThemeScope } from "@/modules/sql-editor/components/theme/SQLEditorThemeScope";
import type { SQLEditorTheme } from "@/modules/sql-editor/components/theme/types";
import { Engine } from "@/types/proto-es/v1/common_pb";
import { DatabaseSchema$ } from "@/types/proto-es/v1/database_service_pb";
import {
  QueryRowSchema,
  RowValueSchema,
} from "@/types/proto-es/v1/sql_service_pb";

interface ThemePreviewProps {
  theme: SQLEditorTheme;
}

// Sample data, not UI text, so it is not translated.
const PREVIEW_SQL = `SELECT id, name, created_at
FROM users WHERE status = 'active'
LIMIT 50;`;

const noop = () => {};

// The rows feed the real result grid, so the preview follows its styling.
const SAMPLE_COLUMNS: ResultTableColumn[] = [
  { id: "id", name: "id", columnType: "int4" },
  { id: "name", name: "name", columnType: "varchar" },
  { id: "created_at", name: "created_at", columnType: "timestamp" },
];

const str = (value: string) =>
  create(RowValueSchema, { kind: { case: "stringValue", value } });

const SAMPLE_ROWS: ResultTableRow[] = [
  ["101", "alice", "2026-06-17 09:18"],
  ["102", "bob", "2026-06-16 14:02"],
].map((cells, index) => ({
  key: index,
  item: create(QueryRowSchema, { values: cells.map(str) }),
}));

const SAMPLE_DATABASE = create(DatabaseSchema$, {
  name: "instances/sample/databases/users",
});

const EMPTY_SEARCH: SearchParams = { query: "", scopes: [] };

/**
 * A sample of the SQL Editor that shows what a theme controls: the accent,
 * the primary button, the syntax colors, and the result grid.
 */
export function ThemePreview({ theme }: Readonly<ThemePreviewProps>) {
  const { t } = useTranslation();
  return (
    <SQLEditorThemeScope
      theme={theme}
      className="overflow-hidden rounded-sm border border-block-border bg-background text-main"
    >
      <div className="flex items-center justify-between border-b border-block-border pr-2 text-sm">
        <div className="flex h-9 items-center border-r border-t-[3px] border-r-block-border border-t-accent px-3 text-accent">
          {t("common.untitled")}
        </div>
        <Button type="button" size="xs" className="gap-1" tabIndex={-1}>
          <Play className="size-3 fill-current" />
          {t("common.run")}
        </Button>
      </div>
      <div className="sqleditor--monaco-transparent h-20 bg-background">
        <MonacoEditor
          key={theme.monacoBase}
          autoHeight={false}
          className="h-full w-full"
          content={PREVIEW_SQL}
          language="sql"
          readOnly
          options={{
            theme: monacoThemeName(theme),
            minimap: { enabled: false },
            lineNumbers: "on",
            scrollBeyondLastLine: false,
          }}
          onChange={noop}
        />
      </div>
      <SQLResultViewProvider
        engine={Engine.POSTGRES}
        rows={SAMPLE_ROWS}
        columns={SAMPLE_COLUMNS}
        disallowCopyingData
      >
        <div className="flex h-28 flex-col border-t border-block-border p-2">
          <VirtualDataTable
            rows={SAMPLE_ROWS}
            columns={SAMPLE_COLUMNS}
            activeRowIndex={-1}
            database={SAMPLE_DATABASE}
            statement={PREVIEW_SQL}
            search={EMPTY_SEARCH}
            sortState={undefined}
            onToggleSort={noop}
          />
        </div>
      </SQLResultViewProvider>
    </SQLEditorThemeScope>
  );
}
