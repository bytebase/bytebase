import { create } from "@bufbuild/protobuf";
import { Plus, RefreshCw } from "lucide-react";
import { memo, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { rolloutServiceClientConnect } from "@/api";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogTitle,
} from "@/components/ui/dialog";
import { pushNotification } from "@/stores";
import type { Stage } from "@/types/proto-es/v1/rollout_service_pb";
import {
  CreateRolloutRequestSchema,
  Task_Status,
} from "@/types/proto-es/v1/rollout_service_pb";
import { usePlanDetailContext } from "../../shell/PlanDetailContext";
import { DeployStageRollbackSection } from "./DeployStageRollbackSection";
import { DeployTaskFilter } from "./DeployTaskFilter";
import { DeployTaskList } from "./DeployTaskList";

// One instance per stage, all kept mounted; the parent hides the inactive
// ones. Because an instance is permanently bound to its stage, per-stage view
// state (the status filter here, selection/expansion in the list) is scoped by
// construction — a filter can never leak onto another stage's tasks
// (BYT-9762), and it survives switching away and back.
//
// memo: with stage identity stable across renders (identity-preserving
// snapshot), parent-local re-renders in DeployBranch (e.g. the optimistic tab
// highlight) skip this whole subtree. Context changes still propagate to the
// consumers below regardless of memo.
export const DeployStageContentView = memo(function DeployStageContentView({
  stage,
  active = true,
}: {
  stage: Stage;
  active?: boolean;
}) {
  const { t } = useTranslation();
  const page = usePlanDetailContext();
  const [filterStatuses, setFilterStatuses] = useState<Task_Status[]>([]);
  const [createOpen, setCreateOpen] = useState(false);
  const [creating, setCreating] = useState(false);
  const [createError, setCreateError] = useState("");
  const creatingRef = useRef(false);
  const creationAcknowledgedRef = useRef(false);
  const [creationAcknowledged, setCreationAcknowledged] = useState(false);

  const isStageCreated = stage.tasks.length > 0;

  // Pass `stage` through untouched when no filter is active (the common case)
  // and memoize the filtered variant — a fresh stage object every render would
  // re-render the whole task list for nothing.
  const filteredStage = useMemo(
    () =>
      filterStatuses.length > 0
        ? {
            ...stage,
            tasks: stage.tasks.filter((task) =>
              filterStatuses.includes(task.status)
            ),
          }
        : stage,
    [filterStatuses, stage]
  );

  return (
    <div className="w-full">
      <div className="px-4">
        <div className="flex w-full flex-row items-center justify-between gap-2 py-4">
          <div className="flex flex-row items-center gap-3">
            {isStageCreated && (
              <DeployTaskFilter
                onChange={setFilterStatuses}
                selectedStatuses={filterStatuses}
                stage={stage}
              />
            )}
          </div>

          {/* The bulk "run this stage" advance now lives in the page header's
              lifecycle slot (Run · {stage}, frontier-only — BYT-9722), so this
              row no longer duplicates it. "Create" is a separate action for a
              stage that doesn't exist in the rollout yet; per-task actions and
              the multi-select toolbar below still cover ad hoc runs. */}
          {!isStageCreated && (
            <div className="flex shrink-0 items-center gap-x-2">
              <Button onClick={() => setCreateOpen(true)} size="sm">
                {creationAcknowledged ? (
                  <RefreshCw className="size-4" />
                ) : (
                  <Plus className="size-4" />
                )}
                {t(creationAcknowledged ? "common.refresh" : "common.create")}
              </Button>
              <Dialog
                open={createOpen}
                onOpenChange={(nextOpen) => {
                  if (!creatingRef.current) setCreateOpen(nextOpen);
                }}
              >
                <DialogContent className="max-w-lg">
                  <DialogTitle>
                    {t(
                      creationAcknowledged ? "common.refresh" : "common.create"
                    )}
                  </DialogTitle>
                  <DialogDescription>
                    {creationAcknowledged
                      ? t("rollout.stage.created-refresh-needed")
                      : t("rollout.stage.confirm-create")}
                  </DialogDescription>
                  {createError && (
                    <Alert variant="error" className="mt-4">
                      {createError}
                    </Alert>
                  )}
                  <DialogFooter>
                    <Button
                      disabled={creating}
                      appearance="secondary"
                      onClick={() => setCreateOpen(false)}
                    >
                      {t(
                        creationAcknowledged ? "common.close" : "common.cancel"
                      )}
                    </Button>
                    <Button
                      disabled={creating}
                      onClick={async () => {
                        if (creatingRef.current) return;
                        creatingRef.current = true;
                        setCreating(true);
                        setCreateError("");
                        try {
                          if (!creationAcknowledgedRef.current) {
                            await rolloutServiceClientConnect.createRollout(
                              create(CreateRolloutRequestSchema, {
                                parent: page.plan.name,
                                target: stage.environment,
                              })
                            );
                            creationAcknowledgedRef.current = true;
                            setCreationAcknowledged(true);
                            pushNotification({
                              module: "bytebase",
                              style: "SUCCESS",
                              title: t("common.created"),
                            });
                          }
                          await page.refreshState();
                          setCreateOpen(false);
                        } catch (error) {
                          setCreateError(
                            error instanceof Error
                              ? error.message
                              : String(error)
                          );
                          pushNotification({
                            module: "bytebase",
                            style: "CRITICAL",
                            title: t("common.error"),
                            description: String(error),
                          });
                        } finally {
                          creatingRef.current = false;
                          setCreating(false);
                        }
                      }}
                    >
                      {t(
                        creationAcknowledged
                          ? "common.refresh"
                          : "common.create"
                      )}
                    </Button>
                  </DialogFooter>
                </DialogContent>
              </Dialog>
            </div>
          )}
        </div>
      </div>

      <div className="flex flex-col">
        <DeployTaskList
          active={active}
          readonly={!isStageCreated}
          stage={filteredStage}
        />

        {isStageCreated && <DeployStageRollbackSection stage={stage} />}
      </div>
    </div>
  );
});
