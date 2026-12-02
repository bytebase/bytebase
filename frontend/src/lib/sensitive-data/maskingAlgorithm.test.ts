// @vitest-environment node
import { create } from "@bufbuild/protobuf";
import { describe, expect, it, test } from "vitest";
import {
  MaskingAlgorithm_InnerOuterMask_MaskType,
  MaskingAlgorithmSchema,
} from "@/types/proto-es/v1/org_policy_service_pb";
import {
  assertValidMaskingAlgorithm,
  buildMaskingAlgorithm,
  createMaskingAlgorithm,
  findMaskingAlgorithmProblem,
  getMaskingAlgorithmKind,
  MASKING_ALGORITHM_KINDS,
  maskingAlgorithmLabelKey,
  parseMaskingDraftAlgorithm,
  redactMaskingAlgorithmSalt,
  summarizeMaskingAlgorithm,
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

  test.each([
    [
      [
        { start: 0, end: 2, substitution: "*" },
        { start: 2, end: Number.NaN, substitution: "*" },
      ],
      ["slices.1.end"],
    ],
    [
      [
        { start: 0, end: 3, substitution: "*" },
        { start: 2, end: 4, substitution: "*" },
      ],
      ["slices.1.start", "slices.1.end"],
    ],
    [[{ start: 0, end: 1, substitution: "" }], ["slices.0.substitution"]],
  ])("names the range parameters at fault in %j", (slices, fields) => {
    expect(findMaskingAlgorithmProblem(rangeMask(slices))?.fields).toEqual(
      fields
    );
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
    expect(findMaskingAlgorithmProblem(innerOuter(Number.NaN))?.fields).toEqual(
      ["prefixLen"]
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

describe("masking draft algorithms", () => {
  it.each([
    [{ kind: "full-mask", substitution: "******" }, "fullMask"],
    [{ kind: "full-mask", substitution: "" }, "fullMask"],
    [
      {
        kind: "range-mask",
        slices: [
          { start: 0, end: 2, substitution: "*" },
          { start: 4, end: 8, substitution: "x" },
        ],
      },
      "rangeMask",
    ],
    [{ kind: "sha256-mask" }, "sha256Mask"],
    [
      {
        kind: "inner-outer-mask",
        type: "inner",
        prefixLen: 1,
        suffixLen: 2,
        substitution: "*",
      },
      "innerOuterMask",
    ],
    [
      {
        kind: "inner-outer-mask",
        type: "outer",
        prefixLen: 0,
        suffixLen: 0,
        substitution: "*",
      },
      "innerOuterMask",
    ],
    [{ kind: "default-partial-mask" }, "defaultPartialMask"],
    [{ kind: "reveal" }, "reveal"],
  ])("round-trips supported algorithm %j", (raw, expected) => {
    const algorithm = buildMaskingAlgorithm(parseMaskingDraftAlgorithm(raw));
    expect(algorithm.mask.case).toBe(expected);
    expect(summarizeMaskingAlgorithm(algorithm)).toEqual(raw);
    expect(() => assertValidMaskingAlgorithm(algorithm)).not.toThrow();
  });

  it("defaults an omitted full-mask substitution to the server default", () => {
    expect(parseMaskingDraftAlgorithm({ kind: "full-mask" })).toEqual({
      kind: "full-mask",
      substitution: "",
    });
  });

  it("generates distinct SHA-256 salts that never reach the summary", () => {
    const first = buildMaskingAlgorithm({ kind: "sha256-mask" });
    const second = buildMaskingAlgorithm({ kind: "sha256-mask" });
    if (first.mask.case !== "sha256Mask" || second.mask.case !== "sha256Mask")
      throw new Error("Expected SHA-256");
    expect(first.mask.value.salt).toBeTruthy();
    expect(first.mask.value.salt).not.toBe(second.mask.value.salt);
    expect(JSON.stringify(summarizeMaskingAlgorithm(first))).not.toContain(
      first.mask.value.salt
    );
    const redacted = redactMaskingAlgorithmSalt(first);
    expect(redacted?.mask).toEqual({
      case: "sha256Mask",
      value: expect.anything(),
    });
    if (redacted?.mask.case !== "sha256Mask")
      throw new Error("Expected SHA-256");
    expect(redacted.mask.value.salt).toBe("");
    expect(first.mask.value.salt).toBeTruthy();
  });

  it("accepts whitespace replacement and the 16-byte Unicode boundary", () => {
    for (const substitution of [" ", "🙂".repeat(4)])
      expect(
        parseMaskingDraftAlgorithm({ kind: "full-mask", substitution })
      ).toEqual({ kind: "full-mask", substitution });
  });

  it.each([
    null,
    { kind: "full-mask", substitution: "🙂".repeat(5) },
    { kind: "full-mask", substitution: "x\0" },
    { kind: "sha256-mask", salt: "from-model" },
    { kind: "reveal", reason: "extra" },
    { kind: "unsupported" },
    { kind: "range-mask", slices: [] },
    { kind: "range-mask", slices: [{ start: -1, end: 2, substitution: "*" }] },
    { kind: "range-mask", slices: [{ start: 1, end: 1, substitution: "*" }] },
    { kind: "range-mask", slices: [{ start: 0, end: 2, substitution: "" }] },
    {
      kind: "range-mask",
      slices: [{ start: 0.5, end: 2, substitution: "*" }],
    },
    {
      kind: "range-mask",
      slices: [{ start: 0, end: 2147483648, substitution: "*" }],
    },
    {
      kind: "range-mask",
      slices: [
        { start: 0, end: 4, substitution: "*" },
        { start: 2, end: 6, substitution: "*" },
      ],
    },
    {
      kind: "inner-outer-mask",
      type: "unknown",
      prefixLen: 0,
      suffixLen: 0,
      substitution: "*",
    },
    {
      kind: "inner-outer-mask",
      type: "inner",
      prefixLen: -1,
      suffixLen: 0,
      substitution: "*",
    },
    {
      kind: "inner-outer-mask",
      type: "inner",
      prefixLen: 2147483647,
      suffixLen: 1,
      substitution: "*",
    },
  ])("rejects invalid or model-owned private fields %j", (raw) => {
    expect(() => parseMaskingDraftAlgorithm(raw)).toThrow();
  });

  it("accepts as many range slices as the server does", () => {
    const slices = Array.from({ length: 101 }, (_, i) => ({
      start: i,
      end: i + 1,
      substitution: "*",
    }));
    expect(parseMaskingDraftAlgorithm({ kind: "range-mask", slices })).toEqual({
      kind: "range-mask",
      slices,
    });
    expect(() => assertValidMaskingAlgorithm(rangeMask(slices))).not.toThrow();
    expect(validateMaskingAlgorithm(rangeMask(slices))).toBeUndefined();
  });

  it("names each kind with its settings label", () => {
    expect(maskingAlgorithmLabelKey({ kind: "reveal" })).toBe(
      "settings.sensitive-data.algorithms.reveal.self"
    );
    expect(
      maskingAlgorithmLabelKey({
        kind: "inner-outer-mask",
        type: "outer",
        prefixLen: 0,
        suffixLen: 0,
        substitution: "*",
      })
    ).toBe("settings.sensitive-data.algorithms.inner-outer-mask.outer-mask");
  });

  it("rejects a missing or malformed stored algorithm", () => {
    expect(() => assertValidMaskingAlgorithm(undefined)).toThrow(/algorithm/);
    expect(() =>
      assertValidMaskingAlgorithm(create(MaskingAlgorithmSchema))
    ).toThrow(/algorithm/);
    expect(() =>
      assertValidMaskingAlgorithm(
        create(MaskingAlgorithmSchema, {
          mask: { case: "rangeMask", value: { slices: [] } },
        })
      )
    ).toThrow(/slice/);
  });
});
