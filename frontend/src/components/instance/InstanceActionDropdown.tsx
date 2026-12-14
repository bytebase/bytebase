import { Code, ConnectError } from "@connectrpc/connect";
import { EllipsisVertical } from "lucide-react";
import { useCallback, useLayoutEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { router } from "@/app/router";
import { INSTANCE_ROUTE_DASHBOARD } from "@/app/router/handles";
import { Alert } from "@/components/ui/alert";
import { Checkbox } from "@/components/ui/checkbox";
import { ConfirmationPopover } from "@/components/ui/confirmation-popover";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { cn } from "@/lib/utils";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import { State } from "@/types/proto-es/v1/common_pb";
import type { Instance } from "@/types/proto-es/v1/instance_service_pb";
import type { Project } from "@/types/proto-es/v1/project_service_pb";
import { InstanceDeleteDialog } from "./InstanceDeleteDialog";
import { hasInstancePermission } from "./permission";

interface InstanceActionDropdownProps {
  instance: Instance;
  project?: Project;
  compact?: boolean;
  onArchived?: () => void;
  onDeleted?: () => void;
  onRestored?: () => void;
}

export function InstanceActionDropdown({
  instance,
  project,
  compact = false,
  onArchived,
  onDeleted,
  onRestored,
}: InstanceActionDropdownProps) {
  const { t } = useTranslation();
  const [showDeleteConfirm, setShowDeleteConfirm] = useState(false);
  const [showArchiveConfirm, setShowArchiveConfirm] = useState(false);
  const [forceArchive, setForceArchive] = useState(false);
  const [archiving, setArchiving] = useState(false);
  const [archiveOutcomeUnknown, setArchiveOutcomeUnknown] = useState(false);
  const [menuOpen, setMenuOpen] = useState(false);
  const [restoring, setRestoring] = useState(false);
  const restoringRef = useRef(false);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const skipMenuFinalFocusRef = useRef(false);
  const archiveTargetRef = useRef<{
    name: string;
    workspace: string | undefined;
    user: string | undefined;
  } | null>(null);
  const archivingRef = useRef(false);
  const instanceContextRef = useRef({ instance, project });

  useLayoutEffect(() => {
    instanceContextRef.current = { instance, project };
  }, [instance, project]);

  const closeArchiveReview = useCallback(() => {
    archiveTargetRef.current = null;
    setShowArchiveConfirm(false);
    setForceArchive(false);
  }, []);

  useLayoutEffect(() => {
    closeArchiveReview();
    setArchiveOutcomeUnknown(false);
    setShowDeleteConfirm(false);
    return () => {
      archiveTargetRef.current = null;
    };
  }, [instance.name, project?.name, closeArchiveReview]);

  const canArchive = hasInstancePermission(project, "bb.instances.delete");
  const canRestore = hasInstancePermission(project, "bb.instances.undelete");

  const isCurrentArchiveTarget = (target: typeof archiveTargetRef.current) => {
    const current = instanceContextRef.current;
    const { workspace, currentUser } = useAppStore.getState();
    return (
      !!target &&
      archiveTargetRef.current === target &&
      current.instance.name === target.name &&
      current.instance.state === State.ACTIVE &&
      workspace?.name === target.workspace &&
      currentUser?.name === target.user &&
      hasInstancePermission(current.project, "bb.instances.delete")
    );
  };

  const changeForceArchive = (checked: boolean) => {
    if (archivingRef.current || archiveOutcomeUnknown) return;
    setForceArchive(checked);
  };

  const handleArchive = async () => {
    const target = archiveTargetRef.current;
    if (
      archivingRef.current ||
      archiveOutcomeUnknown ||
      !target ||
      !isCurrentArchiveTarget(target)
    )
      return false;
    const force =
      target.name.startsWith("instances/") && !project && forceArchive;
    archivingRef.current = true;
    setArchiving(true);
    try {
      await useAppStore.getState().archiveInstance(instance, force);
    } catch (error) {
      const rejected =
        error instanceof ConnectError &&
        [
          Code.InvalidArgument,
          Code.PermissionDenied,
          Code.Unauthenticated,
          Code.FailedPrecondition,
        ].includes(error.code);
      if (!rejected && archiveTargetRef.current === target) {
        setArchiveOutcomeUnknown(true);
        return "keep-open" as const;
      }
      return false;
    } finally {
      archivingRef.current = false;
      setArchiving(false);
    }
    if (archiveTargetRef.current !== target) return;
    pushNotification({
      module: "bytebase",
      style: "INFO",
      title: t("instance.successfully-archived-instance", {
        0: instance.title,
      }),
    });
    if (onArchived) {
      onArchived();
    } else {
      router.replace({ name: INSTANCE_ROUTE_DASHBOARD });
    }
  };

  const handleRestore = useCallback(async () => {
    if (
      archivingRef.current ||
      restoringRef.current ||
      !hasInstancePermission(project, "bb.instances.undelete")
    )
      return;
    restoringRef.current = true;
    setRestoring(true);
    try {
      await useAppStore.getState().restoreInstance(instance);
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("instance.successfully-restored-instance", {
          0: instance.title,
        }),
      });
      onRestored?.();
    } catch {
      pushNotification({
        module: "bytebase",
        style: "CRITICAL",
        title: t("common.failed"),
      });
    } finally {
      restoringRef.current = false;
      setRestoring(false);
    }
  }, [instance, onRestored, project, t]);

  const showArchive = instance.state === State.ACTIVE && canArchive;
  const showRestore = instance.state === State.DELETED && canRestore;
  const showDelete = canArchive;

  if (!showArchive && !showRestore && !showDelete) return null;

  return (
    <>
      <DropdownMenu
        open={menuOpen}
        onOpenChange={(open) => {
          if (open && (archivingRef.current || restoringRef.current)) return;
          if (open) skipMenuFinalFocusRef.current = false;
          setMenuOpen(open);
        }}
      >
        <DropdownMenuTrigger
          ref={triggerRef}
          className={cn(
            "inline-flex items-center justify-center rounded-xs text-control hover:bg-control-bg cursor-pointer outline-hidden focus-visible:ring-2 focus-visible:ring-accent disabled:cursor-not-allowed disabled:opacity-50",
            compact ? "size-6" : "size-8"
          )}
          aria-label={t("common.more")}
          disabled={archiving || restoring}
        >
          <EllipsisVertical className="size-4" />
        </DropdownMenuTrigger>
        <DropdownMenuContent
          finalFocus={() =>
            skipMenuFinalFocusRef.current ? false : triggerRef.current
          }
        >
          {showArchive && (
            <DropdownMenuItem
              onClick={() => {
                if (archivingRef.current || restoringRef.current) return;
                skipMenuFinalFocusRef.current = true;
                setMenuOpen(false);
                setForceArchive(false);
                const { workspace, currentUser } = useAppStore.getState();
                archiveTargetRef.current = {
                  name: instance.name,
                  workspace: workspace?.name,
                  user: currentUser?.name,
                };
                setShowArchiveConfirm(true);
              }}
            >
              {t("common.archive")}
            </DropdownMenuItem>
          )}
          {showRestore && (
            <DropdownMenuItem onClick={handleRestore}>
              {t("common.restore")}
            </DropdownMenuItem>
          )}
          {showDelete && (
            <DropdownMenuItem
              className="text-error"
              disabled={archiveOutcomeUnknown}
              onClick={() => {
                // Permanent deletion archives active instances first.
                if (
                  archiveOutcomeUnknown ||
                  archivingRef.current ||
                  restoringRef.current
                )
                  return;
                skipMenuFinalFocusRef.current = true;
                setMenuOpen(false);
                setShowDeleteConfirm(true);
              }}
            >
              {t("common.delete")}
            </DropdownMenuItem>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
      <ConfirmationPopover
        open={showArchiveConfirm}
        onOpenChange={(open) => {
          if (!open && !archivingRef.current) closeArchiveReview();
        }}
        anchor={triggerRef}
        title={t("instance.archive-instance-instance-name", {
          0: instance.title,
        })}
        description={
          <>
            {t("instance.archived-instances-will-not-be-displayed")}{" "}
            {t("instance.archive-preserves-databases")}
          </>
        }
        confirmLabel={t("common.archive")}
        disabled={!showArchive || archiveOutcomeUnknown}
        onConfirm={handleArchive}
      >
        {!project && instance.name.startsWith("instances/") && (
          <label className="flex items-start gap-2 text-sm text-control-light">
            <Checkbox
              checked={forceArchive}
              disabled={archiving || archiveOutcomeUnknown}
              onCheckedChange={changeForceArchive}
            />
            {t("instance.force-archive-review")}
          </label>
        )}
        {archiveOutcomeUnknown && (
          <Alert variant="warning" appearance="caption">
            {t("common.action-outcome-unknown")}
          </Alert>
        )}
      </ConfirmationPopover>
      <InstanceDeleteDialog
        open={showDeleteConfirm}
        instance={instance}
        forceArchive={!project}
        onOpenChange={setShowDeleteConfirm}
        onDeleted={() => {
          if (onDeleted) {
            onDeleted();
          } else {
            router.replace({ name: INSTANCE_ROUTE_DASHBOARD });
          }
        }}
      />
    </>
  );
}
