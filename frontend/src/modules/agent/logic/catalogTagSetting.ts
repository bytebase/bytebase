import { create } from "@bufbuild/protobuf";
import { createContextValues } from "@connectrpc/connect";
import { settingServiceClientConnect } from "@/api";
import { silentContextKey } from "@/api/context-key";
import {
  type CatalogTagSetting,
  GetSettingRequestSchema,
} from "@/types/proto-es/v1/setting_service_pb";

export const CATALOG_TAG_SETTING_NAME = "settings/CATALOG_TAGS";

// The server returns the built-in "bb." semantic types first and the default
// levels even before any custom definition is stored.
export async function readCatalogTagSetting(): Promise<CatalogTagSetting> {
  const setting = await settingServiceClientConnect.getSetting(
    create(GetSettingRequestSchema, { name: CATALOG_TAG_SETTING_NAME }),
    { contextValues: createContextValues().set(silentContextKey, true) }
  );
  if (
    setting.name !== CATALOG_TAG_SETTING_NAME ||
    setting.value?.value.case !== "catalogTags"
  )
    throw new Error("The catalog tag setting could not be verified.");
  return setting.value.value.value;
}
