import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import {
  closestCenter,
  DndContext,
  type DragEndEvent,
  KeyboardSensor,
  PointerSensor,
  useSensor,
  useSensors,
} from "@dnd-kit/core";
import {
  arrayMove,
  SortableContext,
  sortableKeyboardCoordinates,
  useSortable,
  verticalListSortingStrategy,
} from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";
import { cloneDeep, isEqual } from "lodash-es";
import { GripVertical, ListOrdered, Loader2, Plus, X } from "lucide-react";
import {
  forwardRef,
  useCallback,
  useEffect,
  useId,
  useImperativeHandle,
  useMemo,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { router } from "@/app/router";
import {
  WORKSPACE_ROUTE_SQL_REVIEW_CREATE,
  WORKSPACE_ROUTE_SQL_REVIEW_DETAIL,
} from "@/app/router/handles";
import { EnvironmentLabel } from "@/components/EnvironmentLabel";
import { FeatureAttention } from "@/components/FeatureAttention";
import { FeatureBadge } from "@/components/FeatureBadge";
import { LearnMoreLink } from "@/components/LearnMoreLink";
import { PermissionGuard } from "@/components/PermissionGuard";
import { ResourceIdField } from "@/components/ResourceIdField";
import { RouterLink } from "@/components/RouterLink";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { ColorSwatchInput } from "@/components/ui/color-input";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import {
  FormField,
  FormFieldGroup,
  FormLabel,
  FormSection,
} from "@/components/ui/form";
import { IconButton } from "@/components/ui/icon-button";
import { Input } from "@/components/ui/input";
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { StickyActionFooter } from "@/components/ui/sticky-action-footer";
import { Switch } from "@/components/ui/switch";
import { TabScroller } from "@/components/ui/tab-scroller";
import { Tabs, TabsList, TabsPanel, TabsTrigger } from "@/components/ui/tabs";
import { useEnvironmentList } from "@/hooks/useAppState";
import { useUnsavedChangesGuard } from "@/hooks/useUnsavedChangesGuard";
import { displayRoleTitleFromList } from "@/lib/role";
import { cn } from "@/lib/utils";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import { getEmptyRolloutPolicy } from "@/stores/app/policy";
import { environmentNamePrefix } from "@/stores/modules/v1/common";
import { useSQLReviewStore } from "@/stores/sqlReview";
import {
  DEFAULT_ENVIRONMENT_COLOR,
  formatEnvironmentName,
  isValidEnvironmentName,
  PRESET_PROJECT_ROLES,
  PRESET_ROLES,
  PRESET_WORKSPACE_ROLES,
} from "@/types";
import type {
  Policy,
  RolloutPolicy,
} from "@/types/proto-es/v1/org_policy_service_pb";
import {
  PolicyResourceType,
  PolicySchema,
  PolicyType,
  RolloutPolicySchema,
} from "@/types/proto-es/v1/org_policy_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import type { Environment } from "@/types/v1/environment";
import { hasWorkspacePermissionV2, sqlReviewPolicySlug } from "@/utils";
import { sqlReviewV2Enabled } from "@/utils/featureGates";
import {
  getEnvironmentListKey,
  resolveSelectedEnvironmentId,
} from "./environmentSelection";

// ============================================================
// Toggle switch
// ============================================================
function ToggleSwitch({
  checked,
  disabled,
  ariaLabel,
  onChange,
}: {
  checked: boolean;
  disabled?: boolean;
  ariaLabel: string;
  onChange: (value: boolean) => void;
}) {
  return (
    <Switch
      disabled={disabled}
      checked={checked}
      size="md"
      aria-label={ariaLabel}
      onCheckedChange={onChange}
    />
  );
}

// ============================================================
// RolloutPolicyConfig
// ============================================================
function RolloutPolicyConfig({
  policy,
  onChange,
}: {
  policy: Policy;
  onChange: (policy: Policy) => void;
}) {
  const { t } = useTranslation();
  const roleList = useAppStore((state) => state.roleList);
  const hasCustomRoleFeature = useAppStore((s) =>
    s.hasFeature(PlanFeature.FEATURE_CUSTOM_ROLES)
  );
  const canUpdatePolicy = hasWorkspacePermissionV2("bb.policies.update");

  const rolloutPolicy: RolloutPolicy =
    policy.policy?.case === "rolloutPolicy"
      ? policy.policy.value
      : create(RolloutPolicySchema);
  const roleByName = useMemo(
    () => new Map(roleList.map((role) => [role.name, role])),
    [roleList]
  );
  const displayPolicyRoleTitle = useCallback(
    (name: string) => displayRoleTitleFromList(name, roleList),
    [roleList]
  );

  const update = (rp: RolloutPolicy) => {
    onChange({
      ...policy,
      policy: {
        case: "rolloutPolicy",
        value: rp,
      },
    });
  };

  const toggleAutomatic = (checked: boolean) => {
    update(
      create(RolloutPolicySchema, {
        ...rolloutPolicy,
        automatic: checked,
      })
    );
  };

  const removeRole = (role: string) => {
    update(
      create(RolloutPolicySchema, {
        ...rolloutPolicy,
        roles: rolloutPolicy.roles.filter((r) => r !== role),
      })
    );
  };

  const addRole = (role: string) => {
    if (rolloutPolicy.roles.includes(role)) return;
    update(
      create(RolloutPolicySchema, {
        ...rolloutPolicy,
        roles: [...rolloutPolicy.roles, role],
      })
    );
  };

  // Available roles grouped
  const availableRoles = useMemo(() => {
    const selected = new Set(rolloutPolicy.roles);
    const groups: {
      label: string;
      roles: { name: string; title: string }[];
    }[] = [];

    const wsRoles = PRESET_WORKSPACE_ROLES.map((name) => roleByName.get(name))
      .filter((r) => r && !selected.has(r.name))
      .map((r) => ({ name: r!.name, title: displayPolicyRoleTitle(r!.name) }));
    if (wsRoles.length > 0) {
      groups.push({ label: t("role.workspace-roles.self"), roles: wsRoles });
    }

    const projRoles = PRESET_PROJECT_ROLES.map((name) => roleByName.get(name))
      .filter((r) => r && !selected.has(r.name))
      .map((r) => ({ name: r!.name, title: displayPolicyRoleTitle(r!.name) }));
    if (projRoles.length > 0) {
      groups.push({ label: t("role.project-roles.self"), roles: projRoles });
    }

    if (hasCustomRoleFeature) {
      const customRoles = roleList
        .filter((r) => !PRESET_ROLES.includes(r.name) && !selected.has(r.name))
        .map((r) => ({ name: r.name, title: displayPolicyRoleTitle(r.name) }));
      if (customRoles.length > 0) {
        groups.push({
          label: t("role.custom-roles.self"),
          roles: customRoles,
        });
      }
    }

    return groups;
  }, [
    displayPolicyRoleTitle,
    hasCustomRoleFeature,
    roleByName,
    roleList,
    rolloutPolicy.roles,
    t,
  ]);

  return (
    <div className="flex flex-col items-start gap-y-2">
      <PermissionGuard permissions={["bb.policies.update"]} display="block">
        <div className="flex flex-col gap-y-2">
          {/* Role select */}
          <div className="flex flex-wrap items-center gap-2">
            {rolloutPolicy.roles.map((role) => (
              <span
                key={role}
                className="inline-flex h-7 items-center gap-x-1 rounded-xs bg-control-bg px-2 text-sm"
              >
                {displayPolicyRoleTitle(role)}
                {canUpdatePolicy && (
                  <IconButton
                    icon={X}
                    tooltip
                    aria-label={t("common.remove-target", {
                      name: displayPolicyRoleTitle(role),
                    })}
                    size="xs"
                    type="button"
                    onClick={() => removeRole(role)}
                  />
                )}
              </span>
            ))}
            {canUpdatePolicy && (
              <DropdownMenu>
                <DropdownMenuTrigger
                  render={
                    <Button appearance="outline" size="sm">
                      <Plus />
                      {t("common.add")}
                    </Button>
                  }
                />
                <DropdownMenuContent
                  align="start"
                  className="w-64 max-h-60 overflow-auto"
                >
                  {availableRoles.map((group) => (
                    <div key={group.label}>
                      <DropdownMenuLabel className="uppercase">
                        {group.label}
                      </DropdownMenuLabel>
                      {group.roles.map((role) => (
                        <DropdownMenuItem
                          key={role.name}
                          onClick={() => addRole(role.name)}
                        >
                          {role.title}
                        </DropdownMenuItem>
                      ))}
                    </div>
                  ))}
                  {availableRoles.length === 0 && (
                    <div className="px-3 py-2 text-sm text-control-placeholder">
                      {t("common.no-data")}
                    </div>
                  )}
                </DropdownMenuContent>
              </DropdownMenu>
            )}
          </div>

          {/* Auto rollout toggle */}
          <div className="w-full inline-flex items-start gap-x-2">
            <ToggleSwitch
              checked={rolloutPolicy.automatic}
              disabled={!canUpdatePolicy}
              ariaLabel={t("policy.rollout.auto")}
              onChange={toggleAutomatic}
            />
            <div className="flex flex-col">
              <span className="textlabel">{t("policy.rollout.auto")}</span>
              <div className="textinfolabel">
                {t("policy.rollout.auto-info")}
              </div>
            </div>
          </div>
        </div>
      </PermissionGuard>
    </div>
  );
}

// ============================================================
// SQLReviewSection
// ============================================================
interface SQLReviewSectionRef {
  save: () => Promise<void>;
  revert: () => void;
}

function SQLReviewSectionInner(
  {
    environmentId,
    onDirtyChange,
  }: { environmentId: string; onDirtyChange: (dirty: boolean) => void },
  ref: React.ForwardedRef<SQLReviewSectionRef>
) {
  const { t } = useTranslation();
  const reviewStore = useSQLReviewStore();
  const resourcePath = `${environmentNamePrefix}${environmentId}`;

  const canGetReviewConfig = hasWorkspacePermissionV2("bb.reviewConfigs.get");
  const canGetPolicy = hasWorkspacePermissionV2("bb.policies.get");
  const canUpdateReviewConfig = hasWorkspacePermissionV2(
    "bb.reviewConfigs.update"
  );
  const canUpdatePolicy = hasWorkspacePermissionV2("bb.policies.update");

  const reviewPolicyList = reviewStore.reviewPolicyList;

  const currentPolicy = useMemo(() => {
    return reviewPolicyList.find((p) => p.resources.includes(resourcePath));
  }, [reviewPolicyList, resourcePath]);

  const [pendingPolicy, setPendingPolicy] = useState(currentPolicy);
  const [enforce, setEnforce] = useState(currentPolicy?.enforce ?? false);

  useEffect(() => {
    setPendingPolicy(currentPolicy);
    setEnforce(currentPolicy?.enforce ?? false);
  }, [currentPolicy]);

  // Fetch the full review policy list and the current resource's policy on mount
  useEffect(() => {
    const store = useSQLReviewStore.getState();
    store.fetchReviewPolicyList();
    store.getOrFetchReviewPolicyByResource(resourcePath, true);
  }, [resourcePath]);

  const isDirty =
    enforce !== (currentPolicy?.enforce ?? false) ||
    !isEqual(pendingPolicy, currentPolicy);

  useEffect(() => {
    onDirtyChange(isDirty);
  }, [isDirty, onDirtyChange]);

  const saveSQLReview = useCallback(async () => {
    const store = useSQLReviewStore.getState();
    if (!isEqual(currentPolicy, pendingPolicy)) {
      if (currentPolicy) {
        await store.upsertReviewConfigTag({
          oldResources: [...currentPolicy.resources],
          newResources: currentPolicy.resources.filter(
            (r) => r !== resourcePath
          ),
          review: currentPolicy.id,
        });
      }
      if (pendingPolicy) {
        await store.upsertReviewConfigTag({
          oldResources: [...pendingPolicy.resources],
          newResources: [...pendingPolicy.resources, resourcePath],
          review: pendingPolicy.id,
        });
      }
    }
    if (pendingPolicy && pendingPolicy.enforce !== enforce) {
      await store.upsertReviewPolicy({
        id: pendingPolicy.id,
        enforce,
      });
    }
  }, [currentPolicy, pendingPolicy, enforce, resourcePath]);

  const revertSQLReview = useCallback(() => {
    setPendingPolicy(currentPolicy);
    setEnforce(currentPolicy?.enforce ?? false);
  }, [currentPolicy]);

  useImperativeHandle(
    ref,
    () => ({
      save: saveSQLReview,
      revert: revertSQLReview,
    }),
    [saveSQLReview, revertSQLReview]
  );

  if (!canGetReviewConfig || !canGetPolicy) return null;

  return (
    <div className="flex flex-col gap-y-2">
      <div className="flex items-center gap-x-2">
        <label className="font-medium">{t("sql-review.title")}</label>
      </div>
      <div>
        {pendingPolicy ? (
          <div className="inline-flex items-center gap-x-2">
            <ToggleSwitch
              checked={enforce}
              disabled={!canUpdateReviewConfig}
              ariaLabel={pendingPolicy.name}
              onChange={setEnforce}
            />
            <div className="flex items-center gap-x-1">
              <RouterLink
                to={{
                  name: WORKSPACE_ROUTE_SQL_REVIEW_DETAIL,
                  params: {
                    sqlReviewPolicySlug: sqlReviewPolicySlug(pendingPolicy),
                  },
                }}
                className="textlabel normal-link text-accent! cursor-pointer"
              >
                {pendingPolicy.name}
              </RouterLink>
              {canUpdatePolicy && (
                <IconButton
                  icon={X}
                  tooltip
                  aria-label={t("common.remove-target", {
                    name: pendingPolicy.name,
                  })}
                  size="xs"
                  type="button"
                  onClick={() => {
                    setPendingPolicy(undefined);
                    setEnforce(false);
                  }}
                />
              )}
            </div>
          </div>
        ) : (
          <DropdownMenu>
            <DropdownMenuTrigger
              render={
                <Button appearance="outline" disabled={!canUpdatePolicy}>
                  {t("sql-review.configure-policy")}
                </Button>
              }
            />
            <DropdownMenuContent
              align="start"
              className="w-80 max-h-60 overflow-auto"
            >
              {reviewPolicyList.length === 0 ? (
                <div className="px-3 py-2 text-sm text-control-placeholder">
                  {t("common.no-data")}
                </div>
              ) : (
                reviewPolicyList.map((review) => (
                  <DropdownMenuItem
                    key={review.id}
                    onClick={() => {
                      setPendingPolicy(review);
                      setEnforce(true);
                    }}
                  >
                    <span className="font-medium">{review.name}</span>
                  </DropdownMenuItem>
                ))
              )}
              <DropdownMenuSeparator />
              <DropdownMenuItem
                className="text-accent"
                onClick={() => {
                  router.push({
                    name: WORKSPACE_ROUTE_SQL_REVIEW_CREATE,
                    query: {
                      attachedResource: resourcePath,
                    },
                  });
                }}
              >
                <Plus className="w-4 h-4" />
                <span className="font-medium">{t("common.create")}</span>
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        )}
      </div>
    </div>
  );
}

const SQLReviewSection = forwardRef(SQLReviewSectionInner);

type EnvironmentDeleteTarget = {
  environment: Environment;
  workspace: string;
  trigger: HTMLElement;
};

function EnvironmentDeleteDialog({
  open,
  target,
  eligible,
  reloadRequired,
  onReloadRequired,
  onPendingChange,
  onClose,
  onDeleted,
  finalFocus,
}: {
  open: boolean;
  target: EnvironmentDeleteTarget;
  eligible: boolean;
  reloadRequired: boolean;
  onReloadRequired: () => void;
  onPendingChange: (pending: boolean) => void;
  onClose: () => void;
  onDeleted: () => void;
  finalFocus: () => HTMLElement | false;
}) {
  const { t } = useTranslation();
  const cancelRef = useRef<HTMLButtonElement>(null);
  const pendingRef = useRef(false);
  const [pending, setPending] = useState(false);
  const [acknowledged, setAcknowledged] = useState(false);
  const [deleteError, setDeleteError] = useState("");

  const lock = (busy: boolean) => {
    pendingRef.current = busy;
    setPending(busy);
    onPendingChange(busy);
  };

  const canDelete = eligible && !reloadRequired && acknowledged;

  const submit = async () => {
    if (!open || pendingRef.current || !canDelete) return;
    const store = useAppStore.getState();
    if (
      !store.hasWorkspacePermission("bb.settings.setEnvironment") ||
      store.workspaceResourceName() !== target.workspace ||
      store.environmentList.length <= 1 ||
      !store.environmentList.some(
        (env) =>
          env.name === target.environment.name &&
          env.title === target.environment.title
      )
    ) {
      setDeleteError(t("common.failed"));
      return;
    }
    lock(true);
    setDeleteError("");
    try {
      await store.deleteEnvironment(target.environment.name);
    } catch (error) {
      const { code, rawMessage } = ConnectError.from(error);
      if (
        code === Code.PermissionDenied ||
        code === Code.Unauthenticated ||
        code === Code.InvalidArgument ||
        code === Code.FailedPrecondition
      ) {
        setDeleteError(rawMessage.trim() || t("common.failed"));
      } else {
        onReloadRequired();
      }
      return;
    } finally {
      lock(false);
    }
    onDeleted();
  };

  const cancel = () => {
    if (!pendingRef.current) onClose();
  };
  const showEligibilityError = open && !pending && !eligible;

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) cancel();
      }}
    >
      <DialogContent
        className="w-[calc(100vw-2rem)] max-w-md"
        initialFocus={cancelRef}
        finalFocus={finalFocus}
        aria-busy={pending}
      >
        <DialogTitle>
          {t("common.delete")} '{target.environment.title}'?
        </DialogTitle>
        {reloadRequired ? (
          <DialogDescription render={<div />}>
            <Alert className="mt-4" variant="warning">
              {t("common.action-outcome-unknown")}
            </Alert>
          </DialogDescription>
        ) : showEligibilityError ? (
          <Alert className="mt-4" variant="error">
            {t("common.failed")}
          </Alert>
        ) : (
          <DialogDescription render={<div />}>
            <label className="flex items-start gap-2">
              <Checkbox
                checked={acknowledged}
                disabled={pending}
                onCheckedChange={setAcknowledged}
                className="mt-0.5"
              />
              {t("environment.delete-description")}
            </label>
          </DialogDescription>
        )}
        {deleteError && eligible && (
          <Alert className="mt-4" variant="error">
            {deleteError}
          </Alert>
        )}
        <DialogFooter>
          <Button
            ref={cancelRef}
            appearance="outline"
            disabled={pending}
            onClick={cancel}
          >
            {t("common.cancel")}
          </Button>
          <Button
            variant="destructive"
            disabled={!canDelete || pending}
            onClick={() => void submit()}
          >
            {pending && <Loader2 aria-hidden="true" className="animate-spin" />}
            {t("common.delete")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

// ============================================================
// EnvironmentDetail - detail panel for a single environment
// ============================================================
function EnvironmentDetail({
  environment,
  onDelete,
  onDirtyChange: onDetailDirtyChange,
  writesBlocked,
}: {
  environment: Environment;
  onDelete: (env: Environment, trigger: HTMLElement) => void;
  onDirtyChange: (dirty: boolean) => void;
  writesBlocked: boolean;
}) {
  const { t } = useTranslation();
  const refreshEnvironmentList = useAppStore(
    (state) => state.refreshEnvironmentList
  );

  const canEdit =
    hasWorkspacePermissionV2("bb.settings.setEnvironment") && !writesBlocked;
  const canGetPolicy = hasWorkspacePermissionV2("bb.policies.get");
  const nameInputId = useId();

  const sqlReviewRef = useRef<SQLReviewSectionRef>(null);

  // Local editing state
  const [editTitle, setEditTitle] = useState(environment.title);
  const [editColor, setEditColor] = useState(
    environment.color || DEFAULT_ENVIRONMENT_COLOR
  );
  const [editProtected, setEditProtected] = useState(
    environment.tags?.protected === "protected"
  );
  const [rolloutPolicy, setRolloutPolicy] = useState<Policy | null>(null);
  const [originalRolloutPolicy, setOriginalRolloutPolicy] =
    useState<Policy | null>(null);
  const [sqlReviewDirty, setSqlReviewDirty] = useState(false);

  const hasEnvironmentTiers = useAppStore((s) =>
    s.hasFeature(PlanFeature.FEATURE_ENVIRONMENT_TIERS)
  );

  const environmentList = useEnvironmentList();

  // Reset state when environment changes
  useEffect(() => {
    setEditTitle(environment.title);
    setEditColor(environment.color || DEFAULT_ENVIRONMENT_COLOR);
    setEditProtected(environment.tags?.protected === "protected");
  }, [environment.id, environment.title, environment.color, environment.tags]);

  // Fetch rollout policy
  useEffect(() => {
    const fetchPolicy = async () => {
      const envName = formatEnvironmentName(environment.id);
      const policy = await useAppStore
        .getState()
        .getOrFetchPolicyByParentAndType({
          parentPath: envName,
          policyType: PolicyType.ROLLOUT_POLICY,
        });
      const result =
        policy ??
        create(PolicySchema, {
          policy: {
            case: "rolloutPolicy",
            value: create(RolloutPolicySchema, {}),
          },
        });
      setRolloutPolicy(result);
      setOriginalRolloutPolicy(cloneDeep(result));
    };
    fetchPolicy();
  }, [environment.id]);

  const envChanged = useMemo(() => {
    return (
      editTitle !== environment.title ||
      editColor !== (environment.color || DEFAULT_ENVIRONMENT_COLOR) ||
      editProtected !== (environment.tags?.protected === "protected")
    );
  }, [editTitle, editColor, editProtected, environment]);

  const policyChanged = useMemo(() => {
    if (!rolloutPolicy || !originalRolloutPolicy) return false;
    return !isEqual(rolloutPolicy, originalRolloutPolicy);
  }, [rolloutPolicy, originalRolloutPolicy]);

  const hasChanges = envChanged || policyChanged || sqlReviewDirty;

  useEffect(() => {
    onDetailDirtyChange(hasChanges);
  }, [hasChanges, onDetailDirtyChange]);

  const revert = () => {
    setEditTitle(environment.title);
    setEditColor(environment.color || DEFAULT_ENVIRONMENT_COLOR);
    setEditProtected(environment.tags?.protected === "protected");
    if (originalRolloutPolicy) {
      setRolloutPolicy(cloneDeep(originalRolloutPolicy));
    }
    sqlReviewRef.current?.revert();
  };

  const save = async () => {
    if (!canEdit) return;
    // Check feature gate for production tier
    if (editProtected && !hasEnvironmentTiers) {
      return;
    }

    // Update environment if changed
    if (envChanged) {
      const newTags = { ...environment.tags };
      newTags.protected = editProtected ? "protected" : "unprotected";
      const updated = await useAppStore.getState().updateEnvironment({
        ...environment,
        title: editTitle,
        color: editColor,
        tags: newTags,
      });
      // Sync local state to the saved values so hasChanges becomes false
      setEditTitle(updated.title);
      setEditColor(updated.color || DEFAULT_ENVIRONMENT_COLOR);
      setEditProtected(updated.tags?.protected === "protected");
      await refreshEnvironmentList();
    }

    // Update rollout policy if changed
    if (policyChanged && rolloutPolicy) {
      await useAppStore.getState().upsertPolicy({
        parentPath: formatEnvironmentName(environment.id),
        policy: rolloutPolicy,
      });
      setOriginalRolloutPolicy(cloneDeep(rolloutPolicy));
    }

    // Save SQL review changes
    if (sqlReviewDirty) {
      await sqlReviewRef.current?.save();
      setSqlReviewDirty(false);
    }

    pushNotification({
      module: "bytebase",
      style: "SUCCESS",
      title: t("environment.successfully-updated-environment", {
        name: editTitle,
      }),
    });
  };

  const onColorChange = (color: string) => {
    if (!hasEnvironmentTiers) {
      return;
    }
    if (color.toUpperCase() === "#FFFFFF") {
      pushNotification({
        module: "bytebase",
        style: "WARN",
        title: t("common.warning"),
        description: "Invalid color",
      });
      setEditColor(DEFAULT_ENVIRONMENT_COLOR);
      return;
    }
    setEditColor(color);
  };

  const allowDelete = canEdit && environmentList.length > 1;

  return (
    <div className="flex flex-col h-full w-full">
      <div className="flex-1 px-4 pb-6 lg:px-6">
        <div className="divide-y divide-block-border">
          {/* General section */}
          <FormSection title={t("common.general")}>
            <FormFieldGroup className="max-w-xl">
              <FormField>
                <FormLabel htmlFor={nameInputId}>
                  {t("common.environment-name")}
                  <span className="text-error">*</span>
                </FormLabel>
                <div className="flex items-center gap-x-2">
                  <ColorSwatchInput
                    value={editColor}
                    disabled={!canEdit}
                    onChange={onColorChange}
                  />
                  <Input
                    id={nameInputId}
                    value={editTitle}
                    disabled={!canEdit}
                    onChange={(e) => setEditTitle(e.target.value)}
                  />
                </div>
                <ResourceIdField
                  value={environment.id}
                  resourceName={t("common.environment")}
                  readonly
                />
              </FormField>
            </FormFieldGroup>
          </FormSection>

          {/* Tier section */}
          <FormSection
            title={
              <span className="inline-flex items-center gap-x-1">
                {t("policy.environment-tier.name")}
                <FeatureBadge feature={PlanFeature.FEATURE_ENVIRONMENT_TIERS} />
              </span>
            }
            description={
              <>
                {t("policy.environment-tier.description", { newline: "\n" })}{" "}
                <LearnMoreLink href="https://docs.bytebase.com/change-database/environment-policy/overview/?source=console#environment-tier" />
              </>
            }
          >
            <FormFieldGroup className="max-w-xl">
              <label
                className={cn(
                  "inline-flex items-center gap-x-2",
                  canEdit && "cursor-pointer"
                )}
              >
                <Switch
                  checked={editProtected}
                  disabled={!canEdit}
                  onCheckedChange={(checked) => setEditProtected(checked)}
                />
                <span className="text-sm">
                  {t("policy.environment-tier.mark-env-as-production")}
                </span>
              </label>
              {editProtected && !hasEnvironmentTiers && (
                <FeatureAttention
                  feature={PlanFeature.FEATURE_ENVIRONMENT_TIERS}
                />
              )}
            </FormFieldGroup>
          </FormSection>

          {/* Rollout policy section */}
          {canGetPolicy && rolloutPolicy && (
            <FormSection
              title={
                <span className="flex items-baseline gap-x-2">
                  {t("policy.rollout.name")}
                  {policyChanged && (
                    <span className="textlabeltip">
                      {t("policy.rollout.tip")}
                    </span>
                  )}
                </span>
              }
              description={
                <>
                  {t("policy.rollout.info", {
                    permission: "bb.taskRuns.create",
                  })}{" "}
                  <LearnMoreLink href="https://docs.bytebase.com/change-database/environment-policy/rollout-policy/?source=console" />
                </>
              }
            >
              <div className="max-w-xl">
                <RolloutPolicyConfig
                  policy={rolloutPolicy}
                  onChange={setRolloutPolicy}
                />
              </div>
            </FormSection>
          )}

          {/* The v1 review policy goes away with SQL Review V2. */}
          {!sqlReviewV2Enabled() && (
            <div className="py-6">
              <SQLReviewSection
                ref={sqlReviewRef}
                environmentId={environment.id}
                onDirtyChange={setSqlReviewDirty}
              />
            </div>
          )}

          {/* Danger zone */}
          {allowDelete && (
            <FormSection
              title={t("common.danger-zone")}
              description={t("environment.delete-description")}
            >
              <div className="max-w-xl">
                <Button
                  variant="destructive"
                  appearance="outline"
                  onClick={(event) =>
                    onDelete(environment, event.currentTarget)
                  }
                >
                  {t("common.delete")}
                </Button>
              </div>
            </FormSection>
          )}
        </div>
      </div>

      {/* Sticky bottom buttons */}
      {canEdit && hasChanges && (
        <StickyActionFooter
          left={
            <Button appearance="outline" onClick={revert}>
              {t("common.cancel")}
            </Button>
          }
          right={<Button onClick={save}>{t("common.update")}</Button>}
        />
      )}
    </div>
  );
}

// ============================================================
// CreateDrawer
// ============================================================
function CreateSheet({
  open,
  onClose,
  onCreate,
}: {
  open: boolean;
  onClose: () => void;
  onCreate: (params: {
    environment: Partial<Environment>;
    rolloutPolicy: Policy;
  }) => void;
}) {
  const { t } = useTranslation();

  const hasEnvironmentTiers = useAppStore((s) =>
    s.hasFeature(PlanFeature.FEATURE_ENVIRONMENT_TIERS)
  );

  const [title, setTitle] = useState("");
  const [color, setColor] = useState(DEFAULT_ENVIRONMENT_COLOR);
  const [isProtected, setIsProtected] = useState(false);
  const [rolloutPolicy, setRolloutPolicy] = useState<Policy>(
    getEmptyRolloutPolicy("", PolicyResourceType.ENVIRONMENT)
  );
  const [resourceId, setResourceId] = useState("");
  const [resourceIdValid, setResourceIdValid] = useState(false);

  // Reset form state whenever the Sheet is (re)opened. Sheet is always mounted
  // so useState initializers only run on first mount.
  useEffect(() => {
    if (!open) return;
    setTitle("");
    setColor(DEFAULT_ENVIRONMENT_COLOR);
    setIsProtected(false);
    setRolloutPolicy(getEmptyRolloutPolicy("", PolicyResourceType.ENVIRONMENT));
    setResourceId("");
    setResourceIdValid(false);
  }, [open]);

  const canCreate = useMemo(() => {
    return title.trim().length > 0 && resourceId.length > 0 && resourceIdValid;
  }, [title, resourceId, resourceIdValid]);

  const handleCreate = () => {
    if (!canCreate) return;
    if (isProtected && !hasEnvironmentTiers) return;

    const tags: Record<string, string> = {};
    tags.protected = isProtected ? "protected" : "unprotected";

    onCreate({
      environment: {
        id: resourceId,
        title: title.trim(),
        color,
        tags,
        order: 0,
      },
      rolloutPolicy,
    });
  };

  const validateResourceId = useCallback(
    async (id: string) => {
      const env = useAppStore
        .getState()
        .getEnvironmentByName(`${environmentNamePrefix}${id}`, false);
      if (isValidEnvironmentName(env.name)) {
        return [
          {
            type: "error" as const,
            message: t("resource-id.validation.duplicated", {
              resource: t("common.environment"),
            }),
          },
        ];
      }
      return [];
    },
    [t]
  );

  const onColorChange = (newColor: string) => {
    if (newColor.toUpperCase() === "#FFFFFF") {
      pushNotification({
        module: "bytebase",
        style: "WARN",
        title: t("common.warning"),
        description: "Invalid color",
      });
      setColor(DEFAULT_ENVIRONMENT_COLOR);
      return;
    }
    setColor(newColor);
  };

  return (
    <Sheet open={open} onOpenChange={(next) => !next && onClose()}>
      <SheetContent width="standard">
        <SheetHeader>
          <SheetTitle>{t("common.environment")}</SheetTitle>
        </SheetHeader>

        <SheetBody className="gap-y-6 has-[>[role=alert]]:gap-y-4">
          <div className="flex flex-col gap-y-6">
            {/* Name */}
            <FormField
              title={
                <span className="flex items-center gap-x-2">
                  <ColorSwatchInput
                    value={color}
                    onChange={onColorChange}
                    className={cn("size-6", "cursor-pointer")}
                  />
                  <span>
                    {t("common.environment-name")}
                    <span className="ml-0.5 text-error">*</span>
                  </span>
                </span>
              }
            >
              <Input
                value={title}
                onChange={(e) => setTitle(e.target.value)}
                autoFocus
              />
              <ResourceIdField
                value={resourceId}
                resourceName={t("common.environment")}
                resourceTitle={title}
                validate={validateResourceId}
                onChange={setResourceId}
                onValidationChange={setResourceIdValid}
              />
            </FormField>

            {/* Tier */}
            <FormField
              title={
                <span className="inline-flex items-center gap-x-1">
                  {t("policy.environment-tier.name")}
                  <FeatureBadge
                    feature={PlanFeature.FEATURE_ENVIRONMENT_TIERS}
                  />
                </span>
              }
              description={
                <>
                  {t("policy.environment-tier.description", { newline: "\n" })}{" "}
                  <LearnMoreLink href="https://docs.bytebase.com/change-database/environment-policy/overview/?source=console#environment-tier" />
                </>
              }
            >
              <label className="inline-flex items-center gap-x-2 cursor-pointer">
                <Switch
                  checked={isProtected}
                  onCheckedChange={(checked) => setIsProtected(checked)}
                />
                <span className="text-sm">
                  {t("policy.environment-tier.mark-env-as-production")}
                </span>
              </label>
            </FormField>
          </div>
          {isProtected && !hasEnvironmentTiers && (
            <FeatureAttention feature={PlanFeature.FEATURE_ENVIRONMENT_TIERS} />
          )}

          {/* Rollout Policy */}
          <FormField
            title={<>{t("policy.rollout.name")}</>}
            description={
              <>
                {t("policy.rollout.info", {
                  permission: "bb.taskRuns.create",
                })}{" "}
                <LearnMoreLink href="https://docs.bytebase.com/change-database/environment-policy/rollout-policy/?source=console" />
              </>
            }
          >
            <RolloutPolicyConfig
              policy={rolloutPolicy}
              onChange={setRolloutPolicy}
            />
          </FormField>
        </SheetBody>

        <SheetFooter>
          <Button appearance="outline" onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button disabled={!canCreate} onClick={handleCreate}>
            {t("common.create")}
          </Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  );
}

// ============================================================
// ReorderSheet
// ============================================================
function SortableEnvironmentRow({
  env,
  index,
}: {
  env: Environment;
  index: number;
}) {
  const { t } = useTranslation();
  const {
    attributes,
    listeners,
    setNodeRef,
    transform,
    transition,
    isDragging,
  } = useSortable({ id: env.id });

  const style = {
    transform: CSS.Transform.toString(transform),
    transition,
    opacity: isDragging ? 0.5 : undefined,
  };

  return (
    <div
      ref={setNodeRef}
      style={style}
      className={cn(
        "flex items-center justify-between p-2 rounded-xs border border-transparent",
        !isDragging && "hover:bg-control-bg"
      )}
    >
      <div className="flex items-center gap-x-2">
        <span className="textinfo">{index + 1}.</span>
        <EnvironmentLabel environment={env} />
      </div>
      <IconButton
        icon={GripVertical}
        tooltip
        type="button"
        className="cursor-grab active:cursor-grabbing touch-none"
        aria-label={t("common.reorder-target", { name: env.title })}
        {...attributes}
        {...listeners}
      />
    </div>
  );
}

// Outer wrapper — captures a snapshot of `environments` at open time and
// keeps it stable for the lifetime of the opened sheet. The inner
// `ReorderSheetInner` is keyed by an open counter so it remounts fresh
// every time the Sheet opens (re-initializing its `list` state from the
// snapshot), but does NOT reset mid-session when the parent's
// `environments` prop gets a new reference on every render. A naive
// `useEffect([open, environments])` reset would clobber the user's drag
// reorder the instant the parent re-renders, which was the previous bug.
function ReorderSheet({
  open,
  environments,
  onClose,
  onConfirm,
}: {
  open: boolean;
  environments: Environment[];
  onClose: () => void;
  onConfirm: (reordered: Environment[]) => void;
}) {
  // Counter bumps each time the Sheet transitions from closed → open,
  // forcing the inner component to remount with a fresh list snapshot.
  const [openCount, setOpenCount] = useState(0);
  const prevOpenRef = useRef(false);
  useEffect(() => {
    if (open && !prevOpenRef.current) {
      setOpenCount((c) => c + 1);
    }
    prevOpenRef.current = open;
  }, [open]);

  // Snapshot the environments at the moment we decided to open. This
  // closes over a stable array reference for the session.
  const snapshotRef = useRef(environments);
  if (open && !prevOpenRef.current) {
    snapshotRef.current = environments;
  }
  // After the initial open transition we keep refreshing the snapshot
  // while open remains true so list-item metadata (titles, colors) stays
  // current. But we never mutate the *order* mid-session.
  const snapshot = open ? environments : snapshotRef.current;

  return (
    <Sheet open={open} onOpenChange={(next) => !next && onClose()}>
      <SheetContent width="narrow">
        <ReorderSheetInner
          key={openCount}
          environments={snapshot}
          onClose={onClose}
          onConfirm={onConfirm}
        />
      </SheetContent>
    </Sheet>
  );
}

function ReorderSheetInner({
  environments,
  onClose,
  onConfirm,
}: {
  environments: Environment[];
  onClose: () => void;
  onConfirm: (reordered: Environment[]) => void;
}) {
  const { t } = useTranslation();
  // Initialize once at mount from the snapshot passed in. The outer
  // wrapper remounts this component on each open, so this initializer
  // always sees the correct starting order.
  const [list, setList] = useState<Environment[]>(() => [...environments]);

  // dnd-kit sensors — Pointer handles mouse/touch, Keyboard enables
  // Tab+Space/Arrow accessible reordering.
  const sensors = useSensors(
    useSensor(PointerSensor, {
      // Small activation distance prevents click-vs-drag ambiguity on
      // the grip handle while still feeling responsive.
      activationConstraint: { distance: 4 },
    }),
    useSensor(KeyboardSensor, {
      coordinateGetter: sortableKeyboardCoordinates,
    })
  );

  // Compare against the initial order captured at mount, not against the
  // live `environments` prop (which may change reference on every parent
  // render).
  const initialOrderRef = useRef(environments.map((e) => e.id));
  const orderChanged = useMemo(() => {
    if (list.length !== initialOrderRef.current.length) return true;
    for (let i = 0; i < list.length; i++) {
      if (list[i].id !== initialOrderRef.current[i]) return true;
    }
    return false;
  }, [list]);

  const handleDragEnd = (event: DragEndEvent) => {
    const { active, over } = event;
    if (!over || active.id === over.id) return;
    setList((prev) => {
      const oldIndex = prev.findIndex((e) => e.id === active.id);
      const newIndex = prev.findIndex((e) => e.id === over.id);
      if (oldIndex < 0 || newIndex < 0) return prev;
      return arrayMove(prev, oldIndex, newIndex);
    });
  };

  return (
    <>
      <SheetHeader>
        <SheetTitle>{t("environment.reorder")}</SheetTitle>
      </SheetHeader>

      <SheetBody>
        <DndContext
          sensors={sensors}
          collisionDetection={closestCenter}
          onDragEnd={handleDragEnd}
        >
          <SortableContext
            items={list.map((e) => e.id)}
            strategy={verticalListSortingStrategy}
          >
            <div className="flex flex-col gap-y-1">
              {list.map((env, index) => (
                <SortableEnvironmentRow key={env.id} env={env} index={index} />
              ))}
            </div>
          </SortableContext>
        </DndContext>
      </SheetBody>

      <SheetFooter>
        <Button appearance="outline" onClick={onClose}>
          {t("common.cancel")}
        </Button>
        <Button disabled={!orderChanged} onClick={() => onConfirm(list)}>
          {t("common.update")}
        </Button>
      </SheetFooter>
    </>
  );
}

// ============================================================
// Main Page
// ============================================================
export function EnvironmentsPage() {
  const { t } = useTranslation();
  const refreshEnvironmentList = useAppStore(
    (state) => state.refreshEnvironmentList
  );

  const environmentList = useEnvironmentList();
  const environmentListKey = getEnvironmentListKey(environmentList);

  const [selectedId, setSelectedId] = useState("");
  const [showCreate, setShowCreate] = useState(false);
  const [showReorder, setShowReorder] = useState(false);
  const [detailDirty, setDetailDirty] = useState(false);
  const [deleteReview, setDeleteReview] = useState<{
    target: EnvironmentDeleteTarget;
    key: number;
    open: boolean;
  }>();
  const deletePending = useRef(false);
  const [deleteBusy, setDeleteBusy] = useState(false);
  const [reloadRequired, setReloadRequired] = useState(false);
  const tabRefs = useRef(new Map<string, HTMLElement>());
  const detailDirtyRef = useRef(false);
  // Keep ref in sync so event handlers always see the latest value
  detailDirtyRef.current = detailDirty;

  const canEdit = hasWorkspacePermissionV2("bb.settings.setEnvironment");
  const workspace = useAppStore((state) => state.workspaceResourceName());
  const closeDeleteReview = useCallback(() => {
    setDeleteReview((review) =>
      review?.open ? { ...review, open: false } : review
    );
  }, []);

  useEffect(() => {
    void useAppStore.getState().fetchEnvironments();
  }, []);

  // Select from hash or default to first
  useEffect(() => {
    const hash = window.location.hash.slice(1);
    setSelectedId((currentId) =>
      resolveSelectedEnvironmentId({
        currentId,
        environmentList,
        hash,
      })
    );
  }, [environmentListKey]);

  // Listen for hash changes
  useEffect(() => {
    const onHashChange = () => {
      if (deletePending.current) return;
      const hash = window.location.hash.slice(1);
      if (hash && environmentList.find((e) => e.id === hash)) {
        if (detailDirtyRef.current) {
          if (!window.confirm(t("common.leave-without-saving"))) {
            return;
          }
        }
        closeDeleteReview();
        setSelectedId(hash);
        setDetailDirty(false);
      }
    };
    window.addEventListener("hashchange", onHashChange);
    return () => window.removeEventListener("hashchange", onHashChange);
  }, [closeDeleteReview, environmentListKey, t]);

  useEffect(() => {
    const unregister = router.beforeEach((_to, _from, next, options) => {
      if (deletePending.current) {
        next(false);
        options?.reset?.();
        return;
      }
      next();
    });
    const beforeUnload = (event: BeforeUnloadEvent) => {
      if (!deletePending.current) return;
      event.preventDefault();
      event.returnValue = "";
    };
    window.addEventListener("beforeunload", beforeUnload);
    return () => {
      unregister();
      window.removeEventListener("beforeunload", beforeUnload);
    };
  }, []);

  // Guard browser refresh/close + in-app router navigation for edits.
  useUnsavedChangesGuard(detailDirty);

  const selectTab = (id: string) => {
    if (deletePending.current || id === selectedId) return;
    if (detailDirty) {
      if (!window.confirm(t("common.leave-without-saving"))) {
        return;
      }
    }
    closeDeleteReview();
    setDetailDirty(false);
    navigateToTab(id);
  };

  const navigateToTab = (id: string) => {
    setSelectedId(id);
    const currentRoute = router.currentRoute.value;
    router.replace({
      name: currentRoute.name ?? undefined,
      hash: `#${id}`,
    });
  };

  const handleCreate = async (params: {
    environment: Partial<Environment>;
    rolloutPolicy: Policy;
  }) => {
    if (deletePending.current || reloadRequired) return;
    const { environment, rolloutPolicy } = params;
    const DEFAULT_POLICY = getEmptyRolloutPolicy(
      "",
      PolicyResourceType.ENVIRONMENT
    );
    const createdEnvironment = await useAppStore.getState().createEnvironment({
      id: environment.id,
      title: environment.title,
      order: environmentList.length,
      color: environment.color,
      tags: environment.tags,
    });

    const isCustomized = !isEqual(rolloutPolicy, DEFAULT_POLICY);
    if (isCustomized) {
      await useAppStore.getState().upsertPolicy({
        parentPath: `${environmentNamePrefix}${createdEnvironment.id}`,
        policy: rolloutPolicy,
      });
    }

    setShowCreate(false);
    await refreshEnvironmentList();
    selectTab(createdEnvironment.id);
  };

  const openDeleteReview = (environment: Environment, trigger: HTMLElement) => {
    if (deletePending.current || reloadRequired) return;
    setDeleteReview((previous) => ({
      target: { environment, trigger, workspace },
      key: (previous?.key ?? 0) + 1,
      open: true,
    }));
  };

  const handleDeleted = (target: EnvironmentDeleteTarget) => {
    closeDeleteReview();
    pushNotification({
      module: "bytebase",
      style: "SUCCESS",
      title: t("common.deleted"),
    });
    const remaining = useAppStore
      .getState()
      .environmentList.find(
        (environment) => environment.name !== target.environment.name
      );
    setDetailDirty(false);
    if (remaining) {
      navigateToTab(remaining.id);
    }
  };

  const handleReorder = async (reordered: Environment[]) => {
    if (deletePending.current || reloadRequired) return;
    await useAppStore.getState().reorderEnvironmentList(reordered);
    await refreshEnvironmentList();
    setShowReorder(false);
    pushNotification({
      module: "bytebase",
      style: "SUCCESS",
      title: t("common.updated"),
    });
  };

  return (
    <div className="pt-4 w-full h-full flex flex-col gap-4">
      {reloadRequired && !deleteReview?.open && (
        <Alert variant="warning">{t("common.action-outcome-unknown")}</Alert>
      )}
      <Tabs
        value={selectedId}
        onValueChange={(v) => selectTab(v as string)}
        className="flex-1 flex flex-col overflow-hidden"
      >
        <div className="flex min-w-0 shrink-0 flex-col-reverse gap-1 border-b border-control-border px-4 sm:flex-row sm:items-center sm:gap-4 lg:px-6">
          <TabScroller className="sm:flex-1">
            <TabsList className="w-max min-w-full gap-x-3 border-b-0">
              {environmentList.map((env, index) => (
                <TabsTrigger
                  key={env.id}
                  value={env.id}
                  className="shrink-0 min-h-9 px-1.5 py-1.5 whitespace-nowrap aria-selected:after:bottom-0"
                  ref={(node) => {
                    if (node) tabRefs.current.set(env.id, node);
                    else tabRefs.current.delete(env.id);
                  }}
                >
                  <span className="opacity-60 mr-1">{index + 1}.</span>
                  <EnvironmentLabel environment={env} />
                </TabsTrigger>
              ))}
            </TabsList>
          </TabScroller>
          <PermissionGuard permissions={["bb.settings.setEnvironment"]}>
            <div className="flex shrink-0 items-center justify-end gap-2 sm:pb-1">
              <Button
                appearance="outline"
                disabled={
                  !canEdit ||
                  environmentList.length <= 1 ||
                  deleteBusy ||
                  reloadRequired
                }
                onClick={() => setShowReorder(true)}
              >
                <ListOrdered />
                {t("common.reorder")}
              </Button>
              <Button
                disabled={!canEdit || deleteBusy || reloadRequired}
                onClick={() => setShowCreate(true)}
              >
                <Plus />
                {t("common.create")}
              </Button>
            </div>
          </PermissionGuard>
        </div>

        {/* Tab content */}
        {environmentList.map((env) => (
          <TabsPanel
            key={env.id}
            value={env.id}
            className="flex-1 overflow-auto"
            keepMounted={false}
          >
            <EnvironmentDetail
              environment={env}
              onDelete={openDeleteReview}
              onDirtyChange={setDetailDirty}
              writesBlocked={deleteBusy || reloadRequired}
            />
          </TabsPanel>
        ))}
      </Tabs>

      {deleteReview && (
        <EnvironmentDeleteDialog
          key={deleteReview.key}
          open={deleteReview.open}
          target={deleteReview.target}
          eligible={
            canEdit &&
            environmentList.length > 1 &&
            workspace === deleteReview.target.workspace &&
            selectedId === deleteReview.target.environment.id &&
            environmentList.some(
              (env) =>
                env.name === deleteReview.target.environment.name &&
                env.title === deleteReview.target.environment.title
            )
          }
          reloadRequired={reloadRequired}
          onReloadRequired={() => setReloadRequired(true)}
          onPendingChange={(pending) => {
            deletePending.current = pending;
            setDeleteBusy(pending);
          }}
          onClose={closeDeleteReview}
          onDeleted={() => handleDeleted(deleteReview.target)}
          finalFocus={() =>
            deleteReview.target.trigger.isConnected
              ? deleteReview.target.trigger
              : (tabRefs.current.get(selectedId) ?? false)
          }
        />
      )}

      {/* Create sheet */}
      <CreateSheet
        open={showCreate}
        onClose={() => setShowCreate(false)}
        onCreate={handleCreate}
      />

      {/* Reorder sheet */}
      <ReorderSheet
        open={showReorder}
        environments={environmentList}
        onClose={() => setShowReorder(false)}
        onConfirm={handleReorder}
      />
    </div>
  );
}
