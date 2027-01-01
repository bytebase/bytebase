# Frontend UX Guideline

This is the canonical design and composition contract for Bytebase product UI.
It applies to React code under `frontend/src/` and complements the code-style
and ownership rules in `AGENTS.md` and `frontend/AGENTS.md`.

New shared UI and every UI element modified by a change must follow this
guideline. Existing code is not a design alternative to copy. Automated scanner
rules apply to all scanned product UI without a legacy baseline; passing the
scanner does not replace review of the workflow and rendered layout.

## Requirement Language

- **MUST** is required for new and directly modified UI.
- **SHOULD** is the default. Deviate only when the workflow has a concrete need
  and explain the reason in the change.
- **MAY** identifies a supported option, not a preferred default.

## Product Character

Bytebase is an operational database-development tool. Product UI MUST optimize
for repeated work, scanning, comparison, and safe action rather than marketing
composition.

- Keep information dense but organized.
- Prefer predictable navigation and persistent context.
- Make primary and destructive actions unambiguous.
- Avoid decorative cards, oversized page headings, and visual effects that do
  not communicate state or hierarchy.
- Do not put cards inside cards, with one exception. A **group frame** MAY
  hold the cards that belong to one parent entry in a list or timeline when
  all of the following hold:
  - The frame's first line names the parent and carries the control that
    shows or hides the group.
  - The frame is a border only: `border-block-border`, with the corners of the
    cards it holds and with no shadow, no fill and no title bar. The cards
    inside keep their own.
  - Nesting stops there. A card inside a group frame MUST NOT contain another
    framed box.
  - Only a parent that has cards gets a frame. Hiding them folds the frame to
    its first line. A parent with no cards is a plain line.

  A page section is an unframed layout region; cards are for repeated items or
  genuinely framed tools.

## Implementation Ownership

Use the following division of responsibility:

| Concern | Owner | Rule |
| --- | --- | --- |
| Behavior and accessibility | Base UI wrappers in `frontend/src/components/ui/` | Use the shared primitive before native controls or feature-owned interaction code. |
| Variants | CVA in the shared primitive | Add a named variant when consumers need the same visual state. |
| Repeated measurements | `frontend/src/components/ui/styles.stylex.ts` | Put stable control, form, row, and layout measurements in StyleX. |
| Contextual layout | Tailwind utilities | Use semantic, non-arbitrary utilities for local flow and responsive composition. |
| Color and theming | Tokens in `frontend/src/assets/css/tailwind.css` | Use semantic tokens; do not use raw palette colors or manual `dark:` overrides. |
| Page composition | Shared layouts and the recipes below | Do not rebuild page, form, sheet, or table frames per feature. |

Do not add a second styling framework. StyleX, Tailwind, and CVA are
complementary parts of the current system.

## Foundations

### Spacing

The product spacing vocabulary is 4, 6, 8, 12, 16, 24, and 32px.

| Relationship | Gap |
| --- | ---: |
| Icon and adjacent label | 6-8px, according to control size |
| Sibling controls and buttons, including wrapped rows | 8px |
| Field title and its direct description | 0px |
| Section title and its direct description | 8px |
| Form label/title and its control | 6px |
| Controls within one field | 8px |
| Related content within a section | 16px |
| Form groups, sections, and fields in a standard group | 24px |
| Major page regions | 24-32px |

- MUST use `gap-*`, `gap-x-*`, or `gap-y-*` for sibling spacing.
- MUST NOT use `space-x-*` or `space-y-*`.
- MUST NOT introduce arbitrary gap values such as `gap-[10px]`.
- Page layouts use a 16px content rhythm and 24px horizontal padding at
  desktop widths (1024px and up), 16px below. Use the variants provided by
  `WorkspacePageLayout` and `ProjectPageLayout` rather than adding competing
  outer wrappers.

### Controls

The `size` prop on shared controls selects the complete base contract.
Consumers MUST NOT override base dimensions or resize a managed icon
independently. A layout owner MAY use standard breakpoint-prefixed classes to
apply a complete responsive size contract; do not override only the height.
A specialized content-sized control MAY use `h-auto` when its height is
intentionally derived from its content and padding. This includes inline text
actions with no control padding and composite controls with an explicit padding
and typography contract. Icon-only controls MUST retain a shared size contract.
Do not replace the managed height with another fixed `h-*` or `size-*` value.

| Size | Height | Inline padding | Text | Icon | Internal gap |
| --- | ---: | ---: | --- | ---: | ---: |
| `xs` | 24px | 6px | 12/16px | 14px | 6px |
| `sm` | 28px | 8px | 12/16px | 16px | 6px |
| `md` | 32px | 12px | 13/20px | 16px | 6px |
| `lg` | 40px | 16px | 14/20px | 20px | 8px |

- Agent owners select the labeled or icon-only variant documented in
  [Agent Controls](#agent-controls). Consumers MUST NOT resize those icons
  independently to imitate another button group.
- `md` is the default for ordinary forms and commands. The Button `default`
  alias MUST match it. Fixed heights include borders. Icon-only buttons are
  square with no inline padding. Multi-selects and wrapping actions grow from
  the corresponding minimum. Multiline fields use 4/6/6/8px block padding
  for `xs`/`sm`/`md`/`lg` respectively.
- Match joined control heights and round only the outside corners. Keep one
  divider between controls and leave keyboard focus visible.
- Wrap ordinary action groups rather than shrinking controls. Keep the compact
  Agent composer actions on one row. On touch viewports (below 768px or coarse
  pointers), preserve 44px tap targets without inflating bordered, filled, or
  compact icon buttons to 44px: keep their canonical visual size (28px/32px)
  and expand the invisible tap area with `touch-ui:hit-area`, leaving unclipped
  vertical room and enough gap so adjacent hit areas do not overlap. Reserve
  visible `min-h-11` sizing for full-width borderless navigation or menu rows.
- `sm` is for dense toolbars, table controls, and repeated row actions.
- `xs` is for exceptional compact surfaces, not a way to fit too many actions.
- `lg` is for prominent actions or spacious onboarding flows, not ordinary
  dashboard pages.
- Equal width and height MUST use `size-*` when a shared component does not own
  the measurement.

### Typography

Use the self-hosted Zalando Sans (`font-sans`) for UI and prose, and Roboto
Mono (`font-mono`) for code, SQL, JSON, and query values. Keep the system
fallbacks for unsupported scripts and offline font failures. Use
`tabular-nums` for comparable numbers in proportional text.

| Role | Size / line height | Weight |
| --- | --- | --- |
| Caption, hint, error, secondary row text | 12/16px | Regular |
| Badge, group label, table header | 12/16px | Medium |
| Medium control text (including default buttons, `text-compact`) | 13/20px | Regular or medium |
| Code blocks, SQL and query values outside Monaco (`text-compact`) | 13/20px | Regular mono |
| Body, description, field value, breadcrumb, inactive navigation | 14/20px | Regular |
| Label, row title, large button, current navigation item | 14/20px | Medium |
| Page name in the top bar | 14/20px | Semibold |
| Compact section, field, empty state, issue in a list | 16/24px | Semibold, medium for issues in lists |
| Dialog, sheet, panel or group above 16px subheadings | 18/28px | Semibold |
| Page or resource title, page-level form section, key metric | 24/32px | Semibold |
| Monaco, including diff and placeholder | 14/24px | Regular mono |

- MUST use the role that matches the information hierarchy.
- Keep parent titles distinct from their children. A project title sits
  above its sections; an issue title sits above its activity and statement.
  In a sheet with a 16px step heading, use compact 14px labels for fields.
- Share the Tailwind type scale with StyleX and rich text through the
  `--text-*`, `--text-*--line-height`, and `--font-weight-*` theme variables.
  Shared overlay titles, group labels and results use the `typography`
  recipes in `styles.stylex.ts`. Markdown retains heading levels, bold (700)
  and italic emphasis; inline code must not enlarge the line box.
- Use `text-xs`, `text-compact`, `text-sm`, `text-base`, `text-lg`, and `text-2xl` with
  their default line heights. Use `font-medium` for 500 and `font-semibold`
  for 600. Keep the same role when switching a title into edit mode.
- Compact controls retain their shared size variant. Touch input text may
  use `pointer-coarse:text-base` to prevent focus zoom.
- Text measurements MUST use the rendered font and refresh after a font swap.
  Preserve user-resized columns, caret alignment, and selection.
- MUST NOT introduce arbitrary `text-[...]` or `leading-[...]` values.
- MUST NOT scale font size with viewport width or use negative letter spacing.
- Text MUST wrap, truncate, or be constrained deliberately. It must not overlap
  adjacent controls or resize a fixed-format surface.

### Color

Use semantic utilities backed by CSS custom properties:

| Meaning | Examples |
| --- | --- |
| Primary text | `main`, `main-hover`, `main-text` |
| Primary action | `primary`, `primary-hover`, `primary-pressed`, `primary-disabled` and corresponding text tokens |
| Selected values | `choice`, `choice-text`, `choice-bg`, `choice-hover`, `choice-bg-text` |
| Active modes | `selected`, `selected-hover`, `selected-text` |
| Focus and single-select indicators | `ring-accent`, `indicator`, `indicator-text` |
| Links | `text-accent`, `hover:text-main` |
| Controls and secondary text | `control`, `control-light`, `control-placeholder` |
| Surfaces | `background`, `control-bg`, `control-bg-hover` |
| Borders | `block-border`, `control-border`, `control-outline` |
| Status | `info`, `warning`, `error`, `success` and their hover tokens |
| Scrims | `overlay` with an opacity modifier |

- Use `solid` for a primary action, `choice` (`choice-bg` / `choice-hover`)
  for chosen values and selected buttons, and `selected` where SQL result
  selection needs a distinct tint. A default `ghost` button is neutral and
  `outline` keeps an opaque `background` surface.
- Use `choice` with `choice-text` for checked and mixed checkboxes, selected
  radios, on switches, selected calendar dates and multi-select checks. Use
  `choice-bg` for selected rows and menus. Derive these from the theme's
  primary pair with sufficient contrast on selected surfaces. Keyboard focus
  remains Cobalt (`indicator`), distinct from selection and hover. Keep
  navigation, links, Agent suggestions (`soft-accent`) and status on their own
  tokens.
- Disabled buttons retain their resting colors on hover and press, including
  when disabled with `aria-disabled`. Reserve space for the longer translated
  label when an action switches to a pending state.
- SQL Editor placeholders and secondary text must reach 4.5:1 on plain,
  tinted and selected surfaces. Adjust rendered colors, not stored themes.
- Mark SQL result selection independently of keyboard focus. Pair the tint
  with a visible row or column edge, or an inset ring for a single cell.
- Use `text-accent` for links. It resolves to a higher-contrast foreground
  than the selection fill on the default theme. Use `hover:text-main` for a
  color change; `hover:text-accent-hover` can match the resting color.
- Pair filled controls with their own foreground, including icons and split
  dividers. In SQL Editor, the primary, selected and destructive fills can
  require different foregrounds.
- MUST NOT use raw palette utilities such as `text-gray-600`, `bg-blue-50`, or
  `text-white` in new or modified product UI.
- MUST NOT use literal hex, RGB, or HSL values for product UI when a semantic
  token can express the role.
- MUST NOT add manual `dark:` variants. Theme scopes redefine the semantic
  tokens.
- A genuinely new semantic role belongs in `tailwind.css`; a one-off palette
  choice does not.

### Borders, Corners, Focus, And Layers

- Use `rounded-xs` (4px) for controls, checkboxes, badges, tags, selected
  tokens, menu items and tooltips, including Agent. Use `rounded-sm` (6px)
  for panels, framed tables, popovers and menus. Reserve `rounded-lg` (8px)
  for dialogs, the selection bar, comment cards and their group frames. Use `rounded-full`
  only for circular controls, avatars and lifecycle status stamps.
- Only menus, popovers and dialogs cast shadows. Use borders to separate
  adjacent panels and sheets. Preserve focus and selection rings.
- Bound menus to the available viewport and scroll long lists. Compact and
  regular items have 32px and 36px minimum heights respectively.
- Use `border-control-outline` when the boundary identifies a field, checkbox
  or radio. Essential boundaries and focus indicators need at least 3:1
  contrast on their surrounding surfaces. Keep keyboard focus visible on
  invalid and selected controls without hiding the error or selection.
- Use `border-control-border` for decorative control edges and `border-block-border` for region
  boundaries. The frame of a comment card is the one region boundary that
  takes `border-control-border`, in the Changes section and in Activity, so
  its edge shows on the gray statement without a shadow. A group frame keeps
  `border-block-border`.
- Interactive elements MUST have a visible keyboard focus state. Prefer the
  focus behavior owned by the shared primitive. Use the contrast-adjusted
  `indicator` for control focus, not a saved theme's raw accent. Match the
  ring offset to the themed background.
- Use `field-focus` for input-like controls and picker triggers. Strengthen
  the 1px `control-outline` border on hover. Focus uses the theme's
  `indicator` for the border and a 2px halo at 15% opacity. Keyboard navigation
  adds a 1px outline flush against the border (zero offset) so the two
  form a single continuous edge. Editing shortcuts such as Cmd/Ctrl+A
  MUST NOT switch focus mode. Invalid fields use the error color instead.
- For composite inputs, apply `field-group` to the visible frame. Show one
  indicator when editing, not a second ring inside it. Give embedded actions
  their own keyboard indicator. Don't apply the field recipe to action
  buttons, checkboxes, radio buttons, or selection highlights.
- Use the `overlay`, `agent`, and `critical` semantic layer families described
  in `frontend/AGENTS.md`. Feature code MUST NOT establish global stacking with
  raw z-index values or portal directly to `document.body`.

## Buttons And Icon Buttons

Choose emphasis independently of size. Use the existing
[`Button`](../../frontend/src/components/ui/button.tsx) appearances, not
custom colors. Give a group at most one primary command. A row of utilities
may have none.

For the primary command in a page toolbar, use one leading icon for a
recognizable action. Use `Plus` for Create, Add, New Plan, Connect instance
and Grant Access; `Download` for Export; `Pencil` for Edit; `Workflow` for
Change a database; `ShieldCheck` for Grant Exemption; and `ShieldUser` for
Request role. Keep setup, step and confirmation actions such as Set up
GitOps, Next and Save text-only. A feature badge replaces the leading icon.
Let Button supply the icon size and gap (16px and 6px for `md`); omit extra
icon margins. A labeled new-tab action uses a single trailing arrow instead.

| Appearance | Use |
| --- | --- |
| `solid` | The main action in a group, such as Update or Run. |
| `outline` | A supporting command that needs a visible boundary, such as Add label beside a field. |
| `secondary` | A quiet companion such as Cancel or a repeated row utility. |
| `ghost` | A borderless action on an existing surface, such as contextual help. It has the same emphasis as `secondary`. |
| `soft`, `soft-accent` | A persistent tint for a contextual action. Reserve the accent treatment for emphasis within that context, such as an Agent suggestion. |
| `selected` | A persistent choice, not an invitation to act. Expose the state, for example with `aria-pressed` on a toggle button. |
| `link` | An inline command in prose. Use an actual link for navigation. |

- **Intent:** Use `variant="destructive"` independently of appearance.
  Name the operation in the final confirmation. Keep reversible removal
  of an unsaved draft row neutral. Follow
  [Dialogs And Destructive Actions](#dialogs-and-destructive-actions).
- **Labels:** Keep a visible verb for primary, consequential or ambiguous
  commands. For a familiar action in a compact group, use
  [`IconButton`](../../frontend/src/components/ui/icon-button.tsx) rather
  than placing a lone icon inside a padded `Button`. Supply a localized
  `aria-label` and a matching tooltip available on hover and keyboard focus.
  Include the target for repeated actions. A tooltip alone is not a name.
- **New-tab buttons:** Use a real link. With a visible label, use one
  trailing `ArrowUpRight` and omit the leading destination icon. In a
  compact square, use the destination icon alone, never a second glyph.
  Name the destination and describe the new tab accessibly in both cases.
  For icon-only links include both in the hover and keyboard tooltip.
- **Sizing:** Use the shared [control sizes](#controls). Match the field's
  size for a suffix and use the same square targets for peer row tools.
  When space is tight, wrap between commands or move supporting actions
  into overflow. Do not shrink targets or hide essential labels.
- **Split commands:** Use a split only when the main command works without
  opening the menu. Give each half its own accessible name, focus indicator
  and enabled state. The trigger opens options without invoking the command
  or submitting the surrounding form.
  Escape closes the popup and returns focus to the trigger. Match heights,
  round only the outside corners and keep a visible divider. Neither focus
  ring may be clipped. Wrap the pair as a unit.
- **Pending:** Prevent duplicate activation, including keyboard submission.
  Distinguish progress from unavailability with a progress label or spinner
  and an accessible status. Reserve space for the longer localized state
  so other targets do not move. Disable conflicting actions, not unrelated
  tools. Preserve input on failure and restore available actions.

Keep the specific [Copy](#copy-controls), [Agent](#agent-controls) and
[alert](#alerts-and-recovery-messages) patterns. See the
[button mockups](../design/product-ui-redesign.md#button-and-iconbutton).

## Badges And Icons

### Badges

Use [`Badge`](../../frontend/src/components/ui/badge.tsx) for a short,
read-only fact. Choose the variant by meaning, not by page:

| Meaning | Variant | Example |
| --- | --- | --- |
| Metadata or count | `default`, neutral text on `control-bg-hover` | System, You, number of members |
| Neutral outlined label | `outline`, neutral text and border | Review risk level and issue ID |
| Current item | `secondary`, accent text on an accent tint | Current version |
| Outcome or warning | `success`, `destructive` or `warning`, matching text on a 10% tint | Approved, Rejected, Expiring soon |
| Action required | `attention`, warning outline on the page background | Manual step |

- Keep a visible status label. A dot or color alone MUST NOT carry the state.
  Keep counts next to what they count and use tabular numerals.
- Use `xs` inline and in tables, `sm` for a roomier 28px row. Keep 12/16px
  medium type, 4px corners and the shared padding. Let the name and badge
  wrap within their cell or move secondary content below them. Long names
  MUST remain available without obscuring a status or the next column.
- For navigation, use a real link with visible keyboard focus, not a badge
  with a click handler. A group link in Users MUST open only the group,
  not the user row as well. Use a button for a command. Do not nest controls.
- Keep removable [selection chips](#select-and-combobox), team labels and
  environment identities separate from status. Preserve configured colors
  and the protected-environment indicator. Team-defined issue labels render
  as round tinted pills through [`IssueLabel`](../../frontend/src/components/IssueLabel.tsx)
  (the named `no-text-pill` exception in `check-ui-guideline.mjs`) so they
  stay visually distinct from Bytebase's square status badges.

### Icons

- Use Lucide for categories and [`EngineIcon`](../../frontend/src/components/EngineIcon.tsx)
  for a named database or instance with a known engine. Keep the resource
  name if no logo exists. Use the engine name as `alt` when the logo alone
  identifies the engine, or `alt=""` when adjacent text already names it.
- Use 16px inline and 20px for leading resource logos in tables unless the
  owning component specifies a size. Keep [`TaskStatusIcon`](../../frontend/src/components/TaskStatusIcon.tsx)
  for rollout tasks and stages. Use [IconButton](#buttons-and-icon-buttons)
  for an icon-only command, not a clickable SVG.
- In Review, use a neutral outlined risk label with a 14px icon. Pair the
  level with `Shield` (low, neutral), `TriangleAlert` (moderate, warning)
  or `OctagonAlert` (high, error). Compact Issues rows keep the
  distinct moderate and high shapes even without labels. Keep low risk
  omitted where it is already hidden. Never map an unknown level to low.
- Hide decorative icons from assistive technology. When a status icon
  stands alone, give it `role="img"` and a localized accessible name such as
  “High risk”. A tooltip supplements the name, never replaces it. Static
  indicators MUST NOT add a tab stop.

Compare the implementation with the [badge and icon mockups](../design/product-ui-redesign.md#badge-and-icon).
Test long translations at desktop and narrow widths, keyboard navigation for
links and commands, and status shapes in grayscale and in each supported theme.

## Dashboard Navigation

Stage 2.3 proposal for review. Use the shared dashboard shell, not a new
header on each page. See the
[desktop and phone mockups](../design/product-ui-redesign.md#7-left-sidebar-and-top-bar-e).

- **Scope.** Project Issues is project-specific. My Issues always spans projects:
  keep it in the profile menu (opening in a new tab from SQL Editor), mark it
  current on /issues and retain the last accessible project's sidebar without
  changing filters or permissions. Opening an issue adopts that issue's
  project. Without a project, use the workspace sidebar.
- **Logo and return.** The dashboard logo opens the current project Home. From
  workspace navigation, return to the project visited in this tab only after
  verifying access in the current workspace. Fall back to the chooser, not a
  different recent project. The SQL Editor logo stays noninteractive.
- **Dashboard sidebar and drawer.** Reserve the same row directly below the
  logo (34px desktop, 44px phone). In project navigation show the bordered
  project picker with the project name and up/down chevrons, and **Home** on
  the house link. In workspace navigation, show a bordered **Back to
  `<project>`** link when this tab has a verified last-visited project;
  otherwise show the project picker with **Select project**. Use the workspace
  name as the label of the house link to /landing, exposing the full name and
  Workspace home description even when truncated. Keep both rows aligned across
  contexts. Open the picker in place and only mark a project current in project
  context. Omit the sidebar picker on the dedicated chooser.
- **Entry.** Honor setup, the default editor setting and meaningful visits.
  Otherwise show the [project chooser](../../frontend/src/routes/workspace/ChooseProjectPage.tsx).
  Only resume projects for the signed-in user in the active workspace.
- **Project switching.** Dashboard and SQL Editor use the same single-line project
  trigger. Focus search on open. Keep its continuous indicator underline (1px
  pointer, 2px keyboard). Use the navigation view of
  [ProjectPicker](../../frontend/src/components/ProjectPicker.tsx), not the editor
  directory's tabbed table. Show one list: accessible recents in visit order,
  then other projects by title. Deduplicate by resource name. Check the current
  row; add a muted inline ID for duplicate titles and ID-only matches.
  Use 32px desktop rows and 44px phone targets. Search all accessible projects
  by title or ID. Only results scroll. Append pages, preserve loaded rows on
  failure (including verified recents when the directory fails) and support
  Load more, Retry and Clear. Arrow keys move between
  results; Enter chooses a result and Escape returns focus to the trigger.
- **Destinations.** Open project Home on the dashboard and the project's editor
  in SQL Editor. Pin New project below dashboard results only with create
  permission. Pin SQL Editor home instead in the editor.
- **Account.** Show the workspace under the person's name. Keep Free-plan help.
  In the menu, label the workspace name **Current workspace** and let it wrap.
  Make the name itself the single link to /landing, not a separate menu command.
  Use plain text on /landing or without basic workspace access. Follow dashboard
  navigation guards in the same tab. From SQL Editor open a new tab with the
  external arrow and accessible new-tab hint. Keep administrative destinations
  in the workspace sidebar.
  Only show Switch workspace for multiple memberships. Replace the menu contents
  in place, focus Back and mark the current workspace. Back, Escape or selecting
  the current workspace restores focus to Switch workspace. A dashboard switch
  resumes the destination workspace's last accessible project or opens the chooser.
  An editor switch opens its SQL Editor home. Constrain the account menu to the
  available height at every width. When verification is required, ask for an
  authenticator or recovery code in a dialog. Keep the current page and edits
  available on cancellation or failure. Reload other tabs only after success.
  Record dashboard sidebar destinations and project Home only on permitted
  arrival. Remove saved subpages when a project becomes inaccessible.
  Skip unavailable projects and transient visits when restoring a destination.
- **Unsaved work.** In the dashboard, honor the page's leave guard before
  switching the session. Cancel preserves the draft; confirm switches once.
  In SQL Editor, warn and block same-tab switches to a different project or
  workspace while any worksheet has unsaved SQL. Do not offer to discard it.
  Preserve scope, session, URL, tabs and drafts. Allow SQL Editor home and a
  return to the retained project without losing worksheets. Ctrl/Cmd-click
  on a project or SQL Editor home opens a separate editor tab.
- **Desktop.** At 768px and above, use a full-height 208px sidebar beside
  the top bar. Show it by default on every dashboard page, including both
  Issues views. **Hide sidebar** beside the logo hides the whole column.
  **Show sidebar** MUST be the first control in the top bar when hidden.
  Remember this choice independently of the phone drawer. Keep the switcher
  and account outside the scrolling list. Use 30px minimum destination rows,
  14/20px labels, 16px icons and an 8px icon gap. Keep sibling labels aligned
  and indent children. Do not resize shared buttons to fit a row.
- **Groups.** Use peer disclosures, not an Administration parent. Workspace:
  Resources (Projects, Instances, Databases, Environments), IAM & Admin, CI/CD,
  Data Access, Integration, Settings. Project: CI/CD, Database, Data Access,
  Manage. Preserve route highlights, permission and deployment filters and
  default-project exclusions. Omit empty groups.
- **Expansion.** Expand every visible group without a saved choice, including
  new groups. Persist each manual toggle immediately in `localStorage` by
  user, workspace, optional project and stable group ID. Share these choices
  between desktop and drawer, separately from sidebar visibility. Fall back
  to in-memory choices if storage is unavailable.
- **Current page.** Routes, deep links, reloads and drawer opens MUST NOT
  change expansion. If the current link is hidden, subtly highlight the
  collapsed group and describe the current page accessibly. Keep
  `aria-expanded="false"`; reserve `aria-current="page"` for the visible
  current link. Users can collapse a group while viewing its child.
- **Location.** Use a 44px minimum top bar (52px below 768px). Show the destination
  once, with a linked parent for nested pages. Match the sidebar: use
  `Plans / #109` for regular plans, `Plans / Create Plan` for drafts and
  `Releases / #117` for releases and GitOps plans. On Home show the actual
  workspace or project name. Keep the project resource path next to the name
  in the top bar, never in the Home body. Let it wrap below the name on
  narrow screens. When the sidebar is hidden, the project picker
  serves as the Project Home heading and prefixes other project locations.
  The top bar owns the page heading. Do not repeat it in the body, even
  under a longer label (e.g. **MCP Integration** below **MCP**). Keep
  descriptions, resource paths, actions, section headings and distinct
  resource titles such as the plan title under its number. Long names MUST NOT
  displace the destination or actions. Preserve the main scroll container
  and restoration, banners and setup guide.
- **Global tools.** On every dashboard page keep SQL Editor immediately
  before the outlined [Agent entry](#agent-controls) in the top bar, never
  in the destination list. At 1024px and above use a quiet **SQL Editor ↗**
  link and labeled Agent button. Below that use separate outlined terminal
  and bot icons, 28px square with 44px targets below 768px. Keep Agent
  available independently of the Home composer and sidebar visibility.
- **Phones.** Below 768px, use the existing left sheet, 304px wide at 390px
  and constrained to the viewport. Use at least 44px navigation targets.
  On open, scroll the list to the current link or its collapsed heading.
  Never expand the group or scroll the page behind the sheet.
- **Keyboard.** Use links for destinations with `aria-current="page"` on
  the current page. Use named disclosure buttons with `aria-expanded` for
  groups. Keep desktop focus order sidebar, top bar, page. Move focus to the
  corresponding show/hide control when toggling. A hidden navigation tree
  MUST be inert. In a drawer, contain focus, dismiss the innermost popup
  first on Escape and return focus to its trigger. Closing the drawer returns
  focus to the opener. Close it after a successful route change.

Verify My Issues, project Issues and a nested destination at 1440px and
390px. Check keyboard-only navigation, short viewports, long translations,
restricted destinations, multiple workspaces and a canceled unsaved-change
prompt. Verify both logos, the same picker in both surfaces and its different
destinations. Verify all groups start open with empty storage. Collapse the
current group, reload, deep-link to a child and reopen the drawer. Check
that the group stays closed until toggled and other scopes are unaffected.

## Home and Onboarding

Stage 3 page proposals MUST follow the existing [foundations](#foundations)
and shared component contracts. A mockup does not create an exception. Review
any necessary change to a shared pattern separately before adopting it on a page.

Follow the [Home design](../design/product-ui-redesign.md#f5-home). Center
Home content in the available pane (up to 800px) without changing the shell,
page insets, or main scroller. Use full-page comparisons at 1440px and 390px.
Include scenarios omitted from the artwork.

- Keep the [Agent starter](#agent-controls) inside the composer. Retain its
  wrapping 12px label and the [compact composer](#compact-composer) footer.
  Let the empty field fit the translated placeholder. Preserve the existing
  draft height and scrolling once the user starts typing.
- Self-hosted release builds MUST NOT show a Home composer or AI setup
  notice, even for administrators. Keep approvals independent of AI.
- On the dashboard, show up to three open items awaiting the user's approval
  followed directly by up to three open items created by the user — across
  accessible projects on Workspace Home and scoped to the current project on
  Project Home. Hide each preview after a successful empty response. View all
  opens the corresponding filtered issue list. Give approvals priority to avoid
  duplicates in the creator preview. Preserve partial results, retry and access
  checks.
- Preserve the [Quick link components](../../frontend/src/components/ui/quick-link.tsx),
  individual borders, 12px grid gaps, responsive columns and saved order.
  Keep Customize with no shortcuts. Show Jump back in separately only when
  the saved project resolves; preserve its original path.
- Keep Getting started inline with ordered steps, current action, progress and
  bottom guide. At narrow widths let the setup and project next-step actions
  wrap below their descriptions. Keep the completed guide's dismiss
  [IconButton](#buttons-and-icon-buttons) beside its message.
- Place Query and Change with Databases, wrapping below its heading on
  phones. Promote next steps above the lists only when both are known empty.
  Keep archived projects read-only.

**Review checks.** Compare the same data and permissions at 1440px and 390px.
Check the AI, setup and project states shown in F5, long translations, empty
shortcuts, both sidebar states, keyboard focus and archived or restricted
projects. Check visible [control sizes](#controls) separately from tap targets.
Verify adjacent targets do not overlap each other or the text input. Keep
[SQL Editor entry](#sql-editor-entry) unchanged.

## SQL Editor Entry

- Links from outside SQL Editor MUST open in a new browser tab. Use
  [SQLEditorButton](../../frontend/src/components/SQLEditorButton.tsx) and the
  [new-tab button pattern](#buttons-and-icon-buttons) for commands. Keep the
  accessible new-tab description and project and database targets. Do not change
  navigation within the editor or replace its header with the dashboard bar.

- Center SQL Editor Home in the same 800px content column as dashboard Home.
  Show the workspace prompt heading only with its composer. Keep the project
  directory usable without AI. On both Home views, hide the unconfigured
  Agent fallback on self-hosted release builds. Preserve configured Agent access.
- On SQL Editor Project Home, stack Databases, Recent queries and access
  grants in that order. Keep New query and Find database with Databases;
  when discovery confirms no databases, omit New query and offer instance
  setup only where permitted. Below 800px, put Open saved query with history.
- SQL Editor Project Home's New query command MUST create and select a fresh,
  disconnected local worksheet before opening the project-scoped database
  drawer. Selecting a database connects that same worksheet without executing
  SQL. Dismissing the drawer preserves the worksheet and returns editor focus.
- Starting another query MUST preserve parked worksheets and their SQL,
  connections, and batch targets. Blank worksheets MUST NOT create remote
  saved queries until normal autosave has SQL content to save.

## Tabs

- Use [Tabs](../../frontend/src/components/ui/tabs.tsx) for peer panels, not
  commands. Underline the selected label with the 2px `primary` bar and use
  semibold `text-main`. Keep the Cobalt (`indicator`) inset focus ring distinct
  from selection.
  Preserve the tablist's arrow keys, Home/End and activation behavior. Do not
  activate a tab just because a user scrolls or resizes the strip.
- **Independent sections** (database detail, settings, MCP tools, presets):
  use [SectionTabs](../../frontend/src/components/ui/section-tabs.tsx).
  Fit labels at 14px with 16px gaps, then 4px gaps. If they still overflow,
  reserve space for the selected label and a localized **More (n)** button
  outside the tablist. List only hidden items in source order, including
  disabled states. On selection, show and focus the chosen tab. Escape
  returns focus to More. A custom filter with no matching preset MUST NOT
  acquire a selection. Restore all tabs when they fit.
- **Ordered or user-managed strips** (environments, deploy stages, editor
  documents, results, SQL review engines in canonical order): use
  [TabScroller](../../frontend/src/components/ui/tab-scroller.tsx)
  around a single intrinsic-width row. Preserve order, native touch and
  trackpad scrolling, and per-tab actions. Use `aria-selected` on tabs or
  `data-tab-active` on a custom document or stage to reveal selection.
  Chevrons MUST be named buttons outside the tablist, visible only in
  directions with more content. Do not replace the sequence with More.
- Keep group actions outside the scrolling region. Move environment actions
  above the row on narrow screens. Verify long labels, keyboard access,
  selection after resize, both scroll ends and the no-overflow case.
  See [Tabs examples](../design/product-ui-redesign.md#tabs).

## Tooltips

Use [`Tooltip` or `BlockTooltip`](../../frontend/src/components/ui/tooltip.tsx)
for short, supplementary text. A tooltip MUST NOT contain links, buttons or
other interactive content. Keep validation, essential status and instructions
needed to proceed visible without opening an overlay.

- **Commands.** Attach the tooltip to the [named control](#buttons-and-icon-buttons)
  itself. Show it on hover and keyboard focus. Don't add a second tab stop or
  intercept the first tap to show a hint. A tooltip never supplies the only
  accessible name.
- **Help.** Use a named, focusable trigger for supplementary help, not a bare
  SVG. Associate the explanation with its trigger. If people need to tap to
  inspect details, follow a link or interact with the content, use a
  [Popover](../../frontend/src/components/ui/popover.tsx) instead. Use
  [HelpPopover](../../frontend/src/components/ui/help-popover.tsx) for a
  standalone help icon with a short explanation. Keep the trigger separate
  from neighboring controls and their labels. Toggle on click, tap, Enter or
  Space. Keep the content open as focus enters it. Escape closes it and
  restores focus to the trigger. Dismiss on outside interaction.
- **Clipped text.** When the tooltip repeats a value, show it only if the
  rendered text overflows. Recheck after resizing or changing the value.
  Prefer wrapping or an existing detail view on touch screens. Reuse an
  existing link or button for keyboard access. A focusable container such
  as a tab panel doesn't replace focus on an individual value. If there's no
  other way to read the full value, make only the clipped text focusable,
  not every table cell.
- **Disabled actions.** If a missing prerequisite blocks the next step, put
  the reason outside the disabled control and associate it with the control.
  Show a separate, reachable recovery link only when the user can act.
  Don't rely on a disabled button or its wrapper to receive focus.
- **Dismissal and placement.** Escape dismisses a tooltip without moving
  focus or closing the parent surface. Allow the pointer to enter the text.
  Close when neither hover nor focus remains. Keep the hint in the viewport,
  wrap long identifiers and avoid covering the trigger. Use the owning layer,
  including [`AgentTooltip`](../../frontend/src/modules/agent/components/ui/AgentTooltip.tsx)
  inside Agent. Keep the shared 4px corners and no shadow.

Compare the [tooltip mockups](../design/product-ui-redesign.md#tooltip) at
1440px and 390px. Check mouse, keyboard and touch, long translations, and
contrast in the active theme, including SQL Editor.

## Copy Controls

Determine the owning interaction group first: inline hint, toolbar, field, or
dialog. The same Copy action does not imply the same geometry. Match the
group's density, height, and sibling roles, preserve meaningful state and
hierarchy, and apply the complete contextual recipe rather than a blanket
default.

Geometry and emphasis are independent. Size and alignment normalization MUST
preserve the workflow's primary, secondary, link, destructive, and disabled
treatments unless its action hierarchy is intentionally being redesigned.
Do not add outlines to quiet links or demote a primary Copy action merely to
match another Copy utility.

Group Copy commands by purpose. Use [CopyButton](../../frontend/src/components/ui/copy-button.tsx)
for ordinary text copying; icon-only CopyButton delegates its square geometry
and managed icon to [IconButton](../../frontend/src/components/ui/icon-button.tsx).
Choose a complete size contract rather than overriding padding, width, height,
or icon size at the caller.

The owning surface selects density; the presence of a Copy label does not.
For example, Data Explorer keeps a regular `md` Copy split command beside its
32px search field, while the SQL result view uses a compact `sm` action group.
Measure the entire group, including borders and wrappers, against neighboring
controls. Its local bordered view selector has a 28px outer minimum while
retaining compact segment content; this is not a global segmented-control size
change. Metadata Copy remains muted, not promoted to toolbar emphasis.
Cell-detail Format and Copy tools share the `sm` square contract and an 8px
sibling gap; binary-format controls inside the table keep their compact inline
contract. Keep square tool dimensions stable when their emphasis changes.

| Purpose | Contract |
| --- | --- |
| Inline identifier, value, or dense metadata/gutter utility | Icon-only CopyButton defaults to `xs`: 24px square, zero inline padding, and a 14px icon. The compact history-metadata pair and document gutter use this contract; standalone row/block toolbars use `sm` instead. |
| Toolbar, row, message, or block utility | Icon-only `sm`: 28px square, zero inline padding, and a 16px icon. Use neutral `secondary` appearance and match adjacent tools. |
| Form field suffix | Icon-only `md`: 32px square with a 16px icon when paired with a 32px field. Read-only content does not justify a smaller Copy target. |
| Standalone labeled or split Copy | Dense action groups use `sm`: 28px high, 8px inline padding, 12/16px text, a 14px icon, and a 6px icon-label gap. Regular toolbars may select the full `md` contract: 32px height, 12px padding, 13/20px text, a 16px icon, and a 6px gap. A neutral utility may use the labeled CopyButton's default `outline`; preserve explicit primary emphasis for the main artifact action, such as copying a GitOps setup file. A split format trigger MUST share the command's density and height and use the shared menu. |
| Inline selection-help group | Use `xs`: 24px high, 12/16px text, 14px icons, 6px inline padding on labeled commands, and a 6px icon-label gap. The Copy/caret split retains primary `solid` emphasis, with a subtle contrasting divider; Cancel remains neutral `secondary`. Both commands and the keyboard hint MUST share the 24px height. Keep 16px menu icons; standalone Copy all follows its owning toolbar's density instead. |
| Menu or context-menu command | Use the shared menu row and a 16px leading icon where an icon is present. Keep copied scope and format explicit in the visible label; a format trigger names the choice, not just Copy. |
| Compact joined field | The Share link's 28px input and 28px Copy inside a 32px group are a legitimate aligned composition. Preserve this compact contract rather than applying the ordinary field suffix size to its inner controls. |
| Dialog footer | The 2FA Copy command keeps primary `solid` emphasis and the `md` contract: 32px high with a 16px icon, beside neutral-outline Close. Do not shrink it to the compact labeled default or flatten the footer's action hierarchy. |
| Inline copy link | Preserve a quiet, content-sized `link` matching the surrounding text and line box, with no control padding. The workload-identity email field uses 13/20px text and a 14px icon; its Copy link must fit that line box rather than increase the field's height. Do not introduce a bordered or padded command solely because the action copies text. |
| Diagram image capture | Keep the canvas-owned toolbar contract. Image capture/download is not an ordinary text-copy utility; do not replace its role or geometry with the text-copy default. |

- Icon-only Copy commands MUST have a localized, contextual accessible name
  and matching tooltip identifying the copied object or format. The tooltip
  MUST be discoverable on hover and keyboard focus and remain in the owning
  semantic layer; Agent Copy tooltips belong to `agent`.
- Preserve complete control geometry across copied, disabled, and loading
  states, including existing coarse-pointer hit-area minimums. Do not size
  Copy differently from equivalent adjacent commands.
- Nested Copy actions MUST retain distinct hover feedback against the owning
  row's hover surface; matching geometry must not make the action blend into
  its clickable parent.
- Visual normalization MUST preserve handlers, copied payloads and formats,
  selection scope, masking, permission and policy guards, disabled/loading
  behavior, clipboard outcomes, toasts, and feedback timers. Copying MUST NOT
  introduce SQL execution, saving, export, or another side effect.
- Secret-copy controls retain their existing reveal, retry, redaction, and
  one-time-secret lifecycle. Styling changes MUST NOT create, reset, rotate,
  reveal, or revoke a credential or change those lifecycle callbacks.

## Agent Controls

Group Agent controls by purpose, not by the presence of a Bot icon. Controls
serving the same role MUST use their owning component's base sizing, padding,
icon sizing, and interaction contract. Use the same semantic color and hover
variants for equivalent intent and state; preserve the contextual variants and
hierarchy below.

Agent icons follow the visible label, not a single size for every control:
compact commands with 12px text use 14px icons; standard `md` commands with 14px
text use 16px icons. Icon-only utilities keep 16px icons in their 28px square
controls. The minimized launcher keeps its distinct 20px icon. Measurements
belong to `agentControlIconSize` in the shared StyleX module; Agent owners
apply the role, including responsive label changes. Changing icon size MUST
NOT shrink button height, padding, focus indicators, or pointer hit-area minimums.
Do not resize status or resource icons owned by embedded composite content
solely because that content appears inside a button.

| Purpose | Owner | Contract |
| --- | --- | --- |
| Workspace/project dashboard header entry | [AgentHelpButton](../../frontend/src/modules/agent/components/AgentHelpButton.tsx) in `DashboardHeader` | `sm`, neutral `outline`, 14px Bot icon beside the 12px label; use a 16px icon in the narrow icon-only state. Keep the visible control border in both states. |
| SQL Editor toolbar and fallback entry | [OpenAIButton](../../frontend/src/modules/sql-editor/components/OpenAIButton.tsx) | Shared `IconButton`, normally `sm`/28px square, neutral `secondary`, 16px Bot icon. Preserve the selected accent treatment and fallback/configuration states; do not copy the dashboard header border into this group. |
| SQL execution-plan toolbar | [QueryPlanToolbar](../../frontend/src/apps/explain-visualizer/QueryPlanToolbar.tsx) with `AgentHelpButton` | Align plan status with the view labels' text baseline, not the padded tab buttons, and keep commands in a separate trailing group outside the tablist. Analyze uses neutral `outline`/`sm` with a 14px Bot icon and an 8px gap above the bottom divider. Keep both groups visible across views and let commands wrap on narrow screens without shrinking controls. |
| Contextual page, form, expression, and diagnostic help | [AgentHelpButton](../../frontend/src/modules/agent/components/AgentHelpButton.tsx) | Normally `ghost`/`md` with a 16px icon for page/form help; compact 12px labels use 14px icons. Icon-only expression help remains `sm` square with a 16px icon. Preserve explicit outlined approval controls and the neutral bordered `AlertActions` treatment described below. |
| Window chrome, history toggles, queued-message utilities, message utilities, and SQL-block tools | [IconButton](../../frontend/src/components/ui/icon-button.tsx), or icon-only [CopyButton](../../frontend/src/components/ui/copy-button.tsx) | Use the `sm` base contract: 28px square, zero inline padding, and managed 16px icons. Preserve existing 44px coarse-pointer minimum hit areas. Use neutral `secondary` appearance; preserve copied, disabled, loading, and selected feedback. Keep expanded history toggles accented and queue Remove's destructive hover/focus feedback. Use one New chat command in the header. Do not size Copy differently from its adjacent tools. |
| Composer commands and metadata triggers | [AgentComposerAction](../../frontend/src/modules/agent/components/AgentComposerAction.tsx), `AgentContextPicker`, and `AgentTokenUsage` | Fixed 28px height in one aligned footer. Labeled controls use 14px icons; composer commands use 16px icons when their labels are hidden. Use the compact composer recipe below. |
| Landing-page suggested prompts | [LandingStarterSelector](../../frontend/src/modules/agent/components/LandingStarterSelector.tsx) | Borderless neutral `secondary`/`sm`, with a 28px minimum height, wrapping 12px labels, and neutral hover feedback. The overflow uses the matching `sm` IconButton. Keep the composer frame and the dashboard header Agent entry outlined; do not copy those borders onto suggested prompts. |
| Response and recovery commands | [AgentPrimaryAction](../../frontend/src/modules/agent/components/AgentPrimaryAction.tsx) and `AgentPrimaryActionLink` | Use the wrapping compact command contract in [Alerts And Recovery Messages](#alerts-and-recovery-messages), not the fixed-height composer contract. Retry is neutral outline with a trailing 14px `RefreshCw` icon. |
| Error disclosure in responses and continuation notices | [AgentErrorDetailsTrigger](../../frontend/src/modules/agent/components/AgentErrorDetails.tsx) | Neutral `secondary`, `sm` with a 28px minimum height, 8px inline padding, 6px internal gap, and a leading 14px chevron that rotates when expanded. Labels may wrap. Do not create a second style for the same disclosure above the composer. |
| Minimized Agent launcher | [AgentMinimizedLauncher](../../frontend/src/modules/agent/components/AgentMinimizedLauncher.tsx) | Keep the distinct circular 40px primary launcher and 20px Bot icon. Waiting-conversation preview rows retain their full-width, content-sized row contract. |

- Native form, permission, dialog, and popover decisions retain their existing
  shared control contract. Do not shrink every Agent-related control to 28px or
  make every Agent entry outlined.
- Icon-only controls MUST have an accessible name and a tooltip or native title
  naming the command. Use Agent-owned tooltip/popover wrappers inside Agent
  surfaces so they remain in the owning layer family.
- Visual changes MUST preserve command handlers, open versus toggle behavior,
  permission and AI-configuration gates, confirmations, and state feedback.
- SQL execution help MUST attach the selected execution's SQL and displayed
  plan or error, not the current editor buffer. Evidence analysis is review-only:
  no query, retry, export, or write tools. SQL proposals use the shared native
  Review dialog before Apply, disclose normal autosave, and revalidate the
  original editor and connection. Apply MUST NOT execute the query.
- Review actions for execution-evidence SQL proposals belong in the response's
  bottom action bar, not the SQL-block toolbar. Keep Copy in the SQL header.
  Multiple proposals MUST have matching SQL numbers in their headers and review
  actions, with each action bound to its own proposal. The SQL fix review action
  is text-only; other response actions retain their existing icons.
- Agent availability MUST use public `ActuatorInfo.ai_enabled`, not private
  `settings/AI` reads or permission to read settings. Availability checks MUST NOT
  fetch private AI configuration; configuration editing retains its own permissions.
- Approval-rule draft saves MUST report the verified, member-edited saved rule
  in the originating chat without resuming the Agent. The saved receipt is
  historical evidence, not a fresh check of current configuration.
- Agent responses containing code blocks, tables, or structured draft previews
  MUST use the available response width. Keep horizontal scrolling inside code
  blocks. Plain prose and member messages SHOULD remain content-sized.
- Execution evidence sharing MUST stay blocked until applicable copy policies
  are known and allow it, including during a pending refresh. Recheck before
  every AI request, including retries and recovered runs. Check captured targets
  and retained evidence history, never the active editor's replacement target.
- Queue header and per-message actions MUST align in one trailing control column.
- Adjacent actions in one command or form-decision group MUST use the same
  base control height and typography. Content-sized commands MAY grow for
  wrapped labels. Outline, primary, and destructive emphasis MUST NOT select
  different base sizes within the same group.

### Agent Window

- Use the rendered Agent width. Below 480px use one pane, from 480px to
  719px use a temporary history drawer, and from 720px allow a resizable
  sidebar. Without an explicit preference, show it from 800px. Chats and
  Archive MUST expose expanded state on desktop. Do not reserve an empty rail.
- Remember only explicit sidebar choices in the current workspace and member's
  Agent preferences. Resizing, minimizing, docking, and using temporary history
  MUST NOT change that choice. Reset MUST restore automatic behavior.
- Keep phone controls reachable as the keyboard opens. History must have a
  way back without choosing another chat. Return focus to the launcher on
  minimize and the originating control on close when it is still available.
  Avoid placing the launcher on sheet actions or sticky footers. Temporary
  offsets MUST NOT replace a dragged position. Account for the waiting notice
  when avoiding action rows, including inline Save and Revert controls marked
  with `data-slot="inline-form-actions"`.
- Keep the waiting notice visible without a timeout. Its Close button MUST
  dismiss only the notice, return focus to the launcher, and leave requests
  pending. A new request can show the notice again.
- Keep suggestions in wrapping rows below the scope. Use restrained member
  bubbles and unboxed replies. Show queued messages in order with wrapping
  text, individually named removal controls, and bounded scrolling.
- Keep the decision buttons outside the scrolling preview. Visually separate
  Cancel request from the two possible answers. An expired permission request
  must remain dismissible without enabling Allow.

### Compact Composer

- Active-chat inputs prefer a 96px resting height at 768px or more of composer
  content width; narrower inputs retain the 36px minimum. Keep placeholders
  top-aligned with input text. In the Agent window, expose the configured send shortcut as textarea help rather than extending the placeholder. Drafts may grow, but available parent height,
  sibling content, and footer chrome MUST cap growth even in wide, short windows.
  Use `agentComposerSize` for the expanded input measurements.
- `AgentComposer` MUST keep metadata and commands in a single non-wrapping row
  with 8px sibling gaps. Context selection, token usage, Send, Stop, and Queue
  have the same 28px height and aligned bottom edges. This is an explicit
  exception to the ordinary wrapping button-group recipe.
- Use `AgentComposerAction` for composer commands, including landing-page Send.
  It owns 12/16px text, 14px labeled icons, and a 6px icon/label gap. Below 512px of
  composer content width, commands are 28px square with zero inline padding and
  hidden visible labels; their icons remain 16px. At or above that width, use
  14px icons, 8px inline padding, and
  single-line labels, with each command bounded to 128px and truncated as
  needed. Keep the full accessible name and tooltip in both modes. Do not use a
  long label to create a full-width or multi-line Queue button.
- Metadata triggers use `secondary`/`sm`, 8px inline padding, a 6px internal gap,
  and managed 14px chevrons. Context-picker popup options keep 16px icons beside
  their 14px labels. The context trigger fits its content rather than expanding
  across unused footer space; its title may shrink and truncate. Token usage and
  commands do not shrink. At 512px or more of available metadata width, show
  localized `Context:` and `Token usage:` prefixes. Below that width, hide the
  prefixes while retaining the context title and compact count. Measure the
  metadata area after commands take their space, not the viewport. Preserve full
  accessible names and titles in both modes.
- Show localized compact token usage in the footer. Use the selected application
  language consistently for compact and exact counts. Keep the unabridged count
  in the accessible name, title, and usage popover. Preserve the partial-usage
  lower-bound indicator; compact rounding MUST NOT overstate that lower bound.
  Feature-detect downward-rounding support rather than assuming an option is
  honored. When it is unavailable, show the localized exact count instead.
- Send and Queue retain primary emphasis. Stop is neutral outline when paired
  with Queue and destructive solid when shown alone. Shared geometry does not
  mean flattening primary, secondary, and destructive semantics.
- Verify long context names and localized command labels at narrow and wide
  composer widths. Text MUST NOT overlap another control, wrap the footer onto
  a second row, or push commands outside the composer.

## Alerts And Recovery Messages

- Choose the [Alert](../../frontend/src/components/ui/alert.tsx) variant for
  visual severity and the role for announcement urgency. The role MUST NOT
  change the message, severity styling or action layout.
  - Static context uses `role="note"` (the default for `info` and omitted
    variants). Use this explicitly for a non-urgent warning or an error
    shown as an example, not a new failure.
  - Use `role="status"` for polite progress and result updates such as
    database sync or a busy SQL fix. Keep the live region mounted while
    replacing progress with the result. The same instructions opened directly
    from a guide are context, not a new status.
  - Reserve `role="alert"` (the warning and error default) for changes that
    need immediate attention. Don't announce the same event twice. Preserve
    named regions and suppress per-tick announcements for countdowns.
- If dismissal is supported, pass `onDismiss`. The shared localized
  `IconButton` MUST have a matching tooltip and accessible name, and MUST
  NOT submit the enclosing form or invoke a recovery action.
- Use one severity rule for the same condition across response, editor, and
  dialog surfaces. Ordinary progress is informational; blocked local drafts
  and recovery that needs verification are warnings; confirmed operation
  failures are errors. When an outcome is unknown, show the verification
  warning without also claiming that the operation failed.
- Use the shared alert and its semantic icon rather than nested alerts or
  custom colored callouts. All alert titles and messages, including captions,
  MUST inherit neutral `text-main`. Use the icon, border, and background to
  convey severity. Inherit the alert's typography and wrapping so long
  identifiers stay inside the frame.
- Retry commands in response and recovery rows use the neutral `outline`
  appearance. Use `AlertRetryButton` for standard Retry and Refresh commands
  in alert footers. Agent response commands retain `AgentPrimaryAction`.
  This does not change primary decisions in dialogs or forms.
- Known stale or incompatible draft suggestions MUST disable their apply
  action and explain that a new suggestion is needed. Temporary failures MAY
  offer an enabled Retry command with matching recovery guidance; do not label
  that command as a normal Apply action. Block only the rejected mode when a
  suggestion has another valid application mode.
- Keep recovery feedback scoped to its proposal across response remounts. A
  freshly prepared proposal must not inherit an older proposal's failure.
- Actions MUST appear below the alert message or diagnostic evidence,
  aligned with the leading edge of the copy. The exception is the single
  Retry command in [list recovery](#loading-empty-and-error-states). Use
  `AlertActions` from `components/ui/alert.tsx` for the wrapping action row.
  When there is a primary action, put it last, after secondary actions, in
  both visual and keyboard order.
- The parent owns spacing around an alert. In SQL results, put the export
  error on its own full-width row below the query tabs, with 8px above and
  below. When both batch and individual export checks fail, show one alert
  with one Retry command for both checks. In dialogs, leave 16px between
  the description, alert, and footer. In edit sheets, separate alerts from
  the next alert or form group by 16px. In consent cards, group related
  sections 16px apart and reserve 24px for the header and footer.
- Framed alerts MUST keep their own actions inside the alert. Pass an
  `AlertActions` row through the shared `Alert`'s `actions` prop for a
  footer aligned with the title and body copy or a compact list retry.
  This includes recovery commands supplied by a parent and draft actions
  that become Retry. Keep unrelated form decisions and unaffected draft
  modes outside the alert.
- Standalone notices and operation failures MUST use a framed alert, including
  in dialogs, popovers, and Agent responses. This covers stopped or interrupted
  runs, recovery blockers, and token-limit warnings. Keep the shared icon beside
  the entire content column, including expandable details and commands. Do not
  hide or replace the icon, indent the footer manually, or wrap a caption in a
  custom status panel. An action failure belongs outside the action row.
  Use `FormError` for field validation, not standalone operation failures.
  A `ConfirmationPopover` can display a safe error detail under
  `failureTitle`. If the caller renders its own alert instead, return
  `"keep-open"` to avoid a second inline failure.
  Preserve existing error notifications when changing inline alerts. Dismissing
  a notification must not also dismiss a failed confirmation.
- Let alerts grow with expanded details. Do not cap the message height or
  pin actions over the text. Keep the alert and its actions reachable
  without resizing the surrounding window.
- Reserve captions for inline feedback within a field, tool result, or
  permission preview. If the message owns a command (Retry, Refresh, Verify),
  use a framed alert even in a picker. Give the alert enough width for
  recovery labels without changing the picker's normal column layout.
  Ordinary empty states are not alerts.
- Approval-reducing warnings, such as a draft that requires no approval, MUST
  use the full warning alert with a clear title and description, not a caption.
- An embedded warning does not own the surrounding response's draft, open, or
  apply commands. Keep those commands in the response action row.
- Use `AgentPrimaryAction` or `AgentPrimaryActionLink` for response commands.
  They own the persistent accent-soft surface, wrapping labels, and trailing
  icons. Response, alert, and recovery actions use the compact `sm` command
  contract: 12/16px text, 14px icons, 8px inline padding, a 6px internal gap,
  and a 28px minimum height that grows for wrapped labels.
  Each Agent command row MUST have at most one filled or soft-background action.
  Secondary response commands use the shared neutral `outline` appearance with
  an opaque `background` resting fill, including inside alerts. Use
  `emphasis="secondary"` on `AgentPrimaryAction` or `AgentPrimaryActionLink`;
  the same compact sizing and wrapping rules apply to both priorities.
  Native form, input, permission, dialog, and popover decisions retain their
  established sizing. Compact icon toolbars, menus, and repeated table-row
  help retain their contextual size contract.
  Do not compensate for button padding with negative margins.
- Contextual help and configuration actions in that row use a neutral surface
  and subtle control border so their padded bounds read as aligned without
  competing with the alert's severity color. Opt in through
  `useAlertActionClassName` inside `AlertActions` or
  `alertActionLinkClassName()` for links. Other commands keep their existing
  appearances.
- Custom warning previews also use `text-main` for body copy.
- This layout applies to contextual help and recovery controls, not dialog,
  popover, approval, or form decision footers. Preserve those workflows' action
  ordering and alignment. Table, comment, and section-header actions keep their
  contextual placement.

## Dashboard Layouts

Apply the [dashboard layout design](../design/product-ui-redesign.md#dashboard-layouts)
inside the [navigation shell](#dashboard-navigation), not to the SQL Editor, dialogs or sheets.

- **Width.** Use the remaining pane after sidebars, panels and scrollbars. Apply
  [page insets](#spacing) once. At 768-1023px the desktop sidebar and 16px insets
  coexist. Issues, plans, deployments, split views and operational tables MUST
  NOT inherit a reading-column maximum. Home centers its content inside
  the fluid shell; see [Home and onboarding](#home-and-onboarding).
- **Alignment.** Align filters, rows and pagination. Use a single 16px gap before
  the pager. Keep table scrolling local and center loading and empty states
  in the visible scroll area. Align plan metadata and phases with the sticky title,
  keeping phase markers inside that boundary.
- **Forms.** Center the Add instance form and actions in the same `max-w-5xl`
  wrapper width (1024px including insets), accounting for the form scrollbar.
  At 1440px, verify three engine columns with single-line English labels. At
  390px, verify one column and a shared 16px inset for fields and actions.
  Do not add parent gaps between already padded settings sections.
- **Scrolling.** Preserve the dashboard main scroller, scroll restoration and
  independent form or split-pane scrolling. Measure wrapped sticky headers and
  footers rather than subtracting a fixed height from the viewport.
- **Saving.** Follow the [settings form](#page-forms) validation and recovery
  rules. On short screens let long feedback scroll while the last field, its
  error and actions remain reachable.

**Acceptance checks.** Verify 320px, 390px, both sides of 768px and 1024px, 1440px,
wide desktops, short screens, 200% zoom and long translations. Check both sidebar
states and Back navigation with filters and scroll on both Issues routes. Exercise
table states after horizontal scrolling and keyboard access during edits, invalid
input, navigation cancellation, saving, failure and success. Use matching data for
before/after comparisons. Show the affected region; verify unchanged layouts with
tests instead of presenting them as redesigns.

### Authentication Pages

Authentication routes (`SigninPage`, `SignupPage`, `PasswordForgotPage`,
`PasswordResetPage`, `MultiFactorPage`, and `OAuthCallbackPage`) render a
centered framed white card (`AuthCard`: `bg-background`, `border-block-border`,
`rounded-sm`) on the soft tinted `bg-control-bg` canvas rather than a stark
white page, with the logo inside the card so custom logos with opaque white
backgrounds blend cleanly. Keep the language switcher as a single dropdown menu
in normal flow below the card (`AuthFooter`). When a workspace sets a custom
logo, omit the Bytebase `"New to Bytebase?"` prompt and Bytebase copyright line
regardless of plan. `WorkspaceSetupPage` keeps its two-column wizard layout.

Keep the original in-app destination through sign-in, recovery, and required
setup. A wrong code allows another attempt; an expired sign-in challenge
offers a fresh sign-in without carrying the challenge token. If a password
reset succeeded but sign-in failed, confirm the reset and offer sign-in
instead of asking for the code again. Give each verification digit an
accessible label and fit the entire code on one row at phone widths.

## Choosing A Workflow Surface

| Need | Surface |
| --- | --- |
| Resource creation or editing with multiple fields while retaining list context | `Sheet` |
| Multi-section settings or editing with a durable route | Full page form |
| Routine delete, revoke, or archive requiring an explicit second click | Anchored confirmation `Popover`, subject to the requirements below |
| Organization, discard, recovery, or other short choice requiring review | Inline UI or ordinary `Dialog`; use `Sheet` when the workflow needs it |
| Exceptional serious consequence requiring the user to stop and assess it now | `AlertDialog` with the specific consequence |
| Additive command, restore, or reversible unsaved-row removal without a consequential choice | Direct action with pending/result feedback; no confirmation |
| Long or route-worthy multi-step workflow | Full page wizard |
| Short multi-step workflow that benefits from parent context | Wide sheet wizard |

Do not choose a dialog merely because the implementation is smaller. Choose the
surface from task complexity, user context, and expected navigation.

### Dialog Defaults

- **Dialog sizing contract** — `DialogContent` and `AlertDialogContent` are padded (`p-6`) by default; don't add inner padding wrappers, and override with `p-*` on the content element when needed. `DialogContent` defaults to a wide content size (`max-w-[max(48rem,55vw)]`); pass `max-w-*` (and `w-*` if needed) for smaller dialogs. Keep component defaults free of responsive variants like `2xl:max-w-*` — tailwind-merge can't replace them with a caller's unprefixed utility, so they silently win on wide screens.

- Keep the shared viewport width and set a maximum width on ordinary dialogs,
  including Agent dialogs. Wide inspectors can reserve more space at desktop
  sizes. Let long values wrap or scroll inside the inspector, not the page.
- Reserve space for row actions. Reveal them on keyboard focus as well as
  hover, and keep them visible on touch screens. Use a named button for each
  action. A positioning anchor is not a focus destination.
- Escape dismisses the innermost picker or menu first. Return focus to its
  visible trigger or, if the row disappeared, a surviving row or the list.
  An editable picker keeps focus in its input while typing and on Escape.
  Tab and outside clicks should reach their intended destinations.

## Form Workflows

### Shared Form Anatomy

Forms MUST use the shared form primitives when they support the required
behavior:

```tsx
<FormSection title={sectionTitle}>
  <FormFieldGroup>
    <FormField
      title={<label htmlFor={nameId}>{nameLabel}</label>}
      description={<span id={hintId}>{nameHint}</span>}
    >
      <Input
        id={nameId}
        aria-invalid={!!nameError}
        aria-describedby={nameError ? `${hintId} ${errorId}` : hintId}
      />
      {nameError && <FormError id={errorId}>{nameError}</FormError>}
    </FormField>
  </FormFieldGroup>
</FormSection>
```

- A field has 6px between its label/title region and control.
- A field title and its concise description have no added gap; the description
  follows the title directly. With a description, the 6px field gap is between
  the description and the control. Without one, it is between the title and
  the control.
- Controls belonging to one field have 8px between them.
- A field group has 24px between fields.
- A section has 24px vertical padding and 16px internal rhythm.
- A section title and its description have 8px between them. When a section
  header and content stack, they have 16px between them. The default section
  layout puts them side by side on large screens, so that vertical separation
  applies only while stacked; `single-column` always uses it.
- `FormSection`, `FormFieldGroup`, and `FormField` own these measurements.
  Consumers MUST NOT add `gap-*`, `space-*`, or margin spacers to change their
  title/description/control rhythm. Use `FormField spacing="section"` for a
  field whose substantial control region needs 16px separation, and
  `FormFieldGroup density="compact"` for the documented 16px dense-form
  rhythm.
- On large screens, a section header uses 25% of the section width and content
  uses the remainder. On smaller screens, they stack with 16px separation.
- A page that reads as one column uses `FormSection layout="single-column"`: the
  same section title, the header above the content at every width, and the
  content's children 16px apart. `layout="stacked"` is the dense variant for
  sections inside a dense form. `FormSection description` renders a short
  introduction under the title in the header.
- `FormLabel` MUST reference its control with `htmlFor`.
- Validation MUST be adjacent to the affected field. Do not rely only on a
  toast or a disabled button to explain invalid input.
- Required fields, disabled state, pending state, and server errors MUST remain
  understandable without color alone.

### Select And Combobox

- Use `Select` for a list users can scan, such as export formats. Use
  `Combobox` when users need to search by name or context, including remote
  or paginated resources. Search filters options; it does not create a value.
- Both controls support `multiple`. Choose it when more than one value is
  allowed, independently of whether users need search.
- **Single selection:** Show one value on one line and a trailing checkmark
  on the selected option. Picking a value replaces the previous choice and
  closes the list. Keep the chevron and any clear action visible when text
  truncates.
- **Multiple selection:** Show a leading checkbox indicator on each option.
  Use `bg-choice-bg` for selected rows. Moving the highlight must not change
  which rows show a check.
  The row is one selection target, not a button containing another control.
  Toggling an option keeps the list open. Wrap chips onto new lines without
  shrinking their remove targets. Removing a chip MUST NOT open the list or
  clear other values. Keep any clear-all action distinct from chip removal.
- **Identity:** Track selections by stable value, not label or list position.
  Show enough context to distinguish resources in options, selected values,
  chips and accessible removal names. For databases, use `instance / database`.
  If display names collide, use a unique resource identifier. Keep the
  distinguishing text visible when a long name truncates.
- **Search and paging:** Keep selected values and their labels when the
  result set changes. Show the resource identifier while a name is unresolved.
  Distinguish loading, an empty source, no matches and a failed request.
  Allow retry without losing existing selections.
- **Keyboard and labels:** Give the field a persistent accessible name.
  In the open list, arrow keys move focus without changing the selection.
  Enter selects or toggles. Escape closes the list and returns focus to the
  trigger without undoing committed choices. Keep focus distinct from
  selection. Name each remove action with its target and keep focus in the
  field after removal. Disabled or read-only fields MUST NOT offer removal
  or clearing.

See the [single and multiple selection mockups](../design/product-ui-redesign.md#select-and-combobox).

### Choice Controls

- For a list of options, choose by the decision, not the option count.
  If users need to compare alternatives, show radio buttons for one choice
  or checkboxes for several. Otherwise, choose [Select or Combobox](#select-and-combobox)
  based on how users find a value.
- Use the shared `Switch` for one stateful binary setting, regardless of
  whether the surrounding form saves it immediately or later. Its label names
  the enabled behavior or state, such as "Use SSH tunnel", "Production
  environment", or "Sync all databases". The off state MUST have a clear,
  meaningful result. See [Switch Patterns](#switch-patterns) for placement.
- Use `Checkbox` for selection or acknowledgement: selecting one or more
  items, including an optional item in a submission, accepting terms, or
  confirming a destructive action. Start required acknowledgments unchecked
  and state what the user accepts. Use a switch for a standalone setting and
  text or a named status icon for a read-only fact, not a disabled checkbox.
- **Independent choices:** When users compare options that can be combined,
  such as password requirements, show one checkbox per option. Reserve
  `RadioGroup` for mutually exclusive alternatives.
- **Checkbox groups:** Space toggles the focused checkbox. For a parent or
  select-all checkbox, count only selectable items in its stated scope.
  Show unchecked for none, `indeterminate` (minus, `aria-checked="mixed"`)
  for some and checked for all. Disable the parent if none are eligible.
  Activating an unchecked or mixed parent selects all eligible items;
  activating a checked parent clears them. Leave disabled items and items
  outside the scope unchanged. Expanding a tree node MUST NOT change selection.
- **Radio groups:** Keep the radio visible in every `RadioGroup` layout.
  Use inline options for short labels. Stack options when they have
  descriptions or no longer fit together. Use choice cards to compare
  consequential outcomes side by side, such as access policies. Stack cards
  as space narrows. Keep option order and selection stable across layouts.
- **Choice cards:** Use a `rounded-sm` frame with 12px padding, 8px between
  cards and no shadow. Reinforce selection with
  `bg-choice-bg` and a `border-choice` border of unchanged width. Keyboard focus
  MUST remain distinct from selection. Make the entire card one label, with
  no nested actions. Put dependent controls outside the label.
- **Labels:** Put the checkbox or radio 8px before the text,
  aligned with the first line. Wrap text under the label, not the indicator.
  Give each group a visible, associated title. Use the option title as its
  accessible name and associate descriptions and disabled reasons separately.
  Clicking the label activates its control once. See the
  [checkbox and radio mockups](../design/product-ui-redesign.md#checkbox-and-radiogroup).
- **Radio keyboard behavior:** Tab enters the group at the selected option
  if enabled, otherwise at the first enabled option.
  Arrow keys move and select among enabled peers; Space selects the focused
  option. Selecting it again MUST NOT clear it.
- Do not replace a consequential first-step choice with a dropdown solely
  because it has a small number of options. For example, identity-provider
  types need visible descriptions and feature availability so users can choose
  the integration model before they enter a configuration flow.
- Do not use `SegmentedControl` for ordinary form values. Reserve it for
  compact view or mode controls outside forms. Keep the selected state
  distinct from keyboard focus for both solid and soft appearances.
  Changing selection must not resize the group.

### Switch Patterns

Use [`Switch`](../../frontend/src/components/ui/switch.tsx) with `label`
for an inline control. Use
[`SwitchField`](../../frontend/src/components/ui/switch-field.tsx) for a
setting with a title and optional help or badge. Group independent fields
in `SwitchList` for the trailing layout. When off, use a `control-border` track
and outline both track and thumb with `control-outline`. When on, use a solid
`choice` track with a `choice-text` thumb. Preserve thumb position when disabled.

- **Control pattern (default):** For a standalone setting in a form, dialog,
  sheet, or toolbar, put the switch first, 8px before its label. Align any
  description under the label. In a dense horizontal form with a separate
  label column, keep the switch at the start of the control column and do
  not repeat the field title.
- **Layout pattern (settings list):** For a list of independent settings,
  place each title and description together at the start of the row. Align
  switches in one trailing column, with at least 16px between text and
  control. The list owns the 16px vertical padding per side and the 1px
  `block-border` divider between rows. Do not position each switch immediately
  after a variable-length title.
- Keep the pattern at all widths. When the switch and label share a row,
  align the switch with the first line of the label. Let text wrap without
  shrinking the switch or reducing thumb travel.
- Use one visible label as the accessible name. For a separate title, use
  `aria-labelledby`; associate help text with `aria-describedby`. Keep the
  label stable in both states. Do not add "On" or "Off" beside the switch.
  If the outcome needs explanation, the description MAY change with the state.

See the [control and layout mockup](../design/product-ui-redesign.md#switch-patterns).

### Input And Textarea

Use [`Input`](../../frontend/src/components/ui/input.tsx) for a single line
and [`Textarea`](../../frontend/src/components/ui/textarea.tsx) for multiline
text. Follow [Shared Form Anatomy](#shared-form-anatomy) for layout.

- **Label:** Use a visible `FormLabel` or a label in `FormField title` with
  `htmlFor` matching the control's unique `id`. A plain title is not a label.
  If the title names a group, name each control separately. Use
  `aria-labelledby` to reference existing visible text when a native label
  isn't possible. Mark required editable fields visibly and with `required`.
  Omit the marker for read-only and disabled values. Use placeholders for
  examples, never for the only label or instruction.
- **Help and errors:** Keep essential hints below the label. Show a blocking
  error in `FormError` below the affected control, explain how to correct it,
  and set `aria-invalid`. Reference the hint and any current error with
  `aria-describedby`. Remove stale references when an error clears. Preserve
  the draft and let messages wrap without clipping the focus indicator.
- **Limits:** When a limit affects what people write, show the current count
  and limit below the field, aligned to the end. Count in the same units as
  validation. Keep the limit accessible without announcing every keystroke.
  Let the count move below a long error rather than squeezing the message.
- **State:** Use `readOnly` for values people can inspect and copy. Use
  `control-bg` with full-contrast text and retain keyboard focus and selection.
  Reserve `disabled` and the shared muted treatment for unavailable controls.
  Keep any explanation outside the disabled control.

Choose the initial height by the writing task. `size` controls typography
and padding; it does not determine how many lines fit.

| Multiline use | Initial rows | Behavior |
| --- | ---: | --- |
| Short reason or note | 2–3 | Grow with wrapped or pasted text up to 6 rows, then scroll vertically. Shrink back to the initial rows as text is removed. |
| Description or comment | 4–5 | Allow vertical resizing. Keep long content scrollable. |
| Plain SQL or configuration | 8 or more | Use monospace and vertical resizing. Use the dedicated editor when editing tools are needed. |

The shared control owns these measurements. Do not override its minimum
height per page or disable resizing without another way to reach the full
text. Recalculate growth when the available width changes. Keep specialized
editors and the [Agent composer](#compact-composer) on their own sizing rules.

See the [field mockups](../design/product-ui-redesign.md#input-and-textarea).

### Add Instance

- Follow the [Add instance design](../design/product-ui-redesign.md#f7-add-instance)
  for manual creation in both scopes. Start with the selected engine and expand
  the full grid on request. Use at most three columns and one at 390px.
  Keep PostgreSQL **Hosted on** choices visible beside the collapsed engine
  selector when space permits, otherwise below it.
- Treat **Hosted on** as a compact radio group, not another engine grid.
  Match the `md` Engine trigger: 32px for one line, 12px horizontal padding,
  13/20px text and 16px vendor icons. Keep the radio, border and selected
  fill. Allow longer labels to wrap. Preserve 44px touch targets without
  enlarging the visible border; leave at least 12px between stacked options
  so their targets do not overlap.
- Frame the Add instance creation form inside a bordered card (`rounded-sm
  border-block-border`) with an attached footer bar (`Cancel`, `Test
  connection`, `Add instance`) within a `max-w-5xl` container. Use
  top-aligned vertical labels (`layout="vertical"`) and two-column field
  pairs (`Engine` + `Hosted on`, `Name` + `Environment`, `Authentication` +
  `TLS`, `Host` + `Port`, `Username` + `Password`) at `>= 560px`, stacking to
  one column on narrow screens. Complex auth, TLS certificate, IAM, and
  secret-manager fieldsets take full width.
- Show **Before you connect** in a sticky right-hand panel beside the card at
  `>= 960px` container width when an engine example exists, with a bottom
  `Copy` bar and guide link. Below `960px`, offer it via an inline **Setup
  guide** disclosure at the Connection heading.
- Summarize **More options** with live key-value pairs (`All`, `Default`,
  `Off`/`On`, `None`, or counts/values) and an outlined **Show** / **Hide**
  toggle. Omit parameter values and credentials. Preserve collapsed drafts
  and open the options before focusing an invalid field.
- Show the Test Connection failure once before **More options** using an
  error alert with recovery actions and `Show full error` below the actions.
  For a direct host lookup failure, also render inline `Host not found`
  validation text (`#host-lookup-error`) directly beneath the `Host` input.
  Offer SSH setup when supported and targeted review actions for auth, TLS,
  or non-DNS network errors. Preserve confirmation before creating an
  instance after a failed connection check.

### Dense Horizontal Forms

Multi-option connection forms MAY use horizontal fields through shared form
primitives. Keep section headings above their fields rather than adding a
third column for section titles.

- Use a consistent label column and a flexible control column. Keep ordinary
  controls at `md`; recover space through layout and progressive disclosure.
- Stack labels based on available form width, independently of the navigation
  sidebar breakpoint. Compound controls MAY wrap within the control column
  before the field itself stacks.
- Decide responsive breakpoints once at the form root. A dependent
  configuration group inside a field's control area MUST inherit the parent
  field's resolved layout instead of measuring its own container or
  introducing another label column. Render it as a vertical group within its
  fieldset boundary, with compact label typography.
- Keep concise operational descriptions directly below the field title.
  Longer secondary guidance that would make a dense form harder to
  scan MAY use a focusable info tooltip beside the field title; validation and
  essential status remain visible beside the control. Associate labels and
  choice controls with accessible names in both layouts.
- Put choices that determine subsequent fields first. Use one `Select` dropdown
  combining authentication methods and password sources. Do not add a separate
  password-source selector. Use a `Switch` for binary choices such as syncing
  all databases; reveal the selected-database controls only when it is off.
- Reveal the selected authentication method's fields below the selector.
  External sources reveal their configuration there. Preserve separate drafts
  while switching sources, and submit only the active source. Reveal dependent
  TLS, SSH, IAM, and external-source configuration below its controlling
  choice, using nested flow and at most one fieldset boundary rather than a
  framed surface inside another frame.
- Keep security modes visible; reveal their dependent fields when selected.
  Switches, select triggers, and radio groups align to the start of their
  control column. Keep ordinary connection rows on the 16px rhythm using
  `FormFieldGroup density="compact"`, including across engine-specific field
  groups. Empty conditional groups MUST NOT reserve space. Larger gaps need a
  meaningful section boundary. Use explicit choices for modes such as syncing
  all or selected databases.
- Empty optional collections MAY start as an add action. Existing entries and
  validation errors MUST remain discoverable.
- For a setting that lists what it allows, count the choices. When the person
  first chooses between everything and a list, as with "Allow all projects",
  there are two: put a `Switch` for the first above the list, and show the list
  only while it applies. When there is no such "everything" choice and an empty
  list means none, there is one: show the list with its add action, and no switch.
- A connection-creation footer MAY place Test Connection beside Create, with
  Cancel on the left. Show one result in the scrollable form above the
  actions. Keep the diagnosis short, with redacted technical details on
  demand. Keep the actions reachable without dismissing the result.
- Keep Create and Test Connection enabled when they can guide the user to
  correctable errors. Reveal those errors and focus the first invalid field
  without sending a request. Test Connection checks only connection fields;
  Create also checks the name, ID, and labels. Disable actions for genuine
  blockers such as missing permission or an in-flight request.
- Preserve inactive drafts locally and send only the active credentials.
  Changing connection inputs clears the result and invalidates any pending
  check. Test Connection never creates an instance. A failed Create check
  requires explicit confirmation for that same draft; Cancel preserves the form.

### Page Forms

Use a page form when settings have multiple sections, need a stable URL, or are
part of a broader detail page.

```tsx
<ProjectPageLayout>
  <ProjectPageContent>
    <FormSection ... />
    <FormSection ... />
  </ProjectPageContent>
  {isDirty && (
    <StickyActionFooter left={...} right={...} />
  )}
</ProjectPageLayout>
```

- MUST compose the applicable workspace or project page layout with
  `FormSection` and `FormFieldGroup`.
- MUST use `StickyActionFooter` when a multi-section form is dirty and actions
  can scroll outside the viewport.
- The footer appears when the form becomes dirty; it MUST NOT occupy permanent
  space on an unchanged settings page.
- Revert or cancel belongs on the left. The single primary save/update action
  belongs on the right.
- On a dirty settings page, keep Update enabled for correctable field errors.
  When activated by pointer or keyboard, validate all editable sections before
  sending any request. Reveal every error inline and scroll to and focus the
  first invalid control in page order, keeping its message clear of the sticky
  footer. Repeat on each attempt. Do not move focus on blur or while typing,
  duplicate field errors in the footer, or add a validation toast.
- Hide or disable Update while unchanged, saving, or waiting for required
  data. Respect permissions and explain external prerequisites near the
  blocked action. Do not mark an actionable control as disabled with ARIA.
- Distinguish an unconfigured integration from a failed read. Offer setup
  only after confirming there is no configuration. For a transient failure,
  offer Retry in place of the configuration controls. Keep sign-in and
  access-denied handling active when reporting the error inline.
- For a connection test, show the failure once near the test action. Clear
  the result when the tested values change or the user tries again.
- Compare the normalized draft to the last confirmed values. Treat whitespace-only
  required names as empty. Show corrections on blur or submit, clear them as soon
  as valid, and associate the message with its input. Keep IDs and copy actions
  in place. Only offer editing when the user can submit the change.
- While saving, keep the footer visible, prevent duplicate submissions and
  disable Cancel. Lock the submitted controls or preserve newer edits.
- Show a field rejection beside its field. For a failed save, keep the draft
  and show one [recovery alert](#alerts-and-recovery-messages) above the actions.
  Do not repeat the message in a toast or add a second Retry button.
- For a partial save, name the saved and pending changes. Update submits only
  pending changes; Cancel restores confirmed values, including successful writes.
- If a response is lost, read the affected settings again and compare the
  submitted fields. If verification is inconclusive, keep the draft and explain
  what still needs checking. Never automatically retry a write.
- Navigation with unsaved changes MUST warn the user when losing the changes
  would be costly or surprising.
- SHOULD NOT use a sticky footer for read-only, auto-save, or trivial
  single-field pages.

### Sheet Forms

The required structure is:

```tsx
<SheetContent width="standard">
  <SheetHeader>
    <SheetTitle>{...}</SheetTitle>
    <SheetDescription>{...}</SheetDescription>
  </SheetHeader>
  <SheetBody>
    <FormFieldGroup>{...}</FormFieldGroup>
  </SheetBody>
  <SheetFooter>
    <Button appearance="secondary">{...}</Button>
    <Button>{...}</Button>
  </SheetFooter>
</SheetContent>
```

- Cap sheet widths at the viewport. `SheetHeader` and `SheetFooter` remain
  visible. Only `SheetBody` scrolls.
- Header, body, and footer use 24px horizontal padding and 16px vertical
  padding. Footer buttons use an 8px gap.
- Every sheet has an accessible `SheetTitle`. Use a visually hidden title only
  when another visible heading already communicates it.
- Create is enabled when required fields are valid. Update additionally
  requires dirty state.
- An always-mounted edit sheet MUST use the stable-entity ref, keyed inner form,
  and full-entity loading pattern below.
- Nested selects, menus, and popovers MUST use their portal option or another
  shared overlay primitive; do not raise them with an ad hoc z-index.

#### Edit Sheet Lifecycle

- **Edit sheets must populate from props reliably** — when a Sheet is always-mounted via `<Sheet open={open}>` (the standard pattern), `useState` initializers only run on first mount, which means switching the entity being edited (e.g. clicking Edit on a different row) won't repopulate fields. Use the **outer wrapper + inner form + stable-entity ref + key** pattern. The ref freezes the last-open entity so the inner form stays visually stable through the Sheet's close animation (which is ~200ms), while the `key` forces a fresh mount when a new entity is opened. Example from `CreateUserSheet`:
  ```tsx
  function CreateUserSheet(props: Props) {
    const { open, user, onClose } = props;
    // Freeze the entity while open=false so the inner form stays visually
    // stable during the Sheet's close animation. Base UI's Dialog.Portal
    // unmounts after the animation, at which point the form unmounts with it.
    const openEntityRef = useRef(user);
    if (open) {
      openEntityRef.current = user;
    }
    const stableUser = openEntityRef.current;
    return (
      <Sheet open={open} onOpenChange={(next) => !next && onClose()}>
        <SheetContent width="standard">
          <UserForm
            key={stableUser?.name ?? "new"}
            user={stableUser}
            onClose={props.onClose}
            onCreated={props.onCreated}
            onUpdated={props.onUpdated}
          />
        </SheetContent>
      </Sheet>
    );
  }
  function UserForm({ user, ... }: InnerProps) {
    // useState initializers read directly from `user` — always fresh
    // because the inner component mounts fresh on every open.
    const [title, setTitle] = useState(user?.title ?? "");
    // ...
  }
  ```
  Do **not** guard the inner form with `{open && ...}` — that would unmount it at the start of the close animation, leaving a blank sheet sliding off-screen for ~200ms. Base UI's Dialog.Portal already handles the mount/unmount lifecycle around the animation.
- **Edit sheets must disable Update until dirty** — capture initial values at mount (inside the inner form component, so they reflect the just-mounted entity prop) and compute `isDirty` via `useMemo` comparing current state to captured initials. Gate the Update button on `isFormValid && isDirty`. Create mode is always "dirty" so Create is enabled as soon as required fields are valid.
- **Fetch the full entity before opening an edit sheet** — list APIs often return partial objects. Synchronous cache lookups like `store.getX(id)` can return a stub with only name/email/title fields, leaving nested fields (e.g. `workloadIdentityConfig.subjectPattern`) undefined. Use the async `getOrFetchX` form in row-click handlers so the Sheet receives a fully-hydrated entity — otherwise parsed/derived fields will be empty on first edit.


#### Sheet Widths

New ordinary product flows MUST use a standard tier:

| Tier | Width | Use |
| --- | ---: | --- |
| `narrow` | 384px | Picker, short two-to-three-field form, compact read-only details |
| `standard` | 704px | Default create/edit flow with three-to-six fields |
| `wide` | 832px | Nested table, expression builder, tabs, or short wizard |

Specialized tiers exist for established workflows. New use requires a concrete
reason in the change; do not select one only to avoid responsive design.

| Tier | Width | Specialized use |
| --- | ---: | --- |
| `panel` | 500px | Compact utility or diagnostic panel |
| `medium` | 640px | Established dense form between narrow and standard |
| `large` | 1024px | Dual-region configuration or schema-oriented workflow |
| `xlarge` | 1120px | Dense rule or table editor |
| `huge` | 95vw | Maximized editor surface that retains a scrim anchor |
| `workspace` | Responsive, capped at 960px | Workspace-like editor with phone and tablet behavior |

Consumers MUST use the `width` variant. Do not apply `w-*`, `min-w-*`, or
`max-w-*` to `SheetContent`. Add or change a tier only when the shared contract
needs a new reusable size.

### Dialogs And Destructive Actions

- Use `Dialog` for short blocking work, not multi-section resource forms.
- Reserve `AlertDialog` for big, urgent blockers. State the specific serious
  consequence that warrants interrupting the user, such as deleting a workspace,
  purging operational history, or resetting migration tracking that may allow
  previously applied SQL to execute again.
- Persistence, irreversibility, selected count, credential involvement, or
  content size alone MUST NOT select `AlertDialog`. Ordinary review can use a
  `Dialog` or `Sheet` without alert semantics. Do not replace every alert with
  another modal when contextual confirmation or no prompt is sufficient.
- Additive commands such as duplicating a saved query, restoring an item, and
  removing a reversible draft selection MUST NOT ask for confirmation unless
  an additional consequential choice is required.
- Prevent known unsafe transitions, such as removing the last usable sign-in
  path. An alert MUST NOT grant permission to bypass a prerequisite or an
  authorization check. Do not stack another confirmation over an existing
  workflow that already reviews and acknowledges the same action.
- Dialog content has 24px padding by default. Do not add an inner padding shell.
  Leave 16px viewport gutters, allow vertical scrolling and wrap footer actions.
- The primary action is last in reading order. A destructive action uses the
  destructive variant and names the operation precisely.
- Dialog and alert-dialog content MUST have an accessible title and a concise
  description when consequences are not obvious.
- Keep confirmations focused on the decision: summarize impact, use short bullets
  for distinct consequences, and show only applicable exceptions. Do not repeat
  resource inventories or internal IDs that do not help the user decide.

### Contextual Confirmation Popovers

- Routine delete, revoke, and archive actions SHOULD use a non-modal shared
  `Popover`, including saved resources and explicit multi-item selections.
  Global masking's Delete rule flow is the contextual reference. Whether an
  action is reversible does not decide its surface.
- The popover MUST name the action and its consequence, offer Cancel and an
  explicitly named confirmation action, and use the destructive variant when
  appropriate. It MUST have an accessible title; add a concise description when
  the consequence is not obvious from the action.
- For membership changes, show the workspace or project and identify the
  affected accounts by email or group ID. A bulk review MUST list the same
  targets as its request, even if selection changes. For bulk revocation, show
  the first three accounts and the number remaining. Let users expand the full
  list and collapse it without changing the selection. Distinguish removing a
  single role from removing all direct roles. Preserve the All users warning.
- Before resetting a service key, show the account, scope and effect on the
  existing key. Opening or canceling the review MUST NOT generate a key.
  Keep the one-time copy action separate from the reset request.
- Anchor to a persistent row control. When opened from a dropdown, close the
  menu, transfer focus to the popover without returning it to the menu trigger,
  and return focus to the persistent control when the popover closes. Use the
  shared semantic overlay family so table clipping does not hide the popover.
- Do not dim or block the page. Escape and clicking outside MUST cancel before
  submission; dismissing a pending confirmation MUST NOT imply cancellation of
  an operation already submitted.
- Prevent duplicate submissions, show the pending state, and keep failures in
  the popover with a retry path rather than silently closing it.
- Pending guards MUST also cover an enclosing Sheet or Dialog.
- Await actual mutation success before closing or removing the target. Snapshot
  target IDs and scope, revalidate eligibility before submission, and reconcile
  partial results instead of retrying successful writes. An unknown write
  outcome requires verification; a failed refresh after a successful write
  requires read recovery, not another mutation.
- Use the shared `ConfirmationPopover` for matching two-action confirmations.
  A complex merge, discard, or recovery decision keeps its domain-owned review
  UI. Preserve credential proof, dependency checks, and Agent request binding.
- Changing a confirmation surface MUST preserve the existing trigger's button
  dimensions, padding, and icon size unless a separate visual change is approved.
  This includes legacy content-sized affordances promoted to semantic buttons:
  retain their original footprint instead of enlarging them to a shared size tier.

### Wizards

- Use the shared step indicator and stable footer actions.
- Back is secondary; next/finish is primary. Do not move them between steps.
- Preserve completed input when moving backward.
- Validate the current step before advancing and place errors with fields.
- A wizard with deep linking, long-running work, or substantial review content
  SHOULD be a page. A short contextual flow MAY use a wide sheet.

## Table And List Workflows

### Anatomy

A resource table is composed in this order:

1. Page or section header.
2. Toolbar containing search, filters, view controls, and the create action.
3. Status region for errors or non-blocking notices when needed.
4. Table or list content.
5. Optional pagination footer.
6. Selection action bar when rows are selected.

- Toolbars MUST use shared controls at `sm` or `md` size and an 8px action gap.
- Group search and filters together. Keep the create action at the trailing
  edge of the toolbar, even when it wraps onto a second line.
- Operational tables SHOULD use the available page width. Do not center them in
  a marketing-style narrow column.
- A border and `rounded-sm` container MAY frame a genuinely contained table.
  Do not wrap the table in nested cards or make the surrounding page section a
  floating card.

### Table Measurements

- Header rows are 40px high with a `bg-control-bg` fill and 12px medium labels.
- Separate body rows with horizontal dividers. Use plain rows by default so
  hover and selection stand out. When a table opts into alternating fills,
  apply them only to resting rows, with the same hover and selection feedback
  on odd and even rows.
- Default cells use 16px horizontal and 12px vertical padding.
- Instance and database body cells use `TableCellContent` for a vertically
  centered, 24px minimum content area: 48px with cell padding, plus row borders.
  Expanded or multi-line content can increase the row height.
- Interactive menu/list rows have a 32px compact or 36px default minimum
  height, 14/20px primary text, and an 8px internal gap.
- Numeric values align right. Selection and icon-only columns remain narrow.
- Names and primary identifiers align left and receive remaining width.
- Long single-line identifiers use truncation with a tooltip or another way to
  inspect the complete value.
- Multi-line content wraps intentionally. It must not change column geometry
  unpredictably when a stable row height is required.

### Loading, Empty, And Error States

- Initial loading uses a stable table skeleton or loading region; it MUST NOT
  briefly display the empty state.
- Loading more preserves existing rows and disables only the continuation
  action.
- An empty unfiltered resource list explains the absence and presents the
  appropriate create action when the user has permission.
- An empty filtered result preserves the filters and offers a clear-filter
  action; it does not present resource creation as the primary remedy.
  Keep the database query in the list URL so Back restores it. Clearing a
  filter restores the original workspace or project scope. Show connection
  and setup hints only for an unfiltered list with a successful read.
- Keep the toolbar, filters and active query visible. For a failed initial
  load or changed query, replace the results and pager with one compact
  alert directly below the toolbar. Use [ListResults](../../frontend/src/components/ListFeedback.tsx)
  around the results and pager so the alert stays aligned with the toolbar
  as columns scroll. Place Retry beside the message when it fits, wrapping
  below the copy on narrow screens.
- If refreshing the same query fails, keep its last valid rows and selection.
  Use the same alert above the results to explain that previous results are
  shown. Retry repeats only the read, including after a successful write.
- If access is denied, clear unavailable rows, selection and pagination.
  Show the access message in the same position without Retry.
- If Load more fails, show one notification naming the resource. Preserve
  rows, selection, scroll position and the page token. Re-enable Load more
  so the next attempt requests the same page. Ignore superseded requests.
- Empty, error, and permission states use shared status components rather than
  ad hoc centered cards.

### Without Pagination

- Render the toolbar and table without a footer.
- Do not render disabled pagination controls or a rows-per-page selector that
  cannot change the result.
- Client-side sorting and filtering are acceptable only when the full bounded
  result set is already loaded and the user is not given a false impression of
  server-wide search.

### With Pagination Or Load More

- Use `usePagedData` and `PagedTableFooter` for the standard load-more contract.
- Search, filters, sort, and page size MUST be inputs to the backend request.
- Changing any of them resets rows, continuation state, and cached query
  identity before loading the first page.
- Loading more MUST reuse the same query inputs. It appends results and does not
  clear already visible rows on failure.
- Place `PagedTableFooter` in the page layout footer or the table's unframed
  footer region. Do not duplicate its rows-per-page or load-more controls.
- A table with no remaining page MAY retain the rows-per-page control but does
  not show a disabled load-more button.

### Selection And Row Actions

- Sortable headers use a native button inside the column header. Tab reaches
  the button; Enter, Space, and click change the same query. Set `aria-sort`
  on the active header only. Keep resize handles outside the button.
- Use the shared `Checkbox` for row and select-all controls. Name each row
  checkbox with its target. Keep checkbox clicks separate from row navigation.
  The header and bulk action bar MUST reflect the same [mixed selection
  state](#choice-controls) when they control the same set of rows.
- Table rows marked `data-state="selected"` use `bg-choice-bg`, a 3px leading
  `choice` line and `bg-choice-hover` on hover. Keep the checkbox visible.
- Select-all semantics MUST be explicit: visible page, loaded rows, or entire
  filtered result. Do not imply selection beyond what the API can act on.
- For load-more lists, name both select-all controls with the number of
  eligible loaded rows. Loading the next page never selects its rows.
- Keep the dashboard selection bar visible below the scrolling results.
  Use an 8px frame and standard buttons. Keep the selected total and scope
  on one line when space permits. On narrow screens, allow wrapping and
  move secondary actions into More.
  Reserve its actual height so the last row and pagination controls remain
  reachable, including when labels wrap. Release the space when selection clears.
  On the Issues lists (My Issues and project Issues), ticking a row replaces
  the list header filter controls with the selection count, scope, Close and
  Reopen actions, and the shared blocked-reason warning row while keeping the
  search bar visible above the list.
- When one prerequisite blocks every bulk action, put one full-width warning
  row below the controls, separated by a top border and a subtle warning tint.
  Align the warning icon with the checkbox and the explanation with the count.
  Associate the reason with the disabled buttons and overflow items,
  and remove it when the restriction clears. Keep action-specific reasons on
  the affected action. Loading and in-progress operations are not warnings.
- Always show the selected total in the dashboard selection bar. Show the
  loaded count for partial selections, but omit it when every loaded row is
  selected. If some loaded rows are ineligible, keep the eligible and loaded
  counts even when all eligible rows are selected. When a filter hides selected
  rows, show the outside-results count instead. Hidden rows must not check
  the header. Preserve each list's existing selection retention policy.
- Keep the most frequent safe row action visible when space permits. Put
  secondary and destructive actions in the shared dropdown menu. Name each
  menu trigger for its row, including the resource ID when titles can repeat.
- When a row opens a resource, make its name a keyboard target for the same
  action. Keep selection and the action menu independent of navigation.
- In database history, link the plan title or revision version to the record.
  Use the changelog ID when the plan has no title. Keep the link separate from
  the selection checkbox so keyboard users can open a record without selecting it.
  On the detail page, leave the collection and record ID to the dashboard
  header. Link back to the original database and history tab, preserving the
  route context and the exact event time.
- Destructive bulk actions require confirmation. Use the same eligible targets
  for the count, preview, and request, including hidden selections. Cancel
  preserves the query and selection. Identify partial failures and retry only
  the failed targets.
- On narrow screens, actions MAY move into overflow, but selection state and the
  primary action must remain discoverable.

### Responsive Tables

- Preserve the columns required to identify a row and perform its primary task.
- Hide or move secondary metadata before shrinking primary identifiers beyond
  usefulness.
- Use horizontal scrolling for genuinely tabular comparisons; do not turn an
  operational data table into unrelated cards solely for mobile.
- Keep horizontal scrolling local to the table and row actions reachable in
  every view. Center loading and empty states in the visible scroll area, not
  across offscreen columns.
- In Sync Schema, stack targets above the preview when the two panes cannot
  share the available width. Keep removal separate from target selection
  and available without hover. Select all applies to loaded targets only
  and preserves selections outside the current search.
- Sticky headers and columns MAY be used when they materially improve long or
  wide comparisons. Their layers remain local to the table and below semantic
  overlays.

## Responsive And State Checklist

Before considering a UI workflow complete, verify:

- The longest localized label fits or wraps without overlapping adjacent UI.
- Ordinary button groups wrap with both horizontal and vertical 8px gaps;
  [compact Agent composer footers](#compact-composer) remain a single row.
- Fixed-format controls, boards, toolbars, and rows have stable dimensions.
- A sheet remains usable on a phone and never exceeds the viewport width.
- Page and sheet actions remain reachable while content scrolls.
- Loading, empty, error, disabled, dirty, saving, and success states are defined
  where the workflow can enter them.
- Keyboard focus order follows the visual task order.
- Permission-disabled actions are hidden or explained consistently with the
  product's authorization pattern.
- Icon-size comparisons vary only the icon recipe; check adjacent action
  heights, text sizes, and alignment as well as equality across variants.
  Clearly label synthetic component previews as mockups, not live-product
  screenshots or evidence that a scenario exists in the product.

## Enforcement And Exceptions

Run the full frontend check after UI changes:

```bash
pnpm --dir frontend test
```

The static UX check can be run directly:

```bash
node frontend/scripts/check-ui-guideline.mjs
```

The scanner enforces raw and literal colors, manual dark variants, `space-*`,
arbitrary and off-scale gaps, unsupported radii, native feature controls, raw
feature tables, fixed shared `Button` height/size overrides, arbitrary
typography, and ad hoc sheet widths. It checks inline JSX for nested alerts,
buttons in alert copy, and action rows missing `AlertActions`. Check forwarded
content separately. Every reported violation fails the check;
there is no legacy-debt baseline or baseline-update workflow.

For diagnostic output without a failing exit status, use:

```bash
node frontend/scripts/check-ui-guideline.mjs --report-only
```

Report-only output is not a passing verification gate. Fix violations or, if a
rule itself is wrong, change the canonical guideline, scanner, and checks
together with an explicit design rationale.

The frontend gate runs static checks and Vitest; it does not interpret this
Markdown contract. Use component tests to exercise control variants, managed
icon sizes, accessible names, and state behavior. Rules about source structure
belong in Biome or the existing `scripts/check-*.mjs` checks, not tests that read
source files as text. Avoid blanket rules such as requiring a border on every
Agent button: the purpose groups above intentionally differ.

Use browser checks for computed geometry: square hit areas, composer alignment,
overflow, responsive labels, and long localized content. Class assertions alone
do not prove rendered layout. The Agent toolbar geometry assertions live in
[chat-layout.spec.ts](../../frontend/tests/e2e/agent/chat-layout.spec.ts); this
separate [E2E suite](../../frontend/tests/e2e/README.md) is not part of the normal
PR CI gate. Do not claim browser-layout coverage from `pnpm test` alone.

The scanner cannot judge whether a sheet is the right surface, whether a table
has good column priority, or whether a sticky footer is warranted. Reviewers and
agents MUST apply the workflow recipes even when the automated check passes.

## Evolution References

The contract reflects the React and unification work from the beginning of the
React product frontend, not only the most recent month:

- [#19750](https://github.com/bytebase/bytebase/pull/19750) introduced the React
  product frontend on 2026-03-30.
- [#19758](https://github.com/bytebase/bytebase/pull/19758) established Base UI,
  shadcn-style wrappers, Tailwind semantic tokens, and CVA patterns.
- [#20012](https://github.com/bytebase/bytebase/pull/20012) and related overlay
  work established shared interaction and layering behavior.
- [#20500](https://github.com/bytebase/bytebase/pull/20500) and subsequent work
  completed the React-only product direction.
- [#20743](https://github.com/bytebase/bytebase/pull/20743) introduced StyleX for
  typed shared measurements.
- [#20750](https://github.com/bytebase/bytebase/pull/20750) continued UI
  consistency work.
- [#20942](https://github.com/bytebase/bytebase/pull/20942) established current
  route ownership and frontend guardrails.
- [#21056](https://github.com/bytebase/bytebase/pull/21056) unified step and
  sticky-footer behavior.

Historical plans preserve migration context, but this document and
`frontend/AGENTS.md` are the current implementation authority.
