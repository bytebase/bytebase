import { Database, FileCode, History, ShieldCheck } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { Tooltip } from "@/components/ui/tooltip";
import type { AsidePanelTab } from "@/modules/sql-editor/store";
import { useSQLEditorStore } from "@/modules/sql-editor/store";

type TabItemProps = {
  readonly tab: AsidePanelTab;
  readonly onClick: () => void;
};

const iconByTab = {
  SAVED_QUERY: FileCode,
  SCHEMA: Database,
  HISTORY: History,
  ACCESS: ShieldCheck,
} as const;

/**
 * Single tab button in the SQL Editor aside panel's left gutter.
 * Active state reflects `useSQLEditorStore().asidePanelTab`; click handler
 * is supplied by the GutterBar parent (which writes the store).
 */
export function TabItem({ tab, onClick }: TabItemProps) {
  const { t } = useTranslation();
  const isActive = useSQLEditorStore((s) => s.asidePanelTab === tab);

  const Icon = iconByTab[tab];
  const labelByTab = {
    SAVED_QUERY: t("saved-query.self"),
    SCHEMA: t("common.schema"),
    HISTORY: t("common.history"),
    ACCESS: t("sql-editor.access-grants"),
  } as const;
  const label = labelByTab[tab];

  return (
    <Tooltip
      content={label}
      side="right"
      delayDuration={300}
      onOpenChange={(_, details) => {
        // A tab tooltip must not consume the navigation drawer's Escape dismissal.
        if (details.reason === "escape-key") details.allowPropagation();
      }}
    >
      <Button
        appearance={isActive ? "selected" : "secondary"}
        aria-pressed={isActive}
        size="lg"
        className="w-10 p-0"
        onClick={onClick}
      >
        <Icon className="size-5" />
        <span className="sr-only">{label}</span>
      </Button>
    </Tooltip>
  );
}
