import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { cloneDeep, isEqual } from "lodash-es";
import { ChevronDown, ShieldCheck, TriangleAlert, X } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { router, useCurrentRoute } from "@/app/router";
import {
  PROJECT_V1_ROUTE_DASHBOARD,
  WORKSPACE_ROUTE_CUSTOM_APPROVAL,
  WORKSPACE_ROUTE_SQL_REVIEW_CREATE,
  WORKSPACE_ROUTE_SQL_REVIEW_DETAIL,
} from "@/app/router/handles";
import { FeatureBadge } from "@/components/FeatureBadge";
import {
  LabelListEditor,
  type LabelListEditorHandle,
} from "@/components/LabelListEditor";
import { PermissionGuard } from "@/components/PermissionGuard";
import { ResourceIdField } from "@/components/ResourceIdField";
import { RouterLink } from "@/components/RouterLink";
import {
  SettingsSaveFooter,
  useSettingsValidation,
} from "@/components/SettingsSaveFooter";
import { Alert } from "@/components/ui/alert";
import {
  AlertDialog,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { ColorSwatchInput } from "@/components/ui/color-input";
import { ConfirmationPopover } from "@/components/ui/confirmation-popover";
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import {
  FormControlRow,
  FormError,
  FormField,
  FormFieldGroup,
  FormSection,
} from "@/components/ui/form";
import { IconButton } from "@/components/ui/icon-button";
import { Input } from "@/components/ui/input";
import { NumberInput } from "@/components/ui/number-input";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import { Switch } from "@/components/ui/switch";
import { SwitchField, SwitchList } from "@/components/ui/switch-field";
import { useProjectByName } from "@/hooks/useProjectByName";
import { useUnsavedChangesGuard } from "@/hooks/useUnsavedChangesGuard";
import { cn } from "@/lib/utils";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import { projectNamePrefix } from "@/stores/modules/v1/common";
import { useSQLReviewStore } from "@/stores/sqlReview";
import { useWorkspaceApprovalSettingStore } from "@/stores/workspaceApprovalSetting";
import type { Permission, SQLReviewPolicy } from "@/types";
import { isDefaultProject } from "@/types";
import { State } from "@/types/proto-es/v1/common_pb";
import {
  PolicyResourceType,
  PolicyType,
  QueryDataPolicySchema,
} from "@/types/proto-es/v1/org_policy_service_pb";
import type { Label } from "@/types/proto-es/v1/project_service_pb";
import {
  LabelSchema,
  Project_ExecutionRetryPolicySchema,
  Project_ExportSettingSchema,
} from "@/types/proto-es/v1/project_service_pb";
import { WorkspaceApprovalSetting_Rule_Source } from "@/types/proto-es/v1/setting_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import {
  colorToHex,
  convertKVListToLabels,
  convertLabelsToKVList,
  extractProjectResourceName,
  hasProjectPermissionV2,
  hasWorkspacePermissionV2,
  hexToColor,
  sqlReviewPolicySlug,
} from "@/utils";
import { getErrorDetail } from "@/utils/connect";
import { sqlReviewV2Enabled } from "@/utils/featureGates";
import {
  isUnconfirmed,
  saveAndVerify,
  saveQueryPolicy,
} from "@/utils/settingsSave";
import { ProjectExportDestinationField } from "./ProjectExportDestinationField";

const DEFAULT_ISSUE_LABEL_COLOR = "#1c49be";

// ---------------------------------------------------------------------------
// ApprovalFlowIndicator
// ---------------------------------------------------------------------------
function ApprovalFlowIndicator({
  source,
}: {
  source: WorkspaceApprovalSetting_Rule_Source;
}) {
  const { t } = useTranslation();
  const [ready, setReady] = useState(false);

  useEffect(() => {
    if (!hasWorkspacePermissionV2("bb.settings.get")) return;
    useWorkspaceApprovalSettingStore.getState().fetchConfig().then(setReady);
  }, []);

  const status = useMemo((): "source" | "fallback" | "none" => {
    if (!ready) return "none";
    const store = useWorkspaceApprovalSettingStore.getState();
    if (store.getRulesBySource(source).length > 0) return "source";
    if (
      store.getRulesBySource(
        WorkspaceApprovalSetting_Rule_Source.SOURCE_UNSPECIFIED
      ).length > 0
    )
      return "fallback";
    return "none";
  }, [ready, source]);

  if (!ready) return null;

  const configured = status !== "none";
  const statusText =
    status === "source"
      ? t("project.settings.issue-related.approval-flow-configured")
      : status === "fallback"
        ? t("project.settings.issue-related.approval-flow-fallback")
        : t("project.settings.issue-related.approval-flow-not-configured");

  const subject =
    source === WorkspaceApprovalSetting_Rule_Source.REQUEST_ROLE
      ? t("project.settings.issue-related.allow-request-role.self")
      : t("project.settings.issue-related.allow-access-grants.self");
  const name = `${subject}: ${statusText}`;

  return (
    <Popover>
      <PopoverTrigger
        render={
          <Button
            type="button"
            appearance="secondary"
            size="xs"
            aria-label={name}
            className="group shrink-0 data-[popup-open]:bg-control-bg-hover"
          />
        }
      >
        {configured ? (
          <ShieldCheck aria-hidden="true" className="size-3.5 text-success" />
        ) : (
          <TriangleAlert aria-hidden="true" className="size-3.5 text-warning" />
        )}
        <ChevronDown
          aria-hidden="true"
          className="size-3.5 group-data-[popup-open]:rotate-180"
        />
      </PopoverTrigger>
      <PopoverContent
        side="top"
        align="center"
        aria-label={name}
        className="flex max-w-72 flex-col items-start gap-1.5 wrap-anywhere"
      >
        <span>{statusText}</span>
        <RouterLink
          to={{ name: WORKSPACE_ROUTE_CUSTOM_APPROVAL }}
          className="text-accent underline underline-offset-2 hover:text-main focus-visible:ring-2 focus-visible:ring-indicator"
        >
          {t("project.settings.issue-related.view-approval-flow")}
        </RouterLink>
      </PopoverContent>
    </Popover>
  );
}

// ---------------------------------------------------------------------------
// Main Page
// ---------------------------------------------------------------------------
export function ProjectSettingsPage() {
  const { t } = useTranslation();
  const projectsByName = useAppStore((s) => s.projectsByName);
  const reviewStore = useSQLReviewStore();

  const projectId = useCurrentRoute().params.projectId as string;
  const projectName = `${projectNamePrefix}${projectId}`;
  // subscribe to re-render on project cache change
  void projectsByName;
  const project = useProjectByName(projectName);
  const isDefault = isDefaultProject(projectName);
  // The v1 review policy settings go away with SQL Review V2.
  const sqlReviewV2 = sqlReviewV2Enabled();

  const hasPermission = useCallback(
    (permission: Permission) =>
      project ? hasProjectPermissionV2(project, permission) : false,
    [project]
  );

  const active = project?.state === State.ACTIVE;
  const canUpdateProject = active && hasPermission("bb.projects.update");
  const canGetPolicies = hasPermission("bb.policies.get");
  const queryPolicy = useAppStore((s) =>
    s.getPolicyByParentAndType({
      parentPath: projectName,
      policyType: PolicyType.DATA_QUERY,
    })
  );
  // A not-found policy has an empty cache entry. An absent entry is still loading or failed to load.
  const canSaveRows =
    active &&
    canGetPolicies &&
    !!queryPolicy &&
    hasPermission(
      queryPolicy.policy?.case === "queryDataPolicy"
        ? "bb.policies.update"
        : "bb.policies.create"
    );
  const canEnforceReview =
    active && hasWorkspacePermissionV2("bb.reviewConfigs.update");
  const canRename = canUpdateProject && !isDefault;

  // -----------------------------------------------------------------------
  // General state
  // -----------------------------------------------------------------------
  const [nameTouched, setNameTouched] = useState(false);
  const [feedback, setFeedback] = useState<{
    saved: string[];
    message: string;
    uncertain: boolean;
  }>();
  const [title, setTitle] = useState(project?.title ?? "");
  const { formRef, focusFirstError } = useSettingsValidation();
  const labelsRef = useRef<LabelListEditorHandle>(null);
  const invalidName = canRename && !title.trim();
  const [labelKVList, setLabelKVList] = useState<
    { key: string; value: string }[]
  >(() => convertLabelsToKVList(project?.labels ?? {}, true));

  // Sync label state when project labels change externally
  const projectLabels = project?.labels;
  useEffect(() => {
    setLabelKVList(convertLabelsToKVList(projectLabels ?? {}, true));
  }, [projectLabels]);

  // -----------------------------------------------------------------------
  // Security state
  // -----------------------------------------------------------------------
  const reviewPolicyList = reviewStore.reviewPolicyList;
  const currentReviewPolicy = reviewStore.getReviewPolicyByResouce(projectName);
  const [reviewDraft, setReviewDraft] = useState<{
    policy?: SQLReviewPolicy;
    enforce: boolean;
  }>();
  const pendingReviewPolicy = reviewDraft
    ? reviewDraft.policy
    : currentReviewPolicy;
  const enforceReview =
    reviewDraft?.enforce ?? currentReviewPolicy?.enforce ?? false;
  const canBindReview =
    active &&
    canGetPolicies &&
    hasPermission(
      currentReviewPolicy ? "bb.policies.update" : "bb.policies.create"
    );
  const canRemoveReview =
    active && canGetPolicies && hasPermission("bb.policies.delete");
  const canChangeBinding = pendingReviewPolicy
    ? canBindReview
    : canRemoveReview;
  const [showReviewDialog, setShowReviewDialog] = useState(false);

  const queryDataPolicy = useAppStore((s) =>
    s.getQueryDataPolicyByParent(projectName)
  );
  const getInitialMaxRows = useCallback(() => {
    const rows = Number(queryDataPolicy?.maximumResultRows ?? 0);
    return rows < 0 ? 0 : rows;
  }, [queryDataPolicy]);
  // `null` represents a transiently empty input while the user is typing;
  // coerced to 0 on save.
  const [rowsDraft, setMaxRows] = useState<number | null>();
  const maxRows = rowsDraft === undefined ? getInitialMaxRows() : rowsDraft;

  const [allowRequestRole, setAllowRequestRole] = useState(
    project?.allowRequestRole ?? false
  );
  const [allowJustInTimeAccess, setAllowJustInTimeAccess] = useState(
    project?.allowJustInTimeAccess ?? false
  );

  const hasQueryPolicyFeature = useAppStore((s) =>
    s.hasFeature(PlanFeature.FEATURE_QUERY_POLICY)
  );
  const hasSharePointExportFeature = useAppStore((s) =>
    s.hasFeature(PlanFeature.FEATURE_SHAREPOINT_EXPORT)
  );

  // -----------------------------------------------------------------------
  // Export destination state
  // -----------------------------------------------------------------------
  const savedExportDestinationUrl =
    project?.exportSetting?.sharepoint?.url ?? "";
  const [exportDestinationUrl, setExportDestinationUrl] = useState(
    savedExportDestinationUrl
  );
  const [exportDestinationError, setExportDestinationError] = useState("");
  const handleExportDestinationChange = useCallback((value: string) => {
    setExportDestinationUrl(value);
    setExportDestinationError("");
  }, []);

  // -----------------------------------------------------------------------
  // Issue-related state
  // -----------------------------------------------------------------------
  const [issueLabels, setIssueLabels] = useState<Label[]>(() =>
    cloneDeep(project?.issueLabels ?? [])
  );
  const [forceIssueLabels, setForceIssueLabels] = useState(
    project?.forceIssueLabels ?? false
  );
  const [enforceIssueTitle, setEnforceIssueTitle] = useState(
    project?.enforceIssueTitle ?? false
  );
  const [enforceSqlReview, setEnforceSqlReview] = useState(
    project?.enforceSqlReview ?? false
  );
  const [allowSelfApproval, setAllowSelfApproval] = useState(
    project?.allowSelfApproval ?? false
  );
  const [allowLastPlanEditorApproval, setAllowLastPlanEditorApproval] =
    useState(project?.allowLastPlanEditorApproval ?? false);
  const [requireIssueApproval, setRequireIssueApproval] = useState(
    project?.requireIssueApproval ?? false
  );
  const [requirePlanCheckNoError, setRequirePlanCheckNoError] = useState(
    project?.requirePlanCheckNoError ?? false
  );
  const [postgresDatabaseTenantMode, setPostgresDatabaseTenantMode] = useState(
    project?.postgresDatabaseTenantMode ?? false
  );
  const [maxRetries, setMaxRetries] = useState<number | null>(
    project?.executionRetryPolicy?.maximumRetries ?? 0
  );
  const [ciSamplingSize, setCiSamplingSize] = useState<number | null>(
    project?.ciSamplingSize ?? 0
  );
  const [parallelTasksPerRollout, setParallelTasksPerRollout] = useState<
    number | null
  >(project?.parallelTasksPerRollout ?? 1);

  // New issue label input
  const [newLabelValue, setNewLabelValue] = useState("");

  // -----------------------------------------------------------------------
  // Danger zone
  // -----------------------------------------------------------------------
  const [dangerAction, setDangerAction] = useState<
    "archive" | "restore" | "delete" | null
  >(null);
  const [executing, setExecuting] = useState(false);
  const executingRef = useRef(false);
  const archiveAnchor = useRef<HTMLButtonElement>(null);
  const [purgeTargetName, setPurgeTargetName] = useState<string>();
  const [dangerError, setDangerError] = useState("");

  // -----------------------------------------------------------------------
  // Fetch on mount and when projectName changes
  // -----------------------------------------------------------------------
  const lastFetchedProject = useRef("");
  useEffect(() => {
    if (lastFetchedProject.current === projectName) return;
    lastFetchedProject.current = projectName;
    if (!sqlReviewV2Enabled()) {
      useSQLReviewStore.getState().fetchReviewPolicyList();
    }
    useAppStore.getState().getOrFetchPolicyByParentAndType({
      parentPath: projectName,
      policyType: PolicyType.DATA_QUERY,
    });
  }, [projectName]);

  // Saving state
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (!exportDestinationError || saving) return;
    document.getElementById("project-export-destination-sharepoint")?.focus();
  }, [exportDestinationError, saving]);

  // -----------------------------------------------------------------------
  // Dirty tracking
  // -----------------------------------------------------------------------
  const isDirty = useMemo(() => {
    if (!project) return false;
    if (canRename && title.trim() !== project.title.trim()) return true;
    if (
      labelKVList.length !== Object.keys(project.labels).length ||
      !isEqual(convertKVListToLabels(labelKVList, false), project.labels)
    )
      return true;
    // SQL review
    if (pendingReviewPolicy?.id !== currentReviewPolicy?.id) return true;
    if (
      enforceReview !== (pendingReviewPolicy?.enforce ?? false) &&
      pendingReviewPolicy
    )
      return true;
    // Max rows
    if ((maxRows ?? 0) !== getInitialMaxRows()) return true;
    // Project toggles
    if (allowRequestRole !== project.allowRequestRole) return true;
    if (allowJustInTimeAccess !== project.allowJustInTimeAccess) return true;
    // Issue-related
    if (!isEqual(issueLabels, project.issueLabels)) return true;
    if (forceIssueLabels !== project.forceIssueLabels) return true;
    if (enforceIssueTitle !== project.enforceIssueTitle) return true;
    if (enforceSqlReview !== project.enforceSqlReview) return true;
    if (allowSelfApproval !== project.allowSelfApproval) return true;
    if (allowLastPlanEditorApproval !== project.allowLastPlanEditorApproval)
      return true;
    if (requireIssueApproval !== project.requireIssueApproval) return true;
    if (requirePlanCheckNoError !== project.requirePlanCheckNoError)
      return true;
    if (postgresDatabaseTenantMode !== project.postgresDatabaseTenantMode)
      return true;
    if (
      (maxRetries ?? 0) !== (project.executionRetryPolicy?.maximumRetries ?? 0)
    )
      return true;
    if ((ciSamplingSize ?? 0) !== (project.ciSamplingSize ?? 0)) return true;
    if (
      (parallelTasksPerRollout ?? 0) !== (project.parallelTasksPerRollout ?? 0)
    )
      return true;
    if (exportDestinationUrl.trim() !== savedExportDestinationUrl) return true;
    return false;
  }, [
    project,
    canRename,
    title,
    labelKVList,
    pendingReviewPolicy,
    currentReviewPolicy,
    enforceReview,
    maxRows,
    getInitialMaxRows,
    allowRequestRole,
    allowJustInTimeAccess,
    issueLabels,
    forceIssueLabels,
    enforceIssueTitle,
    enforceSqlReview,
    allowSelfApproval,
    allowLastPlanEditorApproval,
    requireIssueApproval,
    requirePlanCheckNoError,
    postgresDatabaseTenantMode,
    maxRetries,
    ciSamplingSize,
    parallelTasksPerRollout,
    exportDestinationUrl,
    savedExportDestinationUrl,
  ]);

  useUnsavedChangesGuard(isDirty || saving);
  useEffect(() => {
    if (!isDirty && !saving) setFeedback(undefined);
  }, [isDirty, saving]);

  // -----------------------------------------------------------------------
  // Revert
  // -----------------------------------------------------------------------
  const revert = useCallback(() => {
    if (!project) return;
    setNameTouched(false);
    setFeedback(undefined);
    setTitle(project.title);
    setLabelKVList(convertLabelsToKVList(project.labels, true));
    setReviewDraft(undefined);
    setMaxRows(undefined);
    setAllowRequestRole(project.allowRequestRole);
    setAllowJustInTimeAccess(project.allowJustInTimeAccess);
    setIssueLabels(cloneDeep(project.issueLabels));
    setNewLabelValue("");
    setForceIssueLabels(project.forceIssueLabels);
    setEnforceIssueTitle(project.enforceIssueTitle);
    setEnforceSqlReview(project.enforceSqlReview);
    setAllowSelfApproval(project.allowSelfApproval);
    setAllowLastPlanEditorApproval(project.allowLastPlanEditorApproval);
    setRequireIssueApproval(project.requireIssueApproval);
    setRequirePlanCheckNoError(project.requirePlanCheckNoError);
    setPostgresDatabaseTenantMode(project.postgresDatabaseTenantMode);
    setMaxRetries(project.executionRetryPolicy?.maximumRetries ?? 0);
    setCiSamplingSize(project.ciSamplingSize);
    setParallelTasksPerRollout(project.parallelTasksPerRollout);
    setExportDestinationUrl(savedExportDestinationUrl);
    setExportDestinationError("");
  }, [project, savedExportDestinationUrl]);

  // -----------------------------------------------------------------------
  // Save
  // -----------------------------------------------------------------------
  const handleSave = useCallback(async () => {
    if (!project || saving || !isDirty) return;
    const labelsValid = labelsRef.current?.validate() ?? true;
    if (invalidName || !labelsValid || exportDestinationError) {
      if (invalidName) setNameTouched(true);
      focusFirstError();
      return;
    }
    setSaving(true);
    setFeedback(undefined);
    setExportDestinationError("");
    const saved: string[] = [];
    const changes: {
      name: string;
      run: () => Promise<void>;
      destination?: boolean;
    }[] = [];
    if (
      canChangeBinding &&
      pendingReviewPolicy?.id !== currentReviewPolicy?.id
    ) {
      changes.push({
        name: t("sql-review.title"),
        run: async () => {
          await reviewStore.setProjectReview(
            projectName,
            pendingReviewPolicy?.id
          );
          if (
            !pendingReviewPolicy ||
            pendingReviewPolicy.enforce === enforceReview
          )
            setReviewDraft(undefined);
        },
      });
    }
    if (
      canEnforceReview &&
      pendingReviewPolicy &&
      pendingReviewPolicy.enforce !== enforceReview
    ) {
      changes.push({
        name: t("project.settings.review-enforcement"),
        run: async () => {
          await saveAndVerify(
            () =>
              reviewStore.upsertReviewPolicy({
                id: pendingReviewPolicy.id,
                enforce: enforceReview,
                silent: true,
              }),
            async () => {
              const current = await reviewStore.fetchReviewPolicyByName({
                name: pendingReviewPolicy.id,
                silent: true,
              });
              return current?.enforce === enforceReview ? current : undefined;
            }
          );
          setReviewDraft(undefined);
        },
      });
    }
    const maxRowsValue = maxRows ?? 0;
    if (canSaveRows && maxRowsValue !== getInitialMaxRows()) {
      changes.push({
        name: t("settings.general.workspace.maximum-sql-result.rows.self"),
        run: async () => {
          await saveQueryPolicy(useAppStore.getState(), {
            parentPath: projectName,
            policy: {
              type: PolicyType.DATA_QUERY,
              resourceType: PolicyResourceType.PROJECT,
              policy: {
                case: "queryDataPolicy",
                value: create(QueryDataPolicySchema, {
                  ...queryDataPolicy,
                  maximumResultRows: maxRowsValue,
                }),
              },
            },
          });

          setMaxRows(undefined);
        },
      });
    }
    const updateMask: string[] = [];
    const projectPatch = cloneDeep(project);
    if (canRename && title.trim() !== project.title.trim()) {
      projectPatch.title = title.trim();
      updateMask.push("title");
    }
    const currentLabels = convertKVListToLabels(labelKVList, false);
    if (!isEqual(currentLabels, project.labels)) {
      projectPatch.labels = currentLabels;
      updateMask.push("labels");
    }
    if (allowRequestRole !== project.allowRequestRole) {
      projectPatch.allowRequestRole = allowRequestRole;
      updateMask.push("allow_request_role");
    }
    if (allowJustInTimeAccess !== project.allowJustInTimeAccess) {
      projectPatch.allowJustInTimeAccess = allowJustInTimeAccess;
      updateMask.push("allow_just_in_time_access");
    }
    if (!isEqual(issueLabels, project.issueLabels)) {
      projectPatch.issueLabels = issueLabels;
      updateMask.push("issue_labels");
    }
    if (forceIssueLabels !== project.forceIssueLabels) {
      projectPatch.forceIssueLabels = forceIssueLabels;
      updateMask.push("force_issue_labels");
    }
    if (enforceIssueTitle !== project.enforceIssueTitle) {
      projectPatch.enforceIssueTitle = enforceIssueTitle;
      updateMask.push("enforce_issue_title");
    }
    if (enforceSqlReview !== project.enforceSqlReview) {
      projectPatch.enforceSqlReview = enforceSqlReview;
      updateMask.push("enforce_sql_review");
    }
    if (allowSelfApproval !== project.allowSelfApproval) {
      projectPatch.allowSelfApproval = allowSelfApproval;
      updateMask.push("allow_self_approval");
    }
    if (allowLastPlanEditorApproval !== project.allowLastPlanEditorApproval) {
      projectPatch.allowLastPlanEditorApproval = allowLastPlanEditorApproval;
      updateMask.push("allow_last_plan_editor_approval");
    }
    if (requireIssueApproval !== project.requireIssueApproval) {
      projectPatch.requireIssueApproval = requireIssueApproval;
      updateMask.push("require_issue_approval");
    }
    if (requirePlanCheckNoError !== project.requirePlanCheckNoError) {
      projectPatch.requirePlanCheckNoError = requirePlanCheckNoError;
      updateMask.push("require_plan_check_no_error");
    }
    if (postgresDatabaseTenantMode !== project.postgresDatabaseTenantMode) {
      projectPatch.postgresDatabaseTenantMode = postgresDatabaseTenantMode;
      updateMask.push("postgres_database_tenant_mode");
    }
    const maxRetriesValue = maxRetries ?? 0;
    if (
      maxRetriesValue !== (project.executionRetryPolicy?.maximumRetries ?? 0)
    ) {
      projectPatch.executionRetryPolicy = create(
        Project_ExecutionRetryPolicySchema,
        { maximumRetries: maxRetriesValue }
      );
      updateMask.push("execution_retry_policy");
    }
    const ciSamplingSizeValue = ciSamplingSize ?? 0;
    if (ciSamplingSizeValue !== (project.ciSamplingSize ?? 0)) {
      projectPatch.ciSamplingSize = ciSamplingSizeValue;
      updateMask.push("ci_sampling_size");
    }
    const parallelTasksPerRolloutValue = parallelTasksPerRollout ?? 0;
    if (
      parallelTasksPerRolloutValue !== (project.parallelTasksPerRollout ?? 0)
    ) {
      projectPatch.parallelTasksPerRollout = parallelTasksPerRolloutValue;
      updateMask.push("parallel_tasks_per_rollout");
    }

    if (canUpdateProject && updateMask.length > 0) {
      changes.push({
        name: t("common.general"),
        run: async () => {
          const updatedProject = await useAppStore
            .getState()
            .updateProject(projectPatch, updateMask, {
              byCaller: true,
              verify: true,
            });

          if (updateMask.includes("title")) setTitle(updatedProject.title);
          if (updateMask.includes("issue_labels")) {
            setIssueLabels(cloneDeep(updatedProject.issueLabels));
          }
        },
      });
    }
    const nextExportDestinationUrl = exportDestinationUrl.trim();
    if (
      canUpdateProject &&
      nextExportDestinationUrl !== savedExportDestinationUrl
    ) {
      changes.push({
        name: t("project.settings.export-destination.self"),
        destination: true,
        run: async () => {
          const destinationPatch = cloneDeep(project);
          // An unset sharepoint clears the destination.
          destinationPatch.exportSetting = create(
            Project_ExportSettingSchema,
            nextExportDestinationUrl
              ? { sharepoint: { url: nextExportDestinationUrl } }
              : {}
          );
          const updatedProject = await useAppStore
            .getState()
            .updateProject(destinationPatch, ["export_setting"], {
              byCaller: true,
              verify: true,
            });
          setExportDestinationUrl(
            updatedProject.exportSetting?.sharepoint?.url ?? ""
          );
        },
      });
    }

    try {
      for (const change of changes) {
        await change.run();
        saved.push(change.name);
      }
      // The user may already be editing a different project.
      if (!formRef.current) return;
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("project.settings.success-updated"),
      });
    } catch (error) {
      const [failed, ...skipped] = changes.slice(saved.length);
      const uncertain = isUnconfirmed(error);
      const fieldFailure =
        failed.destination &&
        error instanceof ConnectError &&
        error.code === Code.InvalidArgument;
      if (fieldFailure) {
        setExportDestinationError(
          error.rawMessage ||
            t("project.settings.export-destination.update-failed")
        );
        if (!saved.length) return;
      }
      const pending = skipped.map((change) => change.name);
      if (!uncertain) pending.unshift(failed.name);
      const messages: string[] = [];
      if (uncertain) {
        messages.push(
          t("settings.general.workspace.save-unconfirmed", {
            title: failed.name,
          })
        );
      }
      if (pending.length) {
        messages.push(
          t("settings.general.workspace.not-saved", {
            title: pending.join(", "),
          })
        );
      }
      if (
        error instanceof ConnectError &&
        error.code === Code.PermissionDenied
      ) {
        messages.push(t("project.settings.permission-required"));
      } else if (
        failed.destination &&
        error instanceof ConnectError &&
        error.code === Code.FailedPrecondition
      ) {
        switch (error.rawMessage) {
          case "SharePoint is not configured for this workspace":
            messages.push(
              t("project.settings.export-destination.not-configured")
            );
            break;
          case "the SharePoint destination does not exist or Bytebase cannot access it":
            messages.push(
              t("project.settings.export-destination.not-accessible")
            );
            break;
          case "Microsoft Entra rejected the SharePoint application credentials":
            messages.push(t("project.settings.export-destination.credentials"));
            break;
          default:
            messages.push(t("project.settings.update-failed"));
        }
      } else if (!uncertain && !fieldFailure) {
        messages.push(t("project.settings.update-failed"));
      }
      setFeedback({ saved, uncertain, message: messages.join(" ") });
    } finally {
      setSaving(false);
    }
  }, [
    project,
    reviewStore,
    saving,
    invalidName,
    exportDestinationError,
    focusFirstError,
    isDirty,
    canRename,
    canUpdateProject,
    canChangeBinding,
    canSaveRows,
    canEnforceReview,
    projectName,
    title,
    labelKVList,
    pendingReviewPolicy,
    currentReviewPolicy,
    enforceReview,
    maxRows,
    getInitialMaxRows,
    queryDataPolicy,
    allowRequestRole,
    allowJustInTimeAccess,
    issueLabels,
    forceIssueLabels,
    enforceIssueTitle,
    enforceSqlReview,
    allowSelfApproval,
    allowLastPlanEditorApproval,
    requireIssueApproval,
    requirePlanCheckNoError,
    postgresDatabaseTenantMode,
    maxRetries,
    ciSamplingSize,
    parallelTasksPerRollout,
    exportDestinationUrl,
    savedExportDestinationUrl,
    t,
  ]);

  // -----------------------------------------------------------------------
  // Danger zone handlers
  // -----------------------------------------------------------------------
  const closeDangerConfirm = () => {
    setDangerAction(null);
    setDangerError("");
  };

  const handleDangerConfirm = useCallback(
    async (action = dangerAction) => {
      if (!project || !action || executingRef.current) return false;
      if (
        action === "delete" &&
        (project.name !== purgeTargetName ||
          isDefault ||
          project.state !== State.DELETED ||
          !hasPermission("bb.projects.delete"))
      )
        return false;
      executingRef.current = true;
      setExecuting(true);
      setDangerError("");
      try {
        if (action === "archive") {
          await useAppStore.getState().archiveProject(project);
          pushNotification({
            module: "bytebase",
            style: "SUCCESS",
            title: `${project.title || project.name} ${t("common.archived")}`,
          });
        } else if (action === "restore") {
          await useAppStore.getState().restoreProject(project);
          pushNotification({
            module: "bytebase",
            style: "SUCCESS",
            title: `${project.title || project.name} ${t("common.restored")}`,
          });
        } else if (action === "delete") {
          await useAppStore.getState().deleteProject(project.name);
          pushNotification({
            module: "bytebase",
            style: "SUCCESS",
            title: `${project.title || project.name} ${t("common.deleted")}`,
          });
        }
        router.push({ name: PROJECT_V1_ROUTE_DASHBOARD });
        setDangerAction(null);
        return true;
      } catch (error) {
        setDangerError(getErrorDetail(error) || t("common.failed"));
        return "keep-open" as const;
      } finally {
        executingRef.current = false;
        setExecuting(false);
      }
    },
    [project, purgeTargetName, isDefault, hasPermission, dangerAction, t]
  );

  // -----------------------------------------------------------------------
  // Issue label helpers
  // -----------------------------------------------------------------------
  const trimmedLabel = newLabelValue.trim();
  const duplicateLabel =
    !!trimmedLabel && issueLabels.some((label) => label.value === trimmedLabel);
  const addIssueLabel = () => {
    if (!trimmedLabel || duplicateLabel) return;
    setIssueLabels((prev) => [
      ...prev,
      create(LabelSchema, {
        value: trimmedLabel,
        color: hexToColor(DEFAULT_ISSUE_LABEL_COLOR),
        group: "",
      }),
    ]);
    setNewLabelValue("");
  };

  const removeIssueLabel = useCallback((index: number) => {
    setIssueLabels((prev) => {
      const next = prev.filter((_, i) => i !== index);
      if (next.length === 0) {
        setForceIssueLabels(false);
      }
      return next;
    });
  }, []);

  const updateIssueLabelColor = useCallback((index: number, color: string) => {
    setIssueLabels((prev) => {
      const next = [...prev];
      next[index] = { ...next[index], color: hexToColor(color) };
      return next;
    });
  }, []);

  if (!project) return null;

  const canDelete = hasPermission("bb.projects.delete");
  const canUndelete = hasPermission("bb.projects.undelete");
  const canPurge = canDelete && !isDefault && project.state === State.DELETED;

  // -----------------------------------------------------------------------
  // Render
  // -----------------------------------------------------------------------
  return (
    <div className="w-full flex flex-col gap-y-0 px-4 lg:px-6 [&_section_:focus]:scroll-mb-(--settings-clearance)">
      <fieldset
        ref={formRef}
        inert={saving}
        disabled={saving}
        className="min-w-0 divide-y divide-block-border"
      >
        {/* ============================================================= */}
        {/* Section 1: General */}
        {/* ============================================================= */}
        <FormSection title={t("common.general")}>
          <PermissionGuard
            permissions={["bb.projects.update"]}
            project={project}
            display="block"
          >
            <form
              className="w-full"
              noValidate
              onSubmit={(event) => {
                event.preventDefault();
                setNameTouched(true);
              }}
            >
              <FormFieldGroup>
                <FormField
                  title={
                    <label htmlFor="project-name">
                      {t("common.name")}
                      {canRename && (
                        <span aria-hidden="true" className="text-error">
                          {" "}
                          *
                        </span>
                      )}
                    </label>
                  }
                >
                  <Input
                    id="project-name"
                    value={title}
                    onChange={(e) => {
                      setTitle(e.target.value);
                      if (e.target.value.trim()) setNameTouched(false);
                    }}
                    onBlur={() => setNameTouched(true)}
                    disabled={!canRename}
                    required={canRename}
                    aria-invalid={invalidName && nameTouched}
                    aria-describedby={
                      invalidName && nameTouched
                        ? "project-name-error"
                        : undefined
                    }
                  />
                  <ResourceIdField
                    readonly
                    value={extractProjectResourceName(project.name)}
                    resourceName={t("common.project")}
                  />
                  {invalidName && nameTouched && (
                    <FormError id="project-name-error">
                      {t("workspace-setup.project.name-required")}
                    </FormError>
                  )}
                </FormField>

                {/* Project Labels */}
                <FormField
                  title={t("project.settings.project-labels.self")}
                  description={t("project.settings.project-labels.description")}
                >
                  <LabelListEditor
                    ref={labelsRef}
                    validateProjectLabels
                    kvList={labelKVList}
                    onChange={setLabelKVList}
                    readonly={!canUpdateProject}
                  />
                </FormField>
              </FormFieldGroup>
            </form>
          </PermissionGuard>
        </FormSection>

        {/* ============================================================= */}
        {/* Section 2: Security & Policy */}
        {/* ============================================================= */}
        <FormSection title={t("settings.sidebar.security-and-policy")}>
          <FormFieldGroup>
            {/* SQL Review + Max Rows: gated on bb.policies.get */}
            {canGetPolicies && (
              <>
                {/* SQL Review */}
                {!sqlReviewV2 &&
                  hasWorkspacePermissionV2("bb.reviewConfigs.get") && (
                    <FormField title={t("sql-review.title")}>
                      <div>
                        {pendingReviewPolicy ? (
                          <FormControlRow>
                            <Switch
                              aria-label={pendingReviewPolicy.name}
                              checked={enforceReview}
                              onCheckedChange={(enforce) =>
                                setReviewDraft({
                                  policy: pendingReviewPolicy,
                                  enforce,
                                })
                              }
                              disabled={!canEnforceReview}
                            />
                            <span
                              className="text-sm font-medium text-accent cursor-pointer hover:underline"
                              onClick={() =>
                                router.push({
                                  name: WORKSPACE_ROUTE_SQL_REVIEW_DETAIL,
                                  params: {
                                    sqlReviewPolicySlug:
                                      sqlReviewPolicySlug(pendingReviewPolicy),
                                  },
                                })
                              }
                            >
                              {pendingReviewPolicy.name}
                            </span>
                            {(!currentReviewPolicy || canRemoveReview) && (
                              <Button
                                appearance="secondary"
                                size="sm"
                                onClick={() => {
                                  setReviewDraft({ enforce: false });
                                }}
                              >
                                <X className="size-4" />
                              </Button>
                            )}
                          </FormControlRow>
                        ) : (
                          <Button
                            appearance="outline"
                            disabled={
                              !canBindReview ||
                              !hasWorkspacePermissionV2("bb.reviewConfigs.list")
                            }
                            onClick={() => setShowReviewDialog(true)}
                          >
                            {t("sql-review.configure-policy")}
                          </Button>
                        )}
                      </div>
                    </FormField>
                  )}

                {/* Maximum SQL Result Rows */}
                <FormField
                  title={
                    <FormControlRow className="w-auto">
                      <span>
                        {t(
                          "settings.general.workspace.maximum-sql-result.rows.self"
                        )}
                      </span>
                      <FeatureBadge
                        feature={PlanFeature.FEATURE_QUERY_POLICY}
                      />
                    </FormControlRow>
                  }
                  description={
                    <>
                      {t(
                        "settings.general.workspace.maximum-sql-result.rows.description"
                      )}{" "}
                      <span className="font-semibold">
                        {t("settings.general.workspace.no-limit")}
                      </span>
                    </>
                  }
                >
                  <FormControlRow>
                    <NumberInput
                      className="w-60"
                      min={0}
                      value={maxRows}
                      onValueChange={setMaxRows}
                      disabled={!hasQueryPolicyFeature || !canSaveRows}
                    />
                    <span className="text-sm text-control-light">
                      {t(
                        "settings.general.workspace.maximum-sql-result.rows.rows"
                      )}
                    </span>
                  </FormControlRow>
                </FormField>
              </>
            )}

            <ProjectExportDestinationField
              value={exportDestinationUrl}
              onChange={handleExportDestinationChange}
              disabled={!canUpdateProject || !hasSharePointExportFeature}
              canClear={canUpdateProject}
              error={exportDestinationError}
              announceError={!feedback}
            />

            <SwitchList>
              {/* Allow Request Role */}
              <SwitchField
                checked={allowRequestRole}
                onCheckedChange={setAllowRequestRole}
                disabled={!canUpdateProject}
                label={t(
                  "project.settings.issue-related.allow-request-role.self"
                )}
                description={t(
                  "project.settings.issue-related.allow-request-role.description"
                )}
                extra={
                  <ApprovalFlowIndicator
                    source={WorkspaceApprovalSetting_Rule_Source.REQUEST_ROLE}
                  />
                }
              />

              {/* Allow access grants */}
              <SwitchField
                checked={allowJustInTimeAccess}
                onCheckedChange={setAllowJustInTimeAccess}
                disabled={!canUpdateProject}
                label={t(
                  "project.settings.issue-related.allow-access-grants.self"
                )}
                description={t(
                  "project.settings.issue-related.allow-access-grants.description"
                )}
                extra={
                  <ApprovalFlowIndicator
                    source={WorkspaceApprovalSetting_Rule_Source.REQUEST_ACCESS}
                  />
                }
              />
            </SwitchList>
          </FormFieldGroup>
        </FormSection>

        {/* ============================================================= */}
        {/* Section 3: Issue-Related */}
        {/* ============================================================= */}
        <FormSection
          id="issue-related"
          title={t("project.settings.issue-related.self")}
        >
          <FormFieldGroup>
            {/* Issue Labels */}
            <FormField
              title={t("project.settings.issue-related.labels.self")}
              description={t(
                "project.settings.issue-related.labels.description"
              )}
            >
              <div className="flex flex-wrap items-center gap-2">
                {issueLabels.map((label, index) => (
                  <span
                    key={label.value}
                    className="inline-flex max-w-full min-h-8 items-center gap-x-1.5 border border-control-border rounded-xs px-1"
                  >
                    <ColorSwatchInput
                      ariaLabel={t(
                        "project.settings.issue-related.labels.color",
                        { label: label.value }
                      )}
                      value={
                        label.color
                          ? colorToHex(label.color)
                          : DEFAULT_ISSUE_LABEL_COLOR
                      }
                      onChange={(value) => updateIssueLabelColor(index, value)}
                      disabled={!canUpdateProject}
                      className="h-6 w-5 rounded-xs border-0"
                    />
                    <span className="min-w-0 wrap-anywhere text-sm">
                      {label.value}
                    </span>
                    {canUpdateProject && (
                      <IconButton
                        icon={X}
                        tooltip
                        aria-label={t("label.remove-label", {
                          key: label.value,
                        })}
                        size="xs"
                        type="button"
                        className="text-control-light hover:text-main"
                        onClick={() => removeIssueLabel(index)}
                      />
                    )}
                  </span>
                ))}
                {canUpdateProject && (
                  <div className="inline-flex max-w-full items-center gap-x-1">
                    <Input
                      className="min-w-0 w-48"
                      aria-label={t(
                        "project.settings.issue-related.labels.self"
                      )}
                      aria-invalid={duplicateLabel}
                      aria-describedby={
                        duplicateLabel ? "duplicate-issue-label" : undefined
                      }
                      placeholder={t(
                        "project.settings.issue-related.labels.placeholder"
                      )}
                      value={newLabelValue}
                      onChange={(e) => setNewLabelValue(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === "Enter" && !e.nativeEvent.isComposing) {
                          e.preventDefault();
                          addIssueLabel();
                        }
                      }}
                    />
                    <Button
                      appearance="outline"
                      size="md"
                      onClick={addIssueLabel}
                      disabled={!trimmedLabel || duplicateLabel}
                    >
                      {t("common.add")}
                    </Button>
                  </div>
                )}
              </div>
              {canUpdateProject && duplicateLabel && (
                <FormError id="duplicate-issue-label">
                  {t("project.settings.issue-related.labels.duplicate")}
                </FormError>
              )}
            </FormField>

            <SwitchList>
              {/* Boolean toggles */}
              <SwitchField
                checked={forceIssueLabels}
                onCheckedChange={setForceIssueLabels}
                disabled={!canUpdateProject || issueLabels.length === 0}
                label={t(
                  "project.settings.issue-related.labels.force-issue-labels.self"
                )}
                description={
                  <>
                    {t(
                      "project.settings.issue-related.labels.force-issue-labels.description"
                    )}
                    {canUpdateProject && issueLabels.length === 0 && (
                      <span className="block text-warning">
                        {t(
                          "project.settings.issue-related.labels.force-issue-labels.warning"
                        )}
                      </span>
                    )}
                  </>
                }
              />
              <SwitchField
                checked={enforceIssueTitle}
                onCheckedChange={setEnforceIssueTitle}
                disabled={!canUpdateProject}
                label={t(
                  "project.settings.issue-related.enforce-issue-title.self"
                )}
                description={t(
                  "project.settings.issue-related.enforce-issue-title.description"
                )}
              />
              {!sqlReviewV2 && (
                <SwitchField
                  checked={enforceSqlReview}
                  onCheckedChange={setEnforceSqlReview}
                  disabled={!canUpdateProject}
                  label={t(
                    "project.settings.issue-related.enforce-sql-review.self"
                  )}
                  description={t(
                    "project.settings.issue-related.enforce-sql-review.description"
                  )}
                />
              )}
            </SwitchList>
            <FormField
              title={t(
                "project.settings.issue-related.approval-permissions.self"
              )}
              description={t(
                "project.settings.issue-related.approval-permissions.description"
              )}
            />
            <SwitchList>
              <SwitchField
                checked={allowSelfApproval}
                onCheckedChange={setAllowSelfApproval}
                disabled={!canUpdateProject}
                label={t(
                  "project.settings.issue-related.allow-self-approval.self"
                )}
                description={t(
                  "project.settings.issue-related.allow-self-approval.description"
                )}
              />
              <SwitchField
                checked={allowLastPlanEditorApproval}
                onCheckedChange={setAllowLastPlanEditorApproval}
                disabled={!canUpdateProject}
                label={t(
                  "project.settings.issue-related.allow-last-plan-editor-approval.self"
                )}
                description={t(
                  "project.settings.issue-related.allow-last-plan-editor-approval.description"
                )}
              />
              <SwitchField
                checked={requireIssueApproval}
                onCheckedChange={setRequireIssueApproval}
                disabled={!canUpdateProject}
                label={t(
                  "project.settings.issue-related.require-issue-approval.self"
                )}
                description={t(
                  "project.settings.issue-related.require-issue-approval.description"
                )}
              />
              <SwitchField
                checked={requirePlanCheckNoError}
                onCheckedChange={setRequirePlanCheckNoError}
                disabled={!canUpdateProject}
                label={t(
                  "project.settings.issue-related.require-plan-check-no-error.self"
                )}
                description={t(
                  "project.settings.issue-related.require-plan-check-no-error.description"
                )}
              />
              <SwitchField
                checked={postgresDatabaseTenantMode}
                onCheckedChange={setPostgresDatabaseTenantMode}
                disabled={!canUpdateProject}
                label={t(
                  "project.settings.issue-related.postgres-database-tenant-mode.self"
                )}
                description={t(
                  "project.settings.issue-related.postgres-database-tenant-mode.description"
                )}
              />
            </SwitchList>

            {/* Numeric inputs */}
            <NumericRow
              label={t("project.settings.issue-related.max-retries.self")}
              description={t(
                "project.settings.issue-related.max-retries.description"
              )}
              value={maxRetries}
              onChange={setMaxRetries}
              disabled={!canUpdateProject}
              suffix="Times"
            />
            <NumericRow
              label={t("project.settings.issue-related.ci-sampling-size.self")}
              description={t(
                "project.settings.issue-related.ci-sampling-size.description"
              )}
              value={ciSamplingSize}
              onChange={setCiSamplingSize}
              disabled={!canUpdateProject}
            />
            <NumericRow
              label={t(
                "project.settings.issue-related.parallel_tasks_per_rollout.self"
              )}
              description={t(
                "project.settings.issue-related.parallel_tasks_per_rollout.description"
              )}
              value={parallelTasksPerRollout}
              onChange={setParallelTasksPerRollout}
              disabled={!canUpdateProject}
            />
          </FormFieldGroup>
        </FormSection>

        {/* ============================================================= */}
        {/* Section 4: Danger Zone */}
        {/* ============================================================= */}
        <FormSection title={t("common.danger-zone")}>
          <div className="border border-error-alpha bg-error-alpha rounded-sm divide-y divide-error-alpha">
            {/* Archive / Restore */}
            <div className="p-6 flex items-start justify-between gap-x-6">
              {project.state === State.ACTIVE ? (
                <>
                  <FormField
                    className="flex-1"
                    title={t("common.archive-resource", {
                      type: t("common.project"),
                    })}
                    description={t("common.archive-description", {
                      name: project.title || project.name,
                    })}
                  />
                  <Button
                    ref={archiveAnchor}
                    appearance="outline"
                    disabled={!canDelete || executing}
                    onClick={() => setDangerAction("archive")}
                  >
                    {t("common.archive")}
                  </Button>
                </>
              ) : project.state === State.DELETED ? (
                <>
                  <FormField
                    className="flex-1"
                    title={t("project.settings.restore.title")}
                    description={t("project.settings.restore.btn-text")}
                  />
                  <Button
                    appearance="outline"
                    disabled={!canUndelete || executing}
                    onClick={() => void handleDangerConfirm("restore")}
                  >
                    {t("common.restore")}
                  </Button>
                </>
              ) : null}
            </div>

            {/* Delete */}
            <div className="p-6 flex items-start justify-between gap-x-6">
              <FormField
                className="flex-1"
                title={
                  <span className="text-error">
                    {t("common.delete-resource", {
                      type: t("common.project"),
                    })}
                  </span>
                }
                description={
                  project.state === State.ACTIVE && !isDefault
                    ? t("project.settings.archive-before-delete")
                    : t("common.delete-resource-description", {
                        name: project.title || project.name,
                      })
                }
              />
              <Button
                variant="destructive"
                disabled={!canPurge || executing}
                onClick={() => {
                  setDangerError("");
                  setPurgeTargetName(project.name);
                  setDangerAction("delete");
                }}
              >
                {t("common.delete")}
              </Button>
            </div>
          </div>
        </FormSection>
      </fieldset>
      {(canUpdateProject ||
        canSaveRows ||
        canChangeBinding ||
        canEnforceReview) &&
        (isDirty || saving) && (
          <SettingsSaveFooter
            saving={saving}
            onCancel={revert}
            onUpdate={handleSave}
          >
            {feedback && (
              <Alert variant={feedback.uncertain ? "warning" : "error"}>
                {feedback.saved.length > 0 && (
                  <p>
                    {t("settings.general.workspace.config-partly-updated", {
                      title: feedback.saved.join(", "),
                    })}
                  </p>
                )}
                <p>{feedback.message}</p>
              </Alert>
            )}
          </SettingsSaveFooter>
        )}

      {/* ============================================================= */}
      {/* Dialogs */}
      {/* ============================================================= */}

      {/* SQL Review Policy Select Dialog */}
      <Dialog open={showReviewDialog} onOpenChange={setShowReviewDialog}>
        <DialogContent className="p-6">
          <DialogTitle>{t("sql-review.configure-policy")}</DialogTitle>
          <div className="mt-4 flex flex-col gap-y-2 max-h-96 overflow-y-auto">
            {reviewPolicyList.length === 0 ? (
              <div className="flex flex-col items-center gap-y-3 py-4">
                <p className="text-sm text-control-light">
                  {t("common.no-data")}
                </p>
                {hasWorkspacePermissionV2("bb.reviewConfigs.create") && (
                  <Button
                    appearance="outline"
                    onClick={() => {
                      setShowReviewDialog(false);
                      router.push({
                        name: WORKSPACE_ROUTE_SQL_REVIEW_CREATE,
                        query: { attachedResource: projectName },
                      });
                    }}
                  >
                    {t("common.create")}
                  </Button>
                )}
              </div>
            ) : (
              reviewPolicyList.map((policy) => (
                <Button
                  appearance="secondary"
                  size="md"
                  key={policy.id}
                  type="button"
                  className="h-auto w-full flex-col items-start rounded-sm border border-control-border px-4 py-3 text-left whitespace-normal transition-colors hover:bg-control-bg"
                  onClick={() => {
                    setReviewDraft({
                      policy,
                      enforce: canEnforceReview || policy.enforce,
                    });
                    setShowReviewDialog(false);
                  }}
                >
                  <div className="w-full min-w-0 break-words font-medium">
                    {policy.name}
                  </div>
                  {policy.resources.length > 0 && (
                    <div className="mt-1 w-full min-w-0 break-words text-xs text-control-light">
                      {policy.resources.length}{" "}
                      {t("common.resource", {
                        count: policy.resources.length,
                      })}
                    </div>
                  )}
                </Button>
              ))
            )}
          </div>
          <div className="mt-4 flex justify-end">
            <Button
              appearance="outline"
              onClick={() => setShowReviewDialog(false)}
            >
              {t("common.cancel")}
            </Button>
          </div>
        </DialogContent>
      </Dialog>

      <ConfirmationPopover
        open={dangerAction === "archive"}
        onOpenChange={(open) => {
          if (!open) closeDangerConfirm();
        }}
        anchor={archiveAnchor}
        title={t("common.archive-resource", {
          type: t("common.project"),
        })}
        description={t("project.settings.confirm-archive-project", {
          name: project.title || project.name,
        })}
        confirmLabel={t("common.archive")}
        onConfirm={() => handleDangerConfirm()}
      >
        {dangerError && <Alert variant="error">{dangerError}</Alert>}
      </ConfirmationPopover>
      {dangerAction === null && dangerError && (
        <Alert variant="error">{dangerError}</Alert>
      )}
      <AlertDialog
        open={
          dangerAction === "delete" &&
          (canPurge || executing) &&
          purgeTargetName === project.name
        }
        onOpenChange={(open) => {
          if (!open && !executingRef.current) closeDangerConfirm();
        }}
      >
        <AlertDialogContent aria-busy={executing}>
          <AlertDialogTitle className="break-words">
            {t("project.settings.confirm-delete-project-title", {
              name: project.title || project.name,
            })}
          </AlertDialogTitle>
          <AlertDialogDescription
            render={<div />}
            className="flex flex-col gap-y-3"
          >
            <p>{t("project.settings.confirm-delete-project")}</p>
            <ul className="list-disc pl-5 flex flex-col gap-y-1">
              <li>{t("project.delete-impact.workspace-databases")}</li>
              <li>{t("project.delete-impact.project-instances")}</li>
            </ul>
            <p>{t("project.delete-impact.connected-databases")}</p>
          </AlertDialogDescription>
          {dangerError && (
            <Alert variant="error" className="mt-4">
              {dangerError}
            </Alert>
          )}
          <div
            className={cn(
              "flex items-center justify-end gap-x-2",
              dangerError ? "mt-4" : "mt-6"
            )}
          >
            <Button
              appearance="outline"
              onClick={closeDangerConfirm}
              disabled={executing}
            >
              {t("common.cancel")}
            </Button>
            <Button
              variant="destructive"
              onClick={() => void handleDangerConfirm()}
              disabled={executing || !canPurge}
            >
              {t("common.delete")}
            </Button>
          </div>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}

// ---------------------------------------------------------------------------
// Helper components
// ---------------------------------------------------------------------------

function NumericRow({
  label,
  description,
  value,
  onChange,
  disabled,
  suffix,
}: {
  label: string;
  description: string;
  value: number | null;
  onChange: (v: number | null) => void;
  disabled: boolean;
  suffix?: string;
}) {
  return (
    <FormField title={label} description={description}>
      <FormControlRow>
        <NumberInput
          className="w-60"
          min={0}
          value={value}
          onValueChange={onChange}
          disabled={disabled}
        />
        {suffix && <span className="text-sm text-control-light">{suffix}</span>}
      </FormControlRow>
    </FormField>
  );
}
