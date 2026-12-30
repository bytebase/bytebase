import { EllipsisVertical, Pencil } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { router } from "@/app/router";
import { PROJECT_V1_ROUTE_DATABASE_GROUPS } from "@/app/router/handles";
import { DatabaseGroupForm } from "@/components/DatabaseGroupForm";
import { FeatureAttention } from "@/components/FeatureAttention";
import { PermissionGuard } from "@/components/PermissionGuard";
import { Button } from "@/components/ui/button";
import { ConfirmationPopover } from "@/components/ui/confirmation-popover";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { IconButton } from "@/components/ui/icon-button";
import { useProjectByName } from "@/hooks/useProjectByName";
import { preCreateIssue } from "@/lib/plan/issue";
import { useAppStore } from "@/stores/app";
import {
  databaseGroupNamePrefix,
  projectNamePrefix,
} from "@/stores/modules/v1/common";
import { isValidDatabaseGroupName, unknownDatabaseGroup } from "@/types";
import { DatabaseGroupView } from "@/types/proto-es/v1/database_group_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import {
  hasProjectPermissionV2,
  PERMISSIONS_FOR_DATABASE_CHANGE_ISSUE,
} from "@/utils";

export function ProjectDatabaseGroupDetailPage({
  projectId,
  databaseGroupName,
}: {
  projectId: string;
  databaseGroupName: string;
}) {
  const { t } = useTranslation();
  // subscribe to re-render on project cache change
  const projectsByName = useAppStore((s) => s.projectsByName);
  void projectsByName;

  const projectName = `${projectNamePrefix}${projectId}`;
  const project = useProjectByName(projectName);

  const resourceName = `${projectName}/${databaseGroupNamePrefix}${databaseGroupName}`;

  // Subscribe to the cached entry directly (stable ref) and derive the
  // unknown fallback outside the selector — returning `unknownDatabaseGroup()`
  // from the selector would yield a fresh object each call and loop forever.
  const cachedGroup = useAppStore((s) => s.dbGroupsByName[resourceName]);
  const databaseGroup = useMemo(
    () => cachedGroup ?? unknownDatabaseGroup(),
    [cachedGroup]
  );

  const [editing, setEditing] = useState(false);
  const [deleteTarget, setDeleteTarget] = useState<{
    name: string;
    projectName: string;
    title: string;
  } | null>(null);
  const deleteAnchor = useRef<HTMLButtonElement>(null);
  const currentResource = useRef(resourceName);
  currentResource.current = resourceName;
  const deleteTargetRef = useRef(deleteTarget);
  deleteTargetRef.current = deleteTarget;
  useEffect(() => {
    setDeleteTarget(null);
  }, [resourceName]);

  // Fetch the database group on mount
  useEffect(() => {
    useAppStore.getState().getOrFetchDBGroupByName(resourceName, {
      skipCache: true,
      view: DatabaseGroupView.FULL,
    });
  }, [resourceName]);

  const hasDatabaseGroupFeature = useAppStore((s) =>
    s.hasFeature(PlanFeature.FEATURE_DATABASE_GROUPS)
  );

  const hasMatchedDatabases = useMemo(
    () => (databaseGroup?.matchedDatabases.length ?? 0) > 0,
    [databaseGroup]
  );

  const canUpdate = useMemo(
    () =>
      project
        ? hasProjectPermissionV2(project, "bb.databaseGroups.update")
        : false,
    [project]
  );

  const canDelete = useMemo(
    () =>
      project
        ? hasProjectPermissionV2(project, "bb.databaseGroups.delete")
        : false,
    [project]
  );

  const canChangeDatabase = useMemo(
    () =>
      project
        ? PERMISSIONS_FOR_DATABASE_CHANGE_ISSUE.every((p) =>
            hasProjectPermissionV2(project, p)
          )
        : false,
    [project]
  );

  const handleDelete = useCallback(async () => {
    const target = deleteTarget;
    if (
      !target ||
      currentResource.current !== target.name ||
      deleteTargetRef.current !== target
    )
      return false;
    const app = useAppStore.getState();
    const currentProject = app.getProjectByName(target.projectName);
    if (
      !currentProject ||
      !hasProjectPermissionV2(currentProject, "bb.databaseGroups.delete")
    )
      return false;
    await app.deleteDatabaseGroup(target.name);
    if (
      currentResource.current !== target.name ||
      deleteTargetRef.current !== target
    )
      return;
    router.push({ name: PROJECT_V1_ROUTE_DATABASE_GROUPS });
    setDeleteTarget(null);
  }, [deleteTarget]);

  if (!databaseGroup || !project) return null;
  if (!isValidDatabaseGroupName(databaseGroup.name)) return null;

  return (
    <div className="min-h-full flex-1 relative flex flex-col gap-y-4 px-4 lg:px-6 pt-4">
      <FeatureAttention feature={PlanFeature.FEATURE_DATABASE_GROUPS} />

      {hasDatabaseGroupFeature && !editing && (
        <div className="flex flex-row justify-end items-center flex-wrap shrink gap-x-2 gap-y-2">
          <PermissionGuard
            permissions={["bb.plans.create", "bb.sheets.create"]}
            project={project}
          >
            <Button
              appearance="outline"
              disabled={!canChangeDatabase || !hasMatchedDatabases}
              onClick={() => preCreateIssue(project.name, [resourceName])}
              title={
                !hasMatchedDatabases
                  ? t("database-group.no-matched-databases")
                  : undefined
              }
            >
              {t("database.change-database")}
            </Button>
          </PermissionGuard>

          <PermissionGuard
            permissions={["bb.databaseGroups.update"]}
            project={project}
          >
            <Button disabled={!canUpdate} onClick={() => setEditing(true)}>
              <Pencil />
              {t("common.configure")}
            </Button>
          </PermissionGuard>

          {canDelete && (
            <DropdownMenu>
              <DropdownMenuTrigger
                ref={deleteAnchor}
                render={
                  <IconButton
                    icon={EllipsisVertical}
                    tooltip
                    aria-label={t("common.more-actions-for", {
                      name: databaseGroup.title || resourceName,
                    })}
                  />
                }
              />
              <DropdownMenuContent>
                <DropdownMenuItem
                  className="text-error"
                  onClick={() => {
                    if (databaseGroup.name !== resourceName) return;
                    setDeleteTarget({
                      name: resourceName,
                      projectName,
                      title: databaseGroup.title,
                    });
                  }}
                >
                  {t("common.delete")}
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          )}
        </div>
      )}

      <DatabaseGroupForm
        readonly={!editing}
        project={project}
        databaseGroup={databaseGroup}
        onDismiss={() => setEditing(false)}
      />

      <ConfirmationPopover
        failureTitle={t("common.failed")}
        key={resourceName}
        anchor={deleteAnchor}
        open={deleteTarget !== null && deleteTarget.name === resourceName}
        onOpenChange={(open) => {
          if (!open) setDeleteTarget(null);
        }}
        title={t("database-group.delete-group", { name: deleteTarget?.title })}
        description={t("database-group.delete-description")}
        confirmLabel={t("common.delete")}
        onConfirm={handleDelete}
      />
    </div>
  );
}
