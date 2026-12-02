// @vitest-environment node
import { create } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";
import { MaskingAlgorithmSchema } from "@/types/proto-es/v1/org_policy_service_pb";
import {
  assertValidMaskingAlgorithm,
  buildMaskingAlgorithm,
  parseMaskingDraftAlgorithm,
  redactMaskingAlgorithmSalt,
  summarizeMaskingAlgorithm,
} from "./maskingAlgorithm";

describe("maskingAlgorithm", () => {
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
    ).toThrow(/slices/);
  });
});
