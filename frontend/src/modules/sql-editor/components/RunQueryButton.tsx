import { Play } from "lucide-react";
import type { ComponentProps } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { useSQLEditorEditorState } from "@/modules/sql-editor/store/editor";
import { QueryContextSettingPopover } from "./QueryContextSettingPopover";

type Props = {
  readonly disabled?: boolean;
  readonly productIntroTarget?: string;
  readonly settingsDisabled?: boolean;
  readonly size?: "sm" | "md";
  readonly type?: ComponentProps<typeof Button>["type"];
  readonly onClick?: ComponentProps<typeof Button>["onClick"];
  readonly onExplain?: () => void;
  readonly explainDisabledReason?: string;
};

export function RunQueryButton({
  disabled = false,
  productIntroTarget,
  settingsDisabled = disabled,
  size = "sm",
  type = "button",
  onClick,
  onExplain,
  explainDisabledReason,
}: Props) {
  const { t } = useTranslation();
  const resultRowsLimit = useSQLEditorEditorState((s) => s.resultRowsLimit);

  return (
    <div className="inline-flex shrink-0">
      <Button
        type={type}
        variant="default"
        size={size}
        className="rounded-r-none focus-visible:relative"
        disabled={disabled}
        data-product-intro-target={productIntroTarget}
        onClick={onClick}
      >
        <Play aria-hidden="true" className="size-4 fill-current" />
        <span>
          {t("common.run")} ({t("sql-editor.query-context.limit")}&nbsp;
          {resultRowsLimit})
        </span>
      </Button>
      <QueryContextSettingPopover
        disabled={settingsDisabled}
        size={size}
        explainDisabled={disabled}
        onExplain={onExplain}
        explainDisabledReason={explainDisabledReason}
      />
    </div>
  );
}
