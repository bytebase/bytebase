# MCP: wider Read-write

Status: proposed · 2026-12-22 · part of the
[MCP enhancement plan](https://github.com/bytebase/bytebase/pull/22430), pull request 17

MCP refuses 103 of the 223 v1 API methods in every mode. **Read-write will serve 67 of them, so that
an agent can do what its user may do in the console, except six groups of actions. A risky action
asks the user to confirm first.** 36 methods stay refused.

This document gives every one of the 103 a refused group, or a capability row, a category and an
answer on asking first. Two later enhancements read it:

- [Skipping confirmations](https://github.com/bytebase/bytebase/pull/22496) takes
  [The actions that ask](#the-actions-that-ask), the list an admin picks from.
- Customized mode takes [The rows](#the-rows) and [Request kinds](#request-kinds), what each of its
  switches turns on.

Nothing is built until the [questions for the owner](#questions-for-the-owner) are answered.

## Decisions

Peter Zhu decided these on 2026-12-22. Everything else here is proposed.

1. Read-write refuses only six groups: user credentials; ending the user's session, membership or
   workspace; an admin connection to a database; sending data to the AI service; billing and
   subscription; and other people's SQL. MCP reads the user's own query history and the saved
   queries they may read.
2. Credentials that are not a user's, such as a service account's or a data source's, are served.
3. `RolloutService/GetTaskRunSession` is served as a read. It also shows the current SQL of the
   sessions in a lock with the task.
4. `AccessGrantService/ActivateAccessGrant` is served, and the API itself activates only a grant
   that was approved.
5. `IssueService/RetryIssueApproval` is served. If the rules find that no approval is needed, that
   is the rules' answer.
6. Each newly served action joins one of the four capability categories, in an existing row where
   one fits.
7. A risky action, such as deleting a project, asks the user to confirm first.
8. The "Change policies" row splits in two: policies for database changes, and policies for data
   access.
9. MCP serves the audit log as the console shows it to the same user, with each entry's request and
   response. Read-only serves it too.
10. Exporting the audit log does not ask.
11. The rest of the four methods served in part today is served, in this pull request.
12. These ask first: restoring a user, a service account, a workload identity or an instance;
    reactivating an access grant; and changing a database's labels or an instance's activation.
13. Read-only serves the new reads.
14. A request that classifies some columns is merged into the stored catalog.
15. A connection approved before this release gains the new actions if it follows the workspace.
    Risky actions still ask.
16. When MCP is limited to some projects, a workspace-wide change is served if it does not affect
    the databases of the projects left out.
17. Rotating the directory sync token is served, and the form warns what its holder can do.

## Rules

- **W1 The user's roles still decide.** Serving a method adds no permission. The mode, the allowed
  projects, the user's roles and the license all still apply, in today's order.
- **W2 A request kind is the unit, not a method.** One method can rename a project or change who
  approves its changes. The row, the confirmation and any refusal follow the kind of request.
- **W3 Every served kind is in exactly one row.** A request of several kinds, such as a batch, needs
  every row it touches, and asks if any part of it asks.
- **W4 What is not known to be safe asks.** On a newly served method, a field, policy type or option
  that the tables below do not name asks first, and so does a field added later. Methods served
  today keep the answer they have: deleting a release, exporting query results and revoking an
  access grant still do not ask.
- **W5 The gate enforces the confirmation.** A tool shows the form, but the gate refuses a request
  that needs a confirmation and carries none. A client that cannot show a form gets a refusal with a
  link to the console. One action keeps its exception: in such a client `query_database` runs a
  statement that may write without asking, as today.
- **W6 The user confirms the request that runs.** The confirmation covers the whole request. Where a
  request replaces a whole list, map, policy or configuration, it also covers the value the user
  saw.
- **W7 A refusal is about the action, not the tool.** An action in a refused group is refused in
  every shape that reaches it, whichever method carries it.

### What asks first

An action asks when it does one of these four things:

1. It deletes something, or cannot be undone.
2. It changes who may do what, or which rules apply.
3. It creates or changes a credential, brings one back, or changes where one is sent.
4. It sends data outside Bytebase.

These meet a rule or come close to one, and do not ask:

| Action | Why not |
|---|---|
| Change who their own saved query is shared with | The user shares SQL they wrote; it opens no data |
| Restore a project | It undoes an archive, and brings back no sign-in |
| Create a project with a title and labels | It has no databases yet; moving one in asks. Each other setting it carries asks as changing it would |
| Test a webhook at its stored address | The address was confirmed, or set in the console |
| List Neon branches | The user's own Neon key goes to Neon, and nothing is stored |
| Export the audit log | It returns the same entries as searching it |

## What stays refused

| Group | Count | Methods |
|---|---|---|
| User credentials | 18 | `AuthService`: `Login`, `Signup`, `Refresh`, `ExchangeToken`, `SwitchWorkspace`, `RequestPasswordReset`, `ResetPassword`, `SendEmailLoginCode` · `UserService`: `CreateUser`, `UpdateUser`, `UpdateEmail`, `ChangePassword`, `RequestReauthCode`, `StartMFAEnrollment`, `EnableMFA`, `DisableMFA`, `ConfirmRecoveryCodes`, `RegenerateRecoveryCodes` |
| Ending the user's session, membership or workspace | 3 | `AuthService/Logout`, `WorkspaceService/LeaveWorkspace`, `WorkspaceService/DeleteWorkspace` |
| An admin connection to a database | 1 | `SQLService/AdminExecute` |
| Sending data to the AI service | 1 | `AIService/Chat` |
| Billing and subscription | 9 | All of `SubscriptionService`: `GetSubscription`, `UploadLicense`, `ListPurchasePlans`, `GetPaymentInfo`, `CreatePurchase`, `UpdatePurchase`, `CancelPurchase`, `VerifyCheckoutSession`, `ExportVCSProviderUsers` |
| Other people's SQL | 3 | `QueryHistoryService/ListQueryHistories`, `SQLService/ListQueryHistories`, `SavedQueryService/ListSavedQueries` |
| No use over MCP | 1 | `SettingService/TestEmailSetting`: it tests a mail setting MCP cannot save, and sends the stored mail password to the host in the request |

`SettingService/UpdateSetting` is served, and still refused for every setting but the approval rules
([Methods served in part today](#methods-served-in-part-today)). So are filing and deciding a role
request. Both go beyond the six groups ([Q2](#questions-for-the-owner)).

These requests to served methods are refused too, the first three by W7:

| Request | Group |
|---|---|
| Any write after which the user is no longer a member of the workspace: `UserService/DeleteUser` on themselves, or a `WorkspaceService/SetIamPolicy`, `UpdateGroup` or `DeleteGroup` that removes their last binding, direct or through a group | Ending the user's membership |
| `IdentityProviderService/TestIdentityProvider` with a user's sign-in: an LDAP user name and password, or an OAuth or OIDC code. Only an LDAP connection can be tested without one | User credentials |
| `SavedQueryService/SetSavedQueryPolicy` on a query someone else created, which a custom role can allow | Other people's SQL |
| `IssueService/RetryIssueApproval` on a role request | Not a group. MCP already refuses to file or decide role requests (`refuseGrantIssueCreation` in `backend/api/v1/mcp_gate.go`), and a retry that finds no approver grants the role |
| `allow_missing` on any method that takes it, except where `administer_workspace` saves the first masking rules, as today | Not a group. It turns an update into a create that sets fields outside the mask. The create method does the same, and its form shows them all |
| `UpdateInstance` or `BatchUpdateInstances` with data sources | Not a group. It replaces the whole list and erases each password the request leaves out. `AddDataSource`, `UpdateDataSource` and `RemoveDataSource` change one at a time |

What depends on stored data, such as a last binding, a query's creator or an issue's type, is
refused in the handler for an MCP session. A membership check runs in the write's transaction.

## The rows

After this change MCP serves 187 methods: 86 as READ and 101 as WRITE. Read-only serves the READ
ones. "Now" and "Added" count methods; a policy method that serves several rows is counted once, in
the last line.

| Category | Tier | Row | Now | Added |
|---|---|---|---|---|
| Databases | read | Read database schemas and data | 13 | 1 |
| Changes and access | read | Read plans, rollouts, issues and access grants | 26 | 1 |
| Workspace | read | Read projects, instances and databases | 19 | 0 |
| Workspace | read | **Read users, service accounts and sign-in providers** | 0 | 7 |
| Workspace | read | **Read and export the audit log** | 0 | 2 |
| Policies | read | Read members, roles and policies | 16 | 1 |
| Databases | write | Run DML and DDL statements | – | – |
| Databases | write | Export query results | 1 | 0 |
| Databases | write | Manage saved queries | 5 | 1 |
| Changes and access | write | Propose and roll out database changes | 26 | 1 |
| Changes and access | write | Approve or reject issues | 2 | 0 |
| Changes and access | write | Manage data access: access grants and masking exemptions | 2 | 1 |
| Workspace | write | **Manage instances and databases** (was "Add and sync") | 5 | 13 |
| Workspace | write | **Manage database groups** | 0 | 3 |
| Workspace | write | **Manage the workspace and its projects** | 0 | 9 |
| Workspace | write | Create workload identities for GitOps | 2 | 0 |
| Workspace | write | **Manage users, service accounts, workload identities and sign-in providers** | 0 | 14 |
| Policies | write | **Manage groups, roles and members** | 0 | 7 |
| Policies | write | **Manage policies for database changes** (from "Change policies") | 1 | 3 |
| Policies | write | **Manage policies for data access** (from "Change policies") | 1 | 1 |
| – | write | `OrgPolicyService` `UpdatePolicy`; `CreatePolicy` and `DeletePolicy` added | 1 | 2 |

Bold marks a new or renamed row. The categories are D16's in
[mcp-capability-ladder.md](mcp-capability-ladder.md). The plan's three names cover them: Database
access; Changes and approvals; and Workspace administration, which holds Workspace and Policies.

**Tier.** A method that only reads is READ, so Read-only serves it. `ListInstanceDatabase` and
`DiscoverNeonBranches` are WRITE all the same: they connect to a server or a service, some with a
credential from the request.

**The floor row** names what no mode serves: *Change the MCP access policy, sign in or change a
user's password, email or MFA, end your session or membership, show a stored secret, open an Admin
mode session, use AI chat, change billing, or read other users' query history.* "Create a
service account key" and "read or export the audit log" leave it.

## Request kinds

One server table maps a procedure and a request to its kinds. A kind names its row, the action it
asks under if it asks, or the reason it is refused. The gate, the confirming tool and later the
Customized switches all read this table, so they cannot disagree. A kind is resolved from the
request alone, by these parts of it:

| Part | Kinds it separates |
|---|---|
| The update mask | Which fields change. An empty mask, or a path not in the tables, asks |
| `validate_only` | Judged as the real request, since validating an instance or a data source connects with its credential |
| `purge`, `force` | A delete asks either way. The form says when it is permanent, and when databases move to the default project |
| Policy type | Which policy row. `CreatePolicy` carries the type in its body; `UpdatePolicy` and `DeletePolicy` in the policy's name |
| An inline value or a typed address | A stored connection or webhook, or one from the request |
| A batch's items | Each item's kinds, together |

These methods carry too little to settle a kind. For them the table returns the possible kinds, the
confirmed decision names one, and the handler checks it against what is stored:

- `ApproveIssue` and `RejectIssue` name an issue, and its type decides the action.
- `ProjectService/SetIamPolicy` carries a whole policy, and only the change from the stored one
  shows whether it is the grant for a new CI identity or another member change.
- `SQLService/Query` checks its own confirmation, as today.

**Policy types.** `CreatePolicy`, `UpdatePolicy` and `DeletePolicy` are served for every type, and
every one asks.

| Policy type | Row | Asks |
|---|---|---|
| `TAG`, which attaches an SQL review config to an environment or project | Manage policies for database changes | `change_sql_review` |
| `REVIEW_RULE`, the review rules switched on | Manage policies for database changes | `change_sql_review` |
| `REVIEW_AI`, the AI review policy | Manage policies for database changes | `change_sql_review` |
| `ROLLOUT_POLICY`, whether tasks start on their own and who may run them | Manage policies for database changes | `change_rollout_policies` |
| `MASKING_RULE` | Manage policies for data access | `change_masking_rules` |
| `DATA_QUERY`, row limit, copying, downloading and use of the admin data source | Manage policies for data access | `change_query_policies` |
| `MASKING_EXEMPTION` | Manage data access | `change_masking_exemptions` |

A row is therefore a set of method-and-kind pairs. The check that every served method is in a row
becomes a check that every pair is, and it moves from the document to a test. An action belongs on
the floor row when no row holds its pair.

## Every newly served method

"Asks" names the action from the next section, or – when the request runs like any other write.
"Selected projects" is the rule when an admin limits MCP to some projects
([mcp-allowed-projects.md](mcp-allowed-projects.md)):

- **Project**: every project the request names must be allowed, on both sides of a move.
- **Workspace**: workspace configuration, served.
- **Instance**: the check a sync has (R4): refused when the instance holds a database of a project
  left out, or could file one in a default project left out.
- **Reach**: refused when the change reaches a project left out, as defined below.
- **Refused**: refused whenever projects are selected.

An archive or purge that moves databases or saved queries to the default project needs that project
to be allowed.

**Reach.** Decision 16 needs a test for changes to people and what they may do. Such a change has
subjects: the users, groups, roles, service accounts or workload identities it creates, changes or
removes. It reaches a project left out when a subject, directly, through a group or through "all
users", is in one of these, before or after the change:

- a workspace role other than Workspace member, since workspace roles apply in every project;
- a role, masking exemption or shared saved query of a project left out, archived ones included.

So creating a group, a custom role or a service account is served, since nothing refers to it yet,
and so is adding it to an allowed project. Changing a group that a left out project uses is refused,
and so is making someone a workspace admin. The handler decides, because the request does not carry
these facts. Two things reach every user and are always refused: a sign-in provider, which can sign
in as anyone, and the directory sync token.

Rules that apply in every project, such as approval and masking rules, are served today under R3
([Q3](#questions-for-the-owner)).

### Reads (READ)

| Method | Row | Asks | Selected projects |
|---|---|---|---|
| `SavedQueryService/GetSavedQueryPolicy` | Read database schemas and data | – | Project |
| `RolloutService/GetTaskRunSession` | Read plans, rollouts, issues and access grants | – | Project and Instance: activity is read for the whole server |
| `UserService/GetUser`, `BatchGetUsers`, `ListUsers` | Read users, service accounts and sign-in providers | – | Workspace |
| `ServiceAccountService/GetServiceAccount`, `ListServiceAccounts` | Same | – | Project, for a project's account; otherwise Workspace |
| `IdentityProviderService/GetIdentityProvider`, `ListIdentityProviders` | Same | – | Workspace |
| `SettingService/ListSettings` | Read members, roles and policies | – | Workspace |
| `AuditLogService/SearchAuditLogs`, `ExportAuditLogs` | Read and export the audit log | – | The request must name an allowed project |

### Databases, changes and access (WRITE)

| Method | Row | Asks | Selected projects |
|---|---|---|---|
| `SavedQueryService/SetSavedQueryPolicy` | Manage saved queries | – | Project |
| `IssueService/RetryIssueApproval` | Propose and roll out database changes | – | Project, and the projects its change touches |
| `AccessGrantService/ActivateAccessGrant` | Manage data access | `reactivate_access_grants` | Project |

### Instances, databases and groups (WRITE)

The first ten lines are "Manage instances and databases"; the last is "Manage database groups".

| Method | Asks | Selected projects |
|---|---|---|
| `InstanceService/UpdateInstance`, `BatchUpdateInstances` | – for only the title, external link, sync interval or labels · `move_databases` for the environment · `change_instance_settings` for activation, synced databases and anything else | Instance |
| `InstanceService/DeleteInstance` | `delete_instances` | Instance |
| `InstanceService/UndeleteInstance` | `delete_instances` | Instance |
| `InstanceService/AddDataSource`, `UpdateDataSource` | `change_connections` | Refused |
| `InstanceService/RemoveDataSource` | `change_connections` | Instance |
| `InstanceService/ListInstanceDatabase` | – for a stored instance · `change_connections` for a connection in the request | Instance; Refused for a connection in the request |
| `InstanceService/DiscoverNeonBranches` | – | Refused |
| `InstanceService/ImportInstances` | `add_instances` | Refused |
| `InstanceService/PrepareSampleProjectInstance` | `add_instances`: a workspace gets one, ever | Refused |
| `DatabaseService/UpdateDatabase`, `BatchUpdateDatabases` | `move_databases`, for the project, the environment and labels | Project |
| `DatabaseGroupService/CreateDatabaseGroup`, `UpdateDatabaseGroup`, `DeleteDatabaseGroup` | `change_database_groups` | Project |

Four of these answers are not obvious:

- **Labels on a database ask.** A database group can select by label (`databaseGroupCELAttributes`
  in `backend/common/cel.go`), so a label can add a database to a change. Labels on an instance do
  not.
- **Activation asks.** Masking skips an instance that is not activated, unless the license covers
  every instance.
- **Restoring an instance asks.** Archiving a workspace instance turns its activation off, and a
  restore does not turn it on, so its data can come back unmasked. The form says so.
- **A new connection is refused under selected projects.** It can point at a server that holds a
  left out project's data. `CreateInstance` is refused for the same reason today.

### The workspace and its projects (WRITE)

| Method | Asks | Selected projects |
|---|---|---|
| `WorkspaceService/UpdateWorkspace`: title and logo | – | Workspace |
| `ProjectService/CreateProject` | – with only a title and labels · otherwise as `UpdateProject` asks for each setting: `change_project_settings`, or `set_just_in_time_access` for access grants | Workspace. The new project is not on the list, so MCP cannot open it until an admin adds it |
| `ProjectService/DeleteProject`, `BatchDeleteProjects` | `delete_projects` | Project |
| `ProjectService/UndeleteProject` | – | Project |
| `ProjectService/AddWebhook`, `RemoveWebhook` | `change_webhooks` | Project |
| `ProjectService/UpdateWebhook` | – for only the title · otherwise `change_webhooks` | Project |
| `ProjectService/TestWebhook` | – for the stored address · `change_webhooks` for one in the request | Project |

### Identities (WRITE)

All are "Manage users, service accounts, workload identities and sign-in providers".

| Method | Asks | Selected projects |
|---|---|---|
| `UserService/DeleteUser`, `UndeleteUser` | `manage_users` | Reach |
| `ServiceAccountService/CreateServiceAccount`, `UpdateServiceAccount`, `DeleteServiceAccount`, `UndeleteServiceAccount` | – for an update of only the title · otherwise `manage_service_accounts` | Project, for a project's account; otherwise Reach |
| `WorkloadIdentityService/UpdateWorkloadIdentity`, `DeleteWorkloadIdentity`, `UndeleteWorkloadIdentity` | – for an update of only the title · otherwise `change_workload_identities` | Project, for a project's identity; otherwise Reach |
| `IdentityProviderService/CreateIdentityProvider`, `UpdateIdentityProvider`, `DeleteIdentityProvider`, `TestIdentityProvider` | `change_sign_in_providers` | Refused |
| `WorkspaceService/RotateDirectorySyncToken` | `rotate_directory_sync_token` | Refused |

Deleting and restoring users and rotating the directory sync token exist only in self-hosted
Bytebase; the API refuses them in Cloud.

### Members and policies (WRITE)

The first three lines are "Manage groups, roles and members".

| Method | Row | Asks | Selected projects |
|---|---|---|---|
| `GroupService/CreateGroup`, `UpdateGroup`, `DeleteGroup` | Groups, roles and members | `change_members` | Reach |
| `RoleService/CreateRole`, `UpdateRole`, `DeleteRole` | Same | `change_roles` | Reach |
| `WorkspaceService/SetIamPolicy` | Same | `change_members` | Reach |
| `ReviewConfigService/CreateReviewConfig`, `UpdateReviewConfig`, `DeleteReviewConfig` | Policies for database changes | `change_sql_review` | Workspace |
| `DatabaseCatalogService/UpdateDatabaseCatalog` | Policies for data access | `change_column_classification` | Project |
| `OrgPolicyService/CreatePolicy`, `DeletePolicy`, and `UpdatePolicy` for the types it refuses today | By policy type | By policy type, above | Project for a project's policy; otherwise Workspace |

## The actions that ask

The first nine names are the ones skipping confirmations already defines, unchanged. The rest are
new. A name covers an action wherever it appears, so an admin decides about "delete projects" once.
Names are part of the API and never change once released.

| Category | Name | What it covers |
|---|---|---|
| Database access | `run_dml_ddl` | A statement that may write |
| Changes and approvals | `decide_changes` | Approve or reject a database change |
| Changes and approvals | `decide_access_requests` | Approve or reject an access request |
| Changes and approvals | `change_masking_exemptions` | Grant or revoke an exemption; now also the `MASKING_EXEMPTION` policy itself |
| Workspace administration | `add_instances` | Add an instance; now also import and the sample instance |
| Workspace administration | `create_workload_identities` | Create an identity for CI |
| Workspace administration | `set_just_in_time_access` | Turn a project's "Allow access grants" on or off |
| Workspace administration | `change_approval_rules` | Approval rules for database changes |
| Workspace administration | `change_masking_rules` | Masking rules; now also creating and deleting the policy |
| Changes and approvals | `reactivate_access_grants` | Give back access that was revoked |
| Workspace administration | `change_connections` | A data source's host, user or password; connecting to a server named in the request |
| Workspace administration | `change_instance_settings` | An instance's activation and which databases it syncs |
| Workspace administration | `delete_instances` | Archive or restore an instance, or delete it for good |
| Workspace administration | `move_databases` | A database's project, environment or labels; an instance's environment |
| Workspace administration | `change_database_groups` | Database groups |
| Workspace administration | `delete_projects` | Archive a project, or delete it for good |
| Workspace administration | `change_project_settings` | A project's rules, such as self-approval and required checks, and its export destination |
| Workspace administration | `change_webhooks` | Where a project's notifications go, and which |
| Workspace administration | `manage_users` | Delete or restore a user |
| Workspace administration | `manage_service_accounts` | Create, re-key, delete or restore a service account |
| Workspace administration | `change_workload_identities` | Change, delete or restore a workload identity |
| Workspace administration | `change_sign_in_providers` | Sign-in providers, and testing one |
| Workspace administration | `rotate_directory_sync_token` | Replace the directory sync token |
| Workspace administration | `change_members` | Members of the workspace or a project, and their roles; groups and their members |
| Workspace administration | `change_roles` | Custom roles |
| Workspace administration | `change_sql_review` | SQL review configs, where each applies, the review rules switched on, and the AI review policy |
| Workspace administration | `change_rollout_policies` | Rollout policies |
| Workspace administration | `change_column_classification` | A column's semantic type and classification |
| Workspace administration | `change_query_policies` | Query data policies |

The names split where an admin would answer differently for an unattended agent. Classifying columns
is routine work for one; changing members is not.

## How a confirmed action asks

`administer_workspace` serves every newly confirmed action. It already takes an operation and its
request body, and serves four changes that way. Those keep the forms and field checks they have.
`call_api` stays the tool for a request that does not ask, and its refusal of one that does names
`administer_workspace`.

For every other action one generic path does the work:

1. **Check** the license, the mode and the allowed projects, as `checkBeforeAsking` does today, so
   the user is not asked about a change that one of these refuses.
2. **Show** the action, the resources, and every field the request changes. For an update that is
   every path in the mask, with a value turned off or cleared shown as such. A secret shows as
   "set", never its value. Where the request replaces a stored value, the form shows what is added,
   removed and changed. A change too long for the form is refused, and the agent is told to split
   it.
3. **Bind** the answer to the request and, for a replacement, to the stored value the form showed.
4. **Make** the write with a confirmed decision. The gate compares the decision with the request. A
   new key or token comes back once, in the tool's result, since no later read returns it.

`MCPConfirmedDecision` in `backend/api/auth/mcp_confirmation.go` gains the action's name and the
request's digest, which the gate checks for these actions. It names one resource today, and a batch
has several.

For a replacement, the handler compares the value under the write's lock with the one the user saw,
as the approval rules do today (`MCPValueDigest`). The digest is of the value as the API returns it,
with secrets blanked.

### Column classification

`UpdateDatabaseCatalog` replaces the whole catalog: what a request leaves out is erased, and with it
the semantic types that masking rules match. An agent that classifies a few columns would unmask the
others. So over MCP:

- The tool reads the stored catalog, applies what the request names, and sends the whole result.
  What the request leaves out keeps what it has, at every level: a table, a column, one field of a
  column, or one property in the nested object schema of a document table.
- A value is removed only by sending it empty. So the tool works from the JSON as sent: once
  decoded, a field left out and an empty one look the same.
- The form lists each column or property with its new semantic type or classification, removals and
  changes first. One form covers a database, however many tables, as far as the form has room.

The API method itself does not change for other callers.

## Behavior per method

### Activating an access grant

`ActivateAccessGrant` sets a grant active whatever its state
(`backend/api/v1/access_grant_service.go`), so today it starts one still waiting for approval. The
handler gains a check, for every caller:

| Grant | Result |
|---|---|
| Revoked, not expired, and its access request was approved | Activated |
| Revoked, and its access request was not approved | Refused. Today a waiting grant can be activated and then revoked, so "revoked" alone proves nothing |
| Pending | Refused: it is waiting for approval |
| Active | Returned unchanged |
| Expired | Refused: ask for a new one |

The console offers this for a revoked grant only, so nothing it offers for an approved one changes.
The check reads the approval of the issue linked to the grant. It belongs in the handler and not in
the helper it calls, because an approved request uses the same helper to activate its pending grant
(`completeAccessRequestIssue` in `backend/api/v1/issue_hook.go`). The method's comment, "Activates a
pending access grant", changes with it.

### Re-checking an issue's approval

Only the issue's creator may retry, and a check that already finished for the current plan is not
run again. When finding an approver fails, the product does not fall back to "approved":

| What happens | Result |
|---|---|
| The rules cannot be read, or a rule does not compile | The retry fails, nothing is saved, and the issue keeps waiting |
| No rule matches, or the license has no approval workflow | No approval is needed. This is the rules' answer, on any path |
| A rule fails while it is evaluated | That rule is skipped and the next one decides. Also true on any path |

The server already retries on its own, so MCP gains speed here and no new outcome. An access request
cannot pass through: its check is marked finished when the request is created, so a retry does
nothing. A role request could, so MCP refuses it, as listed above.

### The audit log

MCP returns what the console shows the same user: every entry with its request, response and status.
The user's own permission decides which log they read, `bb.auditLogs.search` or
`bb.auditLogs.export` on the workspace or a project. That brings three things with it:

- **Other people's SQL.** A query's entry holds its statement. This is the one exception to the last
  group of decision 1 ([Q4](#questions-for-the-owner)).
- **Older credentials.** Entries written before today's redaction can hold one
  ([audit-payload-redaction-from-proto.md](audit-payload-redaction-from-proto.md)). The console
  shows them too, and that document says to treat them as disclosed and rotate them.
- **Names from other projects.** Under selected projects, a batch's entry in an allowed project can
  name the other projects the batch touched.

### Reading a task run's session

`GetTaskRunSession` checks the task in the request, but not that the task run belongs to it, and it
finds the session by the run's number alone (`TaskRunApplicationName` in
`backend/plugin/db/driver.go`). Runs of two projects can share a number. So today a request can
return another project's session on the same server. Decision 3 serves the task's own session, so
the handler checks that the run belongs to the task, and the session's name gains the project, for
every caller.

### Reads that could return a secret

Each newly served read was checked against its handler.

| Read | Result |
|---|---|
| Users | No password, MFA secret or recovery code. Returns email, phone, last sign-in and whether MFA is on |
| Service accounts | The key is returned only when made, never by a read |
| Sign-in providers | The client secret and bind password are blanked |
| `ListSettings` | Returns all ten settings, among them AI, chat app and mail. Over MCP it returns the four that `GetSetting` serves (`mcpReadableSettings` in `backend/api/auth/auth.go`), with masking salts removed the same way |
| `GetTaskRunSession` | Current SQL of the task's session and those in a lock with it, by decision 3 |
| `ListInstanceDatabase`, saved query policy | No secret |
| Audit log | As the console shows it, above |

## Methods served in part today

Some served methods are refused for most requests. Decision 1 names six groups, and these requests
are in none of them. Decision 11 serves them in this pull request too.

| Method | Served today | Would add | Row and action |
|---|---|---|---|
| `ProjectService/UpdateProject` | The "Allow access grants" switch | Every other field. The title, labels, issue labels, retry policy and parallel tasks do not ask; the rest do, such as self-approval, required checks, how many databases a check samples, and the export destination | Manage the workspace and its projects · `change_project_settings` |
| `ProjectService/SetIamPolicy` | The role grant for a new CI identity | Any change to a project's members | Manage groups, roles and members · `change_members` |
| `InstanceService/CreateInstance` | PostgreSQL with a password, in a project | Every engine, sign-in type and parent | Manage instances and databases · `add_instances` |
| `WorkloadIdentityService/CreateWorkloadIdentity` | GitHub and GitLab, one repository | Every provider and pattern | Create workload identities · `create_workload_identities` |

`SettingService/UpdateSetting` stays as it is: over MCP it changes only the approval rules. The
other settings include the MCP access policy itself, the list of confirmations people may skip, and
the AI, chat app and mail secrets. Deciding a role request also stays refused.

## The consent page

The page is redesigned in [#22486](https://github.com/bytebase/bytebase/pull/22486) (its spec's
D-numbers are used here), and this pull request builds on it. It shows the same rows as the settings
page, so most of it follows by itself.

| Part | Change |
|---|---|
| Full list | 20 capabilities, not 13: "All 20" for Read and write, "6 of 20" for Read only. D12, the States table and the tests say 13 today |
| "This session may not" | The floor row's new text, shared with the settings page |
| Summary | "Workspace administration" gains a line in view without opening the list: it includes users, roles and sign-in providers |
| Caution | It says today that write queries run without asking in a client that can't ask. That stays true. It adds that other risky changes ask first, and are refused there |
| Projects picked | Its line "Workspace settings are not limited." becomes "Only the projects you pick. Workspace changes that affect other projects are refused." |

**A connection approved before this release** as Read only stays so, and gains only the new reads.
One that stores `mcp:read-write`, or no mode, follows the workspace (D15), so it gains the new
actions with no new consent. Each change to users, roles or sign-in asks the user first, so none
happens unseen.

## Risks

- **Credentials that outlive MCP's limits.** A new service account key or directory sync token is
  returned to the agent, and works on the API directly, where the mode, the allowed projects and
  confirmations do not apply. The directory sync token can create users and change a user's email,
  which MCP itself refuses. Nothing here limits a credential afterwards, so the form says what it
  can do.
- **Stored secrets sent to a new address.** A data source or sign-in provider update that changes
  the host and sends no password keeps the stored one, and testing an LDAP provider does the same.
  The form names the host that will receive it.
- **Instructions hidden in data.** An agent reads query results and issue text that others wrote,
  and such text can now ask for more. The confirmation is the defense, so it shows what the request
  does, taken from the request and never from the agent's description. An action that an admin lets
  people skip loses that defense.
- **A confirmation is not a limit.** The user's own client answers the form. An admin who wants no
  agent to do something uses Read-only now, and Customized later.
- **Upgrade.** The plan says an upgrade changes nothing by itself, and this is an exception. A
  Read-write workspace gains every action here, and a Read-only one gains the twelve reads, on
  connections already approved, unless a connection is itself Read only. Until Customized, Read-only
  is the only way to refuse the writes. The release note says so. During a rolling upgrade an older
  server refuses the new actions.

## Scope

One pull request, by the plan's rule. It changes:

- **Method classes.** The `mcp_method_class` annotations in `proto/v1/v1/`, their denial reasons,
  and the comments in `annotation.proto` that say these classes are never served. The remaining
  reasons match the refused groups. The classification test data is regenerated.
- **Gate.** The request-kind table beside `mcpRequestShapeRefusals` in `backend/api/v1/mcp_gate.go`,
  which takes over its confirmation entries; the request digest.
- **Project limit.** An entry per method in `backend/api/v1/mcp_project_limit.go`. A served method
  with none is refused. The shared-instance check reads only sync requests today, and learns to find
  the instance in the new ones.
- **Tools.** The generic path in `administer_workspace`, its catalog merge, and shorter
  descriptions. What an agent needs to know about one operation moves to the notes in `search_api`.
- **Handlers.** `ActivateAccessGrant`'s check; `GetTaskRunSession`'s; the stored-value check for
  each replacement above; the reach test; `ListSettings` for an MCP session.
- **Audit.** `ListInstanceDatabase`, `TestIdentityProvider` and `TestWebhook` record no audit entry
  today, and a successful `validate_only` call is skipped. Each is recorded when the user confirmed
  it.
- **Pages.** The rows in `frontend/src/components/mcp/mcpCapabilityRows.ts`, their titles, the
  summaries and the floor row in five locales. The MCP settings page reads them, and the consent
  page changes as above.
- **In-console agent.** It runs every READ method without asking, through the user's own session,
  where MCP's narrowing does not apply. `apiCallNeedsConfirmation` in
  `frontend/src/modules/agent/logic/tools/apiMethodClass.ts` gains an exception for `ListSettings`,
  as it has for `GetSetting`. The other new reads return the same to both.
- **Ladder.** The row table, D15, D16 and the counts in
  [mcp-capability-ladder.md](mcp-capability-ladder.md), and its "Keeping the rows true" steps, which
  now start from the request-kind table. The docs site's table follows.

Not in scope: the switches of Customized mode, skipping a confirmation, tools for single methods,
and the MCP access policy, which no MCP call changes.

## Test plan

- **Tables.** Every READ and WRITE method has a kind, a row and a project-limit entry. Every action
  name has a kind that asks, and every asking kind has a name. Every update-mask path of a served
  method is named, or asks.
- **Gate.** For each action: refused without a confirmation, and refused with one for another
  request, another resource or an older stored value. Each refused kind is refused with a
  confirmation too. A batch with one asking item asks.
- **Forms.** A stored secret never appears in a form, a result or an audit entry; a new key or token
  appears in its own result and nowhere else. A replacement names what it removes. A client without
  forms is refused with the console's link, except for a direct statement.
- **Selected projects.** Each entry, with a request for an allowed project, one left out, and one
  that spans both. The reach test, for each kind of subject: in no project, in an allowed one, in
  one left out, and there through a group or "all users".
- **Handlers**, against PostgreSQL: each grant state for `ActivateAccessGrant`, over MCP and not,
  with one activated and revoked before approval; a user's last membership removed directly and
  through a group; a retry on each issue type; the session of a run with the same number in another
  project; sharing a saved query as its creator and as someone else; a catalog request that keeps
  other columns, a column's semantic type when only its classification is sent, and the other
  properties of an object schema; a change between the form and the write; `ListSettings`, over MCP
  and not; the audit log, the same over both.
- **By hand**, in one client with forms and one without: classify columns across tables, delete a
  project, rotate a service account key.

## Questions for the owner

The tables above do not include these yet.

1. **The rows and the action names.** What joins an existing row, and what stays a row and an action
   of its own. A proposal is with the owner, and the tables above change with the answer.
2. **Requests refused beyond the six groups.** Every setting but the approval rules; filing,
   deciding or retrying a role request; and testing the mail setting. Recommended: serve the three
   settings that hold no secret and that classifying columns or moving databases needs, which are
   environments, semantic types and data classification. Serve role requests too, asking first,
   since decision 11 lets MCP change a project's members directly. Keep refusing the rest: the MCP
   policy could widen itself, the AI, chat app, mail and export settings hold secrets, the workspace
   profile holds the sign-in rules, and the mail test sends a stored password.
3. **Rules for every project, under selected projects.** Approval rules, masking rules, and
   workspace and environment policies apply to the projects left out too, and MCP can change them
   today. Decision 16 read strictly refuses them. Recommended: refuse them, so that one sentence
   describes the limit.
4. **Other people's SQL outside the audit log.** The audit log now shows it to whoever may read the
   log. Keep refusing the three lists of other people's queries, or serve them to users who can see
   them in the console? Recommended: serve them, by the same reasoning as decision 9.
