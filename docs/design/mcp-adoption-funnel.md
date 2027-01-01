# MCP adoption funnel on PostHog

Status: proposal · 2026-12-30

Nothing shows how many workspaces on Bytebase Cloud connect an AI tool over MCP and keep using it, or
where they stop. The [MCP enhancement plan](https://github.com/bytebase/bytebase/pull/22430) makes a
funnel for this P0 and leaves its details to this doc: the steps, the trends beside them, where each
number comes from, how failures show, and what is never sent. **The funnel is built the way the
dashboard's onboarding funnel is built. The weekly export reads the Cloud metadata database and sends
PostHog marks: a hashed workspace or person, a kind, a day and a few fixed labels. A PostHog funnel
orders the marks. The first version changes nothing in Bytebase. A change to Bytebase is proposed
only for a number the database cannot give, and each one is its own decision.**

Everything here covers Bytebase Cloud. Whether a self-hosted server reports anything is laid out in
[Self-hosted](#self-hosted) and not decided.

## Problem

What exists today, read from the code and checked against Cloud data on 2026-12-30:

**The dashboard has a funnel, and no MCP step in it.** The Cloud usage dashboard is defined in the
dashboard's own repository. A weekly export reads the Cloud metadata database and sends PostHog one
event per workspace, day and kind of activity (`cloud_workspace_v1`), under a keyed hash of the
workspace ID. The onboarding funnel is one PostHog funnel over those kinds: signed up, finished setup,
connected an instance, first query or change. An earlier version read a step from the console's
events, and it stopped counting when the console stopped sending one of them. No step reads a console
event now.

**The audit log marks MCP calls, but not all of them.** A row whose payload has the `mcp_delegation`
field (`proto/store/store/audit_log.proto`, stored under the key `mcpDelegation`) came through MCP.
The interceptor stores a row when a call reaches its handler and either its method is audited or the
user confirmed the request in a form (`backend/api/v1/audit.go`). Three refusals also store a row: a
consent the workspace's mode refuses on the server (`backend/api/oauth2/consent_audit.go`), a
connection it refuses (`backend/api/mcp/connection_audit.go`), and a decision `decide_issue` refuses
itself. Nothing else is stored:

- A read through a method that is not audited. `get_schema` reads
  `DatabaseService/GetDatabaseMetadata`, which is not, and `search_api` calls no API method at all.
- A call that the mode, the project list or the permission check refuses before the handler. The
  handler is marked as reached only after the permission check passes (`backend/api/v1/acl.go`).

On Cloud there are people with an unexpired MCP sign-in and no marked row, so this gap is not empty.

**The sign-in tables show who is signed in now, not when they approved.** Approve and Cancel on the
consent page both post to `/api/oauth2/authorize` (`backend/api/oauth2/authorize.go`). An approval
stores an authorization code that lives ten minutes. The refresh token that follows holds the
workspace, the person and the client, lives 30 days, and is replaced at every refresh, so its
`created_at` is the last refresh, not the approval. A client that registered without the refresh
grant gets no refresh token and leaves no sign-in row at all, and on Cloud a real share of registered
clients did. A cancel returns before the server works out who the user is, and stores nothing. The
registered client, which holds the AI tool's name, is deleted after 30 idle days
(`backend/runner/cleaner/data_cleaner.go`). The marked row's user agent is the server's own
(`bytebase-mcp/internal`), not the tool's.

**The console's events cannot order a step.** On Cloud the console sends PostHog a `page session` when
a route is left inside the app (`frontend/src/app/analytics/`). It exists for the MCP settings page,
stamped when the page is left and never sent when the tab is closed. The consent page is left by a
full-page form post, so it sends none. PostHog's own page view is recorded for both pages, but
carries no workspace. Clicks are captured with their text removed, so Approve and Cancel cannot be
told apart.

**A self-hosted server reports nothing about MCP.** Its one telemetry event is the SQL review
configuration (`backend/component/telemetry/reporter.go`).

## Principle

> Build it as the onboarding funnel is built. Every funnel step is a mark that the weekly export
> derives from the Cloud metadata database. A console event is never a funnel step. Bytebase changes
> only for a number that needs a record the server does not keep.

What follows from it:

- A step is derived only from records the server keeps.
- A console event can be shown beside the funnel as a weekly count. It is a floor, because a browser
  that blocks PostHog sends none, and its time cannot be trusted to order it against a server record.
- PostHog receives marks, never records, and only from the weekly export.
- A kind keeps one definition. When a definition changes, the kind gets a new name, as the dashboard's
  metrics already do.

## Units

- **Workspace.** Sent as the keyed hash the export uses today, so MCP marks and the existing marks
  count the same workspaces.
- **Person.** One member of one workspace: the pair of workspace and email address, sent as a keyed
  hash with its own prefix. A person in two workspaces counts once in each. An MCP connection is
  approved in a browser session, so every MCP actor is a person.
- **Week.** Monday to Sunday in UTC, named by its Monday, as on the dashboard.
- **Internal workspaces** are left out of every count, by the rule the export already applies.

## The marks

The MCP kinds join `cloud_workspace_v1` as a new family, so they backfill by themselves as a new
family does today. The same kinds are sent per person in a new stream, `cloud_person_v1`. Each
stream has its own first run, and "the export's first run" below means the first run that exports the
MCP kinds in the unit's stream. A mark's identity is its unit, kind, UTC day and labels, and its time
is the first matching record that day. Every chart counts unique units, so a mark sent twice changes
no number.

Daily marks, at most one per unit, day and label set. A person gets a mark for their own records, and
a workspace gets it when any member does:

| Kind | A person gets it on a day when | Source |
|---|---|---|
| `mcp_call` | a marked row for an API method was stored, whatever its outcome | Audit log |
| `mcp_query` | a marked query or export succeeded | Audit log |
| `mcp_change` | a marked call that proposes or rolls out a database change succeeded | Audit log |
| `mcp_approval` | a marked call that approves or rejects an issue succeeded | Audit log |
| `mcp_other` | a marked call succeeded that is none of the three above and no companion of a change | Audit log |
| `mcp_call_failed` | a marked row for an API method was stored with an error | Audit log |
| `mcp_connection_refused` | the workspace's mode refused a connection | Audit log, the connection row |
| `mcp_consent_refused` | the server refused their consent because of the workspace's mode | Audit log, the consent row with a refusal status |
| `mcp_page_opened` | they left the MCP settings page for another page of the console | The console's `page session`, read back from PostHog |

One weekly mark, at most one per unit, week and label set, timed inside the week it is exported for
and never at the sign-in's `created_at`, which can fall in an earlier week:

| Kind | A person gets it in a week when | Source |
|---|---|---|
| `mcp_signed_in` | the export found an unexpired MCP sign-in of theirs | Sign-in tables, as they stand when the week is exported |

Milestones, once per unit:

| Kind | Definition | Source |
|---|---|---|
| `mcp_connected` | the first sign that the unit connected an AI tool. See [connected](#connected) | Sign-in tables and audit log |
| `mcp_returned` | the first `mcp_call` day in a week after the week of the unit's first `mcp_call` | Derived |

A unit's first call needs no milestone. It is the unit's first `mcp_call` mark.

Labels are values from fixed lists, never free text:

- **`tool`**, on every `mcp_` mark that comes from a row or a sign-in: the AI tool family. Every
  source gives a client ID: a marked row holds it, and so does a sign-in. One ordered rule table in
  the export reads that client's registered name and redirect addresses, the two things
  `frontend/src/routes/auth/consentClientName.ts` reads for the consent page, and gives one of Claude
  Code, Claude Desktop, Claude (claude.ai), Cursor, ChatGPT, VS Code, Google Antigravity or `other`. A
  redirect address decides before a name does, as on the consent page. The family is resolved in the
  week it is exported, while the client still exists: a call needs a token refreshed within the hour,
  and a refresh keeps the client. A record whose client is gone, or that names none, gets `unknown`.
- **`mode`**, on the call marks and `mcp_signed_in`: the workspace's mode when the week is exported,
  read as `store.MCPMode` reads it. A workspace with no stored setting is served Read-write. A
  workspace that changed mode during the week is counted under the later mode.
- **Backfilled weeks**, the ones exported more than a week after they ended, have weaker labels:
  `tool` is `unknown` wherever the client has since been deleted, and `mode` is left off. The charts
  by AI tool and by mode are reliable from the week the export first runs.
- **`reason`**, on `mcp_call_failed`: a class from the row's status code, by one fixed table: refused
  for permission, bad request, not found, precondition, server error, other. The message is never
  exported.
- **`seen`**, on `mcp_connected`: `sign_in` when the unit holds a sign-in at the run that first marks
  it and held none at the export's first run, whether or not it has called. Otherwise `call`.

An API method is a `bytebase.v1` procedure. The two rows under `/bytebase.mcp.` methods, for a refused
connection and a refused consent, are never a call and feed only their own marks. The kind of a call
comes from its method alone, through one table in the export:

- `mcp_query`: the methods of the dashboard's `query` mark.
- `mcp_change`: `PlanService/CreatePlan` and `UpdatePlan`, which propose a change, and
  `RolloutService/CreateRollout`, `BatchRunTasks`, `BatchSkipTasks` and `BatchCancelTaskRuns`, which
  start, run or stop its rollout.
- `mcp_approval`: `IssueService/ApproveIssue` and `RejectIssue`.
- No kind: `SheetService/CreateSheet`, `PlanService/RunPlanChecks` and `IssueService/CreateIssue`.
  They accompany a proposed change, and `CreateIssue` files a role request as well, so the method
  does not say which. They count as `mcp_call` only, or every proposed change would also be "other".
- `mcp_other`: every other method: access grants, a resubmitted issue, workspace administration, and
  the reads that are audited. The export's weekly report lists a method it has not seen before.

A call succeeded when its row has no status, which is the dashboard's rule, so `mcp_query` and the
`query` mark compare like with like. A query request the server answered counts in both even when a
statement in it returned an error or was denied: that is inside the answer, which the export does not
read. Two kinds of row with a status need a rule:

- The row for a decision that `decide_issue` refuses carries the decision's method and a refusal
  status. It counts as `mcp_call` and `mcp_call_failed`.
- A write first asks the user to confirm. For most writes the confirmation check asks, before the
  handler, and no row is stored (`backend/api/v1/mcp_confirm.go`). A SQL write through the query
  method is asked by its handler, so that question stores a row with a failed-precondition status,
  and the audit log does not keep the detail that tells it from another failed precondition
  (`backend/api/v1/audit_redact.go`). That row counts as `mcp_call_failed` under the `precondition`
  reason, and the chart's description says that this class includes the question a SQL write asks
  before it runs.

### Connected

A unit is connected at the run that first finds either of two records for it: an `mcp_call`, because
a call needs a token and a token needs an approved consent, or an unexpired sign-in, unless the unit
already held one at the export's first run. A refused consent or connection is neither.
`mcp_connected` is timed at the sign-in's `created_at` when the sign-in counts and is earlier than
the first `mcp_call`, and just before the first call otherwise, so the order below always holds.

- **It needs no change to Bytebase.** Both records exist today.
- **Its day is approximate for a unit that has not called.** The sign-in's `created_at` is its last
  refresh, so the day is at most a week late: the export runs every week and a sign-in lives 30
  days.
- **Sign-ins that exist at the export's first run connect nobody.** Their approval could be a month
  old. Such a unit gets `mcp_signed_in`, and gets `mcp_connected` only from a call, `seen` by a
  call.
- **A client without the refresh grant is seen only through its calls.** It leaves no sign-in row, so
  a unit that connected such a client and made no audited call is not counted as connected.
- **Sign-ins do not backfill.** A week's sign-ins cannot be read again later. So `mcp_signed_in`
  starts in the week the export first runs, a week whose run was missed is a gap and not a zero, and
  the export sends `mcp_connected` once by reading back from PostHog the units it has already
  marked. Every kind that comes from the audit log backfills from the first marked row.
- **A second approval is not seen.** A person who connects a second AI tool, or signs in again after
  a lapse, shows through the `tool` label of `mcp_signed_in`, not as a new connection.

**Invariant.** For every unit the milestones are in order: `mcp_connected`, then the first
`mcp_call`, then `mcp_returned`. Every unit with an `mcp_call` has an `mcp_connected`.

## The funnel

One PostHog funnel per unit, of the kind the onboarding funnel is: ordered, each step the unit's
first mark of the kind, for the units whose first step falls in the dashboard's date range.

| # | Step | A workspace reaches it when | A person reaches it when | Mark |
|---|---|---|---|---|
| 1 | Connected an AI tool | any member connected | they connected | `mcp_connected` |
| 2 | Made a first call | any member's call left a marked row | their call left a marked row | first `mcp_call` |
| 3 | Called again in a later week | any member called in a later week | they called in a later week | `mcp_returned` |

- **Window.** A later step counts when it happens within 28 days of step 1.
- **Step 2 counts calls that leave an audit row**: queries, writes and the few reads that are
  audited, until [use that only reads](#use-that-only-reads) is recorded. The chart's description
  says so. Beside it, the count of people with `mcp_signed_in` and no `mcp_call` ever shows the part
  of that gap the database can see. It is not a bound.
- **Opening the MCP settings page is not a step.** The product does not require it: a member can
  connect from the docs or from a teammate's snippet. Its one record is a console event stamped when
  the page is left, which cannot be ordered against a connection. A weekly count of
  `mcp_page_opened` is shown beside the funnel instead. The export reads the `page session` the
  console already sends back from PostHog and turns it into the mark, as it does for the setup event
  today, so the count has the same units and leaves out internal workspaces like every other.
- **History.** Steps 2 and 3 backfill from the first marked row. A unit whose `mcp_connected` is
  `seen` by a call passes from step 1 to step 2 by construction: every unit that connected before
  the export's first run, and after it a unit whose client keeps no sign-in. The share that goes
  from step 1 to step 2 is read over the units `seen` by a sign-in.

## The trends

Each is a weekly count of unique workspaces and of unique people.

- **Active through MCP.** Units with an `mcp_call` mark in the week. Units with `mcp_signed_in` are
  drawn beside them.
- **The benchmark**, on the same chart. For workspaces: all Cloud weekly active and ran a query by any
  route, which are the existing `any` and `query` marks. For people: two new weekly counts in the
  unit above, the pair of workspace and member, of people active by any route and of people who ran a
  query by any route. The dashboard's existing weekly active count is per email address across
  workspaces, so it is not the line used. The existing workspace marks count automation too, and MCP
  marks are people only. The chart's description says so.
- **New and returning.** Per week: new to MCP, active the week before as well, back after a gap, and
  gone since the week before. This is the shape of the dashboard's workspace growth chart, read from
  `mcp_call`.
- **By AI tool.** `mcp_call` split by `tool`.
- **By mode.** `mcp_call` split by `mode`.
- **By kind of call.** The four kinds: `mcp_query`, `mcp_change`, `mcp_approval`, `mcp_other`.

## Use that only reads

A session that only reads a schema or searches the API leaves no record, so the person looks as if
they connected and never called. Four ways to treat the gap:

| Option | What it records | Cost |
|---|---|---|
| Leave it, and show the part that is visible | Nothing new. The funnel says "calls that leave an audit row", and the count of people signed in with no call shows part of the gap | None |
| Audit every MCP call | A row for each read | Reads are frequent, so customers' audit logs fill with them, against the rule that the log stores what changed or ran. `search_api` has no method to audit |
| A usage record in the metadata database | Per workspace, person, UTC day, client, tool and outcome: a count | One table and migration, one keyed write per tool call from a receiving middleware in `backend/api/mcp`, a retention rule, and store tests with collision coverage. Rows grow with people and days, not with calls |
| Send each call from the server to PostHog | An event per call | The server gains an outside dependency and a hashing key, and Cloud's server sends PostHog nothing today |

**We start by leaving it and showing the visible part.** It costs nothing, and it gives a first
sign of whether the gap is worth a change to Bytebase. If it is, the usage record is the change we
would make. It holds no SQL and no name of a database, project or instance: only who, which day,
which client, which MCP tool, whether the call was served, refused or failed, and how many. The
middleware sees every tool call on a connection the server admitted, so it also records the calls
that are refused before a handler, which nothing stores today. Each tool call records one outcome,
and the tool sets it where it is decided, because neither the tool's result nor the status of its API
requests carries it: a tool can refuse a write without sending a request, and a question that asks
the user to confirm arrives as an error status inside a served call. How each tool sets it is designed
with that slice. A connection the mode refuses never reaches the middleware and stays
`mcp_connection_refused`. The export would then add four kinds: `mcp_tool_use`, labeled with the
tool's name from the server's fixed tool list, `mcp_tool_returned`, which is `mcp_returned` read from
`mcp_tool_use`, `mcp_call_refused`, and a connection kind under a new name, which also takes a unit's
first tool use as a sign of connection. A new funnel chart would take its first step from that kind,
so a unit that only reads through a client that keeps no sign-in is in it, and steps 2 and 3 from the
two tool kinds. `mcp_connected`, `mcp_call` and `mcp_returned` keep their definitions.

## How failures show

| Failure | What shows it | Needs a change to Bytebase |
|---|---|---|
| Connected and never called | The funnel, step 1 to step 2. Until use that only reads is recorded, this includes units that only read | No |
| Called and did not come back | The funnel, step 2 to step 3 | No |
| A call that fails in its handler | `mcp_call_failed`, by `reason` | No |
| A connection the workspace's mode refuses | `mcp_connection_refused`. The row is written per request, and the daily mark removes the repeats | No |
| A consent the server refuses | `mcp_consent_refused`. Rare: in a mode that serves nothing the consent page shows no Approve, and its one button posts a denial that stores nothing | No |
| A consent cancelled, left unanswered, or stopped by the mode on the page | Not recorded. A rough sign exists: PostHog's own page views of the consent page beside the week's new connections, in different units | Yes, [the console events](#what-a-change-to-bytebase-would-add), which see the cancel and the mode's card directly |
| A call refused by the mode, the project list or a permission before its handler | Not recorded | Yes, the usage record |

One chart shows failed calls by `reason` with refused connections and refused consents beside them.

## What a change to Bytebase would add

None of these is needed for the funnel and the trends above. Each buys the numbers in its row, and
each is a separate decision.

| Change | What it adds | Cost |
|---|---|---|
| An audit log entry when a consent is approved | The approval itself, at its time, with the client's ID and the scope. Connections get their exact day, backfill like every other kind, count a second approval, and include a client without the refresh grant. An admin reading the audit log sees who approved a connection and when, which nothing shows after 30 days today. The same writer could record a Cancel, which would give the cancelled count from the server and not from the console | One writer in `backend/api/oauth2`, beside the refusal's, under the method name that exists (`/bytebase.mcp.Consent/Approve`). Customers' audit logs gain one entry per approval |
| Three console events | How many connections come in a week when the unit has a recorded visit to the MCP settings page, in that week or an earlier one, and the consent outcomes that are seen directly: shown the offer, cancelled, stopped by the mode. All floors, shown beside the funnel and never as a step | Three named events, in [what is sent](#what-is-sent) |
| The usage record | Use that only reads, and calls refused before a handler | In [use that only reads](#use-that-only-reads) |

## What is sent

**The marks** hold one hashed unit, which is the workspace in `cloud_workspace_v1` and the person in
`cloud_person_v1`, a kind, a time with its day and week, and the labels `tool`, `mode`, `reason` and
`seen`. Both hashes are HMAC-SHA256 under a key that is used for nothing else and is never rotated,
and events are sent without a PostHog person profile, as `cloud_workspace_v1` is today. The dashboard
already sends one funnel's stages per person under a keyed hash.

**Never sent in a mark:** SQL or any statement text, the name or ID of a database, instance or
project, an email address, a workspace ID, a client's name, ID or redirect address, an IP address, a
user agent, an error message, or a session's correlation ID.

**The console sends nothing new** in the first version. On Cloud a workspace cannot turn metric
collection off (`backend/api/v1/setting_service.go`), so the console's existing events and the marks
cover the same workspaces.

**If the console events are added**, they are three: `mcp settings page entered`,
`mcp consent page entered` and `mcp consent cancelled`. The two entry events are sent once per page
load, when the page has settled on what it shows, and the cancel event before the form is posted.
They carry what every named console event carries today (`frontend/src/app/analytics/provider.ts`):
the user's and the workspace's resource names, the route, and the build. The two consent events add
the registered client's ID, a value the server generated that says nothing by itself, and the entry
event adds which card the page showed: the offer, the card of a mode that serves nothing, or neither.
The export reads them from PostHog, maps the names to hashes and the client ID to a family in memory,
and sends marks. No chart reads them directly.

## Self-hosted

Today a self-hosted console sends PostHog nothing, and the server sends one event when it starts: the
SQL review configuration, with the workspace ID, one user's email address, the email domains, the
version and the commit. It is sent only in a release build while "Participate in improvement program"
is on, which is the default.

Whether a server reports MCP use is a privacy decision, and this doc does not make it. The options:

| Option | What would be sent | What it answers |
|---|---|---|
| Nothing | Nothing | Nothing. Self-hosted adoption is known only from what customers say. An admin can count their own use from the audit log |
| One weekly line | Version, the mode, and whether MCP was used that week | How many servers use MCP at all, by version and mode |
| Weekly counts | Version, the mode, and counts: people signed in, people who called, calls by kind, and AI tool families | The trends above, without the funnel's order |
| Nothing sent, shown to the admin | Nothing. The server shows its admin the same counts | The admin's question, not ours |

Both sending options need an ID to count a server once across weeks. The choice is the workspace ID,
which the existing event already sends, or a hash of it. Neither would send an email address, a name
or SQL, and both would follow the existing switch. The server would count from its own audit log and
sign-in tables, as the export does on Cloud. Unlike everything above, either sending option is a
change to Bytebase.

## Decisions

- **A funnel on PostHog for MCP adoption and use is P0.** Decided on 2026-12-30.

Everything else in this doc is a proposal.

## Open questions

1. **Connected, from the sign-in tables.** Is a connection whose day is approximate, that does not
   see a second approval, and that misses a client without the refresh grant until it calls, enough
   to start? The audit log entry for an approved consent removes all three limits and adds an entry
   to customers' audit logs.
2. **Use that only reads.** Leave it and show the visible part first, and decide on the usage record
   once that number is known?
3. **Self-hosted.** Which of the four options, and under which ID?
4. **What PostHog holds per person.** As proposed, `cloud_person_v1` holds marks only for people
   with an MCP record: a sign-in, a call, a refusal, or a visit to the MCP settings page. Everyone
   else stays in weekly counts. The other lines: no person stream, where the export sends people as
   weekly counts only and PostHog can draw no funnel per person; or marks for every active person,
   where the benchmark sits in the same stream at the cost of a hashed mark for every Cloud user.
5. **The funnel's steps and window.** Three steps from connected, the settings page as a count
   beside them, and 28 days.
6. **Where the definitions live.** This doc defines the kinds and what is never sent. The dashboard
   repository's own design doc links here and holds the charts and their numbers, which do not belong
   in a public repository.

## Scope

Each slice is one pull request that works on its own. Slices 1 to 3 are the first version, and all of
them are in the dashboard repository.

| # | Repository | Slice | Works on its own because | Needs |
|---|---|---|---|---|
| 1 | dashboard | The MCP family in `cloud_workspace_v1`: every kind in [The marks](#the-marks) with its labels, the workspace funnel, and the active-through-MCP chart with its benchmark | The funnel and the headline trend read history from the first marked row | Nothing |
| 2 | dashboard | The other workspace charts: new and returning, by AI tool, by mode, by kind of call, failures, and the settings page count | Each chart reads marks slice 1 already exports | 1 |
| 3 | dashboard | `cloud_person_v1` with the same kinds, the two people counts of the benchmark, the people funnel and trends, and the count of people signed in with no call | People are counted beside workspaces in every chart | 1, and open question 4 |

Later, each only after its own decision:

| # | Repository | Slice | Works on its own because | Needs |
|---|---|---|---|---|
| 4 | bytebase | The audit log entry for an approved consent | An admin sees who approved a connection, and when | Open question 1 |
| 5 | dashboard | `mcp_connected` read from the approval entry, under a new name, and approvals per week | Connections have their exact day | 4 on Cloud |
| 6 | bytebase | The three console events | The events are in PostHog for the export to read, and nothing else changes | A decision to add them |
| 7 | dashboard | Connections with a recorded page visit in the same week or an earlier one, and the consent outcome chart | Two charts beside the funnel show how many connecting units opened the page, and where consents end | 6 on Cloud. The first chart also needs 5: it compares weeks and orders no times, and only the approval entry gives a connection its week |
| 8 | bytebase | The usage record: table, write path, each tool's outcome and retention | Every tool call on an admitted connection is counted, reads and refusals included | Open question 2, and its own design of the outcome each tool sets |
| 9 | dashboard | `mcp_tool_use`, `mcp_tool_returned`, `mcp_call_refused` and the connection kind that also reads tool use, the funnel on tool use, and refused calls in the failure chart | The funnel no longer misses use that only reads | 8 on Cloud |

- **Tests.** Every dashboard slice: one case per row of the tables in [The marks](#the-marks), the
  invariant, each label's rule and its default, and that a capture payload holds none of what is
  never sent. Each checks its export against separate SQL on Cloud data, read only, before anything
  is sent. Slice 4: an approval writes one entry with the client and scope, a refusal still writes
  its own, and a cancel writes none. Slice 6: each entry event is sent once per page load, and
  Cancel sends its event before the form is posted. Slice 8: one count per key however many calls
  arrive, two keys that collide on every part but one stay apart, a write a tool refuses without a
  request is counted as refused, a confirmation question is not counted as failed, and a failed write
  of the record never fails the tool call.
- **Order of a dashboard release.** Export first, then the charts, as that repository's sync already
  requires: it refuses a chart whose data was never exported.
- **This doc merges alone.** No slice starts before it is approved.

## Not covered

- A self-hosted report, until it is decided.
- Counting forms a user declined inside an AI tool. A decline is a plain result, and the usage record
  would count it as served.
- The export columns for the MCP fields and the "via MCP" label, which the enhancement plan ranks
  separately.
- Session replay and PostHog's own page views and clicks on Cloud, which this doc does not change.
- A daily export. The dashboard is exported weekly, and these marks follow it.

