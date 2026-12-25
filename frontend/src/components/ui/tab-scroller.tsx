import { ChevronLeft, ChevronRight } from "lucide-react";
import {
  type ReactNode,
  type Ref,
  useImperativeHandle,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { cn } from "@/lib/utils";
import { IconButton } from "./icon-button";

const selectedTab = '[role="tab"][aria-selected="true"],[data-tab-active]';

// Scroll only the strip, not the page or an enclosing editor.
function reveal(view: HTMLElement, target: Element | null) {
  if (!target || !view.contains(target)) return;
  const bounds = view.getBoundingClientRect();
  const tab = target.getBoundingClientRect();
  const left = tab.left - bounds.left;
  const pinned = view.querySelector("[data-tab-trailing]");
  const end =
    pinned && !pinned.contains(target)
      ? pinned.getBoundingClientRect().left
      : bounds.right;
  const right = tab.right - end;
  if (left < 0 || right > 0) {
    view.scrollLeft += left < 0 || tab.width > bounds.width ? left : right;
  }
}

export function TabScroller({
  children,
  className,
  viewportRef,
  onScroll,
}: {
  children: ReactNode;
  className?: string;
  viewportRef?: Ref<HTMLDivElement>;
  onScroll?: () => void;
}) {
  const { t } = useTranslation();
  const host = useRef<HTMLDivElement>(null);
  const viewport = useRef<HTMLDivElement>(null);
  const pending = useRef<Element | null>(null);
  useImperativeHandle(viewportRef, () => viewport.current!, []);
  const [edges, setEdges] = useState({ left: false, right: false });

  const measure = () => {
    const box = host.current;
    const view = viewport.current;
    if (!box || !view) return;
    // Compare against the space without buttons, so they disappear on expansion.
    const overflow = view.scrollWidth > box.clientWidth;
    const left = overflow && view.scrollLeft > 0;
    const right =
      overflow && view.scrollWidth - view.clientWidth - view.scrollLeft > 0.5;
    setEdges((old) =>
      old.left === left && old.right === right ? old : { left, right }
    );
  };

  // A newly visible chevron takes space from the viewport. Recheck the
  // target after layout, but never snap back during manual scrolling.
  useLayoutEffect(() => {
    if (viewport.current && pending.current) {
      reveal(viewport.current, pending.current);
      pending.current = null;
    }
  }, [edges]);

  const show = (target: Element | null) => {
    const view = viewport.current;
    if (!view) return;
    pending.current = target;
    reveal(view, target);
    measure();
  };

  useLayoutEffect(() => {
    const box = host.current;
    const view = viewport.current;
    if (!box || !view) return;
    const sync = () => {
      show(
        view !== document.activeElement && view.contains(document.activeElement)
          ? document.activeElement
          : view.querySelector(selectedTab)
      );
    };
    const resize = new ResizeObserver(sync);
    resize.observe(box);
    if (view.firstElementChild) resize.observe(view.firstElementChild);
    const selection = new MutationObserver(() =>
      show(view.querySelector(selectedTab))
    );
    selection.observe(view, {
      subtree: true,
      attributeFilter: ["aria-selected", "data-tab-active"],
    });
    sync();
    return () => {
      resize.disconnect();
      selection.disconnect();
    };
  }, []);

  const scroll = (direction: number, keyboard: boolean) => {
    const view = viewport.current;
    if (view && host.current) {
      const step = Math.min(view.clientWidth, host.current.clientWidth * 0.8);
      view.scrollBy({ left: direction * step });
      if (
        keyboard &&
        (view.scrollLeft <= 0 ||
          view.scrollLeft + view.clientWidth >= view.scrollWidth)
      ) {
        // The button at this end is about to disappear.
        requestAnimationFrame(() => {
          const opposite =
            direction > 0
              ? view.previousElementSibling
              : view.nextElementSibling;
          if (opposite instanceof HTMLElement) opposite.focus();
        });
      }
    }
  };

  return (
    <div ref={host} className={cn("flex min-w-0 items-center", className)}>
      {edges.left && (
        <IconButton
          type="button"
          icon={ChevronLeft}
          tooltip
          aria-label={t("common.scroll-tabs-left")}
          className="shrink-0"
          onClick={(event) => scroll(-1, event.detail === 0)}
        />
      )}
      <div
        ref={viewport}
        data-testid="tab-viewport"
        className="hide-scrollbar min-w-0 flex-1 overflow-x-auto overflow-y-hidden"
        onFocusCapture={(e) => show(e.target)}
        onScroll={() => {
          pending.current = null;
          measure();
          onScroll?.();
        }}
      >
        {children}
      </div>
      {edges.right && (
        <IconButton
          type="button"
          icon={ChevronRight}
          tooltip
          aria-label={t("common.scroll-tabs-right")}
          className="shrink-0"
          onClick={(event) => scroll(1, event.detail === 0)}
        />
      )}
    </div>
  );
}
