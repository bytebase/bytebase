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
const MAX_SUBSTITUTION_BYTES = 16;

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

export interface MaskingAlgorithmProblem {
  // The i18n key of the message.
  message: string;
  // The parameters at fault: "kind", "substitution", "type", "prefixLen",
  // "suffixLen", or "slices.<index>.<start|end|substitution>".
  fields: string[];
}

const ERROR_PREFIX = "settings.sensitive-data.algorithms.error.";

const problem = (
  message: string,
  ...fields: string[]
): MaskingAlgorithmProblem => ({ message: ERROR_PREFIX + message, fields });

// Returns the first problem the server would reject the algorithm for, or
// undefined when it is valid.
export const findMaskingAlgorithmProblem = (
  algorithm: MaskingAlgorithm | undefined
): MaskingAlgorithmProblem | undefined => {
  const mask = algorithm?.mask;
  switch (mask?.case) {
    case undefined:
      return problem("algorithm-required", "kind");
    case "fullMask":
      return byteLength(mask.value.substitution) > MAX_SUBSTITUTION_BYTES
        ? problem("substitution-length", "substitution")
        : undefined;
    case "rangeMask": {
      const { slices } = mask.value;
      if (slices.length === 0) {
        return problem("slice-required", "kind");
      }
      for (const [i, slice] of slices.entries()) {
        const field = (name: string) => `slices.${i}.${name}`;
        const startValid = Number.isInteger(slice.start) && slice.start >= 0;
        const endValid = Number.isInteger(slice.end);
        if (!startValid || !endValid) {
          return problem(
            "slice-invalid-number",
            ...(startValid ? [] : [field("start")]),
            ...(endValid ? [] : [field("end")])
          );
        }
        if (slice.start >= slice.end) {
          return problem("slice-invalid-number", field("start"), field("end"));
        }
        if (
          slices
            .slice(0, i)
            .some((pre) => slice.start < pre.end && pre.start < slice.end)
        ) {
          return problem("slice-overlap", field("start"), field("end"));
        }
        if (!slice.substitution) {
          return problem("substitution-required", field("substitution"));
        }
        if (byteLength(slice.substitution) > MAX_SUBSTITUTION_BYTES) {
          return problem("substitution-length", field("substitution"));
        }
      }
      return undefined;
    }
    case "innerOuterMask": {
      const { prefixLen, suffixLen, substitution, type } = mask.value;
      if (
        type === MaskingAlgorithm_InnerOuterMask_MaskType.MASK_TYPE_UNSPECIFIED
      ) {
        return problem("algorithm-required", "type");
      }
      const lengthFields = [
        ...(Number.isInteger(prefixLen) && prefixLen >= 0 ? [] : ["prefixLen"]),
        ...(Number.isInteger(suffixLen) && suffixLen >= 0 ? [] : ["suffixLen"]),
      ];
      if (lengthFields.length > 0) {
        return problem("length-invalid", ...lengthFields);
      }
      if (!substitution) {
        return problem("substitution-required", "substitution");
      }
      return byteLength(substitution) > MAX_SUBSTITUTION_BYTES
        ? problem("substitution-length", "substitution")
        : undefined;
    }
    default:
      return undefined;
  }
};

// Returns the i18n key of the first problem, or undefined when valid.
export const validateMaskingAlgorithm = (
  algorithm: MaskingAlgorithm | undefined
): string | undefined => findMaskingAlgorithmProblem(algorithm)?.message;

// The model-facing shape of a masking rule algorithm. It never carries a SHA-256
// salt: the runtime generates one locally for new rules.
export type MaskingDraftAlgorithm =
  | { kind: "full-mask"; substitution: string }
  | {
      kind: "range-mask";
      slices: { start: number; end: number; substitution: string }[];
    }
  | { kind: "sha256-mask" }
  | {
      kind: "inner-outer-mask";
      type: "inner" | "outer";
      prefixLen: number;
      suffixLen: number;
      substitution: string;
    }
  | { kind: "default-partial-mask" }
  | { kind: "reveal" };

const MAX_INT32 = 2147483647;

function record(value: unknown): Record<string, unknown> {
  if (!value || typeof value !== "object" || Array.isArray(value))
    throw new Error("A masking algorithm object is required.");
  return value as Record<string, unknown>;
}

function fields(value: Record<string, unknown>, allowed: string[]): void {
  if (Object.keys(value).some((key) => !allowed.includes(key)))
    throw new Error("Unexpected masking algorithm fields.");
}

function substitution(value: unknown, allowEmpty = false): string {
  if (
    typeof value !== "string" ||
    value.includes("\0") ||
    (!allowEmpty && !value.length) ||
    byteLength(value) > MAX_SUBSTITUTION_BYTES
  )
    throw new Error(
      allowEmpty
        ? "A masking substitution must be at most 16 bytes."
        : "A masking substitution must be nonempty and at most 16 bytes."
    );
  return value;
}

function index(value: unknown): number {
  if (
    typeof value !== "number" ||
    !Number.isInteger(value) ||
    value < 0 ||
    value > MAX_INT32
  )
    throw new Error(
      "Masking positions must be nonnegative int32 character indices."
    );
  return value;
}

export function parseMaskingDraftAlgorithm(
  raw: unknown
): MaskingDraftAlgorithm {
  const value = record(raw);
  switch (value.kind) {
    case "full-mask":
      fields(value, ["kind", "substitution"]);
      return {
        kind: value.kind,
        substitution:
          value.substitution === undefined
            ? ""
            : substitution(value.substitution, true),
      };
    case "sha256-mask":
    case "default-partial-mask":
    case "reveal":
      fields(value, ["kind"]);
      return { kind: value.kind };
    case "range-mask": {
      fields(value, ["kind", "slices"]);
      if (!Array.isArray(value.slices) || value.slices.length === 0)
        throw new Error("Range masking requires at least one slice.");
      const slices = value.slices.map((rawSlice) => {
        const slice = record(rawSlice);
        fields(slice, ["start", "end", "substitution"]);
        const start = index(slice.start);
        const end = index(slice.end);
        if (start >= end)
          throw new Error("A masking slice start must be less than its end.");
        return { start, end, substitution: substitution(slice.substitution) };
      });
      for (let i = 0; i < slices.length; i++)
        if (
          slices
            .slice(0, i)
            .some(
              (prior) =>
                slices[i].start < prior.end && prior.start < slices[i].end
            )
        )
          throw new Error("Masking slices must not overlap.");
      return { kind: value.kind, slices };
    }
    case "inner-outer-mask": {
      fields(value, ["kind", "type", "prefixLen", "suffixLen", "substitution"]);
      if (value.type !== "inner" && value.type !== "outer")
        throw new Error("Choose inner or outer masking.");
      const prefixLen = index(value.prefixLen);
      const suffixLen = index(value.suffixLen);
      if (prefixLen + suffixLen > MAX_INT32)
        throw new Error("The combined masking margins exceed the int32 range.");
      return {
        kind: value.kind,
        type: value.type,
        prefixLen,
        suffixLen,
        substitution: substitution(value.substitution),
      };
    }
    default:
      throw new Error("The masking algorithm is unsupported.");
  }
}

export function buildMaskingAlgorithm(
  value: MaskingDraftAlgorithm
): MaskingAlgorithm {
  switch (value.kind) {
    case "full-mask":
      return create(MaskingAlgorithmSchema, {
        mask: { case: "fullMask", value: { substitution: value.substitution } },
      });
    case "range-mask":
      return create(MaskingAlgorithmSchema, {
        mask: { case: "rangeMask", value: { slices: value.slices } },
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
            type:
              value.type === "inner"
                ? MaskingAlgorithm_InnerOuterMask_MaskType.INNER
                : MaskingAlgorithm_InnerOuterMask_MaskType.OUTER,
            prefixLen: value.prefixLen,
            suffixLen: value.suffixLen,
            substitution: value.substitution,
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
}

// The locale key naming an algorithm kind in the settings UI.
export function maskingAlgorithmLabelKey(
  algorithm: MaskingDraftAlgorithm
): string {
  return algorithm.kind === "inner-outer-mask"
    ? `settings.sensitive-data.algorithms.inner-outer-mask.${algorithm.type}-mask`
    : maskingAlgorithmTitleKey(algorithm.kind);
}

// Returns the salt-free shape of a stored algorithm, or undefined when the
// algorithm is missing or malformed.
export function summarizeMaskingAlgorithm(
  algorithm: MaskingAlgorithm | undefined
): MaskingDraftAlgorithm | undefined {
  const mask = algorithm?.mask;
  switch (mask?.case) {
    case "fullMask":
      return { kind: "full-mask", substitution: mask.value.substitution };
    case "rangeMask":
      return {
        kind: "range-mask",
        slices: mask.value.slices.map(({ start, end, substitution }) => ({
          start,
          end,
          substitution,
        })),
      };
    case "sha256Mask":
      return { kind: "sha256-mask" };
    case "innerOuterMask":
      if (
        mask.value.type !== MaskingAlgorithm_InnerOuterMask_MaskType.INNER &&
        mask.value.type !== MaskingAlgorithm_InnerOuterMask_MaskType.OUTER
      )
        return undefined;
      return {
        kind: "inner-outer-mask",
        type:
          mask.value.type === MaskingAlgorithm_InnerOuterMask_MaskType.INNER
            ? "inner"
            : "outer",
        prefixLen: mask.value.prefixLen,
        suffixLen: mask.value.suffixLen,
        substitution: mask.value.substitution,
      };
    case "defaultPartialMask":
      return { kind: "default-partial-mask" };
    case "reveal":
      return { kind: "reveal" };
    default:
      return undefined;
  }
}

// Validates a stored or drafted algorithm the way UpdatePolicy does: an
// algorithm is required and every parameter must be well formed.
export function assertValidMaskingAlgorithm(
  algorithm: MaskingAlgorithm | undefined
): void {
  const summary = summarizeMaskingAlgorithm(algorithm);
  if (!summary) throw new Error("A masking rule requires a valid algorithm.");
  parseMaskingDraftAlgorithm(summary);
}

// Blanks SHA-256 salts so an algorithm can be persisted locally or compared with
// a policy read that does not return salts.
export function redactMaskingAlgorithmSalt(
  algorithm: MaskingAlgorithm | undefined
): MaskingAlgorithm | undefined {
  if (algorithm?.mask.case !== "sha256Mask" || !algorithm.mask.value.salt)
    return algorithm;
  return create(MaskingAlgorithmSchema, {
    mask: { case: "sha256Mask", value: { salt: "" } },
  });
}
