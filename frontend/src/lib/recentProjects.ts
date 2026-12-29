import { create } from "@bufbuild/protobuf";
import { createContextValues } from "@connectrpc/connect";
import { projectServiceClientConnect } from "@/api";
import { silentContextKey } from "@/api/context-key";
import { getProjectName } from "@/lib/resourceName";
import { MAX_RECENT_PROJECT } from "@/stores/app/utils";
import { SearchProjectsRequestSchema } from "@/types/proto-es/v1/project_service_pb";
import { isValidProjectName } from "@/types/v1/project";
import { storageKeyRecentProjects } from "@/utils/storage-keys";
import { celStringList } from "@/utils/v1/celLiteral";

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

export async function fetchRecentProjects(
  names: string[],
  signal: AbortSignal
) {
  const response = await projectServiceClientConnect.searchProjects(
    create(SearchProjectsRequestSchema, {
      filter: `resource_id in ${celStringList(names.map(getProjectName))}`,
      pageSize: names.length,
      showDeleted: false,
    }),
    {
      signal,
      contextValues: createContextValues().set(silentContextKey, true),
    }
  );
  return response.projects;
}
