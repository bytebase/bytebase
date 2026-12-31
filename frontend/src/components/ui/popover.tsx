import { Popover as BasePopover } from "@base-ui/react/popover";
import type { ComponentProps } from "react";
import { popoverBoundsClassName } from "@/components/ui/styles.stylex";
import { cn } from "@/lib/utils";
import { getLayerRoot, LAYER_SURFACE_CLASS } from "./layer";

// ---- Root ----
const Popover = BasePopover.Root;

// ---- Trigger ----
const PopoverTrigger = BasePopover.Trigger;

// ---- Portal + Positioner + Popup ----
function PopoverContent({
  className,
  children,
  side = "bottom",
  align = "end",
  sideOffset = 4,
  collisionAvoidance,
  anchor,
  positionMethod,
  layer = "overlay",
  ref,
  ...props
}: ComponentProps<typeof BasePopover.Popup> & {
  side?: ComponentProps<typeof BasePopover.Positioner>["side"];
  align?: ComponentProps<typeof BasePopover.Positioner>["align"];
  sideOffset?: ComponentProps<typeof BasePopover.Positioner>["sideOffset"];
  collisionAvoidance?: ComponentProps<
    typeof BasePopover.Positioner
  >["collisionAvoidance"];
  anchor?: ComponentProps<typeof BasePopover.Positioner>["anchor"];
  positionMethod?: ComponentProps<
    typeof BasePopover.Positioner
  >["positionMethod"];
  layer?: "overlay" | "agent";
}) {
  return (
    <BasePopover.Portal container={getLayerRoot(layer)}>
      <BasePopover.Positioner
        side={side}
        align={align}
        sideOffset={sideOffset}
        collisionAvoidance={collisionAvoidance}
        anchor={anchor}
        positionMethod={positionMethod}
        className={LAYER_SURFACE_CLASS}
      >
        <BasePopover.Popup
          ref={ref}
          className={cn(
            popoverBoundsClassName,
            "rounded-sm border border-control-border bg-background p-3 shadow-md text-sm text-control",
            "focus:outline-hidden",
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

export { Popover, PopoverContent, PopoverTrigger };
