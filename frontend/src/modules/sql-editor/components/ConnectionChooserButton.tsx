import type { ComponentProps } from "react";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

/**
 * Trigger button shared by the SQL Editor connection controls
 * (`DatabaseChooser` + `ConnectChooser`), which render side by side as one
 * joined, quietly outlined segmented group.
 */
export function ConnectionChooserButton({
  className,
  ...props
}: ComponentProps<typeof Button>) {
  return (
    <Button
      type="button"
      appearance="outline"
      size="sm"
      className={cn(
        "justify-end gap-1.5 px-2",
        "border-control-border text-main hover:bg-control-bg",
        // Joined group: square inner edges, only the group's outer corners
        // round, and inner borders collapse so adjacent segments share one.
        "rounded-none first:rounded-l-xs last:rounded-r-xs",
        "[&:not(:last-child)]:border-r-0",
        "focus-visible:relative",
        className
      )}
      {...props}
    />
  );
}
