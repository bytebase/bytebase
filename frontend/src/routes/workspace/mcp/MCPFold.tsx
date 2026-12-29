import { ChevronRight } from "lucide-react";
import type { ReactNode } from "react";
import { MCPPanel } from "@/components/mcp/MCPMotion";
import { Collapsible, CollapsibleTrigger } from "@/components/ui/collapsible";
import { cn } from "@/lib/utils";

interface Props {
  readonly title: string;
  /** What is inside, said short enough to read while it is folded. */
  readonly count?: string;
  readonly open: boolean;
  readonly onOpenChange: (open: boolean) => void;
  readonly className?: string;
  readonly children: ReactNode;
}

/** One part of the policy: a title that never changes, and what it folds. */
export function MCPFold({
  title,
  count,
  open,
  onOpenChange,
  className,
  children,
}: Props) {
  return (
    <Collapsible open={open} onOpenChange={onOpenChange}>
      <h3>
        {/* A count that does not fit goes under the title, and the arrow stays
            on the title's line. */}
        <CollapsibleTrigger className="w-fit max-w-full items-start rounded-xs py-2 text-sm pointer-coarse:py-3">
          <span className="flex h-lh shrink-0 items-center">
            <ChevronRight
              aria-hidden="true"
              className={cn(
                "size-4 text-control-light transition-transform duration-200 ease-out motion-reduce:transition-none",
                open && "rotate-90"
              )}
            />
          </span>
          <span className="flex min-w-0 flex-wrap gap-x-2">
            <span className="font-medium text-main">{title}</span>{" "}
            <span className="font-normal text-control-light">{count}</span>
          </span>
        </CollapsibleTrigger>
      </h3>
      <MCPPanel open={open}>
        <div className={cn("flex flex-col gap-y-3 pb-1 sm:pl-6", className)}>
          {children}
        </div>
      </MCPPanel>
    </Collapsible>
  );
}
