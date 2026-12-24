# Task run log: bounded size and retention

Status: implemented · 2026-12-23

A migration writes two `task_run_log` rows per SQL statement, with no limit, and keeps them until
the project or instance is deleted. One script of a million short statements leaves about 500 MB of
log.

**Fast statements are logged in groups, so the log grows with run time instead of statement count.
A retention period deletes the statement and transaction entries of finished runs. Bytebase Cloud
uses 90 days for every workspace. A self-hosted workspace sets its own, and keeps logs forever by
default. The log stays in PostgreSQL.**

## Problem

Checked on `main` at `99eacd2a06`.

Each statement writes a `COMMAND_EXECUTE` row before it runs and a `COMMAND_RESPONSE` row after.
Each row is its own INSERT and commit, and the migration waits for it. The UI accepts SQL files up
to 100 MB, so a million short statements fit in one sheet.

Measured on a local metadata database with synthetic rows, on a busy machine:

| Statements | Rows | Table and index | API response | Read time |
|---|---|---|---|---|
| 10,000 | 20,000 | 5 MB | 1 MB | 0.2 s |
| 100,000 | 200,000 | 52 MB | 10 MB | 1.7 s |
| 1,000,000 | 2,000,000 | 518 MB | 104 MB | 24 s |

- **Writing is slow.** 2,000 single inserts took 1.0 to 3.3 s. Extrapolated to a million
  statements, the migration spends 17 to 55 minutes waiting on its log.
- **Reading is heavy.** `GetTaskRunLog` has no paging. At a million statements, one request holds
  about 1.3 GB of server memory. An open log view reloads the whole log while the task runs,
  waiting 5 s between loads.
- **Nothing expires**, and an administrator has no way to change that.

### Which engines

- **Mostly limited:** MySQL, MariaDB, TiDB and OceanBase send a script above 200 statements or
  2 MiB whole and log it as one command. MySQL and MariaDB scripts that use `DELIMITER` are still
  split. BigQuery always sends the whole script.
- **Not limited:** PostgreSQL, CockroachDB, Redshift, Oracle, Snowflake, ClickHouse, Doris,
  StarRocks, Trino, Hive, Databricks and others.
- **SQL Server** logs per `GO` batch, so `GO 1000000` also writes 2 million rows.

### Who reads the log

| Reader | What it needs | When |
|---|---|---|
| Log viewer | Every entry | During the run and any time after |
| `PreviewTaskRunRollback` | The backup tables in `PRIOR_BACKUP_END`, stored nowhere else | Any time after |
| `DatabaseChangelogDetailPage.tsx` | Whether a `DATABASE_SYNC` entry succeeded, to show the schema snapshot | Any time after |
| `bytebase-action rollout` | Commands, row counts and errors | When the job ends |

Rollback and the changelog page use the log as data, so old logs cannot be deleted whole.

## Goals

- **G1** A file of fast statements writes hundreds or a few thousand rows, whatever its statement
  count. Declarative releases are not covered (rule 6).
- **G2** A failed, slow or hung statement is identified as precisely as it is today. That is the
  exact statement where the driver logs each one, and the whole script or `GO` batch where it logs
  that as one command.
- **G3** A file of up to 200 statements still gets one entry per statement.
- **G4** An administrator can have old statement entries deleted, without breaking rollback or the
  changelog page. Nothing is deleted unless they ask for it.
- **G5** Execution does not change, and a logging failure still never fails a migration.

## Part 1: Group fast statements

The change is in `executeLogger` (`backend/plugin/db/drivers/execute.go`), which every engine's
statements pass through.

### Rules

Here a file is one sheet, or one file of a release. Each has its own `executeLogger`.

1. **Fast statements are held back**, for up to 10 s (rule 5). The drivers report statements one at a
   time, so the logger does not know up front how many a file has.
2. **They are written one by one while the file has run at most 200 statements, and as one group
   after that.** A longer file is therefore grouped from its first statement, unless it runs fewer
   than about 20 statements per second. Each retry starts the count again. A group is one
   `COMMAND_EXECUTE` and `COMMAND_RESPONSE` pair. Its range runs from the first statement's start to
   the last one's end, its times do the same, and `affectedRows` is the sum. `allAffectedRows` is
   empty, and `groupedStatements` says how many statements the group holds.
3. **A statement that takes 1 s or longer gets its own pair.** A one-second ticker notices it while
   it is still running, writes what is held back, then writes the statement's `COMMAND_EXECUTE`. A
   hung statement therefore shows in the live log within about 2 s.
4. **A failed statement gets its own pair**, written after the ones held back.
5. **Held-back statements are written** 10 s after the first of them started, before any other entry
   from the logger (transaction control or retry), and when `Driver.Execute` returns.
6. **Statements logged as text are never grouped.** This is `LogCommandStatement`, used by
   declarative releases, where there is no range to merge.

### Resulting size

Calculated for one file of a million fast statements at today's 260 bytes per row:

| Run time | Today | Grouped |
|---|---|---|
| 17 minutes | 2 million rows, 518 MB | about 200 rows, 0.1 MB |
| 10 hours | 2 million rows, 518 MB | about 7,200 rows, 2 MB |

A file, or each retry of one, can add up to 400 rows for statements written one by one. No file
writes more than it does today.

Slow statements are bounded by time instead. Each takes at least 1 s and can split one group, so
they add at most 4 rows per second of run time.

### Why 10 s and 1 s

Both numbers are constants in the code, not settings. They are judgment calls backed by similar
tools, not by measurements of real migrations.

| Number | Similar tools |
|---|---|
| Group interval, 10 s | [Terraform][tf] "Still creating..." and [PostgreSQL][pg] startup progress: 10 s. [pt-online-schema-change][ptosc]: 30 s. [gh-ost][ghost]: every update for the first minute, up to every 30 s on long runs. [syslog][syslog] "last message repeated": 30 s, then 2 min, then 10 min. |
| Slow statement, 1 s | [MongoDB][mongo] slow operations: 100 ms. [Oracle][oracle] long operations: 6 s. [MySQL][mysql] slow query log: 10 s. |

They also match [known limits of human attention][nng]: a delay over 1 s interrupts a train of
thought, and over 10 s loses attention.

The slow threshold matters more than the interval. Calculated for a million statements that
typically take 10 ms, with some slow ones, over about 8.6 hours. The statement times are made up
(log-normal, sigma 1.5):

| Own entry at | Group every 10 s | Group every 30 s |
|---|---|---|
| 100 ms | 63 MB | 63 MB |
| 500 ms | 5.4 MB | 4.8 MB |
| **1 s** | **2.5 MB** | 1.5 MB |
| 10 s | 1.7 MB | 0.6 MB |

Below about 500 ms the log grows quickly. Above 1 s it shrinks little, slow statements disappear
into groups, and a hung statement takes longer to appear.

[tf]: https://github.com/hashicorp/terraform/blob/main/internal/command/views/hook_ui.go
[pg]: https://github.com/postgres/postgres/blob/REL_17_STABLE/src/backend/utils/misc/postgresql.conf.sample
[ptosc]: https://github.com/percona/percona-toolkit/blob/3.x/bin/pt-online-schema-change
[ghost]: https://github.com/github/gh-ost/blob/master/go/logic/migrator.go
[syslog]: https://github.com/freebsd/freebsd-src/blob/main/usr.sbin/syslogd/syslogd.c
[mongo]: https://www.mongodb.com/docs/ops-manager/v6.0/performance-advisor/slow-query-threshold
[oracle]: https://docs.oracle.com/en/database/oracle/oracle-database/19/refrn/V-SESSION_LONGOPS.html
[mysql]: https://dev.mysql.com/doc/refman/8.4/en/slow-query-log.html
[nng]: https://www.nngroup.com/articles/website-response-times/

### Implementation notes

- **Entry times.** `ExecuteOptions.log` stamps `time.Now()` when it writes. A group needs its real
  start and end times passed in, or every group shows a duration of about zero.
- **Entry order.** Entries are read in `created_at` order, and the API attaches each response to the
  latest entry still waiting for one. Grouping makes neighboring entries share a microsecond, and
  `ctid` does not reliably break the tie: with five runs logging at once, 100 of 5,000 tied pairs
  were read back in the wrong order. A swap would put a statement's error on the group before it.
  The logger therefore makes each entry at least 1 µs later than its previous one, after rounding to
  microseconds. The same test then had no swaps.
- **Locking.** The ticker runs on its own goroutine, so a mutex guards the logger. The ticker stops
  before `Execute` returns.
- **Final write.** `Driver.Execute` writes what is held back in a `defer`. Auto-commit mode has no
  closing event that would do it. The log uses the task's context, not the driver context that a
  user's cancel ends, so a canceled run keeps its last statements. A server shutdown ends the task's
  context too, so log writes do not follow its cancellation. The server waits at most 10 s for them.
- **Ranges** are positions in the original sheet, after `directiveShift`. `GO <count>` repeats one
  range, so a group's range may not grow. PostgreSQL runs statements such as
  `CREATE INDEX CONCURRENTLY` after the transaction, so a group's range can cover one that has not
  run yet. That statement still has its own later entry or group.

### What changes for users

- In a file of more than 200 statements, fast statements have no separate time or row count.
- The live log can be about 10 s behind while fast statements run, in a short file too.
- A server crash loses the statements held back, so about 10 s of log. In auto-commit mode those
  statements are already committed, so someone resuming the script by hand must check the database
  for where it stopped, not only the log.
- The log viewer shows a group as one row with its number of statements and the first line of SQL.
  Opening the row draws at most the first 100,000 characters, because a group can hold megabytes.
  Copy takes all of it. `bytebase-action` counts the statements in a group, so its counts and
  positions stay those of the script. It lists the commands that hold the first 100 statements of
  each file, which can be a single group.

## Part 2: Retention

### What is deleted

On a self-hosted server, nothing until a workspace sets a retention period. With one, once a `DONE`,
`FAILED` or `CANCELED` run is older than the period, its `COMMAND_EXECUTE`, `COMMAND_RESPONSE` and
`TRANSACTION_CONTROL` rows are deleted. Without the statements, a `BEGIN` followed by a `COMMIT`
would look like an empty transaction.

| Kept | Why |
|---|---|
| Backup, sync, retry, release file, diff and gh-ost entries | Few per run, and rollback and the changelog page need them |
| The sheet, task run and changelog | They record what ran, when and with what result. The task run holds a failed run's error message |

The period applies to existing logs too, so setting it also clears large logs written before Part 1.
Failed runs are included, because a migration that keeps failing would otherwise add to the table
forever.

### Bytebase Cloud

The period is 90 days for every workspace, set in the code. All Cloud workspaces share a database
that Bytebase runs, so how long logs stay there is the operator's decision. The setting below is
hidden there, the API rejects changes to it, and the cleanup ignores any stored value.

90 days covers a full quarter, for a problem found some time after a rollout. The first cleanup also
clears existing logs older than that.

### Setting

On a self-hosted server, the workspace sets the period. Add `task_run_log_retention_days` (`int32`)
to `WorkspaceProfileSetting`, in the store and v1 protos:

| Value | Meaning |
|---|---|
| `0` or unset | Keep forever (the default) |
| `1` or more | Delete after that many days, for example `90` |

Negative values are rejected. The setting is in every plan, because it controls storage, not a
feature. It appears in **Settings > General** as "Keep forever" or a number of days, with a note that
deletion is permanent and also applies to existing logs.

### Deletion

`DataCleaner` gets one more hourly cleanup. The hourly cleanups move to their own goroutine, so that a
long one does not hold up stale run detection. The new one repeats these steps until it finds
nothing:

1. List up to 10,000 `DONE`, `FAILED` or `CANCELED` task runs that are older than their workspace's
   period, by `updated_at`, and have no `commandLogPurged` mark.
2. Take 20 of them at a time, check those conditions again, and lock them with
   `FOR UPDATE SKIP LOCKED`.
3. Delete their `COMMAND_EXECUTE`, `COMMAND_RESPONSE` and `TRANSACTION_CONTROL` rows.
4. Set `commandLogPurged` in each run's `payload`: true when rows were deleted, false when there were
   none, as for a gh-ost run.

**Steps 2 to 4 are one SQL statement**, so a run's rows and its mark always change together. An
interrupted cleanup loses at most the current 20 runs and starts them again later.

**Several replicas** can clean at the same time, because each skips the runs another has locked.

**Every batch reads the setting again**, so extending the period or choosing to keep logs
forever stops a cleanup in progress.

**Why 20 runs.** One run can have millions of rows, so a larger number could hold a transaction open
for minutes. In a test, one run of 2 million rows took 3 to 8 s.

**Why list first.** No index finds the expired runs, so looking for them reads all of `task_run`.
Doing that for every 20 runs made each batch slower than the one before. With the list, a first
cleanup of a million small runs took 69 s at a steady rate, and an hourly one with nothing to do
0.25 s.

Setting the mark must not change `updated_at`, which the API returns as the run's update time. No
schema migration is needed, because the mark is a new field in `TaskRunPayload`.

PostgreSQL reuses the freed space but does not return it to the disk. An operator who needs the disk
back runs `VACUUM FULL task_run_log` in a maintenance window, because it locks the table.

### Reading a cleaned log

`TaskRunLog` in the v1 API gets an output-only `commands_purged` field, set from
`commandLogPurged`. Without it, an old run would look as if it ran nothing.

- **Log viewer:** shows an alert above the remaining entries, if any: "This log has expired", and that
  the executed statements were permanently deleted. It appears wherever a task run's log does.
- **`bytebase-action rollout`:** a job run again on an old rollout reads old logs. It reports a
  cleaned run by status only, as it already does when a log cannot be read, instead of reporting
  that no commands ran.

## Rollout

The two parts are independent and can ship in either order or together. Part 1 comes first because
it fixes the slow migrations and heavy reads, and needs no API change. Upgrading a self-hosted
server deletes nothing, because retention is off until an administrator sets it. On Bytebase Cloud,
the first cleanup after the upgrade deletes the entries older than 90 days.

## Alternatives

| Alternative | Why not |
|---|---|
| Letting Cloud workspaces choose the period | Logs are kept forever by default, so most workspaces would never clean up a database they do not run. |
| Local files | The Helm chart has persistence off by default, so logs would disappear with the pod. With several replicas, the one serving the page may not have the file. |
| Object storage | Every self-hosted customer would need a bucket, for about 2 MB of log on a 10-hour run of fast statements. |
| Only batching the inserts | Faster to write, but still 2 million rows to store and read. |
| Sending the whole script on every engine | It changes PostgreSQL's auto-commit behavior, and not every engine accepts many statements in one call. |
| Packing every statement into compressed chunks | About 2.3 MB per million statements on made-up data, but the API and viewer would need paging, and nobody has asked for timing per fast statement. |
| Memory during the run, a summary at the end | A crash loses the log when it is needed most. |
| A group interval that grows with run time, as in gh-ost and syslog | At up to 30 s it saves about 1 MB on a 10-hour run, but a crash loses up to 30 s of log. |
| A total size limit, such as 500 MB, instead of a retention period | All workspaces share one table, so one workspace's size means adding up its rows, and the table's size on disk does not shrink after a delete. One large migration could also remove everyone else's recent logs. |
| A size limit per task run | Grouping already keeps a 10-hour file of fast statements at about 2 MB. A 10-hour run of slow statements can reach about 37 MB, but a hard limit would cut off the log of a run that is still going. |

### Possible later step: a progress record

Statements run in order, so the script already says what ran. One record per file, updated every
second, could hold the position, statements done, rows affected, the slowest statements and any
failure. Storage would be nearly constant, and the viewer could show "812,345 of 1,000,000". It
needs API and UI work, and Part 1 does not block it.

## Testing

**Grouping**, in `backend/plugin/db/drivers` with a fake executor and a controlled clock:

- 200 statements produce one entry each, with their own times and row counts.
- 201 fast statements produce one group, with the correct total of affected rows.
- A failure after a group has its own entry with the exact range and error.
- A statement that does not return appears in the log while it is still running.
- A group's entries carry its real start and end times.
- Entry times always increase, even when the clock returns the same time twice.
- The 200 count starts again for each retry and each release file.
- A failing log write does not fail `Execute`.

**End to end**, in `backend/tests` against PostgreSQL: transaction mode, auto-commit mode, a lock
timeout retry and a multi-file release.

**Cleanup**, in `backend/store`:

- Only statement and transaction rows of old finished runs are deleted. `updated_at` does not change.
- More runs than one batch holds are all cleaned.
- A run that another cleanup has locked is skipped, and cleaned later.
- A run without such rows is marked, but not as purged.
- Two projects with the same task run ID: cleaning one leaves the other unchanged.
- With no period set, nothing is deleted.
- A period set in one workspace does not affect another.

**API**: in `backend/api/v1`, `commands_purged` is set only when entries were deleted. In
`backend/tests`, `PreviewTaskRunRollback` returns the same statement before and after a real run is
cleaned.

**`bytebase-action`**, in `action/result` and `action/command`: a cleaned run is reported by status
only, not as unchanged or as having run no commands. Counts and positions include every statement of
a group.

## Main files

- `backend/plugin/db/drivers/execute.go`, `backend/plugin/db/drivers/driver.go`,
  `backend/plugin/db/driver.go`
- `backend/runner/cleaner/data_cleaner.go`
- `backend/store/task_run_log.go`
- `backend/api/v1/rollout_service.go`, `backend/api/v1/rollout_service_converter.go`,
  `backend/api/v1/setting_service.go`, `backend/api/v1/setting_service_converter.go`
- `proto/store/store/setting.proto`, `proto/store/store/task_run.proto`,
  `proto/store/store/task_run_log.proto`,
  `proto/v1/v1/setting_service.proto`, `proto/v1/v1/rollout_service.proto`
- `action/command/rollout_result.go`, `action/result/result.go`
- `frontend/src/components/task-run-log/`, `frontend/src/routes/workspace/general/`
