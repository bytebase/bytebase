import {
  createContext,
  type ReactNode,
  type RefObject,
  useContext,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { Collapsible, CollapsiblePanel } from "@/components/ui/collapsible";
import { cn } from "@/lib/utils";

/** Fades in what a click put on the page. */
export const MCP_CONSENT_FADE_IN_CLASS =
  "transition-opacity duration-150 ease-out starting:opacity-0 motion-reduce:transition-none";

/** What covers the end of the content while there is more than fits. */
export const MCPConsentEdgeContext =
  createContext<RefObject<HTMLElement | null> | null>(null);

const MOVE_ID = "mcp-consent-move";

/** Longer for a longer move, so that no move covers its distance in a few frames. */
export function moveDuration(from: number, to: number) {
  const duration = Math.min(300, 160 + Math.abs(to - from) * 0.3);
  return Math.round(to < from ? duration * 0.75 : duration);
}

/**
 * The panel of a Collapsible. Its height eases as it opens, as it closes, and as
 * its content changes, over the part of it that is on screen
 * (docs/design/mcp-consent-layout.md, D22).
 */
export function MCPConsentPanel({
  open,
  children,
}: {
  /** Whether the Collapsible around it is open. */
  readonly open: boolean;
  readonly children: ReactNode;
}) {
  const edgeRef = useContext(MCPConsentEdgeContext);
  const panelRef = useRef<HTMLDivElement>(null);
  const contentRef = useRef<HTMLDivElement>(null);
  const moveRef = useRef<Animation>(undefined);
  // The height and width as last painted, once at rest.
  const lastRef = useRef<{ height: number; width?: number }>(undefined);

  const update = () => {
    const panel = panelRef.current;
    const content = contentRef.current;
    const last = lastRef.current;
    if (!panel || !content) {
      lastRef.current = { height: 0 };
      return;
    }
    const visible = () => {
      const { top, height } = panel.getBoundingClientRect();
      const edge = Math.min(
        window.innerHeight,
        edgeRef?.current?.getBoundingClientRect().top ?? Infinity
      );
      return Math.max(0, Math.min(height, edge - top));
    };

    // Measured with the old height in place: laid out shorter for a moment, the
    // page would lose its scroll offset.
    if (last) {
      panel.style.height = `${last.height}px`;
    }
    const height = open ? content.offsetHeight : 0;
    const width = open ? content.offsetWidth : undefined;
    const from = visible();
    panel.style.height = "";
    lastRef.current = { height, width };
    if (!last || last.height === height) return;

    moveRef.current?.cancel();
    const rewrapped =
      last.width !== undefined && width !== undefined && last.width !== width;
    // A panel inside that moves is followed, or this one would trail behind it.
    const follows = content
      .getAnimations?.({ subtree: true })
      .some(({ id, playState }) => id === MOVE_ID && playState === "running");
    // Zero where the person asked for less motion.
    const moves = Number.parseFloat(getComputedStyle(panel).transitionDuration);
    if (rewrapped || follows || !moves) return;

    let to = height;
    if (height > from) {
      panel.style.height = `${height}px`;
      to = visible();
      panel.style.height = "";
    }
    moveRef.current = panel.animate(
      { height: [`${from}px`, `${to}px`], overflowY: ["clip", "clip"] },
      {
        id: MOVE_ID,
        duration: moveDuration(from, to),
        easing: "ease",
        // Closed until the Collapsible takes the panel away.
        fill: open ? "none" : "forwards",
      }
    );
  };
  const updateRef = useRef(update);

  // After every render, before the browser lays out what it changed.
  useLayoutEffect(() => {
    updateRef.current = update;
    update();
  });

  // What changes without a render of this panel, such as names that arrive.
  useLayoutEffect(() => {
    const content = contentRef.current;
    if (!open || !content) return;
    const observer = new ResizeObserver(() => updateRef.current());
    observer.observe(content);
    return () => observer.disconnect();
  }, [open]);

  return (
    <CollapsiblePanel
      ref={panelRef}
      // The Collapsible keeps a closing panel only if it has a transition, and
      // then until its animations end. Not a transition of height, which would
      // start as the height is measured.
      className="transition-opacity duration-200 motion-reduce:duration-0"
    >
      <div ref={contentRef}>{children}</div>
    </CollapsiblePanel>
  );
}

/**
 * Something that comes and goes with a choice. Its rule and spacing go inside,
 * so that nothing is left of it when it is gone.
 */
export function MCPConsentReveal({
  shown,
  children,
}: {
  readonly shown: boolean;
  readonly children: ReactNode;
}) {
  return (
    <Collapsible open={shown}>
      <MCPConsentPanel open={shown}>{children}</MCPConsentPanel>
    </Collapsible>
  );
}

/** Words that follow a choice: they fade in when they change, not on load. */
export function MCPConsentWords({ children }: { readonly children: string }) {
  const [shown, setShown] = useState({ words: children, changed: false });
  if (shown.words !== children) {
    setShown({ words: children, changed: true });
  }
  return (
    <span
      key={children}
      className={cn(shown.changed && MCP_CONSENT_FADE_IN_CLASS)}
    >
      {children}
    </span>
  );
}
