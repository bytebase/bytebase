/** Only eligible rows already returned by the query belong in this set. */
export function loadedSelection(
  rows: readonly { name: string }[],
  selected: ReadonlySet<string>,
  {
    outside = "replace",
    loadedCount = rows.length,
  }: {
    outside?: "preserve" | "replace";
    loadedCount?: number;
  } = {}
) {
  let selectedCount = 0;
  for (const { name } of rows) {
    if (selected.has(name)) selectedCount++;
  }
  const checked =
    selectedCount === 0
      ? false
      : selectedCount === rows.length
        ? true
        : ("indeterminate" as const);
  return {
    checked,
    disabled: rows.length === 0,
    loadedCount,
    eligibleCount: rows.length,
    selectedCount,
    toggle() {
      if (!rows.length) return new Set(selected);
      const next = new Set(outside === "preserve" ? selected : undefined);
      for (const { name } of rows) {
        if (checked === true) next.delete(name);
        else next.add(name);
      }
      return next;
    },
  };
}

export type LoadedSelection = ReturnType<typeof loadedSelection>;
