# MCP consent page: short, with a permission and a projects choice

Status: implemented in this pull request · 2026-12-23 (layout accepted 2026-11-30, title 2026-12-18, short page and permission
choice 2026-12-20, projects 2026-12-21, Customized 2026-12-27)

The OAuth consent page for MCP sessions (`/oauth2/consent`) is the page a person sees when an AI tool
asks to connect to Bytebase. **It becomes a short page: the title names the AI tool, the person picks
Read only or Read and write and which projects, and the capability list folds. The caution and the buttons stay on screen. The choices are stored with the
connection and enforced on every MCP call.**

This is plan PR 6 of the MCP enhancement plan ([#22430](https://github.com/bytebase/bytebase/pull/22430)),
with the projects choice of plan PR 11.
It changes D10 of [mcp-capability-ladder.md](mcp-capability-ladder.md), which shows every capability
row on this page. Mock-ups and the prototype are kept outside the repo.

## Problem

Measured on 2026-11-30 at 06242a01b9, in Chromium, English, one workspace. "Below" is how far the
bottom of Allow access is under the window's bottom edge on load.

| Window | Read-only | Read-write |
|---|---|---|
| 375 x 667 | 909px below | 1,223px below |
| 1195 x 896 | 252px below | 350px below |
| 1280 x 667 | 481px below | 579px below |

- **The decision is off screen.** The page is one column with the buttons as its last child, after
  every capability row. The Read-write caution sits with the list, so it is off screen too.
- **The page is long and offers no choice.** It lists all 13 capabilities, so the part that matters
  is easy to miss, and the person can only take the workspace's mode or refuse.
- **Every connection shares the workspace mode.** To let one AI tool write, an admin has to let every
  AI tool write. The grant already stores `mcp:read-only` or `mcp:read-write` when a client asks for
  one: as `scope` on the authorization code and the refresh token (`proto/store/store/oauth2.proto`),
  carried through every refresh into the access token's claims (`backend/api/oauth2/token.go`) and
  into the audit log. Nothing enforces it (`DelegatedGrant` in `backend/common/context.go`). AI tools
  rarely send one: neither the 401 (`unauthorized` in `backend/api/mcp/server.go`) nor the metadata
  advertises scopes.
- **The title does not name the AI tool.** Every tool gets "Authorization Request", with its name in a
  gray line under it. Claude Desktop appears as "claude-ai via Bytebase MCP".
- **Nothing says the name is unverified,** and the page never names the signed-in account.

## Principle

> The page asks what this AI tool may do, and where, and shows the risk beside the buttons. Both
> questions open answered, and detail is one click away, never in the way of the decision.

## Model

The card has three parts, in this order in the DOM, by keyboard and on screen.

| Part | Holds |
|---|---|
| Header | Logo, the title naming the AI tool, the workspace, the signed-in account |
| Body | Permission, then two folds: projects, and the capabilities |
| Footer | The bound caption, under Read and write the caution, the name line where Bytebase cannot confirm the tool (D10), then Cancel and Allow access |

"Window" is the visible area, without a phone browser's toolbars. Invariants, in every supported
locale and for windows at least 320px wide:

- **I1** On load, in a window at least 30rem high, the whole footer is inside the window, whatever
  name the client registered.
- **I2** On the card with a grant to offer, in a window at least 40rem high, the header stays on screen
  while the body scrolls, unless that would leave the body less than 6rem (D1).
- **I3** Scrolling reaches the last line of the body, clear of the footer.
- **I4** The page does not scroll sideways.
- **I5** The card is min(672px, window width - 32px) wide and centered, as before.
- **I6** The body is a tab stop with a name only while it scrolls on its own. The keyboard order is
  the workspace switcher where there is one, the body while it is a tab stop, the permission choice
  where there is one, the projects toggle and, while it is open, its controls, the capabilities toggle
  and, while it is open, its switch, Cancel, Allow access.
- **I7** On the card with a grant to offer, the title is "Connect <AI tool> to Bytebase", where
  <AI tool> is the name of D7, and only the title and the name line (D10) name the tool. The name is plain
  text: no icon, mark or wording says Bytebase checked it, whether or not the name line shows.
- **I8** The mode the page shows as chosen when Allow access is pressed is the mode stored on the
  grant, and, once every replica runs this release, no MCP call on that grant does more than the
  narrower of that mode and the workspace's.
- **I9** The projects the page shows as chosen when Allow access is pressed are the projects stored on
  the grant, and, once every replica runs this release, no MCP call on that grant reaches a project
  outside them, or outside the ones the workspace allows.

## Decisions

### Layout

**D1 · Window height picks what stays.** Nothing asks for a device.

| Window height | What scrolls | What stays |
|---|---|---|
| 40rem and up | The body, and only if it does not fit | Header and footer |
| 30rem to 40rem | The page | Footer |
| Under 30rem | The page | Nothing; the footer is at the end of the page |

Below 40rem the header and the footer together leave too little of the body. The body keeps at least
6rem in any window; where the header and footer leave less, the page scrolls as in the second row.
Below 30rem, which is a laptop at 200% zoom or a phone on its side, a pinned footer would take most of
the window. Rejected: a decision column beside the body, which puts Allow before the choice by
keyboard; a second step, since the approval stays one decision.

**D2 · The caution is a strip across the card, above the buttons, and the two move as one block.**
Whatever keeps or moves the buttons keeps or moves the caution.

**D3 · Allow does not wait for scrolling or for the full list to open.** Neither shows that anyone
read anything, and the server enforces the mode either way.

**D4 · On the card with a grant to offer, the header's height is bounded.** Client registration is
unauthenticated and takes a name of up to 200 bytes (`backend/api/oauth2/register.go`). In the title,
the name takes at most two lines, then an ellipsis; the rest of the title is always shown. A name
without spaces breaks, and its writing direction does not reorder the title. The name line of D10
shows the same name under the same bound. The workspace title and the account stay on one line each
and truncate, in the switcher too.

**D5 · One column at every width, at two densities.** Below 640px the rows are tight and the header's
label and value stack. From 640px they sit side by side and the buttons are at the right. Text is the same
size at both: the title is 18px, the size of a panel title above 16px headings, which include the label
of each fold, and the other labels are 14px. A page title's 24px leaves the body under the 6rem of D1 at
375 x 667 in Spanish.

**D6 · The logo yields first.** It sits in the header. Below 640px wide it is hidden in windows under
44rem high.

**D7 · The page names the AI tool by where its sign-in returns, then by what it registered.** Where
the sign-in returns to a company's site Bytebase lists (D10), the name is the list's, whatever the tool
registered. Elsewhere the page names Claude's apps as their users know them, and shows anything else as
registered.

| Registered name | Sent by | Shown as |
|---|---|---|
| `Claude Code (<server name>)` | Claude Code, connecting directly | Claude Code |
| `Claude via Bytebase MCP` | Claude Desktop, through `@bytebase/bytebase-mcp` 0.1.1 | Claude Desktop |
| `claude-ai via Bytebase MCP` | Claude Desktop, through `@bytebase/bytebase-mcp` 0.1.0 | Claude Desktop |

The mapping lets no client claim a name it could not already register.

**D8 · The cards with nothing to grant keep their content and get the same footer.** MCP disabled and
policy unreadable keep their title, description and lines under the same header; the title of D9 is
only for the card with a grant to offer. At 40rem and up the page scrolls and the footer stays, as in
the second row of D1. The disabled card's footer holds Close and its ask-an-admin line. Loading and
error keep today's card, with the logo above it.

### What the page says

**D9 · The title names the AI tool, and the buttons are Cancel and Allow access** (Peter Zhu,
2026-12-18 and 2026-12-20). "Connect Google Antigravity to Bytebase" replaces "Authorization Request"
and the gray "is requesting access to your account" line. Each locale places the name in its own word
order. The labels never change, so they fit side by side on a phone in every locale. Cancel, not Deny:
the person started this and is backing out of it, and it sends the same `access_denied` as before.
Rejected: the name in Allow ("Allow Google Antigravity"), which takes a row of its own on a phone for a
long name.

**D10 · The name line, above the buttons, says the name is unverified** (Peter Zhu, 2026-12-20): "Bytebase
can't confirm this request comes from <AI tool>. If you didn't start it, select Cancel." The name is
what the tool registered, and registering needs no sign-in. The line shows only where Bytebase cannot
confirm the tool (Peter Zhu, 2026-12-21), so that it means something when it does.

| The sign-in returns to | Name | Name line |
|---|---|---|
| `https://claude.ai` | Claude | No |
| `https://chatgpt.com` | ChatGPT | No |
| `https://www.cursor.com` | Cursor | No |
| `https://antigravity.google` | Google Antigravity | No |
| `https://vscode.dev`, `https://insiders.vscode.dev` | VS Code | No |
| This computer (`localhost`, `127.0.0.1`, `::1`) | As registered | Yes |
| An app link (`cursor://`, `vscode://`, `jetbrains://`) | As registered | Yes |
| Anything else | As registered | Yes |

The approval reaches only the address the sign-in returns to, which the server holds to the ones the
tool registered. At a listed site only that company receives it, so the site's own name is the one to
show. On the person's computer no server can tell which program is listening, and any app can claim an
app link; the MCP specification asks for a warning on `localhost`-only addresses for this reason. The
line is about which tool asks: it does not say the person started the request. The list is a subset of
the sites registration accepts (`isAllowedHostedRedirectURI` in `backend/api/oauth2/oauth2.go`); a site
added there and not here keeps the line, so the two drifting apart is safe. Rejected: showing the line
on every card, which teaches people to skip it.

**D11 · Every card's header names the workspace and the signed-in account.** "Workspace" with its
title, or the switcher where there is one, which a screen reader announces by that label, and "Signed
in as" with the account's email. A person with two accounts sees which one the AI tool will act as.

**D12 · The capability list is folded, with no summary above it** (revised 2026-12-23, with
[mcp-wider-read-write.md](mcp-wider-read-write.md)). This changes D10 of
[mcp-capability-ladder.md](mcp-capability-ladder.md).

- **"Capabilities"** is folded on load. Its toggle shows "All 25" when every row is allowed, and "N of
  25" otherwise, with the arrow at the right, like the Projects row.
- **Opened, it is the settings page's list** (Peter Zhu, 2026-12-28): the allowed rows only, in three
  groups that each say how many of their rows are allowed, and a switch above them that adds the rest
  and "Never allowed over MCP". One component renders both pages. D2 of
  [mcp-capability-ladder.md](mcp-capability-ladder.md) describes it. The person approving wants to know
  what the AI tool will be able to do, and the page has to stay short on a phone.
- **"Not allowed" covers two causes:** what the workspace's policy refuses, and what the person gave up
  by picking Read only. The switch shows them together. It keeps its state when the permission changes.
- **No summary.** Until 2026-12-23 "What this allows" repeated the picked permission once per
  category. It added no fact to the choice above it, and the caution names what matters most.
- **The bound and audit lines become one caption,** "Limited by your own Bytebase permissions.
  Recorded in the audit log.", on this page only. It stays pinned with the buttons, where the ladder's
  D10 placed the two lines, so it is read before Allow (Peter Zhu, 2026-12-02).

What it costs: the list moves behind a click, and the ladder showed all of it on purpose. The
permission, the caption and the caution always show.

### The permission choice

**D13 · The person picks Read only or Read and write, when there is a choice.**

| The workspace | The client asked for | The page shows |
|---|---|---|
| Read-write | Nothing, `mcp:read-write`, or both | "Permission" with Read only and Read and write, Read and write selected |
| Read-write | `mcp:read-only` | "Permission: Read only", no control |
| Read-only | Anything | "Permission: Read only", no control |
| [Customized](mcp-customized-mode.md) with a write row | As for Read-write | As for Read-write. The list and the caution cover only what the policy allows, and the page does not name the mode |
| Customized with read rows only | Anything | "Permission: Read only", no control |
| Disabled | Anything | The card that says MCP is off, as today |

Each option has one line under it: Read only "Reads what this workspace allows.", Read and write
"Also makes the changes this workspace allows." Read only promises what the gate and the SQL clamp
enforce, not that no statement can have an effect (see `mcp_sql_clamp.go`). The list's count and
the caution follow the selection. Read and write is selected first (Peter Zhu, 2026-12-21): it is what
the workspace allows and what such a connection gets today, and the person narrows it to Read only.
The caution is therefore on screen when the page opens.

**D14 · The page posts the mode it showed as chosen, and the grant stores it.** The consent form sends
`scope=mcp:read-only` or `scope=mcp:read-write`, one mode, instead of forwarding the client's request;
with projects picked, it adds the marker of D20. A page with no control posts `mcp:read-only`. It is
posted once: both buttons are disabled from then on, until the person comes back to the page with the
browser's Back. The authorization endpoint already re-validates the posted scope and stores it on the
code; the mode changes nothing else there. The server does not hold the posted mode to the client's
request: the person may only narrow what their workspace allows, and the workspace mode caps it either
way.

**D15 · Every MCP call is held to the narrower of the workspace mode and the grant's mode.**

| Workspace mode | Grant's mode | Effective |
|---|---|---|
| Read-write | `mcp:read-write`, or none | Read-write |
| Read-write | `mcp:read-only`, or one this build does not know | Read-only |
| Read-only | Any | Read-only |
| Customized | `mcp:read-write`, or none | The rows the policy allows |
| Customized | `mcp:read-only`, or one this build does not know | The read rows among them |
| Disabled | Any | Refused, as today |

- **The grant is a limit of its own, applied beside the workspace's setting and never written into
  it.** The setting is the workspace's policy: where it stores the mode can change, and it can carry
  other limits, such as the projects MCP may reach (`mcp-allowed-projects.md`, PR #22482). So a Read
  only grant holds whatever shape the setting takes, and every other limit in it still applies.
- **Every point that holds a delegated MCP request against the ceiling applies both.** The per-request
  gate (`backend/api/v1/mcp_gate.go`) and the check before a tool asks to confirm a write
  (`backend/api/mcp/tool_confirm.go`) share one function in `backend/api/auth/mcp_ceiling.go`: a method
  the workspace serves is still refused when a Read only grant does not serve it. The gate stamps the
  workspace's setting unchanged, and the SQL clamp (`mcp_sql_clamp.go`) applies when the workspace or
  the grant is Read only. A Read only grant then refuses WRITE methods and holds `SQLService/Query` to
  reads, exactly as a Read-only workspace does today.
- **An MCP caller reading server info sees the effective mode.** `actuatorMCPSetting`
  (`backend/api/v1/actuator_service.go`) narrows the mode in its answer, so an AI tool is told what it
  may do. The consent page, the token endpoint, the settings page and the in-console agent are not
  MCP calls and read the workspace mode unnarrowed.
- **A grant whose mode this build does not know is held to reads.** No build stores one today. A newer
  one may add a narrower mode, and an older replica can serve that grant during an upgrade or a
  rollback, so an unknown mode never counts as Read and write. An unknown workspace mode is refused
  for the same reason (`ClassifyMCPCeiling`).
- **A grant with no stored mode follows the workspace,** as it does today. These are most existing
  connections: every grant from a client that sent no scope. (Grants made before resources were
  bound are already refused at refresh and reconnect; `legacyGrantFailure` in `token.go`.) This
  overrides the comment on `DelegatedGrant`, which says to resolve them most restrictively; that would
  turn every such connection read-only on upgrade. The comment is rewritten with this rule.
- **The grant's mode never widens** (Peter Zhu, 2026-12-20). A Read only connection, including one
  approved where the page offered no choice, stays Read only when the admin later moves the workspace
  to Read-write; to write, the person connects again and picks Read and write. The page showed Read
  only, so nothing gains writes the person did not see. A Read and
  write connection follows the workspace down and back up.

**D16 · A refusal names its cause.** When the workspace is Read-only, the refusal reads as today,
whatever the grant's mode: raising the workspace is the first thing that has to change. When only the
grant is Read only, the refusal says the connection was approved as Read only, that connecting again
and choosing Read and write would allow it where the consent page offers that choice, and that the
action can be done in the console. This holds for the gate, the SQL clamp and the confirm check, and
each keeps the audit record it writes today.

**D17 · The token endpoint gives the stored mode, and does not refuse a client for asking for more.**
A client that sent a scope may resend it when it exchanges the code or refreshes. After the person
picks Read only, that resent `mcp:read-write` is more than was granted, which RFC 6749 §6 does not
allow a client to ask for; refusing it would break the connection over the client's habit, so the
endpoint answers with what was granted instead. A token request
whose scope resolves to the stored mode or a wider one gets the stored mode, echoed in the response's
`scope` as RFC 6749 §3.3 requires. A narrower scope is refused as today: changing the mode happens on
the consent page. A grant with no stored mode takes any request and answers with no scope, as today,
and follows the workspace (D15).

### The projects choice

**D18 · The person can hold the connection to some projects** (Peter Zhu, 2026-12-21). "Projects" is
a fold above the full list, closed on load. Its toggle shows the choice, so the closed row is enough to
decide by.

| The choice | The toggle shows | Opened |
|---|---|---|
| All, as on load | "All available" | The switch on, then the names of the available projects |
| Some, one picked | The project's title | The switch off, then one row: "Add projects", and a label for each pick |
| Some, several picked | "N projects" | Same |
| Some, none picked | "Pick at least one", as an error | The switch off and "Add projects"; Allow access is disabled and refers to this line |

- **Picking works as on the admin's MCP page** (Peter Zhu, 2026-12-22), with the same component. "Add
  projects" comes first in the row, so no pick pushes it along (Peter Zhu, 2026-12-28). It opens a panel
  with a search box and a checkbox for each available project. The panel stays at its button and inside
  the window while the picks make the page taller.
- **Each pick is a small label with a button that removes it** (Peter Zhu, 2026-12-22), under the switch
  and wrapping like the names shown while it is on. The admin page shows the same labels (Peter Zhu,
  2026-12-28). In a 375px window three picks took 265px as a table and take about 114px as labels, and the
  body has about 170px there. Considered and not taken: a two-row box that scrolls, which hides most
  picks, and one line of names, which cuts them off and needs the panel to remove one. A long name wraps,
  picks that share a title also show their ID, and a project with a blank title is named by its ID
  everywhere on the page.
- **The default project comes last,** as on the admin page (Peter Zhu, 2026-12-22): in the panel, below a
  line, in view while the list above it scrolls, and before every page is loaded; among the names under
  the switch; and among the picks. It holds what nobody assigned, so it is rarely the one to pick. The
  admin page always offers it. Here it may not be available, so the page asks for it apart from the paged
  list, by the same rules (D19), and shows it only if it comes back.
- **Every project the form posts is on the page,** whatever the search holds and however many pages are
  loaded: the list of picks comes from the picks, never from the search.
- **The names under the switch are never a search's result,** since only the panel searches.
- **"Available" means projects the workspace allows MCP to reach and this person can open.** The page
  lists only those, so it shows the result and not the policy: it does not say that a project was left
  out, nor name one. A person with none available sees that said, and can still connect.
- **The switch reads "All available projects", with "Includes projects you can access later."** Off, the
  line reads "Only the projects you pick. Workspace settings, users and roles are not limited.": a project limit
  covers projects and what they hold, while workspace configuration stays under the mode and the person's
  permissions (R3 of [mcp-allowed-projects.md](mcp-allowed-projects.md)). Where the policy allows none of
  those, the line is its first sentence alone. It is on by default: that is what a connection gets today,
  and most people have no reason to narrow it.
- **At most 50 can be picked.** The access token carries the list on every request, and proxies commonly
  refuse a header line over 8 KB; 50 IDs of the longest kind stay under it. At 50 the other checkboxes
  are disabled and a line in the panel says why.
- **A list that fails to load** says so with a retry, in the panel too, and leaves the switch usable. A
  search with no match offers to clear it. The previous rows, the default project's too, go when a new
  search starts, not when it is answered.

**D19 · The page reads the available projects with `SearchProjects`,** with a new request field
`mcp_only`: only projects the workspace allows MCP to reach. `SearchProjects` returns only projects the
caller may open. `ListProjects` does not serve this: it needs only `bb.projects.list`, which a custom role
can hold without `bb.projects.get`. Under a workspace list, the caller's permission is checked on that list
before paging, so neither the rows nor the page token tell a member that a project they cannot see is
allowed. That is why actuator info leaves the list out. A workspace setting this release cannot read
allows no project.

**D20 · The form posts one `project` field for each picked project, and none for all.** The grant
stores IDs. The authorization endpoint answers `invalid_request` to more than 50 and to a malformed
name: one that is not `projects/{id}`, the wildcard `projects/-`, or an ID that is over 100 bytes, is not
UTF-8 or holds a control character. It drops duplicates. It does not check that each is available: a
grant only narrows, so a project the workspace or the person's roles do not allow stays out of reach
whatever the grant says.

A server that predates this field would drop it while exchanging or refreshing, and the connection
would reach every project from then on. So a grant held to projects stores its resource inside the new
message and leaves the old field empty:

```proto
// On OAuth2AuthorizationCodeConfig and OAuth2RefreshTokenConfig.
message OAuth2ProjectLimit {
  string resource = 1;           // what the config's own resource holds otherwise
  repeated string projects = 2;  // project resource IDs
}
```

Every release since 3.22.1 refuses a grant with no resource, before consuming it, and asks the client
to sign in again (`legacyGrantFailure`).

The approval itself can reach such a server too, while an upgrade runs both releases: it would ignore
`project` and store a grant with no limit, for good. So a form that posts projects also posts the scope
`mcp:selected-projects` beside the mode. An old server refuses a scope it does not know, and the client
gets an error instead of a wider connection. The authorization endpoint takes the two only together, and
the marker is never stored, advertised, or accepted from a client.

| The approval reaches | The code or refresh token reaches | Result |
|---|---|---|
| The new release | The new release | Held to the picks |
| The new release | An old one | Refused; the person connects again |
| An old one | Neither: no code is issued | Refused; the person connects again |

An access token already issued is still served without the limit by an old replica until the upgrade
ends, as for the mode.

**D21 · Every MCP call is held to the projects both the workspace and the grant allow.** The grant's
list goes through the limit of [mcp-allowed-projects.md](mcp-allowed-projects.md), with the same rules:

| The workspace | The grant | MCP reaches |
|---|---|---|
| All projects | None stored | Every project, as today |
| All projects | Some | The grant's |
| Selected projects | None stored | The workspace's, and follows it |
| Selected projects | Some | Those in both. None in both reaches none, never all |

- **One place decides:** `newMCPProjectLimit` in `backend/api/v1/mcp_project_limit.go`, which the
  interceptor, the statement check, the change check and the check before a confirmation all use. The
  workspace's setting is stamped unchanged, as for the mode (D15).
- **The rules bring their refusals.** On an instance shared with a project outside the limit, a
  connection held to some projects is refused what a limited workspace is refused: writes, changes,
  syncs, and statements whose databases cannot be placed.
- **A refusal names its cause,** as in D16. Held by the workspace alone, it reads as today. Held by the
  grant alone, it says the connection was not approved for the project and that connecting again lets
  the person choose it. Held by both, it says both. The note on a filtered list, and a database name
  that matches only what was left out, follow the same rule. What is refused under any limit, such as
  adding an instance, says to leave all available projects on, since no pick would allow it. Held by both,
  it says that an admin has to allow all projects first, since lifting one limit leaves the other.
- **Server info tells an MCP caller `SELECTED_PROJECTS`** when either limits it, and still no list.
- **The list is part of the session's identity** (`sessionFingerprint`), so a grant approved anew with
  other projects cannot continue a session opened under the old one.

### Motion

**D22 · What a click adds or removes grows or shrinks into place** (Peter Zhu, 2026-12-22). The card is
centered, so a height that changes in one frame moves the whole card in that frame.

| What changes | How it moves |
|---|---|
| A fold opens or closes; the caution strip, or a row that follows the permission, comes or goes | Its height eases |
| The content of an open fold changes: the switch, a pick, the names arriving | Its height eases |
| The words that follow a choice: a fold's value, the line under the switch | The new words fade in, 150ms |
| The "Add projects" panel | It fades and grows from its button, 150ms |

- **A height eases over the part a person can see.** The full list is longer than the window, and the
  card stops growing at the window's height. Eased over its whole length, the list would spend most of
  the move below the fold and the card would jump. So a move ends, or starts, at the footer's edge.
- **A longer move takes longer:** from about 160ms for a line to at most 300ms, and a quarter less on the
  way out.
- **Rows that change sides swap at once.** With the not allowed rows shown, picking Read only moves rows
  from one part of a group to the other. Only the fold's height eases, once and one way.
- **A fold that opens or closes is always full:** it shows its content cut at its edge, never an empty
  band.
- **One click is one move.** All the sections a click changes are measured together, before any of them
  moves, and move for the same time, so the card never shrinks and grows back. A section that reaches
  past the footer before and after changes without a move, since no one can see its end. What holds a fold
  follows the fold's move to its end, and does not start one of its own.
- **What scrolls can change with the choice** (D1), as the caution strip comes or goes on a small phone.
  The new scroller takes over the old one's offset, so the option a person picked stays where it was,
  or just below the header where that would cover it. What a person has scrolled away stays away.
- **The row a person clicked stays put** once the card fills the window, while what it opened grows below
  it, however late the names arrive. A smaller card is centered and grows both ways, so there the row
  glides up with it.
- **What is closing is out of reach** of the keyboard and of screen readers from the click on.
- **A shorter page keeps its scroll offset** until the move uses it up, so the switch stays under the
  finger too. This holds for whatever makes a section shorter: a choice, a second change during the move,
  or an answer that arrives, such as the last page of names.
- Nothing moves on load, on a window resize, or for a person who asked their system for less motion.
  That includes what the resize leads to, such as another scroller (D1) that rewraps the text.
  Only the window tells a resize: a scrollbar that comes or goes with a click also changes the width, and
  the click still moves.
- A second click during a move starts from where the move is.
- The choice itself is never delayed: what the form posts and whether Allow access works change at once.
- **A new section moves the same way without code of its own.** A row that folds is an `MCPConsentFold`.
  Anything that comes and goes sits in an `MCPReveal`, with its rule and spacing inside, so that
  nothing is left when it is gone. "Skip confirmations"
  ([#22496](https://github.com/bytebase/bytebase/pull/22496)) is both. The motion test opens and closes
  every fold it finds, so it covers a new row without a change.

## States

| State | Header | Body | Footer |
|---|---|---|---|
| Read-write workspace, Read and write selected (as opened) | Title, workspace, account | Permission choice, "All 25" | Caption, caution, name line (D10), Cancel, Allow access |
| Read-write workspace, Read only selected | Same | Permission choice, "N of 25" | Caption, name line (D10), Cancel, Allow access |
| Read-only workspace, or the client asked for read-only | Same | "Permission: Read only", "N of 25" | Caption, name line (D10), Cancel, Allow access |
| Projects opened, any of the above | Same | The switch, then the available projects or the picks (D18) | Same; Allow access disabled while none is picked |
| MCP disabled | Title, description, workspace, account | Its two lines | Close, ask-an-admin line |
| Policy unreadable | Title, description, workspace, account | The error line, with Check again inside it where there is one, then its one line | Close |
| Loading, error | Today's card | | |

## Scope

One PR: this doc first, then the code.

- **Docs.** This file; D10 and the consent row of States in `mcp-capability-ladder.md`, which now
  point here for the fold; the user docs' consent screenshot is a docs-site follow-up.
- **Backend.**
  - `backend/api/auth/mcp_ceiling.go`: the grant's limit of D15, and the refusal wording of D16.
  - `backend/api/v1/mcp_gate.go`, `mcp_sql_clamp.go`, `actuator_service.go` and
    `backend/api/mcp/tool_confirm.go` apply it; none of them changes the workspace's setting.
  - `backend/api/oauth2/resource.go`: `checkConsentedScope` admits a wider request and the token
    response echoes the stored mode (D17); the comments on it and on `canonicalizeScope` stop saying
    clients ask for every mode. `backend/common/context.go`: the `DelegatedGrant` comment (D15).
  - `backend/api/mcp/server.go`: `serverInstructions` says DML and DDL run "when the workspace's MCP
    access policy is Read-write"; it names the connection's permission too, since the instructions
    are the same for every session.
  - Tests in their owning packages: the table of D15 as a pure-function test; the gate stamping the
    workspace's setting unchanged under a Read only grant; the gate refusing a WRITE method and the
    clamp refusing a write statement for a Read only grant in a Read-write workspace, each with
    D16's wording for both causes; the confirm check refusing before it asks; server info returning
    the effective mode to an MCP caller; the token endpoint taking an equal, a wider and a narrower
    scope (D17); the authorization endpoint storing the posted mode.
  - Projects (D19 to D21): `mcp_only` in `proto/v1/v1/project_service.proto` and `project_service.go`;
    `proto/store/store/oauth2.proto`, `authorize.go`, `resource.go` and `token.go` store and re-issue the
    list; the access token, the delegated credential and `DelegatedGrant` carry it; `mcp_project_limit*.go`
    apply it. Tests: each row of D21's table as a pure-function test, and through the interceptor with a
    project of each kind; the refusal's three wordings; a config with a list read by the old release's
    rule; the list surviving a refresh; the form's scope refused by the old release's rule, and projects and marker
    refused apart; `mcp_only` leaving out a project the caller cannot open, from the page token too.
  - `backend/tests`: each test mints the grant for the layer it tests. `mintMCPOAuthToken` consents
    to `mcp:read-write`, so a write succeeds or is refused later (ACL, masking, the workspace). The
    grant's own refusal is tested at the gate, clamp and confirm layers above and in the browser.
- **Frontend**, in `frontend/src/routes/auth/`: `OAuth2ConsentPage.tsx`, `MCPConsentCard.tsx`,
  `MCPConsentCeiling.tsx`, `consentClientName.ts`, and the fold, reusing
  `frontend/src/components/mcp/MCPCapabilityList.tsx` and the rows' categories in
  `mcpCapabilityRows.ts`. Strings in every locale file: the title, Cancel, the name line, the
  account row, the permission options, the fold's count, the
  caption, the projects fold. The settings page's "applies to every session's next request" (`settings.mcp.policy.saved`,
  `settings.mcp.policy.tightening` and `settings.mcp.policy.tightening-change`) is no longer true of
  Read only connections after a raise, and all three say so. The ladder doc's consent and footer
  entries (D2, D4, D10, Copy, States) follow D12 and D15.
  - Component tests in `OAuth2ConsentPage.test.tsx`: each row of D13, the posted scope for each choice
    (D14), the count following the choice, the title and name line naming the tool, and
    each row of D10,
    (I7) under D4's bound, the header naming the account; each row of D18's table, and the posted
    `project` fields for each (D20).
  - Browser tests in `frontend/tests/e2e/oauth2-consent/oauth2-consent.spec.ts`: I1 to I6 at the heights
    of D1 in both choices, in English and in Spanish, the longest locale, with the full list closed and
    open; a hostile client name held to D4 in the title and the name line at 320px wide and 30rem high;
    the two cards of D8 at 568px high. `workspace-mcp-consent.spec.ts` finds Cancel and the
    permission instead of Deny and the mode title, keeps its callback and token checks, and connects
    as Read only in a Read-write workspace and has a write refused (D15), and connects with one
    project picked and has another refused (D21).
- **Release note.** Three things change for existing and new connections:
  - A connection whose AI tool or sign-in link asked for `mcp:read-only` was given the workspace's mode
    until now; from this release it is held to Read only. AI tools send no scope unless set up to, so
    most existing connections follow the workspace as before.
  - A connection approved from this release on in a Read-only workspace stays Read only when an admin
    later raises the workspace (D14, D15).
  - Until every replica runs this release, a replica on the old release does not enforce a
    connection's mode.

## Not in this PR

- **Choices set in the connection's address, from the Connect section.** They come with plan PR 11.
- **The picked projects in the audit log.** Rows keep the connection's client, scope and resource. A
  refusal says what refused it.
- **A project ID used again after a purge.** A connection held to the old project reaches the new one if
  the workspace and the person's roles allow it. The workspace's own list is pruned on purge.
- **Skipped confirmations.** Plan PR 4 adds its row to this body.
- **Customized mode.** Plan PR 9 can turn the list's three groups into its checkboxes.
- **Where the sign-in returns.** D10 tells the person to cancel what they didn't start; showing the
  redirect host needs its own decision.
- **Allow while the workspace is not loaded.** Allow renders before the page has loaded the current
  workspace, as it does today.
- **Seeing or changing a connection's mode after consent.** No page lists connections; reconnecting is
  the way to change it.
- **A restyle of loading and error.**
