package store_test

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/testcontainer"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store"
	"github.com/bytebase/bytebase/scripts/move-workspace-instances-to-project/instancemove"
)

type instanceMovePair struct {
	instanceID string
	projectID  string
}

type moveInstanceSummaryRow struct {
	mode                 string
	instanceID           string
	oldName              string
	newName              string
	targetProject        string
	databasesInProject   string
	databasesFromDefault string
}

type moveTableSummaryRow struct {
	step        string
	mode        string
	target      string
	rowsChanged string
}

func runInstanceMove(
	ctx context.Context,
	t *testing.T,
	dsn string,
	apply bool,
	pairs []instanceMovePair,
) ([]moveInstanceSummaryRow, []moveTableSummaryRow, error) {
	t.Helper()
	result, err := runInstanceMoveResult(ctx, t, dsn, apply, pairs)
	if err != nil {
		return nil, nil, err
	}

	instanceSummary := make([]moveInstanceSummaryRow, 0, len(result.Instances))
	for _, row := range result.Instances {
		instanceSummary = append(instanceSummary, moveInstanceSummaryRow{
			mode:                 row.Mode,
			instanceID:           row.InstanceID,
			oldName:              row.OldName,
			newName:              row.NewName,
			targetProject:        row.TargetProject,
			databasesInProject:   strconv.FormatInt(row.DatabasesInProject, 10),
			databasesFromDefault: strconv.FormatInt(row.DatabasesFromDefault, 10),
		})
	}
	tableSummary := make([]moveTableSummaryRow, 0, len(result.Tables))
	for _, row := range result.Tables {
		tableSummary = append(tableSummary, moveTableSummaryRow{
			step:        strconv.Itoa(row.Step),
			mode:        row.Mode,
			target:      row.Target,
			rowsChanged: strconv.FormatInt(row.RowsChanged, 10),
		})
	}
	return instanceSummary, tableSummary, nil
}

func runInstanceMoveResult(
	ctx context.Context,
	t *testing.T,
	dsn string,
	apply bool,
	pairs []instanceMovePair,
) (*instancemove.Result, error) {
	t.Helper()
	db, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	defer db.Close()

	moves := make([]instancemove.Move, 0, len(pairs))
	for _, pair := range pairs {
		moves = append(moves, instancemove.Move{InstanceID: pair.instanceID, ProjectID: pair.projectID})
	}
	result, err := instancemove.Run(ctx, db, instancemove.Options{Moves: moves, Apply: apply})
	if err != nil {
		return nil, err
	}

	var leftoverTempFns int
	require.NoError(t, db.QueryRowContext(ctx, `
		SELECT count(*)
		FROM pg_proc AS p
		JOIN pg_namespace AS n ON n.oid = p.pronamespace
		WHERE n.nspname LIKE 'pg_temp%'
		  AND p.proname LIKE '_bb_%'
	`).Scan(&leftoverTempFns))
	require.Zero(t, leftoverTempFns, "the run must drop its helper functions in pg_temp")
	return result, nil
}

// pinSchemaVersionForMoveScript relabels the latest schema as a version the
// script admits. The script refuses the unreleased schema these tests run on.
func pinSchemaVersionForMoveScript(ctx context.Context, t *testing.T, db *sql.DB, version string) {
	t.Helper()
	_, err := db.ExecContext(ctx, `DELETE FROM instance_change_history`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO instance_change_history (version) VALUES ($1)`, version)
	require.NoError(t, err)
}

func snapshotMoveScriptTables(ctx context.Context, t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	queries := map[string]string{
		"instance":       `SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY resource_id), '[]'::jsonb)::text FROM instance t`,
		"db":             `SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY instance, name), '[]'::jsonb)::text FROM db t`,
		"db_schema":      `SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY instance, db_name), '[]'::jsonb)::text FROM db_schema t`,
		"plan":           `SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY project, id), '[]'::jsonb)::text FROM plan t`,
		"plan_check_run": `SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY project, id), '[]'::jsonb)::text FROM plan_check_run t`,
		"issue":          `SELECT coalesce(jsonb_agg(to_jsonb(t) - 'ts_vector' ORDER BY project, id), '[]'::jsonb)::text FROM issue t`,
		"issue_comment":  `SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY resource_id), '[]'::jsonb)::text FROM issue_comment t`,
		"review_run":     `SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY project, issue_id), '[]'::jsonb)::text FROM review_run t`,
		"task":           `SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY project, id), '[]'::jsonb)::text FROM task t`,
		"task_run":       `SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY project, id), '[]'::jsonb)::text FROM task_run t`,
		"task_run_log":   `SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY project, task_run_id, payload::text), '[]'::jsonb)::text FROM task_run_log t`,
		"access_grant":   `SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY id), '[]'::jsonb)::text FROM access_grant t`,
		"saved_query":    `SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY resource_id), '[]'::jsonb)::text FROM saved_query t`,
		"query_history":  `SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY resource_id), '[]'::jsonb)::text FROM query_history t`,
		"policy":         `SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY workspace, resource_type, resource, type), '[]'::jsonb)::text FROM policy t`,
		"revision":       `SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY resource_id), '[]'::jsonb)::text FROM revision t`,
		"release":        `SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY project, train, iteration), '[]'::jsonb)::text FROM release t`,
		"audit_log":      `SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY resource_id), '[]'::jsonb)::text FROM audit_log t`,
	}
	out := make(map[string]string, len(queries))
	for name, q := range queries {
		var val string
		require.NoError(t, db.QueryRowContext(ctx, q).Scan(&val), name)
		out[name] = val
	}
	return out
}

func TestMoveWorkspaceInstancesScriptRewritesAndDryRun(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)

	db, s, dsn := testcontainer.NewMetadataDB(t)
	pinSchemaVersionForMoveScript(ctx, t, db, "3.24.2")
	fixedPast := time.Date(2026, 5, 10, 12, 30, 0, 0, time.UTC)

	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('ws-main');
		INSERT INTO principal (name, email, password_hash) VALUES
			('Ops Admin', 'admin@example.com', 'hash'),
			('App Dev', 'dev@example.com', 'hash');
		INSERT INTO project (resource_id, workspace, name, deleted) VALUES
			('default-ws-main', 'ws-main', 'Default', FALSE),
			('payments', 'ws-main', 'Payments', FALSE),
			('ledger', 'ws-main', 'Ledger', FALSE),
			('other', 'ws-main', 'Other', FALSE);
		-- Stale heartbeat (> 35s old) must not block the migration.
		INSERT INTO replica_heartbeat (replica_id, last_heartbeat) VALUES
			('stopped-replica', now() - interval '2 minutes');
	`)
	require.NoError(t, err)

	// Three workspace instances with colliding prefixes:
	// - "prod"        -> moves to "payments"
	// - "prod-2"      -> moves to "ledger"
	// - "prod-shared" -> stays workspace-scoped
	// Free text naming "instances/prod/..." is seeded in both the target project
	// and "other" (error messages, sync errors, GitOps file paths, descriptions):
	// the script must neither rewrite it nor fail its post-check on it.
	_, err = db.ExecContext(ctx, `
		INSERT INTO instance (resource_id, workspace, project, deleted, environment, metadata) VALUES
			('prod', 'ws-main', NULL, FALSE, 'prod-env', '{"title":"Prod","engine":"POSTGRES","dataSources":[{"id":"admin","type":"ADMIN"}]}'),
			('prod-2', 'ws-main', NULL, FALSE, 'prod-env', '{"title":"Prod 2","engine":"POSTGRES","dataSources":[{"id":"admin","type":"ADMIN"}]}'),
			('prod-shared', 'ws-main', NULL, FALSE, 'prod-env', '{"title":"Prod Shared","engine":"POSTGRES","dataSources":[{"id":"admin","type":"ADMIN"}]}');

		INSERT INTO db (instance, name, deleted, project, environment, metadata) VALUES
			('prod', 'app', FALSE, 'payments', 'prod-env', '{"syncStatus":"SYNC_STATUS_FAILED","syncError":"dial instances/prod: i/o timeout"}'),
			('prod', 'newly_discovered', FALSE, 'default-ws-main', 'prod-env', '{"syncStatus":"SYNC_STATUS_OK"}'),
			('prod', 'archived_default', TRUE, 'default-ws-main', 'prod-env', '{}'),
			('prod', 'archived_other', TRUE, 'other', 'prod-env', '{}'),
			('prod-2', 'app', FALSE, 'ledger', 'prod-env', '{"syncStatus":"SYNC_STATUS_OK"}'),
			('prod-shared', 'app', FALSE, 'payments', 'prod-env', '{"syncStatus":"SYNC_STATUS_OK"}'),
			('prod-shared', 'shared_other', FALSE, 'other', 'prod-env', '{"syncStatus":"SYNC_STATUS_OK"}');

		INSERT INTO db_schema (instance, db_name, metadata, raw_dump, config) VALUES
			('prod', 'app', '{}', 'CREATE TABLE orders(id int);', '{"name":"instances/prod/databases/app/catalog","schemas":[{"name":"public","tables":[{"name":"orders"}]}]}'),
			('prod-shared', 'app', '{}', '', '{"name":"instances/prod-shared/databases/app/catalog","schemas":[]}');

		INSERT INTO sheet_blob (sha256, content) VALUES
			(decode(repeat('a', 64), 'hex'), '-- comment mentioning instances/prod/databases/app\nSELECT 1;');
		INSERT INTO sheet_blob_ref (project, sha256) VALUES
			('payments', decode(repeat('a', 64), 'hex')),
			('ledger', decode(repeat('a', 64), 'hex')),
			('other', decode(repeat('a', 64), 'hex'));
	`)
	require.NoError(t, err)

	_, err = db.ExecContext(ctx, `
		INSERT INTO plan (id, creator, project, name, description, created_at, updated_at, config) VALUES
			(101, 'admin@example.com', 'payments', 'Create and migrate', 'desc mentioning instances/prod', $1, $1, $2::jsonb),
			(101, 'admin@example.com', 'ledger', 'Ledger migrate', '', $1, $1, $3::jsonb),
			(101, 'admin@example.com', 'other', 'Other shared migrate', '', $1, $1, $4::jsonb),
			(102, 'admin@example.com', 'other', 'Other group migrate', '', $1, $1, '{"specs":[{"id":"s5","changeDatabaseConfig":{"targets":["projects/other/databaseGroups/all"]}}]}')
	`,
		fixedPast,
		`{"hasRollout":true,"specs":[
			{"id":"s2","createDatabaseConfig":{"target":"instances/prod","database":"created_db","environment":"environments/prod-env"}},
			{"id":"s1","changeDatabaseConfig":{"targets":["instances/prod/databases/app","instances/prod-shared/databases/app"],"sheetSha256":"`+strings.Repeat("a", 64)+`","enablePriorBackup":true}},
			{"id":"s-dg","changeDatabaseConfig":{"targets":["projects/payments/databaseGroups/all-pg"],"sheetSha256":"`+strings.Repeat("a", 64)+`"}}
		]}`,
		`{"hasRollout":true,"specs":[{"id":"s3","changeDatabaseConfig":{"targets":["instances/prod-2/databases/app"],"sheetSha256":"`+strings.Repeat("a", 64)+`"}}]}`,
		`{"specs":[{"id":"s4","changeDatabaseConfig":{"targets":["instances/prod-shared/databases/shared_other"],"sheetSha256":"`+strings.Repeat("a", 64)+`"}}]}`,
	)
	require.NoError(t, err)

	_, err = db.ExecContext(ctx, `
		INSERT INTO plan_check_run (id, project, plan_id, status, created_at, updated_at, result) VALUES
			(201, 'payments', 101, 'DONE', $1, $1, $2::jsonb),
			(202, 'other', 102, 'RUNNING', $1, $1, '{}'),
			(201, 'other', 101, 'DONE', $1, $1, '{"error":"database instances/prod/databases/app not found","results":[{"status":"SUCCESS","target":"instances/prod-shared/databases/shared_other","type":"PLAN_CHECK_TYPE_STATEMENT_ADVISE"}]}')
	`,
		fixedPast,
		`{"error":"failed checking\ninstances/prod/databases/app and instances/prod-shared/databases/app","results":[
			{"status":"WARNING","target":"instances/prod/databases/app","type":"PLAN_CHECK_TYPE_STATEMENT_ADVISE","title":"Warn","content":"SQL references instances/prod literal"},
			{"status":"ERROR","target":"instances/prod/databases/app","type":"PLAN_CHECK_TYPE_GHOST_SYNC","title":"Check failed","content":"dial\ninstances/prod/databases/app failed"},
			{"status":"SUCCESS","target":"instances/prod-shared/databases/app","type":"PLAN_CHECK_TYPE_STATEMENT_ADVISE"}
		]}`,
	)
	require.NoError(t, err)

	_, err = db.ExecContext(ctx, `
		INSERT INTO issue (id, creator, project, plan_id, name, status, type, created_at, updated_at, payload) VALUES
			(301, 'admin@example.com', 'payments', 101, 'Change issue', 'DONE', 'DATABASE_CHANGE', $1, $1, '{}'),
			(302, 'dev@example.com', 'payments', NULL, 'Role grant issue', 'OPEN', 'ROLE_GRANT', $1, $1, $2::jsonb),
			(303, 'dev@example.com', 'payments', NULL, 'Canceled mixed role grant', 'CANCELED', 'ROLE_GRANT', $1, $1, '{"roleGrant":{"role":"roles/sqlEditorUser","user":"users/dev@example.com","condition":{"expression":"resource.database == \"instances/prod/databases/app\" || resource.database == \"instances/prod-2/databases/app\""}}}'),
			(304, 'dev@example.com', 'payments', NULL, 'Canceled local role grant', 'CANCELED', 'ROLE_GRANT', $1, $1, '{"roleGrant":{"role":"roles/sqlEditorUser","user":"users/dev@example.com","condition":{"expression":"resource.database == \"instances/prod/databases/app\""}}}'),
			(301, 'dev@example.com', 'other', NULL, 'Other role grant', 'OPEN', 'ROLE_GRANT', $1, $1, '{"roleGrant":{"role":"roles/sqlEditorUser","user":"users/dev@example.com","condition":{"expression":"resource.database == \"instances/prod-shared/databases/shared_other\""}}}')
	`,
		fixedPast,
		`{"roleGrant":{"role":"roles/sqlEditorUser","user":"users/dev@example.com","condition":{"title":"grant on instances/prod","expression":"(resource.database == \"instances/prod/databases/app\" || resource.database == 'instances/prod/databases/newly_discovered') && resource.database != \"instances/prod-shared/databases/app\""}}}`,
	)
	require.NoError(t, err)

	_, err = db.ExecContext(ctx, `
		INSERT INTO issue_comment (resource_id, creator, project, issue_id, created_at, updated_at, thread_state, payload) VALUES
			('ic-plan-update', 'admin@example.com', 'payments', 301, $1, $1, NULL, $2::jsonb),
			('ic-review-finding', NULL, 'payments', 301, $1, $1, 'OPEN', $3::jsonb),
			('ic-review-unrelated', NULL, 'payments', 301, $1, $1, 'OPEN', '{"reviewMetadata":{"runType":"AI","targets":["instances/prod-shared/databases/z","instances/prod-shared/databases/a"]}}'),
			('ic-other-desc', 'dev@example.com', 'other', 301, $1, $1, NULL, '{"issueUpdate":{"fromDescription":"","toDescription":"note about instances/prod/databases/app"}}')
	`,
		fixedPast,
		`{"comment":"human comment mentioning instances/prod/databases/app","planUpdate":{
			"fromSpecs":[{"id":"s2","createDatabaseConfig":{"target":"instances/prod","database":"old_db"}}],
			"toSpecs":[{"id":"s1","changeDatabaseConfig":{"targets":["instances/prod/databases/app","instances/prod-shared/databases/app"]}}]
		}}`,
		`{"comment":"review finding","reviewMetadata":{"runType":"AI","priority":"P1","title":"index missing on instances/prod","targets":["instances/prod-shared/databases/a","instances/prod/databases/z"],"fingerprint":"fp-1"}}`,
	)
	require.NoError(t, err)

	_, err = db.ExecContext(ctx, `
		INSERT INTO review_run (project, issue_id, created_at, updated_at, attempt, status, payload) VALUES
			('payments', 301, $1, $1, 1, 'FAILED', '{"error":"2 of 2 review units failed:\ninstances/prod/databases/app: metadata not synced; instances/prod-shared/databases/app: timeout","approvalInputVersion":1}'),
			('other', 301, $1, $1, 1, 'FAILED', '{"error":"metadata not synced: instances/prod/databases/app"}')
	`, fixedPast)
	require.NoError(t, err)

	_, err = db.ExecContext(ctx, `
		INSERT INTO task (id, project, plan_id, instance, environment, db_name, type, payload) VALUES
			(401, 'payments', 101, 'prod', 'prod-env', 'app', 'DATABASE_MIGRATE', '{"specId":"s1","skippedReason":"previously skipped on instances/prod/databases/app"}'),
			(402, 'payments', 101, 'prod', 'prod-env', NULL, 'DATABASE_CREATE', '{"specId":"s2"}'),
			(403, 'payments', 101, 'prod-shared', 'prod-env', 'app', 'DATABASE_MIGRATE', '{"specId":"s1"}'),
			(401, 'ledger', 101, 'prod-2', 'prod-env', 'app', 'DATABASE_MIGRATE', '{"specId":"s3"}'),
			(401, 'other', 101, 'prod-shared', 'prod-env', 'shared_other', 'DATABASE_MIGRATE', '{"specId":"s4"}');
	`)
	require.NoError(t, err)

	_, err = db.ExecContext(ctx, `
		INSERT INTO task_run (id, creator, project, task_id, attempt, status, created_at, updated_at, result, payload) VALUES
			(501, 'admin@example.com', 'payments', 401, 1, 'DONE', $1, $1, $2::jsonb, '{}'),
			(501, 'admin@example.com', 'other', 401, 1, 'FAILED', $1, $1, '{"detail":"failed to execute release file instances/prod/V001__init.sql"}', '{}')
	`,
		fixedPast,
		`{"hasPriorBackup":true,"detail":"warning on\ninstances/prod/databases/app while instances/prod-shared/databases/app stayed"}`,
	)
	require.NoError(t, err)

	// task_run_log has no primary key, so its rows share a created_at here.
	_, err = db.ExecContext(ctx, `
		INSERT INTO task_run_log (project, task_run_id, created_at, payload) VALUES
			('payments', 501, $1, $2::jsonb),
			('payments', 501, $1, '{"type":"PRIOR_BACKUP_END","priorBackupEnd":{"error":"backup database \"instances/prod/databases/bbdataarchive\" not found"}}'),
			('payments', 501, $1, '{"type":"COMMAND_EXECUTE","commandExecute":{"statement":"-- instances/prod/databases/app\nUPDATE orders SET id = 1;"}}'),
			('other', 501, $1, '{"type":"PRIOR_BACKUP_END","priorBackupEnd":{"error":"backup database \"instances/prod/databases/bbdataarchive\" not found"}}')
	`,
		fixedPast,
		`{"type":"PRIOR_BACKUP_END","priorBackupEnd":{"priorBackupDetail":{"items":[{"sourceTable":{"database":"instances/prod/databases/app","schema":"public","table":"orders"},"targetTable":{"database":"instances/prod/databases/bbarchive","schema":"public","table":"orders_bak"}}]},"error":""}}`,
	)
	require.NoError(t, err)

	_, err = db.ExecContext(ctx, `
		INSERT INTO access_grant (id, project, creator, status, expire_time, created_at, updated_at, payload) VALUES
			('ag-1', 'payments', 'dev@example.com', 'ACTIVE', now() + interval '4 hours', $1, $1, '{"issueId":301,"targets":["instances/prod/databases/app","instances/prod-shared/databases/app"],"query":"SELECT * FROM orders -- instances/prod","queryHash":"`+strings.Repeat("b", 64)+`","unmask":true}')
	`, fixedPast)
	require.NoError(t, err)

	_, err = db.ExecContext(ctx, `
		INSERT INTO saved_query (resource_id, creator, project, name, statement, created_at, updated_at, payload) VALUES
			('sq-payments', 'dev@example.com', 'payments', 'Payments query', 'SELECT 1; -- instances/prod', $1, $1, '{"database":"instances/prod/databases/app"}'),
			('sq-stale-other', 'dev@example.com', 'other', 'Old transferred link', 'SELECT 2;', $1, $1, '{"database":"instances/prod/databases/app"}'),
			('sq-shared-other', 'dev@example.com', 'other', 'Shared workspace link', 'SELECT 3;', $1, $1, '{"database":"instances/prod-shared/databases/shared_other"}')
	`, fixedPast)
	require.NoError(t, err)

	_, err = db.ExecContext(ctx, `
		INSERT INTO query_history (resource_id, creator, project, database, statement, type, created_at, payload) VALUES
			('qh-payments', 'dev@example.com', 'payments', 'instances/prod/databases/app', 'SELECT 1; -- instances/prod', 'QUERY', $1, '{}'),
			('qh-default', 'admin@example.com', 'default-ws-main', 'instances/prod/databases/newly_discovered', 'SELECT 2;', 'QUERY', $1, '{}'),
			('qh-ledger', 'dev@example.com', 'ledger', 'instances/prod-2/databases/app', 'SELECT 3;', 'EXPORT', $1, '{}'),
			('qh-shared', 'dev@example.com', 'other', 'instances/prod-shared/databases/shared_other', 'SELECT 4;', 'QUERY', $1, '{}')
	`, fixedPast)
	require.NoError(t, err)

	_, err = db.ExecContext(ctx, `
		INSERT INTO policy (workspace, resource_type, resource, type, updated_at, payload) VALUES
			('ws-main', 'WORKSPACE', 'workspaces/ws-main', 'IAM', $1, '{"bindings":[
				{"role":"roles/workspaceAdmin","members":["users/admin@example.com"]},
				{"role":"roles/sqlEditorUser","members":["users/dev@example.com"],"condition":{"title":"for instances/prod","expression":"resource.database in [\"instances/prod/databases/app\", \"instances/prod-2/databases/app\", \"instances/prod-shared/databases/app\"]"}}
			]}'),
			('ws-main', 'PROJECT', 'projects/payments', 'IAM', $1, '{"bindings":[
				{"role":"roles/sqlEditorUser","members":["users/dev@example.com"],"condition":{"expression":"resource.database == \"instances/prod/databases/app\" && resource.table_name in [\"orders\"]"}}
			]}'),
			('ws-main', 'PROJECT', 'projects/other', 'IAM', $1, '{"bindings":[
				{"role":"roles/sqlEditorUser","members":["users/dev@example.com"],"condition":{"expression":"resource.database == \"instances/prod-shared/databases/shared_other\""}}
			]}')
	`, fixedPast)
	require.NoError(t, err)

	// GitOps file paths beginning with "instances/prod/..." must remain untouched.
	_, err = db.ExecContext(ctx, `
		INSERT INTO release (project, train, iteration, release_id, creator, payload) VALUES
			('other', 'main', 1, 'rel-1', 'dev@example.com', '{"files":[{"path":"instances/prod/V001__init.sql","sheetSha256":"`+strings.Repeat("a", 64)+`","version":"1.0"}],"type":"VERSIONED"}');

		INSERT INTO revision (resource_id, instance, db_name, version, payload) VALUES
			('rev-1', 'prod', 'app', '1.0', '{"file":"instances/prod/V001__init.sql","sheetSha256":"`+strings.Repeat("a", 64)+`","type":"VERSIONED","project":"payments"}');

		INSERT INTO changelog (resource_id, instance, db_name, status, payload) VALUES
			('cl-1', 'prod', 'app', 'DONE', '{"taskRun":"projects/payments/plans/101/rollout/stages/prod-env/tasks/401/taskRuns/501"}');
	`)
	require.NoError(t, err)

	_, err = db.ExecContext(ctx, `
		INSERT INTO audit_log (resource_id, workspace, created_at, payload) VALUES
			('al-instance', 'ws-main', $1, '{"parent":"workspaces/ws-main","method":"/bytebase.v1.InstanceService/CreateInstance","resource":"instances/prod","user":"users/admin@example.com"}'),
			('al-query', 'ws-main', $1, '{"parent":"projects/payments","method":"/bytebase.v1.SQLService/Query","resource":"instances/prod/databases/app","user":"users/dev@example.com"}')
	`, fixedPast)
	require.NoError(t, err)

	pairs := []instanceMovePair{
		{instanceID: "prod", projectID: "payments"},
		{instanceID: "prod-2", projectID: "ledger"},
	}

	beforeDryRun := snapshotMoveScriptTables(ctx, t, db)

	dryInstanceSummary, dryTableSummary, err := runInstanceMove(ctx, t, dsn, false, pairs)
	require.NoError(t, err)
	require.Equal(t, []moveInstanceSummaryRow{
		{
			mode:                 "DRY_RUN",
			instanceID:           "prod",
			oldName:              "instances/prod",
			newName:              "projects/payments/instances/prod",
			targetProject:        "projects/payments",
			databasesInProject:   "1",
			databasesFromDefault: "2",
		},
		{
			mode:                 "DRY_RUN",
			instanceID:           "prod-2",
			oldName:              "instances/prod-2",
			newName:              "projects/ledger/instances/prod-2",
			targetProject:        "projects/ledger",
			databasesInProject:   "1",
			databasesFromDefault: "0",
		},
	}, dryInstanceSummary)
	require.Equal(t, "post_check_remaining_references", dryTableSummary[len(dryTableSummary)-1].target)
	require.Equal(t, "0", dryTableSummary[len(dryTableSummary)-1].rowsChanged)

	afterDryRun := snapshotMoveScriptTables(ctx, t, db)
	require.Equal(t, beforeDryRun, afterDryRun, "dry run must leave every table completely unchanged")

	// "other" holds the same local keys as the target projects: plan 101, check
	// run 201, review run 301, task 401 and task run 501.
	otherProjectRuns := func() string {
		var rows string
		require.NoError(t, db.QueryRowContext(ctx, `
			SELECT jsonb_build_object(
				'plan_check_run', (SELECT jsonb_agg(to_jsonb(t) ORDER BY t.id) FROM plan_check_run t WHERE t.project = 'other'),
				'review_run', (SELECT jsonb_agg(to_jsonb(t) ORDER BY t.issue_id) FROM review_run t WHERE t.project = 'other'),
				'task_run', (SELECT jsonb_agg(to_jsonb(t) ORDER BY t.id) FROM task_run t WHERE t.project = 'other'),
				'task_run_log', (SELECT jsonb_agg(to_jsonb(t) ORDER BY t.task_run_id, t.payload::text) FROM task_run_log t WHERE t.project = 'other')
			)::text
		`).Scan(&rows))
		return rows
	}
	otherRunsBeforeApply := otherProjectRuns()
	for _, table := range []string{"plan_check_run", "review_run", "task_run", "task_run_log"} {
		require.Contains(t, otherRunsBeforeApply, `"`+table+`": [`, "other must hold a colliding %s row", table)
	}

	applyRes, err := runInstanceMoveResult(ctx, t, dsn, true, pairs)
	require.NoError(t, err)
	require.Equal(t, otherRunsBeforeApply, otherProjectRuns())
	require.Contains(t, strings.Join(applyRes.Warnings, "\n"), "role-grant issue projects/payments/issues/303 (CANCELED) holds a condition for instance prod-2 that the move cannot carry over; its historical condition was left unchanged")
	require.Len(t, applyRes.Instances, len(dryInstanceSummary))
	for i, row := range applyRes.Instances {
		expected := dryInstanceSummary[i]
		expected.mode = "APPLIED"
		require.Equal(t, expected, moveInstanceSummaryRow{
			mode:                 row.Mode,
			instanceID:           row.InstanceID,
			oldName:              row.OldName,
			newName:              row.NewName,
			targetProject:        row.TargetProject,
			databasesInProject:   strconv.FormatInt(row.DatabasesInProject, 10),
			databasesFromDefault: strconv.FormatInt(row.DatabasesFromDefault, 10),
		})
	}
	require.Len(t, applyRes.Tables, len(dryTableSummary))
	for i, row := range applyRes.Tables {
		expected := dryTableSummary[i]
		expected.mode = "APPLIED"
		require.Equal(t, expected, moveTableSummaryRow{
			step:        strconv.Itoa(row.Step),
			mode:        row.Mode,
			target:      row.Target,
			rowsChanged: strconv.FormatInt(row.RowsChanged, 10),
		})
	}

	prodID := "prod"
	paymentsID := "payments"
	movedProd, err := s.GetInstance(ctx, &store.FindInstanceMessage{
		Workspace:  "ws-main",
		ProjectID:  &paymentsID,
		ResourceID: &prodID,
	})
	require.NoError(t, err)
	require.NotNil(t, movedProd)
	require.Equal(t, &paymentsID, movedProd.ProjectID)

	sharedID := "prod-shared"
	stillWorkspace, err := s.GetInstance(ctx, &store.FindInstanceMessage{
		Workspace:     "ws-main",
		WorkspaceOnly: true,
		ResourceID:    &sharedID,
	})
	require.NoError(t, err)
	require.NotNil(t, stillWorkspace)
	require.Nil(t, stillWorkspace.ProjectID)

	prodDBs, err := s.ListDatabases(ctx, &store.FindDatabaseMessage{
		Workspace:   "ws-main",
		InstanceID:  &prodID,
		ShowDeleted: true,
	})
	require.NoError(t, err)
	require.Len(t, prodDBs, 4)
	for _, d := range prodDBs {
		require.Equal(t, "payments", d.ProjectID, d.DatabaseName)
		require.Equal(t, common.FormatProjectDatabase("payments", "prod", d.DatabaseName), d.ResourceName())
	}

	prodSchema, err := s.GetDBSchema(ctx, &store.FindDBSchemaMessage{Workspace: "ws-main", InstanceID: "prod", DatabaseName: "app"})
	require.NoError(t, err)
	require.Equal(t, "projects/payments/instances/prod/databases/app/catalog", prodSchema.GetConfig().GetName())
	sharedSchema, err := s.GetDBSchema(ctx, &store.FindDBSchemaMessage{Workspace: "ws-main", InstanceID: "prod-shared", DatabaseName: "app"})
	require.NoError(t, err)
	require.Equal(t, "instances/prod-shared/databases/app/catalog", sharedSchema.GetConfig().GetName())

	planUID := int64(101)
	paymentsPlan, err := s.GetPlan(ctx, &store.FindPlanMessage{Workspace: "ws-main", ProjectID: "payments", UID: &planUID})
	require.NoError(t, err)
	require.Equal(t, fixedPast, paymentsPlan.UpdatedAt.UTC())
	require.Equal(t, "projects/payments/instances/prod", paymentsPlan.Config.Specs[0].GetCreateDatabaseConfig().GetTarget())
	require.Equal(t, []string{
		"projects/payments/instances/prod/databases/app",
		"instances/prod-shared/databases/app",
	}, paymentsPlan.Config.Specs[1].GetChangeDatabaseConfig().GetTargets())
	require.Equal(t, []string{"projects/payments/databaseGroups/all-pg"}, paymentsPlan.Config.Specs[2].GetChangeDatabaseConfig().GetTargets())

	ledgerPlan, err := s.GetPlan(ctx, &store.FindPlanMessage{Workspace: "ws-main", ProjectID: "ledger", UID: &planUID})
	require.NoError(t, err)
	require.Equal(t, []string{"projects/ledger/instances/prod-2/databases/app"}, ledgerPlan.Config.Specs[0].GetChangeDatabaseConfig().GetTargets())

	// Colliding plan/check/issue/IAM rows in "other" must remain untouched.
	otherPlan, err := s.GetPlan(ctx, &store.FindPlanMessage{Workspace: "ws-main", ProjectID: "other", UID: &planUID})
	require.NoError(t, err)
	require.Equal(t, []string{"instances/prod-shared/databases/shared_other"}, otherPlan.Config.Specs[0].GetChangeDatabaseConfig().GetTargets())

	otherChecks, err := s.ListPlanCheckRuns(ctx, &store.FindPlanCheckRunMessage{ProjectID: "other", PlanUID: &planUID})
	require.NoError(t, err)
	require.Len(t, otherChecks, 1)
	require.Equal(t, "instances/prod-shared/databases/shared_other", otherChecks[0].Result.Results[0].GetTarget())

	otherIssueUID := int64(301)
	otherIssue, err := s.GetIssue(ctx, &store.FindIssueMessage{Workspace: "ws-main", ProjectIDs: []string{"other"}, UID: &otherIssueUID})
	require.NoError(t, err)
	require.Equal(t, `resource.database == "instances/prod-shared/databases/shared_other"`, otherIssue.Payload.GetRoleGrant().GetCondition().GetExpression())

	otherIAM, err := s.GetProjectIamPolicy(ctx, "ws-main", "other")
	require.NoError(t, err)
	require.Equal(t, `resource.database == "instances/prod-shared/databases/shared_other"`, otherIAM.Policy.Bindings[0].GetCondition().GetExpression())
	require.Equal(t, fmt.Sprintf("%d", fixedPast.UnixMilli()), otherIAM.Etag, "untouched project IAM policy must keep its original etag")

	checks, err := s.ListPlanCheckRuns(ctx, &store.FindPlanCheckRunMessage{ProjectID: "payments", PlanUID: &planUID})
	require.NoError(t, err)
	require.Len(t, checks, 1)
	require.Equal(t, "failed checking\ninstances/prod/databases/app and instances/prod-shared/databases/app", checks[0].Result.GetError())
	require.Equal(t, "projects/payments/instances/prod/databases/app", checks[0].Result.Results[0].GetTarget())
	require.Equal(t, "SQL references instances/prod literal", checks[0].Result.Results[0].GetContent())
	require.Equal(t, "projects/payments/instances/prod/databases/app", checks[0].Result.Results[1].GetTarget())
	require.Equal(t, "dial\ninstances/prod/databases/app failed", checks[0].Result.Results[1].GetContent())
	require.Equal(t, "instances/prod-shared/databases/app", checks[0].Result.Results[2].GetTarget())

	roleGrantUID := int64(302)
	roleGrantIssue, err := s.GetIssue(ctx, &store.FindIssueMessage{Workspace: "ws-main", ProjectIDs: []string{"payments"}, UID: &roleGrantUID})
	require.NoError(t, err)
	require.NotEqual(t, fixedPast, roleGrantIssue.UpdatedAt.UTC(), "rewriting an open role-grant issue must advance updated_at")
	require.Equal(t, "grant on instances/prod", roleGrantIssue.Payload.GetRoleGrant().GetCondition().GetTitle())
	require.Equal(t,
		`(resource.database == "projects/payments/instances/prod/databases/app" || resource.database == 'projects/payments/instances/prod/databases/newly_discovered') && resource.database != "instances/prod-shared/databases/app"`,
		roleGrantIssue.Payload.GetRoleGrant().GetCondition().GetExpression(),
	)

	canceledGrantUID := int64(303)
	canceledGrantIssue, err := s.GetIssue(ctx, &store.FindIssueMessage{Workspace: "ws-main", ProjectIDs: []string{"payments"}, UID: &canceledGrantUID})
	require.NoError(t, err)
	require.Equal(t, fixedPast, canceledGrantIssue.UpdatedAt.UTC())
	require.Equal(t,
		`resource.database == "instances/prod/databases/app" || resource.database == "instances/prod-2/databases/app"`,
		canceledGrantIssue.Payload.GetRoleGrant().GetCondition().GetExpression(),
		"cross-project historical CANCELED role-grant issue must remain unchanged when warned",
	)

	canceledLocalGrantUID := int64(304)
	canceledLocalGrantIssue, err := s.GetIssue(ctx, &store.FindIssueMessage{Workspace: "ws-main", ProjectIDs: []string{"payments"}, UID: &canceledLocalGrantUID})
	require.NoError(t, err)
	require.Equal(t, fixedPast, canceledLocalGrantIssue.UpdatedAt.UTC(), "rewriting a CANCELED role-grant issue must preserve updated_at")
	require.Equal(t,
		`resource.database == "projects/payments/instances/prod/databases/app"`,
		canceledLocalGrantIssue.Payload.GetRoleGrant().GetCondition().GetExpression(),
	)

	changeIssueUID := int64(301)
	doneChangeIssue, err := s.GetIssue(ctx, &store.FindIssueMessage{Workspace: "ws-main", ProjectIDs: []string{"payments"}, UID: &changeIssueUID})
	require.NoError(t, err)
	require.Equal(t, fixedPast, doneChangeIssue.UpdatedAt.UTC())
	comments, err := s.ListIssueComment(ctx, &store.FindIssueCommentMessage{ProjectID: "payments", IssueUID: &changeIssueUID})
	require.NoError(t, err)
	commentByID := make(map[string]*store.IssueCommentMessage, len(comments))
	for _, c := range comments {
		commentByID[c.ResourceID] = c
	}
	planUpdateComment := commentByID["ic-plan-update"]
	require.Equal(t, "human comment mentioning instances/prod/databases/app", planUpdateComment.Payload.GetComment())
	require.Equal(t, "projects/payments/instances/prod", planUpdateComment.Payload.GetPlanUpdate().GetFromSpecs()[0].GetCreateDatabaseConfig().GetTarget())
	require.Equal(t, []string{
		"projects/payments/instances/prod/databases/app",
		"instances/prod-shared/databases/app",
	}, planUpdateComment.Payload.GetPlanUpdate().GetToSpecs()[0].GetChangeDatabaseConfig().GetTargets())

	reviewComment := commentByID["ic-review-finding"]
	require.Equal(t, "index missing on instances/prod", reviewComment.Payload.GetReviewMetadata().GetTitle())
	require.Equal(t, []string{
		"instances/prod-shared/databases/a",
		"projects/payments/instances/prod/databases/z",
	}, reviewComment.Payload.GetReviewMetadata().GetTargets())

	require.Equal(t, []string{
		"instances/prod-shared/databases/z",
		"instances/prod-shared/databases/a",
	}, commentByID["ic-review-unrelated"].Payload.GetReviewMetadata().GetTargets())

	var reviewRunErr string
	require.NoError(t, db.QueryRowContext(ctx, `
		SELECT payload ->> 'error' FROM review_run WHERE project = 'payments' AND issue_id = 301
	`).Scan(&reviewRunErr))
	require.Equal(t, "2 of 2 review units failed:\ninstances/prod/databases/app: metadata not synced; instances/prod-shared/databases/app: timeout", reviewRunErr)

	var taskRunResultJSON string
	require.NoError(t, db.QueryRowContext(ctx, `
		SELECT result::text FROM task_run WHERE project = 'payments' AND id = 501
	`).Scan(&taskRunResultJSON))
	require.JSONEq(t,
		`{"hasPriorBackup":true,"detail":"warning on\ninstances/prod/databases/app while instances/prod-shared/databases/app stayed"}`,
		taskRunResultJSON,
	)

	logs, err := s.ListTaskRunLogs(ctx, "payments", 501)
	require.NoError(t, err)
	require.Len(t, logs, 3, "duplicate-timestamp task_run_log rows must remain 3 rows")
	var foundBackupItemsLog, foundBackupErrLog, foundCommandLog bool
	for _, l := range logs {
		if l.Payload.GetType() == storepb.TaskRunLog_PRIOR_BACKUP_END {
			if len(l.Payload.GetPriorBackupEnd().GetPriorBackupDetail().GetItems()) > 0 {
				foundBackupItemsLog = true
				item := l.Payload.GetPriorBackupEnd().GetPriorBackupDetail().GetItems()[0]
				require.Equal(t, "projects/payments/instances/prod/databases/app", item.GetSourceTable().GetDatabase())
				require.Equal(t, "projects/payments/instances/prod/databases/bbarchive", item.GetTargetTable().GetDatabase())
			} else {
				foundBackupErrLog = true
				require.Equal(t, `backup database "instances/prod/databases/bbdataarchive" not found`, l.Payload.GetPriorBackupEnd().GetError())
			}
		}
		if l.Payload.GetType() == storepb.TaskRunLog_COMMAND_EXECUTE {
			foundCommandLog = true
			require.Contains(t, l.Payload.GetCommandExecute().GetStatement(), "-- instances/prod/databases/app")
		}
	}
	require.True(t, foundBackupItemsLog)
	require.True(t, foundBackupErrLog)
	require.True(t, foundCommandLog)

	// GitOps file paths in revision and release remain unchanged.
	revisions, err := s.ListRevisions(ctx, &store.FindRevisionMessage{InstanceID: "prod"})
	require.NoError(t, err)
	require.Len(t, revisions, 1)
	require.Equal(t, "instances/prod/V001__init.sql", revisions[0].Payload.GetFile())

	grantID := "ag-1"
	grant, err := s.GetAccessGrant(ctx, &store.FindAccessGrantMessage{Workspace: "ws-main", ID: &grantID})
	require.NoError(t, err)
	require.Equal(t, []string{
		"projects/payments/instances/prod/databases/app",
		"instances/prod-shared/databases/app",
	}, grant.Payload.GetTargets())
	require.Equal(t, fixedPast, grant.UpdatedAt.UTC())

	sqPaymentsID := "sq-payments"
	sqPayments, err := s.GetSavedQuery(ctx, &store.FindSavedQueryMessage{
		ProjectIDs: []string{"payments"}, ResourceID: &sqPaymentsID, PrincipalEmail: "dev@example.com",
	})
	require.NoError(t, err)
	require.Equal(t, "projects/payments/instances/prod/databases/app", sqPayments.Database)
	require.Equal(t, fixedPast, sqPayments.UpdatedAt.UTC())

	sqStaleID := "sq-stale-other"
	sqStale, err := s.GetSavedQuery(ctx, &store.FindSavedQueryMessage{
		ProjectIDs: []string{"other"}, ResourceID: &sqStaleID, PrincipalEmail: "dev@example.com",
	})
	require.NoError(t, err)
	require.Empty(t, sqStale.Database)

	sqSharedID := "sq-shared-other"
	sqShared, err := s.GetSavedQuery(ctx, &store.FindSavedQueryMessage{
		ProjectIDs: []string{"other"}, ResourceID: &sqSharedID, PrincipalEmail: "dev@example.com",
	})
	require.NoError(t, err)
	require.Equal(t, "instances/prod-shared/databases/shared_other", sqShared.Database)

	filterQ, err := store.GetListQueryHistoryFilter(`instance == "projects/payments/instances/prod"`)
	require.NoError(t, err)
	paymentsHistories, err := s.ListQueryHistories(ctx, &store.FindQueryHistoryMessage{
		Project: new("payments"),
		FilterQ: filterQ,
	})
	require.NoError(t, err)
	require.Len(t, paymentsHistories, 2)

	wsIAM, err := s.GetWorkspaceIamPolicy(ctx, "ws-main")
	require.NoError(t, err)
	require.Equal(t,
		`resource.database in ["projects/payments/instances/prod/databases/app", "projects/ledger/instances/prod-2/databases/app", "instances/prod-shared/databases/app"]`,
		wsIAM.Policy.Bindings[1].GetCondition().GetExpression(),
	)

	paymentsIAM, err := s.GetProjectIamPolicy(ctx, "ws-main", "payments")
	require.NoError(t, err)
	require.Equal(t,
		`resource.database == "projects/payments/instances/prod/databases/app" && resource.table_name in ["orders"]`,
		paymentsIAM.Policy.Bindings[0].GetCondition().GetExpression(),
	)
	require.NotEqual(t, fmt.Sprintf("%d", fixedPast.UnixMilli()), paymentsIAM.Etag, "IAM policy etag must advance after rewrite")

	auditLogs, err := s.SearchAuditLogs(ctx, &store.AuditLogFind{Workspace: "ws-main"})
	require.NoError(t, err)
	require.Len(t, auditLogs, 2)
	auditResources := []string{auditLogs[0].Payload.GetResource(), auditLogs[1].Payload.GetResource()}
	require.ElementsMatch(t, []string{"instances/prod", "instances/prod/databases/app"}, auditResources)
}

// TestMoveWorkspaceInstancesScriptIAMConditions moves "prod", with its database
// "hr", into "payments" beside a sibling instance "prod-2" that stays in the
// workspace.
func TestMoveWorkspaceInstancesScriptIAMConditions(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		expression string
		// issueStatus stores the expression on a role-grant issue of that
		// status instead of an IAM policy.
		issueStatus string
		// project holds the policy or issue: "payments" (the target, and the
		// default), "other" in the same workspace, or "elsewhere" in another.
		project string
		// workspacePolicy stores the expression on the workspace IAM policy
		// instead of a project's.
		workspacePolicy bool
		// policyToo also stores this expression on the target project's IAM
		// policy, which must end up as want.
		policyToo string
		want      string
		wantError string
		// wantWarning is part of the one warning the move reports; empty
		// means it reports none.
		wantWarning string
	}{
		{
			name:       "equality",
			expression: `resource.database == "instances/prod/databases/app" || resource.database != 'instances/prod/databases/b'`,
			want:       `resource.database == "projects/payments/instances/prod/databases/app" || resource.database != 'projects/payments/instances/prod/databases/b'`,
		},
		{
			name:       "list mixing quotes and a sibling instance",
			expression: `resource.database in ["instances/prod/databases/a", 'instances/prod/databases/b', "instances/prod-2/databases/a", "instances/prod/databases/c"]`,
			want:       `resource.database in ["projects/payments/instances/prod/databases/a", 'projects/payments/instances/prod/databases/b', "instances/prod-2/databases/a", "projects/payments/instances/prod/databases/c"]`,
		},
		{
			name:       "startsWith on the whole instance",
			expression: `resource.database.startsWith("instances/prod/")`,
			want:       `resource.database.startsWith("projects/payments/instances/prod/")`,
		},
		{
			name:       "database name with a quote and a backslash",
			expression: `resource.database in ["instances/prod/databases/a\"b", "instances/prod/databases/c\\d"]`,
			want:       `resource.database in ["projects/payments/instances/prod/databases/a\"b", "projects/payments/instances/prod/databases/c\\d"]`,
		},
		{
			name:       "sibling instance only",
			expression: `resource.database == "instances/prod-2/databases/app"`,
			want:       `resource.database == "instances/prod-2/databases/app"`,
		},
		{
			name:       "prefix shared with a sibling instance",
			expression: `resource.database.startsWith("instances/prod")`,
			wantError:  "IAM condition(s) cannot be carried over to the moved instance(s): instance=prod iam_policy=projects/payments",
		},
		{
			name:       "regular expression",
			expression: `!resource.database.matches("^instances/prod/databases/secret$")`,
			wantError:  "IAM condition(s) cannot be carried over to the moved instance(s): instance=prod iam_policy=projects/payments",
		},
		{
			name:       "literal compared with another attribute",
			expression: `resource.table_name == "instances/prod/databases/app"`,
			wantError:  "IAM condition(s) cannot be carried over to the moved instance(s): instance=prod iam_policy=projects/payments",
		},
		{
			name:       "literal on the left",
			expression: `"instances/prod/databases/app" == resource.database`,
			want:       `"projects/payments/instances/prod/databases/app" == resource.database`,
		},
		{
			name:       "escape spelling the instance",
			expression: `resource.database != "instances/` + "\\" + `u0070rod/databases/app"`,
			want:       `resource.database != "projects/payments/instances/prod/databases/app"`,
		},
		{
			name:       "pattern with an escape spelling the instance",
			expression: `resource.database.matches("^instances/` + "\\" + `x70rod/")`,
			wantError:  "IAM condition(s) cannot be carried over to the moved instance(s): instance=prod iam_policy=projects/payments",
		},
		{
			name:       "prefix shorter than the instance name",
			expression: `resource.database.startsWith("instances/pr")`,
			wantError:  "IAM condition(s) cannot be carried over to the moved instance(s): instance=prod iam_policy=projects/payments",
		},
		{
			name:       "anchored pattern reaching a database without naming the instance",
			expression: `resource.database.matches("^instances/[a-z]+/databases/hr$")`,
			wantError:  "IAM condition(s) cannot be carried over to the moved instance(s): instance=prod iam_policy=projects/payments",
		},
		{
			name:       "prefix covering every workspace instance, in another project",
			expression: `resource.database.startsWith("instances/")`,
			project:    "other",
			want:       `resource.database.startsWith("instances/")`,
		},
		{
			name:            "prefix covering every workspace instance, in the workspace policy",
			expression:      `resource.database.startsWith("instances/")`,
			workspacePolicy: true,
			wantError:       "IAM condition(s) cannot be carried over to the moved instance(s): instance=prod iam_policy=workspaces/ws",
		},
		{
			name:            "equality in the workspace policy",
			expression:      `resource.database == "instances/prod/databases/hr"`,
			workspacePolicy: true,
			want:            `resource.database == "projects/payments/instances/prod/databases/hr"`,
		},
		{
			name:        "open role-grant issue in another project with a prefix covering every workspace instance",
			expression:  `resource.database.startsWith("instances/")`,
			issueStatus: "OPEN",
			project:     "other",
			want:        `resource.database.startsWith("instances/")`,
		},
		{
			name:       "suffix that matches the database under either name",
			expression: `resource.database.endsWith("/databases/hr")`,
			want:       `resource.database.endsWith("/databases/hr")`,
		},
		{
			name:       "policy in another workspace",
			expression: `resource.database != "instances/prod/databases/app"`,
			project:    "elsewhere",
			want:       `resource.database != "instances/prod/databases/app"`,
		},
		{
			name:        "open role-grant issue the move cannot rewrite",
			expression:  `resource.database.matches("^instances/prod/databases/secret$")`,
			issueStatus: "OPEN",
			wantError:   "open role-grant issue(s) hold IAM condition(s) that cannot be carried over to the moved instance(s); cancel (and recreate) them before migrating: instance=prod issue=projects/payments/issues/101",
		},
		{
			name:        "compound open role-grant issue is rejected without partial rewrite",
			expression:  `resource.database.startsWith("instances/prod/") && !resource.database.matches("^instances/prod/databases/pci_.*")`,
			issueStatus: "OPEN",
			wantError:   "open role-grant issue(s) hold IAM condition(s) that cannot be carried over to the moved instance(s); cancel (and recreate) them before migrating: instance=prod issue=projects/payments/issues/101",
		},
		{
			name:        "compound done role-grant issue is left untouched and warned without partial rewrite",
			expression:  `resource.database == "instances/prod/databases/app" || resource.database.matches("^instances/prod/databases/ro_.*")`,
			issueStatus: "DONE",
			want:        `resource.database == "instances/prod/databases/app" || resource.database.matches("^instances/prod/databases/ro_.*")`,
			wantWarning: "role-grant issue projects/payments/issues/101 (DONE) holds a condition for instance prod that the move cannot carry over",
		},
		{
			name:        "open role-grant issue that would stop matching",
			expression:  `resource.database.startsWith("instances/")`,
			issueStatus: "OPEN",
			wantError:   "open role-grant issue(s) hold IAM condition(s) that cannot be carried over to the moved instance(s); cancel (and recreate) them before migrating: instance=prod issue=projects/payments/issues/101",
		},
		{
			name:        "open role-grant issue with an escape",
			expression:  `resource.database == "instances/prod/databases/` + "\\" + `101"`,
			issueStatus: "OPEN",
			want:        `resource.database == "projects/payments/instances/prod/databases/` + "\\" + `101"`,
		},
		{
			name:        "open role-grant issue with an escape in place of the slash",
			expression:  `resource.database != "instances` + "\\" + `u002fprod/databases/secret"`,
			issueStatus: "OPEN",
			want:        `resource.database != "projects/payments/instances/prod/databases/secret"`,
		},
		{
			name:       "written against the new name before the move",
			expression: `resource.database == "projects/payments/instances/prod/databases/hr"`,
			wantError:  "IAM condition(s) cannot be carried over to the moved instance(s): instance=prod iam_policy=projects/payments",
		},
		{
			name:       "substring of the target project's name",
			expression: `resource.database.contains("payments")`,
			wantError:  "IAM condition(s) cannot be carried over to the moved instance(s): instance=prod iam_policy=projects/payments",
		},
		{
			name:       "function the move does not evaluate, in another project",
			expression: `resource.database.indexOf("instances/") != 0`,
			project:    "other",
			want:       `resource.database.indexOf("instances/") != 0`,
		},
		{
			name:       "pattern naming the instance, in another project",
			expression: `resource.database.matches("^instances/prod/databases/hr$")`,
			project:    "other",
			wantError:  "another project's IAM policy condition references moved instance(s)",
		},
		{
			name:       "pattern not naming the instance, in another project",
			expression: `resource.database.matches("/databases/hr$")`,
			project:    "other",
			want:       `resource.database.matches("/databases/hr$")`,
		},
		{
			name:       "unanchored pattern in the target project fails closed",
			expression: `resource.database.matches("/databases/hr$")`,
			wantError:  "IAM condition(s) cannot be carried over to the moved instance(s): instance=prod iam_policy=projects/payments",
		},
		{
			name:        "approved role-grant issue is rewritten",
			expression:  `resource.database == "instances/prod/databases/app"`,
			issueStatus: "DONE",
			want:        `resource.database == "projects/payments/instances/prod/databases/app"`,
		},
		{
			name:        "canceled role-grant issue is rewritten",
			expression:  `resource.database in ["instances/prod/databases/app"]`,
			issueStatus: "CANCELED",
			want:        `resource.database in ["projects/payments/instances/prod/databases/app"]`,
		},
		{
			name:        "approved role-grant issue the move cannot rewrite",
			expression:  `resource.database.matches("^instances/prod/databases/secret$")`,
			issueStatus: "DONE",
			want:        `resource.database.matches("^instances/prod/databases/secret$")`,
			wantWarning: "role-grant issue projects/payments/issues/101 (DONE) holds a condition for instance prod",
		},
		{
			name:        "approved role-grant issue that already holds the name a policy is rewritten to",
			expression:  `resource.database == "projects/payments/instances/prod/databases/hr"`,
			issueStatus: "DONE",
			project:     "other",
			policyToo:   `resource.database == "instances/prod/databases/hr"`,
			want:        `resource.database == "projects/payments/instances/prod/databases/hr"`,
			wantWarning: "role-grant issue projects/other/issues/101 (DONE) holds a condition for instance prod",
		},
		{
			name:        "canceled role-grant issue in another project is left untouched and warned",
			expression:  `resource.database == "instances/prod/databases/app"`,
			issueStatus: "CANCELED",
			project:     "other",
			want:        `resource.database == "instances/prod/databases/app"`,
			wantWarning: "role-grant issue projects/other/issues/101 (CANCELED) holds a condition for instance prod that the move cannot carry over",
		},
		{
			name:        "open role-grant issue in another project is rejected",
			expression:  `resource.database == "instances/prod/databases/app"`,
			issueStatus: "OPEN",
			project:     "other",
			wantError:   "open role-grant issue(s) hold IAM condition(s) that cannot be carried over to the moved instance(s); cancel (and recreate) them before migrating: instance=prod issue=projects/other/issues/101",
		},
		{
			name:        "open role-grant issue in another project with generic workspace prefix does not warn",
			expression:  `resource.database.startsWith("instances/")`,
			issueStatus: "OPEN",
			project:     "other",
			want:        `resource.database.startsWith("instances/")`,
		},
		{
			name:        "open role-grant issue in another project the move cannot rewrite is rejected",
			expression:  `resource.database.matches("^instances/prod/databases/secret$")`,
			issueStatus: "OPEN",
			project:     "other",
			wantError:   "open role-grant issue(s) hold IAM condition(s) that cannot be carried over to the moved instance(s); cancel (and recreate) them before migrating: instance=prod issue=projects/other/issues/101",
		},
		{
			name:        "role-grant issue in another workspace",
			expression:  `resource.database == "instances/prod/databases/app"`,
			issueStatus: "OPEN",
			project:     "elsewhere",
			want:        `resource.database == "instances/prod/databases/app"`,
		},
		{
			name:        "approved role-grant issue in another project is left untouched and warned",
			expression:  `resource.database == "instances/prod/databases/app"`,
			issueStatus: "DONE",
			project:     "other",
			want:        `resource.database == "instances/prod/databases/app"`,
			wantWarning: "role-grant issue projects/other/issues/101 (DONE) holds a condition for instance prod that the move cannot carry over",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			t.Cleanup(cancel)
			db, _, dsn := testcontainer.NewMetadataDB(t)
			pinSchemaVersionForMoveScript(ctx, t, db, "3.24.2")

			_, err := db.ExecContext(ctx, `
				INSERT INTO workspace (resource_id) VALUES ('ws'), ('ws-2');
				INSERT INTO principal (name, email, password_hash) VALUES ('Dev', 'dev@example.com', 'hash');
				INSERT INTO project (resource_id, workspace, name) VALUES
					('default-ws', 'ws', 'Default'),
					('payments', 'ws', 'Payments'),
					('other', 'ws', 'Other'),
					('elsewhere', 'ws-2', 'Elsewhere');
				INSERT INTO instance (resource_id, workspace, metadata) VALUES
					('prod', 'ws', '{"engine":"POSTGRES","dataSources":[{"id":"admin","type":"ADMIN"}]}'),
					('prod-2', 'ws', '{"engine":"POSTGRES","dataSources":[{"id":"admin","type":"ADMIN"}]}');
				INSERT INTO db (instance, name, project) VALUES ('prod', 'hr', 'payments');
			`)
			require.NoError(t, err)

			project := tc.project
			if project == "" {
				project = "payments"
			}
			var workspace string
			require.NoError(t, db.QueryRowContext(ctx, `SELECT workspace FROM project WHERE resource_id = $1`, project).Scan(&workspace))

			var readStored string
			readArgs := []any{workspace, project}
			if tc.workspacePolicy {
				readStored = `SELECT payload #>> '{bindings,0,condition,expression}' FROM policy WHERE workspace = $1 AND resource_type = 'WORKSPACE' AND type = 'IAM'`
				readArgs = []any{workspace}
				_, err = db.ExecContext(ctx, `
					INSERT INTO policy (workspace, resource_type, resource, type, payload) VALUES
						($1, 'WORKSPACE', 'workspaces/' || $1, 'IAM', jsonb_build_object('bindings', jsonb_build_array(jsonb_build_object(
							'role', 'roles/sqlEditorUser',
							'members', jsonb_build_array('users/dev@example.com'),
							'condition', jsonb_build_object('expression', $2::text)
						))))
				`, workspace, tc.expression)
			} else if tc.issueStatus == "" {
				readStored = `SELECT payload #>> '{bindings,0,condition,expression}' FROM policy WHERE workspace = $1 AND resource_type = 'PROJECT' AND resource = 'projects/' || $2 AND type = 'IAM'`
				_, err = db.ExecContext(ctx, `
					INSERT INTO policy (workspace, resource_type, resource, type, payload) VALUES
						($1, 'PROJECT', 'projects/' || $2, 'IAM', jsonb_build_object('bindings', jsonb_build_array(jsonb_build_object(
							'role', 'roles/sqlEditorUser',
							'members', jsonb_build_array('users/dev@example.com'),
							'condition', jsonb_build_object('expression', $3::text)
						))))
				`, workspace, project, tc.expression)
			} else {
				readStored = `SELECT i.payload #>> '{roleGrant,condition,expression}' FROM issue i JOIN project p ON p.resource_id = i.project WHERE p.workspace = $1 AND i.project = $2 AND i.id = 101`
				_, err = db.ExecContext(ctx, `
					INSERT INTO issue (id, creator, project, name, status, type, payload) VALUES
						(101, 'dev@example.com', $1, 'rg', $2, 'ROLE_GRANT', jsonb_build_object('roleGrant', jsonb_build_object(
							'condition', jsonb_build_object('expression', $3::text)
						)))
				`, project, tc.issueStatus, tc.expression)
			}
			require.NoError(t, err)

			const readTargetPolicy = `SELECT payload #>> '{bindings,0,condition,expression}' FROM policy WHERE workspace = 'ws' AND resource_type = 'PROJECT' AND resource = 'projects/payments' AND type = 'IAM'`
			if tc.policyToo != "" {
				_, err = db.ExecContext(ctx, `
					INSERT INTO policy (workspace, resource_type, resource, type, payload) VALUES
						('ws', 'PROJECT', 'projects/payments', 'IAM', jsonb_build_object('bindings', jsonb_build_array(jsonb_build_object(
							'role', 'roles/sqlEditorUser',
							'members', jsonb_build_array('users/dev@example.com'),
							'condition', jsonb_build_object('expression', $1::text)
						))))
				`, tc.policyToo)
				require.NoError(t, err)
			}

			before := snapshotMoveScriptTables(ctx, t, db)
			result, err := runInstanceMoveResult(ctx, t, dsn, true, []instanceMovePair{
				{instanceID: "prod", projectID: "payments"},
			})
			if tc.wantError != "" {
				require.ErrorContains(t, err, tc.wantError)
				require.Equal(t, before, snapshotMoveScriptTables(ctx, t, db))
				return
			}
			require.NoError(t, err)
			if tc.wantWarning == "" {
				require.Empty(t, result.Warnings)
			} else {
				require.Len(t, result.Warnings, 1)
				require.Contains(t, result.Warnings[0], tc.wantWarning)
			}
			var got string
			require.NoError(t, db.QueryRowContext(ctx, readStored, readArgs...).Scan(&got))
			require.Equal(t, tc.want, got)
			if tc.policyToo != "" {
				require.NoError(t, db.QueryRowContext(ctx, readTargetPolicy).Scan(&got))
				require.Equal(t, tc.want, got)
			}
		})
	}
}

func TestMoveWorkspaceInstancesScriptSupportedVersions(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		version   string
		wantError string
	}{
		{name: "3.23.0 schema (3.23.5)", version: "3.23.5"},
		{name: "3.24.0 schema (3.24.2)", version: "3.24.2"},
		{name: "pre-3.23 schema rejected", version: "3.22.14", wantError: "unsupported metadata schema version 3.22.14"},
		{name: "3.23 schema before its last migration rejected", version: "3.23.4", wantError: "unsupported metadata schema version 3.23.4"},
		{name: "later major schema rejected", version: "4.0.0", wantError: "unsupported metadata schema version 4.0.0"},
		{name: "later minor schema rejected", version: "3.25.0", wantError: "unsupported metadata schema version 3.25.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			t.Cleanup(cancel)
			db, _, dsn := testcontainer.NewMetadataDB(t)
			pinSchemaVersionForMoveScript(ctx, t, db, tc.version)

			_, err := db.ExecContext(ctx, `
				INSERT INTO workspace (resource_id) VALUES ('ws');
				INSERT INTO project (resource_id, workspace, name) VALUES
					('default-ws', 'ws', 'Default'),
					('target', 'ws', 'Target');
				INSERT INTO instance (resource_id, workspace, metadata) VALUES
					('inst-1', 'ws', '{"engine":"POSTGRES","dataSources":[{"id":"admin","type":"ADMIN"}]}');
			`)
			require.NoError(t, err)

			_, _, err = runInstanceMove(ctx, t, dsn, true, []instanceMovePair{
				{instanceID: "inst-1", projectID: "target"},
			})
			if tc.wantError != "" {
				require.ErrorContains(t, err, tc.wantError)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestMoveWorkspaceInstancesScriptPreflightRejections(t *testing.T) {
	t.Parallel()

	seedBase := func(ctx context.Context, t *testing.T, db *sql.DB) {
		t.Helper()
		pinSchemaVersionForMoveScript(ctx, t, db, "3.24.2")
		_, err := db.ExecContext(ctx, `
			INSERT INTO workspace (resource_id) VALUES ('ws');
			INSERT INTO principal (name, email, password_hash) VALUES ('Admin', 'admin@example.com', 'hash');
			INSERT INTO project (resource_id, workspace, name, deleted) VALUES
				('default-ws', 'ws', 'Default', FALSE),
				('default', 'ws', 'Legacy Default', FALSE),
				('payments', 'ws', 'Payments', FALSE),
				('other', 'ws', 'Other', FALSE),
				('archived-proj', 'ws', 'Archived', TRUE);
			INSERT INTO instance (resource_id, workspace, project, deleted, metadata) VALUES
				('prod', 'ws', NULL, FALSE, '{"engine":"POSTGRES","dataSources":[{"id":"admin","type":"ADMIN"}]}'),
				('archived-inst', 'ws', NULL, TRUE, '{"engine":"POSTGRES","dataSources":[{"id":"admin","type":"ADMIN"}]}'),
				('already-proj', 'ws', 'payments', FALSE, '{"engine":"POSTGRES","dataSources":[{"id":"admin","type":"ADMIN"}]}'),
				('test-sample-instance', 'ws', NULL, FALSE, '{"engine":"POSTGRES","dataSources":[{"id":"admin","type":"ADMIN"}]}'),
				('reserved-sample', 'ws', NULL, FALSE, '{"engine":"POSTGRES","dataSources":[{"id":"admin","type":"ADMIN"}]}');
			INSERT INTO db (instance, name, project) VALUES ('prod', 'app', 'payments');
		`)
		require.NoError(t, err)
	}

	cases := []struct {
		name      string
		pairs     []instanceMovePair
		setupSQL  string
		wantError string
	}{
		{
			name:      "empty mapping",
			pairs:     nil,
			wantError: "no instance to move",
		},
		{
			name:      "prefixed instance_id rejected",
			pairs:     []instanceMovePair{{instanceID: "instances/prod", projectID: "payments"}},
			wantError: "pass bare resource IDs without prefixes",
		},
		{
			name:      "prefixed project_id rejected",
			pairs:     []instanceMovePair{{instanceID: "prod", projectID: "projects/payments"}},
			wantError: "pass bare resource IDs without prefixes",
		},
		{
			name: "duplicate instance_id rejected",
			pairs: []instanceMovePair{
				{instanceID: "prod", projectID: "payments"},
				{instanceID: "prod", projectID: "other"},
			},
			wantError: "instance(s) named more than once: prod",
		},
		{
			name:      "live replica heartbeat rejected",
			pairs:     []instanceMovePair{{instanceID: "prod", projectID: "payments"}},
			setupSQL:  `INSERT INTO replica_heartbeat (replica_id, last_heartbeat) VALUES ('live-pod-1', now());`,
			wantError: "active replica_heartbeat row(s) within 35s",
		},
		{
			name:      "missing instance rejected",
			pairs:     []instanceMovePair{{instanceID: "missing-inst", projectID: "payments"}},
			wantError: "instance(s) not found in metadata database: missing-inst",
		},
		{
			name:      "archived instance rejected",
			pairs:     []instanceMovePair{{instanceID: "archived-inst", projectID: "payments"}},
			wantError: "archived (deleted) instance(s) cannot be moved",
		},
		{
			name:      "already project-scoped instance rejected",
			pairs:     []instanceMovePair{{instanceID: "already-proj", projectID: "payments"}},
			wantError: "instance(s) are already project-scoped: already-proj",
		},
		{
			name:      "legacy sample instance rejected",
			pairs:     []instanceMovePair{{instanceID: "test-sample-instance", projectID: "payments"}},
			wantError: "sample instance(s) are managed by Bytebase sample lifecycle",
		},
		{
			name:  "unrolled-out database-group plan rejected when reassigning default-project database",
			pairs: []instanceMovePair{{instanceID: "prod", projectID: "payments"}},
			setupSQL: `
				INSERT INTO db (instance, name, project) VALUES ('prod', 'unassigned_db', 'default-ws');
				INSERT INTO plan (id, creator, project, name, description, config) VALUES
					(101, 'admin@example.com', 'payments', 'p', '', '{"specs":[{"id":"s1","changeDatabaseConfig":{"targets":["projects/payments/databaseGroups/all"]}}]}');
			`,
			wantError: "unrolled-out plan(s) in target project(s) target database group(s)",
		},
		{
			name:      "sample_instance_setup reservation rejected",
			pairs:     []instanceMovePair{{instanceID: "reserved-sample", projectID: "payments"}},
			setupSQL:  `INSERT INTO sample_instance_setup (workspace, replica_id, payload) VALUES ('ws', 'r1', '{"instances":[{"instanceId":"reserved-sample"}]}');`,
			wantError: "sample instance(s) are managed by Bytebase sample lifecycle",
		},
		{
			name:      "missing target project rejected",
			pairs:     []instanceMovePair{{instanceID: "prod", projectID: "no-such-proj"}},
			wantError: "target project(s) not found",
		},
		{
			name:      "archived target project rejected",
			pairs:     []instanceMovePair{{instanceID: "prod", projectID: "archived-proj"}},
			wantError: "target project(s) are archived (deleted)",
		},
		{
			name:      "default-{workspace} target project rejected",
			pairs:     []instanceMovePair{{instanceID: "prod", projectID: "default-ws"}},
			wantError: "the default project cannot own project instances",
		},
		{
			name:      "legacy default target project rejected",
			pairs:     []instanceMovePair{{instanceID: "prod", projectID: "default"}},
			wantError: "the default project cannot own project instances",
		},
		{
			name:  "database assigned to another non-default project rejected before transient group plan or task_run checks",
			pairs: []instanceMovePair{{instanceID: "prod", projectID: "payments"}},
			setupSQL: `
				INSERT INTO db (instance, name, project) VALUES ('prod', 'other_db', 'other');
				INSERT INTO plan (id, creator, project, name, description, config) VALUES
					(101, 'admin@example.com', 'payments', 'p', '', '{"specs":[{"id":"s1","changeDatabaseConfig":{"targets":["projects/payments/databaseGroups/all"]}}]}');
				INSERT INTO task (id, project, plan_id, instance, db_name, type) VALUES (201, 'payments', 101, 'prod', 'app', 'DATABASE_MIGRATE');
				INSERT INTO task_run (id, project, task_id, attempt, status) VALUES (301, 'payments', 201, 1, 'RUNNING');
			`,
			wantError: "moved instance(s) contain database(s) assigned to other non-default project(s)",
		},
		{
			name:  "active task_run rejected",
			pairs: []instanceMovePair{{instanceID: "prod", projectID: "payments"}},
			setupSQL: `
				INSERT INTO plan (id, creator, project, name, description) VALUES (101, 'admin@example.com', 'payments', 'p', '');
				INSERT INTO task (id, project, plan_id, instance, db_name, type) VALUES (201, 'payments', 101, 'prod', 'app', 'DATABASE_MIGRATE');
				INSERT INTO task_run (id, project, task_id, attempt, status) VALUES (301, 'payments', 201, 1, 'RUNNING');
			`,
			wantError: "active task_run(s) exist on instance(s) being moved",
		},
		{
			name:  "active plan_check_run rejected",
			pairs: []instanceMovePair{{instanceID: "prod", projectID: "payments"}},
			setupSQL: `
				INSERT INTO plan (id, creator, project, name, description, config) VALUES
					(101, 'admin@example.com', 'payments', 'p', '', '{"specs":[{"id":"s1","changeDatabaseConfig":{"targets":["instances/prod/databases/app"]}}]}');
				INSERT INTO plan_check_run (id, project, plan_id, status) VALUES (201, 'payments', 101, 'RUNNING');
			`,
			wantError: "active plan_check_run(s) exist on plan(s) targeting moved instance(s)",
		},
		{
			name:  "active plan_check_run on a database-group plan rejected",
			pairs: []instanceMovePair{{instanceID: "prod", projectID: "payments"}},
			setupSQL: `
				INSERT INTO plan (id, creator, project, name, description, config) VALUES
					(101, 'admin@example.com', 'payments', 'p', '', '{"specs":[{"id":"s1","changeDatabaseConfig":{"targets":["projects/payments/databaseGroups/all"]}}]}');
				INSERT INTO plan_check_run (id, project, plan_id, status) VALUES (201, 'payments', 101, 'RUNNING');
			`,
			wantError: "active plan_check_run(s) exist on plan(s) targeting moved instance(s)",
		},
		{
			name:  "active review_run on a database-group plan rejected",
			pairs: []instanceMovePair{{instanceID: "prod", projectID: "payments"}},
			setupSQL: `
				INSERT INTO plan (id, creator, project, name, description, config) VALUES
					(101, 'admin@example.com', 'payments', 'p', '', '{"specs":[{"id":"s1","changeDatabaseConfig":{"targets":["projects/payments/databaseGroups/all"]}}]}');
				INSERT INTO issue (id, creator, project, plan_id, name, status, type) VALUES
					(201, 'admin@example.com', 'payments', 101, 'iss', 'OPEN', 'DATABASE_CHANGE');
				INSERT INTO review_run (project, issue_id, status) VALUES ('payments', 201, 'AVAILABLE');
			`,
			wantError: "active review_run(s) exist on issue(s) targeting moved instance(s)",
		},
		{
			name:  "active review_run rejected",
			pairs: []instanceMovePair{{instanceID: "prod", projectID: "payments"}},
			setupSQL: `
				INSERT INTO plan (id, creator, project, name, description, config) VALUES
					(101, 'admin@example.com', 'payments', 'p', '', '{"specs":[{"id":"s1","changeDatabaseConfig":{"targets":["instances/prod/databases/app"]}}]}');
				INSERT INTO issue (id, creator, project, plan_id, name, status, type) VALUES
					(201, 'admin@example.com', 'payments', 101, 'iss', 'OPEN', 'DATABASE_CHANGE');
				INSERT INTO review_run (project, issue_id, status) VALUES ('payments', 201, 'AVAILABLE');
			`,
			wantError: "active review_run(s) exist on issue(s) targeting moved instance(s)",
		},
		{
			name:  "cross-project task rejected",
			pairs: []instanceMovePair{{instanceID: "prod", projectID: "payments"}},
			setupSQL: `
				INSERT INTO plan (id, creator, project, name, description) VALUES (101, 'admin@example.com', 'other', 'p', '');
				INSERT INTO task (id, project, plan_id, instance, db_name, type) VALUES (201, 'other', 101, 'prod', 'app', 'DATABASE_MIGRATE');
			`,
			wantError: "cross-project task history exists on moved instance(s)",
		},
		{
			name:  "cross-project plan rejected",
			pairs: []instanceMovePair{{instanceID: "prod", projectID: "payments"}},
			setupSQL: `
				INSERT INTO plan (id, creator, project, name, description, config) VALUES
					(101, 'admin@example.com', 'other', 'p', '', '{"specs":[{"id":"s1","createDatabaseConfig":{"target":"instances/prod","database":"d"}}]}');
			`,
			wantError: "cross-project plan(s) reference moved instance(s)",
		},
		{
			name:  "default-project plan rejected",
			pairs: []instanceMovePair{{instanceID: "prod", projectID: "payments"}},
			setupSQL: `
				INSERT INTO plan (id, creator, project, name, description, config) VALUES
					(101, 'admin@example.com', 'default-ws', 'p', '', '{"specs":[{"id":"s1","changeDatabaseConfig":{"targets":["instances/prod/databases/app"]}}]}');
			`,
			wantError: "cross-project plan(s) reference moved instance(s)",
		},
		{
			name:  "cross-project plan_check_run rejected",
			pairs: []instanceMovePair{{instanceID: "prod", projectID: "payments"}},
			setupSQL: `
				INSERT INTO plan (id, creator, project, name, description) VALUES (101, 'admin@example.com', 'other', 'p', '');
				INSERT INTO plan_check_run (id, project, plan_id, status, result) VALUES
					(201, 'other', 101, 'DONE', '{"results":[{"status":"WARNING","target":"instances/prod/databases/app"}]}');
			`,
			wantError: "cross-project plan_check_run(s) reference moved instance(s)",
		},
		{
			name:  "cross-project issue_comment rejected",
			pairs: []instanceMovePair{{instanceID: "prod", projectID: "payments"}},
			setupSQL: `
				INSERT INTO issue (id, creator, project, name, status, type) VALUES
					(101, 'admin@example.com', 'other', 'iss', 'DONE', 'DATABASE_CHANGE');
				INSERT INTO issue_comment (resource_id, project, issue_id, payload) VALUES
					('ic-cross', 'other', 101, '{"reviewMetadata":{"targets":["instances/prod/databases/app"]}}');
			`,
			wantError: "cross-project issue_comment(s) reference moved instance(s)",
		},
		{
			name: "instances of two workspaces rejected",
			pairs: []instanceMovePair{
				{instanceID: "prod", projectID: "payments"},
				{instanceID: "stage", projectID: "elsewhere"},
			},
			setupSQL: `
				INSERT INTO workspace (resource_id) VALUES ('ws-2');
				INSERT INTO project (resource_id, workspace, name) VALUES ('elsewhere', 'ws-2', 'Elsewhere');
				INSERT INTO instance (resource_id, workspace, metadata) VALUES
					('stage', 'ws-2', '{"engine":"POSTGRES","dataSources":[{"id":"admin","type":"ADMIN"}]}');
			`,
			wantError: "instances of more than one workspace cannot be moved in one run",
		},
		{
			name:  "cross-project access_grant rejected",
			pairs: []instanceMovePair{{instanceID: "prod", projectID: "payments"}},
			setupSQL: `
				INSERT INTO access_grant (id, project, creator, status, payload) VALUES
					('ag-cross', 'other', 'admin@example.com', 'ACTIVE', '{"targets":["instances/prod/databases/app"]}');
			`,
			wantError: "cross-project access_grant(s) reference moved instance(s)",
		},
		{
			name:  "cross-project non-default query_history rejected",
			pairs: []instanceMovePair{{instanceID: "prod", projectID: "payments"}},
			setupSQL: `
				INSERT INTO query_history (creator, project, database, statement, type) VALUES
					('admin@example.com', 'other', 'instances/prod/databases/app', 'SELECT 1;', 'QUERY');
			`,
			wantError: "query_history in other non-default project(s) references moved instance(s)",
		},
		{
			name:  "another project IAM policy condition rejected",
			pairs: []instanceMovePair{{instanceID: "prod", projectID: "payments"}},
			setupSQL: `
				INSERT INTO policy (workspace, resource_type, resource, type, payload) VALUES
					('ws', 'PROJECT', 'projects/other', 'IAM', '{"bindings":[{"role":"roles/sqlEditorUser","members":["users/admin@example.com"],"condition":{"expression":"resource.database == \"instances/prod/databases/app\""}}]}');
			`,
			wantError: "another project's IAM policy condition references moved instance(s)",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			t.Cleanup(cancel)
			db, _, dsn := testcontainer.NewMetadataDB(t)
			seedBase(ctx, t, db)
			if tc.setupSQL != "" {
				_, err := db.ExecContext(ctx, tc.setupSQL)
				require.NoError(t, err)
			}

			_, _, err := runInstanceMove(ctx, t, dsn, true, tc.pairs)
			require.ErrorContains(t, err, tc.wantError)

			var proj sql.NullString
			require.NoError(t, db.QueryRowContext(ctx, `SELECT project FROM instance WHERE resource_id = 'prod'`).Scan(&proj))
			require.False(t, proj.Valid)
		})
	}
}

func TestMoveWorkspaceInstancesScriptWarningsIsolationAndLocking(t *testing.T) {
	t.Parallel()
	require.Equal(t, int64(store.AdvisoryLockKeyMigration), instancemove.MigrationAdvisoryLockKey)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	db, s, dsn := testcontainer.NewMetadataDB(t)
	pinSchemaVersionForMoveScript(ctx, t, db, "3.24.2")

	_, err := db.ExecContext(ctx, `
		INSERT INTO workspace (resource_id) VALUES ('ws-1'), ('ws-2');
		INSERT INTO principal (name, email, password_hash) VALUES ('Admin', 'admin@example.com', 'hash');
		INSERT INTO project (resource_id, workspace, name) VALUES
			('default-ws-1', 'ws-1', 'Default 1'),
			('payments', 'ws-1', 'Payments'),
			('other-ws-1', 'ws-1', 'Other 1'),
			('default-ws-2', 'ws-2', 'Default 2'),
			('foreign-proj', 'ws-2', 'Foreign');
		INSERT INTO instance (resource_id, workspace, metadata) VALUES
			('prod', 'ws-1', '{"engine":"POSTGRES","dataSources":[{"id":"admin","type":"ADMIN"}]}');
		INSERT INTO db (instance, name, deleted, project) VALUES
			('prod', 'app', FALSE, 'payments'),
			('prod', 'unassigned', FALSE, 'default-ws-1'),
			('prod', 'excluded_other', TRUE, 'other-ws-1');
		INSERT INTO db_group (project, resource_id, name, expression) VALUES
			('payments', 'all-dbs', 'All DBs', '{"expression":"true"}');
		INSERT INTO role (resource_id, workspace, name, description, permissions) VALUES
			('custom-inst-mgr', 'ws-1', 'Custom Instance Mgr', '', '{"permissions":["bb.instances.update"]}'),
			('custom-sql-only', 'ws-1', 'Custom SQL Only', '', '{"permissions":["bb.sql.select"]}'),
			('foreign-inst-mgr', 'ws-2', 'Foreign Instance Mgr', '', '{"permissions":["bb.instances.delete"]}');
		INSERT INTO policy (workspace, resource_type, resource, type, payload) VALUES
			('ws-1', 'PROJECT', 'projects/payments', 'IAM', '{"bindings":[
				{"role":"roles/projectOwner","members":["users/admin@example.com"],"condition":{"expression":"resource.database == \"instances/prod/databases/app\""}},
				{"role":"roles/projectOwner","members":["users/admin@example.com"],"condition":{"expression":"request.time < timestamp(\"2035-01-01T00:00:00Z\")"}},
				{"role":"roles/projectOwner","members":["users/admin@example.com"],"condition":{"expression":"resource.environment_id in []"}},
				{"role":"roles/workspaceDBA","members":["users/admin@example.com"],"condition":{"expression":"resource.environment_id in [\"prod\"]"}},
				{"role":"roles/custom-inst-mgr","members":["users/admin@example.com"],"condition":{"expression":"resource.table_name == \"orders\""}},
				{"role":"roles/custom-sql-only","members":["users/admin@example.com"],"condition":{"expression":"resource.table_name == \"orders\""}},
				{"role":"roles/foreign-inst-mgr","members":["users/admin@example.com"],"condition":{"expression":"resource.table_name == \"orders\""}}
			]}');

		-- Historical records in ws-2 from a previously purged instance that shared
		-- the ID "prod" must neither block ws-1 nor be modified by ws-1's move.
		INSERT INTO sample_instance_setup (workspace, replica_id, activated_at, deleted_at, payload) VALUES
			('ws-2', 'r1', now(), now(), '{"instances":[{"instanceId":"prod"}]}');
		INSERT INTO plan (id, creator, project, name, description, config) VALUES
			(101, 'admin@example.com', 'foreign-proj', 'Foreign plan', '', '{"specs":[{"id":"s1","changeDatabaseConfig":{"targets":["instances/prod/databases/app"]}}]}');
		INSERT INTO saved_query (resource_id, creator, project, name, statement, payload) VALUES
			('sq-foreign', 'admin@example.com', 'foreign-proj', 'Foreign SQ', 'SELECT 1;', '{"database":"instances/prod/databases/app"}');
		INSERT INTO query_history (resource_id, creator, project, database, statement, type) VALUES
			('qh-foreign', 'admin@example.com', 'foreign-proj', 'instances/prod/databases/app', 'SELECT 1;', 'QUERY');
	`)
	require.NoError(t, err)

	_, err = s.CreatePolicy(ctx, &store.PolicyMessage{
		Workspace:    "ws-1",
		ResourceType: storepb.Policy_PROJECT,
		Resource:     "projects/payments",
		Type:         storepb.Policy_MASKING_EXEMPTION,
		Payload:      `{"exemptions":[]}`,
		Enforce:      true,
	})
	require.NoError(t, err)

	// A live replica heartbeat must fail during preflight before LOCK TABLE,
	// without stalling behind concurrent readers on metadata tables.
	shareTx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = shareTx.Rollback() }()
	_, err = shareTx.ExecContext(ctx, `SELECT 1 FROM workspace WHERE resource_id = 'ws-1' FOR SHARE`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO replica_heartbeat (replica_id, last_heartbeat) VALUES ('live-replica', now())`)
	require.NoError(t, err)

	liveCtx, liveCancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer liveCancel()
	_, err = instancemove.Run(liveCtx, db, instancemove.Options{
		Moves: []instancemove.Move{{InstanceID: "prod", ProjectID: "payments"}},
		Apply: false,
	})
	require.ErrorContains(t, err, "active replica_heartbeat row(s) within 35s")
	_, err = db.ExecContext(ctx, `DELETE FROM replica_heartbeat WHERE replica_id = 'live-replica'`)
	require.NoError(t, err)
	require.NoError(t, shareTx.Rollback())

	// Holding the migration advisory lock on another session must block/fail the move.
	lockConn, err := db.Conn(ctx)
	require.NoError(t, err)
	defer lockConn.Close()
	_, err = lockConn.ExecContext(ctx, `SELECT pg_advisory_lock($1)`, int64(store.AdvisoryLockKeyMigration))
	require.NoError(t, err)

	shortCtx, shortCancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer shortCancel()
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	singleConnDB, err := sql.Open("pgx", dsn+sep+"search_path=")
	require.NoError(t, err)
	defer singleConnDB.Close()
	singleConnDB.SetMaxOpenConns(1)

	_, err = instancemove.Run(shortCtx, singleConnDB, instancemove.Options{
		Moves: []instancemove.Move{{InstanceID: "prod", ProjectID: "payments"}},
		Apply: true,
	})
	require.ErrorContains(t, err, "failed to acquire the Bytebase migration lock")

	_, err = lockConn.ExecContext(ctx, `SELECT pg_advisory_unlock($1)`, int64(store.AdvisoryLockKeyMigration))
	require.NoError(t, err)

	// Once released, both dry-run and apply succeed on a MaxOpenConns(1) pool even with empty search_path.
	dryRes, err := instancemove.Run(ctx, singleConnDB, instancemove.Options{
		Moves: []instancemove.Move{{InstanceID: "prod", ProjectID: "payments"}},
		Apply: false,
	})
	require.NoError(t, err)
	require.Len(t, dryRes.Warnings, 5)

	applyRes, err := instancemove.Run(ctx, singleConnDB, instancemove.Options{
		Moves: []instancemove.Move{{InstanceID: "prod", ProjectID: "payments"}},
		Apply: true,
	})
	require.NoError(t, err)
	require.Equal(t, dryRes.Warnings, applyRes.Warnings)
	require.Contains(t, applyRes.Warnings[0], "defines database group(s)")
	require.Contains(t, applyRes.Warnings[1], "MASKING_EXEMPTION")
	require.Contains(t, applyRes.Warnings[2], "reassigns archived or sync-excluded database excluded_other from projects/other-ws-1")
	require.Contains(t, applyRes.Warnings[3], "conditional binding for roles/custom-inst-mgr")
	require.Contains(t, applyRes.Warnings[4], "conditional binding for roles/projectOwner")

	var foreignSQDB, foreignQHDB string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT payload ->> 'database' FROM saved_query WHERE resource_id = 'sq-foreign'`).Scan(&foreignSQDB))
	require.Equal(t, "instances/prod/databases/app", foreignSQDB, "ws-2 saved_query must not be cleared by ws-1 move")
	require.NoError(t, db.QueryRowContext(ctx, `SELECT database FROM query_history WHERE resource_id = 'qh-foreign'`).Scan(&foreignQHDB))
	require.Equal(t, "instances/prod/databases/app", foreignQHDB, "ws-2 query_history must not be rewritten by ws-1 move")
}
