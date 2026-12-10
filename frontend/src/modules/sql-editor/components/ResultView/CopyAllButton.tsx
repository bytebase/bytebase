import { ChevronDownIcon, CopyIcon } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import {
  controlSize,
  copyControlIconSize,
} from "@/components/ui/styles.stylex";
import { cn } from "@/lib/utils";
import { useSelectionContext } from "./context";
import { formatAsCSV, formatAsSQL, formatAsText } from "./copy-formats";

interface CopyAllButtonProps {
  size?: "sm" | "md";
}

export function CopyAllButton({ size = "sm" }: CopyAllButtonProps) {
  const { t } = useTranslation();
  const { copy, canCopyAsInsert } = useSelectionContext();
  const iconSize =
    size === "sm" ? copyControlIconSize.compactLabel : controlSize.md.iconSize;

  return (
    <div className="flex items-center">
      <Button
        size={size}
        appearance="outline"
        className="rounded-r-none border-r-0"
        onClick={() => copy("all", formatAsText)}
      >
        <CopyIcon size={iconSize} />
        {t("common.copy-all")}
      </Button>
      <DropdownMenu>
        <DropdownMenuTrigger
          openOnHover
          delay={100}
          render={
            <Button
              size={size}
              appearance="outline"
              aria-label={t("common.copy-format")}
              title={t("common.copy-format")}
              className={cn(
                "px-0 rounded-l-none",
                size === "md" ? "w-8" : "w-6"
              )}
            >
              <ChevronDownIcon size={iconSize} />
            </Button>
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
