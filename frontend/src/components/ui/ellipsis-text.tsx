import type { ReactNode } from "react";
import { useEffect, useRef, useState } from "react";
import type { LayerFamily } from "@/components/ui/layer";
import { BlockTooltip } from "@/components/ui/tooltip";
import { cn } from "@/lib/utils";

interface EllipsisTextProps {
  readonly text: string;
  readonly tooltipContent?: ReactNode;
  readonly className?: string;
  readonly children?: ReactNode;
  readonly tooltipLayer?: LayerFamily;
}

/**
 * Renders text (or `children`) with CSS truncation. Shows a tooltip with the
 * full `text` only when the rendered content is actually overflowing.
 *
 * `text` is the source-of-truth string used as both the default rendered
 * content and the tooltip body. Pass `children` to render a richer node
 * (e.g. <HighlightLabelText>) while still tooltip-ing the plain text.
 */
export function EllipsisText({
  text,
  tooltipContent,
  className,
  children,
  tooltipLayer,
}: EllipsisTextProps) {
  const ref = useRef<HTMLSpanElement>(null);
  const [focusable, setFocusable] = useState(false);
  const [open, setOpen] = useState(false);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    // A tab panel or dialog can have a tabindex without owning this label.
    const owner = el.parentElement?.closest<HTMLElement>(
      'a[href],button,[role="button"],[role="link"],[role="tab"],[role="option"],[role="menuitem"]'
    );
    const showOnFocus = () => {
      if (owner?.matches(":focus-visible") && el.scrollWidth > el.clientWidth) {
        setOpen(true);
      }
    };
    const hide = () => setOpen(false);
    const check = () => {
      const clipped = el.scrollWidth > el.clientWidth;
      setFocusable(clipped && !owner);
      if (!clipped) setOpen(false);
    };
    owner?.addEventListener("focus", showOnFocus);
    owner?.addEventListener("blur", hide);
    check();
    const ro = new ResizeObserver(check);
    ro.observe(el);
    return () => {
      owner?.removeEventListener("focus", showOnFocus);
      owner?.removeEventListener("blur", hide);
      ro.disconnect();
    };
  }, [text, children]);

  return (
    <BlockTooltip
      content={tooltipContent ?? text}
      layer={tooltipLayer}
      delayDuration={300}
      open={open}
      onOpenChange={(next) => {
        const el = ref.current;
        const clipped = !!el && el.scrollWidth > el.clientWidth;
        setOpen(next && clipped);
      }}
      popupClassName="whitespace-pre-wrap"
      render={
        <span
          ref={ref}
          tabIndex={focusable ? 0 : undefined}
          className={cn(
            "block truncate",
            focusable &&
              "focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-indicator",
            className
          )}
        />
      }
    >
      {children ?? text}
    </BlockTooltip>
  );
}
