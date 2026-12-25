# MCP: wider Read-write

Status: implemented in this pull request · 2026-12-23 · part of the [MCP enhancement
plan](https://github.com/bytebase/bytebase/pull/22430), pull request 17

MCP refuses 103 of the 223 v1 API methods in every mode. **Read-write will serve 71 of them, so that
an agent can do what its user may do in the console, except six groups of actions and the MCP
access policy. A risky action asks the user to confirm first.** 32 methods stay refused.

This document gives every one of the 103 a refused group, or a capability row, a category and an
answer on asking first. Two later enhancements read it:

- [Skipping confirmations](https://github.com/bytebase/bytebase/pull/22496) takes
  [The actions that ask](#the-actions-that-ask), the list an admin picks from.
- Customized mode takes [The rows](#the-rows) and [Request kinds](#request-kinds), what each of its
  switches turns on.

## Decisions

Peter Zhu decided these on 2026-12-22 and 2026-12-23. He approved the rest with this document.

1. Read-write refuses only six groups: user credentials; ending the user's session, membership or
   workspace; an admin connection to a database; sending data to the AI service; billing and
   subscription; and listing other people's unshared saved queries.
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
16. The project limit covers data, not people. With only some projects allowed, MCP still changes
    users, groups, roles and sign-in, and refuses a change to databases that reaches a project left
    out, such as moving a database there.
17. Rotating the directory sync token is served, and the form warns what its holder can do.
18. MCP changes every setting except the MCP access policy, and tests the mail setting. Only the
    console changes that policy, so an agent cannot loosen its own limits.
19. Filing, deciding and retrying a role request are served.
20. One row manages projects, with archiving and deleting. One manages instances, with deleting.
21. Service accounts and workload identities share a row.
22. Users, members and groups share a row. Custom roles are another, and sign-in another.
23. A confirmation's title keeps to the length limits today's forms follow.
24. The confirmations follow the rows. An action that asks does so under the row it is in.
25. MCP lists other people's query history to a user whose role may see it. The console has no page
    for it, but the API was built because a customer needed it. It joins "Read the audit log", which
    already shows the same SQL, and each such read is recorded in the audit log, for direct API calls
    too. Other people's unshared saved queries are drafts, so MCP never lists them. A role that covers
    every saved query in a project opens one by its name, as the console does from its link.
26. An access request and a role request follow one rule. One that needs an approver waits, even
    when nobody holds the approver's role. One that needs no approval goes through.
    That includes a workspace with no rule for it, as in the console: Bytebase cannot tell whether
    that was meant.
27. For now, "Manage policies for data access" always asks. An admin cannot let people skip it.
28. A title is easy to understand without thinking. "Members" does not say that the row assigns
    roles, so its title does.
29. The skipping confirmations document takes the new names after this design is built and merged.
30. "Approve or reject issues" stays one row. It holds every approval: of a database change, an
    access request and a role request.
31. A form never shows a password or key that the request carries. A SQL statement is the exception:
    it is shown as written.
32. A form warns only about an effect that it does not already show, that is true of the request,
    and that opens access, loses something for good, breaks something in use, or reaches further.
    [When a confirmation warns](mcp-capability-ladder.md#when-a-confirmation-warns) keeps the test,
    for this design and for what MCP serves later.
33. MCP shows which plan the workspace is on. This narrows the billing group of decision 1.
34. MCP changes who a saved query is shared with wherever the console lets the same user do so, also
    for one that somebody else created.
35. A role or group change may remove the user's own access. This narrows the membership group of
    decision 1.
36. MCP rolls out a release's plan that has no issue wherever the console does, also in a project
    that requires approval.
37. An update that creates what is missing (`allow_missing`) is served as in the console. The rules
    on what asks first decide whether it asks.
38. Running a rollout always asks, also when a person approved the change. Some changes cannot be
    undone, and a prior backup does not cover every case or engine.
39. Requesting is a row of its own, "Request access grants and project roles", in Changes and
    approvals. To request is not to manage: every workspace member may request access and may not
    revoke it, and a project viewer may request a role and may not give one. So an access request
    leaves "Manage data access", which keeps revoking and reactivating a grant and the masking
    exemptions.
40. In the capability list, a category's title is never smaller than the capabilities under it.

## Rules

- **W1 The user's roles still decide.** Serving a method adds no permission. The mode, the allowed
  projects, the user's roles and the license all still apply, in today's order.
- **W2 A request kind is the unit, not a method.** One method can rename a project or change who
  approves its changes. The row, the confirmation and any refusal follow the kind of request.
- **W3 Every served kind is in exactly one row.** A request of several kinds, such as a batch, needs
  every row it touches, and asks if any part of it asks.
- **W4 What is not known to be safe asks.** On a newly served method, a field, policy type or option
  that the tables below do not name asks first, and so does a field added later. What MCP serves
  today keeps the answer it has: deleting a release, exporting query results and revoking an access
  grant still do not ask. Running a rollout is the exception, by decision 38.
- **W5 The gate enforces the confirmation.** A tool shows the form, but the gate refuses a request
  that needs a confirmation and carries none. A client that cannot show a form gets a refusal with a
  link to the console. Two actions keep what they do today in such a client: `query_database` runs a
  statement that may write, and a rollout runs, both without a form. The server's instructions tell
  the agent to ask in chat first.
- **W6 The user confirms the request that runs.** The confirmation covers the whole request. Where a
  request replaces a whole list, map, policy or configuration, it also covers the value the user
  saw.
- **W7 A refusal is about the action, not the tool.** An action in a refused group is refused in
  every shape that reaches it, whichever method carries it.
- **W8 A change over MCP is never looser than in the console.** Where the console blocks a change
  that the API accepts, MCP refuses it. [Where the API is looser than the
  console](#where-the-api-is-looser-than-the-console) lists what this covers today.
- **W9 The form warns about what it would otherwise hide.** The test is decision 32's. [What the
  forms warn about](#what-the-forms-warn-about) lists what passes it today.
- **W10 An update that creates is the create.** With `allow_missing` and nothing stored under that
  name, the request has the row, the confirmation, the project limit, the refusals and the warnings
  of the create method. With something stored, `allow_missing` changes nothing.
- **W11 MCP asks only about what the server could do.** A request with no ID or no contents for what
  it creates, an ID that is malformed or already taken, a parent, role or environment that is not
  valid, a target that does not exist, or one already in the state it asks for is refused with the
  reason before the form. So is a request, or an item of a batch, without a message its method
  requires. So is one from a user without the permission, or for a method, setting or
  policy that the plan does not include, one over the plan's limit of users or instances, and one
  that something running stands in the way of. The agent corrects it without asking the user twice.
  The permission is checked first, so no other refusal tells a caller about something they may not
  read. This holds for every form that saves a setting or a resource, whichever tool shows it.
  The checks before the form are the save's own: the save runs up to its first write, or its write
  is rolled back, so the two cannot differ. A request that saves several things is checked as a
  whole: its items count together against a limit, in their order, so one may use what an earlier one
  frees, and a tool that makes a second write checks that one too. A connection test counts against no
  limit, since it saves nothing. Only a check that contacts another
  server, such as a chat app's credentials, waits for the answer.
- **W12 A "no" ends the call, and an answer never runs as a request nobody asked about.** The answer
  is read, and its age checked, before the request is sent again, since what asked a moment ago may
  no longer ask, or may now have the form of another tool. The result of a "no" points to nothing
  that would make the change. A request the user was asked about runs only with the decision they
  gave: if what is stored has changed so that it would no longer ask, or would ask something else, it
  is refused as out of date.

### What asks first

An action asks when it does one of these four things:

1. It deletes something, or cannot be undone.
2. It changes who may do what, or which rules apply.
3. It creates or changes a credential, brings one back, or changes where one is sent.
4. It sends data outside Bytebase.

These meet a rule or come close to one, and do not ask:

| Action | Why not |
|---|---|
| Change who a saved query is shared with | It shares SQL text and opens no data. Only its creator may, or someone whose custom role allows it |
| Create a project with a title and labels | It has no databases yet; moving one in asks. The user becomes its owner, as in the console. A setting the request leaves out takes the value the console gives a new project, and one that it sends asks as changing it would |
| List Neon branches | The user's own Neon key goes to Neon, and nothing is stored |
| Export the audit log | It returns the same entries as searching it |
| File an access request that waits for an approver | Nothing is granted until a person approves |

## What stays refused

| Group | Count | Methods |
|---|---|---|
| User credentials | 18 | `AuthService`: `Login`, `Signup`, `Refresh`, `ExchangeToken`, `SwitchWorkspace`, `RequestPasswordReset`, `ResetPassword`, `SendEmailLoginCode` · `UserService`: `CreateUser`, `UpdateUser`, `UpdateEmail`, `ChangePassword`, `RequestReauthCode`, `StartMFAEnrollment`, `EnableMFA`, `DisableMFA`, `ConfirmRecoveryCodes`, `RegenerateRecoveryCodes` |
| Ending the user's session, membership or workspace | 3 | `AuthService/Logout`, `WorkspaceService/LeaveWorkspace`, `WorkspaceService/DeleteWorkspace` |
| An admin connection to a database | 1 | `SQLService/AdminExecute` |
| Chatting with the AI service | 1 | `AIService/Chat`. An AI SQL review is not in this group: `RunReview` is served today, and sends a change to the AI service where an admin turned the review on |
| Other people's unshared saved queries | 1 | `SavedQueryService/ListSavedQueries` |
| Billing and subscription | 8 | `SubscriptionService`: `UploadLicense`, `ListPurchasePlans`, `GetPaymentInfo`, `CreatePurchase`, `UpdatePurchase`, `CancelPurchase`, `VerifyCheckoutSession`, `ExportVCSProviderUsers` |

These requests to served methods are refused too, the second by W7:

| Request | Group |
|---|---|
| `UserService/DeleteUser` on the user themselves | Not a group. The console does not offer it, so W8 |
| `IdentityProviderService/TestIdentityProvider` with a user's sign-in: an LDAP user name and password, or an OAuth or OIDC code. Only an LDAP connection can be tested without one | User credentials |
| Reading or changing the MCP access policy through `SettingService`: the mode, the allowed projects and the confirmations people may skip | Not a group. Decision 18. MCP cannot read it today either |
| `UpdateInstance` or `BatchUpdateInstances` with data sources, on an instance that exists | Not a group. It replaces the whole list and erases each password the request leaves out. `AddDataSource`, `UpdateDataSource` and `RemoveDataSource` change one at a time |

What depends on stored data, such as whether an instance exists, is refused in the handler for an
MCP session.

A role or group change can still end the user's own membership (decision 35). It is an ordinary
change that the console allows, it asks, and the form says so. `LeaveWorkspace` and
`DeleteWorkspace` do nothing else, so they stay refused. The API already refuses a role change that
leaves no admin. A group change has no such check, so the handler refuses one over MCP, in the
write's transaction.

## The rows

After this change MCP serves 191 methods: 89 as READ and 102 as WRITE. Read-only serves the READ
ones. There are 23 rows, five of them reads. "Now" and "Added" count methods, and a method that
serves several rows is counted once.

| Category | Tier | Row | Now | Added |
|---|---|---|---|---|
| Databases | read | Read database schemas and data | 13 | 1 |
| Changes and access | read | Read plans, rollouts, issues and access grants | 26 | 1 |
| Workspace | read | **Read workspace basics: projects, instances and databases** (was "Read projects, instances and databases") | 19 | 1 |
| Workspace | read | **Read the audit log** | 0 | 4 |
| Policies | read | **Read users, accounts, roles, policies and settings** (was "Read members, roles and policies") | 16 | 8 |
| Databases | write | Run DML and DDL statements | – | – |
| Databases | write | Export query results | 1 | 0 |
| Databases | write | Manage saved queries | 5 | 1 |
| Changes and access | write | Propose and roll out database changes | 26 | 1 |
| Changes and access | write | Approve or reject issues | 2 | 0 |
| Changes and access | write | **Request access grants and project roles** (access grants from "Manage data access") | 1 | 0 |
| Changes and access | write | Manage data access: access grants and masking exemptions | 1 | 1 |
| Workspace | write | **Manage instances** (from "Add and sync instances and databases") | 3 | 11 |
| Workspace | write | **Manage databases and database groups** (from the same row) | 2 | 5 |
| Workspace | write | **Manage projects** | 0 | 8 |
| Workspace | write | **Manage service accounts and workload identities** (was "Create workload identities for GitOps") | 2 | 7 |
| Workspace | write | **Manage workspace settings** | 0 | 1 |
| Workspace | write | **Manage connected services: AI, chat apps, mail and export** | 0 | 1 |
| Policies | write | **Manage users, groups and role assignments** | 0 | 6 |
| Policies | write | **Create, edit and delete custom roles** | 0 | 3 |
| Policies | write | **Manage sign-in: providers, rules and directory sync** | 0 | 5 |
| Policies | write | **Manage policies for database changes: approval rules, SQL review, rollout and environments** (from "Change policies") | 1 | 3 |
| Policies | write | **Manage policies for data access: masking, query limits, and approval rules for access and role requests** (from "Change policies") | 1 | 1 |
| – | write | `OrgPolicyService` `UpdatePolicy`; `CreatePolicy` and `DeletePolicy` added | 1 | 2 |

Bold marks a new or renamed row. The categories are D16's in
[mcp-capability-ladder.md](mcp-capability-ladder.md). The plan's three names cover them: Database
access; Changes and approvals; and Workspace administration, which holds Workspace and Policies.

**Joining a row or adding one.** A new action joins a row when an admin who allows the row would
allow the action too. It gets a row of its own when it gives access, handles credentials, or changes
a limit, so that Customized can switch it alone.

**Titles.** A title says what the row lets someone do, in words an admin knows. Where those words
leave a doubt about what is inside, the title lists it after a colon, as the policy rows do.

**Tier.** A method that only reads is READ, so Read-only serves it. `ListInstanceDatabase` and
`DiscoverNeonBranches` are WRITE all the same: they connect to a server or a service, some with a
credential from the request.

**The floor row** names what no mode serves: *Change the MCP access policy, sign in or change a
user's password, email or MFA, end your session, leave or delete the workspace, open an Admin mode
session, use AI chat, change billing, or, outside the audit log, show a stored secret.* "Create a
service account key" and "read or export the audit log" leave it. It does not name the list of
other people's unshared saved queries, since the console has none either.

## Request kinds

One server table maps a procedure and a request to its kinds. A kind names its row, the action it
asks under if it asks, or the reason it is refused. The gate, the confirming tool and later the
Customized switches all read this table, so they cannot disagree. A kind is resolved from the
request alone, by these parts of it:

| Part | Kinds it separates |
|---|---|
| The update mask | Which fields change. An empty mask, or a path not in the tables, asks |
| `validate_only` | Judged as the real request, since validating an instance or a data source connects with its credential. The form says that nothing is saved, and the answer covers no request that saves |
| `purge`, `force` | A delete asks either way. The form says when it is permanent, and when databases move to the default project |
| A setting's name | Which row, by the settings table below. For the workspace profile, the update mask too |
| An issue's type | A role request, or another issue |
| Policy type | Which policy row. `CreatePolicy` carries the type in its body; `UpdatePolicy` and `DeletePolicy` in the policy's name. An `UpdatePolicy` whose body names another type is refused, because one that creates the policy follows the body |
| An inline value | A stored connection, or one from the request |
| `allow_missing` | The update, or the create it becomes when nothing is stored under that name |
| A batch's items | Each item's kinds, together |

These methods carry too little to settle a kind. For them the table returns the possible kinds, the
confirmed decision names each one the form covered, and the handler checks that they match what is
stored:

- `ApproveIssue`, `RejectIssue` and `RetryIssueApproval` name an issue, and its type decides the
  action.
- `ProjectService/SetIamPolicy` carries a whole policy. It is the grant for a new CI identity only
  when the tool makes it right after creating that identity, and the change from the stored policy
  adds nothing else. That grant is part of creating the identity, under `manage_service_accounts`.
  Any other is a change of role assignments.
- `UpdateSetting` for the approval rules carries the whole list. The rules it adds, changes, moves
  or removes decide the rows, by the settings table below.
- An update with `allow_missing` does not say whether its target exists ([An update that
  creates](#an-update-that-creates)).
- `CreateRollout` names a plan. The plan, its environments and its project decide whether it asks
  ([Rolling out a change](#rolling-out-a-change)).
- `SQLService/Query` checks its own confirmation, as today.
- `CreateAccessGrant`, `CreateIssue` for a role request, and `RetryIssueApproval` on either, ask
  only when they would grant at once ([Access and role requests](#access-and-role-requests)).

**Policy types.** `CreatePolicy`, `UpdatePolicy` and `DeletePolicy` are served for every type, and
every one asks. Today `CreatePolicy` replaces a policy that already exists. Over MCP that is refused
in the same transaction, and the refusal names `UpdatePolicy`.

| Policy type | Row | Asks |
|---|---|---|
| `TAG`, which attaches an SQL review config to an environment or project | Manage policies for database changes | `manage_change_policies` |
| `REVIEW_RULE`, the review rules switched on | Manage policies for database changes | `manage_change_policies` |
| `REVIEW_AI`, the AI review policy | Manage policies for database changes | `manage_change_policies` |
| `ROLLOUT_POLICY`, whether tasks start on their own and who may run them | Manage policies for database changes | `manage_change_policies` |
| `MASKING_RULE` | Manage policies for data access | `manage_data_policies` |
| `DATA_QUERY`, row limit, copying, downloading and use of the admin data source | Manage policies for data access | `manage_data_policies` |
| `MASKING_EXEMPTION` | Manage data access | `manage_data_access` |

**Settings.** `UpdateSetting` is served for every setting but the MCP access policy, and every one
asks.

| Setting | Row | Asks |
|---|---|---|
| `WORKSPACE_APPROVAL`: rules for access requests and role requests | Manage policies for data access | `manage_data_policies` |
| `WORKSPACE_APPROVAL`: the fallback rules, which decide where no other rule matches | Both policy rows | Both names, in one form |
| `WORKSPACE_APPROVAL`: every other rule | Manage policies for database changes | `manage_change_policies` |
| `ENVIRONMENT` | Manage policies for database changes | `manage_change_policies` |
| `SEMANTIC_TYPES`, `DATA_CLASSIFICATION` | Manage policies for data access | `manage_data_policies` |
| `WORKSPACE_PROFILE`: result size, query timeout, longest access request, longest role grant, watermark | Manage policies for data access | `manage_data_policies` |
| `WORKSPACE_PROFILE`: sign-up, MFA, password and email-code sign-in, password rules, domains, session lengths | Manage sign-in | `manage_sign_in` |
| `WORKSPACE_PROFILE`: anything else | Manage workspace settings | `manage_workspace_settings` |
| `AI`, `APP_IM`, `EMAIL`, `EXPORT` | Manage connected services | `manage_connected_services` |
| `MCP` | None | Refused |

A row is therefore a set of method-and-kind pairs. The check that every served method is in a row
becomes a check that every pair is, and it moves from the document to a test. An action belongs on
the floor row when no row holds its pair.

### An update that creates

By W10, the create decides the answer. The form's title says "Create", and the form shows every
field the request sends, those outside the mask too, because the create saves them all.

| Update with `allow_missing`, target missing | Asks |
|---|---|
| `UpdatePlan`, `UpdateIssueComment` | – as today |
| `UpdateIssue` | – for a database change, as today. A role request asks as in `CreateIssue`: `request_access` when it is granted at once. An access request is refused, as in `CreateIssue`: `CreateAccessGrant` files it |
| `UpdateProject` | Never creates: the permission check answers that the project is not found, for every caller |
| `UpdateWebhook` | `manage_projects`, also when only the title is in the mask |
| `UpdateInstance`, `BatchUpdateInstances`, `UpdateDataSource` | `manage_instances`. The connection is tested first |
| `UpdateDatabaseGroup` | `manage_databases` |
| `UpdateGroup` | `manage_users` |
| `UpdateRole` | `manage_custom_roles` |
| `UpdateIdentityProvider` | `manage_sign_in` |
| `UpdateReviewConfig` | `manage_change_policies` |
| `UpdatePolicy`, `UpdateSetting` | By policy type or by setting, as for a change |

The tool looks the target up, so the form asks about the create or about the update. The confirmed
decision records which one, and the handler refuses the request if that has changed since. A create
that asks and comes without a confirmation is refused in the handler. The tools that send
`allow_missing` today, for masking rules and masking exemptions, keep their forms.

## Every newly served method

"Asks" names the action from the next section, or – when the request runs like any other write.
"Selected projects" is the rule when an admin limits MCP to some projects
([mcp-allowed-projects.md](mcp-allowed-projects.md)):

- **Project**: every project the request names must be allowed, on both sides of a move.
- **Workspace**: workspace configuration, served.
- **Instance**: the check a sync has (R4): refused when the instance holds a database of a project
  left out, or could file one in a default project left out.
- **Refused**: refused whenever projects are selected.

An archive or purge that moves databases or saved queries to the default project needs that project
to be allowed. A purge can also delete what belongs to other projects, such as the tasks and query
history on an instance, or saved queries made by a project's service account. Each of those projects
must be allowed too.

Users, groups, roles, accounts, sign-in, policies and settings are configuration, so the limit does
not cover them (R3 and decision 16). It covers what changes a database or connects to one. One
setting does that: removing an environment clears it from the databases and instances in it. So
under selected projects, removing one is refused while a database of a project left out, or an
instance the Instance rule refuses, is in it. A policy or a member list of a project left out is
still refused, since the request names that project.

### Reads (READ)

| Method | Row | Asks | Selected projects |
|---|---|---|---|
| `SavedQueryService/GetSavedQueryPolicy` | Read database schemas and data | – | Project |
| `SubscriptionService/GetSubscription` | Read workspace basics: projects, instances and databases | – | Workspace |
| `RolloutService/GetTaskRunSession` | Read plans, rollouts, issues and access grants | – | Project and Instance: activity is read for the whole server |
| `UserService/GetUser`, `BatchGetUsers`, `ListUsers` | Read users, accounts, roles, policies and settings | – | Workspace |
| `ServiceAccountService/GetServiceAccount`, `ListServiceAccounts` | Same | – | Project, for a project's account; otherwise Workspace |
| `IdentityProviderService/GetIdentityProvider`, `ListIdentityProviders` | Same | – | Workspace |
| `SettingService/ListSettings` | Same | – | Workspace |
| `AuditLogService/SearchAuditLogs`, `ExportAuditLogs` | Read the audit log | – | The request must name an allowed project |
| `QueryHistoryService/ListQueryHistories`, and its older name in `SQLService` | Same | – | Same |

### Databases, changes and access (WRITE)

| Method | Row | Asks | Selected projects |
|---|---|---|---|
| `SavedQueryService/SetSavedQueryPolicy` | Manage saved queries | – | Project |
| `IssueService/RetryIssueApproval` | Propose and roll out database changes · Request access grants and project roles for an access or role request | – · `request_access` for a request it would grant at once | Project, and the projects its change touches |
| `AccessGrantService/ActivateAccessGrant` | Manage data access | `manage_data_access` | Project |

### Instances, databases and groups (WRITE)

The first nine lines are "Manage instances"; the last two are "Manage databases and database
groups".

| Method | Asks | Selected projects |
|---|---|---|
| `InstanceService/UpdateInstance`, `BatchUpdateInstances` | – for only the title, external link, sync interval or labels · `manage_instances` for the environment, activation, synced databases and anything else | Instance |
| `InstanceService/DeleteInstance` | `manage_instances` | Instance |
| `InstanceService/UndeleteInstance` | `manage_instances` | Instance |
| `InstanceService/AddDataSource`, `UpdateDataSource` | `manage_instances` | Refused |
| `InstanceService/RemoveDataSource` | `manage_instances` | Instance |
| `InstanceService/ListInstanceDatabase` | – for a stored instance · `manage_instances` for a connection in the request | Instance; Refused for a connection in the request |
| `InstanceService/DiscoverNeonBranches` | – | Refused |
| `InstanceService/ImportInstances` | `manage_instances` | Refused |
| `InstanceService/PrepareSampleProjectInstance` | `manage_instances`: a workspace gets one, ever | Refused |
| `DatabaseService/UpdateDatabase`, `BatchUpdateDatabases` | `manage_databases`, for the project, the environment and labels | Project |
| `DatabaseGroupService/CreateDatabaseGroup`, `UpdateDatabaseGroup`, `DeleteDatabaseGroup` | `manage_databases` | Project |

Some of these answers are not obvious:

- **Labels on a database ask.** A database group can select by label (`databaseGroupCELAttributes`
  in `backend/common/cel.go`), so a label can add a database to a change. Labels on an instance do
  not.
- **Activation asks.** Masking skips an instance that is not activated, unless the license covers
  every instance.
- **Restoring an instance asks.** Archiving a workspace instance turns its activation off, and a
  restore does not turn it on, so its data can come back unmasked.
- **A new environment reaches more databases than the request names.** A database with no
  environment of its own takes its instance's, and with it that environment's approval and rollout
  rules. So the form for an instance's environment says how many databases move with it, and the
  form that changes or clears a database's own shows the environment it ends up in.
- **A connection is tested before it is saved.** `UpdateDataSource` saves a wrong password without
  an error, and the next query fails. So once the user confirms a new instance, a new data source or
  a change to one, the tool sends the request with `validate_only` first, and saves nothing if it
  cannot connect, as for a new instance today. An import already tests each instance. The console
  can still save a connection that fails, after a warning.
- **A new connection is refused under selected projects.** It can point at a server that holds a
  left out project's data. `CreateInstance` is refused for the same reason today.

### Projects (WRITE)

All are "Manage projects", except that a request which sets "Allow access grants" also needs "Manage
policies for data access", the row that holds that switch today.

| Method | Asks | Selected projects |
|---|---|---|
| `ProjectService/CreateProject` | – with a title, labels and the console's five settings on · otherwise as `UpdateProject` asks for each setting: `manage_projects`, or `manage_data_policies` for access grants | Workspace. The console turns on five settings that the API leaves off: issue titles, SQL review, issue approval, passing plan checks and role requests. So `call_api` and `administer_workspace` first turn on each one the request leaves out, working from the JSON as sent, where a field left out and one sent as false differ. The gate then sees the values: with one of the five off, it asks. The new project is not on the list, so MCP cannot open it until an admin adds it. A field that creating a project does not save, such as issue labels or the export destination, is refused and left to `UpdateProject` |
| `ProjectService/DeleteProject`, `BatchDeleteProjects` | `manage_projects` | Project |
| `ProjectService/UndeleteProject` | `manage_projects`: task runs that were waiting when the project was archived start again | Project, and the targets of those task runs, as for running a task (R7) |
| `ProjectService/AddWebhook`, `RemoveWebhook` | `manage_projects` | Project |
| `ProjectService/UpdateWebhook` | – for only the title · otherwise `manage_projects` | Project |
| `ProjectService/TestWebhook` | `manage_projects`, for a stored address too: the message carries titles that an agent can change without asking | Project |

### Accounts, people and sign-in (WRITE)

| Method | Row | Asks | Selected projects |
|---|---|---|---|
| `ServiceAccountService/CreateServiceAccount`, `UpdateServiceAccount`, `DeleteServiceAccount`, `UndeleteServiceAccount` | Manage service accounts and workload identities | – for an update of only the title · otherwise `manage_service_accounts` | Project, for a project's account; otherwise Workspace |
| `WorkloadIdentityService/UpdateWorkloadIdentity`, `DeleteWorkloadIdentity`, `UndeleteWorkloadIdentity` | Same | – for an update of only the title · otherwise `manage_service_accounts` | Project, for a project's identity; otherwise Workspace |
| `UserService/DeleteUser`, `UndeleteUser` | Manage users, groups and role assignments | `manage_users` | Workspace |
| `GroupService/CreateGroup`, `UpdateGroup`, `DeleteGroup` | Same | `manage_users` | Workspace |
| `WorkspaceService/SetIamPolicy` | Same | `manage_users` | Workspace |
| `RoleService/CreateRole`, `UpdateRole`, `DeleteRole` | Create, edit and delete custom roles | `manage_custom_roles` | Workspace |
| `IdentityProviderService/CreateIdentityProvider`, `UpdateIdentityProvider`, `DeleteIdentityProvider`, `TestIdentityProvider` | Manage sign-in | `manage_sign_in` | Workspace |
| `WorkspaceService/RotateDirectorySyncToken` | Same | `manage_sign_in` | Workspace |

Deleting and restoring users and rotating the directory sync token exist only in self-hosted
Bytebase; the API refuses them in Cloud.

### Settings and policies (WRITE)

| Method | Row | Asks | Selected projects |
|---|---|---|---|
| `WorkspaceService/UpdateWorkspace`: title and logo | Manage workspace settings | – | Workspace |
| `SettingService/TestEmailSetting` | Manage connected services | `manage_connected_services` | Workspace |
| `ReviewConfigService/CreateReviewConfig`, `UpdateReviewConfig`, `DeleteReviewConfig` | Manage policies for database changes | `manage_change_policies` | Workspace. Deleting a config also detaches it from every environment and project that uses it, projects left out included, and the form says how many |
| `DatabaseCatalogService/UpdateDatabaseCatalog` | Manage policies for data access | `manage_data_policies` | Project |
| `OrgPolicyService/CreatePolicy`, `DeletePolicy`, and `UpdatePolicy` for the types it refuses today | By policy type | By policy type, above | Project for a project's policy; otherwise Workspace |

## The actions that ask

Each row that asks has one confirmation, and its label is the row's title, up to a colon. So an
admin reads one list of groups, in the settings, on the consent page and in the skips.

| Category | Name | Label | Asks for |
|---|---|---|---|
| Database access | `run_dml_ddl` | Run DML and DDL statements | A statement that may write |
| Changes and approvals | `roll_out_changes` | Roll out database changes | Running a rollout's tasks; creating a rollout that starts some at once, or that no approval stands before in a project that requires one |
| Changes and approvals | `decide_changes` | Approve or reject database changes | Approving or rejecting a database change |
| Changes and approvals | `decide_access_requests` | Approve or reject access and role requests | Approving or rejecting an access request or a role request |
| Changes and approvals | `request_access` | Request access grants and project roles | An access request or a role request that is granted at once |
| Changes and approvals | `manage_data_access` | Manage data access | Granting or revoking a masking exemption; reactivating an access grant |
| Workspace administration | `manage_instances` | Manage instances | Adding or importing one; its connections, credentials, environment, activation and synced databases; archiving, restoring or deleting it; connecting to a server named in the request |
| Workspace administration | `manage_databases` | Manage databases and database groups | A database's project, environment or labels; database groups |
| Workspace administration | `manage_projects` | Manage projects | A project's rules, such as self-approval and required checks, its export destination and webhooks; archiving, restoring or deleting it |
| Workspace administration | `manage_service_accounts` | Manage service accounts and workload identities | Creating, changing, re-keying, deleting or restoring one, and the project role a new CI identity is created with |
| Workspace administration | `manage_workspace_settings` | Manage workspace settings | The workspace profile, except what the settings table puts under sign-in or data access |
| Workspace administration | `manage_connected_services` | Manage connected services | The AI, chat app, mail and export settings, and testing mail |
| Workspace administration | `manage_users` | Manage users, groups and role assignments | Which roles a user, group or account holds, in the workspace or a project, except the role a new CI identity is created with; groups; deleting or restoring a user |
| Workspace administration | `manage_custom_roles` | Create, edit and delete custom roles | What a custom role allows. Giving a role to someone is the line above |
| Workspace administration | `manage_sign_in` | Manage sign-in | Sign-in providers and testing one, sign-in rules, the directory sync token |
| Workspace administration | `manage_change_policies` | Manage policies for database changes | Approval rules for database changes, SQL review, rollout policies and environments |
| Workspace administration | `manage_data_policies` | Manage policies for data access | Approval rules for access and role requests; masking rules, semantic types and data classification; a column's classification; query limits; the longest access request and role grant; a project's "Allow access grants" |

**One row has two.** "Approve or reject issues" is one row with two confirmations, the names
skipping confirmations gives it. An admin who lets an agent approve database changes unattended
would otherwise also let it approve access to data and roles.

**One label is not its row's title.** In "Propose and roll out database changes" only rolling out
asks, so the label leaves out "Propose".

**One confirmation cannot be skipped.** `manage_data_policies` always asks, for now. One skip would
cover all of it, so an admin who lets an agent classify columns would also let it change masking
rules. The settings page does not offer it, and an address that names it skips nothing. A change to
the fallback approval rules needs both policy names, so it always asks too. This is an exception to
the plan, where no action is fixed as always asking. A skip of any other
name covers every request that asks under that name.

**Skipping confirmations takes this list.** It defines nine names today. `run_dml_ddl`,
`decide_changes` and `decide_access_requests` stay. The other six become the rows they are in.
`roll_out_changes` and `request_access` are new. An access request that is granted at once moves from
`manage_data_access` to `request_access`. That document changes to match once this one is built and
merged, and before skipping is built. Names are part of the API and never change once released.

A label is at most 48 characters, where Claude Code cuts an option.

## How a confirmed action asks

`administer_workspace` serves every newly confirmed action. It already takes an operation and its
request body, and serves four changes that way: approval rules, masking rules, a new instance and a
new workload identity. A request that one of those four forms covers today keeps that form. Any
other request, such as a MySQL instance or an approval rule for role requests, takes the generic
path below instead of being refused. `call_api` stays the tool for a request that does not ask, and
its refusal of one that does names `administer_workspace`.

**Size.** Every form of the generic path keeps the limits today's forms have (`messageLines` and
`messageLineWidth` in `backend/api/mcp/tool_query_confirm.go`), because Claude Code shows four lines
of a message and cuts a long one:

- The first line is the title: the action, then the one resource it is about, such as *Archive
  project "hr", as alice@example.com?* It leaves out what the lines below it say. A batch says how
  many: *Archive 3 projects, as alice@example.com?*
- The title's own words take at most 48 characters, and a line at most 70. A long resource ID goes
  on to a second line, and is never cut. Only the account at the end may run past the width, as
  today.
- The whole message is at most four lines. A longer list goes under the choice, in at most ten rows,
  and the message says so, as for masking rules today; it may leave that out when no line is free
  and the list holds only labels and limits on what the change gives. Full-screen Claude Code shows
  only the first of those rows, so whatever the change deletes, turns off or gives access to is
  named in the message itself. An approval rule's line says there that it needs no approval; its
  condition and approvers may go under the choice. When the rows under the choice would be more than
  ten, short ones next to each other share a row. A change that still does not fit is refused, as
  step 2 says.

The generic path:

1. **Check** the license, the mode and the allowed projects, as `checkBeforeAsking` does today, so
   the user is not asked about a change that one of these refuses.
2. **Show** the action, the resources, and every field the request changes. For an update that is
   every path in the mask, with a value turned off or cleared shown as such. A secret shows as
   "set", never its value, even when the request carries it: the user can ask the agent, which wrote
   the request. A webhook address is one, so the form shows only its host. Where the request
   replaces a stored value, the form shows what is added, removed and changed. A change made to many
   resources is stated once, with their number, and their names go under the choice, so moving
   twenty databases is one form. A change too long for the form is refused, and the agent is told to
   split it, or to have the user make one that cannot be split in the console.
3. **Bind** the answer to the request and, for a replacement, to the stored value the form showed.
4. **Make** the write with a confirmed decision. The gate compares the decision with the request. A
   new key or token comes back once, in the tool's result, since no later read returns it.

`MCPConfirmedDecision` in `backend/api/auth/mcp_confirmation.go` gains the request's digest and the
name of every action the form covered, since one request can need two. The gate and the handler
check them all. It names one resource today, and a batch has several.

A setting's side effects are part of its save. Removing an environment clears it from its instances
and databases in the same transaction, after the comparison below, so a refused save clears nothing
and an environment added meanwhile is not missed. A masking salt the request could not see is filled
in from the locked value.

For a replacement, the handler compares the value under the write's lock with the one the user saw,
as the approval rules do today (`MCPValueDigest`). The digest is of the value as the API returns it,
with secrets blanked. An update compares the fields its mask names, so a field the server keeps,
such as an instance's last sync, does not refuse it. Where a write sends back fields the mask does
not name, it is refused too when one of those changed since it read them. A batch compares each item
and names a resource once. It is not atomic, so when it stops partway its result says how many items
it saved. A result says that nothing changed only when the server refused the request: after a
server failure, a write may have been saved, so the agent is told to read it again. The agent never
sees the form, so a result repeats what the user confirmed, warnings included. A warning that comes
from something other than what the request replaces, such as the permissions of the role an approval
gives, is part of what the answer is bound to, so the question is asked again when it changes. For a
rollout that is each task's last run, so an answer to retry one failure does not retry the next.

Some rules hold for a whole workspace, and a request can pass a check before the write that no
longer holds when it saves. The last admin is one: two requests can each take away one of the last
two, through a group, the workspace's roles, or a deactivated user. So that check runs again inside
each of those writes, under the lock they all take. A policy may name a group by its email or by its
ID, and every check of what a group holds looks for both. A role or a masking exemption whose
condition has expired gives nothing, so no check or warning counts it. When a condition ends is read
from the parsed condition: an end that only one branch of it sets is not shown as the end.

### Column classification

`UpdateDatabaseCatalog` replaces the whole catalog: what a request leaves out is erased, and with it
the semantic types that masking rules match. An agent that classifies a few columns would unmask the
others. So over MCP:

- The tool reads the stored catalog, applies what the request names, and sends the whole result.
  What the request leaves out keeps what it has, at every level: a table, a column, one field of a
  column, or one property in the nested object schema of a document table.
- A stored value whose semantic type has since been removed stays as it is. The check that refuses
  an unknown semantic type covers only what the request sets, or one removed type would block every
  later change to that database.
- A value is removed only by sending it empty. So the tool works from the JSON as sent: once
  decoded, a field left out and an empty one look the same.
- The form groups the columns by what happens to them, and names a semantic type by its title:
  `Semantic type "Email" on 12 columns: public.agents.email, …`. So one confirmation covers a
  database, however many tables.
- A value that is removed or replaced can loosen masking, so it comes first and every column it
  covers is listed. A value set where there was none lists the columns that fit, then says how many
  more there are. A form with no room for that much is refused, and the agent sends fewer values at
  a time.
- The result does not repeat the catalog, which can hold thousands of columns.
- `search_api` lists the built-in semantic types with this method, since the semantic types setting
  holds only the custom ones.

The API method itself does not change for other callers.

### Settings that replace a whole value

Approval rules, environments, semantic types and data classification are replaced whole, so W6
applies: the form shows what is added, removed and changed. Two of them lose data in a way the
request does not show:

- **Environments.** An environment the request leaves out is deleted, and cleared from every
  database and instance in it. The form names it and how many of each it holds. The handler clears
  them before it saves the setting today, so the check that the stored value is still the one the
  user saw comes before both.
- **Semantic types.** MCP reads them without their masking salt, so a write that sends them back
  would erase it. Over MCP, a salt sent empty keeps the stored one. A column or an older masking
  rule that uses a removed type stops masking with it, and the form says how many columns that
  leaves unmasked.

The review rules are a policy, and what a request turns on is not all that changes: a project's own
policy replaces the workspace's, and one without `SYNTAX` turns every rule off. So the form compares
the rules in effect before and after, and names those that go off or come on. Removing a policy does
the same, since the workspace's then applies. A policy that is off changes none in effect, so its
form shows the rules it keeps.

The other settings change only the fields in the mask. One field of the workspace profile reaches
further: a connection signed in through Bytebase's consent page is tied to the external URL, so
changing it disconnects them all, and a sign-in provider sends people back to it. What happens to a
stored secret differs:

- **Mail and export** keep the stored secret when the request leaves it empty, mail only for the
  server it was saved for.
- **AI** keeps the key unless the mask names it. A new provider must come with its own key.
- **A chat app** is replaced whole, and its credentials are checked with the provider. So the
  request carries them all, since a read returns none. One that the mask names and the request
  leaves out is removed.

Two handler behaviors matter here. A `validate_only` request must save nothing, and two paths would:
an environment change clears the databases and instances of a removed environment, and a confirmed
change of the approval rules writes them. The handler returns before both, for every caller. Saving
data classification also makes it the one every project uses, those left out included.

### Where the API is looser than the console

The console's own pages hold some of its safeguards, and a request over MCP does not pass through
them. By W8, the handler refuses these for an MCP session, whether or not the request asks. Other
API callers see no change:

| Request | What the API would do |
|---|---|
| Deleting the last sign-in provider while password and email-code sign-in are off | Leave nobody a way to sign in |
| A sign-in provider, saved or tested, without a field the console requires, such as its issuer, client ID or user mapping | Save it, and fail each sign-in |
| Changing a group's email | Drop the roles granted to the group, which are stored under the old email |
| An idle timeout under one hour, or a password rotation under one day, unless it turns the limit off | Sign people out every few minutes |
| Removing the last environment | Clear the environment of every database and instance |
| A new AI provider without a new key | Send the old provider's key to the new one |
| Requiring issue labels in a project that has none | Refuse every new issue, with no label to pick |
| A custom role with no permissions | Save a role that does nothing |
| A group with a member who is not a user, in self-hosted Bytebase | Save it, and give the group's roles to whoever signs up with that email |
| A sync interval under 30 minutes, unless it turns the interval off | Sync again almost at once, all day |
| A new project with fields that creating one does not save | Create it without them, and say nothing |

### What the forms warn about

By W9, these forms say more than their fields do. This covers the forms of the generic path. The
forms MCP already has keep their own text, except that `set_just_in_time_access` also says when
requests are granted at once. "When" is part of the test: the sentence appears only if it is true of
the request. A count stands for a list that may be long. A sentence takes one row, and it stays in
the message. A batch says each once for all its items. Reading one never fails a change that is
valid: a database group's condition that fails on a database without a label it reads does not match
it.

The test decides, not this list. An effect found while building that passes the test gets a
sentence and a row here.

| Change | What the form says | When |
|---|---|---|
| **Opens access** | | |
| Giving a role, requesting one that is granted at once, or approving a request for one, that can run DDL or DML in SQL Editor | In which environments it can, without approval, or how many when their names do not fit a line. A database with no environment counts as one more. With no environment condition that is every one its other conditions leave, while the console adds a condition that allows none unless the admin picks some | The role can, now or from a later time its condition names |
| Rolling out a change | That nobody approved it, and whether the project requires approval | No person did |
| An approval rule | That what it matches needs no approval, or that what no rule matches needs none | A rule names no approver, or a removal leaves no rule to match |
| Removing an approval rule, or its approvers | That some changes or requests may no longer need approval | It named an approver, and the first rule left with the same condition, or for everything, names none or is missing |
| Turning on "Allow access grants" or "Allow role requests" | That a request is granted at once | No rule covers those requests, or the rule names no approver |
| Turning on "Allow access grants" | How many earlier grants work again | One is active and has not expired |
| The review rules | Which rules go off, and that every one does without `SYNTAX` | One goes off, whether or not the request names it |
| Changing what a masking rule reads: a column's semantic type or classification, a semantic type, the data classification, or a database's environment or project, also when removing an environment or deleting a project moves it | How many columns stop being masked. Past 100 databases to read, that columns may, and in how many databases | One does |
| Adding or restoring an instance, or turning its activation off | That its data is not masked | The instance ends up not activated, the license covers instances one by one, and the plan includes masking |
| Removing a read-only data source | That queries then connect with the admin one | It is the only read-only one |
| Moving a database to another project | The project it leaves, whose roles and policies stop applying. The move is refused if that project has changed since | Always |
| Changing a group's members, or deleting it | The roles and masking exemptions the group holds, which its members gain or lose | It holds one |
| Changing what a custom role allows | Where people hold it: the workspace, or how many projects | Someone holds it |
| Restoring a user, a service account or a workload identity | The roles and masking exemptions it gets back. For a service account, that its old key works again | Always for the key; it holds one |
| A new service account key or directory sync token | That it works on the API directly, outside MCP's limits. For the token, that it can create users and change their emails | Always |
| A workload identity for GitHub | That whoever takes over the owner's name can sign in, as today's form says | It pins neither the owner's ID nor the repository's |
| A new sign-in provider, or a new address, domain or email field for one | That whoever runs that address can sign in as any member without two-factor sign-in, admins included | Always |
| A new mail server | That it receives everyone's sign-in codes and password reset codes | Self-hosted Bytebase |
| A new address for a stored secret, or a test that sends one | That the stored secret goes to that host | The request does not replace that secret, whatever others it replaces |
| **Loses something for good** | | |
| Deleting an instance or a project | That it is permanent, and how many other projects lose history, tasks or saved queries with it | `purge`; another project loses some |
| Deleting an instance whose databases move to the default project | That restoring it does not bring them back | It is not permanent |
| Rolling out a change | On how many databases it runs without a prior backup | On one it does: backup is off, or the engine has none |
| Creating the sample instance | That a workspace gets only one. In Cloud, that it is deleted after seven days | Always |
| Adding or importing an instance into a project | That its databases can never move to another project | Always |
| Changing a chat app's credentials | Which ones are removed | The request leaves one out |
| **Breaks something in use** | | |
| Changing who holds a workspace role, or a group's members, or deleting a group | That the user loses access to this workspace, and this connection stops | It ends their own membership |
| Replacing a service account's key or the directory sync token | That the old one stops working at once | Always |
| Changing or clearing the external URL | How many MCP connections it ends. For a new address, how many OAuth and OIDC providers must accept it before people can sign in through them. For none, that every provider and webhook stops working | There is one |
| Turning an instance's activation off | That queries through its read-only data source fail, and that connections stop using the secret manager. One sentence when both do | It has one, and the license covers instances one by one |
| Removing the SharePoint application | How many projects can no longer export to SharePoint | One exports there |
| Taking a basic permission from a custom role | That someone with only this role can no longer open the console | Someone holds it |
| Turning off "Allow access grants" | How many active grants stop working | There is one |
| Deleting a database group | How many open plans target it | There is one |
| Changing which databases an instance syncs | How many leave Bytebase at the next sync | One leaves |
| **Reaches further** | | |
| Changing an instance's environment | How many databases move with it | One has none of its own |
| Changing or clearing a database's environment | The environment it ends up in | It differs from the one in the request |
| Removing an environment | How many databases and instances lose it. A database with its own then takes its instance's | One is in it |
| Deleting an instance or a project whose databases move to the default project | How many move | One does |
| Changing a database's labels or environment, or a database group's condition | The groups a database joins or leaves, or how many databases the group gains or loses. Removing an environment says so too | One does |
| Deleting a review config | How many environments and projects it is detached from | One uses it |
| Saving data classification | How many projects switch to it | One uses another today |
| Restoring a project | How many waiting task runs start again | There is one |

## Behavior per method

### Rolling out a change

MCP runs rollouts today without asking. By decision 38 it asks:

| Request | Asks |
|---|---|
| `BatchRunTasks` | Always |
| `CreateRollout` | When it starts tasks at once, in an environment set to roll out on its own; or when the plan has no issue and the project requires approval. Otherwise –, since it only lists the tasks and nothing runs |
| `BatchSkipTasks`, `BatchCancelTaskRuns` | –, as today. They run nothing |

- **The form** shows the plan, the environment, how many databases the change runs on, and when, if
  a time is set.
- **The answer is bound** to the plan, its tasks and its approval as the form showed them. If one
  has changed, the request is refused.
- **Each answer has its own result.** "Change it in chat" tells the agent to ask what to change, a
  "no" ends the call, and an answer that came too late is refused as out of date and can be asked
  again.
- **`propose_database_change`** with `createRollout` shows the same form when its rollout would ask.
  If the user declines, the change stays filed and is not rolled out.
- **A client that cannot show a form** runs a rollout as today. Refusing it there would push an
  agent to `query_database`, which runs the same SQL with no review at all.

**A rollout the server starts does not ask.** Once an issue is approved, the server creates the
rollout itself, and starts its tasks in an environment set to roll out on its own. An approval over
MCP has asked by then. Where no rule names an approver, filing the issue is enough for the SQL to
run, and no one is asked. An admin chose both settings, and the console works the same way.

**A release's plan with no issue.** A project that requires approval still lets such a plan run
(`IssueRequiredForRollout` in `backend/component/review/rollout.go`). The rule is there for GitOps,
where the change was reviewed in Git. The console allows it to anyone who may roll out. MCP refused
it before this pull request, and by decision 36 serves it too. Creating that rollout asks even when
nothing starts, because it closes the way to an approval: an issue linked later can no longer be
checked. A client that cannot show a form is still refused. Any other plan with no issue is refused
in such a project, as for every caller.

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
| A rule fails while it is evaluated for one database | The rule can still match on another database. If it matches on none, the next rule decides. Also true on any path |

For a database change the server already retries on its own, so MCP gains speed there and no new
outcome. An access request's check is finished when the request is created, so a retry does nothing.
An access request that a version before 3.24 left unfinished can still be granted by one. That
follows the next section.

### Access and role requests

An access request opens data for a time. A role request gives a role in a project. Filing either, or
retrying its check, follows one rule (decision 26):

| What the approval rules say | Result |
|---|---|
| A rule names an approver | The request is filed and waits. It does not ask. It waits even when nobody holds that role, until someone does |
| No rule matches, or the rule that does names no approver | No approval is needed, so the request is granted at once. It asks first |

The handler evaluates the rules before it saves anything, and saves the answer with the request, as
`CreateAccessGrant` does today. A role request does so over MCP only: the console files it first and
evaluates after, which over MCP would give the role before anyone is asked. Rules that cannot be
evaluated refuse the request, where the console files one that waits for a retry. Without a
confirmation the handler refuses a request it would grant at once, and a tool then asks:
`request_access_grant` for the requests it can make, and `administer_workspace` for the rest, such as
a role request, an access request for several databases, or a retry. This replaces today's refusal
(`confirmUnattendedAccess` in `backend/api/v1/access_grant_service.go` now asks instead).

Both titles say that this is a request, *Request role "sqlEditorUser" in project "hr"* or *Request
unmasked access with export*, and the first line says "It will be granted without approval." and
when it ends. A role condition with no end that can be read from it says "It may never end." A role
request can be for another user, as in the console, so its title then names them. The message also
keeps when the role ends and whether it can change data; the condition and the issue's own text go
under the choice when they do not fit. Its end is counted from when it is filed, so the form gives a
duration and not a time that would differ on the second send.

Approving or rejecting a role request asks, as an access request does. Every one of these forms
shows what would be granted and binds the answer to it. For a role: who gets it, which may not be
the requester, the role, the project, its condition, such as which databases it covers, and when it
ends. For access: the databases, with the schema and container the grant is limited to, the
statement, whether it is unmasked or exported, and when it ends. A long statement goes under the
choice, as in `query_database`. The end shown is the one that is enforced. The issue's title is text
the requester wrote.

The console's checks on a role request hold here too: the project allows role requests, the role is
one a project can give, and the duration is within the workspace's maximum. An access request is
still not filed as an issue: `CreateAccessGrant` files it.

### The audit log and other people's SQL

MCP returns what the console shows the same user: every entry with its request, response and status.
The user's own permission decides which log they read, `bb.auditLogs.search` or
`bb.auditLogs.export` on the workspace or a project. That brings three things with it:

- **Other people's SQL.** A query's entry holds its statement, by decision 9.
- **Older credentials.** Entries written before today's redaction can hold one
  ([audit-payload-redaction-from-proto.md](audit-payload-redaction-from-proto.md)). The console
  shows them too, and that document says to treat them as disclosed and rotate them.
- **Batches across projects.** Each project's log keeps the batch's whole request and response. So
  under selected projects, an allowed project's log can show what a batch did in a project left out.

`ListQueryHistories` returns the statements people ran and exported, in one project or, with
`projects/-`, in all of them. It needs `bb.queryHistories.list` on the project or the workspace.
Workspace admins and project owners have it, and a custom role can. By decision 25 MCP serves it in
the audit log's row, and the method is audited for every caller: the entry holds who read which
project's history, with the filter, and leaves out the statements returned. It is filed under the
project, or under the workspace for `projects/-`.

The console has no page that lists other people's unshared saved queries, so MCP shows none either.
`ListSavedQueries` stays refused, and the refusal names the reads that MCP does serve instead of
sending the user to the console. The search answers
an MCP session only with the user's own saved queries and those shared with them or with a group of
theirs, as the console's lists do. Without this, `bb.savedQueries.get` on the project would show them
all. Workspace admins, workspace DBAs and project owners have it. A request that names one unshared
saved query follows their role: they read and change it, as the console lets them from its link, and
delete it, which the console offers only on a query its lists show.

### Reading a task run's session

`GetTaskRunSession` found the session by the run's number alone, and runs of two projects can share a
number, so a request could return another project's session on the same server. Decision 3 serves the
task's own session, so for every caller the handler checks that the run belongs to the task, and the
session's name (`TaskRun.ApplicationName` in `backend/plugin/db/driver.go`) tells projects apart
within the 63 bytes PostgreSQL keeps.

### Reads that could return a secret

Each newly served read was checked against its handler.

| Read | Result |
|---|---|
| Users | No password, MFA secret or recovery code. Returns email, phone, last sign-in and whether MFA is on |
| Service accounts | The key is returned only when made, never by a read |
| Sign-in providers | The client secret and bind password are blanked |
| `ListSettings`, `GetSetting` | An agent that changes a setting has to read it, so over MCP both return every setting but the MCP access policy, where `GetSetting` serves four today (`mcpReadableSettings` in `backend/api/auth/auth.go`). The API already blanks every key, password and token in them. Masking salts are removed for MCP |
| `GetTaskRunSession` | Current SQL of the task's session and those in a lock with it, by decision 3 |
| `ListInstanceDatabase`, saved query policy | No secret |
| `GetSubscription` | The plan, its limits, features and end date, and the licensed organization's name. No license key, payment method or invoice. Every signed-in user can read it in the console |
| Audit log | As the console shows it, above |
| Query history | The user's own statements, and other people's where their role allows it. A statement can hold a literal secret, as in the audit log |
| Saved queries | The ones they may open |

## Methods served in part today

Some served methods are refused for most requests. Decisions 11, 18, 19 and 36 serve the rest, in
this pull request too.

| Method | Served today | Would add | Row and action |
|---|---|---|---|
| `ProjectService/UpdateProject` | The "Allow access grants" switch | Every other field. The switch stays in "Manage policies for data access". The title, labels, issue labels, retry policy and parallel tasks do not ask; the rest do, such as self-approval, required checks, how many databases a check samples, and the export destination | Manage projects · `manage_projects` |
| `ProjectService/SetIamPolicy` | The role grant for a new CI identity | Any change to a project's members | Manage users, groups and role assignments · `manage_users` |
| `InstanceService/CreateInstance` | PostgreSQL with a password, in a project | Every engine, sign-in type and parent | Manage instances · `manage_instances` |
| `WorkloadIdentityService/CreateWorkloadIdentity` | GitHub and GitLab, one repository | Every provider and pattern | Manage service accounts and workload identities · `manage_service_accounts` |
| `SettingService/UpdateSetting` | The approval rules for database changes | The rest of the approval rules, and every other setting but the MCP access policy | By setting, above |
| `RolloutService/CreateRollout`, `BatchRunTasks` | Plans with an issue, and projects that do not require approval | A release's plan with no issue, in a project that requires approval | Propose and roll out database changes · `roll_out_changes` |
| `AccessGrantService/CreateAccessGrant` | A request that waits for an approver | A request that needs no approval | Request access grants and project roles · `request_access` when it is granted at once |
| `IssueService/CreateIssue` | Database changes | Role requests | Request access grants and project roles · `request_access` when it is granted at once |
| `IssueService/ApproveIssue`, `RejectIssue` | Database changes and access requests | Role requests | Approve or reject issues · `decide_access_requests` |

## The consent page

The page is redesigned in [#22486](https://github.com/bytebase/bytebase/pull/22486) (its spec's
D-numbers are used here), and this pull request builds on it. It shows the same rows as the settings
page, so most of it follows by itself.

| Part | Change |
|---|---|
| "What this allows" | Removed. Its three rows only repeated the permission picked above them (Peter Zhu, 2026-12-23) |
| The list | "Capabilities", folded, with "All 22" for Read and write and "5 of 22" for Read only. Opened, the rows sit in three groups: Database access, Changes and approvals, Workspace administration. Each group says how many of its rows are allowed, and each row keeps its place and shows ✓ or ✕ |
| "Never allowed over MCP" | The last part of the list, with the floor row's new text |
| Caution | It says that a session with write access also changes users, roles and sign-in, so that is in view without opening the list, and that in a client that can't ask, write queries and rollouts run without asking. It leaves out that risky administration changes are refused there: that is no risk, and on a phone the longer text hid the choice |
| Projects picked | "Only the projects you pick. Workspace settings, users and roles are not limited." |

The MCP settings page shows the same three groups. Customized mode can turn them into its
checkboxes, as Neon does with its tool categories.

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
- **Stored secrets sent to a new address.** An update to a data source, a sign-in provider or the AI
  setting that changes the host and sends no secret keeps the stored one. Testing an LDAP provider
  does the same. The form names the host that will receive it. The mail setting is stricter for
  every caller: Bytebase refuses to save or test another server without its password.
- **Instructions hidden in data.** An agent reads query results and issue text that others wrote,
  and such text can now ask for more. The confirmation is the defense, so it shows what the request
  does, taken from the request and never from the agent's description. An action that an admin lets
  people skip loses that defense.
- **A confirmation is not a limit.** The user's own client answers the form. An admin who wants no
  agent to do something uses Read-only now, and Customized later.
- **Upgrade.** The plan says an upgrade changes nothing by itself, and this is an exception. A
  Read-write workspace gains every action here, and a Read-only one gains the 13 reads, on
  connections already approved, unless a connection is itself Read only. Until Customized, Read-only
  is the only way to refuse the writes. Running a rollout starts to ask, so an agent that works
  alone waits there until an admin lets people skip it. The release note says both. During a rolling
  upgrade an older server refuses the new actions.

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
- **Tools.** The rollout form in `propose_database_change`, and rollouts in the instructions for a
  client without forms (`askInChatInstructions` in `backend/api/mcp/server.go`). The generic path in
  `administer_workspace`, its connection test, its catalog merge, and shorter descriptions. What an
  agent needs to know about one operation moves to the notes in `search_api`.
- **Handlers.** The refusals of W8; `ActivateAccessGrant`'s check; `GetTaskRunSession`'s; the
  stored-value check for each replacement above; the environment check under selected projects; the
  masking salts, on reads and writes; `mcpReadableSettings` grows to every setting but the MCP
  access policy; `validate_only` on environments and approval rules, which saves nothing; the
  approval rules evaluated before an access or role request is saved or retried; a confirmation on
  running a rollout, also in place of the refusal of a plan with no issue; the
  create's checks on an update with `allow_missing`; a policy's type matching its name;
  `CreatePolicy` over MCP on a policy that exists.
- **Audit.** `ListInstanceDatabase`, `TestIdentityProvider`, `TestWebhook` and `TestEmailSetting`
  record no audit entry today, and a successful `validate_only` call is skipped. Each is recorded
  when the user confirmed it. A failed webhook test's error can hold the address, which is a
  credential, so the entry leaves it out.
- **Pages.** The rows in `frontend/src/components/mcp/mcpCapabilityRows.ts`, their titles, the
  summaries and the floor row in five locales. The MCP settings page reads them, and the consent
  page changes as above.
- **In-console agent.** It runs every READ method without asking, through the user's own session,
  where MCP's narrowing does not apply. `apiCallNeedsConfirmation` in
  `frontend/src/modules/agent/logic/tools/apiMethodClass.ts` gains seven exceptions: for
  `ListSettings`, as it has for `GetSetting`; for `GetTaskRunSession`, which it asked about before
  this pull request; for `SearchSavedQueries` and `SearchSavedQueryFolders`,
  which leave out other people's unshared queries only over MCP; and for `SearchAuditLogs`,
  `ExportAuditLogs` and `ListQueryHistories`, which hold other people's SQL and can cover
  the whole workspace. The other new reads return the same to both.
- **Allowed projects.** [mcp-allowed-projects.md](mcp-allowed-projects.md) says that `UpdateSetting`
  over MCP changes only the approval rules, and that MCP refuses a rollout with no issue. It gains
  the new entries.
- **Ladder.** The row table, D15, D16 and the counts in
  [mcp-capability-ladder.md](mcp-capability-ladder.md), its paragraph on the refused rollout, and
  its "Keeping the rows true" steps, which now start from the request-kind table. The docs site's
  table follows.

Not in scope: the switches of Customized mode, skipping a confirmation, and tools for single methods.

## Test plan

- **Tables.** Every READ and WRITE method has a kind, a row and a project-limit entry. Every action
  name has a kind that asks, and every asking kind has a name. Every update-mask path of a served
  method is named, or asks.
- **Gate.** For each action: refused without a confirmation, and refused with one for another
  request, another resource or an older stored value. Each refused kind is refused with a
  confirmation too. A batch with one asking item asks, and its form shows every item's change.
- **Forms.** Every label is at most 48 characters. Every form of the generic path, with the longest
  IDs the API accepts, keeps to four lines of 70 columns, the account aside, and its title's own
  words to 48 characters. A stored secret never appears in a form, a result or an audit entry; a new
  key or token appears in its own result and nowhere else. A replacement on the generic path names
  what it removes, in the message and not only in the list under the choice. A client without forms
  is refused with the console's link, except for a direct statement and a rollout. An instance's new
  environment counts the databases that have none of their own, and clearing a database's names its
  instance's.
- **Selected projects.** Each entry, with a request for an allowed project, one left out, and one
  that spans both. Removing an environment that a left out project's database is in. Every people,
  role and sign-in change, served.
- **Handlers**, against PostgreSQL: each grant state for `ActivateAccessGrant`, over MCP and not,
  with one activated and revoked before approval; a user's own last membership removed directly and
  through a group, which is served with its warning, and refused when no admin would remain; a user
  deactivating themselves, refused; the plan read by a member who is not an admin; a retry on each
  issue type; the session of a run with the same number in another project; sharing a saved query as
  its creator, as someone it is shared with, who is refused, and as someone whose custom role allows
  it; a catalog request that keeps other columns, a column's semantic type when only its
  classification is sent, and the other properties of an object schema; a change between the form
  and the write; semantic types written back without their salt; the MCP access policy refused, read
  or written, with a confirmation too; an access request under a rule that names an approver,
  one whose approver's role nobody holds, one that names none, and no rule, filed and retried, with
  a confirmation and without; a role request the same way, also for another user, filed through an
  update, with a rule changed after the form, and with rules that cannot be evaluated; one approved
  whose title misstates the grant;
  `validate_only` on a removed environment and, with a confirmation, on the approval rules, which
  changes nothing; a policy whose name and type disagree; creating a policy that exists; the role
  for CI granted to an identity that already existed, which is a change of role assignments; an
  environment removed; a data source added or changed with a wrong password, which saves nothing;
  each row of "An update that creates", with the target missing, there, and added or removed between
  the form and the write; each row of "Rolling out a change", with the change approved by a person,
  by no rule and not at all, in an environment that rolls out on its own and in one that does not,
  in a client with forms and without, and with a plan changed or an issue linked after the form;
  every setting read with no secret in it; a saved query of somebody else, not shared, shared with the
  user and shared with their group, read, searched for, changed, starred, deleted and shared by a
  project owner, over MCP and not; a fallback rule
  confirmed under one name only, which is refused; a webhook test that fails, with no address in its
  audit entry; a project's first review rule policy, without `SYNTAX`, whose form says that every
  rule goes off; approval rules changed for one source, for the fallback, and by a removal, each
  needing its rows; the audit log, the same over both.
- **Console parity.** Each refusal in "Where the API is looser than the console", over MCP and for
  another API caller, who is not refused.
- **Warnings.** Each row of "What the forms warn about", with its sentence in the message when its
  condition holds and without it when the condition does not.
- **Refused before the form.** Each clause of W11, as an admin, as a member without the permission,
  and in a workspace whose plan lacks the feature: no form is shown.
- **In an AI tool**, as [Test MCP changes in an AI tool](../agents/mcp-testing.md) says, in Claude
  Code unless noted: classify and unclassify columns in many tables with custom and built-in semantic
  types; add an instance; move many databases; create a project, a group, a role with a malformed ID
  and a masking rule; deactivate a user who does not exist; ask to change the MCP access policy;
  archive and purge a project; create a service account and rotate its key; roll out a change; delete
  a group as a member; the same change from a connection limited to some projects, in Read only, with
  MCP turned off, and after the target changed while the form was open; one change from a client that
  shows no forms.
