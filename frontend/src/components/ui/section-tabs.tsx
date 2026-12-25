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

function fit(
  width: number,
  widths: number[],
  active: number,
  focused: number,
  more: number
) {
  const total = widths.reduce((sum, item) => sum + item, 0);
  const gaps = widths.length - 1;
  if (!width || total + gaps * normalGap <= width)
    return { visible: null, compact: false };
  if (total + gaps * compactGap <= width)
    return { visible: null, compact: true };

  let left = width - more - compactGap;
  // Manual activation lets focus and selection be on different tabs.
  const visible = new Set<number>();
  for (const index of [active, focused, ...widths.keys()]) {
    if (index < 0 || visible.has(index)) continue;
    const size = widths[index] + (visible.size ? compactGap : 0);
    if (visible.size && left < size) {
      if (index === focused) continue;
      break;
    }
    visible.add(index);
    left -= size;
  }
  return { visible, compact: true };
}

const enabledItem = '[role="menuitem"]:not([aria-disabled="true"])';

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
  const menu = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const previousFocus = useRef<HTMLElement | null>(null);
  const [layout, setLayout] = useState<ReturnType<typeof fit>>({
    visible: null,
    compact: false,
  });
  const active = items.findIndex((item) => item.value === value);
  const hiddenCount = layout.visible ? items.length - layout.visible.size : 0;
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
      const triggerWidth = sizes.pop() ?? 0;
      const focus = document.activeElement;
      previousFocus.current =
        focus instanceof HTMLElement &&
        (host.contains(focus) || menu.current?.contains(focus))
          ? focus
          : null;
      const focused = previousFocus.current?.matches('[role="tab"]')
        ? Number(previousFocus.current.dataset.sectionIndex)
        : -1;
      setLayout(fit(host.clientWidth, sizes, active, focused, triggerWidth));
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(host);
    for (const item of ruler.children) observer.observe(item);
    return () => observer.disconnect();
  }, [active, items]);

  useLayoutEffect(() => {
    const lost = previousFocus.current;
    previousFocus.current = null;
    if (!lost || lost.isConnected || document.activeElement !== document.body)
      return;

    // Restore focus only when this reflow removed the user's control.
    const host = row.current;
    const target =
      menu.current?.querySelector<HTMLElement>(enabledItem) ??
      trigger.current ??
      host?.querySelector<HTMLElement>(
        `[role="tab"][data-section-index="${lost.dataset.sectionIndex}"]`
      ) ??
      host?.querySelector<HTMLElement>('[aria-selected="true"]') ??
      host?.querySelector<HTMLElement>('[role="tab"]:not(:disabled)');
    target?.focus();
  }, [layout]);

  const visible = (index: number) =>
    index === active || !layout.visible || layout.visible.has(index);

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
                  data-section-index={index}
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
              ref={trigger}
              onKeyDown={(event) => {
                // Base UI can still have focus on More during the opening frame.
                if (
                  !menu.current ||
                  (event.key !== "Home" && event.key !== "End")
                )
                  return;
                const options =
                  menu.current.querySelectorAll<HTMLElement>(enabledItem);
                event.preventDefault();
                options[event.key === "Home" ? 0 : options.length - 1]?.focus();
              }}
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
              ref={menu}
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
                      data-section-index={index}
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
