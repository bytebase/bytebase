# MCP Customized mode

Status: design, not built · 2026-12-23 · [BYT-10829](https://linear.app/bytebase/issue/BYT-10829) · part of the
[MCP enhancement plan](https://github.com/bytebase/bytebase/pull/22430), pull request 9 · builds on
[wider Read-write](https://github.com/bytebase/bytebase/pull/22534)

Customized is a fourth mode of the workspace's MCP access policy, beside Disabled, Read-only and
Read-write. **The admin picks which capabilities MCP may use. MCP refuses everything that is not
picked, and nothing picked goes beyond what Read-write allows.**

## Problem

Wider Read-write serves almost every action a workspace offers, including managing users, roles and
sign-in. A workspace on Read-write gets all of it, and the only way to refuse a part is Read-only,
which refuses every write. So an admin cannot let agents propose database changes without also
letting them run DDL directly and change who is an admin. Nor can an admin let agents read schemas
without letting them read data.

## Principle

- **A capability is a row.** The policy page, the consent page and the server use one list of rows.
  What the admin turns on is what the server checks.
- **Every mode is a set of rows.** Read-only is the read rows, Read-write is every row, Disabled is
  none, and Customized is the rows the admin picked. The same set of rows allows the same requests
  whichever mode it comes from.
- **Limits only narrow.** A call needs the workspace's rows, the connection's permission, the allowed
  projects and the user's own Bytebase permissions. No one of them grants what another refuses.
- **What the admin did not pick is off.** That includes a row that did not exist when they picked
  (Peter Zhu).

## The rows

The rows are those of wider Read-write, under the three categories the pages already show. Two of
them split, which makes 24 rows from 22 (Peter Zhu).

| Row today | Becomes | Why they are separate |
|---|---|---|
| Read database schemas and data | **Read database schemas** | An agent that writes migrations or reviews SQL needs the tables and columns, and no customer data |
| | **Run read-only queries** | This one returns data. The user's own query history and the saved queries shared with them go with it, since both hold queries on that data |
| Propose and roll out database changes | **Propose database changes** | Filing a change alters no database |
| | **Roll out database changes** | This one does. It creates a rollout, and runs, skips and cancels its tasks |

"Approve or reject issues" stays one row, with its two confirmations (Peter Zhu). So do the other
nineteen: each already holds actions that an admin who allows one would allow with the rest.
Listing an instance's database roles moves from the first split row to the workspace basics below,
because reading an instance already returns them.

Two rows change in every mode:

| In wider Read-write | Here | Why |
|---|---|---|
| Read projects, instances, databases and the workspace's plan | **Read workspace basics: projects, instances and databases** | "Plan" also means a plan of database changes. The Bytebase subscription stays in the row, as one of the basics |
| Read the audit log and other users' queries | **Read the audit log** | Other people's queries leave it, as the next table says |

**MCP shows only the queries the console lists for the same person** (Peter Zhu). This replaces
decision 25 of wider Read-write, and narrows decision 34.

| Query | In the console | Over MCP |
|---|---|---|
| The person's own query history | Yes | Yes, with "Run read-only queries" |
| Another person's query history | No page shows it | Never. Neither service's `ListQueryHistories` is served |
| A saved query of their own, or shared with them | Yes, under My and Shared | Yes, with "Run read-only queries" |
| Another person's unshared saved query | Not listed. A workspace admin, a DBA or a project owner can open one from its exact link | Never. It is not found, whether to read, change, delete or share it, and `ListSavedQueries` is not served |

The audit log still contains the SQL of the queries it records, as its console page does. "Never
allowed over MCP" gains "read another user's query history or unshared saved queries".

### Rows that work with another row

Some rows do little alone: approving an issue takes reading it. **The admin decides, and the page
only advises** (Peter Zhu). Custom roles work the same way: the form names the missing basic
permissions and still saves. No switch moves another, and the API accepts any list that has the
workspace basics.

| Row | Works with |
|---|---|
| Run read-only queries | Read database schemas |
| Run DML and DDL statements; Export query results; Manage saved queries | Run read-only queries |
| Propose database changes; Roll out database changes; Approve or reject issues | Read plans, rollouts, issues and access grants |
| Manage data access | Read plans, rollouts, issues and access grants; Read users, accounts, roles, policies and settings |
| Manage service accounts and workload identities; workspace settings; connected services; users, groups and role assignments; custom roles; sign-in; both rows of policies | Read users, accounts, roles, policies and settings |

- **When a row is on and one it works with is off, a line under it says so:** "Needs Run
  read-only queries, which is off." A call that uses both is refused, and the refusal names the row
  that is off (R1, R6).
- **Schemas are the one case where off is not a wall.** A query can read table and column names from
  the database's own catalog. So with queries on and schemas off, the line says "A query can still
  read table and column names."
- **A Bytebase tool does not fail over an extra.** The approval rule tool notes the person's open
  issues, and leaves that note out when "Read plans, rollouts, issues and access grants" is off.
- **Workspace basics are the exception, and always on.** An agent finds everything else through them.
  A policy that allows nothing is Disabled.

## Rules

- **R1. A call passes only if every row it uses is allowed.** A request can use several: an approval
  rule list that changes both kinds of rule uses both policy rows.
- **R2. A call uses the row of what it does, and the row of what it returns.** Comparing two schemas
  is part of proposing a change, and it returns schema, so it uses "Read database schemas" too. A
  changelog read with its full schema does as well. Any statement can return data, so every query and
  export uses "Run read-only queries", and one that writes uses "Run DML and DDL statements" too.
  Plans, issues and query history contain SQL that names tables and columns, and policies such as
  column classification name them too. That is not reading a schema.
- **R3. Without "Run DML and DDL statements", every statement is held to reads,** exactly as under
  Read-only, and in a read-only database session where the engine has one.
- **R4. The row comes before the question.** Nobody is asked to confirm an action whose row is off,
  and a form leaves out a choice whose row is off, such as filing a statement as an issue.
- **R5. A Read only connection gets the allowed read rows. A Read and write connection gets every
  allowed row,** and follows the policy when it changes.
- **R6. A refusal names the row that is off and where an admin changes it.** When the connection's
  own Read only permission is the cause, it says that instead, as today.

## Enforcement

Wider Read-write has one server table that maps a request to the rows it uses and the actions it
asks about (`mcpRequestKindTable`). Customized reads that table, so there is no second list to keep
in step.

One function turns the policy and the connection's permission into the set of allowed rows, for every
mode. These points use it:

| Point | What it checks |
|---|---|
| The per-request gate | Every row the request itself settles. Where stored data decides between rows, it refuses if none of them is allowed |
| The place that asks for a confirmation | The row of each action it is about to ask for, or that a tool's own form already asked for. Every action belongs to exactly one row, so this covers the requests the gate could not settle, such as changing approval rules or a project's members |
| The check a tool makes before it asks | The row of each action its form covers, which the tool passes to the check, so R4 holds for tools with a form of their own |
| The SQL statement check | R3 |
| Server info | Returns the allowed rows in every mode, which is what the consent page shows. Over MCP they are narrowed for a Read only connection, so an agent can see what it may do. A list kept while another mode is on is only in the setting |

The method classes stay as the outer limit: Customized serves READ and WRITE methods and never an
excluded or forbidden one, whatever is stored. The list of tools a session sees does not change with
the policy, as today.

## Storage

```proto
// store.MCPSetting and v1.MCPSetting
enum Capability {
  // ...
  CUSTOMIZED = 6;  // The next free value in store. v1 uses the same number.
}

message Customized {
  enum Row {
    ROW_UNSPECIFIED = 0;
    READ_WORKSPACE = 1;
    READ_SCHEMAS = 2;
    // ... one value for each row
  }
  repeated Row allowed_rows = 1;
}

Customized customized = 3;  // store; 4 in v1
```

- **No migration.** Stored policies keep their mode and mean what they meant.
- **The list sits beside the mode, not inside it,** so it can outlive a change of mode, and the
  project limit works the same in all four.
- **The list is what is allowed, never what is refused,** so a row nobody chose is off.
- **An older server refuses MCP while the mode is Customized.** It does not know the value, and it
  already refuses a mode it does not know, with or without a project limit. This holds during a
  rolling upgrade and after a rollback, until an admin picks another mode. If it purges an allowed
  project meanwhile, it drops the mode and the list, and MCP stays refused until an admin saves the
  policy again.
- **A row value the server does not know is ignored,** which only narrows. Customized with no list is
  refused like any policy the server cannot read.
- **Saving.** Customized is saved with its list, or with none when a list is already stored. A list is
  refused under another mode, or without the workspace basics. The change goes to the audit log with
  its before and after, as every change to this policy does.

[Skipping confirmations](https://github.com/bytebase/bytebase/pull/22496) adds a field to the same
messages. Customized is built first (Peter Zhu, 2026-12-23), so that pull request takes the numbers
after these.

## When a later release changes the rows

| The release | A Customized policy |
|---|---|
| Adds a row | Leaves it off |
| Adds an action to an existing row | Gains it. An action joins a row only when an admin who allows the row would allow the action too, and otherwise gets a row of its own. That rule belongs to wider Read-write, and Customized relies on it |
| Splits a row | Keeps what it allowed. The release migrates stored lists to hold both rows. An action leaves its row only this way, into a new row, because adding an existing row to a list would allow that row's other actions |

**The release note names a new row.** The page does not mark it (Peter Zhu).

Customized with every row on therefore differs from Read-write in one way: Read-write takes new
rows as they come.

## The policy page

**Customized is the fourth card,** with the line "Choose each capability". Choosing it opens the rows
in the three categories, each marked read or write, with its switch in one column at the right (Peter
Zhu). This is the layout pattern for a settings list in the
[UX contract](../agents/frontend-ux.md#switch-patterns), which the SQL review rules use too. The other
modes show the same rows as a list.

- **A switch, because each row is a state that lasts.** The capability is allowed or refused until
  someone changes it, and both answers mean something. A checkbox is for picking items for one action.
- **Each level of the page looks different from the next.** The page title, then "Access policy", then
  "Capabilities" and "Projects" as equals, then a category, then a capability. The other modes
  already have a heading over this list, so all four read the same way.
- **A category is a shaded band in one list,** heavier than the capability names and never smaller.
  "Never allowed over MCP" is the last band, and its text has no switch.
- **A read or write mark always looks the same.** It says what the capability is, and the switch says
  whether it is on. A row that is off is not an error, so no list, on this page or the consent page,
  marks it in red.
- **"Allow all projects" is a row of the same kind,** so every switch on the page is in one column.
- **Save policy stays in view** while the list is longer than the window.
- **The first time, the switches start from the mode the workspace is on,** so nothing changes until the
  admin changes one. From Disabled, or from a policy the server cannot read, they start from
  Read-only's rows.
- **Switching away keeps the list** (Peter Zhu). Coming back shows it again, as Disabled keeps the
  allowed projects. An admin who turns MCP off for an hour does not have to rebuild the policy.
- **A switch changes its own row only.** A line under a row that is on names a row it works with that
  is off.
- **"Read workspace basics: projects, instances and databases" is on and locked.** Hovering over its
  switch, or reaching it with the keyboard, shows why: an AI tool needs it to find anything.
- **"Propose database changes" has an info icon that says what the row does not stop:** Bytebase
  itself can still roll out an approved change, in an environment set to roll out on its own. The row
  limits what an agent may call, not the project's rollout policy.
- **What no mode allows** stays as text under the rows, as today.
- **Saving applies to every session's next request,** as for the other modes.

Someone who may see the policy but not edit it sees the mode and the rows it allows.

## The consent page

The page keeps its shape and shows the result only. It does not say what the admin turned off, or
that the mode is Customized. "Permission", "Projects" and "Capabilities" are equal headings, so the
categories under Capabilities are one level below it.

| The policy allows | Permission | Capabilities |
|---|---|---|
| Any write row | Read only or Read and write, with Read and write selected, as in a Read-write workspace | "9 of 24", and "5 of 24" when Read only is selected |
| Read rows only, some or all | "Permission: Read only", with no choice. The connection stores Read only | "3 of 24" |

- **A tool that asked for read-only** gets "Permission: Read only" with no choice, as today.
- **A page sentence names only what is allowed.** The caution above the buttons shows when Read and
  write is selected. It mentions users, roles and sign-in only when one of those rows is allowed, and
  write queries and rollouts only when theirs are.
- **Projects do not change.** The person picks among the projects the policy allows. The rows and the
  projects are separate limits, and a call must pass both.

## Skipping confirmations

- **The admin's list of skippable actions offers only actions whose row is allowed.** A choice made
  earlier for a row that is now off stays stored and has no effect, as under Read-only. It counts
  again when the row does.
- **The consent page and the Connect section list a skip only when its row is allowed,** for the
  connection being approved.
- **A skip never replaces a row.** The row is checked first (R4), so an address that asks to skip an
  action whose row is off gets the refusal, not the action.

## Out of scope

- Telling an open session that its access changed
  ([BYT-10840](https://linear.app/bytebase/issue/BYT-10840)). A session learns from its next refusal,
  or from server info.
- Picking single capabilities for one connection. A connection picks a permission and projects.
- More preset modes. There are four modes (Peter Zhu).
- Different rows for different projects or people. A user's own roles already do that.
- The Terraform provider and the docs site. Each needs a change of its own.

## What it touches

One pull request holds the backend and the pages together (Peter Zhu). It is built after wider
Read-write is on `main`.

- **Proto:** the setting messages in `proto/store/store/setting.proto` and
  `proto/v1/v1/setting_service.proto`.
- **Store:** `backend/store/setting_mcp.go`, reading and writing the mode and its list.
- **Gate:** the request table and its two split rows, the allowed-rows function, the confirmation
  point, `backend/api/auth/mcp_ceiling.go`, `backend/api/v1/mcp_gate.go`, `mcp_sql_clamp.go`, and
  `backend/api/mcp/tool_confirm.go`.
- **API:** saving the policy in `backend/api/v1/setting_service_mcp.go`, and server info in
  `actuator_service.go`.
- **Queries of other people, if wider Read-write has not made this change first:** the three list
  methods, `ListQueryHistories` in `QueryHistoryService` and in `SQLService` and `ListSavedQueries`,
  go back to excluded in their protos and leave the request table. The saved query handlers answer an
  MCP call from the person's own and shared queries only.
- **Pages:** the shared row list and mode helpers in `frontend/src/components/mcp`, the policy page in
  `frontend/src/routes/workspace/mcp`, the consent page in `frontend/src/routes/auth`, and the locale
  files.
- **[mcp-capability-ladder.md](mcp-capability-ladder.md):** its row table takes the two splits. Its
  "Out of scope" entry on a custom policy, which describes presets and a Custom chip, is replaced by
  a link to this file. Its steps for keeping the rows true gain three: the rows a new row works with,
  no change to a released row's value, and a migration for a split.

## Test plan

| Layer | What it proves |
|---|---|
| Pure functions, `backend/api/v1` and `backend/api/auth` | Every served request uses at least one row. A method that writes uses a write row. Every action belongs to one row. The rows of the server, the proto and the frontend are the same. For each mode and permission, the allowed rows are the ones above |
| Gate, `backend/api/v1` | For each row: with every other row on and this one off, its requests are refused, through `call_api` too, and the refusal names it. Customized with the read rows answers as Read-only does, and with every row as Read-write does. A request that uses two rows is refused when either is off |
| Tools, `backend/api/mcp` | For each row: with only this row and the ones it works with, Bytebase's tools for it finish. With one of those off, the refusal names it. With the row off, no tool asks for a confirmation. A change proposed with a rollout is still filed when rolling out is off, and the answer says why it was not rolled out |
| Handlers on PostgreSQL, `backend/api/v1` | Each request that stored data settles, such as approval rules of each kind and a project's members, is refused when the row it turns out to use is off. With DML and DDL off, a write in a query is refused as under Read-only, alone and in a batch. In every mode, a project owner's agent can neither find, open, change, delete nor share another person's unshared saved query, and does find their own and those shared with them, directly or through a group |
| Store on PostgreSQL, `backend/store` | The mode and its list are read back with and without a project limit. The list survives a change of mode and the purge of an allowed project. A mode or row value the server does not know narrows or refuses, and never widens |
| Settings API, `backend/api/v1` | A list without the row that is always on, or under another mode, is refused. A list with a row but not the ones it works with is saved. A save of the projects alone keeps the list |
| Components, `frontend` | A switch that changes its own row only, the line that names a row it works with, the locked row and its reason, the starting switches from each mode, coming back to a stored list, and each row of the consent table |
| Browser, `frontend/tests/e2e` | An admin allows proposing without direct writes. A connection approved after that files a change, and its direct write is refused |

## Question for Peter

**Keep "Read workspace basics" always on?** The design above takes the recommended answer, yes. With
any other row off, the rest still works. Without this one, an agent cannot find a project or a
database, so nothing works. The other choice is an ordinary switch with the same kind of advice.
