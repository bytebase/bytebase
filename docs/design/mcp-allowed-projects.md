# MCP allowed projects

Status: implemented in this pull request · 2026-12-18 · [BYT-10805](https://linear.app/bytebase/issue/BYT-10805) · part of the
[MCP enhancement plan](https://github.com/bytebase/bytebase/pull/22430), pull request 2

A workspace admin can let MCP reach only some projects. **MCP may not read or write a project the
admin leaves out, its databases or instances, or their data. Where Bytebase cannot tell which
databases a call reaches, it refuses the call if the instance holds a database of a project the
admin left out.** The SQL Editor, the API and the in-console agent do not change.

This pull request adds the setting, its validation, its enforcement and the settings page.

## Problem

A customer runs workspaces where some projects hold personal data and others are approved for AI
tools. They need MCP to reach only the approved projects. Their acceptance test: a user has SQL
Editor read access to two projects and only one is allowed. The SQL Editor reads both; MCP
discovers and queries only the allowed one, including when both projects have databases on one
instance.

No setting does this today. `MCPSetting` holds one field, the workspace mode. MCP acts with the
user's own permissions, so removing a user's access to a project hides it from MCP and from the SQL
Editor alike. IAM conditions cannot tell an MCP request from any other.

## Principle

The plan's six rules hold here. Three of them decide most of this design:

- **Limits only narrow.** The list never grants what the mode or the user's roles refuse. A
  workspace admin's role does not pass it.
- **What cannot be shown to be allowed is refused.** That covers a method with no rule below, and a
  statement whose databases cannot be placed when its instance holds an excluded project's database.
  A statement is judged by what its analysis reports; "Not covered" lists the reads it misses.
- **An upgrade changes nothing by itself.** A workspace that saves no list works as before, with no
  extra reads.

## The setting

| | All projects | Selected projects |
|---|---|---|
| Default | Yes, for every existing and new workspace | – |
| What MCP may reach | Every project, as today | The listed projects only |
| A project created later | Reachable | Excluded until an admin adds it |
| A listed project that is archived | – | Stays listed, so MCP reaches it as far as an archived project can be reached |
| A listed project that is purged | – | Removed from the list in the purge's transaction, so a new project that reuses its ID starts excluded |
| Every listed project is gone | – | MCP reaches no project. It never falls back to all |
| Saving an empty list | – | Refused. Disabled is the way to block every project |

Databases not assigned to a project, newly discovered ones among them, sit in the workspace's
default project, which MCP reaches only if it is listed. Other project selectors in the console
leave the default project out, since they pick where work belongs. This one offers it, because
without it a limited workspace could not open those databases to MCP, or sync a workspace instance
over MCP (R4). It comes last, in the picker with a line on what it holds, and among the listed
projects.

The admin's control is a switch under the mode on the MCP access policy, on by default. It comes
before its label, "Allow all projects", which stays the same in both states, as the UX guideline asks,
and the line below the label says what the state means for new projects. When off, a row of tags below shows
the listed projects, an archived one marked, each with a button that removes it (Peter Zhu,
2026-12-28). "Add projects" is the first item of that row and opens a searchable list of active
projects, so neither it nor the open list moves while the admin picks. A second line of tags is
partly under the open list. A tag shows the title, and the ID too when two listed projects share a
title. Emptying the list shows why it cannot be saved and keeps Save disabled. A list its projects'
purge left empty does not block a save of the mode alone, and the page then says that no project is
left to reach. The list is read with `GetSetting`, since actuator info leaves it out. Under Disabled
the field is hidden and a save changes the mode alone, which keeps the stored list. The saved
policy shows the same tags without their buttons, two lines at most and then "Show all" (Peter Zhu,
2026-12-28). It shows the scope to every member and the listed projects to those who may read settings.

### API (`v1.MCPSetting`)

```proto
message MCPSetting {
  Capability capability = 1;

  enum ProjectScope {
    PROJECT_SCOPE_UNSPECIFIED = 0;
    ALL_PROJECTS = 1;
    SELECTED_PROJECTS = 2;
  }
  // Read as ALL_PROJECTS or SELECTED_PROJECTS, never UNSPECIFIED.
  ProjectScope project_scope = 2;
  // Format: projects/{project}. Set only under SELECTED_PROJECTS.
  repeated string allowed_projects = 3;
}
```

`UpdateSetting` takes the update mask paths `value.mcp.capability`, `value.mcp.project_scope` and
`value.mcp.allowed_projects`, and merges them onto the setting in force (Read-write with all
projects when none is stored), so saving one does not erase another. The merge and the checks run in
one store transaction that holds the setting row's lock and reads the listed projects on the same
connection, so two saves at once cannot drop a list, and a save cannot restore a project a purge
just removed. A mask that names none of the three is refused, so a save that changes nothing cannot
create a row. After the merge:

- When the mask has the scope or the list, `SELECTED_PROJECTS` needs at least one project, and every
  project it adds must be an active project of this workspace. Duplicates are dropped. A save of the
  mode alone keeps the stored list as it is, archived or emptied by purges.
- `ALL_PROJECTS` clears the list. Sending a list with `ALL_PROJECTS` is refused, so a client cannot
  believe it saved a list that does nothing.
- `PROJECT_SCOPE_UNSPECIFIED` is refused, as `CAPABILITY_UNSPECIFIED` is. The API accepts only
  Disabled, Read-only and Read-write as the mode; the store's `PROJECT_LIMITED` (below) has no API
  value, and the two enums no longer convert by number.

`GetSetting` returns all three fields to whoever may read settings. Actuator info, which every
signed-in member reads, returns `capability` and `project_scope` and leaves `allowed_projects` out,
so a member does not learn the names of projects they cannot see.

An MCP session can neither read nor change this setting. `UpdateSetting` and `GetSetting` serve every
other setting over MCP and refuse this one, and `ListSettings` leaves it out (`mcpRequestKindTable` in
`backend/api/v1/mcp_request_kind.go`, `mcpReadableSettings` in `backend/api/auth/auth.go`), and
actuator info leaves the list out.

### Storage and rolling upgrades

A server that predates the list would ignore it: stored settings are decoded with unknown fields
discarded (`common.ProtojsonUnmarshaler`). During a rolling upgrade, or after a downgrade, that
server would serve every project. What every release since the MCP setting row (3.22.0) refuses is
a stored mode it does not know: 3.22 reads it as unreadable and fails closed, and 3.23.0 to 3.26.0
decode it as unset, which `ClassifyMCPCeiling` refuses. An absent mode is not enough: 3.22 reads it
as Read-write. Releases before 3.22 do not read this row, so a downgrade that far loses the mode
anyway.

So under a list the stored mode is a value no earlier release knows, and the real mode moves inside
the list:

```proto
// store.MCPSetting
message MCPSetting {
  Capability capability = 1;  // PROJECT_LIMITED under a project limit
  // Present exactly when capability is PROJECT_LIMITED.
  ProjectLimit project_limit = 2;

  message ProjectLimit {
    Capability capability = 1;  // the mode: DISABLED, READ_ONLY or READ_WRITE
    // Project resource IDs.
    repeated string projects = 2;
  }
}
```

`PROJECT_LIMITED` is a store value only; the API never shows it. A stored setting whose limit and
`PROJECT_LIMITED` disagree, or whose limit has no mode, is a mode this build does not serve, and
refuses like one. Every reader goes through one accessor for the mode and one for the limit;
nothing reads `capability` directly.

What this gives, by case:

| Case | Result |
|---|---|
| No list saved | Stored as today. Old and new servers agree |
| List saved, every replica new | Enforced |
| List saved, an old replica still serving | That replica refuses MCP, with its message that the setting is not one it supports, until it is replaced |
| Downgrade after a list was saved | MCP is refused until an admin saves the mode again on the old version, which drops the list |
| An admin saves the mode from an old replica's page | The old page writes `capability` alone, so the list is lost and MCP reaches every project. Finish the upgrade before changing MCP settings |

## Where the limit is enforced

Every MCP tool, `call_api` included, reaches data through the internal API chain
(`apiRequest` in `backend/api/mcp/tool_http.go`). No tool reads project data from the store
directly. So the limit lives on that chain, and every tool gets it.

```
audit → MCP gate (mode) → project limit → ACL → handler
```

1. **The MCP gate** reads the setting once per request, live (`GetMCPSettingsUncached`), and puts
   it on the request context. Every later point uses that read.
2. **The project limit** is a new interceptor between the gate and ACL. Under all projects it calls
   the next handler and does nothing else. Under selected projects it resolves the request's
   resources with ACL's own resolver (`populateRawResources` in `backend/api/v1/acl.go`), applies
   the rules below, and filters list responses on the way out. It runs before ACL, so an excluded
   project gets the same answer whatever the caller's roles are.
3. **The statement check** runs inside `Query` and `Export`, where the statement's analysis exists.

A request the resolver cannot resolve, such as a database that does not exist, gets the resolver's
error from the limit and goes no further, the answer ACL gives today
(`resourceResolutionConnectError`).

### Rules

**R1 · Named resources.** Every project a request names, and every project that owns a resource
it names (a database, issue, plan, rollout, sheet, release, saved query, access grant, query
history, workload identity), must be allowed. ACL's resolver finds most of them. A few methods
name a project in a field the resolver does not read, and each has an extractor:

| Method | Field | Project |
|---|---|---|
| `IssueService/SearchIssues` | `parent` | `projects/{p}`; `projects/-` falls to R2 |
| `QueryHistoryService/SearchQueryHistories`, `SQLService/SearchQueryHistories` | `parent` | `projects/{p}` |
| `QueryHistoryService/GetQueryHistory`, `SQLService/GetQueryHistory` | `name` | `projects/{p}/...` |
| `AuditLogService/SearchAuditLogs`, `ExportAuditLogs` | `parent` | `projects/{p}`; a request that names no project is refused |
| `WorkloadIdentityService` and `ServiceAccountService`, for one account | `name` | The project in the account's email; a workspace account names none |

A `project` term in a list's `filter` names that project too, wherever the method takes one
(`InstanceService/ListInstances`, `GroupService/ListGroups` and any other). So does every resource
name anywhere in the request, a string field whose value starts with `projects/`, except the
wildcard `projects/-` and free text whose project part holds a space. Many handlers drop the project such a name carries and read the ID or hash
under the request's own project: a batch's task names, an issue's `plan`, a plan spec's or a
release file's `sheet`, a revision's `sheet`. The handler then reads nothing of the named project,
but the request names it, so it is refused.

The content those references reach is held to the request's project by their handlers: plan spec
targets, sheets and releases (`validateSpecs`), release check targets
(`checkReleaseTargetProject`), access grant targets (`validateAccessGrantTargets`), schema diff
targets, saved query databases, revision sheets and task runs, comment roots.

**R2 · Lists across projects.** A list that returns items from several projects returns only those
in allowed projects. The items' project comes from a field or a name prefix, never a second lookup:

| Method, request shape | Items | Project of an item |
|---|---|---|
| `ProjectService/ListProjects`, `SearchProjects` | `projects` | `name` |
| `DatabaseService/SearchDatabases`; `ListDatabases` under `workspaces/{w}` or `instances/{i}` | `databases` | `project` |
| `IssueService/SearchIssues` and `ListIssues` under `projects/-` | `issues` | `name` prefix |
| `OrgPolicyService/ListPolicies` under `projects/-` | `policies` | `name` prefix; workspace and environment policies stay |
| `PlanService/ListPlans`, `AccessGrantService/ListAccessGrants`, `SearchMyAccessGrants` under `projects/-` | their items | `name` prefix |

Pages can come back shorter than `page_size`, as AIP-158 allows, and the page token still leads
on. The last three return nothing under `projects/-` today; they are filtered so that a handler
change cannot open them.

**R3 · Workspace configuration.** Objects outside every project stay under the mode and the user's
permissions: settings MCP may read, roles, groups, the workspace and its IAM policy, review
configs, workspace and environment policies, workspace service accounts and workload identities, users, sign-in providers, workspace instances and
their roles, CEL parsing, actuator info, the signed-in user. Configuration can mention a project or
a database by name: an approval or masking rule condition, an IAM condition, the projects a review
config is attached to, an instance's sync list or a data source's default database, a MariaDB
grant in an instance role. The limit does not hide such a mention. It hides resources, not the
names configuration uses for them. (Decision D2.)

**R4 · Instances.** An instance belongs to no project unless it is a project's own instance, which
R1 covers. An instance is **shared** when Bytebase has recorded, on it, a database of a project
that is not allowed; deleted databases count, since the database may still exist on the server. A
call that acts on every database of an instance, or returns every database name on it, is refused
on a shared instance: `InstanceService/SyncInstance` and `BatchSyncInstances`. On an instance no
project owns, they are refused too when the default project is not allowed, since a sync files the
databases it discovers there. Listing its
databases (`ListDatabases` under `instances/{i}`) is filtered by R2 instead. `CreateInstance` is
refused under selected projects, since a new instance, or one created in an allowed project, can
point at a server that holds excluded databases.

The same reasons cover the other calls that reach a whole instance or open a connection:

| Call | Under selected projects |
|---|---|
| `UpdateInstance`, `BatchUpdateInstances`, `UndeleteInstance`, `RemoveDataSource`, `ListInstanceDatabase` for a stored instance | Refused on a shared instance, as a sync is |
| `DeleteInstance` | The same, and a purge is also refused when it deletes the history or tasks of a project that is not allowed |
| `DeleteProject`, `BatchDeleteProjects` with `purge` | Refused when the purge changes a project that is not allowed, the default project it moves databases to included |
| `AddDataSource`, `UpdateDataSource`, `ImportInstances`, `DiscoverNeonBranches`, `PrepareSampleProjectInstance`, `ListInstanceDatabase` for a connection in the request | Always refused, as `CreateInstance` is |
| `RolloutService/GetTaskRunSession` | Refused on a shared instance, since activity is read for the whole server |
| `UpdateSetting` that removes an environment | Refused while a database or an instance this rule covers is in it |

**R5 · Statements.** In `Query` and `Export`, the request database is covered by R1. The statement
may read and write other databases on the same instance, and the existing check holds those to the
request project's IAM policy, not to the project that owns them (`accessCheckWithGrantedTargets` in
`backend/api/v1/sql_service.go`). So under selected projects:

- A table the analysis places in a tracked database must be in an allowed project. This holds for
  the tables behind a view (`TablesBehindViews`), on the engines whose analysis reports all of them
  (MySQL, MariaDB, OceanBase, TiDB, BigQuery, Spanner, Cassandra), and for the database a `USE`
  switched to. An object is judged by the same rules whether the statement names it or a view
  reads it.
- A read through an Oracle database link or a SQL Server linked server is refused on any instance,
  since it reaches another server.
- On an instance that is not shared, nothing more is checked. Every database Bytebase records on it
  is allowed, and a database it does not track belongs to no project.
- On a shared instance, a statement whose databases Bytebase cannot place is refused. That is:
  - an engine with no span analysis (ClickHouse, Databricks, DynamoDB, Hive, Redis);
  - a read or plain `EXPLAIN` whose analysis reports no table. The analysis drops relations it
    cannot resolve (a schema-qualified `public.pg_stat_statements`, an unqualified
    `pg_stat_io`, every Redshift `EXPLAIN`), and such a span cannot be told from `SELECT 1`, so
    both are refused;
  - a plain `EXPLAIN` on Oracle, whose analysis reports a view's tables only for a `SELECT`;
  - a catalog read (`SelectInfoSchema`), except on PostgreSQL and SQL Server (D4), since MySQL's
    `information_schema` and every other engine's catalog describe the other databases;
  - on PostgreSQL and SQL Server, a catalog read that reads a server-wide object, an object outside
    the catalog schemas, or none (a `SHOW`, a `DBCC` report). The catalog schemas are `pg_catalog`
    and `information_schema` on PostgreSQL, and `sys` and `INFORMATION_SCHEMA` on SQL Server; the
    analysis also counts extension schemas (`cron`, `citus`) and SQL Server's role schemas
    (`db_owner`) as system, and those hold tables and views like any other. PostgreSQL's
    `information_schema` role views (`enabled_roles`, `applicable_roles`,
    `administrable_role_authorizations`) list every role, like `pg_roles`. Each other catalog
    object it reads is placed in its database like a table. An object in a catalog schema is judged
    so whatever the span's type, so an `EXPLAIN ANALYZE` of a catalog read is judged as the read.
    Server-wide are, on PostgreSQL, the shared catalogs and the views over them
    (`pg_database`, `pg_roles`, `pg_tablespace`), and the views of the whole server's activity,
    locks, replication and statistics (`pg_stat_activity`, `pg_locks`, any `pg_stat_*` view but the
    per-table, per-index and per-function ones). A PostgreSQL extension installs such views in any
    schema (`public.pg_stat_statements`), so a `pg_stat_*` name or `pg_buffercache` is server-wide
    in any schema and on any span. On SQL Server, any object of a system database
    (`master`, `msdb`, `model`, `tempdb`), and in any database `sys.databases`, `sys.master_files`,
    the dynamic management views (`sys.dm_*`), `sys.server_*` and the compatibility views
    (`sys.sys*`);
  - a table in a database Bytebase does not track, matched as `findDatabaseAsTyped` matches it, or
    one the analysis names no database for;
  - a statement that writes (DML or DDL), and a plain `EXPLAIN` on MySQL, MariaDB and OceanBase,
    since the analysis does not report what those read through a view, and on TiDB, whose analysis
    leaves the system tables out of a plan;
  - on every other engine, a read of a view or materialized view, since its analysis does not report
    everything a view reads, and a view can read a server-wide catalog or, on some engines, another
    database. SQL Server and Oracle are among these. Their analysis reports the user tables behind a
    view and silently leaves out the rest: on SQL Server, objects of a system database (`msdb`) or a
    role schema (`payroll.db_owner.t`), and on Oracle, every schema it counts as system, `HR` and
    `SCOTT` among them, and all that a materialized view reads. The view is found in the database's
    synced schema, and a database never synced is refused the same way;
  - a span that reports its reads only as a document (MongoDB, Elasticsearch, Cosmos DB);
  - a span with a not-found, lookup or unresolved-columns error. MySQL, MariaDB, OceanBase, TiDB and
    SQL Server report what a statement accesses apart from its span; there it is a statement that
    reads an object whose own reads are unknown: one not in the synced schema, a view whose
    definition cannot be read, or a table function.

The request's own database is the one the handler already read. The shared test is read only when a
statement holds one of those or, on an engine where a view is refused, may read a view; the schema
is then read only on a shared instance. So a query of allowed tables in the request's database reads
no more metadata on the engines that report a view's tables, and one or two small rows elsewhere.

**R6 · Anything else is refused.** Every method MCP serves (READ or WRITE) has one entry in a table
in the code: project-scoped (R1), filtered (R2), configuration (R3) or instance-wide (R4). A test
holds that table to the proto's annotations. R1 applies to every project a request resolves to; the
entry decides only whether resolving to the workspace is allowed, as it is for `BatchGetDatabases`
under `instances/{i}`. A workspace resolution the entry does not allow is refused.

**R7 · Changes.** A change runs with the instance's admin data source, and nothing analyzes which
databases its statement reads, so on MySQL `INSERT INTO allowed.t SELECT * FROM excluded.t`,
proposed into an allowed project, would be checked as a change to `allowed` only. Review does not
stop it: a rollout can run without an issue, after the user confirms it, and an issue no approval rule matches is approved without
a reviewer. So under selected projects, MCP may not make a call that can lead to a change running
when any target is on a shared instance or is now owned by a project that is not allowed. Those
calls are the ones that write a plan or start its checks (create or update a plan, including one
`allow_missing` creates; run plan checks; check a release) and the ones that can move an issue
toward a rollout (create or update an issue, approve it, run its review, resolve a review thread,
reopen it, check again whether it needs approval, create a rollout, run tasks), and restoring an
archived project, whose waiting task runs start again. Reopening an issue puts it back before the approval runner,
which can approve and roll it out with no reviewer. An issue call is judged by every target of the plan the handler uses:
the stored issue's plan, or, for an issue the call creates (`allow_missing` on an update), the sent plan's ID in the issue's own
project, since the handler ignores the project the plan name carries. Reopening a thread releases
nothing and is not judged. Creating a rollout is judged again in the handler on the tasks it is
about to create, since it expands the plan's database groups anew. Running tasks is judged by the targets the named tasks hold in the
parent's plan, read in one query, since a task keeps the target it was created with; a named task
the plan does not hold is refused. A target is judged by its project now, since a plan's database
may have moved since it was planned. A target the check cannot read (a name in no known form, a database
group that is gone) is refused. A database of a project that is not allowed makes its own instance one that holds such a
database, so every target is judged by its instance, in one query however many targets a plan
has; a database group is expanded as the handler expands it.

A rollout the approval runner creates later, with no MCP session, expands the plan's groups again
then. A database a group gained, or a database of an excluded project created on a target's
instance, between the MCP call and that rollout is not judged.

### Invariants

1. Under all projects the interceptor and the statement check do nothing, and read nothing.
2. A refusal does not name the project. It says the request reaches a project this workspace keeps
   out of MCP, and where an admin changes that. A connection can be held to fewer projects at sign-in,
   by the same rules and with its own wording ([mcp-consent-layout.md](mcp-consent-layout.md), D21).
3. The answer for an excluded project does not depend on the caller's roles: the limit runs before
   ACL's permission check.
4. One read of the setting per request; the interceptor and the statement check use it.
5. A list never widens. A missing project matches nothing, a purge removes its ID, and a list left
   with no project reaches none.
6. A stored setting with a list has `PROJECT_LIMITED` as its top-level mode.

## The answer an agent gets

An excluded resource is **refused, not hidden**: `PermissionDenied`, with the method, "because it
reaches a project this workspace keeps out of MCP", and "A workspace admin chooses the projects MCP
may reach under Integration > MCP > Access policy". Discovery hides excluded projects by R2, so an
agent finds them only by naming one in `call_api`. (Decision D1.)

When the project named is allowed, the reason is the instance, and the answer says that: a refusal
by R4 or R7 says the instance also holds databases of a project kept out of MCP, and one of
`CreateInstance` says a new instance can.

**The user is never asked to confirm a write the limit refuses.** A tool that shows a confirmation
form checks the limit first, with the check the interceptor runs, on the request the confirmation
would send. `SQLService.Query` runs R5 before it answers that a write needs a confirmation. The
interceptor and the run check again, since the limit can change while the form is open.

A list R2 filters says that it is filtered. Without that, an agent reports the projects it sees as
all there are ("3 active projects in this workspace"). Under selected projects, `call_api` adds a
note to the result: the workspace limits MCP to selected projects, the list may be incomplete, and
an admin can change the limit. The note is there whether or not an item was left out, so it reads
the same on every page, and it gives no count and no name. A list held to one project by its parent
is complete and carries no note.

A statement the limit refuses is refused before it runs, and the answer says so: its result carries a
permission-denied detail, or, where a run has no result per statement (SQL Server, and a statement
that does not split), the call itself is refused with `PermissionDenied`. So `query_database` does
not warn that it may have run. A statement refused because Bytebase cannot place it says that
Bytebase cannot tell which databases it reaches on an instance shared with a project kept out of
MCP, and that `get_schema` reads a schema. When a read cannot be placed only because Bytebase's copy
of the request's database is missing or out of date, a sync is what lets the read through, so the
answer says that instead: the first sync has not finished, or failed, as the SQL Editor says it; or
the table or column is not in the synced schema. PostgreSQL's analysis drops a table it does not
find, so there the read looks like one that names no table, and the usual answer adds that a new
table needs a sync.

The other MCP tools act through refused calls, but two decide something from a filtered list, so
what the filter dropped has to reach them. The interceptor puts the names it dropped on the internal
response, for the tools and never for the agent:

- **Finding a database by name** (`query_database`, `get_schema`, `propose_database_change` and every
  other tool that takes a database name). A name can match an excluded database and an allowed one:
  `customer_db` in production and in staging, or `customer_db` and `customer_db_archive`. Choosing
  from the filtered list would settle on the allowed one, and take its writes. So the tool matches
  the name against both. When the best match is excluded, it is refused as an excluded resource is
  (D1). When both match equally well, the tool asks which one, lists the allowed ones, and says that
  another is in a project kept out of MCP. What the agent is told when the user does not choose is in
  [mcp-form-outcomes.md](mcp-form-outcomes.md).
- **The approval rules form**, which names the user's open issues that a rule change rechecks. It
  says "and more" when some are in excluded projects.

## Audit log

- A refusal by the limit is a policy denial (`common.SetPermissionDenied`), recorded as the gate's
  refusals are: written to the stdout audit log when that is enabled, and not stored, since it comes
  before the handler (`stored := handlerReached && needAudit(ctx)` in `audit.go`). The row has the
  method, the request as the method's redaction allows, the MCP delegation (client, scope, session correlation ID) and the
  refusal. It is filed under the workspace, since the refusal comes before ACL publishes the
  request's resources. The request names what the agent asked for; the refusal adds nothing.
- A refused statement is recorded on the `Query` or `Export` row, which is audited, with the
  statement.
- A filtered list records the filtered response, where its method records responses. No row says
  that items were left out.
- Saving the setting is an `UpdateSetting` row with the old and new values, as today. The old value
  is the locked row the save merged onto, as for the AI setting, so a concurrent save is not
  attributed to it.

## Decisions

**D1 · Refused, not hidden.** An agent that names a database in an excluded project through
`call_api` gets "refused", so it can tell the user why. Hiding it as not found would also hide that
the database exists, but the user can see it in the SQL Editor anyway, and a not-found answer sends
people looking for a typo.

**D2 · Configuration is not redacted.** Workspace and instance configuration is not a project's
resource, so the rule does not reach it, even where it names one. Hiding every mention would mean
parsing CEL conditions and grants, and would refuse instance and workspace reads that agents use for
ordinary work. Alternative: refuse `GetInstance` and `ListInstanceRoles` on a shared instance, and
strip project conditions from settings and policies.

**D3 · Changes are refused by target (R7).** Alternative: run R5 on each statement against each
target when a plan is created or checked, an issue approved or a task run. That needs the analysis
at plan time and still misses a write's reads through views, so on a shared instance it would refuse
the same changes.

**D4 · Catalog reads on a shared instance are placed on PostgreSQL and SQL Server, and refused
elsewhere.** Agents often explore through the catalog. A PostgreSQL or SQL Server connection reads
its own database's catalog, so such a read is placed object by object, and only the server-wide
objects are refused (R5). MySQL's `information_schema` lists every database's tables, as do the
other engines' catalogs, so there a catalog read on a shared instance is refused, and `get_schema`
is the way to read a schema. Redshift, a fork of PostgreSQL, is refused too: its `svv_all_tables`
and `svv_redshift_tables` list every database's tables. Alternatives: refuse catalog reads on every
engine, which blocks the common way an agent explores PostgreSQL and SQL Server; or filter a
catalog read's rows, which needs a rewrite per engine.

## Not covered

- **Reads the analysis does not report.** It does not look inside a function or procedure, or
  behind a foreign or federated table, or follow a server named inside a function argument
  (`dblink`, `OPENROWSET`), or report what a built-in function returns (`DB_NAME`,
  `pg_database_size`), and Oracle's analysis leaves out a table it has no synced metadata for
  and the link reads of a write. PostgreSQL's analysis also drops a relation it cannot resolve
  without an error, so a server-wide view joined with a table
  (`SELECT … FROM t, public.pg_stat_statements`) reports only the table.
  A read of an excluded database through one of these on a shared instance is not seen by R5. The
  existing per-database check has the same gap. The fix belongs in omni: report each as an error,
  which R5 already refuses. Reporting a view's system objects on SQL Server and Oracle, and a
  materialized view's tables on Oracle, would let views be placed there instead of refused.
- **The Terraform provider and the docs.**
- **A user's own project list** is on the connection's grant, not in this setting; see D18 to D21 of
  [mcp-consent-layout.md](mcp-consent-layout.md).
- **Customized** mode, which extends the same setting and gate later, and keeps the mode inside the stored
  limit.

## Scope

One pull request, with this doc: the setting, its storage and validation, the accessors every
reader of the mode uses, purge pruning, the interceptor (R1 to R4, R6), the statement check (R5),
the change check (R7), the tool message, the settings page, and the tests below. Files:
`proto/v1/v1/setting_service.proto`, `proto/store/store/setting.proto`, `backend/store/setting.go`
and `project.go`, `backend/api/auth/mcp_ceiling.go`, `backend/api/v1/setting_service.go`, its
converter, `actuator_service.go`, `mcp_sql_clamp.go`, `sql_service.go`, new `mcp_project_limit.go`
(R1 to R4, R6), `mcp_project_limit_statement.go` (R5) and `mcp_project_limit_change.go` (R7),
`backend/store/setting_mcp.go`, `backend/server/grpc_routes.go`, `backend/api/mcp/tool_resolve.go` and
`tool_call.go`,
`frontend/src/routes/workspace/mcp/MCPAccessPolicySection.tsx` with a new project field beside it,
`frontend/src/stores/app/project.ts` (its batch lookup never fetched a name it had not cached, so
the page could not show titles), the locales, and generated code.

## Test plan

Tests sit in the package that owns the logic, against PostgreSQL.

| Layer | What | Where |
|---|---|---|
| Store | The mode accessor across every stored shape (no row, mode only, a limit, `PROJECT_LIMITED` without a limit, a limit under a real mode, a limit without its mode); a limited setting's JSON has `capability: PROJECT_LIMITED`; purge removes the project from the list in the same transaction and leaves other workspaces' lists alone; the shared-instance query, asked of several instances at once, with colliding database names on two instances and two workspaces; two concurrent saves of different fields both land, and a purge and a save in either order keep the purged project out, each with one waiting on the other's lock | `backend/store` |
| Settings API | Round trip of each scope; every validation rule; merge keeps the other fields; the audit before-image is the locked row; actuator info has the scope and no list; an MCP session cannot read or write the setting | `backend/api/v1` |
| Interceptor | R1 to R4 per entry, with a request in and out of the list; reopening an issue judged by its plan; a name nested in the request (a sheet, an issue plan, a task) whose project is not allowed; R6 refuses a workspace resolution of a project-scoped method; `CreateInstance` refused; under all projects nothing is read; a filtered list carries the note and a list of one project does not; the method table matches the proto's READ and WRITE annotations | `backend/api/v1` |
| Statement check | R5 as a function of the analysis: each refusal reason, the shared test read only when needed, a read of allowed tables on MySQL reading no metadata, an unshared instance passing untracked names; a catalog read per engine: placed on PostgreSQL and SQL Server, each server-wide family and an empty read refused, another database's catalog placed, an extension or role schema refused, a view refused on PostgreSQL, SQL Server and Oracle and placed on MySQL, a materialized view refused on PostgreSQL and Oracle, a catalog object behind a BigQuery or Spanner view refused, a table with no database refused, `information_schema` role views and `pg_toast` refused, an `EXPLAIN ANALYZE` of a server-wide object refused, `public.pg_stat_statements` refused, a read that reports no table refused on a shared instance and placed on one that is not, a Redshift and an Oracle plain `EXPLAIN` refused, a user table named like a shared catalog (`reporting.pg_roles`) placed, a MySQL-family and a TiDB plain `EXPLAIN` refused, a database name in another case placed on a case-insensitive instance, MySQL and Redshift refused | `backend/api/v1` |
| Change check | R7 per method (plan create, update and `allow_missing` create, plan and release checks, issue create, update, approval and review run, resolving a review thread, rollout creation, task run by the tasks' own targets, whose refusal is marked for the audit log): a target on a shared instance refused, a target moved to an excluded project refused, a gone database group refused, an allowed target on an unshared instance passes in both database name forms | `backend/api/v1` |
| End to end | The customer's acceptance test on one MySQL instance with databases in two projects: the SQL Editor reads both; MCP lists and queries only the allowed one, and the list says it may be incomplete; `SELECT * FROM excluded.t` from the allowed database is refused; `call_api` on the excluded database is refused; a catalog read is refused; a name that an excluded database matches too is not acted on, whether it is the same name or part of one; tightening the list bites an open session's next call; under all projects no list carries the note; a write on the shared instance is refused with no confirmation form; a refused statement carries the permission-denied detail, or on SQL Server and Redis answers `PermissionDenied` (`backend/api/v1`), so `query_database` gives no caution about what ran | `backend/tests` |
| Confirmation tools | Every tool that asks the user to confirm refuses, asks nothing and writes nothing when the limit refuses its request (`backend/api/mcp`); the check the tools use refuses with each reason, lets an allowed request through, and does nothing under all projects (`backend/api/v1`) | both |
| Settings page | The switch on by default; turning it off shows the list and an empty list keeps Save disabled with the reason; adding from the searchable list and removing a row; the default project last in both, with its description, and found by a search for it; a save sends only the changed paths (the mode alone, the scope with the list, or the scope alone for all projects); an archived listed project is marked and none is offered; a list left empty by a purge says so and lets a mode change save; Disabled hides the field; the view shows the scope, and the list to those who may read settings | `frontend` |
