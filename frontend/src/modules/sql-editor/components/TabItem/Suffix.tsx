import { Circle, LoaderCircle, X } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import type { SQLEditorTab } from "@/types/sqlEditor/tab";

type Props = {
  readonly tab: SQLEditorTab;
  readonly onClose: () => void;
};

type IconKind = "unsaved" | "saving" | "close" | "dummy";

/**
 * Trailing affordance of a tab: close button (✕) or dirty/saving indicator
 * depending on tab state + hover.
 */
export function Suffix({ tab, onClose }: Props) {
  const { t } = useTranslation();
  const [hovering, setHovering] = useState(false);
  const isAdmin = tab.mode === "ADMIN";

  const icon = ((): IconKind => {
    // Always show saving indicator when saving, even while hovering.
    if (tab.mode === "SAVED_QUERY" && tab.status === "SAVING") return "saving";
    if (hovering) return "close";
    if (tab.mode === "SAVED_QUERY" && tab.status === "DIRTY") return "unsaved";
    return "close";
  })();

  const iconBase = cn(
    "block size-5 p-0.5 rounded-xs",
    isAdmin
      ? "text-control-placeholder hover:text-control-light-hover hover:bg-control-placeholder/30"
      : "text-control-light hover:text-control hover:bg-control-bg"
  );

  const accent =
    (tab.mode === "SAVED_QUERY" && tab.status === "DIRTY") ||
    (tab.mode === "SAVED_QUERY" && tab.status === "SAVING")
      ? "text-accent"
      : "";

  return (
    <Button
      type="button"
      appearance="secondary"
      size="xs"
      aria-label={t("sql-editor.close-sheet")}
      data-tab-close
      disabled={icon === "saving"}
      onClick={(event) => {
        event.stopPropagation();
        event.preventDefault();
        onClose();
      }}
      className="suffix min-w-5 h-auto p-0 hover:bg-transparent"
      onMouseEnter={() => setHovering(true)}
      onMouseLeave={() => setHovering(false)}
    >
      {icon === "saving" && (
        <LoaderCircle className={cn(iconBase, accent, "animate-spin")} />
      )}
      {icon === "unsaved" && (
        <Circle className={cn(iconBase, accent, "fill-current")} />
      )}
      {icon === "close" && <X className={iconBase} />}
      {icon === "dummy" && <span className={cn(iconBase, "invisible")} />}
    </Button>
  );
}
