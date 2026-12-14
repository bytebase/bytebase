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
import { minmax } from "@/utils";

const INT32_MAX = 2_147_483_647;

type MaxRowCountSelectProps = {
  readonly value: number;
  readonly onChange: (value: number) => void;
  readonly maximum: number;
  readonly allowUnlimited?: boolean;
  readonly quaternary?: boolean;
  readonly className?: string;
};

export function MaxRowCountSelect({
  value,
  onChange,
  maximum,
  allowUnlimited = false,
  quaternary = false,
  className,
}: MaxRowCountSelectProps) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);

  const rowCountOptions = useMemo(() => {
    const list = [1, 100, 500, 1000, 5000, 10000, 100000].filter(
      (num) => num <= maximum
    );
    if (maximum !== Number.MAX_VALUE && !list.includes(maximum)) {
      list.push(maximum);
    }
    return list;
  }, [maximum]);

  const minLimit = first(rowCountOptions) ?? 1;
  const maxLimit = allowUnlimited
    ? INT32_MAX
    : (last(rowCountOptions) ?? 100000);
  const isUnlimited = allowUnlimited && value === 0;

  const handlePresetClick = (n: number) => {
    onChange(n);
    setOpen(false);
  };

  const handleInputChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    const rawValue = Number(e.target.value);
    const normalized = Number.isFinite(rawValue) ? Math.trunc(rawValue) : 0;
    const clamped = minmax(normalized, minLimit, maxLimit);
    onChange(clamped);
  };

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        render={
          <Button
            appearance={quaternary ? "secondary" : "outline"}
            size="sm"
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
              className={cn(
                allowUnlimited ? "w-28" : "w-20",
                "border border-control-border rounded-xs px-2 py-0.5 text-sm"
              )}
              value={isUnlimited ? "" : value}
              min={minLimit}
              max={maxLimit}
              onChange={handleInputChange}
            />
            <span className="text-sm">{t("common.rows.self")}</span>
          </div>
        </div>
      </PopoverContent>
    </Popover>
  );
}
