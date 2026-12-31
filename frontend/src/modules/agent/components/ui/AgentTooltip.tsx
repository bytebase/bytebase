import { Tooltip as BaseTooltip } from "@base-ui/react/tooltip";
import type { ReactElement, ReactNode } from "react";
import { getLayerRoot, LAYER_SURFACE_CLASS } from "@/components/ui/layer";

interface TooltipProps {
  readonly content: ReactNode;
  readonly children: ReactNode;
  readonly render?: ReactElement;
  readonly side?: "top" | "bottom" | "left" | "right";
  readonly delayDuration?: number;
}

export function AgentTooltip({
  content,
  children,
  render,
  side = "top",
  delayDuration = 100,
}: TooltipProps) {
  if (!content && !render) {
    return <>{children}</>;
  }

  return (
    <BaseTooltip.Root disabled={!content}>
      <BaseTooltip.Trigger
        delay={delayDuration}
        render={render ?? <span className="inline-flex" />}
      >
        {children}
      </BaseTooltip.Trigger>
      {content ? (
        <BaseTooltip.Portal container={getLayerRoot("agent")}>
          <BaseTooltip.Positioner
            positionMethod="fixed"
            side={side}
            sideOffset={4}
            className={LAYER_SURFACE_CLASS}
          >
            <BaseTooltip.Popup
              role="tooltip"
              data-agent-tooltip-content
              className="max-w-[min(14rem,calc(100vw-1rem))] wrap-anywhere rounded-xs bg-main px-2.5 py-1.5 text-xs text-main-text"
            >
              {content}
              <BaseTooltip.Arrow className="fill-main" />
            </BaseTooltip.Popup>
          </BaseTooltip.Positioner>
        </BaseTooltip.Portal>
      ) : null}
    </BaseTooltip.Root>
  );
}
