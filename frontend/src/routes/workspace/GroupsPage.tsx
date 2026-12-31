import { create } from "@bufbuild/protobuf";
import { isEqual } from "lodash-es";
import {
  ChevronDown,
  ChevronRight,
  Plus,
  Settings,
  Trash2,
  Users,
} from "lucide-react";
import {
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import type { BeforeEachGuardOptions } from "@/app/router";
import { router } from "@/app/router";
import { SETTING_ROUTE_WORKSPACE_GENERAL } from "@/app/router/handles";
import { ComponentPermissionGuard } from "@/components/ComponentPermissionGuard";
import { FeatureBadge } from "@/components/FeatureBadge";
import { HighlightLabelText } from "@/components/HighlightLabelText";
import { ListEmpty, ListResults } from "@/components/ListFeedback";
import { RouterLink } from "@/components/RouterLink";
import { UserCell } from "@/components/UserCell";
import { UserSelect } from "@/components/UserSelect";
import {
  Alert,
  AlertActions,
  alertActionLinkClassName,
} from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ConfirmationPopover } from "@/components/ui/confirmation-popover";
import { CopyButton } from "@/components/ui/copy-button";
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import { FormError, FormField, FormFieldGroup } from "@/components/ui/form";
import { IconButton } from "@/components/ui/icon-button";
import { Input } from "@/components/ui/input";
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
import { listRowStateClassName } from "@/components/ui/styles.stylex";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import {
  WorkspacePageFooter,
  WorkspacePageLayout,
  WorkspacePageToolbar,
} from "@/components/WorkspacePageLayout";
import { useCurrentUser } from "@/hooks/useAppState";
import { PagedTableFooter, usePagedData } from "@/hooks/usePagedData";
import {
  DOMAIN_RESTRICTION_PRODUCT_INTRO,
  PRODUCT_INTRO_QUERY_KEY,
} from "@/lib/productIntro";
import { cn } from "@/lib/utils";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import { extractUserEmail, groupNamePrefix } from "@/stores/modules/v1/common";
import { UNKNOWN_USER_NAME } from "@/types";
import type { Group, GroupMember } from "@/types/proto-es/v1/group_service_pb";
import {
  GroupMember_Role,
  GroupMemberSchema,
  GroupSchema,
} from "@/types/proto-es/v1/group_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import type { User } from "@/types/proto-es/v1/user_service_pb";
import { hasWorkspacePermissionV2, isValidEmail } from "@/utils";
import { AADSyncSheet } from "./shared/AADSyncSheet";

// ============================================================
// Helpers
// ============================================================

// Normalize member identifier to users/{email} format.
// Accepts: "users/foo@bar.com", "foo@bar.com" → "users/foo@bar.com"
function normalizeMemberIdentifier(member: string): string {
  const trimmed = member.trim();
  if (!trimmed) return trimmed;
  if (trimmed.startsWith("users/")) return trimmed;
  return `users/${trimmed}`;
}

function deduplicateMembers(members: GroupMember[]): GroupMember[] {
  const map = new Map<string, GroupMember>();
  for (const m of members) {
    const key = m.member;
    const existing = map.get(key);
    if (existing) {
      // Keep the one with OWNER role
      if (m.role === GroupMember_Role.OWNER) {
        map.set(key, m);
      }
    } else {
      map.set(key, m);
    }
  }
  return Array.from(map.values());
}

// ============================================================
// GroupTable
// ============================================================

function GroupTable({
  onClear,
  groups,
  searchText,
  onGroupSelected,
  onGroupDeleted,
}: {
  onClear: () => void;
  groups: Group[];
  searchText: string;
  onGroupSelected: (group: Group) => void;
  onGroupDeleted: (group: Group) => void;
}) {
  const { t } = useTranslation();
  const currentUser = useCurrentUser();
  const batchGetOrFetchUsers = useAppStore(
    (state) => state.batchGetOrFetchUsers
  );
  const deleteGroup = useAppStore((state) => state.deleteGroup);

  const [expandedGroups, setExpandedGroups] = useState<Set<string>>(new Set());
  const [memberCache, setMemberCache] = useState<Map<string, User[]>>(
    new Map()
  );
  const memberCacheRef = useRef(memberCache);
  memberCacheRef.current = memberCache;
  const loadingRef = useRef<Set<string>>(new Set());

  const fetchGroupMembers = useCallback(
    (group: Group) => {
      if (loadingRef.current.has(group.name)) return;
      loadingRef.current.add(group.name);
      const memberNames = group.members.map((m) => m.member);
      batchGetOrFetchUsers(memberNames)
        .then((users) => {
          setMemberCache((prev) => {
            const next = new Map(prev);
            next.set(
              group.name,
              users.filter((u): u is User => !!u)
            );
            return next;
          });
        })
        .catch(() => {
          // Allow retry on next expand
        })
        .finally(() => {
          loadingRef.current.delete(group.name);
        });
    },
    [batchGetOrFetchUsers]
  );

  // Invalidate member cache when groups data changes (e.g. after editing membership)
  // and refetch members for currently expanded groups
  const prevGroupsRef = useRef(groups);
  const expandedGroupsRef = useRef(expandedGroups);
  expandedGroupsRef.current = expandedGroups;
  const fetchGroupMembersRef = useRef(fetchGroupMembers);
  fetchGroupMembersRef.current = fetchGroupMembers;
  useEffect(() => {
    if (prevGroupsRef.current !== groups) {
      prevGroupsRef.current = groups;
      setMemberCache(new Map());
      loadingRef.current = new Set();
      // Refetch members for currently expanded groups
      for (const groupName of expandedGroupsRef.current) {
        const group = groups.find((g) => g.name === groupName);
        if (group) {
          fetchGroupMembersRef.current(group);
        }
      }
    }
  }, [groups]);

  const toggleExpand = useCallback(
    (group: Group) => {
      setExpandedGroups((prev) => {
        const next = new Set(prev);
        if (next.has(group.name)) {
          next.delete(group.name);
        } else {
          next.add(group.name);
        }
        return next;
      });

      // Fetch members if not cached
      if (!memberCacheRef.current.has(group.name)) {
        fetchGroupMembers(group);
      }
    },
    [fetchGroupMembers]
  );

  const isGroupOwner = useCallback(
    (group: Group) => {
      return (
        group.members.find(
          (m) => extractUserEmail(m.member) === currentUser.email
        )?.role === GroupMember_Role.OWNER
      );
    },
    [currentUser.email]
  );

  const handleDelete = useCallback(
    async (group: Group) => {
      await deleteGroup(group.name);
      onGroupDeleted(group);
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("common.deleted"),
      });
    },
    [deleteGroup, onGroupDeleted, t]
  );

  return (
    <div className="border rounded-sm overflow-hidden">
      <Table>
        <TableHeader>
          <TableRow className="bg-control-bg">
            <TableHead className="whitespace-nowrap">
              {t("common.groups")} / {t("common.users")}
            </TableHead>
            <TableHead className="text-right whitespace-nowrap w-16" />
          </TableRow>
        </TableHeader>
        <TableBody striped={false}>
          {groups.length === 0 ? (
            <TableRow>
              <TableCell
                colSpan={2}
                className="py-8 text-center text-control-light text-sm"
              >
                <ListEmpty
                  message={t("list.no-groups")}
                  onClear={searchText.trim() ? onClear : undefined}
                />
              </TableCell>
            </TableRow>
          ) : (
            groups.map((group, i) => {
              const isExpanded = expandedGroups.has(group.name);
              const members = memberCache.get(group.name);
              const canEdit =
                isGroupOwner(group) ||
                hasWorkspacePermissionV2("bb.groups.update");
              const canDelete =
                isGroupOwner(group) ||
                hasWorkspacePermissionV2("bb.groups.delete");

              return (
                <GroupRow
                  key={group.name}
                  group={group}
                  index={i}
                  isExpanded={isExpanded}
                  members={members}
                  searchText={searchText}
                  canDelete={canDelete}
                  canOpen={canEdit || hasWorkspacePermissionV2("bb.groups.get")}
                  onToggle={() => toggleExpand(group)}
                  onEdit={() => onGroupSelected(group)}
                  onDelete={() => handleDelete(group)}
                />
              );
            })
          )}
        </TableBody>
      </Table>
    </div>
  );
}

function GroupRow({
  group,
  index,
  isExpanded,
  members,
  searchText,
  canDelete,
  canOpen,
  onToggle,
  onEdit,
  onDelete,
}: {
  group: Group;
  index: number;
  isExpanded: boolean;
  members: User[] | undefined;
  searchText: string;
  canDelete: boolean;
  canOpen: boolean;
  onToggle: () => void;
  onEdit: () => void;
  onDelete: () => Promise<void>;
}) {
  const { t } = useTranslation();
  const stripeBg = index % 2 === 1 ? "bg-control-bg/50" : "";
  const [deleteOpen, setDeleteOpen] = useState(false);

  return (
    <>
      <TableRow
        className={cn(
          stripeBg,
          canOpen &&
            "cursor-pointer focus-visible:outline-none focus-visible:bg-control-bg",
          canOpen && listRowStateClassName
        )}
        tabIndex={canOpen ? 0 : undefined}
        role={canOpen ? "button" : undefined}
        aria-label={canOpen ? group.title : undefined}
        onClick={canOpen ? onEdit : undefined}
        onKeyDown={
          canOpen
            ? (e) => {
                if (e.target !== e.currentTarget) return;
                if (e.key === "Enter" || e.key === " ") {
                  e.preventDefault();
                  onEdit();
                }
              }
            : undefined
        }
      >
        <TableCell className="py-2">
          <div className="flex items-center gap-x-2">
            <Button
              appearance="secondary"
              size="xs"
              className="shrink-0 p-0.5 rounded-xs hover:bg-control-bg-hover"
              onClick={(e) => {
                e.stopPropagation();
                onToggle();
              }}
            >
              {isExpanded ? (
                <ChevronDown className="h-4 w-4" />
              ) : (
                <ChevronRight className="h-4 w-4" />
              )}
            </Button>
            <Users className="h-4 w-4 shrink-0 text-control-light" />
            <div className="flex flex-col">
              <div className="flex items-center gap-x-1.5">
                <span>
                  <HighlightLabelText text={group.title} keyword={searchText} />
                </span>
                <span className="text-control-light text-xs">
                  (
                  {t("settings.members.groups.n-members", {
                    n: group.members.length,
                  })}
                  )
                </span>
                {group.source && <Badge>{group.source}</Badge>}
              </div>
              <div className="flex items-center gap-x-1 min-w-0">
                <span className="textinfolabel text-xs truncate">
                  <HighlightLabelText text={group.name} keyword={searchText} />
                </span>
                {group.name && (
                  <div onClick={(event) => event.stopPropagation()}>
                    <CopyButton
                      content={group.name}
                      label={t("common.copy-resource-name")}
                    />
                  </div>
                )}
              </div>
            </div>
          </div>
        </TableCell>
        <TableCell className="py-2">
          <div className="flex justify-end gap-x-1">
            {canDelete && (
              <ConfirmationPopover
                failureTitle={t("common.failed")}
                open={deleteOpen}
                onOpenChange={setDeleteOpen}
                title={t("settings.members.groups.delete-title", {
                  name: group.title,
                })}
                confirmLabel={t("common.delete")}
                onConfirm={onDelete}
                trigger={
                  <IconButton
                    icon={Trash2}
                    tooltip
                    aria-label={t("common.delete-target", {
                      name: group.title || group.name,
                    })}
                    className="text-error hover:text-error"
                    onClick={(e) => {
                      e.stopPropagation();
                    }}
                  />
                }
              />
            )}
          </div>
        </TableCell>
      </TableRow>
      {isExpanded &&
        members &&
        members.map((user) => {
          const memberInfo = group.members.find(
            (m) => extractUserEmail(m.member) === user.email
          );
          const isOwner = memberInfo?.role === GroupMember_Role.OWNER;

          return (
            <TableRow key={user.name} className={stripeBg}>
              <TableCell className="py-2 pl-14">
                <UserCell
                  title={user.title}
                  subtitle={user.email}
                  size="sm"
                  badges={
                    isOwner ? (
                      <Badge>
                        {t("settings.members.groups.form.role.owner")}
                      </Badge>
                    ) : (
                      <Badge>
                        {t("settings.members.groups.form.role.member")}
                      </Badge>
                    )
                  }
                />
              </TableCell>
              <TableCell />
            </TableRow>
          );
        })}
      {isExpanded && !members && (
        <TableRow className={stripeBg}>
          <TableCell colSpan={2} className="py-2 pl-14">
            <div className="flex items-center gap-x-2 text-control-light text-sm">
              <div className="animate-spin h-4 w-4 border-2 border-control border-t-transparent rounded-full" />
              {t("common.loading")}
            </div>
          </TableCell>
        </TableRow>
      )}
    </>
  );
}

// ============================================================
// CreateGroupDrawer
// ============================================================

interface CreateGroupSheetProps {
  open: boolean;
  sessionKey: number;
  group: Group | undefined;
  onClose: () => void;
  onUpdated: (group: Group) => void;
  onRemoved: (group: Group) => void;
}

type PendingLeaveTarget = BeforeEachGuardOptions & {
  fullPath: string;
};

function CreateGroupSheet(props: CreateGroupSheetProps) {
  const { open, sessionKey, group, onClose } = props;
  const { t } = useTranslation();
  const [hasUnsavedChanges, setHasUnsavedChanges] = useState(false);
  const [pendingLeaveConfirm, setPendingLeaveConfirm] = useState(false);
  const [pendingLeaveTarget, setPendingLeaveTarget] =
    useState<PendingLeaveTarget | null>(null);
  const bypassLeaveGuardRef = useRef(false);
  const requestingRef = useRef(false);
  const [isRequesting, setIsRequesting] = useState(false);
  const current = useRef({ open, sessionKey });
  current.current = { open, sessionKey };
  // Freeze the entity while open=false so the inner form stays visually
  // stable during the Sheet's close animation.
  const openEntityRef = useRef(group);
  if (open) {
    openEntityRef.current = group;
  }
  const stableGroup = openEntityRef.current;

  const clearPendingLeave = useCallback(() => {
    setPendingLeaveConfirm(false);
    setPendingLeaveTarget(null);
  }, []);

  const stayOnCurrentPage = useCallback(() => {
    const target = pendingLeaveTarget;
    clearPendingLeave();
    target?.reset?.();
  }, [clearPendingLeave, pendingLeaveTarget]);

  const closeWithoutConfirm = useCallback(() => {
    if (!current.current.open || current.current.sessionKey !== sessionKey)
      return;
    setHasUnsavedChanges(false);
    clearPendingLeave();
    onClose();
  }, [clearPendingLeave, onClose, sessionKey]);

  const startRequest = () => {
    if (
      requestingRef.current ||
      !current.current.open ||
      current.current.sessionKey !== sessionKey
    )
      return false;
    requestingRef.current = true;
    setIsRequesting(true);
    return true;
  };

  const finishRequest = () => {
    requestingRef.current = false;
    setIsRequesting(false);
  };

  const requestClose = useCallback(() => {
    if (requestingRef.current) return;
    if (hasUnsavedChanges) {
      setPendingLeaveConfirm(true);
      return;
    }
    closeWithoutConfirm();
  }, [closeWithoutConfirm, hasUnsavedChanges]);

  const discardChanges = useCallback(() => {
    if (requestingRef.current) return;
    const target = pendingLeaveTarget;
    if (target?.onWorkspaceLeave) {
      clearPendingLeave();
      target.onWorkspaceLeave();
      return;
    }
    closeWithoutConfirm();
    if (target) {
      if (target.historyAction === "POP" && target.retry) {
        target.retry();
        return;
      }
      bypassLeaveGuardRef.current = true;
      const navigate =
        target.historyAction === "REPLACE" ? router.replace : router.push;
      void navigate(target.fullPath, { state: target.state });
    }
  }, [clearPendingLeave, closeWithoutConfirm, pendingLeaveTarget]);

  useEffect(() => {
    if (!open) {
      setHasUnsavedChanges(false);
      clearPendingLeave();
    }
  }, [clearPendingLeave, open]);

  useEffect(() => {
    if (!open) return;

    const handleBeforeUnload = (e: BeforeUnloadEvent) => {
      if (!requestingRef.current && !hasUnsavedChanges) return;
      e.preventDefault();
      e.returnValue = "";
    };
    window.addEventListener("beforeunload", handleBeforeUnload);

    const removeGuard = router.beforeEach((to, _from, next, options) => {
      if (bypassLeaveGuardRef.current) {
        bypassLeaveGuardRef.current = false;
        next();
        return;
      }
      if (requestingRef.current) {
        next(false);
        options?.reset?.();
        return;
      }
      if (!hasUnsavedChanges) {
        next();
        return;
      }
      setPendingLeaveTarget({ ...options, fullPath: to.fullPath });
      setPendingLeaveConfirm(true);
      next(false);
    });

    return () => {
      window.removeEventListener("beforeunload", handleBeforeUnload);
      removeGuard();
    };
  }, [hasUnsavedChanges, open]);

  return (
    <>
      <Sheet open={open} onOpenChange={(next) => !next && requestClose()}>
        <SheetContent width="standard" aria-busy={isRequesting}>
          <GroupForm
            key={sessionKey}
            group={stableGroup}
            onClose={requestClose}
            onCloseWithoutConfirm={closeWithoutConfirm}
            onDirtyChange={setHasUnsavedChanges}
            onUpdated={props.onUpdated}
            onRemoved={props.onRemoved}
            isRequesting={isRequesting}
            onRequestStart={startRequest}
            onRequestFinish={finishRequest}
          />
        </SheetContent>
      </Sheet>
      <Dialog
        open={pendingLeaveConfirm}
        onOpenChange={(nextOpen) => {
          if (!nextOpen) {
            stayOnCurrentPage();
          }
        }}
      >
        <DialogContent>
          <DialogTitle>{t("common.leave-without-saving")}</DialogTitle>
          <div className="mt-6 flex justify-end gap-x-2">
            <Button appearance="outline" onClick={stayOnCurrentPage}>
              {t("common.cancel")}
            </Button>
            <Button variant="destructive" onClick={discardChanges}>
              {t("common.discard-changes")}
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </>
  );
}

function GroupForm({
  group,
  onClose,
  onCloseWithoutConfirm,
  onDirtyChange,
  onUpdated,
  onRemoved,
  isRequesting,
  onRequestStart,
  onRequestFinish,
}: Omit<CreateGroupSheetProps, "open" | "sessionKey"> & {
  onCloseWithoutConfirm: () => void;
  onDirtyChange: (dirty: boolean) => void;
  isRequesting: boolean;
  onRequestStart: () => boolean;
  onRequestFinish: () => void;
}) {
  const { t } = useTranslation();
  const currentUser = useCurrentUser();
  const isSaaSMode = useAppStore((s) => s.isSaaSMode());
  const getOrFetchUserByIdentifier = useAppStore(
    (state) => state.getOrFetchUserByIdentifier
  );
  const createGroup = useAppStore((state) => state.createGroup);
  const updateGroup = useAppStore((state) => state.updateGroup);
  const deleteGroup = useAppStore((state) => state.deleteGroup);

  const isEditMode = !!group;
  const workspaceDomains = useAppStore((s) => s.getWorkspaceProfile().domains);
  const domainOptions = workspaceDomains.filter((d) => d.trim());

  // Initial values derived from the group prop. The parent keys this
  // component by group, so it remounts fresh on each open — these initial
  // values always reflect the latest prop.
  const initialEmail = group?.email ?? "";
  const initialSelectedDomain = (() => {
    if (group?.email) {
      const atIdx = group.email.indexOf("@");
      if (atIdx >= 0) {
        const domain = group.email.slice(atIdx + 1);
        if (domainOptions.includes(domain)) return domain;
      }
    }
    return domainOptions[0] ?? "";
  })();
  const initialTitle = group?.title ?? "";
  const initialDescription = group?.description ?? "";
  const initialMembers: GroupMember[] = group
    ? group.members.map((m) =>
        create(GroupMemberSchema, { member: m.member, role: m.role })
      )
    : [
        create(GroupMemberSchema, {
          role: GroupMember_Role.OWNER,
          member: currentUser.name,
        }),
      ];

  const [email, setEmail] = useState(initialEmail);
  const [selectedDomain, setSelectedDomain] = useState(initialSelectedDomain);
  const [title, setTitle] = useState(initialTitle);
  const [description, setDescription] = useState(initialDescription);
  const [members, setMembers] = useState<GroupMember[]>(initialMembers);
  const [showDeleteConfirm, setShowDeleteConfirm] = useState(false);

  const isExternalGroup = !!group?.source;

  const allowEdit = isExternalGroup
    ? false
    : isEditMode
      ? group.members.some(
          (m) =>
            extractUserEmail(m.member) === currentUser.email &&
            m.role === GroupMember_Role.OWNER
        ) || hasWorkspacePermissionV2("bb.groups.update")
      : hasWorkspacePermissionV2("bb.groups.create");

  const fullEmail = useMemo(() => {
    if (isEditMode) return email;
    if (!email) return "";
    // When workspace domains are configured, enforce by using selected domain
    if (domainOptions.length > 0 && selectedDomain) {
      const localPart = email.split("@")[0];
      return `${localPart}@${selectedDomain}`;
    }
    return email;
  }, [email, isEditMode, domainOptions, selectedDomain]);

  const titleErrorMessage = useMemo(() => {
    if (!title.trim())
      return (
        t("settings.members.groups.form.title") + " " + t("common.is-required")
      );
    return "";
  }, [title, t]);

  const emailErrorMessage = useMemo(() => {
    if (!fullEmail || !isValidEmail(fullEmail))
      return t("settings.members.groups.form.email-tips");
    return "";
  }, [fullEmail, t]);

  const memberErrorMessage = useMemo(() => {
    // Validate member identifiers — extract email part and check format
    for (const m of members) {
      const raw = m.member.trim();
      if (!raw) continue;
      const memberEmail = raw.startsWith("users/") ? raw.slice(6) : raw;
      if (!isValidEmail(memberEmail)) {
        return `Invalid member: ${raw}`;
      }
    }
    return "";
  }, [members]);

  const errorMessage =
    titleErrorMessage || emailErrorMessage || memberErrorMessage;

  const hasChanged = useMemo(() => {
    if (!isEditMode) return true;
    if (!group) return true;
    if (title !== group.title) return true;
    if (description !== group.description) return true;
    if (!isEqual(members, group.members)) return true;
    return false;
  }, [isEditMode, group, title, description, members]);

  const hasUnsavedChanges = useMemo(() => {
    if (isEditMode) return hasChanged;
    if (email !== initialEmail) return true;
    if (selectedDomain !== initialSelectedDomain) return true;
    if (title !== initialTitle) return true;
    if (description !== initialDescription) return true;
    if (!isEqual(members, initialMembers)) return true;
    return false;
  }, [
    description,
    email,
    hasChanged,
    initialDescription,
    initialEmail,
    initialMembers,
    initialSelectedDomain,
    initialTitle,
    isEditMode,
    members,
    selectedDomain,
    title,
  ]);

  useEffect(() => {
    onDirtyChange(hasUnsavedChanges);
  }, [hasUnsavedChanges, onDirtyChange]);

  const allowConfirm = !errorMessage && hasChanged;

  const handleAddMember = () => {
    setMembers((prev) => [
      ...prev,
      create(GroupMemberSchema, { role: GroupMember_Role.MEMBER, member: "" }),
    ]);
  };

  const handleRemoveMember = (index: number) => {
    setMembers((prev) => prev.filter((_, i) => i !== index));
  };

  const handleMemberChange = (
    index: number,
    field: "member" | "role",
    value: string | GroupMember_Role
  ) => {
    setMembers((prev) =>
      prev.map((m, i) => {
        if (i !== index) return m;
        return create(GroupMemberSchema, {
          ...m,
          [field]: value,
        });
      })
    );
  };

  const handleSubmit = async () => {
    if (!allowConfirm || !allowEdit || !onRequestStart()) return;
    try {
      const normalizedMembers = members
        .filter((m) => m.member.trim())
        .map((m) =>
          create(GroupMemberSchema, {
            ...m,
            member: normalizeMemberIdentifier(m.member),
          })
        );

      // In self-hosted mode, verify all members exist via backend lookup
      if (!isSaaSMode) {
        const notFound: string[] = [];
        for (const m of normalizedMembers) {
          const user = await getOrFetchUserByIdentifier({
            identifier: m.member,
            silent: true,
            fallback: false,
          });
          if (!user || user.name === UNKNOWN_USER_NAME) {
            notFound.push(m.member.replace("users/", ""));
          }
        }
        if (notFound.length > 0) {
          pushNotification({
            module: "bytebase",
            style: "WARN",
            title: `User not found: ${notFound.join(", ")}`,
          });
          return;
        }
      }

      const dedupedMembers = deduplicateMembers(normalizedMembers);
      if (isEditMode && group) {
        const validGroup = create(GroupSchema, {
          name: group.name,
          title,
          description,
          members: dedupedMembers,
        });
        const updated = await updateGroup(validGroup);
        onUpdated(updated);
        pushNotification({
          module: "bytebase",
          style: "SUCCESS",
          title: t("common.updated"),
        });
      } else {
        const validGroup = create(GroupSchema, {
          name: `${groupNamePrefix}${fullEmail}`,
          title,
          description,
          members: dedupedMembers,
        });
        const created = await createGroup(validGroup);
        onUpdated(created);
        pushNotification({
          module: "bytebase",
          style: "SUCCESS",
          title: t("common.created"),
        });
      }
      onCloseWithoutConfirm();
    } catch {
      // error shown by store
    } finally {
      onRequestFinish();
    }
  };

  const handleDelete = async () => {
    if (!group || !canDelete || !onRequestStart()) return false;
    try {
      await deleteGroup(group.name);
      onRemoved(group);
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("common.deleted"),
      });
      onCloseWithoutConfirm();
    } finally {
      onRequestFinish();
    }
  };

  const canDelete =
    isEditMode &&
    !isExternalGroup &&
    (group.members.some(
      (m) =>
        extractUserEmail(m.member) === currentUser.email &&
        m.role === GroupMember_Role.OWNER
    ) ||
      hasWorkspacePermissionV2("bb.groups.delete"));

  return (
    <>
      <SheetHeader closeDisabled={isRequesting}>
        <SheetTitle>{t("common.group")}</SheetTitle>
      </SheetHeader>

      <SheetBody className="gap-y-4">
        {isExternalGroup && (
          <Alert
            variant="info"
            description={t("settings.members.groups.external-readonly")}
          />
        )}
        <FormFieldGroup>
          {/* Email */}
          <FormField
            title={
              <>
                {t("settings.members.groups.form.email")}
                <span className="ml-0.5 text-error">*</span>
              </>
            }
            description={<>{t("settings.members.groups.form.email-tips")}</>}
          >
            <div className="flex min-w-0 w-full items-center gap-x-1">
              <Input
                value={isEditMode ? email : email.split("@")[0]}
                className="min-w-0 flex-1"
                onChange={(e) => setEmail(e.target.value)}
                disabled={isEditMode || !allowEdit}
              />
              {!isEditMode && domainOptions.length > 0 && (
                <>
                  <span className="shrink-0 whitespace-nowrap text-sm leading-5 text-control-light">
                    @
                  </span>
                  {domainOptions.length === 1 ? (
                    <span className="shrink-0 whitespace-nowrap text-sm leading-5 text-control-light">
                      {domainOptions[0]}
                    </span>
                  ) : (
                    <Select
                      value={selectedDomain}
                      onValueChange={(value: string | null) => {
                        if (value !== null) setSelectedDomain(value);
                      }}
                      disabled={!allowEdit}
                    >
                      <SelectTrigger>
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {domainOptions.map((domain) => (
                          <SelectItem key={domain} value={domain}>
                            {domain}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  )}
                </>
              )}
            </div>
            {emailErrorMessage && errorMessage === emailErrorMessage && (
              <FormError>{emailErrorMessage}</FormError>
            )}
          </FormField>

          {/* Title */}
          <FormField
            title={
              <>
                {t("settings.members.groups.form.title")}
                <span className="ml-0.5 text-error">*</span>
              </>
            }
          >
            <Input
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              maxLength={200}
              disabled={!allowEdit}
            />
            {titleErrorMessage && errorMessage === titleErrorMessage && (
              <FormError>{titleErrorMessage}</FormError>
            )}
          </FormField>

          {/* Description */}
          <FormField
            title={<>{t("settings.members.groups.form.description")}</>}
          >
            <Input
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              maxLength={1000}
              disabled={!allowEdit}
            />
          </FormField>

          {/* Members */}
          <FormField title={<>{t("common.members", { count: 2 })}</>}>
            <div className="flex flex-col gap-y-2">
              {members.map((member, index) => (
                <div key={index} className="flex items-center gap-x-2">
                  <UserSelect
                    className="flex-1"
                    value={member.member}
                    onChange={(val) => handleMemberChange(index, "member", val)}
                    disabled={!allowEdit}
                  />
                  <Select
                    value={member.role}
                    onValueChange={(val: GroupMember_Role | null) => {
                      if (val !== null) {
                        handleMemberChange(index, "role", val);
                      }
                    }}
                    disabled={!allowEdit}
                  >
                    <SelectTrigger className="w-36 shrink-0">
                      <SelectValue>
                        {(value: GroupMember_Role | null) =>
                          value === GroupMember_Role.OWNER
                            ? t("settings.members.groups.form.role.owner")
                            : t("settings.members.groups.form.role.member")
                        }
                      </SelectValue>
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value={GroupMember_Role.OWNER}>
                        {t("settings.members.groups.form.role.owner")}
                      </SelectItem>
                      <SelectItem value={GroupMember_Role.MEMBER}>
                        {t("settings.members.groups.form.role.member")}
                      </SelectItem>
                    </SelectContent>
                  </Select>
                  <IconButton
                    icon={Trash2}
                    tooltip
                    aria-label={
                      member.member
                        ? t("common.remove-target", { name: member.member })
                        : t("common.remove")
                    }
                    onClick={() => handleRemoveMember(index)}
                    disabled={!allowEdit}
                  />
                </div>
              ))}
              {allowEdit && (
                <Button
                  appearance="outline"
                  size="sm"
                  className="self-start"
                  onClick={handleAddMember}
                >
                  <Plus className="h-4 w-4 mr-1" />
                  {t("settings.members.add-member")}
                </Button>
              )}
            </div>
            {memberErrorMessage && errorMessage === memberErrorMessage && (
              <FormError>{memberErrorMessage}</FormError>
            )}
          </FormField>
        </FormFieldGroup>
      </SheetBody>

      <SheetFooter className="justify-between">
        <div>
          {canDelete && (
            <ConfirmationPopover
              failureTitle={t("common.failed")}
              open={showDeleteConfirm}
              onOpenChange={setShowDeleteConfirm}
              title={t("settings.members.groups.delete-title", {
                name: group?.title,
              })}
              confirmLabel={t("common.delete")}
              onConfirm={handleDelete}
              disabled={isRequesting}
              trigger={
                <Button
                  appearance="secondary"
                  className="text-error hover:text-error"
                  disabled={isRequesting}
                >
                  <Trash2 className="size-4 mr-1" />
                  {t("common.delete")}
                </Button>
              }
            />
          )}
        </div>
        <div className="flex items-center gap-x-2">
          <Button
            appearance="outline"
            disabled={isRequesting}
            onClick={onClose}
          >
            {t("common.cancel")}
          </Button>
          <Button
            disabled={!allowEdit || !allowConfirm || isRequesting}
            onClick={handleSubmit}
          >
            {isEditMode ? t("common.update") : t("common.create")}
          </Button>
        </div>
      </SheetFooter>
    </>
  );
}

// ============================================================
// GroupsPage (main)
// ============================================================

export function GroupsPage() {
  const { t } = useTranslation();
  const listGroups = useAppStore((state) => state.listGroups);
  const fetchGroup = useAppStore((state) => state.fetchGroup);

  const hasUserGroupFeature = useAppStore((s) =>
    s.hasFeature(PlanFeature.FEATURE_USER_GROUPS)
  );
  const workspaceDomains = useAppStore((s) => s.getWorkspaceProfile().domains);
  const hasDirectorySyncFeature = useAppStore((s) =>
    s.hasFeature(PlanFeature.FEATURE_DIRECTORY_SYNC)
  );
  const isSaaSMode = useAppStore((s) => s.isSaaSMode());
  const canAccessSettings = hasWorkspacePermissionV2("bb.settings.get");
  const domainHintId = useId();
  const missingDomain = !workspaceDomains.some((domain) => domain.trim());
  const canConfigureDomain =
    canAccessSettings &&
    hasWorkspacePermissionV2("bb.settings.setWorkspaceProfile");

  const [groupSearchText, setGroupSearchText] = useState("");
  const [showCreateGroupDrawer, setShowCreateGroupDrawer] = useState(false);
  const [groupSheetSession, setGroupSheetSession] = useState(0);
  const [showAadSyncDrawer, setShowAadSyncDrawer] = useState(false);
  const [editingGroup, setEditingGroup] = useState<Group | undefined>(
    undefined
  );
  const openGroupSheet = useCallback((group?: Group) => {
    setEditingGroup(group);
    setGroupSheetSession((session) => session + 1);
    setShowCreateGroupDrawer(true);
  }, []);

  // Groups paged data
  const fetchGroups = useCallback(
    async (params: { pageSize: number; pageToken: string }) => {
      const { groups, nextPageToken } = await listGroups({
        report: { byCaller: true },
        pageSize: params.pageSize,
        pageToken: params.pageToken,
        filter: { query: groupSearchText },
      });
      return { list: groups, nextPageToken };
    },
    [listGroups, groupSearchText]
  );

  const hasGroupListPermission = hasWorkspacePermissionV2("bb.groups.list");
  const groupPaged = usePagedData<Group>({
    sessionKey: "bb.paged-group-table",
    fetchList: fetchGroups,
    loadMoreErrorMessage: t("list.append-failed", {
      resource: t("common.groups"),
    }),
    enabled: hasGroupListPermission,
  });

  // Handle query param for group opening: ?name=groups/...
  useEffect(() => {
    const handleRouteChange = () => {
      const params = new URLSearchParams(window.location.search);
      const name = params.get("name");
      if (name && name.startsWith("groups/")) {
        // Clear the query param so the drawer doesn't reopen on refresh/navigation
        router.replace({
          ...router.currentRoute.value,
          query: {},
        });
        fetchGroup(name)
          .then((group) => {
            if (group) {
              openGroupSheet(group);
            }
          })
          .catch(() => {
            // Group not found or fetch failed — silently ignore
          });
      }
    };
    // Run on mount
    handleRouteChange();
    // Listen for in-app router navigation (pushState/replaceState)
    const unregister = router.afterEach(() => {
      handleRouteChange();
    });
    return () => unregister();
  }, []); // mount-only setup, router.afterEach handles subsequent changes

  const handleGroupDeleted = (group: Group) => {
    groupPaged.removeCache(group);
  };

  return (
    <WorkspacePageLayout>
      {/* Action bar */}
      <WorkspacePageToolbar>
        <SearchInput
          wrapperClassName="w-full flex-none sm:w-64"
          placeholder={t("common.filter-by-name")}
          value={groupSearchText}
          onChange={(e) => setGroupSearchText(e.target.value)}
        />
        <div className="ml-auto flex shrink-0 items-center gap-x-2">
          {!isSaaSMode && (
            <Button
              appearance="outline"
              disabled={!hasDirectorySyncFeature || !canAccessSettings}
              onClick={() => setShowAadSyncDrawer(true)}
            >
              <FeatureBadge
                feature={PlanFeature.FEATURE_DIRECTORY_SYNC}
                className="inline-flex text-inherit"
                clickable={false}
                fallback={<Settings />}
              />
              {t("settings.members.entra-sync.self")}
            </Button>
          )}
          <Button
            aria-describedby={missingDomain ? domainHintId : undefined}
            disabled={
              missingDomain ||
              !hasUserGroupFeature ||
              !hasWorkspacePermissionV2("bb.groups.create")
            }
            onClick={() => openGroupSheet()}
          >
            <FeatureBadge
              feature={PlanFeature.FEATURE_USER_GROUPS}
              className="inline-flex text-inherit"
              clickable={false}
              fallback={<Plus />}
            />
            {t("common.create")}
          </Button>
        </div>
      </WorkspacePageToolbar>
      {missingDomain && (
        <Alert
          variant="info"
          appearance="compact"
          description={
            <span id={domainHintId}>
              {t("settings.members.groups.workspace-domain-required")}
            </span>
          }
          actions={
            canConfigureDomain ? (
              <AlertActions>
                <RouterLink
                  to={{
                    name: SETTING_ROUTE_WORKSPACE_GENERAL,
                    hash: "#domain-restriction",
                    query: {
                      [PRODUCT_INTRO_QUERY_KEY]:
                        DOMAIN_RESTRICTION_PRODUCT_INTRO,
                    },
                  }}
                  className={alertActionLinkClassName()}
                >
                  {t("common.configure")}
                </RouterLink>
              </AlertActions>
            ) : undefined
          }
        />
      )}

      {/* Groups table */}
      <ComponentPermissionGuard permissions={["bb.groups.list"]}>
        <ListResults
          resource={{ label: t("common.groups") }}
          failure={groupPaged.failure}
          onRetry={groupPaged.retry}
        >
          {groupPaged.isLoading && groupPaged.dataList.length === 0 ? (
            <div className="flex items-center justify-center h-32">
              <div className="animate-spin h-6 w-6 border-2 border-control border-t-transparent rounded-full" />
            </div>
          ) : (
            <>
              <GroupTable
                groups={groupPaged.dataList}
                searchText={groupSearchText}
                onClear={() => setGroupSearchText("")}
                onGroupSelected={openGroupSheet}
                onGroupDeleted={handleGroupDeleted}
              />
              <WorkspacePageFooter>
                <PagedTableFooter
                  pageSize={groupPaged.pageSize}
                  pageSizeOptions={groupPaged.pageSizeOptions}
                  onPageSizeChange={groupPaged.onPageSizeChange}
                  hasMore={groupPaged.hasMore}
                  isFetchingMore={groupPaged.isFetchingMore}
                  onLoadMore={groupPaged.loadMore}
                />
              </WorkspacePageFooter>
            </>
          )}
        </ListResults>
      </ComponentPermissionGuard>

      <CreateGroupSheet
        open={showCreateGroupDrawer}
        sessionKey={groupSheetSession}
        group={editingGroup}
        onClose={() => {
          setShowCreateGroupDrawer(false);
          setEditingGroup(undefined);
        }}
        onUpdated={(group) => {
          groupPaged.updateCache([group]);
        }}
        onRemoved={handleGroupDeleted}
      />

      <AADSyncSheet
        open={showAadSyncDrawer}
        onClose={() => setShowAadSyncDrawer(false)}
      />
    </WorkspacePageLayout>
  );
}
