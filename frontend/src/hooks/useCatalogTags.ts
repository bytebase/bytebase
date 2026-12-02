import { create } from "@bufbuild/protobuf";
import type { TFunction } from "i18next";
import { useEffect, useMemo } from "react";
import { useTranslation } from "react-i18next";
import {
  catalogTagSettingOf,
  isBuiltinSemanticTypeId,
} from "@/lib/sensitive-data/catalogTags";
import { useAppStore } from "@/stores/app";
import {
  type CatalogTagSetting,
  type CatalogTagSetting_SemanticType,
  CatalogTagSetting_SemanticTypeSchema,
  Setting_SettingName,
} from "@/types/proto-es/v1/setting_service_pb";

// The server returns built-in titles in English; show them in the UI locale
// when a translation exists.
export const localizeSemanticType = (
  semanticType: CatalogTagSetting_SemanticType,
  t: TFunction,
  exists: (key: string) => boolean
): CatalogTagSetting_SemanticType => {
  if (!isBuiltinSemanticTypeId(semanticType.id)) return semanticType;
  const prefix = `dynamic.settings.sensitive-data.semantic-types.template.${semanticType.id.replaceAll(".", "-")}`;
  if (!exists(`${prefix}.title`)) return semanticType;
  return create(CatalogTagSetting_SemanticTypeSchema, {
    ...semanticType,
    title: t(`${prefix}.title`),
    description: t(`${prefix}.description`),
  });
};

export interface CatalogTagDefinitions {
  // False until settings/CATALOG_TAGS has been read.
  loaded: boolean;
  // The setting as the server returned it, for read-modify-write updates.
  setting: CatalogTagSetting;
  // Built-in "bb." types first, with localized titles.
  semanticTypes: CatalogTagSetting_SemanticType[];
  levels: CatalogTagSetting["levels"];
  customTags: CatalogTagSetting["customTags"];
}

// Reads settings/CATALOG_TAGS from the store, fetching it on first use.
export const useCatalogTags = (): CatalogTagDefinitions => {
  const { t, i18n } = useTranslation();
  const raw = useAppStore((state) =>
    state.getSettingByName(Setting_SettingName.CATALOG_TAGS)
  );
  useEffect(() => {
    void useAppStore
      .getState()
      .getOrFetchSettingByName(Setting_SettingName.CATALOG_TAGS, true);
  }, []);
  return useMemo(() => {
    const setting = catalogTagSettingOf(raw);
    return {
      loaded: raw !== undefined,
      setting,
      semanticTypes: setting.semanticTypes.map((semanticType) =>
        localizeSemanticType(semanticType, t, (key) => i18n.exists(key))
      ),
      levels: setting.levels,
      customTags: setting.customTags,
    };
  }, [raw, t, i18n]);
};
