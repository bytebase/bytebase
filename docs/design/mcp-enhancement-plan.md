# MCP enhancement plan

Status: proposal · 2026-12-16

This plan covers setting up an AI tool over MCP, what an admin may limit, what a person agrees to when
they connect one, what gets recorded, upkeep, and how adoption is measured. For each of those it gives
the current state, what comparable products do, the problem, and what we will build or leave out. Each
enhancement gets
its own design doc, which settles its details. **An MCP call may do only what the workspace's mode,
its project list, the connection's choices and the user's own permissions all allow. Each limit can only
narrow the others, and each is checked on every call.**

## Why MCP

People use MCP more and more, and it has become another user interface to Bytebase, beside the console.
So setting it up and using it has to work as well as the console does. That journey sets the
priorities.

| Step | Works today | Blocks or hurts |
|---|---|---|
| Admin allows it | On by default, in Read-only | **Blocks:** an admin cannot leave a project out. **Hurts:** Read-only also refuses proposing a change, and the only other choice allows direct writes too |
| Set up the AI tool | One command or a few steps for the main tools | **Hurts:** some tools people use have no steps on the page, Antigravity setup is a hand-edited file, and the registries do not list Bytebase |
| Sign in and agree | Claude, Claude Code, Codex, ChatGPT and the Google Antigravity app connect | **Blocks:** the Antigravity app shows only an error, and the page has no steps for it. **Hurts:** the consent page is long, its buttons can be off screen, and the AI tool's name is easy to miss |
| Read data | Works | **Hurts:** the database picker can open folded, so it looks empty |
| Change data and approve | Works in a client that shows forms | **Blocks:** an unattended agent cannot approve. **Hurts:** Claude Desktop's Code tab shows no form, so approvals and admin changes are refused with a link to the console |
| Keep using it | Sign-in renews itself | **May block later:** clients are moving to a protocol version that Bytebase refuses |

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
- **An enhancement is one pull request:** its design doc, backend and pages. It is not split to stay
  small, or into backend and pages.
- **The consent page is short,** with a permission choice, a summary, and rows that fold for skipped
  confirmations, projects and the full capability list.
- **The consent page shows the result only.** It does not say what the address set, or what the admin
  ruled out.
- **The short consent page comes first, with the permission choice.** Projects and skipped
  confirmations arrive with their own enhancements.
- **The consent page's title names the AI tool.** Its buttons are Cancel and Allow access.
- **An admin picks which confirmations may be skipped** from a list of every action that asks. No
  action is fixed as always asking.
- **A user sets skips per connection, in the connection's address.** The consent page shows the result.
- **Serving protocol 2026-07-28 is P1.**
- **An Antigravity plugin and server listing is P1.**
- **A "via MCP" label on actions made through MCP is P2.**
- **Telling an open session that its access changed is P2.** It follows allowed projects.
- **Read-write serving more of the API is P0.** MCP refuses many actions that a user may take in the
  console.
- **Read-write refuses only six groups:** user credentials, ending the user's session, membership or
  workspace, an admin connection to a database, sending data to the AI service, billing, and other
  people's SQL. MCP reads the user's own query history and the saved queries they may read.
- **Reading a running rollout task's database session is served.** It is a fixed read, and it also
  shows the current SQL of the sessions in a lock with the task.
  Credentials that are not a user's, such as a service account's or a data source's, are served.
- **Activating an access grant is served,** and the API itself activates only a grant that was
  approved.
- **Re-checking an issue's approval is served.**
- **Each newly served action joins one of the four capability categories.**
- **A risky action, such as deleting a project, asks the user to confirm first.**
- **The "Change policies" row splits in two:** policies for database changes, and policies for data
  access.
- **Customized mode is P0 and follows wider Read-write, which it depends on.** Once Read-write serves
  more, an admin needs a way to allow only part of it. Setup for each AI tool and connection choices
  come after Customized.
- **Skipping confirmations depends on wider Read-write,** which adds to the actions that ask.
- **Priority follows the user journey.** What blocks the journey, or blocks MCP use from growing, is P0.
  What hurts the experience badly, or may come to block, is P1.
- **Priority belongs to each enhancement,** not to a group of them.
- **A funnel on PostHog for MCP adoption and use is P0.**

Everything else about the screens below is a recommendation and is not decided yet.

## Priorities

| Priority | An enhancement gets it when |
|---|---|
| P0 | It blocks a step of the journey for someone today, or blocks MCP use from growing |
| P1 | It does not block, but badly hurts the experience, or may come to block |
| P2 | It improves something that works, or the need is only plausible. It waits for its trigger |
| P3 | The journey does not need it, and something simpler covers the risk |

One rule sits above these: a limit that does not hold is a security bug. It is fixed at once and is not
ranked here.

[BYT-10826](https://linear.app/bytebase/issue/BYT-10826) is the parent issue. Each enhancement below is
one of its sub-issues.

| Enhancement | Step | Priority | Why |
|---|---|---|---|
| Google Antigravity ([BYT-10613](https://linear.app/bytebase/issue/BYT-10613)) | Sign in | P0 | The app shows only an error until the user finds Authenticate, and the page has no steps for it |
| Allowed projects ([BYT-10805](https://linear.app/bytebase/issue/BYT-10805)) | Admin allows it | P0 | A customer cannot roll MCP out without it |
| Skipping confirmations ([BYT-10559](https://linear.app/bytebase/issue/BYT-10559)) | Change and approve | P0 | A customer's unattended agents stop at every approval |
| Wider Read-write | Change and approve | P0 | MCP refuses 103 of the 223 API methods in every mode. A customer's agent could not classify columns across many tables, and no setting allows it |
| Customized mode ([BYT-10829](https://linear.app/bytebase/issue/BYT-10829)) | Admin allows it | P0 | Wider Read-write adds many actions to every workspace on Read-write, and an admin cannot allow only some of them. Agents also cannot propose changes unless the admin allows direct writes |
| Adoption funnel on PostHog | Every step | P0 | Nothing shows how many workspaces set MCP up, connect and keep using it, or where they stop, so no enhancement here can be checked after it ships |
| Docs for wider Read-write and Customized | Admin allows it | P1 | The MCP settings page links to the docs table of what each mode allows, and that table is from before wider Read-write |
| Antigravity plugin and server list ([BYT-10828](https://linear.app/bytebase/issue/BYT-10828)) | Set up | P1 | Setup is a hand-edited config file, while other database tools install from Antigravity's Marketplace |
| Short consent page ([BYT-10827](https://linear.app/bytebase/issue/BYT-10827)) | Sign in | P1 | The page is long, the buttons can be off screen, the AI tool's name is easy to miss, and the user cannot ask for less than the workspace allows |
| Confirming in Claude Desktop ([BYT-10624](https://linear.app/bytebase/issue/BYT-10624)) | Change and approve | P1 | The user has to leave for the console |
| Picker and form display ([BYT-10573](https://linear.app/bytebase/issue/BYT-10573)) | Read data | P1 | A folded picker looks as if it has no options |
| Serve protocol 2026-07-28 ([BYT-10734](https://linear.app/bytebase/issue/BYT-10734)) | Keep using it | P1 | A client that stops falling back would lose access |
| Registry listing ([BYT-10055](https://linear.app/bytebase/issue/BYT-10055)) | Set up | P1 | People looking for a database MCP server do not find Bytebase |
| Setup for each AI tool ([BYT-10593](https://linear.app/bytebase/issue/BYT-10593)) | Set up | P2 | Tools people use are missing from the page |
| Connection choices ([BYT-10830](https://linear.app/bytebase/issue/BYT-10830)) | Sign in | P2 | Every connection reaches all the projects the admin allows, and nothing can be chosen before sign-in |
| Require a read-only data source ([BYT-10622](https://linear.app/bytebase/issue/BYT-10622)) | Admin allows it | P2 | There is a workaround |
| Access change note ([BYT-10840](https://linear.app/bytebase/issue/BYT-10840)) | Keep using it | P2 | A change applies on the next call, but the AI tool is not told. After access widens, it may go on assuming it is blocked |
| Record the data source that ran a query ([BYT-10832](https://linear.app/bytebase/issue/BYT-10832)) | Record | P2 | Nobody is stopped |
| MCP columns in the audit log export ([BYT-10787](https://linear.app/bytebase/issue/BYT-10787)) | Record | P2 | Audit log search already returns them |
| The "via MCP" label ([BYT-10831](https://linear.app/bytebase/issue/BYT-10831)) | Record | P2 | An issue or approval made through MCP looks the same as one made in the console. The audit log already tells them apart |
| Remove the `bb.oauth2.access` audience ([BYT-10833](https://linear.app/bytebase/issue/BYT-10833)) | Upkeep | P2 | Nobody is stopped |
| List and revoke single connections ([BYT-10834](https://linear.app/bytebase/issue/BYT-10834)) | Sign in | P3 | Disabled stops every connection |

## What an admin allows

**Today.** `MCPSetting` holds one field, `capability`. `mcpServingClasses` in
`backend/api/auth/mcp_ceiling.go` maps it to whole method classes: Read-only serves every READ
method, and Read-write adds every WRITE method. Nothing in the setting names a project. A change to
the setting applies to an open session's next call. Of the 223 API methods, Read-only serves 74 and
Read-write 46 more. The other 103 are refused in every mode: 32 as `FORBIDDEN` and 71 as `EXCLUDED`
(`MCPMethodClass` in `proto/v1/v1/annotation.proto`).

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
- **Read-write refuses much of what the user may do in the console.** Most of the 103 refused methods
  are workspace administration, such as classifying a database's columns, moving a database to
  another project, or managing groups and roles. The user's own roles allow them, and no MCP setting
  does.
- **A read can run on the admin data source.** It does so when an instance has no read-only one, and
  no policy forbids that.
- **An open session is not told when access changes.** A refusal gives the reason, so narrowed access
  shows at the next blocked call. Widened access shows nothing, and the AI tool may go on assuming it
  is blocked.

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

### Wider Read-write (P0)

Read-write serves every API method the user's own roles allow, except six groups. Of the 103 methods
refused today, 35 stay refused and 67 are served. One more is proposed to stay refused: the mail test.

**What stays refused.**

| Group | Methods | Examples |
|---|---|---|
| User credentials | 18 | Signing in, passwords and two-step verification, creating a user, changing a user's email |
| Ending the user's session, membership or workspace | 3 | `Logout`, `LeaveWorkspace`, `DeleteWorkspace` |
| An admin connection to a database | 1 | `AdminExecute` |
| Sending data to the AI service | 1 | `AIService/Chat` |
| Billing and subscription | 9 | `SubscriptionService` |
| Other people's SQL | 3 | `ListQueryHistories`, `ListSavedQueries` |

MCP already serves the user's own query history (`SearchQueryHistories`, `GetQueryHistory`) and the
saved queries they created or that are shared with them (`SearchSavedQueries`, `GetSavedQuery`).

`SettingService/TestEmailSetting` sends a test mail with a mail setting the caller supplies. MCP
cannot save the mail setting, so the test has no use there. Proposed: it stays refused.

**What is served, by category.** The categories and their two placing questions are D16 in
[mcp-capability-ladder.md](mcp-capability-ladder.md). A served method joins a row that exists where
one fits. The rows and what asks first are proposed.

| Category | Row | Methods added | Asks first |
|---|---|---|---|
| Databases | Manage saved queries (exists) | 2: read and change who a saved query is shared with | – |
| Changes and access | Read plans, rollouts, issues and access grants (exists) | 1: read a running rollout task's database session | – |
| Changes and access | Propose and roll out database changes (exists) | 1: re-check who must approve an issue | – |
| Changes and access | Manage data access (exists) | 1: activate an approved access grant | – |
| Workspace | Manage instances and databases (exists as "Add and sync") | 13: instances, data sources, and a database's project, environment and labels | Delete, import, a host or a password, and a database's project or environment |
| Workspace | Manage database groups | 3 | All |
| Workspace | Manage the workspace and its projects | 9: the workspace's name and logo, projects, webhooks | Delete, and a webhook's address |
| Workspace | Read users, service accounts and sign-in providers | 7 | – |
| Workspace | Manage users, service accounts and sign-in providers | 14 | All but restoring |
| Workspace | Read and export the audit log | 2 | Export |
| Policies | Read members, roles and policies (exists) | 1: list the settings it already reads one by one | – |
| Policies | Manage groups, roles and workspace members | 7 | All |
| Policies | Manage policies for database changes (splits "Change policies") | 3, and the policy methods: SQL review configs and where each applies, the SQL review rules switched on, the AI review policy, and the rollout policy | All |
| Policies | Manage policies for data access (splits "Change policies") | 1, and the policy methods: each column's semantic type and classification, and the query data policy | All |

Today's "Change policies" row splits by what a rule governs. Approval rules move to the first row,
and masking rules and the access-grant setting to the second. `OrgPolicyService/CreatePolicy` and
`DeletePolicy` serve both rows, by policy type. The rollout policy sets whether an environment's
tasks start on their own and who may run them. The query data policy sets the row limit, copying,
downloading, and whether a query may use the admin data source.
`SettingService/ListSettings` returns all ten workspace settings, among them the AI provider, chat app
and mail settings, which hold secrets. MCP reads four today: approval rules, environments,
semantic types and data classification. Proposed: the list returns the same four.

`RolloutService/GetTaskRunSession` runs one fixed read of `pg_stat_activity` on the admin connection
and takes no SQL from the caller. It returns the task run's session and the sessions blocking it or
blocked by it, each with its current query text. As a read, Read-only serves it too.

**Which actions ask first.** An action asks the user to confirm when it does one of four things.
Every other action runs like any other write.

1. It deletes something, or cannot be undone.
2. It changes who may do what, or which rules apply: a role, a member, a policy, a database's project
   or environment, or which databases a group selects.
3. It creates or changes a credential, or where one is sent.
4. It sends data outside Bytebase.

Each confirmed action joins the list an admin may let agents skip, and is refused in a client that
cannot show the form.

**The API change.** `ActivateAccessGrant` sets a grant active whatever its state, so it also starts
one that is still waiting for approval. The console offers it only for a revoked grant. The handler
gains a check that the grant was approved, for every caller.

**Open questions.**

- **Credentials that outlive MCP's limits.** A new service account's key works on the API directly,
  where the mode, the project list and confirmations do not apply. A sign-in provider decides who can
  sign in as whom. A data source's host receives its stored password.
- **Instructions hidden in data.** An agent reads query results and issue text that other people
  wrote. The more it may do, the more such text can cause.
- **Reads that return stored secrets.** Each newly served read needs a check of its response. The last
  check found three.
- **Whether a plain read also joins Read-only.** Reading users and service accounts is a READ in
  every other sense.
- **The project limit.** Under selected projects, a served method with no rule is refused. Each served
  method needs one, and moving a database between projects changes what the limit covers.
- **Workspaces already on Read-write.** They gain every served action on upgrade without choosing it.
  Until Customized, Read-only is the only way to refuse.
- **What the pages say.** Each row changes the MCP settings page, the consent page and the docs. The
  in-console agent runs every READ method without asking.
- **Updates that replace a whole value.** `UpdateDatabaseCatalog` erases whatever the request leaves
  out, so an agent that sends part of a catalog removes the semantic types that masking uses.

### Customized mode (P0)

Customized depends on wider Read-write, whose rows it switches, and follows it at once.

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

### Docs for wider Read-write and Customized (P1)

The MCP docs page, and the `bytebase-mcp` repository where needed, are updated once wider Read-write
and Customized are both done.

- **What each mode allows.** The MCP settings page links to this section of the docs page
  (`https://docs.bytebase.com/integrations/mcp#what-each-mode-allows`), and its table is from before
  wider Read-write. The new table follows the rows in
  [mcp-capability-ladder.md](mcp-capability-ladder.md), with the titles the settings page shows. The
  section keeps its anchor.
- **The actions that ask.** The page lists the actions that ask the user to confirm first, from
  [mcp-wider-read-write.md](mcp-wider-read-write.md#the-actions-that-ask).
- **The consent page.** A picture of it, where the docs have one, shows the short page.
- **Customized.** The page says what the fourth mode adds.
- **The `bytebase-mcp` repository.** What it says about modes, tools and capabilities is checked
  against the server, and corrected where it is now wrong.

If a release ships wider Read-write before Customized is done, the settings page links to an
out-of-date table until this lands. Proposed: the wider Read-write part goes out with that release, and
the Customized part follows.

### Require a read-only data source (P2)

The workaround is to give each instance a read-only data source and turn off "Allow querying the admin
data source". Promote if that is not enough for a release.

### Access change note (P2)

Bytebase remembers the mode and the allowed projects each open session last saw. When they differ on
a later call, that call's result starts with a one-time note. The note says access changed, gives the
mode now, and tells the AI tool to list projects again and tell the user. It builds on allowed
projects.

- **Every tool, in any MCP client.** The note comes with the result of whichever call is next.
- **It never names a project that was removed.**
- **Disabled needs no note.** The refusal already gives the reason.
- **An idle session is not alerted.** AI tools support that only through opt-in previews today.

Its design doc settles the note's wording, and where "last saw" lives on protocol 2026-07-28, which
has no session.

## Setting up and connecting

**Today.** The MCP page gives a command, a button or a config entry for Claude Code, Claude Desktop,
Codex, Copilot CLI, Gemini CLI and VS Code, and a generic entry for others
([mcp-connect-ai-tool.md](mcp-connect-ai-tool.md)). Each client registers itself, then the user signs in
and agrees.

**Industry standard.** [Supabase](https://supabase.com/docs/guides/ai-tools/mcp) and
[Neon](https://neon.com/docs/ai/neon-mcp-server) build the command or config for each client.

**Problem.**

- **The Antigravity app connects, but nothing says how.** It shows a red "Unauthorized" until the user
  finds Authenticate under Plugins, Installed, MCP Servers, then pastes a code back. The page has no
  steps for it.
- **Antigravity's Remote Agents cannot sign in.** They use a second callback address,
  `https://antigravity.google.com/oauth/callback`
  ([Antigravity docs](https://antigravity.google/docs/mcp)), which `isAllowedHostedRedirectURI` does not
  allow. No one has run a Remote Agent against Bytebase.
- **Antigravity setup is by hand.** The user finds a config file, adds an entry and restarts the app.
  Antigravity's Marketplace lists plugins for other database tools, which install from inside the
  app, and none for Bytebase.
- **The page leaves out connectors.** A connector is the simplest way into Claude when the instance is
  reachable from the internet, as Bytebase Cloud is. Only the docs describe it.
- **A tool can break without anyone noticing.** Nothing checks each tool end to end, and a sign-in that
  stops halfway leaves only a registration.

### Google Antigravity (P0)

Replace the Gemini CLI tab with an Antigravity tab that gives the config entry, where to find
Authenticate, and the code to paste back.

Remote Agents stay refused for now. A hosted callback goes on the list only after a sign-in through it
has been tested.

A registration is not a sign-in attempt: the app registers a new client each time it starts, before
anyone clicks Authenticate. Client registrations cannot be used to count failed sign-ins.

### Setup for each AI tool (P2)

- **Test every tool on the page** from a clean machine, up to its first answer. Repeat before each
  release.
- **Offer the connector** beside the config entry when the instance is on Bytebase Cloud. Add a tab for
  a tool only once it passes.
- **Log a sign-in that fails,** with the client's name, so the next broken tool is found by us first.

### Antigravity plugin and server list (P1)

An Antigravity plugin is a folder with a manifest and an MCP server entry
([Antigravity docs](https://antigravity.google/docs/build-plugins)).

- **Ship a Bytebase plugin.** Its server address is a value the plugin asks for when the user turns it
  on, so one plugin serves every self-hosted instance. Sign-in is unchanged.
- **Offer it two ways.** From a public repository, which needs nothing from Google, and from
  Antigravity's Marketplace. Google admits a plugin to the Marketplace through a partner form and
  serves its own copy, so each update goes through Google.
- **Allow the Remote Agents callback before the Marketplace submission,** once a Remote Agent sign-in
  passes. Google's checklist asks a server that limits callback addresses to allow both of
  Antigravity's.
- **Lead the Antigravity tab with the plugin** once it is listed. The config entry stays for users who
  cannot use the Marketplace.

On app 2.41.3 a test plugin asked for the address, then connected to it. A full sign-in through a
plugin, and the address surviving a plugin update, are not tested.

Open:

- The address value has no default. Bytebase Cloud users would type its address, unless Cloud gets a
  plugin of its own.
- Antigravity's list of MCP servers to add is served by Google, and its docs do not say how a server
  gets on it. The partner form is where to ask.

### Registry listing (P1)

The npm package is published. What is left is the registry entries, and marking each tool as reading or
changing data, which vendor directories require.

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

### Short consent page (P1)

The short page lands first, because later enhancements add to the same page. It offers one choice:
Read only, or Read and write.

**Screen.** From top to bottom: the title; the workspace and signed-in account; the two permissions; a
summary of what the connection allows, by category; and the full capability list, folded. The write
caution and the buttons stay in view at phone sizes. This changes decision D10 in the ladder, which
shows every capability row on this page. The summary and the caution are what stays visible in its
place.

**The title names the AI tool,** as in "Connect Google Antigravity to Bytebase". Today every tool gets
the title "Authorization Request", and the name is in the grey line under it. The buttons are Cancel
and Allow access. The labels are fixed, so they fit side by side at phone sizes in every language.

The name is the one the tool registered with, and registering needs no sign-in. The page shows it as
the name the tool gave, not as proof of who is asking. One line above the buttons says so on every
consent page: "Bytebase can't confirm this request comes from Google Antigravity. If you didn't start
it, select Cancel."

**Permission choice.** The grant stores the choice, and every call is held to the narrower of the
workspace mode and the choice.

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

- **The summary carries the difference.** The two labels never change. Below them, each category reads
  "Read only", "Read and write", or the names of the rows allowed when that is only some of them.
- **Writes come with their reads.** Customized ticks the rows a row needs, so a set with writes and no
  reads cannot be saved.
- **The choice outlives a mode change.** A Read only connection never gains writes. A Read and write
  connection follows the workspace. A page that offered no choice stores Read only.

Its design doc settles:

- **Grants with no scope.** Proposed: they follow the workspace mode, as they do now. The comment on
  `DelegatedGrant` says to resolve them most restrictively, which would turn every connection that
  stored no scope read-only on upgrade, against rule 6.
- **A scope the client asks for,** and what it does to the choices shown.

**Later enhancements add their parts.** Skipping confirmations adds a row that folds. Connection
choices adds a projects row. Customized changes what the summary says.

### Connection choices (P2)

The user can limit the connection to some of the projects the admin allows and they can access. The
grant stores them, and each call enforces them.

They can choose in the Connect section, which puts the choice in the connection's address, or on the
consent page. The Connect section offers Read only as well. What the address sets appears on the
consent page without a control, so nothing is asked twice.

**The stricter of the approved choice and the address applies, on every call.** The address often sits
in a file the agent can edit. Narrowing it takes effect on the next call. Widening it does nothing
until the user signs in again and approves it. The rule covers permission, projects and skipped
confirmations.

- **The page shows the result, not the policy behind it.** A project or a skip the admin does not allow
  is left out, with no note. The full list does mark the capabilities this connection lacks, without
  saying why.

Choosing projects has no customer request of its own. It is included because comparable products offer
it, and it reuses the check built for the admin's list.

**Screen.** The short consent page gains a projects row among the rows that fold.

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

- **How the address reaches consent.** It does not today: the 401 reply names one fixed metadata
  address (`buildResourceMetadataURL` in `backend/api/mcp/server.go`), and sign-in refuses a resource
  with a query string (`validateResource` in `backend/api/oauth2/resource.go`). The token's audience
  must stay the plain `/mcp` address. Each supported client needs a test. With one that drops the
  parameters, the consent page asks as usual and no confirmation is skipped.
- **Claude Desktop.** It connects through the `@bytebase/bytebase-mcp` package, which drops the query
  string, so the package needs a release.
- **How a user sees a connection's choices** after consent.
- **A connection whose chosen projects are no longer allowed.** Under rule 1 it reaches none. The same
  holds for an address that names only such projects, and the consent page has to show that.

### Confirming in Claude Desktop (P1)

Its Code tab shows no forms. [BYT-10624](https://linear.app/bytebase/issue/BYT-10624) proposes a card that shows the exact change with Apply and
Cancel. A short trial decides whether the card works there, before any design doc.

### Skipping confirmations (P0)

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
a session correlation ID, and the audit log page shows a badge beside the person on those entries.
Nothing else stores where an action came from. An issue, a comment or an approval made through MCP
looks the same as one made in the console.

**Industry standard.** Products mark the calls that came through MCP or a token:
[Google Cloud](https://docs.cloud.google.com/mcp/audit-logging) gives MCP calls their own service
name, and
[GitHub](https://docs.github.com/en/enterprise-cloud@latest/organizations/keeping-your-organization-secure/managing-security-settings-for-your-organization/identifying-audit-log-events-performed-by-an-access-token)
records the token's type, hash and scopes. Bytebase already meets this. Linear also marks the action
where people read it: a comment made through its MCP server shows "via MCP" beside the author's name.

**Problem.** The exported file drops the MCP fields, and no entry says which data source ran a query.
A reviewer reading an issue cannot see that an AI tool created or approved it for the person named.
None of these blocks anyone.

**Plan.** All three are P2. The export columns are small enough to pick up at any time. Recording the
data source is promoted together with requiring a read-only one, where it shows that the rule works.

### The "via MCP" label (P2)

Bytebase stores that an action came through MCP on the action itself, and shows "via MCP" beside the
person's name wherever that action is shown.

- **Which actions.** The ones someone else later reads and decides on, such as creating an issue,
  approving or rejecting one, and requesting access. Reads and setting changes stay in the audit log.
- **What the label says.** "via MCP", and nothing about the AI tool. The tool's name is the tool's own
  claim, and the audit log entry has it.
- **What stays the same.** The person named is the one who acted, with their own permissions. The
  label adds where the action came from, and changes no check.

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

## Measuring adoption

**Today.** On Bytebase Cloud, the audit log marks every recorded call that came through MCP, so the
workspaces and people who ran a query or made a change through MCP can be counted by week. A sign-in
is stored only while it is valid, so sign-ins have no history. PostHog receives page visits and a few
named clicks from the console, and a weekly export of activity counts from Cloud. Neither has a step
for MCP. A self-hosted server reports nothing about MCP.

**Problem.** Nobody can see how many workspaces open the MCP settings page, connect an AI tool, make a
first call and come back, or at which step they stop. Use that only reads a schema or searches the API
leaves no record at all. So the priorities above rest on walking the journey by hand and on what
customers report, and no enhancement can be checked after it ships.

**Plan.** One enhancement, P0.

### Adoption funnel on PostHog (P0)

The Cloud usage dashboard on PostHog gains a funnel for MCP and the trends beside it.

- **The steps.** A workspace opens the MCP settings page, approves a connection on the consent page,
  makes its first call, and makes a call in a later week. Each step counts workspaces and people.
- **The trends.** Workspaces and people active through MCP each week, new and returning, split by AI
  tool, by mode and by the kind of call: a query, a proposed change, an approval or an administration
  change.
- **Where the steps come from.** The two page steps come from the console, which needs named events
  for approving and cancelling on the consent page. The call steps come from the audit log's MCP mark,
  through the weekly export. Sign-ins are exported each week too, since they are not kept.
- **What is never sent.** No SQL, no name of a database or project, and no email address. A workspace
  is sent as a keyed hash, as the export sends it today.
- **Where the work lands.** Mostly in the dashboard's own repository, which holds the export and the
  charts. This repository gets the consent page events.

Its design doc settles the event names, what use that only reads should record, and whether a
self-hosted server reports anything.

## Pull requests

Each enhancement is one pull request: its design doc, backend and pages.

| # | Pull request | Priority | Starts after |
|---|---|---|---|
| 1 | Antigravity: add its tab | P0 | Now |
| 2 | Allowed projects: design doc, setting, enforcement and settings page | P0 | This plan is approved |
| 6 | Short consent page: design doc, title, summary, folded full list, and the permission choice with its enforcement | P1 | Any time, before 4 |
| 17 | Wider Read-write: design doc with a row and a confirmation rule for every newly served method, then the method classes, confirmations, project-limit rules and page rows | P0 | Design doc: now |
| 4 | Skipping confirmations: design doc, address options in sign-in, setting, enforcement, settings page, Connect option and consent page | P0 | Design doc: now. Build: 2, 6 and 17 |
| 9 | Customized: design doc, row table, enforcement, settings page and consent page | P0 | 2, 6 and 17 |
| 19 | Adoption funnel: design doc, consent page events, the export of MCP steps and the dashboard charts | P0 | Any time |
| 18 | Docs: what each mode allows, the actions that ask, the consent page picture and Customized, and the `bytebase-mcp` repository where needed | P1 | 17 and 9 |
| 7 | Protocol 2026-07-28: design doc and second handler | P1 | Any time, best before 4 |
| 13 | Tool labels for registries | P1 | Any time |
| 14 | Antigravity plugin: design doc, plugin, and the Remote Agents callback once tested | P1 | 1 |
| 8 | Setup: tool tests, connector and failed sign-in log | P2 | 1 |
| 15 | The "via MCP" label: design doc, stored origin and pages | P2 | Any time |
| 16 | Access change note: design doc, what a session last saw, and the note on every tool | P2 | 2 |
| 11 | Connection choices: design doc, projects at sign-in with their enforcement, Connect section and consent page | P2 | 4, 6 and 9 |

The rows are in the order the work starts, and a number is a name that stays when the order changes.
There is no 3, 5, 10 or 12: each was the pages of the pull request before it, and is now part of it.
The short consent page (6) comes before skipping confirmations (4), which adds a row to it.
Wider Read-write (17) comes before skipping confirmations (4) and Customized (9), which both depend on
it: it adds to the actions that ask, which 4 lists, and to the rows that 9 switches. The list in 4 is
final once the design doc of 17 is. Customized follows wider Read-write at once, so that an admin can
allow only part of what it adds. The docs (18) follow wider Read-write and Customized, and change the
docs site and the `bytebase-mcp` repository, not this one. Setup (8) and connection choices (11) follow
Customized. The "via MCP"
label (15) needs none of the others. The access change note (16) follows allowed projects (2). The
adoption funnel (19) needs none of the others, and most of it lands in the dashboard's own repository.

The picker's display has an owner and its own issue. Confirming in Claude Desktop is counted after its
trial. The Antigravity Marketplace listing is a submission to Google, not a pull request.

Skipping confirmations comes before connection choices, so it brings the sign-in change that lets an
address carry options. Connection choices then reuses it. Pull requests 2, 4, 9 and 11 are mostly
sequential, because they change `MCPSetting` or the gate that reads it, and the same pages. None needs
another's behavior, so a design doc can start before the pull requests ahead of it merge. The
Terraform provider and the docs site each need a change for allowed projects, Customized and skipping
confirmations, and the npm package needs one for address options. The docs change for Customized is
part of 18.

## Not planned

- **A Metadata-only preset.** Customized covers it.
- **Making existing users consent again.** It would interrupt them without narrowing anything they
  chose.
- **Refusing writes when a client cannot show a confirmation form.** With Customized, an admin can turn
  direct writes off for every client.
