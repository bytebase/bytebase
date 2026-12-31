import { ChevronDownIcon, CopyIcon, LoaderCircle } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { IconButton } from "@/components/ui/icon-button";
import {
  controlSize,
  copyControlIconSize,
} from "@/components/ui/styles.stylex";
import { useSelectionContext } from "./context";
import { formatAsCSV, formatAsSQL, formatAsText } from "./copy-formats";

interface CopyAllButtonProps {
  size?: "sm" | "md";
}

export function CopyAllButton({ size = "sm" }: CopyAllButtonProps) {
  const { t } = useTranslation();
  const { copy, canCopyAsInsert, copying, disabled } = useSelectionContext();
  const Icon = copying ? LoaderCircle : CopyIcon;
  const iconSize =
    size === "sm" ? copyControlIconSize.compactLabel : controlSize.md.iconSize;

  return (
    <div className="inline-flex shrink-0 items-center">
      <Button
        size={size}
        appearance="outline"
        type="button"
        disabled={disabled}
        aria-busy={copying || undefined}
        aria-disabled={copying || undefined}
        className="rounded-r-none border-r-0 focus-visible:relative"
        onClick={() => copy("all", formatAsText)}
      >
        <Icon
          size={iconSize}
          className={copying ? "animate-spin" : undefined}
          aria-hidden="true"
        />
        {t("common.copy-all")}
      </Button>
      <DropdownMenu>
        <DropdownMenuTrigger
          openOnHover
          delay={100}
          disabled={disabled || copying}
          render={
            <IconButton
              tooltip
              type="button"
              icon={ChevronDownIcon}
              disabled={disabled || copying}
              size={size}
              appearance="outline"
              aria-label={t("common.copy-format")}
              className="rounded-l-none focus-visible:relative"
            />
          }
        />
        <DropdownMenuContent align="end" className="min-w-0">
          <DropdownMenuItem onClick={() => copy("all", formatAsCSV)}>
            <CopyIcon size={copyControlIconSize.menu} />
            {t("sql-editor.copy-all-rows-as-csv")}
          </DropdownMenuItem>
          {canCopyAsInsert && (
            <DropdownMenuItem onClick={() => copy("all", formatAsSQL)}>
              <CopyIcon size={copyControlIconSize.menu} />
              {t("sql-editor.copy-all-rows-as-sql")}
            </DropdownMenuItem>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  );
}
