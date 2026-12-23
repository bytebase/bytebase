import { Minus, Plus } from "lucide-react";
import { useMemo } from "react";
import { useTranslation } from "react-i18next";
import { IconButton } from "@/components/ui/icon-button";
import { useSchemaDiagramContext } from "../common/context";

interface ZoomButtonProps {
  min: number;
  max: number;
  onZoomIn: () => void;
  onZoomOut: () => void;
}

/**
 * A three-button group: minus, current zoom (read-only label), plus.
 */
export function ZoomButton({ min, max, onZoomIn, onZoomOut }: ZoomButtonProps) {
  const { t } = useTranslation();
  const { zoom } = useSchemaDiagramContext();
  const display = useMemo(() => `${Math.round(zoom * 100)}%`, [zoom]);

  return (
    <div className="bg-background rounded-xs flex items-center">
      <IconButton
        icon={Minus}
        appearance="outline"
        size="xs"
        onClick={onZoomOut}
        disabled={zoom <= min}
        className="rounded-r-none focus-visible:relative"
        aria-label={t("sql-editor.query-plan-viewer.diagram.zoom-out")}
        title={t("sql-editor.query-plan-viewer.diagram.zoom-out")}
      />
      <div className="px-2 h-6 inline-flex items-center justify-center text-xs border-y border-control-border bg-background">
        <span className="w-8 text-center">{display}</span>
      </div>
      <IconButton
        icon={Plus}
        appearance="outline"
        size="xs"
        onClick={onZoomIn}
        disabled={zoom >= max}
        className="rounded-l-none focus-visible:relative"
        aria-label={t("sql-editor.query-plan-viewer.diagram.zoom-in")}
        title={t("sql-editor.query-plan-viewer.diagram.zoom-in")}
      />
    </div>
  );
}
