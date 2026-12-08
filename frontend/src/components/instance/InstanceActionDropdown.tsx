import { EllipsisVertical } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { router } from "@/app/router";
import { INSTANCE_ROUTE_DASHBOARD } from "@/app/router/handles";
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
  const [menuOpen, setMenuOpen] = useState(false);
  const [restoring, setRestoring] = useState(false);
  const restoringRef = useRef(false);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const skipMenuFinalFocusRef = useRef(false);
  const archiveTargetRef = useRef<string | null>(null);

  useEffect(() => {
    setShowArchiveConfirm(false);
    setShowDeleteConfirm(false);
    setForceArchive(false);
    archiveTargetRef.current = null;
  }, [instance.name]);

  const canArchive = hasInstancePermission(project, "bb.instances.delete");
  const canRestore = hasInstancePermission(project, "bb.instances.undelete");

  const handleArchive = useCallback(async () => {
    if (
      archiveTargetRef.current !== instance.name ||
      !hasInstancePermission(project, "bb.instances.delete") ||
      instance.state !== State.ACTIVE
    )
      return false;
    await useAppStore
      .getState()
      .archiveInstance(instance, !project && forceArchive);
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
  }, [forceArchive, instance, onArchived, project, t]);

  const handleRestore = useCallback(async () => {
    if (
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
          disabled={restoring}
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
                skipMenuFinalFocusRef.current = true;
                setMenuOpen(false);
                setForceArchive(false);
                archiveTargetRef.current = instance.name;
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
              onClick={() => {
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
        onOpenChange={setShowArchiveConfirm}
        anchor={triggerRef}
        title={t("instance.archive-instance-instance-name", {
          0: instance.title,
        })}
        description={t("instance.archived-instances-will-not-be-displayed")}
        confirmLabel={t("common.archive")}
        onConfirm={handleArchive}
      >
        {!project && (
          <label className="flex items-start gap-2 text-sm text-control-light">
            <Checkbox
              checked={forceArchive}
              onCheckedChange={setForceArchive}
            />
            {t("instance.force-archive-description")}
          </label>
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
