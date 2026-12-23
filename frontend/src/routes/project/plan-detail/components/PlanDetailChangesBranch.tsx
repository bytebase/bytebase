import { clone, create } from "@bufbuild/protobuf";
import {
  CheckCircle,
  DatabaseIcon,
  EllipsisVertical,
  ExternalLink,
  FolderTree,
  Loader2,
  Pencil,
  Plus,
  XCircle,
} from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { v4 as uuidv4 } from "uuid";
import {
  instanceRoleServiceClientConnect,
  planServiceClientConnect,
} from "@/api";
import { router } from "@/app/router";
import {
  PROJECT_V1_ROUTE_DATABASE_GROUP_DETAIL,
  PROJECT_V1_ROUTE_PLAN_DETAIL_SPEC_DETAIL,
} from "@/app/router/handles";
import { EngineIcon } from "@/components/EngineIcon";
import { EnvironmentLabel } from "@/components/EnvironmentLabel";
import { GhostFlagsButton } from "@/components/ghost/GhostFlagsButton";
import { RouterLink } from "@/components/RouterLink";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { ConfirmationPopover } from "@/components/ui/confirmation-popover";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { SearchInput } from "@/components/ui/search-input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { Switch } from "@/components/ui/switch";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Tooltip } from "@/components/ui/tooltip";
import { useCurrentUser } from "@/hooks/useAppState";
import { useOnKeyChange } from "@/hooks/useOnKeyChange";
import { useProjectByName } from "@/hooks/useProjectByName";
import { useSessionPageSize } from "@/hooks/useSessionPageSize";
import { seedSheetStatement } from "@/hooks/useSheetStatement";
import {
  expandSpecTargets,
  planCheckRunListForSpec,
  transformReleaseCheckResultsToPlanCheckRuns,
} from "@/lib/plan/check";
import { cn } from "@/lib/utils";
import { getProjectNameAndDatabaseGroupName, pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import {
  isValidDatabaseGroupName,
  isValidDatabaseName,
  isValidReleaseName,
  unknownDatabaseGroup,
} from "@/types";
import { State } from "@/types/proto-es/v1/common_pb";
import type { DatabaseGroup } from "@/types/proto-es/v1/database_group_service_pb";
import { DatabaseGroupView } from "@/types/proto-es/v1/database_group_service_pb";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import { SyncStatus } from "@/types/proto-es/v1/database_service_pb";
import { ListInstanceRolesRequestSchema } from "@/types/proto-es/v1/instance_role_service_pb";
import {
  Plan_ChangeDatabaseConfigSchema,
  type Plan_Spec,
  Plan_SpecSchema,
  PlanSchema,
  UpdatePlanRequestSchema,
} from "@/types/proto-es/v1/plan_service_pb";
import type { CheckReleaseResponse_CheckResult } from "@/types/proto-es/v1/release_service_pb";
import { unknownDatabase } from "@/types/v1/database";
import {
  extractDatabaseResourceName,
  getDatabaseEnvironment,
  getInstanceResource,
  hasProjectPermissionV2,
} from "@/utils";
import { getStatementSize } from "@/utils/sheet";
import { extractDatabaseGroupName } from "@/utils/v1/databaseGroup";
import {
  BACKUP_AVAILABLE_ENGINES,
  type IsolationLevel,
} from "@/utils/v1/instance";
import { sheetNameOfSpec } from "@/utils/v1/issue/plan";
import { extractSheetUID, getSheetStatement } from "@/utils/v1/sheet";
import { usePlanChangeReferenceData } from "../hooks/usePlanChangeReferenceData";
import { useChecksInReview } from "../hooks/useSqlReviewV2";
import { usePlanDetailStore } from "../shared/stores/usePlanDetailStore";
import { usePlanDetailContext } from "../shell/PlanDetailContext";
import { derivePlanChangeReference } from "../utils/changeReference";
import {
  getDefaultGhostConfig,
  getGhostConfig as getGhostConfigFromStatement,
  updateGhostConfig,
  updateIsolationLevel,
  updateRoleSetter,
  updateTransactionMode,
} from "../utils/directiveUtils";
import {
  getLocalSheetByName,
  getNextLocalSheetUID,
  getSpecStatementContent,
  isSameStatementContent,
  setLocalSheetStatement,
  useLocalSheetsVersion,
} from "../utils/localSheet";
import {
  allowGhostForDatabase,
  getPlanOptionVisibility,
} from "../utils/options";
import { getSelectedSpec, isReleaseBackedPlan } from "../utils/spec";
import { updateSpecSheetWithStatement } from "../utils/specMutation";
import {
  filterPlanTargets,
  getDatabaseGroupRouteParams,
  splitInlineDatabases,
} from "../utils/targets";
import { hasChangeWithoutTargets } from "./lifecycle/advanceState";
import { PlanChangeReference } from "./PlanChangeReference";
import { PlanDetailAggregateChecks } from "./PlanDetailAggregateChecks";
import { PlanDetailDraftChecks } from "./PlanDetailDraftChecks";
import { PlanDetailFieldLabel } from "./PlanDetailFieldLabel";
import { PlanDetailStatementSection } from "./PlanDetailStatementSection";
import { PlanDetailTabItem, PlanDetailTabStrip } from "./PlanDetailTabStrip";
import { PlanTargetDisplay } from "./PlanTargetDisplay";
import { usePlacedUnresolvedThreadCounts } from "./threads/useUnresolvedThreadCounts";

const DEFAULT_VISIBLE_TARGETS = 20;
const DATABASE_GROUP_VISIBLE_DATABASES = 3;
const EMPTY_SELECT_VALUE = "__empty__";

const pushSpecDetailRoute = (
  projectId: string,
  planId: string,
  specId: string
) =>
  router.push(
    {
      name: PROJECT_V1_ROUTE_PLAN_DETAIL_SPEC_DETAIL,
      params: { planId, projectId, specId },
    },
    { preventScrollReset: true }
  );

type DraftCheckResultState = {
  results: CheckReleaseResponse_CheckResult[];
  content: Uint8Array | undefined;
  targets: string;
};

// Draft check results describe the targets they were checked against.
const specTargetSignature = (spec: Plan_Spec | undefined) =>
  JSON.stringify(
    spec?.config.case === "changeDatabaseConfig"
      ? spec.config.value.targets
      : []
  );

export function PlanDetailChangesBranch({
  selectedSpecId,
  onSelectedSpecIdChange,
}: {
  selectedSpecId: string;
  onSelectedSpecIdChange: (specId: string) => void;
}) {
  const { t } = useTranslation();
  const page = usePlanDetailContext();
  const { patchState } = page;
  const currentUser = useCurrentUser();
  const checksInReview = useChecksInReview();
  const unresolvedThreadsBySpec = usePlacedUnresolvedThreadCounts(
    page.issue?.name,
    page.plan.specs,
    `projects/${page.projectId}`
  );
  // subscribe to re-render on project cache change
  const projectsByName = useAppStore((s) => s.projectsByName);
  void projectsByName;
  const project = useProjectByName(`projects/${page.projectId}`);
  const [showAddSpecSheet, setShowAddSpecSheet] = useState(false);
  const [showTargetSelectorSheet, setShowTargetSelectorSheet] = useState(false);
  const [specPendingDelete, setSpecPendingDelete] = useState<Plan_Spec | null>(
    null
  );
  const deleteAnchors = useRef(new Map<string, HTMLButtonElement>());
  const [deleteLabel, setDeleteLabel] = useState("");
  // Locally-held new spec for an already-created plan. We don't persist a new
  // spec to the backend at the "pick targets" step — that would create a spec
  // with an empty SQL statement. The spec lives here until the user fills in
  // a statement and saves; that single save commits the sheet and the spec
  // together via PlanDetailStatementSection's existing save flow.
  const [pendingNewSpec, setPendingNewSpec] = useState<Plan_Spec | null>(null);
  // Whether the draft tab is the active selection. Tracked separately from
  // selectedSpecId (which mirrors the URL) so a draft can be selected even
  // when the URL still points at a real spec.
  const [isPendingSelected, setIsPendingSelected] = useState(false);
  const [draftCheckResultsBySpecId, setDraftCheckResultsBySpecId] = useState<
    Record<string, DraftCheckResultState | undefined>
  >({});
  const [statementVersionBySpecId, setStatementVersionBySpecId] = useState<
    Record<string, number>
  >({});
  const pageKeyRef = useRef(page.pageKey);
  pageKeyRef.current = page.pageKey;

  useEffect(() => {
    setShowAddSpecSheet(false);
    setShowTargetSelectorSheet(false);
    setSpecPendingDelete(null);
    setPendingNewSpec(null);
    setIsPendingSelected(false);
    setDraftCheckResultsBySpecId({});
    setStatementVersionBySpecId({});
  }, [page.pageKey]);
  const specs = page.plan.specs ?? [];
  // Specs visible in the tab strip — real specs plus any pending draft.
  const visibleSpecs = useMemo(
    () => (pendingNewSpec ? [...specs, pendingNewSpec] : specs),
    [specs, pendingNewSpec]
  );
  const changeReferenceResources = usePlanChangeReferenceData(visibleSpecs);
  const selectedSpec = useMemo(() => {
    if (pendingNewSpec && isPendingSelected) {
      return pendingNewSpec;
    }
    return getSelectedSpec({ selectedSpecId, specs });
  }, [pendingNewSpec, isPendingSelected, selectedSpecId, specs]);
  const setDisplayedSpecId = usePlanDetailStore((s) => s.setDisplayedSpecId);
  const displayedSpecId = selectedSpec?.id;
  useEffect(() => {
    setDisplayedSpecId(displayedSpecId);
    return () => setDisplayedSpecId(undefined);
  }, [displayedSpecId, setDisplayedSpecId]);
  const canModifySpecs = useMemo(() => {
    if (page.plan.state === State.DELETED) return false;
    if (page.readonly) return false;
    // Release-backed plans are locked to the release artifact — neither the
    // spec list nor the targets can be edited after the plan exists.
    if (isReleaseBackedPlan(page.plan.specs)) return false;
    if (page.isCreating) return true;
    return (
      !(page.plan.hasRollout && !page.issue?.draft) &&
      (page.plan.creator === currentUser.name ||
        hasProjectPermissionV2(project, "bb.plans.update"))
    );
  }, [
    currentUser.name,
    page.isCreating,
    page.plan.creator,
    page.plan.hasRollout,
    page.issue?.draft,
    page.plan.specs,
    page.plan.state,
    page.readonly,
    project,
  ]);

  const commitSpecs = useCallback(
    async (nextSpecs: Plan_Spec[]) => {
      const planPatch = clone(PlanSchema, page.plan);
      planPatch.specs = nextSpecs;

      if (page.isCreating) {
        patchState({ plan: planPatch });
        return planPatch;
      }

      const actionPageKey = page.pageKey;
      const response = await planServiceClientConnect.updatePlan(
        create(UpdatePlanRequestSchema, {
          plan: planPatch,
          updateMask: { paths: ["specs"] },
        })
      );
      if (pageKeyRef.current !== actionPageKey) return undefined;
      patchState({ plan: response });
      return response;
    },
    [page.isCreating, page.pageKey, page.plan, patchState]
  );

  const selectSpec = useCallback(
    (specId: string) => {
      if (specId === pendingNewSpec?.id) {
        setIsPendingSelected(true);
        return;
      }
      if (page.isCreating) {
        // No URL drives the selection during plan creation.
        onSelectedSpecIdChange(specId);
        return;
      }
      // Let the URL change drive selectedSpecId via the sync effect in the
      // parent. Updating local state optimistically would bypass the leave
      // confirm dialog when the navigation is cancelled.
      void pushSpecDetailRoute(page.projectId, page.planId, specId);
    },
    [
      onSelectedSpecIdChange,
      page.isCreating,
      page.planId,
      page.projectId,
      pendingNewSpec?.id,
    ]
  );

  const handleSpecCreate = async (targets: string[]) => {
    try {
      const sheetUID = getNextLocalSheetUID();
      const localSheet = getLocalSheetByName(
        `${project.name}/sheets/${sheetUID}`
      );
      const spec = create(Plan_SpecSchema, {
        id: uuidv4(),
        config: {
          case: "changeDatabaseConfig",
          value: create(Plan_ChangeDatabaseConfigSchema, {
            sheet: localSheet.name,
            targets,
          }),
        },
      });

      if (page.isCreating) {
        // The whole plan is local during creation; just append to plan.specs.
        await commitSpecs([...page.plan.specs, spec]);
        selectSpec(spec.id);
        pushNotification({
          module: "bytebase",
          style: "SUCCESS",
          title: t("common.updated"),
        });
        setShowAddSpecSheet(false);
        return;
      }

      // Already-created plan: hold the spec as a draft. The first statement
      // save commits the sheet and the spec together, so we never persist an
      // empty-statement spec to the backend.
      setPendingNewSpec(spec);
      setIsPendingSelected(true);
      setShowAddSpecSheet(false);
      return;
    } catch (error) {
      pushNotification({
        module: "bytebase",
        style: "CRITICAL",
        title: t("common.error"),
        description: String(error),
      });
      return;
    }
  };

  const handleDeleteSpec = async () => {
    const targetSpec = specPendingDelete;
    if (!targetSpec || page.plan.specs.length <= 1) {
      setSpecPendingDelete(null);
      return;
    }
    const nextSpecs = page.plan.specs.filter(
      (spec) => spec.id !== targetSpec.id
    );
    const fallbackSpec = nextSpecs[0];
    const actionPageKey = page.pageKey;
    try {
      const updated = await commitSpecs(nextSpecs);
      if (!updated || pageKeyRef.current !== actionPageKey) return false;
      if (fallbackSpec) {
        selectSpec(fallbackSpec.id);
      }
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("common.updated"),
      });
      setSpecPendingDelete(null);
      return true;
    } catch (error) {
      if (pageKeyRef.current !== actionPageKey) return false;
      pushNotification({
        module: "bytebase",
        style: "CRITICAL",
        title: t("common.error"),
        description: String(error),
      });
      throw error;
    }
  };

  const handleTargetsUpdate = async (targets: string[]) => {
    if (!selectedSpec) return;
    // Pending draft is local only — update in place without hitting the API.
    if (pendingNewSpec && selectedSpec.id === pendingNewSpec.id) {
      const patched = clone(Plan_SpecSchema, pendingNewSpec);
      if (patched.config.case === "changeDatabaseConfig") {
        patched.config.value.targets = targets;
      }
      setPendingNewSpec(patched);
      setShowTargetSelectorSheet(false);
      return;
    }
    const nextSpecs = page.plan.specs.map((spec) => {
      if (spec.id !== selectedSpec.id) return spec;
      const patched = clone(Plan_SpecSchema, spec);
      if (patched.config.case === "changeDatabaseConfig") {
        patched.config.value.targets = targets;
      }
      return patched;
    });
    const actionPageKey = page.pageKey;
    try {
      const updated = await commitSpecs(nextSpecs);
      if (!updated || pageKeyRef.current !== actionPageKey) return;
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("common.updated"),
      });
      setShowTargetSelectorSheet(false);
    } catch (error) {
      if (pageKeyRef.current !== actionPageKey) return;
      pushNotification({
        module: "bytebase",
        style: "CRITICAL",
        title: t("common.error"),
        description: String(error),
      });
    }
  };

  useEffect(() => {
    // Skip when the draft is the active selection — the parent's
    // selectedSpecId mirrors the URL, and the draft has no URL yet.
    if (
      selectedSpec &&
      selectedSpec.id !== selectedSpecId &&
      selectedSpec.id !== pendingNewSpec?.id
    ) {
      onSelectedSpecIdChange(selectedSpec.id);
    }
  }, [onSelectedSpecIdChange, pendingNewSpec, selectedSpec, selectedSpecId]);

  // Once the URL (and therefore selectedSpecId) lands on a real spec, the
  // draft is no longer the active selection. We don't clear pending eagerly
  // on tab click so the leave-confirm dialog can intercept and keep the
  // draft visible until the user discards.
  useEffect(() => {
    setIsPendingSelected(false);
  }, [selectedSpecId]);

  // Once the draft spec has been committed (the statement save adds it to
  // page.plan.specs), drop the local pending state so it's no longer rendered
  // as a separate tab. Selection follows the freshly-persisted spec.
  useEffect(() => {
    if (
      pendingNewSpec &&
      page.plan.specs.some((spec) => spec.id === pendingNewSpec.id)
    ) {
      const committedId = pendingNewSpec.id;
      setPendingNewSpec(null);
      setIsPendingSelected(false);
      // Push the URL now that the spec is persisted, so refresh keeps state.
      if (!page.isCreating) {
        void pushSpecDetailRoute(page.projectId, page.planId, committedId);
      }
    }
  }, [
    page.isCreating,
    page.plan.specs,
    page.planId,
    page.projectId,
    pendingNewSpec,
  ]);

  const selectedSpecIdForDraftChecks = selectedSpec?.id;
  const selectedSpecTargets = specTargetSignature(selectedSpec);
  const draftCheckPageKey = page.pageKey;
  const handleDraftCheckResultsChange = useCallback(
    (
      content: Uint8Array | undefined,
      results: CheckReleaseResponse_CheckResult[] | undefined
    ) => {
      if (
        !selectedSpecIdForDraftChecks ||
        pageKeyRef.current !== draftCheckPageKey
      )
        return;
      setDraftCheckResultsBySpecId((prev) => {
        const nextState = results
          ? { results, content, targets: selectedSpecTargets }
          : undefined;
        const previousState = prev[selectedSpecIdForDraftChecks];
        if (
          previousState?.content === nextState?.content &&
          previousState?.results === nextState?.results &&
          previousState?.targets === nextState?.targets
        ) {
          return prev;
        }
        return {
          ...prev,
          [selectedSpecIdForDraftChecks]: nextState,
        };
      });
    },
    [draftCheckPageKey, selectedSpecIdForDraftChecks, selectedSpecTargets]
  );
  const handleStatementPersisted = useCallback((specId: string) => {
    setStatementVersionBySpecId((prev) => ({
      ...prev,
      [specId]: (prev[specId] ?? 0) + 1,
    }));
  }, []);
  // Re-read on every local sheet edit so the staleness gate below hides check
  // results computed for SQL that has since changed (this component doesn't
  // otherwise re-render on a local edit).
  const localSheetsVersion = useLocalSheetsVersion();
  const draftContent = useMemo(
    // localSheetsVersion is a dep so the read re-runs on a local sheet edit.
    () =>
      selectedSpec && page.isCreating
        ? getSpecStatementContent(selectedSpec)
        : undefined,
    [selectedSpec, page.isCreating, localSheetsVersion]
  );
  const draftCheckState = selectedSpec
    ? draftCheckResultsBySpecId[selectedSpec.id]
    : undefined;
  // Memoized on the two content references so the byte fallback only runs when
  // one of them actually changes (an edit), not on every render.
  const draftCheckResults = useMemo(
    () =>
      draftCheckState?.targets === selectedSpecTargets &&
      isSameStatementContent(draftCheckState.content, draftContent)
        ? draftCheckState.results
        : undefined,
    [draftCheckState, draftContent, selectedSpecTargets]
  );
  const draftCheckRuns = useMemo(
    () => transformReleaseCheckResultsToPlanCheckRuns(draftCheckResults ?? []),
    [draftCheckResults]
  );
  // Check results name the databases a group matches, never the group.
  const dbGroupsByName = useAppStore((s) => s.dbGroupsByName);
  const specCheckRuns = useMemo(
    () =>
      selectedSpec
        ? planCheckRunListForSpec(
            page.planCheckRuns,
            selectedSpec,
            expandSpecTargets(selectedSpec, (target) =>
              isValidDatabaseGroupName(target)
                ? dbGroupsByName[target]?.matchedDatabases.map(
                    (database) => database.name
                  )
                : undefined
            )
          )
        : [],
    [dbGroupsByName, page.planCheckRuns, selectedSpec]
  );

  if (!selectedSpec) {
    return (
      <div className="rounded-sm border bg-background px-4 py-3 text-sm text-control-light">
        {t("common.no-data")}
      </div>
    );
  }

  const specHasRelease =
    selectedSpec.config.case === "changeDatabaseConfig" &&
    isValidReleaseName(selectedSpec.config.value.release);
  const currentTargets =
    selectedSpec.config.case === "changeDatabaseConfig"
      ? (selectedSpec.config.value.targets ?? [])
      : [];

  return (
    <div className="flex w-full flex-1 flex-col">
      <PlanDetailTabStrip
        trailing={
          canModifySpecs ? (
            <Tooltip
              content={
                pendingNewSpec
                  ? t("plan.add-spec-pending-draft")
                  : t("plan.add-spec")
              }
            >
              <Button
                aria-label={t("plan.add-spec")}
                className="text-control-light hover:text-control [touch-action:manipulation]"
                disabled={Boolean(pendingNewSpec)}
                onClick={() => setShowAddSpecSheet(true)}
                size="sm"
                appearance="secondary"
              >
                <Plus aria-hidden="true" className="size-4" />
              </Button>
            </Tooltip>
          ) : undefined
        }
      >
        {visibleSpecs.map((spec, index) => {
          const isSelected = selectedSpec.id === spec.id;
          const isPending = pendingNewSpec?.id === spec.id;
          const unresolvedCount = unresolvedThreadsBySpec.get(spec.id) ?? 0;
          const reference = derivePlanChangeReference({
            index,
            resources: changeReferenceResources,
            siblings: visibleSpecs,
            spec,
            t,
          });
          return (
            <PlanDetailTabItem
              accessibleLabel={reference.accessibleLabel}
              boundedWidth
              key={spec.id}
              action={
                canModifySpecs && visibleSpecs.length > 1 ? (
                  <DropdownMenu>
                    <DropdownMenuTrigger
                      ref={(element: HTMLButtonElement | null) => {
                        if (element)
                          deleteAnchors.current.set(spec.id, element);
                        else deleteAnchors.current.delete(spec.id);
                      }}
                      className="inline-flex size-6 shrink-0 cursor-pointer items-center justify-center rounded-xs text-control-light outline-hidden transition-colors hover:bg-control-bg hover:text-control focus-visible:ring-2 focus-visible:ring-accent"
                    >
                      <EllipsisVertical className="size-3.5" />
                    </DropdownMenuTrigger>
                    <DropdownMenuContent>
                      <DropdownMenuItem
                        className="text-error"
                        onClick={() => {
                          if (isPending || page.isCreating) {
                            // Drafts only live in local state; clear and
                            // fall back to the first real spec.
                            if (isPending) {
                              setPendingNewSpec(null);
                              setIsPendingSelected(false);
                            } else {
                              void commitSpecs(
                                page.plan.specs.filter(
                                  (item) => item.id !== spec.id
                                )
                              );
                            }
                            return;
                          }
                          setSpecPendingDelete(spec);
                          setDeleteLabel(reference.fullLabel);
                        }}
                      >
                        {t("common.delete")}
                      </DropdownMenuItem>
                    </DropdownMenuContent>
                  </DropdownMenu>
                ) : undefined
              }
              onSelect={() => selectSpec(spec.id)}
              selected={isSelected}
            >
              <PlanChangeReference
                ariaHidden
                className={isSelected ? undefined : "text-control-light"}
                density="tab"
                reference={reference}
              />
              {unresolvedCount > 0 && (
                <Badge
                  className="h-5 min-w-5 shrink-0 justify-center px-1.5 py-0 text-xs tabular-nums"
                  data-testid="spec-unresolved-threads"
                  title={t("plan.summary.n-unresolved-threads", {
                    count: unresolvedCount,
                  })}
                  variant="secondary"
                >
                  {unresolvedCount}
                </Badge>
              )}
            </PlanDetailTabItem>
          );
        })}
      </PlanDetailTabStrip>

      <div className="flex flex-1 flex-col overflow-y-auto px-4 py-4">
        {/* One key on the wrapper — not on each child — remounts the whole
            spec-detail group when the selected spec changes (resetting each
            section's internal state) without the sections colliding on a shared
            key={selectedSpec.id}, which logged a duplicate-key warning. */}
        <div
          key={`${page.pageKey}:${selectedSpec.id}`}
          className="flex flex-col gap-y-4"
        >
          <TargetsSection
            allowEdit={canModifySpecs}
            onEdit={() => setShowTargetSelectorSheet(true)}
            selectedSpec={selectedSpec}
          />
          <PlanDetailStatementSection
            planCheckRuns={page.isCreating ? draftCheckRuns : specCheckRuns}
            spec={selectedSpec}
            statementVersion={statementVersionBySpecId[selectedSpec.id] ?? 0}
          />
          {!specHasRelease &&
            page.isCreating &&
            selectedSpec.config.case === "changeDatabaseConfig" && (
              <PlanDetailDraftChecks
                checkedContent={
                  draftCheckResults ? draftCheckState?.content : undefined
                }
                checkResults={draftCheckResults}
                onCheckResultsChange={handleDraftCheckResultsChange}
                selectedSpec={selectedSpec}
              />
            )}
          {!specHasRelease && (
            <OptionsSection
              onStatementPersisted={() =>
                handleStatementPersisted(selectedSpec.id)
              }
              selectedSpec={selectedSpec}
            />
          )}
        </div>
      </div>

      {/* The checks are reviewers in the Review section under SQL Review V2,
          and beside the AI review on V1. */}
      {!page.isCreating && !specHasRelease && !checksInReview && (
        <PlanDetailAggregateChecks />
      )}

      <TargetSelectorSheet
        currentTargets={currentTargets}
        onConfirm={handleTargetsUpdate}
        onOpenChange={setShowTargetSelectorSheet}
        open={showTargetSelectorSheet}
        projectName={project.name}
      />

      <TargetSelectorSheet
        currentTargets={[]}
        onConfirm={handleSpecCreate}
        onOpenChange={setShowAddSpecSheet}
        open={showAddSpecSheet}
        projectName={project.name}
        title={t("plan.add-spec")}
      />

      <ConfirmationPopover
        failureTitle={t("common.failed")}
        anchor={
          specPendingDelete
            ? deleteAnchors.current.get(specPendingDelete.id)
            : null
        }
        open={specPendingDelete !== null}
        onOpenChange={(open) => {
          if (!open) setSpecPendingDelete(null);
        }}
        title={t("plan.spec.delete-title", { name: deleteLabel })}
        description={t("plan.spec.delete-description")}
        confirmLabel={t("common.delete")}
        onConfirm={handleDeleteSpec}
      />
    </div>
  );
}

function OptionsSection({
  onStatementPersisted,
  selectedSpec,
}: {
  onStatementPersisted: () => void;
  selectedSpec: Plan_Spec;
}) {
  const { t } = useTranslation();
  const page = usePlanDetailContext();
  const { patchState, refreshState } = page;
  const pageKeyRef = useRef(page.pageKey);
  pageKeyRef.current = page.pageKey;
  const currentUser = useCurrentUser();
  // subscribe to re-render on project cache change
  const projectsByName = useAppStore((s) => s.projectsByName);
  void projectsByName;
  const project = useProjectByName(`projects/${page.projectId}`);
  const databasesByName = useAppStore((s) => s.databasesByName);
  const sheetName = useMemo(
    () => sheetNameOfSpec(selectedSpec),
    [selectedSpec]
  );
  const [sheetStatement, setSheetStatementValue] = useState(
    () => seedSheetStatement(sheetName, getLocalSheetByName).statement
  );
  const [isSheetOversize, setIsSheetOversize] = useState(
    () => seedSheetStatement(sheetName, getLocalSheetByName).isTruncated
  );
  const [instanceRoles, setInstanceRoles] = useState<string[]>([]);

  // Draft (local) sheets are edited in place by the statement editor, so the
  // `sheetStatement` state is only a seed that goes stale after each keystroke.
  // Read the live content back for them so an option toggle rebases on the
  // user's latest SQL instead of overwriting it (BYT-9781); persisted (server)
  // sheets stay on the state seeded by the effect below.
  const isDraftSheet =
    sheetName !== "" && extractSheetUID(sheetName).startsWith("-");
  const readStatement = (): string =>
    isDraftSheet
      ? getSheetStatement(getLocalSheetByName(sheetName))
      : sheetStatement;
  const currentStatement = readStatement();

  const targets = useMemo(() => {
    if (selectedSpec.config?.case === "changeDatabaseConfig") {
      return selectedSpec.config.value.targets ?? [];
    }
    return [];
  }, [selectedSpec]);
  const databases = useMemo(
    () =>
      targets
        .flatMap((target) => {
          if (isValidDatabaseName(target)) {
            return [databasesByName[target] ?? unknownDatabase()];
          }
          if (isValidDatabaseGroupName(target)) {
            const dbGroup = useAppStore
              .getState()
              .getDBGroupByName(target, DatabaseGroupView.FULL);
            return (dbGroup.matchedDatabases ?? []).map(
              (database) => databasesByName[database.name] ?? unknownDatabase()
            );
          }
          return [];
        })
        .filter((database) => isValidDatabaseName(database.name)),
    [targets, databasesByName]
  );
  const firstDatabaseName = databases[0]?.name ?? "";
  const instanceName = firstDatabaseName
    ? extractDatabaseResourceName(firstDatabaseName).instance
    : "";

  const parsed = useMemo(
    () => parseStatement(currentStatement),
    [currentStatement]
  );
  const selectedRole = parsed.role ?? "";
  const selectedIsolation = parsed.isolationLevel ?? "";
  const transactionModeChecked = parsed.transactionMode !== "off";
  const ghostEnabled = parsed.ghostEnabled;
  const preBackupEnabled =
    selectedSpec.config?.case === "changeDatabaseConfig"
      ? Boolean(selectedSpec.config.value.enablePriorBackup)
      : false;
  const isSheetBasedDatabaseChange =
    selectedSpec.config?.case === "changeDatabaseConfig" &&
    !selectedSpec.config.value.release;

  const {
    isolationLevels,
    shouldShow,
    showGhost,
    showInstanceRole,
    showIsolationLevel,
    showPreBackup,
    showTransactionMode,
  } = useMemo(
    () =>
      getPlanOptionVisibility({
        databases,
        isChangeDatabaseConfig:
          selectedSpec.config?.case === "changeDatabaseConfig",
        isSheetBasedDatabaseChange,
      }),
    [databases, isSheetBasedDatabaseChange, selectedSpec.config?.case]
  );
  const isolationLevelLabels: Record<IsolationLevel, string> = {
    READ_UNCOMMITTED: t("plan.isolation-level.read-uncommitted"),
    READ_COMMITTED: t("plan.isolation-level.read-committed"),
    REPEATABLE_READ: t("plan.isolation-level.repeatable-read"),
    SERIALIZABLE: t("plan.isolation-level.serializable"),
  };
  const allowChange = useMemo(() => {
    if (page.readonly) return false;
    if (page.plan.hasRollout && !page.issue?.draft) return false;
    if (page.isCreating) return true;
    return (
      page.plan.creator === currentUser.name ||
      hasProjectPermissionV2(project, "bb.plans.update")
    );
  }, [
    currentUser.name,
    page.isCreating,
    page.plan.creator,
    page.issue?.draft,
    page.plan.hasRollout,
    page.readonly,
    project,
  ]);
  const instanceRoleOptions = useMemo(() => {
    const roles = !selectedRole
      ? instanceRoles
      : instanceRoles.includes(selectedRole)
        ? instanceRoles
        : [selectedRole, ...instanceRoles];
    return roles.map((role) => ({ label: role, value: role }));
  }, [instanceRoles, selectedRole]);
  const roleLabel = selectedRole || t("instance.select-database-user");
  const isolationLabel = selectedIsolation
    ? isolationLevelLabels[selectedIsolation]
    : t("plan.select-isolation-level");
  const oversizeTooltip = isSheetOversize
    ? t("issue.options-disabled-due-to-oversize")
    : undefined;

  useEffect(() => {
    if (targets.length === 0) {
      return;
    }
    void fetchTargets(targets);
  }, [targets]);

  useEffect(() => {
    if (!sheetName) {
      setSheetStatementValue("");
      setIsSheetOversize(false);
      return;
    }
    // Resolve in-memory sheets synchronously so switching specs shows the new
    // statement's options immediately instead of the previous spec's; only an
    // uncached remote sheet needs a fetch.
    const seed = seedSheetStatement(sheetName, getLocalSheetByName);
    if (!seed.isLoading) {
      setSheetStatementValue(seed.statement);
      setIsSheetOversize(seed.isTruncated);
      return;
    }
    let canceled = false;
    const load = async () => {
      const sheet = await useAppStore
        .getState()
        .getOrFetchSheetByName(sheetName);
      if (!sheet || canceled) return;
      const statement = getSheetStatement(sheet);
      setSheetStatementValue(statement);
      setIsSheetOversize(getStatementSize(statement) < sheet.contentSize);
    };
    void load();
    return () => {
      canceled = true;
    };
  }, [sheetName]);

  useEffect(() => {
    let canceled = false;
    if (!showInstanceRole || !instanceName) {
      setInstanceRoles((prev) => (prev.length === 0 ? prev : []));
      return;
    }
    const load = async () => {
      try {
        const response =
          await instanceRoleServiceClientConnect.listInstanceRoles(
            create(ListInstanceRolesRequestSchema, { parent: instanceName })
          );
        if (!canceled) {
          setInstanceRoles(response.roles.map((role) => role.roleName));
        }
      } catch {
        if (!canceled) setInstanceRoles([]);
      }
    };
    void load();
    return () => {
      canceled = true;
    };
  }, [instanceName, showInstanceRole]);

  const persistStatement = useCallback(
    async (nextStatement: string) => {
      const sheetName = sheetNameOfSpec(selectedSpec);
      if (!sheetName) return;

      if (page.isCreating) {
        const sheet = getLocalSheetByName(sheetName);
        setLocalSheetStatement(sheet, nextStatement);
        setSheetStatementState(nextStatement);
        onStatementPersisted();
        return;
      }

      const actionPageKey = page.pageKey;
      const updatedPlan = await updateSpecSheetWithStatement(
        page.plan,
        selectedSpec,
        nextStatement
      );
      if (pageKeyRef.current !== actionPageKey) return;
      if (updatedPlan) {
        patchState({ plan: updatedPlan });
      }
      setSheetStatementState(nextStatement);
      onStatementPersisted();
      await refreshState();
    },
    [
      onStatementPersisted,
      page.isCreating,
      page.pageKey,
      page.plan,
      patchState,
      refreshState,
      selectedSpec,
    ]
  );

  const setSheetStatementState = (statement: string) => {
    setSheetStatementValue(statement);
    setIsSheetOversize(false);
  };

  const updatePreBackup = async (enabled: boolean) => {
    if (selectedSpec.config.case !== "changeDatabaseConfig") return;
    const planPatch = clone(PlanSchema, page.plan);
    const spec = planPatch.specs.find((item) => item.id === selectedSpec.id);
    if (!spec || spec.config.case !== "changeDatabaseConfig") return;
    spec.config.value.enablePriorBackup = enabled;

    if (page.isCreating) {
      patchState({ plan: planPatch });
      return;
    }

    const actionPageKey = page.pageKey;
    const response = await planServiceClientConnect.updatePlan(
      create(UpdatePlanRequestSchema, {
        plan: planPatch,
        updateMask: { paths: ["specs"] },
      })
    );
    if (pageKeyRef.current !== actionPageKey) return;
    patchState({ plan: response });
  };

  const currentGhostConfig = getGhostConfigFromStatement(currentStatement);
  const ghostIssueDatabases = useMemo(() => {
    return databases.filter((db) => {
      const instance = getInstanceResource(db);
      return (
        !allowGhostForDatabase(instance.engine, instance.engineVersion) ||
        !db.backupAvailable
      );
    });
  }, [databases]);
  const preBackupIssueDatabases = useMemo(() => {
    return databases.filter((db) => {
      const instance = getInstanceResource(db);
      return (
        !BACKUP_AVAILABLE_ENGINES.includes(instance.engine) ||
        !db.backupAvailable
      );
    });
  }, [databases]);
  const ghostTooltip = !allowChange
    ? t("common.read-only")
    : isSheetOversize
      ? t("issue.options-disabled-due-to-oversize")
      : !ghostEnabled && ghostIssueDatabases.length > 0
        ? t("plan.ghost.requirements-not-met", {
            databases: ghostIssueDatabases
              .map((db) => extractDatabaseResourceName(db.name).databaseName)
              .join(", "),
          })
        : undefined;
  const preBackupTooltip = !allowChange
    ? t("common.read-only")
    : !preBackupEnabled && preBackupIssueDatabases.length > 0
      ? t("plan.pre-backup.requirements-not-met", {
          databases: preBackupIssueDatabases
            .map((db) => extractDatabaseResourceName(db.name).databaseName)
            .join(", "),
        })
      : undefined;

  return (
    <div className="flex flex-col gap-y-2">
      <h3 className="text-xs font-medium text-control uppercase">
        {t("plan.options.self")}
      </h3>
      {shouldShow ? (
        <div className="flex flex-wrap items-center gap-x-6 gap-y-2">
          <div
            className={cn(
              "flex min-h-8 min-w-0 max-w-full flex-wrap items-center gap-2",
              !showInstanceRole && "hidden"
            )}
          >
            <span className="inline-flex min-h-8 min-w-0 items-center wrap-anywhere text-sm text-control-placeholder">
              {t("common.role.self")}
            </span>
            <Tooltip
              content={
                (!allowChange ? t("common.read-only") : oversizeTooltip) ?? ""
              }
            >
              <div className="min-w-0 max-w-full">
                <Select
                  disabled={!allowChange || isSheetOversize}
                  onValueChange={(value) => {
                    void persistStatement(
                      updateRoleSetter(
                        readStatement(),
                        value && value !== EMPTY_SELECT_VALUE
                          ? value
                          : undefined
                      )
                    );
                  }}
                  value={selectedRole || EMPTY_SELECT_VALUE}
                >
                  <SelectTrigger
                    className="w-44 max-w-full"
                    size="sm"
                    title={roleLabel}
                  >
                    <SelectValue className="truncate">{roleLabel}</SelectValue>
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={EMPTY_SELECT_VALUE}>
                      {t("instance.default-role")}
                    </SelectItem>
                    {instanceRoleOptions.map((option) => (
                      <SelectItem key={option.value} value={option.value}>
                        {option.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            </Tooltip>
          </div>
          <div
            className={cn(
              "flex min-h-8 min-w-0 max-w-full flex-wrap items-center gap-2",
              !showTransactionMode && "hidden"
            )}
          >
            <span className="inline-flex min-h-8 min-w-0 items-center wrap-anywhere text-sm text-control-placeholder">
              {t("issue.transaction-mode.label")}
            </span>
            <Tooltip content={oversizeTooltip}>
              <div>
                <Switch
                  checked={transactionModeChecked}
                  disabled={!allowChange || isSheetOversize}
                  onCheckedChange={(checked) => {
                    void persistStatement(
                      updateTransactionMode(
                        readStatement(),
                        checked ? "on" : "off"
                      )
                    );
                  }}
                  size="sm"
                />
              </div>
            </Tooltip>
          </div>
          <div
            className={cn(
              "flex min-h-8 min-w-0 max-w-full flex-wrap items-center gap-2",
              !showIsolationLevel && "hidden"
            )}
          >
            <span className="inline-flex min-h-8 min-w-0 items-center wrap-anywhere text-sm text-control-placeholder">
              {t("plan.isolation-level.self")}
            </span>
            <Tooltip
              content={
                (!allowChange ? t("common.read-only") : oversizeTooltip) ?? ""
              }
            >
              <div className="min-w-0 max-w-full">
                <Select
                  disabled={!allowChange || isSheetOversize}
                  onValueChange={(value) => {
                    void persistStatement(
                      updateIsolationLevel(
                        readStatement(),
                        value === EMPTY_SELECT_VALUE
                          ? undefined
                          : (value as IsolationLevel) || undefined
                      )
                    );
                  }}
                  value={selectedIsolation || EMPTY_SELECT_VALUE}
                >
                  <SelectTrigger
                    className="w-44 max-w-full"
                    size="sm"
                    title={isolationLabel}
                  >
                    <SelectValue className="truncate">
                      {isolationLabel}
                    </SelectValue>
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={EMPTY_SELECT_VALUE}>
                      {t("plan.select-isolation-level")}
                    </SelectItem>
                    {isolationLevels.map((level) => (
                      <SelectItem key={level} value={level}>
                        {isolationLevelLabels[level]}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            </Tooltip>
          </div>
          <div
            className={cn(
              "flex min-h-8 min-w-0 max-w-full flex-wrap items-center gap-2",
              !showPreBackup && "hidden"
            )}
          >
            <span className="inline-flex min-h-8 min-w-0 items-center wrap-anywhere text-sm text-control-placeholder">
              {t("task.prior-backup")}
            </span>
            <Tooltip content={preBackupTooltip ?? ""}>
              <div>
                <Switch
                  checked={preBackupEnabled}
                  disabled={
                    !allowChange ||
                    (!preBackupEnabled && preBackupIssueDatabases.length > 0)
                  }
                  onCheckedChange={(checked) => {
                    void updatePreBackup(checked);
                  }}
                  size="sm"
                />
              </div>
            </Tooltip>
          </div>
          <div
            className={cn(
              "flex min-h-8 min-w-0 max-w-full flex-wrap items-center gap-2",
              !showGhost && "hidden"
            )}
          >
            <span className="inline-flex min-h-8 min-w-0 items-center wrap-anywhere text-sm text-control-placeholder">
              {t("task.online-migration.self")}
            </span>
            <Tooltip content={ghostTooltip ?? ""}>
              <div>
                <Switch
                  checked={ghostEnabled}
                  disabled={
                    !allowChange ||
                    isSheetOversize ||
                    (!ghostEnabled && ghostIssueDatabases.length > 0)
                  }
                  onCheckedChange={(checked) => {
                    void persistStatement(
                      updateGhostConfig(
                        readStatement(),
                        checked
                          ? (currentGhostConfig ?? getDefaultGhostConfig())
                          : undefined
                      )
                    );
                  }}
                  size="sm"
                />
              </div>
            </Tooltip>
            {ghostEnabled && (
              <GhostFlagsButton
                value={currentGhostConfig ?? {}}
                disabled={!allowChange || isSheetOversize}
                onChange={(next) =>
                  void persistStatement(
                    updateGhostConfig(readStatement(), next)
                  )
                }
              />
            )}
          </div>
        </div>
      ) : (
        <div className="text-sm text-control-light">
          {t("plan.options.no-options-available")}
        </div>
      )}
    </div>
  );
}

function TargetsSection({
  allowEdit,
  onEdit,
  selectedSpec,
}: {
  allowEdit: boolean;
  onEdit: () => void;
  selectedSpec: Plan_Spec;
}) {
  const { t } = useTranslation();
  const databasesByName = useAppStore((s) => s.databasesByName);
  const targets = useMemo(() => {
    if (selectedSpec.config?.case === "changeDatabaseConfig") {
      return selectedSpec.config.value.targets ?? [];
    }
    return [];
  }, [selectedSpec]);
  const missingTargets = hasChangeWithoutTargets([selectedSpec]);
  const [showAllTargetsDialog, setShowAllTargetsDialog] = useState(false);
  const [searchText, setSearchText] = useState("");
  const visibleTargets = useMemo(
    () => targets.slice(0, Math.min(DEFAULT_VISIBLE_TARGETS, targets.length)),
    [targets]
  );
  const visibleTargetsKey = useMemo(
    () => visibleTargets.join("\0"),
    [visibleTargets]
  );
  const visibleTargetsCached = useMemo(
    () => areTargetsCached(visibleTargets, databasesByName),
    [databasesByName, visibleTargets]
  );
  const [isLoadingTargets, setIsLoadingTargets] = useState(
    () => visibleTargets.length > 0 && !visibleTargetsCached
  );
  const [isLoadingAllTargets, setIsLoadingAllTargets] = useState(false);
  useOnKeyChange(visibleTargetsKey, () => {
    setIsLoadingTargets(visibleTargets.length > 0 && !visibleTargetsCached);
  });
  const nonEnvDatabaseNames = useMemo(() => {
    if (isLoadingTargets) return [];
    return targets
      .flatMap((target) => {
        if (!isValidDatabaseGroupName(target)) return [target];
        return (
          useAppStore
            .getState()
            .getDBGroupByName(target)
            .matchedDatabases?.map((database) => database.name) ?? []
        );
      })
      .filter(
        (name) =>
          !(databasesByName[name] ?? unknownDatabase()).effectiveEnvironment
      );
  }, [databasesByName, isLoadingTargets, targets]);
  const filteredTargets = useMemo(
    () =>
      filterPlanTargets({
        getDatabaseDisplayName: (target) => {
          if (!isValidDatabaseName(target)) return target;
          const database = databasesByName[target] ?? unknownDatabase();
          return extractDatabaseResourceName(database.name).databaseName;
        },
        query: searchText,
        targets,
      }),
    [databasesByName, searchText, targets]
  );
  const nonEnvWarning =
    nonEnvDatabaseNames.length === 1
      ? t("plan.targets.non-env-warning.one", {
          count: nonEnvDatabaseNames.length,
        })
      : t("plan.targets.non-env-warning.other", {
          count: nonEnvDatabaseNames.length,
        });

  useEffect(() => {
    let canceled = false;
    const load = async () => {
      if (visibleTargets.length === 0 || visibleTargetsCached) {
        setIsLoadingTargets(false);
        return;
      }
      setIsLoadingTargets(true);
      try {
        await fetchTargets(visibleTargets);
      } finally {
        if (!canceled) setIsLoadingTargets(false);
      }
    };
    void load();
    return () => {
      canceled = true;
    };
  }, [visibleTargets, visibleTargetsCached]);

  useEffect(() => {
    if (!showAllTargetsDialog) return;
    let canceled = false;
    setSearchText("");
    const load = async () => {
      setIsLoadingAllTargets(true);
      try {
        await fetchTargets(targets);
      } finally {
        if (!canceled) setIsLoadingAllTargets(false);
      }
    };
    void load();
    return () => {
      canceled = true;
    };
  }, [showAllTargetsDialog, targets]);

  return (
    <>
      <div className="flex flex-col gap-y-1">
        <div className="flex items-center gap-1">
          <PlanDetailFieldLabel
            label={t("plan.targets.title")}
            missing={missingTargets}
          />
          {targets.length > 1 && (
            <span className="textlabel text-control-light">
              ({targets.length})
            </span>
          )}
          {allowEdit && targets.length > 0 && (
            <Tooltip content={t("common.edit")}>
              <Button
                aria-label={t("common.edit")}
                className="text-control-light hover:text-control"
                onClick={onEdit}
                size="xs"
                appearance="secondary"
              >
                <Pencil className="size-3.5" />
              </Button>
            </Tooltip>
          )}
        </div>
        {!isLoadingTargets && nonEnvDatabaseNames.length > 0 && (
          <Alert
            variant="warning"
            description={
              <>
                <div>{nonEnvWarning}</div>
                <div className="mt-1 flex flex-col gap-1 text-sm">
                  {nonEnvDatabaseNames.map((name) => (
                    <div key={name} className="flex items-center gap-2">
                      <span className="h-1 w-1 shrink-0 rounded-full bg-current" />
                      <PlanTargetDisplay target={name} />
                    </div>
                  ))}
                </div>
              </>
            }
          />
        )}
        {isLoadingTargets ? (
          <div
            className="flex items-center justify-center py-2"
            data-testid="targets-loading"
          >
            <div className="h-5 w-5 animate-spin rounded-full border-2 border-control-border border-t-accent" />
          </div>
        ) : targets.length > 0 ? (
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            {visibleTargets.map((target) =>
              isValidDatabaseName(target) ? (
                <div
                  key={target}
                  className="inline-flex max-w-full min-w-0 cursor-default items-center gap-x-1 rounded-sm border px-2 py-1"
                >
                  <PlanTargetDisplay showEnvironment target={target} />
                </div>
              ) : isValidDatabaseGroupName(target) ? (
                <div
                  key={target}
                  className="min-w-0 max-w-full rounded-sm border px-2 py-1"
                >
                  <DatabaseGroupTarget className="py-1" target={target} />
                </div>
              ) : (
                <div
                  key={target}
                  className="inline-flex max-w-full min-w-0 cursor-default items-center gap-x-1 rounded-sm border px-2 py-1"
                >
                  <span className="truncate text-sm text-control-placeholder">
                    {target}
                  </span>
                </div>
              )
            )}
            {targets.length > DEFAULT_VISIBLE_TARGETS && (
              <Button
                onClick={() => setShowAllTargetsDialog(true)}
                size="sm"
                type="button"
                appearance="secondary"
              >
                {t("plan.targets.view-all", { count: targets.length })}
              </Button>
            )}
          </div>
        ) : allowEdit ? (
          <div>
            <Button
              appearance="outline"
              onClick={onEdit}
              size="sm"
              type="button"
            >
              {t("plan.select-targets")}
            </Button>
          </div>
        ) : (
          <div className="py-1 text-sm text-control-light">
            {t("plan.targets.no-targets-selected")}
          </div>
        )}
      </div>

      <Sheet open={showAllTargetsDialog} onOpenChange={setShowAllTargetsDialog}>
        <SheetContent width="wide">
          <SheetHeader>
            <SheetTitle>
              {t("plan.targets.title")} ({targets.length})
            </SheetTitle>
          </SheetHeader>
          <SheetBody className="gap-y-4 overflow-hidden px-4 pb-4">
            <SearchInput
              placeholder={t("common.search")}
              value={searchText}
              wrapperClassName="flex-none"
              onChange={(event) => setSearchText(event.target.value)}
            />
            <div className="min-h-0 flex-1 overflow-y-auto">
              {isLoadingAllTargets ? (
                <div className="flex h-full items-center justify-center">
                  <div className="h-5 w-5 animate-spin rounded-full border-2 border-control-border border-t-accent" />
                </div>
              ) : filteredTargets.length > 0 ? (
                <div className="flex flex-col gap-2">
                  {filteredTargets.map((target) => (
                    <div
                      key={target}
                      className="w-full rounded-sm border px-2 py-1.5"
                    >
                      {isValidDatabaseName(target) ? (
                        <PlanTargetDisplay showEnvironment target={target} />
                      ) : isValidDatabaseGroupName(target) ? (
                        <DatabaseGroupTarget target={target} />
                      ) : (
                        <span className="block truncate text-sm">{target}</span>
                      )}
                    </div>
                  ))}
                </div>
              ) : (
                <div className="flex h-full items-center justify-center text-control-light">
                  {t("common.no-data")}
                </div>
              )}
            </div>
          </SheetBody>
        </SheetContent>
      </Sheet>
    </>
  );
}

function TargetSelectorSheet({
  currentTargets,
  onConfirm,
  onOpenChange,
  open,
  projectName,
  title,
}: {
  currentTargets: string[];
  onConfirm: (targets: string[]) => void | Promise<void>;
  onOpenChange: (open: boolean) => void;
  open: boolean;
  projectName: string;
  title?: string;
}) {
  const { t } = useTranslation();
  const [changeSource, setChangeSource] = useState<"DATABASE" | "GROUP">(
    "DATABASE"
  );
  const [selectedDatabaseNames, setSelectedDatabaseNames] = useState<
    Set<string>
  >(new Set());
  const [selectedDatabaseGroup, setSelectedDatabaseGroup] = useState<
    string | undefined
  >();
  const currentTargetsKey = currentTargets.join("\0");

  useEffect(() => {
    if (!open) {
      return;
    }
    const targets = currentTargetsKey ? currentTargetsKey.split("\0") : [];
    const firstTarget = targets[0];
    if (firstTarget && isValidDatabaseGroupName(firstTarget)) {
      setChangeSource("GROUP");
      setSelectedDatabaseGroup(firstTarget);
      setSelectedDatabaseNames(new Set());
      return;
    }
    setChangeSource("DATABASE");
    setSelectedDatabaseNames(new Set(targets));
    setSelectedDatabaseGroup(undefined);
  }, [currentTargetsKey, open]);

  const canSubmit =
    changeSource === "DATABASE"
      ? selectedDatabaseNames.size > 0
      : Boolean(selectedDatabaseGroup);

  return (
    <Sheet onOpenChange={onOpenChange} open={open}>
      <SheetContent width="workspace">
        <SheetHeader>
          <SheetTitle>{title ?? t("plan.select-targets")}</SheetTitle>
        </SheetHeader>
        <SheetBody>
          <DatabaseAndGroupSelector
            changeSource={changeSource}
            onChangeSourceChange={setChangeSource}
            onSelectedDatabaseGroupChange={setSelectedDatabaseGroup}
            onSelectedDatabaseNamesChange={setSelectedDatabaseNames}
            projectName={projectName}
            selectedDatabaseGroup={selectedDatabaseGroup}
            selectedDatabaseNames={selectedDatabaseNames}
          />
        </SheetBody>
        <SheetFooter>
          <Button onClick={() => onOpenChange(false)} appearance="secondary">
            {t("common.cancel")}
          </Button>
          <Button
            disabled={!canSubmit}
            onClick={() =>
              void onConfirm(
                changeSource === "DATABASE"
                  ? [...selectedDatabaseNames]
                  : selectedDatabaseGroup
                    ? [selectedDatabaseGroup]
                    : []
              )
            }
          >
            {t("common.confirm")}
          </Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  );
}

function DatabaseAndGroupSelector({
  projectName,
  changeSource,
  onChangeSourceChange,
  selectedDatabaseNames,
  onSelectedDatabaseNamesChange,
  selectedDatabaseGroup,
  onSelectedDatabaseGroupChange,
}: {
  projectName: string;
  changeSource: "DATABASE" | "GROUP";
  onChangeSourceChange: (source: "DATABASE" | "GROUP") => void;
  selectedDatabaseNames: Set<string>;
  onSelectedDatabaseNamesChange: (names: Set<string>) => void;
  selectedDatabaseGroup: string | undefined;
  onSelectedDatabaseGroupChange: (name: string | undefined) => void;
}) {
  const { t } = useTranslation();

  return (
    <div className="flex flex-col gap-y-3">
      <div className="flex border-b border-control-border">
        <Button
          appearance="secondary"
          size="md"
          type="button"
          className={cn(
            "border-b-2 -mb-px px-4 py-2 text-sm font-medium transition-colors",
            changeSource === "DATABASE"
              ? "border-accent text-accent"
              : "border-transparent text-control-light hover:text-control"
          )}
          onClick={() => onChangeSourceChange("DATABASE")}
        >
          <span className="inline-flex items-center gap-x-1.5">
            <DatabaseIcon className="size-4" />
            {t("common.databases")}
          </span>
        </Button>
        <Button
          appearance="secondary"
          size="md"
          type="button"
          className={cn(
            "border-b-2 -mb-px px-4 py-2 text-sm font-medium transition-colors",
            changeSource === "GROUP"
              ? "border-accent text-accent"
              : "border-transparent text-control-light hover:text-control"
          )}
          onClick={() => onChangeSourceChange("GROUP")}
        >
          <span className="inline-flex items-center gap-x-1.5">
            <FolderTree className="size-4" />
            {t("common.database-group")}
          </span>
        </Button>
      </div>

      {changeSource === "DATABASE" ? (
        <DatabaseSelector
          onSelectedNamesChange={onSelectedDatabaseNamesChange}
          projectName={projectName}
          selectedNames={selectedDatabaseNames}
        />
      ) : (
        <DatabaseGroupSelector
          onSelectedGroupChange={onSelectedDatabaseGroupChange}
          projectName={projectName}
          selectedGroup={selectedDatabaseGroup}
        />
      )}
    </div>
  );
}

function DatabaseSelector({
  projectName,
  selectedNames,
  onSelectedNamesChange,
}: {
  projectName: string;
  selectedNames: Set<string>;
  onSelectedNamesChange: (names: Set<string>) => void;
}) {
  const { t } = useTranslation();
  const [databases, setDatabases] = useState<Database[]>([]);
  const [loading, setLoading] = useState(true);
  const [hasMore, setHasMore] = useState(false);
  const [isFetchingMore, setIsFetchingMore] = useState(false);
  const [query, setQuery] = useState("");
  const [pageSize] = useSessionPageSize("bb.plan-detail-db-selector");
  const nextPageTokenRef = useRef("");
  const fetchIdRef = useRef(0);

  const doFetch = useCallback(
    async (isRefresh: boolean) => {
      const currentFetchId = ++fetchIdRef.current;
      if (isRefresh) {
        setLoading(true);
      } else {
        setIsFetchingMore(true);
      }
      try {
        const token = isRefresh ? "" : nextPageTokenRef.current;
        const result = await useAppStore.getState().fetchDatabases({
          parent: projectName,
          pageSize,
          pageToken: token || undefined,
          filter: { query },
        });
        if (currentFetchId !== fetchIdRef.current) return;
        setDatabases((prev) =>
          isRefresh ? result.databases : [...prev, ...result.databases]
        );
        nextPageTokenRef.current = result.nextPageToken;
        setHasMore(Boolean(result.nextPageToken));
      } finally {
        if (currentFetchId === fetchIdRef.current) {
          setLoading(false);
          setIsFetchingMore(false);
        }
      }
    },
    [pageSize, projectName, query]
  );

  useEffect(() => {
    void doFetch(true);
  }, [doFetch]);

  const toggleDatabase = (name: string) => {
    const next = new Set(selectedNames);
    if (next.has(name)) next.delete(name);
    else next.add(name);
    onSelectedNamesChange(next);
  };

  const allSelected =
    databases.length > 0 && databases.every((db) => selectedNames.has(db.name));
  const someSelected =
    databases.some((db) => selectedNames.has(db.name)) && !allSelected;

  return (
    <div className="flex flex-col gap-y-2">
      <SearchInput
        placeholder={t("database.filter-database")}
        value={query}
        onChange={(event) => setQuery(event.target.value)}
      />

      {loading ? (
        <div className="flex justify-center py-8 text-control-light">
          <Loader2 className="size-5 animate-spin" />
        </div>
      ) : databases.length === 0 ? (
        <div className="flex justify-center py-8 text-control-light">
          {t("common.no-data")}
        </div>
      ) : (
        <>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="w-10">
                  <Checkbox
                    checked={someSelected ? "indeterminate" : allSelected}
                    onCheckedChange={() =>
                      onSelectedNamesChange(
                        allSelected
                          ? new Set()
                          : new Set(databases.map((db) => db.name))
                      )
                    }
                  />
                </TableHead>
                <TableHead>{t("common.database")}</TableHead>
                <TableHead>{t("common.instance")}</TableHead>
                <TableHead>{t("common.environment")}</TableHead>
                <TableHead className="whitespace-nowrap">
                  {t("common.status")}
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody striped={false}>
              {databases.map((db) => {
                const { databaseName } = extractDatabaseResourceName(db.name);
                const inst = getInstanceResource(db);
                const env = getDatabaseEnvironment(db);
                const isSelected = selectedNames.has(db.name);
                return (
                  <TableRow
                    key={db.name}
                    className={cn(
                      "cursor-pointer",
                      isSelected && "bg-accent/5"
                    )}
                    onClick={() => toggleDatabase(db.name)}
                  >
                    <TableCell className="py-2">
                      <Checkbox checked={isSelected} />
                    </TableCell>
                    <TableCell className="py-2">
                      <div className="flex items-center gap-x-1.5">
                        {inst && (
                          <EngineIcon engine={inst.engine} className="size-4" />
                        )}
                        <span>{databaseName}</span>
                      </div>
                    </TableCell>
                    <TableCell className="py-2">{inst?.title}</TableCell>
                    <TableCell className="py-2">
                      {env && <EnvironmentLabel environmentName={env.name} />}
                    </TableCell>
                    <TableCell className="py-2">
                      {db.syncStatus === SyncStatus.FAILED ? (
                        <XCircle className="size-4 text-error" />
                      ) : (
                        <CheckCircle className="size-4 text-success" />
                      )}
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
          {hasMore && (
            <div className="flex justify-center">
              <Button
                appearance="secondary"
                size="sm"
                disabled={isFetchingMore}
                onClick={() => void doFetch(false)}
              >
                {isFetchingMore ? t("common.loading") : t("common.load-more")}
              </Button>
            </div>
          )}
        </>
      )}
    </div>
  );
}

function DatabaseGroupSelector({
  projectName,
  selectedGroup,
  onSelectedGroupChange,
}: {
  projectName: string;
  selectedGroup: string | undefined;
  onSelectedGroupChange: (name: string | undefined) => void;
}) {
  const { t } = useTranslation();
  const [groups, setGroups] = useState<DatabaseGroup[]>([]);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    setLoading(true);
    useAppStore
      .getState()
      .fetchDBGroupListByProjectName(projectName, DatabaseGroupView.BASIC)
      .then((result) => setGroups(result))
      .finally(() => setLoading(false));
  }, [projectName]);

  if (loading) {
    return (
      <div className="flex justify-center py-8 text-control-light">
        <Loader2 className="size-5 animate-spin" />
      </div>
    );
  }

  if (groups.length === 0) {
    return (
      <div className="flex justify-center py-8 text-control-light">
        {t("common.no-data")}
      </div>
    );
  }

  return (
    <RadioGroup
      value={selectedGroup ?? ""}
      onValueChange={(value) => onSelectedGroupChange(String(value))}
      className="block"
    >
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead className="w-10" />
            <TableHead>{t("common.database-group")}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody striped={false}>
          {groups.map((group) => {
            const isSelected = selectedGroup === group.name;
            return (
              <TableRow
                key={group.name}
                className={cn("cursor-pointer", isSelected && "bg-accent/5")}
                onClick={() =>
                  onSelectedGroupChange(isSelected ? undefined : group.name)
                }
              >
                <TableCell className="py-2">
                  <RadioGroupItem value={group.name} aria-label={group.title} />
                </TableCell>
                <TableCell className="py-2">
                  <div className="flex items-center gap-x-1.5">
                    <FolderTree className="size-4 shrink-0 text-control-light" />
                    <span>{group.title}</span>
                  </div>
                </TableCell>
              </TableRow>
            );
          })}
        </TableBody>
      </Table>
    </RadioGroup>
  );
}

export function DatabaseGroupTarget({
  className,
  target,
}: {
  className?: string;
  target: string;
}) {
  const { t } = useTranslation();
  const [searchText, setSearchText] = useState("");
  // Subscribe to the cached FULL entry directly (stable ref); deriving the
  // unknown fallback inside the selector would loop on a fresh object each call.
  const cachedGroup = useAppStore((s) =>
    s.dbGroupViewByName[target] === DatabaseGroupView.FULL
      ? s.dbGroupsByName[target]
      : undefined
  );
  const dbGroup = useMemo(
    () => cachedGroup ?? unknownDatabaseGroup(),
    [cachedGroup]
  );
  const matchedDatabases = dbGroup.matchedDatabases ?? [];
  const { extraDatabases, inlineDatabases } = splitInlineDatabases(
    matchedDatabases,
    DATABASE_GROUP_VISIBLE_DATABASES
  );
  const groupName = extractDatabaseGroupName(target);
  const filteredExtraDatabases = useMemo(() => {
    const normalized = searchText.trim().toLowerCase();
    if (!normalized) {
      return extraDatabases;
    }
    return extraDatabases.filter((database) => {
      const databaseName = extractDatabaseResourceName(
        database.name
      ).databaseName.toLowerCase();
      return (
        databaseName.includes(normalized) ||
        database.name.toLowerCase().includes(normalized)
      );
    });
  }, [extraDatabases, searchText]);

  useEffect(() => {
    const load = async () => {
      const group = await useAppStore
        .getState()
        .getOrFetchDBGroupByName(target, {
          view: DatabaseGroupView.FULL,
          silent: true,
        });
      const databaseNames =
        group.matchedDatabases?.map((database) => database.name) ?? [];
      if (databaseNames.length > 0) {
        await useAppStore.getState().batchGetOrFetchDatabases(databaseNames);
      }
    };
    void load();
  }, [target]);

  const route = {
    name: PROJECT_V1_ROUTE_DATABASE_GROUP_DETAIL,
    params: getDatabaseGroupRouteParams({
      databaseGroupName: getProjectNameAndDatabaseGroupName(target)[1],
      projectName: getProjectNameAndDatabaseGroupName(target)[0],
    }),
  };
  const showExternalLink = isValidDatabaseGroupName(dbGroup.name);

  return (
    <div className={cn("flex w-full flex-col gap-2", className)}>
      <div className="flex items-center gap-x-2">
        <FolderTree className="h-5 w-5 shrink-0 text-control" />
        <Badge className="px-2 py-0 text-xs font-medium" variant="default">
          {t("common.database-group")}
        </Badge>
        <span className="min-w-0 truncate text-sm text-control">
          {groupName}
        </span>
        {showExternalLink && (
          <RouterLink
            to={route}
            className="flex items-center opacity-60 hover:opacity-100"
            rel="noreferrer"
            target="_blank"
          >
            <ExternalLink className="h-4 w-4" />
          </RouterLink>
        )}
      </div>
      {matchedDatabases.length > 0 && (
        <div className="flex min-w-0 flex-wrap items-center gap-2 pl-7">
          {inlineDatabases.map((database) => (
            <div
              key={database.name}
              className="inline-flex max-w-full min-w-0 cursor-default items-center gap-x-1 rounded-sm border bg-control-bg/50 px-2 py-1 transition-all"
            >
              <PlanTargetDisplay showEnvironment target={database.name} />
            </div>
          ))}
          {extraDatabases.length > 0 && (
            <Popover>
              <PopoverTrigger
                render={
                  <Button
                    className="text-accent hover:bg-accent/10 hover:text-main"
                    size="xs"
                    type="button"
                    appearance="secondary"
                  />
                }
              >
                {t("common.n-more", { n: extraDatabases.length })}
              </PopoverTrigger>
              <PopoverContent
                align="start"
                className="w-[min(520px,calc(100vw-2rem))] p-0"
                side="bottom"
              >
                <div className="border-b border-control-border px-3 py-2">
                  <div className="text-sm font-medium text-control">
                    {t("common.databases")} ({extraDatabases.length})
                  </div>
                </div>
                {extraDatabases.length > 20 && (
                  <div className="border-b border-control-border px-3 py-2">
                    <SearchInput
                      placeholder={t("common.search")}
                      value={searchText}
                      onChange={(event) => setSearchText(event.target.value)}
                    />
                  </div>
                )}
                <div className="max-h-80 overflow-y-auto p-2">
                  {filteredExtraDatabases.length > 0 ? (
                    <div className="flex flex-col gap-1">
                      {filteredExtraDatabases.map((database) => (
                        <div
                          key={database.name}
                          className="min-w-0 rounded-xs px-2 py-1.5 hover:bg-control-bg"
                        >
                          <PlanTargetDisplay
                            showEnvironment
                            target={database.name}
                          />
                        </div>
                      ))}
                    </div>
                  ) : (
                    <div className="px-2 py-4 text-center text-sm text-control-light">
                      {t("common.no-data")}
                    </div>
                  )}
                </div>
              </PopoverContent>
            </Popover>
          )}
        </div>
      )}
    </div>
  );
}

function parseStatement(statement: string): {
  transactionMode?: "on" | "off";
  isolationLevel?: IsolationLevel;
  ghostEnabled: boolean;
  role?: string;
} {
  const transactionMode = statement
    .match(/^\s*--\s*txn-mode\s*=\s*(on|off)\s*$/im)?.[1]
    ?.toLowerCase() as "on" | "off" | undefined;
  const isolationLevel = statement
    .match(
      /^\s*--\s*txn-isolation\s*=\s*(READ\s+UNCOMMITTED|READ\s+COMMITTED|REPEATABLE\s+READ|SERIALIZABLE)\s*$/im
    )?.[1]
    ?.toUpperCase()
    .replace(/\s+/g, "_") as IsolationLevel | undefined;
  const ghostEnabled =
    /^\s*--\s*gh-ost\s*=\s*(\{[^}]*\})\s*(?:\/\*.*\*\/)?\s*$/im.test(statement);
  const role = statement.match(
    /\/\*\s*=== Bytebase Role Setter\. DO NOT EDIT\. === \*\/\s*SET ROLE ([a-zA-Z_][a-zA-Z0-9_]{0,62});/
  )?.[1];
  return {
    ghostEnabled,
    isolationLevel,
    role,
    transactionMode,
  };
}

// A target that fails to load is still listed by its name, and must not keep
// the others from loading.
async function fetchTargets(targets: string[]) {
  const groups = await Promise.all(
    targets.filter(isValidDatabaseGroupName).map((target) =>
      useAppStore
        .getState()
        .getOrFetchDBGroupByName(target, {
          silent: true,
          view: DatabaseGroupView.FULL,
        })
        .catch(() => undefined)
    )
  );
  const databaseNames = [
    ...targets.filter(isValidDatabaseName),
    ...groups.flatMap((group) =>
      (group?.matchedDatabases ?? []).map((database) => database.name)
    ),
  ];
  if (databaseNames.length > 0) {
    await useAppStore
      .getState()
      .batchGetOrFetchDatabases(databaseNames, true)
      .catch(() => undefined);
  }
}

function areTargetsCached(
  targets: string[],
  databasesByName: Record<string, Database>
): boolean {
  const store = useAppStore.getState();
  return targets.every((target) => {
    if (isValidDatabaseName(target)) {
      return isValidDatabaseName(databasesByName[target]?.name ?? "");
    }
    if (!isValidDatabaseGroupName(target)) {
      return true;
    }
    const group = store.getDBGroupByName(target, DatabaseGroupView.FULL);
    return (
      isValidDatabaseGroupName(group.name) &&
      (group.matchedDatabases ?? []).every((database) =>
        isValidDatabaseName(databasesByName[database.name]?.name ?? "")
      )
    );
  });
}
