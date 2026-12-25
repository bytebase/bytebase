import { ChevronDown } from "lucide-react";
import { type ReactNode, useLayoutEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { cn } from "@/lib/utils";
import { Button } from "./button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "./dropdown-menu";
import { Tabs, TabsList, TabsTrigger } from "./tabs";

type Section = { value: string; label: string; disabled?: boolean };

const normalGap = 16;
const compactGap = 4;

// Reserve the selected tab first. A choice from More replaces the last
// visible tab rather than moving the whole strip.
function fit(width: number, widths: number[], active: number, more: number) {
  const total = widths.reduce((sum, item) => sum + item, 0);
  const gaps = widths.length - 1;
  if (!width || total + gaps * normalGap <= width)
    return { count: widths.length, compact: false };
  if (total + gaps * compactGap <= width)
    return { count: widths.length, compact: true };

  let left = width - more - compactGap;
  let count = 0;
  if (active >= 0) {
    left -= widths[active];
    count++;
  }
  for (const [index, size] of widths.entries()) {
    if (index === active) continue;
    left -= size + (count ? compactGap : 0);
    if (left < 0) break;
    count++;
  }
  return { count: Math.max(1, count), compact: true };
}

export function SectionTabs({
  items,
  value,
  onValueChange,
  children,
  className,
}: {
  items: Section[];
  value: string | null;
  onValueChange: (value: string) => void;
  children?: ReactNode;
  className?: string;
}) {
  const { t } = useTranslation();
  const row = useRef<HTMLDivElement>(null);
  const sizing = useRef<HTMLDivElement>(null);
  const picked = useRef(false);
  const [layout, setLayout] = useState({ count: Infinity, compact: false });
  const active = items.findIndex((item) => item.value === value);
  const hiddenCount = Math.max(0, items.length - layout.count);
  const more = `${t("common.more")} (${hiddenCount})`;

  useLayoutEffect(() => {
    const host = row.current;
    const ruler = sizing.current;
    if (!host || !ruler) return;
    const measure = () => {
      const sizes = Array.from(
        ruler.children,
        (el) => el.getBoundingClientRect().width
      );
      const trigger = sizes.pop() ?? 0;
      const next = fit(host.clientWidth, sizes, active, trigger);
      setLayout((old) =>
        old.count === next.count && old.compact === next.compact ? old : next
      );
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(host);
    for (const item of ruler.children) observer.observe(item);
    return () => observer.disconnect();
  }, [active, items]);

  const visible = (index: number) =>
    index === active || index < layout.count - (active >= layout.count ? 1 : 0);

  return (
    <Tabs
      value={value}
      onValueChange={(v) => {
        if (typeof v === "string") onValueChange(v);
      }}
      className={className}
    >
      <div
        ref={row}
        className="relative flex min-w-0 items-center gap-1 border-b border-control-border"
      >
        {/* Measure intrinsic widths even for tabs that are only in the closed menu. */}
        <div
          aria-hidden="true"
          ref={sizing}
          className="invisible absolute inset-x-0 top-0 flex h-0 overflow-hidden whitespace-nowrap text-sm font-medium"
        >
          {items.map((item, index) => (
            <span
              key={item.value}
              data-label={item.label}
              className={cn(
                "shrink-0 px-1 before:content-[attr(data-label)]",
                index === active && "font-semibold"
              )}
            />
          ))}
          <span
            data-label={`${t("common.more")} (${items.length - 1})`}
            className="flex shrink-0 items-center gap-1 px-2 tabular-nums before:content-[attr(data-label)]"
          >
            <ChevronDown className="size-4" />
          </span>
        </div>
        <TabsList
          className="min-w-0 flex-1 border-b-0"
          style={{ columnGap: layout.compact ? compactGap : normalGap }}
        >
          {items.map(
            (item, index) =>
              visible(index) && (
                <TabsTrigger
                  key={item.value}
                  value={item.value}
                  disabled={item.disabled}
                  className="min-h-9 max-w-full shrink-0 wrap-anywhere py-1.5"
                >
                  {item.label}
                </TabsTrigger>
              )
          )}
        </TabsList>
        {hiddenCount > 0 && (
          <DropdownMenu
            onOpenChange={(open) => {
              if (open) picked.current = false;
            }}
          >
            <DropdownMenuTrigger
              render={
                <Button
                  type="button"
                  appearance="secondary"
                  size="sm"
                  className="shrink-0 gap-1 px-2 text-sm font-medium tabular-nums data-[popup-open]:bg-control-bg"
                />
              }
            >
              {more}
              <ChevronDown aria-hidden="true" className="size-4" />
            </DropdownMenuTrigger>
            <DropdownMenuContent
              finalFocus={() =>
                picked.current
                  ? row.current?.querySelector<HTMLElement>(
                      '[aria-selected="true"]'
                    )
                  : true
              }
            >
              {items.map(
                (item, index) =>
                  !visible(index) && (
                    <DropdownMenuItem
                      key={item.value}
                      disabled={item.disabled}
                      className="whitespace-normal wrap-anywhere"
                      onClick={() => {
                        picked.current = true;
                        onValueChange(item.value);
                      }}
                    >
                      {item.label}
                    </DropdownMenuItem>
                  )
              )}
            </DropdownMenuContent>
          </DropdownMenu>
        )}
      </div>
      {children}
    </Tabs>
  );
}
