import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { cloneDeep, sortBy, uniq } from "lodash-es";
import { Eye, Pencil, Plus, Trash2, X } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { FeatureAttention } from "@/components/FeatureAttention";
import { FeatureBadge } from "@/components/FeatureBadge";
import { LearnMoreLink } from "@/components/LearnMoreLink";
import { PermissionGuard } from "@/components/PermissionGuard";
import {
  ResourceIdField,
  type ResourceIdFieldRef,
} from "@/components/ResourceIdField";
import { RoleSelect } from "@/components/RoleSelect";
import { Alert, AlertActions } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ConfirmationPopover } from "@/components/ui/confirmation-popover";
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import { EllipsisText } from "@/components/ui/ellipsis-text";
import {
  FormCharacterCount,
  FormError,
  FormField,
  FormFieldFeedback,
  FormFieldGroup,
  FormLabel,
  FormTitle,
} from "@/components/ui/form";
import { IconButton } from "@/components/ui/icon-button";
import { Input } from "@/components/ui/input";
import { SearchInput } from "@/components/ui/search-input";
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Textarea } from "@/components/ui/textarea";
import {
  WorkspacePageInfo,
  WorkspacePageLayout,
  WorkspacePageToolbar,
} from "@/components/WorkspacePageLayout";
import {
  displayRoleDescriptionFromList,
  displayRoleTitleFromList,
} from "@/lib/role";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import { roleNamePrefix } from "@/stores/modules/v1/common";
import {
  BASIC_WORKSPACE_PERMISSIONS,
  PERMISSIONS,
  PRESET_ROLES,
} from "@/types";
import type { Role } from "@/types/proto-es/v1/role_service_pb";
import { RoleSchema } from "@/types/proto-es/v1/role_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import {
  extractRoleResourceName,
  hasWorkspacePermissionV2,
  isCustomRole,
} from "@/utils";
import { extractGrpcErrorMessage, getErrorCode } from "@/utils/connect";

// ============================================================
// PermissionTransfer
// ============================================================

function PermissionTransfer({
  value,
  onChange,
  disabled,
}: {
  value: string[];
  onChange: (permissions: string[]) => void;
  disabled: boolean;
}) {
  const { t } = useTranslation();
  const [sourceFilter, setSourceFilter] = useState("");

  const allPermissions = useMemo(
    () => [...PERMISSIONS].sort((a, b) => a.localeCompare(b)),
    []
  );

  const valueSet = useMemo(() => new Set(value), [value]);

  const sourceItems = useMemo(() => {
    const items = allPermissions.filter((p) => !valueSet.has(p));
    if (!sourceFilter.trim()) return items;
    const kw = sourceFilter.trim().toLowerCase();
    return items.filter((p) => p.toLowerCase().includes(kw));
  }, [allPermissions, valueSet, sourceFilter]);

  const totalSourceCount = allPermissions.length - value.length;

  const selectItem = (p: string) => {
    if (disabled) return;
    onChange(uniq([...value, p]));
  };

  const removeItem = (p: string) => {
    if (disabled) return;
    onChange(value.filter((v) => v !== p));
  };

  const selectAll = () => {
    if (disabled) return;
    onChange(uniq([...value, ...sourceItems]));
    setSourceFilter("");
  };

  const clearAll = () => {
    if (disabled) return;
    onChange([]);
  };

  return (
    <div className="flex h-[28rem] border rounded-sm overflow-hidden">
      {/* Source */}
      <div className="flex-1 flex flex-col border-r min-w-0">
        <div className="flex items-center gap-x-2 px-3 py-2 border-b">
          <Button
            appearance="secondary"
            size="md"
            type="button"
            className="h-auto px-1.5 py-0.5 text-sm text-main hover:text-accent disabled:opacity-50"
            disabled={disabled || sourceItems.length === 0}
            onClick={selectAll}
          >
            {t("common.select-all")}
          </Button>
          <span className="text-xs text-control-light">
            {t("common.total-n-items", { n: totalSourceCount })}
          </span>
        </div>
        <div className="px-3 py-2 border-b">
          <SearchInput
            placeholder={t("common.search")}
            value={sourceFilter}
            onChange={(e) => setSourceFilter(e.target.value)}
            className="h-8"
            wrapperClassName="flex-none"
            disabled={disabled}
          />
        </div>
        <div className="flex-1 overflow-auto">
          {sourceItems.map((p) => (
            <div
              key={p}
              className={`group flex items-center justify-between px-3 py-1.5 text-sm hover:bg-control-bg/50 ${disabled ? "opacity-50 cursor-not-allowed" : "cursor-pointer"}`}
              onClick={() => selectItem(p)}
            >
              <span className="truncate">{p}</span>
              {!disabled && (
                <Plus className="h-3.5 w-3.5 shrink-0 text-control-light opacity-0 group-hover:opacity-100 group-hover:text-accent" />
              )}
            </div>
          ))}
        </div>
      </div>

      {/* Target */}
      <div className="flex-1 flex flex-col min-w-0">
        <div className="flex items-center gap-x-2 px-3 py-2 border-b">
          <Button
            appearance="secondary"
            size="md"
            type="button"
            className="h-auto px-1.5 py-0.5 text-sm text-main hover:text-accent disabled:opacity-50"
            disabled={disabled || value.length === 0}
            onClick={clearAll}
          >
            {t("common.clear")}
          </Button>
          <span className="text-xs text-control-light">
            {t("common.n-items-selected", { n: value.length })}
          </span>
        </div>
        <div className="flex-1 overflow-auto">
          {[...value]
            .sort((a, b) => a.localeCompare(b))
            .map((p) => (
              <div
                key={p}
                className={`group flex items-center justify-between px-3 py-1.5 text-sm hover:bg-control-bg/50 ${disabled ? "opacity-50 cursor-not-allowed" : "cursor-pointer"}`}
                onClick={() => removeItem(p)}
              >
                <span className="truncate">{p}</span>
                {!disabled && (
                  <X className="h-3.5 w-3.5 shrink-0 text-control-light opacity-0 group-hover:opacity-100 group-hover:text-error" />
                )}
              </div>
            ))}
        </div>
      </div>
    </div>
  );
}

// ============================================================
// ImportPermissionModal
// ============================================================

function ImportPermissionModal({
  onCancel,
  onImport,
}: {
  onCancel: () => void;
  onImport: (permissions: string[]) => void;
}) {
  const { t } = useTranslation();
  const roleList = useAppStore((state) => state.roleList);
  const [selectedRoleName, setSelectedRoleName] = useState<string>("");

  const selectedRole = useMemo(
    () => roleList.find((r) => r.name === selectedRoleName),
    [roleList, selectedRoleName]
  );

  const permissions = selectedRole?.permissions ?? [];

  return (
    <Dialog open onOpenChange={(nextOpen) => !nextOpen && onCancel()}>
      <DialogContent className="w-[28rem] max-w-[calc(100vw-2rem)] p-6">
        <DialogTitle>{t("role.import-from-role")}</DialogTitle>

        <div className="mt-4 flex flex-col gap-y-3">
          <div>
            <label className="textlabel mb-1 block">
              {t("role.select-role")}
            </label>
            <RoleSelect
              value={selectedRoleName ? [selectedRoleName] : []}
              onChange={(roles) => setSelectedRoleName(roles[0] ?? "")}
              multiple={false}
            />
          </div>

          {selectedRole && (
            <>
              <p className="textinfolabel">
                {displayRoleDescriptionFromList(selectedRole.name, roleList)}
              </p>
              <div>
                <label className="textlabel mb-1 block">
                  {t("common.permissions")} ({permissions.length})
                </label>
                <div className="max-h-40 overflow-auto border rounded-sm p-2">
                  {permissions.map((p) => (
                    <p key={p} className="text-sm leading-5">
                      {p}
                    </p>
                  ))}
                </div>
              </div>
            </>
          )}

          <div className="flex justify-end gap-x-2 mt-2">
            <Button appearance="outline" onClick={onCancel}>
              {t("common.cancel")}
            </Button>
            <Button
              disabled={!selectedRole}
              onClick={() => onImport(permissions)}
            >
              {t("common.import")}
            </Button>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}

// ============================================================
// DeleteConfirmModal
// ============================================================

function DeleteConfirmModal({
  roleName,
  occupiedResources,
  onConfirm,
  onCancel,
  anchor,
}: {
  roleName: string;
  occupiedResources: string[];
  onConfirm: () => Promise<void | boolean>;
  onCancel: () => void;
  anchor: HTMLElement | null;
}) {
  const { t } = useTranslation();
  const roleList = useAppStore((state) => state.roleList);
  const canDelete = occupiedResources.length === 0;
  const roleTitle = displayRoleTitleFromList(roleName, roleList);

  if (canDelete) {
    return (
      <ConfirmationPopover
        failureTitle={t("common.failed")}
        open
        onOpenChange={(open) => !open && onCancel()}
        anchor={anchor}
        finalFocus={anchor ? { current: anchor } : undefined}
        title={t("resource.delete-warning", { name: roleTitle })}
        confirmLabel={t("common.delete")}
        onConfirm={onConfirm}
      />
    );
  }

  return (
    <Dialog open onOpenChange={(nextOpen) => !nextOpen && onCancel()}>
      <DialogContent>
        <DialogTitle>
          {t("common.delete")} - {roleTitle}
        </DialogTitle>

        {occupiedResources.length > 0 ? (
          <div className="mt-4">
            <Alert
              variant="warning"
              description={
                <>
                  <p className="mb-2">
                    {t("resource.delete-warning-with-resources", {
                      name: roleTitle,
                    })}
                  </p>
                  <ul className="list-disc pl-4 text-sm">
                    {occupiedResources.map((r) => (
                      <li key={r}>{r}</li>
                    ))}
                  </ul>
                  <p className="mt-2">{t("resource.delete-warning-retry")}</p>
                </>
              }
            />
          </div>
        ) : (
          <p className="mt-2 text-sm text-control-light">
            {t("resource.delete-warning", {
              name: roleTitle,
            })}
          </p>
        )}

        <div className="mt-4 flex justify-end gap-x-2">
          <Button appearance="outline" onClick={onCancel}>
            {t("common.cancel")}
          </Button>
          {canDelete && (
            <Button variant="destructive" onClick={onConfirm}>
              {t("common.delete")}
            </Button>
          )}
        </div>
      </DialogContent>
    </Dialog>
  );
}

// ============================================================
// RoleDrawer
// ============================================================

function RoleSheet({
  open,
  role,
  mode,
  hasCustomRoleFeature,
  onClose,
  onShowFeatureModal,
}: {
  open: boolean;
  role: Role | undefined;
  mode: "ADD" | "EDIT";
  hasCustomRoleFeature: boolean;
  onClose: () => void;
  onShowFeatureModal: () => void;
}) {
  const { t } = useTranslation();
  const upsertRole = useAppStore((state) => state.upsertRole);
  const roleList = useAppStore((state) => state.roleList);

  const titleLimit = 200;
  const descriptionLimit = 1000;
  const [titleTouched, setTitleTouched] = useState(false);
  const [editRole, setEditRole] = useState<Role>(
    create(RoleSchema, { permissions: [...BASIC_WORKSPACE_PERMISSIONS] })
  );
  const [dirty, setDirty] = useState(false);
  const [loading, setLoading] = useState(false);
  const [showImportModal, setShowImportModal] = useState(false);
  const [resourceId, setResourceId] = useState("");
  const [resourceIdValid, setResourceIdValid] = useState(true);
  const resourceIdFieldRef = useRef<ResourceIdFieldRef>(null);

  const isBuiltin = useMemo(
    () => (editRole.name ? !isCustomRole(editRole.name) : false),
    [editRole.name]
  );

  const missedBasicPermissions = useMemo(
    () =>
      BASIC_WORKSPACE_PERMISSIONS.filter(
        (p) => !editRole.permissions.includes(p)
      ),
    [editRole.permissions]
  );

  const canCreate = hasWorkspacePermissionV2("bb.roles.create");
  const canUpdate = hasWorkspacePermissionV2("bb.roles.update");
  const readOnly = isBuiltin || (mode === "EDIT" && !canUpdate);
  const missingTitle = !editRole.title.trim();
  const titleError = !readOnly && titleTouched && missingTitle;
  const allowSave = useMemo(() => {
    if (!dirty) return false;
    if (missingTitle) return false;
    if (mode === "ADD") {
      if (!resourceId) return false;
      if (!resourceIdValid) return false;
    }
    if (editRole.permissions.length === 0) return false;
    return true;
  }, [
    dirty,
    missingTitle,
    editRole.permissions,
    mode,
    resourceId,
    resourceIdValid,
  ]);

  const validateResourceId = useCallback(
    async (val: string) => {
      if (val && roleList.find((r) => r.name === `${roleNamePrefix}${val}`)) {
        return [
          {
            type: "error" as const,
            message: t("resource-id.validation.duplicated", {
              resource: t("role.self"),
            }),
          },
        ];
      }
      return [];
    },
    [roleList, t]
  );

  // Sync incoming role prop to local state
  useEffect(() => {
    if (role) {
      const cloned = cloneDeep(role);
      if (!cloned.title) {
        cloned.title = extractRoleResourceName(cloned.name);
      }
      setTitleTouched(false);
      setEditRole(cloned);
      setResourceId(extractRoleResourceName(cloned.name));
      setResourceIdValid(true);
      requestAnimationFrame(() => {
        setDirty(false);
      });
    }
  }, [role]);

  const handleTitleChange = (title: string) => {
    setTitleTouched(true);
    setEditRole((prev) => {
      const next = cloneDeep(prev);
      next.title = title;
      return next;
    });
    setDirty(true);
  };

  const handleResourceIdChange = (val: string) => {
    setResourceId(val);
    setEditRole((prev) => {
      const next = cloneDeep(prev);
      next.name = `${roleNamePrefix}${val}`;
      return next;
    });
    setDirty(true);
  };

  const handleDescriptionChange = (description: string) => {
    setEditRole((prev) => {
      const next = cloneDeep(prev);
      next.description = description;
      return next;
    });
    setDirty(true);
  };

  const handlePermissionsChange = (permissions: string[]) => {
    setEditRole((prev) => {
      const next = cloneDeep(prev);
      next.permissions = permissions;
      return next;
    });
    setDirty(true);
  };

  const addMissingPermissions = () => {
    handlePermissionsChange(
      uniq([...editRole.permissions, ...missedBasicPermissions])
    );
  };

  const handleImportPermissions = (permissions: string[]) => {
    handlePermissionsChange(uniq([...editRole.permissions, ...permissions]));
    setShowImportModal(false);
  };

  const handleSave = async () => {
    if (!hasCustomRoleFeature) {
      onShowFeatureModal();
      onClose();
      return;
    }

    setLoading(true);
    try {
      await upsertRole(editRole);
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: mode === "ADD" ? t("common.added") : t("common.updated"),
      });
      onClose();
    } catch (error) {
      if (error instanceof ConnectError && error.code === Code.AlreadyExists) {
        resourceIdFieldRef.current?.addValidationError(error.message);
      } else {
        throw error;
      }
    } finally {
      setLoading(false);
    }
  };

  return (
    <Sheet open={open} onOpenChange={(next) => !next && onClose()}>
      <SheetContent width="standard">
        <SheetHeader>
          <SheetTitle>{t("common.role.self")}</SheetTitle>
        </SheetHeader>

        <SheetBody>
          <FormFieldGroup>
            {/* Title */}
            <FormField>
              <FormLabel htmlFor="role-sheet-title">
                {t("role.title")}
                {!readOnly && (
                  <span aria-hidden="true" className="ml-0.5 text-error">
                    *
                  </span>
                )}
              </FormLabel>
              <Input
                id="role-sheet-title"
                required={!readOnly}
                readOnly={readOnly}
                aria-invalid={titleError || undefined}
                aria-describedby={
                  readOnly
                    ? undefined
                    : titleError
                      ? "role-sheet-title-error role-sheet-title-count"
                      : "role-sheet-title-count"
                }
                value={
                  isBuiltin
                    ? displayRoleTitleFromList(editRole.name, roleList)
                    : editRole.title
                }
                onChange={(e) => handleTitleChange(e.target.value)}
                onBlur={() => setTitleTouched(true)}
                placeholder={
                  readOnly ? undefined : t("role.setting.title-placeholder")
                }
                maxLength={titleLimit}
              />
              {!readOnly && (
                <FormFieldFeedback>
                  {titleError && (
                    <FormError id="role-sheet-title-error">
                      {t("role.setting.title-required")}
                    </FormError>
                  )}
                  <FormCharacterCount
                    id="role-sheet-title-count"
                    value={editRole.title}
                    limit={titleLimit}
                  />
                </FormFieldFeedback>
              )}

              {/* Resource ID — inline below title */}
              {mode === "ADD" && (
                <ResourceIdField
                  ref={resourceIdFieldRef}
                  value={resourceId}
                  resourceName={t("role.self")}
                  resourceTitle={editRole.title.trim()}
                  suffix
                  validate={validateResourceId}
                  onChange={handleResourceIdChange}
                  onValidationChange={setResourceIdValid}
                />
              )}
              {mode === "EDIT" && !isBuiltin && (
                <ResourceIdField
                  value={extractRoleResourceName(editRole.name)}
                  resourceName={t("role.self")}
                  readonly
                />
              )}
            </FormField>

            {/* Description */}
            <FormField>
              <FormLabel htmlFor="role-sheet-description">
                {t("common.description")}
              </FormLabel>
              <Textarea
                id="role-sheet-description"
                aria-describedby={
                  readOnly ? undefined : "role-sheet-description-count"
                }
                value={
                  isBuiltin
                    ? (displayRoleDescriptionFromList(
                        editRole.name,
                        roleList
                      ) ?? "")
                    : editRole.description
                }
                onChange={(e) => handleDescriptionChange(e.target.value)}
                maxLength={descriptionLimit}
                readOnly={readOnly}
              />
              {!readOnly && (
                <FormCharacterCount
                  id="role-sheet-description-count"
                  value={editRole.description}
                  limit={descriptionLimit}
                />
              )}
            </FormField>

            {/* Permissions */}
            <FormField>
              <FormTitle>
                <div className="flex items-center justify-between gap-x-4">
                  <span>
                    {t("common.permissions")}
                    {!readOnly && (
                      <span aria-hidden="true" className="ml-0.5 text-error">
                        *
                      </span>
                    )}
                  </span>
                  {!readOnly && (
                    <Button
                      appearance="outline"
                      size="sm"
                      onClick={() => setShowImportModal(true)}
                    >
                      <Plus className="w-4 h-4 mr-1" />
                      {t("role.import-from-role")}
                    </Button>
                  )}
                </div>
              </FormTitle>
              {missedBasicPermissions.length > 0 && !readOnly && (
                <Alert
                  variant="error"
                  title={t("common.missing-permission")}
                  description={
                    <>
                      <p>{t("common.required-workspace-permission")}</p>
                      <ul className="list-disc pl-4 mt-1">
                        {missedBasicPermissions.map((p) => (
                          <li key={p}>{p}</li>
                        ))}
                      </ul>
                    </>
                  }
                  actions={
                    <AlertActions>
                      <Button
                        size="sm"
                        className="h-auto min-h-7 min-w-0 max-w-full justify-start gap-1.5 py-1 text-left whitespace-normal wrap-anywhere"
                        onClick={addMissingPermissions}
                      >
                        {t("common.add-permissions")}
                      </Button>
                    </AlertActions>
                  }
                />
              )}

              <PermissionTransfer
                value={editRole.permissions}
                onChange={handlePermissionsChange}
                disabled={readOnly}
              />
            </FormField>
          </FormFieldGroup>
        </SheetBody>

        {!readOnly && (
          <SheetFooter>
            <Button appearance="outline" onClick={onClose}>
              {t("common.cancel")}
            </Button>
            <Button
              disabled={
                !allowSave || (mode === "ADD" ? !canCreate : !canUpdate)
              }
              onClick={handleSave}
            >
              {mode === "ADD" ? t("common.create") : t("common.update")}
            </Button>
          </SheetFooter>
        )}

        {loading && (
          <div className="absolute inset-0 z-10 bg-background/50 flex items-center justify-center">
            <div className="animate-spin h-6 w-6 border-2 border-control border-t-transparent rounded-full" />
          </div>
        )}

        {/* Import modal */}
        {showImportModal && (
          <ImportPermissionModal
            onCancel={() => setShowImportModal(false)}
            onImport={handleImportPermissions}
          />
        )}
      </SheetContent>
    </Sheet>
  );
}

// ============================================================
// RolesPage (main)
// ============================================================

export function RolesPage() {
  const { t } = useTranslation();
  const listRoles = useAppStore((state) => state.listRoles);
  const getRoleByName = useAppStore((state) => state.getRoleByName);
  const deleteRole = useAppStore((state) => state.deleteRole);

  const [ready, setReady] = useState(false);
  const [detailRole, setDetailRole] = useState<Role | undefined>();
  const [detailMode, setDetailMode] = useState<"ADD" | "EDIT">("ADD");
  const [showFeatureModal, setShowFeatureModal] = useState(false);
  const [deleteTarget, setDeleteTarget] = useState<Role | undefined>();
  const [deleteAnchor, setDeleteAnchor] = useState<HTMLElement | null>(null);
  const [deleteResources, setDeleteResources] = useState<string[]>([]);

  const hasCustomRoleFeature = useAppStore((s) =>
    s.hasFeature(PlanFeature.FEATURE_CUSTOM_ROLES)
  );

  const canCreate = hasWorkspacePermissionV2("bb.roles.create");
  const canDelete = hasWorkspacePermissionV2("bb.roles.delete");
  const canUpdate = hasWorkspacePermissionV2("bb.roles.update");

  const roleList = useAppStore((state) => state.roleList);

  const filteredRoleList = useMemo(() => {
    return sortBy(roleList, (role) =>
      PRESET_ROLES.includes(role.name)
        ? PRESET_ROLES.indexOf(role.name)
        : roleList.length
    );
  }, [roleList]);

  // Fetch roles on mount and handle query param. The workspace IAM policy
  // and its referenced groups (used by the "users with this role" delete
  // confirmation) are loaded centrally by useEnsureWorkspaceCommonData in
  // the dashboard shell, so this page doesn't need to hedge here.
  useEffect(() => {
    listRoles()
      .then(() => {
        const urlParams = new URLSearchParams(window.location.search);
        const name = urlParams.get("role");
        if (name?.startsWith(roleNamePrefix)) {
          const role = getRoleByName(name);
          if (role) {
            setDetailRole(role);
            setDetailMode("EDIT");
          }
        }
      })
      .finally(() => setReady(true));
  }, []);

  const addRole = () => {
    setDetailRole(
      create(RoleSchema, { permissions: [...BASIC_WORKSPACE_PERMISSIONS] })
    );
    setDetailMode("ADD");
  };

  const editRole = (role: Role) => {
    setDetailRole(role);
    setDetailMode("EDIT");
  };

  const handleDeleteRole = (role: Role) => {
    if (!hasCustomRoleFeature) {
      setShowFeatureModal(true);
      return;
    }

    const usersWithRole = [
      ...(useAppStore.getState().workspaceRoleMapToUsers().get(role.name) ??
        new Set<string>()),
    ];
    setDeleteResources(usersWithRole);
    setDeleteTarget(role);
  };

  const confirmDelete = async () => {
    if (!deleteTarget) return;
    try {
      await deleteRole(deleteTarget);
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("common.deleted"),
      });
      setDeleteTarget(undefined);
    } catch (error) {
      if (getErrorCode(error) === Code.FailedPrecondition) {
        const message = extractGrpcErrorMessage(error);
        const resources =
          message.split("used by resources: ")[1]?.split(",") ?? [];
        if (resources.length > 0) {
          setDeleteResources(resources);
          return false;
        }
      }
      throw error;
    }
  };

  return (
    <WorkspacePageLayout className="gap-y-4">
      {showFeatureModal && (
        <FeatureAttention feature={PlanFeature.FEATURE_CUSTOM_ROLES} />
      )}

      <WorkspacePageInfo
        description={
          <>
            {t("role.setting.description")}{" "}
            <LearnMoreLink href="https://docs.bytebase.com/administration/roles?source=console" />
          </>
        }
      />

      <WorkspacePageToolbar align="end">
        <PermissionGuard permissions={["bb.roles.create"]}>
          <Button disabled={!canCreate} onClick={addRole}>
            <FeatureBadge
              feature={PlanFeature.FEATURE_CUSTOM_ROLES}
              clickable={false}
              className="inline-flex text-inherit"
              fallback={<Plus className="size-4" />}
            />
            {t("common.create")}
          </Button>
        </PermissionGuard>
      </WorkspacePageToolbar>

      {/* Roles Table */}
      {ready ? (
        <div className="border rounded-sm overflow-hidden">
          <Table className="table-fixed max-sm:block">
            <colgroup className="max-sm:hidden">
              <col className="w-1/3" />
              <col />
              <col className="w-24" />
            </colgroup>
            <TableHeader className="max-sm:sr-only">
              <TableRow className="bg-control-bg">
                <TableHead className="whitespace-nowrap">
                  {t("role.title")}
                </TableHead>
                <TableHead className="whitespace-nowrap">
                  {t("common.description")}
                </TableHead>
                <TableHead className="text-right whitespace-nowrap" />
              </TableRow>
            </TableHeader>
            <TableBody className="max-sm:block">
              {filteredRoleList.map((role) => (
                <TableRow
                  key={role.name}
                  className="max-sm:grid max-sm:grid-cols-[minmax(0,1fr)_auto]"
                >
                  <TableCell className="max-sm:pb-1">
                    <div className="flex flex-wrap items-center gap-x-2 gap-y-1 wrap-anywhere">
                      <span>
                        {displayRoleTitleFromList(role.name, roleList)}
                      </span>
                      {!isCustomRole(role.name) && (
                        <Badge>{t("common.system")}</Badge>
                      )}
                    </div>
                  </TableCell>
                  <TableCell className="text-control-light overflow-hidden max-sm:col-span-full max-sm:row-start-2 max-sm:pt-0">
                    <EllipsisText
                      className="max-sm:whitespace-normal max-sm:wrap-anywhere"
                      text={
                        displayRoleDescriptionFromList(role.name, roleList) ??
                        ""
                      }
                    />
                  </TableCell>
                  <TableCell className="max-sm:col-start-2 max-sm:row-start-1 max-sm:pb-1 max-sm:pl-0">
                    {isCustomRole(role.name) && (
                      <div className="flex justify-end gap-x-2">
                        {canDelete && (
                          <IconButton
                            icon={Trash2}
                            tooltip
                            aria-label={t("common.delete-target", {
                              name: role.title || role.name,
                            })}
                            className="text-error hover:text-error"
                            onClick={(event) => {
                              setDeleteAnchor(event.currentTarget);
                              handleDeleteRole(role);
                            }}
                          />
                        )}
                        <IconButton
                          icon={canUpdate ? Pencil : Eye}
                          tooltip
                          aria-label={
                            canUpdate
                              ? t("common.edit-target", {
                                  name: role.title || role.name,
                                })
                              : t("common.view-target", {
                                  name: role.title || role.name,
                                })
                          }
                          onClick={() => editRole(role)}
                        />
                      </div>
                    )}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      ) : (
        <div className="flex items-center justify-center h-32">
          <div className="animate-spin h-6 w-6 border-2 border-control border-t-transparent rounded-full" />
        </div>
      )}

      {/* Role Sheet */}
      <RoleSheet
        open={detailRole !== undefined}
        role={detailRole}
        mode={detailMode}
        hasCustomRoleFeature={hasCustomRoleFeature}
        onClose={() => setDetailRole(undefined)}
        onShowFeatureModal={() => setShowFeatureModal(true)}
      />

      {/* Delete confirm */}
      {deleteTarget && (
        <DeleteConfirmModal
          anchor={deleteAnchor}
          roleName={deleteTarget.name}
          occupiedResources={deleteResources}
          onConfirm={confirmDelete}
          onCancel={() => setDeleteTarget(undefined)}
        />
      )}
    </WorkspacePageLayout>
  );
}
