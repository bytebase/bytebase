import { useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Alert } from "@/components/ui/alert";
import {
  AlertDialog,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { cn } from "@/lib/utils";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import { State } from "@/types/proto-es/v1/common_pb";
import type { Instance } from "@/types/proto-es/v1/instance_service_pb";
import { extractInstanceResourceName } from "@/utils";
import { getErrorDetail } from "@/utils/connect";

interface InstanceDeleteDialogProps {
  open: boolean;
  instance: Instance;
  forceArchive?: boolean;
  onOpenChange: (open: boolean) => void;
  onDeleted?: () => void;
}

export function InstanceDeleteDialog({
  open,
  instance,
  forceArchive = true,
  onOpenChange,
  onDeleted,
}: InstanceDeleteDialogProps) {
  const { t } = useTranslation();
  const [confirmText, setConfirmText] = useState("");
  const [deleting, setDeleting] = useState(false);
  const [deleteError, setDeleteError] = useState("");
  const deletingRef = useRef(false);
  const archivedNameRef = useRef<string | null>(null);
  const instanceId = useMemo(
    () => extractInstanceResourceName(instance.name),
    [instance.name]
  );
  const isArchived = instance.state === State.DELETED;
  const canConfirm = confirmText === instanceId && !deleting;
  const description = isArchived
    ? t("instance.delete-confirmation", {
        id: instanceId,
        name: instance.title,
      })
    : t("instance.delete-active-confirmation", {
        id: instanceId,
        name: instance.title,
      });

  useEffect(() => {
    if (open && !deletingRef.current) {
      setConfirmText("");
      setDeleteError("");
      archivedNameRef.current = null;
    }
  }, [open, instance.name]);

  useEffect(() => {
    // An observed restore invalidates the step; unchanged stale active props do not.
    if (instance.state === State.ACTIVE) archivedNameRef.current = null;
  }, [instance.state]);

  const handleDelete = async () => {
    if (!canConfirm || deletingRef.current) return;
    deletingRef.current = true;
    setDeleting(true);
    setDeleteError("");
    try {
      const store = useAppStore.getState();
      if (!isArchived && archivedNameRef.current !== instance.name) {
        await store.archiveInstance(instance, forceArchive);
        archivedNameRef.current = instance.name;
      }
      await store.deleteInstance(instance.name);
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("common.deleted"),
      });
      onOpenChange(false);
      onDeleted?.();
    } catch (error: unknown) {
      setDeleteError(getErrorDetail(error) || t("common.failed"));
      pushNotification({
        module: "bytebase",
        style: "CRITICAL",
        title: t("common.delete"),
        description: (error as { message?: string }).message,
      });
    } finally {
      deletingRef.current = false;
      setDeleting(false);
    }
  };

  return (
    <AlertDialog
      open={open}
      onOpenChange={(nextOpen) => {
        if (!deletingRef.current) onOpenChange(nextOpen);
      }}
    >
      <AlertDialogContent className="max-w-lg">
        <AlertDialogTitle>
          {t("common.delete-resource", { type: instance.title })}
        </AlertDialogTitle>
        <AlertDialogDescription className="mt-2">
          {description}
        </AlertDialogDescription>
        <div className="mt-4">
          <Input
            value={confirmText}
            onChange={(event) => setConfirmText(event.target.value)}
            placeholder={instanceId}
            autoFocus
            autoComplete="off"
          />
        </div>
        {deleteError && (
          <Alert variant="error" className="mt-4">
            {deleteError}
          </Alert>
        )}
        <div
          className={cn(
            "flex justify-end gap-x-2",
            deleteError ? "mt-4" : "mt-6"
          )}
        >
          <Button
            appearance="outline"
            disabled={deleting}
            onClick={() => onOpenChange(false)}
          >
            {t("common.cancel")}
          </Button>
          <Button
            variant="destructive"
            disabled={!canConfirm}
            onClick={() => void handleDelete()}
          >
            {t("common.delete")}
          </Button>
        </div>
      </AlertDialogContent>
    </AlertDialog>
  );
}
