# MCP: skipping confirmations

Status: proposed · 2026-12-29 · [BYT-10559](https://linear.app/bytebase/issue/BYT-10559) · part of the
[MCP enhancement plan](https://github.com/bytebase/bytebase/pull/22430), pull request 4 · builds on
[wider Read-write](mcp-wider-read-write.md) and
[Customized mode](https://github.com/bytebase/bytebase/pull/22549), which merges first

Some MCP actions wait until the person confirms them in a form their AI tool shows. **An admin lists
the actions whose confirmation people may skip, none by default. When a person connects an AI tool,
the consent page offers those actions, and they tick the ones this connection skips. A call skips its
confirmation only when the admin's list and the connection's approval both name its action. Only the
question goes away: everything else that decides the action still applies, and the audit log records
that Bytebase did not ask.**

This pull request adds the admin's setting, the choice on the consent page, the check on every call,
and the audit record. Mock-ups are in the pull request description.

## Problem

A customer runs unattended agents: one proposes a database change, another reviews it, approves it,
rolls it out and checks the result. Each approval and each rollout waits for a person to answer a
form, and an AI tool that cannot show forms cannot approve at all. The way around it today is an
approval rule that needs no approver, which also removes the agent's review.

No setting changes when Bytebase asks. This enhancement adds one.

## Principle

A confirmation is not a limit: it checks that a person meant an action, and never adds access. So:

- **Skipping removes the question and nothing else.** The policy's mode and rows, the allowed
  projects, the user's permissions, the license, the project's approval rules and its self-approval
  settings decide a skipped call exactly as they decide a confirmed one.
- **It takes two choices.** The admin says what may be skipped, and each person says what their own
  connection skips.
- **The admin's list is read on every call,** so removing an action takes effect on the next one. The
  person's choice changes only when they sign in again.
- **An upgrade changes nothing by itself.** With no list saved, every action asks as today.

## The actions

Every request that asks does so under one or more of 16 names (`MCPAction` in
`backend/api/auth/mcp_action.go`). Each name is one capability row's, in lower case, so the rows, the
confirmations and the skips are one list. Skipping a name skips every question asked under it; the
[wider Read-write doc](mcp-wider-read-write.md) lists what each covers.

| Category | Names |
|---|---|
| Database access | `run_dml_ddl` |
| Changes and approvals | `roll_out_changes`, `decide_issues`, `request_access`, `manage_data_access` |
| Workspace administration | `manage_instances`, `manage_databases`, `manage_projects`, `manage_service_accounts`, `manage_workspace_settings`, `manage_connected_services`, `manage_users`, `manage_custom_roles`, `manage_sign_in`, `manage_change_policies` |
| Not skippable | `manage_data_policies` |

- **`manage_data_policies` always asks** (Peter Zhu). The settings page does not offer it, and the API
  refuses it in the list.
- **`roll_out_changes` is skipped only for a rollout the user asked for** (Peter Zhu;
  [below](#rollouts)).
- **A request that asks under several names is skipped only when all of them are.** A change to the
  fallback approval rules needs both policy names, so it always asks.
- **A request that belongs to a row but asks nothing** is not affected.
- **An action added to a row by a later release** is skipped where the row's name already is. The
  rule for rows covers this: an action joins a row only when an admin who allows the row would allow
  it too. A new row's name is in no saved list or approval, so it asks.

The database picker that `query_database` and `get_schema` show is a question, not a confirmation,
and is never skipped.

## The rule for one call

A name is skipped for a call when it is in all of these:

| Set | Who sets it | Read |
|---|---|---|
| The admin's list | A workspace admin, on the MCP settings page | Live, with the rest of the policy (`GetMCPSettings`) |
| The rows this connection may use | The policy and the connection's permission | The same read (`MCPAllowedRows`) |
| The approval | The person, on the consent page | From the access token, which the grant mints |

One function in `backend/api/auth` computes the skipped names, and leaves out the one that always asks.
A question that names no action is never skipped.

### Where a call skips

**A skipped confirmation runs the path of an accepted one, without the form.** A tool reaches its
question only after every check that comes before it, and the skip is decided there:

1. **The call answers a form this server signed.** The answer decides, a decline included. A skip
   never overrides it.
2. **Every name the question asks under is skipped,** and a rollout also meets
   [its own conditions](#rollouts). The tool goes on as if the person had accepted
   what the form would have shown: it attaches a confirmed decision for the same request, with the
   same names and digest, marked as skipped. The server then checks it as it checks an accepted one,
   digest included where the accepted one has one. A limit of the form itself does not apply: a
   change too long to show, or a call that already asked which database to use, still runs.
3. **Otherwise** the tool asks. In a client that cannot show forms it does what it does today: DML,
   DDL and rollouts run without asking, and every other action is refused.

The names come from whoever asks: the tool for its own form (`askedWrite.actions`), the server for
the general form (`MCPChange.Actions`), and `run_dml_ddl` for a query. So skipping
`manage_service_accounts` covers the project role that a new workload identity is created with, and no
other change of a project's members, which asks under `manage_users`. A tool that refuses early in a
client without forms (`refuseWithoutForm`) does not when the names are skipped, so an agent in such a
client can decide an issue. A `query_database` form can also offer to create an issue. A skip runs the
statement; an agent that wants a review calls `propose_database_change`, where the policy allows it.

`call_api` never asks. Where it is refused today for lacking a confirmation, it still is, and the
refusal names the tool to use, or the row that keeps that tool from working. In a client without forms
it still runs a rollout, as today, and the reconnect rule [below](#what-the-agent-reads) covers it too.

### Rollouts

In the console a person clicks Run, even after the approval. Over MCP the user's request to roll out
stands for that click. So **a connection that skips `roll_out_changes` runs a rollout without the
question when all of these hold:**

- **The user asked for it.** `propose_database_change` and `administer_workspace` take
  `userAskedToRollOut`. The agent sets it when the user asked for this rollout, or told it beforehand
  to roll out changes like this one. Left out, the question is asked, so an agent that starts a
  rollout on its own idea still stops for the person.
- **It bypasses no required approval.** In a project that requires approval, the server refuses a
  rollout whose issue waits for it, as today, and a rollout of a plan with no issue always asks, or is
  refused in a client without forms: the server takes no skipped decision for it. In a project that
  does not require approval, a rollout runs even while its issue waits for one, as in the console.

Only the server knows what a rollout's question would say. So when the connection skips it and the
user asked, the tool first sends the request with no decision, in a client without forms too, where it
sends `Unasked` today. The server answers with the question, and the tool attaches the skipped
decision with that digest. Without the user's request, a client without forms does what it does today.

`userAskedToRollOut` is the agent's word. Bytebase does not see the conversation and cannot check it,
and the action's line on the settings and consent pages says so.

An environment that rolls out automatically is not affected: once the issue is approved, the server
starts the rollout, and no form asks.

### What the agent reads

- **A skipped write's result** says that Bytebase did not ask, because this connection skips
  confirming the action. The general form's result says so in place of "The user confirmed".
- **Tool descriptions and refusals** that say the person confirms first now say "unless this
  connection skips it".
- **`userAskedToRollOut`'s description** says when to set it, and never to set it to avoid the
  question.
- **In a client without forms, a refusal** adds that the user can sign in again and tick the action on
  the consent page, when the admin lets people skip every name the question asks under.
- **These texts keep Customized's rules R7 and R8.** None names a tool or an action whose row is off.
  With "Propose database changes" off, the refusal to propose still tells the agent not to write
  directly unless the user chooses to, whether or not `run_dml_ddl` is skipped.
- **A client without forms is told at connect to ask in chat** before a write query or a rollout
  (`askInChatInstructions`). For a connection that skips `run_dml_ddl`, the instruction leaves out
  write queries. For one that skips `roll_out_changes`, it leaves out rollouts the user asked for. The
  session remembers which instruction it gave. If such a skip ends while the session is open, the next
  call it covered is refused with "reconnect", because that agent was never told to ask.

**Claude Code's own prompt.** Bytebase marks `grant_masking_exemption` and `request_access_grant`
(`requiresUserInteraction` in `backend/api/mcp/server.go`), and Claude Code shows its own prompt before
every call of [a marked tool](https://code.claude.com/docs/en/mcp#require-approval-for-a-specific-tool).
Without the mark, its auto mode often refused these calls instead of asking the user.

- **The mark is ours to set, but its effect is not visible to us.** Claude Code does not tell Bytebase
  that it showed the prompt or what the user answered, and other AI tools ignore the mark. So the
  prompt can never stand in for Bytebase's question, and Bytebase does not drop its question because
  of it.
- **With the mark, a skip does not make these two tools unattended.** Claude Code still prompts, and
  refuses the call where nobody can answer.
- **Recommended:** the tool list of a connection that skips the tool's action leaves the mark out.
  Claude Code's own settings then decide: its auto mode may still refuse, and a permission rule that
  allows the tool lets it run.

### Invariants

- **S1** A question is skipped only when every name it asks under is in all three sets at that call.
  A rollout's question also needs the user's request, and never skips a required approval.
- **S2** A skipped write passes every check a confirmed one passes.
- **S3** An answer to a signed form decides its call, whatever the sets say.
- **S4** Every write made on a skip is recorded as skipped, and no other write is.
- **S5** No MCP call can read or change the admin's list through settings, in any mode: MCP refuses
  its own access policy.
- **S6** Only the consent page adds a skip to a connection, and only one the person ticked there and
  the admin allows at that moment.

## The admin's list

### API and storage

The setting reuses the row enum of Customized, since a name is its row's name in lower case:

```proto
// v1.MCPSetting
// The capability rows whose confirmation a connection may skip. Empty means
// none may be skipped. Kept, with no effect, for a row the policy does not
// allow.
repeated Customized.Row skippable_confirmations = 5;
```

`store.MCPSetting` gains the same field as number 4.

- **Saving.** `UpdateSetting` takes the mask path `value.mcp.skippable_confirmations`, merged under
  the same lock as the other fields (`mergeMCPSetting`). It refuses a row that never asks, the one that
  always asks and unknown values, and drops duplicates. It is saved under any mode. Saving
  another field, or purging an allowed project, keeps it.
- **Reading.** `GetSetting` returns the stored list. Actuator info, which every signed-in member and
  every session reads, returns the ones in force: those whose row the policy and the connection
  allow. The consent page uses that.
- **Older servers.** The list only removes questions, so a server that drops it asks. It needs no
  stored value that older releases refuse.
- **A later release that splits a row** keeps a stored skip for both halves, as it keeps the row.

### The settings page

The access policy gains a third fold, **Confirmations**, after "What this policy allows" and
"Projects". It works as the Projects list does: **a list of removable tags, with no switch in front of
it** (Peter Zhu).

- **Folded,** it says "None can be skipped" or "2 of 15 can be skipped". It starts folded each time
  the editor opens, since the capability switches are what most admins come for.
- **Open, it starts with one sentence:** "AI tools ask the person before every action that needs
  confirming. Add an action to let people skip its confirmation in their own connection." With tags,
  it says that people can skip these and that every other action still asks.
- **"Add actions"** comes first, then a tag for each action, cut at the colon of a long label. Removing
  a tag moves focus to the next one.
- **The picker** has a search field and a checkbox for each action, under the three category names.
  Each action has a line for the risk that skipping it opens (Risk, below). At its end, "Always asks"
  names the action that cannot be added.
- **Only actions the policy allows are offered.** Under Customized the list follows the switches of
  "What this policy allows", and a choice for a row now off is kept and comes back with it. The fold
  is absent when no action that can be skipped is allowed, as in Disabled and Read-only.
- **The tags start from the stored list,** which Edit reads again. If that read fails, the fold asks
  for a reload in place of the tags, and a save leaves the list as it is. The server's report of what
  is in force cannot stand in for it, since it leaves out the choices kept for rows that are off.
- **The saved policy** shows the same fold and tags, without the controls, to everyone who can see the
  page. These are the actions in force, from actuator info, since not everyone may read the setting.

**Why no switch.** A switch is there when it says something the list cannot. "Allow all projects" does:
it covers later projects too, and an empty project list cannot be saved. Here an empty list is a valid
choice, and already means that every action asks.

Rejected: a switch for each action, or one table with the capabilities, which show every row to admins
who allow no skips; rows in place of tags, which take a line each for a risk the picker already showed;
a switch above a checklist, which adds a state the empty list already says; and grouping by the agent's
job, which hides the names the consent page shows.

## The consent page

One fold, **"Skip confirmations",** joins "Projects" and "Capabilities", between the two:

- **It lists only the actions the admin allows,** as checkboxes in the order of the settings page,
  each with its risk line. A person cannot ask for one the admin did not allow.
- **None is ticked,** at every sign-in, also when an earlier connection of the same AI tool had some.
  Nothing in the request can tick one, so an agent that opens the page cannot prepare it.
- **It starts folded,** since most people skip nothing. The right side says "None", or how many are
  ticked: "2 of 5".
- **Open, it starts with one sentence:** "This AI tool can do the actions you tick without
  asking you."
- **It is absent** when the admin allows none, and under Read only. A choice made before switching to
  Read only is kept on the page and comes back with Read and write, but is not posted.
- **The caution above the buttons does not change.** It is about AI tools that can't ask.

To change the choice later, the person signs in again.

Rejected: the tag list of the settings page. An admin picks a few from 15, where a person sees only
those few, so a checkbox shows every choice at once and takes one click. Also a third permission, "Read
and write, skip confirmations", which skips all the admin allows or none.

### What the grant stores

1. **The page posts the ticked names,** one `skip_confirmation` field each, as it posts the projects.
2. **`/authorize` stores those that the admin's list and the rows under the chosen permission allow,**
   read at that moment. It takes the names from the form's body only, never from the address. It
   refuses a name it does not know, and a failed read of the policy refuses the consent.
3. **The names move from the code to the refresh token,** and every refresh re-issues them unchanged.
   The access token carries them as a claim, as it does the grant's projects.
4. **They join `sessionFingerprint`,** so a session never runs on two approvals.

```proto
// store.OAuth2AuthorizationCodeConfig, as field 7, and
// store.OAuth2RefreshTokenConfig, as field 4.
repeated MCPSetting.Customized.Row skip_confirmations;
```

## What a skipped call records

- **Audit log.** Today an entry made over MCP says nothing about a confirmation. An admin who lets
  people skip has to tell an approval that a person confirmed from one nobody was asked about. So the
  MCP details of an entry gain one field, `confirmation`, set for a write that asks:

  | Value | On the page | Meaning |
  |---|---|---|
  | `CONFIRMED` | Confirmed in the AI tool | The AI tool accepted a form this server signed. That shows the tool answered, not that a person did |
  | `SKIPPED` | Skipped by this connection | Bytebase did not ask, because the connection skips it. For a rollout, the agent also said that the user asked for it |
  | `NOT_ASKED` | Not asked: this AI tool can't show the question | DML, DDL or a rollout ran in an AI tool without forms. The agent was told to ask in chat, and Bytebase cannot tell whether it did |

  - **Where it shows.** On the audit log page, as a line in the details that open from an entry's MCP
    badge, beside the client and the scope. There is no new column. In the audit API, as `confirmation`
    in the entry's `mcpDelegation` JSON (`MCPDelegation`, field 5). In the stdout stream, as
    `mcp_confirmation`, beside `mcp_scope`.
  - **Finding them.** The audit log page's search gains "Confirmation", so an admin can list every
    skipped call. The API's filter is `mcp_confirmation`.
  - **How it is set.** The entry records the decision that the write's own check used, not one that the
    request only carried. So it is unset on a read, and on a rollout that turned out to need no
    confirmation.
  - **Why all three values.** Claude Code and Codex log for each tool call whether a person or a setting
    decided it ([Claude Code](https://code.claude.com/docs/en/monitoring-usage#tool-decision-event),
    [Codex](https://developers.openai.com/codex/agent-approvals-security)), so an unasked call is a
    recorded fact there, not a missing one.
- **The issue's comment.** `decide_issue` opens its comment with "Decided over MCP; the decision was
  confirmed in the MCP client." A skipped one opens with "Decided over MCP; this connection skips
  confirming decisions, so Bytebase did not ask."

## Risk

A skip can weaken later checks. The settings page and the consent page say so under each action:

| Action | Line |
|---|---|
| Run DML and DDL statements | An agent can change data and schemas with no one asked, in a form or in chat. |
| Roll out database changes | An agent can roll out when it says the user asked, even a change nobody approved, where no approval is needed. |
| Approve or reject issues | An agent's approval can start the rollout. It can approve its own change or request, where the project allows it. |
| Request access grants and project roles | An agent gets access or a role at once, where no approval is needed. |
| Manage data access | An agent can give itself access to masked data. |
| Manage instances | An agent can delete an instance or change its connection. |
| Manage databases and database groups | An agent can move a database to where looser rules apply. |
| Manage projects | An agent can loosen a project's approval rules or delete the project. |
| Manage service accounts and workload identities | An agent can create a key that works outside MCP's limits. |
| Manage workspace settings | An agent can end every AI tool's connection, or stop the audit log's stdout stream. |
| Manage connected services | An agent can turn off the AI SQL review, or send a stored key to another server. |
| Manage users, groups and role assignments | An agent can give anyone a role, its own user included. |
| Create, edit and delete custom roles | An agent can add permissions to a role people already have. |
| Manage sign-in | An agent can change who can sign in, and how. |
| Manage policies for database changes | An agent can remove the review for its own changes. |

On Cloud, a line leaves out what Cloud refuses: both parts of the workspace settings line, and sending
a stored key.

An approval starts a rollout by itself where the environment rolls out automatically, over MCP as in
the console, and no form asks about that rollout. There, skipping `decide_issues` lets an agent run a
change with no one asked.

Each action still needs the user's own permission. What bounds the rest:

- **An agent cannot add a skip.** It can open the consent page by calling `reauthorize`, but only the
  person ticks the actions there (S6).
- **The admin's list takes effect at once,** for every connection.
- **A person who wants to take a skip away** signs in again without ticking it. The earlier approval
  keeps its skips until its refresh token expires or is revoked, and its last access token up to an
  hour more. Taking the action off the admin's list stops it at once.
- **Proposing off, direct writes skippable.** An agent that cannot file a change is told to ask the
  person before it writes directly, and today the form makes sure of it in AI tools that show forms.
  With `run_dml_ddl` skipped, only the text is left.
- **Instructions hidden in data.** An agent reads issue text and query results that others wrote. For
  a skipped action, no person sees what such text made it do.
- **Approving your own change.** The review workflow refuses an approval by the issue's creator
  unless the project allows self-approval, and one by whoever last changed the plan unless the
  project allows that too (`applyReviewAction`). An access or role request has no plan, so
  self-approval alone is enough there.

## Unattended agents

**What runs unattended.** Proposing a change asks nothing. An agent that approves needs
`decide_issues` skipped, and one that rolls out needs `roll_out_changes` skipped and the user's
instruction to roll out what is approved. Where the environment rolls out automatically, the approval
starts the rollout, and no agent has to.

**Who the agents sign in as.** Recommended: each agent role signs in as its own Bytebase user, so the
agent that approves is not the one that proposed, and the project keeps both self-approval settings
off. Agents that share a user need both settings on for a change, and then any one of them can carry
a change through alone. Each user signs in once; the refresh token keeps the connection.

**An issue that changes between the agent's review and its approval.** An edit to the SQL drops the
approvals and starts the approval flow again, over MCP as in the console (`Workflow.UpdatePlan`). An
approval sent after the new flow is ready counts toward it, even if the approver read the old SQL. The
form narrows that gap, since it shows the person the change as it stands then. A skipped decision has
the whole gap, as the console does. It is tracked for both in
[BYT-10869](https://linear.app/bytebase/issue/BYT-10869), and this pull request does not change it.

## Existing connections and rolling upgrades

| Case | Result |
|---|---|
| A connection made before this release | Its approval names no skips, so it asks. To skip, the person signs in again |
| An older replica serves a call | It ignores the list and the approval, and asks |
| An older replica serves the consent page's POST, the code exchange or a refresh | The new tokens carry no skips. The connection asks until the person signs in again |
| Downgrade | Every action asks |
| An older server saves the policy, or purges an allowed project | The list is dropped, and every action asks until an admin saves it again |

"Asks" here is what each release does without a skip: in a client without forms, DML, DDL and rollouts
still run, and the agent is only told to ask in chat.

An older replica never skips. While both serve, the same call can skip on one replica and ask on
another, so finish the upgrade before relying on skips.

## Decisions

Decided by Peter Zhu:

- An admin picks which confirmations may be skipped, in a list of tags like the allowed projects, with
  no switch in front of it.
- The person chooses on the consent page, only among the actions the admin allows. Setting skips in the
  connection's address is later work.
- With its confirmation skipped, a rollout the user asked for runs without a question. A rollout the
  agent starts on its own still asks. One that would bypass a required approval always asks. An
  environment that rolls out automatically needs no question.
- "Manage policies for data access" always asks for now.
- "Approve or reject issues" is one confirmation, for database changes, access requests and role
  requests. Requesting access is its own.
- The skips use the names of wider Read-write. Customized is built first.
- Admins on the Free plan may allow skips too, though that plan has no audit log.
- An approval of SQL that changed after it was read is a gap the console has too, tracked on its own.
- This enhancement is one pull request: this doc, the backend and the pages.

## Open questions

1. **How Bytebase knows that the user asked for a rollout.** The agent says so in the call, and saying
   nothing asks (recommended). Bytebase has no way to check it. The alternative is that a rollout the
   agent starts always asks.
2. **Claude Code's own prompt** on masking exemptions and access requests. Leave the mark out for a
   connection that skips the action (recommended), or keep it, so that neither can run unattended in
   Claude Code.
3. **The audit log's `confirmation`.** All three values (recommended), or `SKIPPED` only.
4. **The consent page's control.** Checkboxes in a fold (recommended), the tags of the settings page,
   or a third permission that skips all the admin allows.

## Scope

- **Protos.** `setting.proto` and `setting_service.proto`: the list. `oauth2.proto`: the names on the
  code and the refresh token. `audit_log.proto` and `audit_log_service.proto`: `confirmation`.
- **Setting.** `setting_service_mcp.go` and its converters; `actuator_service.go`.
- **Sign-in.** `backend/api/oauth2/`: `authorize.go`, `token.go`. `backend/api/auth`: the claim, and
  the skipped names of a call.
- **Calls.** `backend/api/mcp`: `server.go` (the fingerprint, the instructions, the mark),
  `tool_confirm.go` (the rule), `tool_rollout.go`, `tool_change.go` and `tool_administer.go`
  (`userAskedToRollOut`), and every tool that asks or says that the person confirms.
  `backend/api/auth/mcp_confirmation.go`: how a decision was reached.
- **Audit.** `backend/api/v1/audit.go`, `audit_log_service.go`, `backend/component/audit/audit.go`,
  `backend/store/audit_log.go`.
- **Pages.** `frontend/src/routes/workspace/mcp/`, `frontend/src/routes/auth/`,
  `frontend/src/components/AuditLogTable.tsx`, the locales.
- **Docs.** [mcp-capability-ladder.md](mcp-capability-ladder.md): what it says is confirmed first adds
  "unless the connection skips it", and approval is still required.
  [mcp-consent-layout.md](mcp-consent-layout.md): the new fold.

Not in this pull request:

- **The Terraform provider and the docs site,** each a change of its own. The docs site's says the
  same as the ladder, in the same release.
- **What an AI tool that cannot show the question should do.** Today DML, DDL and rollouts run, and the
  agent is only told to ask in chat, so there it can still start a rollout nobody asked for. Asking
  first and offering an issue instead belongs with confirming in Claude Desktop
  ([BYT-10624](https://linear.app/bytebase/issue/BYT-10624)). A connection that skips `run_dml_ddl` or
  `roll_out_changes` is the exception it has to keep.
- **Setting skips in the connection's address,** which comes with connection choices.
- **Revoking an earlier sign-in's tokens when the same AI tool signs in again.** It would end the
  skips of the earlier approval at once, but it changes every connection, so it is a change of its
  own.
- **Seeing a connection's skips after consent.** No page lists connections. The audit log shows each
  skipped call.

## Test plan

| Layer | What it proves |
|---|---|
| Rule, `backend/api/auth` | The skipped names over the three sets. The one that always asks never. A question under two names, with one or both skipped |
| Setting, `backend/api/v1` and `backend/store` | Round trip, refusals, and that saving another field, changing the mode or purging a project keeps the list. Actuator info returns the ones in force. MCP can neither read nor write it through settings |
| Sign-in, `backend/api/oauth2` | The grant stores the posted names that the list and the permission's rows allow, and nothing else: none under Read only, none the admin removed, and an unknown name is refused. The names reach the refresh token, every refresh and the access token |
| Tools, `backend/api/mcp` | For each name, with and without forms: skipped, it runs and says that Bytebase did not ask; with only the admin's list or the approval lacking it, it asks, and in a client without forms does what it does today; with its row off, it is refused. A decline wins over a skip. A digest that no longer matches is refused. A change too long for its form runs. A skipped rollout runs with `userAskedToRollOut` and is recorded as skipped, with and without forms. Without the flag it asks, or in a client without forms runs as not asked. When it would bypass a required approval, it asks or is refused either way. With `manage_service_accounts` skipped and `manage_users` not, a new workload identity gets its role unasked, and any other change of members asks |
| Agent text, `backend/api/mcp` | No text names a tool or action whose row is off, for a skipped action too. The instruction for a client without forms, with and without the skip, and the refusal after the skip is removed. The tools without Claude Code's mark only where their action is skipped |
| Audit, `backend/api/v1`, `backend/component/audit`, `backend/store` | Each value on the write's row only, in the API, the stdout stream and the filter |
| End to end, `backend/tests` | Two users: one proposes, the other's connection approves with no form, in a client without forms, and rolls it out on the user's instruction in an environment that does not roll out automatically, so that task runs start and their entry is `SKIPPED`. Removing a name from the admin's list makes the open session's next call ask, or be refused in a client without forms. With one shared user, each self-approval setting alone refuses the change |
| Components, `frontend` | The audit log's search by confirmation. The fold's counts and rows in each mode, the choice kept for a row that is off, the saved view, and that a failed read of the list shows no tags and saves nothing over it. The consent fold: absent when none is allowed, none ticked at the start, and what it posts as the permission changes |
| AI tools, by hand | A connection signs in with two skips ticked. Then the changed forms, results and refusals are read on screen in a real AI tool ([mcp-testing.md](../agents/mcp-testing.md)) |
