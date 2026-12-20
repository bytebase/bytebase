# MCP: skipping confirmations

Status: proposed · 2026-12-20 · [BYT-10559](https://linear.app/bytebase/issue/BYT-10559) · part of the
[MCP enhancement plan](https://github.com/bytebase/bytebase/pull/22430), pull request 4

Some MCP actions wait until the person confirms them in a form their AI tool shows. **An admin lists
the actions whose confirmation people may skip, none by default. A person names, in their
connection's address, the actions to skip for that connection, and approves them when they sign in.
A call skips its confirmation only when the admin's list, the call's address and the connection's
approval all name its action. Only the question goes away: everything else that decides the action
still applies, and the audit log records that no one was asked.**

This pull request adds the admin's setting, connection options in the address and in sign-in, the
check on every call, the audit record, the settings page, the Connect option and the consent page's
row. Mock-ups are in the pull request description.

## Problem

A customer runs unattended agents: one proposes a database change, another reviews it, approves it,
rolls it out and checks the result. Each approval waits for a person to answer a form, and an AI tool
that cannot show forms cannot approve at all (`refuseWithoutForm` in
`backend/api/mcp/tool_confirm.go`). The way around it today is an approval rule that needs no
approver, which also removes the agent's review.

No setting changes when Bytebase asks. Each confirming tool asks every time it would make its write,
and the gate serves the write only with the confirmation the tool attaches (`refuseUnconfirmed` in
`backend/api/v1/mcp_gate.go`, `mcpWriteConfirmed` in `backend/api/v1/mcp_sql_write.go`).

## Principle

The plan's rules hold here. A confirmation is not a limit: it checks that a person meant an action,
and never adds access. So:

- **Skipping removes the question and nothing else.** The workspace mode, the allowed projects, the
  user's permissions, the license, the project's approval rules and its self-approval setting decide
  a skipped call exactly as they decide a confirmed one.
- **Each of the three parties can only take a skip away.** The admin's list, the address and the
  approval are each read when the call is made, and removing an action from any of them makes the next
  call ask.
- **An upgrade changes nothing by itself.** With no list saved and no option in the address, every
  action asks as today. Every mixed state during an upgrade asks.

## The actions that ask

Every write a tool asks about implements `confirmableWrite` in `backend/api/mcp/tool_confirm.go`.
There are eight, which match the plan's list. Each gets a stable name, used in the setting, in the
address and in the audit log. The names are part of the API and never change.

| Name | Label | Tool and write | Category |
|---|---|---|---|
| `run_dml_ddl` | Run DML and DDL statements | `query_database`, a statement Bytebase cannot show is a read (`runConfirmation`) | Database access |
| `decide_issues` | Approve or reject issues | `decide_issue` (`issueDecision`) | Changes and approvals |
| `change_masking_exemptions` | Grant or revoke masking exemptions | `grant_masking_exemption`, `revoke_masking_exemption` (`exemptionWrite`) | Changes and approvals |
| `add_instances` | Add instances | `administer_workspace`, `CreateInstance` (`instanceCreation`) | Workspace administration |
| `create_workload_identities` | Create workload identities | `administer_workspace`, `CreateWorkloadIdentity` and its role grant (`identityCreation`) | Workspace administration |
| `set_just_in_time_access` | Turn just-in-time access on or off | `set_just_in_time_access` (`justInTimeChange`) | Workspace administration |
| `change_approval_rules` | Change approval rules | `administer_workspace`, `UpdateSetting` (`approvalRulesChange`) | Workspace administration |
| `change_masking_rules` | Change masking rules | `administer_workspace`, `UpdatePolicy` (`maskingRulesChange`) | Workspace administration |

The categories are the plan's three names, mapped from the capability rows each write belongs to in
[mcp-capability-ladder.md](mcp-capability-ladder.md): Databases to Database access, Changes and
access to Changes and approvals, Workspace and Policies to Workspace administration. Approving and
rejecting share a name, as do granting and revoking: each pair is one tool and one form today.

When the client cannot show a form, `run_dml_ddl` runs without asking and the other seven are
refused with a link to the console. That stays true for every action that is not skipped.

The database picker that `query_database` and `get_schema` show (`tool_resolve.go`) is a question,
not a confirmation, and is never skipped.

**Rule.** `confirmableWrite` gains a method that returns the write's name. An action is skippable
only through that name, so a confirming write added later has no name in any saved list or address
until someone adds one, and asks until then. A test holds the table above and the set of types that
implement `confirmableWrite` to each other.

## The rule for one call

A call skips its confirmation when its action is in all three:

| Set | Who sets it | Read |
|---|---|---|
| The admin's list | A workspace admin, on the MCP settings page | Live, on every call (`GetMCPSettingsUncached`) |
| The address | The person, in the connection's address | From the call's own request URL |
| The approval | The person, at sign-in, on the consent page | From the access token, which the grant mints |

**Where it sits.** One function in `backend/api/mcp/tool_confirm.go` decides, per call and per
write, between three outcomes, in this order:

1. **The call answers a form this server signed.** The answer is acted on as today, including a
   decline. A skip never overrides what the person answered.
2. **The action is skipped.** The tool runs the same reads and builds the same digest it would show,
   holds the write against the license and the ceiling (`checkBeforeAsking`), then makes the write
   with a confirmed decision marked as skipped. The handler checks the decision as it checks a
   confirmed one: `query_database` sends the statement's digest, `decide_issue` the issue's update
   time from the same call, and the administration tools the stored value they read.
3. **Otherwise** the tool asks as today, or, in a client that cannot show forms, does what it does
   today.

`refuseWithoutForm` asks the same function, so a skipped action is not refused for lacking a form.
The admin's list is read in the same settings read as the ceiling check, so the two cannot disagree.

**What the agent gets.** The result of a skipped write is the result of a confirmed one, with one
added sentence: the person was not asked because this connection skips confirming that action. An AI
tool that cannot show forms gets the same result as one that can.

**Invariants.**

- **S1** A call skips only an action that all three sets name when that call is made.
- **S2** A skipped write passes every check a confirmed write passes, in the same order; the gate
  serves it only with a decision naming its procedure and resource, as today.
- **S3** An answer to a signed form decides its call, whatever the sets say.
- **S4** Every write that relied on a skip is recorded as skipped, and no other write is.
- **S5** No MCP call can change the admin's list. `UpdateSetting` over MCP serves the approval rules
  only (`updatedSettingName` in `mcp_gate.go`), and `GetSetting` does not serve the MCP setting.

## The admin's list

### API (`v1.MCPSetting`)

```proto
message MCPSetting {
  Capability capability = 1;
  ProjectScope project_scope = 2;          // from pull request 2
  repeated string allowed_projects = 3;    // from pull request 2

  // An action that asks the person to confirm it over MCP.
  enum Confirmation {
    CONFIRMATION_UNSPECIFIED = 0;
    RUN_DML_DDL = 1;
    DECIDE_ISSUES = 2;
    CHANGE_MASKING_EXEMPTIONS = 3;
    ADD_INSTANCES = 4;
    CREATE_WORKLOAD_IDENTITIES = 5;
    SET_JUST_IN_TIME_ACCESS = 6;
    CHANGE_APPROVAL_RULES = 7;
    CHANGE_MASKING_RULES = 8;
  }

  // The actions whose confirmation a connection may skip. Empty means every
  // action asks.
  repeated Confirmation skippable_confirmations = 4;
}
```

The address name is the enum value in lower case. `UpdateSetting` takes the mask path
`value.mcp.skippable_confirmations` and merges it onto the setting in force, as pull request 2 does
for its fields, in the same locked transaction. `CONFIRMATION_UNSPECIFIED` and unknown values are
refused, and duplicates dropped. The list is saved whatever the mode; the mode decides what it does
(below). An empty list is the switch turned off.

`GetSetting` returns the list to whoever may read settings. Actuator info returns it too: the consent
page and the Connect section need it, every signed-in member reads actuator info, and the list names
no resource.

### Storage and rolling upgrades

`store.MCPSetting` gains the same repeated enum as field 3, beside the project limit, outside it.
Unlike the project list, this field only widens: a server that discards it asks for every
confirmation, which is today's behavior. So it needs no stored value that older releases refuse.

### The settings page

Under the mode on the access policy, a "Confirmations" part:

- **A line that says why they exist:** "As an extra guardrail, some risky actions wait until the
  person confirms them in their AI tool, such as running DML, approving an issue, or changing masking
  rules."
- **A switch, "Allow skipping confirmations",** off by default, with the line under it saying what
  the state means. Turning it on shows the checklist with nothing ticked. Turning it off and saving
  clears the list. A switch that is on with nothing ticked cannot be saved, as an empty project list
  cannot.
- **The checklist,** the eight actions under the three categories, each with its label and, where a
  skip opens a real risk, one line saying what (Risk, below).
- **A sentence above the checklist** counting what it means, among the actions the mode allows:
  "People can skip confirming 2 actions. The other 6 always ask."
- **An action the mode does not allow is disabled, with its tick kept.** When the mode allows none,
  as Disabled and Read-only do, the part is hidden and a save keeps the stored list. Customized,
  later, disables only some.
- **View mode** shows one line under the mode: "Confirmations: always ask", or "People can skip
  confirming:" followed by the labels.

Recommended over two alternatives the plan gives: an add button and a table, like allowed projects,
which hides eight short rows behind a pop-up; and a menu beside each action ("Always ask" or "Person
can skip"), which needs no switch but shows all eight rows to admins who never allow skipping.

## The connection's address

### The option

```
https://bytebase.example.com/mcp?skip_confirmations=decide_issues,run_dml_ddl
```

- **Names.** A comma-separated list of the names above, in any order. Duplicates are ignored.
- **No value** (`skip_confirmations` or `skip_confirmations=`) means every action the admin's list
  holds when the person signs in. The approval stores those names, so an action the admin adds later,
  or one a later release adds, keeps asking until the person signs in again. The Connect section
  always writes names; the bare form is for addresses written by hand.
- **No option** means every action asks.
- **At sign-in, a name or an option this server does not know, a repeated option, or a malformed
  value refuses the sign-in,** with an error that names it, so a typo shows when the connection is
  set up. On a call, the address is read by the same parser, and anything it cannot read skips
  nothing for that call. A call is never refused for its address.

### Connection options

The address can carry options, and the sign-in carries them to the approval. Skipping
confirmations is the first; connection choices (plan pull request 11) adds a permission and
projects. Each option defines:

| Part | For `skip_confirmations` |
|---|---|
| Its query key and value syntax | Above |
| What the consent page shows for it | The "Skip confirmations" row |
| What the approval stores | The names shown, never "all" |
| How the call's address and the approval combine | The narrower: names in both |
| Its value when the call's address cannot be read | No skips |

One parser in `backend/api/oauth2` reads every option, for sign-in and for calls, and one message
holds them on the grant:

```proto
// store.OAuth2ConnectionOptions, on OAuth2AuthorizationCodeConfig and
// OAuth2RefreshTokenConfig.
message OAuth2ConnectionOptions {
  repeated MCPSetting.Confirmation skip_confirmations = 1;
}
```

### How the option reaches the approval

Sign-in starts from the 401 that `/mcp` returns, and today nothing of the address survives it:
the 401 names one fixed metadata address (`buildResourceMetadataURL` in `backend/api/mcp/server.go`),
and `/authorize` refuses a resource with a query (`validateResource` in
`backend/api/oauth2/resource.go`). The design carries the options in the resource:

1. **401.** For a request whose URL carries options, the metadata address carries the same query:
   `/.well-known/oauth-protected-resource/mcp?skip_confirmations=…`.
2. **Metadata.** The document's `resource` is `<base>/mcp` with that query, re-encoded in a fixed
   order. RFC 9728 has the client check that `resource` names the address it used, so the echo keeps
   that check passing.
3. **`/authorize`.** The client sends that `resource`. The server splits it into the plain resource
   and the options, refuses what the parser refuses, and forwards both to the consent page.
4. **Consent.** The page shows the result (below) and posts the names it showed. The server stores,
   on the authorization code, the names posted that the resource's options, the admin's list read at
   that moment and the chosen permission all allow. It never stores a name the page did not show. A
   failed read of the admin's list refuses the consent with a message to try again.
5. **Token.** The token endpoint accepts a `resource` with options and compares only its plain part
   with the grant's; the grant decides the options, as it decides the scope. The options move from the
   code to the refresh token and are re-issued unchanged by each refresh. The access token carries them
   as a claim, `mcp_options`.

The stored resource, and so the token's audience, stays `<base>/mcp`.

**What a client must do.** Send the address with its query on every request, and take `resource` from
the metadata. The MCP TypeScript SDK's resource selection takes the metadata's `resource`, so its
clients are expected to carry the options; each client the Connect section lists is tested in this
pull request. A client that drops the query at sign-in gets a consent page without the row and an
approval with no skips: it asks as before. Claude Desktop connects through `@bytebase/bytebase-mcp`,
which drops the query until a package release.

Alternative: put the options in `scope` (`mcp:skip:decide_issues`), which clients take from the 401's
`scope` parameter. Scopes are the permission's vocabulary, refreshes resend them, and connection
choices' project IDs do not fit in them.

### How each call reads the address

A tool handler runs with the context of the session's first request, and `liveRequestMetadata` in
`server.go` overlays only headers from later requests. `authMiddleware` already rewrites the caller's
address into a header it sets itself. It does the same with the options parsed from the request URL,
into a header it always sets or deletes, so no client can send it; `liveRequestMetadata` overlays them
onto each call. The approval's options come from the access token. The session's fingerprint
(`sessionFingerprint`) gains them, so a session never runs on two approvals' options.

## The consent page

[mcp-consent-layout.md](mcp-consent-layout.md) (pull request 6) makes the page short. This pull
request adds one row to its body, after "What this allows" and before "Full list":

- **"Skip confirmations"**, a row that folds. It starts open, so the actions are named without a
  click; folded, it shows their number ("2 actions"). Opened, it lists their labels and one line:
  "<AI tool> won't ask you before these."
- **It shows the result only:** the address's names that the admin's list holds and the chosen
  permission allows. A name the admin does not allow is left out, with no note. Under Read only the
  row is absent, and it follows the permission choice as the person changes it.
- **It is absent when nothing is skipped.** Nothing else on the page mentions skips, and the page
  cannot change them. To change them, the person edits the address and signs in again.
- **The write caution does not change.** It already says that clients that can't ask for
  confirmation run write queries without asking, which holds with or without skips.

Invariant **S6**: the names the row shows when Allow access is pressed are the names the grant
stores, less any the admin removed in between.

## The Connect section

The Connect section ([mcp-connect-ai-tool.md](mcp-connect-ai-tool.md)) gains a first step, "Choose
options (optional)", with one option for now:

- **"Skip confirmations"**, a row that folds, with a checkbox for each action the admin's list holds
  and the mode allows, none ticked, and "Only actions your admin allows are listed." under them.
- **Each ticked action adds its name to the address** in every tool's command or entry, with the
  added part highlighted.
- **The step is hidden when the admin allows none.**
- **Claude Desktop's entry** has no address to put the option in until the package release, and its
  tab says "Claude Desktop can't skip confirmations yet."

Connection choices later adds Read only and projects to the same step.

## What a skipped call records

- **Audit log.** `MCPDelegation` gains `confirmation`, an enum: `CONFIRMED` when a person accepted
  the form, `SKIPPED` when the connection skips the action, `NOT_ASKED` when `query_database` ran a
  write without asking because the client cannot show forms. It is set only on the row of the write
  the decision allowed, and is unset on every other row. The audit log page shows it in the MCP
  tooltip. The audit row is the write's own (`ApproveIssue`, `Query`, `UpdatePolicy` and so on), with
  the method, the resource and the MCP client, as today.
- **The issue's comment.** `decide_issue` opens its comment with "Decided over MCP; the decision was
  confirmed in the MCP client." A skipped decision opens with "Decided over MCP; this connection skips
  confirming issue decisions, so no one was asked." Anyone reading the issue sees it.
- **The result** says the person was not asked (above).

## Risk

No action is held back, so an admin can allow skips that weaken later checks. The checklist says so
beside each action where it does:

| Action | Line beside it |
|---|---|
| Run DML and DDL statements | AI tools that can't show a confirmation already run these without asking. |
| Approve or reject issues | Where a project allows self-approval, an agent can approve its own change. |
| Grant or revoke masking exemptions | An agent can give itself access to masked data. |
| Create workload identities | An agent can create an identity that rolls out changes without approval. |
| Change approval rules | An agent can remove the review for its own changes. |
| Change masking rules | An agent can unmask data for everyone. |

Each still needs the person's own permission for the write. Two things bound the rest:

- **An agent cannot widen its own skips.** It can edit the address, but a name the approval does not
  hold does nothing until the person signs in again, and the consent page then names every skipped
  action without a click. It cannot change the admin's list (S5).
- **Self-approval.** The review workflow refuses an approval by the issue's creator, or by whoever
  last changed its plan, unless the project allows self-approval
  (`backend/component/review/workflow.go`). Where it does, an agent can propose, approve and roll out
  its own change.

## Unattended agents

**Who the agents sign in as.** Recommended: each agent role signs in as its own Bytebase user, so the
agent that approves is not the one that proposed, and the project keeps self-approval off. If the
proposing and approving agents share a user, the project must allow self-approval, and then any one
of them can carry a change through alone. Each user signs in once; the refresh token keeps the
connection.

**An issue that changes between the agent's review and its approval.** With a form, the decision is
bound to the issue the person saw (`MCPConfirmedDecision.IssueUpdateTime`). A skipped decision is
bound to the issue as `decide_issue` reads it in the same call, so a change between that read and the
approval is refused, but a change between the agent's earlier review and the call is not seen.
Recommended: `decide_issue` takes an optional `issueUpdateTime`, the issue's `updateTime` as the agent
reviewed it. When given, the decision is refused if the issue has changed since, in both paths. When
the decision would be skipped and it is missing, the tool refuses and asks for it. Alternative: bind
only to the read in the same call, which leaves the window open.

## Existing connections and rolling upgrades

| Case | Result |
|---|---|
| A connection made before this release | Its approval names no skips, so it asks as today. To skip, the person adds the option and signs in again |
| A replica on an older release serves a call | It ignores the list, the address and the claim, and asks as today |
| An older replica serves the metadata or `/authorize` | Its metadata drops the query, so the approval names no skips; or it refuses the resource with a query, and the person signs in again |
| An older replica refreshes a token | It re-issues the refresh token without the options (`token.go` rebuilds the config from resource and scope), so the connection asks until the person signs in again |
| A server that predates the list saves the MCP setting | The list is dropped, and every action asks until an admin saves it again |
| Downgrade | Every action asks |

Every mixed state asks, so none needs a guard. Finish the upgrade before relying on skips.

## Protocol 2026-07-28

Nothing here depends on it. The address is on every request in both versions, and the second
handler (plan pull request 7) must apply the same header overlay to its requests, which its design
doc lists.

## Decisions

Decided by Peter Zhu in the plan:

- An admin picks which confirmations may be skipped from a list of every action that asks. No action
  is fixed as always asking.
- A person sets skips per connection, in the connection's address. The consent page shows the
  result.
- The consent page shows the result only: not what the address set, and not what the admin ruled
  out. Skipped confirmations sit in a row that folds, like projects and the full list.
- The category names are Database access, Changes and approvals, Workspace administration.
- This enhancement is one pull request: this doc, the backend and the pages.

## Open questions

Each has a recommendation above.

1. **The bare option.** Accept `skip_confirmations` with no value as every action the admin allows at
   sign-in (recommended, as the plan describes), or refuse it so every address names its actions.
2. **The issue binding.** Add `issueUpdateTime` to `decide_issue` and require it for a skipped
   decision (recommended), or bind only to the read in the same call.
3. **The audit value `NOT_ASKED`** for `query_database` in a client without forms. Recommended, since
   the field would otherwise read as if every unmarked write was confirmed.
4. **The workload identity line** in the Risk table, which the plan's mock does not have.

## Scope

One pull request, with this doc first.

- **Protos.** `proto/v1/v1/setting_service.proto` and `proto/store/store/setting.proto`: the enum and
  the list. `proto/store/store/oauth2.proto`: `OAuth2ConnectionOptions` on the code and the refresh
  token. `proto/store/store/audit_log.proto` and `proto/v1/v1/audit_log_service.proto`: the
  `confirmation` field.
- **Setting.** `backend/store/setting_mcp.go`, `backend/api/v1/setting_service_mcp.go` and the
  converter: the field, the mask path, validation and the merge. `actuator_service.go`: the list.
- **Sign-in.** `backend/api/oauth2/`: the option parser; `discovery.go` echoes the options;
  `resource.go` splits the resource; `authorize.go` forwards and stores; `token.go` carries the
  options and accepts a resource with them; `backend/api/auth` mints the claim.
- **Calls.** `backend/api/mcp/server.go`: the 401's metadata address, the header, the overlay, the
  fingerprint. `tool_confirm.go`: the decision of "The rule for one call" and the names on every
  `confirmableWrite`. Each confirming tool calls it: `tool_query.go`, `tool_decide.go`,
  `tool_exemption.go`, `tool_jit.go`, `tool_administer*.go`. `backend/api/auth/mcp_confirmation.go`:
  the decision records how it was confirmed. `backend/api/v1/audit.go`: the audit field.
- **Pages.** `frontend/src/routes/workspace/mcp/MCPAccessPolicySection.tsx` and a confirmations field
  beside it; `MCPConnectSection.tsx`; the consent page's row in `frontend/src/routes/auth/`;
  `frontend/src/components/AuditLogTable.tsx`; the locales.
- **Docs.** [mcp-capability-ladder.md](mcp-capability-ladder.md): the rows that say each write is
  confirmed say "unless the connection skips it".

Not in this pull request:

- **The Terraform provider and the docs site,** each a change of its own.
- **`@bytebase/bytebase-mcp`,** which needs a release that passes the address's query.
- **Connection choices,** which reuses the connection options for a permission and projects.
- **Seeing a connection's skips after consent.** No page lists connections; the audit log shows each
  skipped call.

## Test plan

Tests sit in the package that owns the logic.

| Layer | What | Where |
|---|---|---|
| Names | The table matches every `confirmableWrite` type and every enum value | `backend/api/mcp` |
| Option parser | Names, duplicates, the bare form, no option, an unknown name or key, a repeated option and a malformed value, each at sign-in (refused) and on a call (no skips) | `backend/api/oauth2` |
| Setting | Round trip, refusals, merge keeps the other MCP fields, actuator info has the list, an MCP session cannot read or write it | `backend/api/v1`, `backend/store` |
| Sign-in | The 401 and the metadata echo the options; `/authorize` refuses what the parser refuses; consent stores posted ∩ address ∩ list ∩ permission, never "all", and refuses on a failed list read; the code's options reach the refresh token, every refresh and the access token; the audience stays plain; a token request with options passes | `backend/api/oauth2`, `backend/api/mcp` |
| The rule | For each action, the truth table of the three sets plus a client with and without forms: skipped only when all three name it; an answer to a signed form wins over a skip, a decline included; a skipped write refused by the license, the ceiling, the projects or RBAC is refused as a confirmed one is; a header sent by the client is overwritten | `backend/api/mcp` |
| Live reads | Removing an action from the admin's list, or from the address, makes the next call of an open session ask | `backend/tests` |
| Audit | `SKIPPED`, `CONFIRMED` and `NOT_ASKED` on the write's row only; a read through `query_database` under a skip carries none; the skipped decision's comment | `backend/api/v1`, `backend/tests` |
| End to end | Two users: one proposes, the other's connection skips `decide_issues` and approves without a form, in a client without forms; the same with one shared user is refused unless self-approval is on | `backend/tests` |
| Pages | The checklist's states and counts, hidden under Read-only, view mode; the Connect step builds the address and hides with an empty list; the consent row's states, following the permission choice, and the posted names | component tests beside each file |
| Clients | Each AI tool the Connect section lists signs in with an address that carries the option, and the consent page shows the row | by hand, recorded in the pull request |
