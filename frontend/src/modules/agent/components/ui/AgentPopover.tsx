import { Popover as BasePopover } from "@base-ui/react/popover";
import type { ComponentProps } from "react";
import { getLayerRoot, LAYER_SURFACE_CLASS } from "@/components/ui/layer";
import { popoverBoundsClassName } from "@/components/ui/styles.stylex";
import { cn } from "@/lib/utils";

export const AgentPopover = BasePopover.Root;
export const AgentPopoverTrigger = BasePopover.Trigger;
export const AgentPopoverTitle = BasePopover.Title;
export const AgentPopoverClose = BasePopover.Close;

export function AgentPopoverContent({
  children,
  className,
  side = "top",
  align = "end",
  anchor,
  ...props
}: ComponentProps<typeof BasePopover.Popup> & {
  side?: ComponentProps<typeof BasePopover.Positioner>["side"];
  align?: ComponentProps<typeof BasePopover.Positioner>["align"];
  anchor?: ComponentProps<typeof BasePopover.Positioner>["anchor"];
}) {
  return (
    <BasePopover.Portal container={getLayerRoot("agent")}>
      <BasePopover.Positioner
        positionMethod="fixed"
        anchor={anchor}
        side={side}
        align={align}
        sideOffset={4}
        className={LAYER_SURFACE_CLASS}
      >
        <BasePopover.Popup
          className={cn(
            popoverBoundsClassName,
            "rounded-sm border border-control-border bg-background text-sm text-control shadow-md focus:outline-hidden",
            className
          )}
          {...props}
        >
          {children}
        </BasePopover.Popup>
      </BasePopover.Positioner>
    </BasePopover.Portal>
  );
}
