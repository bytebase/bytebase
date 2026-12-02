import { create } from "@bufbuild/protobuf";
import {
  type TagValue,
  TagValueSchema,
} from "@/types/proto-es/v1/database_catalog_service_pb";
import {
  type CatalogTagSetting,
  type CatalogTagSetting_Level,
  CatalogTagSettingSchema,
  type Setting,
} from "@/types/proto-es/v1/setting_service_pb";

// Tag keys starting with BUILTIN_TAG_PREFIX are reserved for built-in tags.
export const BUILTIN_TAG_PREFIX = "bb.";
export const SEMANTIC_TYPE_TAG_KEY = "bb.semantic_type";
export const LEVEL_TAG_KEY = "bb.level";

export type CatalogTags = { [key: string]: TagValue };

export const isBuiltinSemanticTypeId = (id: string): boolean =>
  id.startsWith(BUILTIN_TAG_PREFIX);

export const isValidCustomTagKey = (key: string): boolean =>
  key !== "" && key !== "bb" && !key.includes(".");

export const catalogTagSettingOf = (
  setting: Setting | undefined
): CatalogTagSetting =>
  setting?.value?.value.case === "catalogTags"
    ? setting.value.value.value
    : create(CatalogTagSettingSchema, {});

export const getStringTag = (
  tags: CatalogTags | undefined,
  key: string
): string => {
  const value = tags?.[key]?.value;
  return value?.case === "stringValue" ? value.value : "";
};

// Returns 0 when the tag is not attached.
export const getIntTag = (
  tags: CatalogTags | undefined,
  key: string
): number => {
  const value = tags?.[key]?.value;
  return value?.case === "intValue" ? value.value : 0;
};

export const getSemanticTypeTag = (tags: CatalogTags | undefined): string =>
  getStringTag(tags, SEMANTIC_TYPE_TAG_KEY);

export const getLevelTag = (tags: CatalogTags | undefined): number =>
  getIntTag(tags, LEVEL_TAG_KEY);

// Returns a copy of tags with key set to value, or removed when value is "".
export const withStringTag = (
  tags: CatalogTags | undefined,
  key: string,
  value: string
): CatalogTags => {
  const next = { ...tags };
  if (value) {
    next[key] = create(TagValueSchema, {
      value: { case: "stringValue", value },
    });
  } else {
    delete next[key];
  }
  return next;
};

// Returns a copy of tags with key set to value, or removed when value is 0.
export const withIntTag = (
  tags: CatalogTags | undefined,
  key: string,
  value: number
): CatalogTags => {
  const next = { ...tags };
  if (value) {
    next[key] = create(TagValueSchema, { value: { case: "intValue", value } });
  } else {
    delete next[key];
  }
  return next;
};

export const withSemanticTypeTag = (
  tags: CatalogTags | undefined,
  semanticTypeId: string
): CatalogTags => withStringTag(tags, SEMANTIC_TYPE_TAG_KEY, semanticTypeId);

export const withLevelTag = (
  tags: CatalogTags | undefined,
  level: number
): CatalogTags => withIntTag(tags, LEVEL_TAG_KEY, level);

// A column's effective level is the highest bb.level attached to it or to
// any container above it; 0 when none is attached.
export const getEffectiveLevel = (
  ...tagMaps: (CatalogTags | undefined)[]
): number => Math.max(0, ...tagMaps.map(getLevelTag));

export const getLevelLabel = (
  levels: CatalogTagSetting_Level[],
  level: number
): string => {
  const title = levels.find((item) => item.level === level)?.title;
  return title ? `${level} (${title})` : String(level);
};
