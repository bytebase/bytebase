import { useAppStore } from "@/stores/app";
import type { Algorithm } from "@/types/proto-es/v1/setting_service_pb";
import type { ResourceSelectOption } from "@/types/v2-shared";

export const getClassificationLevelOptions = () => {
  const classification = useAppStore.getState().classification();
  if (classification.length === 0) {
    return [];
  }
  const config = classification[0];
  if (!config?.levels) {
    return [];
  }
  return config.levels.map<ResourceSelectOption<unknown>>((l) => ({
    label: `${l.level} (${l.title})`,
    value: String(l.level),
  }));
};

export type MaskingType =
  | "full-mask"
  | "range-mask"
  | "md5-mask"
  | "inner-outer-mask";

export const getMaskingType = (
  algorithm: Algorithm | undefined
): MaskingType | undefined => {
  if (!algorithm || !algorithm.mask) {
    return;
  }
  switch (algorithm.mask.case) {
    case "fullMask":
      return "full-mask";
    case "rangeMask":
      return "range-mask";
    case "innerOuterMask":
      return "inner-outer-mask";
    case "md5Mask":
      return "md5-mask";
    default:
      return;
  }
};
