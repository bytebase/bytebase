import { useCatalogTags } from "@/hooks/useCatalogTags";
import { getLevelLabel } from "@/lib/sensitive-data/catalogTags";
import { cn } from "@/lib/utils";
import { levelBackgroundClass } from "./classification-level";

// Shows a bb.level value with its workspace title. Renders nothing for 0.
export function LevelBadge({
  level,
  className,
}: {
  level: number;
  className?: string;
}) {
  const { levels } = useCatalogTags();
  if (level <= 0) return null;
  return (
    <span
      className={cn(
        "inline-flex shrink-0 items-center whitespace-nowrap rounded-xs px-1.5 py-0.5 text-xs text-main",
        levelBackgroundClass(level),
        className
      )}
    >
      {getLevelLabel(levels, level)}
    </span>
  );
}
