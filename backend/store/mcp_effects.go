package store

import (
	"context"

	"github.com/pkg/errors"

	"github.com/bytebase/bytebase/backend/store/qb"
)

// CountInstancesInEnvironments counts the instances of a workspace that are in
// one of environments.
func (s *Store) CountInstancesInEnvironments(ctx context.Context, workspace string, environments []string) (int, error) {
	return s.count(ctx, qb.Q().Space(`
		SELECT count(*) FROM instance
		WHERE workspace = ? AND NOT deleted AND environment = ANY(?)`, workspace, environments))
}

// ListDatabasesInEnvironments returns the databases of a workspace that are in
// one of environments, by their instance's when they have none of their own.
func (s *Store) ListDatabasesInEnvironments(ctx context.Context, workspace string, environments []string) ([]*DatabaseMessage, error) {
	return s.ListDatabases(ctx, &FindDatabaseMessage{
		Workspace: workspace,
		FilterQ:   qb.Q().Space("COALESCE(db.environment, instance.environment) = ANY(?)", environments),
	})
}

// CountMCPConnections counts the clients that people have connected to a
// workspace and that can still renew their access.
func (s *Store) CountMCPConnections(ctx context.Context, workspace string) (int, error) {
	return s.count(ctx, qb.Q().Space(`
		SELECT count(DISTINCT (client_id, user_email)) FROM oauth2_refresh_token
		WHERE workspace = ? AND expires_at > now()`, workspace))
}

// CountActiveAccessGrants counts a project's grants that have been given and
// have not expired.
func (s *Store) CountActiveAccessGrants(ctx context.Context, projectID string) (int, error) {
	return s.count(ctx, qb.Q().Space(`
		SELECT count(*) FROM access_grant
		WHERE project = ? AND status = 'ACTIVE' AND expire_time > now()`, projectID))
}

func (s *Store) count(ctx context.Context, q *qb.Query) (int, error) {
	query, args, err := q.ToSQL()
	if err != nil {
		return 0, errors.Wrap(err, "failed to build sql")
	}
	var n int
	if err := s.GetDB().QueryRowContext(ctx, query, args...).Scan(&n); err != nil {
		return 0, errors.Wrap(err, "failed to count what a change affects")
	}
	return n, nil
}

// CountWaitingTaskRuns counts a project's task runs that a scheduler starts
// once the project is active.
func (s *Store) CountWaitingTaskRuns(ctx context.Context, projectID string) (int, error) {
	return s.count(ctx, qb.Q().Space(`
		SELECT count(*) FROM task_run
		JOIN task ON task.project = task_run.project AND task.id = task_run.task_id
		JOIN instance ON instance.resource_id = task.instance
		WHERE task_run.project = ? AND task_run.status IN ('PENDING', 'AVAILABLE') AND NOT instance.deleted`, projectID))
}

// CountOpenPlansTargeting counts a project's plans that have a target among
// their changes, no rollout yet, and no closed issue.
func (s *Store) CountOpenPlansTargeting(ctx context.Context, projectID, target string) (int, error) {
	return s.count(ctx, qb.Q().Space(`
		SELECT count(*) FROM plan
		WHERE plan.project = ? AND NOT plan.deleted
			AND COALESCE(plan.config->>'hasRollout', 'false') = 'false'
			AND EXISTS (
				SELECT 1 FROM jsonb_array_elements(plan.config->'specs') spec
				WHERE spec->'changeDatabaseConfig'->'targets' @> to_jsonb(?::text))
			AND NOT EXISTS (
				SELECT 1 FROM issue
				WHERE issue.project = plan.project AND issue.plan_id = plan.id AND issue.status != 'OPEN')`, projectID, target))
}

// CountChangedByPurge counts what DeleteProjects changes outside projects: the
// databases that move to the default project, and the projects whose saved
// queries go with the accounts that made them.
func (s *Store) CountChangedByPurge(ctx context.Context, workspace string, projects []string) (databases, losing int, err error) {
	databases, err = s.count(ctx, qb.Q().Space(`
		SELECT count(*) FROM db JOIN instance ON instance.resource_id = db.instance
		WHERE db.project = ANY(?) AND instance.project IS NULL AND NOT db.deleted`, projects))
	if err != nil {
		return 0, 0, err
	}
	losing, err = s.count(ctx, qb.Q().Space(`
		SELECT count(DISTINCT project) FROM saved_query
		WHERE NOT (project = ANY(?)) AND (
			creator IN (SELECT email FROM service_account WHERE project = ANY(?) AND workspace = ?)
			OR creator IN (SELECT email FROM workload_identity WHERE project = ANY(?) AND workspace = ?))`,
		projects, projects, workspace, projects, workspace))
	return databases, losing, err
}

// ListCatalogedDatabases returns the databases of a workspace with a column or
// field that has a semantic type or a classification.
func (s *Store) ListCatalogedDatabases(ctx context.Context, workspace string) ([]*DatabaseMessage, error) {
	return s.ListDatabases(ctx, &FindDatabaseMessage{
		Workspace: workspace,
		FilterQ: qb.Q().Space(`EXISTS (
			SELECT 1 FROM db_schema cataloged
			WHERE cataloged.instance = db.instance AND cataloged.db_name = db.name
				AND (cataloged.config::text LIKE '%"semanticType"%' OR cataloged.config::text LIKE '%"classification"%'))`),
	})
}
