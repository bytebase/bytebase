import { create } from "@bufbuild/protobuf";
import { createContextValues } from "@connectrpc/connect";
import { EllipsisVertical } from "lucide-react";
import { useCallback, useLayoutEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import {
  databaseServiceClientConnect,
  instanceServiceClientConnect,
} from "@/api";
import { silentContextKey } from "@/api/context-key";
import { router } from "@/app/router";
import { INSTANCE_ROUTE_DASHBOARD } from "@/app/router/handles";
import { Alert, AlertActions } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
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
import { ListDatabasesRequestSchema } from "@/types/proto-es/v1/database_service_pb";
import {
  GetInstanceRequestSchema,
  type Instance,
} from "@/types/proto-es/v1/instance_service_pb";
import type { Project } from "@/types/proto-es/v1/project_service_pb";
import { extractDatabaseResourceName } from "@/utils/v1/database";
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

type ForceArchiveScope = {
  destination: string;
  databases: { name: string; project: string }[];
};

type ForceArchiveReview =
  | { status: "idle" | "loading" | "error" }
  | { status: "ready" | "changed"; scope: ForceArchiveScope };

const idleForceReview: ForceArchiveReview = { status: "idle" };

async function readForceArchiveScope(
  instanceName: string,
  signal: AbortSignal
): Promise<ForceArchiveScope> {
  const destination = useAppStore.getState().serverInfo?.defaultProject;
  if (!destination) throw new Error("Missing default project");

  const databases = new Map<string, string>();
  const seenTokens = new Set<string>();
  let pageToken = "";
  const contextValues = createContextValues().set(silentContextKey, true);
  do {
    if (seenTokens.has(pageToken)) throw new Error("Repeated database page");
    seenTokens.add(pageToken);
    const page = await databaseServiceClientConnect.listDatabases(
      create(ListDatabasesRequestSchema, {
        parent: instanceName,
        pageSize: 1000,
        pageToken,
        showDeleted: true,
      }),
      { signal, contextValues }
    );
    for (const database of page.databases) {
      if (
        extractDatabaseResourceName(database.name).instance !== instanceName ||
        !database.project ||
        databases.has(database.name)
      ) {
        throw new Error("Unexpected database in force-archive scope");
      }
      databases.set(database.name, database.project);
    }
    pageToken = page.nextPageToken;
  } while (pageToken);
  if (destination !== useAppStore.getState().serverInfo?.defaultProject) {
    throw new Error("Default project changed during review");
  }
  return {
    destination,
    databases: [...databases.entries()]
      .filter(([, project]) => project !== destination)
      .sort(([a], [b]) => a.localeCompare(b))
      .map(([name, project]) => ({ name, project })),
  };
}

function sameForceArchiveScope(a: ForceArchiveScope, b: ForceArchiveScope) {
  return (
    a.destination === b.destination &&
    a.databases.length === b.databases.length &&
    a.databases.every(
      ({ name, project }, index) =>
        name === b.databases[index].name &&
        project === b.databases[index].project
    )
  );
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
  const [forceReview, setForceReview] =
    useState<ForceArchiveReview>(idleForceReview);
  const [forceSubmitting, setForceSubmitting] = useState(false);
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
  const scopeRequestRef = useRef<AbortController | null>(null);
  const forceSubmittingRef = useRef(false);
  const instanceContextRef = useRef({ instance, project });

  useLayoutEffect(() => {
    instanceContextRef.current = { instance, project };
  }, [instance, project]);

  const closeArchiveReview = useCallback(() => {
    scopeRequestRef.current?.abort();
    scopeRequestRef.current = null;
    archiveTargetRef.current = null;
    setShowArchiveConfirm(false);
    setForceArchive(false);
    setForceReview(idleForceReview);
  }, []);

  useLayoutEffect(() => {
    closeArchiveReview();
    setShowDeleteConfirm(false);
    return () => {
      scopeRequestRef.current?.abort();
      scopeRequestRef.current = null;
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

  const loadForceReview = async () => {
    const target = archiveTargetRef.current;
    if (!target || !isCurrentArchiveTarget(target)) return;
    scopeRequestRef.current?.abort();
    const request = new AbortController();
    scopeRequestRef.current = request;
    setForceReview({ status: "loading" });
    try {
      const scope = await readForceArchiveScope(target.name, request.signal);
      if (!request.signal.aborted && isCurrentArchiveTarget(target)) {
        setForceReview({ status: "ready", scope });
      }
    } catch {
      if (!request.signal.aborted && isCurrentArchiveTarget(target)) {
        setForceReview({ status: "error" });
      }
    }
  };

  const changeForceArchive = (checked: boolean) => {
    if (forceSubmittingRef.current) return;
    setForceArchive(checked);
    if (checked) {
      if (forceReview.status === "changed") {
        setForceReview({ status: "ready", scope: forceReview.scope });
      } else {
        void loadForceReview();
      }
    } else {
      scopeRequestRef.current?.abort();
      scopeRequestRef.current = null;
      setForceReview(idleForceReview);
    }
  };

  const handleArchive = async () => {
    const target = archiveTargetRef.current;
    if (!target || !isCurrentArchiveTarget(target)) return false;
    const force =
      target.name.startsWith("instances/") && !project && forceArchive;
    if (force) {
      const signal = scopeRequestRef.current?.signal;
      if (forceReview.status !== "ready" || !signal || signal.aborted)
        return false;
      forceSubmittingRef.current = true;
      setForceSubmitting(true);
      try {
        const freshInstance = await instanceServiceClientConnect.getInstance(
          create(GetInstanceRequestSchema, { name: target.name }),
          {
            signal,
            contextValues: createContextValues().set(silentContextKey, true),
          }
        );
        if (
          freshInstance.name !== target.name ||
          freshInstance.state !== State.ACTIVE
        ) {
          return false;
        }
        let scope: ForceArchiveScope;
        try {
          scope = await readForceArchiveScope(target.name, signal);
        } catch {
          if (!signal.aborted && isCurrentArchiveTarget(target)) {
            setForceReview({ status: "error" });
          }
          return false;
        }
        if (signal.aborted || !isCurrentArchiveTarget(target)) return false;
        if (!sameForceArchiveScope(forceReview.scope, scope)) {
          setForceArchive(false);
          setForceReview({ status: "changed", scope });
          return false;
        }
        await useAppStore.getState().archiveInstance(freshInstance, true);
      } finally {
        forceSubmittingRef.current = false;
        setForceSubmitting(false);
      }
    } else {
      if (forceReview.status === "changed") return false;
      await useAppStore.getState().archiveInstance(instance, false);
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
        onOpenChange={(open) => {
          if (!open) closeArchiveReview();
        }}
        anchor={triggerRef}
        title={t("instance.archive-instance-instance-name", {
          0: instance.title,
        })}
        description={t("instance.archived-instances-will-not-be-displayed")}
        confirmLabel={t("common.archive")}
        disabled={
          !showArchive ||
          forceReview.status === "changed" ||
          (forceArchive && forceReview.status !== "ready")
        }
        onConfirm={handleArchive}
      >
        {!project && instance.name.startsWith("instances/") && (
          <label className="flex items-start gap-2 text-sm text-control-light">
            <Checkbox
              checked={forceArchive}
              disabled={forceSubmitting}
              onCheckedChange={changeForceArchive}
            />
            {t("instance.force-archive-review")}
          </label>
        )}
        {forceReview.status === "loading" && (
          <p role="status" className="text-control-light">
            {t("common.loading")}
          </p>
        )}
        {forceReview.status === "error" && (
          <Alert
            variant="error"
            appearance="caption"
            description={t("instance.force-archive-review-unavailable")}
            actions={
              <AlertActions>
                <Button
                  appearance="outline"
                  size="sm"
                  onClick={() => void loadForceReview()}
                >
                  {t("common.refresh")}
                </Button>
              </AlertActions>
            }
          />
        )}
        {forceReview.status === "changed" && (
          <Alert variant="warning" appearance="caption">
            {t("instance.force-archive-review-changed")}
          </Alert>
        )}
        {(forceReview.status === "ready" ||
          forceReview.status === "changed") && (
          <div className="flex flex-col gap-2 text-control-light wrap-anywhere">
            <p>
              {t("instance.force-archive-destination", {
                project: forceReview.scope.destination,
              })}
            </p>
            {forceReview.scope.databases.length === 0 ? (
              <p>{t("instance.force-archive-no-databases")}</p>
            ) : (
              <ul
                aria-label={t("common.databases")}
                className="max-h-40 list-disc overflow-y-auto ps-4"
              >
                {forceReview.scope.databases.map(({ name, project }) => (
                  <li key={name}>
                    {extractDatabaseResourceName(name).databaseName} ({project})
                  </li>
                ))}
              </ul>
            )}
          </div>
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
