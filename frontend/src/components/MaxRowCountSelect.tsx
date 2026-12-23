import { first, last } from "lodash-es";
import { ChevronRight } from "lucide-react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import { cn } from "@/lib/utils";
import { minmax } from "@/utils/math";

const INT32_MAX = 2_147_483_647;

type MaxRowCountSelectProps = {
  readonly value: number;
  readonly onChange: (value: number) => void;
  readonly maximum: number;
  readonly allowUnlimited?: boolean;
  readonly quaternary?: boolean;
  readonly size?: "sm" | "md";
  readonly className?: string;
};

export function MaxRowCountSelect({
  value,
  onChange,
  maximum,
  allowUnlimited = false,
  quaternary = false,
  size = "sm",
  className,
}: MaxRowCountSelectProps) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [draftValue, setDraftValue] = useState<string | null>(null);

  const rowCountOptions = useMemo(() => {
    const list = [1, 100, 500, 1000, 5000, 10000, 100000].filter(
      (num) => num <= maximum
    );
    if (maximum !== Number.MAX_VALUE && !list.includes(maximum)) {
      list.push(maximum);
    }
    return list;
  }, [maximum]);

  const minLimit = Math.max(1, first(rowCountOptions) ?? 1);
  const maxLimit = allowUnlimited
    ? INT32_MAX
    : Math.max(minLimit, Math.min(last(rowCountOptions) ?? 100000, INT32_MAX));
  const isUnlimited = allowUnlimited && value === 0;
  const inputValue = draftValue ?? (isUnlimited ? "" : String(value));

  const handleOpenChange = (nextOpen: boolean) => {
    setOpen(nextOpen);
    setDraftValue(null);
  };

  const handlePresetClick = (n: number) => {
    setDraftValue(null);
    onChange(n);
    setOpen(false);
  };

  const handleInputChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    if (e.target.validity?.badInput) {
      return;
    }
    const rawText = e.target.value;
    if (rawText === "") {
      setDraftValue("");
      return;
    }
    const rawValue = Number(rawText);
    if (!Number.isFinite(rawValue)) {
      return;
    }
    const clamped = minmax(Math.trunc(rawValue), minLimit, maxLimit);
    setDraftValue(null);
    onChange(clamped);
  };

  const handleInputBlur = () => {
    setDraftValue(null);
  };

  return (
    <Popover open={open} onOpenChange={handleOpenChange}>
      <PopoverTrigger
        render={
          <Button
            appearance={quaternary ? "secondary" : "outline"}
            size={size}
            className={cn("justify-start", className)}
          />
        }
      >
        {t("sql-editor.result-limit.self")}{" "}
        {isUnlimited
          ? t("export-data.all-rows")
          : t("common.rows.n-rows", { n: value })}
        <ChevronRight className="size-4 ml-1" />
      </PopoverTrigger>
      <PopoverContent side="bottom" align="start" className="p-1 min-w-32">
        <div className="flex flex-col">
          {rowCountOptions.map((n) => (
            <Button
              key={n}
              type="button"
              appearance="secondary"
              size="md"
              className={cn(
                "h-auto justify-start px-3 py-1.5 text-left text-sm",
                "hover:bg-control-bg",
                n === value && "bg-control-bg font-medium"
              )}
              onClick={() => handlePresetClick(n)}
            >
              {t("common.rows.n-rows", { n })}
            </Button>
          ))}
          {allowUnlimited && (
            <Button
              type="button"
              appearance="secondary"
              size="md"
              className={cn(
                "h-auto justify-start px-3 py-1.5 text-left text-sm",
                "hover:bg-control-bg",
                isUnlimited && "bg-control-bg font-medium"
              )}
              onClick={() => handlePresetClick(0)}
            >
              {t("export-data.all-rows")}
            </Button>
          )}
          <div className="flex items-center gap-1 px-3 py-1.5 border-t border-block-border mt-1">
            <Input
              size="xs"
              type="number"
              aria-label={t("sql-editor.result-limit.self")}
              className={maxLimit > 100_000 ? "w-28" : "w-20"}
              value={inputValue}
              min={minLimit}
              max={maxLimit}
              onChange={handleInputChange}
              onBlur={handleInputBlur}
            />
            <span className="text-sm">{t("common.rows.self")}</span>
          </div>
        </div>
      </PopoverContent>
    </Popover>
  );
}
