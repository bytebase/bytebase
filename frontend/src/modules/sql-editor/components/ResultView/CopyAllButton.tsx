import { ChevronDownIcon, CopyIcon } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { copyControlIconSize } from "@/components/ui/styles.stylex";
import { useSelectionContext } from "./context";
import { formatAsCSV, formatAsSQL, formatAsText } from "./copy-formats";

export function CopyAllButton() {
  const { t } = useTranslation();
  const { copy, canCopyAsInsert } = useSelectionContext();

  return (
    <div className="flex items-center">
      <Button
        size="sm"
        appearance="outline"
        className="rounded-r-none border-r-0"
        onClick={() => copy("all", formatAsText)}
      >
        <CopyIcon size={copyControlIconSize.compactLabel} />
        {t("common.copy-all")}
      </Button>
      <DropdownMenu>
        <DropdownMenuTrigger
          openOnHover
          delay={100}
          render={
            <Button
              size="sm"
              appearance="outline"
              aria-label={t("common.copy-format")}
              title={t("common.copy-format")}
              className="w-6 px-0 rounded-l-none"
            >
              <ChevronDownIcon size={copyControlIconSize.compactLabel} />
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
