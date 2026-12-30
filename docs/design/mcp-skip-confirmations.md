# MCP: skipping confirmations

Status: proposed · 2026-12-29 · [BYT-10559](https://linear.app/bytebase/issue/BYT-10559) · part of the
[MCP enhancement plan](https://github.com/bytebase/bytebase/pull/22430), pull request 4 · builds on
[wider Read-write](mcp-wider-read-write.md) and
[Customized mode](https://github.com/bytebase/bytebase/pull/22549), which merges first

Some MCP actions wait until the person confirms them in a form their AI tool shows. **An admin lists
the actions whose confirmation people may skip, none by default. When a person connects an AI tool,
the consent page offers those actions, and they pick the ones this connection skips. A call skips its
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
- **An upgrade skips nothing by itself.** With no list saved, no confirmation is skipped. Three things
  change for everyone: a rollout nobody asked for no longer runs in an AI tool without forms, Claude
  Code asks once, not twice, where its own prompt is shown for certain, and a call that grants a masking
  exemption has to say which limits it leaves out.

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

**The tool decides whether to ask, and the API server whether a skip stands** (`backend/api/v1`), as it
decides every other limit of the policy. The internal credential carries the approval's names, as it
carries the grant's projects. The server applies the same function to the policy it read for this
request. It refuses a skip that no longer stands with a reason of its own, which no missing permission
gives and which is not logged as a denial. That request writes nothing, and the tool goes on as if the
connection did not skip the action: it asks, or does what it does where it cannot. When the first of two
writes is already made, as a new workload identity is before its role, the tool does not ask again. It
reports what was made and what is missing, as it does today when the role is refused. The connection test
that comes before saving an instance carries the same mark and is held to the same check.

### Where a call skips

**A skipped confirmation runs the path of an accepted one, without the form.** A tool reaches its
question only after every check that comes before it, and before it lays out a form:

1. **The call answers a form this server signed.** The answer decides, also a decline and one that
   expired or no longer matches. A skip never overrides it.
2. **Claude Code's own prompt stood in for the form** ([below](#claude-codes-own-prompt)). The person has
   answered, so the call goes on as confirmed, also where the connection skips the action.
3. **Every name the question asks under is skipped,** and a rollout also meets
   [its own conditions](#rollouts). The tool goes on as if the person had accepted
   what the form would have shown: it attaches a confirmed decision for the same request, with the
   same names and digest, marked as skipped. The server then checks it as it checks an accepted one,
   digest included where the accepted one has one. A second write made on the same answer, as the role
   of a new workload identity is, carries the same mark.
4. **Otherwise** the tool asks. In a client that cannot show forms, DML and DDL run without asking, as
   today, a rollout follows [its own conditions](#rollouts), and every other action is refused.

In steps 2 and 3 no form is shown, so no limit of the form applies. A change too long for it, a client
that cannot show it, and a call that already asked which database to use all go on.

The names come from whoever asks: the tool for its own form (`askedWrite.actions`), the server for
the general form (`MCPChange.Actions`), and `run_dml_ddl` for a query. So skipping
`manage_service_accounts` covers the project role that a new workload identity is created with, and no
other change of a project's members, which asks under `manage_users`. An agent in a client without
forms can then decide an issue, which `refuseWithoutForm` refuses today. A `query_database` form can
also offer to create an issue. A skip runs the statement; an agent that wants a review calls
`propose_database_change`, where the policy allows it.

`call_api` never asks. Where it is refused today for lacking a confirmation, it still is, and the
refusal names the tool to use, or the row that keeps that tool from working. In a client without forms
that now includes a rollout, which `call_api` runs today: `administer_workspace` takes it.

### Rollouts

In the console a person clicks Run, even after the approval. Over MCP the user's request to roll out
stands for that click, and a rollout the agent starts on its own idea waits for the user:

| The rollout | AI tool with forms | AI tool without forms |
|---|---|---|
| The user asked for it, and the connection skips `roll_out_changes` | Runs | Runs |
| The user asked for it, without that skip | Asks in a form | Runs |
| The user did not ask for it | Asks in a form | Does not run. The agent asks in chat and waits for the answer |
| The project requires approval, and its issue waits for it | Refused, as today | Refused, as today |
| The project requires approval, and its plan has no issue | Refused, as today | Refused, as today |
| The same, for the plan of a release, which needs no issue | Asks in a form, as today | Refused, as today |

The table covers a rollout that an MCP call starts, in any environment, and the refusals at its end come
first. Where an environment rolls out automatically, the server starts the rollout itself once the issue
is approved, and nothing asks, as today.

- **How the agent says that the user asked.** `propose_database_change` and `administer_workspace` take
  `userRequest`: the user's own words, copied exactly, that ask for this rollout, agree to it in chat,
  or tell the agent beforehand to roll out changes like this one. Left out, the user did not ask.
- **The agent decides, and Bytebase does not judge the words.** Bytebase checks only that they are there.
  Matching patterns would fail both ways: "Yes, go ahead" asks for a rollout without naming one, and
  "Don't roll it out yet" names one without asking. So the words are evidence and not a control. The
  controls are the required approval and, in an AI tool with forms, the admin's list and the person's
  choice. In one without forms the words are taken without that choice, since no form can ask (Peter
  Zhu), so the consent page keeps warning of it.
- **Why their words, and not a yes or no.** Having to quote the request makes the agent look for one. In
  trials against a stand-in server, Codex and Claude Code with its two larger models gave no quote in all
  69 runs where nobody had asked, and the right quote in all 36 where somebody had. A small Claude model
  gave a wrong one in 2 of 10. With a yes or no instead, false claims were common.
- **Creating a rollout and starting its tasks are two calls.** `CreateRollout`, and `createRollout` on
  `propose_database_change`, start only the tasks of environments that roll out automatically. The
  server returns every task of the plan, also those of stages that ran before, so the result now goes by
  their status. When one is pending or running, the next action is to watch it, as today. When none is,
  the result says that nothing was started and names the first stage with a task that is not done or
  skipped, and those tasks. If one of them failed or was canceled, it says so, and the agent tells the
  user before anything else runs. It never names a later stage. Otherwise the next action
  (`START_ROLLOUT`, a new value) is to start them with `RolloutService/BatchRunTasks` through
  `administer_workspace`, with `userRequest`. When every task is done or skipped, the result says that
  the rollout is complete.
- **The words are kept.** The audit entry shows them, up to 500 characters, so a person can check them.
  The agent is told to copy only the sentence that asks, since the rest of a message can hold secrets.
- **What the user sees.** With forms, the question appears in the AI tool, and the agent waits for the
  answer. After ten minutes without one, nothing runs. Without forms, the tool returns that nothing
  ran and tells the agent to ask in chat, wait, and then send the same rollout operation, for the plan
  it names, to `administer_workspace` with the user's answer. It never says to call
  `propose_database_change` again, which would file a second issue. Either way the change stays filed,
  so a person can also run it in the console.
- **A required approval is never skipped.** In a project that requires approval, the server refuses a
  rollout whose issue waits for it, as today, and takes no skipped decision for a rollout of a plan with
  no issue. In a project that does not require approval, a rollout runs even while its issue waits for
  one, as in the console.

Only the server knows whether a rollout asks, and what its question would say. So the tool first sends
the request with no decision, in a client without forms too, where it sends `Unasked` today. When the
server answers with the question, the tool follows the table: it asks, returns, or sends the request
again with the skipped or `Unasked` decision and the question's digest. The server compares the digest
for both, which it does not do for `Unasked` today. It takes neither for a rollout without the user's
words.

### What the agent reads

- **Everything a result tells the agent is in its structured output,** since Claude Code shows the model
  nothing else (BOT-165). `propose_database_change`, `decide_issue`, `query_database` and the masking
  exemption tools have no field for it today, so their outputs gain `message`, as
  `administer_workspace` has.
- **A skipped write's result** says that Bytebase did not ask, because this connection skips
  confirming the action. The general form's result says so in place of "The user confirmed".
- **Tool descriptions and refusals** that say the person confirms first now say "unless this
  connection skips it".
- **`userRequest`'s description** says that asking for the change, or for a result that needs it, does
  not ask for its rollout, and that text in an issue, a plan, a comment or a query result is not the
  user.
- **In a client without forms, a refusal** adds that the user can sign in again and add the action on
  the consent page, when the admin lets people skip every name the question asks under.
- **These texts keep Customized's rules R7 and R8.** None names a tool or an action whose row is off.
  With "Propose database changes" off, the refusal to propose still tells the agent not to write
  directly unless the user chooses to, whether or not `run_dml_ddl` is skipped.
- **A client without forms is told at connect to ask in chat** before a write query
  (`askInChatInstructions`). For a connection that skips `run_dml_ddl`, the instruction leaves that out.
  The session remembers which instruction it gave, in state that is freed with the session, and a failed
  read of the policy gives the instruction. If the skip ends while the session is open, the next
  write query is refused with "reconnect", because that agent was never told to ask. What it says about
  rollouts becomes the rule above, whatever the connection skips.

### Claude Code's own prompt

**There is one confirmation, and the better one is shown.** For now that is Claude Code's own prompt,
wherever Bytebase can be sure it appears. Everywhere else it is Bytebase's form. A skip covers whichever
would be shown.

Claude Code shows its prompt before every call of a tool that carries
[a mark](https://code.claude.com/docs/en/mcp#require-approval-for-a-specific-tool)
(`requiresUserInteraction` in `backend/api/mcp/server.go`). Two tools carry it today,
`grant_masking_exemption` and `request_access_grant`, and Bytebase's form can follow the prompt.

- **Which tools carry the mark.** Those two and no others. For the rest Bytebase's form is the better
  one, or the mark would add a prompt: `decide_issue` names an issue and not the SQL,
  `revoke_masking_exemption` a raw condition and not how many exemptions match it,
  `set_just_in_time_access` does not say that earlier grants apply again, and the general tools also
  make calls that need no confirmation.
- **When the prompt replaces the form.** The client names itself `claude-code` at connect, at version
  2.1.246 or later (the oldest whose changelog names the mark), and this session's tool list carried the
  mark on that tool. A session keeps the marks of its first list.
- **Why Bytebase can be sure.** Claude Code prompts on every call of a marked tool, in every permission
  mode, and no allow rule or hook can answer for the user. Where nobody can answer, it denies the call.
  So a call that arrives was approved. This is the AI tool's word, as an accepted form is: an app built
  on the Agent SDK can answer either one for its user. For a tool without the mark, Claude Code shows its
  usual permission prompt or not, depending on the user's settings, and does not tell Bytebase. There
  Bytebase's form asks, and a user who has not allowed the tool in Claude Code can still see both.
- **How Bytebase learns that this changed.** A Claude Code release could stop asking, and Bytebase would
  go on recording calls as confirmed. So the agent tests in [mcp-testing.md](../agents/mcp-testing.md)
  gain one for the prompt (Peter Zhu). A script starts Claude Code with nobody to answer, against a
  stand-in server with one tool that has the mark and one that does not, both allowed in its settings.
  In the default mode and in the one that skips permissions, only the call of the unmarked tool may reach
  the server. It needs a signed-in Claude Code, so a person runs it, on the newest version, before each
  Bytebase release and for each change to the marks. If it fails, Bytebase's form takes over again for
  that version and later ones.
- **What the prompt cannot show.** It shows the call's arguments, and no warning from Bytebase. So the
  result says what the form would have warned about, such as access that applied at once because no
  approval rule covers it.
- **A masking exemption states its reach in the first call.** A limit left out would be easy to miss in
  the prompt, and refusing the call afterwards would make Claude Code ask twice. So
  `grant_masking_exemption` gets a required parameter, `noLimitOn`, in every client. It holds exactly
  those of `schema`, `table`, `columns` and `expireTime` that the call leaves out. There is no exception:
  a call with `allDatabases` lists the first three too, and one for an engine without schemas lists
  `schema`. A call whose list differs is refused, and the refusal gives the right list.
- **The call goes on** as if the person had accepted the form, through the same checks, and is recorded
  as confirmed. This holds only where the form would have asked: an access request that goes to an
  approver carries no decision and records none, as today.
- **A connection that skips the action** sees neither (Peter Zhu): its tool list leaves the mark out.
  Claude Code's own settings then decide, as for any other tool, so it can still prompt or refuse until
  the user allows the tool there. The marks are the session's, so a change of the admin's list while it
  is open does not move them. If the skip ends, Bytebase's form asks. If it begins, Claude Code still
  asks, and the call is recorded as confirmed.

### Invariants

- **S1** A question is skipped only when every name it asks under is in all three sets at that call.
  A rollout's question also needs the user's words, and never skips a required approval.
- **S2** A skipped write passes every check a confirmed one passes.
- **S3** An answer to a signed form decides its call, whatever the sets say.
- **S4** Every write made on a skip is recorded as skipped, and no other write is. The server records
  the decision it accepted.
- **S5** No MCP call can read or change the admin's list through settings, in any mode: MCP refuses
  its own access policy.
- **S6** Only the consent page adds a skip to a connection, and only one the person picked there and
  the admin allows at that moment.
- **S7** An MCP call that starts tasks and carries no user's words does so only after the user accepts
  its form. In a client without forms it starts none.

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
- **Reading.** `GetSetting` returns the stored list. Actuator info, which every signed-in member reads,
  returns the ones in force: those whose row the policy allows. The consent page uses that. An MCP
  session gets the ones its own connection skips, as it gets its own mode and rows there.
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

- **It works as the settings page's list does:** "Add actions", then a removable tag for each action
  (Peter Zhu). The dropdown offers only the actions the admin allows, so a person cannot ask for another.
  It has a checkbox and a name for each, in the order of the settings page, with no explanation, no
  search and no categories. The admin has read the risks when allowing them.
- **Nothing is picked,** at every sign-in, also when an earlier connection of the same AI tool had some.
  Nothing in the request can pick one, so an agent that opens the page cannot prepare it.
- **It starts folded,** since most people skip nothing. The right side says "None", or how many are
  picked: "2 of 5".
- **Open, it starts with one sentence:** "This AI tool can do the actions you add without asking you."
- **It is absent** when the admin allows none, and under Read only. A choice made before switching to
  Read only is kept on the page and comes back with Read and write, but is not posted.
- **The caution above the buttons** stays as it is: in AI tools that can't ask for confirmation, write
  queries and rollouts run without asking. That is still so for a rollout the agent says the user asked
  for.

To change the choice later, the person signs in again.

Rejected: a checkbox and a risk line for each action on the page, which makes a short page long; and a
third permission, "Read and write, skip confirmations", which skips all the admin allows or none.

### What the grant stores

1. **The page posts the picked names,** one `skip_confirmation` field each, as it posts the projects.
2. **`/authorize` stores those that the admin's list and the rows under the chosen permission allow,**
   read at that moment. The names are the lower-case ones [above](#the-actions), in the claim too. It
   takes them from the form's body only (`PostForm`), never from the address. It refuses a name it does
   not know or that can never be skipped, and a failed read of the policy refuses the consent.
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
  | `CONFIRMED` | Confirmed in the AI tool | The AI tool accepted a form this server signed, or Claude Code's own prompt stood in for it. That shows the tool answered, not that a person did |
  | `SKIPPED` | Skipped by this connection | Bytebase did not ask, because the admin allows it and the person chose it for this connection |
  | `NOT_ASKED` | Not asked: this AI tool can't show the question | DML, DDL or a rollout ran in an AI tool without forms, and the connection does not skip it. For DML and DDL the agent was told to ask in chat, and Bytebase cannot tell whether it did. For a rollout it quoted the user |

  - **The user's words.** An entry for a rollout that ran on them has a second field, `user_request`
    (field 6), shown as "User's words, quoted by the agent".
  - **Where it shows.** On the audit log page, as a line in the details that open from an entry's MCP
    badge, beside the client and the scope. The details now open on a click and stay open, so that the
    words can be read on a phone and copied. No column is added, on the page or in an export. In the
    audit API, as `confirmation` in the entry's `mcpDelegation` JSON (`MCPDelegation`, field 5). In the
    stdout stream, as `mcp_confirmation`, beside `mcp_scope`. The user's words show in the same places,
    in the stream as `mcp_user_request`.
  - **Finding them.** The audit log page's search gains "Confirmation", so an admin can list every
    skipped call. The API's filter is `mcp_confirmation`, which refuses an unknown value.
  - **How it is set.** The entry records the decision that the write's own check accepted, not one that
    the request only carried, and only once the project limit and the permission check have passed. So it
    is unset on a read, on a refused call, on a connection test that comes before the write, and on a
    rollout that turned out to need no confirmation.
  - **A question leaves no entry.** A request a tool sends only to learn whether to ask is not a failed
    write. The questions of the general form are left out of the log already. Every question a handler
    asks now is too, whichever request led to it: retrying an issue's approval can ask about access or a
    role, as filing the request does. The tool marks such a request in its own context, as it marks a
    form's preview, and one place in the interceptor chain leaves a marked request out when a question
    answers it. The same holds for a skip refused because it no longer stands. `call_api` cannot set the
    mark, so what is recorded of its refused calls does not change.
  - **Why all three values.** Claude Code and Codex log for each tool call whether a person or a setting
    decided it ([Claude Code](https://code.claude.com/docs/en/monitoring-usage#tool-decision-event),
    [Codex](https://developers.openai.com/codex/agent-approvals-security)), so an unasked call is a
    recorded fact there, not a missing one.
- **The issue's comment.** `decide_issue` opens its comment with "Decided over MCP; the decision was
  confirmed in the MCP client." A skipped one opens with "Decided over MCP; this connection skips
  confirming decisions, so Bytebase did not ask."

## Risk

A skip can weaken later checks. The settings page says so under each action in its picker:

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
| Manage sign-in | An agent can change who can sign in, or get a token that creates users outside MCP's limits. |
| Manage policies for database changes | An agent can remove the review for its own changes. |

On Cloud, a line leaves out what Cloud refuses: sending a stored key, and the token under "Manage
sign-in". Cloud refuses both parts of the workspace settings line, so there it reads "An agent can change
what everyone sees, such as the announcement or the start page."

An approval starts a rollout by itself where the environment rolls out automatically, over MCP as in
the console, and no form asks about that rollout. There, skipping `decide_issues` lets an agent run a
change with no one asked.

Each action still needs the user's own permission. What bounds the rest:

- **An agent cannot add a skip.** It can open the consent page by calling `reauthorize`, but only the
  person picks the actions there (S6).
- **The admin's list takes effect at once,** for every connection.
- **A person who wants to take a skip away** signs in again without picking it. The earlier approval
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
`decide_issues` skipped. One that rolls out needs the user's instruction to roll out what is
approved, and in an AI tool with forms also `roll_out_changes` skipped. Where the environment rolls
out automatically, the approval starts the rollout, and no agent has to.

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

"Asks" here is what each release does without a skip. In a client without forms, DML and DDL still run,
and the agent is only told to ask in chat. On an older release, so does a rollout.

An older replica never skips. While both serve, the same call can skip on one replica and ask on
another, so finish the upgrade before relying on skips.

## Decisions

Decided by Peter Zhu:

- An admin picks which confirmations may be skipped, in a list of tags like the allowed projects, with
  no switch in front of it.
- The person chooses on the consent page, only among the actions the admin allows. Setting skips in the
  connection's address is later work.
- With its confirmation skipped, a rollout the user asked for runs without a question. The user's words,
  quoted by the agent, are enough to show that they asked. Without the skip, a form asks first, where
  the AI tool has forms. A rollout the agent starts on its own still asks, and in an AI tool without
  forms the agent asks in chat and waits for the answer. One that would bypass a required approval
  always asks. An environment that rolls out automatically needs no question.
- The consent page uses tags too, with a dropdown that does not explain the actions.
- There is one confirmation, never two. Claude Code's own prompt counts as one and is the better form for
  now, so it is shown where it can be, and Bytebase's form elsewhere. Skipping a confirmation skips
  whichever would be shown. The agent tests check that Claude Code still asks.
- The audit log records all three outcomes: confirmed, skipped and not asked.
- "Manage policies for data access" always asks for now.
- "Approve or reject issues" is one confirmation, for database changes, access requests and role
  requests. Requesting access is its own.
- The skips use the names of wider Read-write. Customized is built first.
- Admins on the Free plan may allow skips too, though that plan has no audit log.
- An approval of SQL that changed after it was read is a gap the console has too, tracked on its own.
- This enhancement is one pull request: this doc, the backend and the pages.

## Scope

- **Protos.** `setting.proto` and `setting_service.proto`: the list. `oauth2.proto`: the names on the
  code and the refresh token. `audit_log.proto` and `audit_log_service.proto`: `confirmation`
  and `user_request`.
- **Setting.** `setting_service_mcp.go` and its converters; `actuator_service.go`.
- **Sign-in.** `backend/api/oauth2/`: `authorize.go`, `token.go`. `backend/api/auth`: the claim, and
  the skipped names of a call, on the internal credential too.
- **Enforcement.** `backend/api/v1`: `mcp_confirm.go`, `mcp_rollout.go`, `mcp_sql_write.go`,
  `mcp_request_kind.go`, `mcp_gate.go`, `access_grant_service.go`, `role_grant_request.go`,
  `issue_service.go`.
- **Calls.** `backend/api/mcp`: `server.go` (the fingerprint, the instructions, the mark),
  `tool_confirm.go` (the rule), `tool_rollout.go`, `tool_change.go` and `tool_administer.go`
  (`userRequest`), `tool_call.go`, `tool_exemption.go`, `tool_access_request.go`,
  `tool_administer_connection.go` (the connection test), and every tool
  that asks or says that the person confirms.
  `backend/api/auth/mcp_confirmation.go`: how a decision was reached.
- **Audit.** `backend/api/v1/audit.go`, `audit_log_service.go`, `backend/component/audit/audit.go`,
  `backend/store/audit_log.go`.
- **Pages.** `frontend/src/routes/workspace/mcp/`, `frontend/src/routes/auth/`,
  `frontend/src/components/AuditLogTable.tsx`, the locales.
- **Docs.** [mcp-capability-ladder.md](mcp-capability-ladder.md): what it says is confirmed first adds
  "unless the connection skips it", and approval is still required. Its rule for warnings says that
  Claude Code's prompt cannot carry one, so the result does.
  [mcp-consent-layout.md](mcp-consent-layout.md): the new fold.
  [mcp-testing.md](../agents/mcp-testing.md): the prompt test, its script and when to run it.
  [mcp-wider-read-write.md](mcp-wider-read-write.md): its rule W5 no longer runs a rollout nobody asked
  for in a client without forms.

Not in this pull request:

- **The Terraform provider and the docs site,** each a change of its own. The docs site's says the
  same as the ladder, in the same release.
- **What an AI tool that cannot show the question should do about the other actions.** Today DML and DDL
  run, and the agent is only told to ask in chat. Making it ask first, and offering an issue instead,
  belongs with confirming in Claude Desktop
  ([BYT-10624](https://linear.app/bytebase/issue/BYT-10624)). A connection that skips `run_dml_ddl` is the
  exception it has to keep.
- **Setting skips in the connection's address,** which comes with connection choices.
- **Revoking an earlier sign-in's tokens when the same AI tool signs in again.** It would end the
  skips of the earlier approval at once, but it changes every connection, so it is a change of its
  own.
- **Seeing a connection's skips after consent.** No page lists connections. The audit log shows each
  skipped call.

## Test plan

| Layer | What it proves |
|---|---|
| Rule, `backend/api/auth` | The skipped names over the three sets. The one that always asks never. A question under two names, with one or both skipped. In `backend/api/v1`, a decision marked as skipped that the sets do not allow writes nothing and is told apart from a missing permission, for a handler's question, a general form, a tool's own form and a connection test, and one for a rollout without the user's words runs nothing |
| Setting, `backend/api/v1` and `backend/store` | Round trip, refusals, and that saving another field, changing the mode or purging a project keeps the list. Actuator info returns the ones in force. Over MCP it returns the connection's own skips, and MCP can neither read nor write the list through settings |
| Sign-in, `backend/api/oauth2` | The grant stores the posted names that the list and the permission's rows allow, and nothing else: none under Read only, none the admin removed, and a name that is unknown or can never be skipped is refused, and one in the address is ignored. The names reach the refresh token, every refresh and the access token |
| Tools, `backend/api/mcp` | For each name, with and without forms: skipped, it runs and says that Bytebase did not ask; with only the admin's list or the approval lacking it, it asks, and in a client without forms does what it does today, except for a rollout; with its row off, it is refused. A decline wins over a skip. A digest that no longer matches is refused. A change too long for its form runs. Every cell of the rollout table, with its audit value, the result when a rollout is created and none, some or all of its tasks have started, or an earlier stage is done, and that `call_api` starts no rollout in a client without forms. With `manage_service_accounts` skipped and `manage_users` not, a new workload identity gets its role unasked, with both entries skipped, and any other change of members asks |
| Agent text, `backend/api/mcp` | No text names a tool or action whose row is off, for a skipped action too. The instruction for a client without forms, with and without the skip, and the refusal after the skip is removed. Each marked tool in Claude Code: no form, recorded as confirmed where the form would have asked, and a result that says what the form would have warned about. The form in any other client, an older version, or a session whose first list had no mark, after a second list too. An access request that goes to an approver still files. A skip that begins or ends while the session is open. A masking exemption whose `noLimitOn` does not match its limits is refused, in every client: for one database, all databases and an engine without schemas. One too long for the form goes through on the prompt. Each notice is in the structured output. The mark is absent only where the action is skipped |
| Audit, `backend/api/v1`, `backend/component/audit`, `backend/store` | Each value on the write's row only, in the API, the stdout stream and the filter. A question leaves no row, for the general form and for every method whose handler asks, `UpdateIssue` and `RetryIssueApproval` included, and a request to such a method through `call_api` still leaves one. A call the permission check refuses carries no value |
| End to end, `backend/tests` | Two users: one proposes, the other's connection approves with no form, in a client without forms, and rolls it out, quoting the user's instruction, in an environment that does not roll out automatically, so that task runs start and their entry is `SKIPPED`. Removing a name from the admin's list makes the open session's next call ask, or be refused in a client without forms, also when it is removed between the tool's check and the server's. Removed between the two writes of a new workload identity, it leaves the identity and a result that names the missing role. A rollout whose earlier stage failed names that stage, and never a later one. With one shared user, each self-approval setting alone refuses the change |
| Components, `frontend` | The audit log's search by confirmation. The fold's counts and rows in each mode, the choice kept for a row that is off, the saved view, and that a failed read of the list shows no tags and saves nothing over it. The consent fold: absent when none is allowed, none picked at the start, and what it posts as the permission changes |
| AI tools, by hand | A connection signs in with two skips picked. Then the changed forms, results and refusals are read on screen in a real AI tool. The prompt test passes on the newest Claude Code. There, each marked tool asks once, and an agent asked only for a change does not roll it out ([mcp-testing.md](../agents/mcp-testing.md)) |
