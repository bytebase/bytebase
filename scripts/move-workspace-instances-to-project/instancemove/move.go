// Package instancemove moves workspace-scoped instances into projects by
// rewriting the Bytebase metadata database while Bytebase is stopped.
package instancemove

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/pkg/errors"
)

// MigrationAdvisoryLockKey matches store.AdvisoryLockKeyMigration in
// backend/store/advisory_lock.go so an offline move serializes against schema
// migrations without importing backend/store into the standalone binary.
const MigrationAdvisoryLockKey int64 = 1002

//go:embed move.sql
var moveSQL string

// Move names one instance and the project it moves into, as bare resource IDs.
type Move struct {
	InstanceID string `json:"instance_id"`
	ProjectID  string `json:"project_id"`
}

// Options configures a run.
type Options struct {
	Moves []Move
	// Apply commits the move. Without it every check and rewrite runs and is
	// rolled back.
	Apply bool
}

// InstanceSummary describes one moved instance.
type InstanceSummary struct {
	Mode                 string
	InstanceID           string
	OldName              string
	NewName              string
	TargetProject        string
	DatabasesInProject   int64
	DatabasesFromDefault int64
}

// TableSummary counts the rows one rewrite step changed.
type TableSummary struct {
	Step        int
	Mode        string
	Target      string
	RowsChanged int64
}

// Result is the outcome of a run.
type Result struct {
	SchemaVersion string
	Instances     []InstanceSummary
	Tables        []TableSummary
	// Warnings name records the move left for the operator to review.
	Warnings []string
}

// Run moves the instances in one transaction on the Bytebase metadata
// database. It changes nothing when it returns an error or when
// opts.Apply is false.
func Run(ctx context.Context, db *sql.DB, opts Options) (*Result, error) {
	if err := validateMoves(opts.Moves); err != nil {
		return nil, err
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to connect to the metadata database")
	}
	defer conn.Close()

	if err := preflight(ctx, conn); err != nil {
		return nil, err
	}

	tx, err := conn.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin transaction")
	}
	defer func() { _ = tx.Rollback() }()

	schemaVersion, err := prepare(ctx, tx, opts)
	if err != nil {
		return nil, err
	}
	if err := planConditions(ctx, tx, opts.Moves); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, moveSQL); err != nil {
		return nil, err
	}
	result, err := readSummary(ctx, tx)
	if err != nil {
		return nil, err
	}
	result.SchemaVersion = schemaVersion
	if !opts.Apply {
		if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			return nil, errors.Wrap(err, "failed to roll back dry run")
		}
		return result, nil
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit")
	}
	return result, nil
}

// preflight checks that the database holds a supported, stopped Bytebase
// metadata schema before prepare takes ACCESS EXCLUSIVE table locks, so an
// accidental run against a live cluster fails immediately without stalling traffic.
func preflight(ctx context.Context, conn *sql.Conn) error {
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return errors.Wrap(err, "failed to begin preflight transaction")
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		SET LOCAL search_path = pg_catalog, public;
		SET LOCAL lock_timeout = '10s';
		SET LOCAL statement_timeout = 0;
	`); err != nil {
		return errors.Wrap(err, "failed to configure lock timeout")
	}
	var isMetadataDatabase bool
	if err := tx.QueryRowContext(ctx, `
		SELECT to_regclass('public.instance_change_history') IS NOT NULL
		   AND to_regclass('public.replica_heartbeat') IS NOT NULL
		   AND to_regclass('public.workspace') IS NOT NULL
		   AND to_regclass('public.project') IS NOT NULL
		   AND to_regclass('public.role') IS NOT NULL
		   AND to_regclass('public.instance') IS NOT NULL
		   AND to_regclass('public.sample_instance_setup') IS NOT NULL
		   AND to_regclass('public.db') IS NOT NULL
		   AND to_regclass('public.db_schema') IS NOT NULL
		   AND to_regclass('public.db_group') IS NOT NULL
		   AND to_regclass('public.plan') IS NOT NULL
		   AND to_regclass('public.plan_check_run') IS NOT NULL
		   AND to_regclass('public.issue') IS NOT NULL
		   AND to_regclass('public.issue_comment') IS NOT NULL
		   AND to_regclass('public.review_run') IS NOT NULL
		   AND to_regclass('public.task') IS NOT NULL
		   AND to_regclass('public.task_run') IS NOT NULL
		   AND to_regclass('public.task_run_log') IS NOT NULL
		   AND to_regclass('public.access_grant') IS NOT NULL
		   AND to_regclass('public.saved_query') IS NOT NULL
		   AND to_regclass('public.query_history') IS NOT NULL
		   AND to_regclass('public.policy') IS NOT NULL
	`).Scan(&isMetadataDatabase); err != nil {
		return errors.Wrap(err, "failed to inspect the database")
	}
	if !isMetadataDatabase {
		return errors.New("Bytebase metadata tables not found; verify the connection points to the Bytebase metadata database")
	}
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, MigrationAdvisoryLockKey); err != nil {
		return errors.Wrap(err, "failed to acquire the Bytebase migration lock")
	}
	_, err = checkOfflineReady(ctx, tx)
	return err
}

func prepare(ctx context.Context, tx *sql.Tx, opts Options) (string, error) {
	// Acquire the transaction-scoped migration advisory lock before relation
	// locks (matching backend/migrator/migrator.go and backend/store/AGENTS.md)
	// under READ COMMITTED so post-lock queries observe latest committed rows.
	if _, err := tx.ExecContext(ctx, `
		SET LOCAL search_path = pg_catalog, public;
		SET LOCAL lock_timeout = '10s';
		SET LOCAL statement_timeout = 0;
		SET LOCAL idle_in_transaction_session_timeout = 0;
	`); err != nil {
		return "", errors.Wrap(err, "failed to configure transaction timeouts")
	}
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, MigrationAdvisoryLockKey); err != nil {
		return "", errors.Wrap(err, "failed to acquire the Bytebase migration lock")
	}
	if _, err := tx.ExecContext(ctx, `
		LOCK TABLE
			issue_comment,
			review_run,
			issue,
			plan_check_run,
			task_run_log,
			task_run,
			task,
			plan,
			saved_query,
			query_history,
			access_grant,
			db_group,
			db_schema,
			db,
			sample_instance_setup,
			instance,
			project,
			role,
			workspace,
			policy
		IN ACCESS EXCLUSIVE MODE;
	`); err != nil {
		return "", errors.Wrap(err, "failed to lock the metadata tables")
	}
	schemaVersion, err := checkOfflineReady(ctx, tx)
	if err != nil {
		return "", err
	}

	// A nil slice would marshal to null, which jsonb_to_recordset rejects.
	moves, err := json.Marshal(append([]Move{}, opts.Moves...))
	if err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `
		CREATE TEMP TABLE _instance_move_config (apply boolean) ON COMMIT DROP;
		CREATE TEMP TABLE _instance_move_map (
			instance_id text,
			project_id  text
		) ON COMMIT DROP;
		-- expr_sha256 indexes conditions without hitting PostgreSQL's btree key
		-- size limit on 1 MiB expressions or OpenSSL FIPS restrictions on md5.
		CREATE TEMP TABLE _instance_move_cel_plan (
			project_scope       text    NOT NULL,
			expr_sha256         bytea   NOT NULL,
			expr                text    NOT NULL,
			new_expr            text    NOT NULL,
			named_instances     jsonb   NOT NULL,
			stale_instances     jsonb   NOT NULL,
			unmatched_instances jsonb   NOT NULL,
			scopes_resource     boolean NOT NULL
		) ON COMMIT DROP;
		CREATE INDEX ON _instance_move_cel_plan (project_scope, expr_sha256);
	`); err != nil {
		return "", errors.Wrap(err, "failed to create the configuration tables")
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO _instance_move_config (apply) VALUES ($1)`, opts.Apply); err != nil {
		return "", errors.Wrap(err, "failed to record the run mode")
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO _instance_move_map (instance_id, project_id)
		SELECT instance_id, project_id
		FROM jsonb_to_recordset($1::jsonb) AS m(instance_id text, project_id text)
	`, string(moves)); err != nil {
		return "", errors.Wrap(err, "failed to record the instances to move")
	}
	return schemaVersion, nil
}

func validateMoves(moves []Move) error {
	if len(moves) == 0 {
		return errors.New("no instance to move; name at least one instance and its target project")
	}
	seen := make(map[string]int, len(moves))
	var duplicates []string
	for _, m := range moves {
		if strings.TrimSpace(m.InstanceID) == "" || strings.TrimSpace(m.ProjectID) == "" {
			return errors.Errorf("blank instance or project ID (instance_id=%q, project_id=%q)", m.InstanceID, m.ProjectID)
		}
		if m.InstanceID != strings.TrimSpace(m.InstanceID) ||
			m.ProjectID != strings.TrimSpace(m.ProjectID) ||
			strings.HasPrefix(m.InstanceID, "instances/") ||
			strings.HasPrefix(m.ProjectID, "projects/") ||
			strings.Contains(m.InstanceID, "/") ||
			strings.Contains(m.ProjectID, "/") {
			return errors.Errorf("pass bare resource IDs without prefixes or whitespace (instance_id=%q, project_id=%q): e.g. prod-pg-1 and payments", m.InstanceID, m.ProjectID)
		}
		seen[m.InstanceID]++
		if seen[m.InstanceID] == 2 {
			duplicates = append(duplicates, m.InstanceID)
		}
	}
	if len(duplicates) > 0 {
		slices.Sort(duplicates)
		return errors.Errorf("instance(s) named more than once: %s", strings.Join(duplicates, ", "))
	}
	return nil
}

func checkOfflineReady(ctx context.Context, tx *sql.Tx) (string, error) {
	var schemaVersion sql.NullString
	err := tx.QueryRowContext(ctx, `
		SELECT version
		FROM instance_change_history
		ORDER BY id DESC
		LIMIT 1
	`).Scan(&schemaVersion)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", errors.Wrap(err, "failed to read metadata schema version")
	}
	major, minor, patch, ok := parseThreePartVersion(schemaVersion.String)
	if !schemaVersion.Valid || !ok {
		label := "<null>"
		if schemaVersion.Valid {
			label = schemaVersion.String
		}
		return "", errors.Errorf("unrecognized metadata schema version %s in instance_change_history", label)
	}
	if !supportedSchemaVersion(major, minor, patch) {
		return "", errors.Errorf("unsupported metadata schema version %s (expected Bytebase 3.23.0 through 3.24.x, schema 3.23.5 .. 3.24.*)", schemaVersion.String)
	}

	var activeHeartbeats sql.NullString
	if err := tx.QueryRowContext(ctx, `
		SELECT string_agg(format('%s (last_heartbeat=%s)', replica_id, last_heartbeat), ', ' ORDER BY replica_id)
		FROM replica_heartbeat
		WHERE last_heartbeat > clock_timestamp() - interval '35 seconds'
	`).Scan(&activeHeartbeats); err != nil {
		return "", errors.Wrap(err, "failed to check replica heartbeats")
	}
	if activeHeartbeats.Valid {
		return "", errors.Errorf("active replica_heartbeat row(s) within 35s (%s); stop all Bytebase replicas and wait 35s for heartbeats to age out before retrying", activeHeartbeats.String)
	}
	return schemaVersion.String, nil
}

func parseThreePartVersion(v string) (int, int, int, bool) {
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return 0, 0, 0, false
	}
	var nums [3]int
	for i, part := range parts {
		if part == "" {
			return 0, 0, 0, false
		}
		for j := 0; j < len(part); j++ {
			if part[j] < '0' || part[j] > '9' {
				return 0, 0, 0, false
			}
		}
		n, err := strconv.Atoi(part)
		if err != nil {
			return 0, 0, 0, false
		}
		nums[i] = n
	}
	return nums[0], nums[1], nums[2], true
}

func supportedSchemaVersion(major, minor, patch int) bool {
	if major != 3 {
		return false
	}
	if minor == 23 {
		return patch >= 5
	}
	return minor == 24
}

// planConditions fills _instance_move_cel_plan with every IAM condition in the
// target workspace, scoped both to the workspace (”) and to each target project.
func planConditions(ctx context.Context, tx *sql.Tx, moves []Move) error {
	allProjects := make(map[string]string, len(moves))
	projectSet := make(map[string]bool, len(moves))
	for _, move := range moves {
		allProjects[move.InstanceID] = move.ProjectID
		if move.ProjectID != "" {
			projectSet[move.ProjectID] = true
		}
	}
	targetProjects := slices.Sorted(maps.Keys(projectSet))

	databases := map[string][]string{}
	rows, err := tx.QueryContext(ctx, `
		SELECT d.instance, d.name
		FROM db AS d
		WHERE d.instance IN (SELECT instance_id FROM _instance_move_map)
	`)
	if err != nil {
		return errors.Wrap(err, "failed to list the databases of the instances to move")
	}
	defer rows.Close()
	for rows.Next() {
		var instance, name string
		if err := rows.Scan(&instance, &name); err != nil {
			return err
		}
		databases[instance] = append(databases[instance], name)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	allAnalyzer, err := newConditionAnalyzer(allProjects, databases)
	if err != nil {
		return errors.Wrap(err, "failed to set up the CEL parser")
	}

	expressions, err := listConditions(ctx, tx)
	if err != nil {
		return err
	}
	// move.sql reads the findings before it rewrites anything, and afterwards
	// only checks that each condition equals its own new_expr. A rewritten
	// text that is not itself a stored condition therefore needs a row, but
	// no findings.
	type planRow struct {
		ProjectScope   string   `json:"project_scope"`
		Expr           string   `json:"expr"`
		NewExpr        string   `json:"new_expr"`
		Named          []string `json:"named_instances"`
		Stale          []string `json:"stale_instances"`
		Unmatched      []string `json:"unmatched_instances"`
		ScopesResource bool     `json:"scopes_resource"`
	}
	// nonNil keeps an empty list from being stored as a JSON null.
	nonNil := func(instances []string) []string {
		return append([]string{}, instances...)
	}
	buildScopePlans := func(scope string, analyzer *conditionAnalyzer) []*planRow {
		byExpr := make(map[string]*planRow, len(expressions))
		for _, expression := range expressions {
			plan := analyzer.plan(expression)
			byExpr[expression] = &planRow{
				ProjectScope:   scope,
				Expr:           expression,
				NewExpr:        plan.rewritten,
				Named:          nonNil(plan.named),
				Stale:          nonNil(plan.stale),
				Unmatched:      nonNil(plan.unmatched),
				ScopesResource: plan.scopesResource,
			}
		}
		for _, expression := range expressions {
			rewritten := byExpr[expression].NewExpr
			if _, ok := byExpr[rewritten]; !ok {
				byExpr[rewritten] = &planRow{
					ProjectScope:   scope,
					Expr:           rewritten,
					NewExpr:        rewritten,
					Named:          []string{},
					Stale:          []string{},
					Unmatched:      []string{},
					ScopesResource: byExpr[expression].ScopesResource,
				}
			}
		}
		out := make([]*planRow, 0, len(byExpr))
		for _, expr := range slices.Sorted(maps.Keys(byExpr)) {
			out = append(out, byExpr[expr])
		}
		return out
	}

	allPlans := buildScopePlans("", allAnalyzer)
	plannedRows := append([]*planRow(nil), allPlans...)
	if len(targetProjects) == 1 {
		for _, row := range allPlans {
			copied := *row
			copied.ProjectScope = targetProjects[0]
			plannedRows = append(plannedRows, &copied)
		}
	} else {
		for _, projectID := range targetProjects {
			projectMoves := make(map[string]string)
			for instanceID, target := range allProjects {
				if target == projectID {
					projectMoves[instanceID] = target
				}
			}
			projectAnalyzer, err := newConditionAnalyzer(projectMoves, databases)
			if err != nil {
				return errors.Wrap(err, "failed to set up the project CEL parser")
			}
			plannedRows = append(plannedRows, buildScopePlans(projectID, projectAnalyzer)...)
		}
	}

	var batch []*planRow
	batchSize := 0
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		payload, err := json.Marshal(batch)
		if err != nil {
			return err
		}
		batch, batchSize = batch[:0], 0
		_, err = tx.ExecContext(ctx, `
			INSERT INTO _instance_move_cel_plan (project_scope, expr_sha256, expr, new_expr, named_instances, stale_instances, unmatched_instances, scopes_resource)
			SELECT p.project_scope, sha256(convert_to(p.expr, 'UTF8')), p.expr, p.new_expr, p.named_instances, p.stale_instances, p.unmatched_instances, p.scopes_resource
			FROM jsonb_to_recordset($1::jsonb)
				AS p(project_scope text, expr text, new_expr text, named_instances jsonb, stale_instances jsonb, unmatched_instances jsonb, scopes_resource boolean)
		`, string(payload))
		return errors.Wrap(err, "failed to record the IAM condition plan")
	}
	for _, row := range plannedRows {
		batch = append(batch, row)
		batchSize += len(row.ProjectScope) + len(row.Expr) + len(row.NewExpr)
		if len(batch) >= 500 || batchSize >= 4<<20 {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	if err := flush(); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `ANALYZE _instance_move_cel_plan`); err != nil {
		return errors.Wrap(err, "failed to analyze the IAM condition plan")
	}
	return nil
}

func listConditions(ctx context.Context, tx *sql.Tx) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `
		WITH target_workspaces AS (
			SELECT DISTINCT i.workspace
			FROM _instance_move_map AS m
			JOIN instance AS i ON i.resource_id = m.instance_id
		)
		SELECT DISTINCT c.expr
		FROM (
			SELECT iss.payload #>> '{roleGrant,condition,expression}' AS expr
			FROM issue AS iss
			JOIN project AS p ON p.resource_id = iss.project
			WHERE iss.type = 'ROLE_GRANT'
			  AND p.workspace IN (SELECT workspace FROM target_workspaces)
			UNION ALL
			SELECT b.binding #>> '{condition,expression}'
			FROM policy AS pol
			CROSS JOIN LATERAL jsonb_array_elements(
				CASE WHEN jsonb_typeof(pol.payload -> 'bindings') = 'array' THEN pol.payload -> 'bindings' ELSE '[]'::jsonb END
			) AS b(binding)
			WHERE pol.type = 'IAM'
			  AND pol.workspace IN (SELECT workspace FROM target_workspaces)
		) AS c
		WHERE c.expr <> ''
	`)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list IAM conditions")
	}
	defer rows.Close()
	var expressions []string
	for rows.Next() {
		var expression string
		if err := rows.Scan(&expression); err != nil {
			return nil, err
		}
		expressions = append(expressions, expression)
	}
	return expressions, rows.Err()
}

func readSummary(ctx context.Context, tx *sql.Tx) (*Result, error) {
	result := &Result{}
	instanceRows, err := tx.QueryContext(ctx, `
		SELECT mode, instance_id, old_name, new_name, target_project, databases_in_project, databases_from_default
		FROM _instance_move_instance_summary
		ORDER BY ord
	`)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the instance summary")
	}
	defer instanceRows.Close()
	for instanceRows.Next() {
		var s InstanceSummary
		if err := instanceRows.Scan(&s.Mode, &s.InstanceID, &s.OldName, &s.NewName, &s.TargetProject, &s.DatabasesInProject, &s.DatabasesFromDefault); err != nil {
			return nil, err
		}
		result.Instances = append(result.Instances, s)
	}
	if err := instanceRows.Err(); err != nil {
		return nil, err
	}

	tableRows, err := tx.QueryContext(ctx, `
		SELECT step, mode, target, rows_changed
		FROM _instance_move_table_summary
		ORDER BY step
	`)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the table summary")
	}
	defer tableRows.Close()
	for tableRows.Next() {
		var s TableSummary
		if err := tableRows.Scan(&s.Step, &s.Mode, &s.Target, &s.RowsChanged); err != nil {
			return nil, err
		}
		result.Tables = append(result.Tables, s)
	}
	if err := tableRows.Err(); err != nil {
		return nil, err
	}

	warningRows, err := tx.QueryContext(ctx, `SELECT message FROM _instance_move_warning ORDER BY message`)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the warnings")
	}
	defer warningRows.Close()
	for warningRows.Next() {
		var message string
		if err := warningRows.Scan(&message); err != nil {
			return nil, err
		}
		result.Warnings = append(result.Warnings, message)
	}
	return result, warningRows.Err()
}
