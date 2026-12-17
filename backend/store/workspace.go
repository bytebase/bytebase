package store

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"time"

	"github.com/pkg/errors"
	colorpb "google.golang.org/genproto/googleapis/type/color"
	"google.golang.org/genproto/googleapis/type/expr"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/bytebase/bytebase/backend/common"
	"github.com/bytebase/bytebase/backend/common/log"
	"github.com/bytebase/bytebase/backend/component/masker"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store/qb"
)

// WorkspaceMessage is the message for a workspace.
type WorkspaceMessage struct {
	ResourceID string
	Payload    *storepb.WorkspacePayload
	// AdditionalSettings are extra settings to inject during workspace creation.
	// These are applied after the default settings.
	AdditionalSettings []AdditionalSetting
}

func (w *WorkspaceMessage) decodePayload(data []byte) error {
	w.Payload = &storepb.WorkspacePayload{}
	return common.ProtojsonUnmarshaler.Unmarshal(data, w.Payload)
}

// AdditionalSetting is an extra setting to inject during workspace creation.
type AdditionalSetting struct {
	Name    storepb.SettingName
	Payload proto.Message
}

// getWorkspace returns the workspace. Returns (nil, nil) if no workspace exists.
func (s *Store) getWorkspace(ctx context.Context) (*WorkspaceMessage, error) {
	var workspace WorkspaceMessage
	var payloadBytes []byte
	if err := s.GetDB().QueryRowContext(ctx,
		`SELECT resource_id, payload FROM workspace WHERE deleted = FALSE LIMIT 1`,
	).Scan(&workspace.ResourceID, &payloadBytes); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to get workspace")
	}
	if err := workspace.decodePayload(payloadBytes); err != nil {
		return nil, err
	}
	return &workspace, nil
}

// GetWorkspaceByID gets a workspace by its resource ID.
// Returns (nil, nil) if not found.
func (s *Store) GetWorkspaceByID(ctx context.Context, resourceID string) (*WorkspaceMessage, error) {
	var workspace WorkspaceMessage
	var payloadBytes []byte
	if err := s.GetDB().QueryRowContext(ctx,
		`SELECT resource_id, payload FROM workspace WHERE resource_id = $1 AND deleted = FALSE`,
		resourceID,
	).Scan(&workspace.ResourceID, &payloadBytes); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to get workspace")
	}
	if err := workspace.decodePayload(payloadBytes); err != nil {
		return nil, err
	}
	return &workspace, nil
}

// GetWorkspacePricingVersion decodes the version strictly: discarding an unknown
// enum here would incorrectly re-enable legacy billing on an older replica.
func (s *Store) GetWorkspacePricingVersion(ctx context.Context, workspaceID string) (storepb.WorkspacePayload_PricingVersion, error) {
	return getWorkspacePricingVersion(ctx, s.GetDB(), workspaceID)
}

type rowQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func getWorkspacePricingVersion(ctx context.Context, db rowQuerier, workspaceID string) (storepb.WorkspacePayload_PricingVersion, error) {
	var data []byte
	if err := db.QueryRowContext(ctx, `
		SELECT jsonb_build_object('pricingVersion', payload->'pricingVersion')
		FROM workspace WHERE resource_id = $1 AND deleted = FALSE`, workspaceID).Scan(&data); err != nil {
		return 0, err
	}
	return decodePricingVersion(data)
}

func decodePricingVersion(data []byte) (storepb.WorkspacePayload_PricingVersion, error) {
	var payload storepb.WorkspacePayload
	//nolint:forbidigo // Unknown versions must not decode as legacy billing.
	if err := protojson.Unmarshal(data, &payload); err != nil {
		return 0, err
	}
	switch payload.PricingVersion {
	case storepb.WorkspacePayload_CLOUD, storepb.WorkspacePayload_PRICING_VERSION_UNSPECIFIED:
		return payload.PricingVersion, nil
	default:
		return 0, errors.Errorf("unknown workspace pricing version %d", payload.PricingVersion)
	}
}

// SetLicenseVerifier lets billing and capacity writes check a signed license
// on the same transaction as the workspace and subscription.
func (s *Store) SetLicenseVerifier(isFreeLicense func(workspace, license string) bool) {
	s.isFreeLicense = isFreeLicense
}

func (s *Store) GetSaaSTerms(ctx context.Context, workspace string) (*CapacityTerms, error) {
	return s.readSaaSTerms(ctx, s.GetDB(), workspace)
}

// A pending tier checkout is not a paid subscription. Once the signed license
// expires, the workspace can switch to Cloud without waiting for checkout.
func (s *Store) readSaaSTerms(ctx context.Context, db rowQuerier, workspace string) (*CapacityTerms, error) {
	var marker, billing []byte
	var license sql.NullString
	if err := db.QueryRowContext(ctx, `
		SELECT jsonb_build_object('pricingVersion', w.payload->'pricingVersion'),
		       s.value->>'license',
		       CASE WHEN b.workspace IS NOT NULL THEN
		           jsonb_build_object('plan', b.payload->'plan', 'status', b.payload->'status',
		                              'stripeCheckoutSessionId', b.payload->'stripeCheckoutSessionId')
		       END
		FROM workspace w
		LEFT JOIN setting s ON s.workspace = w.resource_id AND s.name = $2
		LEFT JOIN subscription b ON b.workspace = w.resource_id
		WHERE w.resource_id = $1 AND NOT w.deleted`, workspace, storepb.SettingName_SYSTEM.String()).Scan(&marker, &license, &billing); err != nil {
		return nil, err
	}
	version, err := decodePricingVersion(marker)
	if err != nil {
		return nil, err
	}
	if version == storepb.WorkspacePayload_CLOUD {
		return &CapacityTerms{Cloud: true}, nil
	}

	// A paused or renewing tier keeps its billing model even without a live license.
	if billing != nil {
		var sub storepb.SubscriptionPayload
		//nolint:forbidigo // Unknown billing models must not be treated as Free.
		if err := protojson.Unmarshal(billing, &sub); err != nil {
			return nil, err
		}
		if sub.Plan != storepb.SubscriptionPayload_CLOUD && !inactiveTier(&sub) {
			return &CapacityTerms{License: license.String}, nil
		}
	}
	if license.String != "" && (s.isFreeLicense == nil || !s.isFreeLicense(workspace, license.String)) {
		return &CapacityTerms{License: license.String}, nil
	}
	return &CapacityTerms{Cloud: true}, nil
}

// GetWorkspaceID returns the workspace resource ID.
// Returns ("", nil) if no workspace exists.
func (s *Store) GetWorkspaceID(ctx context.Context) (string, error) {
	ws, err := s.getWorkspace(ctx)
	if err != nil {
		return "", err
	}
	if ws == nil {
		return "", nil
	}
	return ws.ResourceID, nil
}

// CreateWorkspace creates a new workspace and initializes its default settings and IAM policy.
func (s *Store) CreateWorkspace(ctx context.Context, create *WorkspaceMessage, adminEmail string) (*WorkspaceMessage, error) {
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "failed to begin transaction")
	}
	defer tx.Rollback()

	// Create workspace.
	if create.Payload == nil {
		create.Payload = &storepb.WorkspacePayload{}
	}
	payloadBytes, err := protojson.Marshal(create.Payload)
	if err != nil {
		return nil, errors.Wrap(err, "failed to marshal workspace payload")
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO workspace (resource_id, payload) VALUES ($1, $2)`,
		create.ResourceID, payloadBytes,
	); err != nil {
		return nil, errors.Wrap(err, "failed to create workspace")
	}

	// Initialize default settings for the workspace.
	type defaultSetting struct {
		name    storepb.SettingName
		payload proto.Message
	}
	settings := []defaultSetting{
		{storepb.SettingName_SYSTEM, &storepb.SystemSetting{}},
		{storepb.SettingName_APP_IM, &storepb.AppIMSetting{}},
		{storepb.SettingName_DATA_CLASSIFICATION, &storepb.DataClassificationSetting{}},
		{storepb.SettingName_WORKSPACE_APPROVAL, &storepb.WorkspaceApprovalSetting{
			Rules: []*storepb.WorkspaceApprovalSetting_Rule{
				{
					Template: &storepb.ApprovalTemplate{
						Flow:        &storepb.ApprovalFlow{Roles: []string{"roles/projectOwner"}},
						Title:       "Fallback Rule",
						Description: "Requires project owner approval when no other rules match.",
					},
					Condition: &expr.Expr{Expression: "true"},
				},
			},
		}},
		// No directory sync token is minted here on purpose. It is a bearer
		// credential, and generating one for every workspace left a live secret
		// sitting on workspaces that never enable SCIM. Admins mint one on demand
		// via WorkspaceService.RotateDirectorySyncToken.
		{storepb.SettingName_WORKSPACE_PROFILE, &storepb.WorkspaceProfileSetting{
			EnableMetricCollection: true,
			DisallowSignup:         false,
			DisallowPasswordSignin: false,
			PasswordRestriction:    &storepb.WorkspaceProfileSetting_PasswordRestriction{MinLength: 8},
		}},
		{storepb.SettingName_MCP, &storepb.MCPSetting{
			Capability: storepb.MCPSetting_READ_ONLY,
		}},
		{storepb.SettingName_ENVIRONMENT, &storepb.EnvironmentSetting{
			Environments: []*storepb.EnvironmentSetting_Environment{
				{Title: "Test", Id: "test", Color: defaultEnvironmentColor()},
				{Title: "Prod", Id: "prod", Color: defaultEnvironmentColor()},
			},
		}},
	}
	// Append additional settings from the caller (e.g., AI config in SaaS mode).
	for _, as := range create.AdditionalSettings {
		settings = append(settings, defaultSetting{name: as.Name, payload: as.Payload})
	}

	for _, s := range settings {
		value, err := protojson.Marshal(s.payload)
		if err != nil {
			return nil, errors.Wrapf(err, "failed to marshal setting %s", s.name)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO setting (name, workspace, value) VALUES ($1, $2, $3)`,
			s.name.String(), create.ResourceID, string(value),
		); err != nil {
			return nil, errors.Wrapf(err, "failed to create setting %s", s.name)
		}
	}
	for _, p := range []struct {
		typ     storepb.Policy_Type
		payload proto.Message
	}{
		{storepb.Policy_IAM, &storepb.IamPolicy{Bindings: []*storepb.Binding{{
			Role: "roles/workspaceAdmin", Members: []string{fmt.Sprintf("users/%s", adminEmail)},
		}}}},
		{storepb.Policy_REVIEW_RULE, GetDefaultReviewRulePolicy()},
		{storepb.Policy_MASKING_RULE, &storepb.MaskingRulePolicy{Rules: masker.DefaultMaskingRules()}},
	} {
		raw, err := protojson.Marshal(p.payload)
		if err != nil {
			return nil, errors.Wrapf(err, "failed to marshal workspace %s policy", p.typ)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO policy (workspace, resource_type, resource, type, payload, inherit_from_parent, enforce)
			 VALUES ($1, 'WORKSPACE', 'workspaces/' || $1, $2, $3, FALSE, TRUE)`,
			create.ResourceID, p.typ.String(), string(raw),
		); err != nil {
			return nil, errors.Wrapf(err, "failed to create workspace %s policy", p.typ)
		}
	}

	// Create default project — used by schema sync to hold unassigned databases.
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO project (resource_id, workspace, name, setting) VALUES ($1, $2, 'Default', '{}')`,
		common.DefaultProjectID(create.ResourceID), create.ResourceID,
	); err != nil {
		return nil, errors.Wrap(err, "failed to create default project")
	}

	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "failed to commit workspace creation")
	}

	return create, nil
}

func defaultEnvironmentColor() *colorpb.Color {
	return &colorpb.Color{Red: 79.0 / 255.0, Green: 70.0 / 255.0, Blue: 229.0 / 255.0}
}

// UpdateWorkspaceMessage is the message for updating a workspace.
type UpdateWorkspaceMessage struct {
	ResourceID string
	Title      *string
	Logo       *string
}

// UpdateWorkspace updates workspace payload fields atomically using jsonb_set.
// Each field is updated independently in SQL to avoid lost-update races.
func (s *Store) UpdateWorkspace(ctx context.Context, patch *UpdateWorkspaceMessage) error {
	q := qb.Q().Space("UPDATE workspace SET payload = payload")
	if v := patch.Title; v != nil {
		q.Space("|| jsonb_build_object('title', ?::text)", *v)
	}
	if v := patch.Logo; v != nil {
		q.Space("|| jsonb_build_object('logo', ?::text)", *v)
	}
	q.Space("WHERE resource_id = ? AND deleted = FALSE", patch.ResourceID)
	query, args, err := q.ToSQL()
	if err != nil {
		return errors.Wrapf(err, "failed to build sql")
	}
	if _, err := s.GetDB().ExecContext(ctx, query, args...); err != nil {
		return errors.Wrapf(err, "failed to update workspace")
	}
	return nil
}

// Checkout and deletion serialize on the workspace even before a subscription
// row exists. Recheck eligibility after waiting for any concurrent changes.
func (s *Store) lockBillingWorkspace(ctx context.Context, tx *sql.Tx, workspace string, cloud bool) (bool, error) {
	var id string
	if err := tx.QueryRowContext(ctx, `SELECT resource_id FROM workspace WHERE resource_id = $1 AND NOT deleted FOR UPDATE`, workspace).Scan(&id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	if cloud {
		terms, err := s.readSaaSTerms(ctx, tx, id)
		if err != nil {
			return false, err
		}
		return terms.Cloud, nil
	}
	// A tier replacement can arrive between cancellation and a new Cloud checkout.
	version, err := getWorkspacePricingVersion(ctx, tx, id)
	return version == storepb.WorkspacePayload_PRICING_VERSION_UNSPECIFIED, err
}

// ErrCloudBillingUnresolved prevents deleting a workspace with outstanding billing.
var ErrCloudBillingUnresolved = errors.New("workspace billing has not been canceled")

// DeleteCloudWorkspace soft-deletes a Cloud workspace only after billing is settled.
func (s *Store) DeleteCloudWorkspace(ctx context.Context, resourceID string) error {
	return s.deleteBillingWorkspace(ctx, resourceID, true, nil)
}

// DeleteTierWorkspace verifies that no checkout or subscription replaced the
// one the caller closed at Stripe before taking the workspace lock.
func (s *Store) DeleteTierWorkspace(ctx context.Context, resourceID string, checked *SubscriptionMessage) error {
	return s.deleteBillingWorkspace(ctx, resourceID, false, checked)
}

func (s *Store) deleteBillingWorkspace(ctx context.Context, resourceID string, cloud bool, checked *SubscriptionMessage) error {
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := lockSeatQuota(ctx, tx, resourceID); err != nil {
		return err
	}
	eligible, err := s.lockBillingWorkspace(ctx, tx, resourceID, cloud)
	if err != nil {
		return errors.Wrap(err, "failed to lock workspace for deletion")
	}
	if !eligible {
		return ErrCloudBillingUnresolved
	}

	sub, err := getSubscriptionByWorkspace(ctx, tx, resourceID)
	if err != nil {
		return errors.Wrap(err, "failed to check workspace subscription")
	}
	if cloud {
		if sub != nil && (!sub.MatchesBilling(true) || sub.Payload.Status != storepb.SubscriptionPayload_CANCELED || sub.HasTierCheckout()) {
			return ErrCloudBillingUnresolved
		}
	} else if sub != nil || checked != nil {
		if sub == nil || checked == nil || checked.Workspace != resourceID || !sub.MatchesBilling(false) ||
			(!sub.UpdatedAt.Equal(checked.UpdatedAt) && !sub.isTierCancellationOf(checked)) {
			return ErrCloudBillingUnresolved
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE workspace SET deleted = TRUE WHERE resource_id = $1`, resourceID); err != nil {
		return errors.Wrap(err, "failed to delete workspace")
	}
	return tx.Commit()
}

// DeleteWorkspace soft-deletes a workspace by setting deleted = TRUE.
func (s *Store) DeleteWorkspace(ctx context.Context, resourceID string) error {
	q := qb.Q().Space("UPDATE workspace SET deleted = TRUE WHERE resource_id = ? AND deleted = FALSE", resourceID)
	query, args, err := q.ToSQL()
	if err != nil {
		return errors.Wrapf(err, "failed to build sql")
	}
	result, err := s.GetDB().ExecContext(ctx, query, args...)
	if err != nil {
		return errors.Wrapf(err, "failed to delete workspace")
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return errors.Wrapf(err, "failed to get rows affected")
	}
	if rows == 0 {
		return errors.Errorf("workspace %q not found or already deleted", resourceID)
	}
	return nil
}

// FindWorkspaceMessage is the message for finding workspaces.
type FindWorkspaceMessage struct {
	// WorkspaceID filters by a specific workspace. Nil means no filter.
	WorkspaceID *string
	// Email is required. The user email (without "users/" prefix).
	Email string
	// IncludeAllUser includes workspaces where "allUsers" is a member.
	IncludeAllUser bool
}

// FindWorkspace finds a single workspace matching the filter.
// Returns (nil, nil) if no workspace matches.
func (s *Store) FindWorkspace(ctx context.Context, find *FindWorkspaceMessage) (*WorkspaceMessage, error) {
	workspaces, err := s.ListWorkspacesByEmail(ctx, find)
	if err != nil {
		return nil, err
	}
	if len(workspaces) == 0 {
		return nil, nil
	}
	return workspaces[0], nil
}

// ListWorkspacesByEmail finds all workspaces where the given email is a member
// in a currently valid workspace IAM policy binding, directly or via a group.
// Returns workspaces sorted by name.
func (s *Store) ListWorkspacesByEmail(ctx context.Context, find *FindWorkspaceMessage) ([]*WorkspaceMessage, error) {
	return listWorkspacesByEmail(ctx, s.GetDB(), find)
}

type workspaceQuerier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func listWorkspacesByEmail(ctx context.Context, db workspaceQuerier, find *FindWorkspaceMessage) ([]*WorkspaceMessage, error) {
	memberName := common.FormatUserEmail(find.Email)

	// Check direct membership OR group membership:
	// 1. Direct: member = 'users/{email}'
	// 2. Group: member = 'groups/{groupEmail}' and user_group with that email
	//    contains 'users/{email}' in its payload.members[].member
	// 3. AllUsers: member = 'allUsers' (self-hosted only)
	memberFilter := qb.Q().Space("member = ?", memberName)
	memberFilter.Or(`member LIKE 'groups/%' AND EXISTS (
		SELECT 1
		FROM user_group ug,
		     jsonb_array_elements(ug.payload->'members') AS gm
		WHERE ug.workspace = w.resource_id
		  AND ('groups/' || ug.email = member OR 'groups/' || ug.id = member)
		  AND gm->>'member' = ?
	)`, memberName)
	if find.IncludeAllUser {
		memberFilter.Or("member = ?", common.AllUsers)
	}

	q := qb.Q().Space(`
		SELECT DISTINCT w.resource_id, w.payload, w.created_at, binding
		FROM workspace w
		JOIN policy p ON p.workspace = w.resource_id
		CROSS JOIN LATERAL jsonb_array_elements(p.payload->'bindings') AS binding
		WHERE p.resource_type = ?
		  AND p.type = ?
		  AND w.deleted = FALSE
		  AND EXISTS (
			SELECT 1
			FROM jsonb_array_elements_text(binding->'members') AS member
			WHERE ?
		  )
	`, storepb.Policy_WORKSPACE.String(), storepb.Policy_IAM.String(), memberFilter)
	if v := find.WorkspaceID; v != nil {
		q.And("w.resource_id = ?", *v)
	}
	q.Space("ORDER BY w.created_at")

	query, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}

	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to find workspaces by member")
	}
	defer rows.Close()

	requestTime := time.Now()
	seen := map[string]bool{}
	var workspaces []*WorkspaceMessage
	for rows.Next() {
		var ws WorkspaceMessage
		var payloadBytes []byte
		var bindingBytes []byte
		var createdAt any
		if err := rows.Scan(&ws.ResourceID, &payloadBytes, &createdAt, &bindingBytes); err != nil {
			return nil, errors.Wrap(err, "failed to scan workspace")
		}
		binding := &storepb.Binding{}
		if err := common.ProtojsonUnmarshaler.Unmarshal(bindingBytes, binding); err != nil {
			return nil, errors.Wrap(err, "failed to unmarshal workspace IAM binding")
		}
		valid, err := common.EvalBindingCondition(binding.Condition.GetExpression(), requestTime)
		if err != nil {
			slog.Error("failed to eval workspace IAM binding condition", slog.String("expression", binding.Condition.GetExpression()), log.BBError(err))
			continue
		}
		if !valid || seen[ws.ResourceID] {
			continue
		}
		if err := ws.decodePayload(payloadBytes); err != nil {
			return nil, err
		}
		seen[ws.ResourceID] = true
		workspaces = append(workspaces, &ws)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate workspaces")
	}
	return workspaces, nil
}
