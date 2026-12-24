# MCP method classification

Rendered from the `bytebase.v1.mcp_method_class` and `mcp_denial_reason`
annotations on the v1 RPCs. The annotations are the source of
truth; this file is a reviewable view of them and nothing reads it at runtime.

Regenerate with:

```
MCP_INVENTORY=write go test ./backend/api/v1/ -run TestMCPClassificationInventory
```

Every class is enforced by the MCP gate. READ and WRITE are the serving classes a
workspace's MCP capability ceiling selects between; EXCLUDED and FORBIDDEN are
served by no ceiling.

| Class | Methods | Meaning |
|---|---|---|
| READ | 87 | served to a read-only session and above |
| WRITE | 102 | served to a read-write session only |
| EXCLUDED | 13 | served by no ceiling this phase ships |
| FORBIDDEN | 21 | never served, whatever the ceiling |
| MCP_METHOD_CLASS_UNSPECIFIED | 0 | unclassified — CI rejects this, and the gate refuses it |
| **total** | **223** | |

| Method | Class | Reason | Permission |
|---|---|---|---|
| AIService/Chat | EXCLUDED | SENDS_DATA_TO_A_THIRD_PARTY | — |
| AccessGrantService/ActivateAccessGrant | WRITE | — | bb.accessGrants.activate |
| AccessGrantService/CreateAccessGrant | WRITE | — | bb.accessGrants.create |
| AccessGrantService/GetAccessGrant | READ | — | bb.accessGrants.get |
| AccessGrantService/ListAccessGrants | READ | — | bb.accessGrants.list |
| AccessGrantService/RevokeAccessGrant | WRITE | — | bb.accessGrants.revoke |
| AccessGrantService/SearchMyAccessGrants | READ | — | bb.accessGrants.get |
| ActuatorService/GetActuatorInfo | READ | — | — |
| AuditLogService/ExportAuditLogs | READ | — | bb.auditLogs.export |
| AuditLogService/SearchAuditLogs | READ | — | bb.auditLogs.search |
| AuthService/ExchangeToken | FORBIDDEN | MINTS_CREDENTIAL | — |
| AuthService/GetAuthenticationInfo | READ | — | — |
| AuthService/Login | FORBIDDEN | MINTS_CREDENTIAL | — |
| AuthService/Logout | FORBIDDEN | ENDS_SESSION | — |
| AuthService/Refresh | FORBIDDEN | MINTS_CREDENTIAL | — |
| AuthService/RequestPasswordReset | FORBIDDEN | RESETS_CREDENTIAL | — |
| AuthService/ResetPassword | FORBIDDEN | RESETS_CREDENTIAL | — |
| AuthService/SendEmailLoginCode | FORBIDDEN | RESETS_CREDENTIAL | — |
| AuthService/Signup | FORBIDDEN | MINTS_CREDENTIAL | — |
| AuthService/SwitchWorkspace | FORBIDDEN | MINTS_CREDENTIAL | — |
| CelService/BatchDeparse | READ | — | — |
| CelService/BatchParse | READ | — | — |
| ChangelogService/GetChangelog | READ | — | bb.changelogs.get |
| ChangelogService/ListChangelogs | READ | — | bb.changelogs.list |
| DatabaseCatalogService/GetDatabaseCatalog | READ | — | bb.databaseCatalogs.get |
| DatabaseCatalogService/UpdateDatabaseCatalog | WRITE | — | bb.databaseCatalogs.update |
| DatabaseGroupService/CreateDatabaseGroup | WRITE | — | bb.databaseGroups.create |
| DatabaseGroupService/DeleteDatabaseGroup | WRITE | — | bb.databaseGroups.delete |
| DatabaseGroupService/GetDatabaseGroup | READ | — | bb.databaseGroups.get |
| DatabaseGroupService/ListDatabaseGroups | READ | — | bb.databaseGroups.list |
| DatabaseGroupService/UpdateDatabaseGroup | WRITE | — | bb.databaseGroups.update |
| DatabaseService/BatchGetDatabases | READ | — | bb.databases.get |
| DatabaseService/BatchSyncDatabases | WRITE | — | bb.databases.sync |
| DatabaseService/BatchUpdateDatabases | WRITE | — | bb.databases.update |
| DatabaseService/DiffMetadata | WRITE | — | bb.databases.diffMetadata |
| DatabaseService/DiffSchema | WRITE | — | bb.databases.get |
| DatabaseService/GetDatabase | READ | — | bb.databases.get |
| DatabaseService/GetDatabaseMetadata | READ | — | bb.databases.getSchema |
| DatabaseService/GetDatabaseSDLSchema | READ | — | bb.databases.getSchema |
| DatabaseService/GetDatabaseSchema | READ | — | bb.databases.getSchema |
| DatabaseService/GetSchemaString | READ | — | bb.databases.getSchema |
| DatabaseService/ListDatabases | READ | — | bb.databases.list |
| DatabaseService/SearchDatabases | READ | — | bb.databases.get |
| DatabaseService/SyncDatabase | WRITE | — | bb.databases.sync |
| DatabaseService/UpdateDatabase | WRITE | — | bb.databases.update |
| GroupService/BatchGetGroups | READ | — | bb.groups.get |
| GroupService/CreateGroup | WRITE | — | bb.groups.create |
| GroupService/DeleteGroup | WRITE | — | bb.groups.delete |
| GroupService/GetGroup | READ | — | bb.groups.get |
| GroupService/ListGroups | READ | — | bb.groups.list |
| GroupService/SearchGroups | READ | — | bb.groups.get |
| GroupService/UpdateGroup | WRITE | — | bb.groups.update |
| IdentityProviderService/CreateIdentityProvider | WRITE | — | bb.identityProviders.create |
| IdentityProviderService/DeleteIdentityProvider | WRITE | — | bb.identityProviders.delete |
| IdentityProviderService/GetIdentityProvider | READ | — | bb.identityProviders.get |
| IdentityProviderService/ListIdentityProviders | READ | — | bb.identityProviders.list |
| IdentityProviderService/TestIdentityProvider | WRITE | — | bb.identityProviders.update |
| IdentityProviderService/UpdateIdentityProvider | WRITE | — | bb.identityProviders.update |
| InstanceRoleService/ListInstanceRoles | READ | — | bb.instanceRoles.list |
| InstanceService/AddDataSource | WRITE | — | bb.instances.update |
| InstanceService/BatchSyncInstances | WRITE | — | bb.instances.sync |
| InstanceService/BatchUpdateInstances | WRITE | — | bb.instances.update |
| InstanceService/CreateInstance | WRITE | — | bb.instances.create |
| InstanceService/DeleteInstance | WRITE | — | bb.instances.delete |
| InstanceService/DiscoverNeonBranches | WRITE | — | bb.instances.create |
| InstanceService/GetInstance | READ | — | bb.instances.get |
| InstanceService/ImportInstances | WRITE | — | bb.instances.create |
| InstanceService/ListInstanceDatabase | WRITE | — | bb.instances.get |
| InstanceService/ListInstances | READ | — | bb.instances.list |
| InstanceService/PrepareSampleProjectInstance | WRITE | — | bb.instances.create |
| InstanceService/RemoveDataSource | WRITE | — | bb.instances.update |
| InstanceService/SyncInstance | WRITE | — | bb.instances.sync |
| InstanceService/UndeleteInstance | WRITE | — | bb.instances.undelete |
| InstanceService/UpdateDataSource | WRITE | — | bb.instances.update |
| InstanceService/UpdateInstance | WRITE | — | bb.instances.update |
| IssueService/ApproveIssue | WRITE | — | — |
| IssueService/BatchUpdateIssuesStatus | WRITE | — | bb.issues.update |
| IssueService/CreateIssue | WRITE | — | bb.issues.create |
| IssueService/CreateIssueComment | WRITE | — | bb.issueComments.create |
| IssueService/GetIssue | READ | — | bb.issues.get |
| IssueService/GetIssueComment | READ | — | bb.issueComments.list |
| IssueService/GetReviewRun | READ | — | bb.reviewRuns.get |
| IssueService/ListIssueComments | READ | — | bb.issueComments.list |
| IssueService/ListIssues | READ | — | bb.issues.list |
| IssueService/RejectIssue | WRITE | — | — |
| IssueService/RequestIssue | WRITE | — | — |
| IssueService/RetryIssueApproval | WRITE | — | — |
| IssueService/RunReview | WRITE | — | bb.reviewRuns.run |
| IssueService/SearchIssues | READ | — | bb.issues.get |
| IssueService/UpdateIssue | WRITE | — | bb.issues.update |
| IssueService/UpdateIssueComment | WRITE | — | bb.issueComments.update |
| OrgPolicyService/CreatePolicy | WRITE | — | bb.policies.create |
| OrgPolicyService/DeletePolicy | WRITE | — | bb.policies.delete |
| OrgPolicyService/GetPolicy | READ | — | bb.policies.get |
| OrgPolicyService/ListPolicies | READ | — | bb.policies.list |
| OrgPolicyService/UpdatePolicy | WRITE | — | bb.policies.update |
| PlanService/CancelPlanCheckRun | WRITE | — | bb.planCheckRuns.run |
| PlanService/CreatePlan | WRITE | — | bb.plans.create |
| PlanService/GetPlan | READ | — | bb.plans.get |
| PlanService/GetPlanCheckRun | READ | — | bb.planCheckRuns.get |
| PlanService/ListPlans | READ | — | bb.plans.list |
| PlanService/RunPlanChecks | WRITE | — | bb.planCheckRuns.run |
| PlanService/UpdatePlan | WRITE | — | bb.plans.update |
| ProjectService/AddWebhook | WRITE | — | bb.projects.update |
| ProjectService/BatchDeleteProjects | WRITE | — | bb.projects.delete |
| ProjectService/BatchGetProjects | READ | — | bb.projects.get |
| ProjectService/CreateProject | WRITE | — | bb.projects.create |
| ProjectService/DeleteProject | WRITE | — | bb.projects.delete |
| ProjectService/GetIamPolicy | READ | — | bb.projects.getIamPolicy |
| ProjectService/GetProject | READ | — | bb.projects.get |
| ProjectService/ListProjects | READ | — | bb.projects.list |
| ProjectService/RemoveWebhook | WRITE | — | bb.projects.update |
| ProjectService/SearchProjects | READ | — | — |
| ProjectService/SetIamPolicy | WRITE | — | bb.projects.setIamPolicy |
| ProjectService/TestWebhook | WRITE | — | bb.projects.update |
| ProjectService/UndeleteProject | WRITE | — | bb.projects.undelete |
| ProjectService/UpdateProject | WRITE | — | bb.projects.update |
| ProjectService/UpdateWebhook | WRITE | — | bb.projects.update |
| QueryHistoryService/GetQueryHistory | READ | — | — |
| QueryHistoryService/ListQueryHistories | EXCLUDED | READS_OTHER_USERS_SQL | bb.queryHistories.list |
| QueryHistoryService/SearchQueryHistories | READ | — | — |
| ReleaseService/CheckRelease | WRITE | — | bb.releases.check |
| ReleaseService/CreateRelease | WRITE | — | bb.releases.create |
| ReleaseService/DeleteRelease | WRITE | — | bb.releases.delete |
| ReleaseService/GetRelease | READ | — | bb.releases.get |
| ReleaseService/ListReleaseCategories | READ | — | bb.releases.list |
| ReleaseService/ListReleases | READ | — | bb.releases.list |
| ReleaseService/UndeleteRelease | WRITE | — | bb.releases.undelete |
| ReleaseService/UpdateRelease | WRITE | — | bb.releases.update |
| ReviewConfigService/CreateReviewConfig | WRITE | — | bb.reviewConfigs.create |
| ReviewConfigService/DeleteReviewConfig | WRITE | — | bb.reviewConfigs.delete |
| ReviewConfigService/GetReviewConfig | READ | — | bb.reviewConfigs.get |
| ReviewConfigService/ListReviewConfigs | READ | — | bb.reviewConfigs.list |
| ReviewConfigService/UpdateReviewConfig | WRITE | — | bb.reviewConfigs.update |
| RevisionService/BatchCreateRevisions | WRITE | — | bb.revisions.create |
| RevisionService/DeleteRevision | WRITE | — | bb.revisions.delete |
| RevisionService/GetRevision | READ | — | bb.revisions.get |
| RevisionService/ListRevisions | READ | — | bb.revisions.list |
| RoleService/CreateRole | WRITE | — | bb.roles.create |
| RoleService/DeleteRole | WRITE | — | bb.roles.delete |
| RoleService/GetRole | READ | — | bb.roles.get |
| RoleService/ListRoles | READ | — | bb.roles.list |
| RoleService/UpdateRole | WRITE | — | bb.roles.update |
| RolloutService/BatchCancelTaskRuns | WRITE | — | — |
| RolloutService/BatchRunTasks | WRITE | — | — |
| RolloutService/BatchSkipTasks | WRITE | — | — |
| RolloutService/CreateRollout | WRITE | — | — |
| RolloutService/GetRollout | READ | — | bb.rollouts.get |
| RolloutService/GetTaskRun | READ | — | bb.taskRuns.list |
| RolloutService/GetTaskRunLog | READ | — | bb.taskRuns.list |
| RolloutService/GetTaskRunSession | READ | — | bb.taskRuns.list |
| RolloutService/ListRollouts | READ | — | bb.rollouts.list |
| RolloutService/ListTaskRuns | READ | — | bb.taskRuns.list |
| RolloutService/PreviewTaskRunRollback | READ | — | bb.taskRuns.list |
| SQLService/AdminExecute | EXCLUDED | OPENS_AN_ADMIN_CONNECTION | bb.sql.admin |
| SQLService/Export | WRITE | — | bb.databases.get |
| SQLService/GetQueryHistory | READ | — | — |
| SQLService/ListQueryHistories | EXCLUDED | READS_OTHER_USERS_SQL | bb.queryHistories.list |
| SQLService/Query | READ | — | bb.databases.get |
| SQLService/SearchQueryHistories | READ | — | — |
| SavedQueryService/CreateSavedQuery | WRITE | — | bb.savedQueries.create |
| SavedQueryService/DeleteSavedQuery | WRITE | — | — |
| SavedQueryService/GetSavedQuery | READ | — | — |
| SavedQueryService/GetSavedQueryPolicy | READ | — | — |
| SavedQueryService/ListSavedQueries | EXCLUDED | READS_OTHER_USERS_SQL | bb.savedQueries.list |
| SavedQueryService/MoveMySavedQueries | WRITE | — | — |
| SavedQueryService/SearchSavedQueries | READ | — | — |
| SavedQueryService/SearchSavedQueryFolders | READ | — | — |
| SavedQueryService/SetSavedQueryPolicy | WRITE | — | — |
| SavedQueryService/UpdateSavedQuery | WRITE | — | — |
| SavedQueryService/UpdateSavedQueryStar | WRITE | — | — |
| ServiceAccountService/CreateServiceAccount | WRITE | — | bb.serviceAccounts.create |
| ServiceAccountService/DeleteServiceAccount | WRITE | — | bb.serviceAccounts.delete |
| ServiceAccountService/GetServiceAccount | READ | — | bb.serviceAccounts.get |
| ServiceAccountService/ListServiceAccounts | READ | — | bb.serviceAccounts.list |
| ServiceAccountService/UndeleteServiceAccount | WRITE | — | bb.serviceAccounts.undelete |
| ServiceAccountService/UpdateServiceAccount | WRITE | — | bb.serviceAccounts.update |
| SettingService/GetSetting | READ | — | bb.settings.get |
| SettingService/ListSettings | READ | — | bb.settings.list |
| SettingService/TestEmailSetting | WRITE | — | bb.settings.set |
| SettingService/UpdateSetting | WRITE | — | bb.settings.set |
| SheetService/BatchCreateSheets | WRITE | — | bb.sheets.create |
| SheetService/CreateSheet | WRITE | — | bb.sheets.create |
| SheetService/GetSheet | READ | — | bb.sheets.get |
| SubscriptionService/CancelPurchase | EXCLUDED | MANAGES_BILLING | bb.subscription.manage |
| SubscriptionService/CreatePurchase | EXCLUDED | MANAGES_BILLING | bb.subscription.manage |
| SubscriptionService/ExportVCSProviderUsers | EXCLUDED | MANAGES_BILLING | bb.subscription.manage |
| SubscriptionService/GetPaymentInfo | EXCLUDED | MANAGES_BILLING | bb.subscription.manage |
| SubscriptionService/GetSubscription | READ | — | — |
| SubscriptionService/ListPurchasePlans | EXCLUDED | MANAGES_BILLING | — |
| SubscriptionService/UpdatePurchase | EXCLUDED | MANAGES_BILLING | bb.subscription.manage |
| SubscriptionService/UploadLicense | EXCLUDED | MANAGES_BILLING | bb.subscription.manage |
| SubscriptionService/VerifyCheckoutSession | EXCLUDED | MANAGES_BILLING | bb.subscription.manage |
| UserService/BatchGetUsers | READ | — | bb.users.get |
| UserService/ChangePassword | FORBIDDEN | TAKES_OVER_ACCOUNT | — |
| UserService/ConfirmRecoveryCodes | FORBIDDEN | TAKES_OVER_ACCOUNT | — |
| UserService/CreateUser | FORBIDDEN | MINTS_CREDENTIAL_FOR_OTHERS | bb.users.create |
| UserService/DeleteUser | WRITE | — | — |
| UserService/DisableMFA | FORBIDDEN | TAKES_OVER_ACCOUNT | — |
| UserService/EnableMFA | FORBIDDEN | TAKES_OVER_ACCOUNT | — |
| UserService/GetCurrentUser | READ | — | — |
| UserService/GetUser | READ | — | bb.users.get |
| UserService/ListUsers | READ | — | bb.users.list |
| UserService/RegenerateRecoveryCodes | FORBIDDEN | MINTS_CREDENTIAL | — |
| UserService/RequestReauthCode | FORBIDDEN | RESETS_CREDENTIAL | — |
| UserService/StartMFAEnrollment | FORBIDDEN | MINTS_CREDENTIAL | — |
| UserService/UndeleteUser | WRITE | — | — |
| UserService/UpdateEmail | FORBIDDEN | MINTS_CREDENTIAL_FOR_OTHERS | bb.users.updateEmail |
| UserService/UpdateUser | FORBIDDEN | TAKES_OVER_ACCOUNT | — |
| WorkloadIdentityService/CreateWorkloadIdentity | WRITE | — | bb.workloadIdentities.create |
| WorkloadIdentityService/DeleteWorkloadIdentity | WRITE | — | bb.workloadIdentities.delete |
| WorkloadIdentityService/GetWorkloadIdentity | READ | — | bb.workloadIdentities.get |
| WorkloadIdentityService/ListWorkloadIdentities | READ | — | bb.workloadIdentities.list |
| WorkloadIdentityService/UndeleteWorkloadIdentity | WRITE | — | bb.workloadIdentities.undelete |
| WorkloadIdentityService/UpdateWorkloadIdentity | WRITE | — | bb.workloadIdentities.update |
| WorkspaceService/DeleteWorkspace | FORBIDDEN | ENDS_MEMBERSHIP | bb.workspaces.delete |
| WorkspaceService/GetIamPolicy | READ | — | bb.workspaces.getIamPolicy |
| WorkspaceService/GetWorkspace | READ | — | — |
| WorkspaceService/LeaveWorkspace | FORBIDDEN | ENDS_MEMBERSHIP | — |
| WorkspaceService/ListWorkspaces | READ | — | — |
| WorkspaceService/RotateDirectorySyncToken | WRITE | — | bb.workspaces.rotateDirectorySyncToken |
| WorkspaceService/SetIamPolicy | WRITE | — | bb.workspaces.setIamPolicy |
| WorkspaceService/UpdateWorkspace | WRITE | — | bb.workspaces.update |
