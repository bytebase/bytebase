export const classificationLevelBackgroundClasses = [
  "bg-classification-level-1",
  "bg-classification-level-2",
  "bg-classification-level-3",
  "bg-classification-level-4",
  "bg-classification-level-5",
] as const;

// Levels above the palette share its most severe color.
export const levelBackgroundClass = (level: number): string =>
  level <= 0
    ? "bg-control-bg-hover"
    : classificationLevelBackgroundClasses[
        Math.min(level, classificationLevelBackgroundClasses.length) - 1
      ];
