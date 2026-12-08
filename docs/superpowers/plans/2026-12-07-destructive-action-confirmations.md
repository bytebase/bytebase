# Confirmation UX Implementation Plan

> **For agentic workers:** Use superpowers:subagent-driven-development or superpowers:executing-plans after approval.

**Status:** Implemented and verified in the isolated `fix/destructive-action-confirmations` branch based on local `main`; the original checkout is unchanged.

**Goal:** Make routine actions lightweight and reserve `AlertDialog` for big, urgent blockers.

**Architecture:** Reuse existing UI primitives and share matching confirmation behavior, not a modal-first action framework.

**Tech Stack:** React, Base UI, react-i18next, Vitest, Playwright. No new dependencies.

**Spec:** The rules below reflect the user's direction. [Detailed audit and affected files](2026-12-07-confirmation-ux-audit.md).

## Rules

| Action | UI |
| --- | --- |
| Duplicate, restore, remove unsaved rows or import selections | Direct action; no confirmation |
| Routine delete, revoke, or archive | Anchored confirmation popover, following global masking |
| Merge, discard edits, choose folder-content handling, recover from errors | Inline workflow, ordinary Dialog, or Sheet |
| Exceptional serious consequence that requires stopping now | `AlertDialog` with the specific consequence |

Persistence, irreversibility, bulk count, credentials, and content size do not automatically justify an alert.

Keep alerts for justified cases such as workspace deletion, purging operational history, or deleting versioned migration tracking that may let SQL run again. Prevent known unsafe transitions, such as sign-in lockout; an alert must not bypass a safeguard.

## Global Constraints

- Preserve unrelated edits. No staging, commits, pushes, or backend/authorization/retention changes without a separate request.
- Preserve dependency checks, necessary acknowledgments, credential proof, etags, Agent request binding, and owning overlay layers.
- Localize copy; name the action and actual consequence. Do not stack a generic confirmation over an existing review workflow.

## Tasks

### 1. Update The Rule And Remove Unnecessary Prompts

**Owners:** UX contract, SQL Editor `SheetTree`, Neon import selection.

- [x] Update [the UX contract](../../agents/frontend-ux.md#dialogs-and-destructive-actions) to remove blanket modal rules for deletion/bulk operations.
- [x] Make Duplicate saved query execute directly; remove its prompt state and renderer. Test one invocation, unchanged source, pending/error feedback, and no dialog.
- [x] Remove confirmation from restore and reversible draft-selection actions.

### 2. Standardize Routine Confirmation

**Owners:** Global masking, approval rules, semantic types; remaining owners in the audit.

- [x] Keep global masking's popover. Replace approval-rule inline button swapping with that pattern.
- [x] Move routine delete/revoke/archive alerts and native prompts to contextual confirmation. Use ordinary workflow UI for merge, discard, billing, and recovery choices.
- [x] Apply the audit's explicit blocker exceptions, including VERSIONED versus other revisions; keep equivalent entry points consistent.
- [x] Test target identity, cancellation, pending state, failure, retry, and focus return. Preserve partial results and retry only known failures.

### 3. Fix Behavior Alongside Each Migration

**Owners:** Semantic types, revisions, catalog/exemptions, transfers, task actions, SQL folders, Agent cleanup.

- [x] Await actual success; prevent duplicate submissions and close only on success. A refresh failure after a successful write must not trigger another write.
- [x] Preserve selected IDs/scope while confirming. Keep failures visible and verify unknown outcomes before retrying.
- [x] Address fire-and-forget saves, ignored bulk failures, swallowed transfer errors, and active task footers. Retain and disclose catalog exemption-cleanup scope; policy narrowing remains explicitly deferred.
- [x] Test unloaded folder contents before claiming Delete all. Protect Agent drafts/in-flight work/recovery evidence; preserve navigation and promise cleanup.
- [x] Resolve any mutation-scope ambiguity separately from presentation. A larger popup does not make an incorrectly scoped operation safe.

### 4. Verify And Guard Against Regression

**Review focus:** Changed targets, repeated submissions, partial/unknown outcomes, unmounted focus anchors, and draft-versus-persisted effects.

- [x] Run focused owner tests and browser checks for direct duplication, both reported rule examples, ordinary choices, and retained blockers.
- [x] Check keyboard cancellation/focus, desktop/mobile layout, clipping, pending/error recovery, and Agent layering.
- [x] Require a concrete blocker justification for new `AlertDialog` uses; do not infer urgency from action names or scanners.
- [x] Run `pnpm --dir frontend fix`, inspect autofix output, then `pnpm --dir frontend test`, UI/layering checks, and affected E2E suites. Follow the E2E README/AGENTS; report unavailable prerequisites and clean up started resources.
- [x] Independently review the result and reconcile the audit: retained, demoted, removed, or explicitly deferred.

## Verification

- `pnpm --dir frontend fix`: clean; no unrelated files reformatted.
- `pnpm --dir frontend test`: 893 files / 16,973 tests passed, including type build, production bundle, Biome, locale, layering, and UI-guideline guards.
- Test TypeScript: `tsc -p tsconfig.vitest.json --noEmit` passed.
- Affected Chrome suites: 14 passed. Approval/global-masking popovers, ordinary approval editing, and cancel-only project-purge alerts were checked at 1280px and 390px, with screenshots and keyboard/focus/bounds assertions. Duplication preserves SQL without a prompt; single/bulk deletion preserves unrelated queries.
- Browser verification reproduced and fixed inaccessible mobile approval actions by making the rule and approval-node tables horizontally scrollable.
- E2E fixtures use explicit project/pane intent and a per-run PID file. Disposable servers and sample data were cleaned up; the frontend preview remains available separately.
- Source review and `git diff --check` passed. No backend, authorization-contract, retention-policy, or dependency changes.
