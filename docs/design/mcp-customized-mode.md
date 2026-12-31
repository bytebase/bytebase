# MCP Customized mode

Status: design approved 2026-12-25 (Peter Zhu), built in the same pull request · [BYT-10829](https://linear.app/bytebase/issue/BYT-10829) · part of the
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
them split, which makes 25 rows from 23 (Peter Zhu).

| Row today | Becomes | Why they are separate |
|---|---|---|
| Read database schemas and data | **Read database schemas** | An agent that writes migrations or reviews SQL needs the tables and columns, and no customer data |
| | **Run read-only queries** | This one returns data. The user's own query history goes with it, and so does reading the saved queries they can open, which "Manage saved queries" allows too |
| Propose and roll out database changes | **Propose database changes** | Filing a change alters no database |
| | **Roll out database changes** | This one does. It creates a rollout, and runs, skips and cancels its tasks |

"Approve or reject issues" stays one row, with one confirmation for database changes, access requests
and role requests (Peter Zhu). The other twenty stay whole too: each already holds actions that an
admin who allows one would allow with the rest.
Listing an instance's database roles moves from the first split row to "Read workspace basics:
projects, instances and databases", because reading an instance already returns them.

Other people's query history belongs to "Read the audit log", for a user whose role can list it, so
turning that row off turns off both (Peter Zhu). Saved queries follow the console (Peter Zhu). A
search finds the person's own and those shared with them, and a role that can open an unshared one
from its link can open it by name over MCP. The page does not mention that case.

### Rows that work with another row

Some rows do little alone: approving an issue takes reading it. **The admin decides, and the page
only advises** (Peter Zhu). Custom roles work the same way: the form names the missing basic
permissions and still saves. No switch moves another, and the API accepts any list that has the
workspace basics.

| Row | Works with |
|---|---|
| Run read-only queries | Read database schemas |
| Run DML and DDL statements; Export query results | Run read-only queries |
| Propose database changes; Roll out database changes; Approve or reject issues; Request access grants and project roles | Read plans, rollouts, issues and access grants |
| Manage data access | Read plans, rollouts, issues and access grants; Read users, accounts, roles, policies and settings |
| Manage service accounts and workload identities; workspace settings; connected services; users, groups and role assignments; custom roles; sign-in; both rows of policies | Read users, accounts, roles, policies and settings |

- **An info icon beside the row names what it works with:** "Needs “Run read-only queries” to be on."
  The icon and its text are the same whichever switches are on, so changing a switch moves nothing
  else on the page (Peter Zhu, 2026-12-28). A call that uses both rows is refused while one is off,
  and the refusal names that row (R1, R6).
- **Schemas are the one case where off is not a wall.** A query can read table and column names from
  the database's own catalog. So the icon beside "Run read-only queries" says that it works best with
  schemas on, and that with them off a query can still read table and column names.
- **A Bytebase tool does not fail over an extra.** The approval rule tool notes the person's open
  issues, and leaves that note out when "Read plans, rollouts, issues and access grants" is off.
- **Workspace basics are the exception, and always on** (Peter Zhu). An agent finds everything
  else through them. A policy that allows nothing is Disabled.

## Rules

- **R1. A call passes only if every row it uses is allowed.** A request can use several: an approval
  rule list that changes both kinds of rule uses both policy rows.
- **R2. A call uses the row of what it does, and the row of what it returns.** Comparing two schemas
  is part of proposing a change, and it returns schema, so it uses "Read database schemas" too, and
  the changelogs' row when one of the two is a changelog's. A
  changelog read with its full schema does as well. Any statement can return data, so every query and
  export uses "Run read-only queries", and one that writes uses "Run DML and DDL statements" too.
  Plans, issues and query history contain SQL that names tables and columns, and policies such as
  column classification name them too. That is not reading a schema. Reading a saved query
  shows its SQL and runs nothing, so "Run read-only queries" and "Manage saved queries" each allow
  it (Peter Zhu).

  A write returns stored contents in two ways, and neither gets around the row that reads them:
  - **A confirmation form shows what the request changes,** and the agent is told what it said. So a
    request that asks about something stored also uses the row that reads it, for the question and for
    the confirmed write. A create shows only what the request holds, so it does not. The exceptions are a
    workload identity for one repository, whose form reads the project's members, and a new group with
    members, who are looked up before the question. Bytebase Cloud looks nobody up, and the row is the same
    there, so that a policy means one thing.
  - **A reply holds the whole resource,** also when the request changed nothing. Where the row that
    reads it is off, the reply keeps the name and says what was left out. A create replies in full,
    since it returns what the request made. A new rollout may already have been there, so it does not.
    **A new name does not mean that nothing stored uses it:** when the request picks the name, something
    stored can already point at it. So what a create's reply finds by that name is left out too, and the
    reply says so whether or not there is any. A new SQL review config leaves out the environments and
    projects it applies to.

  What counts as shown is **what is stored: its names, its values and its state.** So these use the row
  too:
  - A rollout's question gives the plan's title, its environments, databases and approval. Creating a
    rollout that starts something and running tasks need "Read plans, rollouts, issues and access
    grants", also in an AI tool that shows no forms, so the policy is not looser there.
  - A create whose form compares with what is in effect: a policy of review rules says which rules it
    turns on and off. A test of a sign-in provider or a mail server that sends no secret runs with the
    stored one.
  - A filter that matches on it. Listing databases by table tells which tables a database has, so it uses
    "Read database schemas", though database names are workspace basics.
  - What a read looks up to work out its answer, also when the reply holds none of it. **A filter compares
    the value it is sent and never looks it up:** issues by an unknown creator are an empty list, as for a
    user with no issues, and no error says which it was. Only "waiting for this approver" cannot be answered
    that way, since it needs the roles the user holds. So for a user other than the caller it uses "Read
    users, accounts, roles, policies and settings".
  - What a create copies from something stored. A new issue copies the title and description it is not
    sent from its plan, and its approvers and risk level from an approval rule. So its reply keeps only
    the issue's name, its state and what it asks for. **What a reply shows never depends on comparing the
    request with what is stored:** a value kept because it matches would confirm a guess.
  - What a tool or an error says about it, also where the server's gate does not see the read. Without
    the row, a request nobody can approve is reported as that, with no step or role, and a broken
    approval rule is not quoted. The gate cuts replies and not errors, so an error names a resource as
    the request does, and never quotes its title or another text someone wrote. An error worked out from what a
    stored plan or request for access holds, such as its SQL or its targets, leaves out the reason where
    those may not be read (`changeContentsError`).
  - A reply that is worked out from stored data and is no stored resource itself, which the reply rule
    above cannot cut. Checking a release returns schema and earlier deployments, so it uses both of those
    read rows. For a versioned release it also has the database estimate any SQL it is sent, which is
    running a query. The plan checks do the same for a filed change, and their results are read with it.

  **What a request is checked against is read too.** A refusal answers a question about what is stored, and
  an agent can ask again with another guess. So the row depends on what the refusal can tell:
  - **What the request acts on** needs only the row of the write. A refusal may say that it is not there, or
    that its state rules the request out, such as a closed issue. The same goes for what the request is made
    of and makes no sense without: a plan's sheets and release, or the role in a role request. That refusal
    says only that there is none of that name.
  - **What the request is compared with** uses the row that reads it. A comment on a line of a statement is
    compared with the plan and its SQL, a reply or a resolved thread with the thread it names, and a new
    revision with the versions recorded so far and the release or task run it says it came from. These use "Read plans, rollouts, issues
    and access grants".
  - **Another resource the request names** uses its row too, also when the refusal says only that it does not
    exist. These use "Read users, accounts, roles, policies and settings": the members of a new group, a user other
    than the caller in a role request, and the classification a project is given.

  A comment on the issue as a whole, a group with no members yet and a role request for oneself do none of
  this, so they need no read row. Two more refusals need none: that the name of a new resource is taken,
  and that a value is outside a limit the workspace sets, such as the email domains it allows.

  A **warning is not a read.** It says what else the change does, as a count or a yes: "Stops 3 active
  access grants at once." The user needs it to decide, so no switch takes it away. Neither is a refusal
  that says why this request cannot be done, such as an issue that is not approved or a limit it is over. But a request that
  always asks is held to the row of its form first: no refusal then sends the agent to fix something that
  would not help.
- **R3. Without "Run DML and DDL statements", every statement is held to reads,** exactly as under
  Read-only, and in a read-only database session where the engine has one.
- **R4. The row comes before the question, and before the read.** Nobody is asked to confirm an action
  whose row is off, and a form leaves out a choice whose row is off, such as filing a statement as an
  issue. A tool that confirms a write checks the policy and the project limit before it reads anything,
  on a new call and on an answer. So nothing stored answers a write this session may not make: not that
  it is already in place, not that what is stored rules it out. Only a request that cannot be made as it
  is written, and what the user said, come first. Finding which database or project a call means also
  comes first, since every session may read those names. Where only what is stored tells the row, as for
  approval rules, the tool checks for either row first. It checks the exact one as soon as it has read the
  rules, before it says anything about the change and before it reads anything else. The server then refuses the call itself, and
  its audit line holds the whole request. Where the name matches several, the tool refuses before it
  lists them. What a tool then reads, it asks the server for, which checks the permission too. A tool
  reads the store itself only for the policy, the license, the console's address, the audit log, and two
  facts for a form: whether requests for data access would need no approver, shown once the server has
  accepted the change, and what a requested role allows, shown to someone who has read the request. A
  read that a tool can do without, such as the environments when an instance is added, is sent only where
  its row is on. A refused one would put a denial in the audit log for a call that worked. A
  rule the server applies to a write, such as the longest time a role may be granted, comes from the
  server's own check of that write.
- **R5. A Read only connection gets the allowed read rows. A Read and write connection gets every
  allowed row,** and follows the policy when it changes.
- **R6. A refusal names the row that is off and where an admin changes it.** When the connection's
  own Read only permission is the cause, it says that instead, as today.
- **R7. No text sends an agent to an action whose row is off.** Naming a next step promises that it
  works, and only the policy knows that. So three kinds of text each have one way to keep the promise:
  - **A result or a refusal** depends on the session. It takes the name of the next step from one table
    (`backend/api/auth/mcp_step.go`), which lists every row the step needs to finish, and gives no name
    when one is off. The text then names the Bytebase console.
  - **A refusal of the call itself** names the row that is off and where an admin turns it on (R6). This
    includes a change whose confirming tool cannot read what it asks about.
  - **A fixed text**, such as a tool's description or a note of search_api, is the same for every session.
    Where it names a step that a row can turn off, it says that the policy has to allow it.

  Advice counts as a step also where it names no tool, such as to read something again, to sync a
  database or to request access to data.

  The policy may also change while a form is open. So an answer that leads to asking the user again,
  because it came late, no longer fits or asks for a change, is held to the policy as it is then, like
  a new call: to every row that call needs to ask, also the row of what the tool reads first. A refusal
  then still says that the user asked for a change, so the agent does not make the old request another
  way.

  What the user said is in the signed answer alone, so a tool reads the answer before it reads
  anything the form was about. What it finds then cannot replace the user's word:

  | The user | What the tool still reads | What can go wrong, and what it says |
  |---|---|---|
  | Declined or cancelled | Nothing | Nothing. The decline stands |
  | Asked for a change | What a new call reads to ask | Refused by the policy or a permission: that, and that the user asked for a change. Any other failure, or a form that would now differ: the user asked for a change |
  | Accepted, too late | The same | Refused: that. Otherwise: the answer came too late |
  | Accepted in time | The same, then what the form showed is compared | Any failure, also of a permission: that, and that nothing was saved. No longer the same: ask again, where a new call may |

  Two questions about an answer never depend on whether a read worked:

  - **May a new call ask?** The call itself and the policy decide. The table of next steps lists the row
    of what is read to ask, for each operation. The server's gate and the tools both take it from there
    (`MCPConfirmingStep`), and no tool lists its own. The gate holds every request that asks to it,
    whichever form asks and however the request was sent. This also decides what an AI tool that shows no
    forms is told: the row that is off, before the missing form. Where only what is stored tells the
    row, as for approval rules, the server says it, since it reads that itself.
  - **Was anything saved?** Only a confirmed write saves. After it is sent, a server failure may have
    saved some of it, and says so. A request that failed before its handler is marked, whichever check it
    failed in, so that one says that nothing ran. A panic before it counts too. The mark comes from the
    report that the request reached its handler, which the audit log uses too, and no check sets it
    itself. A write that gets no answer in time is a server failure too.
    Until the write is sent, every failure says that nothing was saved: a failed read, a refused check or
    connection test, or a database that no longer matches. A request that the policy, an outage or a
    permission stopped says that, not that the request or the connection is wrong. So a failed response
    keeps its status until the one place that names it (`neverReached`), and no step on the way turns it
    into text.

  To find out whether an answered request still asks, a tool sends it to the server marked as answered.
  The server never runs such a request: it asks again or refuses. That is the default for every method.
  Only the four methods whose handler asks (requests for a role or for data access, and retrying their
  approval) let it through to the handler, which refuses on every path that does not ask.

  Every tool reads a failed request in one place, before and after its write. Only `query_database`
  passes on the server's own words for a refused statement. "What proves each rule" below lists the
  tests that hold this.
  A project's members change under "Manage service accounts and workload identities" only as part of
  creating a workload identity, so any other such request needs "Manage users, groups and role
  assignments".
- **R8. A refusal to propose a change does not turn into a direct write.** With "Propose database
  changes" off and direct writes on, an agent that meant to file a change could run it instead. So
  the refusal says that, if the request was to send a change for review, the agent tells the user that
  it cannot be sent from here, and makes the change another way only if they choose to. The row also
  covers a comment, where there is no change to make. It names no other way, since that row may be off
  too (R7).

## Enforcement

Wider Read-write has one server table that maps a request to the rows it uses and the actions it
asks about (`mcpRequestKindTable`). Customized reads that table, so there is no second list to keep
in step. What a form reads is in one more table (`MCPConfirmingStep`), and tests hold both to the code.

One function turns the policy and the connection's permission into the set of allowed rows, for every
mode. These points use it:

| Point | What it checks |
|---|---|
| The per-request gate | Every row the request itself settles. Where either of two rows is enough, or stored data decides between them, it refuses if none is allowed. For a request that asks, also the row of what the form shows (R2) |
| A handler that decides itself whether a request asks | The row of what the form shows, before it shows any of it: rollouts, and requests for a role or for data access (R2) |
| The gate, on the way back | The reply to a write keeps only the name of each resource whose read row is off (R2) |
| The place that asks for a confirmation | The row of each action it is about to ask for, or that a tool's own form already asked for. Every action belongs to exactly one row, so this covers the requests the gate could not settle, such as changing approval rules or a project's members. The row is checked before the contents, such as a condition or a role that does not exist. A save of approval rules that changes none of them belongs to neither kind, so either row is enough, and with both off it is refused |
| A role request, and an issue filter on the current approver | For a user other than the caller, the row that reads users, before the user is looked up (R2) |
| A request that names a stored issue | Sending an issue back for review or retrying its approval check uses the row of what the stored issue asks for: "Request access grants and project roles" for an access or role request, "Propose database changes" for a change. The request may call it something else, and one that still waits for an approver asks nothing, so neither point above settles it. Editing any stored issue uses "Propose database changes". Only the issue's creator may do either, so that is checked first, and then the row, before anything else about the issue such as whether it is a draft |
| The check a tool makes before it asks | The row of each action its form covers, which the tool passes to the check, so R4 holds for tools with a form of their own. The tool makes the same check before it reads anything (R4). A question about which database to use counts too, also when the AI tool shows no forms and the agent has to ask in the chat |
| The SQL statement check | R3 |
| Server info | Returns the allowed rows in every mode, which is what the consent page shows. Over MCP they are narrowed for a Read only connection, so an agent can see what it may do. A list kept while another mode is on is only in the setting |

The method classes stay as the outer limit: Customized serves READ and WRITE methods and never an
excluded or forbidden one, whatever is stored. The list of tools a session sees does not change with
the policy, as today.

### What proves each rule

A list written by hand is only as complete as its author's memory. So where a rule needs one, a test
builds the same list from the code or the API definition and compares them. An entry that nobody gave a
row, or a reason for having none, fails. **The row or the reason itself is a person's judgment**: a test
only keeps it from changing unnoticed.

| Rule | What the test goes through |
|---|---|
| R1 | Every served method has a row (`TestMCPRequestKindTableCoversServedMethods`), the one the capability ladder publishes (`TestMCPRowsHoldTheseMethods`) |
| R2, reads | Every stored resource in the reply of every read, however deep (`TestMCPReadsUseTheRowOfWhatTheyReturn`), and every field a list filter matches on, by a function that cannot reach the store (`TestMCPFiltersMatchOnlyOnWhatTheirRowReads`) |
| R2, errors | Every error of the API that quotes a stored title, description, statement, comment or condition (`TestMCPErrorsQuoteNoStoredText`). It cannot see a text that passes through a variable, so every function that works something out from a stored plan or request is held to leaving the reason out (`TestMCPErrorsLeaveOutWhatAStoredChangeHolds`), and that is tried on the real handlers (`TestMCPQuotesNothingOfAPlanItMayNotRead`) |
| R2, forms | Every read in the code of a form or a warning (`TestMCPFormsReadNothingWithoutItsRow`), and every handler that asks has the row in the table (`TestMCPHandlersThatAskHoldTheRowOfWhatTheyShow`). That each checks it is tried for a rollout (`TestMCPRollsNothingOutWhereThePlanMayNotBeRead`) and for access and role requests (`TestMCPRetryOfAnAccessOrRoleRequest`) |
| R2, lookups | Every read of the store in the handler of every method, and in the functions of the API package that it calls (`TestMCPLookupsUseTheRowOfWhatTheyRead`). Each one is under a row the method holds, or listed with why neither its reply nor a refusal gives anything away. The console's own checks are read with the forms. It cannot see a read in another package, such as the review workflow, or a check inside a write to the store, such as a unique key; those were read by hand |
| R2, replies | Every write: its stored resources are cut (`TestMCPWriteRepliesWithNothingTheSessionMayNotRead`), what it works out has a row (`TestMCPComputedRepliesUseTheRowsTheyRead`), and every create is named with whether it takes something from storage (`TestMCPCreatesReplyWithWhatTheyWereSent`). A create that looks something up for its reply is cut, or the server picks its name (`TestMCPLookupsUseTheRowOfWhatTheyRead`) |
| R2, past the gate | Everything a tool reads from the store itself, and each function that does (`TestToolsReadTheStoreOnlyForThese`), and every error of the approval rules (`TestMCPApprovalRuleErrorsQuoteNoRule`). Errors about anything else stored were read by hand |
| R2, R3, SQL | Every place in the API package that connects to a database itself (`TestMCPMethodsThatOpenADatabase`); a helper in another package that does so is not seen |
| R4, R6 | Every confirming tool with each of its rows off, where nobody is asked before the refusal (`TestToolsRunWithTheirRowsOnly`, `TestConfirmedToolsRefuseARowThatIsOffBeforeAsking`), and with a row off, a Read only connection or a project kept out, where nothing is read before it (`TestConfirmedToolsReadNothingBeforeARefusal`). A call that finishes with a row off has sent nothing the policy refuses (`TestToolsRunWithTheirRowsOnly`). For approval rules, whose row is known only after they are read, that no message about the change comes first (`TestApprovalRulesNameTheRowOfTheRulesThatChange`) |
| R7, next steps | Every tool, row and answer (`TestNoResultNamesAStepTheSessionMayNotTake`, `TestNoRefusalNamesAStepTheSessionMayNotTake`), that the table of next steps has every row of its operations (`TestMCPStepsNeedTheRowsOfTheirOperation`), and that a step listed as needing no row runs with the workspace basics alone (`TestAStepWithoutARowNeedsNone`) |
| R7, failures | A failure at every place of the server's chain, in front of a real handler (`TestAFailureTellsWhetherTheHandlerWasReached`). Every confirming tool, with each request before, at and after its write failing in turn, and the write getting no answer (`TestNoAnswerSendsTheAgentToAskAgainForARowTurnedOffMeanwhile`). Filing a change and rolling out have a test of their own for what a failure left (`TestProposeDatabaseChangeSaysWhatAFailedStepLeft`, `TestARolloutReportsWhatItsFailureMeans`) |

A proof holds only for the server it ran on. So the server and the tests of the administration tool take
the chain of checks from one function (`NewInternalMCPInterceptors`), and nothing else can build it: two of
its checks are not exported. The other tool tests run the gate alone in front of a fake API, and prove
nothing about what the rest of the chain does to an answer.

No test proves that an agent reads a text as it was meant. That is tried in a real AI tool
(`docs/agents/mcp-testing.md`).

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
modes, and the saved policy in every mode, show the rows as a list, the allowed ones first
([mcp-capability-ladder.md](mcp-capability-ladder.md) D1, D2).

- **A switch, because each row is a state that lasts.** The capability is allowed or refused until
  someone changes it, and both answers mean something. A checkbox is for picking items for one action.
- **Each level of the page looks different from the next.** The page title, then "Access policy", then
  "What this policy allows" and "Projects" as equal fold lines, then a category, then a capability. All
  four modes have the same two lines. The switches start unfolded, since they are what the admin came
  for, and the category bands do not fold (Peter Zhu, 2026-12-28). Rejected: no fold lines while the
  switches show, which leaves no short way to "Projects"; and a fold for each category, which hides
  most switches behind a click.
- **On a phone, what a fold line holds starts at the edge of the card,** not under the title, so a
  capability keeps room for its name and its mark (Peter Zhu, 2026-12-29). From 640px on it is indented.
- **A category is a shaded band in one list,** heavier than the capability names and never smaller.
  "Never allowed over MCP" is the last band, and its text has no switch.
- **A read or write mark always looks the same.** It says what the capability is, and the switch says
  whether it is on.
- **Where a list has no switches, the icon for "not allowed" is gray, not red** (Peter Zhu), since it
  is not an error. That covers the other modes and the consent page.
- **"Allow all projects" is one setting, not a list,** so its switch comes before its label, with no
  frame, in every mode (Peter Zhu, 2026-12-28).
- **Save policy stays in view** while the list is longer than the window. Cancel and Save policy sit at
  the right edge of their bar at every width (Peter Zhu, 2026-12-27).
- **The first time, the switches start from the mode the workspace is on,** so nothing changes until the
  admin changes one. From Disabled, or from a policy the server cannot read, they start from
  Read-only's rows.
- **Edit reads the policy again,** and takes the mode, the projects and the capabilities from that
  one read. A workspace that never saved one starts from the mode it is on, with all projects. When
  the read fails, Edit uses only what the server reports as in force at that moment. Without a list
  from either, Customized cannot be saved, since the save would replace a list nobody saw.
- **What cannot be saved is not unsaved work.** While that read is missing, picking Customized asks for
  a reload, so leaving the page asks nothing and the footer promises no change.
- **The switches start unfolded each time the editor opens.**
- **The keyboard focus follows the editor.** Edit policy moves it to the chosen mode, and Cancel or Save
  brings it back to Edit policy. After a save that fails it is on Save policy. Focus that a person moved
  elsewhere in the meantime stays there.
- **A button that is working looks different from one that is not available.** Edit policy and Save
  policy show a spinner in place of their label and keep their width, and a screen reader hears it.
- **On a touch screen, the small controls answer to a finger 44px high:** the fold lines, the capability
  switches, the info icons, "Show N not allowed" and "Show all". The × of a tag grows as far as the
  tags beside it allow. What is drawn keeps its size, and buttons keep the console's sizes.
- **Switching away keeps the list** (Peter Zhu). Coming back shows it again, as Disabled keeps the
  allowed projects. An admin who turns MCP off for an hour does not have to rebuild the policy.
- **A switch changes its own row only.** An info icon names the rows a row works with.
- **"Read workspace basics: projects, instances and databases" is on and locked.** Hovering over its
  switch, or reaching it with the keyboard, shows why: an AI tool needs it to find anything. A touch
  screen has no hover, so there the reason is under the name.
- **The info icon beside "Propose database changes" also says what the row does not stop:** Bytebase
  itself can still roll out an approved change, in an environment set to roll out on its own. The row
  limits what an agent may call, not the project's rollout policy.
- **What no mode allows** stays as text under the rows, as today.
- **Saving applies to every session's next request,** as for the other modes.

Someone who may see the policy but not edit it sees the mode and the same two fold lines.

## The consent page

The page keeps its shape and shows the result only. It does not say what the admin turned off, or
that the mode is Customized. "Permission", "Projects" and "Capabilities" are equal headings, as in
wider Read-write.

| The policy allows | Permission | Capabilities |
|---|---|---|
| Any write row | Read only or Read and write, with Read and write selected, as in a Read-write workspace | "9 of 25", and "5 of 25" when Read only is selected |
| Read rows only, some or all | "Permission: Read only", with no choice. The connection stores Read only | "3 of 25" |

- **A tool that asked for read-only** gets "Permission: Read only" with no choice, as today.
- **What the page cannot name, nobody approves here.** If the policy allows a row this page does not
  know, or is Customized with no row, the page offers no Allow access, as for a mode it does not know.
- **A page sentence names only what is allowed.** Under Projects, "Workspace settings, users and roles
  are not limited" shows only when a row for one of them is allowed. The caution above the buttons
  shows when Read and write is selected. It mentions users, roles and sign-in only when one of those
  rows is allowed, and write queries and rollouts only when theirs are. Service accounts count as
  users in both.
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

One pull request holds the backend and the pages together (Peter Zhu).

- **Proto:** the setting messages in `proto/store/store/setting.proto` and
  `proto/v1/v1/setting_service.proto`.
- **Store:** `backend/store/setting_mcp.go`, reading and writing the mode and its list.
- **Gate:** the request table and its two split rows, the allowed-rows function, the confirmation
  point, `backend/api/auth/mcp_ceiling.go`, `backend/api/v1/mcp_gate.go`, `mcp_sql_clamp.go`, and
  `backend/api/mcp/tool_confirm.go`.
- **API:** saving the policy in `backend/api/v1/setting_service_mcp.go`, and server info in
  `actuator_service.go`.
- **Pages:** the shared row list and mode helpers in `frontend/src/components/mcp`, the policy page in
  `frontend/src/routes/workspace/mcp`, the consent page in `frontend/src/routes/auth`, and the locale
  files.
- **[mcp-capability-ladder.md](mcp-capability-ladder.md):** its row table takes the two splits. Its
  "Out of scope" entry on a custom policy, which describes presets and a Custom chip, is replaced by
  a link to this file. Its steps for keeping the rows true gain three: the rows a new row works with,
  no change to a released row's value, and a migration for a split.
- **[mcp-consent-layout.md](mcp-consent-layout.md):** its row counts, and what the page shows under
  Customized.

## Test plan

| Layer | What it proves |
|---|---|
| Pure functions, `backend/api/v1` and `backend/api/auth` | Every served request uses at least one row. A method that writes uses a write row. Every action belongs to one row. The rows of the server, the proto and the frontend are the same. For each mode and permission, the allowed rows are the ones above. With proposing off, the refusal keeps the agent from writing directly unasked (R8) |
| Gate, `backend/api/v1` | For each row: with every other row on and this one off, its requests are refused, through `call_api` too, and the refusal names it. Customized with the read rows answers as Read-only does, and with every row as Read-write does. A request that uses two rows is refused when either is off |
| Tools, `backend/api/mcp` | For each row: with only this row and the ones it works with, Bytebase's tools for it finish. With one of those off, the refusal names it. With the row off, no tool asks for a confirmation. A change proposed with a rollout is still filed when rolling out is off, and the answer says why it was not rolled out. With a row off, no result names a call that uses it (R7) |
| Handlers on PostgreSQL, `backend/api/v1` | Each request that stored data settles, such as approval rules of each kind, a project's members and a retried approval check, is refused when the row it turns out to use is off. With DML and DDL off, a write in a query is refused as under Read-only, alone and in a batch. |
| Store on PostgreSQL, `backend/store` | The mode and its list are read back with and without a project limit. The list survives a change of mode and the purge of an allowed project. A mode or row value the server does not know narrows or refuses, and never widens |
| Settings API, `backend/api/v1` | A list without the row that is always on, or under another mode, is refused. A list with a row but not the ones it works with is saved. A save of the projects alone keeps the list |
| Components, `frontend` | A switch that changes its own row only, the info icon that names the rows it works with, the locked row and its reason, the starting switches from each mode, coming back to a stored list, and each row of the consent table |
| Browser, `frontend/tests/e2e` | An admin allows proposing without direct writes. A connection approved after that files a change, and its direct write is refused |
