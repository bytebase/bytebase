package store

import (
	"context"
	"database/sql"
	"slices"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store/qb"
)

// MCPMode returns the mode a stored MCP setting serves. Under a project limit
// the stored capability is PROJECT_LIMITED and the mode sits inside the limit.
// A shape this build does not serve — a limit without PROJECT_LIMITED,
// PROJECT_LIMITED without a limit, a limit without a mode, or CUSTOMIZED without
// a row this build knows — returns CAPABILITY_UNSPECIFIED, which every reader
// refuses.
func MCPMode(setting *storepb.MCPSetting) storepb.MCPSetting_Capability {
	limit := setting.GetProjectLimit()
	mode := setting.GetCapability()
	if mode == storepb.MCPSetting_PROJECT_LIMITED {
		// Without a limit this is CAPABILITY_UNSPECIFIED.
		mode = limit.GetCapability()
		switch mode {
		case storepb.MCPSetting_DISABLED, storepb.MCPSetting_READ_ONLY, storepb.MCPSetting_READ_WRITE, storepb.MCPSetting_CUSTOMIZED:
		default:
			return storepb.MCPSetting_CAPABILITY_UNSPECIFIED
		}
	} else if limit != nil {
		return storepb.MCPSetting_CAPABILITY_UNSPECIFIED
	}
	if mode == storepb.MCPSetting_CUSTOMIZED && len(MCPCustomizedRows(setting)) == 0 {
		return storepb.MCPSetting_CAPABILITY_UNSPECIFIED
	}
	return mode
}

// MCPCustomizedRows returns the rows an admin picked for CUSTOMIZED, which stay
// stored under another mode. It leaves out values this build does not know.
func MCPCustomizedRows(setting *storepb.MCPSetting) []storepb.MCPSetting_Customized_Row {
	var rows []storepb.MCPSetting_Customized_Row
	for _, row := range setting.GetCustomized().GetAllowedRows() {
		if _, known := storepb.MCPSetting_Customized_Row_name[int32(row)]; known && row != storepb.MCPSetting_Customized_ROW_UNSPECIFIED {
			rows = append(rows, row)
		}
	}
	return rows
}

// MCPAllowedProjects returns the project resource IDs MCP may reach, and
// whether MCP is limited to them. A limited setting with no project reaches
// none. Meaningful only when MCPMode serves.
func MCPAllowedProjects(setting *storepb.MCPSetting) ([]string, bool) {
	if setting.GetCapability() != storepb.MCPSetting_PROJECT_LIMITED {
		return nil, false
	}
	return setting.GetProjectLimit().GetProjects(), true
}

// NewMCPSetting builds the stored shape for a mode and, when limited, its
// allowed projects. The caller sets the rows of CUSTOMIZED.
func NewMCPSetting(mode storepb.MCPSetting_Capability, projects []string, limited bool) *storepb.MCPSetting {
	if !limited {
		return &storepb.MCPSetting{Capability: mode}
	}
	return &storepb.MCPSetting{
		Capability: storepb.MCPSetting_PROJECT_LIMITED,
		ProjectLimit: &storepb.MCPSetting_ProjectLimit{
			Capability: mode,
			Projects:   projects,
		},
	}
}

// SaveMCPSetting writes the MCP setting under the row lock. apply receives the
// setting in force — Read-write with every project when no row was stored, as
// existed says — and which of checkProjects are active projects of the workspace, read in the
// same transaction so a project purged concurrently is seen as gone.
func (s *Store) SaveMCPSetting(ctx context.Context, workspace string, checkProjects []string, apply func(current *storepb.MCPSetting, existed bool, active map[string]bool) (*storepb.MCPSetting, error)) (*SettingMessage, error) {
	return s.writeSettingAtomic(ctx, workspace, storepb.SettingName_MCP, true, func(tx *sql.Tx, current proto.Message, existed bool) (proto.Message, error) {
		setting, ok := current.(*storepb.MCPSetting)
		if !ok {
			return nil, errors.Errorf("invalid setting value type for %s", storepb.SettingName_MCP)
		}
		if !existed {
			setting = &storepb.MCPSetting{Capability: storepb.MCPSetting_READ_WRITE}
		}
		active, err := activeProjects(ctx, tx, workspace, checkProjects)
		if err != nil {
			return nil, err
		}
		return apply(setting, existed, active)
	}, nil)
}

// ActiveProjectIDs returns which of projects are active projects of the workspace.
func (s *Store) ActiveProjectIDs(ctx context.Context, workspace string, projects []string) (map[string]bool, error) {
	return activeProjects(ctx, s.GetDB(), workspace, projects)
}

func activeProjects(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, workspace string, projects []string) (map[string]bool, error) {
	active := map[string]bool{}
	if len(projects) == 0 {
		return active, nil
	}
	query, args, err := qb.Q().Space(
		"SELECT resource_id FROM project WHERE workspace = ? AND resource_id = ANY(?) AND deleted = FALSE",
		workspace, projects).ToSQL()
	if err != nil {
		return nil, errors.Wrap(err, "failed to build sql")
	}
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read projects")
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, errors.Wrap(err, "failed to scan project")
		}
		active[id] = true
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to read projects")
	}
	return active, nil
}

// pruneMCPAllowedProjectsTx removes purged projects from the workspace's MCP
// project limit, so a later project that reuses a purged ID starts excluded.
// It locks the setting row last, after the purge's own rows.
func pruneMCPAllowedProjectsTx(ctx context.Context, tx *sql.Tx, workspace string, purged []string) error {
	query, args, err := qb.Q().Space(
		"SELECT value FROM setting WHERE workspace = ? AND name = ? FOR UPDATE",
		workspace, storepb.SettingName_MCP.String()).ToSQL()
	if err != nil {
		return errors.Wrap(err, "failed to build sql")
	}
	var valueString string
	if err := tx.QueryRowContext(ctx, query, args...).Scan(&valueString); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return errors.Wrap(err, "failed to lock the MCP setting")
	}
	setting := &storepb.MCPSetting{}
	if err := common.ProtojsonUnmarshaler.Unmarshal([]byte(valueString), setting); err != nil {
		return errors.Wrap(err, "failed to unmarshal the MCP setting")
	}
	limit := setting.GetProjectLimit()
	if limit == nil {
		return nil
	}
	kept := slices.DeleteFunc(slices.Clone(limit.GetProjects()), func(id string) bool {
		return slices.Contains(purged, id)
	})
	if len(kept) == len(limit.GetProjects()) {
		return nil
	}
	limit.Projects = kept
	value, err := protojson.Marshal(setting)
	if err != nil {
		return errors.Wrap(err, "failed to marshal the MCP setting")
	}
	query, args, err = qb.Q().Space(
		"UPDATE setting SET value = ? WHERE workspace = ? AND name = ?",
		string(value), workspace, storepb.SettingName_MCP.String()).ToSQL()
	if err != nil {
		return errors.Wrap(err, "failed to build sql")
	}
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return errors.Wrap(err, "failed to update the MCP setting")
	}
	return nil
}

// InstancesHoldingDatabaseOutside returns the instances, among instances, on
// which Bytebase has recorded a database of a project not in projects. Deleted
// databases count: the database may still exist on the server.
func (s *Store) InstancesHoldingDatabaseOutside(ctx context.Context, workspace string, instances, projects []string) (map[string]bool, error) {
	shared := map[string]bool{}
	if len(instances) == 0 {
		return shared, nil
	}
	if projects == nil {
		// A nil slice is sent as NULL, and ANY(NULL) matches nothing.
		projects = []string{}
	}
	query, args, err := qb.Q().Space(`
		SELECT instance.resource_id FROM instance
		WHERE instance.resource_id = ANY(?) AND instance.workspace = ?
			AND EXISTS (SELECT 1 FROM db WHERE db.instance = instance.resource_id AND NOT (db.project = ANY(?)))`,
		instances, workspace, projects).ToSQL()
	if err != nil {
		return nil, errors.Wrap(err, "failed to build sql")
	}
	rows, err := s.GetDB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read the instances' databases")
	}
	defer rows.Close()
	for rows.Next() {
		var instance string
		if err := rows.Scan(&instance); err != nil {
			return nil, errors.Wrap(err, "failed to scan instance")
		}
		shared[instance] = true
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to read the instances' databases")
	}
	return shared, nil
}

// ProjectsWithHistoryOnInstance returns the projects whose tasks or query
// history DeleteInstance deletes. A database that moved leaves both behind in
// the project it left.
func (s *Store) ProjectsWithHistoryOnInstance(ctx context.Context, workspace, instance string) ([]string, error) {
	return s.listMCPReachedNames(ctx, qb.Q().Space(`
		SELECT reached.project FROM (
			SELECT project FROM task WHERE instance = ?
			UNION
			SELECT project FROM query_history
			WHERE database LIKE 'instances/' || ? || '/databases/%'
				OR database LIKE 'projects/%/instances/' || ? || '/databases/%'
		) reached
		JOIN project ON project.resource_id = reached.project AND project.workspace = ?`,
		instance, instance, instance, workspace))
}

// ProjectsChangedByPurge returns the projects DeleteProjects changes besides
// projects: the default project when databases or saved queries move to it, and
// the owners of saved queries made by an account of projects.
func (s *Store) ProjectsChangedByPurge(ctx context.Context, workspace string, projects []string) ([]string, error) {
	defaultProject, err := s.GetDefaultProjectID(ctx, workspace)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get default project ID")
	}
	return s.listMCPReachedNames(ctx, qb.Q().Space(`
		SELECT ?::text WHERE
			EXISTS (SELECT 1 FROM saved_query WHERE project = ANY(?))
			OR EXISTS (
				SELECT 1 FROM db JOIN instance ON instance.resource_id = db.instance
				WHERE db.project = ANY(?) AND instance.project IS NULL)
		UNION
		SELECT saved_query.project FROM saved_query
		WHERE NOT (saved_query.project = ANY(?)) AND (
			creator IN (SELECT email FROM service_account WHERE project = ANY(?) AND workspace = ?)
			OR creator IN (SELECT email FROM workload_identity WHERE project = ANY(?) AND workspace = ?))`,
		defaultProject, projects, projects, projects, projects, workspace, projects, workspace))
}

// ProjectsAndInstancesInEnvironments returns the projects of the databases, and
// the names of the instances, that are themselves set to one of environments.
func (s *Store) ProjectsAndInstancesInEnvironments(ctx context.Context, workspace string, environments []string) (projects, instances []string, err error) {
	projects, err = s.listMCPReachedNames(ctx, qb.Q().Space(`
		SELECT DISTINCT db.project FROM db JOIN instance ON instance.resource_id = db.instance
		WHERE instance.workspace = ? AND db.environment = ANY(?)`, workspace, environments))
	if err != nil {
		return nil, nil, err
	}
	instances, err = s.listMCPReachedNames(ctx, qb.Q().Space(`
		SELECT COALESCE('projects/' || project || '/', '') || 'instances/' || resource_id FROM instance
		WHERE workspace = ? AND environment = ANY(?)`, workspace, environments))
	if err != nil {
		return nil, nil, err
	}
	return projects, instances, nil
}

func (s *Store) listMCPReachedNames(ctx context.Context, q *qb.Query) ([]string, error) {
	query, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrap(err, "failed to build sql")
	}
	rows, err := s.GetDB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read what an MCP request reaches")
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, errors.Wrap(err, "failed to scan what an MCP request reaches")
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to read what an MCP request reaches")
	}
	return names, nil
}
