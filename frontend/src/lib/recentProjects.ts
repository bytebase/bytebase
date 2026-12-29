import { getProjectName } from "@/lib/resourceName";
import { MAX_RECENT_PROJECT } from "@/stores/app/utils";
import { isValidProjectName } from "@/types/v1/project";
import { storageKeyRecentProjects } from "@/utils/storage-keys";

export function validProjectName(name: string | undefined): name is string {
  return isValidProjectName(name) && !getProjectName(name).includes("/");
}

export function readRecentNames(
  scope: string,
  email: string,
  excludedName: string
) {
  if (!email) return [];
  try {
    const parsed: unknown = JSON.parse(
      localStorage.getItem(storageKeyRecentProjects(scope, email)) ?? "[]"
    );
    if (!Array.isArray(parsed)) return [];
    return [
      ...new Set(
        parsed.filter(
          (name): name is string =>
            typeof name === "string" &&
            validProjectName(name) &&
            name !== excludedName
        )
      ),
    ].slice(0, MAX_RECENT_PROJECT);
  } catch {
    return [];
  }
}
