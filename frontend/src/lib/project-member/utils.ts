import type { Permission } from "@/types/iam";
import { checkRoleContainsAnyPermission } from "@/utils";

export const roleHasDatabaseLimitation = (role: string) => {
  return checkRoleContainsAnyPermission(
    role,
    "bb.sql.select",
    "bb.sql.ddl",
    "bb.sql.dml",
    "bb.sql.explain",
    "bb.sql.info",
    "bb.sql.export"
  );
};

// {{kind}} is spliced raw into translated strings — do not localize.
export type EnvLimitationKind = "DDL" | "DML" | "DDL/DML";

// undefined ⇔ the role carries no DDL/DML permission ⇔ no direct-execution
// field, callout, or row to show.
export const getRoleEnvironmentLimitationKind = (
  role: string
): EnvLimitationKind | undefined => getRolesEnvironmentLimitationKind([role]);

// Roles granted together carry the union of their permissions; unknown roles
// contribute nothing.
export const getRolesEnvironmentLimitationKind = (
  roles: string[]
): EnvLimitationKind | undefined => {
  const has = (permission: Permission) =>
    roles.some((role) => checkRoleContainsAnyPermission(role, permission));
  const hasDDL = has("bb.sql.ddl");
  const hasDML = has("bb.sql.dml");
  if (hasDDL && hasDML) return "DDL/DML";
  if (hasDDL) return "DDL";
  if (hasDML) return "DML";
  return undefined;
};
