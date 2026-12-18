# MCP consent page: the decision stays on screen

Status: implemented in this PR · 2026-12-18 (accepted 2026-11-30, title amended 2026-12-18)

The OAuth consent page for MCP sessions (`/oauth2/consent`) ends with Deny and Allow access. On load
they sit below the bottom of the window at every size measured. **The buttons, with the Read-write
caution and the two lines that bound the list, stay on screen wherever the window has room for them;
the list of what the session may and may not do scrolls.** The title names the AI tool that asks, by
the name the tool gave.
Frontend only: no proto, API, store or migration change. Wording, row order and groups stay as
[mcp-capability-ladder.md](mcp-capability-ladder.md) decides them (D10, D14, D16 there).

Mock-ups and the prototype are kept outside the repo.

## Problem

Measured on 2026-11-30 at 06242a01b9, in Chromium, English, one workspace. "Below" is how far the
bottom of Allow access is under the window's bottom edge on load.

| Window | Read-only | Read-write |
|---|---|---|
| 375 x 667 | 909px below | 1,223px below |
| 1195 x 896 | 252px below | 350px below |
| 1280 x 667 | 481px below | 579px below |

- The page is one column with the decision as its last child, so its position is the sum of
  everything above it. Each row added to the list moves the buttons. No rule says what must stay
  visible, and the layout spec (`oauth2-consent.spec.ts`) checks width only.
- The caution sits with the list, so it is off screen with the buttons. At 375 x 667 it starts
  1,013px below.
- A long workspace name in the SaaS switcher scrolls the page sideways: 64px at 320 wide for a
  46-character name.
- Two cards with no grant to offer, MCP disabled and policy unreadable, put their last button 31 to
  91px below a phone window 568px high.
- Every AI tool gets the same title, "Authorization Request". Its name is in the grey line under it,
  where it is easy to miss.
- The page prints the name the client registered, as sent. Claude Desktop appears as
  "claude-ai via Bytebase MCP".

## Principle

> What the person decides with stays on screen as far as the window allows: first both answers and
> the risk, then who is asking, for which workspace and in which mode. The list is there to read, and
> it is never shortened, folded or counted to make room.

## Model

The card has three parts, in this order in the DOM, by keyboard and on screen.

| Part | Holds |
|---|---|
| Header | Logo, the title naming the AI tool, the workspace, the mode badge |
| Body | "This session may", "This session may not" |
| Footer | The bound line and the audit line, under Read-write the caution, then Deny and Allow access |

"Window" is the visible area, without a phone browser's toolbars. Invariants, in every supported
locale and for windows at least 320px wide:

- **I1** On load, in a window at least 30rem high, the whole footer is inside the window, whatever
  name the client registered.
- **I2** On the card with a grant to offer, in a window at least 40rem high, the header stays on screen
  while the body scrolls, unless that would leave the body less than 6rem (D1).
- **I3** Scrolling reaches the last line of the body, clear of the footer.
- **I4** The page does not scroll sideways.
- **I5** The card is min(672px, window width - 32px) wide and centered, as before.
- **I6** The body is a tab stop with a name only while it scrolls on its own. Then the keyboard order
  is the workspace switcher where there is one, the body, Deny, Allow access.
- **I7** On the card with a grant to offer, the title is "Connect <AI tool> to Bytebase", where
  <AI tool> is the name of D7, and nothing else on the page names the tool. The name is plain text:
  no icon, mark or wording says Bytebase checked it. Deny and Allow access keep their fixed labels.

## Decisions

**D1 · Window height picks what stays.** Nothing asks for a device.

| Window height | What scrolls | What stays |
|---|---|---|
| 40rem and up | The body, and only if it does not fit | Header and footer |
| 30rem to 40rem | The page | Footer |
| Under 30rem | The page | Nothing; the footer is at the end of the page |

Below 40rem the header and the footer together leave too little of the list. The body keeps at least
6rem in any window; where the header and footer leave less, the page scrolls as in the second row. Below 30rem, which is a
laptop at 200% zoom or a phone on its side, a pinned footer would take most of the window. Rejected:
pinning the footer over today's page at every height, which shows no row on a phone under Read-write;
a decision column beside the list, which puts Allow before the list by keyboard; folding the second
group, which hides what the session may not do; a second step, since the approval stays one decision
(D10 of the ladder doc).

**D2 · The caution is a strip across the card, above the buttons, and the two move as one block.**
Whatever keeps or moves the buttons keeps or moves the caution. Rejected: a box beside the buttons,
which is a frame inside a frame and 33px taller on a wide window; the end of the list, which is out of
view on load in every window measured, up to 985px down.

**D3 · Allow does not wait for scrolling.** Scroll gating does not show that anyone read the list, and
a screen reader does not fire it reliably. The server enforces the ceiling either way, and the risk is
beside the button (D2).

**D9 · The bound and audit lines are pinned with the buttons, as captions.** The bound line changes how
every ✓ reads, so it is read before Allow rather than after the list (Peter Zhu, 2026-12-02). They are
12px captions, which saves about 50px on a phone. Cost: in Read-write a 375 x 667 window shows 2 rows
on load instead of 5, and a 320 x 640 window 1. Rejected: the end of the list, where most people on a
phone never reach it; the top of the list, where they scroll away.

**D4 · On the card with a grant to offer, the header's height is bounded.** Client registration is
unauthenticated and takes a name of up to 200 bytes (`backend/api/oauth2/register.go`), so an unbounded
header would let a client push the list and the buttons away. In the title, the name takes at most two
lines, then an ellipsis; the rest of the title is always shown. A name without spaces breaks, and its writing
direction does not reorder the title. A character count would not do: 64 wide characters fill more
lines than 64 narrow ones. The workspace title stays on one line and truncates, in the switcher too.

**D5 · One column at every width, at two densities.** Below 640px the rows are tight and the workspace
and the mode stack. From 640px the header shows them as label and value rows, hairlines separate the
groups, and the buttons are at the right. Rejected: two columns on wide windows, which show more rows
but read as crowded. A tier badge follows its row's text on the same line and wraps with it, on the
settings page too, since both draw one list.

**D6 · The logo yields first.** It moves into the header. Below 640px wide it is hidden in windows
under 44rem high, where it would cost a row.

**D7 · The page names Claude's apps as their users know them.** Anything else is shown as registered.

| Registered name | Sent by | Shown as |
|---|---|---|
| `Claude Code (<server name>)` | Claude Code, connecting directly | Claude Code |
| `Claude via Bytebase MCP` | Claude Desktop, through `@bytebase/bytebase-mcp` 0.1.1 | Claude Desktop |
| `claude-ai via Bytebase MCP` | Claude Desktop, through `@bytebase/bytebase-mcp` 0.1.0 | Claude Desktop |

The bridge reuses a saved registration, and Bytebase shows the name stored with it, so a better name in
a later bridge would not reach people already registered. The name is what the client says about
itself, and the mapping lets no client claim a name it could not already register.

**D8 · The cards with nothing to grant keep their content and get the same footer.** MCP disabled and
policy unreadable keep their title, description and lines, in their order, under the same header; the
title of D10 is only for the card with a grant to offer. Their
description is too long to bound, so at 40rem and up they behave as in the 30rem to 40rem row of D1: the
page scrolls and the footer stays. The ask-an-admin line of the disabled card is part of its footer.
Loading and error keep today's card, with the logo above it.

**D10 · The title names the AI tool; the buttons do not** (Peter Zhu, 2026-12-18). "Connect Google
Antigravity to Bytebase" replaces "Authorization Request" and the grey "is requesting access to your
account" line, which said the same thing less visibly. Each locale places the name in its own word
order. The name is what the tool registered, and registering needs no sign-in, so the page shows it as
the name the tool gave rather than as proof of who is asking (I7): the workspace and the mode below it
are what Bytebase vouches for. The buttons stay "Deny" and "Allow access", which fit side by side on a
phone in every locale. Rejected: the name in Allow ("Allow Google Antigravity"), which takes a row of
its own on a phone for a long name or a long locale; the name in both; an "AI tool" row with the host
the sign-in returns to, which waits on that host's own decision (Not in this PR).

## States

| State | Header | Body | Footer |
|---|---|---|---|
| Read-only | Title naming the AI tool, workspace, mode | Both groups | Bound, audit, then Deny, Allow access |
| Read-write | Same | Same | Bound, audit, caution, then Deny, Allow access |
| MCP disabled | Title, description, workspace, mode | Its two lines | Close, ask-an-admin line |
| Policy unreadable | Title, description, workspace; no mode | The error line, with Check again inside it where there is one, then its one line | Close |
| Loading, error | Today's card | | |

## Scope

One PR: this doc first, then the code, about 470 hand-written lines without tests.

1. **The consent card.** Delivers the model and D1 to D10.
   - Docs: this file; D10 and the consent row of States in `mcp-capability-ladder.md`, which place the
     caution and the mode.
   - Code, in `frontend/src/routes/auth/`: `OAuth2ConsentPage.tsx`, `MCPConsentCeiling.tsx`,
     `MCPConsentPolicyCard.tsx`, `MCPConsentDisabled.tsx`, `MCPConsentUndisclosed.tsx`, and one new
     component for the card's three parts. `frontend/src/components/mcp/MCPCapabilityList.tsx` (D5).
     Height variants in `frontend/src/assets/css/tailwind.css` (D1, D6). In every locale file,
     `oauth2.consent.title` becomes the title of D10 with the name as `{{clientName}}`, and
     `oauth2.consent.description` goes.
   - Component tests, in `OAuth2ConsentPage.test.tsx`: the names of D7 in the title, a mapped Claude
     name and a name shown as registered (D10); the order of the model, the caution and the two lines
     inside the footer (D2, D9), the footers of D8. The existing cases keep their behavior checks; those
     that check where an element sits check it against the model's three parts.
   - Browser tests, in `frontend/tests/e2e/oauth2-consent/oauth2-consent.spec.ts`: I1 to I6 at the
     heights of D1 in both modes, in English and in Spanish, the longest locale; a hostile client name in
     the title held to D4, at 375 x 667 with both buttons on screen;
     a long workspace name in the switcher at 320px; the two cards of D8 at 568px high. The harness
     runs a self-hosted server, so the switcher and the unreadable card are reached by answering the
     server info and workspace requests in the browser. Toolbars that come and go are not covered.
     `workspace-mcp-consent.spec.ts` keeps passing, finding the heading by the title of D10.
   - Depends on nothing.

## Not in this PR

- **Where the sign-in returns.** The MCP specification of 2026-07-28 says the authorization server must
  display the redirect host and should warn when it is only localhost. This page shows neither. It needs
  its own decision.
- **The signed-in account.** The page does not name the account that is signed in.
- **Allow while the workspace is not loaded.** Allow renders before the page has loaded the current
  workspace, as it does today. Withholding it until then is a decision of its own.
- **Other clients' names** through the bridge, and the name the bridge sends.
- **A restyle of loading and error.**
- **Choices at consent.** Picking a permission and the projects to connect, among those the admin
  allows, and showing skipped confirmations come later in the MCP enhancement plan
  ([#22430](https://github.com/bytebase/bytebase/pull/22430)) and fit this layout's header and body.
