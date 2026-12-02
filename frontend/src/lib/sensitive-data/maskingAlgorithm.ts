import { create } from "@bufbuild/protobuf";
import { v4 as uuidv4 } from "uuid";
import {
  type MaskingAlgorithm,
  MaskingAlgorithm_InnerOuterMask_MaskType,
  MaskingAlgorithmSchema,
} from "@/types/proto-es/v1/org_policy_service_pb";

export type MaskingAlgorithmKind =
  | "full-mask"
  | "range-mask"
  | "sha256-mask"
  | "inner-outer-mask"
  | "default-partial-mask"
  | "reveal";

export const MASKING_ALGORITHM_KINDS: MaskingAlgorithmKind[] = [
  "full-mask",
  "default-partial-mask",
  "range-mask",
  "inner-outer-mask",
  "sha256-mask",
  "reveal",
];

// The longest full-mask or range-mask substitution the server accepts.
export const MAX_SUBSTITUTION_BYTES = 16;

export const getMaskingAlgorithmKind = (
  algorithm: MaskingAlgorithm | undefined
): MaskingAlgorithmKind | undefined => {
  switch (algorithm?.mask.case) {
    case "fullMask":
      return "full-mask";
    case "rangeMask":
      return "range-mask";
    case "sha256Mask":
      return "sha256-mask";
    case "innerOuterMask":
      return "inner-outer-mask";
    case "defaultPartialMask":
      return "default-partial-mask";
    case "reveal":
      return "reveal";
    default:
      return undefined;
  }
};

// The i18n key naming an algorithm kind.
export const maskingAlgorithmTitleKey = (kind: MaskingAlgorithmKind): string =>
  `settings.sensitive-data.algorithms.${kind}.self`;

export const createMaskingAlgorithm = (
  kind: MaskingAlgorithmKind
): MaskingAlgorithm => {
  switch (kind) {
    case "full-mask":
      return create(MaskingAlgorithmSchema, {
        mask: { case: "fullMask", value: {} },
      });
    case "range-mask":
      return create(MaskingAlgorithmSchema, {
        mask: {
          case: "rangeMask",
          value: { slices: [{ start: 0, end: 1, substitution: "*" }] },
        },
      });
    case "sha256-mask":
      return create(MaskingAlgorithmSchema, {
        mask: { case: "sha256Mask", value: { salt: uuidv4() } },
      });
    case "inner-outer-mask":
      return create(MaskingAlgorithmSchema, {
        mask: {
          case: "innerOuterMask",
          value: {
            type: MaskingAlgorithm_InnerOuterMask_MaskType.INNER,
            prefixLen: 0,
            suffixLen: 0,
            substitution: "*",
          },
        },
      });
    case "default-partial-mask":
      return create(MaskingAlgorithmSchema, {
        mask: { case: "defaultPartialMask", value: {} },
      });
    case "reveal":
      return create(MaskingAlgorithmSchema, {
        mask: { case: "reveal", value: {} },
      });
  }
};

const byteLength = (value: string) => new TextEncoder().encode(value).length;

// Returns the i18n key of the first problem the server would reject the
// algorithm for, or undefined when it is valid.
export const validateMaskingAlgorithm = (
  algorithm: MaskingAlgorithm | undefined
): string | undefined => {
  const mask = algorithm?.mask;
  switch (mask?.case) {
    case undefined:
      return "settings.sensitive-data.algorithms.error.algorithm-required";
    case "fullMask":
      return byteLength(mask.value.substitution) > MAX_SUBSTITUTION_BYTES
        ? "settings.sensitive-data.algorithms.error.substitution-length"
        : undefined;
    case "rangeMask": {
      const { slices } = mask.value;
      if (slices.length === 0) {
        return "settings.sensitive-data.algorithms.error.slice-required";
      }
      for (const [i, slice] of slices.entries()) {
        if (
          !Number.isInteger(slice.start) ||
          !Number.isInteger(slice.end) ||
          slice.start < 0 ||
          slice.start >= slice.end
        ) {
          return "settings.sensitive-data.algorithms.error.slice-invalid-number";
        }
        if (
          slices
            .slice(0, i)
            .some((pre) => slice.start < pre.end && pre.start < slice.end)
        ) {
          return "settings.sensitive-data.algorithms.error.slice-overlap";
        }
        if (!slice.substitution) {
          return "settings.sensitive-data.algorithms.error.substitution-required";
        }
        if (byteLength(slice.substitution) > MAX_SUBSTITUTION_BYTES) {
          return "settings.sensitive-data.algorithms.error.substitution-length";
        }
      }
      return undefined;
    }
    case "innerOuterMask": {
      const { prefixLen, suffixLen, substitution, type } = mask.value;
      if (
        type === MaskingAlgorithm_InnerOuterMask_MaskType.MASK_TYPE_UNSPECIFIED
      ) {
        return "settings.sensitive-data.algorithms.error.algorithm-required";
      }
      if (
        !Number.isInteger(prefixLen) ||
        !Number.isInteger(suffixLen) ||
        prefixLen < 0 ||
        suffixLen < 0
      ) {
        return "settings.sensitive-data.algorithms.error.length-invalid";
      }
      if (!substitution) {
        return "settings.sensitive-data.algorithms.error.substitution-required";
      }
      return byteLength(substitution) > MAX_SUBSTITUTION_BYTES
        ? "settings.sensitive-data.algorithms.error.substitution-length"
        : undefined;
    }
    default:
      return undefined;
  }
};
