# Product UI redesign

**Status:** Stage 1.1 (frontend colors) implemented. [Stage 2.3 navigation](#7-left-sidebar-and-top-bar-e)
is a proposal for review. [Stage 2.4](#dashboard-layouts) covers dashboard page layouts.
[Stage 3.1 Home and onboarding](#f5-home) covers page composition, approvals and setup.
The original design is from 2026-12-13. Code references are to `main` at
`c90703ebcc`.

Give the product a modern look that people recognize from bytebase.com, without changing what it can
do. This doc splits the project into 14 pieces of work. Each one names its files, its exact values
and its finish line, so a person or an agent can pick one up without reading the rest.

- [1. Start here](#1-start-here)
- [2. Work breakdown](#2-work-breakdown)
- [3. Color (A)](#3-color-a) · [4. Font (B)](#4-font-b) · [5. Size and shape (C)](#5-size-and-shape-c) ·
  [6. Shared components (D)](#6-shared-components-d)
- [7. Left sidebar and top bar (E)](#7-left-sidebar-and-top-bar-e)
- [Dashboard layouts (Stage 2.4)](#dashboard-layouts)
- [8. Pages (F1 to F9)](#8-pages-f1-to-f9)
- [9. Decisions still open](#9-decisions-still-open)
- [10. Finish line](#10-finish-line)

## 1. Start here

### What drives the design

1. **Quiet by default.** Near-black, blue-gray and white cover almost every page. Other colors
   appear only when something has a status.
2. **Separate choice from focus.** Near-black marks the main action and the values people
   picked. Blue identifies links, active modes, navigation and keyboard focus.
3. **Nothing appears twice.** A page name, a status or an error shows once.
4. **Familiar beats clever.** Where GitHub, Linear, Supabase or Tailscale already have a known
   pattern, use it.
5. **The website's artwork stays on the website.** Its colored tiles appear on Sign in only. Its
   product shapes are never product icons.

### Rules for every piece of work

- Read [frontend/AGENTS.md](../../frontend/AGENTS.md) and the
  [UX contract](../agents/frontend-ux.md) first. This design changes some contract rules. Each
  section lists them, and **the PR that changes the code changes the contract too**.
- Change tokens and shared components before pages. The code is already disciplined about this:
  feature code has almost no raw palette classes. Keep it that way, and never paste a hex value from
  this doc into a page.
- Stage 3 page PRs change presentation only. Keep behavior, permissions, API calls and
  keyboard shortcuts. Review any feature shown in a mockup or page proposal separately.
- New text goes in all five locales: `en-US`, `zh-CN`, `ja-JP`, `es-ES`, `vi-VN`.
- The pictures are targets for layout and hierarchy, with made-up data. **Where a picture and this
  text disagree, the text wins.**
- Take one letter per PR. Do not mix a color change with a layout change, because reviewers can't
  tell which one moved a pixel.

## 2. Work breakdown

| ID | Work | Needs | Main files |
| --- | --- | --- | --- |
| **A** | [Color tokens](#3-color-a) (frontend implemented) | | `tailwind.css`, `tailwind.config.js`, SQL Editor themes, `button.tsx` |
| **B** | [Font](#4-font-b) | | `tailwind.css`, `tailwind.config.js`, `package.json`, `monaco/core.ts` |
| **C** | [Size and shape](#5-size-and-shape-c) | A | `tailwind.css`, `styles.stylex.ts`, `button.tsx`, `lib/utils.ts` |
| **D** | [Shared components](#6-shared-components-d) | A, C | `components/ui/*` |
| **E** | [Left sidebar and top bar](#7-left-sidebar-and-top-bar-e) | A | `DashboardBodyShell`, both sidebars, `components/header/*` |
| **F1** | [Issues](#f1-issues) (Stage 3.2 list views implemented) | D, E | `IssueTable.tsx` and its two pages |
| **F2** | [Plan review](#f2-plan-review) | D, E | `routes/project/plan-detail/` |
| **F3** | [Deploy](#f3-deploy) | F2 | `plan-detail/components/deploy/` |
| **F4** | [Releases](#f4-releases) | F1; F3 for the detail page | `ProjectReleaseDashboardPage.tsx`, `plan-detail/components/release/` |
| **F5** | [Home](#f5-home) | D, E | `LandingPage.tsx`, `ProjectHomePage.tsx`, `workspace-setup-guide/`, `LandingAgentComposer.tsx` |
| **F6** | [SQL Editor](#f6-sql-editor) (Stage 3.5 presentation implemented; catalog masking mark deferred) | D | `modules/sql-editor/components/` |
| **F7** | [Add instance](#f7-add-instance) | D, E | `components/instance/` |
| **F8** | [Audit logs](#f8-audit-logs) | F1 | `AuditLogTable.tsx` |
| **F9** | [Sign in](#f9-sign-in) | D | `routes/auth/` |

**Order.** A first, alone: it changes every screen, so everything else should be judged on top of it.
B can run beside it. Then C, then D. E can start as soon as A lands. After D and E, the pages are
independent of each other except where the table says so. F1 goes before F4 and F8, because it builds
the filter row that they reuse.

```text
A ─┬─ C ── D ─┬─ F1 ─┬─ F4 (list)
   │          │      └─ F8
   │          ├─ F2 ── F3 ── F4 (detail)
   │          ├─ F5, F7
   └─ E ──────┘
              D alone ── F6, F9
B  (any time)
```

**Conflicts.** A, B and C all edit `tailwind.css`, so land them one after another. No two page PRs
should need the same file. If yours does, the shared part belongs in D.

**Releases.** Tokens are global, so there is no useful feature flag. Land A to E inside one release
cycle, so that no release ships half of the new look. Pages can follow at any pace.

## 3. Color (A)

**Night with soft states.** Primary actions use white labels on Night (`#0b110f`),
changing to `#2d3535` on hover and press. Disabled actions use `#5a6369` on
`#f1f3f5` at full opacity. Selected modes use Ocean on `#e9eef9` (`#dbe6fa`
on hover) so they don't compete with the primary action. Checked boxes use Night;
focus keeps Cobalt. Dark and custom SQL Editor themes derive these pairs from their
own palettes without adding stored tokens.

### The palette

| Family | Values | Job in the product |
| --- | --- | --- |
| Night (near-black) | `#0b110f` `#2d3535` | Titles, main button, body text |
| Quiet gray | `#5a6369` | Secondary text: captions, placeholders, icons, sidebar group labels |
| Neutral choice | `#0b110f` `#f0f1f1` `#e7e7e7` | Choice mark, selected surface, selected table row on hover |
| Slate (blue-gray) | `#f5f6ff` `#e9eef9` `#dbe0ea` `#cfd5e0` | Soft fills, active modes, borders |
| **Cobalt and Ocean (blue, the one theme color)** | `#2b66ff` `#1c49be` | Focus, current tab, link text |
| Green | `#2f660a` | Done, passed |
| Amber | `#95450f` | Needs a look |
| Red | `#b8261e` | Failed, high risk, destructive |
| Violet | `#681b92` | Production, and nothing else |

Night, Slate, Cobalt and Ocean are exact values from the public
[brand guide](https://www.bytebase.com/brand.md). Green, amber and red are darker than the brand's
own, because those are too light for text on white. Every pair here passes 4.5:1 (see
[Contrast](#contrast)).

### Tokens

Keep the token names and replace the values in the `:root` block of
[`tailwind.css`](../../frontend/src/assets/css/tailwind.css). The file stores `r g b` triples.

```css
--color-accent: 43 102 255;              /* #2b66ff  was #4f46e5 */
--color-accent-disabled: 170 194 255;    /* #aac2ff  was #a5b4fc */
--color-accent-hover: 28 73 190;         /* #1c49be  was #3730a3 */
--color-accent-text: 255 255 255;        /* unchanged */

--color-main: 11 17 15;                  /* #0b110f  was #18181b */
--color-main-hover: 45 53 53;            /* #2d3535  was #3f3f46 */
--color-main-text: 255 255 255;          /* unchanged */

--color-control: 45 53 53;               /* #2d3535  was #52525b */
--color-control-hover: 11 17 15;         /* #0b110f  was #18181b */
--color-control-light: 90 99 105;        /* #5a6369  was #71717a */
--color-control-light-hover: 45 53 53;   /* #2d3535  was #52525b */
--color-control-placeholder: 90 99 105;  /* #5a6369  was #a1a1aa */

--color-control-bg: 246 247 248;         /* #f6f7f8  was #f3f4f6 */
--color-control-bg-hover: 236 238 240;   /* #eceef0  was #e5e7eb */
--color-link-hover: 236 238 240;         /* #eceef0  was #e5e7eb, a background */
--color-block-border: 226 229 233;       /* #e2e5e9  was #e5e7eb */
--color-control-border: 207 212 220;     /* #cfd4dc  was #d1d5db */
--color-control-outline: 117 127 140;    /* #757f8c  essential boundaries */

--color-info: 28 73 190;                 /* #1c49be  was #2563eb */
--color-info-hover: 11 17 15;            /* #0b110f  was #1d4ed8 */
--color-warning: 149 69 15;              /* #95450f  was #f59e0b */
--color-warning-hover: 122 56 12;        /* #7a380c  was #b45309 */
--color-error: 184 38 30;                /* #b8261e  was #dc2626 */
--color-error-hover: 152 31 24;          /* #981f18  was #b91c1c */
--color-success: 47 102 10;              /* #2f660a  was #16a34a */
--color-success-hover: 38 83 8;          /* #265308  was #15803d */

--color-sidebar: 252 252 253;            /* #fcfcfd  new, see section 7 */
```

Leave `background`, `overlay`, the five `classification-level-*` values, `dark-bg` and
`matrix-green` alone. The mockups don't show `accent-disabled` or the three status hover values; they
are derived here to match.

### Two changes that go with the values

1. **The main button becomes near-black.** In [`button.tsx`](../../frontend/src/components/ui/button.tsx),
   default `solid` uses `bg-primary text-primary-text` and the corresponding hover, pressed
   and disabled pairs. In the light theme, `primary` and `primary-hover` reference `main`
   and `main-hover`. Dark SQL Editor themes use a light fill with a dark label.
   Default `ghost` uses `text-control hover:bg-control-bg`.
2. **Link text uses Ocean, not Cobalt.** Cobalt is only 4.1:1 on `#e9eef9`. `text-accent`
   uses `--color-link`, which defaults to Ocean. Focus rings keep Cobalt. In SQL Editor,
   the theme picks the more legible accent shade and adjusts it if necessary for contrast on
   plain, tinted and selected rows. Link and button label colors are computed at render time,
   not stored as new tokens in saved themes. Links that change color
   on hover use `hover:text-main`.

### Places that keep their own copy of a color

Changing `tailwind.css` alone leaves these behind.

| File | What to do |
| --- | --- |
| [`theme/presets/light.ts`](../../frontend/src/modules/sql-editor/components/theme/presets/light.ts) | The SQL Editor's default theme repeats the whole token list. Copy the new values, or the editor stays on the old look. |
| [`theme/derive.ts`](../../frontend/src/modules/sql-editor/components/theme/derive.ts) | The new red, amber and green are about 2.5:1 on `#1e1e1e`. Derive custom status colors from the matching light or dark preset. |
| [`announcement-theme.ts`](../../frontend/src/components/announcement-theme.ts) | Presets repeat `accent`, `warning` and `error`. Saved banners store the old hex, so `matchPresetKey` must still recognize it, or an admin's "Info" banner turns into "Custom". |
| [`types/v1/environment.ts`](../../frontend/src/types/v1/environment.ts) | `DEFAULT_ENVIRONMENT_COLOR` is `#4f46e5`, and creating an environment **saves** it. See [decision 1](#9-decisions-still-open). Until that is settled, leave it. |
| [`ProjectSettingsPage.tsx`](../../frontend/src/routes/project/ProjectSettingsPage.tsx) | The default color for a new issue label, in two places. Use `#1c49be`. |
| [`SVGLine.tsx`](../../frontend/src/modules/schema-diagram/ER/libs/SVGLine.tsx) | Hover color in the schema diagram. Use `#2b66ff`. |
| [`github-markdown-style.css`](../../frontend/src/assets/css/github-markdown-style.css) | Has its own palette. Check that links and borders don't clash. |
| `tailwind.css`, scrollbars | `#d1d5db` and `#9ca3af` become `#cfd5e0` and `#5a6369`. |
| [`teams.go`](../../backend/plugin/webhook/teams/teams.go) | `themeColor` in Microsoft Teams messages. Use `2b66ff`. Small backend PR of its own. |

Custom SQL Editor themes that admins saved are full snapshots. They keep their colors, and that is
right: an admin chose them. For the same reason, **don't add a token to `SQL_EDITOR_THEME_TOKENS`**.
A saved theme would not have it.

### After the swap, look at every `bg-accent`

**Selected values.** Use `choice` and `choice-text` for on switches, checked or mixed
checkboxes, radios and multi-select checks. The mark follows the theme's primary fill,
adjusted for contrast. Use a subtle `choice-bg` behind selected multi-select options,
choice cards and table rows. Reinforce it with a card border or a 3px leading row line;
on row hover use `choice-hover`. Moving keyboard focus keeps the mark visible. The
component illustrations below show layout; use these tokens for selection colors.

Keep accent on focus, single-select checks, progress dots and drag handles. Mode toggles and expiration
chips on the Members page use the shared `selected` appearance. Segmented controls use the
same opaque selection tint so the underlying border doesn't darken their background.

### Contrast

Use the stronger control outline for fields and unchecked controls, not for
dividers. Check outlines, checks and focus rings at 3:1 or better on plain,
tinted and selected surfaces. In SQL Editor derive the outline and indicator
colors at render time without changing saved themes. Keep the invalid border
visible alongside focus, and mark selection with a line or check as well as tint.

| Text | On white | On `#f5f6ff` | On `#e9eef9` |
| --- | ---: | ---: | ---: |
| `#0b110f` | 19.1 | 17.7 | 16.4 |
| `#2d3535` | 12.6 | 11.7 | 10.8 |
| `#5a6369` | 6.1 | 5.7 | 5.3 |
| `#1c49be` | 7.7 | 7.1 | 6.6 |
| `#2b66ff` (not for text) | 4.7 | 4.4 | 4.1 |
| `#2f660a` | 6.9 | 6.5 | 6.0 |
| `#95450f` | 6.7 | 6.2 | 5.8 |
| `#b8261e` | 6.3 | 5.9 | 5.4 |
| `#681b92` | 9.7 | 9.0 | 8.4 |

White on `#2b66ff` is 4.7. Status text on its own 10% tint, as in a badge, is at least 5.3. Today's
placeholder is 2.6 and warning text is 2.2.

**Contract:** use `primary` for actions, `main` for text, `choice` for selected
values and `selected` for active modes. Keep focus and links in the accent family.

**Done when:** `git grep -i 4f46e5 -- frontend/src` finds only the cases above that keep it on
purpose, and the SQL Editor has been checked in the default light theme, the dark theme, Solarized
Dark and one custom dark theme.

## 4. Font (B)

Today the product uses whatever font the computer has. Use **Zalando Sans** for the interface and
**Roboto Mono** for code. The brand guide names both as stand-ins for the website's fonts, and both
are free to ship (OFL).

- Add `@fontsource-variable/zalando-sans` and `@fontsource-variable/roboto-mono`. **Don't link to
  Google Fonts.** The server sends `font-src 'self'`
  ([`echo_routes.go`](../../backend/server/echo_routes.go)), and self-hosted customers may have no
  internet access.
- Set them in the `@theme` block of `tailwind.css`, and delete `fontFamily` from `tailwind.config.js`.
  Read the exact family names from the packages' CSS.

  ```css
  --font-sans: "Zalando Sans Variable", ui-sans-serif, system-ui, sans-serif;
  --font-mono: "Roboto Mono Variable", ui-monospace, SFMono-Regular, Menlo, monospace;
  ```

- Load only upright weights 400 to 700, with `font-display: swap`. Keep the Vietnamese subset. Chinese
  and Japanese fall back to the system font, as they do today.
- Monaco doesn't read CSS. Pass the mono family in
  [`monaco/core.ts`](../../frontend/src/components/monaco/core.ts), next to `fontSize`, and call
  `monaco.editor.remeasureFonts()` once the font has loaded. Otherwise the cursor sits beside the
  letters instead of between them.
- [`AgentMentionTextarea.tsx`](../../frontend/src/modules/agent/components/AgentMentionTextarea.tsx)
  measures text. Check that its `@` menu still opens at the cursor.

| Role | Size / line | Weight |
| --- | --- | --- |
| Title of a plan or release | 24 / 32 | 600 |
| Section title, issue title | 16 / 24 | 600, or 500 in a list |
| Body, row title, navigation, page name in the top bar | 14 / 20 | 400, 500 for the current destination, 600 for the page name |
| Button, field, secondary | 13 / 20 | 400 or 500 |
| Caption, badge, table header | 12 / 16 | 400 or 500 |
| Code, SQL, results | 13 / 20 mono | 400 |

The 13px step is new and arrives with C. Monaco stays at 14 / 24.

**Contract:** in "Typography", the 24 / 32 role changes from bold to semibold and applies only to a
plan's or release's own title. Keep the ban on negative letter spacing. The mockups tighten that
title slightly, and it isn't worth an exception.

**Done when:** both fonts load with the network blocked to everything but the server, Monaco's cursor
lines up after a cold load, and long Vietnamese and Spanish labels still fit the sidebar and buttons.

## 5. Size and shape (C)

### Corners

Redefine the two steps the code already uses, in `@theme`. No class names change.

```css
--radius-xs: 4px;  /* was 2px: buttons, fields, badges, menu items */
--radius-sm: 6px;  /* was 4px: panels, tables, menus */
```

`rounded-lg` stays 8px, and dialogs move to it in D. Keep
[`checkbox.tsx`](../../frontend/src/components/ui/checkbox.tsx) and both standard and
Agent [tooltips](#tooltip) at `rounded-xs` (4px).

### Control height

`md`, the default, goes from 36px to 32px. `xs` 24, `sm` 28 and `lg` 40 don't change.

| `md` | Today | New |
| --- | --- | --- |
| Height | 36 | **32** |
| Inline / block padding | 12 / 8 | 12 / **6** |
| Text | 14 / 20 | **13 / 20** |
| Icon / gap | 16 / 8 | 16 / **6** |

- `md` is written in several places: `controlSize` and the style maps below it in
  [`styles.stylex.ts`](../../frontend/src/components/ui/styles.stylex.ts), and both `default` and `md`
  in `button.tsx` (`h-8 px-3 text-compact gap-1.5`). Change them together.
- About 60 places in 34 files use `h-9` directly. Check each one. Most sit beside a control and must
  become `h-8`; some are unrelated.
- Keep the 44px minimum touch area on coarse pointers where it exists today.
  For bordered, filled, or compact icon buttons, keep the canonical visual
  height (28px/32px) and expand only the invisible tap area with
  `touch-ui:hit-area` (with enough gap so adjacent hit areas do not overlap),
  reserving visible 44px rows for full-width borderless navigation or menu
  items.

### 13px text

```css
--text-compact: 13px;
--text-compact--line-height: 20px;
```

**Teach `cn()` about it in the same PR.** `tailwind-merge` takes an unknown `text-*` class for a color.
Tested with the installed version, `cn("text-compact text-control")` silently drops `text-compact`.

```ts
// lib/utils.ts
const twMerge = extendTailwindMerge({ extend: { theme: { text: ["compact"] } } });
```

### Spacing

Use 16px side insets below 1024px and 24px from 1024px up. Leave 8px between sibling
controls and 24px between form groups. Apply [page spacing](#dashboard-layouts) once.
Only menus, popovers and dialogs have a shadow.

**Contract:** in "Controls", the `md` row and every mention of 36px, including the Copy and Agent
tables. In "Typography", add the 13 / 20 role. In "Borders, Corners", allow `rounded-lg` on dialogs,
with the matching exception in `check-ui-guideline.mjs`.

**Done when:** buttons, fields and selects line up in every toolbar, `cn()` has a test for
`text-compact`, and no dialog or table clips its content.

## 6. Shared components (D)

### Button and IconButton

**Choose emphasis by what the action does.** In Edit Labels, the plus adds a label to the
draft. Update saves the draft. Use an outlined [IconButton](../../frontend/src/components/ui/icon-button.tsx)
beside the fields and a solid [Button](../../frontend/src/components/ui/button.tsx) for Update.
The plus matches the fields' height without competing with Update. Keep Cancel quiet.

**An icon identifies the action, not its priority.** Reuse the same leading icon for
the same page command across workspace and project views. For example, use Plus for
creation and granting access, Download for Export and Pencil for Edit. Setup,
navigation steps and confirmations stay text-only. Follow the
[page command mapping](../agents/frontend-ux.md#buttons-and-icon-buttons).
The button sets the icon size and label gap; a feature badge takes the icon's place.

While saving, show progress in the space reserved for Update. Keep the footer in place and
prevent a second submission. On failure, keep the draft and make it possible to try again.

![Edit Labels: a square Add label action beside the fields and an Update button that keeps its width while saving](product-ui-redesign/button-actions.webp)

**Choose the label by what people can recognize.** In a repeated row, an arrow can mean
move up or down. Name the target too, for example "Move step 2 up". Keep visible verbs for
commands such as Run and Copy all. A play icon and a row limit alone don't name the action.

**A new-tab button has one target.** In a compact square, use one recognizable
destination icon, not a second external-link glyph. On hover or keyboard focus, show
the destination and new-tab hint. When there is room for a label, use the words
followed by one small `arrow-up-right`, without a leading destination icon.
Keep the accessible name and new-tab description in both cases.

![SQL Editor: labeled header link, compact terminal with focus tooltip and Project Home command](product-ui-redesign/button-new-tab.webp)

**A split button has two targets.** Run executes the query; its arrow opens query settings.
If the query cannot run but settings are still available, disable only Run. Copy all and its
format menu use the same layout with quieter emphasis. Keep the command and arrow together
when the toolbar wraps.

![Approval step actions with equal square targets and SQL Editor split buttons for Run, query settings and Copy all](product-ui-redesign/button-tools.webp)

See the [button guidelines](../agents/frontend-ux.md#buttons-and-icon-buttons) for appearance,
accessible names, focus and pending states.

### Tooltip

Keep the current dark, compact tooltip. Choose where the information belongs by asking
what someone needs to do with it.

**Read a hint.** An icon button shows its name on hover or keyboard focus. Copy still
copies on the first click or tap. In Roles, don't repeat a description that already fits.
Only a clipped description needs a tooltip on hover or focus. On a phone, let the
description wrap so reading it doesn't depend on hover.

![Tooltip mockup: Copy resource ID on keyboard focus, a fully visible role description, a clipped description with a tooltip and wrapped descriptions on mobile](product-ui-redesign/tooltip-hints.webp)

**Follow a link.** A link inside a hover hint is hard to reach without a mouse. In
Project settings, make the approval indicator beside **Allow request role** a separate
button that opens a [Popover](../../frontend/src/components/ui/popover.tsx). The warning
remains visible when closed. Opening it takes a click, tap or keypress, but the
**View approval flow** link stays available as the pointer or focus moves into the
popover. Inspecting the status never toggles the switch.

![Popover mockup: a separate approval indicator opens a status explanation and View approval flow link beside the project setting](product-ui-redesign/tooltip-popover.webp)

**Unblock an action.** In Groups, **Create** is disabled until a workspace domain is set.
Show the reason beside the action and a **Configure** link for people who can change the
setting. Let the message take another line on narrow screens. The extra space is
worth it here: without the message, there's no visible next step. Remove the message
when the prerequisite is met.

![Disabled action mockup: Groups shows the workspace domain requirement and Configure link without hovering over Create](product-ui-redesign/tooltip-disabled.webp)

See the [tooltip guidelines](../agents/frontend-ux.md#tooltips) for focus, dismissal,
overflow and touch behavior.

### Component reference

![Components](product-ui-redesign/components.webp)

### Select and Combobox

Choose by how people find a value, then decide how many values they can pick. Both controls
support single and multiple selection.

| How people choose | One value | Multiple values |
| --- | --- | --- |
| Scan a familiar list with [`Select`](../../frontend/src/components/ui/select.tsx) | Export format | Columns to mask in a short list |
| Search by name or context with [`Combobox`](../../frontend/src/components/ui/combobox.tsx) | A database to query | Databases to deploy to |

**One value.** The field shows the selected value. A checkmark at the end of the row marks
the current choice. Picking another value replaces it and closes the list. Typing in the
Combobox filters the list without changing the selection.

![Single-selection mockup: an export format Select and a searchable database Combobox with one checked option each](product-ui-redesign/select-single.webp)

**Multiple values.** Keep the list open so people can pick several items. Show a checkbox
at the start of each row and a removable chip for each selection. In the mockup below,
`west / inventory` stays selected while the user searches for `orders`.

**Keep the target recognizable.** Two instances can both have a database named `orders`.
Show `east / orders` and `west / orders` in the list and in the field, even when the search
only returns one of them. Removing a chip must never require guessing which target it represents.

![Multi-selection mockup: checked columns and database chips that distinguish east and west instances and retain a selection outside the search results](product-ui-redesign/select-multiple.webp)

See the [selection guidelines](../agents/frontend-ux.md#select-and-combobox) for keyboard
behavior, long labels and loading states.

### Alerts

**Explain what happened in words.** Keep the text neutral. Use the icon, pale fill
and border to distinguish information, warnings and errors. Don't rely on color
to explain the outcome. A sync in progress is information. An unconfirmed save
is a warning to verify the result, not proof that the save failed. A confirmed
failure is an error.

**Choose how to announce it separately.** A project-bound instance notice is a
note to read while exploring the page. A sync update is a polite status message.
A new failure that needs immediate attention is an alert. The same database
guidance can be a status after sync and a note when opened from the setup guide.
Changing the announcement shouldn't move the message or its actions.

![Global masking guidance as a note and database sync as a status, with actions inside both alerts at 390px](product-ui-redesign/alerts.webp)

**Keep recovery with the message.** Use a frame for standalone notices and any
message with commands. Put Refresh or Retry below the copy. For list recovery
only, a single Retry can sit beside the message and wrap below it on a phone. A
caption is for short, local feedback without a command. Offer Dismiss only
when the notice can safely go away; closing it doesn't retry the operation.

See the [Alert guideline](../agents/frontend-ux.md#alerts-and-recovery-messages)
for roles, layout and action order.

### Badge and Icon

**A badge describes its neighbor.** In Roles, `System` tells you where the role came from.
In Users, `You` identifies your account. Both are neutral, like a count beside a heading.
The group name opens the group, so it looks and behaves like a link, not another badge.
On a narrow screen, move the description below the role and its badge so they don't overlap.

**Name the state.** Use a tinted badge for an outcome and an outlined warning for a step
someone must take. A manual step is not a failure. Keep the words even when there's an
icon. Reserve the accent tint for the current item, not every piece of metadata.

![Badge mockup: System stays with the role at two widths, You is distinct from a group link, and status labels distinguish outcomes from a manual step](product-ui-redesign/status-badges.webp)

**Category or resource?** A database outline means Databases. The engine logo beside
`orders` tells you it's PostgreSQL. Keep the database name visible even if there's no logo.

**Make risk recognizable without color.** In Review, show the level in words beside its icon.
Use a neutral shield for low risk, an amber triangle for moderate risk and a red octagon
for high risk. Keep the same shapes when [Issues](#f1-issues) hides the second line.
Two triangles that differ only in color lose the distinction. This changes how we show a
known level, not which issues get a risk marker or how risk is calculated.

![Icon mockup: a category icon and engine logos, with matching risk shapes in Review and compact Issues rows, also shown without color](product-ui-redesign/status-icons.webp)

See the [badge and icon guidelines](../agents/frontend-ux.md#badges-and-icons) for sizing,
keyboard behavior and accessible names. Production colors and round issue labels remain
[open decisions](#9-decisions-still-open).

### Tabs

**Keep the current section in sight.** Use 14px labels. The selected tab has semibold
main text and a 2px cobalt line. Keyboard focus gets its own inset ring: moving focus
doesn't have to change the panel. When the labels fit, show no extra controls.

**Sections: More.** On a database, reduce the gaps first so Settings can still fit.
When there are too many sections, as in MCP setup on a phone, put only the hidden
choices in **More (n)**. Selecting one brings its label into the row in place of the
last visible choice. Keep the other labels in their original order. More is never
the selected tab.

![MCP setup at 390px with Other selected and the five hidden tools in More](product-ui-redesign/tabs-sections.webp)

**Sequences: chevrons.** The order of environments, deployment stages, open queries
and results matters. Keep them together in one scrollable row. Show a chevron only
where there's more to see. Scrolling lets you inspect neighboring tabs without
changing the current one. Keep Reorder and Create outside the strip, on the right
when there's room and above it on phones. Preserve document close buttons, drag
handles, status markers and unsaved-change prompts.

![Environments at 390px with a right chevron at the start and a left chevron at the end](product-ui-redesign/tabs-ordered.webp)

Use the [Tabs guideline](../agents/frontend-ux.md#tabs) to choose the pattern by
what the tabs represent, not the width of the screen.

### Component changes

| Component | Change |
| --- | --- |
| [`badge.tsx`](../../frontend/src/components/ui/badge.tsx) | Default fill is `control-bg-hover`. Status badges keep `bg-<status>/10` with `text-<status>`; `secondary` uses `text-accent`. See [Badge and Icon](#badge-and-icon) for when to use each. |
| [`alert.tsx`](../../frontend/src/components/ui/alert.tsx) | Neutral `text-main` on all variants. Keep color on the icon, border and pale fill. No shadow. See [Alerts](#alerts) for announcements and recovery. |
| [`segmented-control.tsx`](../../frontend/src/components/ui/segmented-control.tsx) | Selected is white on a `control-bg-hover` track with a `control-border` ring and `text-main`, not solid accent. |
| [`tabs.tsx`](../../frontend/src/components/ui/tabs.tsx) | Selected is `text-main`, semibold, with a 2px indicator. Use [More for sections and chevrons for sequences](#tabs). |
| [`table.tsx`](../../frontend/src/components/ui/table.tsx) | Header is `bg-control-bg`, 12px, medium. Rows are separated by a line, not stripes: `striped` defaults to false, then remove the prop if nothing needs it. Row heights don't change. |
| `dialog.tsx`, `alert-dialog.tsx` | `rounded-lg`. |
| [`switch.tsx`](../../frontend/src/components/ui/switch.tsx) | Outline the off track and thumb. Use a solid `choice` track when on. See [Switch patterns](#switch-patterns) for placement. |
| [`AgentHelpButton.tsx`](../../frontend/src/modules/agent/components/AgentHelpButton.tsx) in the top bar | Keep the neutral outline with the bot icon and "Agent". On narrow screens, keep the outline and use the icon alone. See [Agent controls](../agents/frontend-ux.md#agent-controls). |
| [`EngineIcon.tsx`](../../frontend/src/components/EngineIcon.tsx) | Use the engine's own logo for a named instance or database. See [Badge and Icon](#badge-and-icon) for the category and resource examples. |

Buttons, checkboxes, radios, focus rings, fields and menus pick up their new look from A and
C. Compare them with the picture, and change them only where they differ.

**One filter row for lists.** Issues, Releases and Audit logs share a table header that holds a status
switch and filter menus, and turns into bulk actions when rows are ticked. Build it in F1 on top of
[`AdvancedSearch.tsx`](../../frontend/src/components/AdvancedSearch.tsx), whose search scopes already
map to API filters. Put it in `src/components/`.

### Checkbox and RadioGroup

When people need to see the options together, ask whether choosing one rules out the others.
Use [Checkbox](../../frontend/src/components/ui/checkbox.tsx) for independent choices and
[RadioGroup](../../frontend/src/components/ui/radio-group.tsx) for mutually exclusive ones.

**Checkbox.** Each password requirement can be selected independently. A single checkbox can
also acknowledge a consequence before submission. Name the consequence, not just the action.
Keep the box beside the first line so a wrapped label still points to the right control.

In the Projects table, one of three selectable projects is selected. The header shows a
minus, not an empty box. Selecting it adds the other two projects; selecting it again clears
the three. The unavailable project never counts toward the total. The same rule applies to
a parent in a database, schema and table tree, within that parent's scope.

![Checkbox mockup: independent password requirements, a deployment acknowledgment and a partially selected Projects table](product-ui-redesign/choice-checkbox.webp)

**RadioGroup.** Keep the radio visible in all three layouts. Change the layout according to
what people need to compare, not the number of options.

| Layout | When to use it | Example |
| --- | --- | --- |
| Inline | Short labels make the difference clear. | Connect using a service name or SID |
| Stacked | Each choice needs an explanation. | Default landing page |
| Choice cards | People need to compare consequential outcomes side by side. | MCP access policy |

On a card, the radio marks the current choice even when keyboard focus moves away. The whole
card selects that option. When space is tight, stack the cards without hiding the descriptions
or changing the selection.

![RadioGroup mockup: inline connection options, stacked landing pages and three access policy cards with Read-only selected](product-ui-redesign/choice-radio.webp)

See the [choice control guidelines](../agents/frontend-ux.md#choice-controls) for interaction,
labeling and selection scope.

### Component checks

**Leftovers.** The `.btn-*` classes in `tailwind.css` have no users in `src`. Confirm and delete them.

**Contract:** "Agent Controls" (keep the dashboard header entry outlined), "Table
Measurements" (header fill, no stripes) and "Switch Patterns" (forms and settings lists).

**Done when:** every component matches the picture in its default, hover, focus, disabled and error
states, and the SQL Editor's dark themes still read well.

### Switch patterns

Use the same switch in both patterns. Choose the layout by what surrounds the setting, not by
screen width.

- **Control pattern (default).** In a form, put the switch immediately before its label. The
  switch stays close to its label even in a wide form, and labels of different lengths do not
  move the switches.
- **Layout pattern (settings list).** For a list of independent preferences, put the title and
  description at the start of each row and align the switches in one column at the end.
  Dividers between rows help the eye follow a short title to its switch across a wide list.
  The list owns the columns and dividers, not the switch.

![Mockup: the same SQL Editor settings with switches before their labels and at the end of divided rows](product-ui-redesign/switch-patterns.webp)

Keep the same order on narrow screens. Check that a wrapped title keeps its switch aligned
with the first line. See the [switch guidelines](../agents/frontend-ux.md#switch-patterns)
for spacing and accessible labels.

### Input and Textarea

Use [Input](../../frontend/src/components/ui/input.tsx) for one line and
[Textarea](../../frontend/src/components/ui/textarea.tsx) when line breaks matter.
Use one continuous focus edge for both controls. Pointer focus has a 1px border
and a subtle 2px halo. Keyboard navigation adds 1px directly against the border,
without a gap or layout shift. Editing shortcuts such as paste don't change the
focus treatment. In a composite field, only the outer frame highlights when typing.

**Can I edit this value?** An editable field uses the form surface. A read-only value
has a subtle fill but keeps its full text contrast. People can still focus it and copy
the value. Dim the control only when it is disabled. Explain why an unavailable field
cannot be used if the surrounding form doesn't make that clear.

![Role title and description in editable, read-only and disabled states](product-ui-redesign/field-states.webp)

**What should I enter?** Keep the label visible while typing. In the role editor, put
the error under the missing title, not on the description or in a toast. Keep the draft
description and its character count visible. A description starts with room for a
paragraph and can be resized vertically.

**How much space do I need?** A reason for requesting access often fits in two lines.
Start there and grow as the text wraps, up to six lines. A longer reason then scrolls
inside the field. Keep the prompt above the answer so it doesn't disappear on the
first keystroke.

![Role title validation and description limit beside a short access reason that grows as more text is entered](product-ui-redesign/field-usage.webp)

See the [field guidelines](../agents/frontend-ux.md#input-and-textarea) for label and
error associations, character limits and multiline sizing.

## 7. Left sidebar and top bar (E)

**Stage 2.3 proposal.** Both project Issues and workspace My Issues start with a visible
desktop sidebar. As in the [Issues prototype](https://claude.ai/artifact/E5b4YFHx1NU8E4RBYbFoBb#play-432a65983b8f),
choose **Hide sidebar** beside the logo to hide the whole column, then **Show sidebar** at the
far left of the top bar to bring it back. The hidden view is a user preference, not a page
layout. The two buttons exchange keyboard focus. Phones use a separate drawer.

**Stage 2.3 refinements.** Keep the project name visible even when the sidebar is hidden,
as specified in the [original design](https://github.com/bytebase/bytebase/pull/22415).
Keep SQL Editor beside Agent in both states. Allow project groups to collapse, use 14px labels
in 30px desktop rows and keep My Issues visible above the account rather than inside its menu.
The Stage 2.3 mockups illustrate sidebar geometry. For project and workspace switching,
use the [interaction contract](#shared-scope-picker) below. It follows the
[project switcher prototype](https://claude.ai/artifact/9KPD1rcJhCsuhAAEtcdX6L#page-dcb81aee8d83)
with one workspace destination in the account menu instead of separate admin shortcuts.

![Project Issues at 1440px: full-height project navigation, visible My Issues shortcut and a page-specific top bar](product-ui-redesign/navigation-project.webp)

### Sidebar

Keep the existing 208px desktop width. Run the sidebar the full height beside the top bar and
page. Use `bg-sidebar`, one `block-border` line on the right and 10px side insets. From top to bottom:

1. Link the logo to the current project Home. In workspace navigation, return
   to the project visited in this tab after verifying access in this workspace.
   Fall back to the project chooser if none is available. Keep the hide button
   separate. The editor logo is not a link.
2. Reserve the row directly below the logo in both the desktop sidebar and the
   mobile drawer (34px desktop, 44px phone). In project navigation show the
   bordered, single-line [project switcher](#shared-scope-picker) with the
   project name and up/down chevrons. In workspace navigation show a bordered
   **Back to `<project>`** link when this tab has a verified last-visited
   project; otherwise show the project switcher with **Select project**. Omit
   this row on the dedicated project chooser.
   The first destination below it is the house icon and the workspace name
   (links to /landing) or **Home** (links to the project). This keeps both
   rows in place when changing context. Truncate long names visually and
   expose the full name and Workspace home description on the link.
3. Scroll the destinations independently. Keep the switcher and footer in reach on short screens.
4. Pin the person's avatar, name and workspace at the bottom with the existing
   [account menu](../../frontend/src/components/header/ProfileMenuTrigger.tsx). Include
   **My Issues** in the account menu (opening in a new tab from SQL Editor) and
   Want help on the Free plan. On /issues, keep the project sidebar when a
   verified project is retained while keeping the page cross-project. Opening an
   issue adopts its owning project. Use workspace navigation if no project is
   available. **Issues** near the top only covers the current project.

| State | Look |
| --- | --- |
| Desktop destination | 30px minimum height, 14 / 20 regular, `text-control`, 16px line icon, 8px gap, `rounded-xs` |
| Hover | `link-hover` fill |
| Current page | `link-hover` fill, `text-main`, medium |
| Group | Same geometry as a destination. Trailing chevron right when closed, down when open. |
| Child | Indent to the group label. No second icon column. |

| Project | Lucide icon | | Workspace | Lucide icon |
| --- | --- | --- | --- | --- |
| Home | `house` | | Workspace name | `house` |
| Issues | `circle-dot` | | **Resources** | `boxes` |
| **CI/CD** | `workflow` | | **IAM & Admin** | `users` |
| **Database** | `database` | | **CI/CD** | `workflow` |
| **Data Access** | `shield-check` | | **Data Access** | `shield-check` |
| **Manage** | `users` | | **Integration** | `link` |
| | | | **Settings** | `settings` |

**Expand by default, then follow the user.** On desktop and phone, expand every visible
group that has no saved choice. This makes destinations discoverable on the first visit,
including newly added groups. The entire group row toggles it, not just the chevron.

In workspaces, Resources contains Projects, Instances, Databases and Environments. The
other groups keep their destinations. There is no Administration heading. In projects,
CI/CD contains Plans, Releases and SQL Review; Database contains Instances, Databases,
Groups and Sync Schema; Data Access contains Access Grants and Masking Exemptions; Manage
contains Members, Service Accounts, Workload Identities, Webhooks, Audit Logs and Settings.
Keep My Issues in the project footer.

**Remember each choice.** On a manual toggle, immediately save that group's expanded
state in `localStorage`. Use stable group IDs, scoped to the user, workspace and project
when applicable. The sidebar and drawer share these choices in the same browser. Keep
desktop sidebar visibility separate. If storage is unavailable, honor changes in memory.

**Location is not expansion.** Refresh, navigation, deep links and opening the drawer
never override saved choices. On Databases, collapse Database: the page stays open,
the child link disappears and the closed group gets a subtle highlight and an accessible
description identifying the current page. Keep the right-pointing chevron and
`aria-expanded="false"`. Only a visible current link gets `aria-current="page"`.
Reopening Database is a user action, not a side effect of returning to Databases.

![First visit and saved collapse on project Databases at 1440px and workspace General at 390px](product-ui-redesign/navigation-expansion.webp)

Keep the existing route and permission checks, default-project exclusions and Cloud-specific
visibility. Omit empty groups. A GitOps plan still highlights Releases, not Plans.

![Workspace My Issues at 1440px: all groups start open and the destination list scrolls independently](product-ui-redesign/navigation-workspace.webp)

### Shared scope picker

**Project selection.** Both dashboard triggers open the same popup without
leaving the page. In workspace context, no project is checked, even after
visiting a project. Dismissing the popup keeps the page, draft and scroll
position intact. Navigate only when a project is selected. When the sidebar
is hidden, keep the project name in the project page's top bar. In SQL Editor,
keep the trigger beside the logo.
The [switcher](../../frontend/src/components/header/HeaderBreadcrumb.tsx) opens a
272px popup constrained to the viewport. Focus project search on open. Keep the
search and footer visible while results scroll.

- List accessible recent projects first in visit order, then the remaining projects
  by title. Show each once, with a check on the active project. Use a single line
  with an inline monospace ID only to distinguish identical titles or explain an
  ID-only search match. Preserve access to truncated names.
- Search the entire accessible directory by title or ID. Load subsequent pages
  on scroll or with Load more. Preserve earlier results if loading more fails.
  If the first directory page fails, explain that only recent projects are shown
  above the verified recents and keep those projects selectable.
  Support Retry, Clear, arrows, Enter and Escape. Use 32px rows on desktop
  and at least 44px touch targets on phones.
- Selecting a project opens its Home in the dashboard or its SQL Editor in
  the editor. Pin **New project** below the dashboard list when permitted.
  In the editor pin **SQL Editor home** instead. Leave its directory table intact.

**Entry.** Keep onboarding, explicit links, the default editor preference and last
meaningful visit. When there is no destination, show **Choose a project to open**
with the same search, results and permitted creation action. Record sidebar visits
and project Home after the destination opens and permission checks pass.
Remove stale visits to unavailable projects, including their subpages.

**Workspace access.** Under the person's details in the account menu, show
**Current workspace** and the workspace name. The name itself links to
workspace Home (/landing) in the same dashboard tab or, with an external
arrow, in a new tab from SQL Editor. On workspace Home or without basic
workspace access, show the name as plain text. Let long names wrap. Keep
administrative destinations in the workspace sidebar with their normal
route permissions.

With multiple memberships, **Switch workspace** replaces the
menu in place with Back and a checked workspace list. Focus Back. Escape, Back or
choosing the current workspace restores the menu and focus to the switch action.
Keep all account actions reachable by scrolling on short screens. An MFA challenge
opens a dialog for an authentication or recovery code. Keep the source page
mounted until the switch succeeds; cancellation or a failed request preserves
the current URL and draft. Offer retry for a failed request. Only a completed
switch reloads the other tabs. When restoring a destination, skip unavailable
recent projects and ignore uncompleted navigations and transient visit entries.

- **Dashboard.** Honor the current page's leave guard before changing the session.
  Cancel keeps the draft and URL. Confirm switches once, then returns to the new
  workspace's last accessible project or shows the chooser.
- **SQL Editor.** If any worksheet has unsaved changes, including SQL in a local draft,
  warn and block switching to another project or workspace in the same tab. Do not offer
  to discard SQL. Keep the URL, session, selection, tabs and drafts intact.
  A successful workspace switch opens the destination SQL Editor home.
  Choosing **SQL Editor home** opens editor Home and preserves the current project's
  worksheets. Returning to that project is allowed. Ctrl/Cmd-click on a project or
  **SQL Editor home** opens a new tab without replacing the current session.

### Top bar

Keep the dashboard top bar visible while the page scrolls. Align the location with the
page content and the bottom divider with the sidebar logo row. Use a 44px minimum height
on desktop and 52px below 768px. Let the bar grow for wrapped names.

Keep **SQL Editor** immediately before **Agent** on every dashboard route, including both
Home pages. Do not repeat SQL Editor in the sidebar or phone drawer. Agent opens the
existing panel without leaving the page; the Home composer is not a replacement for it.

| Viewport | SQL Editor | Agent |
| --- | --- | --- |
| 1024px and wider | Quiet `SQL Editor ↗` link | Outlined bot and label |
| 768–1023px | Outlined terminal only, 28px square | Outlined bot only, 28px square |
| Below 768px | Same terminal, 44px target | Same bot, 44px target |

| Page | Left side |
| --- | --- |
| List | Its name once, 14px semibold, the same words as its sidebar item. No big title on the page. |
| Page inside a list | `Instances / Add instance`, with the first part a link |
| Regular plan | `Plans / #109`. Keep the plan title on the page. |
| Draft plan | `Plans / Create Plan` |
| Release or GitOps plan | `Releases / #117`. Link to Releases, matching the sidebar. Use the displayed plan's number for a GitOps plan, even when opened from a release. |
| Home | Show the workspace or project name. On Project Home, place the resource path beside the name, wrapping below it on narrow screens. When the sidebar is hidden, the project picker is the Project Home heading. |
| SQL Editor | Keep the editor's own header and navigation. |

**One page title.** The dashboard top bar owns the destination heading. Start the page
with its description, metadata, controls or first section, not a second title or back link.
For example, `MCP` leads straight into the integration description and Access policy;
Project Home keeps the project name and ID in the header only. Keep a distinct resource title when
the bar only identifies it by number or ID, as on plan and issue details.

**Hidden sidebar.** Remember the desktop preference. Hide the entire column rather than leaving
an icon strip. Put `panel-left-open` first in the top bar. In a project, follow it with the
project switcher and location, e.g. `Sample Project / Issues` or `Sample Project / Plans / #116`.
Don't repeat the project when the sidebar is visible. Let long names wrap rather than pushing
the destination or controls off screen.

**SQL Editor.** Use [SQLEditorButton](../../frontend/src/components/SQLEditorButton.tsx)
for the header and contextual commands such as Query a database. Open a new browser tab
from outside the editor and follow the [new-tab pattern](#button-and-iconbutton). Preserve the
project, database and worksheet behavior of the originating link. Check the post-sync action
in [ProjectDatabasesPage](../../frontend/src/routes/project/ProjectDatabasesPage.tsx) and the
landing-page prompt in [GeneralSection](../../frontend/src/routes/workspace/general/GeneralSection.tsx)
as well as the navigation links. Leave banners and the setup guide in place.

![Desktop controls: hidden sidebar, plan and release breadcrumbs, project picker and account menu](product-ui-redesign/navigation-controls.webp)

### Phone drawer

Below 768px, keep the existing left sheet. Use a menu button instead of the desktop toggle.
At 390px the sheet is 304px wide, leaving a visible dismissal area. Allow at least 44px per
destination. Let the destination list scroll rather than shrinking rows to fit all groups.

- On drawer open, scroll only the list to the current link or, if hidden, to its collapsed
  group heading. Do not expand the group or move the underlying page.
- Pin the switcher and account as on desktop. The logo keeps its desktop destination.
  Opening or closing the drawer never changes the desktop preference.

![At 390px: project location with the drawer closed, project drawer on Issues and workspace drawer on General](product-ui-redesign/navigation-mobile.webp)

**Review before implementation.** Compare both scopes and SQL Editor at 1440px and 390px.
Check the two logo behaviors, single and multiple workspaces and canceled switches. Start
with empty storage, collapse the current group, reload, follow a deep link, switch scopes
and return. Verify that only an explicit toggle changes the saved choice. Follow the
[dashboard navigation contract](../agents/frontend-ux.md#dashboard-navigation) and verify the
header, both sidebars, route transitions and keyboard focus in the browser. See section 2 of the
[pre-PR checklist](../pre-pr-checklist.md).

## Dashboard layouts

Stage 2.4 aligns the content inside the navigation shell. It does not redesign individual
pages or change the SQL Editor. The shell owns the destination title. Keep resource names
such as a plan title below the breadcrumb, but don't repeat Home names or the project path.

### Use the available pane

Subtract the sidebar, docked panels and scrollbar before applying the page insets.
Hiding the sidebar should return its full width to the user. For example, at 1440px,
Issues has 1184px with the 208px sidebar and 1392px without it. At 390px it has 358px.

| Surface | Layout and rationale |
| --- | --- |
| Workspace and Project Home | Keep the shell fluid and center Home content as described in [F5](#f5-home). |
| My Issues and project Issues | Let long titles and status information use the pane. Align filters, rows and pagination without a second inset. |
| Plan and deployment details | Keep the full width for SQL, tasks and file comparisons. Align the sticky title, metadata and phase area. Narrow the marker gutter on phones. |
| Operational tables | Scroll wide columns locally. Keep the create action aligned to the trailing edge when filters wrap. Center loading and empty states in the visible area. Align recovery alerts with the toolbar. Leave one 16px gap above the pager. |
| Resource lists and details | Open a resource from its name without changing selection. Restore database filters on Back. Distinguish a new project from a filtered empty result or a failed read. Stack Sync Schema targets above the preview on narrow panes. |
| Add instance | Center the form and actions in the same 1024px maximum width, including insets. At 1440px, 976px of content leaves room for three engine choices per row without wrapping longer names such as OceanBase (MySQL). |

Add instance keeps its own form scroller. Let the grid use fewer columns as the
available space shrinks. Account for the same scrollbar space in the form and action
row, including when help is open. At 390px, show one engine per row and align the
first field and Cancel at x=16. Do not introduce a second page scrollbar.

### Resource history and access reviews

The dashboard header identifies the history record. In the body, keep the
database name and the Changelog or Revisions tab as return links. Preserve
the database scope and show the exact timestamp.

Use the same account controls in workspace and project administration.
Name row actions for their target and link identity providers by name.
In grant and revoke flows, identify the scope beside the affected accounts.
Review bulk changes against the original selection. For revocation, preview
three accounts and offer "Show N more" for the rest. Keep the scope, consequence
and actions visible while scrolling through the expanded list.
For a service key reset,
identify the account and explain when the old key stops working. Keep secrets
out of the review and never repeat a reset to retry copying.
See [confirmation popovers](../agents/frontend-ux.md#contextual-confirmation-popovers).

### Settings and save recovery

Padded sections own the spacing around their divider. Don't add a parent gap between
them. Align Update with the fields and show actions only for pending edits or a save
in progress. Preserve the draft after a failed save. Show one alert above the actions,
identify unsaved sections on partial failure, and ask the user to verify uncertain
outcomes before retrying. Do not cover Update with a second notification.

Allow for wrapped feedback and actions. If the message would crowd out the controls,
let it scroll with the form. Keep the last field and its error reachable by keyboard.
See [layout acceptance checks](../agents/frontend-ux.md#dashboard-layouts).

## 8. Pages (F1 to F9)

### F1. Issues

**Stage 3.2 list views implemented.**

![Issues](product-ui-redesign/issues.webp)

**Files:** [`IssueTable.tsx`](../../frontend/src/components/IssueTable.tsx),
`ProjectIssueDashboardPage.tsx`, `MyIssuesPage.tsx`.

- Follow GitHub's pull request list. The first line of a row is the title and its labels. The second
  line is number, author, time, type and risk. On the right is who it waits for and the approval
  count.
- Three views above the list: Waiting for my approval, Created by me, All issues. Each one fills the
  search box, and the search syntax doesn't change.
- Filters are menus in the list header: Author, Type, Risk, Approval, Label, Created and sort. Check
  each against the filters in `issue_service.proto`, and leave out any the API can't do.
- A switch for comfortable or compact rows. Compact hides the second line but keeps the risk icon.
- My Issues mixes projects, so each row also names its project, first on the second line. In compact
  rows the project stays, next to the title. Inside a project, leave it out.
- Ticking a row turns the header into bulk actions.
- Remove the blue banner (`issue.subtitle`).

**Don't add:** open and closed counts, or check results per row. The list API returns neither.

### F2. Plan review

![Plan review](product-ui-redesign/plan-review.webp)

**Files:** `routes/project/plan-detail/ProjectPlanDetailPage.tsx` and its `components/`. Read
[plan-comment-card.md](plan-comment-card.md), [plan-one-review.md](plan-one-review.md) and
[plan-review-findings-group.md](plan-review-findings-group.md) first. Their behavior stays.

- A row of three steps at the top replaces the timeline down the page: **Changes**, **Review**,
  **Deploy**. Each has a status icon and one line of facts. The current step has the same underline as
  a tab.
- Two columns: the change and its activity on the left, and on the right a quiet column of about 264px
  with Approval, Checks, Labels and Options. On narrow screens the right column goes below.
- On those narrow screens, one compact line under the title, beside the Review button, keeps what a
  reviewer needs before acting: the risk badge, `0 of 1 approved` and the checks result. Each part
  jumps to its full section. Deploy uses the same line.
- Databases are one line, grouped by environment, so Prod is marked once.
- The picture shows a plan with one change. A plan with several keeps its change tabs
  (`PlanDetailChangesBranch.tsx`), and the databases, SQL and Options follow the selected change.
- The SQL keeps Edit. Everything else moves into the ⋯ menu.
- Each thread appears in full once, under its line of SQL. Activity shows one line for it, and Show
  opens it.

**Keep:** the comment card, its place under the line on the soft fill, replies, Ask Agent, Resolve,
comment links, and the Review button at the top right.

**Not drawn yet:** plans with hundreds of files or databases. Keep today's database tabs for those.

### F3. Deploy

| Ready | Failed |
| --- | --- |
| ![Deploy](product-ui-redesign/deploy.webp) | ![Deploy failed](product-ui-redesign/deploy-failed.webp) |

**Files:** `plan-detail/components/deploy/`, `lifecycle/DeployStageActions.tsx`,
`PlanDetailTaskRolloutActionPanel.tsx`.

- The button names the place: **Deploy to Prod**. A small dialog lists the databases, offers Schedule
  and asks once. It replaces the side sheet for running tasks, so it must also keep that sheet's
  validation errors and its Skip prior backup option.
- **After a failure, the button says exactly what it will run.** Today's stage action also runs tasks
  that were canceled or never started (`RUNNABLE_TASK_STATUSES`), and that stays. When only failed
  tasks are left, it says **Rerun 1 failed**. Otherwise it says **Deploy remaining 3 to Prod**. The
  dialog lists every database it will run, grouped as failed, canceled and not started. The picture's
  "Rerun failed" has no count and covers only the first case.
- Stages are tabs with counts.
- The SQL shows once below the stages **only when every task in the stage uses the same sheet**
  (`sheetNameOfTaskV1`), as in the picture. A plan can hold several changes, or different SQL for each
  database. Then keep each task's own SQL in its row, as `useDeployTaskStatement` loads it today.
  Release tasks keep their own list of files, which can differ by database.
- Bulk actions appear only after a database is ticked.
- On failure, the failed database comes first and is open. Its own error is the headline and appears
  once. Below it is what happened to the data, then Skip and Ask Agent. The log is folded.

**Careful:** only say "Rolled back. Nothing changed on this database." when the task-run log proves it.
MySQL can't roll back most schema changes, so there the line must say what stayed. Hide Ask Agent when
AI is off.

**Not drawn yet:** stages with hundreds of databases. Keep paging and `DeployTaskFilter` for those.

### F4. Releases

| List | Detail |
| --- | --- |
| ![Releases](product-ui-redesign/releases.webp) | ![Release detail](product-ui-redesign/release-detail.webp) |

**Files:** `ProjectReleaseDashboardPage.tsx`, `plan-detail/components/release/`. Read
[release-plan-page.md](release-plan-page.md) first: a release opens as a plan page, and that stays.

- Name each release after its change: the pull request title, then the commit title, then the release
  ID. `Release.VCSSource` already returns both titles.
- Second line: ID, author, pull request, commit, number of files. Right side: each stage with how many
  databases are done.
- On the detail page the first step is the source, with the Git provider's icon, in place of Review.
  The right column holds source and release facts.
- A failure names the file, and the line when the log gives a position.
- Remove the blue banner (`release.list-description`).

### F5. Home

Stage 3.1 centers an 800px content group in the existing dashboard pane.
Use the full inset width on phones. Keep the shared header, scroller and
[Home UX contract](../agents/frontend-ux.md#home-and-onboarding).
See the [full-page comparisons](https://docs.google.com/document/d/13tOzRnGCyFws3642QPIB54XE6wbU9CTSNqnnA3mYrgE/edit).

#### Workspace Home

[Workspace Home](../../frontend/src/routes/workspace/LandingPage.tsx) leads
with a question and the existing composer where supported. Keep starter
prompts, scope and Send inside. Neither Home page shows a composer or
AI setup notice in self-hosted releases, regardless of settings access.
Keep AI settings and the global Agent entry point separate from Home.

[Getting started](../../frontend/src/modules/workspace-setup-guide/WorkspaceHomeGettingStarted.tsx)
shows the resolved journey inline with progress and one current action.
Preserve the bottom guide, blocked steps, completion and dismissal.

**Awaiting your approval** and **Created by you** each preview up to three open
items across accessible projects, newest update first, with the project shown
for each. Give approvals priority so items in both sets appear only once. View
all opens My Issues with the matching cross-project filter. These bounded
previews are not a deployment or risk feed. Hide each section when empty and
offer independent retry on failure.

**Jump back in** opens the last accessible project at the saved path. Omit
it without a resolved destination. Preserve ordered, customizable shortcut
tiles with 12px gaps. Keep Customize available with no selections.

#### Project Home

[Project Home](../../frontend/src/routes/project/ProjectHomePage.tsx) keeps
the optional compact composer. Split the existing issue queries into the
project's pending approvals and the user's other open issues. Show up to three
per section, with timestamps and permission-aware links. Give reviews priority
when an issue is in both sets. Keep successful results during partial failures.

Stack **Awaiting your approval** and **Created by you** above Databases. Align
permitted Query and Change actions with that heading and wrap them underneath on
phones. Preserve SQL Editor entry and the default project's restrictions. Show
eligible suggested actions with a brief setup context last, or first after the
composer when both lists are confirmed empty. Never infer an empty project from
unavailable or failed discovery. Archived projects retain their read-only
notice.

#### SQL Editor Home

[SQL Editor Home](../../frontend/src/modules/sql-editor/components/Welcome.tsx)
shares the 800px Home column, not the dashboard's issue feed. Keep the editor
shell and landing preference. At the root, put the task heading inside the
optional composer section, followed by the searchable project directory.
Without a composer, start with Projects. On self-hosted releases, omit setup
prompts on both views; keep the Agent shortcut when already configured.

In a project, lead with the name, resource ID and optional composer. Stack
Databases, Recent queries and eligible access grants. Place **New query**
beside **Find database** rather than above the composer. New query starts a
fresh worksheet; Find database browses the project's databases. Keep setup
permission-aware and distinguish empty results from loading or failure.
Stack database and instance names in narrow rows. Below 800px, keep
**Open saved query** with recent queries while the sidebar is hidden.

### F6. SQL Editor

**Stage 3.5** covers the editor workbench, separate from [Home](#sql-editor-home). Keep the
[entry contract](../agents/frontend-ux.md#sql-editor-entry); a new worksheet
or database picker flow requires separate product review.

![SQL Editor](product-ui-redesign/sql-editor.webp)

**Files:** [`EditorAction.tsx`](../../frontend/src/modules/sql-editor/components/EditorAction.tsx),
`RunQueryButton.tsx`, `QueryContextSettingPopover.tsx`, `AdminModeButton.tsx`, `OpenAIButton.tsx`,
`SQLEditorHeader.tsx`, `SchemaPane/`, `AsidePanel/`.

- Toolbar, left to right: **Run** with its menu, the connection, then Save, Share, ⋯ and Agent. The
  connection sits beside Run, because running the right query on the wrong database is the costly
  mistake.
- The Run menu holds Explain, the data source and the row limit. Don't put them on the toolbar.
- The ⋯ menu holds Upload SQL and Admin mode.
- One strip of icons instead of two. The schema tree lists views, functions and sequences by name.
- The schema tree marks columns that **may be** masked, and only results say a column **is** masked.
  Real masking depends on the user, exemptions and access grants, so the tree can't know it. Give the
  tree a quiet `shield` icon with the tooltip "May be masked, depending on your access". Keep the
  crossed-out eye and the masking reason for results. The picture uses the eye for both. A column
  without a mark is not a promise that it's readable, so never say it is.
  The mark comes from the column's semantic type in `GetDatabaseCatalog`. The editor doesn't load that
  today, and it needs `bb.databaseCatalogs.get`, so ship the mark in its own PR and show none without
  the permission.
- Export is a plain button. Run is the only strong one.

**Keep:** the shaded statement, which is the one Run will run. Also the home tab, engine icons,
history, saved queries, the monospace grid, themes, and a logo that isn't a link.

**Careful:** packages and external tables also live in the second strip. Give them a place in the tree
before removing it.

### F7. Add instance

| Form | Connection failed |
| --- | --- |
| ![Add instance](product-ui-redesign/add-instance.webp) | ![Connection failed](product-ui-redesign/add-instance-failed.webp) |

**Files:** `components/instance/`, mainly `InstanceFormBody.tsx`, `DataSourceForm.tsx`,
`InstanceFormButtons.tsx`, `ConnectionRecovery.tsx`, `CreateDataSourceExample.tsx`.

- Frame the form in a bordered card (`rounded-sm border-block-border`) with
  internal section dividers and an attached tinted footer bar (`Cancel` on
  the left; outlined `Test connection` with plug icon and solid `Add
  instance` on the right). Use top-aligned labels in two-column rows on
  desktop (`>= 560px` container width) and single-column stacked rows on
  narrow screens.
- Start with the collapsed `Engine` selector paired beside PostgreSQL
  **Hosted on** choices (`Any host or cloud`, `Neon`). Expand the engine grid
  on request, up to three columns on desktop and one on phones.
- Pair **Name** (with editable ID below) and **Environment** (with rule
  hint below) in **Name and environment**. In **Connection**, pair
  **Authentication** + **TLS** (when TLS is disabled), **Host** + **Port**,
  and **Username** + **Password** (for plain password auth). Complex auth,
  TLS, IAM, and secret-manager fieldsets take full width.
- Show **Before you connect** in a sticky right-hand panel on desktop
  (`>= 960px` container width) with the SQL grant snippet, bottom `Copy` bar,
  and guide link. Below `960px`, fold it into an inline **Setup guide**
  disclosure at the Connection heading. Omit both for engines without
  examples or during Neon discovery.
- Summarize **More options** with live key-value defaults (`Databases to sync
  All`, `Connection database Default`, `SSH tunnel Off`, `Labels None`,
  `Parameters None`) and an outlined **Show** / **Hide** toggle.
- On a failed connection test, show an inline `Host not found` error under
  the red-bordered `Host` input for direct DNS lookup failures, and a single
  error alert (`variant="error"`) before **More options** with plain-English
  diagnosis, recovery actions (`Set up SSH tunnel`, `Ask Agent`, `Connection
  guide`), and `Show full error` below the actions. Preserve explicit
  confirmation before creating after a failed preflight.

**Keep:** the order of engine, name, connection; all engines; Neon import; pasting a connection URL;
secret managers; Ask Agent. Follow the [creation guidelines](../agents/frontend-ux.md#add-instance)
without changing the edit workflow or Neon import.

### F8. Audit logs

**Stage 3.9 implemented.**

![Audit logs](product-ui-redesign/audit-logs.webp)

**Files:** [`AuditLogTable.tsx`](../../frontend/src/components/AuditLogTable.tsx),
[`audit-log-format.ts`](../../frontend/src/components/audit-log-format.ts), used by the project
and workspace pages.

- Five columns on project audit logs: time, actor, action, target, result (plus a Project column on
  the workspace page). Everything else is in the row, which opens in place with a metadata strip
  (Method, Target + resource link, IP address, Latency) and side-by-side Request and Response JSON
  cards with Copy buttons.
- The target reads `Plan: Record shipment carrier` with the ID or instance below in small text.
- **Never fetch a resource to draw a row.** The title comes only from that event's own request or
  response, so it's the name the resource had at the time. Never borrow it from another row, because
  the resource may have been renamed in between. Without a recorded title, show `Plan: 101`.
- The action comes from the method name: `CreatePlan` becomes "Create plan". No list to maintain.
- A row of filter menus (Timeframe, Action, Actor, Level, plus Project on workspace) replaces the
  search box, using only filters the API supports (no unsupported "failed" filter). **Denied** and
  **Failed** are the only colored results; **OK** stays neutral.

### F9. Sign in

| Standard | Workspace with its own logo |
| --- | --- |
| ![Sign in](product-ui-redesign/sign-in.webp) | ![Sign in, custom logo](product-ui-redesign/sign-in-custom-logo.webp) |

**Files:** `SigninPage.tsx`, `SignupPage.tsx` and the other pages in `routes/auth/`,
`SplashLayout.tsx`, `AuthCard.tsx`, `AuthFooter.tsx`.

- Standard: a centered framed white card (`bg-background`, `border-block-border`) on a soft tinted
  canvas (`bg-control-bg`, not pure white), with the logo inside the card above the heading, SSO
  providers, divider, email/password form, and "New to Bytebase? Sign up". No right-side
  illustration artwork for now.
- With a custom logo: the same centered framed white card on `bg-control-bg` with the workspace's
  logo inside the card; omit "New to Bytebase?" and the Bytebase copyright line. The logo decides,
  not the plan.
- Languages move into one dropdown menu below the card in normal document flow.
- Other auth routes (`SignupPage`, `PasswordForgotPage`, `PasswordResetPage`, `MultiFactorPage`,
  `OAuthCallbackPage`) share the same tinted canvas and framed card; `WorkspaceSetupPage` keeps its
  two-column wizard layout.

**Keep:** every provider in its current order, show password, forgot password and sign up.

### Agent window and SQL Editor dock (Stage 3.11)

This is the conversation after opening Agent, not a replacement for the Home
composer. The Home artboard shows the entry point. The following layouts extend
it to existing chats, decisions, recovery, and work alongside a page.

- Use one header for Chats, Archive, the current conversation, New chat,
  preferences, minimize, and close. Give the conversation the space previously
  used by the permanent vertical toolbar. Open to the existing landing or
  continue behavior. Keep a single New chat command in the header.
- Measure **Agent width**, not browser width. A new floating window is at most
  750 by 610 px. At 800 px or more, history opens beside the answer by default.
  At 720–799 px it starts closed. On either layout, explicitly opening or closing
  history wins over the default, including after reload. Switching between active
  and archived lists keeps the pane open.
- At 480–719 px, use a temporary drawer. At 479 px or less, show one screen
  at a time with a way back to the chat. A phone uses the available viewport,
  including while typing; a narrow SQL Editor dock stays inside its reserved
  column. Neither changes a saved desktop choice. Resetting Agent preferences
  restores automatic behavior.
- Center empty prompts under the current scope. Keep member messages distinct
  from unboxed replies. Let SQL and results use the conversation width without
  widening the window. Show queued prompts in order and keep removal attached
  to each prompt.
- Keep the pending request and its actions together. Stopping a request is
  separate from answering it. Preserve request expiry, permission checks,
  recoverable drafts, and explicit review before SQL edits. Viewing a chat
  never repeats its actions.
- Minimize to a movable launcher. Make space beside a sheet or in its unused
  header area, and restore the resting position after dismissal. Keep ordinary
  dialogs usable alongside Agent; critical authentication stays above it.
  When input is needed, keep the notice clear of Save and Revert. Show a
  Close button rather than a timer. Closing the notice leaves Agent minimized
  and neither answers nor cancels a request.

See [Agent controls](../agents/frontend-ux.md#agent-controls) for the
interaction and sizing rules.

## 9. Decisions still open

Each one blocks only the work in the last column.

| # | Question | Suggested answer | Blocks |
| --- | --- | --- | --- |
| 1 | What color is production by default? Environment colors are stored, and today's default is saved as `#4f46e5`, so existing workspaces hold it. | For an environment whose color is empty or still `#4f46e5`: violet `#681b92` when it is marked as protected, neutral otherwise. Never touch a color an admin picked. | Violet badges. Everything else in A can land. |
| 2 | Should Home show Agent to self-hosted workspaces that set up AI? It's limited to Cloud on purpose today. | Yes, but as a product decision in its own PR. | That case in F5 |
| 3 | Are issue labels round, so a team's own labels look different from Bytebase's status? The contract bans round text badges. | Yes (decided in F1 via `IssueLabel` as the named exception in `check-ui-guideline.mjs`). | Implemented in F1; reuse in F2 |
| 4 | Does the copyright line go away on a sign-in page with a custom logo? | Yes (decided in F9) | Implemented in F9 |
| 5 | Does Admin mode belong in the ⋯ menu, or on the toolbar with its name? | ⋯ menu, as drawn | F6 |
| 6 | Does the SQL Editor keep the green dot for a live connection? | Show it only when the connection drops. | F6 |

**Out of scope:** dark mode for the whole product, one accent color per customer, and any change to
the website.

## 10. Finish line

For every PR:

1. Run the [frontend gate](../../AGENTS.md#frontend-changes): `pnpm --dir frontend fix`, then
   `pnpm --dir frontend test`. The gate includes the UI guideline and layering scanners.
2. Put before and after screenshots at 1440px and 390px in the PR, with the same data in both. Use
   made-up data, because the repository is public.
3. Use the changed screen with the keyboard only. Focus is always visible.
4. Check long text: Vietnamese or Spanish labels, a 60-character database name, an empty list and a
   failed request.
5. For A to D, check the SQL Editor in its light and dark themes.
6. Update the contract sections named above, and this doc's status and table.

The project is done when all 14 pieces have landed and the contract describes the product as it is.
