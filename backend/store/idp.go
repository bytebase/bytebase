package store

import (
	"context"
	"database/sql"

	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/bytebase/bytebase/backend/common"
	storepb "github.com/bytebase/bytebase/backend/generated-go/store"
	"github.com/bytebase/bytebase/backend/store/qb"
)

// IdentityProviderMessage is the message for identity provider.
type IdentityProviderMessage struct {
	ResourceID string
	// Empty string for global IDPs (SaaS login), non-empty for workspace-scoped IDPs.
	Workspace string
	Title     string
	Domain    string
	Type      storepb.IdentityProviderType
	Config    *storepb.IdentityProviderConfig
}

func getConfigBytes(config *storepb.IdentityProviderConfig) ([]byte, error) {
	if v := config.GetOauth2Config(); v != nil {
		configBytes, err := protojson.Marshal(v)
		return configBytes, err
	} else if v := config.GetOidcConfig(); v != nil {
		configBytes, err := protojson.Marshal(v)
		return configBytes, err
	} else if v := config.GetLdapConfig(); v != nil {
		configBytes, err := protojson.Marshal(v)
		return configBytes, err
	}
	return nil, errors.Errorf("unexpected provider type")
}

// FindIdentityProviderMessage is the message for finding identity providers.
type FindIdentityProviderMessage struct {
	// Workspace filters by workspace:
	// - non-nil: query WHERE workspace = ? (workspace-scoped IDPs)
	// - nil: query WHERE workspace IS NULL (global IDPs)
	// Use separate calls to get both workspace-scoped and global IDPs.
	Workspace  *string
	ResourceID *string
}

// UpdateIdentityProviderMessage is the message for updating an identity provider.
type UpdateIdentityProviderMessage struct {
	ResourceID string

	Title  *string
	Domain *string
	Config *storepb.IdentityProviderConfig

	// ValidateReplaced, when set, sees the stored provider, locked until this
	// write commits. Its error aborts the write.
	ValidateReplaced func(previous *IdentityProviderMessage) error
}

// CreateIdentityProvider creates an identity provider.
func (s *Store) CreateIdentityProvider(ctx context.Context, create *IdentityProviderMessage) (*IdentityProviderMessage, error) {
	identityProvider := &IdentityProviderMessage{
		ResourceID: create.ResourceID,
		Workspace:  create.Workspace,
		Title:      create.Title,
		Domain:     create.Domain,
		Type:       create.Type,
		Config:     create.Config,
	}
	configBytes, err := getConfigBytes(identityProvider.Config)
	if err != nil {
		return nil, errors.Wrap(err, "failed to marshal identity provider config")
	}

	// Use NULL for global IDPs (empty workspace).
	var workspaceArg any
	if create.Workspace != "" {
		workspaceArg = create.Workspace
	}

	q := qb.Q().Space(`
		INSERT INTO idp (
			resource_id,
			workspace,
			name,
			domain,
			type,
			config
		)
		VALUES (?, ?, ?, ?, ?, ?)
	`, create.ResourceID, workspaceArg, create.Title, create.Domain, create.Type.String(), configBytes)

	query, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}

	if _, err := s.GetDB().ExecContext(ctx, query, args...); err != nil {
		return nil, err
	}

	return identityProvider, nil
}

// GetIdentityProviderByID gets an identity provider by its globally unique resource ID without workspace filter.
// For use by login flow where workspace is not yet known — the workspace is resolved from the IDP entity.
func (s *Store) GetIdentityProviderByID(ctx context.Context, resourceID string) (*IdentityProviderMessage, error) {
	q := qb.Q().Space(`
		SELECT resource_id, workspace, name, domain, type, config
		FROM idp
		WHERE resource_id = ?
	`, resourceID)

	query, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}

	var idp IdentityProviderMessage
	var workspace sql.NullString
	var idpType string
	var idpConfig string
	if err := s.GetDB().QueryRowContext(ctx, query, args...).Scan(
		&idp.ResourceID, &workspace, &idp.Title, &idp.Domain, &idpType, &idpConfig,
	); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to get identity provider")
	}
	if workspace.Valid {
		idp.Workspace = workspace.String
	}
	idp.Type = convertIdentityProviderType(idpType)
	idp.Config = convertIdentityProviderConfigString(idp.Type, idpConfig)
	return &idp, nil
}

func (s *Store) GetIdentityProvider(ctx context.Context, find *FindIdentityProviderMessage) (*IdentityProviderMessage, error) {
	identityProviders, err := s.ListIdentityProviders(ctx, find)
	if err != nil {
		return nil, err
	}

	if len(identityProviders) == 0 {
		return nil, nil
	} else if len(identityProviders) > 1 {
		return nil, &common.Error{Code: common.Conflict, Err: errors.Errorf("found %d identity providers with filter %+v, expect 1", len(identityProviders), find)}
	}

	return identityProviders[0], nil
}

// ListIdentityProviders lists identity providers.
func (s *Store) ListIdentityProviders(ctx context.Context, find *FindIdentityProviderMessage) ([]*IdentityProviderMessage, error) {
	q := qb.Q().Space(`
		SELECT
			resource_id,
			workspace,
			name,
			domain,
			type,
			config
		FROM idp
		WHERE TRUE
	`)

	if v := find.Workspace; v != nil {
		q.And("workspace = ?", *v)
	} else {
		q.And("workspace IS NULL")
	}

	if v := find.ResourceID; v != nil {
		q.And("resource_id = ?", *v)
	}

	q.Space("ORDER BY resource_id ASC")

	query, args, err := q.ToSQL()
	if err != nil {
		return nil, errors.Wrapf(err, "failed to build sql")
	}

	rows, err := s.GetDB().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var identityProviderMessages []*IdentityProviderMessage
	for rows.Next() {
		var identityProviderMessage IdentityProviderMessage
		var workspace sql.NullString
		var identityProviderType string
		var identityProviderConfig string
		if err := rows.Scan(
			&identityProviderMessage.ResourceID,
			&workspace,
			&identityProviderMessage.Title,
			&identityProviderMessage.Domain,
			&identityProviderType,
			&identityProviderConfig,
		); err != nil {
			return nil, err
		}
		if workspace.Valid {
			identityProviderMessage.Workspace = workspace.String
		}
		identityProviderMessage.Type = convertIdentityProviderType(identityProviderType)
		identityProviderMessage.Config = convertIdentityProviderConfigString(identityProviderMessage.Type, identityProviderConfig)
		identityProviderMessages = append(identityProviderMessages, &identityProviderMessage)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return identityProviderMessages, nil
}

// UpdateIdentityProvider updates an identity provider.
func (s *Store) UpdateIdentityProvider(ctx context.Context, patch *UpdateIdentityProviderMessage) (*IdentityProviderMessage, error) {
	set := qb.Q()
	if v := patch.Title; v != nil {
		set.Comma("name = ?", *v)
	}
	if v := patch.Domain; v != nil {
		set.Comma("domain = ?", *v)
	}
	if v := patch.Config; v != nil {
		configBytes, err := getConfigBytes(v)
		if err != nil {
			return nil, errors.Wrap(err, "failed to marshal identity provider config")
		}
		set.Comma("config = ?", string(configBytes))
	}
	if set.Len() == 0 {
		return nil, errors.New("no fields to update")
	}

	q := qb.Q().Space(`
		UPDATE idp
		SET ?
		WHERE resource_id = ?
		RETURNING
			resource_id,
			workspace,
			name,
			domain,
			type,
			config
	`, set, patch.ResourceID)
	current := qb.Q().Space("SELECT resource_id, workspace, name, domain, type, config FROM idp WHERE resource_id = ?", patch.ResourceID)

	return replaceRow(ctx, s, current, q, func(row *sql.Row) (*IdentityProviderMessage, error) {
		identityProvider := &IdentityProviderMessage{}
		var workspace sql.NullString
		var identityProviderType string
		var identityProviderConfig string
		if err := row.Scan(
			&identityProvider.ResourceID,
			&workspace,
			&identityProvider.Title,
			&identityProvider.Domain,
			&identityProviderType,
			&identityProviderConfig,
		); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, &common.Error{Code: common.NotFound, Err: errors.Errorf("identity provider ID not found: %s", patch.ResourceID)}
			}
			return nil, err
		}
		if workspace.Valid {
			identityProvider.Workspace = workspace.String
		}

		identityProvider.Type = convertIdentityProviderType(identityProviderType)
		identityProvider.Config = convertIdentityProviderConfigString(identityProvider.Type, identityProviderConfig)
		return identityProvider, nil
	}, patch.ValidateReplaced)
}

func (s *Store) DeleteIdentityProvider(ctx context.Context, resourceID string) error {
	q := qb.Q().Space("DELETE FROM idp WHERE resource_id = ?", resourceID)
	query, args, err := q.ToSQL()
	if err != nil {
		return errors.Wrapf(err, "failed to build sql")
	}

	if _, err := s.GetDB().ExecContext(ctx, query, args...); err != nil {
		return err
	}
	return nil
}

func convertIdentityProviderType(identityProviderType string) storepb.IdentityProviderType {
	switch identityProviderType {
	case "OAUTH2":
		return storepb.IdentityProviderType_OAUTH2
	case "OIDC":
		return storepb.IdentityProviderType_OIDC
	case "LDAP":
		return storepb.IdentityProviderType_LDAP
	default:
		return storepb.IdentityProviderType_IDENTITY_PROVIDER_TYPE_UNSPECIFIED
	}
}

func convertIdentityProviderConfigString(identityProviderType storepb.IdentityProviderType, config string) *storepb.IdentityProviderConfig {
	identityProviderConfig := &storepb.IdentityProviderConfig{}
	switch identityProviderType {
	case storepb.IdentityProviderType_OAUTH2:
		var formattedConfig storepb.OAuth2IdentityProviderConfig
		if err := common.ProtojsonUnmarshaler.Unmarshal([]byte(config), &formattedConfig); err != nil {
			return nil
		}
		identityProviderConfig.Config = &storepb.IdentityProviderConfig_Oauth2Config{
			Oauth2Config: &formattedConfig,
		}
	case storepb.IdentityProviderType_OIDC:
		var formattedConfig storepb.OIDCIdentityProviderConfig
		if err := common.ProtojsonUnmarshaler.Unmarshal([]byte(config), &formattedConfig); err != nil {
			return nil
		}
		identityProviderConfig.Config = &storepb.IdentityProviderConfig_OidcConfig{
			OidcConfig: &formattedConfig,
		}
	case storepb.IdentityProviderType_LDAP:
		var formattedConfig storepb.LDAPIdentityProviderConfig
		if err := common.ProtojsonUnmarshaler.Unmarshal([]byte(config), &formattedConfig); err != nil {
			return nil
		}
		identityProviderConfig.Config = &storepb.IdentityProviderConfig_LdapConfig{
			LdapConfig: &formattedConfig,
		}
	default:
		// Return nil for unknown identity provider types
		return nil
	}
	return identityProviderConfig
}
