import { Wrench } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { IconButton } from "@/components/ui/icon-button";
import { Tooltip } from "@/components/ui/tooltip";
import { useSQLEditorAllowAdmin } from "@/modules/sql-editor/hooks/useSQLEditorState";
import { useSQLEditorEditorState } from "@/modules/sql-editor/store/editor";
import {
  getSQLEditorTabsState,
  useIsDisconnected,
  useSQLEditorTabState,
} from "@/modules/sql-editor/store/tab";

type AdminModeButtonProps = {
  readonly size?: "sm" | "default";
  readonly hideText?: boolean;
  readonly onEnter?: () => void;
};

/**
 * Visible only when the user has admin permission AND the current tab is
 * in SAVED_QUERY mode. Clicking switches the tab to ADMIN mode.
 */
export function AdminModeButton({
  size = "sm",
  hideText = false,
  onEnter,
}: AdminModeButtonProps) {
  const { t } = useTranslation();
  const project = useSQLEditorEditorState((s) => s.project);
  const allowAdmin = useSQLEditorAllowAdmin(project);
  const currentTabMode = useSQLEditorTabState(
    (s) => s.tabsById.get(s.currentTabId)?.mode
  );
  const isDisconnected = useIsDisconnected();

  if (!allowAdmin || currentTabMode !== "SAVED_QUERY") {
    return null;
  }

  const label = t("sql-editor.admin-mode.self");

  const handleClick = () => {
    getSQLEditorTabsState().updateCurrentTab({ mode: "ADMIN" });
    onEnter?.();
  };

  const className =
    "border-warning text-warning hover:bg-warning/5 hover:text-warning";
  if (hideText) {
    return (
      <IconButton
        tooltip
        icon={Wrench}
        aria-label={label}
        appearance="outline"
        size={size === "default" ? "md" : size}
        disabled={isDisconnected}
        onClick={handleClick}
        className={className}
      />
    );
  }

  return (
    <Tooltip content={label} side="bottom">
      <Button
        appearance="outline"
        size={size}
        disabled={isDisconnected}
        onClick={handleClick}
        className={className}
      >
        <Wrench className="size-4" />
        <span>{label}</span>
      </Button>
    </Tooltip>
  );
}
