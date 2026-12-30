import { useSQLEditorStore } from "@/modules/sql-editor/store";
import { AccessPane } from "./AccessPane";
import { GutterBar } from "./GutterBar";
import { HistoryPane } from "./HistoryPane";
import { SavedQueryPane } from "./SavedQueryPane";
import { SchemaPane } from "./SchemaPane/SchemaPane";

/**
 * Two-column shell:
 *   1. GutterBar (single vertical icon rail) — fixed.
 *   2. Main column — active pane (SavedQuery / Schema / History / Access).
 */
export function AsidePanel() {
  const asidePanelTab = useSQLEditorStore((s) => s.asidePanelTab);

  return (
    <div className="h-full flex flex-row overflow-hidden">
      <div className="h-full border-r shrink-0">
        <GutterBar />
      </div>
      <div className="h-full flex-1 flex flex-col overflow-hidden">
        <div className="flex-1 flex flex-row overflow-hidden">
          <div className="h-full flex-1 flex flex-col pt-1 overflow-hidden">
            {asidePanelTab === "SAVED_QUERY" ? <SavedQueryPane /> : null}
            {asidePanelTab === "SCHEMA" ? <SchemaPane /> : null}
            {asidePanelTab === "HISTORY" ? <HistoryPane /> : null}
            {asidePanelTab === "ACCESS" ? <AccessPane /> : null}
          </div>
        </div>
      </div>
    </div>
  );
}
