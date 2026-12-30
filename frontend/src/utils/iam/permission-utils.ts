import type { Permission } from "@/types";
import type { Project } from "@/types/proto-es/v1/project_service_pb";
import { hasProjectPermissionV2 } from "./permission";

export const PLAN_DETAIL_PERMISSIONS: Permission[] = [
  "bb.plans.get",
  "bb.planCheckRuns.get",
  "bb.taskRuns.list",
];

export const PERMISSIONS_FOR_DATABASE_CHANGE_ISSUE: Permission[] = [
  "bb.plans.create",
  "bb.sheets.create",
];

export const PERMISSIONS_FOR_DATABASE_CREATE_ISSUE: Permission[] = [
  "bb.issues.create",
  ...PERMISSIONS_FOR_DATABASE_CHANGE_ISSUE,
];

export const hasPermissionToCreateChangeDatabaseIssueInProject = (
  project: Project
) => {
  return PERMISSIONS_FOR_DATABASE_CHANGE_ISSUE.every((p) =>
    hasProjectPermissionV2(project, p)
  );
};
