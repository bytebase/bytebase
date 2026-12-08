import { create } from "@bufbuild/protobuf";
import { Code, ConnectError, createContextValues } from "@connectrpc/connect";
import { useCallback, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { revisionServiceClientConnect } from "@/api";
import { silentContextKey } from "@/api/context-key";
import {
  AlertDialog,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { ConfirmationPopover } from "@/components/ui/confirmation-popover";
import { FormError } from "@/components/ui/form";
import { PagedTableFooter, usePagedData } from "@/hooks/usePagedData";
import { useAppStore } from "@/stores/app";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import {
  GetRevisionRequestSchema,
  type Revision,
  Revision_Type,
} from "@/types/proto-es/v1/revision_service_pb";
import { DatabaseRevisionTable } from "../revision/DatabaseRevisionTable";
import { ImportRevisionSheet } from "../revision/ImportRevisionSheet";

export function DatabaseRevisionPanel({ database }: { database: Database }) {
  const { t } = useTranslation();
  const listRevisionsByDatabase = useAppStore(
    (state) => state.listRevisionsByDatabase
  );
  const deleteRevision = useAppStore((state) => state.deleteRevision);
  const [showCreateRevisionDrawer, setShowCreateRevisionDrawer] =
    useState(false);
  const [selectedNames, setSelectedNames] = useState<Set<string>>(new Set());
  const fetchRevisionList = useCallback(
    async ({
      pageToken,
      pageSize,
    }: {
      pageToken: string;
      pageSize: number;
    }) => {
      const { nextPageToken, revisions } = await listRevisionsByDatabase(
        database.name,
        {
          pageToken,
          pageSize,
        }
      );
      return {
        nextPageToken,
        list: revisions,
      };
    },
    [database.name, listRevisionsByDatabase]
  );
  const paged = usePagedData<Revision>({
    sessionKey: `bb.paged-revision-table.${database.name}`,
    fetchList: fetchRevisionList,
  });

  const refreshRef = useRef(paged.refresh);
  refreshRef.current = paged.refresh;

  const handleRevisionCreated = useCallback((_revisions: Revision[]) => {
    setShowCreateRevisionDrawer(false);
    refreshRef.current();
  }, []);

  const handleRevisionDeleted = useCallback(() => {
    refreshRef.current();
  }, []);

  const [showDeleteConfirm, setShowDeleteConfirm] = useState(false);
  const [deleteTargets, setDeleteTargets] = useState<Revision[]>([]);
  const [deleting, setDeleting] = useState(false);
  const [deleteError, setDeleteError] = useState("");
  const [unknownNames, setUnknownNames] = useState<Set<string>>(new Set());
  const [removedNames, setRemovedNames] = useState<Set<string>>(new Set());
  const deletingRef = useRef(false);
  const generationRef = useRef(0);
  const databaseNameRef = useRef(database.name);
  databaseNameRef.current = database.name;
  const deleteAnchor = useRef<HTMLButtonElement>(null);
  const hasVersionedRevision = deleteTargets.some(
    (revision) => revision.type === Revision_Type.VERSIONED
  );
  const needsVerification = deleteTargets.some((revision) =>
    unknownNames.has(revision.name)
  );

  const readDeletionStatus = async (revision: Revision) => {
    try {
      // Get includes tombstones; fetchRevision may return a pre-delete cache entry.
      const current = await revisionServiceClientConnect.getRevision(
        create(GetRevisionRequestSchema, { name: revision.name }),
        { contextValues: createContextValues().set(silentContextKey, true) }
      );
      if (current.name !== revision.name) return "unknown" as const;
      return current.deleteTime ? ("deleted" as const) : ("present" as const);
    } catch (error) {
      return error instanceof ConnectError && error.code === Code.NotFound
        ? ("deleted" as const)
        : ("unknown" as const);
    }
  };

  const reconcileTargets = (
    targets: Revision[],
    statuses: ("deleted" | "present" | "unknown")[],
    failureMessage: string
  ) => {
    const removed = new Set(
      targets
        .filter((_, index) => statuses[index] === "deleted")
        .map((revision) => revision.name)
    );
    const unknown = targets.filter((_, index) => statuses[index] === "unknown");
    const remaining = targets.filter((revision) => !removed.has(revision.name));
    setRemovedNames((current) => new Set([...current, ...removed]));
    setSelectedNames(
      (current) => new Set([...current].filter((name) => !removed.has(name)))
    );
    setDeleteTargets(remaining);
    setUnknownNames((current) => {
      const next = new Set(current);
      for (const revision of targets) next.delete(revision.name);
      for (const revision of unknown) next.add(revision.name);
      return next;
    });
    setDeleteError(
      unknown.length
        ? t("database.revision.delete-status-unverified")
        : failureMessage
    );
    handleRevisionDeleted();
    if (remaining.length === 0) setShowDeleteConfirm(false);
    return remaining.length === 0;
  };

  const handleDeleteSelected = async () => {
    if (deletingRef.current || needsVerification) return false;
    const targets = deleteTargets;
    const generation = generationRef.current;
    const databaseName = database.name;
    deletingRef.current = true;
    setDeleting(true);
    setDeleteError("");
    try {
      const results = await Promise.allSettled(
        targets.map((revision) => deleteRevision(revision.name))
      );
      if (
        generation !== generationRef.current ||
        databaseName !== databaseNameRef.current
      )
        return false;
      const statuses = await Promise.all(
        targets.map((revision, index) =>
          results[index].status === "fulfilled"
            ? Promise.resolve("deleted" as const)
            : readDeletionStatus(revision)
        )
      );
      if (
        generation !== generationRef.current ||
        databaseName !== databaseNameRef.current
      )
        return false;
      const failure = results.find((result) => result.status === "rejected");
      return reconcileTargets(
        targets,
        statuses,
        failure?.status === "rejected"
          ? failure.reason instanceof Error
            ? failure.reason.message
            : String(failure.reason)
          : ""
      );
    } finally {
      if (
        generation === generationRef.current &&
        databaseName === databaseNameRef.current
      ) {
        deletingRef.current = false;
        setDeleting(false);
      }
    }
  };

  const verifyDeletion = async () => {
    if (deletingRef.current || !needsVerification) return;
    const targets = deleteTargets;
    const generation = generationRef.current;
    const databaseName = database.name;
    deletingRef.current = true;
    setDeleting(true);
    try {
      const statuses = await Promise.all(
        targets.map((revision) =>
          unknownNames.has(revision.name)
            ? readDeletionStatus(revision)
            : Promise.resolve("present" as const)
        )
      );
      if (
        generation !== generationRef.current ||
        databaseName !== databaseNameRef.current
      )
        return;
      reconcileTargets(targets, statuses, "");
    } finally {
      if (
        generation === generationRef.current &&
        databaseName === databaseNameRef.current
      ) {
        deletingRef.current = false;
        setDeleting(false);
      }
    }
  };

  useEffect(() => {
    setUnknownNames(new Set());
    setRemovedNames(new Set());
    setDeleting(false);
    deletingRef.current = false;
    return () => {
      generationRef.current++;
    };
  }, [database.name]);

  // Clear selection on page size change or database switch, but not on loadMore.
  useEffect(() => {
    setSelectedNames(new Set());
    setShowDeleteConfirm(false);
    setDeleteTargets([]);
  }, [paged.pageSize, database.name]);

  return (
    <>
      <div className="flex flex-col gap-y-2">
        <div className="flex items-center justify-between">
          <div />
          <Button
            onClick={() => {
              setShowCreateRevisionDrawer(true);
            }}
          >
            {t("common.import")}
          </Button>
        </div>
        <DatabaseRevisionTable
          revisions={paged.dataList.filter(
            (revision) => !removedNames.has(revision.name)
          )}
          loading={paged.isLoading}
          selectedNames={selectedNames}
          onSelectedNamesChange={setSelectedNames}
        />
        <div className="mt-2 flex items-center justify-between">
          {selectedNames.size > 0 ? (
            <Button
              ref={deleteAnchor}
              variant="destructive"
              disabled={deleting}
              onClick={() => {
                const targets = paged.dataList.filter(
                  (revision) =>
                    selectedNames.has(revision.name) &&
                    !removedNames.has(revision.name)
                );
                setDeleteError(
                  targets.some((revision) => unknownNames.has(revision.name))
                    ? t("database.revision.delete-status-unverified")
                    : ""
                );
                setDeleteTargets(targets);
                setShowDeleteConfirm(targets.length > 0);
              }}
            >
              {t("common.delete")} ({selectedNames.size})
            </Button>
          ) : (
            <div />
          )}
          <PagedTableFooter
            pageSize={paged.pageSize}
            pageSizeOptions={paged.pageSizeOptions}
            onPageSizeChange={paged.onPageSizeChange}
            hasMore={paged.hasMore}
            isFetchingMore={paged.isFetchingMore}
            onLoadMore={paged.loadMore}
          />
        </div>
      </div>

      <AlertDialog
        open={showDeleteConfirm && hasVersionedRevision}
        onOpenChange={(open) => {
          if (!open && !deletingRef.current) setShowDeleteConfirm(false);
        }}
      >
        <AlertDialogContent>
          <AlertDialogTitle>
            {t("database.revision.delete-confirm-dialog")}
          </AlertDialogTitle>
          <AlertDialogDescription>
            {t("database.revision.versioned-delete-description", {
              count: deleteTargets.length,
            })}
          </AlertDialogDescription>
          {deleteError && <FormError>{deleteError}</FormError>}
          <AlertDialogFooter>
            <Button
              appearance="outline"
              disabled={deleting}
              onClick={() => setShowDeleteConfirm(false)}
            >
              {t("common.cancel")}
            </Button>
            {needsVerification && (
              <Button
                disabled={deleting}
                appearance="outline"
                onClick={() => void verifyDeletion()}
              >
                {t("common.verify")}
              </Button>
            )}
            <Button
              disabled={
                deleting || needsVerification || deleteTargets.length === 0
              }
              variant="destructive"
              onClick={handleDeleteSelected}
            >
              {t("common.delete")}
            </Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
      <ConfirmationPopover
        open={showDeleteConfirm && !hasVersionedRevision}
        onOpenChange={setShowDeleteConfirm}
        anchor={deleteAnchor}
        title={t("database.revision.delete-confirm-dialog")}
        description={t("database.revision.delete-description", {
          count: deleteTargets.length,
        })}
        confirmLabel={t("common.delete")}
        disabled={deleting || needsVerification || deleteTargets.length === 0}
        onConfirm={handleDeleteSelected}
      >
        {deleteError && <FormError>{deleteError}</FormError>}
        {needsVerification && (
          <Button
            disabled={deleting}
            appearance="outline"
            size="sm"
            onClick={() => void verifyDeletion()}
          >
            {t("common.verify")}
          </Button>
        )}
      </ConfirmationPopover>

      <ImportRevisionSheet
        databaseName={database.name}
        projectName={database.project}
        open={showCreateRevisionDrawer}
        onCreated={handleRevisionCreated}
        onOpenChange={setShowCreateRevisionDrawer}
      />
    </>
  );
}
