import { ChevronDown } from "lucide-react";
import type { ReactNode, RefObject } from "react";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { BytebaseLogo } from "@/components/BytebaseLogo";
import { MCPModeBadge } from "@/components/mcp/MCPModeBadge";
import type { MCPMode } from "@/components/mcp/mcpPolicy";
import { Collapsible, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Separator } from "@/components/ui/separator";
import { cn } from "@/lib/utils";
import { MCPConsentEdgeContext, MCPConsentPanel } from "./MCPConsentMotion";

interface CardProps {
  readonly title: ReactNode;
  /** Left out where the title says everything the header needs to. */
  readonly description?: ReactNode;
  /** What the decision is about: the workspace and the account, and the mode where one is known. */
  readonly facts: ReactNode;
  readonly footer: ReactNode;
  readonly children: ReactNode;
  /** Names the body while it scrolls on its own. */
  readonly label: string;
  /**
   * Keeps the header on screen too, with the body scrolling on its own. Only for
   * a header whose height is bounded: it is never scrolled away.
   */
  readonly framed?: boolean;
}

/**
 * The consent card's three parts. The footer stays on screen in windows at least
 * 30rem high, and a framed card fills windows at least 40rem high
 * (docs/design/mcp-consent-layout.md, D1).
 */
export function MCPConsentCard({
  title,
  description,
  facts,
  footer,
  children,
  label,
  framed = false,
}: CardProps) {
  const pageRef = useRef<HTMLDivElement>(null);
  const headerRef = useRef<HTMLDivElement>(null);
  const bodyRef = useRef<HTMLDivElement>(null);
  const footerRef = useRef<HTMLDivElement>(null);
  const fits = useBodyFits(framed, pageRef, headerRef, bodyRef, footerRef);
  const frame = framed && fits;

  return (
    <div
      ref={pageRef}
      className={cn(
        "flex min-h-dvh flex-col items-center justify-center-safe px-4 py-4 roomy:py-8",
        // Anchoring would hold the row below an opening fold, and push the row
        // that was clicked out of the window.
        "[overflow-anchor:none]",
        frame && "tall:h-dvh"
      )}
    >
      <div
        data-testid="oauth2-consent-card"
        className={cn(
          "w-full max-w-2xl rounded-sm border border-control-border bg-background",
          frame && "tall:flex tall:min-h-0 tall:flex-col"
        )}
      >
        <div
          ref={headerRef}
          className="flex shrink-0 flex-col gap-3 border-b border-block-border px-4 py-3 sm:gap-4 sm:px-6 sm:py-4"
        >
          <div className="flex flex-col gap-1 sm:flex-row-reverse sm:items-start sm:justify-between sm:gap-4">
            <BytebaseLogo className="h-5 snug-phone:hidden sm:h-7" />
            <div className="flex min-w-0 flex-col gap-1">
              <h1 className="text-lg font-semibold text-main">{title}</h1>
              {description && (
                <p className="text-control text-pretty">{description}</p>
              )}
            </div>
          </div>
          <Separator />
          <div className="flex flex-col gap-2">{facts}</div>
        </div>
        <CardBody ref={bodyRef} label={label} framed={frame}>
          <MCPConsentEdgeContext.Provider value={footerRef}>
            {children}
          </MCPConsentEdgeContext.Provider>
        </CardBody>
        <div
          ref={footerRef}
          className="bottom-0 z-10 shrink-0 rounded-b-sm bg-background pinnable:sticky"
        >
          {footer}
        </div>
      </div>
    </div>
  );
}

const MIN_BODY_REM = 6;

/**
 * Whether the window leaves the body of a framed card at least 6rem between the
 * header and footer; where it does not, the page scrolls instead (D1). What
 * scrolls takes over the other's offset, so that nothing on screen jumps (D22).
 */
function useBodyFits(
  framed: boolean,
  pageRef: RefObject<HTMLDivElement | null>,
  headerRef: RefObject<HTMLDivElement | null>,
  bodyRef: RefObject<HTMLDivElement | null>,
  footerRef: RefObject<HTMLDivElement | null>
) {
  const [fits, setFits] = useState(true);
  const leftRef = useRef<{ offset: number; inView?: Element }>({ offset: 0 });

  useLayoutEffect(() => {
    const page = pageRef.current;
    const header = headerRef.current;
    const footer = footerRef.current;
    if (!framed || !page || !header || !footer) return;
    const check = () => {
      const body = bodyRef.current;
      const focused = document.activeElement;
      // The whole option, not only its radio.
      const control = focused?.closest("label") ?? focused;
      leftRef.current = {
        offset: window.scrollY + (body?.scrollTop ?? 0),
        inView:
          control && body?.contains(control) && isInView(control, body, footer)
            ? control
            : undefined,
      };
      const style = getComputedStyle(page);
      const rem = Number.parseFloat(
        getComputedStyle(document.documentElement).fontSize
      );
      const room =
        window.innerHeight -
        Number.parseFloat(style.paddingTop) -
        Number.parseFloat(style.paddingBottom);
      // The card's top and bottom borders.
      const borders = 2;
      setFits(
        header.offsetHeight +
          footer.offsetHeight +
          MIN_BODY_REM * rem +
          borders <=
          room
      );
    };
    check();
    const observer = new ResizeObserver(check);
    observer.observe(header);
    observer.observe(footer);
    // Rendered within the resize, so that the panels take the new layout as part
    // of it and do not ease into it.
    const onResize = () => flushSync(check);
    window.addEventListener("resize", onResize);
    return () => {
      observer.disconnect();
      window.removeEventListener("resize", onResize);
    };
  }, [framed, pageRef, headerRef, bodyRef, footerRef]);

  const fitted = useRef(fits);
  useLayoutEffect(() => {
    if (fitted.current === fits) return;
    fitted.current = fits;
    if (fits) {
      bodyRef.current?.scrollTo(0, leftRef.current.offset);
    } else {
      window.scrollTo(0, leftRef.current.offset);
    }
    // The header covers more once it stays on screen.
    leftRef.current.inView?.scrollIntoView?.({ block: "nearest" });
  }, [fits, bodyRef]);

  return fits;
}

function isInView(control: Element, body: Element, footer: Element) {
  const { top, bottom } = control.getBoundingClientRect();
  // Zero where the page scrolls and the top of the body has left the window.
  const start = Math.max(0, body.getBoundingClientRect().top);
  return bottom > start && top < footer.getBoundingClientRect().top;
}

function CardBody({
  ref,
  label,
  framed,
  children,
}: Required<Pick<CardProps, "label" | "framed" | "children">> & {
  readonly ref: RefObject<HTMLDivElement | null>;
}) {
  const [scrolls, setScrolls] = useState(false);

  useEffect(() => {
    const el = ref.current;
    if (!el || !framed) return;
    const check = () =>
      setScrolls(
        getComputedStyle(el).overflowY === "auto" &&
          el.scrollHeight > el.clientHeight
      );
    const observer = new ResizeObserver(check);
    observer.observe(el);
    for (const child of el.children) observer.observe(child);
    return () => observer.disconnect();
  }, [ref, framed]);

  return (
    <div
      ref={ref}
      data-testid="oauth2-consent-body"
      className={cn(
        "flex flex-col gap-4 px-4 py-3 sm:px-6 sm:py-4",
        // Relative, so absolutely placed text such as sr-only labels scrolls
        // inside the body rather than lengthening the page.
        framed &&
          "tall:scroll-shade tall:relative tall:overflow-y-auto tall:[overflow-anchor:none]"
      )}
      // Not every browser makes a scroller reachable by keyboard by itself.
      // Read with framed: picking a permission can unframe the card after
      // the body last measured itself.
      {...(framed && scrolls
        ? { role: "region", "aria-label": label, tabIndex: 0 }
        : {})}
    >
      {children}
    </div>
  );
}

/** Equal halves of a phone's width, at the right of a wider card. */
export const MCP_CONSENT_ACTION_CLASS = "flex-1 sm:min-w-38 sm:flex-none";

export function MCPConsentActions({
  children,
}: {
  readonly children: ReactNode;
}) {
  return (
    <div className="flex gap-2 border-t border-block-border px-4 py-3 sm:justify-end sm:px-6 sm:py-4">
      {children}
    </div>
  );
}

/** The gap and label column shared by the header's facts and the body's summary. */
export const MCP_CONSENT_FACT_CLASS = "sm:gap-6";
export const MCP_CONSENT_FACT_COLUMN_CLASS = "sm:w-58 sm:shrink-0";
const FACT_CLASS = MCP_CONSENT_FACT_CLASS;
const FACT_LABEL_CLASS = cn(
  "text-sm font-medium text-control-light",
  MCP_CONSENT_FACT_COLUMN_CLASS
);

/** A line of small print in the footer, ruled off from what is above it. */
export const MCP_CONSENT_FOOTER_LINE_CLASS =
  "border-t border-block-border px-4 py-2 text-xs text-control sm:px-6";

/** A label above its value on a phone, beside it on a wider window. */
export function MCPConsentFact({
  icon,
  label,
  children,
}: {
  readonly icon: ReactNode;
  readonly label: string;
  readonly children: ReactNode;
}) {
  return (
    <div className={cn("flex items-center gap-3", FACT_CLASS)}>
      <span className="shrink-0 sm:hidden" aria-hidden="true">
        {icon}
      </span>
      <div className="flex min-w-0 flex-1 flex-col has-[[role=combobox]]:gap-y-1 sm:contents">
        <p className={FACT_LABEL_CLASS}>{label}</p>
        <div className="min-w-0 sm:flex-1">{children}</div>
      </div>
    </div>
  );
}

/** The folds at the end of the body, ruled off from each other. */
export function MCPConsentFolds({
  children,
}: {
  readonly children: ReactNode;
}) {
  return <div className="border-b border-block-border">{children}</div>;
}

/** A row that says what it holds while closed, and opens to all of it. */
export function MCPConsentFold({
  label,
  value,
  children,
}: {
  readonly label: string;
  readonly value: ReactNode;
  readonly children: ReactNode;
}) {
  const [open, setOpen] = useState(false);
  return (
    <Collapsible
      open={open}
      onOpenChange={setOpen}
      className="border-t border-block-border"
    >
      <CollapsibleTrigger className="group min-h-11 gap-x-3 text-sm">
        <span className="shrink-0 font-medium text-main">{label}</span>
        <span className="ml-auto min-w-0 truncate text-control">{value}</span>
        <ChevronDown
          className="size-4 shrink-0 text-control-light transition-transform duration-200 group-data-[panel-open]:rotate-180 motion-reduce:transition-none"
          aria-hidden="true"
        />
      </CollapsibleTrigger>
      <MCPConsentPanel open={open}>
        <div className="pb-3">{children}</div>
      </MCPConsentPanel>
    </Collapsible>
  );
}

export function MCPConsentMode({
  label,
  mode,
}: {
  readonly label: string;
  readonly mode: MCPMode;
}) {
  return (
    <div
      className={cn("flex flex-wrap items-center gap-x-2 gap-y-1", FACT_CLASS)}
    >
      <p className={FACT_LABEL_CLASS}>{label}</p>
      <div className="flex">
        <MCPModeBadge mode={mode} />
      </div>
    </div>
  );
}

export interface MCPConsentLine {
  readonly key: string;
  readonly icon: ReactNode;
  readonly text: string;
}

export function MCPConsentLines({
  lines,
}: {
  readonly lines: readonly MCPConsentLine[];
}) {
  return (
    <ul role="list" className="flex flex-col gap-2 text-sm text-main">
      {lines.map((line) => (
        <li key={line.key} className="flex items-start gap-2">
          <span className="mt-0.5 shrink-0" aria-hidden="true">
            {line.icon}
          </span>
          <span>{line.text}</span>
        </li>
      ))}
    </ul>
  );
}
