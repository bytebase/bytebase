# Plan checks: findings only

Status: proposal · 2026-12-17 · BYT-10819, BYT-10636

The plan page's Checks row reads "P1 1, Success 1" for a single database. P0 and P1 count
problems, but Success counts result records: the SQL review writes one per database only when it
found nothing, and the affected-rows report writes one whenever it could estimate. One clean
database reads "Success 2", and the issue's example is one database with a P1 whose "success" is
the row estimate. **The Checks row counts problems and never passes: P0 and P1 when the checks
found any, "No findings" when they ran and found none, and the row estimate lives under the SQL it
describes, never in Checks.**

## Problem

Checked on `main` at `e8c9c0f526`.

- **Success is a record count.** `getPlanCheckSummary` in `frontend/src/lib/plan/check.ts` counts
  every result by its status. The statement advise executor
  (`backend/runner/plancheck/statement_advise_executor.go`) writes one SUCCESS "OK" per database
  only when no rule fired; the statement report executor (`statement_report_executor.go`) writes
  one SUCCESS "OK" per database whenever it estimated; the gh-ost executor writes one per database
  when its dry run succeeds. Both advise and report write a SUCCESS for an engine they do not
  support. `PlanCheckSummaryRow` in `frontend/src/components/plan-check/PlanCheckSection.tsx`
  draws the count as "Success N", and the collapsed Changes line (`buildChangesSummary` in
  `routes/project/plan-detail/utils/phaseSummary.ts`) as "N passed".
- **The row estimate is two things in one place.** The report's estimate is a fact about the SQL,
  not a judgment of it, yet its "incomplete" warning counts as a P1 and its success as a pass.
  Where the checks sit in the Review section (`useChecksInReview`), the estimate already has its
  own strip under the SQL (`AffectedRowsStrip`); there the Checks row is hidden, so today the two
  never show together. Before the plan is created, `PlanDetailDraftChecks` adds an "Affected rows
  N" trailer to the row and no strip shows, because the editor is in edit mode and the strip is
  hidden while editing.
- **A clean run before creation is a synthetic success.** `CheckRelease` returns no advice for a
  clean database, so `transformReleaseCheckResultsToPlanCheckRuns` adds a SUCCESS "OK" for it, so a
  clean run does not look like "never ran". The same response returns an incomplete estimate as an
  ordinary WARNING advice (code 218, `StatementExplainQueryFailed`), which counts as a P1.
- **The Review section's policy row says "Passed on N databases · P1 1".** `planCheckRow` in
  `utils/planGates.ts` concludes "passed" when no result is an ERROR, and `ConclusionText` in
  `components/review/AutomatedReviewSection.tsx` draws the pass count and the warnings beside it.
  Both describe the same database. Its icon stays a green check beside the P1, while the AI review's
  row turns amber for a P1 (BYT-10636).
- **An engine without SQL review counts as a success.** The advise executor writes SUCCESS with an
  English title, "Statement advise is not supported for CLICKHOUSE", and code 0, the same code as
  "OK". The only way to tell the two apart is the title. `CheckRelease` writes nothing at all for
  such an engine.
- **A run that failed reads "P0 1".** A FAILED or CANCELED run never has results (the scheduler
  stores only its error), and `getPlanCheckSummary` counts it as one error.

## Principle

> Checks is a list of problems. A person reads it to learn what to fix or accept, and a count of
> things that went right is noise beside it, all the more when the things are records rather than
> databases. A fact about the SQL that judges nothing belongs beside the SQL.

What follows from it:

- No pass count anywhere: not in the row, the drawer's filters, or the collapsed summary.
- A clean run is stated once, as "No findings", not counted.
- What the page shows changes; what blocks the rollout does not. Every gate keeps reading what it
  reads today.
- The page decides from what the server states (status, type, code), never from a result's title.

## Decisions

**D1 · The row shows P0 and P1 only, or one sentence.** In order, the first that applies:
"No checks" with no run; "Running" for a run that is queued or running, which has no results yet;
"Couldn't run" and the error for a stopped run (failed or canceled; a run failed for exceeding the
time limit keeps its error in its one ERROR result, and it holds the rollout like any stopped run); the P0 and P1 counts, each opening the drawer at its
level; "SQL review isn't available for ClickHouse" when no database got a review and nothing was
found; "No findings", which opens the drawer. The engine's name comes from the databases'
instances; with several such engines, or before the instances load, the row reads "SQL review isn't
available for these databases". Rejected:
"Verdict first" ("Passed on 1 database · P1 1"), whose two parts describe the same database, and
"Findings + reach" ("on 11 of 40 databases"), whose total can be short: checks before creation stop
early once they reach 50 errors and 50 warnings (`common.MaximumAdvicePerStatus`).

**D2 · One classification, used by every surface.** Each result is exactly one of:

| Result | Class |
| --- | --- |
| ERROR, any type | P0 |
| WARNING, not the statement report | P1 |
| Statement report, not ERROR | estimate |
| Statement advise, SUCCESS, code `Unsupported` (3) | not reviewed |
| Any other SUCCESS (advise "OK", gh-ost dry run succeeded) | clean |

Checks reads P0, P1, not reviewed and clean; the strip reads estimates and the report's ERROR.
The report's ERROR is a syntax error or a failed check; it blocks the rollout, so it stays a P0 in
Checks and also shows as "Not estimated" in the strip. Checks leaves it out only where the SQL review of the same sheet and
database reported an ERROR with the same code, position and content, which is how both checks report
one parse failure; a result without a position is never left out. A database is one with findings when any of its results is a P0 or
P1, not reviewed when it has a not-reviewed result and no finding, and clean otherwise, so a
database whose only results are estimates, as under SQL Review V2, is clean. Rejected: dropping the report from Checks
entirely, as the prototype's first cut did, which hides a P0 that blocks the rollout.

**D3 · The server marks "not reviewed"; the page does not read titles.** The advise executor's
result for an unsupported engine carries `code.Unsupported` (3, an existing V1 advice code) instead
of 0, and so does its "OK" for an engine that runs the advise check without a rule-based reviewer
(CockroachDB, DynamoDB). "Not reviewed" has one predicate on both paths: the engine lacks the
advise check or a `v1review.Reviewer` (`parser.Capability`); `CheckRelease` already tests the
second. Where that predicate skips the SQL review, `CheckRelease` adds the same result to `advices`: SUCCESS with
`code.Unsupported`. The API does not change; bytebase-action prints and counts only WARNING and
ERROR advices (its Azure log is changed to match), so its pull request output does not change either. Rejected: matching "is not
supported for" in the title (English, and the prototype's shortcut); a frontend table of engines
with SQL review, which would drift from `backend/common/engines`; and new `CheckResult` fields,
which change the API for a fact the advice code already carries.

A result stored before this change keeps code 0 and reads as clean until the checks run again,
which is what it reads today.

**D4 · The estimate leaves Checks, row and drawer, and the strip shows wherever an estimate
describes the SQL on screen.** This ships in one change with D1, or the "incomplete" warning, a P1
today, disappears. The strip shows:

- after creation, under the saved SQL, from the plan check run, whether the checks sit under the
  changes or in the Review section (today only the latter);
- while the SQL is being edited, before creation or as unsaved SQL checks, from the draft check
  results of the content on screen.

Draft check results count only while both the content and the targets match what was checked,
as the unsaved SQL checks already require: an edit or a target change hides them, Checks and strip
alike, until the next run. After creation, editing hides
the strip as today, since the run describes the saved SQL. Before creation, the transform turns
each `CheckResult` with a nonzero `affected_rows` or a code 218 advice into one statement report
result: WARNING with the code 218 advice's content when the estimate is incomplete, SUCCESS
otherwise. `CheckRelease` returns 0 both for no rows and for no estimate, so a draft shows no strip
for either, as the draft's "Affected rows" trailer does today. The code 218
advice itself is dropped from the findings, so an incomplete estimate never shows as both a P1 and
"Incomplete". A database left with no advice gets the clean advise result; the not-reviewed one
(code 3) arrives as an advice and passes through. A syntax error before creation stays a P0 in Checks; the strip has no entry for it,
because `CheckRelease` reports it as advice, not as a report. The strip's Rerun shows only for the plan
check run; for draft results, the draft checks' own Run button reruns them. Rejected: keeping "Affected rows N" as a
trailer on the row, which is the record count problem again in a different word.

**D5 · The drawer lists findings by database.** One entry per database with findings, headed by
the database with its instance and environment (`PlanTargetDisplay`, which every caller passes as
`renderTarget`, the Review section's drawer included), its findings as cards, ten databases a page. Below them, folded:
"No findings on N databases" and "SQL review isn't available on N databases", each opening to the
database list; a fold starts open only when there are no findings and at most three databases. The
P0 and P1 filters show only when both levels are present. A stopped run keeps its one card with
the error and the diagnostic action. The gh-ost dry run shows only when it fails; a success makes
its database clean. Estimates do not show; the strip's Details has them. Rejected: grouping by check
type as today, which puts one database's problems in up to three places.

**D6 · A plan with some databases not reviewed reads as the reviewed ones.** The row says "No
findings" or the counts for the databases the review ran on; the drawer's second fold lists the
rest. The row says the review is unavailable only when it covered no database. Rejected: a suffix
on the row ("No findings · SQL review isn't available for ClickHouse"), which reads like the
"reach" Peter turned down.

**D7 · Every reviewer's row shows the highest open priority; whether it holds the rollout is a
separate fact.** The icon is red for a P0, amber for a P1 (or the AI review's P2) and green for
none, and means the same for the review run's row (the AI review, and the standard rules under
SQL Review V2), the rule-based SQL review and the gh-ost dry run. Holding differs by reviewer and
does not change: a review run finding is an open thread, and the server creates no rollout while a
thread is open (`backend/runner/taskrun/rollout_creator.go`); a plan check P1 is a WARNING, and
only an ERROR stops the rollout. So `planCheckRow` concludes `open` with any ERROR or WARNING, with
`p0` the ERROR count, `p1` the WARNING count and `open` their sum, and drops `warnings`;
`holdsRollout` stays "any ERROR". Its readers follow:

- `ConclusionIcon` and `ConclusionText` draw the icon and the P0 and P1 counts, which open the
  checks drawer at their level as they do today; with neither, the policy row reads "No findings"
  and the gh-ost row "Passed", without a count.
- The Deploy waiting list and the held rows of `AutomatedReviewGateRow` in `PlanStatusAction`
  show only rows that hold, so a plan check row with only P1s never shows there.
- The surfaces that sum the rows take their icon and title from what the rows found, by the same
  rule, and whether anything holds from `holdsRollout` alone. `AutomatedReviewGateRow`'s green
  "passed" shows only when every row is passed, off or resolved and no P0 was resolved without a
  change, which keeps its amber warning as today; with nothing held, an open row
  gives the amber icon and its counts, and otherwise an `unsupported` row gives the slashed circle
  and its text. The Deploy waiting list's empty line says "Everything passed" under the
  same condition, and otherwise only that the rollout is being created or is ready.
- The collapsed Review summary draws an open row's counts by priority (`ReviewGateLabel`), for a
  plan check as for the AI review.
- `rowNeedsAttention`, read by the dot on the Review step and the gate row's "Needs attention"
  count, counts an open row only when it holds the rollout: a rule-based P1 alone asks nothing of
  anyone, while any P0 and an AI review P1 keep the dot.

When every SQL review result is "not reviewed", the row concludes `unsupported`: a slashed circle
and "Not available for ClickHouse"; it holds nothing, needs no attention, and reads "Review policy:
not available" in the collapsed Review summary. A P0's icon stays the red alert it is today.

**D8 · Gates keep reading the counts they read today.** `getPlanCheckSummary`,
`getPlanCheckSummaryWithFallback` and `withReviewRun` keep their meaning for the rollout gate,
"needs acknowledgement" in the bypass sheet, `isRolloutExpected` and the advance state. The row
and the collapsed Changes line read a new display summary from D2. Rejected: changing the shared
summary in place, where a display rule such as the syntax error dedupe in D2 would change what
the gates count.

**D9 · Until the run's results load, the row reads the plan's status counts.** The plan and issue
pages fetch the run with the plan, so the counts stand alone only when that read fails. They give
"Running" for a running or queued (`AVAILABLE`) count, "Couldn't run" (without the error), P0 from ERROR and P1 from WARNING, and "No
findings" when they hold results and neither; they cannot tell an incomplete estimate's warning
from a P1 or an unsupported engine from a clean one, because they count statuses, not checks.
Rejected: a per-type count on `Plan`, which would grow an API that the plan list, the issue sidebar
and the agent read for this one transient state.

**D10 · Every place that draws the Checks row draws this one.** The plan page's Changes footer,
the before-creation and unsaved SQL checks, the bypass-deploy sheet and the issue page share
`PlanCheckSection`. Where SQL Review V2 is off, the lifecycle checks gate (`ChecksGateRow` in
`PlanStatusAction.tsx`) draws the display summary as the row does, its icon by D7's rule, and the
review readiness footer (`ReviewReadinessFooter.tsx`) shows what the row says in place of its
failed and passed counts; the footer's state and the bypass still come from the gate counts. The bypass sheet's row draws the plan check run as everywhere else; a running or
failed SQL review run, which the sheet's warnings count, shows on its own line beside it. The issue page has no strip: schema and data change
issues redirect to the plan page (`issueDetailRedirectLoader`), so the issue page shows a change's
checks only when that redirect fails.

**D11 · The collapsed Changes line follows the row.** It reads the display summary from the run's
results when loaded, the counts otherwise: "P0 n, P1 n", "No findings", "Checks couldn't run" or
"SQL review isn't available", and nothing while running. "N passed" goes.

## States

The row, drawer and strip for each state the prototype shows, plus the two it does not.

| State | Checks row | Drawer | Strip under the SQL |
| --- | --- | --- | --- |
| One database, P1 and an estimate (the issue) | P1 1 | the database, its P1 | 1,204 rows on app_prod |
| One database, clean | No findings | "No findings on 1 database", open | 14 rows on app_prod |
| 40 databases, 3 with a P0 and 8 with a P1 | P0 3 · P1 8 | filters; 11 databases; "No findings on 29 databases", folded | up to 1,463 rows on … · 40 databases |
| 40 databases, clean | No findings | "No findings on 40 databases", folded | up to 12 rows on … · 40 databases |
| Before creation, P1 | P1 1 | as after creation | 1,204 rows on app_prod |
| Before creation, clean | No findings | as after creation | 14 rows on app_prod |
| Before creation, not run | No checks | not reachable | none |
| Clean, estimate incomplete | No findings | "No findings on 1 database" | Incomplete · 14 rows on app_prod |
| Engine without SQL review | SQL review isn't available for ClickHouse | "SQL review isn't available on 1 database" | none |
| Run failed | Couldn't run: \<error\> | one card with the error | none |
| Queued or running | Running | empty: the run has no results yet | none |
| gh-ost dry run succeeded | as without it | its database clean | unchanged |
| Syntax error | P0 1 | the database, its syntax error | Not estimated · Syntax error · Go to line (after creation) |

The Review section's rows, where the checks sit there:

| Reviewer | State | Icon | Text | Holds the rollout |
| --- | --- | --- | --- | --- |
| Review run | P0, with or without P1 | red alert | P0 n · P1 n | yes |
| Review run | P1 only | amber alert | P1 n | yes: an open thread |
| Review run | clean | green check | No findings | no |
| Rule-based SQL review | P0, with or without P1 | red alert | P0 n · P1 n | yes |
| Rule-based SQL review | P1 only | amber alert | P1 n | no |
| Rule-based SQL review | clean | green check | No findings | no |
| Rule-based SQL review | no database reviewed | slashed circle | Not available for ClickHouse | no |
| gh-ost dry run | failed on n databases | red alert | P0 n | yes |
| gh-ost dry run | succeeded | green check | Passed | no |
| Any | run failed or running | as today | as today | as today |

## Model

Three facts carry every surface; each is computed once and read by its surfaces.

- **Classification** (D2): one function from a result to its class.
- **Display summary**: from a run, or the counts when there is none, one of no run, running
  (queued included), stopped (with the error), or done with P0 and P1 counts, the databases with findings, clean and
  not reviewed. The row, the drawer and the collapsed Changes line read it.
- **Estimate summary**: the existing `affectedRowsSummary`, fed the plan check run or the draft
  results the transform built.

Invariants:

1. No surface shows a count of passes.
2. An estimate never counts in Checks; the only report result Checks shows is an ERROR.
3. A result's title is never read to decide anything.
4. The strip shows only for SQL its results describe.
5. Which results block the rollout, and the counts the gates read, do not change.
6. A row's icon and counts say what its reviewer found; `holdsRollout` alone says whether it holds
   the rollout.

## Scope

One PR: this doc, then the implementation.

1. **Server facts (D3).** The advise executor's unsupported result carries `code.Unsupported`, and
   `checkReleaseVersioned` adds it as an advice where it skips the SQL review. No proto change.
   Files: `backend/runner/plancheck/statement_advise_executor.go`,
   `backend/api/v1/release_service_check.go`.
   Tests: the executor's results for an engine without advise and one without a reviewer
   (CockroachDB), and `CheckRelease` on a supported and an unsupported engine.
2. **Classification and display summary (D2, D8, D9).** Files: `frontend/src/lib/plan/check.ts`.
   Tests: every class row; the summary from a run and from counts; the transform's estimate,
   incomplete and unsupported cases.
3. **Row and drawer (D1, D5, D6, D10).** Files: `PlanCheckSection.tsx` and its callers, which drop
   `trailingSummary`, pass the display summary and pass `PlanTargetDisplay` as `renderTarget`
   (the drawer's callers in `AutomatedReviewSection.tsx` and `PlanStatusAction.tsx` included);
   `ChecksGateRow` and `ReviewReadinessFooter.tsx`. Tests: every Checks row and drawer state
   above; the gate row and footer for a P1-only and an unsupported plan.
4. **Strip (D4).** Files: `PlanDetailStatementSection.tsx`, `PlanDetailDraftChecks.tsx`,
   `PlanDetailChangesBranch.tsx`, `AffectedRowsStrip.tsx`. Tests: the strip after creation with
   checks under the changes, before creation while editing, hidden after an edit or a target
   change, and without Rerun for draft results.
5. **Review section and collapsed lines (D7, D11).** Files: `planGates.ts`, `reviewLabels.ts`,
   `AutomatedReviewSection.tsx`, `ReviewGateLabel.tsx`, `PlanStatusAction.tsx`
   (`AutomatedReviewGateRow`), `PlanDetailDeployWaiting.tsx`, `phaseSummary.ts`, `ProjectPlanDetailPage.tsx`. Tests: every row of
   the Review section table, checking icon, text and `holdsRollout` together; the gate row for a
   P1 only, an unsupported row alone and beside a clean review, and all clean; the dot and the
   "Needs attention" count for a rule-based P1 alone, a rule-based P0, and an AI review P1; the Deploy waiting list's empty line; the collapsed lines.
6. **Strings** in all five locales under `frontend/src/locales/`; `common.success` and
   `plan.summary.n-passed` stay only where other pages use them.

## Not in this PR

- The plural in "1 changes · 1 databases".
- Which findings block the rollout, and the bypass sheet's acknowledgement rules.
- Re-titling or re-coding results stored before this change.
- A per-check count on `Plan` (D9).
- Databases a project's sample size leaves unchecked: they produce no result, and the row and the
  drawer say nothing of them, as today.
