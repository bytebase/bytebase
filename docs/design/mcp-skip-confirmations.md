# MCP: skipping confirmations

Status: proposed · 2026-12-29 · [BYT-10559](https://linear.app/bytebase/issue/BYT-10559) · part of the
[MCP enhancement plan](https://github.com/bytebase/bytebase/pull/22430), pull request 4 · builds on
[wider Read-write](mcp-wider-read-write.md) and
[Customized mode](https://github.com/bytebase/bytebase/pull/22549), which merges first

Some MCP actions wait until the person confirms them in a form their AI tool shows. **An admin lists
the actions whose confirmation people may skip, none by default. A person names, in their
connection's address, the actions to skip for that connection, and approves them when they sign in.
A call skips its confirmation only when the admin's list, the call's address and the connection's
approval all name its action. Only the question goes away: everything else that decides the action
still applies, and the audit log records that Bytebase did not ask.**

This pull request adds the admin's setting, the option in the address and in sign-in, the check on
every call, the audit record, and the parts of the settings, Connect and consent pages. Mock-ups are
in the pull request description.

## Problem

A customer runs unattended agents: one proposes a database change, another reviews it, approves it,
rolls it out and checks the result. Each approval and each rollout waits for a person to answer a
form, and an AI tool that cannot show forms cannot approve at all. The way around it today is an
approval rule that needs no approver, which also removes the agent's review.

No setting changes when Bytebase asks. This enhancement adds one for every wait but the rollout's: a
person starts a rollout, over MCP as in the console, unless the environment rolls out automatically.

## Principle

A confirmation is not a limit: it checks that a person meant an action, and never adds access. So:

- **Skipping removes the question and nothing else.** The policy's mode and rows, the allowed
  projects, the user's permissions, the license, the project's approval rules and its self-approval
  settings decide a skipped call exactly as they decide a confirmed one.
- **The admin's list and the address are read on every call,** so removing an action from either
  takes effect on the next one. The approval changes only when the person signs in again.
- **An upgrade changes nothing by itself.** With no list saved and no option in the address, every
  action asks as today.

## The actions

Every request that asks does so under one or more of 16 names (`MCPAction` in
`backend/api/auth/mcp_action.go`). Each name is one capability row's, in lower case, so the rows, the
confirmations and the skips are one list. Skipping a name skips every question asked under it; the
[wider Read-write doc](mcp-wider-read-write.md) lists what each covers.

| Category | Names |
|---|---|
| Database access | `run_dml_ddl` |
| Changes and approvals | `decide_issues`, `request_access`, `manage_data_access` |
| Workspace administration | `manage_instances`, `manage_databases`, `manage_projects`, `manage_service_accounts`, `manage_workspace_settings`, `manage_connected_services`, `manage_users`, `manage_custom_roles`, `manage_sign_in`, `manage_change_policies` |
| Not skippable | `roll_out_changes`, `manage_data_policies` |

- **`roll_out_changes` always asks** (Peter Zhu). In the console a person clicks Run even after the
  approval, so an agent does not start a rollout unasked either. Only an environment that rolls out
  automatically starts one by itself, once the issue is approved.
- **`manage_data_policies` always asks** (Peter Zhu).
- **For both,** the settings page does not offer the name, the API refuses it in the list, and an
  address that names it skips nothing.
- **A request that asks under several names is skipped only when all of them are.** A change to the
  fallback approval rules needs both policy names, so it always asks.
- **A request that belongs to a row but asks nothing** is not affected.
- **An action added to a row by a later release** is skipped where the row's name already is. The
  rule for rows covers this: an action joins a row only when an admin who allows the row would allow
  it too. A new row's name is in no saved list or address, so it asks.

The database picker that `query_database` and `get_schema` show is a question, not a confirmation,
and is never skipped.

## The rule for one call

A name is skipped for a call when it is in all of these:

| Set | Who sets it | Read |
|---|---|---|
| The admin's list | A workspace admin, on the MCP settings page | Live, with the rest of the policy (`GetMCPSettings`) |
| The rows this connection may use | The policy and the connection's permission | The same read (`MCPAllowedRows`) |
| The address | The person, in the connection's address | From the call's own request URL |
| The approval | The person, at sign-in | From the access token, which the grant mints |

One function in `backend/api/auth` computes the skipped names, and leaves out the two that always ask.
A question that names no action is never skipped.

### Where a call skips

**A skipped confirmation runs the path of an accepted one, without the form.** A tool reaches its
question only after every check that comes before it, and the skip is decided there:

1. **The call answers a form this server signed.** The answer decides, a decline included. A skip
   never overrides it.
2. **Every name the question asks under is skipped.** The tool goes on as if the person had accepted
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
refusal names the tool to use, or the row that keeps that tool from working. Rollouts, in every tool
and in `call_api`, keep today's rules.

### What the agent reads

- **A skipped write's result** says that Bytebase did not ask, because this connection skips
  confirming the action. The general form's result says so in place of "The user confirmed".
- **Tool descriptions and refusals** that say the person confirms first now say "unless this
  connection skips it".
- **When the address names a skip that the admin allows but the approval lacks,** the form or the
  refusal adds that signing in again lets the connection skip it.
- **These texts keep Customized's rules R7 and R8.** None names a tool or an action whose row is off.
  With "Propose database changes" off, the refusal to propose still tells the agent not to write
  directly unless the user chooses to, whether or not `run_dml_ddl` is skipped.
- **A client without forms is told at connect to ask in chat** before a write query or a rollout
  (`askInChatInstructions`). For a connection that skips `run_dml_ddl`, the instruction covers
  rollouts only, and the session remembers that. If the skip ends while the session is open, the next
  write query is refused with "reconnect", because that agent was never told to ask.

**Claude Code's own prompt.** On `grant_masking_exemption` and `request_access_grant`, Claude Code first
shows a prompt of its own, because Bytebase marks those tools for it (`requiresUserInteraction` in
`backend/api/mcp/server.go`). Only after "Yes" does the call reach Bytebase, which then asks. With only
Bytebase's question skipped, an unattended agent would still stop at the first prompt. Recommended: the
tool list of a connection that skips the tool's action leaves the mark out. The user's own Claude Code
settings then decide whether it asks.

### Invariants

- **S1** A question is skipped only when every name it asks under is in all four sets at that call.
- **S2** A skipped write passes every check a confirmed one passes.
- **S3** An answer to a signed form decides its call, whatever the sets say.
- **S4** Every write made on a skip is recorded as skipped, and no other write is.
- **S5** No MCP call can read or change the admin's list through settings, in any mode: MCP refuses
  its own access policy.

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
  the same lock as the other fields (`mergeMCPSetting`). It refuses a row that never asks, the two that
  always ask and unknown values, and drops duplicates. It is saved under any mode. Saving
  another field, or purging an allowed project, keeps it.
- **Reading.** `GetSetting` returns the stored list. Actuator info, which every signed-in member and
  every session reads, returns the ones in force: those whose row the policy and the connection
  allow. The consent page and the Connect section use that.
- **Older servers.** The list only removes questions, so a server that drops it asks. It needs no
  stored value that older releases refuse.
- **A later release that splits a row** keeps a stored skip for both halves, as it keeps the row.

### The settings page

The access policy gains a third fold, **Confirmations**, after "What this policy allows" and
"Projects". It works as the Projects list does: **a list of removable tags, with no switch in front of
it** (Peter Zhu).

- **Folded,** it says "None can be skipped" or "2 of 14 can be skipped". It starts folded each time
  the editor opens, since the capability switches are what most admins come for.
- **Open, it starts with one sentence:** "AI tools ask the person before every action that needs
  confirming. Add an action to let people skip its confirmation in their own connection." With tags,
  it says that people can skip these and that every other action still asks.
- **"Add actions"** comes first, then a tag for each action, cut at the colon of a long label. Removing
  a tag moves focus to the next one.
- **The picker** has a search field and a checkbox for each action, under the three category names.
  Each action has a line for the risk that skipping it opens (Risk, below). At its end, "Always asks"
  names the actions that cannot be added.
- **Only actions the policy allows are offered.** Under Customized the list follows the switches of
  "What this policy allows", and a choice for a row now off is kept and comes back with it. The fold
  is absent when no action that can be skipped is allowed, as in Disabled and Read-only.
- **The tags start from the stored list,** which Edit reads again. If that read fails, the fold asks
  for a reload in place of the tags, and a save leaves the list as it is. The server's report of what
  is in force cannot stand in for it, since it leaves out the choices kept for rows that are off.
- **The saved policy** shows the same fold and tags, without the controls, to everyone who can see the
  page.

**Why no switch.** A switch is there when it says something the list cannot. "Allow all projects" does:
it covers later projects too, and an empty project list cannot be saved. Here an empty list is a valid
choice, and already means that every action asks.

Rejected: a switch for each action, or one table with the capabilities, which show every row to admins
who allow no skips; rows in place of tags, which take a line each for a risk the picker already showed;
a switch above a checklist, which adds a state the empty list already says; and grouping by the agent's
job, which hides the names people put in their connection.

## The connection's address

### The option

```
https://bytebase.example.com/mcp?skip_confirmations=decide_issues,manage_instances
```

- **Names,** comma-separated, in any order. Duplicates are ignored.
- **No option** means every action asks.
- **At sign-in, these refuse it, with an error that names the problem:** no value, a name that is not
  one of the 16, an option this server does not know, or an option given twice. So a typo shows when
  the connection is set up. A known name that the admin does not allow is not an error: it skips
  nothing.
- **On a call,** the same parser reads the address, and one it cannot read skips nothing.

Refusing an address with no value is a recommendation. The plan has it mean every action the admin
allows. With 14 broad names, the address should say what it skips.

Skipping is the first option an address can carry. Connection choices adds a permission and projects
later. One parser in `backend/api/oauth2` reads every option, for sign-in and for calls. Each option
defines its syntax, what the consent page shows for it, and that the narrower of the address and the
approval applies.

### How it reaches the approval

Sign-in starts from the 401 that `/mcp` returns. Today nothing of the address survives it: the 401
names one fixed metadata address (`buildResourceMetadataURL`), and `/authorize` and the token
endpoint refuse a resource with a query (`validateResource`, `checkConsentedResource`). So the
resource carries the options:

1. **401.** For a request whose URL carries a query, the metadata address carries the same query.
2. **Metadata.** The document's `resource` is `<base>/mcp` with that query, spelled exactly as the
   request spelled it. RFC 9728 has the client check that `resource` is identical to the address it
   used, so the server never re-encodes it.
3. **`/authorize`.** The client sends that `resource`. The server splits it into the plain resource
   and the options, and refuses what the parser refuses, when the request arrives and again on the
   consent POST. The consent page gets the parsed names, and posts `resource` back with its query, so
   an older replica refuses the POST rather than store an approval without the skips.
4. **Consent.** The page posts the names it showed. The server stores the posted names that the
   address, the admin's list read at that moment, and the rows under the chosen permission all
   allow. A failed read of the policy refuses the consent.
5. **Token.** The token endpoint compares only the plain part of `resource` with the grant's. The
   names move from the code to the refresh token, and each refresh re-issues them unchanged. The
   access token carries them as a claim, as it does the grant's projects.

The grant stores them beside its scope and projects:

```proto
// store.OAuth2AuthorizationCodeConfig, as field 7, and
// store.OAuth2RefreshTokenConfig, as field 4.
repeated MCPSetting.Customized.Row skip_confirmations;
```

The stored resource, and so the token's audience, stays `<base>/mcp`.

**What an AI tool must do:** send the address with its query on every request, and take `resource`
from the metadata. This is not yet tested in any AI tool. It is the first thing to build, because the
rest depends on it, and each tool the Connect section lists is tested in this pull request. A tool
that drops the query gets a consent page without the row and a connection that asks as before.
Claude Desktop connects through `@bytebase/bytebase-mcp`, which drops the query until it has a
release.

Alternative: put the names in `scope`, which some clients take from the 401. Scopes are the
permission's vocabulary, and connection choices' projects do not fit in them.

### How each call reads the address

A tool handler runs with the context of the session's first request, and `liveRequestMetadata`
overlays what later requests change. `authMiddleware` sets a header with the options it parsed from
each request's URL, replacing any the client sent. `liveRequestMetadata` always overlays it, so a
missing or empty value means no skips, never the first request's. The approval's names join
`sessionFingerprint`, so a session never runs on two approvals.

## The consent page

One fold joins "Projects" and "Capabilities", above them:

- **"Skipped confirmations",** with the number at the right ("2 actions"). Unlike the others it
  starts open, so the actions are named without a click. It lists their labels and one line:
  "Bytebase won't ask you before these."
- **It shows the result only:** the names this connection will skip. One the admin does not allow is
  left out, with no note. It is absent when there is none, and under Read only, and follows the
  permission as the person changes it.
- **No skip goes unnamed.** Every skip is an allowed row, and the page offers no Allow access when the
  policy allows a row it cannot name.
- **The page cannot change them.** The person edits the address and signs in again.
- **The caution above the buttons does not change.** It is about AI tools that can't ask.

**S6** The names the fold shows when Allow access is pressed are the names the grant stores, less any
the admin removed meanwhile.

## The Connect section

A first step, **"Choose options (optional)"**, comes before "Add Bytebase to your AI tool". It holds
one fold, "Skip confirmations":

- **A checkbox for each action the admin allows,** none ticked, with the line "Your admin chose which
  actions are listed." A checkbox because the person picks items for one address.
- **A ticked action adds its name to the address** in every tool's command, entry or install link.
  Commands quote the address, since a shell reads `?` as a wildcard.
- **The step is hidden when the admin allows none.**
- **Claude Desktop's tab** says "Claude Desktop can't skip confirmations yet." until the package
  release.

## What a skipped call records

- **Audit log.** `MCPDelegation` gains `confirmation = 5`, an enum on the row of a write that asks:

  | Value | Meaning |
  |---|---|
  | `CONFIRMED` | The AI tool accepted a form this server signed. That shows the tool answered, not that a person did |
  | `SKIPPED` | The connection skips it |
  | `NOT_ASKED` | DML, DDL or a rollout ran without Bytebase asking, in an AI tool that cannot show forms. The agent was told to ask in chat, and Bytebase cannot tell whether it did |

  It is unset on every other row, such as a read. A tool attaches a decision only after it knows that
  the write asks, in clients without forms too, so the decision a request carries is what the row
  records. Like the other MCP fields, it reaches the audit API, the stdout stream and the audit log
  page's MCP details, and a filter, `mcp_confirmation`, lists every skipped call.
- **The issue's comment.** `decide_issue` opens its comment with "Decided over MCP; the decision was
  confirmed in the MCP client." A skipped one opens with "Decided over MCP; this connection skips
  confirming decisions, so Bytebase did not ask."

## Risk

An admin can allow skips that weaken later checks. The picker on the settings page says so under each action:

| Action | Line |
|---|---|
| Run DML and DDL statements | An agent can change data and schemas with no one asked, in a form or in chat. |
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

- **An agent cannot add a skip the person did not approve.** It can edit the address, but a name the
  approval lacks does nothing until the person signs in again, and the consent page then names every
  skip without a click. An agent can make that page appear, by editing the address and calling
  `reauthorize`, so the person has to read it.
- **The admin's list takes effect at once,** for every connection.
- **A person who wants to take a skip away for good** signs in again with a narrower address. The
  earlier approval keeps its skips until its refresh token expires or is revoked.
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

**What runs unattended.** Proposing a change asks nothing, and an agent that approves needs
`decide_issues`. The rollout then starts by itself where the environment rolls out automatically.
Elsewhere a person starts it, in the form or in the console. So a team whose agents carry a change all
the way sets those environments to roll out automatically, and the approval is the last check.

**Who the agents sign in as.** Recommended: each agent role signs in as its own Bytebase user, so the
agent that approves is not the one that proposed, and the project keeps both self-approval settings
off. Agents that share a user need both settings on for a change, and then any one of them can carry
a change through alone. Each user signs in once; the refresh token keeps the connection.

**An issue that changes between the agent's review and its approval.** An edit to the SQL drops the
approvals and starts the approval flow again, over MCP as in the console (`Workflow.UpdatePlan`). An
approval sent while the new flow is being worked out is refused. One sent after it counts toward the
new flow, even if the approver last read the old SQL. The form closes that gap, since the decision is
bound to the issue the person saw. A skipped one would be bound only to the issue as `decide_issue`
reads it in the same call. Recommended:
`decide_issue` takes `issueUpdateTime`, the issue's `updateTime` as the agent reviewed it, and
refuses the decision when the issue has changed since. It is optional when the person is asked, and
required when the decision is skipped. Every edit of a plan's statements moves that time, and
`GetIssue` returns it.

## Existing connections and rolling upgrades

| Case | Result |
|---|---|
| A connection made before this release | Its approval names no skips, so it asks. To skip, the person adds the option and signs in again |
| An older replica serves a call | It ignores the list, the address and the approval, and asks |
| An older replica serves the metadata | Its `resource` lacks the query. An AI tool that checks it stops the sign-in, and a retry reaches a new replica. One that does not check gets a connection with no skips |
| An older replica serves the consent POST, the code exchange or a refresh that names a `resource` with options | It refuses (`invalid_target`). A retry reaches a new replica, or the person signs in again |
| An older replica serves a code exchange or a refresh that names no `resource` | The new tokens lose the skips. An open session ends, and the next one asks until the person signs in again |
| Downgrade | A connection whose tool sends `resource` with options fails its next refresh, until the person removes the option and signs in again. Others ask |
| An older server saves the policy, or purges an allowed project | The list is dropped, and every action asks until an admin saves it again |

No mixed state skips a confirmation. Finish the upgrade before relying on skips.

Protocol 2026-07-28 changes nothing here: the address is on every request in both versions, and its
handler needs the same header overlay.

## Decisions

Decided by Peter Zhu:

- An admin picks which confirmations may be skipped, in a list of tags like the allowed projects, with
  no switch in front of it.
- "Roll out database changes" always asks: an agent does not start a rollout unasked, unless the
  environment rolls out automatically. "Manage policies for data access" always asks for now.
- A person sets skips per connection, in the connection's address.
- The consent page shows the result only: not what the address set, and not what the admin ruled
  out. Skipped confirmations sit in a row that folds.
- "Approve or reject issues" is one confirmation, for database changes, access requests and role
  requests. Requesting access is its own.
- The skips use the names of wider Read-write. Customized is built first.
- This enhancement is one pull request: this doc, the backend and the pages.

## Open questions

1. **Where a person chooses skips.** Today's decision is the connection's address. The alternative is a
   checkbox for each action on the consent page, none ticked. Recommended: the consent page now, and
   the address with connection choices. It needs no change to how sign-in carries the address, no
   Connect step and no release of `@bytebase/bytebase-mcp`, and it works in an AI tool that drops the
   address's options. It gives up the consent page showing only the result, and taking a skip away
   without signing in again. The design above follows today's decision until this is answered.
2. **An address with no names,** if the address stays. Refuse it (recommended), or read it as every
   action the admin allows at sign-in.
3. **The issue binding.** `issueUpdateTime` on `decide_issue`, required when skipped (recommended), or
   the console's rule alone.
4. **Claude Code's own prompt** on masking exemptions and access requests. Drop it for a connection
   that skips the action (recommended), or keep it, so that an unattended agent can make neither.
5. **The audit log's `confirmation`,** with `NOT_ASKED` for AI tools that can't show the question
   (recommended), or with skipped calls only.
6. **Plans without the audit log.** Such a workspace cannot see its skipped calls. Let its admin allow
   skips (recommended, since its writes over MCP are unlisted today too), or offer the list only with
   the audit log.

## Scope

- **Protos.** `setting.proto` and `setting_service.proto`: the list. `oauth2.proto`: the names on the
  code and the refresh token. `audit_log.proto` and `audit_log_service.proto`: `confirmation`.
- **Setting.** `setting_service_mcp.go` and its converters; `actuator_service.go`.
- **Sign-in.** `backend/api/oauth2/`: the option parser, `discovery.go`, `resource.go`,
  `authorize.go`, `token.go`. `backend/api/auth`: the claim, and the skipped names of a call.
- **Calls.** `backend/api/mcp`: `server.go` (the 401, the header, the overlay, the fingerprint, the
  instructions), `tool_confirm.go` (the rule), and every tool that asks or says that the person
  confirms. `backend/api/auth/mcp_confirmation.go`: how a decision was reached.
- **Audit.** `backend/api/v1/audit.go`, `audit_log_service.go`, `backend/component/audit/audit.go`,
  `backend/store/audit_log.go`.
- **Pages.** `frontend/src/routes/workspace/mcp/`, `frontend/src/routes/auth/`,
  `frontend/src/components/AuditLogTable.tsx`, the locales.
- **Docs.** [mcp-capability-ladder.md](mcp-capability-ladder.md): what it says is confirmed first adds
  "unless the connection skips it", and approval is still required.
  [mcp-consent-layout.md](mcp-consent-layout.md) and
  [mcp-connect-ai-tool.md](mcp-connect-ai-tool.md): the new fold and step.

Not in this pull request:

- **The Terraform provider and the docs site,** each a change of its own. The docs site's says the
  same as the ladder, in the same release.
- **`@bytebase/bytebase-mcp`,** which needs a release that passes the address's query.
- **What an AI tool that cannot show the question should do.** Today DML, DDL and rollouts run, and the
  agent is only told to ask in chat, so there a rollout can still start unasked. Asking first and offering an issue instead belongs with confirming
  in Claude Desktop ([BYT-10624](https://linear.app/bytebase/issue/BYT-10624)). A connection that skips
  `run_dml_ddl` is the exception it has to keep.
- **Connection choices,** which reuses the option parser and the resource.
- **Revoking an earlier sign-in's tokens when the same AI tool signs in again.** It would end the
  skips of the earlier approval at once, but it changes every connection, so it is a change of its
  own.
- **Seeing a connection's skips after consent.** No page lists connections. The audit log shows each
  skipped call.

## Test plan

| Layer | What it proves |
|---|---|
| Rule, `backend/api/auth` | The skipped names over the four sets. The two that always ask never. A question under two names, with one or both skipped |
| Option parser, `backend/api/oauth2` | Names, duplicates, no option, no value, an unknown name or option, and an option given twice: refused at sign-in, no skips on a call |
| Setting, `backend/api/v1` and `backend/store` | Round trip, refusals, and that saving another field, changing the mode or purging a project keeps the list. Actuator info returns the ones in force. MCP can neither read nor write it through settings |
| Sign-in, `backend/api/oauth2` and `backend/api/mcp` | The 401 and the metadata repeat the query exactly. The grant stores what the page showed and nothing wider. The names reach the refresh token, every refresh and the access token. The audience stays plain |
| Tools, `backend/api/mcp` | For each name, with and without forms: skipped, it runs and says that Bytebase did not ask; with any one set lacking it, it asks or is refused. A decline wins over a skip. A digest that no longer matches is refused. A change too long for its form runs. A rollout asks, whatever the sets say. With `manage_service_accounts` skipped and `manage_users` not, a new workload identity gets its role unasked, and any other change of members asks. A header the client sends is replaced, and a later request without the option skips nothing |
| Agent text, `backend/api/mcp` | No text names a tool or action whose row is off, for a skipped action too. The instruction for a client without forms, with and without the skip, and the refusal after the skip is removed. The tools without Claude Code's mark only where their action is skipped |
| Audit, `backend/api/v1`, `backend/component/audit`, `backend/store` | Each value on the write's row only, in the API, the stdout stream and the filter |
| End to end, `backend/tests` | Two users: one proposes, the other's connection approves with no form, in a client without forms, and the change runs where the environment rolls out automatically and waits where it does not. Removing a name from the admin's list, or from the address, makes the open session's next call ask, or be refused in a client without forms. With one shared user, each self-approval setting alone refuses the change |
| Components, `frontend` | The fold's counts and rows in each mode, the choice kept for a row that is off, the saved view, and that a failed read of the list shows no tags and saves nothing over it. The Connect step's address in every tab. The consent fold as the permission changes, and the names it posts |
| AI tools, by hand | Each tool the Connect section lists signs in with the option, and the consent page shows the fold. Then the changed forms, results and refusals are read on screen in a real AI tool ([mcp-testing.md](../agents/mcp-testing.md)) |
