import { create } from "@bufbuild/protobuf";
import type { TFunction } from "i18next";
import i18n from "@/lib/i18n";
import type { Algorithm } from "@/types/proto-es/v1/setting_service_pb";
import {
  type SemanticTypeSetting_SemanticType,
  SemanticTypeSetting_SemanticTypeSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import buildInSemanticTypes from "./semantic-types.yaml";

interface BuildInSemantic {
  id: string;
  algorithm?: Algorithm;
}

export const DEFAULT_SEMANTIC_TYPE_ID = "bb.sensitive";
export const LEGACY_DEFAULT_SEMANTIC_TYPE_ID = "bb.default";

const LEGACY_BUILTIN_SEMANTIC_TYPE_IDS = new Set([
  "bb.default",
  "bb.default-partial",
]);

const builtinSemanticTypeIds = new Set(
  (buildInSemanticTypes as unknown as BuildInSemantic[]).map(({ id }) => id)
);

export const isBuiltinSemanticTypeId = (id: string): boolean =>
  builtinSemanticTypeIds.has(id);

export const isLegacyBuiltinSemanticTypeId = (id: string): boolean =>
  LEGACY_BUILTIN_SEMANTIC_TYPE_IDS.has(id);

export const getSemanticTemplateList = (
  t: TFunction = i18n.t
): SemanticTypeSetting_SemanticType[] => {
  return (buildInSemanticTypes as unknown as BuildInSemantic[]).map(
    (buildInSemantic) => {
      const key = buildInSemantic.id.split(".").join("-");
      return create(SemanticTypeSetting_SemanticTypeSchema, {
        id: buildInSemantic.id,
        title: t(
          `dynamic.settings.sensitive-data.semantic-types.template.${key}.title`
        ),
        description: t(
          `dynamic.settings.sensitive-data.semantic-types.template.${key}.description`
        ),
        algorithm: buildInSemantic.algorithm,
      });
    }
  );
};

export const getSemanticTypeListWithBuiltins = (
  semanticTypeList: SemanticTypeSetting_SemanticType[],
  t: TFunction = i18n.t
): SemanticTypeSetting_SemanticType[] => {
  const builtins = getSemanticTemplateList(t);
  return [
    ...builtins,
    ...semanticTypeList.filter(
      (semanticType) => !isBuiltinSemanticTypeId(semanticType.id)
    ),
  ];
};

/**
 * Filter out legacy built-in semantic types (`bb.default`, `bb.default-partial`)
 * from authoring pickers unless they are explicitly referenced by an existing
 * column, rule, or filter value.
 */
export const filterSelectableSemanticTypes = (
  semanticTypes: SemanticTypeSetting_SemanticType[],
  preserveIds?: Iterable<string>
): SemanticTypeSetting_SemanticType[] => {
  const preserved = preserveIds ? new Set(preserveIds) : undefined;
  return semanticTypes.filter(
    (semanticType) =>
      !isLegacyBuiltinSemanticTypeId(semanticType.id) ||
      preserved?.has(semanticType.id) === true
  );
};
