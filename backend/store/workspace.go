package store

import (
	"context"
	"database/sql"
	"encoding/json"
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
	ResourceID         string
	Payload            *storepb.WorkspacePayload
	unknownPricingName bool
	// AdditionalSettings are extra settings to inject during workspace creation.
	// These are applied after the default settings.
	AdditionalSettings []AdditionalSetting
}

// HasLegacyPricing only checks the persisted marker, not preview eligibility.
func (w *WorkspaceMessage) HasLegacyPricing() bool {
	return !w.unknownPricingName && w.Payload.GetPricingVersion() == storepb.WorkspacePayload_PRICING_VERSION_UNSPECIFIED
}

func (w *WorkspaceMessage) decodePayload(data []byte) error {
	w.Payload = &storepb.WorkspacePayload{}
	//nolint:forbidigo // Only inspect the raw pricing marker if strict decoding fails.
	if err := protojson.Unmarshal(data, w.Payload); err == nil {
		return nil
	}
	if err := common.ProtojsonUnmarshaler.Unmarshal(data, w.Payload); err != nil {
		return errors.Wrap(err, "failed to unmarshal workspace payload")
	}
	// DiscardUnknown preserves unknown enum numbers but drops unknown names.
	// A newer pricing version must not look like a missing legacy marker.
	if w.Payload.GetPricingVersion() == storepb.WorkspacePayload_PRICING_VERSION_UNSPECIFIED {
		var raw struct {
			PricingVersion any `json:"pricingVersion"`
		}
		if err := json.Unmarshal(data, &raw); err != nil {
			return errors.Wrap(err, "failed to read workspace pricing version")
		}
		if name, ok := raw.PricingVersion.(string); ok {
			_, known := storepb.WorkspacePayload_PricingVersion_value[name]
			w.unknownPricingName = !known
		}
	}
	return nil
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

// CloudPricingPreview verifies that an unmarked workspace has no active license.
// A nil preview leaves unmarked workspaces on tiered pricing.
type CloudPricingPreview func(workspace, license string) bool

// SetCloudPricingPreview installs the same policy for transactional quota and billing writes.
func (s *Store) SetCloudPricingPreview(preview CloudPricingPreview) {
	s.cloudPricingPreview = preview
}

func (s *Store) UsesCloudPricing(ctx context.Context, workspace string, preview CloudPricingPreview) (bool, error) {
	return usesCloudPricing(ctx, s.GetDB(), workspace, preview)
}

func usesCloudPricing(ctx context.Context, db rowQuerier, workspace string, preview CloudPricingPreview) (bool, error) {
	version, err := getWorkspacePricingVersion(ctx, db, workspace)
	if err != nil {
		return false, err
	}
	if version == storepb.WorkspacePayload_CLOUD || preview == nil {
		return version == storepb.WorkspacePayload_CLOUD, nil
	}

	// Keep active and paused tier subscriptions even when a license is missing
	// or expired. Feature checks must not depend on decoding paid seat counts.
	var license sql.NullString
	var billing []byte
	if err := db.QueryRowContext(ctx, `
		SELECT (SELECT value->>'license' FROM setting WHERE workspace = $1 AND name = $2),
		       (SELECT jsonb_build_object('plan', payload->'plan', 'status', payload->'status')
		        FROM subscription WHERE workspace = $1)`, workspace, storepb.SettingName_SYSTEM.String()).Scan(&license, &billing); err != nil {
		return false, err
	}
	if billing != nil {
		var sub storepb.SubscriptionPayload
		//nolint:forbidigo // Unknown billing models must not be treated as Free.
		if err := protojson.Unmarshal(billing, &sub); err != nil {
			return false, err
		}
		if sub.Plan != storepb.SubscriptionPayload_CLOUD && !canceledTier(&sub) {
			return false, nil
		}
	}
	return preview(workspace, license.String), nil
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
		return usesCloudPricing(ctx, tx, id, s.cloudPricingPreview)
	}
	// A tier replacement can arrive between cancellation and a new Cloud checkout.
	version, err := getWorkspacePricingVersion(ctx, tx, id)
	return version == storepb.WorkspacePayload_PRICING_VERSION_UNSPECIFIED, err
}

// ErrCloudBillingUnresolved prevents deleting a workspace with outstanding billing.
var ErrCloudBillingUnresolved = errors.New("workspace billing has not been canceled")

// DeleteCloudWorkspace soft-deletes a Cloud workspace only after billing is settled.
func (s *Store) DeleteCloudWorkspace(ctx context.Context, resourceID string) error {
	tx, err := s.GetDB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := lockSeatQuota(ctx, tx, resourceID); err != nil {
		return err
	}
	eligible, err := s.lockBillingWorkspace(ctx, tx, resourceID, true)
	if err != nil {
		return errors.Wrap(err, "failed to lock Cloud workspace")
	}
	if !eligible {
		return ErrCloudBillingUnresolved
	}

	sub, err := getSubscriptionByWorkspace(ctx, tx, resourceID)
	if err != nil {
		return errors.Wrap(err, "failed to check Cloud subscription")
	}
	if sub != nil && (!s.MatchesBilling(sub, true) || sub.Payload.Status != storepb.SubscriptionPayload_CANCELED) {
		return ErrCloudBillingUnresolved
	}
	if _, err := tx.ExecContext(ctx, `UPDATE workspace SET deleted = TRUE WHERE resource_id = $1`, resourceID); err != nil {
		return errors.Wrap(err, "failed to delete Cloud workspace")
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
