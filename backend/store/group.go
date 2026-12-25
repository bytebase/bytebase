package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	celast "github.com/google/cel-go/common/ast"
	celoperators "github.com/google/cel-go/common/operators"
	celoverloads "github.com/google/cel-go/common/overloads"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store/qb"
)

// FindGroupMessage is the message for finding groups.
type FindGroupMessage struct {
	Workspace string
	ID        *string
	Email     *string
	ProjectID *string
	// Member keeps only the groups this member, as "users/{email}", belongs to.
	Member  *string
	FilterQ *qb.Query

	Limit  *int
	Offset *int
}

// UpdateGroupMessage is the message to update a group.
type UpdateGroupMessage struct {
	// identifier
	ID        string
	Workspace string

	// payload
	Email       *string
	Title       *string
	Description *string
	Payload     *storepb.GroupPayload

	// ValidateReplaced, when set, sees the stored group, locked until this write
	// commits. Its error aborts the write.
	ValidateReplaced func(previous *GroupMessage) error
	// KeepAdmin refuses, with ErrNoAdminLeft, a write that takes the workspace's
	// last admin away.
	KeepAdmin bool
}

// GroupMessage is the message for a group.
type GroupMessage struct {
	ID          string
	Workspace   string
	Email       string
	Title       string
	Description string
	Payload     *storepb.GroupPayload
}

// GetGroupByName resolves a group by its resource name "groups/{identifier}".
// The identifier can be an email (contains "@") or an ID.
// Includes a fallback for legacy SCIM sync where the email was stored as the ID.
func (s *Store) GetGroupByName(ctx context.Context, workspace, name string) (*GroupMessage, error) {
	identifier := strings.TrimPrefix(name, "groups/")
	find := &FindGroupMessage{Workspace: workspace}
	if strings.Contains(identifier, "@") {
		find.Email = &identifier
	} else {
		find.ID = &identifier
	}
	group, err := s.GetGroup(ctx, find)
	if err != nil {
		return nil, err
	}
	if group == nil && find.ID == nil {
		// Fallback: legacy SCIM sync may store email as ID.
		return s.GetGroup(ctx, &FindGroupMessage{Workspace: workspace, ID: &identifier})
	}
	return group, nil
}

// BatchGetGroupsByName is GetGroupByName for many names, keyed by name, in one
// query. A name that matches no group is absent from the result.
func (s *Store) BatchGetGroupsByName(ctx context.Context, workspace string, names []string) (map[string]*GroupMessage, error) {
	groupByName := make(map[string]*GroupMessage, len(names))
	if len(names) == 0 {
		return groupByName, nil
	}
	identifiers := make([]string, 0, len(names))
	for _, name := range names {
		identifiers = append(identifiers, strings.TrimPrefix(name, "groups/"))
	}
	groups, err := s.ListGroups(ctx, &FindGroupMessage{
		Workspace: workspace,
		FilterQ:   qb.Q().Space("(user_group.email = ANY(?) OR user_group.id = ANY(?))", identifiers, identifiers),
	})
	if err != nil {
		return nil, err
	}
	byEmail, byID := make(map[string]*GroupMessage, len(groups)), make(map[string]*GroupMessage, len(groups))
	for _, group := range groups {
		byEmail[group.Email], byID[group.ID] = group, group
	}
	for i, name := range names {
		group := byID[identifiers[i]]
		if strings.Contains(identifiers[i], "@") && byEmail[identifiers[i]] != nil {
			group = byEmail[identifiers[i]]
		}
		if group != nil {
			groupByName[name] = group
		}
	}
	return groupByName, nil
}

// GetGroup gets a group.
func (s *Store) GetGroup(ctx context.Context, find *FindGroupMessage) (*GroupMessage, error) {
	groups, err := s.ListGroups(ctx, find)
	if err != nil {
		return nil, err
	}

	if len(groups) == 0 {
		return nil, nil
	} else if len(groups) > 1 {
		return nil, &common.Error{Code: common.Conflict, Err: errors.Errorf("found %d groups with filter %+v, expect 1", len(groups), find)}
	}
	return groups[0], nil
}

// ListGroups list all groups.
func (s *Store) ListGroups(ctx context.Context, find *FindGroupMessage) ([]*GroupMessage, error) {
	with := qb.Q()
	from := qb.Q().Space("user_group")
	where := qb.Q().Space("user_group.workspace = ?", find.Workspace)

	// Build CTE for project filtering if needed
	if v := find.ProjectID; v != nil {
		with.Space(`WITH all_members AS (
			SELECT
				jsonb_array_elements_text(jsonb_array_elements(policy.payload->'bindings')->'members') AS member,
				jsonb_array_elements(policy.payload->'bindings')->>'role' AS role
			FROM policy
			WHERE ((resource_type = ? AND resource = ?) OR resource_type = ?) AND type = ? AND policy.workspace = ?
		),
		project_members AS (
			SELECT ARRAY_AGG(member) AS members FROM all_members WHERE role NOT LIKE 'roles/workspace%'
		)`, storepb.Policy_PROJECT.String(), "projects/"+*v, storepb.Policy_WORKSPACE.String(), storepb.Policy_IAM.String(), find.Workspace)
		from.Space("INNER JOIN project_members ON ?", projectMembersGroupJoinCondition())
	}

	if filterQ := find.FilterQ; filterQ != nil {
		where.And("?", filterQ)
	}
	if v := find.ID; v != nil {
		where.And("id = ?", *v)
	}
	if v := find.Email; v != nil {
		where.And("email = ?", *v)
	}
	if v := find.Member; v != nil {
		where.And("?", groupHasMember(*v))
	}

	q := qb.Q()
	if with.Len() > 0 {
		q.Space("?", with)
	}
	q.Space(`
		SELECT
			user_group.id,
			user_group.workspace,
			user_group.email,
			user_group.name,
			user_group.description,
			user_group.payload
		FROM ?
		WHERE ?
	`, from, where)

	// email is nullable — CreateGroup writes NULL for an empty one — and its
	// unique index is partial, so it does not identify a group. id is the
	// primary key, and stays unique in the result because the project filter
	// joins a single-row ARRAY_AGG CTE rather than the member rows themselves.
	q.Space("ORDER BY user_group.email ASC, user_group.id ASC")

	if v := find.Limit; v != nil {
		q.Space("LIMIT ?", *v)
	}
	if v := find.Offset; v != nil {
		q.Space("OFFSET ?", *v)
	}

	query, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}

	rows, err := s.GetDB().QueryContext(ctx, query, args...) // NOSONAR: query is parameterized via qb.Query
	if err != nil {
		return nil, err
	}
	return scanGroups(rows)
}

func scanGroups(rows *sql.Rows) ([]*GroupMessage, error) {
	defer rows.Close()

	var groups []*GroupMessage
	for rows.Next() {
		var group GroupMessage
		var email sql.NullString
		var payload []byte
		if err := rows.Scan(
			&group.ID,
			&group.Workspace,
			&email,
			&group.Title,
			&group.Description,
			&payload,
		); err != nil {
			return nil, err
		}
		if email.Valid {
			group.Email = email.String
		}
		groupPayload := storepb.GroupPayload{}
		if err := common.ProtojsonUnmarshaler.Unmarshal(payload, &groupPayload); err != nil {
			return nil, err
		}
		group.Payload = &groupPayload
		groups = append(groups, &group)
	}
	return groups, rows.Err()
}

func projectMembersGroupJoinCondition() *qb.Query {
	return qb.Q().Space(
		`((CONCAT('groups/', user_group.email) = ANY(project_members.members) OR CONCAT('groups/', user_group.id) = ANY(project_members.members)) OR ? = ANY(project_members.members))`,
		common.AllUsers,
	)
}

// CreateGroup creates a group.
func (s *Store) CreateGroup(ctx context.Context, create *GroupMessage) (*GroupMessage, error) {
	if create.Payload == nil {
		create.Payload = &storepb.GroupPayload{}
	}

	payloadBytes, err := protojson.Marshal(create.Payload)
	if err != nil {
		return nil, err
	}

	var email *string
	if create.Email != "" {
		email = &create.Email
	}

	q := qb.Q().Space(`
		INSERT INTO user_group (
			id,
			workspace,
			email,
			name,
			description,
			payload
		) VALUES (COALESCE(NULLIF(?, ''), gen_random_uuid()::text), ?, ?, ?, ?, ?)
		RETURNING id
	`, create.ID, create.Workspace, email, create.Title, create.Description, payloadBytes)

	query, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}

	err = s.writeGroupMembership(ctx, create.Workspace, func(tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, query, args...).Scan(&create.ID) // NOSONAR: query is parameterized via qb.Query
	})
	if err != nil {
		return nil, err
	}

	return create, nil
}

func (s *Store) writeGroupMembership(ctx context.Context, workspace string, write func(*sql.Tx) error) error {
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	seats, err := s.lockWorkspaceSeats(ctx, tx, workspace)
	if err != nil {
		return err
	}
	if err := write(tx); err != nil {
		return err
	}
	if err := s.checkSeatGrowth(ctx, tx, seats); err != nil {
		return err
	}
	return commitUnlessChecking(ctx, tx)
}

// PatchGroupMemberships computes a claim's changes from locked group payloads.
// A move between groups must be measured as one seat change.
func (s *Store) PatchGroupMemberships(ctx context.Context, workspace string, patches func([]*GroupMessage) []*UpdateGroupMessage) error {
	return s.writeGroupMembership(ctx, workspace, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `
			SELECT id, workspace, email, name, description, payload
			FROM user_group
			WHERE workspace = $1
			ORDER BY id
			FOR UPDATE
		`, workspace)
		if err != nil {
			return err
		}
		groups, err := scanGroups(rows)
		if err != nil {
			return err
		}
		var ids, payloads []string
		for _, patch := range patches(groups) {
			payload, err := protojson.Marshal(patch.Payload)
			if err != nil {
				return err
			}
			ids, payloads = append(ids, patch.ID), append(payloads, string(payload))
		}
		if len(ids) == 0 {
			return nil
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE user_group
			SET payload = patch.payload::JSONB
			FROM unnest($1::TEXT[], $2::TEXT[]) AS patch(id, payload)
			WHERE user_group.workspace = $3 AND user_group.id = patch.id
		`, ids, payloads, workspace)
		return err
	})
}

// UpdateGroup updates a group.
// groupPrincipalToken is how a group is named inside a saved-query binding:
// its email, or its ID when it has none — matching what GetUserGroups
// emits for the caller's principal set.
func groupPrincipalToken(id, email string) string {
	if email != "" {
		return email
	}
	return id
}

func (s *Store) UpdateGroup(ctx context.Context, patch *UpdateGroupMessage) (*GroupMessage, error) {
	set := qb.Q()
	if v := patch.Email; v != nil {
		set.Comma("email = ?", *v)
	}
	if v := patch.Title; v != nil {
		set.Comma("name = ?", *v)
	}
	if v := patch.Description; v != nil {
		set.Comma("description = ?", *v)
	}
	if v := patch.Payload; v != nil {
		payload, err := protojson.Marshal(v)
		if err != nil {
			return nil, err
		}
		set.Comma("payload = ?", payload)
	}

	q := qb.Q().Space(`
		UPDATE user_group
		SET ?
		WHERE id = ? AND workspace = ?
		RETURNING
			id,
			email,
			name,
			description,
			payload
	`, set, patch.ID, patch.Workspace)

	query, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}

	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin transaction")
	}
	defer tx.Rollback()
	seats, err := s.lockWorkspaceSeats(ctx, tx, patch.Workspace)
	if err != nil {
		return nil, err
	}

	// Saved-query grants name a group by email, so a rename has to rewrite them
	// in the same transaction or every saved query shared with this group
	// becomes unreachable to its members. Read the old token under the row lock
	// the UPDATE below takes anyway.
	rows, err := tx.QueryContext(ctx,
		`SELECT id, workspace, email, name, description, payload FROM user_group WHERE id = $1 AND workspace = $2 FOR UPDATE`,
		patch.ID, patch.Workspace)
	if err != nil {
		return nil, err
	}
	previous, err := scanGroups(rows)
	if err != nil {
		return nil, err
	}
	if len(previous) == 0 {
		return nil, sql.ErrNoRows
	}
	if patch.ValidateReplaced != nil {
		if err := patch.ValidateReplaced(previous[0]); err != nil {
			return nil, err
		}
	}
	checkAdmin, err := s.guardAdmin(ctx, tx, patch.Workspace, patch.KeepAdmin)
	if err != nil {
		return nil, err
	}

	var group GroupMessage
	var payload []byte
	var email sql.NullString

	if err := tx.QueryRowContext(ctx, query, args...).Scan( // NOSONAR: query is parameterized via qb.Query
		&group.ID,
		&email,
		&group.Title,
		&group.Description,
		&payload,
	); err != nil {
		return nil, err
	}

	oldToken := groupPrincipalToken(patch.ID, previous[0].Email)
	newToken := groupPrincipalToken(patch.ID, email.String)
	if oldToken != newToken {
		// Both needles are whole JSON strings built here rather than assembled
		// in SQL, so they reach the query as plain bound values: no LIKE, and
		// therefore no chance of an email's own % or _ acting as a wildcard.
		// The quotes keep the match exact -- "group:eng@x" cannot match inside
		// "group:xeng@x". Scoped to this workspace's projects, since group
		// tokens are workspace-local and an identical email elsewhere belongs
		// to a different group.
		oldMember := fmt.Sprintf("%q", common.FormatGroupEmail(oldToken))
		newMember := fmt.Sprintf("%q", common.FormatGroupEmail(newToken))
		if _, err := tx.ExecContext(ctx, `
			UPDATE saved_query
			SET bindings = replace(bindings::text, $1, $2)::jsonb
			WHERE project IN (SELECT resource_id FROM project WHERE workspace = $3)
				AND strpos(bindings::text, $1) > 0
		`, oldMember, newMember, patch.Workspace); err != nil {
			return nil, errors.Wrapf(err, "failed to rewrite saved query grants for group %s", patch.ID)
		}
	}

	if err := checkAdmin(); err != nil {
		return nil, err
	}
	if err := s.checkSeatGrowth(ctx, tx, seats); err != nil {
		return nil, err
	}
	if err := commitUnlessChecking(ctx, tx); err != nil {
		return nil, errors.Wrap(err, "failed to commit transaction")
	}

	groupPayload := storepb.GroupPayload{}
	if err := common.ProtojsonUnmarshaler.Unmarshal(payload, &groupPayload); err != nil {
		return nil, err
	}
	group.Payload = &groupPayload
	if email.Valid {
		group.Email = email.String
	}

	group.Workspace = patch.Workspace
	return &group, nil
}

// DeleteGroup deletes a group.
func (s *Store) DeleteGroup(ctx context.Context, workspace string, id string) error {
	return s.removeGroup(ctx, workspace, id, false)
}

// DeleteGroupKeepingAdmin is DeleteGroup, but returns ErrNoAdminLeft when the
// workspace would lose its last admin.
func (s *Store) DeleteGroupKeepingAdmin(ctx context.Context, workspace string, id string) error {
	return s.removeGroup(ctx, workspace, id, true)
}

func (s *Store) removeGroup(ctx context.Context, workspace string, id string, keepAdmin bool) error {
	q := qb.Q().Space("DELETE FROM user_group WHERE id = ? AND workspace = ? RETURNING id", id, workspace)
	query, args, err := q.ToSQL()
	if err != nil {
		return errors.Wrapf(err, "failed to build sql")
	}

	// Scanning the deleted row fails when the group does not exist.
	return s.writeGroupMembership(ctx, workspace, func(tx *sql.Tx) error {
		checkAdmin, err := s.guardAdmin(ctx, tx, workspace, keepAdmin)
		if err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, query, args...).Scan(&id); err != nil {
			return err
		}
		return checkAdmin()
	})
}

// RemoveMemberFromAllGroups removes a user from all groups in a workspace via a single SQL update.
// member format is "users/{email}".
func (s *Store) RemoveMemberFromAllGroups(ctx context.Context, workspaceID string, member string) error {
	query := `
		UPDATE user_group
		SET payload = jsonb_set(
			payload,
			'{members}',
			COALESCE(
				(SELECT jsonb_agg(m) FROM jsonb_array_elements(payload->'members') m WHERE m->>'member' != $1),
				'[]'::jsonb
			)
		)
		WHERE workspace = $2
		AND EXISTS (SELECT 1 FROM jsonb_array_elements(payload->'members') m WHERE m->>'member' = $1)`
	if err := s.writeGroupMembership(ctx, workspaceID, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, query, member, workspaceID)
		return err
	}); err != nil {
		return errors.Wrapf(err, "failed to remove member %q from groups in workspace %q", member, workspaceID)
	}
	return nil
}

// GetUserGroups returns the names of the groups a user belongs to.
// userName format is "users/{email}".
func (s *Store) GetUserGroups(ctx context.Context, workspaceID string, userName string) ([]string, error) {
	userGroups, err := s.BatchGetUserGroups(ctx, workspaceID, []string{userName})
	if err != nil {
		return nil, err
	}
	return userGroups[userName], nil
}

// BatchGetUserGroups is GetUserGroups for many users, keyed by user name. It sends
// one query, however many users there are.
func (s *Store) BatchGetUserGroups(ctx context.Context, workspaceID string, userNames []string) (map[string][]string, error) {
	userGroups := make(map[string][]string, len(userNames))
	if len(userNames) == 0 {
		return userGroups, nil
	}
	wanted := make(map[string]bool, len(userNames))
	for _, userName := range userNames {
		wanted[userName] = true
	}
	where := qb.Q().Space("user_group.workspace = ?", workspaceID)
	if len(userNames) == 1 {
		where.And("?", groupHasMember(userNames[0]))
	}
	// Read only the member names: parsing whole payloads costs several times more.
	query, args, err := qb.Q().Space(`
		SELECT
			user_group.id,
			user_group.email,
			jsonb_path_query_array(user_group.payload, '$.members[*].member')
		FROM user_group
		WHERE ?
		ORDER BY user_group.email ASC, user_group.id ASC
	`, where).ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}
	rows, err := s.GetDB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the groups of users")
	}
	defer rows.Close()
	for rows.Next() {
		var group GroupMessage
		var email sql.NullString
		var membersJSON []byte
		if err := rows.Scan(&group.ID, &email, &membersJSON); err != nil {
			return nil, err
		}
		group.Email = email.String
		var members []string
		if err := json.Unmarshal(membersJSON, &members); err != nil {
			return nil, errors.Wrapf(err, "failed to parse the members of group %s", group.ID)
		}
		groupName := formatGroupName(&group)
		// A payload may list the same member more than once.
		seen := make(map[string]bool)
		for _, member := range members {
			if wanted[member] && !seen[member] {
				seen[member] = true
				userGroups[member] = append(userGroups[member], groupName)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return userGroups, nil
}

// groupHasMember matches the groups a member is in. The member is in the form a
// group payload stores, such as "users/{email}". idx_user_group_payload serves it.
func groupHasMember(member string) *qb.Query {
	return qb.Q().Space("user_group.payload @> jsonb_build_object('members', jsonb_build_array(jsonb_build_object('member', ?::TEXT)))", member)
}

// GetMemberGroupNames returns every name by which a policy can name a group the
// member belongs to, resolved as GetGroupByName does. A group with an email also
// answers to its ID. The member is in the form a group payload stores, such as
// "users/{email}". It is a query, so call it once per check, not once per group.
func (s *Store) GetMemberGroupNames(ctx context.Context, workspaceID string, member string) (map[string]bool, error) {
	q := qb.Q().Space(`
		SELECT
			user_group.id,
			COALESCE(user_group.email, ''),
			EXISTS (
				SELECT 1 FROM user_group AS other
				WHERE other.workspace = user_group.workspace AND other.email = user_group.id
			)
		FROM user_group
		WHERE user_group.workspace = ? AND ?
	`, workspaceID, groupHasMember(member))
	query, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}
	rows, err := s.GetDB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to list the groups of %q", member)
	}
	defer rows.Close()

	names := make(map[string]bool)
	for rows.Next() {
		var id, email string
		var idIsEmail bool
		if err := rows.Scan(&id, &email, &idIsEmail); err != nil {
			return nil, err
		}
		if strings.Contains(email, "@") {
			names[common.FormatGroupEmail(email)] = true
		}
		// A legacy SCIM ID can be an email, which names the group that has that
		// email now, if any.
		if !strings.Contains(id, "@") || !idIsEmail {
			names[common.FormatGroupEmail(id)] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return names, nil
}

func GetListGroupFilter(find *FindGroupMessage, filter string) (*qb.Query, error) {
	if filter == "" {
		return nil, nil
	}

	ast, err := common.ParseCELFilter(filter)
	if err != nil {
		return nil, err
	}

	var getFilter func(expr celast.Expr) (*qb.Query, error)

	parseToNamesSQL := func(value any) (*qb.Query, error) {
		rawNames, ok := value.([]any)
		if !ok {
			return nil, errors.Errorf("invalid name filter %v", value)
		}
		if len(rawNames) == 0 {
			return nil, errors.Errorf("empty name filter")
		}
		var identifiers []string
		for _, rawName := range rawNames {
			name, ok := rawName.(string)
			if !ok {
				return nil, errors.Errorf("invalid name filter %v", rawName)
			}
			identifier, ok := strings.CutPrefix(name, common.GroupPrefix)
			if !ok || identifier == "" {
				return nil, errors.Errorf("invalid name filter %q", name)
			}
			identifiers = append(identifiers, identifier)
		}
		// As in GetGroupByName, an email takes precedence over an equal legacy ID,
		// so a name matches at most one group.
		return qb.Q().Space(`(user_group.email = ANY(?) OR (user_group.id = ANY(?) AND NOT EXISTS (
			SELECT 1 FROM user_group AS named WHERE named.workspace = user_group.workspace AND named.email = user_group.id
		)))`, identifiers, identifiers), nil
	}

	parseToSQL := func(variable, value any) (*qb.Query, error) {
		switch variable {
		case "title":
			return qb.Q().Space("name = ?", value.(string)), nil
		case "email":
			return qb.Q().Space("email = ?", value.(string)), nil
		case "project":
			projectID, err := common.GetProjectID(value.(string))
			if err != nil {
				return nil, errors.Errorf("invalid project filter %q", value)
			}
			find.ProjectID = &projectID
			return qb.Q().Space("TRUE"), nil
		default:
			return nil, errors.Errorf("unsupport variable %q", variable)
		}
	}

	getFilter = func(expr celast.Expr) (*qb.Query, error) {
		q := qb.Q()
		switch expr.Kind() {
		case celast.CallKind:
			functionName := expr.AsCall().FunctionName()
			switch functionName {
			case celoperators.LogicalOr:
				for _, arg := range expr.AsCall().Args() {
					qq, err := getFilter(arg)
					if err != nil {
						return nil, err
					}
					q.Or("?", qq)
				}
				return qb.Q().Space("(?)", q), nil
			case celoperators.LogicalAnd:
				for _, arg := range expr.AsCall().Args() {
					qq, err := getFilter(arg)
					if err != nil {
						return nil, err
					}
					q.And("?", qq)
				}
				return qb.Q().Space("(?)", q), nil
			case celoperators.Equals:
				variable, value := getVariableAndValueFromExpr(expr)
				return parseToSQL(variable, value)
			case celoperators.In:
				variable, value := getVariableAndValueFromExpr(expr)
				if variable != "name" {
					return nil, errors.Errorf("unsupport variable %q", variable)
				}
				return parseToNamesSQL(value)
			case celoverloads.Contains:
				variable := expr.AsCall().Target().AsIdent()
				args := expr.AsCall().Args()
				if len(args) != 1 {
					return nil, errors.Errorf(`invalid args for %q`, variable)
				}
				value := args[0].AsLiteral().Value()
				strValue, ok := value.(string)
				if !ok {
					return nil, errors.Errorf("expect string, got %T, hint: filter literals should be string", value)
				}
				if strValue == "" {
					return nil, errors.Errorf(`empty value for %q`, variable)
				}

				switch variable {
				case "title":
					return qb.Q().Space("LOWER(name) LIKE ? ESCAPE '\\'", containsPattern(strings.ToLower(strValue))), nil
				case "email":
					return qb.Q().Space("LOWER(email) LIKE ? ESCAPE '\\'", containsPattern(strings.ToLower(strValue))), nil
				default:
					return nil, errors.Errorf("unsupport variable %q", variable)
				}
			default:
				return nil, errors.Errorf("unexpected function %v", functionName)
			}
		default:
			return nil, errors.Errorf("unexpected expr kind %v", expr.Kind())
		}
	}

	q, err := getFilter(ast.NativeRep().Expr())
	if err != nil {
		return nil, err
	}
	return qb.Q().Space("(?)", q), nil
}
