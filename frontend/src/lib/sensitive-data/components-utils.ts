import { create } from "@bufbuild/protobuf";
import type { TFunction } from "i18next";
import { useAppStore } from "@/stores/app";
import { ExprSchema } from "@/types/proto-es/google/type/expr_pb";
import {
  type MaskingRulePolicy_MaskingRule,
  MaskingRulePolicy_MaskingRuleSchema,
} from "@/types/proto-es/v1/org_policy_service_pb";
import {
  type Algorithm,
  Algorithm_FullMaskSchema,
  Algorithm_InnerOuterMask_MaskType,
  Algorithm_InnerOuterMaskSchema,
  AlgorithmSchema,
  type SemanticTypeSetting_SemanticType,
} from "@/types/proto-es/v1/setting_service_pb";
import type { ResourceSelectOption } from "@/types/v2-shared";
import { CEL_ATTRIBUTE_RESOURCE_SEMANTIC_TYPE } from "@/utils/cel-attributes";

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
  | "inner-outer-mask"
  | "sha256-mask";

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
    case "sha256Mask":
      return "sha256-mask";
    default:
      return;
  }
};

export const getAlgorithmLabel = (
  algorithm: Algorithm | undefined,
  t: TFunction
): string => {
  const maskingType = getMaskingType(algorithm);
  if (!maskingType) return "";
  return t(`settings.sensitive-data.algorithms.${maskingType}.self`);
};

export const formatAlgorithmSummary = (
  algorithm: Algorithm | undefined,
  t: TFunction
): string => {
  if (!algorithm?.mask?.case) return "";
  const label = getAlgorithmLabel(algorithm, t);
  switch (algorithm.mask.case) {
    case "fullMask": {
      const sub = algorithm.mask.value.substitution;
      return sub ? `${label} (${sub})` : label;
    }
    case "rangeMask": {
      const count = algorithm.mask.value.slices.length;
      if (count === 0) return label;
      const preview = algorithm.mask.value.slices
        .map((s) => `${s.start}..${s.end}: "${s.substitution}"`)
        .join(", ");
      return `${label} (${preview})`;
    }
    case "innerOuterMask": {
      const { type, prefixLen, suffixLen, substitution } = algorithm.mask.value;
      const modeLabel =
        type === Algorithm_InnerOuterMask_MaskType.OUTER
          ? t("settings.sensitive-data.algorithms.inner-outer-mask.outer-mask")
          : t("settings.sensitive-data.algorithms.inner-outer-mask.inner-mask");
      return `${label} (${modeLabel}, ${prefixLen}..${suffixLen}, "${substitution}")`;
    }
    case "md5Mask":
      return label;
    case "sha256Mask":
      return label;
    default:
      return label;
  }
};

export const resolveLegacySemanticTypeAlgorithmLabel = (
  semanticType: SemanticTypeSetting_SemanticType | undefined,
  semanticTypeId: string,
  t: TFunction
): string => {
  if (semanticTypeId === "bb.default") {
    return `${t("settings.sensitive-data.algorithms.full-mask.self")} (******)`;
  }
  if (semanticTypeId === "bb.default-partial") {
    return t("settings.sensitive-data.global-rules.legacy-default-partial");
  }
  if (semanticType?.algorithm?.mask?.case) {
    return formatAlgorithmSummary(semanticType.algorithm, t);
  }
  return "";
};

export const resolveLegacyRuleAlgorithm = (
  semanticType: SemanticTypeSetting_SemanticType | undefined,
  semanticTypeId: string
): Algorithm | undefined => {
  if (semanticTypeId === "bb.default") {
    return create(AlgorithmSchema, {
      mask: {
        case: "fullMask",
        value: create(Algorithm_FullMaskSchema, { substitution: "******" }),
      },
    });
  }
  // NewDefaultRangeMasker is length-dependent and cannot be represented by a
  // single fixed-index RangeMask without exposing previously hidden characters.
  if (semanticTypeId === "bb.default-partial") {
    return undefined;
  }
  if (semanticType?.algorithm?.mask?.case) {
    return structuredClone(semanticType.algorithm);
  }
  return undefined;
};

export const hasSemanticTypeMaskingRule = (
  rules: readonly MaskingRulePolicy_MaskingRule[]
): boolean =>
  rules.some((rule) =>
    (rule.condition?.expression ?? "").includes(
      CEL_ATTRIBUTE_RESOURCE_SEMANTIC_TYPE
    )
  );

export const createDefaultMaskingRules =
  (): MaskingRulePolicy_MaskingRule[] => [
    create(MaskingRulePolicy_MaskingRuleSchema, {
      id: "bb-default-email",
      condition: create(ExprSchema, {
        title: "Mask Email",
        expression: 'resource.semantic_type == "bb.email"',
      }),
      algorithm: create(AlgorithmSchema, {
        mask: {
          case: "innerOuterMask",
          value: create(Algorithm_InnerOuterMaskSchema, {
            type: Algorithm_InnerOuterMask_MaskType.INNER,
            prefixLen: 2,
            suffixLen: 4,
            substitution: "*",
          }),
        },
      }),
    }),
    create(MaskingRulePolicy_MaskingRuleSchema, {
      id: "bb-default-phone",
      condition: create(ExprSchema, {
        title: "Mask Phone",
        expression: 'resource.semantic_type == "bb.phone"',
      }),
      algorithm: create(AlgorithmSchema, {
        mask: {
          case: "innerOuterMask",
          value: create(Algorithm_InnerOuterMaskSchema, {
            type: Algorithm_InnerOuterMask_MaskType.INNER,
            prefixLen: 0,
            suffixLen: 4,
            substitution: "*",
          }),
        },
      }),
    }),
    create(MaskingRulePolicy_MaskingRuleSchema, {
      id: "bb-default-credit-card",
      condition: create(ExprSchema, {
        title: "Mask Credit Card",
        expression: 'resource.semantic_type == "bb.credit_card"',
      }),
      algorithm: create(AlgorithmSchema, {
        mask: {
          case: "innerOuterMask",
          value: create(Algorithm_InnerOuterMaskSchema, {
            type: Algorithm_InnerOuterMask_MaskType.INNER,
            prefixLen: 0,
            suffixLen: 4,
            substitution: "*",
          }),
        },
      }),
    }),
    create(MaskingRulePolicy_MaskingRuleSchema, {
      id: "bb-default-bank-account",
      condition: create(ExprSchema, {
        title: "Mask Bank Account",
        expression: 'resource.semantic_type == "bb.bank_account"',
      }),
      algorithm: create(AlgorithmSchema, {
        mask: {
          case: "innerOuterMask",
          value: create(Algorithm_InnerOuterMaskSchema, {
            type: Algorithm_InnerOuterMask_MaskType.INNER,
            prefixLen: 0,
            suffixLen: 4,
            substitution: "*",
          }),
        },
      }),
    }),
    create(MaskingRulePolicy_MaskingRuleSchema, {
      id: "bb-default-semantic-type",
      condition: create(ExprSchema, {
        title: "Mask All Tagged Columns",
        expression: 'resource.semantic_type != ""',
      }),
      algorithm: create(AlgorithmSchema, {
        mask: {
          case: "fullMask",
          value: create(Algorithm_FullMaskSchema, {
            substitution: "******",
          }),
        },
      }),
    }),
  ];
