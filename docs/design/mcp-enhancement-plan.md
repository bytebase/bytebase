# MCP enhancement plan

Status: proposal · 2026-12-16

This plan covers what an admin may limit for AI tools connected over MCP, what a person agrees to
when they connect one, what gets recorded, and upkeep. For each of those it gives the current state,
what comparable products do, the problem, and what we will build or leave out. Each enhancement gets
its own design doc, which settles its details. **An MCP call may do only what the workspace's mode,
its project list, the connection's mode and the user's own permissions all allow. Each limit can only
narrow the others, and each is checked on every call.**

## Principle

MCP access has four limits:

| Limit | Set by | Values | Today |
|---|---|---|---|
| Workspace mode | Admin | Disabled, Read-only, Read-write, Customized | Customized is new |
| Allowed projects | Admin | All projects, or selected projects | New |
| Connection mode | User, at consent | Read-only, or everything the workspace allows | New |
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

## Decisions

- **Four modes.** Disabled, Read-only, Read-write and Customized. Customized allows at most what
  Read-write allows.
- **No "Propose changes" preset.**
- **Query policy and auditing is P2 at most.** Revoking single connections ranks below it.
- **The project list ranks above P2.**
- **Priority belongs to each enhancement,** not to a group of them.

The screen designs below are recommendations and are not decided yet.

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
| Clearer consent page | Consent | P1 |
| Connection mode | Consent | P1 |
| Require a read-only data source ([BYT-10622](https://linear.app/bytebase/issue/BYT-10622)) | Admin limits | P2 |
| Record the data source that ran a query | Record | P2 |
| MCP columns in the audit log export ([BYT-10787](https://linear.app/bytebase/issue/BYT-10787)) | Record | P2 |
| Serve protocol 2026-07-28 ([BYT-10734](https://linear.app/bytebase/issue/BYT-10734)) | Upkeep | P2 |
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
projects, a new project is excluded until an admin adds it, and an empty list means no project. The
list limits discovery, schemas, queries and every other call that names a project or something in one.

**Screen, recommended.** The MCP settings page offers "All projects" and "Selected projects". Under
the second, it lists only the allowed projects, each removable, with their count. "Add projects" opens
a searchable list with checkboxes. An admin reviewing access sees the whole answer at any workspace
size. The cost is an extra click to add a project.

Alternatives:

- *Every project in one checklist.* Faster in a small workspace. In a large one, the few allowed
  projects are hard to see.
- *A switch in each project's settings.* It suits project owners who decide for themselves. The
  request is for a workspace admin to decide, and that would take one page visit per project.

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

**Screen, recommended.** Customized is a fourth mode card. Choosing it opens the capability rows as
checkboxes, starting from the previous mode's rows. Ticking a row also ticks the rows it needs, and
the page says which. The floor row stays text, since no mode serves it. Read-only and Read-write stay
one click away. The cost is a long form while Customized is selected.

Alternatives:

- *One list with no modes,* and shortcuts that fill it. One stray tick changes the mode, and nothing
  says whether a list that matches Read-only gains the read rows we add later.
- *Checkboxes in a side sheet.* The page stays short, but confirming the sheet does not save the
  policy, so an admin can leave without saving.

Its design doc settles:

- **Which rows split.** The recommended screen splits two: reading schemas from reading data, and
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

**Today.** The consent page shows the workspace's mode and what the session may and may not do. The
user allows or denies. The OAuth grant stores `mcp:read-only` or `mcp:read-write` when a client asks
for it, and nothing enforces it (`DelegatedGrant` in `backend/common/context.go`). No page lists a
user's connections.

**Industry standard.** Choosing read-only while connecting is normal. Listing and revoking connections
is becoming normal.

| Product | What the person connecting can choose |
|---|---|
| [Linear](https://linear.app/docs/mcp) | Read-only, and all teams or some |
| [Neon](https://neon.com/docs/ai/neon-mcp-server) | Read-only, one project or all, and tool categories |
| [Stripe](https://docs.stripe.com/mcp) | Accounts, with separate permissions for each. Users and admins can revoke sessions |
| [PlanetScale](https://planetscale.com/docs/connect/mcp) | Access per organization or database. What the admin does not allow shows as unavailable, with the reason |
| [Notion](https://www.notion.com/help/notion-mcp) | No narrower choice found. Admins see who connected each client and can disconnect them |

**Problem.** The workspace mode is the only control, and every connection shares it. To let one agent
write, an admin has to let every agent write, and the user cannot ask for less.

### Clearer consent page (P1)

A layout already built on a branch keeps Deny and Allow on screen at phone sizes. It lands first,
because the connection mode changes the same page.

### Connection mode (P1)

When the workspace allows more than reading, the consent page offers Read-only or everything the
workspace allows. The choice is stored in the grant's existing scope and enforced on each call.
Widening it takes a new consent.

**Screen, recommended.** Two choices sit side by side above the capability list, with Read-only
selected first. The list follows the choice, and the write caution shows only when the session could
write. There is one Allow button. If the project list is in use, the page names the allowed projects.
Under a Read-only workspace there is nothing to choose. The cost is space: fewer capabilities fit on a
phone before scrolling.

Alternatives:

- *Two allow buttons over a comparison table.* One click fewer, but write access is one mistaken click
  away, and everyone sees the write caution.
- *A "Limit to read-only" switch.* The smallest change, but it does not say what turning it off gives.

Its design doc settles:

- **Grants with no scope.** Proposed: they follow the workspace mode, as they do now. The comment on
  `DelegatedGrant` says to resolve them most restrictively, which would turn every connection that
  stored no scope read-only on upgrade, against rule 6.
- **A scope the client asks for,** and what it does to the choices shown.
- **How a user sees a connection's mode** after consent, and a long list of allowed projects during
  it.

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

**Today.** The server answers with protocol 2025-11-25 at most and refuses 2026-07-28. Where a client
can show a form, some writes ask for confirmation. Where it cannot, a write query runs without asking,
and the consent page says so.

**Industry standard.** [The specification](https://modelcontextprotocol.io/specification/versioning)
names 2026-07-28 as current and lets a server support several versions.
[GitHub](https://github.com/github/github-mcp-server) serves both old and new clients. Confirmations
have no single standard: [Supabase](https://supabase.com/docs/guides/ai-tools/mcp) asks when the
client can show a form and otherwise proceeds, while
[Stripe](https://stripe.dev/blog/your-ai-agent-can-move-money-in-stripe) holds refunds and payouts
until someone approves them in Stripe.

**Problem.** Bytebase is one protocol version behind, although the clients we know of fall back. The
admin tools add code and tests to maintain with no evidence of use so far. One token audience is still
accepted that no current release mints.

**Plan.**

- **Serve protocol 2026-07-28** (P2). Promote if a supported client stops falling back, or if tools
  must be listed before sign-in.
- **Remove the `bb.oauth2.access` audience** (P2). First confirm that no supported upgrade path runs a
  release that mints it beside a new one.
- **Freeze the admin tools.** `administer_workspace` and the masking exemption and just-in-time
  access tools get bug fixes, and no new actions or form layouts, until there is evidence of use.

## Pull requests

Each enhancement's design doc ships in the same pull request as its first code. The count is an
estimate until each design doc has its own slice plan.

| # | Pull request | Priority | Starts after |
|---|---|---|---|
| 1 | Consent page layout, already built on a branch | P1 | Any time, before 6 |
| 2 | Allowed projects: design doc, setting and enforcement | P0 | This plan is approved |
| 3 | Allowed projects: settings page | P0 | 2 |
| 4 | Customized: design doc, row table and enforcement | P1 | 2. The doc can be written alongside it |
| 5 | Customized: settings and consent pages | P1 | 3 and 4 |
| 6 | Connection mode: design doc, consent page and enforcement | P1 | 1 and 5 |

The order is sequential because all three enhancements change `MCPSetting` or the gate that reads it,
and the same pages. The Terraform provider and the docs site each need a change for allowed projects
and for Customized.

## Not planned

- **A Metadata-only preset.** Customized covers it.
- **Choosing projects at consent.** Others offer it, but the request is for admin control, which the
  project list gives.
- **Making existing users consent again.** It would interrupt them without narrowing anything they
  chose.
- **Refusing writes when a client cannot show a confirmation form.** A customer asked for fewer
  confirmations, not more ([BYT-10559](https://linear.app/bytebase/issue/BYT-10559)). With
  Customized, an admin can turn direct writes off for every client.
