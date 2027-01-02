-- Moves workspace-scoped instances into target projects. move.go runs this
-- file inside its transaction, after creating and filling:
--
--   _instance_move_config    one row; apply = FALSE rolls the rewrite back
--   _instance_move_map       (instance_id, project_id) as bare resource IDs
--   _instance_move_cel_plan  every IAM condition, its text after the move, and
--                            the moved instances it names or would stop
--                            matching
--
-- It leaves the outcome in _instance_move_instance_summary,
-- _instance_move_table_summary and _instance_move_warning.
--
-- Supported metadata schema versions: Bytebase 3.23.0 through 3.24.x
-- (instance_change_history 3.23.5 .. 3.24.*).
--
-- Audit logs (audit_log) and stored error messages are intentionally left
-- untouched: both record the resource name in use when they were written.
-- See docs/operations/move-workspace-instances-to-project.md for the operator
-- runbook.

CREATE TEMP TABLE _instance_move_resolved (
    ord                    integer PRIMARY KEY,
    workspace_id           text    NOT NULL,
    instance_id            text    NOT NULL UNIQUE,
    project_id             text    NOT NULL,
    old_instance_name      text    NOT NULL,
    new_instance_name      text    NOT NULL,
    databases_in_project   bigint  NOT NULL,
    databases_from_default bigint  NOT NULL
) ON COMMIT DROP;

CREATE TEMP TABLE _instance_move_instance_summary (
    ord                    integer PRIMARY KEY,
    mode                   text    NOT NULL,
    instance_id            text    NOT NULL,
    old_name               text    NOT NULL,
    new_name               text    NOT NULL,
    target_project         text    NOT NULL,
    databases_in_project   bigint  NOT NULL,
    databases_from_default bigint  NOT NULL
) ON COMMIT DROP;

CREATE TEMP TABLE _instance_move_warning (
    message text NOT NULL
) ON COMMIT DROP;

CREATE TEMP TABLE _instance_move_table_summary (
    step         integer PRIMARY KEY,
    mode         text    NOT NULL,
    target       text    NOT NULL,
    rows_changed bigint  NOT NULL
) ON COMMIT DROP;

-- Returns the mapped instance_id when p_name is an unprefixed workspace
-- resource name ("instances/<id>" or "instances/<id>/...") for a key in p_map.
CREATE OR REPLACE FUNCTION pg_temp._bb_matched_instance(p_name text, p_map jsonb)
RETURNS text
LANGUAGE sql
IMMUTABLE
AS $fn$
    SELECT CASE
        WHEN p_name IS NOT NULL
         AND p_map IS NOT NULL
         AND p_name LIKE 'instances/_%'
         AND split_part(substr(p_name, 11), '/', 1) <> ''
         AND p_map ? split_part(substr(p_name, 11), '/', 1)
        THEN split_part(substr(p_name, 11), '/', 1)
    END;
$fn$;

CREATE OR REPLACE FUNCTION pg_temp._bb_rewrite_instance_name(p_name text, p_map jsonb)
RETURNS text
LANGUAGE sql
IMMUTABLE
AS $fn$
    SELECT CASE
        WHEN p_name IS NOT NULL
         AND p_map IS NOT NULL
         AND p_name LIKE 'instances/_%'
         AND strpos(substr(p_name, 11), '/') = 0
         AND (p_map ->> substr(p_name, 11)) IS NOT NULL
        THEN 'projects/' || (p_map ->> substr(p_name, 11)) || '/' || p_name
        ELSE p_name
    END;
$fn$;

-- Rewrites "instances/<id>/databases/<db>" and descendant paths such as
-- ".../catalog" or ".../changelogs/<id>".
CREATE OR REPLACE FUNCTION pg_temp._bb_rewrite_database_name(p_name text, p_map jsonb)
RETURNS text
LANGUAGE sql
IMMUTABLE
AS $fn$
    SELECT CASE
        WHEN p_name IS NOT NULL
         AND p_map IS NOT NULL
         AND p_name LIKE 'instances/_%/databases/_%'
         AND split_part(p_name, '/', 2) <> ''
         AND substr(p_name, 11 + length(split_part(p_name, '/', 2)), 11) = '/databases/'
         AND length(p_name) > 21 + length(split_part(p_name, '/', 2))
         AND (p_map ->> split_part(p_name, '/', 2)) IS NOT NULL
        THEN 'projects/' || (p_map ->> split_part(p_name, '/', 2)) || '/' || p_name
        ELSE p_name
    END;
$fn$;

CREATE OR REPLACE FUNCTION pg_temp._bb_spec_matched_instances(p_spec jsonb, p_map jsonb)
RETURNS SETOF text
LANGUAGE plpgsql
IMMUTABLE
AS $fn$
DECLARE
    v_inst text;
    v_elem text;
BEGIN
    IF p_spec IS NULL OR jsonb_typeof(p_spec) <> 'object' THEN
        RETURN;
    END IF;
    IF jsonb_typeof(p_spec #> '{createDatabaseConfig,target}') = 'string' THEN
        v_inst := pg_temp._bb_matched_instance(p_spec #>> '{createDatabaseConfig,target}', p_map);
        IF v_inst IS NOT NULL THEN
            RETURN NEXT v_inst;
        END IF;
    END IF;
    IF jsonb_typeof(p_spec #> '{changeDatabaseConfig,targets}') = 'array' THEN
        FOR v_elem IN
            SELECT value FROM jsonb_array_elements_text(p_spec #> '{changeDatabaseConfig,targets}') AS t(value)
        LOOP
            v_inst := pg_temp._bb_matched_instance(v_elem, p_map);
            IF v_inst IS NOT NULL THEN
                RETURN NEXT v_inst;
            END IF;
        END LOOP;
    END IF;
END;
$fn$;

-- A plan does not store its database groups' members, so a group target in a
-- target project is treated as reaching the moved instance.
CREATE OR REPLACE FUNCTION pg_temp._bb_spec_may_reach_moved_instance(p_spec jsonb, p_project text, p_map jsonb)
RETURNS boolean
LANGUAGE sql
IMMUTABLE
AS $fn$
    SELECT EXISTS (SELECT 1 FROM jsonb_each_text(p_map) AS m WHERE m.value = p_project)
       AND EXISTS (
           SELECT 1
           FROM jsonb_array_elements_text(
               CASE WHEN jsonb_typeof(p_spec #> '{changeDatabaseConfig,targets}') = 'array'
                    THEN p_spec #> '{changeDatabaseConfig,targets}' ELSE '[]'::jsonb END
           ) AS t(target)
           WHERE t.target LIKE 'projects/%/databaseGroups/%'
       );
$fn$;

CREATE OR REPLACE FUNCTION pg_temp._bb_rewrite_plan_spec(p_spec jsonb, p_map jsonb)
RETURNS jsonb
LANGUAGE plpgsql
IMMUTABLE
AS $fn$
DECLARE
    v_out jsonb := p_spec;
BEGIN
    IF p_spec IS NULL OR jsonb_typeof(p_spec) <> 'object' THEN
        RETURN p_spec;
    END IF;
    IF jsonb_typeof(p_spec #> '{createDatabaseConfig,target}') = 'string' THEN
        v_out := jsonb_set(
            v_out,
            '{createDatabaseConfig,target}',
            to_jsonb(pg_temp._bb_rewrite_instance_name(p_spec #>> '{createDatabaseConfig,target}', p_map))
        );
    END IF;
    IF jsonb_typeof(p_spec #> '{changeDatabaseConfig,targets}') = 'array' THEN
        v_out := jsonb_set(
            v_out,
            '{changeDatabaseConfig,targets}',
            COALESCE(
                (
                    SELECT jsonb_agg(to_jsonb(pg_temp._bb_rewrite_database_name(elem, p_map)) ORDER BY ord)
                    FROM jsonb_array_elements_text(p_spec #> '{changeDatabaseConfig,targets}') WITH ORDINALITY AS t(elem, ord)
                ),
                '[]'::jsonb
            )
        );
    END IF;
    RETURN v_out;
END;
$fn$;

-- Returns the plan row for an IAM condition in p_scope ('' for workspace
-- policies and cross-project instance detection; project_id for target-project
-- IAM policies and role-grant issues). A condition without one was not
-- analyzed, so the move stops rather than leave it as it is.
CREATE OR REPLACE FUNCTION pg_temp._bb_cel_plan(p_scope text, p_expr text)
RETURNS _instance_move_cel_plan
LANGUAGE plpgsql
STABLE
AS $fn$
DECLARE
    v_plan _instance_move_cel_plan;
BEGIN
    SELECT *
    INTO v_plan
    FROM _instance_move_cel_plan AS p
    WHERE p.project_scope = p_scope
      AND p.expr_sha256 = sha256(convert_to(p_expr, 'UTF8'))
      AND p.expr = p_expr;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'IAM condition was not analyzed before the move; rerun with Bytebase stopped: %', left(p_expr, 200);
    END IF;
    RETURN v_plan;
END;
$fn$;

CREATE OR REPLACE FUNCTION pg_temp._bb_rewrite_cel_expr(p_scope text, p_expr text)
RETURNS text
LANGUAGE plpgsql
STABLE
AS $fn$
BEGIN
    IF p_expr IS NULL OR p_expr = '' THEN
        RETURN p_expr;
    END IF;
    RETURN (pg_temp._bb_cel_plan(p_scope, p_expr)).new_expr;
END;
$fn$;

-- Returns each moved instance that p_expr names across all moved instances,
-- whether or not the move rewrites it.
CREATE OR REPLACE FUNCTION pg_temp._bb_cel_named_instances(p_expr text)
RETURNS SETOF text
LANGUAGE plpgsql
STABLE
AS $fn$
BEGIN
    IF p_expr IS NULL OR p_expr = '' THEN
        RETURN;
    END IF;
    RETURN QUERY SELECT jsonb_array_elements_text((pg_temp._bb_cel_plan('', p_expr)).named_instances);
END;
$fn$;

-- Returns each moved instance in p_scope that p_expr still names, once
-- rewritten, in a string the move did not write.
CREATE OR REPLACE FUNCTION pg_temp._bb_cel_stale_instances(p_scope text, p_expr text)
RETURNS SETOF text
LANGUAGE plpgsql
STABLE
AS $fn$
BEGIN
    IF p_expr IS NULL OR p_expr = '' THEN
        RETURN;
    END IF;
    RETURN QUERY SELECT jsonb_array_elements_text((pg_temp._bb_cel_plan(p_scope, p_expr)).stale_instances);
END;
$fn$;

-- Returns each moved instance in p_scope whose databases p_expr may treat
-- differently after the move.
CREATE OR REPLACE FUNCTION pg_temp._bb_cel_unmatched_instances(p_scope text, p_expr text)
RETURNS SETOF text
LANGUAGE plpgsql
STABLE
AS $fn$
BEGIN
    IF p_expr IS NULL OR p_expr = '' THEN
        RETURN;
    END IF;
    RETURN QUERY SELECT jsonb_array_elements_text((pg_temp._bb_cel_plan(p_scope, p_expr)).unmatched_instances);
END;
$fn$;

CREATE OR REPLACE FUNCTION pg_temp._bb_cel_scopes_resource(p_expr text)
RETURNS boolean
LANGUAGE plpgsql
STABLE
AS $fn$
BEGIN
    IF p_expr IS NULL OR p_expr = '' THEN
        RETURN FALSE;
    END IF;
    RETURN (pg_temp._bb_cel_plan('', p_expr)).scopes_resource;
END;
$fn$;

CREATE OR REPLACE FUNCTION pg_temp._bb_rewrite_plan_check_result(p_result jsonb, p_map jsonb)
RETURNS jsonb
LANGUAGE plpgsql
IMMUTABLE
AS $fn$
DECLARE
    v_out jsonb := p_result;
BEGIN
    IF p_result IS NULL OR jsonb_typeof(p_result) <> 'object' THEN
        RETURN p_result;
    END IF;
    IF jsonb_typeof(v_out -> 'results') = 'array' THEN
        v_out := jsonb_set(
            v_out,
            '{results}',
            COALESCE(
                (
                    SELECT jsonb_agg(
                        CASE
                            WHEN jsonb_typeof(elem) <> 'object' THEN elem
                            WHEN jsonb_typeof(elem -> 'target') = 'string'
                            THEN jsonb_set(elem, '{target}', to_jsonb(pg_temp._bb_rewrite_database_name(elem ->> 'target', p_map)))
                            ELSE elem
                        END
                        ORDER BY ord
                    )
                    FROM jsonb_array_elements(v_out -> 'results') WITH ORDINALITY AS r(elem, ord)
                ),
                '[]'::jsonb
            )
        );
    END IF;
    RETURN v_out;
END;
$fn$;

CREATE OR REPLACE FUNCTION pg_temp._bb_rewrite_issue_comment_payload(p_payload jsonb, p_map jsonb)
RETURNS jsonb
LANGUAGE plpgsql
IMMUTABLE
AS $fn$
DECLARE
    v_out jsonb := p_payload;
BEGIN
    IF p_payload IS NULL OR jsonb_typeof(p_payload) <> 'object' THEN
        RETURN p_payload;
    END IF;
    IF jsonb_typeof(v_out #> '{planUpdate,fromSpecs}') = 'array' THEN
        v_out := jsonb_set(
            v_out,
            '{planUpdate,fromSpecs}',
            COALESCE(
                (
                    SELECT jsonb_agg(pg_temp._bb_rewrite_plan_spec(spec, p_map) ORDER BY ord)
                    FROM jsonb_array_elements(v_out #> '{planUpdate,fromSpecs}') WITH ORDINALITY AS s(spec, ord)
                ),
                '[]'::jsonb
            )
        );
    END IF;
    IF jsonb_typeof(v_out #> '{planUpdate,toSpecs}') = 'array' THEN
        v_out := jsonb_set(
            v_out,
            '{planUpdate,toSpecs}',
            COALESCE(
                (
                    SELECT jsonb_agg(pg_temp._bb_rewrite_plan_spec(spec, p_map) ORDER BY ord)
                    FROM jsonb_array_elements(v_out #> '{planUpdate,toSpecs}') WITH ORDINALITY AS s(spec, ord)
                ),
                '[]'::jsonb
            )
        );
    END IF;
    -- ReviewMetadata.targets is documented as sorted (Go slices.Sort, ASCII byte
    -- order), and a rewritten name sorts differently.
    IF jsonb_typeof(v_out #> '{reviewMetadata,targets}') = 'array'
       AND EXISTS (
           SELECT 1
           FROM jsonb_array_elements_text(v_out #> '{reviewMetadata,targets}') AS t(elem)
           WHERE pg_temp._bb_matched_instance(elem, p_map) IS NOT NULL
       ) THEN
        v_out := jsonb_set(
            v_out,
            '{reviewMetadata,targets}',
            COALESCE(
                (
                    SELECT jsonb_agg(to_jsonb(rewritten) ORDER BY rewritten COLLATE "C")
                    FROM (
                        SELECT DISTINCT pg_temp._bb_rewrite_database_name(elem, p_map) AS rewritten
                        FROM jsonb_array_elements_text(v_out #> '{reviewMetadata,targets}') AS t(elem)
                    ) AS sub
                ),
                '[]'::jsonb
            )
        );
    END IF;
    RETURN v_out;
END;
$fn$;

CREATE OR REPLACE FUNCTION pg_temp._bb_rewrite_prior_backup_item(p_item jsonb, p_map jsonb)
RETURNS jsonb
LANGUAGE plpgsql
IMMUTABLE
AS $fn$
DECLARE
    v_out jsonb := p_item;
BEGIN
    IF p_item IS NULL OR jsonb_typeof(p_item) <> 'object' THEN
        RETURN p_item;
    END IF;
    IF jsonb_typeof(v_out #> '{sourceTable,database}') = 'string' THEN
        v_out := jsonb_set(
            v_out,
            '{sourceTable,database}',
            to_jsonb(pg_temp._bb_rewrite_database_name(v_out #>> '{sourceTable,database}', p_map))
        );
    END IF;
    IF jsonb_typeof(v_out #> '{targetTable,database}') = 'string' THEN
        v_out := jsonb_set(
            v_out,
            '{targetTable,database}',
            to_jsonb(pg_temp._bb_rewrite_database_name(v_out #>> '{targetTable,database}', p_map))
        );
    END IF;
    RETURN v_out;
END;
$fn$;

CREATE OR REPLACE FUNCTION pg_temp._bb_rewrite_task_run_log_payload(p_payload jsonb, p_map jsonb)
RETURNS jsonb
LANGUAGE plpgsql
IMMUTABLE
AS $fn$
DECLARE
    v_out jsonb := p_payload;
BEGIN
    IF p_payload IS NULL OR jsonb_typeof(p_payload) <> 'object' THEN
        RETURN p_payload;
    END IF;
    IF jsonb_typeof(v_out #> '{priorBackupEnd,priorBackupDetail,items}') = 'array' THEN
        v_out := jsonb_set(
            v_out,
            '{priorBackupEnd,priorBackupDetail,items}',
            COALESCE(
                (
                    SELECT jsonb_agg(pg_temp._bb_rewrite_prior_backup_item(item, p_map) ORDER BY ord)
                    FROM jsonb_array_elements(v_out #> '{priorBackupEnd,priorBackupDetail,items}') WITH ORDINALITY AS t(item, ord)
                ),
                '[]'::jsonb
            )
        );
    END IF;
    RETURN v_out;
END;
$fn$;

CREATE OR REPLACE FUNCTION pg_temp._bb_rewrite_access_grant_payload(p_payload jsonb, p_map jsonb)
RETURNS jsonb
LANGUAGE plpgsql
IMMUTABLE
AS $fn$
BEGIN
    IF p_payload IS NULL OR jsonb_typeof(p_payload -> 'targets') <> 'array' THEN
        RETURN p_payload;
    END IF;
    RETURN jsonb_set(
        p_payload,
        '{targets}',
        COALESCE(
            (
                SELECT jsonb_agg(to_jsonb(pg_temp._bb_rewrite_database_name(elem, p_map)) ORDER BY ord)
                FROM jsonb_array_elements_text(p_payload -> 'targets') WITH ORDINALITY AS t(elem, ord)
            ),
            '[]'::jsonb
        )
    );
END;
$fn$;

CREATE OR REPLACE FUNCTION pg_temp._bb_rewrite_iam_policy_payload(p_scope text, p_payload jsonb)
RETURNS jsonb
LANGUAGE plpgsql
STABLE
AS $fn$
BEGIN
    IF p_payload IS NULL OR jsonb_typeof(p_payload -> 'bindings') <> 'array' THEN
        RETURN p_payload;
    END IF;
    RETURN jsonb_set(
        p_payload,
        '{bindings}',
        COALESCE(
            (
                SELECT jsonb_agg(
                    CASE
                        WHEN jsonb_typeof(b #> '{condition,expression}') = 'string'
                        THEN jsonb_set(
                            b,
                            '{condition,expression}',
                            to_jsonb(pg_temp._bb_rewrite_cel_expr(p_scope, b #>> '{condition,expression}'))
                        )
                        ELSE b
                    END
                    ORDER BY ord
                )
                FROM jsonb_array_elements(p_payload -> 'bindings') WITH ORDINALITY AS t(b, ord)
            ),
            '[]'::jsonb
        )
    );
END;
$fn$;

DO $body$
DECLARE
    v_apply              boolean;
    v_mode               text;
    v_detail             text;
    v_workspace          text;
    v_map                jsonb;
    v_count              bigint;
    v_instance_rows      jsonb := '[]'::jsonb;
    v_table_rows         jsonb := '[]'::jsonb;
    v_rec                record;
BEGIN
    SELECT apply INTO STRICT v_apply FROM _instance_move_config;
    v_mode := CASE WHEN v_apply THEN 'APPLIED' ELSE 'DRY_RUN' END;

    -- ------------------------------------------------------------------------
    -- 1. Verify Bytebase stayed stopped during Go condition planning
    -- ------------------------------------------------------------------------
    SELECT string_agg(format('%s (last_heartbeat=%s)', replica_id, last_heartbeat), ', ' ORDER BY replica_id)
    INTO v_detail
    FROM replica_heartbeat
    WHERE last_heartbeat > clock_timestamp() - interval '35 seconds';
    IF v_detail IS NOT NULL THEN
        RAISE EXCEPTION 'Bytebase appears to be running; active replica_heartbeat row(s) within 35s: %. Stop all Bytebase replicas and wait 35s for heartbeats to age out before retrying.', v_detail;
    END IF;

    -- ------------------------------------------------------------------------
    -- 2. Validate workspaces, instances, sample reservations, and target projects
    -- ------------------------------------------------------------------------
    SELECT string_agg(m.instance_id, ', ' ORDER BY m.instance_id)
    INTO v_detail
    FROM _instance_move_map AS m
    LEFT JOIN instance AS i ON i.resource_id = m.instance_id
    WHERE i.resource_id IS NULL;
    IF v_detail IS NOT NULL THEN
        RAISE EXCEPTION 'instance(s) not found in metadata database: %', v_detail;
    END IF;

    SELECT string_agg(i.resource_id, ', ' ORDER BY i.resource_id)
    INTO v_detail
    FROM _instance_move_map AS m
    JOIN instance AS i ON i.resource_id = m.instance_id
    WHERE i.deleted;
    IF v_detail IS NOT NULL THEN
        RAISE EXCEPTION 'archived (deleted) instance(s) cannot be moved; restore them or leave them out of the move: %', v_detail;
    END IF;

    SELECT string_agg(
        format('%s (already in project %L, requested %L)', i.resource_id, i.project, m.project_id),
        ', ' ORDER BY i.resource_id
    )
    INTO v_detail
    FROM _instance_move_map AS m
    JOIN instance AS i ON i.resource_id = m.instance_id
    WHERE i.project IS NOT NULL;
    IF v_detail IS NOT NULL THEN
        RAISE EXCEPTION 'instance(s) are already project-scoped: %', v_detail;
    END IF;

    SELECT string_agg(m.instance_id, ', ' ORDER BY m.instance_id)
    INTO v_detail
    FROM _instance_move_map AS m
    JOIN instance AS i ON i.resource_id = m.instance_id
    WHERE m.instance_id IN ('test-sample-instance', 'prod-sample-instance')
       OR EXISTS (
           SELECT 1
           FROM sample_instance_setup AS sis
           WHERE sis.workspace = i.workspace
             AND (
                 sis.payload ->> 'instanceId' = m.instance_id
                 OR (
                     jsonb_typeof(sis.payload -> 'instances') = 'array'
                     AND EXISTS (
                         SELECT 1
                         FROM jsonb_array_elements(sis.payload -> 'instances') AS elem
                         WHERE elem ->> 'instanceId' = m.instance_id
                     )
                 )
             )
       );
    IF v_detail IS NOT NULL THEN
        RAISE EXCEPTION 'sample instance(s) are managed by Bytebase sample lifecycle and cannot be moved: %', v_detail;
    END IF;

    SELECT string_agg(format('%s (workspace %L is deleted)', i.resource_id, i.workspace), ', ' ORDER BY i.resource_id)
    INTO v_detail
    FROM _instance_move_map AS m
    JOIN instance AS i ON i.resource_id = m.instance_id
    JOIN workspace AS w ON w.resource_id = i.workspace
    WHERE w.deleted;
    IF v_detail IS NOT NULL THEN
        RAISE EXCEPTION 'cannot move instance(s) in deleted workspace: %', v_detail;
    END IF;

    SELECT string_agg(
        format('instance %L -> project %L (not found in workspace %L)', m.instance_id, m.project_id, i.workspace),
        ', ' ORDER BY m.instance_id
    )
    INTO v_detail
    FROM _instance_move_map AS m
    JOIN instance AS i ON i.resource_id = m.instance_id
    LEFT JOIN project AS p ON p.resource_id = m.project_id AND p.workspace = i.workspace
    WHERE p.resource_id IS NULL;
    IF v_detail IS NOT NULL THEN
        RAISE EXCEPTION 'target project(s) not found: %', v_detail;
    END IF;

    SELECT string_agg(
        format('instance %L -> project %L', m.instance_id, m.project_id),
        ', ' ORDER BY m.instance_id
    )
    INTO v_detail
    FROM _instance_move_map AS m
    JOIN instance AS i ON i.resource_id = m.instance_id
    JOIN project AS p ON p.resource_id = m.project_id AND p.workspace = i.workspace
    WHERE p.deleted;
    IF v_detail IS NOT NULL THEN
        RAISE EXCEPTION 'target project(s) are archived (deleted): %', v_detail;
    END IF;

    SELECT string_agg(
        format('instance %L -> default project %L', m.instance_id, m.project_id),
        ', ' ORDER BY m.instance_id
    )
    INTO v_detail
    FROM _instance_move_map AS m
    JOIN instance AS i ON i.resource_id = m.instance_id
    WHERE m.project_id = 'default'
       OR m.project_id = 'default-' || i.workspace;
    IF v_detail IS NOT NULL THEN
        RAISE EXCEPTION 'the default project cannot own project instances: %', v_detail;
    END IF;

    INSERT INTO _instance_move_resolved (
        ord,
        workspace_id,
        instance_id,
        project_id,
        old_instance_name,
        new_instance_name,
        databases_in_project,
        databases_from_default
    )
    SELECT
        row_number() OVER (ORDER BY m.instance_id)::integer,
        i.workspace,
        m.instance_id,
        m.project_id,
        'instances/' || m.instance_id,
        'projects/' || m.project_id || '/instances/' || m.instance_id,
        COALESCE((
            SELECT count(*)
            FROM db AS d
            WHERE d.instance = m.instance_id
              AND d.project = m.project_id
        ), 0),
        COALESCE((
            SELECT count(*)
            FROM db AS d
            WHERE d.instance = m.instance_id
              AND d.project IN ('default', 'default-' || i.workspace)
        ), 0)
    FROM _instance_move_map AS m
    JOIN instance AS i ON i.resource_id = m.instance_id
    ORDER BY m.instance_id;

    ANALYZE _instance_move_resolved;

    -- IAM conditions are planned by instance ID alone, so a condition in one
    -- workspace must not be read against an instance of another.
    SELECT string_agg(format('%s (workspace %L)', instance_id, workspace_id), ', ' ORDER BY instance_id)
    INTO v_detail
    FROM _instance_move_resolved
    WHERE (SELECT count(DISTINCT workspace_id) FROM _instance_move_resolved) > 1;
    IF v_detail IS NOT NULL THEN
        RAISE EXCEPTION 'instances of more than one workspace cannot be moved in one run; run once per workspace: %', v_detail;
    END IF;

    SELECT DISTINCT workspace_id
    INTO STRICT v_workspace
    FROM _instance_move_resolved;

    SELECT jsonb_object_agg(instance_id, project_id)
    INTO v_map
    FROM _instance_move_resolved;

    -- ------------------------------------------------------------------------
    -- 3. Verify single-project ownership, condition carry-over, and no active
    --    background executions (permanent sharing checks run before transient
    --    operational checks so ineligible shared instances fail immediately)
    -- ------------------------------------------------------------------------

    -- Databases on a moved instance may belong to its target project or sit in
    -- the workspace's default project (which this script reassigns to the
    -- target project). Databases assigned to another non-default project mean
    -- the instance is shared infrastructure and cannot become dedicated. An
    -- archived row is reassigned instead, because Bytebase cannot transfer it.
    SELECT string_agg(
        format('instance=%s database=%s current_project=%s (target_project=%s)', d.instance, d.name, d.project, m.project_id),
        '; ' ORDER BY d.instance, d.name
    )
    INTO v_detail
    FROM db AS d
    JOIN _instance_move_resolved AS m ON m.instance_id = d.instance
    WHERE d.project <> m.project_id
      AND d.project NOT IN ('default', 'default-' || m.workspace_id)
      AND NOT d.deleted;
    IF v_detail IS NOT NULL THEN
        RAISE EXCEPTION 'moved instance(s) contain database(s) assigned to other non-default project(s): %', v_detail;
    END IF;

    -- Rollout converter requires task.project = instance.project for project instances.
    SELECT string_agg(
        format('instance=%s task_project=%s task_count=%s (target_project=%s)', sub.instance, sub.project, sub.cnt, sub.target_project),
        '; ' ORDER BY sub.instance, sub.project
    )
    INTO v_detail
    FROM (
        SELECT t.instance, t.project, m.project_id AS target_project, count(*) AS cnt
        FROM task AS t
        JOIN _instance_move_resolved AS m ON m.instance_id = t.instance
        WHERE t.project <> m.project_id
        GROUP BY t.instance, t.project, m.project_id
    ) AS sub;
    IF v_detail IS NOT NULL THEN
        RAISE EXCEPTION 'cross-project task history exists on moved instance(s), which is incompatible with single-project ownership: %', v_detail;
    END IF;

    SELECT string_agg(
        format('instance=%s plan_project=%s plan_count=%s (target_project=%s)', sub.inst, sub.project, sub.cnt, sub.target_project),
        '; ' ORDER BY sub.inst, sub.project
    )
    INTO v_detail
    FROM (
        SELECT mi.inst, pl.project, (v_map ->> mi.inst) AS target_project, count(DISTINCT pl.id) AS cnt
        FROM plan AS pl
        JOIN project AS p ON p.resource_id = pl.project
        CROSS JOIN LATERAL jsonb_array_elements(
            CASE WHEN jsonb_typeof(pl.config -> 'specs') = 'array' THEN pl.config -> 'specs' ELSE '[]'::jsonb END
        ) AS s(spec)
        CROSS JOIN LATERAL pg_temp._bb_spec_matched_instances(s.spec, v_map) AS mi(inst)
        WHERE p.workspace = v_workspace
          AND pl.project <> (v_map ->> mi.inst)
        GROUP BY mi.inst, pl.project
    ) AS sub;
    IF v_detail IS NOT NULL THEN
        RAISE EXCEPTION 'cross-project plan(s) reference moved instance(s): %', v_detail;
    END IF;

    SELECT string_agg(
        format('instance=%s check_project=%s count=%s (target_project=%s)', sub.inst, sub.project, sub.cnt, sub.target_project),
        '; ' ORDER BY sub.inst, sub.project
    )
    INTO v_detail
    FROM (
        SELECT matched.inst, pcr.project, (v_map ->> matched.inst) AS target_project, count(DISTINCT pcr.id) AS cnt
        FROM plan_check_run AS pcr
        JOIN project AS p ON p.resource_id = pcr.project
        CROSS JOIN LATERAL jsonb_array_elements(
            CASE WHEN jsonb_typeof(pcr.result -> 'results') = 'array' THEN pcr.result -> 'results' ELSE '[]'::jsonb END
        ) AS r(elem)
        CROSS JOIN LATERAL (SELECT pg_temp._bb_matched_instance(r.elem ->> 'target', v_map) AS inst) AS matched
        WHERE p.workspace = v_workspace
          AND matched.inst IS NOT NULL
          AND pcr.project <> (v_map ->> matched.inst)
        GROUP BY matched.inst, pcr.project
    ) AS sub;
    IF v_detail IS NOT NULL THEN
        RAISE EXCEPTION 'cross-project plan_check_run(s) reference moved instance(s): %', v_detail;
    END IF;

    SELECT string_agg(
        format('instance=%s comment_project=%s count=%s (target_project=%s)', sub.inst, sub.project, sub.cnt, sub.target_project),
        '; ' ORDER BY sub.inst, sub.project
    )
    INTO v_detail
    FROM (
        SELECT refs.inst, ic.project, (v_map ->> refs.inst) AS target_project, count(DISTINCT ic.resource_id) AS cnt
        FROM issue_comment AS ic
        JOIN project AS p ON p.resource_id = ic.project
        CROSS JOIN LATERAL (
            SELECT pg_temp._bb_spec_matched_instances(spec, v_map) AS inst
            FROM jsonb_array_elements(
                CASE WHEN jsonb_typeof(ic.payload #> '{planUpdate,fromSpecs}') = 'array' THEN ic.payload #> '{planUpdate,fromSpecs}' ELSE '[]'::jsonb END
            ) AS fs(spec)
            UNION
            SELECT pg_temp._bb_spec_matched_instances(spec, v_map) AS inst
            FROM jsonb_array_elements(
                CASE WHEN jsonb_typeof(ic.payload #> '{planUpdate,toSpecs}') = 'array' THEN ic.payload #> '{planUpdate,toSpecs}' ELSE '[]'::jsonb END
            ) AS ts(spec)
            UNION
            SELECT pg_temp._bb_matched_instance(t.elem, v_map) AS inst
            FROM jsonb_array_elements_text(
                CASE WHEN jsonb_typeof(ic.payload #> '{reviewMetadata,targets}') = 'array' THEN ic.payload #> '{reviewMetadata,targets}' ELSE '[]'::jsonb END
            ) AS t(elem)
        ) AS refs
        WHERE p.workspace = v_workspace
          AND refs.inst IS NOT NULL
          AND ic.project <> (v_map ->> refs.inst)
        GROUP BY refs.inst, ic.project
    ) AS sub;
    IF v_detail IS NOT NULL THEN
        RAISE EXCEPTION 'cross-project issue_comment(s) reference moved instance(s): %', v_detail;
    END IF;

    SELECT string_agg(
        format('instance=%s grant_project=%s count=%s (target_project=%s)', sub.inst, sub.project, sub.cnt, sub.target_project),
        '; ' ORDER BY sub.inst, sub.project
    )
    INTO v_detail
    FROM (
        SELECT matched.inst, ag.project, (v_map ->> matched.inst) AS target_project, count(DISTINCT ag.id) AS cnt
        FROM access_grant AS ag
        JOIN project AS p ON p.resource_id = ag.project
        CROSS JOIN LATERAL jsonb_array_elements_text(
            CASE WHEN jsonb_typeof(ag.payload -> 'targets') = 'array' THEN ag.payload -> 'targets' ELSE '[]'::jsonb END
        ) AS t(elem)
        CROSS JOIN LATERAL (SELECT pg_temp._bb_matched_instance(t.elem, v_map) AS inst) AS matched
        WHERE p.workspace = v_workspace
          AND matched.inst IS NOT NULL
          AND ag.project <> (v_map ->> matched.inst)
        GROUP BY matched.inst, ag.project
    ) AS sub;
    IF v_detail IS NOT NULL THEN
        RAISE EXCEPTION 'cross-project access_grant(s) reference moved instance(s): %', v_detail;
    END IF;

    SELECT string_agg(
        format('instance=%s history_project=%s count=%s (target_project=%s)', sub.inst, sub.project, sub.cnt, sub.target_project),
        '; ' ORDER BY sub.inst, sub.project
    )
    INTO v_detail
    FROM (
        SELECT m.instance_id AS inst, qh.project, m.project_id AS target_project, count(*) AS cnt
        FROM query_history AS qh
        JOIN project AS p ON p.resource_id = qh.project
        JOIN _instance_move_resolved AS m
          ON p.workspace = m.workspace_id
         AND qh.database LIKE 'instances/%'
         AND m.instance_id = pg_temp._bb_matched_instance(qh.database, v_map)
        WHERE qh.project <> m.project_id
          AND qh.project NOT IN ('default', 'default-' || m.workspace_id)
        GROUP BY m.instance_id, qh.project, m.project_id
    ) AS sub;
    IF v_detail IS NOT NULL THEN
        RAISE EXCEPTION 'query_history in other non-default project(s) references moved instance(s): %', v_detail;
    END IF;

    SELECT string_agg(
        format('instance=%s iam_policy=%s (target_project=projects/%s)', sub.inst, sub.resource, sub.target_project),
        '; ' ORDER BY sub.inst, sub.resource
    )
    INTO v_detail
    FROM (
        SELECT DISTINCT mi.inst, pol.resource, (v_map ->> mi.inst) AS target_project
        FROM policy AS pol
        CROSS JOIN LATERAL jsonb_array_elements(
            CASE
                WHEN pol.workspace = v_workspace AND pol.type = 'IAM' AND jsonb_typeof(pol.payload -> 'bindings') = 'array'
                THEN pol.payload -> 'bindings'
                ELSE '[]'::jsonb
            END
        ) AS b(binding)
        CROSS JOIN LATERAL pg_temp._bb_cel_named_instances(b.binding #>> '{condition,expression}') AS mi(inst)
        WHERE pol.type = 'IAM'
          AND pol.resource_type = 'PROJECT'
          AND pol.workspace = v_workspace
          AND pol.resource <> 'projects/' || (v_map ->> mi.inst)
    ) AS sub;
    IF v_detail IS NOT NULL THEN
        RAISE EXCEPTION 'another project''s IAM policy condition references moved instance(s); remove or move those bindings first: %', v_detail;
    END IF;

    -- Checked before the rewrite, on the conditions as stored: afterwards a
    -- rewritten condition cannot be told from one stored that way.
    SELECT string_agg(sub.cond, '; ' ORDER BY sub.cond)
    INTO v_detail
    FROM (
        SELECT DISTINCT format('instance=%s iam_policy=%s', hit.inst, pol.resource) AS cond
        FROM policy AS pol
        CROSS JOIN LATERAL (
            SELECT CASE
                WHEN pol.resource_type = 'WORKSPACE' THEN ''
                WHEN pol.resource_type = 'PROJECT' THEN substr(pol.resource, 10)
            END AS scope
        ) AS sc
        CROSS JOIN LATERAL jsonb_array_elements(
            CASE
                WHEN pol.workspace = v_workspace
                 AND pol.type = 'IAM'
                 AND (pol.resource_type = 'WORKSPACE' OR sc.scope IN (SELECT project_id FROM _instance_move_resolved))
                 AND jsonb_typeof(pol.payload -> 'bindings') = 'array'
                THEN pol.payload -> 'bindings'
                ELSE '[]'::jsonb
            END
        ) AS b(binding)
        CROSS JOIN LATERAL (
            SELECT s.inst
            FROM pg_temp._bb_cel_stale_instances(sc.scope, b.binding #>> '{condition,expression}') AS s(inst)
            UNION
            SELECT u.inst
            FROM pg_temp._bb_cel_unmatched_instances(sc.scope, b.binding #>> '{condition,expression}') AS u(inst)
        ) AS hit
        WHERE pol.type = 'IAM'
          AND pol.workspace = v_workspace
          AND (pol.resource_type = 'WORKSPACE' OR sc.scope IN (SELECT project_id FROM _instance_move_resolved))
    ) AS sub;
    IF v_detail IS NOT NULL THEN
        RAISE EXCEPTION 'IAM condition(s) cannot be carried over to the moved instance(s): %', v_detail;
    END IF;

    -- An OPEN role-grant issue can still be approved after the move (which
    -- copies its condition verbatim into the project IAM policy), so one whose
    -- condition cannot carry over blocks the move. Already-completed (DONE or
    -- CANCELED) issues are immutable history and emit a warning instead.
    SELECT string_agg(sub.cond, '; ' ORDER BY sub.cond)
    INTO v_detail
    FROM (
        SELECT DISTINCT format('instance=%s issue=projects/%s/issues/%s', hit.inst, i.project, i.id) AS cond
        FROM issue AS i
        JOIN project AS p ON p.resource_id = i.project
        CROSS JOIN LATERAL (
            SELECT CASE
                WHEN p.workspace = v_workspace AND i.type = 'ROLE_GRANT' AND i.status = 'OPEN'
                THEN i.payload #>> '{roleGrant,condition,expression}'
            END AS expr
        ) AS scoped
        CROSS JOIN LATERAL (
            SELECT n.inst
            FROM pg_temp._bb_cel_named_instances(scoped.expr) AS n(inst)
            WHERE i.project <> (v_map ->> n.inst)
            UNION
            SELECT s.inst
            FROM pg_temp._bb_cel_stale_instances(
                i.project,
                CASE WHEN i.project IN (SELECT project_id FROM _instance_move_resolved) THEN scoped.expr END
            ) AS s(inst)
            UNION
            SELECT u.inst
            FROM pg_temp._bb_cel_unmatched_instances(
                i.project,
                CASE WHEN i.project IN (SELECT project_id FROM _instance_move_resolved) THEN scoped.expr END
            ) AS u(inst)
        ) AS hit
        WHERE i.type = 'ROLE_GRANT'
          AND i.status = 'OPEN'
          AND p.workspace = v_workspace
    ) AS sub;
    IF v_detail IS NOT NULL THEN
        RAISE EXCEPTION 'open role-grant issue(s) hold IAM condition(s) that cannot be carried over to the moved instance(s); cancel (and recreate) them before migrating: %', v_detail;
    END IF;

    SELECT string_agg(
        format('instance=%s project=%s plan=%s task_run=%s status=%s', t.instance, tr.project, t.plan_id, tr.id, tr.status),
        '; ' ORDER BY t.instance, tr.project, tr.id
    )
    INTO v_detail
    FROM task_run AS tr
    JOIN task AS t ON t.project = tr.project AND t.id = tr.task_id
    JOIN _instance_move_resolved AS m ON m.instance_id = t.instance
    WHERE tr.status IN ('PENDING', 'AVAILABLE', 'RUNNING');
    IF v_detail IS NOT NULL THEN
        RAISE EXCEPTION 'active task_run(s) exist on instance(s) being moved; cancel or finish them before migrating: %', v_detail;
    END IF;

    SELECT string_agg(
        format('project=%s plan=%s plan_check_run=%s status=%s', pcr.project, pcr.plan_id, pcr.id, pcr.status),
        '; ' ORDER BY pcr.project, pcr.id
    )
    INTO v_detail
    FROM plan_check_run AS pcr
    JOIN plan AS pl ON pl.project = pcr.project AND pl.id = pcr.plan_id
    JOIN project AS p ON p.resource_id = pl.project
    WHERE p.workspace = v_workspace
      AND pcr.status IN ('AVAILABLE', 'RUNNING')
      AND jsonb_typeof(pl.config -> 'specs') = 'array'
      AND EXISTS (
          SELECT 1
          FROM jsonb_array_elements(pl.config -> 'specs') AS s(spec)
          WHERE EXISTS (SELECT 1 FROM pg_temp._bb_spec_matched_instances(s.spec, v_map))
             OR pg_temp._bb_spec_may_reach_moved_instance(s.spec, pl.project, v_map)
      );
    IF v_detail IS NOT NULL THEN
        RAISE EXCEPTION 'active plan_check_run(s) exist on plan(s) targeting moved instance(s); wait for completion or cancel first: %', v_detail;
    END IF;

    SELECT string_agg(
        format('project=%s issue=%s status=%s', sub.project, sub.issue_id, sub.status),
        '; ' ORDER BY sub.project, sub.issue_id, sub.status
    )
    INTO v_detail
    FROM (
        SELECT DISTINCT rr.project, rr.issue_id, rr.status
        FROM review_run AS rr
        JOIN issue AS i ON i.project = rr.project AND i.id = rr.issue_id
        JOIN plan AS pl ON pl.project = i.project AND pl.id = i.plan_id
        JOIN project AS p ON p.resource_id = pl.project
        WHERE p.workspace = v_workspace
          AND rr.status IN ('AVAILABLE', 'RUNNING')
          AND jsonb_typeof(pl.config -> 'specs') = 'array'
          AND EXISTS (
              SELECT 1
              FROM jsonb_array_elements(pl.config -> 'specs') AS s(spec)
              WHERE EXISTS (SELECT 1 FROM pg_temp._bb_spec_matched_instances(s.spec, v_map))
                 OR pg_temp._bb_spec_may_reach_moved_instance(s.spec, pl.project, v_map)
          )
    ) AS sub;
    IF v_detail IS NOT NULL THEN
        RAISE EXCEPTION 'active review_run(s) exist on issue(s) targeting moved instance(s); wait for completion first: %', v_detail;
    END IF;

    -- CreateRollout expands database-group targets dynamically against the
    -- project's current databases, so an unrolled-out group plan cannot sit in
    -- a project that is receiving reassigned default-project databases during the move.
    SELECT string_agg(
        format('project=%s plan=%s', pl.project, pl.id),
        '; ' ORDER BY pl.project, pl.id
    )
    INTO v_detail
    FROM plan AS pl
    WHERE NOT pl.deleted
      AND pl.project IN (
          SELECT DISTINCT m.project_id
          FROM _instance_move_resolved AS m
          WHERE EXISTS (
              SELECT 1
              FROM db AS d
              WHERE d.instance = m.instance_id
                AND d.project IN ('default', 'default-' || m.workspace_id)
                AND NOT d.deleted
          )
      )
      AND COALESCE((pl.config ->> 'hasRollout')::boolean, FALSE) = FALSE
      AND NOT EXISTS (
          SELECT 1
          FROM task AS t
          WHERE t.project = pl.project
            AND t.plan_id = pl.id
      )
      AND NOT EXISTS (
          SELECT 1
          FROM issue AS i
          WHERE i.project = pl.project
            AND i.plan_id = pl.id
            AND i.status = 'DONE'
      )
      AND jsonb_typeof(pl.config -> 'specs') = 'array'
      AND EXISTS (
          SELECT 1
          FROM jsonb_array_elements(pl.config -> 'specs') AS s(spec)
          WHERE pg_temp._bb_spec_may_reach_moved_instance(s.spec, pl.project, v_map)
      );
    IF v_detail IS NOT NULL THEN
        RAISE EXCEPTION 'unrolled-out plan(s) in target project(s) target database group(s) while database(s) are being reassigned into the project; roll out, update, or delete those plan(s) first: %', v_detail;
    END IF;

    INSERT INTO _instance_move_warning (message)
    SELECT DISTINCT format(
        'role-grant issue projects/%s/issues/%s (%s) holds a condition for instance %s that the move cannot carry over; its historical condition was left unchanged',
        i.project, i.id, i.status, hit.inst
    )
    FROM issue AS i
    JOIN project AS p ON p.resource_id = i.project
    CROSS JOIN LATERAL (
        SELECT CASE
            WHEN p.workspace = v_workspace AND i.type = 'ROLE_GRANT' AND i.status <> 'OPEN'
            THEN i.payload #>> '{roleGrant,condition,expression}'
        END AS expr
    ) AS scoped
    CROSS JOIN LATERAL (
        SELECT n.inst
        FROM pg_temp._bb_cel_named_instances(scoped.expr) AS n(inst)
        WHERE i.project <> (v_map ->> n.inst)
        UNION
        SELECT s.inst
        FROM pg_temp._bb_cel_stale_instances(
            i.project,
            CASE WHEN i.project IN (SELECT project_id FROM _instance_move_resolved) THEN scoped.expr END
        ) AS s(inst)
        UNION
        SELECT u.inst
        FROM pg_temp._bb_cel_unmatched_instances(
            i.project,
            CASE WHEN i.project IN (SELECT project_id FROM _instance_move_resolved) THEN scoped.expr END
        ) AS u(inst)
    ) AS hit
    WHERE i.type = 'ROLE_GRANT'
      AND i.status <> 'OPEN'
      AND p.workspace = v_workspace;

    INSERT INTO _instance_move_warning (message)
    SELECT format(
        'instance %s reassigns archived or sync-excluded database %s from projects/%s into projects/%s (db.deleted = TRUE); verify projects/%s should own it',
        m.instance_id, d.name, d.project, m.project_id, m.project_id
    )
    FROM db AS d
    JOIN _instance_move_resolved AS m ON m.instance_id = d.instance
    WHERE d.project <> m.project_id
      AND d.project NOT IN ('default', 'default-' || m.workspace_id)
      AND d.deleted;

    INSERT INTO _instance_move_warning (message)
    SELECT format(
        'instance %s reassigns %s default-project database(s) into projects/%s, which defines database group(s); verify group rules still match only the intended databases',
        m.instance_id, m.databases_from_default, m.project_id
    )
    FROM _instance_move_resolved AS m
    WHERE m.databases_from_default > 0
      AND EXISTS (SELECT 1 FROM db_group AS dg WHERE dg.project = m.project_id);

    INSERT INTO _instance_move_warning (message)
    SELECT format(
        'instance %s reassigns %s default-project database(s) into projects/%s, which has project %s policy row(s); verify those databases should inherit them',
        m.instance_id, m.databases_from_default, m.project_id, pol.type
    )
    FROM _instance_move_resolved AS m
    JOIN policy AS pol
      ON pol.workspace = m.workspace_id
     AND pol.resource_type = 'PROJECT'
     AND pol.resource = 'projects/' || m.project_id
     AND pol.type IN ('MASKING_EXEMPTION', 'QUERY_DATA')
    WHERE m.databases_from_default > 0;

    INSERT INTO _instance_move_warning (message)
    SELECT DISTINCT format(
        'projects/%s IAM policy has a conditional binding for %s; InstanceService RPCs ignore database, schema, and table CEL conditions, so those members gain full instance administration on moved instance %s',
        m.project_id, b.binding ->> 'role', m.instance_id
    )
    FROM _instance_move_resolved AS m
    JOIN policy AS pol
      ON pol.workspace = m.workspace_id
     AND pol.resource_type = 'PROJECT'
     AND pol.resource = 'projects/' || m.project_id
     AND pol.type = 'IAM'
    CROSS JOIN LATERAL jsonb_array_elements(
        CASE
            WHEN pol.workspace = m.workspace_id
             AND pol.resource_type = 'PROJECT'
             AND pol.resource = 'projects/' || m.project_id
             AND pol.type = 'IAM'
             AND jsonb_typeof(pol.payload -> 'bindings') = 'array'
            THEN pol.payload -> 'bindings'
            ELSE '[]'::jsonb
        END
    ) AS b(binding)
    WHERE pg_temp._bb_cel_scopes_resource(
        CASE
            WHEN pol.workspace = m.workspace_id
             AND pol.resource_type = 'PROJECT'
             AND pol.resource = 'projects/' || m.project_id
             AND pol.type = 'IAM'
            THEN b.binding #>> '{condition,expression}'
        END
    )
      AND (
          (b.binding ->> 'role') IN ('roles/projectOwner', 'roles/workspaceAdmin', 'roles/workspaceDBA')
          OR EXISTS (
              SELECT 1
              FROM role AS r
              WHERE r.workspace = m.workspace_id
                AND 'roles/' || r.resource_id = (b.binding ->> 'role')
                AND jsonb_typeof(r.permissions -> 'permissions') = 'array'
                AND EXISTS (
                    SELECT 1
                    FROM jsonb_array_elements_text(r.permissions -> 'permissions') AS perm(p)
                    WHERE perm.p LIKE 'bb.instances.%'
                       OR perm.p LIKE 'bb.instanceRoles.%'
                )
          )
      );

    SELECT jsonb_agg(
        jsonb_build_object(
            'ord', ord,
            'mode', v_mode,
            'instance_id', instance_id,
            'old_name', old_instance_name,
            'new_name', new_instance_name,
            'target_project', 'projects/' || project_id,
            'databases_in_project', databases_in_project,
            'databases_from_default', databases_from_default
        )
        ORDER BY ord
    )
    INTO v_instance_rows
    FROM _instance_move_resolved;

    -- ------------------------------------------------------------------------
    -- 4. Rewrite metadata (move.go rolls the outer transaction back when
    --    apply = FALSE)
    -- ------------------------------------------------------------------------
        -- Step 1: instance.project
        UPDATE instance AS i
        SET project = m.project_id
        FROM _instance_move_resolved AS m
        WHERE i.resource_id = m.instance_id
          AND i.workspace = m.workspace_id
          AND i.project IS NULL;
        GET DIAGNOSTICS v_count = ROW_COUNT;
        v_table_rows := v_table_rows || jsonb_build_array(jsonb_build_object('step', 1, 'mode', v_mode, 'target', 'instance.project', 'rows_changed', v_count));

        -- Step 2: db.project (default-project and archived databases reassigned to target project)
        UPDATE db AS d
        SET project = m.project_id
        FROM _instance_move_resolved AS m
        WHERE d.instance = m.instance_id
          AND d.project <> m.project_id;
        GET DIAGNOSTICS v_count = ROW_COUNT;
        v_table_rows := v_table_rows || jsonb_build_array(jsonb_build_object('step', 2, 'mode', v_mode, 'target', 'db.project', 'rows_changed', v_count));

        -- Step 3: db_schema.config.name (legacy catalog name, if populated)
        UPDATE db_schema AS ds
        SET config = jsonb_set(
            ds.config,
            '{name}',
            to_jsonb(pg_temp._bb_rewrite_database_name(ds.config ->> 'name', v_map))
        )
        FROM _instance_move_resolved AS m
        WHERE ds.instance = m.instance_id
          AND jsonb_typeof(ds.config -> 'name') = 'string'
          AND (ds.config ->> 'name') IS DISTINCT FROM pg_temp._bb_rewrite_database_name(ds.config ->> 'name', v_map);
        GET DIAGNOSTICS v_count = ROW_COUNT;
        v_table_rows := v_table_rows || jsonb_build_array(jsonb_build_object('step', 3, 'mode', v_mode, 'target', 'db_schema.config', 'rows_changed', v_count));

        -- Step 4: plan.config.specs
        WITH rewritten AS (
            SELECT
                pl.project,
                pl.id,
                jsonb_set(
                    pl.config,
                    '{specs}',
                    COALESCE(
                        (
                            SELECT jsonb_agg(pg_temp._bb_rewrite_plan_spec(spec, v_map) ORDER BY ord)
                            FROM jsonb_array_elements(pl.config -> 'specs') WITH ORDINALITY AS s(spec, ord)
                        ),
                        '[]'::jsonb
                    )
                ) AS new_config
            FROM plan AS pl
            WHERE pl.project IN (SELECT DISTINCT project_id FROM _instance_move_resolved)
              AND jsonb_typeof(pl.config -> 'specs') = 'array'
              AND EXISTS (
                  SELECT 1
                  FROM jsonb_array_elements(pl.config -> 'specs') AS s(spec)
                  CROSS JOIN LATERAL pg_temp._bb_spec_matched_instances(s.spec, v_map) AS mi(inst)
              )
        )
        UPDATE plan AS pl
        SET config = r.new_config
        FROM rewritten AS r
        WHERE pl.project = r.project
          AND pl.id = r.id
          AND pl.config IS DISTINCT FROM r.new_config;
        GET DIAGNOSTICS v_count = ROW_COUNT;
        v_table_rows := v_table_rows || jsonb_build_array(jsonb_build_object('step', 4, 'mode', v_mode, 'target', 'plan.config', 'rows_changed', v_count));

        -- Step 5: plan_check_run.result.results[].target
        WITH rewritten AS (
            SELECT
                pcr.project,
                pcr.id,
                pg_temp._bb_rewrite_plan_check_result(pcr.result, v_map) AS new_result
            FROM plan_check_run AS pcr
            WHERE pcr.project IN (SELECT DISTINCT project_id FROM _instance_move_resolved)
              AND jsonb_typeof(pcr.result -> 'results') = 'array'
              AND EXISTS (
                  SELECT 1
                  FROM jsonb_array_elements(pcr.result -> 'results') AS r(elem)
                  WHERE jsonb_typeof(r.elem) = 'object'
                    AND pg_temp._bb_matched_instance(r.elem ->> 'target', v_map) IS NOT NULL
              )
        )
        UPDATE plan_check_run AS pcr
        SET result = r.new_result
        FROM rewritten AS r
        WHERE pcr.project = r.project
          AND pcr.id = r.id
          AND pcr.result IS DISTINCT FROM r.new_result;
        GET DIAGNOSTICS v_count = ROW_COUNT;
        v_table_rows := v_table_rows || jsonb_build_array(jsonb_build_object('step', 5, 'mode', v_mode, 'target', 'plan_check_run.result', 'rows_changed', v_count));

        -- Step 6: issue.payload.roleGrant.condition.expression (target projects only;
        -- non-OPEN issues naming another project's moved instance keep their historical condition)
        WITH target_projects AS (
            SELECT DISTINCT project_id FROM _instance_move_resolved
        ),
        rewritten AS (
            SELECT
                i.project,
                i.id,
                CASE
                    WHEN i.project IN (SELECT project_id FROM target_projects)
                     AND i.type = 'ROLE_GRANT'
                     AND jsonb_typeof(i.payload #> '{roleGrant,condition,expression}') = 'string'
                    THEN jsonb_set(
                        i.payload,
                        '{roleGrant,condition,expression}',
                        to_jsonb(pg_temp._bb_rewrite_cel_expr(i.project, i.payload #>> '{roleGrant,condition,expression}'))
                    )
                    ELSE i.payload
                END AS new_payload
            FROM issue AS i
            WHERE i.project IN (SELECT project_id FROM target_projects)
              AND i.type = 'ROLE_GRANT'
              AND jsonb_typeof(i.payload #> '{roleGrant,condition,expression}') = 'string'
              AND (
                  i.status = 'OPEN'
                  OR NOT EXISTS (
                      SELECT 1
                      FROM pg_temp._bb_cel_named_instances(
                          CASE
                              WHEN i.project IN (SELECT project_id FROM target_projects)
                               AND i.type = 'ROLE_GRANT'
                              THEN i.payload #>> '{roleGrant,condition,expression}'
                          END
                      ) AS n(inst)
                      WHERE i.project <> (v_map ->> n.inst)
                  )
              )
        )
        UPDATE issue AS i
        SET payload = r.new_payload,
            updated_at = CASE
                WHEN i.status = 'OPEN' THEN GREATEST(clock_timestamp(), i.updated_at + interval '1 millisecond')
                ELSE i.updated_at
            END
        FROM rewritten AS r
        WHERE i.project = r.project
          AND i.id = r.id
          AND i.payload IS DISTINCT FROM r.new_payload;
        GET DIAGNOSTICS v_count = ROW_COUNT;
        v_table_rows := v_table_rows || jsonb_build_array(jsonb_build_object('step', 6, 'mode', v_mode, 'target', 'issue.payload (roleGrant)', 'rows_changed', v_count));

        -- Step 7: issue_comment.payload (planUpdate specs and reviewMetadata.targets)
        WITH rewritten AS (
            SELECT
                ic.resource_id,
                ic.project,
                pg_temp._bb_rewrite_issue_comment_payload(ic.payload, v_map) AS new_payload
            FROM issue_comment AS ic
            WHERE ic.project IN (SELECT DISTINCT project_id FROM _instance_move_resolved)
              AND (
                  (
                      jsonb_typeof(ic.payload #> '{planUpdate,fromSpecs}') = 'array'
                      AND EXISTS (
                          SELECT 1
                          FROM jsonb_array_elements(ic.payload #> '{planUpdate,fromSpecs}') AS fs(spec)
                          CROSS JOIN LATERAL pg_temp._bb_spec_matched_instances(fs.spec, v_map)
                      )
                  )
                  OR (
                      jsonb_typeof(ic.payload #> '{planUpdate,toSpecs}') = 'array'
                      AND EXISTS (
                          SELECT 1
                          FROM jsonb_array_elements(ic.payload #> '{planUpdate,toSpecs}') AS ts(spec)
                          CROSS JOIN LATERAL pg_temp._bb_spec_matched_instances(ts.spec, v_map)
                      )
                  )
                  OR (
                      jsonb_typeof(ic.payload #> '{reviewMetadata,targets}') = 'array'
                      AND EXISTS (
                          SELECT 1
                          FROM jsonb_array_elements_text(ic.payload #> '{reviewMetadata,targets}') AS t(elem)
                          WHERE pg_temp._bb_matched_instance(t.elem, v_map) IS NOT NULL
                      )
                  )
              )
        )
        UPDATE issue_comment AS ic
        SET payload = r.new_payload
        FROM rewritten AS r
        WHERE ic.resource_id = r.resource_id
          AND ic.project = r.project
          AND ic.payload IS DISTINCT FROM r.new_payload;
        GET DIAGNOSTICS v_count = ROW_COUNT;
        v_table_rows := v_table_rows || jsonb_build_array(jsonb_build_object('step', 7, 'mode', v_mode, 'target', 'issue_comment.payload', 'rows_changed', v_count));

        -- Step 8: task_run_log.payload (priorBackupEnd.priorBackupDetail.items)
        -- task_run_log has no primary key by design (BYT-10035); target_runs is
        -- keyed on task_run's primary key (project, id) so each log row matches
        -- at most one row via idx_task_run_log_project_task_run_id_created_at.
        WITH target_runs AS (
            SELECT tr.project, tr.id
            FROM _instance_move_resolved AS m
            JOIN task AS t
              ON t.project = m.project_id
             AND t.instance = m.instance_id
            JOIN task_run AS tr
              ON tr.project = t.project
             AND tr.task_id = t.id
        )
        UPDATE task_run_log AS trl
        SET payload = pg_temp._bb_rewrite_task_run_log_payload(trl.payload, v_map)
        FROM target_runs AS r
        WHERE trl.project = r.project
          AND trl.task_run_id = r.id
          AND jsonb_typeof(trl.payload #> '{priorBackupEnd,priorBackupDetail,items}') = 'array'
          AND EXISTS (
              SELECT 1
              FROM jsonb_array_elements(trl.payload #> '{priorBackupEnd,priorBackupDetail,items}') AS b(item)
              WHERE pg_temp._bb_matched_instance(b.item #>> '{sourceTable,database}', v_map) IS NOT NULL
                 OR pg_temp._bb_matched_instance(b.item #>> '{targetTable,database}', v_map) IS NOT NULL
          );
        GET DIAGNOSTICS v_count = ROW_COUNT;
        v_table_rows := v_table_rows || jsonb_build_array(jsonb_build_object('step', 8, 'mode', v_mode, 'target', 'task_run_log.payload', 'rows_changed', v_count));

        -- Step 9: access_grant.payload.targets
        WITH rewritten AS (
            SELECT
                ag.id,
                ag.project,
                pg_temp._bb_rewrite_access_grant_payload(ag.payload, v_map) AS new_payload
            FROM access_grant AS ag
            WHERE ag.project IN (SELECT DISTINCT project_id FROM _instance_move_resolved)
              AND jsonb_typeof(ag.payload -> 'targets') = 'array'
              AND EXISTS (
                  SELECT 1
                  FROM jsonb_array_elements_text(ag.payload -> 'targets') AS t(elem)
                  WHERE pg_temp._bb_matched_instance(t.elem, v_map) IS NOT NULL
              )
        )
        UPDATE access_grant AS ag
        SET payload = r.new_payload
        FROM rewritten AS r
        WHERE ag.id = r.id
          AND ag.project = r.project
          AND ag.payload IS DISTINCT FROM r.new_payload;
        GET DIAGNOSTICS v_count = ROW_COUNT;
        v_table_rows := v_table_rows || jsonb_build_array(jsonb_build_object('step', 9, 'mode', v_mode, 'target', 'access_grant.payload', 'rows_changed', v_count));

        -- Step 10: saved_query.payload.database in target project
        UPDATE saved_query AS sq
        SET payload = jsonb_set(
            sq.payload,
            '{database}',
            to_jsonb(pg_temp._bb_rewrite_database_name(sq.payload ->> 'database', v_map))
        )
        FROM _instance_move_resolved AS m
        WHERE sq.project = m.project_id
          AND (sq.payload ->> 'database') LIKE 'instances/%'
          AND pg_temp._bb_matched_instance(sq.payload ->> 'database', v_map) = m.instance_id
          AND (sq.payload ->> 'database') IS DISTINCT FROM pg_temp._bb_rewrite_database_name(sq.payload ->> 'database', v_map);
        GET DIAGNOSTICS v_count = ROW_COUNT;
        v_table_rows := v_table_rows || jsonb_build_array(jsonb_build_object('step', 10, 'mode', v_mode, 'target', 'saved_query.payload (rewritten)', 'rows_changed', v_count));

        -- Step 11: saved_query.payload.database dangling soft links outside target project
        UPDATE saved_query AS sq
        SET payload = sq.payload - 'database'
        FROM project AS p, _instance_move_resolved AS m
        WHERE p.resource_id = sq.project
          AND p.workspace = m.workspace_id
          AND sq.project <> m.project_id
          AND (sq.payload ->> 'database') LIKE 'instances/%'
          AND pg_temp._bb_matched_instance(sq.payload ->> 'database', v_map) = m.instance_id;
        GET DIAGNOSTICS v_count = ROW_COUNT;
        v_table_rows := v_table_rows || jsonb_build_array(jsonb_build_object('step', 11, 'mode', v_mode, 'target', 'saved_query.payload (cleared stale cross-project)', 'rows_changed', v_count));

        -- Step 12: query_history.database (and default-project reassignment)
        UPDATE query_history AS qh
        SET database = pg_temp._bb_rewrite_database_name(qh.database, v_map),
            project = CASE
                WHEN qh.project IN ('default', 'default-' || m.workspace_id) THEN m.project_id
                ELSE qh.project
            END
        FROM _instance_move_resolved AS m
        JOIN project AS p
          ON p.workspace = m.workspace_id
         AND p.resource_id IN (m.project_id, 'default', 'default-' || m.workspace_id)
        WHERE qh.project = p.resource_id
          AND qh.database LIKE 'instances/%'
          AND split_part(qh.database, '/', 2) = m.instance_id
          AND qh.database IS DISTINCT FROM pg_temp._bb_rewrite_database_name(qh.database, v_map);
        GET DIAGNOSTICS v_count = ROW_COUNT;
        v_table_rows := v_table_rows || jsonb_build_array(jsonb_build_object('step', 12, 'mode', v_mode, 'target', 'query_history.database', 'rows_changed', v_count));

        -- Step 13: policy.payload (IAM binding CEL conditions; bump updated_at for etag)
        WITH target_projects AS (
            SELECT DISTINCT project_id FROM _instance_move_resolved
        ),
        rewritten AS (
            SELECT
                pol.workspace,
                pol.resource_type,
                pol.resource,
                pol.type,
                CASE
                    WHEN pol.workspace = v_workspace
                     AND pol.type = 'IAM'
                     AND pol.resource_type = 'WORKSPACE'
                     AND jsonb_typeof(pol.payload -> 'bindings') = 'array'
                    THEN pg_temp._bb_rewrite_iam_policy_payload('', pol.payload)
                    WHEN pol.workspace = v_workspace
                     AND pol.type = 'IAM'
                     AND pol.resource_type = 'PROJECT'
                     AND substr(pol.resource, 10) IN (SELECT project_id FROM target_projects)
                     AND jsonb_typeof(pol.payload -> 'bindings') = 'array'
                    THEN pg_temp._bb_rewrite_iam_policy_payload(substr(pol.resource, 10), pol.payload)
                    ELSE pol.payload
                END AS new_payload
            FROM policy AS pol
            WHERE pol.workspace = v_workspace
              AND pol.type = 'IAM'
              AND (
                  pol.resource_type = 'WORKSPACE'
                  OR (pol.resource_type = 'PROJECT' AND substr(pol.resource, 10) IN (SELECT project_id FROM target_projects))
              )
              AND jsonb_typeof(pol.payload -> 'bindings') = 'array'
        )
        UPDATE policy AS pol
        SET payload = r.new_payload,
            updated_at = GREATEST(clock_timestamp(), pol.updated_at + interval '1 millisecond')
        FROM rewritten AS r
        WHERE pol.workspace = r.workspace
          AND pol.resource_type = r.resource_type
          AND pol.resource = r.resource
          AND pol.type = r.type
          AND pol.payload IS DISTINCT FROM r.new_payload;
        GET DIAGNOSTICS v_count = ROW_COUNT;
        v_table_rows := v_table_rows || jsonb_build_array(jsonb_build_object('step', 13, 'mode', v_mode, 'target', 'policy.payload (IAM)', 'rows_changed', v_count));

        -- --------------------------------------------------------------------
        -- 5. Post-rewrite verification: store invariants + structured allowlist
        -- --------------------------------------------------------------------
        IF EXISTS (
            SELECT 1
            FROM _instance_move_resolved AS m
            JOIN instance AS i ON i.resource_id = m.instance_id
            WHERE i.project IS DISTINCT FROM m.project_id
               OR i.deleted
        ) THEN
            RAISE EXCEPTION 'post-check failed: instance.project mismatch after rewrite';
        END IF;

        IF EXISTS (
            SELECT 1
            FROM db AS d
            JOIN _instance_move_resolved AS m ON m.instance_id = d.instance
            WHERE d.project IS DISTINCT FROM m.project_id
        ) THEN
            RAISE EXCEPTION 'post-check failed: db.project mismatch after rewrite';
        END IF;

        IF EXISTS (
            SELECT 1
            FROM task AS t
            JOIN _instance_move_resolved AS m ON m.instance_id = t.instance
            WHERE t.project IS DISTINCT FROM m.project_id
        ) THEN
            RAISE EXCEPTION 'post-check failed: task.project mismatch after rewrite';
        END IF;

        IF EXISTS (
            SELECT 1
            FROM _instance_move_resolved AS m
            JOIN project AS p
              ON p.workspace = m.workspace_id
             AND (p.resource_id IN ('default', 'default-' || m.workspace_id) OR p.resource_id IN (SELECT project_id FROM _instance_move_resolved))
            JOIN query_history AS qh
              ON qh.project = p.resource_id
            WHERE qh.database LIKE 'projects/%/instances/%/databases/%'
              AND split_part(qh.database, '/', 1) = 'projects'
              AND split_part(qh.database, '/', 2) = m.project_id
              AND split_part(qh.database, '/', 3) = 'instances'
              AND split_part(qh.database, '/', 4) = m.instance_id
              AND split_part(qh.database, '/', 5) = 'databases'
              AND qh.project IS DISTINCT FROM m.project_id
        ) THEN
            RAISE EXCEPTION 'post-check failed: query_history.project mismatch after rewrite';
        END IF;

        -- Verify every structured resource-name field across all projects in
        -- the workspace has zero unprefixed references to any moved instance,
        -- and every IAM condition the move planned to rewrite was rewritten,
        -- reporting exact row keys otherwise. Error text is not checked: like
        -- audit_log, it keeps the name in use when it was written.
        FOR v_rec IN
            WITH hits AS (
                SELECT 'db_schema.config.name' AS tbl, format('(%s, %s)', ds.instance, ds.db_name) AS row_key
                FROM db_schema AS ds
                JOIN instance AS i ON i.resource_id = ds.instance
                WHERE i.workspace = v_workspace
                  AND pg_temp._bb_matched_instance(ds.config ->> 'name', v_map) IS NOT NULL

                UNION ALL

                SELECT 'plan.config.specs', format('(%s, %s)', pl.project, pl.id)
                FROM plan AS pl
                WHERE pl.project IN (SELECT DISTINCT project_id FROM _instance_move_resolved)
                  AND jsonb_typeof(pl.config -> 'specs') = 'array'
                  AND EXISTS (
                      SELECT 1
                      FROM jsonb_array_elements(pl.config -> 'specs') AS s(spec)
                      CROSS JOIN LATERAL pg_temp._bb_spec_matched_instances(s.spec, v_map) AS mi(inst)
                  )

                UNION ALL

                SELECT 'plan_check_run.result', format('(%s, %s)', pcr.project, pcr.id)
                FROM plan_check_run AS pcr
                WHERE pcr.project IN (SELECT DISTINCT project_id FROM _instance_move_resolved)
                  AND jsonb_typeof(pcr.result -> 'results') = 'array'
                  AND EXISTS (
                      SELECT 1
                      FROM jsonb_array_elements(pcr.result -> 'results') AS r(elem)
                      WHERE pg_temp._bb_matched_instance(r.elem ->> 'target', v_map) IS NOT NULL
                  )

                UNION ALL

                SELECT 'issue.payload.roleGrant.condition (not rewritten)', format('(%s, %s)', i.project, i.id)
                FROM issue AS i
                WHERE i.project IN (SELECT DISTINCT project_id FROM _instance_move_resolved)
                  AND i.type = 'ROLE_GRANT'
                  AND jsonb_typeof(i.payload #> '{roleGrant,condition,expression}') = 'string'
                  AND (
                      i.status = 'OPEN'
                      OR NOT EXISTS (
                          SELECT 1
                          FROM pg_temp._bb_cel_named_instances(
                              CASE
                                  WHEN i.project IN (SELECT DISTINCT project_id FROM _instance_move_resolved)
                                   AND i.type = 'ROLE_GRANT'
                                  THEN i.payload #>> '{roleGrant,condition,expression}'
                              END
                          ) AS n(inst)
                          WHERE i.project <> (v_map ->> n.inst)
                      )
                  )
                  AND (
                      CASE
                          WHEN i.project IN (SELECT DISTINCT project_id FROM _instance_move_resolved)
                           AND i.type = 'ROLE_GRANT'
                          THEN pg_temp._bb_rewrite_cel_expr(i.project, i.payload #>> '{roleGrant,condition,expression}')
                      END
                  ) IS DISTINCT FROM (i.payload #>> '{roleGrant,condition,expression}')

                UNION ALL

                SELECT 'issue_comment.payload', format('(%s, %s)', ic.project, ic.resource_id)
                FROM issue_comment AS ic
                WHERE ic.project IN (SELECT DISTINCT project_id FROM _instance_move_resolved)
                  AND ((
                    jsonb_typeof(ic.payload #> '{planUpdate,fromSpecs}') = 'array'
                    AND EXISTS (
                        SELECT 1
                        FROM jsonb_array_elements(ic.payload #> '{planUpdate,fromSpecs}') AS fs(spec)
                        CROSS JOIN LATERAL pg_temp._bb_spec_matched_instances(fs.spec, v_map)
                    )
                ) OR (
                    jsonb_typeof(ic.payload #> '{planUpdate,toSpecs}') = 'array'
                    AND EXISTS (
                        SELECT 1
                        FROM jsonb_array_elements(ic.payload #> '{planUpdate,toSpecs}') AS ts(spec)
                        CROSS JOIN LATERAL pg_temp._bb_spec_matched_instances(ts.spec, v_map)
                    )
                ) OR (
                    jsonb_typeof(ic.payload #> '{reviewMetadata,targets}') = 'array'
                    AND EXISTS (
                        SELECT 1
                        FROM jsonb_array_elements_text(ic.payload #> '{reviewMetadata,targets}') AS t(elem)
                        WHERE pg_temp._bb_matched_instance(t.elem, v_map) IS NOT NULL
                    )
                ))

                UNION ALL

                SELECT 'task_run_log.payload', format('(project=%s, task_run_id=%s)', trl.project, trl.task_run_id)
                FROM _instance_move_resolved AS m
                JOIN task AS t
                  ON t.project = m.project_id
                 AND t.instance = m.instance_id
                JOIN task_run AS tr
                  ON tr.project = t.project
                 AND tr.task_id = t.id
                JOIN task_run_log AS trl
                  ON trl.project = tr.project
                 AND trl.task_run_id = tr.id
                WHERE jsonb_typeof(trl.payload #> '{priorBackupEnd,priorBackupDetail,items}') = 'array'
                  AND EXISTS (
                      SELECT 1
                      FROM jsonb_array_elements(trl.payload #> '{priorBackupEnd,priorBackupDetail,items}') AS b(item)
                      WHERE pg_temp._bb_matched_instance(b.item #>> '{sourceTable,database}', v_map) IS NOT NULL
                         OR pg_temp._bb_matched_instance(b.item #>> '{targetTable,database}', v_map) IS NOT NULL
                  )

                UNION ALL

                SELECT 'access_grant.payload.targets', format('(%s, %s)', ag.project, ag.id)
                FROM access_grant AS ag
                WHERE ag.project IN (SELECT DISTINCT project_id FROM _instance_move_resolved)
                  AND jsonb_typeof(ag.payload -> 'targets') = 'array'
                  AND EXISTS (
                      SELECT 1
                      FROM jsonb_array_elements_text(ag.payload -> 'targets') AS t(elem)
                      WHERE pg_temp._bb_matched_instance(t.elem, v_map) IS NOT NULL
                  )

                UNION ALL

                SELECT 'saved_query.payload.database', format('(%s, %s)', sq.project, sq.resource_id)
                FROM saved_query AS sq
                JOIN project AS p ON p.resource_id = sq.project
                WHERE p.workspace = v_workspace
                  AND (sq.payload ->> 'database') LIKE 'instances/%'
                  AND pg_temp._bb_matched_instance(sq.payload ->> 'database', v_map) IS NOT NULL

                UNION ALL

                SELECT 'query_history.database', format('(%s, %s)', qh.project, qh.resource_id)
                FROM project AS p
                JOIN query_history AS qh ON qh.project = p.resource_id
                WHERE p.workspace = v_workspace
                  AND (p.resource_id IN ('default', 'default-' || v_workspace) OR p.resource_id IN (SELECT project_id FROM _instance_move_resolved))
                  AND qh.database LIKE 'instances/%'
                  AND pg_temp._bb_matched_instance(qh.database, v_map) IS NOT NULL

                UNION ALL

                SELECT 'policy.payload (IAM, not rewritten)', format('(%s, %s)', pol.resource_type, pol.resource)
                FROM policy AS pol
                WHERE pol.type = 'IAM'
                  AND pol.workspace = v_workspace
                  AND (
                      pol.resource_type = 'WORKSPACE'
                      OR (pol.resource_type = 'PROJECT' AND substr(pol.resource, 10) IN (SELECT DISTINCT project_id FROM _instance_move_resolved))
                  )
                  AND jsonb_typeof(pol.payload -> 'bindings') = 'array'
                  AND pol.payload IS DISTINCT FROM (
                      CASE
                          WHEN pol.workspace = v_workspace AND pol.type = 'IAM' AND pol.resource_type = 'WORKSPACE'
                          THEN pg_temp._bb_rewrite_iam_policy_payload('', pol.payload)
                          WHEN pol.workspace = v_workspace AND pol.type = 'IAM' AND pol.resource_type = 'PROJECT'
                           AND substr(pol.resource, 10) IN (SELECT DISTINCT project_id FROM _instance_move_resolved)
                          THEN pg_temp._bb_rewrite_iam_policy_payload(substr(pol.resource, 10), pol.payload)
                          ELSE pol.payload
                      END
                  )
            ),
            ranked AS (
                SELECT
                    tbl,
                    row_key,
                    count(*) OVER (PARTITION BY tbl) AS cnt,
                    row_number() OVER (PARTITION BY tbl ORDER BY row_key) AS rn
                FROM hits
            )
            SELECT
                tbl,
                max(cnt) AS cnt,
                string_agg(row_key, ', ' ORDER BY row_key) FILTER (WHERE rn <= 5) AS sample_keys
            FROM ranked
            GROUP BY tbl
            ORDER BY tbl
        LOOP
            RAISE EXCEPTION 'post-check failed: % row(s) in % still reference an unprefixed workspace instance name (sample keys: %)',
                v_rec.cnt, v_rec.tbl, v_rec.sample_keys;
        END LOOP;

        v_table_rows := v_table_rows || jsonb_build_array(
            jsonb_build_object('step', 14, 'mode', v_mode, 'target', 'post_check_remaining_references', 'rows_changed', 0)
        );

    INSERT INTO _instance_move_instance_summary (
        ord,
        mode,
        instance_id,
        old_name,
        new_name,
        target_project,
        databases_in_project,
        databases_from_default
    )
    SELECT
        (elem ->> 'ord')::integer,
        elem ->> 'mode',
        elem ->> 'instance_id',
        elem ->> 'old_name',
        elem ->> 'new_name',
        elem ->> 'target_project',
        (elem ->> 'databases_in_project')::bigint,
        (elem ->> 'databases_from_default')::bigint
    FROM jsonb_array_elements(v_instance_rows) AS elem;

    INSERT INTO _instance_move_table_summary (
        step,
        mode,
        target,
        rows_changed
    )
    SELECT
        (elem ->> 'step')::integer,
        elem ->> 'mode',
        elem ->> 'target',
        (elem ->> 'rows_changed')::bigint
    FROM jsonb_array_elements(v_table_rows) AS elem;
END;
$body$;

DROP FUNCTION IF EXISTS pg_temp._bb_rewrite_iam_policy_payload(text, jsonb);
DROP FUNCTION IF EXISTS pg_temp._bb_rewrite_access_grant_payload(jsonb, jsonb);
DROP FUNCTION IF EXISTS pg_temp._bb_rewrite_task_run_log_payload(jsonb, jsonb);
DROP FUNCTION IF EXISTS pg_temp._bb_rewrite_prior_backup_item(jsonb, jsonb);
DROP FUNCTION IF EXISTS pg_temp._bb_rewrite_issue_comment_payload(jsonb, jsonb);
DROP FUNCTION IF EXISTS pg_temp._bb_rewrite_plan_check_result(jsonb, jsonb);
DROP FUNCTION IF EXISTS pg_temp._bb_cel_scopes_resource(text);
DROP FUNCTION IF EXISTS pg_temp._bb_cel_unmatched_instances(text, text);
DROP FUNCTION IF EXISTS pg_temp._bb_cel_stale_instances(text, text);
DROP FUNCTION IF EXISTS pg_temp._bb_cel_named_instances(text);
DROP FUNCTION IF EXISTS pg_temp._bb_rewrite_cel_expr(text, text);
DROP FUNCTION IF EXISTS pg_temp._bb_cel_plan(text, text);
DROP FUNCTION IF EXISTS pg_temp._bb_rewrite_plan_spec(jsonb, jsonb);
DROP FUNCTION IF EXISTS pg_temp._bb_spec_may_reach_moved_instance(jsonb, text, jsonb);
DROP FUNCTION IF EXISTS pg_temp._bb_spec_matched_instances(jsonb, jsonb);
DROP FUNCTION IF EXISTS pg_temp._bb_rewrite_database_name(text, jsonb);
DROP FUNCTION IF EXISTS pg_temp._bb_rewrite_instance_name(text, jsonb);
DROP FUNCTION IF EXISTS pg_temp._bb_matched_instance(text, jsonb);
