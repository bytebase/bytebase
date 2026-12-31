import { ArrowUpRight, Bot, CircleAlert, X } from "lucide-react";
import {
  type PointerEvent as ReactPointerEvent,
  useId,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { IconButton } from "@/components/ui/icon-button";
import { WINDOW_MARGIN } from "../window";
import {
  AGENT_PREVIEW_GAP,
  AgentPersistentPreview,
} from "./ui/AgentPersistentPreview";

export interface AgentLauncherPosition {
  right: number;
  bottom: number;
}

export interface AgentAttentionPreviewItem {
  chatId: string;
  requestId?: string;
  title: string;
  prompt: string;
}

export function AgentMinimizedLauncher({
  attentionChats = [],
  initialPosition,
  onPositionChange,
  onOpen,
  onOpenChat,
}: {
  attentionChats?: readonly AgentAttentionPreviewItem[];
  initialPosition?: AgentLauncherPosition;
  onPositionChange?: (position: AgentLauncherPosition) => void;
  onOpen: () => void;
  onOpenChat?: (chatId: string) => void;
}) {
  const { t } = useTranslation();
  const previewTitleId = useId();
  const buttonRef = useRef<HTMLButtonElement>(null);
  const previewRef = useRef<HTMLElement>(null);
  const [dismissed, setDismissed] = useState<
    ReadonlyMap<string, string | undefined>
  >(() => new Map());
  const showPreview =
    onOpenChat !== undefined &&
    attentionChats.some(
      ({ chatId, requestId }) =>
        !dismissed.has(chatId) || dismissed.get(chatId) !== requestId
    );
  const [position, setPosition] = useState(
    initialPosition ?? { right: WINDOW_MARGIN, bottom: WINDOW_MARGIN }
  );
  const desiredPositionRef = useRef(position);
  const updatePositionRef = useRef(() => {});
  const dragRef = useRef<{
    pointerId: number;
    x: number;
    y: number;
    right: number;
    bottom: number;
  } | null>(null);
  const suppressClickRef = useRef(false);

  const stopDragging = (event: ReactPointerEvent<HTMLButtonElement>) => {
    if (dragRef.current?.pointerId !== event.pointerId) return;
    dragRef.current = null;
    event.currentTarget.releasePointerCapture(event.pointerId);
  };

  useLayoutEffect(() => {
    const button = buttonRef.current;
    if (!button) return;
    let footers: Element[] = [];
    let headers: Element[] = [];
    const updatePosition = () => {
      const { width, height } = button.getBoundingClientRect();
      const viewportHeight = window.innerHeight;
      let rightOffset = Math.min(
        Math.max(WINDOW_MARGIN, window.innerWidth - WINDOW_MARGIN - width),
        Math.max(WINDOW_MARGIN, desiredPositionRef.current.right)
      );
      const maximumBottom = Math.max(
        WINDOW_MARGIN,
        viewportHeight - WINDOW_MARGIN - height
      );
      let nextBottom = Math.min(
        maximumBottom,
        Math.max(WINDOW_MARGIN, desiredPositionRef.current.bottom)
      );
      // Prefer the space beside a sheet. If it fills the screen, use a free
      // patch of its header, without displacing the title or the close button.
      const header = headers.findLast(
        (element) => element.getBoundingClientRect().width > 0
      );
      if (header && !dragRef.current) {
        const rect = header.getBoundingClientRect();
        const left = window.innerWidth - rightOffset - width;
        if (rect.left < left + width && rect.right > left) {
          const title = header.firstElementChild;
          const actions = title?.nextElementSibling;
          if (rect.left >= width + 2 * WINDOW_MARGIN) {
            rightOffset = window.innerWidth - rect.left + WINDOW_MARGIN;
          } else if (
            rect.right + width + 2 * WINDOW_MARGIN <=
            window.innerWidth
          ) {
            rightOffset =
              window.innerWidth - rect.right - width - WINDOW_MARGIN;
          } else if (title && actions && rect.height >= height) {
            const range = document.createRange();
            // Measure text rather than the flex column, which fills the gap.
            range.selectNodeContents(
              title.childElementCount === 1 ? title.firstElementChild! : title
            );
            const right = actions.getBoundingClientRect().left - WINDOW_MARGIN;
            if (
              range.getBoundingClientRect().right + width + WINDOW_MARGIN <=
              right
            ) {
              rightOffset = window.innerWidth - right;
              nextBottom =
                viewportHeight - rect.top - (rect.height + height) / 2;
            }
          }
        }
      }
      const footerRects = footers
        .filter((footer) => {
          const style = getComputedStyle(footer);
          return style.display !== "none" && style.visibility !== "hidden";
        })
        .map((footer) => ({ footer, rect: footer.getBoundingClientRect() }))
        .filter(({ rect }) => rect.width > 0 && rect.height > 0)
        .sort((a, b) => b.rect.top - a.rect.top);

      const preview = previewRef.current?.getBoundingClientRect();
      // Measure collisions from the resting position, not the displaced button.
      for (const { footer, rect } of footerRects) {
        const right = window.innerWidth - rightOffset;
        const left = right - Math.max(width, preview?.width ?? 0);
        const buttonBottom = viewportHeight - nextBottom;
        const top =
          buttonBottom -
          height -
          (preview ? preview.height + AGENT_PREVIEW_GAP : 0);
        if (
          rect.left < right &&
          rect.right > left &&
          rect.top < buttonBottom &&
          rect.bottom > top
        ) {
          if (footer.matches('[data-slot="sheet-footer"]')) {
            const children = [...footer.children]
              .filter((child) => {
                const style = getComputedStyle(child);
                return (
                  style.display !== "none" && style.visibility !== "hidden"
                );
              })
              .map((child) => child.getBoundingClientRect())
              .filter((child) => child.width > 0 && child.height > 0);
            const dockLeft = Math.max(WINDOW_MARGIN, rect.left + WINDOW_MARGIN);
            const dockRight = dockLeft + width;
            const dockBottom = Math.min(
              viewportHeight - WINDOW_MARGIN,
              rect.top + (rect.height + height) / 2
            );
            if (
              children.length > 0 &&
              dockRight <=
                Math.min(
                  rect.right - WINDOW_MARGIN,
                  window.innerWidth - WINDOW_MARGIN
                ) &&
              dockBottom - height >= Math.max(rect.top, WINDOW_MARGIN) &&
              dockBottom <= rect.bottom &&
              children.every((child) => child.left >= dockRight + WINDOW_MARGIN)
            ) {
              rightOffset = window.innerWidth - dockRight;
              nextBottom = viewportHeight - dockBottom;
              continue;
            }
          }
          nextBottom = Math.min(
            maximumBottom,
            viewportHeight - rect.top + WINDOW_MARGIN
          );
        }
      }
      setPosition((current) =>
        current.right === rightOffset && current.bottom === nextBottom
          ? current
          : { right: rightOffset, bottom: nextBottom }
      );
    };
    updatePositionRef.current = updatePosition;
    const resizeObserver = new ResizeObserver(updatePosition);
    const syncObstacles = () => {
      footers = [
        ...document.querySelectorAll(
          '[data-slot="sticky-action-footer"], [data-slot="sheet-footer"], [data-slot="inline-form-actions"]'
        ),
      ];
      headers = [...document.querySelectorAll('[data-slot="sheet-header"]')];
      resizeObserver.disconnect();
      resizeObserver.observe(button);
      if (previewRef.current) resizeObserver.observe(previewRef.current);
      for (const header of headers) resizeObserver.observe(header);
      for (const footer of footers) resizeObserver.observe(footer);
      updatePosition();
    };
    const mutationObserver = new MutationObserver(syncObstacles);
    mutationObserver.observe(document.body, { childList: true, subtree: true });
    // Ancestor transforms move sheets without changing their observed size.
    const onObstacleTransition = (event: Event) => {
      const target = event.target;
      if (
        target instanceof Element &&
        [...headers, ...footers].some((element) => target.contains(element))
      )
        updatePosition();
    };
    document.addEventListener("transitionend", onObstacleTransition, true);
    document.addEventListener("transitioncancel", onObstacleTransition, true);
    window.addEventListener("resize", updatePosition);
    window.addEventListener("scroll", updatePosition, true);
    syncObstacles();
    return () => {
      updatePositionRef.current = () => {};
      resizeObserver.disconnect();
      mutationObserver.disconnect();
      document.removeEventListener("transitionend", onObstacleTransition, true);
      document.removeEventListener(
        "transitioncancel",
        onObstacleTransition,
        true
      );
      window.removeEventListener("resize", updatePosition);
      window.removeEventListener("scroll", updatePosition, true);
    };
  }, []);

  const button = (
    <Button
      ref={buttonRef}
      type="button"
      size="lg"
      data-agent-window
      aria-label={t("agent.self")}
      title={t("agent.self")}
      className="fixed w-10 cursor-grab touch-none select-none rounded-full px-0 active:cursor-grabbing"
      style={position}
      onPointerDown={(event) => {
        if (event.button !== 0 || !event.isPrimary || dragRef.current) return;
        const rect = event.currentTarget.getBoundingClientRect();
        dragRef.current = {
          pointerId: event.pointerId,
          x: event.clientX,
          y: event.clientY,
          right: window.innerWidth - rect.right,
          bottom: window.innerHeight - rect.bottom,
        };
        suppressClickRef.current = false;
        event.currentTarget.setPointerCapture(event.pointerId);
      }}
      onPointerMove={(event) => {
        const drag = dragRef.current;
        if (!drag || drag.pointerId !== event.pointerId) return;
        const deltaX = event.clientX - drag.x;
        const deltaY = event.clientY - drag.y;
        if (!suppressClickRef.current && Math.hypot(deltaX, deltaY) < 4) return;
        suppressClickRef.current = true;
        desiredPositionRef.current = {
          right: drag.right - deltaX,
          bottom: drag.bottom - deltaY,
        };
        onPositionChange?.(desiredPositionRef.current);
        updatePositionRef.current();
      }}
      onPointerUp={stopDragging}
      onPointerCancel={stopDragging}
      onLostPointerCapture={(event) => {
        if (dragRef.current?.pointerId === event.pointerId) {
          dragRef.current = null;
        }
      }}
      onClick={(event) => {
        if (suppressClickRef.current && event.detail !== 0) {
          suppressClickRef.current = false;
          event.preventDefault();
          return;
        }
        suppressClickRef.current = false;
        onOpen();
      }}
    >
      <Bot className="size-5" aria-hidden="true" />
    </Button>
  );

  return (
    <>
      {button}
      {showPreview && (
        <AgentPersistentPreview anchor={buttonRef}>
          <section
            ref={previewRef}
            aria-labelledby={previewTitleId}
            className="flex max-h-(--available-height) w-80 max-w-(--available-width) flex-col overflow-hidden rounded-sm border border-warning/30 bg-background text-control shadow-md"
            data-agent-attention-preview
          >
            <div className="flex shrink-0 items-center gap-2 border-b border-warning/30 bg-warning/10 pl-3 pr-1 py-1">
              <h2
                id={previewTitleId}
                className="flex min-w-0 flex-1 items-center gap-2 text-sm font-medium text-control"
              >
                <Bot
                  className="size-4 shrink-0 text-accent"
                  aria-hidden="true"
                />
                <span className="min-w-0 wrap-anywhere">
                  {t("agent.attention.needs-input")}
                </span>
              </h2>
              <IconButton
                icon={X}
                appearance="secondary"
                size="sm"
                aria-label={t("common.close")}
                title={t("common.close")}
                className="shrink-0 pointer-coarse:min-h-11 pointer-coarse:min-w-11"
                onClick={() => {
                  setDismissed(
                    new Map(
                      attentionChats.map(({ chatId, requestId }) => [
                        chatId,
                        requestId,
                      ])
                    )
                  );
                  buttonRef.current?.focus({ preventScroll: true });
                }}
              />
            </div>
            <ul className="max-h-48 min-h-0 divide-y divide-block-border overflow-y-auto overscroll-contain">
              {attentionChats.map(({ chatId, title, prompt }) => (
                <li key={chatId}>
                  <Button
                    type="button"
                    size="md"
                    appearance="secondary"
                    title={title}
                    className="h-auto w-full justify-start gap-2 rounded-none py-2 text-left focus-visible:ring-inset focus-visible:ring-offset-0"
                    onClick={() => onOpenChat(chatId)}
                  >
                    <CircleAlert
                      className="size-4 shrink-0 text-warning-hover"
                      aria-hidden="true"
                    />
                    <span className="flex min-w-0 flex-1 flex-col gap-1">
                      <span className="truncate">{title}</span>
                      <span className="line-clamp-2 text-xs font-normal text-control-light wrap-anywhere whitespace-normal">
                        {prompt}
                      </span>
                    </span>
                    <ArrowUpRight
                      className="size-4 shrink-0 text-control-light"
                      aria-hidden="true"
                    />
                  </Button>
                </li>
              ))}
            </ul>
          </section>
        </AgentPersistentPreview>
      )}
    </>
  );
}
