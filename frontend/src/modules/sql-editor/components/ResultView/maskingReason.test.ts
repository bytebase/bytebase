import { create } from "@bufbuild/protobuf";
import { describe, expect, test } from "vitest";
import { MaskingReasonSchema } from "@/types/proto-es/v1/sql_service_pb";
import { isMaskedColumnReason } from "./maskingReason";

describe("isMaskedColumnReason", () => {
  test.each([
    {
      name: "catalog semantic type",
      reason: { semanticTypeId: "email", algorithm: "Partial mask" },
    },
    {
      name: "global rule without a semantic type",
      reason: {
        maskingRuleId: "rule-1",
        algorithm: "Full mask",
        context: "Global masking rule: Mask phone numbers",
      },
    },
    {
      name: "multi-source column",
      reason: { algorithm: "Full mask", context: "Multiple source columns" },
    },
    { name: "rule id only", reason: { maskingRuleId: "rule-1" } },
  ])("treats a $name reason as masked", ({ reason }) => {
    expect(isMaskedColumnReason(create(MaskingReasonSchema, reason))).toBe(
      true
    );
  });

  test("treats a missing or empty reason as unmasked", () => {
    expect(isMaskedColumnReason(undefined)).toBe(false);
    expect(isMaskedColumnReason(create(MaskingReasonSchema, {}))).toBe(false);
  });
});
