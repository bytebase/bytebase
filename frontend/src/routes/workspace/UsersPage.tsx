import { create } from "@bufbuild/protobuf";
import { Plus, Settings } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { WORKSPACE_ROUTE_GROUPS } from "@/app/router/handles";
import { ComponentPermissionGuard } from "@/components/ComponentPermissionGuard";
import { FeatureBadge } from "@/components/FeatureBadge";
import { ListEmpty, ListResults } from "@/components/ListFeedback";
import { RouterLink } from "@/components/RouterLink";
import { UserCell } from "@/components/UserCell";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { SearchInput } from "@/components/ui/search-input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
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
import { CREATE_USER_PRODUCT_INTRO, useProductIntro } from "@/lib/productIntro";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import { getUserFullNameByType } from "@/stores/modules/v1/common";
import { AccountType, getAccountTypeByEmail } from "@/types";
import { State } from "@/types/proto-es/v1/common_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import type { User } from "@/types/proto-es/v1/user_service_pb";
import { UserSchema } from "@/types/proto-es/v1/user_service_pb";
import { hasWorkspacePermissionV2 } from "@/utils";
import { AADSyncSheet } from "./shared/AADSyncSheet";
import { EditUserSheet } from "./users/EditUserSheet";
import { UserFormSheet } from "./users/UserFormSheet";
import { UserRowMenu } from "./users/UserRowMenu";

// ============================================================
// UserTable
// ============================================================

function UserTable({
  emptyMessage,
  onClear,
  users,
  onUserUpdated,
  onUserEdit,
}: {
  emptyMessage: string;
  onClear?: () => void;
  users: User[];
  onUserUpdated: (user: User, replaces?: User) => void;
  onUserEdit?: (user: User) => void;
}) {
  const { t } = useTranslation();
  const currentUser = useCurrentUser();
  const archiveUser = useAppStore((state) => state.archiveUser);
  const restoreUser = useAppStore((state) => state.restoreUser);
  const batchGetOrFetchGroups = useAppStore(
    (state) => state.batchGetOrFetchGroups
  );
  const deleteServiceAccount = useAppStore(
    (state) => state.deleteServiceAccount
  );
  const undeleteServiceAccount = useAppStore(
    (state) => state.undeleteServiceAccount
  );
  const deleteWorkloadIdentity = useAppStore(
    (state) => state.deleteWorkloadIdentity
  );
  const undeleteWorkloadIdentity = useAppStore(
    (state) => state.undeleteWorkloadIdentity
  );

  // Batch fetch groups when user list changes
  useEffect(() => {
    const allGroupNames = users.flatMap((u) => u.groups);
    if (allGroupNames.length > 0) {
      batchGetOrFetchGroups(allGroupNames);
    }
  }, [users, batchGetOrFetchGroups]);

  const handleDeactivate = async (user: User) => {
    const accountType = getAccountTypeByEmail(user.email);
    const fullName = getUserFullNameByType(user);

    try {
      if (accountType === AccountType.SERVICE_ACCOUNT) {
        await deleteServiceAccount(fullName);
      } else if (accountType === AccountType.WORKLOAD_IDENTITY) {
        await deleteWorkloadIdentity(fullName);
      } else {
        await archiveUser(fullName);
      }

      const updated = create(UserSchema, { ...user, state: State.DELETED });
      onUserUpdated(updated);

      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("common.updated"),
      });
    } catch (error) {
      // The store already surfaced the error; rethrow so the confirm dialog
      // stays open instead of dismissing as if the change had landed.
      throw error;
    }
  };

  const handleRestore = async (user: User) => {
    const accountType = getAccountTypeByEmail(user.email);
    const fullName = getUserFullNameByType(user);

    try {
      if (accountType === AccountType.SERVICE_ACCOUNT) {
        await undeleteServiceAccount(fullName);
      } else if (accountType === AccountType.WORKLOAD_IDENTITY) {
        await undeleteWorkloadIdentity(fullName);
      } else {
        await restoreUser(fullName);
      }

      const updated = create(UserSchema, { ...user, state: State.ACTIVE });
      onUserUpdated(updated);

      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("common.updated"),
      });
    } catch (error) {
      throw error;
    }
  };

  const getViewPermission = (accountType: AccountType) => {
    switch (accountType) {
      case AccountType.SERVICE_ACCOUNT:
        return "bb.serviceAccounts.get";
      case AccountType.WORKLOAD_IDENTITY:
        return "bb.workloadIdentities.get";
      default:
        return "bb.users.get";
    }
  };

  const getAccountTypeLabel = (accountType: AccountType) => {
    switch (accountType) {
      case AccountType.SERVICE_ACCOUNT:
        return t("settings.members.service-account");
      case AccountType.WORKLOAD_IDENTITY:
        return t("settings.members.workload-identity");
      default:
        return "";
    }
  };

  return (
    <div className="border rounded-sm overflow-hidden">
      <Table>
        <TableHeader>
          <TableRow className="bg-control-bg">
            <TableHead className="whitespace-nowrap">
              {t("settings.members.table.account")}
            </TableHead>
            <TableHead className="whitespace-nowrap">
              {t("settings.members.table.groups")}
            </TableHead>
            <TableHead className="text-right whitespace-nowrap">
              {t("common.operations")}
            </TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {users.length === 0 ? (
            <TableRow>
              <TableCell
                colSpan={3}
                className="py-8 text-center text-control-light text-sm"
              >
                <ListEmpty message={emptyMessage} onClear={onClear} />
              </TableCell>
            </TableRow>
          ) : (
            users.map((user) => {
              const accountType = getAccountTypeByEmail(user.email);
              const isDeleted = user.state === State.DELETED;
              const isSelf = currentUser.name === user.name;
              const canView = hasWorkspacePermissionV2(
                getViewPermission(accountType)
              );

              return (
                <TableRow key={user.name} className={listRowStateClassName}>
                  {/* Account column */}
                  <TableCell className="py-2">
                    <UserCell
                      title={user.title}
                      subtitle={user.email}
                      hoverEmail={
                        canView && accountType === AccountType.USER
                          ? user.email
                          : undefined
                      }
                      nameClassName={
                        isDeleted
                          ? "line-through !text-control-light"
                          : undefined
                      }
                      badges={
                        <>
                          {isSelf && <Badge>{t("common.you")}</Badge>}
                          {accountType !== AccountType.USER && (
                            <Badge>{getAccountTypeLabel(accountType)}</Badge>
                          )}
                          {user.mfaEnabled && (
                            <Badge variant="success">
                              {t("two-factor.enabled")}
                            </Badge>
                          )}
                          {user.profile?.source && (
                            <Badge>{user.profile.source}</Badge>
                          )}
                        </>
                      }
                    />
                  </TableCell>

                  {/* Groups column */}
                  <TableCell className="py-2">
                    <UserGroupsCell user={user} />
                  </TableCell>

                  {/* Operations column — the overflow menu is the row's only
                    affordance, so a row has exactly one place to act from. */}
                  <TableCell className="py-2">
                    <div className="flex justify-end">
                      <UserRowMenu
                        user={user}
                        isSelf={isSelf}
                        onUserUpdated={onUserUpdated}
                        onEdit={(u) => onUserEdit?.(u)}
                        onDeactivate={handleDeactivate}
                        onReactivate={handleRestore}
                      />
                    </div>
                  </TableCell>
                </TableRow>
              );
            })
          )}
        </TableBody>
      </Table>
    </div>
  );
}

// ============================================================
// UserGroupsCell
// ============================================================

function UserGroupsCell({ user }: { user: User }) {
  if (!user.groups.length) return <span className="text-control-light">-</span>;
  return (
    <div className="flex flex-wrap gap-x-3 gap-y-1 whitespace-normal wrap-anywhere">
      {user.groups.map((name) => (
        <UserGroupLink key={name} name={name} />
      ))}
    </div>
  );
}

function UserGroupLink({ name }: { name: string }) {
  const group = useAppStore((state) => state.getGroupByIdentifier(name));
  if (!group) return <span>{name}</span>;
  return (
    <RouterLink
      to={{ name: WORKSPACE_ROUTE_GROUPS, query: { name: group.name } }}
      className="text-accent underline underline-offset-2 hover:text-main focus-visible:ring-2 focus-visible:ring-indicator"
    >
      {group.title || name}
    </RouterLink>
  );
}

// ============================================================
// UsersPage (main)
// ============================================================

export function UsersPage() {
  const { t } = useTranslation();
  const listUsers = useAppStore((state) => state.listUsers);

  const isSaaSMode = useAppStore((s) => s.isSaaSMode());

  const hasDirectorySyncFeature = useAppStore((s) =>
    s.hasFeature(PlanFeature.FEATURE_DIRECTORY_SYNC)
  );
  const canAccessSettings = hasWorkspacePermissionV2("bb.settings.get");
  const canCreateUser = hasWorkspacePermissionV2("bb.users.create");

  useProductIntro({
    id: CREATE_USER_PRODUCT_INTRO,
    title: t("workspace-setup-guide.intro.create-user-title"),
    description: t("workspace-setup-guide.intro.create-user-description"),
    disabled: !canCreateUser,
  });

  const [userSearchText, setUserSearchText] = useState("");
  const [userStateFilter, setUserStateFilter] = useState<"active" | "inactive">(
    "active"
  );
  const showInactiveUsers = userStateFilter === "inactive";
  const stateFilterItems = [
    { value: "active", label: t("common.active") },
    { value: "inactive", label: t("common.inactive") },
  ];

  // Drawer visibility
  const [showCreateUserDrawer, setShowCreateUserDrawer] = useState(false);
  const [showAadSyncDrawer, setShowAadSyncDrawer] = useState(false);
  const [editingUser, setEditingUser] = useState<User | undefined>(undefined);

  // Active users paged data
  const fetchActiveUsers = useCallback(
    async (params: { pageSize: number; pageToken: string }) => {
      const result = await listUsers({
        report: { byCaller: true },
        pageSize: params.pageSize,
        pageToken: params.pageToken,
        filter: { query: userSearchText },
      });
      return { list: result.users, nextPageToken: result.nextPageToken };
    },
    [listUsers, userSearchText]
  );

  const hasUserListPermission = hasWorkspacePermissionV2("bb.users.list");
  const activeUsers = usePagedData<User>({
    loadMoreErrorMessage: t("list.append-failed", {
      resource: t("common.users"),
    }),
    sessionKey: "bb.users.active.page-size",
    fetchList: fetchActiveUsers,
    enabled: !isSaaSMode && hasUserListPermission && !showInactiveUsers,
  });

  // Inactive users paged data
  const fetchInactiveUsers = useCallback(
    async (params: { pageSize: number; pageToken: string }) => {
      const result = await listUsers({
        report: { byCaller: true },
        pageSize: params.pageSize,
        pageToken: params.pageToken,
        filter: { query: userSearchText, state: State.DELETED },
        showDeleted: true,
      });
      return { list: result.users, nextPageToken: result.nextPageToken };
    },
    [listUsers, userSearchText]
  );

  const inactiveUsers = usePagedData<User>({
    loadMoreErrorMessage: t("list.append-failed", {
      resource: t("settings.members.inactive-users"),
    }),
    sessionKey: "bb.users.inactive.page-size",
    enabled: !isSaaSMode && hasUserListPermission && showInactiveUsers,
    fetchList: fetchInactiveUsers,
  });

  const handleActiveUserUpdated = (user: User, replaces?: User) => {
    if (replaces && replaces.name !== user.name) {
      activeUsers.removeCache(replaces);
    }
    if (user.state === State.DELETED) {
      // Deactivated: remove from active list, add to inactive list
      activeUsers.removeCache(user);
      inactiveUsers.updateCache([user]);
    } else {
      activeUsers.updateCache([user]);
    }
  };

  const handleInactiveUserUpdated = (user: User, replaces?: User) => {
    if (replaces && replaces.name !== user.name) {
      inactiveUsers.removeCache(replaces);
    }
    if (user.state === State.ACTIVE) {
      // Restored: remove from inactive list, add to active list
      inactiveUsers.removeCache(user);
      activeUsers.updateCache([user]);
    } else {
      inactiveUsers.updateCache([user]);
    }
  };

  const currentUsers = showInactiveUsers ? inactiveUsers : activeUsers;

  return (
    <WorkspacePageLayout>
      {/* Action bar */}
      <WorkspacePageToolbar>
        <div className="flex w-full items-center gap-2 sm:w-auto">
          <SearchInput
            wrapperClassName="min-w-0 flex-1 sm:w-64 sm:flex-none"
            placeholder={t("common.filter-by-name")}
            value={userSearchText}
            onChange={(e) => setUserSearchText(e.target.value)}
          />
          {!isSaaSMode && hasUserListPermission && (
            <Select
              items={stateFilterItems}
              value={userStateFilter}
              onValueChange={(value) => {
                if (value === "active" || value === "inactive") {
                  setUserStateFilter(value);
                }
              }}
            >
              <SelectTrigger
                className="w-28 shrink-0 sm:w-32"
                aria-label={t("common.state")}
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {stateFilterItems.map((item) => (
                  <SelectItem key={item.value} value={item.value}>
                    {item.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          )}
        </div>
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
            data-product-intro-target={CREATE_USER_PRODUCT_INTRO}
            disabled={!canCreateUser}
            onClick={() => setShowCreateUserDrawer(true)}
          >
            <Plus />
            {t("common.create")}
          </Button>
        </div>
      </WorkspacePageToolbar>

      <ComponentPermissionGuard permissions={["bb.users.list"]}>
        <ListResults
          resource={{
            label: showInactiveUsers
              ? t("settings.members.inactive-users")
              : t("common.users"),
          }}
          failure={currentUsers.failure}
          onRetry={currentUsers.retry}
        >
          {currentUsers.isLoading && currentUsers.dataList.length === 0 ? (
            <div className="flex items-center justify-center h-32">
              <div className="animate-spin h-6 w-6 border-2 border-control border-t-transparent rounded-full" />
            </div>
          ) : (
            <>
              <UserTable
                users={currentUsers.dataList}
                emptyMessage={
                  showInactiveUsers
                    ? t("list.no-inactive-users")
                    : t("list.no-active-users")
                }
                onClear={
                  userSearchText.trim()
                    ? () => setUserSearchText("")
                    : undefined
                }
                onUserUpdated={
                  showInactiveUsers
                    ? handleInactiveUserUpdated
                    : handleActiveUserUpdated
                }
                onUserEdit={(user) => setEditingUser(user)}
              />
              <WorkspacePageFooter>
                <PagedTableFooter
                  pageSize={currentUsers.pageSize}
                  pageSizeOptions={currentUsers.pageSizeOptions}
                  onPageSizeChange={currentUsers.onPageSizeChange}
                  hasMore={currentUsers.hasMore}
                  isFetchingMore={currentUsers.isFetchingMore}
                  onLoadMore={currentUsers.loadMore}
                />
              </WorkspacePageFooter>
            </>
          )}
        </ListResults>
      </ComponentPermissionGuard>

      <UserFormSheet
        open={showCreateUserDrawer}
        onClose={() => setShowCreateUserDrawer(false)}
        onCreated={(user) => {
          activeUsers.updateCache([user]);
          setUserStateFilter("active");
        }}
      />

      <EditUserSheet
        open={!!editingUser}
        user={editingUser}
        onClose={() => setEditingUser(undefined)}
        onUpdated={(user) => {
          // updateCache appends when the name is absent, so writing to both
          // lists would file an active user into the inactive one as well.
          if (user.state === State.DELETED) {
            inactiveUsers.updateCache([user]);
          } else {
            activeUsers.updateCache([user]);
          }
        }}
      />

      <AADSyncSheet
        open={showAadSyncDrawer}
        onClose={() => setShowAadSyncDrawer(false)}
      />
    </WorkspacePageLayout>
  );
}
