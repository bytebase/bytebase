// @vitest-environment node
import { create } from "@bufbuild/protobuf";
import { describe, expect, test } from "vitest";
import {
  MaskingAlgorithm_InnerOuterMask_MaskType,
  MaskingAlgorithmSchema,
} from "@/types/proto-es/v1/org_policy_service_pb";
import {
  createMaskingAlgorithm,
  getMaskingAlgorithmKind,
  MASKING_ALGORITHM_KINDS,
  validateMaskingAlgorithm,
} from "./maskingAlgorithm";

const error = (name: string) =>
  `settings.sensitive-data.algorithms.error.${name}`;
const rangeMask = (
  slices: { start: number; end: number; substitution: string }[]
) =>
  create(MaskingAlgorithmSchema, {
    mask: { case: "rangeMask", value: { slices } },
  });

describe("masking algorithms", () => {
  test("creates a valid default for every kind", () => {
    for (const kind of MASKING_ALGORITHM_KINDS) {
      const algorithm = createMaskingAlgorithm(kind);
      expect(getMaskingAlgorithmKind(algorithm)).toBe(kind);
      expect(validateMaskingAlgorithm(algorithm)).toBeUndefined();
    }
  });

  test("gives a new SHA-256 mask a random salt", () => {
    const first = createMaskingAlgorithm("sha256-mask");
    const second = createMaskingAlgorithm("sha256-mask");
    expect(
      first.mask.case === "sha256Mask" && first.mask.value.salt
    ).toBeTruthy();
    expect(first).not.toEqual(second);
  });

  test("requires an algorithm", () => {
    expect(validateMaskingAlgorithm(undefined)).toBe(
      error("algorithm-required")
    );
    expect(validateMaskingAlgorithm(create(MaskingAlgorithmSchema, {}))).toBe(
      error("algorithm-required")
    );
  });

  test("limits substitutions to 16 bytes", () => {
    const full = (substitution: string) =>
      create(MaskingAlgorithmSchema, {
        mask: { case: "fullMask", value: { substitution } },
      });
    expect(validateMaskingAlgorithm(full(""))).toBeUndefined();
    expect(validateMaskingAlgorithm(full("*".repeat(16)))).toBeUndefined();
    expect(validateMaskingAlgorithm(full("你".repeat(6)))).toBe(
      error("substitution-length")
    );
  });

  test.each([
    [[], "slice-required"],
    [[{ start: 2, end: 2, substitution: "*" }], "slice-invalid-number"],
    [[{ start: -1, end: 2, substitution: "*" }], "slice-invalid-number"],
    [
      [
        { start: 0, end: 3, substitution: "*" },
        { start: 2, end: 4, substitution: "*" },
      ],
      "slice-overlap",
    ],
    [[{ start: 0, end: 1, substitution: "" }], "substitution-required"],
  ])("rejects range slices %j", (slices, name) => {
    expect(validateMaskingAlgorithm(rangeMask(slices))).toBe(error(name));
  });

  test("validates inner/outer lengths and type", () => {
    const innerOuter = (
      prefixLen: number,
      type = MaskingAlgorithm_InnerOuterMask_MaskType.INNER
    ) =>
      create(MaskingAlgorithmSchema, {
        mask: {
          case: "innerOuterMask",
          value: { prefixLen, suffixLen: 1, substitution: "*", type },
        },
      });
    expect(validateMaskingAlgorithm(innerOuter(2))).toBeUndefined();
    expect(validateMaskingAlgorithm(innerOuter(-1))).toBe(
      error("length-invalid")
    );
    expect(
      validateMaskingAlgorithm(
        innerOuter(
          1,
          MaskingAlgorithm_InnerOuterMask_MaskType.MASK_TYPE_UNSPECIFIED
        )
      )
    ).toBe(error("algorithm-required"));
  });
});
