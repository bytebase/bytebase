import type { ReactNode } from "react";
import { useEffect, useRef, useState } from "react";
import { BytebaseLogo } from "@/components/BytebaseLogo";
import { MCPModeBadge } from "@/components/mcp/MCPModeBadge";
import type { MCPMode } from "@/components/mcp/mcpPolicy";
import { Separator } from "@/components/ui/separator";
import { cn } from "@/lib/utils";

interface CardProps {
  readonly title: ReactNode;
  /** Left out where the title says everything the header needs to. */
  readonly description?: ReactNode;
  /** What the decision is about: the workspace, and the mode where one is known. */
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
  return (
    <div
      className={cn(
        "flex min-h-dvh flex-col items-center justify-center-safe px-4 py-4 roomy:py-8",
        framed && "tall:h-dvh"
      )}
    >
      <div
        data-testid="oauth2-consent-card"
        className={cn(
          "w-full max-w-2xl rounded-sm border border-control-border bg-background",
          framed && "tall:flex tall:min-h-0 tall:flex-col"
        )}
      >
        <div className="flex shrink-0 flex-col gap-3 border-b border-block-border px-4 py-3 sm:gap-4 sm:px-6 sm:py-4">
          <div className="flex flex-col gap-1 sm:flex-row-reverse sm:items-start sm:justify-between sm:gap-4">
            <BytebaseLogo className="h-5 snug-phone:hidden sm:h-7" />
            <div className="flex min-w-0 flex-col gap-1">
              <h1 className="text-xl font-semibold text-main">{title}</h1>
              {description && (
                <p className="text-control text-pretty">{description}</p>
              )}
            </div>
          </div>
          <Separator />
          <div className="flex flex-col gap-2">{facts}</div>
        </div>
        <CardBody label={label} framed={framed}>
          {children}
        </CardBody>
        <div className="bottom-0 z-10 shrink-0 rounded-b-sm bg-background pinnable:sticky">
          {footer}
        </div>
      </div>
    </div>
  );
}

function CardBody({
  label,
  framed,
  children,
}: Required<Pick<CardProps, "label" | "framed" | "children">>) {
  const ref = useRef<HTMLDivElement>(null);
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
  }, [framed]);

  return (
    <div
      ref={ref}
      data-testid="oauth2-consent-body"
      className={cn(
        "flex flex-col gap-4 px-4 py-3 sm:gap-6 sm:px-6 sm:py-4",
        // Where header and footer leave less than this, the page scrolls instead.
        framed && "tall:scroll-shade tall:min-h-24 tall:overflow-y-auto"
      )}
      // Not every browser makes a scroller reachable by keyboard by itself.
      {...(scrolls ? { role: "region", "aria-label": label, tabIndex: 0 } : {})}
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

const FACT_CLASS = "sm:grid sm:grid-cols-[14.5rem_minmax(0,1fr)] sm:gap-6";
const FACT_LABEL_CLASS = "text-control-light sm:text-sm";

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
      <div className="min-w-0 flex-1 sm:contents">
        <p className={cn("text-xs", FACT_LABEL_CLASS)}>{label}</p>
        {children}
      </div>
    </div>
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
      <p className={cn("text-sm", FACT_LABEL_CLASS)}>{label}</p>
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
  caption = false,
}: {
  readonly lines: readonly MCPConsentLine[];
  /** Set as captions, for lines pinned beside the buttons. */
  readonly caption?: boolean;
}) {
  return (
    <ul
      role="list"
      className={cn(
        "flex flex-col",
        caption ? "gap-1 text-xs text-control" : "gap-2 text-sm text-main"
      )}
    >
      {lines.map((line) => (
        <li key={line.key} className="flex items-start gap-2">
          <span
            className={cn("shrink-0", !caption && "mt-0.5")}
            aria-hidden="true"
          >
            {line.icon}
          </span>
          <span>{line.text}</span>
        </li>
      ))}
    </ul>
  );
}
