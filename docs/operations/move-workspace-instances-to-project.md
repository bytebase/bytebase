# Move workspace instances into a project

This runbook moves existing Workspace Instances into Project Instances (`instances/{instance}` to `projects/{project}/instances/{instance}`) by rewriting the Bytebase metadata database while Bytebase is stopped.

Bytebase treats instance scope as immutable at runtime ([ADR-0002](../adr/0002-support-workspace-and-project-instances.md)). Use the [`move-workspace-instances-to-project`](../../scripts/move-workspace-instances-to-project) tool only for dedicated instances whose databases and workflow history belong to a single target project.

## Support boundary

Use this procedure only when all of the following hold:

- **Bytebase version is 3.23.0 through 3.24.x** (metadata schema versions `3.23.5` through `3.24.*` in `instance_change_history`; `3.24.0` and `3.24.1` are at schema `3.24.2`) running on an **external PostgreSQL metadata database** (`PG_URL` / `--pg`). The tool checks `instance_change_history` and refuses older or newer schema versions. A later minor release is added to the tool only after its stored payloads have been checked for new fields that hold instance names.
- **All Bytebase server replicas are stopped** for the duration of the migration. Running servers cache instances, databases, schemas, and IAM policies in memory and run background sync and review workers that would write workspace-scoped names concurrently.
- **Each moved instance is dedicated to one active non-default project.**
  - Moving an instance into `{project}` places `InstanceService` administration (`UpdateInstance`, `UpdateDataSource`, `DeleteInstance`) under `{project}`'s IAM policy rather than the workspace's: `roles/projectOwner`, `roles/workspaceAdmin`, `roles/workspaceDBA`, and custom roles granting `bb.instances.*` in `{project}` gain instance administration over the moved instance (`InstanceService` checks ignore database, schema, and table CEL conditions, so the tool warns if `{project}` binds one of those roles with a database, schema, or table condition).
  - Databases (`db`) and SQL Editor `query_history` rows on the moved instance may belong to the target project or sit in the workspace's default project (`default` or `default-{workspace}`). Rows in the default project are reassigned to `{project}` during the move. Reassigning default-project databases (including engine system or `bbdataarchive` backup databases) places them under `{project}`'s IAM, `MASKING_EXEMPTION`, `QUERY_DATA`, and JIT access policies, updates `resource.project_id` in workspace masking and approval rules, and lets them match `db_group` rules in `{project}`.
  - Databases or `query_history` rows in another non-default project, and any `plan`, `plan_check_run`, `issue_comment`, `task`, `access_grant`, or `PROJECT` IAM policy outside `{project}` (including in the default project), block the move. An archived or sync-excluded (`deleted = TRUE`) database row in another project does not block: Bytebase cannot transfer it, so the tool reassigns it to `{project}` with the instance and prints a warning.
- **IAM conditions compare `resource.database` with full names.** The tool parses each condition and rewrites an `instances/{instance}/...` string where `resource.database` is compared with it: `==`, `!=`, `in [...]`, and `startsWith(...)`. These are the forms the console (in 3.23 and 3.24) and the Terraform provider write. It then stops, reports where, and changes nothing if a condition:
  - **Still names the instance** in a string the tool did not rewrite. This covers `matches`, `contains` and `endsWith`, a string compared with another attribute, a prefix that stops at the instance, such as `startsWith("instances/{instance}")`, and a name already written as `projects/{project}/instances/{instance}/...`.
  - **May treat the instance's databases differently after the move.** The tool tests each `startsWith`, `endsWith` and `contains` on `resource.database` against the instance's databases under their old and new names. A different answer either way stops the move: `startsWith("instances/")` would stop matching, and `contains("{project}")` would start matching. Any other use of `resource.database`, such as `resource.database.matches(...)` or `resource.database.lowerAscii() == ...`, also stops the move, because the tool cannot evaluate it. This check applies where the condition governs those databases: the workspace IAM policy and the IAM policy of `{project}`.
  - **Would exceed 1 MiB once rewritten**, the longest condition the server reads.

  It checks the IAM policies of the instance's workspace and any `OPEN` role-grant requests. Already completed (`DONE` or `CANCELED`) role-grant requests are immutable history and never run again; when one holds a condition the tool cannot carry over, the tool leaves that condition unchanged and prints a warning.
- **One workspace per run.** Instances of different workspaces cannot be moved together; run the tool once per workspace.
- **No sample instances are included.** Sample instances (`test-sample-instance`, `prod-sample-instance`, and entries in `sample_instance_setup`) are managed by Bytebase's sample lifecycle and are rejected.
- **No active executions or pending group plans are in flight** on any moved instance (`PENDING`, `AVAILABLE`, or `RUNNING` task runs; `AVAILABLE` or `RUNNING` plan check runs and review runs; or unrolled-out `db_group` plans in `{project}` when databases are being reassigned into `{project}`).
- **Terraform `bytebase_database` limitation is acceptable.** The Bytebase Terraform provider validates `bytebase_database.name` against `^instances/{instance}/databases/{db}$`. After moving an instance into a project, every `bytebase_database` resource on that instance must be removed from Terraform configuration and state; existing per-database `environment`, `labels`, and `catalog` metadata remain intact in Bytebase and are managed through the UI or API rather than `bytebase_database`.

## What changes in the metadata database

### Rewritten columns and JSONB fields

| Table | Column / JSONB path | Rewrite |
| --- | --- | --- |
| `instance` | `project` | `NULL` → `{project}` |
| `db` | `project` | Reassigns rows on the moved instance to `{project}`: every row in the workspace default project, and archived rows in any other project |
| `db_schema` | `config.name` | `instances/{instance}/databases/{db}[/catalog]` → `projects/{project}/instances/{instance}/databases/{db}[/catalog]` when populated |
| `plan` | `config.specs[].createDatabaseConfig.target` | `instances/{instance}` → `projects/{project}/instances/{instance}` |
| `plan` | `config.specs[].changeDatabaseConfig.targets[]` | `instances/{instance}/databases/{db}` → `projects/{project}/instances/{instance}/databases/{db}` |
| `plan_check_run` | `result.results[].target` | `instances/{instance}/databases/{db}` → `projects/{project}/instances/{instance}/databases/{db}` |
| `issue` | `payload.roleGrant.condition.expression`, `updated_at` | Literals compared with `resource.database`: `instances/{instance}/...` → `projects/{project}/instances/{instance}/...`, on role-grant issues in `{project}`; `updated_at` bumped on rewritten `OPEN` issues |
| `issue_comment` | `payload.planUpdate.{fromSpecs,toSpecs}[]` | Same spec target rewrite as `plan.config.specs` |
| `issue_comment` | `payload.reviewMetadata.targets[]` | `instances/{instance}/databases/{db}` → `projects/{project}/instances/{instance}/databases/{db}` (a list with a rewritten name is re-sorted in byte order) |
| `task_run_log` | `payload.priorBackupEnd.priorBackupDetail.items[].{sourceTable,targetTable}.database` | `instances/{instance}/databases/{db}` → `projects/{project}/instances/{instance}/databases/{db}` |
| `access_grant` | `payload.targets[]` | `instances/{instance}/databases/{db}` → `projects/{project}/instances/{instance}/databases/{db}` |
| `saved_query` | `payload.database` | Rewritten to `projects/{project}/instances/{instance}/databases/{db}` in `{project}`; cleared (`payload - 'database'`) on rows in every other project of the workspace, including the default project: the database now belongs to `{project}`, so a link from another project no longer resolves. The query text is kept |
| `query_history` | `database`, `project` | `database` rewritten to `projects/{project}/instances/{instance}/databases/{db}`; `project` moved from the workspace default project to `{project}` when recorded before assignment |
| `policy` | `payload.bindings[].condition.expression` (`type = 'IAM'`), `updated_at` | Literals compared with `resource.database`: `instances/{instance}/...` → `projects/{project}/instances/{instance}/...` in workspace and target-project IAM policies; `updated_at` bumped to refresh the policy `etag` |

Historical `created_at` and `updated_at` timestamps on `plan`, `plan_check_run`, `DONE` and `CANCELED` `issue` rows, `issue_comment`, `task_run`, `access_grant`, and `saved_query` are preserved.

### Tables that require no rewrite

- **`task`, `task_run`, `changelog`, `revision`, `sync_history`**: store bare `instance` (`resource_id`), `db_name`, and integer `task_id` columns. Bytebase formats `projects/{project}/instances/{instance}...` dynamically on read once `instance.project` is set. (`revision.payload.project` records the sheet-authoring project for `sheet_blob_ref` access control and is intentionally unchanged.)
- **`db_group`, `policy` (`MASKING_RULE`, `MASKING_EXEMPTION`), `setting` (`WORKSPACE_APPROVAL`)**: CEL expressions in these tables bind `resource.instance_id` and `resource.database_name` as bare identifiers rather than full resource names, so databases already in `{project}` keep matching after the move. Databases reassigned from the workspace default project into `{project}` change `resource.project_id`, inherit `{project}`'s `MASKING_EXEMPTION` and `QUERY_DATA` policies, and join any `db_group` in `{project}` whose rule matches them; the tool prints a warning when `{project}` has those groups or policies and reassigned databases are present.
- **`sheet_blob`, `sheet_blob_ref`**: content-addressed SQL blobs keyed by SHA-256.
- **Stored error messages** (`plan_check_run.result.error` and result `content`, `review_run.payload.error`, `task_run.result.detail`, `task_run_log` phase errors, `db.metadata.syncError`): free text that keeps the name in use when it was written, like `audit_log`. A failed run from before the move still shows `instances/{instance}/...` in its message.

### Audit logs

`audit_log` rows are **never rewritten**. An audit entry keeps the parent and resource name in use when the call ran.

How pre-move and post-move audit entries relate:

- **Instance resource IDs remain unique across the workspace.** `instances/{instance}` before the move and `projects/{project}/instances/{instance}` after the move always refer to the same `instance.resource_id` unless the instance was permanently purged.
- **Database operations in the target project stay in the project's audit stream.** Even on a Workspace Instance, database-scoped RPCs (`SQLService/Query`, `SQLService/Export`, `SQLService/AdminExecute`, `DatabaseService/UpdateDatabase`, `DatabaseCatalogService/UpdateDatabaseCatalog`) authorize against the database's project and record `parent = "projects/{project}"`. Those pre-move entries remain visible under the project audit log alongside new post-move entries.
- **Pre-move instance administration entries remain at workspace scope.** Instance-level RPCs that ran while the instance was workspace-scoped (`InstanceService/CreateInstance`, `UpdateInstance`, `AddDataSource`) recorded `parent = "workspaces/{workspace}"` and `resource = "instances/{instance}"`. Post-move instance RPCs record `parent = "projects/{project}"` and `resource = "projects/{project}/instances/{instance}"`.
- **Searching or exporting across the cutover:** `SearchAuditLogs` and `ExportAuditLogs` accept `||` in `filter`. Query Workspace Audit Logs (`parent = ""` or `"projects/-"`) with:
  - Instance activity: `resource == "instances/{instance}" || resource == "projects/{project}/instances/{instance}"`
  - Database activity: `resource == "instances/{instance}/databases/{db}" || resource == "projects/{project}/instances/{instance}/databases/{db}"`
  - These filters match one resource name exactly. A call on a child resource is recorded under the child's name, for example `.../databases/{db}/catalog` for a catalog update, and needs its own pair of names.

## Procedure

### 1. Prepare and back up

1. Pause any CI/CD pipelines, GitOps workflows, or scheduled Terraform runs that talk to Bytebase.
2. Cancel or wait for any running or pending rollouts, plan checks, and SQL reviews on the instances being moved.
3. Stop all Bytebase server replicas, then **wait 35 seconds**:
   - **Kubernetes**: `kubectl scale statefulset/bytebase --replicas=0 -n <namespace>` (and any additional replica Deployments/StatefulSets), wait until all pods terminate, then wait 35 seconds.
   - **Docker**: `docker stop <bytebase-container>`, then wait 35 seconds.
   - In Bytebase 3.23.x and 3.24.x, stopping a server does not delete its `replica_heartbeat` row; waiting 35 seconds lets the last heartbeat age out so the tool's live-server fence passes.
4. Take a full, consistent backup of the metadata PostgreSQL database (for example, a managed RDS, Cloud SQL, or Azure Database snapshot, or `pg_dump -Fc "$PG_URL" -f bytebase-metadata-pre-move.dump`) and verify you can restore it.

### 2. Build the tool and run a dry run

1. Build the tool from this repository. It needs Go and produces one static binary:

   ```bash
   CGO_ENABLED=0 go build -o move-workspace-instances-to-project ./scripts/move-workspace-instances-to-project
   ```

   To run it on another machine, build for that platform by adding, for example, `GOOS=linux GOARCH=amd64`.

2. Run the dry run against the metadata database. Pass each instance and its target project as bare resource IDs, without `instances/` or `projects/` prefixes. Keep the connection URL or secret-file path in the `PG_URL` environment variable rather than `--pg` on the command line so credentials are not exposed in process listings (AWS RDS IAM and GCP Cloud SQL IAM `PG_URL` parameters are also supported; `--timeout` defaults to `30m`). Without `--apply`, the transaction is rolled back:

   ```bash
   export PG_URL="<postgres-url-or-secret-file-path>"
   ./move-workspace-instances-to-project \
     --move prod-pg-1=payments \
     --move prod-pg-2=ledger
   ```

3. Inspect the output:
   - The dry run locks the metadata tables, runs every preflight check, executes every `UPDATE` and post-rewrite check inside a transaction, and rolls the transaction back (which generates WAL, `ACCESS EXCLUSIVE` lock records replayed on hot standbys, and dead tuples that autovacuum reclaims, while leaving all committed data untouched). It prints two summary tables:
     1. **Instance summary**: each instance, its old name, new name, target project, and the number of its databases already in the project and coming from the default project.
     2. **Table summary**: exact rows changed for each step (`MODE` is `DRY_RUN`) and `post_check_remaining_references` at `0`.
   - If any preflight or post-rewrite check fails, the tool exits with an error and nothing is modified.
   - `warning:` lines on stderr do not stop the move: they flag historical (`DONE` or `CANCELED`) role-grant requests whose condition was left unchanged, archived or sync-excluded (`deleted = TRUE`) databases reassigned from another project, default-project databases moving into a project that defines `db_group`s or `MASKING_EXEMPTION` / `QUERY_DATA` policies, and database/schema/table-conditional instance-admin role bindings (`roles/projectOwner`, `roles/workspaceAdmin`, `roles/workspaceDBA`, or custom `bb.instances.*` roles) whose members gain instance administration on the moved instance.

### Resolving reported conflicts

| Reported error | Resolution |
| --- | --- |
| `active replica_heartbeat row(s) within 35s` | Confirm every Bytebase container/pod is stopped and wait 35 seconds before retrying. |
| `active task_run(s)` / `active plan_check_run(s)` / `active review_run(s)` | Start Bytebase, cancel or let those runs finish, stop Bytebase again, wait 35 seconds, and retry. A plan in the target project that targets a database group counts, because its members are not stored on the plan. |
| `unrolled-out plan(s) in target project(s) target database group(s)` | Start Bytebase, roll out, update, or delete those pending database-group plans before moving an instance that reassigns databases into the project, then stop Bytebase, wait 35 seconds, and retry. |
| `database(s) assigned to other non-default project(s)` | The instance is shared across teams. Leave it workspace-scoped (drop its `--move`), or transfer those databases into the target project in Bytebase first if the target project is taking full ownership. |
| `another project's IAM policy condition references moved instance(s)` | Remove or relocate the conditional binding from the other project's IAM policy before moving the instance. |
| `cross-project task history` / `plan(s)` / `plan_check_run(s)` / `issue_comment(s)` / `access_grant(s)` / `query_history` | Workflow records in another project reference this instance, and a project instance belongs to one project. Leave the instance workspace-scoped (drop its `--move`). Archiving and purging the other project removes the conflict, but deletes all of that project's history. Records in the default project cannot be removed this way, because the default project cannot be purged. |
| `IAM condition(s) cannot be carried over to the moved instance(s)` | Each entry names an instance and an IAM policy (`iam_policy=`) holding a condition the tool cannot carry over, for one of the reasons under [Support boundary](#support-boundary). Start Bytebase, edit the binding so it compares `resource.database` with full database names (`resource.database == "instances/{instance}/databases/{db}"` or `in [...]`), stop Bytebase again, and retry. If the condition is close to 1 MiB, split its databases over several bindings. |
| `open role-grant issue(s) hold IAM condition(s) that cannot be carried over` | Start Bytebase, cancel those open role-grant requests (and recreate them in the target project with full database names if still needed), stop Bytebase again, wait 35 seconds, and retry. |
| `instances of more than one workspace cannot be moved in one run` | Run the tool once for each workspace, with only that workspace's instances. |
| `IAM condition was not analyzed before the move` | A condition changed while the tool was running, which means a Bytebase server is still writing. Confirm every replica is stopped and retry. |
| `post-check failed` | A field still holds the old name after the rewrite. Nothing was changed. Report the table and sample keys in the error to Bytebase support instead of editing the tool. |

### 3. Apply the move

1. Run the same command with `--apply`. The move commits in a single transaction:

   ```bash
   ./move-workspace-instances-to-project --apply \
     --move prod-pg-1=payments \
     --move prod-pg-2=ledger
   ```

2. Confirm both summary tables show `MODE` as `APPLIED` and `post_check_remaining_references` at `0`.

### 4. Start Bytebase and verify

1. Start the Bytebase server replica(s) again.
2. Open each target project in the Bytebase console (or call `GET /v1/projects/{project}/instances`) and confirm:
   - The moved instances appear under the project with resource names `projects/{project}/instances/{instance}`.
   - All databases on those instances appear under `projects/{project}/instances/{instance}/databases/{db}`.
   - Existing plans, issues, rollouts, changelogs, revisions, saved queries, query history, and IAM conditions resolve cleanly.
   - Trigger **Sync Now** on one moved instance to confirm live schema synchronization succeeds and newly created databases land in `{project}` automatically.

## Update Terraform after the move

In the Bytebase Terraform provider, `bytebase_instance.parent` is marked `ForceNew`. Do not use Terraform to make the move: adding `parent = "projects/{project}"` to a workspace instance that has not been moved by the tool makes Terraform plan a destroy-and-recreate replacement: destroy either fails immediately when databases are still assigned to a project, or soft-deletes (archives) the workspace instance so create fails with `already_exists` because the workspace-unique `resource_id` remains reserved.

After the move above, align your Terraform configuration and state as follows before re-enabling automated `terraform apply`:

### 1. Update HCL configuration

1. **`bytebase_instance`**: set `parent = "projects/<project-id>"` (or `bytebase_project.<name>.name`) on each moved instance:

   ```hcl
   resource "bytebase_instance" "prod" {
     for_each    = { "prod-pg-1" = bytebase_project.payments.name }
     parent      = each.value
     resource_id = each.key
     title       = "Production Postgres 1"
     engine      = "POSTGRES"

     data_sources {
       id       = "admin"
       type     = "ADMIN"
       host     = "db.example.com"
       port     = "5432"
       username = "bytebase"
       password = var.db_password
     }
   }
   ```

2. **`bytebase_project`**: if the target `bytebase_project` resource explicitly sets `databases = [...]`, **remove the `databases` attribute** from that `bytebase_project` block:
   - Leaving `databases` omitted lets Bytebase own project-instance database membership automatically without drift.
   - Keeping `databases = [...]` on a project that owns project instances fails during `terraform apply`: `bytebase_project.databases` only accepts `instances/{instance}/databases/{db}` names, and any project-instance database omitted from an explicit `databases` set triggers an unassign call to the default project, which Bytebase rejects for project instances.
   - If the same project *also* has databases on shared workspace instances that Terraform assigns, manage those workspace-instance databases with standalone `bytebase_database` resources instead of `bytebase_project.databases`.

3. **`bytebase_database`**: remove **every** `bytebase_database` resource targeting databases on a moved instance from HCL:
   - `bytebase_database.name` validates `^instances/{instance}/databases/{db}$`, so keeping a `bytebase_database` block for a migrated project-instance database fails during refresh/apply whether it managed `project`, `environment`, `labels`, or `catalog`.
   - Existing `environment`, `labels`, and `catalog` values stored in Bytebase are preserved by the migration and remain editable via the Bytebase UI and API.

4. **`bytebase_iam_policy` vs masking policies**:
   - In `bytebase_iam_policy`, update any `condition.database` referencing a moved instance from `instances/<instance>/databases/<db>` to `projects/<project>/instances/<instance>/databases/<db>`.
   - Leave `bytebase_policy` masking blocks as they are. `masking_exemption_policy.exemptions.database` accepts only `instances/<instance>/databases/<db>` and compiles it to the bare `resource.instance_id` and `resource.database_name` identifiers. `global_masking_policy` rules take a raw CEL `condition` on those same bare identifiers. Both keep matching after the move.

5. **Data sources and API callers**:
   - Parentless `bytebase_instance_list` (`GET /v1/instances`) lists only workspace instances. Pass `parent = "projects/<project>"` (`GET /v1/projects/<project>/instances`) to list a project's instances, set `parent = "projects/<project>"` beside `resource_id` on any `bytebase_instance` data source, and update external scripts to call `projects/<project>/instances/<instance>`.
   - `bytebase_database_list` with `parent = "projects/<project>"` returns the project's databases across both workspace and project instances, whereas `parent = "instances/..."` and the `instance` filter currently accept workspace instances only.

### 2. Rebind Terraform state

1. Remove every retired `bytebase_database` resource for moved instances from Terraform state **without destroying them** (destroying `bytebase_database` calls `UpdateDatabase` to unassign the database to the default project, which fails on a project instance):

   ```bash
   terraform state rm 'bytebase_database.payments_db["app"]'
   ```

   *(On Terraform 1.7+, you can equivalently use a `removed` block with `lifecycle { destroy = false }` after deleting the `resource "bytebase_database"` block from HCL.)*

2. Re-import each moved `bytebase_instance` under its new project-scoped resource ID (`projects/<project>/instances/<instance>`):

   ```bash
   terraform state rm 'bytebase_instance.prod["prod-pg-1"]'
   terraform import 'bytebase_instance.prod["prod-pg-1"]' 'projects/payments/instances/prod-pg-1'
   ```

   *(If you run Terraform exclusively through GitOps CI without CLI state access on Terraform 1.7+, rename the HCL resource address, add a `removed` block with `lifecycle { destroy = false }` for the old address, and add an `import` block with `id = "projects/<project>/instances/<instance>"` for the new address.)*

3. Run `terraform plan` and verify **zero** resources are planned for replacement (`-/+`) or destruction (`-`):
   - **Expected one-time in-place update on `data_sources`:** Bytebase redacts write-only secrets (`password`, TLS keys/certificates, SSH credentials, cloud IAM secrets, Vault tokens) on read, so `terraform import` cannot populate those secret values into Terraform state. When any write-only credential is configured on `data_sources`, the first `terraform plan` after `terraform import` shows an **in-place update (`~`)** on `bytebase_instance` (`data_sources`), never a replacement.
   - Apply that in-place update once (`terraform apply`) to record the configured secret values in Terraform state, then re-run `terraform plan` and confirm `No changes. Your infrastructure matches the configuration.`

## Related docs

- [ADR-0002: Support workspace and project instance scopes](../adr/0002-support-workspace-and-project-instances.md)
- [Administrator recovery](./admin-recovery.md)
- [High availability](./high-availability.md)
- [Upgrade guidance](./upgrade.md)
