# MCP enhancement plan

Status: proposal · 2026-12-16

This plan covers what an admin may limit for AI tools connected over MCP, what a person agrees to
when they connect one, what gets recorded, and upkeep. For each of those it gives the current state,
what comparable products do, the problem, and what we will build or leave out. Each enhancement gets
its own design doc, which settles its details. **An MCP call may do only what the workspace's mode,
its project list, the connection's choices and the user's own permissions all allow. Each limit can only
narrow the others, and each is checked on every call.**

## Principle

MCP access has four limits:

| Limit | Set by | Values | Today |
|---|---|---|---|
| Workspace mode | Admin | Disabled, Read-only, Read-write, Customized | Customized is new |
| Allowed projects | Admin | All projects, or selected projects | New |
| Connection choices | User, at consent | Only the reads the workspace allows, or its writes too, in all projects or some | New |
| User permissions | IAM | The user's own roles | Exists |

Every enhancement keeps these rules:

1. **Limits only narrow.** No limit grants what another refuses. A workspace admin's role does not
   pass the project list.
2. **Limits are read live.** An admin's change applies to the next call, with no new sign-in.
3. **What cannot be shown to be allowed is refused.** This covers a mode the server does not know, a
   method no capability row claims, and a query whose databases cannot be resolved when the project
   list could exclude one of them.
4. **Every door gives one answer.** The purpose-built tools, `call_api`, lists and error messages
   apply the same limits. A refusal does not name an excluded project or its databases.
5. **MCP limits stay on MCP.** The SQL Editor, the API and the in-console agent do not change.
6. **An upgrade changes nothing by itself.** With no new setting saved, existing workspaces and
   connections work as before.

A confirmation is not a limit. It checks that a person meant an action, and it never adds access.

## Decisions

- **Four modes.** Disabled, Read-only, Read-write and Customized. Customized allows at most what
  Read-write allows.
- **No "Propose changes" preset.**
- **Query policy and auditing is P2 at most.** Revoking single connections ranks below it.
- **The project list ranks above P2.**
- **Customized is a fourth mode card** on the MCP settings page.
- **Plain category names:** Database access, Changes and approvals, Workspace administration.
- **The project list shows only what is allowed,** under a switch for all projects.
- **The consent page is short,** with a permission choice, a summary, and rows that fold for skipped
  confirmations, projects and the full capability list.
- **The consent page shows the result only.** It does not say what the address set, or what the admin
  ruled out.
- **An admin picks which confirmations may be skipped** from a list of every action that asks. No
  action is fixed as always asking.
- **A user sets skips per connection, in the connection's address.** The consent page shows the result.
- **Serving protocol 2026-07-28 is P1.**
- **Priority belongs to each enhancement,** not to a group of them.

Everything else about the screens below is a recommendation and is not decided yet.

## Priorities

| Priority | An enhancement gets it when |
|---|---|
| P0 | A customer's release is blocked with no workaround, or a security control does not do what it says |
| P1 | A customer asked for it and has no workaround, or it is a decision above |
| P2 | There is a workaround, or the need is only plausible. It waits for its trigger |
| P3 | Nobody has asked, and something simpler covers the risk |

| Enhancement | Area | Priority |
|---|---|---|
| Allowed projects ([BYT-10805](https://linear.app/bytebase/issue/BYT-10805)) | Admin limits | P0 |
| Customized mode | Admin limits | P1 |
| Consent page layout | Consent | P1 |
| Connection choices | Consent | P1 |
| Skipping confirmations ([BYT-10559](https://linear.app/bytebase/issue/BYT-10559)) | Consent | P1 |
| Serve protocol 2026-07-28 ([BYT-10734](https://linear.app/bytebase/issue/BYT-10734)) | Upkeep | P1 |
| Require a read-only data source ([BYT-10622](https://linear.app/bytebase/issue/BYT-10622)) | Admin limits | P2 |
| Record the data source that ran a query | Record | P2 |
| MCP columns in the audit log export ([BYT-10787](https://linear.app/bytebase/issue/BYT-10787)) | Record | P2 |
| Remove the `bb.oauth2.access` audience | Upkeep | P2 |
| List and revoke single connections | Consent | P3 |

## What an admin allows

**Today.** `MCPSetting` holds one field, `capability`. `mcpServingClasses` in
`backend/api/auth/mcp_ceiling.go` maps it to whole method classes: Read-only serves every READ
method, and Read-write adds every WRITE method. Nothing in the setting names a project.

**Industry standard.** An admin-set ceiling with a read-only level is common, and control over single
capabilities exists in the larger data platforms.

| Product | What an admin can limit |
|---|---|
| [PlanetScale](https://planetscale.com/docs/connect/mcp) | One organization setting: no queries, read-only, or read and write. It applies to new authorizations only |
| [Snowflake](https://docs.snowflake.com/en/user-guide/snowflake-cortex/cortex-agents-mcp) | The tools a server offers, each with its own grant. The SQL tool is read-only by default |
| [Google Cloud](https://docs.cloud.google.com/mcp/control-mcp-use-iam) | Rules by tool, client, or whether a tool only reads. The permission to call MCP tools is granted per cloud project |
| [Atlassian](https://support.atlassian.com/security-and-access-policies/docs/control-atlassian-rovo-mcp-server-settings/) | Which clients may connect, and whether one connection may span sites |
| [GitHub Apps](https://docs.github.com/en/apps/using-github-apps/installing-a-github-app-from-a-third-party) | All repositories, or only selected ones. Not MCP, but the familiar form of this choice |

Project limits are usually set by the person who connects, as in
[Supabase](https://supabase.com/docs/guides/ai-tools/mcp) and
[Neon](https://neon.com/docs/ai/neon-mcp-server).

**Problem.**

- **MCP cannot leave a project out.** A person who may read two projects in the SQL Editor gives an
  agent both. A customer's release needs MCP to reach only the projects an admin opts in. Narrowing
  the person's role would also remove their SQL Editor access, so there is no workaround.
- **The modes are all or nothing.** An admin cannot allow proposing a change while refusing direct
  writes, or allow schemas without data.
- **A read can run on the admin data source.** It does so when an instance has no read-only one, and
  no policy forbids that.

### Allowed projects (P0)

`MCPSetting` gains a choice of all projects, the default, or selected projects. Under selected
projects, a new project is excluded until an admin adds it. The list limits discovery, schemas,
queries and every other call that names a project or something in one. A list whose projects are all
deleted means no project, never all of them.

**Screen.** The page lists only the allowed projects, each removable, with their count. "Add projects"
opens a searchable list with checkboxes. An admin reviewing access sees the whole answer at any
workspace size.

**Control.** A switch, "Allow all projects", with the list below it when off. The instance page asks the
same kind of question with a switch, "Sync all databases". The label stays fixed, and the line under
it says what happens to new projects, since that is the part with a security effect. An empty list
cannot be saved; Disabled is the way to block every project.

**Adding projects, recommended.** Keep the button and its pop-up list. It takes the search box,
checkboxes and batched loading from the instance page's database picker, and leaves two parts behind:

- *The typed name.* The instance page needs it because the database list can be incomplete. The
  project list never is.
- *The checklist on the page.* It mixes allowed and excluded projects, and this setting is reviewed
  more often than it is changed.

Its design doc settles:

- **Cross-database statements.** Two projects can share an instance. The query check evaluates a
  referenced database against the request project's policy
  (`accessCheckWithGrantedTargets` in `backend/api/v1/sql_service.go`), so the list needs the project
  of every database a statement touches. Rule 3 decides the engines where those cannot be resolved.
- **Workspace-wide lists and instance metadata,** which can name an excluded database.
- **Rolling upgrades.** A server that predates the field ignores it, because stored settings are
  decoded with unknown fields discarded. An older server does refuse an unknown mode.

### Customized mode (P1)

The capability rows in [mcp-capability-ladder.md](mcp-capability-ladder.md) become checkboxes, and
the server gets a table from each row to its methods, which the gate reads. Today that table exists
only in the document. This replaces the ladder's earlier idea of showing the modes as presets with a
Custom chip.

**Screen.** Choosing the Customized card opens the capability rows as checkboxes, starting from the
previous mode's rows. Ticking a row also ticks the rows it needs, and the page says which. The floor
row stays text, since no mode serves it.

**Categories.** The rows are grouped under three names, each with a one-line description, and the
consent page uses the same names:

| Today | New name | Why |
|---|---|---|
| Databases | Database access | The rows work inside a database. "Database management" would suggest adding databases, which is a workspace row |
| Changes and access | Changes and approvals | "Access" does not say to what. These rows go through review, or decide who may see data |
| Workspace; Policies | Workspace administration | Both hold settings that affect everyone, and an admin weighs them alike |

Merging the last two changes decision D16 in the ladder, which keeps them apart and does not show
categories.

Its design doc settles:

- **Which rows split.** The screen splits two: reading schemas from reading data, and
  proposing a change from rolling it out.
- **What proposing alone promises.** Where `RolloutPolicy.automatic` is set, an approved change rolls
  out with no further MCP call.
- **Which rows need another row** to be useful.
- **The SQL check.** The read-only statement check runs only when the mode is Read-only
  (`mcpReadOnlyClampApplies` in `backend/api/v1/mcp_sql_clamp.go`). Under Customized it must run
  whenever "Run DML and DDL statements" is off.
- **Rows added later.** Proposed: off in a workspace that already uses Customized.

### Require a read-only data source (P2)

The workaround is to give each instance a read-only data source and turn off "Allow querying the admin
data source". Promote if that is not enough for a release.

## What a user agrees to

**Today.** The consent page shows the workspace's mode and every capability the session may and may not
use. The user allows or denies. The OAuth grant stores `mcp:read-only` or `mcp:read-write` when a
client asks for it, and nothing enforces it (`DelegatedGrant` in `backend/common/context.go`). No page
lists a user's connections.

Some actions also ask the user to confirm, in a form the client shows. No setting changes this.

| Action | Asks | When the client cannot show a form |
|---|---|---|
| A write in `query_database` | Yes | Runs without asking |
| Approve or reject an issue | Yes | Refused |
| Grant or revoke a masking exemption, or switch just-in-time access | Yes | Refused |
| Change approval or masking rules, add an instance, create a workload identity | Yes | Refused |
| Propose a change or roll one out | No | Works, under the project's approval rules |

**Industry standard.** A short page with one or two choices, usually read-only and which projects.
Confirmations have no single standard.

| Product | When connecting | While working |
|---|---|---|
| [Linear](https://linear.app/docs/mcp) | Read-only or read and write, and all teams or some | – |
| [Neon](https://neon.com/docs/ai/neon-mcp-server) | Read-only, one project or all, and tool categories. Parameters in the URL show on the page and cannot be changed there | – |
| [Supabase](https://supabase.com/docs/guides/ai-tools/mcp) | A short read and write summary. Project and read-only are URL parameters | Asks before destructive SQL, and runs it when the client has no forms. `skip_elicitations` in the user's URL skips named tools. No admin setting found |
| [Stripe](https://docs.stripe.com/mcp) | Accounts, with separate permissions for each. Users and admins can revoke sessions | [Refunds and payouts](https://stripe.dev/blog/your-ai-agent-can-move-money-in-stripe) wait for approval in Stripe |
| [PlanetScale](https://planetscale.com/docs/connect/mcp) | Access per organization or database. What the admin does not allow shows as unavailable, with the reason | – |
| [Notion](https://www.notion.com/help/notion-mcp) | No narrower choice found. Admins see who connected each client and can disconnect them | – |

**Problem.**

- **Every connection shares the workspace mode.** To let one agent write, an admin has to let every
  agent write, and the user cannot ask for less.
- **The consent page is long and offers no choice,** so the part that matters is easy to miss.
- **Unattended agents get stuck.** A customer has one agent review and approve what another proposes,
  and each approval waits for a person to answer a form. In a client without forms, approving is not
  possible. The way around it is an approval rule that needs no approver, which also removes the
  agent's review.

### Consent page layout (P1)

A layout already built on a branch keeps Deny and Allow on screen at phone sizes. It lands first,
because the next two enhancements change the same page.

### Connection choices (P1)

The user picks one of two permissions, and can limit the connection to some of the projects the admin
allows and they can access. The grant stores both, and each call enforces them.

They can choose in the Connect section, which puts the choice in the connection's address, or on the
consent page. What the address sets appears there without a control, so nothing is asked twice.

**The stricter of the approved choice and the address applies, on every call.** The address often sits
in a file the agent can edit. Narrowing it takes effect on the next call. Widening it does nothing
until the user signs in again and approves it. The rule covers permission, projects and skipped
confirmations.

The two permissions are filters on what the workspace allows, not workspace modes, so they hold for
every Customized setting:

| Permission | Allows |
|---|---|
| Read only | The read rows the workspace allows |
| Read and write | Every row the workspace allows |

| The workspace allows | The page shows |
|---|---|
| Any write row | Both permissions, with Read only selected first |
| Read rows only, whether all or some | No choice. The page says "Read only" |
| Nothing (Disabled) | The page that says MCP is off, as today |

- **The page shows the result, not the policy behind it.** A project or a skip the admin does not allow
  is left out, with no note. The full list does mark the capabilities this connection lacks, without
  saying why.
- **The summary carries the difference.** The two labels never change. Below them, each category reads
  "Read only", "Read and write", or the names of the rows allowed when that is only some of them.
- **Writes come with their reads.** Customized ticks the rows a row needs, so a set with writes and no
  reads cannot be saved.
- **The choice outlives a mode change.** A Read only connection never gains writes. A Read and write
  connection follows the workspace. A page that offered no choice stores Read only.

Choosing projects has no customer request of its own. It is included because comparable products offer
it, and it reuses the check built for the admin's list.

**Screen.** From top to bottom: the workspace and signed-in account; the two permissions; the summary;
and the rows that fold, each showing its current value. Those are skipped confirmations when there are
any, projects, and the full capability list. The write caution and the buttons stay in view. This
changes decision D10 in the ladder, which shows every capability row on this page. The summary and the
caution are what stays visible in its place.

**Connect section, recommended.** Options come first, then the AI tool, then its command. The options
are a Read only switch, the projects, and the confirmations to skip. All are optional.

- **An unset option adds nothing to the address.** The consent page asks for it, as it does for a
  plain address. Skips are the exception: unset means every action asks.
- **An option that makes another pointless disables it and says why.** Read only disables skips.
- **No option for single capabilities.** Customized covers that for the workspace, and a connection
  that leaves one out would have to list all the others in its address.

Alternatives:

- *Options under the command.* A user may copy the command before seeing them.
- *Options beside the command.* It needs a wide window and differs from the other settings pages.

Its design doc settles:

- **Grants with no scope.** Proposed: they follow the workspace mode, as they do now. The comment on
  `DelegatedGrant` says to resolve them most restrictively, which would turn every connection that
  stored no scope read-only on upgrade, against rule 6.
- **How the address reaches consent.** It does not today: the 401 reply names one fixed metadata
  address (`buildResourceMetadataURL` in `backend/api/mcp/server.go`), and sign-in refuses a resource
  with a query string (`validateResource` in `backend/api/oauth2/resource.go`). The token's audience
  must stay the plain `/mcp` address. Each supported client needs a test. With one that drops the
  parameters, the consent page asks as usual and no confirmation is skipped.
- **Claude Desktop.** It connects through the `@bytebase/bytebase-mcp` package, which drops the query
  string, so the package needs a release.
- **A scope the client asks for,** and what it does to the choices shown.
- **How a user sees a connection's choices** after consent.
- **A connection whose chosen projects are no longer allowed.** Under rule 1 it reaches none. The same
  holds for an address that names only such projects, and the consent page has to show that.

### Skipping confirmations (P1)

An admin lists the actions that may be skipped, none by default. A user then picks from that list for
one connection, as an option in its address. An action is skipped only when the admin's list, the
address and the user's consent all name it. The list and the address are read on every call, so taking
an action out of either makes the next call ask. Otherwise Bytebase asks as it does now.

The admin's list holds every action that asks today: running DML and DDL, approving or rejecting an
issue, granting or revoking a masking exemption, adding an instance, creating a workload identity,
switching just-in-time access, changing approval rules, and changing masking rules.

- **The address names actions, and no value means all.** An action added later keeps asking.
- **An agent cannot change the admin's list.** No mode lets MCP change its own policy.
- **Only the question goes away.** The user's permissions, the project's approval rules and its
  self-approval setting still apply, and the audit log says that nobody was asked.

**Risk.** With no action held back, an admin can permit skips that weaken later checks. An agent that
changes approval rules unasked can remove the review for its own change, and one that grants masking
exemptions can open masked data to itself. Where a project allows self-approval, an agent can propose,
approve and roll out its own change. The admin's list says this beside each such action.

**Screens, recommended.**

- *MCP settings:* a switch, "Allow skipping confirmations", off by default. When on, a checklist of the
  actions under the three category names, and a sentence that counts what people can skip and what
  still asks. Actions the mode does not allow are disabled. The description says why confirmations
  exist, and that clients without forms run DML and DDL without one.
- *Connect section:* an option that offers the actions the admin permits. It is hidden when the admin
  permits none.
- *Consent page:* a "Skip confirmations" row above Projects. Unlike the other rows it starts open, so
  the actions are named without a click. It gives their number when folded, and is absent when nothing
  is skipped. Nothing else on the page mentions skips, and the page cannot change them.
- *Write caution on that page:* the same with or without skips. Whenever DML and DDL are allowed, it
  says that clients that can't ask for confirmation run write queries without asking.

Alternatives:

- *An add button and a table for the admin,* like allowed projects. Eight actions fit on the page
  without a pop-up.
- *A menu beside each action,* "Always ask" or "Person can skip". It needs no switch, but shows all
  eight rows to admins who never allow skipping.

Its design doc settles:

- **Who the agents sign in as.** If the proposing and approving agents share a user, the project must
  allow self-approval.
- **An issue that changes** between the agent's review and its approval. Today the form's answer is
  tied to the issue the user saw (`MCPConfirmedDecision` in `backend/api/auth/mcp_confirmation.go`).
- **The audit field** that marks an action nobody was asked about.

### List and revoke single connections (P3)

An access token lasts one hour, and Disabled stops every connection at once. Promote if a customer's
security review requires it. The grant's stored config can gain an ID then, without a migration.

## What the record shows

**Today.** An audit log entry from MCP carries `mcp_delegation`, with the client, the stored scope and
a session correlation ID.

**Industry standard.** Products mark the calls that came through MCP or a token:
[Google Cloud](https://docs.cloud.google.com/mcp/audit-logging) gives MCP calls their own service
name, and
[GitHub](https://docs.github.com/en/enterprise-cloud@latest/organizations/keeping-your-organization-secure/managing-security-settings-for-your-organization/identifying-audit-log-events-performed-by-an-access-token)
records the token's type, hash and scopes. Bytebase already meets this.

**Problem.** The exported file drops the MCP fields, and no entry says which data source ran a query.
Neither blocks anyone.

**Plan.** Both are P2. The export columns are small enough to pick up at any time. Recording the data
source is promoted together with requiring a read-only one, where it shows that the rule works.

## Clients and upkeep

**Today.** The server answers with protocol 2025-11-25 at most and refuses 2026-07-28.

**Industry standard.** [The specification](https://modelcontextprotocol.io/specification/versioning)
names 2026-07-28 as current and lets a server support several versions.
[GitHub](https://github.com/github/github-mcp-server) serves both old and new clients.

**Problem.** Bytebase is one protocol version behind, so it depends on every client falling back. In a
test on 2026-11-30, Claude Code tried 2026-07-28 first and fell back. Codex CLI 0.171.0 did not, with
its support for that version turned on; it is off by default. The admin tools add code and tests to
maintain with no evidence of use so far. One token audience is still accepted that no current release
mints.

### Serve protocol 2026-07-28 (P1)

`/mcp` serves both versions. A request for 2026-07-28 goes to a second, stateless handler, and every
other request goes to today's handler, unchanged. Both use the same tools, sign-in check and limits.

**Why not one stateless handler.** On it, an older client loses the capabilities it declared when it
connected, and with them the confirmation forms. On 2026-07-28 each request declares them, and the
tools' forms already run in tests on a stateless handler (`mrtrEndpoint` in
`backend/api/mcp/tool_resolve_mrtr_test.go`).

Its design doc settles:

- **What older versions set up at connect.** The signed-in account in the instructions, and the audit
  log's session correlation ID, have no session to live in.
- **The switch on release day.** A client that tries the new version first, such as Claude Code, moves
  to the new handler at once. The design doc says how that is tested and turned back.
- **Connection choices.** The address has to work on both versions.

Listing tools before sign-in ([BYT-10611](https://linear.app/bytebase/issue/BYT-10611)) is separate
work that needs the same handler. Whichever lands first builds it.

### Other upkeep

- **Remove the `bb.oauth2.access` audience** (P2). First confirm that no supported upgrade path runs a
  release that mints it beside a new one.
- **Freeze the admin tools.** `administer_workspace` and the masking exemption and just-in-time
  access tools get bug fixes, and no new actions or form layouts, until there is evidence of use.

## Pull requests

Each enhancement's design doc ships in the same pull request as its first code. The count is an
estimate until each design doc has its own slice plan.

| # | Pull request | Priority | Starts after |
|---|---|---|---|
| 1 | Consent page layout, already built on a branch | P1 | Any time, before 7 |
| 2 | Allowed projects: design doc, setting and enforcement | P0 | This plan is approved |
| 3 | Allowed projects: settings page | P0 | 2 |
| 4 | Customized: design doc, row table and enforcement | P1 | 2. The doc can be written alongside it |
| 5 | Customized: settings and consent pages | P1 | 3 and 4 |
| 6 | Connection choices: design doc, sign-in change and enforcement | P1 | 2 and 4 |
| 7 | Connection choices: Connect section and consent page | P1 | 1, 5 and 6 |
| 8 | Skipping confirmations: design doc, setting and enforcement | P1 | 6 |
| 9 | Skipping confirmations: settings, Connect option and consent page | P1 | 7 and 8 |
| 10 | Protocol 2026-07-28: design doc and second handler | P1 | Any time, best before 6 |

Pull requests 2 to 9 are sequential because those enhancements change `MCPSetting` or the gate that
reads it, and the same pages. The protocol is separate from them. Landing it before 6 lets connection
choices be built and tested once for both versions. The Terraform provider and the docs site each need a change for allowed projects,
Customized and skipping confirmations, and the npm package needs one for connection choices.

## Not planned

- **A Metadata-only preset.** Customized covers it.
- **Making existing users consent again.** It would interrupt them without narrowing anything they
  chose.
- **Refusing writes when a client cannot show a confirmation form.** With Customized, an admin can turn
  direct writes off for every client.
