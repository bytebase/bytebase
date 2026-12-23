import {
  databaseNamePrefix,
  instanceNamePrefix,
} from "@/stores/modules/v1/common";
import type { DatabaseResource } from "@/types";

export type DatabaseResourceType =
  | "databases"
  | "schemas"
  | "tables"
  | "columns";

export const parseStringToResource = (
  key: string
): DatabaseResource | undefined => {
  // The key starts with either instances/{instance} or
  // projects/{project}/instances/{instance}, followed by a database and
  // optional schema/table/column descendants.
  const sections = key.split("/");
  const resource: DatabaseResource = {
    databaseFullName: "",
  };
  let projectName = "";
  let instanceName = "";

  while (sections.length > 0) {
    const keyword = sections.shift() as
      | DatabaseResourceType
      | "projects"
      | "instances";
    const data = sections.shift() || "";

    switch (keyword) {
      case "projects":
        if (!data) return;
        projectName = `projects/${data}`;
        break;
      case "instances": {
        resource.instanceResourceId = data;
        instanceName = projectName
          ? `${projectName}/instances/${data}`
          : `${instanceNamePrefix}${data}`;
        if (resource.databaseResourceId) {
          resource.databaseFullName = `${instanceName}/${databaseNamePrefix}${resource.databaseResourceId}`;
        }
        break;
      }
      case "databases": {
        resource.databaseResourceId = data;
        if (instanceName) {
          resource.databaseFullName = `${instanceName}/${databaseNamePrefix}${resource.databaseResourceId}`;
        }
        break;
      }
      case "schemas":
        resource.schema = data;
        break;
      case "tables":
        resource.table = data;
        break;
      case "columns":
        if (data) {
          resource.columns = [data];
        }
        break;
      default:
        return;
    }
  }

  if (!resource.databaseFullName) {
    return;
  }

  return resource;
};
