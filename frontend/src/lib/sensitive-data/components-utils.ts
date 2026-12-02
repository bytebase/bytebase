import { useAppStore } from "@/stores/app";
import type { ResourceSelectOption } from "@/types/v2-shared";
import { getLevelLabel } from "./catalogTags";

// CEL value options for resource.tags.bb.level, from the cached
// settings/CATALOG_TAGS.
export const getLevelOptions = (): ResourceSelectOption<unknown>[] => {
  const { levels } = useAppStore.getState().getCatalogTagSetting();
  return levels.map((level) => ({
    label: getLevelLabel(levels, level.level),
    value: String(level.level),
  }));
};
