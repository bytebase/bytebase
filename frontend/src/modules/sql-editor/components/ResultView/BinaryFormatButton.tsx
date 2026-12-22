import { CodeIcon } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { IconButton } from "@/components/ui/icon-button";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import type { BinaryFormat } from "./binary-format";

interface BinaryFormatButtonProps {
  format: BinaryFormat | undefined;
  onFormatChange: (format: BinaryFormat) => void;
  context?: "inline" | "toolbar";
}

export function BinaryFormatButton({
  format,
  onFormatChange,
  context = "inline",
}: BinaryFormatButtonProps) {
  const { t } = useTranslation();
  const current: BinaryFormat = format ?? "DEFAULT";
  const hasOverride = current !== "DEFAULT";

  const options: { value: BinaryFormat; label: string }[] = [
    { value: "DEFAULT", label: t("sql-editor.format-default") },
    { value: "BINARY", label: t("sql-editor.binary-format") },
    { value: "HEX", label: t("sql-editor.hex-format") },
    { value: "TEXT", label: t("sql-editor.text-format") },
    { value: "BOOLEAN", label: t("sql-editor.boolean-format") },
  ];

  return (
    <Popover>
      <PopoverTrigger
        render={
          context === "toolbar" ? (
            <IconButton
              icon={CodeIcon}
              appearance={hasOverride ? "selected" : "outline"}
              size="sm"
              aria-label={t("sql-editor.column-display-format")}
              title={t("sql-editor.column-display-format")}
              onClick={(e) => e.stopPropagation()}
            />
          ) : (
            <Button
              appearance={hasOverride ? "selected" : "outline"}
              size="xs"
              className="ml-1 w-6 rounded-full p-0"
              onClick={(e) => e.stopPropagation()}
            >
              <CodeIcon className="size-3" />
            </Button>
          )
        }
      />
      <PopoverContent align="start" className="w-52 p-2">
        <div className="text-xs font-semibold mb-2">
          {t("sql-editor.column-display-format")}
        </div>
        <RadioGroup
          value={current}
          onValueChange={(next) => onFormatChange(next as BinaryFormat)}
          className="flex flex-col gap-2"
        >
          {options.map((option) => (
            <RadioGroupItem key={option.value} value={option.value}>
              {option.label}
            </RadioGroupItem>
          ))}
        </RadioGroup>
      </PopoverContent>
    </Popover>
  );
}
