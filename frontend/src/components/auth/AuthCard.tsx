import type { ReactNode } from "react";
import { cn } from "@/lib/utils";

type Props = {
  readonly className?: string;
  readonly children: ReactNode;
};

/**
 * Framed white surface for centered authentication forms on the tinted auth
 * canvas (`bg-control-bg`).
 */
export function AuthCard({ className, children }: Props) {
  return (
    <div
      className={cn(
        "w-full max-w-100 rounded-sm border border-block-border bg-background px-5 py-6 shadow-xs sm:p-8",
        className
      )}
    >
      {children}
    </div>
  );
}
