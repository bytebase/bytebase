# State-based plans on the plan page

Status: implemented · 2026-11-30

A state-based (SDL) release sends one desired schema to many databases, and Bytebase generates
the SQL for each one when its task runs. The plan page showed that task as a plain log, with the
SQL three levels down. **A done state-based task shows the SQL Bytebase generated for its
database in an editor, as a normal task shows its statement, above the same spine a migration
task has. A failed task opens that spine at the statement that failed. The folded card reads as
other tasks' cards do. Changes shows the schema itself in the same editor.**

This builds on [release-plan-page.md](release-plan-page.md), which defines the page for
migration-based releases and leaves a state-based task showing "only its status in every state",
and on [bytebase-action-rollout-statements.md](bytebase-action-rollout-statements.md), which
defines how the deploy job reports the same rollout.

## Problem

Before this change, on `main` at `164f341403`, a rollout of one schema to six databases, where
three changed, one was already up to date and two failed, showed these problems.

- **The generated SQL is hard to find.** A normal task shows its statement in an editor at the
  top of the card (`DeployTaskBody.tsx`). A state-based task has no editor. Its SQL is inside
  the log, under the file's section and a "Command Execute" row, one statement per row.
- **A changed database and an unchanged one look the same when opened.** Both show the same
  log, and nothing says the unchanged one ran no statements.
- **The task is a plain log, not the release spine.** `TaskRunLogViewer.tsx` builds the spine only
  for a `VERSIONED` release. A state-based run gets the plain log under a section headed by the
  version alone, because the executor leaves the path out of the file marker
  (`runDeclarativeRelease` in `backend/runner/taskrun/database_migrate_executor.go`).
- **The failure shows twice, with the executor's words.** The error is in an alert and again in
  the failed row, which the release spine removed for migration tasks. The card reads "failed to
  execute declarative release: ERROR: …", since `parseReleaseFileError` strips only the
  migration prefix.
- **Changes hides the schema behind a button.** It shows one line, "Schema `schema/*.sql`
  20261127.175506", with "Open", which shows the file in a side sheet. A normal plan shows its
  statement in place.
- **A done task links to revisions it never wrote.** The card ends with "Revisions on
  `<database>`". A state-based run writes a changelog, with the schema after the change, and no
  revision.

## Goals

- **G1** A done task shows the SQL that ran on its database, where a normal task shows its
  statement.
- **G2** An opened task says when the database already matched the schema.
- **G3** A state-based task and a migration task share one log layout.
- **G4** The page and the deploy summary use the same words for the same facts.

### Non-goals

- **A preview of what a pending task will run.** The diff is computed inside the run
  (release-plan-page D4), so a pending task has no SQL to show and keeps showing its status. A
  preview belongs with the review preview, which is deferred.
- **Telling a changed database from an unchanged one on the folded card.** The card never reads
  the run's log (release-plan-page D3), and nothing else records what the diff generated. A done
  card reads "Done · 49ms", as other tasks' cards do.
- **Warnings or SQL review on the generated statements.**
- **Editing the generated SQL.** No product surveyed edits it in a web UI. The schema file in the
  repository is the place to change it.
- **Any new action.** Rerun, Skip and Cancel stay as they are (release-plan-page D6).

## Proposed approach

### From the research

The survey covered about 25 products that deploy a desired state. What transfers to this page:

| Other products | This page |
|---|---|
| The generated SQL is a named thing, shown again at deploy. Atlas titles it "Pre-planned SQL" or "SQL" | The "Statement" editor at the top of a done task, holding the generated SQL (S1) |
| "No changes" is an outcome of its own: Terraform's "Planned and Finished", Atlas Cloud's "No action", Atlantis's "N with no changes" | "Already up to date" in the opened task (S1, S2) |
| The error shows on the row that failed and once for the whole run (Terraform, CloudFormation) | The failed statement's row holds the error and the folded card repeats its first line. The alert, a third copy, goes (S2, S3) |
| An object-level before and after beside the SQL (Flyway's change report, PlanetScale's "Schema changes" tab) | Not on this page. Changes shows the schema and the task shows the SQL; the database's changelog keeps the diff |
| For many targets, a status table per target with the SQL one level down (CloudFormation StackSets, Atlas deployment sets) | Unchanged: one card per database, with the SQL inside the task |

No product groups targets by identical SQL. The deploy summary does, and
[Considered approaches](#considered-approaches) says why the page does not yet.

### The layout

```text
Folded cards
✓  bbdev / tenant_01   Done · 48.7ms
✕  bbdev / tenant_02   ERROR: could not create unique index "department_name_key" (SQLSTATE 23505)
✓  bbdev / tenant_04   Done · 49.2ms

Opened, changed
Statement
┌──────────────────────────────────────────────────────────────────────────────────┐
│ 1  ALTER TABLE public.department ADD COLUMN location text;                         │
│ 2  ALTER TABLE public.department ADD CONSTRAINT department_name_key UNIQUE (name); │
└──────────────────────────────────────────────────────────────────────────────────┘
Latest · Done · 3 days ago · dev@example.com · 48.7ms
▸ 20261127.175506  Applied  schema/*.sql                                        5ms
▸ Database Sync                                                                26ms

Opened, unchanged
Already up to date. The database matches the schema.
Latest · Done · 3 days ago · dev@example.com · 49.2ms
▸ 20261127.175506  Already up to date  schema/*.sql                             2ms
▸ Database Sync                                                                27ms

Opened, failed
Latest · Failed · 3 days ago · dev@example.com · 42.7ms
▾ 20261127.175506  Failed  schema/*.sql                                         6ms
    ✓ Compute Diff
    ✕ Command Execute (2)
        1  ALTER TABLE public.department ADD COLUMN location text;
        2  ERROR: could not create unique index "department_name_key" (SQLSTATE 23505)
           ALTER TABLE public.department ADD CONSTRAINT department_name_key UNIQUE (name);
▸ Database Sync                                                                25ms
```

### Decisions

**S1 · A done task shows the generated SQL in an editor.** It is the read-only editor a normal
task uses for its statement, in the same place, above the latest-run line. Its label is
"Statement", as on a normal task. It shows only when the latest run is done, so it always holds
the whole script.

- The text is the statements of the task's latest run, in the order they ran, read from the
  run's log. The log already holds each generated statement's text, so nothing new is stored.
  Each statement is trimmed, ended with a semicolon and put on its own line. After a retry, only
  the last attempt's statements show, since a retry runs every statement again.
- The editor and the log under it read the same log, with one request.
- A run that generated nothing shows one line in the editor's place: "Already up to date. The
  database matches the schema." It leads with the chip's and the deploy summary's words.
- A failed task has no editor. Its log stops at the statement that failed, so the editor could
  not hold the whole script. The task shows the log, opened at the failed row (S2).
- A task with no run has no editor, since nothing is generated yet.

**S2 · A state-based run uses the release spine.** Its one file is a file section like a
migration file's, with the rows it has today inside: Compute Diff, the transaction rows and one
row per generated statement. Database Sync stays a sibling section. The section is closed on a
done run, since the editor above it shows the SQL, and open on a failed run, at the failed row.

- The header carries the version, a status chip and the file's path as the release stores it
  (`schema/*.sql`), as the Changes rail and the deploy summary name it. The path opens the
  schema in the file viewer (release-plan-page D8). The viewer links a pattern path to no file
  at the commit, since a pattern names none.
- The chip reads "Applied", "Already up to date", "Failed", "Running" or "Canceled". A done run
  with no statement rows is "Already up to date".
- The separate error alert goes. A failed statement's row holds the error and opens to the
  statement, and a failed diff is the Compute Diff row's error. Any other error ends the spine
  with "Run failed", as for a migration task.
- There is no count line, no "already applied" fold and no "Will apply" list. Those describe a
  list of files, and a state-based release has one file and no stored state.
- Below 640 px the path and the duration take a second line. The version is long, and on one
  line it leaves the path no room.
- The layout comes with the run's log, so the run history sheet and the database's changelog
  detail page show it too.

**S3 · The folded card reads as other tasks' cards do.** Only the failed line changes.

| Task | Card |
|---|---|
| Done | "Done · 48.7ms", changed or not |
| Failed | The error's first line, without "failed to execute declarative release:", as a migration task's drops its file prefix |
| Not started, running, skipped, canceled | As release-plan-page's table has them for a declarative release |

**S4 · A state-based task has no Revisions link.** The link stays on migration tasks, whose
files write revisions. A state-based task ends with its log, as a normal task does.

**S5 · Changes shows the schema in a read-only editor.** Under the "Schema", path and version
line sits the editor a normal plan shows its statement in, holding the release's one file. It
replaces "Open": a state-based release has one file, so there is nothing to choose.

- "Schema" is a field label like "Targets" above it, with the path and the version beside it.
- The editor has a normal plan's bounds, 120 to 600 px, and at most 320 px below 640 px wide. It
  starts at the height its lines need, so the page under it does not move when it draws.
- When the file is too large for the page's preview, the line under the editor reads "This
  schema is too large to show in full." with "Open full schema", which shows the whole file in
  the viewer.
- The viewer stays reachable from each task's file path in Deploy.

**S6 · One set of words.** The first three are the deploy summary's words too. The last is a
normal task's.

| Fact | Word |
|---|---|
| The workflow | State-based |
| The file | The release's path, such as `schema/*.sql` |
| A database with nothing to run | Already up to date |
| The SQL a task ran | Statement |

### What is stored

Nothing new. The generated SQL stays where it is today, in the run's log, one row per statement,
and the page reads it from there. A run from before this change reads the same way.

### What changes in the release plan page design

- "A declarative release has no list, so its task shows only its status in every state" holds
  for a task that has not run. A run follows S1 and S2.
- The folded card's Failed row also drops the declarative prefix (S3).
- The Revisions link is for migration tasks. A state-based task has none (S4).

### In the code

No backend or API change.

- `frontend/src/components/task-run-log`: `buildReleaseSpine` in `model.ts` takes a declarative
  release, `generatedSqlOf` reads a run's SQL from its log, and
  `parseDeclarativeReleaseError` drops the executor's prefix. `ReleaseSpineView.tsx` and
  `TaskRunLogViewer.tsx` draw the layout, and `useTaskRunLogData.ts` shares one request for a
  run's log between its readers.
- `frontend/src/routes/project/plan-detail/components/deploy`: `DeployTaskGeneratedSql.tsx` is
  the editor, `DeployTaskBody.tsx` places it and keeps the Revisions link to migration tasks,
  and `foldedTaskDescription.ts` drops the prefix on the failed card.
- `frontend/src/routes/project/plan-detail/components/changes`: `ReleaseChangesRail.tsx` shows
  the schema.

### Testing

- The editor's text for a done run and for a run with no statements, and no editor for a failed
  run or a task with no run.
- The folded description of a failed state-based task, without the prefix.
- The spine for a state-based run: changed, unchanged, a failed statement, a failed diff, and an
  error outside the file.
- Changes shows the schema's text with no button, and "Open full schema" for a schema cut to a
  preview.
- A state-based task has no Revisions link, and a migration task keeps it.
- The editor and the log share one request for a finished run, and a request a running run
  started does not answer for its finished log.

These are unit tests beside each file. No browser test covers a state-based release yet.

## Considered approaches

- **Leave the SQL in the log rows only.** The first draft did, to avoid showing it twice. It is
  three levels down there, and a normal task already shows its statement both in the editor and
  in the log.
- **Save the generated SQL as a sheet, as a normal plan saves its statement.** A failed task
  would then show the whole script, including the statements that never ran, and equal scripts
  would share one stored copy. It is the most work, and after a failure the reader needs the
  failed statement and its error, which the log has. A rerun generates a fresh script anyway.
- **Say "2 statements" or "Already up to date" on the folded card.** It needs either a count
  stored on each run's result, a new field, or a log request per card, which release-plan-page D3
  rules out. Other tasks' cards say "Done", and the opened task carries the difference.
- **Show the editor on a failed task, with the statements that ran.** "Statement" would then
  label a partial script, and a notice about the cut cannot say how many statements are
  missing. The log already opens at the failed statement and its error.
- **Group the stage's tasks by script, as the deploy summary does.** The summary letters each
  distinct script and names the databases that ran it. The page would need each run's script
  identity without reading every log, for migration tasks too, since the summary letters both.
  Not in this change.
- **Split the stage's Done chip into changed and already up to date.** The chips filter by task
  status, which every kind of stage shares.
- **Keep "Open" beside the inline schema.** It would show the same text in a side sheet, which
  stays reachable from each task's file path in Deploy.
- **Label the editor "Generated SQL".** It says the SQL was computed, not written. "Statement"
  is the label a normal task already uses for the same editor in the same place.
- **Link a done task to the database's changelog.** The link lands on the changelog list, not
  on this run's entry, and the page already shows the schema and the SQL that ran.
- **Show the preview on a pending task.** See Non-goals.

## Open items

- **The run diffs against the last synced schema, not the live database.** In testing, a column
  added by hand and not yet synced made the generated `ALTER` fail with "already exists". This
  is the run's behavior, not the page's, and needs its own decision.
- **"Declarative" elsewhere in the console.** The revision and release file types still read
  "Declarative". Renaming them is a separate copy change, as release-plan-page notes.

## Reference

- Atlas: [schema plan](https://atlasgo.io/declarative/plan),
  [schema apply](https://atlasgo.io/declarative/apply),
  [apply summary template](https://github.com/ariga/atlas-action/blob/master/atlasaction/comments/schema-apply.tmpl),
  [deployments](https://atlasgo.io/cloud/deployment)
- PlanetScale: [deploy requests](https://planetscale.com/docs/vitess/schema-changes/deploy-requests)
- Redgate Flyway: [change reports for state-based deployments](https://www.red-gate.com/blog/change-reports-are-now-available-for-state-based-deployments)
- HCP Terraform: [run states](https://developer.hashicorp.com/terraform/cloud-docs/run/states)
- AWS CloudFormation: [StackSets concepts](https://docs.aws.amazon.com/AWSCloudFormation/latest/UserGuide/stacksets-concepts.html)
- Atlantis: [multi-project plan footer](https://raw.githubusercontent.com/runatlantis/atlantis/main/server/events/templates/multi_project_plan_footer.tmpl)
