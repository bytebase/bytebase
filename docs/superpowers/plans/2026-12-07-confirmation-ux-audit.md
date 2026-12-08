# Confirmation UX Audit

Supporting inventory for the [implementation plan](2026-12-07-destructive-action-confirmations.md). The tables record the pre-change audit and approved dispositions; line numbers refer to that baseline, not the final implementation.

## Reclassification Of Current AlertDialog Uses

Baseline snapshot: 2026-12-08. There were 37 AlertDialogContent declarations across 30 production files; shared wrappers represent additional concrete actions. References are relative to `frontend/src/` unless stated otherwise.

### Keep Or Introduce Only For A Proven Blocker

| Source | Proposed disposition | Concrete justification or prerequisite |
| --- | --- | --- |
| `routes/workspace/general/DangerZoneSection.tsx:195` | Keep AlertDialog for permanent workspace deletion. | Deletes the workspace aggregate, not a single configuration entry. Preserve typed workspace acknowledgment. |
| `routes/workspace/ProjectsPage.tsx:729` | Keep for project purge that destroys operational records/history/configuration. | Do not apply this treatment to archive/restore. If a harmless empty-registration case is already authoritatively distinguishable, it can be contextual; do not invent expensive new scans for visual classification. |
| `components/instance/InstanceDeleteDialog.tsx:88` | Keep for instance purge that removes associated operational evidence. | Purge removes query history, tasks, task runs/logs, changelogs, revisions, and database metadata. It does not issue physical DROP DATABASE. Preserve the existing ID acknowledgment for the purge flow. |
| `routes/project/database-detail/panels/DatabaseRevisionPanel.tsx:126` | Keep when deleting VERSIONED migration ledger entries; otherwise contextual confirmation. | The versioned executor uses remaining revision versions to skip applied SQL. Removing an entry can make that SQL eligible to run again. Name this consequence, not just "cannot undo". |
| `routes/workspace/IDPDetailPage.tsx:85` | Not an unconditional alert. A verified last-sign-in-path loss is a real blocker. | Prevent a known lockout and explain the prerequisite. Ordinary removal with usable alternative sign-in is contextual. The current generic warning is not proof every provider deletion locks users out. |

Source evidence for the non-obvious cases:
- `backend/api/v1/instance_service.go:1015` and `backend/store/instance.go:918`: purge concerns Bytebase metadata/history, not engine database destruction.
- `backend/runner/taskrun/database_migrate_executor.go:454`: builds applied versions from VERSIONED revisions; `:490` skips only versions still recorded.

### Workspace: Demote Or Remove Routine Alerts

| Current source | Target | Reason |
| --- | --- | --- |
| `routes/workspace/SQLReviewPage.tsx:289` | Popover | Routine named review-policy deletion. Describe attached-rule/resource effects without assuming an emergency. |
| `routes/workspace/RolesPage.tsx:307` | Popover for unused-role deletion; ordinary dependency view when occupied | Blocking dependencies need resolution, not an urgent-looking confirmation. Keep Delete unavailable while server prerequisites fail. |
| `routes/workspace/export-destinations/SharePointSheet.tsx:276` | Popover | Removes application credentials; delivered files/project folders remain. Explain that future exports need reconfiguration. |
| `routes/workspace/MachineAccountList.tsx:308` | Popover | Targeted reversible deactivation. Used by service-account and workload-identity lists; identity type alone does not prove a production outage. |
| `routes/workspace/ServiceAccountsPage.tsx:392` | Popover | Expected targeted key rotation. Say the old key stops immediately and preserve one-time credential delivery. Do not classify every credential operation as urgent. |
| `routes/workspace/ProjectsPage.tsx:697,714` | Popover or ordinary target review for Archive; direct Restore | A selected count does not make reversible archive/restore an emergency. Do not use the purge severity for this shared wrapper. |
| `routes/workspace/general/DangerZoneSection.tsx:162` | Popover | Leaving one's workspace needs clear access/reinvitation consequences, not the same treatment as deleting the entire workspace. |
| `routes/workspace/GroupsPage.tsx:594` | Ordinary discard Dialog when meaningful edits would be lost | A navigation/save decision, not an emergency. Clean closes need no prompt. |
| `routes/workspace/CancelSubscriptionDialog.tsx:67` | Ordinary Dialog | Billing cancellation/reason collection is a deliberate workflow. Preserve explicit cancellation, pending state, and reconciliation. |
| `routes/workspace/SQLReviewVersionSwitch.tsx:104` | Ordinary configuration/review UI | Dev-only mode switch also changes standard-rule configuration. Show the real effect; do not frame every version selection as an urgent alert. |

### Project: Demote Routine Resource And Composition Decisions

| Current source | Target | Reason |
| --- | --- | --- |
| `routes/project/ProjectDatabaseGroupsPage.tsx:136` and `routes/project/ProjectDatabaseGroupDetailPage.tsx:178` | Popover | Deletes a selector, not the databases selected by it. List/detail must use the same treatment. |
| `routes/project/ProjectWebhooksPage.tsx:135` and `routes/project/ProjectWebhookForm.tsx:604` | Popover | Removes one notification endpoint configuration. |
| `routes/project/database-detail/panels/DatabaseCatalogPanel.tsx:519` | Contextual confirmation after verifying/correcting mutation scope | Does not drop a column. Current cleanup also removes matching exemption entries, potentially broader than the displayed column; do not hide this correctness issue behind a larger modal. |
| `routes/project/plan-detail/components/PlanDetailChangesBranch.tsx:767` | Popover for saved change spec; direct removal for local pending spec | Removes a proposal entry; does not execute SQL or delete saved SQL sheets. |
| `routes/project/ProjectDatabasesPage.tsx:919` | Popover or ordinary target review | Moves ownership to the default project, not engine deletion. Show destination and source-policy boundary change; do not assume default access is necessarily broader. |
| `routes/project/plan-detail/ProjectPlanDetailPage.tsx:289` | Ordinary discard Dialog | Pause navigation for a clear preserve/discard decision. Use the same unsaved-work policy as groups and SQL Editor; a plan route name is not itself a severity rule. Preserve owning layer. |
| `routes/project/plan-detail/components/PlanDetailStatementSection.tsx:1165` | Ordinary composition choice | Append/replace/cancel is a SQL-authoring decision. Keep existing SQL until the choice is made. |
| `routes/project/plan-detail/components/review/AutomatedReviewSection.tsx:296` | Direct rerun by default; lightweight cost review only when necessary | Reruns review, not database SQL. Show known cost expectations in the command/settings; an unusually charged batch may need ordinary review, not automatically an urgent alert. |

### Shared Instance And SQL Editor Surfaces

| Current source | Target | Reason |
| --- | --- | --- |
| `components/instance/InstanceDashboard.tsx:188` | Popover for normal archive; ordinary review for force archive | Normal archive can be restored. Force archive reassigns database ownership; show affected databases/destination explicitly rather than treating all archive as urgent. |
| `components/instance/InstanceFormButtons.tsx:651` | Inline recovery, with ordinary detail Dialog if needed | Connection-test failure is form feedback. Keep explicit Continue anyway only where allowed; failure alone is not an urgent modal. |
| `components/instance/NeonConfigureStep.tsx:649` | Direct removal | Only deselects import drafts that can be reselected. |
| `components/instance/NeonImportForm.tsx:1131` | Ordinary import workflow | Stop explains created/submitted/unsent outcomes beside progress. Do not imply an accepted server request was canceled or rolled back. |
| `components/instance/NeonImportForm.tsx:1173` | Contextual or ordinary discard choice | Closing/leaving loses setup selections or unresolved tracking, not created external instances. |
| `components/instance/NeonImportForm.tsx:1201` | Ordinary row recovery | Show uncertain result, verification, and same-instance-ID retry in context. Do not replay an unknown write automatically. |
| `modules/sql-editor/components/SheetTree.tsx:1347` | Popover | Delete one named saved query, comparable to the global masking reference. |
| `modules/sql-editor/components/SheetTree.tsx:1383` | Direct Duplicate, no prompt | The command already states the additive action. |
| `modules/sql-editor/components/SheetTree.tsx:1434` | Ordinary choice Dialog | Choose cancel, keep contained queries by moving to root, or delete contents. Current deletion covers only loaded queries; obtain complete scope or explicitly bound the operation/copy before offering a whole-folder result. Space and multiple choices do not require alert semantics. |
| `modules/sql-editor/components/SheetTree.tsx:1522` | Popover for explicit selection; ordinary review if substantial target detail is needed | Bulk count alone does not justify AlertDialog. Keep count and affected scope visible. |
| `modules/sql-editor/components/SheetTree.tsx:1569` | Ordinary merge/conflict choice | Merge versus rename/cancel is organization, not an emergency. Use Merge rather than generic Confirm. |
| `modules/sql-editor/components/TabList.tsx:346` | Contextual discard confirmation for one dirty tab | Anchor to the persistent close control. Clean/preserved tabs need no prompt. Cancel through Escape/outside dismissal is appropriate before submission. |
| `modules/sql-editor/components/Welcome.tsx:578` | Ordinary save/retain/discard workflow | Switching projects should protect meaningful local work without presenting every project switch as an urgent alert. |

## Other Previously Audited Call Sites

These do not currently use AlertDialog consistently. They must follow the same new rule; do not promote them all into alerts to achieve visual parity.

| Source under `frontend/src/` | Proposed handling |
| --- | --- |
| `routes/workspace/GlobalMaskingPage.tsx`, `SemanticTypesPage.tsx`, `components/CustomApproval/RulesSection.tsx` | Routine rule/type deletion uses the global masking contextual pattern. Await semantic-type persistence rather than removing the row and firing a write in the background. |
| `routes/workspace/DataClassificationPage.tsx` | Use contextual confirmation or an ordinary configuration-difference review for Clear/replacement. Do not automatically label all taxonomy maintenance an urgent blocker. |
| `routes/workspace/GroupsPage.tsx`, `MembersPage.tsx`, `IMPage.tsx`, `shared/AADSyncSheet.tsx` | Replace native/inline confirmations with targeted contextual confirmation. Keep count, member/role scope, old-token invalidation, All Users, and self-revocation safeguards. |
| `routes/workspace/SQLReviewDetailPage.tsx`, `components/sql-review/Panels.tsx` | Routine delete/disable uses contextual confirmation; reassignment/conflict handling remains ordinary policy review. Warn about actual affected policy/resources without assuming effective exposure. |
| `routes/workspace/EnvironmentsPage.tsx` | Review environment removal and dependent labels/assignments in an ordinary workflow. Preserve dependency acknowledgment; decide AlertDialog only from a separately established serious consequence. |
| `components/instance/InstanceActionDropdown.tsx`, `DataSourceSection.tsx` | Match their owning archive/delete operation across entry points. Do not silently force archive. Unsaved data-source removal remains direct. |
| `routes/project/ProjectSettingsPage.tsx` | Same permanent-purge versus normal archive distinction as the project list. |
| `routes/project/ProjectMaskingExemptionPage.tsx`, `database-detail/overview/TableDetailSheet.tsx` | Contextual named policy/catalog changes; preserve exact scope and truthful errors. Do not equate table-field unset with CatalogPanel's additional exemption cleanup. |
| `components/database/TransferProjectSheet.tsx`, `components/instance/InstanceDetailView.tsx` | Ordinary target/destination review; snapshot IDs and do not let swallowed parent errors look successful. |
| `modules/access-control/AccessGrantActions.tsx`, `modules/sql-editor/components/SavedQueryGrantEditor.tsx` | Keep/reuse the bounded access-grant popover pattern for targeted grant changes. Preserve expiry, etag, generation, and focus checks. |
| `modules/agent/components/AgentWindow.tsx` | Routine single/bulk archive/delete is contextual, not AlertDialog by count alone. Describe queue/draft/run-state loss where real. Do not equate archiving with lossless restoration. |
| `modules/agent/components/AgentStorageStatus.tsx` | Ordinary cleanup review showing actual affected chats/scopes, or contextual action when targets are already clear. Protect in-flight work and evidence needed to reconcile uncertain writes; do not infer urgency from any historical API attempt. |
| `routes/workspace/profile/AccountSettingsPage.tsx`, `users/UserRowMenu.tsx`, two-factor routes | Keep specialized proof, reset, readback, and promotion workflows; no generic alert stacked over an already explicit acknowledgment. |
| `routes/workspace/general/AccountSection.tsx`, policy/security Save owners | Prevent verified lockout/invalid transitions. Ordinary protection/configuration changes are not automatically urgent alerts merely because they touch security. |
| Plan/issue close/reopen, task RUN/SKIP/CANCEL sheets, bypass/deploy, statement overwrite | Keep domain review and named consequences. Fix duplicate submission and pending dismissal; do not add a new generic alert just because execution or bulk actions are involved. |
| Native unsaved-change guards | Migrate only with compatible navigation/promise semantics. Browser-owned unload/reload protection stays native. |
| Draft rows/chips, local schema edits, pending specs, import selections, restore, filters/cache cleanup | Direct actions without destructive confirmation. Local draft editing does not execute DDL. |

### Correctness Findings Separate From Surface Choice

- `routes/project/database-detail/panels/DatabaseCatalogPanel.tsx:271` removes whole matching exemption entries. `frontend/src/lib/sensitive-data/utils.ts:29` can match unconditional/broad entries. Verify and correct unintended scope expansion separately; a confirmation is not a substitute for correctly scoped mutation.
- `DatabaseRevisionPanel.tsx:68` ignores `Promise.allSettled` failures and clears selection regardless. Reconcile outcomes; failed-only retry must not repeat successful deletions.
- Both plan/issue task-action panels leave footer submission active while loading. Use a synchronous in-flight guard and pending controls, without changing approval/execution semantics.
- `SemanticTypesPage.tsx:329` currently removes local state before a fire-and-forget persisted write. Preserve truthful failure and recovery.
- `modules/sql-editor/components/SheetTree.tsx:1489` notes that folder deletion covers only loaded queries. An ordinary review must not claim all contents were deleted while unloaded queries remain.
- Several callbacks swallow errors or close in finally. A correctly sized popover with truthful completion is safer than an AlertDialog that reports a failed operation as done.

## Implementation Disposition

- Retained alerts: permanent workspace deletion, project purge at list/detail entry points, instance purge, and VERSIONED revision deletion. Provider lockout is a prevented transition with a prerequisite explanation, not a destructive confirmation users can bypass.
- Demoted: routine resource, rule, grant, and catalog removal uses contextual confirmation. Merge, discard, billing, import recovery, policy reassignment, and SQL composition retain ordinary domain review.
- Removed: saved-query duplication, restore, review rerun, and reversible unsaved/import-selection removal no longer ask for generic confirmation.
- Preserved: global masking's existing contextual flow, specialized credential proof, existing access-grant controls, environment dependency review, execution/approval review, and native unsaved-navigation/unload guards.
- Catalog cleanup's existing whole-matching-exemption semantics are unchanged, explicitly disclosed, and tested. Narrowing that authority is deferred to a separate policy decision rather than silently changing it during a presentation migration.
- Agent cleanup retains the existing storage policy. Its review now describes cross-account/workspace history and draft removal accurately; no retention or backend authorization contract changed.
- Transfer and other read-before-retry checks are client-side safeguards, not atomic lost-update protection. Unknown outcomes remain recovery work, not permission to replay a write automatically.

Final gate and browser results are recorded in the implementation plan.
