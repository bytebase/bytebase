import { useMemo } from "react";
import { isBuiltinSemanticTypeId } from "@/lib/sensitive-data/catalogTags";
import type { CatalogTagSetting_SemanticType } from "@/types/proto-es/v1/setting_service_pb";
import { useCatalogTags } from "./useCatalogTags";

export const useSemanticTypes = (): {
  // The custom (non-"bb.") types.
  configuredSemanticTypes: CatalogTagSetting_SemanticType[];
  // Built-in types first, then the custom ones.
  semanticTypes: CatalogTagSetting_SemanticType[];
} => {
  const { semanticTypes } = useCatalogTags();
  return useMemo(
    () => ({
      configuredSemanticTypes: semanticTypes.filter(
        ({ id }) => !isBuiltinSemanticTypeId(id)
      ),
      semanticTypes,
    }),
    [semanticTypes]
  );
};
