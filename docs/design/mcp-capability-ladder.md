# MCP access policy — show what a mode allows

Status: accepted · 2026-09-10 · revised 2026-11-24 for BYT-10597 (D1, D2, D4, D6, D10, D14, D15) · revised again 2026-11-25 for BYT-10597: categories (D16), the rows regrouped by them (D15, D14), the bound and audit lines (D4, D10), the ✕ mark (D6) and the floor row; the second revision's frontend is implemented · revised 2026-12-23 with [mcp-wider-read-write.md](mcp-wider-read-write.md): 22 rows in three groups (D1, D10, D14, D15), more methods served

The MCP settings page offers three modes (Disabled, Read-only, Read-write) and describes each in
one sentence. Since [#21324](https://github.com/bytebase/bytebase/pull/21324) removed the per-mode
method drawer, nothing on the page says what a mode actually serves, and an admin choosing between
Read-only and Read-write has nothing to compare beyond two sentences. The rule this doc lands on:
**show capabilities, not methods or permissions — for the mode in force or being picked, what it
allows and then what it does not allow, as row titles alone, collapsed by default inside the
existing Access policy section.** The page also gets shorter: the mode cards shrink to an
icon, a label and a three-word caption, with the selected mode's "Best for" under them; the
disclosure line is the mode's description, and what each row covers is in the docs. The product change
is frontend-only, with one comment added to the `mcp_method_class` annotation and its generated
output; keeping the row wording true to the method classification is a rule in `AGENTS.md`
rather than a lint (D11). A custom access policy is out of scope, but the list is shaped so that it
becomes that editor later without a redesign.

## Problem

The page today (`frontend/src/routes/workspace/mcp/MCPAccessPolicySection.tsx`) shows, in view
state, an "In force" line with the mode chip, the mode's description, and two notes; in edit
state, three mode cards and a footer. The consent page
(`frontend/src/routes/auth/MCPConsentCeiling.tsx`) renders three prose lines for the same policy.
None of these says what an agent can do.

The drawer that used to answer this listed every served method grouped by service, with the
permission each declares, plus per-engine read-only depth and masking. It went with the
`GetMCPInfo` fields it read, because a large API whose only reader was one drawer was not worth
keeping, and because a list served by the backend and rendered by the frontend drifts. It also
answered the wrong question. An admin does not think in `DatabaseService/GetDatabaseSDLSchema`,
and comparing two modes meant opening two drawers.

The gap, as raised in review: some admins need to understand what each mode really allows. The
word "permissions" is itself the trap here. A mode never grants or removes a permission; the
ceiling gate (`backend/api/v1/mcp_gate.go`) removes *methods* by class before the permission check
runs, and under Read-only the SQL clamp removes *statements*. So the page has to say what an agent
can do, in the admin's words, and say it in a form that stays true after the next release.

A second problem surfaced once the list existed: the edit state carried about 375 words, most of
them duplicated. The three mode cards described what the list already showed, and every row's
detail line was visible whether or not anyone wanted it.

A third came from review once the list had grown to sixteen rows (BYT-10597). Two dividers, "Read-only
stops here" and "Read-write stops here", split one list, and a separate red line said what no mode
does. A reader has to know the modes are nested to parse that, and under Read-only the boundary of
the mode in force sits mid-list, followed by a divider naming a mode that is not in force. Consent
screens elsewhere read the other way: what is allowed, then what is not. Under Read-write the list
was sixteen ticked rows, and "Show details" opened a long reference line under every one of them.

## Principle

> **A capability is a verb phrase an admin recognizes, standing for an exact set of served methods.
> The rows are shown in three groups by subject, and keep their place in every mode: the mode decides
> only which are marked allowed.**

What follows from it:

- The unit shown is a capability row, never a method, a permission, or a count.
- Every row belongs to one category, placed by two questions and one tie-break (D16). A row
  never spans two categories, and the order is reads first, then category.
- The rows are the same in view and in edit. Editing changes their marks, nothing else.
- Rows a mode does not serve stay visible and in place, muted with a ✕, so comparing modes never
  needs a second surface.
- What no mode serves is one more row, always the last, under its own heading.
- Nothing on the section is said twice. The mode name appears in the chip or the selector, so the
  group headings say "This policy"; the description is in the disclosure line; the audience in the
  "Best for" line; what each row covers, in the docs.

## The rows

Twenty-three rows: 22 capability rows, five read and 17 write, and one that no mode
serves, called the floor below. Each has a category (D16) and a title, which is all the product
shows, and a list of sub-items in plain words, which the MCP docs page publishes under the row's
title (D2). A row that joins different things (D15) lists each part's sub-items under the part's
own name. The right column records which classified methods the row's wording has to cover; it is
documentation for whoever rereads these rows after a classification change, and never appears in
the product. [mcp-wider-read-write.md](mcp-wider-read-write.md) lists each method added on 2026-12-23,
what it asks first and what stays refused; `mcpRequestKindTable` in
`backend/api/v1/mcp_request_kind.go` is what the server follows.

| Category | Tier | Row | Sub-items, published in the docs | Classified methods the wording must cover |
|---|---|---|---|---|
| Databases | read | Read database schemas and data | Schemas, tables, columns and their definitions · Run read-only queries · Under Read-only, a request is refused whole unless every statement is shown to be a read that returns data; how deeply that can be checked varies by engine, and on some engines no statement can be shown to be a read at all · Each instance's database roles · Your own query history · Your own saved queries and those shared with you, and who they are shared with | 14 READ methods: `GetSavedQueryPolicy`, schema reads (4: `GetDatabaseMetadata`, `GetDatabaseSchema`, `GetDatabaseSDLSchema`, `GetSchemaString`), `SQLService/Query`, query history (4), saved-query reads (3), `InstanceRoleService/ListInstanceRoles` |
| Changes and access | read | Read plans, rollouts, issues and access grants | Plans and plan checks · Rollouts, task runs and logs · Issues and comments · Releases · Rollback previews · The session of a running task · Changelogs and revisions · SQL sheets you have access to, which hold the statements of plans, releases and revisions · Access grants, including pending requests | 27 READ methods: `GetTaskRunSession`, issue (6), plan (3), rollout (6) and release (3) reads, changelog reads (2), revision reads (2), `GetSheet`, access-grant reads (3, with `SearchMyAccessGrants`) |
| Workspace | read | Read workspace basics: projects, instances and databases | Projects · Instances · Databases and database groups · Workload identities and who can sign in as them · Your own session and workspace facts · The plan and what it includes | 20 READ methods |
| Workspace | read | Read the audit log | Search and export the audit log, as the console does, with the SQL its entries hold | 2 READ methods: `SearchAuditLogs`, `ExportAuditLogs` |
| Policies | read | Read users, accounts, roles, policies and settings | Users, service accounts, groups and who holds which role · Roles and their permissions · Sign-in providers, without their secrets · Every policy type · Every setting but the MCP access policy, without stored secrets · Each database's column classification · SQL review configs | 24 READ methods |
| — | — | *Read-only serves the rows above* | | 87 methods |
| Databases | write | Run DML and DDL statements | INSERT, UPDATE, DELETE, CREATE, ALTER, DROP through queries, as far as the engine and the user's own permissions allow · Where the user's MCP client supports confirmations, a query that is not a read as far as the engine can check it runs only after the user confirms it · In other clients such a query can run without asking | Not a method: the statement clamp in `mcp_sql_clamp.go`, which Read-write lifts. A statement Bytebase cannot show is a read runs only through the `query_database` tool, which asks the user to confirm it when the client can show the form (`mcp_sql_write.go`) |
| Databases | write | Export query results | Export results as files. Data leaves Bytebase · Only statements Bytebase can show are reads | 1 WRITE method: `SQLService/Export`, which requires the user's own `bb.sql.export` on the data it reads, from a role or a matching export grant, and runs only statements Bytebase can show are reads |
| Databases | write | Manage saved queries | Create, edit, move, star, share and delete saved queries: the user's own, and those shared with them | 6 WRITE methods: `CreateSavedQuery`, `UpdateSavedQuery`, `UpdateSavedQueryStar`, `MoveMySavedQueries`, `DeleteSavedQuery`, `SetSavedQueryPolicy` |
| Changes and access | write | Propose and roll out database changes | *Propose:* Create sheets · Create and edit plans and issues · Run plan checks and reviews · Create, delete and restore releases · Create and delete revisions · Generate schema diffs. The project's approval policy decides whether a change needs approval · *Roll out:* Create a rollout · Run, skip or cancel its tasks, under the project's approval policy | 26 WRITE methods. Propose: 22 WRITE methods: sheet, plan, issue, release and revision writes, `RequestIssue`, `RunReview`, `DiffSchema`, `DiffMetadata`. Roll out: 4 WRITE methods: `CreateRollout`, `BatchRunTasks`, `BatchSkipTasks`, `BatchCancelTaskRuns` |
| Changes and access | write | Approve or reject issues | Each decision is confirmed in the user's MCP client before it is made · Role requests too: the form shows the role, the person and the scope · The approval rules and the project's self-approval setting apply, as in the console | 2 WRITE methods: `ApproveIssue`, `RejectIssue`, served only through the `decide_issue` tool |
| Changes and access | write | Manage data access: access grants and masking exemptions | *Access grants:* Ask for a time-boxed grant to run a specific statement, optionally with results unmasked or exported; the statement must be a read as far as the engine can check it · The grant starts only after it is approved, and a request that would need no one's approval is refused · A grant applies only where the project allows access grants · Revoke an active grant · *Masking exemptions:* Exempt one member from masking for a database, a schema, a table or a column, or for every database in a project, with an optional expiry · Each exemption and each removal is confirmed in the user's MCP client before it is made · Exempted data shows unmasked in query and export results | 2 WRITE methods and one use of a third. Access grants: `AccessGrantService/CreateAccessGrant` and `RevokeAccessGrant`, served like any WRITE method. Masking exemptions: `OrgPolicyService/UpdatePolicy`, served only through the `grant_masking_exemption` and `revoke_masking_exemption` tools, which ask the user to confirm, then add one exemption entry or remove one member from the entries whose condition matches exactly; other policy types and `CreatePolicy` and `DeletePolicy` stay refused |
| Workspace | write | Manage instances | Add, edit, sync, deactivate, delete and restore instances of every engine · Add, change and remove their data sources | 14 WRITE methods |
| Workspace | write | Manage databases and database groups | Sync databases · Move a database to another project · Change its environment and labels · Create, edit and delete database groups | 7 WRITE methods |
| Workspace | write | Manage projects | Create, edit, archive, restore and delete projects · Webhooks | 8 WRITE methods |
| Workspace | write | Manage service accounts and workload identities | Create, edit, delete and restore them · A new service account key is shown once, in the result · A new CI identity can roll out without approval, and it lasts until it is removed | 9 WRITE methods |
| Workspace | write | Manage workspace settings | The workspace's name, logo and general settings | `UpdateWorkspace`, and `UpdateSetting` for the general fields |
| Workspace | write | Manage connected services: AI, chat apps, mail and export | Their settings and credentials · Send a test mail | `TestEmailSetting`, and `UpdateSetting` for those settings |
| Policies | write | Manage users, groups and role assignments | Add, deactivate and restore users · Groups and their members · Who holds which role in the workspace and its projects | 6 WRITE methods |
| Policies | write | Create, edit and delete custom roles | | 3 WRITE methods |
| Policies | write | Manage sign-in: providers, rules and directory sync | Sign-in providers · Sign-up, MFA and password rules · A new directory sync token, shown once | 5 WRITE methods, and `UpdateSetting` for the sign-in fields |
| Policies | write | Manage policies for database changes: approval rules, SQL review, rollout and environments | | The SQL review config writes, and `UpdateSetting` and the policy methods for those types |
| Policies | write | Manage policies for data access: masking, query limits, and approval rules for access and role requests | | `UpdateDatabaseCatalog`, and `UpdateSetting` and the policy methods for those types |
| — | — | *Read-write serves the rows above* | | 189 methods. A change that is hard to undo, gives access or loosens a rule is confirmed in the user's MCP client first |
| — | floor | Change the MCP access policy, sign in or change a user's password, email or MFA, end your session, leave or delete the workspace, open an Admin mode session, use AI chat, change billing, read another user's query history or unshared saved queries, or, outside the audit log, show a stored secret | | 34 methods, FORBIDDEN or EXCLUDED |

Every row is displayed under every mode — served, or muted with a ✕ — and against every engine a
workspace happens to hold, so **every line on this card must be true on both axes: mode and engine.**
That covers every row, and equally the collapsed summary, the card captions and the "Best for"
lines, which are not rows and were missed the first time the rule was applied. The summary is the
line most admins read and often the only one. A
claim whose truth depends on the mode names the mode as a condition; a claim whose truth depends on
the engine says so without naming engines, because per-engine depth is out of scope for this card
(see below) and an enumeration goes stale the release a driver changes.

Both axes have caught lines here, and the engine axis caught the same line twice. On the mode axis,
the read-only clamp holds only under Read-only (`mcpReadOnlyClampApplies`), so without its qualifier
the data read row promised a whole-request refusal under Read-write while the DML and DDL row on the same screen
offered INSERT and DROP.

On the engine axis, three drafts failed in three different ways, and the shape of the failure is the
lesson. Naming engines (PostgreSQL, CockroachDB, Redshift) went stale against the Redshift datashare
carve-out and was outright false where an engine has no query validator: `refuseNonReadOnlyStatement`
bails before classification and refuses *every* statement, so Read-only serves no query there rather
than a shallowly-checked one. Replacing that with a universal — "queries stay read-only where
Bytebase does not gate per statement" — was false in the permissive direction, because the real
predicate is a conjunction (`HasQueryValidator && !engines.QueryNewACL`) that the sentence
collapsed: on Databricks, outside the ACL set and with no validator, `ValidateSQLForEditor` returns
its permissive default and the write executes. `mcp_sql_clamp.go` carries a comment warning against
exactly that call, eight lines from where the clamp reads it. (Since fixed: Databricks registers a
validator, and every read gate asks `classifyRead`, which has no permissive default.)

So: **state the bound, never the behavior.** Where a claim's truth varies along an axis the card
cannot enumerate, say what limits it — "as far as the engine and the user's own permissions allow",
"how deeply that can be checked varies by engine" — and let the reader learn the specifics from the
docs. An enumeration is wrong the release a driver changes; a universal is wrong the release an
engine is added.

Two further axes were found in review, each after it had already shipped a false line.

**Effect.** A refusal is a claim about what a session can cause, not about which methods it can
call, and the two come apart wherever a permitted method has an effect no annotation names.
`CreateIssue` is an ordinary WRITE; `startIssueWorkflow` calls `emitIssueCreated`, and the webhook
manager posts the issue title and description to whatever endpoint the project configured
(`backend/component/webhook/manager.go`). A Read-write session can put anything it has read into a
description, so the floor's "never … send data to a third party" was false while every method it
reasoned about was classified correctly. Reasoning from the annotation set cannot find this; only
following the effect can. **Check a claim about effects against effects, including the ones no
annotation names.**

The same axis caught a second verb in the same sentence one round later, and the tell was
vocabulary. "Never … open an admin connection" reads as a denial-reason
(`OPENS_AN_ADMIN_CONNECTION`, carried only by `AdminExecute` and `GetTaskRunSession`) and is false as
plumbing: `resolveDataSourceID` falls through to the ADMIN data source for any instance with no
read-only one, in either mode, and `sql_service.go` opens it with
`ReadOnly: clamped || type == READ_ONLY` — so under Read-write an ordinary MCP query runs on the
admin data source, not read-only. **A verb that names a mechanism is a claim about the plumbing and
has to be checked against the plumbing; name the feature the reader knows instead** — here Admin
mode, which really is refused.

**Complement.** A conditional line also asserts something about its complement, and a reader takes
the reassuring half. "Where Bytebase cannot check a statement, it is not verified before it runs" is
true as written and implies that where Bytebase can check, it does — but Read-write leaves
`mcpReadOnlyClampApplies` false and skips `validateQueryRequest` for every engine in
`engines.QueryNewACL`, so on PostgreSQL, the engine with the most complete parser, nothing
checks the statement at all. The conditional pointed its reassurance exactly where the product is
weakest. **If negating the condition yields a promise the product does not keep, drop the condition
or state the bound unconditionally.**

Dropping it unconditionally was the next round's defect, and the two rounds after that are the more
useful half of this entry. "This mode does not require a statement to be a read" is what the MCP
ceiling does — the clamp is off — but not what the product does: `Query` runs `validateQueryRequest`
under every mode for engines outside `engines.QueryNewACL`, and 13 of those 14 have a
registered validator, so a Read-write session there is still refused a write. The repair for the
complement axis had removed the engine axis from the one line that carried it, on a screen that
renders no row details. **A line being fixed on one axis is still a line, and has to be rechecked
against every axis — the one being repaired crowds out the rest.**

**Method.** The replacement kept the engine axis and named a consequence — lifted where Bytebase can
check, refused where it cannot — and that is still one variable too few. `Query` and `Export` do not
share a gate: `Query` skips the check for the ten `engines.QueryNewACL` engines, while `Export`
skips it only for MySQL. So on PostgreSQL under Read-write the same write runs through `Query` and is
refused through `Export`, and Export is a served row on the same card. The fourteenth engine breaks
it the other way: Databricks is outside the ACL set *and* registers no validator, so
`ValidateSQLForEditor` returns its permissive default, `GetQuerySpan` returns no spans, and the
access check falls back to `bb.sql.select` — a `DELETE` that runs unrefused, unclassified, and
authorized by a read permission (since fixed, as above). **The same statement, mode and engine can get different answers from
different RPCs; a claim about what runs has to name the operation as well as the engine.**

Four wordings later, the Read-write consent line stated the bound and stopped: "Capped by your own Bytebase permissions, and by what Bytebase supports for each database engine and each operation".
Both modes now share one bound line, which states the bound and names no consequence (D10).

Two choices in the wording are deliberate. The data read row says *Read database schemas and
data*, not "query data" or "Run queries", so the verb stays Read, as on every read row, and the
sub-item carries the rule that keeps it true under Read-only. "Query" is the wrong word beside the
write rows: under Read-write the same `query_database` tool runs INSERT and DROP, so a ✓ on "query
data" under Read-only can read as permission for any query. Schema and data reads share the row
because an agent reads the schema before it writes the query, and both are reads of the database
itself (D16). The DML and DDL row is not a method at all: it names the statement clamp being lifted,
because that is a real difference between the modes that no method name shows, and a future custom
policy will want it as its own switch.

Every sub-item names only what the served methods can do. Sheets are created, never edited: there
is no update RPC. Releases and revisions are created and deleted: `ReleaseService/UpdateRelease` is
classified WRITE but answers Unimplemented, and Revision has no update RPC, so "edit" would
advertise an operation that does not exist. The first edition's housekeeping row, which held sync
and saved queries before D16 split them, also named database settings and
labels, moving a database between projects, and database groups. Those five methods
(`UpdateDatabase`, `BatchUpdateDatabases` and the three database-group writes) were EXCLUDED until
2026-12-23 and are now served, and each asks the user first, because they redraw what governs a change: a database's project and environment decide which approval, SQL
review and access rules apply to a change, and which masking rules decide what a query returns; its
environment, its labels and the group expressions decide which databases a change that targets a
group runs on. An agent that edited them unasked would choose the checks on its own changes. The data
read row states the depth of the read-only check because only PostgreSQL, CockroachDB and Redshift open the
database session read-only; elsewhere the clamp is statement classification alone, and a statement
that classifies as a read can still call a function that writes. The proto calls the ceiling
"classifier-enforced, not proven", and the row says so in the admin's words.

Approval is stated as the project's policy, never as a promise. The backend requires an approved
issue before a rollout only when the project has `require_issue_approval` on, and even then a
release-backed (GitOps) plan with no issue deploys without one (`IssueRequiredForRollout` in
`backend/component/review/rollout.go`). Over MCP every rollout asks the user first, and the form
says when no issue was approved. An issue whose approval finding produced no template counts as approved
with no human acting. The console turns the flag on for new projects; the API default is off. A row
that said "of an approved change" would therefore promise more than the gate enforces, and the
wording an admin reads while choosing Read-write is the wrong place to be generous. What holds
unconditionally is that no approval decision is made over MCP without a confirmation in the client.
A Read-write session approves or rejects an issue only through the `decide_issue` tool. The tool
decides database changes, access requests and role requests. It asks
the user through MCP form elicitation, inside the same tool call, and acts only on an accepted form
with the box checked. Under Read-write, a client that cannot show the form gets the issue's console
link. The gate serves `ApproveIssue` and `RejectIssue` only to a request that carries the
confirmation, so `call_api` is refused. The workflow then decides as it does for a person: the
step's role, and the project's self-approval and last-editor settings. Bytebase records the decision
as confirmed in the client, not as proof that a person clicked: a hook in the user's own client can answer the form, and
that is the user's choice. Activating an access grant directly asks too, and so does re-checking an
access request when that would grant it at once. Whether MCP-originated rollouts should require approval regardless of the project
flag is a product question, not one this doc decides.

An access request that no one would have to approve is active at once, so filing one asks the user
first, and the form says that it is granted at once (`confirmUnattendedAccess` in
`backend/api/v1/access_grant_service.go`). The finding is saved on the request's issue at creation,
so an approval-rule edit afterwards cannot change it. Filing or retrying a role request over MCP
stays refused ([mcp-wider-read-write.md](mcp-wider-read-write.md), decision 39).

The DML and DDL row states its confirmation with a condition, because it works unlike the confirmed
tools: `query_database` asks before a query that may write only in a client that can show the form,
and runs it at once in one that cannot, where `decide_issue` and the other confirmed tools refuse.
A rollout behaves the same way. A statement filed as an issue runs as a rollout task, under the
project's approval policy.

A confirmed tool answers four questions in a fixed order: does the license include the write, does
the ceiling serve it, can the client show the form, does the user agree. The earlier answer decides
what the later one means: while the license or the ceiling refuses the write, another client would
not help and a user's yes would change nothing. The license goes first because it limits the console
too, while the ceiling limits MCP only: on a workspace without the license, raising the ceiling or
going to the console, which the ceiling's refusal advises, would not help. So the tool checks both
before it sends a form and before it says that a client cannot show one. It refuses as the handler
and the gate would, in their words: `LicenseService.IsFeatureEnabled` and
`auth.RefuseMCPMethodByCeiling` are the one rule and the one sentence for each. These follow
(BYT-10623):

- The handler and the gate still decide every write. The early checks only improve the answer, and
  the license can lapse or the ceiling be lowered while the form is open.
- For a client that can show the form, the checks are the last step before the form. A request the
  tool refuses, a change already in place and a role request keep their own answers. The ceiling is
  read live, so it cannot change unseen while the tool prepares the form. The license comes through
  the cache the handler uses, so a change made through another replica can reach both late.
- For a client that cannot, the checks stand where the form check does. What a tool checks before
  that keeps its own answer.
- A call that carries an answer to a form this server signed shows no form, so nothing is checked
  early: a decline is reported as a decline, and a write it sends meets the gate and the handler.
- A ceiling that cannot be read refuses the call as a retryable outage, never as a policy refusal.
- A failed subscription policy read returns `LICENSE_UNAVAILABLE`, not a request to upgrade.
  A verified plan without the required feature returns `LICENSE_REQUIRED`. Neither checks the ceiling.
- The early ceiling refusal is streamed as the gate's is, and not stored
  ([audit-what-produces-a-row.md](audit-what-produces-a-row.md)). An outage is not streamed, and
  neither is a license refusal.

A write declares the plan feature its handler requires. Approval rules need
`FEATURE_APPROVAL_WORKFLOW`; masking rules, and granting or revoking an exemption, need
`FEATURE_DATA_MASKING`. A test drives these four writes into the real handlers on Free and holds the
two refusals to one sentence. An issue decision, the just-in-time access toggle, an added instance
and a workload identity declare none, because no handler refuses them for a feature; when a
confirmed write's handler gains a feature check, the write must declare that feature too.

Adding an instance meets the plan's limits instead: how many instances the workspace may hold and
how many may be activated. They are not checked early. The answer rests on a count that another
write can change, and the store decides it under a lock at the insert. The plan alone does not
settle it either, since the user can make room in the console, or add the instance without
activating it.

`query_database` needs no early read: its form opens only on `Query`'s answer that a statement may
write, and `Query` applies the read-only clamp before it gives that answer.

The members row shows who holds which role, the groups and their members, each role's permissions
and every policy type, so an agent can tell which people an approval step waits on. Two choices in
its wording are deliberate. It says *members*, not users: `UserService` reads stay EXCLUDED, so a
member is the email in a binding, not an account record. And it names what it serves rather than
"other policies" or "settings". `GetSetting` serves four settings by name: the approval rules behind
the project's approval policy, which the propose and rollout rows speak of, and the environments,
semantic types and data classification. The gate refuses every other setting name, and
`ListSettings` stays EXCLUDED because it returns them all. An MCP read of the semantic types leaves
out the MD5 masking salt.

The row states no bound of its own; the section's shared line limits every session by the user's
Bytebase permissions. That line has to say permissions rather than what the console shows, because
the two differ at one edge: the console reads a policy only through `GetPolicy`, which asks for
`bb.policies.getMaskingExemptionPolicy` or `bb.policies.getMaskingRulePolicy` on those two types,
while `ListPolicies` asks only for `bb.policies.list` and returns every type. Every built-in role
that holds `bb.policies.list` also holds both masking permissions, so the edge reaches custom roles
only. An access grant, which the changes read row serves, carries the statement its requester
asked to run, which is SQL another person wrote; the floor's query-history promise still holds,
because it rests on `SearchQueryHistories` pinning the creator, which no row touches.

### The verb rule

The verb names the row's effect on the customer's databases. *Read*: none. *Propose*: none until it
is approved. *Request*: none until it is approved, and then access to one statement's results,
unmasked or exported if asked for. *Approve*: none directly; the issue proceeds: a change rolls out
as the project's rollout policy allows, and an access request takes effect. Role requests stay in
the console. *Grant*: direct and standing: an exempted member sees the covered data unmasked in
query and export results until the exemption ends or is revoked. *Run* and *Roll out*: direct. *Export*: data leaves the product. *Add*,
*Sync* and *Create*: something new the workspace manages, which opens a standing path: an added
instance's databases join a project for good, a sync registers a database created on the server
since the last one in the instance's project, and a created workload identity can roll out without
approval, so each title names what it adds, syncs or creates. *Change*, on the policies row:
the rules every later case runs under, and a masking rule among them decides what every later query
and export returns, which is why the title names masking rules rather than "policies" alone. *Manage*: configuration
only, no data path, unless its object names the effect. Within a tier the verb repeats; it changes
only where the effect changes.

A row that joins parts with different verbs leads with one head verb (D15), and then the head's
object has to carry the hazard the parts' verbs carried. "Manage data access: access grants and
masking exemptions" stands for *Request*, *Grant* and *Revoke*, and its object says what both
give: access to data, which an exemption gives directly and for as long as it stands. "Manage
masking rules and exemptions", rejected in the first BYT-10597 revision, failed exactly here: its
object named a configuration, so the standing unmask was hidden. The parts' own verbs stay in the
docs sub-items, where Request and Grant are told apart.

One verb for the whole write tier was tried and rejected:

- **Write** for every write row: "Write query results" (export writes nothing to a database), "Write
  change proposals" (nothing reaches a database until approval), "Write rollouts" (not English),
  "Write database housekeeping" (reads as a data change).
- **Change** for every write row: fails for exports and rollouts, and makes "Change proposals" and
  "Change data with SQL" read as the same thing — the distinction the approval step exists to
  protect.
- **Manage** for every write row: hides the hazard on exports and on SQL.

Per row: *Propose* over Create (Create fits the method names but hides that the project's approval
policy may still require approval); *Export* over Read or Download (Read hides the egress hazard,
which is why Export is WRITE-class in the first place); *Manage* over Update or Maintain (Update
reads as a data change, Maintain is vague); *Request* over Propose (a proposal waits for approval
only when the project's approval policy says so, a session's request always does, and what an approved request
gives is access to data, not a change); *Approve* stays out of the propose row,
because deciding someone's proposal or request is a different effect from filing one, and out of
the policies row, because it decides one issue while the approval rules decide every later one
(D16). *Create*, not Manage, for workload identities: creating one is the only identity write served
(`UpdateWorkloadIdentity` is FORBIDDEN, deleting and restoring are EXCLUDED), so Manage would
claim edits the session cannot make. Rollouts join proposals in one row and
DML/DDL keeps a row of its own, because a custom policy will want "run approved rollouts, but no
ad-hoc SQL" — the workflow the product exists for — and that line falls between two rows.

The tier is named by the tag on each allowed row, so no row repeats it in its title.

## Decisions

**D1 — Placement: a disclosure inside the Access policy section, collapsed by default.**
Not a drawer (a second surface, one mode at a time) and not a separate section (it belongs to the
policy it describes). Collapsed, the trigger line *is* the mode's description, the summary under
Copy. The Read-write line names the read half as "everything Read-only reads", because it serves
exactly the read rows Read-only serves. The line never repeats the mode
name, which the chip (view) or the
selector (edit) already shows. Expanded, it becomes the list's heading, "What this
policy allows" (D14). In view state it sits under the chip line; in edit state it
sits under the selector and its "Best for" line, so the cause and its effect are adjacent. The open
state carries across the view-to-edit transition within a page
visit, and starts collapsed on the next one. Remembering it per browser was cut in review as more
machinery than a settings page visited this rarely earns.

**D2 — Content: row titles only; what each row covers is in the docs.** Expanded, each row shows
its title, and an allowed row its tier tag, nothing else. Under the groups, one link, "What each
capability covers", opens the MCP docs page at its "What each mode allows" heading
(`https://docs.bytebase.com/integrations/mcp#what-each-mode-allows`), whose table lists each row's
sub-items (The rows, middle column). No method names, no permission names, no counts. The row no mode serves is
the last row, under its own heading (D14), because it is what a security-minded admin reads first and
what keeps the list honest about the 34 methods no mode reaches. There is no constants line under
the list; the facts it would carry (capped by the user's own permissions, what the audit log
records) are the section description (D4).

The first version put the sub-items behind one "Show details" toggle for every row at once
(per-row expanders were rejected as fiddly). BYT-10597 removed it: opened, it put a long reference
line under each of sixteen rows, and an admin choosing a mode needs the titles, while the
sub-items are reference for the few who audit a row. Their caveats do not disappear from the
product's promises: the titles are bounded once by the section description (and on the consent
page by its one caption, D10), and the docs carry the rest. Three sub-items are caveats rather than
reference — a write query runs without asking in a client that cannot show confirmations, a CI
identity is not limited by this policy and lasts until removed, an added instance's databases join
the project for good. The first goes on the consent page, in the Read-write caution (D10), because
it is what the person approving most needs: a write can run with no prompt and no review. The
other two move to the docs with the rest. On the settings card they are one link away, and the card
does not say that a workload identity or an instance's project membership outlasts a later downgrade;
that is accepted with the move.

**D3 — The mode chip is the subject; the "In force" line and the mode sentence go.** The
three-stripe icon and the words "In force" are removed. View state reads: the mode chip (success
for Read-only, warning for Read-write, destructive for Disabled), Edit policy on the right; then
the disclosure line, which carries the description.
The mode chip carries the mode's icon before its name — the same Lucide glyph as the card in edit
state (`Unplug`, `Eye`, `PencilLine`) — so the identity an admin picked is the identity shown in
force. The chip is the only place the mode's color appears; the cards stay neutral, because a
control must not look like a status badge and the accent must remain the one selected-state color.
The separate sentence under the chip is retired for Read-only and Read-write, since the disclosure
line says the same thing; Disabled keeps its sentence, "No MCP session can connect to this
workspace.", because it has no list. "Active" was considered and rejected as the label: "Active ·
Disabled" contradicts itself, and a chip under a section titled Access policy needs no label. The
chip announces "Current policy: Read-only" through visually hidden text, never through
`aria-label`: a chip is a bare `span`, whose implicit `generic` role ARIA forbids naming, so a
label put there is dropped and the deleted "In force" text is replaced by nothing. Tests assert
the rendered name rather than the attribute, which satisfies a DOM query while naming nothing.

**D4 — The two notes under the card move and shrink.** "A ceiling change applies to the next
request…" shows only while editing, as "Applies to every running session's next request.", and
names the change when the form is dirty: "Read-only → Read-write applies to every running
session's next request." Since 2026-12-20 a connection approved as Read only does not follow a
raise, and both lines say so ([mcp-consent-layout.md](mcp-consent-layout.md) D15). The note on what the audit log records is a fact about the
feature, not about the current state, so it joins the section description: "All operations
executed via MCP will be recorded in the audit log." The section description is the bound line
followed by this line; the consent page folds them into one caption (D10).

The line is broader than what the database stores. Per
[audit-what-produces-a-row.md](audit-what-produces-a-row.md), a row is written for a call to an
audited method that reaches its handler. `SQLService/Query` is the only audited READ method, eight
WRITE methods are unaudited (the four syncs, `DiffSchema`, `DiffMetadata`, `CheckRelease` and
`UpdateSavedQueryStar`), and a call that the ceiling gate or a permission check refuses before its
handler is only streamed, when audit logging to stdout is on. The first BYT-10597 revision named
only what is stored ("Queries, exports, proposed changes and rollouts are recorded in the audit
log."); Peter Zhu chose the broader line on 2026-11-25 as good enough for the card, over that one
and over "Queries, exports, changes and policy updates made through MCP are recorded in the audit
log." The cost, accepted with the choice: an admin who checks the log for a schema read, a sync or
a refused call finds no row. The docs page lists what is recorded and where refusals go, so the
precise statement is one link away on the settings page.

**D5 — Edit state: icon cards, the selected mode's "Best for", and the pick's ladder.** The
three mode cards lose their descriptions; they duplicated the ladder. What remains is the shape of
the instance engine selector: three bordered cards in a row, each with a Lucide icon, the mode name,
and a three-word caption — Disabled "No sessions connect", Read-only "Explore and query",
Read-write "Change data and schemas". The icons are `Unplug`, `Eye` and `PencilLine` from
`lucide-react`, which the frontend already ships: unplug says nothing connects, in the same
vocabulary as the Connect a client section below; eye is view only; pencil-line is write. Icons
are grey and turn accent on the selected card, which also carries the accent border, ring and
tint; no red, green or amber on the cards, so the mode's color keeps meaning one thing on the chip.
A label-only card was tried and read empty; the shared segmented control was tried and read as a
toggle. The caption costs nine words and gives back the at-a-glance comparison the old cards
provided. Under the cards, one line: the "Best for" of the selected mode, shown once instead of
three times. Under that, the disclosure for the picked mode, rendering exactly what the view would
show after saving. No "adds N over Read-only", no added or removed marks, no comparison against the
stored mode: the muted rows already show what a pick does not serve. The edit state is about 90
words collapsed and 140 expanded, down from about 215 and 375 in the first draft of this design.

**D6 — Marks: ✓ or ✕, plus a tier tag on served rows only.** A served row
shows ✓, a `success` "read" badge or a `warning` "write" badge after its title, and full-contrast
text. An unserved row shows ✕, muted text, and no badge; the row no mode
serves is marked like any other. Under Read-only the write rows are unserved, so a "write" badge
never appears there.

**D7 — Disabled.** In view, the chip and the sentence "No MCP session can connect to this
workspace." are the whole answer; no disclosure. In edit with Disabled picked, the Disabled card is
selected, the "Best for" line reads "keeping MCP off until you are ready to turn it on", and the
disclosure slot holds a static line in the soft error tone of the ✕ marks, "Nothing is allowed; no MCP
session can connect.", so red means "no capability" everywhere on the card. It is not a button and
does not repeat the mode name.

**D9 — The Authentication Required alert on the MCP page is removed.** Its two sentences already
exist on the page: "approve access in the browser" in the Connect a client description, and
"appropriate permissions" in the section description. Connect a client gains the one clause that
was useful: "Add Bytebase to your AI client and start asking. On first connection you sign in and
approve access in the browser."

**D10 — The consent page uses the same rows in the same groups, and bounds them once.** Since 2026-12-23 the page has a permission choice and the grouped list, folded, with no summary; its bound and audit lines are one caption. [mcp-consent-layout.md](mcp-consent-layout.md) (D12) decides that page, and the permission choice replaces the mode chip on the Read-only and Read-write
cards; what follows still holds for the list it folds, whose rows follow the chosen permission. The
Disabled and unreadable consent cards keep the label "Workspace policy", since they show the
workspace's policy as it is now. The list is the settings page's (D14). Then the one
caption of the layout doc's D12.
Read-write keeps its caution: "An AI session with write access makes real changes, including to users,
roles and sign-in. In clients that can't ask for confirmation, write queries and rollouts run without
asking. Approve only on a machine you control."
One wording table serves both surfaces. There is no docs link, so the approval
screen stays one decision. Where each part sits and what stays on screen is
[mcp-consent-layout.md](mcp-consent-layout.md)'s: it pins the bound and audit lines and the caution
with the buttons.

Neither surface carries a detail line per row, so the whole list is bounded once, on the line that
limits it by the reader's own permissions: "Every MCP session is limited by the connected user's
Bytebase permissions." It states the bound and stops, in both modes. A first version gave each mode
its own bound and named a consequence for Read-only; the consent page and the settings page were
unified on one line in [#21517](https://github.com/bytebase/bytebase/pull/21517) (since 2026-12-20
the consent page states it in its own caption, [mcp-consent-layout.md](mcp-consent-layout.md) D12), and every
consequence clause written for Read-write had been false once (see the complement and method axes
in The rows). The ✓ marks read as what the policy admits rather than what will succeed. The bound
line carries a neutral glyph and no "Allowed" mark, so it is not counted as a further grant.

Until 2026-11-25 the line went on: "… and the target database engine's supported operations."
Peter Zhu dropped that clause: the line is about who the session acts as, and per-engine support is
docs material (Out of scope). The engine axis is not dropped with it. Under Read-only, the collapsed
summary still says a request carrying anything that cannot be shown to be a read is refused, and the
docs carry the data read row's sub-item: how deeply a statement can be checked varies by engine, and
on some engines no query runs at all. The cost, accepted with the choice: on a workspace whose only
engine refuses every statement under Read-only, both surfaces show "Read database schemas and
data ✓" with no qualifier beside it. On the settings page the collapsed summary carries the
Read-only rule; the consent page, which renders neither the summary nor the docs link, carries no
engine caveat at all. Schema reads still work there; queries do not. Under Read-write the same
holds for "Run DML and DDL statements ✓": where an engine's query validator refuses writes in every
mode, a write runs only as a rollout, and neither surface says so beside the row.

**D11 — The wording is bound to the classification by instruction, not by a lint.** The rows
claim to cover every READ and WRITE method: each title names its main objects, and its docs
sub-items list the rest. A title therefore does not name everything its row serves; under Read-only
the card does not say that a session can read workload identities and who can sign in as them, which the
workspace read row's sub-items do. That is accepted with the second revision's shorter titles.
A method annotated into either class is
served the moment it is annotated, whether or not a row names it. The first draft closed that with
a row table in `backend/api/v1/mcp_gate.go` and a lint in `mcp_gate_test.go`, so a class change
failed CI until the table — and therefore the row wording — was reviewed. That was dropped: it
bought a mechanical check at the cost of a second table to keep in step, on a set that changes
rarely and only in commits already about MCP classification. A later review pointed out that a
cheaper check exists and needs no second table: `TestMCPClassificationInventory` already renders the
annotations into `backend/api/v1/testdata/mcp_method_classification.md`, whose header carries the
same per-class counts this row table sums to, so asserting those integers would fail on exactly the
change that requires the reread. That is a real option and it is not the one taken; what it buys is
a prompt to reread, not proof that the wording is right, and the decision here is to spend the
reread on the instruction rather than on a gate. The cost of the trade is unchanged and stated
below. The rule instead lives under Metadata
and API conventions in the root `AGENTS.md`: annotating an RPC READ or WRITE means rereading the
rows and rewording one, or adding one, when none describes it. The cost of the trade is that a
reclassification which skips that reread is silent — the page keeps its old sentences and an admin
picks a ceiling on them. No new API and no field the frontend reads: the product shows no counts, so
it needs only the static tier of each row. The one code change is a comment on `MCPMethodClass` in
`proto/v1/v1/annotation.proto`, stating that the class is disclosed to admins as capability rows —
put where the annotation is typed, since that is where the reread has to happen. It is worded as a
fact rather than a chore, and names no repo path, because proto comments ship into the published API
reference.

**D12 — MCP sessions follow the caller's own masking provisioning.** On 2026-09-23, Vincent Huang
and Peter Zhu decided to retire the "Ignore masking exemptions" toggle (`ignore_masking_exemptions`,
field 2 of `MCPSetting`) before the 3.23.0 tag. The toggle came from the MCP design work in
[#21216](https://github.com/bytebase/bytebase/pull/21216), and no customer stated a requirement for
it. The former D8 set the toggle's copy and is removed; its note on the Read-only description
sentence moved to Copy. An MCP session now applies the caller's own masking provisioning exactly as
the console does, including masking exemptions and the unmask carried by an access grant. There is
deliberately no setting that forces masking for MCP sessions. Field 2 is deleted without a
`reserved` entry, because no other field is expected to take the number. Stored rows need no
migration, because the store's unmarshaler discards the unknown key and the next save rewrites the
row without it. The masked-write guard stays, because it never depended on the toggle.

**D13 — Read-write changes workspace administration after a confirmation.** Under Read-write, the
agent can do what its user may do in the console, except what the floor row names. A change that is
hard to undo, gives access or loosens a rule runs only after the user confirms it in the MCP client
([mcp-wider-read-write.md](mcp-wider-read-write.md), W1 to W10).
Approval and masking rules bound what a user's agent can change and read, an instance's databases
join its project for good, and a workload identity signs in outside this policy until it is removed
and can roll out without approval, so this is a trade: the confirmation checks
intent and is not a security boundary, since a hook in the user's own client can answer the form. An
admin who wants no agent to change a setting chooses Read-only. Vincent Huang decided on 2026-11-02
that admin changes are no more dangerous than the DDL and DML that Read-write already runs, and that
a user who does not trust the agent with a setting changes it in the console.

**D14 — Three groups by subject, instead of one list with dividers.** Since 2026-12-23 the rows sit
under Database access, Changes and approvals, and Workspace administration, which holds D16's
Workspace and Policies. Each heading is 14px medium over the 14px rows, never smaller, and counts what
the mode allows, a row keeps its place in every mode and only its mark changes, and the row no mode
serves is last, under "Never allowed over MCP". Until then there were two groups, "This policy allows" and "This policy does not allow". With 22 rows, that
made an admin find one subject in two long lists, and moved rows when the mode changed.

The first version drew one list of all sixteen rows with "Read-only stops here" and "Read-write
stops here" dividers, plus a red "Never, in any mode:" line under it. Rejected in BYT-10597: the
dividers ask the reader to know the modes are nested, put the boundary of the mode in force
mid-list, and under Read-only name a mode that is not in force. The red line was a third kind of
"not allowed" beside the — rows; once a group says what the policy does not allow, the line is one
more such row, and its label is dropped. It holds in every mode, so switching modes in edit state
shows it staying put.

**D15 — Rows merge only within a category, and a row that joins different things leads with
what they share.** Two rows merge when they are in one category (D16) and an admin would weigh
them together. A row on one object names its verbs: "Propose and roll out database changes", "Create, edit
and delete custom roles". A row that joins different things leads with a head that says
what they share, then names every part after a colon, so the list reads as complete: "Manage
sign-in: providers, rules and directory sync", "Manage data access: access
grants and masking exemptions". "Including" and "such as" are not used, because either reads as a
sample and promises changes the session cannot make: the MCP access policy itself, every other
setting and every other policy type stay refused. A head verb that stands for several parts' verbs
has to name the effect in its object (the verb rule).

Rows that stay alone: running DML and DDL, which an admin chooses or refuses Read-write over, since
it runs outside any review; exporting, where data leaves Bytebase; approving and rejecting issues,
a decision on one case that is apart from the rules behind it (D16); saved queries; and CI
identities, where one verb is served. The table keeps every part apart, so a custom policy that
needs one as its own switch can split a row again, and "Keeping the rows true" applies to each part
unchanged.

The read rows follow the categories, but for the audit log: an admin may
allow reading the inventory and not what other people did. Schema reads join data reads, since an agent reads
the schema before it writes the query; the inventory that "Read schemas and metadata" also held
moves to the workspace read row.

History. The first edition had sixteen rows, by API service. The first BYT-10597 revision merged
write rows by object, to eleven rows in all: approving issues with the approval rules, masking rules
with exemptions, adding instances with workload identities, requesting access grants with exporting. Each
of those pairs put a decision on one case beside a rule for every case, or one category beside
another, and review on 2026-11-25 asked for the data plane and the control plane to be told apart.
This revision splits those pairs along the categories and merges within each, to thirteen. The
wider Read-write added the rest on 2026-12-23: a new action joins a row when an admin who allows the
row would allow it too, and gets its own when it gives access, handles credentials or changes a limit.

**D16 — Four categories, placed by two questions; the list runs reads first, then by category.**
Two questions and one tie-break place the capabilities; the cases listed below record the ones
that needed a decision, so a newly classified method is placed by them rather than by taste.

1. *Plane.* A capability that acts on one case, such as a database's contents, one change or one
   person's access, is data plane. One that sets something every later case runs under, a rule or
   the inventory and identities later cases run on, is control plane.
2. *Data plane:* does it touch the database itself? Yes: **Databases** (schemas, queries, DML and
   DDL, exports, saved queries). No: **Changes and access** (plans, rollouts, issues, approvals,
   access grants, masking exemptions). *Control plane:* does it set a rule? Yes: **Policies**
   (roles, approval rules, masking rules, access-grant settings, review configs). No:
   **Workspace** (projects, instances, databases as inventory, workload identities, sync).

A read takes the category of what it reads. The pairs the split was drawn to separate:

| One case (data plane) | A rule for every later case (control plane) |
|---|---|
| Approve or reject an issue | Change the approval rules |
| Request or revoke an access grant | Turn a project's access grants on or off |
| Grant or revoke a masking exemption | Change the masking rules |

Cases the questions decide that a reader might place otherwise: saved queries are Databases, a
person's own SQL that runs against the database; changelogs and revisions are Changes and access,
the record of what changes did; a workload identity is Workspace, an identity the workspace manages, as
an added instance is a server it manages; sync is Workspace, a refresh of what Bytebase knows about
its inventory, with no effect on a database's contents; column
classification, review configs and CEL parsing are Policies, the conditions rules apply; an
instance's database roles are Databases. Masking exemptions are read through `GetPolicy` and
`ListPolicies`, which serve every policy type, so they are listed under the Policies read row while their writes are
Changes and access. The read follows the method that returns it; splitting the method's result
across two rows would make neither title true alone.

**Tie-break.** A row takes the category of its head object, and a method that serves only that
object follows the row. Creating a workload identity also grants it a project role through
`ProjectService/SetIamPolicy`, and the row stays Workspace, with GitOps named in its title.

**Order.** Reads before writes, so Read-only's allowed group stays a prefix (Principle). Within a
tier the categories run Databases, Changes and access, Workspace, Policies. That is also the order
of use in Bytebase Cloud's MCP audit log over the 90 days to 2026-11-24: queries far outnumber
every write, filing, checking and rolling out changes are the only writes in steady use, and
policy writes are the rarest. Within a category, the most used row first, by judgment where the
log is silent, since most reads are unaudited.

**Not drawn.** The category orders the list and is not shown on either surface. With reads first,
every category would appear twice under Read-write, once among the reads and once among the writes,
and a heading per category would double the groups D14 reduced to two. The docs table carries the
category as a column, and `mcpCapabilityRows.ts` records it per row, so a test can hold the order to
this rule.

Rejected cuts: by API service, the first edition's, which put a decision and the rule behind it in
one row; data plane and control plane alone, which leaves a direct DROP and a reviewed change in one
group, though that difference is what Bytebase exists for; by risk (read, reviewed, direct, rules),
which repeats what the tier tags already say.

## States

| State | What the section shows |
|---|---|
| View · Read-only or Read-write | Chip line with Edit policy; the disclosure line as the description, collapsed on every visit (D1). |
| View · Disabled | Chip line; "No MCP session can connect to this workspace." No disclosure. |
| View · unreadable, unserved, read failed | The existing warning or error, unchanged. No disclosure. |
| Edit · Read-only or Read-write picked | Icon cards with the pick selected; the pick's "Best for" line; the disclosure for the pick, collapsed by default, rendering the post-save view, expanded as the groups (D14) and the docs link; separator; footer sentence (naming the change when dirty), Cancel, Save (enabled only when dirty). |
| Edit · Disabled picked | Icon cards with Disabled selected; its "Best for" line; the static soft-error line in the disclosure slot (D7); separator; footer sentence (naming the change when dirty), Cancel, Save. |
| Edit · nothing picked | Only reachable from an unreadable or unserved ceiling: icon cards with no selection; "Pick a mode to save this policy." in the disclosure slot; Cancel, Save disabled. |
| Consent page | The permission choice; the projects and the capabilities, each folded; one bound and audit caption and, under Read and write, the caution, pinned above the buttons ([mcp-consent-layout.md](mcp-consent-layout.md) D12). |

## Copy

The strings as decided, with the reasoning that picked them. The locale files are what ships and
what to edit; this section is the record of why, and a copy edit is expected to update both. Keys
under
`settings.mcp.ladder.*` are new; the rest replace existing `settings.mcp.*` and
`oauth2.consent.mcp.*` values.

- Section description: the bound line and the audit line, "Every MCP session is limited by the
  connected user's Bytebase permissions. All operations executed via MCP will be recorded in the
  audit log." The consent page folds them into one caption (D10). What the audit line claims
  beyond what is stored, and why it was chosen anyway, is in D4.
- Disclosure line, collapsed. Read-only: "Read schemas, data, plans, rollouts, issues, access grants,
  projects, instances, databases, the audit log, users, roles, policies and settings; a request
  carrying anything that cannot be shown to be a read is refused, and query results are not
  exported". Read-write: "Read everything Read-only reads; run statements, export, propose and roll
  out changes, approve, and manage data access, saved queries, instances, databases, projects, users,
  roles, sign-in, settings and policies".
  List heading: "What this policy allows". Group headings: "Database access", "Changes and
  approvals", "Workspace administration", each followed by "{n} of {total} allowed", then "Never
  allowed over MCP". Docs link: "What each capability covers".
- Disabled — view sentence: "No MCP session can connect to this workspace." Edit static line:
  "Nothing is allowed; no MCP session can connect."
- Card captions: Disabled "No sessions connect"; Read-only "Explore and query"; Read-write "Change
  data and schemas".
- "Best for" lines, unchanged: Disabled "keeping MCP off until you are ready to turn it on";
  Read-only "querying and exploring data, including by people who do not write SQL"; Read-write
  "making database changes through an AI agent, still capped by each user's own permissions".
- The Read-only description sentence ("Sessions can explore schemas and run read-only queries…")
  is retired everywhere; its content lives in the Read-only summary and in the data read row's
  sub-item.
- Row titles: the table above, verbatim. Sub-items: the docs page, from the same table. A title
  uses the console's own noun: "workload identities", not "CI identities", which no screen says.
- The row no mode serves: "Change the MCP access policy, sign in or change a user's password, email or MFA, end your session, leave or delete the workspace, open an Admin mode session, use AI chat, change billing, read another user's query history or unshared saved queries, or, outside the audit log, show a stored secret". It names, item by item, what no
  mode does. The verbs claim only what is refused **whatever the caller's permissions** and by
  **whatever effect** a served method has.
  That second rule cost three drafts. MCP's ceiling removes methods by class, so an ownership claim
  ("never read other people's SQL", then "never browse everyone's saved SQL") was false: a saved query
  can be shared, and a project-wide `bb.savedQueries.get` reached the rest. Since 2026-12-23 the text
  names "another user's query history or unshared saved queries", and it is true: the methods that list
  them are refused, and the saved query handlers hold an MCP session to its own and shared ones whatever
  the role ([mcp-wider-read-write.md](mcp-wider-read-write.md), decision 25). A fourth draft added "or
  send data to a third party" and was false on the effect axis: `CreateIssue` is served under
  Read-write and its webhook posts the title and description outward. It is not replaced by a row
  caveat — the webhook fires identically for an issue a human files in the console, so it is a
  property of the workspace's notification config rather than of this ceiling, and the propose
  row already says the session can file issues. The fifth draft read "open an admin
  connection" and was false on the same axis for the opposite reason — it named the plumbing rather
  than the feature, and MCP does reach the admin data source. It names Admin mode now.
- Tier badges: "read", "write".
- Footer, clean: "Applies to every running session's next request." Dirty: "{from} → {to} applies
  to every running session's next request." Both, and the saved notification, also say a connection
  approved as Read only stays Read only after a raise (D4).
- Connect a client: the sentence in D9.
- Consent: the settings page's group headings and row titles; the caption
  "Limited by your own Bytebase permissions. Recorded in the audit log."; the Read-write caution with
  its added clause (D10; [mcp-consent-layout.md](mcp-consent-layout.md) D12).

## Implementation

The first version's implementation, then the two BYT-10597 revisions, each of which supersedes
what came before where they differ: the first removed the details control, the dividers and the
floor line; the second regroups the rows by category.

### Frontend

- New `MCPCapabilityLadder` beside `MCPAccessPolicySection.tsx`, props `mode`, `expanded`,
  `details`, `onExpandedChange`, `onDetailsChange`. It derives the served set from the mode by tier:
  READ_ONLY serves the read rows, READ_WRITE both tiers, DISABLED none. No comparison logic.
- Disclosure behavior belongs in a shared primitive per the UX contract. There is no
  `Collapsible` in `frontend/src/components/ui/` today; add one wrapping Base UI's Collapsible
  (trigger with `aria-expanded`, panel region) rather than hand-rolling it in the feature.
- The mode selector keeps the `RadioGroup` and `RadioGroupItem` semantics with the radio hidden
  (`radioClassName="sr-only"`), and renders each item the way `InstanceEngineRadioGrid` in
  `InstanceFormBody.tsx` renders an engine: `rounded-sm border px-3 py-2`, selected
  `border-accent bg-accent/5 ring-1 ring-accent`, hover `border-accent/50`. Each item holds the
  Lucide icon at `size-5` (`text-control-light`, `text-accent` when selected), the label at
  body size, and the caption at caption size. Verify the item shows the shared focus ring with the
  radio hidden.
- The ladder is an unframed region: the trigger row and the rows are separated by
  `border-block-border` hairlines, with no outer frame, so the change adds no card inside the
  section's existing framed card. (Design mocks draw a light border around the ladder for
  legibility; the implementation does not.)
- Marks use the shared `Badge` (`success` for read, `warning` for write). The floor line and the
  Disabled static line use the `error` semantic tokens at low opacity; no raw palette colors, no
  `dark:` variants.
- `MCPAccessPolicySection.tsx`: remove the `Rows3` icon, the in-force string, the mode cards and
  the mode sentence; render the chip through the shared `MCPModeBadge`, which the consent page
  also uses, so one component carries the glyph and the accessible name for both surfaces;
  strip the mode cards to icon, label and caption and add the "Best for" line
  under them;
  move the audit sentence to the section description; show the footer sentence only while editing
  and interpolate both modes when dirty.
- `MCPPage.tsx`: remove the Authentication Required alert; extend the Connect a client description.
- `MCPConsentCeiling.tsx`: replace the read, write and workflow lines with the row titles from the
  same table.
- Locale: keys under `settings.mcp.ladder.*` in all five locale files. The retired mode-description
  keys are removed, not left empty. `frontend/scripts/check-i18n.mjs` enforces cross-locale
  parity over all of them; the four template-keyed families (`ladder.row.`, `.stops.`, `.summary.`,
  `.tier.`) are registered in its `DYNAMIC_PREFIXES`, which exempts them from both the missing-key
  and unused-key checks, as it does for every other template-keyed family in the product. A row id
  with no copy renders its raw key on the page, and the e2e spec, which reads every row's title from
  `en-US.json`, fails to load; an orphaned line after a rename is dead weight in the locale files. Both need a row renamed, which is rare, so neither
  earns a check of its own.
- Tests: the served set per mode; the disclosure collapsed by default, opens, follows the pick, and
  starts over on the next visit; the details toggle reveals sub-items on every row; the
  "Best for" line follows the selection; Disabled renders the static line in edit and the sentence in
  view; the consent page renders the row titles; one e2e case that edits Read-only to Read-write,
  saves, and sees the chip change.
- Run `node frontend/scripts/check-ui-guideline.mjs`; the change must not add to the legacy
  baseline.

### Backend

No behavior change. One comment on `MCPMethodClass` in `proto/v1/v1/annotation.proto` and its
regenerated output; the rule that keeps the row wording true is an instruction under Metadata and
API conventions in the root `AGENTS.md` (D11), not code.

### Revision for BYT-10597

Two PRs, in this order, because the card links to a docs anchor that has to exist when the
release ships.

1. **Docs (bytebase.com), `docs/integrations/mcp.mdx`.** Under Access policy, a "What each mode
   allows" table: one entry per row in The rows, titled as in the product, with its sub-items, and
   a column for the modes that serve it; the row no mode serves closes the table. The settings card
   links to that heading (D2). The table
   replaces the page's mode table. The "What no mode allows" list stays, and every line that a row
   contradicts, in either mode, is cut back to what is still refused. Read-write contradicts the
   lines on changing approval and masking rules, adding instances to projects, and creating CI
   identities with a project role; every mode contradicts the line on reading workspace settings,
   since the members row serves four of them. What those lines still refuse, such as workspace IAM
   and other workspace settings, stays. The same PR corrects the rest of the page where it
   trails the product: it has no lines for adding instances, creating CI
   identities, or changing approval or masking rules, and it says an agent cannot read the approval
   rules, which the members row now serves.
2. **This repo: this doc, then the frontend, in one PR.** It delivers D1, D2, D4, D6, D10, D14 and D15.
   - Rows: `mcpCapabilityRows.ts` lists the eleven capability ids of The rows in order, with their
     tiers. The floor is not one of them: `MCPCapabilityList` renders it from its own key,
     `settings.mcp.ladder.floor.text`, as the last row of the second group in every mode (D14), so
     the tier type stays read and write, and the rule that Read-write serves every listed row stays
     true.
   - `MCPCapabilityList` renders the two groups from the mode, with no `details` or divider
     options; `MCPCapabilityLadder` drops its details control and renders the docs link, and since its trigger
     is the first group's heading (D1), it passes only the second;
     `MCPConsentCeiling` drops its details control, labels its card "Workspace policy" and passes
     its two headings.
   - Locale, all five files: reword `ladder.heading` to "This policy allows"; add the "does not
     allow" heading, the consent "may not" heading and the docs link; reword `floor.text` to the
     floor row; reword the titles of The rows, the audit line (D4) and the Read-write caution
     (`oauth2.consent.mcp.write-caution`, D10); remove the `stops.*` family and its
     `DYNAMIC_PREFIXES` entry, `floor.label`, `show-details`, `hide-details` and every
     `row.*.details`.
   - Tests, named by what they assert: each mode's two groups (D14 counts, Read-only and
     Read-write); the row no mode serves is last in the second group in both modes; no details
     control on either surface; the consent page renders both headings; the settings card renders
     the docs link. `frontend/tests/e2e/workspace/workspace-mcp-policy.spec.ts` reads row titles,
     a row's details and the audit sentence from `en-US.json`, so it moves to the new ids and the new
     audit line, and asserts the groups instead of the details and dividers.

### Second revision for BYT-10597

Two PRs again, and the docs PR still merges first: its table is rebuilt on the new rows, and the
card's link lands on it.

1. **Docs (bytebase.com), `docs/integrations/mcp.mdx`.** The "What each mode allows" table takes
   the thirteen rows and the floor of The rows, in their order, with a Category column (D16), each
   row's sub-items, and the modes that serve it. The page's audit section lists what the audit log
   records and where refusals go, since the card's audit line no longer does (D4), and the per-engine
   depth the bound line no longer names stays on the page (D10).
2. **This repo: this doc, then the frontend, in one PR.** It delivers D4, D10, D14, D15 and D16 and the
   floor row, with the ✕ mark of D6, which was committed after the first revision merged.
   - Rows: `mcpCapabilityRows.ts` lists the thirteen capability ids of The rows in order, each with
     its tier and its category. A unit test holds the order to D16: every read row before every
     write row, and within a tier the categories in D16's order. The new ids are `read-databases`,
     `read-changes`, `read-workspace`, `read-policies`, `run-statements`, `export`, `saved-queries`,
     `propose`, `approve`, `data-access`, `instances`, `workload-identities` and `policies`; an id names
     what the row is now, and a first-revision id survives only where it still names the row.
   - No component changes: `MCPCapabilityList` renders whatever rows the table lists, in order, and
     the category is not drawn (D16).
   - Locale, all five files: the thirteen titles under `settings.mcp.ladder.row.*`, the old ids'
     keys removed; `floor.text`; both summaries; `settings.mcp.policy.bound` and
     `settings.mcp.policy.audit`.
   - Tests: the row ids per mode and per group move to the new ids; the order test above;
     `frontend/tests/e2e/workspace/workspace-mcp-policy.spec.ts` reads titles and the audit and
     bound lines from `en-US.json`, so it follows the copy, except test M1's literal for the audit
     line, which moves to the new sentence.

## Keeping the rows true

Nothing enforces the wording, so annotating an RPC `mcp_method_class = READ` or `WRITE` — a new RPC,
or a reclassified one — is also a change to what the Access policy page and the OAuth consent screen
promise. What to do:

1. Add the method to `mcpRequestKindTable` in `backend/api/v1/mcp_request_kind.go`. A test fails until
   it has a row, and an action name if it asks first. Then judge whether that row's title still
   describes the method. `backend/api/v1/testdata/mcp_method_classification.md` is the generated list
   of every method and its class, and CI forces a diff on it for the same change.
2. If none covers it, reword a row or add one. A new row's category comes from D16's two
   questions, and it takes its place in D16's order; a reworded row keeps its category unless the
   questions now answer differently. The copy is `settings.mcp.ladder.row.*` in
   `frontend/src/locales/` — all five files — and the order, tier and category are in
   `frontend/src/components/mcp/mcpCapabilityRows.ts`. Update the table above in the same change,
   and the docs table that publishes the sub-items (D2) in the docs repo.
3. Check the new wording on all five axes in The rows — mode, engine, effect, complement and
   method — against their rules: state the bound and never the behavior, name the feature and never
   the mechanism, and claim only what holds whatever the caller's permissions. A line you are
   changing to fix one axis still has to hold on the other four; every regression this page has
   shipped came from checking only the axis that prompted the edit.
4. For any claim of the form "refused where X", check `HasQueryValidator` and
   `engines.QueryNewACL` as a conjunction rather than either alone, and check each RPC that
   executes statements separately — `SQLService/Query` and `SQLService/Export` gate on different
   conditions, so a sentence true of one is not thereby true of the other.
5. On every reclassification, even one an existing row already covers, check the floor row and the
   docs page's "What no mode allows" list against every row's sub-items in both modes, and cut back
   any line a served method now contradicts.
6. If the method asks the user to confirm, decide what its form warns about, by [When a
   confirmation warns](#when-a-confirmation-warns).
7. Try the method in an AI tool, as [Test MCP changes in an AI tool](../agents/mcp-testing.md) says.

Both surfaces render row titles only, so a caveat a title needs in order to be true, one that holds
only for one mode or one engine, has to live in the bound line (D10) or the title itself, never
only in a row's sub-items; the collapsed summary carries it on the settings page alone, since the
consent page does not render the summary. D10 records the two caveats left without a home: the
data read row's, which only the settings summary carries, and the DML and DDL row's, which neither
surface carries. A note on how a true capability behaves, such as when a confirmation is
asked, is not that kind of caveat; it lives in the docs (D2).

## When a confirmation warns

Peter Zhu decided this on 2026-12-22, for every action MCP asks about, now and later.

A confirmation form always shows the action, what it acts on and every field the request changes. A
warning is one more sentence. The form carries it when all three of these hold:

1. **The form does not already show it.** The action's name, the target and the changed fields leave
   the effect out.
2. **It is true of this request.** The server can tell from the request and what is stored. Advice
   that fits any request is not a warning.
3. **It does at least one of these:**
   - **Opens access.** Someone gains access, an approval or masking stops applying, or a stored
     secret goes to a new address.
   - **Loses something for good.** It cannot be undone, or a restore does not bring it back.
   - **Breaks something in use.** A key, a sign-in, a connection or a plan stops working.
   - **Reaches further.** It affects databases, projects or people that the request does not name.

A warning states the fact, with a name or a number, and gives no advice. In a new form it stands in
the message, not in the list under the choice, which some clients cut.

A change the console blocks is refused, not warned about. A warning in the console is a candidate,
and the form carries it only if it passes the same test.

[What the forms warn about](mcp-wider-read-write.md#what-the-forms-warn-about) lists what
passes it so far. The test decides, not the list.


## Out of scope

- A custom access policy. When it comes, the rows become checkboxes, the cards become preset
  buttons that select a prefix, and a policy matching no prefix shows a Custom chip; the backend
  row table is what the gate would read. The ladder needs no redesign. The one precondition before
  rows become independently selectable is met: `SQLService/Export` runs only statements Bytebase
  can show are reads for an MCP session (`mcp_sql_write.go`). Export needed its own check because
  it skips statement validation on MySQL, and the driver executes non-query statements. The same
  split is why the bound line names no consequence: a cap stays true however each operation
  refuses (the method axis in The rows). A merged row splits again where a custom policy needs its parts as separate
  switches (D15).
- A docs page listing the methods per row, generated from the inventory. The card links to the
  sub-item table (D2), which names capabilities, not methods.
- Making the collapsed list findable by the browser's find-in-page. Base UI unmounts a closed panel,
  so the rows are absent from the DOM until the disclosure is opened, and
  `hiddenUntilFound` would keep them mounted instead. Declined: collapsing by default is D1's
  decision, the summary line states what the mode allows and the trigger is beside it, and the
  attribute's browser support is uneven — the unmount also keeps the rows out of the accessibility
  tree while they are not shown. Revisit if the list stops being a disclosure.
- Per-engine read-only depth and masking coverage. The removed drawer showed both; they belong in
  docs, not on the policy card.
- The ceiling gate itself, the classification, and the consent flow's mechanics.

## Open questions

- The Access policy section is a framed card, which predates the "no cards inside cards" rule.
  This change adds no nesting and removes the nested mode cards, so unframing the section is a
  natural follow-up.
