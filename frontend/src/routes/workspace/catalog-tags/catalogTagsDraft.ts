import { create } from "@bufbuild/protobuf";
import {
  isBuiltinSemanticTypeId,
  isValidCustomTagKey,
} from "@/lib/sensitive-data/catalogTags";
import {
  type CatalogTagSetting,
  CatalogTagSettingSchema,
} from "@/types/proto-es/v1/setting_service_pb";

export interface SemanticTypeDraft {
  id: string;
  title: string;
  description: string;
  icon: string;
}

export interface LevelDraft {
  level: number;
  title: string;
}

export interface CustomTagDraft {
  key: string;
  title: string;
  allowedValues: string[];
}

// The editable part of settings/CATALOG_TAGS. Built-in semantic types are
// read-only and never part of the draft.
export interface CatalogTagsDraft {
  semanticTypes: SemanticTypeDraft[];
  levels: LevelDraft[];
  customTags: CustomTagDraft[];
}

export const draftFromSetting = (
  setting: CatalogTagSetting
): CatalogTagsDraft => ({
  semanticTypes: setting.semanticTypes
    .filter(({ id }) => !isBuiltinSemanticTypeId(id))
    .map(({ id, title, description, icon }) => ({
      id,
      title,
      description,
      icon,
    })),
  levels: [...setting.levels]
    .sort((a, b) => a.level - b.level)
    .map(({ level, title }) => ({ level, title })),
  customTags: setting.customTags.map(({ key, title, allowedValues }) => ({
    key,
    title,
    allowedValues: [...allowedValues],
  })),
});

// The server drops built-in types from an update, so the draft carries only
// the custom ones.
export const settingFromDraft = (draft: CatalogTagsDraft): CatalogTagSetting =>
  create(CatalogTagSettingSchema, {
    semanticTypes: draft.semanticTypes.map((semanticType) => ({
      ...semanticType,
      id: semanticType.id.trim(),
      title: semanticType.title.trim(),
      description: semanticType.description.trim(),
    })),
    levels: draft.levels.map((level, index) => ({
      level: index + 1,
      title: level.title.trim(),
    })),
    customTags: draft.customTags.map((tag) => ({
      key: tag.key.trim(),
      title: tag.title.trim(),
      allowedValues: tag.allowedValues,
    })),
  });

export const appendLevel = (levels: LevelDraft[], title: string) => [
  ...levels,
  { level: levels.length + 1, title },
];

export const removeLastLevel = (levels: LevelDraft[]) => levels.slice(0, -1);

// Each validator returns i18n keys of the problems by field.
export interface SemanticTypeErrors {
  id?: string;
  title?: string;
}

export const validateSemanticType = (
  semanticType: SemanticTypeDraft,
  // Every other ID in use, built-ins included.
  otherIds: string[]
): SemanticTypeErrors => {
  const errors: SemanticTypeErrors = {};
  const id = semanticType.id.trim();
  if (!id) {
    errors.id = "settings.catalog-tags.error.id-required";
  } else if (isBuiltinSemanticTypeId(id)) {
    errors.id = "settings.catalog-tags.error.id-reserved";
  } else if (otherIds.includes(id)) {
    errors.id = "settings.catalog-tags.error.id-duplicate";
  }
  if (!semanticType.title.trim()) {
    errors.title =
      "settings.sensitive-data.semantic-types.error.title-required";
  }
  return errors;
};

export interface CustomTagErrors {
  key?: string;
  allowedValues?: string;
}

export const validateCustomTag = (
  tag: CustomTagDraft,
  otherKeys: string[]
): CustomTagErrors => {
  const errors: CustomTagErrors = {};
  const key = tag.key.trim();
  if (!key) {
    errors.key = "settings.catalog-tags.error.key-required";
  } else if (!isValidCustomTagKey(key)) {
    errors.key = "settings.catalog-tags.error.key-invalid";
  } else if (otherKeys.includes(key)) {
    errors.key = "settings.catalog-tags.error.key-duplicate";
  }
  if (tag.allowedValues.length === 0) {
    errors.allowedValues = "settings.catalog-tags.error.values-required";
  }
  return errors;
};

// Adds the text typed into the values input but not yet committed, as the
// input itself would on Enter or blur.
export const withPendingValue = (values: string[], pending: string) => {
  const value = pending.trim();
  return value && !values.includes(value) ? [...values, value] : values;
};

export const hasErrors = (errors: object) => Object.keys(errors).length > 0;

export const isLevelsValid = (levels: LevelDraft[]) =>
  levels.every(({ title }) => title.trim() !== "");
