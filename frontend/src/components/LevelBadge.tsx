import type { ReactNode } from "react";
import { Badge } from "@/components/ui/badge";
import { useCatalogTags } from "@/hooks/useCatalogTags";
import { getLevelLabel } from "@/lib/sensitive-data/catalogTags";
import { cn } from "@/lib/utils";
import { levelBackgroundClass } from "./classification-level";

// Shows a bb.level value with its workspace title, or `children` in its place.
// Renders nothing for 0.
export function LevelBadge({
  level,
  className,
  children,
}: {
  level: number;
  className?: string;
  children?: ReactNode;
}) {
  const { levels } = useCatalogTags();
  if (level <= 0) return null;
  return (
    <Badge
      className={cn(
        "shrink-0 whitespace-nowrap text-main",
        levelBackgroundClass(level),
        className
      )}
    >
      {children ?? getLevelLabel(levels, level)}
    </Badge>
  );
}
