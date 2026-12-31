import {
  createContext,
  type ReactNode,
  type RefObject,
  useContext,
  useInsertionEffect,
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

interface Change {
  readonly panel: HTMLElement;
  readonly height: number;
  readonly edge: () => number;
  readonly moveRef: RefObject<Animation | undefined>;
  readonly closing: boolean;
}

let changes: Change[] = [];

const isWaiting = (panel: HTMLElement) =>
  changes.some((change) => change.panel === panel);

// Zero where the person asked for less motion.
const eases = (panel: HTMLElement) =>
  Number.parseFloat(getComputedStyle(panel).transitionDuration) > 0;

/** Waits for the rest of what the click changed, but not for a frame. */
function moveWithOthers(change: Change, painted: number) {
  if (changes.length === 0) queueMicrotask(moveTogether);
  if (!isWaiting(change.panel)) change.panel.style.height = `${painted}px`;
  changes = [...changes.filter(({ panel }) => panel !== change.panel), change];
}

/**
 * Moves the panels that one click changed. Until here each holds its last height,
 * so that they are all measured on the page as it was painted.
 */
function moveTogether() {
  const pending = changes.filter(({ panel }) => panel.isConnected);
  changes = [];
  const seen = pending.map((change) => {
    const { top, height } = change.panel.getBoundingClientRect();
    const room = Math.max(0, change.edge() - top);
    const from = Math.min(height, room);
    return { ...change, painted: height, from, clipped: height > room };
  });
  for (const { panel, painted, moveRef } of seen) {
    // Until now a move that was under way kept it at this height.
    panel.style.height = `${painted}px`;
    moveRef.current?.cancel();
  }

  // No one sees the end of these move.
  const unseen = seen.filter((it) => it.clipped && it.height > it.from);
  for (const { panel } of unseen) panel.style.height = "";

  const moving = seen.filter((it) => !unseen.includes(it));
  // What shrinks keeps its painted height here: laid out shorter for a moment,
  // the page would lose its scroll offset.
  const growing = moving.filter((it) => it.height > it.from);
  for (const { panel, height } of growing) panel.style.height = `${height}px`;
  const moves = moving.map((it) => {
    const room = Math.max(0, it.edge() - it.panel.getBoundingClientRect().top);
    return { ...it, to: Math.min(it.height, room) };
  });
  const duration = Math.max(
    ...moves.map(({ from, to }) => moveDuration(from, to))
  );
  for (const { panel, from, to, closing, moveRef } of moves) {
    panel.style.height = "";
    moveRef.current = panel.animate(
      { height: [`${from}px`, `${to}px`], overflowY: ["clip", "clip"] },
      {
        id: MOVE_ID,
        duration,
        easing: "ease",
        // Closed until the Collapsible takes the panel away.
        fill: closing ? "forwards" : "none",
      }
    );
  }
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
  // The height it has, or is moving to.
  const lastRef = useRef<number>(undefined);
  const followedRef = useRef<Animation>(undefined);

  const update = (atOnce = false) => {
    const panel = panelRef.current;
    const content = contentRef.current;
    const last = lastRef.current;
    if (!panel || !content) {
      lastRef.current = 0;
      return;
    }
    const height = open ? content.offsetHeight : 0;
    lastRef.current = height;
    if (last === undefined || last === height) {
      if (!isWaiting(panel)) panel.style.height = "";
      return;
    }

    // A panel inside that moves is followed, or this one would trail behind it.
    const followed = content
      .getAnimations?.({ subtree: true })
      .find(({ id, playState }) => id === MOVE_ID && playState === "running");
    if (followed && followed !== followedRef.current) {
      followedRef.current = followed;
      // Its last step, taken before the browser tells of the new size. A move
      // cut short is followed by another, or by a new size.
      followed.finished.then(
        () => updateRef.current(true),
        () => {}
      );
    }
    if (atOnce || followed || !eases(panel)) {
      panel.style.height = "";
      moveRef.current?.cancel();
      return;
    }
    const edge = () =>
      Math.min(
        window.innerHeight,
        edgeRef?.current?.getBoundingClientRect().top ?? Infinity
      );
    moveWithOthers({ panel, height, edge, moveRef, closing: !open }, last);
  };
  const updateRef = useRef(update);

  // Holds the height it was painted with, before this or any other panel is
  // measured: laid out shorter even once, the page would lose its scroll offset.
  const hold = () => {
    const panel = panelRef.current;
    const last = lastRef.current;
    if (panel && last !== undefined && !isWaiting(panel) && eases(panel)) {
      panel.style.height = `${last}px`;
    }
  };
  const holdRef = useRef(hold);

  // Before the layout effects, which measure.
  useInsertionEffect(() => {
    holdRef.current = hold;
    hold();
  });

  // After every render, before the browser lays out what it changed.
  useLayoutEffect(() => {
    updateRef.current = update;
    update();
  });

  // Not told by a change of width: a scrollbar that comes or goes makes one too.
  useLayoutEffect(() => {
    let frame = 0;
    const onResize = () => {
      updateRef.current(true);
      // Again once the page has rendered what the resize led to.
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(() => updateRef.current(true));
    };
    window.addEventListener("resize", onResize);
    return () => {
      cancelAnimationFrame(frame);
      window.removeEventListener("resize", onResize);
    };
  }, []);

  // What changes without a render of this panel, such as names that arrive. The
  // browser tells of a new size only once the page is laid out, too late to hold;
  // of new content it tells before.
  useLayoutEffect(() => {
    const content = contentRef.current;
    if (!open || !content) return;
    const mutations = new MutationObserver(() => {
      holdRef.current();
      updateRef.current();
    });
    mutations.observe(content, {
      childList: true,
      subtree: true,
      characterData: true,
    });
    const sizes = new ResizeObserver(() => updateRef.current());
    sizes.observe(content);
    return () => {
      mutations.disconnect();
      sizes.disconnect();
    };
  }, [open]);

  return (
    <CollapsiblePanel
      ref={panelRef}
      inert={!open}
      // The Collapsible keeps a closing panel only if it has a transition, and
      // then until its animations end. Not a transition of height, which would
      // start as the height is measured. Relative, or the sr-only labels inside
      // would keep the page as long as it was until the move ends.
      className="relative transition-opacity duration-200 motion-reduce:duration-0"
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
