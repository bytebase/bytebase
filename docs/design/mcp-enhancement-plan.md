# MCP enhancement plan

Status: proposal · 2026-12-16

This plan ranks the next MCP enhancements, says which ones we will not build, and orders the pull
requests for the ones we will. Each enhancement gets its own design doc, which settles its details.
**An MCP call may do only what the workspace's mode, its project list, the connection's mode and the
user's own permissions all allow. Each limit can only narrow the others, and each is checked on every
call.**

## Problem

Verified on `main` at `c703d763b9`:

- **MCP cannot leave a project out.** `MCPSetting` holds one field, `capability`. A person who may
  read two projects in the SQL Editor gives an agent both. A customer's release needs MCP to reach
  only the projects an admin opts in, and has no workaround
  ([BYT-10805](https://linear.app/bytebase/issue/BYT-10805)).
- **The modes are all or nothing.** `mcpServingClasses` in `backend/api/auth/mcp_ceiling.go` maps a
  mode to whole method classes. An admin cannot allow proposing a change while refusing direct
  writes, or allow schemas without data.
- **The mode a connection asks for does nothing.** The OAuth grant stores `mcp:read-only` or
  `mcp:read-write`, and nothing enforces it (`DelegatedGrant` in `backend/common/context.go`). To let
  one agent write, an admin has to let every agent write.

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

## Priorities

| Priority | An enhancement gets it when |
|---|---|
| P0 | A customer's release is blocked with no workaround, or a security control does not do what it says |
| P1 | A customer asked for it and has no workaround, or it is a decision above |
| P2 | There is a workaround, or the need is only plausible. It waits for its trigger |
| P3 | Nobody has asked, and something simpler covers the risk |

| Enhancement | Priority | Reason, or what would promote it |
|---|---|---|
| Admin project list | P0 | Blocks a release, no workaround ([BYT-10805](https://linear.app/bytebase/issue/BYT-10805)) |
| Customized mode | P1 | Decided above |
| Connection mode | P1 | Requested by a customer. The workspace mode is the only control today, and it is shared by every connection |
| Require a read-only data source ([BYT-10622](https://linear.app/bytebase/issue/BYT-10622)) | P2 | Workaround: give each instance a read-only data source and turn off "Allow querying the admin data source". Promote if that is not enough for a release |
| Record the data source that ran a query | P2 | Promote with the row above |
| MCP columns in the audit log export ([BYT-10787](https://linear.app/bytebase/issue/BYT-10787)) | P2 | The audit log already marks MCP calls |
| Serve protocol 2026-07-28 ([BYT-10734](https://linear.app/bytebase/issue/BYT-10734)) | P2 | Promote if a supported client stops falling back to the version we serve, or if tools must be listed before sign-in |
| List and revoke single connections | P3 | Promote if a customer's security review requires it |

## Scope

### Admin project list

`MCPSetting` gains a choice of all projects, the default, or selected projects. Under selected
projects, a new project is excluded until an admin adds it. The list limits discovery, schemas,
queries and every other call that names a project or something in one.

Its design doc settles:

- **Cross-database statements.** Two projects can share an instance. The query check evaluates a
  referenced database against the request project's policy
  (`accessCheckWithGrantedTargets` in `backend/api/v1/sql_service.go`), so the list needs the project
  of every database a statement touches. Rule 3 decides the engines where those cannot be resolved.
- **Workspace-wide lists and instance metadata,** which can name an excluded database.
- **Rolling upgrades.** A server that predates the field ignores it, because stored settings are
  decoded with unknown fields discarded. An older server does refuse an unknown mode.

### Customized mode

The capability rows in [mcp-capability-ladder.md](mcp-capability-ladder.md) become checkboxes, and
the server gets a table from each row to its methods, which the gate reads. Today that table exists
only in the document. This replaces the ladder's earlier idea of showing the modes as presets with a
Custom chip.

Its design doc settles:

- **Which rows split.** Reading schemas and reading data share a row today and must separate.
- **Which rows need another row** to be useful.
- **The SQL check.** The read-only statement check runs only when the mode is Read-only
  (`mcpReadOnlyClampApplies` in `backend/api/v1/mcp_sql_clamp.go`). Under Customized it must run
  whenever "Run DML and DDL statements" is off.
- **Rows added later.** Proposed: off in a workspace that already uses Customized.

### Connection mode

When the workspace allows more than reading, the consent page offers Read-only or everything the
workspace allows. The choice is stored in the grant's existing scope and enforced on each call.
Widening it takes a new consent.

Its design doc settles:

- **Grants with no scope.** Proposed: they follow the workspace mode, as they do now. The comment on
  `DelegatedGrant` says to resolve them most restrictively, which would turn every connection that
  stored no scope read-only on upgrade, against rule 6.
- **Which choice is preselected.** Proposed: Read-only.

## Reductions

- **Freeze the admin tools.** `administer_workspace` and the masking exemption and just-in-time
  access tools get bug fixes, and no new actions or form layouts, until there is evidence of use.
- **Remove the `bb.oauth2.access` audience** (P2). No current release mints it. First confirm that no
  supported upgrade path runs a release that does beside a new one.

## Pull requests

Each enhancement's design doc ships in the same pull request as its first code. The count is an
estimate until each design doc has its own slice plan.

| # | Pull request | Priority | Starts after |
|---|---|---|---|
| 1 | Consent page layout, already built on a branch | P1 | Any time, before 6 |
| 2 | Project list: design doc, setting and enforcement | P0 | This plan is approved |
| 3 | Project list: settings page | P0 | 2 |
| 4 | Customized: design doc, row table and enforcement | P1 | 2. The doc can be written alongside it |
| 5 | Customized: settings and consent pages | P1 | 3 and 4 |
| 6 | Connection mode: design doc, consent page and enforcement | P1 | 1 and 5 |

The order is sequential because all three change `MCPSetting` or the gate that reads it, and the same
pages. The Terraform provider and the docs site each need a change for the project list and for
Customized.

## Not planned

- **A Metadata-only preset.** Customized covers it.
- **Choosing projects at consent.** The request is for admin control, which the project list gives.
- **Making existing users consent again.** It would interrupt them without narrowing anything they
  chose.
- **Refusing writes when a client cannot show a confirmation form.** A customer asked for fewer
  confirmations, not more ([BYT-10559](https://linear.app/bytebase/issue/BYT-10559)). With
  Customized, an admin can turn direct writes off for every client.
- **A grant ID now, for later revocation.** The grant's stored config can gain one without a
  migration.
