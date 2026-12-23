import { create } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";
import { ExprSchema } from "@/types/proto-es/google/type/expr_pb";
import { MaskingRulePolicy_MaskingRuleSchema } from "@/types/proto-es/v1/org_policy_service_pb";
import {
  Algorithm_FullMaskSchema,
  AlgorithmSchema,
  SemanticTypeSetting_SemanticTypeSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import {
  hasSemanticTypeMaskingRule,
  resolveLegacyRuleAlgorithm,
  resolveLegacySemanticTypeAlgorithmLabel,
} from "./components-utils";

const t = ((key: string) => key) as never;

describe("resolveLegacyRuleAlgorithm", () => {
  it("returns undefined for bb.default-partial instead of a lossy range mask", () => {
    expect(
      resolveLegacyRuleAlgorithm(undefined, "bb.default-partial")
    ).toBeUndefined();
    expect(
      resolveLegacyRuleAlgorithm(
        create(SemanticTypeSetting_SemanticTypeSchema, {
          id: "bb.default-partial",
          title: "Default Partial",
        }),
        "bb.default-partial"
      )
    ).toBeUndefined();
  });

  it("returns fullMask ****** for bb.default", () => {
    const resolved = resolveLegacyRuleAlgorithm(undefined, "bb.default");
    expect(resolved?.mask.case).toBe("fullMask");
    if (resolved?.mask.case === "fullMask") {
      expect(resolved.mask.value.substitution).toBe("******");
    }
  });

  it("clones an explicit custom semantic type algorithm", () => {
    const algorithm = create(AlgorithmSchema, {
      mask: {
        case: "fullMask",
        value: create(Algorithm_FullMaskSchema, { substitution: "***" }),
      },
    });
    const semanticType = create(SemanticTypeSetting_SemanticTypeSchema, {
      id: "custom-mask",
      algorithm,
    });
    const resolved = resolveLegacyRuleAlgorithm(semanticType, "custom-mask");
    expect(resolved).toEqual(algorithm);
    expect(resolved).not.toBe(algorithm);
  });

  it("returns undefined for algorithm-free semantic types", () => {
    expect(
      resolveLegacyRuleAlgorithm(
        create(SemanticTypeSetting_SemanticTypeSchema, { id: "bb.sensitive" }),
        "bb.sensitive"
      )
    ).toBeUndefined();
  });
});

describe("resolveLegacySemanticTypeAlgorithmLabel", () => {
  it("uses the legacy default-partial label for bb.default-partial", () => {
    expect(
      resolveLegacySemanticTypeAlgorithmLabel(
        undefined,
        "bb.default-partial",
        t
      )
    ).toBe("settings.sensitive-data.global-rules.legacy-default-partial");
  });
});

describe("hasSemanticTypeMaskingRule", () => {
  it("returns false when no rule references resource.semantic_type", () => {
    expect(hasSemanticTypeMaskingRule([])).toBe(false);
    expect(
      hasSemanticTypeMaskingRule([
        create(MaskingRulePolicy_MaskingRuleSchema, {
          id: "r1",
          condition: create(ExprSchema, {
            expression: 'resource.column_name == "email"',
          }),
        }),
      ])
    ).toBe(false);
  });

  it("returns true when any rule references resource.semantic_type", () => {
    expect(
      hasSemanticTypeMaskingRule([
        create(MaskingRulePolicy_MaskingRuleSchema, {
          id: "r1",
          condition: create(ExprSchema, {
            expression: 'resource.semantic_type != ""',
          }),
        }),
      ])
    ).toBe(true);
  });
});
