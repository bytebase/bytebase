# Pre-PR Checklist

Run through every section below before creating a pull request. Each section has a
skip condition — check it first to avoid unnecessary work.

## 1. Determine What Changed

Fetch main with an explicit destination so `origin/main` exists even in checkouts
without remote-tracking refs. Continue with the diff only after the fetch succeeds.

```bash
git fetch origin +refs/heads/main:refs/remotes/origin/main
git diff origin/main...HEAD --stat
git diff origin/main...HEAD
```

Use the diff output to decide which sections below apply.

## 2. Breaking Change Check

**Skip if:** diff only touches test files, docs, or comments.

A change is breaking if something we offer customers stops working after the upgrade, even
if they can fix it by changing a setting, a script or an integration. What we offer is
what is in the customer docs, the console, the API reference or the command line.

The upgrade itself counts too: a change is breaking if the new server cannot start, or if
old replicas fail during a rolling upgrade.

For a bug fix, look at what stops working:

- **Only the wrong behavior:** not breaking. That includes a request in a form that was
  never offered, even if its goal is legitimate. Example: activating access that nobody
  approved.
- **Also something used as offered, even by only some customers:** breaking. Example:
  connections with certificate checks turned on fail, because the checks now run.

Breaking changes usually sit in these places. A match is a reason to apply the test, not
its answer.

| # | Category | What to look for |
|---|----------|-----------------|
| 1 | API | Removed/renamed endpoints, changed request/response formats, removed query params |
| 2 | Database schema | Dropped columns/tables, non-backward-compatible migrations |
| 3 | Proto | Removed/renamed fields, changed field numbers/types, removed RPCs |
| 4 | Configuration | Removed flags, changed defaults, renamed env vars |
| 5 | Behavior | Changed default values, altered workflows, modified permission logic |
| 6 | Webhooks/events | Renamed/removed events, changed payload formats |
| 7 | UI workflows | Redesigned user-facing flows that change how users perform existing tasks |
| 8 | Composite-PK migration | Adding a composite PK to an EXISTING table, or changing the PK columns of an existing table. Does NOT apply to: new queries (those are bugs — block via section 3), or new tables with composite PKs (those are additive). |

**If the change is breaking:**
- Add `--label breaking` to the `gh pr create` command
- Include a `## Breaking Changes` section in the PR body that says what stops working and
  what customers must do before, during or after the upgrade

**If it is not breaking but something that used to succeed now fails,** leave out the label
and say in the PR body what fails and what to do instead.

**NOT breaking on their own** (no label, unless something else in the PR is breaking):
- A new method/query on a composite-PK table (even if buggy — block via section 3 instead)
- A new table added via migration (even with composite PK — it's additive)
- A bug fix that adds missing PK columns to an existing query (it restores correctness)

## 3. Composite-PK Query Safety

**Skip if:** diff does not touch `backend/store/`, `backend/migrator/`, or `backend/tests/`.
The CEL-to-SQL filter builders live in `backend/store/`, so a filter change is in
scope; the collision tests in `backend/tests/` read the metadata DB raw and are too.

Composite primary keys (e.g., `(project, id)`) mean that `id` alone is NOT unique.
Filtering by `id` without `project` causes cross-project data corruption — the exact
bug class behind BYT-9259 (customer data loss from silent task re-execution).

### Step 3a: Identify composite-PK tables in the diff

Read `backend/migrator/migration/LATEST.sql` and find every table with a multi-column
`PRIMARY KEY`. The known project-scoped set (as of August 2026) includes:

- `plan (project, id)`
- `plan_check_run (project, id)`
- `plan_webhook_delivery (project, plan_id)`
- `issue (project, id)`
- `review_run (project, issue_id)`
- `task (project, id)`
- `task_run (project, id)`
- `db_group (project, resource_id)`
- `release (project, train, iteration)`
- `sheet_blob_ref (project, sha256)`

`task_run_log` deliberately has no primary key (rows are never updated; entries for one
task run can share a `created_at` microsecond — BYT-10035), but it is equally
project-scoped: every predicate on it must include `project` alongside
`task_run_id`.

`email_verification_code (email, purpose)` and `login_attempt (identity, kind)`
are composite-PK but not project-scoped: the email/identity column is itself the
scope. Their store methods must still predicate on the full PK; collision
coverage is table-specific (`TestCollision_LoginAttempt` in `backend/tests/`)
rather than via the shared project fixture.

Always verify against LATEST.sql — tables may have been added since this list was
last updated. Cross-reference with the tables your diff touches.

### Step 3b: Verify predicates

For every query in the diff that touches a composite-PK table, verify:

- Every `WHERE`, `JOIN ... ON`, `DELETE ... USING`, and `UPDATE ... FROM`
  predicate includes every project/tenant scope column
- Each row is identified by either the full primary key or a full declared
  non-partial UNIQUE key containing the same scope columns
- Any alternate unique key is verified against `LATEST.sql`

**Red flag patterns:** `WHERE id = ?` or `WHERE plan_id = ?` without
`AND project = ?` on any of these tables.

**STOP — do not proceed to PR creation if any predicate is missing a required
scope or key column.**
This is the exact bug pattern that caused BYT-9259. Fix the query first.

### Step 3c: Verify collision test coverage

If the diff adds or modifies a store method that touches a composite-PK table:

1. Check that existing coverage exercises the changed behavior. Follow the root
   [test-placement policy](../AGENTS.md#test-placement): query isolation belongs
   in `backend/store`; runner, rollout, and audit behavior belongs in `backend/tests`.
   Store tests must create colliding keys in distinct scopes, assert the intended
   target effect, and prove the other scope is unchanged. Add or extend coverage
   when the existing test does not exercise the changed method or path.
2. For server-backed collision tests, use `setupCollidingProjects` and `assertProjectUnchanged` from
   `backend/tests/collision_helper_test.go`. The shared snapshot covers `plan`,
   `issue`, `task`, `task_run`, `plan_check_run`, `task_run_log`, `db_group`,
   `release`, and `sheet_blob_ref` (public APIs where one exists). `plan_webhook_delivery`
   has no public read API and uses a table-specific raw metadata-DB read; its rows are claimed
   asynchronously after rollout completion, so raw-read tests must stabilize the
   row set before snapshotting and compare the table separately —
   `assertProjectUnchanged` does not compare `PlanWebhookDeliveries`. See
   `backend/tests/README.md` for the pattern. `sheet_blob_ref` is also read raw
   (no public API) but written synchronously, so `assertProjectUnchanged`
   compares it directly. For methods touching any future
   table outside that set, add table-specific assertions inline — or extend the
   shared helper first
3. If your test needs project B rolled out (to create task/task_run/plan_check_run
   rows that could collide with project A's), call `fixture.completeRolloutB(ctx, t, ctl)`
   — this is the ONLY supported rollout path and it proves `task` and `task_run`
   id collisions automatically. (Plan-check-run id collision is NOT proven —
   the v1 API uses a UID-less name for PCRs, so the collision can't be observed
   from public gRPC. The PCR claim test is belt-and-suspenders coverage; the
   load-bearing regression lock is the task_run claim test.) Do NOT hand-roll
   `CreateRollout` + `waitRollout` — the collision invariant must not be a
   per-test responsibility. Tests that need a second colliding rollout pair
   (e.g. `task_run_log` or `plan_webhook_delivery` writers) use
   `createPlanIssueRollout` for both projects and assert the second pair's
   plan/task-run UIDs collide explicitly
4. If testing delete cascades across projects where both projects share an
   instance, also consider adding a variant using `setupCollidingProjectsSeparateInstances`
   to catch cross-project over-delete bugs that shared-instance tests cannot detect
5. **Every cross-project / isolation test must have a positive precondition.**
   `assert(rows belong to project A)` is vacuously true when the list is
   empty. Add `Greater(len, 0, ...)` for the list under test before iterating
   so that an over-filtering regression cannot pass silently.

If the diff adds a NEW composite-PK table via migration:

1. Add collision test coverage for every store method touching the new table
2. Update the table list in step 3a above

**STOP — do not proceed to PR creation until collision tests exist for every new or
modified store method on a composite-PK table.** Write the tests before continuing.

### Step 3d: Run collision tests

Only run after steps 3b and 3c are resolved.

Run the store suite and the existing API collision suite. Run the full store
suite because isolation tests also use behavior-specific names rather than a
shared `TestCollision` prefix.

```bash
go test -v -count=1 ./backend/store/ -timeout 5m
go test -v -count=1 ./backend/tests/ -run "^(TestClaim|TestCollision)" -timeout 5m
```

All must pass before proceeding.

### Step 3e: Doc-code drift check

**Skip if:** the diff didn't remove or rename any exported symbol or any
documented helper.

If you removed `Server.StoreForTest()`, renamed `assertFooCollide`, etc.,
grep for stale references that would now lie to the reader:

```bash
rg -n --hidden -F 'OldSymbolName' AGENTS.md CLAUDE.md docs backend frontend .claude --glob '*.md'
```

For each match, either delete the prose or update it to reference the
current API. AGENTS.md and `docs/pre-pr-checklist.md` are the highest-leak
spots — they document what helpers exist and what guarantees they make.
Stale references don't break the build but they actively mislead future
contributors and AI agents that read these docs at session start.

## 4. Pagination Ordering

**Skip if:** the diff does not add or modify a paginated list query in `backend/store/`.

Every offset-paginated list must sort on a total order, or its pages skip and
repeat rows. Nothing checks this statically — this step is the gate. Read the
canonical
[pagination ordering](../backend/store/AGENTS.md#pagination-ordering) rules, then
for each paginated list in the diff:

- Open `LATEST.sql` and confirm the tiebreak is a primary key or a **non-partial**
  unique key, that it is `NOT NULL`, and that every column of a composite key is
  named
- Confirm no join in the query can duplicate a row, which would break the
  tiebreak's uniqueness in the result even though it holds in the table
- Confirm a caller-supplied `order_by` still leaves the tiebreak appended
- `EXPLAIN` the new clause against the query's real predicate shape and add a
  migration if the tiebreak pushed it off an index

**STOP — do not proceed to PR creation if a tiebreak is not provably unique under
the query's own scope.**

## 5. Transaction Lock Ordering

**Skip if:** the diff does not add or modify a transaction in `backend/store/`.

Read the canonical [store row-lock ordering](../backend/store/AGENTS.md#transaction-row-lock-ordering), then inspect every explicit and implicit lock in the changed transaction:

- Transaction-scoped advisory locks are acquired before row locks
- Existing related rows are locked child-to-parent
- Batches are locked in full primary-key order
- `nextProjectID` is called only after required existing-child locks
- `nextProjectID` locks the project and requires it to be active before allocation;
  missing or deleted projects reject creation
- `UPDATE`, `DELETE`, foreign-key checks, and conflicting upserts are included in the ordering analysis

If the transaction coordinates multiple rows or tables, add focused regression
tests for credible ordinary contention paths and assert terminal outcomes.

**STOP — do not proceed to PR creation if the transaction conflicts with the
documented order or lacks required regression coverage.**

## 6. Image Compatibility Window

**Skip if:** diff does not touch server version metadata, actuator compatibility
metadata, or `bytebase-action` version/compatibility logic.

Verify the diff preserves the compatibility windows:

- Cloud supports `bytebase-action` versions from the last 7 days.
- Self-hosted supports `bytebase-action` versions from the last 2 minor releases.

If the diff changes, narrows, or may break the compatibility window, call out
the policy change, compatibility impact, and validation plan in the PR
description.

## 7. Lint and Format Gate

**Skip if:** no code changes (docs-only PR).

Complete the applicable [root verification gates](../AGENTS.md#verification)
for Go, frontend, and proto changes. Use that section as the command source of
truth.

## 8. Test Gate

**Skip if:** no code changes.

Confirm the root verification gates covered every changed package and affected
behavior. For composite-key changes, also complete section 3d; for contention
changes, complete section 5. New migrations require updating `TestLatestVersion`.

For a change to what an MCP client reads, also complete
[Test MCP changes in an AI tool](agents/mcp-testing.md).

## 9. Final Verification

Before running `gh pr create`:

- [ ] All checks above passed or were correctly skipped
- [ ] PR description clearly describes what changed and why
- [ ] Breaking changes are labeled and documented (if applicable)
- [ ] Diff, commit messages, and PR text contain no [customer information](../AGENTS.md#customer-information)
- [ ] No unrelated files are staged
